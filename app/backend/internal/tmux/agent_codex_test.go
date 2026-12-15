package tmux

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"hexokit/internal/codexstatus"
)

const codexStatusSession = "11111111-2222-4333-8444-555555555555"

func codexStatusTranscript(t *testing.T, records ...string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "rollout.jsonl")
	head := `{"type":"session_meta","payload":{"id":"` + codexStatusSession + `","source":"cli"}}` + "\n"
	if err := os.WriteFile(path, []byte(head+strings.Join(records, "\n")+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func codexThread(t *testing.T, path, status string) codexstatus.Thread {
	t.Helper()
	var thread codexstatus.Thread
	if err := json.Unmarshal([]byte(`{"status":`+status+`}`), &thread); err != nil {
		t.Fatal(err)
	}
	thread.ID, thread.Path = codexStatusSession, path
	return thread
}

func TestReconcileCodexStatus(t *testing.T) {
	const stateEpoch int64 = 1700000000
	for _, tc := range []struct {
		name, status     string
		want, wantActive AgentState
		records          []string
	}{
		{"approved tool still running", `{"type":"active","activeFlags":[]}`, AgentStateActive, AgentStateActive, nil},
		{"completed", `{"type":"idle"}`, AgentStateIdle, AgentStateIdle, nil},
		{"approval pending", `{"type":"active","activeFlags":["waitingOnApproval"]}`, AgentStateWaiting, AgentStateWaiting, nil},
		{"runtime unknown", `{"type":"notLoaded"}`, AgentStateWaiting, AgentStateActive, nil},
		{"async question during tool", `{"type":"active","activeFlags":[]}`, AgentStateWaiting, AgentStateWaiting, []string{
			`{"type":"event_msg","payload":{"type":"item_completed","item":{"type":"AgentMessage","id":"question","delivery":"async","questions":[{}]}}}`,
		}},
		{"async question after steering", `{"type":"active","activeFlags":[]}`, AgentStateWaiting, AgentStateWaiting, []string{
			`{"type":"event_msg","payload":{"type":"item_completed","item":{"type":"AgentMessage","id":"question","delivery":"async","questions":[{}]}}}`,
			`{"type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"Also check the mobile layout."}]}}`,
		}},
		{"async question after turn", `{"type":"idle"}`, AgentStateWaiting, AgentStateWaiting, []string{
			`{"type":"event_msg","payload":{"type":"item_completed","item":{"type":"AgentMessage","id":"question","delivery":"async","questions":[{}]}}}`,
			`{"type":"event_msg","payload":{"type":"task_complete"}}`,
		}},
		{"blocking Plan question", `{"type":"active","activeFlags":[]}`, AgentStateWaiting, AgentStateWaiting, []string{
			`{"type":"turn_context","payload":{"turn_id":"turn","collaboration_mode":{"mode":"plan"}}}`,
			`{"type":"response_item","payload":{"type":"function_call","name":"request_user_input","call_id":"call","arguments":"{\"questions\":[{}]}"}}`,
		}},
		{"malformed transcript", `{"type":"active","activeFlags":[]}`, AgentStateWaiting, AgentStateActive, []string{"{"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			thread := codexThread(t, codexStatusTranscript(t, tc.records...), tc.status)
			original := readCodexStatus
			t.Cleanup(func() { readCodexStatus = original })
			var called int
			readCodexStatus = func(_ context.Context, ids []string) map[string]codexstatus.Thread {
				called++
				if len(ids) != 1 || ids[0] != codexStatusSession {
					t.Errorf("queried IDs = %v", ids)
				}
				return map[string]codexstatus.Thread{codexStatusSession: thread}
			}
			panes := []PaneInfo{
				{AgentState: AgentStateWaiting, AgentStateEpoch: stateEpoch, AgentProvider: "codex", AgentSessionRef: codexStatusSession},
				{AgentState: AgentStateWaiting, AgentStateEpoch: stateEpoch, AgentProvider: "claude", AgentSessionRef: codexStatusSession},
				{AgentState: AgentStateActive, AgentStateEpoch: stateEpoch, AgentProvider: "codex", AgentSessionRef: codexStatusSession},
			}
			reconcileAgentStatus(context.Background(), panes)
			// A second view of the same thread must receive its live status too.
			if called != 1 || panes[0].AgentState != tc.want || panes[1].AgentState != AgentStateWaiting || panes[2].AgentState != tc.wantActive {
				t.Errorf("reconciled=%+v,calls=%d,want=%s", panes, called, tc.want)
			}
			wantEpoch := stateEpoch
			if tc.want != AgentStateWaiting {
				wantEpoch = 0
			}
			wantActiveEpoch := stateEpoch
			if tc.wantActive != AgentStateActive {
				wantActiveEpoch = 0
			}
			if panes[0].AgentStateEpoch != wantEpoch || panes[1].AgentStateEpoch != stateEpoch || panes[2].AgentStateEpoch != wantActiveEpoch {
				t.Errorf("reconciled epochs=%d,%d,%d,want=%d,%d,%d", panes[0].AgentStateEpoch, panes[1].AgentStateEpoch, panes[2].AgentStateEpoch, wantEpoch, stateEpoch, wantActiveEpoch)
			}
		})
	}
}

func TestReconcileCodexWaitingRequiresTranscriptOwnership(t *testing.T) {
	for _, kind := range []string{"missing", "different-session", "subagent", "partial-record"} {
		t.Run(kind, func(t *testing.T) {
			path := codexStatusTranscript(t)
			switch kind {
			case "missing":
				path = filepath.Join(t.TempDir(), "absent")
			case "different-session":
				_ = os.WriteFile(path, []byte(`{"type":"session_meta","payload":{"id":"another-session","source":"cli"}}`+"\n"), 0600)
			case "subagent":
				_ = os.WriteFile(path, []byte(`{"type":"session_meta","payload":{"id":"`+codexStatusSession+`","source":{"subagent":{"thread_spawn":{}}}}}`+"\n"), 0600)
			case "partial-record":
				f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
				if err != nil {
					t.Fatal(err)
				}
				_, _ = f.WriteString(`{"type":`)
				_ = f.Close()
			}
			original := readCodexStatus
			t.Cleanup(func() { readCodexStatus = original })
			readCodexStatus = func(context.Context, []string) map[string]codexstatus.Thread {
				return map[string]codexstatus.Thread{codexStatusSession: codexThread(t, path, `{"type":"active","activeFlags":[]}`)}
			}
			panes := []PaneInfo{{AgentState: AgentStateWaiting, AgentProvider: "codex", AgentSessionRef: codexStatusSession}}
			reconcileAgentStatus(context.Background(), panes)
			if panes[0].AgentState != AgentStateWaiting {
				t.Fatalf("%s cleared waiting", kind)
			}
		})
	}
}

func TestCodexWaitingReadPathsAgree(t *testing.T) {
	for _, tc := range []struct {
		name, status string
		want         AgentState
		wantEpoch    int64
	}{
		{"resumed", `{"type":"active","activeFlags":[]}`, AgentStateActive, 0},
		{"completed", `{"type":"idle"}`, AgentStateIdle, 0},
		{"approval pending", `{"type":"active","activeFlags":["waitingOnApproval"]}`, AgentStateWaiting, 1700000000},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server, _ := withRealSessionTmux(t)
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			lines, err := tmuxExecServer(ctx, server, "list-panes", "-t", "real:win0", "-F", "#{pane_id}")
			if err != nil {
				t.Fatal(err)
			}
			paneID := lines[0]
			stateRaw := fmt.Sprintf("waiting:1700000000:%d", os.Getpid())
			for option, value := range map[string]string{AgentStateOption: stateRaw, AgentSessionOption: "codex:" + codexStatusSession} {
				if _, err := tmuxExecServer(ctx, server, "set-option", "-pt", paneID, option, value); err != nil {
					t.Fatal(err)
				}
			}
			thread := codexThread(t, codexStatusTranscript(t), tc.status)
			original := readCodexStatus
			t.Cleanup(func() { readCodexStatus = original })
			readCodexStatus = func(context.Context, []string) map[string]codexstatus.Thread {
				return map[string]codexstatus.Thread{codexStatusSession: thread}
			}
			facts, err := PaneFactsCtx(ctx, paneID, server)
			if err != nil || facts.AgentState != tc.want || facts.AgentStateEpoch != tc.wantEpoch || facts.AgentSessionRef != codexStatusSession {
				t.Fatalf("PaneFactsCtx=%+v,%v", facts, err)
			}
			state, err := PaneAgentState(ctx, paneID, server)
			if err != nil || state != tc.want {
				t.Fatalf("PaneAgentState=%q,%v", state, err)
			}
			windows, err := ListWindows(ctx, "real", server)
			if err != nil {
				t.Fatal(err)
			}
			found := false
			for _, window := range windows {
				for _, pane := range window.Panes {
					if pane.PaneID == paneID {
						found = true
						if pane.AgentState != tc.want || pane.AgentStateEpoch != tc.wantEpoch {
							t.Fatalf("ListWindows=%+v", pane)
						}
					}
				}
			}
			if !found {
				t.Fatal("target pane missing")
			}
			raw, err := tmuxExecRawServer(ctx, server, "show-options", "-pqv", "-t", paneID, AgentStateOption)
			if err != nil || strings.TrimSpace(raw) != stateRaw {
				t.Fatalf("read changed durable hook state: %q,%v", raw, err)
			}
		})
	}
}

func TestCodexExplicitResumeOnly(t *testing.T) {
	for _, tc := range []struct {
		argv []string
		want string
	}{
		{[]string{"/bin/codex", "resume", codexStatusSession}, codexStatusSession},
		{[]string{"codex", "--no-daemon", "resume", codexStatusSession}, codexStatusSession},
		{[]string{"codex", "--dangerously-bypass-approvals-and-sandbox", "-m", "gpt-6.3-astra", "-c", "model_reasoning_effort=high", "resume", codexStatusSession}, codexStatusSession},
		{[]string{"codex", "--model", "gpt-6.3-astra", "--cd", "/tmp/repo", "resume", "--all", codexStatusSession}, codexStatusSession},
		{[]string{"codex", "resume", "-m", "gpt-6.3-astra", codexStatusSession}, codexStatusSession},
		{[]string{"codex", "fork", codexStatusSession}, ""},
		{[]string{"codex", "-m", "gpt-6.3-astra", "resume", "--last"}, ""},
		{[]string{"codex", "resume", "--last"}, ""},
		{[]string{"codex", "exec", "resume", codexStatusSession}, ""},
		{[]string{"codex", "explain", "resume", codexStatusSession}, ""},
		{[]string{"codex", "resume", "project-name"}, ""},
	} {
		if got := resumedThread(tc.argv); got != tc.want {
			t.Errorf("resume(%q)=%q, want %q", tc.argv, got, tc.want)
		}
	}
}

func TestSetResumeArgvResolver(t *testing.T) {
	SetResumeArgvResolver(func(argv []string) (string, string) {
		if len(argv) == 3 && argv[0] == "pi" && argv[1] == "--session" {
			return "pi", argv[2]
		}
		return "", ""
	})
	t.Cleanup(func() { SetResumeArgvResolver(nil) })

	if provider, ref := resolveResumedArgv([]string{"pi", "--session", codexStatusSession}); provider != "pi" || ref != codexStatusSession {
		t.Fatalf("resolveResumedArgv(pi) = (%q, %q), want (pi, %s)", provider, ref, codexStatusSession)
	}
	if provider, ref := resolveResumedArgv([]string{"zsh"}); provider != "" || ref != "" {
		t.Fatalf("resolveResumedArgv(zsh) = (%q, %q), want empty", provider, ref)
	}
}

func TestCodexRuntimeRecoversLostEvents(t *testing.T) {
	original := readCodexStatus
	t.Cleanup(func() { readCodexStatus = original })
	path := codexStatusTranscript(t,
		`{"type":"turn_context","payload":{"model":"model-a","effort":"high"}}`,
		`{"type":"event_msg","payload":{"type":"task_complete","turn_id":"delivered","last_agent_message":"done"}}`,
		`{"type":"event_msg","payload":{"type":"turn_aborted","turn_id":"cancelled"}}`)
	for _, tc := range []struct {
		status string
		want   AgentState
		failed bool
	}{
		{`{"type":"active","activeFlags":["waitingOnUserInput"]}`, AgentStateWaiting, false},
		{`{"type":"active","activeFlags":[]}`, AgentStateActive, false},
		{`{"type":"idle"}`, AgentStateIdle, false},
		{`{"type":"systemError"}`, AgentStateUnknown, true},
	} {
		readCodexStatus = func(context.Context, []string) map[string]codexstatus.Thread {
			return map[string]codexstatus.Thread{codexStatusSession: codexThread(t, path, tc.status)}
		}
		panes := []PaneInfo{{AgentProvider: "codex", AgentSessionRef: codexStatusSession}}
		reconcileAgentStatus(context.Background(), panes)
		p := panes[0]
		if p.AgentState != tc.want || p.AgentFailed != tc.failed || p.AgentResultID != "delivered" || p.LastTurnModel != "model-a" || p.LastTurnEffort != "high" {
			t.Errorf("%s: %+v", tc.status, p)
		}
	}
}

func TestCodexServerStampCannotLeakTelemetry(t *testing.T) {
	p := PaneInfo{AgentProvider: "codex", AgentSessionRef: "other", AgentPID: 123, AgentState: AgentStateWaiting, AgentStateEpoch: 17, AgentResultID: "other-turn", ContextUsage: &PaneContextUsage{Model: "other-model"}}
	rejectServerStamp(&p, []string{"codex", "app-server", "--managed-daemon"})
	if p.AgentState != "" || p.AgentPID != 0 || p.AgentStateEpoch != 0 || p.AgentProvider != "" || p.AgentSessionRef != "" || p.ContextUsage != nil || p.AgentResultID != "" {
		t.Fatalf("retained server fields: %+v", p)
	}
}

func TestCodexProjectionRechecksChangedTranscript(t *testing.T) {
	path := codexStatusTranscript(t)
	ctx := context.Background()
	first := codexProjection(ctx, path, codexStatusSession)
	if !first.QuestionStateKnown() || first.ResultID != "" {
		t.Fatal("bad initial snapshot")
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		t.Fatal(err)
	}
	_, err = fmt.Fprintln(f, `{"type":"event_msg","payload":{"type":"task_complete","turn_id":"answer","last_agent_message":"done"}}`)
	if closeErr := f.Close(); err != nil || closeErr != nil {
		t.Fatalf("append: %v, %v", err, closeErr)
	}
	if got := codexProjection(ctx, path, codexStatusSession); got.ResultID != "answer" {
		t.Fatal("completion lost after cached read")
	}
}

func TestCodexIndicatorTmuxFormat(t *testing.T) {
	server, session := withRealSessionTmux(t)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	// Use an isolated pane to exercise actual tmux format expansion. Substitute
	// only the foreground executable so the test doesn't require a Codex install.
	target := session + ":win0"
	format := strings.ReplaceAll(codexIndicatorFormat, "#{pane_current_command}", "codex")
	read := func(title, want string) {
		t.Helper()
		if _, err := tmuxExecRawServer(ctx, server, "select-pane", "-t", target, "-T", title); err != nil {
			t.Fatal(err)
		}
		got, err := tmuxExecRawServer(ctx, server, "display-message", "-pt", target, format)
		if err != nil || strings.TrimSpace(got) != want {
			t.Fatalf("title %q: indicator %q, want %q, err %v", title, got, want, err)
		}
	}
	read("project", "")
	read("⠹ Running | project", "working")
	if _, err := tmuxExecRawServer(ctx, server, "respawn-pane", "-kt", target, "printf '■ Conversation interrupted - use /feedback if something went wrong\\n'; exec sleep 10"); err != nil {
		t.Fatal(err)
	}
	for {
		row, err := tmuxExecRawServer(ctx, server, "display-message", "-pt", target, "#{C:Conversation interrupted}")
		if err != nil {
			t.Fatal(err)
		}
		if strings.TrimSpace(row) != "0" {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	read("project", "interrupted")
	read("⠏ New turn | project", "working")
}
