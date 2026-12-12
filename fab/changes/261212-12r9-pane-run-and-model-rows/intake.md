# Intake: PANE `run` & `mdl` Rows — Agent CLI, Shortened Model, and Effort

**Change**: 261212-12r9-pane-run-and-model-rows
**Created**: 2026-12-12

## Origin

> Execute step H1 (pane-run-and-model-rows) of the plan at `/home/sahil/code/sahil87/hexokit/fab/plans/sahil/26-12-12-pane-run-and-model-rows.md`. Read the whole plan first (Decisions and Rules bind you), then implement only the H1 Brief.

Initiated from the multi-repo plan `fab/plans/sahil/26-12-12-pane-run-and-model-rows.md` (Worker 2 / `H1` in `sahil87/hexokit`, running in parallel with Worker 1 / `G1` in `sahil87/gig`). All design choices in the plan's **Locked Decisions** table are binding and reproduced below.

### Locked Decisions

1. **Merge `out` + `agt` into `run`**: Replace the separate `out` (L0) and `agt` (L1) rows in `status-panel.tsx` with a single `run` row (`prefix="run"`, `BrailleSnake` `⠿`, `data-testid="register-run"`, `tipLabel="Run state"`). Having both `out ⠿ pi · flowing` and `agt ✦ active` restated what was running and its liveness; per `status-pyramid.md`, `agentState` owns agent panes and L0 is the fallback for non-agent panes.
2. **`run` row content**:
   - **Agent pane (`win.agentState` present):** `<cli> · <agentState [duration]>` (e.g. `pi · active`, `claude · waiting 3m`, `codex · idle 12m`), where `<cli>` is `activePane?.agentProvider || win.agentProvider || activePane?.command || win.paneCommand || ""`.
   - **Non-agent pane (`win.agentState` absent):** `<cmd> · <flowing | idle duration>` (existing L0 `getOutputLine` behavior, e.g. `zsh · idle 5m`, `just · flowing`).
3. **New `mdl` row with `✦` (`StarTwinkle`)**: Render a single-line `<CopyableRow prefix="mdl" tipLabel="Model & effort">` (`data-testid="register-model"`) with `StarTwinkle` (`✦`) directly below `run` and above `ctx` in `status-panel.tsx`, and `<RegisterLine prefix="mdl " testid="row-flyout-mdl">` directly above `row-flyout-ctx` in `row-flyout-card.tsx`. Absent when `contextUsage?.model` is empty.
4. **Shorten known model prefixes on `mdl`**: Display `<short-model>[ · <effort>]` via `shortenModelName(model)`:
   1. Strip `<provider>/` prefix up to the last `/` (`google-vertex/gemini-4-argon` → `gemini-4-argon`, `openrouter/moonshotai/kimi-k3.1-pro` → `kimi-k3.1-pro`).
   2. Strip trailing `-YYYYMMDD` 8-digit date suffix (`claude-sonnet-4-5-20250929` → `claude-sonnet-4-5`).
   3. Strip trailing `-preview` or `-latest` (`gemini-3-flash-preview` → `gemini-3-flash`).
   4. Strip leading `claude-` (`claude-opus-4-6` → `opus-4-6`, `claude-sonnet-4-5` → `sonnet-4-5`).
   Hover `title` and click-to-copy keep the full un-shortened `<model>[ · <effort>]`.
5. **Remove `usage.model` from `ctx` `fullSummary`**: Since `mdl` now owns the model + effort row and its copy/title, `getContextParts(win)` omits `usage.model` from `ctx`'s `copyValue` / `titleText`.
6. **Status bar compatibility**: Keep `getAgentLine(win)` and `getOutputLine(win, nowSeconds)` exported in `registers.ts` so `status-bar.tsx` (which already omits `out` and renders compact `agt` in the bottom status bar) is unaffected.

## Why

1. **Redundant `out` + `agt` rows on agent panes**: On an agent pane, showing both `out ⠿ pi · flowing` and `agt ✦ active` (or `out ⠿ claude · idle 3m` and `agt ✦ waiting 3m`) wastes a row in the compact PANE panel and creates contradictory L0 vs L1 liveness readouts (e.g. a waiting agent whose terminal is quiet vs flowing). Merging them into a single `run` row (`run ⠿ pi · active`, or `run ⠿ zsh · idle 5m` on a plain shell pane) states what is running and its authoritative state in one place.
2. **Model and reasoning effort are invisible at a glance**: Previously, `usage.model` was hidden inside `ctx`'s hover tooltip and clipboard copy string, and reasoning `effort` was not surfaced at all. Handing `agt`'s freed `✦` (`StarTwinkle`) icon to a dedicated `mdl` row (`mdl ✦ gemini-4-argon · high`) keeps the total PANE row count unchanged while making the active model and effort immediately readable within the 220px (22-char) sidebar budget.
3. **End-to-end `effort` plumbing from `gig chat stats`**: `gig chat stats <cli>:<id> --json` now emits `effort` (`*string`). Threading `effort` through `gigfacts.ChatStatsResult` → `rk agent hook` → `@rk_pane_context_usage` → `tmux.PaneContextUsage` / `CLIContextUsage` → frontend `PaneContextUsage` preserves Constitution Principles II (durable state in tmux options) and III (`gig` owns per-CLI transcript facts, never called on the daemon derive tick).

## What Changes

### Visual Target (`PANE` Section)

#### Agent pane
```text
▾ PANE               ● riff-mpt-p1 [↻]
  tmx  %47
  cwd  …il87/hexokit.worktrees/mpt-p1
  git  261212-cvkd-multi-pr-tab-list
  run ⠿ pi · active
  mdl ✦ gemini-4-argon · high
  ctx  39% · 388k/1M · 9t/s
  fab ◷ cvkd · apply · active
  opr watched · apply · tick 27s ago
```

#### Plain shell pane (no agent)
```text
▾ PANE               ○ main [↻]
  tmx  %12
  cwd  ~/code/sahil87/hexokit
  git  main
  run ⠿ zsh · idle 5m
```

---

### 1. Backend: Thread `Effort` Through `gigfacts`, `agent_hook`, and `tmux`

1. **`app/backend/internal/gigfacts/chat.go` & `chat_test.go`**:
   - Add `Effort *string `json:"effort,omitempty"`` to `ChatStatsResult`:
     ```go
     type ChatStatsResult struct {
     	Chat           string   `json:"chat"`
     	CLI            string   `json:"cli"`
     	ID             string   `json:"id"`
     	Model          *string  `json:"model,omitempty"`
     	Effort         *string  `json:"effort,omitempty"`
     	UsedTokens     int      `json:"used_tokens"`
     	CapacityTokens *int     `json:"capacity_tokens,omitempty"`
     	OutputTokens   *int     `json:"output_tokens,omitempty"`
     	TPS            *float64 `json:"tps,omitempty"`
     	ObservedAt     string   `json:"observed_at"`
     }
     ```
2. **`app/backend/internal/tmux/tmux.go` & `tmux_test.go`**:
   - Add `Effort string `json:"effort,omitempty"`` to `PaneContextUsage` and `CLIContextUsage`, and copy `Effort: u.Effort` in `(u *PaneContextUsage) ToCLI()`.
   - Update `FormatPaneContextUsage(usedTokens, capacityTokens, outputTokens int, tps float64, observedUnix int64, pid int, sessionRef, model string, effort ...string) string`:
     - Accept optional variadic `effort ...string` (or `effort` string) so existing 8-arg call sites remain ergonomic while supporting `effort`.
     - Sanitize `effort` with `SanitizeContextModel(rawEffort)`.
     - Encode as `<used>|<capacity>|<tps>|<observed_unix>|<pid>|<session_ref>|<model>[|<output>[|<effort>]]`:
       - When `cleanEffort != ""`, emit all 9 pipe-separated fields: `%d|%d|%s|%d|%d|%s|%s|%d|%s` (with `outputTokens` encoded as `0` when non-positive so the 9th field is unambiguously at index 8).
       - When `cleanEffort == ""` and `outputTokens > 0`, emit 8 fields: `%d|%d|%s|%d|%d|%s|%s|%d`.
       - Otherwise emit 7 fields: `%d|%d|%s|%d|%d|%s|%s`.
   - Update `parsePaneContextUsage(raw string, nowUnix int64)`:
     - Accept `len(parts)` in `{7, 8, 9}` (`if len(parts) < 7 || len(parts) > 9 { return nil, 0 }`) so existing 7- and 8-field options on running panes continue to parse without loss.
     - For `len(parts) >= 8 && parts[7] != ""`, parse `parts[7]` as `outVal >= 0` (`outPtr = &outVal` when `outVal > 0`).
     - For `len(parts) == 9 && parts[8] != ""`, validate `effort := SanitizeContextModel(parts[8]); if effort != parts[8] { return nil, 0 }` and set `u.Effort = effort`.
3. **`app/backend/cmd/rk/agent_hook.go` & `agent_hook_test.go`**:
   - In `updateHookContextUsage`, read `effort := ""` from `if stats.Effort != nil { effort = *stats.Effort }` and pass `effort` to `tmux.FormatPaneContextUsage(stats.UsedTokens, capTokens, outTokens, tps, observedUnix, pid, ref, model, effort)`.
   - In `preservedSameObservationTPS(existingRaw string, observedUnix int64, pid int, ref string) float64`, accept 7, 8, or 9 pipe-separated fields (`if len(parts) < 7 || len(parts) > 9 { return 0 }`) so same-observation TPS preservation continues to work when `@rk_pane_context_usage` has 9 segments.
4. **`app/backend/internal/testutil/gig.go`**:
   - Add `Effort *string` to `GigChatStats` and include `"effort": a.Effort` in `(a GigChatStats) JSON(ref string)`.

---

### 2. Frontend Types & Shared Register Resolvers (`app/frontend/src/types.ts`, `app/frontend/src/components/sidebar/registers.ts`)

1. **`app/frontend/src/types.ts`**:
   - Add `effort?: string;` to `PaneContextUsage`.
2. **`app/frontend/src/components/sidebar/registers.ts`**:
   - **`getRunLine(win: WindowInfo, nowSeconds: number): string`**:
     - Active pane lookup: `const activePane = win.panes?.find((p) => p.isActive);`
     - **When `win.agentState` is non-empty**:
       - Resolve `<cli>` as `activePane?.agentProvider || win.agentProvider || activePane?.command || win.paneCommand || ""`.
       - Resolve `<stateText>` via `getAgentLine(win)` (`"${win.agentState} ${win.agentIdleDuration}"` for `waiting`/`idle`, else `win.agentState`).
       - Return `cli ? `${cli} · ${stateText}` : stateText`.
     - **When `win.agentState` is empty/absent**:
       - Delegate to `getOutputLine(win, nowSeconds)` (`<cmd> · flowing` or `<cmd> · idle <dur>`).
   - **`shortenModelName(model: string): string`**:
     - Trim whitespace; if empty return `""`.
     - Strip provider path prefix: `const slash = s.lastIndexOf("/"); if (slash >= 0) s = s.slice(slash + 1);`
     - Strip trailing `-YYYYMMDD` date stamp: `s = s.replace(/-\d{8}$/, "");`
     - Strip trailing `-preview` or `-latest`: `s = s.replace(/-(?:preview|latest)$/, "");`
     - Strip leading `claude-`: `s = s.replace(/^claude-/, "");`
     - Return `s`.
   - **`getModelParts(win: WindowInfo): ModelParts | null` & `getModelLine(win: WindowInfo): string | null`**:
     ```ts
     export type ModelParts = {
       modelText: string;       // shortened model name, e.g. "opus-4-6" or "gemini-4-argon"
       effortText?: string;     // e.g. "high"
       displayText: string;     // e.g. "opus-4-6 · high" or "gemini-4-argon"
       copyValue: string;       // full un-shortened "<model>[ · <effort>]"
       titleText: string;       // full un-shortened "<model>[ · <effort>]"
     };
     ```
     - Resolve `usage` from `win.panes?.find((p) => p.isActive && p.contextUsage)?.contextUsage ?? win.contextUsage`.
     - Return `null` when `!usage?.model`.
     - Compute `modelText = shortenModelName(usage.model)`; if `!modelText`, return `null`.
     - Compute `effortText = usage.effort?.trim() || undefined`.
     - `displayText = effortText ? `${modelText} · ${effortText}` : modelText`.
     - `fullText = effortText ? `${usage.model} · ${effortText}` : usage.model`.
     - Return `{ modelText, ...(effortText ? { effortText } : {}), displayText, copyValue: fullText, titleText: fullText }`.
     - `getModelLine(win)` returns `getModelParts(win)?.displayText ?? null`.
   - **Update `getContextParts(win)`**:
     - Remove `usage.model` from `ctx`'s `fullSummary` (`copyValue` / `titleText`) since `mdl` now owns the model + effort row and its copy/title.

---

### 3. PANE Panel & Flyout Card UI (`status-panel.tsx`, `row-flyout-card.tsx`)

1. **`app/frontend/src/components/sidebar/status-panel.tsx`**:
   - Add `"mdl"` to `CopyableRowKey` (`type CopyableRowKey = "tmx" | "cwd" | "git" | "mdl" | "ctx" | "fab" | "pr";`).
   - Call `const runLine = getRunLine(win, nowSeconds);` and `const modelParts = getModelParts(win);` in `WindowContent`.
   - Replace the separate `register-output` (`out`) and `register-agent` (`agt`) blocks with the single `run` row:
     ```tsx
     {/* run (L0/L1 unified) — <cli> · <agentState> when an agent is running,
         else <cmd> · <flowing | idle dur> for plain shells. */}
     <div className="truncate" data-testid="register-run">
       <Tip label="Run state" placement="right">
         <span className="text-text-secondary">run </span>
       </Tip>
       <BrailleSnake className={`${ICON_CLASS} font-normal`} />{" "}
       <span className="text-text-secondary">{runLine}</span>
     </div>
     ```
   - Directly below `run` (and above `ctx`), render the `mdl` row when `modelParts` is non-null:
     ```tsx
     {/* mdl — shortened model name + optional effort from @rk_pane_context_usage,
         taking StarTwinkle (✦). Copies full provider/model + effort on click. */}
     {modelParts && (
       <CopyableRow
         prefix="mdl"
         tipLabel="Model & effort"
         copied={copiedRow === "mdl"}
         onCopy={() => handleCopy("mdl", modelParts.copyValue)}
         title={modelParts.titleText}
       >
         <StarTwinkle className={`${ICON_CLASS} font-normal`} />{" "}
         <span className="text-text-secondary group-hover:text-accent" data-testid="register-model">
           {modelParts.displayText}
         </span>
       </CopyableRow>
     )}
     ```
2. **`app/frontend/src/components/sidebar/row-flyout-card.tsx`**:
   - Import `getModelParts` from `./registers`.
   - Call `const modelParts = getModelParts(win);` and include `modelParts` in `hasBody`.
   - Render `<RegisterLine prefix="mdl " testid="row-flyout-mdl"><span className="text-text-secondary">{modelParts.displayText}</span></RegisterLine>` right above `row-flyout-ctx`.

---

### 4. Tests & PR Evidence

- **Backend unit tests**:
  - `app/backend/internal/gigfacts/chat_test.go`, `app/backend/internal/tmux/tmux_test.go`, `app/backend/cmd/rk/agent_hook_test.go` covering `Effort` in `ChatStatsResult`, 9-segment `FormatPaneContextUsage` / `parsePaneContextUsage` with `effort`, backward compatibility with 7/8 segments, and `preservedSameObservationTPS` with 9 segments.
- **Frontend unit tests**:
  - `app/frontend/src/components/sidebar/registers.test.ts`: test `getRunLine` (agent pane with `agentProvider`, fallback to `command`, waiting/idle durations, non-agent shell fallback), `shortenModelName`, `getModelParts` / `getModelLine`, and updated `getContextParts` copy/title without model.
  - `app/frontend/src/components/sidebar/status-panel.test.tsx`, `app/frontend/src/components/sidebar/row-flyout-card.test.tsx`, and `app/frontend/src/components/sidebar/index.test.tsx`: update `register-output`/`register-agent` assertions to `register-run` and add `register-model` (`mdl`) / `row-flyout-mdl` assertions.
- **Playwright E2E & Demo**:
  - Update `app/frontend/tests/e2e/pane-register-panel.spec.ts` (and JSDoc intent comments per Constitution § Test Intent Comments) for `register-run` and `register-model`.
  - Update `app/frontend/tests/demo/pane-context-row.demo.ts` and record desktop + mobile Before/After evidence via `just demo pane-context-row --before`.

## Affected Memory

- `run-kit/agent-state`: (modify) Document `effort` in `gigfacts.ChatStats`, 9-segment `@rk_pane_context_usage` (`<used>|<capacity>|<tps>|<observed_unix>|<pid>|<session_ref>|<model>[|<output>[|<effort>]]`), `PaneContextUsage.Effort` / `CLIContextUsage.Effort`, and the unified `run` / `mdl` UI consumers
- `run-kit/ui/status-signals`: (modify) Update PANE panel register view and `sidebar/registers.ts` documentation for the unified `run` register (`getRunLine`), the `mdl` register (`getModelParts`, `getModelLine`, `shortenModelName`), and `getContextParts` without model suffix
- `run-kit/ui/sidebar`: (modify) Update `status-panel.tsx` and `row-flyout-card.tsx` register descriptions to reflect `run` and `mdl`

## Impact

- **Backend (`app/backend/`)**:
  - `internal/gigfacts/chat.go` & `internal/gigfacts/chat_test.go`
  - `internal/tmux/tmux.go` & `internal/tmux/tmux_test.go`
  - `cmd/rk/agent_hook.go` & `cmd/rk/agent_hook_test.go`
  - `internal/testutil/gig.go`
- **Frontend (`app/frontend/`)**:
  - `src/types.ts`
  - `src/components/sidebar/registers.ts` & `src/components/sidebar/registers.test.ts`
  - `src/components/sidebar/status-panel.tsx` & `src/components/sidebar/status-panel.test.tsx`
  - `src/components/sidebar/row-flyout-card.tsx` & `src/components/sidebar/row-flyout-card.test.tsx`
  - `src/components/sidebar/index.test.tsx`
  - `tests/e2e/pane-register-panel.spec.ts` (and any other e2e specs referencing `register-output` or `register-agent`)
  - `tests/demo/pane-context-row.demo.ts`

## Open Questions

None — all design and implementation details are locked in `/home/sahil/code/sahil87/hexokit/fab/plans/sahil/26-12-12-pane-run-and-model-rows.md`.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Replace `out` (`register-output`) and `agt` (`register-agent`) in `status-panel.tsx` with a single `run` row (`register-run`, `BrailleSnake` `⠿`, `tipLabel="Run state"`) showing `<cli> · <agentState [duration]>` on agent panes and `<cmd> · <flowing or idle duration>` on plain shell panes | Locked in plan `26-12-12-pane-run-and-model-rows.md` | S:100 R:90 A:95 D:100 |
| 2 | Certain | Add `mdl` row (`register-model` in `status-panel.tsx` with `StarTwinkle` `✦` and `tipLabel="Model & effort"`, `row-flyout-mdl` in `row-flyout-card.tsx`) directly above `ctx`, displaying `<short-model>[ · <effort>]` while copying/titling full `<model>[ · <effort>]` | Locked in plan `26-12-12-pane-run-and-model-rows.md` | S:100 R:90 A:95 D:100 |
| 3 | Certain | Shorten model names via `shortenModelName`: strip `<provider>/` through last `/`, strip trailing `-YYYYMMDD`, strip trailing `-preview`/`-latest`, and strip leading `claude-` | Locked in plan `26-12-12-pane-run-and-model-rows.md` | S:100 R:95 A:95 D:100 |
| 4 | Certain | Thread `effort` through `ChatStatsResult`, `rk agent hook`, 9-segment `@rk_pane_context_usage` (preserving 7/8-segment backward compatibility in `parsePaneContextUsage` and `preservedSameObservationTPS`), `PaneContextUsage`, and `CLIContextUsage` | Locked in plan `26-12-12-pane-run-and-model-rows.md` | S:100 R:90 A:95 D:100 |
| 5 | Certain | Keep `getAgentLine` and `getOutputLine` exported in `registers.ts` for `status-bar.tsx` compatibility, and remove `usage.model` from `getContextParts` `fullSummary` | Locked in plan `26-12-12-pane-run-and-model-rows.md` | S:100 R:95 A:95 D:100 |

5 assumptions (5 certain, 0 confident, 0 tentative, 0 unresolved).
