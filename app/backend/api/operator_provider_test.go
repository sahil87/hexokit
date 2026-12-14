package api

import (
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"hexokit/internal/sessions"
	"hexokit/internal/tmux"
)

const testCodexRef = "01a06319-6a63-7791-84df-86736cd58e2e"

// codexOperatorSessions mirrors operatorSessions("idle") with a codex subject.
func codexOperatorSessions() []sessions.ProjectSession {
	return []sessions.ProjectSession{
		{Name: "s", Windows: []tmux.WindowInfo{
			{WindowID: "@1", Name: "codex", WorktreePath: "/wt/project",
				AgentProvider: "codex", AgentSessionRef: testCodexRef,
				Panes: []tmux.PaneInfo{{PaneID: "%1", IsActive: true, AgentProvider: "codex", AgentSessionRef: testCodexRef}}},
		}},
		{Name: "_rk-operator", Windows: []tmux.WindowInfo{
			{WindowID: "@9", Name: "operator", Role: "operator", AgentState: "idle",
				Panes: []tmux.PaneInfo{{PaneID: "%9", IsActive: true, AgentProvider: "claude", AgentSessionRef: testTranscriptRef}}},
		}},
	}
}

// TestOperatorRequestCodexSubject: the fix-tab-name request for a codex
// subject resolves the codex rollout and delivers a prompt carrying its path.
func TestOperatorRequestCodexSubject(t *testing.T) {
	fastAgentSendProbe(t)
	// The multiline prompt collapses into a fresh paste chip post-paste
	// (absent from the baseline) — a legitimate probe pass.
	ops := &mockTmuxOps{capturePaneResults: []string{"❯ ", "❯ [Pasted text #1 +9 lines]", "working\n❯ "}}
	sf := &mockSessionFetcher{result: codexOperatorSessions()}
	router, _ := newChatTestRouter(t, sf, ops)

	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, operatorReq(`{"template":"fix-tab-name"}`))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body=%s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(ops.setAgentBufferText, testCodexTranscriptPath) {
		t.Errorf("delivered prompt must carry the codex rollout path %q, got: %s", testCodexTranscriptPath, ops.setAgentBufferText)
	}
	if strings.Contains(ops.setAgentBufferText, "capture-pane") {
		t.Errorf("prompt used pane capture despite a readable transcript: %s", ops.setAgentBufferText)
	}
}

func TestOperatorRequestCopilotSubjectUsesAgentPane(t *testing.T) {
	fastAgentSendProbe(t)
	sf := &mockSessionFetcher{result: []sessions.ProjectSession{
		{Name: "s", Windows: []tmux.WindowInfo{
			{WindowID: "@1", Name: "copilot", AgentProvider: "copilot", AgentSessionRef: "0dd0cf59-31dd-4565-9973-3b34f665b354",
				Panes: []tmux.PaneInfo{
					{PaneID: "%2", IsActive: true},
					{PaneID: "%1", AgentProvider: "copilot", AgentSessionRef: "0dd0cf59-31dd-4565-9973-3b34f665b354", AltScreen: true},
				}},
		}},
		{Name: "_rk-operator", Windows: []tmux.WindowInfo{
			{WindowID: "@9", Role: "operator", AgentState: "idle",
				Panes: []tmux.PaneInfo{{PaneID: "%9", IsActive: true, AgentProvider: "claude", AgentSessionRef: testTranscriptRef}}},
		}},
	}}
	ops := &mockTmuxOps{capturePaneResults: []string{"❯ ", "❯ [Pasted text #1 +9 lines]", "working\n❯ "}}
	router := NewTestRouter(slog.Default(), sf, ops, "host")

	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, operatorReq(`{"template":"fix-tab-name"}`))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body=%s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(ops.setAgentBufferText, "tmux capture-pane -p -t %1 -S -30") {
		t.Errorf("prompt must target the agent pane in the split: %s", ops.setAgentBufferText)
	}
	if ops.pasteAgentPaneID != "%9" {
		t.Errorf("prompt delivered to %q, want operator pane %%9", ops.pasteAgentPaneID)
	}
}

func TestOperatorRequestCodexSubjectWithNoHookMetadata(t *testing.T) {
	fastAgentSendProbe(t)
	all := codexOperatorSessions()
	subject := &all[0].Windows[0]
	subject.AgentProvider, subject.AgentSessionRef = "", ""
	subject.Panes = []tmux.PaneInfo{
		{PaneID: "%2", Command: "zsh", IsActive: true},
		{PaneID: "%1", Command: "codex"},
	}
	ops := &mockTmuxOps{capturePaneResults: []string{"❯ ", "❯ [Pasted text #1 +9 lines]", "working\n❯ "}}
	router := NewTestRouter(slog.Default(), &mockSessionFetcher{result: all}, ops, "host")

	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, operatorReq(`{"template":"fix-tab-name"}`))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body=%s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(ops.setAgentBufferText, "tmux capture-pane -p -t %1 -S -30") {
		t.Errorf("prompt did not target the Codex pane: %s", ops.setAgentBufferText)
	}
}

// TestServerFactsCodexCorpus: a codex window with a resolvable rollout joins
// the server-scoped transcript corpus exactly like a claude window.
func TestServerFactsCodexCorpus(t *testing.T) {
	s := &Server{}
	chatRig(t, s, standardChatPaths())
	facts := s.buildServerOperatorFacts(context.Background(), codexOperatorSessions(), "")
	if len(facts.Corpus) != 1 {
		t.Fatalf("corpus rows = %d, want 1 (the codex window)", len(facts.Corpus))
	}
	if facts.Corpus[0].TranscriptPath != testCodexTranscriptPath {
		t.Errorf("corpus path = %q, want %q", facts.Corpus[0].TranscriptPath, testCodexTranscriptPath)
	}
	if facts.Windows[0].TranscriptPath != testCodexTranscriptPath {
		t.Errorf("window fact path = %q, want %q", facts.Windows[0].TranscriptPath, testCodexTranscriptPath)
	}
}

// TestAutoNameEligibilityCodex: a busy→idle transition on a codex window earns
// an auto-name candidate exactly like claude — eligibility keys on the
// reconciled identity, not the provider.
func TestAutoNameEligibilityCodex(t *testing.T) {
	tr := newAutoNameTracker()
	server := "default"
	wins := []*tmux.WindowInfo{
		{WindowID: "@9", Role: "operator", AgentState: "idle"},
		{WindowID: "@1", AgentState: "active", AgentProvider: "codex", AgentSessionRef: testCodexRef},
	}
	tr.decide(server, wins) // baseline observation
	wins[1].AgentState = "idle"
	cand := tr.decide(server, wins)
	if cand == nil || cand.subject.WindowID != "@1" {
		t.Fatalf("a codex busy→idle transition must earn a candidate, got %+v", cand)
	}
}
