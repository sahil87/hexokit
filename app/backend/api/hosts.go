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

	"rk/internal/hosts"
	"rk/internal/remote"
	"rk/internal/settings"
	"rk/internal/validate"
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
	Target       string          `json:"target,omitempty"`
	Transport    hosts.Transport `json:"transport"`
	Source       string          `json:"source"`
	ReadOnly     bool            `json:"readOnly"`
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

func (s *Server) hostsPath() (string, error) {
	if s.hostsPathFn != nil {
		return s.hostsPathFn()
	}
	return hosts.DefaultPath()
}

func (s *Server) remotesPath() (string, error) {
	if s.remotesPathFn != nil {
		return s.remotesPathFn()
	}
	return remote.DefaultPath()
}

func (s *Server) loadRemotesBestEffort() remote.File {
	path, err := s.remotesPath()
	if err != nil {
		s.logger.Warn("hosts: failed to resolve remotes.yaml path", "error", err)
		return remote.File{}
	}
	rf, err := remote.Load(path)
	if err != nil {
		s.logger.Warn("hosts: failed to load remotes.yaml", "path", path, "error", err)
		return remote.File{}
	}
	return rf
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
		Source:       "hosts",
		ReadOnly:     false,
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

	rf := s.loadRemotesBestEffort()
	entries := make([]hostListEntry, 0, len(hf.Hosts)+len(rf.Remotes))
	for _, h := range hf.Hosts {
		entries = append(entries, toHostListEntry(h))
	}
	for _, rem := range rf.Remotes {
		entries = append(entries, hostListEntry{
			Name:      rem.Name,
			URL:       rem.Origin(),
			Target:    rem.Target,
			Transport: hosts.TransportSSH,
			Source:    "remotes",
			ReadOnly:  true,
		})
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

	selfCanonical := s.canonicalURL()
	selfOrigins := s.selfOrigins()

	var (
		probed          bool
		remoteCanonical string
		warning         string
	)
	if !req.NoProbe {
		info, _, probeErr := hosts.Probe(r.Context(), s.hostsHTTPClient, origin)
		if probeErr == nil {
			probed = true
			remoteCanonical = info.CanonicalURL
			if hosts.IsSelf(origin, remoteCanonical, selfCanonical, selfOrigins) {
				writeError(w, http.StatusConflict, fmt.Sprintf("refusing to add this host (%s) to itself", origin))
				return
			}
			if name == "" {
				derived, derr := hosts.DeriveName(info)
				if derr != nil {
					writeError(w, http.StatusBadRequest, derr.Error())
					return
				}
				name = derived
			}
		} else {
			if name == "" {
				writeError(w, http.StatusBadGateway, fmt.Sprintf("could not reach %s/api/health (%v); provide a name to add while offline", origin, probeErr))
				return
			}
			if hosts.IsSelf(origin, "", selfCanonical, selfOrigins) {
				writeError(w, http.StatusConflict, fmt.Sprintf("refusing to add this host (%s) to itself", origin))
				return
			}
			warning = fmt.Sprintf("could not reach %s/api/health (%v); saved without probing", origin, probeErr)
		}
	} else if hosts.IsSelf(origin, "", selfCanonical, selfOrigins) {
		writeError(w, http.StatusConflict, fmt.Sprintf("refusing to add this host (%s) to itself", origin))
		return
	}

	hPath, err := s.hostsPath()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	explicitName := strings.TrimSpace(req.Name)
	var (
		saved    hosts.Host
		existing bool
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
		return true, nil
	})
	if err != nil {
		var conflict hostConflictError
		if errors.As(err, &conflict) {
			writeError(w, http.StatusConflict, conflict.msg)
			return
		}
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	writeJSON(w, http.StatusOK, hostsAddResponse{
		Host:     toHostListEntry(saved),
		Probed:   probed,
		Existing: existing,
		Warning:  warning,
	})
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
		if rf := s.loadRemotesBestEffort(); rf.FindByName(name) != nil {
			writeError(w, http.StatusConflict, fmt.Sprintf("%q is an SSH remote — remove it with: rk remote remove %s", name, name))
			return
		}
		writeError(w, http.StatusNotFound, fmt.Sprintf("unknown host %q", name))
		return
	}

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
		rf := s.loadRemotesBestEffort()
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
			if rem := rf.FindByName(name); rem != nil {
				targets = append(targets, hosts.CheckTarget{
					Name:      rem.Name,
					URL:       rem.Origin(),
					Transport: hosts.TransportSSH,
				})
				continue
			}
			writeError(w, http.StatusNotFound, fmt.Sprintf("unknown host %q", name))
			return
		}
	}

	results := hosts.CheckAndAutoSwitch(r.Context(), s.hostsHTTPClient, hPath, targets, hosts.DefaultCheckConcurrency)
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
		if rf := s.loadRemotesBestEffort(); rf.FindByName(name) != nil {
			writeError(w, http.StatusConflict, "SSH remote URLs cannot be updated directly")
			return
		}
		writeError(w, http.StatusNotFound, fmt.Sprintf("unknown host %q", name))
		return
	}

	info, _, probeErr := hosts.Probe(r.Context(), s.hostsHTTPClient, origin)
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

	writeJSON(w, http.StatusOK, map[string]any{
		"host": toHostListEntry(updated),
	})
}

const (
	hostsConnectSSHTimeout  = 10 * time.Minute
	hostsConnectMaxBodySize = 16 * 1024
)

var hostsConnectGOOS = runtime.GOOS

type hostsConnectSSHRequest struct {
	Target    string `json:"target"`
	Tailscale bool   `json:"tailscale"`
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

	done, err := runner(runCtx, target, req.Tailscale, emit)
	if err != nil {
		writeNDJSONFrame(w, flusher, &mu, hostsConnectSSHFrame{
			Type:  "error",
			Error: err.Error(),
		})
		return
	}
	writeNDJSONFrame(w, flusher, &mu, hostsConnectSSHFrame{
		Type:      "done",
		Origin:    done.Origin,
		Name:      done.Name,
		Transport: done.Transport,
		Warning:   done.Warning,
	})
}

func (s *Server) runHostsConnectSSH(ctx context.Context, target string, tailscale bool, emit func(line string)) (hostsConnectSSHDone, error) {
	selfPath, err := resolveSelfPathFn()
	if err != nil {
		return hostsConnectSSHDone{}, errors.New("could not determine executable path")
	}

	var (
		connectArg = target
		addName    string
		addLocal   string
		argv       []string
	)
	if tailscale {
		argv = []string{selfPath, "remote", "connect", target, "--tailscale"}
	} else {
		addOut, addErr, err := runSelfBuffered(ctx, selfPath, "remote", "add", target)
		if err != nil {
			msg := lastLines(addErr, 5)
			if msg == "" {
				msg = err.Error()
			}
			return hostsConnectSSHDone{}, errors.New(msg)
		}
		addName, addLocal = parseRemoteAddOutput(addOut)
		if addName != "" {
			connectArg = addName
		}
		argv = []string{selfPath, "remote", "connect", connectArg}
	}

	var warning string
	emitWrap := func(line string) {
		if strings.HasPrefix(line, "registered ") && strings.Contains(line, "could not verify direct reachability") {
			warning = line
		}
		if emit != nil {
			emit(line)
		}
	}

	stdout, stderr, err := runSelfStreaming(ctx, emitWrap, argv[0], argv[1:]...)
	if err != nil {
		msg := lastLines(stderr, 8)
		if msg == "" {
			msg = err.Error()
		}
		return hostsConnectSSHDone{}, errors.New(msg)
	}

	origin := lastNonEmptyLine(stdout)
	if origin == "" {
		return hostsConnectSSHDone{}, errors.New("remote connect completed without printing an origin URL")
	}

	transport := hosts.ClassifyTransport(origin)
	name := addName
	if !tailscale && addLocal != "" && origin == addLocal {
		transport = hosts.TransportSSH
	} else if norm, normErr := hosts.NormalizeOrigin(origin); normErr == nil {
		origin = norm
		transport = hosts.ClassifyTransport(origin)
		if hPath, pErr := s.hostsPath(); pErr == nil {
			if hf, lErr := hosts.Load(hPath); lErr == nil {
				if h := hf.FindByURL(origin); h != nil {
					name = h.Name
				}
			}
		}
	}
	if name == "" {
		if def, dErr := remote.DefaultName(target); dErr == nil {
			name = def
		} else {
			name = target
		}
	}

	return hostsConnectSSHDone{
		Origin:    origin,
		Name:      name,
		Transport: transport,
		Warning:   warning,
	}, nil
}

func runSelfBuffered(ctx context.Context, selfPath string, args ...string) (string, string, error) {
	cmd := exec.CommandContext(ctx, selfPath, args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	return stdout.String(), stderr.String(), err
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

func parseRemoteAddOutput(stdout string) (name, local string) {
	for _, raw := range strings.Split(stdout, "\n") {
		line := strings.TrimSpace(raw)
		if after, ok := strings.CutPrefix(line, "Name:"); ok {
			name = strings.TrimSpace(after)
		} else if after, ok := strings.CutPrefix(line, "Local:"); ok {
			local = strings.TrimSpace(after)
		}
	}
	return name, local
}

func lastNonEmptyLine(s string) string {
	var out string
	for _, raw := range strings.Split(s, "\n") {
		if trimmed := strings.TrimSpace(raw); trimmed != "" {
			out = trimmed
		}
	}
	return out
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
