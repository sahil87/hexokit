# Plan: Uniform Button Sizes Across Top Chrome & Settings

**Change**: 261215-yofq-uniform-button-sizes-chrome-settings
**Intake**: `intake.md`

## Requirements

### UI / Top Chrome: Uniform 24 px Row 1 & Row 2 Button Height

#### R1: Universal 24 px Scaling for All Row 1 `.rk-terminal-tools` Controls
Every control rendered in desktop Row 1's `.rk-terminal-tools` right cluster (`NewSplitButton`, `SurfaceToggleGroup`, `OpenButton`, `UpdateChip` including its `updating…` and dismiss `×` buttons, `WhatsNewButton`, `BoardAutofitToggle`, `SplitControl`, `LayoutChip`, `CopyLinkButton`, `RefreshButton`, `SettingsGearButton`, `More controls`) SHALL render at a uniform `24px` outer height (`24×24px` for square icon controls, `22px` for inner segments inside bordered wrappers) on fine pointers without per-`aria-label` allowlists, while leaving nested `[role="menu"]` popups untouched at their `28px` menu scale.

- **GIVEN** a desktop route with Row 1 rendered and a qualifying `UpdateChip` (resting or `updating…`) visible alongside `+ Tab ▾`, surface toggles, `Open ▾`, `Refresh`, and `⋮`
- **WHEN** the bounding boxes of all Row 1 right-cluster controls are measured
- **THEN** every control (including `UpdateChip` and its dismiss `×`) has an outer height of `24px` (±1 px)
- **AND** opening `More controls` (`⋮`) still renders `28×28px` stepper buttons inside the menu.

#### R2: Uniform 24 px `PaneSegment` Matching Row 2 & Split TTY Verb Buttons
`PaneSegment` (`app/frontend/src/components/pane-segment.tsx`) SHALL render at `24px` outer height (`h-[24px] coarse:h-[28px]`, with inner split/close buttons `h-[22px] w-[24px] coarse:h-[26px] coarse:w-[26px]`) in both Unified Row 2 (`inToolbar`) and Split TTY tile headers so it matches adjacent `24×24px` `VERB_BUTTON_BASE` buttons (`CopyLink`, `PopOut`, `TtyOverflowMenu`, `Expand`, `Close`) while preserving the 24 px WCAG target width.

- **GIVEN** a desktop terminal tab in solo mode (Unified Row 2) or split mode (Split TTY tile header)
- **WHEN** `PaneSegment` renders beside `CopyLinkButton`, `PopOutButton`, and `TtyOverflowMenu`
- **THEN** `PaneSegment` has an outer height of `24px` matching every adjacent verb button
- **AND** each inner button retains a rendered width ≥ `24px`.

### UI / Settings & Inline Actions: Canonical 28 px Fine / 40 px Coarse Control Scale

#### R3: Shared Settings Control Helper (`settings-controls.ts`)
A shared module `app/frontend/src/components/settings-controls.ts` SHALL export canonical `28px` fine / `40px` coarse (`h-[28px] coarse:h-[40px]`) class compositions for Settings action buttons (`settingsButtonClass`, `settingsPrimaryButtonClass`, `settingsDangerButtonClass`), Settings toggles (`SETTINGS_TOGGLE_BASE`), and inline Settings inputs/selects (`SETTINGS_INPUT_H`), composing `INPUT_FOCUS` and the unified disabled recipe without modifying `control.tsx`'s literal variant outputs.

- **GIVEN** any Settings panel importing from `settings-controls.ts`
- **WHEN** action buttons, toggles, steppers, and inline inputs/selects render on fine or coarse pointers
- **THEN** every button, toggle, stepper, and input shares the `28px` fine / `40px` coarse height axis.

#### R4: Uniform 28 px / 40 px Buttons Across All Settings Tabs & Retirement of Non-Keyboard `variant: "chip"`
Every Settings panel (`settings-dialog.tsx`, `settings-remote-other-hosts.tsx`, `settings-remote-this-host.tsx`, `settings-openai-mcp.tsx`, `settings-strip-prefs.tsx`, `settings-agents-shared.tsx`, `settings-agents-panel.tsx`, `settings-all-panel.tsx`, `settings-autostart-row.tsx`, `settings-shortcuts-panel.tsx`) SHALL use the canonical `28px` fine / `40px` coarse scale for its action buttons, toggles, steppers (`ZOOM_STEP_BUTTON_CLASS` → `controlClass({ variant: "icon", glint: false })`), and inline inputs/selects. Non-keyboard misuses of `controlClass({ variant: "chip" })` in Settings, `cron-list.tsx`, and `operator-activity.tsx` SHALL be replaced with `settingsButtonClass` so `variant: "chip"` is used exclusively by `bottom-bar.tsx`.

- **GIVEN** the Settings overlay opened on General, Appearance, Hosts, Agents, Shortcuts, or All Settings
- **WHEN** action buttons, toggles, zoom steppers (`−`/`+`/`Reset`), confirm buttons, and inline inputs render side by side
- **THEN** no button uses `variant: "chip"` (`33px` keycap) or `20px`/`22px`/`24px`/`26px` ad-hoc heights
- **AND** every button and toggle aligns to `28px` on fine pointers (`40px` on coarse).

### Design Decisions

#### Universal `.rk-terminal-tools` Bar-Axis Downscaling
**Decision**: Replace the per-`aria-label` allowlist in `.rk-terminal-tools` (`globals.css`) with universal fine-pointer rules targeting bar-height controls (`[class*="h-[28px]"]`, `[class*="w-[28px]"]`, `[class*="h-[26px]"]`, excluding `[role="menu"] *`) to `24px` outer / `22px` inner segment.
**Why**: Automatically keeps `UpdateChip`, `WhatsNewButton`, `BoardAutofitToggle`, `SplitControl`, `LayoutChip`, and future Row 1 controls at `24px` without brittle allowlists or churning `control.tsx` / `/__controls` gallery baselines.
**Rejected**: Adding `UpdateChip` alone to the allowlist (would leave `WhatsNewButton`, `BoardAutofitToggle`, `SplitControl`, and `LayoutChip` at `28px` and invite repeat drift).
*Introduced by*: 261215-yofq-uniform-button-sizes-chrome-settings

#### Shared `settings-controls.ts` 28 px / 40 px Scale & `variant: "chip"` Scoping
**Decision**: Introduce `settings-controls.ts` (`h-[28px] coarse:h-[40px]` action buttons, toggles, and input height) and replace all non-keyboard `controlClass({ variant: "chip" })` calls across Settings, `cron-list.tsx`, and `operator-activity.tsx`.
**Why**: `variant: "chip"` is the mobile bottom-bar keyboard keycap (`33×35px`, `px-1`); retiring it outside `bottom-bar.tsx` and unifying six colliding Settings heights (`20/22/24/26/28/33px`) onto `28px`/`40px` makes every Settings row and inline action align with `--ctl-h-bar`, `variant: "confirm"`, and `variant: "icon"`.
**Rejected**: Adding a new `Control` primitive variant (would alter `control.tsx` and require `/__controls` screenshot baseline churn for a Settings/inline layout scale).
*Introduced by*: 261215-yofq-uniform-button-sizes-chrome-settings

## Tasks

### Phase 1: Top Chrome Uniformity (24 px)

- [x] T001 [P] Replace the per-control allowlist in `.rk-terminal-tools` in `app/frontend/src/globals.css` with universal fine-pointer `24px` outer / `24×24px` icon / `22px` inner-segment scaling (excluding `[role="menu"] *`), and unify `PaneSegment` outer height to `h-[24px] coarse:h-[28px]` (`h-[22px] w-[24px]` inner buttons) in `app/frontend/src/components/pane-segment.tsx`; update `app/frontend/tests/e2e/minimal-ui.spec.ts` height assertion. <!-- R1, R2 -->

### Phase 2: Canonical Settings Scale (28 px / 40 px)

- [x] T002 Create `app/frontend/src/components/settings-controls.ts` exporting `settingsButtonClass`, `settingsPrimaryButtonClass`, `settingsDangerButtonClass`, `SETTINGS_TOGGLE_BASE`, and `SETTINGS_INPUT_H` on the `28px` fine / `40px` coarse scale, and migrate `app/frontend/src/components/settings-dialog.tsx`, `app/frontend/src/components/settings-strip-prefs.tsx`, `app/frontend/src/components/settings-autostart-row.tsx`, and `app/frontend/src/components/settings-all-panel.tsx`. <!-- R3, R4 -->
- [x] T003 [P] Migrate Hosts, OpenAI MCP, and non-keyboard `variant: "chip"` callers to `settings-controls.ts` (`app/frontend/src/components/settings-remote-other-hosts.tsx`, `app/frontend/src/components/settings-remote-this-host.tsx`, `app/frontend/src/components/settings-openai-mcp.tsx`, `app/frontend/src/components/cron-list.tsx`, `app/frontend/src/components/operator-activity.tsx`). <!-- R4 -->
- [x] T004 [P] Migrate Agents and Shortcuts panels onto the `28px` / `40px` scale (`app/frontend/src/components/settings-agents-shared.tsx`, `app/frontend/src/components/settings-agents-panel.tsx`, `app/frontend/src/components/settings-agent-models.tsx`, `app/frontend/src/components/settings-agent-preset-editor.tsx`, `app/frontend/src/components/settings-agent-preset-forms.tsx`, `app/frontend/src/components/settings-shortcuts-panel.tsx`). <!-- R4 -->

### Phase 3: Verification, E2E & Demo Evidence

- [x] T005 Verify `tsc --noEmit`, `just test-frontend`, affected Playwright E2E specs (adding rendered height-parity assertions for Row 1 including `UpdateChip`, Row 2 `PaneSegment`, and Settings panels), `just build`, and author `app/frontend/tests/demo/uniform-button-sizes.demo.ts` for Before/After PR evidence. <!-- R1, R2, R3, R4 -->

## Acceptance

### Functional Completeness

- [x] A-001 R1: Every Row 1 `.rk-terminal-tools` control — including `UpdateChip` (resting, `updating…`, and dismiss `×`), `WhatsNewButton`, `BoardAutofitToggle`, `SplitControl`, `LayoutChip`, `OpenButton`, `NewSplitButton`, `SurfaceToggleGroup`, `RefreshButton`, `SettingsGearButton`, and `More controls` — renders at `24px` outer height on fine pointers.
- [x] A-002 R2: `PaneSegment` renders at `24px` outer height (with `24px`-wide inner buttons) in both Unified Row 2 and Split TTY tile headers, matching adjacent `CopyLink`, `PopOut`, `TtyOverflowMenu`, `Expand`, and `Close` buttons.
- [x] A-003 R3: `settings-controls.ts` exports the shared `28px` fine / `40px` coarse button, toggle, and input height helpers without altering `control.tsx`'s literal outputs.
- [x] A-004 R4: Every Settings tab (General, Appearance, Hosts, Agents, Shortcuts, All Settings) renders uniform `28px` fine / `40px` coarse action buttons, toggles, zoom steppers, and inline inputs/selects.

### Behavioral Correctness

- [x] A-005 R1: Controls inside `More controls` (`[role="menu"]`) retain their `28px` fine / `40px` coarse menu-stepper geometry (unaffected by `.rk-terminal-tools`).
- [x] A-006 R4: No component outside `bottom-bar.tsx` (and tests/gallery) calls `controlClass({ variant: "chip" })`.

### Scenario Coverage

- [x] A-007 R1: Playwright E2E asserts Row 1 button height parity (including `UpdateChip` at `24px`) and Row 2 `PaneSegment` height parity (`24px` matching `CopyLink`/`PopOut`/`▾`).
- [x] A-008 R4: Unit/E2E tests verify Settings button/toggle/stepper height uniformity across General, Hosts, and Agents.

### Code Quality

- [x] A-009 Pattern consistency: No duplicate hand-typed `px-2 py-1 border border-border rounded text-xs` button recipes remain across Settings panels.
- [x] A-010 Verification gates: `cd app/frontend && npx tsc --noEmit`, `just test-frontend`, affected `just test-e2e` specs, and `just build` pass cleanly.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Scale all Row 1 `.rk-terminal-tools` controls uniformly via CSS (`24px` outer, `24×24` square icons, `22px` inner segments, excluding `[role="menu"] *`) | Prevents Row 1 drift across `UpdateChip`, `WhatsNew`, `BoardAutofit`, `SplitControl`, `LayoutChip` without churning `control.tsx` | S:95 R:95 A:95 D:95 |
| 2 | Certain | Unify `PaneSegment` outer height to `24px` (`h-[24px]`, inner `h-[22px] w-[24px]`) in Row 2 and Split TTY tile headers | Matches adjacent `24×24px` `VERB_BUTTON_BASE` controls while keeping 24 px WCAG width | S:95 R:95 A:95 D:95 |
| 3 | Certain | Standardize all Settings action buttons, toggles, steppers, and inline inputs/selects onto `28px` fine / `40px` coarse via `settings-controls.ts` | Eliminates six colliding heights (`20/22/24/26/28/33px`) across Settings | S:95 R:90 A:95 D:95 |
| 4 | Certain | Retire `controlClass({ variant: "chip" })` outside `bottom-bar.tsx` (Settings, `cron-list.tsx`, `operator-activity.tsx`) | User confirmed fixing non-keyboard `33px` keycap misuses | S:95 R:95 A:95 D:95 |
| 5 | Confident | Keep `control.tsx` literal class compositions unchanged so `/__controls` gallery baselines stay intact | Only consumer compositions and Row 1 CSS scale change | S:85 R:95 A:90 D:90 |

5 assumptions (4 certain, 1 confident, 0 tentative).

## Deletion Candidates

- `app/frontend/src/components/settings-agents-shared.tsx` (`smallButtonClass`, `primaryButtonClass`, `dangerButtonClass`) — thin re-export aliases of `settingsButtonClass` / `settingsPrimaryButtonClass` / `settingsDangerButtonClass` from `settings-controls.ts`; callers in `settings-agent-*.tsx` could import from `settings-controls.ts` directly in a follow-up cleanup.

