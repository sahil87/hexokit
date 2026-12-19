# Intake: Cmd+N Filter Auto-Focus & Sidebar Workspace Tree Keep-Open

**Change**: 261219-7th6-cmd-n-focus-sidebar-keep-open
**Created**: 2026-12-19

## Origin

Conversational session starting from `/fab-discuss` with two UI interaction issues raised by the user:

> [Screenshot of Cmd+N `New Workspace & Containers` modal with a red circle around the `/ Filter repos, paste git URL (https/git@), or type ~/path…` input]
> On the Cmd+N window, the input box must be focused - so the user can get there and directly start typing.

User confirmed all three design recommendations for Cmd+N:
1. Retire bare `1–9` quick-launch (Option A: pure search-first like `⌘K` Command Palette — remove `[1]`–`[9]` row keycaps and `1-9 quick` footer hint).
2. Single `Esc` on an empty filter dismisses the modal immediately (on non-empty filter, clears text while keeping focus in the filter input).
3. Replace the leading `<kbd>/</kbd>` keycap beside the filter input with a subtle search/prompt icon (`›`) and drop `/ filter` from the footer (retaining `/` only as a fallback shortcut to refocus the filter input if focus moved to a non-input control like a button or rail tab).

Second issue raised by the user before implementation began:

> Another issue - on the left tree - when I go to a tab from a workspace - the older workspace tree auto closes. It shouldn't

## Why

1. **Cmd+N (`WorkspaceLauncherOverlay`) friction**: In `261217-fqei-cmd-n-hop-launcher-v2`, `WorkspaceLauncherOverlay` deliberately focused `dialogRef` instead of `filterInputRef` on bloom so bare `1–9` keys could launch rows without colliding with typing digits. In practice, users opening `⌘N` expect `⌘K`-style search-first behavior — seeing a prominent filter bar at the top and starting to type a repo name, `~/path`, or git URL immediately without pressing `/` first. Pressing `/` before typing breaks muscle memory, and pressing `Esc` twice on an empty filter (blur, then dismiss) adds unnecessary friction.
2. **Sidebar workspace tree auto-collapse bug**: In `app/frontend/src/components/sidebar/index.tsx`, `readServerOpen(server)` falls back to `server === defaultOpenServer` (where `defaultOpenServer = currentServer ?? storedServer`) whenever `serverSectionsOpen[server]` is `undefined` and `localStorage["hexokit-panel-sessions-{server}"]` is unset (`null`). When a user has multiple workspaces visible (`showWorkspaceHeaders === true`), workspace A is open only through that fallback. Expanding workspace B and clicking a tab in B changes `currentServer` from A to B, flipping `readServerOpen("A")` from `true` to `false` and collapsing workspace A automatically — an unwanted accordion effect that destroys the user's open tree state.

## What Changes

### 1. Cmd+N Workspace Launcher — Auto-Focus Filter & Search-First Contract

In `app/frontend/src/components/workspace-launcher-overlay.tsx`:

- **Auto-focus `filterInputRef` on bloom**:
  - Replace the `dialogRef.current?.focus()`-only bloom effect with a focus effect that focuses `filterInputRef.current` whenever `phase === "bloomed"`, `activeDrawer === null`, and `hopData.status !== "missing"`.
  - Include `hopData.status` and `activeDrawer` in the focus management so that on the very first `⌘N` bloom after page load (when initial `hopData.status` starts as `"missing"` and transitions to `"ready"` or `"unconfigured"` once `getHopRepos()` resolves), `filterInputRef` receives focus as soon as the filter input mounts.
  - When `hopData.status === "missing"` (no filter bar rendered), continue focusing `dialogRef.current`.
  - Keep focus on `filterInputRef.current` when clicking the `Clear` button or closing an active header drawer via `Esc` (falling back to `dialogRef.current` when `hopData.status === "missing"`).
- **Retire bare `1–9` quick-launch & keycap badges**:
  - Remove the capture-phase `Digit1..Digit9` / `1–9` quick-launch branch in `onKeyDown`.
  - Remove the numbered `[1]`–`[9]` `<kbd>` keycap badges (`quickKey`) rendered on container and repo rows.
  - Existing keyboard navigation while typing/focused remains intact: `↑`/`↓` moves row selection, `←`/`→` switches rail groups when `filter === ""` (and moves caret when `filter !== ""`), `Tab` cycles `Shell` / `Agent` boot mode, `Enter` launches/clones/registers the selected item, and `⇧Enter` jumps to an already-open workspace.
- **Single-`Esc` dismiss on empty filter**:
  - When `Escape` is pressed inside `filterInputRef` (or anywhere in the bloomed dialog with no active drawer or rm confirmation):
    - If `filter` is non-empty: clear `filter` (`setFilter("")`, `setSelectedIdx(0)`) and keep focus on `filterInputRef`.
    - If `filter` is empty: call `dismiss()` immediately (remove the intermediate blur-to-dialog step).
- **Search-first input chrome & footer**:
  - Replace the leading `<kbd>/</kbd>` box next to the Smart Filter `<input>` with a subtle non-kbd prompt/search glyph (e.g. `<span aria-hidden="true" className="text-xs text-text-secondary">›</span>`).
  - Keep `/` in `onKeyDown` when `!inTextInput && activeDrawer === null && hopData.status !== "missing"` as a quiet fallback to refocus `filterInputRef` if focus moved to a button or rail tab, while typing `/` inside the focused input inserts `/` naturally (supporting `/path` Smart Filter queries).
  - Update the footer hint to remove `1–9 quick` and `/ filter`:
    `↑↓ pick · ←→ groups · Enter create · ⇧Enter jump` and `Tab boot mode · Esc dismiss`.

### 2. Sidebar — Keep Visited Workspace Trees Open on Navigation

In `app/frontend/src/components/sidebar/index.tsx`:

- Add a `useEffect` that latches `defaultOpenServer` as open whenever `showWorkspaceHeaders` is `true` and `defaultOpenServer` has no explicit preference yet (`serverSectionsOpen[defaultOpenServer] === undefined` and `localStorage.getItem("hexokit-panel-sessions-" + defaultOpenServer)` is `null`):
  - Persist `localStorage.setItem("hexokit-panel-sessions-" + defaultOpenServer, "true")` (in `try/catch`).
  - Commit a pure state update `setServerSectionsOpen((prev) => prev[defaultOpenServer] !== undefined ? prev : { ...prev, [defaultOpenServer]: true })`.
- **Invariants preserved**:
  - Never overwrite an explicit `"false"` (user-collapsed) preference.
  - Never write during single-workspace `current`-only scope (`showWorkspaceHeaders === false`), preserving the existing rule that force-open in `current` scope does not mutate per-server collapse keys.
  - React 19 StrictMode safe: `localStorage` check + write occur outside the state updater; on StrictMode's second effect pass, `stored === "true"` causes an early return while the pure state updater from pass 1 already commits `true`.
  - Clicking an already-open workspace's header still collapses it on the first click (`toggleServerSection` sets `"false"` in `localStorage` and `false` in `serverSectionsOpen`).

### 3. Tests & Evidence

- **Unit tests**:
  - Update `app/frontend/src/components/workspace-launcher-overlay.test.tsx`: assert `filterInput` is auto-focused on bloom (including first-open transition from initial `"missing"` → `"ready"`), typing filters immediately without pressing `/`, `1–9` digits type into the filter instead of launching items, no `[1]`–`[9]` keycap badges appear, first `Esc` clears non-empty filter while keeping focus, `Esc` on empty filter dismisses immediately, and `Clear` / drawer `Esc` restore focus to `filterInput`.
  - Add unit tests in `app/frontend/src/components/sidebar/index.test.tsx`: in multi-workspace view (`All` scope), starting on workspace `primary` (no pre-existing `hexokit-panel-sessions-primary` key), expanding `alpha` and navigating to a tab in `alpha` (`rerender` with `currentServer: "alpha"`) keeps `primary` expanded (`aria-expanded="true"`), persists `"true"` without clobbering any explicit `"false"` key, and still collapses `primary` on a single header click.
- **E2E tests**:
  - Update `app/frontend/tests/e2e/workspace-launcher.spec.ts` (and its Proves/Steps intent comment) to verify auto-focused filter input on bloom, immediate typing/URL paste without `/`, single-`Esc` dismiss on empty filter, and `Tab` + `Enter` launch.
  - Add an e2e test (with Proves/Steps intent comment) in `app/frontend/tests/e2e/` verifying that switching to a tab in another workspace in the left tree keeps the previous workspace tree open.
- **PR Evidence**:
  - Add/run a `just demo` web recording covering both desktop and mobile viewports (or desktop + mobile verification per Constitution § PR Evidence).

## Affected Memory

- `hexokit/ui/dialogs-and-state`: (modify) Update `WorkspaceLauncherOverlay` focus/keyboard documentation and Design Decision to reflect search-first filter auto-focus, retired `1–9` quick-launch, single-`Esc` dismiss, and prompt icon replacing `<kbd>/</kbd>`.
- `hexokit/ui/sidebar`: (modify) Update Default collapse + persistence documentation to note that when `showWorkspaceHeaders` is true, an untouched `defaultOpenServer` latches open (`serverSectionsOpen` + `localStorage`) so navigating to a tab in another workspace does not auto-collapse the previous workspace tree.

## Impact

- `app/frontend/src/components/workspace-launcher-overlay.tsx`
- `app/frontend/src/components/workspace-launcher-overlay.test.tsx`
- `app/frontend/src/components/sidebar/index.tsx`
- `app/frontend/src/components/sidebar/index.test.tsx`
- `app/frontend/tests/e2e/workspace-launcher.spec.ts`
- `app/frontend/tests/e2e/` (sidebar workspace keep-open e2e spec)
- `docs/memory/hexokit/ui/dialogs-and-state.md`
- `docs/memory/hexokit/ui/sidebar.md`

## Open Questions

None — all design decisions were settled in conversation before intake creation.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Auto-focus `filterInputRef` on Cmd+N bloom (including after initial `hopData` resolves from `"missing"` → `"ready"`/`"unconfigured"`), falling back to `dialogRef` only when `hopData.status === "missing"` | Explicitly requested by user and confirmed in conversation | S:95 R:95 A:95 D:95 |
| 2 | Certain | Retire bare `1–9` quick-launch and `[1]`–`[9]` row keycaps uniformly across `WorkspaceLauncherOverlay` (Option A) | Discussed — user explicitly approved Option A over modifier or empty-filter `1–9` | S:95 R:90 A:95 D:95 |
| 3 | Certain | Single `Esc` dismisses on empty filter; `Esc` on non-empty filter clears text while keeping focus in `filterInputRef` | Discussed — user explicitly approved single-`Esc` dismiss recommendation | S:95 R:95 A:95 D:95 |
| 4 | Certain | Replace leading `<kbd>/</kbd>` badge with `›` prompt glyph and remove `/ filter` and `1–9 quick` from footer; keep `/` only as a non-input fallback to refocus the filter | Discussed — user explicitly approved removing the misleading `/` badge and footer hint | S:90 R:95 A:95 D:90 |
| 5 | Confident | Latch untouched `defaultOpenServer` as open in both `serverSectionsOpen` and `localStorage` only when `showWorkspaceHeaders === true` and no stored value exists (`null`), never overwriting `"false"` | Fixes the cross-workspace auto-collapse bug both in-session and across reloads while strictly preserving `current`-scope force-open non-mutation and explicit user collapses | S:85 R:90 A:90 D:85 |

5 assumptions (4 certain, 1 confident, 0 tentative, 0 unresolved).
