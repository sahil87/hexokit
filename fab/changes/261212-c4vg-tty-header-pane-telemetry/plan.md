# Plan: TTY Tile Header — Fix Duplicate Terminal Icon & Add Pane/Agent Telemetry

**Change**: 261212-c4vg-tty-header-pane-telemetry
**Intake**: `intake.md`

## Requirements

### UI: CLI Display Names

#### R1: Proper Case CLI Display Name Resolution
`app/frontend/src/components/cli-icons.tsx` SHALL export `CLI_DISPLAY_NAME: Record<CliIconId, string>` mapping every `CliIconId` to its Proper Case display name (`Claude`, `Codex`, `Pi`, `Gemini`, `Copilot`, `Kimi`, `OpenCode`, `Agy`, `Amp`, `Goose`, `Kilo Code`, `Qwen`, `Cursor`, `Agent`, `Terminal`) and `resolveWindowCliDisplayName(win: WindowInfo): string`. When `resolveWindowCli(win)` resolves to `"agent"`, `resolveWindowCliDisplayName` SHALL extract the raw provider basename from `win.agentProvider`, active/any pane `agentProvider`, or `win.monitoredAgent` and title-case its leading character (e.g. `aider` → `Aider`), falling back to `"Agent"` if empty.

- **GIVEN** a `WindowInfo` with `agentProvider: "claude"`
- **WHEN** `resolveWindowCliDisplayName(win)` is called
- **THEN** it returns `"Claude"`

- **GIVEN** a `WindowInfo` with a custom `gig`-defined provider `agentProvider: "aider"`
- **WHEN** `resolveWindowCliDisplayName(win)` is called
- **THEN** it returns `"Aider"`

- **GIVEN** a plain shell `WindowInfo` with no agent provider or state
- **WHEN** `resolveWindowCliDisplayName(win)` is called
- **THEN** it returns `"Terminal"`

### UI: TTY Tile Header Leading Slot & Placeholder Parity

#### R2: Single Leading Icon (Option B) & Focus / StatusDot Parity
In `app/frontend/src/components/surface-layout.tsx`, when `kind === "tty"` and `tileStatusWindow` is non-null, the tile header MUST omit the separate `SURFACE_GLYPH["tty"]` (`>_`) span so `<StatusDot />` is the sole leading icon, MUST render `resolveWindowCliDisplayName(tileStatusWindow)` as the leading label, and MUST pass `server` and `isSelected={tileWinId === windowId}` to `<StatusDot />`. When `isFocused` is true (`arity > 1`), the leading icon wrapper and label SHALL carry `text-accent-green`. When `tileStatusWindow` is null/absent, `SURFACE_GLYPH["tty"]` and `"Terminal"` SHALL remain as fallback. In `app/frontend/src/components/surface-placeholder.tsx`, when `kind === "tty"` and `statusWindow` is truthy, the separate `SURFACE_GLYPH["tty"]` span MUST likewise be omitted.

- **GIVEN** a desktop `tty` tile whose `tileStatusWindow` is a plain shell (`cli === "terminal"`)
- **WHEN** the tile header renders
- **THEN** `<StatusDot />` renders a single `>_` icon and no second `>_` text span appears beside it
- **AND** the leading label reads `Terminal`

- **GIVEN** a desktop `tty` tile whose `tileStatusWindow` runs `pi`
- **WHEN** the tile header renders
- **THEN** `<StatusDot />` renders the `Pi` CLI icon and no `>_` span appears beside it
- **AND** the leading label reads `Pi`

- **GIVEN** a desktop layout at `arity > 1` with a focused `tty` tile
- **WHEN** the tile header renders
- **THEN** the leading icon wrapper and label carry `text-accent-green`

- **GIVEN** an away or popped `SurfacePlaceholder` for `kind === "tty"` with a non-null `statusWindow`
- **WHEN** the placeholder renders
- **THEN** `<StatusDot />` renders without a duplicate `>_` text span beside it

### UI: Hybrid Pane/Agent Telemetry Strip

#### R3: Pane/Agent Telemetry Segments & Semantic Styling
`app/frontend/src/components/tty-header-telemetry.tsx` SHALL render a Hybrid passive telemetry strip inside the desktop `35px` `tty` tile header (immediately after the leading label and optional `homeChip`, before `<span className="flex-1 min-w-[12px]" />`) containing strictly pane/agent telemetry derived from `WindowInfo` / `PaneInfo` via the shared resolvers in `app/frontend/src/components/sidebar/registers.ts`:
1. **Run / Agent State** (`data-testid="tty-hdr-state"`): `·` + `getAgentLine(win)` when `win.agentState` is set (`active` in `text-signal-blue`, `waiting` in `text-signal-yellow`, `idle` in `text-text-secondary`), or `·` + `getOutputLine(win, nowSeconds)` for plain shells (`active` in `text-signal-blue`, else `text-text-secondary`), using `tabular-nums`.
2. **Model & Effort** (`data-testid="tty-hdr-model"`): hairline vertical divider (`w-px h-[13px] bg-border`) + `✦` + `modelText` (`text-text-primary`) + optional `· <effortText>` (`text-text-secondary`) from `getModelParts(win)`, with `title={modelParts.titleText}`.
3. **Context Usage & Throughput** (`data-testid="tty-hdr-ctx"`): hairline vertical divider + optional `28×5px` mini progress bar (`data-testid="tty-hdr-ctx-bar"`, track `bg-bg-inset border border-border`, fill clamped 0–100%, `bg-signal-red` ≥ 85%, `bg-signal-yellow` ≥ 70%, else `bg-text-secondary`) + `percentText` (threshold-colored) + `· <tokensText>` + optional `· <tpsText>` from `getContextParts(win)`, with `title={contextParts.titleText}` and `tabular-nums`.
4. **Conditional Alerts & Metadata**: multi-pane ordinal pill (`data-testid="tty-hdr-panes"`, `<ordinal>/<total>` when `(win.panes?.length ?? 0) > 1`), deleted-CWD red pill (`data-testid="tty-hdr-cwd-deleted"`, `cwd deleted` when active pane has `cwdMissing === true`), and tab note pill (`data-testid="tty-hdr-note"`, dashed border, `max-w-[200px] truncate`, `title={note}` when `win.note?.trim()` is non-empty).

- **GIVEN** an active `pi` window with `agentState: "active"`, `model: "google/gemini-2.5-pro"`, `effort: "medium"`, `usedTokens: 86000`, `capacityTokens: 200000`, `tps: 68`
- **WHEN** `TtyHeaderTelemetry` renders at full width
- **THEN** it displays `active` in `text-signal-blue`, `✦ gemini-2.5-pro · medium` with full `title`, and the mini bar + `43% · 86k/200k · 68t/s`

- **GIVEN** a `claude` window with `agentState: "waiting"`, `agentIdleDuration: "2m"`, and `percent: 89`
- **WHEN** `TtyHeaderTelemetry` renders
- **THEN** the state displays `waiting 2m` in `text-signal-yellow` and the context bar + `89%` render in `text-signal-red`

- **GIVEN** a plain shell window with `panes` length 3 (2nd pane active, `cwdMissing: true`) and `note: "waiting on API review"`
- **WHEN** `TtyHeaderTelemetry` renders at full width
- **THEN** it displays `zsh · idle …` (or `flowing`), `2/3`, `cwd deleted`, and the dashed note chip, and omits model and context segments

#### R4: Passive Drag-Safe Readouts
Every telemetry element rendered by `TtyHeaderTelemetry` MUST be a passive non-interactive readout (`<span>`, no `<button>`, no click-to-copy handler, no `data-no-tile-drag`), so pointerdown drags on the tile header continue to arm drag-to-snap per `surface-layout.tsx`'s header-drag contract. Rich context (`fullModel · effort`, exact token count summary, full tab note, pane count) SHALL be exposed via native `title` attributes.

- **GIVEN** a `tty` tile header in a multi-tile layout (`canDragTiles === true`)
- **WHEN** the telemetry strip is rendered
- **THEN** it contains zero `<button>` elements and zero `data-no-tile-drag` attributes
- **AND** pointerdown on telemetry text can still arm tile header drag

#### R5: Width-Based Priority Folding
`SurfaceLayout` SHALL pass each `tty` tile's live pixel width (`isZoomed ? box.width : (rect?.width ?? box.width)`) into `TtyHeaderTelemetry`. When `tileWidth <= 0`, `TtyHeaderTelemetry` SHALL treat the width as unconstrained (`Infinity`). Otherwise it MUST fold lower-priority segments in strict order while preserving the `flex-1 min-w-[12px]` drag-air spacer before the right-side verbs:
- `< 720px`: hide `note`
- `< 600px`: hide `tpsText` (`t/s`)
- `< 520px`: hide mini context bar
- `< 490px`: hide `tokensText` (unless `percentText` is absent, in which case `tokensText` stays as the context fallback)
- `< 450px`: hide `effortText`
- `< 360px`: hide the `model` group (retaining icon, label, state, `ctx %`, and conditional alerts `panes` / `cwd deleted`)

- **GIVEN** a `tty` tile with all telemetry populated (state, model + effort, bar + pct + tokens + t/s, note)
- **WHEN** `tileWidth` steps down through `800`, `650`, `550`, `500`, `470`, `400`, and `320`
- **THEN** each threshold drops exactly its designated segment(s) while retaining all higher-priority segments

### Non-Goals
- Showing `pr`, `fab`, `cwd` path, or `git` branch in the tty tile header — deliberately excluded to keep the header strictly pane/agent-scoped and avoid duplicating adjacent surfaces.
- Click-to-copy interactions on tty header telemetry — explicitly excluded by user preference to keep the header drag-safe and passive.
- Mobile tile headers — mobile intentionally renders no tile header chrome (`!mobile` gate in `surface-layout.tsx`).

### Design Decisions

#### Option B Leading Slot (StatusDot Owns the TTY Glyph)
**Decision**: Omit `SURFACE_GLYPH["tty"]` whenever `StatusDot` renders in `surface-layout.tsx` and `surface-placeholder.tsx`, and replace the static `"Terminal"` label with `resolveWindowCliDisplayName(win)` in Proper Case.
**Why**: Since `StatusDot` renders a 14px CLI/terminal icon (`>_` for plain shells/booting, CLI logo for agents), keeping `SURFACE_GLYPH["tty"]` beside it produced two `>_` icons on boot/shells; giving `StatusDot` the leading slot and Proper Case naming aligns with `Code`/`Web`/`GUI`.
**Rejected**: Conditionally suppressing `SURFACE_GLYPH["tty"]` only when `cli === "terminal"` (Option A) — still leaves a redundant `>_` next to the agent logo and reads noisier once telemetry sits on the same rail.
*Introduced by*: 261212-c4vg-tty-header-pane-telemetry

#### Passive Hybrid Telemetry with Live Pixel-Rect Folding
**Decision**: Render pane/agent telemetry (`state`, `mdl`, `ctx`, conditional `panes`/`cwd deleted`/`note`) as passive `<span>` groups separated by hairline vertical dividers (`w-px h-[13px] bg-border`), folding lower-priority parts using `SurfaceLayout`'s already-computed leaf pixel width (`box.width` / `rect.width`).
**Why**: Surfaces agent state, model, effort, and context pressure per-tile (including popouts, Zen mode, and borrowed foreign `@N/tty` tiles) with zero backend changes, zero extra `ResizeObserver`s, and uncompromised header drag-to-snap ergonomics.
**Rejected**: Inset pills (visually heavier on a 35px bar), flat undifferentiated text (harder to scan at a glance), click-to-copy buttons (steal drag target space), and DOM probe measurement (unnecessary when `SurfaceLayout` already holds exact tile pixel widths).
*Introduced by*: 261212-c4vg-tty-header-pane-telemetry

## Tasks

### Phase 1: Core Helpers & Telemetry Component

- [x] T001 [P] Add `CLI_DISPLAY_NAME` and `resolveWindowCliDisplayName` to `app/frontend/src/components/cli-icons.tsx`, and add unit tests in `app/frontend/src/components/status-dot.test.tsx` <!-- R1 -->
- [x] T002 [P] Create `app/frontend/src/components/tty-header-telemetry.tsx` implementing the Hybrid passive telemetry strip and width-based priority folding, plus unit tests in `app/frontend/src/components/tty-header-telemetry.test.tsx` <!-- R3, R4, R5 -->

### Phase 2: Integration & Parity

- [x] T003 Wire Option B leading slot, Proper Case label, multi-tile focus tint, `StatusDot` (`server`, `isSelected`), and `TtyHeaderTelemetry` into `app/frontend/src/components/surface-layout.tsx`, and single-icon parity into `app/frontend/src/components/surface-placeholder.tsx` <!-- R1, R2, R3, R4, R5 -->
- [x] T004 Update and add unit tests in `app/frontend/src/components/surface-layout.test.tsx` and `app/frontend/src/components/surface-placeholder.test.tsx` covering Option B, Proper Case label, focus tint, `StatusDot` parity, telemetry rendering, and placeholder single icon <!-- R1, R2, R3, R4, R5 -->

### Phase 3: Verification & PR Evidence

- [x] T005 Add Playwright e2e coverage in `app/frontend/tests/e2e/tty-header-telemetry.spec.ts` (with Constitution § Test Intent Comments) and demo spec in `app/frontend/tests/demo/tty-header-telemetry.demo.ts`, then run verification gates (`just test-frontend`, `tsc --noEmit`, targeted `just pw test`, `just build`) <!-- R1, R2, R3, R4, R5 -->

## Acceptance

### Functional Completeness

- [x] A-001 R1: `CLI_DISPLAY_NAME` covers all 15 `CliIconId` values in Proper Case and `resolveWindowCliDisplayName` title-cases unknown `gig` CLI providers and falls back to `"Agent"` / `"Terminal"`
- [x] A-002 R2: Desktop `tty` tile header omits `SURFACE_GLYPH["tty"]` when `tileStatusWindow` is present, displays the Proper Case CLI/Terminal label, passes `server`/`isSelected` to `StatusDot`, tints leading slot green when focused at `arity > 1`, and `SurfacePlaceholder` omits duplicate `>_` when `statusWindow` is present
- [x] A-003 R3: `TtyHeaderTelemetry` renders run/agent state, model & effort (`✦`), context mini-bar + `%` + tokens + `t/s`, and conditional `panes` / `cwd deleted` / `note` chips with semantic colors and native `title` tooltips
- [x] A-004 R4: `TtyHeaderTelemetry` renders zero `<button>` elements and zero `data-no-tile-drag` attributes so header drag-to-snap remains intact
- [x] A-005 R5: `TtyHeaderTelemetry` folds segments strictly per the width table (`720` / `600` / `520` / `490` / `450` / `360` px) using `SurfaceLayout`'s live tile width while keeping unconstrained behavior at `width <= 0` and preserving the `flex-1 min-w-[12px]` spacer

### Behavioral Correctness

- [x] A-006 R2: Plain shell / booting `tty` windows display exactly one `>_` icon (inside `StatusDot`) and never two side-by-side `>_` glyphs
- [x] A-007 R3: Existing `registers.ts` resolvers (`getAgentLine`, `getOutputLine`, `getModelParts`, `getContextParts`) are reused without duplicating formatting logic

### Scenario Coverage

- [x] A-008 R1: Unit tests verify `resolveWindowCliDisplayName` for known CLIs, custom `gig` CLI title-casing, and plain shell fallback
- [x] A-009 R3: Unit tests verify `TtyHeaderTelemetry` across plain shell, active/waiting/idle agent, ≥70% warn / ≥85% high context, missing capacity (tokens-only fallback), multi-pane, deleted cwd, and tab note states
- [x] A-010 R5: Unit tests verify every fold threshold (`800`, `650`, `550`, `500`, `470`, `400`, `320` px) and `tileWidth = 0` unconstrained fallback
- [x] A-011 R2: Playwright e2e spec verifies live rendered desktop tty tile header (no duplicate `>_`, Proper Case agent name, Hybrid telemetry strip, responsive narrow split folding, mobile unaffected) with Constitution § Test Intent Comments

### Edge Cases & Error Handling

- [x] A-012 R2: When `tileStatusWindow` is null/absent, `SurfaceLayout` still falls back cleanly to `SURFACE_GLYPH["tty"]` + `"Terminal"` without throwing
- [x] A-013 R3: When `contextUsage` has `usedTokens > 0` without `capacityTokens` (`percentText` undefined), `tokensText` remains visible even below 490px so the context segment never renders empty
- [x] A-014 R3: Whitespace-only `win.note` renders no note chip

### Code Quality

- [x] A-015 Pattern consistency: New code follows surrounding TypeScript/React/Tailwind conventions, avoids type assertions (`as`) in favor of narrowing, and carries concise non-narrating comments
- [x] A-016 Verification gates pass: `tsc --noEmit`, `just test-frontend`, Playwright e2e for the affected specs, and `just build` succeed cleanly

## Notes

- Check items as you review: `- [x]`
- All acceptance items must pass before `/fab-continue` (hydrate)

## Deletion Candidates

- None — this change adds new functionality without making existing code redundant

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Treat `tileWidth <= 0` as unconstrained (`Infinity`) in `TtyHeaderTelemetry` | jsdom and initial pre-ResizeObserver render have `box.width === 0`; defaulting to unconstrained avoids flashing empty telemetry on mount and keeps existing unit tests deterministic | S:80 R:95 A:90 D:90 |
| 2 | Confident | Keep `tokensText` visible below 490px when `percentText` is undefined (no `capacityTokens`) | Prevents a dangling hairline divider + empty context span when a CLI reports tokens without a capacity denominator | S:70 R:95 A:90 D:90 |

2 assumptions (1 certain, 1 confident, 0 tentative).
