package operator

import (
	"strings"
	"time"
)

// run_end.go — the run wrapper's post-run ledger write. A clean run answers
// the instructions its brief showed and updates each briefed item's quiet
// streak; both land in one Mutate, so Check and the track verbs (which write
// through Mutate too) never interleave with a half-applied end state.

// RunItemResult is one judgment-set item as the finished run saw it.
type RunItemResult struct {
	ID string
	// Kinds is the distinct reason kinds the item carried into the run.
	Kinds []string
	// Active reports that the run acted on the item outside the ledger (a
	// self-logged notify or autopilot call). A `by: run` note the run wrote is
	// detected here, under the lock.
	Active bool
}

// RecordRunEnd applies a clean run's end state to the listed items of the
// ledger at statePath: answered_note_at advances to the newest instruction at
// or before startedAt (never backwards), and the quiet streak either clears
// (the run acted on the item) or counts the item's reason kinds. An item
// removed since the run began is skipped. startedAt is the run record's
// started_at; an unparseable one writes nothing.
func RecordRunEnd(statePath, startedAt string, results []RunItemResult) error {
	start, err := time.Parse(time.RFC3339, startedAt)
	if err != nil {
		return nil
	}
	return Mutate(statePath, func(st *State) error {
		changed := false
		for _, res := range results {
			idx := indexOf(st.Tracked, res.ID)
			if idx < 0 {
				continue
			}
			it := &st.Tracked[idx]
			if answerInstruction(it, start) {
				changed = true
			}
			if updateQuiet(it, res, start, startedAt) {
				changed = true
			}
		}
		if !changed {
			return errNoWrite
		}
		return nil
	})
}

// answerInstruction moves AnsweredNoteAt to the newest instruction written at
// or before start that no earlier run note answered. An instruction written
// during the run is newer than start and stays pending.
func answerInstruction(it *TrackedItem, start time.Time) bool {
	var shown []Note
	for _, n := range it.Notes {
		if t, err := time.Parse(time.RFC3339, n.At); err == nil && !t.After(start) {
			shown = append(shown, n)
		}
	}
	at, ok := PendingInstruction(shown)
	if !ok || at == it.AnsweredNoteAt {
		return false
	}
	if answered, err := time.Parse(time.RFC3339, it.AnsweredNoteAt); err == nil {
		if t, _ := time.Parse(time.RFC3339, at); !t.After(answered) {
			return false
		}
	}
	it.AnsweredNoteAt = at
	return true
}

// updateQuiet clears the streak when the run acted on the item, else counts
// one quiet run for each distinct reason kind the item carried.
func updateQuiet(it *TrackedItem, res RunItemResult, start time.Time, startedAt string) bool {
	if res.Active || runNotedItem(it, start) {
		if it.Quiet == nil {
			return false
		}
		it.Quiet = nil
		return true
	}
	if len(res.Kinds) == 0 {
		return false
	}
	q := it.Quiet
	if q == nil || QuietReset(*it) {
		q = &QuietStreak{Kinds: map[string]int{}}
	}
	if q.Kinds == nil {
		q.Kinds = map[string]int{}
	}
	for _, kind := range res.Kinds {
		q.Kinds[kind]++
	}
	q.Keys = append([]string(nil), it.Reported...)
	q.At = startedAt
	it.Quiet = q
	return true
}

// runNotedItem reports a `by: run` note written during the run (at or after
// start) that is not a failure note.
func runNotedItem(it *TrackedItem, start time.Time) bool {
	for _, n := range it.Notes {
		if n.By != ByRun || strings.HasPrefix(n.Text, FailureNotePrefix) {
			continue
		}
		if t, err := time.Parse(time.RFC3339, n.At); err == nil && !t.Before(start) {
			return true
		}
	}
	return false
}

// QuietReset reports that something new has reached the item since its last
// quiet run, so its streak no longer applies: a Reported condition key the
// streak did not have, or a user/chat note newer than the streak's At. An
// item with no streak has nothing to reset.
func QuietReset(it TrackedItem) bool {
	q := it.Quiet
	if q == nil {
		return false
	}
	had := make(map[string]bool, len(q.Keys))
	for _, k := range q.Keys {
		had[k] = true
	}
	for _, k := range it.Reported {
		if !had[k] {
			return true
		}
	}
	at, err := time.Parse(time.RFC3339, q.At)
	if err != nil {
		return true
	}
	for _, n := range it.Notes {
		if n.By != ByUser && n.By != ByChat {
			continue
		}
		if t, err := time.Parse(time.RFC3339, n.At); err == nil && t.After(at) {
			return true
		}
	}
	return false
}
