package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"hexokit/internal/gigfacts"
	"hexokit/internal/shellq"
	"hexokit/internal/testutil"
	"hexokit/internal/tmux"
)

// agent_codex_e2e_test.go — the Codex end-to-end proof, fully isolated: an
// isolated tmux server (rk-test-codex-<pid>-<ns>) and an isolated $CODEX_HOME,
// never touching a live user agent or the user's real codex config. The test
// fires the hook argv gig installs — gigfacts.HookArgv with gig's placeholders
// substituted per CLI and moment — through a shim that re-execs the test
// binary, so the production runAgentHook runs unmodified through the real
// cobra dispatch (the RK_RIFF_SUBPROC precedent in root_test.go), with
// TMUX/TMUX_PANE pointed at the isolated pane — proving the chain: installed
// line → hook fire → @rk_pane_agent_session/@rk_pane_agent_state on the pane →
// transcript resolution of the session's rollout file. Which native event each
// moment lands on, and the wrapper gig builds around the argv, are gig's
// contract and tested there.

// hookArgvFor builds one CLI's installed hook argv: gig's HookArgv with the
// placeholders substituted the way gig substitutes them at install time.
func hookArgvFor(rk, cli, chatField, midTurnSources, idleField, moment string) []string {
	argv := gigfacts.HookArgv(rk)
	for i, a := range argv {
		switch a {
		case "{cli}":
			argv[i] = cli
		case "--chat-field={chat_field}":
			argv[i] = "--chat-field=" + chatField
		case "--mid-turn-sources={mid_turn_sources}":
			argv[i] = "--mid-turn-sources=" + midTurnSources
		case "--idle-field={idle_field}":
			argv[i] = "--idle-field=" + idleField
		case "{moment}":
			argv[i] = moment
		}
	}
	return argv
}

// codexHookArgv is the line gig installs for Codex at one moment.
func codexHookArgv(rk, moment string) []string {
	return hookArgvFor(rk, "codex", "session_id", "compact", "", moment)
}

// agyHookArgv is the line gig installs for agy at one moment.
func agyHookArgv(rk, moment string) []string {
	return hookArgvFor(rk, "agy", "conversationId", "", "fullyIdle", moment)
}

// writeCodexHooks writes a Codex hooks.json carrying the moments gig installs,
// with the shim as the binary — the fixture the runtime test's real Codex
// session fires.
func writeCodexHooks(t *testing.T, codexHome, shim string) {
	t.Helper()
	moments := map[string]string{
		"SessionStart":      "session_start",
		"UserPromptSubmit":  "turn_start",
		"PreToolUse":        "tool_start",
		"PostToolUse":       "tool_end",
		"PermissionRequest": "waiting",
		"Interrupt":         "idle",
		"Stop":              "idle",
		"SessionEnd":        "session_end",
	}
	hooks := map[string]any{}
	for event, moment := range moments {
		hooks[event] = []any{map[string]any{"hooks": []any{map[string]any{
			"type":    "command",
			"command": shellq.QuoteArgv(codexHookArgv(shim, moment)),
		}}}}
	}
	if err := writeSettings(filepath.Join(codexHome, "hooks.json"), map[string]any{"hooks": hooks}); err != nil {
		t.Fatal(err)
	}
}

// TestCodexHookEndToEnd runs the isolated fire→resolve chain.
func TestCodexHookEndToEnd(t *testing.T) {
	if os.Getenv("RK_HOOK_SUBPROC") == "1" {
		installFakeProcTree(t, nil) // This fixture simulates a direct CLI hook, regardless of the test runner.
		// Child: run the installed argv through the real CLI dispatch. The shim
		// appends the hook argv after `--`, so flag.Args() carries it.
		rootCmd.SetArgs(flag.Args())
		execute()
		os.Exit(0) // unreachable when execute() errored — it os.Exits itself
	}

	if _, err := exec.LookPath("tmux"); err != nil {
		t.Skip("tmux not available — skipping integration test")
	}
	server := fmt.Sprintf("rk-test-codex-%d-%d", os.Getpid(), time.Now().UnixNano())
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if out, err := exec.CommandContext(ctx, "tmux", "-L", server, "new-session", "-d", "-s", "boot").CombinedOutput(); err != nil {
		t.Skipf("could not start isolated tmux server %q: %v\n%s", server, err, string(out))
	}
	t.Cleanup(func() {
		killCtx, cancelKill := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancelKill()
		_ = exec.CommandContext(killCtx, "tmux", "-L", server, "kill-server").Run()
	})
	tmuxOut := func(args ...string) string {
		t.Helper()
		c, cxl := context.WithTimeout(context.Background(), 5*time.Second)
		defer cxl()
		out, err := exec.CommandContext(c, "tmux", append([]string{"-L", server}, args...)...).CombinedOutput()
		if err != nil {
			t.Fatalf("tmux %v: %v\n%s", args, err, string(out))
		}
		return strings.TrimSpace(string(out))
	}
	socket := tmuxOut("display-message", "-p", "#{socket_path}")
	pane := tmuxOut("display-message", "-p", "#{pane_id}")

	// Isolated codex home carrying the moments gig installs.
	codexHome := t.TempDir()
	t.Setenv("CODEX_HOME", codexHome)
	t.Setenv("COPILOT_HOME", "")
	t.Setenv("KIMI_CODE_HOME", "")

	// The shim stands in for the rk binary: it re-execs the test binary into
	// the child branch above with the hook argv carried after `--`.
	shim := filepath.Join(t.TempDir(), "rk-shim")
	shimBody := "#!/bin/sh\nexec " + os.Args[0] + " -test.run '^TestCodexHookEndToEnd$' -- \"$@\"\n"
	if err := os.WriteFile(shim, []byte(shimBody), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := validateHookPath(shim); err != nil {
		t.Fatalf("shim path must pass validateHookPath: %v", err)
	}
	writeCodexHooks(t, codexHome, shim)

	sessionID := "01a06319-6a63-7791-84df-86736cd58e2e"
	fire := func(moment, payload string) {
		t.Helper()
		c, cxl := context.WithTimeout(context.Background(), 10*time.Second)
		defer cxl()
		// Fire the installed argv exactly as gig's wrapper does: exec argv[0]
		// with argv[1:], payload on stdin.
		argv := codexHookArgv(shim, moment)
		cmd := exec.CommandContext(c, argv[0], argv[1:]...)
		cmd.Env = []string{
			"PATH=" + os.Getenv("PATH"),
			"TMUX=" + socket + ",1,0",
			"TMUX_PANE=" + pane,
			"RK_HOOK_SUBPROC=1",
		}
		cmd.Stdin = strings.NewReader(payload)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("installed hook argv failed: %v\n%s", err, string(out))
		}
	}
	paneOption := func(name string) string {
		return tmuxOut("show-options", "-pqv", "-t", pane, name)
	}

	// 1. session_start (startup): stamps identity AND the boot idle state.
	fire("session_start",
		`{"session_id":"`+sessionID+`","transcript_path":null,"cwd":"/tmp","hook_event_name":"SessionStart","source":"startup"}`)
	if got := paneOption(tmux.AgentSessionOption); got != "codex:"+sessionID {
		t.Errorf("@rk_pane_agent_session = %q, want codex:%s", got, sessionID)
	}
	// The legacy dual-write lands too (deprecation window).
	if got := paneOption(tmux.LegacyAgentSessionOption); got != "codex:"+sessionID {
		t.Errorf("@rk_pane_chat = %q, want the dual-written identity", got)
	}
	state := paneOption(tmux.AgentStateOption)
	if !strings.HasPrefix(state, "idle:") {
		t.Errorf("@rk_pane_agent_state = %q, want the boot idle write", state)
	}

	// 2. A tool_start fire moves the pane to active.
	fire("tool_start",
		`{"session_id":"`+sessionID+`","hook_event_name":"PreToolUse","tool_name":"Bash","turn_id":"t1"}`)
	if got := paneOption(tmux.AgentStateOption); !strings.HasPrefix(got, "active:") {
		t.Errorf("after tool_start @rk_pane_agent_state = %q, want active:*", got)
	}

	// 3. A mid-turn compaction re-stamps identity but must NOT clobber active.
	fire("session_start",
		`{"session_id":"`+sessionID+`","hook_event_name":"SessionStart","source":"compact"}`)
	if got := paneOption(tmux.AgentStateOption); !strings.HasPrefix(got, "active:") {
		t.Errorf("source=compact clobbered the live state: %q, want active:* preserved", got)
	}
	if got := paneOption(tmux.AgentSessionOption); got != "codex:"+sessionID {
		t.Errorf("identity after compact = %q, want re-stamped codex identity", got)
	}

	// 4. An idle fire lands idle (turn end).
	fire("idle",
		`{"session_id":"`+sessionID+`","hook_event_name":"Stop","stop_hook_active":false}`)
	if got := paneOption(tmux.AgentStateOption); !strings.HasPrefix(got, "idle:") {
		t.Errorf("after Stop @rk_pane_agent_state = %q, want idle:*", got)
	}

	// 5. The stamped identity is a well-formed chat reference for gig's chat
	// seam — the provider-agnostic floor admits it and gig chat path resolves
	// it (the fake gig stands in: the per-CLI rollout layout is gig's
	// knowledge now, proven by gig's own tests).
	rollout := filepath.Join(codexHome, "sessions", "rollout-"+sessionID+".jsonl")
	testutil.PrependGigOnPath(t, testutil.GigStub{
		ChatPaths: map[string]testutil.GigChatPath{
			"codex:" + sessionID: {Path: rollout},
		},
	})
	stamped := paneOption(tmux.AgentSessionOption)
	if !gigfacts.ValidChatRef(stamped) {
		t.Fatalf("stamped identity %q is not a valid chat reference", stamped)
	}
	loc, err := gigfacts.ChatPath(context.Background(), stamped)
	if err != nil {
		t.Fatalf("ChatPath(%q) = %v", stamped, err)
	}
	if loc.Path != rollout || loc.Kind != gigfacts.ChatKindFile {
		t.Errorf("ChatPath = %+v, want the rollout at %q as a file", loc, rollout)
	}
}

// TestAgyHookEndToEnd is the Antigravity arm of the isolated end-to-end proof:
// isolated tmux server + isolated HOME; the hook argv gig installs for agy
// fired through the shim with protojson payloads on stdin. Asserts identity +
// active (PreInvocation, moment turn_start), the fullyIdle gate on Stop
// (moment idle), and the stamped identity composing a chat reference gig's
// chat seam accepts. No live agent touched. The {} no-decision stdout
// contract belongs to gig's wrapper and is tested there.
func TestAgyHookEndToEnd(t *testing.T) {
	if os.Getenv("RK_HOOK_SUBPROC") == "agy" {
		rootCmd.SetArgs(flag.Args())
		execute()
		os.Exit(0)
	}

	if _, err := exec.LookPath("tmux"); err != nil {
		t.Skip("tmux not available — skipping integration test")
	}
	server := fmt.Sprintf("rk-test-agy-%d-%d", os.Getpid(), time.Now().UnixNano())
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if out, err := exec.CommandContext(ctx, "tmux", "-L", server, "new-session", "-d", "-s", "boot").CombinedOutput(); err != nil {
		t.Skipf("could not start isolated tmux server %q: %v\n%s", server, err, string(out))
	}
	t.Cleanup(func() {
		killCtx, cancelKill := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancelKill()
		_ = exec.CommandContext(killCtx, "tmux", "-L", server, "kill-server").Run()
	})
	tmuxOut := func(args ...string) string {
		t.Helper()
		c, cxl := context.WithTimeout(context.Background(), 5*time.Second)
		defer cxl()
		out, err := exec.CommandContext(c, "tmux", append([]string{"-L", server}, args...)...).CombinedOutput()
		if err != nil {
			t.Fatalf("tmux %v: %v\n%s", args, err, string(out))
		}
		return strings.TrimSpace(string(out))
	}
	socket := tmuxOut("display-message", "-p", "#{socket_path}")
	pane := tmuxOut("display-message", "-p", "#{pane_id}")

	home := t.TempDir()
	t.Setenv("CODEX_HOME", "")
	t.Setenv("COPILOT_HOME", "")
	t.Setenv("KIMI_CODE_HOME", "")

	shim := filepath.Join(t.TempDir(), "rk-shim")
	shimBody := "#!/bin/sh\nexec " + os.Args[0] + " -test.run '^TestAgyHookEndToEnd$' -- \"$@\"\n"
	if err := os.WriteFile(shim, []byte(shimBody), 0o755); err != nil {
		t.Fatal(err)
	}

	conversationID := "ec33ebf9-0cba-4100-8142-c61503f6c587"
	fire := func(moment, payload string) {
		t.Helper()
		c, cxl := context.WithTimeout(context.Background(), 10*time.Second)
		defer cxl()
		argv := agyHookArgv(shim, moment)
		cmd := exec.CommandContext(c, argv[0], argv[1:]...)
		cmd.Env = []string{
			"PATH=" + os.Getenv("PATH"),
			"HOME=" + home,
			"TMUX=" + socket + ",1,0",
			"TMUX_PANE=" + pane,
			"RK_HOOK_SUBPROC=agy",
		}
		cmd.Stdin = strings.NewReader(payload)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("installed hook argv failed: %v\n%s", err, string(out))
		}
	}
	paneOption := func(name string) string {
		return tmuxOut("show-options", "-pqv", "-t", pane, name)
	}

	// PreInvocation (moment turn_start): active + identity.
	fire("turn_start",
		`{"conversationId":"`+conversationID+`","invocationNum":1,"modelName":"auto","workspacePaths":["/tmp"]}`)
	if got := paneOption(tmux.AgentSessionOption); got != "agy:"+conversationID {
		t.Errorf("@rk_pane_agent_session = %q, want agy:%s", got, conversationID)
	}
	if got := paneOption(tmux.AgentStateOption); !strings.HasPrefix(got, "active:") {
		t.Errorf("after PreInvocation @rk_pane_agent_state = %q, want active:*", got)
	}

	// Stop with fullyIdle=false must NOT idle (background tasks may run).
	fire("idle",
		`{"conversationId":"`+conversationID+`","terminationReason":"model_stop","fullyIdle":false}`)
	if got := paneOption(tmux.AgentStateOption); !strings.HasPrefix(got, "active:") {
		t.Errorf("Stop(fullyIdle=false) clobbered state: %q, want active:* preserved", got)
	}

	// Stop with fullyIdle=true lands idle.
	fire("idle",
		`{"conversationId":"`+conversationID+`","terminationReason":"model_stop","fullyIdle":true}`)
	if got := paneOption(tmux.AgentStateOption); !strings.HasPrefix(got, "idle:") {
		t.Errorf("after Stop(fullyIdle) @rk_pane_agent_state = %q, want idle:*", got)
	}

	// The conversation identity is a well-formed chat reference for gig's
	// chat seam (the brain layout it points at is gig's knowledge now).
	t.Setenv("HOME", home)
	brainPath := filepath.Join(home, ".gemini", "antigravity-cli", "brain", conversationID, "transcript.jsonl")
	testutil.PrependGigOnPath(t, testutil.GigStub{
		ChatPaths: map[string]testutil.GigChatPath{
			"agy:" + conversationID: {Path: brainPath},
		},
	})
	stamped := paneOption(tmux.AgentSessionOption)
	if !gigfacts.ValidChatRef(stamped) {
		t.Fatalf("stamped identity %q is not a valid chat reference", stamped)
	}
	loc, err := gigfacts.ChatPath(context.Background(), stamped)
	if err != nil {
		t.Fatalf("ChatPath(%q) = %v", stamped, err)
	}
	if loc.Path != brainPath || loc.Kind != gigfacts.ChatKindFile {
		t.Errorf("ChatPath = %+v, want the brain transcript at %q as a file", loc, brainPath)
	}
}
