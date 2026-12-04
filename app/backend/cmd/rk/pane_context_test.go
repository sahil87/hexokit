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
	p := tmux.PaneInfo{PaneID: "%1", Command: "zsh", PanePID: 42, AgentPID: 123, AgentProvider: "codex", AgentSessionRef: contextTestRef}
	f := &muxFake{discoverTree: []processNode{{PID: 42, Children: []processNode{{PID: 123}}}}, paneWindows: map[string][]tmux.WindowInfo{"work": {{WindowID: "@0", Panes: []tmux.PaneInfo{p, {PaneID: "%2", Command: "sh"}}}}}, nowUnix: when.Add(24 * time.Hour).Unix()}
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
	for _, tc := range []struct {
		name     string
		children []processNode
		err      error
	}{
		{"no live agent", nil, nil},
		{"different live agent", []processNode{{PID: 321, Classification: "agent"}}, nil},
		{"unreadable process tree", nil, fmt.Errorf("unreadable tree")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f.discoverTree = []processNode{{PID: 42, Children: tc.children}}
			f.discoverErr = tc.err
			stdout, _, err := runMuxCmd(t, "panes", "--json")
			if err != nil || strings.Contains(stdout, `"context_usage"`) {
				t.Fatalf("mux included unverified usage or failed: %v", err)
			}
			buf.Reset()
			if err := writeSessionStatusJSON(t.Context(), cmd, "test", f.paneSessions); err != nil || strings.Contains(buf.String(), `"context_usage"`) {
				t.Fatalf("status included unverified usage or failed: %v", err)
			}
		})
	}
	if readPaneContext(t.Context(), p, when.Add(-time.Second)) != nil {
		t.Fatal("accepted a future request")
	}
	start = when
	if readPaneContext(t.Context(), p, when) != nil {
		t.Fatal("sample predating current process second")
	}
	p.AgentPID = 0
	if readPaneContext(t.Context(), p, when) != nil {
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
	sample := readPaneContext(t.Context(), p, now)
	if sample == nil || sample.Used != 15 || sample.Capacity != 100 || !sample.Observed.Equal(at) || sample.Basis != "claude_current_input" {
		t.Fatalf("unexpected Claude observation: %+v", sample)
	}
	setHookStdin(t, strings.Replace(payload, `"input_tokens":10`, `"input_tokens":80`, 1))
	runAgentHook(t.Context(), "claude", "context")
	if len(*writes) != 2 {
		t.Fatal("missing new callback")
	}
	latest := (*writes)[1]
	p.ContextWindowHint = latest[len(latest)-1]
	if readPaneContext(t.Context(), p, time.Now().UTC()) != nil {
		t.Fatal("callback reporting 85 input tokens published a transcript reading of 15")
	}
	p.ContextWindowHint = hint
	p.AgentPID++
	if readPaneContext(t.Context(), p, now) != nil {
		t.Fatal("accepted foreign PID")
	}
	p.AgentPID--
	p.ContextWindowHint = strings.Replace(hint, "model-a", "model-b", 1)
	if readPaneContext(t.Context(), p, now) != nil {
		t.Fatal("accepted foreign model")
	}
	p.ContextWindowHint = hint
	if idle := readPaneContext(t.Context(), p, now.Add(24*time.Hour)); !reflect.DeepEqual(idle, sample) {
		t.Fatal("idle session lost or re-dated its last verified reading")
	}
	if readPaneContext(t.Context(), p, at.Add(-time.Second)) != nil {
		t.Fatal("accepted a future callback")
	}
	p.AgentSessionRef = "other"
	if readPaneContext(t.Context(), p, now) != nil {
		t.Fatal("accepted foreign session")
	}
	setHookStdin(t, strings.Replace(payload, usage, "null", 1))
	runAgentHook(t.Context(), "claude", "context")
	if len(*writes) != 3 || (*writes)[2][len((*writes)[2])-1] != "" {
		t.Fatal("compact reset retained a hint")
	}
	runAgentHook(t.Context(), "codex", "context")
	if len(*writes) != 3 {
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

func TestContextUsageDiscoveryDeadline(t *testing.T) {
	p := tmux.PaneInfo{PaneID: "%1", Command: "zsh", PanePID: 42, AgentPID: 123, AgentProvider: "codex", AgentSessionRef: contextTestRef}
	f := &muxFake{paneWindows: map[string][]tmux.WindowInfo{"work": {{Panes: []tmux.PaneInfo{p}}}}}
	installMuxFakes(t, f)
	t.Setenv("CODEX_HOME", t.TempDir())
	muxPanesJSONFlag = true
	for _, tc := range []struct {
		name            string
		status, shorter bool
	}{
		{"status default budget", true, false},
		{"status short budget", true, true},
		{"mux default budget", false, false},
		{"mux short budget", false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			var limit time.Time
			if tc.shorter {
				var cancel context.CancelFunc
				ctx, cancel = context.WithTimeout(ctx, 100*time.Millisecond)
				defer cancel()
				limit, _ = ctx.Deadline()
			}
			calls := 0
			muxProcessDiscoverFn = func(walk context.Context, _ int) ([]processNode, error) {
				calls++
				deadline, ok := walk.Deadline()
				if !ok || time.Until(deadline) > muxCmdTimeout {
					t.Fatal("unbounded process discovery")
				}
				if tc.shorter {
					if !deadline.Equal(limit) {
						t.Fatal("short caller deadline changed")
					}
					<-walk.Done()
				}
				// A walk that finishes at its deadline must yield unknown.
				return []processNode{{PID: 42, Children: []processNode{{PID: 123}}}}, nil
			}
			var out bytes.Buffer
			cmd := &cobra.Command{}
			cmd.SetOut(&out)
			cmd.SetContext(ctx)
			if tc.status {
				if err := writeSessionStatusJSON(ctx, cmd, "test", f.paneSessions); err != nil {
					t.Fatal(err)
				}
			} else if err := runMuxPanes(cmd); err != nil {
				t.Fatal(err)
			}
			if calls != 1 || !strings.Contains(out.String(), `"ok": true`) || strings.Contains(out.String(), `"context_usage"`) {
				t.Fatalf("unexpected observation: calls=%d result=%s", calls, out.String())
			}
			if tc.status && !strings.Contains(out.String(), `"windows": 1`) {
				t.Fatal("lost window count")
			}
			if !tc.status && tc.shorter && !strings.Contains(out.String(), `"has_agent": null`) {
				t.Fatal("trusted expired process discovery")
			}
		})
	}
}
