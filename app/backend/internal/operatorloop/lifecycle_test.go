package operatorloop

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"hexokit/internal/operator"
)

// lifecycle_test.go — the wrapper's end-of-run ledger writes (answered
// instructions, quiet streak) and their effect on the next fires' judgment sets.

const (
	// The rig's clock (loop_test.go) is the run's started_at.
	lifeBefore = "2026-11-12T10:00:00Z"
	lifeDuring = "2026-11-12T10:20:00Z"
)

// seedItem stores a note-kind item with explicit notes (the operator package's
// own clock would stamp real time) and applies mutate.
func (r *rig) seedItem(id string, notes []operator.Note, mutate func(*operator.TrackedItem)) {
	r.t.Helper()
	r.addNoteItem(id)
	err := operator.Mutate(r.statePath, func(st *operator.State) error {
		for i := range st.Tracked {
			if st.Tracked[i].ID == id {
				st.Tracked[i].Notes = notes
				if mutate != nil {
					mutate(&st.Tracked[i])
				}
			}
		}
		return nil
	})
	if err != nil {
		r.t.Fatal(err)
	}
}

func (r *rig) item(id string) operator.TrackedItem {
	r.t.Helper()
	st, err := operator.Load(r.statePath)
	if err != nil {
		r.t.Fatal(err)
	}
	for _, it := range st.Tracked {
		if it.ID == id {
			return it
		}
	}
	r.t.Fatalf("no item %s", id)
	return operator.TrackedItem{}
}

func userAt(at string) []operator.Note {
	return []operator.Note{{At: at, By: operator.ByUser, Text: "standing instruction"}}
}

// lifecycleExec runs the wrapper for a fire carrying changes, with a launcher
// script, and returns the result and the record.
func lifecycleExec(t *testing.T, r *rig, changes []ChangeRecord, script string) (ExecResult, Record, string) {
	t.Helper()
	var ids []string
	for _, c := range changes {
		ids = append(ids, c.ID)
	}
	if logPath, err := LogPath(r.runsDir(), runA); err == nil {
		_ = os.Remove(logPath) // a fresh run id would have a fresh log
	}
	recPath := r.writeRun(Record{ID: runA, Server: testServer, Entry: "lp01", FiredAt: "2026-11-12T10:15:00Z",
		Changed: ids, Changes: changes, Window: "run-aaaa"})
	var stdout, stderr bytes.Buffer
	res, err := Exec(context.Background(), ExecOptions{
		Server: testServer, RunID: runA, Argv: []string{"sh", "-c", script}, Stdout: &stdout, Stderr: &stderr,
		Pass: func(context.Context) (*PassRecord, error) { return &PassRecord{Escalations: []string{}}, nil },
	})
	if err != nil {
		t.Fatal(err)
	}
	rec, err := ReadRecord(recPath)
	if err != nil {
		t.Fatal(err)
	}
	return res, rec, stdout.String()
}

const cleanScript = `cat >/dev/null; echo 'outcome: nothing to do'`

func TestExecCleanRunAnswersTheInstructionsItWasShown(t *testing.T) {
	r := newRig(t)
	r.seedItem("a", userAt(lifeBefore), nil)
	// b's instruction was already answered by a run note, so b is not in the set.
	r.seedItem("b", append(userAt("2026-11-12T09:00:00Z"), operator.Note{At: lifeBefore, By: operator.ByRun, Text: "handled"}), nil)
	res, rec, _ := lifecycleExec(t, r, []ChangeRecord{{ID: "a", Reasons: []string{"agent_aged waiting 1h"}}}, cleanScript)
	if res.Failed {
		t.Fatalf("result = %+v", res)
	}
	if got := r.item("a").AnsweredNoteAt; got != lifeBefore {
		t.Errorf("a.answered_note_at = %q, want %q", got, lifeBefore)
	}
	if got := r.item("b").AnsweredNoteAt; got != "" {
		t.Errorf("b was not in the judgment set but got answered_note_at %q", got)
	}
	if len(rec.Judgment) != 1 || rec.Judgment[0].ID != "a" || len(rec.Judgment[0].Reasons) != 2 {
		t.Errorf("record judgment = %+v, want item a", rec.Judgment)
	}
}

func TestExecFailedRunsAnswerNothing(t *testing.T) {
	for name, script := range map[string]string{
		"non-zero exit":     `cat >/dev/null; echo 'outcome: partial'; exit 1`,
		"no outcome line":   `cat >/dev/null; echo done`,
		"launcher missing":  `exit 127`,
		"killed by a ceil.": `cat >/dev/null; exit 124`,
	} {
		t.Run(name, func(t *testing.T) {
			r := newRig(t)
			r.seedItem("a", userAt(lifeBefore), nil)
			res, rec, _ := lifecycleExec(t, r, []ChangeRecord{{ID: "a", Reasons: []string{"due 5m"}}}, script)
			if !res.Failed {
				t.Fatalf("result = %+v, want a failed run", res)
			}
			it := r.item("a")
			if it.AnsweredNoteAt != "" || it.Quiet != nil {
				t.Errorf("a failed run wrote end state: answered %q quiet %+v", it.AnsweredNoteAt, it.Quiet)
			}
			if rec.Outcome != res.Outcome {
				t.Errorf("recorded outcome %q != result %q", rec.Outcome, res.Outcome)
			}
			// The failure note leaves the instruction pending and still a judgment reason.
			state, _ := operator.Load(r.statePath)
			set, _ := judgmentSet(nil, nil, state, nil, nil)
			if _, ok := reasonsOf(set, "a"); !ok {
				t.Error("the instruction stopped being a judgment reason after a failed run")
			}
		})
	}
}

func TestExecInstructionWrittenDuringTheRunStaysPending(t *testing.T) {
	r := newRig(t)
	notes := append(userAt(lifeBefore), operator.Note{At: lifeDuring, By: operator.ByChat, Text: "mid-run"})
	r.seedItem("a", notes, nil)
	lifecycleExec(t, r, []ChangeRecord{{ID: "a", Reasons: []string{"due 5m"}}}, cleanScript)
	it := r.item("a")
	if it.AnsweredNoteAt != lifeBefore {
		t.Errorf("answered_note_at = %q, want the newest instruction at or before the start", it.AnsweredNoteAt)
	}
	if at, ok := operator.PendingInstruction(it.Notes); !ok || at != lifeDuring {
		t.Errorf("pending = %q %v, want the mid-run note pending", at, ok)
	}
	state, _ := operator.Load(r.statePath)
	if set, _ := judgmentSet(nil, nil, state, nil, nil); len(set) != 1 {
		t.Errorf("judgment = %+v, want the mid-run note to bring the item back", set)
	}
}

func TestExecNeverMovesAnsweredNoteAtBackwards(t *testing.T) {
	r := newRig(t)
	r.seedItem("a", userAt(lifeBefore), func(it *operator.TrackedItem) { it.AnsweredNoteAt = "2026-11-12T10:10:00Z" })
	lifecycleExec(t, r, []ChangeRecord{{ID: "a", Reasons: []string{"due 5m"}}}, cleanScript)
	if got := r.item("a").AnsweredNoteAt; got != "2026-11-12T10:10:00Z" {
		t.Errorf("answered_note_at = %q, want it unchanged", got)
	}
}

func TestExecMechanicalOnlyEndWritesNothing(t *testing.T) {
	r := newRig(t)
	r.seedItem("a", userAt(lifeBefore), func(it *operator.TrackedItem) {
		it.AnsweredNoteAt = lifeBefore
		it.Quiet = &operator.QuietStreak{Kinds: map[string]int{"due": 2}, At: lifeBefore}
	})
	// The only change is mechanical and every instruction is already answered.
	r.seedItem("b", userAt(lifeBefore), func(it *operator.TrackedItem) { it.AnsweredNoteAt = lifeBefore })
	res, rec, _ := lifecycleExec(t, r, []ChangeRecord{{ID: "b", Reasons: []string{"stage_advance apply→review"}}}, "touch "+filepath.Join(t.TempDir(), "x"))
	if res.Outcome != "mechanical · 0 actions" || rec.Judgment != nil {
		t.Fatalf("result = %+v record judgment = %+v, want a mechanical end", res, rec.Judgment)
	}
	if got := r.item("b").AnsweredNoteAt; got != lifeBefore {
		t.Errorf("answered_note_at = %q", got)
	}
	if q := r.item("a").Quiet; q == nil || q.Kinds["due"] != 2 {
		t.Errorf("a.quiet = %+v, want it untouched", q)
	}
}

func TestExecQuietRunCountsAndActiveRunClears(t *testing.T) {
	r := newRig(t)
	r.seedItem("a", nil, nil)
	change := []ChangeRecord{{ID: "a", Reasons: []string{"agent_aged waiting 1h"}}}
	for want := 1; want <= 2; want++ {
		lifecycleExec(t, r, change, cleanScript)
		if got := r.item("a").Quiet; got == nil || got.Kinds["agent_aged"] != want || got.At != FormatTime(r.now) {
			t.Fatalf("after quiet run %d: quiet = %+v", want, got)
		}
	}

	// A delivered notify naming the item in the run log is activity.
	notify := cleanScript + `; printf "%s\n" "--- rk 2026-11-12T10:16:00Z pid=1 exit=0" "argv: 'rk' 'notify' 'waiting on #1' '--title' 'a'" >> "$RK_OPERATOR_RUN_LOG"`
	lifecycleExec(t, r, change, notify)
	if q := r.item("a").Quiet; q != nil {
		t.Errorf("quiet = %+v after a run that notified, want it cleared", q)
	}

	// A suppressed notify is not activity.
	lifecycleExec(t, r, change, cleanScript)
	suppressed := cleanScript + `; printf "%s\n" "notify suppressed: a (2×)" "--- rk 2026-11-12T10:16:00Z pid=1 exit=0" "argv: 'rk' 'notify' 'waiting on #1' '--title' 'a'" >> "$RK_OPERATOR_RUN_LOG"`
	lifecycleExec(t, r, change, suppressed)
	if q := r.item("a").Quiet; q == nil || q.Kinds["agent_aged"] != 2 {
		t.Errorf("quiet = %+v, want a suppressed notify to count as a quiet run", q)
	}

	// A run note written during the run is activity.
	noted := cleanScript + `; "` + os.Args[0] + `" note "` + r.statePath + `" a "looked at it"`
	lifecycleExec(t, r, change, noted)
	if q := r.item("a").Quiet; q != nil {
		t.Errorf("quiet = %+v after a run that wrote a note, want it cleared", q)
	}
}

func TestExecQuietCountsEachKindOnce(t *testing.T) {
	r := newRig(t)
	r.seedItem("a", nil, nil)
	lifecycleExec(t, r, []ChangeRecord{{ID: "a", Reasons: []string{"due 5m", "due 10m", "stale 2h"}}}, cleanScript)
	q := r.item("a").Quiet
	if q == nil || q.Kinds["due"] != 1 || q.Kinds["stale"] != 1 || len(q.Kinds) != 2 {
		t.Errorf("quiet = %+v, want one count each for due and stale", q)
	}
}

func TestExecRunEndSkipsAnItemRemovedMidRun(t *testing.T) {
	r := newRig(t)
	r.seedItem("a", userAt(lifeBefore), nil)
	// The launcher removes the item while the run is in flight.
	res, _, _ := lifecycleExec(t, r, []ChangeRecord{{ID: "a", Reasons: []string{"due 5m"}}},
		cleanScript+`; rm "`+r.statePath+`"`)
	if res.Failed {
		t.Fatalf("result = %+v: a ledger hiccup must not fail a clean run", res)
	}
}

func TestLauncherEnvCarriesRunIdentity(t *testing.T) {
	env := launcherEnv("", "/logs/run.log", "20261112T101500-aaaa", "dev")
	got := map[string]bool{}
	for _, kv := range env {
		got[kv] = true
	}
	for _, want := range []string{
		RunLogEnv + "=/logs/run.log",
		RunEnv + "=20261112T101500-aaaa",
		ServerEnv + "=dev",
	} {
		if !got[want] {
			t.Errorf("launcher env lacks %s", want)
		}
	}
	for _, kv := range launcherEnv("", "/l", "r", "") {
		if kv == ServerEnv+"=" {
			t.Error("the default server must export its label, not an empty value")
		}
	}
}

func TestExecExportsRunIdentityToTheLauncher(t *testing.T) {
	r := newRig(t)
	r.seedItem("a", nil, nil)
	_, _, stdout := lifecycleExec(t, r, []ChangeRecord{{ID: "a", Reasons: []string{"due 5m"}}},
		`cat >/dev/null; echo "ident $RK_OPERATOR_RUN $RK_OPERATOR_SERVER"; echo 'outcome: ok'`)
	if want := "ident " + runA + " " + testServer; !strings.Contains(stdout, want) {
		t.Errorf("launcher stdout = %q, want %q", stdout, want)
	}
}

// A ledger with five standing plan instructions and no run note answering
// them used to put all five in every run. Replayed through successive fires — each with an
// unrelated change on a sixth item — each instruction reaches at most one run.
func TestReplayStandingInstructionsReachAtMostOneRun(t *testing.T) {
	r := newRig(t)
	raw, err := os.ReadFile("testdata/gig_standing_instructions.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(r.statePath), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(r.statePath, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	plans := []string{"plan-api", "plan-auth", "plan-billing", "plan-search", "plan-ui"}
	runsWithNote := map[string]int{}
	ranFires, suppressedFires := 0, 0
	const fires = 8
	for fire := 0; fire < fires; fire++ {
		state, err := operator.Load(r.statePath)
		if err != nil {
			t.Fatal(err)
		}
		set, suppressed := judgmentSet([]ChangeRecord{{ID: "gig-pane", Reasons: []string{"due 5m"}}}, nil, state, nil, nil)
		suppressedFires += len(suppressed)
		if len(set) == 0 {
			continue
		}
		ranFires++
		results := make([]operator.RunItemResult, 0, len(set))
		for _, item := range set {
			for _, reason := range item.Reasons {
				if reasonKind(reason) == "new" {
					runsWithNote[item.ID]++
				}
			}
			results = append(results, operator.RunItemResult{ID: item.ID, Kinds: distinctKinds(item.Reasons)})
		}
		started := time.Date(2026, 11, 21, 9, 0, 0, 0, time.UTC).Add(time.Duration(fire) * 30 * time.Minute)
		if err := operator.RecordRunEnd(r.statePath, FormatTime(started), results); err != nil {
			t.Fatal(err)
		}
	}
	for _, id := range plans {
		if n := runsWithNote[id]; n > 1 {
			t.Errorf("%s carried its note reason in %d runs, want at most 1", id, n)
		}
	}
	// The sixth item's repeating `due` goes quiet after three quiet runs.
	if ranFires != 3 || suppressedFires != fires-3 {
		t.Errorf("fires that ran = %d, suppressed reasons = %d; want 3 runs then suppression", ranFires, suppressedFires)
	}
	if runsWithNote[plans[0]] != 1 {
		t.Errorf("the first fire must still show each instruction once, got %v", runsWithNote)
	}
}
