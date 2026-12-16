# Plan: Creation Triad (`+ New ▾`), Host/Surface Shortcut Swap & Modifier-Hold Key Hints

**Change**: 261216-71bu-new-triad-shortcuts-modifier-hints
**Intake**: `intake.md`

## Requirements

### Shortcuts & Desktop Shell: Hosts vs. Surfaces & Fork Retirement

#### R1: Swap macOS Hosts (`⌘1–9`) and Surfaces (`⌥⌘1–4`)
On macOS, desktop-shell host switching SHALL use `Cmd+1`–`Cmd+9` (`⌘1–9`) in `app/desktop/src/menu.ts`, and `MAC_SHELL_CMD_CLAIMS` in `app/frontend/src/lib/keybindings.ts` SHALL claim `Digit1`–`Digit9` on the `cmd` tier as shell-owned (`label: "host"`). Surface toggles (`tty-toggle`, `code-toggle`, `web-toggle`, `gui-toggle`) SHALL use `macTier: "optcmd"` (`⌥⌘1`–`⌥⌘4`) on macOS, enabling them in both desktop shell and macOS browsers. Win/Linux host switching (`Alt+1–9`) and surface toggles (`⇧Ctrl+1–4`) SHALL remain unchanged. `shell-strip.ts` hints (`hostAcceleratorHint`, `keyHintLabel`, `keyHintTip`, `isHintChord`) SHALL reflect `⌘1–9` on darwin.

- **GIVEN** HexoKit running on macOS (desktop shell or browser)
- **WHEN** resolving `DEFAULT_BINDINGS` and desktop shell menu accelerators
- **THEN** `tty/code/web/gui-toggle` resolve to `⌥⌘1`–`⌥⌘4` (`enabled: true` in both shell and browser), `hostsMenu` binds `Cmd+1`–`Cmd+9` on macOS, and `MAC_SHELL_CMD_CLAIMS` includes `Digit1`–`Digit9` (`cmd`, `shell`)

#### R2: Retire Fork Shortcut Family (`⌘B` / `⇧⌘B`)
`DEFAULT_BINDINGS` in `app/frontend/src/lib/keybindings.ts` SHALL NOT contain `fork-window` or `fork-window-worktree`. Command Palette actions (`Tab: Fork`, `Tab: Fork in New Worktree`) and sidebar flyout Fork rows SHALL remain functional as keyless actions.

- **GIVEN** the resolved default keybindings on macOS and Win/Linux
- **WHEN** looking up `fork-window`, `fork-window-worktree`, or `KeyB`
- **THEN** neither action exists in `DEFAULT_BINDINGS` and `⌘B` / `⇧⌘B` / `⇧Ctrl+B` are unbound

### UI: `+ New ▾` Creation Triad & Direct Workspace Launcher

#### R3: Single `+ New ▾` Triad Button & Direct `WorkspaceLauncherOverlay`
On `terminal`, `board`, and `server` routes, `NewSplitButton` SHALL render a single menu-trigger button (`+ New ▾`, or `+▾` when `iconOnly`) opening the Creation Triad menu in one click. On `host` and `rk-daemon`, it SHALL render a plain `+ Workspace` button invoking `create-server`. On `terminal`/`board`, the menu SHALL group rows into `IN <server> › <group>` (`New tab` `⌘T`, `New tab… (launcher)` `hold ⌘T`, `Split new tab…` `⌘D`, `Reopen closed tab` `⇧⌘T`), `WORKSPACES & GROUPS` (`Workspaces & repos…` `⌘N`, `New group` `⌥⌘T`), and `OTHER` (`Tab at folder…`, `Web tab…`). Clicking `Workspaces & repos…`, `+ Workspace`, or pressing `⌘N` (`create-server`) on desktop SHALL open `WorkspaceLauncherOverlay` directly (`openBloomed()`); on mobile it SHALL fall back to `NewSheet` at Workspace level.

- **GIVEN** a desktop terminal route
- **WHEN** the user clicks `+ New ▾`
- **THEN** the Creation Triad menu opens immediately showing `New tab`, `New tab… (launcher)` with `hold <chord>` badge, `Split new tab…`, `Reopen closed tab`, `Workspaces & repos…`, `New group`, `Tab at folder…`, and `Web tab…`

- **GIVEN** any desktop route
- **WHEN** the user clicks `Workspaces & repos…`, clicks `+ Workspace`, or taps `⌘N`
- **THEN** `WorkspaceLauncherOverlay` opens immediately in bloomed mode

### UI: Tooltip Chords & Modifier-Hold Keycap Hints

#### R4: Registered Chords on `<Tip kbd>`
`PaneSegment` (Split H / Split V), `SurfaceToggleGroup` (`tty`/`code`/`web`/`gui`), `HistoryNav` (Back / Forward), tab inline-rename (`minimal-terminal.tsx` and `top-bar.tsx`), and `NewSplitButton` SHALL display their effective registered shortcut chord via `<Tip kbd={...}>` (omitted when unbound/disabled).

- **GIVEN** a desktop terminal route with enabled default bindings
- **WHEN** inspecting tooltips on `PaneSegment`, `SurfaceToggleGroup`, `HistoryNav`, tab rename, and `+ New ▾`
- **THEN** each passes its effective chord via `Tip`'s `kbd` prop (and reflects user rebinds or disabled state dynamically)

#### R5: ~320 ms Tier-Aware Modifier-Hold Keycap Hints
Holding a pure modifier chord (`⌘`, `⌥⌘`, `⇧⌘`, `⌃` on macOS; `⇧Ctrl`, `Alt` on Win/Linux) for `MODIFIER_HINT_DELAY_MS` (320 ms) with no non-modifier key pressed, no modal/launcher/palette open, and window focused SHALL activate the matching held modifier tier via a single `ModifierHintsProvider`. Any non-modifier `keydown`, `blur`, or `visibilitychange` (hidden) SHALL cancel immediately. `ShellHostsContext` SHALL derive `holdHints` from `useModifierHoldTier()` (`"cmd"` on darwin, `"alt"` on Win/Linux). Visible chrome controls (`SidebarToggle`, `HistoryNav`, `SurfaceToggleGroup`, `PaneSegment`, `QuakeLauncher`, `SettingsGearButton`, sidebar Settings button, `LayoutChip`, and `NewSplitButton`) SHALL render a zero-layout-shift `<ModifierHintBadge>` showing the effective completion key from `useKeybindings()` when the held tier matches their enabled binding's tier (with `+ New ▾` displaying the enabled triad keys such as `T·D·N`, or `N` on `+ Workspace`).

- **GIVEN** a macOS desktop terminal route with no modal open
- **WHEN** the user holds `⌘` alone for ≥320 ms
- **THEN** Host squares light up `1`–`9` and `cmd`-tier chrome controls display their completion keycaps (`S`, `[`, `]`, `T·D·N`, `\`, `;`, `,`, `J`) with zero layout shift; releasing `⌘` or pressing any key hides all badges immediately

- **GIVEN** a macOS desktop terminal route with no modal open
- **WHEN** the user holds `⌥⌘` for ≥320 ms
- **THEN** `SurfaceToggleGroup` buttons display `1`, `2`, `3`, `4` overlays

- **GIVEN** a user pressing a fast `⌘C` or `⌘T` (<320 ms)
- **WHEN** the key is pressed and released
- **THEN** no modifier-hold keycap hints ever flash

### Deprecated Requirements

#### Fork Shortcut Family (`⌘B` / `⇧⌘B`)
**Reason**: Fork actions are now first-class cells in the `⌘T` / `⌘D` launchers; keeping dedicated `⌘B`/`⇧⌘B` chords duplicates them and consumes prime `⌘B` real estate.
**Migration**: Hold `⌘T` or `⌘D` (cells `3`/`6`), or invoke `Tab: Fork` / `Tab: Fork in New Worktree` from Command Palette or row flyout.

## Tasks

### Phase 1: Shortcuts, Shell Accelerators & Core Helpers

- [x] T001 Update macOS Hosts accelerators to `Cmd+1`–`Cmd+9` in `app/desktop/src/menu.ts`; update `app/frontend/src/lib/keybindings.ts` (`tty/code/web/gui-toggle` `macTier: "optcmd"`, `MAC_SHELL_CMD_CLAIMS` `Digit1`–`Digit9`, remove `fork-window`/`fork-window-worktree` from `DEFAULT_BINDINGS`); update `app/frontend/src/lib/shell-strip.ts` (`hostAcceleratorHint`, `keyHintLabel`, `keyHintTip`, `isHintChord`) and their tests (`keybindings.test.ts`, `shell-strip.test.ts`, `settings-shortcuts-panel.test.tsx`, `layout.test.ts`) <!-- R1 -->
- [x] T002 [P] Create pure modifier-hold helpers in `app/frontend/src/lib/modifier-hints.ts` + colocated unit tests `modifier-hints.test.ts`, `ModifierHintsProvider` / `useModifierHoldTier` / `useModifierHint` in `app/frontend/src/hooks/use-modifier-hints.tsx` + `use-modifier-hints.test.tsx`, and `<ModifierHintBadge>` in `app/frontend/src/components/modifier-hint-badge.tsx` <!-- R5 -->

### Phase 2: `+ New ▾` Creation Triad & Direct Workspace Launcher

- [x] T003 Update `app/frontend/src/lib/new-split.ts` + `new-split.test.ts` and `app/frontend/src/components/new-split-button.tsx` + `new-split-button.test.tsx` to render the single `+ New ▾` button opening the Creation Triad menu (with `holdBadgeFor` on `New tab… (launcher)`, `Split new tab…`, `Workspaces & repos…`, `New group`, `Reopen closed tab`, `Tab at folder…`, `Web tab…`), `<Tip kbd>`, and modifier-hold badge (`T·D·N` / `N`) <!-- R3 -->
- [x] T004 Update `app/frontend/src/hooks/use-global-palette-actions.ts` (`create-server` opens `WorkspaceLauncherOverlay` on desktop, `NewSheet` on mobile) and `app/frontend/src/app.tsx` (mount `ModifierHintsProvider`, dispatch `create-server` / `⌘N` directly to `openBloomed()` on desktop), updating `use-global-palette-actions.test.tsx`, `app.test.tsx`, and `workspace-launcher-overlay.test.tsx` <!-- R3 -->

### Phase 3: `<Tip kbd>` Coverage & Chrome Modifier-Hold Overlays

- [x] T005 Wire missing `<Tip kbd>` chords and `<ModifierHintBadge>` overlays onto `PaneSegment` (`pane-segment.tsx`), `HistoryNav`, `SurfaceToggleGroup`, `SidebarToggle`, `SettingsGearButton`, and tab rename (`top-bar.tsx`, `minimal-terminal.tsx`), `QuakeLauncher` (`quake-launcher.tsx`), `LayoutChip` (`layout-chip.tsx`), sidebar Settings button (`sidebar/index.tsx`), and migrate `ShellHostsContext` (`shell-hosts-context.tsx`) to consume `useModifierHoldTier()` (updating `titlebar-strip.test.tsx`, `top-bar.test.tsx`, and sidebar tests) <!-- R4 -->

### Phase 4: E2E Verification, Demo & Build

- [x] T006 Update affected Playwright e2e specs and demos (`new-split`, `cmd-n`, `minimal-ui`, `keyboard-shortcuts`, `top-bar` specs as needed), verify desktop shell tests (`cd app/desktop && npm test` or `pnpm test`), run `just lint`, `just test-backend`, `just test-frontend`, targeted Playwright e2e specs, and `just build` <!-- R5 -->

## Acceptance

### Functional Completeness

- [x] A-001 R1: `app/desktop/src/menu.ts` binds `Cmd+1`–`Cmd+9` on macOS (`Alt+1–9` on Win/Linux); `tty/code/web/gui-toggle` bind `⌥⌘1`–`⌥⌘4` on macOS (`⇧Ctrl+1–4` on Win/Linux) and work in macOS browsers; `MAC_SHELL_CMD_CLAIMS` claims `Digit1`–`Digit9` on `cmd`
- [x] A-002 R2: `fork-window` and `fork-window-worktree` are absent from `DEFAULT_BINDINGS` while Command Palette and flyout Fork actions remain functional
- [x] A-003 R3: `+ New ▾` renders as a single button on `terminal`/`board`/`server` routes opening the Creation Triad menu; `+ Workspace` renders on `host`/`rk-daemon`; clicking `Workspaces & repos…`, `+ Workspace`, or pressing `⌘N` on desktop opens `WorkspaceLauncherOverlay` immediately
- [x] A-004 R4: `PaneSegment`, `SurfaceToggleGroup`, `HistoryNav`, tab rename, and `NewSplitButton` pass effective chords via `<Tip kbd={...}>`
- [x] A-005 R5: Holding `⌘` / `⌥⌘` / `⇧⌘` (macOS) or `⇧Ctrl` / `Alt` (Win/Linux) for ≥320 ms displays matching zero-layout-shift completion keycaps on Host squares and chrome controls; fast keypresses (<320 ms), non-modifier keys, blur, and open modals/launchers suppress/clear hints immediately

### Scenario Coverage

- [x] A-006 R1: Unit tests verify `⌘1–9` shell claims, `⌥⌘1–4` surface toggles in both macOS shell and browser, updated `shell-strip` hints, and desktop menu compilation/tests
- [x] A-007 R3: Unit and e2e tests verify `+ New ▾` Triad menu items, `hold` badge rendering, and direct `⌘N` / `Workspaces & repos…` → `WorkspaceLauncherOverlay`
- [x] A-008 R5: Unit tests cover `classifyHeldModifier`, `completionKeyLabel`, 320 ms timer delay, early non-modifier cancellation, modal suppression, and `ShellHostsContext` unified hold hints

### Code Quality

- [x] A-009 Pattern consistency: Pure helpers colocated with Vitest tests, zero hardcoded chords (everything derived from `useKeybindings()`), zero layout shift on modifier hold, and updated `Proves:`/`Steps:` JSDoc comments on touched Playwright specs
- [x] A-010 Verification gates: `just lint`, `just test-backend`, `just test-frontend`, desktop shell unit tests, affected Playwright e2e specs, and `just build` pass

## Notes

- Check items as you review: `- [x]`
- All acceptance items must pass before `/fab-continue` (hydrate)

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Confident | Keep `WorkspaceLauncherOverlay`'s `startHold`/`releaseHold` methods on its controller for test compatibility while routing `⌘N` (`create-server`) directly to `openBloomed()` on desktop | Avoids unnecessary churn in internal overlay helpers while delivering immediate `⌘N` bloom on tap | S:85 R:95 A:90 D:85 |
| 2 | Confident | Keep `data-testid="new-split"` and `data-testid="new-split-primary"` (or trigger) stable so existing CSS height-axis rules (`.rk-terminal-tools [data-testid="new-split"]`) continue applying cleanly | Preserves Row 1 compact 24px height alignment without CSS regressions | S:85 R:95 A:95 D:90 |

2 assumptions (0 certain, 2 confident, 0 tentative).
