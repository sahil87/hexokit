# Intake: Two-Tier Status Icons — Circular LED Dot-Matrix Execution & Aligned Unread Rail

**Change**: 261215-7yn4-two-tier-status-icons-matrix-rail
**Created**: 2026-12-15

## Origin

> Follow-up on top of PR #1397 (`handy-kite`, "fix: Verify pane ownership and separate terminal activity from agent status").
> Conversational design iteration with live interactive HTML studies (v1 → v2 → v3), where the user evaluated and explicitly locked in:
> - **Two independent tiers**: Tier 1 **Execution** (`working` · `waiting` · `failed` · `idle` · `unknown`) on the `StatusDot` CLI icon; Tier 2 **Attention** (`unread` · `read`) on list rows (R1 rightmost aligned rail + bold title).
> - **4×4 (12-px) Circular LED Dot-Matrix** (`W3` Blue radar sweep for `working`, `Y4` Yellow pulsing `!` glyph with matrix only / no outer halo for `waiting`, `F1` Red static 5-dot `×` cross inside 4-dot dim rim for `failed`, dimmed CLI icon for `unknown`, clean icon for `idle`).
> - **R1 Rightmost Aligned Unread Rail** (no vertical guide lines): green unread dot pinned to a fixed rightmost column across `0 PR`, `1 PR`, `+N` multi-PR, and `◫N` split rows on desktop, and matching aligned slot on the coarse/mobile status rail.

## Why

PR #1397 established the independent two-axis model in `docs/wiki/hexokit-findings.html` (Execution × Attention) and updated `tab-unread.ts` so unread results survive new turns and cancellations never manufacture unread marks. However, `StatusDot` still compresses both axes into a single 6px bottom-right corner pip (`waiting > failed > working > unread > none`):

1. **Occlusion of Attention by Execution**: A `failed + unread` tab renders only a red pip — clicking the tab clears `unread` while leaving `failed`, yet visually nothing changes to confirm the failure was inspected. A `working + unread` tab hides an earlier unseen result under blue until the new turn ends.
2. **Ambiguity between `idle` and `unknown`**: Verified idle agents and unverified agents (e.g., a shared-daemon Codex TUI without thread binding) both render zero pip at full icon contrast, hiding the `unknown` distinction unless the user opens the flyout or PANE register.
3. **Static working dot lacks motion semantics**: A solid 6px blue dot does not read as active computation compared to HexoKit's terminal-native `BrailleSnake` aesthetic.
4. **Row-level unread needs alignment across multi-PR rows**: Placing a green dot directly left of the variable-width PR cluster (`0 PR` vs `1 PR` vs `PR +2`) causes green dots to zig-zag horizontally down the sidebar.

Separating Execution (inside `StatusDot`, using a unified 4×4 circular LED dot-matrix language) from Attention (a fixed rightmost green unread rail + bold title on list rows) lets every cell of the 5 × 2 Execution × Attention matrix render honestly without occlusion or horizontal drift.

## What Changes

### 1. Split `StatusDotState` into Independent Execution & Attention Axes (`app/frontend/src/components/pr-status-model.ts`)

Replace the flat 5-way `DotStatus` (`"failed" | "none" | "working" | "waiting" | "unread"`) with an explicit two-tier state:

- `export type ExecutionStatus = "working" | "waiting" | "failed" | "idle" | "unknown";`
- `export type StatusDotState = { cli: CliIconId; execution: ExecutionStatus; unread: boolean; waiting: boolean; };`
  - `waiting` is `execution === "waiting"` (kept as a convenience boolean for callers).
- Derivation in `statusDotState(win, opts?: { unread?: boolean }): StatusDotState`:
  - `cli = resolveWindowCli(win)`, `hasAgent = cli !== "terminal"`.
  - Execution precedence:
    1. `win.agentState === "waiting"` → `"waiting"`
    2. `win.agentFailed` → `"failed"`
    3. `(hasAgent ? win.agentState === "active" : Boolean(win.panes?.some((p) => p.commandRunning)))` → `"working"`
    4. `hasAgent && !win.agentState` → `"unknown"`
    5. Otherwise → `"idle"`
  - Attention: `unread = Boolean(opts?.unread)` — computed completely independently of `execution` (never suppressed by `working`, `waiting`, or `failed`).
- Remove the retired `PIP_COLOR` map (or replace with any helper needed by the dot-matrix renderer; no dead exports left behind).

### 2. Accessible Label Composition (`app/frontend/src/components/status-dot-label.ts`)

Update `dotLabel(win, state)` to compose both independent axes cleanly:

- Format: `<cli> — <execution>[<duration>][, unread]`
  - `execution === "waiting"`: `waiting` + optional ` ${win.agentIdleDuration}` (when `win.agentIdleDuration` is populated on `waiting`/`idle`)
  - `execution === "failed"`: `failed`
  - `execution === "working"`: `working`
  - `execution === "unknown"`: `unknown`
  - `execution === "idle"`: `idle`
- When `state.unread` is `true`, append `, unread` (e.g., `claude — idle, unread`, `codex — failed, unread`, `claude — working, unread`, `pi — waiting 2m, unread`).

### 3. Unified 4×4 Circular LED Dot-Matrix Execution Badge in `StatusDot` (`app/frontend/src/components/status-dot.tsx`, `app/frontend/src/globals.css`)

`StatusDot` renders **Execution only** visually (it still accepts `server`, `isSelected`, `unread` so standalone callers and `aria-label` reflect unread accurately):

- **CLI / Terminal Icon** (`14px` inside `15px` slot):
  - `execution === "unknown"` (unverified agent) → dimmed (`opacity-45`, `data-unknown="true"` or `data-execution="unknown"` on the root)
  - `cli === "terminal" && execution === "idle"` → dimmed (`opacity-60`, preserving existing plain-shell quietness)
  - All other states (`idle` agent, `working`, `waiting`, `failed`) → full contrast (`opacity-100`)
- **Bottom-Right 4×4 Circular LED Dot-Matrix Badge** (`10.5px` SVG inside a `12.5px` rounded-full backing badge with chrome cutout background, positioned `-right-[3.5px] -bottom-[3px]`, `pointer-events-none`, `aria-hidden="true"`, `data-testid="status-matrix"` and `data-execution={state.execution}`):
  - **4×4 Circular Lattice (`viewBox="0 0 24 24"`, 12 dots at `pos(gx, gy) = (4.5 + gx * 5, 4.5 + gy * 5)` for the 12 non-corner cells of 4×4, `r = 1.75`)**:
    - **`working` (Blue · W3 Radar Sweep)**: All 12 dots in `var(--color-signal-blue)` with CSS opacity keyframe `.rk-dm-work` (`1000ms linear infinite`, `0%: 1`, `30%: 0.55`, `60%–100%: 0.16`) staggered clockwise by angle around `(1.5, 1.5)`.
    - **`waiting` (Yellow · Y4 Pulsing `!` Glyph, Matrix Only — NO `.rk-waiting-halo`)**: Same 12 dots in `var(--color-signal-yellow)`; columns 1–2 rows 0, 1, 3 (`(1,0),(2,0),(1,1),(2,1),(1,3),(2,3)`) pulse bright via `.rk-dm-wait-hi` (`1100ms ease-in-out infinite`, `0%/100%: 1`, `50%: 0.45`) over the other 6 dim yellow dots (`opacity: 0.15`). Remove `.rk-waiting-halo` from `StatusDot` (keep `.rk-waiting-halo` in `globals.css` because `boards-section.tsx` `FleetStrip` still uses it).
    - **`failed` (Red · F1 Static LED `×` Cross)**: 5 bright red LED dots (`var(--color-signal-red)`, `r = 2.0`, `opacity: 1`) at `(6.5, 6.5), (17.5, 6.5), (12, 12), (6.5, 17.5), (17.5, 17.5)` framed by 4 dim cardinal rim dots (`r = 1.55`, `opacity: 0.14`) at `(12, 4.5), (19.5, 12), (12, 19.5), (4.5, 12)`. Static (no animation).
    - **`idle` / `unknown`**: No badge rendered.
  - **Backing cutout color**: Uses a CSS custom property (e.g., `var(--rk-dot-cutout, var(--color-bg-chrome))`) so sidebar hover/selected rows, workspace tiles (`bg-bg-primary`), and headers match seamlessly.
  - **Reduced Motion (`@media (prefers-reduced-motion: reduce)`)**: `.rk-dm-work` and `.rk-dm-wait-hi` stop animating (`animation: none; opacity: 0.9;`), preserving full shape and color legibility statically.

### 4. R1 Rightmost Aligned Green Unread Rail + Bold Title on List Rows

- **Sidebar Desktop & Mobile Rows (`app/frontend/src/components/sidebar/window-row.tsx`)**:
  - Resolve `isUnread` once in `WindowRowInner` via `useWindowUnread(srv, win.windowId)` + `ghost ? false : resolveUnreadState(srv, win, isSelected)` and pass `unread={isUnread}` into `<StatusDot ... />` (eliminating duplicate transition evaluation).
  - **Bold Title**: When `!ghost && isUnread`, style the row's tab name with `font-semibold text-text-primary` (or `font-bold text-text-primary`) so unread has both a typographic and color channel.
  - **Fine Pointer (Desktop) R1 Rightmost Unread Rail**:
    - Reserve a fixed rightmost `12px` (`w-3`) column inside the rest-state trailing cluster (`right-0`, hidden on hover/focus alongside the PR cluster so `[pin][✕]` hover actions work cleanly without jumping). When `!ghost && isUnread`, render a `6px` green unread dot (`data-testid="row-unread-dot"`, `w-[6px] h-[6px] rounded-full bg-accent-green`). When read, the slot stays empty so every unread dot aligns to the exact same x-coordinate regardless of PR count.
    - Shift the rest-state PR glyph (`row-pr-glyph`) and multi-PR `+N` (`row-pr-more`) left by `12px` (`right-3`, with `pr-3.5` when `+N` is present) so `0 PR`, `1 PR`, `+2`, `+3` failing PRs never displace the rightmost unread dot.
    - Shift the rest-state split badge (`row-split-host-badge` / `row-split-away-badge`) `rightPx` by `+12px` to clear the reserved unread rail.
  - **Coarse Pointer (Mobile) Status Rail**:
    - Inside `status-rail` (56px right-edge band), add a fixed `10px` (`w-2.5`) unread slot immediately between the PR-glyph slot and the rightmost `12px` `›` chevron (rendering `data-testid="row-unread-dot"` when `isUnread`, empty when read), keeping all mobile unread dots vertically aligned across 0 PR / 1 PR / `+N` PR rows.
- **Workspace Session Tiles (`app/frontend/src/components/session-tiles/session-tiles.tsx`)**:
  - Subscribe to unread per window tile (`useWindowUnread` / `resolveUnreadState(server, win, false)` for non-ghost tiles) and pass `unread={isUnread}` to `<StatusDot>`.
  - Bold the tile title (`font-bold` vs `font-medium`) when `isUnread`, and render the aligned `12px` rightmost unread slot (`data-testid="tile-unread-dot"`) to the right of `fabStage` and `tile-pr-glyph`.

### 5. Specs, Design Study Archive & Tests

- Persist the finalized v3 interactive design study at `docs/wiki/status-two-tier-studies.html` (trimming the prototype alignment guides and highlighting the locked-in R1 + 4×4 matrix spec) and index it in `docs/specs/index.md`.
- Update `docs/specs/status-pyramid.md` Channel Model table to document the two-tier split (4×4 circular LED dot-matrix Execution badge on `StatusDot` + R1 aligned green unread rail + bold title on list rows).
- Update & expand unit tests: `pr-status-model.test.ts`, `status-dot.test.tsx`, `window-row.test.tsx`, `session-tiles.test.tsx`, and any other frontend tests asserting the old `status-pip` / `rk-waiting-halo` on `StatusDot`.

## Affected Memory

- `hexokit/ui/status-signals`: (modify) Document the two-tier Execution × Attention separation, the unified 4×4 circular LED dot-matrix badges (`working` W3 blue radar sweep, `waiting` Y4 yellow pulsing `!` matrix-only retiring `.rk-waiting-halo` on `StatusDot`, `failed` F1 static red LED `×`, `unknown` dimmed CLI icon), and the R1 rightmost aligned green unread rail + bold title on desktop/mobile sidebar rows and session tiles.
- `hexokit/ui/sidebar`: (modify) Update desktop trailing cluster and coarse status-rail slot geometry for the fixed rightmost unread column alongside PR / `+N` multi-PR / split badges.

## Impact

- `app/frontend/src/components/pr-status-model.ts` & `pr-status-model.test.ts`
- `app/frontend/src/components/status-dot.tsx` & `status-dot.test.tsx`
- `app/frontend/src/components/status-dot-label.ts`
- `app/frontend/src/components/sidebar/window-row.tsx` & `window-row.test.tsx`
- `app/frontend/src/components/session-tiles/session-tiles.tsx` & `session-tiles.test.tsx` (if present)
- `app/frontend/src/globals.css`
- `docs/specs/status-pyramid.md`, `docs/specs/index.md`, `docs/wiki/status-two-tier-studies.html`
- Any other unit/e2e tests referencing `status-pip`, `bg-signal-blue`/`bg-signal-yellow`/`bg-accent-green` on `StatusDot`, or `rk-waiting-halo` on `StatusDot`

## Open Questions

None — all visual and behavioral decisions were locked in through the v1–v3 interactive studies.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Separate `StatusDotState` into independent `execution` (`working`/`waiting`/`failed`/`idle`/`unknown`) and `unread` (`boolean`) axes | Discussed — user explicitly chose Option B two-tier separation on top of PR #1397's findings report | S:98 R:90 A:95 D:98 |
| 2 | Certain | Use 4×4 (12-px) circular LED dot-matrix for Execution badges: W3 Blue radar sweep (`working`), Y4 Yellow pulsing `!` matrix-only with no outer halo (`waiting`), F1 Red static 5-dot `×` cross (`failed`), dimmed icon (`unknown`), clean icon (`idle`) | Discussed — user explicitly selected 4×4, W3, Y4, Matrix only, and F1 in the v3 study screenshot | S:98 R:92 A:95 D:98 |
| 3 | Certain | Use R1 Rightmost Aligned Unread Rail (no guides) + bold title on desktop sidebar rows, coarse mobile status rail, and workspace session tiles | Discussed — user explicitly chose R1 without guides and confirmed matching mobile status-rail slot ("Quick call - yes") | S:96 R:90 A:94 D:96 |
| 4 | Certain | Keep `.rk-waiting-halo` CSS in `globals.css` while removing it from `StatusDot` | Codebase inspection confirmed `boards-section.tsx` (`FleetStrip`) still uses `.rk-waiting-halo` on fleet dots | S:92 R:95 A:98 D:98 |
| 5 | Confident | Shift fine-pointer PR glyph (`row-pr-glyph`, `row-pr-more`) and split badges left by 12px (`right-3`) while keeping rest-state trailing cluster hidden on row hover | Matches existing `window-row.tsx` hover-reveal contract without horizontal jump; bold title still marks unread while hovered | S:80 R:90 A:90 D:85 |
| 6 | Confident | Resolve `unread` once in `WindowRow` and pass `unread={isUnread}` into `StatusDot`, keeping `StatusDot`'s standalone `resolveUnreadState` fallback intact for direct callers/tests | Prevents double-mutation of `prevAgentState` in `tab-unread.ts` while preserving backward compatibility for standalone `StatusDot` renders | S:80 R:92 A:95 D:90 |

6 assumptions (4 certain, 2 confident, 0 tentative, 0 unresolved).
