# Plan: Per-viewer preferences follow the user across hosts in the desktop app

**Change**: 261204-sfqw-viewer-prefs-follow-across-hosts
**Intake**: [intake.md](intake.md)

## Requirements

### Desktop shell: App preferences

#### R1: Validated app-wide storage

The shell MUST store terminal font size and sidebar open and width in the additive version-1 `viewer` block; the block MUST NOT accept a shortcuts key in this change (unknown keys are rejected on write and dropped on read). Main MUST validate and project each value on load and on every set or seed, enforce the intake's font and sidebar bounds, persist atomically before broadcast, and seed only absent keys. The existing sender gate applies to registered hosts, and zoom writes remain main-only.

- **GIVEN** two hosts offer different legacy values for an absent preference
- **WHEN** they both seed it
- **THEN** the first valid value wins, explicit font `null` also blocks seeding, and only a changed seed broadcasts

### SPA: Viewer controls

#### R2: Bridge capability and live synchronization

The SPA MUST detect viewer support from the bridge payload, render cached values on first paint, seed valid legacy values, then apply and cache app-wide values on get and broadcast. Browser and older-shell views MUST retain localStorage behavior.

- **GIVEN** one host has cached a 15px font and the app has an explicit reset
- **WHEN** the app preferences arrive
- **THEN** the view uses the device default, removes the cached font, and offers no font seed

#### R3: Font and sidebar controls

Font steps and resets MUST persist app-wide and remain stable when stepped rapidly. Sidebar width MUST persist on drag end. In the desktop app, only the sidebar button, configured chord, and palette Toggle or Focus action MUST save sidebar open state. Navigation closes and drawer dismissals MUST affect only the current view in that mode. All browser sidebar updates MUST retain their existing persistence behavior.

- **GIVEN** a desktop view with the sidebar open
- **WHEN** narrow navigation dismisses the drawer and a later manual toggle is made
- **THEN** the dismissal stays local and the manual choice is saved app-wide

#### R5: Settings scope

Appearance MUST show terminal font size under This app when viewer prefs are supported and under This device otherwise. The This app group MUST accommodate strip controls, viewer controls, or both. The Shortcuts tab (panel, footer storage hint, missing-preset badge) MUST be unchanged from the base branch.

- **GIVEN** the desktop app supports viewer prefs
- **WHEN** the user opens Settings → Appearance
- **THEN** terminal font size sits under This app, and the Shortcuts tab reads exactly as on the base branch

### Project: Governance and evidence

#### R6: Constitution amendment

Principle IV MUST name `<userData>/prefs.json` as the desktop viewer store and localStorage as the browser viewer store, with governance version 2.5.0 and amendment date 2026-12-05.

- **GIVEN** the existing storage layering rule
- **WHEN** a maintainer reads the amended principle
- **THEN** they can find the storage location for both environments

#### R7: Workflow verification

Playwright MUST verify cross-host font, sidebar width, migration, and relaunch persistence against the throwaway desktop rig. The shell demo MUST show the font and sidebar workflow before and after using `261204-ctk1-app-wide-desktop-zoom` as the Before ref, with results and limitations recorded for the sequencer.

- **GIVEN** two desktop hosts on distinct origins
- **WHEN** the user changes font size and sidebar width on the first host and switches
- **THEN** the Before recording shows the second host's original values and After shows the shared values

### Deprecated Requirements

#### R4: Atomic shortcuts (removed from this change — user decision, 2026-12-05)

Keybindings and macros do not become app-wide in this change. After three automatic rework rounds and one extra user-approved round, every remaining review finding was in the combined shortcut store, and the user chose to split: font and sidebar ship here, keybindings and macros move to a follow-up change with a fresh design. In this change the shortcut and macro code paths (`app/frontend/src/hooks/use-keybindings.ts`, `hooks/use-macros.ts`, `lib/keybindings.ts`, `lib/macros.ts`, `components/settings-shortcuts-panel.tsx` and their tests) MUST be identical to the base branch `261204-ctk1-app-wide-desktop-zoom`, `app/frontend/src/lib/shortcuts-store.ts` MUST NOT exist, and no shortcut value may be stored in, seeded into, validated for, or broadcast from `prefs.json`.

### Non-Goals

- Theme, zoom, compose strip, entity state, keybindings, macros, and other viewer keys are outside the scope. The browser keeps origin-local preferences.

## Tasks

### Phase 2: Core Implementation

- [x] T001 Implement and unit-test the schema, validators, and seed in `app/desktop/src/prefs.ts` and `app/desktop/src/prefs.test.ts`, and wire `app/desktop/src/main.ts` and `app/desktop/src/preload.ts`. <!-- R1 --> <!-- rework (scope split): remove the shortcuts key, its validators, limits and seed handling from prefs.ts / prefs.test.ts / main.ts / preload.ts; font and sidebar keys stay -->
- [x] T002 Implement the parser, typed bridge helpers, and broadcast-backed store with tests in `app/frontend/src/lib/viewer-prefs.ts`, `app/frontend/src/lib/shell.ts`, `app/frontend/src/lib/shell.test.ts`, `app/frontend/src/lib/viewer-prefs-cache.ts`, and `app/frontend/src/lib/viewer-prefs-store.ts`. <!-- R2 --> <!-- rework: edits and shortcut writes must not race the first prefs:get — compose against the loaded snapshot (viewer-prefs-store.ts:91) and keep the immediate localStorage write on browser/older shells (viewer-prefs-store.ts:134) --> <!-- rework (scope split): remove shortcuts from the parser, bridge helpers, cache and store (viewer-prefs.ts, shell.ts, viewer-prefs-cache.ts, viewer-prefs-store.ts and tests); font and sidebar stay -->
- [x] T003 Wire and test font and sidebar persistence in `app/frontend/src/contexts/chrome-context.tsx`, `app/frontend/src/contexts/chrome-context.test.tsx`, `app/frontend/src/app.tsx`, `app/frontend/src/components/sidebar/index.tsx`, `app/frontend/src/components/board/board-page.tsx`, `app/frontend/src/components/shell/shell.tsx`, `app/frontend/src/components/shell/shell.test.tsx`, `app/frontend/src/components/terminal-client.tsx` and its colocated test, and the existing palette handlers in `app/frontend/src/hooks/use-global-palette-actions.ts`. <!-- R3 -->
- [x] T004 Wire and test the combined shortcut store in `app/frontend/src/lib/shortcuts-store.ts`, `app/frontend/src/lib/keybindings.ts`, `app/frontend/src/lib/macros.ts`, `app/frontend/src/hooks/use-keybindings.ts`, `app/frontend/src/hooks/use-macros.ts`, and `app/frontend/src/hooks/use-keybindings.test.ts`. <!-- R4 --> <!-- rework: a refused macro create must not return a usable action id or disturb existing bindings (use-macros.ts:24); shortcut edits must not drop unrelated saved macros before the first snapshot loads --> <!-- rework: addMacro must keep its synchronous string return (use-macros.ts:9 now returns string | null | Promise — TS2322 for callers); removeMacro must not be silently dropped while another macro create is pending (use-macros.ts:29) — queue it and apply to the current shortcuts when the pending save settles --> <!-- rework (cycle 3, revised R4): replace the confirmed-value edit queue with the working-copy model R4a–R4e; synchronous results come from the working copy --> <!-- rework (manual round 4, revised R4d/R4f): drop operation replay — mutations before the first snapshot are no-ops reported not accepted --> <!-- rework (scope split, R4 removed): delete app/frontend/src/lib/shortcuts-store.ts and restore use-keybindings.ts, use-keybindings.test.ts, use-macros.ts, use-macros.test.ts, lib/keybindings.ts and lib/macros.ts to the base branch content -->

### Phase 3: Integration & Edge Cases

- [x] T005 Update Settings scope and copy in `app/frontend/src/components/settings-dialog.tsx`, `app/frontend/src/components/settings-strip-prefs.tsx`, and `app/frontend/src/components/settings-shortcuts-panel.tsx` with their colocated tests. <!-- R5 --> <!-- rework: Settings must not arm chord capture for a macro main refused (settings-shortcuts-panel.tsx:514) --> <!-- rework: Settings needs its own way to wait for main to accept a macro before arming chord capture, without changing addMacro's return type --> <!-- rework (cycle 3, revised R4): Settings keeps using the confirmation channel (R4e) to decide whether to capture a chord --> <!-- rework (manual round 4, revised R4d/R4f): Shortcuts editing controls unavailable until the first snapshot loads; chord capture tracks the armed macro and cancels on refusal, removal or replacement (settings-shortcuts-panel.tsx:330, :933) --> <!-- rework (scope split): restore settings-shortcuts-panel.tsx and its test to the base branch content; keep the terminal font row under This app -->
- [x] T006 Add and run `app/desktop/tests/e2e/viewer-prefs.spec.ts` with `app/desktop/tests/e2e/_viewer-prefs.ts` and record `app/desktop/tests/demo/viewer-prefs-across-hosts.demo.ts` with the stacked base. <!-- R7 --> <!-- rework: "the first legacy values win and survive relaunch" fails under --repeat-each=2 and in the combined run — fixture window has no explicit name so its id is mis-parsed (viewer-prefs.spec.ts:31, _viewer-prefs.ts:52) --> <!-- rework (scope split): drop the shortcut/macro workflow from the desktop e2e spec and helpers; re-record the shell demo against the final code -->

### Phase 4: Polish

- [x] T007 Amend Principle IV and governance in `fab/project/constitution.md`. <!-- R6 -->

## Acceptance

### Functional Completeness

- [x] A-001 R1: The version-1 file round-trips valid values, retains strip and zoom, and distinguishes absent font from reset. <!-- Scope-split review. Desktop file tests round-tripped strip, zoom and all three viewer keys. A saved null font survived reload and blocked a later font seed. -->
- [x] A-002 R2: Cached first paint, app-authoritative get and broadcasts, legacy seed and browser fallback work through the optional bridge. <!-- Scope-split review. ChromeProvider rendered the 17px cache, applied the saved reset, removed the cached font and displayed a later 21px broadcast. Repeated Electron runs verified first-host seeding and relaunch. -->
- [x] A-003 R3: Font and sidebar values follow hosts and sidebar drag writes only on release. <!-- Review: The warm-host Electron workflow checked xterm size and the resized sidebar. ChromeProvider tests observed no write during the drag and a single write on release. -->
- [x] A-004 R4 (removed): Keybinding and macro code paths are identical to the base branch, `shortcuts-store.ts` does not exist, and `prefs.json` neither stores, seeds, validates nor broadcasts any shortcut value. <!-- Scope-split review. The combined store is absent. All eight shortcut and macro files match the stacked base byte for byte. A two-host Electron probe kept an F9 rebind local and verified rejection of both shortcut writes and mixed-key seeds. Both previous findings are resolved by removal. -->
- [x] A-005 R5: Appearance shows terminal font size under the correct scope group, and the Shortcuts tab is unchanged from the base branch. <!-- Scope-split review. Appearance tests place the font under This device in the browser and This app after viewer discovery. SettingsAppPrefs renders for strip controls, the font row, or both. The Shortcuts panel and its test match the base. -->
- [x] A-006 R6: The amendment identifies both viewer stores and updates governance as specified. <!-- Review: Principle IV names both stores. The governance line reads 2.5.0 and 2026-12-05. -->
- [x] A-007 R7: Playwright results and Before/After shell evidence are recorded for the PR. <!-- Scope-split review. The scope-split demo ran against stacked base 9ad24b0d and the final worktree. Both VP9 recordings in Notes are readable at 1280×800. Both remaining viewer workflows passed three consecutive repetitions. -->

### Behavioral Correctness

- [x] A-008 R3: Manual sidebar actions persist, automatic desktop drawer closes stay in memory, and browser closes still persist. <!-- Review: Manual button, palette and chord paths use the persisting setter. Navigation, Escape and backdrop use dismissSidebar. Browser and desktop behavior are covered by the chrome and shell tests. -->
- [x] A-009 R4 (removed): Seeding carries only font and sidebar values; no shortcut normalization or shortcut cache logic remains in the viewer-prefs code. <!-- Scope-split review. readViewerSeed reads only the three font and sidebar cache keys. The parser, cache and store contain no shortcut logic. In Electron the local F9 edit sent no app broadcast. -->

### Scenario Coverage

- [x] A-010 R7: Cross-origin host switching, legacy migration of font and sidebar values, and relaunch persistence are exercised. <!-- Scope-split review. All six repeated Electron cases passed on two distinct origins. They checked a warm host, competing legacy font and width caches and persistence after relaunch. -->

### Edge Cases & Error Handling

- [x] A-011 R1: Invalid preference keys (including any shortcuts key) fail without persisting or broadcasting, with valid keys retained on read. <!-- Scope-split review. In a private Electron profile containing an obsolete shortcut value, get omitted that key. A shortcut set and a mixed seed were rejected, left the file byte-identical and emitted no event on either host. A subsequent valid width write retained the font and dropped the obsolete key. -->
- [x] A-012 R2: Missing and malformed viewer payloads are handled safely and older shells keep browser-style storage. <!-- Scope-split review. Bridge tests covered a missing or malformed viewer block, invalid individual fields and rejected invocations. ChromeProvider tests covered browser writes and a font step that survived a reload before a strip-only reply. -->
- [x] A-013 R3: Rapid font steps accumulate without displaying intermediate broadcast values. <!-- Review: The rapid-step test keeps 16px visible through intermediate 14px and 15px confirmations. The xterm startup test covers the font changing while fonts are loading. -->

### Code Quality

- [x] A-014 Pattern consistency: The change follows the existing preference store, optional bridge, and colocated test conventions. <!-- Review: The shell extends the existing atomic file and optional bridge. Tests sit alongside the affected code or in the established Electron workflow suite. -->
- [x] A-015 No unnecessary duplication: Preference consumers reuse the existing browser storage behavior. <!-- Scope-split review. ChromeProvider and viewer migration use the same cache readers and writers for the existing localStorage keys. The browser shortcut hooks match the base. -->
- [x] A-016 Readability: Focused code composes by responsibility and uses structural type narrowing. <!-- Review: The cache, bridge, and renderer store have separate responsibilities. Both parsers narrow unknown input before projection. -->
- [x] A-017 Constants: Viewer bounds are named and cross-referenced between the desktop and SPA sides. <!-- Scope-split review. Desktop and SPA definitions reference each other and agree on the 8–24px font and 160–400px width limits. Desktop units exercised both ends of each range. -->
- [x] A-018 Event-driven updates: Preference synchronization uses bridge broadcasts and existing browser storage events. <!-- Scope-split review. Both Electron host views received the valid width broadcast once. Browser font and sidebar actions retain their localStorage path, and the original shortcut hooks still subscribe to storage events. -->
- [x] A-019 Comments: New comments document constraints and cross-file contracts. <!-- Review: New comments explain IPC ordering, absent versus reset, and why xterm readiness must recheck the font. -->
- [x] A-020 Verification: Units and Playwright cover behavior and the shell evidence uses `just demo`. <!-- Scope-split review. Type checking and lint passed, as did 378 desktop units, 6,788 frontend units, six repeated Electron workflows and 61 browser scenarios. An independent two-host Electron check verified shortcut isolation. Both just demo recordings match the scope in Notes. -->
- [x] A-021 Surface area: Desktop choices are durable before acknowledgement and Settings stays on the existing overlay. <!-- Review: Main renames the preferences file before broadcasting or returning IPC success. All controls use the existing Settings overlay. -->

### Security

- [x] A-022 R1: The existing sender gate and main-side per-key validation (shape, bounds, known keys only) bound cross-host writes. <!-- Scope-split review. The get, set and seed handlers require isHostsSender. Set and seed validate known keys and their values before saving. Units covered invalid types, nonfinite numbers, unknown keys and refusal of renderer zoom writes. -->

## Notes

- The dedicated `prefs.seed` call batches the first host's valid cache values. Main checks each key for absence at write time. The renderer keeps the latest edit visible per key while main sends confirmed snapshots.
- `just test-desktop-unit` passed 378 tests. `just check`, `just lint`, and `just build` passed.
- The initial `just test-backend` run passed all packages except `rk/api`, where `TestTerminals_IsolatedStreamsKeepOwnWindows` hit a WebSocket read panic. That test passed when rerun through `just test-backend` with `GOFLAGS='-run=^TestTerminals_IsolatedStreamsKeepOwnWindows$'`.
- `just test-desktop-e2e viewer-prefs --timeout 60000 --retries 0` passed all three viewer workflow tests. They checked live xterm sizing and sidebar state on a warm host, seeding from isolated legacy caches and relaunch persistence, and using a shared macro from the palette.
- The four app-zoom and two host-cycle Electron regressions passed through `just test-desktop-e2e`. The Linux host-cycle run used the `libXtst.so.6` from `.fab-dispatch/ctk1/test-deps/`.
- `VITEST_MAX_WORKERS=3 just test-frontend` passed 6,738 tests, including a regression for an app font value arriving while xterm is loading its font. The earlier high-concurrency unit run hit two timeouts and the bounded rerun passed.
- `just test-e2e settings-dialog macro-riff-bindings full-height-sidebar mobile-layout shortcut-registry sidebar-window-sync sidebar-panels --timeout 30000` passed 71 browser tests. After the terminal startup fix, `just test-e2e settings-dialog --grep Appearance --timeout 30000` passed its focused browser check. The known failing compose-strip scenario was outside the selected browser run.
- No web recording. Browser preferences use the existing origin-local storage, exercised by frontend units and browser Playwright.
- `just demo viewer-prefs-across-hosts --before 261204-ctk1-app-wide-desktop-zoom` passed both shell recordings after the scope split. Before uses stacked base `9ad24b0d` and After uses the final worktree. FFprobe verified both 1280×800 WebM files. The recording used two loopback origins, a real tmux terminal, and the local FFmpeg thread cap.
  - **Before** — `.demo/viewer-prefs-across-hosts-scope-split-before-shell.webm`. Host B retains 13px and 220px after A moves to 16px and 315px.
  - **After** — `.demo/viewer-prefs-across-hosts-scope-split-after-shell.webm`. Host B shows 16px and 315px after the switch.
  - `gh pr edit --attach .demo/viewer-prefs-across-hosts-scope-split-before-shell.webm --attach .demo/viewer-prefs-across-hosts-scope-split-after-shell.webm`

### Apply rework, cycle 1

- Startup shortcut controls wait for the first snapshot in shells that expose viewer seeding. Edits use the loaded shortcut map. Browser and strip-only shells save synchronously while get is pending. The macro flow waits for main's acknowledgement before exposing the new ID or arming capture, and rejects attempts to bind an absent macro.
- Font and sidebar updates keep the shortcut snapshot and skip shortcut cache writes when its values match the previous broadcast.
- Before the fixes, the frontend regressions reproduced the early rebind, overflow macro chord theft, and reload-before-get data loss. Giving the tmux fixture an explicitly empty window name reproduced the truncated `/%40` path. The fixture now uses a named window and checks for a complete window ID before navigation.
- `just check` passed. `just test-desktop-e2e viewer-prefs --timeout 60000 --retries 0 --repeat-each=3 --trace retain-on-failure` passed 9/9 on a stable worktree. The earlier run passed migration three times and lost one warm-host drag during Vite hot reload.
- The combined `just test-desktop-e2e viewer-prefs app-zoom host-cycle --timeout 60000 --retries 0 --trace retain-on-failure` passed 9/9 with the existing Linux `libXtst.so.6` path for host cycling. The paired recordings above cover the same font and sidebar workflow.

- `just test-frontend` passed all 311 tests in eight affected files when passed Vitest file filters through a temporary pnpm wrapper. This covers Chrome local persistence and reload, the held first shortcut snapshot, the rejected 101st macro, shortcut cache identity, shell bridge, and browser Settings. Earlier full frontend reruns were interrupted by SIGTERM. A standalone `VITEST_MAX_WORKERS=3 just test-frontend` then passed all 6,743 tests across 300 files.

- Browser Playwright verified all 51 cases across `macro-riff-bindings`, `shortcut-registry`, and `settings-dialog`. The grouped run passed 50 cases before SIGTERM. The remaining shortcut case passed through `just test-e2e shortcut-registry --grep no.regression --timeout 30000` with a fresh isolated tmux family after the interrupted rig left an `e2e-init` session.

### Apply rework, cycle 2

- `addMacro` reserves and returns a string synchronously. Settings calls `addMacroWithConfirmation` and arms capture when the confirmed macro is available. It stays unarmed when main refuses the addition.
- A single queue applies shortcut operations in issue order. Each operation reads the current confirmed map after the preceding write settles. Startup operations wait for the initial snapshot and seeding. A refused write leaves the map untouched. A macro reserved before discovery carries a distinct suffix so it can keep the same ID through startup without taking an existing host's ID.
- Before the fixes, `just check` produced TS2322 for assigning `addMacro` to a string. The focused frontend run failed the pending removal and all four other ordering cases against the original implementation.
- `just check` passed after the fixes. The focused frontend run passed 104 tests. The standalone `VITEST_MAX_WORKERS=3 just test-frontend` passed all 6,749 tests in 300 files. The queue tests cover add and remove in either order, a rebind after an accepted or refused add, startup edits, and a rebind using a newer host broadcast.

- `just test-desktop-e2e viewer-prefs --timeout 60000 --retries 0` passed all three Electron workflows, including adding a macro and capturing its chord across hosts. `just test-e2e macro-riff-bindings shortcut-registry --timeout 30000` passed all 31 browser cases. The existing paired shell recordings cover the font and sidebar scenario.

### Apply rework, cycle 3

- Shortcut hooks apply edits synchronously to one working copy per view. Desktop sends the whole value, coalescing edits made during an in-flight write. Broadcasts update the confirmed value while local edits are pending. The working copy follows main after the last acknowledgement.
- Startup edits replay in order onto the app snapshot. A colliding macro creation and bindings that depend on it are discarded. A refused write rejects every edit it carried and restores the confirmed value, then later independent edits replay from that value. Settings waits for an accepted creation before arming chord capture. Browser and older-shell tests cover immediate localStorage writes.
- The pre-fix focused run reproduced the missing working-copy update and disabled startup rebind. The final focused run through `just test-frontend` passed 106 tests, including add and remove in both orders, conflict ownership during another write, a foreign broadcast claiming a local macro ID, startup collisions, and recovery after refusal.
- `just check` passed. `VITEST_MAX_WORKERS=3 just test-frontend` passed all 6,751 tests in 300 files.
- `just test-desktop-e2e viewer-prefs --timeout 60000 --retries 0 --repeat-each=3 --trace retain-on-failure` passed 9/9. Each repetition covered warm-host font and sidebar preferences, legacy migration and relaunch, and the shared shortcut and macro workflow.

### Apply rework, round 4

- The first `prefs:get` locks shortcut editing in all shells with the prefs bridge. Edits attempted through hooks during that window leave the working copy and both stores untouched. The confirmation channel reports refusal. Browser edits and edits after a strip-only reply still save synchronously to localStorage.
- Shortcut writes retain whole snapshots and confirmation callbacks. Edits made during a write also build a recovery snapshot so independent edits can still save if that write is refused.
- Settings tracks the armed macro by identity. It cancels capture on refusal, removal, or replacement, including an identical definition from another host when the local creation was refused.
- Before the fixes, the new startup tests saw edits during a held get. Both same-ID refusal cases sent a second write that would take F9 from Next tab.
- `just check` passed. `just test-desktop-unit` passed all 378 tests. `just test-desktop-e2e viewer-prefs --timeout 60000 --retries 0 --repeat-each=3` passed 9/9.
- `VITEST_MAX_WORKERS=3 just test-frontend` passed all 6,808 tests across 300 files.
- `just test-e2e settings-dialog macro-riff-bindings mobile-layout shortcut-registry sidebar-window-sync --timeout 30000` passed all 61 browser tests.
- The existing shell recordings still cover the font and sidebar workflow, so no new recording was needed.

### Apply rework, scope split

- Restored the eight shortcut and macro source and test files to the stacked base byte for byte. Removed the combined shortcut store, viewer shortcut handling, and the desktop workflow that tested shared shortcuts and macros.
- Desktop viewer preferences accept terminal font size, sidebar open state, and sidebar width. A regression test verifies that reads drop the retired shortcuts key, set and seed reject it without rewriting prefs, and the next valid update persists only supported keys.
- `just check`, `just lint`, and `just build` passed. `just test-desktop-unit` passed all 378 tests and `VITEST_MAX_WORKERS=3 just test-frontend` passed all 6,788 tests across 300 files.
- `just test-desktop-e2e viewer-prefs --timeout 60000 --retries 0 --repeat-each=3` passed 6/6, covering host switching, legacy seeding, and relaunch.
- `just test-e2e settings-dialog macro-riff-bindings mobile-layout shortcut-registry sidebar-window-sync --timeout 30000` passed all 61 browser tests.
- The refreshed Before and After shell recordings above show the font and sidebar workflow against the stacked base and final code.

## Deletion Candidates

- None. The scope split removed the unused PrefKey type and the combined shortcut store.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Confident | Use a dedicated batched `prefs.seed` IPC call. | Main resolves per-key presence together and only broadcasts a changed seed. | S:80 R:85 A:85 D:80 |
| 2 | Confident | Apply local writes optimistically while tracking outstanding writes per key. | Rapid font steps and sidebar edits need a synchronous effective value while IPC catches up. | S:75 R:80 A:80 D:75 |
| 3 | Confident | Centralize viewer bridge synchronization per renderer and adapt existing cache readers/writers to it. | A shared snapshot supports the Chrome consumers with one subscription and one authoritative flow. | S:75 R:80 A:80 D:75 |

3 assumptions (0 certain, 3 confident, 0 tentative).
