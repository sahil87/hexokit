# Intake: Fresh-Install `home` Workspace & Snappy First-Open Landing

**Change**: 261215-7l5x-fresh-install-home-workspace
**Created**: 2026-12-16

## Origin

> Execute step W2 (fresh-install-home-workspace) of the plan at /Users/sahil/code/sahil87/hexokit/fab/plans/sahil/26-12-15-tailscale-onboarding-home-autorestore.md. Read the whole plan first (Locked Decisions and Merge-Order Notes bind you), then implement only the W2 Brief.

This change is **Worker 2 (`W2`)** of the three-worker parallel plan (`W1` + `W2` + `W3`) in `fab/plans/sahil/26-12-15-tailscale-onboarding-home-autorestore.md` (derived from a `/fab-discuss` session at `30dfdd1bb`). All Locked Decisions, Merge-Order Notes, and Runtime Ordering Invariants from the plan bind this change:

- **Scope boundary**: Implement **only** W2 (`fresh-install-home-workspace`). Do not touch W1 files (`whois.go`, `hosts.go`, `settings-remote-*.tsx`) or W3 files (`settings-autostart-row.tsx`, `settings-address.ts`, `internal/snapshot/autorestore.go`).
- **Backend merge isolation with W3**: Keep W2's seeding logic in its own dedicated file `app/backend/internal/daemon/seed_home.go` (+ `seed_home_test.go`), so `app/backend/cmd/xk/serve.go` carries only a concise 3–5 line startup call that merges cleanly regardless of W2/W3 merge order.
- **Runtime ordering invariant between W2 and W3**:
  1. `snapStore.ReconcileOnStartup(liveServers, bootID)` runs first.
  2. W2 (`daemon.SeedHomeWorkspaceIfFresh`) runs next, checking `snapStore` — when `.last-shutdown.json` or any snapshot/tombstone/cohort exists, W2 is a strict no-op, so it never collides with W3's reboot restore.
  3. If seeded, `supervisor.ObserveSocket("home")` attaches the new socket synchronously before snapshotting and HTTP listen.
  4. `snapshotter.Start(ctx)` starts observing sockets.
  5. *(W3, separate PR)* `AutorestoreOnBoot` runs asynchronously after `snapshotter.Start(ctx)` on `.last-shutdown.json` if enabled; on a brand-new machine `.last-shutdown.json` is nil/empty, so W3 is a strict no-op.

## Why

1. **Empty first-run friction**: On a newly installed or newly linked machine, HexoKit starts with zero user tmux workspaces. Opening `/` drops the user onto an empty Host Overview page and forces them to manually create a workspace, group, and tab before they have a usable shell.
2. **Awkward default tab names**: Creating a first session without an explicit window name lets tmux inherit awkward OS usernames or shell names (e.g. `sahil_weaverapp_ai` on GCP VMs) instead of a predictable `home` tab rooted at `$HOME`.
3. **Why one-time seeding + per-page-load snappy redirect**:
   - Seeding once behind a four-part fresh-install guard ensures every brand-new install gets an immediate `home` workspace (`home` group, `home` tab at `$HOME`) while never touching existing installs, never hiding post-reboot recovery offers, never resurrecting `home` after a user intentionally kills it, and never interfering with `RK_SERVER_ALLOWLIST`-scoped e2e/demo rigs.
   - A one-shot per-page-load redirect from `/` to `/home/<window>` (when `home` is the sole non-infra workspace, no `?settings=` overlay is open, and no recovery offers exist) lands a new user directly in their live terminal while keeping Host Overview fully accessible on subsequent explicit visits (Host crumb, command palette `Go to Host`, or navigating back to `/`).

## What Changes

### 1. State-Home Marker Path (`app/backend/internal/apphome/apphome.go`)

Add a single leaf resolver under the resolved state home:

```go
// HomeSeededPath is the one-time marker written once fresh-install `home`
// workspace seeding has been evaluated (either seeded on a brand-new install
// or skipped because workspaces/snapshots already existed).
func HomeSeededPath() (string, error) {
	return stateLeaf("home-seeded")
}
```

- Do **not** add `home-seeded` to `homemigrate`'s must-move set: migrated installs already have live workspaces or snapshot history, so they never trigger fresh-install seeding.
- Add unit coverage in `app/backend/internal/apphome/apphome_test.go`.

### 2. Fresh-Install Seeder (`app/backend/internal/daemon/seed_home.go` + `seed_home_test.go`)

Create `app/backend/internal/daemon/seed_home.go` with named constants and an options struct providing injectable seams so every guard and error path is unit-tested without touching real tmux or `$HOME`:

```go
const (
	DefaultHomeServer  = "home"
	DefaultHomeSession = "home"
	DefaultHomeWindow  = "home"
)

type SeedHomeOptions struct {
	// AllowlistActive forces the allowlist skip guard when true. When false,
	// SeedHomeWorkspaceIfFresh also checks os.Getenv(tmux.ServerAllowlistEnv).
	AllowlistActive bool
	// MarkerPath is the <state>/home-seeded path (resolved via apphome.HomeSeededPath).
	MarkerPath string
	// LiveServers is the startup socket inventory (supervisor.Sockets() or tmux.ListServers).
	LiveServers []string
	// SnapStore is the layout snapshot store (may be nil in unit tests or degraded startup).
	SnapStore *snapshot.Store
	// HomeDir resolves the initial window CWD (defaults to tmux.ServerBirthDir).
	HomeDir func() string
	// CreateSession creates the tmux server/session/window (defaults to internal/tmux birth-safe helper).
	CreateSession func(server, session, window, cwd string) error
	// Logger defaults to slog.Default().
	Logger *slog.Logger
}

func SeedHomeWorkspaceIfFresh(ctx context.Context, opts SeedHomeOptions) (seeded bool, err error)
```

**Four-guard checklist (evaluated in order; any miss logs at `Debug` and returns `(false, nil)` unless a non-NotExist stat error occurs)**:

1. **Allowlist / test-rig guard**: If `opts.AllowlistActive` or `strings.TrimSpace(os.Getenv(tmux.ServerAllowlistEnv)) != ""`, return `(false, nil)` immediately — **do not** write the marker.
2. **One-time marker guard**: If `opts.MarkerPath == ""` return `(false, nil)`. Stat `opts.MarkerPath`:
   - If `err == nil` (marker exists), return `(false, nil)`.
   - If `!os.IsNotExist(err)`, log `slog.Warn` and return `(false, err)` (fail-closed — do not seed).
3. **Live user-workspace guard**: Inspect `opts.LiveServers`, ignoring infra/daemon and test servers:
   ```go
   func isInfraServerName(name string) bool {
       switch name {
       case ServerSocket, "rk-jobs", "rk-code-server":
           return true
       }
       return strings.HasPrefix(name, "rk-test-")
   }
   ```
   *(Mirrors `snapshot.infraServerName` and frontend `isInfraServer`.)*
   If **any** non-infra server is present in `opts.LiveServers`, write the marker best-effort (so an existing user who later kills all workspaces will never unexpectedly get `home` created) and return `(false, nil)`.
4. **Snapshot / cohort history guard**: If `opts.SnapStore != nil`:
   - If `opts.SnapStore.HasActiveCohort()` is `true` → write marker best-effort, return `(false, nil)`.
   - `cohort, err := opts.SnapStore.LoadShutdownCohort()`:
     - If `err != nil` (corrupt cohort file) → log `slog.Warn`, fail-closed without seeding, return `(false, nil)`.
     - If `cohort != nil && len(cohort.Servers) > 0` → write marker best-effort, return `(false, nil)`.
   - `entries, err := opts.SnapStore.List("")`:
     - If `err != nil` → log `slog.Warn`, fail-closed without seeding, return `(false, nil)`.
     - If `len(entries) > 0` (any live latest snapshot or died tombstone) → write marker best-effort, return `(false, nil)`.

**Seed action (when all 4 guards pass)**:

1. Resolve `homeDir := opts.HomeDir()` (default `tmux.ServerBirthDir()` — user `$HOME`, fallback `"/"`).
2. Create tmux server `home`, session `home`, and initial window named `home` at `homeDir`:
   - Use `internal/tmux`'s server-birth-safe primitive (`tmux.CreateSessionForRestore(session, window, cwd, server)` — or a thin `tmux.CreateSessionWithWindow(name, windowName, cwd, server string) error` wrapper delegating to `CreateSessionForRestore` in `app/backend/internal/tmux/layout.go` so the call site reads naturally while reusing `buildRestoreSessionArgsWithCommand`, managed `-f tmux.conf`, `CleanEnvForServer()`, `ServerBirthDir()`, and `stampManagedOnBirth`, with explicit argv slice per Constitution I).
   - If creation fails: log `slog.Warn`, **do not** write the marker, and return `(false, err)` (non-fatal to daemon startup).
3. Write `<state>/home-seeded` atomically **only after** session creation succeeds:
   - Ensure parent directory exists via `os.MkdirAll(filepath.Dir(markerPath), 0o755)` (required by `fsatomic.WriteFile`).
   - Call `fsatomic.WriteFile(markerPath, []byte(...), 0o644)` with a small diagnostic payload (e.g. `seeded_at=<RFC3339>\n` or `skipped_reason=<reason>\n` for skip-marker writes).
   - If marker write fails, log `slog.Warn` and return `(true, err)` (the workspace is live; daemon startup still continues).
4. Log `slog.Info("seeded fresh-install home workspace", "server", DefaultHomeServer, "session", DefaultHomeSession, "window", DefaultHomeWindow, "cwd", homeDir)` and return `(true, nil)`.

### 3. Startup Wiring (`app/backend/cmd/xk/serve.go` + `app/backend/internal/tmuxctl/supervisor.go`)

- **`app/backend/internal/tmuxctl/supervisor.go`**: Export `ObserveSocket(name string)` calling the existing `s.observeSocket(name)` so `serve.go` can synchronously discover and attach the freshly seeded `home` socket without waiting for fsnotify.
- **`app/backend/cmd/xk/serve.go`**: Inside `if snapStore != nil { ... }`, strictly **after** `snapStore.ReconcileOnStartup(liveServers, snapshot.HostBootID(ctx))` and strictly **before** `snapshotter.Start(ctx)`:
  ```go
  if markerPath, err := apphome.HomeSeededPath(); err != nil {
      slog.Warn("home workspace seed skipped: state dir unresolvable", "err", err)
  } else if seeded, err := daemon.SeedHomeWorkspaceIfFresh(ctx, daemon.SeedHomeOptions{
      MarkerPath:  markerPath,
      LiveServers: liveServers,
      SnapStore:   snapStore,
  }); err != nil {
      slog.Warn("home workspace seed failed", "err", err)
  } else if seeded && supervisorErr == nil {
      supervisor.ObserveSocket(daemon.DefaultHomeServer)
  }
  ```
- **Dev vs. e2e gating**: Do **not** gate this call on `allowBackgroundActuation` (`version != "dev"`). On a clean VM running `just dev` or a local `xk serve` build, `RK_SERVER_ALLOWLIST` is unset and seeding works; on every Playwright e2e / demo rig (`scripts/test-e2e.sh`) and isolated backend test, `RK_SERVER_ALLOWLIST` is set, so guard #1 skips immediately without writing a marker. On a developer's existing machine running `just dev`, live servers / snapshots / marker trigger guards #2–#4.

### 4. Frontend Snappy First-Open Landing

#### 4a. Recovery Loaded Flag (`app/frontend/src/components/recovery-section.tsx`)

Extend `RecoveryState` with `loaded: boolean`:
- Initialize `const [loaded, setLoaded] = useState(false);` inside `useRecoveryOffers()`.
- Set `setLoaded(true)` in `refetch`'s `finally` block (so both successful fetches and caught failures resolve `loaded` to `true`, mirroring `serversLoaded` in `SessionContext`).
- Expose `loaded` in the returned `RecoveryState` object.

#### 4b. Initial-Landing Helper (`app/frontend/src/lib/initial-landing.ts`)

Create a small leaf module holding the per-page-load consumption state and pure predicate:

```ts
import { isInfraServer, type ServerInfo } from "@/api/client";

export const DEFAULT_HOME_SERVER = "home";

let initialHomeRedirectConsumed = false;

export function isInitialHomeRedirectConsumed(): boolean {
  return initialHomeRedirectConsumed;
}

export function consumeInitialHomeRedirect(): void {
  initialHomeRedirectConsumed = true;
}

export function resetInitialLandingForTest(): void {
  initialHomeRedirectConsumed = false;
}

export function isSoleHomeWorkspace(servers: readonly ServerInfo[]): boolean {
  const userServers = servers.filter((s) => !isInfraServer(s.name));
  return userServers.length === 1 && userServers[0].name === DEFAULT_HOME_SERVER;
}
```

#### 4c. First-Open Redirect Effect (`app/frontend/src/components/host-overview-page.tsx`)

In `HostOverviewPage`:
- Read `const { isOpen: settingsOpen } = useSettingsDialog();` (safely degrades to `INERT_SETTINGS_DIALOG` with `isOpen: false` outside `SettingsDialogProvider`, so existing `host-overview-page.test.tsx` renders need no router-mock churn).
- Add a `useEffect` implementing the snappy landing contract:
  1. If `isInitialHomeRedirectConsumed()`, return immediately.
  2. If `!serversLoaded || !recovery.loaded`, return (wait until both server list and recovery offers have settled — do not consume yet).
  3. If `settingsOpen || recovery.offers.length > 0 || !isSoleHomeWorkspace(servers)`:
     - Call `consumeInitialHomeRedirect()` immediately and return. (Prevents a later kill of other workspaces down to `home`, or closing `/?settings=hosts`, from unexpectedly yanking the user off Host Overview.)
  4. Otherwise (`home` is the sole non-infra workspace, no `?settings=`, no recovery offers):
     - Call `attachServer(DEFAULT_HOME_SERVER)` so `home`'s sessions stream in on `/ws/state`.
     - Read `const homeSessions = sessionsByServer.get(DEFAULT_HOME_SERVER) ?? [];`.
     - Wait until `homeSessions.length > 0` (so a remembered window, if any, is validated against live sessions rather than bouncing to a stale `@N`).
     - Resolve landing window via the existing `resolveServerLandingWindow`:
       ```ts
       const windowId = resolveServerLandingWindow({
         sessions: homeSessions,
         sessionOrder: deriveEffectiveSessionOrder(
           homeSessions.map((s) => s.name),
           sessionOrderByServer.get(DEFAULT_HOME_SERVER) ?? [],
         ),
         remembered: readLastWindow(DEFAULT_HOME_SERVER),
       });
       if (!windowId) return;
       consumeInitialHomeRedirect();
       navigate({
         to: "/$server/$window",
         params: { server: DEFAULT_HOME_SERVER, window: windowId },
         search: {},
         replace: true,
       });
       ```
- **URL serialization note**: Passing `window: windowId` (`@N`, matching `handleSwitchServer` in the same file) lets TanStack Router's `terminalRoute` `params.stringify` (`windowIdToUrlSegment`) render `/home/0` in the browser address bar.
- **Explicit navigation back to `/` stays on Host Overview**: Because `consumeInitialHomeRedirect()` flipped the module-scoped boolean on first landing, clicking the Host crumb, running `Go to Host` in the command palette, or navigating to `/` stays on `HostOverviewPage` for the rest of the page load.

### 5. Verification, Tests & PR Evidence

- **Backend unit tests**:
  - `app/backend/internal/apphome/apphome_test.go`: `HomeSeededPath()` resolves `<state>/home-seeded`.
  - `app/backend/internal/daemon/seed_home_test.go`:
    - `RK_SERVER_ALLOWLIST` set (both via `AllowlistActive` and env var) → returns `(false, nil)` and does **not** write marker.
    - Existing `<state>/home-seeded` marker → returns `(false, nil)`, `CreateSession` not called.
    - Existing non-infra live workspace (e.g. `work`) → writes marker, returns `(false, nil)`, `CreateSession` not called.
    - Only infra/daemon/test servers live (`rk-daemon`, `rk-jobs`, `rk-code-server`, `rk-test-foo`) → treated as zero user workspaces; proceeds to seed.
    - Snapshot store with active cohort (`.active.json`), shutdown cohort (`.last-shutdown.json`), live latest snapshot, or died tombstone → writes marker, returns `(false, nil)`, `CreateSession` not called.
    - Snapshot store read error (corrupt `.last-shutdown.json`) → fail-closed, returns `(false, nil)`, `CreateSession` not called.
    - Truly fresh install (all 4 guards pass) → calls `CreateSession("home", "home", "home", <homeDir>)`, writes `<state>/home-seeded` atomically, returns `(true, nil)`.
    - `CreateSession` failure → logs warning, leaves marker unwritten, returns `(false, err)` (non-fatal).
- **Frontend unit tests**:
  - `app/frontend/src/components/host-overview-page.test.tsx` (calling `resetInitialLandingForTest()` in `beforeEach`):
    - Sole `home` workspace (with or without `rk-daemon` present) attaches `"home"` and redirects to `/$server/$window` (`server: "home"`, `window: "@0"`, `replace: true`) on initial load.
    - Subsequent mount of `HostOverviewPage` in the same page load does **not** redirect again.
    - `/?settings=hosts` (`SettingsDialogContext.Provider` with `isOpen: true`) consumes the redirect and stays on `/`.
    - Pending `getRecoveryOffers` holds the redirect until settled; non-empty recovery offers consume and stay on `/`.
    - Multiple non-infra workspaces (`home` + `work`) or a sole non-`home` workspace (`work`) consume and stay on `/`.
- **Playwright E2E + Web Demo PR Evidence**:
  - `app/frontend/tests/e2e/fresh-home-landing.spec.ts` (with Constitution-required file header and per-`test()` JSDoc `Proves:` / `Steps:` intent comments): verifies `/` lands directly in `/home/0` when `home` is the sole user workspace and that explicit navigation back to `/` via the Host crumb stays on Host Overview; verifies `/?settings=hosts` does not redirect. Uses `page.route` / `page.routeWebSocket` stubs (following `canonical-tab-links.demo.ts` / `tty-header-telemetry.demo.ts`) because the throwaway rig sets `RK_SERVER_ALLOWLIST=rk-test-e2e-<token>-*` and must never touch a real `home` tmux socket on the host.
  - `app/frontend/tests/demo/fresh-home-landing.demo.ts`: run via `just demo fresh-home-landing --before` to capture desktop (1280×800) and mobile (375×812) Before/After recordings showing `/` staying on empty Host Overview before and landing directly inside `/home/0` after.
- **Verification gates**: `just lint`, `just test-backend`, `just test-frontend`, `just test-e2e`, `just build`.

## Affected Memory

- `hexokit/daemon-lifecycle`: (modify) Document the one-time fresh-install `home` workspace seeder (`internal/daemon/seed_home.go`, `<state>/home-seeded` marker in `apphome.HomeSeededPath()`, 4-guard checklist, startup ordering between `ReconcileOnStartup` and `snapshotter.Start`, and `Supervisor.ObserveSocket`).
- `hexokit/ui/routes-and-shell`: (modify) Document the first-open `/` → `/home/<window>` snappy landing redirect (`lib/initial-landing.ts`, `HostOverviewPage` effect, `RecoveryState.loaded` gate, and one-shot per-page-load consumption semantics).

## Impact

- **Backend**:
  - `app/backend/internal/apphome/apphome.go` (+ `apphome_test.go`)
  - `app/backend/internal/tmux/layout.go` (optional thin `CreateSessionWithWindow` wrapper reusing `CreateSessionForRestore`)
  - `app/backend/internal/daemon/seed_home.go` (new) + `app/backend/internal/daemon/seed_home_test.go` (new)
  - `app/backend/internal/tmuxctl/supervisor.go` (export `ObserveSocket`)
  - `app/backend/cmd/xk/serve.go` (3–5 line call between `ReconcileOnStartup` and `snapshotter.Start`)
- **Frontend**:
  - `app/frontend/src/lib/initial-landing.ts` (new)
  - `app/frontend/src/components/recovery-section.tsx` (add `loaded` to `RecoveryState`)
  - `app/frontend/src/components/host-overview-page.tsx` (+ `host-overview-page.test.tsx`)
  - `app/frontend/tests/e2e/fresh-home-landing.spec.ts` (new)
  - `app/frontend/tests/demo/fresh-home-landing.demo.ts` (new)
- **Zero overlap with W1 / W3**: Disjoint frontend files; single clean 3–5 line merge point in `serve.go` ordered before `snapshotter.Start(ctx)`.
- **No impact on existing E2E specs**: Existing rigs use `RK_SERVER_ALLOWLIST` + `rk-test-e2e-<token>-*` servers, so neither backend seeding nor the frontend sole-`home` redirect fires in existing suites.

## Open Questions

None — all product decisions are locked in `fab/plans/sahil/26-12-15-tailscale-onboarding-home-autorestore.md` and implementation seams are verified against the current codebase.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Seed initial tmux server `home`, group `home`, tab `home` with CWD `$HOME` (`tmux.ServerBirthDir()`) via `internal/tmux` birth-safe argv helper | Locked decision in plan `26-12-15-tailscale-onboarding-home-autorestore.md` and Constitution I (explicit argv slices) | S:95 R:95 A:95 D:95 |
| 2 | Certain | Gate fresh-install seeding on all 4 guards: `RK_SERVER_ALLOWLIST` unset, `<state>/home-seeded` absent, zero non-infra live user workspaces, and zero snapshots/tombstones/cohorts in `snapStore` | Locked decision in plan; protects existing installs, post-reboot recovery offers, deliberate `home` deletion, and e2e rigs | S:95 R:95 A:95 D:95 |
| 3 | Certain | Isolate seeder in `internal/daemon/seed_home.go` and invoke it in `serve.go` strictly after `snapStore.ReconcileOnStartup` and before `snapshotter.Start(ctx)` | Locked in plan Merge-Order Notes and Runtime Ordering Invariant with W3 (`daemon-autorestore-on-reboot`) | S:95 R:95 A:95 D:95 |
| 4 | Certain | Redirect `/` → `/home/<window>` with `replace: true` once per page load when `serversLoaded`, `recovery.loaded && offers.length === 0`, `!settingsOpen`, and `home` is the sole non-infra workspace | Locked decision in plan; subsequent explicit navigation to `/` stays on Host Overview | S:95 R:95 A:95 D:95 |
| 5 | Certain | Add `loaded: boolean` to `RecoveryState` in `recovery-section.tsx` so `HostOverviewPage` waits for `GET /api/recovery` to settle before evaluating the redirect | Codebase read showed `useRecoveryOffers` currently initializes `offers` to `[]` without a loaded flag; waiting prevents racing post-reboot recovery offers | S:80 R:90 A:90 D:85 |
| 6 | Certain | Fail closed on snapshot-store read errors (`LoadShutdownCohort`/`List("")` errors) and non-NotExist marker stat errors — skip seeding without writing the marker | Prevents corrupt recovery state or transient I/O errors from triggering spurious workspace creation | S:70 R:90 A:85 D:80 |
| 7 | Confident | Do not gate `SeedHomeWorkspaceIfFresh` on `allowBackgroundActuation` (`version != "dev"`); rely on `RK_SERVER_ALLOWLIST` guard #1 + guards #2–#4 | Plan asked to verify `allowBackgroundActuation` so `just dev` on a clean VM works; `scripts/test-e2e.sh` confirms every e2e/demo rig sets `RK_SERVER_ALLOWLIST` | S:65 R:85 A:80 D:70 |
| 8 | Confident | Export `Supervisor.ObserveSocket(name)` and call it right after seeding succeeds so `home` is synchronously attached before `snapshotter.Start` and HTTP listen | Codebase read showed unexported `observeSocket(name)` already exists on `Supervisor`; avoids racing fsnotify on the first SSE hello | S:70 R:85 A:80 D:75 |
| 9 | Confident | Use `page.route` / `page.routeWebSocket` stubs in `fresh-home-landing.spec.ts` and `fresh-home-landing.demo.ts` (matching existing demo specs) rather than birthing a host-global `home` tmux socket | Throwaway rigs scope `RK_SERVER_ALLOWLIST=rk-test-e2e-<token>-*` and must never collide with a developer's real `home` socket | S:65 R:85 A:85 D:70 |

9 assumptions (6 certain, 3 confident, 0 tentative, 0 unresolved).
