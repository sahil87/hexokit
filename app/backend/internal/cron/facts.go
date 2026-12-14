package cron

import (
	"context"
	"errors"
	"fmt"

	"hexokit/internal/tmux"
)

// facts.go — per-live-server fact gathering (R16). Every tmux touch routes
// through the TmuxSeam (the real implementation delegates to internal/tmux —
// R13: no exec calls in this package) and is only ever invoked for servers in
// the tick's live set (R12). A target that fails resolution is a skip
// diagnostic, never an error.

// TmuxSeam is the narrow tmux surface the tick uses. Tests substitute
// fakes; the dead-server "zero tmux commands" property is pinned against it.
type TmuxSeam interface {
	ListSessions(ctx context.Context, server string) ([]tmux.SessionInfo, error)
	ListWindows(ctx context.Context, session, server string) ([]tmux.WindowInfo, error)
	ResolveAgentPane(ctx context.Context, windowTarget, server string) (string, error)
	PaneFacts(ctx context.Context, paneID, server string) (tmux.PaneFacts, error)
	KillWindow(ctx context.Context, windowID, server string) error
	PaneExists(ctx context.Context, paneID, server string) (bool, error)
	ListRunWindows(ctx context.Context, server string) ([]tmux.RunWindow, error)
}

// realTmux is the production seam — pure delegation to internal/tmux.
type realTmux struct{}

func (realTmux) ListSessions(ctx context.Context, server string) ([]tmux.SessionInfo, error) {
	return tmux.ListSessions(ctx, server)
}

func (realTmux) ListWindows(ctx context.Context, session, server string) ([]tmux.WindowInfo, error) {
	return tmux.ListWindows(ctx, session, server)
}

func (realTmux) ResolveAgentPane(ctx context.Context, windowTarget, server string) (string, error) {
	return tmux.ResolveAgentPane(ctx, windowTarget, server)
}

func (realTmux) PaneFacts(ctx context.Context, paneID, server string) (tmux.PaneFacts, error) {
	return tmux.PaneFactsCtx(ctx, paneID, server)
}

func (realTmux) KillWindow(ctx context.Context, windowID, server string) error {
	return tmux.KillWindowCtx(ctx, windowID, server)
}

func (realTmux) PaneExists(ctx context.Context, paneID, server string) (bool, error) {
	return tmux.PaneExists(ctx, paneID, server)
}

func (realTmux) ListRunWindows(ctx context.Context, server string) ([]tmux.RunWindow, error) {
	return tmux.ListOperatorRunWindows(ctx, server)
}

// GatherFactsLive binds GatherFacts to the production tmux seam.
func GatherFactsLive(ctx context.Context, server string, entries []Entry) ServerFacts {
	return gatherFactsLive(ctx, server, entries, realTmux{}, tmux.ListServers)
}

func gatherFactsLive(ctx context.Context, server string, entries []Entry, seam TmuxSeam, listServers func(context.Context) ([]string, error)) ServerFacts {
	var live map[string]bool
	for _, e := range entries {
		if e.Target.ServerOr(server) == server {
			continue
		}
		if servers, err := listServers(ctx); err == nil {
			live = make(map[string]bool, len(servers))
			for _, name := range servers {
				live[name] = true
			}
		}
		break
	}
	return GatherFacts(ctx, server, entries, seam, live)
}

// ServerFacts is one live server's derived state: the agent-state map (the
// wake_on input — pane id → state over panes carrying a state; Evaluate
// renders one fingerprint per entry from it), per-entry resolved target
// facts, and skip diagnostics.
type ServerFacts struct {
	States  map[string]string
	Targets map[string]TargetFacts
	// RunPanes is the set of live pane ids inside run windows — the loop
	// entry's wake-exclusion input.
	RunPanes map[string]bool
	// RunInFlight is true while a run window is live: role operator-run, a
	// valid run id, and at least one live pane (tmux.ListOperatorRunWindows).
	RunInFlight bool
	// LoopWindows holds the pane epochs and sibling states for the operator's
	// ledger join. It is populated only on servers with a loop entry.
	LoopWindows []tmux.WindowInfo
	Diags       []Diagnostic
}

// GatherFacts resolves targets on the entry server or a live target server.
// The state map and run windows always describe the entry server.
func GatherFacts(ctx context.Context, server string, entries []Entry, seam TmuxSeam, live map[string]bool) ServerFacts {
	out := ServerFacts{Targets: map[string]TargetFacts{}, RunPanes: map[string]bool{}}
	diag := func(entryID, reason, detail string) {
		out.Diags = append(out.Diags, Diagnostic{Server: server, EntryID: entryID, Reason: reason, Detail: detail})
	}
	windows := enumerateTargetWindows(ctx, seam, server, func(detail string) {
		diag("", "enumeration-failed", detail)
	})
	byServer := map[string][]tmux.WindowInfo{server: windows}

	// Server-scoped agent-state map from the enumerated panes.
	states := map[string]string{}
	for _, w := range windows {
		for _, p := range w.Panes {
			if p.AgentState != tmux.AgentStateUnknown {
				states[p.PaneID] = p.AgentState.String()
			}
		}
	}
	out.States = states
	if ctx.Err() == nil && hasLoopEntry(entries) {
		out.LoopWindows = windows
		runWins, err := seam.ListRunWindows(ctx, server)
		if err != nil {
			diag("", "enumeration-failed", fmt.Sprintf("list run windows: %v", err))
		}
		for _, w := range runWins {
			out.RunInFlight = true
			for _, id := range w.PaneIDs {
				out.RunPanes[id] = true
			}
		}
	}

	for _, e := range entries {
		if e.IsLoop() {
			continue
		}
		targetServer := e.Target.ServerOr(server)
		if targetServer != server && !live[targetServer] {
			detail := fmt.Sprintf("target server %s is not live", targetServer)
			out.Targets[e.ID] = TargetFacts{Unresolved: detail}
			diag(e.ID, "target-unresolved", detail)
			continue
		}
		targetWindows, ok := byServer[targetServer]
		if !ok {
			targetWindows = enumerateTargetWindows(ctx, seam, targetServer, func(detail string) {
				diag("", "enumeration-failed", fmt.Sprintf("target server %s: %s", targetServer, detail))
			})
			byServer[targetServer] = targetWindows
		}
		out.Targets[e.ID] = resolveTargetFacts(ctx, seam, targetServer, e.Target, targetWindows, func(detail string) {
			diag(e.ID, "target-unresolved", detail)
		})
	}
	return out
}

func enumerateTargetWindows(ctx context.Context, seam TmuxSeam, server string, diag func(string)) []tmux.WindowInfo {
	if ctx.Err() != nil {
		return nil
	}
	sessions, err := seam.ListSessions(ctx, server)
	if err != nil {
		diag(fmt.Sprintf("list-sessions: %v", err))
		return nil
	}
	var windows []tmux.WindowInfo
	for _, s := range sessions {
		if ctx.Err() != nil {
			break
		}
		wins, err := seam.ListWindows(ctx, s.Name, server)
		if err != nil {
			diag(fmt.Sprintf("list-windows %s: %v", s.Name, err))
			continue
		}
		windows = append(windows, wins...)
	}
	return windows
}

func resolveTargetFacts(ctx context.Context, seam TmuxSeam, server string, target Target, windows []tmux.WindowInfo, diag func(string)) TargetFacts {
	if err := ctx.Err(); err != nil {
		return TargetFacts{Unresolved: err.Error()}
	}
	facts, err := resolveTargetPane(ctx, seam, server, target, windows, diag)
	if err != nil {
		return TargetFacts{Unresolved: err.Error()}
	}
	pf, err := seam.PaneFacts(ctx, facts.PaneID, server)
	if err != nil {
		diag(fmt.Sprintf("pane %s facts: %v", facts.PaneID, err))
		return TargetFacts{Unresolved: err.Error()}
	}
	facts.AgentState = pf.AgentState
	facts.StateEpoch = pf.AgentStateEpoch
	return facts
}

func resolveTargetPane(ctx context.Context, seam TmuxSeam, server string, target Target, windows []tmux.WindowInfo, diag func(string)) (TargetFacts, error) {
	unresolved := func(detail string) (TargetFacts, error) {
		diag(detail)
		return TargetFacts{}, errors.New(detail)
	}
	switch target.Kind {
	case TargetRole:
		for _, w := range windows {
			if w.StoredRole() == target.Role {
				pane, err := seam.ResolveAgentPane(ctx, w.WindowID, server)
				if err != nil {
					diag(fmt.Sprintf("role window %s: %v", w.WindowID, err))
				}
				return TargetFacts{PaneID: pane, WindowID: w.WindowID, WindowPanes: len(w.Panes)}, err
			}
		}
		return unresolved("no window carries role " + target.Role)
	case TargetSession:
		for _, w := range windows {
			for _, p := range w.Panes {
				if p.AgentSessionRef == target.Session && p.PaneID != "" {
					return TargetFacts{PaneID: p.PaneID}, nil
				}
			}
		}
		return unresolved("no live pane carries session " + target.Session)
	case TargetPane:
		if !tmux.ValidPaneID(target.Pane) {
			return unresolved("invalid pane id " + target.Pane)
		}
		alive, err := seam.PaneExists(ctx, target.Pane, server)
		if err != nil {
			diag(fmt.Sprintf("pane %s liveness: %v", target.Pane, err))
			return TargetFacts{}, err
		}
		if !alive {
			return unresolved("pane " + target.Pane + " is dead")
		}
		return TargetFacts{PaneID: target.Pane}, nil
	default:
		return unresolved("unknown target kind " + target.Kind)
	}
}

// hasLoopEntry reports whether any entry is the operator loop — the only kind
// that reads the run-window facts.
func hasLoopEntry(entries []Entry) bool {
	for _, e := range entries {
		if e.IsLoop() {
			return true
		}
	}
	return false
}
