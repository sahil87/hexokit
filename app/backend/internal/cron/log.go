package cron

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"time"

	"hexokit/internal/fsatomic"
)

// log.go — the append-only per-server delivery log (<slug>.log, JSON lines).
// The log is HISTORY (recovery-backup class per Constitution II): the
// derivation source for `every`'s last-delivery and the backoff anchor-join
// streak, never a live-state source. Trimming loses only old history.

// logCapBytes caps the delivery log; an append that pushes past it trims the
// log atomically to its newest ~half (R11).
const logCapBytes = 512 * 1024

// LogLine is one delivery record.
type LogLine struct {
	TS           int64  `json:"ts"`
	Entry        string `json:"entry"`
	Target       string `json:"target"`
	TargetServer string `json:"target_server,omitempty"`
	Reason       string `json:"reason"`
	Outcome      string `json:"outcome"`
	// Run is the operator-loop run id a transcribed outcome belongs to; empty
	// on every other line.
	Run string `json:"run,omitempty"`
	// Fire is the operator-loop fire id whose check record
	// (`<fire>.check.json`) explains this line; empty on every other line.
	Fire string `json:"fire,omitempty"`
	// Name is the entry's name, stamped on a one-shot's lines only: the entry
	// is removed after its fire, so the line is the only place the name
	// survives.
	Name string `json:"name,omitempty"`
	// Late is how many whole seconds past its time a one-shot's line was
	// written (a daemon outage, a mute or a busy-pane hold); zero, and
	// omitted, on every other line.
	Late int64 `json:"late,omitempty"`
	// At is the one-shot time this line is a receipt for (the entry's
	// schedule.at when the line was written); zero on every other line. It
	// binds the receipt to one timer: a reused entry id, or the same entry's
	// earlier schedule, never matches.
	At int64 `json:"at,omitempty"`
	// Event binds an untimed one-shot receipt to the completion that fired it.
	Event string `json:"event,omitempty"`
	// WakeAt binds a disposition to the pending agent-state wake it settled.
	WakeAt time.Time `json:"wake_at,omitzero"`
	// Pending marks a one-shot line that did not settle the timer: a respawn
	// command brought the target back and delivered nothing, so the payload
	// is still owed.
	Pending bool `json:"pending,omitempty"`
}

// AppendLog appends one delivery line, then trims to the newest tail when the
// append pushed the file past the cap.
func AppendLog(path string, line LogLine) error {
	return appendLogKeeping(path, line, nil)
}

// appendLogKeeping is AppendLog with a trim exemption: when the append
// triggers a trim, lines in the dropped half for which keep reports true are
// carried over. The tick passes the receipts of one-shots still in the entry
// file — a receipt must outlive the entry it spends, or a removal that is
// still pending would let the timer fire again.
func appendLogKeeping(path string, line LogLine, keep func(LogLine) bool) error {
	if err := appendLogLine(path, line); err != nil {
		return err
	}
	st, err := os.Stat(path)
	if err != nil {
		return err
	}
	if st.Size() > logCapBytes {
		return trimLog(path, keep)
	}
	return nil
}

// appendLogLine appends one line and never trims.
func appendLogLine(path string, line LogLine) error {
	data, err := json.Marshal(line)
	if err != nil {
		return fmt.Errorf("marshaling log line: %w", err)
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, fileMode)
	if err != nil {
		return err
	}
	if _, err := f.Write(append(data, '\n')); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

// trimLog retains the newest ~half of the log, cut at a line boundary, plus
// any older line keep exempts (in order, ahead of the tail), written
// atomically (temp + rename via fsatomic) so a crash mid-trim never leaves a
// torn file.
func trimLog(path string, keep func(LogLine) bool) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if len(data) <= logCapBytes {
		return nil
	}
	cut := len(data) - logCapBytes/2
	if i := bytes.IndexByte(data[cut:], '\n'); i >= 0 {
		cut += i + 1
	}
	var kept []byte
	if keep != nil {
		for _, raw := range bytes.Split(data[:cut], []byte{'\n'}) {
			var l LogLine
			if json.Unmarshal(bytes.TrimSpace(raw), &l) == nil && keep(l) {
				kept = append(append(kept, raw...), '\n')
			}
		}
	}
	return fsatomic.WriteFile(path, append(kept, data[cut:]...), fileMode)
}

// ParseLog decodes log bytes tolerantly: unparseable lines are skipped.
func ParseLog(data []byte) []LogLine {
	var lines []LogLine
	for _, raw := range bytes.Split(data, []byte{'\n'}) {
		raw = bytes.TrimSpace(raw)
		if len(raw) == 0 {
			continue
		}
		var l LogLine
		if err := json.Unmarshal(raw, &l); err != nil {
			continue
		}
		lines = append(lines, l)
	}
	return lines
}

// ReadLog reads and parses a delivery log; an absent or unreadable log yields
// nil (the evaluator treats it as "no deliveries").
func ReadLog(path string) []LogLine {
	lines, _ := readLogStrict(path)
	return lines
}

// readLogStrict is ReadLog for callers that must tell "no history" from
// "history that cannot be read": an absent log is (nil, nil), any other read
// failure is an error. A one-shot's receipt and the ids already used live
// only in the log, so acting on an unreadable log as if it were empty could
// fire a spent timer again or reuse an id.
func readLogStrict(path string) ([]LogLine, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	return ParseLog(data), nil
}

// OwnDeliveries returns the entry's delivery lines in log (chronological)
// order. It is the UNFILTERED view — every own line, any outcome (deliveries,
// suppressions, and schedule history such as `missed` and `rescheduled`).
func OwnDeliveries(lines []LogLine, entryID string) []LogLine {
	var own []LogLine
	for _, l := range lines {
		if l.Entry == entryID {
			own = append(own, l)
		}
	}
	return own
}

// ScheduleHistory is the backoff anchor-join view of the log: the entry's own
// lines strictly newer than its newest "rescheduled" line — an edit's anchor
// reset, which is schedule history like "missed", not a delivery, so the
// boundary line itself is excluded. With no "rescheduled" line it is identical
// to OwnDeliveries. Cutting at the edit keeps pre-edit deliveries from being
// walked as rungs of the new ladder.
func ScheduleHistory(lines []LogLine, entryID string) []LogLine {
	own := OwnDeliveries(lines, entryID)
	for i := len(own) - 1; i >= 0; i-- {
		if own[i].Outcome == "rescheduled" {
			return own[i+1:]
		}
	}
	return own
}

// LastDelivery returns the entry's newest delivery line.
func LastDelivery(lines []LogLine, entryID string) (LogLine, bool) {
	for i := len(lines) - 1; i >= 0; i-- {
		if lines[i].Entry == entryID {
			return lines[i], true
		}
	}
	return LogLine{}, false
}
