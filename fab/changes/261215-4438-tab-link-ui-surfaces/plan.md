# Plan: Expose Canonical Tab Links Across All Remaining UI Surfaces

**Change**: 261215-4438-tab-link-ui-surfaces
**Intake**: `intake.md`

## Requirements

### UI: Register & Navigation Copy Surfaces

#### R1: Sidebar `PANE` Panel `link` Register Row (Opt A)
`WindowPanel` in `app/frontend/src/components/sidebar/status-panel.tsx` SHALL receive `server` and render a copyable `link` register row immediately above `tmx` whenever `server` and `win.windowId` resolve a canonical tab URL via `useTabLinkContext()` + `buildCanonicalTabUrl()`. The row SHALL display the compact short address (`buildShortTabAddr`), copy the full canonical URL on click with copied-checkmark feedback and toast, and leave the `tmx %7` row intact immediately below it.

- **GIVEN** the sidebar `PANE` panel is expanded on workspace `hexokit`, window `@12` with active pane `%7` and canonical host `https://hk-loom2.tail1234.ts.net`
- **WHEN** the user views the `PANE` panel and clicks the `link` row
- **THEN** the `link` row appears above `tmx` showing `loom2/hexokit/@12`, copies `https://hk-loom2.tail1234.ts.net/hexokit/12`, shows copied feedback, and leaves `tmx %7` copying `%7`

#### R2: Board Pane Header Copy-Link Button & Palette Action
`BoardHeader` in `app/frontend/src/components/board/board-header.tsx` SHALL render a compact non-draggable `Copy tab link` icon button (`CopyLinkGlyph`) beside the Unpin button on every board (built-in Conductors, Operators, and pinned boards — even when `onUnpin` is absent). Clicking it MUST stop propagation (never dragging or stealing focus) and copy the entry's canonical URL (`{server: entry.server, windowId: entry.windowId}`) with toast feedback. `BoardPage` SHALL register `Board: Copy Focused Tab Link` in `boardRouteActions` copying the focused entry's canonical URL.

- **GIVEN** the user views `/board/operators` or a pinned board with focused entry `{server: "hexokit", windowId: "@0"}`
- **WHEN** the user clicks the board header `Copy tab link` button or invokes `Board: Copy Focused Tab Link` from `⌘K`
- **THEN** `https://hk-loom2.tail1234.ts.net/hexokit/0` is copied to the clipboard and a toast confirms the copy without unpinning or starting a drag

#### R3: Split-View Tile Header Copy-Link Verb
`SurfaceLayout` in `app/frontend/src/components/surface-layout.tsx` SHALL render a compact `Copy tab link` verb button (`VERB_BUTTON_CLASS`, `CopyLinkGlyph`, `data-no-tile-drag`) in each desktop tile header when `leafCount > 1` or on a foreign leaf (`leafHome !== undefined && leafHome !== windowId`). Clicking it SHALL copy the canonical URL of that tile's owning window (`tileWindowIdOf(leafId)` on `server`) with copied-checkmark feedback and toast. When `leafCount === 1` on the home tab, the tile header SHALL NOT render the button (avoiding duplication with the top bar).

- **GIVEN** a desktop split layout with home tab `@12` and foreign tile `@19/tty` on workspace `hexokit`
- **WHEN** the user clicks `Copy tab link` on the `@19/tty` tile header
- **THEN** `https://hk-loom2.tail1234.ts.net/hexokit/19` is copied to the clipboard (not `@12`), while a single-tile home layout omits the tile-header button

#### R4: Desktop Status Bar Short-Address `link` Chip
`StatusBar` in `app/frontend/src/components/status-bar.tsx` SHALL replace the bare `tmx %7` segment in the left window cluster (`prio: 3`, yielding when `PANE` is expanded) with a clickable `link` chip displaying the short address (`loom2/hexokit/@12` or `hexokit/@12`). Its tooltip SHALL include the canonical URL (and `pane %N` when `paneId` exists); clicking it (or its folded overflow menu row) SHALL copy the canonical tab URL with `copied ✓` feedback.

- **GIVEN** the desktop `PANE` panel is collapsed and the user is on workspace `hexokit`, window `@12`, pane `%7`
- **WHEN** the user clicks the status bar's `link` chip (or its folded overflow menu item at narrow width)
- **THEN** the chip displays `loom2/hexokit/@12`, its tooltip shows the canonical URL and `%7`, and clicking copies `https://hk-loom2.tail1234.ts.net/hexokit/12`

### UI: Compose Strip Agent-Referencing

#### R5: Drag Sidebar Row into Compose Strip
`ComposeStrip` in `app/frontend/src/components/compose-strip.tsx` SHALL accept HTML5 drops carrying `WINDOW_DRAG_MIME` from sidebar `WindowRow` drags, displaying a visual drop highlight on drag-over. On drop, it SHALL parse the `application/json` payload (`{server, windowId, keys?}`), build canonical URL(s) via `buildCanonicalTabUrl()`, and insert them at the textarea caret via `insertTextAtCaret` with clean whitespace padding. Multi-tab drags (`keys` array of `"server:@N"`) SHALL insert all dragged tabs' canonical URLs separated by spaces (or newlines when ≥2).

- **GIVEN** the Compose Strip is open on tab `@12` and the user drags sidebar row `backend-api` (`hexokit`, `@19`) onto Compose
- **WHEN** the user drops the row on the Compose Strip
- **THEN** `https://hk-loom2.tail1234.ts.net/hexokit/19` is inserted at the caret with clean spacing and the textarea stays focused

#### R6: Compose Strip Inline `Insert tab…` / `@tab` Mention Picker
`ComposeStrip` SHALL include a compact `Insert tab link` toolbar button (`CopyLinkGlyph`) and a caret-based `@tab` trigger (at start of input or after whitespace, with optional trailing filter query e.g. `@tab back`) that open a `ComposeTabPicker` popover listing live tabs across `sessionsByServer`. The picker MUST support fuzzy substring filtering (by tab name, workspace, group, or `@N`), keyboard navigation (`ArrowUp`/`ArrowDown`/`Enter`/`Tab` to insert, `Escape` to close without closing Compose), mouse/touch click selection, and `useOccludes` registration so Electron native web-tile guests hide while open. Selecting an entry SHALL replace the `@tab…` trigger (if triggered by typing) or insert at caret with the tab's canonical URL and restore focus to the textarea.

- **GIVEN** the user types `Check @tab back` in the Compose Strip (or clicks `Insert tab link`)
- **WHEN** the user presses `Enter` (or clicks) on `backend-api (hexokit/@19)`
- **THEN** `@tab back` is replaced with `https://hk-loom2.tail1234.ts.net/hexokit/19 ` at the caret and the popover closes without losing textarea focus

### UI: Batch, Contextual & Label Polish

#### R7: Multi-Select Sidebar `Copy links` & Palette Action
`SelectionIndicator` in `app/frontend/src/components/sidebar/index.tsx` SHALL render a compact `Copy links` button when `count >= 2` (beside `◫ Split`), copying one canonical URL per line for all selected `"server:@N"` tabs and toasting `Copied N tab links`. `App` SHALL also register `Selection: Copy Tab Links` in the `Selection:` palette actions group for any `count >= 1`.

- **GIVEN** the user multi-selects `hexokit:@12` and `hexokit:@19` in the sidebar
- **WHEN** the user clicks `Copy links` in `SelectionIndicator` or runs `Selection: Copy Tab Links` from `⌘K`
- **THEN** both canonical URLs are copied newline-separated and a toast reports `Copied 2 tab links`

#### R8: Hover Copy on Workspace Overview Tiles & Watched Workers Rows
`SessionTiles` (`app/frontend/src/components/session-tiles/session-tiles.tsx`) SHALL render a subtle hover-revealed `Copy tab link` icon button on each non-ghost window preview tile header (`stopPropagation` so clicking copies the canonical URL without navigating). `WatchedTable` (`app/frontend/src/components/watched-table.tsx`) SHALL render a subtle hover-revealed `Copy tab link` icon button on each live `worker` row when `server` is available, copying that worker's canonical URL without navigating.

- **GIVEN** the user hovers a preview tile on `/hexokit` or a live worker row in the Watched table
- **WHEN** the user clicks its `Copy tab link` button
- **THEN** the canonical URL for that tab is copied with toast feedback and the current route does not navigate

#### R9: Palette Label Polish & Design Study Index
`buildTabLinkActions` in `app/frontend/src/lib/palette/tab-link.ts` SHALL label the canonical copy action `Tab: Copy Tab Link` (replacing `Tab: Copy Canonical Link`, preserving action ID `tab-copy-canonical-link` and keeping `Tab: Copy Short Address`). The companion design study `docs/wiki/tab-identity-ui-surfaces-studies.html` SHALL be indexed in `docs/specs/index.md`.

- **GIVEN** the user opens `⌘K` on a terminal route
- **WHEN** the user searches for `Copy Tab Link`
- **THEN** `Tab: Copy Tab Link` appears with the canonical URL as its description and copies it on select

### Design Decisions

#### Opt A `link` register row in `PANE` panel above `tmx`
**Decision**: Add a dedicated `link` row above `tmx %7` in `status-panel.tsx` rather than overloading `tmx`.
**Why**: Gives exact 1:1 parity with `row-flyout-card.tsx` while preserving one-click `%7` copy on `tmx` for local tmux workflows.
**Rejected**: Combining `loom2/hexokit/@12 · %7` into one `tmx` row with Shift-click modifier (hidden affordance and cramped at 220px).
*Introduced by*: 261215-4438-tab-link-ui-surfaces

#### Reuse `WINDOW_DRAG_MIME` for Drag-to-Compose
**Decision**: Accept the existing `WINDOW_DRAG_MIME` + `application/json` sidebar drag payload directly on `ComposeStrip`.
**Why**: Sidebar `WindowRow` already sets `WINDOW_DRAG_MIME` and `{server, windowId, keys?}` with `effectAllowed = "copyMove"`; accepting it in Compose requires zero new chrome and supports single and multi-tab drags out of the box.
**Rejected**: Adding a second drag handle or custom drag protocol.
*Introduced by*: 261215-4438-tab-link-ui-surfaces

## Tasks

### Phase 1: Pure Helpers & Palette Label Polish

- [x] T001 [P] Update `Tab: Copy Canonical Link` → `Tab: Copy Tab Link` and add pure helper `buildBoardCopyLinkAction` / `buildSelectionCopyLinksAction` (or `formatTabLinksForCopy`) in `app/frontend/src/lib/palette/tab-link.ts` + update `app/frontend/src/lib/palette/tab-link.test.ts` <!-- R9 -->
- [x] T002 [P] Create pure helper + component `app/frontend/src/components/compose-tab-picker.tsx` and `app/frontend/src/components/compose-tab-picker.test.tsx` (caret `@tab` query parser, fuzzy tab filter across `sessionsByServer`, keyboard-navigable popover with `useOccludes`) <!-- R6 -->

### Phase 2: Core UI Surfaces

- [x] T003 [P] Add `server` prop and Opt A `link` copyable register row above `tmx` in `app/frontend/src/components/sidebar/status-panel.tsx`, pass `server` from `app/frontend/src/components/sidebar/index.tsx`, and add unit tests in `app/frontend/src/components/sidebar/status-panel.test.tsx` <!-- R1 -->
- [x] T004 [P] Add non-draggable `Copy tab link` icon button to `app/frontend/src/components/board/board-header.tsx`, register `Board: Copy Focused Tab Link` in `app/frontend/src/components/board/board-page.tsx`, and add unit tests in `app/frontend/src/components/board/board-header.test.tsx` / `board-page` tests <!-- R2 -->
- [x] T005 [P] Add `Copy tab link` verb button to desktop split/foreign tile headers (`leafCount > 1` or foreign leaf) in `app/frontend/src/components/surface-layout.tsx` and add unit tests in `app/frontend/src/components/surface-layout.test.tsx` <!-- R3 -->
- [x] T006 [P] Replace desktop `StatusBar` `tmx` segment with clickable `link` short-address chip (plus overflow menu copy row) in `app/frontend/src/components/status-bar.tsx` (and `app/frontend/src/lib/status-bar-fold.ts` if fold ID updates), and update `app/frontend/src/components/status-bar.test.tsx` <!-- R4 -->

### Phase 3: Compose Strip, Multi-Select & Contextual Surfaces

- [x] T007 Wire `WINDOW_DRAG_MIME` drop zone (single & multi-tab) and `ComposeTabPicker` (`Insert tab link` toolbar button + `@tab` caret trigger) into `app/frontend/src/components/compose-strip.tsx`, and add unit tests in `app/frontend/src/components/compose-strip.test.tsx` <!-- R5 -->
- [x] T008 [P] Add `Copy links` button to `SelectionIndicator` in `app/frontend/src/components/sidebar/index.tsx` and `Selection: Copy Tab Links` palette action in `app/frontend/src/app.tsx`, with unit tests <!-- R7 -->
- [x] T009 [P] Add hover-revealed `Copy tab link` buttons to `app/frontend/src/components/session-tiles/session-tiles.tsx` and `app/frontend/src/components/watched-table.tsx`, with unit tests <!-- R8 -->

### Phase 4: Integration, E2E, Demo Evidence & Study Index

- [x] T010 Index `docs/wiki/tab-identity-ui-surfaces-studies.html` in `docs/specs/index.md` and update `app/frontend/tests/e2e/canonical-tab-links.spec.ts` (with Proves/Steps JSDoc comments) plus `app/frontend/tests/demo/tab-link-ui-surfaces.demo.ts` for Before/After desktop & mobile PR evidence <!-- R9 -->

## Acceptance

### Functional Completeness

- [x] A-001 R1: Sidebar `PANE` panel displays the `link` register row above `tmx`, copies canonical URL with toast/checkmark feedback, and leaves `tmx %7` intact
- [x] A-002 R2: `BoardHeader` displays a non-draggable `Copy tab link` button on Conductors, Operators, and pinned boards, and `Board: Copy Focused Tab Link` is registered in `⌘K`
- [x] A-003 R3: Split-view tile headers render `Copy tab link` when `leafCount > 1` or on foreign leaves, copying the tile's owning window canonical URL, and omit it at `leafCount === 1` on the home tab
- [x] A-004 R4: Desktop `StatusBar` replaces bare `tmx %7` with the clickable short-address `link` chip copying canonical URL (and mirrors it in the folded overflow menu)
- [x] A-005 R5: Dragging a sidebar tab (or multi-selection) onto `ComposeStrip` highlights the drop zone and inserts canonical URL(s) at the caret
- [x] A-006 R6: `ComposeStrip` `Insert tab link` button and `@tab` caret trigger open `ComposeTabPicker` with fuzzy filtering, keyboard navigation, `useOccludes` registration, and caret insertion
- [x] A-007 R7: `SelectionIndicator` (`count >= 2`) renders `Copy links` and `⌘K` registers `Selection: Copy Tab Links` (`count >= 1`), copying one canonical URL per line
- [x] A-008 R8: Workspace Overview preview tiles (`/$server`) and live `WatchedTable` worker rows expose hover-revealed `Copy tab link` buttons that copy without navigating
- [x] A-009 R9: `⌘K` labels the canonical copy action `Tab: Copy Tab Link`, and `docs/wiki/tab-identity-ui-surfaces-studies.html` is indexed in `docs/specs/index.md`

### Behavioral Correctness

- [x] A-010 R1: All new copy surfaces emit `canonicalUrl` (when present) via `useTabLinkContext()` + `buildCanonicalTabUrl()`, falling back to `window.location.origin` when `local-only`
- [x] A-011 R6: Pressing `Escape` inside `ComposeTabPicker` closes only the picker and preserves Compose Strip focus and draft text

### Scenario Coverage

- [x] A-012 R1: Vitest unit tests cover every touched component and helper, and `npx tsc --noEmit` + `just test-frontend` pass cleanly
- [x] A-013 R5: Playwright e2e tests (`canonical-tab-links.spec.ts`) verify PANE panel `link` row, board header copy, split tile copy, status bar chip, drag-to-compose, `@tab` picker, multi-select copy, and overview/watched hover copy across desktop and mobile viewports

### Edge Cases & Error Handling

- [x] A-014 R5: Dropping a non-tab payload (plain text or unrelated drag MIME) on `ComposeStrip` does not intercept native browser text drop behavior
- [x] A-015 R6: Typing `@tab` inside an email/word (e.g., `foo@tab`) does not falsely trigger `ComposeTabPicker`

### Code Quality

- [x] A-016 Pattern consistency: New code follows surrounding component patterns, uses `CopyLinkGlyph` / `useTabLinkContext` / `buildCanonicalTabUrl` / `copyToClipboard` without duplicating URL logic, and uses type narrowing over `as` casts
- [x] A-017 Test intent comments: Every added or modified Playwright `test()` carries a Proves + Steps JSDoc block per Constitution § Test Intent Comments
- [x] A-018 PR evidence: Before/After web demo recordings (desktop + mobile) are generated via `just demo tab-link-ui-surfaces --before` on the throwaway rig

## Notes

- Check items as you review: `- [x]`
- All acceptance items must pass before `/fab-continue` (hydrate)

## Deletion Candidates

- `app/frontend/src/components/status-bar.tsx` (`tmx` server-less fallback branch) — once every `StatusBar` caller and unit test supplies `server`, the fallback `tmx` rendering inside `case "link"` can be retired cleanly.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Use `tab link` / `link` terminology everywhere and rename `Tab: Copy Canonical Link` → `Tab: Copy Tab Link` | User explicitly settled terminology and Question 4 | S:95 R:95 A:95 D:95 |
| 2 | Certain | Sidebar `PANE` panel uses Opt A (`link` row above `tmx %7`) | User selected Opt A (Question 2) | S:95 R:95 A:95 D:95 |
| 3 | Certain | Desktop `StatusBar` replaces bare `tmx %7` with clickable short-address `link` chip | User confirmed Question 3 | S:95 R:95 A:90 D:90 |
| 4 | Certain | Include both Drag-to-Compose and inline `@tab` / `Insert tab…` picker in this single change | User confirmed Question 1 | S:90 R:85 A:90 D:90 |
| 5 | Confident | Keep `tab-copy-canonical-link` palette action ID stable while changing display label to `Tab: Copy Tab Link` | Avoids breaking any user keybindings keyed on the action ID | S:90 R:95 A:90 D:90 |

5 assumptions (4 certain, 1 confident, 0 tentative).
