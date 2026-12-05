import { agentPresetAddress, SETTINGS_PLACES } from "@/lib/settings-address";
import { describe, it, expect, vi, beforeEach, afterEach } from "vitest";
import { configure, render, screen, cleanup, waitFor, fireEvent, within } from "@testing-library/react";

// The panel mounts two async reads (gig, fab) before its dispatch rows commit;
// on a loaded CI runner that chain overran the 1 s default and flaked. Scoped
// to this file (vitest isolates modules per file).
configure({ asyncUtilTimeout: 3_000 });
import type { FabConfigDocument, GigPresetsDocument } from "@/api/client";
import { DEFINITIONS, GIG_MODELS, fabDoc, fabField, gigDoc, gigWrite } from "@/test-utils/gig-fixtures";
import { SettingsAgentsPanel } from "./settings-agents-panel";

// The panel reaches the daemon only through these functions; mocking them keeps
// every test off the network, off the real ~/.config/gig and off ~/.fab-kit.
vi.mock("@/api/client", () => ({
  getGigPresets: vi.fn(),
  showGigPreset: vi.fn(),
  getGigModels: vi.fn(),
  refreshGigModels: vi.fn(),
  putGigPreset: vi.fn(),
  duplicateGigPreset: vi.fn(),
  renameGigPreset: vi.fn(),
  deleteGigPreset: vi.fn(),
  setGigMachineDefault: vi.fn(),
  getFabConfig: vi.fn(),
  postFabConfig: vi.fn(),
}));
import {
  getFabConfig,
  getGigModels,
  refreshGigModels,
  getGigPresets,
  postFabConfig,
  showGigPreset,
  setGigMachineDefault,
} from "@/api/client";

const NOT_INSTALLED_LINE = "gig isn't installed on this host. Install it with `shll install gig` to manage agent presets here.";

async function renderPanel(gig: GigPresetsDocument = gigDoc(), fab: FabConfigDocument = fabDoc()) {
  vi.mocked(getGigPresets).mockResolvedValue(gig);
  vi.mocked(getFabConfig).mockResolvedValue(fab);
  render(<SettingsAgentsPanel address={SETTINGS_PLACES.agents} onOpenAddress={() => {}} />);
  await waitFor(() => expect(screen.queryByText("Loading…")).not.toBeInTheDocument());
}

const row = (key: string) => screen.getByTestId(`fab-row-${key}`);
const select = () => screen.getByTestId("agent-preset-select") as HTMLSelectElement;
const optionTexts = (el: HTMLElement) => (el instanceof HTMLSelectElement ? Array.from(el.options).map((o) => o.textContent) : []);

beforeEach(() => {
  for (const fn of [getGigPresets, showGigPreset, getGigModels, refreshGigModels, setGigMachineDefault, getFabConfig, postFabConfig]) {
    vi.mocked(fn).mockReset();
  }
  vi.mocked(showGigPreset).mockImplementation(async (name: string) => DEFINITIONS[name]);
  vi.mocked(getGigModels).mockResolvedValue(GIG_MODELS);
});
afterEach(cleanup);

describe("SettingsAgentsPanel — layout", () => {
  it("passes the quiet option through from a preset row to the address opener", async () => {
    const onOpenAddress = vi.fn();
    vi.mocked(getGigPresets).mockResolvedValue(gigDoc());
    vi.mocked(getFabConfig).mockResolvedValue(fabDoc());
    render(<SettingsAgentsPanel address={SETTINGS_PLACES.agents} onOpenAddress={onOpenAddress} />);
    const list = await screen.findByRole("listbox", { name: "Presets" });
    fireEvent.click(within(list).getByRole("option", { name: /^night-shift/ }));
    expect(onOpenAddress).toHaveBeenCalledExactlyOnceWith(agentPresetAddress("night-shift"), { quiet: true });
  });
  it("renders Use a preset, Presets and Dispatch as host-marked boxes with their own config paths", async () => {
    await renderPanel(gigDoc(), fabDoc({ systemPath: "/home/svc/.config/fab-kit/config.yaml" }));
    expect(screen.getAllByRole("heading", { level: 3 }).map((h) => h.textContent)).toEqual(["Use a preset", "Presets", "Dispatch"]);
    expect(screen.getAllByText("~/.config/gig/")).toHaveLength(2);
    expect(within(screen.getByTestId("dispatch-section")).getByText("~/.config/fab-kit/config.yaml")).toBeInTheDocument();
    expect(screen.getAllByRole("img", { name: "Stored on this host (this host)" })).toHaveLength(3);
  });

  it("has no Leftover settings box, no Session/Worker CLI knobs, no agent.* control and no fab CLI-table footer", async () => {
    await renderPanel();
    expect(screen.queryByTestId("leftover-settings")).not.toBeInTheDocument();
    expect(screen.queryByText(/Leftover settings/)).not.toBeInTheDocument();
    expect(screen.queryByRole("group", { name: "Session CLI" })).not.toBeInTheDocument();
    expect(screen.queryByRole("group", { name: "Worker CLI" })).not.toBeInTheDocument();
    expect(document.querySelector('[data-testid^="fab-row-agent"]')).toBeNull();
    expect(screen.queryByText(/CLI table/)).not.toBeInTheDocument();
    expect(screen.queryByRole("option", { name: /tool default/i })).not.toBeInTheDocument();
  });

  it("fetches both documents again on every mount (no client cache)", async () => {
    await renderPanel();
    cleanup();
    await renderPanel();
    expect(getGigPresets).toHaveBeenCalledTimes(2);
    expect(getFabConfig).toHaveBeenCalledTimes(2);
  });

  it("shows a gig load failure in the host-marked Presets box", async () => {
    vi.mocked(getGigPresets).mockRejectedValue(new Error("Request failed: 502"));
    vi.mocked(getFabConfig).mockResolvedValue(fabDoc());
    render(<SettingsAgentsPanel address={SETTINGS_PLACES.agents} onOpenAddress={() => {}} />);
    const presets = await screen.findByRole("region", { name: "Presets" });
    expect(within(presets).getByRole("alert")).toHaveTextContent("Request failed: 502");
    expect(within(presets).getByText("~/.config/gig/")).toBeInTheDocument();
    const box = presets.closest<HTMLElement>("[data-setting-scope]")!;
    expect(within(box).getByRole("img", { name: "Stored on this host (this host)" })).toBeInTheDocument();
  });

  it("shows gig's warnings on load and replaces them with a write's own", async () => {
    vi.mocked(setGigMachineDefault).mockResolvedValue(gigWrite({ machineDefault: "claude", warnings: ["after write"] }));
    await renderPanel(gigDoc({ warnings: ['machine default "x" cleared'] }));
    expect(screen.getByTestId("gig-warnings")).toHaveTextContent('machine default "x" cleared');
    fireEvent.change(select(), { target: { value: "claude" } });
    await waitFor(() => expect(screen.getByTestId("gig-warnings")).toHaveTextContent("after write"));
    expect(screen.getByTestId("gig-warnings")).not.toHaveTextContent("cleared");
  });
});

describe("SettingsAgentsPanel — models", () => {
  const models = () => within(screen.getByRole("region", { name: "Models" }));
  const refresh = () => models().getByRole("button", { name: "Refresh models" });

  it("reads cached models on open and shows their source and freshness", async () => {
    await renderPanel();
    expect(await models().findByText(/claude.*fetched/)).toBeInTheDocument();
    expect(models().getByText(/codex.*fetched/)).toHaveTextContent("refresh due");
    expect(models().getByText(/claude.*fetched/)).not.toHaveTextContent("refresh due");
    expect(models().getByText(/kimi.*from its definition/)).toBeInTheDocument();
    expect(getGigModels).toHaveBeenCalledTimes(1);
    expect(refreshGigModels).not.toHaveBeenCalled();
  });

  it("redraws from refresh, shows warnings, and keeps the new list on a later failure", async () => {
    const model = { id: "next-model", label: "Next model" };
    vi.mocked(refreshGigModels)
      .mockResolvedValueOnce({
        models: [{ cli: "codex", from: "discovered", fetched_at: "2026-12-04T10:30:00Z", models: [model] }],
        warnings: ["claude: discovery failed"],
      })
      .mockRejectedValueOnce(new Error("no CLI answered"));

    await renderPanel();
    await models().findByText(/codex.*fetched/);
    fireEvent.click(refresh());
    expect(models().getByRole("button", { name: "Refreshing…" })).toBeDisabled();
    expect(await models().findByText("claude: discovery failed")).toBeInTheDocument();
    expect(models().getByText(/codex.*fetched/)).not.toHaveTextContent("refresh due");
    expect(models().queryByText(/kimi.*definition/)).not.toBeInTheDocument();

    fireEvent.click(refresh());
    expect(await models().findByRole("alert")).toHaveTextContent("no CLI answered");
    expect(models().getByText(/codex.*fetched/)).not.toHaveTextContent("refresh due");
    expect(models().queryByText(/kimi.*definition/)).not.toBeInTheDocument();
    expect(refreshGigModels).toHaveBeenCalledTimes(2);
  });
});

describe("SettingsAgentsPanel — gig not installed", () => {
  it("shows only the install line instead of Use a preset and Presets, and still renders Dispatch", async () => {
    await renderPanel({ installed: false });
    expect(screen.getByTestId("gig-not-installed")).toHaveTextContent(NOT_INSTALLED_LINE);
    expect(screen.queryByTestId("use-preset-section")).not.toBeInTheDocument();
    expect(screen.getByTestId("gig-not-installed").closest("[data-setting-scope]")).toHaveAttribute("data-setting-scope", "host");
    expect(screen.queryByTestId("agent-preset-select")).not.toBeInTheDocument();
    expect(screen.getByTestId("dispatch-section")).toBeInTheDocument();
    expect(screen.getByRole("switch", { name: "Reap finished panes" })).toBeInTheDocument();
    expect(screen.queryByRole("alert")).not.toBeInTheDocument();
  });

  it("with fab missing too, Dispatch carries fab's not-installed line and the gig line still shows", async () => {
    await renderPanel({ installed: false }, { installed: false });
    expect(screen.getByTestId("gig-not-installed")).toHaveTextContent(NOT_INSTALLED_LINE);
    expect(within(screen.getByTestId("dispatch-section")).getByTestId("fab-not-installed")).toHaveTextContent(
      /fab isn't installed on this host/,
    );
  });

  it("with only fab missing, the gig sections render and Dispatch shows the fab line", async () => {
    await renderPanel(gigDoc(), { installed: false });
    expect(screen.getByTestId("use-preset-section")).toBeInTheDocument();
    expect(screen.getByTestId("presets-section")).toBeInTheDocument();
    expect(within(screen.getByTestId("dispatch-section")).getByTestId("fab-not-installed")).toBeInTheDocument();
    expect(screen.queryByRole("switch", { name: "Reap finished panes" })).not.toBeInTheDocument();
    expect(screen.queryByTestId("gig-not-installed")).not.toBeInTheDocument();
  });

  it("a fab load failure shows inside Dispatch and leaves the gig sections usable", async () => {
    vi.mocked(getGigPresets).mockResolvedValue(gigDoc());
    vi.mocked(getFabConfig).mockRejectedValue(new Error("fab exploded"));
    render(<SettingsAgentsPanel address={SETTINGS_PLACES.agents} onOpenAddress={() => {}} />);
    expect(await within(await screen.findByTestId("dispatch-section")).findByRole("alert")).toHaveTextContent("fab exploded");
    expect(screen.getByTestId("presets-section")).toBeInTheDocument();
  });
});

describe("SettingsAgentsPanel — machine default", () => {
  it("is the only row of Use a preset: labelled Machine default, None first, then one `name — description` per preset", async () => {
    await renderPanel();
    const section = screen.getByTestId("use-preset-section");
    expect(within(section).getByText("Machine default")).toBeInTheDocument();
    expect(within(section).getByText("used when a workspace, group or tab does not pick its own")).toBeInTheDocument();
    expect(select()).toHaveAttribute("id", "agent-preset-select");
    expect(select()).toHaveAttribute("aria-label", "Agent preset");
    expect(optionTexts(select())).toEqual([
      "None — gig's built-in default (claude)",
      "claude — All roles on Claude",
      "claude-codex — Claude session, Codex workers",
      "night-shift — Overnight",
    ]);
    expect(select()).toHaveValue("night-shift");
  });

  it.each([
    [{ name: "house", source: "shipped", default: false, builtin: true }, "None — gig's built-in default (house)"],
    [{ name: "house", source: "shipped", default: true, builtin: false }, "None — gig's built-in default"],
  ])("names only the preset marked built-in (%j)", async (preset, label) => {
    await renderPanel(gigDoc({ presets: [preset], machineDefault: "house" }));
    expect(optionTexts(select())[0]).toBe(label);
  });

  it("selects None when gig has no machine default", async () => {
    await renderPanel(gigDoc({ machineDefault: "" }));
    expect(select()).toHaveValue("");
  });

  it("choosing a preset sends it to gig and re-renders from the returned document, tagging the new default", async () => {
    vi.mocked(setGigMachineDefault).mockResolvedValue(gigWrite({ machineDefault: "claude" }));
    await renderPanel();
    fireEvent.change(select(), { target: { value: "claude" } });
    await waitFor(() => expect(setGigMachineDefault).toHaveBeenCalledWith("claude"));
    await waitFor(() => expect(select()).toHaveValue("claude"));
    const list = screen.getByRole("listbox", { name: "Presets" });
    expect(within(list).getByRole("option", { name: /^claude\b(?!-)/ })).toHaveTextContent("default");
    expect(within(list).getByRole("option", { name: /^night-shift/ })).not.toHaveTextContent("default");
    expect(getGigPresets).toHaveBeenCalledTimes(1);
  });

  it("choosing None clears the machine default with a null name", async () => {
    vi.mocked(setGigMachineDefault).mockResolvedValue(gigWrite({ machineDefault: "" }));
    await renderPanel();
    fireEvent.change(select(), { target: { value: "" } });
    await waitFor(() => expect(setGigMachineDefault).toHaveBeenCalledWith(null));
    await waitFor(() => expect(select()).toHaveValue(""));
  });

  it("keeps a default gig no longer lists visible as `<name> (unknown)` so it stays clearable", async () => {
    await renderPanel(gigDoc({ machineDefault: "gone" }));
    expect(optionTexts(select())).toContain("gone (unknown)");
    expect(select()).toHaveValue("gone");
  });

  it("carries no fab provenance chip, modified dot, reset link or env-shadow warning", async () => {
    await renderPanel();
    const section = screen.getByTestId("use-preset-section");
    expect(within(section).queryByTestId("provenance-chip")).not.toBeInTheDocument();
    expect(within(section).queryByTestId("modified-dot")).not.toBeInTheDocument();
    expect(within(section).queryByRole("button", { name: /reset/i })).not.toBeInTheDocument();
    expect(within(section).queryByTestId("env-shadow-warning")).not.toBeInTheDocument();
  });

  it("shows gig's refusal on the row, keeps the selection and re-reads gig", async () => {
    vi.mocked(setGigMachineDefault).mockRejectedValue(new Error('unknown preset "claude"'));
    await renderPanel();
    fireEvent.change(select(), { target: { value: "claude" } });
    expect(await within(screen.getByTestId("use-preset-section")).findByRole("alert")).toHaveTextContent('unknown preset "claude"');
    await waitFor(() => expect(getGigPresets).toHaveBeenCalledTimes(2));
    expect(select()).toHaveValue("night-shift");
  });

  it("a gig write never touches fab's config", async () => {
    vi.mocked(setGigMachineDefault).mockResolvedValue(gigWrite({ machineDefault: "claude" }));
    await renderPanel();
    fireEvent.change(select(), { target: { value: "claude" } });
    await waitFor(() => expect(setGigMachineDefault).toHaveBeenCalled());
    expect(postFabConfig).not.toHaveBeenCalled();
    expect(getFabConfig).toHaveBeenCalledTimes(1);
  });
});

describe("SettingsAgentsPanel — dispatch (fab)", () => {
  it("latches the effective mode chip; picking one POSTs just that key and re-renders from the returned document", async () => {
    const next = fabDoc({ fields: { ...fabDoc().fields, "dispatch.mode": fabField("headless", "system") } });
    vi.mocked(postFabConfig).mockResolvedValue(next);
    await renderPanel();
    expect(within(row("dispatch.mode")).getByRole("button", { name: "pane" })).toHaveAttribute("aria-pressed", "true");

    fireEvent.click(within(row("dispatch.mode")).getByRole("button", { name: "headless" }));

    await waitFor(() => expect(postFabConfig).toHaveBeenCalledWith({ "dispatch.mode": "headless" }));
    await waitFor(() =>
      expect(within(row("dispatch.mode")).getByRole("button", { name: "headless" })).toHaveAttribute("aria-pressed", "true"),
    );
    expect(within(row("dispatch.mode")).getByRole("button", { name: "Reset dispatch.mode" })).toBeInTheDocument();
    expect(getGigPresets).toHaveBeenCalledTimes(1);
  });

  it("shows provenance chip, modified dot and reset only for system overrides; reset POSTs null", async () => {
    vi.mocked(postFabConfig).mockResolvedValue(fabDoc());
    await renderPanel(gigDoc(), fabDoc({ fields: { ...fabDoc().fields, "dispatch.mode": fabField("native", "system") } }));
    expect(within(row("dispatch.mode")).getByTestId("provenance-chip")).toHaveTextContent("system");
    expect(within(row("dispatch.reap_done")).queryByRole("button", { name: /^Reset/ })).not.toBeInTheDocument();
    fireEvent.click(within(row("dispatch.mode")).getByRole("button", { name: "Reset dispatch.mode" }));
    await waitFor(() => expect(postFabConfig).toHaveBeenCalledWith({ "dispatch.mode": null }));
  });

  it("a failed write shows fab's message on that row and keeps the previous value", async () => {
    vi.mocked(postFabConfig).mockRejectedValue(new Error("fab: refusing to set dispatch.mode"));
    await renderPanel();
    fireEvent.click(within(row("dispatch.mode")).getByRole("button", { name: "headless" }));
    expect(await within(row("dispatch.mode")).findByRole("alert")).toHaveTextContent("refusing to set dispatch.mode");
    expect(within(row("dispatch.mode")).getByRole("button", { name: "pane" })).toHaveAttribute("aria-pressed", "true");
    expect(within(row("dispatch.reap_done")).queryByRole("alert")).not.toBeInTheDocument();
  });

  it("a failed multi-key write re-reads fab so partially applied keys show", async () => {
    const doc = fabDoc({
      fields: { ...fabDoc().fields, "dispatch.min_cols": fabField(80, "system"), "dispatch.min_rows": fabField(30, "system") },
    });
    vi.mocked(postFabConfig).mockRejectedValue(new Error("fab config unset dispatch.min_rows --system failed"));
    await renderPanel(gigDoc(), doc);
    vi.mocked(getFabConfig).mockResolvedValue(fabDoc({ fields: { ...doc.fields, "dispatch.min_cols": fabField(50, "default") } }));

    expect(screen.getByLabelText("Split floor columns")).toHaveValue("80");
    fireEvent.click(screen.getByRole("button", { name: "Reset split floor" }));

    expect(await screen.findByRole("alert")).toHaveTextContent("min_rows");
    await waitFor(() => expect(screen.getByLabelText("Split floor columns")).toHaveValue("50"));
    expect(getFabConfig).toHaveBeenCalledTimes(2);
  });

  it("warns on an env-shadowed key, naming the variable and the shadowed system value", async () => {
    const doc = fabDoc({
      fields: {
        ...fabDoc().fields,
        "dispatch.mode": fabField("headless", "env", { originDetail: "FAB_DISPATCH_MODE", systemValue: "pane" }),
      },
    });
    await renderPanel(gigDoc(), doc);
    const warning = within(row("dispatch.mode")).getByTestId("env-shadow-warning");
    expect(warning).toHaveTextContent("$FAB_DISPATCH_MODE");
    expect(warning).toHaveTextContent("system value (pane) is shadowed");
  });

  it("column width commits on Enter as a number and Escape reverts", async () => {
    vi.mocked(postFabConfig).mockResolvedValue(fabDoc());
    await renderPanel();
    const input = screen.getByLabelText("Worker column width percent");
    expect(input).toHaveValue("45");
    fireEvent.change(input, { target: { value: "60" } });
    expect(postFabConfig).not.toHaveBeenCalled();
    fireEvent.keyDown(input, { key: "Enter" });
    await waitFor(() => expect(postFabConfig).toHaveBeenCalledWith({ "dispatch.column_width": 60 }));
    fireEvent.change(input, { target: { value: "70" } });
    fireEvent.keyDown(input, { key: "Escape" });
    expect(input).toHaveValue("45");
    expect(postFabConfig).toHaveBeenCalledTimes(1);
  });

  it("rejects a non-numeric draft inline without calling the API", async () => {
    await renderPanel();
    const input = screen.getByLabelText("Split floor columns");
    fireEvent.change(input, { target: { value: "abc" } });
    fireEvent.blur(input);
    expect(await screen.findByRole("alert")).toHaveTextContent("Enter a whole number");
    expect(postFabConfig).not.toHaveBeenCalled();
  });

  it("min rows commits on its own, and the reap toggle commits the flipped boolean", async () => {
    vi.mocked(postFabConfig).mockResolvedValue(fabDoc());
    await renderPanel();
    fireEvent.change(screen.getByLabelText("Split floor rows"), { target: { value: "30" } });
    fireEvent.blur(screen.getByLabelText("Split floor rows"));
    await waitFor(() => expect(postFabConfig).toHaveBeenCalledWith({ "dispatch.min_rows": 30 }));
    fireEvent.click(screen.getByRole("switch", { name: "Reap finished panes" }));
    await waitFor(() => expect(postFabConfig).toHaveBeenCalledWith({ "dispatch.reap_done": false }));
  });

  it("the split-floor reset unsets both leaves in one POST", async () => {
    vi.mocked(postFabConfig).mockResolvedValue(fabDoc());
    await renderPanel(gigDoc(), fabDoc({ fields: { ...fabDoc().fields, "dispatch.min_rows": fabField(30, "system") } }));
    fireEvent.click(screen.getByRole("button", { name: "Reset split floor" }));
    await waitFor(() => expect(postFabConfig).toHaveBeenCalledWith({ "dispatch.min_cols": null, "dispatch.min_rows": null }));
  });

  it("queues overlapping writes so an older response can't overwrite a newer one", async () => {
    let releaseFirst: (d: FabConfigDocument) => void = () => {};
    vi.mocked(postFabConfig)
      .mockImplementationOnce(() => new Promise((resolve) => (releaseFirst = resolve)))
      .mockResolvedValueOnce(fabDoc({ fields: { ...fabDoc().fields, "dispatch.mode": fabField("headless", "system") } }));
    await renderPanel();

    fireEvent.click(screen.getByRole("switch", { name: "Reap finished panes" }));
    fireEvent.click(within(row("dispatch.mode")).getByRole("button", { name: "headless" }));
    await waitFor(() => expect(postFabConfig).toHaveBeenCalledTimes(1));

    releaseFirst(fabDoc({ fields: { ...fabDoc().fields, "dispatch.reap_done": fabField(false, "system") } }));
    await waitFor(() => expect(postFabConfig).toHaveBeenCalledTimes(2));
    await waitFor(() =>
      expect(within(row("dispatch.mode")).getByRole("button", { name: "headless" })).toHaveAttribute("aria-pressed", "true"),
    );
  });

  it("shows fab's POST warnings verbatim", async () => {
    vi.mocked(postFabConfig).mockResolvedValue(fabDoc({ warnings: ["fab: warning: dispatch.mode is shadowed by env $FAB_DISPATCH_MODE"] }));
    await renderPanel();
    fireEvent.click(within(row("dispatch.mode")).getByRole("button", { name: "headless" }));
    expect(await screen.findByTestId("fab-warnings")).toHaveTextContent("shadowed by env $FAB_DISPATCH_MODE");
  });
});
