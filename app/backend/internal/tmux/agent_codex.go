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

var (
	readCodexStatus = codexstatus.Read

	resumeArgvMu       sync.RWMutex
	resumeArgvResolver func(argv []string) (provider, ref string)
)

// SetResumeArgvResolver installs the gig-facts-backed argv resolver used to
// recover directly resumed agent sessions when hooks have not stamped the pane.
// Passing nil uninstalls it (falling back to the built-in Codex resume parser).
func SetResumeArgvResolver(fn func(argv []string) (provider, ref string)) {
	resumeArgvMu.Lock()
	defer resumeArgvMu.Unlock()
	resumeArgvResolver = fn
}

func resolveResumedArgv(argv []string) (provider, ref string) {
	resumeArgvMu.RLock()
	fn := resumeArgvResolver
	resumeArgvMu.RUnlock()
	if fn != nil {
		return fn(argv)
	}
	return "", ""
}

// A server can outlive its launching pane, and services multiple unrelated
// threads. A live server PID cannot establish a terminal's identity.
func reconcileCodexOwner(ctx context.Context, p *PaneInfo) {
	if p.AgentProvider == "codex" && p.AgentPID > 0 {
		rejectServerStamp(p, proctree.Args(ctx, p.AgentPID))
	}
	recoverResumedAgent(ctx, p)
}

func rejectServerStamp(p *PaneInfo, args []string) {
	if codexstate.AppServer(args) {
		p.AgentProvider, p.AgentSessionRef, p.AgentPID = "", "", 0
		p.AgentState, p.AgentStateEpoch, p.ContextUsage, p.AgentResultID = AgentStateUnknown, 0, nil, ""
	}
}

func recoverResumedAgent(ctx context.Context, p *PaneInfo) {
	if p.PanePID <= 0 || p.AgentProvider != "" || IsShellCommand(p.Command) {
		return
	}
	// Recover a directly resumed TUI even without installed hooks. Never infer a
	// thread from the worktree, title or most recently used conversation.
	pid := proctree.ForegroundPID(p.PanePID)
	if pid <= 0 {
		return
	}
	args := proctree.Args(ctx, pid)
	provider, id := resolveResumedArgv(args)
	if provider == "" && p.Command == "codex" {
		if codexID := resumedThread(args); codexID != "" {
			provider, id = "codex", codexID
		}
	}
	if provider != "" && id != "" {
		p.AgentProvider, p.AgentSessionRef, p.AgentPID = provider, id, pid
		p.AgentState, p.AgentStateEpoch, p.ContextUsage, p.AgentResultID = AgentStateUnknown, 0, nil, ""
	}
}

// codexValueOptions are Codex CLI options that consume the following argv token.
var codexValueOptions = map[string]bool{
	"-a": true, "--ask-for-approval": true,
	"-c": true, "--config": true,
	"-C": true, "--cd": true,
	"-i": true, "--image": true,
	"-m": true, "--model": true,
	"-p": true, "--profile": true,
	"-s": true, "--sandbox": true,
	"--add-dir":               true,
	"--disable":               true,
	"--enable":                true,
	"--env":                   true,
	"--local-provider":        true,
	"--remote":                true,
	"--remote-auth-token-env": true,
}

func skipCodexOptions(args []string) []string {
	for len(args) > 0 {
		a := args[0]
		if a == "--" {
			return args[1:]
		}
		if !strings.HasPrefix(a, "-") || a == "-" {
			return args
		}
		args = args[1:]
		if !strings.Contains(a, "=") && codexValueOptions[a] && len(args) > 0 && !strings.HasPrefix(args[0], "-") {
			args = args[1:]
		}
	}
	return args
}

func resumedThread(args []string) string {
	if len(args) < 3 || filepath.Base(args[0]) != "codex" {
		return ""
	}
	rest := skipCodexOptions(args[1:])
	if len(rest) < 2 || rest[0] != "resume" {
		return ""
	}
	pos := skipCodexOptions(rest[1:])
	if len(pos) > 0 && codexstatus.ValidSessionID(pos[0]) {
		return pos[0]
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
