package cron

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"time"

	"gopkg.in/yaml.v3"

	"hexokit/internal/filelock"
	"hexokit/internal/fsatomic"
)

// store.go — the tolerant entry-file load and the atomic mutation helpers.
// Tolerance posture (R2): unknown keys are ignored; a bad entry is skipped
// with a per-entry diagnostic, never failing the file; an absent file is an
// empty set with no error; a file that fails YAML parse entirely is an empty
// set plus one diagnostic — a corrupt file never aborts a tick.

// entryFileRaw decodes the file with each entry kept as a node so one bad
// entry (bad duration, wrong shape) cannot sink the file.
type entryFileRaw struct {
	Entries []yaml.Node `yaml:"entries"`
}

// entryFileOut is the write shape — exactly the intent fields, nothing else.
type entryFileOut struct {
	Entries []Entry `yaml:"entries"`
}

// LoadEntries reads an entry file tolerantly. Absent file ⇒ (nil, nil).
func LoadEntries(path string) ([]Entry, []Diagnostic) {
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, nil
		}
		return nil, []Diagnostic{{Reason: "entry-file-unreadable", Detail: err.Error()}}
	}
	var raw entryFileRaw
	if err := yaml.Unmarshal(data, &raw); err != nil {
		return nil, []Diagnostic{{Reason: "entry-file-corrupt", Detail: err.Error()}}
	}
	var entries []Entry
	var diags []Diagnostic
	for i, node := range raw.Entries {
		var e Entry
		if err := node.Decode(&e); err != nil {
			diags = append(diags, Diagnostic{Reason: "entry-invalid",
				Detail: fmt.Sprintf("entry #%d: %v", i, err)})
			continue
		}
		if err := e.validate(); err != nil {
			diags = append(diags, Diagnostic{EntryID: e.ID, Reason: "entry-invalid",
				Detail: fmt.Sprintf("entry #%d: %v", i, err)})
			continue
		}
		entries = append(entries, e)
	}
	return entries, diags
}

// saveEntries writes the entry file atomically (temp + rename via fsatomic).
func saveEntries(path string, entries []Entry) error {
	out, err := yaml.Marshal(entryFileOut{Entries: entries})
	if err != nil {
		return fmt.Errorf("marshaling entries: %w", err)
	}
	return fsatomic.WriteFile(path, out, fileMode)
}

// loadForMutate reads the entry file for a mutation — a corrupt file is an
// error here (a mutation must never silently drop existing intent).
func loadForMutate(dir, slug string) (path string, entries []Entry, err error) {
	path, err = EntriesPath(dir, slug)
	if err != nil {
		return "", nil, err
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return path, nil, nil
	}
	if err != nil {
		return "", nil, err
	}
	var raw entryFileRaw
	if err := yaml.Unmarshal(data, &raw); err != nil {
		return "", nil, fmt.Errorf("entry file %s is corrupt; refusing to mutate: %w", path, err)
	}
	for i, node := range raw.Entries {
		var e Entry
		if err := node.Decode(&e); err != nil {
			return "", nil, fmt.Errorf("entry file %s entry #%d is corrupt; refusing to mutate: %w", path, i, err)
		}
		entries = append(entries, e)
	}
	return path, entries, nil
}

// entryTransaction serializes entry-file read/modify/write across CLI
// and daemon processes. The directory inode is stable across atomic
// entry-file replacements. The tick lock may enclose this transaction; no
// transaction acquires the tick lock or waits for a delivery.
type entryTransaction struct {
	lock            *os.File
	dir, path, slug string
	entries         []Entry
}

// ErrEntriesBusy is returned when the entry lock stays held past the wait.
var ErrEntriesBusy = errors.New("cron entries busy — retry")

// entryLockWait bounds how long CLI and API writers wait for the lock.
var entryLockWait = 2 * time.Second

const tickEntryLockWait = 250 * time.Millisecond

func openEntries(dir, slug string, wait time.Duration) (*entryTransaction, error) {
	if !ValidSlug(slug) {
		return nil, fmt.Errorf("invalid server slug %q", slug)
	}
	if err := EnsureDir(dir); err != nil {
		return nil, err
	}
	lock, err := os.Open(dir)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), wait)
	defer cancel()
	if err = filelock.Exclusive(ctx, lock); err != nil {
		lock.Close()
		if errors.Is(err, context.DeadlineExceeded) {
			return nil, ErrEntriesBusy
		}
		return nil, fmt.Errorf("cron entries lock: %w", err)
	}
	path, entries, err := loadForMutate(dir, slug)
	if err != nil {
		lock.Close()
		return nil, err
	}
	return &entryTransaction{lock: lock, dir: dir, path: path, slug: slug, entries: entries}, nil
}

// MaxEntriesPerServer caps one server's entry file — the cron-spam guard
// against misbehaving creators. Add refuses past it; evaluation defensively
// processes only the first cap-many entries of a (hand-edited) larger file.
const MaxEntriesPerServer = 50

// errEntryCap is the refusal Add and the loop seeder return past
// MaxEntriesPerServer.
func errEntryCap(slug string) error {
	return fmt.Errorf("server %s already holds the maximum %d cron entries", slug, MaxEntriesPerServer)
}

// EntryValidationError wraps a merged-entry validation failure from Update
// so Edit callers can tell a client-fixable
// body problem (HTTP 400, CLI usage error) apart from a store failure (HTTP
// 500, CLI exit 1). The message is exactly the underlying validation text.
type EntryValidationError struct{ Err error }

func (e *EntryValidationError) Error() string { return e.Err.Error() }
func (e *EntryValidationError) Unwrap() error { return e.Err }

// ValidateRespawnIntent is the add-time gate for if_absent: respawn: role and
// pane targets have no built-in way back (only session targets default to the
// closed-ring resume), so they REQUIRE a caller-supplied respawn argv. It is
// deliberately NOT part of validate(): an existing on-disk entry in this state
// keeps loading and degrades to notify at fire time.
func ValidateRespawnIntent(e Entry) error {
	if e.IfAbsent != IfAbsentRespawn || len(e.Respawn) > 0 {
		return nil
	}
	switch e.Target.Kind {
	case TargetRole, TargetPane:
		return fmt.Errorf("if_absent %q on a %s target requires a respawn command — only session targets have a default (resume)", e.IfAbsent, e.Target.Kind)
	}
	return nil
}

// FreshIntentError identifies an invalid idle threshold or its prerequisites.
type FreshIntentError string

func (e FreshIntentError) Error() string { return string(e) }

// ValidateFreshIntent validates the optional idle threshold and its prerequisites.
func ValidateFreshIntent(e Entry) error {
	switch {
	case e.FreshAfter.Duration == 0:
		return nil
	case e.Run != "":
		return FreshIntentError(fmt.Sprintf("run %q entry must not carry fresh_after", e.Run))
	case e.FreshAfter.Duration < 0:
		return FreshIntentError("fresh_after must be positive")
	case e.Schedule.Kind != ScheduleOnce:
		return FreshIntentError(fmt.Sprintf("fresh_after only applies to a one-shot (kind once), got kind %q", e.Schedule.Kind))
	case e.Target.Kind != TargetRole:
		return FreshIntentError(fmt.Sprintf("fresh_after only applies to a role target, got %q", e.Target.Kind))
	case e.IfAbsent != IfAbsentRespawn || len(e.Respawn) == 0:
		return FreshIntentError("fresh_after needs if_absent respawn with a respawn command")
	}
	return nil
}

// newIDFn is the id generator seam; tests observe the taken set through it.
var newIDFn = newID

// takenIDs is the set of ids a new entry may not take: the current entries'
// ids, and every id that still has a line in the delivery log. Without the
// second, a new entry could inherit a removed entry's history — its
// last-delivery anchor, its orphan streak.
func takenIDs(entries []Entry, log []LogLine) map[string]bool {
	taken := make(map[string]bool, len(entries))
	for _, e := range entries {
		taken[e.ID] = true
	}
	for _, l := range log {
		taken[l.Entry] = true
	}
	return taken
}

// Add appends an entry, generating its 4-char id (uniqueness within the
// server's file). The entry's ID field is ignored; the assigned entry is
// returned.
func Add(dir, slug string, e Entry) (Entry, error) {
	tx, err := openEntries(dir, slug, entryLockWait)
	if err != nil {
		return Entry{}, err
	}
	defer tx.lock.Close()
	return tx.add(e)
}

func (tx *entryTransaction) add(e Entry) (Entry, error) {
	path, slug, entries := tx.path, tx.slug, tx.entries
	if len(entries) >= MaxEntriesPerServer {
		return Entry{}, errEntryCap(slug)
	}
	logPath, err := LogPath(tx.dir, slug)
	if err != nil {
		return Entry{}, err
	}
	history, err := readLogStrict(logPath)
	if err != nil {
		return Entry{}, fmt.Errorf("reading the delivery log to pick an unused entry id: %w", err)
	}
	id, err := newIDFn(takenIDs(entries, history))
	if err != nil {
		return Entry{}, err
	}
	e.ID = id
	// A one-shot's whole value is its single delivery, so it waits for an
	// idle agent unless the caller chose a policy. The stored value is
	// explicit: an empty deliver keeps meaning immediate wherever it is read.
	if e.Schedule.Kind == ScheduleOnce && e.Deliver == "" {
		e.Deliver = DeliverWhenIdle
	}
	if err := e.validate(); err != nil {
		return Entry{}, err
	}
	e.Target.Server = e.Target.ForeignServer(slug)
	if err := ValidateRespawnIntent(e); err != nil {
		return Entry{}, err
	}
	if e.IsLoop() {
		for _, existing := range entries {
			if existing.IsLoop() {
				return Entry{}, fmt.Errorf("server %s already has a %s entry (%s)", slug, RunOperatorLoop, existing.ID)
			}
		}
	}
	if err := saveEntries(path, append(entries, e)); err != nil {
		return Entry{}, err
	}
	return e, nil
}

// Remove deletes the entry with the given id. Returns false when absent.
func Remove(dir, slug, id string) (bool, error) {
	return remove(dir, slug, id, entryLockWait, nil)
}

// canRemove, when supplied, runs against the stored entry under the lock.
func remove(dir, slug, id string, wait time.Duration, canRemove func(Entry) bool) (bool, error) {
	tx, err := openEntries(dir, slug, wait)
	if err != nil {
		return false, err
	}
	defer tx.lock.Close()
	path, entries := tx.path, tx.entries
	kept := entries[:0:0]
	found := false
	for _, e := range entries {
		if e.ID == id && (canRemove == nil || canRemove(e)) {
			found = true
			continue
		}
		kept = append(kept, e)
	}
	if !found {
		return false, nil
	}
	return true, saveEntries(path, kept)
}

// Update merges caller edits into the entry with the given id: apply mutates a
// copy of the stored entry, identity and flag fields (ID, Target, CreatedBy,
// Muted, MutedUntil, Pinned) are then restored from the stored entry so no
// apply can move them, and the merged entry must pass validate() and
// ValidateRespawnIntent before anything is written — a failing merge returns
// the error and leaves the file untouched. Returns (Entry{}, false, nil) when
// absent (the Remove shape). Update writes no fields of its own.
func Update(dir, slug, id string, apply func(*Entry)) (Entry, bool, error) {
	return updateEntry(dir, slug, id, func(e *Entry) error {
		apply(e)
		return nil
	})
}

func updateEntry(dir, slug, id string, apply func(*Entry) error) (Entry, bool, error) {
	tx, err := openEntries(dir, slug, entryLockWait)
	if err != nil {
		return Entry{}, false, err
	}
	defer tx.lock.Close()
	path, entries := tx.path, tx.entries
	for i, e := range entries {
		if e.ID != id {
			continue
		}
		merged := e
		if err := apply(&merged); err != nil {
			return Entry{}, false, &EntryValidationError{Err: err}
		}
		merged.ID = e.ID
		merged.Target = e.Target
		merged.CreatedBy = e.CreatedBy
		merged.Muted = e.Muted
		merged.MutedUntil = e.MutedUntil
		merged.Pinned = e.Pinned
		if err := merged.validate(); err != nil {
			return Entry{}, false, &EntryValidationError{Err: err}
		}
		if err := ValidateRespawnIntent(merged); err != nil {
			return Entry{}, false, &EntryValidationError{Err: err}
		}
		entries[i] = merged
		if err := saveEntries(path, entries); err != nil {
			return Entry{}, false, err
		}
		return merged, true, nil
	}
	return Entry{}, false, nil
}

// setFlag flips a bool field on the entry with the given id.
func setFlag(dir, slug, id string, set func(*Entry)) (bool, error) {
	tx, err := openEntries(dir, slug, entryLockWait)
	if err != nil {
		return false, err
	}
	defer tx.lock.Close()
	path, entries := tx.path, tx.entries
	for i := range entries {
		if entries[i].ID == id {
			set(&entries[i])
			return true, saveEntries(path, entries)
		}
	}
	return false, nil
}

// SetMuted mutes/unmutes the entry with the given id. An indefinite mute
// clears any lease (indefinite wins); unmuting clears both. Returns false when
// absent.
func SetMuted(dir, slug, id string, muted bool) (bool, error) {
	return setFlag(dir, slug, id, func(e *Entry) {
		e.Muted = muted
		e.MutedUntil = 0
	})
}

// SetMuteLease mutes the entry with the given id until the given unix time —
// a bounded mute, so it clears the indefinite flag (an earlier plain mute
// does not outlive the lease). Returns false when absent.
func SetMuteLease(dir, slug, id string, until int64) (bool, error) {
	return setFlag(dir, slug, id, func(e *Entry) {
		e.Muted = false
		e.MutedUntil = until
	})
}

// SetPinned pins/unpins the entry with the given id. Returns false when absent.
func SetPinned(dir, slug, id string, pinned bool) (bool, error) {
	return setFlag(dir, slug, id, func(e *Entry) { e.Pinned = pinned })
}
