package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"

	"rk/internal/gigfacts"
	"rk/internal/gigsettings"
	"rk/internal/tmux"
)

// gig_presets.go — the Settings > Agents routes over gig's preset, role, CLI
// and model commands. Reads are GET and re-run gig every time; every write is
// POST (Constitution IX), is validated before any exec, and answers with a
// preset list refresh. A gig refusal carries gig's message and optional field.

// gigSettingsClient returns the injected gig wrapper, or the real one.
func (s *Server) gigSettingsClient() *gigsettings.Client {
	if s.gigSettings != nil {
		return s.gigSettings
	}
	return gigsettings.NewClient()
}

// writeGigError maps a gigsettings error to its status: validation and gig
// refusals → 400, a usage error (hexokit's bug) → 500, gig failing to answer
// or a half-finished multi-step write → 502, gig missing → 503.
func (s *Server) writeGigError(w http.ResponseWriter, err error) {
	var ve *gigsettings.ValidationError
	var re *gigsettings.RefusedError
	var ue *gigsettings.UsageError
	var un *gigsettings.UnavailableError
	var pe *gigsettings.PartialWriteError
	var be *gigsettings.BindingsError
	switch {
	case errors.As(err, &ve):
		writeError(w, http.StatusBadRequest, ve.Msg)
	case errors.As(err, &re):
		body := struct {
			Error string `json:"error"`
			Field string `json:"field,omitempty"`
		}{Error: re.Message, Field: re.Field}
		writeJSON(w, http.StatusBadRequest, body)
	case errors.As(err, &ue):
		s.logger.Error("gig rejected hexokit's usage", "message", ue.Message)
		writeError(w, http.StatusInternalServerError, ue.Message)
	case errors.As(err, &pe):
		s.logger.Warn("gig preset operation stopped part-way", "failed", pe.Failed, "landed", pe.Landed, "stderr", pe.Stderr)
		writeJSON(w, http.StatusBadGateway, partialWriteBody{Error: pe.Error(), Landed: pe.Landed, Failed: pe.Failed})
	case errors.As(err, &be):
		s.logger.Warn("agent-preset option listing failed", "error", be.Err)
		writeError(w, http.StatusBadGateway, be.Error())
	case errors.As(err, &un):
		s.logger.Warn("gig did not answer", "error", un.Msg)
		writeError(w, http.StatusBadGateway, un.Msg)
	case errors.Is(err, gigsettings.ErrNotInstalled):
		writeError(w, http.StatusServiceUnavailable, "gig is not installed on this host")
	default:
		s.logger.Error("gig settings failed", "error", err)
		writeError(w, http.StatusInternalServerError, "gig settings failed")
	}
}

func (s *Server) respondGigWrite(w http.ResponseWriter, doc *gigsettings.WriteResult, err error) {
	if err != nil {
		s.writeGigError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, doc)
}

// decodeGigBody decodes a JSON request body into v, answering 400 itself.
func decodeGigBody(w http.ResponseWriter, r *http.Request, v any) bool {
	if err := json.NewDecoder(r.Body).Decode(v); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON body")
		return false
	}
	return true
}

// handleGetGigPresets returns gig's presets, roles and CLIs plus the machine
// default; {"installed": false} when gig is missing.
// GET /api/gig/presets
func (s *Server) handleGetGigPresets(w http.ResponseWriter, r *http.Request) {
	doc, err := s.gigSettingsClient().List(r.Context())
	if err != nil {
		s.writeGigError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, doc)
}

// handleShowGigPreset returns gig's document for one preset.
// GET /api/gig/presets/show?name=<preset>
func (s *Server) handleShowGigPreset(w http.ResponseWriter, r *http.Request) {
	def, err := s.gigSettingsClient().Show(r.Context(), r.URL.Query().Get("name"))
	if err != nil {
		s.writeGigError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, def)
}

// handleGetGigModels returns gig's cached and definition model lists.
// GET /api/gig/models
func (s *Server) handleGetGigModels(w http.ResponseWriter, r *http.Request) {
	doc, err := s.gigSettingsClient().Models(r.Context())
	s.respondGigModels(w, doc, err)
}

// SetGigFactsRefresher wires the daemon's agent-CLI facts reload into the
// Settings > Agents refresh action. Nil is a no-op (partially wired servers).
func (s *Server) SetGigFactsRefresher(fn func(context.Context) error) {
	s.gigFactsRefresh = fn
}

// handleRefreshGigModels runs gig's model discovery, updating its cache, and
// then reloads the agent-CLI facts so a hand-edited definition takes effect
// without a daemon restart. The facts reload never changes the response body.
// POST /api/gig/models/refresh
func (s *Server) handleRefreshGigModels(w http.ResponseWriter, r *http.Request) {
	doc, err := s.gigSettingsClient().RefreshModels(r.Context())
	if s.gigFactsRefresh != nil {
		if ferr := s.gigFactsRefresh(r.Context()); ferr != nil {
			s.logger.Warn("agent CLI facts refresh failed", "error", ferr)
		}
	}
	s.respondGigModels(w, doc, err)
}

func (s *Server) respondGigModels(w http.ResponseWriter, doc *gigsettings.ModelsDocument, err error) {
	if err != nil {
		s.writeGigError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, doc)
}

// handlePutGigPreset replaces one user preset with the whole body.
// POST /api/gig/presets/put ← {"name": "mine", "preset": {"description": "...", "extends": "claude", "roles": {"review": {"cli": "codex"}}}}
func (s *Server) handlePutGigPreset(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name   string                 `json:"name"`
		Preset gigsettings.PresetBody `json:"preset"`
	}
	if !decodeGigBody(w, r, &body) {
		return
	}
	doc, err := s.gigSettingsClient().Put(r.Context(), body.Name, body.Preset)
	s.respondGigWrite(w, doc, err)
}

// handleDuplicateGigPreset copies a listed preset (shipped or yours) to a new
// user preset carrying the given description.
// POST /api/gig/presets/duplicate ← {"from": "claude-codex", "to": "night", "description": "..."}
func (s *Server) handleDuplicateGigPreset(w http.ResponseWriter, r *http.Request) {
	var body struct {
		From        string `json:"from"`
		To          string `json:"to"`
		Description string `json:"description"`
	}
	if !decodeGigBody(w, r, &body) {
		return
	}
	doc, err := s.gigSettingsClient().Duplicate(r.Context(), body.From, body.To, body.Description)
	s.respondGigWrite(w, doc, err)
}

// handleRenameGigPreset renames one of your presets; every workspace, group
// and tab option naming the old name follows it (gig repoints its own machine
// default).
// POST /api/gig/presets/rename ← {"from": "night", "to": "late"}
func (s *Server) handleRenameGigPreset(w http.ResponseWriter, r *http.Request) {
	var body struct {
		From string `json:"from"`
		To   string `json:"to"`
	}
	if !decodeGigBody(w, r, &body) {
		return
	}
	doc, err := s.gigSettingsClient().Rename(r.Context(), body.From, body.To, s.presetBindings())
	s.afterPresetBindingsChange(err)
	s.respondGigWrite(w, doc, err)
}

// handleDeleteGigPreset removes one of your presets; every workspace, group
// and tab option naming it is cleared (gig clears its own machine default).
// POST /api/gig/presets/delete ← {"name": "night"}
func (s *Server) handleDeleteGigPreset(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name string `json:"name"`
	}
	if !decodeGigBody(w, r, &body) {
		return
	}
	doc, err := s.gigSettingsClient().Delete(r.Context(), body.Name, s.presetBindings())
	s.afterPresetBindingsChange(err)
	s.respondGigWrite(w, doc, err)
}

// handleUseGigPreset sets the machine default; null clears it.
// POST /api/gig/presets/use ← {"name": "claude-codex"} | {"name": null}
func (s *Server) handleUseGigPreset(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name *string `json:"name"`
	}
	if !decodeGigBody(w, r, &body) {
		return
	}
	name := ""
	if body.Name != nil {
		name = *body.Name
	}
	doc, err := s.gigSettingsClient().Use(r.Context(), name)
	s.respondGigWrite(w, doc, err)
}

// partialWriteBody is the 502 body of a multi-step operation that stopped at
// its first failing step: Landed are the steps already durable, Failed the one
// that did not.
type partialWriteBody struct {
	Error  string   `json:"error"`
	Landed []string `json:"landed"`
	Failed string   `json:"failed"`
}

// afterPresetBindingsChange wakes every SSE client unless the request was
// rejected before any write: set-option emits no control-mode event, so the
// repaint would otherwise wait for the safety tick.
func (s *Server) afterPresetBindingsChange(err error) {
	var ve *gigsettings.ValidationError
	var re *gigsettings.RefusedError
	var be *gigsettings.BindingsError
	if errors.As(err, &ve) || errors.As(err, &re) || errors.As(err, &be) {
		return
	}
	s.wakeAllSSE()
}

// presetBindings adapts the tmux wrappers to the workspace, group and tab
// options naming an agent preset, on every server the daemon covers.
func (s *Server) presetBindings() gigsettings.PresetBindings {
	return tmuxPresetBindings{s: s}
}

type tmuxPresetBindings struct{ s *Server }

// List reads every server's workspace option, then each group's option and
// each of that group's tabs. A tab seen through two grouped sessions is listed
// once. A server that vanished mid-listing is skipped.
func (b tmuxPresetBindings) List(ctx context.Context) ([]gigsettings.PresetBinding, error) {
	servers, err := b.s.tmux.ListServers(ctx)
	if err != nil {
		return nil, err
	}
	var out []gigsettings.PresetBinding
	for _, server := range servers {
		name, err := b.s.tmux.GetServerAgentPreset(ctx, server)
		if err != nil {
			return nil, fmt.Errorf("read workspace %s: %w", server, err)
		}
		if name != "" {
			out = append(out, gigsettings.PresetBinding{Server: server, Preset: name})
		}
		sessions, err := b.s.tmux.ListSessions(ctx, server)
		if err != nil {
			if tmux.IsServerGone(err) {
				continue
			}
			return nil, fmt.Errorf("list groups on %s: %w", server, err)
		}
		seen := map[string]bool{}
		for _, si := range sessions {
			if si.AgentPreset != "" {
				out = append(out, gigsettings.PresetBinding{Server: server, Session: si.Name, Preset: si.AgentPreset})
			}
			windows, err := b.s.tmux.ListWindows(ctx, si.Name, server)
			if err != nil {
				if tmux.IsServerGone(err) {
					continue
				}
				return nil, fmt.Errorf("list tabs of %s on %s: %w", si.Name, server, err)
			}
			for _, w := range windows {
				if w.AgentPreset == "" || seen[w.WindowID] {
					continue
				}
				seen[w.WindowID] = true
				out = append(out, gigsettings.PresetBinding{Server: server, Session: si.Name, WindowID: w.WindowID, Preset: w.AgentPreset})
			}
		}
	}
	return out, nil
}

func (b tmuxPresetBindings) Set(ctx context.Context, pb gigsettings.PresetBinding, name string) error {
	switch {
	case pb.WindowID != "":
		return b.s.tmux.SetWindowAgentPreset(ctx, pb.Server, pb.WindowID, name)
	case pb.Session != "":
		return b.s.tmux.SetSessionAgentPreset(pb.Session, name, pb.Server)
	}
	return b.s.tmux.SetServerAgentPreset(ctx, pb.Server, name)
}

func (b tmuxPresetBindings) Clear(ctx context.Context, pb gigsettings.PresetBinding) error {
	switch {
	case pb.WindowID != "":
		return b.s.tmux.UnsetWindowAgentPreset(ctx, pb.Server, pb.WindowID)
	case pb.Session != "":
		return b.s.tmux.UnsetSessionAgentPreset(pb.Session, pb.Server)
	}
	return b.s.tmux.UnsetServerAgentPreset(ctx, pb.Server)
}

// SetGigFacts wires the daemon's agent-CLI facts behind the capability gates
// (fork, closed-resume, operator transcript availability). Nil is the
// unwired state: nothing is locatable, resumable or forkable.
func (s *Server) SetGigFacts(f func() gigfacts.Facts) { s.gigFacts = f }

// SetChatLocator wires the daemon's gig chat locator behind the operator
// transcript paths. Nil resolves nothing (the test router).
func (s *Server) SetChatLocator(l *gigfacts.ChatLocator) { s.chatLocator = l }

// SetGigMissing wires the daemon's gig-missing signal (its facts store's last
// refresh outcome). Nil is the unwired state: absence of a capability is
// reported as such, never as a missing gig.
func (s *Server) SetGigMissing(f func() bool) { s.gigMissing = f }
