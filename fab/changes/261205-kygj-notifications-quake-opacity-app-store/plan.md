# Plan: Notifications and Quake Terminal Opacity Move to the Desktop App's Store

**Change**: 261205-kygj-notifications-quake-opacity-app-store
**Intake**: `intake.md`

## Requirements

### Desktop shell: app preferences and mixed versions

#### R1: Durable, validated app preferences

The desktop preference store MUST persist `viewer.shellNotifications` as a boolean and `viewer.quakeOpacity` as a finite number clamped to 0.5–1.0. It MUST validate loads, writes and seeds, respect explicit false, and retain schema version 1 and the registered-origin IPC gate.

- **GIVEN** two registered hosts with different cached settings
- **WHEN** they seed the app's preferences
- **THEN** the first valid value for each absent key wins, including a stored false, and persists across launch.

#### R2: Dedicated broadcast and capability

Changes to the two new keys MUST be announced through `prefs:viewer-changed` and `prefs.onViewerChange`. Existing broadcasts are sent for the keys that already used them. The new keys MUST enter `prefs:set` and `prefs:seed` only after the dedicated subscription returns a callable disposer.

- **GIVEN** an older page on the current desktop app
- **WHEN** only the new keys are changed or seeded
- **THEN** the older page receives no `prefs:changed` event from those changes.
- **GIVEN** a current page whose app lacks the subscription or cannot register it
- **WHEN** Settings loads and the user edits either preference
- **THEN** the rows and values follow localStorage, and the old font/sidebar seed batch remains valid.

#### R3: Initial values and live updates

A capable page MUST use the two confirmed app values and echo them into the existing local keys, using localStorage for first paint and as a source for set-if-absent seeding. Only a stored notification value of `"on"` and a parseable stored opacity may seed.

- **GIVEN** an origin with an opacity under the retired key and notifications enabled locally
- **WHEN** it loads with those app keys absent
- **THEN** both values seed the app and future snapshots update the existing cache keys.
- **GIVEN** localStorage is unavailable
- **WHEN** the app confirms a value
- **THEN** the renderer still uses the confirmed value.

### Settings and viewer UI: presentation and behavior

#### R4: App-wide notifications

The Notifications row, palette status and shell notification delivery gate MUST follow the app preference on capable pages. Enabling MUST await the app's acknowledgement and report a refusal. The row MUST show app scope, `viewer.shellNotifications`, and “OS notifications from this app” in app mode.

- **GIVEN** notifications are off on two current host views
- **WHEN** one view enables notifications successfully
- **THEN** both views show Enabled and can deliver shell notifications from their own host.

#### R5: App-wide quake opacity

The slider and open quake drawer MUST follow app opacity on capable pages. Slider writes MUST retain the latest visible step while prior writes settle. The row MUST show app scope and `viewer.quakeOpacity` in app mode.

- **GIVEN** two current host views
- **WHEN** one view changes opacity, including rapid consecutive slider steps
- **THEN** its displayed value advances without flicker and the other host's slider and drawer use the confirmed value.

#### R6: Sidebar dismissal

A current page MUST keep a transient sidebar dismissal until the shared sidebar-open value changes or the user opens it explicitly in that view.

- **GIVEN** a narrow window with a dismissed drawer
- **WHEN** either preference changes, or another app preference is broadcast with the same sidebar-open value
- **THEN** the drawer stays dismissed.

#### R7: Workflow verification

Playwright MUST exercise two registered host origins and both mixed-version pairings. Before and after shell recordings MUST show the two Settings values on both hosts and show the quake drawer.

- **GIVEN** comparable two-host rigs at base and current builds
- **WHEN** opacity and notification opt-in are changed on host A
- **THEN** evidence shows distinct settings on host B at base and shared settings on the current build.

### Non-Goals

- Plain-browser Web Push and local quake opacity keep their current behavior.
- Keybindings, macros, quake geometry, theme and zoom retain their current storage and scope.
- The existing notification enable and test actions are sufficient.
- Hydrate owns the memory updates. The design study remains a point-in-time record.

## Tasks

### Phase 2: Core Implementation

- [x] T001 Add the validated desktop keys and changed-key routing metadata in `app/desktop/src/prefs.ts`, with coverage in `app/desktop/src/prefs.test.ts`. <!-- R1 -->
- [x] T002 Wire the dedicated event in `app/desktop/src/main.ts` and `app/desktop/src/preload.ts`, and add a registration helper in `app/frontend/src/lib/shell.ts`. <!-- R2 -->
- [x] T003 Add capability-gated parsing, seeding, caching and live state in `app/frontend/src/lib/viewer-prefs.ts`, `app/frontend/src/lib/viewer-prefs-cache.ts`, `app/frontend/src/lib/viewer-prefs-store.ts` and `app/frontend/src/lib/viewer-prefs-store.test.tsx`. <!-- R3 -->
- [x] T004 Connect the live notification preference in `app/frontend/src/lib/shell-notifications.ts`, `app/frontend/src/hooks/use-push-subscription.ts`, `app/frontend/src/components/settings-dialog.tsx` and their colocated tests. <!-- R4 --> <!-- rework (cycle 1): on the localStorage fallback path the enabled state is per-hook state read once on mount (use-push-subscription.ts:38) — publish same-view changes to every consumer and follow the key's storage events across windows -->
- [x] T005 Connect the slider and drawer through `app/frontend/src/lib/quake-terminal.ts` and `app/frontend/src/components/settings-dialog.tsx`, with quake hook and Settings test coverage. <!-- R5 -->
- [x] T006 Tie drawer dismissal to sidebar-open changes in `app/frontend/src/contexts/chrome-context.tsx` and `app/frontend/src/lib/viewer-prefs-store.ts`, with coverage in `app/frontend/src/contexts/chrome-context.test.tsx`. <!-- R6 -->

### Phase 3: Integration & Edge Cases

- [x] T007 Exercise the two-host workflow in `app/desktop/tests/e2e/viewer-prefs.spec.ts` and record it through `app/desktop/tests/demo/notifications-quake-across-hosts.demo.ts`. Run the mixed-version probes and record all verification results. <!-- R7 -->

## Acceptance

### Functional Completeness

- [x] A-001 R1: Both preferences survive relaunch, are validated at the store boundary, and seed only absent keys. <!-- Review: Desktop unit tests cover load, set and seed validation. The two-origin Electron migration test passed after relaunch. -->
- [x] A-002 R2: Writes and seeds affecting only the added keys use the dedicated event, and only subscribing pages use the added keys in IPC. <!-- Review: The base page recorded three dedicated events and zero legacy events for a seed and two writes. The failed-registration probes kept the original seed shape. -->
- [x] A-003 R3: Confirmed app state and local migration caches agree after every snapshot containing the new values. <!-- Review: Renderer tests verify confirmed values in both cache keys, removal of the retired key and confirmation with storage blocked. -->
- [x] A-004 R4: Desktop notification opt-in, live Settings and palette status, and the delivery gate share the same preference. <!-- Re-review: On the a902fced desktop app and the current app, enabling in Settings updated the palette in the same view and an already-open Settings window for the same origin. Both windows showed “Enabled on this device”. The notification-hook and delivery-gate tests passed. See .fab-dispatch/kygj/rereview-old-app.log and rereview-current-app.log. -->
- [x] A-005 R5: The live slider and quake drawer share an app-wide opacity on capable clients. <!-- Review: The current Electron app showed the same saved opacity on the other host’s slider and quake glass. -->
- [x] A-006 R6: Sidebar dismissals survive broadcasts whose sidebar-open preference is unchanged. <!-- Review: A dismissed drawer survived a legacy strip update and both dedicated preference updates in a live two-host probe. -->
- [x] A-007 R7: The two-host workflow and mixed versions have Playwright results, and comparable shell recordings are listed. <!-- Review: Both mixed-version pairings ran against a902fced. The Linux shell recordings show host B at 95% with notifications off before and 50% with notifications enabled after. -->

### Behavioral Correctness

- [x] A-008 R2: Older desktop apps receive the original seed shape. Older pages receive no legacy broadcast from new-key-only writes or seeds. <!-- Review: The current page on the base app seeded all three original keys. The base page on the current app recorded only the dedicated events and kept its local values. -->
- [x] A-009 R4: The current capable shell shows the app-scoped Notifications row and host-specific fallback and browser rows retain their existing copy and scope. <!-- Review: Settings tests and the Electron probes verified the scope and copy on capable, fallback and browser surfaces. -->
- [x] A-010 R5: Settings identifies the correct store in each environment, and earlier acknowledgements do not rewind rapid slider edits. <!-- Review: The renderer test held two slider writes open and delivered their confirmations separately. The newer step stayed visible. -->
- [x] A-011 R6: A real shared sidebar-open change supersedes the dismissal. <!-- Review: Escape kept the persisted value true. Closing and reopening with the other host’s manual toggle reopened the dismissed drawer. -->

### Scenario Coverage

- [x] A-012 R3: Tests cover retired-key seeding, absent local defaults, explicit false, and an app snapshot with localStorage unavailable. <!-- Review: All seven viewer-store tests passed, including the retired key, explicit false, absent values and unavailable storage. -->
- [x] A-013 R7: Playwright covers cross-host changes, migration conflicts, relaunch and narrow-window dismissal. The recordings show Settings state under Xvfb. <!-- Review: All three viewer-prefs Electron workflows passed. Sampled frames from both Xvfb recordings show host B’s Settings and open quake drawer. -->

### Edge Cases & Error Handling

- [x] A-014 R2: Missing, throwing and non-disposing subscriptions all retain local behavior without showing values from the incapable app. <!-- Re-review: Real Electron probes passed with the subscription missing, throwing, or returning undefined. The fallback retained local notification and opacity values, and the old app persisted all three font/sidebar seed keys. -->
- [x] A-015 R4: A rejected enable leaves the row disabled and reports the failure, with existing browser push behavior intact. <!-- Re-review: The refusal and error-toast test passed. The browser hook and Web Push tests passed for permission, subscription and delivery, and the Chromium Settings row check passed. -->

### Code Quality

- [x] A-016: The store, bridge, cache and Settings code follow neighboring patterns and reuse existing utilities. <!-- Re-review: The fallback and the existing enum hook share one keyed subscription helper. The enum tests passed for stored values, same-view subscribers and remounts. -->
- [x] A-017: Type guards validate bridge data and named constants keep opacity bounds explicit. <!-- Review: Reviewed the main and renderer validators, finite-number checks and named opacity bounds. The frontend type check passed. -->
- [x] A-018: Changes use focused functions, persistent-before-ack writes and subscription-driven state. <!-- Review: Main saves before broadcasting and acknowledging. Callers subscribe through the existing viewer store. -->
- [x] A-019: Tests cover new behavior in the existing suites and the shell recording uses the throwaway rig. <!-- Re-review: All 213 affected frontend tests, the type check and both Chromium Settings checks passed. The two mixed-version pairings, failed registration and the capable-app probes passed in Electron. The initial review verified the two shell recordings. -->

### Security

- [x] A-020 R1: The registered-origin IPC gate remains in place, and unknown keys, invalid values, and `view.zoomLevel` are rejected by the appropriate prefs endpoints. <!-- Review: Reviewed the sender gate on get, set and seed, the receive-only preload subscription and the closed validator table. The desktop tests cover unknown keys, invalid values and zoom rejection. -->

## Notes

- The dedicated event carries the persisted preferences snapshot. Legacy writes may carry the full snapshot on their existing event, which older pages parse using their existing three viewer keys.
- A confirmed change to `sidebarOpen` supersedes a dismissal. Other preference updates leave it in effect.
- After the app snapshot and any seed settle, absent app values use defaults. A localStorage write by an older same-origin page cannot override them.
- Both mixed-version Playwright probes passed. The base page on the current app kept its local values and dismissed drawer while a seed and two writes produced only dedicated events. The current page on the base app seeded the original font and sidebar keys while both new controls used localStorage. The probes and logs are in `.fab-dispatch/kygj/`.
- `just lint`, `just check`, and `just build` passed. `just test-desktop-unit` passed all 380 tests.
- `just test-desktop-e2e viewer-prefs` passed all three workflow tests. The full `just test-desktop-e2e` run passed 39 tests on the first attempt and five on retry, with zero final failures. Both runs used the local `libXtst.so.6` via `LD_LIBRARY_PATH`.
- A clean final run of `VITEST_MAX_WORKERS=3 just test-frontend` passed all 6,809 tests in 302 files. An earlier run that overlapped a source edit hit the new notification-default assertion and the existing layout-drop timeout. Both passed on the clean run.
- The focused frontend run passed all 190 tests across the viewer store, notification hook and delivery, Chrome, Settings, and quake opacity. The command and log are in `.fab-dispatch/kygj/test-frontend-focused.just` and `.fab-dispatch/kygj/frontend-focused.log`.
- The `just test` smoke run stopped in its backend phase. Failures were `TestStateWS_SubscribeAckNotStaleUnderPollInterleave`, `TestTerminals_IsoSharedSessionSurvivesFirstClientDeath`, `TestMCPEndToEnd`, and `TestTabNewCommandRunsArgvVerbatim`. A focused backend rerun passed the state-socket test and reproduced the terminal-client failure. The backend source matches the base. The smoke runner skipped its frontend and browser phases.
- `RK_E2E_WORKERS=2 just test-e2e settings-dialog.spec.ts quake-terminal.spec.ts` produced 60 passes, two passes on retry, and five failures. A single-rig rerun with `--last-failed --timeout=20000` passed all five, including the browser opacity persistence check. Browser coverage also includes the existing localStorage and Web Push unit tests.
- `just demo notifications-quake-across-hosts --before a902fced` passed for both recordings. The retry used three VP9 encoder threads and a faster realtime setting after FFmpeg timed out during finalization on the first attempt. The recordings show both hosts’ Settings rows and the quake glass on Host B. Xvfb has no OS notification daemon, so the recordings have no notification popup. The frontend tests verified the renderer delivery gate with a stubbed Notification constructor.
- The Linux desktop shell **Before** recording is `.demo/notifications-quake-across-hosts-before-shell.webm`. Host B kept its default 95% opacity and showed “Not enabled”.
- The Linux desktop shell **After** recording is `.demo/notifications-quake-across-hosts-after-shell.webm`. Host B picked up Host A's 50% opacity and enabled status, with both rows marked app-wide.

```sh
gh pr edit --attach .demo/notifications-quake-across-hosts-before-shell.webm --attach .demo/notifications-quake-across-hosts-after-shell.webm
```

### Apply rework, cycle 1

- The shell fallback now shares the keyed subscription used by `useLocalStorageEnum`. Subscribers reread the persisted notification flag after a write in their own view or a storage event from another same-origin window. This keeps the Settings row, palette and delivery gate aligned with localStorage.
- Both regression tests reproduced the stale state before the fix. `just check` passed, and `just test-desktop-e2e viewer-prefs` passed all three workflows.
- `VITEST_MAX_WORKERS=3 just test-frontend` passed all 6,810 tests across 302 files on retry. The first run's only failure was the Agents panel's non-numeric draft test. All 33 tests in that file passed in isolation.
- Both of the reviewer's Playwright probes passed against the base desktop app at `a902fced` and against the current app. They verified the Settings-to-palette update in one view and the live Settings update in a second same-origin window. The rig used `RK_E2E_SLOTS=3` while the default slots were occupied.
- The existing recordings still show the cross-host behavior exercised by the demo.

## Deletion Candidates

None — this change adds new functionality without making existing code redundant.

## Deferred Findings

- should-fix — `docs/memory/run-kit/ui/routes-and-shell.md:317` — Include Sidebar visibility in hydrate. It still says the next viewer preference broadcast clears a dismissal. The verified behavior waits for a changed sidebar-open value or an explicit reopen in that view.
- scope — `app/frontend/src/lib/local-storage-subscription.ts:17` — A bulk localStorage.clear() in another same-origin window sends a storage event with a null key. On the base app, the observing window kept showing Enabled after its opt-in key disappeared. Individual notification-key writes and removals refreshed correctly. Handling bulk clears would extend the fallback beyond the Settings workflow.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Confident | Use `prefs.onViewerChange` with a persisted prefs snapshot in the existing viewer store. | A full snapshot uses the existing parser and preserves ordering when a broadcast precedes the get response. | S:70 R:85 A:85 D:65 |
| 2 | Certain | Use the existing optimistic projection for each absolute opacity step. | The slider has eleven positions, and existing edit ordering handles in-flight writes. | S:80 R:85 A:85 D:80 |
| 3 | Confident | Show “Could not save the notification preference” on app refusal. | The app can refuse a write for more than one reason. | S:55 R:95 A:85 D:55 |

3 assumptions (1 certain, 2 confident, 0 tentative).
