package operatorloop

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"hexokit/internal/operator"
)

func TestJudgmentSetReasonKinds(t *testing.T) {
	then := "continue"
	state := &operator.State{Tracked: []operator.TrackedItem{
		{ID: "item", Then: &then},
		{ID: "without-then"},
		{ID: "pr", Kind: operator.KindGitHubPR},
		{ID: "pane", Kind: operator.KindPane},
	}}
	cases := []struct {
		name, reason, id string
		owned, want      bool
	}{
		{"agent waiting", "agent_state active→waiting", "item", false, true},
		{"agent idle", "agent_state active→idle", "item", false, true},
		{"agent active", "agent_state waiting→active", "item", false, false},
		{"agent aged idle", "agent_aged idle 31m", "item", false, true},
		{"agent aged waiting on engine work", "agent_aged waiting 45m", "item", true, true},
		{"due", "due 5m", "item", false, true},
		{"stale", "stale 2h", "item", false, true},
		{"paused", "paused exit 1", "item", false, true},
		{"unknown dep", "unknown_dep dep", "item", false, true},
		{"done with then", "done", "item", false, true},
		{"done without then", "done", "without-then", false, false},
		{"pane death unowned", "pane_death", "item", false, true},
		{"pane death owned", "pane_death", "item", true, false},
		{"pane mismatch owned", "pane_mismatch", "item", true, false},
		{"agent exited owned", "agent_exited", "item", true, false},
		{"stage advance", "stage_advance apply→review", "item", false, false},
		{"review failure", "review_fail review→apply", "item", false, false},
		{"unanswered note", "note 2026-11-20T10:00:00Z", "item", false, true},
		{"unanswered note on engine work", "note 2026-11-20T10:00:00Z", "item", true, true},
		{"PR changed on a non-PR item", "changed state", "item", false, false},
		{"changed on a github-pr item", "changed state", "pr", false, true},
		{"changed on a pane item", "changed state", "pane", false, false},
		{"done on a github-pr item without then", "done", "pr", false, true},
		{"done on a pane item without then", "done", "pane", false, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, _ := judgmentSet([]ChangeRecord{{ID: tc.id, Reasons: []string{tc.reason}}}, nil, state, map[string]bool{tc.id: tc.owned}, nil)
			if (len(got) == 1) != tc.want {
				t.Fatalf("judgment = %+v, want %v", got, tc.want)
			}
		})
	}
}

func TestJudgmentSetPRTransitions(t *testing.T) {
	const prID = "pr-41"
	state := &operator.State{Tracked: []operator.TrackedItem{{ID: prID, Kind: operator.KindGitHubPR}}}
	first := false
	for _, tc := range []struct {
		field    string
		from, to interface{}
		want     bool
	}{
		{"state", "OPEN", "MERGED", true},
		{"state", "CLOSED", "OPEN", true},
		{"isDraft", true, false, true},
		{"isDraft", false, true, true},
		{"mergeable", "MERGEABLE", "CONFLICTING", true},
		{"mergeable", "CONFLICTING", "MERGEABLE", false},
		{"mergeable", "MERGEABLE", "UNKNOWN", false},
		{"mergeStateStatus", "BLOCKED", "DIRTY", true},
		{"mergeStateStatus", "DIRTY", "BLOCKED", false},
		{"mergeStateStatus", "BLOCKED", "CLEAN", true},
		{"mergeStateStatus", "BLOCKED", "UNSTABLE", true},
		{"mergeStateStatus", "BLOCKED", "HAS_HOOKS", true},
		{"mergeStateStatus", "CLEAN", "BLOCKED", true},
		{"mergeStateStatus", "UNSTABLE", "BLOCKED", true},
		{"mergeStateStatus", "HAS_HOOKS", "BLOCKED", true},
		{"mergeStateStatus", "DRAFT", "BLOCKED", false},
		{"mergeStateStatus", "BLOCKED", "DRAFT", false},
		{"mergeStateStatus", "CLEAN", "UNKNOWN", false},
		{"mergedAt", "old", "new", false},
		{"reviewDecision", "REVIEW_REQUIRED", "APPROVED", true},
		{"mergeable", nil, "UNKNOWN", false},
	} {
		t.Run(fmt.Sprintf("%s %v → %v", tc.field, tc.from, tc.to), func(t *testing.T) {
			reason := "changed " + tc.field
			fields := map[string]operator.FieldChange{tc.field: {From: tc.from, To: tc.to}}
			got, suppressed := judgmentSet([]ChangeRecord{{ID: prID, Reasons: []string{reason}, Fields: fields, First: &first}}, nil, state, nil, nil)
			var want []operator.ChangedItem
			if tc.want {
				want = []operator.ChangedItem{{ID: prID, Reasons: []string{reason}}}
			}
			if !reflect.DeepEqual(got, want) || len(suppressed) != 0 {
				t.Fatalf("judgment = %+v, want %+v, suppressed = %+v", got, want, suppressed)
			}
		})
	}
}

func TestJudgmentSetPRLegacyFirstProbe(t *testing.T) {
	const prID = "pr-41"
	state := &operator.State{Tracked: []operator.TrackedItem{{ID: prID, Kind: operator.KindGitHubPR}}}
	var change ChangeRecord
	if err := json.Unmarshal([]byte(`{"id":"pr-41","reasons":["changed mergeable"],"fields":{"mergeable":{"from":null,"to":"MERGEABLE"}}}`), &change); err != nil {
		t.Fatal(err)
	}
	got, _ := judgmentSet([]ChangeRecord{change}, nil, state, nil, nil)
	want := []operator.ChangedItem{{ID: prID, Reasons: []string{"changed mergeable"}}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("judgment = %+v, want %+v", got, want)
	}
}

func TestJudgmentSetPRFieldDataAndQuietStreak(t *testing.T) {
	const prID = "pr-41"
	pr := quietItem(prID, operator.DeltaChanged, 3, nil, nil)
	pr.Kind = operator.KindGitHubPR
	state := &operator.State{Tracked: []operator.TrackedItem{pr}}
	for _, tc := range []struct {
		name, reason string
		fields       map[string]operator.FieldChange
		want         bool
	}{
		{"no field data", "changed mergeable", nil, true},
		{"conflict", "changed mergeable", map[string]operator.FieldChange{"mergeable": {From: "MERGEABLE", To: "CONFLICTING"}}, true},
		{"ordinary change", "changed mergeable", map[string]operator.FieldChange{"mergeable": {From: "UNKNOWN", To: "MERGEABLE"}}, false},
		{"all from null", "changed mergeStateStatus,mergeable", map[string]operator.FieldChange{
			"mergeable": {To: "MERGEABLE"}, "mergeStateStatus": {To: "BLOCKED"},
		}, true},
		{"mixed from null", "changed mergeStateStatus,mergeable", map[string]operator.FieldChange{
			"mergeable": {To: "MERGEABLE"}, "mergeStateStatus": {From: "DRAFT", To: "BLOCKED"},
		}, false},
		{"one actionable field", "changed mergeStateStatus,mergeable", map[string]operator.FieldChange{
			"mergeable": {From: "UNKNOWN", To: "MERGEABLE"}, "mergeStateStatus": {From: "BLOCKED", To: "DIRTY"},
		}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			change := ChangeRecord{ID: prID, Reasons: []string{tc.reason}, Fields: tc.fields}
			got, suppressed := judgmentSet([]ChangeRecord{change}, nil, state, nil, nil)
			if (len(got) == 1) != tc.want || len(suppressed) != 0 {
				t.Fatalf("judgment = %+v, want %t, suppressed = %+v", got, tc.want, suppressed)
			}
		})
	}
}

func TestJudgmentSetPRBehindUsesSourceQueueMode(t *testing.T) {
	const prID, source = "pr-41", "a"
	auto := map[string]operator.QueueEntry{source: {MergeMode: operator.MergeModeMergeAuto}}
	ladder := map[string]operator.QueueEntry{source: {MergeMode: operator.MergeModeCherryPickLadder}}
	for _, tc := range []struct {
		name, sourceID string
		queue          map[string]operator.QueueEntry
		from           interface{}
		first, want    bool
	}{
		{"merge-auto", source, auto, "CLEAN", false, true},
		{"ladder", source, ladder, "CLEAN", false, false},
		{"ladder already observed", source, ladder, nil, false, false},
		{"ladder first probe", source, ladder, nil, true, true},
		{"stacked", source, map[string]operator.QueueEntry{source: {MergeMode: operator.MergeModeStackedPRs}}, "CLEAN", false, false},
		{"missing scope", "", auto, "CLEAN", false, false},
		{"absent source", "removed", auto, "CLEAN", false, false},
		{"no queue", source, nil, "CLEAN", false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			pr := operator.TrackedItem{ID: prID, Kind: operator.KindGitHubPR}
			if tc.sourceID != "" {
				pr.Scope = map[string]interface{}{operator.ScopeSourceItem: tc.sourceID}
			}
			state := &operator.State{Tracked: []operator.TrackedItem{pr}}
			change := ChangeRecord{ID: prID, Reasons: []string{"changed mergeStateStatus"}, First: &tc.first,
				Fields: map[string]operator.FieldChange{"mergeStateStatus": {From: tc.from, To: "BEHIND"}}}
			got, _ := judgmentSet([]ChangeRecord{change}, nil, state, nil, tc.queue)
			if (len(got) == 1) != tc.want {
				t.Fatalf("judgment = %+v, want %t", got, tc.want)
			}
		})
	}
}

// The engine-projected PR item is an ordinary github-pr ledger item: its
// actionable `changed` and `done` deltas are judgment, while the owned pane item that
// shipped it reaches done mechanically.
func TestJudgmentSetCoversTheProjectedPRItem(t *testing.T) {
	then := "merge-auto: ready and merge this PR when its required checks are green"
	state := &operator.State{Tracked: []operator.TrackedItem{
		{ID: "pr-41", Kind: operator.KindGitHubPR, Then: &then,
			Scope: map[string]interface{}{"repo": "/r", "pr": 41, "change": "", operator.ScopeSourceItem: "a"}},
		{ID: "a", Kind: operator.KindPane},
	}}
	owned := map[string]bool{"a": true}
	cases := []struct {
		id, reason string
		want       bool
	}{
		{"pr-41", "changed mergeStateStatus", true},
		{"pr-41", "done", true},
		{"a", "done", false},
	}
	for _, tc := range cases {
		got, _ := judgmentSet([]ChangeRecord{{ID: tc.id, Reasons: []string{tc.reason}}}, nil, state, owned, nil)
		if (len(got) == 1) != tc.want {
			t.Errorf("%s %q: judgment = %+v, want %v", tc.id, tc.reason, got, tc.want)
		}
	}
}

func TestJudgmentSetAddsEscalationsAndNewInstructionsOnce(t *testing.T) {
	then := ""
	state := &operator.State{Tracked: []operator.TrackedItem{
		{ID: "a", Then: &then, Notes: []operator.Note{
			{At: "2026-11-16T10:00:00Z", By: operator.ByUser, Text: "older"},
			{At: "2026-11-16T11:00:00Z", By: operator.ByRun, Text: "handled"},
		}},
		{ID: "b", Notes: []operator.Note{
			{At: "2026-11-16T10:00:00Z", By: operator.ByRun, Text: "older"},
			{At: "2026-11-16T11:00:00Z", By: operator.ByChat, Text: "new instruction"},
		}},
		{ID: "c", Notes: []operator.Note{{At: "2026-11-16T11:00:00Z", By: operator.ByUser, Text: "ask"}}},
	}}
	got, _ := judgmentSet(
		[]ChangeRecord{{ID: "a", Reasons: []string{"done"}}, {ID: "c", Reasons: []string{"stage_advance apply→review"}}},
		&PassRecord{Escalations: []string{"a", "c", "missing"}}, state, map[string]bool{"a": true, "c": true}, nil)

	var ids []string
	for _, item := range got {
		ids = append(ids, item.ID)
	}
	want := []string{"a", "c", "missing", "b"}
	if !reflect.DeepEqual(ids, want) {
		t.Fatalf("ids = %v, want %v", ids, want)
	}
}

func TestJudgmentSetEmptyForMechanicalChanges(t *testing.T) {
	got, _ := judgmentSet([]ChangeRecord{
		{ID: "a1", Reasons: []string{"stage_advance apply→review"}},
		{ID: "pr-41", Reasons: []string{"changed state"}},
		{ID: "a1", Reasons: []string{"pane_death", "done"}},
	}, nil, &operator.State{}, map[string]bool{"a1": true, "pr-41": true}, nil)

	if len(got) != 0 {
		t.Fatalf("mechanical changes entered judgment set: %+v", got)
	}
}

// reasonFor renders the agent_aged delta as `agent_aged <state> <duration>`,
// the form the brief rules and the judgment set both read.
func TestReasonForAgentAged(t *testing.T) {
	idle, dur := "idle", "31m"
	cases := []struct {
		d    operator.CheckDelta
		want string
	}{
		{operator.CheckDelta{Kind: operator.DeltaAgentAged, To: &idle, Duration: &dur}, "agent_aged idle 31m"},
		{operator.CheckDelta{Kind: operator.DeltaAgentAged, To: &idle}, "agent_aged idle"},
	}
	for _, tc := range cases {
		if got := reasonFor(tc.d); got != tc.want {
			t.Errorf("reasonFor(%+v) = %q, want %q", tc.d, got, tc.want)
		}
	}
}

// TestJudgmentSetListsAnUnansweredNoteOnce: a `note` change record puts the item
// in the set with its own reason, and the pending-instruction scan adds no
// second one; an item whose note was reported by an earlier fire still gets the
// scan's reason.
func TestJudgmentSetListsAnUnansweredNoteOnce(t *testing.T) {
	state := &operator.State{Tracked: []operator.TrackedItem{
		{ID: "x", Notes: []operator.Note{{At: "2026-11-20T10:00:00Z", By: operator.ByUser, Text: "look"}}},
		{ID: "y", Notes: []operator.Note{{At: "2026-11-20T10:00:00Z", By: operator.ByChat, Text: "look"}}},
	}}
	got, _ := judgmentSet([]ChangeRecord{{ID: "x", Reasons: []string{"note 2026-11-20T10:00:00Z"}}}, nil, state, nil, nil)
	want := []operator.ChangedItem{
		{ID: "x", Reasons: []string{"note 2026-11-20T10:00:00Z"}},
		{ID: "y", Reasons: []string{pendingNoteReason}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("judgment = %+v, want %+v", got, want)
	}
}

func TestReasonForNote(t *testing.T) {
	d := operator.CheckDelta{Kind: operator.DeltaNote, ID: "x", At: "2026-11-20T10:00:00Z"}
	if got := reasonFor(d); got != "note 2026-11-20T10:00:00Z" {
		t.Errorf("reasonFor = %q", got)
	}
}

func TestReasonForFailed(t *testing.T) {
	d := operator.CheckDelta{Kind: operator.DeltaFailed, ID: "x", At: "2026-11-23T19:19:00Z"}
	if got := reasonFor(d); got != "failed 2026-11-23T19:19:00Z" {
		t.Errorf("reasonFor = %q", got)
	}
}

// A failed run on an engine-owned queue item is still the run's to retry, so
// the reason enters the judgment set whoever owns the item.
func TestJudgmentSetCarriesAFailedReasonForOwnedAndUnownedItems(t *testing.T) {
	reason := "failed 2026-11-23T19:19:00Z"
	got, _ := judgmentSet(
		[]ChangeRecord{{ID: "owned", Reasons: []string{reason}}, {ID: "free", Reasons: []string{reason}}},
		nil, &operator.State{}, map[string]bool{"owned": true}, nil)

	want := []operator.ChangedItem{
		{ID: "owned", Reasons: []string{reason}},
		{ID: "free", Reasons: []string{reason}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("judgment = %+v, want %+v", got, want)
	}
}

const (
	answeredAt = "2026-12-02T09:00:00Z"
	newerAt    = "2026-12-02T09:30:00Z"
	quietAt    = "2026-12-02T10:00:00Z"
)

func instructionItem(id, at string) operator.TrackedItem {
	return operator.TrackedItem{ID: id, Notes: []operator.Note{{At: at, By: operator.ByUser, Text: "standing instruction"}}}
}

func reasonsOf(set []operator.ChangedItem, id string) ([]string, bool) {
	for _, item := range set {
		if item.ID == id {
			return item.Reasons, true
		}
	}
	return nil, false
}

// An instruction a clean run answered is no longer a reason to run, however
// many unrelated fires pass; a newer instruction is again.
func TestJudgmentSetSkipsAnsweredInstructionsUntilANewerOneArrives(t *testing.T) {
	answered := instructionItem("a", answeredAt)
	answered.AnsweredNoteAt = answeredAt
	newer := instructionItem("b", newerAt)
	newer.AnsweredNoteAt = answeredAt
	failed := instructionItem("c", answeredAt) // a failed run wrote nothing
	state := &operator.State{Tracked: []operator.TrackedItem{answered, newer, failed, {ID: "other"}}}

	got, _ := judgmentSet([]ChangeRecord{{ID: "other", Reasons: []string{"due 5m"}}}, nil, state, nil, nil)
	if _, ok := reasonsOf(got, "a"); ok {
		t.Errorf("answered instruction re-entered the judgment set: %+v", got)
	}
	for _, id := range []string{"b", "c"} {
		if reasons, ok := reasonsOf(got, id); !ok || !reflect.DeepEqual(reasons, []string{pendingNoteReason}) {
			t.Errorf("%s reasons = %v (in set %v), want the pending-note reason", id, reasons, ok)
		}
	}
}

func TestJudgmentSetUnparseableAnsweredNoteAtAnswersNothing(t *testing.T) {
	it := instructionItem("a", answeredAt)
	it.AnsweredNoteAt = "garbage"
	got, _ := judgmentSet(nil, nil, &operator.State{Tracked: []operator.TrackedItem{it}}, nil, nil)
	if _, ok := reasonsOf(got, "a"); !ok {
		t.Errorf("judgment = %+v, want the instruction to count as unanswered", got)
	}
}

// The check's own `note` change stays judgment (it is one edge per new
// instruction), and an answered instruction stays in the brief when the item
// is in the set for another reason.
func TestJudgmentSetKeepsNoteEdgeAndBriefShowsAnsweredInstruction(t *testing.T) {
	it := instructionItem("a", newerAt)
	it.AnsweredNoteAt = answeredAt
	got, _ := judgmentSet([]ChangeRecord{{ID: "a", Reasons: []string{"note " + newerAt}}}, nil, &operator.State{Tracked: []operator.TrackedItem{it}}, nil, nil)
	if reasons, _ := reasonsOf(got, "a"); !reflect.DeepEqual(reasons, []string{"note " + newerAt}) {
		t.Errorf("reasons = %v, want only the check's note edge", reasons)
	}

	answered := instructionItem("b", answeredAt)
	answered.AnsweredNoteAt = answeredAt
	state := &operator.State{Tracked: []operator.TrackedItem{answered}}
	set, _ := judgmentSet([]ChangeRecord{{ID: "b", Reasons: []string{"agent_aged waiting 1h"}}}, nil, state, nil, nil)
	brief := operator.RenderBrief(operator.BriefInput{State: state, Server: "s", Now: time.Date(2026, 12, 2, 11, 0, 0, 0, time.UTC), Changed: set})
	if !strings.Contains(brief, "standing instruction") {
		t.Errorf("brief lost the standing instruction:\n%s", brief)
	}
}

func quietItem(id string, kind string, count int, reported, keys []string) operator.TrackedItem {
	it := operator.TrackedItem{ID: id, Kind: operator.KindPane, Reported: reported}
	it.Quiet = &operator.QuietStreak{Kinds: map[string]int{kind: count}, Keys: keys, At: quietAt}
	return it
}

func TestJudgmentSetQuietStreakSuppression(t *testing.T) {
	aged := "agent_aged waiting 2h"
	t.Run("three quiet runs drop the reason and record it", func(t *testing.T) {
		state := &operator.State{Tracked: []operator.TrackedItem{
			quietItem("a", "agent_aged", 3, []string{"agent:waiting:aged:2"}, []string{"agent:waiting:aged:2"})}}
		got, suppressed := judgmentSet([]ChangeRecord{{ID: "a", Reasons: []string{aged}}}, nil, state, nil, nil)
		if len(got) != 0 {
			t.Errorf("judgment = %+v, want the fully suppressed item absent", got)
		}
		want := []Suppression{{ID: "a", Kind: "agent_aged", Reason: aged, Quiet: 3}}
		if !reflect.DeepEqual(suppressed, want) {
			t.Errorf("suppressed = %+v, want %+v", suppressed, want)
		}
	})
	t.Run("two quiet runs still run", func(t *testing.T) {
		state := &operator.State{Tracked: []operator.TrackedItem{quietItem("a", "agent_aged", 2, nil, nil)}}
		got, suppressed := judgmentSet([]ChangeRecord{{ID: "a", Reasons: []string{aged}}}, nil, state, nil, nil)
		if len(got) != 1 || len(suppressed) != 0 {
			t.Errorf("judgment = %+v suppressed = %+v", got, suppressed)
		}
	})
	t.Run("a new condition key brings it back", func(t *testing.T) {
		state := &operator.State{Tracked: []operator.TrackedItem{
			quietItem("a", "agent_aged", 3, []string{"agent:waiting:aged:3"}, []string{"agent:waiting:aged:2"})}}
		got, suppressed := judgmentSet([]ChangeRecord{{ID: "a", Reasons: []string{aged}}}, nil, state, nil, nil)
		if len(got) != 1 || len(suppressed) != 0 {
			t.Errorf("judgment = %+v suppressed = %+v", got, suppressed)
		}
	})
	t.Run("a newer user or chat note brings it back", func(t *testing.T) {
		for _, by := range []string{operator.ByUser, operator.ByChat} {
			it := quietItem("a", "agent_aged", 3, nil, nil)
			it.Notes = []operator.Note{{At: "2026-12-02T10:30:00Z", By: by, Text: "look"}}
			got, _ := judgmentSet([]ChangeRecord{{ID: "a", Reasons: []string{aged}}}, nil, &operator.State{Tracked: []operator.TrackedItem{it}}, nil, nil)
			if len(got) != 1 {
				t.Errorf("%s note: judgment = %+v, want the reason back", by, got)
			}
		}
	})
	t.Run("only the quiet kind is dropped", func(t *testing.T) {
		state := &operator.State{Tracked: []operator.TrackedItem{quietItem("a", "agent_aged", 3, nil, nil)}}
		got, suppressed := judgmentSet([]ChangeRecord{{ID: "a", Reasons: []string{aged, "due 5m"}}}, nil, state, nil, nil)
		if reasons, _ := reasonsOf(got, "a"); !reflect.DeepEqual(reasons, []string{"due 5m"}) || len(suppressed) != 1 {
			t.Errorf("judgment = %+v suppressed = %+v", got, suppressed)
		}
	})
}

func TestJudgmentSetNeverSuppressesTheExemptKinds(t *testing.T) {
	cases := []struct {
		name, kind, itemKind, reason string
		owned                        bool
	}{
		{"failed", "failed", operator.KindPane, "failed " + quietAt, false},
		{"failed on an owned item", "failed", operator.KindPane, "failed " + quietAt, true},
		{"prompt itself", "agent_state", operator.KindPane, "agent_state idle→waiting", false},
		{"done on a github-pr", "done", operator.KindGitHubPR, "done", false},
		{"pane death on a non-owned item", "pane_death", operator.KindPane, "pane_death", false},
		{"agent exited on a non-owned item", "agent_exited", operator.KindPane, "agent_exited", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			it := quietItem("a", tc.kind, 9, nil, nil)
			it.Kind = tc.itemKind
			got, suppressed := judgmentSet([]ChangeRecord{{ID: "a", Reasons: []string{tc.reason}}}, nil, &operator.State{Tracked: []operator.TrackedItem{it}}, map[string]bool{"a": tc.owned}, nil)

			if len(got) != 1 || len(suppressed) != 0 {
				t.Errorf("judgment = %+v suppressed = %+v, want the reason kept", got, suppressed)
			}
		})
	}
}

// The prompt's reminders and an idle transition are suppressible, as is
// `done` on an item that is not a PR.
func TestJudgmentSetSuppressesNonExemptReasonsOfExemptKinds(t *testing.T) {
	then := "continue"
	it := quietItem("a", "agent_state", 3, nil, nil)
	it.Quiet.Kinds["done"] = 3
	it.Then = &then
	got, suppressed := judgmentSet([]ChangeRecord{{ID: "a", Reasons: []string{"agent_state active→idle", "done"}}}, nil, &operator.State{Tracked: []operator.TrackedItem{it}}, nil, nil)

	if len(got) != 0 || len(suppressed) != 2 {
		t.Errorf("judgment = %+v suppressed = %+v", got, suppressed)
	}
}

// A new instruction is never held back by the streak: it resets it.
func TestJudgmentSetNewInstructionIsNeverQuieted(t *testing.T) {
	it := quietItem("a", "new", 5, nil, nil)
	it.Notes = []operator.Note{{At: "2026-12-02T11:00:00Z", By: operator.ByUser, Text: "do it"}}
	got, _ := judgmentSet(nil, nil, &operator.State{Tracked: []operator.TrackedItem{it}}, nil, nil)
	if len(got) != 1 {
		t.Errorf("judgment = %+v, want the instruction present", got)
	}
}
