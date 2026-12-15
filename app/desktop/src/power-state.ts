/**
 * Pure sleep/lock state machine for Electron's `powerMonitor` events.
 *
 * `sleeping` and `locked` are tracked independently so waking from sleep while
 * the screen is still locked keeps `suspended: true` until `unlock-screen`,
 * and redundant events never emit duplicate `power:changed` broadcasts.
 */

export type PowerEvent = "suspend" | "resume" | "lock-screen" | "unlock-screen";

export interface PowerState {
  readonly sleeping: boolean;
  readonly locked: boolean;
}

export interface PowerTransition {
  readonly state: PowerState;
  readonly suspended: boolean;
  readonly changed: boolean;
}

export const INITIAL_POWER_STATE: PowerState = {
  sleeping: false,
  locked: false,
};

export function isPowerSuspended(state: PowerState): boolean {
  return state.sleeping || state.locked;
}

export function applyPowerEvent(state: PowerState, event: PowerEvent): PowerTransition {
  let next: PowerState;
  switch (event) {
    case "suspend":
      next = { sleeping: true, locked: state.locked };
      break;
    case "resume":
      next = { sleeping: false, locked: state.locked };
      break;
    case "lock-screen":
      next = { sleeping: state.sleeping, locked: true };
      break;
    case "unlock-screen":
      next = { sleeping: state.sleeping, locked: false };
      break;
  }
  const prevSuspended = isPowerSuspended(state);
  const nextSuspended = isPowerSuspended(next);
  return {
    state: next,
    suspended: nextSuspended,
    changed: nextSuspended !== prevSuspended,
  };
}
