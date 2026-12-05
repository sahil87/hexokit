package cron

import (
	"fmt"
	"strings"
	"time"
)

// once.go — the `once` schedule: a timer that fires one time. Due-ness is a
// pure function of (entry, delivery log, now), like every other kind; the
// entry file never records that a one-shot has fired.
//
// The one-fire rule: the first line the tick logs for a one-shot spends it —
// a delivery, a failure, a busy-pane or rate-cap drop, or an absent-target
// disposition alike — and the tick then removes the entry. A held delivery
// writes no line, so it spends nothing and the fire is retried on the next
// tick. The single exception is a successful respawn (onceKeepsOutcomePrefix):
// a respawn delivers nothing that tick, and a one-shot has no later fire to
// carry the payload unless the entry stays.

// onceKeepsOutcomePrefix is the one logged outcome class that does not spend
// a one-shot. `respawn-failed` does not match it and spends like any other
// line.
const onceKeepsOutcomePrefix = "respawned"

// onceSpent reports whether a one-shot's single fire is already on the log.
// The view is ScheduleHistory, not OwnDeliveries: an edit that re-arms the
// timer (or turns a repeating entry into a one-shot) logs `rescheduled`, and
// the lines before it belong to the old schedule.
func onceSpent(e Entry, log []LogLine) bool {
	for _, l := range ScheduleHistory(log, e.ID) {
		if !strings.HasPrefix(l.Outcome, onceKeepsOutcomePrefix) {
			return true
		}
	}
	return false
}

// onceDue reports whether a one-shot is due at now: its time has passed and
// it is not spent. There is no lateness bound — a one-shot that came due
// while no tick ran fires on the next tick.
func onceDue(e Entry, log []LogLine, now time.Time) bool {
	return !onceSpent(e, log) && !now.Before(time.Unix(e.Schedule.At, 0))
}

// onceLate is how many whole seconds past its time a one-shot's line is being
// written; zero when now is not after the time (a wake fire ahead of it).
func onceLate(e Entry, now time.Time) int64 {
	if late := now.Unix() - e.Schedule.At; late > 0 {
		return late
	}
	return 0
}

// ValidateOnceTime is the add- and edit-time gate for a one-shot's time: it
// must be in the future. It is deliberately not part of validate() — a stored
// entry whose time has passed must keep loading, because that is the late
// fire.
func ValidateOnceTime(at int64, now time.Time) error {
	if at <= now.Unix() {
		return fmt.Errorf("a one-shot's time must be in the future, got %s", time.Unix(at, 0).Format(time.RFC3339))
	}
	return nil
}
