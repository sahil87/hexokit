import { describe, it, expect, afterEach } from "vitest";
import { render, screen, cleanup, act } from "@testing-library/react";
import { StatusDot, dotLabel } from "./status-dot";
import { statusDotState } from "./pr-status-model";
import { markWindowRead, resetUnreadStoreForTests } from "@/lib/tab-unread";
import { makeWindow } from "@/test-utils/fixtures";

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

    rerender(<StatusDot win={makeWindow({ activity: "active", paneCommand: "cargo" })} />);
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

describe("StatusDot — additive watched underbar", () => {
  const watchedWin = (overrides = {}) =>
    makeWindow({ agentProvider: "claude", agentState: "idle", ...overrides });

  it("renders the bar only when `watched` is passed; without it the DOM is byte-identical", () => {
    const win = watchedWin();
    const plain = render(<StatusDot win={win} />);
    expect(screen.queryByTestId("status-dot-watched-bar")).toBeNull();
    const plainHtml = plain.container.innerHTML;
    cleanup();
    const watched = render(<StatusDot win={win} watched={{ stale: false }} />);
    const bar = screen.getByTestId("status-dot-watched-bar");
    expect(bar.getAttribute("aria-hidden")).toBe("true");
    expect(bar.getAttribute("role")).toBeNull();
    expect(bar.getAttribute("title")).toBeNull();
    expect(bar.getAttribute("tabindex")).toBeNull();
    const dotInWatched = watched.container.querySelector("[role='img']")!;
    cleanup();
    const plainAgain = render(<StatusDot win={win} />);
    expect(plainAgain.container.innerHTML).toBe(plainHtml);
    const dotPlain = plainAgain.container.querySelector("[role='img']")!;
    expect(dotInWatched.className).toBe(dotPlain.className);
  });

  it("paints the bar neutral — text-text-secondary, never accent-green or signal-blue", () => {
    render(<StatusDot win={watchedWin()} watched={{ stale: false }} />);
    const bar = screen.getByTestId("status-dot-watched-bar");
    expect(bar.className).toContain("text-text-secondary");
    expect(bar.className).toContain("rk-watched-underbar");
    expect(bar.className).not.toContain("text-accent-green");
    expect(bar.className).not.toContain("text-signal-blue");
  });

  it("stale adds the dashed class + opacity-50 + data-stale; non-stale has none", () => {
    const { rerender } = render(<StatusDot win={watchedWin()} watched={{ stale: true }} />);
    const bar = screen.getByTestId("status-dot-watched-bar");
    expect(bar.className).toContain("rk-watched-underbar-stale");
    expect(bar.className).toContain("opacity-50");
    expect(bar.getAttribute("data-stale")).toBe("true");
    rerender(<StatusDot win={watchedWin()} watched={{ stale: false }} />);
    const fresh = screen.getByTestId("status-dot-watched-bar");
    expect(fresh.className).not.toContain("rk-watched-underbar-stale");
    expect(fresh.className).not.toContain("opacity-50");
    expect(fresh.getAttribute("data-stale")).toBeNull();
  });

  it("composes with the waiting halo — both classes present, bar at -bottom-[4px]", () => {
    render(
      <StatusDot
        win={watchedWin({ agentState: "waiting", agentIdleDuration: "3m" })}
        watched={{ stale: false }}
      />,
    );
    const dot = screen.getByLabelText("claude — waiting 3m — watched");
    expect(dot.className).toContain("rk-waiting-halo");
    const bar = screen.getByTestId("status-dot-watched-bar");
    expect(bar.className).toContain("-bottom-[4px]");
  });

  it("dotLabel appends the watched clause LAST, after the status word; stale reads '(operator stale)'", () => {
    const win = watchedWin();
    expect(dotLabel(win, statusDotState(win), { stale: false })).toBe("claude — idle — watched");
    expect(dotLabel(win, statusDotState(win), { stale: true })).toBe(
      "claude — idle — watched (operator stale)",
    );
    const waitingWin = watchedWin({ agentState: "waiting", agentIdleDuration: "3m" });
    expect(dotLabel(waitingWin, statusDotState(waitingWin), { stale: false })).toBe(
      "claude — waiting 3m — watched",
    );
  });
});
