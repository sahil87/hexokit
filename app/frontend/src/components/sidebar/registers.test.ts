import { describe, it, expect } from "vitest";
import {
  formatCompactTokens,
  getOutputLine,
  getAgentLine,
  getRunLine,
  shortenModelName,
  getModelParts,
  getModelLine,
  getContextLine,
  getContextParts,
  getFabParts,
  getFabLine,
  getOperatorParts,
  getPrParts,
  getPrSegments,
  getTmxLabel,
  splitDatePrefix,
} from "./registers";
import { makeWindow, makeWindowWithPanes } from "@/test-utils/fixtures";

describe("getTmxLabel (tmx identity row)", () => {
  // paneIndex values start at 1 here: tmux's #{pane_index} honours
  // pane-base-index, and the ordinal must not be derived from it.
  it("a single pane reads its id alone — no pane n/m for the common case", () => {
    const win = makeWindow({
      panes: [{ paneId: "%107", paneIndex: 1, cwd: "/home", command: "zsh", isActive: true }],
    });
    expect(getTmxLabel(win)).toBe("%107");
  });

  it("multi-pane: the id leads and the ordinal only disambiguates", () => {
    const win = makeWindow({
      panes: [
        { paneId: "%107", paneIndex: 1, cwd: "/home", command: "zsh", isActive: false },
        { paneId: "%108", paneIndex: 2, cwd: "/home", command: "zsh", isActive: false },
        { paneId: "%109", paneIndex: 3, cwd: "/home", command: "claude", isActive: true },
      ],
    });
    expect(getTmxLabel(win)).toBe("%109 · 3/3");
  });

  it("single pane with an empty paneId reads empty", () => {
    const win = makeWindow({
      panes: [{ paneId: "", paneIndex: 1, cwd: "/home", command: "zsh", isActive: true }],
    });
    expect(getTmxLabel(win)).toBe("");
  });

  it("no panes reads empty (nothing to say, nothing to copy)", () => {
    expect(getTmxLabel(makeWindow({}))).toBe("");
    expect(getTmxLabel(makeWindow({ panes: [] }))).toBe("");
  });

  it("panes but none active: ordinal falls back to 1 and NO id is shown (the id comes only from the active pane)", () => {
    const win = makeWindow({
      panes: [
        { paneId: "%107", paneIndex: 1, cwd: "/home", command: "zsh", isActive: false },
        { paneId: "%108", paneIndex: 2, cwd: "/home", command: "zsh", isActive: false },
      ],
    });
    expect(getTmxLabel(win)).toBe("1/2");
  });

  it("multi-pane with an empty active paneId: the ordinal alone disambiguates", () => {
    const win = makeWindow({
      panes: [
        { paneId: "%107", paneIndex: 1, cwd: "/home", command: "zsh", isActive: false },
        { paneId: "", paneIndex: 2, cwd: "/home", command: "zsh", isActive: true },
      ],
    });
    expect(getTmxLabel(win)).toBe("2/2");
  });
});

// The register-line resolvers live in this shared module so the PANE panel,
// the row-hover flyout card, and the status bar render from one source. These
// tests pin the resolver behavior; the panel's own rendering coverage lives in
// status-panel.test.tsx.

describe("getOutputLine (L0)", () => {
  it("active window with a command: '<cmd> · flowing'", () => {
    expect(getOutputLine(makeWindowWithPanes({ activity: "active" }), 1000)).toBe("zsh · flowing");
  });

  it("active window without a command: bare 'flowing'", () => {
    expect(getOutputLine(makeWindow({ activity: "active" }), 1000)).toBe("flowing");
  });

  it("idle window with command + timestamp: '<cmd> · idle Xm' — no narration", () => {
    expect(getOutputLine(makeWindowWithPanes({ activity: "idle", activityTimestamp: 760 }), 1000)).toBe(
      "zsh · idle 4m",
    );
  });

  it("idle window with no command but a timestamp: 'idle Xm'", () => {
    expect(getOutputLine(makeWindow({ activity: "idle", activityTimestamp: 940 }), 1000)).toBe(
      "idle 1m",
    );
  });

  it("idle window with a command but no usable timestamp: bare '<cmd>'", () => {
    expect(getOutputLine(makeWindowWithPanes({ activity: "idle", activityTimestamp: 0 }), 1000)).toBe("zsh");
    expect(getOutputLine(makeWindowWithPanes({ activity: "idle", activityTimestamp: 1000 }), 1000)).toBe(
      "zsh",
    );
  });

  it("idle window with neither command nor timestamp: bare 'idle'", () => {
    expect(getOutputLine(makeWindow({ activity: "idle", activityTimestamp: 0 }), 1000)).toBe("idle");
  });
});

describe("getAgentLine (L1)", () => {
  it("null when no agentState", () => {
    expect(getAgentLine(makeWindow({}))).toBeNull();
  });

  it("state + duration when the rk-computed duration is present", () => {
    expect(getAgentLine(makeWindow({ agentState: "waiting", agentIdleDuration: "3m" }))).toBe(
      "waiting 3m",
    );
  });

  it("bare state when no duration", () => {
    expect(getAgentLine(makeWindow({ agentState: "active" }))).toBe("active");
  });

  it("active with a duration renders bare — the duration shows only on the rest states", () => {
    expect(getAgentLine(makeWindow({ agentState: "active", agentIdleDuration: "12m" }))).toBe("active");
  });
});

describe("getRunLine (unified L0/L1 run register)", () => {
  it("agent pane prefers activePane.agentProvider, then win.agentProvider, then command", () => {
    const winWithPaneProvider = makeWindow({
      agentState: "active",
      agentProvider: "claude",
      paneCommand: "zsh",
      panes: [
        {
          paneId: "%1",
          paneIndex: 0,
          cwd: "/home",
          command: "node",
          agentProvider: "pi",
          isActive: true,
        },
      ],
    });
    expect(getRunLine(winWithPaneProvider, 1000)).toBe("pi · active");

    const winWithWinProvider = makeWindow({
      agentState: "waiting",
      agentIdleDuration: "3m",
      agentProvider: "claude",
      paneCommand: "zsh",
    });
    expect(getRunLine(winWithWinProvider, 1000)).toBe("claude · waiting 3m");

    const winWithCommand = makeWindowWithPanes({
      agentState: "idle",
      agentIdleDuration: "12m",
    });
    expect(getRunLine(winWithCommand, 1000)).toBe("zsh · idle 12m");
  });

  it("agent pane with no cli or command falls back to bare stateText", () => {
    expect(getRunLine(makeWindow({ agentState: "active" }), 1000)).toBe("active");
  });

  it("non-agent pane delegates to getOutputLine", () => {
    expect(getRunLine(makeWindowWithPanes({ activity: "active" }), 1000)).toBe("zsh · flowing");
    expect(getRunLine(makeWindowWithPanes({ activity: "idle", activityTimestamp: 700 }), 1000)).toBe("zsh · idle 5m");
  });
});

describe("shortenModelName, getModelParts, & getModelLine (mdl register)", () => {
  it("shortens provider prefixes, date suffixes, -preview/-latest, and leading claude-", () => {
    expect(shortenModelName("google-vertex/gemini-4-argon")).toBe("gemini-4-argon");
    expect(shortenModelName("openrouter/moonshotai/kimi-k3.1-pro")).toBe("kimi-k3.1-pro");
    expect(shortenModelName("claude-opus-4-6")).toBe("opus-4-6");
    expect(shortenModelName("claude-sonnet-4-5-20250929")).toBe("sonnet-4-5");
    expect(shortenModelName("gemini-3-flash-preview")).toBe("gemini-3-flash");
    expect(shortenModelName("gpt-6.2-astra-latest")).toBe("gpt-6.2-astra");
    expect(shortenModelName("  ")).toBe("");
  });

  it("returns null when contextUsage or model is absent/empty", () => {
    expect(getModelParts(makeWindow({}))).toBeNull();
    expect(
      getModelParts(
        makeWindow({
          contextUsage: { usedTokens: 50000, observedAt: "2026-12-12T05:00:00Z", agentSession: "claude:1" },
        }),
      ),
    ).toBeNull();
    expect(getModelLine(makeWindow({}))).toBeNull();
  });

  it("composes shortened displayText and full un-shortened copyValue/titleText with effort", () => {
    const win = makeWindow({
      contextUsage: {
        usedTokens: 388000,
        capacityTokens: 1000000,
        model: "google-vertex/gemini-4-argon",
        effort: "high",
        observedAt: "2026-12-12T05:07:46Z",
        agentSession: "pi:1",
      },
    });
    expect(getModelParts(win)).toEqual({
      modelText: "gemini-4-argon",
      effortText: "high",
      displayText: "gemini-4-argon · high",
      copyValue: "google-vertex/gemini-4-argon · high",
      titleText: "google-vertex/gemini-4-argon · high",
    });
    expect(getModelLine(win)).toBe("gemini-4-argon · high");
  });

  it("omits effort when absent", () => {
    const win = makeWindow({
      contextUsage: {
        usedTokens: 86136,
        capacityTokens: 200000,
        model: "claude-opus-4-6-20250929",
        observedAt: "2026-12-12T05:07:46Z",
        agentSession: "claude:1",
      },
    });
    expect(getModelParts(win)).toEqual({
      modelText: "opus-4-6",
      displayText: "opus-4-6",
      copyValue: "claude-opus-4-6-20250929",
      titleText: "claude-opus-4-6-20250929",
    });
    expect(getModelLine(win)).toBe("opus-4-6");
  });
});

describe("getFabLine (L2)", () => {
  it("null when no fab change", () => {
    expect(getFabLine(makeWindow({}))).toBeNull();
  });

  it("null when a fab change exists but no stage", () => {
    expect(getFabLine(makeWindow({ fabChange: "260805-93dy-row-flyout" }))).toBeNull();
  });

  it("id + slug + stage without displayState", () => {
    expect(getFabLine(makeWindow({ fabChange: "260805-93dy-row-flyout", fabStage: "apply" }))).toBe(
      "93dy row-flyout · apply",
    );
  });

  it("appends the displayState segment when present", () => {
    expect(
      getFabLine(
        makeWindow({ fabChange: "260805-93dy-row-flyout", fabStage: "review", fabDisplayState: "failed" }),
      ),
    ).toBe("93dy row-flyout · review · failed");
  });

  it("the slug is written once: a branch carrying the change drops it", () => {
    const win = makeWindow({
      fabChange: "260805-93dy-row-flyout",
      fabStage: "review",
      fabDisplayState: "failed",
    });
    expect(getFabLine(win, "260805-93dy-row-flyout")).toBe("93dy · review · failed");
  });

  it("a branch NOT carrying the change keeps the slug (the off-branch signal)", () => {
    const win = makeWindow({ fabChange: "260805-93dy-row-flyout", fabStage: "apply" });
    expect(getFabLine(win, "main")).toBe("93dy row-flyout · apply");
    expect(getFabLine(win, "t7vy-launch")).toBe("93dy row-flyout · apply");
    // A same-suffix-but-different-id branch is not the change's branch.
    expect(getFabLine(win, "260901-zzzz-row-flyout")).toBe("93dy row-flyout · apply");
  });
});

describe("splitDatePrefix", () => {
  it("splits a leading six-digit date prefix", () => {
    expect(splitDatePrefix("260913-png4-compose-default-on")).toEqual({
      prefix: "260913-",
      rest: "png4-compose-default-on",
    });
  });

  it("no prefix: empty prefix, the whole branch as rest", () => {
    expect(splitDatePrefix("main")).toEqual({ prefix: "", rest: "main" });
    expect(splitDatePrefix("26091-short")).toEqual({ prefix: "", rest: "26091-short" });
    expect(splitDatePrefix("")).toEqual({ prefix: "", rest: "" });
  });
});

describe("getPrSegments (L3)", () => {
  it("null without a prNumber (the only gate — never fabChange)", () => {
    expect(getPrSegments(makeWindow({}))).toBeNull();
    expect(getPrSegments(makeWindow({ fabChange: "260805-93dy-x", prState: "open" }))).toBeNull();
  });

  it("open PR: number, state, checks, review — each with its vocabulary color", () => {
    const segs = getPrSegments(
      makeWindow({ prNumber: 241, prState: "open", prChecks: "pass", prReview: "approved" }),
    );
    expect(segs).toEqual([
      { text: "#241", color: "text-text-primary" },
      { text: "open", color: "text-accent-green" },
      { text: "pass", color: "text-accent-green" },
      { text: "approved", color: "text-accent-green" },
    ]);
  });

  it("merged PR suppresses historical checks/review", () => {
    const segs = getPrSegments(
      makeWindow({ prNumber: 241, prState: "merged", prChecks: "fail", prReview: "changes_requested" }),
    );
    expect(segs).toEqual([
      { text: "#241", color: "text-text-primary" },
      { text: "merged", color: "text-signal-purple" },
    ]);
  });

  it("open draft renders as `draft` and keeps the open state color; closed draft stays `closed`", () => {
    const openDraft = getPrSegments(makeWindow({ prNumber: 7, prState: "open", prIsDraft: true }));
    expect(openDraft?.[1]).toEqual({ text: "draft", color: "text-accent-green" });
    const closedDraft = getPrSegments(makeWindow({ prNumber: 8, prState: "closed", prIsDraft: true }));
    expect(closedDraft?.[1]).toEqual({ text: "closed", color: "text-signal-red" });
  });

  it("failing signals color red; review uses compact short-word labels with underscore fallback", () => {
    const segs = getPrSegments(
      makeWindow({ prNumber: 7, prState: "open", prChecks: "fail", prReview: "changes_requested" }),
    );
    expect(segs?.[2]).toEqual({ text: "fail", color: "text-signal-red" });
    expect(segs?.[3]).toEqual({ text: "changes", color: "text-signal-red" });

    const req = getPrSegments(
      makeWindow({ prNumber: 8, prState: "open", prChecks: "none", prReview: "review_required" }),
    );
    expect(req?.[2]).toEqual({ text: "review", color: "text-signal-yellow" });

    const unknown = getPrSegments(
      makeWindow(JSON.parse('{"prNumber":9,"prState":"open","prReview":"custom_gate"}')),
    );
    expect(unknown?.[2]?.text).toBe("custom gate");
  });
});

// The parts resolvers feed the row-hover flyout card, which composes the fab
// and pr registers across multiple lines; the joined formatters above are
// pinned byte-identical for the PANE panel (status-panel.tsx) and status bar.
describe("getFabParts", () => {
  it("null under the same gate as getFabLine (no parseable change or no stage)", () => {
    expect(getFabParts(makeWindow({}))).toBeNull();
    expect(getFabParts(makeWindow({ fabChange: "260805-93dy-row-flyout" }))).toBeNull();
  });

  it("resolves id, slug, stage separately; displayState only when present", () => {
    expect(
      getFabParts(
        makeWindow({ fabChange: "260805-93dy-row-flyout", fabStage: "review", fabDisplayState: "failed" }),
      ),
    ).toEqual({ id: "93dy", slug: "row-flyout", stage: "review", displayState: "failed" });
    expect(getFabParts(makeWindow({ fabChange: "260805-93dy-row-flyout", fabStage: "apply" }))).toEqual({
      id: "93dy",
      slug: "row-flyout",
      stage: "apply",
    });
  });

  it("a branch carrying the change yields no slug", () => {
    const win = makeWindow({ fabChange: "260805-93dy-row-flyout", fabStage: "apply" });
    expect(getFabParts(win, "260805-93dy-row-flyout")).toEqual({ id: "93dy", stage: "apply" });
  });

  it("`main` and no branch argument both keep the slug", () => {
    const win = makeWindow({ fabChange: "260805-93dy-row-flyout", fabStage: "apply" });
    expect(getFabParts(win, "main")?.slug).toBe("row-flyout");
    expect(getFabParts(win)?.slug).toBe("row-flyout");
  });
});

describe("getPrSegments", () => {
  it("null without a prNumber — even with a bare prUrl", () => {
    expect(getPrSegments(makeWindow({}))).toBeNull();
    expect(getPrSegments(makeWindow({ prUrl: "https://github.com/o/r/pull/9" }))).toBeNull();
  });

  it("one flat list: number, state, then checks and review", () => {
    expect(
      getPrSegments(makeWindow({ prNumber: 241, prState: "open", prChecks: "pass", prReview: "approved" })),
    ).toEqual([
      { text: "#241", color: "text-text-primary" },
      { text: "open", color: "text-accent-green" },
      { text: "pass", color: "text-accent-green" },
      { text: "approved", color: "text-accent-green" },
    ]);
  });

  it("a merged PR drops checks and review — they are history once it lands", () => {
    expect(
      getPrSegments(
        makeWindow({ prNumber: 241, prState: "merged", prChecks: "fail", prReview: "changes_requested" }),
      ),
    ).toEqual([
      { text: "#241", color: "text-text-primary" },
      { text: "merged", color: "text-signal-purple" },
    ]);
  });

  it("an open draft keeps every segment — the widest line the register produces", () => {
    expect(
      getPrSegments(
        makeWindow({
          prNumber: 540,
          prState: "open",
          prIsDraft: true,
          prChecks: "pending",
          prReview: "changes_requested",
        }),
      )!.map((s) => s.text),
    ).toEqual(["#540", "draft", "pending", "changes"]);
  });
});

describe("getPrParts (L3 identity/health split)", () => {
  it("null without a prNumber — even with a bare prUrl", () => {
    expect(getPrParts(makeWindow({}))).toBeNull();
    expect(getPrParts(makeWindow({ prUrl: "https://github.com/o/r/pull/9" }))).toBeNull();
  });

  it("open PR: identity is number + state, health is checks + review", () => {
    const win = makeWindow({ prNumber: 241, prState: "open", prChecks: "pass", prReview: "approved" });
    expect(getPrParts(win)).toEqual({
      identity: [
        { text: "#241", color: "text-text-primary" },
        { text: "open", color: "text-accent-green" },
      ],
      health: [
        { text: "pass", color: "text-accent-green" },
        { text: "approved", color: "text-accent-green" },
      ],
    });
  });

  it("checks-only and review-only leave the other half out; `none` counts as absent", () => {
    expect(getPrParts(makeWindow({ prNumber: 7, prState: "open", prChecks: "fail" }))?.health).toEqual([
      { text: "fail", color: "text-signal-red" },
    ]);
    expect(
      getPrParts(makeWindow({ prNumber: 7, prState: "open", prChecks: "none", prReview: "approved" }))?.health,
    ).toEqual([{ text: "approved", color: "text-accent-green" }]);
    expect(getPrParts(makeWindow({ prNumber: 7, prState: "open", prChecks: "none", prReview: "none" }))?.health).toEqual([]);
  });

  it("a draft renders `draft` as its identity state segment with the open color", () => {
    expect(getPrParts(makeWindow({ prNumber: 7, prState: "open", prIsDraft: true }))?.identity[1]).toEqual({
      text: "draft",
      color: "text-accent-green",
    });
  });

  it("merged/closed: health is EMPTY — checks and review are history once the PR leaves open", () => {
    const merged = getPrParts(
      makeWindow({ prNumber: 241, prState: "merged", prChecks: "fail", prReview: "changes_requested" }),
    );
    expect(merged?.identity.map((s) => s.text)).toEqual(["#241", "merged"]);
    expect(merged?.health).toEqual([]);
    expect(getPrParts(makeWindow({ prNumber: 241, prState: "closed", prChecks: "pass" }))?.health).toEqual([]);
  });

  it("no state yet: identity is the bare number and health still renders (the PR is treated as open)", () => {
    const parts = getPrParts(makeWindow({ prNumber: 9, prChecks: "pending" }));
    expect(parts?.identity.map((s) => s.text)).toEqual(["#9"]);
    expect(parts?.health.map((s) => s.text)).toEqual(["pending"]);
  });

  it("getPrSegments is exactly identity followed by health", () => {
    for (const win of [
      makeWindow({ prNumber: 241, prState: "open", prChecks: "pass", prReview: "approved" }),
      makeWindow({ prNumber: 540, prState: "open", prIsDraft: true, prChecks: "pending", prReview: "changes_requested" }),
      makeWindow({ prNumber: 241, prState: "merged", prChecks: "fail" }),
      makeWindow({ prNumber: 9 }),
    ]) {
      const parts = getPrParts(win)!;
      expect(getPrSegments(win)).toEqual([...parts.identity, ...parts.health]);
    }
  });
});

describe("getOperatorParts (L4)", () => {
  it("null unless win.monitored === true", () => {
    expect(getOperatorParts(makeWindow({}), { stale: false, lastTickAt: 900 }, 1000)).toBeNull();
    expect(getOperatorParts(makeWindow({ monitored: false }), { stale: false }, 1000)).toBeNull();
  });

  it("head leads with the decisive tokens; facets are repo · branch", () => {
    const parts = getOperatorParts(
      makeWindow({
        monitored: true,
        monitoredStage: "apply",
        monitoredRepo: "run-kit",
        monitoredBranch: "fab/wuiu",
      }),
      { stale: false, lastTickAt: 880 },
      1000,
    );
    expect(parts).toEqual({ head: "watched · apply · tick 2m ago", facets: "run-kit · fab/wuiu" });
  });

  it("omits the stage segment when absent and the tick segment when lastTickAt is 0/undefined or operator is undefined", () => {
    expect(
      getOperatorParts(makeWindow({ monitored: true, monitoredStage: "review" }), { stale: false }, 1000),
    ).toEqual({ head: "watched · review" });
    expect(
      getOperatorParts(makeWindow({ monitored: true, monitoredStage: "review" }), { stale: false, lastTickAt: 0 }, 1000),
    ).toEqual({ head: "watched · review" });
    expect(getOperatorParts(makeWindow({ monitored: true, monitoredStage: "review" }), undefined, 1000)).toEqual({
      head: "watched · review",
    });
  });

  it("tick without a stage reads 'watched · tick <age> ago'; facets undefined when both absent", () => {
    expect(
      getOperatorParts(makeWindow({ monitored: true }), { stale: true, lastTickAt: 540 }, 1000),
    ).toEqual({ head: "watched · tick 7m ago" });
  });

  it("ages via formatDuration; a non-positive elapsed renders 'tick 0s ago'", () => {
    expect(
      getOperatorParts(makeWindow({ monitored: true }), { stale: false, lastTickAt: 1000 }, 1000)?.head,
    ).toBe("watched · tick 0s ago");
    expect(
      getOperatorParts(makeWindow({ monitored: true }), { stale: false, lastTickAt: 900 }, 700)?.head,
    ).toBe("watched · tick 0s ago");
  });

  it("omits empty facet segments", () => {
    expect(
      getOperatorParts(makeWindow({ monitored: true, monitoredRepo: "run-kit" }), undefined, 1000),
    ).toEqual({ head: "watched", facets: "run-kit" });
  });

  it("owner-only window resolves to the done head — no facets, no tick, operator facts ignored", () => {
    expect(
      getOperatorParts(makeWindow({ owner: "operator" }), { stale: true, lastTickAt: 880 }, 1000),
    ).toEqual({ head: "done · operator-touched" });
  });

  it("monitored wins over owner — the watched head, owner ignored", () => {
    expect(
      getOperatorParts(
        makeWindow({ monitored: true, monitoredStage: "apply", owner: "operator" }),
        { stale: false, lastTickAt: 880 },
        1000,
      ),
    ).toEqual({ head: "watched · apply · tick 2m ago" });
  });

  it("neither monitored nor owner → null", () => {
    expect(getOperatorParts(makeWindow({}), undefined, 1000)).toBeNull();
  });

  it("formats cross-repo PR identifiers as repo#N when repo is set on the primary PR", () => {
    const win = makeWindow({
      prNumber: 512,
      prState: "open",
      prChecks: "pass",
      prs: [{ url: "https://github.com/sahil87/fab-kit/pull/512", number: 512, repo: "fab-kit", state: "open", checks: "pass" }],
    });
    expect(getPrSegments(win)?.[0]).toEqual({ text: "fab-kit#512", color: "text-text-primary" });
  });
});

describe("getContextParts & getContextLine (ctx register)", () => {
  it("formats compact tokens across <1000, k, and M", () => {
    expect(formatCompactTokens(850)).toBe("850");
    expect(formatCompactTokens(86136)).toBe("86k");
    expect(formatCompactTokens(200000)).toBe("200k");
    expect(formatCompactTokens(1000000)).toBe("1M");
    expect(formatCompactTokens(1250000)).toBe("1.3M");
  });

  it("returns null when contextUsage is absent or usedTokens <= 0", () => {
    expect(getContextParts(makeWindow({}))).toBeNull();
    expect(
      getContextParts(
        makeWindow({
          contextUsage: { usedTokens: 0, observedAt: "2026-12-12T05:00:00Z", agentSession: "claude:1" },
        }),
      ),
    ).toBeNull();
  });

  it("composes 43% · 86k/200k · 68t/s and applies threshold colors (<70 primary, 70-84 yellow, >=85 red)", () => {
    const win = makeWindow({
      contextUsage: {
        usedTokens: 86136,
        capacityTokens: 200000,
        percent: 43,
        tps: 68.4,
        model: "claude-opus-4-6",
        observedAt: "2026-12-12T05:07:46Z",
        agentSession: "claude:1",
      },
    });
    const parts = getContextParts(win);
    expect(parts).toEqual({
      percent: 43,
      percentText: "43%",
      percentColor: "text-text-primary",
      tokensText: "86k/200k",
      tpsText: "68t/s",
      copyValue: "43% · 86,136 / 200,000 tokens · 68.4 tok/s",
      titleText: "43% · 86,136 / 200,000 tokens · 68.4 tok/s",
    });
    expect(getContextLine(win)).toBe("43% · 86k/200k · 68t/s");

    for (const [pct, wantColor] of [
      [69, "text-text-primary"],
      [70, "text-signal-yellow"],
      [84, "text-signal-yellow"],
      [85, "text-signal-red"],
    ] as const) {
      expect(
        getContextParts(
          makeWindow({
            contextUsage: {
              usedTokens: pct * 1000,
              capacityTokens: 100000,
              percent: pct,
              observedAt: "2026-12-12T05:00:00Z",
              agentSession: "claude:1",
            },
          }),
        )?.percentColor,
      ).toBe(wantColor);
    }
  });

  it("degrades cleanly when capacityTokens or tps is absent", () => {
    const noTPS = makeWindow({
      contextUsage: {
        usedTokens: 50000,
        capacityTokens: 200000,
        percent: 25,
        observedAt: "2026-12-12T05:00:00Z",
        agentSession: "claude:1",
      },
    });
    expect(getContextLine(noTPS)).toBe("25% · 50k/200k");

    const noCap = makeWindow({
      contextUsage: {
        usedTokens: 50000,
        tps: 42.1,
        observedAt: "2026-12-12T05:00:00Z",
        agentSession: "claude:1",
      },
    });
    expect(getContextLine(noCap)).toBe("50k tok · 42t/s");
  });
});


it("keeps the split's status, model and context together", () => {
  const pane = makeWindowWithPanes().panes![0]!;
  const usage = { usedTokens: 100, model: "unrelated", observedAt: "", agentSession: "claude:a" };
  const win = makeWindow({
    statusPaneId: "%2",
    agentState: "waiting",
    agentProvider: "claude",
    contextUsage: usage,
    panes: [
      { ...pane, paneId: "%1", agentProvider: "claude", contextUsage: usage },
      { ...pane, paneId: "%2", agentProvider: "codex", isActive: false },
    ],
  });
  expect(getRunLine(win, 0)).toBe("codex · waiting");
  expect(getModelParts(win)).toBeNull();
  expect(getContextParts(win)).toBeNull();
});

it("labels a resumed thread’s recorded model separately from live usage", () => {
  const pane = makeWindowWithPanes().panes![0]!;
  const win = makeWindow({
    statusPaneId: pane.paneId,
    agentState: "idle",
    panes: [{ ...pane, lastTurnModel: "model-a", lastTurnEffort: "high" }],
  });
  expect(getModelParts(win)?.titleText).toBe("Last recorded turn · model-a · high");
  expect(getContextParts(win)).toBeNull();
});
