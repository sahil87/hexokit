import { describe, it, expect, afterEach } from "vitest";
import { render, screen, cleanup, act } from "@testing-library/react";
import { StatusDot, dotLabel } from "./status-dot";
import { CLI_DISPLAY_NAME, resolveWindowCliDisplayName } from "./cli-icons";
import { statusDotState } from "./pr-status-model";
import { markWindowRead, resetUnreadStoreForTests } from "@/lib/tab-unread";
import { STATUS_BADGE_STYLE_KEY, writeStatusBadgeStyle } from "@/lib/status-badge-style";
import { makeWindow, makeWindowWithPanes } from "@/test-utils/fixtures";

afterEach(() => {
  cleanup();
  resetUnreadStoreForTests();
  localStorage.removeItem(STATUS_BADGE_STYLE_KEY);
});

describe("StatusDot — Lobe CLI icons & 4×4 circular LED dot-matrix Execution badges", () => {
  it("renders [Idle] (full-contrast icon only, no matrix badge) when an agent is idle and read", () => {
    render(<StatusDot win={makeWindow({ agentProvider: "claude", agentState: "idle" })} />);
    const dot = screen.getByLabelText("claude — idle");
    expect(dot).toBeInTheDocument();
    expect(dot).toHaveAttribute("data-execution", "idle");
    const icon = screen.getByTestId("status-cli-icon");
    expect(icon.getAttribute("data-cli")).toBe("claude");
    expect(icon.getAttribute("class")).not.toContain("opacity-45");
    expect(screen.queryByTestId("status-matrix")).toBeNull();
  });

  it("renders [Unknown] with a dimmed agent icon and no matrix badge when agentState is absent", () => {
    render(<StatusDot win={makeWindow({ agentProvider: "codex" })} />);
    const dot = screen.getByLabelText("codex — unknown");
    expect(dot).toBeInTheDocument();
    expect(dot).toHaveAttribute("data-execution", "unknown");
    const icon = screen.getByTestId("status-cli-icon");
    expect(icon.getAttribute("data-cli")).toBe("codex");
    expect(icon.getAttribute("class")).toContain("opacity-45");
    expect(screen.queryByTestId("status-matrix")).toBeNull();
  });

  it("renders [Working] with a 9-polygon blue H1 mini HexoKit cube running clockwise chase", () => {
    render(<StatusDot win={makeWindow({ agentProvider: "pi", agentState: "active" })} />);
    const dot = screen.getByLabelText("pi — working");
    expect(dot).toBeInTheDocument();
    const icon = screen.getByTestId("status-cli-icon");
    expect(icon.getAttribute("data-cli")).toBe("pi");
    expect(icon.getAttribute("class")).toContain("rk-cli-badge-cutout");
    const badge = screen.getByTestId("status-matrix");
    expect(badge.getAttribute("data-execution")).toBe("working");
    expect(badge.className).toContain("text-signal-blue");
    expect(badge.className).not.toContain("bg-[");
    expect(badge.querySelectorAll("polygon")).toHaveLength(9);
    expect(badge.querySelectorAll("polygon.rk-hex-work")).toHaveLength(6);
    expect(dot.className).not.toContain("rk-waiting-halo");
  });

  it("renders [Waiting] with a yellow H1 pulsing 9-polygon mini HexoKit cube and NO .rk-waiting-halo", () => {
    render(
      <StatusDot
        win={makeWindow({ agentProvider: "codex", agentState: "waiting", agentIdleDuration: "3m" })}
      />,
    );
    const dot = screen.getByLabelText("codex — waiting 3m");
    expect(dot.className).not.toContain("rk-waiting-halo");
    expect(screen.getByTestId("status-cli-icon").getAttribute("data-cli")).toBe("codex");
    const badge = screen.getByTestId("status-matrix");
    expect(badge.getAttribute("data-execution")).toBe("waiting");
    expect(badge.className).toContain("text-signal-yellow");
    expect(badge.querySelectorAll("polygon.rk-hex-wait")).toHaveLength(9);
  });

  it("renders [Failed] with a red H1 static 9-polygon mini HexoKit cube with a cutout × mask", () => {
    render(
      <StatusDot
        win={makeWindow({ agentProvider: "codex", agentFailed: true })}
        unread={true}
      />,
    );
    const dot = screen.getByLabelText("codex — failed, unread");
    expect(dot).toBeInTheDocument();
    const badge = screen.getByTestId("status-matrix");
    expect(badge.getAttribute("data-execution")).toBe("failed");
    expect(badge.className).toContain("text-signal-red");
    expect(badge.querySelectorAll("polygon")).toHaveLength(9);
    expect(badge.querySelector("mask path")).not.toBeNull();
  });

  it("switches live between Hexagon (H1 default), 4×4 matrix (V1), and 3×3 matrix (V4)", () => {
    render(<StatusDot win={makeWindow({ agentProvider: "claude", agentState: "active" })} />);
    expect(screen.getByTestId("status-matrix")).toHaveAttribute("data-badge-style", "hex");
    expect(screen.getByTestId("status-matrix").querySelectorAll("polygon.rk-hex-work")).toHaveLength(6);

    act(() => writeStatusBadgeStyle("matrix4"));
    expect(screen.getByTestId("status-matrix")).toHaveAttribute("data-badge-style", "matrix4");
    expect(screen.getByTestId("status-matrix").querySelectorAll("circle.rk-hex-work")).toHaveLength(12);

    act(() => writeStatusBadgeStyle("matrix3"));
    expect(screen.getByTestId("status-matrix")).toHaveAttribute("data-badge-style", "matrix3");
    expect(screen.getByTestId("status-matrix").querySelectorAll("circle.rk-hex-work")).toHaveLength(8);
    expect(screen.getByTestId("status-matrix").querySelectorAll("circle")).toHaveLength(9);
  });

  it("does not render a green pip on the icon for [Unread] — unread is reflected in aria-label only (row owns the green rail)", () => {
    render(
      <StatusDot
        win={makeWindow({ agentProvider: "gemini", agentState: "idle" })}
        unread={true}
      />,
    );
    const dot = screen.getByLabelText("gemini — idle, unread");
    expect(dot).toBeInTheDocument();
    expect(screen.getByTestId("status-cli-icon").getAttribute("data-cli")).toBe("gemini");
    expect(screen.queryByTestId("status-matrix")).toBeNull();
  });

  it("automatically transitions [Working] → [Idle, unread] when an unselected tab finishes, and clears unread when read", () => {
    const { rerender } = render(
      <StatusDot
        server="srv"
        isSelected={false}
        win={makeWindow({ windowId: "@7", agentProvider: "claude", agentState: "active" })}
      />,
    );
    expect(screen.getByTestId("status-matrix").getAttribute("data-execution")).toBe("working");

    rerender(
      <StatusDot
        server="srv"
        isSelected={false}
        win={makeWindow({ windowId: "@7", agentProvider: "claude", agentState: "idle" })}
      />,
    );
    expect(screen.getByLabelText("claude — idle, unread")).toBeInTheDocument();
    expect(screen.queryByTestId("status-matrix")).toBeNull();

    act(() => {
      markWindowRead("srv", "@7");
    });
    expect(screen.getByLabelText("claude — idle")).toBeInTheDocument();
    expect(screen.queryByTestId("status-matrix")).toBeNull();
  });

  it("goes straight from [Working] to [Idle] when the tab is already selected/viewed", () => {
    const { rerender } = render(
      <StatusDot
        server="srv"
        isSelected={true}
        win={makeWindow({ windowId: "@8", agentProvider: "pi", agentState: "active" })}
      />,
    );
    expect(screen.getByTestId("status-matrix").getAttribute("data-execution")).toBe("working");

    rerender(
      <StatusDot
        server="srv"
        isSelected={true}
        win={makeWindow({ windowId: "@8", agentProvider: "pi", agentState: "idle" })}
      />,
    );
    expect(screen.getByLabelText("pi — idle")).toBeInTheDocument();
    expect(screen.queryByTestId("status-matrix")).toBeNull();
  });

  it("does not mutate unread state when isSelected is undefined (StatusBar / StatusPanel / SurfaceLayout mounts)", () => {
    const { rerender } = render(
      <StatusDot
        win={makeWindow({ windowId: "@9", agentProvider: "claude", agentState: "active" })}
      />,
    );
    expect(screen.getByTestId("status-matrix").getAttribute("data-execution")).toBe("working");

    rerender(
      <StatusDot
        win={makeWindow({ windowId: "@9", agentProvider: "claude", agentState: "idle" })}
      />,
    );
    expect(screen.getByLabelText("claude — idle")).toBeInTheDocument();
    expect(screen.queryByTestId("status-matrix")).toBeNull();
  });

  it("renders the terminal (>_) icon for plain shell windows", () => {
    const { rerender } = render(
      <StatusDot win={makeWindow({ activity: "idle", paneCommand: "zsh" })} />,
    );
    expect(screen.getByLabelText("terminal — idle")).toBeInTheDocument();
    expect(screen.getByTestId("status-cli-icon").getAttribute("data-cli")).toBe("terminal");
    expect(screen.queryByTestId("status-matrix")).toBeNull();

    rerender(
      <StatusDot
        win={makeWindow({
          activity: "active",
          paneCommand: "cargo",
          panes: [{ ...makeWindowWithPanes().panes![0]!, commandRunning: true }],
        })}
      />,
    );
    expect(screen.getByLabelText("terminal — working")).toBeInTheDocument();
    expect(screen.getByTestId("status-matrix").getAttribute("data-execution")).toBe("working");
  });

  it("retires failed red-center / bullseye and fab stage hues from the dot", () => {
    render(
      <StatusDot
        win={makeWindow({
          fabChange: "260615-x",
          fabStage: "review",
          fabDisplayState: "failed",
          prNumber: 386,
          prState: "open",
          prChecks: "fail",
        })}
      />,
    );
    const dot = screen.getByLabelText("terminal — idle");
    expect(dot.className).not.toContain("w-[9px]");
    expect(dot.querySelector(".bg-signal-red")).toBeNull();
    expect(screen.queryByTestId("status-matrix")).toBeNull();
  });
});

describe("dotLabel — <cli> — <execution>[, unread] composition", () => {
  it("composes '<cli> — <execution>' with no native title", () => {
    render(<StatusDot win={makeWindow({ agentProvider: "claude", agentState: "idle" })} />);
    const dot = screen.getByLabelText("claude — idle");
    expect(dot.getAttribute("aria-label")).toBe("claude — idle");
    expect(dot.getAttribute("role")).toBe("img");
    expect(dot.getAttribute("title")).toBeNull();
  });

  it("includes waiting duration only for rest states and preserves unread alongside every execution state", () => {
    const waitingWin = makeWindow({
      agentProvider: "claude",
      agentState: "waiting",
      agentIdleDuration: "3m",
    });
    expect(dotLabel(waitingWin, statusDotState(waitingWin))).toBe("claude — waiting 3m");
    expect(dotLabel(waitingWin, statusDotState(waitingWin, { unread: true }))).toBe(
      "claude — waiting 3m, unread",
    );

    const activeWin = makeWindow({
      agentProvider: "claude",
      agentState: "active",
      agentIdleDuration: "12m",
    });
    expect(dotLabel(activeWin, statusDotState(activeWin))).toBe("claude — working");
    expect(dotLabel(activeWin, statusDotState(activeWin, { unread: true }))).toBe(
      "claude — working, unread",
    );
  });
});

describe("resolveWindowCliDisplayName — Proper Case CLI labels", () => {
  it("maps known CLIs and aliases to Proper Case display names", () => {
    expect(resolveWindowCliDisplayName(makeWindow({ agentProvider: "claude" }))).toBe("Claude");
    expect(resolveWindowCliDisplayName(makeWindow({ agentProvider: "pi" }))).toBe("Pi");
    expect(resolveWindowCliDisplayName(makeWindow({ agentProvider: "codex" }))).toBe("Codex");
    expect(resolveWindowCliDisplayName(makeWindow({ agentProvider: "opencode" }))).toBe("OpenCode");
    expect(resolveWindowCliDisplayName(makeWindow({ agentProvider: "kilo" }))).toBe("Kilo Code");
    expect(resolveWindowCliDisplayName(makeWindow({ paneCommand: "claude-code" }))).toBe("Claude");
    expect(CLI_DISPLAY_NAME.terminal).toBe("Terminal");
  });

  it("title-cases custom gig-defined providers and falls back to Agent when unnamed", () => {
    expect(resolveWindowCliDisplayName(makeWindow({ agentProvider: "aider" }))).toBe("Aider");
    expect(
      resolveWindowCliDisplayName(makeWindow({ agentProvider: "/usr/local/bin/my-agent" })),
    ).toBe("My-agent");
    expect(resolveWindowCliDisplayName(makeWindow({ agentState: "active" }))).toBe("Agent");
  });

  it("returns Terminal for plain shell windows", () => {
    expect(resolveWindowCliDisplayName(makeWindow({ paneCommand: "zsh" }))).toBe("Terminal");
  });
});

describe("result-based attention", () => {
  it("keeps a cancelled turn read and still marks the next completed turn unread", () => {
    const dot = (state: string, interrupted = false) => (
      <StatusDot
        win={makeWindow({
          windowId: "@24",
          agentProvider: "gemini",
          agentState: state,
          panes: [{
            ...makeWindowWithPanes().panes![0]!,
            agentProvider: "gemini",
            agentSessionRef: "session",
            agentInterrupted: interrupted,
          }],
        })}
        isSelected={false}
      />
    );
    const { rerender } = render(dot("active"));
    rerender(dot("idle", true));
    expect(screen.getByLabelText("gemini — idle")).toBeInTheDocument();
    rerender(dot("active"));
    rerender(dot("idle"));
    expect(screen.getByLabelText("gemini — idle, unread")).toBeInTheDocument();
  });

  function turn(state: string, result?: string) {
    return makeWindow({
      windowId: "@23",
      agentProvider: "codex",
      agentState: state,
      panes: [
        {
          ...makeWindowWithPanes().panes![0]!,
          agentProvider: "codex",
          agentSessionRef: "thread",
          agentResultId: result,
        },
      ],
    });
  }

  it("keeps unread through new work and cancellation, and clears it on viewing", () => {
    const dot = (state: string, result?: string, selected = false) => (
      <StatusDot win={turn(state, result)} isSelected={selected} />
    );
    const { rerender } = render(dot("idle", "previous"));
    expect(screen.getByLabelText("codex — idle")).toBeInTheDocument();
    rerender(dot("active", "previous"));
    rerender(dot("idle", "previous"));
    expect(screen.getByLabelText("codex — idle")).toBeInTheDocument();
    // A complete response arrived between polls.
    rerender(dot("idle", "next"));
    expect(screen.getByLabelText("codex — idle, unread")).toBeInTheDocument();
    // New work keeps unread alongside working!
    rerender(dot("active", "next"));
    expect(screen.getByLabelText("codex — working, unread")).toBeInTheDocument();
    expect(screen.getByTestId("status-matrix")).toHaveAttribute("data-execution", "working");
    rerender(dot("idle", "next"));
    expect(screen.getByLabelText("codex — idle, unread")).toBeInTheDocument();
    rerender(dot("idle", "next", true));
    expect(screen.getByLabelText("codex — idle")).toBeInTheDocument();
  });

  it("distinguishes runtime failure and missing execution evidence", () => {
    const { rerender } = render(<StatusDot win={{ ...turn(""), agentFailed: true }} />);
    expect(screen.getByLabelText("codex — failed")).toBeInTheDocument();
    expect(screen.getByTestId("status-matrix")).toHaveAttribute("data-execution", "failed");
    rerender(<StatusDot win={turn("")} />);
    expect(screen.getByLabelText("codex — unknown")).toBeInTheDocument();
    expect(screen.queryByTestId("status-matrix")).toBeNull();
  });
});
