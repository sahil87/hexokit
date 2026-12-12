# Intake: Lobe CLI Icons & 4-State Presence Pip (StatusDot Simplification)

**Change**: 261212-j876-lobe-cli-icons-four-state-pip
**Created**: 2026-12-12

## Origin

Initiated from a `/fab-discuss` design session exploring tab status icons, CLI identity, and StatusDot state reduction, followed by `/fab-proceed`.

> User prompts:
> 1. "Now that we have information of which CLI is running, I also want to add the icon of that specific CLI somewhere in the tab. So the study is going to help me analyze where we can add it. Ideally, I want icons of all popular CLIs that Git [`gig`] supports today, for example, Py [`pi`], Claude, Codex, etc., to be inbuilt into HexoKit. Incase no agent is running - and a terminal is running - we can just show the terminal logo. Now to reduce the number of states (it too confusing right now) - for the status dots. The 'failed' state (red center) - is no longer required as the PR color shows that. Fab states - see if they can be combined into something else. Ideally - the least number of states we want is - idle (doing nothing), busy (agent working), waiting (for user)"
> 2. "I like your option C. But heres the simplification:
> [None] Not done anything, Not doing anything - Agent icon only.
> [Waiting] Waiting for user / blocked - Agent icon, bottom right yellow (pulsating - needs user's attention)
> [Working] Doing something - Agent icon + bottom right blue dot
> [Unread] Completed & unread - Agent icon + bottom right green dot. Once you read it - it goes back to None state.
> We need better AI Agent icons - use lobe-icons"
> 3. "ready to apply? If yes, proceed"

### Decisions Locked in Discussion

1. **Placement & Composition (Option C — CLI Icon + Bottom-Right Presence Pip)**:
   - Replace the old standalone 7px `StatusDot` with a unified **`15px` CLI / Terminal glyph** carrying an optional **`6px` bottom-right corner status pip** (with a `1.5px` cutout ring so the pip separates cleanly from the glyph on any background).
   - Because `<StatusDot win={win} ... />` is the single shared component mounted in the sidebar window row, workspace session tiles, status bar, PANE panel header, `tty` tile header, and watched table, updating `StatusDot` brings the CLI icon + 4-state pip to all status-dot surfaces uniformly.
2. **Inbuilt CLI Icons from `@lobehub/icons-static-svg`**:
   - Embed official vector SVG paths from `@lobehub/icons-static-svg` (`1.107.0`) for all 8 `gig` CLIs (`claude`, `codex`, `pi`, `gemini`, `copilot`, `kimi`, `opencode`, `agy`/`antigravity`) plus popular `tu` CLIs (`amp`, `goose`, `kilocode`, `qwen`, `cursor`), a generic robot/agent fallback (for any custom user-defined `gig` CLI per Constitution Principle III), and the **`>_` terminal icon** when no agent is running.
3. **4-State Presence Pip Vocabulary (`none` · `working` · `waiting` · `unread`)**:
   - **`none`** (*Not done anything, not doing anything — idle & read*): Render **only the CLI/Terminal icon** — **no bottom-right pip**.
   - **`waiting`** (*Waiting for user / blocked*, `win.agentState === "waiting"`): Render the CLI icon + a **bottom-right yellow dot** (`bg-signal-yellow` / `text-signal-yellow`) with the pulsating halo (`rk-waiting-halo`, static yellow ring under `prefers-reduced-motion`).
   - **`working`** (*Doing something* — `win.agentState === "active"` for agent windows, or `win.activity === "active"` for plain terminal windows): Render the CLI/Terminal icon + a **bottom-right solid blue dot** (`bg-signal-blue`).
   - **`unread`** (*Completed & unread* — an agent turn transitioned from active/working to idle while the user was viewing another tab, and the user has not selected/viewed this tab since): Render the CLI icon + a **bottom-right solid green dot** (`bg-accent-green`). Selecting/viewing the tab marks it read and returns it to **`none`**.
4. **Retirements from the Dot**:
   - **Retire `failed` red-center / 9px bullseye overlay**: PR failures are already shown by the right-edge PR glyph (`text-signal-red`). `StatusDotState.failed` is removed.
   - **Retire `fabPhase` (`building` blue vs `prReady` green) and `PHASE_HUE` journey colors from the dot**: Fab pipeline stage and PR state are carried by the right-edge PR glyph, the hover flyout card (`fab` register), the PANE panel, and the status bar.

## Why

1. **The problem**: The previous `StatusDot` encoded four different axes on a single 7px circle — workflow family (cool fab blue/green vs warm ad-hoc yellow vs gray floor), liveness shape (solid vs ring), fab review failure (9px red-center / bullseye), and waiting attention (yellow halo). This created 24+ visual combinations where:
   - Yellow meant both "ad-hoc agent" (core) and "waiting on user" (halo).
   - Idle tabs never looked idle — a parked Fab worktree stayed bright blue or green forever, and an idle ad-hoc agent stayed bright yellow forever.
   - Now that HexoKit knows which agent CLI is running in a tab (`win.agentProvider`, pane commands, `monitoredAgent`), users want to see **which CLI** is running (`claude`, `codex`, `pi`, `gemini`, `copilot`, `kimi`, `opencode`, `agy`, or `>_` terminal) at a glance.
   - Previously, when a background agent finished its turn (`working → idle`), its dot became indistinguishable from tabs that had been idle for days — there was no **`[Unread]`** signal telling the user *"this agent finished while you were away; click to read the result."*
2. **Consequence if unfixed**: High cognitive load scanning the sidebar, visual clutter on idle tabs, inability to tell which agent CLI owns a tab without opening the flyout/panel, and missed completions from background agents.
3. **Why Option C (Lobe CLI Icon + 4-State Presence Pip)**:
   - Combining the CLI icon and the 4-state bottom-right presence pip into a single `15px` leading slot takes almost no extra horizontal width compared to the old dot, preserves tab-name space, eliminates all dot clutter on idle/read tabs (`[None]` = icon only), and gives each pip color one unmistakable meaning: **Blue = Working**, **Yellow pulse = Waiting on you**, **Green = Completed & Unread (clears on read)**.

## What Changes

### 1. Inbuilt `@lobehub/icons` CLI & Terminal Icon Set (`app/frontend/src/components/cli-icons.tsx`)

Create `app/frontend/src/components/cli-icons.tsx` containing:
- Official vector SVG paths from `@lobehub/icons-static-svg` (`viewBox="0 0 24 24"`, rendered with `fill="currentColor"`):
  - `claude` (`Claude` starburst mark; also alias `claude-code`, `claudecode`)
  - `codex` (`Codex` mark with `>_` prompt inside; also alias `openai`)
  - `pi` (`Pi` geometric mark)
  - `gemini` (`Gemini` 4-point sparkle star; also alias `geminicli`, `gemini-cli`)
  - `copilot` (`GithubCopilot` visor/helmet mark; also alias `githubcopilot`, `github-copilot-cli`)
  - `kimi` (`Kimi` mark; also alias `kimi-code`, `moonshot`)
  - `opencode` (`OpenCode` concentric square mark)
  - `agy` (`Antigravity` delta mark; also alias `antigravity`)
  - `amp` (`Amp` triple-chevron mark)
  - `goose` (`Goose` mark)
  - `kilocode` (`Kilo Code` mark; also alias `kilo`)
  - `qwen` (`Qwen` mark; also alias `qwen-code`)
  - `cursor` (`Cursor` cube mark; also alias `cursor-agent`)
  - `agent` (generic robot/agent icon fallback for any custom CLI defined in `gig`, honoring Constitution III)
  - `terminal` (`>_` prompt icon when no agent is running)
- `resolveWindowCli(win: WindowInfo): CliIconId`:
  1. Check `win.agentProvider` (trimmed, lowercased): if non-empty, map known CLI names/aliases to their canonical `CliIconId`, or `"agent"` for any custom provider string.
  2. Else check `win.monitoredAgent` (trimmed, lowercased) against known CLI names.
  3. Else inspect the active pane's `command` (`win.panes?.find(p => p.isActive)?.command`), `win.paneCommand`, and any pane's `command` in `win.panes`: strip path prefix, lowercase, and match against known agent CLI binary/comm names (`claude`, `claude-code`, `codex`, `pi`, `gemini`, `gemini-cli`, `copilot`, `github-copilot-cli`, `kimi`, `kimi-code`, `opencode`, `agy`, `antigravity`, `amp`, `goose`, `kilo`, `kilocode`, `qwen`, `qwen-code`, `cursor`, `cursor-agent`).
  4. Else if `hasFreshAgent(win)` (`win.agentState` is `"active" | "waiting" | "idle"`), return `"agent"`.
  5. Otherwise return `"terminal"`.

### 2. 4-State Presence Model & Per-Viewer Unread Tracker (`app/frontend/src/components/pr-status-model.ts` & `app/frontend/src/lib/tab-unread.ts`)

- **4-State Model in `pr-status-model.ts`**:
  - `export type DotStatus = "none" | "working" | "waiting" | "unread";`
  - `export type StatusDotState = { status: DotStatus; cli: CliIconId; waiting?: boolean };`
  - `export const PIP_COLOR: Record<Exclude<DotStatus, "none">, string> = { working: "bg-signal-blue", waiting: "bg-signal-yellow", unread: "bg-accent-green" };`
  - `statusDotState(win: WindowInfo, opts?: { unread?: boolean }): StatusDotState`:
    - Resolve `cli = resolveWindowCli(win)`.
    - Is an agent present? `isAgent = cli !== "terminal" || hasFreshAgent(win)`.
    - Precedence:
      1. `win.agentState === "waiting"` → `{ status: "waiting", cli, waiting: true }`
      2. `(isAgent ? win.agentState === "active" : win.activity === "active")` → `{ status: "working", cli }`
      3. `opts?.unread === true` → `{ status: "unread", cli }`
      4. Otherwise → `{ status: "none", cli }`
  - Retire `DotPhase`, `DotShape`, `fabPhase`, `PHASE_HUE`, and `StatusDotState.failed` from the dot model (keep `PR_STATE_COLORS`, `PR_CHECKS_COLORS`, `PR_REVIEW_COLORS`, `FAB_STATE_COLORS`, `isFailish`, `prOwnsGlyph`, and `prGlyphColor` untouched).

- **Per-Viewer Unread Store (`app/frontend/src/lib/tab-unread.ts`)**:
  - Tracks unread completed agent turns per window (`key = ${server}:${windowId}`, or bare `windowId` when `server` is omitted) with `localStorage` persistence under `hexokit-unread-tabs` (Constitution IV: per-viewer state lives in `localStorage`).
  - `observeSessionsForUnread(server: string, windows: WindowInfo[], activeWindowId?: string | null)`:
    - Records the last observed `agentState` per window key.
    - If a window is currently selected/viewed (`win.windowId === activeWindowId`), removes it from `unreadSet` and records its state.
    - If a non-selected window transitions from `agentState === "active"` (or `"waiting"`) to `agentState === "idle"`, adds its key to `unreadSet`.
    - If a window enters `agentState === "active"` or `"waiting"`, removes any prior unread mark so the new turn will mark unread fresh upon completion.
  - `markWindowRead(server: string | undefined, windowId: string)`:
    - Clears the window's unread state immediately when the user clicks/selects the tab or navigates to `/$server/$window`.
  - `useWindowUnread(server: string | undefined, windowId: string): boolean`:
    - React hook via `useSyncExternalStore` subscribing to unread state for that window.

### 3. `StatusDot` Rendering & Accessible Label (`app/frontend/src/components/status-dot.tsx` & `status-dot-label.ts`)

- **`StatusDot({ win, server, unread, watched, decorative })`**:
  - Computes `isUnread = unread ?? useWindowUnread(server, win.windowId)` and `state = statusDotState(win, { unread: isUnread })`.
  - Renders a `relative inline-flex items-center justify-center w-[15px] h-[15px] shrink-0` container with `role="img"` and `aria-label={label}` (unless `decorative` is true, which sets `aria-hidden="true"`).
  - Inside the container:
    1. The `15px` `<CliIcon cli={state.cli} />` SVG (`data-testid="status-cli-icon"`, `data-cli={state.cli}`), dimmed slightly (`opacity-60`) when `state.cli === "terminal"` and `state.status === "none"`, otherwise `text-text-secondary group-hover:text-text-primary`.
    2. When `state.status !== "none"`: a bottom-right corner pip (`data-testid="status-pip"`, `data-status={state.status}`) — `absolute -right-[2px] -bottom-[1.5px] w-[6px] h-[6px] rounded-full ring-[1.5px] ring-bg-chrome` with `${PIP_COLOR[state.status]}` and `${state.waiting ? " rk-waiting-halo" : ""}`.
    3. When `watched` is defined: the existing neutral `1px` watched underbar (`data-testid="status-dot-watched-bar"`, `data-stale={watched.stale ? "true" : undefined}`) positioned `-bottom-[3.5px]` beneath the icon.
- **`dotLabel(win, state, watched?)` (`status-dot-label.ts`)**:
  - Composes `<cliName> — <statusWord>[ — watched]`:
    - `cliName`: `state.cli` (e.g., `"claude"`, `"codex"`, `"pi"`, `"gemini"`, `"copilot"`, `"kimi"`, `"opencode"`, `"agy"`, `"agent"`, `"terminal"`).
    - `statusWord`:
      - `waiting` → `win.agentIdleDuration ? \`waiting \${win.agentIdleDuration}\` : "waiting"`
      - `working` → `"working"`
      - `unread` → `"completed (unread)"`
      - `none` → `"idle"`
    - `watched` suffix: `" — watched"` (or `" — watched (operator stale)"` when `watched.stale`), appended last.
    - Examples: `"claude — idle"`, `"pi — working"`, `"claude — waiting 3m"`, `"codex — completed (unread)"`, `"terminal — idle"`, `"claude — idle — watched"`.

### 4. Wire Unread Observation & Tab Selection + Preserve Wiki Design Study

- Wire `observeSessionsForUnread` in the session/sidebar state path and `markWindowRead` on tab selection / active window change so background agent completions (`active → idle`) automatically light the green `[Unread]` pip and selecting the tab clears it to `[None]`.
- Thread `server` to `<StatusDot win={win} server={srv} ... />` in `window-row.tsx` and `session-tiles.tsx`.
- Save the interactive design study at `docs/wiki/tab-cli-and-status-studies.html` and add its row to `docs/specs/index.md`, updating `docs/specs/status-pyramid.md`, `docs/site/status-dot.md`, and `docs/memory/run-kit/ui/status-signals.md`.

## Affected Memory

- `run-kit/ui/status-signals`: (modify) Update StatusDot documentation from the 4-hue × 2-shape + failed-center model to the Option C Lobe CLI Icon + 4-state bottom-right presence pip (`none`, `working` blue, `waiting` pulsating yellow, `unread` green clearing on tab read).

## Impact

- **Frontend components**:
  - `app/frontend/src/components/cli-icons.tsx` (new — inbuilt `@lobehub/icons` SVGs + `resolveWindowCli`)
  - `app/frontend/src/lib/tab-unread.ts` (new — per-viewer unread completion store backed by `localStorage`)
  - `app/frontend/src/components/pr-status-model.ts` (replace `DotPhase`/`DotShape`/`fabPhase`/`PHASE_HUE`/`failed` with `DotStatus`/`PIP_COLOR`/`statusDotState`)
  - `app/frontend/src/components/status-dot-label.ts` (update `dotLabel` to `<cli> — <status>[ — watched]`)
  - `app/frontend/src/components/status-dot.tsx` (render Lobe CLI / Terminal icon + optional 4-state bottom-right pip + optional watched underbar)
  - `app/frontend/src/components/sidebar/window-row.tsx`, `app/frontend/src/components/sidebar/index.tsx`, `app/frontend/src/components/session-tiles/session-tiles.tsx` (thread `server` and unread observation / read clearing)
- **Tests**:
  - `app/frontend/src/components/pr-status-model.test.ts`
  - `app/frontend/src/components/status-dot.test.tsx`
  - `app/frontend/src/signal-color-tokens.test.ts`
  - `app/frontend/src/components/sidebar/window-row.test.tsx`
  - `app/frontend/src/components/sidebar/row-flyout-card.test.tsx`
  - `app/frontend/tests/e2e/row-minimalism.spec.ts`
  - Demo spec for PR evidence (`just demo`)
- **Docs**:
  - `docs/wiki/tab-cli-and-status-studies.html`
  - `docs/specs/status-pyramid.md`, `docs/specs/index.md`, `docs/site/status-dot.md`

## Open Questions

None — all design choices were locked interactively with the user during `/fab-discuss`.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Use Option C (15px CLI/Terminal icon + 6px bottom-right status pip) with 4 states: `none` (icon only), `waiting` (pulsating yellow pip), `working` (solid blue pip), `unread` (solid green pip, clears on tab read) | Explicitly specified by the user in `/fab-discuss` | S:98 R:90 A:95 D:98 |
| 2 | Certain | Use official `@lobehub/icons-static-svg` vector paths for all supported agent CLIs (`claude`, `codex`, `pi`, `gemini`, `copilot`, `kimi`, `opencode`, `agy`, `amp`, `goose`, `kilocode`, `qwen`, `cursor`) + generic agent fallback + `>_` terminal icon when no agent is running | Explicitly requested by the user ("use lobe-icons" + terminal logo when no agent is running) and satisfies Constitution III | S:95 R:92 A:95 D:95 |
| 3 | Certain | Retire the `failed` red-center / bullseye dot overlay and Fab stage hues from the dot | Explicitly requested by the user ("The 'failed' state (red center) - is no longer required as the PR color shows that. Fab states - see if they can be combined into something else.") | S:96 R:90 A:95 D:95 |
| 4 | Confident | Track `[Unread]` per-viewer in `localStorage` (`hexokit-unread-tabs`), setting unread when a non-selected window's agent transitions from `active`/`waiting` to `idle` and clearing it when the window is selected/viewed | Matches Constitution Principle IV (per-viewer UI state lives in `localStorage`) and requires no backend schema change | S:85 R:90 A:90 D:88 |
| 5 | Confident | Keep the `watched` 1px neutral underbar beneath the CLI icon and keep the right-edge PR glyph (`prOwnsGlyph`/`prGlyphColor`/`prGlyphIcon`) unchanged | Preserves operator watchlist visibility and remote PR health signaling while simplifying the dot | S:85 R:90 A:92 D:90 |

5 assumptions (3 certain, 2 confident, 0 tentative, 0 unresolved).
