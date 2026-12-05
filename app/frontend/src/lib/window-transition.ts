/**
 * Pure helpers for the window-switch slide transition (260703-l4nf).
 *
 * A same-server window switch animates as a vertical slide via the browser's
 * View Transitions API, keyed off the two windows' positions in the flattened
 * sidebar order. Everything DOM-facing (feature detection, the actual
 * `document.startViewTransition` call, the root data attribute) is driven from
 * `app.tsx`; the decision logic lives here as pure functions so it is unit-
 * testable without a DOM — the same pure-function pattern as `resolveServerView`
 * and `computeKillRedirect`.
 */

import { shouldRefuseTerminalChord, type BindingPlatform, type ChordEvent, type EffectiveBinding } from "./keybindings";

// The View Transitions API (`document.startViewTransition`, `ViewTransition`)
// is provided by the TS `dom` lib (TS 5.7+), so no ambient augmentation is
// needed. Feature detection (`viewTransitionSupported`) guards every call at
// runtime for browsers that lack it — type narrowing, not an `as` cast
// (code-quality principle).

/** Slide direction, or `null` when no transition should run. */
type WindowSwitchDirection = "up" | "down";

/**
 * Compute the slide direction from the two windows' positions in the flattened
 * (SSE-derived) window order.
 *
 * - target below current (higher index) → `"up"` (new content enters from below)
 * - target above current (lower index)  → `"down"`
 * - either id missing from the order, or the two ids equal → `null` (skip)
 *
 * Pure: no DOM, no side effects. `order` is the flattened list of window ids in
 * sidebar order (e.g. `flatWindows.map((fw) => fw.window.windowId)`).
 */
export function windowSwitchDirection(
  order: string[],
  currentId: string,
  targetId: string,
): WindowSwitchDirection | null {
  if (currentId === targetId) return null;
  const currentIndex = order.indexOf(currentId);
  const targetIndex = order.indexOf(targetId);
  if (currentIndex === -1 || targetIndex === -1) return null;
  return targetIndex > currentIndex ? "up" : "down";
}

/**
 * Runtime feature detection for the View Transitions API. Returns a plain
 * boolean (not a type predicate) via a `typeof` check on
 * `document.startViewTransition` — no `as` cast, honoring the type-narrowing-
 * over-assertions code-quality principle.
 */
export function viewTransitionSupported(): boolean {
  return (
    typeof document !== "undefined" &&
    typeof document.startViewTransition === "function"
  );
}

/**
 * Decide whether a window switch should animate. All conditions must hold:
 * View Transitions support, motion not reduced, an outgoing window is in view,
 * and a slide direction resolved. Any failure falls through to the instant
 * switch (progressive enhancement). Pure — the caller supplies the ambient
 * facts (support, media query, param presence, computed direction).
 */
export function shouldAnimateWindowSwitch(opts: {
  hasVTSupport: boolean;
  reducedMotion: boolean;
  hasOutgoingWindow: boolean;
  direction: WindowSwitchDirection | null;
}): boolean {
  return (
    opts.hasVTSupport &&
    !opts.reducedMotion &&
    opts.hasOutgoingWindow &&
    opts.direction !== null
  );
}

/** How long the wrapper waits for the incoming window's first paint (ms). */
const FIRST_WRITE_TIMEOUT_MS = 300;

/**
 * How the first-write gate settled — the "earned signal" discriminator
 * (260715-38kg). The wrapper branches on this to decide the honest feedback:
 *
 * - `"first-write"` — the incoming window's bytes arrived within the budget →
 *   the slide plays (confirmed-fast arrival).
 * - `"timeout"` — the budget elapsed with no incoming bytes → the wrapper calls
 *   `skipTransition()` (no motion) and the pending spinner mask arms.
 * - `"superseded"` — a newer `beginWindowSwitchGate` fired this gate → the
 *   superseded switch owns NO feedback (neither slide nor mask); the newer
 *   switch's gate owns it all.
 */
export type GateSettleReason = "first-write" | "timeout" | "superseded";

/**
 * First-inbound-bytes gate for the polished capture (260703-l4nf).
 *
 * The transition wrapper in `app.tsx` opens a gate (`beginWindowSwitchGate`)
 * before navigating, then `await`s `waitForFirstWrite()` inside
 * `startViewTransition`'s async callback so the new-state snapshot is captured
 * only once the incoming window has received its first bytes. `TerminalClient`
 * calls `notifyFirstWrite()` at message-receipt time (inside `ws.onmessage`,
 * before the write/coalesce decision), which releases the gate. Receipt time,
 * not write time: `startViewTransition` suppresses rendering while its callback
 * runs and rAF callbacks do not fire during suppression, so a release keyed off
 * the (rAF-scheduled) coalesced flush would never fire during the transition.
 *
 * The gate handles three concurrency subtleties:
 *
 * 1. **Rapid switching does not serialize.** Per the View Transitions spec, a
 *    second `startViewTransition` started while one is in flight queues its
 *    update callback BEHIND the first callback's returned promise. The first
 *    callback holds that promise open for up to the timeout (it `await`s the
 *    gate), so a second switch's navigation would stall behind the first's full
 *    timeout. `beginWindowSwitchGate` therefore FIRES (resolves) any still-
 *    pending prior gate immediately on supersession, so the first callback
 *    returns at once and the browser runs the queued second callback without
 *    delay.
 *
 * 2. **Only the INCOMING window's bytes release the gate.** A same-session
 *    switch rides the existing WebSocket with no reconnect, so a busy OUTGOING
 *    window can still be streaming bytes when the switch fires; those would
 *    release the gate before tmux has even run `select-window`. The gate stays
 *    closed to `notify` until `openForNotify()` is called, which the wrapper
 *    does only after the `selectWindow` POST resolves — so a byte only counts
 *    once tmux has been told to switch. The wrapper does NOT `await` the POST
 *    before starting the wait: it CHAINS `openForNotify` off the POST
 *    (`posted.then(() => gate.openForNotify())`) and awaits only
 *    `waitForFirstWrite()`, whose timeout clock starts at the wait (callback
 *    entry), not after the POST. So the callback's total duration is hard-capped
 *    at the timeout regardless of the POST's fate — a stalled `selectWindow`
 *    (no client-side fetch timeout) cannot freeze the document past the ~300ms
 *    budget, and a rapid second switch never queues behind a stalled POST.
 *    Bytes that arrive before the POST resolves are ignored, so if the POST is
 *    slow the gate simply times out ungated (today's behavior plus motion)
 *    rather than releasing on a stale outgoing byte.
 *
 * 3. **A stale timer does not clobber a newer gate.** Each gate is a distinct
 *    token; `settleGate` clears the module slot only when it still points at its
 *    own token, so a late timeout from a superseded gate can neither resolve
 *    nor disarm the current one.
 *
 * A single module-level slot is sufficient: at any moment there is exactly one
 * focused terminal and at most one gate the wrapper is awaiting (a superseding
 * `beginWindowSwitchGate` fires the previous one). `notify` is a cheap no-op
 * when no gate is open for it, so terminal receipts outside a transition are
 * free.
 */
interface SwitchGate {
  /**
   * Resolves the awaiting `waitForFirstWrite` with the settle reason, once. Null
   * once settled.
   */
  resolve: ((reason: GateSettleReason) => void) | null;
  /** Timer that resolves the gate on timeout. */
  timer: ReturnType<typeof setTimeout> | null;
  /**
   * Whether a terminal write should release the gate yet. False until the
   * wrapper calls `openForNotify()` (after the selectWindow POST resolves), so
   * a busy outgoing window's in-flight bytes can't release it early.
   */
  acceptingNotify: boolean;
}

let currentGate: SwitchGate | null = null;

/** A live view-transition first-write gate. Returned by `beginWindowSwitchGate`. */
interface WindowSwitchGate extends SwitchMaskFeedback {
  /**
   * Start accepting `notifyFirstWrite` releases. The wrapper calls this after
   * a successful select response or a snapshot confirming the target.
   */
  openForNotify(): void;
  /**
   * Resolve with the settle reason when the incoming window's first write
   * arrives (`notifyFirstWrite`, once `openForNotify` was called), after the
   * timeout, or on supersession — whichever is first.
   */
  waitForFirstWrite(timeoutMs?: number): Promise<GateSettleReason>;
}

/**
 * Open a new first-write gate for a window-switch transition. FIRES any prior
 * still-pending gate immediately (supersession — so a queued
 * `startViewTransition` callback runs at once rather than stalling behind the
 * prior gate's timeout). Call before navigating; then `openForNotify()` after
 * the selectWindow POST resolves and `await waitForFirstWrite()` in the
 * transition callback.
 *
 * The caller's gate estimate also supplies mask eligibility until the
 * destination layout reports its actual receipt source.
 */
export function beginWindowSwitchGate(opts?: { gated?: boolean }): WindowSwitchGate {
  // Supersede: resolve (do not silently discard) any prior pending gate so the
  // View-Transition callback awaiting it returns immediately. A pending prior
  // gate settles `"superseded"` (which clears any mask it armed). But a prior
  // switch may have ALREADY timed out and armed the mask (its gate settled, so
  // `currentGate` is null) — a fresh switch beginning still owns all feedback,
  // so clear any leftover mask/grace timer unconditionally here. The new gate
  // (or grace timer) will re-arm its own mask if IT times out (assumption 13).
  if (currentGate) {
    const prior = currentGate;
    settleGate(prior, "superseded");
  }
  tearDownMask();

  // This switch is now the current one: mint its epoch and close mask-lift
  // acceptance until the select is acknowledged.
  const epoch = ++switchEpoch;
  liftAccepting = false;
  bytesCounted = false;
  const feedback = beginMaskFeedback(opts?.gated ?? true);

  const gate: SwitchGate = {
    resolve: null,
    timer: null,
    acceptingNotify: false,
  };
  currentGate = gate;

  return {
    ...feedback,
    openForNotify() {
      openForSwitchReceipt(epoch);
    },
    waitForFirstWrite(timeoutMs: number = FIRST_WRITE_TIMEOUT_MS): Promise<GateSettleReason> {
      return new Promise<GateSettleReason>((resolve) => {
        // If this gate was already superseded before the wrapper got here,
        // resolve immediately — never leave the callback hanging.
        if (currentGate !== gate) {
          resolve("superseded");
          return;
        }
        gate.resolve = resolve;
        gate.timer = setTimeout(() => settleGate(gate, "timeout"), timeoutMs);
      });
    },
  };
}

// Both a successful select and a matching state snapshot establish that tmux
// switched. The redraw can overtake either signal on the terminals socket.
function openForSwitchReceipt(epoch: number): void {
  if (epoch !== switchEpoch) return;
  liftAccepting = true;
  if (currentGate) currentGate.acceptingNotify = true;
  if (inFlightNotifyEpoch === epoch) {
    inFlightNotifyEpoch = null;
    notifyFirstWrite();
  }
}

/**
 * Release the current gate iff it is open for notify. Called from
 * `TerminalClient`'s `ws.onmessage` at message-receipt time; a cheap no-op when
 * no gate is awaiting a write (unarmed, already settled, or not yet
 * `openForNotify`'d).
 *
 * This is the ONE signal that drives everything (260715-38kg, assumption 3):
 * the same receipt that releases the gate ALSO lifts the pending mask when the
 * incoming window's bytes arrive late (after a `"timeout"` settle already armed
 * it) — and cancels a pending grace timer so an early arrival never masks.
 *
 * The lift is FILTERED exactly like the gate release (rework F3): a byte only
 * counts once the select is acknowledged (`liftAccepting`,
 * set by `openForNotify`/`openForLift`). On a same-session switch the OUTGOING
 * window's still-streaming bytes ride the same socket — without the filter they
 * would lift the mask (or cancel the grace timer) before tmux ever switched,
 * un-masking stale content in exactly the busy-old-window hazard case.
 */
export function notifyFirstWrite(): void {
  if (currentGate && currentGate.acceptingNotify) {
    bytesCounted = true;
    settleGate(currentGate, "first-write");
    tearDownMask();
    return;
  }
  // Filtered late-arrival mask lift: even after the gate timed out and settled
  // (`currentGate` null), the incoming window's first countable byte
  // is the signal that the switch DID arrive — lift the mask as a cut, and
  // cancel any pending grace timer.
  if (liftAccepting) {
    bytesCounted = true;
    tearDownMask();
    return;
  }
  // A redraw can arrive before either acknowledgement. Tag it with the epoch
  // so a later switch cannot consume it.
  inFlightNotifyEpoch = switchEpoch;
}

/**
 * Settle a gate with its reason: resolve its pending promise (if any), clear
 * its timer, pass the mask threshold on a timeout, and clear the module slot only when it
 * still points at this gate. The still-points-at-itself guard means a late
 * timeout from a superseded gate can neither resolve a newer gate, null out the
 * current slot, nor touch the mask.
 */
function settleGate(gate: SwitchGate, reason: GateSettleReason): void {
  if (gate.timer !== null) {
    clearTimeout(gate.timer);
    gate.timer = null;
  }
  const resolve = gate.resolve;
  gate.resolve = null;
  // Stale-timer guard: only relinquish the module slot (and touch the mask) if
  // it is still ours. A superseded gate's late timeout must not disturb the
  // newer gate's mask.
  if (currentGate === gate) {
    currentGate = null;
    if (reason === "timeout") passMaskThreshold();
  }
  if (resolve) resolve(reason);
}

// The paint budget is shared by the first-write gate and the grace timer.
// Once the budget expires, mask visibility follows the destination renderer
// until a receipt or the end of a switch with an ineligible destination.

/** Whether the pending-switch spinner mask is showing. */
export type MaskState = "idle" | "masked" | "waiting";

let maskState: MaskState = "idle";
const maskListeners = new Set<() => void>();

/**
 * Both gate and grace entry mint a switch epoch. `openForNotify`/`openForLift`
 * enable the lift only while their
 * switch is still current, so a stale acknowledgement cannot lift a newer mask.
 * Mirrors the gate's still-points-at-itself guard, at switch granularity.
 */
let switchEpoch = 0;

// A select acknowledgement opens the filter for reads from the shared stream.
let liftAccepting = false;
// tmux can redraw before its HTTP response or state snapshot reaches the viewer.
let inFlightNotifyEpoch: number | null = null;
let bytesCounted = false;

export function hasCountedIncomingBytes(): boolean {
  return bytesCounted;
}

/** Snapshot for `useSyncExternalStore`. Stable identity while unchanged. */
export function getMaskState(): MaskState {
  return maskState;
}

/**
 * Subscribe to mask-state changes (the `useSyncExternalStore` contract).
 * Returns an unsubscribe function. Listeners fire only on an actual transition.
 */
export function subscribeMaskState(listener: () => void): () => void {
  maskListeners.add(listener);
  return () => {
    maskListeners.delete(listener);
  };
}

/** Set the mask state and notify subscribers only when it actually changes. */
function setMaskState(next: MaskState): void {
  if (maskState === next) return;
  maskState = next;
  for (const listener of maskListeners) listener();
}

interface RenderedEligibility {
  eligible: boolean;
}

export interface SwitchMaskFeedback {
  setRenderedEligibility(report: RenderedEligibility): void;
  /** The renderer that published `report` unmounted. Hides the mask until a
   *  renderer publishes again; the switch itself stays pending. */
  withdrawRenderedEligibility(report: RenderedEligibility): void;
  /** Record confirmation and return whether paint is still pending. */
  finishOverlay(): boolean;
  markWaiting(): void;
}

interface PendingMaskFeedback {
  estimate: boolean;
  rendered?: RenderedEligibility;
  // The publishing renderer unmounted and none has published since. No
  // receipt source is on screen, so the estimate must not stand in.
  withdrawn: boolean;
  pastThreshold: boolean;
  overlayEnded: boolean;
  waiting: boolean;
}

let pendingMask: PendingMaskFeedback | null = null;

function beginMaskFeedback(estimate: boolean): SwitchMaskFeedback {
  const mask: PendingMaskFeedback = {
    estimate,
    withdrawn: false,
    pastThreshold: false,
    overlayEnded: false,
    waiting: false,
  };
  pendingMask = mask;
  return {
    setRenderedEligibility(report) {
      if (pendingMask !== mask) return;
      mask.rendered = report;
      mask.withdrawn = false;
      updateMask(mask);
    },
    withdrawRenderedEligibility(report) {
      if (pendingMask !== mask || mask.rendered !== report) return;
      // An unmount cannot tell a remount (React replays first-mount effects in
      // development) from the surface leaving for good, so it never settles
      // the switch. The owner of the route abandons the switch when the
      // surface is really gone.
      mask.rendered = undefined;
      mask.withdrawn = true;
      updateMask(mask);
    },
    finishOverlay() {
      if (pendingMask !== mask) return false;
      mask.overlayEnded = true;
      updateMask(mask);
      return pendingMask === mask;
    },
    markWaiting() {
      if (pendingMask !== mask || !mask.overlayEnded) return;
      mask.waiting = true;
      updateMask(mask);
    },
  };
}

function updateMask(mask: PendingMaskFeedback): void {
  if (mask.overlayEnded && mask.rendered?.eligible === false) {
    tearDownMask();
    return;
  }
  const eligible = !mask.withdrawn && (mask.rendered?.eligible ?? mask.estimate);
  if (mask.pastThreshold && eligible) {
    setMaskState(mask.waiting ? "waiting" : "masked");
  } else {
    setMaskState("idle");
  }
}

function passMaskThreshold(): void {
  if (!pendingMask) return;
  pendingMask.pastThreshold = true;
  updateMask(pendingMask);
}

/** Clear paint feedback without settling a still-pending animation gate. */
export function tearDownMask(): void {
  pendingMask = null;
  cancelGraceTimer();
  setMaskState("idle");
}

/**
 * Abandon the current switch's feedback machinery entirely (rework G2): settle
 * a still-pending gate as `"superseded"` — so its timer can never fire a later
 * `"timeout"` that RE-ARMS the mask — and tear down any mask/grace timer
 * already showing.
 *
 * The rejection, wrong-window and route-leave/unmount paths call this instead of
 * a bare `tearDownMask()`. Tearing down only the mask leaves the pending gate
 * armed: a `selectWindow` POST that rejects INSIDE the 300ms budget ends the
 * switch first, then the gate's timer fires `settleGate(gate, "timeout")` and
 * arms a mask over the active window with NO lift path (`liftAccepting` stays
 * false after a rejected POST) — a permanently stuck input-blocking mask. Same
 * for leaving/unmounting the route within the 300ms window: the gate would
 * re-mask up to 300ms later, leaking masked state into the next mount.
 */
export function abandonSwitchFeedback(): void {
  switchEpoch++;
  liftAccepting = false;
  bytesCounted = false;
  if (currentGate) {
    settleGate(currentGate, "superseded");
  }
  tearDownMask();
}

// ── Non-VT / reduced-motion grace mask (260715-38kg, R3) ────────────────────

let graceTimer: ReturnType<typeof setTimeout> | null = null;

/** Clear any pending grace timer (shared by the lift, teardown, and re-arm). */
function cancelGraceTimer(): void {
  if (graceTimer !== null) {
    clearTimeout(graceTimer);
    graceTimer = null;
  }
}

/** Handle for a grace-timer mask arm. Returned by `armGraceMask`. */
export interface GraceMaskHandle extends SwitchMaskFeedback {
  /**
   * Start accepting mask lifts / grace cancellation from incoming bytes. The
   * caller invokes this after a successful select response or a snapshot
   * confirming the target. The epoch guard rejects stale acknowledgements.
   */
  openForLift(): void;
  /** Disarm the pending grace timer (switch confirmed/superseded/rejected). */
  cancel(): void;
}

/**
 * Arm the pending mask via a ~300ms grace timer for the instant-switch path
 * (browsers without View Transitions, or `prefers-reduced-motion: reduce`),
 * which has no render-freeze phase and so no gate to time out. Shows the mask
 * only if the incoming window's first countable write has NOT arrived by the
 * threshold — same threshold as the gate, different mechanism, same
 * lift/teardown semantics (`notifyFirstWrite`'s filtered lift; `tearDownMask`
 * on rejection).
 *
 * One switch's feedback machinery at a time: arming supersedes any prior grace
 * timer AND any still-pending gate (a rapid animated→instant switch sequence
 * must not let the stale gate's later timeout mask the newer switch), and
 * clears any leftover mask a prior timed-out switch left showing.
 */
export function armGraceMask(
  timeoutMs: number = FIRST_WRITE_TIMEOUT_MS,
  estimatedEligibility = true,
): GraceMaskHandle {
  // Supersede a still-pending gate (mirrors beginWindowSwitchGate superseding —
  // its VT callback resolves "superseded" and its timeout can no longer fire).
  if (currentGate) {
    const prior = currentGate;
    settleGate(prior, "superseded");
  }
  // Supersede any prior grace timer + clear leftover mask — one signal at a time.
  tearDownMask();

  // This switch is now the current one (same epoch discipline as the gate).
  const epoch = ++switchEpoch;
  liftAccepting = false;
  bytesCounted = false;

  const feedback = beginMaskFeedback(estimatedEligibility);
  const timer = setTimeout(() => {
    graceTimer = null;
    passMaskThreshold();
  }, timeoutMs);
  graceTimer = timer;
  return {
    ...feedback,
    openForLift() {
      openForSwitchReceipt(epoch);
    },
    cancel() {
      if (graceTimer === timer) {
        clearTimeout(timer);
        graceTimer = null;
      }
    },
  };
}

/**
 * Global-chord exemption for the pending-mask keyboard swallow (rework F2).
 *
 * While the mask is up, `app.tsx` swallows keydowns at the terminal surface
 * (capture phase) so keystrokes can't reach the OLD window's pty. But the
 * swallow's job is input safety for TERMINAL-BOUND input only — the app's
 * global chords are document/window bubble listeners that a capture-phase
 * `stopPropagation` would kill throughout a stalled switch, and
 * constitution V names Cmd+K the primary discovery mechanism. Exempt:
 *
 * - `Escape` — palette/dialog dismiss.
 * - Cmd (meta) chords — xterm does not forward meta-modified keys to the pty,
 *   so these are never terminal input (covers Cmd+K palette, Cmd+; layout
 *   cycle, Cmd+B sidebar toggle on macOS wholesale) — EXCEPT Cmd+V (rework SF6):
 *   the browser's default paste action lands in xterm's focused textarea and
 *   thus the OLD pty, so the paste chord stays swallowed.
 * - The specific Ctrl-bound global chords: Ctrl+K (palette) and Shift+Ctrl+B
 *   (sidebar toggle on Win/Linux) — shift is REQUIRED on the B chord because
 *   plain Ctrl+B is pty input (readline back-char) —
 *   all with `!altKey` required (rework NTH9): AltGr on Windows/Linux layouts
 *   reports `ctrlKey: true`, and AltGr+char is typed INPUT, never a chord (the
 *   same modifier discipline the retired `use-chat-view-shortcut.ts` used).
 * - Every app-owned registry chord the terminal refuses
 *   (`shouldRefuseTerminalChord` against the effective bindings — the whole
 *   shifted tier on every platform: ⇧⌃↑/↓ tab cycle, ⇧⌃←/→ group jump,
 *   history, splits, …). xterm never transmits a refused key, so it cannot
 *   reach the OLD pty — the hazard the mask blocks — and swallowing it would
 *   silently drop the user's navigation for the whole confirmation window.
 *   Deriving this from the registry keeps a rebound or newly added chord
 *   exempt without touching this list.
 *
 * Everything else — plain typing, terminal control bytes like Ctrl+C, and the
 * paste chords — stays swallowed: those are exactly the typed-into-the-OLD-
 * window hazards the mask exists to block. Structurally typed (not
 * `KeyboardEvent`) so the predicate is DOM-free and unit-testable.
 */
export function isMaskExemptKey(
  e: ChordEvent & { key: string },
  bindings: readonly EffectiveBinding[],
  platform: BindingPlatform,
): boolean {
  if (e.key === "Escape") return true;
  if (shouldRefuseTerminalChord(e, bindings, platform)) return true;
  if (e.metaKey) return e.key.toLowerCase() !== "v";
  if (e.ctrlKey && !e.altKey) {
    const key = e.key.toLowerCase();
    if (key === "k") return true;
    return e.shiftKey && key === "b";
  }
  return false;
}

/**
 * A switch click that cannot change anything (rework G3): the target is BOTH
 * the URL's window AND tmux's active window. tmux `select-window` on the
 * already-active window emits no bytes, and the SSE snapshot is event-driven —
 * no change means no confirming event — so starting a switch overlay
 * for such a click guarantees a spurious spinner mask at the 300ms threshold
 * and a false "didn't confirm" failure toast at the confirmation window, over
 * the very terminal the user is looking at. `navigateToWindow` early-outs on
 * this predicate (keeping only the ergonomic mobile-drawer close), matching the
 * pre-change behavior where such a click was inert. Pure and unit-testable;
 * `undefined` inputs (no URL window in view / no SSE snapshot yet) are never
 * redundant — a real navigation is then required.
 */
export function isRedundantSwitch(
  targetId: string,
  urlWindowId: string | undefined,
  activeWindowId: string | undefined,
): boolean {
  return targetId === urlWindowId && targetId === activeWindowId;
}

/**
 * Latest-wins guard for the `data-window-switch-direction` root attribute.
 *
 * The attribute is set by the wrapper immediately before `startViewTransition`
 * and cleared in the transition's `finished.finally()`. But `finished` FULFILLS
 * when a transition is SKIPPED (superseded by a rapid second switch) — NOT
 * rejects — so a superseded transition's `finally()` would otherwise delete the
 * attribute that its successor already set, dropping the successor slide's
 * direction CSS. Mirror the gate's still-points-at-itself pattern: each switch
 * captures a monotonic token at set time via `nextDirectionToken()`, and its
 * cleanup deletes the attribute only when `isLatestDirectionToken(token)` — i.e.
 * only the LATEST switch's `finally()` may clear it. Pure module state, no DOM.
 */
let latestDirectionToken = 0;

/** Mint the next direction token and record it as the latest. */
export function nextDirectionToken(): number {
  latestDirectionToken += 1;
  return latestDirectionToken;
}

/** True only if `token` is still the latest minted direction token. */
export function isLatestDirectionToken(token: number): boolean {
  return token === latestDirectionToken;
}
