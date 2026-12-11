# Intake: Sidebar Fleet Strip, Groups & Tabs Header, and Conductors Board Autofit

**Change**: 261211-nf2c-sidebar-fleet-strip-and-autofit
**Created**: 2026-12-11

## Origin

> User prompt (via `/fab-discuss` design exploration and HTML study `/tmp/sidebar-boards-and-groups-studies.html`):
> "Small fixes: 1. the conductor board that gets created when typing "rk conductor" -> Its "Autofit" should be on. 2. Rename "GROUPS" pane to "GROUPS & TABS" (Or should we just rename it to "TABS" and keep it implicit that tabs can be grouped into groups? But that keeps the Hexokit nomenclature hidden from users. Thoughts? Also - apart from that, do you have any ideas how we can make visually the "Conductors" and "Operator" boards more easily accessible on the left panel? (Like the visual juglarry we do with the "Operator" tab the Groups pane)"
>
> Follow-up confirmation after reviewing the interactive HTML design study:
> "Section 1. Should operator also default to autofit ON - no. There can be multiple operators. Section 2. Go with recommended. Section 3. Go with Idea B. Proceed with the chnages."

## Why

1. **Conductors board under-uses screen width by default**: Running `rk conductor` launches a single machine-wide Conductor window in `_rk-conductor` on `rk-daemon`. When viewing `/board/conductors`, `useBoardAutofit("conductors")` currently defaults to `false` (off) when no preference is stored in `localStorage`. On desktop monitors, the single Conductor pane sits at a fixed `480px` width on the left, leaving ~65% of the board stage empty until the user manually enables Autofit. Unlike `Operators` (which can have many panes across workspaces), `Conductors` has one Conductor per machine and should fill the available stage width by default while still allowing the user to toggle Autofit off and persist that choice.
2. **The `GROUPS` sidebar header hides the primary destination noun (`Tabs`)**: In a typical workspace with 1–2 groups and many tabs, ~85% of the rows in the bottom sidebar tree are Tabs. Naming the header `GROUPS` names only the container tier. Conversely, renaming it to `TABS` alone would orphan the "Group" concept (which has no other persistent resting label in the sidebar) and contradict the right-hand `{currentSession} [CUR]` readout (which displays the active Group name, not the active Tab name). Renaming the visual `TypedLabel` header to `Groups & Tabs` (rendered uppercase as `GROUPS & TABS`) explicitly teaches both levels of the tree while preserving `<nav aria-label="Groups">` for landmark stability.
3. **`Conductors` and `Operators` boards are visually indistinguishable from user-pinned boards and vanish when `BOARDS` is collapsed**: In `BoardsSection`, `Conductors` and `Operators` currently render as plain text rows (`pl-5`) with a bare count, identical to custom pinned boards below them, with no role icon, no live health dot, and no visual separation. Worse, collapsing the `BOARDS` `CollapsiblePanel` or toggling `Boards` off in `SectionRail` hides `Conductors` and `Operators` completely. Promoting them out of the collapsible `BOARDS` list into an always-on 2-up **Fleet Strip** (`[ ● ✦ Conductors  1 ] [ ● 🎧 Operators  3 ]`) directly below `SectionRail` saves a full row of vertical space (`26px` vs `48px`), surfaces live role status and icons, and keeps both role boards 1-click accessible regardless of `BOARDS` panel visibility or collapse state.

## What Changes

### 1. Default `Autofit` to ON for the `Conductors` Board Only (`builtin-boards.ts`, `use-board-autofit.ts`)

- In `app/frontend/src/lib/builtin-boards.ts`:
  - Add `defaultAutofit: true` to the `conductors` entry and `defaultAutofit: false` to the `operators` entry in `BUILTIN_BOARDS`.
  - Export a helper `defaultBoardAutofit(board: string): boolean` returning `builtinBoard(board)?.defaultAutofit ?? false` (case-insensitive via `builtinBoard`).
- In `app/frontend/src/hooks/use-board-autofit.ts`:
  - Normalize the storage key for built-in boards (`const canonical = builtinBoard(board)?.name ?? board; return `${BOARD_AUTOFIT_LOCALSTORAGE_PREFIX}${canonical}`;`) so `/board/conductors` and `/board/Conductors` share one key.
  - Support both `"on"` and `"off"` sentinels in `readAutofit(board)`:
    - When `raw === "on"`, return `true`.
    - When `raw === "off"`, return `false`.
    - When `raw === null` (no key stored), return `defaultBoardAutofit(board)` (`true` for `conductors`, `false` for `operators` and all user-pinned boards).
    - When `raw` is any other malformed string, return `false`.
  - In `writeAutofit(board, on)`:
    - When `on === defaultBoardAutofit(board)` (e.g., turning a default-off board off, or turning `conductors` back on to its default), call `window.localStorage.removeItem(storageKey(board))`.
    - When `on !== defaultBoardAutofit(board)` (turning a default-off board `"on"`, or turning `conductors` `"off"`), call `window.localStorage.setItem(storageKey(board), on ? "on" : "off")`.
    - This preserves the existing non-persistent-off contract for all default-off boards while making a user's manual `"off"` toggle sticky on `conductors`.

### 2. Rename the Sidebar Tree Header Label to `Groups & Tabs` (`sidebar/index.tsx`)

- In `app/frontend/src/components/sidebar/index.tsx`:
  - Update the tree header's `<TypedLabel text="Groups" className="font-bold uppercase tracking-wide" />` to `<TypedLabel text="Groups & Tabs" className="font-bold uppercase tracking-wide" />`.
  - Keep `<nav ref={navRef} aria-label="Groups" className="flex flex-col h-full">` unchanged so the landmark name, `EDGE_ANCHOR_CONTAINER_SELECTOR`, and existing navigation queries remain stable.

### 3. Always-On 2-Up Fleet Strip (`FleetStrip`) Above Collapsible Panels (`icons.tsx`, `builtin-boards.ts`, `use-boards.ts`, `boards-section.tsx`, `sidebar/index.tsx`)

- **Role Icon (`app/frontend/src/components/sidebar/icons.tsx`)**:
  - Add `ConductorIcon({ size = 13 }: { size?: number })` in the shared 24×24 viewBox, `stroke="currentColor"`, `strokeWidth={2}`, `strokeLinecap="round"`, `strokeLinejoin="round"`, `aria-hidden="true"`, `data-testid="conductor-icon"` stroke-SVG idiom (4-point command star/compass `M12 2l2.4 7.2L22 12l-7.6 2.8L12 22l-2.4-7.2L2 12l7.6-2.8L12 2z`).
- **Live Fleet Summary (`app/frontend/src/lib/builtin-boards.ts` & `app/frontend/src/hooks/use-boards.ts`)**:
  - Add `deriveRoleBoardStats(servers, sessionsByServer, role)` in `lib/builtin-boards.ts` (or extend `useBuiltinBoardSummaries` in `hooks/use-boards.ts`) so each summary item includes:
    - `memberCount: number` — count of deduplicated windows with `win.role === role && win.windowId`
    - `activeCount: number` — count of those windows where `win.agentState === "active" || (!win.agentState && win.activity === "active")`
    - `waitingCount: number` — count of those windows where `win.agentState === "waiting"`
- **`FleetStrip` Component (`app/frontend/src/components/sidebar/boards-section.tsx`)**:
  - Export `FleetStrip` from `boards-section.tsx` and mount `<FleetStrip />` in `app/frontend/src/components/sidebar/index.tsx` directly below `<SectionRail />` and above `{boardsSectionVisible && <BoardsSection />}`.
  - `FleetStrip` renders a 2-column list (`<ul data-testid="fleet-strip" className="grid grid-cols-2 gap-1 px-1.5 py-1 shrink-0 border-t border-border">`) with one `<li key={name} className="min-w-0">` per built-in board (`Conductors`, `Operators`):
    - Each item is a non-draggable `<button type="button">` with:
      - `onClick={() => navigate({ to: "/board/$name", params: { name } })}`
      - `aria-current={isActive ? "page" : undefined}`
      - `aria-label={`${label}, ${memberCount} ${memberCount === 1 ? "member" : "members"}`}`
      - Pill styling: `w-full flex items-center justify-between gap-1 px-1.5 py-0.5 rounded border text-left transition-colors min-h-[26px] coarse:min-h-[36px]`, using `bg-accent-green/15 border-accent-green text-text-primary font-medium` when `isActive`, and `bg-bg-card border-border text-text-secondary hover:text-text-primary hover:bg-bg-chrome-raised` at rest.
    - Inside each pill:
      - Left cluster (`flex items-center gap-1 min-w-0`):
        - Live aggregate status dot (`data-testid={`fleet-dot-${name}`}`, `aria-hidden="true"`):
          - `(waitingCount ?? 0) > 0` → `w-[7px] h-[7px] rounded-full shrink-0 bg-signal-yellow rk-waiting-halo`
          - `(activeCount ?? 0) > 0` → `w-[7px] h-[7px] rounded-full shrink-0 bg-accent-green`
          - `memberCount > 0` → `w-[7px] h-[7px] rounded-full shrink-0 bg-text-secondary`
          - `memberCount === 0` → `w-[7px] h-[7px] rounded-full shrink-0 border border-dashed border-text-secondary/60`
        - Role icon: `<span className="shrink-0 inline-flex text-signal-purple"><ConductorIcon /></span>` for `conductors`, `<span className="shrink-0 inline-flex"><HeadsetIcon /></span>` for `operators`.
        - Label: `<span className="truncate text-xs">{label}</span>`.
      - Right cluster (`flex items-center gap-1 shrink-0`):
        - When `(waitingCount ?? 0) > 0`, render `<WaitingBadge count={waitingCount!} />`.
        - Always render `<span className="text-xs text-text-secondary shrink-0 tabular-nums">{memberCount}</span>`.
- **`BoardsSection` (`app/frontend/src/components/sidebar/boards-section.tsx`)**:
  - `BoardsSection` now renders only user-pinned boards (`orderedBoards`) inside its `<CollapsiblePanel title="Boards">` (plus the `Pin a tab to start a board` hint when `boards.length === 0`), since `Conductors` and `Operators` live in the persistent `FleetStrip` directly above it.
  - Note: The Host page's `BOARDS` zone (`host-overview-page.tsx`) continues to render `[...builtins, ...orderedBoards]` unchanged, as the Host page has no sidebar or `FleetStrip`.

## Affected Memory

- `run-kit/ui/boards`: (modify) Document `defaultAutofit: true` on `conductors` (and `"off"` sentinel persistence in `useBoardAutofit`), the always-on 2-up `FleetStrip` for `Conductors` and `Operators` above `BoardsSection`, and `BoardsSection` scoping to pinned boards.
- `run-kit/ui/sidebar`: (modify) Document the `FleetStrip` placement below `SectionRail` (independent of `boardsSectionVisible`), `ConductorIcon` in `sidebar/icons.tsx`, and the `Groups & Tabs` header `TypedLabel`.

## Impact

- `app/frontend/src/lib/builtin-boards.ts` & `app/frontend/src/lib/builtin-boards.test.ts`
- `app/frontend/src/hooks/use-board-autofit.ts` & `app/frontend/src/hooks/use-board-autofit.test.ts`
- `app/frontend/src/hooks/use-boards.ts`
- `app/frontend/src/components/sidebar/icons.tsx`
- `app/frontend/src/components/sidebar/boards-section.tsx` & `app/frontend/src/components/sidebar/boards-section.test.tsx`
- `app/frontend/src/components/sidebar/index.tsx` & `app/frontend/src/components/sidebar/index.core.test.tsx`
- `app/frontend/tests/e2e/builtin-boards.spec.ts` & `app/frontend/tests/e2e/window-heading.spec.ts`

## Open Questions

None — all design questions were resolved with the user during `/fab-discuss`.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Default `autofit` to `true` only on `conductors`, leaving `operators` and user-pinned boards default `false` | Discussed — user explicitly confirmed: "Should operator also default to autofit ON - no. There can be multiple operators." | S:98 R:95 A:95 D:100 |
| 2 | Certain | Persist explicit `"off"` in `localStorage["hexokit:board-autofit:<board>"]` when a default-on board (`conductors`) is toggled off, while keeping `removeItem` when returning to a board's default | Discussed — required so turning autofit off on `conductors` survives reload without breaking default-off boards' key removal contract | S:90 R:95 A:95 D:95 |
| 3 | Certain | Rename the sidebar tree header `TypedLabel` from `"Groups"` to `"Groups & Tabs"` while keeping `<nav aria-label="Groups">` unchanged | Discussed — user selected the recommended `GROUPS & TABS` header; keeping `nav[aria-label="Groups"]` preserves landmark and flyout anchor contracts | S:98 R:95 A:95 D:98 |
| 4 | Certain | Promote `Conductors` and `Operators` out of `BoardsSection` into an always-on 2-up `FleetStrip` directly below `SectionRail` (Idea B) | Discussed — user selected Idea B ("Always-On 2-Up Fleet Strip") with role icons, live status dots, and member/waiting counts | S:98 R:90 A:95 D:95 |
| 5 | Confident | Keep `builtins` in `HostOverviewPage` (`/` BOARDS zone) unchanged | Host overview has no sidebar `FleetStrip`, so keeping `Conductors` and `Operators` in the Host BOARDS zone preserves box-level navigation | S:80 R:90 A:90 D:90 |

5 assumptions (4 certain, 1 confident, 0 tentative, 0 unresolved).
