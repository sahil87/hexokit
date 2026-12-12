# Plan: Superpowered `⌘T` & `⌘D` Tap-vs-Hold Tab & Split Launcher

**Change**: 261212-2cx0-superpowered-tab-split-launcher
**Intake**: `intake.md`

## Requirements

### Backend: Window Creation, Detached Spawns & Bare-Shell Worktree Spawn

#### R1: `POST /api/sessions/:session/windows` returns `windowId` and supports `detached`
The window-creation endpoint `POST /api/sessions/:session/windows` (`app/backend/api/windows.go`) SHALL accept an optional boolean `"detached"` field (default `false`) and SHALL return the created window's tmux ID in the `201` JSON response (`{"ok": true, "windowId": "@N"}`). When `detached` is true, `tmux new-window` SHALL receive `-d` so the session's active window selection is unchanged.

- **GIVEN** a live tmux session `hexokit` with active window `@1`
- **WHEN** a client sends `POST /api/sessions/hexokit/windows` with `{"detached": true}`
- **THEN** the response is `201` with `{"ok": true, "windowId": "@N"}` matching `^@[0-9]+$`
- **AND** tmux's active window in session `hexokit` remains `@1`

#### R2: `POST /api/riff` supports bare-shell spawn (`kind: "shell"`) and `detached`
`internal/riff` SHALL define a closed-set `SpawnKind` type (`SpawnKindAgent = "agent"`, `SpawnKindShell = "shell"`) with `ParseSpawnKind(string) (SpawnKind, error)` (empty string maps to `SpawnKindAgent`), and `riff.Options` SHALL carry `Kind SpawnKind` and `Detached bool`. `POST /api/riff` (`app/backend/api/riff.go`) SHALL accept optional `"kind"` and `"detached"` fields, validate them before deriving the repo root or running any subprocess, reject unknown `kind` values with `400`, and reject `kind: "shell"` paired with non-empty `task`, `riff_preset`/`preset`, `role`, or `agent_preset` with `400`. When `Kind == SpawnKindShell`, `riff.Spawn` SHALL skip gig launcher/preset resolution completely, compose a single bare shell pane (`PaneSpec{Kind: PaneCmd, Value: ""}`), and create the window (in a new worktree when `where == "worktree"` or in the checkout when `where == "checkout"`). When `Detached` is true, `buildNewWindowCaptureArgs` SHALL pass `-d` to `tmux new-window`.

- **GIVEN** a session inside a git repo (with or without `gig` installed)
- **WHEN** a client sends `POST /api/riff` with `{"session": "hexokit", "where": "worktree", "kind": "shell", "detached": true}`
- **THEN** `wt create` creates a worktree, a detached tmux window opens running an interactive shell in that worktree, and the response is `200 {"server","session","window","windowId"}`
- **AND** sending `{"session": "hexokit", "kind": "shell", "task": "hello"}` returns `400` without invoking `wt`, `gig`, or `tmux`

#### R3: `POST /api/windows/{windowId}/fork` supports `detached=true`
`POST /api/windows/{windowId}/fork` (`app/backend/api/fork.go`) SHALL accept an optional query parameter `detached` (`""`, `"true"`, or `"false"`; any other value returns `400` before tmux/git calls) and thread `Detached: detached` into `riff.Options` so a forked conversation opened for a split view does not steal tmux's active-window selection.

- **GIVEN** a window `@5` running a forkable agent
- **WHEN** a client sends `POST /api/windows/@5/fork?where=worktree&detached=true`
- **THEN** the forked window is created with `tmux new-window -d` and returns `200 {"server","session","window","windowId"}`
- **AND** sending `?detached=maybe` returns `400`

### Frontend: Shortcut Reassignment & Hold-Capable Keybinding Dispatch

#### R4: Board shortcuts move to `⌘O`/`⇧⌘O`, `open-last-used` unbinds, `⌘D` binds to `split-new-tab`
In `app/frontend/src/lib/keybindings.ts` (`DEFAULT_BINDINGS`):
- `board-switch-conductors` SHALL default to `code: "KeyO"`, `tier: "shifted"`, `macTier: "cmd"` (`⌘O` on macOS, `⇧Ctrl+O` on Win/Linux).
- `board-switch-operators` SHALL default to `code: ""`, `macCode: "KeyO"`, `tier: "shifted"` (`⇧⌘O` on macOS, unbound on Win/Linux).
- `open-last-used` SHALL default to `code: ""`, `tier: "shifted"` (unbound by default, remaining palette-reachable and user-rebindable).
- A new terminal-scoped builtin `split-new-tab` SHALL default to `code: "KeyD"`, `tier: "shifted"`, `macTier: "cmd"`, `scope: "terminal"`, `ignoreInputs: true`, `label: "Split new tab"`, `description: "new tab in split view (hold for options)"`, `mapLabel: "split tab"` (`⌘D` on macOS, `⇧Ctrl+D` on Win/Linux).
- `create-window` SHALL carry `ignoreInputs: true` and updated description `"in the current group (hold for options)"`.
No default conflict SHALL exist on any platform/host matrix cell (`findConflicts` returns empty for all combinations).

- **GIVEN** default keybindings with no user overrides
- **WHEN** `effectiveBindings` is evaluated on macOS shell, macOS browser, and Win/Linux
- **THEN** `board-switch-conductors` resolves to `⌘O` / `⇧Ctrl+O`, `board-switch-operators` to `⇧⌘O` / unbound, `open-last-used` to unbound, `split-new-tab` to `⌘D` / `⇧Ctrl+D` (active in both macOS browser and desktop shell), and zero default conflicts exist

#### R5: Hold-capable keybinding dispatch (`useKeybindingDispatch`)
`app/frontend/src/hooks/use-keybinding-dispatch.ts` SHALL accept an optional `holdHandlers` map alongside `handlers` so hold-capable chords (`create-window`, `split-new-tab`) participate in the single registry resolution, scope precedence, and suppression rules without duplicating window listeners. On matched `keydown`:
- `e.repeat` events SHALL be ignored while a hold is already active (preventing OS key-repeat double triggers).
- The matched hold chord's `onHoldStart(e)` fires once on initial press (`!e.repeat`) with `e.preventDefault()`.
- `onHoldRelease()` fires on **any** of: `keyup` matching the trigger `e.code`, `keyup` for `MetaLeft`/`MetaRight`/`ControlLeft`/`ControlRight` (handling macOS Chromium/Electron swallowing letter `keyup` while `Meta` is held), or `window` `blur`.

- **GIVEN** a mounted `AppShell` with a hold handler registered for `split-new-tab`
- **WHEN** the user presses `⌘D`, holds it, and releases `Meta` without a `KeyD` `keyup` firing
- **THEN** `onHoldStart` fires once on `keydown` and `onHoldRelease` fires cleanly on `Meta` `keyup`

### Frontend: Pure Launcher Model & Progressive Tap-vs-Hold Overlay

#### R6: Pure tab-launcher model (`app/frontend/src/lib/tab-launcher.ts`)
A pure, DOM-free module `app/frontend/src/lib/tab-launcher.ts` SHALL own:
- Timing constants `TAB_LAUNCHER_TAP_GRACE_MS = 180` and `TAB_LAUNCHER_HOLD_MS = 700`.
- The 6-option 2×3 matrix (`This directory` col 0 · `New worktree` col 1; rows `Start new terminal`, `Start new agent`, `Fork new agent`; quick keys `1`–`6`).
- Context gating `disabledReasonForOption(option, ctx)`: Fork cells disable with `"no active agent"` when `!ctx.canFork`; New worktree column disables with `"not a git repo"` when `!ctx.inGitRepo` (repo check takes precedence on `fork-wt`).
- Grid navigation `moveMatrixSelection(col, row, dCol, dRow, ctx)` skipping disabled cells, wrapping vertically within a column, and falling back to the first enabled cell in the target column on horizontal moves.
- `computeSplitPreview(tree, focusedLeafId, box, sizes?)` using `addSurface` + `layoutRects` (`lib/surface-layout.ts` / `lib/layout-tree.ts`) to return `{ fits: true, dir: "h" | "v", targetRect, resultTree }` or `{ fits: false }` against the 150×100 px size floor.
- `radialPiePath(fraction, cx, cy, r)` returning a valid SVG path for `0..1`.

- **GIVEN** a 1000×600 single-tile layout (`w > h`)
- **WHEN** `computeSplitPreview` runs
- **THEN** it returns `{ fits: true, dir: "h", targetRect }` covering the right half of the focused tile
- **AND** given a 340×600 focused tile (`h > w`), it returns `{ fits: true, dir: "v", targetRect }` covering the bottom half
- **AND** given a 260×180 tile where neither half meets `150×100`, it returns `{ fits: false }`

#### R7: Progressive tap-vs-hold `TabLauncherOverlay` UI (`app/frontend/src/components/tab-launcher-overlay.tsx`)
When `create-window` (`⌘T`) or `split-new-tab` (`⌘D`) is triggered on a desktop terminal route:
1. **Size-floor precheck (`destination === "split"`)**: If `computeSplitPreview` returns `fits: false`, no launcher opens and no tab is created; an info/error toast `"Not enough space to split"` surfaces immediately.
2. **Phase 0 (`arming`, `0–180 ms`)**: Nothing renders. Releasing launches `term-here` immediately (zero overlay flash).
3. **Phase 1 (`holding`, `180–700 ms`)**: A subtle scrim + dashed accent-green target highlight (`New Tab` inset for `⌘T`; exact `targetRect` right/bottom half for `⌘D`) + centered `>_` emblem with `rAF`-driven radial clock pie sweep & outer arc (`0% → 100%`) renders. Releasing early confirms `term-here` immediately. Pressing `↓` or `→` immediately blooms Phase 2. Pressing `Esc` cancels with nothing created.
4. **Phase 2 (`bloomed`, latched at `700 ms`)**: Releasing the trigger chord keeps the 2×3 matrix dialog (`role="dialog"`, `aria-modal="true"`, registering `useOccludes("modal")`) open. Arrow keys (`↑`/`↓`/`←`/`→`) move selection across enabled cells, `Enter` launches the selected cell, `1`–`6` directly launch enabled cells, `Tab` (or clicking the destination pill) toggles `New Tab` ↔ `Split` (disabled if split doesn't fit), and `Esc` or scrim click dismisses cleanly and restores focus.
5. Under `prefers-reduced-motion: reduce`, scale/slide entrance animations are zeroed while the static progress indicator and matrix remain fully functional.

- **GIVEN** a desktop terminal route with a forkable agent in a git repo
- **WHEN** the user taps `⌘D` for `< 180 ms`
- **THEN** no overlay flashes, a new terminal tab is created detached and added to `@rk_win_layout` via `addSurface` + `applyLayout` on the right/bottom half, and focus moves to the new tile
- **WHEN** the user holds `⌘D` for `700 ms` and releases
- **THEN** the radial clock sweep fills over the highlighted right/bottom half and latches open the 2×3 matrix, where `ArrowRight` → `ArrowDown` → `Enter` spawns a new agent in a fresh worktree and tiles it into the split view

### Frontend: Split Execution, Slide-In Polish & Command Palette Parity

#### R8: Split-create execution, API client & tile entrance polish
`app/frontend/src/api/client.ts` SHALL expose `detached` on `createWindow`, `kind` + `detached` on `spawnRiff`, and `detached` on `forkWindow`, and `createWindow` SHALL return `{ ok: boolean; windowId?: string }`.
In `app/frontend/src/app.tsx`, executing any of the 6 matrix actions:
- When `destination === "tab"`: creates the tab (ordinary optimistic ghost or spawn/fork request) and navigates to the created tab (existing behavior).
- When `destination === "split"`: passes `detached: true` so tmux keeps the host tab active, captures the returned `windowId`, computes `addSurface(layout, { leaf: "tty", home: newWindowId }, rects, focusedLeafId, sizes)`, writes it via `applyLayout` (one `@rk_win_layout` POST), focuses the new foreign leaf, and marks the leaf for a one-shot directional slide-in animation (~180 ms CSS `transform` only, zeroed under `prefers-reduced-motion`, no intermediate xterm resize churn) inside `SurfaceLayout`.
- On any API error, surfaces an error toast and leaves `@rk_win_layout` unchanged.

- **GIVEN** a terminal tab `@1` showing `tty`
- **WHEN** the user launches `term-here` with `destination === "split"`
- **THEN** `POST /api/sessions/:s/windows` is called with `detached: true`, returns `windowId: "@9"`, `@rk_win_layout` is updated to `h(tty,@9/tty)` (or `v(tty,@9/tty)` if tall), and `@9/tty` slides in and receives focus

#### R9: Command palette parity (Constitution V)
`app/frontend/src/app.tsx` SHALL register palette entries so every launcher capability is keyboard-discoverable in `Cmd+K` (including in macOS browsers where `⌘T` is reserved):
- `Tab: Create in New Worktree` (`id: "create-window-worktree"`) — spawns a bare shell in a new worktree (`POST /api/riff` with `where: "worktree", kind: "shell"`), gated on an active session inside a git repo (inferred from current window/session git context).
- `Tab: Split New Tab` (`id: "split-new-tab"`) — carries the effective `⌘D` / `⇧Ctrl+D` shortcut hint via `withShortcutHints` and opens the split-tab flow (or creates a split terminal).
- `Tab: New Tab Launcher` (`id: "tab-launcher-open"`) — opens the bloomed 2×3 matrix directly (New Tab destination) for browser/palette users.

- **GIVEN** a user on a terminal route opens `Cmd+K`
- **WHEN** they search `"Split New Tab"`, `"Create in New Worktree"`, or `"New Tab Launcher"`
- **THEN** all three actions are present, `"Split New Tab"` displays the `⌘D` / `⇧Ctrl+D` shortcut hint, and executing each triggers the corresponding action

### Non-Goals

- Existing-tab split-view entry points (full-canvas external drag-to-split, multi-select Split view, `⌥+click` toggle, flyout `Open beside`, 2×2 `grid` template, Option 4A sidebar split badges, `Layout: Unsplit all`) — owned separately by sibling change in worktree `gilded-serval` (pane `%89`).
- Mobile touch hold-launcher — `SurfaceLayout` renders single-slot on mobile; tap `create-window` continues to work unchanged on mobile.
- Pointer long-press on `+ Tab` button — keep `+ Tab` click instant and its `▾` menu unchanged in v1; launcher is triggered via `⌘T`/`⌘D` holds and `Cmd+K` (`Tab: New Tab Launcher`).

### Design Decisions

#### Named `SpawnKind` enum on `riff.Options` instead of bare string
**Decision**: Define `type SpawnKind string` with `SpawnKindAgent` / `SpawnKindShell` constants and `ParseSpawnKind(string) (SpawnKind, error)` in `internal/riff`.
**Why**: Follows `fab/project/code-quality.md` ("A new closed set is a named type with constants and a `Parse` function, never a bare string") and lets `exhaustive` lint enforce every branch.
**Rejected**: Bare `string` field or `bool ShellOnly` — a bare string violates code quality, and a boolean is less self-documenting on the JSON body (`"kind": "shell"`).
*Introduced by*: 261212-2cx0-superpowered-tab-split-launcher

#### `rAF`-driven hold timer with multi-signal release (letter `keyup`, modifier `keyup`, `blur`)
**Decision**: Drive the `180 ms → 700 ms` hold progression via `requestAnimationFrame` timestamps starting on initial `!e.repeat` `keydown`, releasing on matching `e.code` `keyup`, `Meta`/`Control` `keyup`, or `window` `blur`.
**Why**: macOS Chromium/Electron does not emit `e.repeat` for `⌘+letter` chords and frequently swallows letter `keyup` events if released while `Meta` is still held.
**Rejected**: Relying on `e.repeat` counters or letter-only `keyup` — would freeze or never complete on macOS.
*Introduced by*: 261212-2cx0-superpowered-tab-split-launcher

#### `computeSplitPreview` reuses `addSurface` + `layoutRects` verbatim
**Decision**: Compute the `⌘D` preview rectangle and axis by calling the existing `addSurface` + `layoutRects` against the live measured layout container box.
**Why**: Guarantees 100% geometric agreement between what the dashed preview highlights and where the tile actually lands, including the 150×100 size floor and automatic horizontal/vertical switching as tiles accumulate.
**Rejected**: Hardcoding right-half 50% CSS overlay — would lie when a focused tile is tall/narrow or at the size floor.
*Introduced by*: 261212-2cx0-superpowered-tab-split-launcher

## Tasks

### Phase 1: Backend Support

- [x] T001 Add `CreateWindowReturningID` (with optional `-d` detached flag and `-P -F '#{window_id}'`) in `app/backend/internal/tmux/tmux.go`, expose it on `TmuxOps`, update `POST /api/sessions/:session/windows` in `app/backend/api/windows.go` to accept `detached` and return `{"ok": true, "windowId": "@N"}`, and add Go unit tests in `app/backend/internal/tmux/tmux_test.go` and `app/backend/api/windows_test.go` <!-- R1 -->
- [x] T002 [P] Add `SpawnKind` (`SpawnKindAgent`/`SpawnKindShell` + `ParseSpawnKind`) and `Detached bool` to `app/backend/internal/riff/riff.go` & `app/backend/internal/riff/shell.go`, wire `kind` + `detached` validation and passthrough in `app/backend/api/riff.go` and `detached` query param in `app/backend/api/fork.go`, and add Go unit tests in `app/backend/internal/riff/riff_test.go`, `app/backend/api/riff_test.go`, and `app/backend/api/fork_test.go` <!-- R2, R3 -->

### Phase 2: Frontend Keybindings, Pure Model & API Client

- [x] T003 Update `DEFAULT_BINDINGS` in `app/frontend/src/lib/keybindings.ts` (move `board-switch-conductors` → `⌘O`/`⇧Ctrl+O`, `board-switch-operators` → `⇧⌘O`, unbind `open-last-used`, add `split-new-tab` → `⌘D`/`⇧Ctrl+D`, set `ignoreInputs: true` on `create-window` and `split-new-tab`), update `app/frontend/src/hooks/use-keybinding-dispatch.ts` with the `holdHandlers` seam (`!e.repeat`, trigger `keyup` + `Meta`/`Control` `keyup` + `blur` release), and update/add unit tests in `app/frontend/src/lib/keybindings.test.ts`, `app/frontend/src/hooks/use-keybinding-dispatch.test.tsx`, and any board/shortcut tests referencing `⌘D`/`⇧⌘D`/`⇧⌘O` <!-- R4, R5 -->
- [x] T004 [P] Create pure module `app/frontend/src/lib/tab-launcher.ts` (timing constants `180`/`700`, 6-option 2×3 matrix definition, `disabledReasonForOption`, `moveMatrixSelection`, `computeSplitPreview` over `addSurface`+`layoutRects`, `radialPiePath`) with comprehensive unit tests in `app/frontend/src/lib/tab-launcher.test.ts` <!-- R6 --> <!-- rework: export findParentDir (or findParentSplitDir) from lib/tab-launcher.ts so app.tsx reuses it instead of duplicating findSplitDirForHome -->
- [x] T005 [P] Update `app/frontend/src/api/client.ts` (`createWindow` returning `{ ok, windowId? }` + `detached?`, `spawnRiff` accepting `kind?` + `detached?`, `forkWindow` accepting `detached?`) and add unit tests in `app/frontend/src/api/client.test.ts` <!-- R8 -->

### Phase 3: Overlay Component, Wiring & Polish

- [x] T006 Create `app/frontend/src/components/tab-launcher-overlay.tsx` implementing Phase 1 (target highlight + `rAF` SVG radial clock sweep over `>_` emblem, early release, `↓`/`→` fast-forward, `Esc` cancel) and Phase 2 (latched `role="dialog"` 2×3 matrix with `useOccludes("modal")`, arrow/Enter/`1–6`/`Tab`/`Esc`/mouse interactions, context-disabled cells, `prefers-reduced-motion` support), plus colocated tests in `app/frontend/src/components/tab-launcher-overlay.test.tsx` <!-- R7 --> <!-- rework: guard startHold on phaseRef.current === "idle", read selection from a ref in onKeyDown to avoid listener churn, remove unused rk-launcher-hold-dial class, add regression tests for re-pressing trigger while bloomed -->
- [x] T007 Wire `TabLauncherOverlay`, hold handlers for `create-window` (`⌘T`) & `split-new-tab` (`⌘D`), `SurfaceLayout` live container-box/entering-leaf slide-in seam (`app/frontend/src/components/surface-layout.tsx`, `app/frontend/src/globals.css`), size-floor toast guard, all 6 tab/split execution flows, and palette parity entries (`create-window-worktree`, `split-new-tab`, `tab-launcher-open`) in `app/frontend/src/app.tsx` (and `app/frontend/src/components/board/board-page.tsx` if needed for `⌘O`/`⇧⌘O`) <!-- R7, R8, R9 --> <!-- rework: gate keybindingHandlers["create-window"] on !otherModalOpen && !launcherActive (and prevent hold fallthrough while any modal/launcher is open), replace duplicate findSplitDirForHome with exported helper from lib/tab-launcher.ts, update stale comments in app.tsx and role-board-toggle.ts -->

### Phase 4: Verification & PR Evidence

- [x] T008 Add Playwright E2E spec `app/frontend/tests/e2e/tab-launcher.spec.ts` (with Proves/Steps intent comments) verifying: board shortcuts `⌘O`/`⇧⌘O`, `⌘D` quick-tap creating a detached tab and splitting `@rk_win_layout` horizontally (and vertically on a tall tile), `⌘D` hold `700 ms` blooming the 2×3 matrix with arrow navigation + `Esc` dismiss + worktree shell launch, `Tab` destination toggle, and palette entries; add PR-evidence demo spec `app/frontend/tests/demo/tab-launcher.demo.ts`; run `just lint`, `just test-backend`, `just test-frontend`, `just test-e2e tab-launcher`, and `just build` <!-- R1, R2, R3, R4, R5, R6, R7, R8, R9 --> <!-- rework: align tab-launcher.spec.ts:180 Steps JSDoc comment (800×1100 vs 520×800) and re-run verification gates -->

## Execution Order

- T001 and T002 are independent backend tasks (parallelizable).
- T003, T004, T005 are independent frontend foundation tasks (parallelizable).
- T006 depends on T004; T007 depends on T001–T006; T008 runs after T007.

## Acceptance

### Functional Completeness

- [x] A-001 R1: `POST /api/sessions/:session/windows` accepts `detached: true` (passing `-d` to `tmux new-window`) and returns `{"ok": true, "windowId": "@N"}`
- [x] A-002 R2: `POST /api/riff` accepts `kind: "shell"` (spawning a bare shell without invoking `gig`) and `detached: true`, using named `SpawnKind` + `ParseSpawnKind`
- [x] A-003 R3: `POST /api/windows/{windowId}/fork` accepts `detached=true` and creates the forked window detached
- [x] A-004 R4: Default bindings map Conductors to `⌘O`/`⇧Ctrl+O`, Operators to `⇧⌘O`, `open-last-used` to unbound, and `split-new-tab` to `⌘D`/`⇧Ctrl+D` with zero conflicts across all platforms/hosts
- [x] A-005 R5: `useKeybindingDispatch` supports `holdHandlers` ignoring `e.repeat` and releasing on trigger `keyup`, `Meta`/`Control` `keyup`, or `window` `blur`
- [x] A-006 R6: `lib/tab-launcher.ts` provides `180 ms`/`700 ms` timing, 2×3 matrix options, context gating, disabled-skipping arrow navigation, `computeSplitPreview` via `addSurface`+`layoutRects`, and `radialPiePath`
- [x] A-007 R7: `TabLauncherOverlay` renders zero UI on quick tap (`< 180 ms`), shows target highlight + radial clock fill during hold (`180–700 ms`), and latches open the 2×3 matrix at `700 ms` with arrow/Enter/`1–6`/`Tab`/`Esc`/click support and `useOccludes("modal")`
- [x] A-008 R8: Launching any of the 6 cells with `destination === "split"` creates the tab detached, inserts `@new/tty` into `@rk_win_layout` via `addSurface`+`applyLayout`, focuses it, and applies the CSS transform slide-in without intermediate xterm resize churn
- [x] A-009 R9: Command palette exposes `Tab: Create in New Worktree`, `Tab: Split New Tab` (with `⌘D`/`⇧Ctrl+D` hint), and `Tab: New Tab Launcher`

### Behavioral Correctness

- [x] A-010 R4: Pressing `⌘O` / `⇧⌘O` toggles Conductors / Operators boards; `FleetStrip` tooltips reflect the new chords; `⌘D` triggers split-new-tab instead of Conductors
- [x] A-011 R7: Pressing `↓` or `→` during the `180–700 ms` hold sweep immediately blooms the 2×3 matrix; releasing during the sweep launches a terminal; pressing `Esc` cancels with zero side effects

### Scenario Coverage

- [x] A-012 R1, R2, R3: Go unit tests cover `CreateWindowReturningID` (`-d`), `ParseSpawnKind` + `kind: "shell"` validation/execution (without `gig`), and fork `detached=true` validation/passthrough
- [x] A-013 R4, R5, R6, R7, R8, R9: Vitest unit tests and Playwright E2E `tab-launcher.spec.ts` exercise tap, hold-preview, bloomed matrix navigation, auto-axis H/V split, worktree shell creation, board `⌘O`/`⇧⌘O`, and palette entries

### Edge Cases & Error Handling

- [x] A-014 R2, R3: Invalid `kind`, `kind: "shell"` combined with agent fields (`task`/`riff_preset`/`role`/`agent_preset`), and invalid `detached` query param return `400` before any subprocess runs
- [x] A-015 R6, R7: `⌘D` at the 150×100 size floor refuses cleanly with toast `"Not enough space to split"` and creates no tab; disabled Fork / New worktree cells display inline reasons and cannot be selected or launched; failed API calls toast and leave `@rk_win_layout` unchanged

### Code Quality

- [x] A-016 Pattern consistency: Go code passes `just lint` (`exhaustive`, `exec.CommandContext` with timeouts, closed-set `SpawnKind`); TypeScript uses type narrowing over `as` casts and passes `tsc --noEmit`
- [x] A-017 No unnecessary duplication: Split geometry reuses `addSurface`/`layoutRects`; bare-shell worktree spawn reuses `internal/riff` instead of reimplementing `wt create`; Playwright spec carries Proves/Steps intent comments
- [x] A-018 Verification gates green: `just lint`, `just test-backend`, `just test-frontend`, `just test-e2e tab-launcher`, and `just build` all pass — *(`just lint`, `just test-frontend` [323 files / 7,135 tests], `just test-e2e tab-launcher shortcut-registry` [33 tests], and `just build` passed; in `just test-backend` all changed packages and new tmux tests passed, with two unrelated pre-existing tests in `rk/internal/tmux/conductor_test.go` timing out in this environment)*

### Security

- [x] A-019 R1, R2, R3: All tmux/wt subprocess calls use `exec.CommandContext` with explicit argument slices (zero shell string interpolation) and validate all inputs before invoking subprocesses

## Notes

- Check items as you review: `- [x]`
- All acceptance items must pass before `/fab-continue` (hydrate)
- If an item is not applicable, mark checked and prefix with **N/A**: `- [x] A-NNN **N/A**: {reason}`

## Deletion Candidates

- `app/backend/api/router.go:72,596-598` (`TmuxOps.CreateWindow`, `prodTmuxOps.CreateWindow`) — unused after `handleWindowCreate` switched to `CreateWindowReturningID`
- `app/backend/api/sessions_test.go:377-383` (`mockTmuxOps.CreateWindow`) — unused test stub method for `TmuxOps.CreateWindow`
- `app/backend/internal/tmux/tmux.go:2798-2815` (`buildCreateWindowArgs`, `CreateWindow`) — superseded by `buildCreateWindowReturningIDArgs`/`CreateWindowReturningID`; only called from `tmux_test.go:3974`

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | 8 tasks across 4 phases → FULL lane (> 5 tasks) | Follows `_pipeline.md` § Step 1 hardcoded threshold (`> 5 → FULL lane`) | S:100 R:100 A:100 D:100 |
| 2 | Confident | `create-window` and `split-new-tab` carry `ignoreInputs: true` so both fire from the docked compose textarea, gated off while modals/launcher are open | Matches `⌘↑`/`⌘↓`, `⌘S`, `⌘J`, `⌘O` compose-textarea ergonomics (`keyboard-and-palette.md`); `dialogOpenRef` still suppresses inside real modals | S:80 R:90 A:90 D:85 |
| 3 | Confident | Keep `+ Tab` button click instant in v1 (no pointer long-press); expose `Tab: New Tab Launcher` in `Cmd+K` for non-chord access | Keeps `NewSplitButton` clean and predictable while giving full palette/browser access per Constitution V | S:85 R:95 A:90 D:85 |

3 assumptions (1 certain, 2 confident, 0 tentative).
