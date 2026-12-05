# Plan: Route Agent Browser Opens to the Viewer

**Change**: 261205-envj-route-agent-browser-opens-to-viewer
**Intake**: [intake.md](intake.md)

## Requirements

### Run Kit Browser Shim and CLI

#### R1 — URL routing and opener fallback
`rk browse` MUST derive the calling pane's socket, window, server and covering origin per call. It MUST accept one HTTP, HTTPS, local file URL or `:PORT` as a routing target and refuse JavaScript and data URLs. Outside a covered pane, for non-routable arguments, or when the daemon is unreachable, it MUST process-replace itself with the real platform opener, skipping installed and relocated shims and preserving argv.

- **GIVEN** a covered pane with a reachable daemon
- **WHEN** an agent opens `http://localhost:4321/`
- **THEN** the request targets the calling window and its URL normalizes to the existing proxy route.

#### R2 — Managed opener installation
`rk agent setup` MUST consent-gate both new managed shims and the shared startup block, install `xdg-open` on Linux only, preserve marker ownership, repair modes, and remove its own artifacts on uninstall. Both scripts MUST probe the embedded absolute rk path and fall back to the platform opener when it is unavailable.

- **GIVEN** a consented upgrade on Linux
- **WHEN** setup updates the existing marker-owned block
- **THEN** new shells resolve `BROWSER=rk-browser` and `xdg-open` through the shims directory.

#### R3 — Diagnostics and explicit GUI opening
Doctor MUST report ownership, permissions, the embedded rk path, and shell resolution. A missing real opener on a headless host MUST remain informational. `rk gui open` MUST resolve past the shim.

- **GIVEN** installed shims and a stale shell
- **WHEN** doctor checks `BROWSER` and PATH
- **THEN** it reports the relevant shell or PATH fix.

### Run Kit API and Push

#### R4 — Durable web-strip update
The daemon MUST validate the target and calling pane/window, normalize through the present parser, and durably add or reuse the URL, expose the calling window's web surface and select its slot before acknowledging. A full strip MUST preserve its contents and still acknowledge the notification. The writers this change performs or coordinates with — web-strip add/show/select/remove (CLI `rk tab web`, `rk present`, the open-url endpoint and the web verb handlers), layout edits through the options API and `rk tab layout`, borrow/return, and the options API's operator-role write and move — MUST serialize on one per-server mutation lock held only across the tmux read-modify-write and released before caller output or viewer wakes; lock holders MUST read window layouts from tmux alone; waiters MUST be served in arrival order within a process. When the calling window's web surface is on loan to another tab, showing a page MUST take it back. Stored targets keep the browser fragment (including a trailing `;`, which tmux option writes escape); a file URL's query is not kept, because present serves files by path and owns their query for its cache-buster. Taking a lent web surface back writes home first, then clears every holder, in one chained tmux call. Writers outside this set (the `rk role` CLI, legacy option migration, window creation and snapshot/closed-window/cron replay) are pre-existing and out of scope.

- **GIVEN** an existing URL or a strip at capacity
- **WHEN** the pane opens the existing URL or a new URL, respectively
- **THEN** the existing slot is shown or the full-strip notification is emitted.

#### R5 — Viewer notice and push fallback
The live-update stream MUST announce the server, window, tab name and target host. With zero subscribers to the target server, the daemon MUST send a push with a same-origin tab route.

- **GIVEN** a target server with zero live-update subscribers
- **WHEN** a routable open is handled
- **THEN** the daemon queues a push naming the target and linking to its tab.

### Run Kit Viewer

#### R6 — Cross-tab navigation
The viewer MUST show the existing actionable toast for another tab and expose the same navigation through the command palette. A viewer on the calling tab uses the existing state and web surface. Web and desktop viewers MUST use their existing engines and framing behavior.

- **GIVEN** a viewer on a different tab
- **WHEN** the viewer receives an open notice
- **THEN** the toast and palette action navigate to the calling tab.

### Run Kit Documentation

#### R7 — Discoverability
CLI help, the rk display skill topic and the API and CLI specs MUST document the opener contract and the macOS limit.

- **GIVEN** an agent reading `rk skill display`
- **WHEN** it looks up browser opens
- **THEN** it can identify the routing destination and fallback behavior.

### Design Decisions

#### One mutation lock per tmux server
**Decision**: The writers R4 lists take one lock per server (`tmux.LockServerMutations`; `LockWebTabs` and `LockLayoutTransfer` are thin wrappers): an in-process one-slot channel per server that hands the slot to blocked goroutines in arrival order, then an exclusive `flock` on one of 256 striped files under the socket dir for cross-process exclusion. Re-entry is by the returned context.
**Why**: The critical sections are millisecond tmux writes, so per-server serialization is cheap, and a single lock has no lock order — no inversion, no reader/writer starvation between edit kinds, no admission layer.
**Rejected**: Per-window locks plus a shared/exclusive server gate and admission locks (three review rounds each produced a new ordering or starvation defect: lost appends across ID spellings, an open starved behind transfers, a role/move interleaving).
*Introduced by*: 261205-envj-route-agent-browser-opens-to-viewer

## Tasks

### Phase 1 — Core Implementation

- [x] T001 Implement the CLI, origin and pane lookup, shared validation, and GUI resolution in `app/backend/cmd/rk/browse.go`, `app/backend/cmd/rk/origin.go`, `app/backend/cmd/rk/gui_open.go`, `app/backend/cmd/rk/root.go` and `app/backend/internal/present/browse.go`. Cover routing and fallback in `app/backend/cmd/rk/browse_test.go` and update `app/backend/cmd/rk/gui_open_test.go`. <!-- R1 --> <!-- rework: fragment dropped on loopback normalization; loopback widening beyond proxy reach; browse help macOS limit -->
- [x] T002 Add the marker-owned browser shims and startup wiring in `app/backend/cmd/rk/agent_setup.go` and `app/backend/cmd/rk/browser_shim.go`, with hermetic tests in `app/backend/cmd/rk/agent_setup_test.go` and `app/backend/cmd/rk/browser_shim_test.go`. <!-- R2 --> <!-- rework: ownership check matches marker inside script body; dangling user symlink replaced -->
- [x] T003 Add doctor diagnostics in `app/backend/cmd/rk/doctor.go` and cover the states in `app/backend/cmd/rk/doctor_test.go`. <!-- R3 --> <!-- rework: doctor ignores shim executable mode -->
- [x] T004 Add the POST route and validated durable web update in `app/backend/api/router.go`, `app/backend/api/open_url.go`, `app/backend/api/windows.go`, `app/backend/api/windows_web.go`, `app/backend/cmd/rk/tab_web.go`, `app/backend/internal/present/present.go`, `app/backend/internal/tmux/pane_target.go` and `app/backend/internal/tmux/webtabs.go`, with coverage in `app/backend/api/open_url_test.go` and `app/backend/internal/tmux/webtabs_test.go`. Each writer R4 lists (including `app/backend/cmd/rk/tab_layout.go`, borrow/return in `app/backend/api/layout_borrow.go` and `applyWindowOptions`) takes the single per-server mutation lock in `app/backend/internal/tmux/webtab_lock.go` only across its tmux read-modify-write and releases it before caller output or daemon wakes. <!-- R4 --> <!-- rework: web-tab slot allocation races CLI writers; legacy @rk_win_url slot not materialized on append; daemon-wide options lock too broad --> <!-- rework: cycle 2: lock keyed by non-canonical window id; legacy slot materialization drops migrated root; layout borrow/return races open; file fragment not refreshed on reuse --> <!-- rework: cycle 3 (revise plan): lock scope — tab_layout holds locks across stdout/daemon wake; exclusive transfer starvation --> <!-- rework: manual (revise requirements): replaced window/server/admission locks with one per-server mutation lock; role write + operator move under it --> <!-- rework: manual 5 (revise requirements): file URL query not kept; trailing ';' escaped in tmux option writes --> <!-- rework: manual 4: raw query filter keeps ';' fields; stored layouts trimmed like the viewer; reclaim comment; api.md contract --> <!-- rework: manual 3: caller v dropped; legacy iframe lens in tmux-only read; CLI tab layout uses tmux-only read; reclaim from every holder, home written first in one chain --> <!-- rework: manual 2 (revise requirements): R4 scoped to this change's writers; borrowed web surface reclaimed on show; tmux-only window reads under the lock; file URL query kept; canonical window IDs; lock registry refcount + cancellation recheck -->
- [x] T005 Add live-update fan-out and push fallback in `app/backend/api/sse.go` and `app/backend/api/open_url.go` and verify them in `app/backend/api/open_url_test.go`. <!-- R5 --> <!-- rework: push body can exceed Web Push record budget and send error is dropped -->

### Phase 2 — Integration and Verification

- [x] T006 Wire the open notice, toast and palette in `app/frontend/src/app.tsx`, `app/frontend/src/contexts/session-context.tsx`, `app/frontend/src/hooks/use-agent-link-notice.ts` and `app/frontend/src/hooks/use-global-palette-actions.ts`. Cover the workflow in `app/frontend/src/hooks/use-agent-link-notice.test.tsx`, `app/frontend/tests/e2e/agent-browser-open.spec.ts` and `app/desktop/tests/e2e/agent-browser-open.spec.ts`. <!-- R6 --> <!-- rework: agent-browser-open e2e flaky (2/3 failures under repeat) -->
- [x] T007 Document `rk browse` in `docs/site/skill/display.md`, `app/backend/cmd/rk/skill/display.md`, `docs/specs/cli-layering.md` and `docs/specs/api.md`. Verify the scoped behavior and repository gates through just recipes. <!-- R7 --> <!-- rework: api.md and cli-layering.md omit the macOS /usr/bin/open limit; stray blank line in cli-layering table -->

## Acceptance

### Functional Completeness

- [x] A-001 R1: The browse verb derives the target from the calling pane's covering server and preserves original arguments on pass-through.
- [x] A-002 R2: Consented setup installs the expected platform shims and updates the existing startup block in place.
- [x] A-003 R3: Doctor explains each install state and the GUI command reaches the real opener. **Review:** Doctor checks the managed shim’s own execute bits before PATH resolution and gives a chmod repair (app/backend/cmd/rk/doctor.go:1141).
- [x] A-004 R4: The endpoint persists the URL, layout and selected slot before success; the writers R4 lists serialize on one per-server lock held only across the tmux write with tmux-only reads, waiters are served in arrival order, caller output, daemon wakes and transfers cannot stall or overtake an open, and an open on a tab whose web surface is on loan shows the page at home. **Review.** A real open stored and selected the file slot with its generated cache-buster and preserved `#plot;` on refresh. The borrowed surface returned home, including from a padded holder layout (`open_url.go:116`, `tmux.go:3199`, `away.go:163`).
- [x] A-005 R5: A subscribed viewer receives one live notice and an unsubscribed server triggers a same-origin push. **Review:** The push preview bounds the host, tab and link before encoding. The full-strip payload-budget test checks the JSON size, and push delivery records send failures (app/backend/api/open_url_test.go:141 and app/backend/internal/push/send.go:107).
- [x] A-006 R6: Both the toast Show action and the palette action navigate to the calling tab. **Review:** The fixture linked the resolved tmux executable into its temporary bin. The installed opener ran in a covered pane and both navigation actions reached the caller in all five repetitions with retries disabled (app/frontend/tests/e2e/agent-browser-open.spec.ts:53 and :89).
- [x] A-007 R7: Help, skill output and specs describe the published command and endpoint. **Review:** The browse help, display topic and both specs describe direct /usr/bin/open calls on macOS (app/backend/cmd/rk/browse.go:42, docs/site/skill/display.md, docs/specs/api.md:327 and docs/specs/cli-layering.md:63).

### Behavioral Correctness

- [x] A-008 R2: Rerunning setup converges without duplicating the startup block or overwriting foreign files. **Review:** Installation and removal check the marker on line two of a regular file. TestManagedBrowserShimRequiresOwnedRegularEntry covers a changed header, a dangling symlink and a symlink to a managed file (app/backend/cmd/rk/browser_shim_test.go:123).
- [x] A-009 R3: An explicit GUI open bypasses the installed xdg-open shim.
- [x] A-010 R4: A repeated URL selects the existing slot and a full strip is left intact. **Review.** Changing the caller's file query reused slot 1, including at capacity. Changing the fragment produced a separate slot when space was available and preserved the entire strip when it was full (`open_url.go:116`, `webtabs.go:246`).

### Scenario Coverage

- [x] A-011 R1: Tests exercise opener fallback and loop avoidance without a live tmux server.
- [x] A-012 R5: Tests exercise subscribed and zero-subscriber notice delivery.
- [x] A-013 R6: Tests cover navigation, the web engine's refusal fallback and native rendering.

### Edge Cases and Error Handling

- [x] A-014 R2: The shim handles a temporarily unavailable rk executable and falls back if it stays unavailable.
- [x] A-015 R3: Missing real xdg-open on a headless host is informational when the shim is healthy.
- [x] A-016 R4: Full capacity produces a notification with the target link available. **Review.** With all 16 slots occupied, opening a new fragment returned `shown=false`. The HTTP receipt and viewer notice included the complete original file URL, with its query and trailing semicolon. The active slot stayed selected (`open_url.go:100`).
- [x] A-017 R1: Bare paths, opener flags and external schemes retain local opener behavior.

### Code Quality

- [x] A-018: Naming, error handling and composition follow neighboring code.
- [x] A-019: Existing tmux, present, push, toast and palette utilities are reused.
- [x] A-020: Go subprocess calls use bounded contexts and argv slices.
- [x] A-021: Closed sets use typed constants and validated boundaries where introduced. **N/A**: The change adds no domain enum.
- [x] A-022: Frontend payload handling uses type narrowing.
- [x] A-023: Durable reads and writes use tmux without a database or write-behind state.
- [x] A-024: Changed behavior has colocated unit tests and Playwright coverage.
- [x] A-025: Functions remain focused and named constants identify protocol values.
- [x] A-026: Tmux operations stay under internal/tmux and live UI delivery uses the state stream.
- [x] A-027: The viewer uses existing routes and settings.
- [x] A-028: Comments explain invariants and cross-file contracts.

### Security

- [x] A-029 R1: JavaScript and data URLs never reach any opener.
- [x] A-030 R4: The daemon independently validates the pane, window, server and target before writing.
- [x] A-031 R5: Push links remain on the viewer origin.

## Notes

PR evidence recordings belong to the sequencer.

## Deletion Candidates

- `app/backend/cmd/rk/tab_layout.go:213` — `tabServerWindows` now only forwards its arguments. Its single caller can invoke `tmux.ListServerWindowLayouts` directly.

## Deferred Findings

- scope — `app/backend/cmd/rk/role.go:136,164` — The `rk role` / `rk operator` CLI role clear and promotion bypass the server mutation lock, so they can interleave with the options API's role write and move. Pre-existing writer (no lock before this change); follow-up: take `tmux.LockServerMutations` across the radio clear, role write and moves.
- scope — `app/backend/internal/tmux/legacy_options.go:233,256` — Legacy option migration reads and copies protected options (layout, web root, role) without the lock. Pre-existing; follow-up: lock each window's read/copy/unset.
- scope — `app/backend/api/windows.go:120`, `app/backend/internal/snapshot/reopen.go:135`, `snapshot/restore.go:257`, `api/closed.go:304`, `cmd/rk/cron_respawn_session.go:173` — Window creation and snapshot/closed-window/cron replay write protected options without the lock. Pre-existing; follow-up: coordinate creation-time and replay writes with the server lock.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Confident | A full strip includes the target in its notice. | The tab route cannot reveal a link that had no available slot. | S:70 R:85 A:85 D:70 |

1 assumption (0 certain, 1 confident, 0 tentative).
