# Intake: Widen Settings Agent Columns and Controls for Readability

**Change**: 261211-5fgd-widen-settings-agent-columns
**Created**: 2026-12-11

## Origin

> User uploaded a screenshot of the Settings → Agents tab showing the `MODEL` column in the preset role table (`SearchableModelList` open on `muse` models and native `<select>` rows below it) and requested:
> "There a lot more space available in hexokit's agent section in settings page - lets make this columns (and maybe others) more readable."
> Follow-up confirmation after reviewing the proposed layout adjustments across the Agents tab and other Settings tabs:
> "yes. fix for other Settings tab also. proceed"

## Why

1. **Cramped controls inside a wide Settings stage**:
   - The Settings overlay gives the `Agents` tab the full stage width (no `max-w-3xl` cap), and inside `PresetsSection` the `PresetEditor` column gets `minmax(0, 1fr)` (~800–1300px+ on desktop).
   - However, the controls inside `RoleTable` (`app/frontend/src/components/settings-agent-roles.tsx`) are clamped to tiny hard-coded widths: `max-w-[9rem]` (144px) for `CLI` and `Effort`, `max-w-[12rem]` (192px) for the `Model` `<select>`, closed `SearchableModelList` trigger, and `CustomModelInput`, and `max-w-[16rem]` (256px) for the open `SearchableModelList`.
   - Because the `<table>` is `w-full` while the controls are not `w-full` inside their cells, the table leaves large empty gaps between columns while every row's `Model` box renders at a different, jagged width (`↳ inherit ▾` vs `↳ inherit (gpt-6-astra)` vs `↳ inherit (gpt-5.6-sol)`).

2. **Double truncation in `SearchableModelList` makes similar models indistinguishable**:
   - Each option row in `SearchableModelList` renders two `<span className="truncate">` siblings inside a flex container (`optionName(o)` for the display name and `o.value` for the model ID).
   - Because both spans have `flex-shrink: 1` inside a 256px (`max-w-[16rem]`) listbox, flexbox shrinks both equally (`Muse Spark 1... openrouter/meta/muse...`, `Muse Spark... openrouter/meta/muse-s...`, `Muse Glimm... openrouter/meta/muse-g...`), cutting off both the human-readable display name and the distinguishing model ID tail.
   - Neither the option rows nor the closed trigger button expose a `title` tooltip with the full model label/ID.

3. **Native `<select>` text collides with the dropdown chevron**:
   - `roleSelectBase` (`app/frontend/src/components/settings-agents-shared.tsx`) uses `p-1` (4px padding on all sides, including right) with `border` and `bg-transparent`. When a native `<select>` is clamped below its longest `<option>` width, ~24-character inherited labels such as `↳ inherit (gpt-5.6-luna)` run directly into the browser's native dropdown chevron (`∨`) on the right edge.

4. **Other narrow selects and inputs across the Agents tab and other Settings tabs**:
   - `Machine default` `<select>` (`app/frontend/src/components/settings-agents-panel.tsx`) is capped at `max-w-[16rem]` (256px) even though its options read `None — gig's built-in default (<name>)` and `<name> — <description>`, truncating nearly every preset's description.
   - `Extends` `<select>` (`app/frontend/src/components/settings-agent-preset-editor.tsx`) is capped at `max-w-[16rem]`.
   - In `General`, `Appearance`, and `All settings`, text inputs (`textSettingInputClass` in `app/frontend/src/components/text-setting-core.tsx`) and enum/WM `<select>`s (`ValueSelect` and search input in `app/frontend/src/components/settings-all-panel.tsx`, `GuiWMPicker` in `app/frontend/src/components/gui-wm-picker.tsx`) cap at `max-w-[320px]` despite `ThemePickerList` already using `max-w-[420px]` in the same `PreferenceRow` column.

## What Changes

### 1. Role Table Column Proportions and Full-Width Controls (`app/frontend/src/components/settings-agent-roles.tsx`)

- Proportion the 5 columns of `RoleTable` so compact columns take predictable space and `Model` gets the flexible lion's share of the table width:
  - `Role`: `w-28` (`whitespace-nowrap` on known role cells; unknown-role `<th scope="row">` keeps its 375px-safe `max-w-36 min-[720px]:max-w-48 [overflow-wrap:anywhere]` so the 375px initial-scroll viewport fit test continues to pass).
  - `CLI`: `w-36 min-w-[8rem]`, with `RoleSelect` filling `w-full` (`max-w-[11rem]` cap removed or expanded to fill its cell cleanly).
  - `Model`: flexible wide column (`min-w-[16rem]`), with `<select>`, `SearchableModelList` trigger button, `SearchableModelList` open container, and `CustomModelInput` all using `w-full` so every row in the `Model` column aligns into a clean, uniform rail that expands with the available editor width.
  - `Effort`: `w-32 min-w-[7rem]`, with `RoleSelect` filling `w-full`.
  - `Reset`: `w-14 whitespace-nowrap`.
- Update the inline error wrapper widths under `CLI`, `Model`, and `Effort` cells so error messages wrap within the widened column rather than an artificial `9rem`/`12rem` cap.
- On `UnknownRoleChoice`, keep `w-36 max-w-full` below `720px` (preserving the 375px phone fit where `quick (unknown)` and the repair `<select>` must sit within `role-table-wrap` at `scrollLeft === 0`) and allow `min-[720px]:w-48` on wider viewports; on `UnknownRoleRowView` field cells, relax `max-w-48` to `max-w-48 min-[720px]:max-w-none`.

### 2. Searchable Model List Readability (`app/frontend/src/components/settings-agent-roles.tsx`)

- In `SearchableModelList`:
  - Expand the open combobox container from `max-w-[16rem]` to `w-full` (spanning the full widened `Model` column).
  - Expand the closed trigger button (`modelSelectClass`) to `w-full` and add `title={current ? current.label : (cell.own ?? "")}` so hovering shows the full label/ID.
  - In each listbox option row (`role="option"`):
    - Give the primary label span (`optionName(o)`) `shrink-0` when accompanied by a secondary model ID (`o.kind === "model" && o.name !== o.value`), or `truncate` when alone, so the human-readable model name (`Muse Spark 1.0`, `Muse Glimmer`) is never squeezed by flexbox before the secondary ID (`openrouter/meta/muse-...`).
    - Give the secondary model ID span `min-w-0 flex-1 truncate text-[10px] text-text-secondary/70` so it absorbs any remaining truncation gracefully.
    - Add `title={o.label}` on each option row so hovering always reveals the full `<name> · <id>` text.

### 3. Select Padding and Agent Preset Selects (`app/frontend/src/components/settings-agents-shared.tsx`, `settings-agents-panel.tsx`, `settings-agent-preset-editor.tsx`)

- In `app/frontend/src/components/settings-agents-shared.tsx`:
  - Update `roleSelectBase` from `p-1` to `py-1 pl-2 pr-6` (`bg-transparent text-text-primary py-1 pl-2 pr-6 border border-border rounded text-xs ${INPUT_FOCUS}`) so native `<select>` text never collides with the right-hand dropdown indicator (`∨`), and `SearchableModelList`'s trigger button can override `pr-6` with `px-2 py-1` since it renders its own `▾` span.
- In `app/frontend/src/components/settings-agents-panel.tsx`:
  - Widen `MachineDefaultRow`'s `<select>` (`data-testid="agent-preset-select"`) from `max-w-[16rem]` to `w-full max-w-[32rem]` so `None — gig's built-in default (<name>)` and `<name> — <description>` options are readable.
- In `app/frontend/src/components/settings-agent-preset-editor.tsx`:
  - Widen `ExtendsRow`'s `<select>` from `max-w-[16rem]` to `w-full max-w-[24rem]`.

### 4. Wider Controls on Other Settings Tabs (`app/frontend/src/components/text-setting-core.tsx`, `settings-all-panel.tsx`, `gui-wm-picker.tsx`)

- Widen the standard Settings input/select cap from `max-w-[320px]` to `max-w-[420px]` (matching `ThemePickerList`'s `max-w-[420px]` in `PreferenceRow`):
  - `textSettingInputClass` in `app/frontend/src/components/text-setting-core.tsx`: `max-w-[320px]` → `max-w-[420px]`.
  - `ValueSelect` `<select>` and the search `<input>` in `app/frontend/src/components/settings-all-panel.tsx`: `max-w-[320px]` → `max-w-[420px]`.
  - `GuiWMPicker` `<select>` in `app/frontend/src/components/gui-wm-picker.tsx`: `max-w-[320px]` → `max-w-[420px]`.

## Affected Memory

- `run-kit/ui/dialogs-and-state`: (modify) Update Settings preference-row input cap (`420 px`) and Agents role-table / model-picker layout notes.

## Impact

- `app/frontend/src/components/settings-agents-shared.tsx`
- `app/frontend/src/components/settings-agent-roles.tsx`
- `app/frontend/src/components/settings-agent-preset-editor.tsx`
- `app/frontend/src/components/settings-agents-panel.tsx`
- `app/frontend/src/components/text-setting-core.tsx`
- `app/frontend/src/components/settings-all-panel.tsx`
- `app/frontend/src/components/gui-wm-picker.tsx`
- Unit tests in `app/frontend/src/components/settings-agent-presets.test.tsx` and e2e tests in `app/frontend/tests/e2e/settings-agents.spec.ts`
- PR visual evidence via `just demo`

## Open Questions

None.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Widen the `Model` column in `RoleTable` to take the flexible remaining width while `Role`, `CLI`, `Effort`, and `Reset` use compact column widths and `w-full` controls | Discussed with user after inspecting the screenshot; eliminates empty table gaps and jagged per-row control widths | S:95 R:95 A:95 D:95 |
| 2 | Certain | Prevent double truncation in `SearchableModelList` by keeping the model display name `shrink-0` when paired with a model ID and letting the secondary ID span take `min-w-0 flex-1 truncate`, plus `title` attributes | Directly fixes the `Muse Spark 1... openrouter/meta/muse...` truncation shown in the user's screenshot | S:95 R:95 A:95 D:95 |
| 3 | Certain | Increase right padding on `roleSelectBase` (`py-1 pl-2 pr-6`) and widen `Machine default` (`max-w-[32rem]`) and `Extends` (`max-w-[24rem]`) selects | Directly fixes the `)` / `∨` chevron collision shown in the screenshot and makes preset descriptions readable | S:95 R:95 A:95 D:95 |
| 4 | Certain | Widen `max-w-[320px]` inputs and selects across other Settings tabs (`textSettingInputClass`, `ValueSelect`, `SettingsAllPanel` search, `GuiWMPicker`) to `max-w-[420px]` | User explicitly confirmed: "yes. fix for other Settings tab also. proceed" | S:95 R:95 A:95 D:95 |
| 5 | Certain | Preserve 375px mobile viewport fit for `role-table-wrap` and unknown-role repair controls (`w-36` below `720px`, `min-[720px]:w-48` above) | Required by existing Playwright e2e test `settings-agents.spec.ts` and documented mobile contract | S:90 R:95 A:95 D:95 |

5 assumptions (5 certain, 0 confident, 0 tentative, 0 unresolved).
