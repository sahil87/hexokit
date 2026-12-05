# Plan: Zoom Row, Terminal Zoom Chords, and Agent Preset Picker Polish

**Change**: 261205-3tgu-zoom-row-preset-picker-polish  
**Intake**: [intake.md](intake.md)

## Requirements

### Desktop shell: App zoom bridge

#### R1: App zoom control
The preload MUST expose validated in/out/reset steps for trusted senders, reusing the existing app zoom path for bounds, persistence, rendering and broadcasts. The SPA MUST detect the capability independently of desktop-shell presence.

- **GIVEN** a supported host view with a saved zoom level
- **WHEN** the SPA requests an increase
- **THEN** the shell applies and publishes the bounded level to all host views

### Frontend: Terminal zoom shortcuts

#### R2: Terminal-only chords
The registry MUST bind terminal increase, decrease and reset to Option+Command with Equal, Minus and Digit0 on macOS, leave Win/Linux defaults keyless and allow rebinding on either platform. The effective bindings MUST drive the palette, tooltips, Shortcuts panel, dispatcher, terminal refusal and web guest reclaim.

- **GIVEN** a macOS terminal or board has focus
- **WHEN** the default increase chord is pressed
- **THEN** terminal text increases without forwarding the chord or changing app zoom

### Frontend: Zoom controls

#### R3: Overflow menu rows
View MUST show Fixed width, Terminal and App zoom in order where available. Terminal MUST retain the bounded stepper and add effective shortcut tooltips and a Zoom settings cog. App zoom MUST show a live bounded percentage stepper and cog where supported and a read-only chord hint otherwise.

- **GIVEN** the overflow menu on a 375 px viewport
- **WHEN** View renders
- **THEN** each zoom row fits on one line

#### R4: Appearance and palette
Settings MUST expose both zoom controls under Appearance › Zoom, retain the legacy terminal-font address, keep quake opacity separate and list editable app zoom with app preferences in All settings. The palette MUST offer Settings: Zoom and capability-gated app zoom actions.

- **GIVEN** a previous terminal-font link or either zoom cog
- **WHEN** it opens Settings
- **THEN** focus arrives in Zoom at the relevant control

### Frontend: Agent presets

#### R5: Preset chooser
The chooser MUST display one-line choices with inline inheritance, Built-in/Repo/Custom headings and none last. Descriptions MUST be accessible on focus and visible in a side card on focus or delayed hover. The header cog, pinned footer and comma key MUST open Agents settings and close the chooser.

- **GIVEN** a list taller than the available popover
- **WHEN** the user scrolls or navigates by arrow keys
- **THEN** headings are skipped, choices wrap and management remains reachable

#### R6: Preset settings
Settings MUST group presets into Built-in, Repo and Custom, preserve each source's ordering, retain only the default row tag, dim read-only rows and use Viewing/Editing titles with a Duplicate as custom primary action on read-only definitions.

- **GIVEN** a Built-in preset is selected
- **WHEN** the user opens Duplicate as custom
- **THEN** the existing duplicate form opens and can create an editable copy

### Verification: User workflows

#### R7: Automated coverage and shipping evidence
The change MUST have unit and isolated Playwright coverage for changed behavior, web demo specs for both viewports and an Electron shell demo spec for the bridge. Ship produces the recordings.

- **GIVEN** the disposable web and Electron test rigs
- **WHEN** the affected flows are exercised
- **THEN** checks cover zoom capability and scope, settings routing, chooser access and preset order

### Deprecated Requirements

#### Read-only Overall zoom on supported desktops
**Reason**: The desktop bridge now supports step and reset actions.  
**Migration**: All settings shows App zoom under App preferences when the bridge supports it.

### Non-Goals

- Win/Linux terminal zoom defaults and an Option+Command visual key-map layer.
- Edits to stored preset descriptions or additional settings routes.

## Tasks

### Phase 1: Setup

- [x] T001 Install worktree dependencies and Chromium with the `justfile` setup recipe. <!-- R7 -->

### Phase 2: Core Implementation

- [x] T002 Add and validate zoom IPC in `app/desktop/src/main.ts`, `app/desktop/src/preload.ts` and `app/desktop/src/view-zoom.ts`; expose zoom capability and wrappers through `app/frontend/src/lib/shell.ts`. <!-- R1 -->
- [x] T003 Add the bindings, widening Option+Command capture and dispatch through `app/frontend/src/lib/keybindings.ts`, `app/frontend/src/hooks/use-global-palette-actions.ts`, `app/frontend/src/app.tsx` and `app/frontend/src/components/board/board-page.tsx`. <!-- R2 --> <!-- rework: register terminal-zoom handlers where Host overview's quake terminal mounts (AppLayout), so ⌥⌘= works there too (review cycle 1, R2) -->
- [x] T004 Build single-line zoom rows in `app/frontend/src/components/top-bar.tsx`, sharing app-zoom controls and formatting in `app/frontend/src/components/zoom-controls.tsx`. <!-- R3 --> <!-- rework: app-zoom chord hints must reflect native accelerators per surface — no Ctrl+=/−/0 hint in the Win/Linux desktop shell where the View menu binds none (review cycle 1, A-003) -->
- [x] T005 Add Zoom and its alias in `app/frontend/src/components/settings-dialog.tsx`, `app/frontend/src/lib/settings-address.ts`, `app/frontend/src/components/settings-all-panel.tsx` and `app/frontend/src/hooks/use-global-palette-actions.ts`. <!-- R4 --> <!-- rework: each cog must focus its own row in Zoom (App zoom cog → App zoom control); All settings filter must match store label and live % (review cycle 1, R4 + should-fix) --> <!-- rework: App zoom cog arrival focus must land on an enabled control after the saved level resolves (minimum -7.5 disables Zoom out → focus fell to body) (review cycle 2, R4) -->
- [x] T006 Group choices and update the popover in `app/frontend/src/lib/agent-presets.ts` and `app/frontend/src/components/sidebar/agent-preset-chooser.tsx`. <!-- R5 -->
- [x] T007 Update grouping and editor presentation in `app/frontend/src/components/settings-agent-presets.tsx` and `app/frontend/src/components/settings-agent-preset-editor.tsx`. <!-- R6 -->

### Phase 3: Integration & Edge Cases

- [x] T008 Verify bridge validation, key dispatch and UI behavior with colocated tests and `app/frontend/tests/e2e/zoom-controls.spec.ts`, affected preset specs and `app/desktop/tests/e2e/app-zoom.spec.ts`. <!-- R7 --> <!-- rework: add tests covering the cycle-1 fixes (quake on host overview, Win/Linux hints, per-row cog focus, All settings search) --> <!-- rework: cover App zoom cog focus at the saved minimum level (review cycle 2) -->
- [x] T009 Add comparable web and shell evidence specs in `app/frontend/tests/demo/zoom-preset-polish.demo.ts` and `app/desktop/tests/demo/zoom-preset-polish.demo.ts`. <!-- R7 -->
- [x] T010 Run lint, backend and frontend suites, type check, affected Playwright specs, desktop checks and production build via `justfile`. <!-- R7 --> <!-- rework: re-run gates after cycle-1 fixes --> <!-- rework: re-run gates after cycle-2 fix -->

## Acceptance

### Functional Completeness

- [x] A-001 R1: Trusted shell views can step and reset the durable app level through the bridge. <!-- review: The Electron menu test persisted level 0.5 and updated a second host view, then reset both views. -->
- [x] A-002 R2: macOS defaults work on the terminal and board and Win/Linux defaults are keyless and rebindable. <!-- review: AppLayout registers each action once. With a macOS platform override, the focused Host overview quake terminal stepped from 13px to 14px to 15px, then decreased and reset. Window and board checks also passed. The unit tests confirm keyless, rebindable Windows/Linux defaults. -->
- [x] A-003 R3: One-line Terminal and App zoom rows are available under View with the applicable controls and shortcut hints. <!-- review: The browser menu fits at 1280px and 375px. The Linux Electron tooltip and the older Windows/Linux bridge menus omit unbound shortcuts. The older macOS bridge shows its Command keycaps. -->
- [x] A-004 R4: Appearance › Zoom, legacy terminal font links, All settings and the palette expose the corresponding controls. <!-- review: The legacy link, palette and terminal cog reach Terminal text in Zoom. In Linux Electron the App zoom cog focused Zoom out at 110% and 471%, and Zoom in at 25%. The independent minimum-level check also observed focus moving to Zoom in when the saved level disabled Zoom out. All settings search matches the store and current percentage. -->
- [x] A-005 R5: Chooser grouping and descriptions preserve selection semantics and all three management entry points. <!-- review: The chooser preserves name-based selection, groups choices, supplies accessible descriptions and routes the cog, footer and comma key through managePresets. -->
- [x] A-006 R6: Preset list ordering, labels, tones and duplicate form reflect editability. <!-- review: PresetList preserves input order within source groups. The editor selects Viewing or Editing by editability and opens the existing Duplicate form. -->
- [x] A-007 R7: Web and Electron evidence specs and isolated test coverage exist for the changed workflows. <!-- review: The scoped unit and Playwright specs cover the new controls, and both web and shell before/after demo specs are present. -->

### Behavioral Correctness

- [x] A-008 R2: Terminal-only shortcuts do not reach xterm or change native browser/app zoom. <!-- review: The focused quake, window and board tests passed with the macOS platform override and an unchanged page scale. The registry tests confirm xterm refusal and native guest reclaim. Native macOS accelerators remain unverified on hardware. -->
- [x] A-009 R4: Terminal font and app zoom continue using their respective preference stores. <!-- review: The Electron test stepped the terminal font while app zoom stayed at 110%, then reset app zoom while the font retained its value. -->
- [x] A-010 R5: Arrow keys skip headings and wrap; hover and keyboard focus reveal the relevant description. <!-- review: Arrow navigation indexes only radio choices and wraps. The chooser exposes descriptions through aria-describedby, focus and a 400 ms hover timer. -->

### Removal Verification

- [x] A-011 R4: Editable app zoom is removed from Kept elsewhere on supported shells. <!-- review: SettingsAllPanel moves App zoom to App preferences when view.change exists. The legacy shell keeps Overall zoom under Kept elsewhere. -->

### Scenario Coverage

- [x] A-012 R7: Automated coverage exercises a narrow menu, navigation to Zoom, preset grouping and live shell app zoom. <!-- review: zoom-controls.spec.ts covers the narrow menu, settings-dialog.spec.ts covers routing, agent-preset-card.spec.ts covers grouping and app-zoom.spec.ts exercises the real shell. -->

### Edge Cases & Error Handling

- [x] A-013 R3: Browser and older shell render keyboard hints and no inoperable zoom buttons, and live buttons disable at bounds. <!-- review: The older Windows, Linux and macOS bridge checks verified their read-only hints. In Linux Electron, Zoom out was disabled at the saved minimum and Zoom in was disabled at the maximum. Focus reached the enabled button in each case. -->

### Code Quality

- [x] A-014: Code follows existing control, overlay, preference and palette patterns. <!-- review: Settings uses the shared focusability check to recover focus within the addressed row when the saved value disables a control. Browser tests verified that an explicit user selection still cancels pending focus changes. -->
- [x] A-015: Components stay focused and reuse zoom controls, preset grouping and the duplicate form through composition. <!-- review: Both surfaces share ZoomStepper and AppZoomStepper. Both preset lists share groupAgentPresets, and the editor reuses the existing duplicate form. -->
- [x] A-016: Browser-injected bridge values are narrowed before use. <!-- review: The bridge wrappers check method type, validate numeric inputs from prefs and events, and narrow the success response. -->
- [x] A-017: Named bounds and timing constants document the shared control contract. <!-- review: APP_ZOOM_BOUNDS matches the desktop clamps. DESCRIPTION_DELAY_MS names the hover delay. -->
- [x] A-018: Live values update from events without polling. <!-- review: All settings now uses one zoom subscription for the live filter and stepper. In Electron, a native reset hid the result matching 91% and a search for 100% found the updated row. -->
- [x] A-019: Comments document cross-file contracts and constraints. <!-- review: The preload, native menu and registry comments identify the IPC channel, modifier ownership and preference contract. The affected memory still describes unbound terminal actions and a subscribe-only desktop bridge. The intake lists both for hydration. -->
- [x] A-020: The changed workflows have unit and isolated Playwright coverage. <!-- review: Re-review passed 99 affected frontend unit tests, nine browser Settings focus tests, and all eight Electron zoom tests. The independent Electron check that previously failed at the saved minimum also passed. -->
- [x] A-021: Web and shell demo specs cover comparable before and after flows for ship. <!-- review: The web demo covers both viewport sizes and the preset flow. The shell demo compares the same zoom operations through base and feature controls. Recording belongs to ship. -->

### Security

- [x] A-022 R1: The desktop handler rejects unauthorized senders and invalid steps before writing state. <!-- review: The IPC handler delegates to the existing sender gate. The unit test checks unauthorized callers and invalid steps leave the change callback untouched. -->

## Notes

- The affected web Playwright checks passed across the broader run and focused reruns. Electron verified live controls and persistence on the Linux test rig.
- Chromium exercised the macOS terminal shortcut dispatch with a macOS platform override. Native macOS menu accelerator interaction remains unverified. The Linux shell demo uses the terminal stepper.

## Deletion Candidates

- None. All settings now uses one zoom subscription for both the search filter and the rendered value.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Keep quake opacity under Terminal | The intake leaves the heading to implementation and keeping it preserves the existing category | S:75 R:95 A:80 D:65 |
| 2 | Confident | Keep the legacy URL and route its focus to Terminal text | Existing palette and external links can use the same address | S:80 R:80 A:80 D:65 |
| 3 | Confident | Use a side card at wide widths with an adjacent viewport-fitting placement when space is tight | The chooser must remain usable on touch and narrow viewports | S:65 R:85 A:80 D:65 |

3 assumptions (1 certain, 2 confident, 0 tentative, 0 unresolved).
