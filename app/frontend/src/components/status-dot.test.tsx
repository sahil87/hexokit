import { describe, it, expect, afterEach } from "vitest";
import { render, screen, cleanup, act } from "@testing-library/react";
import { StatusDot, dotLabel } from "./status-dot";
import { CLI_DISPLAY_NAME, resolveWindowCliDisplayName } from "./cli-icons";
import { statusDotState } from "./pr-status-model";
import { markWindowRead, resetUnreadStoreForTests } from "@/lib/tab-unread";
import { makeWindow, makeWindowWithPanes } from "@/test-utils/fixtures";

afterEach(() => {
  cleanup();
  resetUnreadStoreForTests();
});

describe("StatusDot — Lobe CLI icons & 4-state bottom-right presence pip", () => {
  it("renders [None] (icon only, no pip) when an agent or terminal is idle and read", () => {
    render(<StatusDot win={makeWindow({ agentProvider: "claude", agentState: "idle" })} />);
    const dot = screen.getByLabelText("claude — idle");
    expect(dot).toBeInTheDocument();
    const icon = screen.getByTestId("status-cli-icon");
    expect(icon.getAttribute("data-cli")).toBe("claude");
    expect(screen.queryByTestId("status-pip")).toBeNull();
  });

  it("renders [Working] with a solid blue bottom-right pip when the agent is active", () => {
    render(<StatusDot win={makeWindow({ agentProvider: "pi", agentState: "active" })} />);
    const dot = screen.getByLabelText("pi — working");
    expect(dot).toBeInTheDocument();
    expect(screen.getByTestId("status-cli-icon").getAttribute("data-cli")).toBe("pi");
    const pip = screen.getByTestId("status-pip");
    expect(pip.getAttribute("data-status")).toBe("working");
    expect(pip.className).toContain("bg-signal-blue");
    expect(dot.className).not.toContain("rk-waiting-halo");
  });

  it("renders [Waiting] with a yellow bottom-right pip and .rk-waiting-halo when the agent is waiting", () => {
    render(
      <StatusDot
        win={makeWindow({ agentProvider: "codex", agentState: "waiting", agentIdleDuration: "3m" })}
      />,
    );
    const dot = screen.getByLabelText("codex — waiting 3m");
    expect(dot.className).toContain("rk-waiting-halo");
    expect(screen.getByTestId("status-cli-icon").getAttribute("data-cli")).toBe("codex");
    const pip = screen.getByTestId("status-pip");
    expect(pip.getAttribute("data-status")).toBe("waiting");
    expect(pip.className).toContain("bg-signal-yellow");
  });

  it("renders [Unread] with a green bottom-right pip when unread is true", () => {
    render(
      <StatusDot
        win={makeWindow({ agentProvider: "gemini", agentState: "idle" })}
        unread={true}
      />,
    );
    const dot = screen.getByLabelText("gemini — completed (unread)");
    expect(dot).toBeInTheDocument();
    expect(screen.getByTestId("status-cli-icon").getAttribute("data-cli")).toBe("gemini");
    const pip = screen.getByTestId("status-pip");
    expect(pip.getAttribute("data-status")).toBe("unread");
    expect(pip.className).toContain("bg-accent-green");
  });

  it("automatically transitions [Working] → [Unread] when an unselected tab finishes, and clears to [None] when read", () => {
    const { rerender } = render(
      <StatusDot
        server="srv"
        isSelected={false}
        win={makeWindow({ windowId: "@7", agentProvider: "claude", agentState: "active" })}
      />,
    );
    expect(screen.getByTestId("status-pip").getAttribute("data-status")).toBe("working");

    // Agent finishes turn in background -> becomes Unread (green pip).
    rerender(
      <StatusDot
        server="srv"
        isSelected={false}
        win={makeWindow({ windowId: "@7", agentProvider: "claude", agentState: "idle" })}
      />,
    );
    expect(screen.getByLabelText("claude — completed (unread)")).toBeInTheDocument();
    expect(screen.getByTestId("status-pip").getAttribute("data-status")).toBe("unread");
    expect(screen.getByTestId("status-pip").className).toContain("bg-accent-green");

    // User reads/clicks the tab -> clears back to [None] (no pip).
    act(() => {
      markWindowRead("srv", "@7");
    });
    expect(screen.getByLabelText("claude — idle")).toBeInTheDocument();
    expect(screen.queryByTestId("status-pip")).toBeNull();
  });

  it("goes straight from [Working] to [None] when the tab is already selected/viewed", () => {
    const { rerender } = render(
      <StatusDot
        server="srv"
        isSelected={true}
        win={makeWindow({ windowId: "@8", agentProvider: "pi", agentState: "active" })}
      />,
    );
    expect(screen.getByTestId("status-pip").getAttribute("data-status")).toBe("working");

    rerender(
      <StatusDot
        server="srv"
        isSelected={true}
        win={makeWindow({ windowId: "@8", agentProvider: "pi", agentState: "idle" })}
      />,
    );
    expect(screen.getByLabelText("pi — idle")).toBeInTheDocument();
    expect(screen.queryByTestId("status-pip")).toBeNull();
  });

  it("does not mutate unread state when isSelected is undefined (StatusBar / StatusPanel / SurfaceLayout mounts)", () => {
    const { rerender } = render(
      <StatusDot
        win={makeWindow({ windowId: "@9", agentProvider: "claude", agentState: "active" })}
      />,
    );
    expect(screen.getByTestId("status-pip").getAttribute("data-status")).toBe("working");

    rerender(
      <StatusDot
        win={makeWindow({ windowId: "@9", agentProvider: "claude", agentState: "idle" })}
      />,
    );
    expect(screen.getByLabelText("claude — idle")).toBeInTheDocument();
    expect(screen.queryByTestId("status-pip")).toBeNull();
  });

  it("renders the terminal (>_) icon for plain shell windows", () => {
    const { rerender } = render(
      <StatusDot win={makeWindow({ activity: "idle", paneCommand: "zsh" })} />,
    );
    expect(screen.getByLabelText("terminal — idle")).toBeInTheDocument();
    expect(screen.getByTestId("status-cli-icon").getAttribute("data-cli")).toBe("terminal");
    expect(screen.queryByTestId("status-pip")).toBeNull();

    rerender(<StatusDot win={makeWindow({ activity: "active", paneCommand: "cargo",
      panes: [{ ...makeWindowWithPanes().panes![0]!, commandRunning: true }] })} />);
    expect(screen.getByLabelText("terminal — working")).toBeInTheDocument();
    expect(screen.getByTestId("status-pip").getAttribute("data-status")).toBe("working");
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
    expect(screen.queryByTestId("status-pip")).toBeNull();
  });
});

describe("dotLabel — <cli> — <status>[ — watched] composition", () => {
  it("composes '<cli> — <status>' with no native title", () => {
    render(<StatusDot win={makeWindow({ agentProvider: "claude", agentState: "idle" })} />);
    const dot = screen.getByLabelText("claude — idle");
    expect(dot.getAttribute("aria-label")).toBe("claude — idle");
    expect(dot.getAttribute("role")).toBe("img");
    expect(dot.getAttribute("title")).toBeNull();
  });

  it("includes waiting duration only for rest states", () => {
    const waitingWin = makeWindow({
      agentProvider: "claude",
      agentState: "waiting",
      agentIdleDuration: "3m",
    });
    expect(dotLabel(waitingWin, statusDotState(waitingWin))).toBe("claude — waiting 3m");

    const activeWin = makeWindow({
      agentProvider: "claude",
      agentState: "active",
      agentIdleDuration: "12m",
    });
    expect(dotLabel(activeWin, statusDotState(activeWin))).toBe("claude — working");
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
  function turn(state: string, result?: string) {
    return makeWindow({
      windowId: "@23", agentProvider: "codex", agentState: state,
      panes: [{ ...makeWindowWithPanes().panes![0]!, agentProvider: "codex",
        agentSessionRef: "thread", agentResultId: result }],
    });
  }

  it("keeps unread through new work and cancellation, and clears it on viewing", () => {
    const dot = (state: string, result?: string, selected = false) => (
      <StatusDot win={turn(state, result)} isSelected={selected} />
    );
    const { rerender } = render(dot("idle", "previous"));
    expect(screen.queryByTestId("status-pip")).toBeNull();
    rerender(dot("active", "previous"));
    rerender(dot("idle", "previous"));
    expect(screen.queryByTestId("status-pip")).toBeNull();
    // A complete response arrived between polls.
    rerender(dot("idle", "next"));
    expect(screen.getByTestId("status-pip")).toHaveAttribute("data-status", "unread");
    rerender(dot("active", "next"));
    expect(screen.getByTestId("status-pip")).toHaveAttribute("data-status", "working");
    rerender(dot("idle", "next"));
    expect(screen.getByTestId("status-pip")).toHaveAttribute("data-status", "unread");
    rerender(dot("idle", "next", true));
    expect(screen.queryByTestId("status-pip")).toBeNull();
  });

  it("distinguishes runtime failure and missing execution evidence", () => {
    const { rerender } = render(<StatusDot win={{ ...turn(""), agentFailed: true }} />);
    expect(screen.getByLabelText("codex — failed")).toBeInTheDocument();
    expect(screen.getByTestId("status-pip")).toHaveAttribute("data-status", "failed");
    rerender(<StatusDot win={turn("")} />);
    expect(screen.getByLabelText("codex — unknown")).toBeInTheDocument();
  });
});
