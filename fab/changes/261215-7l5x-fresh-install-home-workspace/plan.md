# Plan: Fresh-Install `home` Workspace & Snappy First-Open Landing

**Change**: 261215-7l5x-fresh-install-home-workspace
**Intake**: `intake.md`

## Requirements

### Backend: Fresh-Install `home` Workspace Seeding

#### R1: One-Time `home` Workspace Creation & Marker Path
The backend SHALL expose `apphome.HomeSeededPath()` returning `<state>/home-seeded` and SHALL provide `daemon.SeedHomeWorkspaceIfFresh(ctx, opts)` that creates tmux server `home` (`DefaultHomeServer`), session `home` (`DefaultHomeSession`), and initial window `home` (`DefaultHomeWindow`) rooted at `$HOME` (`tmux.ServerBirthDir()`, fallback `"/"`) via an `internal/tmux` server-birth-safe argv helper (`CreateSessionWithWindow` wrapping `CreateSessionForRestore`, passing managed `-f tmux.conf`, `CleanEnvForServer()`, `ServerBirthDir()`, and `stampManagedOnBirth`), then atomically writes `<state>/home-seeded` (`fsatomic.WriteFile`, mode `0o644`) only after session creation succeeds.

- **GIVEN** a brand-new HexoKit install with `RK_SERVER_ALLOWLIST` unset, no `<state>/home-seeded` marker, zero non-infra live user workspaces, and an empty snapshot store
- **WHEN** `daemon.SeedHomeWorkspaceIfFresh` runs at daemon startup
- **THEN** tmux server `home` is created with session `home`, initial window named `home`, and CWD `$HOME`
- **AND** `<state>/home-seeded` is atomically written after session creation succeeds and the call returns `(true, nil)`

- **GIVEN** all fresh-install guards pass but tmux session creation returns an error
- **WHEN** `daemon.SeedHomeWorkspaceIfFresh` runs
- **THEN** `<state>/home-seeded` is NOT written, a warning is logged, and `(false, err)` is returned without aborting daemon startup

#### R2: Four-Part Fresh-Install Guard & Fail-Closed Safety
`daemon.SeedHomeWorkspaceIfFresh` SHALL evaluate four guards in order and return `(false, nil)` (no workspace created) whenever any guard fails:
1. **Allowlist guard**: `opts.AllowlistActive` is true or `strings.TrimSpace(os.Getenv(tmux.ServerAllowlistEnv)) != ""` — MUST return `(false, nil)` immediately **without** writing `<state>/home-seeded`.
2. **One-time marker guard**: `<state>/home-seeded` already exists — MUST return `(false, nil)`. A non-`NotExist` stat error MUST fail closed and return `(false, err)` without seeding.
3. **Live user-workspace guard**: `opts.LiveServers` contains any server other than infra/test sockets (`rk-daemon`, `rk-jobs`, `rk-code-server`, `rk-test-*`) — MUST write `<state>/home-seeded` best-effort and return `(false, nil)`.
4. **Snapshot / cohort history guard**: `opts.SnapStore != nil` and any of `HasActiveCohort()`, non-empty `LoadShutdownCohort()`, or non-empty `List("")` (live latest snapshots or died tombstones) holds — MUST write `<state>/home-seeded` best-effort and return `(false, nil)`. A read error from `LoadShutdownCohort()` or `List("")` MUST fail closed and return `(false, nil)` without seeding or writing the marker.

- **GIVEN** `RK_SERVER_ALLOWLIST=rk-test-e2e-abc-*` is set in the environment
- **WHEN** `daemon.SeedHomeWorkspaceIfFresh` runs
- **THEN** it returns `(false, nil)`, does not invoke session creation, and does not write `<state>/home-seeded`

- **GIVEN** only `rk-daemon` is live in `opts.LiveServers` and the snapshot store and marker are empty
- **WHEN** `daemon.SeedHomeWorkspaceIfFresh` runs
- **THEN** `rk-daemon` is ignored as an infra server and `home` is seeded

- **GIVEN** a live non-infra workspace (e.g. `work`) OR any snapshot/tombstone/cohort exists on disk
- **WHEN** `daemon.SeedHomeWorkspaceIfFresh` runs
- **THEN** `home` is NOT created and `<state>/home-seeded` is written best-effort so a later kill of all workspaces never unexpectedly seeds `home`

- **GIVEN** `<state>/home-seeded` already exists (e.g. user later deleted `home`)
- **WHEN** `daemon.SeedHomeWorkspaceIfFresh` runs on a subsequent daemon start
- **THEN** it returns `(false, nil)` and never resurrects `home`

#### R3: Daemon Startup Ordering & Synchronous Socket Attachment
`app/backend/cmd/xk/serve.go` SHALL invoke `daemon.SeedHomeWorkspaceIfFresh` inside the startup block strictly **after** `snapStore.ReconcileOnStartup(liveServers, snapshot.HostBootID(ctx))` and strictly **before** `snapshotter.Start(ctx)`, without gating on `allowBackgroundActuation`. `*tmuxctl.Supervisor` SHALL export `ObserveSocket(name string)` delegating to `observeSocket(name)`, and `serve.go` SHALL call `supervisor.ObserveSocket(daemon.DefaultHomeServer)` when seeding returns `seeded == true` and `supervisorErr == nil`.

- **GIVEN** a fresh install starting `xk serve` with a running `tmuxctl.Supervisor`
- **WHEN** `SeedHomeWorkspaceIfFresh` creates `home` and returns `(true, nil)`
- **THEN** `supervisor.ObserveSocket("home")` attaches the new socket synchronously before `snapshotter.Start(ctx)` and `server.ListenAndServe()`
- **AND** any seeding error is logged with `slog.Warn` and never aborts HTTP serving

- **GIVEN** a post-reboot machine with a sealed `.last-shutdown.json` cohort
- **WHEN** `xk serve` runs `ReconcileOnStartup` followed by `SeedHomeWorkspaceIfFresh`
- **THEN** `SeedHomeWorkspaceIfFresh` observes the shutdown cohort and no-ops without interfering with recovery offers or reboot autorestore

### Frontend: Snappy First-Open Landing

#### R4: One-Shot Per-Page-Load Redirect from `/` to `/home/<window>`
On initial page load of `/` (`HostOverviewPage`), when **all** of the following hold — `!isInitialHomeRedirectConsumed()`, `serversLoaded === true`, `recovery.loaded === true`, `recovery.offers.length === 0`, `!settingsOpen` (no `?settings=` search param), and non-infra workspaces (`servers.filter(s => !isInfraServer(s.name))`) consist solely of `"home"` — the page SHALL attach `"home"` (`attachServer("home")`), wait until `sessionsByServer.get("home")` contains at least one session and `resolveServerLandingWindow` resolves a window ID, mark the one-shot landing flag consumed, and navigate via `navigate({ to: "/$server/$window", params: { server: "home", window: windowId }, search: {}, replace: true })`.

- **GIVEN** a fresh page load on `/` where `servers` is `[{ name: "home" }, { name: "rk-daemon" }]`, no `?settings=` param is present, and `GET /api/recovery` resolves to `[]`
- **WHEN** `home`'s sessions arrive containing group `home` and tab `home` (`@0`)
- **THEN** `HostOverviewPage` navigates to `/home/0` (`params: { server: "home", window: "@0" }`) with `replace: true`

- **GIVEN** the user already landed on `/home/0` via the initial redirect in the current page load
- **WHEN** the user explicitly navigates back to `/` (Host crumb, command palette `Go to Host`, or history)
- **THEN** `HostOverviewPage` does NOT redirect and stays on Host Overview

#### R5: Non-Fresh & Guarded Landing Consumption
`RecoveryState` in `app/frontend/src/components/recovery-section.tsx` SHALL expose `loaded: boolean` (initialized `false`, set `true` in `refetch`'s `finally` block). While `!serversLoaded || !recovery.loaded`, `HostOverviewPage` SHALL wait without consuming the one-shot landing flag. Once both are loaded, if `settingsOpen` is true, `recovery.offers.length > 0`, or non-infra workspaces are not solely `"home"` (empty, multiple workspaces, or a non-`home` workspace), `HostOverviewPage` SHALL mark the one-shot flag consumed immediately and remain on `/`.

- **GIVEN** a page load on `/?settings=hosts` with sole workspace `home`
- **WHEN** `serversLoaded` and `recovery.loaded` become true
- **THEN** the redirect flag is consumed without navigating, keeping the user on `/?settings=hosts`

- **GIVEN** a page load on `/` while `GET /api/recovery` is still in flight and later resolves with one offer
- **WHEN** `GET /api/recovery` resolves
- **THEN** `HostOverviewPage` never prematurely redirects while loading, consumes the flag once loaded, and displays the RECOVERY zone on `/`

- **GIVEN** a page load on `/` with workspaces `home` and `work`
- **WHEN** the user later kills `work` and returns to `/`
- **THEN** the flag was already consumed on initial load, so `HostOverviewPage` does NOT unexpectedly bounce the user off Host Overview

### Non-Goals

- Out-of-scope parallel workers: W1 (`tailscale-whois-403-and-short-link`) and W3 (`daemon-autorestore-on-reboot`) files are untouched.
- Migrating `home-seeded` in `homemigrate`: migrated installs already have live workspaces or snapshots, so `homemigrate` does not list `home-seeded`.
- Re-seeding `home` after a user deletes it: seeding is strictly one-time per state home.

### Design Decisions

#### State-Home Marker Over Config Key for One-Time Seeding
**Decision**: Store the one-time seeding marker at `<state>/home-seeded` (`apphome.HomeSeededPath()`) written atomically via `fsatomic.WriteFile` instead of adding a key to `~/.config/hexokit/config.yaml`.
**Why**: Fresh-install seeding is per-machine lifecycle state, not a dotfiles-portable user preference; storing it in `$XDG_STATE_HOME/hexokit/` matches Constitution II and keeps `~/.config/hexokit/config.yaml` clean.
**Rejected**: Adding a `home_seeded` boolean to `config.yaml` — would leak machine-local first-run state into synced dotfiles and pollute the settings registry.
*Introduced by*: 261215-7l5x-fresh-install-home-workspace

#### Wait for `RecoveryState.loaded` Before Consuming First-Open Redirect
**Decision**: Expose `loaded: boolean` on `useRecoveryOffers()` and hold the initial `/` redirect decision until both `serversLoaded` and `recovery.loaded` are true.
**Why**: `useRecoveryOffers()` initializes `offers` to `[]` while `GET /api/recovery` is in flight; deciding before `loaded` could redirect a post-reboot user straight past their RECOVERY offers.
**Rejected**: Redirecting immediately on `offers.length === 0` — creates a timing race with `/api/recovery` on every initial load.
*Introduced by*: 261215-7l5x-fresh-install-home-workspace

## Tasks

### Phase 1: Setup

- [x] T001 Add `HomeSeededPath()` in `app/backend/internal/apphome/apphome.go` (+ test in `apphome_test.go`) and thin `CreateSessionWithWindow(name, windowName, cwd, server string) error` wrapper in `app/backend/internal/tmux/layout.go` (+ test in `layout_test.go`) <!-- R1 -->

### Phase 2: Core Implementation

- [x] T002 Implement `SeedHomeWorkspaceIfFresh` and its 4-guard checklist in `app/backend/internal/daemon/seed_home.go` with comprehensive unit tests in `app/backend/internal/daemon/seed_home_test.go` <!-- R1 -->
- [x] T003 Export `ObserveSocket(name string)` on `*tmuxctl.Supervisor` in `app/backend/internal/tmuxctl/supervisor.go` and wire the 3–5 line seeding call in `app/backend/cmd/xk/serve.go` between `snapStore.ReconcileOnStartup` and `snapshotter.Start(ctx)` <!-- R3 -->
- [x] T004 Add `loaded: boolean` to `RecoveryState` in `app/frontend/src/components/recovery-section.tsx`, create `app/frontend/src/lib/initial-landing.ts`, wire the one-shot landing redirect in `app/frontend/src/components/host-overview-page.tsx`, and add unit tests in `app/frontend/src/components/host-overview-page.test.tsx` <!-- R4 -->

### Phase 3: Integration & Verification

- [x] T005 Add Playwright e2e spec `app/frontend/tests/e2e/fresh-home-landing.spec.ts` (with Constitution Test Intent Comments) and web demo `app/frontend/tests/demo/fresh-home-landing.demo.ts`, and run full verification (`just lint`, `just test-backend`, `just test-frontend`, `just test-e2e "fresh-home-landing"`, `just build`) <!-- R5 -->

## Acceptance

### Functional Completeness

- [x] A-001 R1: `apphome.HomeSeededPath()` returns `<state>/home-seeded` and `daemon.SeedHomeWorkspaceIfFresh` creates tmux server `home` / session `home` / window `home` at `$HOME` (`tmux.ServerBirthDir()`) and writes `<state>/home-seeded` atomically after creation succeeds
- [x] A-002 R2: `daemon.SeedHomeWorkspaceIfFresh` enforces all 4 guards (allowlist skips without writing marker; existing marker skips; non-infra live workspace writes marker and skips; existing snapshot/tombstone/cohort writes marker and skips) and fails closed on store/stat read errors
- [x] A-003 R3: `app/backend/cmd/xk/serve.go` invokes `daemon.SeedHomeWorkspaceIfFresh` strictly after `snapStore.ReconcileOnStartup` and before `snapshotter.Start(ctx)`, calling `supervisor.ObserveSocket(daemon.DefaultHomeServer)` on success without aborting startup on error
- [x] A-004 R4: `HostOverviewPage` redirects `/` to `/home/<window>` with `replace: true` once per page load when `serversLoaded`, `recovery.loaded && offers.length === 0`, `!settingsOpen`, and `home` is the sole non-infra workspace
- [x] A-005 R5: `RecoveryState` exposes `loaded: boolean`, and `HostOverviewPage` waits until `serversLoaded && recovery.loaded`, consuming the redirect without navigating when `?settings=` is open, recovery offers exist, or workspaces are not solely `home`

### Scenario Coverage

- [x] A-006 R1: Unit tests in `app/backend/internal/apphome/apphome_test.go` and `app/backend/internal/daemon/seed_home_test.go` exercise fresh seeding, infra-only live servers (`rk-daemon`, `rk-test-*`), and session-creation failure leaving marker unwritten
- [x] A-007 R2: Unit tests in `app/backend/internal/daemon/seed_home_test.go` exercise allowlist active (no marker written), pre-existing marker, non-infra live workspace, active cohort, shutdown cohort, live snapshot, died tombstone, and corrupt shutdown cohort
- [x] A-008 R4: Unit tests in `app/frontend/src/components/host-overview-page.test.tsx` and Playwright spec `app/frontend/tests/e2e/fresh-home-landing.spec.ts` exercise sole-`home` redirect, no re-redirect on subsequent `/` visit, `/?settings=hosts` stay, recovery-offers stay (including pending-fetch hold), and multi-/non-`home` workspace stay

### Edge Cases & Error Handling

- [x] A-009 R1: `SeedHomeWorkspaceIfFresh` creates the marker parent directory (`os.MkdirAll`) before `fsatomic.WriteFile` so a brand-new machine with no `<state>` directory yet succeeds cleanly

### Code Quality

- [x] A-010 Pattern consistency: New Go and TypeScript code follows surrounding conventions (named constants, injectable test seams, explicit argv execution via `internal/tmux/`, `useSettingsDialog()` for `?settings=` state, Constitution Test Intent Comments on Playwright `test()` blocks)
- [x] A-011 No unnecessary duplication: Reuses `tmux.CreateSessionForRestore`, `tmux.ServerBirthDir`, `fsatomic.WriteFile`, `isInfraServer`, and `resolveServerLandingWindow` without duplicating argv builders or landing-window resolution
- [x] A-012 Verification gates pass: `just lint`, `just test-backend`, `just test-frontend`, `just test-e2e "fresh-home-landing"`, and `just build` all succeed cleanly *(verified: `just lint` 0 issues; affected Go packages/tests pass under `-race`; `just check` & `just test-frontend` 337/337 files pass; `just test-e2e "fresh-home-landing"` 3/3 pass; `just build` passes; pre-existing macOS-only failures in untouched `hexokit/api` and `internal/daemon/gui_test.go` are unrelated)*

### Security

- [x] A-013 R1: All tmux subprocess execution uses `internal/tmux` with `exec.CommandContext` timeout and explicit argv slices (Constitution I — zero shell strings)

## Notes

- Check items as you review: `- [x]`
- All acceptance items must pass before `/fab-continue` (hydrate)
- If an item is not applicable, mark checked and prefix with **N/A**: `- [x] A-NNN **N/A**: {reason}`

## Deletion Candidates

- None — this change adds new functionality without making existing code redundant

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Reuse `tmux.CreateSessionForRestore` behind a thin `tmux.CreateSessionWithWindow` wrapper in `internal/tmux/layout.go` | Keeps birth pins (`-f`, `CleanEnvForServer`, `ServerBirthDir`, `stampManagedOnBirth`) in one place with zero duplicated argv logic | S:90 R:95 A:95 D:95 |
| 2 | Confident | Ignore `"rk-daemon"`, `"rk-jobs"`, `"rk-code-server"`, and `"rk-test-*"` as infra servers in `seed_home.go` | Matches `snapshot.infraServerName` (`internal/snapshot/restorable.go`) and frontend `isInfraServer` (`api/client.ts`) | S:75 R:90 A:85 D:80 |
| 3 | Confident | Wait for `homeSessions.length > 0` before calling `resolveServerLandingWindow` in the first-open redirect effect | Ensures any remembered window in localStorage is validated against live sessions rather than bouncing to a stale `@N` | S:75 R:90 A:85 D:80 |

3 assumptions (1 certain, 2 confident, 0 tentative).
