package main

import (
	"context"
	"errors"
	"fmt"

	"hexokit/internal/gigfacts"
	"hexokit/internal/gigsettings"
	"hexokit/internal/inject"
	"hexokit/internal/proctree"
	"hexokit/internal/promptscan"
	"hexokit/internal/snapshot"
	"hexokit/internal/tmux"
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

// gigFactsCurrentCacheFn reads the seed cache only when it names the gig
// executable on PATH — setup's check that a cache repair landed. It never runs
// gig, and is a seam for the same reason.
var gigFactsCurrentCacheFn = gigfacts.LoadCache

// gigFactsReloadFn reads gig's facts afresh and rewrites the seed — setup's
// consented refresh. It is a seam for the same reason.
var gigFactsReloadFn = gigfacts.Reload

// installHint renders the one install-hint sentence for a facts-dependent
// feature. gigfacts owns the sentence; this delegate keeps the cmd/xk call
// sites short.
func installHint(what string) string {
	return gigfacts.InstallHint(what)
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
		snapshot.SetResumableCommand(nil)
		snapshot.SetResumableCLI(nil)
		tmux.SetResumeArgvResolver(nil)
		chatLocator.FactsRefreshed()
		return
	}
	set := facts.ScreenSet()
	proctree.SetAgentCommNames(facts.CommNames())
	promptscan.SetComposerGlyphs(set.Composer)
	layouts := make([]promptscan.Layout, len(set.Layouts))
	for i, l := range set.Layouts {
		layouts[i] = promptscan.Layout(l)
	}
	promptscan.SetScreenLayouts(layouts, set.Dialogs)
	inject.SetScreenPatterns(set.PasteChips, set.ImageChips, set.WallTexts(), set.Popups)
	// Snapshot offers mark a window resumable when its recorded command names
	// a CLI that can resume a chat — process facts mapped to can.resume.
	snapshot.SetResumableCommand(facts.ResumableComm)
	snapshot.SetResumableCLI(facts.CanResume)
	tmux.SetResumeArgvResolver(facts.RecoverResumedChat)
	// A refresh may carry definitions that can newly resolve a chat, so the
	// locator's misses clear with it; found paths never do (a chat's file does
	// not move).
	chatLocator.FactsRefreshed()
}

// requireGigVersion enforces the gig floor for a verb that needs gig's
// facts commands: a missing gig gets the install hint, a too-old one names
// both versions. The comparison is doctor_gig.go's one definition.
func requireGigVersion(ctx context.Context, what string) error {
	version, err := gigVersionFn(ctx)
	if problem := gigVersionProblem(version, err); problem != nil {
		if errors.Is(err, gigsettings.ErrNotInstalled) {
			return errors.New(installHint(what))
		}
		return fmt.Errorf("%s: %w", what, problem)
	}
	return nil
}
