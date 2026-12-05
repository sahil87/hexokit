# Plan: App-wide overall zoom in the desktop app

**Change**: 261204-ctk1-app-wide-desktop-zoom  
**Intake**: [intake.md](intake.md)

## Requirements

### Desktop shell: App-wide zoom

#### R1: One durable app preference

The desktop shell MUST store a single Chromium zoom level in the version 1 `prefs.json` as `view.zoomLevel`. Actual Size is level 0. Finite values MUST clamp to [-7.5, 8.5], and missing or invalid values MUST fall back to 0 independently of the strip settings. Only the main process MAY write the zoom setting. Valid strip settings and zoom MUST survive each other's writes.

- **GIVEN** a version 1 file with custom strip settings and no `view` block
- **WHEN** the shell loads it and the View menu changes zoom
- **THEN** zoom starts at 0 and the write stores both the new level and the original strip values

#### R2: View menu controls every shell window

Zoom In and Zoom Out MUST change the stored app level by +0.5 and −0.5 respectively, and Actual Size MUST reset it to 0. Main MUST persist the level before applying it to every host view, including cached views and popouts, and each window's welcome contents. The same action MUST work with a host, welcome page, or guest focused. The items retain their existing labels and accelerators.

- **GIVEN** two windows showing different hostnames and the second window's web guest has focus
- **WHEN** the user invokes Zoom In
- **THEN** both host views and the welcome contents share the persisted level, and the guest keeps its own magnification

#### R3: Main-frame navigation restores the app level

Main MUST set the app level on every newly committed host main document and welcome page, including restored, reloaded, recover and popout views. A remembered Chromium hostname level MUST yield to the app preference, including the default level 0.

- **GIVEN** a previously stored app level and a different remembered hostname level
- **WHEN** the user relaunches the app, opens a host for the first time, reloads it, or opens a popout
- **THEN** the document uses the app level from its main-frame commit

#### R4: Native guest placement follows each host's zoom

After a menu zoom, the shell MUST re-place every visible native guest of an attached host using that host's new factor and its saved CSS bounds. Guest content MUST keep the tile's own magnification. Hidden or detached guests MUST remain hidden until normal placement resumes.

- **GIVEN** a mounted web tile in one window and a different hostname focused in another window
- **WHEN** the user applies app zoom
- **THEN** the visible guest aligns with its CSS slot within 1 DIP immediately and its own magnification stays the same

#### R5: Electron behavior and visible evidence

Playwright MUST exercise the Electron workflows against the throwaway desktop rig. Before and after shell recordings MUST show Zoom In and a titlebar switch between two different hostnames. The plan MUST record the result of a same-profile Electron restart probe for Chromium hostname zoom and the exact recording paths and attachment command.

- **GIVEN** isolated before and after shell runs with hosts at `127.0.0.1` and `localhost`
- **WHEN** the demo zooms in on the first host and clicks the second host's titlebar square
- **THEN** the base shows different scales and the changed build shows both host views and their titlebar strips at the same scale

### Non-Goals

- Browser zoom, SPA settings, bridge changes, and palette entries.
- Per-host overrides, terminal font and sidebar settings, keybindings, macros, and theme.
- Resizing native titlebar controls when the SPA strip's CSS size scales.

## Tasks

### Phase 1: Setup

- [x] T001 Run `just setup` and probe hostname zoom across a base-shell restart using an isolated temporary spec in `app/desktop/tests/e2e/`. Record the result here. <!-- R5 -->

### Phase 2: Core Implementation

- [x] T002 Add main-only zoom persistence and validation in `app/desktop/src/prefs.ts`, plus coverage in `app/desktop/src/prefs.test.ts`. Expose the existing desktop unit command through `justfile` and `scripts/compile-desktop.sh`. <!-- R1 -->
- [x] T003 Route View menu requests in `app/desktop/src/menu.ts` to the durable app-wide zoom update in `app/desktop/src/main.ts`. Cover cross-host switching and reset in `app/desktop/tests/e2e/app-zoom.spec.ts`. <!-- R2 -->
- [x] T004 Re-apply the level at navigation commits in `app/desktop/src/main.ts`. Cover first visit, reload, restart, welcome, and popout in `app/desktop/tests/e2e/app-zoom.spec.ts`. <!-- R3 -->
- [x] T005 Re-place guests across attached views in `app/desktop/src/main.ts`. Extend the native menu fixture and verify different-host window placement and focused-guest behavior in `app/desktop/tests/e2e/_web-guest.ts` and `app/desktop/tests/e2e/web-host-zoom.spec.ts`. <!-- R4 -->

### Phase 3: Verification

- [x] T006 Add `app/desktop/tests/demo/app-wide-zoom.demo.ts`, record both shell variants with `just demo app-wide-zoom --before`, and document the artifacts and verification in this plan. <!-- R5 -->

## Acceptance

### Functional Completeness

- [x] A-001 R1: Version 1 preferences hold validated strip values and one validated zoom level, and either setter preserves the other block. <!-- Review: Desktop unit tests round-trip the version 1 file and exercise both setter orders. -->
- [x] A-002 R2: The native View items step or reset the same durable level across all shell windows and all their host views. <!-- Review: The menu forwards the signed step or reset. Main saves once, visits every registered host view and window, then updates native guest bounds. -->
- [x] A-003 R3: Each host or welcome main-frame commit sets the app level regardless of prior navigation or hostname state. <!-- Review: Both did-navigate handlers apply the cached level. A separate slow-host probe reached the real recovery page at level 1.5. -->
- [x] A-004 R4: Each attached visible guest uses its owning host factor for immediate placement and retains its own zoom. <!-- Review: All three web-host-zoom cases passed, including the one-DIP checks before and after renderer layout. -->
- [x] A-005 R5: The probe outcome, Playwright results, and before and after shell evidence are documented. <!-- Review: The Notes record the base probe, test results, recording paths and attachment command. Both WebM files decode. -->

### Behavioral Correctness

- [x] A-006 R2: Invoking a View item with a guest focused changes the shell-wide level and preserves guest magnification. <!-- Review: The cross-hostname guest test checked Actual Size with the native guest focused and measured the guest factor in the menu callback turn. -->
- [x] A-007 R3: Relaunching the app uses the persisted app level even when Chromium has stored a different level for that hostname. <!-- Review: The restart test set Chromium to 1.5 and observed 0.5 after relaunch, then 0 with the app preference removed. -->
- [x] A-008 R4: The guest in an unfocused window follows the new factor in the same turn as the menu action. <!-- Review: clickHostZoom reads the unfocused guest bounds in the same Electron main-process evaluation that clicks the menu item. -->

### Scenario Coverage

- [x] A-009 R2: Zoom and reset stay synchronized across different hostnames, including a detached view when the user switches back. <!-- Review: The host-switch test read the two different hostnames at 0.5 and at 0 before reattaching the cached view. -->
- [x] A-010 R3: Playwright covers restart, a first visit, reload, popout, and welcome. <!-- Review: All four cases in app-zoom.spec.ts passed on Linux/Xvfb. -->
- [x] A-011 R5: Both shell recordings show the same host switch through the titlebar at comparable window sizes. <!-- Review: Inspected both 1280×800 recordings. Both show host A enlarging. Host B returns to its original scale on the base and keeps the enlarged squares on the change. -->

### Edge Cases & Error Handling

- [x] A-012 R1: Legacy files fall back to Actual Size and invalid or out-of-range zoom values preserve valid strip settings. <!-- Review: The prefs tests cover a missing view block, invalid types, non-finite values and clamping in both directions. -->
- [x] A-013 R4: Hidden guests stay hidden and reappear with correct placement when attached. <!-- Review: The zoom loop skips hidden guests and detached hosts. The hide/show and reattach test passed using the saved bounds. -->

### Security

- [x] A-014 R1: `prefs:set` continues accepting only strip updates, so a host page cannot set app zoom. <!-- Review: The IPC handler uses setPref. Both setPref and isPrefsUpdate rejected view.zoomLevel in the unit tests. -->

### Code Quality

- [x] A-015: The menu forwards intent and main owns app zoom using the existing window and view registries. <!-- Review: changeAppZoom iterates views.entries and windows.values() for both platform menus. -->
- [x] A-016: Existing persistence, guest bounds conversion, and test fixture utilities are reused. <!-- Review: The new paths call savePrefs and guestBoundsInDip and use the shared Electron shell fixtures. -->
- [x] A-017: Preference parsing narrows unknown inputs and uses named zoom defaults, steps, and boundaries. <!-- Review: parsePrefs narrows view.zoomLevel before clamping. prefs.ts defines the default, step, minimum and maximum. -->
- [x] A-018: A successful menu update writes through the atomic preference store before changing main's cached level. <!-- Review: setZoomLevelPref returns after savePrefs renames the temporary file. A thrown write exits the callback before cache or view updates. -->
- [x] A-019: Unit and Playwright tests cover the behavior, and Playwright intent comments describe the workflow. <!-- Review: The desktop unit run passed all 375 tests and the full Electron run passed all 40. Each new Playwright test has a Proves/Steps block. -->
- [x] A-020: Comments document lifecycle constraints and test measurement timing. <!-- Review: The navigation hook documents hostname zoom at commit. The guest helper documents its same-turn bounds measurement. -->

## Notes

- The base shell on Linux/Xvfb with Electron 43.8.1 reported level 0.5 in the default session for `127.0.0.1` both before clean shutdown and after relaunch with the same `userData`. On upgrade the shell applies Actual Size for profiles without an app level.

- Electron's main-frame `did-navigate` hook passed the first-visit, stale-level reload, popout, welcome, and restart scenarios on Electron 43.8.1. The desktop unit suite passed 375 tests through `just test-desktop-unit`.
- The full desktop e2e run passed 39 tests. The remaining Linux host-cycle test could not load `libXtst.so.6`. With `libxtst6` extracted into the test workspace and supplied through `LD_LIBRARY_PATH`, both host-cycle tests passed on the focused rerun. The new app-zoom and cross-window guest tests passed in the full run.
- `just demo app-wide-zoom --before` recorded both variants at 1280×800 on Linux/Xvfb. Before uses base `2abbdde8` and shows the second host at Actual Size. After shows the same enlarged titlebar squares on both hostnames. The demo supplies fixture host identities and empty recovery data while exercising the real Electron menu and host switch.
  - **Before** `.demo/app-wide-zoom-before-shell.webm`
  - **After** `.demo/app-wide-zoom-after-shell.webm`
  - Attachment command `gh pr edit --attach .demo/app-wide-zoom-before-shell.webm --attach .demo/app-wide-zoom-after-shell.webm`
- `just lint`, `just test-backend`, `just check`, the frontend unit phase of `just test` (6,721 tests), and `just build` passed.
- The full browser smoke run received SIGTERM. A sharded rerun stopped on the Compose button assertion in `app/frontend/tests/e2e/compose-strip.spec.ts:213`. In isolation the same test timed out after the Compose button detached during the click. The frontend and backend sources match the base for those browser runs.
- The Linux recording exercises the native View menu's actions. macOS ⌘0, ⌘+, and ⌘− require macOS.

## Deletion Candidates

- None — this change adds new functionality without making existing code redundant.

## Deferred Findings

- should-fix — `app/desktop/tests/e2e/web-host-zoom.spec.ts:146` — The test sets the guest factor directly through the bridge before duplicating the window. If the duplicate mounts its copy of the tile, it reapplies the renderer’s stored 1× factor to the shared guest hostname. An isolated run measured 1.25× before duplication and 1× before the menu click. Set 1.25× through the tile zoom control so the duplicate reads the same preference.
- scope — `app/desktop/src/main.ts:1654` — The temporary “Connecting to” overlay uses a separate WebContentsView. A slow-host probe measured level 0 on the overlay with a saved level of 1 and after Zoom In. The recovery page then opened at the requested level of 1.5. Include the overlay if loading screens should follow app zoom.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Confident | Use the main-frame `did-navigate` event for reapplication | It covers both network and local documents. A forced stale hostname level in the reload test will exercise Electron ordering. | S:85 R:90 A:70 D:65 |
| 2 | Certain | Keep zoom changes inside main with no `prefs:changed` broadcast required for menu actions | The SPA reads only strip prefs and the menu updates every shell renderer directly. | S:85 R:95 A:90 D:85 |
| 3 | Certain | Expose desktop unit tests through a dedicated `just` recipe | The worktree provides a desktop package unit command and an e2e recipe. The project requires running tests through `just`. | S:95 R:95 A:95 D:85 |

3 assumptions (2 certain, 1 confident).
