# Intake: RelayMux In-Place Cross-Session Switch & `?relay=legacy` Toggle (H3)

**Change**: 261218-xyr4-relay-mux-in-place-switch
**Created**: 2026-12-18

## Origin

> Execute step H3 (Wire frontend cross-session switch op in RelayMux + TerminalClient (avoiding stream teardown when stream-mux active), add ?relay=legacy dev/A-B toggle, run full just bench-terminal Before vs After (legacy PTY vs stream-mux) + just demo PR evidence) of the plan at /home/sahil/code/shllai/hexokit/fab/plans/sahil/26-12-18-bench-terminal-and-stream-mux.md. Read the whole plan first (Decisions and Rules bind you), then implement only the H3 Brief.

Initiated as Wave 3 (step **H3**) of the Phase 1 `just bench-terminal` & Binary `stream-mux` plan (`fab/plans/sahil/26-12-18-bench-terminal-and-stream-mux.md`), immediately following merged steps **H1** (`261218-tc4i-bench-terminal-harness`, PR #1482) and **H2** (`261218-x3ms-tmux-binary-stream-mux`, PR #1485) and the `shllai/tmux` `stream-mux` implementation (**TM1**). All architectural decisions and frozen contracts from the plan are binding and settled — do not reopen them.

## Why

1. **Cross-session tab switches still pay full stream teardown + re-open on `stream-mux` servers.**
   In H2 (`app/backend/api/terminals_ws.go`), the backend implemented the binary `stream-mux` client pool (`internal/tmuxmux`), advertised `"mux": true` on `/ws/terminals` `opened` control frames (`{"op":"opened","id":<u32>,"mux":true}`), added the in-place `{"op":"switch", ...}` control op (`switchStream` → `muxHandle.SwitchAsync` → tmux `OP_SWITCH`), and added `/ws/terminals?relay=legacy` per-connection override. However, the frontend (`RelayMux` and `TerminalClient`) does not yet consume `msg.mux`, does not expose or send `op: "switch"`, and unconditionally bumps `connectionEpoch` on every same-server `resolved → resolved` session change — tearing down the virtual client (`op: "close"`) and opening a brand-new stream (`op: "open"`), throwing away the in-place `OP_SWITCH` fast path.
2. **No browser-side `?relay=legacy` A/B toggle.**
   The backend already honors `/ws/terminals?relay=legacy`, but `RelayMux`'s `terminalsSocketURL()` constructs the bare `/ws/terminals` URL without passing `?relay=legacy` through from `window.location.search`, preventing quick browser-level side-by-side A/B feel testing and dev debugging against a single running daemon.
3. **End-to-end Phase 1 Before/After benchmark and demo evidence.**
   With H1 (benchmark harness), TM1 (`shllai/tmux` `stream-mux`), H2 (backend `tmuxmux` + `op: "switch"`), and H3 (frontend in-place cross-session `switch`) all in place, H3 closes the Phase 1 implementation loop by verifying the full stack with unit tests, Playwright e2e specs, `just demo window-switch --before main` (desktop + mobile), and the full `just bench-terminal` Before (`--relay legacy`) vs After (`--relay mux`) comparison against the locally built `shllai/tmux` binary.

## What Changes

Implement **only** the H3 Brief from `fab/plans/sahil/26-12-18-bench-terminal-and-stream-mux.md`. Do not modify `configs/tmux/pinned-version.env` or CI enforcement (those belong to H4 after user action TR).

### 1. `RelayMux` (`app/frontend/src/lib/relay-mux.ts`)

1. **`?relay=legacy` query pass-through in `terminalsSocketURL()`:**
   - Inspect `window.location.search` (guarding `typeof window.location.search === "string"` so unit tests stubbing `{ protocol, host }` without `search` never throw).
   - When `new URLSearchParams(window.location.search).get("relay") === "legacy"`, append `?relay=legacy` to the WebSocket URL: `${proto}//${window.location.host}/ws/terminals?relay=legacy`.
   - Latch an instance-level `private relayLegacy = false` flag on `RelayMux` when `connect()` observes `?relay=legacy` in `window.location.search`, and pass that flag into `terminalsSocketURL(this.relayLegacy)`: because in-app navigation (`navigateToWindow` in `app.tsx`) pushes `search: {}` onto the URL, latching on the `RelayMux` instance guarantees that a later WebSocket reconnect in a tab opened with `?relay=legacy` stays on legacy PTY mode instead of silently reverting to `stream-mux`. Fresh `new RelayMux()` instances start with `relayLegacy = false` and read the current `window.location.search` dynamically on `connect()`.
   - Only `"legacy"` is forwarded (matching backend `r.URL.Query().Get("relay") == string(TerminalMuxLegacy)`).

2. **Per-stream `mux` capability tracking from `opened` control frames:**
   - Extend `StreamState` with `mux: boolean` (initialized `false`).
   - Update `handleControl` message type to include optional `mux?: boolean`:
     ```ts
     let msg: { op?: string; id?: number; mux?: boolean; code?: number; reason?: string };
     ```
   - On `case "opened"`: set `s.mux = msg.mux === true;` **before** invoking `s.onOpened?.()`, so any `onOpened` listener or subsequent effect observes the updated value immediately.
   - Reset `s.mux = false` on socket-level drop (`ws.onclose`) and on stream suspension (`suspendLiveStreams()`) so a disconnected or suspended stream does not report `mux === true` before its next `opened` confirms the transport.
   - Expose a live read-only `mux` getter on `RelayStream`:
     ```ts
     /** True when the server's latest `opened` control frame reported
      *  `mux: true` (backed by tmux binary `stream-mux`, supporting in-place
      *  same-server cross-session `switch`). */
     readonly mux: boolean;
     ```
     implemented as `get mux() { return self.streams.get(id)?.mux ?? false; }`.

3. **In-place `switchWindow` method on `RelayStream`:**
   - Export `SwitchStreamOpts`:
     ```ts
     export type SwitchStreamOpts = {
       windowId: string;
       cols: number;
       rows: number;
       isolate?: boolean;
       noSelect?: boolean;
     };
     ```
   - Add `switchWindow: (opts: SwitchStreamOpts) => void` to `RelayStream`.
   - Implementation (`private switchStream(id: number, opts: SwitchStreamOpts)`):
     - Look up `s = this.streams.get(id)`; return if absent.
     - Update `s.opts` in place so any later socket reconnect or suspension resume re-opens the switched-to window at its latest dimensions and isolation state:
       ```ts
       s.opts = {
         ...s.opts,
         windowId: opts.windowId,
         cols: opts.cols,
         rows: opts.rows,
         ...(opts.isolate !== undefined ? { isolate: opts.isolate } : {}),
       };
       ```
     - If `!s.suspended`, send the backend's exact `/ws/terminals` `switch` control op (matching `api/terminals_ws.go` `controlIn` / `switchStream`):
       ```ts
       this.sendControl({
         op: "switch",
         id: s.id,
         server: s.opts.server,
         windowId: s.opts.windowId,
         cols: s.opts.cols,
         rows: s.opts.rows,
         ...(s.opts.isolate ? { isolate: true } : {}),
         ...(opts.noSelect ? { noSelect: true } : {}),
       });
       ```
     - Note: if the socket is not currently `OPEN`, `sendControl` is a no-op and `ws.onopen` will re-issue `open` with the freshly updated `s.opts` (matching `resize` / `setWindowId` semantics).

### 2. `TerminalClient` (`app/frontend/src/components/terminal-client.tsx`)

1. **In-place cross-session `switch` fast path in the session-identity watcher:**
   - In the session-identity watcher `useEffect(..., [sessionName, server, windowId])`, at the `resolved → different resolved` branch (same server: `servedSession && servedSession !== sessionName && server === connectedServerRef.current`):
     - Check `const stream = streamRef.current;`.
     - **When `stream?.mux === true`:**
       - Do **NOT** bump `connectionEpoch` (avoiding stream `close` + `open` teardown and connect-effect re-run).
       - Clear `pendingClearRef.current = false` immediately (so the same-session `windowId` effect that ran earlier in the same React commit cannot leave a stale `clear()` armed for an in-flight chunk from the outgoing window before `onOpened` arrives).
       - Update `connectedWindowIdRef.current = windowId;` (alongside `connectedSessionRef.current = sessionName;` already recorded above).
       - Call `stream.switchWindow({ windowId, cols: term?.cols ?? 80, rows: term?.rows ?? 24, isolate })` (reading `isolate` via a render-mirrored `isolateRef` or prop — `isolate` is mount-fixed per prop docs, and mirroring into a ref keeps the watcher's dep list clean).
       - Return without bumping `connectionEpoch`.
     - **When `!stream?.mux` (legacy PTY, stock tmux, `?relay=legacy`, pre-`opened`, or disconnected):**
       - Fall through to `setConnectionEpoch((epoch) => epoch + 1)` — 100% identical to existing behavior.

2. **Preserved invariants on all other paths:**
   - **Deferred-reset ordering on in-place `switch`:** The backend (`pumpMux`) enqueues `{"op":"opened","id":<id>,"mux":true}` strictly ahead of the new window's first `OP_DATA` (wrapped in `\x1b[?2026h ... \x1b[?2026l`). `RelayMux` fires `stream.onOpened()`, which runs `TerminalClient`'s existing `onOpened` callback:
     - Sets `pendingReset = true`
     - Clears `pendingClearRef.current = false`
     - Clears `binaryBuffers = []` and cancels any pending `flushRafId` (so stale unflushed bytes from the outgoing window never paint after `opened`)
     - Fits and syncs grid size (`fitAddonRef.current?.fit()`, `stream.resize(terminal.cols, terminal.rows)`, `onGridChangeRef.current?.(...)`).
     - The first inbound `OP_DATA` chunk of the new window then runs `consumePendingReset()` (`terminal.reset()`) immediately before `terminal.write(...)` in the same tick/frame — zero flicker and zero stale scrollback bleed.
   - **Same-session rides (`servedSession === sessionName`)**: untouched — still rides the live stream with `stream.setWindowId(windowId)` and `pendingClearRef` (`terminal.clear()`), emitting no `switch` wire op.
   - **Cross-server switches (`server !== connectedServerRef.current`)**: untouched — connect effect tears down old stream and opens fresh stream on the new server via its `server` dep.
   - **Loss of identity (`resolved → ""`)** and **unresolved windowId change (`"" → new windowId`)**: untouched — still bump `connectionEpoch` to probe/re-open cleanly.
   - **Cold deep-link absorption (`"" → resolved`)**: untouched — records session with no reconnect and no `switch`.
   - **`switchReceiptSource` (`notifyFirstWrite`)**: fires on inbound `onData` as before; no change needed.

### 3. Unit & E2E Tests

1. **`app/frontend/src/lib/relay-mux.test.ts`:**
   - `?relay=legacy` in `window.location.search` opens `ws://.../ws/terminals?relay=legacy`, and persists across a socket drop + reconnect even if `window.location.search` is cleared by SPA navigation; absent or other `?relay=` values open bare `/ws/terminals`.
   - `stream.mux` starts `false`, becomes `true` on `{"op":"opened","id":1,"mux":true}` (before `onOpened` runs), becomes `false` on `{"op":"opened","id":1}` (omitted/`false`), and resets to `false` on socket drop or suspension.
   - `stream.switchWindow({ windowId, cols, rows, isolate, noSelect })` emits `{"op":"switch","id":1,"server":"default","windowId":"@9","cols":120,"rows":40,...}` (omitting falsey `isolate`/`noSelect`), updates stored `s.opts` so a later socket drop re-issues `open` with the switched-to `windowId`/`cols`/`rows`/`isolate`, and does not send a wire op while suspended (while still updating `s.opts` for resume).
2. **`app/frontend/src/components/terminal-client.test.tsx`:**
   - Extend `MockStream` with `mux = false`, `switchWindowSpy = vi.fn()`, `switchWindow`, and `emitOpened(mux = false)` (default `false` so all existing tests preserve legacy behavior unchanged).
   - Add tests in the `"TerminalClient connection identity"` block covering:
     - `mux: true` same-server cross-session switch (`sessA/@1` → `sessB/@5`): calls `stream.switchWindow({ windowId: "@5", cols, rows, isolate })` in place with **zero** `stream.close()` / `relayMux.openStream()` churn; clears `pendingClearRef` so any pre-`opened` tail chunk from `@1` does not call `terminal.clear()`; when `opened` arrives, stale buffered bytes from `@1` are discarded and `pendingReset` is armed so `terminal.reset()` executes immediately before `@5`'s first write (both immediate and coalesced paths).
     - `mux: false` (legacy) same-server cross-session switch: continues to bump `connectionEpoch` (closes old stream, opens new stream, zero `switchWindow` calls).
     - Cross-server switch even when `mux: true`: tears down old stream and opens fresh stream on the new server (zero `switchWindow` calls, no double-reconnect).
     - Same-session switch when `mux: true`: continues to ride via `setWindowId` + deferred `clear()` with zero `switchWindow` calls.
3. **Playwright E2E verification:**
   - Run `window-switch-transition.spec.ts`, `window-switch-waiting.spec.ts`, `connection-budget.spec.ts`, and `board-*` e2e specs (and full `just test-e2e`) on the isolated rig.

### 4. Full Benchmarks, Demo & PR Evidence (Constitution § PR Evidence & Plan Rule 7)

1. **Build local `shllai/tmux` binary** from `/home/sahil/code/shllai/tmux` (merged `origin/hexokit` containing TM1's `stream-mux`) into a temporary directory (e.g. `/tmp/hk-tmux-h3/`) using `PKG_CONFIG_PATH="/home/linuxbrew/.linuxbrew/lib/pkgconfig:${PKG_CONFIG_PATH:-}"` if needed; never modify the user's global PATH or live tmux servers.
2. **Run full `just bench-terminal` A/B comparison** on the isolated rig:
   - Before (legacy PTY): `just bench-terminal --tmux-bin <built-tmux> --relay legacy --label h3-legacy --save .bench/h3-legacy.json`
   - After (`stream-mux`): `just bench-terminal --tmux-bin <built-tmux> --relay mux --label h3-mux --compare .bench/h3-legacy.json --save .bench/h3-mux.json`
   - Also run with `--wan` if available (per Plan Rule 8, `--wan` degrades gracefully to localhost-only with an explicit note when passwordless `sudo tc` is unavailable — never fails the build).
3. **Run `just demo window-switch --before main`** (desktop + mobile) per Constitution § PR Evidence and Plan Rule 7.
4. **Verification gates:** `just lint`, `just test-backend-race`, `just test-frontend`, `just test-e2e`, `just build`.
5. **PR body:** Embed both the `### Terminal Benchmark (just bench-terminal)` Before (legacy PTY) vs After (`stream-mux`) Markdown table (localhost + `--wan` note/table) AND the Playwright e2e summary + `just demo window-switch --before main` desktop & mobile evidence.

## Affected Memory

- `hexokit/ui/terminal`: (modify) Document `?relay=legacy` pass-through (with instance latch) on `RelayMux`'s `terminalsSocketURL()`, per-stream `mux` flag from `opened`, `RelayStream.switchWindow` (`op: "switch"`), and `TerminalClient`'s same-server cross-session in-place switch fast path when `stream.mux === true` (preserving deferred reset on `onOpened` and legacy `connectionEpoch` fallback).

## Impact

- **Modified frontend source files:**
  - `app/frontend/src/lib/relay-mux.ts`
  - `app/frontend/src/components/terminal-client.tsx`
- **Modified frontend test files:**
  - `app/frontend/src/lib/relay-mux.test.ts`
  - `app/frontend/src/components/terminal-client.test.tsx`
- **Backend / Protocol:** Zero backend code changes expected — H2 (`app/backend/api/terminals_ws.go`) already implements `{"op":"opened","id":...,"mux":true}`, `{"op":"switch",...}`, and `/ws/terminals?relay=legacy`.
- **Dependencies / Routes / Config:** None. No new routes, settings, or dependencies.

## Open Questions

None — all wire contracts, fallback behaviors, test requirements, and benchmark/demo deliverables are locked by `fab/plans/sahil/26-12-18-bench-terminal-and-stream-mux.md` and the merged H2 backend contract in `app/backend/api/terminals_ws.go`.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Forward `?relay=legacy` from `window.location.search` to `/ws/terminals?relay=legacy` and latch it on the `RelayMux` instance | Plan H3 Brief explicitly specifies `?relay=legacy` pass-through onto `terminalsSocketURL()`; backend (`api/terminals_ws.go`) checks `r.URL.Query().Get("relay") == "legacy"`, and `app.tsx` `navigateToWindow` clears `search: {}` on tab clicks so latching preserves the A/B override across reconnects in that tab | S:95 R:95 A:95 D:95 |
| 2 | Certain | Expose `readonly mux: boolean` getter on `RelayStream` (set from `msg.mux === true` on `opened`, reset to `false` on socket drop or suspension) | Matches Plan H3 Brief (`Record mux: boolean from inbound {"op":"opened","id":...,"mux":true}` and check `mux === true` in `TerminalClient`), keeps `onOpened: () => void` backward-compatible for existing callers and tests | S:95 R:95 A:95 D:90 |
| 3 | Certain | `stream.switchWindow({ windowId, cols, rows, isolate, noSelect })` updates `s.opts` in place and emits `{"op":"switch", id, server, windowId, cols, rows, ...}` when not suspended | Matches exact `controlIn`/`switchStream` wire contract merged in H2 (`app/backend/api/terminals_ws.go`) and mirrors `setWindowId`/`resize` reconnect-freshness invariant (`s.opts` stays authoritative on drop/resume) | S:95 R:95 A:95 D:95 |
| 4 | Certain | In `TerminalClient`, use `stream.switchWindow(...)` only on same-server `resolved → resolved` transitions when `stream?.mux === true`, clearing `pendingClearRef.current = false` immediately and relying on `stream.onOpened` to discard stale buffers and arm `pendingReset` | Matches Plan H3 Brief and preserves all existing invariants: same-session rides keep `setWindowId` + `clear()`, legacy `mux: false` keeps `connectionEpoch` bump, cross-server switches keep `server`-dep reconnect, `resolved → ""` keeps probe reconnect, and pre-`opened` tail chunks cannot fire a premature `clear()` | S:95 R:90 A:95 D:90 |
| 5 | Certain | Leave `stream.onOpened`'s existing `fit()` + `stream.resize()` intact for in-place `switch` replies | `OP_SWITCH` already applies `cols`/`rows`, and keeping a single uniform `onOpened` handler avoids diverging open/reconnect/switch state machines while syncing any container resize that occurred mid-switch | S:85 R:95 A:90 D:85 |
| 6 | Certain | Test live `stream-mux` benchmarks against a locally built `/home/sahil/code/shllai/tmux` binary via `--tmux-bin` without modifying `configs/tmux/pinned-version.env` | Explicitly mandated by Plan Decisions ("Overnight cross-repo testing"), Rule 7, and H3 Brief; pin bump belongs to H4 after TR | S:95 R:95 A:95 D:95 |

6 assumptions (6 certain, 0 confident, 0 tentative, 0 unresolved).
