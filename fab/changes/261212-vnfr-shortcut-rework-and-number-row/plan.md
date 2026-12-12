# Plan: Shortcut Rework, Number Row Key Map, and Sidebar/Tab Shortcut Surfacing

**Change**: 261212-vnfr-shortcut-rework-and-number-row
**Intake**: `intake.md`

## Requirements

### run-kit/ui: Keyboard Shortcuts, Visual Key Map, and Chrome/Flyout Surfacing

#### R1: Split Pane Shortcuts on Backslash and 4-Row Visual Key Map with Number Row

`DEFAULT_BINDINGS` in `app/frontend/src/lib/keybindings.ts` MUST bind `split-horizontal` to `code: "Backslash", tier: "shifted", macTier: "cmd"` (`⌘\` on macOS, `⇧Ctrl+\` on Windows/Linux) and `split-vertical` to `code: "Minus", tier: "shifted", macCode: "Backslash"` (`⇧⌘\` on macOS, `⇧Ctrl+-` on Windows/Linux), freeing `KeyD` on macOS while keeping `ttyOnly: true` and `scope: "terminal"`.

`SettingsShortcutsPanel` (`app/frontend/src/components/settings-shortcuts-panel.tsx`) MUST render a 4-row `KEY_ROWS` layout whose first row is the full number row (`["Backquote", "Digit1", "Digit2", "Digit3", "Digit4", "Digit5", "Digit6", "Digit7", "Digit8", "Digit9", "Digit0", "Minus", "Equal"]`), followed by the QWERTY row ending in `"Backslash"`, the home row ending in `"Semicolon", "Quote"`, and the bottom row ending in `"Comma", "Period", "Slash"`.

- **GIVEN** a macOS host in `resolveBindings`
- **WHEN** `split-horizontal` and `split-vertical` are resolved with no user overrides
- **THEN** `split-horizontal` resolves to `{ code: "Backslash", tier: "cmd" }` (`⌘\`) and `split-vertical` resolves to `{ code: "Backslash", tier: "shifted" }` (`⇧⌘\`)
- **AND** on a Windows/Linux host they resolve to `{ code: "Backslash", tier: "shifted" }` (`⇧Ctrl+\`) and `{ code: "Minus", tier: "shifted" }` (`⇧Ctrl+-`)
- **AND** `SettingsShortcutsPanel` renders all 4 rows of `KEY_ROWS` including individual cells for `Digit1`–`Digit0`, `Minus`, `Equal`, `Backquote`, `Backslash`, `Comma`, and `Period`

#### R2: Sidebar Toggle on `KeyS` and Tooltip on Top-Bar Hamburger Buttons

`DEFAULT_BINDINGS` MUST bind `sidebar-toggle` to `code: "KeyS", tier: "shifted", macTier: "cmd"` (`⌘S` on macOS, `⇧Ctrl+S` on Windows/Linux) with `scope: "global"` and `ignoreInputs: true`.

Both `Toggle navigation` hamburger `<button>` mounts in `app/frontend/src/components/top-bar.tsx` (in `SidebarHead` when the desktop sidebar head is shown, and in the left cluster when the sidebar head is not shown) MUST be wrapped in `<Tip>` displaying `Toggle sidebar (${chord})` when `sidebar-toggle` has an enabled chord, or `"Toggle sidebar"` when unbound/disabled.

- **GIVEN** `TopBar` rendered on any sidebar-bearing mode (`terminal`, `server`, or `board`)
- **WHEN** the user hovers or focuses the `Toggle navigation` hamburger button (either in `SidebarHead` or in the left cluster)
- **THEN** a `<Tip>` tooltip renders with `Toggle sidebar (⌘S)` on macOS (`Toggle sidebar (Shift+Ctrl+S)` on Windows/Linux)
- **AND** pressing `⌘S` on macOS or `⇧Ctrl+S` on Windows/Linux triggers the stateful sidebar toggle in `shell.tsx`

#### R3: Conductors and Operators Role-Board Toggle Shortcuts and FleetStrip Tooltips

`DEFAULT_BINDINGS` MUST include:
- `board-switch-conductors`: `code: "KeyD", tier: "shifted", macTier: "cmd", scope: "global", kind: "builtin", label: "Toggle Conductors board", mapLabel: "conductors", ignoreInputs: true` (`⌘D` on macOS, `⇧Ctrl+D` on Windows/Linux)
- `board-switch-operators`: `code: "", tier: "shifted", macCode: "KeyD", scope: "global", kind: "builtin", label: "Toggle Operators board", mapLabel: "operators", ignoreInputs: true` (`⇧⌘D` on macOS, unbound by default on Windows/Linux)

Pressing `board-switch-conductors` (or `board-switch-operators`) when NOT on `/board/conductors` (or `/board/operators`) MUST navigate to `/board/conductors` (or `/board/operators`). Pressing the chord — or clicking the already-active `FleetStrip` pill — while on that role board MUST exit back to the last non-role-board route visited in the session, or fall back to the active/stored workspace's landing window (`resolveServerLandingWindow`) or `/` when landed cold on the role board.

Each pill in `FleetStrip` (`app/frontend/src/components/sidebar/boards-section.tsx`) MUST be wrapped in `<Tip>` showing `${label} (${chord})` when its corresponding binding is enabled, or `${label}` when unbound.

- **GIVEN** the user is on `/work/@1`
- **WHEN** the user presses `⌘D` (or `⇧Ctrl+D`)
- **THEN** the router navigates to `/board/conductors`
- **WHEN** the user presses `⌘D` again (or clicks the active `Conductors` pill in `FleetStrip`)
- **THEN** the router navigates back to `/work/@1`
- **AND** hovering the `Conductors` and `Operators` pills in `FleetStrip` displays `<Tip>` tooltips with their effective chords (`Conductors (⌘D)` and `Operators (⇧⌘D)` on macOS)

#### R4: Tab Hover Flyout Shortcuts (`⌘B`, `⇧⌘B`, `⌘E`), Inline Rename (`⇧⌘E`), and Hover-Aware Target

`DEFAULT_BINDINGS` MUST include:
- `fork-window`: `code: "KeyB", tier: "shifted", macTier: "cmd", scope: "terminal", kind: "builtin", label: "Fork conversation", description: "new tab, same directory", mapLabel: "fork"` (`⌘B` on macOS, `⇧Ctrl+B` on Windows/Linux)
- `fork-window-worktree`: `code: "", tier: "shifted", macCode: "KeyB", scope: "terminal", kind: "builtin", label: "Fork in new worktree", description: "new tab, new worktree + branch", mapLabel: "fork wt"` (`⇧⌘B` on macOS, unbound by default on Windows/Linux)
- `window-fix-name-operator`: `code: "", tier: "shifted", macCode: "KeyE", macTier: "cmd", scope: "terminal", kind: "builtin", label: "Fix tab name", description: "ask the operator to rename from transcript", mapLabel: "fix name"` (`⌘E` on macOS, unbound by default on Windows/Linux)
- `rename-window`: `code: "", tier: "shifted", macCode: "KeyE", scope: "terminal", kind: "builtin", label: "Rename tab", description: "edit the current tab's name inline", mapLabel: "rename"` (`⇧⌘E` on macOS, unbound by default on Windows/Linux)

`WindowFlyoutContent` in `app/frontend/src/components/sidebar/row-flyout-card.tsx` MUST render the effective `<kbd>` shortcut badge (`MENU_ROW_KBD_CLASS`) on the `Fork conversation`, `Fork to new worktree`, and `Fix tab name` action rows when their bindings are enabled and the row is not busy. While a tab's flyout card is open (`WindowFlyoutContent` mounted), pressing `fork-window`, `fork-window-worktree`, or `window-fix-name-operator` MUST invoke that open flyout tab's handler if available, and otherwise fall back to the active tab's palette action.

- **GIVEN** a forkable agent tab's hover flyout card is open in the sidebar
- **WHEN** the card renders on a macOS host
- **THEN** the `Fork conversation`, `Fork to new worktree`, and `Fix tab name` rows display `<kbd>` hints `⌘B`, `⇧⌘B`, and `⌘E`
- **AND** pressing `⌘B`, `⇧⌘B`, or `⌘E` while a background tab's flyout card is open invokes that hovered tab's fork or fix-tab-name handler rather than the active tab's

#### R5: New Workspace on `⌘N` and New App Window on `⇧⌘N`

`DEFAULT_BINDINGS` MUST bind `create-server` to `code: "", tier: "shifted", macCode: "KeyN", macTier: "cmd", scope: "global", kind: "builtin", label: "New workspace", description: "open the new workspace sheet", mapLabel: "new ws"` (`⌘N` on macOS) and update `new-app-window` to `code: "", tier: "shifted", macCode: "KeyN", scope: "global", kind: "builtin", label: "New app window", description: "duplicate this desktop window", mapLabel: "new app"` (`⇧⌘N` on macOS, no `macTier`). `create-server` MUST be dispatched in `AppLayout` (`app/frontend/src/app.tsx`) so pressing `⌘N` opens the New Workspace sheet from any route.

- **GIVEN** a macOS desktop shell host on any route
- **WHEN** the user presses `⌘N`
- **THEN** the New Workspace sheet opens (`openNewSheet({ level: "workspace" })`)
- **AND** pressing `⇧⌘N` invokes `newShellWindow()` (`new-app-window`)

### Non-Goals

- Changing Windows/Linux `compose-toggle` (`⇧Ctrl+E`) or `create-session` (`⇧Ctrl+N`) defaults — both remain untouched.
- Removing or altering the macOS desktop shell's `⌘-` / `⌘+` / `⌘0` app zoom menu accelerators — choosing `⌘\` / `⇧⌘\` for split pane leaves app zoom intact.

### Design Decisions

#### Split Pane Uses Backslash (`⌘\` / `⇧⌘\`) on macOS to Preserve App Zoom and Free `KeyD`
**Decision**: Move `split-horizontal` and `split-vertical` on macOS from `⌘D`/`⇧⌘D` to `⌘\`/`⇧⌘\` (`Backslash`), matching VS Code / Cursor and aligning with the Windows/Linux `⇧Ctrl+\` divider mnemonic.
**Why**: Unshifted `⌘-` is claimed by the desktop shell's View → Zoom Out menu accelerator (`CmdOrCtrl+-`) and browser zoom, whereas `Backslash` is unclaimed in every tier on both macOS and Windows/Linux and visually depicts the vertical split divider `|`.
**Rejected**: `⌘-` / `⇧⌘-` (collides with `⌘-` Zoom Out in `app/desktop/src/menu.ts` and browsers); keeping `⌘D` / `⇧⌘D` (blocks `⌘D` / `⇧⌘D` for the Conductors / Operators board toggles).
*Introduced by*: 261212-vnfr-shortcut-rework-and-number-row

#### Mnemonic Letter Pairing: `S` for Sidebar, `B` for Branch/Fork, `D` for Conductors/Operators, `E` for Edit/Fix Name, `N` for New Workspace/App Window
**Decision**: Assign `⌘S` (`⇧Ctrl+S`) to `sidebar-toggle`, `⌘B` (`⇧Ctrl+B`) / `⇧⌘B` to `fork-window` / `fork-window-worktree`, `⌘D` (`⇧Ctrl+D`) / `⇧⌘D` to `board-switch-conductors` / `board-switch-operators`, `⌘E` / `⇧⌘E` to `window-fix-name-operator` / `rename-window`, and `⌘N` / `⇧⌘N` to `create-server` / `new-app-window`.
**Why**: Grouping related actions as unshifted/shifted pairs on mnemonic letters (`B` = Branch conversation / worktree, `D` = Conductors / Operators fleet strip pair, `E` = fix / edit tab name, `N` = new workspace / new app window, `S` = Sidebar) maximizes discoverability without introducing any same-tier same-scope collisions.
**Rejected**: `⇧⌘W` for New Workspace (sits on the destructive `⌘W` Close Tab / `⇧⌘W` Close App Window letter, making a slipped Shift key destructive); sharing `⌘S` between Sidebar and Fork (direct conflict).
*Introduced by*: 261212-vnfr-shortcut-rework-and-number-row

## Tasks

### Phase 1: Keybinding Registry & Visual Key Map

- [x] T001 Update `DEFAULT_BINDINGS` in `app/frontend/src/lib/keybindings.ts` and update `PALETTE_RESOLUTIONS` and unit tests in `app/frontend/src/lib/keybindings.test.ts` and `app/frontend/src/components/shell/shell.test.tsx` for the new and updated bindings (`split-horizontal`, `split-vertical`, `sidebar-toggle`, `board-switch-conductors`, `board-switch-operators`, `fork-window`, `fork-window-worktree`, `window-fix-name-operator`, `rename-window`, `create-server`, `new-app-window`) <!-- R1, R2, R3, R4, R5 -->
- [x] T002 Expand `KEY_ROWS` to 4 rows (adding the full number row and standard ANSI punctuation cells) in `app/frontend/src/components/settings-shortcuts-panel.tsx` and update unit tests in `app/frontend/src/components/settings-shortcuts-panel.test.tsx` <!-- R1, R5 -->

### Phase 2: Chrome Tooltips & Role-Board Toggle Navigation

- [x] T003 [P] Wrap both `Toggle navigation` hamburger buttons (`SidebarHead` and left cluster) in `<Tip>` showing `Toggle sidebar (<chord>)` in `app/frontend/src/components/top-bar.tsx` and add unit tests in `app/frontend/src/components/top-bar.test.tsx` <!-- R2 -->
- [x] T004 [P] Add role-board toggle return-route tracking (`app/frontend/src/lib/role-board-toggle.ts`), wrap `FleetStrip` `Conductors` and `Operators` pills in `<Tip>` with their effective chords and active toggle-out click in `app/frontend/src/components/sidebar/boards-section.tsx`, and update `app/frontend/src/components/sidebar/boards-section.test.tsx` <!-- R3 -->

### Phase 3: Flyout Card Shortcut Hints, Hover-Target Precedence & Global/Route Dispatch

- [x] T005 Add `<kbd>` shortcut badges and `getActiveFlyoutWindowActions()` open-flyout handler registration in `app/frontend/src/components/sidebar/row-flyout-card.tsx`, wire `create-server`, `board-switch-conductors`, `board-switch-operators`, `fork-window`, `fork-window-worktree`, `window-fix-name-operator`, and `rename-window` in `app/frontend/src/app.tsx` and `app/frontend/src/components/board/board-page.tsx`, and update tests in `app/frontend/src/components/sidebar/row-flyout-card.test.tsx` and `app/frontend/src/app.test.tsx` <!-- R3, R4, R5 -->

## Acceptance

### Functional Completeness

- [x] A-001 R1: `split-horizontal` and `split-vertical` resolve to `⌘\` and `⇧⌘\` on macOS and `⇧Ctrl+\` and `⇧Ctrl+-` on Windows/Linux with zero conflicts in `findConflicts`
- [x] A-002 R1: `SettingsShortcutsPanel` renders a 4-row `KEY_ROWS` grid whose first row contains `Backquote`, `Digit1`–`Digit0`, `Minus`, and `Equal`, and whose remaining rows include `Backslash`, `Quote`, `Comma`, `Period`, and `Slash`
- [x] A-003 R2: `sidebar-toggle` resolves to `⌘S` on macOS and `⇧Ctrl+S` on Windows/Linux, and both `Toggle navigation` buttons in `TopBar` render a `<Tip>` with `Toggle sidebar (<chord>)`
- [x] A-004 R3: `board-switch-conductors` (`⌘D` / `⇧Ctrl+D`) and `board-switch-operators` (`⇧⌘D`) toggle into `/board/conductors` and `/board/operators` and return to the prior non-role-board route (or landing fallback) when pressed or clicked again while active, and `FleetStrip` pills display `<Tip>` tooltips with their chords
- [x] A-005 R4: `fork-window` (`⌘B` / `⇧Ctrl+B`), `fork-window-worktree` (`⇧⌘B`), `window-fix-name-operator` (`⌘E`), and `rename-window` (`⇧⌘E`) are registered in `DEFAULT_BINDINGS`, the tab flyout card renders `<kbd>` hints on its fork and fix-tab-name rows, and pressing those chords while a tab's flyout card is open acts on the hovered tab
- [x] A-006 R5: `create-server` (`⌘N` on macOS) and `new-app-window` (`⇧⌘N` on macOS) are registered in `DEFAULT_BINDINGS` and `create-server` opens the New Workspace sheet from any route

### Behavioral Correctness

- [x] A-007 R1: `findConflicts` reports zero conflicts across all four host combinations (`mac`/`other` × `shell`/`browser`)
- [x] A-008 R2: `shell.tsx`'s `useSidebarKeyboardToggle` responds to the updated `sidebar-toggle` default (`KeyS`)
- [x] A-009 R3: Switching between `/board/conductors` and `/board/operators` preserves the last non-role-board return route so toggling out of the second role board returns to the workspace/tab rather than bouncing to the first role board

### Scenario Coverage

- [x] A-010 R1: Unit tests in `keybindings.test.ts` and `settings-shortcuts-panel.test.tsx` verify the `⌘\`/`⇧⌘\` split bindings and the 4-row `KEY_ROWS` rendering
- [x] A-011 R2: Unit tests in `top-bar.test.tsx` and `shell.test.tsx` verify the `Toggle sidebar` tooltip on both hamburger mounts and the `KeyS` keyboard toggle
- [x] A-012 R3: Unit tests in `boards-section.test.tsx` and `app.test.tsx` verify `FleetStrip` tooltips and role-board toggle entry/exit
- [x] A-013 R4: Unit tests in `row-flyout-card.test.tsx` and `app.test.tsx` verify `<kbd>` shortcut badges on the flyout rows and hover-target precedence when a flyout card is open
- [x] A-014 R5: Unit tests in `keybindings.test.ts` and `settings-shortcuts-panel.test.tsx` verify `create-server` (`⌘N`) and `new-app-window` (`⇧⌘N`) resolution and browser-reserved desktop pills

### Edge Cases & Error Handling

- [x] A-015 R3: Landing cold on `/board/conductors` or `/board/operators` with no prior in-session route exits cleanly to the active/stored server's landing window or `/` when toggled off
- [x] A-016 R4: When no flyout card is open (or the open flyout card's tab does not support fork / fix-tab-name), pressing `⌘B`, `⇧⌘B`, or `⌘E` falls back to the current tab's palette action (or no-ops when the current tab does not support it)

### Code Quality

- [x] A-017 Pattern consistency: New code follows naming and structural patterns of surrounding code
- [x] A-018 No unnecessary duplication: Existing utilities (`chordHintFor`, `withShortcutHints`, `MENU_ROW_KBD_CLASS`, `Tip`) are reused
- [x] A-019 Readability and maintainability: Functions remain small, focused, and free of narration comments
- [x] A-020 Type safety: Frontend code uses strict TypeScript types and narrowing without unsafe casts

## Notes

- Check items as you review: `- [x]`
- All acceptance items must pass before `/fab-continue` (hydrate)
- If an item is not applicable, mark checked and prefix with **N/A**: `- [x] A-NNN **N/A**: {reason}`

## Deletion Candidates

- `app/frontend/src/components/settings-shortcuts-panel.tsx:569-584` — `if (code === "…")` branch in `keyCell` (and its `idx` parameter) is now unreachable because `KEY_ROWS` renders individual `Digit1`–`Digit0` cells on the number row instead of the collapsed `"…"` placeholder.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Track the last non-role-board route in a lightweight module store (`lib/role-board-toggle.ts`) updated by `AppLayout` so both `AppLayout` keyboard chords and `FleetStrip` pill clicks share identical toggle-in / toggle-out behavior | Keeps state out of React context churn while letting `AppLayout` and `FleetStrip` coordinate seamlessly | S:90 R:95 A:95 D:90 |
| 2 | Certain | Register the open flyout card's `onFork`, `onForkWorktree`, and `onFixTabName` callbacks in `row-flyout-card.tsx` module state while `WindowFlyoutContent` is mounted | `WindowFlyoutContent` mounts only while a tab's flyout card is open, so registering there adds zero render overhead to closed `WindowRow`s and respects the sidebar's `React.memo` contract | S:92 R:95 A:95 D:92 |

2 assumptions (2 certain, 0 confident, 0 tentative).
