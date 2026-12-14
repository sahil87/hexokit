package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"hexokit/internal/cron"
)

// NOTE (tmux safety): rm/mute/pin mutate the entry file on local disk only —
// no tmux subprocess on any path.

// seedCronEntry writes the fixture file and returns its path.
func seedCronEntry(t *testing.T, dir string) string {
	t.Helper()
	writeCronFixture(t, dir, "work", `
entries:
  - id: a3f9
    name: hourly sweep
    schedule: { kind: every, interval: 1h }
    target: { kind: pane, pane: "%42" }
    payload: "sweep"
`)
	return filepath.Join(dir, "work.yaml")
}

// TestCronRmMutePin: the mutation verbs flip/remove via the cron helpers,
// confirm on stdout, and --off unsets.
func TestCronRmMutePin(t *testing.T) {
	dir := stubCronDir(t)
	stubCronTMUX(t)
	seedCronEntry(t, dir)

	stdout, _, err := runCronCmd(t, "mute", "a3f9")
	if err != nil || !strings.Contains(stdout, "muted a3f9") {
		t.Fatalf("mute: stdout=%q err=%v, want a muted confirmation", stdout, err)
	}
	if e := loadCronEntries(t, dir, "work"); !e[0].Muted {
		t.Error("muted = false after mute, want true")
	}

	stdout, _, err = runCronCmd(t, "mute", "a3f9", "--off")
	if err != nil || !strings.Contains(stdout, "unmuted a3f9") {
		t.Fatalf("mute --off: stdout=%q err=%v, want an unmuted confirmation", stdout, err)
	}
	if e := loadCronEntries(t, dir, "work"); e[0].Muted {
		t.Error("muted = true after mute --off, want false")
	}

	stdout, _, err = runCronCmd(t, "pin", "a3f9")
	if err != nil || !strings.Contains(stdout, "pinned a3f9") {
		t.Fatalf("pin: stdout=%q err=%v, want a pinned confirmation", stdout, err)
	}
	if e := loadCronEntries(t, dir, "work"); !e[0].Pinned {
		t.Error("pinned = false after pin, want true")
	}

	if _, _, err := runCronCmd(t, "pin", "a3f9", "--off"); err != nil {
		t.Fatalf("pin --off: %v", err)
	}
	if e := loadCronEntries(t, dir, "work"); e[0].Pinned {
		t.Error("pinned = true after pin --off, want false")
	}

	stdout, _, err = runCronCmd(t, "rm", "a3f9")
	if err != nil || !strings.Contains(stdout, "removed a3f9") {
		t.Fatalf("rm: stdout=%q err=%v, want a removed confirmation", stdout, err)
	}
	if e := loadCronEntries(t, dir, "work"); len(e) != 0 {
		t.Errorf("entries = %v after rm, want empty", e)
	}
}

// TestCronMutUnknownID: an unknown id exits non-zero with `no entry <id>` on
// stderr across all three verbs.
func TestCronMutUnknownID(t *testing.T) {
	dir := stubCronDir(t)
	stubCronTMUX(t)
	seedCronEntry(t, dir)

	for _, args := range [][]string{{"rm", "zzzz"}, {"mute", "zzzz"}, {"pin", "zzzz"}, {"mute", "zzzz", "--off"}} {
		_, _, err := runCronCmd(t, args...)
		if err == nil {
			t.Fatalf("%v: err = nil, want non-zero", args)
		}
		if !strings.Contains(err.Error(), "no entry zzzz") {
			t.Errorf("%v: err = %v, want `no entry zzzz`", args, err)
		}
	}
}

// TestCronMutCorruptFileRefuses: a corrupt entry file makes every mutation
// verb exit 1 without truncating the file.
func TestCronMutCorruptFileRefuses(t *testing.T) {
	t.Setenv("TMUX_PANE", "")
	for _, args := range [][]string{
		{"add", "sweep", "--every", "1h", "--role", "operator"},
		{"rm", "a3f9"},
		{"mute", "a3f9"},
		{"mute", "a3f9", "--for", "1h"},
		{"mute", "a3f9", "--off"},
		{"pin", "a3f9"},
		{"pin", "a3f9", "--off"},
		{"edit", "a3f9", "--name", "edited"},
	} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			dir := stubCronDir(t)
			stubCronTMUX(t)
			path := filepath.Join(dir, "work.yaml")
			corrupt := []byte("{{{{ not yaml")
			if err := os.WriteFile(path, corrupt, 0o600); err != nil {
				t.Fatal(err)
			}
			_, _, err := runCronCmd(t, args...)
			if err == nil || !strings.Contains(err.Error(), "refusing to mutate") {
				t.Fatalf("err = %v, want the refusing-to-mutate error", err)
			}
			if code := exitCode(err); code != 1 {
				t.Errorf("exit code = %d, want 1 for a store failure", code)
			}
			after, _ := os.ReadFile(path)
			if string(after) != string(corrupt) {
				t.Error("corrupt entry file was modified by a refused mutation")
			}
		})
	}
}

func TestCronEditEntriesBusy(t *testing.T) {
	dir := stubCronDir(t)
	stubCronTMUX(t)
	seedCronEntry(t, dir)
	lock, err := os.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Close()
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		t.Fatal(err)
	}

	_, stderr, err := runCronCmd(t, "edit", "a3f9", "--name", "edited")
	if !errors.Is(err, cron.ErrEntriesBusy) || exitCode(err) != 1 {
		t.Fatalf("err = %v, exit code = %d, want ErrEntriesBusy and exit code 1", err, exitCode(err))
	}
	if !strings.Contains(stderr, "cron entries busy — retry") {
		t.Errorf("stderr = %q, want the entry lock retry message", stderr)
	}
}

// TestCronMuteFor: --for <dur> writes a muted_until lease (and no muted flag)
// and confirms with the RFC3339 expiry; the clock is pinned via cronNowFn.
func TestCronMuteFor(t *testing.T) {
	dir := stubCronDir(t)
	stubCronTMUX(t)
	seedCronEntry(t, dir)
	origNow := cronNowFn
	cronNowFn = func() time.Time { return time.Unix(1757000000, 0).In(time.Local) }
	t.Cleanup(func() { cronNowFn = origNow })

	stdout, _, err := runCronCmd(t, "mute", "a3f9", "--for", "5m")
	if err != nil {
		t.Fatalf("mute --for: %v", err)
	}
	wantUntil := time.Unix(1757000000, 0).In(time.Local).Add(5 * time.Minute)
	if want := "muted a3f9 until " + wantUntil.Format(time.RFC3339); !strings.Contains(stdout, want) {
		t.Errorf("stdout = %q, want %q", stdout, want)
	}
	entries := loadCronEntries(t, dir, "work")
	if len(entries) != 1 || entries[0].MutedUntil != wantUntil.Unix() {
		t.Fatalf("entries = %+v, want muted_until %d", entries, wantUntil.Unix())
	}
	if entries[0].Muted {
		t.Error("muted flag set alongside the lease — a lease clears the indefinite flag")
	}
	raw, err := os.ReadFile(filepath.Join(dir, "work.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), "muted_until:") {
		t.Errorf("file = %s, want a muted_until key", raw)
	}
	if strings.Contains(string(raw), "muted: ") {
		t.Errorf("file = %s, want no muted: key", raw)
	}
}

// TestCronMuteForUsageErrors: --for 0s, a negative duration, and --for with
// --off are usage-class (exit 2) and leave the file untouched.
func TestCronMuteForUsageErrors(t *testing.T) {
	for _, args := range [][]string{
		{"mute", "a3f9", "--for", "0s"},
		{"mute", "a3f9", "--for", "-5m"},
		{"mute", "a3f9", "--for", "5m", "--off"},
	} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			dir := stubCronDir(t)
			stubCronTMUX(t)
			path := seedCronEntry(t, dir)
			before, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			_, _, err = runCronCmd(t, args...)
			if err == nil {
				t.Fatalf("%v: err = nil, want a usage error", args)
			}
			if code := exitCode(err); code != exitUsage {
				t.Errorf("%v: exit code = %d, want %d", args, code, exitUsage)
			}
			after, _ := os.ReadFile(path)
			if string(after) != string(before) {
				t.Errorf("%v: entry file modified by a rejected mutation", args)
			}
		})
	}
}

// TestCronRmMuteJSONReceipts: --json prints one envelope document per verb —
// rm carries {id, removed:true}; the bare mute carries {id, muted:true}; --off
// carries muted:false; the --for lease adds the RFC3339 until. Pin is
// unchanged (no --json).
func TestCronRmMuteJSONReceipts(t *testing.T) {
	dir := stubCronDir(t)
	stubCronTMUX(t)
	seedCronEntry(t, dir)
	origNow := cronNowFn
	cronNowFn = func() time.Time { return time.Unix(cronAddFixedNow, 0).In(time.Local) }
	t.Cleanup(func() { cronNowFn = origNow })

	stdout, _, err := runCronCmd(t, "mute", "a3f9", "--json")
	if err != nil {
		t.Fatalf("mute: %v", err)
	}
	assertEnvelopeResult(t, stdout, map[string]any{"id": "a3f9", "muted": true})

	stdout, _, err = runCronCmd(t, "mute", "a3f9", "--off", "--json")
	if err != nil {
		t.Fatalf("mute --off: %v", err)
	}
	assertEnvelopeResult(t, stdout, map[string]any{"id": "a3f9", "muted": false})

	stdout, _, err = runCronCmd(t, "mute", "a3f9", "--for", "30m", "--json")
	if err != nil {
		t.Fatalf("mute --for: %v", err)
	}
	var doc struct {
		OK     bool `json:"ok"`
		Result struct {
			ID    string `json:"id"`
			Muted bool   `json:"muted"`
			Until string `json:"until"`
		} `json:"result"`
	}
	if err := json.Unmarshal(bytes.TrimSpace([]byte(stdout)), &doc); err != nil {
		t.Fatalf("mute --for stdout is not one JSON document: %v (%q)", err, stdout)
	}
	wantUntil := time.Unix(cronAddFixedNow, 0).In(time.Local).Add(30 * time.Minute).Format(time.RFC3339)
	if !doc.OK || doc.Result.ID != "a3f9" || !doc.Result.Muted || doc.Result.Until != wantUntil {
		t.Errorf("mute --for receipt = %+v, want {a3f9, muted, until %s}", doc, wantUntil)
	}

	stdout, _, err = runCronCmd(t, "rm", "a3f9", "--json")
	if err != nil {
		t.Fatalf("rm: %v", err)
	}
	assertEnvelopeResult(t, stdout, map[string]any{"id": "a3f9", "removed": true})
	if e := loadCronEntries(t, dir, "work"); len(e) != 0 {
		t.Errorf("entries = %d after rm, want 0", len(e))
	}

	// An unknown id under --json is the operational envelope with exit 1.
	stdout, _, err = runCronCmd(t, "rm", "zz99", "--json")
	if err == nil || exitCode(err) != 1 {
		t.Fatalf("rm unknown id: err = %v, want exit 1", err)
	}
	if doc := parseFailureEnvelope(t, centralFailureEnvelope(t, stdout, err)); doc.Code != "operational" || doc.Message != "no entry zz99" {
		t.Errorf("failure envelope = %+v, want %s: %s", doc, "operational", "no entry zz99")
	}
}
