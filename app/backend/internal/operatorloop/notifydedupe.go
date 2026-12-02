package operatorloop

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"rk/internal/fsatomic"
)

// notifydedupe.go — the state behind `rk notify`'s in-run dedupe: the same
// (server, title, normalised message) is delivered on a lengthening ladder
// instead of every time. The file sits beside the server's ledger and is only
// ever a cache of what was delivered — deleting it lets one repeat through.

const (
	// NotifyDedupeSuffix replaces the ledger's `.yaml` to name the dedupe file.
	NotifyDedupeSuffix = ".notify.json"
	ledgerSuffix       = ".yaml"

	// notifyResetAfter is how long a key may stay unseen before its count
	// restarts: a condition that recurs a day later is news again.
	notifyResetAfter = 24 * time.Hour

	notifyKeySep      = "\x1f"
	notifyDurationRe  = `\d+[smhd]\b`
	notifyDigitsRe    = `\d+`
	notifyPlaceholder = "#"

	// NotifySuppressedPrefix starts the run-log line a suppressed send leaves;
	// the wrapper's log scan reads it back.
	NotifySuppressedPrefix = "notify suppressed: "
)

// notifyLadder is the minimum gap between delivered sends of one key, indexed
// by deliveries so far (the last rung repeats).
var notifyLadder = [...]time.Duration{30 * time.Minute, time.Hour, 2 * time.Hour, 4 * time.Hour}

var (
	notifyDurationPattern = regexp.MustCompile(notifyDurationRe)
	notifyDigitsPattern   = regexp.MustCompile(notifyDigitsRe)
)

// NotifyEntry is one key's delivery history: the first and last delivered
// send and how many were delivered.
type NotifyEntry struct {
	First time.Time `json:"first"`
	Last  time.Time `json:"last"`
	N     int       `json:"n"`
}

// NotifyDedupe is the loaded dedupe file.
type NotifyDedupe struct {
	path    string
	entries map[string]NotifyEntry
}

// NotifyDedupePath is the dedupe file beside a ledger file.
func NotifyDedupePath(ledgerPath string) string {
	return strings.TrimSuffix(ledgerPath, ledgerSuffix) + NotifyDedupeSuffix
}

// NormalizeNotifyMessage lowercases msg and replaces durations (`45m`, `2h`)
// and then any remaining digit runs with `#`, so a reminder that differs only
// in its age or a PR number is the same message.
func NormalizeNotifyMessage(msg string) string {
	msg = strings.ToLower(msg)
	msg = notifyDurationPattern.ReplaceAllString(msg, notifyPlaceholder)
	return notifyDigitsPattern.ReplaceAllString(msg, notifyPlaceholder)
}

// NotifyKey is the dedupe key of a send.
func NotifyKey(server, title, message string) string {
	return server + notifyKeySep + title + notifyKeySep + NormalizeNotifyMessage(message)
}

// LoadNotifyDedupe reads the file tolerantly: a missing, unreadable or corrupt
// file is an empty history, so a send is never blocked by it.
func LoadNotifyDedupe(path string) *NotifyDedupe {
	d := &NotifyDedupe{path: path, entries: map[string]NotifyEntry{}}
	data, err := os.ReadFile(path)
	if err != nil {
		return d
	}
	var entries map[string]NotifyEntry
	if json.Unmarshal(data, &entries) != nil || entries == nil {
		return d
	}
	d.entries = entries
	return d
}

// Allow reports whether a send of key at now should be delivered, and the
// number of sends already delivered for the key (0 when unseen or reset).
func (d *NotifyDedupe) Allow(key string, now time.Time) (allowed bool, delivered int) {
	e, ok := d.entries[key]
	if !ok || e.N < 1 {
		return true, 0
	}
	gap := now.Sub(e.Last)
	if gap >= notifyResetAfter {
		return true, 0
	}
	rung := min(e.N-1, len(notifyLadder)-1)
	return gap >= notifyLadder[rung], e.N
}

// Record notes a delivered send of key at now and writes the file (0600,
// atomically). The file is re-read first so concurrent sends from one run
// keep each other's entries; entries unseen for a day are dropped.
func (d *NotifyDedupe) Record(key string, now time.Time) error {
	d.entries = LoadNotifyDedupe(d.path).entries
	e, ok := d.entries[key]
	if !ok || e.N < 1 || now.Sub(e.Last) >= notifyResetAfter {
		e = NotifyEntry{First: now}
		e.N = 0
	}
	e.Last, e.N = now, e.N+1
	d.entries[key] = e
	for k, other := range d.entries {
		if now.Sub(other.Last) >= notifyResetAfter {
			delete(d.entries, k)
		}
	}
	data, err := json.Marshal(d.entries)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(d.path), dirMode); err != nil {
		return err
	}
	return fsatomic.WriteFile(d.path, data, fileMode)
}

// AppendRunLogLine appends one line to the run log at path. Fail-silent, like
// the self-log: a relative or unwritable path does nothing.
func AppendRunLogLine(path, line string) {
	if !filepath.IsAbs(path) {
		return
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, fileMode)
	if err != nil {
		return
	}
	defer f.Close()
	_, _ = f.WriteString(line + "\n")
}
