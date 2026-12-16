# Intake: Mid-Conversation Agent Switching Launcher UI (H2)

**Change**: 261216-w1sa-agent-switch-launcher-ui
**Created**: 2026-12-16

## Origin

> Execute step H2 (Frontend: TabLauncherOverlay A2 MRU preset strip + searchable popover, Cmd+T/Cmd+D wiring, widened Row 2 gate, Cmd+K switch actions, unit + e2e + just demo PR evidence) of the plan at /home/sahil/code/sahil87/hexokit/fab/plans/sahil/26-12-16-mid-conversation-agent-switching.md. Read the whole plan first (Decisions and Rules bind you), then implement only the H2 Brief.

This is step **H2** of the cross-repo plan `fab/plans/sahil/26-12-16-mid-conversation-agent-switching.md`, following the merged `gig` release (`G1`/`RG`) and HexoKit backend change **H1** (`261216-x2bp-agent-switch-backend`, already present in this branch). The visual and interaction design is locked by the companion study [`docs/wiki/cmd-t-agent-switch-studies.html`](../../../docs/wiki/cmd-t-agent-switch-studies.html) (**Variant A2**).

### Binding Plan Decisions (do not reopen)

- **UI placement & variant**: **Option A2** inside `TabLauncherOverlay` (`[● Auto]` + up to 3 MRU preset chips + `[All N ▾ P]` searchable popover + resolved session/transfer subline). Preserves the 2×3 matrix and instant `1`–`6` hotkeys, gives 1-click access to daily presets, and scales to 12+ presets without wrapping.
- **Target vocabulary**: **gig presets** (resolving the `session` role `{cli, model, effort}` and stamping `@rk_win_agent_preset` on the new tab).
- **Safety / destination model**: **100% additive — never kills or replaces the current pane.** All "This directory" actions (`1`, `2`, `3`) open a new tab (`⌘T`) or split (`⌘D`) in the same folder, leaving the source agent running untouched.
- **Row 1 (`2`/`5`) bonus behavior**: Choosing a preset in the A2 bar also applies to **Row 1 (`Start <preset>`)** (`2`/`5` fresh agent, `3`/`6` switch/fork chat; `1`/`4` terminal unaffected).
- **Scope boundary**: Implement **only** H2 (frontend + tests + e2e + `just demo` PR evidence + memory updates). Do not modify `gig` or reopen H1 backend contracts.

## Why

H1 (`261216-x2bp-agent-switch-backend`) added backend support for `GET /api/gig/presets` returning per-preset `session: {cli, model, effort}` and CLI `can: {fork, export, import}` flags, as well as `POST /api/windows/{windowId}/fork?...&agent_preset=<name>` routing through `gig switch --prepare --json` and widening same-CLI branching to any export-capable agent (`agy`, `copilot`, `opencode`, `kimi`).

Without H2, none of those capabilities are reachable in the UI:
1. `TabLauncherOverlay` (`⌘T` / `⌘D`) has no preset picker, cannot switch an active conversation to another gig preset/agent, and still gates Row 2 strictly on `canFork` — leaving `agy`, `copilot`, `opencode`, and `kimi` disabled even for same-CLI branching.
2. Users switching agents mid-conversation have no visual confirmation of the target preset's resolved `{cli, model, effort}` or transfer fidelity (`native` / `canonical` / `prompt`) before launching.
3. The command palette (`⌘K`) and sidebar flyout have no keyboard/mouse switch-agent actions, violating Constitution V (Keyboard-First) parity with the launcher.

Variant A2 inside `TabLauncherOverlay` keeps the 2×3 matrix muscle memory (`1`–`6`, arrows, `Tab` tab/split) intact while adding 1-click MRU chips, `[`/`]` cycling, and a `P`-triggered searchable popover that handles 12+ presets without vertical bloat.

## What Changes

### 1. API Client & Cached Gig Launcher Data

- **`app/frontend/src/api/client.ts`**:
  - Define `GigApplied = { cli: string; model: string; effort: string }` (or inline `session?: { cli: string; model: string; effort: string }`) and add `session?: { cli: string; model: string; effort: string }` to both `GigPresetRow` and `FabAgentPreset`.
  - Extend `GigCli["can"]` with `fork?: boolean; export?: boolean; import?: boolean` (matching H1's `gigsettings.CLICan`).
  - Define `ForkTransferMode = "fork" | "native" | "canonical" | "prompt"` and `ForkWindowResult = RiffSpawnResult & { worktreePath?: string; mode?: ForkTransferMode; targetCli?: string }`.
  - Update `forkWindow(server: string, windowId: string, where: ForkWhere = "checkout", detached = false, agentPreset?: string): Promise<ForkWindowResult>` to append `params.set("agent_preset", agentPreset)` when `agentPreset` is non-empty.
- **`app/frontend/src/lib/agent-presets.ts`**:
  - Extend `MachineAgentPresetInfo` with `clis?: GigCli[]`.
  - Update `loadMachineAgentPresetInfo()` to preserve `session: p.session` when mapping `doc.presets` into `FabAgentPreset[]` and to include `clis: doc.clis` from the single cached `GET /api/gig/presets` read (30 s TTL, invalidated by `invalidateMachineAgentPresets()`).
- **`app/frontend/src/hooks/use-machine-agent-preset-info.ts`** (or new `app/frontend/src/hooks/use-gig-launcher-data.ts`):
  - Expose cached `{ presets, clis, machineDefault }` (already populated via `loadMachineAgentPresetInfo()` on app mount) so `TabLauncherOverlay` renders immediately on `⌘T` / `⌘D` bloom with zero loading flicker.

### 2. Pure Launcher Preset MRU Store (`app/frontend/src/lib/launcher-preset-mru.ts`)

- Backed by `localStorage` key `hexokit-launcher-preset-mru` (JSON array of up to `3` preset name strings).
- Pure helper functions:
  - `LAUNCHER_PRESET_MRU_KEY = "hexokit-launcher-preset-mru"`
  - `LAUNCHER_PRESET_MRU_MAX = 3`
  - `readPresetMru(storage?: Storage): string[]` — safely parses stored JSON array of strings (returns `[]` on absent/corrupt/unavailable storage).
  - `writePresetMru(names: readonly string[], storage?: Storage): void` — persists deduplicated list capped at 3 (swallows quota/unavailable storage errors).
  - `resolvePresetMru(stored: readonly string[], presets: readonly FabAgentPreset[], inheritedName?: string): string[]`:
    - Filters `stored` to names present in `presets` (deduplicated, preserving order, max 3).
    - When the filtered list is empty (first use or all stored presets deleted), seeds up to 3 presets from `presets`:
      1. First pass: pick presets whose `session?.cli` is distinct from already-picked CLIs and different from the inherited preset's `session?.cli` (excluding `inheritedName` itself).
      2. Second pass (if fewer than 3): fill remaining slots with any presets not yet picked (preferring distinct `session?.cli`, then remaining presets in order).
  - `promotePresetMru(current: readonly string[], presetName: string): string[]` — moves `presetName` to index `0`, removes duplicates, slices to max `3`. Selecting `Auto` (`null`) does not modify MRU order.

### 3. Pure Launcher Model (`app/frontend/src/lib/tab-launcher.ts`)

- Extend `TabLauncherContext`:
  ```ts
  export type LauncherCliCap = {
    canExport: boolean;
    canImport: boolean;
    canFork: boolean;
  };

  export type TransferMode = "native" | "canonical" | "prompt";

  export type TabLauncherContext = {
    inGitRepo: boolean;
    canFork: boolean;
    canExport?: boolean;
    splitAvailable: boolean;
    agentProvider?: string;
    agentPaneAvailable?: boolean;
    /** Explicit preset selection (`null` or `undefined` = Auto). */
    selectedPreset?: FabAgentPreset | null;
    /** Resolved workspace/group/machine default preset for Row 1 preview when Auto. */
    inheritedPreset?: FabAgentPreset | null;
    /** CLI capability map built from `GET /api/gig/presets` `clis`. */
    cliCaps?: ReadonlyMap<string, LauncherCliCap>;
  };
  ```
- **Widened Row 2 gate in `disabledReasonForOption(option, ctx)`**:
  - `option.requiresGit && !ctx.inGitRepo` → `"not a git repo"`.
  - `option.requiresFork`:
    - When `selectedPreset` is `null`/`undefined` (`Auto`): enabled if `ctx.canFork || Boolean(ctx.canExport)`. If disabled: `ctx.agentProvider ? "${ctx.agentProvider} cannot fork" : ctx.agentPaneAvailable ? "session not tracked" : "no active agent"`.
    - When `selectedPreset` is non-null: enabled if `Boolean(ctx.canExport)`. If disabled: `ctx.agentProvider ? "${ctx.agentProvider} cannot export" : ctx.agentPaneAvailable ? "session not tracked" : "no active agent"`.
- **Transfer fidelity helper `resolveTransferMode(srcCli, targetCli, cliCaps)`**:
  - Returns `null` if `!srcCli || !targetCli`.
  - Looks up `srcInfo = cliCaps?.get(srcCli)` and `tgtInfo = cliCaps?.get(targetCli)`.
  - If `srcInfo && !srcInfo.canExport` or `!tgtInfo`, returns `null`.
  - If `srcCli === targetCli && tgtInfo.canImport`, returns `"native"`.
  - If `tgtInfo.canImport`, returns `"canonical"`.
  - Otherwise returns `"prompt"`.
- **Formatting & option copy helpers**:
  - `shortModelName(model: string): string` — returns last `/`-separated segment (e.g. `google-vertex/gemini-4-neon` → `gemini-4-neon`).
  - `formatPresetSession(preset: FabAgentPreset): string` — joins `[shortModelName(preset.session.model), preset.session.effort].filter(Boolean)` with `" · "` (empty string if `preset.session` is absent).
  - `titleForOption(option, ctx)`:
    - Row 0 (`term-here`, `term-wt`): `option.title` (`"Start new terminal"`).
    - Row 1 (`agent-here`, `agent-wt`): `ctx.selectedPreset ? "Start " + ctx.selectedPreset.name : option.title` (`"Start new agent"`).
    - Row 2 (`fork-here`, `fork-wt`):
      - When disabled or `!ctx.agentProvider`: `option.title`.
      - When `Auto` (`!ctx.selectedPreset`): `"Fork " + ctx.agentProvider + " chat"`.
      - When explicit preset with `targetCli === ctx.agentProvider`: `"Fork → " + ctx.selectedPreset.name`.
      - When explicit preset with `targetCli !== ctx.agentProvider`: `"Switch → " + ctx.selectedPreset.name`.
  - `subtitleForOption(option, ctx)`:
    - Row 0: `option.subtitle`.
    - Row 1: let `eff = ctx.selectedPreset ?? ctx.inheritedPreset`. If `eff?.session?.cli`:
      - `agent-here`: `${eff.session.cli}${sessionBits ? " · " + sessionBits : ""}`
      - `agent-wt`: `Worktree · ${eff.session.cli}${shortModel ? " · " + shortModel : ""}`
      - Otherwise fall back to `option.subtitle`.
    - Row 2 (when enabled and `ctx.agentProvider`):
      - Cross-CLI switch (`targetCli && targetCli !== src`): `fork-here` → `${src} → ${targetCli}`, `fork-wt` → `Worktree · ${src} → ${targetCli}`.
      - Same-CLI explicit preset (`chosen && targetCli === src`): `fork-here` → `${src}${sessionBits ? " · " + sessionBits : ""}`, `fork-wt` → `Worktree · ${shortModel || src}`.
      - `Auto`: `fork-here` → `ctx.canFork ? "Branch " + src + " chat here" : "Copy " + src + " chat here"`, `fork-wt` → `Fresh worktree + ${src} ${ctx.canFork ? "fork" : "chat"}`.
  - `badgeForOption(option, ctx): TransferMode | null`:
    - Only for enabled Row 2 options (`fork-here`, `fork-wt`): returns `resolveTransferMode(ctx.agentProvider, targetCli, ctx.cliCaps)`.
  - `buildCliCapsMap(clis?: readonly GigCli[]): ReadonlyMap<string, LauncherCliCap>` — converts `GET /api/gig/presets` `clis` into the lookup map.

### 4. `TabLauncherOverlay` Variant A2 UI (`app/frontend/src/components/tab-launcher-overlay.tsx`)

- **Props additions** (all optional so existing call sites/tests stay backward-compatible):
  - `canExport?: boolean`
  - `presets?: readonly FabAgentPreset[]`
  - `clis?: readonly GigCli[]`
  - `inheritedPresetName?: string`
  - `onLaunch: (actionId: TabLauncherActionId, destination: TabLauncherDestination, agentPreset?: string) => void`
- **Preset bar mounting**:
  - Rendered between the header (`New Tab` / `Split View — New Tab`) and the 2×3 matrix **only when `(presets?.length ?? 0) > 0`**. When gig is absent or returns no presets, the bar is omitted cleanly.
  - On each fresh bloom (`startHold` / `openBloomed` / `dismiss`), reset `selectedPresetName` to `null` (`Auto`), `popoverOpen` to `false`, and `search` to `""`, and reload resolved MRU from `localStorage`.
- **A2 Quick Row**:
  - Left chip strip (`data-testid="launcher-preset-chips"`):
    - `[● Auto]` chip (`data-testid="launcher-preset-chip-auto"`, `aria-pressed={selectedPresetName === null}`).
    - Up to 3 MRU chips (`data-testid="launcher-preset-chip-<name>"`, `aria-pressed={selectedPresetName === p.name}`), each rendering `<CliIcon cli={resolveCliIcon(p.session?.cli)} size={12} decorative />` + truncated preset name. If `[`/`]` cycles to a preset outside the top 3 MRU, display that active preset in the chip strip without mutating `localStorage` until the user clicks, picks from the popover, or launches with it.
  - Right toggle button (`data-testid="launcher-preset-all-btn"`, `aria-expanded={popoverOpen}`): `All {presets.length} ▾` + `<kbd>P</kbd>`.
- **Resolved Subline (`data-testid="launcher-preset-subline"`)**:
  - Left:
    - When explicit preset chosen: `session: <cli> · <model> · <effort>` (with `<cli>` emphasized).
    - When `Auto`: `inherited: <name> (<cli> · <model> · <effort>)` when `inheritedPreset` exists, else `inherited: gig defaults`.
  - Right:
    - When active pane has an agent and `transferMode` is resolved: fidelity badge (`<src> → <target> · canonical` for cross-CLI, `<src> · native` or `<src> · prompt` for same-CLI), styled with distinct tokens (green for `native`, blue for `canonical`, amber for `prompt`).
    - When no active agent: muted `fresh agent only`.
- **Searchable Popover (`data-testid="launcher-preset-popover"`)**:
  - Positioned cleanly anchored inside/over the launcher card (`z-20`, bounded max-height scrollable list).
  - Auto-focuses search input (`data-testid="launcher-preset-search"`, `placeholder="Filter ${presets.length} presets by name, CLI, or model…"`).
  - Filters case-insensitively across `preset.name`, `preset.session?.cli`, and `preset.session?.model`.
  - Ordering:
    1. `Auto (inherited / same CLI)` (shown when query is empty or matches `"auto inherited default same"`).
    2. `Custom` group (`source === "user"`).
    3. `Repo` group (`source === "repo"`, omitted if empty).
    4. `Built-in` group (`source === "shipped"`).
  - Each preset row shows `<CliIcon />`, preset name, `<cli> · <model> · <effort>`, and transfer mode badge (when source agent is active).
  - Selecting a row sets `selectedPresetName`, promotes to MRU (when non-null) and writes `localStorage`, closes the popover, clears `search`, and returns focus to `dialogRef.current`.
- **Keyboard layering & matrix updates**:
  - When **popover is open**:
    - `Escape`: closes popover + clears search + returns focus to `dialogRef.current` (does **not** dismiss the `TabLauncherOverlay`).
    - `ArrowDown` / `ArrowUp`: moves highlighted popover index (wrapping).
    - `Enter`: picks highlighted popover item and closes popover.
    - All matrix shortcuts (`1`–`6`, `[`, `]`, `Tab`, `P`, `ArrowLeft`/`ArrowRight`) are suppressed while the popover is open so typing in the search box never launches an action or toggles destination.
  - When **bloomed and popover is closed**:
    - `[` / `]`: cycle `selectedPresetName` across `[null, ...presets.map(p => p.name)]` (wrapping). If the currently selected matrix cell becomes disabled (e.g. non-exportable source when leaving `Auto`), clamp matrix selection to an enabled cell.
    - `p` / `P` (no Cmd/Ctrl/Alt): opens the searchable popover, resets `popIndex` to `0`, focuses search input.
    - `Tab`: toggles `New Tab` / `Split`.
    - `↑↓←→` + `Enter` and `1`–`6`: launch immediately with `selectedPresetName ?? undefined`, promoting `selectedPresetName` into MRU on launch if non-null.
    - `Escape`: dismisses the overlay.
  - Matrix cell rendering uses `titleForOption(opt, launcherCtx)`, `subtitleForOption(opt, launcherCtx)`, and renders the `badgeForOption(opt, launcherCtx)` fidelity badge inline on Row 2 cells.
  - Footer right hint displays `[/] preset · P search · Tab tab/split · Esc dismiss` when presets are present (and retains `Tab tab/split · Esc dismiss` when absent).

### 5. `⌘T` / `⌘D` Launch Wiring & `useForkWindow` (`app/frontend/src/app.tsx`, `app/frontend/src/hooks/use-fork-window.ts`)

- **`app/frontend/src/hooks/use-fork-window.ts`**:
  - Extend signature to `(server: string, windowId: string, where?: ForkWhere, agentPreset?: string) => Promise<void>`.
  - Ghost window name uses `agentPreset ? "${src.name}-${agentPreset}" : "${src.name}-fork"` (matching H1's `forkWindowNameBase`).
  - Pass `agentPreset` to `forkWindow(server, windowId, where, false, agentPreset)`.
  - On success when `agentPreset` is provided: toast `Switched to ${agentPreset}${res.mode ? " (" + res.mode + ")" : ""}` (`"info"`), then navigate to `res.windowId` when present.
  - On error: remove ghost and toast `err.message || (agentPreset ? "Failed to switch agent" : "Failed to fork conversation")`.
- **`app/frontend/src/app.tsx`**:
  - Consume `useMachineAgentPresetInfo()` (providing `presets`, `clis`, `machineDefault`) alongside `resolveAgentPreset` for `launcherWindow` (`own: launcherWindow?.agentPreset`, `group: launcherSession?.agent_preset`, `workspace: currentServerInfo?.agent_preset`, `machineDefault`).
  - Pass `canFork={launcherWindow?.agentCanFork === true}`, `canExport={launcherWindow?.agentCanExport === true}`, `presets={machinePresetInfo?.presets}`, `clis={machinePresetInfo?.clis}`, and `inheritedPresetName={resolvedLauncherPreset.name}` to `<TabLauncherOverlay />`.
  - Update `executeTabLauncherAction(actionId, destination, agentPreset?)`:
    - `term-here` / `term-wt`: ignore `agentPreset`.
    - `agent-here` (`tab` & `split`): pass `agentPreset` to `spawnRiff(server, targetSession, { where: "checkout", detached, agentPreset })`; toast mentions `agentPreset` when set.
    - `agent-wt` (`tab` & `split`): pass `agentPreset` to `spawnRiff(server, targetSession, { where: "worktree", detached, agentPreset })`; toast mentions `agentPreset` when set.
    - `fork-here` / `fork-wt`:
      - `tab`: call `handleForkWindow(server, curWin.windowId, where, agentPreset)`.
      - `split`: toast `"Switching to " + agentPreset + " in split…"` (or `"Forking conversation in split…"`), call `forkWindow(server, curWin.windowId, where, true, agentPreset)`, toast `Switched to ${agentPreset}${res.mode ? " (" + res.mode + ")" : ""}` on success when `agentPreset` is set, and call `applyNewWindowToSplit(res.windowId, originWindowId)`.

### 6. Command Palette Parity & Widened Fork Gate (`app/frontend/src/lib/palette/fork.ts`, `app/frontend/src/components/sidebar/row-flyout-card.tsx`, `app/frontend/src/app.tsx`)

- **`app/frontend/src/components/sidebar/row-flyout-card.tsx`**:
  - Update `canForkWindow(win: WindowInfo)` to return `win.agentCanFork === true || win.agentCanExport === true` so export-capable non-native-fork CLIs (`agy`, `copilot`, `opencode`, `kimi`) can branch conversations from the sidebar flyout, `+ Tab` caret menu, and `⌘K` `Tab: Fork` / `Tab: Fork in New Worktree` (matching H1's widened `/fork` backend gate).
- **`app/frontend/src/lib/palette/fork.ts`**:
  - Add `buildSwitchAgentActions(win, { presets, clis, onSwitch })`:
    - Returns `[]` unless `win.agentCanExport === true` and `presets.length > 0`.
    - Registers two `subList` palette actions (Constitution V):
      1. `id: "switch-agent-window"`, `label: "Tab: Switch Agent…"`, `subList: { placeholder: "Choose an agent preset (same directory)", rows: ... }`
      2. `id: "switch-agent-window-worktree"`, `label: "Tab: Switch Agent in New Worktree…"`, `subList: { placeholder: "Choose an agent preset (new worktree)", rows: ... }`
    - Each preset row shows `label: p.name` and `description` combining `<cli> · <model> · <effort>` and resolved transfer mode (`native` / `canonical` / `prompt`) when available (falling back to `p.description`).
    - Picking a row invokes `onSwitch(where, p.name)` → `handleForkWindow(server, currentWindow.windowId, where, p.name)`.
- **`app/frontend/src/app.tsx`**:
  - Include `buildSwitchAgentActions(...)` inside `windowActions` right after `buildForkWindowActions(...)` when `!isDaemonServer`.

### 7. Tests, Playwright E2E & `just demo` PR Evidence

- **Vitest unit tests**:
  - `app/frontend/src/api/client.test.ts` — `forkWindow` with `agentPreset`, `getGigPresets` decoding `session` & `can.{fork,export,import}`.
  - `app/frontend/src/lib/agent-presets.test.ts` — `loadMachineAgentPresetInfo` preserving `session` and `clis`.
  - `app/frontend/src/lib/launcher-preset-mru.test.ts` — seeding with diverse CLIs, stale-name filtering, promotion, max-3 cap, corrupt/missing `localStorage`.
  - `app/frontend/src/lib/tab-launcher.test.ts` — `resolveTransferMode`, widened Row 2 gate (`canExport` vs `canFork`, `Auto` vs explicit preset), `titleForOption`, `subtitleForOption`, `badgeForOption`.
  - `app/frontend/src/components/tab-launcher-overlay.test.tsx` — A2 chip rendering, MRU promotion, `[`/`]` cycling, `P` popover search & keyboard nav, `Esc` layering (closes popover without dismissing overlay), `1`–`6` suppressed while popover open, `onLaunch` receiving `agentPreset`, graceful no-gig omission.
  - `app/frontend/src/hooks/use-fork-window.test.tsx` — `agentPreset` ghost name, `forkWindow` forwarding, switch toast with mode.
  - `app/frontend/src/lib/palette/fork.test.ts` — widened `canForkWindow` + `buildSwitchAgentActions` sub-list rows & callbacks.
  - `app/frontend/src/components/sidebar/row-flyout-card.test.tsx` — `canForkWindow` accepts `agentCanExport: true`.
  - `app/frontend/src/app.test.tsx` — `⌘T` / `⌘D` preset launch and `⌘K` `Tab: Switch Agent…` wiring.
- **Playwright E2E** (`app/frontend/tests/e2e/cmd-t-agent-switch.spec.ts` with file-header and per-`test()` `Proves:` / `Steps:` JSDoc comments per Constitution § Test Intent Comments):
  - `⌘T` & `⌘D` A2 preset strip rendering with `[● Auto]`, 3 MRU chips, `All N ▾ P`, and resolved session/fidelity subline.
  - `P` searchable popover filtering + `↑`/`↓`/`Enter` selection + `Esc` closes popover without dismissing overlay.
  - MRU persistence across overlay close/re-open (`localStorage` `hexokit-launcher-preset-mru`).
  - Switching an active `claude` tab to `codex` (verifying `POST /api/windows/@1/fork?...&agent_preset=codex` and toast) and Row 1 fresh agent launch with preset (`POST /api/riff` with `agent_preset`).
  - Widened Row 2 gate on an `agy` tab (`agentCanFork: false, agentCanExport: true`) allowing both `Auto` fork and explicit preset switch.
  - `⌘K` `Tab: Switch Agent…` and `Tab: Switch Agent in New Worktree…` sub-list flow.
- **PR Evidence (`just demo`)**:
  - Add `app/frontend/tests/demo/cmd-t-agent-switch.demo.ts` covering both desktop (1280×800: `⌘T`/`⌘D` A2 preset strip, `P` popover search, `codex` switch, `⌘K` switch) and mobile (375×812: `⌘K` `Tab: Switch Agent…` / sidebar flyout fork for `agy`), recorded with `just demo cmd-t-agent-switch --before` on the throwaway rig.
- **Verification gates**: `just lint`, `just test`, `just build`.

## Affected Memory

- `hexokit/ui/dialogs-and-state`: (modify) document `TabLauncherOverlay` Variant A2 preset strip, MRU `localStorage` key (`hexokit-launcher-preset-mru`), searchable popover, and `loadMachineAgentPresetInfo` caching `session` + `clis`.
- `hexokit/ui/keyboard-and-palette`: (modify) document `TabLauncherOverlay` preset keyboard controls (`[`/`]`, `P`, popover `Esc` layering) and `⌘K` `Tab: Switch Agent…` / `Tab: Switch Agent in New Worktree…` sub-list actions.
- `hexokit/ui/sidebar`: (modify) document widened `canForkWindow` (`agentCanFork || agentCanExport`) unlocking flyout fork for export-capable non-native-fork CLIs (`agy`, `copilot`, `opencode`, `kimi`).
- `hexokit/api-and-sockets`: (modify) note SPA client contract for `forkWindow` `agent_preset` query parameter, `mode`/`targetCli` response fields, and `GET /api/gig/presets` `session`/`can` consumption.
- `hexokit/xk-riff`: (modify) note frontend consumption of switch `mode`/`targetCli` receipts in `TabLauncherOverlay` and `useForkWindow`.

## Impact

- **Frontend API & state**: `app/frontend/src/api/client.ts`, `app/frontend/src/lib/agent-presets.ts`, `app/frontend/src/hooks/use-machine-agent-preset-info.ts`, `app/frontend/src/hooks/use-fork-window.ts`, `app/frontend/src/lib/launcher-preset-mru.ts` (new).
- **Launcher model & overlay**: `app/frontend/src/lib/tab-launcher.ts`, `app/frontend/src/components/tab-launcher-overlay.tsx`, `app/frontend/src/app.tsx`.
- **Command palette & sidebar**: `app/frontend/src/lib/palette/fork.ts`, `app/frontend/src/components/sidebar/row-flyout-card.tsx`.
- **Test fixtures & suites**: `app/frontend/src/test-utils/gig-fixtures.ts`, `app/frontend/tests/e2e/_gig-stub.ts` (verify `session` + `can` fields), colocated Vitest unit tests, `app/frontend/tests/e2e/cmd-t-agent-switch.spec.ts` (new), `app/frontend/tests/demo/cmd-t-agent-switch.demo.ts` (new).
- **No backend or `gig` changes**: consumes H1 (`261216-x2bp-agent-switch-backend`) HTTP/JSON contracts directly.

## Open Questions

None — all design, vocabulary, keyboard, and backend-seam decisions are locked by `fab/plans/sahil/26-12-16-mid-conversation-agent-switching.md` and `docs/wiki/cmd-t-agent-switch-studies.html`.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Use Variant A2 (`[● Auto]` + up to 3 MRU chips + `[All N ▾ P]` searchable popover + resolved session/fidelity subline) inside `TabLauncherOverlay` | Explicitly locked in plan Decisions table and `docs/wiki/cmd-t-agent-switch-studies.html` | S:95 R:85 A:95 D:95 |
| 2 | Certain | Reuse existing `CliIcon` from `app/frontend/src/components/cli-icons.tsx` (`@lobehub/icons-static-svg`) for preset chip and popover CLI glyphs | Specified in H2 brief ("reusing HexoKit's existing `@lobehub/icons` CLI glyph component") and verified in codebase | S:90 R:95 A:95 D:95 |
| 3 | Certain | Store launcher preset MRU in `localStorage` under `hexokit-launcher-preset-mru` (max 3 names), seeding diverse non-inherited CLIs on first use and filtering deleted names | Explicitly specified in H2 brief §1 | S:90 R:95 A:90 D:90 |
| 4 | Certain | Widen `canForkWindow` in `row-flyout-card.tsx` to accept `agentCanFork === true` or `agentCanExport === true` | Aligns sidebar flyout, `+ Tab` caret menu, and `⌘K` `Tab: Fork` with H1's widened `POST /api/windows/{id}/fork` gate and H2 brief §4 | S:85 R:90 A:90 D:85 |
| 5 | Confident | Cycling presets with `[` / `]` displays the active preset in the chip strip without writing to `localStorage` MRU until the user explicitly clicks a chip, picks from the popover, or launches | Avoids thrashing the 3-slot MRU while browsing through 12+ presets with `[` / `]`, while keeping the active preset visibly pressed in the chip bar | S:65 R:85 A:80 D:70 |
| 6 | Certain | Register `Tab: Switch Agent…` and `Tab: Switch Agent in New Worktree…` as `subList` palette actions using `buildSwitchAgentActions` in `lib/palette/fork.ts`, mirroring `lib/palette/agent-preset.ts` | Directly follows Constitution V, H2 brief §4, and existing `PaletteAction.subList` convention in `command-palette.tsx` | S:90 R:90 A:90 D:85 |
| 7 | Certain | Include both desktop (`⌘T`/`⌘D` A2 launcher + `⌘K` switch) and mobile (`⌘K` `Tab: Switch Agent…` + widened flyout fork) scenarios in `app/frontend/tests/demo/cmd-t-agent-switch.demo.ts` | Satisfies Constitution § PR Evidence desktop + mobile requirement while respecting that `TabLauncherOverlay` only mounts on desktop | S:85 R:90 A:90 D:85 |

7 assumptions (6 certain, 1 confident, 0 tentative, 0 unresolved).
