# Intake: Conductors and Operators boards (Conductor plan, step M7)

**Change**: 261206-3y85-conductors-operators-boards
**Created**: 2026-12-06

## Origin

One-shot `/fab-new` invocation, no prior discussion in the session:

> Execute step M7 (the Conductors and Operators boards) of the plan at fab/plans/sahil/26-12-06-conductor-one-machine.md in your own worktree (repo-relative; on main since b3b8def3). Read the whole plan first: 'Decisions already taken' binds you and is not reopened at intake. The step's 'Proposed design' is a proposal: at intake, confirm or change it, and record in the intake how each 'Settle at intake' point was settled and why. The design record fab/plans/sahil/26-12-05-conductor.md is context only. Then implement only the M7 section. It builds on M3, which your branch already carries.

Sources read at intake:

- `fab/plans/sahil/26-12-06-conductor-one-machine.md`, whole file. § "Decisions already taken" is binding. Its Dashboard row reads: "Two pre-made boards, **Conductors** and **Operators**, filled by role. An empty board shows how to start one. A pane takes its workspace's colour when it has one (`server_colors`). The Operators board replaces the operator's full page; the ⌘J drawer stays".
- `fab/plans/sahil/26-12-05-conductor.md` and `docs/wiki/conductor-explained.html`, as context only. Neither says more about the boards than the plan does.
- M3 as it sits on this branch (commit 01c5c04e, change `261206-vobr-rk-conductor-launcher`): the `conductor` role constant, the `_rk-conductor` session and its hidden rule, `docs/memory/run-kit/conductor.md`.
- Memory: `run-kit/ui/boards`, `run-kit/ui/quake-terminal`, `run-kit/ui/routes-and-shell`.
- Code: `app/backend/api/boards.go`, `internal/tmux/board.go`, `api/terminals_ws.go` (how a stream attaches), `internal/cron/push_url.go`; `app/frontend/src/components/board/board-page.tsx`, `board-pane.tsx`, `sidebar/boards-section.tsx`, `hooks/use-boards.ts`, `hooks/use-window-pins.ts`, `api/boards.ts`, `app.tsx` (the `operatorPage` gate), `components/quake-terminal.tsx` (the request seam, the ⤢ control, the mobile tongue), `components/terminal-activity-tabs.tsx`, `router.tsx`, `themes.ts` (`computeRowBorders`).

Every point the plan left open is settled below under § "Changes to the proposed design" and § "Settled at intake". Four of those decisions were then put to the user as questions, each with the intake's choice as the recommended option. The user chose the recommended option every time:

| Question | Answer |
|---|---|
| The Operators board replaces the operator's full page, but a phone has no ⌘J drawer. What happens on mobile? | Keep the page on mobile. Remove it on desktop only: the operator tab becomes a plain terminal, the drawer's ⤢ button opens the Operators board, and a `?tab=` link opens the drawer on that segment |
| Can other windows be pinned to the built-in boards, and what happens to pins that already use those names? | No pins. Pin and reorder refuse the two names. Existing pins under those names stay in tmux and drop out of the board list until re-pinned or unpinned |
| Names and place | `conductors` and `operators`, matched case-insensitively, shown as Conductors and Operators, fixed as the first two rows of the Boards section and the Host page's Boards zone, in that order, not draggable |
| Should `rk board show` and the MCP `board` tool list the built-in boards? | No. The dashboard fills them from each window's role. `rk board` and the MCP tool stay the pin door and only gain the refusal |

The alternatives the user turned down: removing the operator page on phones too; moving the segment strip into the board on phones; renaming existing pins to `operators-pinned`; allowing pins on a built-in board; listing the built-in boards after the pinned ones, or Operators first; and serving the built-in boards from the backend so the CLI lists them.

## Why

M3 gave the machine a Conductor, but nothing in the dashboard shows it. Its session `_rk-conductor` is hidden from the sidebar by design, so the only way to reach the Conductor today is the URL that `rk conductor` prints. Operators have the same problem at a smaller scale: each workspace's operator sits in the hidden `_rk-operator` session and is reachable through one pinned sidebar row per workspace and the ⌘J drawer. There is no place that shows every operator on the machine side by side, and that is exactly the view a person needs once a Conductor starts one workspace per plan.

A board is already the dashboard's side-by-side view of live terminals across workspaces. Today a board exists only while at least one window is pinned to it, so the user would have to pin each operator by hand, and re-pin every time the Conductor creates a workspace. The plan's answer is two boards that fill themselves from the role each window already carries (`@rk_win_role`).

The plan also retires the operator's full page in favour of the Operators board. That page is the operator window's own terminal route wearing the drawer's `Terminal | Tasks | Activity | Cron` strip. On desktop it duplicates the ⌘J drawer, and with several operators it shows only one of them.

If M7 is not done, the Conductor stays reachable only by URL, the M3 PR's deferred dashboard recording never happens, and the end-to-end run in M6 has nothing to show on screen.

## What Changes

### 1. Two built-in boards, filled by role (frontend)

A built-in board is a board that always exists and whose members are the windows carrying one role. There are exactly two:

| Name (URL and API form) | Label shown | Role (`@rk_win_role`) | Start command in help text |
|---|---|---|---|
| `conductors` | Conductors | `conductor` | `rk conductor` |
| `operators` | Operators | `operator` | `rk operator` |

They render on the existing route `/board/$name` (`/board/conductors`, `/board/operators`). No route is added.

**Where membership is derived.** In the frontend, from the sessions payload the dashboard already streams (`SessionContext.sessionsByServer`, where every window carries `role`, and hidden sessions and their windows are included). This is how the sidebar's pinned operator row and `findOperatorWindow` already work. The backend's board list and board read stay pin-only.

- New leaf module `app/frontend/src/lib/builtin-boards.ts`: the two definitions above as one `as const` table, `builtinBoard(name)` (case-insensitive lookup, returns the definition or `undefined`), `boardLabel(name)` (the label for a built-in, the name itself otherwise), and the pure `deriveRoleBoardEntries(servers, sessionsByServer, role)`.
- `deriveRoleBoardEntries` returns `BoardEntry[]` (the existing type in `api/boards.ts`): one entry per window whose `role` equals the board's role **exactly**. `operator-run` windows are not members of the Operators board. Ghost and optimistic rows (empty `windowId`) are skipped. Order: servers in the order `SessionContext.servers` lists them (already rank-aware, with infrastructure servers last), then session order, then window index. `session` is the window's home session name. `orderKey` is a synthetic, position-derived string used only as a sort key; it is never sent to the reorder API. `panes` comes from the window's panes in the payload, so the split actions keep their working directory.
- Membership is by role on **any** attached server, not only `rk-daemon`. A Conductor window is found wherever it is, as `FindConductorWindow` already does by role on the home server, and tests can stamp the role on the rig's own tmux server.
- New hook (in `hooks/use-boards.ts` or beside it): returns the derived entries for a built-in board, attaches every known server as `useBoardChangedSubscription` already does, and reports `isLoading` until every listed server has delivered its first sessions payload (`isConnectedByServer`). This stops the help text from flashing on a cold load.
- `useBoards()`, `useBoardEntries()` and `useWindowPins()` keep their meaning: pinned boards only. Nothing that pins (the pin popover's board list, `buildPinActions`, the drag-to-pin drop targets, `Board: Unpin Current Window`, the filled pin glyph, the "Go to {board}" row) ever sees a built-in board.

Live updates need no new event. A role appearing or disappearing changes the sessions payload, which re-derives the entries.

**Surfaces that list boards gain the two built-ins**, always first, in the fixed order Conductors then Operators, with the label and the member count:

- Sidebar Boards section (`components/sidebar/boards-section.tsx`): two rows at the top, above the pinned boards. They navigate on click and carry `aria-current` like any row. They are not draggable, are not reorder targets and are not drag-to-pin drop targets. The hint `Pin a tab to start a board` still shows below them while no pinned board exists. The header's pin icon and count keep counting pinned boards only. The panel's `defaultOpen` becomes `true` (a board now always exists); an explicit user toggle still wins.
- Host page BOARDS zone (`components/host-overview-page.tsx`): two tiles first, not draggable. The "N boards" line and the empty hint keep describing pinned boards.
- The top bar's board switcher (the `boards` list `BoardPage` registers into the top-bar slot) and the center heading: the heading reads `Board: Conductors` / `Board: Operators`.
- Palette: `Board: Switch to Conductors` and `Board: Switch to Operators` in both places that build switch entries (`boardActions` in `app.tsx`, `boardRouteActions` in `board-page.tsx`), ahead of the pinned boards.

**The board page on a built-in board** (`components/board/board-page.tsx`, `board-pane.tsx`, `board-header.tsx`). The page branches once, on `builtinBoard(name)`, to choose its entries source. Everything that is about panes stays: desktop row and mobile carousel, click and `Cmd/Ctrl+]`/`[` focus, per-board pane widths and autofit (keyed by board name as today), relay suspension, the waiting seam, split, the footer compose strip and bottom bar, the confirm-gated Kill. What is about pins is removed on a built-in board:

- The pane header has no unpin button, and its crumb reads `{workspace} › {window}` (the tmux server name, not the hidden session name `_rk-operator`).
- No drag reorder: the header is not a drag handle and the pane is not a drop target.
- Palette: no `Board: Unpin Focused Pane`, no `Board: Move Focused Pane Left/Right`, no `Board: Move up/down`.
- The Kill confirm dialog omits `[Unpin instead]`. Default focus moves to `[Cancel]`, so the safe action is still the first focusable one.
- Each pane's `TerminalClient` opens with `isolate` (the `_rk-iso-*` attach the relay already offers, `api/terminals_ws.go`), so a board pane never moves the active-window pointer of the window's home session. The backend ignores `isolate` for a window that is also pinned to a user board; its pin session already isolates.

**Empty board.** When the board has no member and loading has finished, the body shows help text in place of the pinned-board hint, with a back link as today:

- Conductors: `No Conductor is running. Run rk conductor in any tab to start it.`
- Operators: `No operator is running. Run rk operator in any tab to start one for that workspace.`

The command is rendered as inline code. Final wording is the implementer's; the demo recording captures it.

### 2. Reserved board names (backend)

`conductors` and `operators` are reserved, compared case-insensitively, so a pinned board can never share a built-in board's URL or look like one.

- `internal/tmux/board.go`: the reserved set is a small closed set (per `fab/project/code-quality.md`: a named type with constants and a parse function, not bare strings), with a predicate the handlers use. `Pin` and `Reorder` refuse a reserved board name with a typed error. The check sits in the storage layer so every door is covered (HTTP, `rk board`, the MCP `board` tool).
- `api/boards.go`: `handleBoardPin` and `handleBoardReorder` map that error to `400` with a message that says why, for example `"operators" is a built-in board filled by role; windows cannot be pinned to it`. `rk board pin operators @5` prints that message and exits non-zero.
- `handleBoardUnpin` and `handleBoardGet` are unchanged, and `Unpin` accepts a reserved name. This is the way out for a window that was pinned to a board called `operators` or `conductors` before this change.
- `handleBoardsList` omits pin-derived boards whose name is reserved, so the built-in board is the only board of that name in any list.
- Frontend: the pin popover's new-board input rejects a reserved name inline (`"operators" is a built-in board`), before any request.

**Pins that already use a reserved name.** They are left in tmux untouched (no pin session is killed, no option rewritten). The pinned-board list no longer shows that board, so the window's pin glyph reads unpinned. Pinning the window to any other board re-stamps the existing pin session (the path `tmux.Pin` already has for a wrong-board re-pin), and `rk board unpin operators @N` removes it. The PR body states this.

### 3. A board pane takes its workspace's colour

`BoardPane`'s idle border takes the colour of the pane's workspace when `server_colors` has one for that tmux server. This applies to every board, built-in or pinned: one rule, and a pinned board that mixes workspaces gets the same cue.

- Colour source: `getAllServerColors()` (the `server_colors` settings key, values are colour descriptors such as `4` or `1+3`), resolved to a border colour through `computeRowBorders(theme.palette, theme.category)` in `themes.ts`, which is already contrast-adjusted against the terminal background. An unknown or absent value means no colour.
- Precedence, highest first: the waiting seam (3px pulsing amber), the focused border and ring (accent green), the workspace colour, the default `rk-card-border`. Status signals stay full-strength, as `ui/boards` requires today. Only the idle state changes.
- The coloured border is drawn at full strength, without the idle pane's `opacity-90` dimming of the border colour itself (the pane content keeps its current treatment). The implementer checks this against the visual-design memory and picks the smallest class change.
- A workspace with no colour, including `rk-daemon` in the normal case, renders exactly as today.
- Changing a workspace's colour from the sidebar repaints the board's borders in the same tab without a reload. The mechanism follows the existing patterns (a shared read of the sidebar's colour map, or a document event beside those in `lib/sidebar-events.ts`); a mount-time fetch alone is not enough.
- No Control class changes are expected, so the control-gallery baselines should not move. If the implementation does touch a class the Control primitive emits, the baselines are regenerated and reviewed as `code-quality.md` requires.

### 4. The Operators board replaces the operator page on desktop

Today `app.tsx` derives `operatorPage = !popoutPosture && windowParam != null && currentWindow?.role === "operator"` and, when it holds, mounts the `TerminalActivityTabs` strip above the terminal, makes `?tab=` the page's segment state, and forces the compose strip on in the footer dock.

**Desktop** (the form factor that has the ⌘J drawer):

- The gate gains the mobile term: the operator page exists only when `isMobile` holds. On desktop the operator window's route is an ordinary terminal route: no segment strip, no forced compose strip (the in-tile dock returns), `quakeTab` is always `terminal`.
- The drawer opens on the operator's own route as on any other route. The "openers on the operator route focus the page" rule in `components/quake-terminal.tsx` (`onOperatorRouteRef` in the desktop arm of the request seam) and the launcher's operator-route special cases in `components/quake-launcher.tsx` (never latched there) become mobile-only or are removed, whichever is smaller.
- The drawer's ⤢ control (`quake-terminal-open-as-tab`, today "Open as tab", which navigates to the operator route with `?tab=`) becomes "Open Operators board": it navigates to `/board/operators`, focuses that workspace's operator pane, and rests the drawer. The pane focus is a one-shot in-memory request the board page consumes when its entries arrive (the `requestQuakeTerminal` buffer pattern), set as a user-intent focus through the page's existing `focusIntentRef` seam. No search param is added.
- A desktop arrival on the operator route that carries `?tab=tasks|activity|cron` opens the drawer on that segment and removes the param with a replace navigation. This keeps the cron push notification's deep link working (`internal/cron/push_url.go` builds `/{server}/{N}?tab=cron`) and makes old bookmarks degrade to the same content.
- The sidebar's pinned operator row keeps navigating to the operator window's terminal route. A row is a window.

**Mobile** (no drawer exists): unchanged. Every quake request still navigates to the operator window's route, which still wears the segment strip, `?tab=`, the `?from=` context chip and the forced footer compose strip, and the tongue keeps its return state. See § "Changes to the proposed design" for why. The Operators board on a phone is the ordinary single-pane carousel.

### 5. Tests

Go, colocated, through `just` recipes only:

- `internal/tmux`: the reserved-name parse (both names, mixed case, a near miss such as `operators2`); `Pin` and `Reorder` refuse a reserved name before any tmux call; `Unpin` still accepts one.
- `api`: pin and reorder to a reserved name return 400 with the message; the list omits a pin-derived board with a reserved name and keeps the others in their stored order.
- `cmd/rk`: whatever the board verb's tests need for the new refusal.

Frontend unit (Vitest, colocated):

- `lib/builtin-boards.test.ts`: lookup and label; `deriveRoleBoardEntries` (exact role match, `operator-run` excluded, hidden sessions included, ghost rows skipped, server then window order, several servers).
- `boards-section.test.tsx` (or the existing sidebar tests): the two rows first, counts, not draggable, the pin hint still shown with no pinned board.
- `board-page` and `board-header` tests: no unpin button and no reorder props on a built-in board; the help text per board; no help text while loading; the Kill dialog without `[Unpin instead]`.
- `board-pane` border precedence: waiting, focused, workspace colour, default.
- `app.test.tsx`, `lib/quake-terminal.test.ts`, `compose-strip.test.tsx`, `use-global-palette-actions.test.tsx`: updated where they assert the desktop operator page.
- The pin popover rejects a reserved name inline.

Playwright e2e, with the intent comments the constitution requires:

- New `app/frontend/tests/e2e/builtin-boards.spec.ts`, desktop and mobile. Seeds role-stamped windows on the rig's own tmux server the way `conductor-session-hidden.spec.ts` does (`setWindowOption(id, "@rk_win_role", …)`). Proves: both boards are listed first in the sidebar; an empty board shows its help text; stamping a role adds a pane without a reload and clearing it removes the pane; the pane has no unpin button; a pane's border takes the workspace colour once `server_colors` has one; pinning to `operators` through the API is refused.
- `operator-page.spec.ts`: the desktop cases are rewritten to the new behaviour (plain terminal route, the drawer opens there, `?tab=cron` opens the drawer on Cron and drops the param, ⤢ lands on the Operators board with the right pane focused). Mobile cases stay.
- `quake-terminal.spec.ts`: the desktop on-operator-route cases follow.
- `mobile-cron-tabs.spec.ts`: every mobile case passes unchanged; that is the check that mobile did not move. Its one desktop case, which asserts the strip on the desktop operator route, is rewritten to assert the strip is absent.

### 6. Evidence

- Web: `app/frontend/tests/demo/role-boards.demo.ts`, run with `just demo role-boards --before`, desktop and mobile. Scenario: a workspace with a colour and an operator-role window, plus a conductor-role window; open the sidebar's Boards section; open Operators (pane, coloured border, no unpin); open Conductors; clear the conductor role and show the help text; on desktop open the ⌘J drawer and use ⤢ to land on the Operators board, then open the operator's own tab to show a plain terminal; on mobile show the operator route still wearing its strip. Before, the two boards do not exist and the desktop operator route wears the strip, which is the feature's absence.
- CLI: `app/backend/tests/demo/role-boards.demo` (the shared name runs both lanes): `rk board pin operators <window>` and `rk board show`, with a daemon started inside the rig as `conductor.demo` does. Before, the pin succeeds and creates a board named `operators`. After, it is refused with the message and a non-zero exit.
- This recording is also the dashboard evidence M3's PR deferred to M7.
- No shell (Electron) recording: the diff touches no `app/desktop/src/` path and no shell-only SPA path. If that turns out to be wrong during apply, the shell lane is added.

### 7. Docs that ship with the code

- `docs/site/boards.md` and the board lines in `docs/site/skill.md` and `README.md`: the two built-in boards and the reserved names. `docs/specs/api.md` and `docs/specs/mcp.md`: pin and reorder refuse a reserved name. `docs/specs/cron.md`: where the cron push link lands on desktop. `docs/specs/cli-layering.md` only if it tabulates `rk board` behaviour.
- Before changing `README.md`, `docs/site/` or CLI output, check the governing toolkit standards (`shll standards`), as the constitution requires. Embedded skill copies are re-synced with `scripts/sync-skill.sh` if a skill topic changes.

### Changes to the proposed design

| Proposal in the plan | This intake | Why |
|---|---|---|
| "Two pre-made boards whose members are derived from `@rk_win_role`, not from pins." | Confirmed. Derived in the frontend from the sessions payload; the backend board list and read stay pin-only. Exact role match, on any tmux server. | The payload already carries `role` for every window, hidden sessions included, and updates live; a role change fires no `board-changed` event, so a backend-derived board would need a second refresh path. Every pin consumer (`useWindowPins`, the pin popover, the pin palette actions) reads the backend list, so putting built-ins there would make each of them filter the built-ins back out. |
| "An empty board shows help text: run `rk operator` (or `rk conductor`) in any tab to start one." | Confirmed, with the copy in § 1. Shown only after every server's first payload has arrived. | Without the wait, a cold load would show "No operator is running" for a moment on a machine that has several. |
| "A pane's border takes its workspace's colour when `server_colors` has one." | Confirmed, and applied to every board pane, not only the two built-in boards. Idle state only; waiting and focus keep their borders. | One rule in `BoardPane` instead of a built-in special case. Status signals outrank identity colour everywhere else in the dashboard (`ui/boards`, the status pyramid). The gate is one line if a reviewer wants it limited to the built-in boards. |
| "The Operators board replaces the operator's full page (`app.tsx`, "the operator page")." | Confirmed on desktop. On mobile the operator route keeps its strip, `?tab=`, `?from=` chip and forced compose strip. | The decision pairs the replacement with "the ⌘J drawer stays", and the drawer is where Tasks, Activity and Cron live after the page goes. A phone has no drawer: the operator route **is** the phone's quake terminal (`ui/quake-terminal` § Overview), and it is the only place a phone reads Tasks and Activity, sends on the chat lane, and lands from a cron push. Removing it there with nothing in its place is a regression the plan did not ask for; building the segments into the board's mobile carousel is a new surface the plan did not design. |
| "The ⌘J drawer keeps `Terminal | Tasks | Activity | Cron`." | Confirmed. In addition the drawer now opens on the operator's own route on desktop, its ⤢ control goes to the Operators board, and a desktop `?tab=` arrival opens the drawer on that segment. | Once the page is gone on desktop, "focus the page instead of opening the drawer" has no page to focus, ⤢ has no page to open, and the cron push link would otherwise land on a bare terminal. |

### Settled at intake

**1. Reserved names — `conductors` and `operators`, case-insensitive.**

- Lowercase plural slugs match how boards are named today (the default board is `main`) and read naturally in the URL. The labels "Conductors" and "Operators" are display only.
- Every character a slug could use is also valid in a user board name (`^[A-Za-z0-9_-]{1,32}$`), so no spelling avoids a collision by construction. Reserving the two names is therefore necessary, and the plan already calls them "reserved names".
- Case-insensitive, because a pinned board called `Operators` beside a built-in board labelled "Operators" is the confusion the reservation exists to prevent.

**2. A pre-made board cannot be renamed or deleted — true by construction, plus a fixed place in every list.**

- Boards have no rename or delete operation today. A pinned board exists while a pin carries its name. A built-in board has no pins, so nothing a user can do removes it, and there is nothing to rename.
- What remained to decide was list order. The two are fixed at the top and are outside `board_order`: not draggable, and no `Board: Move up/down` on their pages.

**3. Can other windows be pinned to a pre-made board? — No.**

- A window has exactly one pin session and therefore one board. A pin onto Operators would spend that window's only board on a view it does not belong to.
- A mixed board needs two kinds of pane on one page (some with unpin and reorder, some without) and an order that interleaves fractional keys with derived positions. That is a lot of surface for a case with a ready alternative: pin the operator's or Conductor's window to a board of your own, which works today (M2 pinned a window on `rk-daemon`).
- Allowing pins later is additive. Removing them later would strand pins.

**4. Where the two boards sit in the sidebar's Boards section — at the top, Conductors then Operators, above the pinned boards.**

- Fixed position means they never move as pinned boards come and go, which is the same no-layout-shift rule the section already follows for its hint.
- Conductors first follows the hierarchy: the Conductor places executions, operators run them.
- No separate sidebar section: the section-visibility rail, the panel's collapse state and the mobile drawer all apply unchanged.

### Not in this change

- `rk board show` and the MCP `board` tool do not list the built-in boards. They remain the pin door. Role carriers are already listable with `rk mux sessions --all` and `rk mux inventory`, and nothing in M1–M6 asks a board for them.
- Mobile's operator route and everything that depends on it (the `?tab=` segments, the `?from=` chip, the tongue, the cron push link on a phone).
- A "Start operator" or "Start Conductor" button on an empty board. The plan asks for help text. The drawer's existing Start affordance is untouched.
- More than one Conductor per machine, Conductor names, and anything between machines.
- Migrating pins that already use a reserved name (§ 2 describes what happens to them).
- The skill topic `rk skill conductor` (M6), cron delivery (M1, M5), the operator request template (M4).
- Guards on killing a role window from a board. The Kill row behaves as it does on any board, and the backend's existing protection rules for `rk-daemon` apply.

## Affected Memory

- `run-kit/ui/boards`: (modify) Built-in boards: the two definitions, role-derived membership from the sessions payload, the list surfaces, what the board page drops on a built-in board, the help text, isolated pane attach, reserved names, and the workspace-colour border with its precedence
- `run-kit/ui/quake-terminal`: (modify) The operator page becomes mobile-only; on desktop the drawer opens on the operator's own route, ⤢ opens the Operators board, and a `?tab=` arrival opens the drawer on that segment
- `run-kit/ui/routes-and-shell`: (modify) `?tab=` as page state on mobile only; the two built-in boards on `/board/$name`; the Host page BOARDS zone
- `run-kit/ui/sidebar`: (modify) The two built-in rows at the top of the Boards section and the section's default-open rule
- `run-kit/ui/keyboard-and-palette`: (modify) `Board: Switch to Conductors/Operators`; the board entries hidden on a built-in board; the drawer chord on the operator route
- `run-kit/ui/compose-and-bottom-bar`: (modify) The forced footer compose strip applies to the mobile operator page only; the in-tile dock returns on the desktop operator route
- `run-kit/ui/top-bar`: (modify) The board heading and switcher show built-in labels; the launcher's operator-route behaviour on desktop
- `run-kit/ui/updates-and-notifications`: (modify) Where the cron push link lands on desktop
- `run-kit/tmux-sessions`: (modify) Reserved board names in the pin contract: pin and reorder refuse, unpin accepts
- `run-kit/api-and-sockets`: (modify) `POST /api/boards/{name}/pin` and `/reorder` return 400 for a reserved name; `GET /api/boards` omits pin boards with a reserved name
- `run-kit/architecture/cli`: (modify) `rk board pin` and `reorder` refuse a reserved name
- `run-kit/mcp`: (modify) The `board` tool surfaces the same refusal
- `run-kit/conductor`: (modify) Where the Conductor appears in the dashboard

## Impact

- **Frontend, new:** `src/lib/builtin-boards.ts` (+ test), a one-shot board focus request (its own small module or beside the board hooks), `tests/e2e/builtin-boards.spec.ts`, `tests/demo/role-boards.demo.ts`.
- **Frontend, modified:** `src/hooks/use-boards.ts` (the role-derived entries hook), `src/components/board/board-page.tsx`, `board-pane.tsx`, `board-header.tsx`, `src/components/sidebar/boards-section.tsx`, `src/components/sidebar/pin-popover.tsx` (reserved-name check), `src/components/sidebar/index.tsx` only if the colour map is shared from there, `src/components/host-overview-page.tsx`, `src/app.tsx` (the `operatorPage` gate, the `?tab=` arrival, `Board: Switch to` entries), `src/components/quake-terminal.tsx`, `src/components/quake-launcher.tsx`, `src/components/top-bar.tsx` if the heading label is resolved there, and the tests named in § 5.
- **Backend, modified:** `internal/tmux/board.go` (+ test), `api/boards.go` (+ test). `cmd/rk/board.go` only if its help text describes pin targets.
- **Backend, new:** `tests/demo/role-boards.demo`.
- **Docs:** as § 7.
- **Not touched:** the relay (`api/terminals_ws.go` already supports `isolate`), `internal/sessions` (M3 already reports the role and the hidden flag), `internal/cron/push_url.go` (the link shape stays; the desktop frontend handles it), `internal/settings`, `app/desktop`, the router's route table, `rk conductor`, `rk operator`, `rk role`.
- **Constitution:** IV (no new route, no settings key; built-in boards ride `/board/$name`), V (every new action is in the palette: the two switch entries; the ⤢ control's action is reachable as `Board: Switch to Operators`), II (membership is derived from tmux through the sessions payload; nothing is stored), IX (no new endpoint or verb), § PR Evidence (web recording on both viewports, CLI transcript, Playwright coverage), § Test Intent Comments, § Toolkit Standards.
- **Other steps of the plan:** M6's end-to-end recording can show the Conductor and each new operator on these boards. Nothing in M1, M4 or M5 depends on this change.

## Open Questions

None blocking. The mobile question, the pin rules, the names and place, and the CLI listing were asked and answered (§ Origin). One decision was not asked and a reviewer may want to change it:

- **Workspace colour on every board pane**, not only on the two built-in boards. Narrowing it is a one-line gate in `BoardPane`'s caller.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Scope is M7 only: the two boards, the workspace-colour border, and the operator page's replacement. No skill topic, cron, operator-request or between-machine work | The request says "implement only the M7 section"; the plan gives the rest to M1–M6 and to the next plan | S:95 R:85 A:95 D:95 |
| 2 | Certain | The two boards are Conductors (role `conductor`) and Operators (role `operator`), and they ride the existing `/board/$name` route | The plan's Decisions table names both and says "filled by role"; Constitution IV fixes the route set | S:95 R:75 A:90 D:90 |
| 3 | Certain | Membership is derived in the frontend from the sessions payload; the backend board list and read stay pin-only | Asked — user chose "Dashboard only" over moving membership to the backend. The payload already carries `role` and hidden sessions and updates live; every pin consumer reads the backend list and would otherwise have to filter built-ins out | S:95 R:70 A:95 D:95 |
| 4 | Confident | A member is a window whose role equals the board's role exactly, on any attached tmux server; `operator-run` windows are not on the Operators board | "Filled by role" and one role per board; run windows are the operator's workers, not operators; any-server lookup matches how M3 finds the Conductor by role and lets tests use the rig's server | S:60 R:85 A:75 D:65 |
| 5 | Certain | Settle 1: the reserved names are `conductors` and `operators`, compared case-insensitively; pin and reorder refuse them in the storage layer, unpin accepts them | Asked — user confirmed the names, the case-insensitive match, the refusal on pin and reorder, and unpin as the way out. The storage layer covers HTTP, CLI and MCP in one place | S:95 R:65 A:95 D:95 |
| 6 | Confident | Settle 2: built-in boards cannot be renamed or deleted because boards have neither operation and a built-in board needs no pin to exist; they are fixed at the top of every list and outside `board_order` | The plan states the rule; the code confirms no rename or delete path exists (`internal/tmux/board.go`, `api/boards.go`) | S:75 R:80 A:85 D:75 |
| 7 | Certain | Settle 3: other windows cannot be pinned to a built-in board | Asked — user chose "No pins" over allowing pins beside the role members. One pin session per window means one board per window; pinning the role window to a board of your own already works | S:95 R:70 A:95 D:95 |
| 8 | Certain | Settle 4: the two boards are the first two rows of the sidebar's Boards section and of the Host page's Boards zone, Conductors then Operators, above the pinned boards, not draggable | Asked — user confirmed this over listing them after the pinned boards or Operators first. A fixed position follows the section's no-layout-shift rule | S:95 R:90 A:95 D:95 |
| 9 | Certain | Pins that already use a reserved name are left in tmux, dropped from the board list, and recoverable by re-pinning or `rk board unpin` | Asked — user chose "leave old ones" over renaming them to `operators-pinned`. `tmux.Pin` already re-stamps an existing pin session, so a re-pin recovers the window | S:95 R:75 A:95 D:95 |
| 10 | Confident | On a built-in board the page drops what is about pins (unpin button, drag reorder, the pin and move palette entries, `[Unpin instead]`) and keeps everything about panes; panes attach isolated | Follows from derived membership: there is no pin to remove and no order key to rewrite. `isolate` is the relay's existing answer for a tile that must not move its home session's pointer | S:60 R:80 A:80 D:70 |
| 11 | Confident | The help text names the start command per board and waits for every server's first sessions payload before showing | The plan gives the content; the wait avoids a false "nothing is running" on a cold load, the same loaded test the quake seam already applies | S:75 R:90 A:75 D:70 |
| 12 | Confident | The workspace colour applies to the idle border of every board pane, below the waiting seam and the focus border in precedence, resolved through `computeRowBorders` | The plan states the rule without limiting it; status signals stay full-strength per `ui/boards`; one rule beats a built-in special case and the gate is one line to narrow | S:50 R:90 A:60 D:50 |
| 13 | Certain | The operator page is removed on desktop and kept on mobile | Asked — user chose "Keep it on mobile" over removing it everywhere or moving the strip into the board. A phone has no drawer: the operator route is its only home for Tasks, Activity, the chat lane and the cron push link | S:95 R:70 A:95 D:95 |
| 14 | Certain | On desktop the operator tab is a plain terminal, the drawer opens on it as on any route, its ⤢ control opens the Operators board with that workspace's pane focused, and a `?tab=` arrival opens the drawer on that segment and drops the param | Asked — the option the user chose listed the plain terminal, the ⤢ target and the `?tab=` behaviour. Still the intake's own: the pane focus travels as a one-shot in-memory request with no search param, and the param is dropped by a replace navigation | S:85 R:85 A:80 D:80 |
| 15 | Certain | `rk board show` and the MCP `board` tool do not list the built-in boards; the only CLI change is the refusal on pin and reorder | Asked — user chose "Dashboard only". `rk mux sessions --all` and `rk mux inventory` already list role windows; adding a listing later is additive | S:95 R:85 A:95 D:95 |
| 16 | Certain | Evidence is a web recording on desktop and mobile with Before/After, a CLI transcript for the `rk board pin` refusal, and Playwright coverage; no test or demo touches a live daemon | The plan names `just demo`, desktop and mobile, before and after; the constitution requires a transcript for a CLI output change and forbids verification against a live instance | S:90 R:85 A:90 D:85 |
| 17 | Confident | No Control class changes, so no control-gallery baseline update; no shell recording, since no `app/desktop/src/` or shell-only path is touched | The border is on `BoardPane`, not on the Control primitive; the plan asks for baselines only "if any Control classes change"; both are re-checked during apply | S:60 R:90 A:70 D:70 |

17 assumptions (11 certain, 6 confident, 0 tentative, 0 unresolved).
