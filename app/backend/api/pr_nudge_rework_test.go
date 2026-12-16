package api

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"hexokit/internal/inject"
	"hexokit/internal/prstatus"
	"hexokit/internal/sessions"
	"hexokit/internal/tmux"
)

type nudgeFetcherFunc func(context.Context, string) ([]sessions.ProjectSession, error)

func (f nudgeFetcherFunc) FetchSessions(ctx context.Context, server string) ([]sessions.ProjectSession, error) {
	return f(ctx, server)
}

func nudgeSnapshot(w tmux.WindowInfo) []sessions.ProjectSession {
	return []sessions.ProjectSession{{Windows: []tmux.WindowInfo{w}}}
}

// A rolled-up idle sibling cannot authorize sending to the active agent pane.
func TestPRNudgeResolvesIdlePaneNotIdleSibling(t *testing.T) {
	w := nudgeTestWindow()
	action, _ := nextPRNudge(&w, true, nil, time.Time{})
	w.Panes[0].IsActive = true
	w.Panes[0].AgentState = tmux.AgentStateUnknown
	w.Panes = append(w.Panes, tmux.PaneInfo{
		PaneID: "%6", AgentProvider: "claude", AgentSessionRef: "sibling", AgentState: tmux.AgentStateIdle,
	})
	if _, ok := nextPRNudge(&w, true, nil, time.Time{}); ok {
		t.Fatal("idle sibling scheduled a nudge for the unknown active pane")
	}
	ops := &mockTmuxOps{}
	s := &Server{tmux: ops, sessions: &mockSessionFetcher{result: nudgeSnapshot(w)}}
	result, err := s.deliverPRNudge(t.Context(), "srv", action)
	if !errors.Is(err, errPRNudgeUnavailable) || result.sendFailed ||
		len(ops.agentSendCalls) != 0 || ops.setWindowOptionCalled {
		t.Fatalf("unknown pane authorized delivery: %v, %v", err, ops.agentSendCalls)
	}
}

func TestPRNudgeSanitizesTextWithExistingSendPath(t *testing.T) {
	fastAgentSendProbe(t)
	w := nudgeTestWindow()
	action, _ := nextPRNudge(&w, true, nil, time.Time{})
	action.text = "CI\x1b\x00 failed #7"
	const want = "CI failed #7"
	ops := &mockTmuxOps{capturePaneResults: []string{"❯ ", "❯ " + want, "working\n❯ "}}
	s := &Server{tmux: ops, sessions: &mockSessionFetcher{result: nudgeSnapshot(w)}}
	if _, err := s.deliverPRNudge(t.Context(), "srv", action); err != nil {
		t.Fatal(err)
	}
	if ops.setAgentBufferText != want || ops.sendEnterPaneID != "%5" || !ops.setWindowOptionCalled {
		t.Fatalf("text=%q, calls=%v, stamped=%v", ops.setAgentBufferText, ops.agentSendCalls, ops.setWindowOptionCalled)
	}
}

type flakyNudgeStamp struct {
	*mockTmuxOps
	failWrite, applyWrite bool
}

func (m *flakyNudgeStamp) ComparePRNudgeState(ctx context.Context, windowID, server, expected, value string) (bool, error) {
	if m.failWrite {
		m.failWrite = false
		if m.applyWrite {
			m.getWindowOptionValue = value
		}
		return false, errors.New("temporary tmux error")
	}
	return m.mockTmuxOps.ComparePRNudgeState(ctx, windowID, server, expected, value)
}

func TestPRNudgeRetriesVerifiedStampWithoutTyping(t *testing.T) {
	for _, tc := range []struct {
		name              string
		external, applied bool
	}{
		{name: "retry failed write"},
		{name: "write succeeded before error", applied: true},
		{name: "external edit between observation and write", external: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fastAgentSendProbe(t)
			tr := newPRNudgeTracker()
			defer tr.stop()
			w := nudgeTestWindow()
			windows := []*tmux.WindowInfo{&w}
			head := w.PrHeadOid
			stamp := prNudgeStamp{PR: *w.PrURL, Kinds: map[prNudgeKind]prNudgeRound{
				prNudgeCI:       {Head: "previous-head", Rounds: prNudgeCap - 1},
				prNudgeConflict: {Head: "conflict-head", Rounds: 1},
			}}
			w.PRNudgeState = nudgeStampJSON(t, stamp)
			work := tr.decide("srv", windows)[0]
			ops := &flakyNudgeStamp{
				mockTmuxOps: &mockTmuxOps{getWindowOptionValue: w.PRNudgeState,
					capturePaneResults: []string{"❯ ", "❯ " + work.action.text, "working\n❯ "}},
				failWrite: !tc.external, applyWrite: tc.applied,
			}
			if tc.external {
				stamp.Kinds[prNudgeCI] = prNudgeRound{Head: "external-head", Rounds: 1}
				ops.setAgentBufferHook = func(string) { ops.getWindowOptionValue = nudgeStampJSON(t, stamp) }
			}
			s := &Server{tmux: ops, sessions: nudgeFetcherFunc(func(context.Context, string) ([]sessions.ProjectSession, error) {
				current := w
				current.PRNudgeState = ops.getWindowOptionValue
				return nudgeSnapshot(current), nil
			})}
			result, err := s.deliverPRNudge(t.Context(), "srv", work.action)
			if err == nil || result.unstamped == nil || result.sendFailed || !ops.sendEnterCalled || ops.setWindowOptionCalled {
				t.Fatalf("expected successful injection and a failed stamp write: %+v, %v", result, err)
			}
			if tc.external && !errors.Is(err, errPRNudgeStampChanged) {
				t.Fatalf("expected a conditional write conflict: %v", err)
			}
			if body := tr.finish("srv", work, result, err); body != "" {
				t.Fatalf("notified before persisting stamp: %q", body)
			}
			w.PrHeadOid, w.PrMergeable = "subsequent-head", string(prstatus.Mergeable)
			w.PRNudgeState = ops.getWindowOptionValue
			work = tr.decide("srv", windows)[0]
			if work.action.unstamped == nil || work.action.unstamped.head != head || work.action.text != "" {
				t.Fatalf("expected reconciliation of the successful delivery: %+v", work.action)
			}
			ops.sendEnterCalled = false
			result, err = s.deliverPRNudge(t.Context(), "srv", work.action)
			body := tr.finish("srv", work, result, err)
			if ops.sendEnterCalled || len(ops.pasteAgentPaneIDs) != 1 {
				t.Fatalf("stamp retry injected input again: %v", ops.agentSendCalls)
			}
			stored := parsePRNudgeStamp(ops.getWindowOptionValue)
			ci, conflict := stored.Kinds[prNudgeCI], stored.Kinds[prNudgeConflict]
			if err != nil || ci.Head != head || conflict.Head != "conflict-head" || conflict.Rounds != 0 {
				t.Fatalf("second write lost the receipt or a fresh recovery: %+v, err=%v", stored, err)
			}
			if tc.external {
				if body != "" || ci.CapNotified || ci.Rounds != 2 || !ci.covers("external-head") {
					t.Fatalf("reconciliation missed the external write: %+v, notice=%q", ci, body)
				}
				w.PrHeadOid = head
			} else if body != prNudgeCI.capMessage() || !ci.CapNotified || ci.Rounds != prNudgeCap {
				t.Fatalf("verified stamp or cap missing: %+v, notice=%q", ci, body)
			}
			w.PRNudgeState = ops.getWindowOptionValue
			if next := tr.decide("srv", windows); len(next) != 0 {
				t.Fatalf("stored delivery or cap did not suppress the next attempt: %+v", next)
			}
		})
	}
}

// A → B → A suppresses A after a restart, until the bounded history evicts it.
func TestPRNudgeHistoryCoversRevisitedHead(t *testing.T) {
	fastAgentSendProbe(t)
	w := nudgeTestWindow()
	for _, head := range []string{"head-A", "head-B"} {
		w.PrHeadOid = head
		action, ok := nextPRNudge(&w, true, nil, time.Time{})
		if !ok || action.text == "" {
			t.Fatalf("new head %s should nudge", head)
		}
		ops := &mockTmuxOps{getWindowOptionValue: w.PRNudgeState,
			capturePaneResults: []string{"❯ ", "❯ " + action.text, "working\n❯ "}}
		s := &Server{tmux: ops, sessions: &mockSessionFetcher{result: nudgeSnapshot(w)}}
		if _, err := s.deliverPRNudge(t.Context(), "srv", action); err != nil {
			t.Fatal(err)
		}
		w.PRNudgeState = ops.getWindowOptionValue
	}
	w.PrHeadOid = "head-A"
	restarted := newPRNudgeTracker()
	defer restarted.stop()
	if duplicate := restarted.decide("srv", []*tmux.WindowInfo{&w}); len(duplicate) != 0 {
		t.Fatalf("revisited head was nudged again: %+v", duplicate)
	}
	round := parsePRNudgeStamp(w.PRNudgeState).Kinds[prNudgeCI]
	for i := range prNudgeHeadHistory {
		round = round.delivered(fmt.Sprint(i))
	}
	if round.covers("head-A") || round.covers("head-B") || len(round.PreviousHeads)+1 != prNudgeHeadHistory {
		t.Fatalf("history did not evict in arrival order: %+v", round)
	}
}

func TestPRNudgeMalformedStampIsAbsent(t *testing.T) {
	fastAgentSendProbe(t)
	w := nudgeTestWindow()
	good := nudgeStampJSON(t, prNudgeStamp{PR: *w.PrURL, Kinds: map[prNudgeKind]prNudgeRound{
		prNudgeCI: {Head: w.PrHeadOid, Rounds: 2},
	}})
	for _, raw := range []string{
		good + "\n",
		good + " ",
		good + strings.Repeat("x", tmux.MaxPRNudgeStampSize),
		strings.Replace(good, `"rounds":2`, `"rounds":2,"unexpected":true`, 1),
		strings.Replace(good, `,"rounds":2`, "", 1),
		strings.Replace(good, `"rounds":2`, `"rounds":null`, 1),
		`{"pr":"incomplete"}`,
	} {
		w.PRNudgeState = raw
		action, ok := nextPRNudge(&w, true, nil, time.Time{})
		if !ok || action.text == "" {
			t.Fatalf("malformed stamp prevented delivery (length %d): %+v", len(raw), action)
		}
		ops := &mockTmuxOps{getWindowOptionValue: raw,
			capturePaneResults: []string{"❯ ", "❯ " + action.text, "working\n❯ "}}
		s := &Server{tmux: ops, sessions: &mockSessionFetcher{result: nudgeSnapshot(w)}}
		if _, err := s.deliverPRNudge(t.Context(), "srv", action); err != nil {
			t.Fatal(err)
		}
		if round := parsePRNudgeStamp(ops.getWindowOptionValue).Kinds[prNudgeCI]; round.Rounds != 1 {
			t.Fatalf("malformed stamp contributed rounds: %+v", round)
		}
	}
}

// Recovery of one kind is persisted even if the other kind is held or fails.
func TestPRNudgePersistsRecoveryBeforeFailedOtherKind(t *testing.T) {
	for _, hold := range []bool{true, false} {
		t.Run(fmt.Sprintf("hold=%v", hold), func(t *testing.T) {
			fastAgentSendProbe(t)
			w := nudgeTestWindow()
			w.PrMergeable = string(prstatus.Conflicting)
			w.PRNudgeState = nudgeStampJSON(t, prNudgeStamp{PR: *w.PrURL, Kinds: map[prNudgeKind]prNudgeRound{
				prNudgeCI: {Head: w.PrHeadOid, Rounds: prNudgeCap, CapNotified: true},
			}})
			action, ok := nextPRNudge(&w, true, nil, time.Time{})
			if !ok || action.kind != prNudgeConflict {
				t.Fatal("expected a new conflict nudge")
			}
			w.PrChecks = "pass"
			ops := unverifiedSubmitOps(t, "❯ ", "❯ "+action.text)
			ops.getWindowOptionValue = w.PRNudgeState
			if hold {
				w.Panes[0].AgentState = tmux.AgentStateWaiting
			}
			s := &Server{tmux: ops, sessions: &mockSessionFetcher{result: nudgeSnapshot(w)}}
			result, err := s.deliverPRNudge(t.Context(), "srv", action)
			var unverified inject.SubmitUnverified
			if hold {
				if !errors.Is(err, errPRNudgeUnavailable) || result.sendFailed || len(ops.agentSendCalls) != 0 {
					t.Fatalf("expected busy hold: result=%+v, err=%v", result, err)
				}
			} else if !errors.As(err, &unverified) || !result.sendFailed || !ops.sendEnterCalled {
				t.Fatalf("expected conflict send error: result=%+v, err=%v", result, err)
			}
			stamp := parsePRNudgeStamp(ops.getWindowOptionValue)
			if ci := stamp.Kinds[prNudgeCI]; ci.Rounds != 0 || ci.CapNotified || ci.Head != w.PrHeadOid {
				t.Fatalf("failed to persist CI recovery and preserve dedupe: %+v", stamp)
			}
			if _, ok := stamp.Kinds[prNudgeConflict]; ok {
				t.Fatalf("unsuccessful conflict send was stamped: %+v", stamp)
			}
			w.PRNudgeState, w.PrHeadOid, w.PrChecks = ops.getWindowOptionValue, "red-again", "fail"
			w.Panes[0].AgentState = tmux.AgentStateIdle
			if next, ok := nextPRNudge(&w, true, nil, time.Now()); !ok || next.kind != prNudgeCI || !strings.Contains(next.text, "red-aga") {
				t.Fatalf("CI did not start a new round after recovery: %+v", next)
			}
		})
	}
}

// Proves the fold hands off the successful observation's one shared key map
// and excludes failed observations so they cannot prune tracker entries.
func TestPRNudgePollFoldSharesObservedKeys(t *testing.T) {
	h := newSSEHub(&mockSessionFetcher{}, nil, nil, nil)
	defer h.setPRNudge(false, nil)
	keys := map[string]bool{waitingKey("srv", "@1"): true, waitingKey("srv", "@2"): true}
	for _, result := range []pollUnitResult{
		{server: "srv", polled: true, liveWindows: keys},
		{server: "failed"},
	} {
		h.pollSem <- struct{}{}
		h.pollResults <- result
	}
	h.mu.Lock()
	_, observed, _ := h.foldPollResults()
	h.mu.Unlock()
	if len(observed) != 1 || len(observed["srv"]) != 2 {
		t.Fatalf("unexpected observed keys: %v", observed)
	}
	delete(keys, waitingKey("srv", "@1"))
	if observed["srv"][waitingKey("srv", "@1")] {
		t.Fatal("fold copied a window key while holding the hub lock")
	}
}
