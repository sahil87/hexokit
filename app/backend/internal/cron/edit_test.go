package cron

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func editTestEntry(t *testing.T, dir string) Entry {
	t.Helper()
	e, err := Add(dir, "dev", Entry{
		Name:     "sweep",
		Schedule: Schedule{Kind: ScheduleEvery, Interval: Duration{time.Hour}},
		Target:   Target{Kind: TargetSession, Session: "4fe2"},
		Payload:  "check open PRs",
	})
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func editTestLog(t *testing.T, dir string) []LogLine {
	t.Helper()
	path, err := LogPath(dir, "dev")
	if err != nil {
		t.Fatal(err)
	}
	return ReadLog(path)
}

// TestEditDeliverChangeLogsRescheduled: a deliver-only change appends exactly
// one `rescheduled` line — Reason "edit", no target — while the entry file
// gains the new policy.
func TestEditDeliverChangeLogsRescheduled(t *testing.T) {
	dir := t.TempDir()
	e := editTestEntry(t, dir)
	now := time.Unix(1_700_010_000, 0)

	merged, ok, err := Edit(dir, "dev", e.ID, now, func(e *Entry) {
		e.Deliver = DeliverWhenIdle
	})
	if err != nil || !ok {
		t.Fatalf("Edit: ok=%v err=%v", ok, err)
	}
	if merged.Deliver != DeliverWhenIdle {
		t.Errorf("merged.Deliver = %q, want %q", merged.Deliver, DeliverWhenIdle)
	}

	lines := editTestLog(t, dir)
	if len(lines) != 1 {
		t.Fatalf("log lines = %+v, want exactly one rescheduled line", lines)
	}
	want := LogLine{TS: now.Unix(), Entry: e.ID, Reason: "edit", Outcome: "rescheduled"}
	if lines[0] != want {
		t.Errorf("log line = %+v, want %+v (no target)", lines[0], want)
	}
}

// TestEditScheduleChangeLogsRescheduled: a schedule change also appends the
// reset line, with the new schedule persisted.
func TestEditScheduleChangeLogsRescheduled(t *testing.T) {
	dir := t.TempDir()
	e := editTestEntry(t, dir)
	now := time.Unix(1_700_010_000, 0)

	flat := Schedule{Kind: ScheduleBackoff, Min: Duration{3 * time.Minute}, Max: Duration{3 * time.Minute}}
	merged, ok, err := Edit(dir, "dev", e.ID, now, func(e *Entry) {
		e.Schedule = flat
	})
	if err != nil || !ok {
		t.Fatalf("Edit: ok=%v err=%v", ok, err)
	}
	if merged.Schedule != flat {
		t.Errorf("merged.Schedule = %+v, want %+v", merged.Schedule, flat)
	}
	if lines := editTestLog(t, dir); len(lines) != 1 || lines[0].Outcome != "rescheduled" {
		t.Errorf("log lines = %+v, want one rescheduled line", lines)
	}
}

// TestEditNoRescheduledLine: name-only edits and merges that re-set the
// identical schedule and deliver append nothing — a no-op reset would
// silently delay a due fire by a period.
func TestEditNoRescheduledLine(t *testing.T) {
	t.Run("name-only edit", func(t *testing.T) {
		dir := t.TempDir()
		e := editTestEntry(t, dir)
		merged, ok, err := Edit(dir, "dev", e.ID, time.Now(), func(e *Entry) {
			e.Name = "renamed"
		})
		if err != nil || !ok || merged.Name != "renamed" {
			t.Fatalf("Edit: merged=%+v ok=%v err=%v", merged, ok, err)
		}
		if lines := editTestLog(t, dir); len(lines) != 0 {
			t.Errorf("log lines = %+v, want none for a name-only edit", lines)
		}
	})

	t.Run("identical schedule and deliver", func(t *testing.T) {
		dir := t.TempDir()
		e := editTestEntry(t, dir)
		_, ok, err := Edit(dir, "dev", e.ID, time.Now(), func(e *Entry) {
			e.Schedule = Schedule{Kind: ScheduleEvery, Interval: Duration{time.Hour}}
			e.Deliver = ""
		})
		if err != nil || !ok {
			t.Fatalf("Edit: ok=%v err=%v", ok, err)
		}
		if lines := editTestLog(t, dir); len(lines) != 0 {
			t.Errorf("log lines = %+v, want none for a no-op edit", lines)
		}
	})
}

// TestEditUnknownID: an absent id is (Entry{}, false, nil) and appends no log
// line.
func TestEditUnknownID(t *testing.T) {
	dir := t.TempDir()
	editTestEntry(t, dir)
	merged, ok, err := Edit(dir, "dev", "zzzz", time.Now(), func(e *Entry) {
		e.Deliver = DeliverWhenIdle
	})
	if err != nil || ok || !reflect.DeepEqual(merged, Entry{}) {
		t.Errorf("Edit absent id: merged=%+v ok=%v err=%v, want zero/false/nil", merged, ok, err)
	}
	if lines := editTestLog(t, dir); len(lines) != 0 {
		t.Errorf("log lines = %+v, want none for an unknown id", lines)
	}
}

// TestEditContention: while another invoker holds the tick flock past the
// retry budget, Edit returns ErrEditContention and writes nothing.
func TestEditContention(t *testing.T) {
	dir := t.TempDir()
	e := editTestEntry(t, dir)
	release, err := acquireLock(LockPath(dir))
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	path := filepath.Join(dir, "dev.yaml")
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}

	_, ok, err := Edit(dir, "dev", e.ID, time.Now(), func(e *Entry) {
		e.Deliver = DeliverWhenIdle
	})
	if !errors.Is(err, ErrEditContention) || ok {
		t.Errorf("Edit under contention: ok=%v err=%v, want false and ErrEditContention", ok, err)
	}
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(before) != string(after) {
		t.Error("entry file changed despite the contention")
	}
	if lines := editTestLog(t, dir); len(lines) != 0 {
		t.Errorf("log lines = %+v, want none under contention", lines)
	}
}

// TestEditAcquiresAReleasedLock: ordinary contention resolves within the
// budget — a lock released shortly after the call starts does not fail Edit.
func TestEditAcquiresAReleasedLock(t *testing.T) {
	dir := t.TempDir()
	e := editTestEntry(t, dir)
	release, err := acquireLock(LockPath(dir))
	if err != nil {
		t.Fatal(err)
	}
	go func() {
		time.Sleep(3 * editLockRetryInterval)
		release()
	}()
	_, ok, err := Edit(dir, "dev", e.ID, time.Now(), func(e *Entry) {
		e.Deliver = DeliverWhenIdle
	})
	if err != nil || !ok {
		t.Errorf("Edit past transient contention: ok=%v err=%v, want true/nil", ok, err)
	}
}

// TestEditTrimKeepsOneShotReceipts: an edit's rescheduled line can be the
// append that rotates the log; a spent one-shot still in the entry file keeps
// its receipt through that trim.
func TestEditTrimKeepsOneShotReceipts(t *testing.T) {
	dir := t.TempDir()
	at := backoffBase
	writeEntryFile(t, dir, "live1", fmt.Sprintf(onceBesideEveryYAML, at.Unix(), at.Unix()))
	logPath := filepath.Join(dir, "live1.log")
	if err := appendLogLine(logPath, LogLine{TS: at.Unix(), Entry: "k7q2", Outcome: "delivered", At: at.Unix()}); err != nil {
		t.Fatal(err)
	}
	// Fill to within one line of the cap, then past it by less than a line.
	fillLogBelowCap(t, logPath)
	if err := appendLogLine(logPath, LogLine{Entry: "zz99", Outcome: strings.Repeat("y", 1024)}); err != nil {
		t.Fatal(err)
	}

	if _, found, err := Edit(dir, "live1", "a3f9", at.Add(time.Minute), func(e *Entry) {
		e.Schedule.Interval = Duration{2 * time.Hour}
	}); err != nil || !found {
		t.Fatalf("Edit = found %v, err %v", found, err)
	}
	st, err := os.Stat(logPath)
	if err != nil {
		t.Fatal(err)
	}
	if st.Size() > logCapBytes {
		t.Fatalf("log is %d bytes after the edit, want it trimmed under the cap", st.Size())
	}
	lines := ReadLog(logPath)
	if countEntryLines(lines, "k7q2") != 1 {
		t.Errorf("one-shot lines after the edit's trim = %d, want its receipt kept", countEntryLines(lines, "k7q2"))
	}
	if last := lines[len(lines)-1]; last.Entry != "a3f9" || last.Outcome != "rescheduled" {
		t.Errorf("last line = %+v, want the edit's rescheduled line", last)
	}
}

// TestEditTrimKeepsReceiptOfSkippedOneShot: a spent one-shot whose entry the
// tolerant load skips (a bad policy typed into the file) is still in the
// file. An edit to another entry that rotates the log keeps its receipt, so
// repairing the entry later cannot fire the timer a second time.
func TestEditTrimKeepsReceiptOfSkippedOneShot(t *testing.T) {
	dir := t.TempDir()
	at := backoffBase
	writeEntryFile(t, dir, "live1", fmt.Sprintf(`
entries:
  - id: k7q2
    name: re-check
    schedule: { kind: once, at: %[1]d }
    target: { kind: pane, pane: "%%42" }
    payload: "re-check the deploy"
    deliver: sometimes
    created_by: { pane: "%%42", at: %[1]d }
  - id: a3f9
    name: hourly sweep
    schedule: { kind: every, interval: 1h }
    target: { kind: pane, pane: "%%42" }
    payload: "sweep"
    created_by: { pane: "%%42", at: %[1]d }
`, at.Unix()))
	logPath := filepath.Join(dir, "live1.log")
	receipt := LogLine{TS: at.Unix(), Entry: "k7q2", Outcome: "delivered", At: at.Unix()}
	if err := appendLogLine(logPath, receipt); err != nil {
		t.Fatal(err)
	}
	fillLogBelowCap(t, logPath)
	if err := appendLogLine(logPath, LogLine{Entry: "zz99", Outcome: strings.Repeat("y", 1024)}); err != nil {
		t.Fatal(err)
	}

	if _, found, err := Edit(dir, "live1", "a3f9", at.Add(time.Minute), func(e *Entry) {
		e.Schedule.Interval = Duration{2 * time.Hour}
	}); err != nil || !found {
		t.Fatalf("Edit = found %v, err %v", found, err)
	}
	if st, err := os.Stat(logPath); err != nil || st.Size() > logCapBytes {
		t.Fatalf("log after the edit: size %v err %v, want it trimmed under the cap", st, err)
	}
	lines := ReadLog(logPath)
	if countEntryLines(lines, "k7q2") != 1 {
		t.Fatalf("skipped one-shot's lines after the trim = %d, want its receipt kept", countEntryLines(lines, "k7q2"))
	}
	repaired := Entry{ID: "k7q2", Schedule: Schedule{Kind: ScheduleOnce, At: at.Unix()}}
	if !onceSpent(repaired, lines) {
		t.Error("the repaired entry reads as unspent, so the next tick would fire it again")
	}
}

// TestEditTrimKeepsReceiptOfOneShotMissingItsTime: a spent one-shot whose
// `at` was dropped from the file by a hand edit keeps its receipt through an
// edit's trim, so putting the time back cannot fire it a second time.
func TestEditTrimKeepsReceiptOfOneShotMissingItsTime(t *testing.T) {
	dir := t.TempDir()
	at := backoffBase
	writeEntryFile(t, dir, "live1", fmt.Sprintf(`
entries:
  - id: k7q2
    name: re-check
    schedule: { kind: once }
    target: { kind: pane, pane: "%%42" }
    payload: "re-check the deploy"
  - id: a3f9
    name: hourly sweep
    schedule: { kind: every, interval: 1h }
    target: { kind: pane, pane: "%%42" }
    payload: "sweep"
    created_by: { pane: "%%42", at: %d }
`, at.Unix()))
	logPath := filepath.Join(dir, "live1.log")
	if err := appendLogLine(logPath, LogLine{TS: at.Unix(), Entry: "k7q2", Outcome: "delivered", At: at.Unix()}); err != nil {
		t.Fatal(err)
	}
	fillLogBelowCap(t, logPath)
	if err := appendLogLine(logPath, LogLine{Entry: "zz99", Outcome: strings.Repeat("y", 1024)}); err != nil {
		t.Fatal(err)
	}

	if _, found, err := Edit(dir, "live1", "a3f9", at.Add(time.Minute), func(e *Entry) {
		e.Schedule.Interval = Duration{2 * time.Hour}
	}); err != nil || !found {
		t.Fatalf("Edit = found %v, err %v", found, err)
	}
	lines := ReadLog(logPath)
	if st, err := os.Stat(logPath); err != nil || st.Size() > logCapBytes {
		t.Fatalf("log after the edit: size %v err %v, want it trimmed under the cap", st, err)
	}
	restored := Entry{ID: "k7q2", Schedule: Schedule{Kind: ScheduleOnce, At: at.Unix()}}
	if !onceSpent(restored, lines) {
		t.Error("with its time restored the entry reads as unspent, so the next tick would fire it again")
	}
}

func TestEditFreshAfterMerge(t *testing.T) {
	dir := t.TempDir()
	now := backoffBase
	e, err := Add(dir, "dev", freshTestEntry(now.Add(time.Hour).Unix()))
	if err != nil {
		t.Fatal(err)
	}
	merged, found, err := Edit(dir, "dev", e.ID, now, func(e *Entry) {
		e.FreshAfter = Duration{2 * time.Hour}
	})
	if err != nil || !found || merged.FreshAfter.Duration != 2*time.Hour {
		t.Fatalf("replace threshold: %+v, %v, %v", merged, found, err)
	}
	merged, found, err = Edit(dir, "dev", e.ID, now, func(e *Entry) {
		e.IfAbsent = IfAbsentNotify
	})
	if err != nil || !found || merged.FreshAfter.Duration != 0 || len(merged.Respawn) != 0 {
		t.Fatalf("clear with policy: %+v, %v, %v", merged, found, err)
	}
	if log := editTestLog(t, dir); len(log) != 0 {
		t.Errorf("edit logged %+v", log)
	}
}
