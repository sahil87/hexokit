# Plan: Workspace Overview Card and Current-Tile Navigation

**Change**: 261202-m1g3-workspace-overview-card-and-tile-nav
**Intake**: `intake.md`

## Requirements

### Shell: Workspace overview surface

#### R1: Overview renders as a floating card on desktop
On desktop (`!isMobile`), the `/$server` route (no `windowParam`) SHALL render its content wrapper in the floating-card family — `rounded-md border rk-card-border bg-bg-primary overflow-hidden` — regardless of `fixedWidth`. The fixedWidth 900px centered column (`maxWidth: 900`, `marginInline: auto`) SHALL remain gated on `fixedWidth` alone. Terminal routes (`windowParam` set) and the board route SHALL render exactly as before. Mobile SHALL render exactly as before (no card).

- **GIVEN** a desktop viewport with `fixedWidth` off
- **WHEN** the user is on `/$server`
- **THEN** the content wrapper carries `rounded-md border rk-card-border bg-bg-primary`
- **AND** a 6px gap of chrome ground separates the sidebar from the card

- **GIVEN** a desktop viewport
- **WHEN** the user is on `/$server/$window`
- **THEN** the content wrapper carries no card classes (unless `fixedWidth`, unchanged)

#### R2: Card boundary is legible in dark and light themes
The overview card's edge against the `bg-bg-chrome` ground MUST be clearly visible in both dark and light themes. Verification SHALL cover at least the default dark and default light themes plus one near-black dark and one tinted light palette. If any palette shows an illegible edge, it SHALL be reported as a shared card-family issue rather than fixed with an overview-only treatment.

- **GIVEN** the overview on desktop
- **WHEN** rendered under a dark theme and under a light theme
- **THEN** the card edge (border + `bg-bg-primary` vs `bg-bg-chrome`) is visibly distinct from the sidebar in each

### Sidebar: Workspace tile click

#### R3: The current workspace's tile opens its overview
Clicking (or keyboard-activating) the sidebar WORKSPACES tile whose name equals `currentServer` SHALL navigate to `/$server` for that workspace with a history push. When the user is already on that workspace's `/$server` (`currentWindowId === null`), the click SHALL NOT navigate (no duplicate history entry). Clicking a different workspace's tile SHALL keep today's `resolveServerLandingWindow` behavior unchanged. On the board route (`currentServer === null`) every tile keeps the resume path. On mobile, the current-tile click SHALL also close the sidebar drawer (the drawer covers the page, so the overview would otherwise stay hidden); a different workspace's tile leaves the drawer as today.

- **GIVEN** the user is on `/$server/$window` for workspace `A`
- **WHEN** they click workspace `A`'s sidebar tile
- **THEN** the URL becomes `/A` (push) and the Workspace Overview renders
- **AND** browser Back returns to the tab

- **GIVEN** the user is on `/A` (overview)
- **WHEN** they click workspace `A`'s tile
- **THEN** no navigation occurs

- **GIVEN** the user is on workspace `A`
- **WHEN** they click workspace `B`'s tile
- **THEN** the landing window resolves via `resolveServerLandingWindow` exactly as before

### Non-Goals

- Palette `Workspace: Switch to {name} (current)` — stays a no-op (intake Assumption #7 default); `Go: Workspace` remains the keyboard path.
- Host-page WORKSPACES tile — no current server on `/`, unchanged.
- Mobile overview card — mobile has no stage ground and mobile tiles are not cards.
- GROUPS-heading / CUR-chip link, un-hiding the top-bar Workspace crumb.

### Design Decisions

#### Current workspace tile opens the overview
**Decision**: In the sidebar, a click on the tile of the workspace you are already in navigates to its overview (`/$server`, push; no-op when already there); other tiles keep resume-last-tab.
**Why**: The resume rule exists for *leaving* a workspace; re-clicking your own workspace re-resolved to the tab you were on (a no-op), and the overview had no reliable pointer entry (the top-bar crumb hides below `md` and folds under width pressure).
**Rejected**: Linking the sidebar GROUPS heading / CUR chip (adds a second affordance); un-hiding the crumb (only helps wide-enough windows); a route-level redirect (deletes the overview — rejected in 260818-54lp).
*Introduced by*: 261202-m1g3-workspace-overview-card-and-tile-nav

#### The overview is a floating card on desktop
**Decision**: The `/$server` content wrapper always carries the floating-card classes on desktop, not only in `fixedWidth` mode.
**Why**: Under the flush stage the sidebar is a flat column of the chrome ground; its edge only reads against a floating card. The overview was the one Shell route whose content sat directly on the ground, so sidebar and page merged.
**Rejected**: A sidebar border/seam (breaks the flush-stage decision for every route); an overview-only background tint (a third surface outside the two-family vocabulary).
*Introduced by*: 261202-m1g3-workspace-overview-card-and-tile-nav

## Tasks

### Phase 2: Core Implementation

- [x] T001 [P] In `app/frontend/src/app.tsx` (~line 5966), gate the content wrapper's card classes on `fixedWidth || (!windowParam && !isMobile)`; keep the 900px style gated on `fixedWidth` only; update the `<main>` comment (~line 5950) to say the server route is always framed on desktop <!-- R1 -->
- [x] T002 [P] In `app/frontend/src/components/sidebar/index.tsx` `handleSwitchServer` (~line 301), add the current-server branch: `name === currentServer` → navigate to `/$server` (push) unless `currentWindowId === null` (already on the overview → no-op); other names fall through to the unchanged resolver path <!-- R3 -->

### Phase 3: Integration & Edge Cases

- [x] T003 Add vitest coverage in `app/frontend/src/components/sidebar/index.test.tsx`: current-tile click on a window route navigates to `{ to: "/$server", params: { server } }`; current-tile click with `currentWindowId: null` does not navigate; a different tile still navigates via the resolver path <!-- R3 -->
- [x] T004 Add Playwright e2e in `app/frontend/tests/e2e/server-panel-grid.spec.ts` (with Proves/Steps JSDoc): from a terminal route, clicking the current workspace tile lands on `/$server` with the `Workspace Overview` heading and Back returns to the tab; on desktop the overview wrapper is a card (`rk-card-border`) <!-- R1 R3 -->

### Phase 4: Polish

- [x] T005 Add `app/frontend/tests/demo/workspace-overview-card.demo.ts` for PR evidence (overview card + current-tile → overview), and capture before/after screenshots of the overview in dark and light themes (desktop + mobile), checking the card edge on default dark/light plus a near-black dark and a tinted light palette <!-- R2 -->

## Acceptance

### Functional Completeness

- [x] A-001 R1: On desktop `/$server`, the content wrapper carries `rounded-md border rk-card-border bg-bg-primary overflow-hidden` with `fixedWidth` off
- [x] A-002 R3: Clicking the current workspace's sidebar tile from a tab navigates to `/$server` (push)
- [x] A-003 R2: The card edge was checked and is clearly visible in dark and light themes (default dark, default light, a near-black dark, a tinted light)

### Behavioral Correctness

- [x] A-004 R1: Terminal routes, the board route, and mobile render the wrapper exactly as before; the fixedWidth 900px column is unchanged
- [x] A-005 R3: Clicking a different workspace's tile still resolves the landing window via `resolveServerLandingWindow`

### Scenario Coverage

- [x] A-006 R3: A vitest test covers current-tile → overview, the already-on-overview no-op, and the other-tile resolver path
- [x] A-007 R1: A Playwright test covers current-tile → overview → Back, and asserts the overview card on desktop

### Edge Cases & Error Handling

- [x] A-008 R3: Clicking the current tile while already on its overview pushes no history entry
- [x] A-015 R3: On mobile the current-tile click closes the drawer; another workspace's tile leaves it open
- [x] A-009 R1: The WATCHED footer zone and the overview scroll area are not clipped by the card's `overflow-hidden`

### Code Quality

- [x] A-010 Pattern consistency: New code follows the naming and structural patterns of the surrounding code
- [x] A-011 No unnecessary duplication: The card class string and navigation calls reuse existing patterns; no new utilities duplicate existing ones
- [x] A-012 Type narrowing: No new `as` casts
- [x] A-013 Comment discipline: Comments state constraints, not narration, and cite no change IDs
- [x] A-014 Test intent: Every new Playwright `test()` carries a Proves/Steps JSDoc block

## Notes

- Check items as you review: `- [x]`
- All acceptance items must pass before `/fab-continue` (hydrate)
- If an item is not applicable, mark checked and prefix with **N/A**: `- [x] A-NNN **N/A**: {reason}`

## Deletion Candidates

- None — this change adds new functionality without making existing code redundant (the old `fixedWidth`-only card gate is widened in place, and the switch-path resolver is still used for non-current tiles).

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Confident | Palette `(current)` entry left a no-op | Intake Assumption #7 default; `Go: Workspace` already covers keyboard reach | S:45 R:85 A:70 D:60 |
| 2 | Certain | Already-on-overview detection uses the existing `currentWindowId` prop (`windowParam ?? null`) | AppShell passes it straight from the route param, so `null` with a non-null `currentServer` means `/$server` | S:85 R:90 A:90 D:90 |
| 3 | Confident | E2E coverage extends `server-panel-grid.spec.ts` rather than adding a new spec | That spec already owns tile click-to-switch behavior and its setup sessions | S:60 R:90 A:80 D:70 |
| 4 | Confident | On mobile the current-tile click closes the drawer; other-workspace clicks keep the drawer as today | Found while recording evidence: the drawer covered the overview, so the click looked like a no-op on a phone. Window navigation already closes the drawer the same way (`setSidebarOpen(false)` in app.tsx); other-workspace switches are left alone (scope) | S:65 R:90 A:80 D:70 |

4 assumptions (1 certain, 3 confident, 0 tentative).
