# Plan: Workspace Header Opens Overview

**Change**: 261203-z6wa-workspace-header-opens-overview
**Intake**: `intake.md`

## Requirements

### Sidebar: GROUPS-pane workspace header

#### R1: The header is split into a chevron and a name button
The `ServerGroup` header SHALL render two buttons inside the unchanged container: a chevron button that toggles collapse/expand (`onToggleOpen`, `aria-expanded`, accessible name `Collapse {server} groups` / `Expand {server} groups`, no preset suffix) and a name button (`flex-1`) wrapping the server name, agent-preset marker and shield/external glyphs, with accessible name `Open {server} overview` plus `, agent preset: {preset}` when set. The container's tint, hover-tint swap, `data-*`, `aria-current`, card reference and coarse rail SHALL be unchanged, so hover/focus on either button opens the server card and a rail tap neither navigates nor toggles. The chevron button SHALL have a hit-area floor wider than the glyph. At rest the header SHALL look the same as before on fine pointers.

- **GIVEN** ALL scope with two workspaces
- **WHEN** the user clicks workspace B's chevron
- **THEN** B's group list collapses/expands and no navigation happens

#### R2: The name button opens that workspace's overview
Clicking (or Enter/Space on) the name button SHALL navigate to `/$server` for that workspace with a history push, through one shared `openServerOverview(name)` callback that the WORKSPACES tile's current-server branch also uses. When already on that workspace's overview (it is the current server and no window is open) it SHALL NOT navigate. On mobile it SHALL also close the drawer. The callback SHALL have a stable identity (reading the current route through refs) so the `ServerGroup` memo contract holds. Another workspace's name opens that workspace's overview, not its last tab.

- **GIVEN** a tab of workspace A is open
- **WHEN** the user clicks A's header name
- **THEN** the URL becomes `/A` (push) and Back returns to the tab

- **GIVEN** ALL scope, on workspace A
- **WHEN** the user clicks B's header name
- **THEN** the URL becomes `/B` (the overview, not B's resumed tab) and B's saved fold key (`hexokit-panel-sessions-{B}`) is not written
- **AND** once B is current, its group follows the existing current-workspace default (open unless the user folded it) — the same as reaching B any other way

- **GIVEN** the user is on `/A`
- **WHEN** they click A's header name
- **THEN** no navigation occurs (on mobile the drawer still closes)

#### R3: No dead chevron on CUR scope
When the group is force-open (`currentOnly`), the chevron SHALL render as an `aria-hidden` invisible spacer of the same width instead of a button, so there is no control whose click does nothing and the name column does not shift between CUR and ALL.

- **GIVEN** CUR scope
- **WHEN** the sidebar renders the current workspace's header
- **THEN** there is no `Collapse/Expand {server} groups` button and the name button is present

### Palette

#### R4: Palette parity for opening any workspace's overview
The command palette SHALL offer `Workspace: Overview {name}` for every workspace (ids `overview-server-{name}`) on every route where the GROUPS headers render — registered in the layout-level global palette group (`hooks/use-global-palette-actions.ts`), not AppShell's route list, so the board route has it too — navigating to `/$server` (push), a no-op when already on that overview.

- **GIVEN** the palette is open on workspace A's tab, or on a board
- **WHEN** the user picks `Workspace: Overview B`
- **THEN** the URL becomes `/B`

#### R5: Palette parity for folding a workspace's groups
The command palette SHALL offer `Workspace: Fold/Unfold {name} groups` (ids `fold-server-{name}`) for every workspace whose header shows a chevron in a sidebar the rendered page can host, and none on CUR scope with a resolved current workspace (its single group is force-open). Availability SHALL come from the rendered page, not route params (a not-found workspace or board URL still carries them): the mounted Shell publishes `sidebarChildren != null && !zenActive` to a subscribable `lib/sidebar-events` store and clears it on unmount, so the Host page, not-found pages, popouts and zen read `false`. Selecting it SHALL run the same fold toggle as the chevron, reached through a `lib/sidebar-events` module registry the Sidebar fills on mount; with the sidebar hidden it SHALL open the sidebar first and toggle after it mounts.

- **GIVEN** ALL scope
- **WHEN** the user picks `Workspace: Fold/Unfold B groups`
- **THEN** B's group list folds or unfolds exactly as the chevron would

- **GIVEN** CUR scope on workspace A, or the Host page, a not-found workspace or board URL, a popout, or zen on a tab
- **WHEN** the palette opens
- **THEN** no `Fold/Unfold` entry is listed

### Non-Goals

- A group overview page (new route — Constitution IV; the group card fills that role).
- Making the header a tree item or changing arrow-key navigation (the header stays a presentational wrapper).
- Changing the WORKSPACES tile's other-workspace resume behavior.

### Design Decisions

#### The workspace header's name opens the overview; the chevron folds
**Decision**: The GROUPS-pane workspace header has two targets, like the group row: the `▼` chevron collapses/expands, the name opens that workspace's `/$server` overview (any workspace, not only the current one). On CUR scope, where the group is force-open, the chevron is an inert spacer.
**Why**: The name is the most prominent text in the pane and reads as a link; as a whole-row toggle it was a dead click on the default CUR scope (force-open). One job per surface: WORKSPACES tiles switch and resume the last tab, GROUPS headers open the overview — the tabs to resume are listed right under the header.
**Rejected**: A group overview route (Constitution IV); a link on the GROUPS label / CUR chip (a second affordance); keeping the whole-row toggle (dead click on CUR).
*Introduced by*: 261203-z6wa-workspace-header-opens-overview

## Tasks

### Phase 2: Core Implementation

- [x] T001 In `app/frontend/src/components/sidebar/index.tsx`: add the ref-stable `openServerOverview(name)` callback in `Sidebar` and route `handleSwitchServer`'s current-server branch through it; add `collapsible` and `onOpenOverview` to `ServerGroupProps` and the render site (`collapsible={!currentOnly}`); split the header into the chevron button (or inert spacer when `!collapsible`) and the name button per R1–R3 <!-- R1 R2 R3 -->
- [x] T002 [P] Register `Workspace: Overview {name}` (ids `overview-server-{name}`) in the global palette group `app/frontend/src/hooks/use-global-palette-actions.ts` (not `app.tsx`, so the board route has it), navigating to `/$server` (push; no-op when already on that overview) <!-- R4 --> <!-- rework: the AppShell-only registration missed the board route -->
- [x] T006 Add the fold registry (`registerServerSectionToggler` / `toggleSidebarServerSection`) to `app/frontend/src/lib/sidebar-events.ts`, register `toggleServerSection` from the Sidebar, and list `Workspace: Fold/Unfold {name} groups` in the global palette group where a chevron exists; extend `hooks/use-global-palette-actions.test.tsx` (harness wrapped in `StandaloneSessionContextProvider` and `ZenProvider`) for overview + fold entries, board route (incl. the hidden-sidebar open-then-toggle path), CUR scope, Host page, zen; Shell publishes sidebar-host availability (`setSidebarHostAvailable` / `useSidebarHostAvailable`, tests in `shell.test.tsx`); e2e: no Fold/Unfold on the Host page or the two not-found pages, and a positive palette fold on a tab <!-- R4 R5 --> <!-- rework: gate fold entries on a mountable sidebar — Host and zen offered entries that could never toggle --> <!-- rework: route params survive on not-found pages; availability now comes from the mounted Shell -->
- [x] T007 Extract the CUR-scope rule into `isCurrentOnlyScope(scope, currentServer, servers)` in `app/frontend/src/hooks/use-sessions-scope.ts` (unit-tested) and call it from the sidebar's `currentOnly` and the palette's fold gating; add the board-with-closed-sidebar palette fold e2e <!-- R3 R5 --> <!-- rework: the rule was duplicated between the sidebar and the palette hook -->

### Phase 3: Integration & Edge Cases

- [x] T003 Update `app/frontend/src/components/sidebar/index.test.tsx`: re-point locators keyed on the single toggle (`getServerGroupHeader`, the "only button" test, the preset accessible-name test, the external-name test) and add cases: name click from a tab → `/$server` push; no-op when already on the overview; ALL-scope other workspace → its overview with `aria-expanded` unchanged; mobile drawer close; chevron still toggles without navigating; CUR scope renders no chevron button <!-- R1 R2 R3 -->
- [x] T004 Playwright e2e (Proves/Steps JSDoc): CUR-scope header name → `/$server` + Back; ALL-scope other workspace's name → its overview without writing its saved fold key, and chevron folds without navigating; mobile tap (touch-enabled context) closes the drawer; palette `Workspace: Overview {name}`. Fix any existing e2e locators that relied on the whole-row toggle (`row-flyout.spec.ts`, `multi-server-sidebar.spec.ts`, `popover-viewport-fit.spec.ts`) <!-- R1 R2 R3 R4 --> <!-- rework: assert the saved fold key, not post-navigation aria-expanded; run the mobile case with hasTouch + tap -->

### Phase 4: Polish

- [x] T005 Add a `just demo` spec under `app/frontend/tests/demo/` recording before/after on desktop + mobile: CUR-scope header name click (before: nothing; after: overview, drawer closes on mobile) and, on desktop, ALL-scope other-workspace header → overview plus chevron folding <!-- R1 R2 R3 -->

## Acceptance

### Functional Completeness

- [x] A-001 R1: The header renders a chevron button (collapse/expand, no preset suffix) and a name button (`Open {server} overview[, agent preset: …]`) wrapping the name, preset marker and glyphs
- [x] A-002 R2: Clicking a workspace header name navigates to that workspace's `/$server` with a push, via one shared callback also used by the WORKSPACES tile's current-server branch
- [x] A-003 R3: On CUR scope the current header has no chevron button, only a same-width invisible spacer
- [x] A-004 R4: The palette lists `Workspace: Overview {name}` for every workspace on every route with GROUPS headers (board included) and selecting it opens that overview

### Behavioral Correctness

- [x] A-005 R2: Another workspace's header name opens its overview, not its last tab, and does not write its saved fold key (its group then follows the current-workspace default)
- [x] A-006 R1: The chevron still collapses/expands (persisted key written) without navigating; the WORKSPACES tile's other-workspace resume path is unchanged

### Scenario Coverage

- [x] A-007 R2: Vitest covers name click from a tab, already-on-overview no-op, other workspace, mobile drawer close
- [x] A-008 R1: Vitest covers the chevron toggle and the CUR-scope absence of the chevron button
- [x] A-009 R2: Playwright covers header name → overview → Back, ALL-scope other workspace, mobile tap (touch-enabled context), and the palette entry
- [x] A-019 R5: The palette lists `Workspace: Fold/Unfold {name} groups` only where the rendered Shell can host the sidebar (none on CUR scope, the Host page, not-found pages, popouts or in zen) and selecting it folds/unfolds through the same toggle as the chevron
  - Playwright verified the command was absent on Host, a missing workspace, an unmatched board path and a tab in zen. It toggled the real chevron on a tab and opened a closed board sidebar before expanding the workspace. Shell tests cover the popout's empty sidebar slot.

### Edge Cases & Error Handling

- [x] A-010 R2: Already on the overview, a header name click pushes no history entry; on the board route a header name click opens that workspace's overview
- [x] A-011 R1: Hover/focus on either button opens the server card; the coarse rail tap opens the card without navigating or toggling
- [x] A-012 R2: `onOpenOverview`'s identity is stable across tab switches (no per-switch re-render of every `ServerGroup`)

### Code Quality

- [x] A-013 Pattern consistency: The split mirrors the group row's chevron/name structure and existing class idioms
- [x] A-014 No unnecessary duplication: The overview navigation lives in one callback; no copy in the header or palette beyond the route call
- [x] A-015 Type narrowing: No new `as` casts
- [x] A-016 Comment discipline: Comments state constraints, cite no change IDs
- [x] A-017 Test intent: Every new or changed Playwright `test()` carries a Proves/Steps JSDoc block
- [x] A-018 Keyboard-first: Both header actions are Tab-reachable with native Enter/Space, and every header action has a palette entry
  - In Chromium, Space folded the focused workspace, Tab moved focus to its name, and Enter opened its overview.

## Notes

- Check items as you review: `- [x]`
- All acceptance items must pass before `/fab-continue` (hydrate)
- If an item is not applicable, mark checked and prefix with **N/A**: `- [x] A-NNN **N/A**: {reason}`

## Deletion Candidates

- `app/frontend/src/components/shell/shell.tsx:241` — defining `sidebarVisible` as `sidebarOpen && sidebarHostable` would remove the repeated zen and sidebar-content checks from the desktop visibility calculation.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Confident | Add the `Workspace: Overview {name}` palette actions (intake #9 default) | Constitution V requires every UI-control action in the palette; the header name now opens any workspace's overview, which had no palette path | S:55 R:85 A:70 D:60 |
| 2 | Confident | The palette overview entry for the current workspace is listed too (no `(current)` suffix needed) and is a no-op only when already on that overview | Uniform list mirrors `Workspace: Switch to`; from a tab it is the same as `Go: Workspace`, which is harmless | S:50 R:90 A:70 D:60 |
| 3 | Confident | The chevron button keeps the glyph's `pl-2` inset with a ~22px fine / 36px coarse min-width, matching the group row chevron | Same reasoning as the session-row chevron's width floor; intake #14 left exact widths to apply | S:55 R:90 A:75 D:65 |
| 4 | Confident | Opening another workspace's overview from its header lets that group follow the current-workspace default (open unless folded) instead of freezing its pre-click state | Review cycle 1: the reviewer read "does not toggle" as "stays collapsed". Every other way of reaching a workspace (tile, palette, URL) applies the same default; special-casing this one navigation would make the sidebar disagree with itself. The click still never writes the saved fold key | S:60 R:85 A:75 D:60 |
| 5 | Confident | Fold/Unfold gets a palette entry in this change although the whole-row toggle never had one | Review cycle 1 flagged it under Constitution V; the chevron is the control being reshaped here, and the module registry makes it a small addition | S:65 R:85 A:80 D:70 |
| 6 | Confident | Sidebar availability is published by the mounted Shell into a module store (`useSyncExternalStore`) rather than derived in the palette hook | Review cycle 2: route params survive on not-found pages, and a second copy of the route/zen rules in the hook drifted from what actually renders. The Shell is the one place that knows whether it renders sidebar content; the store follows the existing `sidebar-events` registry pattern | S:65 R:85 A:80 D:70 |

6 assumptions (0 certain, 6 confident, 0 tentative).
