import { describe, it, expect, afterEach } from "vitest";
import { render, screen, cleanup } from "@testing-library/react";
import { TtyHeaderCwd, TtyHeaderTelemetry } from "./tty-header-telemetry";
import { makeWindow } from "@/test-utils/fixtures";

afterEach(() => {
  cleanup();
});

const FULL_AGENT_WIN = makeWindow({
  agentProvider: "pi",
  agentState: "active",
  contextUsage: {
    usedTokens: 86_000,
    capacityTokens: 200_000,
    percent: 43,
    tps: 68,
    model: "google/gemini-2.5-pro",
    effort: "medium",
    observedAt: "2026-12-12T12:00:00Z",
    agentSession: "pi:abc",
  },
  note: "waiting on API review",
});

describe("TtyHeaderTelemetry", () => {
  it("renders full passive Hybrid telemetry for an active agent with tooltips and zero interactive buttons", () => {
    const { container } = render(<TtyHeaderTelemetry win={FULL_AGENT_WIN} tileWidth={860} />);

    const state = screen.getByTestId("tty-hdr-state");
    expect(state.textContent).toBe("active");
    expect(state.className).toContain("text-signal-blue");

    const model = screen.getByTestId("tty-hdr-model");
    expect(model.textContent).toContain("gemini-2.5-pro");
    expect(model.textContent).toContain("medium");
    expect(model.getAttribute("title")).toBe("google/gemini-2.5-pro · medium");

    const ctx = screen.getByTestId("tty-hdr-ctx");
    expect(ctx.textContent).toContain("43%");
    expect(ctx.textContent).toContain("86k/200k");
    expect(ctx.textContent).toContain("68t/s");
    expect(ctx.getAttribute("title")).toContain("86,000 / 200,000 tokens");
    expect(screen.getByTestId("tty-hdr-ctx-bar")).toBeInTheDocument();

    const note = screen.getByTestId("tty-hdr-note");
    expect(note.textContent).toBe("waiting on API review");
    expect(note.getAttribute("title")).toBe("waiting on API review");

    expect(container.querySelectorAll("button").length).toBe(0);
    expect(container.querySelectorAll("[data-no-tile-drag]").length).toBe(0);
  });

  it("applies semantic colors for waiting/idle states and 70%/85% context thresholds", () => {
    const { rerender } = render(
      <TtyHeaderTelemetry
        win={makeWindow({
          agentProvider: "claude",
          agentState: "waiting",
          agentIdleDuration: "2m",
          contextUsage: {
            usedTokens: 148_000,
            capacityTokens: 200_000,
            percent: 74,
            model: "claude-opus-4-6",
            effort: "high",
            observedAt: "2026-12-12T12:00:00Z",
            agentSession: "claude:1",
          },
        })}
        tileWidth={800}
      />,
    );

    expect(screen.getByTestId("tty-hdr-state").textContent).toBe("waiting 2m");
    expect(screen.getByTestId("tty-hdr-state").className).toContain("text-signal-yellow");
    expect(screen.getByTestId("tty-hdr-ctx").innerHTML).toContain("text-signal-yellow");
    expect(screen.getByTestId("tty-hdr-ctx-bar").innerHTML).toContain("bg-signal-yellow");

    rerender(
      <TtyHeaderTelemetry
        win={makeWindow({
          agentProvider: "codex",
          agentState: "idle",
          agentIdleDuration: "8m",
          contextUsage: {
            usedTokens: 241_000,
            capacityTokens: 272_000,
            percent: 89,
            model: "gpt-5.3-codex",
            observedAt: "2026-12-12T12:00:00Z",
            agentSession: "codex:1",
          },
        })}
        tileWidth={800}
      />,
    );

    expect(screen.getByTestId("tty-hdr-state").textContent).toBe("idle 8m");
    expect(screen.getByTestId("tty-hdr-state").className).toContain("text-text-secondary");
    expect(screen.getByTestId("tty-hdr-ctx").innerHTML).toContain("text-signal-red");
    expect(screen.getByTestId("tty-hdr-ctx-bar").innerHTML).toContain("bg-signal-red");
  });

  it("renders shell output state and omits model/context for plain shells", () => {
    render(
      <TtyHeaderTelemetry
        win={makeWindow({
          activity: "active",
          paneCommand: "zsh",
        })}
        tileWidth={800}
      />,
    );

    const state = screen.getByTestId("tty-hdr-state");
    expect(state.textContent).toBe("zsh · flowing");
    expect(state.className).toContain("text-text-secondary");
    expect(screen.queryByTestId("tty-hdr-model")).toBeNull();
    expect(screen.queryByTestId("tty-hdr-ctx")).toBeNull();
    expect(screen.queryByTestId("tty-hdr-panes")).toBeNull();
    expect(screen.queryByTestId("tty-hdr-cwd-deleted")).toBeNull();
    expect(screen.queryByTestId("tty-hdr-note")).toBeNull();
  });

  it("renders conditional multi-pane ordinal, skips whitespace notes, and delegates deleted-cwd to TtyHeaderCwd", () => {
    render(
      <TtyHeaderTelemetry
        win={makeWindow({
          paneCommand: "zsh",
          note: "   ",
          panes: [
            { paneId: "%1", paneIndex: 0, cwd: "/repo", command: "zsh", isActive: false },
            { paneId: "%2", paneIndex: 1, cwd: "/gone", command: "zsh", isActive: true, cwdMissing: true },
            { paneId: "%3", paneIndex: 2, cwd: "/repo", command: "zsh", isActive: false },
          ],
        })}
        tileWidth={800}
      />,
    );

    expect(screen.getByTestId("tty-hdr-panes").textContent).toBe("2/3");
    expect(screen.queryByTestId("tty-hdr-cwd-deleted")).toBeNull();
    expect(screen.queryByTestId("tty-hdr-note")).toBeNull();
  });

  it("keeps tokensText visible below 490px when capacityTokens/percent is absent", () => {
    render(
      <TtyHeaderTelemetry
        win={makeWindow({
          agentProvider: "pi",
          agentState: "active",
          contextUsage: {
            usedTokens: 45_000,
            observedAt: "2026-12-12T12:00:00Z",
            agentSession: "pi:nocap",
          },
        })}
        tileWidth={340}
      />,
    );

    expect(screen.getByTestId("tty-hdr-ctx")).toBeInTheDocument();
    expect(screen.queryByTestId("tty-hdr-ctx-bar")).toBeNull();
    expect(screen.getByTestId("tty-hdr-ctx-tokens").textContent).toBe("45k tok");
  });

  it("folds lower-priority segments strictly by width and treats tileWidth <= 0 as unconstrained", () => {
    const { rerender } = render(<TtyHeaderTelemetry win={FULL_AGENT_WIN} tileWidth={0} />);
    expect(screen.getByTestId("tty-hdr-note")).toBeInTheDocument();
    expect(screen.getByTestId("tty-hdr-ctx-tps")).toBeInTheDocument();
    expect(screen.getByTestId("tty-hdr-ctx-bar")).toBeInTheDocument();
    expect(screen.getByTestId("tty-hdr-ctx-tokens")).toBeInTheDocument();
    expect(screen.getByTestId("tty-hdr-model").textContent).toContain("medium");

    // 800px (< 840): drops note, keeps tokens/bar/tps
    rerender(<TtyHeaderTelemetry win={FULL_AGENT_WIN} tileWidth={800} />);
    expect(screen.queryByTestId("tty-hdr-note")).toBeNull();
    expect(screen.getByTestId("tty-hdr-ctx-tokens")).toBeInTheDocument();
    expect(screen.getByTestId("tty-hdr-ctx-bar")).toBeInTheDocument();
    expect(screen.getByTestId("tty-hdr-ctx-tps")).toBeInTheDocument();

    // 700px (< 720): drops tokens, keeps mini bar and t/s
    rerender(<TtyHeaderTelemetry win={FULL_AGENT_WIN} tileWidth={700} />);
    expect(screen.queryByTestId("tty-hdr-ctx-tokens")).toBeNull();
    expect(screen.getByTestId("tty-hdr-ctx-bar")).toBeInTheDocument();
    expect(screen.getByTestId("tty-hdr-ctx-tps")).toBeInTheDocument();

    // 600px (< 660, 50/50 desktop split): drops mini bar and tokens so model + effort + % + t/s stay readable
    rerender(<TtyHeaderTelemetry win={FULL_AGENT_WIN} tileWidth={600} />);
    expect(screen.queryByTestId("tty-hdr-ctx-bar")).toBeNull();
    expect(screen.queryByTestId("tty-hdr-ctx-tokens")).toBeNull();
    expect(screen.getByTestId("tty-hdr-ctx-tps")).toBeInTheDocument();
    expect(screen.getByTestId("tty-hdr-ctx").textContent).toContain("43%");
    expect(screen.getByTestId("tty-hdr-model").textContent).toContain("gemini-2.5-pro");
    expect(screen.getByTestId("tty-hdr-model").textContent).toContain("medium");

    // 500px (< 540): drops t/s, keeps % and effort
    rerender(<TtyHeaderTelemetry win={FULL_AGENT_WIN} tileWidth={500} />);
    expect(screen.queryByTestId("tty-hdr-ctx-tps")).toBeNull();
    expect(screen.getByTestId("tty-hdr-ctx").textContent).toContain("43%");
    expect(screen.getByTestId("tty-hdr-model").textContent).toContain("medium");

    // 400px (< 480): drops effort, keeps short model
    rerender(<TtyHeaderTelemetry win={FULL_AGENT_WIN} tileWidth={400} />);
    expect(screen.getByTestId("tty-hdr-model").textContent).toContain("gemini-2.5-pro");
    expect(screen.getByTestId("tty-hdr-model").textContent).not.toContain("medium");

    // 320px (< 360): drops model, keeps state and ctx%
    rerender(<TtyHeaderTelemetry win={FULL_AGENT_WIN} tileWidth={320} />);
    expect(screen.queryByTestId("tty-hdr-model")).toBeNull();
    expect(screen.getByTestId("tty-hdr-state").textContent).toBe("active");
    expect(screen.getByTestId("tty-hdr-ctx").textContent).toContain("43%");
  });
});

describe("TtyHeaderCwd", () => {
  const CWD_WIN = makeWindow({
    worktreePath: "/home/sahil/code/sahil87/hexokit",
    panes: [
      {
        paneId: "%1",
        paneIndex: 0,
        cwd: "/home/sahil/code/sahil87/hexokit.worktrees/jade-mammoth",
        command: "node",
        isActive: true,
      },
    ],
  });

  it("renders passive basename-first abbreviated path with folder SVG and full-path tooltip", () => {
    const { container } = render(<TtyHeaderCwd win={CWD_WIN} tileWidth={860} />);

    const cwd = screen.getByTestId("tty-hdr-cwd");
    expect(cwd.getAttribute("title")).toBe("/home/sahil/code/sahil87/hexokit.worktrees/jade-mammoth");
    expect(cwd.className).toContain("min-w-0");
    expect(cwd.className).toContain("overflow-hidden");
    expect(cwd.className).toContain("max-w-[240px]");
    expect(cwd.querySelector("svg")).not.toBeNull();

    const parent = screen.getByTestId("tty-hdr-cwd-parent");
    expect(parent.getAttribute("dir")).toBe("rtl");
    expect(parent.textContent).toBe("~/code/sahil87/hexokit.worktrees/");
    expect(screen.getByTestId("tty-hdr-cwd-base").textContent).toBe("jade-mammoth");
    expect(screen.queryByTestId("tty-hdr-cwd-deleted")).toBeNull();

    expect(container.querySelectorAll("button").length).toBe(0);
    expect(container.querySelectorAll("[data-no-tile-drag]").length).toBe(0);
  });

  it("omits parent span for single-segment/root paths and renders nothing when path is empty", () => {
    const { rerender } = render(
      <TtyHeaderCwd
        win={makeWindow({
          worktreePath: "/home/sahil",
          panes: [{ paneId: "%1", paneIndex: 0, cwd: "/home/sahil", command: "zsh", isActive: true }],
        })}
        tileWidth={800}
      />,
    );
    expect(screen.queryByTestId("tty-hdr-cwd-parent")).toBeNull();
    expect(screen.getByTestId("tty-hdr-cwd-base").textContent).toBe("~");

    rerender(<TtyHeaderCwd win={makeWindow({ worktreePath: "", panes: [] })} tileWidth={800} />);
    expect(screen.queryByTestId("tty-hdr-cwd")).toBeNull();
  });

  it("folds normal cwd below 780px and treats tileWidth <= 0 as unconstrained", () => {
    const { rerender } = render(<TtyHeaderCwd win={CWD_WIN} tileWidth={0} />);
    expect(screen.getByTestId("tty-hdr-cwd")).toBeInTheDocument();

    rerender(<TtyHeaderCwd win={CWD_WIN} tileWidth={780} />);
    expect(screen.getByTestId("tty-hdr-cwd")).toBeInTheDocument();

    rerender(<TtyHeaderCwd win={CWD_WIN} tileWidth={779} />);
    expect(screen.queryByTestId("tty-hdr-cwd")).toBeNull();
  });

  it("renders deleted worktree in signal-red and exempts it from the < 680px fold", () => {
    const deletedWin = makeWindow({
      worktreePath: "/tmp/gone",
      panes: [
        { paneId: "%1", paneIndex: 0, cwd: "/home/sahil/code/gone", command: "zsh", isActive: true, cwdMissing: true },
      ],
    });
    const { rerender } = render(<TtyHeaderCwd win={deletedWin} tileWidth={420} />);

    const cwd = screen.getByTestId("tty-hdr-cwd");
    expect(cwd.getAttribute("title")).toBe("/home/sahil/code/gone (no longer exists)");
    expect(screen.getByTestId("tty-hdr-cwd-parent").className).toContain("text-signal-red");
    expect(screen.getByTestId("tty-hdr-cwd-base").className).toContain("text-signal-red");
    expect(screen.getByTestId("tty-hdr-cwd-deleted").textContent).toBe("deleted");

    // Deleted state with empty path still renders warning cleanly without throwing.
    rerender(
      <TtyHeaderCwd
        win={makeWindow({
          worktreePath: "",
          panes: [{ paneId: "%1", paneIndex: 0, cwd: "", command: "zsh", isActive: true, cwdMissing: true }],
        })}
        tileWidth={420}
      />,
    );
    expect(screen.getByTestId("tty-hdr-cwd").getAttribute("title")).toBe(
      "Working directory no longer exists",
    );
    expect(screen.getByTestId("tty-hdr-cwd-deleted").textContent).toBe("deleted");
  });
});
