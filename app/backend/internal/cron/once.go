package cron

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"regexp"
	"time"

	"gopkg.in/yaml.v3"
)

// once.go — the `once` schedule: a timer or event that fires once. Due-ness is a
// pure function of (entry, delivery log, events, now), like every other kind; the
// entry file never records that a one-shot has fired.
//
// The one-fire rule: the first line the tick logs for a one-shot spends it —
// a delivery, a failure, a busy-pane or rate-cap drop, or an absent-target
// disposition alike — and the tick then removes the entry. A held delivery
// writes no line, so it spends nothing and the fire is retried on the next
// tick. The single exception is a respawn command that brought the target
// back without delivering anything: its line is marked LogLine.Pending and
// the entry stays, so the revived target still gets the payload.
//
// A line is a one-shot's receipt only when it carries that one-shot's own
// time (LogLine.At). Entry ids are four characters and can be reused, and an
// edit can turn an entry with a delivery history into a one-shot; binding the
// receipt to the time keeps another timer's lines, or the same entry's
// earlier schedule, from spending this one. An untimed subscription binds
// its receipt to the triggering event.

// onceSpent reports whether a one-shot's single fire is already on the log:
// a receipt for its time or event that is not marked pending.
func onceSpent(e Entry, log []LogLine) bool {
	for _, l := range log {
		if onceReceipt(e, l) && !l.Pending {
			return true
		}
	}
	return false
}

// onceReceipt reports whether a log line is a receipt for this one-shot.
func onceReceipt(e Entry, l LogLine) bool {
	if l.Entry != e.ID {
		return false
	}
	if e.Schedule.At == 0 {
		return l.Event != ""
	}
	return l.At == e.Schedule.At
}

// stampOnce marks the line the tick is about to write for a fire as a
// one-shot's receipt when the firing entry is a one-shot: the entry's name,
// its time, and how late the line is. It takes the fire's own entry, never an
// id lookup: a line that is not the disposition of a fire (a transcribed
// operator run, an expiry) shares only an id with whatever entry holds that
// id now, and must not become its receipt.
func stampOnce(line *LogLine, fire Fire, now time.Time) {
	firing := fire.Entry
	if firing.Schedule.Kind != ScheduleOnce {
		return
	}
	line.Name = firing.Name
	line.At = firing.Schedule.At
	if fire.Event != nil {
		line.Event = fire.Event.ID
		line.Late = onceLate(fire.Event.TS, now)
	} else {
		line.Late = onceLate(firing.Schedule.At, now)
	}
}

// storedEntryIDs is the set of entry ids present in a server's entry file.
type storedEntryIDs map[string]bool

// keepsReceipt is the log-trim exemption: a receipt (a line carrying a
// one-shot time or event ID) is kept for as long as its entry id is in the file. A
// receipt must outlive the entry it spends, or a removal that is still
// pending would let the timer fire again. The test is the id alone, not the
// entry's kind or time, because those can be mistyped in a hand edit and put
// right later, and the receipt has to be there when they are.
func (ids storedEntryIDs) keepsReceipt(l LogLine) bool {
	return (l.At != 0 || l.Event != "") && ids[l.Entry]
}

// loadStoredEntryIDs reads the ids straight from the entry file, decoding
// nothing else. It deliberately bypasses validation and every other field: an
// entry the tolerant load skips is still in the file and can come back. An
// absent file is an empty set. An error means the set could not be
// established — the caller then must not trim the log at all.
func loadStoredEntryIDs(entriesPath string) (storedEntryIDs, error) {
	data, err := os.ReadFile(entriesPath)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return storedEntryIDs{}, nil
		}
		return nil, err
	}
	var raw entryFileRaw
	if err := yaml.Unmarshal(data, &raw); err != nil {
		return nil, err
	}
	ids := storedEntryIDs{}
	for i, node := range raw.Entries {
		var e struct {
			ID string `yaml:"id"`
		}
		if err := node.Decode(&e); err != nil {
			return nil, fmt.Errorf("entry #%d: %w", i, err)
		}
		if e.ID == "" {
			return nil, fmt.Errorf("entry #%d has no id", i)
		}
		ids[e.ID] = true
	}
	return ids, nil
}

// appendLogSparing appends a line to a server's log, trimming with the
// receipts of its stored entries exempt. With idsErr set the stored entries
// are unknown, so the line is appended and the trim left for a later append.
func appendLogSparing(logPath string, line LogLine, ids storedEntryIDs, idsErr error) error {
	if idsErr != nil {
		return appendLogLine(logPath, line)
	}
	return appendLogKeeping(logPath, line, ids.keepsReceipt)
}

// onceTimePassed reports whether a one-shot's time has come. There is no
// lateness bound — a one-shot that came due while no tick ran fires on the
// next tick.
func onceTimePassed(e Entry, now time.Time) bool {
	return e.Schedule.At > 0 && !now.Before(time.Unix(e.Schedule.At, 0))
}

// oldestPlanEvent finds the earliest eligible completion, with file order
// breaking timestamp ties.
func oldestPlanEvent(e Entry, events []Event) *Event {
	var oldest *Event
	for i := range events {
		ev := &events[i]
		if ev.Kind == EventPlanDone && ev.Group == e.WakeOn.Group && ev.TS >= e.CreatedBy.At &&
			(oldest == nil || ev.TS < oldest.TS) {
			oldest = ev
		}
	}
	return oldest
}

// onceLate is how many whole seconds past its time (at, unix seconds) a
// one-shot's line is being written; zero when now is not after the time.
func onceLate(at int64, now time.Time) int64 {
	if late := now.Unix() - at; late > 0 {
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

// OnceTimePattern is the RFC 3339 shape a one-shot's time is written in: a
// date, a two-digit hour, minute and second, optional fractional seconds, and
// a mandatory zone (Z or a ±hh:mm offset within a day). time.Parse alone is
// looser than the grammar — it takes a one-digit hour and an out-of-range
// offset — so ParseOnceTime checks the shape first.
const OnceTimePattern = `^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}(\.[0-9]+)?(Z|[+-]([01][0-9]|2[0-3]):[0-5][0-9])$`

var onceTimeRe = regexp.MustCompile(OnceTimePattern)

// ParseOnceTime parses an RFC 3339 time into unix seconds, rejecting anything
// outside OnceTimePattern or with out-of-range fields.
func ParseOnceTime(s string) (int64, error) {
	if !onceTimeRe.MatchString(s) {
		return 0, fmt.Errorf("%q is not an RFC 3339 time", s)
	}
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		return 0, fmt.Errorf("%q is not an RFC 3339 time: %w", s, err)
	}
	return t.Unix(), nil
}
