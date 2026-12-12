# Intake: TTY Tile Header — Fix Duplicate Terminal Icon & Add Pane/Agent Telemetry

**Change**: 261212-c4vg-tty-header-pane-telemetry
**Created**: 2026-12-12

## Origin

Initiated from a `/fab-discuss` session inspecting screenshots of the `tty` tile header after `261212-j876-lobe-cli-icons-four-state-pip`, followed by an interactive HTML design preview (`/tmp/tty-tile-header-study.html` presented via `xk present`) and `/fab-proceed`.

> User prompts:
> 1. "1) Bug: Two terminal logos at the beginning: [screenshot showing `>_` with blue pip next to `>_ Terminal`]. 2) Then once agent starts up, in a few seconds we see: [screenshot showing Pi logo with blue pip next to `>_ Terminal`] This is good. But I think we can make better use of this space: [screenshot circling the ~700px empty tty tile header bar]. I would add 'mdl' info, idle/active etc info there. What else can be added there? Thoughts?"
> 2. "Option B seems better. And for header - we can keep it strictly pane/agent telemetry. Can you show both these would look to me ?"
> 3. "Hybrid is good. Leading label - Agent name, but Proper Case (Claude instead of claude)? What do you think? Rest good. Passive chips are better (click to copy isn't needed on the title bar)."
> 4. "proceed"

### Decisions Locked in Discussion

1. **Option B for the leading icon (fix duplicate `>_` bug)**: Drop the separate `SURFACE_GLYPH["tty"]` (`>_`) span whenever `StatusDot` is rendered (`kind === "tty" && tileStatusWindow` in `surface-layout.tsx`, and `kind === "tty" && statusWindow` in `surface-placeholder.tsx`). `StatusDot` owns the leading icon slot (`>_` for plain shells/booting, CLI logo once detected). At `arity > 1` when focused, apply `text-accent-green` to the leading icon/label slot instead of `SURFACE_GLYPH["tty"]`.
2. **Proper Case leading label**: Display the active agent's Proper Case name (`Claude`, `Pi`, `Codex`, `Gemini`, `Copilot`, `Kimi`, `OpenCode`, `Agy`, `Amp`, `Goose`, `Kilo Code`, `Qwen`, `Cursor`, or title-cased custom `gig` CLI provider / `Agent` fallback) when an agent is running, and `Terminal` for plain shells (matching `Terminal`, `Code`, `Web`, `GUI` in `SURFACE_LABEL`).
3. **Strictly pane/agent telemetry (no `pr`, `fab`, `cwd` path, or `git` branch)**: Populate the tty tile header exclusively with pane/agent-scoped telemetry already present on `WindowInfo` / `PaneInfo`: run/agent state, model & effort (`mdl`), context occupancy & throughput (`ctx`), and conditional alerts/metadata (multi-pane ordinal, `cwd deleted`, tab `note`).
4. **Hybrid visual treatment**: Hairline vertical dividers (`w-px h-[13px] bg-border`) separating telemetry groups, `✦` prefix on model, subtle `28×5px` inline context progress bar beside percentage/tokens/throughput, and semantic colors (`text-signal-blue` active/flowing, `text-signal-yellow` waiting / ≥70% ctx, `text-signal-red` ≥85% ctx / deleted cwd).
5. **Passive readouts only**: Telemetry items are non-interactive readouts with native `title` tooltips (full model string, exact token counts, full tab note) — no click-to-copy buttons and no `data-no-tile-drag` stealing drag-to-snap header grab space.
6. **Responsive width-based priority folding**: Lower-priority telemetry segments drop cleanly as the tile narrows in split layouts (`note` → `t/s` → mini context bar → token ratio → effort → model), always preserving empty drag-to-snap air (`flex-1`) before the right-side verb cluster.

## Why

1. **Duplicate `>_` terminal icon bug**: Before `261212-j876`, `StatusDot` rendered a 7px colored circle (`●`), so rendering `<StatusDot />` beside `{SURFACE_GLYPH["tty"]}` (`>_`) read `● >_ Terminal`. Now `StatusDot` renders a `14px` CLI icon that falls back to `>_` when no agent is running or during the first seconds of agent startup — producing two side-by-side `>_` icons (`>_ >_ Terminal`) in both the live tty tile header and away/popped placeholders.
2. **Underutilized tile header & hidden agent telemetry**: `tileMeta()` in `surface-layout.tsx` returns `null` for `tty`, leaving ~700px of blank space in the 35px header while `web` (page title/URL), `code` (folder basename), and `gui` (`wm · display` + `GuiToolbar`) all populate their headers. Meanwhile, high-value live agent telemetry (`mdl` model + effort, `ctx` context % + tokens + `t/s`, active/waiting/idle state + duration, deleted-worktree warning, tab `note`) is visible only in the sidebar PANE panel or row-hover flyout card — invisible when the sidebar is collapsed or scrolled, in Zen mode, in popout windows, or for borrowed foreign `@N/tty` tiles in split layouts.
3. **Why Option B + Hybrid passive strip**: Letting `StatusDot` own the leading glyph removes visual redundancy cleanly, Proper Case agent names align with `SURFACE_LABEL`, and passive readouts with width-based folding surface live pane telemetry per-tile (automatically supporting multi-tty splits and popouts via `tileStatusWindow`) without hurting drag-to-snap ergonomics or duplicating adjacent `cwd`/`git`/`pr`/`fab` surfaces.

## What Changes

### 1. Proper Case CLI Display Names (`app/frontend/src/components/cli-icons.tsx`)

- Export `CLI_DISPLAY_NAME: Record<CliIconId, string>`:
  ```ts
  export const CLI_DISPLAY_NAME: Record<CliIconId, string> = {
    claude: "Claude",
    codex: "Codex",
    pi: "Pi",
    gemini: "Gemini",
    copilot: "Copilot",
    kimi: "Kimi",
    opencode: "OpenCode",
    agy: "Agy",
    amp: "Amp",
    goose: "Goose",
    kilocode: "Kilo Code",
    qwen: "Qwen",
    cursor: "Cursor",
    agent: "Agent",
    terminal: "Terminal",
  };
  ```
- Export `resolveWindowCliDisplayName(win: WindowInfo): string`:
  - Resolves `cli = resolveWindowCli(win)`.
  - When `cli !== "agent"`, returns `CLI_DISPLAY_NAME[cli]`.
  - When `cli === "agent"`, inspects the raw provider token (`win.agentProvider`, active pane `agentProvider`, any pane `agentProvider`, or `win.monitoredAgent`), extracts its normalized basename, and title-cases its first character (e.g., `aider` → `Aider`) so custom `gig`-defined CLIs render by name without a HexoKit release (Constitution III); falls back to `"Agent"` if empty.

### 2. Option B Leading Slot & StatusDot Parity (`app/frontend/src/components/surface-layout.tsx`, `app/frontend/src/components/surface-placeholder.tsx`, `app/frontend/src/app.tsx`)

- **`surface-layout.tsx`**:
  - When `kind === "tty" && tileStatusWindow` is present:
    - Omit the separate `{SURFACE_GLYPH[kind]}` (`>_`) span so `StatusDot` is the sole leading icon. (When `tileStatusWindow` is null/absent, keep `{SURFACE_GLYPH[kind]}` so fallback renders retain a surface glyph.)
    - Pass `server={server}`, `isSelected={tileWinId === windowId}`, and `watched={tileStatusWindow.monitored === true ? { stale: operatorStale === true } : undefined}` to `<StatusDot />` (adding optional `operatorStale?: boolean` to `SurfaceLayoutProps` and passing it from `app.tsx` based on the route server's sessions).
    - Replace the static `label` (`"Terminal"`) with `resolveWindowCliDisplayName(tileStatusWindow)` (`"Pi"`, `"Claude"`, `"Terminal"`, etc.).
    - When `isFocused` (multi-tile `arity > 1`), apply `text-accent-green` to the leading icon wrapper and primary label so the focus highlight remains visible without `SURFACE_GLYPH["tty"]`.
- **`surface-placeholder.tsx`**:
  - Omit `<span aria-hidden="true">{SURFACE_GLYPH[kind]}</span>` when `kind === "tty" && statusWindow` is truthy so away/popped tty placeholders also show a single icon.

### 3. Hybrid Pane/Agent Telemetry Strip (`app/frontend/src/components/tty-header-telemetry.tsx`, wired in `app/frontend/src/components/surface-layout.tsx`)

Render `<TtyHeaderTelemetry win={tileStatusWindow} tileWidth={tileWidth} />` inside the desktop `35px` tty tile header (`!mobile && kind === "tty" && tileStatusWindow`), immediately after the leading label and optional `homeChip`, before `<span className="flex-1 min-w-[12px]" />` and the right-side verb buttons.

All telemetry elements are **passive** (plain `<span>`s with native `title` tooltips; no `<button>`, no copy-on-click, no `data-no-tile-drag`).

**Segments** (reusing shared pure resolvers from `app/frontend/src/components/sidebar/registers.ts` + `useNow` from `app/frontend/src/hooks/use-now.ts`):

1. **Run / Agent State** (`data-testid="tty-hdr-state"`, always shown when non-empty):
   - Preceded by `·` separator (`text-text-secondary/50`).
   - Agent window (`win.agentState` present): renders `getAgentLine(win)` (`active`, `waiting 2m`, `idle 8m`). Color: `active` → `text-signal-blue`, `waiting` → `text-signal-yellow`, `idle` → `text-text-secondary`.
   - Plain shell (`win.agentState` absent): renders `getOutputLine(win, nowSeconds)` (`zsh · flowing`, `zsh · idle 12m`). Color: `win.activity === "active"` → `text-signal-blue`, else `text-text-secondary`.
   - Uses `tabular-nums`.
2. **Model & Effort** (`data-testid="tty-hdr-model"`, shown when `getModelParts(win)` is non-null and width ≥ 360):
   - Preceded by a hairline vertical divider (`<span aria-hidden="true" className="mx-0.5 h-[13px] w-px shrink-0 bg-border" />`).
   - Renders `✦` (`text-text-secondary/60 text-[10px]`) + `modelText` (`text-text-primary`) + optional `· <effortText>` (`text-text-secondary`, hidden below 450px).
   - Native `title={modelParts.titleText}` (full un-shortened model + effort).
3. **Context Usage & Throughput** (`data-testid="tty-hdr-ctx"`, shown when `getContextParts(win)` is non-null):
   - Preceded by a hairline vertical divider.
   - Renders with `tabular-nums` and `title={contextParts.titleText}`:
     - Optional `28×5px` mini bar (`data-testid="tty-hdr-ctx-bar"`, shown when `percent` is defined and width ≥ 520): track `bg-bg-inset border border-border rounded-[3px]`, fill width clamped 0–100% (`bg-signal-red` ≥ 85%, `bg-signal-yellow` ≥ 70%, else `bg-text-secondary`).
     - Percentage text (`percentText`, colored `text-signal-red` ≥ 85%, `text-signal-yellow` ≥ 70%, else `text-text-secondary`) when defined.
     - Token ratio (`· <tokensText>`, e.g. `86k/200k` or `45k tok`, shown when width ≥ 490 — or always shown if `percentText` is undefined so context never renders empty).
     - Throughput (`· <tpsText>`, e.g. `68t/s`, shown when defined and width ≥ 600).
4. **Conditional Alerts & Metadata** (rendered only when applicable):
   - **Multi-pane ordinal** (`data-testid="tty-hdr-panes"`): when `(win.panes?.length ?? 0) > 1`, subtle pill (`rounded bg-bg-card px-1.5 text-[10px] text-text-secondary tabular-nums`) showing `<ordinal>/<total>` (1-based active pane position in `win.panes`, matching `getTmxLabel` semantics; fallback `1/<total>` if none marked active), `title="Active pane <ordinal> of <total>"`.
   - **Deleted CWD alert** (`data-testid="tty-hdr-cwd-deleted"`): when active pane has `cwdMissing === true`, red pill (`rounded bg-signal-red/15 px-1.5 text-[10px] text-signal-red`) showing `cwd deleted`, `title="Working directory no longer exists"`.
   - **Tab note** (`data-testid="tty-hdr-note"`): when `win.note?.trim()` is non-empty and width ≥ 720, subtle dashed pill (`max-w-[200px] truncate rounded border border-dashed border-border px-1.5 text-[10px] text-text-secondary`) showing `win.note.trim()`, `title={win.note.trim()}`.

**Width source for folding**:
- `SurfaceLayout` already computes each leaf's pixel width (`isZoomed ? box.width : (rect?.width ?? box.width)`).
- Pass `tileWidth` into `TtyHeaderTelemetry`; when `tileWidth <= 0` (initial unmeasured pass or jsdom unit test with no layout engine), treat as unconstrained (`Infinity`) so full telemetry renders cleanly by default and unit tests can pass explicit widths to verify every fold breakpoint.

**Priority fold table**:

| Tile width | Visible segments |
|---|---|
| ≥ 720 px | All: icon + label + state · model + effort · bar + ctx% + tokens + t/s · panes / cwd deleted / note |
| 600 – 719 px | Drops `note` |
| 520 – 599 px | Drops `note`, `t/s` |
| 490 – 519 px | Drops `note`, `t/s`, mini bar |
| 450 – 489 px | Drops `note`, `t/s`, mini bar, tokens (keeps `ctx%` or tokens-fallback) |
| 360 – 449 px | Drops `note`, `t/s`, mini bar, tokens, `effort` (keeps short `model` + `ctx%`) |
| < 360 px | Drops `note`, `t/s`, mini bar, tokens, `effort`, `model` (keeps icon + label + state + `ctx%` + `cwd deleted` / `panes`) |

## Affected Memory

- `run-kit/ui/lenses-and-layout`: (modify) Document Option B tty tile header (`StatusDot` replaces `SURFACE_GLYPH["tty"]`, Proper Case CLI label, multi-tile focus tint, Hybrid passive pane/agent telemetry strip with width-based priority folding, placeholder single-icon parity).
- `run-kit/ui/status-signals`: (modify) Document `CLI_DISPLAY_NAME` / `resolveWindowCliDisplayName`, tty tile header `StatusDot` parity (`server`, `isSelected`, `watched`), and tty header consumption of `getAgentLine`/`getOutputLine`/`getModelParts`/`getContextParts`.

## Impact

- `app/frontend/src/components/cli-icons.tsx` (add `CLI_DISPLAY_NAME`, `resolveWindowCliDisplayName`)
- `app/frontend/src/components/tty-header-telemetry.tsx` (new focused component for the Hybrid telemetry strip & width fold logic)
- `app/frontend/src/components/surface-layout.tsx` (Option B leading slot, Proper Case label, focus tint, `StatusDot` `server`/`isSelected`/`watched` props, mount `TtyHeaderTelemetry`, optional `operatorStale` prop)
- `app/frontend/src/components/surface-placeholder.tsx` (omit duplicate `SURFACE_GLYPH["tty"]` when `statusWindow` is set)
- `app/frontend/src/app.tsx` (pass `operatorStale` to `SurfaceLayout`)
- Tests: `app/frontend/src/components/status-dot.test.tsx` (or `cli-icons.test.tsx`), `app/frontend/src/components/tty-header-telemetry.test.tsx`, `app/frontend/src/components/surface-layout.test.tsx`, `app/frontend/src/components/surface-placeholder.test.tsx` (if present or in `surface-layout.test.tsx`), plus Playwright verification & `just demo` PR evidence per Constitution § PR Evidence.

## Open Questions

None — all design decisions were resolved in discussion and verified visually in the interactive preview.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Drop `SURFACE_GLYPH["tty"]` whenever `StatusDot` renders (Option B) in both `surface-layout.tsx` and `surface-placeholder.tsx` | Discussed — user explicitly chose Option B to fix the duplicate `>_` terminal logo bug | S:95 R:90 A:95 D:95 |
| 2 | Certain | Use Proper Case agent name (`Claude`, `Pi`, `Codex`, …) as the leading tty label, falling back to `Terminal` for plain shells and title-cased provider for custom `gig` CLIs | Discussed — user explicitly chose Proper Case agent name; custom CLI title-casing aligns with Constitution III | S:95 R:95 A:90 D:90 |
| 3 | Certain | Use Hybrid visual treatment (hairline dividers, `✦` model prefix, `28×5px` mini context bar) limited strictly to pane/agent telemetry (no `pr`/`fab`/`cwd`/`git`) | Discussed — user explicitly approved Hybrid treatment and strict pane/agent scope from the live preview | S:95 R:90 A:95 D:95 |
| 4 | Certain | Keep telemetry segments passive with native `title` tooltips (no click-to-copy buttons) | Discussed — user explicitly confirmed passive chips are better and click-to-copy isn't needed on the title bar | S:95 R:95 A:95 D:95 |
| 5 | Confident | Derive fold breakpoints from `SurfaceLayout`'s existing pixel `rect.width` / `box.width` (defaulting to unconstrained when width is 0) rather than adding a new DOM `ResizeObserver` | Codebase already computes pixel rects in `SurfaceLayout`; zero extra observer overhead and deterministic in jsdom tests | S:75 R:85 A:85 D:80 |
| 6 | Confident | Thread `server`, `isSelected`, and `watched` (`operatorStale`) into the tty header's `StatusDot` | Aligns tty header `StatusDot` with sidebar window row so watched underbar and unread state stay consistent across surfaces | S:70 R:90 A:85 D:85 |
| 7 | Confident | Preserve `SURFACE_GLYPH["tty"]` as a fallback only when `tileStatusWindow` / `statusWindow` is null/absent | Ensures provider-less test harnesses and empty-window edge cases still render a surface glyph | S:70 R:95 A:90 D:90 |

7 assumptions (4 certain, 3 confident, 0 tentative, 0 unresolved).
