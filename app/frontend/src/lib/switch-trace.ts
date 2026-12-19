/**
 * Opt-in, low-overhead switch stage tracer.
 *
 * Disabled by default (`false`). Every instrumentation call site guards on
 * `isSwitchTraceEnabled()` (or delegates to helpers that check this single
 * module boolean first) so disabled runs execute zero `performance.now()`
 * reads, zero object/closure allocations, zero extra `requestAnimationFrame`
 * ticks, and zero extra WebSocket frames.
 *
 * Enabled via `?trace=switch` or `window.__rkSwitchTrace.enable()`.
 */

export type SwitchTraceRole = "host" | "borrowed";

export type SwitchTraceStage =
  | "click"
  | "route_update"
  | "select_post_start"
  | "select_post_settled"
  | "selected_window_update"
  | "stream_open_send"
  | "stream_switch_send"
  | "stream_close_send"
  | "stream_opened_recv"
  | "stream_closed_recv"
  | "first_matching_data"
  | "xterm_write_start"
  | "xterm_write_complete"
  | "first_raf_observed"
  | "backend_stream_open_start"
  | "backend_stream_open_done"
  | "backend_stream_switch_start"
  | "backend_stream_switch_done"
  | "backend_stream_first_data"
  | "backend_stream_close";

export type BackendTraceWireStage =
  | "open_start"
  | "open_done"
  | "switch_start"
  | "switch_done"
  | "first_data"
  | "close";

export interface SwitchTraceEvent {
  readonly navId: number;
  readonly targetWindowId: string;
  readonly windowId: string;
  readonly role?: SwitchTraceRole;
  readonly stage: SwitchTraceStage;
  readonly proc: "browser" | "backend" | "harness";
  /** Process-local monotonic timestamp in ms. */
  readonly monoMs: number;
  /** Timestamp aligned onto the browser monotonic clock (ms). */
  readonly alignedMs: number;
  /** Milliseconds relative to the correlated navigation's click timestamp. */
  readonly relMs?: number;
  readonly streamId?: number;
  readonly isolate?: boolean;
  readonly mux?: boolean;
  readonly noSelect?: boolean;
  readonly bytes?: number;
  readonly flushMode?: "immediate" | "coalesced";
  readonly code?: number;
  readonly overlayReason?: string;
  readonly activeWindowId?: string;
  readonly ok?: boolean;
}

export interface SwitchTraceNav {
  readonly navId: number;
  readonly server: string;
  readonly fromWindowId: string;
  readonly targetWindowId: string;
  readonly clickMonoMs: number;
  writeCompleteMonoMs?: number;
  firstRafMonoMs?: number;
  writeCompleteMs?: number;
  rafWaitMs?: number;
  borrowedWriteCompleteMonoMs?: number;
  borrowedFirstRafMonoMs?: number;
  borrowedWriteCompleteMs?: number;
  borrowedRafWaitMs?: number;
}

export interface ClockAlignment {
  readonly offsetMs: number;
  readonly rttMs: number;
  readonly uncertaintyMs: number;
  readonly seq: number;
  readonly measuredAtMonoMs: number;
}

export interface SwitchTraceSnapshot {
  readonly enabled: boolean;
  readonly clockOriginMs: number;
  readonly clockAlignment: ClockAlignment | null;
  readonly navigations: SwitchTraceNav[];
  readonly events: SwitchTraceEvent[];
}

export interface SwitchTraceHandle {
  enable: () => void;
  disable: () => void;
  isEnabled: () => boolean;
  clear: () => void;
  snapshot: () => SwitchTraceSnapshot;
  syncBackendClock: () => Promise<ClockAlignment | null>;
}

declare global {
  interface Window {
    __rkSwitchTrace?: SwitchTraceHandle;
  }
}

export const MAX_SWITCH_TRACE_EVENTS = 2000;
export const MAX_SWITCH_TRACE_NAVS = 200;

function mapBackendTraceStage(stage: string): SwitchTraceStage | undefined {
  switch (stage) {
    case "open_start":
      return "backend_stream_open_start";
    case "open_done":
      return "backend_stream_open_done";
    case "switch_start":
      return "backend_stream_switch_start";
    case "switch_done":
      return "backend_stream_switch_done";
    case "first_data":
      return "backend_stream_first_data";
    case "close":
      return "backend_stream_close";
    default:
      return undefined;
  }
}

const CONTROL_CHARS_RE = /[\u0000-\u001f\u007f]/g;

function sanitizeToken(raw: unknown, maxLen = 64): string {
  if (typeof raw !== "string") return "";
  return raw.replace(CONTROL_CHARS_RE, "").slice(0, maxLen);
}

function roundMs(value: number): number {
  return Math.round(value * 1000) / 1000;
}

function hasTraceSwitchParam(): boolean {
  const search = typeof window !== "undefined" ? window.location?.search : undefined;
  if (typeof search !== "string" || !search) return false;
  return new URLSearchParams(search).get("trace") === "switch";
}

function shouldExposeTraceHandle(): boolean {
  return (
    import.meta.env.DEV ||
    import.meta.env.VITE_RK_TEST_TERMINALS === "1" ||
    switchTraceEnabled
  );
}

let switchTraceEnabled = hasTraceSwitchParam();
let clockOriginMs = 0;
let clockAlignment: ClockAlignment | null = null;
let activeNav: SwitchTraceNav | null = null;
const navsById = new Map<number, SwitchTraceNav>();
const navOrder: SwitchTraceNav[] = [];
const events: SwitchTraceEvent[] = [];

type StreamMeta = {
  navId: number;
  targetWindowId: string;
  windowId: string;
  role: SwitchTraceRole;
};
const streamMetaById = new Map<number, StreamMeta>();

let nextSyncSeq = 1;
const pendingSyncs = new Map<
  number,
  { sentMonoMs: number; resolve: (alignment: ClockAlignment | null) => void; timer: ReturnType<typeof setTimeout> | null }
>();
let backendSyncRequester: ((seq: number, clientMonoMs: number) => boolean) | null = null;

export function isSwitchTraceEnabled(): boolean {
  return switchTraceEnabled;
}

export function enableSwitchTrace(): void {
  switchTraceEnabled = true;
  if (clockOriginMs === 0 && typeof performance !== "undefined") {
    clockOriginMs = roundMs(performance.now());
  }
  installSwitchTraceHandle();
}

export function disableSwitchTrace(): void {
  switchTraceEnabled = false;
}

export function clearSwitchTrace(): void {
  activeNav = null;
  navsById.clear();
  navOrder.length = 0;
  events.length = 0;
  streamMetaById.clear();
  for (const entry of pendingSyncs.values()) {
    if (entry.timer !== null) clearTimeout(entry.timer);
    entry.resolve(null);
  }
  pendingSyncs.clear();
}

export function roleForIsolate(isolate?: boolean): SwitchTraceRole {
  return isolate ? "borrowed" : "host";
}

function pushEvent(ev: SwitchTraceEvent): void {
  events.push(ev);
  if (events.length > MAX_SWITCH_TRACE_EVENTS) {
    events.splice(0, events.length - MAX_SWITCH_TRACE_EVENTS);
  }
}

function resolveCorrelation(opts: {
  navId?: number;
  targetWindowId?: string;
  windowId?: string;
  streamId?: number;
  role?: SwitchTraceRole;
  isolate?: boolean;
}): { navId: number; targetWindowId: string; nav: SwitchTraceNav | undefined } {
  if (opts.navId !== undefined) {
    const nav = navsById.get(opts.navId);
    return {
      navId: opts.navId,
      targetWindowId: sanitizeToken(opts.targetWindowId ?? nav?.targetWindowId ?? opts.windowId ?? ""),
      nav,
    };
  }
  if (activeNav) {
    return {
      navId: activeNav.navId,
      targetWindowId: sanitizeToken(opts.targetWindowId ?? activeNav.targetWindowId),
      nav: activeNav,
    };
  }
  if (opts.streamId !== undefined) {
    const streamMeta = streamMetaById.get(opts.streamId);
    if (streamMeta) {
      return {
        navId: streamMeta.navId,
        targetWindowId: streamMeta.targetWindowId,
        nav: navsById.get(streamMeta.navId),
      };
    }
  }
  return {
    navId: 0,
    targetWindowId: sanitizeToken(opts.targetWindowId ?? opts.windowId ?? ""),
    nav: undefined,
  };
}

function sanitizeAndBuildEvent(input: {
  navId?: number;
  targetWindowId?: string;
  windowId: string;
  role?: SwitchTraceRole;
  stage: SwitchTraceStage;
  proc: "browser" | "backend" | "harness";
  monoMs: number;
  alignedMs: number;
  streamId?: number;
  isolate?: boolean;
  mux?: boolean;
  noSelect?: boolean;
  bytes?: number;
  flushMode?: "immediate" | "coalesced";
  code?: number;
  overlayReason?: string;
  activeWindowId?: string;
  ok?: boolean;
}): SwitchTraceEvent {
  const corr = resolveCorrelation(input);
  const monoMs = roundMs(input.monoMs);
  const alignedMs = roundMs(input.alignedMs);
  const relMs =
    corr.nav !== undefined ? roundMs(alignedMs - corr.nav.clickMonoMs) : undefined;
  const windowId = sanitizeToken(input.windowId);
  const overlayReason = input.overlayReason !== undefined ? sanitizeToken(input.overlayReason) : undefined;
  const activeWindowId =
    input.activeWindowId !== undefined ? sanitizeToken(input.activeWindowId) : undefined;

  return {
    navId: corr.navId,
    targetWindowId: corr.targetWindowId,
    windowId,
    ...(input.role !== undefined ? { role: input.role } : {}),
    stage: input.stage,
    proc: input.proc,
    monoMs,
    alignedMs,
    ...(relMs !== undefined ? { relMs } : {}),
    ...(typeof input.streamId === "number" && Number.isFinite(input.streamId)
      ? { streamId: input.streamId }
      : {}),
    ...(input.isolate !== undefined ? { isolate: Boolean(input.isolate) } : {}),
    ...(input.mux !== undefined ? { mux: Boolean(input.mux) } : {}),
    ...(input.noSelect !== undefined ? { noSelect: Boolean(input.noSelect) } : {}),
    ...(typeof input.bytes === "number" && Number.isFinite(input.bytes)
      ? { bytes: Math.max(0, Math.trunc(input.bytes)) }
      : {}),
    ...(input.flushMode !== undefined ? { flushMode: input.flushMode } : {}),
    ...(typeof input.code === "number" && Number.isFinite(input.code)
      ? { code: Math.trunc(input.code) }
      : {}),
    ...(overlayReason !== undefined && overlayReason !== "" ? { overlayReason } : {}),
    ...(activeWindowId !== undefined && activeWindowId !== "" ? { activeWindowId } : {}),
    ...(input.ok !== undefined ? { ok: Boolean(input.ok) } : {}),
  };
}

export function beginSwitchTraceNav(opts: {
  navId: number;
  server: string;
  fromWindowId: string;
  targetWindowId: string;
  monoMs?: number;
}): number {
  if (!switchTraceEnabled) return opts.navId;
  const monoMs = roundMs(opts.monoMs ?? performance.now());
  const nav: SwitchTraceNav = {
    navId: opts.navId,
    server: sanitizeToken(opts.server),
    fromWindowId: sanitizeToken(opts.fromWindowId),
    targetWindowId: sanitizeToken(opts.targetWindowId),
    clickMonoMs: monoMs,
  };
  activeNav = nav;
  navsById.set(nav.navId, nav);
  navOrder.push(nav);
  if (navOrder.length > MAX_SWITCH_TRACE_NAVS) {
    const removed = navOrder.shift();
    if (removed) navsById.delete(removed.navId);
  }
  pushEvent(
    sanitizeAndBuildEvent({
      navId: nav.navId,
      targetWindowId: nav.targetWindowId,
      windowId: nav.targetWindowId,
      role: "host",
      stage: "click",
      proc: "browser",
      monoMs,
      alignedMs: monoMs,
    }),
  );
  return nav.navId;
}

export function recordSwitchTraceStage(input: {
  stage: SwitchTraceStage;
  windowId: string;
  navId?: number;
  targetWindowId?: string;
  role?: SwitchTraceRole;
  streamId?: number;
  isolate?: boolean;
  mux?: boolean;
  noSelect?: boolean;
  bytes?: number;
  flushMode?: "immediate" | "coalesced";
  code?: number;
  overlayReason?: string;
  activeWindowId?: string;
  ok?: boolean;
  monoMs?: number;
}): void {
  if (!switchTraceEnabled) return;
  const monoMs = input.monoMs ?? performance.now();
  const role =
    input.role ??
    (input.isolate !== undefined
      ? roleForIsolate(input.isolate)
      : input.streamId !== undefined
        ? streamMetaById.get(input.streamId)?.role
        : undefined);

  if (
    input.streamId !== undefined &&
    (input.stage === "stream_open_send" || input.stage === "stream_switch_send")
  ) {
    const corr = resolveCorrelation({
      navId: input.navId,
      targetWindowId: input.targetWindowId,
      windowId: input.windowId,
    });
    streamMetaById.set(input.streamId, {
      navId: corr.navId,
      targetWindowId: corr.targetWindowId,
      windowId: sanitizeToken(input.windowId),
      role: role ?? "host",
    });
  }

  const ev = sanitizeAndBuildEvent({
    ...input,
    ...(role !== undefined ? { role } : {}),
    proc: "browser",
    monoMs,
    alignedMs: monoMs,
  });
  pushEvent(ev);

  if (ev.navId > 0) {
    const nav = navsById.get(ev.navId);
    if (nav) {
      const isBorrowed = ev.role === "borrowed" || ev.isolate === true;
      if (ev.stage === "xterm_write_complete") {
        if (isBorrowed) {
          if (nav.borrowedWriteCompleteMonoMs === undefined) {
            nav.borrowedWriteCompleteMonoMs = ev.alignedMs;
            nav.borrowedWriteCompleteMs = roundMs(ev.alignedMs - nav.clickMonoMs);
          }
        } else if (ev.windowId === nav.targetWindowId && nav.writeCompleteMonoMs === undefined) {
          nav.writeCompleteMonoMs = ev.alignedMs;
          nav.writeCompleteMs = roundMs(ev.alignedMs - nav.clickMonoMs);
        }
      } else if (ev.stage === "first_raf_observed") {
        if (isBorrowed) {
          if (
            nav.borrowedWriteCompleteMonoMs !== undefined &&
            nav.borrowedFirstRafMonoMs === undefined
          ) {
            nav.borrowedFirstRafMonoMs = ev.alignedMs;
            nav.borrowedRafWaitMs = roundMs(ev.alignedMs - nav.borrowedWriteCompleteMonoMs);
          }
        } else if (
          ev.windowId === nav.targetWindowId &&
          nav.writeCompleteMonoMs !== undefined &&
          nav.firstRafMonoMs === undefined
        ) {
          nav.firstRafMonoMs = ev.alignedMs;
          nav.rafWaitMs = roundMs(ev.alignedMs - nav.writeCompleteMonoMs);
        }
      }
    }
  }
}

export function registerBackendSyncRequester(
  requester: ((seq: number, clientMonoMs: number) => boolean) | null,
): void {
  backendSyncRequester = requester;
}

export function alignBackendClockFromAck(
  ack: { seq: number; clientMonoMs: number; serverMonoMs: number },
  recvMonoMs?: number,
): ClockAlignment | null {
  if (!switchTraceEnabled) return null;
  const tRecv = recvMonoMs ?? performance.now();
  const pending = pendingSyncs.get(ack.seq);
  const tSend = pending ? pending.sentMonoMs : ack.clientMonoMs;
  const rttMs = Math.max(0, tRecv - tSend);
  const midpoint = (tSend + tRecv) / 2;
  const alignment: ClockAlignment = {
    offsetMs: roundMs(ack.serverMonoMs - midpoint),
    rttMs: roundMs(rttMs),
    uncertaintyMs: roundMs(rttMs / 2),
    seq: ack.seq,
    measuredAtMonoMs: roundMs(tRecv),
  };
  clockAlignment = alignment;
  if (pending) {
    if (pending.timer !== null) clearTimeout(pending.timer);
    pendingSyncs.delete(ack.seq);
    pending.resolve(alignment);
  }
  return alignment;
}

export function projectBackendMonoMs(serverMonoMs: number): number {
  if (!clockAlignment) return serverMonoMs;
  return serverMonoMs - clockAlignment.offsetMs;
}

export function recordBackendSwitchTrace(msg: {
  stage: string;
  id: number;
  windowId?: string;
  isolate?: boolean;
  mux?: boolean;
  bytes?: number;
  code?: number;
  serverMonoMs: number;
}): void {
  if (!switchTraceEnabled) return;
  const mappedStage = mapBackendTraceStage(msg.stage);
  if (!mappedStage) return;
  const streamMeta = streamMetaById.get(msg.id);
  const windowId = sanitizeToken(msg.windowId ?? streamMeta?.windowId ?? "");
  const role: SwitchTraceRole =
    msg.isolate !== undefined
      ? roleForIsolate(msg.isolate)
      : (streamMeta?.role ?? "host");
  const alignedMs = projectBackendMonoMs(msg.serverMonoMs);
  pushEvent(
    sanitizeAndBuildEvent({
      navId: streamMeta?.navId,
      targetWindowId: streamMeta?.targetWindowId,
      windowId,
      role,
      stage: mappedStage,
      proc: "backend",
      monoMs: msg.serverMonoMs,
      alignedMs,
      streamId: msg.id,
      isolate: msg.isolate,
      mux: msg.mux,
      bytes: msg.bytes,
      code: msg.code,
    }),
  );
}

export function syncBackendClock(timeoutMs = 2000): Promise<ClockAlignment | null> {
  if (!switchTraceEnabled || !backendSyncRequester) {
    return Promise.resolve(null);
  }
  const seq = nextSyncSeq++;
  const clientMonoMs = performance.now();
  return new Promise<ClockAlignment | null>((resolve) => {
    const timer = setTimeout(() => {
      if (pendingSyncs.delete(seq)) resolve(null);
    }, timeoutMs);
    pendingSyncs.set(seq, { sentMonoMs: clientMonoMs, resolve, timer });
    const sent = backendSyncRequester?.(seq, clientMonoMs) ?? false;
    if (!sent) {
      clearTimeout(timer);
      pendingSyncs.delete(seq);
      resolve(null);
    }
  });
}

export function getSwitchTraceSnapshot(): SwitchTraceSnapshot {
  return {
    enabled: switchTraceEnabled,
    clockOriginMs,
    clockAlignment,
    navigations: navOrder.map((n) => ({ ...n })),
    events: [...events],
  };
}

export function installSwitchTraceHandle(): void {
  if (typeof window === "undefined" || !shouldExposeTraceHandle()) return;
  if (window.__rkSwitchTrace) return;
  window.__rkSwitchTrace = {
    enable: enableSwitchTrace,
    disable: disableSwitchTrace,
    isEnabled: isSwitchTraceEnabled,
    clear: clearSwitchTrace,
    snapshot: getSwitchTraceSnapshot,
    syncBackendClock: () => syncBackendClock(),
  };
}

export function resetSwitchTraceForTests(): void {
  clearSwitchTrace();
  clockAlignment = null;
  switchTraceEnabled = hasTraceSwitchParam();
  clockOriginMs = 0;
  backendSyncRequester = null;
}

if (switchTraceEnabled && typeof performance !== "undefined") {
  clockOriginMs = roundMs(performance.now());
}
installSwitchTraceHandle();
