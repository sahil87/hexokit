package api

import (
	"context"
	"encoding/json"
	"net/http"
	"runtime"
	"time"

	"hexokit/internal/daemon/autostart"
)

// autostartProbeTimeout bounds the service-manager probe behind
// GET /api/daemon/autostart.
const autostartProbeTimeout = 10 * time.Second

// autostartMutateTimeout bounds POST /api/daemon/autostart (Linux On runs a
// 30s login-shell tmux probe plus systemctl and non-interactive loginctl/sudo).
const autostartMutateTimeout = 45 * time.Second

// autostartUnavailable is the summary of the supported:false response.
const autostartUnavailable = "unavailable"

// autostartResponse is the GET/POST /api/daemon/autostart body. Status is
// present only when supported; Error only when not.
type autostartResponse struct {
	Supported bool              `json:"supported"`
	Summary   string            `json:"summary"`
	Status    *autostart.Status `json:"status,omitempty"`
	Error     string            `json:"error,omitempty"`
}

type autostartSetRequest struct {
	Enabled *bool `json:"enabled"`
}

// handleDaemonAutostart serves the daemon autostart state. An unresolvable
// backend or a failed probe is data (200, supported:false) so the UI can
// render it.
func (s *Server) handleDaemonAutostart(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), autostartProbeTimeout)
	defer cancel()

	probe := s.autostartStatusFn
	if probe == nil {
		probe = productionAutostartStatus
	}
	st, err := probe(ctx)
	if err != nil {
		writeJSON(w, http.StatusOK, autostartResponse{Summary: autostartUnavailable, Error: err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, autostartResponse{Supported: true, Summary: st.Summary(), Status: &st})
}

// handleDaemonAutostartPost enables or disables OS-level daemon autostart
// through the host's service manager (systemd on Linux, LaunchAgent on macOS)
// and returns the refreshed autostart status. Mutations run non-interactively
// so Linux never blocks on a TTY sudo prompt inside the daemon's tmux pane.
func (s *Server) handleDaemonAutostartPost(w http.ResponseWriter, r *http.Request) {
	var req autostartSetRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	if req.Enabled == nil {
		writeError(w, http.StatusBadRequest, `body must include boolean "enabled"`)
		return
	}

	s.autostartMu.Lock()
	defer s.autostartMu.Unlock()

	ctx, cancel := context.WithTimeout(r.Context(), autostartMutateTimeout)
	defer cancel()

	setter := s.autostartSetFn
	if setter == nil {
		setter = productionAutostartSet
	}
	st, err := setter(ctx, *req.Enabled)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, autostartResponse{Supported: true, Summary: st.Summary(), Status: &st})
}

func productionAutostartStatus(ctx context.Context) (autostart.Status, error) {
	b, err := autostart.For(runtime.GOOS)
	if err != nil {
		return autostart.Status{}, err
	}
	return b.Status(ctx)
}

func productionAutostartSet(ctx context.Context, enabled bool) (autostart.Status, error) {
	b, err := autostart.For(runtime.GOOS)
	if err != nil {
		return autostart.Status{}, err
	}
	if enabled {
		if _, err := b.On(ctx, autostart.OnOptions{NonInteractive: true}); err != nil {
			return autostart.Status{}, err
		}
	} else {
		if _, err := b.Off(ctx); err != nil {
			return autostart.Status{}, err
		}
	}
	return b.Status(ctx)
}
