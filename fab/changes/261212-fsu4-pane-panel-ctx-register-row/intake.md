# Intake: Render Single-Line `ctx` Register Row in the Sidebar `PANE` Section and Shared Registers

**Change**: 261212-fsu4-pane-panel-ctx-register-row
**Created**: 2026-12-12

## Origin

> Follow-on UI change (Change 2b of the 3-change context-stats split) from a `/fab-discuss` session with the user and Conductor.
>
> **Sequencing constraint — starts ONLY after Change 2a (`261212-q983-pane-context-stats-backend`) is completed/merged.**
> Consumes `WindowInfo.contextUsage` (`{ usedTokens, capacityTokens, percent, tps, model, observedAt, agentSession }`) added in Change 2a to render a dedicated single-line `ctx` register row in the left-panel `PANE` section (`status-panel.tsx`) and shared register surfaces (`registers.ts`, `row-flyout-card.tsx`, `status-bar.tsx`).

## Why

Once Change 2a (`261212-q983-pane-context-stats-backend`) streams per-pane/window `contextUsage` over `/api/sessions` and `/ws/state`, users still cannot see an agent's context occupancy (`%`, `used/capacity`), model, or generation speed (`t/s`) in the HexoKit UI. Exposing a compact, single-line `ctx` register row directly below `agt` in the sidebar's `PANE` section (and sharing the resolver via `registers.ts`) makes context pressure and token throughput visible at a glance without exceeding the PANE panel's 22-character value budget at the default 220px sidebar width.

## What Changes

### 1. Frontend Types (`app/frontend/src/types.ts`)

Add `PaneContextUsage` to `PaneInfo` and `WindowInfo`:

```ts
export interface PaneContextUsage {
  usedTokens: number;
  capacityTokens?: number;
  percent?: number;
  outputTokens?: number;
  tps?: number;
  model?: string;
  observedAt: string;
  agentSession: string;
}
```
- Add `contextUsage?: PaneContextUsage` on `PaneInfo` and `WindowInfo`.

---

### 2. Shared Register Resolver (`app/frontend/src/components/sidebar/registers.ts`)

Add `formatCompactTokens(tokens: number): string`, `getContextParts(win: WindowInfo): ContextParts | null`, and `getContextLine(win: WindowInfo): string | null`:

1. **Compact token formatting (`formatCompactTokens`)**:
   - `< 1000`: exact integer string (`"850"`)
   - `1000 .. 999_499`: rounded integer `k` (`Math.round(n / 1000) + "k"`, e.g. `87379` → `"87k"`, `200000` → `"200k"`)
   - `>= 999_500`: `M` with 1 decimal when not a whole million (`1000000` → `"1M"`, `1250000` → `"1.3M"`)

2. **`ContextParts` structure**:
   ```ts
   export type ContextParts = {
     percentText?: string;       // e.g. "43%"
     percentColor: string;       // text-text-primary (<70%), text-signal-yellow (70–84%), text-signal-red (>=85%)
     tokensText: string;         // e.g. "86k/200k" (when capacityTokens > 0) or "86k tok" (when capacity unknown)
     tpsText?: string;           // e.g. "68t/s" (Math.round(tps) + "t/s" when tps > 0)
     copyValue: string;          // e.g. "43% · 86,136 / 200,000 tokens · 68.4 tok/s · gemini-4-argon"
     titleText: string;          // full hover title with exact token counts, TPS, and model
   };
   ```
   - Resolve source from `win.panes?.find((p) => p.isActive)?.contextUsage ?? win.contextUsage`. Return `null` when absent or `usedTokens <= 0`.
   - **Single-line value composition (`getContextLine`)**:
     - With `%`, `used/cap`, and `tps`: `"43% · 86k/200k · 68t/s"` (22 chars — fits the 220px default PANE width on one line).
     - Without `tps`: `"43% · 86k/200k"`.
     - Without `capacityTokens`: `"86k tok · 68t/s"` (or `"86k tok"`).

---

### 3. Single-Line `ctx` Row in the `PANE` Panel (`app/frontend/src/components/sidebar/status-panel.tsx`)

- Add `"ctx"` to `CopyableRowKey`.
- Immediately below the `agt` (L1) row in `WindowContent`, render the single-line `ctx` row when `contextParts` is non-null:
  - Uses `<CopyableRow prefix="ctx" tipLabel="Context usage" copied={copiedRow === "ctx"} onCopy={() => handleCopy("ctx", contextParts.copyValue)} title={contextParts.titleText}>` (no `continuation` prop — strictly single-line).
  - Icon cell: `<span className={ICON_CLASS} aria-hidden="true">{"\uF49B"}</span>` (or gauge/meter Nerd Font glyph matching the sidebar's `ICON_CLASS` vocabulary) + `" "`.
  - Value spans:
    - When `percentText` is present: `<span className={`${contextParts.percentColor} group-hover:text-accent`}>{contextParts.percentText}</span>` followed by `<span className="text-text-secondary group-hover:text-accent">{" · "}</span>`.
    - `<span className="text-text-secondary group-hover:text-accent">{contextParts.tokensText}{contextParts.tpsText ? ` · ${contextParts.tpsText}` : ""}</span>`.
- Also surface `contextParts` in `row-flyout-card.tsx` (and `status-bar.tsx` window cluster if appropriate per register parity) using the same `getContextParts` resolver.

---

### 4. Verification & PR Evidence

- **Unit tests**:
  - `app/frontend/src/components/sidebar/registers.test.ts`: test `formatCompactTokens`, `getContextParts`, `getContextLine` across `<70%`, `70–84%`, `>=85%`, missing capacity, and missing TPS.
  - `app/frontend/src/components/sidebar/status-panel.test.tsx`: test that the `ctx` row renders on a single line below `agt` when `contextUsage` is present, omits when absent, applies yellow/red threshold classes, and copies `copyValue` on click.
- **Playwright E2E & PR Evidence (`just demo`)**:
  - Add/update e2e test coverage and record desktop + mobile web UI evidence via `just demo <name> --before` showing the `PANE` panel's `ctx` row across normal and high-occupancy states.

## Affected Memory

- `run-kit/ui/status-signals`: (modify) Document the `ctx` register row (`43% · 86k/200k · 68t/s`), compact token/TPS formatting, 70%/85% threshold coloring, and click-to-copy behavior in the `PANE` panel and shared register surfaces.

## Impact

- `app/frontend/src/types.ts`
- `app/frontend/src/components/sidebar/registers.ts`, `app/frontend/src/components/sidebar/registers.test.ts`
- `app/frontend/src/components/sidebar/status-panel.tsx`, `app/frontend/src/components/sidebar/status-panel.test.tsx`
- `app/frontend/src/components/sidebar/row-flyout-card.tsx`
- `app/frontend/tests/demo/`

## Open Questions

None.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Render `ctx` as a single-line `<CopyableRow prefix="ctx" tipLabel="Context usage">` directly below `agt` with format `43% · 86k/200k · 68t/s`. | Explicitly requested by the user during discussion ("in a single line - more like your 2nd option - a dedicated ctx register row"). | S:100 R:95 A:95 D:100 |
| 2 | Certain | Color the percentage token neutral (`<70%`), `text-signal-yellow` (`70–84%`), and `text-signal-red` (`>=85%`). | Matches the coordinator handover (`70%`) and stop-new-work (`85%`) thresholds and HexoKit's signal color tokens. | S:92 R:95 A:95 D:95 |
| 3 | Certain | Start Change 2b only after Change 2a (`261212-q983-pane-context-stats-backend`) lands. | Sequenced per user/Conductor instruction. | S:100 R:100 A:100 D:100 |

3 assumptions (3 certain, 0 confident, 0 tentative, 0 unresolved).
