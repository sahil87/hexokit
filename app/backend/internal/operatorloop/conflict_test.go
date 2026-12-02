package operatorloop

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"rk/internal/autopilot"
	"rk/internal/cron"
	"rk/internal/ghprobe"
	"rk/internal/operator"
	"rk/internal/testutil"
	"rk/internal/tmux"
)

const conflictPR = "pr-41"

func TestLadderPRConflictReachesJudgment(t *testing.T) {
	probePath := filepath.Join(t.TempDir(), "probe.json")
	installConflictProbe(t, probePath)
	server := isolatedTmux(t)
	ctx := context.Background()
	statePath, err := statePathFn(ctx, server)
	if err != nil {
		t.Fatal(err)
	}
	projectShippedLadderPR(t, server, statePath)

	setConflictProbe(t, statePath, probePath, "MERGEABLE", "BLOCKED")
	if _, err := operator.Check(ctx, server, operator.CheckOptions{}); err != nil {
		t.Fatal(err)
	}
	if got := loadConflictPR(t, statePath).Last["mergeable"]; got != "MERGEABLE" {
		t.Fatalf("baseline mergeable = %v", got)
	}

	fire := fire()
	fire.Server = server
	runID := runA
	useConflictTestLauncher(t, &runID)
	dir, err := Dir(ctx, server)
	if err != nil {
		t.Fatal(err)
	}

	setConflictProbe(t, statePath, probePath, "CONFLICTING", "BLOCKED")
	conflict := runConflictFire(t, fire, dir, runID)
	want := []ChangeRecord{{ID: conflictPR, Reasons: []string{"changed mergeable"}}}
	if !reflect.DeepEqual(conflict.Judgment, want) || conflict.Outcome != "conflict seen" {
		t.Fatalf("conflict judgment = %+v, outcome = %q", conflict.Judgment, conflict.Outcome)
	}

	runID = runB
	setConflictProbe(t, statePath, probePath, "UNKNOWN", "UNKNOWN")
	if got := Run(ctx, fire); got.Status != cron.OutcomeNoChange || got.Held || got.Fire != runID {
		t.Fatalf("unknown reading = %+v, want no change", got)
	}
	pr := loadConflictPR(t, statePath)
	if pr.Unchanged != 1 || pr.Last["mergeable"] != "CONFLICTING" || pr.Last["mergeStateStatus"] != "BLOCKED" {
		t.Fatalf("after UNKNOWN: unchanged = %d, last = %+v", pr.Unchanged, pr.Last)
	}
	path, _ := RecordPath(dir, runID)
	if exists(t, path) {
		t.Fatal("UNKNOWN reading created a run record")
	}

	runID = runC
	setConflictProbe(t, statePath, probePath, "MERGEABLE", "BLOCKED")
	mechanical := runConflictFire(t, fire, dir, runID)
	if len(mechanical.Judgment) != 0 || mechanical.Outcome != "mechanical · 0 actions" {
		t.Fatalf("non-actionable transition: %+v", mechanical)
	}
	assertRecordedMergeabilityChange(t, dir, mechanical)
}

func installConflictProbe(t *testing.T, probePath string) {
	t.Helper()
	t.Setenv("RK_TEST_PR_PROBE_FILE", probePath)
	ghprobe.Reset()
	t.Cleanup(ghprobe.Reset)
	testutil.StubOnPath(t, "gh", `#!/bin/sh
case "$*" in
  "auth status") exit 0 ;;
  "pr list --head a-branch --state all --json number,url,state,headRefName,isCrossRepository,createdAt --limit "*)
    printf '%s\n' '[{"number":41,"url":"https://example.test/pull/41","state":"OPEN","headRefName":"a-branch","isCrossRepository":false,"createdAt":"2026-11-12T09:00:00Z"}]' ;;
  "repo view --json nameWithOwner -q .nameWithOwner") printf '%s\n' owner/name ;;
  "pr view 41 --repo owner/name --json state,mergedAt,mergeable,isDraft,mergeStateStatus")
    cat "$RK_TEST_PR_PROBE_FILE" ;;
  *) printf 'unexpected gh call: %s\n' "$*" >&2; exit 1 ;;
esac
`)
}

func projectShippedLadderPR(t *testing.T, server, statePath string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(statePath), 0o700); err != nil {
		t.Fatal(err)
	}
	enginePath := strings.TrimSuffix(statePath, ".yaml") + ".autopilot.yaml"
	fixture := fmt.Sprintf(`version: 1
migrated: true
queue:
  - id: a
    repo: %q
    branch: a-branch
    merge_mode: cherry-pick-ladder
    depends_on: []
    done_at: "2026-11-12T10:00:00Z"
`, t.TempDir())
	if err := os.WriteFile(enginePath, []byte(fixture), 0o600); err != nil {
		t.Fatal(err)
	}
	env := autopilot.Env{Server: server, StatePath: statePath, Run: autopilot.ExecRunner{}, Panes: helperPanes{server: server}}
	pass, err := autopilot.Step(context.Background(), env)
	if err != nil || len(pass.Actions) != 1 || pass.Actions[0].Kind != autopilot.ActPRTracked || len(pass.Escalations) != 0 {
		t.Fatalf("projection pass = %+v, err = %v", pass, err)
	}
	pr := loadConflictPR(t, statePath)
	if pr.Then == nil || !strings.HasPrefix(*pr.Then, "watch: ") || operator.ScopeString(pr.Scope, operator.ScopeSourceItem) != "a" {
		t.Fatalf("projected PR = %+v", pr)
	}
}

func loadConflictPR(t *testing.T, statePath string) operator.TrackedItem {
	t.Helper()
	st, err := operator.Load(statePath)
	if err != nil {
		t.Fatal(err)
	}
	idx := operator.IndexOf(st.Tracked, conflictPR)
	if idx == -1 {
		t.Fatal("ladder PR was not projected")
	}
	return st.Tracked[idx]
}

func setConflictProbe(t *testing.T, statePath, probePath, mergeable, mergeStateStatus string) {
	t.Helper()
	output := fmt.Sprintf(`{"state":"OPEN","mergedAt":null,"mergeable":%q,"isDraft":false,"mergeStateStatus":%q}`, mergeable, mergeStateStatus)
	if err := os.WriteFile(probePath, []byte(output), 0o600); err != nil {
		t.Fatal(err)
	}
	// Make the probe due without waiting for its five-minute cadence.
	if err := operator.Mutate(statePath, func(st *operator.State) error {
		st.Tracked[operator.IndexOf(st.Tracked, conflictPR)].CheckedAt = nil
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func useConflictTestLauncher(t *testing.T, runID *string) {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	savedSelf, savedResolve, savedID := selfPathFn, resolveLauncherFn, newRunIDFn
	t.Cleanup(func() { selfPathFn, resolveLauncherFn, newRunIDFn = savedSelf, savedResolve, savedID })
	selfPathFn = func() (string, error) { return self, nil }
	resolveLauncherFn = func(context.Context, string, string, string) string { return "echo 'outcome: conflict seen'" }
	newRunIDFn = func() (string, error) { return *runID, nil }
}

func runConflictFire(t *testing.T, fire cron.Fire, dir, runID string) Record {
	t.Helper()
	ctx := context.Background()
	if got := Run(ctx, fire); !got.Held {
		t.Fatalf("fire = %+v, want a launched run", got)
	}
	path, err := RecordPath(dir, runID)
	if err != nil {
		t.Fatal(err)
	}
	var rec Record
	waitFor(t, "the run record and window to finish", 10*time.Second, func() bool {
		var err error
		rec, err = ReadRecord(path)
		if err != nil || !rec.Ended() {
			return false
		}
		windows, err := tmux.ListOperatorRunWindows(ctx, fire.Server)
		return err == nil && len(windows) == 0
	})
	return rec
}

func assertRecordedMergeabilityChange(t *testing.T, dir string, run Record) {
	t.Helper()
	want := operator.FieldChange{From: "CONFLICTING", To: "MERGEABLE"}
	path, _ := CheckRecordPath(dir, run.ID)
	check, err := ReadCheckRecord(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(run.Changes) != 1 || run.Changes[0].Fields["mergeable"] != want ||
		len(check.Changes) != 1 || check.Changes[0].Fields["mergeable"] != want {
		t.Fatalf("non-actionable transition missing from run or check: run=%+v check=%+v", run.Changes, check.Changes)
	}
}
