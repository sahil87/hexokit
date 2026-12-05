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
- [x] T003 Add the bindings, widening Option+Command capture and dispatch through `app/frontend/src/lib/keybindings.ts`, `app/frontend/src/hooks/use-global-palette-actions.ts`, `app/frontend/src/app.tsx` and `app/frontend/src/components/board/board-page.tsx`. <!-- R2 -->
- [x] T004 Build single-line zoom rows in `app/frontend/src/components/top-bar.tsx`, sharing app-zoom controls and formatting in `app/frontend/src/components/zoom-controls.tsx`. <!-- R3 -->
- [x] T005 Add Zoom and its alias in `app/frontend/src/components/settings-dialog.tsx`, `app/frontend/src/lib/settings-address.ts`, `app/frontend/src/components/settings-all-panel.tsx` and `app/frontend/src/hooks/use-global-palette-actions.ts`. <!-- R4 -->
- [x] T006 Group choices and update the popover in `app/frontend/src/lib/agent-presets.ts` and `app/frontend/src/components/sidebar/agent-preset-chooser.tsx`. <!-- R5 -->
- [x] T007 Update grouping and editor presentation in `app/frontend/src/components/settings-agent-presets.tsx` and `app/frontend/src/components/settings-agent-preset-editor.tsx`. <!-- R6 -->

### Phase 3: Integration & Edge Cases

- [x] T008 Verify bridge validation, key dispatch and UI behavior with colocated tests and `app/frontend/tests/e2e/zoom-controls.spec.ts`, affected preset specs and `app/desktop/tests/e2e/app-zoom.spec.ts`. <!-- R7 -->
- [x] T009 Add comparable web and shell evidence specs in `app/frontend/tests/demo/zoom-preset-polish.demo.ts` and `app/desktop/tests/demo/zoom-preset-polish.demo.ts`. <!-- R7 -->
- [x] T010 Run lint, backend and frontend suites, type check, affected Playwright specs, desktop checks and production build via `justfile`. <!-- R7 -->

## Acceptance

### Functional Completeness

- [ ] A-001 R1: Trusted shell views can step and reset the durable app level through the bridge.
- [ ] A-002 R2: macOS defaults work on the terminal and board and Win/Linux defaults are keyless and rebindable.
- [ ] A-003 R3: One-line Terminal and App zoom rows are available under View with the applicable controls and shortcut hints.
- [ ] A-004 R4: Appearance › Zoom, legacy terminal font links, All settings and the palette expose the corresponding controls.
- [ ] A-005 R5: Chooser grouping and descriptions preserve selection semantics and all three management entry points.
- [ ] A-006 R6: Preset list ordering, labels, tones and duplicate form reflect editability.
- [ ] A-007 R7: Web and Electron evidence specs and isolated test coverage exist for the changed workflows.

### Behavioral Correctness

- [ ] A-008 R2: Terminal-only shortcuts do not reach xterm or change native browser/app zoom.
- [ ] A-009 R4: Terminal font and app zoom continue using their respective preference stores.
- [ ] A-010 R5: Arrow keys skip headings and wrap; hover and keyboard focus reveal the relevant description.

### Removal Verification

- [ ] A-011 R4: Editable app zoom is removed from Kept elsewhere on supported shells.

### Scenario Coverage

- [ ] A-012 R7: Automated coverage exercises a narrow menu, navigation to Zoom, preset grouping and live shell app zoom.

### Edge Cases & Error Handling

- [ ] A-013 R3: Browser and older shell render keyboard hints and no inoperable zoom buttons, and live buttons disable at bounds.

### Code Quality

- [ ] A-014: Code follows existing control, overlay, preference and palette patterns.
- [ ] A-015: Components stay focused and reuse zoom controls, preset grouping and the duplicate form through composition.
- [ ] A-016: Browser-injected bridge values are narrowed before use.
- [ ] A-017: Named bounds and timing constants document the shared control contract.
- [ ] A-018: Live values update from events without polling.
- [ ] A-019: Comments document cross-file contracts and constraints.
- [ ] A-020: The changed workflows have unit and isolated Playwright coverage.
- [ ] A-021: Web and shell demo specs cover comparable before and after flows for ship.

### Security

- [ ] A-022 R1: The desktop handler rejects unauthorized senders and invalid steps before writing state.

## Notes

- The affected web Playwright checks passed across the broader run and focused reruns. Electron verified live controls and persistence on the Linux test rig.
- Chromium exercised the macOS terminal shortcut dispatch with a macOS platform override. Native macOS menu accelerator interaction remains unverified. The Linux shell demo uses the terminal stepper.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Keep quake opacity under Terminal | The intake leaves the heading to implementation and keeping it preserves the existing category | S:75 R:95 A:80 D:65 |
| 2 | Confident | Keep the legacy URL and route its focus to Terminal text | Existing palette and external links can use the same address | S:80 R:80 A:80 D:65 |
| 3 | Confident | Use a side card at wide widths with an adjacent viewport-fitting placement when space is tight | The chooser must remain usable on touch and narrow viewports | S:65 R:85 A:80 D:65 |

3 assumptions (1 certain, 2 confident, 0 tentative, 0 unresolved).
