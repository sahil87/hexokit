package tmux

import (
	"context"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
)

func TestParseFeatures(t *testing.T) {
	cases := []struct {
		name string
		raw  string
		want Features
	}{
		{"empty (stock tmux)", "", Features{}},
		{"whitespace only", "  \n\t ", Features{}},
		{"all three", "option-notify,no-target,no-pty\n", Features{OptionNotify: true, NoTarget: true, NoPTY: true}},
		{"subset with spaces", " option-notify , no-pty ", Features{OptionNotify: true, NoPTY: true}},
		{"unknown tokens ignored", "future-flag,no-target,other", Features{NoTarget: true}},
		{"unknown only", "something-else", Features{}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := ParseFeatures(tc.raw)
			if got != tc.want {
				t.Errorf("ParseFeatures(%q) = %+v, want %+v", tc.raw, got, tc.want)
			}
		})
	}
}

func TestFeaturesHelpers(t *testing.T) {
	if (Features{}).Any() {
		t.Fatal("zero Features.Any() = true, want false")
	}
	a := Features{OptionNotify: true, NoTarget: true, NoPTY: false}
	b := Features{OptionNotify: false, NoTarget: true, NoPTY: true}
	if !a.Any() {
		t.Fatal("non-zero Features.Any() = false, want true")
	}
	want := Features{NoTarget: true}
	if got := a.Intersect(b); got != want {
		t.Errorf("Intersect = %+v, want %+v", got, want)
	}
}

func TestProbeFeatures_CachesByBinaryIdentity(t *testing.T) {
	tmpDir := t.TempDir()
	stub := filepath.Join(tmpDir, "tmux")
	if err := os.WriteFile(stub, []byte("#!/bin/sh\necho option-notify,no-target,no-pty\n"), 0o755); err != nil {
		t.Fatalf("write stub: %v", err)
	}

	t.Setenv("PATH", tmpDir)
	resetFeaturesCacheForTest()
	t.Cleanup(resetFeaturesCacheForTest)

	origProbe := probeBinaryFeaturesFn
	t.Cleanup(func() { probeBinaryFeaturesFn = origProbe })

	var probes atomic.Int32
	var returnFeats Features
	returnFeats = Features{OptionNotify: true, NoTarget: true, NoPTY: true}
	probeBinaryFeaturesFn = func(ctx context.Context, binPath string) (Features, bool) {
		probes.Add(1)
		return returnFeats, true
	}

	got1 := ProbeFeatures(context.Background())
	got2 := ProbeFeatures(context.Background())
	if got1 != returnFeats || got2 != returnFeats {
		t.Fatalf("ProbeFeatures = (%+v, %+v), want %+v", got1, got2, returnFeats)
	}
	if probes.Load() != 1 {
		t.Fatalf("probe count = %d, want 1 (cached)", probes.Load())
	}

	// Replacing the binary (different size + mtime) must invalidate the cache.
	returnFeats = Features{OptionNotify: true}
	if err := os.WriteFile(stub, []byte("#!/bin/sh\n# upgraded binary\necho option-notify\n"), 0o755); err != nil {
		t.Fatalf("rewrite stub: %v", err)
	}
	future := time.Now().Add(2 * time.Second)
	if err := os.Chtimes(stub, future, future); err != nil {
		t.Fatalf("chtimes: %v", err)
	}

	got3 := ProbeFeatures(context.Background())
	if got3 != returnFeats {
		t.Fatalf("post-upgrade ProbeFeatures = %+v, want %+v", got3, returnFeats)
	}
	if probes.Load() != 2 {
		t.Fatalf("probe count after binary change = %d, want 2", probes.Load())
	}
}

func TestProbeFeatures_NonCacheableFailureDoesNotPoisonCache(t *testing.T) {
	tmpDir := t.TempDir()
	stub := filepath.Join(tmpDir, "tmux")
	if err := os.WriteFile(stub, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatalf("write stub: %v", err)
	}

	t.Setenv("PATH", tmpDir)
	resetFeaturesCacheForTest()
	t.Cleanup(resetFeaturesCacheForTest)

	origProbe := probeBinaryFeaturesFn
	t.Cleanup(func() { probeBinaryFeaturesFn = origProbe })

	var calls atomic.Int32
	probeBinaryFeaturesFn = func(ctx context.Context, binPath string) (Features, bool) {
		if calls.Add(1) == 1 {
			return Features{}, false
		}
		return Features{OptionNotify: true}, true
	}

	if got := ProbeFeatures(context.Background()); got != (Features{}) {
		t.Fatalf("first probe = %+v, want zero", got)
	}
	if got := ProbeFeatures(context.Background()); got != (Features{OptionNotify: true}) {
		t.Fatalf("second probe after transient failure = %+v, want OptionNotify=true", got)
	}
	if calls.Load() != 2 {
		t.Fatalf("probe calls = %d, want 2", calls.Load())
	}
}

func TestServerFeatures_DeadOrEmptyServer(t *testing.T) {
	if got := ServerFeatures(context.Background(), ""); got != (Features{}) {
		t.Fatalf("ServerFeatures empty = %+v, want zero", got)
	}
	// Non-existent test socket must return zero Features without starting a server.
	dead := "rk-test-feat-dead-nonexistent-0"
	if got := ServerFeatures(context.Background(), dead); got != (Features{}) {
		t.Fatalf("ServerFeatures dead = %+v, want zero", got)
	}
}
