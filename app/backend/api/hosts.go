package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"runtime"
	"strings"

	"rk/internal/hosts"
	"rk/internal/remote"
	"rk/internal/settings"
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

	results := hosts.CheckAll(r.Context(), s.hostsHTTPClient, targets, hosts.DefaultCheckConcurrency)
	writeJSON(w, http.StatusOK, map[string]any{
		"results": results,
	})
}
