package main

import (
	"context"
	"log/slog"
	"runtime"
	"time"

	"hexokit/internal/daemon/autostart"
	"hexokit/internal/settings"
	"hexokit/internal/snapshot"
)

const autostartStatusProbeTimeout = 5 * time.Second

var (
	autorestoreEnabledFn = func() bool { return settings.Load().DaemonAutorestore }
	autostartBackendFor  = autostart.For
	runAutorestoreFn     = snapshot.RunAutorestoreOnBoot
)

// startAutorestoreOnBoot runs boot-cohort autorestore asynchronously after
// ReconcileOnStartup and snapshotter.Start when daemon.autorestore is true and
// the OS service manager holds an active autostart registration. Never blocks
// HTTP listen.
func startAutorestoreOnBoot(ctx context.Context, snapStore *snapshot.Store, liveServers []string, bootID string, logger *slog.Logger) {
	if snapStore == nil || !autorestoreEnabledFn() {
		return
	}
	if logger == nil {
		logger = slog.Default()
	}
	go func() {
		backend, err := autostartBackendFor(runtime.GOOS)
		if err != nil {
			logger.Debug("snapshot: boot autorestore skipped (autostart unsupported)", "err", err)
			return
		}
		stCtx, cancel := context.WithTimeout(ctx, autostartStatusProbeTimeout)
		st, err := backend.Status(stCtx)
		cancel()
		if err != nil {
			logger.Debug("snapshot: boot autorestore skipped (autostart status probe failed)", "err", err)
			return
		}
		if !st.IsActive() {
			logger.Debug("snapshot: boot autorestore skipped (autostart inactive)", "summary", st.Summary())
			return
		}
		runAutorestoreFn(ctx, snapshot.AutorestoreOptions{
			Enabled:          true,
			AutostartEnabled: true,
			CurrentBootID:    bootID,
			Store:            snapStore,
			LiveServers:      liveServers,
			Logger:           logger,
		})
	}()
}
