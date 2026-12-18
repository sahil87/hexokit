/**
 * Shared pure timing, percentile, WebSocket stamp, and xterm buffer-polling
 * helpers for performance specs (`echo-latency.spec.ts` and
 * `tests/bench/terminal-bench.spec.ts`).
 */
import type { Page } from "@playwright/test";

export interface Percentiles {
  p50: number;
  p95: number;
  p99: number;
}

/** Percentile of a sample set (linear interpolation), p in [0, 100]. */
export function percentile(values: number[], p: number): number {
  if (values.length === 0) return NaN;
  const sorted = [...values].sort((a, b) => a - b);
  if (sorted.length === 1) return sorted[0];
  const rank = (p / 100) * (sorted.length - 1);
  const lo = Math.floor(rank);
  const hi = Math.ceil(rank);
  if (lo === hi) return sorted[lo];
  return sorted[lo] + (sorted[hi] - sorted[lo]) * (rank - lo);
}

/** Return { p50, p95, p99 } rounded to 2 decimal places (or NaN if empty). */
export function percentiles(values: number[]): Percentiles {
  const round2 = (n: number) => (Number.isFinite(n) ? Number(n.toFixed(2)) : n);
  return {
    p50: round2(percentile(values, 50)),
    p95: round2(percentile(values, 95)),
    p99: round2(percentile(values, 99)),
  };
}

/**
 * Init script: wrap WebSocket.prototype.send so every 1-byte keystroke send
 * (legacy 1-char string or 5-byte `[u32 BE streamId][1B payload]` mux binary
 * frame) stamps `window.__rkSendAt = performance.now()`.
 */
export const INSTALL_SEND_STAMP = () => {
  const w = window as unknown as { __rkSendAt?: number };
  const orig = WebSocket.prototype.send;
  WebSocket.prototype.send = function (data: Parameters<WebSocket["send"]>[0]) {
    let len = -1;
    if (typeof data === "string") {
      len = data.length === 1 ? 1 : -1;
    } else if (data instanceof ArrayBuffer) {
      len = data.byteLength === 5 ? 1 : -1;
    } else if (ArrayBuffer.isView(data)) {
      len = data.byteLength === 5 ? 1 : -1;
    }
    if (len === 1) {
      w.__rkSendAt = performance.now();
    }
    return orig.call(this, data);
  };
};

/**
 * Init script: wrap WebSocket constructor to stamp `window.__rkRecvAt` on the
 * first inbound frame after `__rkSendAt` is set.
 */
export const INSTALL_RECV_STAMP = () => {
  const w = window as unknown as { __rkSendAt?: number; __rkRecvAt?: number };
  const OrigWS = window.WebSocket;
  const Wrapped = function (
    this: WebSocket,
    url: string | URL,
    protocols?: string | string[],
  ) {
    const ws = new OrigWS(url, protocols);
    ws.addEventListener("message", () => {
      if (w.__rkSendAt !== undefined && w.__rkRecvAt === undefined) {
        w.__rkRecvAt = performance.now();
      }
    });
    return ws;
  } as unknown as { prototype: WebSocket } & Record<string, unknown>;
  Wrapped.prototype = OrigWS.prototype;
  for (const k of ["CONNECTING", "OPEN", "CLOSING", "CLOSED"] as const) {
    Wrapped[k] = (OrigWS as unknown as Record<string, unknown>)[k];
  }
  (window as unknown as { WebSocket: unknown }).WebSocket = Wrapped;
};

/** Check whether `window.__rkTerminals[windowId]` contains `marker` anywhere in buffer. */
export async function terminalBufferContains(
  page: Page,
  windowId: string,
  marker: string,
): Promise<boolean> {
  return page.evaluate(
    ({ windowId, marker }) => {
      const term = window.__rkTerminals?.[windowId];
      if (!term) return false;
      const buf = term.buffer.active;
      for (let y = 0; y < buf.length; y++) {
        if ((buf.getLine(y)?.translateToString(true) ?? "").includes(marker)) {
          return true;
        }
      }
      return false;
    },
    { windowId, marker },
  );
}

/**
 * Poll in-page on requestAnimationFrame until `marker` appears in
 * `window.__rkTerminals[windowId]`'s buffer (or reject after `timeoutMs`).
 * Returns the in-page timestamp (`performance.now()`) when visible.
 */
export async function waitForMarkerInTerminal(
  page: Page,
  windowId: string,
  marker: string,
  timeoutMs = 10_000,
): Promise<number> {
  return page.evaluate(
    async ({ windowId, marker, timeoutMs }) => {
      const start = performance.now();
      const deadline = start + timeoutMs;
      return await new Promise<number>((resolve, reject) => {
        const tick = () => {
          const term = window.__rkTerminals?.[windowId];
          if (term) {
            const buf = term.buffer.active;
            for (let y = 0; y < buf.length; y++) {
              if ((buf.getLine(y)?.translateToString(true) ?? "").includes(marker)) {
                resolve(performance.now());
                return;
              }
            }
          }
          if (performance.now() > deadline) {
            reject(new Error(`timeout waiting for marker ${marker} in ${windowId}`));
            return;
          }
          requestAnimationFrame(tick);
        };
        requestAnimationFrame(tick);
      });
    },
    { windowId, marker, timeoutMs },
  );
}

/** A single keystroke's latency, split into attributable segments (ms). */
export interface EchoTiming {
  /** send -> glyph-visible: the full perceived path. */
  full: number;
  /** send -> first inbound frame: network out + relay + tmux echo + back. */
  network: number;
  /** first inbound frame -> glyph-visible: rAF flush + xterm parse (render tail). */
  render: number;
}

/**
 * Dispatch one real keystroke and time how long until its glyph appears on
 * the cursor row of `window.__rkTerminals[windowId]`.
 */
export async function measureEcho(
  page: Page,
  windowId: string,
  ch: string,
  deadlineMs: number,
): Promise<EchoTiming> {
  const before = await page.evaluate(
    ({ windowId, ch }) => {
      const term = window.__rkTerminals?.[windowId];
      if (!term) throw new Error(`no registered terminal for ${windowId}`);
      const w = window as unknown as { __rkSendAt?: number; __rkRecvAt?: number };
      w.__rkSendAt = undefined;
      w.__rkRecvAt = undefined;
      const buf = term.buffer.active;
      const row = buf.getLine(buf.baseY + buf.cursorY)?.translateToString(true) ?? "";
      return row.split(ch).length - 1;
    },
    { windowId, ch },
  );

  await page.keyboard.press(ch);

  return page.evaluate(
    async ({ windowId, ch, before, deadlineMs }) => {
      const term = window.__rkTerminals?.[windowId];
      if (!term) throw new Error(`no registered terminal for ${windowId}`);

      const echoLanded = (): boolean => {
        const buf = term.buffer.active;
        const row =
          buf.getLine(buf.baseY + buf.cursorY)?.translateToString(true) ?? "";
        return row.split(ch).length - 1 > before;
      };

      const startWait = performance.now();
      return await new Promise<{ full: number; network: number; render: number }>(
        (resolve, reject) => {
          const deadline = startWait + deadlineMs;
          const tick = () => {
            if (echoLanded()) {
              const glyphAt = performance.now();
              const w = window as unknown as { __rkSendAt?: number; __rkRecvAt?: number };
              if (w.__rkSendAt === undefined) {
                reject(new Error("keystroke produced no WebSocket send"));
                return;
              }
              const recvAt = w.__rkRecvAt ?? glyphAt;
              resolve({
                full: glyphAt - w.__rkSendAt,
                network: recvAt - w.__rkSendAt,
                render: glyphAt - recvAt,
              });
              return;
            }
            if (performance.now() > deadline) {
              reject(new Error(`echo timeout for ${JSON.stringify(ch)}`));
              return;
            }
            requestAnimationFrame(tick);
          };
          requestAnimationFrame(tick);
        },
      );
    },
    { windowId, ch, before, deadlineMs },
  );
}

/**
 * Measure one keystroke's echo latency while a background stream is writing to
 * the same pane (presence-based scan across bottom `scanRows` rows).
 */
export async function measureEchoUnderLoad(
  page: Page,
  windowId: string,
  ch: string,
  deadlineMs: number,
  scanRows = 8,
): Promise<number> {
  await page.waitForFunction(
    ({ windowId, ch, scanRows }) => {
      const term = window.__rkTerminals?.[windowId];
      if (!term) return false;
      (window as unknown as { __rkSendAt?: number }).__rkSendAt = undefined;
      const buf = term.buffer.active;
      for (let y = Math.max(0, buf.length - scanRows); y < buf.length; y++) {
        if ((buf.getLine(y)?.translateToString(true) ?? "").includes(ch)) {
          return false;
        }
      }
      return true;
    },
    { windowId, ch, scanRows },
    { timeout: deadlineMs },
  );

  await page.keyboard.press(ch);

  return page.evaluate(
    async ({ windowId, ch, scanRows, deadlineMs }) => {
      const term = window.__rkTerminals?.[windowId];
      if (!term) throw new Error(`no registered terminal for ${windowId}`);
      const w = window as unknown as { __rkSendAt?: number };

      const echoLanded = (): boolean => {
        const buf = term.buffer.active;
        for (let y = Math.max(0, buf.length - scanRows); y < buf.length; y++) {
          if ((buf.getLine(y)?.translateToString(true) ?? "").includes(ch)) {
            return true;
          }
        }
        return false;
      };

      const startWait = performance.now();
      return await new Promise<number>((resolve, reject) => {
        const deadline = startWait + deadlineMs;
        const tick = () => {
          if (echoLanded()) {
            const glyphAt = performance.now();
            if (w.__rkSendAt === undefined) {
              reject(new Error("keystroke produced no WebSocket send"));
              return;
            }
            resolve(glyphAt - w.__rkSendAt);
            return;
          }
          if (performance.now() > deadline) {
            reject(new Error(`under-load echo timeout for ${JSON.stringify(ch)}`));
            return;
          }
          requestAnimationFrame(tick);
        };
        requestAnimationFrame(tick);
      });
    },
    { windowId, ch, scanRows, deadlineMs },
  );
}
