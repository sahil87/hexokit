# Intake: Superpowered `⌘T` & `⌘D` Tap-vs-Hold Tab & Split Launcher

**Change**: 261212-2cx0-superpowered-tab-split-launcher
**Created**: 2026-12-12

## Origin

Initiated from a `/fab-discuss` exploration session on opening multiple tabs side-by-side and progressive-disclosure tab creation, followed by an interactive HTML design study (`/tmp/cmd-t-launcher-studies.html`) tested live in the user's web tile and handed off via `/fab-proceed`.

> User prompts (key turns):
> 1. "Do a study on how we might be able to show multiple terminals (tabs, not panes) on the same screen. Use case: I am on a terminal. I quickly want to open another terminal on the side (split view). I press Cmd+N and it slides a new terminal from the right - If I keep Cmd+N pressed, it highlights the target area on my screen (right half of the terminal) and shows a terminal icon there - indicating that a new terminal starts there if I stop pressing CmdN. Say, I don't leave it - then a circular clock like overlay fills up the terminal logo over a span of 2 seconds - and that single icon now opens up multiple icons/texts I can select from: Start new terminal, Start new agent, Fork new agent (these three vertically) - and then to the right of these three - same three options but in a new worktree. I can use arrow keys to select between them. Esc dismisses. Actually come to think of it, this might be good interface to start a new tab irrespective. The multiple terminals is a completely different question."
> 2. "Actually here lets just focus on making CmdT superpowered (you are right CmdT is a better fit than CmdN). This is like your approach 1. Agreed with your recommendations. Can you show a mock of this might look / work?"
> 3. "1 0.7s feels natural. Rest ok. I would mix duplicate tab into this. First - move Conductor and Operators board shortcuts to Cmd+O and Cmd+Shift+O. Then Cmd+D gets assigned to this - exactly like Cmd+T but works on splitting the current view, adding a new tab on the other half. Which half? Horizontal or Vertical? Gets decided by how much space is free. This isn't a pane - its a separate tab - in a split view. How many ways (apart from this) can I get into a split view and how do I get into a split view? This is the study being done in your fork in tmux pane %89. I want this split view (from Cmd+D) to be that same split view being discussed there."
> 4. "I meant this only - new terminal / agent / fork alongside the current tab. Open last used - can be unbound. I am ok with your suggestions. First send a message to the other agent to start on scope 2. Then proceed with scope 1."

### Coordination with Sibling Change (Pane `%89` — Existing-Tab Split View)

This change owns **Scope 1** (the superpowered `⌘T` / `⌘D` tap-vs-hold tab & split creation launcher + shortcut reassignment). A sibling worktree (`gilded-serval`, pane `%89`) implements **Scope 2** separately (existing-tab split-view gestures: full-canvas drag-to-split, multi-select Split view, `⌥+click` toggle, flyout `Open beside`, 4-tab 2×2 grid template, sidebar split cues 4A, `Layout: Unsplit all`). Both scopes operate on the exact same `@rk_win_layout` foreign `@N/tty` split-tree model (`SurfaceLayout` + `addSurface` + `applyLayout`) and have virtually no file overlap.

## Why

1. **Fragmented tab creation & high friction to launch variants**: Creating a tab in HexoKit is scattered across `⌘T` (blank terminal), `SpawnAgentDialog` (multi-field form for new agent in checkout or worktree), `⌘B` / `⇧⌘B` (fork conversation in checkout or worktree), and there is **no way at all** from the web UI to spin up a blank terminal in a fresh git worktree (`rk riff --cmd` exists only on the CLI). For the 90% zero-form case ("just give me a terminal / blank agent / fork, here or in a fresh worktree"), users must remember four different chords or fill out a dialog.
2. **No one-shot "new tab beside me in split view" gesture**: HexoKit's `SurfaceLayout` already renders foreign `@N/tty` leaves side-by-side over isolated `_rk-iso-*` tmux attachments, but creating a new tab always navigates *away* from the current tab. Getting a fresh terminal/agent/fork beside the current tab requires creating a tab, navigating back, and dragging it from the sidebar.
3. **Why tap-vs-hold progressive disclosure (`⌘T` + `⌘D`)**:
   - Quick taps (`< 180 ms`) stay completely instant with zero overlay flash — zero regression for fast `⌘T` muscle memory.
   - Holding (`180 ms → 700 ms`) gives spatial preview (full stage for `⌘T`; exact auto-axis right/bottom rectangle via `addSurface` for `⌘D`) with a smooth `rAF`-driven radial clock sweep over the `>_` emblem; releasing early confirms the default terminal, and holding to `700 ms` latches open a crisp 2×3 choice matrix navigable with arrow keys + `Enter` / `1–6` / click and dismissible with `Esc`.
   - Reassigning Conductors/Operators board toggles from `⌘D`/`⇧⌘D` to `⌘O`/`⇧⌘O` (and unbinding the rarely used `open-last-used` `⇧⌘O` default) frees `⌘D` — a natural split-tab mnemonic that is also *not* browser-reserved on macOS (works in both macOS browsers and the Electron desktop shell).

## What Changes

### 1. Backend: Additive `windowId`, `detached`, and Bare-Shell Worktree Spawn

All backend changes are strictly additive, preserve existing response/request contracts, and follow Constitution I (`exec.CommandContext` argv slices) and Constitution IX (`POST` only):

#### 1a. `POST /api/sessions/:session/windows` (`app/backend/api/windows.go`, `app/backend/internal/tmux/tmux.go`)
- Accept an optional `"detached": bool` field in the JSON request body (`default: false`).
- Capture and return the created window's tmux ID in the `201` JSON response: `{"ok": true, "windowId": "@N"}` (existing callers ignoring extra keys stay compatible).
- Add a tmux helper (e.g. `CreateWindowReturningID(session, name, cwd, server string, detached bool) (string, error)`, plus wire `detached` into `CreateWindowWithOptions` / `CreateWindow` or an options variant) that passes `-P -F '#{window_id}'` and (when `detached` is true) `-d` to `tmux new-window`. When `detached` is true, tmux creates the window without stealing the session's active window selection — critical so `⌘D` keeps the host tab active while inserting `@new/tty` into the host's `@rk_win_layout`.
- Validate the returned `windowId` (`strings.TrimSpace`) and wake the SSE hub as today.

#### 1b. `POST /api/riff` (`app/backend/api/riff.go`, `app/backend/internal/riff/riff.go`, `app/backend/internal/riff/shell.go`)
- Accept two optional additive JSON fields:
  - `"kind"?: "agent" | "shell"` (default `""` / `"agent"`):
    - Validation (before `deriveRepoRoot` or any subprocess, Constitution I): unknown `kind` → `400`; `kind == "shell"` combined with non-empty `task`, `riff_preset`/`preset`, `role`, or `agent_preset` → `400` (a bare shell pane takes no agent task/preset/role).
    - When `kind == "shell"`, `riff.Options` carries `ShellOnly: true` (or `Kind: SpawnKindShell`, a named closed-set type with `ParseSpawnKind` per `code-quality.md`). In `riff.Spawn`, shell-only mode skips gig launcher/preset resolution completely (so it works even if `gig` is absent!) and composes a single bare shell pane `PaneSpec{Kind: PaneCmd, Value: ""}` (the exact bare `--cmd` shell spec `rk riff --cmd` already produces, launching `${SHELL:-/bin/sh}`). Its window-name base is the worktree/folder basename (or `resolveWindowName` without `riff-` prefix if desired — keep consistent with `riff` naming or basename; `resolveWindowName` ensures uniqueness).
  - `"detached"?: bool` (default `false`): threaded into `riff.Options.Detached` → `buildNewWindowCaptureArgs` adds `-d` to `tmux new-window` so tmux does not switch the session's active window away from the host tab when spawning for `⌘D`.

#### 1c. `POST /api/windows/{windowId}/fork` (`app/backend/api/fork.go`)
- Accept optional query parameter `detached=true` (alongside existing `server=` and `where=checkout|worktree`). Validate invalid values (only `""`, `"true"`, `"false"` accepted; anything else → `400`).
- Thread `Detached: detached` into `riff.Options` so a forked conversation opened via `⌘D` stays detached in tmux while the frontend inserts `@new/tty` into the host tab's split layout.

### 2. Keyboard Shortcut Reassignment (`app/frontend/src/lib/keybindings.ts`)

Update `DEFAULT_BINDINGS` and affected tests/docs:

| Action (`actionId`) | Old default | New default | Notes |
|---|---|---|---|
| `board-switch-conductors` | `⌘D` / `⇧Ctrl+D` (`KeyD`) | **`⌘O` / `⇧Ctrl+O`** (`KeyO`, `tier: "shifted"`, `macTier: "cmd"`, `scope: "global"`, `ignoreInputs: true`) | `⌘O` is page-interceptable on macOS (not in `MAC_BROWSER_CMD_CLAIMS`); works in both browser and shell. |
| `board-switch-operators` | `⇧⌘D` (mac) / unbound | **`⇧⌘O` (mac) / unbound** (`code: ""`, `macCode: "KeyO"`, `tier: "shifted"`, `scope: "global"`, `ignoreInputs: true`) | Cleanly pairs with `⌘O` for Conductors. |
| `open-last-used` | `⇧⌘O` / `⇧Ctrl+O` (`KeyO`) | **Unbound by default** (`code: ""`, `tier: "shifted"`, `scope: "terminal"`) | Keeps palette entry and stays user-rebindable in Settings → Shortcuts; resolves the `KeyO` collision cleanly. |
| `split-new-tab` *(new)* | *(new)* | **`⌘D` / `⇧Ctrl+D`** (`KeyD`, `tier: "shifted"`, `macTier: "cmd"`, `scope: "terminal"`, `ignoreInputs: true`, `label: "Split new tab"`, `description: "new tab in split view (hold for options)"`, `mapLabel: "split tab"`) | Terminal-route only; works in both macOS browser and Electron desktop shell. |
| `create-window` *(updated description)* | `⌘T` / `⇧Ctrl+T` | **`⌘T` / `⇧Ctrl+T`** (`ignoreInputs: true`? Keep existing `ignoreInputs` behavior or allow from compose strip — check note below) | Description updated to reflect hold behavior (`"in the current group (hold for options)"`). |

Note on `create-window` / `split-new-tab` and `ignoreInputs`:
- Setting `ignoreInputs: true` on `split-new-tab` (and `create-window`) lets both fire from a focused compose-strip textarea (just like `⌘↑`/`⌘↓`, `⌘S`, `⌘J`, `⌘O`), while still being suppressed when a modal/palette/launcher is open (`dialogOpenRef`).
- Update `keybindings.test.ts` and any tests asserting `⌘D`/`⇧⌘D`/`⇧⌘O` defaults (including `boards-section.test.tsx`, `shortcuts` tests, etc.).

### 3. Hold-Capable Keybinding Seam & Pure Launcher State Machine

#### 3a. Pure state/logic module (`app/frontend/src/lib/tab-launcher.ts` + `tab-launcher.test.ts`)
Pure, DOM-free module defining:
- Named timing constants:
  - `TAB_LAUNCHER_TAP_GRACE_MS = 180` — releasing before 180 ms fires the default action (`Start new terminal`) immediately with zero overlay flash.
  - `TAB_LAUNCHER_HOLD_MS = 700` — total hold time from initial `keydown` to full radial completion (`180 ms → 700 ms` = `520 ms` radial sweep).
- Types:
  - `TabLauncherDestination = "tab" | "split"`
  - `TabLauncherActionId = "term-here" | "agent-here" | "fork-here" | "term-wt" | "agent-wt" | "fork-wt"`
  - `TabLauncherPhase = "idle" | "arming" | "holding" | "bloomed"`
  - `TabLauncherContext = { inGitRepo: boolean; canFork: boolean; splitAvailable: boolean }`
  - `TabLauncherOption` metadata for the 2×3 grid:
    - Column 0 (**This directory**):
      1. `term-here` (`1`) — `>_` **Start new terminal** — *"Blank shell in this folder"*
      2. `agent-here` (`2`) — `✦` **Start new agent** — *"Default agent in this folder"*
      3. `fork-here` (`3`) — `⑂` **Fork new agent** — *"Branch current conversation here"* (disabled when `!canFork`, reason `"no active agent"`)
    - Column 1 (**New worktree**):
      4. `term-wt` (`4`) — `>_` **Start new terminal** — *"Fresh worktree + shell"* (disabled when `!inGitRepo`, reason `"not a git repo"`)
      5. `agent-wt` (`5`) — `✦` **Start new agent** — *"Fresh worktree + default agent"* (disabled when `!inGitRepo`, reason `"not a git repo"`)
      6. `fork-wt` (`6`) — `⑂` **Fork new agent** — *"Fresh worktree + branched chat"* (disabled when `!inGitRepo` → `"not a git repo"`, else `!canFork` → `"no active agent"`)
- Pure helpers:
  - `disabledReasonForOption(option, ctx): string | null`
  - `moveMatrixSelection(col, row, dCol, dRow, ctx): { col: number; row: number }` — skips disabled cells cleanly, falls back to first enabled cell in target column on horizontal move, wraps vertically within column.
  - `initialMatrixSelection(ctx)` — always starts on `(0, 0)` (`term-here`).
  - `computeSplitPreview(tree, focusedLeafId, box, sizes?)` — computes the exact destination rectangle and split direction (`"h"` | `"v"`) using HexoKit's existing `addSurface` + `layoutRects` geometry (longer axis of focused tile, ties → `"h"`, gated on `MIN_TILE_W = 150` / `MIN_TILE_H = 100`). Returns `{ fits: false }` when no split fits the size floor.
  - `radialPiePath(fraction, cx, cy, r)` — pure SVG pie-sector path generator for the clock-like fill overlay.

#### 3b. Hold-aware keybinding dispatch (`app/frontend/src/hooks/use-keybinding-dispatch.ts`)
- Extend `useKeybindingDispatch` (or add a clean companion `holdHandlers?: Record<string, { onHoldStart: (e: KeyboardEvent) => void; onHoldRelease: () => void }>` seam) so hold-capable chords (`create-window`, `split-new-tab`) participate in the exact same registry resolution, scope precedence, suppression rules, and `preventDefault()` handling:
  - Ignore `e.repeat` on `keydown` so OS key-repeat never double-starts a hold.
  - Drive hold progress strictly with `requestAnimationFrame` from `performance.now()` (immune to macOS's missing `⌘+letter` repeat).
  - Cancel/release on **any** of: `keyup` matching the trigger `e.code`, `keyup` of `Meta`/`Control` (handles macOS swallowing letter `keyup` while `Meta` is held!), or `window` `blur`.
  - Also ensure `terminal-client.tsx` (`shouldRefuseTerminalChord`) / `web-chord-table.ts` already bubble `create-window` and `split-new-tab` cleanly (they ride `DEFAULT_BINDINGS` automatically!).
  - When a chord has a `holdHandler` registered on the current route (desktop terminal route), `keydown` calls `onHoldStart`; off the terminal route (e.g. Host / Server / Board routes where `create-window` has no split stage or is plain tap), `create-window` keeps its instant tap handler.

### 4. Superpowered Launcher Overlay UI (`app/frontend/src/components/tab-launcher-overlay.tsx`)

Mounted over the terminal stage inside `SurfaceLayout` (or positioned over the stage container in `AppShell` with live measured container bounds from `SurfaceLayout`):

- **Phase 0 (`arming`, `0–180 ms`)**: Nothing rendered. Release fires `Start new terminal` immediately (instant tap — zero flash).
- **Phase 1 (`holding`, `180–700 ms`)**:
  - Subtle backdrop scrim (`pointer-events: none` during hold) + dashed accent-green **target zone highlight**:
    - For `⌘T` (`destination === "tab"`): inset highlight over the terminal stage (`New Tab · <group>`).
    - For `⌘D` (`destination === "split"`): positioned at the **exact pixel rect** computed by `computeSplitPreview` (right half when focused tile is wide, bottom half when tall; badge reads `Split · Right half` or `Split · Bottom half`).
  - Centered inside the target zone: the `>_` terminal emblem inside a circular SVG dial (`76×76 px`) with a smooth **radial clock-like pie sweep + outer arc progress ring** filling from 12 o'clock clockwise (`0% → 100%` over `520 ms`), plus a compact caption: *"Release → start new terminal"* / *"Hold … · ↓ options · Esc cancel"*.
  - Under `prefers-reduced-motion`: skips scale animations and renders a clean static progress ring/percentage without motion flicker.
  - Releasing during Phase 1 confirms `Start new terminal` immediately.
  - Pressing `↓` or `→` during Phase 1 immediately fast-forwards to Phase 2 (bloomed).
  - Pressing `Esc` cancels cleanly with nothing created.
- **Phase 2 (`bloomed`, latched open at `700 ms`)**:
  - Releasing `⌘T`/`⌘D` leaves the launcher open so the user can pick comfortably.
  - Renders the **2×3 matrix card** (`role="dialog"`, `aria-modal="true"`, registers `useOccludes("modal")` so native Electron web guests hide cleanly beneath it) centered over the stage while the target zone highlight remains softly visible behind it:
    - Header: `New Tab` or `Split View — New Tab` + clickable `⇥ Destination: New Tab / Split (Right|Bottom)` pill (also toggled by `Tab` key — disabled/grayed if switching to `split` fails the 150×100 floor).
    - Two columns (`This directory` | `New worktree`), 3 vertical rows each (`Start new terminal`, `Start new agent`, `Fork new agent`). Each cell shows icon (`>_` / `✦` / `⑂`), title, subtitle (or red disabled reason), and `1`–`6` keycap hint.
    - Footer: `↑↓←→ select · Enter launch · Tab tab/split · Esc dismiss`.
  - Keyboard interaction while bloomed:
    - `↑` / `↓` / `←` / `→` navigate enabled cells (`moveMatrixSelection`).
    - `Enter` launches the selected cell.
    - `1`–`6` immediately launches that cell if enabled.
    - `Tab` toggles destination between `New Tab` and `Split` (when split fits).
    - `Esc` or scrim click dismisses with zero side effects and restores focus to the previous terminal/compose element.
  - Launching shows non-blocking feedback (optimistic ghost tab for plain terminal; in-flight toast/progress for worktree/agent/fork spawns that take a few seconds via `wt create`), and when `destination === "split"` inserts `{ leaf: "tty", home: newWindowId }` into the host tab's `@rk_win_layout` via `addSurface` + `applyLayout` and focuses the new tile!
  - **Size-floor guard**: if `⌘D` is pressed when `computeSplitPreview` reports `fits: false`, refuse cleanly with an info/error toast `"Not enough space to split"` and do not open the launcher or create a tab.

### 5. Split Tile Entrance Polish & Command Palette Parity (Constitution V)

- **Slide-in entrance (`SurfaceLayout`)**: When a newly split foreign `tty` leaf enters the layout from `⌘D`, apply a short (~180 ms, disabled under `prefers-reduced-motion`) directional slide-in class (`translateX(24px) → 0` for horizontal splits, `translateY(20px) → 0` for vertical splits) on the tile wrapper so it does not trigger intermediate xterm `ResizeObserver` / `FitAddon` `SIGWINCH` churn.
- **Command palette parity (`app/frontend/src/app.tsx` / `lib/palette/`)**:
  - `Tab: Create in New Worktree` (`create-window-worktree`) — calls `POST /api/riff` with `{ session, where: "worktree", kind: "shell" }` (gated on git repo / active session).
  - `Tab: Split New Terminal` / `Tab: Open Launcher (Split)` (`split-new-tab`) — carries the effective `⌘D` / `⇧Ctrl+D` shortcut hint via `withShortcutHints` and opens/runs the split-tab flow.
  - `Tab: Open Launcher` — opens the bloomed 2×3 matrix directly for keyboard/browser users whose browser reserves `⌘T` (Constitution V).
- **Frontend API client (`app/frontend/src/api/client.ts`)**:
  - Update `createWindow(server, session, name?, cwd?, webUrl?, detached?)` to pass `detached` when true and return `{ ok: boolean; windowId?: string }`.
  - Update `spawnRiff(server, opts)` to support `kind?: "agent" | "shell"` and `detached?: boolean`.
  - Update `forkWindow(server, windowId, where?, detached?)` to support `detached?: boolean` (`&detached=true`).

## Affected Memory

- `run-kit/api-and-sockets`: (modify) Document `windowId` + `detached` on `POST /api/sessions/:session/windows`, `kind: "shell"` + `detached` on `POST /api/riff`, and `detached=true` on `POST /api/windows/{windowId}/fork`.
- `run-kit/rk-riff`: (modify) Document shell-only spawn (`kind: "shell"` / `ShellOnly`) and `Detached` flag on `riff.Options`.
- `run-kit/ui/keyboard-and-palette`: (modify) Document board shortcut reassignment (`⌘O`/`⇧⌘O`), unbound `open-last-used`, new `split-new-tab` (`⌘D`/`⇧Ctrl+D`), hold-capable chord dispatch, and new palette entries (`Tab: Create in New Worktree`, `Tab: Open Launcher`, `split-new-tab`).
- `run-kit/ui/lenses-and-layout`: (modify) Document `TabLauncherOverlay`, `⌘T`/`⌘D` tap-vs-hold progressive launcher, `computeSplitPreview` auto-axis split-create into `@rk_win_layout`, and slide-in entrance on new split tiles.
- `run-kit/ui/boards`: (modify) Update `FleetStrip` chord hints from `⌘D`/`⇧⌘D` to `⌘O`/`⇧⌘O`.

## Impact

- **Backend (`app/backend/`)**: `internal/tmux/tmux.go` (`CreateWindowReturningID` / detached flag), `api/windows.go`, `api/riff.go`, `api/fork.go`, `internal/riff/riff.go`, `internal/riff/shell.go`, plus unit tests (`*_test.go`).
- **Frontend (`app/frontend/src/`)**: `lib/keybindings.ts`, `lib/tab-launcher.ts` (new), `hooks/use-keybinding-dispatch.ts`, `components/tab-launcher-overlay.tsx` (new), `components/surface-layout.tsx`, `components/sidebar/boards-section.tsx`, `api/client.ts`, `app.tsx`, `globals.css`, plus colocated Vitest suites (`*.test.ts`/`*.test.tsx`), Playwright E2E spec (`tests/e2e/tab-launcher.spec.ts`), and PR-evidence demo spec (`tests/demo/tab-launcher.demo.ts`).
- **No overlap with Scope 2 (`%89`)**: Does not touch `lib/layout-drop.ts`, `lib/layout-tree.ts` templates, `sidebar/window-row.tsx`, `sidebar/window-flyout.tsx`, or `lib/palette/selection.ts`.

## Open Questions

None — all design, timing, shortcut, scope-split, and fallback decisions were resolved in discussion.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Move Conductors board to `⌘O` / `⇧Ctrl+O`, Operators board to `⇧⌘O`, unbind `open-last-used`, assign `⌘D` / `⇧Ctrl+D` to split-new-tab | Explicitly specified by user in discussion; verified `KeyO` collision with `open-last-used` in `keybindings.ts` and user confirmed unbinding `open-last-used` | S:100 R:95 A:95 D:100 |
| 2 | Certain | Hold timing is `180 ms` silent tap grace + `700 ms` total hold to bloom 2×3 matrix | User interactively tested `0.7s` / `1.0s` / `1.2s` / `2.0s` in the HTML prototype and explicitly confirmed `0.7s feels natural` | S:100 R:95 A:90 D:100 |
| 3 | Certain | 2×3 matrix layout: Left col (This directory) and Right col (New worktree), rows Start new terminal / Start new agent / Fork new agent, arrow keys + Enter + Esc | Explicitly specified by user and validated in the interactive prototype; Fork rows disabled when `!canFork`, Right col disabled when `!inGitRepo` | S:100 R:95 A:95 D:100 |
| 4 | Certain | `⌘D` auto-selects horizontal (right) vs vertical (bottom) split of the focused tile using `addSurface` (longer axis wins, 150×100 floor) on `@rk_win_layout` | User explicitly specified free-space auto-axis and alignment with pane `%89`'s `@rk_win_layout` foreign `@N/tty` split model | S:95 R:90 A:95 D:95 |
| 5 | Certain | Scope 1 (this change) implements `⌘T` + `⌘D` launcher + backend bare-shell worktree/detached support + shortcut reassignment; Scope 2 (existing-tab split-view gestures) stays in sibling pane `%89` | User explicitly approved the clean two-PR split and had `%89` start on Scope 2 | S:100 R:90 A:95 D:100 |
| 6 | Confident | Refuse `⌘D` with toast `"Not enough space to split"` when focused/all tiles hit the 150×100 floor (rather than silently creating a full tab) | Proposed to user as default and accepted (`I am ok with your suggestions`); matches `SurfaceLayout`'s existing floor contract | S:85 R:90 A:85 D:85 |
| 7 | Confident | Keep `Tab` inside the bloomed 2×3 matrix to toggle New Tab ↔ Split destination, and `↓`/`→` during the sweep to fast-forward bloom | Included in prototype and proposed defaults accepted by user; strictly additive to arrow+Enter+Esc | S:85 R:95 A:90 D:85 |
| 8 | Confident | Expose bare-shell worktree spawn as `kind: "shell"` on `POST /api/riff` (with named Go enum `SpawnKind` + `ParseSpawnKind`) plus `detached: true` on window-create, riff, and fork endpoints | Reuses `internal/riff`'s existing `wt create` + rollback + bare `PaneCmd` engine cleanly without duplicating worktree logic (Constitution III & `code-quality.md`) | S:85 R:85 A:95 D:85 |
| 9 | Confident | `⌘T` / `⌘D` hold timer uses `rAF` + releases on letter `keyup`, `Meta`/`Control` `keyup`, or `window` `blur`, and registers `useOccludes("modal")` when bloomed | Required for macOS Chromium/Electron `Meta+keyup` quirk and Electron native web-guest occlusion discipline (`docs/memory/run-kit/ui/lenses-and-layout.md`) | S:80 R:90 A:95 D:90 |

9 assumptions (5 certain, 4 confident, 0 tentative, 0 unresolved).
