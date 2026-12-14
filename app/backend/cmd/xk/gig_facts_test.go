package main

import (
	"context"
	"strings"
	"testing"

	"hexokit/internal/gigfacts"
	"hexokit/internal/gigfacts/gigfactstest"
	"hexokit/internal/gigsettings"
	"hexokit/internal/inject"
	"hexokit/internal/proctree"
	"hexokit/internal/promptscan"
	"hexokit/internal/testutil"
	"hexokit/internal/tmux"
)

// TestFactsAvailabilityThroughTheLoader: startup with no gig and no seed must
// leave the engines in the no-facts state (the OpenCode layout finds no
// composer), while a successfully loaded OpenCode-only set — one CLI, zero
// glyphs — still enables the layout parsers.
func TestFactsAvailabilityThroughTheLoader(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	// A fresh store per invocation: the package-global store survives across
	// -count runs, and a leftover OpenCode load from a previous run would be
	// re-applied by the failed startup below. Restore the daemon's store and
	// the fixture engine facts when done.
	origStore := gigFactsStore
	gigFactsStore = gigfacts.NewStore()
	t.Cleanup(func() {
		gigFactsStore = origStore
		facts, err := gigfacts.Parse(gigfactstest.ClisFullT(t))
		if err != nil {
			t.Fatal(err)
		}
		applyGigFacts(facts)
	})
	openCode := "┃\n┃ draft\n┃\n┃ Build · Model\n╹▀▀"

	// No gig and no seed: the daemon startup path holds the zero facts value
	// and must not mark facts available.
	t.Setenv("PATH", "")
	startGigFacts(context.Background())
	if got := promptscan.ScanComposerAtCursor(openCode, 0, 1); got.Found {
		t.Fatalf("startup with no gig and no seed found a composer: %+v", got)
	}
	if got := inject.CountOccurrences("[Pastedtext#1+2lines]", "zz", true, false); got != 0 {
		t.Errorf("chip counted with no facts: %d", got)
	}

	// A loaded OpenCode-only set (no composer glyph) runs the layout parsers.
	testutil.GigOnPath(t, testutil.GigStub{CLIsFull: testutil.GigResult([]map[string]any{{
		"name": "opencode", "installed": true,
		"process": map[string]any{"binary": "opencode"},
	}})})
	startGigFacts(context.Background())
	if got := promptscan.ScanComposerAtCursor(openCode, 0, 1); !got.Found || got.Text != "draft" {
		t.Fatalf("OpenCode-only facts did not parse the layout: %+v", got)
	}
	if got := promptscan.ScanComposerAtCursor("❯ typed\n", 0, 0); got.Found {
		t.Fatalf("glyph composer found with glyphless facts: %+v", got)
	}
}

func TestLoadGigFactsAppliesToEngines(t *testing.T) {
	// Clear the sets first so this proves the apply, not the TestMain install.
	proctree.SetAgentCommNames(map[string]bool{})
	promptscan.SetComposerGlyphs(nil)
	inject.SetScreenPatterns(nil, nil, nil, nil)
	t.Cleanup(func() {
		facts, err := gigfacts.Parse(gigfactstest.ClisFullT(t))
		if err != nil {
			t.Fatal(err)
		}
		applyGigFacts(facts)
	})

	if err := loadGigFacts(context.Background(), "test"); err != nil {
		t.Fatalf("loadGigFacts: %v", err)
	}
	if !proctree.IsAgentName("claude-code") {
		t.Error("process names were not applied")
	}
	if !promptscan.ScanComposerAtCursor("❯ typed\n", 0, 0).Found {
		t.Error("composer glyphs were not applied")
	}
	if got := inject.CountOccurrences("[Pastedtext#1+2lines]", "x", true, false); got == 0 {
		t.Error("paste-chip patterns were not applied")
	}
}

// stubNoGig makes every facts load report a missing gig.
func stubNoGig(t *testing.T) {
	t.Helper()
	orig := gigFactsLoadFn
	gigFactsLoadFn = func(context.Context) (gigfacts.Facts, error) {
		return gigfacts.Facts{}, gigsettings.ErrNotInstalled
	}
	t.Cleanup(func() { gigFactsLoadFn = orig })
}

// TestScreenFreeModesDoNotNeedGig: a raw capture and an observer-only await
// never read screen facts, so they keep working on a host without gig.
func TestScreenFreeModesDoNotNeedGig(t *testing.T) {
	stubNoGig(t)
	f := &muxFake{}
	installMuxFakes(t, f)

	if _, _, err := runMuxCmd(t, "capture", "%5", "--raw"); err != nil {
		t.Errorf("raw capture without gig: %v", err)
	}
	fastAwaitTick(t)
	s := &awaitScript{states: []string{tmux.AgentStateIdle.String()}, goneAt: -1}
	origDeps := muxAwaitDepsFn
	muxAwaitDepsFn = func(string) awaitDeps { return s.deps(t) }
	t.Cleanup(func() { muxAwaitDepsFn = origDeps })
	if _, _, err := runMuxCmd(t, "await", "%5"); err != nil {
		t.Errorf("observer await without gig: %v", err)
	}
	// --classify is the one capture mode that does need them.
	if _, _, err := runMuxCmd(t, "capture", "%5", "--classify"); err == nil || !strings.Contains(err.Error(), "gig is required") {
		t.Errorf("classify capture without gig: err = %v, want the install hint", err)
	}
}

// TestOperatorCheckStopsWithoutGig: the check verb runs the process walk, so it
// is facts-dependent even though the parent command's RunE does not run.
func TestOperatorCheckStopsWithoutGig(t *testing.T) {
	stubNoGig(t)
	_, _, err := check(t, "-L", "demo")
	if err == nil || !strings.Contains(err.Error(), "gig is required for xk operator check") {
		t.Errorf("operator check without gig: err = %v, want the install hint", err)
	}
}

func TestFactsDependentVerbStopsWithoutGig(t *testing.T) {
	orig := gigFactsLoadFn
	gigFactsLoadFn = func(context.Context) (gigfacts.Facts, error) {
		return gigfacts.Facts{}, gigsettings.ErrNotInstalled
	}
	t.Cleanup(func() { gigFactsLoadFn = orig })

	_, _, err := runMuxCmd(t, "process", "%5")
	if err == nil {
		t.Fatal("mux process ran with no gig")
	}
	const want = "gig is required for xk mux process: install it with shll install (brew install sahil87/tap/gig)"
	if !strings.Contains(err.Error(), want) {
		t.Errorf("error = %q, want the install hint %q", err, want)
	}
	if got := exitCode(err); got == 0 {
		t.Errorf("exit code = %d, want non-zero", got)
	}
}
