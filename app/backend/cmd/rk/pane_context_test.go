package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/spf13/cobra"
	"rk/internal/tmux"
)

const contextTestRef = "00000000-0000-4000-8000-000000000001"

func contextArtifact(t *testing.T, path string, lines ...string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
}

func TestContextUsageJSONCommands(t *testing.T) {
	root := t.TempDir()
	t.Setenv("CODEX_HOME", root)
	const at = "2026-01-02T03:04:05Z"
	when, _ := time.Parse(time.RFC3339, at)
	path := filepath.Join(root, "sessions", "2026", "01", "02", "rollout-test-"+contextTestRef+".jsonl")
	contextArtifact(t, path,
		fmt.Sprintf(`{"type":"session_meta","payload":{"id":%q,"source":"cli"}}`, contextTestRef),
		`{"type":"turn_context","payload":{"turn_id":"turn","model":"model-a"}}`,
		fmt.Sprintf(`{"timestamp":%q,"type":"event_msg","payload":{"type":"token_count","info":{"total_token_usage":{"total_tokens":80000},"last_token_usage":{"total_tokens":200},"model_context_window":400}}}`, at))
	p := tmux.PaneInfo{PaneID: "%1", Command: "codex", AgentPID: 123, AgentProvider: "codex", AgentSessionRef: contextTestRef}
	f := &muxFake{paneWindows: map[string][]tmux.WindowInfo{"work": {{WindowID: "@0", Panes: []tmux.PaneInfo{p, {PaneID: "%2", Command: "sh"}}}}}, nowUnix: when.Unix() + 2}
	installMuxFakes(t, f)
	orig := paneAgentStart
	t.Cleanup(func() { paneAgentStart = orig })
	start := when.Add(-time.Hour)
	paneAgentStart = func(_ context.Context, pid int, provider string) time.Time {
		if pid != 123 || provider != "codex" {
			t.Fatal("unexpected process lookup")
		}
		return start
	}
	stdout, stderr, err := runMuxCmd(t, "panes", "--json")
	if err != nil || stderr != "" {
		t.Fatalf("mux panes failed %v", err)
	}
	var mux struct {
		OK     bool
		Result []muxPanesRow
	}
	if err = json.Unmarshal([]byte(stdout), &mux); err != nil {
		t.Fatal(err)
	}
	want := &paneContextUsage{Used: 200, Capacity: 400, Basis: "codex_last_request", Observed: when, Session: "codex:" + contextTestRef}
	if !mux.OK || len(mux.Result) != 2 || !reflect.DeepEqual(mux.Result[0].ContextUsage, want) || mux.Result[1].ContextUsage != nil {
		t.Fatalf("unexpected mux projection %+v", mux.Result)
	}
	cmd := &cobra.Command{}
	var buf bytes.Buffer
	cmd.SetOut(&buf)
	if err = writeSessionStatusJSON(t.Context(), cmd, "test", f.paneSessions); err != nil {
		t.Fatal(err)
	}
	var status struct {
		OK     bool
		Result []statusSession
	}
	if err = json.Unmarshal(buf.Bytes(), &status); err != nil {
		t.Fatal(err)
	}
	if !status.OK || len(status.Result) != 1 || status.Result[0].Windows != 1 || !reflect.DeepEqual(status.Result[0].ContextUsage, map[string]*paneContextUsage{"%1": want}) {
		t.Fatalf("unexpected status projection %+v", status.Result)
	}
	for _, elapsed := range []time.Duration{-time.Second, contextMaxAge + time.Nanosecond} {
		if currentPaneContext(t.Context(), p, when.Add(elapsed)) != nil {
			t.Fatalf("invalid age %v", elapsed)
		}
	}
	start = when
	if currentPaneContext(t.Context(), p, when) != nil {
		t.Fatal("sample predating current process second")
	}
	p.AgentPID = 0
	if currentPaneContext(t.Context(), p, when) != nil {
		t.Fatal("missing PID")
	}
}

func TestContextUsageClaudeHookToPane(t *testing.T) {
	root := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", root)
	t.Setenv("TMUX_PANE", "%1")
	origTMUX, origComm, origStart := tmux.OriginalTMUX, processCommFn, paneAgentStart
	t.Cleanup(func() { tmux.OriginalTMUX, processCommFn, paneAgentStart = origTMUX, origComm, origStart })
	tmux.OriginalTMUX = "/tmp/test-socket,123,0"
	processCommFn = func(context.Context, int) string { return "claude" }
	paneAgentStart = func(context.Context, int, string) time.Time { return time.Now().Add(-time.Hour) }
	at := time.Now().UTC().Add(-time.Minute)
	const usage = `{"input_tokens":10,"cache_creation_input_tokens":2,"cache_read_input_tokens":3,"output_tokens":8}`
	contextArtifact(t, filepath.Join(root, "projects", "test", contextTestRef+".jsonl"), fmt.Sprintf(`{"type":"assistant","sessionId":%q,"timestamp":%q,"message":{"model":"model-a","usage":%s}}`, contextTestRef, at.Format(time.RFC3339Nano), usage))
	payload := fmt.Sprintf(`{"session_id":%q,"model":{"id":"model-a"},"context_window":{"context_window_size":100,"current_usage":%s},"ignored":"other data"}`, contextTestRef, usage)
	setHookStdin(t, payload)
	writes := captureDualWriteArgv(t)
	runAgentHook(t.Context(), "claude", "context")
	if len(*writes) != 1 {
		t.Fatal("expected only one status-line write")
	}
	args := (*writes)[0]
	if !reflect.DeepEqual(args[:len(args)-1], []string{"-S", "/tmp/test-socket", "set-option", "-pt", "%1", tmux.ContextWindowOption}) {
		t.Fatalf("wrong option write %v", args[:len(args)-1])
	}
	hint := args[len(args)-1]
	if strings.Contains(hint, "other data") || strings.Contains(hint, "input_tokens") {
		t.Fatal("callback copied extraneous data")
	}
	p := tmux.PaneInfo{AgentProvider: "claude", AgentPID: os.Getppid(), AgentSessionRef: contextTestRef, ContextWindowHint: hint}
	now := time.Now().UTC()
	sample := currentPaneContext(t.Context(), p, now)
	if sample == nil || sample.Used != 15 || sample.Capacity != 100 || !sample.Observed.Equal(at) || sample.Basis != "claude_current_input" {
		t.Fatalf("unexpected Claude observation: %+v", sample)
	}
	p.AgentPID++
	if currentPaneContext(t.Context(), p, now) != nil {
		t.Fatal("accepted foreign PID")
	}
	p.AgentPID--
	p.ContextWindowHint = strings.Replace(hint, "model-a", "model-b", 1)
	if currentPaneContext(t.Context(), p, now) != nil {
		t.Fatal("accepted foreign model")
	}
	p.ContextWindowHint = hint
	if currentPaneContext(t.Context(), p, now.Add(contextMaxAge)) != nil {
		t.Fatal("stale status line")
	}
	p.AgentSessionRef = "other"
	if currentPaneContext(t.Context(), p, now) != nil {
		t.Fatal("accepted foreign session")
	}
	setHookStdin(t, strings.Replace(payload, usage, "null", 1))
	runAgentHook(t.Context(), "claude", "context")
	if len(*writes) != 2 || (*writes)[1][len((*writes)[1])-1] != "" {
		t.Fatal("compact reset retained a hint")
	}
	runAgentHook(t.Context(), "codex", "context")
	if len(*writes) != 2 {
		t.Fatal("non-Claude hook modified the hint")
	}
}

func TestContextUsageProcessStart(t *testing.T) {
	pid := os.Getpid()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	start := agentStartTime(t.Context(), pid, filepath.Base(exe))
	if start.IsZero() || start.After(time.Now()) {
		t.Fatalf("invalid process start %v", start)
	}
	if !agentStartTime(t.Context(), pid, "unrelated-process").IsZero() {
		t.Fatal("accepted a different executable")
	}
}
