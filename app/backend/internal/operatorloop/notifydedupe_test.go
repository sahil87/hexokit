package operatorloop

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

var dedupeT0 = time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)

func TestNormalizeNotifyMessage(t *testing.T) {
	cases := []struct{ in, want string }{
		{"Waiting 45m on #1229", "waiting # on ##"},
		{"waiting 2h on #1230", "waiting # on ##"},
		{"Prompt open 1d 3h", "prompt open # #"},
		{"PR 41 has 3 failing checks", "pr # has # failing checks"},
		{"no digits here", "no digits here"},
		{"5 minutes later", "# minutes later"},
		{"1h30m", "#h#"},
		{"", ""},
	}
	for _, tc := range cases {
		if got := NormalizeNotifyMessage(tc.in); got != tc.want {
			t.Errorf("NormalizeNotifyMessage(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
	if NormalizeNotifyMessage("waiting 45m on #1229") != NormalizeNotifyMessage("Waiting 2h on #1230") {
		t.Error("messages differing only in age and number must normalise equal")
	}
}

func TestNotifyKeySeparatesServerTitleAndMessage(t *testing.T) {
	a := NotifyKey("s", "item", "msg 1")
	for name, other := range map[string]string{
		"server":  NotifyKey("t", "item", "msg 1"),
		"title":   NotifyKey("s", "other", "msg 1"),
		"message": NotifyKey("s", "item", "different"),
	} {
		if a == other {
			t.Errorf("a different %s shares the key", name)
		}
	}
	if a != NotifyKey("s", "item", "MSG 99") {
		t.Error("digits and case must not separate keys")
	}
}

func TestNotifyDedupeLadderSpacing(t *testing.T) {
	path := filepath.Join(t.TempDir(), "x.notify.json")
	key := NotifyKey("s", "a", "waiting 1h")
	now := dedupeT0
	d := LoadNotifyDedupe(path)
	if ok, n := d.Allow(key, now); !ok || n != 0 {
		t.Fatalf("first send: allowed %v n %d", ok, n)
	}
	if err := d.Record(key, now); err != nil {
		t.Fatal(err)
	}
	// Ten minutes later is held back.
	if ok, n := LoadNotifyDedupe(path).Allow(key, now.Add(10*time.Minute)); ok || n != 1 {
		t.Errorf("at +10m: allowed %v n %d, want held back after 1 delivery", ok, n)
	}
	// Then gaps of 30m, 1h, 2h, 4h, 4h since the last delivered send.
	for i, gap := range []time.Duration{30 * time.Minute, time.Hour, 2 * time.Hour, 4 * time.Hour, 4 * time.Hour} {
		d := LoadNotifyDedupe(path)
		if ok, _ := d.Allow(key, now.Add(gap-time.Second)); ok {
			t.Errorf("send %d: allowed %s early", i+2, time.Second)
		}
		now = now.Add(gap)
		if ok, n := d.Allow(key, now); !ok || n != i+1 {
			t.Fatalf("send %d at gap %s: allowed %v n %d", i+2, gap, ok, n)
		}
		if err := d.Record(key, now); err != nil {
			t.Fatal(err)
		}
	}
}

func TestNotifyDedupeResetsAfterADay(t *testing.T) {
	path := filepath.Join(t.TempDir(), "x.notify.json")
	d := LoadNotifyDedupe(path)
	for i := 0; i < 3; i++ {
		_ = d.Record("k", dedupeT0.Add(time.Duration(i)*5*time.Hour))
	}
	last := dedupeT0.Add(10 * time.Hour)
	if ok, _ := LoadNotifyDedupe(path).Allow("k", last.Add(notifyResetAfter-time.Minute)); !ok {
		// 4h rung has long passed; this just proves the day boundary is not what blocks it.
		t.Error("send after the full ladder gap was held back")
	}
	late := last.Add(notifyResetAfter)
	if ok, n := LoadNotifyDedupe(path).Allow("k", late); !ok || n != 0 {
		t.Errorf("after 24h: allowed %v n %d, want a fresh start", ok, n)
	}
	d = LoadNotifyDedupe(path)
	if err := d.Record("k", late); err != nil {
		t.Fatal(err)
	}
	if ok, n := LoadNotifyDedupe(path).Allow("k", late.Add(time.Minute)); ok || n != 1 {
		t.Errorf("after the reset send: allowed %v n %d, want the count restarted at 1", ok, n)
	}
}

func TestNotifyDedupeTolerantLoad(t *testing.T) {
	dir := t.TempDir()
	for name, content := range map[string]string{
		"missing": "", "corrupt": "{not json", "wrong shape": `["a"]`, "null": "null", "empty": "",
	} {
		path := filepath.Join(dir, name+".notify.json")
		if name != "missing" {
			if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		d := LoadNotifyDedupe(path)
		if ok, n := d.Allow("k", dedupeT0); !ok || n != 0 {
			t.Errorf("%s: allowed %v n %d, want allow", name, ok, n)
		}
		if err := d.Record("k", dedupeT0); err != nil {
			t.Errorf("%s: Record = %v, want a clean overwrite", name, err)
		}
	}
	// A zero count or garbage entry never blocks.
	path := filepath.Join(dir, "zero.notify.json")
	_ = os.WriteFile(path, []byte(`{"k":{"first":"2026-12-02T10:00:00Z","last":"2026-12-02T10:00:00Z","n":0}}`), 0o600)
	if ok, _ := LoadNotifyDedupe(path).Allow("k", dedupeT0); !ok {
		t.Error("an n=0 entry blocked a send")
	}
	// An unreadable path (a directory) allows too.
	if ok, _ := LoadNotifyDedupe(dir).Allow("k", dedupeT0); !ok {
		t.Error("an unreadable path blocked a send")
	}
}

func TestNotifyDedupeRecordFilePermissionsAndPruning(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nested", "x.notify.json")
	d := LoadNotifyDedupe(path)
	_ = d.Record("stale", dedupeT0)
	if err := d.Record("fresh", dedupeT0.Add(notifyResetAfter+time.Hour)); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Errorf("mode = %v, want 0600", info.Mode().Perm())
	}
	entries := LoadNotifyDedupe(path).entries
	if _, ok := entries["stale"]; ok || len(entries) != 1 {
		t.Errorf("entries = %v, want the day-old key pruned", entries)
	}
}

func TestNotifyDedupeKeepsAConcurrentKeysEntry(t *testing.T) {
	path := filepath.Join(t.TempDir(), "x.notify.json")
	first, second := LoadNotifyDedupe(path), LoadNotifyDedupe(path)
	_ = first.Record("a", dedupeT0)
	_ = second.Record("b", dedupeT0)
	entries := LoadNotifyDedupe(path).entries
	if len(entries) != 2 {
		t.Errorf("entries = %v, want both keys kept", entries)
	}
}

func TestNotifyDedupePathBesideTheLedger(t *testing.T) {
	if got := NotifyDedupePath("/state/hexokit/operator/tmp-tmux--1000-dev.yaml"); got != "/state/hexokit/operator/tmp-tmux--1000-dev.notify.json" {
		t.Errorf("path = %q", got)
	}
}

func TestAppendRunLogLine(t *testing.T) {
	path := filepath.Join(t.TempDir(), "run.log")
	AppendRunLogLine(path, "one")
	AppendRunLogLine(path, "two")
	AppendRunLogLine("relative.log", "x")
	AppendRunLogLine(filepath.Join(t.TempDir(), "missing", "run.log"), "x")
	if data, _ := os.ReadFile(path); string(data) != "one\ntwo\n" {
		t.Errorf("log = %q", data)
	}
	if _, err := os.Stat("relative.log"); !os.IsNotExist(err) {
		t.Error("a relative path wrote a file")
	}
}
