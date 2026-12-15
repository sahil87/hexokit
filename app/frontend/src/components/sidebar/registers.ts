import { resolveWindowCli } from "@/components/cli-icons";
import { formatDuration, parseFabChange } from "@/lib/format";
import { PR_STATE_COLORS, PR_CHECKS_COLORS, PR_REVIEW_COLORS } from "@/components/pr-status-model";
import type { PrRef, WindowInfo } from "@/types";

/**
 * Shared register-line resolvers for the status pyramid's five orthogonal
 * signal registers (`out` L0 / `agt` L1 / `fab` L2 / `PR` L3 / `opr` L4 — see
 * docs/specs/status-pyramid.md § Row Minimalism). Extracted from
 * `status-panel.tsx` so the THREE register surfaces — the bottom PANE
 * panel's `WindowContent`, the sidebar row-hover flyout card
 * (`row-flyout-card.tsx`), and the status bar's window cluster — render from
 * ONE source and cannot drift. Pure functions over the streamed `WindowInfo`;
 * no React.
 *
 * The `tmx` identity-row label (`getTmxLabel`) also lives here — it is pane
 * metadata, not a register, but it has three consumers (the PANE panel, the
 * status-bar strip, the status-bar overflow row) that must render one string.
 * `splitDatePrefix` (the git row / bar `⑂` segment's dim date prefix) lives
 * here for the same reason — one rule, two surfaces. The parts resolvers
 * (`getFabParts`, `getPrParts`) exist so a surface can split a register across
 * lines without owning the split rule.
 */

/**
 * Build the `tmx` identity-row label: the active pane's id leads — `%107` for
 * a one-pane window (the overwhelming case; `pane 1/1` says nothing), `%109 ·
 * 3/3` for multi-pane, where the ordinal only disambiguates. The ordinal is
 * the ACTIVE pane's 1-based position in `win.panes` — never `paneIndex + 1`:
 * `paneIndex` is tmux's `#{pane_index}`, which already honours
 * `pane-base-index`. The id segment comes ONLY from the active pane —
 * consumers copy `activePane.paneId`, and a label must never show an id that
 * nothing copies — so with no pane marked active (or an empty active
 * `paneId`) the id and its ` · ` separator are omitted and the ordinal falls
 * back to 1 (`1/3`). A single (or zero) pane with no id yields the empty
 * string — the panel and the bar render the row passive in that case.
 */
export function getTmxLabel(win: WindowInfo): string {
  const panes = win.panes ?? [];
  const activeIdx = panes.findIndex((p) => p.isActive);
  const ordinal = (activeIdx >= 0 ? activeIdx : 0) + 1;
  const paneId = activeIdx >= 0 ? panes[activeIdx].paneId : "";
  if (panes.length <= 1) return paneId;
  return paneId ? `${paneId} · ${ordinal}/${panes.length}` : `${ordinal}/${panes.length}`;
}

/**
 * Build the L0 `out` register string. L0 speaks about bytes, not intent:
 * `<cmd> · flowing` while output flows (or bare `flowing` with no command),
 * else `<cmd> · idle <dur>` from `activityTimestamp` (or `idle <dur>`), else
 * `<cmd>` / bare `idle` with no usable timestamp. "flowing" is the spec's own
 * L0 word (spec § Duration-Text Ladder), keeping L0 lexically distinct from
 * the L1 `active` agent state; the "since last output" narration lives in the
 * tier-1 `Output activity` tip, not on the register. This register ALWAYS
 * shows its own elapsed value — the duration-mute rule applied only to the
 * retired one-line tip summary, never here in the uncontested register view,
 * so the waiting-pierce rule is automatic.
 */
export function getOutputLine(win: WindowInfo, nowSeconds: number): string {
  const command = win.panes?.find((p) => p.isActive)?.command ?? win.paneCommand ?? "";
  if (win.activity === "active") return command ? `${command} · flowing` : "flowing";

  let idle = "";
  if (win.activityTimestamp) {
    const elapsed = nowSeconds - win.activityTimestamp;
    if (elapsed > 0) idle = formatDuration(elapsed);
  }
  const idleText = idle ? `idle ${idle}` : "";
  if (command && idleText) return `${command} · ${idleText}`;
  if (idleText) return idleText;
  return command || "idle";
}

/** Build the L1 `agt` register string when an agent is present: e.g.
 *  `waiting 3m` / `active` / `idle 12m`. Null when no `agentState`.
 *  `agentIdleDuration` is populated for `active` too, but rendered only for
 *  the two rest states. */
export function getAgentLine(win: WindowInfo): string | null {
  if (win.agentFailed) return "failed";
  if (!win.agentState) return resolveWindowCli(win) === "terminal" ? null : "unknown";
  if (win.agentIdleDuration && (win.agentState === "waiting" || win.agentState === "idle"))
    return `${win.agentState} ${win.agentIdleDuration}`;
  return win.agentState;
}

/** Build the unified `run` register string for the PANE panel:
 *  - When `win.agentState` is non-empty: `<cli> · <agentState [duration]>`
 *    (where `<cli>` is `activePane.agentProvider || win.agentProvider || activePane.command || win.paneCommand`).
 *  - When `win.agentState` is absent/empty: delegates to `getOutputLine(win, nowSeconds)`. */
export function getRunLine(win: WindowInfo, nowSeconds: number): string {
  const stateText = getAgentLine(win);
  if (stateText) {
    const activePane = win.panes?.find((p) =>
      win.statusPaneId ? p.paneId === win.statusPaneId : p.isActive,
    );
    const cli =
      activePane?.agentProvider ||
      (!win.statusPaneId && win.agentProvider) ||
      activePane?.command ||
      win.paneCommand ||
      "";
    return cli ? `${cli} · ${stateText}` : stateText;
  }
  return getOutputLine(win, nowSeconds);
}

function statusUsage(win: WindowInfo) {
  if (win.statusPaneId) return win.panes?.find((p) => p.paneId === win.statusPaneId)?.contextUsage;
  return win.panes?.find((p) => p.isActive && p.contextUsage)?.contextUsage ?? win.contextUsage;
}

/** Shorten a model identifier for compact display on the `mdl` register:
 *  1. Strip `<provider>/` prefix through the last `/`
 *  2. Strip trailing `-YYYYMMDD` 8-digit date stamp
 *  3. Strip trailing `-preview` or `-latest`
 *  4. Strip leading `claude-` */
export function shortenModelName(model: string): string {
  let s = model.trim();
  if (!s) return "";
  const slash = s.lastIndexOf("/");
  if (slash >= 0) s = s.slice(slash + 1);
  s = s.replace(/-\d{8}$/, "");
  s = s.replace(/-(?:preview|latest)$/, "");
  s = s.replace(/^claude-/, "");
  return s;
}

export type ModelParts = {
  modelText: string;
  effortText?: string;
  displayText: string;
  copyValue: string;
  titleText: string;
};

/** Resolve the `mdl` register into its shortened display parts and full
 *  copy/title strings. A known status owner can supply its last recorded
 *  model when live usage is unavailable. */
export function getModelParts(win: WindowInfo): ModelParts | null {
  const usage = statusUsage(win);
  const owner = win.panes?.find((p) => p.paneId === win.statusPaneId);
  const fromTurn = !usage?.model && !!owner?.lastTurnModel;
  const fullModel = (fromTurn ? owner.lastTurnModel : usage?.model)?.trim();
  if (!fullModel) return null;
  const modelText = shortenModelName(fullModel);
  if (!modelText) return null;
  const effortText = (fromTurn ? owner.lastTurnEffort : usage?.effort)?.trim() || undefined;
  const displayText = effortText ? `${modelText} · ${effortText}` : modelText;
  const fullText = effortText ? `${fullModel} · ${effortText}` : fullModel;
  const parts: ModelParts = {
    modelText,
    displayText,
    copyValue: fullText,
    titleText: fromTurn ? `Last recorded turn · ${fullText}` : fullText,
  };
  if (effortText) parts.effortText = effortText;
  return parts;
}

/** Build the single-line `mdl` register string (`opus-4-6 · high`, `gemini-4-argon`). */
export function getModelLine(win: WindowInfo): string | null {
  return getModelParts(win)?.displayText ?? null;
}

export const CONTEXT_WARN_PERCENT = 70;
export const CONTEXT_HIGH_PERCENT = 85;

export type ContextParts = {
  percent?: number;
  percentText?: string;
  percentColor: string;
  tokensText: string;
  tpsText?: string;
  copyValue: string;
  titleText: string;
};

/** Format a token count into a compact string (`850`, `86k`, `200k`, `1M`, `1.3M`). */
export function formatCompactTokens(tokens: number): string {
  if (tokens < 1000) return String(Math.round(tokens));
  if (tokens < 999_500) return `${Math.round(tokens / 1000)}k`;
  const m = Math.round((tokens / 1_000_000) * 10) / 10;
  return Number.isInteger(m) ? `${m}M` : `${m.toFixed(1)}M`;
}

/** Resolve the `ctx` context-usage register into its structured parts for the
 *  PANE panel and row-hover flyout card. Prefer the status owner. Older
 *  payloads use the active pane or window-level usage. Returns `null`
 *  when no positive `usedTokens` measurement exists. */
export function getContextParts(win: WindowInfo): ContextParts | null {
  const usage = statusUsage(win);
  if (!usage || !(usage.usedTokens > 0)) return null;

  const cap = usage.capacityTokens && usage.capacityTokens > 0 ? usage.capacityTokens : undefined;
  const pct = usage.percent !== undefined ? usage.percent : cap ? Math.round((usage.usedTokens * 100) / cap) : undefined;
  const percentText = pct !== undefined ? `${pct}%` : undefined;
  let percentColor = "text-text-primary";
  if (pct !== undefined) {
    if (pct >= CONTEXT_HIGH_PERCENT) percentColor = "text-signal-red";
    else if (pct >= CONTEXT_WARN_PERCENT) percentColor = "text-signal-yellow";
  }

  const tokensText = cap
    ? `${formatCompactTokens(usage.usedTokens)}/${formatCompactTokens(cap)}`
    : `${formatCompactTokens(usage.usedTokens)} tok`;
  const tpsText = usage.tps && usage.tps > 0 ? `${Math.round(usage.tps)}t/s` : undefined;

  const exactTokens = cap
    ? `${usage.usedTokens.toLocaleString("en-US")} / ${cap.toLocaleString("en-US")} tokens`
    : `${usage.usedTokens.toLocaleString("en-US")} tokens`;
  const fullSummary = [
    percentText,
    exactTokens,
    usage.tps && usage.tps > 0 ? `${Math.round(usage.tps * 10) / 10} tok/s` : undefined,
  ]
    .filter(Boolean)
    .join(" · ");

  const parts: ContextParts = {
    percentColor,
    tokensText,
    copyValue: fullSummary,
    titleText: fullSummary,
  };
  if (pct !== undefined) parts.percent = pct;
  if (percentText) parts.percentText = percentText;
  if (tpsText) parts.tpsText = tpsText;
  return parts;
}

/** Build the single-line `ctx` register string (`43% · 86k/200k · 68t/s`). */
export function getContextLine(win: WindowInfo): string | null {
  const parts = getContextParts(win);
  if (!parts) return null;
  return [parts.percentText, parts.tokensText, parts.tpsText].filter(Boolean).join(" · ");
}

export type FabParts = { id: string; slug?: string; stage: string; displayState?: string };

/** Resolve the L2 `fab` register into its parts so a surface can compose them
 *  across lines (the row-hover flyout card leads with the decisive tokens and
 *  moves the slug to a continuation line). Null when the window has no
 *  parseable fab change or no stage.
 *
 *  The slug is written ONCE: pass the active pane's git branch as `branch`;
 *  when the branch carries the change (`branch.endsWith(`${id}-${slug}`)` — a
 *  fab pane's branch IS the change folder name, already shown by the `git`
 *  row) `slug` is omitted. Otherwise the slug stays — its presence beside a
 *  `main` or hand-named branch is itself the signal that the pane is off its
 *  change branch. */
export function getFabParts(win: WindowInfo, branch?: string): FabParts | null {
  const fabChange = parseFabChange(win.fabChange ?? "");
  if (!fabChange || !win.fabStage) return null;
  const parts: FabParts = { id: fabChange.id, stage: win.fabStage };
  if (!(branch && branch.endsWith(`${fabChange.id}-${fabChange.slug}`))) parts.slug = fabChange.slug;
  if (win.fabDisplayState) parts.displayState = win.fabDisplayState;
  return parts;
}

/** Build the L2 `fab` register string: `<id>[ <slug>] · <stage>[ ·
 *  <displayState>]` — the slug segment is omitted when `branch` carries the
 *  change (see getFabParts). The displayState segment is appended when present
 *  (`fab pane map` may omit it on older binaries). Null when the window has no
 *  parseable fab change or no stage. The plain-text form — copy/aria/title —
 *  so surfaces that colour the state token compose from getFabParts instead. */
export function getFabLine(win: WindowInfo, branch?: string): string | null {
  const parts = getFabParts(win, branch);
  if (!parts) return null;
  return `${parts.id}${parts.slug ? ` ${parts.slug}` : ""} · ${parts.stage}${parts.displayState ? ` · ${parts.displayState}` : ""}`;
}

/** Split a branch's leading fab-style date prefix (`^\d{6}-`) from the rest,
 *  so the `git` row and the status bar's `⑂` segment can dim the least
 *  scannable part of the branch (`prefix` empty when absent). Copy values
 *  always use the full branch, never this split. */
export function splitDatePrefix(branch: string): { prefix: string; rest: string } {
  const m = /^\d{6}-/.exec(branch);
  return m ? { prefix: m[0], rest: branch.slice(m[0].length) } : { prefix: "", rest: branch };
}

export type PrSegment = { text: string; color: string };

export type OperatorLoopFacts = { stale: boolean; lastTickAt?: number };
export type OperatorParts = { head: string; facets?: string };

/** L4 `opr` register. Precedence: `win.monitored === true` WINS — the watched
 *  head leads with the decisive tokens: `watched · <monitoredStage> · tick
 *  <age> ago`; the stage segment is omitted when absent, the tick segment when
 *  `lastTickAt` is 0/absent (never ticked). `facets` = `<monitoredRepo> ·
 *  <monitoredBranch>` (empty segments omitted; undefined when both absent).
 *  Otherwise `win.owner === "operator"` yields the done head
 *  `{ head: "done · operator-touched" }` — no facets, no tick age, and the
 *  `operator` facts are ignored entirely for that branch: a done row has no
 *  live loop, so stale never applies to it (consumers gate data-stale on the
 *  watched branch). Null otherwise (degrade-to-absent, the NoteLine gate).
 *  `stale` is consumed verbatim — the threshold is server-derived, never
 *  recomputed here. */
export function getOperatorParts(
  win: WindowInfo,
  operator: OperatorLoopFacts | undefined,
  nowSeconds: number,
): OperatorParts | null {
  if (win.monitored !== true) {
    return win.owner === "operator" ? { head: "done · operator-touched" } : null;
  }
  let head = "watched";
  if (win.monitoredStage) head += ` · ${win.monitoredStage}`;
  if (operator?.lastTickAt) {
    head += ` · tick ${formatDuration(nowSeconds - operator.lastTickAt)} ago`;
  }
  const facets = [win.monitoredRepo, win.monitoredBranch].filter(Boolean).join(" · ");
  const parts: OperatorParts = { head };
  if (facets) parts.facets = facets;
  return parts;
}

/** Compact review-decision labels shared across all PR register surfaces. */
const PR_REVIEW_LABELS: Record<string, string> = {
  approved: "approved",
  changes_requested: "changes",
  review_required: "review",
};

/** The L3 `PR` register factored into `identity` (`#<n>` + state) and `health`
 *  (checks, review). `getPrSegments` / `getPrRefSegments` join both into the
 *  one-line segment list rendered by the PANE panel, flyout card, and status bar. */
export type PrParts = { identity: PrSegment[]; health: PrSegment[] };

/** Format a PR's identifier: `#1340` for same-repo (`repo` empty/absent),
 *  `fab-kit#512` for cross-repo (`repo` set). */
export function formatPrIdent(pr: { number: number; repo?: string }): string {
  return `${pr.repo ? pr.repo : ""}#${pr.number}`;
}

/** Resolve one `PrRef` into `{ identity, health }` segment groups. */
export function getPrRefParts(pr: PrRef): PrParts {
  const identity: PrSegment[] = [{ text: formatPrIdent(pr), color: "text-text-primary" }];
  if (pr.state) {
    identity.push({
      text: pr.state === "open" && pr.isDraft ? "draft" : pr.state,
      color: PR_STATE_COLORS[pr.state],
    });
  }
  const health: PrSegment[] = [];
  const isOpen = !pr.state || pr.state === "open";
  if (isOpen && pr.checks && pr.checks !== "none") {
    health.push({ text: pr.checks, color: PR_CHECKS_COLORS[pr.checks] });
  }
  if (isOpen && pr.review && pr.review !== "none") {
    health.push({
      text: PR_REVIEW_LABELS[pr.review] ?? pr.review.replace(/_/g, " "),
      color: PR_REVIEW_COLORS[pr.review],
    });
  }
  return { identity, health };
}

/** Build one flat list of colored segments (`[...identity, ...health]`) for a `PrRef`. */
export function getPrRefSegments(pr: PrRef): PrSegment[] {
  const parts = getPrRefParts(pr);
  return [...parts.identity, ...parts.health];
}

/** Return the ordered list of PRs for a window: `win.prs` when populated,
 *  falling back to a single-element list built from scalar `win.pr*` fields. */
export function getPrListEntries(win: WindowInfo): PrRef[] {
  if (win.prs && win.prs.length > 0) {
    return win.prs.filter((pr) => pr.number > 0);
  }
  if (!win.prNumber) return [];
  return [
    {
      url: win.prUrl ?? "",
      number: win.prNumber,
      state: win.prState,
      isDraft: win.prIsDraft,
      checks: win.prChecks,
      review: win.prReview,
      fetchedAt: win.prFetchedAt,
    },
  ];
}

/**
 * Resolve the L3 `PR` register into identity + health parts, e.g.
 * identity `#241 · open`, health `pass · approved` for an open
 * PR; identity `#241 · merged` with EMPTY health once it lands. Returns null
 * unless the window carries a `prNumber`. Gated ONLY on `prNumber` — NOT on
 * `fabChange` — because the L3 register shows the PR for ANY pane on a branch
 * with a PR (derivation is universal, Constitution Principle X; the ladder's
 * per-family dot ownership is a separate concern — see statusDotState). For a
 * merged/closed PR the checks and review parts are suppressed (they're
 * historical once the PR is no longer open); only the terminal state is shown.
 * The state segment color is purely the GitHub state (open→green via
 * PR_STATE_COLORS), NOT a health verdict — health is conveyed by the checks
 * and review segments here plus the sidebar dot. A draft is not dimmed: its
 * state follows PR_STATE_COLORS like any open PR, so an open draft shows
 * green. This reflects the project's "green = health, not merge-readiness"
 * story (a draft with passing checks is healthy, just not flipped to ready)
 * and keeps the PR surfaces consistent.
 */
export function getPrParts(win: WindowInfo): PrParts | null {
  const primary = win.prs && win.prs.length > 0 ? win.prs[0] : undefined;
  const number = win.prNumber ?? primary?.number;
  if (!number) return null;
  const repo = primary && (!win.prNumber || primary.number === win.prNumber) ? primary.repo : undefined;
  return getPrRefParts({
    url: win.prUrl ?? primary?.url ?? "",
    number,
    repo,
    state: win.prState ?? primary?.state,
    isDraft: win.prIsDraft ?? primary?.isDraft,
    checks: win.prChecks ?? primary?.checks,
    review: win.prReview ?? primary?.review,
  });
}

/** Build the L3 `PR` register as ONE flat list of colored segments —
 *  `[...identity, ...health]` from getPrParts — e.g. "#241 · open · pass"
 *  for an open PR, or "#241 · merged" once it lands. Shared by the PANE panel,
 *  flyout card, and status bar; null without `prNumber`. */
export function getPrSegments(win: WindowInfo): PrSegment[] | null {
  const parts = getPrParts(win);
  if (!parts) return null;
  return [...parts.identity, ...parts.health];
}
