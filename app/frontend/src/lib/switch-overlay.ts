/**
 * Bounded optimistic overlay for a UI-initiated window switch.
 *
 * tmux owns which window a home-tab terminal shows; the URL is a projection of
 * the SSE-derived active window. A UI switch is a `selectWindow` request that
 * holds the URL on the clicked window only until tmux's truth catches up. The
 * overlay therefore always ends — it never waits on terminal bytes:
 *
 * - `confirm`: a session snapshot causally at or after this switch reports the
 *   overlay's window active.
 * - `post-settle-snapshot`: a snapshot causally at or after this switch reports
 *   a different selection (a genuine external tmux change). Delayed snapshots
 *   from before this select ran (lower `selectRev` in the same daemon epoch, or
 *   carrying superseded prior hops when `selectRev` is absent) cannot roll back
 *   a newer user selection.
 * - `post-mismatch`: the 200 itself reported a different active window.
 * - `rejected`: the POST rejected or returned non-2xx.
 * - `deadline`: `CONFIRMATION_WINDOW_MS` elapsed (the POST has no client timeout).
 *
 * `@N` window ids are only unique per server, so identity is `{server,
 * windowId}`. Pure and framework-free: AppShell owns the state and timers.
 */

/** Hard cap on how long the switch overlay holds the URL. */
export const CONFIRMATION_WINDOW_MS = 5000;

export interface SelectVersion {
  readonly rev: number;
  readonly epoch?: string;
}

export interface SnapshotSelectMeta {
  readonly selectRev?: number;
  readonly selectEpoch?: string;
}

export interface SwitchOverlay {
  readonly server: string;
  readonly windowId: string;
  readonly seq: number;
  readonly post: "pending" | "ok" | "verified";
  readonly previousActiveWindowId: string | undefined;
  /** Outgoing URL window when the switch started; an in-flight snapshot from a
   *  rapid prior switch (A -> B -> A) can still report it after this POST settles. */
  readonly previousUrlWindowId: string | undefined;
  /** Snapshot token held when the overlay started; a stale pre-click snapshot
   *  that already carries `windowId` (from before A -> B reached SSE) must not
   *  confirm the return switch B -> A before tmux's post-click snapshot arrives. */
  readonly initialSnapshotToken: unknown;
  /** Snapshot token held when the POST settled 200; meaningful once the POST resolves. */
  readonly snapshotAtSettle: unknown;
  /** True when this switch superseded an already-live overlay on the same server,
   *  so delayed snapshots from earlier hops may still be in flight. */
  readonly hadPendingPredecessor: boolean;
  /** Recently superseded window IDs from rapid multi-hop switches (e.g. A -> B -> C -> D)
   *  used as fallback protection when the daemon omits `selectRev`. */
  readonly supersededWindowIds: readonly string[];
  /** Causal server revision returned by POST /select when supported by the daemon. */
  readonly requiredSelectVersion?: SelectVersion;
}

export type OverlayEndReason =
  | "confirm"
  | "post-settle-snapshot"
  | "post-mismatch"
  | "rejected"
  | "deadline";

/** The next overlay (`null` once ended) plus why it ended, when it did. */
export interface OverlayTransition {
  readonly overlay: SwitchOverlay | null;
  readonly ended: OverlayEndReason | null;
}

export type SwitchPostOutcome =
  | {
      kind: "resolved";
      resp: {
        ok: boolean;
        activeWindow?: string;
        selectRev?: number;
        selectEpoch?: string;
        superseded?: boolean;
      };
    }
  | { kind: "rejected" };

export interface StartOverlayOptions {
  readonly hadPendingPredecessor?: boolean;
  readonly supersededWindowIds?: readonly string[];
}

export function startOverlay(
  server: string,
  windowId: string,
  seq: number,
  previousActiveWindowId?: string,
  initialSnapshotToken?: unknown,
  previousUrlWindowId?: string,
  options?: StartOverlayOptions,
): SwitchOverlay {
  return {
    server,
    windowId,
    seq,
    previousActiveWindowId,
    previousUrlWindowId,
    initialSnapshotToken,
    post: "pending",
    snapshotAtSettle: undefined,
    hadPendingPredecessor: options?.hadPendingPredecessor ?? false,
    supersededWindowIds: options?.supersededWindowIds ?? [],
    requiredSelectVersion: undefined,
  };
}

/** Collect window IDs from a superseded same-server overlay so delayed
 *  snapshots from any prior hop in a rapid multi-hop sequence cannot roll back
 *  the newest user selection. */
export function collectSupersededWindowIds(
  previous: SwitchOverlay | null,
  server: string,
  nextTargetWindowId: string,
): readonly string[] {
  if (!previous || previous.server !== server) return [];
  const seen = new Set<string>();
  const add = (id: string | undefined) => {
    if (id && id !== nextTargetWindowId) seen.add(id);
  };
  add(previous.windowId);
  add(previous.previousUrlWindowId);
  add(previous.previousActiveWindowId);
  for (const id of previous.supersededWindowIds) add(id);
  return [...seen];
}

const keep = (overlay: SwitchOverlay): OverlayTransition => ({ overlay, ended: null });
const end = (reason: OverlayEndReason): OverlayTransition => ({ overlay: null, ended: reason });

function sameEpoch(a: string | undefined, b: string | undefined): boolean {
  return a === b;
}

/** Whether a snapshot's server selection revision is provably older than a
 *  committed user selection on the same daemon boot epoch. Used to prevent late
 *  snapshots from rolling back URL writeback even after an overlay ends. */
export function isStaleSnapshotForSelection(
  snapshot: SnapshotSelectMeta | undefined,
  committed: SelectVersion | undefined,
): boolean {
  if (!committed || snapshot?.selectRev === undefined) return false;
  if (!sameEpoch(committed.epoch, snapshot.selectEpoch)) return false;
  return snapshot.selectRev < committed.rev;
}

/**
 * The `selectWindow` POST settled. A settlement for a superseded `seq` is a
 * no-op. A 200 whose `activeWindow` is absent (older daemon) counts as
 * confirming the select ran; the overlay then waits for the next snapshot.
 */
export function onPostSettled(
  overlay: SwitchOverlay,
  seq: number,
  outcome: SwitchPostOutcome,
  snapshotToken: unknown,
): OverlayTransition {
  if (overlay.seq !== seq) return keep(overlay);
  if (outcome.kind === "rejected" || !outcome.resp.ok) return end("rejected");
  if (outcome.resp.superseded) return keep(overlay);
  const reported = outcome.resp.activeWindow;
  if (reported !== undefined && reported !== overlay.windowId) return end("post-mismatch");
  const requiredSelectVersion: SelectVersion | undefined =
    typeof outcome.resp.selectRev === "number"
      ? { rev: outcome.resp.selectRev, epoch: outcome.resp.selectEpoch }
      : undefined;
  return keep({
    ...overlay,
    post: reported === undefined ? "ok" : "verified",
    snapshotAtSettle: snapshotToken,
    requiredSelectVersion,
  });
}

/**
 * A session snapshot for `server` arrived. `snapshotToken` is the snapshot's
 * identity (a fresh object per received snapshot); `activeWindowId` is the
 * window it reports active.
 */
export function onSnapshot(
  overlay: SwitchOverlay,
  snapshot: {
    server: string;
    activeWindowId: string | undefined;
    token: unknown;
    selectRev?: number;
    selectEpoch?: string;
  },
): OverlayTransition {
  if (snapshot.server !== overlay.server) return keep(overlay);

  // Authoritative causal check when both POST and snapshot carry server
  // selection revisions from the same daemon boot epoch:
  // - selectRev < required: snapshot started before our select finished (stale).
  // - selectRev >= required: snapshot started after our select finished (truth).
  if (
    overlay.requiredSelectVersion !== undefined &&
    snapshot.selectRev !== undefined &&
    sameEpoch(overlay.requiredSelectVersion.epoch, snapshot.selectEpoch)
  ) {
    if (snapshot.selectRev < overlay.requiredSelectVersion.rev) {
      return keep(overlay);
    }
    return snapshot.activeWindowId === overlay.windowId
      ? end("confirm")
      : end("post-settle-snapshot");
  }

  if (snapshot.activeWindowId === overlay.windowId) {
    // Guard against premature confirmation on a stale pre-click or pre-settle
    // snapshot that already carries the target windowId (e.g. rapid A -> B -> A
    // where SSE still holds A, or an intermediate pre-POST snapshot arrived
    // before POST settled and became snapshotAtSettle).
    const staleMatchRisk =
      overlay.previousActiveWindowId === overlay.windowId || overlay.hadPendingPredecessor;
    if (
      staleMatchRisk &&
      (overlay.post === "pending" ||
        (overlay.initialSnapshotToken !== undefined &&
          snapshot.token === overlay.initialSnapshotToken) ||
        (overlay.snapshotAtSettle !== undefined &&
          snapshot.token === overlay.snapshotAtSettle))
    ) {
      return keep(overlay);
    }
    return end("confirm");
  }
  if (overlay.post === "pending" || snapshot.token === overlay.snapshotAtSettle) return keep(overlay);
  if (
    overlay.post === "verified" &&
    snapshot.activeWindowId !== undefined &&
    (snapshot.activeWindowId === overlay.previousActiveWindowId ||
      snapshot.activeWindowId === overlay.previousUrlWindowId ||
      overlay.supersededWindowIds.includes(snapshot.activeWindowId))
  ) {
    return keep(overlay);
  }
  return end("post-settle-snapshot");
}

/** The deadline timer fired. A superseded `seq` is a no-op. */
export function onDeadline(overlay: SwitchOverlay, seq: number): OverlayTransition {
  return overlay.seq === seq ? end("deadline") : keep(overlay);
}

/** Whether `overlay` holds the URL on exactly this `{server, windowId}`. */
export function overlayTargets(
  overlay: SwitchOverlay | null,
  server: string,
  windowId: string | undefined,
): boolean {
  return (
    overlay !== null &&
    windowId !== undefined &&
    overlay.server === server &&
    overlay.windowId === windowId
  );
}
