# Intake: Uniform Button Sizes Across Top Chrome & Settings

**Change**: 261215-yofq-uniform-button-sizes-chrome-settings
**Created**: 2026-12-15

## Origin

> User reported button-height non-uniformity with a screenshot (`.uploads/261215182109-image.png`) showing Row 1's `UpdateChip` (`updating…`, 28 px) towering over neighboring 24 px controls (`+ Tab ▾`, `>_ {} ://`, `Open ▾`, `⋮`) and Row 2's `PaneSegment` (`28px`) taller than adjacent 24 px verb icons (`🔗`, `↗`), noting that the same non-uniformity appears across the Settings page too. User confirmed kicking off directly with `/fab-proceed` to unify Top Chrome (`24px`), Settings (`28px` fine / `40px` coarse), and the remaining `variant: "chip"` misuses in `cron-list.tsx` / `operator-activity.tsx`.

## Why

Six different button heights (`20px`, `22px`, `24px`, `26px`, `28px`, `33px`) currently sit side by side across the top bars and the Settings overlay:

1. **Row 1 allowlist drift**: `.rk-terminal-tools` in `app/frontend/src/globals.css` only downsized a hardcoded list of `aria-label` / `data-testid` selectors (`new-split`, `surface-toggles`, `Refresh page`, `Open settings`, `More controls`, `Open in…`) to `24px` (outer) / `22px` (inner segments). Every other Row 1 right-cluster control (`UpdateChip` + its dismiss `×`, `WhatsNewButton`, `BoardAutofitToggle`, `SplitControl` on Board routes, `LayoutChip`, `CopyLinkButton`) stayed at `28px`, visibly sticking out 4 px above its neighbors.
2. **Row 2 / Split TTY `PaneSegment` mismatch**: `PaneSegment` (`app/frontend/src/components/pane-segment.tsx`) rendered `h-7` (`28px`, with `26×26px` inner buttons) in Row 2 (`inToolbar`) and `h-[26px]` in split tile headers, while every adjacent verb button (`CopyLinkButton variant="verb"`, `PopOutButton`, `TtyOverflowMenu`, `Expand`, `Close`) is `24×24px` (`VERB_BUTTON_BASE`).
3. **Settings page height fragmentation & `variant: "chip"` misuse**: Three Settings files (`settings-remote-other-hosts.tsx`, `settings-remote-this-host.tsx`, `settings-openai-mcp.tsx`) — plus `cron-list.tsx` and `operator-activity.tsx` — used `controlClass({ variant: "chip" })`, which is the mobile bottom-bar keyboard keycap (`KBD_BASE`: `min-h-[33px] min-w-[35px] px-1 py-0`, 33 px tall with 4 px horizontal padding!). Meanwhile, sibling controls on the same Settings panels mixed `28px` (`variant: "confirm"` / `variant: "icon"`), `26px` (five separate hand-typed `px-2 py-1 text-xs` copies with no `coarse:` floor), `24px` (`ZOOM_STEP_BUTTON_CLASS` sitting right beside a `26px` `Reset` button), `22px`/`26px`/`30px` (Shortcuts panel), and `20px` (Autostart `Refresh`).

## What Changes

### 1. Universal `24px` Height Axis for Row 1 (`.rk-terminal-tools`)

- **`app/frontend/src/globals.css`**:
  - Replace the brittle per-`aria-label` allowlist inside `.rk-terminal-tools` with universal rules scoped to Row 1 bar controls (excluding nested `[role="menu"]` / `[role="dialog"]` popups so `28px` overflow-menu steppers remain `28px`):
    - Any bar-height control (`[class*="h-[28px]"]`, `[data-testid="surface-toggles"] > span`, `[data-testid="new-split"]`) inside `.rk-terminal-tools` (excluding `[role="menu"] *`) resolves to `height: 24px;` (on fine pointers; coarse keeps its touch floor).
    - Any bar-width square icon button (`[class*="w-[28px]"]` inside `.rk-terminal-tools`, excluding `[role="menu"] *`) resolves to `width: 24px;`.
    - Any inner segment inside a bordered bar wrapper (`[class*="h-[26px]"]`, `[data-testid="surface-toggles"] button`, `[data-testid="new-split"] button`, `button[aria-label^="Open in"]` inside `.rk-terminal-tools`, excluding `[role="menu"] *`) resolves to `height: 22px;`.
  - Result: `UpdateChip` (including its `updating…` and dismiss `×` buttons), `WhatsNewButton`, `BoardAutofitToggle`, `SplitControl`, `LayoutChip`, `OpenButton`, `NewSplitButton`, `SurfaceToggleGroup`, `RefreshButton`, `SettingsGearButton`, and `More controls` all sit on the exact same **`24px`** height line in Row 1, with zero changes to `control.tsx`'s literal Tailwind classes or `/__controls` gallery baselines.

### 2. Uniform `24px` `PaneSegment` in Row 2 & Split TTY Tile Headers

- **`app/frontend/src/components/pane-segment.tsx`**:
  - Unify `PaneSegment` outer height to `h-[24px]` (`coarse:h-[28px]`) in BOTH Unified Row 2 (`inToolbar`) and Split TTY tile headers, with inner buttons sized `h-[22px] w-[24px] coarse:h-[26px] coarse:w-[26px]` (keeping WCAG 2.2 SC 2.5.8 24 px width while matching the `24px` outer height of Row 1's `[>_ {} ://]` and every adjacent `VERB_BUTTON_BASE` button: `CopyLink`, `PopOut`, `TtyOverflowMenu`, `Expand`, `Close`).
  - Update `app/frontend/tests/e2e/minimal-ui.spec.ts` (which asserted `pane-segment` height `28px`) to assert `24px` and uniform height parity with adjacent Row 2 buttons.

### 3. Canonical `28px` Fine / `40px` Coarse Settings Control Scale

- **Shared Settings control helpers** (`app/frontend/src/components/settings-controls.ts` or exported from `settings-agents-shared.tsx` / `controls.ts` — keep `control.tsx` and `/__controls` gallery baselines untouched):
  - `SETTINGS_BTN_BASE`: `inline-flex items-center justify-center gap-1.5 h-[28px] coarse:h-[40px] px-2.5 rounded border text-xs leading-none transition-colors shrink-0` (plus unified disabled recipe `disabled:opacity-40 disabled:cursor-not-allowed`).
  - Tone presets built on `SETTINGS_BTN_BASE` + `INPUT_FOCUS`:
    - `settingsButtonClass` (neutral): `border-border text-text-secondary hover:border-text-secondary hover:text-text-primary disabled:hover:border-border disabled:hover:text-text-secondary`
    - `settingsPrimaryButtonClass` (primary accent): `border-accent text-accent hover:bg-accent/10 disabled:hover:bg-transparent`
    - `settingsDangerButtonClass` (destructive): `border-signal-red text-signal-red hover:bg-signal-red/10 disabled:hover:bg-transparent`
  - `SETTINGS_TOGGLE_BASE`: `inline-flex items-center justify-center gap-1.5 h-[28px] coarse:h-[40px] px-2.5 rounded border text-xs leading-none transition-colors` (passed as `base:` to `controlClass({ variant: "toggle", base: SETTINGS_TOGGLE_BASE, pressed })`).
  - `SETTINGS_INPUT_H`: `h-[28px] coarse:h-[40px]` so inline text inputs and selects sitting beside Settings buttons align to the exact same `28px` / `40px` baseline.
- **Migrate every Settings panel & fix `variant: "chip"` misuses**:
  - `app/frontend/src/components/settings-remote-other-hosts.tsx`: replace `controlClass({ variant: "chip" })` (`33px` keycap!) with `settingsButtonClass` (`28px`/`40px`), and `toggleClass` base with `SETTINGS_TOGGLE_BASE` (`28px`/`40px`), matching the inline `variant: "confirm"` (`28px`/`40px`) buttons already in that file.
  - `app/frontend/src/components/settings-remote-this-host.tsx`: replace `controlClass({ variant: "chip" })` with `settingsButtonClass`, and `btnClass` toggle base with `SETTINGS_TOGGLE_BASE`.
  - `app/frontend/src/components/settings-openai-mcp.tsx`: replace `controlClass({ variant: "chip" })` with `settingsButtonClass`.
  - `app/frontend/src/components/settings-dialog.tsx`:
    - `modeButton` (Theme `System`/`Light`/`Dark`) & appearance toggle buttons → `SETTINGS_TOGGLE_BASE`.
    - `ZOOM_STEP_BUTTON_CLASS` (`−` / `+`) → `controlClass({ variant: "icon", glint: false })` (`28×28` fine / `40×40` coarse), matching `ZOOM_RESET_BUTTON_CLASS` → `settingsButtonClass` (`28px`/`40px`) on the same line!
    - Notifications `actionBtn` → `settingsButtonClass`.
  - `app/frontend/src/components/settings-strip-prefs.tsx`: motion toggle buttons → `SETTINGS_TOGGLE_BASE`.
  - `app/frontend/src/components/settings-agents-shared.tsx` & `settings-agents-panel.tsx`: unify `smallButtonClass`, `primaryButtonClass`, `dangerButtonClass`, `roleSelectBase`, and toggle buttons onto `28px`/`40px`.
  - `app/frontend/src/components/settings-all-panel.tsx`: `Reset` / action buttons → `settingsButtonClass` (`28px`/`40px`), matching inputs/selects.
  - `app/frontend/src/components/settings-autostart-row.tsx`: `Refresh` button → `settingsButtonClass` (`28px`/`40px`).
  - `app/frontend/src/components/settings-shortcuts-panel.tsx`: align platform toggle, search input, `Reset` / `Add` / `Cancel` / `Reset all` action buttons onto the `28px`/`40px` height axis.
  - `app/frontend/src/components/cron-list.tsx` & `app/frontend/src/components/operator-activity.tsx`: replace the last two non-keyboard misuses of `controlClass({ variant: "chip" })` (`+ New entry`, `Wake`) with `settingsButtonClass` (`28px`/`40px`, with `rk-glint` preserved if desired) so `variant: "chip"` belongs exclusively to the mobile bottom-bar keyboard (`bottom-bar.tsx`).

## Affected Memory

- `hexokit/ui/top-bar`: (modify) Note universal `.rk-terminal-tools` `24px` outer / `22px` inner segment scaling for all Row 1 controls (including `UpdateChip`, `WhatsNewButton`, `BoardAutofitToggle`, `SplitControl`, `LayoutChip`) and `24px` `PaneSegment` alignment with Row 2 verb buttons.
- `hexokit/ui/dialogs-and-state`: (modify) Document the canonical `28px` fine / `40px` coarse Settings button, toggle, stepper, and input height scale (`settings-controls.ts`) and retirement of `variant: "chip"` outside `bottom-bar.tsx`.
- `hexokit/ui/visual-design`: (modify) Clarify `variant: "chip"` is strictly bottom-bar keyboard keycaps while Settings / inline action buttons use the `28px`/`40px` bar-height scale.

## Impact

- **Frontend CSS & components**:
  - `app/frontend/src/globals.css`
  - `app/frontend/src/components/pane-segment.tsx`
  - `app/frontend/src/components/settings-controls.ts` *(new shared helper)*
  - `app/frontend/src/components/settings-dialog.tsx`
  - `app/frontend/src/components/settings-remote-other-hosts.tsx`
  - `app/frontend/src/components/settings-remote-this-host.tsx`
  - `app/frontend/src/components/settings-openai-mcp.tsx`
  - `app/frontend/src/components/settings-strip-prefs.tsx`
  - `app/frontend/src/components/settings-agents-shared.tsx`
  - `app/frontend/src/components/settings-agents-panel.tsx`
  - `app/frontend/src/components/settings-all-panel.tsx`
  - `app/frontend/src/components/settings-autostart-row.tsx`
  - `app/frontend/src/components/settings-shortcuts-panel.tsx`
  - `app/frontend/src/components/cron-list.tsx`
  - `app/frontend/src/components/operator-activity.tsx`
- **Tests & Demo**:
  - Unit tests verifying button height classes across affected components (`top-bar`, `pane-segment`, `settings-*`).
  - E2E tests (`minimal-ui.spec.ts`, `settings-*.spec.ts`, `control-gallery.spec.ts`) verifying rendered bounding-box height parity in Row 1 (including `UpdateChip`), Row 2 (`PaneSegment` vs `CopyLink`/`PopOut`/`▾`), and Settings tabs.
  - `just demo` Before/After web recording (`app/frontend/tests/demo/uniform-button-sizes.demo.ts`) showing Row 1 (with live `UpdateChip`), Row 2, and Settings (General + Hosts + Agents) before vs after.

## Open Questions

None — button height scales (`24px` Row 1 + Row 2 chrome, `28px` fine / `40px` coarse Settings) and scope (including `cron-list.tsx` / `operator-activity.tsx`) were confirmed directly by the user.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Scale all Row 1 `.rk-terminal-tools` controls uniformly via CSS (`24px` outer, `24×24` square icons, `22px` inner segments, excluding `[role="menu"] *`) rather than a per-control `aria-label` allowlist | Fixes `UpdateChip` (`28px` → `24px`) and prevents drift on every Row 1 control (`WhatsNew`, `BoardAutofit`, `SplitControl`, `LayoutChip`) without churning `control.tsx` or `/__controls` baselines | S:95 R:95 A:95 D:95 |
| 2 | Certain | Unify `PaneSegment` outer height to `24px` (`h-[24px]`, inner buttons `h-[22px] w-[24px]`) in both Unified Row 2 and Split TTY tile headers | Matches adjacent `24×24px` `VERB_BUTTON_BASE` buttons (`CopyLink`, `PopOut`, `▾`) and Row 1's `24px` segmented controls while preserving WCAG 24 px button width | S:95 R:95 A:95 D:95 |
| 3 | Certain | Standardize all Settings action buttons, toggles, steppers, and inline inputs/selects onto one canonical `28px` fine / `40px` coarse scale via shared helpers in `settings-controls.ts` | Eliminates the 6 colliding heights (`20/22/24/26/28/33px`) across Settings and aligns with `--ctl-h-bar`, `variant: "confirm"`, and `variant: "icon"` | S:95 R:90 A:95 D:95 |
| 4 | Certain | Retire `controlClass({ variant: "chip" })` from Settings (`settings-remote-other-hosts`, `settings-remote-this-host`, `settings-openai-mcp`), `cron-list.tsx`, and `operator-activity.tsx` | User confirmed fixing the non-keyboard `variant: "chip"` (`33px` keycap) misuses so `chip` stays strictly bottom-bar keyboard keycaps | S:95 R:95 A:95 D:95 |
| 5 | Confident | Keep `control.tsx` literal class compositions unchanged so `/__controls` gallery PNG baselines require no unrelated regeneration | Only Settings/Row 1/Row 2 consumers change; `Control` primitive variants (`icon`, `chip`, `toggle`, `segment`, `menu-row`, `wide`, `confirm`) retain their documented contracts | S:85 R:95 A:90 D:90 |

5 assumptions (4 certain, 1 confident, 0 tentative, 0 unresolved).
