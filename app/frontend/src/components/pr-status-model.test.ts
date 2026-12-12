import { describe, it, expect, afterEach } from "vitest";
import { cleanup } from "@testing-library/react";
import {
  prOwnsGlyph,
  prGlyphColor,
  otherOpenPrSummary,
  PR_STATE_COLORS,
  FAB_STATE_COLORS,
  PIP_COLOR,
  statusDotState,
} from "./pr-status-model";
import { resolveWindowCli } from "./cli-icons";
import { makeWindow } from "@/test-utils/fixtures";

afterEach(() => {
  cleanup();
});

describe("resolveWindowCli — inbuilt Lobe CLI & terminal icon resolution", () => {
  it.each([
    { field: { agentProvider: "claude" }, want: "claude" },
    { field: { agentProvider: "claude-code" }, want: "claude" },
    { field: { agentProvider: "codex" }, want: "codex" },
    { field: { agentProvider: "openai" }, want: "codex" },
    { field: { agentProvider: "pi" }, want: "pi" },
    { field: { agentProvider: "gemini" }, want: "gemini" },
    { field: { agentProvider: "gemini-cli" }, want: "gemini" },
    { field: { agentProvider: "copilot" }, want: "copilot" },
    { field: { agentProvider: "githubcopilot" }, want: "copilot" },
    { field: { agentProvider: "kimi" }, want: "kimi" },
    { field: { agentProvider: "kimi-code" }, want: "kimi" },
    { field: { agentProvider: "opencode" }, want: "opencode" },
    { field: { agentProvider: "agy" }, want: "agy" },
    { field: { agentProvider: "antigravity" }, want: "agy" },
    { field: { agentProvider: "amp" }, want: "amp" },
    { field: { agentProvider: "goose" }, want: "goose" },
    { field: { agentProvider: "kilo" }, want: "kilocode" },
    { field: { agentProvider: "qwen" }, want: "qwen" },
    { field: { agentProvider: "cursor" }, want: "cursor" },
  ] as const)("resolves agentProvider $field.agentProvider to $want", ({ field, want }) => {
    expect(resolveWindowCli(makeWindow(field))).toBe(want);
  });

  it("falls back to generic 'agent' for an unknown custom gig CLI in agentProvider", () => {
    expect(resolveWindowCli(makeWindow({ agentProvider: "my-custom-cli" }))).toBe("agent");
  });

  it("resolves from monitoredAgent when agentProvider is absent", () => {
    expect(resolveWindowCli(makeWindow({ monitoredAgent: "pi" }))).toBe("pi");
  });

  it("resolves from active pane command or paneCommand when session options are absent", () => {
    expect(resolveWindowCli(makeWindow({ paneCommand: "/usr/local/bin/codex" }))).toBe("codex");
    expect(
      resolveWindowCli(
        makeWindow({
          paneCommand: "zsh",
          panes: [
            { paneId: "%1", paneIndex: 0, cwd: "/tmp", command: "zsh", isActive: false },
            { paneId: "%2", paneIndex: 1, cwd: "/tmp", command: "claude", isActive: true },
          ],
        }),
      ),
    ).toBe("claude");
  });

  it("resolves to generic 'agent' when agentState is present but CLI name is unknown", () => {
    expect(resolveWindowCli(makeWindow({ agentState: "active", paneCommand: "zsh" }))).toBe("agent");
  });

  it("resolves to 'terminal' when no agent is running", () => {
    expect(resolveWindowCli(makeWindow({ paneCommand: "zsh", activity: "idle" }))).toBe("terminal");
    expect(resolveWindowCli(makeWindow({ paneCommand: "cargo", activity: "active" }))).toBe("terminal");
  });
});

describe("statusDotState — 4-state presence pip model (none · working · waiting · unread)", () => {
  it("idle & read agent window → status 'none' (no pip)", () => {
    const state = statusDotState(makeWindow({ agentProvider: "claude", agentState: "idle" }));
    expect(state).toEqual({ status: "none", cli: "claude", waiting: false });
  });

  it("active agent window → status 'working'", () => {
    const state = statusDotState(makeWindow({ agentProvider: "pi", agentState: "active" }));
    expect(state).toEqual({ status: "working", cli: "pi", waiting: false });
  });

  it("waiting agent window → status 'waiting' with waiting: true (highest precedence)", () => {
    const state = statusDotState(
      makeWindow({ agentProvider: "codex", agentState: "waiting" }),
      { unread: true },
    );
    expect(state).toEqual({ status: "waiting", cli: "codex", waiting: true });
  });

  it("idle agent window with unread: true → status 'unread'", () => {
    const state = statusDotState(
      makeWindow({ agentProvider: "claude", agentState: "idle" }),
      { unread: true },
    );
    expect(state).toEqual({ status: "unread", cli: "claude", waiting: false });
  });

  it("working outranks unread when a new turn starts on an unread tab", () => {
    const state = statusDotState(
      makeWindow({ agentProvider: "claude", agentState: "active" }),
      { unread: true },
    );
    expect(state).toEqual({ status: "working", cli: "claude", waiting: false });
  });

  it("agent window ignores L0 activity === 'active' when agentState is idle", () => {
    const state = statusDotState(
      makeWindow({ agentProvider: "claude", agentState: "idle", activity: "active" }),
    );
    expect(state).toEqual({ status: "none", cli: "claude", waiting: false });
  });

  it("plain terminal window uses L0 activity: active → 'working', idle → 'none'", () => {
    expect(statusDotState(makeWindow({ activity: "active", paneCommand: "cargo" }))).toEqual({
      status: "working",
      cli: "terminal",
      waiting: false,
    });
    expect(statusDotState(makeWindow({ activity: "idle", paneCommand: "zsh" }))).toEqual({
      status: "none",
      cli: "terminal",
      waiting: false,
    });
  });

  it("ignores fabChange, fabStage, fabDisplayState ('failed' included), and PR fields", () => {
    const state = statusDotState(
      makeWindow({
        fabChange: "260615-x",
        fabStage: "review",
        fabDisplayState: "failed",
        prNumber: 7,
        prState: "merged",
        agentProvider: "claude",
        agentState: "idle",
      }),
    );
    expect(state).toEqual({ status: "none", cli: "claude", waiting: false });
  });

  it("PIP_COLOR maps working → blue, waiting → yellow, unread → green", () => {
    expect(PIP_COLOR).toEqual({
      working: "bg-signal-blue",
      waiting: "bg-signal-yellow",
      unread: "bg-accent-green",
    });
  });
});

// FAB_STATE_COLORS — the fab register's trailing-state hue map: green for
// running/landed (active, done), yellow for a gated wait (ready, pending),
// red for failed. `skipped` and unknown states deliberately have no entry —
// the `?? ""` lookup renders them with no extra class.
describe("FAB_STATE_COLORS — displayState hue map", () => {
  it.each([
    { state: "active", want: "text-accent-green" },
    { state: "done", want: "text-accent-green" },
    { state: "ready", want: "text-signal-yellow" },
    { state: "pending", want: "text-signal-yellow" },
    { state: "failed", want: "text-signal-red" },
  ] as const)("$state → $want", ({ state, want }) => {
    expect(FAB_STATE_COLORS[state]).toBe(want);
  });

  it("skipped and unknown states fall through to no extra class", () => {
    expect(FAB_STATE_COLORS["skipped"] ?? "").toBe("");
    expect(FAB_STATE_COLORS["bogus"] ?? "").toBe("");
  });
});

describe("prOwnsGlyph — owned-PR gate", () => {
  it("owns for an open PR", () => {
    expect(prOwnsGlyph(makeWindow({ prNumber: 7, prState: "open" }))).toBe(true);
  });

  it("owns for a merged PR (durable purple glyph)", () => {
    expect(prOwnsGlyph(makeWindow({ prNumber: 7, prState: "merged" }))).toBe(true);
  });

  it("owns for a failing open PR", () => {
    expect(prOwnsGlyph(makeWindow({ prNumber: 7, prState: "open", prChecks: "fail" }))).toBe(true);
  });

  it("owns for a closed-unmerged PR (red ✕ glyph, D2)", () => {
    expect(prOwnsGlyph(makeWindow({ prNumber: 7, prState: "closed" }))).toBe(true);
  });

  it("never owns without a prNumber", () => {
    expect(prOwnsGlyph(makeWindow({ prState: "open" }))).toBe(false);
    expect(prOwnsGlyph(makeWindow({}))).toBe(false);
  });

  it("never owns with an unknown/absent prState (unconfident branch fallback)", () => {
    expect(prOwnsGlyph(makeWindow({ prNumber: 7 }))).toBe(false);
  });
});

describe("prGlyphColor — rest-glyph color mapping", () => {
  it("open + passing checks → green", () => {
    expect(prGlyphColor(makeWindow({ prNumber: 7, prState: "open", prChecks: "pass" }))).toBe(
      "text-accent-green",
    );
  });

  it("merged → purple (historical failing checks ignored — merged wins)", () => {
    expect(prGlyphColor(makeWindow({ prNumber: 7, prState: "merged", prChecks: "fail" }))).toBe(
      "text-signal-purple",
    );
    expect(
      prGlyphColor(makeWindow({ prNumber: 7, prState: "merged", prReview: "changes_requested" })),
    ).toBe("text-signal-purple");
  });

  it("checks pending → yellow (checks running — the NEW glyph state)", () => {
    expect(prGlyphColor(makeWindow({ prNumber: 7, prState: "open", prChecks: "pending" }))).toBe(
      "text-signal-yellow",
    );
  });

  it("open with no decisive checks signal → green (pending requires prChecks === 'pending')", () => {
    expect(prGlyphColor(makeWindow({ prNumber: 7, prState: "open" }))).toBe("text-accent-green");
    expect(prGlyphColor(makeWindow({ prNumber: 7, prState: "open", prChecks: "none" }))).toBe(
      "text-accent-green",
    );
  });

  it("failing checks → red", () => {
    expect(prGlyphColor(makeWindow({ prNumber: 7, prState: "open", prChecks: "fail" }))).toBe(
      "text-signal-red",
    );
  });

  it("changes requested → red (isFailish covers review too)", () => {
    expect(
      prGlyphColor(
        makeWindow({ prNumber: 7, prState: "open", prChecks: "pass", prReview: "changes_requested" }),
      ),
    ).toBe("text-signal-red");
  });

  it("open + draft → gray (GitHub renders drafts gray; the inert token)", () => {
    expect(
      prGlyphColor(makeWindow({ prNumber: 7, prState: "open", prIsDraft: true, prChecks: "pass" })),
    ).toBe("text-text-secondary");
  });

  it("draft + failing checks → red (fail still wins over draft)", () => {
    expect(
      prGlyphColor(makeWindow({ prNumber: 7, prState: "open", prIsDraft: true, prChecks: "fail" })),
    ).toBe("text-signal-red");
  });

  it("draft + changes requested → red (isFailish covers review too)", () => {
    expect(
      prGlyphColor(
        makeWindow({
          prNumber: 7,
          prState: "open",
          prIsDraft: true,
          prChecks: "pass",
          prReview: "changes_requested",
        }),
      ),
    ).toBe("text-signal-red");
  });

  it("draft + checks pending → gray (draft outranks the pending-yellow branch)", () => {
    expect(
      prGlyphColor(
        makeWindow({ prNumber: 7, prState: "open", prIsDraft: true, prChecks: "pending" }),
      ),
    ).toBe("text-text-secondary");
  });

  it("merged + draft → purple (unreachable in practice; pins the open-gate)", () => {
    expect(prGlyphColor(makeWindow({ prNumber: 7, prState: "merged", prIsDraft: true }))).toBe(
      "text-signal-purple",
    );
  });

  it.each([
    { label: "plain", fields: {} },
    { label: "passing checks", fields: { prChecks: "pass" } },
    { label: "failing checks", fields: { prChecks: "fail" } },
    { label: "changes requested", fields: { prReview: "changes_requested" } },
    { label: "draft", fields: { prIsDraft: true } },
  ] as const)("closed + $label stays red", ({ fields }) => {
    const color = prGlyphColor(makeWindow({ prNumber: 7, prState: "closed", ...fields }));
    expect(color).toBe("text-signal-red");
    expect(color).toBe(PR_STATE_COLORS.closed);
  });
});

describe("otherOpenPrSummary", () => {
  it("returns { count: 0, failing: false } when prs is absent or has one entry", () => {
    expect(otherOpenPrSummary(makeWindow({}))).toEqual({ count: 0, failing: false });
    expect(
      otherOpenPrSummary(
        makeWindow({
          prUrl: "https://github.com/o/r/pull/1",
          prs: [{ url: "https://github.com/o/r/pull/1", number: 1, state: "open", checks: "fail" }],
        }),
      ),
    ).toEqual({ count: 0, failing: false });
  });

  it("counts only non-primary open PRs and flags failing when checks=fail or review=changes_requested", () => {
    expect(
      otherOpenPrSummary(
        makeWindow({
          prUrl: "https://github.com/o/r/pull/1340",
          prs: [
            { url: "https://github.com/o/r/pull/1340", number: 1340, state: "open", checks: "pass" },
            { url: "https://github.com/o/f/pull/512", number: 512, repo: "fab-kit", state: "open", checks: "pass" },
            { url: "https://github.com/o/r/pull/1331", number: 1331, state: "merged", checks: "fail" },
            { url: "https://github.com/o/r/pull/1336", number: 1336, state: "closed", checks: "fail" },
          ],
        }),
      ),
    ).toEqual({ count: 1, failing: false });

    expect(
      otherOpenPrSummary(
        makeWindow({
          prUrl: "https://github.com/o/r/pull/1340",
          prs: [
            { url: "https://github.com/o/r/pull/1340", number: 1340, state: "open", checks: "pass" },
            { url: "https://github.com/o/r/pull/1338", number: 1338, state: "open", checks: "fail" },
          ],
        }),
      ),
    ).toEqual({ count: 1, failing: true });

    expect(
      otherOpenPrSummary(
        makeWindow({
          prs: [
            { url: "https://github.com/o/r/pull/1340", number: 1340, state: "open", checks: "pass" },
            { url: "https://github.com/o/r/pull/1338", number: 1338, state: "open", review: "changes_requested" },
          ],
        }),
      ),
    ).toEqual({ count: 1, failing: true });
  });
});

describe("otherOpenPrSummary", () => {
  it("returns { count: 0, failing: false } when prs is absent or has one entry", () => {
    expect(otherOpenPrSummary(makeWindow({}))).toEqual({ count: 0, failing: false });
    expect(
      otherOpenPrSummary(
        makeWindow({
          prUrl: "https://github.com/o/r/pull/1",
          prs: [{ url: "https://github.com/o/r/pull/1", number: 1, state: "open", checks: "fail" }],
        }),
      ),
    ).toEqual({ count: 0, failing: false });
  });

  it("counts only non-primary open PRs and flags failing when checks=fail or review=changes_requested", () => {
    expect(
      otherOpenPrSummary(
        makeWindow({
          prUrl: "https://github.com/o/r/pull/1340",
          prs: [
            { url: "https://github.com/o/r/pull/1340", number: 1340, state: "open", checks: "pass" },
            { url: "https://github.com/o/f/pull/512", number: 512, repo: "fab-kit", state: "open", checks: "pass" },
            { url: "https://github.com/o/r/pull/1331", number: 1331, state: "merged", checks: "fail" },
            { url: "https://github.com/o/r/pull/1336", number: 1336, state: "closed", checks: "fail" },
          ],
        }),
      ),
    ).toEqual({ count: 1, failing: false });

    expect(
      otherOpenPrSummary(
        makeWindow({
          prUrl: "https://github.com/o/r/pull/1340",
          prs: [
            { url: "https://github.com/o/r/pull/1340", number: 1340, state: "open", checks: "pass" },
            { url: "https://github.com/o/r/pull/1338", number: 1338, state: "open", checks: "fail" },
          ],
        }),
      ),
    ).toEqual({ count: 1, failing: true });

    expect(
      otherOpenPrSummary(
        makeWindow({
          prs: [
            { url: "https://github.com/o/r/pull/1340", number: 1340, state: "open", checks: "pass" },
            { url: "https://github.com/o/r/pull/1338", number: 1338, state: "open", review: "changes_requested" },
          ],
        }),
      ),
    ).toEqual({ count: 1, failing: true });
  });
});
