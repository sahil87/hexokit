# Plan: Sidebar Fleet Strip, Groups & Tabs Header, and Conductors Board Autofit

**Change**: 261211-nf2c-sidebar-fleet-strip-and-autofit
**Intake**: `intake.md`

## Requirements

### Boards: Per-Board Default Autofit (`conductors`)

#### R1: Default Autofit ON for `conductors` and Sticky Off Persistence
`BUILTIN_BOARDS` in `app/frontend/src/lib/builtin-boards.ts` MUST declare `defaultAutofit: true` for `conductors` and `defaultAutofit: false` for `operators`, with an exported `defaultBoardAutofit(board: string): boolean` helper that matches built-in names case-insensitively and returns `false` for all other boards. `useBoardAutofit(board)` in `app/frontend/src/hooks/use-board-autofit.ts` MUST normalize built-in board storage keys to their canonical lowercase name (`hexokit:board-autofit:conductors`), default to `defaultBoardAutofit(board)` when no key is stored (`null`), read `"on"` as `true`, `"off"` as `false`, and any malformed non-null value as `false`. When writing, `useBoardAutofit` MUST remove the key (`localStorage.removeItem`) when the new boolean equals `defaultBoardAutofit(board)` and store `"on"` or `"off"` when it differs from `defaultBoardAutofit(board)`.

- **GIVEN** `localStorage` has no `hexokit:board-autofit:conductors` entry
- **WHEN** `useBoardAutofit("conductors")` (or `"Conductors"`) is called
- **THEN** `autofit` is `true` and no `localStorage` key is written on read
- **AND** when `toggleAutofit()` is called once, `autofit` becomes `false` and `localStorage.getItem("hexokit:board-autofit:conductors")` is `"off"`, which persists as `false` across a fresh hook mount
- **AND** for `operators` or any pinned board (`"main"`), `autofit` defaults to `false`, toggling on writes `"on"`, and toggling off removes the key

### Sidebar: `Groups & Tabs` Tree Header

#### R2: Rename Sidebar Tree Header `TypedLabel` to `Groups & Tabs`
The sidebar tree header in `app/frontend/src/components/sidebar/index.tsx` MUST render `<TypedLabel text="Groups & Tabs" className="font-bold uppercase tracking-wide" />` while preserving `<nav ref={navRef} aria-label="Groups" ...>` on the outer navigation landmark.

- **GIVEN** the sidebar renders on any server or board route
- **WHEN** the user inspects the tree header above the workspace groups
- **THEN** the `TypedLabel` displays `Groups & Tabs` while the `<nav>` landmark keeps `aria-label="Groups"`

### Sidebar: Always-On 2-Up `FleetStrip` for `Conductors` and `Operators`

#### R3: Live Role Board Summary Counts and `ConductorIcon`
`app/frontend/src/components/sidebar/icons.tsx` MUST export `ConductorIcon({ size = 13 }: { size?: number })` in the shared 24×24 stroke-SVG idiom (`stroke="currentColor"`, `strokeWidth={2}`, `aria-hidden="true"`, `data-testid="conductor-icon"`). `app/frontend/src/lib/builtin-boards.ts` and `useBuiltinBoardSummaries()` in `app/frontend/src/hooks/use-boards.ts` MUST compute `memberCount`, `activeCount` (role windows where `win.agentState === "active" || (!win.agentState && win.activity === "active")`), and `waitingCount` (role windows where `win.agentState === "waiting"`) across deduplicated role windows.

- **GIVEN** two operator windows across workspaces where one has `agentState: "waiting"` and one has `agentState: "active"`
- **WHEN** `useBuiltinBoardSummaries()` evaluates the `operators` entry
- **THEN** `memberCount` is `2`, `activeCount` is `1`, and `waitingCount` is `1`

#### R4: Always-On `FleetStrip` Above `BoardsSection` and Pinned-Only `BoardsSection`
`app/frontend/src/components/sidebar/boards-section.tsx` MUST export `FleetStrip`, and `app/frontend/src/components/sidebar/index.tsx` MUST render `<FleetStrip />` directly below `<SectionRail />` and above `{boardsSectionVisible && <BoardsSection />}` without gating `FleetStrip` on `boardsSectionVisible`. `FleetStrip` MUST render a 2-column list (`data-testid="fleet-strip"`) with buttons for `Conductors` and `Operators` carrying `aria-label="{label}, {memberCount} member(s)"`, `aria-current="page"` when active, a live status dot (`data-testid="fleet-dot-{name}"`), the role icon (`ConductorIcon` / `HeadsetIcon`), the label, an optional `<WaitingBadge>` when `waitingCount > 0`, and the `memberCount`. `BoardsSection` MUST render only user-pinned boards (`orderedBoards`) and the empty-boards hint (`Pin a tab to start a board`) when `boards.length === 0`.

- **GIVEN** the user is on a workspace route and toggles the `Boards` section off in `SectionRail` (or collapses the `Boards` panel)
- **WHEN** the sidebar renders
- **THEN** `FleetStrip` remains visible with the `Conductors` and `Operators` buttons and navigates to `/board/conductors` or `/board/operators` on click
- **AND** `BoardsSection` lists only user-pinned boards (no duplicate `Conductors` or `Operators` rows inside the collapsible `Boards` panel)

### Non-Goals

- Changing the Host Overview page (`/`) `BOARDS` zone — `HostOverviewPage` has no sidebar `FleetStrip` and continues to render `[...builtins, ...orderedBoards]`.
- Defaulting `operators` or custom pinned boards to `autofit: true`.

### Design Decisions

#### Promote Conductors and Operators into an Always-On 2-Up Fleet Strip
**Decision**: Render `Conductors` and `Operators` in a persistent 2-column `FleetStrip` directly below `SectionRail` (outside `BoardsSection` and independent of `boardsSectionVisible`), while `BoardsSection` renders only user-pinned boards.
**Why**: `Conductors` and `Operators` are live role views rather than custom pin boards. Lifting them into a 2-up strip saves vertical height (one 26px row instead of two 24px rows), gives them role icons and live aggregate status dots, and keeps them 1-click accessible when the user collapses or hides `Boards`.
**Rejected**: Keeping `Conductors` and `Operators` inside `BoardsSection` (collapsing or hiding `Boards` hides the fleet views); pinning a separate `conductor` row inside the `Groups & Tabs` tree (adds vertical clutter to every workspace view).
*Introduced by*: 261211-nf2c-sidebar-fleet-strip-and-autofit

## Tasks

### Phase 1: Built-in Board Autofit Default & Role Stats

- [x] T001 Add `defaultAutofit` and `defaultBoardAutofit` + `deriveRoleBoardStats` in `app/frontend/src/lib/builtin-boards.ts`, update `useBuiltinBoardSummaries` in `app/frontend/src/hooks/use-boards.ts`, and update `app/frontend/src/lib/builtin-boards.test.ts` <!-- R1, R3 -->
- [x] T002 [P] Update `app/frontend/src/hooks/use-board-autofit.ts` and `app/frontend/src/hooks/use-board-autofit.test.ts` to default from `defaultBoardAutofit(board)` and persist `"off"` when a default-on board is toggled off <!-- R1 -->

### Phase 2: Sidebar `FleetStrip`, `ConductorIcon`, and `Groups & Tabs` Header

- [x] T003 [P] Add `ConductorIcon` to `app/frontend/src/components/sidebar/icons.tsx` and implement `FleetStrip` + pinned-only `BoardsSection` in `app/frontend/src/components/sidebar/boards-section.tsx` <!-- R3, R4 -->
- [x] T004 Mount `<FleetStrip />` below `<SectionRail />` and rename the tree header `TypedLabel` to `"Groups & Tabs"` in `app/frontend/src/components/sidebar/index.tsx` <!-- R2, R4 -->

### Phase 3: Unit & E2E Test Updates

- [x] T005 Update unit and Playwright e2e tests in `app/frontend/src/components/sidebar/boards-section.test.tsx`, `app/frontend/src/components/sidebar/index.core.test.tsx`, `app/frontend/tests/e2e/builtin-boards.spec.ts`, and `app/frontend/tests/e2e/window-heading.spec.ts` <!-- R1, R2, R3, R4 -->

## Acceptance

### Functional Completeness

- [x] A-001 R1: `defaultBoardAutofit("conductors")` returns `true`, `defaultBoardAutofit("operators")` and pinned boards return `false`, and `useBoardAutofit("conductors")` defaults to `true` and persists `"off"` when toggled off
- [x] A-002 R2: Sidebar tree header renders `Groups & Tabs` via `TypedLabel` while `<nav aria-label="Groups">` is preserved
- [x] A-003 R3: `ConductorIcon` is exported from `sidebar/icons.tsx` and `useBuiltinBoardSummaries` provides `memberCount`, `activeCount`, and `waitingCount`
- [x] A-004 R4: `FleetStrip` renders `Conductors` and `Operators` pills below `SectionRail` (remaining visible when `Boards` is toggled off), and `BoardsSection` renders only user-pinned boards

### Behavioral Correctness

- [x] A-005 R1: Toggling autofit off on a default-off board removes its `localStorage` key, while toggling autofit off on `conductors` stores `"off"` and survives reload
- [x] A-006 R4: Clicking `Conductors` or `Operators` in `FleetStrip` navigates to `/board/conductors` or `/board/operators` and sets `aria-current="page"` on the active pill

### Scenario Coverage

- [x] A-007 R1: Unit tests in `use-board-autofit.test.ts` cover `conductors` default-on, toggle-off persistence (`"off"`), and toggle-back-on key removal
- [x] A-008 R4: Unit tests in `boards-section.test.tsx` and e2e tests in `builtin-boards.spec.ts` verify `FleetStrip` role pills, live counts, and `Conductors` default autofit

### Edge Cases & Error Handling

- [x] A-009 R1: Case-insensitive built-in board names (`"Conductors"`) share the canonical `hexokit:board-autofit:conductors` storage key, and malformed stored values read as `false`

### Code Quality

- [x] A-010 Pattern consistency: New components and icons follow surrounding sidebar conventions (`strokeWidth={2}`, 24-unit viewBox, TypeScript narrowing)
- [x] A-011 No unnecessary duplication: Reuses `WaitingBadge`, `HeadsetIcon`, `builtinBoard`, and `deriveRoleBoardEntries`

## Notes

- Check items as you review: `- [x]`
- All acceptance items must pass before `/fab-continue` (hydrate)
- If an item is not applicable, mark checked and prefix with **N/A**: `- [x] A-NNN **N/A**: {reason}`

## Deletion Candidates

- None — this change adds new functionality without making existing code redundant

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Normalize built-in board names in `useBoardAutofit` storage keys via `builtinBoard(board)?.name ?? board` | Prevents duplicate keys if `/board/Conductors` is visited with mixed case | S:90 R:95 A:95 D:95 |
| 2 | Confident | Make `activeCount` and `waitingCount` optional on `BuiltinBoardSummary` in `FleetStrip` | Allows existing test mocks returning `{ name, label, memberCount }` to work without boilerplate | S:85 R:95 A:95 D:90 |

2 assumptions (1 certain, 1 confident, 0 tentative).
