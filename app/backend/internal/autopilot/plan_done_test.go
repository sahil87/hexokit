package autopilot

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"testing"
	"time"

	"hexokit/internal/operator"
)

func TestPassReportsLastItemInSamePass(t *testing.T) {
	h := newHarness(t)
	repo := newRepo(t, "repo")
	var reports []PlanDone
	h.env.ReportPlanDone = func(_ context.Context, ev PlanDone) error {
		st, err := loadEngineFile(h.env.StatePath)
		if err != nil || len(st.Queue) != 2 || st.Queue[1].DoneAt == nil || st.PlanDone[ev.Group] != "" {
			t.Fatalf("event must follow the done write and precede the report write: %+v, %v", st, err)
		}
		reports = append(reports, ev)
		return nil
	}
	h.queueGroup("auth",
		Entry{ID: "a", Repo: repo.Dir, Task: "first"},
		Entry{ID: "b", Repo: repo.Dir, Change: "bbbb"},
	)
	if len(reports) != 0 {
		t.Fatal("unfinished group reported")
	}
	first := h.shipped(11, "a")[0]
	h.step()
	if len(reports) != 0 {
		t.Fatal("group reported while last item was incomplete")
	}
	h.attachBranch("b", "b-branch")
	h.panes.panes["%900"] = operator.PaneInfo{PaneID: "%900", Change: "260101-bbbb-x", Stage: "ship", DisplayState: "done"}
	second := h.gh.add(12, "b-branch")
	h.clock = time.Now().Add(time.Minute)
	res := h.step()
	if !hasAction(res, ActDone, "b") || !hasAction(res, ActPlanDone, "auth") || len(reports) != 1 {
		t.Fatalf("last-item pass: actions=%+v reports=%+v", res.Actions, reports)
	}
	want := PlanDone{
		ID: fmt.Sprintf("plan-done:auth:%d", h.clock.Unix()), Group: "auth", Items: 2,
		PRs: []string{first.URL, second.URL},
	}
	if !reflect.DeepEqual(reports[0], want) {
		t.Fatalf("event = %+v, want %+v", reports[0], want)
	}
	if res := h.step(); len(reports) != 1 || hasAction(res, ActPlanDone, "auth") {
		t.Fatalf("unchanged group reported: %+v, %+v", res.Actions, reports)
	}
}

func TestPlanDoneRetryIndependentGroupsAndGroupReuse(t *testing.T) {
	h := newHarness(t)
	at := h.clock.UTC().Format(time.RFC3339)
	later := h.clock.Add(time.Minute).UTC().Format(time.RFC3339)
	repo := newRepo(t, "repo")
	st := newEngineState()
	st.Migrated = true
	st.PlanDone = map[string]string{"removed": at}
	st.Queue = []engineItem{
		{ID: "a", Group: "auth", DoneAt: &at, Repo: repo.Dir, Branch: "correct", PRTracked: prTrackedClosed},
		{ID: "b", Group: "auth", DoneAt: &at, Repo: repo.Dir, Branch: "123", PRTracked: prTrackedClosed},
		{ID: "c", Group: "auth", DoneAt: &at, Repo: repo.Dir, Branch: "missing", PRTracked: prTrackedClosed},
		{ID: "d", Group: "design", DoneAt: &at, PRTracked: prTrackedClosed},
		{ID: "e", DoneAt: &at, PRTracked: prTrackedClosed},
	}
	save := func() {
		t.Helper()
		if err := writeEngineFile(h.env.StatePath, st); err != nil {
			t.Fatal(err)
		}
	}
	load := func() {
		t.Helper()
		var err error
		st, err = loadEngineFile(h.env.StatePath)
		if err != nil {
			t.Fatal(err)
		}
	}
	save()
	valid := h.gh.add(11, "correct")
	h.gh.add(123, "wrong-head")
	var reports []PlanDone
	fail := errors.New("event store unavailable")
	h.env.ReportPlanDone = func(_ context.Context, ev PlanDone) error {
		reports = append(reports, ev)
		if len(reports) == 1 {
			return fail
		}
		return nil
	}
	h.env.DryRun = true
	h.step()
	h.env.DryRun = false
	_, _ = Status(context.Background(), h.env)
	if len(reports) != 0 {
		t.Fatalf("read paths published %+v", reports)
	}

	res, err := Step(context.Background(), h.env)
	if !errors.Is(err, fail) || !hasAction(res, ActPlanDone, "design") || hasAction(res, ActPlanDone, "auth") {
		t.Fatalf("first pass = %+v, %v", res, err)
	}
	load()
	if len(st.PlanDone) != 1 || st.PlanDone["design"] != at || len(reports) != 2 {
		t.Fatalf("record = %v; reports = %+v", st.PlanDone, reports)
	}
	h.step()
	if len(reports) != 3 || reports[0].ID != reports[2].ID || !reflect.DeepEqual(reports[2].PRs, []string{valid.URL}) {
		t.Fatalf("retry or PR filtering failed: %+v", reports)
	}

	load()
	st.Queue = append(st.Queue, engineItem{ID: "f", Group: "auth", DoneAt: &later, PRTracked: prTrackedClosed})
	save()
	h.step()
	if len(reports) != 4 || reports[3].Group != "auth" || reports[3].Items != 4 || reports[3].ID == reports[0].ID {
		t.Fatalf("group reuse did not publish a new event: %+v", reports)
	}
}

func TestPlanCompletionNeedsEveryItemDone(t *testing.T) {
	at := time.Now().UTC().Format(time.RFC3339)
	for _, tc := range []engineItem{
		{ID: "pending"},
		{ID: "held", DependsOn: []string{"pr:open"}},
		{ID: "paused", Paused: true, DoneAt: &at},
		{ID: "skipped", Skipped: true, DoneAt: &at},
	} {
		t.Run(tc.ID, func(t *testing.T) {
			items := []engineItem{{ID: "done", DoneAt: &at}, tc}
			if got, _ := planCompletion(items); got != "" {
				t.Fatalf("completion with %s item: %s", tc.ID, got)
			}
		})
	}
}

func TestPlanDoneLooksUpTheRenamedBranch(t *testing.T) {
	h := newHarness(t)
	repo := newRepo(t, "repo")
	at := h.clock.UTC().Format(time.RFC3339)
	const oldBranch = "spawn-branch"
	const change = "261205-ab12-auth"
	st := newEngineState()
	st.Migrated = true
	st.Queue = []engineItem{{
		ID: "a", Group: "auth", Repo: repo.Dir, Branch: oldBranch,
		DoneAt: &at, PRTracked: prTrackedClosed, Projected: true,
	}}
	if err := writeEngineFile(h.env.StatePath, st); err != nil {
		t.Fatal(err)
	}
	if err := operator.Mutate(h.env.StatePath, func(ledger *operator.State) error {
		projection := st.Queue[0].tracked()
		projection.Scope["change"] = change
		ledger.Tracked = append(ledger.Tracked, projection)
		ledger.BranchMap[change] = operator.BranchMapEntry{Branch: change, Repo: repo.Dir}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	h.gh.add(11, oldBranch)
	current := h.gh.add(12, change)
	var reports []PlanDone
	h.env.ReportPlanDone = func(_ context.Context, ev PlanDone) error {
		reports = append(reports, ev)
		return nil
	}

	h.step()
	if len(reports) != 1 || !reflect.DeepEqual(reports[0].PRs, []string{current.URL}) {
		t.Fatalf("reports = %+v, want one report with %s", reports, current.URL)
	}
	if h.run.called("gh pr view "+oldBranch+" ") != 0 {
		t.Fatal("the report queried a PR for the stale branch")
	}
}

func TestPlanDoneGroupExtendedBeforeRetryReportsLaterCompletion(t *testing.T) {
	h := newHarness(t)
	repo := newRepo(t, "repo")
	firstAt := h.clock.UTC().Format(time.RFC3339)
	st := newEngineState()
	st.Migrated = true
	st.Queue = []engineItem{{
		ID: "a", Group: "auth", Repo: repo.Dir, DoneAt: &firstAt, PRTracked: prTrackedClosed,
	}}
	if err := writeEngineFile(h.env.StatePath, st); err != nil {
		t.Fatal(err)
	}
	var attempts []PlanDone
	fail := errors.New("event store unavailable")
	h.env.ReportPlanDone = func(_ context.Context, ev PlanDone) error {
		attempts = append(attempts, ev)
		if len(attempts) == 1 {
			return fail
		}
		return nil
	}

	if res, err := Step(context.Background(), h.env); !errors.Is(err, fail) || hasAction(res, ActPlanDone, "auth") {
		t.Fatalf("first pass = %+v, %v, want a failed report", res, err)
	}
	if len(attempts) != 1 || attempts[0].Items != 1 {
		t.Fatalf("first completion = %+v", attempts)
	}

	h.queueGroup("auth", Entry{ID: "b", Repo: repo.Dir, Task: "Extend auth"})
	h.livePanes()
	h.step()
	st, err := loadEngineFile(h.env.StatePath)
	if err != nil || st.PlanDone["auth"] != "" || len(attempts) != 1 {
		t.Fatalf("pending group republished: engine=%+v, attempts=%+v, error=%v", st, attempts, err)
	}

	h.clock = h.clock.Add(time.Minute)
	later := h.clock.UTC().Format(time.RFC3339)
	if err := newEngine(h.env).patch("b", func(it *operator.TrackedItem) { it.DoneAt = &later }); err != nil {
		t.Fatal(err)
	}
	res := h.step()
	wantID := fmt.Sprintf("plan-done:auth:%d", h.clock.Unix())
	if len(attempts) != 2 || attempts[1].ID != wantID || attempts[1].ID == attempts[0].ID ||
		attempts[1].Items != 2 || !hasAction(res, ActPlanDone, "auth") {
		t.Fatalf("extended group's completion: attempts=%+v, actions=%+v, want %s for two items", attempts, res.Actions, wantID)
	}
	if res := h.step(); len(attempts) != 2 || hasAction(res, ActPlanDone, "auth") {
		t.Fatalf("extended group reported again: attempts=%+v, actions=%+v", attempts, res.Actions)
	}
}
