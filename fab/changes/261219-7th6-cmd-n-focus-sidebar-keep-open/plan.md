# Plan: Cmd+N Filter Auto-Focus & Sidebar Workspace Tree Keep-Open

**Change**: 261219-7th6-cmd-n-focus-sidebar-keep-open
**Intake**: `intake.md`

## Requirements

### Cmd+N Workspace Launcher: Filter Auto-Focus & Search-First Keyboard Contract

#### R1: Auto-Focus Filter Input on Bloom
`WorkspaceLauncherOverlay` MUST auto-focus the Smart Filter `<input>` (`filterInputRef`) whenever the overlay is in the `bloomed` phase, no header drawer is open (`activeDrawer === null`), and `hopData.status !== "missing"`. This SHALL also trigger if `hopData.status` transitions from initial `"missing"` to `"ready"` or `"unconfigured"` while already `bloomed`. When `hopData.status === "missing"` (no filter bar rendered), focus SHALL fall back to `dialogRef`. Clicking `Clear` or dismissing an active header drawer via `Esc` SHALL return focus to `filterInputRef` when present.

- **GIVEN** `WorkspaceLauncherOverlay` opens via `⌘N` hold or direct `openBloomed()` with `hopData.status !== "missing"`
- **WHEN** the dialog enters the `bloomed` phase (including on first page load when `getHopRepos()` resolves after bloom)
- **THEN** `document.activeElement` is the filter `<input>` and typing immediately filters repos, enters a `~/path`, or pastes a git URL without pressing `/` first

#### R2: Search-First Keyboard Navigation & Retired Bare `1–9` Quick-Launch
`WorkspaceLauncherOverlay` MUST NOT intercept bare `1–9` digits (`Digit1`–`Digit9`) to launch items and MUST NOT render `[1]`–`[9]` row keycap badges or a `1–9 quick` footer hint. While the filter input is focused, `↑`/`↓` SHALL move row selection, `←`/`→` SHALL switch rail groups when `filter === ""` (and move the caret when `filter !== ""`), `Tab` SHALL cycle `Shell`/`Agent` boot mode, `Enter` SHALL execute the selected item (or Smart Filter URL/path action), and `⇧Enter` SHALL jump to an already-open workspace.

- **GIVEN** `WorkspaceLauncherOverlay` is bloomed with focus in the filter `<input>`
- **WHEN** the user types `2` or `fab`
- **THEN** the characters enter the filter input and filter the list instead of immediately launching row 2
- **AND** no numbered `[1]`–`[9]` keycap badges appear on container or repo rows

#### R3: Single-`Esc` Dismiss & Clean Search Prompt Chrome
Pressing `Escape` inside `WorkspaceLauncherOverlay` (with no active drawer and no pending `rm` confirmation) MUST clear the filter and keep focus in `filterInputRef` when `filter` is non-empty, and MUST call `dismiss()` immediately on a single `Escape` when `filter` is empty. The leading `<kbd>/</kbd>` keycap next to the filter input MUST be replaced with a subtle non-kbd prompt glyph (`›`), and `/ filter` MUST be removed from the footer hint (while `/` remains a quiet non-input fallback to refocus `filterInputRef` if focus moved to a button or rail tab).

- **GIVEN** `WorkspaceLauncherOverlay` is bloomed with focus in an empty filter `<input>`
- **WHEN** the user presses `Escape` once
- **THEN** the overlay dismisses immediately and restores previous focus
- **GIVEN** `WorkspaceLauncherOverlay` has non-empty text in the filter `<input>`
- **WHEN** the user presses `Escape` once
- **THEN** the filter clears to `""`, focus remains in the filter `<input>`, and pressing `Escape` a second time dismisses the overlay

### Sidebar: Workspace Tree Keep-Open on Cross-Workspace Navigation

#### R4: Latch Untouched Default-Open Workspace on Multi-Workspace Display
When `Sidebar` renders multiple workspace headers (`showWorkspaceHeaders === true`) and `defaultOpenServer` (`currentServer ?? storedServer`) has no explicit stored preference (`serverSectionsOpen[defaultOpenServer] === undefined` and `localStorage["hexokit-panel-sessions-" + defaultOpenServer]` is `null`), `Sidebar` MUST latch that workspace as open in `serverSectionsOpen` (React state only, without writing `localStorage`, preserving the contract that explicit chevron toggles own saved fold keys and workspace-header navigation never mutates `localStorage`). Navigating to a tab in another workspace MUST NOT auto-collapse the previously open workspace tree. Explicit `"false"` preferences MUST NEVER be overridden, single-workspace `current`-only scope (`showWorkspaceHeaders === false`) MUST do nothing, and React 19 StrictMode double-invocation MUST remain safe so a single click on the workspace header still collapses it.

- **GIVEN** the sidebar is in `All` (or multi-select) workspace scope (`showWorkspaceHeaders === true`) on workspace `A` with no stored `hexokit-panel-sessions-A` key
- **WHEN** the user expands workspace `B` and clicks a tab inside workspace `B` (changing `currentServer` to `B`)
- **THEN** workspace `A`'s tree remains expanded (`aria-expanded="true"`) without implicitly writing `hexokit-panel-sessions-A`
- **AND** clicking workspace `A`'s collapse header collapses it on the first click and persists `"false"`

### Design Decisions

#### Search-first filter auto-focus in `WorkspaceLauncherOverlay`
**Decision**: Auto-focus `filterInputRef` on `WorkspaceLauncherOverlay` bloom (including after initial `hopData` resolves from `"missing"` to `"ready"`/`"unconfigured"`), retire bare `1–9` quick-launch and `[1]`–`[9]` keycap badges, dismiss immediately on a single `Esc` when the filter is empty, and replace the leading `<kbd>/</kbd>` badge with a `›` prompt glyph.
**Why**: Users opening `⌘N` expect `⌘K`-style search-first typing immediately without pressing `/` first; retiring bare `1–9` avoids surprising launches when typing digits into a live text cursor, and single-`Esc` dismiss removes redundant two-step dismissal friction.
**Rejected**: Keeping `dialogRef` focus with `/` to search (slows the primary search/paste flow); keeping bare `1–9` when filter is empty (typing a digit-prefixed repo or path launches an item unexpectedly); `⌘1–9` quick-launch (collides with `⌘1–4` tile focus chords).
*Introduced by*: 261219-7th6-cmd-n-focus-sidebar-keep-open

#### Latch untouched `defaultOpenServer` open in multi-workspace sidebar trees
**Decision**: When `showWorkspaceHeaders === true` and `defaultOpenServer` has no stored preference (`serverSectionsOpen[s] === undefined` and `localStorage` is `null`), latch it as `true` in `serverSectionsOpen` (React state only, without writing `localStorage`) via a StrictMode-safe `useEffect`.
**Why**: Relying on the transient `server === defaultOpenServer` fallback caused the previously active workspace tree to auto-collapse the instant the user clicked a tab in another workspace; latching in React state keeps open trees stable across navigation while keeping `localStorage["hexokit-panel-sessions-{server}"]` owned solely by explicit chevron toggles (preserving `workspace-header-overview.spec.ts`'s contract that navigation never writes saved fold keys).
**Rejected**: Defaulting all workspaces to open (overwhelms multi-workspace sidebars); persisting `"true"` to `localStorage` on navigation (mutates saved fold keys on workspace-header name clicks).
*Introduced by*: 261219-7th6-cmd-n-focus-sidebar-keep-open

### Deprecated Requirements

#### Pure `1–9` quick-launch & two-step `Esc` blur in `WorkspaceLauncherOverlay`
**Reason**: Replaced by search-first filter auto-focus so users can type repo names, paths, or URLs immediately upon opening `⌘N` without pressing `/` first, and dismiss with a single `Esc` when the filter is empty.
**Migration**: Type to filter + `↑`/`↓` + `Enter` (`⇧Enter` to jump).

## Tasks

### Phase 1: Core Implementation

- [x] T001 [P] Update `app/frontend/src/components/workspace-launcher-overlay.tsx` to auto-focus `filterInputRef` on bloom (and on initial `hopData.status` mount), restore focus to `filterInputRef` on `Clear` and drawer `Esc`, retire bare `1–9` quick-launch and `[1]`–`[9]` keycaps, dismiss on single `Esc` when filter is empty, replace `<kbd>/</kbd>` with `›`, and update footer hints <!-- R1, R2, R3 -->
- [x] T002 [P] Update `app/frontend/src/components/sidebar/index.tsx` to latch untouched `defaultOpenServer` open in `serverSectionsOpen` and `localStorage` when `showWorkspaceHeaders === true` without overwriting `"false"` or mutating keys in `current` scope <!-- R4 -->

### Phase 2: Tests & Verification

- [x] T003 [P] Update `app/frontend/src/components/workspace-launcher-overlay.test.tsx` for auto-focus, retired `1–9`, single-`Esc` dismiss, and focus restoration, and add cross-workspace keep-open unit tests in `app/frontend/src/components/sidebar/index.test.tsx` <!-- R1, R2, R3, R4 -->
- [x] T004 Update `app/frontend/tests/e2e/workspace-launcher.spec.ts` (with updated Proves/Steps comments) for Cmd+N auto-focus and search-first flow, and add a cross-workspace keep-open e2e test (with Proves/Steps comments) in `app/frontend/tests/e2e/multi-server-sidebar.spec.ts` <!-- R1, R2, R3, R4 -->

## Acceptance

### Functional Completeness

- [x] A-001 R1: `WorkspaceLauncherOverlay` auto-focuses `filterInputRef` on bloom (including when initial `hopData.status` transitions from `"missing"` to `"ready"`/`"unconfigured"`), falls back to `dialogRef` only when `hopData.status === "missing"`, and returns focus to `filterInputRef` after `Clear` or closing a drawer with `Esc`
- [x] A-002 R2: `WorkspaceLauncherOverlay` accepts digits and text directly in the filter input without triggering `1–9` launches, renders no `[1]`–`[9]` keycaps or `1–9 quick` footer hint, and preserves `↑↓`, empty-filter `←→`, `Tab`, `Enter`, and `⇧Enter`
- [x] A-003 R3: Pressing `Esc` once clears a non-empty filter while keeping input focus, pressing `Esc` on an empty filter dismisses immediately, the leading `<kbd>/</kbd>` badge is replaced with `›`, and `/ filter` is removed from the footer
- [x] A-004 R4: In multi-workspace sidebar view (`showWorkspaceHeaders === true`), navigating from workspace `A` to a tab in workspace `B` keeps workspace `A` expanded both in-session and after reload, without clobbering explicit `"false"` folds or writing keys in `current`-only scope

### Behavioral Correctness

- [x] A-005 R4: Clicking workspace `A`'s header after it has been latched open collapses it on the first click under React 19 StrictMode and persists `"false"`

### Removal Verification

- [x] A-006 R2: No `Digit1..Digit9` quick-launch handler or `[1]`–`[9]` row `quickKey` badge remains in `app/frontend/src/components/workspace-launcher-overlay.tsx`

### Scenario Coverage

- [x] A-007 R1, R2, R3: Unit tests in `workspace-launcher-overlay.test.tsx` and Playwright e2e in `workspace-launcher.spec.ts` pass and verify auto-focus, immediate typing/URL clone, single-`Esc` dismiss, and retired `1–9`
- [x] A-008 R4: Unit tests in `sidebar/index.test.tsx` and Playwright e2e in `multi-server-sidebar.spec.ts` pass and verify cross-workspace navigation keeps the older workspace tree open

### Edge Cases & Error Handling

- [x] A-009 R1: When `hopData.status === "missing"`, the filter bar is absent and `dialogRef` receives focus without errors; when a header drawer (`scan`/`add`) opens on bloom, focus is not stolen from the drawer
- [x] A-010 R4: Explicit `localStorage["hexokit-panel-sessions-{server}"] = "false"` is preserved across renders in both `current` and `all` scopes

### Code Quality

- [x] A-011 Pattern consistency: Changes follow surrounding React/TypeScript conventions, StrictMode-pure state updates, and Constitution Test Intent Comments (Proves/Steps JSDoc on e2e tests)
- [x] A-012 No unnecessary duplication: Reuses existing `filterInputRef`, `readServerOpen`, `toggleServerSection`, and Playwright test helpers
- [x] A-013 Verification gates pass: `cd app/frontend && npx tsc --noEmit`, `just test-frontend`, affected `just test-e2e` specs, and `just build`

## Notes

- Check items as you review: `- [x]`
- All acceptance items must pass before `/fab-continue` (hydrate)

## Deletion Candidates

None — this change updates existing behavior and retires the planned `1–9` quick-launch branch without making other existing code redundant.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Retire `1–9` quick-launch uniformly across `WorkspaceLauncherOverlay` including when `hopData.status === "missing"` | Keeps the launcher's keyboard contract consistent across all hop states; user confirmed Option A | S:95 R:90 A:95 D:95 |
| 2 | Confident | When `openBloomed({ openDrawer: "scan" | "add" })` opens directly into a header drawer, skip focusing `filterInputRef` so the drawer remains usable | Avoids stealing focus from drawer inputs when opened via `Hop: Scan Repos…` palette entry | S:85 R:95 A:95 D:90 |

2 assumptions (1 certain, 1 confident, 0 tentative).
