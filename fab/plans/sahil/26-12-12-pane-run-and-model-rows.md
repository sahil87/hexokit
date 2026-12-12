# PANE `run` & `mdl` Rows — Agent CLI, Shortened Model, and Effort

> Plan doc, written 2026-12-12 from a `/fab-discuss` session. Covers extracting per-turn `effort`
> (and provider-agnostic family `context_window` fallbacks) in `gig chat stats`, threading `effort`
> through `@rk_pane_context_usage` in `hexokit`, merging the redundant `out` + `agt` rows into a
> single `run` row (`⠿`), and adding the `mdl` row (`✦ <short-model> · <effort>`) above `ctx`.

---

## Parallel Execution Recommendation: **2 Workers in Parallel (`G1` + `H1`)**

**Recommendation: 2 parallel workers (1 in `gig`, 1 in `hexokit`) — single wave, zero waiting.**

| Worker | Repo | Proposed Change Slug | Depends On | Why not split `hexokit` into backend + frontend? |
|---|---|---|---|---|
| **G1** | `sahil87/gig` | `chat-stats-effort-and-family-window` | — (runs immediately) | Independent repo; adds `effort` to `gig chat stats` and makes `DefaultContextWindow` CLI-agnostic. |
| **H1** | `sahil87/hexokit` | `pane-run-and-model-rows` | — (runs in parallel with G1) | The Go backend plumbing in `hexokit` is only ~35 lines across 3 files (`gigfacts/chat.go`, `tmux/tmux.go`, `cmd/rk/agent_hook.go`), and tests use `internal/testutil/gig.go` + Playwright mocks. Combining backend + frontend in one `hexokit` change avoids a sequential 2-wave wait and cuts PR/CI overhead in half. |

*(Only if you specifically want separate backend and frontend PRs in `hexokit` would you use 3 workers with `H1-backend → H1-frontend` sequential.)*

---

## Locked Decisions (Do Not Reopen at Intake)

| Decision | Choice | Why |
|---|---|---|
| Merge `out` + `agt` into `run` | Replace the separate `out` (L0) and `agt` (L1) rows in `status-panel.tsx` with a single `run` row (`prefix="run"`, `BrailleSnake` `⠿`, `data-testid="register-run"`, `tipLabel="Run state"`) | Having both `out ⠿ pi · flowing` and `agt ✦ active` restated what was running and its liveness. Per `status-pyramid.md`, `agentState` owns agent panes and L0 is the fallback for non-agent panes |
| `run` row content | **Agent pane (`win.agentState` present):** `<cli> · <agentState [duration]>` (e.g. `pi · active`, `claude · waiting 3m`, `codex · idle 12m`), where `<cli>` is `activePane.agentProvider \|\| win.agentProvider \|\| activePane.command \|\| win.paneCommand`.<br>**Non-agent pane (`win.agentState` absent):** `<cmd> · <flowing \| idle duration>` (existing L0 behavior, e.g. `zsh · idle 5m`, `just · flowing`) | Shows which CLI you are talking to alongside its true lifecycle state on agent panes, and preserves terminal output activity on plain shell panes |
| New `mdl` row with `✦` (`StarTwinkle`) | Render a single-line `<CopyableRow prefix="mdl" tipLabel="Model & effort">` (`data-testid="register-model"`) with `StarTwinkle` (`✦`) directly below `run` and above `ctx` in `status-panel.tsx` (and `<RegisterLine prefix="mdl " testid="row-flyout-mdl">` above `ctx` in `row-flyout-card.tsx`). Absent when `contextUsage?.model` is empty | Hands `agt`'s freed `✦` sparkle icon to the AI model row; keeps total PANE row count unchanged while surfacing model and effort on a dedicated line that fits the 22-char budget |
| Shorten known model prefixes on `mdl` | Display `<short-model>[ · <effort>]` via `shortenModelName(model)`:<br>1. Strip `<provider>/` prefix up to the last `/` (`google-vertex/gemini-4-argon` → `gemini-4-argon`, `openrouter/moonshotai/kimi-k3.1-pro` → `kimi-k3.1-pro`)<br>2. Strip leading `claude-` (`claude-opus-4-6` → `opus-4-6`)<br>3. Strip trailing `-YYYYMMDD` 8-digit date suffix (`claude-sonnet-4-5-20250929` → `sonnet-4-5`)<br>4. Strip trailing `-preview` / `-latest` (`gemini-3-flash-preview` → `gemini-3-flash`) | Keeps `mdl` values compact (~14–21 chars, e.g. `opus-4-6 · high`, `gemini-4-argon · high`, `gpt-6.2-astra · xhigh`) so neither model nor effort truncates at 220px. Hover `title` and click-to-copy keep the full `<model>[ · <effort>]` |
| Extract `effort` in `gig chat stats` | Add `effort` (`*string`, JSON `"effort"`) to `gig chat stats <cli>:<id> [--json]` across the CLI transcript parsers | Per Constitution Principle III, per-CLI transcript schemas belong in `gig` |
| CLI-agnostic `DefaultContextWindow` in `gig` | Match model family fallbacks (`gemini-*` → `1000000`, `claude-*`/`opus`/`sonnet`/`haiku` → `200000`, `gpt-*` → `258400`, `kimi-*` → `262144`) by bare model ID regardless of `cli` | Fixes `capacity_tokens: null` when a multi-provider CLI (`pi`, `opencode`, `copilot`) runs `google-vertex/gemini-4-argon` without a populated model cache |
| Status bar compatibility | Keep `getAgentLine(win)` exported in `registers.ts` for `status-bar.tsx` (which already omits `out` and renders compact `agt` in the bottom status bar) | Avoids unrelated churn in `status-bar.tsx` fold measurements |

---

## Visual Target (`PANE` Section)

### Agent pane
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

### Plain shell pane (no agent)
```text
▾ PANE               ○ main [↻]
  tmx  %12
  cwd  ~/code/sahil87/hexokit
  git  main
  run ⠿ zsh · idle 5m
```

---

## Worker 1 (`G1` — `sahil87/gig`): `chat-stats-effort-and-family-window`

### 1. `gig chat stats` Schema & Human Output (`src/internal/chats/stats.go`, `src/internal/render/render.go`)

Add `Effort *string `json:"effort"`` to `chats.Stats` and `Effort string` to internal `measurement`:

```json
{
  "schema": 1,
  "result": {
    "chat": "pi:01a26976-af6d-7136-b12e-baf84c35a9cf",
    "cli": "pi",
    "id": "01a26976-af6d-7136-b12e-baf84c35a9cf",
    "model": "google-vertex/gemini-4-argon",
    "effort": "high",
    "used_tokens": 398811,
    "capacity_tokens": 1000000,
    "output_tokens": 87,
    "tps": 10.3,
    "observed_at": "2026-12-12T09:32:45Z"
  },
  "warnings": []
}
```
- In `render.ChatStats` (human output without `--json`), append `effort=<effort>` after `model=<model>` when `Effort != nil`.

### 2. Per-CLI `effort` Extraction (`src/internal/chats/stats_*.go`)

1. **`claude` (`stats_claude.go`)**:
   - Add `Effort string `json:"effort"`` and `PerTurnEffort string `json:"perTurnEffort"`` to `claudeStatsLine`.
   - On main-chain `type == "assistant"` with usage: set `m.Effort = l.Effort` (fallback `l.PerTurnEffort`).
2. **`codex` (`stats_codex.go`)**:
   - Add `Effort string `json:"effort"`` to `codexPayload`.
   - In `codexScan`, track `effort string` from `type == "turn_context"` (`if p.Effort != "" { s.effort = p.Effort }`) and copy `Effort: s.effort` into `s.m` on `token_count`.
3. **`pi` (`stats_pi.go`)**:
   - Add top-level `ThinkingLevel string `json:"thinkingLevel"`` (for `type == "thinking_level_change"`) and `Message.ThinkingLevel string `json:"thinkingLevel"`` to `piStatsLine`.
   - Track running `thinkingLevel string` from `type == "thinking_level_change"` records; on `type == "message"` (`role == "assistant"`), prefer `l.Message.ThinkingLevel` when non-empty, else the tracked `thinkingLevel`, and assign to `m.Effort`.
4. **`kimi` (`stats_kimi.go`)**:
   - Add `ThinkingEffort string `json:"thinkingEffort"`` (on `type == "profile.bind"`) to `kimiStatsLine`.
   - Track running `effort string` from `type == "profile.bind"` and assign `Effort: effort` on `usage.record`.
5. **`agy` & `gemini` (`stats_gemini.go`)**:
   - In `parseGoogleStats`, for `l.Type == googlePlannerResponse` (`agy`), check if `l.Model` ends with a known effort suffix (`-none`, `-low`, `-medium`, `-high`, `-xhigh`, `-max`): if so, split `gemini-4-carbon-high` into `Model: "gemini-4-carbon"`, `Effort: "high"`. (Both `gemini-4-carbon` and `gemini-4-carbon-high` still resolve `1000000` in `ContextWindowFor`.)
6. **`opencode` (`stats_opencode.go`)**:
   - Add `Variant string `json:"variant"`` to `opencodeBody` / `opencodeBody.Model`. If the resolved model ID contains `#<variant>` (e.g. `provider/model#high`), split at `#` into `Model` and `Effort`; else if `Variant != ""`, use `Variant` as `Effort`.
7. **`copilot` (`stats_copilot.go`)**:
   - `Effort` remains `""` (`null` in JSON) as Copilot's `session.usage_record` does not log the effort level string.

### 3. Provider-Agnostic `DefaultContextWindow` (`src/internal/models/context_window.go`)

Update `DefaultContextWindow(cli, modelID string) *int` so family matching inspects the bare model ID (after any `<provider>/` prefix) across all CLIs:
- `id == "opus" || id == "sonnet" || id == "haiku" || strings.HasPrefix(id, "claude-")` → `200000`
- `strings.HasPrefix(id, "gemini-")` → `1000000`
- `strings.HasPrefix(id, "gpt-")` → `258400`
- `strings.HasPrefix(id, "kimi-")` → `262144`

### 4. `gig` Verification & PR Evidence
- Update `src/internal/chats/stats_test.go`, `src/cmd/gig/chat_stats_test.go`, and `src/internal/models/context_window_test.go`.
- Update `docs/demos/chat-stats.demo` and run `just demo chat-stats --before`.
- Update `docs/memory/resolution/chats.md`, `docs/memory/cli/json-envelope.md`, `src/cmd/gig/skill.md`, `docs/site/skill.md`.

---

## Worker 2 (`H1` — `sahil87/hexokit`): `pane-run-and-model-rows`

### 1. Backend: Thread `Effort` Through `gigfacts`, `agent_hook`, and `tmux`

1. **`app/backend/internal/gigfacts/chat.go` & `chat_test.go`**:
   - Add `Effort *string `json:"effort,omitempty"`` to `ChatStatsResult`.
2. **`app/backend/internal/tmux/tmux.go` & `tmux_test.go`**:
   - Add `Effort string `json:"effort,omitempty"`` to `PaneContextUsage` and `CLIContextUsage` (and copy `Effort: u.Effort` in `ToCLI()`).
   - Update `FormatPaneContextUsage(usedTokens, capacityTokens, outputTokens int, tps float64, observedUnix int64, pid int, sessionRef, model string, effort ...string) string` (or add the `effort string` parameter):
     - Sanitize `effort` with `SanitizeContextModel(effort)`.
     - Encode as `<used>|<capacity>|<tps>|<observed_unix>|<pid>|<session_ref>|<model>[|<output>[|<effort>]]` (when `effort != ""`, emit all 9 pipe-separated fields `<used>|<capacity>|<tps>|<observed_unix>|<pid>|<session_ref>|<model>|<output>|<effort>`).
   - Update `parsePaneContextUsage(raw string, nowUnix int64)`:
     - Accept `len(parts)` in `{7, 8, 9}` so existing 7/8-field options on running panes continue to parse without loss.
     - When `len(parts) == 9 && parts[8] != ""`, validate `SanitizeContextModel(parts[8]) == parts[8]` and set `u.Effort = parts[8]`.
3. **`app/backend/cmd/rk/agent_hook.go` & `agent_hook_test.go`**:
   - In `updateHookContextUsage`, read `effort := ""` from `if stats.Effort != nil { effort = *stats.Effort }` and pass it to `tmux.FormatPaneContextUsage`.
4. **`app/backend/internal/testutil/gig.go`**:
   - Include `"effort"` in the fake `gig chat stats` fixture response where appropriate.

### 2. Frontend Types & Shared Register Resolvers (`app/frontend/src/types.ts`, `app/frontend/src/components/sidebar/registers.ts`)

1. **`app/frontend/src/types.ts`**:
   - Add `effort?: string;` to `PaneContextUsage`.
2. **`app/frontend/src/components/sidebar/registers.ts`**:
   - **`getRunLine(win: WindowInfo, nowSeconds: number): string`**:
     - Active pane lookup: `const activePane = win.panes?.find((p) => p.isActive);`
     - **When `win.agentState` is non-empty**:
       - Resolve `<cli>` as `activePane?.agentProvider || win.agentProvider || activePane?.command || win.paneCommand || ""`.
       - Resolve `<stateText>` via `getAgentLine(win)` (`"${win.agentState} ${win.agentIdleDuration}"` for `waiting`/`idle`, else `win.agentState`).
       - Return `cli ? "${cli} · ${stateText}" : stateText`.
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
   - **Update `getContextParts(win)`**:
     - Remove `usage.model` from `ctx`'s `fullSummary` (`copyValue` / `titleText`) since `mdl` now owns the model + effort row and its copy/title.

### 3. PANE Panel & Flyout Card UI (`status-panel.tsx`, `row-flyout-card.tsx`)

1. **`app/frontend/src/components/sidebar/status-panel.tsx`**:
   - Add `"mdl"` to `CopyableRowKey` (`type CopyableRowKey = "tmx" | "cwd" | "git" | "mdl" | "ctx" | "fab" | "pr"`).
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
   - Call `const modelParts = getModelParts(win);` and include `modelParts` in `hasBody`.
   - Render `<RegisterLine prefix="mdl " testid="row-flyout-mdl"><span className="text-text-secondary">{modelParts.displayText}</span></RegisterLine>` right above `row-flyout-ctx`.

### 4. `hexokit` Tests & PR Evidence

- **Backend unit tests**:
  - `app/backend/internal/gigfacts/chat_test.go`, `app/backend/internal/tmux/tmux_test.go`, `app/backend/cmd/rk/agent_hook_test.go` covering 9-segment `FormatPaneContextUsage` / `parsePaneContextUsage` with `effort` and backward compatibility with 7/8 segments.
- **Frontend unit tests**:
  - `app/frontend/src/components/sidebar/registers.test.ts`: test `getRunLine` (agent pane with `agentProvider`, fallback to `command`, waiting/idle durations, non-agent shell fallback), `shortenModelName`, and `getModelParts` / `getModelLine`.
  - `app/frontend/src/components/sidebar/status-panel.test.tsx`, `app/frontend/src/components/sidebar/row-flyout-card.test.tsx`, and `app/frontend/src/components/sidebar/index.test.tsx`: update `register-output`/`register-agent` assertions to `register-run` and add `register-model` (`mdl`) assertions.
- **Playwright E2E & Demo**:
  - Update `app/frontend/tests/e2e/pane-register-panel.spec.ts` (and intent comments) for `register-run` and `register-model`.
  - Update `app/frontend/tests/demo/pane-context-row.demo.ts` and record desktop + mobile Before/After evidence via `just demo pane-context-row --before`.
- **Affected Memory & Docs**:
  - `docs/memory/run-kit/agent-state.md`
  - `docs/memory/run-kit/ui/status-signals.md`
  - `docs/memory/run-kit/ui/sidebar.md`
