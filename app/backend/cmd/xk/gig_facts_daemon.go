package main

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"hexokit/internal/gigfacts"
	"hexokit/internal/gigsettings"
)

// gigFactsWatchInterval is how often the daemon stats the gig executable off
// the derive tick. A brew upgrade changes the resolved Cellar path, so the stat
// notices a new gig without running it.
const gigFactsWatchInterval = 60 * time.Second

// gigFactsStore is the daemon's process-wide holder: one atomically swapped
// Facts value, shared by every in-process consumer.
var gigFactsStore = gigfacts.NewStore()

// chatLocator is the daemon's gig chat locator, reading facts through the
// store's getter so a refresh reaches it without a second wiring. Installed
// into sessions (the derive tick's conversation availability) and the api
// server (operator transcript paths) by serve; the CLI verbs never touch it.
var chatLocator = gigfacts.NewChatLocator(gigFactsStore.Get)

// startGigFacts seeds the daemon with the seed cache when it matches the
// installed gig, then reads gig once and replaces both. A failed read keeps the
// seed and logs one warning; no seed and no gig leaves the facts empty and logs
// the install hint. The facts are applied to the engine packages either way.
func startGigFacts(ctx context.Context) {
	gigFactsStore.Seed()
	if err := gigFactsStore.Refresh(ctx, applyGigFacts); err != nil {
		if errors.Is(err, gigsettings.ErrNotInstalled) {
			slog.Warn("agent CLI facts unavailable — " + installHint("agent detection and delivery"))
		} else {
			slog.Warn("gig agent facts refresh failed; keeping the seed cache", "error", err)
		}
		// A failed refresh leaves the seed (or nothing) in the store; apply
		// whatever it holds so the engines match it.
		applyGigFacts(gigFactsStore.Get())
	}
}

// watchGigFacts refreshes the facts when the installed gig changes. It lives on
// its own ticker, never the session derive tick (Plan Rule 1: gig is never run
// on a hot path).
func watchGigFacts(ctx context.Context) {
	ticker := time.NewTicker(gigFactsWatchInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if !gigFactsStore.IdentityChanged() {
				continue
			}
			if err := gigFactsStore.Refresh(ctx, applyGigFacts); err != nil {
				slog.Warn("gig changed but agent facts could not be reloaded", "error", err)
				continue
			}
			slog.Info("reloaded agent CLI facts after the installed gig changed")
		}
	}
}

// refreshGigFacts is the Settings > Agents refresh path: re-read through gig
// and re-apply. The caller already asked for a refresh, so an error is returned
// for its log rather than swallowed here.
func refreshGigFacts(ctx context.Context) error {
	return gigFactsStore.Refresh(ctx, applyGigFacts)
}
