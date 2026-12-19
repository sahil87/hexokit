import { describe, it, expect, beforeEach, afterEach, vi } from "vitest";
import {
  MAX_SWITCH_TRACE_EVENTS,
  MAX_SWITCH_TRACE_NAVS,
  alignBackendClockFromAck,
  beginSwitchTraceNav,
  clearSwitchTrace,
  disableSwitchTrace,
  enableSwitchTrace,
  getSwitchTraceSnapshot,
  isSwitchTraceEnabled,
  recordBackendSwitchTrace,
  recordSwitchTraceStage,
  registerBackendSyncRequester,
  resetSwitchTraceForTests,
  syncBackendClock,
} from "./switch-trace";

describe("switch-trace", () => {
  beforeEach(() => {
    resetSwitchTraceForTests();
    disableSwitchTrace();
    clearSwitchTrace();
  });

  afterEach(() => {
    vi.restoreAllMocks();
    resetSwitchTraceForTests();
    disableSwitchTrace();
  });

  it("defaults to disabled and makes zero performance.now() calls or allocations when disabled", () => {
    expect(isSwitchTraceEnabled()).toBe(false);
    const nowSpy = vi.spyOn(performance, "now");

    beginSwitchTraceNav({
      navId: 1,
      server: "default",
      fromWindowId: "@1",
      targetWindowId: "@2",
    });
    recordSwitchTraceStage({
      stage: "stream_open_send",
      windowId: "@2",
      streamId: 5,
    });
    recordBackendSwitchTrace({
      stage: "open_start",
      id: 5,
      windowId: "@2",
      serverMonoMs: 100,
    });
    const ack = alignBackendClockFromAck({ seq: 1, clientMonoMs: 10, serverMonoMs: 50 }, 14);

    expect(ack).toBeNull();
    expect(nowSpy).not.toHaveBeenCalled();
    const snap = getSwitchTraceSnapshot();
    expect(snap.enabled).toBe(false);
    expect(snap.navigations).toHaveLength(0);
    expect(snap.events).toHaveLength(0);
  });

  it("correlates host and borrowed tiles under the same navId and computes separate writeCompleteMs and rafWaitMs", () => {
    enableSwitchTrace();
    expect(isSwitchTraceEnabled()).toBe(true);

    beginSwitchTraceNav({
      navId: 42,
      server: "hexokit",
      fromWindowId: "@1",
      targetWindowId: "@2",
      monoMs: 1000,
    });

    recordSwitchTraceStage({
      stage: "route_update",
      navId: 42,
      windowId: "@2",
      role: "host",
      monoMs: 1002,
    });
    recordSwitchTraceStage({
      stage: "stream_open_send",
      windowId: "@2",
      streamId: 10,
      isolate: false,
      monoMs: 1005,
    });
    recordSwitchTraceStage({
      stage: "stream_open_send",
      windowId: "@8",
      streamId: 11,
      isolate: true,
      monoMs: 1006,
    });

    recordSwitchTraceStage({
      stage: "xterm_write_complete",
      windowId: "@2",
      streamId: 10,
      isolate: false,
      bytes: 120,
      flushMode: "coalesced",
      monoMs: 1018,
    });
    recordSwitchTraceStage({
      stage: "first_raf_observed",
      windowId: "@2",
      streamId: 10,
      isolate: false,
      monoMs: 1026,
    });

    recordSwitchTraceStage({
      stage: "xterm_write_complete",
      windowId: "@8",
      streamId: 11,
      isolate: true,
      bytes: 300,
      flushMode: "coalesced",
      monoMs: 1030,
    });
    recordSwitchTraceStage({
      stage: "first_raf_observed",
      windowId: "@8",
      streamId: 11,
      isolate: true,
      monoMs: 1041,
    });

    const snap = getSwitchTraceSnapshot();
    expect(snap.navigations).toHaveLength(1);
    const nav = snap.navigations[0];
    expect(nav.navId).toBe(42);
    expect(nav.targetWindowId).toBe("@2");
    expect(nav.writeCompleteMs).toBe(18);
    expect(nav.rafWaitMs).toBe(8);
    expect(nav.borrowedWriteCompleteMs).toBe(30);
    expect(nav.borrowedRafWaitMs).toBe(11);

    const hostWrite = snap.events.find(
      (e) => e.stage === "xterm_write_complete" && e.windowId === "@2",
    );
    const borrowedWrite = snap.events.find(
      (e) => e.stage === "xterm_write_complete" && e.windowId === "@8",
    );
    expect(hostWrite?.role).toBe("host");
    expect(hostWrite?.navId).toBe(42);
    expect(hostWrite?.targetWindowId).toBe("@2");
    expect(borrowedWrite?.role).toBe("borrowed");
    expect(borrowedWrite?.navId).toBe(42);
    expect(borrowedWrite?.targetWindowId).toBe("@2");
  });

  it("aligns backend monotonic timestamps onto browser monotonic axis with explicit uncertainty", async () => {
    enableSwitchTrace();
    const sentFrames: Array<{ seq: number; clientMonoMs: number }> = [];
    registerBackendSyncRequester((seq, clientMonoMs) => {
      sentFrames.push({ seq, clientMonoMs });
      queueMicrotask(() => {
        // Simulate server clock ahead by +5000ms, RTT = 10ms (sent at clientMonoMs, recv at clientMonoMs + 10).
        alignBackendClockFromAck(
          { seq, clientMonoMs, serverMonoMs: clientMonoMs + 5000 + 5 },
          clientMonoMs + 10,
        );
      });
      return true;
    });

    const alignment = await syncBackendClock();
    expect(alignment).not.toBeNull();
    expect(alignment?.offsetMs).toBe(5000);
    expect(alignment?.rttMs).toBe(10);
    expect(alignment?.uncertaintyMs).toBe(5);

    beginSwitchTraceNav({
      navId: 7,
      server: "srv",
      fromWindowId: "@1",
      targetWindowId: "@2",
      monoMs: 100,
    });
    recordSwitchTraceStage({
      stage: "stream_open_send",
      windowId: "@2",
      streamId: 3,
      isolate: false,
      monoMs: 102,
    });
    recordBackendSwitchTrace({
      stage: "open_done",
      id: 3,
      windowId: "@2",
      mux: true,
      serverMonoMs: 5104,
    });
    recordBackendSwitchTrace({
      stage: "first_data",
      id: 3,
      windowId: "@2",
      mux: true,
      bytes: 256,
      serverMonoMs: 5108,
    });

    const snap = getSwitchTraceSnapshot();
    const openDone = snap.events.find((e) => e.stage === "backend_stream_open_done");
    const firstData = snap.events.find((e) => e.stage === "backend_stream_first_data");
    expect(openDone?.proc).toBe("backend");
    expect(openDone?.monoMs).toBe(5104);
    expect(openDone?.alignedMs).toBe(104);
    expect(openDone?.relMs).toBe(4);
    expect(firstData?.alignedMs).toBe(108);
    expect(firstData?.bytes).toBe(256);
  });

  it("enforces bounded ring buffers and payload-free sanitization", () => {
    enableSwitchTrace();
    for (let i = 1; i <= MAX_SWITCH_TRACE_NAVS + 25; i++) {
      beginSwitchTraceNav({
        navId: i,
        server: "srv",
        fromWindowId: "@1",
        targetWindowId: "@2",
        monoMs: i * 10,
      });
    }
    for (let j = 0; j < MAX_SWITCH_TRACE_EVENTS + 100; j++) {
      recordSwitchTraceStage({
        stage: "route_update",
        windowId: "@2\x1b[31mSECRET",
        overlayReason: "confirm\n\r\t",
        monoMs: 5000 + j,
        // Extra unsafe field cast to prove runtime sanitizer allowlist strips it.
        ...({ text: "TERMINAL_SECRET_TEXT" } as Record<string, unknown>),
      });
    }

    const snap = getSwitchTraceSnapshot();
    expect(snap.navigations).toHaveLength(MAX_SWITCH_TRACE_NAVS);
    expect(snap.events).toHaveLength(MAX_SWITCH_TRACE_EVENTS);
    const last = snap.events[snap.events.length - 1];
    expect(last.windowId).toBe("@2[31mSECRET");
    expect(last.overlayReason).toBe("confirm");
    expect("text" in (last as unknown as Record<string, unknown>)).toBe(false);
    expect(JSON.stringify(snap)).not.toContain("TERMINAL_SECRET_TEXT");
  });

  it("ignores unknown and Object.prototype stage keys in recordBackendSwitchTrace", () => {
    enableSwitchTrace();
    for (const badStage of ["toString", "constructor", "__proto__", "valueOf", "unknown"]) {
      recordBackendSwitchTrace({
        stage: badStage,
        id: 1,
        windowId: "@2",
        serverMonoMs: 123.4,
      });
    }
    expect(getSwitchTraceSnapshot().events).toHaveLength(0);
  });
});
