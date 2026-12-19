import { describe, it, expect } from "vitest";
import {
  CONFIRMATION_WINDOW_MS,
  collectSupersededWindowIds,
  isStaleSnapshotForSelection,
  onDeadline,
  onPostSettled,
  onSnapshot,
  overlayTargets,
  startOverlay,
} from "./switch-overlay";

const TOKEN_HELD = { snapshot: "held at settle" };
const TOKEN_NEWER = { snapshot: "newer" };

function settledOk(windowId = "@B", seq = 1) {
  const started = startOverlay("srv", windowId, seq, "@A");
  const settled = onPostSettled(
    started,
    seq,
    { kind: "resolved", resp: { ok: true, activeWindow: windowId } },
    TOKEN_HELD,
  );
  if (settled.overlay === null) throw new Error("overlay ended at settle");
  return settled.overlay;
}

describe("startOverlay", () => {
  it("starts pending with the server-scoped identity and seq", () => {
    expect(startOverlay("srv", "@B", 3)).toMatchObject({
      server: "srv",
      windowId: "@B",
      seq: 3,
      post: "pending",
    });
  });

  it("deadline is the 5s confirmation window", () => {
    expect(CONFIRMATION_WINDOW_MS).toBe(5000);
  });
});

describe("onSnapshot — confirm", () => {
  it("ends when a snapshot reports the overlay window active", () => {
    const overlay = startOverlay("srv", "@B", 1);
    const t = onSnapshot(overlay, { server: "srv", activeWindowId: "@B", token: TOKEN_HELD });
    expect(t).toEqual({ overlay: null, ended: "confirm" });
  });

  it("does not prematurely confirm against the stale pre-click snapshot on rapid A -> B -> A return", () => {
    const preClickToken = { snapshot: "stale-A" };
    const inFlightBToken = { snapshot: "in-flight-B" };
    const freshAToken = { snapshot: "fresh-A" };
    const overlay = startOverlay("srv", "@A", 2, "@A", preClickToken, "@B");

    // Stale snapshot held at click time still reports @A — must NOT confirm.
    expect(onSnapshot(overlay, { server: "srv", activeWindowId: "@A", token: preClickToken })).toEqual({
      overlay,
      ended: null,
    });

    // POST for @A verifies while SSE still holds the stale snapshot.
    const settled = onPostSettled(
      overlay,
      2,
      { kind: "resolved", resp: { ok: true, activeWindow: "@A" } },
      preClickToken,
    );
    expect(settled.ended).toBeNull();
    if (!settled.overlay) throw new Error("expected overlay to stay active");

    // In-flight SSE snapshot from the earlier A -> B switch reports @B — must NOT bounce back to @B.
    expect(
      onSnapshot(settled.overlay, { server: "srv", activeWindowId: "@B", token: inFlightBToken }),
    ).toEqual({
      overlay: settled.overlay,
      ended: null,
    });

    // Newer SSE snapshot finally confirming @A ends the overlay cleanly.
    expect(
      onSnapshot(settled.overlay, { server: "srv", activeWindowId: "@A", token: freshAToken }),
    ).toEqual({
      overlay: null,
      ended: "confirm",
    });
  });

  it("does not prematurely confirm against an intermediate pre-POST snapshot on rapid A -> B -> A return", () => {
    const preClickToken = { snapshot: "stale-A-1" };
    const intermediateAToken = { snapshot: "stale-A-2" };
    const inFlightBToken = { snapshot: "in-flight-B" };
    const freshAToken = { snapshot: "fresh-A" };
    const overlay = startOverlay("srv", "@A", 2, "@A", preClickToken, "@B");

    // A newer-token pre-POST snapshot (e.g. triggered by a concurrent attach/resize
    // before B's select landed) still reports @A while POST @A is pending — must NOT
    // end the overlay, or the following in-flight @B snapshot would bounce the URL back.
    expect(
      onSnapshot(overlay, { server: "srv", activeWindowId: "@A", token: intermediateAToken }),
    ).toEqual({
      overlay,
      ended: null,
    });

    // In-flight @B snapshot arrives while POST @A is still pending — overlay holds.
    expect(
      onSnapshot(overlay, { server: "srv", activeWindowId: "@B", token: inFlightBToken }),
    ).toEqual({
      overlay,
      ended: null,
    });

    const settled = onPostSettled(
      overlay,
      2,
      { kind: "resolved", resp: { ok: true, activeWindow: "@A" } },
      inFlightBToken,
    );
    expect(settled.ended).toBeNull();
    if (!settled.overlay) throw new Error("expected overlay to stay active");

    // Post-settle snapshot confirming @A ends the overlay cleanly.
    expect(
      onSnapshot(settled.overlay, { server: "srv", activeWindowId: "@A", token: freshAToken }),
    ).toEqual({
      overlay: null,
      ended: "confirm",
    });
  });

  it("still confirms immediately on the held snapshot when switching into another session's already-active window", () => {
    const token = { snapshot: "current" };
    const overlay = startOverlay("srv", "@B", 1, "@A", token, "@A");
    expect(onSnapshot(overlay, { server: "srv", activeWindowId: "@B", token })).toEqual({
      overlay: null,
      ended: "confirm",
    });
  });

  it("holds while the snapshot still reports the previous window and no POST settled", () => {
    const overlay = startOverlay("srv", "@B", 1);
    const t = onSnapshot(overlay, { server: "srv", activeWindowId: "@A", token: TOKEN_NEWER });
    expect(t).toEqual({ overlay, ended: null });
  });

  it("never confirms on a colliding window id from another server", () => {
    const overlay = startOverlay("srvA", "@5", 1);
    const t = onSnapshot(overlay, { server: "srvB", activeWindowId: "@5", token: TOKEN_NEWER });
    expect(t).toEqual({ overlay, ended: null });
  });

  it("does not end a settled overlay on another server's newer snapshot", () => {
    const overlay = settledOk("@5");
    const t = onSnapshot(overlay, { server: "other", activeWindowId: "@9", token: TOKEN_NEWER });
    expect(t.ended).toBeNull();
  });
});

describe("onPostSettled", () => {
  it("a 200 before the snapshot keeps the overlay and records the held snapshot", () => {
    const overlay = startOverlay("srv", "@B", 1);
    const t = onPostSettled(
      overlay,
      1,
      { kind: "resolved", resp: { ok: true, activeWindow: "@B" } },
      TOKEN_HELD,
    );
    expect(t.ended).toBeNull();
    expect(t.overlay).toMatchObject({ post: "verified", snapshotAtSettle: TOKEN_HELD });
  });

  it("does not bounce on the stale snapshot still held at settle", () => {
    const settled = settledOk("@B");
    const t = onSnapshot(settled, { server: "srv", activeWindowId: "@A", token: TOKEN_HELD });
    expect(t).toEqual({ overlay: settled, ended: null });
  });

  it("a 200 without activeWindow (older daemon) keeps waiting for the snapshot", () => {
    const overlay = startOverlay("srv", "@B", 1);
    const t = onPostSettled(overlay, 1, { kind: "resolved", resp: { ok: true } }, TOKEN_HELD);
    expect(t.ended).toBeNull();
    expect(t.overlay?.post).toBe("ok");
  });

  it("a 200 reporting a different active window ends immediately", () => {
    const overlay = startOverlay("srv", "@B", 1);
    const t = onPostSettled(
      overlay,
      1,
      { kind: "resolved", resp: { ok: true, activeWindow: "@C" } },
      TOKEN_HELD,
    );
    expect(t).toEqual({ overlay: null, ended: "post-mismatch" });
  });

  it("a rejected POST ends as rejected", () => {
    const overlay = startOverlay("srv", "@B", 1);
    expect(onPostSettled(overlay, 1, { kind: "rejected" }, TOKEN_HELD)).toEqual({
      overlay: null,
      ended: "rejected",
    });
  });

  it("a non-2xx result ends as rejected", () => {
    const overlay = startOverlay("srv", "@B", 1);
    expect(
      onPostSettled(overlay, 1, { kind: "resolved", resp: { ok: false } }, TOKEN_HELD),
    ).toEqual({ overlay: null, ended: "rejected" });
  });

  it("a settlement for a superseded seq is a no-op", () => {
    const current = startOverlay("srv", "@C", 2);
    expect(onPostSettled(current, 1, { kind: "rejected" }, TOKEN_HELD)).toEqual({
      overlay: current,
      ended: null,
    });
    expect(
      onPostSettled(
        current,
        1,
        { kind: "resolved", resp: { ok: true, activeWindow: "@B" } },
        TOKEN_HELD,
      ),
    ).toEqual({ overlay: current, ended: null });
  });
});

describe("onSnapshot — post-settle snapshot", () => {
  it("keeps the verified tab when a later-delivered snapshot still reports the previous tab", () => {
    const settled = settledOk("@B");
    const t = onSnapshot(settled, { server: "srv", activeWindowId: "@A", token: TOKEN_NEWER });
    expect(t).toEqual({ overlay: settled, ended: null });
  });

  it("a newer snapshot reporting a third window ends the settled overlay", () => {
    const settled = settledOk("@B");
    const t = onSnapshot(settled, { server: "srv", activeWindowId: "@C", token: TOKEN_NEWER });
    expect(t).toEqual({ overlay: null, ended: "post-settle-snapshot" });
  });

  it("a newer snapshot reporting the overlay window is a confirm, not a post-settle end", () => {
    const settled = settledOk("@B");
    const t = onSnapshot(settled, { server: "srv", activeWindowId: "@B", token: TOKEN_NEWER });
    expect(t.ended).toBe("confirm");
  });

  it("a newer snapshot before the POST settles does not end a pending overlay", () => {
    const overlay = startOverlay("srv", "@B", 1);
    const t = onSnapshot(overlay, { server: "srv", activeWindowId: "@C", token: TOKEN_NEWER });
    expect(t.ended).toBeNull();
  });
});

describe("onDeadline", () => {
  it("ends the live overlay", () => {
    const overlay = startOverlay("srv", "@B", 1);
    expect(onDeadline(overlay, 1)).toEqual({ overlay: null, ended: "deadline" });
  });

  it("ends a settled overlay too", () => {
    expect(onDeadline(settledOk(), 1)).toEqual({ overlay: null, ended: "deadline" });
  });

  it("a superseded seq's deadline is a no-op", () => {
    const current = startOverlay("srv", "@C", 2);
    expect(onDeadline(current, 1)).toEqual({ overlay: current, ended: null });
  });
});

describe("overlayTargets", () => {
  const overlay = startOverlay("srvA", "@5", 1);

  it("matches only the exact {server, windowId} pair", () => {
    expect(overlayTargets(overlay, "srvA", "@5")).toBe(true);
  });

  it("does not match a colliding window id on another server", () => {
    expect(overlayTargets(overlay, "srvB", "@5")).toBe(false);
  });

  it("does not match a different window, no overlay, or no window in the URL", () => {
    expect(overlayTargets(overlay, "srvA", "@6")).toBe(false);
    expect(overlayTargets(null, "srvA", "@5")).toBe(false);
    expect(overlayTargets(overlay, "srvA", undefined)).toBe(false);
  });
});

describe("stale and reordered confirmations — WAN reversal regressions", () => {
  it("does not prematurely confirm on an intermediate pre-settle snapshot that became snapshotAtSettle (repro 1)", () => {
    const preClick = { snapshot: "pre-click-A" };
    const midViewerChange = { snapshot: "mid-viewer-change-A" };
    const delayedB = { snapshot: "delayed-from-prev-hop-B" };
    const freshA = { snapshot: "post-select-A" };

    // Rapid A -> B -> A where SSE still held A at click time.
    const ov = startOverlay("srv", "@5", 18, "@5", preClick, "@6");

    // An intermediate pre-POST snapshot (e.g. from closing/opening an isolated tile)
    // arrives with a fresh token while still reporting @5.
    const afterMid = onSnapshot(ov, { server: "srv", activeWindowId: "@5", token: midViewerChange });
    expect(afterMid).toEqual({ overlay: ov, ended: null });

    // POST @5 settles BEFORE the delayed @6 snapshot arrives, recording midViewerChange as snapshotAtSettle.
    const settled = onPostSettled(
      ov,
      18,
      { kind: "resolved", resp: { ok: true, activeWindow: "@5" } },
      midViewerChange,
    );
    expect(settled.ended).toBeNull();
    if (!settled.overlay) throw new Error("expected overlay to stay active");

    // Re-evaluating the snapshot already held at settle MUST NOT confirm and end the overlay.
    expect(
      onSnapshot(settled.overlay, { server: "srv", activeWindowId: "@5", token: midViewerChange }),
    ).toEqual({ overlay: settled.overlay, ended: null });

    // Delayed @6 snapshot arriving 25ms later MUST NOT bounce the route back to @6.
    expect(
      onSnapshot(settled.overlay, { server: "srv", activeWindowId: "@6", token: delayedB }),
    ).toEqual({ overlay: settled.overlay, ended: null });

    // Fresh post-settle @5 snapshot confirms cleanly.
    expect(
      onSnapshot(settled.overlay, { server: "srv", activeWindowId: "@5", token: freshA }),
    ).toEqual({ overlay: null, ended: "confirm" });
  });

  it("does not confirm on a stale prior-hop snapshot while post is pending after superseding a live overlay (repro 2)", () => {
    const prevOverlay = startOverlay("srv", "@6", 17, "@5", { s: "pre-17" }, "@5");
    const superseded = collectSupersededWindowIds(prevOverlay, "srv", "@5");
    const ov = startOverlay("srv", "@5", 18, "@6", { s: "s6" }, "@6", {
      hadPendingPredecessor: true,
      supersededWindowIds: superseded,
    });

    // Stale @5 snapshot from Trial 16 arrives while Trial 18 POST @5 is still pending.
    expect(
      onSnapshot(ov, { server: "srv", activeWindowId: "@5", token: { s: "stale-trial-16" } }),
    ).toEqual({ overlay: ov, ended: null });
  });

  it("holds across rapid multi-hop A -> B -> C -> D when delayed @B arrives after POST @D settles (repro 3)", () => {
    const ovB = startOverlay("srv", "@B", 2, "@A", { s: "A" }, "@A");
    const ovC = startOverlay("srv", "@C", 3, "@A", { s: "A" }, "@B", {
      hadPendingPredecessor: true,
      supersededWindowIds: collectSupersededWindowIds(ovB, "srv", "@C"),
    });
    const ovD = startOverlay("srv", "@D", 4, "@A", { s: "A" }, "@C", {
      hadPendingPredecessor: true,
      supersededWindowIds: collectSupersededWindowIds(ovC, "srv", "@D"),
    });
    const settled = onPostSettled(
      ovD,
      4,
      { kind: "resolved", resp: { ok: true, activeWindow: "@D" } },
      { s: "A" },
    );
    if (!settled.overlay) throw new Error("expected overlay to stay active");

    // Delayed @B snapshot from two hops ago must not roll back @D.
    expect(
      onSnapshot(settled.overlay, { server: "srv", activeWindowId: "@B", token: { s: "delayed-B" } }),
    ).toEqual({ overlay: settled.overlay, ended: null });

    // Genuine external tmux switch to unrelated @X ends the overlay immediately.
    expect(
      onSnapshot(settled.overlay, { server: "srv", activeWindowId: "@X", token: { s: "external-X" } }),
    ).toEqual({ overlay: null, ended: "post-settle-snapshot" });
  });

  it("enforces causal selectRev ordering within an epoch and honors genuine external changes + daemon restarts", () => {
    const ov = startOverlay("srv", "@5", 18, "@6", { s: "s6" }, "@6");
    const settled = onPostSettled(
      ov,
      18,
      { kind: "resolved", resp: { ok: true, activeWindow: "@5", selectRev: 18, selectEpoch: "boot-1" } },
      { s: "s6" },
    );
    if (!settled.overlay) throw new Error("expected overlay to stay active");

    // Pre-select snapshot (selectRev 17 < 18) reporting either @5 or @6 MUST be ignored.
    expect(
      onSnapshot(settled.overlay, {
        server: "srv",
        activeWindowId: "@5",
        token: { s: "stale-5" },
        selectRev: 17,
        selectEpoch: "boot-1",
      }),
    ).toEqual({ overlay: settled.overlay, ended: null });
    expect(
      onSnapshot(settled.overlay, {
        server: "srv",
        activeWindowId: "@9",
        token: { s: "stale-9" },
        selectRev: 17,
        selectEpoch: "boot-1",
      }),
    ).toEqual({ overlay: settled.overlay, ended: null });

    // Post-select snapshot (selectRev 18 >= 18) reporting external switch to @9 ends immediately.
    expect(
      onSnapshot(settled.overlay, {
        server: "srv",
        activeWindowId: "@9",
        token: { s: "ext-9" },
        selectRev: 18,
        selectEpoch: "boot-1",
      }),
    ).toEqual({ overlay: null, ended: "post-settle-snapshot" });

    // Post-select snapshot reporting @5 confirms cleanly.
    expect(
      onSnapshot(settled.overlay, {
        server: "srv",
        activeWindowId: "@5",
        token: { s: "ok-5" },
        selectRev: 18,
        selectEpoch: "boot-1",
      }),
    ).toEqual({ overlay: null, ended: "confirm" });

    // Initial 0 -> 1 switch: selectRev=0 snapshot is strictly older than rev=1.
    const firstOv = startOverlay("srv", "@2", 1, "@1", { s: "init" }, "@1");
    const firstSettled = onPostSettled(
      firstOv,
      1,
      { kind: "resolved", resp: { ok: true, activeWindow: "@2", selectRev: 1, selectEpoch: "boot-1" } },
      { s: "init" },
    );
    if (!firstSettled.overlay) throw new Error("expected initial overlay to stay active");
    expect(
      onSnapshot(firstSettled.overlay, {
        server: "srv",
        activeWindowId: "@9",
        token: { s: "rev0-stale" },
        selectRev: 0,
        selectEpoch: "boot-1",
      }),
    ).toEqual({ overlay: firstSettled.overlay, ended: null });
    expect(
      isStaleSnapshotForSelection(
        { selectRev: 0, selectEpoch: "boot-1" },
        { rev: 1, epoch: "boot-1" },
      ),
    ).toBe(true);

    // URL writeback staleness helper: blocks rev < committed on same epoch, allows >= committed or new epoch.
    expect(
      isStaleSnapshotForSelection(
        { selectRev: 17, selectEpoch: "boot-1" },
        { rev: 18, epoch: "boot-1" },
      ),
    ).toBe(true);
    expect(
      isStaleSnapshotForSelection(
        { selectRev: 18, selectEpoch: "boot-1" },
        { rev: 18, epoch: "boot-1" },
      ),
    ).toBe(false);
    expect(
      isStaleSnapshotForSelection(
        { selectRev: 0, selectEpoch: "boot-2" },
        { rev: 18, epoch: "boot-1" },
      ),
    ).toBe(false);
  });

  it("ignores a superseded POST response without ending the overlay", () => {
    const ov = startOverlay("srv", "@5", 18, "@6", { s: "s6" }, "@6");
    expect(
      onPostSettled(
        ov,
        18,
        { kind: "resolved", resp: { ok: true, superseded: true, selectRev: 19, selectEpoch: "boot-1" } },
        { s: "s6" },
      ),
    ).toEqual({ overlay: ov, ended: null });
  });
});
