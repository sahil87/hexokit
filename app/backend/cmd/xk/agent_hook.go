package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"

	"hexokit/internal/codexstate"
	"hexokit/internal/gigfacts"
	"hexokit/internal/ports"
	"hexokit/internal/proctree"
	"hexokit/internal/tmux"

	"github.com/spf13/cobra"
)

// rk agent hook — the stable interface agent-harness hooks invoke to report
// generic agent-lifecycle state into the @rk_pane_agent_state pane option (see
// docs/specs/agent-state.md). gig installs a thin wrapper that runs
//
//	<rk> agent hook --agent <cli> --chat-field=<field> --mid-turn-sources=<sources> --idle-field=<field> <moment>
//
// and ALL logic — the token mapping, the per-CLI payload facts, the
// comm-validated ancestor walk, the value formatting — lives here in Go where it
// is testable and tracks the binary on `brew upgrade hexokit`, with no settings
// churn and no agent session restarts. The three flags carry the facts an older
// xk line did not write; such a line falls back to the seed cache. The
// @rk_agent_state VALUE SCHEMA is unchanged, so every reader (internal/tmux,
// internal/sessions, the frontend) is untouched.
//
// NEVER-FAIL CONTRACT: every path exits 0. Claude Code treats hook exit code 2 as
// blocking and other non-zero exits as warnings, so a broken hook must never
// produce either. main's execute() os.Exit(1)s on ANY error rootCmd.Execute()
// returns, so this command must swallow every error class ITSELF, before it can
// propagate: RunE always returns nil (runtime path), ArbitraryArgs disables
// arg-count validation, FParseErrWhitelist.UnknownFlags absorbs unknown flags,
// and SetFlagErrorFunc (in init) swallows KNOWN-flag parse errors (e.g. `--agent`
// with its value missing) — the one class the other three don't cover.
// SilenceErrors/SilenceUsage keep cobra from printing on any of these paths.

// agentHookCmdTimeout bounds every ps/tmux subprocess the hook spawns, per
// Constitution §I (Process Execution: 5-10s for short-lived helpers). A hung
// tmux or ps must never stall the agent's turn.
const agentHookCmdTimeout = 5 * time.Second

// agentHookAncestorHops is the ancestor-walk bound. Raised from the shell hook's
// 3 to 5: delegating through the binary adds a wrapper layer
// (claude → hook shell → sh -c → rk, and sh may or may not exec the final rk),
// so a few extra bounded hops are cheap and cover the deeper chain.
const agentHookAncestorHops = 5

// The three agent states are the canonical tokens from internal/tmux —
// imported, not re-declared, so the cross-repo @rk_agent_state convention has
// ONE source of truth per binary.
const (
	agentStateActive  = string(tmux.AgentStateActive)
	agentStateWaiting = string(tmux.AgentStateWaiting)
	agentStateIdle    = string(tmux.AgentStateIdle)
)

// agentHookStampToken is the distinguished positional token of the
// session-start family. It stamps @rk_pane_agent_session (the pane→session
// mapping) on every fire that yields a session id, and — when the stdin
// payload parses and its source is not one of the CLI's mid-turn sources —
// additionally writes @rk_agent_state idle:<epoch>[:<pid>]. SessionStart fires
// on startup/resume/clear and, for some CLIs, a mid-turn compaction source,
// where an idle write would clobber a live `active` state. The
// startup/resume/clear idle write is the boot-ready signal (state present ⇒
// hooks fired ⇒ the TUI is up) and also clears a stale waiting/active left in
// the pane by a previous agent. An unparseable payload skips both writes. The
// three canonical agent states plus this token are the only tokens that write
// anything.
const agentHookStampToken = "stamp"

// agentHookMoment is the closed set of positional arguments `rk agent hook`
// accepts: gig's moment vocabulary beside the tokens older installed lines
// carry. The set is the contract; any other value is a silent no-op.
type agentHookMoment int

const (
	momentActive agentHookMoment = iota
	momentWaiting
	momentIdle
	momentStamp
	momentSessionStart
	momentTurnStart
	momentToolStart
	momentToolEnd
	momentSessionEnd
)

// parseAgentHookMoment accepts gig's moments and the legacy tokens.
func parseAgentHookMoment(s string) (agentHookMoment, bool) {
	switch s {
	case "active":
		return momentActive, true
	case "waiting":
		return momentWaiting, true
	case "idle":
		return momentIdle, true
	case "stamp":
		return momentStamp, true
	case "session_start":
		return momentSessionStart, true
	case "turn_start":
		return momentTurnStart, true
	case "tool_start":
		return momentToolStart, true
	case "tool_end":
		return momentToolEnd, true
	case "session_end":
		return momentSessionEnd, true
	}
	return 0, false
}

// token is the write a moment performs. gig's moments map onto the state words
// the writer already understood: session_start behaves as stamp; turn_start,
// tool_start and tool_end as active; session_end as idle.
func (m agentHookMoment) token() string {
	//exhaustive:enforce
	switch m {
	case momentActive, momentTurnStart, momentToolStart, momentToolEnd:
		return agentStateActive
	case momentWaiting:
		return agentStateWaiting
	case momentIdle, momentSessionEnd:
		return agentStateIdle
	case momentStamp, momentSessionStart:
		return agentHookStampToken
	}
	return ""
}

// hookFlagSet is the per-fire facts carried by the installed line. The Set
// booleans record whether the flag was PRESENT — cobra reports that through
// Flags().Changed, and a present flag is authoritative even when empty.
type hookFlagSet struct {
	chatField         string
	chatFieldSet      bool
	midTurnSources    []string
	midTurnSourcesSet bool
	idleField         string
	idleFieldSet      bool
}

// hookFacts is the resolved fact set for one fire. midTurnKnown is false when
// neither a flag nor the seed cache named the CLI's mid-turn sources: the
// stamp token then withholds its boot idle write (fail-safe).
type hookFacts struct {
	chatField      string
	midTurnSources []string
	idleField      string
	midTurnKnown   bool
}

// resolveHookFacts applies the per-fact rule: a present flag wins; an absent
// one is read from the CLI's cached events.payload; with neither, the fact
// stays empty and midTurnKnown stays false. No gig run, ever.
func resolveHookFacts(cli gigfacts.CLI, cached bool, flags hookFlagSet) hookFacts {
	facts := hookFacts{
		chatField:      flags.chatField,
		midTurnSources: flags.midTurnSources,
		idleField:      flags.idleField,
		midTurnKnown:   flags.midTurnSourcesSet,
	}
	if flags.chatFieldSet && flags.midTurnSourcesSet && flags.idleFieldSet {
		return facts
	}
	if !cached {
		return facts
	}
	if !flags.chatFieldSet {
		facts.chatField = cli.Events.Payload.ChatField
	}
	if !flags.midTurnSourcesSet {
		facts.midTurnSources = cli.Events.Payload.MidTurnSources
		facts.midTurnKnown = true
	}
	if !flags.idleFieldSet {
		facts.idleField = cli.Events.Payload.IdleField
	}
	return facts
}

// agentNamePattern is gig's CLI-name grammar. Any token matching it is an
// acceptable --agent; the provider allowlist is gone.
var agentNamePattern = regexp.MustCompile(`^[a-z][a-z0-9-]*$`)

// canonicalAgentName validates --agent against gig's name grammar and maps a
// process name (kimi-code) to the CLI it runs as when the cache resolves one.
func canonicalAgentName(name string, cli gigfacts.CLI, cached bool) (string, bool) {
	name = strings.ToLower(strings.TrimSpace(name))
	if !agentNamePattern.MatchString(name) {
		return "", false
	}
	if cached {
		return cli.Name, true
	}
	return name, true
}

// lookupHookCLI resolves a CLI name or a process name in loaded facts.
func lookupHookCLI(facts gigfacts.Facts, name string) (gigfacts.CLI, bool) {
	for _, cli := range facts.CLIs {
		if strings.EqualFold(cli.Name, name) {
			return cli, true
		}
	}
	return facts.LookupComm(name)
}

// cachedHookCLI reads the seed cache once for a fire and resolves the agent's
// CLI from it. A missing cache is no match — never a gig run.
func cachedHookCLI(name string) (gigfacts.CLI, bool) {
	facts, err := gigFactsCacheFn()
	if err != nil {
		return gigfacts.CLI{}, false
	}
	return lookupHookCLI(facts, name)
}

// hookStdinReadLimit bounds the stdin JSON read (~1 MiB). The hook payload is a
// small JSON object; the bound guards against a pathological/hung producer
// blocking the agent's turn while we read.
const hookStdinReadLimit = 1 << 20

// agentSessionOption is the @rk_pane_agent_session pane-option name, aliased from
// internal/tmux so the cross-repo convention has ONE source of truth per binary
// (A-021) — the writer and the reader (internal/tmux) never drift.
const agentSessionOption = tmux.AgentSessionOption

// newAgentHookCmd builds one instance of the hook command. A cobra command
// object cannot have two parents, so the family member (`rk agent hook`) and the
// root alias (`rk agent-hook`) are two instances sharing the runAgentHook core;
// the --agent flag binds per-instance. BOTH instances carry the complete
// never-fail machinery — ArbitraryArgs, FParseErrWhitelist.UnknownFlags,
// SilenceErrors/SilenceUsage, and a per-command SetFlagErrorFunc(→ nil) that
// shadows root's usage-error func (see root.go) — because a hook-fire path must
// exit 0 with no output no matter which installed generation invoked it.
func newAgentHookCmd(use string) *cobra.Command {
	var agentFlag, chatField, midTurnSources, idleField, hookFormat string
	c := &cobra.Command{
		Use:   use,
		Short: "Report an agent's lifecycle state to HexoKit (invoked by installed hooks)",
		Long: "Write the " + tmux.AgentStateOption + " tmux pane option for the current pane so " +
			"HexoKit can show this agent's active/waiting/idle state. This is the " +
			"stable interface installed by `xk agent setup` — the harness config " +
			"carries only a thin wrapper and all logic lives in the binary, so hook " +
			"behavior tracks `brew upgrade hexokit` with no settings changes or session " +
			"restarts. It no-ops outside tmux and always exits 0 (a hook must never " +
			"fail or block the agent).",
		// Args is deliberately ArbitraryArgs (not ExactArgs(1)): cobra's arg-count
		// validators run BEFORE RunE and return a non-zero error, which would exit the
		// process non-zero — Claude Code reads a non-zero hook exit as a warning (and 2
		// as blocking). The never-fail contract must hold for EVERY invocation, so arg
		// validation moves into RunE, which always returns nil. SilenceErrors/Usage
		// keep cobra from printing anything on the hot path.
		Args:          cobra.ArbitraryArgs,
		SilenceErrors: true,
		SilenceUsage:  true,
		// FParseErrWhitelist.UnknownFlags: an unknown flag on the hook-fire path must
		// not error out before RunE (cobra's flag-parse error exits non-zero, which the
		// harness reads as a warning). Whitelisting unknown flags lets them fall
		// through as (ignored) args so the never-fail contract holds for EVERY
		// invocation. The installed wrapper only ever passes known flags anyway.
		FParseErrWhitelist: cobra.FParseErrWhitelist{UnknownFlags: true},
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) != 1 {
				// Malformed invocation — no state to write. Silent no-op, exit 0.
				return nil
			}
			runAgentHook(cmd.Context(), agentFlag, args[0], hookFlagSet{
				chatField:         chatField,
				chatFieldSet:      cmd.Flags().Changed("chat-field"),
				midTurnSources:    splitCommaList(midTurnSources),
				midTurnSourcesSet: cmd.Flags().Changed("mid-turn-sources"),
				idleField:         idleField,
				idleFieldSet:      cmd.Flags().Changed("idle-field"),
			})
			return nil
		},
	}
	c.Flags().StringVar(&agentFlag, "agent", "", "Agent CLI name (gig's definition name); a process name is canonicalized through gig's facts")
	c.Flags().StringVar(&chatField, "chat-field", "", "Hook payload field holding the chat id (written into the installed line by gig)")
	c.Flags().StringVar(&midTurnSources, "mid-turn-sources", "", "Comma-separated SessionStart sources that fire mid-turn")
	c.Flags().StringVar(&idleField, "idle-field", "", "Hook payload boolean that must be true before an idle write")
	// --hook-format versions the installed line (gigfacts.HookFormat): a grep
	// handle that changes only when the line itself does. The writer reads
	// nothing from it, but it must be declared — an undeclared flag would fall
	// through as an argument and turn every fire into a no-op.
	c.Flags().StringVar(&hookFormat, "hook-format", "", "Format of the installed hook line (informational)")
	// KNOWN-flag parse errors (e.g. `--agent` present but its value missing) are
	// returned by pflag BEFORE RunE and are NOT covered by ArbitraryArgs (arg-count
	// only) or FParseErrWhitelist (unknown flags only). Swallowing them here is the
	// only seam that keeps such an invocation at exit 0 (never-fail contract) —
	// main's execute() os.Exit(1)s on any error Execute() returns. RunE then sees
	// an empty/partial args slice and no-ops without writing.
	c.SetFlagErrorFunc(func(*cobra.Command, error) error { return nil })
	return c
}

var (
	// agentHookFamilyCmd is the `rk agent hook` family member.
	agentHookFamilyCmd = newAgentHookCmd("hook <state>")
	// agentHookAliasCmd is the PERMANENT hidden root alias: installed
	// settings.json hook lines (and harness session snapshots) carry the literal
	// `agent-hook` invocation frozen at install time, so this form must resolve
	// — silently, with the full never-fail contract — FOREVER (cli-layering.md
	// delegation rule 3: machine-invoked entry points are contracts). It is NOT
	// deprecated and MUST NOT warn, and no cleanup sweep may remove it.
	agentHookAliasCmd = func() *cobra.Command {
		c := newAgentHookCmd("agent-hook <state>")
		c.Hidden = true
		return c
	}()
)

// runAgentHook is the testable core: guard on $TMUX_PANE, resolve the agent
// and its per-fire facts, and — depending on the moment — write
// @rk_agent_state (with a comm-validated ancestor-walk pid) and/or stamp
// @rk_pane_agent_session from the hook stdin session id. Every failure is
// silent — it returns without error on every path so the caller always exits 0.
//
// Moment dispatch (see agentHookMoment.token):
//   - active|turn_start|tool_start|tool_end|waiting|idle|session_end → write
//     @rk_agent_state, AND stamp @rk_pane_agent_session if the payload yields a
//     chat id (every-fire refresh: ids rotate on /clear + /compact, and this
//     also stamps already-running agents on `brew upgrade rk`).
//   - stamp|session_start → stamp @rk_pane_agent_session, AND write
//     @rk_agent_state idle unless the payload's source is a mid-turn source or
//     the facts are unknown. The idle write is the boot-ready signal and clears
//     stale state from the pane's previous agent.
func runAgentHook(parent context.Context, agent, token string, flags hookFlagSet) {
	if parent == nil {
		parent = context.Background()
	}

	// $TMUX_PANE guard (defense in depth — the shell wrapper also short-circuits
	// on this). No pane → not inside a tmux pane → nothing to write.
	pane := os.Getenv("TMUX_PANE")
	if pane == "" {
		return
	}

	moment, ok := parseAgentHookMoment(token)
	if !ok {
		// An unknown positional is a silent no-op (never-fail).
		return
	}
	cli, cached := cachedHookCLI(agent)
	agent, ok = canonicalAgentName(agent, cli, cached)
	if !ok {
		return
	}
	token = moment.token()
	writeState := isAgentState(token)
	facts := resolveHookFacts(cli, cached, flags)

	ctx, cancel := context.WithTimeout(parent, agentHookCmdTimeout)
	defer cancel()

	// Read the hook stdin ONCE: the payload feeds the chat id, the boot-write
	// gate, the idle gate, and codexstate's projection. Every failure mode is
	// silent — ok=false skips those reads while a state fire still proceeds.
	in, payloadOK := readHookInput(hookStdin())
	sessionID := in.stringField(facts.chatField)
	if agent == codexstate.CLIName {
		// A managed app-server runs hooks for many TUIs in the environment
		// of the first launcher. Its TMUX_PANE is never routing evidence.
		// Check even stamp-only fires and cold-cache installs.
		if fromCodexServer(ctx, os.Getppid()) {
			return
		}
		var accept bool
		token, accept = codexHookState(in, token)
		if !accept {
			return
		}
		writeState = isAgentState(token)
	}

	// A CLI whose loop-end event can fire with background tasks still running
	// gates its idle write on the payload's idle field (agy's fullyIdle).
	// Anything less stays unknown rather than manufacturing an at-rest signal;
	// the identity stamp below still proceeds.
	// A cancelled foreground invocation is over even when agy has
	// asynchronous jobs. Ordinary Stop still requires fullyIdle.
	cancelSource := tmux.CancellationSourceFor(agent)
	cancelled := cancelSource == tmux.CancellationHook && moment == momentIdle && in.stringField("terminationReason") == "USER_CANCELED"
	if writeState && token == agentStateIdle && facts.idleField != "" && !cancelled {
		fullyIdle, ok := in.boolField(facts.idleField)
		if !payloadOK || !ok || !fullyIdle {
			writeState = false
		}
	}

	// The stamp token's boot write fires on every SessionStart source except a
	// mid-turn source, and is withheld when the facts are unknown. An
	// unparseable payload withholds it — fail-safe against clobbering a live
	// active state.
	bootStamp := token == agentHookStampToken && payloadOK && !isMidTurnSource(in.Source, facts)
	pid := resolveAgentPID(ctx, os.Getppid(), cli.Process)
	if pid > 0 && nestedPaneAgent(ctx, pane, pid) {
		return
	}
	validSession := payloadOK && isValidSessionID(sessionID)
	if validSession {
		// Publish evidence before idle, so a cancellation can never be
		// mistaken for an answer by a poll between hook writes.
		switch {
		case cancelled:
			hookPaneOptionSetFn(ctx, pane, tmux.AgentTurnOption, "cancelled|"+agent+":"+sessionID)
		case cancelSource == tmux.CancellationHook && (moment == momentTurnStart || moment == momentIdle):
			hookPaneOptionUnsetFn(ctx, pane, tmux.AgentTurnOption)
		case cancelSource != tmux.CancellationNone && moment == momentTurnStart:
			if evidence := tmux.TurnEvidence(agent, sessionID, in.TranscriptPath, hookNowFn()); evidence != "" {
				hookPaneOptionSetFn(ctx, pane, tmux.AgentTurnOption, evidence)
			} else {
				hookPaneOptionUnsetFn(ctx, pane, tmux.AgentTurnOption)
			}
		}
	}
	if writeState || bootStamp {
		// Resolve the agent pid via the bounded, comm-validated ancestor walk. 0
		// means "could not validate an ancestor" → the pid segment is omitted (a
		// two-segment value that degrades to the reader's legacy shell-name
		// fallback), never a wrong pid.
		state := token
		if bootStamp {
			state = agentStateIdle
		}
		writeAgentState(ctx, pane, state, pid)
	}

	// Stamp @rk_pane_agent_session from the payload's chat field on EVERY fire
	// that yields one. Absent/malformed/oversized stdin → no stamp; the
	// agent-state write above still proceeded. The prefix is the canonical CLI
	// name (never the process name — kimi's comm is kimi-code).
	if validSession {
		writeAgentSession(ctx, pane, agent, sessionID)
		// Stop with actual output is evidence of a result. Neither session
		// teardown nor an interrupt is a delivery. Keep prior unread results.
		if writeState && token == agentStateIdle && in.Event == "Stop" && strings.TrimSpace(in.stringField("last_assistant_message")) != "" {
			hookPaneOptionSetFn(ctx, pane, tmux.AgentResultOption, fmt.Sprintf("%d|%s:%s", hookNowFn().UnixNano(), agent, sessionID))
		}
	}

	// Context-usage & step-TPS bookkeeping (best-effort, after the primary
	// lifecycle/session writes so a slow or failing stats read never delays the
	// state transition).
	updateHookContextUsage(ctx, pane, agent, sessionID, validSession, moment, writeState, payloadOK, in.Source, facts, pid)
}

// isMidTurnSource reports whether source is one of the CLI's mid-turn
// SessionStart sources. Unknown facts (no flag, no cache) report true so the
// boot idle write is withheld.
func isMidTurnSource(source string, facts hookFacts) bool {
	if !facts.midTurnKnown {
		return true
	}
	for _, s := range facts.midTurnSources {
		if s == source {
			return true
		}
	}
	return false
}

// hookInput is the decoded hook stdin: one generic object every fact is looked
// up in by name. The typed subset codexstate projects is derived field-by-field
// from that object, so a value the Codex shape cannot hold (an object-valued
// prompt, say) degrades that one field instead of dropping the whole payload.
// The wire tags keep the struct usable as a test payload too.
type hookInput struct {
	fields map[string]json.RawMessage

	// The parked Codex projection's typed fields.
	SessionID      string          `json:"session_id"`
	Source         string          `json:"source"`
	TranscriptPath string          `json:"transcript_path"`
	Event          string          `json:"hook_event_name"`
	TurnID         string          `json:"turn_id"`
	ToolName       string          `json:"tool_name"`
	ToolUseID      string          `json:"tool_use_id"`
	ToolInput      json.RawMessage `json:"tool_input"`
	ToolResponse   json.RawMessage `json:"tool_response"`
	Prompt         string          `json:"prompt"`
}

// stringField reads one payload field as a string; a missing or non-string
// field is "". An empty name never matches.
func (in hookInput) stringField(name string) string {
	raw, ok := in.fields[name]
	if !ok || name == "" {
		return ""
	}
	var s string
	if json.Unmarshal(raw, &s) != nil {
		return ""
	}
	return s
}

// rawField reads one payload field verbatim.
func (in hookInput) rawField(name string) json.RawMessage {
	if name == "" {
		return nil
	}
	return in.fields[name]
}

// boolField reads one payload field as a boolean.
func (in hookInput) boolField(name string) (bool, bool) {
	raw, ok := in.fields[name]
	if !ok || name == "" {
		return false, false
	}
	var b bool
	if json.Unmarshal(raw, &b) != nil {
		return false, false
	}
	return b, true
}

// hookStdinFn is a package-level seam so runAgentHook can be tested with an
// injected reader instead of the process's real stdin.
var hookStdinFn = func() io.Reader { return os.Stdin }

func hookStdin() io.Reader { return hookStdinFn() }

// readHookInput reads the hook payload from r. It is deliberately conservative:
//
//   - TTY guard: if r is os.Stdin attached to a terminal (os.ModeCharDevice), it
//     is NOT read — a manual `rk agent hook` invocation in a terminal must never
//     block waiting for stdin.
//   - Bounded: reads through an io.LimitReader (~1 MiB) so a hung/pathological
//     producer can't stall the agent's turn.
//   - Single object: json.Decoder.Decode returns after ONE complete JSON value,
//     so it does not depend on stdin EOF (which the harness docs don't guarantee).
//
// Every failure path returns ok=false — never an error, preserving the
// never-fail contract.
func readHookInput(r io.Reader) (hookInput, bool) {
	if r == nil {
		return hookInput{}, false
	}
	// TTY guard: skip a terminal stdin outright (manual invocation).
	if f, ok := r.(*os.File); ok {
		info, err := f.Stat()
		if err != nil {
			return hookInput{}, false
		}
		if info.Mode()&os.ModeCharDevice != 0 {
			return hookInput{}, false
		}
	}
	dec := json.NewDecoder(io.LimitReader(r, hookStdinReadLimit))
	var raw json.RawMessage
	if err := dec.Decode(&raw); err != nil {
		return hookInput{}, false
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		return hookInput{}, false
	}
	// The typed subset is derived per field: a value one projection cannot hold
	// leaves the others intact.
	in := hookInput{fields: fields}
	in.SessionID = in.stringField("session_id")
	in.Source = in.stringField("source")
	in.TranscriptPath = in.stringField("transcript_path")
	in.Event = in.stringField("hook_event_name")
	in.TurnID = in.stringField("turn_id")
	in.ToolName = in.stringField("tool_name")
	in.ToolUseID = in.stringField("tool_use_id")
	in.ToolInput = in.rawField("tool_input")
	in.ToolResponse = in.rawField("tool_response")
	in.Prompt = in.stringField("prompt")
	return in, true
}

// splitCommaList splits a comma-joined flag value, dropping empty entries.
func splitCommaList(s string) []string {
	if strings.TrimSpace(s) == "" {
		return nil
	}
	var out []string
	for _, part := range strings.Split(s, ",") {
		if part = strings.TrimSpace(part); part != "" {
			out = append(out, part)
		}
	}
	return out
}

// isValidSessionID mirrors internal/tmux's agent-session-ref validation
// (non-empty, no whitespace or control chars) so the writer never stamps a value
// the reader would reject. Kept in this binary (the reader's isAgentSessionRef
// is unexported); the rule is small and stable.
func isValidSessionID(s string) bool {
	if s == "" {
		return false
	}
	for _, c := range s {
		if c <= ' ' || c == 0x7f {
			return false
		}
	}
	return true
}

// isAgentState reports whether s is one of the three canonical agent states.
// Mirrors internal/tmux's own (unexported) validator against the same aliased
// constants — the reader and writer share one convention (A-021).
func isAgentState(s string) bool {
	return s == agentStateActive || s == agentStateWaiting || s == agentStateIdle
}

// An agent launched as a tool inherits the parent's TMUX_PANE. Ignore all
// its writes (including stamp-only events) while the parent owns the pane.
// A previous unrelated PID must not prevent a new foreground launch.
func nestedPaneAgent(ctx context.Context, pane string, pid int) bool {
	owner := tmux.AgentStatePID(hookPaneOptionGetFn(ctx, pane, tmux.AgentStateOption))
	if owner == 0 || owner == pid {
		return false
	}
	for i := 0; i < agentHookAncestorHops && pid > 1; i++ {
		pid = processPPID(ctx, pid)
		if pid == owner {
			return true
		}
	}
	return false
}

// resolveAgentPID walks up the process ancestry from startPPID, comparing each
// ancestor against the CLI's gig process facts, bounded to
// agentHookAncestorHops. An ancestor matches when its comm is one of the CLI's
// comm names, or — gig's host rule for a script CLI such as gemini — when its
// comm equals the interpreter (host) and the basename of the SCRIPT argument
// (argv[1], not the interpreter's own argv[0]) is the CLI's binary. The host
// rule takes precedence for an ancestor whose comm IS the host: the script
// argument is required even when the comm list also names the host, so a bare
// interpreter running another script never matches. It returns
// the first matching pid (including startPPID itself), or 0 when none matches
// within the bound.
//
// Harnesses spawn hook commands through an EPHEMERAL intermediate shell that
// exits the moment the hook finishes, so a raw $PPID records that dead wrapper
// (the reader's PID-liveness check would then suppress every value). The walk
// climbs to the real agent pid instead; returning 0 (→ omit the pid segment) is
// always preferred over recording a wrong pid. No process facts (no seed cache)
// means no match — never a guessed pid.
func resolveAgentPID(ctx context.Context, startPPID int, proc gigfacts.Process) int {
	p := startPPID
	for i := 0; i < agentHookAncestorHops; i++ {
		if p <= 0 {
			return 0
		}
		comm := processComm(ctx, p)
		if proc.Host != "" && strings.EqualFold(comm, proc.Host) {
			// The host rule governs an ancestor whose comm is the interpreter —
			// even when the comm list also names the host: an interpreter
			// process is this CLI only when its script argument says so, and a
			// bare comm match would claim every node running anything.
			if strings.EqualFold(filepath.Base(processScriptArg(ctx, p)), proc.Binary) {
				return p
			}
		} else if processMatchesComm(proc, comm) {
			return p
		}
		p = processPPID(ctx, p)
	}
	return 0
}

// processMatchesComm reports whether comm is one of the CLI's comm names.
func processMatchesComm(proc gigfacts.Process, comm string) bool {
	if comm == "" {
		return false
	}
	for _, name := range proc.Comm {
		if strings.EqualFold(comm, name) {
			return true
		}
	}
	return false
}

// processScriptArg returns the script a pid runs as its first ARGUMENT — argv[1]
// for an interpreter-hosted CLI (`node /path/gemini` → "/path/gemini"), or ""
// when the pid has no argument. Indirects through the test seam.
func processScriptArg(ctx context.Context, pid int) string {
	args := processArgsFn(ctx, pid)
	if len(args) < 2 {
		return ""
	}
	return args[1]
}

// processArgsFn is a package-level seam so the host rule is unit testable from
// a scripted command line. The platform readers live in the internal/proctree/procargs_*
// files; every one of them keeps argument boundaries intact, because gig's host
// rule matches the basename of a script path that may contain spaces.
var processArgsFn = proctree.Args

// processCommFn / processPPIDFn are package-level seams so the walk is unit
// testable without spawning a real ancestor chain (mirrors agentProcessAlive /
// findPortOwnerFn elsewhere in this package).
var (
	processCommFn = processCommImpl
	processPPIDFn = processPPIDImpl
)

// processComm returns the comm (executable basename) of the given pid, or "" on
// failure. Indirects through the test seam.
func processComm(ctx context.Context, pid int) string { return processCommFn(ctx, pid) }

// processPPID returns the parent pid of the given pid, or 0 on failure. Indirects
// through the test seam.
func processPPID(ctx context.Context, pid int) int { return processPPIDFn(ctx, pid) }

// processCommImpl reads a pid's comm (executable basename) by delegating to
// ports.ResolveCommand: Linux reads /proc/<pid>/comm with no subprocess;
// elsewhere it shells out to `ps -o comm=` via exec.CommandContext with a
// timeout. Reused rather than re-implemented so the two comm-resolution sites
// cannot drift.
func processCommImpl(ctx context.Context, pid int) string {
	if pid <= 0 {
		return ""
	}
	return ports.ResolveCommand(ctx, pid)
}

// processPPIDImpl returns a pid's parent pid, or 0 on failure. On Linux it reads
// the "PPid:" line of /proc/<pid>/status with no subprocess — unlike
// /proc/<pid>/stat, the status file is line-keyed, so the stat file's
// comm-with-spaces/parens field-indexing hazard does not apply. Elsewhere it
// shells out to `ps -o ppid= -p` via exec.CommandContext with a timeout. The
// fast path matters: the walk makes up to ~4 ppid lookups per hook fire, and
// hooks fire on every agent lifecycle event.
func processPPIDImpl(ctx context.Context, pid int) int {
	if pid <= 0 {
		return 0
	}
	if runtime.GOOS == "linux" {
		data, err := os.ReadFile(fmt.Sprintf("/proc/%d/status", pid))
		if err != nil {
			return 0
		}
		return parseProcStatusPPID(string(data))
	}
	cctx, cancel := context.WithTimeout(ctx, agentHookCmdTimeout)
	defer cancel()
	out, err := exec.CommandContext(cctx, "ps", "-o", "ppid=", "-p", strconv.Itoa(pid)).Output()
	if err != nil {
		return 0
	}
	ppid, err := strconv.Atoi(strings.TrimSpace(string(out)))
	if err != nil || ppid <= 0 {
		return 0
	}
	return ppid
}

// parseProcStatusPPID extracts the PPid value from /proc/<pid>/status content
// (a line of the form "PPid:\t<pid>"). Returns 0 when the line is absent or
// malformed, and for the kernel's own PPid 0 (pid 1 / kernel threads) — which
// correctly terminates the ancestor walk.
func parseProcStatusPPID(content string) int {
	for _, line := range strings.Split(content, "\n") {
		if !strings.HasPrefix(line, "PPid:") {
			continue
		}
		ppid, err := strconv.Atoi(strings.TrimSpace(strings.TrimPrefix(line, "PPid:")))
		if err != nil || ppid <= 0 {
			return 0
		}
		return ppid
	}
	return 0
}

// writeAgentStateFn is a package-level seam so runAgentHook can be tested without
// spawning tmux; the default writes via exec.CommandContext.
var writeAgentStateFn = writeAgentStateImpl

// writeAgentState writes the pane option with the UNCHANGED value schema
// "<state>:<epoch>[:<pid>]" — the pid segment is included only when pid > 0.
// Indirects through the test seam.
func writeAgentState(ctx context.Context, pane, state string, pid int) {
	writeAgentStateFn(ctx, pane, state, pid)
}

// agentHookTmuxRun is a package-level seam for the dual-write tmux invocation
// so tests can capture the argv without spawning tmux.
var agentHookTmuxRun = func(ctx context.Context, args []string) error {
	return tmux.Run(ctx, args, tmux.RunOpts{})
}

// dualWritePaneOption runs ONE tmux invocation that writes value to both the
// current pane option name and its retired previous-generation sibling:
//
//	tmux [-S <socket>] set-option -pt <pane> <new> <value> ; set-option -pt <pane> <old> <value>
//
// The `;` is a discrete argv element — tmux command chaining, no shell
// (Constitution §I), and one subprocess per hook fire instead of two. The
// legacy write is the deprecation-window contract: readers on older installs
// (and fab-kit) still read the retired name, so the write must land under both
// until the follow-up removal change drops the second command. Any error is
// swallowed — the hook must never fail the agent.
//
// The server is targeted via `-S <socket>` derived from the ORIGINAL $TMUX
// (tmux.OriginalTMUX), NOT os.Getenv("TMUX"): internal/tmux's init() strips
// $TMUX from the process so the daemon's bare tmux calls hit the default socket,
// and importing that package here triggers that strip. OriginalTMUX captures the
// value in a package-level var initializer that runs before init(), so it holds
// the caller's real socket — the pane's own server. Deriving -S from it (rather
// than relying on the child re-exporting $TMUX) also survives hook contexts like
// `tmux run-shell` that set $TMUX_PANE but not $TMUX. When it is empty we fall
// back to a bare invocation (best effort — the wrapper's `|| true` still holds).
func dualWritePaneOption(ctx context.Context, pane, option, legacyOption, value string) {
	args := tmuxSocketArgs(tmux.OriginalTMUX)
	args = append(args,
		"set-option", "-pt", pane, option, value,
		";",
		"set-option", "-pt", pane, legacyOption, value,
	)
	cctx, cancel := context.WithTimeout(ctx, agentHookCmdTimeout)
	defer cancel()
	// Errors are intentionally ignored (never-fail contract).
	_ = agentHookTmuxRun(cctx, args)
}

// writeAgentStateImpl writes the agent-state pane option under both names
// (dual-write — see dualWritePaneOption). Nothing user-provided is
// interpolated into a shell: state is a fixed registry literal, pane and
// socket are passed as discrete argv elements, and pid is an integer.
func writeAgentStateImpl(ctx context.Context, pane, state string, pid int) {
	value := formatAgentStateValue(state, time.Now().Unix(), pid)
	dualWritePaneOption(ctx, pane, tmux.AgentStateOption, tmux.LegacyAgentStateOption, value)
}

// writeAgentSessionFn is a package-level seam so runAgentHook can be tested
// without spawning tmux; the default writes via exec.CommandContext.
var writeAgentSessionFn = writeAgentSessionImpl

// writeAgentSession writes the @rk_pane_agent_session pane option with value
// "<provider>:<sessionID>". Indirects through the test seam.
func writeAgentSession(ctx context.Context, pane, provider, sessionID string) {
	writeAgentSessionFn(ctx, pane, provider, sessionID)
}

// writeAgentSessionImpl writes the agent-session pane option under both names
// (dual-write — see dualWritePaneOption). Nothing user-provided is interpolated
// into a shell: provider is a fixed registry comm literal, sessionID is a
// pre-validated argv element (isValidSessionID rejects whitespace/control),
// and pane/socket are discrete argv elements.
func writeAgentSessionImpl(ctx context.Context, pane, provider, sessionID string) {
	value := fmt.Sprintf("%s:%s", provider, sessionID)
	dualWritePaneOption(ctx, pane, agentSessionOption, tmux.LegacyAgentSessionOption, value)
}

// formatAgentStateValue formats the cross-repo @rk_agent_state value
// (docs/specs/agent-state.md § The Option): "<state>:<epoch_seconds>" when no
// pid was resolved (pid <= 0 — the two-segment legacy form readers fall back
// on), "<state>:<epoch_seconds>:<pid>" when one was. Pure — epoch is a
// parameter — so the byte-level contract is a testable unit; the schema is
// UNCHANGED by the agent hook indirection and readers (parseAgentState, the
// reconciler) are untouched.
func formatAgentStateValue(state string, epoch int64, pid int) string {
	if pid > 0 {
		return fmt.Sprintf("%s:%d:%d", state, epoch, pid)
	}
	return fmt.Sprintf("%s:%d", state, epoch)
}

// tmuxSocketArgs derives the `-S <socket>` server-targeting prefix from a $TMUX
// value, whose format is "<socket_path>,<server_pid>,<session_id>". The socket
// path is the first comma-separated field. Returns an empty slice when the value
// is unset or malformed (bare-tmux fallback to the default socket).
func tmuxSocketArgs(tmuxEnv string) []string {
	if tmuxEnv == "" {
		return nil
	}
	socket := tmuxEnv
	if i := strings.IndexByte(socket, ','); i >= 0 {
		socket = socket[:i]
	}
	if socket == "" {
		return nil
	}
	return []string{"-S", socket}
}

const (
	stepTPSMinElapsedMS = 200
	stepTPSMaxElapsedMS = 600_000
)

var (
	hookChatStatsFn       = gigfacts.ChatStats
	hookNowFn             = time.Now
	hookPaneOptionGetFn   = hookPaneOptionGetImpl
	hookPaneOptionSetFn   = hookPaneOptionSetImpl
	hookPaneOptionUnsetFn = hookPaneOptionUnsetImpl
)

func hookPaneOptionGetImpl(ctx context.Context, pane, option string) string {
	args := tmuxSocketArgs(tmux.OriginalTMUX)
	args = append(args, "show-options", "-p", "-qv", "-t", pane, option)
	cctx, cancel := context.WithTimeout(ctx, agentHookCmdTimeout)
	defer cancel()
	out, err := tmux.RunOutput(cctx, args, tmux.RunOpts{})
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

func hookPaneOptionSetImpl(ctx context.Context, pane, option, value string) {
	args := tmuxSocketArgs(tmux.OriginalTMUX)
	args = append(args, "set-option", "-p", "-t", pane, option, value)
	cctx, cancel := context.WithTimeout(ctx, agentHookCmdTimeout)
	defer cancel()
	_ = agentHookTmuxRun(cctx, args)
}

func hookPaneOptionUnsetImpl(ctx context.Context, pane, option string) {
	args := tmuxSocketArgs(tmux.OriginalTMUX)
	args = append(args, "set-option", "-p", "-u", "-t", pane, option)
	cctx, cancel := context.WithTimeout(ctx, agentHookCmdTimeout)
	defer cancel()
	_ = agentHookTmuxRun(cctx, args)
}

// updateHookContextUsage brackets LLM generation steps with @rk_pane_step_start,
// clears @rk_pane_context_usage on mid-turn compaction or session change, and
// queries gigfacts.ChatStats on idle/tool_start/waiting/session_end to stamp
// @rk_pane_context_usage.
func updateHookContextUsage(ctx context.Context, pane, agent, sessionID string, validSession bool, moment agentHookMoment, writeState, payloadOK bool, source string, facts hookFacts, pid int) {
	//exhaustive:enforce
	switch moment {
	case momentStamp, momentSessionStart:
		if payloadOK && (source == "clear" || isMidTurnSource(source, facts)) {
			hookPaneOptionUnsetFn(ctx, pane, tmux.PaneContextUsageOption)
			hookPaneOptionUnsetFn(ctx, pane, tmux.PaneStepStartOption)
			return
		}
		if validSession {
			newRef := agent + ":" + sessionID
			if existing := hookPaneOptionGetFn(ctx, pane, tmux.PaneContextUsageOption); existing != "" {
				parts := strings.Split(existing, "|")
				if len(parts) >= 6 && parts[5] != newRef {
					hookPaneOptionUnsetFn(ctx, pane, tmux.PaneContextUsageOption)
					hookPaneOptionUnsetFn(ctx, pane, tmux.PaneStepStartOption)
				}
			}
		}
	case momentActive, momentTurnStart, momentToolEnd:
		if writeState && pid > 0 {
			hookPaneOptionSetFn(ctx, pane, tmux.PaneStepStartOption, fmt.Sprintf("%d:%d", hookNowFn().UnixMilli(), pid))
		}
	case momentIdle, momentToolStart, momentWaiting, momentSessionEnd:
		if !writeState || pid <= 0 {
			return
		}
		var ref string
		if validSession {
			ref = agent + ":" + sessionID
		} else {
			ref = hookPaneOptionGetFn(ctx, pane, tmux.AgentSessionOption)
		}
		if !gigfacts.ValidChatRef(ref) {
			return
		}
		stats, err := hookChatStatsFn(ctx, ref)
		if err != nil {
			if errors.Is(err, gigfacts.ErrChatStatsUnavailable) {
				hookPaneOptionUnsetFn(ctx, pane, tmux.PaneContextUsageOption)
			}
			return
		}
		observedTime, err := time.Parse(time.RFC3339Nano, stats.ObservedAt)
		if err != nil {
			observedTime, err = time.Parse(time.RFC3339, stats.ObservedAt)
			if err != nil {
				return
			}
		}
		observedUnix := observedTime.Unix()
		if observedUnix <= 0 {
			return
		}

		tps := 0.0
		if stats.TPS != nil && *stats.TPS > 0 {
			tps = *stats.TPS
		} else if stats.OutputTokens != nil && *stats.OutputTokens > 0 {
			if stepStartMS, stepPID, ok := parseStepStartValue(hookPaneOptionGetFn(ctx, pane, tmux.PaneStepStartOption)); ok && stepPID == pid {
				elapsedMS := hookNowFn().UnixMilli() - stepStartMS
				if elapsedMS >= stepTPSMinElapsedMS && elapsedMS <= stepTPSMaxElapsedMS {
					tps = math.Round((float64(*stats.OutputTokens)/(float64(elapsedMS)/1000.0))*10) / 10
				}
			}
		}
		if tps <= 0 {
			if prevTPS := preservedSameObservationTPS(hookPaneOptionGetFn(ctx, pane, tmux.PaneContextUsageOption), observedUnix, pid, ref); prevTPS > 0 {
				tps = prevTPS
			}
		}

		capTokens := 0
		if stats.CapacityTokens != nil && *stats.CapacityTokens > 0 {
			capTokens = *stats.CapacityTokens
		}
		outTokens := 0
		if stats.OutputTokens != nil && *stats.OutputTokens > 0 {
			outTokens = *stats.OutputTokens
		}
		model := ""
		if stats.Model != nil {
			model = *stats.Model
		}
		effort := ""
		if stats.Effort != nil {
			effort = *stats.Effort
		}
		val := tmux.FormatPaneContextUsage(stats.UsedTokens, capTokens, outTokens, tps, observedUnix, pid, ref, model, effort)
		hookPaneOptionSetFn(ctx, pane, tmux.PaneContextUsageOption, val)
		hookPaneOptionUnsetFn(ctx, pane, tmux.PaneStepStartOption)
	}
}

func parseStepStartValue(raw string) (epochMS int64, pid int, ok bool) {
	raw = strings.TrimSpace(raw)
	msStr, pidStr, found := strings.Cut(raw, ":")
	if !found {
		return 0, 0, false
	}
	ms, err := strconv.ParseInt(msStr, 10, 64)
	if err != nil || ms <= 0 {
		return 0, 0, false
	}
	p, err := strconv.Atoi(pidStr)
	if err != nil || p <= 0 {
		return 0, 0, false
	}
	return ms, p, true
}

func preservedSameObservationTPS(existingRaw string, observedUnix int64, pid int, ref string) float64 {
	parts := strings.Split(strings.TrimSpace(existingRaw), "|")
	if len(parts) < 7 || len(parts) > 9 {
		return 0
	}
	prevObs, err := strconv.ParseInt(parts[3], 10, 64)
	if err != nil || prevObs != observedUnix {
		return 0
	}
	prevPID, err := strconv.Atoi(parts[4])
	if err != nil || prevPID != pid {
		return 0
	}
	if parts[5] != ref {
		return 0
	}
	prevTPS, err := strconv.ParseFloat(parts[2], 64)
	if err != nil || prevTPS <= 0 || math.IsNaN(prevTPS) || math.IsInf(prevTPS, 0) {
		return 0
	}
	return prevTPS
}
