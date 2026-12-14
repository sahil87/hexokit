package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"hexokit/internal/inject"
	"hexokit/internal/prstatus"
	"hexokit/internal/sessions"
	"hexokit/internal/settings"
	"hexokit/internal/tmux"
	"hexokit/internal/validate"
)

// The live settings route re-arms with a fresh tracker after opt-out and
// leaves the startup dev restriction in force.
func TestPRNudgeLiveSetting(t *testing.T) {
	for _, tc := range []struct {
		name  string
		allow bool
	}{{"release or opted-in dev", true}, {"dev without opt-in", false}} {
		t.Run(tc.name, func(t *testing.T) {
			isolateSettings(t)
			t.Setenv("RK_CONFIG_DIR", t.TempDir())
			s := &Server{
				logger: slog.Default(), sessions: &mockSessionFetcher{}, tmux: &mockTmuxOps{},
				prNudgeAllowed: tc.allow, prNudgeEnabled: settings.Load().PRNudge,
			}
			s.initSSEHub()
			router := s.buildRouter()
			initial := s.sseHub.getPRNudge()
			defer s.sseHub.setPRNudge(false, nil)
			if (initial != nil) != tc.allow {
				t.Fatalf("startup tracker: %v, allowed=%v", initial, tc.allow)
			}
			post := func(value string, want bool) {
				t.Helper()
				rec := postJSON(t, router, "/api/settings", `{"pr_nudge":`+value+`}`)
				if rec.Code != http.StatusOK || settings.Load().PRNudge != want {
					t.Fatalf("post %s: %d %s, persisted=%v", value, rec.Code, rec.Body.String(), settings.Load().PRNudge)
				}
				if tr := s.sseHub.getPRNudge(); (tr != nil) != (tc.allow && want) {
					t.Fatalf("post %s: tracker=%v, allowed=%v", value, tr, tc.allow)
				}
			}
			post("false", false)
			if initial != nil && initial.ctx.Err() == nil {
				t.Fatal("disabling did not cancel pending work on the old tracker")
			}
			post("true", true)
			rearmed := s.sseHub.getPRNudge()
			if tc.allow && (rearmed == initial || rearmed.deliver == nil) {
				t.Fatal("re-enable did not publish a fresh, deliver-wired tracker")
			}
			post("true", true)
			if s.sseHub.getPRNudge() != rearmed {
				t.Fatal("re-applying the same setting replaced the tracker")
			}
			post("false", false)
			post("null", true)
		})
	}
}

// The hub calls the tracker without its own lock and can finish a poll
// while the detached delivery remains outstanding.
func TestPRNudgePollRunsOutsideHubLock(t *testing.T) {
	w := nudgeTestWindow()
	h := newSSEHub(&mockSessionFetcher{result: []sessions.ProjectSession{{Windows: []tmux.WindowInfo{w}}}},
		nil, nil, nil)
	defer h.setPRNudge(false, nil)
	h.orderFetcher = &stubOrderFetcher{}
	delivered := make(chan prNudgeAction, 1)
	release := make(chan struct{})
	defer close(release)
	h.setPRNudge(true, func(_ context.Context, _ string, action prNudgeAction) (prNudgeResult, error) {
		delivered <- action
		<-release
		return prNudgeResult{}, errPRNudgeObsolete
	})
	tr := h.getPRNudge()
	tr.now = func() time.Time {
		if h.mu.TryLock() {
			h.mu.Unlock()
		} else {
			t.Error("tracker decision ran under the hub lock")
		}
		return time.Now()
	}
	done := make(chan pollUnitResult, 1)
	go func() { done <- h.pollServerUnit(t.Context(), "srv", true) }()
	select {
	case res := <-done:
		if !res.liveWindows[waitingKey("srv", w.WindowID)] {
			t.Fatalf("missing live window: %+v", res)
		}
	case <-time.After(time.Second):
		t.Fatal("poll waited on delivery")
	}
	select {
	case action := <-delivered:
		if action.kind != prNudgeCI {
			t.Fatalf("wrong delivery: %+v", action)
		}
	case <-time.After(time.Second):
		t.Fatal("detached delivery did not run")
	}
}

// Only fresh, idle owning panes reach the existing send path.
func TestPRNudgeDeliverRechecksAndStampsAfterVerification(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(*tmux.WindowInfo)
		want   error
	}{
		{name: "busy", change: func(w *tmux.WindowInfo) { w.AgentState = tmux.AgentStateWaiting }, want: errPRNudgeUnavailable},
		{name: "busy resolved pane", change: func(w *tmux.WindowInfo) { w.Panes[0].AgentState = tmux.AgentStateActive }, want: errPRNudgeUnavailable},
		{name: "unknown", change: func(w *tmux.WindowInfo) { w.AgentState = "" }, want: errPRNudgeUnavailable},
		{name: "pane gone", change: func(w *tmux.WindowInfo) { w.Panes = nil }, want: errPRNudgeObsolete},
		{name: "head changed", change: func(w *tmux.WindowInfo) { w.PrHeadOid = "different" }, want: errPRNudgeObsolete},
		{name: "opted out", change: func(w *tmux.WindowInfo) { w.PRNudge = "off" }, want: errPRNudgeObsolete},
		{name: "operator", change: func(w *tmux.WindowInfo) { w.Role = validate.RoleOperator }, want: errPRNudgeObsolete},
		{name: "already stamped", change: func(w *tmux.WindowInfo) {
			w.PRNudgeState = nudgeStampJSON(t, prNudgeStamp{PR: *w.PrURL, Kinds: map[prNudgeKind]prNudgeRound{
				prNudgeCI: {Head: w.PrHeadOid, Rounds: 1},
			}})
		}, want: errPRNudgeObsolete},
		{name: "verified"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fastAgentSendProbe(t)
			w := nudgeTestWindow()
			action, _ := nextPRNudge(&w, true, nil, time.Now())
			if tc.change != nil {
				tc.change(&w)
			}
			ops := &mockTmuxOps{
				capturePaneResults:   []string{"❯ ", "❯ " + action.text, "working\n❯ "},
				getWindowOptionValue: w.PRNudgeState,
			}
			reads := 0
			s := &Server{tmux: ops, sessions: nudgeFetcherFunc(func(context.Context, string) ([]sessions.ProjectSession, error) {
				reads++
				return nudgeSnapshot(w), nil
			})}
			result, err := s.deliverPRNudge(t.Context(), "srv", action)
			if !errors.Is(err, tc.want) || result.sendFailed || reads != 1 {
				t.Fatalf("delivery result=%+v, error=%v (want %v), observations=%d", result, err, tc.want, reads)
			}
			if tc.want != nil {
				if len(ops.agentSendCalls) != 0 || ops.setWindowOptionCalled {
					t.Fatalf("ineligible window sent or stamped: %v", ops.agentSendCalls)
				}
				return
			}
			got := parsePRNudgeStamp(ops.setWindowOptionValue).Kinds[prNudgeCI]
			if ops.sendEnterPaneID != "%5" || ops.setWindowOptionOption != tmux.PRNudgeStateOption ||
				got.Head != w.PrHeadOid || got.Rounds != 1 {
				t.Fatalf("want verified Enter and current-head stamp, got %+v", got)
			}
		})
	}
}

// An isolated interactive pane records what its reader receives after Enter.
func TestPRNudgeDeliverSubmitsToIsolatedTmux(t *testing.T) {
	if _, err := exec.LookPath("tmux"); err != nil {
		t.Skip("tmux unavailable")
	}
	server := testSocketName("pr-nudge")
	received := filepath.Join(t.TempDir(), "submitted")
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	t.Cleanup(func() { _ = tmux.KillServer(server) })
	cmd := exec.CommandContext(ctx, "tmux", "-L", server, "-f", "/dev/null",
		"new-session", "-dP", "-F", "#{window_id} #{pane_id}", "-s", "nudge", "-x", "90", "-y", "24",
		"sh", "-c", `printf 'READY\n❯ '; IFS= read -r line; printf '%s' "$line" > "$1"; printf 'SUBMITTED\n❯ '; sleep 30`, "sh", received)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("start isolated tmux: %v: %s", err, out)
	}
	ids := strings.Fields(string(out))
	if len(ids) != 2 || !tmux.ValidWindowID(ids[0]) || !tmux.ValidPaneID(ids[1]) {
		t.Fatalf("invalid window and pane: %q", out)
	}
	for {
		frame, err := tmux.CapturePaneCtx(ctx, ids[1], 24, server)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(frame, "❯") {
			break
		}
		select {
		case <-ctx.Done():
			t.Fatal("waiting for isolated pane reader")
		case <-time.After(10 * time.Millisecond):
		}
	}
	w := nudgeTestWindow()
	w.WindowID, w.Panes[0].PaneID = ids[0], ids[1]
	action, _ := nextPRNudge(&w, true, nil, time.Now())
	s := &Server{tmux: &prodTmuxOps{}, sessions: &mockSessionFetcher{result: nudgeSnapshot(w)}}
	if _, err := s.deliverPRNudge(ctx, server, action); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(received)
	if err != nil || string(data) != action.text {
		t.Fatalf("pane reader received %q, want %q: %v", data, action.text, err)
	}
	raw, err := tmux.GetWindowOption(ctx, w.WindowID, server, tmux.PRNudgeStateOption)
	if err != nil || parsePRNudgeStamp(raw).Kinds[prNudgeCI].Head != w.PrHeadOid {
		t.Fatalf("missing durable stamp: %q: %v", raw, err)
	}
}

func TestPRNudgeMessageText(t *testing.T) {
	for _, tc := range []struct {
		kind prNudgeKind
		want string
	}{
		{prNudgeCI, "HexoKit PR watch: CI is failing on PR #12345 at abcdef0 (`gh pr checks 12345`)."},
		{prNudgeConflict, "HexoKit PR watch: PR #12345 has merge conflicts with its base branch at abcdef0."},
	} {
		if got := tc.kind.message(12345, "abcdef012345"); got != tc.want {
			t.Errorf("%s text = %q, want %q", tc.kind, got, tc.want)
		}
	}
}

func nudgeTestWindow() tmux.WindowInfo {
	return tmux.WindowInfo{
		WindowID: "@2", PrURL: strp("https://github.com/example/repo/pull/7"), PrNumber: intp(7),
		PrState: "open", PrChecks: "fail", PrHeadOid: "abcdef012345", PrFetchedAt: &time.Time{},
		PrMergeable: string(prstatus.Unknown), AgentState: tmux.AgentStateIdle,
		Panes: []tmux.PaneInfo{{PaneID: "%5", AgentProvider: "claude", AgentSessionRef: "test-session", AgentState: tmux.AgentStateIdle}},
	}
}

func nudgeStampJSON(t *testing.T, stamp prNudgeStamp) string {
	t.Helper()
	if stamp.PR == "" {
		return ""
	}
	raw, err := json.Marshal(stamp)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

// A failing or conflicting level only submits while idle, and a matching
// stamp suppresses the corresponding kind without suppressing the other kind.
func TestPRNudgeDecisionMatrix(t *testing.T) {
	for _, checks := range []string{"", "fail", "pass", "pending", "none"} {
		for _, merge := range []prstatus.Mergeability{"", prstatus.Conflicting, prstatus.Mergeable, prstatus.Unknown} {
			for _, agent := range []tmux.AgentState{"", tmux.AgentStateIdle, tmux.AgentStateActive, tmux.AgentStateWaiting} {
				for _, covered := range []prNudgeKind{"", prNudgeCI, prNudgeConflict} {
					name := fmt.Sprintf("%s/%s/%s/%s", checks, merge, agent, covered)
					t.Run(name, func(t *testing.T) {
						w := nudgeTestWindow()
						w.PrChecks, w.PrMergeable, w.AgentState = checks, string(merge), agent
						if covered != "" {
							w.PRNudgeState = nudgeStampJSON(t, prNudgeStamp{PR: *w.PrURL, Kinds: map[prNudgeKind]prNudgeRound{
								covered: {Head: w.PrHeadOid, Rounds: 1},
							}})
						}
						action, _ := nextPRNudge(&w, true, nil, time.Time{})
						var want prNudgeKind
						if agent == tmux.AgentStateIdle && checks == "fail" && covered != prNudgeCI {
							want = prNudgeCI
						} else if agent == tmux.AgentStateIdle && merge == prstatus.Conflicting && covered != prNudgeConflict {
							want = prNudgeConflict
						}
						if action.kind != want || (action.text != "") != (want != "") {
							t.Fatalf("got %+v, want kind %q", action, want)
						}
					})
				}
			}
		}
	}
}

// Losing eligibility while held or changing the current head does not deliver
// the superseded observation when the agent becomes available.
func TestPRNudgeHoldReevaluatesLatestHead(t *testing.T) {
	for _, tc := range []struct {
		name, head, checks string
		want               bool
	}{
		{"still failing", "abcdef012345", "fail", true},
		{"new head failing", "bbbbbba1234", "fail", true},
		{"new head passing", "bbbbbba1234", "pass", false},
		{"checks pending", "bbbbbba1234", "pending", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tr := newPRNudgeTracker()
			defer tr.stop()
			w := nudgeTestWindow()
			for _, state := range []tmux.AgentState{tmux.AgentStateActive, tmux.AgentStateWaiting, ""} {
				w.AgentState = state
				if got := tr.decide("srv", []*tmux.WindowInfo{&w}); len(got) != 0 {
					t.Fatalf("%q should hold: %+v", state, got)
				}
			}
			w.PrHeadOid, w.PrChecks, w.AgentState = tc.head, tc.checks, tmux.AgentStateIdle
			got := tr.decide("srv", []*tmux.WindowInfo{&w})
			if (len(got) == 1) != tc.want || (tc.want && !strings.Contains(got[0].action.text, tc.head[:7])) {
				t.Fatalf("wrong current-head decision: %+v", got)
			}
		})
	}
}

// The owner comes from the same snapshot even while busy and is recomputed
// when windows disappear or become ineligible.
func TestPRNudgeOwnerOrderings(t *testing.T) {
	for _, tc := range []struct {
		name           string
		older, younger func(*tmux.WindowInfo)
		want           string
	}{
		{"numeric IDs", nil, nil, "@2"},
		{"fab wins", nil, func(w *tmux.WindowInfo) { w.FabChange = "change" }, "@10"},
		{"fab tie", func(w *tmux.WindowInfo) { w.FabChange = "one" }, func(w *tmux.WindowInfo) { w.FabChange = "two" }, "@10"},
		{"off", func(w *tmux.WindowInfo) { w.PRNudge = "off" }, nil, "@10"},
		{"other value is on", func(w *tmux.WindowInfo) { w.PRNudge = "OFF" }, nil, "@2"},
		{"operator", func(w *tmux.WindowInfo) { w.Role = validate.RoleOperator }, nil, "@10"},
		{"collector miss", func(w *tmux.WindowInfo) { w.PrFetchedAt = nil }, nil, "@10"},
		{"seed only", func(w *tmux.WindowInfo) { w.PrHeadOid = "" }, nil, "@10"},
		{"no agent", func(w *tmux.WindowInfo) { w.Panes = nil }, nil, "@10"},
		{"closed", func(w *tmux.WindowInfo) { w.PrState = "closed" }, nil, "@10"},
		{"draft", func(w *tmux.WindowInfo) { w.PrIsDraft = true }, nil, "@2"},
		{"busy owner", func(w *tmux.WindowInfo) { w.AgentState = tmux.AgentStateActive }, nil, "@2"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			older, younger := nudgeTestWindow(), nudgeTestWindow()
			younger.WindowID = "@10"
			if tc.older != nil {
				tc.older(&older)
			}
			if tc.younger != nil {
				tc.younger(&younger)
			}
			pr := *older.PrURL
			if got := prNudgeOwners([]*tmux.WindowInfo{&younger, &older})[pr]; got != tc.want {
				t.Fatalf("owner (younger first) = %q, want %q", got, tc.want)
			}
			if got := prNudgeOwners([]*tmux.WindowInfo{&older, &younger})[pr]; got != tc.want {
				t.Fatalf("owner (older first) = %q, want %q", got, tc.want)
			}
			if got := prNudgeOwners([]*tmux.WindowInfo{&younger})[pr]; got != "@10" {
				t.Fatalf("owner after closing older window = %q", got)
			}
		})
	}
}

// The round cap is per kind and survives restart. A recovery clears only the
// affected kind's rounds and keeps delivered heads covered.
func TestPRNudgeRoundsAndRestart(t *testing.T) {
	for _, kind := range []prNudgeKind{prNudgeCI, prNudgeConflict} {
		t.Run(string(kind), func(t *testing.T) {
			fastAgentSendProbe(t)
			tr := newPRNudgeTracker()
			defer tr.stop()
			w := nudgeTestWindow()
			if kind == prNudgeConflict {
				w.PrChecks, w.PrMergeable = "pass", string(prstatus.Conflicting)
			}
			windows := []*tmux.WindowInfo{&w}
			deliver := func(action prNudgeAction) prNudgeResult {
				t.Helper()
				ops := &mockTmuxOps{getWindowOptionValue: w.PRNudgeState,
					capturePaneResults: []string{"❯ ", "❯ " + action.text, "working\n❯ "}}
				s := &Server{tmux: ops, sessions: &mockSessionFetcher{result: nudgeSnapshot(w)}}
				result, err := s.deliverPRNudge(t.Context(), "srv", action)
				if err != nil {
					t.Fatal(err)
				}
				w.PRNudgeState = ops.getWindowOptionValue
				return result
			}
			for round := 1; round <= prNudgeCap; round++ {
				w.PrHeadOid = fmt.Sprintf("%08d", round)
				work := tr.decide("srv", windows)
				if len(work) != 1 || work[0].action.text == "" {
					t.Fatalf("round %d: %+v", round, work)
				}
				result := deliver(work[0].action)
				got := tr.finish("srv", work[0], result, nil)
				stored := parsePRNudgeStamp(w.PRNudgeState).Kinds[kind]
				if (got != "") != (round == prNudgeCap) || stored.Rounds != round || stored.CapNotified != (round == prNudgeCap) {
					t.Fatalf("round %d: notification %q, stored %+v", round, got, stored)
				}
				if repeat := tr.decide("srv", windows); len(repeat) != 0 {
					t.Fatalf("same head repeated: %+v", repeat)
				}
			}
			restarted := newPRNudgeTracker()
			defer restarted.stop()
			last := w.PrHeadOid
			w.PrHeadOid = "new-head"
			if work := restarted.decide("srv", windows); len(work) != 0 {
				t.Fatalf("restart sent an extra nudge or cap notification: %+v", work)
			}
			w.PrHeadOid = last
			w.PrChecks, w.PrMergeable = "pass", string(prstatus.Mergeable)
			work := restarted.decide("srv", windows)
			if len(work) != 1 || work[0].action.text != "" {
				t.Fatalf("recovery did not select stamp maintenance: %+v", work)
			}
			result := deliver(work[0].action)
			restarted.finish("srv", work[0], result, nil)
			round := parsePRNudgeStamp(w.PRNudgeState).Kinds[kind]
			if round.Head != last || round.Rounds != 0 || round.CapNotified ||
				!slices.Equal(round.PreviousHeads, []string{"00000001", "00000002"}) {
				t.Fatalf("recovery did not reset the count while retaining delivered heads: %+v", round)
			}
			w.PrChecks, w.PrMergeable = "pending", string(prstatus.Unknown)
			if work := restarted.decide("srv", windows); len(work) != 0 {
				t.Fatalf("inconclusive status created an action: %+v", work)
			}
			if kind == prNudgeCI {
				w.PrChecks = "fail"
			} else {
				w.PrMergeable = string(prstatus.Conflicting)
			}
			if repeat := restarted.decide("srv", windows); len(repeat) != 0 {
				t.Fatalf("red rerun at the delivered head repeated: %+v", repeat)
			}
			w.PrHeadOid = "new-head"
			work = restarted.decide("srv", windows)
			if len(work) != 1 || work[0].action.text == "" {
				t.Fatalf("next sequence did not schedule a nudge: %+v", work)
			}
			deliver(work[0].action)
			if round := parsePRNudgeStamp(w.PRNudgeState).Kinds[kind]; round.Rounds != 1 {
				t.Fatalf("next sequence did not start at one: %+v", round)
			}
		})
	}
}

func TestPRNudgeFailureCooldownAndRetention(t *testing.T) {
	fastAgentSendProbe(t)
	tr := newPRNudgeTracker()
	defer tr.stop()
	now := time.Unix(100, 0)
	tr.now = func() time.Time { return now }
	w := nudgeTestWindow()
	windows := []*tmux.WindowInfo{&w}
	for attempt := 1; attempt <= prNudgeAttemptLimit; attempt++ {
		work := tr.decide("srv", windows)
		if len(work) != 1 || work[0].action.kind != prNudgeCI {
			t.Fatalf("attempt %d: %+v", attempt, work)
		}
		if duplicate := tr.decide("srv", windows); len(duplicate) != 0 {
			t.Fatalf("second attempt while the first is running: %+v", duplicate)
		}
		ops := unverifiedSubmitOps(t, "❯ ", "❯ "+work[0].action.text)
		s := &Server{tmux: ops, sessions: &mockSessionFetcher{result: nudgeSnapshot(w)}}
		result, err := s.deliverPRNudge(t.Context(), "srv", work[0].action)
		var unverified inject.SubmitUnverified
		if !result.sendFailed || !errors.As(err, &unverified) || !ops.sendEnterCalled || ops.setWindowOptionCalled {
			t.Fatalf("attempt %d: result=%+v, err=%v, calls=%v", attempt, result, err, ops.agentSendCalls)
		}
		body := tr.finish("srv", work[0], result, err)
		if (body != "") != (attempt == prNudgeAttemptLimit) {
			t.Fatalf("attempt %d: unexpected notification %q", attempt, body)
		}
		now = now.Add(prNudgeCooldown - time.Nanosecond)
		if work := tr.decide("srv", windows); len(work) != 0 {
			t.Fatalf("retry before cooldown expiry: %+v", work)
		}
		now = now.Add(time.Nanosecond)
	}
	tr.retain(nil, map[string]bool{"other": true})
	if work := tr.decide("srv", windows); len(work) != 0 {
		t.Fatalf("exhausted budget repeated on another server's reap: %+v", work)
	}
	restarted := newPRNudgeTracker()
	defer restarted.stop()
	if work := restarted.decide("srv", windows); len(work) != 1 || work[0].action.kind != prNudgeCI {
		t.Fatalf("restart did not reset the failed-delivery budget: %+v", work)
	}
	w.PrMergeable = string(prstatus.Conflicting)
	work := tr.decide("srv", windows)
	if len(work) != 1 || work[0].action.kind != prNudgeConflict {
		t.Fatalf("CI budget blocked conflict: %+v", work)
	}
	tr.finish("srv", work[0], prNudgeResult{}, errPRNudgeObsolete)
	w.PrHeadOid = "new-head"
	work = tr.decide("srv", windows)
	if len(work) != 1 || work[0].action.kind != prNudgeCI {
		t.Fatalf("new head inherited old failures: %+v", work)
	}
	tr.retain(nil, map[string]bool{"srv": true})
	if got := tr.finish("srv", work[0], prNudgeResult{sendFailed: true}, errPRNudgeUnavailable); got != "" || len(tr.windows) != 0 {
		t.Fatalf("completion revived a retired window: notification=%q, entries=%+v", got, tr.windows)
	}
}

// A different PR or invalid stamp cannot supply rounds or dedupe. A terminal
// observation clears the existing option while an inconclusive one preserves it.
func TestPRNudgeStampInvalidation(t *testing.T) {
	for _, tc := range []struct {
		name, stamp, state  string
		wantSend, wantClear bool
	}{
		{"invalid JSON", "{no", "open", true, false},
		{"invalid rounds", `{"pr":"https://github.com/example/repo/pull/7","kinds":{"ci":{"head":"abcdef012345","rounds":-1}}}`, "open", true, false},
		{"other PR", `{"pr":"elsewhere","kinds":{"ci":{"head":"abcdef012345","rounds":3}}}`, "open", true, false},
		{"closed", "{old", "closed", false, true},
		{"merged", "{old", "merged", false, true},
		{"unknown", "{old", "", false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := nudgeTestWindow()
			w.PRNudgeState, w.PrState = tc.stamp, tc.state
			fastAgentSendProbe(t)
			action, ok := nextPRNudge(&w, prNudgeEligible(&w), nil, time.Now())
			if got := action.text != ""; got != tc.wantSend || ok != (tc.wantSend || tc.wantClear) {
				t.Fatalf("action=%+v, selected=%v", action, ok)
			}
			if ok {
				ops := &mockTmuxOps{getWindowOptionValue: tc.stamp,
					capturePaneResults: []string{"❯ ", "❯ " + action.text, "working\n❯ "}}
				s := &Server{tmux: ops, sessions: &mockSessionFetcher{result: nudgeSnapshot(w)}}
				if _, err := s.deliverPRNudge(t.Context(), "srv", action); err != nil {
					t.Fatal(err)
				}
				if (ops.getWindowOptionValue == "") != tc.wantClear {
					t.Fatalf("wrong stamp after reconcile: %q", ops.getWindowOptionValue)
				}
				if tc.wantSend && parsePRNudgeStamp(ops.getWindowOptionValue).Kinds[prNudgeCI].Rounds != 1 {
					t.Fatalf("stamp supplied old rounds: %q", ops.getWindowOptionValue)
				}
			}
		})
	}
}

func TestPRNudgeComposerHoldKeepsRoundEligible(t *testing.T) {
	for _, frame := range []string{"❯ unsent draft", "composer unavailable"} {
		t.Run(frame, func(t *testing.T) {
			w := nudgeTestWindow()
			tr := newPRNudgeTracker()
			defer tr.stop()
			work := tr.decide("srv", []*tmux.WindowInfo{&w})
			if len(work) != 1 {
				t.Fatalf("expected one pending nudge, got %+v", work)
			}
			ops := &mockTmuxOps{capturePaneResult: frame}
			s := &Server{tmux: ops, sessions: &mockSessionFetcher{result: nudgeSnapshot(w)}}
			result, err := s.deliverPRNudge(t.Context(), "srv", work[0].action)
			if !inject.IsComposerHold(err) || result.sendFailed || ops.setWindowOptionCalled || ops.sendEnterCalled {
				t.Fatalf("hold result=%+v, error=%v, calls=%v", result, err, ops.agentSendCalls)
			}
			tr.finish("srv", work[0], result, err)
			if retry := tr.decide("srv", []*tmux.WindowInfo{&w}); len(retry) != 1 {
				t.Fatalf("held round was not eligible on the next tick: %+v", retry)
			}
		})
	}
}
