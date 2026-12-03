import assert from "node:assert/strict";
import test from "node:test";
import { guestLoadingForRelay, nextGuestLoading, type GuestLoading } from "./guest-loading";

function trace(...events: Parameters<typeof nextGuestLoading>[1][]) {
  let state: GuestLoading = "idle";
  const relays: boolean[] = [];
  const replay = events.map((event) => {
    const previous = guestLoadingForRelay(state);
    state = nextGuestLoading(state, event);
    const loading = guestLoadingForRelay(state);
    if (loading !== previous) relays.push(loading);
    return loading;
  });
  return { relays, replay };
}

const unclassified = { kind: "start", isLoadingMainFrame: false } as const;
const mainFrame = { kind: "start", isLoadingMainFrame: true } as const;
const sameDocument = { kind: "navigate", isSameDocument: true } as const;
const crossDocument = { kind: "navigate", isSameDocument: false } as const;
const stop = { kind: "stop" } as const;

test("a same-document start and stop are silent, including adoption during the period", () => {
  assert.deepEqual(trace(unclassified, sameDocument, stop), {
    relays: [],
    replay: [false, false, false],
  });
});

test("a main-frame load relays a pair and keeps it open through an in-page navigation", () => {
  assert.deepEqual(trace(mainFrame, crossDocument, sameDocument, stop), {
    relays: [true, false],
    replay: [true, true, true, false],
  });
});

test("the cross-document event preserves subframe loads and can promote an open in-page period", () => {
  assert.deepEqual(trace(unclassified, crossDocument, stop), {
    relays: [true, false],
    replay: [false, true, false],
  });
  assert.deepEqual(trace(unclassified, sameDocument, crossDocument, stop), {
    relays: [true, false],
    replay: [false, false, true, false],
  });
});
