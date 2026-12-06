package main

import (
	"context"
	"strings"
	"testing"

	"rk/internal/gigfacts"
	"rk/internal/gigfacts/gigfactstest"
	"rk/internal/gigsettings"
	"rk/internal/inject"
	"rk/internal/proctree"
	"rk/internal/promptscan"
)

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
	const want = "gig is required for rk mux process: install it with shll install (brew install sahil87/tap/gig)"
	if !strings.Contains(err.Error(), want) {
		t.Errorf("error = %q, want the install hint %q", err, want)
	}
	if got := exitCode(err); got == 0 {
		t.Errorf("exit code = %d, want non-zero", got)
	}
}
