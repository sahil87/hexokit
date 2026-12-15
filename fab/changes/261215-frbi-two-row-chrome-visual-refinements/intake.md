# Intake: Two-Row Desktop Chrome Visual Refinements (1A + 2A + 3A)

**Change**: 261215-frbi-two-row-chrome-visual-refinements
**Created**: 2026-12-15

## Origin

> Another design study for visual refinements after the recent change of reducing the number of rows near the top. Some obvious issues:
> - No visual indication of which host is active in the square selector area.
> - Something off when two surfaces are active.
> - This square separation looks strange.
>
> User reviewed the interactive design study (`docs/wiki/two-row-chrome-refinements-studies.html`) and approved the recommended combination: "All recommended seem good. rebase to latest and proceed with teh changes" — locking **1A + 2A + 3A**.

## Why

PR #1403 (`261215-h889-two-row-desktop-chrome`) consolidated desktop chrome into two rows (32 px Row 1 + 36 px Row 2), but left three immediately visible visual regressions in live Electron and browser use:

1. **Invisible active host square (CSS custom-property IACVT bug)**: `.rk-strip-sq-on` references `var(--rk-strip-bg)` and `var(--rk-strip-ring)`, which are defined only on Row 1's `.rk-strip`. Moving `HostSquares` into Row 2's `SidebarHead` left both variables undefined, causing CSS to invalidate the entire `box-shadow` declaration (eliminating the active ring, the low-contrast `--rk-sq-outline` on the active square, and the `.rk-strip-sq-dot` waiting-badge halo). With multiple similar host colors (e.g. adjacent purple/lavender hosts), users cannot tell which host is active. Even with the variables restored, `compactGap` (`5px`) crowds a `3.5px` ring spread and `SidebarHead`'s `overflow-hidden` clips ring bleed near fold thresholds.
2. **Multi-surface header duplication, orphaned divider, and spatial misattribution**: At `arity === 1` (solo `tty`), Row 2's `TerminalHeading` cleanly absorbs the hidden `tty` tile header. When a second surface opens (`tty + code`, `tty + web`, or `tty + @N/tty`), `SurfaceLayout` un-hides the full 35 px `tty` tile header while Row 2 *still* renders the full `TerminalHeading`:
   - `TerminalHeading`'s `4% · 95 t/s` usage block unconditionally draws `border-r border-border pr-[14px]` even though `paneActions` (`[◫][⊟][⊠] [↗]`) disappears at `arity >= 2`, leaving an orphaned vertical divider `|` at the right edge of Row 2.
   - Agent icon/name, model (`gemini-4-neon`), context %, speed, and folder duplicate directly on top of the `tty` tile header 6 px below.
   - `4% · 95 t/s` floats at the far right of Row 2 directly above the `Code` tile (spatial misattribution).
   - The 50%-width split `tty` tile header keeps `ctxBar` + `tokens` + `tps` visible at ~600 px, crushing `gemini-4-neon` down to `✦ g..`.
   - Closing `tty` to view `code` or `web` solo flips `showAgentTab` to `false`, abruptly shifting Row 2 back to the legacy centered `Tab: name ▾` + breadcrumb layout.
   - The `▦` layout template chip is buried in `More controls` (`menuOnly: showAgentTab`) even when 2+ surfaces are active.
3. **Misaligned 4-way corner junction ("square separation")**: `SidebarHead` in `twoRowDesktop` added `border-r border-border` at `sidebarWidth + STAGE_PADDING_PX (6) + STAGE_COLUMN_GAP_PX (6) = sidebarWidth + 12px`, meeting Row 2's full-width `border-b` right above the 6 px chrome stage gap and the rounded-md terminal tile corner (`rounded-md` curving inward to `+18px`). Meanwhile, sidebar controls (`Conductors | Operators 8`, `WORK` filter) end at `sidebarWidth + 6px`, creating a 6 px vertical-edge step and a rigid `┴` spreadsheet crosshair hovering over floating rounded cards.

## What Changes

### 1. Active Host Square Indicator — Option 1A (`globals.css`, `host-squares.tsx`, `top-bar.tsx`, `lib/shell-strip.ts`)

- Define fallback/scoped `--rk-strip-bg` (`var(--color-bg-chrome)`) and `--rk-strip-ring` (`var(--color-text-primary)`) directly on `.rk-host-squares` (and set `--rk-strip-bg: chrome` inline on `.rk-host-squares` in `HostSquares`) so `.rk-strip-sq-on`, `.rk-strip-sq-lifted`, and `.rk-strip-sq-dot` render identically inside Row 2 `SidebarHead` as well as Row 1 `.rk-strip`.
- In `SidebarHead` (`compactGap` / compact mode):
  - Use a tighter active ring geometry (`1.5px` moat + `1.5px` stroke = `3px` spread: `0 0 0 1.5px var(--rk-strip-bg), 0 0 0 3px var(--rk-strip-ring)`) inside a `6px` gap (`gap-[6px]`) with `16px` squares (`rk-strip-sq-compact`: `16px × 16px`, `border-radius: 3.5px`, matching pitch `22px` so 6 hosts + `+` still fit comfortably in `220–240px` sidebars with balanced `3px` neighbor air).
  - Reserve `4px` horizontal ring-bleed margin (`bleedPx = 4` on each side, i.e., `8px` total) inside `computeVisibleHostSquares` (defaulting to the compact square/gap constants when passed from `SidebarHead`) and remove `overflow-hidden` clipping of the ring bleed on `SidebarHead` (using `px` budget so squares fold before ever reaching the container edge, while keeping `min-w-0` on the wrapper).
  - Update drag pitch calculation in `HostSquares` and `dragTarget` so `compactGap` drag reorder tracks the `22px` (`16 + 6`) compact pitch accurately.

### 2. Multi-Surface Tab vs Tile Ownership — Option 2A (`app.tsx`, `top-bar.tsx`, `minimal-terminal.tsx`, `tty-header-telemetry.tsx`)

- **Promote-on-solo, delegate-on-split**:
  - Keep Row 2 in the consistent left-aligned `TerminalHeading` tab bar on all desktop non-zen, non-popout terminal routes (`mode === "terminal" && !!currentWindow && !isMobile`) regardless of whether `tty` is solo, split (`tty + code`, `tty + web`, `tty + @N/tty`), or hidden (`code`-only / `web`-only) — eliminating mode whiplash.
  - Keep `SurfaceLayout`'s single-tty header hiding (`terminalToolbar`) and `hideTmuxStatus` gated on visible local `tty` (`hasVisibleTty && !popped.includes("tty") && hasSwitchReceiptSource(...)`), unchanged.
  - Pass `showTelemetry` (equal to `singleTerminal`, i.e., `arity === 1` solo local `tty`) and `hasRightActions` (true when `paneActions` renders) into `TerminalHeading`:
    - **When `singleTerminal` is true (`arity === 1`, solo local `tty`)**: Row 2 promotes the hidden `tty` header — renders `[StatusDot] tabName  [CLI · model]  ⑂ branch  📁 folder  ···  usage |` + `paneActions` (`PaneSegment` + `PopOutButton`). The `border-r border-border pr-[14px]` divider on the usage cluster renders **only** when `hasRightActions` is true (never orphaned).
    - **When `singleTerminal` is false (`arity >= 2` split OR non-`tty` solo)**: Row 2 slims down to **pure tab-scoped identity**: `[StatusDot] tabName  ⑂ branch  📁 folder`. No duplicate `[CLI · model]` chip, no `4% · 95 t/s` floating above the right-hand tile, and no orphaned `border-r`.
    - **Layout chip (`▦`) on splits**: When `arity >= 2` (`leaves(renderLayout).length >= 2`), surface `LayoutChip` in Row 2's right slot (while keeping `Layout` inside `More controls` at `arity === 1` so single-tile chrome stays minimal and existing menu tests remain satisfied).
- **Readable split `tty` tile telemetry (`tty-header-telemetry.tsx`)**:
  - Reorder `TTY_TELEMETRY_FOLD_WIDTHS` so secondary context details (`ctxBar`, `tokens`) fold before crushing the model name at standard 50%-split widths (~550–640 px):
    - `model: 360`
    - `effort: 480`
    - `tps: 540`
    - `ctxBar: 660`
    - `tokens: 720`
    - `cwd: 780`
    - `note: 840`
  - Preserve full token counts in the `title` tooltip and keep `tokensText` visible below `720px` when `percentText` is absent (existing no-capacity fallback invariant).

### 3. Seamless Chrome Corner Junction — Option 3A (`top-bar.tsx`, `shell/shell.tsx`, `lib/stage-geometry.ts`)

- Remove `border-r border-border` from `SidebarHead` in `twoRowDesktop` mode (restoring the seamless `bg-bg-chrome` chrome-ground design documented at `top-bar.tsx:338`).
- Remove Row 2's `border-b border-border` in `twoRowDesktop` mode (`<header>` keeps `36px` total height via `h-[36px]` inner flex/grid instead of `h-[35px]` + `1px` border, preserving the `32px + 36px = 68px` chrome budget). Row 1 (`ShellTitlebarStrip` / `BrowserHostStrip`) retains its crisp `1px` `border-b border-border` bounding the lit host strip.
- Align `SidebarHead`'s right edge content with the sidebar column below: set `SidebarHead` right padding to `pr-[6px]` (inside `width = sidebarWidth + STAGE_PADDING_PX (6) + STAGE_COLUMN_GAP_PX (6)`), so the `+` square's right edge lands at `sidebarWidth + 6px` — flush with `Conductors | Operators` and the `WORK` filter button directly below it. Adjust Row 2's main content left padding to `sidebarHeadWidth + 6` (or `pl-1.5` past `sidebarHeadWidth`) so the `StatusDot` + tab name align cleanly with the floating tile's left edge.
- Trim the desktop Shell stage's top padding to `STAGE_TOP_PADDING_PX = 2` (`padding: "2px 6px 6px 6px"`, keeping `6px` left, right, bottom, and `6px` column gap), eliminating the tall empty chrome band between Row 2 and the floating rounded card top edge.

### 4. Design Study Index Entry (`docs/specs/index.md`)

- Record `docs/wiki/two-row-chrome-refinements-studies.html` in `docs/specs/index.md` under Wiki so the study is indexed alongside its sibling studies.

## Affected Memory

- `hexokit/ui/top-bar`: (modify) Document 1A active host square ring vars + compact 16px/6px geometry + bleed budget, 2A promote-on-solo / delegate-on-split Row 2 tab bar + conditional `LayoutChip` on splits, and 3A seamless Row 2 chrome (no `border-r` / no `border-b`, `pr-[6px]` sidebar alignment, `36px` inner height).
- `hexokit/ui/routes-and-shell`: (modify) Document `STAGE_TOP_PADDING_PX = 2` (`2px 6px 6px 6px` desktop stage padding) under seamless two-row chrome.
- `hexokit/ui/lenses-and-layout`: (modify) Document updated `TTY_TELEMETRY_FOLD_WIDTHS` fold priority keeping model names readable in 50% splits.

## Impact

- Frontend CSS: `app/frontend/src/globals.css`
- Frontend components: `app/frontend/src/components/desktop-shell/host-squares.tsx`, `app/frontend/src/components/top-bar.tsx`, `app/frontend/src/components/minimal-terminal.tsx`, `app/frontend/src/components/tty-header-telemetry.tsx`, `app/frontend/src/components/shell/shell.tsx`, `app/frontend/src/app.tsx`
- Frontend libs: `app/frontend/src/lib/shell-strip.ts`, `app/frontend/src/lib/stage-geometry.ts`
- Frontend unit & e2e tests: `host-squares` / `titlebar-strip.test.tsx`, `shell-strip.test.ts`, `top-bar.test.tsx`, `minimal-terminal.test.tsx`, `tty-header-telemetry.test.tsx`, `shell.test.tsx`, `tests/e2e/minimal-ui.spec.ts`
- Wiki/docs: `docs/wiki/two-row-chrome-refinements-studies.html`, `docs/specs/index.md`
- No backend Go changes, no API/schema changes, no tmux option changes.

## Open Questions

None — all three refinement options (**1A**, **2A**, **3A** with `2px` stage top padding) were reviewed in the interactive design study and explicitly approved by the user.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Use **1A** (`1.5px` moat + `1.5px` ring, `16px` compact squares, `6px` gap, `4px` per-side bleed budget, vars scoped on `.rk-host-squares`) | Explicitly approved by user ("All recommended seem good") after reviewing `docs/wiki/two-row-chrome-refinements-studies.html`. | S:95 R:95 A:95 D:95 |
| 2 | Certain | Use **2A** (promote telemetry + paneActions into Row 2 only on solo local `tty`; delegate telemetry to tile headers at `arity >= 2` and non-`tty` solo; never render orphaned `border-r`; surface `LayoutChip` in Row 2 right on splits; keep `showAgentTab` tab bar on non-`tty` solo routes) | Explicitly approved by user ("All recommended seem good") after reviewing `docs/wiki/two-row-chrome-refinements-studies.html`. | S:95 R:90 A:95 D:95 |
| 3 | Certain | Use **3A** (drop `SidebarHead` `border-r` and Row 2 `border-b`, keep Row 2 height at `36px`, align `+` flush with sidebar right edge at `sidebarWidth + 6px`, set desktop stage top padding to `2px`) | Explicitly approved by user ("All recommended seem good") after reviewing `docs/wiki/two-row-chrome-refinements-studies.html` where `3A` defaulted to `2px` stage top padding. | S:95 R:95 A:95 D:95 |
| 4 | Confident | Update `TTY_TELEMETRY_FOLD_WIDTHS` to `{ model: 360, effort: 480, tps: 540, ctxBar: 660, tokens: 720, cwd: 780, note: 840 }` so `gemini-4-neon` remains untruncated in 50/50 desktop splits (~600 px) | Derived directly from screenshot 2 geometry (`✦ g..` at ~625 px tile width) and study section 3; easily tuned if needed. | S:80 R:95 A:85 D:80 |
| 5 | Confident | Preserve `36px` `<header>` height (`h-[36px]` inner with 0 px bottom border) and `Layout` in `More controls` at `arity === 1` | Matches existing `minimal-ui.spec.ts` assertions and keeps total desktop chrome strictly at `32px + 36px = 68px`. | S:85 R:95 A:95 D:90 |

5 assumptions (3 certain, 2 confident, 0 tentative, 0 unresolved).
