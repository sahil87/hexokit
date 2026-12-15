# Intake: Prevent Reconnect Tab Switching, Suspend Desktop Streams on Sleep/Lock, and Show Canonical Viewer Peer Names

**Change**: 261215-w0s3-prevent-reconnect-tab-switch-peer-names
**Created**: 2026-12-15

## Origin

> Sometimes in the middle of my work, hexokit switches tabs on its own, without any input from me. This happened just now - I was on the "review-ashish-ui-pr" when hexokit switched to "compose-cmd-e-shortcut" tab. This happens now and then, but I don't know how to replicate it. Can you diagnose?

Conversational diagnosis against live `rk-daemon` logs, tmux state, and Tailscale peer state pinpointed the exact cause:

- The user was working on `Sahil’s Mac mini` (`fd7a:115c:a1e0::2c34:6e77`) on `@60` (`review-ashish-ui-pr`).
- A sleeping `MacBook Pro` (`fd7a:115c:a1e0::b334:b54`) still had HexoKit Desktop Shell open on `@61` (`compose-cmd-e-shortcut`, which it had latched onto during an earlier brief Dark Wake while `@61` was active).
- During a macOS Dark Wake / Power Nap (`02:42:21.564`), the MacBook Pro's `RelayMux` reconnected `/ws/terminals` and sent `{ op: "open", server: "hexokit", windowId: "@61" }` (without `isolate: true`), then immediately went back to sleep (confirmed 90.09 s later by `terminals: liveness deadline expired; tearing down streams=1 peer=fd7a:115c:a1e0::b334:b54 device=desktop-shell`).
- `app/backend/api/terminals_ws.go:709` unconditionally executed `SelectWindowInSession("hexokit", "@61", "hexokit")` on the shared home session, emitting `%session-window-changed` → SSE `isActiveWindow: true` on `@61` → `app/frontend/src/app.tsx:3535-3555` URL writeback silently navigated the Mac mini from `@60` to `@61` with zero `POST /api/windows/@61/select` requests.

User confirmed all three bundled decisions:
1. Prevent `/ws/terminals` reconnects and suspension resumes from mutating tmux's active window (`noSelect: true`), AND suspend desktop-shell streams on `powerMonitor` `suspend` AND `lock-screen` (resuming on `resume` / `unlock-screen`) to block Dark Wake reconnects and width clamping.
2. Replace raw IPv6 addresses in the group hover viewer list (and terminal liveness logs) with canonical machine names — preferring `hosts.yaml` friendly name on FQDN match, else Tailscale's short MagicDNS `ComputedName` (e.g. `sahils-mac-mini`, `macbook-pro`, `iphone183`), else self canonical name on loopback, else raw IP fallback.
3. Bundle all three into a single change.

## Why

1. **Phantom tab switching**: Any stale viewer reconnecting `/ws/terminals` (a sleeping laptop during macOS Dark Wake, a backgrounded browser tab or phone PWA resuming after network drop) sends `{ op: "open", windowId: "<old>" }` and currently calls `SelectWindowInSession` on the shared home session. That treats a passive reconnect identically to an explicit user tab click (`POST /api/windows/@N/select`), silently yanking the active user to an old tab with no toast and replacing their browser history entry.
2. **Dark Wake phantom attach clients & width clamping**: Closing a macOS lid or locking the screen does not reliably fire `visibilitychange → hidden` before OS suspension, and `app/desktop/src/main.ts` has no `powerMonitor` listeners. A sleeping/locked laptop keeps holding or briefly reopening sized `tmux attach-session` clients for 90 s (until `terminalsLivenessTimeout`), clamping tmux window size (`window-size smallest`) for awake viewers on larger displays.
3. **Unreadable IPv6 viewer peers**: The group hover flyout (`session-row.tsx`) and terminal liveness logs (`terminals_ws.go`) display raw Tailscale IPv6 addresses (e.g. `fd7a:115c:a1e0::b334:b54`), making it hard to tell which physical device is attached or clamping a session. Now that HexoKit integrates with Tailscale (`tsnet` + host `tailscale serve`) and `hosts.yaml`, resolving peers to canonical short machine names makes multi-device attaches immediately intelligible.
4. **Why `noSelect: true` on reconnect/resume rather than removing `SelectWindowInSession` from `terminals_ws.go` completely**: Checking all three `<TerminalClient>` mounts (`pinned-window-fit.tsx`, `quake-terminal.tsx`, `board-pane.tsx`), initial `open` still benefits from `SelectWindowInSession` on cold deep-links (before the first SSE snapshot), cross-session clicks (avoiding a brief wrong-window frame that would prematurely release the View Transition first-write gate if `/ws/terminals` beats `POST /select`), and `quake-terminal` on legacy multi-window sessions. Scoping `noSelect: true` to reconnects and suspension resumes preserves initial-open behavior while completely eliminating reconnect-driven tab yanks.

## What Changes

### 1. Non-mutating reconnect & resume on `/ws/terminals` (`noSelect: true`)

- **Wire protocol (`app/backend/api/terminals_ws.go`)**:
  - Add `NoSelect bool` (`json:"noSelect,omitempty"`) to `controlIn` and `openOp`.
  - Pass `NoSelect: ctl.NoSelect` in `handleTerminalsWS`'s `case "open"` dispatch to `tc.startStream(...)`.
  - In `attachStream`:
    - Session resolution (`pin` → `iso` → `home`) still runs unchanged and still emits `closed` `4004` if `op.WindowID` does not exist on the server.
    - Gate `SelectWindowInSession`: when `op.NoSelect` is `true` on a home-session attach (or unconditionally when `op.NoSelect` is `true`, since single-window `pin`/`iso` sessions already have their sole window active), **skip** `tc.s.tmux.SelectWindowInSession(session, op.WindowID, server)` and attach the PTY directly to `session`. The PTY renders whatever window tmux currently has active without mutating `#{window_active}`.
    - Backward-compatible: older clients omit `noSelect` (`false`, preserving current behavior); older daemons ignore the unknown field.
- **Frontend `RelayMux` (`app/frontend/src/lib/relay-mux.ts`)**:
  - Add `hasOpened: boolean` to `StreamState` (initialized `false` in `openStream`).
  - Update `sendOpen(s: StreamState, opts?: { noSelect?: boolean })`:
    - Only mark `s.hasOpened = true` when the `open` frame actually goes out on an `OPEN` socket (`this.ws && this.ws.readyState === WebSocket.OPEN`).
    - When `opts?.noSelect` is `true`, include `noSelect: true` in the JSON payload; omit when false/absent.
  - Initial open path:
    - `openStream()` calls `this.sendOpen(state)` (omits `noSelect`). If the socket is still `CONNECTING`, `sendOpen` does not send and `state.hasOpened` remains `false`; when `ws.onopen` fires, `s.hasOpened` is `false`, so the initial `open` omits `noSelect` and sets `s.hasOpened = true`.
  - Reconnect path:
    - In `ws.onopen`, for each non-suspended stream `s`, call `this.sendOpen(s, { noSelect: s.hasOpened })` — so any stream that has already sent its initial `open` reconnects with `noSelect: true`.
  - Suspension-resume path:
    - Add `resumedFromSuspend: boolean` (or pass `noSelect: true` unconditionally on resume): in `resumeSuspended()`, mark `s.hasOpened = true` before sending/reconnecting and call `this.sendOpen(s, { noSelect: true })` so BOTH an already-open socket and a freshly-reconnecting socket (`ws.onopen`) send `noSelect: true` on resume.

### 2. Desktop Shell `powerMonitor` suspend + lock-screen suspension

- **Pure power-state reducer (`app/desktop/src/power-state.ts`, new)**:
  - Model `{ sleeping: boolean; locked: boolean }` with `type PowerEvent = "suspend" | "resume" | "lock-screen" | "unlock-screen"`.
  - `isPowerSuspended(state)`: `state.sleeping || state.locked`.
  - `applyPowerEvent(state, event)` returns `{ state: nextState, suspended: isPowerSuspended(nextState), changed: isPowerSuspended(nextState) !== isPowerSuspended(state) }`.
  - Independent flags guarantee that `suspend` + `lock-screen` followed by `resume` (while still locked) keeps `suspended: true` until `unlock-screen` arrives, and duplicate events never emit redundant transitions.
  - Unit-tested in `app/desktop/src/power-state.test.ts` (`node:test`).
- **Electron main process (`app/desktop/src/main.ts`)**:
  - Import `powerMonitor` from `electron`.
  - Maintain a module-level `PowerState` (`{ sleeping: false, locked: false }`).
  - Inside `app.whenReady()`, subscribe to `powerMonitor.on("suspend")`, `"resume"`, `"lock-screen"`, `"unlock-screen"`.
  - On each event, run `applyPowerEvent`; when `changed` is `true`, broadcast `webContents.send("power:changed", { suspended })` to every live mounted host `WebContentsView` across all windows (`!view.webContents.isDestroyed()`).
- **Preload bridge (`app/desktop/src/preload.ts`)**:
  - Add additive `power` group to `runkitShell`:
    ```ts
    power: {
      onChange: (handler: (payload: unknown) => void): (() => void) => {
        const listener = (_event: unknown, payload: unknown): void => {
          handler(payload);
        };
        ipcRenderer.on("power:changed", listener);
        return () => {
          ipcRenderer.removeListener("power:changed", listener);
        };
      },
    },
    ```
- **SPA bridge wrapper (`app/frontend/src/lib/shell.ts`)**:
  - Add `canSubscribeShellPower(): boolean` and `onShellPowerChanged(handler: (state: { suspended: boolean }) => void): () => void`.
  - Narrow `runkitShell.power.onChange` structurally (no `as` casts); validate payload `{ suspended: boolean }` strictly; non-throwing; returns no-op disposer when running in a plain browser or older desktop shell.
- **Renderer `RelayMux` (`app/frontend/src/lib/relay-mux.ts`)**:
  - Track `private systemSuspended = false` and `private removePowerListener: (() => void) | null = null`.
  - Expose `setSystemSuspended(suspended: boolean)` (used by the shell listener and directly testable in Vitest without mocking Electron).
  - Register `onShellPowerChanged(({ suspended }) => this.setSystemSuspended(suspended))` in `registerWakeListeners()` and invoke the disposer in `removeWakeListeners()`.
  - When `setSystemSuspended(true)` runs:
    - Set `this.systemSuspended = true`.
    - Cancel any pending `reconnectTimer` and immediately call `this.suspendLiveStreams()` (tearing down server-side attach clients immediately, no 60 s grace).
  - While `this.systemSuspended === true`:
    - `onWakeEvent` (`online`, `pageshow`), `probeLiveness()`, `connect()`, `scheduleReconnect()`, and `onVisibilityEvent` (`visible` resume) MUST NOT reconnect or resume streams — blocking macOS Power Nap / Dark Wake reconnects completely.
    - A new `openStream()` called while `systemSuspended === true` registers the stream in `suspended: true` state without connecting until resume.
  - When `setSystemSuspended(false)` runs:
    - Set `this.systemSuspended = false`.
    - Only if `typeof document === "undefined" || document.visibilityState === "visible"`, call `this.cancelGraceTimer()`, `this.resumeSuspended()` (sending `noSelect: true`), and `this.probeLiveness()`. If the page is currently hidden, streams remain suspended until the `visible` transition.

### 3. Canonical machine names for connected viewer peers

- **Embedded `tsnet` WhoIs propagation (`app/backend/internal/tailnet/whois.go`, `backend_tsnet.go`)**:
  - Extend `CallerIdentity` with `ComputedName string` and `NodeName string` (populated in `tsnetBackend.WhoIs` from `res.Node.ComputedName` and `strings.TrimSuffix(res.Node.Name, ".")`).
  - In `WhoIsMiddleware`, store `*CallerIdentity` in the request context (`context.WithValue`) and export `CallerIdentityFromContext(ctx context.Context) (*CallerIdentity, bool)`.
- **Peer name resolver (`app/backend/api/peer_resolver.go`, new)**:
  - Invoked once per `/ws/terminals` upgrade in `handleTerminalsWS` (never on the SSE hot path) to set `tc.peer` (which populates both `sessions.Viewer.Peer` in the group hover flyout and `peer=...` in `terminals: liveness deadline expired` logs).
  - Resolution ladder:
    1. Extract raw peer string via `peerFromRequest(r)` (first hop of `X-Forwarded-For`, else `RemoteAddr` host — display-only, never authorization).
    2. Obtain Tailscale peer `(computedName, fqdn)`:
       - First check `tailnet.CallerIdentityFromContext(r.Context())` (embedded `tsnet` — zero subprocess calls).
       - Else, if raw peer parses as a Tailscale IP (`100.64.0.0/10` IPv4 CGNAT or `fd7a:115c:a1e0::/48` Tailscale ULA IPv6), query an in-memory TTL-cached host resolver (`tailscale whois --json <ip>` via `exec.CommandContext` with 2 s timeout, never shell strings — Constitution §I). Positive cache TTL 5 min, negative cache TTL 1 min, bounded map size, concurrency-safe (`sync.RWMutex`), injectable lookup function for unit tests. Parse `Node.ComputedName` (falling back to first DNS label of `Node.Name` when `ComputedName` is empty) and `Node.Name` (trailing `.` trimmed).
    3. If `fqdn != ""` (or `computedName != ""`), best-effort read `hosts.yaml` (`s.hostsPath()` via `hosts.Load`, silent on missing/unreadable file): if any registered host's `url` or `canonical_url` hostname matches `fqdn` case-insensitively (trailing `.` trimmed), return that entry's `Name`.
    4. Else if `computedName != ""`, return `computedName` (e.g. `sahils-mac-mini`, `macbook-pro`, `iphone183`).
    5. Else if raw peer parses as a loopback IP (`ip.IsLoopback()` — `127.0.0.1`, `::1`): return this daemon's own canonical short name (`strings.TrimSpace(settings.Load().InstanceName)`, else short `s.hostname` before first `.`, else `"local"`).
    6. Fallback: return raw peer string from `peerFromRequest(r)` unchanged (e.g. non-Tailscale LAN IPs or when `tailscale` CLI is unavailable).
  - Frontend `session-row.tsx` needs no structural change — it already renders `v.peer` verbatim in the group flyout viewer rows (`device · W×H · peer · age · idle · narrowest`).

## Affected Memory

- `hexokit/api-and-sockets`: (modify) Document optional `noSelect` boolean on `/ws/terminals` `open` control op (skips `SelectWindowInSession` on reconnect/resume) and canonical peer-name derivation ladder for `viewers[].peer` and liveness logs
- `hexokit/ui/terminal`: (modify) Document `RelayMux` `hasOpened` + `noSelect: true` on reconnect/resume and `powerMonitor` system-suspension (`systemSuspended` guard against Dark Wake reconnects)
- `hexokit/desktop-shell`: (modify) Document Electron `powerMonitor` (`suspend`/`resume`/`lock-screen`/`unlock-screen`) listener, `power-state.ts` reducer, `power:changed` IPC channel, `runkitShell.power.onChange` preload bridge, and `lib/shell.ts` `onShellPowerChanged` wrapper
- `hexokit/tailscale`: (modify) Document `CallerIdentity.ComputedName`/`NodeName` and `CallerIdentityFromContext` propagated by `WhoIsMiddleware`

## Impact

- **Backend (`app/backend/`)**:
  - `api/terminals_ws.go`, `api/terminals_ws_test.go` — `noSelect` wire flag, `attachStream` guard, upgrade-time `resolvePeerName` call
  - `api/peer_resolver.go`, `api/peer_resolver_test.go` — Tailscale IP detection, TTL-cached `tailscale whois --json`, `hosts.yaml` friendly-name match, loopback self-name, raw fallback
  - `api/router.go` — hold `*peerResolver` on `Server` (with test-injection seam)
  - `internal/tailnet/whois.go`, `internal/tailnet/whois_test.go`, `internal/tailnet/backend_tsnet.go` — `ComputedName` / `NodeName` on `CallerIdentity` and request-context helper
- **Frontend (`app/frontend/src/`)**:
  - `lib/relay-mux.ts`, `lib/relay-mux.test.ts` — `hasOpened` + `noSelect: true` on reconnect/resume, `systemSuspended` power-state suspension and Dark Wake guard
  - `lib/shell.ts`, `lib/shell.test.ts` — `canSubscribeShellPower`, `onShellPowerChanged`
- **Desktop Shell (`app/desktop/src/`)**:
  - `power-state.ts`, `power-state.test.ts` — pure sleep/lock reducer
  - `main.ts` — `powerMonitor` subscriptions broadcasting `power:changed` to mounted host views
  - `preload.ts` — `runkitShell.power.onChange`
- **PR Evidence**:
  - Touches `app/desktop/src/` and web UI viewer flyout behavior — check Constitution § PR Evidence requirements: web demo recording showing canonical peer names in the group hover flyout (2 viewers) + shell demo recording under `app/desktop/tests/demo/` (or verify whether `powerMonitor` sleep/lock is OS-level and note what the shell demo covers).

## Open Questions

None — all design decisions were resolved during `/fab-discuss`.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Send `noSelect: true` on `/ws/terminals` reconnects and suspension resumes while keeping initial `open` selecting | Discussed — user chose Direction 1; preserves cold deep-link, cross-session View Transition gate, and quake-terminal initial attach while preventing stale reconnects from yanking tmux | S:95 R:90 A:95 D:90 |
| 2 | Certain | Suspend desktop-shell `RelayMux` streams on both `powerMonitor` `suspend` and `lock-screen`, tracking sleeping and locked independently | Discussed — user explicitly answered "1 yes" to including `lock-screen`/`unlock-screen` alongside `suspend`/`resume` | S:95 R:90 A:95 D:95 |
| 3 | Certain | Display canonical peer names preferring `hosts.yaml` friendly name on FQDN match, else Tailscale `Node.ComputedName` (`sahils-mac-mini`, `macbook-pro`, `iphone183`), else self canonical name on loopback, else raw IP | Discussed — user explicitly answered "2 yes" to short MagicDNS `ComputedName` with `hosts.yaml` override and fallback | S:95 R:90 A:90 D:90 |
| 4 | Certain | Bundle all three pieces (`noSelect`, `powerMonitor`, canonical peer names) into a single change | Discussed — user explicitly answered "3 yes" to single combined change | S:95 R:95 A:95 D:95 |
| 5 | Confident | Cache host `tailscale whois --json <ip>` lookups in memory with 5 min positive / 1 min negative TTL and 2 s `exec.CommandContext` timeout, invoked only for Tailscale IPs (`100.64.0.0/10`, `fd7a:115c:a1e0::/48`) at `/ws/terminals` upgrade | Constitution §I (timeout-bounded argv exec) and §II (in-memory cache, disposable daemon, zero hot-path SSE overhead); easily tunable | S:75 R:90 A:90 D:80 |
| 6 | Confident | Do not block `/ws/terminals` upgrade if `tailscale whois` fails or is missing; degrade silently to raw IP | Matches existing best-effort display-only `peer` contract (`peerFromRequest` never fails the upgrade) | S:80 R:95 A:95 D:90 |

6 assumptions (4 certain, 2 confident, 0 tentative, 0 unresolved).
