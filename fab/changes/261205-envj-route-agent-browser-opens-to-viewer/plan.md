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
The daemon MUST validate the target and calling pane/window, normalize through the present parser, and durably add or reuse the URL, expose the calling window's web surface and select its slot before acknowledging. A full strip MUST preserve its contents and still acknowledge the notification.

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

## Tasks

### Phase 1 — Core Implementation

- [x] T001 Implement the CLI, origin and pane lookup, shared validation, and GUI resolution in `app/backend/cmd/rk/browse.go`, `app/backend/cmd/rk/origin.go`, `app/backend/cmd/rk/gui_open.go`, `app/backend/cmd/rk/root.go` and `app/backend/internal/present/browse.go`. Cover routing and fallback in `app/backend/cmd/rk/browse_test.go` and update `app/backend/cmd/rk/gui_open_test.go`. <!-- R1 -->
- [x] T002 Add the marker-owned browser shims and startup wiring in `app/backend/cmd/rk/agent_setup.go` and `app/backend/cmd/rk/browser_shim.go`, with hermetic tests in `app/backend/cmd/rk/agent_setup_test.go` and `app/backend/cmd/rk/browser_shim_test.go`. <!-- R2 -->
- [x] T003 Add doctor diagnostics in `app/backend/cmd/rk/doctor.go` and cover the states in `app/backend/cmd/rk/doctor_test.go`. <!-- R3 -->
- [x] T004 Add the POST route and validated durable web update in `app/backend/api/router.go`, `app/backend/api/open_url.go`, `app/backend/api/windows.go`, `app/backend/api/windows_web.go`, `app/backend/cmd/rk/tab_web.go`, `app/backend/internal/present/present.go`, `app/backend/internal/tmux/pane_target.go` and `app/backend/internal/tmux/webtabs.go`, with coverage in `app/backend/api/open_url_test.go` and `app/backend/internal/tmux/webtabs_test.go`. <!-- R4 -->
- [x] T005 Add live-update fan-out and push fallback in `app/backend/api/sse.go` and `app/backend/api/open_url.go` and verify them in `app/backend/api/open_url_test.go`. <!-- R5 -->

### Phase 2 — Integration and Verification

- [x] T006 Wire the open notice, toast and palette in `app/frontend/src/app.tsx`, `app/frontend/src/contexts/session-context.tsx`, `app/frontend/src/hooks/use-agent-link-notice.ts` and `app/frontend/src/hooks/use-global-palette-actions.ts`. Cover the workflow in `app/frontend/src/hooks/use-agent-link-notice.test.tsx`, `app/frontend/tests/e2e/agent-browser-open.spec.ts` and `app/desktop/tests/e2e/agent-browser-open.spec.ts`. <!-- R6 -->
- [x] T007 Document `rk browse` in `docs/site/skill/display.md`, `app/backend/cmd/rk/skill/display.md`, `docs/specs/cli-layering.md` and `docs/specs/api.md`. Verify the scoped behavior and repository gates through just recipes. <!-- R7 -->

## Acceptance

### Functional Completeness

- [ ] A-001 R1: The browse verb derives the target from the calling pane's covering server and preserves original arguments on pass-through.
- [ ] A-002 R2: Consented setup installs the expected platform shims and updates the existing startup block in place.
- [ ] A-003 R3: Doctor explains each install state and the GUI command reaches the real opener.
- [ ] A-004 R4: The endpoint persists the URL, layout and selected slot before success.
- [ ] A-005 R5: A subscribed viewer receives one live notice and an unsubscribed server triggers a same-origin push.
- [ ] A-006 R6: Both the toast Show action and the palette action navigate to the calling tab.
- [ ] A-007 R7: Help, skill output and specs describe the published command and endpoint.

### Behavioral Correctness

- [ ] A-008 R2: Rerunning setup converges without duplicating the startup block or overwriting foreign files.
- [ ] A-009 R3: An explicit GUI open bypasses the installed xdg-open shim.
- [ ] A-010 R4: A repeated URL selects the existing slot and a full strip is left intact.

### Scenario Coverage

- [ ] A-011 R1: Tests exercise opener fallback and loop avoidance without a live tmux server.
- [ ] A-012 R5: Tests exercise subscribed and zero-subscriber notice delivery.
- [ ] A-013 R6: Tests cover navigation, the web engine's refusal fallback and native rendering.

### Edge Cases and Error Handling

- [ ] A-014 R2: The shim handles a temporarily unavailable rk executable and falls back if it stays unavailable.
- [ ] A-015 R3: Missing real xdg-open on a headless host is informational when the shim is healthy.
- [ ] A-016 R4: Full capacity produces a notification with the target link available.
- [ ] A-017 R1: Bare paths, opener flags and external schemes retain local opener behavior.

### Code Quality

- [ ] A-018: Naming, error handling and composition follow neighboring code.
- [ ] A-019: Existing tmux, present, push, toast and palette utilities are reused.
- [ ] A-020: Go subprocess calls use bounded contexts and argv slices.
- [ ] A-021: Closed sets use typed constants and validated boundaries where introduced.
- [ ] A-022: Frontend payload handling uses type narrowing.
- [ ] A-023: Durable reads and writes use tmux without a database or write-behind state.
- [ ] A-024: Changed behavior has colocated unit tests and Playwright coverage.
- [ ] A-025: Functions remain focused and named constants identify protocol values.
- [ ] A-026: Tmux operations stay under internal/tmux and live UI delivery uses the state stream.
- [ ] A-027: The viewer uses existing routes and settings.
- [ ] A-028: Comments explain invariants and cross-file contracts.

### Security

- [ ] A-029 R1: JavaScript and data URLs never reach any opener.
- [ ] A-030 R4: The daemon independently validates the pane, window, server and target before writing.
- [ ] A-031 R5: Push links remain on the viewer origin.

## Notes

PR evidence recordings belong to the sequencer.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Confident | A full strip includes the target in its notice. | The tab route cannot reveal a link that had no available slot. | S:70 R:85 A:85 D:70 |

1 assumption (0 certain, 1 confident, 0 tentative).
