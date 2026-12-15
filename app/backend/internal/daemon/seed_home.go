package daemon

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"

	"hexokit/internal/fsatomic"
	"hexokit/internal/snapshot"
	"hexokit/internal/tmux"
)

const (
	// DefaultHomeServer is the tmux server socket name seeded on a fresh install.
	DefaultHomeServer = "home"
	// DefaultHomeSession is the initial group (tmux session) seeded inside DefaultHomeServer.
	DefaultHomeSession = "home"
	// DefaultHomeWindow is the initial tab (tmux window) seeded inside DefaultHomeSession.
	DefaultHomeWindow = "home"

	homeSeededDirMode  = 0o755
	homeSeededFileMode = 0o644
)

// SeedHomeOptions configures SeedHomeWorkspaceIfFresh. Zero-value function
// fields fall back to the production tmux/slog implementations so tests can
// inject fakes without touching real tmux sockets or $HOME.
type SeedHomeOptions struct {
	AllowlistActive bool
	MarkerPath      string
	LiveServers     []string
	SnapStore       *snapshot.Store
	HomeDir         func() string
	CreateSession   func(server, session, window, cwd string) error
	Logger          *slog.Logger
}

// SeedHomeWorkspaceIfFresh seeds a one-time `home` workspace (server `home`,
// session `home`, window `home` at $HOME) when all four fresh-install guards
// pass: no RK_SERVER_ALLOWLIST, no <state>/home-seeded marker, no live
// non-infra user workspaces, and no snapshot/tombstone/cohort history on disk.
//
// Errors are non-fatal to daemon startup; the marker is written atomically
// only after session creation succeeds (or best-effort when an existing
// workspace/snapshot proves this is not a fresh install).
func SeedHomeWorkspaceIfFresh(ctx context.Context, opts SeedHomeOptions) (bool, error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}
	logger := opts.Logger
	if logger == nil {
		logger = slog.Default()
	}

	// Guard 1: allowlisted / e2e test rigs must never seed or write a marker.
	if opts.AllowlistActive || strings.TrimSpace(os.Getenv(tmux.ServerAllowlistEnv)) != "" {
		logger.Debug("home seed skipped: server allowlist active")
		return false, nil
	}

	if opts.MarkerPath == "" {
		logger.Debug("home seed skipped: empty marker path")
		return false, nil
	}

	// Guard 2: one-time marker already exists (or cannot be stat'd safely).
	if _, err := os.Stat(opts.MarkerPath); err == nil {
		logger.Debug("home seed skipped: marker present", "path", opts.MarkerPath)
		return false, nil
	} else if !os.IsNotExist(err) {
		logger.Warn("home seed skipped: stat marker failed", "path", opts.MarkerPath, "err", err)
		return false, err
	}

	// Guard 3: any live non-infra user workspace means this is not a fresh install.
	if hasLiveUserWorkspace(opts.LiveServers) {
		logger.Debug("home seed skipped: live user workspace present")
		writeSeedMarkerBestEffort(opts.MarkerPath, "existing-live-workspace", logger)
		return false, nil
	}

	// Guard 4: any snapshot, tombstone, or cohort history means existing/post-reboot install.
	hasHistory, err := hasSnapshotHistory(opts.SnapStore, logger)
	if err != nil {
		// Fail closed on corrupt/unreadable recovery state without writing the marker.
		return false, nil
	}
	if hasHistory {
		logger.Debug("home seed skipped: snapshot history present")
		writeSeedMarkerBestEffort(opts.MarkerPath, "existing-snapshot-history", logger)
		return false, nil
	}

	homeDirFn := opts.HomeDir
	if homeDirFn == nil {
		homeDirFn = tmux.ServerBirthDir
	}
	createFn := opts.CreateSession
	if createFn == nil {
		createFn = func(server, session, window, cwd string) error {
			return tmux.CreateSessionWithWindow(session, window, cwd, server)
		}
	}

	homeDir := homeDirFn()
	if err := createFn(DefaultHomeServer, DefaultHomeSession, DefaultHomeWindow, homeDir); err != nil {
		logger.Warn("home seed failed: could not create tmux session", "server", DefaultHomeServer, "cwd", homeDir, "err", err)
		return false, err
	}

	if err := writeSeedMarker(opts.MarkerPath, "seeded"); err != nil {
		logger.Warn("home seed: workspace created but marker write failed", "path", opts.MarkerPath, "err", err)
		return true, err
	}

	logger.Info("seeded fresh-install home workspace",
		"server", DefaultHomeServer,
		"session", DefaultHomeSession,
		"window", DefaultHomeWindow,
		"cwd", homeDir,
	)
	return true, nil
}

// isInfraServerName mirrors snapshot.infraServerName and frontend isInfraServer.
func isInfraServerName(name string) bool {
	switch name {
	case ServerSocket, JobsSessionName, CodeServerSessionName:
		return true
	}
	return tmux.IsTestServerName(name)
}

func hasLiveUserWorkspace(liveServers []string) bool {
	for _, srv := range liveServers {
		if srv != "" && !isInfraServerName(srv) {
			return true
		}
	}
	return false
}

func hasSnapshotHistory(store *snapshot.Store, logger *slog.Logger) (bool, error) {
	if store == nil {
		return false, nil
	}
	if store.HasActiveCohort() {
		return true, nil
	}
	cohort, err := store.LoadShutdownCohort()
	if err != nil {
		logger.Warn("home seed skipped: could not read shutdown cohort", "err", err)
		return false, err
	}
	if cohort != nil && len(cohort.Servers) > 0 {
		return true, nil
	}
	entries, err := store.List("")
	if err != nil {
		logger.Warn("home seed skipped: could not list snapshots", "err", err)
		return false, err
	}
	return len(entries) > 0, nil
}

func writeSeedMarker(path, status string) error {
	if err := os.MkdirAll(filepath.Dir(path), homeSeededDirMode); err != nil {
		return fmt.Errorf("mkdir marker parent: %w", err)
	}
	payload := fmt.Sprintf("status=%s\nat=%s\n", status, time.Now().UTC().Format(time.RFC3339))
	return fsatomic.WriteFile(path, []byte(payload), homeSeededFileMode)
}

func writeSeedMarkerBestEffort(path, reason string, logger *slog.Logger) {
	if err := writeSeedMarker(path, reason); err != nil {
		logger.Debug("home seed: best-effort marker write failed", "path", path, "err", err)
	}
}
