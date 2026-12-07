package main

import (
	"context"
	"errors"
	"fmt"

	"rk/internal/gigfacts"
	"rk/internal/gigsettings"
	"rk/internal/inject"
	"rk/internal/proctree"
	"rk/internal/promptscan"
)

// gigFactsLoadFn loads gig facts through gig (a current seed cache answers
// without running gig). It is a package-level seam so verb tests never touch
// the host's gig.
var gigFactsLoadFn = gigfacts.Load

// gigFactsReadFn reads gig's CLI definitions afresh — it always runs gig,
// never the identity cache. It is a seam for the same reason.
var gigFactsReadFn = gigfacts.Read

// gigFactsCacheFn reads only the seed cache — the hook writer's path, which
// never runs gig. It is a seam for the same reason.
var gigFactsCacheFn = gigfacts.ReadCache

// gigRequiredFormat is the one error a facts-dependent verb stops with when gig
// is missing: no silent fallback to a private copy of the facts (Rule 3).
const gigRequiredFormat = "gig is required for %s: install it with shll install (brew install sahil87/tap/gig)"

// installHint renders the one install-hint sentence for a facts-dependent
// feature.
func installHint(what string) string {
	return fmt.Sprintf(gigRequiredFormat, what)
}

// loadGigFacts loads gig's agent-CLI facts and applies them to every engine
// consumer (process names, composer glyphs, screen patterns). A missing gig is
// the install hint; any other read failure is wrapped as-is.
func loadGigFacts(ctx context.Context, what string) error {
	facts, err := gigFactsLoadFn(ctx)
	if err != nil {
		if errors.Is(err, gigsettings.ErrNotInstalled) {
			return errors.New(installHint(what))
		}
		return fmt.Errorf("read gig agent facts for %s: %w", what, err)
	}
	applyGigFacts(facts)
	return nil
}

// applyGigFacts installs the facts in the pure engine packages: proctree's
// process-name set, promptscan's composer glyphs, and inject's screen patterns.
// An unavailable set — the zero value the daemon holds when there is no gig and
// no seed, or any set with zero CLI definitions — leaves every engine in its
// no-facts state: no composer is found (the OpenCode layout included) and no
// process name classifies agent. A loaded set with zero glyphs still runs the
// layout parsers; availability is about the load, not the glyph count.
func applyGigFacts(facts gigfacts.Facts) {
	if len(facts.CLIs) == 0 {
		promptscan.ClearComposerGlyphs()
		proctree.SetAgentCommNames(map[string]bool{})
		inject.SetScreenPatterns(nil, nil, nil, nil)
		return
	}
	set := facts.ScreenSet()
	proctree.SetAgentCommNames(facts.CommNames())
	promptscan.SetComposerGlyphs(set.Composer)
	inject.SetScreenPatterns(set.PasteChips, set.ImageChips, set.WallTexts(), set.Popups)
}
