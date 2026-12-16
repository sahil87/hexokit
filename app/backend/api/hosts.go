package api

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os/exec"
	"runtime"
	"strings"
	"sync"
	"time"

	"hexokit/internal/hosts"
	"hexokit/internal/settings"
	"hexokit/internal/validate"
)

const (
	hostsLinkHTTPTimeout     = 15 * time.Second
	hostsLinkMaxRespBodySize = 64 * 1024
)

type hostSelfResponse struct {
	Hostname     string `json:"hostname"`
	InstanceName string `json:"instanceName,omitempty"`
	CanonicalURL string `json:"canonicalUrl,omitempty"`
	Version      string `json:"version,omitempty"`
	OS           string `json:"os"`
}

type hostListEntry struct {
	Name         string          `json:"name"`
	URL          string          `json:"url"`
	CanonicalURL string          `json:"canonicalUrl,omitempty"`
	Transport    hosts.Transport `json:"transport"`
}

type hostsListResponse struct {
	Self  hostSelfResponse `json:"self"`
	Hosts []hostListEntry  `json:"hosts"`
}

type hostsAddRequest struct {
	URL     string `json:"url"`
	Name    string `json:"name"`
	NoProbe bool   `json:"noProbe"`
}

type hostsAddResponse struct {
	Host     hostListEntry `json:"host"`
	Probed   bool          `json:"probed"`
	Existing bool          `json:"existing"`
	Warning  string        `json:"warning,omitempty"`
}

type hostsRemoveRequest struct {
	Name string `json:"name"`
}

type hostsCheckRequest struct {
	Name  string   `json:"name"`
	Names []string `json:"names"`
}

type hostsUpdateURLRequest struct {
	Name string `json:"name"`
	URL  string `json:"url"`
}

type hostsLinkRequest struct {
	PeerURL string `json:"peerUrl"`
	Name    string `json:"name"`
	OneWay  bool   `json:"oneWay"`
}

type hostsLinkResponse struct {
	SelfURL         string `json:"selfUrl"`
	SelfName        string `json:"selfName"`
	PeerURL         string `json:"peerUrl"`
	PeerName        string `json:"peerName,omitempty"`
	Mutual          bool   `json:"mutual"`
	ExistingOnPeer  bool   `json:"existingOnPeer"`
	ExistingLocally bool   `json:"existingLocally"`
	Warning         string `json:"warning,omitempty"`
}

func isTsnetDialHost(addr string) bool {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		host = addr
	}
	host = strings.Trim(strings.ToLower(strings.TrimSpace(host)), "[]")
	return strings.HasSuffix(host, ".ts.net") && len(host) > len(".ts.net")
}

func (s *Server) hostsClient() *http.Client {
	if s.hostsHTTPClient != nil {
		return s.hostsHTTPClient
	}
	s.hostsClientOnce.Do(func() {
		baseDialer := &net.Dialer{Timeout: hosts.ProbeTimeout}
		s.defaultHostsClient = &http.Client{
			Timeout: hostsLinkHTTPTimeout,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
			Transport: &http.Transport{
				DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
					if isTsnetDialHost(addr) && s.tailnet != nil && s.tailnet.CanDial() {
						return s.tailnet.DialContext(ctx, network, addr)
					}
					return baseDialer.DialContext(ctx, network, addr)
				},
			},
		}
	})
	return s.defaultHostsClient
}

func (s *Server) hostsPath() (string, error) {
	if s.hostsPathFn != nil {
		return s.hostsPathFn()
	}
	return hosts.DefaultPath()
}

func (s *Server) selfOrigins() []string {
	if s.listenPort <= 0 {
		return nil
	}
	return []string{
		fmt.Sprintf("http://127.0.0.1:%d", s.listenPort),
		fmt.Sprintf("http://localhost:%d", s.listenPort),
		fmt.Sprintf("http://[::1]:%d", s.listenPort),
	}
}

func toHostListEntry(h hosts.Host) hostListEntry {
	return hostListEntry{
		Name:         h.Name,
		URL:          h.URL,
		CanonicalURL: h.CanonicalURL,
		Transport:    hosts.ClassifyTransport(h.URL),
	}
}

func (s *Server) handleHostsList(w http.ResponseWriter, r *http.Request) {
	hPath, err := s.hostsPath()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	hf, err := hosts.Load(hPath)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	entries := make([]hostListEntry, 0, len(hf.Hosts))
	for _, h := range hf.Hosts {
		entries = append(entries, toHostListEntry(h))
	}

	stored := settings.Load()
	writeJSON(w, http.StatusOK, hostsListResponse{
		Self: hostSelfResponse{
			Hostname:     s.hostname,
			InstanceName: stored.InstanceName,
			CanonicalURL: s.canonicalURL(),
			Version:      s.version,
			OS:           runtime.GOOS,
		},
		Hosts: entries,
	})
}

type hostConflictError struct {
	msg string
}

func (e hostConflictError) Error() string { return e.msg }

type hostHTTPError struct {
	status int
	msg    string
}

func (e *hostHTTPError) Error() string { return e.msg }

func (s *Server) upsertHost(ctx context.Context, origin, explicitName string, noProbe bool) (hostsAddResponse, error) {
	name := explicitName
	selfCanonical := s.canonicalURL()
	selfOrigins := s.selfOrigins()
	client := s.hostsClient()

	var (
		probed          bool
		remoteCanonical string
		warning         string
	)
	if !noProbe {
		info, _, probeErr := hosts.Probe(ctx, client, origin)
		if probeErr == nil {
			probed = true
			remoteCanonical = info.CanonicalURL
			if hosts.IsSelf(origin, remoteCanonical, selfCanonical, selfOrigins) {
				return hostsAddResponse{}, &hostHTTPError{http.StatusConflict, fmt.Sprintf("refusing to add this host (%s) to itself", origin)}
			}
			if name == "" {
				derived, derr := hosts.DeriveName(info)
				if derr != nil {
					return hostsAddResponse{}, &hostHTTPError{http.StatusBadRequest, derr.Error()}
				}
				name = derived
			}
		} else {
			if name == "" {
				return hostsAddResponse{}, &hostHTTPError{http.StatusBadGateway, fmt.Sprintf("could not reach %s/api/health (%v); provide a name to add while offline", origin, probeErr)}
			}
			if hosts.IsSelf(origin, "", selfCanonical, selfOrigins) {
				return hostsAddResponse{}, &hostHTTPError{http.StatusConflict, fmt.Sprintf("refusing to add this host (%s) to itself", origin)}
			}
			warning = fmt.Sprintf("could not reach %s/api/health (%v); saved without probing", origin, probeErr)
		}
	} else if hosts.IsSelf(origin, "", selfCanonical, selfOrigins) {
		return hostsAddResponse{}, &hostHTTPError{http.StatusConflict, fmt.Sprintf("refusing to add this host (%s) to itself", origin)}
	}

	hPath, err := s.hostsPath()
	if err != nil {
		return hostsAddResponse{}, &hostHTTPError{http.StatusInternalServerError, err.Error()}
	}

	var (
		saved    hosts.Host
		existing bool
		changed  bool
	)
	_, err = hosts.Update(hPath, func(f *hosts.File) (bool, error) {
		match := f.FindByURL(origin)
		if match == nil && remoteCanonical != "" {
			match = f.FindByURL(remoteCanonical)
		}
		if match != nil {
			if explicitName != "" && explicitName != match.Name {
				return false, hostConflictError{fmt.Sprintf("host %s is already registered as %q", origin, match.Name)}
			}
			existing = true
			if remoteCanonical != "" && match.CanonicalURL != remoteCanonical {
				match.CanonicalURL = remoteCanonical
				saved = *match
				changed = true
				return true, nil
			}
			saved = *match
			return false, nil
		}
		if f.FindByName(name) != nil {
			return false, hostConflictError{fmt.Sprintf("a host named %q already exists", name)}
		}
		entry := hosts.Host{
			Name:         name,
			URL:          origin,
			CanonicalURL: remoteCanonical,
		}
		f.Hosts = append(f.Hosts, entry)
		saved = entry
		changed = true
		return true, nil
	})
	if err != nil {
		var conflict hostConflictError
		if errors.As(err, &conflict) {
			return hostsAddResponse{}, &hostHTTPError{http.StatusConflict, conflict.msg}
		}
		return hostsAddResponse{}, &hostHTTPError{http.StatusInternalServerError, err.Error()}
	}

	if changed {
		s.NotifyHostsChanged()
	}

	return hostsAddResponse{
		Host:     toHostListEntry(saved),
		Probed:   probed,
		Existing: existing,
		Warning:  warning,
	}, nil
}

func (s *Server) handleHostsAdd(w http.ResponseWriter, r *http.Request) {
	var req hostsAddRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}

	origin, err := hosts.NormalizeOrigin(req.URL)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	name := strings.TrimSpace(req.Name)
	if name != "" {
		if msg := hosts.ValidateName(name); msg != "" {
			writeError(w, http.StatusBadRequest, msg)
			return
		}
	}
	if req.NoProbe && name == "" {
		writeError(w, http.StatusBadRequest, "noProbe requires a host name")
		return
	}

	resp, err := s.upsertHost(r.Context(), origin, name, req.NoProbe)
	if err != nil {
		var httpErr *hostHTTPError
		if errors.As(err, &httpErr) {
			writeError(w, httpErr.status, httpErr.msg)
			return
		}
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleHostsRemove(w http.ResponseWriter, r *http.Request) {
	var req hostsRemoveRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	name := strings.TrimSpace(req.Name)
	if msg := hosts.ValidateName(name); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}

	hPath, err := s.hostsPath()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	removed := false
	_, err = hosts.Update(hPath, func(f *hosts.File) (bool, error) {
		next, ok := f.Remove(name)
		if !ok {
			return false, nil
		}
		*f = next
		removed = true
		return true, nil
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if !removed {
		writeError(w, http.StatusNotFound, fmt.Sprintf("unknown host %q", name))
		return
	}

	s.NotifyHostsChanged()
	writeJSON(w, http.StatusOK, map[string]any{
		"removed": true,
		"name":    name,
	})
}

func (s *Server) handleHostsCheck(w http.ResponseWriter, r *http.Request) {
	var req hostsCheckRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil && !errors.Is(err, io.EOF) {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}

	var requested []string
	if name := strings.TrimSpace(req.Name); name != "" {
		requested = append(requested, name)
	}
	for _, n := range req.Names {
		trimmed := strings.TrimSpace(n)
		if trimmed == "" {
			writeError(w, http.StatusBadRequest, "names must not contain empty entries")
			return
		}
		requested = append(requested, trimmed)
	}

	hPath, err := s.hostsPath()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	hf, err := hosts.Load(hPath)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	var targets []hosts.CheckTarget
	if len(requested) == 0 {
		targets = make([]hosts.CheckTarget, 0, len(hf.Hosts))
		for _, h := range hf.Hosts {
			targets = append(targets, hosts.CheckTarget{
				Name:         h.Name,
				URL:          h.URL,
				CanonicalURL: h.CanonicalURL,
				Transport:    hosts.ClassifyTransport(h.URL),
			})
		}
	} else {
		targets = make([]hosts.CheckTarget, 0, len(requested))
		for _, name := range requested {
			if h := hf.FindByName(name); h != nil {
				targets = append(targets, hosts.CheckTarget{
					Name:         h.Name,
					URL:          h.URL,
					CanonicalURL: h.CanonicalURL,
					Transport:    hosts.ClassifyTransport(h.URL),
				})
				continue
			}
			writeError(w, http.StatusNotFound, fmt.Sprintf("unknown host %q", name))
			return
		}
	}

	results := hosts.CheckAndAutoSwitch(r.Context(), s.hostsClient(), hPath, targets, hosts.DefaultCheckConcurrency)
	for i, res := range results {
		if res.AutoSwitched || res.Name != targets[i].Name {
			s.NotifyHostsChanged()
			break
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"results": results,
	})
}

func (s *Server) handleHostsUpdateURL(w http.ResponseWriter, r *http.Request) {
	var req hostsUpdateURLRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	name := strings.TrimSpace(req.Name)
	if msg := hosts.ValidateName(name); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	origin, err := hosts.NormalizeOrigin(req.URL)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	hPath, err := s.hostsPath()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	hf, err := hosts.Load(hPath)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if hf.FindByName(name) == nil {
		writeError(w, http.StatusNotFound, fmt.Sprintf("unknown host %q", name))
		return
	}

	info, _, probeErr := hosts.Probe(r.Context(), s.hostsClient(), origin)
	if probeErr != nil {
		writeError(w, http.StatusBadGateway, fmt.Sprintf("could not reach %s/api/health (%v)", origin, probeErr))
		return
	}
	if hosts.IsSelf(origin, info.CanonicalURL, s.canonicalURL(), s.selfOrigins()) {
		writeError(w, http.StatusConflict, fmt.Sprintf("refusing to point host %q to this host (%s)", name, origin))
		return
	}

	canonical := info.CanonicalURL
	if canonical == "" {
		canonical = origin
	}
	updated, err := hosts.UpdateURL(hPath, name, origin, canonical)
	if err != nil {
		switch {
		case errors.Is(err, hosts.ErrURLCollision):
			writeError(w, http.StatusConflict, err.Error())
		case errors.Is(err, hosts.ErrHostNotFound):
			writeError(w, http.StatusNotFound, err.Error())
		default:
			writeError(w, http.StatusInternalServerError, err.Error())
		}
		return
	}

	s.NotifyHostsChanged()
	writeJSON(w, http.StatusOK, map[string]any{
		"host": toHostListEntry(updated),
	})
}

func (s *Server) handleHostsLink(w http.ResponseWriter, r *http.Request) {
	if !isLoopbackRemoteAddr(r.RemoteAddr) || strings.TrimSpace(r.Header.Get("X-Forwarded-For")) != "" {
		writeError(w, http.StatusForbidden, "hosts link is only available from the local host")
		return
	}

	var req hostsLinkRequest
	if err := json.NewDecoder(io.LimitReader(r.Body, hostsConnectMaxBodySize)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}

	peerOrigin, err := hosts.NormalizePeerOrigin(req.PeerURL)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	name := strings.TrimSpace(req.Name)
	if name != "" {
		if msg := hosts.ValidateName(name); msg != "" {
			writeError(w, http.StatusBadRequest, msg)
			return
		}
	}

	selfCanonical := s.CanonicalOrigin()
	if selfCanonical == "" {
		writeError(w, http.StatusConflict, "this host does not have a canonical HTTPS URL yet; run 'xk tailscale on' first")
		return
	}
	if hosts.IsSelf(peerOrigin, "", selfCanonical, s.selfOrigins()) {
		writeError(w, http.StatusConflict, "refusing to link this host to itself")
		return
	}

	peerResp, err := s.postPeerHostAdd(r.Context(), peerOrigin, selfCanonical, name)
	if err != nil {
		var httpErr *hostHTTPError
		if errors.As(err, &httpErr) {
			writeError(w, httpErr.status, httpErr.msg)
			return
		}
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}

	var warnings []string
	if peerResp.Warning != "" {
		warnings = append(warnings, peerResp.Warning)
	}

	var (
		peerName        string
		mutual          bool
		existingLocally bool
	)
	if !req.OneWay {
		localRes, localErr := s.upsertHost(r.Context(), peerOrigin, "", false)
		if localErr != nil {
			warnings = append(warnings, fmt.Sprintf("registered this host on %s, but local registration failed: %s", peerOrigin, localErr.Error()))
		} else {
			mutual = true
			peerName = localRes.Host.Name
			existingLocally = localRes.Existing
			if localRes.Warning != "" {
				warnings = append(warnings, localRes.Warning)
			}
		}
	}

	writeJSON(w, http.StatusOK, hostsLinkResponse{
		SelfURL:         selfCanonical,
		SelfName:        peerResp.Host.Name,
		PeerURL:         peerOrigin,
		PeerName:        peerName,
		Mutual:          mutual,
		ExistingOnPeer:  peerResp.Existing,
		ExistingLocally: existingLocally,
		Warning:         strings.Join(warnings, "; "),
	})
}

func (s *Server) postPeerHostAdd(ctx context.Context, peerOrigin, selfCanonical, name string) (hostsAddResponse, error) {
	reqCtx, cancel := context.WithTimeout(ctx, hostsLinkHTTPTimeout)
	defer cancel()

	var hc http.Client
	if base := s.hostsClient(); base != nil {
		hc = *base
	}
	if hc.Timeout == 0 || hc.Timeout > hostsLinkHTTPTimeout {
		hc.Timeout = hostsLinkHTTPTimeout
	}
	hc.CheckRedirect = func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}

	bodyBytes, err := json.Marshal(hostsAddRequest{
		URL:  selfCanonical,
		Name: name,
	})
	if err != nil {
		return hostsAddResponse{}, &hostHTTPError{http.StatusInternalServerError, err.Error()}
	}

	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, peerOrigin+"/api/hosts/add", bytes.NewReader(bodyBytes))
	if err != nil {
		return hostsAddResponse{}, &hostHTTPError{http.StatusBadRequest, err.Error()}
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")

	resp, err := hc.Do(req)
	if err != nil {
		return hostsAddResponse{}, &hostHTTPError{http.StatusBadGateway, fmt.Sprintf("could not reach %s/api/hosts/add (%v)", peerOrigin, err)}
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(io.LimitReader(resp.Body, hostsLinkMaxRespBodySize+1))
	if err != nil {
		return hostsAddResponse{}, &hostHTTPError{http.StatusBadGateway, fmt.Sprintf("reading response from %s/api/hosts/add: %v", peerOrigin, err)}
	}
	if len(raw) > hostsLinkMaxRespBodySize {
		return hostsAddResponse{}, &hostHTTPError{http.StatusBadGateway, fmt.Sprintf("response from %s/api/hosts/add exceeded %d bytes", peerOrigin, hostsLinkMaxRespBodySize)}
	}

	if resp.StatusCode != http.StatusOK {
		var errDoc struct {
			Error string `json:"error"`
			Hint  string `json:"hint"`
		}
		msg := ""
		if json.Unmarshal(raw, &errDoc) == nil && errDoc.Error != "" {
			msg = errDoc.Error
			if hint := strings.TrimSpace(errDoc.Hint); hint != "" {
				msg += " — " + hint
			}
		} else {
			msg = fmt.Sprintf("peer %s returned HTTP %d", peerOrigin, resp.StatusCode)
		}
		switch resp.StatusCode {
		case http.StatusBadRequest, http.StatusConflict:
			return hostsAddResponse{}, &hostHTTPError{resp.StatusCode, msg}
		default:
			return hostsAddResponse{}, &hostHTTPError{http.StatusBadGateway, msg}
		}
	}

	var parsed hostsAddResponse
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return hostsAddResponse{}, &hostHTTPError{http.StatusBadGateway, fmt.Sprintf("decoding response from %s/api/hosts/add: %v", peerOrigin, err)}
	}
	return parsed, nil
}

const (
	hostsConnectSSHTimeout  = 10 * time.Minute
	hostsConnectMaxBodySize = 16 * 1024
)

var hostsConnectGOOS = runtime.GOOS

type hostsConnectSSHRequest struct {
	Target string `json:"target"`
}

type hostsConnectSSHDone struct {
	Origin    string          `json:"origin"`
	Name      string          `json:"name"`
	Transport hosts.Transport `json:"transport"`
	Warning   string          `json:"warning,omitempty"`
}

type hostsConnectSSHFrame struct {
	Type      string          `json:"type"`
	Line      string          `json:"line,omitempty"`
	Origin    string          `json:"origin,omitempty"`
	Name      string          `json:"name,omitempty"`
	Transport hosts.Transport `json:"transport,omitempty"`
	Warning   string          `json:"warning,omitempty"`
	Error     string          `json:"error,omitempty"`
}

func isLoopbackRemoteAddr(remoteAddr string) bool {
	raw := strings.TrimSpace(remoteAddr)
	if raw == "" {
		return false
	}
	host, _, err := net.SplitHostPort(raw)
	if err != nil {
		host = raw
	}
	host = strings.Trim(host, "[]")
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func writeNDJSONFrame(w http.ResponseWriter, flusher http.Flusher, mu *sync.Mutex, frame hostsConnectSSHFrame) {
	b, err := json.Marshal(frame)
	if err != nil {
		return
	}
	b = append(b, '\n')
	mu.Lock()
	_, _ = w.Write(b)
	if flusher != nil {
		flusher.Flush()
	}
	mu.Unlock()
}

func (s *Server) handleHostsConnectSSH(w http.ResponseWriter, r *http.Request) {
	if !isLoopbackRemoteAddr(r.RemoteAddr) || strings.TrimSpace(r.Header.Get("X-Forwarded-For")) != "" {
		writeError(w, http.StatusForbidden, "SSH bootstrap is only available when viewing the local host")
		return
	}
	if hostsConnectGOOS == "windows" {
		writeError(w, http.StatusBadRequest, "SSH bootstrap is not supported on Windows")
		return
	}

	var req hostsConnectSSHRequest
	if err := json.NewDecoder(io.LimitReader(r.Body, hostsConnectMaxBodySize)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	target := strings.TrimSpace(req.Target)
	if msg := validate.ValidateRemoteTarget(target); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}

	runCtx, cancel := context.WithTimeout(r.Context(), hostsConnectSSHTimeout)
	defer cancel()

	w.Header().Set("Content-Type", "application/x-ndjson")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(http.StatusOK)

	flusher, _ := w.(http.Flusher)
	var mu sync.Mutex
	emit := func(line string) {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			return
		}
		writeNDJSONFrame(w, flusher, &mu, hostsConnectSSHFrame{
			Type: "progress",
			Line: trimmed,
		})
	}

	runner := s.hostsConnectSSHFn
	if runner == nil {
		runner = s.runHostsConnectSSH
	}

	done, err := runner(runCtx, target, emit)
	if err != nil {
		writeNDJSONFrame(w, flusher, &mu, hostsConnectSSHFrame{
			Type:  "error",
			Error: err.Error(),
		})
		return
	}
	s.NotifyHostsChanged()
	writeNDJSONFrame(w, flusher, &mu, hostsConnectSSHFrame{
		Type:      "done",
		Origin:    done.Origin,
		Name:      done.Name,
		Transport: done.Transport,
		Warning:   done.Warning,
	})
}

type hostsBootstrapEnvelope struct {
	OK     bool `json:"ok"`
	Result *struct {
		Name      string          `json:"name"`
		URL       string          `json:"url"`
		Transport hosts.Transport `json:"transport"`
		Warning   string          `json:"warning"`
	} `json:"result"`
	Error *struct {
		Message string `json:"message"`
	} `json:"error"`
}

func (s *Server) runHostsConnectSSH(ctx context.Context, target string, emit func(line string)) (hostsConnectSSHDone, error) {
	selfPath, err := resolveSelfPathFn()
	if err != nil {
		return hostsConnectSSHDone{}, errors.New("could not determine executable path")
	}

	stdout, stderr, err := runSelfStreaming(ctx, emit, selfPath, "hosts", "bootstrap", target, "--json")

	var env hostsBootstrapEnvelope
	if trimmed := strings.TrimSpace(stdout); trimmed != "" {
		_ = json.Unmarshal([]byte(trimmed), &env)
	}

	if err != nil {
		if env.Error != nil && env.Error.Message != "" {
			return hostsConnectSSHDone{}, errors.New(env.Error.Message)
		}
		msg := lastLines(stderr, 8)
		if msg == "" {
			msg = err.Error()
		}
		return hostsConnectSSHDone{}, errors.New(msg)
	}

	if !env.OK || env.Result == nil || env.Result.URL == "" {
		return hostsConnectSSHDone{}, errors.New("hosts bootstrap completed without returning a host URL")
	}

	origin := env.Result.URL
	if norm, normErr := hosts.NormalizeOrigin(origin); normErr == nil {
		origin = norm
	}
	transport := env.Result.Transport
	if transport == "" {
		transport = hosts.ClassifyTransport(origin)
	}
	name := env.Result.Name
	if name == "" {
		if def, dErr := hosts.DefaultNameFromTarget(target); dErr == nil {
			name = def
		} else {
			name = target
		}
	}

	return hostsConnectSSHDone{
		Origin:    origin,
		Name:      name,
		Transport: transport,
		Warning:   env.Result.Warning,
	}, nil
}

func runSelfStreaming(ctx context.Context, onStderrLine func(string), selfPath string, args ...string) (string, string, error) {
	cmd := exec.CommandContext(ctx, selfPath, args...)
	var stdout strings.Builder
	cmd.Stdout = &stdout
	stderrPipe, err := cmd.StderrPipe()
	if err != nil {
		return "", "", err
	}
	if err := cmd.Start(); err != nil {
		return "", "", err
	}
	var stderr strings.Builder
	scanner := bufio.NewScanner(stderrPipe)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for scanner.Scan() {
		line := scanner.Text()
		stderr.WriteString(line)
		stderr.WriteByte('\n')
		if trimmed := strings.TrimSpace(line); trimmed != "" && onStderrLine != nil {
			onStderrLine(trimmed)
		}
	}
	scanErr := scanner.Err()
	err = cmd.Wait()
	if err == nil && scanErr != nil {
		err = scanErr
	}
	return stdout.String(), stderr.String(), err
}

func lastLines(s string, max int) string {
	var lines []string
	for _, raw := range strings.Split(s, "\n") {
		if trimmed := strings.TrimSpace(raw); trimmed != "" {
			lines = append(lines, trimmed)
		}
	}
	if len(lines) > max {
		lines = lines[len(lines)-max:]
	}
	return strings.Join(lines, "\n")
}
