import type { WindowInfo } from "@/types";
import { resolveWindowCli, type CliIconId } from "@/components/cli-icons";

// This module is the single source of truth for the shared PR color vocabulary
// (PR_STATE_COLORS/PR_CHECKS_COLORS/PR_REVIEW_COLORS/FAB_STATE_COLORS) AND the
// two-tier status model (statusDotState/EXECUTION_COLOR) — imported by
// status-dot.tsx, status-dot-label.ts, the register module
// (sidebar/registers.ts), the sidebar row (window-row.tsx — rest PR glyph
// gate/color + aligned unread rail), the session tiles (session-tiles.tsx —
// same glyph + unread), and the row flyout card (sidebar/row-flyout-card.tsx).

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
 * Tier-1 Execution state rendered on `StatusDot` (4×4 circular LED dot-matrix):
 *   - `working`: agent mid-turn (`agentState === "active"`) or plain terminal
 *     running a foreground shell command (`commandRunning`) — blue W3 radar sweep.
 *   - `waiting`: agent blocked on user input (`agentState === "waiting"`) —
 *     yellow Y4 pulsing `!` glyph over dim yellow matrix (matrix only).
 *   - `failed`: explicit runtime failure (`agentFailed`) — red F1 static LED `×`.
 *   - `idle`: confirmed at rest (or plain shell at prompt) — clean icon, no badge.
 *   - `unknown`: agent detected with no verified runtime state — dimmed icon.
 */
export type ExecutionStatus = "working" | "waiting" | "failed" | "idle" | "unknown";

/**
 * Two-tier status state separating Execution (Tier 1, icon badge) from
 * Attention (`unread`, Tier 2, rightmost aligned green dot + bold title on
 * list rows). Neither axis ever occludes the other.
 */
export type StatusDotState = {
  cli: CliIconId;
  execution: ExecutionStatus;
  unread: boolean;
  /** Convenience flag equal to `execution === "waiting"`. */
  waiting: boolean;
};

/**
 * Text/currentColor token for each badged Execution state. Uses the per-theme
 * `--color-signal-*` tokens from `globals.css` so SVG dots stay theme-adaptive
 * with zero hardcoded hex.
 */
export const EXECUTION_COLOR: Record<"working" | "waiting" | "failed", string> = {
  working: "text-signal-blue",
  waiting: "text-signal-yellow",
  failed: "text-signal-red",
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
 * Derive the window's CLI icon identity, Tier-1 Execution state, and Tier-2
 * Attention (`unread`) state independently.
 *
 * Execution precedence:
 *   1. `waiting` (`win.agentState === "waiting"`)
 *   2. `failed` (`win.agentFailed`)
 *   3. `working` (`win.agentState === "active"` on an agent window;
 *      `pane.commandRunning` on a plain terminal window)
 *   4. `unknown` (agent window with no verified `agentState`)
 *   5. `idle` (verified idle agent or plain shell at prompt)
 *
 * `unread` is preserved independently for every execution state (e.g.,
 * `failed + unread` and `working + unread` both keep `unread: true`).
 * Neither PR fields nor Fab stage fields affect `statusDotState`.
 */
export function statusDotState(
  win: WindowInfo,
  opts?: { unread?: boolean },
): StatusDotState {
  const cli = resolveWindowCli(win);
  const hasAgent = cli !== "terminal";
  const unread = Boolean(opts?.unread);

  let execution: ExecutionStatus;
  if (win.agentState === "waiting") {
    execution = "waiting";
  } else if (win.agentFailed) {
    execution = "failed";
  } else if (
    hasAgent
      ? win.agentState === "active"
      : Boolean(win.panes?.some((pane) => pane.commandRunning))
  ) {
    execution = "working";
  } else if (hasAgent && !win.agentState) {
    execution = "unknown";
  } else {
    execution = "idle";
  }

  return { cli, execution, unread, waiting: execution === "waiting" };
}
