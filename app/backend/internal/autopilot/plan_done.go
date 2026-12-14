package autopilot

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"time"

	"hexokit/internal/operator"
)

// PlanDone reports a durable queue group completion.
type PlanDone struct {
	ID    string
	Group string
	Items int
	PRs   []string
}

// reportCompletedPlans runs under the pass lock after the executors. The
// fresh file excludes any completion whose guarded write did not reach disk.
func (e *engine) reportCompletedPlans(ctx context.Context) error {
	if e.env.ReportPlanDone == nil {
		return nil
	}
	st, err := loadEngineFile(e.env.StatePath)
	if err != nil {
		return err
	}
	groups := make(map[string][]engineItem)
	var order []string
	for _, item := range st.Queue {
		if item.Group == "" {
			continue
		}
		if _, exists := groups[item.Group]; !exists {
			order = append(order, item.Group)
		}
		groups[item.Group] = append(groups[item.Group], item)
	}

	reported := make(map[string]string, len(st.PlanDone))
	for group, at := range st.PlanDone {
		if len(groups[group]) > 0 {
			reported[group] = at
		}
	}
	var reportErr error
	var view *operator.State
	for _, group := range order {
		items := groups[group]
		at, newest := planCompletion(items)
		if at == "" || at == reported[group] {
			continue
		}
		if view == nil {
			ledger, err := operator.Load(e.env.StatePath)
			if err != nil {
				return fmt.Errorf("load the operator ledger for plan-done: %w", err)
			}
			view, _ = st.view(ledger)
		}
		ev := PlanDone{
			ID:    fmt.Sprintf("plan-done:%s:%d", group, newest.Unix()),
			Group: group,
			Items: len(items),
			PRs:   e.planPRs(ctx, view, items),
		}
		if err := e.env.ReportPlanDone(ctx, ev); err != nil {
			reportErr = errors.Join(reportErr, fmt.Errorf("report plan-done for %q: %w", group, err))
			continue
		}
		e.act(ActPlanDone, group, fmt.Sprintf("%d items", len(items)))
		reported[group] = at
	}
	if maps.Equal(st.PlanDone, reported) {
		return reportErr
	}
	// A retry after this write fails publishes the same ID. The events
	// file deduplicates it before acknowledging the retry.
	err = e.mutateEngine(func(current *engineState) error {
		current.PlanDone = reported
		return nil
	})
	if err != nil {
		reportErr = errors.Join(reportErr, fmt.Errorf("record reported plans: %w", err))
	}
	return reportErr
}

func planCompletion(items []engineItem) (string, time.Time) {
	var at string
	var newest time.Time
	for _, item := range items {
		if item.DoneAt == nil || item.Paused || item.Skipped {
			return "", time.Time{}
		}
		parsed, err := time.Parse(time.RFC3339, *item.DoneAt)
		if err != nil {
			return "", time.Time{}
		}
		if at == "" || newest.Before(parsed) {
			at, newest = *item.DoneAt, parsed
		}
	}
	return at, newest
}

func (e *engine) planPRs(ctx context.Context, view *operator.State, items []engineItem) []string {
	urls := []string{}
	for _, item := range items {
		i := operator.IndexOf(view.Tracked, item.ID)
		if i < 0 {
			continue
		}
		it := view.Tracked[i]
		repo, branch := cleanRepo(operator.ScopeString(it.Scope, "repo")), itemBranch(view, it)
		if repo == "" || branch == "" {
			continue
		}
		pr, err := e.viewPR(ctx, repo, branch, "url,headRefName")
		if err == nil && pr.HeadRefName == branch && pr.URL != "" {
			urls = append(urls, pr.URL)
		}
	}
	return urls
}
