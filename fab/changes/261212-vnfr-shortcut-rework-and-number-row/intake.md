# Intake: Shortcut Rework, Number Row Key Map, and Sidebar/Tab Shortcut Surfacing

**Change**: 261212-vnfr-shortcut-rework-and-number-row
**Created**: 2026-12-12

## Origin

> 1) Cmd+D, Cmd+Shift+D (Split pane) -> Change these to Cmd + -, and Cmd Shift + - (Same as Cmd + _). This frees up D.
> We will have to start showing the number row of the keyboard also on the Settings -> Shortcuts page
> 2) Add a tooltip where (a) is to expose the Cmd+S shortcuts for sidebar
> 3) Create and expose through tooltips the new shortcut to go into and out of the conductor window. This can be Cmd+D (the one that just got freed up)
> 4) On any tab hover menu:
> A few shortcut optimization I am thinking of.
> Fork conversation - Cmd+S
> Fork conversation in new worktree - Cmd+Shift+S
> Fix tab name - Cmd + E
> Any other (or better) ideas for shortcuts?
> Also - Cmd+Shift+W -> New workspace ?

Conversational (`/fab-discuss` followed by `proceed`). During discussion, the user reviewed the collision analysis and locked in all five design decisions:
1. **Split pane**: Use **`⌘\` and `⇧⌘\`** (`Backslash`, VS Code style) for Split Horizontal / Split Vertical on macOS so `⌘-` app zoom stays untouched, and add the full **Number Row** to the `Settings → Shortcuts` visual key map.
2. **Sidebar toggle (`(a)`) vs. Fork conversation**: Keep mnemonic letters — **`S` = Sidebar (`⌘S` / `⇧Ctrl+S`)** and **`B` = Branch / Fork (`⌘B` / `⇧Ctrl+B` for Fork conversation, `⇧⌘B` for Fork in new worktree)**, and add `<Tip>` tooltips on both sidebar toggle button mounts `(a)` (`SidebarHead` + left cluster).
3. **Conductors & Operators board toggles (`(b)`)**: **`⌘D` (`⇧Ctrl+D` on Win/Linux)** toggles into and out of the `Conductors` board (`/board/conductors`), and **`⇧⌘D`** toggles into and out of the `Operators` board (`/board/operators`). Expose both via `<Tip>` tooltips on the `FleetStrip` pills `(b)`.
4. **Tab hover menu shortcuts & `⌘E` / `⇧⌘E` for naming**: **`⌘E`** for `Fix tab name` (`window-fix-name-operator`) and **`⇧⌘E`** for inline `Rename tab` (`rename-window`). Render the effective `<kbd>` shortcut hints on the tab hover flyout card's action rows (`Fork conversation`, `Fork to new worktree`, `Fix tab name`), and when a tab's hover flyout card is open, pressing `⌘B`, `⇧⌘B`, or `⌘E` acts on that hovered tab (falling back to the active tab otherwise).
5. **New workspace & New app window**: Give **`⌘N`** to **New workspace** (`create-server`), and move **New app window** (`new-app-window`) to **`⇧⌘N`**.

## Why

1. **High-frequency agent orchestration actions lacked direct chords or occupied conflicting letters.**
   - Splitting panes previously claimed `⌘D` / `⇧⌘D` on macOS, while VS Code / Cursor muscle memory uses `⌘\` / `⇧⌘\` (matching the Win/Linux `⇧Ctrl+\` divider mnemonic) — freeing `D` for a dedicated `Conductors` / `Operators` board toggle (`⌘D` / `⇧⌘D`).
   - Forking an agent conversation (`Tab: Fork` / `Tab: Fork in New Worktree`), asking the operator to fix a tab name (`Tab: Fix name (ask operator)`), inline tab rename (`Tab: Rename`), and creating a workspace (`Workspace: Create`) were palette- or pointer-only.
   - Moving Sidebar Toggle to `⌘S` (**S**idebar) frees `⌘B` / `⇧⌘B` for **B**ranch / Fork conversation (same directory vs. new worktree), pairs `⌘E` / `⇧⌘E` on **E**dit name (AI fix vs. manual inline rename), and pairs `⌘N` / `⇧⌘N` on **N**ew workspace / **N**ew app window.
2. **Missing shortcut discoverability on primary chrome and hover surfaces.**
   - The top-bar sidebar toggle button `(a)` (`Toggle navigation` in both `SidebarHead` and the left cluster) had no `<Tip>` tooltip, so users could not discover the sidebar shortcut by hovering the button.
   - The `FleetStrip` `Conductors` and `Operators` pills `(b)` had no `<Tip>` tooltips and no keyboard toggle to jump into and back out of those role boards.
   - The tab hover flyout card (`WindowFlyoutContent`) showed action rows for `Fork conversation`, `Fork to new worktree`, and `Fix tab name` without `<kbd>` hints, and pressing a tab-action shortcut while hovering a background tab's flyout card could not act on the hovered tab.
3. **Incomplete keyboard map on `Settings → Shortcuts`.**
   - `KEY_ROWS` in `app/frontend/src/components/settings-shortcuts-panel.tsx` crammed `Digit1, Digit2, …, Digit9, Digit0` into the right half of the bottom `Z–M` row, hiding `Digit3` (`web`) and `Digit4` (`gui`) behind an ellipsis `…` and omitting `Backquote` (`` ` ``), `Minus` (`-`), `Equal` (`=`), `Backslash` (`\`), `Quote` (`'`), `Comma` (`,`), and `Period` (`.`). Showing the full 4-row keyboard layout makes every digit and punctuation binding visible in its physical key position.

## What Changes

### 1. Declarative Keybinding Registry (`app/frontend/src/lib/keybindings.ts`)

Update existing bindings and add the new builtin bindings in `DEFAULT_BINDINGS`:

| `actionId` | Base `code` | Base `tier` | `macCode` | `macTier` | `scope` | `label` | `mapLabel` | Flags |
|------------|-------------|-------------|-----------|-----------|---------|---------|------------|-------|
| `create-server` | `""` | `"shifted"` | `"KeyN"` | `"cmd"` | `"global"` | `"New workspace"` | `"new ws"` | — |
| `new-app-window` | `""` | `"shifted"` | `"KeyN"` | *(none — stays `"shifted"`)* | `"global"` | `"New app window"` | `"new app"` | — |
| `split-horizontal` | `"Backslash"` | `"shifted"` | *(none — uses `"Backslash"`)* | `"cmd"` | `"terminal"` | `"Split horizontal"` | `"split h"` | `ttyOnly: true` |
| `split-vertical` | `"Minus"` | `"shifted"` | `"Backslash"` | *(none — stays `"shifted"`)* | `"terminal"` | `"Split vertical"` | `"split v"` | `ttyOnly: true` |
| `sidebar-toggle` | `"KeyS"` | `"shifted"` | *(none — uses `"KeyS"`)* | `"cmd"` | `"global"` | `"Toggle sidebar"` | `"sidebar"` | `ignoreInputs: true` |
| `board-switch-conductors` | `"KeyD"` | `"shifted"` | *(none — uses `"KeyD"`)* | `"cmd"` | `"global"` | `"Toggle Conductors board"` | `"conductors"` | `ignoreInputs: true` |
| `board-switch-operators` | `""` | `"shifted"` | `"KeyD"` | *(none — stays `"shifted"`)* | `"global"` | `"Toggle Operators board"` | `"operators"` | `ignoreInputs: true` |
| `fork-window` | `"KeyB"` | `"shifted"` | *(none — uses `"KeyB"`)* | `"cmd"` | `"terminal"` | `"Fork conversation"` | `"fork"` | — |
| `fork-window-worktree` | `""` | `"shifted"` | `"KeyB"` | *(none — stays `"shifted"`)* | `"terminal"` | `"Fork in new worktree"` | `"fork wt"` | — |
| `window-fix-name-operator` | `""` | `"shifted"` | `"KeyE"` | `"cmd"` | `"terminal"` | `"Fix tab name"` | `"fix name"` | — |
| `rename-window` | `""` | `"shifted"` | `"KeyE"` | *(none — stays `"shifted"`)* | `"terminal"` | `"Rename tab"` | `"rename"` | — |

Details on platform resolution & conflict-freeness:
- **`split-horizontal` & `split-vertical`**:
  - On macOS: `split-horizontal` resolves to `⌘\` (`Backslash`, `cmd`) and `split-vertical` resolves to `⇧⌘\` (`Backslash`, `shifted`), matching VS Code / Cursor and freeing `KeyD`.
  - On Win/Linux: `split-horizontal` stays `⇧Ctrl+\` (`Backslash`, `shifted`) and `split-vertical` stays `⇧Ctrl+-` (`Minus`, `shifted`).
- **`sidebar-toggle`**:
  - Moves from `KeyB` to `KeyS` (`⌘S` on macOS, `⇧Ctrl+S` on Win/Linux). `KeyS` is unclaimed in both `cmd` and `shifted` tiers on all hosts (`⌘S` is page-interceptable in browsers like `⌘D`/`⌘B`).
- **`fork-window` & `fork-window-worktree`**:
  - `fork-window` uses `code: "KeyB", tier: "shifted", macTier: "cmd"` (`⌘B` on macOS, `⇧Ctrl+B` on Win/Linux).
  - `fork-window-worktree` uses `code: "", tier: "shifted", macCode: "KeyB"` (`⇧⌘B` on macOS, unbound by default on Win/Linux so it does not collide with `fork-window` on `⇧Ctrl+B`).
- **`board-switch-conductors` & `board-switch-operators`**:
  - `board-switch-conductors` uses `code: "KeyD", tier: "shifted", macTier: "cmd", scope: "global", ignoreInputs: true` (`⌘D` on macOS, `⇧Ctrl+D` on Win/Linux).
  - `board-switch-operators` uses `code: "", tier: "shifted", macCode: "KeyD", scope: "global", ignoreInputs: true` (`⇧⌘D` on macOS, unbound by default on Win/Linux so it does not collide with `board-switch-conductors` on `⇧Ctrl+D`).
- **`window-fix-name-operator` & `rename-window`**:
  - `window-fix-name-operator` uses `code: "", tier: "shifted", macCode: "KeyE", macTier: "cmd", scope: "terminal"` (`⌘E` on macOS; keyless on Win/Linux because `⇧Ctrl+E` is `compose-toggle`).
  - `rename-window` uses `code: "", tier: "shifted", macCode: "KeyE", scope: "terminal"` (`⇧⌘E` on macOS; keyless on Win/Linux).
- **`create-server` & `new-app-window`**:
  - `create-server` uses `code: "", tier: "shifted", macCode: "KeyN", macTier: "cmd", scope: "global"` (`⌘N` on macOS; keyless on Win/Linux because `⇧Ctrl+N` is `create-session`). In a mac browser, `KeyN` on `cmd` is browser-reserved (`MAC_BROWSER_CMD_CLAIMS`), so it resolves `reserved` there (desktop pill) and works in the desktop app + palette everywhere.
  - `new-app-window` moves from `macTier: "cmd"` to shifted `KeyN` (`code: "", tier: "shifted", macCode: "KeyN", scope: "global"` → `⇧⌘N` on macOS). In a mac browser, `KeyN` on `shifted` is browser-reserved (`incognito`), so it resolves `reserved` there and works in the desktop app.

Update `PALETTE_RESOLUTIONS` in `app/frontend/src/lib/keybindings.test.ts` to include `"create-server"`, `"board-switch-conductors"`, `"board-switch-operators"`, `"fork-window"`, `"fork-window-worktree"`, `"window-fix-name-operator"`, and `"rename-window"`.

### 2. Settings → Shortcuts 4-Row Keyboard Map (`app/frontend/src/components/settings-shortcuts-panel.tsx`)

Expand `KEY_ROWS` from 3 rows to 4 rows to include the full number row at the top and restore the bottom letter/punctuation row:

```ts
const KEY_ROWS: string[][] = [
  ["Backquote", "Digit1", "Digit2", "Digit3", "Digit4", "Digit5", "Digit6", "Digit7", "Digit8", "Digit9", "Digit0", "Minus", "Equal"],
  ["KeyQ", "KeyW", "KeyE", "KeyR", "KeyT", "KeyY", "KeyU", "KeyI", "KeyO", "KeyP", "BracketLeft", "BracketRight", "Backslash"],
  ["KeyA", "KeyS", "KeyD", "KeyF", "KeyG", "KeyH", "KeyJ", "KeyK", "KeyL", "Semicolon", "Quote"],
  ["KeyZ", "KeyX", "KeyC", "KeyV", "KeyB", "KeyN", "KeyM", "Comma", "Period", "Slash"],
];
```

- Every digit `Digit1`–`Digit0` now has its own dedicated keycap cell, so all four surface tile chords (`1` `tty`, `2` `code`, `3` `web`, `4` `gui`) and the macOS `⇧⌘3`/`⇧⌘4`/`⇧⌘5` screenshot claims render directly on their real digit cells without needing a synthetic `"…"` ellipsis cell.
- `Minus` (`-`), `Equal` (`=`), `Backquote` (`` ` ``), `Backslash` (`\`), `Quote` (`'`), `Comma` (`,`), and `Period` (`.`) now appear on the visual map in their standard ANSI positions, surfacing `split h` / `split v` on `\` / `-` and `settings` on `,`.

### 3. Sidebar Toggle Tooltip at `(a)` (`app/frontend/src/components/top-bar.tsx`)

In `app/frontend/src/components/top-bar.tsx`:
- Compute the sidebar toggle tooltip label using the effective chord for `"sidebar-toggle"` from `useKeybindings()` (`chordHintFor("sidebar-toggle", keybindings, keybindingHost.platform)`), formatted as:
  `sidebarChord ? \`Toggle sidebar (${sidebarChord})\` : "Toggle sidebar"`
- Wrap BOTH `<button aria-label="Toggle navigation">` mounts in `<Tip label={sidebarToggleTip}>`:
  1. The `SidebarHead` toggle button (rendered when the desktop sidebar head is shown).
  2. The left-cluster toggle button (rendered when `hasSidebar && !headShown`).
- Keep `aria-label="Toggle navigation"` unchanged on the `<button>` elements so all existing accessibility and e2e selectors remain stable.

### 4. Conductors & Operators Toggle Behavior and `FleetStrip` Tooltips at `(b)`

- **Toggle navigation helper (`lib/role-board-toggle.ts` or in `app.tsx` / `boards-section.tsx`)**:
  - Track the last non-role-board route (`lastReturnRoute`, updated whenever the active route is neither `/board/conductors` nor `/board/operators`).
  - `toggleRoleBoard(target: "conductors" | "operators")`:
    - When the active board (`useActiveBoardName()`) is NOT `target`: navigate to `/board/$name` with `params: { name: target }`.
    - When the active board IS `target`: navigate back to the remembered non-role-board route (e.g., `/$server/$window` or `/$server` or `/`), or if the user landed cold on `/board/{target}` with no prior in-session non-role-board route, resolve the active/stored server's landing window via `resolveServerLandingWindow` (falling back to `/`).
- **Global chord dispatch (`AppLayout` in `app/frontend/src/app.tsx`)**:
  - Register `"create-server"`, `"board-switch-conductors"`, and `"board-switch-operators"` in `AppLayout`'s `useKeybindingDispatch({...})` so they work from every route (Host `/`, Workspace `/$server`, Terminal `/$server/$window`, and Board `/board/$name`).
  - `"create-server"` invokes `openNewSheet({ level: "workspace" })` (the same action as the `Workspace: Create` palette entry).
  - `"board-switch-conductors"` invokes `toggleRoleBoard("conductors")`.
  - `"board-switch-operators"` invokes `toggleRoleBoard("operators")`.
- **`FleetStrip` tooltips and toggle click (`app/frontend/src/components/sidebar/boards-section.tsx`)**:
  - In `FleetStrip`, read `useKeybindings()` (`bindings`, `host`) and compute the chord hint for each builtin board (`board-switch-conductors` for `conductors`, `board-switch-operators` for `operators`) via `chordHintFor`.
  - Wrap each `FleetStrip` pill `<button>` in `<Tip label={chord ? \`${label} (${chord})\` : label}>`.
  - When a `FleetStrip` pill is clicked while already active (`isActive === true`), invoke the same toggle-out navigation so clicking the active pill or pressing `⌘D` / `⇧⌘D` both exit back to the previous tab/route.

### 5. Tab Hover Flyout Shortcut Hints & Hover-Aware Target (`row-flyout-card.tsx`, `app.tsx`)

- **Shortcut `<kbd>` hints on the tab hover flyout card (`app/frontend/src/components/sidebar/row-flyout-card.tsx`)**:
  - In `WindowFlyoutContent`, read `useKeybindings()` (`bindings`, `host`) and resolve the effective chord strings via `chordHintFor`:
    - `forkShortcut = chordHintFor("fork-window", bindings, host.platform)`
    - `forkWorktreeShortcut = chordHintFor("fork-window-worktree", bindings, host.platform)`
    - `fixNameShortcut = chordHintFor("window-fix-name-operator", bindings, host.platform)`
  - Pass `forkShortcut` and `forkWorktreeShortcut` to `ForkActionRows` → `ForkActionRow`, and `fixNameShortcut` to `FixTabNameActionRow`.
  - Render `<kbd className={`${MENU_ROW_KBD_CLASS} ml-1.5`}>{shortcut}</kbd>` (using `MENU_ROW_KBD_CLASS` from `@/components/controls`) at the right edge of the row when `shortcut` is defined and the row is not `busy`, keeping the existing `label` and `hint` spans intact.
- **Hover-aware target when a tab flyout card is open**:
  - While `WindowFlyoutContent` is mounted (which happens *only* while that tab's flyout card is open), register its active handlers (`{ onFork: forkHandler, onForkWorktree: forkWorktreeHandler, onFixTabName: fixNameHandler }`) into a module-scoped `activeFlyoutWindowActions` ref in `row-flyout-card.tsx` (cleared on unmount and in `resetFlyoutWarmState()`).
  - Export `getActiveFlyoutWindowActions()` from `row-flyout-card.tsx`.
  - In `AppShell`'s `keybindingHandlers` (`app/frontend/src/app.tsx`) and `BoardPage`'s `boardKeyHandlers` (`app/frontend/src/components/board/board-page.tsx`):
    - `"fork-window"`: if `getActiveFlyoutWindowActions()?.onFork` is present, call it; else fall back to `fromPalette("fork-window")`.
    - `"fork-window-worktree"`: if `getActiveFlyoutWindowActions()?.onForkWorktree` is present, call it; else fall back to `fromPalette("fork-window-worktree")`.
    - `"window-fix-name-operator"`: if `getActiveFlyoutWindowActions()?.onFixTabName` is present, call it; else fall back to `fromPalette("window-fix-name-operator")`.
    - `"rename-window"`: `fromPalette("rename-window")` (triggers `window-heading:rename` inline edit on the current tab).

## Affected Memory

- `run-kit/ui/keyboard-and-palette`: (modify) Update default binding table (`split-horizontal`/`split-vertical` on `⌘\`/`⇧⌘\`, `sidebar-toggle` on `⌘S`/`⇧Ctrl+S`, `create-server` on `⌘N`, `new-app-window` on `⇧⌘N`, `board-switch-conductors` on `⌘D`/`⇧Ctrl+D`, `board-switch-operators` on `⇧⌘D`, `fork-window` on `⌘B`/`⇧Ctrl+B`, `fork-window-worktree` on `⇧⌘B`, `window-fix-name-operator` on `⌘E`, `rename-window` on `⇧⌘E`) and document the 4-row `KEY_ROWS` visual key map.
- `run-kit/ui/top-bar`: (modify) Document the `<Tip>` tooltip with effective `sidebar-toggle` chord on both hamburger button mounts (`SidebarHead` and left cluster).
- `run-kit/ui/sidebar`: (modify) Document the `FleetStrip` `<Tip>` tooltips and toggle-back navigation on `Conductors`/`Operators`, plus the `<kbd>` shortcut hints and hover-target precedence on the window flyout card's fork and fix-tab-name rows.
- `run-kit/ui/boards`: (modify) Document the `⌘D` / `⇧⌘D` role-board toggle behavior on `Conductors` and `Operators`.

## Impact

- `app/frontend/src/lib/keybindings.ts` & `app/frontend/src/lib/keybindings.test.ts`
- `app/frontend/src/components/settings-shortcuts-panel.tsx` & `app/frontend/src/components/settings-shortcuts-panel.test.tsx`
- `app/frontend/src/components/top-bar.tsx` & `app/frontend/src/components/top-bar.test.tsx`
- `app/frontend/src/components/sidebar/boards-section.tsx` & `app/frontend/src/components/sidebar/boards-section.test.tsx`
- `app/frontend/src/components/sidebar/row-flyout-card.tsx` & `app/frontend/src/components/sidebar/row-flyout-card.test.tsx`
- `app/frontend/src/app.tsx` & `app/frontend/src/app.test.tsx`
- `app/frontend/src/components/board/board-page.tsx`
- `app/frontend/src/components/shell/shell.tsx` & `app/frontend/src/components/shell/shell.test.tsx`
- Playwright e2e / demo specs that assert on `KeyB` for `sidebar-toggle` or `KeyD` for split or `KEY_ROWS` cell counts

## Open Questions

None — all shortcut assignments and UX behaviors were explicitly decided with the user during `/fab-discuss`.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Use `⌘\` (`Backslash`, `cmd`) and `⇧⌘\` (`Backslash`, `shifted`) for `split-horizontal` and `split-vertical` on macOS, keeping `⇧Ctrl+\` and `⇧Ctrl+-` on Win/Linux | Discussed — user explicitly chose Option 1 (`⌘\` and `⇧⌘\` VS Code style) to avoid colliding with `⌘-` app zoom and to free `KeyD` | S:98 R:95 A:95 D:98 |
| 2 | Certain | Expand `KEY_ROWS` in `SettingsShortcutsPanel` to 4 rows with the full number row (`Backquote`, `Digit1`–`Digit0`, `Minus`, `Equal`) at the top and standard punctuation (`Backslash`, `Quote`, `Comma`, `Period`, `Slash`) on rows 2–4 | Discussed — user explicitly requested showing the number row on Settings → Shortcuts | S:95 R:95 A:95 D:95 |
| 3 | Certain | Bind `sidebar-toggle` to `KeyS` (`⌘S` on macOS, `⇧Ctrl+S` on Win/Linux) and bind `fork-window` / `fork-window-worktree` to `KeyB` (`⌘B` / `⇧Ctrl+B` and `⇧⌘B` on macOS) | Discussed — user explicitly chose mnemonic letters: `S` = Sidebar, `B` = Branch/Fork | S:98 R:95 A:95 D:98 |
| 4 | Certain | Wrap both `Toggle navigation` hamburger buttons in `top-bar.tsx` (`SidebarHead` and left cluster) in `<Tip>` showing `Toggle sidebar (<chord>)` | Discussed — user requested tooltip at `(a)` exposing the sidebar shortcut | S:98 R:95 A:95 D:95 |
| 5 | Certain | Bind `board-switch-conductors` to `⌘D` (`⇧Ctrl+D` on Win/Linux) and `board-switch-operators` to `⇧⌘D`, toggling into and out of `/board/conductors` and `/board/operators`, and expose via `<Tip>` on `FleetStrip` pills `(b)` | Discussed — user explicitly agreed to `Cmd+D` → Conductors toggle and `Cmd+Shift+D` → Operators toggle with tooltips on `(b)` | S:98 R:95 A:95 D:95 |
| 6 | Certain | Bind `window-fix-name-operator` (`Fix tab name`) to `⌘E` and `rename-window` (`Tab: Rename`) to `⇧⌘E` on macOS (keyless base on Win/Linux where `⇧Ctrl+E` is `compose-toggle`), show `<kbd>` hints on the tab hover flyout rows, and target the open flyout's tab when hovered | Discussed — user explicitly agreed to #4b (`⌘E` fix tab name, `⇧⌘E` inline rename, `<kbd>` hints on flyout rows, and hover-aware target) | S:95 R:90 A:95 D:95 |
| 7 | Certain | Bind `create-server` (`New workspace`) to `⌘N` on macOS and move `new-app-window` (`New app window`) to `⇧⌘N` on macOS (both keyless base on Win/Linux where `⇧Ctrl+N` is `create-session`) | Discussed — user explicitly chose `Cmd+N` for new workspace and `Shift+Cmd+N` for new app window | S:98 R:95 A:95 D:98 |

7 assumptions (7 certain, 0 confident, 0 tentative, 0 unresolved).
