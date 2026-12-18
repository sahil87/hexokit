# Plan: RelayMux In-Place Cross-Session Switch & `?relay=legacy` Toggle (H3)

**Change**: 261218-xyr4-relay-mux-in-place-switch
**Intake**: `intake.md`

## Requirements

### Frontend Terminal Relay: `RelayMux` (`app/frontend/src/lib/relay-mux.ts`)

#### R1: `?relay=legacy` WebSocket URL pass-through and tab-scoped latch
`RelayMux` SHALL inspect `window.location.search` (guarding against missing/non-string `search` in stubbed environments) when constructing the `/ws/terminals` WebSocket URL. When the `relay` query parameter equals `"legacy"`, `terminalsSocketURL()` MUST append `?relay=legacy` (`ws(s)://<host>/ws/terminals?relay=legacy`). Once a `RelayMux` instance observes `relay=legacy`, it SHALL latch that override for the lifetime of that instance so subsequent reconnects continue passing `?relay=legacy` even if SPA navigation clears `window.location.search`. Any other or absent `relay` parameter MUST connect to bare `/ws/terminals`.

- **GIVEN** a browser tab opened at `http://localhost:3000/default/1?relay=legacy`
- **WHEN** `RelayMux` opens `/ws/terminals` and later reconnects after SPA navigation clears `window.location.search` to `""`
- **THEN** both the initial WebSocket and the reconnected WebSocket target `ws://localhost:3000/ws/terminals?relay=legacy`

- **GIVEN** a browser tab with no `?relay` query parameter (or `?relay=other`) or a test stubbing `window.location = { protocol, host }`
- **WHEN** `RelayMux` connects
- **THEN** it connects to `ws(s)://<host>/ws/terminals` without throwing

#### R2: Per-stream `mux` capability tracking on `RelayStream`
`RelayStream` SHALL expose a read-only `mux: boolean` property backed by `StreamState.mux` (defaulting to `false`). When `RelayMux` handles an inbound `{"op":"opened","id":<id>,"mux"?:<bool>}` control frame, it MUST set `s.mux = msg.mux === true` strictly before invoking `s.onOpened?.()`. On a socket-level close (`ws.onclose`) or stream suspension (`suspendLiveStreams()`), `RelayMux` MUST reset `s.mux = false` for affected streams.

- **GIVEN** a live `RelayStream` before any `opened` frame arrives
- **WHEN** `stream.mux` is read
- **THEN** it returns `false`
- **WHEN** the server sends `{"op":"opened","id":1,"mux":true}`
- **THEN** `stream.mux` is `true` inside the `onOpened` callback and afterward
- **WHEN** the WebSocket drops (`ws.onclose`) or the stream suspends (`suspendLiveStreams`)
- **THEN** `stream.mux` resets to `false` until a subsequent `opened` frame arrives with `mux: true`

- **GIVEN** a live `RelayStream` connected to a legacy PTY server
- **WHEN** the server sends `{"op":"opened","id":1}` (without `"mux": true`)
- **THEN** `stream.mux` remains `false`

#### R3: In-place `switchWindow` control op on `RelayStream`
`RelayMux` SHALL export `SwitchStreamOpts` (`{ windowId: string; cols: number; rows: number; isolate?: boolean; noSelect?: boolean }`) and expose `switchWindow(opts: SwitchStreamOpts): void` on `RelayStream`. Calling `switchWindow` MUST update the stream's stored `opts` (`windowId`, `cols`, `rows`, and `isolate` when provided) so future reconnects or suspension resumes re-open the switched-to window. When the stream is not suspended, `switchWindow` MUST emit `{"op":"switch","id":<id>,"server":<s.opts.server>,"windowId":<windowId>,"cols":<cols>,"rows":<rows>}` (including `"isolate": true` only when truthy and `"noSelect": true` only when truthy) via `sendControl`. When the stream is suspended, `switchWindow` MUST update `s.opts` without sending a wire frame.

- **GIVEN** an open, non-suspended `RelayStream` (id `1`, server `"default"`, window `"@1"`)
- **WHEN** `stream.switchWindow({ windowId: "@9", cols: 120, rows: 40 })` is called
- **THEN** `RelayMux` sends `{"op":"switch","id":1,"server":"default","windowId":"@9","cols":120,"rows":40}` on the existing WebSocket without sending `close` or `open`
- **AND** if the WebSocket subsequently drops and reconnects, the re-issued `open` targets `windowId: "@9"`, `cols: 120`, `rows: 40`

- **GIVEN** a suspended `RelayStream`
- **WHEN** `stream.switchWindow({ windowId: "@9", cols: 100, rows: 30, isolate: true })` is called
- **THEN** no wire frame is sent while suspended
- **AND** on `visible` resume, the re-issued `open` targets `windowId: "@9"`, `cols: 100`, `rows: 30`, `isolate: true`, `noSelect: true`

### Frontend Terminal Component: `TerminalClient` (`app/frontend/src/components/terminal-client.tsx`)

#### R4: In-place cross-session switch fast path with preserved deferred-reset and fallback invariants
In `TerminalClient`'s session-identity watcher (`[sessionName, server, windowId]`), on a same-server `resolved → different resolved` session transition (`servedSession && servedSession !== sessionName && server === connectedServerRef.current`), when `streamRef.current?.mux === true`:
- `TerminalClient` MUST call `stream.switchWindow({ windowId, cols, rows, isolate })` (falling back to `80×24` if `xtermRef.current` is unavailable) in place instead of incrementing `connectionEpoch` (zero stream `close` / `open` churn).
- `TerminalClient` MUST clear `pendingClearRef.current = false` immediately and update `connectedWindowIdRef.current = windowId` so no stale pre-`opened` chunk from the outgoing window can consume a ride clear.
- When the backend's `opened` control frame arrives ahead of the new window's first data frame, `TerminalClient`'s existing `stream.onOpened` handler MUST discard any stale buffered `binaryBuffers`, cancel any pending `flushRafId`, and arm `pendingReset = true`, so `terminal.reset()` runs once immediately before the new window's first write (same tick on immediate path, same rAF on coalesced path).
- When `streamRef.current?.mux` is `false` (legacy PTY, `?relay=legacy`, pre-`opened`, disconnected), `TerminalClient` MUST continue bumping `connectionEpoch` (teardown + fresh `open`).
- Same-session rides (`servedSession === sessionName`), cross-server switches (`server !== connectedServerRef.current`), cold deep-link absorption (`"" → resolved`), loss-of-identity probes (`resolved → ""`), and unresolved `windowId` changes MUST keep their existing behavior unchanged.

- **GIVEN** a `TerminalClient` mounted on `("default", "sessA", "@1")` whose live stream received `opened` with `mux: true`
- **WHEN** props update to `("default", "sessB", "@5")` with `clearOnRide: true`
- **THEN** `stream.switchWindow({ windowId: "@5", cols, rows, isolate })` is called once, `stream.close()` is NOT called, and `relayMux.openStream` is NOT called again
- **AND** any pre-`opened` chunk arriving before `opened` does NOT invoke `terminal.clear()`
- **AND** when `opened` arrives, stale unflushed buffers from `@1` are discarded, `pendingReset` is armed, and `terminal.reset()` runs immediately before `@5`'s first write

- **GIVEN** a `TerminalClient` mounted on `("default", "sessA", "@1")` whose live stream received `opened` with `mux: false` (or omitted)
- **WHEN** props update to `("default", "sessB", "@5")`
- **THEN** `stream.switchWindow` is NOT called, the old stream is closed, and a fresh stream is opened for `@5`

- **GIVEN** a `TerminalClient` with `stream.mux === true` on `("srvA", "sessA", "@1")`
- **WHEN** props update to `("srvB", "sessB", "@5")` (cross-server)
- **THEN** `stream.switchWindow` is NOT called; the connect effect closes the old stream and opens exactly one new stream for `("srvB", "@5")`

### Verification, Benchmarks & PR Evidence

#### R5: Full verification, Before/After `just bench-terminal`, and `just demo` PR evidence
All unit tests, Go race tests, Go lint, Playwright E2E specs (including `window-switch-transition`, `window-switch-waiting`, `connection-budget`, and `board-*`), and production build MUST pass on the isolated worktree rig without touching live `xk serve` or user tmux servers. Live `stream-mux` benchmarks MUST be run against a locally built `/home/sahil/code/shllai/tmux` binary via `just bench-terminal --tmux-bin <built-tmux>` comparing `--relay legacy` (Before) vs `--relay mux` (After), plus `--wan` (degrading cleanly if passwordless `sudo tc` is unavailable), and `just demo window-switch --before main` (desktop + mobile) MUST be recorded for PR evidence. `configs/tmux/pinned-version.env` MUST NOT be modified.

- **GIVEN** the H3 implementation complete in this worktree
- **WHEN** `just lint`, `just test-backend-race`, `just test-frontend`, `just test-e2e`, `just build`, `just bench-terminal` (legacy vs mux against locally built `shllai/tmux`), and `just demo window-switch --before main` are executed
- **THEN** all test/lint/build gates pass, Before/After benchmark Markdown tables are produced, and desktop + mobile Before/After demo videos are recorded under `.demo/`

### Non-Goals

- Bumping `configs/tmux/pinned-version.env` or enforcing `stream-mux` in CI — deferred to H4 after user action TR releases `shllai/tmux v3.8a-hk7`.
- Changing backend `api/terminals_ws.go` or `internal/tmuxmux` — already delivered in H2 (#1485).

### Design Decisions

#### Instance-latched `?relay=legacy` in `RelayMux`
**Decision**: `RelayMux` reads `?relay=legacy` from `window.location.search` in `connect()` and latches `this.relayLegacy = true` on the instance for subsequent reconnects.
**Why**: `app.tsx`'s `navigateToWindow` pushes `search: {}` on every sidebar/palette tab click, which strips `?relay=legacy` from the URL after initial load; latching on the singleton `RelayMux` keeps a legacy A/B tab in legacy mode even if the WebSocket reconnects later, while fresh `new RelayMux()` instances in unit tests read the current `window.location.search` dynamically.
**Rejected**: Reading `window.location.search` once at module load (breaks tests and post-mount URL changes) or preserving `?relay=legacy` in TanStack Router search params across every navigation call site (pollutes URL-bookmark contract and touches unrelated routing code).
*Introduced by*: 261218-xyr4-relay-mux-in-place-switch

#### Read-only `mux` getter on `RelayStream`
**Decision**: Expose `readonly mux: boolean` as a live getter on `RelayStream`, updated on `opened` before `onOpened()` and reset to `false` on socket drop or suspension.
**Why**: Matches H3's `stream.mux === true` check cleanly without changing the `onOpened: () => void` callback signature used across existing tests and callers.
**Rejected**: Changing `onOpened` to require a `{ mux }` parameter (unnecessary churn on existing tests) or storing `mux` in `TerminalClient` React state (extra re-render on every open).
*Introduced by*: 261218-xyr4-relay-mux-in-place-switch

## Tasks

### Phase 1: Core Implementation

- [x] T001 Implement `?relay=legacy` URL pass-through with instance latch, per-stream `mux` capability tracking (`readonly mux: boolean`), and `switchWindow(opts: SwitchStreamOpts)` (`op: "switch"`) in `app/frontend/src/lib/relay-mux.ts` <!-- R1, R2, R3 -->
- [x] T002 Wire `TerminalClient` same-server cross-session `resolved → resolved` in-place `stream.switchWindow(...)` fast path when `stream?.mux === true` (clearing `pendingClearRef`, updating `connectedWindowIdRef`, reading `isolate` via ref, preserving `onOpened` deferred reset and all legacy/same-session/cross-server paths) in `app/frontend/src/components/terminal-client.tsx` <!-- R4 -->

### Phase 2: Tests & Verification

- [x] T003 Add unit tests in `app/frontend/src/lib/relay-mux.test.ts` and `app/frontend/src/components/terminal-client.test.tsx` covering `?relay=legacy` + sticky reconnect, `stream.mux` lifecycle, `stream.switchWindow` wire framing + reconnect/resume target updates, and `TerminalClient` `mux: true` cross-session switch vs legacy/cross-server/same-session behavior <!-- R1, R2, R3, R4 -->
- [x] T004 Run `just setup` (if needed), `just lint`, `just test-backend-race`, `just test-frontend`, `just test-e2e` (verifying `window-switch-transition`, `window-switch-waiting`, `connection-budget`, `board-*`), and `just build` <!-- R5 -->

### Phase 3: Benchmarks & Demo Evidence

- [x] T005 Build `/home/sahil/code/shllai/tmux` into a temporary directory, run full `just bench-terminal` Before (`--relay legacy`) vs After (`--relay mux`) comparison (localhost + `--wan` with graceful degradation), and run `just demo window-switch --before main` (desktop + mobile) to collect PR evidence <!-- R5 -->

## Acceptance

### Functional Completeness

- [x] A-001 R1: `RelayMux` appends `?relay=legacy` to `/ws/terminals` when `window.location.search` has `relay=legacy`, latches it across reconnects on that instance, and leaves other/absent `relay` values on bare `/ws/terminals` without throwing on stubbed `window.location`
- [x] A-002 R2: `RelayStream.mux` starts `false`, reflects `msg.mux === true` from `opened` before `onOpened()` executes, stays `false` when `mux` is omitted/false, and resets to `false` on socket drop and stream suspension
- [x] A-003 R3: `RelayStream.switchWindow(opts)` updates stored `s.opts` (`windowId`, `cols`, `rows`, `isolate`), sends `{"op":"switch", id, server, windowId, cols, rows, ...}` when not suspended, omits falsey `isolate`/`noSelect`, and stays wire-silent while suspended
- [x] A-004 R4: `TerminalClient` calls `stream.switchWindow(...)` in place without bumping `connectionEpoch` on same-server `resolved → resolved` transitions when `stream?.mux === true`

### Behavioral Correctness

- [x] A-005 R4: On `mux: true` in-place cross-session switch, `pendingClearRef` is cleared immediately so pre-`opened` tail chunks do not call `terminal.clear()`, and `stream.onOpened` discards stale `binaryBuffers`, cancels pending `flushRafId`, and arms `pendingReset` so `terminal.reset()` runs immediately before the new window's first write
- [x] A-006 R4: Legacy (`mux: false`) cross-session switches still bump `connectionEpoch` (`close` + `open`), same-session switches still ride via `setWindowId` + deferred `clear()` with zero `switch` ops, and cross-server switches still tear down and open once on the new server with zero `switch` ops

### Scenario Coverage

- [x] A-007 R1: Unit tests in `app/frontend/src/lib/relay-mux.test.ts` cover `?relay=legacy` initial connect, sticky reconnect after `search` clears, and default/other `relay` values
- [x] A-008 R2: Unit tests in `app/frontend/src/lib/relay-mux.test.ts` cover `stream.mux` transitions on `opened` (`mux: true`, omitted, `mux: false`), socket drop, and suspension
- [x] A-009 R3: Unit tests in `app/frontend/src/lib/relay-mux.test.ts` cover `switchWindow` wire frame shape (with and without `isolate`/`noSelect`), reconnect re-open target freshness, and suspended behavior
- [x] A-010 R4: Unit tests in `app/frontend/src/components/terminal-client.test.tsx` cover `mux: true` in-place cross-session switch (zero close/open churn, pre-`opened` tail isolation, `onOpened` buffer discard + deferred reset on immediate and coalesced paths), `mux: false` fallback, cross-server switch, and same-session ride

### Edge Cases & Error Handling

- [x] A-011 R5: `just lint`, `just test-backend-race`, `just test-frontend`, `just test-e2e`, and `just build` all pass on the isolated rig, `configs/tmux/pinned-version.env` is unchanged, and Before/After `just bench-terminal` + `just demo window-switch --before main` artifacts are produced

### Code Quality

- [x] A-012 Pattern consistency: New TypeScript code follows `relay-mux.ts` and `terminal-client.tsx` naming, type-narrowing (no unnecessary `as` casts), and comment discipline (invariants/why only, no line-by-line narration or change-ID citations in new comments)
- [x] A-013 No unnecessary duplication: Existing `sendControl`, `onOpened` deferred-reset machinery, and `MockStream` test harness are reused cleanly

## Notes

- Check items as you review: `- [x]`
- All acceptance items must pass before `/fab-continue` (hydrate)

## Deletion Candidates

- None — this change adds new functionality without making existing code redundant

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Forward `?relay=legacy` in `terminalsSocketURL()` and latch `this.relayLegacy` on the `RelayMux` instance | Plan H3 Brief specifies `?relay=legacy` pass-through; latching preserves legacy mode across reconnects after SPA navigation clears `window.location.search` | S:95 R:95 A:95 D:95 |
| 2 | Certain | Expose `readonly mux: boolean` getter on `RelayStream`, updated on `opened` before `onOpened` and reset on socket close/suspension | Matches Plan H3 Brief and keeps `onOpened: () => void` backward-compatible | S:95 R:95 A:95 D:90 |
| 3 | Certain | `switchWindow` updates `s.opts` in place and emits `{"op":"switch", ...}` only when not suspended | Matches H2 backend `controlIn`/`switchStream` contract and existing `setWindowId`/`resize` reconnect-freshness semantics | S:95 R:95 A:95 D:95 |
| 4 | Certain | Read `isolate` in `TerminalClient`'s session-identity watcher through a render-mirrored `isolateRef` | Keeps `[sessionName, server, windowId]` deps unchanged and mirrors the existing `windowIdRef`/`clearOnRideRef` discipline in `terminal-client.tsx` | S:90 R:95 A:95 D:95 |

4 assumptions (4 certain, 0 confident, 0 tentative).
