package api

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"

	"rk/internal/settings"
	"rk/internal/tailnet"
)

type tailscaleLoginRequest struct {
	AuthKey string `json:"authKey"`
}

func (s *Server) defaultTailscaleStatus(cur settings.Settings) tailnet.Status {
	desired := cur.TailscaleHostname
	if desired == "" {
		desired = tailnet.DefaultHostname(s.hostname)
	}
	return tailnet.Status{
		State:               tailnet.StateOff,
		Enabled:             cur.TailscaleEnabled,
		DesiredHostname:     desired,
		AllowTailnetMembers: cur.TailscaleAllowTailnetMembers,
	}
}

func (s *Server) handleTailscaleStatus(w http.ResponseWriter, r *http.Request) {
	if s.tailnet == nil {
		writeJSON(w, http.StatusOK, s.defaultTailscaleStatus(settings.Load()))
		return
	}
	writeJSON(w, http.StatusOK, s.tailnet.Status())
}

func (s *Server) handleTailscaleLogin(w http.ResponseWriter, r *http.Request) {
	var req tailscaleLoginRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil && !errors.Is(err, io.EOF) {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	if !settings.Load().TailscaleEnabled {
		writeError(w, http.StatusConflict, "tailscale is disabled")
		return
	}
	if s.tailnet == nil {
		writeError(w, http.StatusServiceUnavailable, "tailscale manager unavailable")
		return
	}
	st, err := s.tailnet.Login(r.Context(), strings.TrimSpace(req.AuthKey))
	if errors.Is(err, tailnet.ErrDisabled) {
		writeError(w, http.StatusConflict, err.Error())
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.SetTailscaleStatus(st)
	writeJSON(w, http.StatusOK, st)
}

func (s *Server) handleTailscaleLogout(w http.ResponseWriter, r *http.Request) {
	var st tailnet.Status
	if s.tailnet != nil {
		var err error
		st, err = s.tailnet.Logout(r.Context())
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
	} else {
		st = s.defaultTailscaleStatus(settings.Load())
		st.Enabled = false
	}

	if err := settings.Update(func(next *settings.Settings) (bool, error) {
		next.TailscaleEnabled = false
		return true, nil
	}); err != nil {
		s.logger.Error("tailscale logout: failed to persist settings", "error", err)
		writeError(w, http.StatusInternalServerError, "failed to save settings")
		return
	}

	s.SetTailscaleStatus(st)
	writeJSON(w, http.StatusOK, st)
}

func (s *Server) handleTailscaleRename(w http.ResponseWriter, r *http.Request) {
	var raw map[string]json.RawMessage
	if err := json.NewDecoder(r.Body).Decode(&raw); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	rawHost, ok := raw["hostname"]
	if !ok {
		writeError(w, http.StatusBadRequest, `body must include "hostname"`)
		return
	}
	var hostname string
	if string(rawHost) != "null" {
		if err := json.Unmarshal(rawHost, &hostname); err != nil {
			writeError(w, http.StatusBadRequest, "hostname must be a string or null")
			return
		}
		hostname = strings.TrimSpace(hostname)
	}
	if hostname != "" {
		if msg := tailnet.ValidateHostname(hostname); msg != "" {
			writeError(w, http.StatusBadRequest, msg)
			return
		}
	}

	var updated settings.Settings
	if err := settings.Update(func(next *settings.Settings) (bool, error) {
		next.TailscaleHostname = hostname
		updated = *next
		return true, nil
	}); err != nil {
		s.logger.Error("tailscale rename: failed to persist settings", "error", err)
		writeError(w, http.StatusInternalServerError, "failed to save settings")
		return
	}

	var st tailnet.Status
	if s.tailnet != nil {
		var err error
		st, err = s.tailnet.Rename(r.Context(), hostname)
		if err != nil {
			s.logger.Warn("tailscale rename: live apply failed", "error", err)
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
	} else {
		st = s.defaultTailscaleStatus(updated)
	}

	s.SetTailscaleStatus(st)
	writeJSON(w, http.StatusOK, st)
}

func (s *Server) handleTailscaleRetry(w http.ResponseWriter, r *http.Request) {
	if !settings.Load().TailscaleEnabled {
		writeError(w, http.StatusConflict, "tailscale is disabled")
		return
	}
	if s.tailnet == nil {
		writeError(w, http.StatusServiceUnavailable, "tailscale manager unavailable")
		return
	}
	st, err := s.tailnet.Retry(r.Context())
	if errors.Is(err, tailnet.ErrDisabled) {
		writeError(w, http.StatusConflict, err.Error())
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.SetTailscaleStatus(st)
	writeJSON(w, http.StatusOK, st)
}

// applyTailscaleSettings reconciles live tsnet state after a validated
// POST /api/settings patch writes any tailscale.* key. Best-effort: errors
// never fail the settings response, and event: tailscale carries the outcome.
func (s *Server) applyTailscaleSettings(ctx context.Context, current settings.Settings) {
	if s.tailnet == nil {
		return
	}
	s.tailnet.ApplyConfig(ctx, tailnetConfigFromSettings(current))
	s.SetTailscaleStatus(s.tailnet.Status())
}

func tailnetConfigFromSettings(s settings.Settings) tailnet.Config {
	return tailnet.Config{
		Enabled:             s.TailscaleEnabled,
		Hostname:            s.TailscaleHostname,
		AllowTailnetMembers: s.TailscaleAllowTailnetMembers,
		ControlURL:          s.TailscaleControlURL,
	}
}
