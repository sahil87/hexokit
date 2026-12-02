package operatorloop

import (
	"strings"
	"time"

	"rk/internal/operator"
)

// quietSuppressAfter is the consecutive quiet runs after which a reason kind
// stops being judgment for an item until something new reaches it.
const quietSuppressAfter = 3

// judgmentSet is the pure selection of items that need a model run after the
// mechanical pass. Input order is preserved and each id appears once. A
// reason whose kind has gone quiet on its item is dropped and returned as a
// Suppression instead; an item left with no reason is absent from the set.
func judgmentSet(changes []ChangeRecord, pass *PassRecord, state *operator.State, engineOwned map[string]bool) ([]operator.ChangedItem, []Suppression) {
	var out []operator.ChangedItem
	var suppressed []Suppression
	pos := map[string]int{}
	add := func(id, reason string) {
		if id == "" {
			return
		}
		i, ok := pos[id]
		if !ok {
			i = len(out)
			pos[id] = i
			out = append(out, operator.ChangedItem{ID: id})
		}
		if reason != "" {
			out[i].Reasons = append(out[i].Reasons, reason)
		}
	}
	items := map[string]operator.TrackedItem{}
	if state != nil {
		for _, it := range state.Tracked {
			items[it.ID] = it
		}
	}
	for _, change := range changes {
		for _, reason := range change.Reasons {
			item, owned := items[change.ID], engineOwned[change.ID]
			if !reasonNeedsJudgment(reason, item, owned) {
				continue
			}
			if quiet, ok := quietSuppressed(reason, item, owned); ok {
				suppressed = append(suppressed, Suppression{ID: change.ID, Kind: reasonKind(reason), Reason: reason, Quiet: quiet})
				continue
			}
			add(change.ID, reason)
		}
	}
	// Pass escalations are never quiet-suppressed: the engine escalates a row
	// once, so each one is already a new fact handed to the user.
	if pass != nil {
		for _, id := range pass.Escalations {
			add(id, "mechanical pass escalation")
		}
	}
	if state != nil {
		for _, it := range state.Tracked {
			at, pending := operator.PendingInstruction(it.Notes)
			if pending && newerThanAnswered(at, it.AnsweredNoteAt) && !hasReasonKind(out, pos, it.ID, operator.DeltaNote) {
				add(it.ID, pendingNoteReason)
			}
		}
	}
	return out, suppressed
}

// pendingNoteReason covers an instruction newer than the last one a clean run
// answered whose `note` condition an earlier fire already reported, so this
// run's change records do not carry it. An answered instruction stays in the
// brief's notes; it is just no longer a reason to run.
const pendingNoteReason = "new user or chat note"

// newerThanAnswered reports that the instruction at is strictly newer than the
// answered_note_at; an empty or unparseable answered_note_at answers nothing.
func newerThanAnswered(at, answered string) bool {
	answeredAt, err := time.Parse(time.RFC3339, answered)
	if err != nil {
		return true
	}
	t, err := time.Parse(time.RFC3339, at)
	return err != nil || t.After(answeredAt)
}

// quietSuppressed reports whether the reason's kind has gone quiet on the item
// — its streak reached quietSuppressAfter and nothing new has arrived — and
// the streak count. The reasons the user must see are never suppressed.
func quietSuppressed(reason string, item operator.TrackedItem, owned bool) (int, bool) {
	q := item.Quiet
	if q == nil || neverSuppressed(reason, item, owned) {
		return 0, false
	}
	count := q.Kinds[reasonKind(reason)]
	if count < quietSuppressAfter || operator.QuietReset(item) {
		return 0, false
	}
	return count, true
}

// neverSuppressed is the set of reasons a quiet streak cannot drop: a failed
// run, a prompt itself (not its reminders), a finished PR, and a pane or
// agent that died under an item the engine does not own.
func neverSuppressed(reason string, item operator.TrackedItem, owned bool) bool {
	switch reasonKind(reason) {
	case operator.DeltaFailed:
		return true
	case operator.DeltaAgentState:
		return strings.HasSuffix(reason, "→waiting")
	case operator.DeltaDone:
		return item.Kind == operator.KindGitHubPR
	case operator.DeltaPaneDeath, operator.DeltaAgentExited:
		return !owned
	}
	return false
}

// hasReasonKind reports whether the item already carries a reason of the kind.
func hasReasonKind(out []operator.ChangedItem, pos map[string]int, id, kind string) bool {
	i, ok := pos[id]
	if !ok {
		return false
	}
	for _, reason := range out[i].Reasons {
		if reasonKind(reason) == kind {
			return true
		}
	}
	return false
}

// reasonKind is the delta kind a rendered reason (`<kind>[ <detail>]`) opens with.
func reasonKind(reason string) string {
	if fields := strings.Fields(reason); len(fields) > 0 {
		return fields[0]
	}
	return reason
}

func reasonNeedsJudgment(reason string, item operator.TrackedItem, owned bool) bool {
	switch reasonKind(reason) {
	case operator.DeltaAgentState:
		return strings.HasSuffix(reason, "→waiting") || strings.HasSuffix(reason, "→idle")
	case operator.DeltaAgentAged, operator.DeltaDue, operator.DeltaStale, operator.DeltaPaused, operator.DeltaUnknownDep, operator.DeltaNote, operator.DeltaFailed:
		return true
	case operator.DeltaChanged:
		return item.Kind == operator.KindGitHubPR
	case operator.DeltaDone:
		return item.Kind == operator.KindGitHubPR || (item.Then != nil && strings.TrimSpace(*item.Then) != "")
	case operator.DeltaPaneDeath, operator.DeltaPaneMismatch, operator.DeltaAgentExited:
		return !owned
	}
	return false
}
