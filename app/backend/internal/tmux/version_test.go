package tmux

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestParseVersion(t *testing.T) {
	cases := []struct {
		output    string
		wantOK    bool
		wantMajor int
		wantMinor int
		wantRaw   string
		wantBelow bool
	}{
		{"tmux 3.2a", true, 3, 2, "3.2a", true},
		{"tmux 3.3a", true, 3, 3, "3.3a", true},
		{"tmux 3.4", true, 3, 4, "3.4", true},
		{"tmux 3.6a", true, 3, 6, "3.6a", true},
		{"tmux 3.7", true, 3, 7, "3.7", true},
		// Exactly 3.8 (and 3.8a) is NOT below the floor — >= comparison.
		{"tmux 3.8", true, 3, 8, "3.8", false},
		{"tmux 3.8a", true, 3, 8, "3.8a", false},
		{"tmux 3.8a-hk1", true, 3, 8, "3.8a-hk1", false},
		{"tmux 3.9", true, 3, 9, "3.9", false},
		{"tmux 4.0", true, 4, 0, "4.0", false},
		{"tmux 2.9a", true, 2, 9, "2.9a", true},
		{"tmux 3.0", true, 3, 0, "3.0", true},
		{"tmux 3.8\n", true, 3, 8, "3.8", false},
		// Non-release shapes parse as unknown — never a warning, never a block.
		{"tmux next-3.7", false, 0, 0, "", false},
		{"tmux 3.2a-3ubuntu1", false, 0, 0, "", false},
		{"tmux master", false, 0, 0, "", false},
		{"", false, 0, 0, "", false},
		{"garbage", false, 0, 0, "", false},
	}
	for _, tc := range cases {
		t.Run(tc.output, func(t *testing.T) {
			v, ok := ParseVersion(tc.output)
			if ok != tc.wantOK {
				t.Fatalf("ParseVersion(%q) ok = %v, want %v", tc.output, ok, tc.wantOK)
			}
			if !ok {
				return
			}
			if v.Major != tc.wantMajor || v.Minor != tc.wantMinor || v.Raw != tc.wantRaw {
				t.Errorf("ParseVersion(%q) = %+v, want %d.%d raw %q", tc.output, v, tc.wantMajor, tc.wantMinor, tc.wantRaw)
			}
			if v.BelowFloor() != tc.wantBelow {
				t.Errorf("ParseVersion(%q).BelowFloor() = %v, want %v", tc.output, v.BelowFloor(), tc.wantBelow)
			}
		})
	}
}

// TestParseVersionToken pins the bare-token grammar consumed by the
// `#{version}` server probe — no `tmux ` prefix, same unknown semantics.
func TestParseVersionToken(t *testing.T) {
	cases := []struct {
		name      string
		token     string
		wantOK    bool
		wantMajor int
		wantMinor int
		wantRaw   string
	}{
		{"release with suffix", "3.2a", true, 3, 2, "3.2a"},
		{"hexokit fork stamp", "3.8a-hk1", true, 3, 8, "3.8a-hk1"},
		{"plain release", "3.4", true, 3, 4, "3.4"},
		{"major bump", "4.0", true, 4, 0, "4.0"},
		{"trailing newline", "3.4\n", true, 3, 4, "3.4"},
		{"snapshot", "next-3.7", false, 0, 0, ""},
		{"vendor suffix", "3.2a-3ubuntu1", false, 0, 0, ""},
		{"client -V shape", "tmux 3.4", false, 0, 0, ""},
		{"empty", "", false, 0, 0, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			v, ok := parseVersionToken(tc.token)
			if ok != tc.wantOK {
				t.Fatalf("parseVersionToken(%q) ok = %v, want %v", tc.token, ok, tc.wantOK)
			}
			if ok && (v.Major != tc.wantMajor || v.Minor != tc.wantMinor || v.Raw != tc.wantRaw) {
				t.Errorf("parseVersionToken(%q) = %+v, want %d.%d raw %q", tc.token, v, tc.wantMajor, tc.wantMinor, tc.wantRaw)
			}
		})
	}
}

// TestParseVersion_Fork pins the `-hk<N>` stamp, 0 on stock tmux.
func TestParseVersion_Fork(t *testing.T) {
	for output, want := range map[string]int{"tmux 3.8a": 0, "tmux 3.8a-hk1": 1, "tmux 3.8-hk12": 12} {
		if v, ok := ParseVersion(output); !ok || v.Fork != want {
			t.Errorf("ParseVersion(%q) = %+v, %v, want fork %d", output, v, ok, want)
		}
	}
}

// TestVersionOlderThan pins the drift predicate: strict major.minor ordering,
// then the fork stamp, letter suffixes ignored, one-directional (a newer server never reads as drift).
func TestVersionOlderThan(t *testing.T) {
	v := func(major, minor int) Version { return Version{Major: major, Minor: minor} }
	cases := []struct {
		name      string
		a, b      Version
		wantOlder bool
	}{
		{"minor older", v(3, 2), v(3, 5), true},
		{"major older", v(2, 9), v(3, 0), true},
		{"equal", v(3, 4), v(3, 4), false},
		{"suffix-only difference is not older", Version{Major: 3, Minor: 2, Raw: "3.2"}, Version{Major: 3, Minor: 2, Raw: "3.2a"}, false},
		{"server ahead is not older", v(3, 5), v(3, 4), false},
		{"stock is older than the fork", v(3, 8), Version{Major: 3, Minor: 8, Fork: 1}, true},
		{"earlier fork stamp is older", Version{Major: 3, Minor: 8, Fork: 1}, Version{Major: 3, Minor: 8, Fork: 2}, true},
		{"fork is not older than stock", Version{Major: 3, Minor: 8, Fork: 1}, v(3, 8), false},
		{"minor outranks the fork stamp", v(3, 9), Version{Major: 3, Minor: 8, Fork: 1}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.a.OlderThan(tc.b); got != tc.wantOlder {
				t.Errorf("%d.%d OlderThan %d.%d = %v, want %v", tc.a.Major, tc.a.Minor, tc.b.Major, tc.b.Minor, got, tc.wantOlder)
			}
		})
	}
}

// TestServerVersion_ProbeFailureIsUnknown mirrors the CurrentVersion probe
// contract for the server-side probe: a failed exec is unknown, never an
// error. A pre-canceled context fails immediately, so no real tmux is needed.
func TestServerVersion_ProbeFailureIsUnknown(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, ok := ServerVersion(ctx, "rk-nonexistent-probe"); ok {
		t.Error("ServerVersion with a canceled ctx must report unknown")
	}
}

// TestCurrentVersion_ProbeFailureIsUnknown proves a failed probe (tmux
// present but `-V` errors/times out) yields unknown rather than propagating
// an error — unknown never warns and never blocks. A pre-canceled context
// fails the exec immediately, so no real tmux is required.
func TestCurrentVersion_ProbeFailureIsUnknown(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, ok := CurrentVersion(ctx); ok {
		t.Error("CurrentVersion with a canceled ctx must report unknown")
	}
}

func TestHasBuiltinKillServerGuard(t *testing.T) {
	cases := []struct {
		input string
		want  bool
	}{
		{"3.8a-hk4", true},
		{"3.8a-hk5", true},
		{"tmux 3.8a-hk4", true},
		{"tmux 3.8a-hk5\n", true},
		{"3.9-hk4", true},
		{"4.0-hk1", true},
		{"tmux 4.0-hk1", true},
		{"3.8a-hk3", false},
		{"tmux 3.8a-hk3", false},
		{"3.8a-hk1", false},
		{"3.7a-hk5", false},
		{"3.8a", false},
		{"tmux 3.8a", false},
		{"3.9", false},
		{"4.0", false},
		{"next-3.9", false},
		{"", false},
		{"garbage", false},
	}
	for _, tc := range cases {
		t.Run(tc.input, func(t *testing.T) {
			if got := HasBuiltinKillServerGuard(tc.input); got != tc.want {
				t.Errorf("HasBuiltinKillServerGuard(%q) = %v, want %v", tc.input, got, tc.want)
			}
		})
	}
}

func TestVersionOfBinary(t *testing.T) {
	dir := t.TempDir()
	guarded := filepath.Join(dir, "tmux-guarded")
	if err := os.WriteFile(guarded, []byte("#!/bin/sh\necho 'tmux 3.8a-hk5'\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	stock := filepath.Join(dir, "tmux-stock")
	if err := os.WriteFile(stock, []byte("#!/bin/sh\necho 'tmux 3.8a'\n"), 0o755); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	v, ok := VersionOfBinary(ctx, guarded)
	if !ok || v.Raw != "3.8a-hk5" || !v.HasBuiltinKillServerGuard() {
		t.Errorf("VersionOfBinary(guarded) = %+v, %v; want 3.8a-hk5 with built-in guard", v, ok)
	}
	v, ok = VersionOfBinary(ctx, stock)
	if !ok || v.Raw != "3.8a" || v.HasBuiltinKillServerGuard() {
		t.Errorf("VersionOfBinary(stock) = %+v, %v; want 3.8a without built-in guard", v, ok)
	}
	if _, ok := VersionOfBinary(ctx, ""); ok {
		t.Error("VersionOfBinary(\"\") must report unknown")
	}
	if _, ok := VersionOfBinary(ctx, filepath.Join(dir, "nonexistent")); ok {
		t.Error("VersionOfBinary(nonexistent) must report unknown")
	}
}
