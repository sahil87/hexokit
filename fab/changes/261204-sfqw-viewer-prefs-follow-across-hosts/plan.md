# Plan: Per-viewer preferences follow the user across hosts in the desktop app

**Change**: 261204-sfqw-viewer-prefs-follow-across-hosts
**Intake**: [intake.md](intake.md)

## Requirements

### Desktop shell: App preferences

#### R1: Validated app-wide storage

The shell MUST store terminal font size, sidebar open and width, and combined shortcut overrides and macros in the additive version-1 `viewer` block. Main MUST validate and project each value on load and on every set or seed, enforce the intake's bounds and shortcut limits, persist atomically before broadcast, and seed only absent keys. The existing sender gate applies to registered hosts, and zoom writes remain main-only.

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

#### R4: Atomic shortcuts

The shortcut and macro hooks MUST keep their existing synchronous API (argument lists, return types, and what a return value means). Legacy local overrides and riff macro targets MUST normalize before seed. Missing presets MUST retain the macro and existing error flow.

In a shell that supports viewer prefs, shortcut edits follow a **working-copy model** — the consequence of storing keybindings and macros as one value written whole (intake row 11):

- **R4a — working copy.** Each view holds one working copy of the combined shortcuts value. Every local edit (add macro, remove macro, set or clear a binding) MUST apply to the working copy synchronously, and every synchronous result the hooks return (a new macro's action id, a binding's conflict owner) MUST be computed from the working copy as it stands, including this view's own edits that main has not confirmed yet.
- **R4b — no lost local edit.** Each local edit MUST lead to a write of the whole combined value that contains it and every earlier local edit, in order. An edit MUST NOT be dropped, reordered, or answered with a placeholder result because another write is in flight. Writes MAY coalesce: one write in flight at a time, followed by another when the working copy has changed since.
- **R4c — last writer wins between views.** While a view has local edits that main has not confirmed, a snapshot or broadcast from main MUST NOT replace its working copy; the view's next write carries its working copy whole. Once its last write is confirmed and no local edit is outstanding, the working copy MUST equal main's value. Concurrent edits made in different views therefore resolve last-writer-wins at whole-value granularity; merging them is a non-goal.
- **R4d — before the first snapshot.** Shortcut editing MUST be unavailable until the store knows where shortcuts live: in a shell that exposes the prefs bridge, that is from page load until the first `prefs:get` result has loaded (whether or not that result turns out to carry the viewer block). During that window the Shortcuts panel's editing controls (rebind, reset, add macro, remove macro, chord capture) MUST be disabled or not yet rendered, and any mutation that still reaches the hooks MUST change nothing — no working-copy change, no localStorage write, no write to the app store — and MUST be reported as not accepted through the confirmation channel while keeping the hook's synchronous return type. There is no operation replay. A browser with no prefs bridge has no such window and edits immediately.
- **R4e — refused write.** When main refuses a write, the working copy MUST return to the last confirmed value, every edit carried by that write MUST be reported as not accepted through the confirmation channel, and no binding may be left pointing at a macro that does not exist.
- **R4f — chord capture follows the macro, not the id.** A chord capture in Settings is armed for one specific macro. Settings MUST remember which macro that is (its identity in the working copy, not only its action id) and MUST cancel the capture — binding nothing — when that macro's creation is refused, or the macro is removed, or a different macro takes its action id in the working copy before the chord is pressed.

Outside a viewer-capable shell (a browser, an older shell) the hooks MUST read and write localStorage synchronously, exactly as before this change.

- **GIVEN** a macro owns a key combination
- **WHEN** a binding consumes that combination and the macro is later removed
- **THEN** the working copy informs conflict handling and removal clears any remaining macro override in the same write
- **GIVEN** a write is in flight and the view rebinds a key owned by a macro
- **WHEN** the hook's `setBinding` returns
- **THEN** it returns that macro as the conflict owner, and the saved value reflects both edits
- **GIVEN** a view creates a macro and binds a key to the returned id while another view broadcasts a different macro with the same id
- **WHEN** all writes settle
- **THEN** the binding refers to the macro this view created, whose write went out whole
- **GIVEN** main refuses a macro creation
- **WHEN** the refusal arrives
- **THEN** the working copy returns to the confirmed value, Settings does not capture a chord for the refused macro, and existing bindings are unchanged

#### R5: Settings scope

Appearance MUST show terminal font size under This app when viewer prefs are supported and under This device otherwise. The This app group MUST accommodate strip controls, viewer controls, or both. The Shortcuts footer MUST describe its actual storage and the preset badge MUST describe availability on the current host.

- **GIVEN** a host lacks a preset referenced by an app-wide macro
- **WHEN** the user opens Shortcuts where preset availability is known
- **THEN** the macro remains visible with a host-specific missing-preset badge

### Project: Governance and evidence

#### R6: Constitution amendment

Principle IV MUST name `<userData>/prefs.json` as the desktop viewer store and localStorage as the browser viewer store, with governance version 2.5.0 and amendment date 2026-12-05.

- **GIVEN** the existing storage layering rule
- **WHEN** a maintainer reads the amended principle
- **THEN** they can find the storage location for both environments

#### R7: Workflow verification

Playwright MUST verify cross-host font, sidebar width, migration, shortcuts, and relaunch persistence against the throwaway desktop rig. The shell demo MUST show the font and sidebar workflow before and after using `261204-ctk1-app-wide-desktop-zoom` as the Before ref, with results and limitations recorded for the sequencer.

- **GIVEN** two desktop hosts on distinct origins
- **WHEN** the user changes font size and sidebar width on the first host and switches
- **THEN** the Before recording shows the second host's original values and After shows the shared values

### Non-Goals

- Theme, zoom, compose strip, entity state, and other viewer keys are outside the scope. The browser keeps origin-local preferences.

## Tasks

### Phase 2: Core Implementation

- [x] T001 Implement and unit-test the schema, validators, and seed in `app/desktop/src/prefs.ts` and `app/desktop/src/prefs.test.ts`, and wire `app/desktop/src/main.ts` and `app/desktop/src/preload.ts`. <!-- R1 -->
- [x] T002 Implement the parser, typed bridge helpers, and broadcast-backed store with tests in `app/frontend/src/lib/viewer-prefs.ts`, `app/frontend/src/lib/shell.ts`, `app/frontend/src/lib/shell.test.ts`, `app/frontend/src/lib/viewer-prefs-cache.ts`, and `app/frontend/src/lib/viewer-prefs-store.ts`. <!-- R2 --> <!-- rework: edits and shortcut writes must not race the first prefs:get — compose against the loaded snapshot (viewer-prefs-store.ts:91) and keep the immediate localStorage write on browser/older shells (viewer-prefs-store.ts:134) -->
- [x] T003 Wire and test font and sidebar persistence in `app/frontend/src/contexts/chrome-context.tsx`, `app/frontend/src/contexts/chrome-context.test.tsx`, `app/frontend/src/app.tsx`, `app/frontend/src/components/sidebar/index.tsx`, `app/frontend/src/components/board/board-page.tsx`, `app/frontend/src/components/shell/shell.tsx`, `app/frontend/src/components/shell/shell.test.tsx`, `app/frontend/src/components/terminal-client.tsx` and its colocated test, and the existing palette handlers in `app/frontend/src/hooks/use-global-palette-actions.ts`. <!-- R3 -->
- [ ] T004 Wire and test the combined shortcut store in `app/frontend/src/lib/shortcuts-store.ts`, `app/frontend/src/lib/keybindings.ts`, `app/frontend/src/lib/macros.ts`, `app/frontend/src/hooks/use-keybindings.ts`, `app/frontend/src/hooks/use-macros.ts`, and `app/frontend/src/hooks/use-keybindings.test.ts`. <!-- R4 --> <!-- rework: a refused macro create must not return a usable action id or disturb existing bindings (use-macros.ts:24); shortcut edits must not drop unrelated saved macros before the first snapshot loads --> <!-- rework: addMacro must keep its synchronous string return (use-macros.ts:9 now returns string | null | Promise — TS2322 for callers); removeMacro must not be silently dropped while another macro create is pending (use-macros.ts:29) — queue it and apply to the current shortcuts when the pending save settles --> <!-- rework (cycle 3, revised R4): replace the confirmed-value edit queue with the working-copy model R4a–R4e; synchronous results come from the working copy --> <!-- rework (manual round 4, revised R4d/R4f): drop operation replay — mutations before the first snapshot are no-ops reported not accepted -->

### Phase 3: Integration & Edge Cases

- [ ] T005 Update Settings scope and copy in `app/frontend/src/components/settings-dialog.tsx`, `app/frontend/src/components/settings-strip-prefs.tsx`, and `app/frontend/src/components/settings-shortcuts-panel.tsx` with their colocated tests. <!-- R5 --> <!-- rework: Settings must not arm chord capture for a macro main refused (settings-shortcuts-panel.tsx:514) --> <!-- rework: Settings needs its own way to wait for main to accept a macro before arming chord capture, without changing addMacro's return type --> <!-- rework (cycle 3, revised R4): Settings keeps using the confirmation channel (R4e) to decide whether to capture a chord --> <!-- rework (manual round 4, revised R4d/R4f): Shortcuts editing controls unavailable until the first snapshot loads; chord capture tracks the armed macro and cancels on refusal, removal or replacement (settings-shortcuts-panel.tsx:330, :933) -->
- [x] T006 Add and run `app/desktop/tests/e2e/viewer-prefs.spec.ts` with `app/desktop/tests/e2e/_viewer-prefs.ts` and record `app/desktop/tests/demo/viewer-prefs-across-hosts.demo.ts` with the stacked base. <!-- R7 --> <!-- rework: "the first legacy values win and survive relaunch" fails under --repeat-each=2 and in the combined run — fixture window has no explicit name so its id is mis-parsed (viewer-prefs.spec.ts:31, _viewer-prefs.ts:52) -->

### Phase 4: Polish

- [x] T007 Amend Principle IV and governance in `fab/project/constitution.md`. <!-- R6 -->

## Acceptance

### Functional Completeness

- [x] A-001 R1: The version-1 file round-trips valid values, retains strip and zoom, and distinguishes absent font from reset. <!-- Review: Desktop unit tests round-tripped v1, retained strip and zoom, and kept an explicit null through a later seed. -->
- [x] A-002 R2: Cached first paint, app-authoritative get and broadcasts, legacy seed and browser fallback work through the optional bridge. <!-- Re-review: In Electron, the 14px edit reached localStorage before a held strip-only get replied and survived a reload. The migration workflow also passed in repeated and combined runs. -->
- [x] A-003 R3: Font and sidebar values follow hosts and sidebar drag writes only on release. <!-- Review: The warm-host Electron workflow checked xterm size and the resized sidebar. ChromeProvider tests observed no write during the drag and a single write on release. -->
- [ ] A-004 R4: Shortcut edits follow the working-copy model: synchronous hook results come from the working copy, no local edit is lost or answered with a placeholder while a write is in flight, views resolve last-writer-wins, shortcut editing is unavailable (and mutations are no-ops reported not accepted) until the first snapshot loads, a refused write restores the confirmed value, and a chord capture is cancelled when its macro is refused, removed or replaced.
- [x] A-005 R5: Existing Settings groups and badge show the correct scope and availability. <!-- Review: Appearance renders the font under the detected scope. Shortcuts tests exercise both footer variants and the missing-preset badge with known and unknown preset lists. -->
- [x] A-006 R6: The amendment identifies both viewer stores and updates governance as specified. <!-- Review: Principle IV names both stores. The governance line reads 2.5.0 and 2026-12-05. -->
- [x] A-007 R7: Playwright results and Before/After shell evidence are recorded for the PR. <!-- Re-review: The Before and After recordings and their stacked-base provenance remain in Notes. The named-window migration fixture passed both the repeated and combined Electron commands. -->

### Behavioral Correctness

- [x] A-008 R3: Manual sidebar actions persist, automatic desktop drawer closes stay in memory, and browser closes still persist. <!-- Review: Manual button, palette and chord paths use the persisting setter. Navigation, Escape and backdrop use dismissSidebar. Browser and desktop behavior are covered by the chrome and shell tests. -->
- [x] A-009 R4: Legacy shortcut shapes normalize before seed and same-origin cache events cannot override the app mirror. <!-- Review: The migration test normalizes operator-console and legacy riff preset targets. The hook test confirms an origin storage event cannot displace an initialized app mirror. -->

### Scenario Coverage

- [x] A-010 R7: Cross-origin host switching, legacy migration, shortcuts, and relaunch persistence are exercised. <!-- Re-review: Both repetitions of all three viewer scenarios passed, including legacy migration and relaunch. All nine tests also passed when grouped with app zoom and host cycling. -->

### Edge Cases & Error Handling

- [x] A-011 R1: Invalid preference keys and bad shortcut entries fail without persisting or broadcasting, with valid keys retained on read. <!-- Review: Main validates before saving or broadcasting. Desktop tests exercise unknown keys, malformed shortcuts and seeds, and per-key recovery on load. -->
- [x] A-012 R2: Missing and malformed viewer payloads are handled safely and older shells keep browser-style storage. <!-- Re-review: The strip-only unit fixture and a held-reply Electron reproduction retained a 13→14px edit across an immediate reload. The frontend suite passed its malformed-payload cases. -->
- [x] A-013 R3: Rapid font steps accumulate without displaying intermediate broadcast values. <!-- Review: The rapid-step test keeps 16px visible through intermediate 14px and 15px confirmations. The xterm startup test covers the font changing while fonts are loading. -->

### Code Quality

- [x] A-014 Pattern consistency: The change follows the existing preference store, optional bridge, and colocated test conventions. <!-- Review: The shell extends the existing atomic file and optional bridge. Tests sit alongside the affected code or in the established Electron workflow suite. -->
- [x] A-015 No unnecessary duplication: Preference consumers reuse the existing legacy parsers and browser storage behavior. <!-- Review: readViewerSeed uses parseOverrides and parseMacros. The browser path reuses the existing readers and writers. -->
- [x] A-016 Readability: Focused code composes by responsibility and uses structural type narrowing. <!-- Review: The cache, bridge, and renderer store have separate responsibilities. Both parsers narrow unknown input before projection. -->
- [x] A-017 Constants: Viewer bounds and tier contracts are named and cross-referenced. <!-- Review: The desktop and SPA bounds and tier definitions name and cross-reference their counterparts. -->
- [x] A-018 Event-driven updates: Preference synchronization uses bridge broadcasts and existing browser storage events. <!-- Re-review: The font-only broadcast regression passed. Existing shortcut snapshots and resolved bindings kept their identities and the cache wrote only the changed font. -->
- [x] A-019 Comments: New comments document constraints and cross-file contracts. <!-- Review: New comments explain IPC ordering, absent versus reset, and why xterm readiness must recheck the font. -->
- [ ] A-020 Verification: Units and Playwright cover behavior and the shell evidence uses `just demo`. <!-- Re-review: just check, 6,751 frontend tests, 31 browser shortcut tests, and nine Electron viewer workflows passed, including migration with the named fixture. Separate Electron profiles confirmed startup rebind preserved the unrelated macro, normal overflow refusal preserved F9, and a 14px edit survived an immediate older-shell reload. Isolated tests exposed the startup reset and capture failures in A-004. In Electron the latter persisted F9 for Sidebar Toggle after the user had selected a cached riff. The paired recordings are in Notes. -->
- [x] A-021 Surface area: Desktop choices are durable before acknowledgement and Settings stays on the existing overlay. <!-- Review: Main renames the preferences file before broadcasting or returning IPC success. All controls use the existing Settings overlay. -->

### Security

- [x] A-022 R1: The existing sender gate, main-side shape and size validation, closed tier set, and nonrecursive macro targets bound cross-host writes. <!-- Review: Get, set and seed use isHostsSender. Main projects known keys and validates shortcut counts, field lengths, tiers, discriminants, unique macro IDs and nonrecursive targets. -->

## Notes

- The dedicated `prefs.seed` call batches the first host's valid cache values. Main checks each key for absence at write time. The renderer keeps the latest edit visible per key while main sends confirmed snapshots.
- `just test-desktop-unit` passed 378 tests. `just check`, `just lint`, and `just build` passed.
- The initial `just test-backend` run passed all packages except `rk/api`, where `TestTerminals_IsolatedStreamsKeepOwnWindows` hit a WebSocket read panic. That test passed when rerun through `just test-backend` with `GOFLAGS='-run=^TestTerminals_IsolatedStreamsKeepOwnWindows$'`.
- `just test-desktop-e2e viewer-prefs --timeout 60000 --retries 0` passed all three viewer workflow tests. They checked live xterm sizing and sidebar state on a warm host, seeding from isolated legacy caches and relaunch persistence, and using a shared macro from the palette.
- The four app-zoom and two host-cycle Electron regressions passed through `just test-desktop-e2e`. The Linux host-cycle run used the `libXtst.so.6` from `.fab-dispatch/ctk1/test-deps/`.
- `VITEST_MAX_WORKERS=3 just test-frontend` passed 6,738 tests, including a regression for an app font value arriving while xterm is loading its font. The earlier high-concurrency unit run hit two timeouts and the bounded rerun passed.
- `just test-e2e settings-dialog macro-riff-bindings full-height-sidebar mobile-layout shortcut-registry sidebar-window-sync sidebar-panels --timeout 30000` passed 71 browser tests. After the terminal startup fix, `just test-e2e settings-dialog --grep Appearance --timeout 30000` passed its focused browser check. The known failing compose-strip scenario was outside the selected browser run.
- No web recording. Browser preferences use the existing origin-local storage, exercised by frontend units and browser Playwright.
- `just demo viewer-prefs-across-hosts --before 261204-ctk1-app-wide-desktop-zoom` passed both shell scenarios against the stacked base at `934e8b7e` and the current worktree. The retry used a local FFmpeg wrapper that capped encoder threads. Both WebM files were checked with FFprobe. The demo uses two loopback origins, demo host labels, and a real tmux terminal on Linux at 1280×800.
  - **Before** — `.demo/viewer-prefs-across-hosts-before-shell.webm`. Host B retains 13px and 220px after A moves to 16px and 315px.
  - **After** — `.demo/viewer-prefs-across-hosts-after-shell.webm`. Host B shows 16px and 315px after the switch.
  - `gh pr edit --attach .demo/viewer-prefs-across-hosts-before-shell.webm --attach .demo/viewer-prefs-across-hosts-after-shell.webm`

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

## Deletion Candidates

- `app/desktop/src/prefs.ts:56` — Removing `isPrefsUpdate` also removed the only consumer of `PrefKey`. The exported union no longer constrains a caller or validator.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Confident | Use a dedicated batched `prefs.seed` IPC call. | Main resolves per-key presence together and only broadcasts a changed seed. | S:80 R:85 A:85 D:80 |
| 2 | Confident | Apply local writes optimistically while tracking outstanding writes per key. | Rapid steps and shortcut edits need a synchronous effective value while IPC catches up. | S:75 R:80 A:80 D:75 |
| 3 | Confident | Centralize viewer bridge synchronization per renderer and adapt existing cache readers/writers to it. | A shared snapshot supports Chrome and shortcut consumers with one subscription and one authoritative flow. | S:75 R:80 A:80 D:75 |

3 assumptions (0 certain, 3 confident, 0 tentative).
