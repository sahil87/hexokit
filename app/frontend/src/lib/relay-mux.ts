// RelayMux — the single per-tab WebSocket carrying all terminal pane streams
// (change 260717-803u-relay-mux).
//
// Replaces the per-pane `/relay/{windowId}` WebSocket (retired handleRelay). A
// board with N panes previously held N TCP connections, N reconnect paths, and
// N upgrade handshakes; the mux collapses them onto ONE `/ws/terminals` socket
// (connection hygiene — see docs/findings/socket-pool-accounting.md). The one
// residual protocol risk (head-of-line blocking across streams) is handled
// server-side by per-stream bounded queues + a fair scheduler
// (docs/findings/relay-mux-hol.md); the client just frames and demuxes.
//
// Wire protocol (verbatim from fab/plans/sahil/26-07-16-socket-unification.md
// §Terminal socket): binary `[u32 BE streamId][payload]` data frames both
// directions + JSON control ops open/opened/resize/close/closed. Stream ids are
// client-allocated u32s, unique within a socket connection.

import { decompress as decompressZstd } from "fzstd";
import { onShellPowerChanged } from "./shell";
import {
  alignBackendClockFromAck,
  isSwitchTraceEnabled,
  recordBackendSwitchTrace,
  recordSwitchTraceStage,
  registerBackendSyncRequester,
  roleForIsolate,
} from "./switch-trace";

// Server → client binary payload flags when `{"op":"hello","enc":"zstd"}` has
// been negotiated on the active `/ws/terminals` WebSocket.
const ENC_FLAG_RAW = 0x00;
const ENC_FLAG_ZSTD = 0x01;

/** A live pane stream on the mux. Returned by openStream. */
export type RelayStream = {
  /** True when the latest `opened` control frame reported `mux: true`
   *  (tmux binary stream-mux active, supporting in-place cross-session switch). */
  readonly mux: boolean;
  /** Send a keystroke / input payload as a binary data frame for this stream. */
  send: (data: string | ArrayBufferView | ArrayBuffer) => void;
  /** Send a resize control op for this stream. */
  resize: (cols: number, rows: number) => void;
  /** Update the stream's target window WITHOUT reconnecting. A same-session
   *  window switch rides the live stream (tmux moves the attached PTY's active
   *  window in place), but the mux must remember the NEW windowId so a later
   *  socket-level drop re-issues `open` for the window the user is looking at
   *  NOW — not the stale open-time one (which would make the server
   *  SelectWindowInSession the old window and yank the pane back). */
  setWindowId: (windowId: string) => void;
  /** Retarget a live stream in place via the `/ws/terminals` `switch` control
   *  op (updating stored reconnect opts even when suspended). */
  switchWindow: (opts: SwitchStreamOpts) => void;
  /** Close this stream (sends a close control op) and detach its callbacks. */
  close: () => void;
  /** Register the inbound-data callback (binary payloads for this stream). */
  onData: (cb: (data: Uint8Array) => void) => void;
  /** Register the stream-opened callback (the server's `opened` control event).
   *  Fires once per open→opened exchange — the INITIAL open AND every
   *  transparent re-open after a socket-level reconnect. TerminalClient anchors
   *  its connect-select alignment epoch and re-arms its deferred per-stream
   *  reset here so a reconnect repaints flicker-free on the incoming first data
   *  frame. */
  onOpened: (cb: () => void) => void;
  /** Register the stream-closed callback (the server's `closed` control event,
   *  carrying the close code — 4004 window-not-found, 4001 attach-failed, 1000
   *  normal). Fired at most once per open; a socket-level drop does NOT fire it
   *  (the mux re-opens the stream transparently on reconnect). */
  onClosed: (cb: (code: number, reason: string) => void) => void;
};

export type OpenStreamOpts = {
  server: string;
  windowId: string;
  cols: number;
  rows: number;
  /** Opens the stream in an isolated attach session (wire key `isolate`,
   *  omitted when false). A foreign (cross-tab) tty tile sets this so its
   *  attach does not share sizing/state with the home tab's own stream; bare
   *  home-tab tty streams never send it. */
  isolate?: boolean;
};

export type SwitchStreamOpts = {
  windowId: string;
  cols: number;
  rows: number;
  isolate?: boolean;
  noSelect?: boolean;
};

type StreamState = {
  id: number;
  opts: OpenStreamOpts;
  // True once the server's `opened` control frame reports `mux: true`
  // (binary stream-mux active). Reset on socket drop and suspension.
  mux: boolean;
  // Hidden-page suspension (change 260903-xj0w): a suspended stream has been
  // closed server-side (attach client + PTY torn down) but stays in the mux
  // map with its current opts so the `visible` transition — and ONLY that
  // transition — re-opens it. Suspended streams are not "live": they are
  // skipped by the ws.onopen re-open loop and excluded from the heartbeat /
  // reconnect / wake gates (liveCount).
  suspended: boolean;
  // True while the server's `closed` 1000 echo of a suspension `close` op is
  // still owed. A fast resume can clear `suspended` and re-issue `open` before
  // the echo arrives (one RTT — the high-latency link this change targets), so
  // the suspended flag alone cannot swallow it: an unswallowed echo retires
  // the just-resumed stream and orphans the re-open's server-side attach
  // client. Set only when the close op actually went out on an OPEN socket;
  // shields exactly one post-resume `closed` 1000 (wire FIFO puts the echo
  // before the re-open's `opened`); cleared by any `opened` (an echo lost to a
  // socket death must not swallow a later genuine PTY-EOF 1000).
  closeEchoPending: boolean;
  // True once the stream's initial `open` has actually been transmitted over an
  // OPEN socket (or after a suspension resume). Any subsequent `open` (socket
  // reconnect or suspension resume) carries `noSelect: true` so a stale/sleeping
  // viewer never mutates tmux's active window.
  hasOpened: boolean;
  onData: ((data: Uint8Array) => void) | null;
  onOpened: (() => void) | null;
  onClosed: ((code: number, reason: string) => void) | null;
};

const RECONNECT_BASE_MS = 1000;
const RECONNECT_CAP_MS = 30000;

// Client-side liveness (change 260723-rma2-websocket-liveness), mirroring
// state-socket.ts. After machine sleep the TCP connection can die silently
// (half-open): `onclose` never fires and readyState stays OPEN, so the
// reconnect machinery never runs. Detection is a client-initiated app-level
// heartbeat — {op:"ping"} / {op:"pong"} as JSON control ops carrying NO stream
// id — where ANY inbound frame (binary data AND text control both) counts as
// proof of life, so a busy terminal never needs a pong. Silence is judged only
// against pings actually sent (an outstanding-ping clock), immune to
// background-tab timer throttling. The heartbeat runs only while the socket is
// open AND ≥1 live stream exists — it never resurrects the deliberately-closed
// idle socket.
export const HEARTBEAT_INTERVAL_MS = 30000;
export const LIVENESS_TIMEOUT_MS = 2 * HEARTBEAT_INTERVAL_MS;
export const WAKE_PROBE_TIMEOUT_MS = 3000;
// Server-side counterpart (terminals_ws.go terminalsLivenessTimeout): the
// daemon tears a terminals socket down after this much inbound silence —
// three missed heartbeats, and longer than LIVENESS_TIMEOUT_MS so a live
// client always gives up on a dead server before the server gives up on it.
// Invariant: HEARTBEAT_INTERVAL_MS < LIVENESS_TIMEOUT_MS < SERVER_LIVENESS_TIMEOUT_MS
// (pinned by relay-mux.test.ts). Not used at runtime — documentation the test
// can enforce. A fully suspended tab (heartbeat stopped, zero live streams)
// WILL hit the server deadline; scheduleReconnect's zero-live-streams check
// lets that close stand and resumeSuspended() reconnects on `visible`.
export const SERVER_LIVENESS_TIMEOUT_MS = 90000;

// Hidden-page stream suspension (change 260903-xj0w). Every stream is a sized
// `tmux attach-session` client server-side, and tmux sizes a window to the
// narrowest client currently viewing it (the managed conf's `window-size
// smallest` + `aggressive-resize on`), counting HIDDEN pages' clients too — one
// forgotten background surface (detached desktop-shell view, backgrounded tab,
// minimized window) would pin every visible view to its grid. So a page the
// user is not looking at holds no attach client at all: after this grace
// period hidden, every live stream is closed server-side (kept client-side,
// marked suspended) and transparently re-opened on the `visible` transition.
// The grace absorbs quick app-switches; `pagehide`/`freeze` release
// immediately (a frozen page's timers stop, so the grace timer would never
// fire). Only /ws/terminals holds attach clients — /ws/state is untouched.
export const HIDDEN_RELEASE_GRACE_MS = 60000;

function hasLegacyRelayParam(): boolean {
  const search = typeof window !== "undefined" ? window.location?.search : undefined;
  if (typeof search !== "string" || !search) return false;
  return new URLSearchParams(search).get("relay") === "legacy";
}

function hasEncNoneParam(): boolean {
  const search = typeof window !== "undefined" ? window.location?.search : undefined;
  if (typeof search !== "string" || !search) return false;
  return new URLSearchParams(search).get("enc") === "none";
}

/** Build the `/ws/terminals` URL from the current origin (ws/wss per protocol),
 *  mirroring state-socket.ts's stateSocketURL(). Requests `?enc=zstd` unless
 *  opted out via `?enc=none`, forwards `?relay=legacy` when requested for
 *  dev/benchmark A/B comparison, and appends `?trace=switch` only when switch
 *  tracing is explicitly enabled. */
function terminalsSocketURL(forceLegacy: boolean, encNone: boolean, traceSwitch: boolean): string {
  const proto = window.location.protocol === "https:" ? "wss:" : "ws:";
  const params = new URLSearchParams();
  if (forceLegacy) params.set("relay", "legacy");
  if (!encNone) params.set("enc", "zstd");
  if (traceSwitch) params.set("trace", "switch");
  const qs = params.toString();
  return `${proto}//${window.location.host}/ws/terminals${qs ? `?${qs}` : ""}`;
}

/** RelayMux owns one WebSocket to `/ws/terminals`. Each openStream allocates a
 *  fresh u32 id and issues an `open` op (once the socket is open). On a
 *  socket-level drop it reconnects with exponential backoff and re-issues
 *  `open` for every still-live stream — the mux re-attaches server-side, and
 *  each TerminalClient's deferred per-stream reset repaints on the incoming
 *  first data frame, so a reconnect is flicker-free without any per-stream
 *  onClosed. Stream ids are NOT reused across reconnects within a live stream
 *  (the same id re-opens); a closed stream's id is simply retired. */
export class RelayMux {
  private ws: WebSocket | null = null;
  private nextId = 1;
  private readonly streams = new Map<number, StreamState>();
  private backoff = RECONNECT_BASE_MS;
  private reconnectTimer: ReturnType<typeof setTimeout> | null = null;
  private closed = false;
  // Latched once `?relay=legacy` or `?enc=none` is observed on this instance so
  // in-app navigation (which clears `search: {}`) cannot silently flip an A/B
  // tab back on a later WebSocket reconnect.
  private relayLegacy = false;
  private encNone = false;
  // Set to true only after the active socket receives `{"op":"hello","enc":"zstd"}`.
  // Reset to false on every connect/drop so older servers and plain sockets
  // degrade transparently to uncompressed `[u32 BE id][payload]` framing.
  private zstdEnabled = false;
  // Liveness (260723-rma2), mirroring state-socket.ts: `outstandingPingSince`
  // is set when a ping goes out with no prior ping outstanding and cleared by
  // ANY inbound frame; outstanding ≥ LIVENESS_TIMEOUT_MS ⇒ forceClose() into
  // the existing reconnect path. The heartbeat is stream-gated (OPEN ∧
  // liveCount() > 0 — suspended streams don't count) via syncHeartbeat().
  private heartbeatTimer: ReturnType<typeof setInterval> | null = null;
  private outstandingPingSince: number | null = null;
  private openedAt = 0;
  private wakeProbeTimer: ReturnType<typeof setTimeout> | null = null;
  private wakeListenersRegistered = false;
  // Hidden-page suspension grace timer (260903-xj0w) — one mux-level timer:
  // page visibility is tab-global, so per-stream timers would add state with
  // no behavioral difference.
  private graceTimer: ReturnType<typeof setTimeout> | null = null;
  // OS sleep / screen-lock suspension (desktop shell powerMonitor). While true,
  // all streams stay suspended and wake events (online / pageshow / visible)
  // are ignored so macOS Dark Wake / Power Nap never re-opens attach clients.
  private systemSuspended = false;
  private removePowerListener: (() => void) | null = null;
  private readonly onWakeEvent = () => {
    if (this.systemSuspended) return;
    this.probeLiveness();
  };
  private readonly onVisibilityEvent = () => {
    if (typeof document === "undefined") return;
    if (document.visibilityState === "visible") {
      if (this.systemSuspended) return;
      this.cancelGraceTimer();
      // Resume BEFORE the wake probe so a dead socket is judged against the
      // resumed (live) stream set and the reconnect re-opens those streams.
      this.resumeSuspended();
      this.probeLiveness();
    } else if (document.visibilityState === "hidden") {
      this.startGraceTimer();
    }
  };
  private readonly onImmediateReleaseEvent = () => this.suspendLiveStreams();

  /** Update OS sleep/lock suspension state (driven by the desktop shell's
   *  `power:changed` IPC bridge). Exposed for direct testing. */
  setSystemSuspended(suspended: boolean): void {
    if (this.closed) return;
    if (suspended) {
      if (this.systemSuspended) return;
      this.systemSuspended = true;
      if (this.reconnectTimer) {
        clearTimeout(this.reconnectTimer);
        this.reconnectTimer = null;
      }
      this.suspendLiveStreams();
      return;
    }
    if (!this.systemSuspended) return;
    this.systemSuspended = false;
    if (typeof document === "undefined" || document.visibilityState === "visible") {
      this.cancelGraceTimer();
      this.resumeSuspended();
      this.probeLiveness();
    }
  }

  /** Open a new pane stream. Idempotently connects the socket on first use. */
  openStream(opts: OpenStreamOpts): RelayStream {
    const id = this.nextId++;
    const state: StreamState = {
      id,
      opts,
      mux: false,
      suspended: this.systemSuspended,
      closeEchoPending: false,
      hasOpened: false,
      onData: null,
      onOpened: null,
      onClosed: null,
    };
    this.streams.set(id, state);

    if (this.systemSuspended) {
      this.registerWakeListeners();
    } else {
      this.connect();
      // If the socket is already open, issue the initial open op now; otherwise
      // it is issued in ws.onopen for every live stream.
      this.sendOpen(state, false);
      // First stream on an already-open socket restarts the stream-gated
      // heartbeat (onopen handles the fresh-connect case).
      this.syncHeartbeat();
      // A stream opened while the page is hidden (e.g. a route change in a
      // background tab) opens normally, then falls under the same suspension
      // rule — start the grace timer if none is running (it may have already
      // fired for the previously-live set).
      if (typeof document !== "undefined" && document.visibilityState === "hidden") {
        this.startGraceTimer();
      }
    }

    const streams = this.streams;
    return {
      get mux(): boolean {
        return streams.get(id)?.mux ?? false;
      },
      send: (data) => this.sendData(id, data),
      resize: (cols, rows) => {
        const s = this.streams.get(id);
        if (s) {
          s.opts = { ...s.opts, cols, rows };
        }
        this.sendControl({ op: "resize", id, cols, rows });
      },
      setWindowId: (windowId) => {
        // Keep the stream's re-open target fresh on a same-session ride. No wire
        // op — the live PTY already tracks the new active window; this only
        // updates what a later reconnect will re-`open` (M1 fix).
        const s = this.streams.get(id);
        if (s) {
          s.opts = { ...s.opts, windowId };
        }
      },
      switchWindow: (switchOpts) => this.switchStream(id, switchOpts),
      close: () => this.closeStream(id),
      onData: (cb) => {
        const s = this.streams.get(id);
        if (s) s.onData = cb;
      },
      onOpened: (cb) => {
        const s = this.streams.get(id);
        if (s) s.onOpened = cb;
      },
      onClosed: (cb) => {
        const s = this.streams.get(id);
        if (s) s.onClosed = cb;
      },
    };
  }

  /** Permanently close the mux (tab unload). No reconnect after. Also tears
   *  down the heartbeat/wake-probe timers and listeners. */
  close(): void {
    this.closed = true;
    registerBackendSyncRequester(null);
    this.removeWakeListeners();
    this.stopHeartbeat();
    this.cancelGraceTimer();
    if (this.reconnectTimer) {
      clearTimeout(this.reconnectTimer);
      this.reconnectTimer = null;
    }
    this.streams.clear();
    if (this.ws) {
      this.ws.onclose = null; // suppress the reconnect path on an intentional close
      this.ws.close();
      this.ws = null;
    }
  }

  /** Pre-open the `/ws/terminals` socket so its handshake overlaps with route
   *  data fetches and terminal mount before the first `openStream` arrives. */
  preconnect(): void {
    this.connect();
  }

  /** True while the underlying socket is open (consumed by the wsRef adapter's
   *  readyState shim in terminal-client.tsx). */
  isOpen(): boolean {
    return this.ws?.readyState === WebSocket.OPEN;
  }

  private connect(): void {
    if (this.closed || this.systemSuspended) return;
    this.registerWakeListeners();
    if (
      this.ws &&
      (this.ws.readyState === WebSocket.OPEN || this.ws.readyState === WebSocket.CONNECTING)
    ) {
      return;
    }
    if (hasLegacyRelayParam()) {
      this.relayLegacy = true;
    }
    if (hasEncNoneParam()) {
      this.encNone = true;
    }
    this.zstdEnabled = false;
    const traceSwitch = isSwitchTraceEnabled();
    if (traceSwitch) {
      registerBackendSyncRequester((seq, clientMonoMs) => {
        if (!this.ws || this.ws.readyState !== WebSocket.OPEN) return false;
        this.sendControl({ op: "trace_sync", seq, clientMonoMs });
        return true;
      });
    }
    const ws = new WebSocket(terminalsSocketURL(this.relayLegacy, this.encNone, traceSwitch));
    ws.binaryType = "arraybuffer";
    this.ws = ws;

    ws.onopen = () => {
      this.zstdEnabled = false;
      this.openedAt = Date.now();
      this.backoff = RECONNECT_BASE_MS;
      // Re-issue open for every live stream. On a fresh connect for a new
      // stream (`hasOpened === false`) omit `noSelect`; on a socket reconnect
      // (`hasOpened === true`) carry `noSelect: true` so a reconnecting viewer
      // never mutates tmux's active window. Suspended streams are skipped:
      // only the `visible` / system-resume transition may re-open them.
      for (const s of this.streams.values()) {
        if (!s.suspended) this.sendOpen(s, s.hasOpened);
      }
      this.syncHeartbeat();
    };

    ws.onmessage = (e: MessageEvent) => {
      // ANY inbound frame — binary data or text control — is proof of life
      // (a busy terminal never needs a pong to prove liveness).
      this.noteInbound();
      if (typeof e.data === "string") {
        this.handleControl(e.data);
      } else {
        this.handleData(e.data as ArrayBuffer);
      }
    };

    ws.onclose = () => {
      this.zstdEnabled = false;
      for (const s of this.streams.values()) {
        s.mux = false;
      }
      this.stopHeartbeat();
      this.scheduleReconnect();
    };

    ws.onerror = () => {
      // onclose follows onerror in every engine; let it drive the reconnect.
    };
  }

  private scheduleReconnect(): void {
    if (this.closed || this.systemSuspended || this.reconnectTimer) return;
    // No live streams → let the socket stay closed; the next openStream (or a
    // resume of suspended streams) reconnects. This keeps an idle or fully
    // suspended tab from holding a terminals socket open.
    if (this.liveCount() === 0) {
      this.ws = null;
      return;
    }
    const delay = this.backoff;
    this.backoff = Math.min(this.backoff * 2, RECONNECT_CAP_MS);
    this.reconnectTimer = setTimeout(() => {
      this.reconnectTimer = null;
      this.connect();
    }, delay);
  }

  // --- Hidden-page stream suspension (260903-xj0w) ---------------------------

  /** Streams that are live server-side (not suspended). Every "are there
   *  streams" gate — heartbeat, reconnect, wake probes — keys on this, so a
   *  fully suspended tab behaves like an idle one (socket allowed to stay
   *  closed, no pings, no probes). */
  private liveCount(): number {
    let n = 0;
    for (const s of this.streams.values()) {
      if (!s.suspended) n++;
    }
    return n;
  }

  /** Arm the hidden-page grace timer (idempotent). Fires only if the page is
   *  still hidden — the `visible` transition cancels it (quick app-switches
   *  cost nothing). */
  private startGraceTimer(): void {
    if (this.closed || this.graceTimer) return;
    this.graceTimer = setTimeout(() => {
      this.graceTimer = null;
      if (typeof document !== "undefined" && document.visibilityState === "hidden") {
        this.suspendLiveStreams();
      }
    }, HIDDEN_RELEASE_GRACE_MS);
  }

  private cancelGraceTimer(): void {
    if (this.graceTimer) {
      clearTimeout(this.graceTimer);
      this.graceTimer = null;
    }
  }

  /** Suspend every live stream: send its `close` op (the server tears down the
   *  attach client + PTY) but KEEP it in the map, marked suspended, with its
   *  current opts — the `visible` transition re-opens it. Also the immediate
   *  path for `pagehide`/`freeze` (no grace: a frozen page's timers stop, and
   *  a navigated-away page must not hold attach clients). */
  private suspendLiveStreams(): void {
    if (this.closed) return;
    this.cancelGraceTimer();
    for (const s of this.streams.values()) {
      if (s.suspended) continue;
      s.suspended = true;
      s.mux = false;
      // The echo shield arms only when the close op actually goes out — a
      // close dropped on a non-OPEN socket produces no echo (the server-side
      // stream dies with the socket), and a stale pending mark would wrongly
      // swallow a later genuine PTY-EOF 1000.
      if (this.ws && this.ws.readyState === WebSocket.OPEN) {
        s.closeEchoPending = true;
      }
      if (isSwitchTraceEnabled()) {
        recordSwitchTraceStage({
          stage: "stream_close_send",
          windowId: s.opts.windowId,
          streamId: s.id,
          isolate: Boolean(s.opts.isolate),
          role: roleForIsolate(s.opts.isolate),
        });
      }
      this.sendControl({ op: "close", id: s.id });
    }
    // Zero live streams ⇒ the stream-gated heartbeat stops.
    this.syncHeartbeat();
  }

  /** Re-open every suspended stream with its current opts (kept fresh by
   *  resize/setWindowId even while suspended, so a pre-suspension same-session
   *  ride re-opens the ridden-to window). Always carries `noSelect: true` so
   *  resuming a stale background/sleeping tab never yanks active viewers. */
  private resumeSuspended(): void {
    if (this.closed || this.systemSuspended) return;
    let resumed = false;
    for (const s of this.streams.values()) {
      if (!s.suspended) continue;
      s.suspended = false;
      // Mark opened ahead of connect() so if the socket was closed while
      // suspended, ws.onopen also sends `noSelect: true`.
      s.hasOpened = true;
      resumed = true;
      if (this.ws && this.ws.readyState === WebSocket.OPEN) {
        this.sendOpen(s, true);
      }
    }
    if (!resumed) return;
    // A drop while fully suspended scheduled no reconnect (liveCount was 0),
    // so the socket may be gone — reconnect it; ws.onopen re-issues `open`
    // for every live stream, including the just-resumed ones. No-op when the
    // socket is OPEN/CONNECTING.
    this.connect();
    this.syncHeartbeat();
  }

  // --- Liveness: heartbeat + wake probes (260723-rma2) ----------------------

  /** Record proof of life: ANY inbound frame clears the outstanding-ping clock
   *  and cancels a pending wake-probe deadline. */
  private noteInbound(): void {
    this.outstandingPingSince = null;
    if (this.wakeProbeTimer) {
      clearTimeout(this.wakeProbeTimer);
      this.wakeProbeTimer = null;
    }
  }

  /** Reconcile the stream-gated heartbeat with the current state: running iff
   *  the socket is OPEN and ≥1 live stream exists. Idempotent — called from
   *  every gate transition (onopen, openStream, closeStream, a stream-level
   *  `closed`, onclose, close()). Never connects a closed socket. */
  private syncHeartbeat(): void {
    const shouldRun =
      !this.closed && this.ws !== null && this.ws.readyState === WebSocket.OPEN && this.liveCount() > 0;
    if (shouldRun && !this.heartbeatTimer) {
      this.outstandingPingSince = null;
      this.heartbeatTimer = setInterval(() => this.heartbeatTick(), HEARTBEAT_INTERVAL_MS);
    } else if (!shouldRun && this.heartbeatTimer) {
      this.stopHeartbeat();
    }
  }

  private stopHeartbeat(): void {
    if (this.heartbeatTimer) {
      clearInterval(this.heartbeatTimer);
      this.heartbeatTimer = null;
    }
    this.outstandingPingSince = null;
    if (this.wakeProbeTimer) {
      clearTimeout(this.wakeProbeTimer);
      this.wakeProbeTimer = null;
    }
  }

  /** One heartbeat tick: enforce liveness against the outstanding ping, then
   *  send this tick's ping. The clock starts only when a ping ACTUALLY goes out
   *  (hidden-tab guard — timer throttling delaying our own pings can never
   *  force-close a healthy socket) and any inbound frame clears it. */
  private heartbeatTick(): void {
    if (!this.ws || this.ws.readyState !== WebSocket.OPEN || this.liveCount() === 0) return;
    if (
      this.outstandingPingSince !== null &&
      Date.now() - this.outstandingPingSince >= LIVENESS_TIMEOUT_MS
    ) {
      this.forceClose();
      return;
    }
    this.sendPing();
  }

  /** Send a liveness ping (a JSON control op with NO stream id), starting the
   *  outstanding-ping clock if none is outstanding. */
  private sendPing(): void {
    this.sendControl({ op: "ping" });
    if (this.outstandingPingSince === null) {
      this.outstandingPingSince = Date.now();
    }
  }

  /** Force-close a presumed half-open dead socket so the EXISTING reconnect
   *  machinery takes over. Distinct from public close(): does NOT set `closed`
   *  and does NOT null `ws.onclose` — a local ws.close() fires `onclose`
   *  client-side even when the TCP peer is gone, driving scheduleReconnect()
   *  and the re-`open` of every live stream. */
  private forceClose(): void {
    if (this.closed || !this.ws) return;
    this.ws.close();
  }

  /** Fast liveness probe for wake events and stalled switches. No-ops with
   *  zero live streams — the idle socket deliberately stays closed and is never
   *  resurrected. Otherwise: a pending reconnect timer fires immediately with
   *  backoff reset to base; an OPEN socket gets a probe ping with a short
   *  deadline (any inbound frame cancels; silence force-closes). An optional
   *  minimum open age gives a fresh attachment time to deliver its redraw. */
  probeLiveness(minOpenMs = 0): void {
    if (this.closed || this.systemSuspended || this.liveCount() === 0) return;
    if (this.reconnectTimer) {
      clearTimeout(this.reconnectTimer);
      this.reconnectTimer = null;
      this.backoff = RECONNECT_BASE_MS;
      this.connect();
      return;
    }
    if (
      this.ws?.readyState === WebSocket.OPEN &&
      !this.wakeProbeTimer &&
      Date.now() - this.openedAt >= minOpenMs
    ) {
      this.sendPing();
      this.wakeProbeTimer = setTimeout(() => {
        this.wakeProbeTimer = null;
        this.forceClose();
      }, WAKE_PROBE_TIMEOUT_MS);
    }
  }

  /** Register the instance-owned wake-probe listeners (idempotent; removed on
   *  permanent close()). Environment-guarded — test stubs and non-browser
   *  contexts without addEventListener are silently skipped. */
  private registerWakeListeners(): void {
    if (this.wakeListenersRegistered) return;
    if (typeof document !== "undefined" && typeof document.addEventListener === "function") {
      document.addEventListener("visibilitychange", this.onVisibilityEvent);
      // Page Lifecycle freeze (Chromium): the browser may freeze a hidden page
      // before the grace timer fires — release immediately. Harmless where the
      // event never fires.
      document.addEventListener("freeze", this.onImmediateReleaseEvent);
    }
    if (typeof window !== "undefined" && typeof window.addEventListener === "function") {
      window.addEventListener("online", this.onWakeEvent);
      window.addEventListener("pageshow", this.onWakeEvent);
      // pagehide = unload or bfcache entry — release immediately. On a real
      // unload the close ops merely speed server-side teardown; on a bfcache
      // restore, visibilitychange→visible resumes.
      window.addEventListener("pagehide", this.onImmediateReleaseEvent);
    }
    this.removePowerListener = onShellPowerChanged(({ suspended }) => {
      this.setSystemSuspended(suspended);
    });
    this.wakeListenersRegistered = true;
  }

  private removeWakeListeners(): void {
    if (!this.wakeListenersRegistered) return;
    if (typeof document !== "undefined" && typeof document.removeEventListener === "function") {
      document.removeEventListener("visibilitychange", this.onVisibilityEvent);
      document.removeEventListener("freeze", this.onImmediateReleaseEvent);
    }
    if (typeof window !== "undefined" && typeof window.removeEventListener === "function") {
      window.removeEventListener("online", this.onWakeEvent);
      window.removeEventListener("pageshow", this.onWakeEvent);
      window.removeEventListener("pagehide", this.onImmediateReleaseEvent);
    }
    if (this.removePowerListener) {
      this.removePowerListener();
      this.removePowerListener = null;
    }
    this.wakeListenersRegistered = false;
  }

  private sendOpen(s: StreamState, noSelect = false): void {
    if (!this.ws || this.ws.readyState !== WebSocket.OPEN) return;
    s.hasOpened = true;
    if (isSwitchTraceEnabled()) {
      recordSwitchTraceStage({
        stage: "stream_open_send",
        windowId: s.opts.windowId,
        streamId: s.id,
        isolate: Boolean(s.opts.isolate),
        role: roleForIsolate(s.opts.isolate),
        noSelect,
      });
    }
    this.sendControl({
      op: "open",
      id: s.id,
      server: s.opts.server,
      windowId: s.opts.windowId,
      cols: s.opts.cols,
      rows: s.opts.rows,
      ...(s.opts.isolate ? { isolate: true } : {}),
      ...(noSelect ? { noSelect: true } : {}),
    });
  }

  private switchStream(id: number, opts: SwitchStreamOpts): void {
    const s = this.streams.get(id);
    if (!s) return;
    s.opts = {
      ...s.opts,
      windowId: opts.windowId,
      cols: opts.cols,
      rows: opts.rows,
      ...(opts.isolate !== undefined ? { isolate: opts.isolate } : {}),
    };
    if (s.suspended) return;
    if (isSwitchTraceEnabled()) {
      recordSwitchTraceStage({
        stage: "stream_switch_send",
        windowId: s.opts.windowId,
        streamId: s.id,
        isolate: Boolean(s.opts.isolate),
        role: roleForIsolate(s.opts.isolate),
        noSelect: Boolean(opts.noSelect),
      });
    }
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
  }

  private closeStream(id: number): void {
    const s = this.streams.get(id);
    if (!s) return;
    this.streams.delete(id);
    // A suspended stream is already closed server-side — nothing to send.
    if (!s.suspended) {
      if (isSwitchTraceEnabled()) {
        recordSwitchTraceStage({
          stage: "stream_close_send",
          windowId: s.opts.windowId,
          streamId: s.id,
          isolate: Boolean(s.opts.isolate),
          role: roleForIsolate(s.opts.isolate),
        });
      }
      this.sendControl({ op: "close", id });
    }
    // Last stream gone ⇒ the stream-gated heartbeat stops (the idle socket is
    // deliberately left alone).
    this.syncHeartbeat();
  }

  private sendControl(msg: Record<string, unknown>): void {
    if (this.ws && this.ws.readyState === WebSocket.OPEN) {
      this.ws.send(JSON.stringify(msg));
    }
    // If not open yet, the op is (re)issued on ws.onopen (for `open`) or simply
    // dropped for resize/close of a not-yet-opened stream — a resize before
    // open is subsumed by the open op's cols/rows (kept current in openStream's
    // resize handler above), and a close before open removes the stream so its
    // eventual open (on a race) targets nothing.
  }

  /** Encode + send a binary data frame `[u32 BE streamId][payload]`. */
  private sendData(id: number, data: string | ArrayBufferView | ArrayBuffer): void {
    if (!this.ws || this.ws.readyState !== WebSocket.OPEN) return;
    const payload = toBytes(data);
    const frame = new Uint8Array(4 + payload.length);
    // Big-endian u32 stream id via direct byte stores — the same bytes
    // DataView.setUint32(0, id, false) writes, without the per-frame
    // DataView allocation on this per-keystroke path.
    frame[0] = (id >>> 24) & 0xff;
    frame[1] = (id >>> 16) & 0xff;
    frame[2] = (id >>> 8) & 0xff;
    frame[3] = id & 0xff;
    frame.set(payload, 4);
    this.ws.send(frame);
  }

  private handleControl(raw: string): void {
    let msg: {
      op?: string;
      id?: number;
      mux?: boolean;
      enc?: string;
      code?: number;
      reason?: string;
      stage?: string;
      windowId?: string;
      isolate?: boolean;
      bytes?: number;
      seq?: number;
      clientMonoMs?: number;
      serverMonoMs?: number;
    };
    try {
      msg = JSON.parse(raw);
    } catch {
      return; // malformed control frame — skip
    }
    // Id-less socket-level control ops (`pong`, `hello`, `trace_sync_ack`) MUST
    // be handled before the stream-id guard below (they address the socket, not
    // a stream).
    if (msg.op === "pong") return;
    if (msg.op === "hello") {
      this.zstdEnabled = msg.enc === "zstd";
      return;
    }
    if (msg.op === "trace_sync_ack") {
      if (
        isSwitchTraceEnabled() &&
        typeof msg.seq === "number" &&
        typeof msg.clientMonoMs === "number" &&
        typeof msg.serverMonoMs === "number"
      ) {
        alignBackendClockFromAck({
          seq: msg.seq,
          clientMonoMs: msg.clientMonoMs,
          serverMonoMs: msg.serverMonoMs,
        });
      }
      return;
    }
    if (msg.op === "trace") {
      if (
        isSwitchTraceEnabled() &&
        typeof msg.stage === "string" &&
        typeof msg.id === "number" &&
        typeof msg.serverMonoMs === "number"
      ) {
        recordBackendSwitchTrace({
          stage: msg.stage,
          id: msg.id,
          windowId: typeof msg.windowId === "string" ? msg.windowId : undefined,
          isolate: typeof msg.isolate === "boolean" ? msg.isolate : undefined,
          mux: typeof msg.mux === "boolean" ? msg.mux : undefined,
          bytes: typeof msg.bytes === "number" ? msg.bytes : undefined,
          code: typeof msg.code === "number" ? msg.code : undefined,
          serverMonoMs: msg.serverMonoMs,
        });
      }
      return;
    }
    if (typeof msg.id !== "number") return;
    const s = this.streams.get(msg.id);
    if (!s) return;
    switch (msg.op) {
      case "opened":
        // Wire FIFO: the suspension close's echo always precedes this open's
        // `opened` on the same connection, so a still-pending mark here means
        // the echo was lost with a dead socket — retire it so it cannot
        // swallow a later genuine PTY-EOF 1000.
        s.closeEchoPending = false;
        s.mux = msg.mux === true;
        if (isSwitchTraceEnabled()) {
          recordSwitchTraceStage({
            stage: "stream_opened_recv",
            windowId: s.opts.windowId,
            streamId: s.id,
            isolate: Boolean(s.opts.isolate),
            role: roleForIsolate(s.opts.isolate),
            mux: s.mux,
          });
        }
        s.onOpened?.();
        break;
      case "closed": {
        // The server echoes `closed` (1000) for a client `close` op — the one
        // a suspension just sent — and a racing 4004 may cross it. Swallow
        // every echo while suspended: retiring the stream would fire onClosed
        // and TerminalClient's probe re-open, defeating the suspension. A
        // window that died while hidden surfaces on resume instead, as a
        // fresh 4004 on the re-open.
        if (s.suspended) {
          if (msg.code === 1000 || msg.code === undefined) s.closeEchoPending = false;
          break;
        }
        // A fast resume beat the echo here: `suspended` is already cleared and
        // the re-open is in flight, but this `closed` 1000 is the suspension
        // close's echo, not the re-opened stream's fate. Swallow exactly one.
        // A 4004 is never the echo (the suspension close echoes 1000) and must
        // retire — the resume-time dead-window recovery depends on it.
        if (s.closeEchoPending && (msg.code === 1000 || msg.code === undefined)) {
          s.closeEchoPending = false;
          break;
        }
        const closeCode = typeof msg.code === "number" ? msg.code : 1000;
        if (isSwitchTraceEnabled()) {
          recordSwitchTraceStage({
            stage: "stream_closed_recv",
            windowId: s.opts.windowId,
            streamId: s.id,
            isolate: Boolean(s.opts.isolate),
            role: roleForIsolate(s.opts.isolate),
            code: closeCode,
          });
        }
        // A stream-level close (window not found, attach failed, or a graceful
        // close). Fire onClosed and retire the stream — the mux does not
        // re-open it (unlike a socket-level drop, handled in ws.onopen).
        this.streams.delete(msg.id);
        s.onClosed?.(closeCode, msg.reason ?? "closed");
        // The stream-gated heartbeat stops when the last stream retires.
        this.syncHeartbeat();
        break;
      }
      default:
        break;
    }
  }

  private handleData(buf: ArrayBuffer): void {
    const bytes = new Uint8Array(buf);
    if (!this.zstdEnabled) {
      if (bytes.byteLength < 4) return;
      const id = ((bytes[0] << 24) | (bytes[1] << 16) | (bytes[2] << 8) | bytes[3]) >>> 0;
      const s = this.streams.get(id);
      if (!s || !s.onData) return;
      s.onData(bytes.subarray(4));
      return;
    }
    if (bytes.byteLength < 5) return;
    const id = ((bytes[0] << 24) | (bytes[1] << 16) | (bytes[2] << 8) | bytes[3]) >>> 0;
    const flag = bytes[4];
    const s = this.streams.get(id);
    if (!s || !s.onData) return;
    if (flag === ENC_FLAG_RAW) {
      s.onData(bytes.subarray(5));
      return;
    }
    if (flag === ENC_FLAG_ZSTD) {
      try {
        s.onData(decompressZstd(bytes.subarray(5)));
      } catch {
        // Drop corrupt compressed frame safely without tearing down other streams.
      }
    }
  }
}

/** Normalize a send payload to bytes. Strings are UTF-8 encoded (keystrokes,
 *  SGR sequences, pasted text — the same wire form the old relay sent as a
 *  string frame, now carried as binary under the mux). */
const encoder = new TextEncoder();
function toBytes(data: string | ArrayBufferView | ArrayBuffer): Uint8Array {
  if (typeof data === "string") return encoder.encode(data);
  if (data instanceof ArrayBuffer) return new Uint8Array(data);
  return new Uint8Array(data.buffer, data.byteOffset, data.byteLength);
}

/** The process-wide singleton terminals mux. One socket per tab, lazily
 *  connected on the first openStream. */
export const relayMux = new RelayMux();
