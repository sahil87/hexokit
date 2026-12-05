package autopilot

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"testing"
	"time"

	"rk/internal/operator"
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
