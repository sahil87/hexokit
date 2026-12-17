package snapshot

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strconv"
	"strings"

	"hexokit/internal/gigfacts"
	"hexokit/internal/shellq"
	"hexokit/internal/tmux"
	"hexokit/internal/validate"
)

// restoreOps is the tmux mutation surface the restore engine drives.
// Production wiring is ProductionRestoreOps (thin adapters over internal/tmux);
// tests inject fakes so the engine's ordering/fallback logic is unit-testable
// without a live tmux server.
type restoreOps struct {
	listSessions             func(ctx context.Context, server string) ([]tmux.SessionInfo, error)
	createSession            func(name, windowName, cwd, server string) (windowID string, bornIndex int, err error)
	createSessionWithCommand func(name, windowName, cwd, command, server string) (windowID string, bornIndex int, err error)
	createWindowAt           func(session string, index int, name, cwd, server string) (windowID string, err error)
	createWindowAtWithCommand func(session string, index int, name, cwd, command, server string) (windowID string, err error)
	// createWindowAppend creates the window after the session's current window
	// (new-window -a) — the documented fallback when the stored index is now
	// occupied (the restore engine's append posture, minus MoveWindow: a reopen
	// never renumbers a live session's neighbours).
	createWindowAppend     func(session, name, cwd, server string) (windowID string, err error)
	renumberWindow         func(session, windowID string, index int, server string) error
	splitWindow            func(windowID string, horizontal bool, cwd, server string) (paneID string, err error)
	splitWindowWithCommand func(windowID string, horizontal bool, cwd, command, server string) (paneID string, err error)
	selectLayout           func(windowID, layout, server string) error
	selectPane             func(paneID, server string) error
	selectWindow           func(session, windowID, server string) error
	setSessionColor        func(session, color, server string) error
	// setSessionAgentPreset / setServerAgentPreset re-apply the group and
	// workspace agent presets.
	setSessionAgentPreset func(session, name, server string) error
	setServerAgentPreset  func(ctx context.Context, server, name string) error
	setWindowOpts         func(ctx context.Context, windowID, server string, ops []tmux.WindowOptionOp) error
	setSessionOrder       func(ctx context.Context, server string, order []string) error
	setServerRank         func(ctx context.Context, server string, rank int) error
	// dirExists reports whether a stored pane cwd still exists on disk (a
	// deleted worktree falls back to the server default dir with a note).
	dirExists func(path string) bool
	// socketExists reports whether the target server's socket file is still
	// present on disk under tmux.SocketDir(), used to diagnose a server hung
	// on exit when session recreation fails.
	socketExists func(server string) bool
	lookPath     func(file string) (string, error)
}

// ProductionRestoreOps returns the restoreOps wired to internal/tmux.
func productionRestoreOps() restoreOps {
	return restoreOps{
		listSessions:              tmux.ListSessions,
		createSession:             tmux.CreateSessionForRestore,
		createSessionWithCommand:  tmux.CreateSessionForRestoreWithCommand,
		createWindowAt:            tmux.CreateWindowAtIndex,
		createWindowAtWithCommand: tmux.CreateWindowAtIndexWithCommand,
		// Append passes nil options: the @rk_win_* re-stamp runs as a follow-up
		// setWindowOpts once the new id is known, so it can degrade per-step.
		createWindowAppend: func(session, name, cwd, server string) (string, error) {
			return tmux.CreateWindowWithOptionsID(session, name, cwd, server, nil)
		},
		renumberWindow:         tmux.RenumberWindow,
		splitWindow:            tmux.SplitWindow,
		splitWindowWithCommand: tmux.SplitWindowWithCommand,
		selectLayout:           tmux.SelectLayout,
		selectPane:             tmux.SelectPane,
		selectWindow:           tmux.SelectWindowInSession,
		setSessionColor:        tmux.SetSessionColor,
		setSessionAgentPreset:  tmux.SetSessionAgentPreset,
		setServerAgentPreset:   tmux.SetServerAgentPreset,
		setWindowOpts:          tmux.SetWindowOptions,
		setSessionOrder:        tmux.SetSessionOrder,
		setServerRank:          tmux.SetServerRank,
		dirExists: func(path string) bool {
			info, err := os.Stat(path)
			return err == nil && info.IsDir()
		},
		socketExists: defaultSocketExists,
		lookPath:     exec.LookPath,
	}
}

func defaultSocketExists(server string) bool {
	name := server
	if name == "" {
		name = "default"
	}
	_, err := os.Stat(filepath.Join(tmux.SocketDir(), name))
	return err == nil
}

// RestoreOptions configures optional restore behavior.
type RestoreOptions struct {
	// ResumeAgents launches each pane carrying a captured, valid, resumable
	// AgentSession via `gig start session --resume <ref> --` wrapped in an
	// interactive shell with fallback (`; exec "$SHELL"`), sitting idle at
	// the composer with NO prompt sent. Non-agent commands are never run.
	ResumeAgents bool
}

// RestoredWindow is one recreated window in the restore report.
type RestoredWindow struct {
	Index int    `json:"index"`
	Name  string `json:"name"`
	Panes int    `json:"panes"`
	// FormerCommands lists each recreated pane's captured command (pane-index
	// order). Purely informational — arbitrary non-agent commands are never
	// relaunched.
	FormerCommands []string `json:"formerCommands"`
	// ResumedAgents lists each agent conversation (<cli>:<id>) launched idle at
	// the composer when RestoreOptions.ResumeAgents is true.
	ResumedAgents []string `json:"resumedAgents,omitempty"`
	// NotResumed lists captured non-resumed agent sessions or non-agent
	// commands left as fresh shells with a brief reason.
	NotResumed []string `json:"notResumed,omitempty"`
	// Notes records per-window degradations (missing cwd fallback, layout
	// apply skipped).
	Notes []string `json:"notes"`
}

// RestoredSession is one recreated session in the restore report.
type RestoredSession struct {
	Name    string           `json:"name"`
	Windows []RestoredWindow `json:"windows"`
}

// Report describes what a restore recreated and what it skipped.
type Report struct {
	Server   string            `json:"server"`
	Sessions []RestoredSession `json:"sessions"`
	// Skipped records whole units that could not be recreated.
	Skipped []string `json:"skipped"`
	// Notes records server-level degradations (options that failed to apply).
	Notes []string `json:"notes"`
}

// Restore recreates a dead server's layout from a snapshot onto the named
// server as layout-only fresh shells (ResumeAgents: false).
func Restore(ctx context.Context, server string, snap *Snapshot) (*Report, error) {
	return RestoreWithOptions(ctx, server, snap, RestoreOptions{})
}

// RestoreWithOptions recreates a dead server's layout from a snapshot onto the
// named server with the specified RestoreOptions.
func RestoreWithOptions(ctx context.Context, server string, snap *Snapshot, opts RestoreOptions) (*Report, error) {
	return restoreWithOptions(ctx, server, snap, opts, productionRestoreOps())
}

func restore(ctx context.Context, server string, snap *Snapshot, ops restoreOps) (*Report, error) {
	return restoreWithOptions(ctx, server, snap, RestoreOptions{}, ops)
}

func restoreWithOptions(ctx context.Context, server string, snap *Snapshot, opts RestoreOptions, ops restoreOps) (*Report, error) {
	if snap == nil || snap.Server == "" {
		return nil, fmt.Errorf("restore: empty snapshot")
	}
	// Confused-deputy guard: the validated CLI argument — not the
	// JSON-embedded field — is the operative target, and the two must agree.
	if snap.Server != server {
		return nil, fmt.Errorf(
			"restore: snapshot belongs to server %q, not %q — refusing to restore it onto a different server",
			snap.Server, server)
	}
	if len(snap.Sessions) == 0 {
		return nil, fmt.Errorf("restore: snapshot for %q has no sessions", server)
	}

	// Refusal: never clobber a live server. ListSessions maps a dead server
	// to (nil, nil), so any returned user-facing session means alive.
	live, err := ops.listSessions(ctx, server)
	if err != nil {
		return nil, fmt.Errorf("restore: probing server %q: %w", server, err)
	}
	if len(live) > 0 {
		return nil, fmt.Errorf(
			"server %q is alive with %d session(s) — refusing to restore over it (restore is for dead servers)",
			server, len(live))
	}

	report := &Report{Server: server}
	var createErrs []error

	resumeActive := opts.ResumeAgents
	if resumeActive && snapshotHasResumableCandidate(snap) {
		look := ops.lookPath
		if look == nil {
			look = exec.LookPath
		}
		if _, lerr := look("gig"); lerr != nil {
			resumeActive = false
			report.Notes = append(report.Notes, "gig not found on PATH — restored as fresh shells")
		}
	}

	for _, sess := range snap.Sessions {
		if len(sess.Windows) == 0 {
			report.Skipped = append(report.Skipped,
				fmt.Sprintf("session %q: no windows in snapshot", sess.Name))
			continue
		}
		rs := RestoredSession{Name: sess.Name}

		// Track the new window id per stored window id, for the active-window
		// re-select below.
		newIDs := map[string]string{}

		for wi, win := range sess.Windows {
			var rw RestoredWindow
			var windowID string
			var werr error
			cwd, cwdNote := restoreCwd(ops, firstPaneCwd(win))

			var p0Cmd, p0Resumed, p0NotResumed string
			if len(win.Panes) > 0 {
				p0Cmd, p0Resumed, p0NotResumed = resolvePaneResume(win.Panes[0], opts, resumeActive)
			}

			if wi == 0 {
				// First window rides the session create (which may birth the
				// server). Renumber it from the born base-index to the stored
				// index when they differ (RenumberWindow, not MoveWindow —
				// the target index is unoccupied on a fresh session).
				var born int
				if p0Cmd != "" && ops.createSessionWithCommand != nil {
					windowID, born, werr = ops.createSessionWithCommand(sess.Name, win.Name, cwd, p0Cmd, server)
				} else {
					windowID, born, werr = ops.createSession(sess.Name, win.Name, cwd, server)
				}
				if werr == nil && born != win.Index {
					if merr := ops.renumberWindow(sess.Name, windowID, win.Index, server); merr != nil {
						rw.Notes = append(rw.Notes,
							fmt.Sprintf("kept index %d (renumber to %d failed: %v)", born, win.Index, merr))
					}
				}
			} else {
				if p0Cmd != "" && ops.createWindowAtWithCommand != nil {
					windowID, werr = ops.createWindowAtWithCommand(sess.Name, win.Index, win.Name, cwd, p0Cmd, server)
				} else {
					windowID, werr = ops.createWindowAt(sess.Name, win.Index, win.Name, cwd, server)
				}
			}
			if werr != nil {
				report.Skipped = append(report.Skipped,
					fmt.Sprintf("session %q window %d (%s): %v", sess.Name, win.Index, win.Name, werr))
				if wi == 0 {
					createErrs = append(createErrs, werr)
					// Session create failed — nothing to hang the remaining
					// windows on.
					break
				}
				continue
			}
			if cwdNote != "" {
				rw.Notes = append(rw.Notes, cwdNote)
			}
			if p0Resumed != "" {
				rw.ResumedAgents = append(rw.ResumedAgents, p0Resumed)
			}
			if p0NotResumed != "" {
				rw.NotResumed = append(rw.NotResumed, p0NotResumed)
			}
			newIDs[win.ID] = windowID
			rw.Index = win.Index
			rw.Name = win.Name
			rw.Panes = 1
			rw.FormerCommands = formerCommands(win)

			// Additional panes: fresh shells (or idle-at-composer agent resume)
			// at the recorded cwds, appended as sequential detached splits.
			newPaneIDs := make([]string, len(win.Panes))
			for pi, pane := range win.Panes {
				if pi == 0 {
					continue // rides the window create
				}
				pcwd, pnote := restoreCwd(ops, pane.Cwd)
				pCmd, pResumed, pNotResumed := resolvePaneResume(pane, opts, resumeActive)
				var paneID string
				var serr error
				if pCmd != "" && ops.splitWindowWithCommand != nil {
					paneID, serr = ops.splitWindowWithCommand(windowID, false, pcwd, pCmd, server)
				} else {
					paneID, serr = ops.splitWindow(windowID, false, pcwd, server)
				}
				if serr != nil {
					rw.Notes = append(rw.Notes,
						fmt.Sprintf("pane %d not recreated: %v", pane.Index, serr))
					continue
				}
				newPaneIDs[pi] = paneID
				rw.Panes++
				if pnote != "" {
					rw.Notes = append(rw.Notes, fmt.Sprintf("pane %d: %s", pane.Index, pnote))
				}
				if pResumed != "" {
					rw.ResumedAgents = append(rw.ResumedAgents, pResumed)
				}
				if pNotResumed != "" {
					rw.NotResumed = append(rw.NotResumed, pNotResumed)
				}
			}

			// Split geometry: best-effort replay of the stored layout string —
			// valid only when every pane came back.
			if rw.Panes > 1 && win.Layout != "" {
				if lerr := ops.selectLayout(windowID, win.Layout, server); lerr != nil {
					rw.Notes = append(rw.Notes, fmt.Sprintf("layout not reapplied: %v", lerr))
				}
			}

			// Re-select the stored active pane. Splits are created detached
			// (-d), so the first pane is active by default — only a stored
			// active pane beyond position 0 needs an explicit select (and its
			// id is in hand from the split; a failed split's position has no
			// id and its failure note above already covers it).
			for pi, pane := range win.Panes {
				if !pane.Active {
					continue
				}
				if pi > 0 && newPaneIDs[pi] != "" {
					if perr := ops.selectPane(newPaneIDs[pi], server); perr != nil {
						rw.Notes = append(rw.Notes, fmt.Sprintf("active pane not re-selected: %v", perr))
					}
				}
				break
			}

			// rk presentation options ride one chained set-option call.
			if wops := WindowOptionOps(win); len(wops) > 0 {
				if oerr := ops.setWindowOpts(ctx, windowID, server, wops); oerr != nil {
					rw.Notes = append(rw.Notes, fmt.Sprintf("window options not reapplied: %v", oerr))
				}
			}

			rs.Windows = append(rs.Windows, rw)
		}

		// Re-select the stored active window.
		for _, win := range sess.Windows {
			if win.Active {
				if id, ok := newIDs[win.ID]; ok {
					if serr := ops.selectWindow(sess.Name, id, server); serr != nil {
						report.Notes = append(report.Notes,
							fmt.Sprintf("session %q: active window not re-selected: %v", sess.Name, serr))
					}
				}
				break
			}
		}

		if sess.Color != "" && len(rs.Windows) > 0 {
			if cerr := ops.setSessionColor(sess.Name, sess.Color, server); cerr != nil {
				report.Notes = append(report.Notes,
					fmt.Sprintf("session %q: color not reapplied: %v", sess.Name, cerr))
			}
		}

		if sess.AgentPreset != "" && len(rs.Windows) > 0 {
			if perr := ops.setSessionAgentPreset(sess.Name, sess.AgentPreset, server); perr != nil {
				report.Notes = append(report.Notes,
					fmt.Sprintf("session %q: agent preset not reapplied: %v", sess.Name, perr))
			}
		}

		if len(rs.Windows) > 0 {
			report.Sessions = append(report.Sessions, rs)
		}
	}

	if len(report.Sessions) == 0 {
		if looksLikeHungServer(server, createErrs, ops) {
			return report, fmt.Errorf(
				"restore: tmux server %q appears hung on exit (often held open by an attached control client) — run `xk daemon stop`, wait for the server process/socket to exit, retry `xk mux snapshot restore %s`, then run `xk daemon start`",
				server, server)
		}
		return report, fmt.Errorf("restore: no sessions could be recreated on %q", server)
	}

	// Server-scoped rk options.
	if len(snap.SessionOrder) > 0 {
		if err := ops.setSessionOrder(ctx, server, snap.SessionOrder); err != nil {
			report.Notes = append(report.Notes, fmt.Sprintf("session order not reapplied: %v", err))
		}
	}
	if snap.ServerRank != nil {
		if err := ops.setServerRank(ctx, server, *snap.ServerRank); err != nil {
			report.Notes = append(report.Notes, fmt.Sprintf("server rank not reapplied: %v", err))
		}
	}
	if snap.ServerAgentPreset != "" {
		if err := ops.setServerAgentPreset(ctx, server, snap.ServerAgentPreset); err != nil {
			report.Notes = append(report.Notes, fmt.Sprintf("server agent preset not reapplied: %v", err))
		}
	}

	return report, nil
}

// looksLikeHungServer reports whether failed session recreation matches a tmux
// server stuck mid-teardown (typically held open by an attached control client).
// Gated on zero sessions recreated so a normal stale socket that `new-session`
// cleanly unlinks and replaces never triggers a false positive.
func looksLikeHungServer(server string, createErrs []error, ops restoreOps) bool {
	if len(createErrs) == 0 {
		return false
	}
	sockPresent := ops.socketExists != nil && ops.socketExists(server)
	for _, err := range createErrs {
		if err == nil {
			continue
		}
		msg := err.Error()
		if strings.Contains(msg, "server exited unexpectedly") {
			return true
		}
		if sockPresent && isSocketConnectError(msg) {
			return true
		}
	}
	return false
}

func isSocketConnectError(msg string) bool {
	for _, frag := range []string{
		"error connecting to",
		"failed to connect",
		"Connection refused",
		"no server running",
	} {
		if strings.Contains(msg, frag) {
			return true
		}
	}
	return false
}

// firstPaneCwd returns the stored cwd of the window's first pane ("" when the
// window has no panes recorded).
func firstPaneCwd(win Window) string {
	if len(win.Panes) == 0 {
		return ""
	}
	return win.Panes[0].Cwd
}

// restoreCwd validates a stored cwd against the live filesystem. A missing
// directory (deleted worktree) falls back to "" (the server default dir) with
// a report note — a dead cwd must never fail the restore.
func restoreCwd(ops restoreOps, cwd string) (string, string) {
	if cwd == "" {
		return "", ""
	}
	if ops.dirExists(cwd) {
		return cwd, ""
	}
	return "", fmt.Sprintf("cwd %s missing on disk — pane at server default dir", cwd)
}

// formerCommands lists the window's captured per-pane commands, pane order.
func formerCommands(win Window) []string {
	var out []string
	for _, p := range win.Panes {
		if p.Command != "" {
			out = append(out, p.Command)
		}
	}
	return out
}

func snapshotHasResumableCandidate(snap *Snapshot) bool {
	for _, sess := range snap.Sessions {
		for _, win := range sess.Windows {
			for _, pane := range win.Panes {
				if pane.AgentSession != "" && gigfacts.ValidChatRef(pane.AgentSession) {
					cli, _, _ := strings.Cut(pane.AgentSession, ":")
					if cliResumable(cli) {
						return true
					}
				}
			}
		}
	}
	return false
}

func resolvePaneResume(pane Pane, opts RestoreOptions, resumeActive bool) (cmd, resumedRef, notResumed string) {
	if !opts.ResumeAgents {
		return "", "", ""
	}
	if pane.AgentSession != "" {
		if !gigfacts.ValidChatRef(pane.AgentSession) {
			return "", "", fmt.Sprintf("%s (invalid agent session ref)", pane.AgentSession)
		}
		cli, _, _ := strings.Cut(pane.AgentSession, ":")
		if !cliResumable(cli) {
			return "", "", fmt.Sprintf("%s (non-resumable CLI %q)", pane.AgentSession, cli)
		}
		if !resumeActive {
			return "", "", fmt.Sprintf("%s (gig not found on PATH)", pane.AgentSession)
		}
		// Never pass a trailing prompt argument: resumed agents sit idle at
		// the composer waiting for user input.
		launch := shellq.WithShellFallback(shellq.Interactive("gig start session --resume " + pane.AgentSession + " --"))
		return launch, pane.AgentSession, ""
	}
	if pane.Command != "" && !isPlainShellCommand(pane.Command) {
		return "", "", fmt.Sprintf("%s (non-agent command)", pane.Command)
	}
	return "", "", ""
}

func isPlainShellCommand(cmd string) bool {
	fields := strings.Fields(cmd)
	if len(fields) == 0 {
		return true
	}
	base := strings.TrimPrefix(path.Base(fields[0]), "-")
	switch base {
	case "sh", "bash", "zsh", "fish", "dash", "ksh", "csh", "tcsh", "nu", "elvish":
		return true
	default:
		return false
	}
}

// WindowOptionOps maps a snapshot window's stored rk options onto the chained
// set-option ops SetWindowOptions applies. Exported so every re-stamp path
// (restore, closed-window reopen/resume) shares the ONE option mapping — no
// second option list anywhere. Empty values are omitted (never unset — a
// restore only reapplies what was captured). The web-tab family is emitted
// slot by slot (URL and root together); the active pointer only when > 0. A
// snapshot written by an older binary (whose retired web keys this struct no
// longer declares) decodes with those keys ignored and simply restores without
// web state — no on-disk migration.
func WindowOptionOps(win Window) []tmux.WindowOptionOp {
	var ops []tmux.WindowOptionOp
	add := func(key, value string) {
		if value != "" {
			v := value
			ops = append(ops, tmux.WindowOptionOp{Key: key, Value: &v})
		}
	}
	// addOp keeps only set ops: a restore reapplies what was captured and never
	// unsets, so an empty typed value (which builds an unset op) is dropped.
	addOp := func(op tmux.WindowOptionOp) {
		if op.Value != nil {
			ops = append(ops, op)
		}
	}
	add(tmux.ColorOption, win.Color)
	add(tmux.LayoutOption, win.RkLayout)
	for i, tab := range win.WebTabs {
		add(tmux.WebTabOption(i+1), tab)
		if i < len(win.WebRoots) {
			add(tmux.WebTabRootOption(i+1), win.WebRoots[i])
		}
	}
	if win.WebActive > 0 {
		add(tmux.WebActiveOption, strconv.Itoa(win.WebActive))
	}
	add(tmux.CodeRootOption, win.CodeRoot)
	// Captured closed-set values are re-parsed before they reach tmux (the
	// snapshot is untrusted disk input); an unparseable value restores as unset.
	addOp(tmux.MarkerOp(tmux.NormalizeMarker(win.Marker.String())))
	if f, err := validate.ParseFlair(win.Flair.String()); err == nil {
		addOp(tmux.FlairOp(f))
	}
	// A run window is an ephemeral process: restoring its role onto a fresh
	// shell would read as a run in flight forever, so ParseRole (which rejects
	// operator-run) gates the role.
	if r, err := validate.ParseRole(win.Role.String()); err == nil {
		addOp(tmux.RoleOp(r))
	}
	if o, err := validate.ParseOwner(win.Owner.String()); err == nil {
		addOp(tmux.OwnerOp(o))
	}
	add(tmux.NoteOption, win.Note)
	add(tmux.WindowAgentPresetOption, win.AgentPreset)
	add(tmux.PRNudgeOption, win.PRNudge)
	add(tmux.PRNudgeStateOption, win.PRNudgeState)
	return ops
}
