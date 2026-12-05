import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { act, cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { getRiffPresets, type FabAgentPreset } from "@/api/client";
import { loadMachineAgentPresetInfo, loadMachineAgentPresets, resetAgentPresetCache } from "@/lib/agent-presets";
import { TestSettingsDialogProvider } from "@/test-utils/settings-dialog";
import { AgentPresetChooser } from "./agent-preset-chooser";

vi.mock("@/api/client", async (importOriginal) => {
  const actual = await importOriginal<typeof import("@/api/client")>();
  return { ...actual, getRiffPresets: vi.fn() };
});

vi.mock("@/lib/agent-presets", async (importOriginal) => {
  const actual = await importOriginal<typeof import("@/lib/agent-presets")>();
  return {
    ...actual,
    loadMachineAgentPresets: vi.fn(),
    loadMachineAgentPresetInfo: vi.fn(),
  };
});

const PRESETS: FabAgentPreset[] = [
  { name: "claude", description: "All roles on Claude", source: "shipped" },
  { name: "codex-review", description: "Only review on Codex", source: "shipped" },
  { name: "codex-workers", description: "Workers on Codex", source: "shipped" },
];

function renderChooser(overrides: {
  kind?: "Group" | "Workspace" | "Tab";
  entityName?: string;
  own?: string;
  group?: string;
  workspace?: string;
  session?: string;
  onPick?: (value: string | null) => void;
  onClose?: () => void;
  onSettings?: (search: { settings?: string }) => void;
} = {}) {
  const anchorRef = { current: document.createElement("button") };
  return render(
    <TestSettingsDialogProvider onSearchChange={overrides.onSettings}>
    <AgentPresetChooser
      kind={overrides.kind ?? (overrides.session ? "Group" : "Workspace")}
      entityName={overrides.entityName ?? "proj"}
      own={overrides.own}
      group={overrides.group}
      workspace={overrides.workspace}
      server="srv"
      session={overrides.session}
      anchorRef={anchorRef}
      onPick={overrides.onPick ?? vi.fn()}
      onClose={overrides.onClose ?? vi.fn()}
    />
    </TestSettingsDialogProvider>,
  );
}

beforeEach(() => {
  resetAgentPresetCache();
  vi.mocked(loadMachineAgentPresets).mockResolvedValue(PRESETS);
  vi.mocked(loadMachineAgentPresetInfo).mockResolvedValue({ presets: PRESETS, machineDefault: "claude" });
  vi.mocked(getRiffPresets).mockResolvedValue({ riffPresets: [], roles: [], agentPresets: PRESETS });
});

afterEach(() => {
  cleanup();
  vi.clearAllMocks();
});

/** jsdom never reports programmatic focus as `:focus-visible`; this stands in for
 *  the browser's answer (keyboard-opened: true, mouse-opened: false). */
function stubFocusVisible(value: boolean) {
  const matches = HTMLElement.prototype.matches;
  vi.spyOn(HTMLElement.prototype, "matches").mockImplementation(function (this: HTMLElement, selector: string) {
    return selector === ":focus-visible" ? value : matches.call(this, selector);
  });
}

describe("AgentPresetChooser", () => {
  it("lists inherit, grouped presets and none on one line each, with the inherited target inline", async () => {
    renderChooser({ workspace: "codex-workers", session: "proj" });
    const group = await screen.findByRole("radiogroup", { name: "Agent preset for proj" });
    await waitFor(() => expect(group.querySelectorAll('[role="radio"]')).toHaveLength(5));
    expect(screen.getByRole("radio", { name: /inherit/ })).toHaveTextContent("→ codex-workers · workspace");
    expect(screen.getByRole("radio", { name: /inherit/ })).toHaveAttribute("aria-checked", "true");
    expect(screen.getByRole("radio", { name: /^none/ })).toHaveTextContent("not even the default");
    expect(screen.queryByText("Only review on Codex")).not.toBeInTheDocument();
    expect(screen.queryByText(/no preset, even the machine default/)).not.toBeInTheDocument();
    expect(screen.getByText("Applies to tabs created from now on.")).toBeInTheDocument();
    expect(screen.queryByText(/Running tabs keep theirs/)).not.toBeInTheDocument();
  });

  it("groups rows under non-focusable Built-in, Repo and Custom labels, and arrows skip them", async () => {
    const mixed: FabAgentPreset[] = [
      { name: "mine", source: "user" },
      { name: "team", source: "repo" },
      { name: "claude", source: "shipped" },
    ];
    vi.mocked(loadMachineAgentPresets).mockResolvedValue(mixed);
    vi.mocked(getRiffPresets).mockResolvedValue({ riffPresets: [], roles: [], agentPresets: mixed });
    renderChooser({ session: "proj" });
    const group = await screen.findByRole("radiogroup", { name: "Agent preset for proj" });
    await waitFor(() => expect(group.querySelectorAll('[role="radio"]')).toHaveLength(5));
    const labels = Array.from(group.querySelectorAll('[role="presentation"]')).map((el) => el.textContent);
    expect(labels).toEqual(["Built-in", "Repo", "Custom"]);
    const order = Array.from(group.children).map((el) => el.textContent ?? "");
    expect(order).toHaveLength(8);
    expect(order[0]).toContain("inherit");
    ["Built-in", "claude", "Repo", "team", "Custom", "mine", "none"].forEach((text, i) => {
      expect(order[i + 1]).toContain(text);
    });
    const inherit = screen.getByRole("radio", { name: /inherit/ });
    await waitFor(() => expect(inherit).toHaveFocus());
    fireEvent.keyDown(inherit, { key: "ArrowDown" });
    expect(screen.getByRole("radio", { name: /^claude/ })).toHaveFocus();
  });

  it("omits the Repo label when no repo preset is listed", async () => {
    renderChooser({ session: "proj" });
    const group = await screen.findByRole("radiogroup", { name: "Agent preset for proj" });
    await waitFor(() => expect(group.querySelectorAll('[role="radio"]')).toHaveLength(5));
    expect(Array.from(group.querySelectorAll('[role="presentation"]')).map((el) => el.textContent)).toEqual(["Built-in"]);
  });

  describe("description side card", () => {
    afterEach(() => {
      vi.useRealTimers();
      vi.restoreAllMocks();
    });

    it("opens on keyboard focus at once, names the preset and describes the focused row", async () => {
      stubFocusVisible(true);
      renderChooser({ own: "codex-review" });
      const current = await screen.findByRole("radio", { name: /codex-review/ });
      await waitFor(() => expect(current).toHaveFocus());
      const card = await screen.findByRole("tooltip");
      expect(card).toHaveTextContent("codex-review");
      expect(card).toHaveTextContent("Only review on Codex");
      expect(current).toHaveAttribute("aria-describedby", card.id);
    });

    it("does not pop the card for the programmatic focus of a mouse-opened chooser", async () => {
      stubFocusVisible(false);
      try {
        renderChooser({ own: "codex-review" });
        const current = await screen.findByRole("radio", { name: /codex-review/ });
        await waitFor(() => expect(current).toHaveFocus());
        expect(screen.queryByRole("tooltip")).not.toBeInTheDocument();
        expect(current).not.toHaveAttribute("aria-describedby");
      } finally {
        vi.restoreAllMocks();
      }
    });

    it("opens on hover only after 400 ms and closes on leave", async () => {
      renderChooser({ own: "none" });
      const row = await screen.findByRole("radio", { name: /^claude/ });
      await waitFor(() => expect(screen.getByRole("radio", { name: /^none/ })).toHaveFocus());
      vi.useFakeTimers();
      fireEvent.mouseEnter(row);
      act(() => void vi.advanceTimersByTime(399));
      expect(screen.queryByRole("tooltip")).not.toBeInTheDocument();
      act(() => void vi.advanceTimersByTime(1));
      expect(screen.getByRole("tooltip")).toHaveTextContent("All roles on Claude");
      fireEvent.mouseLeave(row);
      expect(screen.queryByRole("tooltip")).not.toBeInTheDocument();
    });

    it("shows nothing for a preset with no description", async () => {
      vi.mocked(loadMachineAgentPresets).mockResolvedValue([{ name: "bare", source: "user" }]);
      vi.mocked(getRiffPresets).mockResolvedValue({ riffPresets: [], roles: [], agentPresets: [{ name: "bare", source: "user" }] });
      renderChooser({ own: "bare" });
      const row = await screen.findByRole("radio", { name: /bare/ });
      await waitFor(() => expect(row).toHaveFocus());
      expect(screen.queryByRole("tooltip")).not.toBeInTheDocument();
      expect(row).not.toHaveAttribute("aria-describedby");
    });
  });

  describe("reaching Settings › Agents", () => {
    it("opens the current preset from the header cog, the pinned footer and the , key, closing each time", async () => {
      const onSettings = vi.fn();
      const onClose = vi.fn();
      renderChooser({ own: "codex-review", onSettings, onClose });
      const group = await screen.findByRole("radiogroup");
      const current = await screen.findByRole("radio", { name: /codex-review/ });
      await waitFor(() => expect(current).toHaveFocus());

      fireEvent.click(screen.getByRole("button", { name: "Manage presets" }));
      fireEvent.click(screen.getByRole("button", { name: /Manage presets…/ }));
      fireEvent.keyDown(current, { key: "," });
      expect(onSettings).toHaveBeenCalledTimes(3);
      for (const call of onSettings.mock.calls) expect(call[0]).toEqual({ settings: "agents/preset/codex-review" });
      expect(onClose).toHaveBeenCalledTimes(3);
      expect(group).toBeInTheDocument();
    });

    it("keeps the footer and header outside the scrolling list", async () => {
      renderChooser();
      const group = await screen.findByRole("radiogroup");
      expect(group).toHaveClass("overflow-y-auto");
      expect(within(group).queryByRole("button", { name: /Manage presets/ })).not.toBeInTheDocument();
    });

    it("ignores , with a modifier held", async () => {
      const onSettings = vi.fn();
      renderChooser({ own: "codex-review", onSettings });
      const current = await screen.findByRole("radio", { name: /codex-review/ });
      fireEvent.keyDown(current, { key: ",", metaKey: true });
      expect(onSettings).not.toHaveBeenCalled();
    });
  });

  it("focuses the current choice and wraps arrow navigation before Enter picks", async () => {
    const onPick = vi.fn();
    renderChooser({ own: "codex-review", onPick });
    const current = await screen.findByRole("radio", { name: /codex-review/ });
    await waitFor(() => expect(current).toHaveFocus());

    fireEvent.keyDown(current, { key: "ArrowDown" });
    const next = screen.getByRole("radio", { name: /codex-workers/ });
    expect(next).toHaveFocus();
    fireEvent.keyDown(next, { key: "ArrowUp" });
    fireEvent.keyDown(current, { key: "ArrowUp" });
    expect(screen.getByRole("radio", { name: /^claude/ })).toHaveFocus();
    fireEvent.keyDown(document.activeElement!, { key: "Enter" });
    expect(onPick).toHaveBeenCalledWith("claude");
  });

  it("falls back to inherit focus for an unknown own value", async () => {
    renderChooser({ own: "old-preset" });
    const inherit = await screen.findByRole("radio", { name: /inherit/ });
    await waitFor(() => expect(inherit).toHaveFocus());
    expect(screen.queryByRole("radio", { checked: true })).toBeNull();
  });

  it("sends null for inherit and the reserved value for none", async () => {
    const onPick = vi.fn();
    renderChooser({ own: "claude", onPick });
    fireEvent.click(await screen.findByRole("radio", { name: /inherit/ }));
    expect(onPick).toHaveBeenLastCalledWith(null);
    fireEvent.click(screen.getByRole("radio", { name: /^none/ }));
    expect(onPick).toHaveBeenLastCalledWith("none");
  });

  it("closes on Escape and outside press without picking", async () => {
    const onPick = vi.fn();
    const onClose = vi.fn();
    renderChooser({ onPick, onClose });
    await screen.findByRole("radiogroup");
    fireEvent.keyDown(document, { key: "Escape" });
    expect(onClose).toHaveBeenCalledTimes(1);
    fireEvent.mouseDown(document.body);
    await waitFor(() => expect(onClose).toHaveBeenCalledTimes(2));
    expect(onPick).not.toHaveBeenCalled();
  });

  it("loads and remembers a group's repo-scoped list", async () => {
    const repoList = [{ name: "team", description: "Project preset", source: "project" }];
    vi.mocked(getRiffPresets).mockResolvedValue({ riffPresets: [], roles: [], agentPresets: repoList });
    renderChooser({ session: "proj" });
    expect(await screen.findByRole("radio", { name: /team/ })).toBeInTheDocument();
    expect(getRiffPresets).toHaveBeenCalledWith("srv", "proj");
  });

  it("does not steal focus when the repo list arrives", async () => {
    let resolveRepo!: (value: { riffPresets: []; roles: []; agentPresets: FabAgentPreset[] }) => void;
    const repoFlight = new Promise<{ riffPresets: []; roles: []; agentPresets: FabAgentPreset[] }>((resolve) => {
      resolveRepo = resolve;
    });
    vi.mocked(getRiffPresets).mockReturnValue(repoFlight);
    renderChooser({ own: "codex-review", session: "proj" });

    const current = await screen.findByRole("radio", { name: /^codex-review/ });
    await waitFor(() => expect(current).toHaveFocus());
    fireEvent.keyDown(current, { key: "ArrowDown" });
    const next = screen.getByRole("radio", { name: /^codex-workers/ });
    expect(next).toHaveFocus();

    resolveRepo({
      riffPresets: [],
      roles: [],
      agentPresets: [...PRESETS, { name: "team", source: "project" }],
    });
    expect(await screen.findByRole("radio", { name: /^team/ })).toBeInTheDocument();
    expect(next).toHaveFocus();
  });

  describe("Tab kind", () => {
    it("labels the heading and radiogroup with the tab and lists the group's repo-scoped presets", async () => {
      const repoList = [...PRESETS, { name: "team", description: "Project preset", source: "repo" }];
      vi.mocked(getRiffPresets).mockResolvedValue({ riffPresets: [], roles: [], agentPresets: repoList });
      renderChooser({ kind: "Tab", entityName: "build", session: "proj" });
      const group = await screen.findByRole("radiogroup", { name: "Agent preset for build" });
      expect(screen.getByText(/Agent preset · Tab/)).toBeInTheDocument();
      expect(await screen.findByRole("radio", { name: /team/ })).toBeInTheDocument();
      expect(group.querySelectorAll('[role="radio"]')).toHaveLength(6);
      expect(getRiffPresets).toHaveBeenCalledWith("srv", "proj");
    });

    it.each([
      [{ group: "codex-review", workspace: "codex-workers" }, "→ codex-review · group"],
      [{ workspace: "codex-workers" }, "→ codex-workers · workspace"],
      [{}, "→ claude · machine default"],
    ])("inherit reads the ladder below the tab: %j", async (args, expected) => {
      renderChooser({ kind: "Tab", entityName: "build", session: "proj", ...args });
      expect(await screen.findByText(expected)).toBeInTheDocument();
    });

    it("says gig's defaults when no rung supplies a preset", async () => {
      vi.mocked(loadMachineAgentPresetInfo).mockResolvedValue({ presets: PRESETS });
      renderChooser({ kind: "Tab", entityName: "build", session: "proj" });
      expect(await screen.findByText("→ none · gig's defaults")).toBeInTheDocument();
    });

    it("checks the tab's own preset instead of inherit, and picks send null / the name / none", async () => {
      const onPick = vi.fn();
      renderChooser({ kind: "Tab", entityName: "build", session: "proj", own: "codex-review", group: "claude", onPick });
      const own = await screen.findByRole("radio", { name: /codex-review/ });
      expect(own).toHaveAttribute("aria-checked", "true");
      expect(screen.getByRole("radio", { name: /inherit/ })).toHaveAttribute("aria-checked", "false");
      fireEvent.click(screen.getByRole("radio", { name: /inherit/ }));
      expect(onPick).toHaveBeenLastCalledWith(null);
      fireEvent.click(screen.getByRole("radio", { name: /^none/ }));
      expect(onPick).toHaveBeenLastCalledWith("none");
    });
  });

  it("a Group chooser's inherit text reads: workspace, then machine default", async () => {
    renderChooser({ session: "proj", workspace: "codex-workers" });
    expect(await screen.findByText("→ codex-workers · workspace")).toBeInTheDocument();
  });
});
