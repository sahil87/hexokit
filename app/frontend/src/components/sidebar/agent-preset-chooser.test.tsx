import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { getRiffPresets, type FabAgentPreset } from "@/api/client";
import { loadMachineAgentPresetInfo, loadMachineAgentPresets, resetAgentPresetCache } from "@/lib/agent-presets";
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
} = {}) {
  const anchorRef = { current: document.createElement("button") };
  return render(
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
    />,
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

describe("AgentPresetChooser", () => {
  it("lists inherit, presets and none with inherited source text", async () => {
    renderChooser({ workspace: "codex-workers", session: "proj" });
    const group = await screen.findByRole("radiogroup", { name: "Agent preset for proj" });
    await waitFor(() => expect(group.querySelectorAll('[role="radio"]')).toHaveLength(5));
    expect(screen.getByText("uses codex-workers (from workspace)")).toBeInTheDocument();
    expect(screen.getByText("Only review on Codex")).toBeInTheDocument();
    expect(screen.getByText("no preset, even the machine default")).toBeInTheDocument();
    expect(screen.getByRole("radio", { name: /inherit/ })).toHaveAttribute("aria-checked", "true");
    expect(screen.getByText("Applies to tabs created from now on. Running tabs keep theirs.")).toBeInTheDocument();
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
      [{ group: "codex-review", workspace: "codex-workers" }, "uses codex-review (from group)"],
      [{ workspace: "codex-workers" }, "uses codex-workers (from workspace)"],
      [{}, "uses claude (machine default)"],
    ])("inherit reads the ladder below the tab: %j", async (args, expected) => {
      renderChooser({ kind: "Tab", entityName: "build", session: "proj", ...args });
      expect(await screen.findByText(expected)).toBeInTheDocument();
    });

    it("says gig's defaults when no rung supplies a preset", async () => {
      vi.mocked(loadMachineAgentPresetInfo).mockResolvedValue({ presets: PRESETS });
      renderChooser({ kind: "Tab", entityName: "build", session: "proj" });
      expect(await screen.findByText("uses none (gig's defaults)")).toBeInTheDocument();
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

  it("a Group chooser's inherit text is unchanged: workspace, then machine default", async () => {
    renderChooser({ session: "proj", workspace: "codex-workers" });
    expect(await screen.findByText("uses codex-workers (from workspace)")).toBeInTheDocument();
  });
});
