/**
 * node:test suite for the power-state sleep/lock reducer.
 */
import assert from "node:assert/strict";
import test from "node:test";
import { applyPowerEvent, INITIAL_POWER_STATE, isPowerSuspended } from "./power-state";

test("initial state is not suspended", () => {
  assert.equal(isPowerSuspended(INITIAL_POWER_STATE), false);
});

test("suspend then resume transitions true then false", () => {
  const t1 = applyPowerEvent(INITIAL_POWER_STATE, "suspend");
  assert.equal(t1.suspended, true);
  assert.equal(t1.changed, true);

  const t2 = applyPowerEvent(t1.state, "resume");
  assert.equal(t2.suspended, false);
  assert.equal(t2.changed, true);
});

test("lock-screen then unlock-screen transitions true then false", () => {
  const t1 = applyPowerEvent(INITIAL_POWER_STATE, "lock-screen");
  assert.equal(t1.suspended, true);
  assert.equal(t1.changed, true);

  const t2 = applyPowerEvent(t1.state, "unlock-screen");
  assert.equal(t2.suspended, false);
  assert.equal(t2.changed, true);
});

test("suspend + lock-screen followed by resume stays suspended until unlock-screen", () => {
  const t1 = applyPowerEvent(INITIAL_POWER_STATE, "suspend");
  assert.deepEqual({ suspended: t1.suspended, changed: t1.changed }, { suspended: true, changed: true });

  const t2 = applyPowerEvent(t1.state, "lock-screen");
  assert.deepEqual({ suspended: t2.suspended, changed: t2.changed }, { suspended: true, changed: false });

  // Waking while still locked must NOT clear suspended.
  const t3 = applyPowerEvent(t2.state, "resume");
  assert.deepEqual({ suspended: t3.suspended, changed: t3.changed }, { suspended: true, changed: false });

  // Unlocking finally clears suspended.
  const t4 = applyPowerEvent(t3.state, "unlock-screen");
  assert.deepEqual({ suspended: t4.suspended, changed: t4.changed }, { suspended: false, changed: true });
});

test("lock-screen + suspend followed by unlock-screen stays suspended until resume", () => {
  const t1 = applyPowerEvent(INITIAL_POWER_STATE, "lock-screen");
  const t2 = applyPowerEvent(t1.state, "suspend");
  assert.equal(t2.changed, false);
  assert.equal(t2.suspended, true);

  const t3 = applyPowerEvent(t2.state, "unlock-screen");
  assert.equal(t3.changed, false);
  assert.equal(t3.suspended, true);

  const t4 = applyPowerEvent(t3.state, "resume");
  assert.equal(t4.changed, true);
  assert.equal(t4.suspended, false);
});

test("duplicate events never report changed", () => {
  const t1 = applyPowerEvent(INITIAL_POWER_STATE, "resume");
  assert.equal(t1.changed, false);
  assert.equal(t1.suspended, false);

  const t2 = applyPowerEvent(INITIAL_POWER_STATE, "unlock-screen");
  assert.equal(t2.changed, false);
  assert.equal(t2.suspended, false);

  const s1 = applyPowerEvent(INITIAL_POWER_STATE, "suspend");
  const s2 = applyPowerEvent(s1.state, "suspend");
  assert.equal(s2.changed, false);
  assert.equal(s2.suspended, true);
});
