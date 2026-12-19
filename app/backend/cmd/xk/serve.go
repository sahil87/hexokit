package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"

	"hexokit/api"
	"hexokit/internal/announce"
	"hexokit/internal/apphome"
	"hexokit/internal/config"
	"hexokit/internal/cron"
	"hexokit/internal/daemon"
	"hexokit/internal/homemigrate"
	"hexokit/internal/mcp"
	"hexokit/internal/portpolicy"
	"hexokit/internal/selfpath"
	"hexokit/internal/sessions"
	"hexokit/internal/settings"
	"hexokit/internal/snapshot"
	"hexokit/internal/stdioexec"
	"hexokit/internal/tailnet"
	"hexokit/internal/telemetry"
	"hexokit/internal/tmux"
	"hexokit/internal/tmuxctl"
	"hexokit/internal/tmuxmux"
	"hexokit/internal/updatecheck"

	"github.com/spf13/cobra"
)

// bootIDBytes is the number of random bytes behind the per-process boot id
// (16 hex chars = 8 bytes). Generated once per `rk serve` start; a fresh id on
// every restart lets an open tab detect a same-version restart and reload.
const bootIDBytes = 8

// newBootID returns a random hex boot id for this process, or an empty string
// if crypto/rand fails (the version slot then carries an empty boot — the
// reload guard simply never fires on boot, which degrades to version-only
// reload; no worse than before boot ids existed).
func newBootID() string {
	b := make([]byte, bootIDBytes)
	if _, err := rand.Read(b); err != nil {
		slog.Warn("boot id generation failed; boot-based reload disabled", "err", err)
		return ""
	}
	return hex.EncodeToString(b)
}

// resolveManagedInstalled reports whether this daemon binary is a managed
// install (shll direct install or Homebrew Cellar keg), computed ONCE at
// startup. Best-effort: a resolve failure reports false (launcher repair and
// self-update matching stay safely off).
func resolveManagedInstalled() bool {
	selfPath, err := serveResolveSelf()
	if err != nil {
		return false
	}
	return selfpath.IsManagedInstalled(selfPath)
}

type announcedTelemetryNotice struct{ store *announce.Store }

func (g announcedTelemetryNotice) ShownAt() (time.Time, bool) {
	if g.store == nil {
		return time.Time{}, false
	}
	shown, ok := g.store.FirstShownAt(announce.TelemetryNoticeID)
	return shown, ok && !shown.IsZero()
}

func daemonTelemetryConfig() telemetry.Config {
	var gate announcedTelemetryNotice
	if path, err := apphome.AnnouncementsPath(); err == nil {
		gate.store = announce.NewStore(path, announce.Registry())
	}
	return telemetry.Config{Version: version, Release: telemetryRelease == "true", Gate: gate}
}

// warnReservedPorts warns when the daemon port or its resolved code-server
// port lands inside a reserved block (reservedCollisions — dev builds exempt
// the rig block, where worktree dev/e2e rigs live by design). Warn-only,
// never refuse: a working daemon may already sit inside a block, so startup
// proceeds. Each warning names the actual colliding footprint port(s) —
// never the non-colliding sibling — and the env var(s) that move them.
func warnReservedPorts(cfg config.Config) {
	for _, b := range reservedCollisions(cfg) {
		ports, envVars := footprintSummary(blockFootprintHits(cfg, b))
		slog.Warn(fmt.Sprintf("port inside a reserved block — set %s outside it", strings.Join(envVars, " / ")),
			"ports", ports, "block", b.Name, "start", b.Start, "end", b.End)
	}
}

// Serve-time launcher re-point seams (the codeServerSelfPath package-var
// style): tests substitute fakes so no test touches real symlinks in $HOME.
var (
	serveResolveSelf    = selfpath.Resolve
	serveLauncherPath   = selfpath.Launcher
	serveLstat          = os.Lstat
	serveReadlink       = os.Readlink
	serveReplaceSymlink = selfpath.ReplaceSymlink
)

// launcherRepointStatus describes what repointLauncherTarget observed/did.
type launcherRepointStatus int

const (
	launcherAbsent    launcherRepointStatus = iota // no entry at launcher path
	launcherForeign                                // non-symlink at launcher path (user-owned)
	launcherCurrent                                // symlink already targets the desired binary
	launcherRepointed                              // symlink atomically swapped to the desired binary
)

type launcherRepointResult struct {
	status   launcherRepointStatus
	launcher string
	prev     string
	target   string
}

// repointLauncherTarget atomically points the rk-owned launcher symlink at
// resolveTarget() when an rk-owned symlink exists there. Ownership rules:
// absent → leave absent (the installer owns creation); non-symlink → foreign,
// leave untouched; already at target → no-op; symlink pointing elsewhere →
// atomic ReplaceSymlink. resolveTarget is called only after confirming an
// rk-owned symlink exists, so absent/foreign launchers never fail on target
// resolution.
func repointLauncherTarget(resolveTarget func() (string, error)) (launcherRepointResult, error) {
	launcher, err := serveLauncherPath()
	if err != nil {
		return launcherRepointResult{}, err
	}
	info, err := serveLstat(launcher)
	if err != nil {
		if os.IsNotExist(err) {
			return launcherRepointResult{status: launcherAbsent, launcher: launcher}, nil
		}
		return launcherRepointResult{launcher: launcher}, err
	}
	if info.Mode()&os.ModeSymlink == 0 {
		return launcherRepointResult{status: launcherForeign, launcher: launcher}, nil
	}
	prev, err := serveReadlink(launcher)
	if err != nil {
		return launcherRepointResult{launcher: launcher}, err
	}
	target, err := resolveTarget()
	if err != nil {
		return launcherRepointResult{launcher: launcher, prev: prev}, err
	}
	if target == "" {
		return launcherRepointResult{launcher: launcher, prev: prev}, fmt.Errorf("resolved launcher target is empty")
	}
	if prev == target {
		return launcherRepointResult{status: launcherCurrent, launcher: launcher, prev: prev, target: target}, nil
	}
	if err := serveReplaceSymlink(target, launcher); err != nil {
		return launcherRepointResult{launcher: launcher, prev: prev, target: target}, err
	}
	return launcherRepointResult{status: launcherRepointed, launcher: launcher, prev: prev, target: target}, nil
}

// repointLauncher re-points the rk-owned launcher symlink at the running
// daemon's resolved binary. `xk update` already re-points before `brew
// cleanup`; daemon start remains the recovery trigger for a manual `brew
// upgrade hexokit` — no timer, no watcher (the tmux.EnsureConfig posture).
// Brew-daemons only: a dev-worktree or e2e-rig `rk serve` must never re-point
// the machine's hooks at a throwaway build. Best-effort, never fatal.
func repointLauncher(brewDaemon bool) {
	if !brewDaemon {
		return
	}
	res, err := repointLauncherTarget(serveResolveSelf)
	if err != nil {
		slog.Warn("launcher re-point skipped", "path", res.launcher, "err", err)
		return
	}
	//exhaustive:enforce
	switch res.status {
	case launcherAbsent, launcherCurrent:
		// Absent is the installer's to create; current needs no write.
	case launcherForeign:
		slog.Info("launcher is not rk-owned (not a symlink) — leaving it untouched", "path", res.launcher)
	case launcherRepointed:
		slog.Info("re-pointed launcher", "path", res.launcher, "from", res.prev, "to", res.target)
	}
}

const (
	// daemonLogDirMode is the permission used for `os.MkdirAll` on the daemon
	// log's parent directory.
	daemonLogDirMode = 0o755
	// daemonLogFileMode is the permission used when creating the daemon log file.
	daemonLogFileMode = 0o644
)

// setupSlog constructs the default slog logger. When RK_DAEMON_LOG (from env)
// is set and the file can be opened for append, slog output is teed to both
// os.Stderr and the log file via io.MultiWriter. On any error (UserCacheDir
// failure upstream, mkdir failure, open failure) we fall back to stderr-only
// and emit a single slog.Warn so the operator can see the failure mode but
// HTTP serving still proceeds — diagnostic logging MUST NOT block startup.
func setupSlog(level slog.Level) *slog.Logger {
	var out io.Writer = os.Stderr
	logPath := os.Getenv(daemon.LogEnvVar)
	var openErr error
	if logPath != "" {
		if err := os.MkdirAll(filepath.Dir(logPath), daemonLogDirMode); err != nil {
			openErr = err
		} else {
			f, err := os.OpenFile(logPath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, daemonLogFileMode)
			if err != nil {
				openErr = err
			} else {
				out = io.MultiWriter(os.Stderr, f)
			}
		}
	}

	logger := slog.New(slog.NewTextHandler(out, &slog.HandlerOptions{Level: level}))
	if openErr != nil {
		logger.Warn("daemon log unavailable", "path", logPath, "err", openErr)
	}
	return logger
}

// migrateHomes is the homemigrate.Migrate seam for the dev-gate test.
var migrateHomes = homemigrate.Migrate

// moveRKTenants is the homemigrate.MoveRKTenants seam for the dev-gate test —
// the one-shot ~/.rk move runs right after migrateHomes and therefore shares
// its gates (dev build skip, port-busy deferral).
var moveRKTenants = homemigrate.MoveRKTenants

// deleteLegacyHomes is the homemigrate.DeleteLegacyHomes seam — the stale
// run-kit config/state homes are deleted right after the ~/.rk move and
// inherit its gates exactly (dev build skip, port-busy deferral).
var deleteLegacyHomes = homemigrate.DeleteLegacyHomes

// daemonPortBusyFn probes whether something already listens on the resolved
// daemon port — the migration-deferral guard's seam (tests stub it).
var daemonPortBusyFn = daemon.PortBusy

// startGHHooksWatcher runs the rk-gh-hooks settings watch, except in a dev
// build (version == "dev": just dev/air and the e2e rigs). The watch's ensure
// acts on the rk-daemon tmux socket, which a rig shares with the box's live
// daemon; a rig's empty operator.pr_hooks would otherwise kill the live
// rk-gh-hooks session and, with it, the repo hooks it holds.
func startGHHooksWatcher(ctx context.Context) {
	if version == "dev" {
		return
	}
	go ghHooksWatchFn(ctx, daemon.GHHooksWatchInterval)
}

// ghHooksWatchFn is the watch's seam (tests stub it).
var ghHooksWatchFn = daemon.WatchGHHooksSettings

const devAlwaysOnEnv = "RK_DEV_ALWAYS_ON"

func managedPollingEnabled() bool {
	return version != "dev" || os.Getenv(devAlwaysOnEnv) == "1"
}

// migrateHomesUnlessDev runs the one-time run-kit → hexokit home migration at
// daemon start — before config.Load and tmux.EnsureConfig read anything — and
// then re-resolves the tmux managed-conf path: tmux.DefaultConfigPath was
// fixed at package init, before the migration could publish, so the first
// post-upgrade boot must re-resolve or EnsureConfig would manage the legacy
// file. The ~/.rk move and the stale legacy-home deletion run right after the
// migration and inherit its gates exactly. Dev builds (version == "dev": just
// dev/air and the e2e rigs) skip all three — a worktree rig shares the
// developer's real legacy home with the live brew daemon, so a rig must never
// freeze a stale copy of it for the real upgrade (the same gate reserved.go
// uses).
//
// The publish is also DEFERRED while the daemon port is already bound: that
// listener is a live daemon (after a brew upgrade, typically the old binary,
// which runs in the same rk-daemon session) that keeps reading and writing
// the legacy home — a publish would hide it behind the new home's win in the
// dual-read rule, and this serve would then lose the bind and exit anyway.
// `rk daemon restart` stops the old serve before starting the new one, so the
// normal upgrade path finds the port free. Deferral is safe: the legacy home
// stays authoritative and the next clean start migrates.
func migrateHomesUnlessDev() {
	if version == "dev" {
		return
	}
	if daemonPortBusyFn() {
		slog.Warn("home migration deferred: the daemon port is already in use — restart the daemon (xk daemon restart) to migrate")
		return
	}
	migrateHomes(slog.Default())
	moveRKTenants(slog.Default())
	deleteLegacyHomes(slog.Default())
	tmux.RefreshDefaultConfigPath()
}

func newServeCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "serve",
		Short: "Start the HTTP server (foreground)",
		Long: fmt.Sprintf(`Start the HTTP server in the foreground.

Environment variables:
  RK_HOST      Host to bind (default "127.0.0.1")
  RK_PORT      Port to bind (default %[1]d)

Port resolution (lowest to highest): default %[1]d < 'port:' in
~/.config/hexokit/config.yaml < RK_PORT.

Examples:
  xk serve                              # foreground on 127.0.0.1:%[1]d
  RK_HOST=0.0.0.0 RK_PORT=8080 xk serve # bind all interfaces, port 8080

To run HexoKit as a background daemon, see 'xk daemon start' (and the rest of the
'HexoKit daemon' subcommand tree).`, portpolicy.DaemonDefault),
		RunE: runServe,
	}
}

func runServe(cmd *cobra.Command, args []string) error {
		migrateHomesUnlessDev()
		cfg := config.Load()

		// Three-state managed tmux.conf refresh before starting (daemon start is
		// the only trigger — no timer, no watcher). The reload sweep runs ONLY
		// on an actual stale→force-write transition: reloading unchanged config
		// on every start would be wasted tmux traffic across every live server.
		refreshed, err := tmux.EnsureConfig()
		if err != nil {
			return fmt.Errorf("ensuring tmux config: %w", err)
		}
		// Managed-install detection (shll or Homebrew) is computed once for the
		// whole startup; the launcher re-point runs only on a managed daemon (a
		// dev-worktree or e2e-rig serve must never re-point the machine's hooks
		// at a throwaway build). It runs BEFORE the optional reload sweep below:
		// the sweep can take up to 30 s, and code-server bridge actions exec
		// RK_BIN with no fallback, so a stale launcher must be repaired first.
		selfManaged := resolveManagedInstalled()
		repointLauncher(selfManaged)
		if refreshed {
			sweepCtx, sweepCancel := context.WithTimeout(context.Background(), 30*time.Second)
			tmux.RefreshSweep(sweepCtx)
			sweepCancel()
		}

		// No startup sweep: relay ephemerals are gone (the relay attaches the PTY
		// directly to the real session), and board pin-sessions (`_rk-pin-*`) are
		// PERSISTENT across rk restarts (Constitution VI — tmux survives the
		// server). A persisted pin is valid state, not an orphan, so there is
		// nothing to reap. Isolated relay sessions (`_rk-iso-*`) reap themselves
		// via destroy-unattached; one left client-less by a daemon death between
		// ensure and attach is reused by the next isolated open of its window.

		// Log level: the LOG_LEVEL env is an undocumented per-process escape
		// that wins when set (the dev rig depends on it); otherwise the
		// log_level config.yaml key applies. "debug" enables debug, anything
		// else is info.
		logLevel := slog.LevelInfo
		if l := os.Getenv("LOG_LEVEL"); l != "" {
			if strings.EqualFold(l, "debug") {
				logLevel = slog.LevelDebug
			}
		} else if strings.EqualFold(settings.Load().LogLevel, "debug") {
			logLevel = slog.LevelDebug
		}
		logger := setupSlog(logLevel)
		slog.SetDefault(logger)

		// After slog.SetDefault so the warning rides the configured logger
		// (incl. the RK_DAEMON_LOG tee): daemon-start stderr is invisible on
		// the desktop "Start & connect" and `rk update` restart paths.
		warnReservedPorts(cfg)

		// Below-floor tmux warning, after slog.SetDefault so it rides the
		// configured logger (incl. the RK_DAEMON_LOG tee): the daemon-start
		// stderr warning is invisible on the desktop "Start & connect" and
		// `rk update` restart paths. Unknown versions log nothing.
		vctx, vcancel := context.WithTimeout(context.Background(), tmux.TmuxTimeout)
		v, vok := tmuxVersionProbe(vctx)
		vcancel()
		if vok && v.BelowFloor() {
			slog.Warn(tmux.UpgradeHint(runtime.GOOS, exec.LookPath, v.Raw))
		}

		// Graceful shutdown via SIGINT/SIGTERM
		ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
		defer stop()

		// Enable persistent --stdio worker pooling for shll binaries and
		// persistent per-server tmux -C command pipes before startup reads,
		// and close both cleanly on shutdown.
		stdioexec.EnableDefaultPool()
		defer func() {
			if err := stdioexec.CloseDefaultPool(); err != nil {
				slog.Warn("stdioexec shutdown error", "err", err)
			}
		}()
		tmux.EnableCommandPipe()
		defer func() {
			if err := tmux.CloseCommandPipes(); err != nil {
				slog.Warn("tmux command pipe shutdown error", "err", err)
			}
		}()
		tmuxmux.Enable()
		defer tmuxmux.CloseAll()

		// Agent-CLI facts: seed from the state-home cache, read gig once, apply
		// to the delivery engines, then watch the gig executable on its own
		// ticker (never the session derive tick). The daemon cannot refuse to
		// serve, so a missing gig only warns and leaves the facts empty.
		startGigFacts(ctx)
		go watchGigFacts(ctx)

		// Process start feeds the version slot's `started` field (the host
		// page's daemon uptime readout). Captured before the router so the
		// whole boot sequence counts toward uptime.
		started := time.Now().Unix()

		allowBackgroundActuation := managedPollingEnabled()
		router, apiServer := api.NewRouterAndServer(ctx, logger, cfg, allowBackgroundActuation)
		// Settings > Agents > Refresh models also reloads the agent-CLI facts.
		apiServer.SetGigFactsRefresher(refreshGigFacts)
		// Chats and capabilities from gig, both derived server-side from the
		// facts the daemon holds (Constitution X): the derive tick's
		// conversation availability and agentCanFork flag read the chat
		// locator and the facts store; the operator transcript paths and the
		// fork/closed-resume gates read a coherent facts snapshot through the
		// api server.
		sessions.SetConversationLocator(chatLocator)
		sessions.SetAgentFacts(gigFactsStore.Get)
		apiServer.SetChatLocator(chatLocator)
		apiServer.SetGigFactsSnapshot(gigFactsStore.Snapshot)

		// Expose the running version to clients over SSE (server-global
		// `event: version`, replayed on connect) and wire the periodic update
		// checker: it polls the shll.ai versions manifest on a background tick
		// and, when any toolkit tool crosses its notify threshold (or a prior
		// match clears), broadcasts a server-global
		// `event: update-available`. Both surfaces drive the web UI's update chip
		// and the post-restart auto-reload. The checker suppresses itself for the
		// "dev" sentinel / unparseable versions and is bound to the serve context.
		apiServer.SetVersion(version, newBootID(), selfManaged, started, cfg.Port)
		if path, err := apphome.AnnouncementsPath(); err != nil {
			logger.Warn("announcements state path unavailable", "error", err)
		} else {
			apiServer.SetAnnouncements(announce.NewStore(path, announce.Registry()))
		}
		updateChecker := updatecheck.New(version, selfManaged)
		updateChecker.OnQualify = apiServer.WireUpdateAvailableBroadcast()
		updateChecker.Start(ctx)
		apiServer.SetUpdateChecker(updateChecker)

		// Daemon-side async ChatStats stamper: observes agent lifecycle
		// transitions from the SSE hub (and instantaneously from sahil87/tmux
		// %option-changed notifications), queries gig chat stats over the warm
		// stdioexec pool, stamps @rk_pane_context_usage over tmux -C, and wakes
		// the server's SSE stream on completion.
		chatStatsWorker := daemon.NewChatStatsWorker(ctx, daemon.ChatStatsConfig{
			OnStamped: apiServer.WakeSSE,
		})
		defer chatStatsWorker.Close()
		apiServer.SetChatStatsObserver(chatStatsWorker)

		supervisor := tmuxctl.NewSupervisor(api.NewHubSinkFactoryWithOptions(api.HubSinkOptions{
			OnWakeSSE:       apiServer.WakeSSE,
			OnChatStatsPane: chatStatsWorker.NotifyPane,
		}))

		if err := telemetry.RemoveLegacyState(); err != nil {
			logger.Debug("telemetry: remove the retired install state", "error", err)
		}
		usage := telemetry.New(daemonTelemetryConfig())
		apiServer.SetTelemetryRecorder(usage.Recorder())
		go usage.Run(ctx)

		// /mcp — the streamable-HTTP transport over the same policy table and
		// executor `rk mcp` serves on stdio. See wireMCP.
		tailnetMgr := setupTailscale(ctx, apiServer, router, cfg.Port, logger)
		wireMCP(ctx, cmd, apiServer, cfg, version, logger, tailnetMgr.MCPAllowedOrigins)

		// Start the tmuxctl supervisor AFTER tmux.EnsureConfig() (above) and
		// BEFORE the HTTP listen, so the SSE hub never races an empty Client map
		// for sockets that already exist on disk.
		//
		// Per-socket Open failures (PTY unavailable, etc.) are logged
		// inside the Supervisor and never block startup.
		// Inject this deployment's origin (derived from the same config the
		// server binds with) so every supervisor dial stamps @rk_srv_origin on the
		// covered tmux server — pane-side `rk url`/`rk notify` resolve it from
		// there. The startup enumeration covers pre-existing servers (healing
		// the value across restarts on a new port); fsnotify dials cover births.
		tmuxctl.SetStampOrigin(fmt.Sprintf("http://%s:%d", cfg.Host, cfg.Port))

		// Layout snapshotter: periodically persists per-covered-server layout
		// snapshots (disaster-recovery backups; the /api/recovery endpoints are
		// the sanctioned read-only reader — live state never derives from a
		// snapshot) and tombstones a server's last snapshot when its socket is
		// removed.
		// Wired BEFORE supervisor.Start so the removal callback can never miss
		// an early socket removal. Best-effort throughout: a store-dir
		// resolution failure disables snapshotting with a warning — it must
		// never block serving.
		// snapStore is hoisted so the cron ticker's session respawner below
		// reads the SAME ring the snapshotter writes (nil ⇒ the seam stays
		// unwired and the notify degrade stands).
		var snapStore *snapshot.Store
		var snapshotter *snapshot.Snapshotter
		supervisor.OnSocketRemoved = func(name string) {
			tmux.EvictCommandPipe(name)
			tmux.EvictServerFeatures(name)
			tmuxmux.Evict(name)
		}
		if snapDir, err := snapshot.DefaultDir(); err != nil {
			slog.Warn("layout snapshots disabled: state dir unresolvable", "err", err)
		} else {
			snapshot.MigrateLegacyDir(snapDir)
			snapStore = snapshot.NewStore(snapDir)
			snapshotter = snapshot.NewSnapshotter(supervisor, snapStore)
			supervisor.OnSocketRemoved = func(name string) {
				tmux.EvictCommandPipe(name)
				tmux.EvictServerFeatures(name)
				tmuxmux.Evict(name)
				snapshotter.OnServerRemoved(name)
			}
			apiServer.SetServerKillNotifier(snapshotter.NoteAuditedKill)
			// The recovery endpoints read from the SAME store the snapshotter
			// writes to, so /api/recovery offers exactly what was persisted.
			apiServer.SetSnapshotStore(snapStore)
		}

		// Cron ticker: the cron evaluator's daemon invoker — an isolated
		// goroutine sharing no locks with the serving path, gated per
		// iteration by the cron_ticker setting. Best-effort like the
		// snapshotter: a state-dir resolution failure disables ticking with a
		// warning — it must never block serving.
		if cronDir, err := cron.DefaultDir(); err != nil {
			slog.Warn("cron ticker disabled: state dir unresolvable", "err", err)
		} else {
			deps := cron.Deps{Dir: cronDir, Deliverer: cron.NewEngineDeliverer()}
			if snapStore != nil {
				// Session respawn needs the recently-closed ring (R8): wire
				// it only when the store resolved, else the nil-seam notify
				// degrade stands byte-identical.
				deps.SessionRespawner = rkCronRespawnSession(snapStore)
			}
			wireOperatorLoop(&deps, selfpath.Stable)
			cron.NewTicker(deps).Start(ctx)
		}

		// The ChatGPT connector's settings watch: stops a tunnel-client a hand
		// edit or a dotfiles sync turned off, with or without a UI connected.
		go daemon.WatchOpenAIMCPSettings(ctx, daemon.OpenAIMCPWatchInterval)

		// External config.yaml edits to tailscale.* reconcile live without
		// restarting the daemon (Constitution II — external writes win).
		go watchTailscaleSettings(ctx, tailnetMgr, tailscaleSettingsWatchInterval)

		// The PR-event forwarders' settings watch: an edit to
		// operator.pr_hooks takes effect without a daemon restart.
		startGHHooksWatcher(ctx)

		supervisorErr := supervisor.Start(ctx)
		if supervisorErr != nil {
			slog.Warn("tmuxctl supervisor failed to start; falling back to safety-net poll", "err", supervisorErr)
		} else {
			// Thread the per-socket active-window trackers into the fetch path
			// so FetchSessions derives isActiveWindow from control-mode events
			// (Tier 1), falling back to the base pointer (Tier 2) per group.
			apiServer.SetActiveWindowProvider(supervisor)
			apiServer.SetWindowChangeSubscriber(api.NewSupervisorSubscriber(supervisor))
		}
		if snapStore != nil {
			// Reconcile the pre-shutdown active cohort AFTER supervisor.Start's
			// initial socket enumeration and BEFORE snapshotter.Start writes
			// this boot's .active.json.
			var liveServers []string
			if supervisorErr == nil {
				liveServers = supervisor.Sockets()
			} else if listed, err := tmux.ListServers(ctx); err == nil {
				liveServers = listed
			}
			bootID := snapshot.HostBootID(ctx)
			if err := snapStore.ReconcileOnStartup(liveServers, bootID); err != nil {
				slog.Warn("snapshot: startup cohort reconcile failed", "err", err)
			}
			if markerPath, err := apphome.HomeSeededPath(); err != nil {
				slog.Warn("home workspace seed skipped: state dir unresolvable", "err", err)
			} else {
				seeded, err := daemon.SeedHomeWorkspaceIfFresh(ctx, daemon.SeedHomeOptions{
					MarkerPath:  markerPath,
					LiveServers: liveServers,
					SnapStore:   snapStore,
				})
				if err != nil {
					slog.Warn("home workspace seed error", "seeded", seeded, "err", err)
				}
				if seeded && supervisorErr == nil {
					supervisor.ObserveSocket(daemon.DefaultHomeServer)
				}
			}
			snapshotter.Start(ctx)
			if allowBackgroundActuation {
				startAutorestoreOnBoot(ctx, snapStore, liveServers, bootID, logger)
			}
		}
		// Dev builds share the installed daemon's sockets. Acting on
		// those servers in the background requires explicit opt-in.
		if allowBackgroundActuation {
			apiServer.WatchManagedSockets(ctx, supervisor)
		}

		addr := fmt.Sprintf("%s:%d", cfg.Host, cfg.Port)
		server := &http.Server{
			Addr:    addr,
			Handler: router,
		}

		go func() {
			slog.Info("server starting", "addr", addr)
			if err := server.ListenAndServe(); err != nil && err != http.ErrServerClosed {
				slog.Error("server error", "err", err)
				os.Exit(1)
			}
		}()

		<-ctx.Done()
		slog.Info("shutting down...")

		// Stop the supervisor first (bounded 5s) so all control-mode
		// connections close cleanly before the HTTP server shuts down.
		// Stop errors are logged but do not block shutdown — matches the
		// daemon-log graceful-degradation pattern from PR #197.
		if supervisorErr == nil {
			supCtx, supCancel := context.WithTimeout(context.Background(), 5*time.Second)
			if err := supervisor.Stop(supCtx); err != nil {
				slog.Warn("tmuxctl supervisor stop error", "err", err)
			}
			supCancel()
		}

		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		if err := tailnetMgr.Close(shutdownCtx); err != nil {
			slog.Warn("tailnet shutdown error", "err", err)
		}
		if err := server.Shutdown(shutdownCtx); err != nil {
			slog.Error("shutdown error", "err", err)
		}
		// Close async ChatStats workers before tearing down tmux stream-mux
		// pools, command pipes, and stdioexec pools so in-flight calls drain cleanly.
		chatStatsWorker.Close()
		tmuxmux.CloseAll()
		if err := tmux.CloseCommandPipes(); err != nil {
			slog.Warn("tmux command pipe shutdown error", "err", err)
		}
		if err := stdioexec.CloseDefaultPool(); err != nil {
			slog.Warn("stdioexec shutdown error", "err", err)
		}

		return nil
}

const tailscaleSettingsWatchInterval = 5 * time.Second

func setupTailscale(ctx context.Context, apiServer *api.Server, router http.Handler, listenPort int, logger *slog.Logger) *tailnet.Manager {
	stateDir, err := apphome.TailnetDir()
	if err != nil {
		logger.Warn("tailnet state dir unavailable; embedded tsnet disabled", "err", err)
	}
	hostname, _ := os.Hostname()
	stored := settings.Load()
	mgr := tailnet.NewManager(tailnet.ManagerOptions{
		StateDir:     stateDir,
		OSHostname:   hostname,
		InstanceName: stored.InstanceName,
		ListenPort:   listenPort,
		Router:       router,
		Logger:       logger,
	})
	mgr.OnStatusChange(apiServer.SetTailscaleStatus)
	apiServer.SetTailnet(mgr)
	mgr.Start(ctx, stored.TailscaleConfig())
	apiServer.SetTailscaleStatus(mgr.Status())
	return mgr
}

func watchTailscaleSettings(ctx context.Context, mgr *tailnet.Manager, every time.Duration) {
	if mgr == nil || every <= 0 {
		return
	}
	last := settings.Stamp()
	ticker := time.NewTicker(every)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			stamp := settings.Stamp()
			if stamp == last {
				continue
			}
			last = stamp
			loaded := settings.Load()
			mgr.SetInstanceName(loaded.InstanceName)
			mgr.ApplyConfig(ctx, loaded.TailscaleConfig())
		}
	}
}

// wireMCP builds the MCP server from the live Cobra tree and mounts its
// streamable-HTTP handler on /mcp. Fail-soft: a table that cannot resolve is
// a defect `rk doctor`'s mcp row already reports, and the daemon must still
// come up (Constitution VI posture — availability first); the route then
// answers 503 until a fixed binary is restarted. The tailscale probe inside
// LiveTailnetIdentity is the only subprocess this adds to daemon start — a
// bounded argv exec (Constitution I / Process Execution).
//
// The root arrives via cmd.Root() rather than the rootCmd package var:
// rootCmd's no-args default delegates here (rootCmd → serveCmd), so a package
// var reference back would be an initialization cycle.
//
// Exe is os.Executable() for parity with `rk mcp`: every upgrade path
// (`rk update`, POST /api/update) restarts the daemon, so the running
// binary's own path is the right verb executable for its lifetime.
func wireMCP(ctx context.Context, cmd *cobra.Command, apiServer *api.Server, cfg config.Config, version string, logger *slog.Logger, dynamicOrigins func() []string) {
	exe, _ := os.Executable()
	mcpServer, err := mcp.New(mcp.Config{
		Root:         cmd.Root(),
		Exe:          exe,
		Runner:       inProcessMCPRunner{},
		Version:      version,
		Instructions: string(skillBundle),
		Logger:       logger,
	})
	if err != nil {
		slog.Warn("mcp: /mcp disabled — policy table did not resolve", "err", err)
		return
	}
	hostname, _ := os.Hostname()
	addrs, _ := net.InterfaceAddrs()
	tailnetID := mcp.LiveTailnetIdentity(ctx)
	policy := mcp.NewOriginPolicy(mcp.DeriveAllowedOrigins(cfg.Host, cfg.Port, hostname, addrs, tailnetID))
	if dynamicOrigins != nil {
		policy = policy.WithDynamicOrigins(dynamicOrigins)
	}
	slog.Info("mcp: /mcp mounted", "tools", len(mcpServer.Tools()), "origins", policy.Origins())
	apiServer.SetMCPHandler(mcpServer.HTTPHandler(policy, logger))
}
