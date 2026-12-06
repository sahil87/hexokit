# Plan: Conductors and Operators boards (Conductor plan, step M7)

**Change**: 261206-3y85-conductors-operators-boards
**Intake**: `intake.md`

## Requirements

### Boards: built-in boards filled by role

#### R1: Built-in board definitions
The frontend SHALL define exactly two built-in boards in one `as const` table in `app/frontend/src/lib/builtin-boards.ts`: `conductors` (label `Conductors`, role `conductor`, start command `rk conductor`) and `operators` (label `Operators`, role `operator`, start command `rk operator`), in that order. `builtinBoard(name)` MUST match case-insensitively and return the definition or `undefined`. `boardLabel(name)` MUST return the label for a built-in board and the name itself otherwise.

- **GIVEN** the name `Operators`
- **WHEN** `builtinBoard` is called
- **THEN** it returns the `operators` definition
- **AND** `boardLabel("main")` returns `main`

#### R2: Role-derived membership
`deriveRoleBoardEntries(servers, sessionsByServer, role)` SHALL return one `BoardEntry` per window whose `role` equals `role` exactly, across every listed server, including windows in sessions flagged `hidden`. It MUST skip rows with an empty `windowId`. Order MUST be: servers in the given order, then session order, then window index. `session` MUST be the window's home session name. `orderKey` MUST be a synthetic string that sorts in that order and is never sent to the reorder API.

- **GIVEN** server `alpha` with an `operator` window and an `operator-run` window in `_rk-operator`, and server `beta` with an `operator` window
- **WHEN** entries are derived for role `operator`
- **THEN** two entries are returned, `alpha` first
- **AND** the `operator-run` window is not among them

#### R3: Live entries for a built-in board
A hook SHALL return the derived entries for a built-in board from `SessionContext`, attach every known server, and report `isLoading` until every listed server has delivered its first sessions payload. The entries MUST update when a window gains or loses the role, with no board fetch and no reload.

- **GIVEN** the Operators board is open with one pane
- **WHEN** a second window is stamped `@rk_win_role operator`
- **THEN** a second pane appears without a reload

#### R4: Built-in boards in every board list
The sidebar Boards section, the Host page BOARDS zone, the top bar's board switcher and the palette's `Board: Switch to …` entries SHALL list the two built-in boards first, Conductors then Operators, with their labels. In the sidebar and the Host zone they show the member count, are not draggable, are not reorder targets and are not drag-to-pin drop targets. The sidebar hint `Pin a tab to start a board` MUST still show while no pinned board exists, the header count MUST keep counting pinned boards only, and the panel MUST default to open. The top-bar heading on a built-in board MUST read `Board: Conductors` or `Board: Operators`. `useBoards()`, `useBoardEntries()` and `useWindowPins()` MUST remain pin-only, so no pin surface (pin popover list, `buildPinActions`, the filled pin glyph, `Board: Unpin Current Window`) ever lists a built-in board.

- **GIVEN** no pinned board exists
- **WHEN** the sidebar renders
- **THEN** the Boards section shows `Conductors`, `Operators`, then the pin hint
- **AND** the pin popover offers neither built-in board as a target

#### R5: The board page on a built-in board
On `/board/conductors` and `/board/operators` the board page SHALL render the role-derived entries with the same pane behaviours as a pinned board (desktop row, mobile carousel, focus cycling, widths, autofit, relay suspension, waiting seam, split, compose strip, confirm-gated Kill). It MUST NOT render an unpin button, MUST NOT make the header a drag handle or the pane a drop target, and MUST NOT register `Board: Unpin Focused Pane`, `Board: Move Focused Pane Left/Right` or `Board: Move up/down`. The Kill confirm dialog MUST omit `[Unpin instead]` and put default focus on `[Cancel]`. The header crumb MUST read `{server} › {window}`. Each pane's `TerminalClient` MUST open with `isolate`.

- **GIVEN** the Operators board with one member
- **WHEN** the page renders on desktop
- **THEN** the pane shows `{server} › {window}` and no unpin button
- **AND** the palette offers no pin or move entries for the pane

#### R6: Help text on an empty built-in board
When a built-in board has no member and loading has finished, the page SHALL show help text naming the start command as inline code, with the existing back link: Conductors — `No Conductor is running. Run rk conductor in any tab to start it.`; Operators — `No operator is running. Run rk operator in any tab to start one for that workspace.` It MUST NOT show the help text while loading.

- **GIVEN** no window carries role `conductor` and every server's first payload has arrived
- **WHEN** `/board/conductors` renders
- **THEN** the Conductors help text is shown and the pinned-board hint is not

### Boards: reserved names

#### R7: Storage refuses pins on reserved names
`internal/tmux` SHALL model the reserved board names as a closed set (named type, constants, parse function) covering `conductors` and `operators`, compared case-insensitively. `Pin` and `Reorder` MUST return a typed error for a reserved name before any tmux call. `Unpin` MUST still accept a reserved name.

- **GIVEN** the board name `Operators`
- **WHEN** `tmux.Pin` is called
- **THEN** it returns the reserved-board error and runs no tmux command
- **AND** `tmux.Unpin` with the same name proceeds as before

#### R8: API, CLI and pin popover refusal
`POST /api/boards/{name}/pin` and `/reorder` SHALL answer `400` with a message that says the board is built-in and filled by role (for example `"operators" is a built-in board filled by role; windows cannot be pinned to it`). `GET /api/boards` MUST omit pin-derived boards whose name is reserved and keep the stored order of the rest. `GET /api/boards/{name}` and `POST …/unpin` are unchanged. `rk board pin operators <window>` MUST print the message and exit non-zero. The pin popover's new-board input MUST reject a reserved name inline before any request.

- **GIVEN** a pin session stamped with board `operators` from before this change
- **WHEN** `GET /api/boards` is called
- **THEN** no board named `operators` is in the response
- **AND** `POST /api/boards/operators/unpin` for that window still succeeds

### Boards: workspace colour

#### R9: A board pane takes its workspace's colour
On every board, a pane's idle border SHALL take the colour stored for the pane's tmux server in `server_colors`, resolved through `computeRowBorders`. Precedence, highest first: waiting seam, focused border and ring, workspace colour, default `rk-card-border`. A server with no stored colour MUST render exactly as before. Changing a workspace's colour from the sidebar MUST repaint the board's borders in the same tab without a reload.

- **GIVEN** `server_colors` holds a colour for server `alpha` and the pane for `alpha` is neither focused nor waiting
- **WHEN** the board renders
- **THEN** that pane's border is the workspace colour
- **AND** focusing the pane shows the accent-green focus border instead

### Quake terminal: the operator page on desktop

#### R10: The operator page is mobile-only
`app.tsx` SHALL derive `operatorPage` only when the mobile rule holds. On desktop the operator window's route MUST render as an ordinary terminal route: no `TerminalActivityTabs` strip, no forced footer compose strip (the in-tile dock applies), and the terminal column never hidden by `?tab=`.

- **GIVEN** a desktop viewport on the operator window's route
- **WHEN** the page renders
- **THEN** no segment strip is shown and the compose strip docks in the tty tile

#### R11: The drawer opens on the operator's own route on desktop
On desktop, every quake request on the operator window's route SHALL take the same path as on any other route (toggle or open the drawer). The launcher MUST latch there like anywhere else. The on-operator-route path (focus the compose strip, write `?tab=` in place) MUST remain for mobile only.

- **GIVEN** a desktop viewport on the operator window's route
- **WHEN** the user presses the quake chord
- **THEN** the drawer opens

#### R12: The drawer's ⤢ control opens the Operators board
The drawer control `quake-terminal-open-as-tab` SHALL be labelled `Open Operators board`, navigate to `/board/operators`, rest the drawer, and focus the pane of the drawer's operator. The focus MUST travel as a one-shot in-memory request that the board page consumes when its entries arrive, through the page's user-intent focus seam. No search param is added.

- **GIVEN** two workspaces with operators and the drawer open on the second workspace
- **WHEN** the user activates ⤢
- **THEN** the route is `/board/operators` and the second workspace's pane is focused

#### R13: A desktop `?tab=` arrival opens the drawer
On desktop, arriving on the operator window's route with `?tab=tasks|activity|cron` SHALL open the drawer on that segment for that server and remove the param with a replace navigation.

- **GIVEN** a desktop viewport
- **WHEN** the browser opens `/{server}/{N}?tab=cron` for the operator window
- **THEN** the drawer is open on Cron and the URL no longer carries `tab`

#### R14: Mobile is unchanged
On mobile the operator route SHALL keep the segment strip, `?tab=` as segment state, the `?from=` chip, the forced footer compose strip and the tongue's return state, and quake requests SHALL keep navigating to it.

- **GIVEN** a phone viewport
- **WHEN** the mobile cases of `app/frontend/tests/e2e/mobile-cron-tabs.spec.ts` run
- **THEN** they pass without modification
- **AND** that file's one desktop case ("the desktop operator route renders the strip…") is rewritten to assert the desktop route shows no strip

### Verification, evidence and docs

#### R15: Tests
The change SHALL ship Go tests for R7–R8, Vitest tests for R1–R6 and R9–R13, and Playwright e2e coverage with intent comments: a new `builtin-boards.spec.ts` (desktop and mobile), and `operator-page.spec.ts` and `quake-terminal.spec.ts` updated to the desktop behaviour.

- **GIVEN** the finished change
- **WHEN** `just lint`, `just test-backend`, `just test-frontend` and the named e2e specs run
- **THEN** they pass, or any failure is shown to be unrelated load flakiness in a package the change does not touch

#### R16: Evidence
The change SHALL add `app/frontend/tests/demo/role-boards.demo.ts` (desktop and mobile) and `app/backend/tests/demo/role-boards.demo` (the `rk board pin operators` refusal, with a daemon started inside the rig).

- **GIVEN** the demo files
- **WHEN** `just demo role-boards --before` runs
- **THEN** it produces web recordings for both viewports and Before/After CLI transcripts

#### R17: Docs
`docs/site/boards.md`, the board lines of `docs/site/skill.md` and `README.md`, `docs/specs/api.md`, `docs/specs/mcp.md` and `docs/specs/cron.md` SHALL describe the built-in boards, the reserved names and where the cron push link lands on desktop, after checking the governing toolkit standards. Embedded skill copies MUST be re-synced if a skill topic changes.

- **GIVEN** the finished change
- **WHEN** a reader opens `docs/site/boards.md`
- **THEN** it names the two built-in boards and says windows cannot be pinned to them

### Non-Goals

- `rk board show` and the MCP `board` tool listing the built-in boards
- Any change to the mobile operator route
- A Start button on an empty board
- Migrating pins that already use a reserved name
- Guards on killing a role window from a board

### Design Decisions

#### Built-in boards are derived in the frontend
**Decision**: Membership of the Conductors and Operators boards is derived from the sessions payload in the frontend; the backend board list and read stay pin-only.
**Why**: The payload already carries each window's role, includes hidden sessions and updates live. Every pin surface reads the backend list and would otherwise have to filter built-in boards out.
**Rejected**: Serving built-in boards from `GET /api/boards`, which needs a second refresh path (a role change fires no `board-changed` event) and a filter in every pin consumer.
*Introduced by*: 261206-3y85-conductors-operators-boards

#### The operator page stays on mobile
**Decision**: The Operators board replaces the operator page on desktop only.
**Why**: A phone has no drawer, so the operator route is its only home for Tasks, Activity, the chat lane and the cron push link.
**Rejected**: Removing the page on phones too (loses those surfaces), and moving the segment strip into the board's mobile carousel (an undesigned surface).
*Introduced by*: 261206-3y85-conductors-operators-boards

#### No pins on a built-in board
**Decision**: Pin and reorder refuse the reserved names; unpin accepts them; existing pins under those names are left in tmux and dropped from the board list.
**Why**: A window has one pin session and so one board; a mixed board doubles the page's cases; a re-pin re-stamps the existing pin session.
**Rejected**: Allowing pins beside role members, and renaming old pins to `operators-pinned`.
*Introduced by*: 261206-3y85-conductors-operators-boards

## Tasks

### Phase 1: Foundations

- [x] T001 Add the reserved board-name closed set (type, constants, case-insensitive parse) and a typed reserved-board error to `app/backend/internal/tmux/board.go`; make `Pin` and `Reorder` return it before any tmux call and leave `Unpin` accepting reserved names; add tests in `app/backend/internal/tmux/board_test.go` <!-- R7 -->
- [x] T002 In `app/backend/api/boards.go` map the reserved-board error to 400 with the message in `handleBoardPin` and `handleBoardReorder` (check before the window-exists lookup), and omit reserved names in `handleBoardsList`; add tests in `app/backend/api/boards_test.go`; update `app/backend/cmd/rk/board.go` help text and tests only where they describe pin targets <!-- R8 -->
- [x] T003 [P] Create `app/frontend/src/lib/builtin-boards.ts` with the two definitions, `builtinBoard`, `boardLabel` and `deriveRoleBoardEntries`, plus `app/frontend/src/lib/builtin-boards.test.ts` <!-- R1 R2 -->

### Phase 2: Core Implementation

- [x] T004 Add the role-derived entries hook beside `useBoardEntries` in `app/frontend/src/hooks/use-boards.ts` (attach all servers, `isLoading` until every listed server's first payload), with a unit test <!-- R3 -->
- [x] T005 In `app/frontend/src/components/board/board-page.tsx`, `board-pane.tsx` and `board-header.tsx`: choose the entries source on `builtinBoard(name)`; on a built-in board drop the unpin button, drag handle and drop target, the unpin and move palette entries and `[Unpin instead]` (default focus on `[Cancel]`); render the `{server} › {window}` crumb; pass `isolate` to `TerminalClient`; put the built-in boards first in the switch entries and the top-bar slot's `boards`, with labels; extend the colocated tests <!-- R5 R4 -->
- [x] T006 Render the per-board help text with the start command as inline code on an empty built-in board in `app/frontend/src/components/board/board-page.tsx`, not while loading; add tests <!-- R6 -->
- [x] T007 In `app/frontend/src/components/sidebar/boards-section.tsx` render the two built-in rows first with label and member count, not draggable and not drop targets, keep the pin hint and the pinned-board header count, and default the panel open; add or extend the component test <!-- R4 -->
- [x] T008 [P] In `app/frontend/src/components/host-overview-page.tsx` render the two built-in tiles first in the BOARDS zone, not draggable, keeping the pinned-board count line and hint; extend `host-overview-page.test.tsx` <!-- R4 -->
- [x] T009 Add `Board: Switch to Conductors` and `Board: Switch to Operators` ahead of the pinned boards in `boardActions` in `app/frontend/src/app.tsx`, and show the built-in label in the board heading and switcher (`app/frontend/src/components/top-bar.tsx` or where the heading resolves the name); extend the palette and top-bar tests <!-- R4 --> <!-- rework: cycle 2: the board-switch reorder also overrides ranking among pinned boards (prod-legacy before prod on an exact "prod" query); promote only the matching built-ins -->
- [x] T010 [P] Reject a reserved name inline in the new-board input of `app/frontend/src/components/sidebar/pin-popover.tsx`, with a test <!-- R8 -->
- [x] T011 Colour the idle border of `BoardPane` from the pane's workspace: read `server_colors`, resolve with `computeRowBorders`, apply the precedence in `app/frontend/src/components/board/board-pane.tsx`, and repaint in the same tab when the sidebar changes a workspace colour (share the sidebar's map or add an event beside those in `app/frontend/src/lib/sidebar-events.ts`); add tests for the precedence <!-- R9 --> <!-- rework: a failed colour save leaves the rejected colour on the board pane; publish on success or restore the last saved colour -->
- [x] T012 In `app/frontend/src/app.tsx` gate `operatorPage` on the mobile rule, and on desktop turn an operator-route arrival with `?tab=tasks|activity|cron` into a drawer open on that segment plus a replace navigation that drops the param <!-- R10 R13 R14 -->
- [x] T013 In `app/frontend/src/components/quake-terminal.tsx` and `quake-launcher.tsx` make the on-operator-route path and the launcher's operator-route special cases mobile-only; relabel the ⤢ control `Open Operators board` and navigate to `/board/operators` with a one-shot in-memory pane-focus request (new small module, buffer pattern of `requestQuakeTerminal`) that `board-page.tsx` consumes through its `focusIntentRef` seam when entries arrive <!-- R11 R12 --> <!-- rework: cycle 2: the deferred terminal focus fires behind a modal opened in the meantime and sends its typing to the operator terminal; cancel the pending focus when a later user action takes focus -->
- [x] T014 Update the unit tests that assert the desktop operator page: `app/frontend/src/app.test.tsx`, `src/lib/quake-terminal.test.ts`, `src/components/quake-terminal.test.tsx`, `src/components/quake-launcher.test.tsx`, `src/components/compose-strip.test.tsx`, `src/hooks/use-global-palette-actions.test.tsx`, and add tests for R10–R13 <!-- R15 -->

### Phase 3: Integration & Edge Cases

- [x] T015 Add `app/frontend/tests/e2e/builtin-boards.spec.ts` (desktop and mobile, file header and per-test intent comments): boards listed first; help text on an empty board; a role stamp adds a pane without reload and clearing it removes the pane; no unpin button; workspace-colour border; the pin API refuses `operators` <!-- R15 -->
- [x] T016 Rewrite the desktop cases of `app/frontend/tests/e2e/operator-page.spec.ts` and the desktop on-operator-route cases of `app/frontend/tests/e2e/quake-terminal.spec.ts` to the new behaviour (plain terminal, drawer opens, `?tab=cron` opens the drawer and drops the param, ⤢ lands on the Operators board with the right pane focused); keep mobile cases; in `mobile-cron-tabs.spec.ts` leave every mobile case unchanged and rewrite its one desktop case to assert no strip on the desktop operator route <!-- R15 R14 -->
- [x] T017 Add the evidence specs `app/frontend/tests/demo/role-boards.demo.ts` and `app/backend/tests/demo/role-boards.demo`, and run each once to confirm it records <!-- R16 -->

### Phase 4: Polish

- [x] T018 Update `docs/site/boards.md`, `docs/site/skill.md`, `README.md`, `docs/specs/api.md`, `docs/specs/mcp.md` and `docs/specs/cron.md` after checking `shll standards`; run `scripts/sync-skill.sh` if a skill topic changed <!-- R17 --> <!-- rework: docs/specs/cron.md still says new push notifications target ?tab=log at line 684 -->
- [x] T019 Run the gates: `just lint`, `just test-backend`, the frontend type check, `just test-frontend`, `just test-e2e` for the touched specs (`builtin-boards`, `operator-page`, `quake-terminal`, `mobile-cron-tabs`, `board-`, `control-gallery`), and `just build`; fix what the change broke <!-- R15 -->

## Execution Order

- T001 blocks T002
- T003 blocks T004, T005, T007, T008, T009, T010
- T004 blocks T005 and T006
- T005 blocks T013 (the board page consumes the focus request)
- T012 and T013 block T014 and T016
- T017 follows T015 and T016

## Acceptance

### Functional Completeness

- [x] A-001 R1: `lib/builtin-boards.ts` defines exactly the two boards in order, with case-insensitive lookup and labels
- [x] A-002 R2: `deriveRoleBoardEntries` returns exact-role windows across servers, hidden sessions included, in server, session, window order
- [x] A-003 R3: A built-in board's entries come from `SessionContext`, load only after every server's first payload, and update live
- [x] A-004 R4: The sidebar, Host zone, top-bar switcher and palette list Conductors then Operators first, with labels — Re-review: The rendered palette lists Conductors, Operators, then pinned boards. Searching for the full label `Board: Switch to prod` ranks `prod` above `prod-legacy`, and pressing Enter selects `prod`.
- [x] A-005 R5: A built-in board page renders role members with no unpin, reorder or move affordance, the `{server} › {window}` crumb and isolated attach
- [x] A-006 R6: An empty built-in board shows its help text with the start command as inline code
- [x] A-007 R7: `internal/tmux` has a closed set for reserved board names, and `Pin` and `Reorder` refuse them with a typed error
- [x] A-008 R8: Pin and reorder to a reserved name return 400 with the message, and the pin popover rejects the name inline
- [x] A-009 R9: A board pane's idle border takes its workspace's `server_colors` colour — Re-review: The idle border kept its saved colour after HTTP 500 and changed on the next successful save without a reload.
- [x] A-010 R12: The drawer's ⤢ control is labelled `Open Operators board` and lands on `/board/operators` with the drawer's operator pane focused — Re-review: The drawer and palette opened the selected workspace's operator pane with keyboard focus. When the user opened the palette before xterm finished mounting, the palette kept the typed text and the isolated relay received none.
- [x] A-011 R13: A desktop `?tab=` arrival on the operator route opens the drawer on that segment and removes the param
- [x] A-012 R16: `role-boards` demo specs exist for the web and CLI lanes
- [x] A-013 R17: The listed docs describe the built-in boards, the reserved names and the desktop cron link — Re-review: The cron spec and route parser agree on `?tab=cron`, the legacy `list` and `log` aliases, and the distinct `activity` segment.

### Behavioral Correctness

- [x] A-014 R10: On desktop the operator window's route renders no segment strip and no forced footer compose strip
- [x] A-015 R11: On desktop the quake chord opens the drawer on the operator's own route and the launcher latches
- [x] A-016 R8: `GET /api/boards` omits a pin-derived board with a reserved name and keeps the rest in stored order
- [x] A-017 R4: The Boards panel defaults open, and its header count still counts pinned boards only

### Scenario Coverage

- [x] A-018 R3: An e2e test shows a pane appearing after a role stamp and disappearing after the role is cleared, without a reload
- [x] A-019 R12: An e2e test shows ⤢ focusing the right pane on the Operators board — Re-review: The two-workspace Playwright test checks focus on the chosen operator's xterm textarea. The delayed-mount test also checks that the relay receives a key after the test explicitly focuses the terminal.
- [x] A-020 R14: The mobile cases of `mobile-cron-tabs.spec.ts` pass unmodified, its one desktop case asserts no strip on desktop, and the mobile cases of `operator-page.spec.ts` still pass
- [x] A-021 R15: Go, Vitest and Playwright tests cover R1–R13, and every new or changed Playwright test carries a Proves and Steps comment — Re-review: The new Playwright case includes Proves and Steps, verifies palette focus and text during terminal startup, and checks the relay with an explicit terminal input afterward.

### Edge Cases & Error Handling

- [x] A-022 R2: `operator-run` windows and rows with an empty `windowId` are never board members
- [x] A-023 R6: The help text does not show while a server's first payload is outstanding
- [x] A-024 R7: `Unpin` accepts a reserved name, so a pre-existing pin can be removed
- [x] A-025 R9: A waiting or focused pane keeps its status border over the workspace colour, and a server with no colour renders as before — Re-review: The idle pane remained uncoloured after a rejected first save. With a stored colour, a rejection kept the previous border and focusing the pane still took precedence.
- [x] A-026 R4: No pin surface (popover list, pin palette actions, pin glyph, `Board: Unpin Current Window`) lists a built-in board
- [x] A-027 R5: The Kill dialog on a built-in board has no `[Unpin instead]` and focuses `[Cancel]` first

### Code Quality

- [x] A-028 Pattern consistency: New code follows the naming and structure of the surrounding board, sidebar and quake-terminal code
- [x] A-029 No unnecessary duplication: Existing helpers are reused (`computeRowBorders`, `getAllServerColors`, the `requestQuakeTerminal` buffer pattern, `BoardEntry`)
- [x] A-030 Closed sets: The reserved board names are a named Go type with constants and a parse function, with no raw conversion outside its package
- [x] A-031 Type narrowing: New frontend code uses guards and unions, not `as` casts
- [x] A-032 No client polling: Built-in board membership uses the sessions stream, with no `setInterval` fetch
- [x] A-033 No magic strings: Board names, labels, roles and help text come from the one definitions table
- [x] A-034 Comments state constraints only: no narration, no change IDs or PR numbers
- [x] A-035 No new route, settings key or HTTP endpoint is added

## Notes

- Check items as you review: `- [x]`
- All acceptance items must pass before `/fab-continue` (hydrate)
- If an item is not applicable, mark checked and prefix with **N/A**: `- [x] A-NNN **N/A**: {reason}`

## Deletion Candidates

- `app/frontend/src/components/quake-launcher.tsx:28` — The launcher still threads `routeWindow` through the top bar and overflow menu. The shared hook now reads only `routeServer`.

## Deferred Findings

- scope — `app/frontend/src/components/host-overview-page.tsx:374` — Both role boards are clickable on Host, but searching its palette for `Board: Switch to` returns neither. The intake names the terminal and board action registries. Extending the Host registry would give both tiles a keyboard equivalent.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Confident | The role-entries hook lives beside `useBoardEntries` in `hooks/use-boards.ts`, and the board page branches once on `builtinBoard(name)` | The intake allows "in `hooks/use-boards.ts` or beside it"; one branch keeps the page's pane code shared | S:70 R:90 A:80 D:70 |
| 2 | Confident | The reserved-name check in the API handlers runs before the window-exists lookup, so the refusal does not depend on the window | The refusal is about the board name; a 404 for a missing window would hide the real reason | S:60 R:90 A:80 D:75 |
| 3 | Confident | The one-shot pane-focus request is its own small module using the `requestQuakeTerminal` buffer pattern | The intake names the pattern and leaves the module's place open; a leaf module keeps `board-page.tsx` and `quake-terminal.tsx` from importing each other | S:65 R:90 A:80 D:70 |
| 4 | Confident | The workspace-colour repaint mechanism is chosen during apply between sharing the sidebar's map and a document event | The intake fixes the behaviour (same-tab repaint) and leaves the mechanism to the existing patterns | S:60 R:90 A:75 D:60 |
| 5 | Certain | The gates in T019 run through `just` recipes only, never against a live daemon | Constitution § PR Evidence and `context.md` § Testing | S:95 R:90 A:95 D:95 |

5 assumptions (1 certain, 4 confident, 0 tentative).
