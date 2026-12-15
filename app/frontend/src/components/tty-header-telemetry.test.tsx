import { describe, it, expect, afterEach } from "vitest";
import { render, screen, cleanup } from "@testing-library/react";
import { TtyHeaderTelemetry } from "./tty-header-telemetry";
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
  it("renders passive left-side state, model, effort, and note without context usage or interactive buttons", () => {
    const { container } = render(<TtyHeaderTelemetry win={FULL_AGENT_WIN} tileWidth={860} />);

    const state = screen.getByTestId("tty-hdr-state");
    expect(state.textContent).toBe("active");
    expect(state.className).toContain("text-signal-blue");

    const model = screen.getByTestId("tty-hdr-model");
    expect(model.textContent).toContain("gemini-2.5-pro");
    expect(model.textContent).toContain("medium");
    expect(model.getAttribute("title")).toBe("google/gemini-2.5-pro · medium");

    // Context usage lives on the right via TtyUsagePopover, never duplicated left.
    expect(screen.queryByTestId("tty-hdr-ctx")).toBeNull();

    const note = screen.getByTestId("tty-hdr-note");
    expect(note.textContent).toBe("waiting on API review");
    expect(note.getAttribute("title")).toBe("waiting on API review");

    expect(container.querySelectorAll("button").length).toBe(0);
    expect(container.querySelectorAll("[data-no-tile-drag]").length).toBe(0);
  });

  it("applies semantic colors for waiting and idle states", () => {
    const { rerender } = render(
      <TtyHeaderTelemetry
        win={makeWindow({
          agentProvider: "claude",
          agentState: "waiting",
          agentIdleDuration: "2m",
        })}
        tileWidth={800}
      />,
    );

    expect(screen.getByTestId("tty-hdr-state").textContent).toBe("waiting 2m");
    expect(screen.getByTestId("tty-hdr-state").className).toContain("text-signal-yellow");

    rerender(
      <TtyHeaderTelemetry
        win={makeWindow({
          agentProvider: "codex",
          agentState: "idle",
          agentIdleDuration: "8m",
        })}
        tileWidth={800}
      />,
    );

    expect(screen.getByTestId("tty-hdr-state").textContent).toBe("idle 8m");
    expect(screen.getByTestId("tty-hdr-state").className).toContain("text-text-secondary");
  });

  it("renders shell output state and omits model for plain shells", () => {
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
    expect(screen.queryByTestId("tty-hdr-panes")).toBeNull();
    expect(screen.queryByTestId("tty-hdr-note")).toBeNull();
  });

  it("renders conditional multi-pane ordinal and skips whitespace notes", () => {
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
    expect(screen.queryByTestId("tty-hdr-note")).toBeNull();
  });

  it("folds note, effort, and model strictly by width and treats tileWidth <= 0 as unconstrained", () => {
    const { rerender } = render(<TtyHeaderTelemetry win={FULL_AGENT_WIN} tileWidth={0} />);
    expect(screen.getByTestId("tty-hdr-note")).toBeInTheDocument();
    expect(screen.getByTestId("tty-hdr-model").textContent).toContain("medium");

    // 800px (< 840): drops note, keeps model + effort
    rerender(<TtyHeaderTelemetry win={FULL_AGENT_WIN} tileWidth={800} />);
    expect(screen.queryByTestId("tty-hdr-note")).toBeNull();
    expect(screen.getByTestId("tty-hdr-model").textContent).toContain("medium");

    // 450px (< 480): drops effort, keeps model
    rerender(<TtyHeaderTelemetry win={FULL_AGENT_WIN} tileWidth={450} />);
    expect(screen.getByTestId("tty-hdr-model").textContent).toContain("gemini-2.5-pro");
    expect(screen.getByTestId("tty-hdr-model").textContent).not.toContain("medium");

    // 320px (< 360): drops model, keeps state
    rerender(<TtyHeaderTelemetry win={FULL_AGENT_WIN} tileWidth={320} />);
    expect(screen.queryByTestId("tty-hdr-model")).toBeNull();
    expect(screen.getByTestId("tty-hdr-state").textContent).toBe("active");
  });
});
