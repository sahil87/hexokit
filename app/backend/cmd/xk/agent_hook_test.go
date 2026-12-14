package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"hexokit/internal/gigfacts"
	"hexokit/internal/tmux"

	"github.com/spf13/cobra"
)

// fakeProc models a process tree for the ancestor-walk tests: pid → (comm,
// argv, ppid).
type fakeProc struct {
	comm string
	args []string
	ppid int
}

// claudeProc is claude's process block from gig's v0.5.3 facts.
var claudeProc = gigfacts.Process{Comm: []string{"claude", "claude-code"}, Binary: "claude"}

// installFakeProcTree points the process-inspection seams at an in-memory tree so
// resolveAgentPID can be tested without spawning real ancestor chains. It returns
// a restore func for the test to defer.
func installFakeProcTree(t *testing.T, tree map[int]fakeProc) {
	t.Helper()
	origComm, origPPID, origArgs := processCommFn, processPPIDFn, processArgsFn
	processCommFn = func(_ context.Context, pid int) string {
		if p, ok := tree[pid]; ok {
			return p.comm
		}
		return ""
	}
	processPPIDFn = func(_ context.Context, pid int) int {
		if p, ok := tree[pid]; ok {
			return p.ppid
		}
		return 0
	}
	processArgsFn = func(_ context.Context, pid int) []string {
		if p, ok := tree[pid]; ok {
			return p.args
		}
		return nil
	}
	t.Cleanup(func() {
		processCommFn, processPPIDFn, processArgsFn = origComm, origPPID, origArgs
	})
}

func TestResolveAgentPIDWalksToAgentAncestor(t *testing.T) {
	// Chain: rk(100) → sh(101) → hook-shell(102) → claude(103) → login-shell(104)
	// The walk starts at the parent (101) and must climb to the claude pid (103).
	installFakeProcTree(t, map[int]fakeProc{
		101: {comm: "sh", ppid: 102},
		102: {comm: "bash", ppid: 103},
		103: {comm: "claude", ppid: 104},
		104: {comm: "zsh", ppid: 1},
	})

	got := resolveAgentPID(context.Background(), 101, claudeProc)
	if got != 103 {
		t.Errorf("resolveAgentPID = %d, want 103 (the claude ancestor)", got)
	}
}

func TestResolveAgentPIDMatchesImmediateParent(t *testing.T) {
	// When the hook's parent IS the agent (non-wrapped launch), the walk returns
	// the start pid itself.
	installFakeProcTree(t, map[int]fakeProc{
		200: {comm: "claude", ppid: 1},
	})
	if got := resolveAgentPID(context.Background(), 200, claudeProc); got != 200 {
		t.Errorf("resolveAgentPID = %d, want 200 (parent is the agent)", got)
	}
}

func TestResolveAgentPIDExhaustsBoundReturnsZero(t *testing.T) {
	// A chain of shells with the claude ancestor BEYOND the 5-hop bound must
	// return 0 (→ omit the pid segment) rather than a wrong pid.
	tree := map[int]fakeProc{}
	// pids 300..306 are all shells; 307 is claude — 7 hops up, past the bound.
	for pid := 300; pid <= 306; pid++ {
		tree[pid] = fakeProc{comm: "sh", ppid: pid + 1}
	}
	tree[307] = fakeProc{comm: "claude", ppid: 1}
	installFakeProcTree(t, tree)

	if got := resolveAgentPID(context.Background(), 300, claudeProc); got != 0 {
		t.Errorf("resolveAgentPID = %d, want 0 (claude ancestor is past the %d-hop bound)", got, agentHookAncestorHops)
	}
}

func TestResolveAgentPIDDeadAncestorReturnsZero(t *testing.T) {
	// A missing/dead ancestor (ppid resolves to 0 mid-walk) returns 0.
	installFakeProcTree(t, map[int]fakeProc{
		400: {comm: "sh", ppid: 0}, // parent unknown
	})
	if got := resolveAgentPID(context.Background(), 400, claudeProc); got != 0 {
		t.Errorf("resolveAgentPID = %d, want 0 (ancestor chain broke)", got)
	}
}

// TestResolveAgentPIDMatchesAnyCommName: gig's comm list can hold several
// names (kimi → kimi, kimi-code); any of them identifies the ancestor.
func TestResolveAgentPIDMatchesAnyCommName(t *testing.T) {
	installFakeProcTree(t, map[int]fakeProc{
		500: {comm: "sh", ppid: 501},
		501: {comm: "kimi-code", ppid: 1},
	})
	proc := gigfacts.Process{Comm: []string{"kimi", "kimi-code"}, Binary: "kimi"}
	if got := resolveAgentPID(context.Background(), 500, proc); got != 501 {
		t.Errorf("resolveAgentPID = %d, want 501 (the kimi-code ancestor)", got)
	}
}

// TestResolveAgentPIDHostRule: a script CLI under an interpreter matches only
// when the interpreter's first argument is the CLI's binary — the rule that
// recognizes gemini (a node script) without treating every node as an agent.
func TestResolveAgentPIDHostRule(t *testing.T) {
	proc := gigfacts.Process{Comm: []string{"gemini"}, Host: "node", Binary: "gemini"}

	installFakeProcTree(t, map[int]fakeProc{
		600: {comm: "sh", ppid: 601},
		601: {comm: "node", args: []string{"node", "/usr/local/bin/gemini"}, ppid: 1},
	})
	if got := resolveAgentPID(context.Background(), 600, proc); got != 601 {
		t.Errorf("resolveAgentPID = %d, want 601 (node running the gemini script)", got)
	}

	installFakeProcTree(t, map[int]fakeProc{
		600: {comm: "sh", ppid: 601},
		601: {comm: "node", args: []string{"node", "/usr/local/bin/some-other-tool"}, ppid: 1},
	})
	if got := resolveAgentPID(context.Background(), 600, proc); got != 0 {
		t.Errorf("resolveAgentPID = %d, want 0 (node running another script)", got)
	}

	// A comm list that also names the host cannot smuggle a host-comm process
	// past the script check: for an ancestor whose comm equals the host, the
	// script argument is required even though the comm list matches.
	procWithHostComm := gigfacts.Process{Comm: []string{"gemini", "node"}, Host: "node", Binary: "gemini"}
	installFakeProcTree(t, map[int]fakeProc{
		600: {comm: "sh", ppid: 601},
		601: {comm: "node", args: []string{"node", "/tmp/other"}, ppid: 1},
	})
	if got := resolveAgentPID(context.Background(), 600, procWithHostComm); got != 0 {
		t.Errorf("resolveAgentPID with the host in the comm list = %d, want 0 (node running another script)", got)
	}
	installFakeProcTree(t, map[int]fakeProc{
		600: {comm: "sh", ppid: 601},
		601: {comm: "node", args: []string{"node", "/usr/local/bin/gemini"}, ppid: 1},
	})
	if got := resolveAgentPID(context.Background(), 600, procWithHostComm); got != 601 {
		t.Errorf("resolveAgentPID with the host in the comm list = %d, want 601 (the script still matches)", got)
	}
}

// TestProcessScriptArgUsesFirstArgument pins the production reader: the script
// is argv[1], after the interpreter's argv[0] — the argument gig's host rule
// names. A path containing spaces stays one argument.
func TestProcessScriptArgUsesFirstArgument(t *testing.T) {
	orig := processArgsFn
	processArgsFn = func(_ context.Context, pid int) []string {
		switch pid {
		case 42:
			return []string{"node", "/usr/local/bin/gemini", "--yolo"}
		case 43:
			return []string{"node"}
		case 44:
			return []string{"node", "/opt/Agent Tools/gemini"}
		}
		return nil
	}
	t.Cleanup(func() { processArgsFn = orig })

	if got := processScriptArg(context.Background(), 42); got != "/usr/local/bin/gemini" {
		t.Errorf("processScriptArg = %q, want /usr/local/bin/gemini (argv[1])", got)
	}
	if got := processScriptArg(context.Background(), 43); got != "" {
		t.Errorf("processScriptArg with no script = %q, want empty", got)
	}
	if got := processScriptArg(context.Background(), 44); got != "/opt/Agent Tools/gemini" {
		t.Errorf("processScriptArg with a spaced path = %q, want the path intact", got)
	}
}

// kernProcArgs2Fixture renders the native kern.procargs2 layout: a
// little-endian 32-bit argc, the NUL-terminated saved executable path, NUL
// padding, then the NUL-terminated arguments, then the environment.
func kernProcArgs2Fixture(execPath string, argv []string) []byte {
	var raw bytes.Buffer
	if err := binary.Write(&raw, binary.LittleEndian, uint32(len(argv))); err != nil {
		panic(err)
	}
	raw.WriteString(execPath)
	raw.WriteByte(0)
	raw.Write([]byte{0, 0}) // padding between the saved path and argv
	for _, arg := range argv {
		raw.WriteString(arg)
		raw.WriteByte(0)
	}
	raw.WriteString("PATH=/bin")
	return raw.Bytes()
}

// TestParseKernProcArgs2KeepsBoundaries covers the macOS argv parse on the
// native layout — the saved path and padding are skipped, and a script path
// with spaces stays one argument, the property gig's host rule matches on.
func TestParseKernProcArgs2KeepsBoundaries(t *testing.T) {
	argv := []string{"node", "/opt/Agent Tools/gemini", "--yolo"}
	args := parseKernProcArgs2(kernProcArgs2Fixture("/usr/local/bin/node", argv))
	if !reflect.DeepEqual(args, argv) {
		t.Fatalf("parseKernProcArgs2 = %q, want %q", args, argv)
	}
	if base := filepath.Base(args[1]); base != "gemini" {
		t.Errorf("basename of the script = %q, want gemini", base)
	}

	// A single-argument process: no script argument, no crash.
	if args := parseKernProcArgs2(kernProcArgs2Fixture("/usr/local/bin/node", []string{"node"})); !reflect.DeepEqual(args, []string{"node"}) {
		t.Errorf("parseKernProcArgs2 one-arg = %q, want [node]", args)
	}

	// No fixed cap on argc: a vector well above 4,096 short arguments still
	// decodes, spaced script intact (Darwin budgets argument bytes, not a
	// fixed argument count).
	many := make([]string, 5000)
	many[0], many[1] = "node", "/opt/Agent Tools/gemini"
	for i := 2; i < len(many); i++ {
		many[i] = "-short"
	}
	args = parseKernProcArgs2(kernProcArgs2Fixture("/usr/local/bin/node", many))
	if len(args) != len(many) {
		t.Fatalf("parseKernProcArgs2 above the old cap = %d args, want %d", len(args), len(many))
	}
	if args[1] != many[1] || args[len(args)-1] != many[len(many)-1] {
		t.Errorf("script argument above the old cap = %q, want %q intact", args[1], many[1])
	}

	for name, bad := range map[string][]byte{
		"empty":         nil,
		"argc only":     {3, 0, 0, 0},
		"truncated":     append([]byte{2, 0, 0, 0}, '/'),
		"zero argc":     {0, 0, 0, 0},
		"huge argc":     {0, 0, 1, 0},
		"argv past end": append([]byte{3, 0, 0, 0, 'x', 0, 0, 0}, []byte("only-one")...),
		// argc claiming more arguments than the buffer holds.
		"argc overruns": func() []byte {
			b := kernProcArgs2Fixture("/usr/local/bin/node", []string{"node", "script"})
			b[0] = 4 // argc 4, two arguments present
			return b
		}(),
		// A buffer ending mid-argument is truncated, not a complete argv: the
		// final argument must be NUL-terminated, or a cut-off script basename
		// could select a pid.
		"unterminated final": func() []byte {
			var raw bytes.Buffer
			if err := binary.Write(&raw, binary.LittleEndian, uint32(2)); err != nil {
				panic(err)
			}
			raw.WriteString("/usr/local/bin/node")
			raw.WriteByte(0)
			raw.Write([]byte{0, 0})
			raw.WriteString("node")
			raw.WriteByte(0)
			raw.WriteString("/opt/Agent Tools/gemini") // no trailing NUL
			return raw.Bytes()
		}(),
	} {
		if got := parseKernProcArgs2(bad); got != nil {
			t.Errorf("parseKernProcArgs2(%s) = %q, want nil", name, got)
		}
	}
}

// TestProcessArgsImplReadsCmdline exercises the real reader on this process: a
// non-empty argument list whose argv[0] is the running binary.
func TestProcessArgsImplReadsCmdline(t *testing.T) {
	args := processArgsImpl(context.Background(), os.Getpid())
	if len(args) == 0 || args[0] == "" {
		t.Fatalf("processArgsImpl(self) = %v, want at least argv[0]", args)
	}
}

// TestResolveAgentPIDWithoutFacts: no seed cache means no process facts, so
// the walk never guesses a pid.
func TestResolveAgentPIDWithoutFacts(t *testing.T) {
	installFakeProcTree(t, map[int]fakeProc{
		700: {comm: "claude", ppid: 1},
	})
	if got := resolveAgentPID(context.Background(), 700, gigfacts.Process{}); got != 0 {
		t.Errorf("resolveAgentPID = %d, want 0 with no facts", got)
	}
}

// captureWrite installs a writeAgentState seam that records its last call.
type writeCall struct {
	called bool
	pane   string
	state  string
	pid    int
}

func captureWrite(t *testing.T) *writeCall {
	t.Helper()
	rec := &writeCall{}
	orig := writeAgentStateFn
	writeAgentStateFn = func(_ context.Context, pane, state string, pid int) {
		rec.called = true
		rec.pane, rec.state, rec.pid = pane, state, pid
	}
	t.Cleanup(func() { writeAgentStateFn = orig })
	return rec
}

func TestRunAgentHookNoPaneNoWrite(t *testing.T) {
	t.Setenv("TMUX_PANE", "")
	rec := captureWrite(t)
	// Also fail the test loudly if the walk seam is even consulted.
	origComm := processCommFn
	processCommFn = func(context.Context, int) string {
		t.Fatal("ancestor walk should not run when $TMUX_PANE is unset")
		return ""
	}
	t.Cleanup(func() { processCommFn = origComm })

	runAgentHook(context.Background(), "claude", "active", hookFlagSet{})
	if rec.called {
		t.Error("no $TMUX_PANE must mean no write")
	}
}

func TestRunAgentHookUnknownStateNoWrite(t *testing.T) {
	t.Setenv("TMUX_PANE", "%3")
	rec := captureWrite(t)
	runAgentHook(context.Background(), "claude", "busy", hookFlagSet{}) // not a canonical state
	if rec.called {
		t.Error("an unknown state must not write")
	}
}

func TestRunAgentHookInvalidAgentNameNoWrite(t *testing.T) {
	t.Setenv("TMUX_PANE", "%3")
	rec := captureWrite(t)
	// gig's name grammar is the only gate now: any well-formed token is
	// accepted (a new CLI needs no hexokit release), an ill-formed one no-ops.
	runAgentHook(context.Background(), "Not An Agent", "active", hookFlagSet{})
	if rec.called {
		t.Error("an ill-formed --agent must not write")
	}
}

func TestRunAgentHookWritesWithResolvedPid(t *testing.T) {
	t.Setenv("TMUX_PANE", "%7")
	rec := captureWrite(t)
	// The hook's parent chain resolves to a claude pid.
	installFakeProcTree(t, map[int]fakeProc{
		// os.Getppid() is the real parent; make it resolve to claude directly by
		// mapping ANY pid to a claude ancestor one hop up.
	})
	// Override the seam to always find claude at the immediate parent, regardless
	// of the real getppid value.
	origComm := processCommFn
	processCommFn = func(_ context.Context, _ int) string { return "claude" }
	t.Cleanup(func() { processCommFn = origComm })

	runAgentHook(context.Background(), "claude", "waiting", hookFlagSet{})
	if !rec.called {
		t.Fatal("a valid invocation inside tmux must write")
	}
	if rec.pane != "%7" || rec.state != agentStateWaiting {
		t.Errorf("wrote (pane=%q state=%q), want (%%7, waiting)", rec.pane, rec.state)
	}
	if rec.pid <= 0 {
		t.Errorf("pid = %d, want the resolved (>0) claude pid", rec.pid)
	}
}

func TestRunAgentHookWritesTwoSegmentWhenWalkFails(t *testing.T) {
	t.Setenv("TMUX_PANE", "%7")
	rec := captureWrite(t)
	// No ancestor matches claude → the walk returns 0 → the value must omit the
	// pid segment (two-segment legacy fallback), never a wrong pid.
	origComm := processCommFn
	processCommFn = func(_ context.Context, _ int) string { return "bash" }
	origPPID := processPPIDFn
	processPPIDFn = func(_ context.Context, _ int) int { return 0 } // chain breaks immediately
	t.Cleanup(func() { processCommFn, processPPIDFn = origComm, origPPID })

	runAgentHook(context.Background(), "claude", "idle", hookFlagSet{})
	if !rec.called {
		t.Fatal("a valid state inside tmux must still write, just without a pid")
	}
	if rec.pid != 0 {
		t.Errorf("pid = %d, want 0 (walk failed → omit the pid segment)", rec.pid)
	}
}

// agentSessionCall records a single writeAgentSession invocation for the test
// seam.
type agentSessionCall struct {
	called             bool
	pane, provider, id string
}

// captureAgentSession swaps the writeAgentSession seam for one that records its
// arguments.
func captureAgentSession(t *testing.T) *agentSessionCall {
	t.Helper()
	rec := &agentSessionCall{}
	orig := writeAgentSessionFn
	writeAgentSessionFn = func(_ context.Context, pane, provider, sessionID string) {
		rec.called = true
		rec.pane, rec.provider, rec.id = pane, provider, sessionID
	}
	t.Cleanup(func() { writeAgentSessionFn = orig })
	return rec
}

// setHookStdin swaps the stdin seam for a reader over the given payload.
func setHookStdin(t *testing.T, payload string) {
	t.Helper()
	orig := hookStdinFn
	hookStdinFn = func() io.Reader { return strings.NewReader(payload) }
	t.Cleanup(func() { hookStdinFn = orig })
}

// hookSessionIDFrom mirrors the production composition (readHookInput feeding
// isValidSessionID — agent_hook.go's stamp path): the payload's validated
// session id, or "" on any failure.
func hookSessionIDFrom(r io.Reader) string {
	in, ok := readHookInput(r)
	if !ok || !isValidSessionID(in.SessionID) {
		return ""
	}
	return in.SessionID
}

func TestHookSessionIDValidation(t *testing.T) {
	const uuid = "6f0d9e2a-1c3b-4f7e-9a2d-8b5c4e1f0a37"
	cases := []struct {
		name    string
		payload string
		want    string
	}{
		{"valid", `{"session_id":"` + uuid + `","transcript_path":"/x/y.jsonl","hook_event_name":"Stop"}`, uuid},
		{"extra unknown keys tolerated", `{"cwd":"/tmp","session_id":"` + uuid + `"}`, uuid},
		{"absent session_id", `{"hook_event_name":"Stop"}`, ""},
		{"empty session_id", `{"session_id":""}`, ""},
		{"whitespace session_id rejected", `{"session_id":"has space"}`, ""},
		{"empty stdin", "", ""},
		{"non-JSON stdin", "not json at all", ""},
		{"leading object only (single-object decode)", `{"session_id":"` + uuid + `"}{"session_id":"other"}`, uuid},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := hookSessionIDFrom(strings.NewReader(c.payload))
			if got != c.want {
				t.Errorf("hookSessionIDFrom(%q) = %q, want %q", c.payload, got, c.want)
			}
		})
	}
}

func TestHookSessionIDOversizedIsRejectedNotHung(t *testing.T) {
	// A > 1 MiB payload whose closing brace lies beyond the LimitReader bound: the
	// decode fails (unexpected EOF) and yields "" — bounded, never blocks.
	var b strings.Builder
	b.WriteString(`{"session_id":"`)
	b.WriteString(strings.Repeat("a", (1<<20)+16))
	b.WriteString(`"}`)
	if got := hookSessionIDFrom(strings.NewReader(b.String())); got != "" {
		t.Errorf("oversized payload = %q, want empty (bounded read)", got)
	}
}

func TestHookSessionIDNilReader(t *testing.T) {
	if got := hookSessionIDFrom(nil); got != "" {
		t.Errorf("nil reader = %q, want empty", got)
	}
}

func TestRunAgentHookStampsAgentSessionOnStateFire(t *testing.T) {
	const uuid = "6f0d9e2a-1c3b-4f7e-9a2d-8b5c4e1f0a37"
	t.Setenv("TMUX_PANE", "%7")
	rec := captureWrite(t)
	sess := captureAgentSession(t)
	setHookStdin(t, `{"session_id":"`+uuid+`"}`)
	origComm := processCommFn
	processCommFn = func(_ context.Context, _ int) string { return "claude" }
	t.Cleanup(func() { processCommFn = origComm })

	runAgentHook(context.Background(), "claude", "active", hookFlagSet{})

	if !rec.called || rec.state != agentStateActive {
		t.Errorf("agent-state write: called=%v state=%q, want true/active", rec.called, rec.state)
	}
	if !sess.called {
		t.Fatal("a state fire with a session id must ALSO stamp @rk_pane_agent_session")
	}
	if sess.pane != "%7" || sess.provider != "claude" || sess.id != uuid {
		t.Errorf("agent-session stamp = (pane=%q provider=%q id=%q), want (%%7, claude, %s)", sess.pane, sess.provider, sess.id, uuid)
	}
}

func TestRunAgentHookStateFireNoSessionIDNoAgentSession(t *testing.T) {
	t.Setenv("TMUX_PANE", "%7")
	rec := captureWrite(t)
	sess := captureAgentSession(t)
	setHookStdin(t, `{"hook_event_name":"Stop"}`) // no session_id
	origComm := processCommFn
	processCommFn = func(_ context.Context, _ int) string { return "claude" }
	t.Cleanup(func() { processCommFn = origComm })

	runAgentHook(context.Background(), "claude", "idle", hookFlagSet{})

	if !rec.called {
		t.Error("agent-state must still be written when there is no session id")
	}
	if sess.called {
		t.Error("no session id must mean no agent-session stamp")
	}
}

func TestRunAgentHookStampTokenWritesAgentSessionAndIdle(t *testing.T) {
	const uuid = "abc-123-def"
	t.Setenv("TMUX_PANE", "%9")
	rec := captureWrite(t)
	sess := captureAgentSession(t)
	setHookStdin(t, `{"session_id":"`+uuid+`","source":"startup"}`)
	origComm := processCommFn
	processCommFn = func(_ context.Context, _ int) string { return "claude" }
	t.Cleanup(func() { processCommFn = origComm })

	runAgentHook(context.Background(), "claude", agentHookStampToken, hookFlagSet{})

	// The stamp token's boot write: idle agent-state (the boot-ready signal),
	// with the resolved pid, overwriting any stale state from a previous agent.
	if !rec.called || rec.pane != "%9" || rec.state != agentStateIdle {
		t.Errorf("boot write = (called=%v pane=%q state=%q), want (true, %%9, idle)", rec.called, rec.pane, rec.state)
	}
	if rec.pid <= 0 {
		t.Errorf("pid = %d, want the resolved (>0) claude pid", rec.pid)
	}
	if !sess.called || sess.pane != "%9" || sess.provider != "claude" || sess.id != uuid {
		t.Errorf("stamp agent-session = (called=%v pane=%q provider=%q id=%q), want (true, %%9, claude, %s)", sess.called, sess.pane, sess.provider, sess.id, uuid)
	}
}

func TestRunAgentHookStampTokenBootWriteSources(t *testing.T) {
	const uuid = "abc-123-def"
	// The boot write fires on the session-begin sources and on a parsed payload
	// with no source field; source=compact (mid-turn) and an unparseable payload
	// withhold it — an idle write there could clobber a live active state.
	cases := []struct {
		name      string
		payload   string
		wantState bool
	}{
		{"startup", `{"session_id":"` + uuid + `","source":"startup"}`, true},
		{"resume", `{"session_id":"` + uuid + `","source":"resume"}`, true},
		{"clear", `{"session_id":"` + uuid + `","source":"clear"}`, true},
		{"no source field", `{"session_id":"` + uuid + `"}`, true},
		{"compact fires mid-turn — no idle write", `{"session_id":"` + uuid + `","source":"compact"}`, false},
		{"unparseable payload — fail-safe", `not json`, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("TMUX_PANE", "%9")
			rec := captureWrite(t)
			sess := captureAgentSession(t)
			setHookStdin(t, tc.payload)
			origComm := processCommFn
			processCommFn = func(_ context.Context, _ int) string { return "claude" }
			t.Cleanup(func() { processCommFn = origComm })

			runAgentHook(context.Background(), "claude", agentHookStampToken, hookFlagSet{})

			if rec.called != tc.wantState {
				t.Errorf("state write = %v, want %v", rec.called, tc.wantState)
			}
			if rec.called && rec.state != agentStateIdle {
				t.Errorf("state = %q, want idle", rec.state)
			}
			// The agent-session stamp keys on the session id alone — source never gates it.
			wantStamp := tc.payload != "not json"
			if sess.called != wantStamp {
				t.Errorf("agent-session stamp = %v, want %v", sess.called, wantStamp)
			}
		})
	}
}

func TestRunAgentHookStampTokenNoSessionIDNoWrite(t *testing.T) {
	t.Setenv("TMUX_PANE", "%9")
	rec := captureWrite(t)
	sess := captureAgentSession(t)
	setHookStdin(t, ``) // no stdin → no session id
	runAgentHook(context.Background(), "claude", agentHookStampToken, hookFlagSet{})
	if rec.called || sess.called {
		t.Errorf("stamp with no session id must write nothing (state=%v session=%v)", rec.called, sess.called)
	}
}

func TestRunAgentHookUnknownTokenNoWrite(t *testing.T) {
	t.Setenv("TMUX_PANE", "%9")
	rec := captureWrite(t)
	sess := captureAgentSession(t)
	setHookStdin(t, `{"session_id":"abc-123"}`)
	runAgentHook(context.Background(), "claude", "busy", hookFlagSet{}) // neither a state nor stamp
	if rec.called || sess.called {
		t.Errorf("an unknown token must write nothing (state=%v session=%v)", rec.called, sess.called)
	}
}

func TestRunAgentHookMalformedSessionIDNotStamped(t *testing.T) {
	t.Setenv("TMUX_PANE", "%7")
	captureWrite(t)
	sess := captureAgentSession(t)
	setHookStdin(t, `{"session_id":"has space"}`) // rejected by isValidSessionID
	origComm := processCommFn
	processCommFn = func(_ context.Context, _ int) string { return "claude" }
	t.Cleanup(func() { processCommFn = origComm })

	runAgentHook(context.Background(), "claude", "active", hookFlagSet{})
	if sess.called {
		t.Error("a whitespace-bearing session id must never be stamped")
	}
}

func TestIsValidSessionID(t *testing.T) {
	for _, s := range []string{"abc", "6f0d9e2a-1c3b-4f7e-9a2d-8b5c4e1f0a37", "seg1:seg2"} {
		if !isValidSessionID(s) {
			t.Errorf("isValidSessionID(%q) = false, want true", s)
		}
	}
	for _, s := range []string{"", " ", "has space", "line\nbreak", "tab\there", "del\x7f"} {
		if isValidSessionID(s) {
			t.Errorf("isValidSessionID(%q) = true, want false", s)
		}
	}
}

func TestFormatAgentStateValue(t *testing.T) {
	// The cross-repo @rk_agent_state value contract, byte-for-byte
	// (docs/specs/agent-state.md § The Option): three segments with a pid, two
	// without (the legacy form readers fall back on). A non-positive pid means
	// "the walk could not validate an ancestor" and must OMIT the segment.
	cases := []struct {
		state string
		epoch int64
		pid   int
		want  string
	}{
		{agentStateWaiting, 1751790000, 48213, "waiting:1751790000:48213"},
		{agentStateActive, 1751790000, 1, "active:1751790000:1"},
		{agentStateIdle, 1751790000, 0, "idle:1751790000"},
		{agentStateActive, 1751790000, -7, "active:1751790000"},
	}
	for _, c := range cases {
		if got := formatAgentStateValue(c.state, c.epoch, c.pid); got != c.want {
			t.Errorf("formatAgentStateValue(%q, %d, %d) = %q, want %q", c.state, c.epoch, c.pid, got, c.want)
		}
	}
}

func TestParseProcStatusPPID(t *testing.T) {
	cases := []struct {
		name    string
		content string
		want    int
	}{
		{"typical status file", "Name:\tzsh\nUmask:\t0022\nState:\tS (sleeping)\nPid:\t3393476\nPPid:\t3393474\nTracerPid:\t0\n", 3393474},
		{"pid 1 / kernel thread", "Name:\tsystemd\nPPid:\t0\n", 0},
		{"missing PPid line", "Name:\tzsh\nPid:\t42\n", 0},
		{"malformed value", "PPid:\tnotanumber\n", 0},
		{"empty content", "", 0},
	}
	for _, c := range cases {
		if got := parseProcStatusPPID(c.content); got != c.want {
			t.Errorf("%s: parseProcStatusPPID = %d, want %d", c.name, got, c.want)
		}
	}
}

// agentHookForms enumerates the two registered invocation forms of the hook
// command — the `rk agent hook` family member and the PERMANENT hidden
// `rk agent-hook` root alias — with the command instance whose --agent flag
// binding each form drives. Alias parity (identical behavior on both forms) is
// the load-bearing guarantee for installed hook lines.
var agentHookForms = []struct {
	name   string
	prefix []string
	cmd    *cobra.Command
}{
	{"family member (agent hook)", []string{"agent", "hook"}, agentHookFamilyCmd},
	{"permanent root alias (agent-hook)", []string{"agent-hook"}, agentHookAliasCmd},
}

func TestAgentHookCmdNeverErrorsOnMalformedInvocation(t *testing.T) {
	// The never-fail contract: NO invocation of EITHER form may return a non-nil
	// error from cobra (which would exit non-zero — a warning/blocking signal to
	// the harness). Missing state, extra args, and unknown flags must all return
	// nil. $TMUX_PANE unset guarantees no real tmux write is attempted.
	t.Setenv("TMUX_PANE", "")
	tail := [][]string{
		{"--agent", "claude"},           // missing state arg
		{"--agent", "claude", "a", "b"}, // extra args
		{"--bogus", "x"},                // unknown flag
		{"--agent"},                     // KNOWN flag missing its value (pflag error before RunE — needs SetFlagErrorFunc)
		{"--agent", "claude", "active"}, // valid state (no pane → no-op)
		{"--agent", "claude", "stamp"},  // stamp-only token (no pane → no-op)
		{"--agent", "claude", "bogus"},  // unknown token (no-op)
	}
	for _, form := range agentHookForms {
		for _, args := range tail {
			full := append(append([]string{}, form.prefix...), args...)
			_ = form.cmd.Flags().Set("agent", "claude") // reset the per-instance flag binding between runs
			rootCmd.SetArgs(full)
			err := rootCmd.Execute()
			if err != nil {
				t.Errorf("rk %v returned error %v; must always be nil (never-fail contract)", full, err)
			}
			// Explicit exit-code assertion: after the root SetFlagErrorFunc tags flag
			// errors usage-class (2), each instance's OWN SetFlagErrorFunc(→ nil) must
			// keep shadowing it so `--agent` (missing value) and unknown flags still
			// exit 0. Claude Code treats a hook exit 2 as *blocking* — this must never
			// surface.
			if code := exitCode(err); code != 0 {
				t.Errorf("rk %v exitCode = %d; must be 0 (never-fail contract; 2 would block the harness)", full, code)
			}
		}
	}
}

// TestAgentHookCmdAliasParityOnWritePath proves the two invocation forms are
// byte-equivalent on a real write: both drive the same RunE core, so a valid
// fire through either form writes the same @rk_agent_state value for the pane.
func TestAgentHookCmdAliasParityOnWritePath(t *testing.T) {
	t.Setenv("TMUX_PANE", "%7")
	setHookStdin(t, "") // no session id → no agent-session stamp to compare
	// The walk seam resolves every ancestor to claude so the pid is deterministic.
	origComm := processCommFn
	processCommFn = func(_ context.Context, _ int) string { return "claude" }
	t.Cleanup(func() { processCommFn = origComm })

	for _, form := range agentHookForms {
		rec := captureWrite(t)
		_ = form.cmd.Flags().Set("agent", "claude")
		rootCmd.SetArgs(append(append([]string{}, form.prefix...), "--agent", "claude", "active"))
		if err := rootCmd.Execute(); err != nil {
			t.Fatalf("%s: Execute() = %v, want nil (never-fail)", form.name, err)
		}
		if !rec.called || rec.pane != "%7" || rec.state != agentStateActive {
			t.Errorf("%s: write = (called=%v pane=%q state=%q), want (true, %%7, active)", form.name, rec.called, rec.pane, rec.state)
		}
		if rec.pid <= 0 {
			t.Errorf("%s: pid = %d, want the resolved (>0) claude pid", form.name, rec.pid)
		}
	}
}

// The gig-installed line carries --hook-format; it must be a declared flag, or
// it would fall through as an argument and turn every fire into a no-op.
func TestAgentHookAcceptsTheHookFormatFlag(t *testing.T) {
	t.Setenv("TMUX_PANE", "%7")
	setHookStdin(t, "")
	origComm := processCommFn
	processCommFn = func(_ context.Context, _ int) string { return "claude" }
	t.Cleanup(func() { processCommFn = origComm })

	rec := captureWrite(t)
	rootCmd.SetArgs([]string{"agent", "hook", "--agent", "claude", "--chat-field=session_id",
		"--mid-turn-sources=compact", "--idle-field=", "--hook-format=" + gigfacts.HookFormat, "turn_start"})
	if err := rootCmd.Execute(); err != nil {
		t.Fatalf("Execute() = %v, want nil (never-fail)", err)
	}
	if !rec.called || rec.state != agentStateActive {
		t.Errorf("write = (called=%v state=%q), want an active write", rec.called, rec.state)
	}
}

func TestTmuxSocketArgs(t *testing.T) {
	cases := []struct {
		in   string
		want []string
	}{
		{"", nil},
		{",1,0", nil}, // empty socket field
		{"/tmp/tmux-1000/default,4242,0", []string{"-S", "/tmp/tmux-1000/default"}},
		{"/tmp/tmux-1000/rk-daemon,1,2", []string{"-S", "/tmp/tmux-1000/rk-daemon"}},
		{"/no/commas", []string{"-S", "/no/commas"}}, // tolerate a bare socket path
	}
	for _, c := range cases {
		got := tmuxSocketArgs(c.in)
		if len(got) != len(c.want) {
			t.Errorf("tmuxSocketArgs(%q) = %v, want %v", c.in, got, c.want)
			continue
		}
		for i := range got {
			if got[i] != c.want[i] {
				t.Errorf("tmuxSocketArgs(%q)[%d] = %q, want %q", c.in, i, got[i], c.want[i])
			}
		}
	}
}

func TestIsAgentStateValidator(t *testing.T) {
	for _, s := range []string{agentStateActive, agentStateWaiting, agentStateIdle} {
		if !isAgentState(s) {
			t.Errorf("isAgentState(%q) = false, want true", s)
		}
	}
	for _, s := range []string{"", "busy", "running", "Active"} {
		if isAgentState(s) {
			t.Errorf("isAgentState(%q) = true, want false", s)
		}
	}
}

// captureDualWriteArgv points the dual-write tmux seam at an argv recorder,
// returning the recorder for assertions.
func captureDualWriteArgv(t *testing.T) *[][]string {
	t.Helper()
	var captured [][]string
	orig := agentHookTmuxRun
	agentHookTmuxRun = func(_ context.Context, args []string) error {
		captured = append(captured, args)
		return nil
	}
	t.Cleanup(func() { agentHookTmuxRun = orig })
	return &captured
}

// assertDualWriteArgv pins the deprecation-window write contract: ONE tmux
// invocation whose argv sets the scope-named option AND the retired unscoped
// name to the identical value, chained by a discrete ";" argv element — tmux
// command chaining, no shell (the interpolation surface stays closed).
func assertDualWriteArgv(t *testing.T, args []string, pane, option, legacy, value string) {
	t.Helper()
	want := []string{"set-option", "-pt", pane, option, value, ";", "set-option", "-pt", pane, legacy, value}
	// A -S <socket> prefix may precede the chained commands; locate them.
	start := 0
	if len(args) >= 2 && args[0] == "-S" {
		start = 2
	}
	if len(args)-start != len(want) {
		t.Fatalf("argv = %v, want %v (one chained invocation, both names once each)", args, want)
	}
	for i, w := range want {
		if args[start+i] != w {
			t.Fatalf("argv[%d] = %q, want %q (full argv %v)", start+i, args[start+i], w, args)
		}
	}
}

func TestWriteAgentStateImplDualWritesBothNames(t *testing.T) {
	captured := captureDualWriteArgv(t)
	writeAgentStateImpl(context.Background(), "%3", agentStateActive, 4242)
	if len(*captured) != 1 {
		t.Fatalf("tmux invocations = %d, want 1 (chained dual-write)", len(*captured))
	}
	args := (*captured)[0]
	joined := strings.Join(args, " ")
	if strings.Count(joined, tmux.AgentStateOption) != 1 || strings.Count(joined, tmux.LegacyAgentStateOption) != 1 {
		t.Errorf("argv %v must carry %s and %s exactly once each", args, tmux.AgentStateOption, tmux.LegacyAgentStateOption)
	}
	// The value is epoch-stamped at write time; assert the shared value shape
	// (identical across both writes) rather than the exact epoch.
	var values []string
	for i, a := range args {
		if strings.HasPrefix(a, agentStateActive+":") {
			values = append(values, a)
			_ = i
		}
	}
	if len(values) != 2 || values[0] != values[1] {
		t.Errorf("dual-write values = %v, want two identical <state>:<epoch>:<pid> values", values)
	}
	if !strings.HasSuffix(values[0], ":4242") {
		t.Errorf("value %q missing the pid segment", values[0])
	}
	assertDualWriteArgv(t, args, "%3", tmux.AgentStateOption, tmux.LegacyAgentStateOption, values[0])
}

func TestWriteAgentSessionImplDualWritesBothNames(t *testing.T) {
	captured := captureDualWriteArgv(t)
	writeAgentSessionImpl(context.Background(), "%3", "claude", "6f0d9e2a-1c3b-4f7e-9a2d-8b5c4e1f0a37")
	if len(*captured) != 1 {
		t.Fatalf("tmux invocations = %d, want 1 (chained dual-write)", len(*captured))
	}
	args := (*captured)[0]
	assertDualWriteArgv(t, args, "%3", agentSessionOption, tmux.LegacyAgentSessionOption, "claude:6f0d9e2a-1c3b-4f7e-9a2d-8b5c4e1f0a37")
	// The retired two-generations-back name is never written.
	if slices.Contains(args, "@rk_chat") {
		t.Errorf("argv %v must never set @rk_chat", args)
	}
}

func TestDualWriteNeverFailsOnTmuxError(t *testing.T) {
	// The never-fail contract survives a failing chain (e.g. the second
	// set-option failing): the error is swallowed, not propagated.
	orig := agentHookTmuxRun
	agentHookTmuxRun = func(_ context.Context, _ []string) error { return fmt.Errorf("boom") }
	t.Cleanup(func() { agentHookTmuxRun = orig })
	writeAgentStateImpl(context.Background(), "%3", agentStateActive, 0)
	writeAgentSessionImpl(context.Background(), "%3", "claude", "abc123")
}

// --- multi-provider writer coverage (agent_registry.go descriptors) ----------

func TestRunAgentHookCodexStampCompactGate(t *testing.T) {
	t.Setenv("TMUX_PANE", "%9")
	// A codex SessionStart with source=compact fires mid-turn: the identity
	// re-stamps but NO idle write may clobber a live active state.
	setHookStdin(t, `{"session_id":"1a06319-6a63-7791-84df-86736cd58e2e","source":"compact","hook_event_name":"SessionStart"}`)
	stateRec := captureWrite(t)
	sessRec := captureAgentSession(t)
	runAgentHook(context.Background(), "codex", agentHookStampToken, hookFlagSet{})
	if stateRec.called {
		t.Error("source=compact must withhold the boot idle write")
	}
	if !sessRec.called || sessRec.provider != "codex" || sessRec.id != "1a06319-6a63-7791-84df-86736cd58e2e" {
		t.Errorf("stamp = %+v, want codex identity re-stamped", sessRec)
	}
}

func TestRunAgentHookCodexStampStartupWritesIdle(t *testing.T) {
	t.Setenv("TMUX_PANE", "%9")
	setHookStdin(t, `{"session_id":"1a06319-6a63-7791-84df-86736cd58e2e","source":"startup","hook_event_name":"SessionStart"}`)
	stateRec := captureWrite(t)
	sessRec := captureAgentSession(t)
	origComm := processCommFn
	processCommFn = func(_ context.Context, _ int) string { return "codex" }
	t.Cleanup(func() { processCommFn = origComm })

	runAgentHook(context.Background(), "codex", agentHookStampToken, hookFlagSet{})
	if !stateRec.called || stateRec.state != agentStateIdle {
		t.Errorf("startup stamp must write the boot idle state, got %+v", stateRec)
	}
	if stateRec.pid <= 0 {
		t.Errorf("pid = %d, want the resolved (>0) codex pid", stateRec.pid)
	}
	if !sessRec.called || sessRec.provider != "codex" {
		t.Errorf("stamp = %+v, want codex provider token", sessRec)
	}
}

func TestRunAgentHookCopilotCamelCasePayload(t *testing.T) {
	t.Setenv("TMUX_PANE", "%11")
	// Copilot's camelCase event format carries sessionId; the stamp must use
	// the canonical provider token.
	setHookStdin(t, `{"sessionId":"0dd0cf59-31dd-4565-9973-3b34f665b354","cwd":"/tmp","timestamp":1788900000000}`)
	stateRec := captureWrite(t)
	sessRec := captureAgentSession(t)
	runAgentHook(context.Background(), "copilot", "active", hookFlagSet{})
	if !stateRec.called || stateRec.state != agentStateActive {
		t.Errorf("state write = %+v, want active", stateRec)
	}
	if !sessRec.called || sessRec.provider != "copilot" || sessRec.id != "0dd0cf59-31dd-4565-9973-3b34f665b354" {
		t.Errorf("stamp = %+v, want copilot:<camelCase id>", sessRec)
	}
}

func TestRunAgentHookCopilotSnakePayloadNotStamped(t *testing.T) {
	t.Setenv("TMUX_PANE", "%11")
	// A snake_case payload under --agent copilot is the wrong casing contract —
	// no stamp (the state write still proceeds; never-fail, never-guess).
	setHookStdin(t, `{"session_id":"0dd0cf59-31dd-4565-9973-3b34f665b354"}`)
	captureWrite(t)
	sessRec := captureAgentSession(t)
	runAgentHook(context.Background(), "copilot", "active", hookFlagSet{})
	if sessRec.called {
		t.Errorf("snake_case payload must not stamp for copilot, got %+v", sessRec)
	}
}

func TestRunAgentHookKimiStampsProviderTokenNotComm(t *testing.T) {
	t.Setenv("TMUX_PANE", "%13")
	// kimi's comm is kimi-code but the identity prefix is the provider token —
	// the transcript registry keys on `kimi`.
	setHookStdin(t, `{"session_id":"session_1a06319-6a63-7791-84df-86736cd58e2e","hook_event_name":"SessionStart","source":"startup"}`)
	captureWrite(t)
	sessRec := captureAgentSession(t)
	origComm := processCommFn
	processCommFn = func(_ context.Context, _ int) string { return "kimi-code" }
	t.Cleanup(func() { processCommFn = origComm })

	runAgentHook(context.Background(), "kimi", agentHookStampToken, hookFlagSet{})
	if !sessRec.called || sessRec.provider != "kimi" {
		t.Errorf("stamp = %+v, want the kimi provider token (never kimi-code)", sessRec)
	}
}

func TestRunAgentHookGeminiWalksToNodeAncestor(t *testing.T) {
	t.Setenv("TMUX_PANE", "%15")
	// gemini is a bundled node script: gig's host rule matches the `node`
	// ancestor only when its first argument is the gemini binary.
	rec := captureWrite(t)
	origComm, origArgs := processCommFn, processArgsFn
	processCommFn = func(_ context.Context, _ int) string { return "node" }
	processArgsFn = func(_ context.Context, _ int) []string { return []string{"node", "/usr/local/bin/gemini"} }
	t.Cleanup(func() { processCommFn, processArgsFn = origComm, origArgs })

	runAgentHook(context.Background(), "gemini", "active", hookFlagSet{})
	if !rec.called || rec.pid <= 0 {
		t.Errorf("gemini fire = %+v, want active with the resolved node pid", rec)
	}
}

func TestRunAgentHookUncachedAgentWritesStateWithoutSession(t *testing.T) {
	t.Setenv("TMUX_PANE", "%17")
	stateRec := captureWrite(t)
	sessRec := captureAgentSession(t)
	setHookStdin(t, `{"session_id":"abc"}`)
	// A well-formed CLI name gig's cache does not know: the state write still
	// proceeds, but no chat field is known, so the session stamp is skipped and
	// the stamp token's boot idle write is withheld.
	runAgentHook(context.Background(), "future-cli", "active", hookFlagSet{})
	if !stateRec.called || stateRec.state != agentStateActive {
		t.Fatalf("state write = %+v, want active", stateRec)
	}
	stateRec.called = false
	runAgentHook(context.Background(), "future-cli", agentHookStampToken, hookFlagSet{})
	if stateRec.called || sessRec.called {
		t.Errorf("an uncached agent must stamp nothing, got state=%+v session=%+v", stateRec, sessRec)
	}
}

// TestRunAgentHookCommAliasWritesState: a hand-written hook line passing gig's
// comm alias (antigravity for agy) still resolves the provider from the seed
// cache.
func TestRunAgentHookCommAliasWritesState(t *testing.T) {
	t.Setenv("TMUX_PANE", "%18")
	rec := captureWrite(t)
	setHookStdin(t, "")
	runAgentHook(context.Background(), "antigravity", "active", hookFlagSet{})
	if !rec.called || rec.state != "active" {
		t.Errorf("antigravity fire = %+v, want an active state write", rec)
	}
}

// --- agy (Antigravity CLI) writer coverage ------------------------------------

func TestRunAgentHookAgyConversationIDStamp(t *testing.T) {
	t.Setenv("TMUX_PANE", "%21")
	// agy's protojson payload carries conversationId; PreInvocation maps to
	// active and stamps agy:<conversationId>.
	setHookStdin(t, `{"conversationId":"ec33ebf9-0cba-4100-8142-c61503f6c587","invocationNum":3,"modelName":"auto"}`)
	stateRec := captureWrite(t)
	sessRec := captureAgentSession(t)
	origComm := processCommFn
	processCommFn = func(_ context.Context, _ int) string { return "agy" }
	t.Cleanup(func() { processCommFn = origComm })

	runAgentHook(context.Background(), "agy", "active", hookFlagSet{})
	if !stateRec.called || stateRec.state != agentStateActive {
		t.Errorf("state write = %+v, want active", stateRec)
	}
	if stateRec.pid <= 0 {
		t.Errorf("pid = %d, want the resolved (>0) agy pid", stateRec.pid)
	}
	if !sessRec.called || sessRec.provider != "agy" || sessRec.id != "ec33ebf9-0cba-4100-8142-c61503f6c587" {
		t.Errorf("stamp = %+v, want agy:<conversationId>", sessRec)
	}
}

func TestRunAgentHookAgyStopFullyIdleGate(t *testing.T) {
	t.Setenv("TMUX_PANE", "%23")
	// Stop with fullyIdle absent/false must NOT write idle (background tasks
	// may still be running); fullyIdle=true writes idle. Identity stamps
	// either way.
	setHookStdin(t, `{"conversationId":"ec33ebf9-0cba-4100-8142-c61503f6c587","terminationReason":"model_stop"}`)
	stateRec := captureWrite(t)
	sessRec := captureAgentSession(t)
	runAgentHook(context.Background(), "agy", "idle", hookFlagSet{})
	if stateRec.called {
		t.Error("Stop without fullyIdle must not write idle")
	}
	if !sessRec.called {
		t.Error("identity must still stamp on a gated idle fire")
	}

	setHookStdin(t, `{"conversationId":"ec33ebf9-0cba-4100-8142-c61503f6c587","fullyIdle":false}`)
	stateRec2 := captureWrite(t)
	runAgentHook(context.Background(), "agy", "idle", hookFlagSet{})
	if stateRec2.called {
		t.Error("fullyIdle=false must not write idle")
	}

	setHookStdin(t, `{"conversationId":"ec33ebf9-0cba-4100-8142-c61503f6c587","fullyIdle":true}`)
	stateRec3 := captureWrite(t)
	runAgentHook(context.Background(), "agy", "idle", hookFlagSet{})
	if !stateRec3.called || stateRec3.state != agentStateIdle {
		t.Errorf("fullyIdle=true must write idle, got %+v", stateRec3)
	}
}

func TestRunAgentHookStepTPSAndContextUsageStamping(t *testing.T) {
	const uuid = "6f0d9e2a-1c3b-4f7e-9a2d-8b5c4e1f0a37"
	t.Setenv("TMUX_PANE", "%7")
	captureWrite(t)
	captureAgentSession(t)
	origComm := processCommFn
	processCommFn = func(_ context.Context, _ int) string { return "claude" }
	t.Cleanup(func() { processCommFn = origComm })

	options := map[string]string{}
	origGet, origSet, origUnset, origNow, origStats := hookPaneOptionGetFn, hookPaneOptionSetFn, hookPaneOptionUnsetFn, hookNowFn, hookChatStatsFn
	t.Cleanup(func() {
		hookPaneOptionGetFn, hookPaneOptionSetFn, hookPaneOptionUnsetFn, hookNowFn, hookChatStatsFn = origGet, origSet, origUnset, origNow, origStats
	})
	hookPaneOptionGetFn = func(_ context.Context, _, opt string) string { return options[opt] }
	hookPaneOptionSetFn = func(_ context.Context, _, opt, val string) { options[opt] = val }
	hookPaneOptionUnsetFn = func(_ context.Context, _, opt string) { delete(options, opt) }

	t0 := time.Date(2026, 12, 12, 5, 7, 40, 0, time.UTC)
	hookNowFn = func() time.Time { return t0 }

	// 1. turn_start stamps @rk_pane_step_start.
	setHookStdin(t, `{"session_id":"`+uuid+`"}`)
	runAgentHook(context.Background(), "claude", "turn_start", hookFlagSet{})
	if options[tmux.PaneStepStartOption] == "" {
		t.Fatalf("after turn_start: @rk_pane_step_start was not stamped")
	}

	// 2. idle 4 seconds later computes step TPS (400 tokens / 4.0s = 100.0 t/s),
	// stamps @rk_pane_context_usage, and clears @rk_pane_step_start.
	hookNowFn = func() time.Time { return t0.Add(4 * time.Second) }
	model := "claude-opus-4-6"
	effort := "high"
	capTokens := 200000
	outTokens := 400
	hookChatStatsFn = func(_ context.Context, ref string) (gigfacts.ChatStatsResult, error) {
		return gigfacts.ChatStatsResult{
			Chat:           ref,
			CLI:            "claude",
			ID:             uuid,
			Model:          &model,
			Effort:         &effort,
			UsedTokens:     86000,
			CapacityTokens: &capTokens,
			OutputTokens:   &outTokens,
			TPS:            nil,
			ObservedAt:     "2026-12-12T05:07:44Z",
		}, nil
	}
	setHookStdin(t, `{"session_id":"`+uuid+`"}`)
	runAgentHook(context.Background(), "claude", "idle", hookFlagSet{})
	if options[tmux.PaneStepStartOption] != "" {
		t.Errorf("after idle: @rk_pane_step_start = %q, want cleared", options[tmux.PaneStepStartOption])
	}
	gotUsage := options[tmux.PaneContextUsageOption]
	if !strings.HasPrefix(gotUsage, "86000|200000|100|") || !strings.HasSuffix(gotUsage, "|claude-opus-4-6|400|high") {
		t.Errorf("@rk_pane_context_usage = %q, want 86000|200000|100|...|claude-opus-4-6|400|high", gotUsage)
	}

	// 3. A second idle fire for the SAME observation (e.g. Notification(idle_prompt)
	// after Stop) preserves the computed 100 t/s even though @rk_pane_step_start is gone.
	setHookStdin(t, `{"session_id":"`+uuid+`"}`)
	runAgentHook(context.Background(), "claude", "idle", hookFlagSet{})
	if options[tmux.PaneContextUsageOption] != gotUsage {
		t.Errorf("second idle overwrote TPS: got %q, want %q", options[tmux.PaneContextUsageOption], gotUsage)
	}

	// 4. Mid-turn compaction clears @rk_pane_context_usage.
	setHookStdin(t, `{"session_id":"`+uuid+`","source":"compact"}`)
	runAgentHook(context.Background(), "claude", "session_start", hookFlagSet{})
	if options[tmux.PaneContextUsageOption] != "" {
		t.Errorf("after compact: @rk_pane_context_usage = %q, want cleared", options[tmux.PaneContextUsageOption])
	}
}

func TestRunAgentHookGracefullyIgnoresOlderGig(t *testing.T) {
	const uuid = "6f0d9e2a-1c3b-4f7e-9a2d-8b5c4e1f0a37"
	t.Setenv("TMUX_PANE", "%7")
	rec := captureWrite(t)
	sess := captureAgentSession(t)
	origComm := processCommFn
	processCommFn = func(_ context.Context, _ int) string { return "claude" }
	t.Cleanup(func() { processCommFn = origComm })

	options := map[string]string{
		tmux.PaneContextUsageOption: "existing-value",
	}
	origGet, origSet, origUnset, origStats := hookPaneOptionGetFn, hookPaneOptionSetFn, hookPaneOptionUnsetFn, hookChatStatsFn
	t.Cleanup(func() {
		hookPaneOptionGetFn, hookPaneOptionSetFn, hookPaneOptionUnsetFn, hookChatStatsFn = origGet, origSet, origUnset, origStats
	})
	hookPaneOptionGetFn = func(_ context.Context, _, opt string) string { return options[opt] }
	hookPaneOptionSetFn = func(_ context.Context, _, opt, val string) { options[opt] = val }
	hookPaneOptionUnsetFn = func(_ context.Context, _, opt string) { delete(options, opt) }
	// Simulate older gig returning exit 2 (ErrInvalidChat).
	hookChatStatsFn = func(_ context.Context, _ string) (gigfacts.ChatStatsResult, error) {
		return gigfacts.ChatStatsResult{}, gigfacts.ErrInvalidChat
	}

	setHookStdin(t, `{"session_id":"`+uuid+`"}`)
	runAgentHook(context.Background(), "claude", "idle", hookFlagSet{})
	if !rec.called || !sess.called {
		t.Errorf("state/session writes must still succeed when gig is older")
	}
	if options[tmux.PaneContextUsageOption] != "existing-value" {
		t.Errorf("older gig error must leave existing @rk_pane_context_usage untouched, got %q", options[tmux.PaneContextUsageOption])
	}
}

func TestRunAgentHookNativeTPSAndEdgeBounds(t *testing.T) {
	const uuid = "6f0d9e2a-1c3b-4f7e-9a2d-8b5c4e1f0a37"
	t.Setenv("TMUX_PANE", "%7")
	captureWrite(t)
	captureAgentSession(t)
	origComm := processCommFn
	processCommFn = func(_ context.Context, _ int) string { return "claude" }
	t.Cleanup(func() { processCommFn = origComm })

	options := map[string]string{}
	origGet, origSet, origUnset, origNow, origStats := hookPaneOptionGetFn, hookPaneOptionSetFn, hookPaneOptionUnsetFn, hookNowFn, hookChatStatsFn
	t.Cleanup(func() {
		hookPaneOptionGetFn, hookPaneOptionSetFn, hookPaneOptionUnsetFn, hookNowFn, hookChatStatsFn = origGet, origSet, origUnset, origNow, origStats
	})
	hookPaneOptionGetFn = func(_ context.Context, _, opt string) string { return options[opt] }
	hookPaneOptionSetFn = func(_ context.Context, _, opt, val string) { options[opt] = val }
	hookPaneOptionUnsetFn = func(_ context.Context, _, opt string) { delete(options, opt) }

	t0 := time.Date(2026, 12, 12, 5, 7, 40, 0, time.UTC)
	hookNowFn = func() time.Time { return t0 }

	// 1. Native TPS from gig chat stats wins over step duration.
	nativeTPS := 72.5
	outTokens := 500
	hookChatStatsFn = func(_ context.Context, ref string) (gigfacts.ChatStatsResult, error) {
		return gigfacts.ChatStatsResult{
			Chat:         ref,
			CLI:          "claude",
			ID:           uuid,
			UsedTokens:   50000,
			OutputTokens: &outTokens,
			TPS:          &nativeTPS,
			ObservedAt:   "2026-12-12T05:07:45Z",
		}, nil
	}
	setHookStdin(t, `{"session_id":"`+uuid+`"}`)
	runAgentHook(context.Background(), "claude", "idle", hookFlagSet{})
	if !strings.HasPrefix(options[tmux.PaneContextUsageOption], "50000|0|72.5|") {
		t.Errorf("native TPS = %q, want 50000|0|72.5|...", options[tmux.PaneContextUsageOption])
	}

	// 2. Step duration < 200ms (e.g. 50ms) or mismatched PID does not fabricate TPS.
	delete(options, tmux.PaneContextUsageOption)
	options[tmux.PaneStepStartOption] = fmt.Sprintf("%d:999999", t0.UnixMilli())
	hookNowFn = func() time.Time { return t0.Add(2 * time.Second) }
	hookChatStatsFn = func(_ context.Context, ref string) (gigfacts.ChatStatsResult, error) {
		return gigfacts.ChatStatsResult{
			Chat:         ref,
			CLI:          "claude",
			ID:           uuid,
			UsedTokens:   60000,
			OutputTokens: &outTokens,
			TPS:          nil,
			ObservedAt:   "2026-12-12T05:07:46Z",
		}, nil
	}
	setHookStdin(t, `{"session_id":"`+uuid+`"}`)
	runAgentHook(context.Background(), "claude", "idle", hookFlagSet{})
	if !strings.HasPrefix(options[tmux.PaneContextUsageOption], "60000|0|0|") {
		t.Errorf("mismatched step PID fabricated TPS: %q", options[tmux.PaneContextUsageOption])
	}

	// 3. ErrChatStatsUnavailable clears @rk_pane_context_usage.
	hookChatStatsFn = func(_ context.Context, _ string) (gigfacts.ChatStatsResult, error) {
		return gigfacts.ChatStatsResult{}, gigfacts.ErrChatStatsUnavailable
	}
	setHookStdin(t, `{"session_id":"`+uuid+`"}`)
	runAgentHook(context.Background(), "claude", "idle", hookFlagSet{})
	if options[tmux.PaneContextUsageOption] != "" {
		t.Errorf("ErrChatStatsUnavailable must clear @rk_pane_context_usage, got %q", options[tmux.PaneContextUsageOption])
	}
}

// TestAgentHookTmuxRunDefaultPanicsInUnitTests verifies that TestMain isolates
// unit tests from live tmux panes: ambient tmux.OriginalTMUX is cleared and an
// unmocked agent-hook tmux write panics instead of mutating a real server.
func TestAgentHookTmuxRunDefaultPanicsInUnitTests(t *testing.T) {
	if tmux.OriginalTMUX != "" {
		t.Fatalf("tmux.OriginalTMUX = %q, want empty in unit tests", tmux.OriginalTMUX)
	}
	defer func() {
		r := recover()
		if r == nil {
			t.Fatal("expected unmocked agentHookTmuxRun to panic in unit tests")
		}
		if msg := fmt.Sprint(r); !strings.Contains(msg, "unmocked agentHookTmuxRun") {
			t.Fatalf("unexpected panic: %v", r)
		}
	}()
	writeAgentSessionImpl(context.Background(), "%9", "claude", "abc")
}

