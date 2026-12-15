# Intake: Daemon Autorestore on Reboot

**Change**: 261215-e3us-daemon-autorestore-on-reboot
**Created**: 2026-12-16

## Origin

> Execute step W3 (daemon-autorestore-on-reboot) of the plan at /Users/sahil/code/sahil87/hexokit/fab/plans/sahil/26-12-15-tailscale-onboarding-home-autorestore.md. Read the whole plan first (Locked Decisions and Merge-Order Notes bind you), then implement only the W3 Brief.

Initiated as Worker 3 (`W3`) of the parallel 3-worker plan `fab/plans/sahil/26-12-15-tailscale-onboarding-home-autorestore.md` (derived from a 2026-12-15 `/fab-discuss` session). All product and architectural decisions below were locked during that discussion and bind this change.

### Merge-Order & Parallel-Worker Constraints (Binding)

- **Disjoint frontend ownership**: W3 owns `app/frontend/src/components/settings-autostart-row.tsx` (+ `settings-autostart-row.test.tsx`), `app/frontend/src/components/settings-dialog.tsx` (passing `registry` into `<DaemonAutostartRow />`), and `app/frontend/src/lib/settings-address.ts` (adding `SETTINGS_PLACES.autorestore`). Do not touch W1 files (`settings-remote-*.tsx`) or W2 files (`host-overview-page.tsx`).
- **Minimal `serve.go` touchpoint**: W2 and W3 both add a startup hook around `snapStore.ReconcileOnStartup` / `snapshotter.Start` in `app/backend/cmd/xk/serve.go`. Keep all autorestore logic in its own dedicated package file (`app/backend/internal/snapshot/autorestore.go`) so `serve.go` stays a 3–5 line call that merges cleanly with W2 regardless of merge order.
- **Runtime ordering invariant with W2**:
  1. `snapStore.ReconcileOnStartup(liveServers, bootID)` runs first.
  2. (W2 `SeedHomeWorkspaceIfFresh` runs here when merged — no-op whenever `.last-shutdown.json` or any snapshot/tombstone exists.)
  3. `snapshotter.Start(ctx)` starts observing sockets.
  4. W3 (`RunAutorestoreOnBoot`) runs asynchronously on `.last-shutdown.json` if `daemon.autorestore` is enabled, Daemon autostart is active, and `bootID` changed; on a brand-new machine `.last-shutdown.json` is nil/empty, so W3 is a strict no-op.

## Why

HexoKit already supports starting the daemon automatically after a reboot (`xk daemon autostart on`, Linux systemd + lingering and macOS login LaunchAgent) and sealing pre-shutdown workspaces into `.last-shutdown.json` with idle-at-composer agent resume (`snapshot.RestoreWithOptions` with `RestoreOptions{ResumeAgents: true}`). However, after a machine reboots, users still have to open Host Overview and manually click **Restore** in the RECOVERY zone (or run `xk mux snapshot restore --all --resume`) before their workspaces and agent conversations come back.

Users running always-on Linux boxes or macOS workstations with Daemon autostart enabled want an opt-in way for HexoKit to automatically recreate their pre-shutdown workspaces and resume captured agent conversations idle at their composer as soon as the daemon starts after a genuine OS reboot — without ever firing on normal `xk daemon restart`, upgrades, or same-boot restarts, and without silently dropping failed restores from manual recovery.

### Why This Approach Over Alternatives

- **Live autostart status check at startup (not a systemd/launchd CLI flag)**: Checking `autostart.For(runtime.GOOS).Status()` at serve startup avoids modifying `ExecStart` / `ProgramArguments` in existing users' generated systemd units and LaunchAgents, which would otherwise mark every existing registration `stale` on upgrade.
- **Both Linux (boot) and macOS (login) supported**: Gating on `!strings.HasPrefix(summary, "off")` covers both Linux `on (boot)` and macOS `login only (not boot)`, matching `isAutostartEnabled` in the Settings UI so backend and frontend agree 100% on both platforms.
- **Genuine reboot check (`currentBootID != cohort.BootID`) + once-per-boot `.autorestore.json` dedupe**: Prevents autorestore from firing on `xk daemon restart`, version upgrades, or crash-restart loops within the same boot.
- **Constitution II (Disposable Daemon) alignment**: Autorestore is an explicit user-opted-in recovery drive triggered once at boot from the sealed pre-shutdown backup cohort (`.last-shutdown.json`). Once restored, tmux owns all live state and no live-state query ever reads from snapshots.

## What Changes

### 1. Backend: `daemon.autorestore` Settings Registry Key

Files: `app/backend/internal/settings/settings.go`, `app/backend/internal/settings/registry_test.go`, `app/backend/internal/settings/settings_test.go`.

- Add `DaemonAutorestore bool` to `settings.Settings` (default `false` in `Default()`, zero-value).
- Add exported constant `DaemonAutorestoreKey = "daemon.autorestore"` (optional convenience matching `TelemetryEnabledKey` / `PRNudgeKey`) or literal `"daemon.autorestore"` in the `registry` slice.
- Register `"daemon.autorestore"` in `registry`:
  - `key: "daemon.autorestore"`
  - `kind: "bool"`
  - `def: "false"`
  - `desc`: `"Automatically restore pre-shutdown workspaces and resume agent conversations when HexoKit starts after a reboot (requires Daemon autostart). Off by default."`
  - `category: "behavior"` *(verified against `registry` and `registry_test.go`: existing General-tab toggles `auto_name`, `pr_nudge`, `cron_ticker`, `easter_eggs`, `telemetry.enabled`, `announcements.whats_new` all use `"behavior"`; there is no `"general"` category in the registry)*
  - `ui: true`
  - `live: true`
  - `parse`: tolerant `strconv.ParseBool(strings.Trim(value, "\""))` setting `s.DaemonAutorestore`
  - `serialize`: emits `"daemon.autorestore: true\n"` only when `s.DaemonAutorestore` is `true` (omitted when `false`, matching `tailscale.allow_tailnet_members` and `tailscale.enabled`)
  - `read`: `func(s *Settings) any { return s.DaemonAutorestore }`
  - `apply`: `boolValue(func(s *Settings) *bool { return &s.DaemonAutorestore }, false)`
- Because `ui: true` and registered in `internal/settings`, `daemon.autorestore` automatically surfaces in `GET /api/settings`, `POST /api/settings`, `xk settings set daemon.autorestore true`, and **Settings → All settings** under **Behavior** (`Stored in: This host`).
- Update `registry_test.go` (`wantKeys`, metadata checks, `TestReadValue_defaultSettings`, JSON round-trip) and `settings_test.go` (parse/serialize round-trip, omit-when-false).

### 2. Backend: Autostart Active Helper

Files: `app/backend/internal/daemon/autostart/autostart.go`, `app/backend/internal/daemon/autostart/autostart_test.go`.

- Add pure helpers on `autostart`:
  ```go
  // IsActiveSummary reports whether a Status.Summary() string represents an
  // active autostart registration — true for Linux `on (boot)` and macOS
  // `login only (not boot)`, false for empty or any `off…` state.
  // Mirrors isAutostartEnabled in settings-autostart-row.tsx.
  func IsActiveSummary(summary string) bool {
      return summary != "" && !strings.HasPrefix(summary, "off")
  }

  // IsActive reports whether the OS service manager currently has an active
  // autostart registration (Linux boot or macOS login).
  func (s Status) IsActive() bool {
      return IsActiveSummary(s.Summary())
  }
  ```
- Unit-test `Status.IsActive()` and `IsActiveSummary()` across all 6 `Summary*` constants (`SummaryOnBoot` → `true`, `SummaryLoginNotBoot` → `true`, `SummaryOff` / `SummaryDisabled` / `SummaryLingerOff` / `SummaryLingerUnknown` / `""` → `false`).

### 3. Backend: Boot Autorestore Engine

Files: `app/backend/internal/snapshot/autorestore.go` (new), `app/backend/internal/snapshot/autorestore_test.go` (new).

- Define dot-prefixed per-boot state marker inside `Store.dir` (dot-prefixed so `Store.List` ignores it and it can never collide with a valid tmux server name):
  ```go
  const (
      autorestoreStateFile           = ".autorestore.json"
      defaultAutorestoreServerTimeout = 45 * time.Second
  )

  type AutorestoreState struct {
      BootID      string    `json:"bootId"`
      AttemptedAt time.Time `json:"attemptedAt"`
      Restored    []string  `json:"restored,omitempty"`
      Failed      []string  `json:"failed,omitempty"`
  }

  type AutorestoreOptions struct {
      Enabled          bool
      AutostartEnabled bool
      CurrentBootID    string
      Store            *Store
      LiveServers      []string
      PerServerTimeout time.Duration // defaults to 45s when <= 0
      RestoreFn        func(ctx context.Context, server string, snap *Snapshot, ropts RestoreOptions) (*RestoreReport, error)
      Logger           *slog.Logger
  }

  type AutorestoreSummary struct {
      Skipped  string
      Restored []string
      Failed   []string
  }
  ```
- Add store helpers `LoadAutorestoreState() (*AutorestoreState, error)` (missing file returns `(nil, nil)`) and `WriteAutorestoreState(state AutorestoreState) error` (atomic via `fsatomic.WriteFile`, `os.MkdirAll(s.dir, dirMode)`).
- Implement `RunAutorestoreOnBoot(ctx context.Context, opts AutorestoreOptions) AutorestoreSummary`:
  1. Default `Logger` to `slog.Default()`, `RestoreFn` to `RestoreWithOptions`, and `PerServerTimeout` to `45 * time.Second`.
  2. If `!opts.Enabled || !opts.AutostartEnabled` → return `AutorestoreSummary{Skipped: "disabled"}`.
  3. If `opts.Store == nil` → return `AutorestoreSummary{Skipped: "no-store"}`.
  4. If `strings.TrimSpace(opts.CurrentBootID) == ""` → return `AutorestoreSummary{Skipped: "unknown-boot-id"}` (never guess when `HostBootID` couldn't be read).
  5. Load `.last-shutdown.json` via `opts.Store.LoadShutdownCohort()`. If error (log `Warn`) or `cohort == nil || len(cohort.Servers) == 0` → return `AutorestoreSummary{Skipped: "empty-cohort"}`.
  6. **Genuine reboot check**: If `strings.TrimSpace(cohort.BootID) == "" || cohort.BootID == opts.CurrentBootID` → return `AutorestoreSummary{Skipped: "same-boot"}`. Guarantees `xk daemon restart` or upgrade never triggers autorestore.
  7. **Once-per-boot dedupe**: Load `.autorestore.json` via `opts.Store.LoadAutorestoreState()`. On corrupt JSON, log `Warn` and treat as nil. If `state != nil && state.BootID == opts.CurrentBootID` → return `AutorestoreSummary{Skipped: "already-attempted"}`.
  8. **Persist in-progress marker BEFORE starting restores**: Write `AutorestoreState{BootID: opts.CurrentBootID, AttemptedAt: time.Now().UTC()}` via `WriteAutorestoreState` so a crash or restart mid-restore never loops on the same boot. Log `Warn` if writing fails, continuing best-effort.
  9. Build a `liveSet` from `opts.LiveServers`. Iterate each `server` in `cohort.Servers`:
     - If `ctx.Err() != nil`: record remaining servers in `Failed` (or stop cleanly — remaining servers stay in `.last-shutdown.json` for manual recovery) and break.
     - If `liveSet[server]`: already live — remove from `.last-shutdown.json` via `opts.Store.RemoveFromShutdownCohort(server)` (log `Warn` on error) and continue (do not invoke `RestoreFn`).
     - Load latest snapshot via `opts.Store.LoadLatest(server)`. If error or `snap == nil`: log `Warn`, append `server` to `Failed`, and continue.
     - Run `opts.RestoreFn(srvCtx, server, snap, RestoreOptions{ResumeAgents: true})` under `srvCtx, cancel := context.WithTimeout(ctx, perServerTimeout)` (bounded by parent `ctx`).
     - On success: call `opts.Store.RemoveFromShutdownCohort(server)` (log `Warn` on error), append `server` to `Restored`, and log `Info` (`"snapshot: autorestored workspace on boot"`).
     - On error: **leave `server` in `.last-shutdown.json`** so Host Overview RECOVERY still offers manual inspection/retry, append `server` to `Failed`, and log `Warn`.
  10. Atomically persist updated `.autorestore.json` with final `BootID`, `AttemptedAt`, `Restored`, and `Failed` slices.
  11. Return `AutorestoreSummary{Restored: restored, Failed: failed}`.

### 4. Backend: `serve.go` Startup Wiring

File: `app/backend/cmd/xk/serve.go`.

- Right after `snapStore.ReconcileOnStartup(liveServers, bootID)` and `snapshotter.Start(ctx)`, capture `bootID := snapshot.HostBootID(ctx)` once for both calls.
- Keep `serve.go` minimal (3–5 lines at the call site, gated on `allowBackgroundActuation` so dev builds and e2e rigs never unexpectedly restore the host's live workspaces):
  ```go
  if allowBackgroundActuation {
      startAutorestoreOnBoot(ctx, snapStore, liveServers, bootID, logger)
  }
  ```
- Define a small helper `startAutorestoreOnBoot` (in `serve.go` or a dedicated helper) that:
  1. Checks `settings.Load().DaemonAutorestore`. If `false`, returns immediately without spawning a goroutine or probing the OS service manager.
  2. Spawns a single background goroutine (never blocking HTTP listen):
     - Looks up `backend, err := autostart.For(runtime.GOOS)` — if unsupported, logs `Debug` and returns.
     - Queries `st, err := backend.Status(stCtx)` with a bounded `5 * time.Second` timeout (derived from `ctx`). If error or `!st.IsActive()`, logs `Debug` and returns.
     - Calls `snapshot.RunAutorestoreOnBoot(ctx, snapshot.AutorestoreOptions{Enabled: true, AutostartEnabled: true, CurrentBootID: bootID, Store: snapStore, LiveServers: liveServers, Logger: logger})`.
  - Note: `startGigFacts(ctx)` has already run synchronously earlier in `serve.go`, so `snapshot.SetResumableCLI(facts.CanResume)` is already installed before `startAutorestoreOnBoot` runs.
  - Note on UI/supervisor notification: `supervisor`'s fsnotify socket watcher automatically discovers restored tmux sockets and opens control-mode clients. `RecoverySection` fetches `GET /api/recovery` on mount (there is no recovery SSE event kind and no `NotifyRecoveryChanged` method on `api.Server`), and `RemoveFromShutdownCohort` removes each restored server from `.last-shutdown.json` immediately on restore success.

### 5. Frontend: Settings → General → Daemon Row & Address

Files:
- `app/frontend/src/lib/settings-address.ts`
- `app/frontend/src/components/settings-autostart-row.tsx`
- `app/frontend/src/components/settings-dialog.tsx`
- `app/frontend/src/components/settings-autostart-row.test.tsx`

Changes:
- In `app/frontend/src/lib/settings-address.ts`, add to `SETTINGS_PLACES`:
  ```ts
  autorestore: { tab: "general", section: "autorestore" },
  ```
- In `app/frontend/src/components/settings-dialog.tsx`, update `GeneralPanel` to pass `registry`:
  ```tsx
  <DaemonAutostartRow registry={registry} />
  ```
- In `app/frontend/src/components/settings-autostart-row.tsx`:
  - Accept `{ registry }: { registry?: SettingsRegistry }` on `DaemonAutostartRow` (optional so existing bare `<DaemonAutostartRow />` callers/tests stay safe while `GeneralPanel` always supplies `registry`).
  - Inside the existing `<SettingsTopic label="Daemon">`, directly below the `Daemon autostart` `<PreferenceRow>`, render the `Autorestore on system restart` `<PreferenceRow>` when `registry` is provided (and `autostart.supported` is `true` — wait: even when `autostart.supported` is `false`, `enabled` is `false` so rendering it disabled with `"Requires Daemon autostart to be enabled."` or rendering it for all hosts where `DaemonAutostartRow` renders keeps `SETTINGS_PLACES.autorestore` addressable on every host).
    - `label="Autorestore on system restart"`
    - `sublabel`: platform-tailored copy:
      - `platform === "darwin"`: `"Automatically restore your previous workspaces and resume agent conversations when HexoKit starts after a reboot and login."`
      - default / `"linux"`: `"Automatically restore your previous workspaces and resume agent conversations when HexoKit starts after a system reboot."`
    - `meta="daemon.autorestore"`
    - `scope="host"`
    - `htmlFor="settings-daemon-autorestore-toggle"`
    - `anchor={SETTINGS_PLACES.autorestore}`
  - Toggle switch:
    - `id="settings-daemon-autorestore-toggle"`
    - `data-testid="settings-daemon-autorestore-toggle"`
    - `role="switch"`
    - `aria-label="Autorestore on system restart"`
    - `aria-checked={autorestoreOn}` (reads `registry.settingValue("daemon.autorestore") === true`, preserving the stored value visually even when disabled!)
    - `disabled={!enabled || autorestoreBusy}` where `enabled = isAutostartEnabled(autostart)` (true for both Linux `on (boot)` and macOS `login only (not boot)`).
    - Uses the same `SWITCH_TRACK_ON` / `SWITCH_TRACK_OFF` / `SWITCH_KNOB_ON` / `SWITCH_KNOB_OFF` styling as the sibling `Daemon autostart` toggle (with `disabled:opacity-50 disabled:cursor-not-allowed`).
    - On click: calls `registry.commitSetting("daemon.autorestore", !autorestoreOn)` with `autorestoreBusy` guard and inline `<TextSettingError message={autorestoreError} />` on failure.
  - When `!enabled`, render a muted inline note right beneath/beside the toggle:
    `"Requires Daemon autostart to be enabled."`
  - Toggling Daemon autostart off disables the autorestore switch without mutating or clearing the stored `daemon.autorestore` value in `config.yaml`, so flipping Daemon autostart back on restores the user's preference.

### 6. Verification & PR Evidence

- **Backend unit tests**:
  - `app/backend/internal/settings/registry_test.go` + `settings_test.go`: `daemon.autorestore` default (`false`), metadata (`kind: "bool"`, `category: "behavior"`, `ui: true`, `live: true`), JSON read/apply, YAML round-trip (emitted when `true`, omitted when `false`).
  - `app/backend/internal/daemon/autostart/autostart_test.go`: `Status.IsActive()` and `IsActiveSummary()` return `true` for `on (boot)` and `login only (not boot)`, `false` for all `off*` states and `""`.
  - `app/backend/internal/snapshot/autorestore_test.go`:
    - Skips when `Enabled` is `false` (`Skipped: "disabled"`).
    - Skips when `AutostartEnabled` is `false` (`Skipped: "disabled"`).
    - Skips when `CurrentBootID == ""` (`Skipped: "unknown-boot-id"`).
    - Skips when `.last-shutdown.json` is absent or empty (`Skipped: "empty-cohort"`).
    - Skips when `cohort.BootID == ""` or `cohort.BootID == CurrentBootID` (same boot / `xk daemon restart`, `Skipped: "same-boot"`).
    - Skips when `.autorestore.json` already matches `CurrentBootID` (`Skipped: "already-attempted"`).
    - On genuine reboot (`cohort.BootID != CurrentBootID`): calls `RestoreFn` with `RestoreOptions{ResumeAgents: true}` for every non-live server in `.last-shutdown.json`, removes already-live and successfully restored servers from `.last-shutdown.json`, leaves failed servers in `.last-shutdown.json`, and persists `.autorestore.json` with `BootID`, `Restored`, and `Failed`.
- **Frontend unit tests**:
  - `app/frontend/src/components/settings-autostart-row.test.tsx`:
    - Autorestore toggle is disabled and shows `"Requires Daemon autostart to be enabled."` when autostart is off.
    - Autorestore toggle is enabled and commits `daemon.autorestore` on Linux (`on (boot)`) AND macOS (`login only (not boot)`).
    - Turning autostart off disables the autorestore toggle without throwing and preserves its stored checked state.
    - Inline error renders when `commitSetting` rejects.
- **Playwright e2e & PR Evidence demo**:
  - Update `app/frontend/tests/e2e/settings-dialog.spec.ts` (including Test Intent Comments per Constitution) to verify the `Autorestore on system restart` row is disabled when autostart is off and enabled/commits `daemon.autorestore` when autostart is on.
  - Update `app/frontend/tests/demo/settings-autostart-row.demo.ts` (or add a dedicated `app/frontend/tests/demo/daemon-autorestore.demo.ts` — prefer a dedicated `daemon-autorestore.demo.ts` so `--before` cleanly shows the row absent on base and present/interactive on after across desktop + mobile!) and run `just demo daemon-autorestore --before` to produce PR evidence.
- **Full gates**: `just lint`, `just test-backend`, `just test-frontend`, `just test-e2e "settings-dialog"`, `just build`.

## Affected Memory

- `hexokit/configuration`: (modify) Add `daemon.autorestore` row to the Settings Registry table (`bool`, default `false`, category `behavior`, `ui: true`, `live: true`, omitted when false)
- `hexokit/daemon-autostart`: (modify) Document `Status.IsActive()` / `IsActiveSummary()` active-state helper and the Settings → General → Daemon `Autorestore on system restart` row gated on autostart
- `hexokit/layout-snapshots`: (modify) Document opt-in boot-cohort autorestore (`RunAutorestoreOnBoot`, `.autorestore.json` once-per-boot dedupe, genuine reboot check via `HostBootID`, `RestoreOptions{ResumeAgents: true}`, failed-server retention in `.last-shutdown.json`)
- `hexokit/ui/dialogs-and-state`: (modify) Document the `Autorestore on system restart` row under Settings → General → Daemon (`SETTINGS_PLACES.autorestore`, disabled with helper note when autostart is off, preserved stored preference)

## Impact

- **Backend**:
  - `app/backend/internal/settings/settings.go` (+ `registry_test.go`, `settings_test.go`)
  - `app/backend/internal/daemon/autostart/autostart.go` (+ `autostart_test.go`)
  - `app/backend/internal/snapshot/autorestore.go` (new) + `app/backend/internal/snapshot/autorestore_test.go` (new)
  - `app/backend/cmd/xk/serve.go` (minimal 3–5 line startup call + helper)
- **Frontend**:
  - `app/frontend/src/lib/settings-address.ts`
  - `app/frontend/src/components/settings-autostart-row.tsx` (+ `settings-autostart-row.test.tsx`)
  - `app/frontend/src/components/settings-dialog.tsx`
  - `app/frontend/tests/e2e/settings-dialog.spec.ts`
  - `app/frontend/tests/demo/daemon-autorestore.demo.ts` (new)
- **APIs / Compatibility**: Backward-compatible additive setting in `GET/POST /api/settings`; no new HTTP endpoints; no changes to generated systemd unit or launchd plist bytes (zero `stale` churn on upgrade).

## Open Questions

None — all design, platform, safety, and merge-order decisions are locked in `fab/plans/sahil/26-12-15-tailscale-onboarding-home-autorestore.md`.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Register `daemon.autorestore` under `category: "behavior"` (not `"general"`) | Verified in `app/backend/internal/settings/settings.go` and `registry_test.go`: the registry has no `"general"` category, and all sibling General-tab toggles (`auto_name`, `pr_nudge`, `cron_ticker`, `easter_eggs`, `telemetry.enabled`, `announcements.whats_new`) use `"behavior"` | S:95 R:95 A:100 D:100 |
| 2 | Certain | Support `daemon.autorestore` on both Linux (`on (boot)`) and macOS (`login only (not boot)`), gated on live `autostart.Status.IsActive()` rather than a unit CLI flag | Locked in plan § Locked Decisions — avoids marking existing systemd units / LaunchAgents `stale` on upgrade and matches `isAutostartEnabled` in the UI | S:100 R:85 A:95 D:100 |
| 3 | Certain | Restore asynchronously with `RestoreOptions{ResumeAgents: true}` only on genuine OS reboot (`cohort.BootID != "" && cohort.BootID != currentBootID`), deduped per boot via `.autorestore.json` written before restores begin | Locked in plan § Locked Decisions & W3 Brief — prevents firing on `xk daemon restart` or upgrade, prevents mid-restore crash loops, and retains failed servers in `.last-shutdown.json` for manual recovery | S:100 R:85 A:95 D:100 |
| 4 | Certain | Gate `serve.go` autorestore invocation on `allowBackgroundActuation` (`managedPollingEnabled()`) | Plan W3 Brief explicitly specifies gating on `allowBackgroundActuation` so dev builds and e2e rigs never restore the host's live servers | S:95 R:95 A:95 D:95 |
| 5 | Certain | Do not add a new SSE event kind for recovery changes; rely on `supervisor`'s automatic socket discovery and `RemoveFromShutdownCohort` for subsequent `GET /api/recovery` reads | Verified in `app/backend/api/` and `app/frontend/src/components/recovery-section.tsx`: no `NotifyRecoveryChanged` seam or recovery SSE event exists, and `recovery-section.tsx` intentionally fetches once on mount with no SSE kind | S:80 R:90 A:90 D:85 |
| 6 | Certain | Preserve the stored `daemon.autorestore` value in `config.yaml` when Daemon autostart is toggled off, rendering the switch disabled with `"Requires Daemon autostart to be enabled."` | Specified in plan W3 Brief — flipping Daemon autostart back on restores the user's preference without extra writes | S:90 R:95 A:95 D:90 |
| 7 | Certain | Add a dedicated `app/frontend/tests/demo/daemon-autorestore.demo.ts` for `just demo daemon-autorestore --before` rather than overloading `settings-autostart-row.demo.ts` | Keeps `--before` cleanly contrasting base (row absent) vs after (row disabled when autostart off, enabled and toggling on Linux & macOS when autostart on) without risking unrelated assertions in the existing autostart demo | S:75 R:95 A:90 D:85 |

7 assumptions (7 certain, 0 confident, 0 tentative, 0 unresolved).
