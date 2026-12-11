# Plan: Widen Settings Agent Columns and Controls for Readability

**Change**: 261211-5fgd-widen-settings-agent-columns
**Intake**: `intake.md`

## Requirements

### Settings UI: Agent Role Table and Model Picker Readability

#### R1: Proportional Role Table Columns and Full-Width Cell Controls
In `app/frontend/src/components/settings-agent-roles.tsx`, `RoleTable` MUST proportion its columns so `Role` (`w-28`), `CLI` (`w-36 min-w-[8rem]`), `Effort` (`w-32 min-w-[7rem]`), and `Reset` (`w-14`) take compact widths while `Model` (`min-w-[16rem]`) takes the remaining flexible width of the table. The interactive controls inside `CLI` (`RoleSelect`), `Model` (`<select>`, `SearchableModelList` trigger and open container, `CustomModelInput`), and `Effort` (`RoleSelect`) MUST fill their column width (`w-full`) rather than clamping to `max-w-[9rem]`, `max-w-[12rem]`, or `max-w-[16rem]`. Known role cells MUST use `whitespace-nowrap`, while `UnknownRoleRowView` and `UnknownRoleChoice` MUST keep `w-36` / `max-w-36` below `720px` so the unknown-role label, repair `<select>`, note, and Apply button fit within `role-table-wrap` at `scrollLeft === 0` on a 375px viewport, expanding to `min-[720px]:w-48` / `min-[720px]:max-w-48` on wider viewports.

- **GIVEN** the Settings dialog is open on the `Agents` tab at a desktop viewport (e.g., 1280×800)
- **WHEN** `PresetEditor` renders `RoleTable`
- **THEN** the `Model` column expands to use the available editor width and every row's `CLI`, `Model`, and `Effort` control fills its column width uniformly
- **AND** on a 375×812 phone viewport, `role-table-wrap` scrolls horizontally without page overflow and an unknown role's label, repair select, note, and Apply button still fit inside `role-table-wrap` at `scrollLeft === 0`

#### R2: Non-Colliding Searchable Model Options and Tooltips
In `app/frontend/src/components/settings-agent-roles.tsx`, `SearchableModelList` MUST render its closed trigger button and open combobox wrapper at `w-full` of the `Model` cell. Each option row in the open listbox that displays both a model display name (`optionName(o)`) and a distinct model ID (`o.kind === "model" && o.name !== o.value`) MUST give the display-name span `shrink-0` (or `truncate` when no secondary ID is shown) and the secondary model-ID span `min-w-0 flex-1 truncate`, so flexbox never shrinks the human-readable display name (`Muse Spark 1.0`, `Muse Glimmer`) before the model ID. Both the closed trigger button and each listbox option row MUST carry a `title` attribute with the full option label (`current ? current.label : (cell.own ?? "")` on the trigger; `o.label` on each option row).

- **GIVEN** a CLI with more than 30 models whose entries have both `label` and `id` (e.g., `Muse Spark 1.0` / `openrouter/meta/muse-spark-1.0`)
- **WHEN** the user opens `SearchableModelList` for a role
- **THEN** the combobox and listbox span the full width of the `Model` column, each option's display name renders with `shrink-0` so it is not double-truncated alongside the ID, and hovering any option or the closed trigger reveals the full `o.label` via `title`

#### R3: Native Select Chevron Clearance and Agent Preset Select Widths
In `app/frontend/src/components/settings-agents-shared.tsx`, `roleSelectBase` MUST use `py-1 pl-2 pr-6` instead of `p-1` so native `<select>` labels never collide with the right-hand dropdown indicator (`∨`), while `SearchableModelList`'s custom trigger button uses `px-2 py-1` alongside its own `▾` glyph. In `app/frontend/src/components/settings-agents-panel.tsx`, `MachineDefaultRow`'s `<select>` (`data-testid="agent-preset-select"`) MUST use `w-full max-w-[32rem]`. In `app/frontend/src/components/settings-agent-preset-editor.tsx`, `ExtendsRow`'s `<select>` MUST use `w-full max-w-[24rem]`.

- **GIVEN** the Settings dialog is open on the `Agents` tab
- **WHEN** `MachineDefaultRow`, `ExtendsRow`, and `RoleTable` native `<select>`s render
- **THEN** `roleSelectBase` reserves `pr-6` right padding so selected text does not overlap the native dropdown chevron, `Machine default` expands up to `32rem`, and `Extends` expands up to `24rem`

### Settings UI: Input and Select Widths Across Other Tabs

#### R4: 420px Control Cap on Preference Rows and All-Settings Controls
In `app/frontend/src/components/text-setting-core.tsx` (`textSettingInputClass`), `app/frontend/src/components/settings-all-panel.tsx` (`ValueSelect` and the search input), and `app/frontend/src/components/gui-wm-picker.tsx` (`GuiWMPicker` `<select>`), the control width cap MUST be `max-w-[420px]` instead of `max-w-[320px]`, matching `ThemePickerList`'s `max-w-[420px]` in `PreferenceRow`.

- **GIVEN** the Settings dialog is open on `General`, `Appearance`, or `All settings`
- **WHEN** text inputs, enum selects, the `gui.wm` select, or the All-settings filter input render
- **THEN** each control uses `w-full max-w-[420px]`

## Tasks

### Phase 1: Core Implementation

- [x] T001 [P] Update `roleSelectBase` padding (`py-1 pl-2 pr-6`) in `app/frontend/src/components/settings-agents-shared.tsx`, widen `MachineDefaultRow` `<select>` to `w-full max-w-[32rem]` in `app/frontend/src/components/settings-agents-panel.tsx`, and widen `ExtendsRow` `<select>` to `w-full max-w-[24rem]` in `app/frontend/src/components/settings-agent-preset-editor.tsx` <!-- R3 -->
- [x] T002 [P] Proportion `RoleTable` columns (`Role` `w-28`, `CLI` `w-36 min-w-[8rem]`, `Model` flexible `min-w-[16rem]`, `Effort` `w-32 min-w-[7rem]`, `Reset` `w-14`), make `CLI`/`Model`/`Effort` controls `w-full`, preserve 375px unknown-role repair fit (`w-36 min-[720px]:w-48`), and update `SearchableModelList` in `app/frontend/src/components/settings-agent-roles.tsx` so display names use `shrink-0` when paired with an ID and both trigger and options carry `title` <!-- R1 --> <!-- R2 -->
- [x] T003 [P] Widen `max-w-[320px]` to `max-w-[420px]` in `app/frontend/src/components/text-setting-core.tsx`, `app/frontend/src/components/settings-all-panel.tsx`, and `app/frontend/src/components/gui-wm-picker.tsx` <!-- R4 -->

### Phase 2: Verification & Tests

- [x] T004 Update unit tests in `app/frontend/src/components/settings-agent-presets.test.tsx` and e2e tests in `app/frontend/tests/e2e/settings-agents.spec.ts` to verify widened `Model` column geometry, `SearchableModelList` non-shrinking display names and `title` attributes, and 375px mobile fit <!-- R1 --> <!-- R2 --> <!-- R3 --> <!-- R4 --> <!-- rework: use nameSpan.parentElement! so firstModelOption is HTMLElement for within(...) -->

## Acceptance

### Functional Completeness

- [x] A-001 R1: `RoleTable` in `app/frontend/src/components/settings-agent-roles.tsx` proportions `Role`, `CLI`, `Model`, `Effort`, and `Reset` columns and renders full-width (`w-full`) controls in `CLI`, `Model`, and `Effort` cells
- [x] A-002 R2: `SearchableModelList` in `app/frontend/src/components/settings-agent-roles.tsx` renders at `w-full`, keeps the model display name un-shrunk (`shrink-0`) when paired with a secondary model ID, and provides `title` attributes on both the closed trigger and option rows
- [x] A-003 R3: `roleSelectBase` uses `py-1 pl-2 pr-6`, `MachineDefaultRow` `<select>` uses `w-full max-w-[32rem]`, and `ExtendsRow` `<select>` uses `w-full max-w-[24rem]`
- [x] A-004 R4: `textSettingInputClass`, `ValueSelect`, `SettingsAllPanel` search input, and `GuiWMPicker` `<select>` use `max-w-[420px]`

### Behavioral Correctness

- [x] A-005 R1: On a 375×812 phone viewport, `role-table-wrap` scrolls horizontally with zero document overflow and unknown-role repair elements still fit inside `role-table-wrap` at `scrollLeft === 0`
- [x] A-006 R2: On a desktop viewport, the `Model` column and open `SearchableModelList` expand well beyond the old 192px/256px caps

### Scenario Coverage

- [x] A-007 R2: Unit tests in `app/frontend/src/components/settings-agent-presets.test.tsx` and e2e tests in `app/frontend/tests/e2e/settings-agents.spec.ts` verify the searchable model list's `title` attributes, display-name non-truncation class (`shrink-0`), and desktop column width

### Code Quality

- [x] A-008 Pattern consistency: Changes follow existing Tailwind class conventions and component patterns in `app/frontend/src/components/`
- [x] A-009 No unnecessary duplication: Shared constants (`roleSelectBase`, `textSettingInputClass`) are updated in place without duplicating styles
- [x] A-010 Type safety: Frontend TypeScript compilation (`tsc --noEmit`) passes with no errors and no `as` casts added
- [x] A-011 Test intent comments: Any added or modified Playwright `test()` in `app/frontend/tests/e2e/settings-agents.spec.ts` carries an accurate JSDoc `Proves:` and `Steps:` comment

## Notes

- Check items as you review: `- [x]`
- All acceptance items must pass before `/fab-continue` (hydrate)
- If an item is not applicable, mark checked and prefix with **N/A**: `- [x] A-NNN **N/A**: {reason}`

## Deletion Candidates

- `None — this change updates existing layout classes and shared style constants in place without making existing code redundant`

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Override `pr-6` with `px-2 py-1` on `SearchableModelList`'s closed `<button>` trigger | `SearchableModelList`'s button renders its own `<span>▾</span>` child, so it does not need native `<select>` chevron right padding | S:90 R:95 A:95 D:95 |

1 assumptions (1 certain, 0 confident, 0 tentative).
