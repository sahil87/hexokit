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

The shortcut and macro hooks MUST keep their API and compose edits from a shared current mirror in the shell. Each edit MUST write the combined shortcuts value. Legacy local overrides and riff macro targets MUST normalize before seed. Missing presets MUST retain the macro and existing error flow.

- **GIVEN** a macro owns a key combination
- **WHEN** a binding consumes that combination and the macro is later removed
- **THEN** the current shared binding state informs conflict handling and removal clears any remaining macro override in the same write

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
- [x] T002 Implement the parser, typed bridge helpers, and broadcast-backed store with tests in `app/frontend/src/lib/viewer-prefs.ts`, `app/frontend/src/lib/shell.ts`, `app/frontend/src/lib/shell.test.ts`, `app/frontend/src/lib/viewer-prefs-cache.ts`, and `app/frontend/src/lib/viewer-prefs-store.ts`. <!-- R2 -->
- [x] T003 Wire and test font and sidebar persistence in `app/frontend/src/contexts/chrome-context.tsx`, `app/frontend/src/contexts/chrome-context.test.tsx`, `app/frontend/src/app.tsx`, `app/frontend/src/components/sidebar/index.tsx`, `app/frontend/src/components/board/board-page.tsx`, `app/frontend/src/components/shell/shell.tsx`, `app/frontend/src/components/shell/shell.test.tsx`, `app/frontend/src/components/terminal-client.tsx` and its colocated test, and the existing palette handlers in `app/frontend/src/hooks/use-global-palette-actions.ts`. <!-- R3 -->
- [x] T004 Wire and test the combined shortcut store in `app/frontend/src/lib/shortcuts-store.ts`, `app/frontend/src/lib/keybindings.ts`, `app/frontend/src/lib/macros.ts`, `app/frontend/src/hooks/use-keybindings.ts`, `app/frontend/src/hooks/use-macros.ts`, and `app/frontend/src/hooks/use-keybindings.test.ts`. <!-- R4 -->

### Phase 3: Integration & Edge Cases

- [x] T005 Update Settings scope and copy in `app/frontend/src/components/settings-dialog.tsx`, `app/frontend/src/components/settings-strip-prefs.tsx`, and `app/frontend/src/components/settings-shortcuts-panel.tsx` with their colocated tests. <!-- R5 -->
- [x] T006 Add and run `app/desktop/tests/e2e/viewer-prefs.spec.ts` with `app/desktop/tests/e2e/_viewer-prefs.ts` and record `app/desktop/tests/demo/viewer-prefs-across-hosts.demo.ts` with the stacked base. <!-- R7 -->

### Phase 4: Polish

- [x] T007 Amend Principle IV and governance in `fab/project/constitution.md`. <!-- R6 -->

## Acceptance

### Functional Completeness

- [ ] A-001 R1: The version-1 file round-trips valid values, retains strip and zoom, and distinguishes absent font from reset.
- [ ] A-002 R2: Cached first paint, app-authoritative get and broadcasts, legacy seed and browser fallback work through the optional bridge.
- [ ] A-003 R3: Font and sidebar values follow hosts and sidebar drag writes only on release.
- [ ] A-004 R4: Mutations including macro removal persist shortcuts as a unit with fresh mirror reads.
- [ ] A-005 R5: Existing Settings groups and badge show the correct scope and availability.
- [ ] A-006 R6: The amendment identifies both viewer stores and updates governance as specified.
- [ ] A-007 R7: Playwright results and Before/After shell evidence are recorded for the PR.

### Behavioral Correctness

- [ ] A-008 R3: Manual sidebar actions persist, automatic desktop drawer closes stay in memory, and browser closes still persist.
- [ ] A-009 R4: Legacy shortcut shapes normalize before seed and same-origin cache events cannot override the app mirror.

### Scenario Coverage

- [ ] A-010 R7: Cross-origin host switching, legacy migration, shortcuts, and relaunch persistence are exercised.

### Edge Cases & Error Handling

- [ ] A-011 R1: Invalid preference keys and bad shortcut entries fail without persisting or broadcasting, with valid keys retained on read.
- [ ] A-012 R2: Missing and malformed viewer payloads are handled safely and older shells keep browser-style storage.
- [ ] A-013 R3: Rapid font steps accumulate without displaying intermediate broadcast values.

### Code Quality

- [ ] A-014 Pattern consistency: The change follows the existing preference store, optional bridge, and colocated test conventions.
- [ ] A-015 No unnecessary duplication: Preference consumers reuse the existing legacy parsers and browser storage behavior.
- [ ] A-016 Readability: Focused code composes by responsibility and uses structural type narrowing.
- [ ] A-017 Constants: Viewer bounds and tier contracts are named and cross-referenced.
- [ ] A-018 Event-driven updates: Preference synchronization uses bridge broadcasts and existing browser storage events.
- [ ] A-019 Comments: New comments document constraints and cross-file contracts.
- [ ] A-020 Verification: Units and Playwright cover behavior and the shell evidence uses `just demo`.
- [ ] A-021 Surface area: Desktop choices are durable before acknowledgement and Settings stays on the existing overlay.

### Security

- [ ] A-022 R1: The existing sender gate, main-side shape and size validation, closed tier set, and nonrecursive macro targets bound cross-host writes.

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

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Confident | Use a dedicated batched `prefs.seed` IPC call. | Main resolves per-key presence together and only broadcasts a changed seed. | S:80 R:85 A:85 D:80 |
| 2 | Confident | Apply local writes optimistically while tracking outstanding writes per key. | Rapid steps and shortcut edits need a synchronous effective value while IPC catches up. | S:75 R:80 A:80 D:75 |
| 3 | Confident | Centralize viewer bridge synchronization per renderer and adapt existing cache readers/writers to it. | A shared snapshot supports Chrome and shortcut consumers with one subscription and one authoritative flow. | S:75 R:80 A:80 D:75 |

3 assumptions (0 certain, 3 confident, 0 tentative).
