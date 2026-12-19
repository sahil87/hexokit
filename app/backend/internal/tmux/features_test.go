package tmux

import (
	"context"
	"fmt"
	"net"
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
		{"all four with stream-mux", "option-notify,no-target,no-pty,stream-mux\n", Features{OptionNotify: true, NoTarget: true, NoPTY: true, StreamMux: true}},
		{"all five with stream-mux-paced", "option-notify,no-target,no-pty,stream-mux,stream-mux-paced\n", Features{OptionNotify: true, NoTarget: true, NoPTY: true, StreamMux: true, StreamMuxPaced: true}},
		{"stream-mux standalone", "stream-mux", Features{StreamMux: true}},
		{"stream-mux-paced standalone", "stream-mux-paced", Features{StreamMuxPaced: true}},
		{"subset with spaces", " option-notify , no-pty , stream-mux-paced ", Features{OptionNotify: true, NoPTY: true, StreamMuxPaced: true}},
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

func TestServerFeatures_CachesBySocketIdentityAndEvicts(t *testing.T) {
	tmpRoot := t.TempDir()
	t.Setenv("TMUX_TMPDIR", tmpRoot)
	sockDir := filepath.Join(tmpRoot, fmt.Sprintf("tmux-%d", os.Getuid()))
	if err := os.MkdirAll(sockDir, 0o700); err != nil {
		t.Fatalf("mkdir sockDir: %v", err)
	}

	const serverName = "srv-feat-cache"
	sockPath := filepath.Join(sockDir, serverName)
	ln1, err := net.Listen("unix", sockPath)
	if err != nil {
		t.Fatalf("listen unix sock1: %v", err)
	}
	t.Cleanup(func() { _ = ln1.Close() })

	resetFeaturesCacheForTest()
	t.Cleanup(resetFeaturesCacheForTest)

	origProbe := probeServerFeaturesFn
	t.Cleanup(func() { probeServerFeaturesFn = origProbe })

	var probes atomic.Int32
	var wantFeats Features
	var cacheable atomic.Bool
	cacheable.Store(true)
	wantFeats = Features{OptionNotify: true, NoTarget: true, NoPTY: true, StreamMux: true, StreamMuxPaced: true}

	probeServerFeaturesFn = func(ctx context.Context, server string) (Features, bool) {
		probes.Add(1)
		if !cacheable.Load() {
			return Features{}, false
		}
		return wantFeats, true
	}

	// 1. Transient failure must not poison the cache.
	cacheable.Store(false)
	if got := ServerFeatures(context.Background(), serverName); got != (Features{}) {
		t.Fatalf("transient failure = %+v, want zero", got)
	}
	cacheable.Store(true)

	// 2. First successful probe populates cache; second hits cache without probing.
	got1 := ServerFeatures(context.Background(), serverName)
	got2 := ServerFeatures(context.Background(), serverName)
	if got1 != wantFeats || got2 != wantFeats {
		t.Fatalf("ServerFeatures = (%+v, %+v), want %+v", got1, got2, wantFeats)
	}
	if probes.Load() != 2 {
		t.Fatalf("probes after cache hit = %d, want 2 (1 failed + 1 cached)", probes.Load())
	}

	// 3. Explicit eviction forces a re-probe.
	EvictServerFeatures(serverName)
	_ = ServerFeatures(context.Background(), serverName)
	if probes.Load() != 3 {
		t.Fatalf("probes after EvictServerFeatures = %d, want 3", probes.Load())
	}

	// 4. Replacing the socket file (server restart with new inode/mtime) invalidates automatically.
	_ = ln1.Close()
	_ = os.Remove(sockPath)
	ln2, err := net.Listen("unix", sockPath)
	if err != nil {
		t.Fatalf("listen unix sock2: %v", err)
	}
	t.Cleanup(func() { _ = ln2.Close() })
	future := time.Now().Add(2 * time.Second)
	if err := os.Chtimes(sockPath, future, future); err != nil {
		t.Fatalf("chtimes sock2: %v", err)
	}

	wantFeats = Features{StreamMux: true}
	got3 := ServerFeatures(context.Background(), serverName)
	if got3 != wantFeats {
		t.Fatalf("post-restart ServerFeatures = %+v, want %+v", got3, wantFeats)
	}
	if probes.Load() != 4 {
		t.Fatalf("probes after socket replacement = %d, want 4", probes.Load())
	}
}
