# Intake: Creation Triad (`+ New ▾`), Host/Surface Shortcut Swap & Modifier-Hold Key Hints

**Change**: 261216-71bu-new-triad-shortcuts-modifier-hints
**Created**: 2026-12-16

## Origin

> User follow-up during discussion of top-bar ergonomics and shortcuts:
> "Another small improvement to think about. Now that we have super powered Cmd N and Cmd T, we should expose them clearly. Right now, both '+ Tab' and the menu under it [are] underwhelming. What are your thoughts on any UX improvements here and also the other shortcuts?"
>
> Agreed decisions from conversation:
> 1. Reserve `⌘1–9` for switching Hosts in the desktop shell on macOS (moving from `⌥⌘1–9`), and move surface toggles (`tty`/`code`/`web`/`gui`) to `⌥⌘1–4` on macOS (leaving Win/Linux `Alt+1–9` Hosts and `⇧Ctrl+1–4` Surfaces intact).
> 2. Add missing registered shortcut chords (`kbd`) to `<Tip>` tooltips across Row 1 & Row 2 (`PaneSegment`, `SurfaceToggleGroup`, `HistoryNav`, inline tab rename, and `+ New ▾`).
> 3. Remove the Fork shortcut family (`⌘B` / `⇧⌘B`, `fork-window` / `fork-window-worktree` in `DEFAULT_BINDINGS`) since Fork is now owned by the `⌘T` / `⌘D` launchers. Keep `⌘D` for now.
> 4. Replace `[ + Tab | ▾ ]` with a single **`+ New ▾`** button (Option C) whose dropdown menu is organized around the Creation Triad (`⌘T` Tab / Tab launcher, `⌘D` Split new tab, `⌘N` Workspaces & repos, `⌥⌘T` New group, `⇧⌘T` Reopen closed tab, plus `Tab at folder…` and `Web tab…`).
> 5. Route clicking `Workspaces & repos…`, Host `+ Workspace`, and tapping `⌘N` on desktop directly to `WorkspaceLauncherOverlay` (opening the hop repos & containers launcher immediately rather than `NewSheet`, which remains reachable as `[5] New Workspace at folder…` inside the launcher and on mobile).
> 6. Add a ~320 ms tier-aware modifier-hold keycap hint overlay across the UI chrome — unifying the existing Host Squares hold-hint behavior with toolbar buttons (`S`, `[`, `]`, `T·D·N`, `1`–`4`, `\`, `;`, `,`, `J`) so holding `⌘`, `⌥⌘`, or `⇧⌘` reveals the exact completion key on every matching visible control with zero layout shift.

## Why

1. **Creation launchers are hidden from mouse & casual users**: `+ Tab ▾` still renders a 10-item legacy menu predating the superpowered `⌘T`, `⌘D`, and `⌘N` launchers. Clicking `Workspace… ⌘N` opens the old `NewSheet` instead of `WorkspaceLauncherOverlay`, `⌘D` (Split new tab) is absent from the menu entirely, and nothing teaches the hold-to-bloom gesture or surfaces the hop repo launcher from the toolbar.
2. **Host vs. Surface digit chords are inverted on macOS**: Switching top-level Hosts deserves the prime unshifted `⌘1–9` tier in the Electron shell, while moving surface toggles (`tty`/`code`/`web`/`gui`) to `⌥⌘1–4` also unblocks them in macOS browsers (where `⌘1–9` is browser-reserved).
3. **Shortcut discoverability gaps**: Several visible toolbar controls (`PaneSegment` splits, `SurfaceToggleGroup` tiles, `HistoryNav` back/forward, tab rename) already have registered bindings yet omit `kbd` from `<Tip>`. And unlike the Host Squares' modifier-hold digits, none of the HexoKit chrome buttons reveal their completion keys when a modifier is held.
4. **Redundant Fork chords**: `⌘B` / `⇧⌘B` are now redundant with the `⌘T` / `⌘D` launchers' Fork rows and consume valuable unshifted `⌘B` real estate.

## What Changes

### 1. Swap `⌘1–9` (Hosts) and `⌥⌘1–4` (Surfaces) on macOS
- **`app/desktop/src/menu.ts`**: Change macOS host switcher accelerators in `hostsMenu` from `Alt+Cmd+${index + 1}` to `Cmd+${index + 1}` (keeping Win/Linux `Alt+${index + 1}` and host cycling `Alt+Cmd+Left/Right` / `Alt+PageUp/PageDown`).
- **`app/frontend/src/lib/keybindings.ts`**:
  - Update `tty-toggle`, `code-toggle`, `web-toggle`, `gui-toggle` to `macTier: "optcmd"` (`⌥⌘1`–`⌥⌘4` on macOS; `⇧Ctrl+1`–`4` unchanged on Win/Linux).
  - Add `Digit1`–`Digit9` (`tier: "cmd"`, `label: "host"`, `owner: "shell"`, `platform: "mac"`) to `MAC_SHELL_CMD_CLAIMS`.
- **`app/frontend/src/lib/shell-strip.ts`**:
  - Update `hostAcceleratorHint("darwin", i)` to `⌘${i + 1}`, `keyHintLabel("darwin")` to `"⌘"`, `keyHintTip("darwin")` to `"⌘1–9 switches host · ⌥⌘←/→ cycles · ⇧⌘H focuses the squares"`, and `isHintChord` for darwin to check plain `metaKey && !altKey && !ctrlKey && !shiftKey` (Win/Linux checks plain `altKey && !ctrlKey && !metaKey && !shiftKey`).

### 2. Retire Fork Shortcut Family (`⌘B` / `⇧⌘B`)
- **`app/frontend/src/lib/keybindings.ts`**: Remove `fork-window` and `fork-window-worktree` entries from `DEFAULT_BINDINGS`. Keep the Command Palette entries (`Tab: Fork`, `Tab: Fork in New Worktree`) and flyout actions working as keyless actions.

### 3. Single `+ New ▾` Triad Button & Direct `WorkspaceLauncherOverlay` Entry
- **`app/frontend/src/lib/new-split.ts` & `app/frontend/src/components/new-split-button.tsx`**:
  - Replace the two-segment `[ + Tab | ▾ ]` split button on `terminal`, `board`, and `server` routes with a single **`+ New ▾`** menu button (`+▾` when `iconOnly`) that opens the Creation Triad dropdown in one click. Keep plain `+ Workspace` (no caret) on `host` and `rk-daemon`, now invoking `create-server` → `WorkspaceLauncherOverlay`.
  - Rebuild `newSplitSections` for `terminal` / `board` around the Creation Triad:
    - `IN <server> › <group>`: `New tab` (`create-window`, `⌘T`), `New tab… (launcher)` (`tab-launcher-open`, hold-`⌘T` badge), `Split new tab…` (`split-new-tab`, `⌘D`), `Reopen closed tab` (`reopen-window`, `⇧⌘T`)
    - `WORKSPACES & GROUPS`: `Workspaces & repos…` (`create-server`, `⌘N`), `New group` (`create-session` / `create-session-instant` on board, `⌥⌘T`)
    - `OTHER`: `Tab at folder…` (`create-window-at-folder`), `Web tab…` (`create-iframe-window`)
  - On `server` route: `IN <server>` (`New group`, `Group at folder…`) + `Workspaces & repos…`.
  - Support optional `holdBadgeFor?: string` on `NewSplitRow` so `New tab… (launcher)` displays `hold ⌘T` (derived from the effective `create-window` chord, omitted when disabled/unbound).
- **`app/frontend/src/hooks/use-global-palette-actions.ts` & `app/frontend/src/app.tsx`**:
  - Update `create-server` (`Workspace: Create`) so on desktop it opens `WorkspaceLauncherOverlay` (`requestWorkspaceLauncher()`), falling back to `openNewSheet({ level: "workspace" })` on mobile layout.
  - Update `⌘N` (`create-server`) keybinding dispatch on desktop to open `WorkspaceLauncherOverlay` immediately on tap (removing the 180–700 ms tap-vs-hold delay on `⌘N` so tapping `⌘N` and clicking `Workspaces & repos…` / `+ Workspace` give the exact same immediate hop+containers launcher).

### 4. Add Missing `<Tip kbd={...}>` Chords
- **`app/frontend/src/components/pane-segment.tsx`**: Pass `kbd` from `useActionChord("split-horizontal")` and `useActionChord("split-vertical")` to the Split H / Split V `<Tip>`s.
- **`app/frontend/src/components/top-bar.tsx`**:
  - Pass `kbd` from `useActionChord("go-back")` and `useActionChord("go-forward")` to `HistoryNav`'s Back / Forward `<Tip>`s.
  - Pass `kbd` from `useActionChord("tty-toggle" | "code-toggle" | "web-toggle" | "gui-toggle")` to each `SurfaceToggleGroup` button's `<Tip>`.
  - Pass `kbd` from `useActionChord("rename-window")` to the tab inline-rename `<Tip>` in `top-bar.tsx` and `minimal-terminal.tsx`.
- **`app/frontend/src/components/new-split-button.tsx`**: Use `<Tip label={...} kbd={...} note={...}>` instead of embedding the chord in the label string.

### 5. Tier-Aware Modifier-Hold Keycap Hints (~320 ms delay)
- **`app/frontend/src/lib/modifier-hints.ts`**: Pure helpers:
  - `MODIFIER_HINT_DELAY_MS = 320`
  - `HeldModifierTier = "cmd" | "optcmd" | "shifted" | "ctrl" | "alt"`
  - `classifyHeldModifier(e, platform): HeldModifierTier | null` — recognizes pure modifier holds without stray modifiers; returns `null` when a non-modifier key is down.
  - `completionKeyLabel(code: string): string` — maps `KeyboardEvent.code` to compact single-key completion badge (`KeyS` → `"S"`, `Digit1` → `"1"`, `BracketLeft` → `"["`, `BracketRight` → `"]"`, `Backslash` → `"\\"`, `Semicolon` → `";"`, `Comma` → `","`, etc.).
- **`app/frontend/src/hooks/use-modifier-hints.tsx`**:
  - Single `ModifierHintsProvider` mounted in `AppLayout` (one window listener pair + 320 ms timer, cancelled immediately on any non-modifier `keydown`, `blur`, `visibilitychange`, or when a modal/launcher/palette is open).
  - `useModifierHoldTier(): HeldModifierTier | null`
  - `useModifierHint(actionId: string): string | null` — matches `heldTier` against the binding's effective tier in `useKeybindings()` and returns `completionKeyLabel(binding.code)` only when `binding.enabled` is true.
- **`app/frontend/src/components/modifier-hint-badge.tsx`**: Zero-layout-shift absolute overlay badge (`<ModifierHintBadge label={hint} />`) placed inside `relative` icon buttons (`SidebarToggle`, `HistoryNav`, `SurfaceToggleGroup`, `PaneSegment`, `QuakeLauncher`, `SettingsGearButton`, `LayoutChip`, sidebar Settings button) and inside `+ New ▾` (showing `T·D·N` or the effective subset of enabled chords when `cmd`/`shifted` matches).
- **`app/frontend/src/components/desktop-shell/shell-hosts-context.tsx`**: Drive `holdHints` from `useModifierHoldTier()` (`heldTier === "cmd"` on darwin, `heldTier === "alt"` on Win/Linux) so Host squares share the exact 320 ms delay and fire in unison with the rest of the chrome.

## Affected Memory

- `hexokit/ui/top-bar`: (modify) Document single `+ New ▾` Triad button, `<Tip kbd>` coverage on `HistoryNav`/`SurfaceToggleGroup`/`PaneSegment`/rename, and modifier-hold keycap overlays.
- `hexokit/ui/keyboard-and-palette`: (modify) Document `⌘1–9` shell host claims, `⌥⌘1–4` surface toggles on macOS, retirement of `⌘B`/`⇧⌘B` fork chords, direct `⌘N` → `WorkspaceLauncherOverlay`, and the 320 ms tier-aware modifier-hold key hints.
- `hexokit/ui/dialogs-and-state`: (modify) Document direct `create-server` / `⌘N` opening `WorkspaceLauncherOverlay` on desktop.
- `hexokit/desktop-shell`: (modify) Update macOS Hosts switcher accelerators from `⌥⌘1–9` to `⌘1–9` and unified 320 ms `⌘` hold hints.

## Impact

- **Desktop Shell**: `app/desktop/src/menu.ts` (macOS Hosts menu accelerators).
- **Frontend Core**: `lib/keybindings.ts`, `lib/shell-strip.ts`, `lib/new-split.ts`, `lib/modifier-hints.ts` (new), `hooks/use-modifier-hints.tsx` (new), `hooks/use-global-palette-actions.ts`.
- **Frontend UI**: `components/modifier-hint-badge.tsx` (new), `components/new-split-button.tsx`, `components/pane-segment.tsx`, `components/top-bar.tsx`, `components/minimal-terminal.tsx`, `components/quake-launcher.tsx`, `components/layout-chip.tsx`, `components/desktop-shell/shell-hosts-context.tsx`, `components/workspace-launcher-overlay.tsx`, `app.tsx`.
- **Tests & Demos**: Unit tests (`keybindings.test.ts`, `shell-strip.test.ts`, `new-split.test.ts`, `new-split-button.test.tsx`, `modifier-hints.test.ts`, `titlebar-strip.test.tsx`, `workspace-launcher-overlay.test.tsx`, `use-global-palette-actions.test.tsx`, `settings-shortcuts-panel.test.tsx`, `app.test.tsx`), e2e specs, and desktop shell verification.

## Open Questions

None — all 6 design decisions were explicitly settled in conversation.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Swap macOS Hosts to `⌘1–9` and macOS Surfaces to `⌥⌘1–4`, keeping Win/Linux `Alt+1–9` Hosts and `⇧Ctrl+1–4` Surfaces | Discussed — user explicitly requested `Cmd 1/2/3/4` for Hosts and `Alt+Cmd` for Surfaces; Win/Linux keeps its collision-free defaults | S:95 R:90 A:95 D:95 |
| 2 | Certain | Remove `fork-window` (`⌘B`) and `fork-window-worktree` (`⇧⌘B`) from `DEFAULT_BINDINGS` while retaining palette/flyout Fork actions | Discussed — user explicitly chose to remove the Fork shortcut family because `⌘T`/`⌘D` own Fork | S:95 R:95 A:95 D:95 |
| 3 | Certain | Replace `[ + Tab \| ▾ ]` with a single `+ New ▾` Triad button (Option C) and route `Workspaces & repos…`, Host `+ Workspace`, and desktop `⌘N` tap directly to `WorkspaceLauncherOverlay` | Discussed — user explicitly selected Option C and direct `WorkspaceLauncherOverlay` on click and `⌘N` tap | S:95 R:90 A:95 D:95 |
| 4 | Certain | Add missing `<Tip kbd={...}>` chords on `PaneSegment`, `SurfaceToggleGroup`, `HistoryNav`, tab rename, and `+ New ▾` | Discussed — user explicitly approved adding registered chords to `<Tip>` | S:95 R:95 A:95 D:95 |
| 5 | Confident | Use a 320 ms delay for the tier-aware modifier-hold keycap hints across both Host Squares and toolbar controls, cancelling on any non-modifier keypress, blur, or open modal/launcher | Discussed — user requested >200 ms hold hints modeled on Host Squares; 320 ms avoids accidental flashes on everyday `⌘C`/`⌘V`/`⌘Tab` while remaining responsive on deliberate pause | S:85 R:95 A:90 D:85 |
| 6 | Confident | Display the enabled creation-triad completion keys (`T·D·N`, or the enabled subset) inside `+ New ▾` during modifier hold with zero layout shift | Discussed — user suggested showing `n` / `Cmd n` on `+ New`; showing the triad keys (`T·D·N`) fits the fixed button width and teaches all three launchers at once | S:80 R:95 A:85 D:80 |

6 assumptions (4 certain, 2 confident, 0 tentative, 0 unresolved).
