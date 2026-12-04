package main

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"rk/internal/codexstate"
	"rk/internal/proctree"
	"rk/internal/tmux"
	"rk/internal/transcript"
)

const contextMaxAge = 5 * time.Minute

type contextBasis string

const (
	contextUnknown contextBasis = ""
	contextCodex   contextBasis = "codex_last_request"
	contextClaude  contextBasis = "claude_current_input"
)

func contextBasisFor(provider string) contextBasis {
	switch provider {
	case "codex":
		return contextCodex
	case "claude":
		return contextClaude
	default:
		return contextUnknown
	}
}

type paneContextUsage struct {
	Used     int64        `json:"used_tokens"`
	Capacity int64        `json:"capacity_tokens"`
	Basis    contextBasis `json:"basis"`
	Observed time.Time    `json:"observed_at"`
	Session  string       `json:"agent_session"`
}

type claudeWindowHint struct {
	Session  string    `json:"session"`
	Model    string    `json:"model"`
	PID      int       `json:"pid"`
	Capacity int64     `json:"capacity"`
	Seen     time.Time `json:"seen"`
	UsageKey string    `json:"usage_key"`
}

var modelIDPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:/\[\]-]{0,127}$`)

func writeClaudeWindowHint(ctx context.Context, pane string) {
	var in claudeStatusLine
	ok := decodeHookInput(hookStdin(), &in)
	pid := resolveAgentPID(ctx, os.Getppid(), "claude")
	if pid <= 0 || !tmux.ValidPaneID(pane) {
		return
	}
	// An unbound socket could target an identically numbered pane on the
	// default server. The status-line callback must know its actual server.
	args := tmuxSocketArgs(tmux.OriginalTMUX)
	if len(args) == 0 {
		return
	}
	value := ""
	key := in.ContextWindow.Usage.MatchKey(in.ContextWindow.Capacity)
	if ok && isValidSessionID(in.SessionID) && len(in.SessionID) <= 128 && modelIDPattern.MatchString(in.Model.ID) && key != "" {
		hint := claudeWindowHint{Session: in.SessionID, Model: in.Model.ID, PID: pid, Capacity: in.ContextWindow.Capacity, Seen: time.Now().UTC(), UsageKey: key}
		data, err := json.Marshal(hint)
		if err != nil {
			return
		}
		value = string(data)
	}
	_ = agentHookTmuxRun(ctx, append(args, "set-option", "-pt", pane, tmux.ContextWindowOption, value))
}

func freshContextTime(at, now time.Time) bool {
	return !at.IsZero() && !at.After(now) && now.Sub(at) <= contextMaxAge
}

// Both CLI queries require a tree rooted at the pane PID to contain the exact
// stamped PID. A different live agent can satisfy has_agent alone.
func paneAgentObservations(ctx context.Context, p tmux.PaneInfo, now time.Time, reportLiveness, reportContext bool) (*bool, *paneContextUsage) {
	if p.PanePID <= 0 || ctx.Err() != nil {
		return nil, nil
	}
	readContext := reportContext && p.AgentPID > 0 && p.AgentSessionRef != "" &&
		contextBasisFor(p.AgentProvider) != contextUnknown && (p.AgentProvider != "claude" || p.ContextWindowHint != "")
	if !reportLiveness && !readContext {
		return nil, nil
	}
	tree, hasAgent, err := paneHasAgent(ctx, p.PanePID, p.AgentPID)
	if err != nil || ctx.Err() != nil {
		return nil, nil
	}
	var usage *paneContextUsage
	if readContext && proctree.FindPID(tree, p.AgentPID) != nil {
		usage = readPaneContext(ctx, p, now)
	}
	if reportLiveness {
		return &hasAgent, usage
	}
	return nil, usage
}

func readPaneContext(ctx context.Context, p tmux.PaneInfo, now time.Time) *paneContextUsage {
	if ctx.Err() != nil || p.AgentPID <= 0 || p.AgentSessionRef == "" {
		return nil
	}
	sample := paneContextUsage{Basis: contextBasisFor(p.AgentProvider)}
	switch sample.Basis {
	case contextCodex:
		path, err := transcript.Path(p.AgentProvider, p.AgentSessionRef)
		if err != nil {
			return nil
		}
		usage := codexstate.CurrentWindow(ctx, path, p.AgentSessionRef)
		sample.Used, sample.Capacity, sample.Observed = usage.Used, usage.Capacity, usage.At
	case contextClaude:
		var h claudeWindowHint
		if json.Unmarshal([]byte(p.ContextWindowHint), &h) != nil || h.PID != p.AgentPID || h.Session != p.AgentSessionRef || h.Capacity <= 0 || h.UsageKey == "" || !modelIDPattern.MatchString(h.Model) || !freshContextTime(h.Seen, now) {
			return nil
		}
		path, err := transcript.Path(p.AgentProvider, p.AgentSessionRef)
		if err != nil {
			return nil
		}
		sample.Used, sample.Observed = transcript.ClaudeCurrentInput(ctx, path, h.Session, h.Model, h.Capacity, h.UsageKey)
		if sample.Observed.After(h.Seen) {
			return nil
		}
		sample.Capacity = h.Capacity
	case contextUnknown:
		return nil
	}
	if sample.Used <= 0 || sample.Used > sample.Capacity || !freshContextTime(sample.Observed, now) {
		return nil
	}
	start := paneAgentStart(ctx, p.AgentPID, p.AgentProvider)
	// ps reports whole seconds. Requiring the next second avoids accepting
	// an earlier process's sample during a same-second replacement.
	if start.IsZero() || sample.Observed.Unix() <= start.Unix() || ctx.Err() != nil {
		return nil
	}
	sample.Observed = sample.Observed.UTC()
	sample.Session = p.AgentProvider + ":" + p.AgentSessionRef
	return &sample
}

var paneAgentStart = agentStartTime

// A resumed rollout can contain recent usage from the previous process. Query
// only its executable and start time, never the command line or environment.
func agentStartTime(parent context.Context, pid int, provider string) time.Time {
	ctx, cancel := context.WithTimeout(parent, agentHookCmdTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "ps", "-p", strconv.Itoa(pid), "-o", "lstart=", "-o", "comm=")
	cmd.Env = []string{"LC_ALL=C", "TZ=UTC0"}
	out, err := cmd.Output()
	fields := strings.Fields(string(out))
	if err != nil || len(fields) < 6 || filepath.Base(strings.Join(fields[5:], " ")) != provider {
		return time.Time{}
	}
	start, _ := time.Parse("Mon Jan 2 15:04:05 2006", strings.Join(fields[:5], " "))
	return start
}
