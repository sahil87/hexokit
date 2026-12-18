package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"

	"hexokit/internal/config"
	"hexokit/internal/riff"
	"hexokit/internal/settings"
	"hexokit/internal/tmux"
	"hexokit/internal/validate"
)

// riff.go — the web-UI agent-spawn surface (260713-sbk1). It surfaces the
// extracted internal/riff engine as two endpoints:
//
//   - POST /api/riff           — spawn a riff window (worktree + tmux window +
//                                agent launcher) in the target session's repo.
//   - GET  /api/riff/presets   — list the merged riff presets (run-kit's
//                                riff_presets: built-ins + user).
//
// Both derive the REPO ROOT from the target session's active-pane cwd (the
// daemon's own cwd is not the target repo). The engine does the wt+tmux work;
// these handlers do validation + repo-root derivation + response shaping.
//
// TIMEOUT EXCEPTION (constitution §Process Execution / code-review 5s rule):
// handleRiffSpawn is SYNCHRONOUS and its aggregate MAY exceed the 5s
// tmux-blocking review rule — `wt create` alone is a 30s build-class op. Each
// INDIVIDUAL subprocess inside the engine keeps its own bound (wt: 30s, each
// tmux call: ≤10s, fab: 10s); it is only the sum that can run long, which is
// inherent to a one-shot worktree+window+agent spawn. Documented here per the
// intake's explicit carve-out.

// riffRepoRootTimeout bounds the ListWindows call used to derive the target
// session's repo root. Dedicated (not r.Context()) because the derived root
// feeds the subsequent engine spawn — a client disconnect must not truncate it.
const riffRepoRootTimeout = 5 * time.Second

// deriveRepoRoot resolves the git repo root for a target session by inspecting
// a window's active-pane cwd: ListWindows(session) → the requested windowID
// when supplied and present, else the active window (IsActiveWindow), else the
// first window → that window's active pane (PaneInfo.IsActive, else the first
// pane) → Cwd → config.FindGitRoot. It returns both the repo root and the
// inspected cwd (so a non-repo caller can name the offending directory in its
// 400):
//
//   - (root, cwd, nil)  — cwd is inside a git repo (root is a dir containing .git)
//   - ("", cwd, nil)    — a cwd was derived but is NOT inside a git repo
//   - ("", "",  nil)    — the session has no window/pane to derive a cwd from
//     (nonexistent/empty session — the real ListWindows swallows its tmux error
//     into an empty result, so this is the practical nonexistent-session path)
//   - ("", "",  err)    — the tmux read itself failed (infrastructure error)
func deriveRepoRoot(ctx context.Context, ops TmuxOps, server, session, windowID string) (string, string, error) {
	windows, err := ops.ListWindows(ctx, session, server)
	if err != nil {
		return "", "", err
	}
	if len(windows) == 0 {
		return "", "", nil
	}

	// Pick the requested window when supplied and found, else the active window,
	// else the first.
	win := windows[0]
	matched := false
	if windowID != "" {
		for _, w := range windows {
			if w.WindowID == windowID {
				win = w
				matched = true
				break
			}
		}
	}
	if !matched {
		for _, w := range windows {
			if w.IsActiveWindow {
				win = w
				break
			}
		}
	}

	cwd := windowCwd(win)
	if cwd == "" {
		return "", "", nil
	}
	return config.FindGitRoot(cwd), cwd, nil
}

// windowCwd picks a window's working directory: the ACTIVE pane's cwd, else the
// first pane's, else the window's worktree path (the list-windows
// #{pane_current_path}). Only a NON-EMPTY pane cwd overrides the WorktreePath
// seed — a pane whose #{pane_current_path} came back blank (or an empty Panes
// slice when list-panes failed non-fatally) must fall through to WorktreePath
// rather than clobber it with "". Returns "" when no directory can be derived.
// Pure. Used by deriveRepoRoot (session-keyed, riff). Conversation forks use
// the resolved agent pane's cwd instead, which may differ from the active pane.
func windowCwd(win tmux.WindowInfo) string {
	cwd := win.WorktreePath
	if len(win.Panes) > 0 {
		if first := win.Panes[0].Cwd; first != "" {
			cwd = first
		}
		for _, p := range win.Panes {
			if p.IsActive {
				if p.Cwd != "" {
					cwd = p.Cwd
				}
				break
			}
		}
	}
	return cwd
}

// handleRiffSpawn spawns a riff window in the target session's repo.
//
//	POST /api/riff?server=<name>
//	body: {"task"?: string, "riff_preset"?: string, "session": string,
//	       "where"?: "worktree"|"checkout", "worktreeName"?: string, "role"?: string,
//	       "agent_preset"?: string}
//	200: {"server","session","window","windowId"}
//	400: invalid session; unknown where; worktreeName+checkout; forbidden
//	     worktreeName/role chars; non-repo cwd; unknown riff preset; an
//	     agent_preset failing the identifier allowlist, unknown to fab's list in
//	     the session's repo (or fab too old to list presets); or a legacy
//	     "preset" that disagrees with "riff_preset" (nothing created)
//
// The legacy body field "preset" is read when "riff_preset" is absent and is
// accepted alongside it only when the two agree.
//
// See the file header for the documented 5s-review-rule timeout exception.
func (s *Server) handleRiffSpawn(w http.ResponseWriter, r *http.Request) {
	server := serverFromRequest(r)
	if rejectDaemonWorkspaceCreate(w, server) {
		return
	}

	var body struct {
		Task           string `json:"task"`
		RiffPreset     string `json:"riff_preset"`
		LegacyPreset   string `json:"preset"`
		Session        string `json:"session"`
		WindowID       string `json:"windowId"`
		Where          string `json:"where"`
		WorktreeName   string `json:"worktreeName"`
		WorktreeBase   string `json:"worktreeBase"`
		WorktreeFetch  bool   `json:"worktreeFetch"`
		WorktreeBranch string `json:"worktreeBranch"`
		CheckoutBranch string `json:"checkoutBranch"`
		WorktreePR     string `json:"worktreePr"`
		WorktreeTemp   string `json:"worktreeTemp"`
		WorktreeNoInit bool   `json:"worktreeNoInit"`
		WorktreeInit   bool   `json:"worktreeInit"`
		Cwd            string `json:"cwd"`
		Role           string `json:"role"`
		AgentPreset    string `json:"agent_preset"`
		Kind           string `json:"kind"`
		Detached       bool   `json:"detached"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON body")
		return
	}
	if errMsg := validate.ValidateName(body.Session, "Session name"); errMsg != "" {
		writeError(w, http.StatusBadRequest, errMsg)
		return
	}
	if body.WindowID != "" {
		if errMsg := validate.ValidateWindowID(body.WindowID, "Window ID"); errMsg != "" {
			writeError(w, http.StatusBadRequest, errMsg)
			return
		}
	}
	riffPreset := body.RiffPreset
	if riffPreset == "" {
		riffPreset = body.LegacyPreset
	} else if body.LegacyPreset != "" && body.LegacyPreset != riffPreset {
		writeError(w, http.StatusBadRequest, "riff_preset and preset disagree")
		return
	}
	kind, err := riff.ParseSpawnKind(body.Kind)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if kind == riff.SpawnKindShell {
		if body.Task != "" || riffPreset != "" || body.Role != "" || body.AgentPreset != "" {
			writeError(w, http.StatusBadRequest, "kind \"shell\" cannot be combined with task, riff_preset, role, or agent_preset")
			return
		}
	}
	// Validate the mockup-v2 fields BEFORE deriving the repo root or touching any
	// subprocess (constitution §I — nothing is created on a 400). where/
	// worktreeName/role are all optional and additive over the shipped body.
	where := body.Where
	if where == "" {
		where = "worktree"
	}
	if where != "worktree" && where != "checkout" {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("Invalid where %q — must be \"worktree\" or \"checkout\"", body.Where))
		return
	}
	if body.WorktreeName != "" {
		if where == "checkout" {
			writeError(w, http.StatusBadRequest, "worktreeName has no meaning with where=\"checkout\" — omit it or use where=\"worktree\"")
			return
		}
		if errMsg := validate.ValidateWorktreeName(body.WorktreeName); errMsg != "" {
			writeError(w, http.StatusBadRequest, errMsg)
			return
		}
	}
	wtParams := wtSpawnParams{
		WorktreeBase:   body.WorktreeBase,
		WorktreeFetch:  body.WorktreeFetch,
		WorktreeBranch: body.WorktreeBranch,
		CheckoutBranch: body.CheckoutBranch,
		WorktreePR:     body.WorktreePR,
		WorktreeTemp:   body.WorktreeTemp,
		WorktreeNoInit: body.WorktreeNoInit,
		WorktreeInit:   body.WorktreeInit,
		Cwd:            body.Cwd,
	}
	if errMsg := validateWtSpawnParams(where, wtParams); errMsg != "" {
		writeError(w, http.StatusBadRequest, errMsg)
		return
	}
	if body.Role != "" {
		if errMsg := validate.ValidateRole(body.Role); errMsg != "" {
			writeError(w, http.StatusBadRequest, errMsg)
			return
		}
	}
	if body.AgentPreset != "" {
		if errMsg := validate.ValidateAgentPresetName(body.AgentPreset); errMsg != "" {
			writeError(w, http.StatusBadRequest, errMsg)
			return
		}
	}

	ctx, cancel := context.WithTimeout(context.Background(), riffRepoRootTimeout)
	repoRoot, cwd, err := deriveRepoRoot(ctx, s.tmux, server, body.Session, body.WindowID)
	cancel()
	if err != nil {
		// A tmux read failure for a named session is most likely a
		// nonexistent/gone session (client-correctable), not a server fault.
		writeError(w, http.StatusBadRequest, riffSessionReadErrorMsg(body.Session, err))
		return
	}
	if repoRoot == "" {
		writeError(w, http.StatusBadRequest, riffNonRepoMsg(body.Session, cwd, "riff needs a repo to create a worktree. Open the session in a git checkout and try again."))
		return
	}
	if where == "checkout" && wtParams.Cwd != "" {
		verifyCtx, verifyCancel := context.WithTimeout(context.Background(), wtOptionGitTimeout)
		verifiedCwd, errMsg := verifyRepoWorktreeCwd(verifyCtx, repoRoot, wtParams.Cwd)
		verifyCancel()
		if errMsg != "" {
			writeError(w, http.StatusBadRequest, errMsg)
			return
		}
		repoRoot = verifiedCwd
	}
	// An explicit pick must name a preset gig lists in this repo (or "none"):
	// checked before the engine creates anything. Absent, the engine resolves
	// the group's then the workspace's option itself.
	if body.AgentPreset != "" {
		if status, msg := s.checkPresetMembership(r.Context(), body.AgentPreset, repoRoot); msg != "" {
			writeError(w, status, msg)
			return
		}
	}

	// Guard the optional engine (NewTestRouter leaves it nil; only NewProdRouter /
	// NewTestRouterWithRiff wire one). Mirrors the prStatus nil-safe house pattern
	// — an unwired engine is a server misconfiguration (500), not a client fault.
	if s.riff == nil {
		writeError(w, http.StatusInternalServerError, "Riff engine not configured")
		return
	}

	// The engine runs the full worktree → window → agent pipeline synchronously
	// (see the file-header timeout exception). Use a background context bounded
	// by the aggregate of the engine's own per-subprocess timeouts rather than
	// r.Context(), so a client disconnect never orphans a half-created worktree.
	engineCtx, engineCancel := context.WithTimeout(context.Background(), riffSpawnTimeout)
	defer engineCancel()

	opts := riff.Options{
		Server:       server,
		Session:      body.Session,
		RepoRoot:     repoRoot,
		Task:         body.Task,
		RiffPreset:   riffPreset,
		Where:        where,
		WorktreeName: body.WorktreeName,
		Role:         body.Role,
		AgentPreset:  body.AgentPreset,
		Kind:         kind,
		Detached:     body.Detached,
	}
	if where == "worktree" {
		applyWtSpawnParams(engineCtx, repoRoot, &opts, wtParams)
		if !wtParams.hasExplicitStartPoint() {
			// Branch the new worktree from the commit the source checkout is on, so
			// launching from a linked worktree cuts off that worktree's HEAD rather
			// than whatever HEAD wt might resolve against the main repo.
			base, err := resolveHeadCommit(engineCtx, repoRoot)
			if err != nil {
				writeError(w, http.StatusInternalServerError, err.Error())
				return
			}
			opts.WorktreeBase = base
		}
	}
	res, err := s.riff.Spawn(engineCtx, opts)
	if err != nil {
		writeError(w, riffStatusForError(err), err.Error())
		return
	}

	writeJSON(w, http.StatusOK, map[string]string{
		"server":   res.Server,
		"session":  res.Session,
		"window":   res.WindowName,
		"windowId": res.WindowID,
	})
}

// riffSpawnTimeout bounds the whole engine spawn. Sized above the sum of the
// engine's worst-case subprocess timeouts (wt 30s + a handful of ≤10s tmux
// calls + fab 10s) so a healthy spawn never trips it; it exists only to cap a
// wedged subprocess chain.
const riffSpawnTimeout = 90 * time.Second

// loadRiffPresets is the preset-source seam for the presets endpoint
// (production: the settings-backed merged view) — tests inject a fixed table
// without touching the config root.
var loadRiffPresets = settings.LoadRiffPresets

// handleRiffPresets lists the riff presets the spawn dialog offers.
//
//	GET /api/riff/presets?server=<name>&session=<name>
//	200: {"riff_presets":[{"name","layout","paneCount"}], "roles":[...],
//	      "agent_presets"?:[...], "agent_preset_inherited"?:{"name","from"}}
//	     (presets come from run-kit's riff_presets — the built-ins plus user
//	     entries in ~/.config/hexokit/config.yaml — never empty; every row is
//	     one skill pane: layout "", paneCount 1; roles is the role names
//	     `gig role ls` lists, [] when gig is missing or fails;
//	     agent_presets is fab's preset list resolved in the session's repo,
//	     omitted when fab cannot list presets; agent_preset_inherited is what the
//	     spawn ladder would pick with no explicit pick — from "group" or
//	     "workspace" — omitted when neither option is set)
//	400: invalid session or non-repo cwd
func (s *Server) handleRiffPresets(w http.ResponseWriter, r *http.Request) {
	server := serverFromRequest(r)
	session := r.URL.Query().Get("session")
	if errMsg := validate.ValidateName(session, "Session name"); errMsg != "" {
		writeError(w, http.StatusBadRequest, errMsg)
		return
	}

	ctx, cancel := context.WithTimeout(context.Background(), riffRepoRootTimeout)
	repoRoot, cwd, err := deriveRepoRoot(ctx, s.tmux, server, session, "")
	cancel()
	if err != nil {
		writeError(w, http.StatusBadRequest, riffSessionReadErrorMsg(session, err))
		return
	}
	if repoRoot == "" {
		writeError(w, http.StatusBadRequest, riffNonRepoMsg(session, cwd, "no riff presets available."))
		return
	}

	merged := loadRiffPresets()
	presets := make([]riffPresetSummary, 0, len(merged))
	for _, p := range merged {
		presets = append(presets, riffPresetSummary{
			Name:      p.Name,
			Layout:    "",
			PaneCount: 1,
		})
	}
	// roles rides this one preflight fetch so the dialog populates both
	// dropdowns without a second endpoint (constitution §IV): the role names
	// `gig role ls` lists, shipped roles first, for any repo. An empty slice
	// (never nil, so the JSON key is []) when gig is missing or fails, which
	// hides the dialog's field.
	roles := riff.ListRoles(r.Context(), repoRoot)
	resp := map[string]any{"riff_presets": presets, "roles": roles}
	s.addAgentPresetFields(r.Context(), resp, server, session, repoRoot)
	writeJSON(w, http.StatusOK, resp)
}

// addAgentPresetFields adds the dialog's agent-preset preflight data: gig's
// preset list (omitted when gig is missing or cannot list, so the dialog hides
// the field) and the inherited pick. Option read failures degrade to "unset".
func (s *Server) addAgentPresetFields(ctx context.Context, resp map[string]any, server, session, repoRoot string) {
	if presets, err := riff.ListPresets(ctx, repoRoot); err == nil {
		resp["agent_presets"] = presets
	}
	sessionOpt, _ := s.tmux.GetSessionAgentPreset(ctx, server, session)
	serverOpt, _ := s.tmux.GetServerAgentPreset(ctx, server)
	if name, from := riff.PickAgentPreset("", sessionOpt, serverOpt); name != "" {
		resp["agent_preset_inherited"] = map[string]string{"name": name, "from": from}
	}
}

// riffPresetSummary is the per-preset shape returned by GET /api/riff/presets —
// just what the dialog's dropdown needs (name + a one-line layout/paneCount
// summary).
type riffPresetSummary struct {
	Name      string `json:"name"`
	Layout    string `json:"layout"`
	PaneCount int    `json:"paneCount"`
}

// riffNonRepoMsg builds the 400 message for a session whose repo root could not
// be derived. It NAMES the offending cwd (R5: "message names the non-repo cwd")
// when one was found; when no cwd could be derived at all (an empty/nonexistent
// session), it says so instead of pointing at a blank directory. suffix is the
// caller-specific tail (spawn vs. presets).
func riffNonRepoMsg(session, cwd, suffix string) string {
	if cwd == "" {
		return fmt.Sprintf("Session %q has no active pane to derive a working directory from — %s", session, suffix)
	}
	return fmt.Sprintf("The session's working directory %q is not inside a git repository — %s", cwd, suffix)
}

// riffSessionReadErrorMsg builds the 400 message for a failed tmux read of a
// named session — most likely a nonexistent/gone session (client-correctable).
func riffSessionReadErrorMsg(session string, err error) string {
	return fmt.Sprintf("Could not read session %q (does it exist?): %v", session, err)
}

// riffStatusForError maps an engine error to an HTTP status. A validation-class
// ExitCodeError (unknown preset, invalid layout) is a 400 (client-correctable,
// nothing created); everything else (subprocess failure, etc.) is a 500.
func riffStatusForError(err error) int {
	var ece *riff.ExitCodeError
	if errors.As(err, &ece) && ece.Code == riff.ExitValidation {
		return http.StatusBadRequest
	}
	return http.StatusInternalServerError
}
