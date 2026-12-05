import assert from "node:assert/strict";
import { test } from "node:test";
import { ZOOM_LEVEL_STEP } from "./prefs";
import { requestAppZoom } from "./view-zoom";

test("app zoom validates the sender and exact step before changing the level", () => {
  const changes: Array<number | "reset"> = [];
  const change = (delta: number | "reset") => {
    changes.push(delta);
    return true;
  };
  assert.deepEqual(requestAppZoom(false, "in", change), { ok: false, error: "Not allowed" });
  for (const invalid of [undefined, null, 0.5, "zoom", { step: "in" }]) {
    assert.deepEqual(requestAppZoom(true, invalid, change), { ok: false, error: "Invalid request" });
  }
  assert.deepEqual(changes, []);
  for (const step of ["in", "out", "reset"]) {
    assert.deepEqual(requestAppZoom(true, step, change), { ok: true });
  }
  assert.deepEqual(changes, [ZOOM_LEVEL_STEP, -ZOOM_LEVEL_STEP, "reset"]);
});

test("app zoom reports a failed preference write", () => {
  assert.deepEqual(requestAppZoom(true, "reset", () => false), { ok: false, error: "Could not save app zoom" });
});
