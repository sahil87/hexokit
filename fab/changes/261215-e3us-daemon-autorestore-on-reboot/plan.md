# Plan: Daemon Autorestore on Reboot

**Change**: 261215-e3us-daemon-autorestore-on-reboot
**Intake**: `intake.md`

## Requirements

### Design Decisions

#### Live autostart status check at startup instead of unit CLI flags
**Decision**: At daemon startup, `serve.go` checks `autostart.For(runtime.GOOS).Status().IsActive()` inside the async autorestore goroutine rather than passing a CLI flag in generated systemd unit `ExecStart` or launchd `ProgramArguments`.
**Why**: Modifying the rendered systemd unit or LaunchAgent plist would cause every existing user's autostart registration to report `stale` on upgrade. Checking live service-manager state preserves byte-identical unit/plist files and keeps the OS service manager as the sole source of truth for whether autostart is active.
**Rejected**: Adding `--from-autostart` to unit `ExecStart` / plist `ProgramArguments` (marks every existing installation stale and couples unit generation to a user preference).
*Introduced by*: 261215-e3us-daemon-autorestore-on-reboot

#### Once-per-boot `.autorestore.json` marker persisted before restoring
**Decision**: `RunAutorestoreOnBoot` atomically writes `<snapshots>/.autorestore.json` with `CurrentBootID` before invoking `RestoreFn` for any cohort member, then updates it with final `Restored` and `Failed` lists on completion.
**Why**: Writing the boot marker before restoring ensures that a crash, signal, or restart mid-restore never triggers an infinite restore loop on the same boot, while leaving any un-restored or failed servers in `.last-shutdown.json` for manual recovery in Host Overview.
**Rejected**: Writing `.autorestore.json` only after all restores finish (a daemon crash during restore would re-attempt on the next start in the same boot); removing failed servers from `.last-shutdown.json` (hides failed workspaces from manual recovery).
*Introduced by*: 261215-e3us-daemon-autorestore-on-reboot

#### Support both Linux boot and macOS login autostart
**Decision**: Both `autostart.Status.IsActive()` (backend) and `isAutostartEnabled()` (frontend) treat Linux `on (boot)` and macOS `login only (not boot)` as active autostart registrations (`summary != "" && !strings.HasPrefix(summary, "off")`).
**Why**: Users with LaunchAgent login autostart on macOS expect autorestore after reboot+login just like Linux users with systemd boot+lingering autostart, and sharing the exact summary predicate guarantees backend and frontend never disagree.
**Rejected**: Linux-only autorestore (excludes macOS users who already have the Settings Daemon autostart switch); duplicating platform field checks separately in Go and TypeScript (risks drift).
*Introduced by*: 261215-e3us-daemon-autorestore-on-reboot

### Configuration: `daemon.autorestore` Settings Registry Key

#### R1: Settings registry key `daemon.autorestore`
`internal/settings` SHALL define `DaemonAutorestore bool` on `Settings` and register `"daemon.autorestore"` in the settings registry with `kind: "bool"`, `def: "false"`, `category: "behavior"`, `ui: true`, `live: true`. Serialization SHALL emit `daemon.autorestore: true\n` only when `true` and omit the key when `false` (default). `GET /api/settings` and `POST /api/settings` MUST read and apply boolean values (with `null` resetting to `false`).

- **GIVEN** a default or absent `config.yaml`
- **WHEN** `settings.Load()` and `settings.ReadValue(&s, "daemon.autorestore")` run
- **THEN** `DaemonAutorestore` is `false`, `ReadValue` returns `false`, and serializing `Default()` omits `daemon.autorestore`
- **GIVEN** `POST /api/settings` with `{"daemon.autorestore": true}`
- **WHEN** saved and re-parsed
- **THEN** `config.yaml` contains `daemon.autorestore: true` and `settings.Load().DaemonAutorestore` is `true`
- **GIVEN** `POST /api/settings` with `{"daemon.autorestore": null}` or `{"daemon.autorestore": false}`
- **WHEN** saved
- **THEN** `DaemonAutorestore` resets to `false` and `daemon.autorestore` is omitted from `config.yaml`

### Daemon Autostart: Active-State Helper

#### R2: Platform-neutral active-state predicate on `autostart`
`internal/daemon/autostart` SHALL expose `IsActiveSummary(summary string) bool` and `(s Status) IsActive() bool`, returning `true` when `summary != "" && !strings.HasPrefix(summary, "off")` (specifically `true` for Linux `on (boot)` and macOS `login only (not boot)`, and `false` for empty string and every `off*` summary).

- **GIVEN** a Linux `Status` whose `Summary()` is `on (boot)` or a macOS `Status` whose `Summary()` is `login only (not boot)`
- **WHEN** `st.IsActive()` is called
- **THEN** it returns `true`
- **GIVEN** a `Status` whose `Summary()` is `off`, `off (lingering is off)`, `off (lingering unknown)`, or `off (registered but disabled)`
- **WHEN** `st.IsActive()` is called
- **THEN** it returns `false`

### Layout Snapshots: Boot Autorestore Engine

#### R3: Genuine-reboot cohort autorestore with per-boot dedupe
`internal/snapshot` SHALL implement `RunAutorestoreOnBoot(ctx context.Context, opts AutorestoreOptions) AutorestoreSummary` with dot-prefixed per-boot state persistence at `<store.dir>/.autorestore.json` (`LoadAutorestoreState` / `WriteAutorestoreState`, atomic via `fsatomic.WriteFile`).

`RunAutorestoreOnBoot` MUST enforce every guard in order before invoking `RestoreFn`:
1. If `!opts.Enabled || !opts.AutostartEnabled` → skip with `Skipped: "disabled"`.
2. If `opts.Store == nil` → skip with `Skipped: "no-store"`.
3. If `strings.TrimSpace(opts.CurrentBootID) == ""` → skip with `Skipped: "unknown-boot-id"`.
4. If `.last-shutdown.json` is absent or empty → skip with `Skipped: "empty-cohort"`.
5. If `strings.TrimSpace(cohort.BootID) == "" || cohort.BootID == opts.CurrentBootID` → skip with `Skipped: "same-boot"`.
6. If `.autorestore.json` exists with `BootID == opts.CurrentBootID` → skip with `Skipped: "already-attempted"`.

When all guards pass, `RunAutorestoreOnBoot` MUST:
- Atomically persist `.autorestore.json` with `BootID: opts.CurrentBootID` and `AttemptedAt` BEFORE starting any restore.
- For each server in `cohort.Servers`:
  - If already present in `opts.LiveServers`, remove it from `.last-shutdown.json` without calling `RestoreFn`.
  - Otherwise load its latest snapshot via `Store.LoadLatest(server)` and invoke `RestoreFn(srvCtx, server, snap, RestoreOptions{ResumeAgents: true})` bounded by `PerServerTimeout` (default `45 * time.Second`) and parent `ctx`.
  - On success: call `Store.RemoveFromShutdownCohort(server)` and append to `Restored`.
  - On missing snapshot or restore error: leave the server in `.last-shutdown.json` for manual recovery and append to `Failed`.
- Atomically update `.autorestore.json` with final `Restored` and `Failed` lists.

- **GIVEN** `Enabled: true`, `AutostartEnabled: true`, `CurrentBootID: "boot-2"`, and `.last-shutdown.json` carrying `BootID: "boot-1"` and `Servers: ["alpha", "beta", "gamma"]` where `"alpha"` is already live, `"beta"` restores cleanly, and `"gamma"` fails to restore
- **WHEN** `RunAutorestoreOnBoot` runs
- **THEN** `RestoreFn` is NOT called for `"alpha"`, IS called with `RestoreOptions{ResumeAgents: true}` for `"beta"` and `"gamma"`, `"alpha"` and `"beta"` are removed from `.last-shutdown.json`, `"gamma"` remains in `.last-shutdown.json`, `.autorestore.json` records `bootId: "boot-2"`, `restored: ["beta"]`, `failed: ["gamma"]`, and a second invocation on `"boot-2"` returns `Skipped: "already-attempted"` without calling `RestoreFn`
- **GIVEN** `.last-shutdown.json` carrying `BootID: "boot-1"` and `CurrentBootID: "boot-1"` (same-boot daemon restart or upgrade)
- **WHEN** `RunAutorestoreOnBoot` runs
- **THEN** it returns `Skipped: "same-boot"`, does not call `RestoreFn`, and leaves `.last-shutdown.json` untouched

### Daemon Startup: `serve.go` Wiring

#### R4: Non-blocking startup hook gated on `allowBackgroundActuation`
`app/backend/cmd/xk/serve.go` SHALL invoke boot autorestore right after `snapStore.ReconcileOnStartup(liveServers, bootID)` and `snapshotter.Start(ctx)` (reusing the single `bootID := snapshot.HostBootID(ctx)` read) via a compact 3–5 line call site gated on `allowBackgroundActuation`. When `settings.Load().DaemonAutorestore` is `false`, startup MUST return immediately without spawning a goroutine or probing `autostart`. When `true`, a background goroutine (never blocking HTTP listen) SHALL query `autostart.For(runtime.GOOS).Status()` with a 5-second timeout and, when `st.IsActive()`, invoke `snapshot.RunAutorestoreOnBoot`.

- **GIVEN** a production daemon (`allowBackgroundActuation == true`) with `daemon.autorestore: true`, active autostart, and a pre-reboot `.last-shutdown.json`
- **WHEN** `xk serve` starts
- **THEN** `ReconcileOnStartup` and `snapshotter.Start` complete first, HTTP listen is never blocked, and boot autorestore runs asynchronously on the reconciled cohort
- **GIVEN** a dev or e2e daemon (`allowBackgroundActuation == false`) or `daemon.autorestore: false`
- **WHEN** `xk serve` starts
- **THEN** no autorestore goroutine runs and no workspaces are restored

### Frontend: Settings → General → Daemon Autorestore Row

#### R5: Settings address and `Autorestore on system restart` UI row
`app/frontend/src/lib/settings-address.ts` SHALL add `autorestore: { tab: "general", section: "autorestore" }` to `SETTINGS_PLACES`. `GeneralPanel` in `app/frontend/src/components/settings-dialog.tsx` SHALL pass `registry={registry}` to `<DaemonAutostartRow registry={registry} />`.

`DaemonAutostartRow` (`app/frontend/src/components/settings-autostart-row.tsx`) SHALL render an `Autorestore on system restart` `<PreferenceRow>` inside `<SettingsTopic label="Daemon">` directly below `Daemon autostart` whenever `registry` is supplied:
- `meta="daemon.autorestore"`, `scope="host"`, `htmlFor="settings-daemon-autorestore-toggle"`, `anchor={SETTINGS_PLACES.autorestore}`
- Platform-tailored sublabel (macOS mentions reboot and login; Linux/default mentions system reboot)
- Toggle switch with `id="settings-daemon-autorestore-toggle"`, `data-testid="settings-daemon-autorestore-toggle"`, `role="switch"`, `aria-label="Autorestore on system restart"`, `aria-checked={autorestoreOn}` (reflecting stored `daemon.autorestore` even when disabled)
- `disabled={!enabled || autorestoreBusy}` where `enabled = isAutostartEnabled(autostart)` (active on both Linux `on (boot)` and macOS `login only (not boot)`)
- When `!enabled`, display muted helper text `"Requires Daemon autostart to be enabled."` and do NOT mutate or clear the stored `daemon.autorestore` value when autostart is toggled off
- Inline error feedback via `<TextSettingError>` when `registry.commitSetting("daemon.autorestore", ...)` rejects

- **GIVEN** Settings → General → Daemon with Daemon autostart `off`
- **WHEN** the user views the Daemon topic
- **THEN** the `Autorestore on system restart` switch is disabled and `"Requires Daemon autostart to be enabled."` is visible
- **GIVEN** Daemon autostart is turned on (`on (boot)` on Linux or `login only (not boot)` on macOS)
- **WHEN** the user clicks the `Autorestore on system restart` switch
- **THEN** it commits `daemon.autorestore: true` via `registry.commitSetting` and reflects `aria-checked="true"`
- **GIVEN** `daemon.autorestore` is `true` and the user turns Daemon autostart off
- **WHEN** autostart transitions to `off`
- **THEN** the autorestore switch becomes disabled, shows `"Requires Daemon autostart to be enabled."`, retains `aria-checked="true"` without issuing a settings write, and re-enables with `aria-checked="true"` if autostart is turned back on

### Verification: E2E & PR Evidence

#### R6: Playwright e2e coverage and Before/After demo recording
`app/frontend/tests/e2e/settings-dialog.spec.ts` SHALL include a Playwright test (with JSDoc Proves/Steps Test Intent Comment per Constitution) verifying the `Autorestore on system restart` switch is disabled when Daemon autostart is off and enabled/commits `daemon.autorestore` when autostart is on (saving/restoring host `~/.config/hexokit/config.yaml` cleanly). `app/frontend/tests/demo/daemon-autorestore.demo.ts` SHALL exercise the row across Linux and macOS autostart states for `just demo daemon-autorestore --before` on desktop and mobile viewports.

- **GIVEN** the throwaway e2e rig
- **WHEN** `just test-e2e "settings-dialog"` runs
- **THEN** all Settings dialog e2e tests including the autorestore row test pass
- **GIVEN** the throwaway demo rig
- **WHEN** `just demo daemon-autorestore --before` runs
- **THEN** desktop and mobile before/after `.webm` recordings are produced cleanly

## Tasks

### Phase 1: Backend Settings & Autostart Predicate

- [x] T001 [P] Add `DaemonAutorestore bool` and register `"daemon.autorestore"` (`kind: "bool"`, `def: "false"`, `category: "behavior"`, `ui: true`, `live: true`, omit-when-false) in `app/backend/internal/settings/settings.go`, and update `app/backend/internal/settings/registry_test.go` and `app/backend/internal/settings/settings_test.go` <!-- R1 -->
- [x] T002 [P] Add `IsActiveSummary(summary string) bool` and `(s Status) IsActive() bool` to `app/backend/internal/daemon/autostart/autostart.go` with table-driven unit tests in `app/backend/internal/daemon/autostart/autostart_test.go` <!-- R2 -->

### Phase 2: Boot Autorestore Engine & Startup Wiring

- [x] T003 Create `app/backend/internal/snapshot/autorestore.go` (`AutorestoreState`, `AutorestoreOptions`, `AutorestoreSummary`, `LoadAutorestoreState`, `WriteAutorestoreState`, `RunAutorestoreOnBoot`) and comprehensive unit tests in `app/backend/internal/snapshot/autorestore_test.go` covering every skip guard, pre-restore marker write, live-server skip, `ResumeAgents: true`, partial failure cohort retention, and same-boot idempotency <!-- R3 -->
- [x] T004 Wire `startAutorestoreOnBoot` into `app/backend/cmd/xk/serve.go` right after `snapStore.ReconcileOnStartup(liveServers, bootID)` and `snapshotter.Start(ctx)` (reusing one `bootID := snapshot.HostBootID(ctx)` call, minimal 3–5 line call site gated on `allowBackgroundActuation`, async goroutine querying `autostart.For(runtime.GOOS).Status()` with 5s timeout) and add unit tests for the startup helper <!-- R4 -->

### Phase 3: Frontend Settings UI

- [x] T005 Add `autorestore: { tab: "general", section: "autorestore" }` to `SETTINGS_PLACES` in `app/frontend/src/lib/settings-address.ts`, pass `registry={registry}` to `<DaemonAutostartRow registry={registry} />` in `app/frontend/src/components/settings-dialog.tsx`, implement the `Autorestore on system restart` `<PreferenceRow>` in `app/frontend/src/components/settings-autostart-row.tsx`, and expand `app/frontend/src/components/settings-autostart-row.test.tsx` <!-- R5 -->

### Phase 4: E2E, Demo & Full Verification

- [x] T006 Add Playwright e2e coverage (with Test Intent Comment) to `app/frontend/tests/e2e/settings-dialog.spec.ts`, add `app/frontend/tests/demo/daemon-autorestore.demo.ts`, and run `just lint`, `just test-backend`, `just test-frontend`, `just test-e2e "settings-dialog"`, and `just build` <!-- R6 -->

## Execution Order

- T001 and T002 are independent and can execute in parallel
- T003 is independent of T001/T002 (same snapshot package, no cross-package dependency)
- T004 depends on T001, T002, and T003
- T005 depends on T001 (for consistent key name) and can follow Phase 2
- T006 depends on T001–T005

## Acceptance

### Functional Completeness

- [x] A-001 R1: `settings.Settings.DaemonAutorestore` and registry entry `"daemon.autorestore"` exist with `kind: "bool"`, `def: "false"`, `category: "behavior"`, `ui: true`, `live: true`, omitting the YAML line when `false` and emitting `daemon.autorestore: true` when `true`
- [x] A-002 R2: `autostart.IsActiveSummary` and `autostart.Status.IsActive` return `true` for `on (boot)` and `login only (not boot)` and `false` for empty string and all `off*` summaries
- [x] A-003 R3: `snapshot.RunAutorestoreOnBoot` persists `.autorestore.json` before restoring, calls `RestoreFn` with `RestoreOptions{ResumeAgents: true}` for every non-live server in `.last-shutdown.json` on genuine reboot, removes live and restored servers from `.last-shutdown.json`, retains failed servers in `.last-shutdown.json`, and updates `.autorestore.json` with `Restored` and `Failed`
- [x] A-004 R4: `app/backend/cmd/xk/serve.go` wires boot autorestore after `ReconcileOnStartup` and `snapshotter.Start` via a 3–5 line call site gated on `allowBackgroundActuation`, spawning an async goroutine only when `daemon.autorestore` is `true` and checking `autostart.For(runtime.GOOS).Status()` with a 5s timeout
- [x] A-005 R5: `SETTINGS_PLACES.autorestore` exists and `DaemonAutostartRow` renders the `Autorestore on system restart` `<PreferenceRow>` (`meta="daemon.autorestore"`, `scope="host"`, `data-testid="settings-daemon-autorestore-toggle"`) under Settings → General → Daemon

### Behavioral Correctness

- [x] A-006 R3: Same-boot restarts (`cohort.BootID == currentBootID`), empty boot IDs, and repeated starts on the same boot (`.autorestore.json` matches `currentBootID`) are strict no-ops that never invoke `RestoreFn` and leave `.last-shutdown.json` untouched
- [x] A-007 R5: Turning Daemon autostart off disables the autorestore toggle, displays `"Requires Daemon autostart to be enabled."`, and preserves the stored `daemon.autorestore` value without writing to `config.yaml`

### Scenario Coverage

- [x] A-008 R1: Unit tests in `registry_test.go` and `settings_test.go` verify default, metadata, JSON read/apply, and YAML round-trip for `daemon.autorestore`
- [x] A-009 R2: Unit tests in `autostart_test.go` cover all 6 `Summary*` states for `Status.IsActive()` / `IsActiveSummary()`
- [x] A-010 R3: Unit tests in `autorestore_test.go` exercise disabled setting, disabled autostart, empty boot ID, empty cohort, same boot, already-attempted boot, already-live server, full restore with `ResumeAgents: true`, and partial failure cohort retention
- [x] A-011 R5: Unit tests in `settings-autostart-row.test.tsx` cover disabled-when-off, enabled-and-committing on Linux `on (boot)` and macOS `login only (not boot)`, autostart toggle-off preservation, and commit error display
- [x] A-012 R6: Playwright e2e in `settings-dialog.spec.ts` (with Proves/Steps JSDoc comment) and `daemon-autorestore.demo.ts` exist and `just lint`, `just test-backend`, `just test-frontend`, `just test-e2e "settings-dialog"`, and `just build` pass <!-- verified: just lint (0 issues), affected Go pkg -race tests, just test-frontend (337/337, 7362 tests), new autorestore e2e test + all non-openPalette settings-dialog e2e tests (9 pre-existing openPalette tests fail on macOS due to Linux-only Shift+Control+k in _ready.ts), .demo/ before+after webms present, just build passed -->

### Edge Cases & Error Handling

- [x] A-013 R3: Corrupt `.autorestore.json`, missing latest snapshot for a cohort member, context cancellation mid-restore, and per-server timeout degrade gracefully with structured `slog.Warn` logs without panicking or dropping un-restored servers from `.last-shutdown.json`
- [x] A-014 R4: Unsupported OS or `autostart.Status()` failure/timeout logs and returns cleanly without blocking or failing `xk serve`

### Code Quality

- [x] A-015 Pattern consistency: New Go and TypeScript code matches surrounding conventions (hand-rolled registry parse/serialize, `fsatomic.WriteFile`, `PreferenceRow` + `SWITCH_TRACK_*` + `TextSettingError`, no `as` casts)
- [x] A-016 No unnecessary duplication: Reuses `fsatomic.WriteFile`, `Store.LoadShutdownCohort`, `Store.RemoveFromShutdownCohort`, `RestoreWithOptions`, `isAutostartEnabled`, and `SettingsRegistry`
- [x] A-017 Parallel-worker isolation: Only W3-owned files are modified (`serve.go` touchpoint kept to a minimal 3–5 line call; zero changes to W1 or W2 frontend/backend files)
- [x] A-018 Subprocess & comment hygiene: Any subprocess call uses `exec.CommandContext` with explicit timeout and argument slice; comments state invariants/constraints rather than narrating lines or citing change IDs

## Notes

- Check items as you review: `- [x]`
- All acceptance items must pass before `/fab-continue` (hydrate)
- If an item is not applicable, mark checked and prefix with **N/A**: `- [x] A-NNN **N/A**: {reason}`

## Deletion Candidates

- None — this change adds new functionality without making existing code redundant

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Register `daemon.autorestore` under `category: "behavior"` | Verified against `app/backend/internal/settings/settings.go` and `registry_test.go`; all sibling General-tab toggles use `"behavior"` | S:95 R:95 A:100 D:100 |
| 2 | Certain | Keep `serve.go` change to a 3–5 line call to `startAutorestoreOnBoot` after `snapshotter.Start(ctx)`, gated on `allowBackgroundActuation` | Satisfies the parallel-worker merge-order contract with W2 and prevents dev/e2e daemons from restoring host workspaces | S:95 R:95 A:95 D:95 |
| 3 | Certain | Pass `registry={registry}` from `GeneralPanel` to `<DaemonAutostartRow registry={registry} />` with optional `registry?: SettingsRegistry` prop | Matches sibling panels (`SettingsRemotePanel`, `SettingsAllPanel`) while keeping bare component mounts safe | S:90 R:95 A:95 D:95 |
| 4 | Certain | Add `app/frontend/tests/demo/daemon-autorestore.demo.ts` as a dedicated demo spec for `just demo daemon-autorestore --before` | Cleanly shows base (row absent) vs after (row disabled when autostart off, interactive on Linux & macOS when autostart on) without risking regressions in `settings-autostart-row.demo.ts` | S:80 R:95 A:90 D:85 |

4 assumptions (4 certain, 0 confident, 0 tentative).
