# Plan: Disallow Group and Tab Creation in rk-daemon

**Change**: 261215-s32m-disallow-rk-daemon-group-tab-creation
**Intake**: `intake.md`

## Requirements

### Backend API: System-Workspace Creation Lockout

#### R1: Refuse Group, Tab, Riff, Fork, Reopen, Resume, and Server Creation on `rk-daemon`
The HTTP API SHALL reject any user creation mutation targeting the `rk-daemon` workspace (`server == "rk-daemon"`) with HTTP `403 Forbidden` and an actionable JSON error message directing the caller to create or use a regular workspace, before executing any tmux, git/worktree, or snapshot mutation. User workspaces marked `@rk_srv_protected 1` MUST NOT be rejected by this guard.

- **GIVEN** a request targets `server=rk-daemon` (or body `name: "rk-daemon"` for `POST /api/servers`)
- **WHEN** the client calls `POST /api/sessions`, `POST /api/sessions/{session}/windows`, `POST /api/riff`, `POST /api/windows/{windowId}/fork`, `POST /api/windows/closed/{id}/reopen`, `POST /api/windows/closed/{id}/resume`, or `POST /api/servers`
- **THEN** the server responds with `403 Forbidden` and an error explaining that `rk-daemon` is the system workspace
- **AND** no tmux session, tmux window, or worktree is created.

- **GIVEN** a regular user workspace `work` is marked protected (`@rk_srv_protected 1`)
- **WHEN** the client calls `POST /api/sessions?server=work` or `POST /api/sessions/main/windows?server=work`
- **THEN** the creation proceeds normally (not blocked by the `rk-daemon` guard).

### CLI & MCP: System-Workspace Creation Lockout

#### R2: Refuse User-Facing CLI & MCP Creation Targeting `rk-daemon`
User-facing CLI creation commands (`xk tab new`, `xk present --window`, `xk riff`, `xk operator`, `xk mux new`) MUST refuse when the resolved target server is `rk-daemon` — whether passed explicitly via `-L`/`--server`/positional arg or inherited implicitly from `$TMUX` — exiting non-zero with a clear actionable error message before touching tmux or creating worktrees. Because MCP tools (`riff`, `operator`, `new_server`) execute these CLI commands, they MUST inherit the refusal automatically. Internal/system creation paths (`internal/daemon/*`, `xk daemon`, `xk conductor`, `xk code-server`, `xk gui`, `xk openai-mcp`) and `xk present` without `--window` MUST remain unaffected.

- **GIVEN** the target server resolves to `rk-daemon` (via `-L rk-daemon`, positional `rk-daemon`, or `$TMUX` pointing at the `rk-daemon` socket)
- **WHEN** a user or MCP client runs `xk tab new`, `xk present --window`, `xk riff`, `xk operator`, or `xk mux new rk-daemon`
- **THEN** the command exits non-zero with an error stating that `rk-daemon` is the system workspace (and for `xk operator`, noting `xk conductor` for `rk-daemon` or a regular workspace for an operator)
- **AND** no tmux session, window, or worktree is created.

- **GIVEN** a user runs `xk present <target>` without `--window` inside a pane
- **WHEN** `presentAttach` attaches a web tab to the existing window
- **THEN** the command is not blocked by the new-tab creation lockout.

### Frontend UI: Hide & Steer Creation Affordances for `rk-daemon`

#### R3: Sidebar Creation Controls Hidden for `rk-daemon`
In the sidebar (`ServerCard`, `WorkFilterBar`, `SessionRow`, `RowFlyoutCard`, and `ServerGroup` empty state), all group/tab/agent/fork creation triggers targeting `DAEMON_SERVER` (`"rk-daemon"`) SHALL be hidden while remaining fully visible for regular workspaces (including user-protected `@rk_srv_protected` workspaces). Existing `rk-daemon` groups and tabs MUST remain viewable, selectable, attachable, and killable/closable.

- **GIVEN** `rk-daemon` and a regular protected workspace `work` are shown in the sidebar
- **WHEN** the user inspects `rk-daemon`'s server card, session rows, session cards, window flyout cards, or empty-group state
- **THEN** `New group`, inline `+` New tab, session-card `New tab`, `Spawn agent…`, `Fork`, `Fork in worktree`, and the empty-state create-group button are NOT rendered for `rk-daemon`
- **AND** those controls remain rendered and functional for `work`.

#### R4: Workspace Overview, `+ New` Split Button, and `NewSheet` Steer Away from `rk-daemon`
On the Workspace Overview page (`/rk-daemon`), in the top-bar `+ New` split button (`NewSplitButton` / `new-split.ts`), and in `NewSheetHost`, creation targeting `rk-daemon` SHALL NOT be offered; instead, the UI SHALL offer only `+ Workspace` / `"workspace"` level creation and clearly note on `/rk-daemon` that `rk-daemon` is the system workspace.

- **GIVEN** the user navigates to `/rk-daemon` or `/rk-daemon/$window`, or focuses an `rk-daemon` pane on a board
- **WHEN** the top-bar `+ New` control renders
- **THEN** it renders the plain `+ Workspace` button (no caret menu offering `IN rk-daemon` group/tab actions)
- **AND** on `/rk-daemon`, `SessionTiles` omits `+ New group` and shows a brief note that `rk-daemon` is the system workspace.

- **GIVEN** `NewSheetHost` opens while `server === "rk-daemon"`
- **WHEN** `availableLevels` is computed
- **THEN** only `["workspace"]` is available (`"tab"` and `"group"` are excluded).

#### R5: Command Palette, Keybindings, Host Overview, and Board Guards
Command palette actions, keyboard shortcuts, riff macros, board inline creation, and Host Overview port-opening SHALL NOT allow creating groups or tabs in `rk-daemon`.

- **GIVEN** the user is on `/rk-daemon`, `/rk-daemon/$window`, or a board focused on an `rk-daemon` pane
- **WHEN** the user opens the command palette (`Cmd+K`) or presses creation keybindings (`create-session`, `create-window`, `fork-window`, `fork-window-worktree`, `split-new-tab`, etc.)
- **THEN** group/tab/agent/fork/reopen creation entries are omitted from the palette and their shortcuts do not fire for `rk-daemon`, while `create-server` (`New workspace`) remains available.

- **GIVEN** the user is on Host Overview (`/`) and only `rk-daemon` exists (or `rk-daemon` is among the listed servers)
- **WHEN** listening services render "Open in tab"
- **THEN** `handleOpenInWindow` targets the first non-daemon workspace (`servers.find((s) => s.name !== DAEMON_SERVER)`), and disables "Open in tab" when no non-daemon workspace exists.

### Non-Goals

- Blocking pane splits inside existing `rk-daemon` windows — explicitly excluded per user direction; blocking groups and tabs is sufficient.
- Blocking creation in user-marked `@rk_srv_protected` workspaces — `@rk_srv_protected` remains a kill/reap protection mark only.
- Blocking raw `tmux -L rk-daemon new-window` invoked outside HexoKit — out of scope.
- Migrating or removing pre-existing user tabs in `rk-daemon` — existing tabs remain viewable and closable.

### Design Decisions

#### System-Workspace Creation Lockout Keyed on `rk-daemon`, Not `@rk_srv_protected`
**Decision**: Gate group/tab creation strictly on `server == "rk-daemon"` (`daemonServerName` / `daemon.ServerSocket` / `DAEMON_SERVER`), leaving `@rk_srv_protected` exclusively as a kill/reap guard.
**Why**: Users mark their own long-lived project workspaces as protected so `xk mux reap` and accidental kills cannot destroy them; blocking creation there would break daily use. `rk-daemon` is uniquely the system tmux server whose sibling services (`rk-daemon`, `rk-jobs`, `rk-code-server`, `rk-gui`, `rk-openai-mcp`, `rk-gh-hooks`, `_rk-conductor`) are created internally via `internal/daemon/*` and `cmd/xk/conductor.go`.
**Rejected**: Tying creation lockout to `protected == true`, which would lock users out of their own protected workspaces.
*Introduced by*: 261215-s32m-disallow-rk-daemon-group-tab-creation

#### HTTP `403 Forbidden` for System-Workspace Refusals
**Decision**: Return `403 Forbidden` from a shared helper (`rejectDaemonWorkspaceCreate`) across all creation endpoints (`sessions`, `windows`, `riff`, `fork`, `closed reopen/resume`, `servers`).
**Why**: Distinguishes a policy refusal (forbidden target workspace) from malformed input (`400 Bad Request`) and name collisions (`409 Conflict`), while keeping one consistent error message across routes.
**Rejected**: `400 Bad Request` (conflates policy with schema validation) and silent no-op (hides why the call failed).
*Introduced by*: 261215-s32m-disallow-rk-daemon-group-tab-creation

## Tasks

### Phase 1: Backend API Enforcement

- [x] T001 Add shared `rejectDaemonWorkspaceCreate(w http.ResponseWriter, server string) bool` helper in `app/backend/api/servers.go` (returning `403 Forbidden` when `server == daemonServerName`) and enforce it before any mutation in `handleServerCreate` (`app/backend/api/servers.go`), `handleSessionCreate` (`app/backend/api/sessions.go`), `handleWindowCreate` (`app/backend/api/windows.go`), `handleRiffSpawn` (`app/backend/api/riff.go`), `handleWindowFork` (`app/backend/api/fork.go`), and `handleClosedReopen` / `handleClosedResume` (`app/backend/api/closed.go`) <!-- R1 -->
- [x] T002 Add Go unit tests verifying `403 Forbidden` (with zero tmux/worktree side effects) for `rk-daemon` and continued allowance for non-daemon (including protected) servers across `app/backend/api/servers_test.go`, `sessions_test.go`, `windows_test.go`, `riff_test.go`, `fork_test.go`, and `closed_test.go` <!-- R1 -->

### Phase 2: CLI & MCP Enforcement

- [x] T003 Add `rk-daemon` creation refusal (exit non-zero, actionable stderr, zero tmux/worktree side effects) in `resolveLandingSession` (`app/backend/cmd/xk/tab_new.go`, covering `xk tab new`, `xk present --window`, and autopilot spawns), `runRiff` (`app/backend/cmd/xk/riff.go`, covering `-L rk-daemon`, implicit `$TMUX`, and MCP `riff`), `runOperator` (`app/backend/cmd/xk/operator.go`, covering `-L rk-daemon`, implicit `$TMUX`, and MCP `operator`), and `runMuxNew` (`app/backend/cmd/xk/mux_new.go`, covering `xk mux new rk-daemon` and MCP `new_server`) <!-- R2 -->
- [x] T004 Add Go unit tests for `rk-daemon` refusals (both explicit flag/arg and implicit `$TMUX` where applicable, plus `xk present` without `--window` still allowed) in `app/backend/cmd/xk/tab_new_test.go`, `present_test.go`, `riff_test.go`, `operator_test.go`, and `mux_new_test.go` <!-- R2 -->

### Phase 3: Frontend UI Enforcement

- [x] T005 [P] Hide sidebar creation controls for `DAEMON_SERVER` in `app/frontend/src/components/sidebar/server-card.tsx`, `app/frontend/src/components/sidebar/work-filter-bar.tsx`, `app/frontend/src/components/sidebar/session-row.tsx`, `app/frontend/src/components/sidebar/row-flyout-card.tsx`, and `app/frontend/src/components/sidebar/index.tsx` (omit `New group`, inline `+` New tab, session-card `New tab` / `Spawn agent…`, `Fork` / `Fork in worktree`, and empty-state create-group button for `rk-daemon`, keeping them for regular/protected workspaces) <!-- R3 -->
- [x] T006 [P] Update `app/frontend/src/lib/new-split.ts`, `app/frontend/src/components/new-split-button.tsx`, `app/frontend/src/components/new-sheet-host.tsx`, and `app/frontend/src/components/session-tiles/session-tiles.tsx` (plus caller in `app/frontend/src/app.tsx`) so `rk-daemon` routes render plain `+ Workspace`, restrict `NewSheetHost` to `["workspace"]`, and hide `+ New group` on `/rk-daemon` with a brief system-workspace note <!-- R4 -->
- [x] T007 [P] Update `app/frontend/src/app.tsx`, `app/frontend/src/components/host-overview-page.tsx`, and `app/frontend/src/components/board/board-page.tsx` to omit group/tab/agent/fork/reopen palette actions & guard shortcuts/macros when targeting `DAEMON_SERVER`, guard board creation handlers, and filter `DAEMON_SERVER` out of Host Overview's "Open in tab" target selection (disabling when only `rk-daemon` exists) <!-- R5 -->

### Phase 4: Frontend Tests, E2E & Verification

- [x] T008 Add/update Vitest unit tests covering `new-split.test.ts`, `new-split-button.test.tsx`, `new-sheet-host.test.tsx`, sidebar components, `session-tiles`, `host-overview-page`, and palette gating for `rk-daemon` vs regular protected workspaces <!-- R3, R4, R5 -->
- [x] T009 Add Playwright e2e coverage (with Constitution-compliant JSDoc intent comments) verifying `rk-daemon` hides group/tab creation controls while regular workspaces keep them, and create PR-evidence demo specs (`app/backend/tests/demo/rk-daemon-no-create.demo` and `app/frontend/tests/demo/rk-daemon-no-create.demo.ts`), then run `just lint`, `just test`, and `just build` <!-- R1, R2, R3, R4, R5 -->

## Execution Order

- T001 blocks T002
- T003 blocks T004
- T005, T006, T007 are parallelizable and block T008 and T009

## Acceptance

### Functional Completeness

- [x] A-001 R1: `POST /api/sessions`, `POST /api/sessions/{session}/windows`, `POST /api/riff`, `POST /api/windows/{windowId}/fork`, `POST /api/windows/closed/{id}/reopen`, `POST /api/windows/closed/{id}/resume`, and `POST /api/servers` return `403 Forbidden` with an actionable error message when targeting `rk-daemon`, without mutating tmux or worktrees
- [x] A-002 R2: `xk tab new`, `xk present --window`, `xk riff`, `xk operator`, and `xk mux new` refuse `rk-daemon` (explicit flag/arg or implicit `$TMUX`) with non-zero exit and clear stderr message before any mutation
- [x] A-003 R3: Sidebar omits `New group`, `+` New tab, session-card `New tab` / `Spawn agent…`, `Fork` / `Fork in worktree`, and empty-state create-group CTA for `rk-daemon`
- [x] A-004 R4: `+ New` split button falls back to plain `+ Workspace` on `rk-daemon` routes/focused board pane, `NewSheetHost` restricts `rk-daemon` to `["workspace"]`, and `/rk-daemon` `SessionTiles` hides `+ New group` with a brief system-workspace note
- [x] A-005 R5: Command palette and keybindings omit/block group/tab/agent/fork/reopen creation when targeting `rk-daemon` (keeping `create-server`), board creation callbacks guard against `rk-daemon`, and Host Overview "Open in tab" skips `rk-daemon` and disables when no regular workspace exists

### Behavioral Correctness

- [x] A-006 R1: User workspaces marked `@rk_srv_protected 1` continue to allow creating groups, tabs, riffs, and forks through API, CLI, and UI
- [x] A-007 R2: `xk present <target>` without `--window` and internal/system daemon creation paths (`internal/daemon/*`, `xk conductor`, etc.) remain unaffected
- [x] A-008 R3: Existing `rk-daemon` groups and tabs remain viewable, selectable, attachable, and closable/killable, and splitting panes inside existing `rk-daemon` windows is not blocked

### Scenario Coverage

- [x] A-009 R1: Go unit tests exercise all 7 HTTP endpoints against `rk-daemon` and a regular protected server
- [x] A-010 R2: Go unit tests exercise `xk tab new`, `xk present --window` (and without `--window`), `xk riff`, `xk operator`, and `xk mux new` against `rk-daemon`
- [x] A-011 R3: Vitest and Playwright e2e tests verify `rk-daemon` UI surfaces hide creation affordances while regular workspaces retain them, and e2e specs include Constitution-required JSDoc Proves/Steps comments

### Edge Cases & Error Handling

- [x] A-012 R2: Implicit `$TMUX` pointing at the `rk-daemon` socket is refused in `xk tab new`, `xk present --window`, `xk riff`, and `xk operator` even when `-L` is omitted
- [x] A-013 R5: Host Overview with only `rk-daemon` running disables "Open in tab" and never calls `createSession`/`createWindow` on `rk-daemon`

### Code Quality

- [x] A-014 Pattern consistency: New code follows surrounding Go and TypeScript/React patterns, reuses existing constants (`daemonServerName` / `daemon.ServerSocket` / `DAEMON_SERVER`), and passes `just lint`, `just test`, and `just build`
- [x] A-015 No unnecessary duplication: API refusal uses one shared helper (`rejectDaemonWorkspaceCreate`) and CLI tab/present/autopilot refusal shares `resolveLandingSession`
- [x] A-016 Verification & PR Evidence: `app/backend/tests/demo/rk-daemon-no-create.demo` and `app/frontend/tests/demo/rk-daemon-no-create.demo.ts` exist and produce clean evidence on the throwaway rig

## Notes

- Check items as you review: `- [x]`
- All acceptance items must pass before `/fab-continue` (hydrate)
- If an item is not applicable, mark checked and prefix with **N/A**: `- [x] A-NNN **N/A**: {reason}`

## Deletion Candidates

- None — this change adds new functionality without making existing code redundant

## Deferred Findings

- scope — `app/backend/api/operator_start.go:157` — `POST /api/operator/start?server=rk-daemon` currently runs `FetchSessions` and spawns `xk operator -L rk-daemon --json` (which fails with `ExitPrecondition` and returns `502 Bad Gateway`); gating `handleOperatorStart` with `rejectDaemonWorkspaceCreate` would return `403 Forbidden` directly without spawning a subprocess.
- scope — `app/frontend/src/components/quake-terminal.tsx:1166` and `app/frontend/src/hooks/use-global-palette-actions.ts:512` — `Start operator` in the quake terminal drawer and `Operator: Start operator` in the global command palette remain visible when `quakeCtx.server === "rk-daemon"` and no operator exists, surfacing the CLI refusal error on click; hiding/omitting them for `DAEMON_SERVER` (or steering to `xk conductor`) would match the rest of the `rk-daemon` UI gating.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Guard `POST /api/servers` and `xk mux new` against `"rk-daemon"` alongside group/tab endpoints | Prevents creating or colliding with the reserved daemon socket via user creation paths | S:85 R:95 A:90 D:90 |
| 2 | Confident | Place CLI tab-landing guard directly in `resolveLandingSession` (`tab_new.go`) | Covers `xk tab new`, `xk present --window`, and `operator_autopilot.go` in one spot before any tmux call | S:80 R:90 A:90 D:85 |
| 3 | Confident | Keep `POST /api/windows/closed/{id}/dismiss` allowed on `rk-daemon` while blocking `/reopen` and `/resume` | Dismissing a stale closed-window record removes metadata without creating any window | S:80 R:95 A:95 D:90 |

3 assumptions (1 certain, 2 confident, 0 tentative).
