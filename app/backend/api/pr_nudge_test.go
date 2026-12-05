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
	"strings"
	"testing"
	"time"

	"rk/internal/prstatus"
	"rk/internal/sessions"
	"rk/internal/settings"
	"rk/internal/tmux"
	"rk/internal/validate"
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
	h.setPRNudge(true, func(_ context.Context, _ string, action prNudgeAction) error {
		delivered <- action
		<-release
		return errPRNudgeObsolete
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
		if !res.prNudgeKeys[waitingKey("srv", w.WindowID)] {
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

// Fresh state gates the shared engine. A failed probe leaves the durable
// stamp alone, and an external stamp change discovered after submission wins.
func TestPRNudgeDeliverRechecksAndStampsAfterVerification(t *testing.T) {
	for _, tc := range []struct {
		name     string
		change   func(*tmux.WindowInfo)
		captures []string
		external string
		want     error
		stamped  bool
	}{
		{name: "busy", change: func(w *tmux.WindowInfo) { w.AgentState = tmux.AgentStateWaiting }, want: errPRNudgeUnavailable},
		{name: "unknown", change: func(w *tmux.WindowInfo) { w.AgentState = "" }, want: errPRNudgeUnavailable},
		{name: "pane gone", change: func(w *tmux.WindowInfo) { w.Panes = nil }, want: errPRNudgeUnavailable},
		{name: "head changed", change: func(w *tmux.WindowInfo) { w.PrHeadOid = "different" }, want: errPRNudgeObsolete},
		{name: "opted out", change: func(w *tmux.WindowInfo) { w.PRNudge = "off" }, want: errPRNudgeObsolete},
		{name: "already stamped", change: func(w *tmux.WindowInfo) { w.PRNudgeState = "another writer" }, want: errPRNudgeObsolete},
		{name: "probe failed", captures: []string{"idle"}, want: errors.New("probe failure")},
		{name: "external write", captures: []string{"idle", "paste", "working"}, external: "replacement", want: errPRNudgeObsolete},
		{name: "verified", captures: []string{"idle", "paste", "working"}, stamped: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fastAgentSendProbe(t)
			w := nudgeTestWindow()
			action, _ := nextPRNudge(&w, true, nil, time.Now())
			if tc.change != nil {
				tc.change(&w)
			}
			captures := append([]string(nil), tc.captures...)
			if len(captures) > 1 {
				captures[1] = action.text
			}
			ops := &mockTmuxOps{capturePaneResults: captures, getWindowOptionValue: tc.external}
			s := &Server{tmux: ops, sessions: &mockSessionFetcher{result: []sessions.ProjectSession{{Windows: []tmux.WindowInfo{w}}}}}
			err := s.deliverPRNudge(context.Background(), "srv", action)
			if tc.name == "probe failed" {
				if err == nil || !isRecoverableSendFailure(err) {
					t.Fatalf("want recoverable injection error, got %v", err)
				}
			} else if !errors.Is(err, tc.want) {
				t.Fatalf("delivery error = %v, want %v", err, tc.want)
			}
			if len(captures) == 0 && len(ops.agentSendCalls) != 0 {
				t.Fatalf("fresh gate allowed typing: %v", ops.agentSendCalls)
			}
			if ops.setWindowOptionCalled != tc.stamped {
				t.Fatalf("stamp written=%v, want %v", ops.setWindowOptionCalled, tc.stamped)
			}
			if tc.stamped {
				got := parsePRNudgeStamp(ops.setWindowOptionValue)
				if ops.sendEnterPaneID != "%5" || ops.setWindowOptionOption != tmux.PRNudgeStateOption ||
					got.Kinds[prNudgeCI] != (prNudgeRound{Head: w.PrHeadOid, Rounds: 1}) {
					t.Fatalf("want verified Enter and current-head stamp, got %+v", got)
				}
			}
		})
	}
}

// An isolated interactive pane records what its reader receives only after
// Enter. The live tmux option then records that exact head.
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
		"new-session", "-dP", "-F", "#{window_id} #{pane_id}", "-s", "nudge", "-x", "240", "-y", "24",
		"sh", "-c", `printf 'READY\n'; IFS= read -r line; printf '%s' "$line" > "$1"; printf 'SUBMITTED\n'; sleep 30`, "sh", received)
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
		if strings.Contains(frame, "READY") {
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
	s := &Server{tmux: &prodTmuxOps{}, sessions: &mockSessionFetcher{result: []sessions.ProjectSession{{Windows: []tmux.WindowInfo{w}}}}}
	if err := s.deliverPRNudge(ctx, server, action); err != nil {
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

func nudgeTestWindow() tmux.WindowInfo {
	return tmux.WindowInfo{
		WindowID: "@2", PrURL: strp("https://github.com/example/repo/pull/7"), PrNumber: intp(7),
		PrState: "open", PrChecks: "fail", PrHeadOid: "abcdef012345", PrFetchedAt: &time.Time{},
		PrMergeable: string(prstatus.Unknown), AgentState: tmux.AgentStateIdle,
		Panes: []tmux.PaneInfo{{PaneID: "%5", AgentProvider: "codex"}},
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
		{"fab tie", func(w *tmux.WindowInfo) { w.FabChange = "one" }, func(w *tmux.WindowInfo) { w.FabChange = "two" }, "@2"},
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
				t.Fatalf("owner = %q, want %q", got, tc.want)
			}
			if got := prNudgeOwners([]*tmux.WindowInfo{&younger})[pr]; got != "@10" {
				t.Fatalf("owner after closing older window = %q", got)
			}
		})
	}
}

// The round cap is per kind and survives restart. A recovery clears only the
// affected kind's rounds and keeps the last head covered.
func TestPRNudgeRoundsAndRestart(t *testing.T) {
	for _, kind := range []prNudgeKind{prNudgeCI, prNudgeConflict} {
		t.Run(string(kind), func(t *testing.T) {
			tr := newPRNudgeTracker()
			defer tr.stop()
			w := nudgeTestWindow()
			if kind == prNudgeConflict {
				w.PrChecks, w.PrMergeable = "pass", string(prstatus.Conflicting)
			}
			windows := []*tmux.WindowInfo{&w}
			for round := 1; round <= prNudgeCap; round++ {
				w.PrHeadOid = fmt.Sprintf("%08d", round)
				work := tr.decide("srv", windows)
				if len(work) != 1 || work[0].action.text == "" || work[0].action.stamp.Kinds[kind].Rounds != round {
					t.Fatalf("round %d: %+v", round, work)
				}
				got := tr.finish("srv", work[0], nil)
				if (got != "") != (round == prNudgeCap) {
					t.Fatalf("round %d: unexpected notification %q", round, got)
				}
				w.PRNudgeState = nudgeStampJSON(t, work[0].action.stamp)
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
			if len(work) != 1 || work[0].action.text != "" ||
				work[0].action.stamp.Kinds[kind] != (prNudgeRound{Head: last}) {
				t.Fatalf("recovery did not clear the round count: %+v", work)
			}
			restarted.finish("srv", work[0], nil)
			w.PRNudgeState = nudgeStampJSON(t, work[0].action.stamp)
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
			if len(work) != 1 || work[0].action.stamp.Kinds[kind].Rounds != 1 {
				t.Fatalf("next sequence did not start at one: %+v", work)
			}
		})
	}
}

// Failure budgets are independent for each kind, expire at the cooldown
// boundary, and reset on new heads and process restart.
func TestPRNudgeFailureCooldownAndRetention(t *testing.T) {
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
		body := tr.finish("srv", work[0], errPRNudgeUnavailable)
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
	tr.finish("srv", work[0], errPRNudgeObsolete)
	w.PrHeadOid = "new-head"
	work = tr.decide("srv", windows)
	if len(work) != 1 || work[0].action.kind != prNudgeCI {
		t.Fatalf("new head inherited old failures: %+v", work)
	}
	tr.retain(nil, map[string]bool{"srv": true})
	if got := tr.finish("srv", work[0], errPRNudgeUnavailable); got != "" || len(tr.windows) != 0 {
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
			action, ok := nextPRNudge(&w, prNudgeEligible(&w), nil, time.Now())
			if got := action.text != ""; got != tc.wantSend || (ok && action.stamp.PR == "") != tc.wantClear {
				t.Fatalf("action=%+v, selected=%v", action, ok)
			}
			if tc.wantSend && action.stamp.Kinds[prNudgeCI].Rounds != 1 {
				t.Fatalf("stamp supplied old rounds: %+v", action.stamp)
			}
		})
	}
}
