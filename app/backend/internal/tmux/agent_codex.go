package tmux

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"hexokit/internal/codexstate"
	"hexokit/internal/codexstatus"
	"hexokit/internal/proctree"
)

var readCodexStatus = codexstatus.Read

// A server can outlive its launching pane, and services multiple unrelated
// threads. A live server PID cannot establish a terminal's identity.
func reconcileCodexOwner(ctx context.Context, p *PaneInfo) {
	if p.AgentProvider == "codex" && p.AgentPID > 0 {
		rejectServerStamp(p, proctree.Args(ctx, p.AgentPID))
	}
	recoverCodexResume(ctx, p)
}

func rejectServerStamp(p *PaneInfo, args []string) {
	if codexstate.AppServer(args) {
		p.AgentProvider, p.AgentSessionRef, p.AgentPID = "", "", 0
		p.AgentState, p.AgentStateEpoch, p.ContextUsage, p.AgentResultID = AgentStateUnknown, 0, nil, ""
	}
}

func recoverCodexResume(ctx context.Context, p *PaneInfo) {
	if p.Command != "codex" || p.PanePID <= 0 || p.AgentProvider != "" {
		return
	}
	// Recover a directly resumed TUI even without installed hooks. Never infer a
	// thread from the worktree, title or most recently used conversation.
	pid := proctree.ForegroundPID(p.PanePID)
	if pid <= 0 {
		return
	}
	if id := resumedThread(proctree.Args(ctx, pid)); id != "" {
		p.AgentProvider, p.AgentSessionRef, p.AgentPID = "codex", id, pid
		p.AgentState, p.AgentStateEpoch, p.ContextUsage, p.AgentResultID = AgentStateUnknown, 0, nil, ""
	}
}

func resumedThread(args []string) string {
	if len(args) < 3 || filepath.Base(args[0]) != "codex" {
		return ""
	}
	args = args[1:]
	for len(args) > 0 && strings.HasPrefix(args[0], "--") && args[0] != "--" {
		args = args[1:]
	}
	if len(args) >= 2 && args[0] == "resume" && codexstatus.ValidSessionID(args[1]) {
		return args[1]
	}
	return ""
}

// Batch runtime lookups across all known threads. Missing data never clears
// a human wait. Async questions can coexist with a running or idle thread.
func reconcileAgentStatus(ctx context.Context, groups ...[]PaneInfo) {
	targets := make(map[string][]*PaneInfo)
	var ids []string
	for _, panes := range groups {
		for i := range panes {
			p := &panes[i]
			reconcileCodexOwner(ctx, p)
			if p.AgentProvider != "codex" {
				reconcileInteractiveStatus(p)
				continue
			}
			if p.AgentSessionRef == "" {
				continue
			}
			id := p.AgentSessionRef
			if len(targets[id]) == 0 {
				ids = append(ids, id)
			}
			targets[id] = append(targets[id], p)
		}
	}
	if len(ids) == 0 {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, codexstatus.Timeout)
	defer cancel()
	for id, thread := range readCodexStatus(ctx, ids) {
		if ctx.Err() != nil {
			return
		}
		projection := codexProjection(ctx, thread.Path, id)
		if ctx.Err() != nil {
			return
		}
		state := ParseAgentState(thread.ResumedState())
		flags := thread.Status.ActiveFlags
		if projection.HasPendingQuestion() || (thread.Status.Type == "active" && (slices.Contains(flags, "waitingOnApproval") || slices.Contains(flags, "waitingOnUserInput"))) {
			state = AgentStateWaiting
		}
		for _, p := range targets[id] {
			p.LastTurnModel, p.LastTurnEffort = projection.Model, projection.Effort
			if projection.ResultID != "" && p.AgentResultID == "" {
				p.AgentResultID = projection.ResultID
			}
			p.AgentFailed = thread.Status.Type == "systemError" && state != AgentStateWaiting
			if p.AgentFailed {
				p.AgentState, p.AgentStateEpoch = AgentStateUnknown, 0
				continue
			}
			if state == AgentStateUnknown || state == p.AgentState {
				continue
			}
			if p.AgentState == AgentStateWaiting && !projection.QuestionStateKnown() {
				continue
			}
			// A runtime snapshot has no transition time. Don't reuse the hook's age.
			p.AgentState, p.AgentStateEpoch = state, 0
		}
	}
}

// Scanning up to 8 MiB for each idle tab on every poll is expensive. Reuse
// read-only projections while the same transcript is unchanged. Hook writers
// always read fresh and never share or mutate this cache.
var codexSnapshots = struct {
	sync.Mutex
	entries map[string]codexSnapshot
}{entries: make(map[string]codexSnapshot)}

type codexSnapshot struct {
	file       os.FileInfo
	projection codexstate.Context
}

func sameTranscript(a, b os.FileInfo) bool {
	return a != nil && b != nil && os.SameFile(a, b) && a.Size() == b.Size() && a.ModTime().Equal(b.ModTime())
}

func codexProjection(ctx context.Context, path, id string) codexstate.Context {
	if !filepath.IsAbs(path) {
		return codexstate.Context{}
	}
	before, err := os.Stat(path)
	if err != nil || !before.Mode().IsRegular() {
		return codexstate.Context{}
	}
	codexSnapshots.Lock()
	previous := codexSnapshots.entries[id]
	codexSnapshots.Unlock()
	if sameTranscript(previous.file, before) {
		return previous.projection
	}
	projection := codexstate.ReadContext(ctx, path, id, "")
	after, err := os.Stat(path)
	if err == nil && ctx.Err() == nil && sameTranscript(before, after) {
		codexSnapshots.Lock()
		if len(codexSnapshots.entries) >= 64 {
			clear(codexSnapshots.entries)
		}
		codexSnapshots.entries[id] = codexSnapshot{before, projection}
		codexSnapshots.Unlock()
	}
	return projection
}
