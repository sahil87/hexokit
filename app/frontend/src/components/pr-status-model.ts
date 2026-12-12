import type { WindowInfo } from "@/types";
import { resolveWindowCli, type CliIconId } from "@/components/cli-icons";

// This module is the single source of truth for the shared PR color vocabulary
// (PR_STATE_COLORS/PR_CHECKS_COLORS/PR_REVIEW_COLORS/FAB_STATE_COLORS) AND the
// 4-state presence pip model (statusDotState/PIP_COLOR) — imported by
// status-dot.tsx, status-dot-label.ts, the register module
// (sidebar/registers.ts), the sidebar row (window-row.tsx — rest PR glyph
// gate/color), the session tiles (session-tiles.tsx — same glyph), and the row
// flyout card (sidebar/row-flyout-card.tsx).

/** Fail-ish states get the red token; everything else uses the secondary token. */
export function isFailish(win: WindowInfo): boolean {
  return win.prChecks === "fail" || win.prReview === "changes_requested";
}

export type OtherOpenPrSummary = {
  count: number;
  failing: boolean;
};

/**
 * Summarize a tab's non-primary open PRs for the inline `+N` count badge on
 * the sidebar row and status bar. Only `state === "open"` PRs outside the
 * primary slot are counted (merged and closed PRs need no action); `failing`
 * is true when any counted open PR has `checks === "fail"` or
 * `review === "changes_requested"`.
 */
export function otherOpenPrSummary(win: WindowInfo): OtherOpenPrSummary {
  const prs = win.prs;
  if (!prs || prs.length <= 1) {
    return { count: 0, failing: false };
  }
  const primaryIdx = win.prUrl ? prs.findIndex((pr) => pr.url === win.prUrl) : 0;
  const skipIdx = primaryIdx >= 0 ? primaryIdx : 0;
  let count = 0;
  let failing = false;
  for (let i = 0; i < prs.length; i++) {
    if (i === skipIdx) continue;
    const pr = prs[i];
    if (pr.state !== "open") continue;
    count++;
    if (pr.checks === "fail" || pr.review === "changes_requested") {
      failing = true;
    }
  }
  return { count, failing };
}

export type OtherOpenPrSummary = {
  count: number;
  failing: boolean;
};

/**
 * Summarize a tab's non-primary open PRs for the inline `+N` count badge on
 * the sidebar row and status bar. Only `state === "open"` PRs outside the
 * primary slot are counted (merged and closed PRs need no action); `failing`
 * is true when any counted open PR has `checks === "fail"` or
 * `review === "changes_requested"`.
 */
export function otherOpenPrSummary(win: WindowInfo): OtherOpenPrSummary {
  const prs = win.prs;
  if (!prs || prs.length <= 1) {
    return { count: 0, failing: false };
  }
  const primaryIdx = win.prUrl ? prs.findIndex((pr) => pr.url === win.prUrl) : 0;
  const skipIdx = primaryIdx >= 0 ? primaryIdx : 0;
  let count = 0;
  let failing = false;
  for (let i = 0; i < prs.length; i++) {
    if (i === skipIdx) continue;
    const pr = prs[i];
    if (pr.state !== "open") continue;
    count++;
    if (pr.checks === "fail" || pr.review === "changes_requested") {
      failing = true;
    }
  }
  return { count, failing };
}

/**
 * Per-segment PR color vocabulary, shared by the PR text surfaces — the Pane
 * panel and flyout-card segments (sidebar/registers.ts getPrParts /
 * getPrSegments, which import these). GitHub-style: open=green,
 * merged=purple, closed=red; checks/review
 * pass/approved=green, fail/changes_requested=red, pending/review_required=
 * yellow. No new hex — `text-accent-green` is the theme token (themes.ts); the
 * other four are the `--color-signal-*` theme tokens (globals.css). This is
 * the single source of truth so a token rename touches one place and every
 * surface stays in step.
 */
export const PR_STATE_COLORS: Record<NonNullable<WindowInfo["prState"]>, string> = {
  open: "text-accent-green",
  merged: "text-signal-purple",
  closed: "text-signal-red",
};

export const PR_CHECKS_COLORS: Record<string, string> = {
  pass: "text-accent-green",
  fail: "text-signal-red",
  pending: "text-signal-yellow",
};

export const PR_REVIEW_COLORS: Record<string, string> = {
  approved: "text-accent-green",
  changes_requested: "text-signal-red",
  review_required: "text-signal-yellow",
};

/** fab displayState → hue token for the `fab` register's trailing state
 *  segment (the backend display-state vocabulary is `active | ready | pending
 *  | done | failed` — api/sortwindows.go; the frontend/API contract adds
 *  `skipped`, which deliberately has NO entry here — it renders through the
 *  no-extra-class fallback like any unknown state). Green = running or landed,
 *  yellow = waiting on a gate, red = a stage failed — the same signal tokens
 *  the PR vocabulary uses. Lookup is `FAB_STATE_COLORS[state] ?? ""` — an
 *  unknown state renders the token with no extra class. */
export const FAB_STATE_COLORS: Record<string, string> = {
  active: "text-accent-green",
  done: "text-accent-green",
  ready: "text-signal-yellow",
  pending: "text-signal-yellow",
  failed: "text-signal-red",
};

/**
 * 4-state presence pip model (Option C — Lobe CLI Icon + bottom-right pip):
 *   - `none`: idle & read — render the CLI/Terminal icon only (no pip).
 *   - `working`: agent mid-turn (`agentState === "active"`) or plain terminal
 *     output flowing (`activity === "active"`) — solid blue pip.
 *   - `waiting`: agent blocked on user input (`agentState === "waiting"`) —
 *     pulsating yellow pip (`rk-waiting-halo`).
 *   - `unread`: agent completed a turn in the background and the tab has not
 *     been viewed since — solid green pip; clears to `none` once read.
 */
export type DotStatus = "none" | "working" | "waiting" | "unread";

export type StatusDotState = {
  status: DotStatus;
  cli: CliIconId;
  /** True when `status === "waiting"`, driving the `.rk-waiting-halo` ring. */
  waiting?: boolean;
};

/**
 * Background fill token for each non-`none` presence pip state. Uses the
 * per-theme signal/accent tokens from `globals.css`.
 */
export const PIP_COLOR: Record<Exclude<DotStatus, "none">, string> = {
  working: "bg-signal-blue",
  waiting: "bg-signal-yellow",
  unread: "bg-accent-green",
};

/**
 * Gate for the row's rest-state PR glyph: `prNumber` present with a KNOWN
 * owned state — `open`, `merged`, or `closed`.
 */
export function prOwnsGlyph(win: WindowInfo): boolean {
  return !!win.prNumber && (win.prState === "open" || win.prState === "merged" || win.prState === "closed");
}

/**
 * Color token for the rest-state PR glyph (window row + session tiles),
 * reusing the shared PR vocabulary so the glyph stays in lock-step with the
 * segments. SIX-WAY mapping:
 *   1. `text-signal-red` for a CLOSED PR
 *   2. `text-signal-purple` for MERGED
 *   3. `text-signal-red` for a fail-ish PR (`isFailish`)
 *   4. `text-text-secondary` for an OPEN DRAFT
 *   5. `text-signal-yellow` for open with `prChecks === "pending"`
 *   6. `text-accent-green` for open otherwise
 */
export function prGlyphColor(win: WindowInfo): string {
  if (win.prState === "closed") return "text-signal-red";
  if (win.prState === "merged") return "text-signal-purple";
  if (isFailish(win)) return "text-signal-red";
  if (win.prState === "open" && win.prIsDraft) return "text-text-secondary";
  if (win.prState === "open" && win.prChecks === "pending") return "text-signal-yellow";
  return win.prState === "open" ? "text-accent-green" : "text-signal-purple";
}

/**
 * Derive the window's CLI icon identity and 4-state presence pip status.
 *
 * Precedence:
 *   1. `waiting` (`win.agentState === "waiting"`) → yellow pulsating pip.
 *   2. `working` (`win.agentState === "active"` on an agent window;
 *      `win.activity === "active"` on a plain terminal window) → blue pip.
 *      Agent windows read `agentState` only (never L0 `activity`) so background
 *      log output in an agent worktree never manufactures a working state.
 *   3. `unread` (`opts?.unread === true`) → green pip (completed in background
 *      and not yet viewed).
 *   4. `none` → CLI/Terminal icon only, no pip.
 *
 * Neither PR fields nor Fab stage fields (`fabChange`, `fabStage`,
 * `fabDisplayState`) affect the dot — PR health and failure live on the
 * right-edge PR glyph, and Fab stage details live in the register surfaces.
 */
export function statusDotState(
  win: WindowInfo,
  opts?: { unread?: boolean },
): StatusDotState {
  const cli = resolveWindowCli(win);
  const hasAgent = cli !== "terminal";

  if (win.agentState === "waiting") {
    return { status: "waiting", cli, waiting: true };
  }

  const isWorking = hasAgent ? win.agentState === "active" : win.activity === "active";
  if (isWorking) {
    return { status: "working", cli, waiting: false };
  }

  if (opts?.unread) {
    return { status: "unread", cli, waiting: false };
  }

  return { status: "none", cli, waiting: false };
}
