package tmux

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestCancellationIsScopedToSessionAndTurn(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("GEMINI_CLI_HOME", "")
	t.Setenv("COPILOT_HOME", "")
	const id = "session-1"
	const timestamp = "2026-01-01T00:00:00.500Z"
	when, err := time.Parse(time.RFC3339, timestamp)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ name, rel, head, event, metadata, next string }{
		{"gemini", "project/chats/session-demo.jsonl", `{"sessionId":"session-1"}`,
			`{"type":"info","content":"Request cancelled.","timestamp":"` + timestamp + `"}`,
			`{"$rewindTo":"prompt"}`, `{"type":"user","content":"Request cancelled."}`},
		{"copilot", "session-1/events.jsonl", `{"type":"session.start","data":{"sessionId":"session-1"}}`,
			`{"type":"abort","timestamp":"` + timestamp + `"}`,
			`{"type":"assistant.turn_end","timestamp":"` + timestamp + `"}`, `{"type":"user.message"}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(transcriptRoot(CancellationSourceFor(tc.name)), tc.rel)
			if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
				t.Fatal(err)
			}
			evidence := TurnEvidence(tc.name, id, path, when.Add(-time.Millisecond))
			log := tc.head + "\n" + tc.event + "\n" + tc.metadata + "\n"
			check := func(data, turn string, want bool) {
				t.Helper()
				if err := os.WriteFile(path, []byte(data), 0600); err != nil {
					t.Fatal(err)
				}
				panes := []PaneInfo{{AgentProvider: tc.name, AgentSessionRef: id, AgentState: AgentStateActive, AgentStateEpoch: when.Unix(), turnEvidence: turn}}
				reconcileAgentStatus(context.Background(), panes)
				p := panes[0]
				if p.AgentInterrupted != want || (p.AgentState == AgentStateIdle) != want {
					t.Errorf("turn %q, got %+v, want cancelled=%v", turn, p, want)
				}
			}
			check(log, evidence, true)
			check(log, TurnEvidence(tc.name, id, path, when.Add(time.Millisecond)), false)
			check(strings.Replace(log, id, "another", 1), evidence, false)
			check(log+tc.next+"\n", evidence, false)
			check(log+"{", evidence, false)
			check(log, strings.Replace(evidence, id, "different", 1), false)
			check(log, "", false)
		})
	}
}

func TestGeminiEvidenceRejectsOutsideTranscript(t *testing.T) {
	t.Setenv("GEMINI_CLI_HOME", t.TempDir())
	if v := TurnEvidence("gemini", "id", "/tmp/other/chats/session-not-ours.jsonl", time.Now()); v != "" {
		t.Fatalf("unsafe path %q", v)
	}
}

func TestCodexPaneExecution(t *testing.T) {
	for _, tc := range []struct {
		name, indicator string
		initial, want   AgentState
		interrupted     bool
	}{
		{"fresh", "working", "", AgentStateActive, false},
		{"new conversation", "working", AgentStateIdle, AgentStateActive, false},
		{"old conversation still running", "interrupted", AgentStateActive, AgentStateIdle, true},
		{"preserve approval", "working", AgentStateWaiting, AgentStateWaiting, false},
		{"missing indicator", "", AgentStateActive, AgentStateActive, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			panes := []PaneInfo{{Command: "codex", AgentState: tc.initial, codexIndicator: tc.indicator}}
			reconcileAgentStatus(context.Background(), panes)
			if p := panes[0]; p.AgentState != tc.want || p.AgentInterrupted != tc.interrupted || p.AgentSessionRef != "" {
				t.Fatalf("got %+v", p)
			}
		})
	}
}
