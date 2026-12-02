package operator

import (
	"os"
	"reflect"
	"strings"
	"testing"
	"time"
)

const (
	runEndStart = "2026-12-02T10:00:00Z"
	runEndOld   = "2026-12-02T09:00:00Z"
	runEndMid   = "2026-12-02T10:05:00Z"
)

func runEndEnv(t *testing.T, items ...TrackedItem) *checkEnv {
	t.Helper()
	e := newCheckEnv(t)
	e.seed(items...)
	return e
}

func noteItem(id string, notes ...Note) TrackedItem {
	it := baseItem(id, KindNote, probeNone)
	it.Notes = notes
	return it
}

func userNote(at string) Note { return Note{At: at, By: ByUser, Text: "plan"} }

// The wrapper-written fields survive Check's rewrite and a track note.
func TestWrapperFieldsSurviveCheckAndAddNote(t *testing.T) {
	it := noteItem("a", userNote(runEndOld))
	it.AnsweredNoteAt = runEndOld
	it.Quiet = &QuietStreak{Kinds: map[string]int{"agent_aged": 2}, Keys: []string{"agent:waiting"}, At: runEndStart}
	e := runEndEnv(t, it)

	e.run()
	if err := AddNote(e.path, "a", ByChat, "later"); err != nil {
		t.Fatal(err)
	}
	got := e.item("a")
	if got.AnsweredNoteAt != runEndOld {
		t.Errorf("answered_note_at = %q, want %q", got.AnsweredNoteAt, runEndOld)
	}
	if !reflect.DeepEqual(got.Quiet, it.Quiet) {
		t.Errorf("quiet = %+v, want %+v", got.Quiet, it.Quiet)
	}
}

func TestTrackedItemYAMLOrderPlacesWrapperFieldsAfterReported(t *testing.T) {
	it := noteItem("a")
	it.Reported = []string{"done"}
	it.AnsweredNoteAt = runEndOld
	it.Quiet = &QuietStreak{Kinds: map[string]int{"due": 1}, At: runEndStart}
	e := runEndEnv(t, it)
	data, err := os.ReadFile(e.path)
	if err != nil {
		t.Fatal(err)
	}
	raw := string(data)
	rep, ans, quiet, checked := strings.Index(raw, "reported:"), strings.Index(raw, "answered_note_at:"), strings.Index(raw, "quiet:"), strings.Index(raw, "checked_at:")
	if !(rep >= 0 && rep < ans && ans < quiet && quiet < checked) {
		t.Errorf("key order wrong (reported %d answered %d quiet %d checked_at %d):\n%s", rep, ans, quiet, checked, raw)
	}
}

func TestRecordRunEnd_AnswersInstructionsAtOrBeforeStart(t *testing.T) {
	e := runEndEnv(t, noteItem("a", userNote(runEndOld)), noteItem("untouched", userNote(runEndOld)))
	if err := RecordRunEnd(e.path, runEndStart, []RunItemResult{{ID: "a", Kinds: []string{"note"}}}); err != nil {
		t.Fatal(err)
	}
	if got := e.item("a").AnsweredNoteAt; got != runEndOld {
		t.Errorf("a.answered_note_at = %q, want %q", got, runEndOld)
	}
	if got := e.item("untouched").AnsweredNoteAt; got != "" {
		t.Errorf("an item outside the judgment set was answered: %q", got)
	}
}

func TestRecordRunEnd_InstructionWrittenDuringTheRunStaysPending(t *testing.T) {
	e := runEndEnv(t, noteItem("a", userNote(runEndOld), Note{At: runEndMid, By: ByChat, Text: "during"}))
	if err := RecordRunEnd(e.path, runEndStart, []RunItemResult{{ID: "a", Kinds: []string{"note"}}}); err != nil {
		t.Fatal(err)
	}
	if got := e.item("a").AnsweredNoteAt; got != runEndOld {
		t.Errorf("answered_note_at = %q, want the newest instruction at or before start (%s)", got, runEndOld)
	}
	if at, ok := PendingInstruction(e.item("a").Notes); !ok || at != runEndMid {
		t.Errorf("pending = %q %v, want the mid-run note still pending", at, ok)
	}

	only := runEndEnv(t, noteItem("b", Note{At: runEndMid, By: ByChat, Text: "during"}))
	if err := RecordRunEnd(only.path, runEndStart, []RunItemResult{{ID: "b", Kinds: []string{"note"}}}); err != nil {
		t.Fatal(err)
	}
	if got := only.item("b").AnsweredNoteAt; got != "" {
		t.Errorf("answered_note_at = %q, want none for a note written after start", got)
	}
}

func TestRecordRunEnd_NeverMovesAnsweredBackwards(t *testing.T) {
	it := noteItem("a", userNote(runEndOld))
	it.AnsweredNoteAt = "2026-12-02T09:30:00Z"
	e := runEndEnv(t, it)
	if err := RecordRunEnd(e.path, runEndStart, []RunItemResult{{ID: "a", Kinds: []string{"note"}}}); err != nil {
		t.Fatal(err)
	}
	if got := e.item("a").AnsweredNoteAt; got != "2026-12-02T09:30:00Z" {
		t.Errorf("answered_note_at moved to %q", got)
	}
}

func TestRecordRunEnd_AnsweredSkipsRunNoteClearedAndMissingItems(t *testing.T) {
	cleared := noteItem("done", userNote(runEndOld), Note{At: "2026-12-02T09:10:00Z", By: ByRun, Text: "handled"})
	e := runEndEnv(t, cleared)
	if err := RecordRunEnd(e.path, runEndStart, []RunItemResult{{ID: "done"}, {ID: "removed", Kinds: []string{"due"}}}); err != nil {
		t.Fatal(err)
	}
	if got := e.item("done").AnsweredNoteAt; got != "" {
		t.Errorf("an instruction a run note already answered set answered_note_at %q", got)
	}
	if err := RecordRunEnd(e.path, "not a time", []RunItemResult{{ID: "done", Kinds: []string{"due"}}}); err != nil {
		t.Fatalf("unparseable started_at = %v, want a silent no-op", err)
	}
	if e.item("done").Quiet != nil {
		t.Error("an unparseable started_at wrote a streak")
	}
}

func TestRecordRunEnd_QuietCountsOncePerDistinctKindAndKeepsKeys(t *testing.T) {
	it := noteItem("a")
	it.Reported = []string{"agent:waiting", "agent:waiting:aged:1"}
	e := runEndEnv(t, it)
	res := []RunItemResult{{ID: "a", Kinds: []string{"agent_aged", "due"}}}
	for i := 0; i < 2; i++ {
		if err := RecordRunEnd(e.path, runEndStart, res); err != nil {
			t.Fatal(err)
		}
	}
	q := e.item("a").Quiet
	if q == nil || q.Kinds["agent_aged"] != 2 || q.Kinds["due"] != 2 {
		t.Fatalf("quiet = %+v, want agent_aged and due at 2", q)
	}
	if !reflect.DeepEqual(q.Keys, it.Reported) || q.At != runEndStart {
		t.Errorf("quiet keys/at = %v %q, want the item's Reported and the run's start", q.Keys, q.At)
	}
}

func TestRecordRunEnd_ActiveRunClearsTheStreak(t *testing.T) {
	streak := &QuietStreak{Kinds: map[string]int{"agent_aged": 2}, At: runEndOld}
	cases := []struct {
		name string
		item TrackedItem
		res  RunItemResult
	}{
		{"run note", func() TrackedItem {
			it := noteItem("a", Note{At: runEndMid, By: ByRun, Text: "looked"})
			it.Quiet = streak
			return it
		}(), RunItemResult{ID: "a", Kinds: []string{"agent_aged"}}},
		{"notify or autopilot signal", func() TrackedItem { it := noteItem("a"); it.Quiet = streak; return it }(),
			RunItemResult{ID: "a", Kinds: []string{"agent_aged"}, Active: true}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			e := runEndEnv(t, tc.item)
			if err := RecordRunEnd(e.path, runEndStart, []RunItemResult{tc.res}); err != nil {
				t.Fatal(err)
			}
			if q := e.item("a").Quiet; q != nil {
				t.Errorf("quiet = %+v, want it cleared", q)
			}
		})
	}
}

func TestRecordRunEnd_FailureNoteIsNotActivity(t *testing.T) {
	it := noteItem("a", Note{At: runEndMid, By: ByRun, Text: FailureNotePrefix + "exit 1"})
	e := runEndEnv(t, it)
	if err := RecordRunEnd(e.path, runEndStart, []RunItemResult{{ID: "a", Kinds: []string{"due"}}}); err != nil {
		t.Fatal(err)
	}
	if q := e.item("a").Quiet; q == nil || q.Kinds["due"] != 1 {
		t.Errorf("quiet = %+v, want a failure note not to count as the run acting", q)
	}
}

func TestRecordRunEnd_ResetRuleRestartsTheCount(t *testing.T) {
	t.Run("new key", func(t *testing.T) {
		it := noteItem("a")
		it.Reported = []string{"agent:waiting:aged:3"}
		it.Quiet = &QuietStreak{Kinds: map[string]int{"agent_aged": 3}, Keys: []string{"agent:waiting:aged:2"}, At: runEndOld}
		e := runEndEnv(t, it)
		if err := RecordRunEnd(e.path, runEndStart, []RunItemResult{{ID: "a", Kinds: []string{"agent_aged"}}}); err != nil {
			t.Fatal(err)
		}
		if got := e.item("a").Quiet.Kinds["agent_aged"]; got != 1 {
			t.Errorf("agent_aged = %d, want the count restarted at 1", got)
		}
	})
	t.Run("newer user note", func(t *testing.T) {
		it := noteItem("a", userNote(runEndMid))
		it.Quiet = &QuietStreak{Kinds: map[string]int{"due": 3}, At: runEndOld}
		e := runEndEnv(t, it)
		if err := RecordRunEnd(e.path, "2026-12-02T11:00:00Z", []RunItemResult{{ID: "a", Kinds: []string{"due"}}}); err != nil {
			t.Fatal(err)
		}
		if got := e.item("a").Quiet.Kinds["due"]; got != 1 {
			t.Errorf("due = %d, want the count restarted at 1", got)
		}
	})
	t.Run("no reset", func(t *testing.T) {
		it := noteItem("a")
		it.Reported = []string{"due@x"}
		it.Quiet = &QuietStreak{Kinds: map[string]int{"due": 2}, Keys: []string{"due@x"}, At: runEndOld}
		e := runEndEnv(t, it)
		if err := RecordRunEnd(e.path, runEndStart, []RunItemResult{{ID: "a", Kinds: []string{"due"}}}); err != nil {
			t.Fatal(err)
		}
		if got := e.item("a").Quiet.Kinds["due"]; got != 3 {
			t.Errorf("due = %d, want 3", got)
		}
	})
}

func TestQuietReset(t *testing.T) {
	at := runEndStart
	base := func() TrackedItem {
		it := noteItem("a")
		it.Reported = []string{"k1"}
		it.Quiet = &QuietStreak{Kinds: map[string]int{"due": 3}, Keys: []string{"k1", "k0"}, At: at}
		return it
	}
	if QuietReset(noteItem("none")) {
		t.Error("an item with no streak has nothing to reset")
	}
	if QuietReset(base()) {
		t.Error("a subset of the streak's keys and no newer note is not a reset")
	}
	newKey := base()
	newKey.Reported = append(newKey.Reported, "k2")
	if !QuietReset(newKey) {
		t.Error("a Reported key the streak lacks must reset")
	}
	for _, by := range []string{ByUser, ByChat} {
		noted := base()
		noted.Notes = []Note{{At: time.Date(2026, 12, 2, 10, 0, 1, 0, time.UTC).Format(time.RFC3339), By: by, Text: "x"}}
		if !QuietReset(noted) {
			t.Errorf("a newer %s note must reset", by)
		}
	}
	runNote := base()
	runNote.Notes = []Note{{At: "2026-12-02T10:30:00Z", By: ByRun, Text: "x"}}
	if QuietReset(runNote) {
		t.Error("a run note is not a reset")
	}
}
