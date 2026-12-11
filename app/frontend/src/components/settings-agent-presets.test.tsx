import { StrictMode, useState } from "react";
import {
  agentPresetAddress,
  parseSettingsAddress,
  serializeSettingsAddress,
  SETTINGS_PLACES,
  type SettingsAddress,
  type SettingsAddressInput,
} from "@/lib/settings-address";
import { describe, it, expect, vi, beforeEach, afterEach } from "vitest";
import { act, configure, render, screen, cleanup, waitFor, fireEvent, within } from "@testing-library/react";

// The panel mounts two async reads (gig, fab) before its sections render; on a
// loaded CI runner that chain can overrun the 1 s default. Scoped to this file
// (vitest isolates modules per file).
configure({ asyncUtilTimeout: 3_000 });
import type { GigPresetDefinition, GigPresetsDocument, ServerInfo } from "@/api/client";
import type { ProjectSession } from "@/types";
import type { OpenSettings } from "@/contexts/settings-dialog-context";
import { resetPresetsIntent, requestPresetsIntent } from "@/lib/agent-presets-intent";
import {
  CLAUDE_CODEX_ROW,
  CLAUDE_ROW,
  DEFINITIONS,
  GIG_MODELS,
  GIG_ROLES,
  LEGACY_PRESET_ROW,
  NIGHT_SHIFT_ROW,
  SAVED_KIMI_MODEL,
  SOLO_ROW,
  fabDoc,
  gigDoc,
  gigWrite,
} from "@/test-utils/gig-fixtures";
import { SettingsAgentsPanel } from "./settings-agents-panel";

// The panel reaches the daemon only through these functions; mocking them keeps
// every test off the network, off the real ~/.config/gig and off ~/.fab-kit.
vi.mock("@/api/client", async (importOriginal) => ({
  ...await importOriginal<typeof import("@/api/client")>(),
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
  ApiError,
  deleteGigPreset,
  duplicateGigPreset,
  getFabConfig,
  getGigModels,
  refreshGigModels,
  getGigPresets,
  postFabConfig,
  putGigPreset,
  renameGigPreset,
  setGigMachineDefault,
  showGigPreset,
} from "@/api/client";

type Props = Parameters<typeof SettingsAgentsPanel>[0];
type HarnessProps = Omit<Props, "address" | "onOpenAddress"> & {
  address?: SettingsAddress;
  onOpenAddress?: OpenSettings;
};

const toAddress = (input: SettingsAddressInput): SettingsAddress =>
  parseSettingsAddress(serializeSettingsAddress(input));

/** Moves the harness to another Settings place, as the router would. */
let navigate: (input: SettingsAddressInput) => void = () => {};

/** Holds the Settings address the way the router-backed dialog does: every
 *  `onOpenAddress` call becomes the panel's next address, so the tests drive
 *  the production address path rather than any local fallback. */
function AddressHarness({ address: initial = SETTINGS_PLACES.agents, onOpenAddress, ...rest }: HarnessProps) {
  const [address, setAddress] = useState<SettingsAddress>(initial);
  navigate = (input) => setAddress(toAddress(input));
  return (
    <SettingsAgentsPanel
      {...rest}
      address={address}
      onOpenAddress={(...args) => {
        onOpenAddress?.(...args);
        const [input] = args;
        if (input === undefined) return;
        setAddress(toAddress(input));
      }}
    />
  );
}

async function renderPanel(doc: GigPresetsDocument = gigDoc(), props: HarnessProps = {}) {
  vi.mocked(getGigPresets).mockResolvedValue(doc);
  render(<AddressHarness {...props} />);
  await waitFor(() => expect(screen.queryByText("Loading…")).not.toBeInTheDocument());
}

const list = () => screen.getByRole("listbox", { name: "Presets" });
const option = (name: string) => list().querySelector(`[role="option"][data-preset="${name}"]`) as HTMLElement;
const choosePreset = (name: string) => fireEvent.click(option(name));
const editor = () => screen.getByTestId("preset-editor");
const nameForm = () => within(editor()).getByTestId("preset-name-form");
const nameInput = () => screen.getByLabelText("Preset name") as HTMLInputElement;
const descInput = () => screen.getByLabelText("Preset description") as HTMLInputElement;
const optionTexts = (el: HTMLElement) => (el instanceof HTMLSelectElement ? Array.from(el.options).map((o) => o.textContent) : []);
const control = (label: string) => within(editor()).getByLabelText(label) as HTMLSelectElement;

/** Waits for the editor's `show` read to land: the applies values are in. */
async function editorReady() {
  await waitFor(() => expect(within(editor()).getByTestId("role-row-session")).toBeInTheDocument());
  await waitFor(() => expect(showGigPreset).toHaveBeenCalled());
  await new Promise<void>((r) => setTimeout(r, 0));
}

const server = (name: string, agent_preset?: string) => ({ name, agent_preset }) as ServerInfo;
const session = (name: string, agent_preset?: string, windows: Array<{ windowId: string; name: string; agentPreset?: string }> = []) =>
  ({ name, agent_preset, windows }) as unknown as ProjectSession;

function defineShow(overrides: Record<string, GigPresetDefinition> = {}) {
  vi.mocked(showGigPreset).mockImplementation(async (name: string) => overrides[name] ?? DEFINITIONS[name]);
}

beforeEach(() => {
  for (const fn of [getGigPresets, showGigPreset, getGigModels, putGigPreset, duplicateGigPreset, renameGigPreset, deleteGigPreset, setGigMachineDefault, getFabConfig, postFabConfig]) {
    vi.mocked(fn).mockReset();
  }
  defineShow();
  vi.mocked(putGigPreset).mockImplementation(async (name, body) =>
    gigWrite({}, { ...DEFINITIONS[name], description: body.description, extends: body.extends, roles: body.roles ?? {} }),
  );
  vi.mocked(getGigModels).mockResolvedValue(GIG_MODELS);
  vi.mocked(getFabConfig).mockResolvedValue(fabDoc());
  resetPresetsIntent();
  vi.mocked(refreshGigModels).mockReset();
});
afterEach(cleanup);

describe("section layout", () => {
  it("states each section's job and keeps the New button in the Presets header", async () => {
    await renderPanel();
    expect(screen.getByText("Pick which preset this machine uses. Nothing here changes what a preset contains.")).toBeInTheDocument();
    expect(screen.getByText("Create, edit and delete presets. Nothing here changes which preset is in use.")).toBeInTheDocument();
    const section = screen.getByRole("region", { name: "Presets" });
    expect(within(section).getByRole("button", { name: "+ New preset" })).toBeInTheDocument();
  });

  it("stacks the list above the editor on a phone and goes two-column from 720px", async () => {
    await renderPanel();
    const grid = editor().parentElement!.parentElement!;
    expect(grid.className).toContain("grid-cols-1");
    expect(grid.className).toContain("min-[720px]:grid-cols-[240px_minmax(0,1fr)]");
    expect(within(editor()).getByTestId("role-table-wrap").className).toContain("overflow-x-auto");
  });
});

describe("preset list", () => {
  it("lists every preset gig lists under Built-in and Custom headings, tagging only the machine default", async () => {
    await renderPanel();
    expect(Array.from(list().querySelectorAll('[role="option"]')).map((o) => (o as HTMLElement).dataset.preset)).toEqual([
      "claude",
      "claude-codex",
      "night-shift",
    ]);
    expect(screen.getByText("Presets", { selector: "div" })).toBeInTheDocument();
    expect(screen.queryByText("All presets")).not.toBeInTheDocument();
    expect(Array.from(list().querySelectorAll('[role="presentation"]')).map((el) => el.textContent)).toEqual([
      "Built-in · read-only",
      "Custom",
    ]);
    expect(option("night-shift")).toHaveTextContent("default");
    expect(option("night-shift")).not.toHaveTextContent(/custom|yours/i);
    expect(option("claude")).not.toHaveTextContent(/built-in|shipped/i);
    expect(option("claude")).not.toHaveTextContent("default");
    expect(option("night-shift")).toHaveAccessibleName("night-shift default custom");
    expect(option("claude")).toHaveAccessibleName("claude built-in read-only");
    expect(option("night-shift")).toHaveAttribute("aria-selected", "false");
    expect(option("claude")).toHaveAttribute("aria-selected", "true");
  });

  it("groups Built-in first, then Repo, then Custom, whatever order gig lists them in", async () => {
    const team = { name: "team", source: "repo", description: "Project", default: false };
    await renderPanel(gigDoc({ presets: [NIGHT_SHIFT_ROW, team, CLAUDE_ROW] }));
    expect(Array.from(list().querySelectorAll('[role="presentation"]')).map((el) => el.textContent)).toEqual([
      "Built-in · read-only",
      "Repo · read-only",
      "Custom",
    ]);
    expect(Array.from(list().querySelectorAll('[role="option"]')).map((o) => (o as HTMLElement).dataset.preset)).toEqual([
      "claude",
      "team",
      "night-shift",
    ]);
    expect(option("team")).toHaveAccessibleName("team repo read-only");
    option("claude").focus();
    fireEvent.keyDown(option("claude"), { key: "ArrowDown" });
    expect(option("team")).toHaveFocus();
    fireEvent.keyDown(option("team"), { key: "ArrowDown" });
    expect(option("night-shift")).toHaveFocus();
    fireEvent.keyDown(option("night-shift"), { key: "ArrowDown" });
    expect(option("claude")).toHaveFocus();
  });

  it("dims read-only rows and keeps the selected one's accent border with the dim tone", async () => {
    await renderPanel();
    expect(option("claude")).toHaveClass("text-text-secondary", "border-accent");
    expect(option("claude-codex")).toHaveClass("text-text-secondary");
    expect(option("night-shift")).toHaveClass("text-text-primary");
    expect(option("night-shift")).not.toHaveClass("text-text-secondary");
  });

  it("tags a repo-source preset and treats it as read-only", async () => {
    await renderPanel(gigDoc({ presets: [CLAUDE_ROW, { name: "team", source: "repo", description: "Project", default: false }] }));
    expect(option("team")).toHaveAccessibleName("team repo read-only");
    choosePreset("team");
    expect(within(editor()).queryByRole("button", { name: "Rename" })).not.toBeInTheDocument();
    expect(within(editor()).queryByRole("button", { name: "Delete" })).not.toBeInTheDocument();
    expect(within(editor()).getByLabelText("Description")).toBeDisabled();
    expect(within(editor()).getByText(/Viewing/)).toBeInTheDocument();
  });

  it("opens the chosen preset in the editor and reads its definition from gig", async () => {
    await renderPanel();
    choosePreset("night-shift");
    expect(within(editor()).getByText("night-shift")).toBeInTheDocument();
    expect(await within(editor()).findByText("custom")).toBeInTheDocument();
    expect(option("night-shift")).toHaveAttribute("aria-selected", "true");
    await waitFor(() => expect(showGigPreset).toHaveBeenCalledWith("night-shift"));
  });

  it("keeps the showing row focused while its definition finishes loading", async () => {
    let finishRead: (definition: GigPresetDefinition) => void = () => {};
    vi.mocked(showGigPreset).mockReturnValue(new Promise((resolve) => { finishRead = resolve; }));
    const address = agentPresetAddress("night-shift");
    const onOpenAddress = vi.fn();
    await renderPanel(gigDoc(), { address, onOpenAddress });
    const rename = within(editor()).getByRole("button", { name: "Rename" });
    expect(rename).toBeDisabled();

    choosePreset("night-shift");
    expect(onOpenAddress).toHaveBeenCalledExactlyOnceWith(address, { quiet: true });
    await act(async () => finishRead(DEFINITIONS["night-shift"]));
    expect(rename).toBeEnabled();
    expect(option("night-shift")).toHaveFocus();
    expect(showGigPreset).toHaveBeenCalledExactlyOnceWith("night-shift");
  });

  it("arrow keys move focus within the list and wrap", async () => {
    await renderPanel();
    option("claude").focus();
    fireEvent.keyDown(option("claude"), { key: "ArrowDown" });
    expect(option("claude-codex")).toHaveFocus();
    fireEvent.keyDown(option("claude-codex"), { key: "ArrowUp" });
    fireEvent.keyDown(option("claude"), { key: "ArrowUp" });
    expect(option("night-shift")).toHaveFocus();
  });

  it("selecting an item closes an open name form and delete confirm", async () => {
    await renderPanel();
    choosePreset("night-shift");
    fireEvent.click(screen.getByRole("button", { name: "+ New preset" }));
    expect(screen.getByTestId("preset-name-form")).toBeInTheDocument();
    choosePreset("claude");
    expect(screen.queryByTestId("preset-name-form")).not.toBeInTheDocument();
    choosePreset("night-shift");
    await editorReady();
    fireEvent.click(within(editor()).getByRole("button", { name: "Delete" }));
    expect(screen.getByRole("alertdialog", { name: "Delete preset" })).toBeInTheDocument();
    choosePreset("claude");
    expect(screen.queryByRole("alertdialog")).not.toBeInTheDocument();
  });
});

describe("editor — built-in and custom", () => {
  it("renders a built-in preset read-only: Viewing title, badge, every control disabled, Duplicate as custom the only op, and the note", async () => {
    await renderPanel();
    choosePreset("claude-codex");
    await editorReady();
    const ed = editor();
    expect(ed).toHaveTextContent("Viewing claude-codex");
    expect(within(ed).getByText("built-in · read-only")).toBeInTheDocument();
    expect(within(ed).getByTestId("preset-editor-note")).toHaveTextContent("Built-in presets are read-only. Duplicate this one to change it.");
    expect(within(ed).getByLabelText("Description")).toBeDisabled();
    expect(within(ed).getByLabelText("Extends")).toBeDisabled();
    for (const control of within(ed).getAllByRole("combobox")) expect(control).toBeDisabled();
    expect(within(ed).queryByRole("button", { name: /^Reset / })).not.toBeInTheDocument();
    expect(within(ed).queryByRole("button", { name: "Rename" })).not.toBeInTheDocument();
    expect(within(ed).queryByRole("button", { name: "Delete" })).not.toBeInTheDocument();
    expect(within(ed).queryByRole("button", { name: "Duplicate" })).not.toBeInTheDocument();
    expect(within(ed).getByRole("button", { name: "Duplicate as custom" })).toBeEnabled();
  });

  it("locks writes while a definition loads and honors a read-only user document", async () => {
    let resolveDefinition: (def: GigPresetDefinition) => void = () => {};
    vi.mocked(showGigPreset).mockImplementation((name) =>
      name === "night-shift" ? new Promise((resolve) => { resolveDefinition = resolve; }) : Promise.resolve(DEFINITIONS[name]),
    );
    await renderPanel();
    choosePreset("night-shift");
    expect(editor()).toHaveTextContent("Editing night-shift");
    expect(within(editor()).getByRole("button", { name: "Rename" })).toBeDisabled();
    expect(within(editor()).getByRole("button", { name: "Delete" })).toBeDisabled();
    expect(control("Extends")).toBeDisabled();
    await act(async () => resolveDefinition({ ...DEFINITIONS["night-shift"], editable: false }));
    expect(editor()).toHaveTextContent("Viewing night-shift");
    expect(within(editor()).queryByRole("button", { name: "Rename" })).not.toBeInTheDocument();
    expect(within(editor()).getByRole("button", { name: "Duplicate as custom" })).toBeEnabled();
    for (const select of within(editor()).getAllByRole("combobox")) expect(select).toBeDisabled();
  });

  it("renders your preset editable with its own values and the save-as-you-go note", async () => {
    await renderPanel();
    choosePreset("night-shift");
    await editorReady();
    const ed = editor();
    expect(ed).toHaveTextContent("Editing night-shift");
    expect(within(ed).getByText("custom")).toBeInTheDocument();
    expect(within(ed).getByLabelText("Description")).toHaveValue("Overnight");
    expect(within(ed).getByLabelText("Extends")).toHaveValue("claude");
    expect(within(ed).getByLabelText("worker CLI")).toHaveValue("codex");
    expect(within(ed).getByLabelText("review CLI")).toHaveValue("codex");
    expect(within(ed).getByLabelText("review effort")).toHaveValue("xhigh");
    expect(within(ed).getByLabelText("session CLI")).toHaveValue("");
    expect(within(ed).getByTestId("preset-editor-note")).toHaveTextContent(
      "↳ means the field is not set and the value shown is what applies. Each change is saved as you make it.",
    );
    expect(within(ed).getByRole("button", { name: "Rename" })).toBeEnabled();
    expect(within(ed).getByRole("button", { name: "Delete" })).toBeEnabled();
  });

  it("offers no Session CLI / Worker CLI depth knobs, only the Extends select", async () => {
    await renderPanel();
    choosePreset("night-shift");
    expect(within(editor()).queryByLabelText("Session CLI")).not.toBeInTheDocument();
    expect(within(editor()).queryByLabelText("Worker CLI")).not.toBeInTheDocument();
  });

  it("does not carry a description draft to the next selected preset", async () => {
    await renderPanel();
    choosePreset("night-shift");
    fireEvent.change(within(editor()).getByLabelText("Description"), { target: { value: "Typed for night-shift" } });
    choosePreset("claude-codex");
    expect(within(editor()).getByLabelText("Description")).toHaveValue("Claude session, Codex workers");
    choosePreset("night-shift");
    expect(within(editor()).getByLabelText("Description")).toHaveValue("Overnight");
    fireEvent.blur(within(editor()).getByLabelText("Description"));
    expect(putGigPreset).not.toHaveBeenCalled();
  });
});

describe("editor — roles", () => {
  it("lists gig's roles in gig's order, shipped first then registered", async () => {
    await renderPanel();
    choosePreset("night-shift");
    await editorReady();
    const rows = screen.getAllByTestId(/^role-row-/);
    expect(rows.map((r) => within(r).getAllByRole("cell")[0].textContent)).toEqual(["session", "worker", "review", "fast", "triage"]);
  });

  it("shows what applies dimmed with ↳ for an unset field", async () => {
    await renderPanel();
    choosePreset("night-shift");
    await editorReady();
    const session = within(screen.getByTestId("role-row-session"));
    expect(session.getByLabelText("session CLI")).toHaveValue("");
    expect(optionTexts(session.getByLabelText("session CLI") as HTMLElement)[0]).toBe("↳ claude");
    expect(session.getByLabelText("session CLI").className).toContain("text-text-secondary");
    expect(optionTexts(session.getByLabelText("session model") as HTMLElement)[0]).toBe("↳ inherit (claude-opus-5-5)");
    const review = within(screen.getByTestId("role-row-review"));
    expect(optionTexts(review.getByLabelText("review model") as HTMLElement)[0]).toBe("↳ inherit (gpt-5.6-sol)");
  });

  it("reads the definition once when the editor opens", async () => {
    vi.mocked(getGigPresets).mockResolvedValue(gigDoc());
    render(<StrictMode><AddressHarness /></StrictMode>);
    await screen.findByTestId("preset-editor");
    await editorReady();
    expect(showGigPreset).toHaveBeenCalledWith("claude");
    expect(showGigPreset).toHaveBeenCalledTimes(1);
  });

  it("offers the CLIs gig lists, and the model list of the row's effective CLI as `label · id`", async () => {
    await renderPanel();
    choosePreset("night-shift");
    await editorReady();
    expect(optionTexts(control("review CLI"))).toEqual(expect.arrayContaining(["claude", "codex", "kimi"]));
    const models = optionTexts(control("review model"));
    expect(models.some((t) => t?.startsWith("GPT 5.6 Sol · gpt-5.6-sol"))).toBe(true);
    expect(models.some((t) => t?.includes("Opus 5.5"))).toBe(false);
    expect(models[models.length - 1]).toBe("Custom…");
    const sessionModels = optionTexts(control("session model"));
    expect(sessionModels.some((t) => t?.startsWith("Opus 5.5 · claude-opus-5-5"))).toBe(true);
    expect(sessionModels.some((t) => t?.startsWith("Sonnet 5.5 · claude-sonnet-5-5"))).toBe(true);
  });

  it("reads the cached models once when the editor mounts under StrictMode", async () => {
    vi.mocked(getGigPresets).mockResolvedValue(gigDoc());
    render(<StrictMode><AddressHarness /></StrictMode>);
    await editorReady();
    expect(getGigModels).toHaveBeenCalledTimes(1);
    expect(refreshGigModels).not.toHaveBeenCalled();
  });

  it("redraws the editor's model choices from an explicit refresh", async () => {
    vi.mocked(refreshGigModels).mockResolvedValueOnce({
      models: [{ cli: "codex", from: "discovered", models: [{ id: "new-model", label: "New model" }] }],
    });
    await renderPanel(gigDoc(), { address: agentPresetAddress("night-shift") });
    await editorReady();
    await waitFor(() => expect(optionTexts(control("review model"))).toContain("GPT 5.6 Sol · gpt-5.6-sol"));

    act(() => requestPresetsIntent({ action: "refresh-models" }));

    await waitFor(() => expect(optionTexts(control("review model"))).toContain("New model · new-model"));
    expect(optionTexts(control("review model"))).not.toContain("GPT 5.6 Sol · gpt-5.6-sol");
    expect(refreshGigModels).toHaveBeenCalledTimes(1);
  });

  it("lists a saved model the CLI does not offer as `<value> (not offered)`, with no tool-default option", async () => {
    defineShow({
      "night-shift": { ...DEFINITIONS["night-shift"], roles: { review: { cli: "codex", model: "old-model" } } },
    });
    await renderPanel();
    choosePreset("night-shift");
    await editorReady();
    const models = optionTexts(control("review model"));
    expect(models).toContain("old-model (not offered)");
    expect(models.some((t) => /tool default/i.test(t ?? ""))).toBe(false);
    expect(control("review model")).toHaveValue("old-model");
  });

  it("offers model-specific efforts from gig even when the model is inherited", async () => {
    await renderPanel();
    choosePreset("night-shift");
    await editorReady();
    expect(control("review model")).toHaveValue("");
    expect(optionTexts(control("review effort")).slice(1)).toEqual(["low", "medium", "high", "xhigh", "ultra"]);
  });

  it("renders no effort select for a CLI without efforts", async () => {
    const def = DEFINITIONS["night-shift"];
    defineShow({
      "night-shift": { ...def, roles: { fast: { cli: "kimi" } }, options: { ...def.options, fast: { efforts: [] } } },
    });
    await renderPanel();
    choosePreset("night-shift");
    await editorReady();
    const row = within(screen.getByTestId("role-row-fast"));
    expect(row.queryByRole("combobox", { name: "fast effort" })).not.toBeInTheDocument();
    expect(row.getByLabelText("this CLI takes no effort setting")).toHaveAttribute("title", "this CLI takes no effort setting");
    expect(control("review effort")).toBeEnabled();
  });

  it("keeps a saved effort clearable and leaves unresolved roles unlocked", async () => {
    const def = DEFINITIONS["night-shift"];
    defineShow({
      "night-shift": {
        ...def,
        roles: { fast: { cli: "kimi", effort: "old" } },
        options: { fast: { efforts: [] } },
      },
    });
    await renderPanel();
    choosePreset("night-shift");
    await editorReady();
    expect(control("fast effort")).toHaveValue("old");
    expect(control("fast effort")).toBeEnabled();
    expect(optionTexts(control("fast effort"))).toHaveLength(2);
    expect(control("triage effort")).toBeEnabled();
    expect(optionTexts(control("triage effort"))).toHaveLength(1);
  });

  it("keeps searchable model display names un-shrunk ahead of secondary IDs and exposes full labels as titles", async () => {
    const manyModels = Array.from({ length: 32 }, (_, i) => ({
      id: `openrouter/meta/muse-spark-${i + 1}`,
      label: `Muse Spark ${i + 1}`,
      source: "discovered" as const,
    }));
    vi.mocked(getGigModels).mockResolvedValueOnce({
      models: [{ cli: "codex", from: "discovered", models: manyModels }],
    });
    await renderPanel();
    choosePreset("night-shift");
    await editorReady();
    const trigger = await waitFor(() => {
      const el = within(editor()).getByRole("button", { name: "review model" });
      expect(el).toHaveAttribute("title", "↳ inherit (gpt-5.6-sol)");
      return el;
    });
    expect(trigger.className).toContain("w-full");

    fireEvent.click(trigger);
    const listbox = within(editor()).getByRole("listbox", { name: "review models" });
    expect(listbox.parentElement?.className).toContain("w-full");
    const nameSpan = within(listbox).getByText("Muse Spark 1");
    const firstModelOption = nameSpan.closest('[role="option"]')!;
    expect(firstModelOption).toHaveAttribute("title", "Muse Spark 1 · openrouter/meta/muse-spark-1");
    const idSpan = within(firstModelOption).getByText("openrouter/meta/muse-spark-1");
    expect(nameSpan.className).toContain("shrink-0");
    expect(idSpan.className).toContain("min-w-0");
    expect(idSpan.className).toContain("flex-1");
    expect(idSpan.className).toContain("truncate");
  });
});

describe("editor — every change is one whole-preset put", () => {
  const FULL = {
    description: "Overnight",
    extends: "claude",
    roles: { review: { cli: "codex", effort: "xhigh" }, worker: { cli: "codex" } },
  };

  it("an effort pick sends the whole preset with just that field changed, and posts nothing to fab", async () => {
    await renderPanel();
    choosePreset("night-shift");
    await editorReady();
    fireEvent.change(control("review effort"), { target: { value: "high" } });
    await waitFor(() =>
      expect(putGigPreset).toHaveBeenCalledWith("night-shift", {
        ...FULL,
        roles: { review: { cli: "codex", effort: "high" }, worker: { cli: "codex" } },
      }),
    );
    expect(postFabConfig).not.toHaveBeenCalled();
  });

  it("a CLI pick on an unset role adds that role to the body", async () => {
    await renderPanel();
    choosePreset("night-shift");
    await editorReady();
    fireEvent.change(control("fast CLI"), { target: { value: "kimi" } });
    await waitFor(() =>
      expect(putGigPreset).toHaveBeenCalledWith("night-shift", { ...FULL, roles: { ...FULL.roles, fast: { cli: "kimi" } } }),
    );
  });

  it("a model pick commits the model's id, not its display text", async () => {
    await renderPanel();
    choosePreset("night-shift");
    await editorReady();
    fireEvent.change(control("review model"), { target: { value: "gpt-5.6-sol" } });
    await waitFor(() =>
      expect(putGigPreset).toHaveBeenCalledWith("night-shift", {
        ...FULL,
        roles: { review: { cli: "codex", effort: "xhigh", model: "gpt-5.6-sol" }, worker: { cli: "codex" } },
      }),
    );
  });

  it("Custom… swaps to a text input that commits on Enter as the model", async () => {
    await renderPanel();
    choosePreset("night-shift");
    await editorReady();
    const select = control("review model");
    const custom = within(select).getByRole("option", { name: "Custom…" });
    fireEvent.change(select, { target: { value: custom.getAttribute("value") } });
    const input = await screen.findByLabelText("review model");
    expect(input.tagName).toBe("INPUT");
    fireEvent.change(input, { target: { value: "my-model" } });
    fireEvent.keyDown(input, { key: "Enter" });
    await waitFor(() =>
      expect(putGigPreset).toHaveBeenCalledWith("night-shift", {
        ...FULL,
        roles: { review: { cli: "codex", effort: "xhigh", model: "my-model" }, worker: { cli: "codex" } },
      }),
    );
  });

  it("choosing inherit on a set field removes just that field", async () => {
    await renderPanel();
    choosePreset("night-shift");
    await editorReady();
    fireEvent.change(control("review effort"), { target: { value: "" } });
    await waitFor(() =>
      expect(putGigPreset).toHaveBeenCalledWith("night-shift", {
        ...FULL,
        roles: { review: { cli: "codex" }, worker: { cli: "codex" } },
      }),
    );
  });

  it("the row reset appears only for a row with its own values and drops the whole role", async () => {
    await renderPanel();
    choosePreset("night-shift");
    await editorReady();
    expect(within(screen.getByTestId("role-row-session")).queryByRole("button", { name: "Reset session" })).not.toBeInTheDocument();
    fireEvent.click(within(screen.getByTestId("role-row-review")).getByRole("button", { name: "Reset review" }));
    await waitFor(() => expect(putGigPreset).toHaveBeenCalledWith("night-shift", { ...FULL, roles: { worker: { cli: "codex" } } }));
  });

  it("Extends offers (none) and the other listed presets, and writes the whole preset with the new parent", async () => {
    await renderPanel();
    choosePreset("night-shift");
    await editorReady();
    expect(optionTexts(control("Extends"))).toEqual(["(none)", "claude", "claude-codex"]);
    fireEvent.change(control("Extends"), { target: { value: "claude-codex" } });
    await waitFor(() => expect(putGigPreset).toHaveBeenCalledWith("night-shift", { ...FULL, extends: "claude-codex" }));
    fireEvent.change(control("Extends"), { target: { value: "" } });
    await waitFor(() => expect(putGigPreset).toHaveBeenCalledWith("night-shift", { description: "Overnight", roles: FULL.roles }));
  });

  it("commits the description on Enter and changes nothing else", async () => {
    await renderPanel();
    choosePreset("night-shift");
    await editorReady();
    const input = within(editor()).getByLabelText("Description");
    fireEvent.change(input, { target: { value: "Late nights" } });
    expect(putGigPreset).not.toHaveBeenCalled();
    fireEvent.keyDown(input, { key: "Enter" });
    await waitFor(() => expect(putGigPreset).toHaveBeenCalledWith("night-shift", { ...FULL, description: "Late nights" }));
  });

  it("has no last-field guard: clearing the only field of a description-only preset is a valid empty preset", async () => {
    vi.mocked(putGigPreset).mockResolvedValue(gigWrite({ presets: [CLAUDE_ROW, CLAUDE_CODEX_ROW, NIGHT_SHIFT_ROW, { ...SOLO_ROW, description: undefined }] }, { ...DEFINITIONS.solo, description: undefined }));
    await renderPanel(gigDoc({ presets: [CLAUDE_ROW, CLAUDE_CODEX_ROW, NIGHT_SHIFT_ROW, SOLO_ROW] }));
    choosePreset("solo");
    await editorReady();
    const input = within(editor()).getByLabelText("Description");
    fireEvent.change(input, { target: { value: "" } });
    fireEvent.blur(input);
    await waitFor(() => expect(putGigPreset).toHaveBeenCalledWith("solo", {}));
    expect(screen.queryByText(/needs at least one setting/)).not.toBeInTheDocument();
  });

  it("redraws from one put without re-reading gig and keeps the list roles and CLIs", async () => {
    const def = DEFINITIONS["night-shift"];
    vi.mocked(putGigPreset).mockResolvedValue(gigWrite({
      presets: [CLAUDE_ROW, CLAUDE_CODEX_ROW, NIGHT_SHIFT_ROW, SOLO_ROW],
      warnings: ["gig warning"],
    }, {
      ...def,
      roles: { ...def.roles, review: { cli: "codex", effort: "high" } },
      options: { ...def.options, review: { efforts: ["low", "high", "ultra"] } },
    }));
    await renderPanel();
    choosePreset("night-shift");
    await editorReady();
    fireEvent.change(control("review effort"), { target: { value: "high" } });
    await waitFor(() => expect(control("review effort")).toHaveValue("high"));
    expect(optionTexts(control("review effort")).slice(1)).toEqual(["low", "high", "ultra"]);
    expect(option("solo")).toBeInTheDocument();
    expect(screen.getAllByTestId(/^role-row-/)).toHaveLength(5);
    expect(optionTexts(control("review CLI"))).toContain("kimi");
    expect(screen.getByTestId("gig-warnings")).toHaveTextContent("gig warning");
    expect(putGigPreset).toHaveBeenCalledTimes(1);
    expect(vi.mocked(showGigPreset).mock.calls.filter(([n]) => n === "night-shift")).toHaveLength(1);
    expect(getGigPresets).toHaveBeenCalledTimes(1);
  });

  it("shows gig's refusal inline on that row, changes nothing else and re-reads the panel", async () => {
    const message = 'roles.review.effort: CLI "codex" does not offer effort "bogus" (offers: low, medium, high, xhigh)';
    vi.mocked(putGigPreset).mockRejectedValue(new Error(message));
    await renderPanel();
    choosePreset("night-shift");
    await editorReady();
    fireEvent.change(control("review effort"), { target: { value: "high" } });
    expect(await within(screen.getByTestId("role-row-review")).findByRole("alert")).toHaveTextContent(message);
    expect(within(screen.getByTestId("role-row-worker")).queryByRole("alert")).not.toBeInTheDocument();
    await waitFor(() => expect(getGigPresets).toHaveBeenCalledTimes(2));
    expect(vi.mocked(showGigPreset).mock.calls.filter(([n]) => n === "night-shift").length).toBe(1);
    expect(control("review effort")).toHaveValue("xhigh");
  });

  it.each(["name", "roles.ghost.effort"])("shows a refusal for %s on the sending role", async (field) => {
    const message = "gig refused the preset change";
    vi.mocked(putGigPreset).mockRejectedValueOnce(new ApiError(message, 400, undefined, undefined, field));
    await renderPanel();
    choosePreset("night-shift");
    await editorReady();
    fireEvent.change(control("review effort"), { target: { value: "high" } });
    const alert = await within(screen.getByTestId("role-row-review")).findByRole("alert");
    expect(alert).toHaveTextContent(message);
    expect(within(editor()).getAllByRole("alert")).toEqual([alert]);
    expect(control("review effort")).toHaveValue("xhigh");
  });

  it("routes an Extends refusal to the named effort cell and clears it on the next write", async () => {
    const message = "The review CLI does not offer that effort";
    vi.mocked(putGigPreset).mockRejectedValueOnce(new ApiError(message, 400, undefined, undefined, "roles.review.effort"));
    await renderPanel();
    choosePreset("night-shift");
    await editorReady();
    fireEvent.change(control("Extends"), { target: { value: "claude-codex" } });
    const alert = await within(editor()).findByRole("alert");
    expect(alert).toHaveTextContent(message);
    expect(alert.closest("td")).toContainElement(control("review effort"));
    expect(within(editor()).getAllByRole("alert")).toHaveLength(1);
    expect(control("Extends")).toHaveValue("claude");
    expect(control("review effort")).toHaveValue("xhigh");
    fireEvent.change(control("review effort"), { target: { value: "high" } });
    await waitFor(() => expect(within(editor()).queryByRole("alert")).not.toBeInTheDocument());
  });

  it("shows gig's refusal of an Extends change (cycle) inline in the editor", async () => {
    vi.mocked(putGigPreset).mockRejectedValue(new Error('extends: "night-shift" would make a cycle'));
    await renderPanel();
    choosePreset("night-shift");
    await editorReady();
    fireEvent.change(control("Extends"), { target: { value: "claude-codex" } });
    expect(await within(editor()).findByRole("alert")).toHaveTextContent("would make a cycle");
    expect(control("Extends")).toHaveValue("claude");
  });
});

describe("unknown saved roles", () => {
  const name = LEGACY_PRESET_ROW.name;
  const definition = DEFINITIONS[name];
  const { quick, ...known } = definition.roles;
  const unknownRow = () => screen.getByTestId("unknown-role-row-quick");
  const choice = () => control("What to do with quick");
  const apply = () => within(editor()).getByRole("button", { name: "Apply" });

  async function openLegacyPreset(doc: GigPresetDefinition = definition) {
    const presets = [CLAUDE_ROW, { ...LEGACY_PRESET_ROW, source: doc.source }];
    defineShow({ [name]: doc });
    vi.mocked(putGigPreset).mockImplementation(async (_name, body) =>
      gigWrite({ presets }, { ...doc, ...body, roles: body.roles ?? {} }),
    );
    await renderPanel(gigDoc({ presets }));
    choosePreset(name);
    await screen.findByTestId("unknown-role-row-quick");
  }

  function chooseRemove(select: HTMLSelectElement) {
    const remove = within(select).getByRole<HTMLOptionElement>("option", { name: "Remove" });
    fireEvent.change(select, { target: { value: remove.value } });
  }

  async function refreshRoster(roles: typeof GIG_ROLES) {
    vi.mocked(putGigPreset).mockRejectedValueOnce(new Error("gig refused the edit"));
    vi.mocked(getGigPresets).mockResolvedValueOnce(gigDoc({ presets: [CLAUDE_ROW, LEGACY_PRESET_ROW], roles }));
    fireEvent.change(control("fast CLI"), { target: { value: "claude" } });
    await within(editor()).findByRole("alert");
  }

  it("shows saved values below known roles before any write", async () => {
    await openLegacyPreset();
    const row = within(unknownRow());
    expect(unknownRow().previousElementSibling).toHaveAttribute("data-testid", "role-row-triage");
    expect(row.getByRole("rowheader")).toHaveTextContent("quick (unknown)");
    const [cli, model, effort] = row.getAllByRole("cell");
    expect(cli).toHaveTextContent("kimi");
    expect(model).toHaveTextContent(SAVED_KIMI_MODEL);
    expect(within(effort).getByLabelText("not set")).toHaveTextContent("—");
    expect(row.getAllByRole("combobox")).toEqual([choice()]);
    expect(row.queryByRole("button")).not.toBeInTheDocument();
    expect(screen.getByTestId("unknown-roles-note")).toHaveTextContent("including rename and duplicate");
    expect(apply()).toBeDisabled();
    expect(putGigPreset).not.toHaveBeenCalled();
  });

  it("shows the unknown row and read-only note without repair controls", async () => {
    await openLegacyPreset({ ...definition, source: "repo", editable: false });
    expect(within(unknownRow()).queryByRole("combobox")).not.toBeInTheDocument();
    expect(screen.getByTestId("unknown-roles-note")).toHaveTextContent("their settings are ignored.");
    expect(screen.getByTestId("unknown-roles-note")).not.toHaveTextContent("Choose");
    expect(screen.getByTestId("preset-editor-note")).toHaveTextContent(
      "Repo presets are read-only. gig refuses to duplicate this preset while it contains unknown roles.",
    );
    expect(within(editor()).queryByRole("button", { name: "Apply" })).not.toBeInTheDocument();
    expect(within(editor()).getByRole("button", { name: "Duplicate as custom" })).toBeEnabled();
  });

  it("removes the stale key in one put and focuses the last known CLI", async () => {
    await openLegacyPreset();
    chooseRemove(choice());
    expect(putGigPreset).not.toHaveBeenCalled();
    fireEvent.click(apply());
    await waitFor(() => expect(screen.queryByTestId("unknown-role-row-quick")).not.toBeInTheDocument());
    expect(putGigPreset).toHaveBeenCalledExactlyOnceWith(name, {
      description: definition.description, extends: definition.extends, roles: known,
    });
    expect(control("triage CLI")).toHaveFocus();
  });

  it("moves all saved settings to the chosen target and focuses its CLI", async () => {
    await openLegacyPreset();
    expect(optionTexts(choice())).toContain("Move to fast (replaces its settings)");
    fireEvent.change(choice(), { target: { value: "fast" } });
    expect(putGigPreset).not.toHaveBeenCalled();
    fireEvent.click(apply());
    await waitFor(() => expect(control("fast CLI")).toHaveValue("kimi"));
    expect(putGigPreset).toHaveBeenCalledExactlyOnceWith(name, {
      description: definition.description, extends: definition.extends, roles: { ...known, fast: quick },
    });
    expect(control("fast model")).toHaveValue(SAVED_KIMI_MODEL);
    expect(screen.queryByTestId("unknown-role-row-quick")).not.toBeInTheDocument();
    expect(control("fast CLI")).toHaveFocus();
  });

  it("waits for every choice and disables targets already picked by another row", async () => {
    await openLegacyPreset({ ...definition, roles: { ...definition.roles, retired: { cli: "claude" } } });
    fireEvent.change(choice(), { target: { value: "fast" } });
    expect(apply()).toBeDisabled();
    const other = control("What to do with retired");
    expect(within(other).getByRole("option", { name: /Move to fast/ })).toBeDisabled();
    chooseRemove(other);
    expect(apply()).toBeEnabled();
    fireEvent.click(apply());
    await waitFor(() => expect(screen.queryAllByTestId(/^unknown-role-row-/)).toHaveLength(0));
    expect(putGigPreset).toHaveBeenCalledExactlyOnceWith(name, {
      description: definition.description, extends: definition.extends, roles: { ...known, fast: quick },
    });
  });

  it("keeps the saved values of a re-registered role with a staged removal", async () => {
    await openLegacyPreset({ ...definition, roles: { ...definition.roles, retired: { cli: "claude" } } });
    chooseRemove(choice());
    await refreshRoster([...GIG_ROLES, { name: "quick", source: "registered", by: ["test"], about: "" }]);

    expect(screen.queryByTestId("unknown-role-row-quick")).not.toBeInTheDocument();
    expect(control("quick CLI")).toHaveValue("kimi");
    expect(control("quick model")).toHaveValue(SAVED_KIMI_MODEL);
    chooseRemove(control("What to do with retired"));
    fireEvent.click(apply());
    await waitFor(() => expect(screen.queryByTestId("unknown-role-row-retired")).not.toBeInTheDocument());
    expect(putGigPreset).toHaveBeenCalledTimes(2);
    expect(putGigPreset).toHaveBeenLastCalledWith(name, {
      description: definition.description, extends: definition.extends, roles: definition.roles,
    });
  });

  it("requires a new choice when a staged move's target leaves the roster", async () => {
    await openLegacyPreset();
    fireEvent.change(choice(), { target: { value: "triage" } });
    expect(apply()).toBeEnabled();
    await refreshRoster(GIG_ROLES.filter(({ name }) => name !== "triage"));

    expect(choice()).toHaveValue("");
    expect(apply()).toBeDisabled();
    fireEvent.click(apply());
    expect(putGigPreset).toHaveBeenCalledTimes(1);
    await refreshRoster(GIG_ROLES);
    expect(within(choice()).getByRole("option", { name: "Move to triage" })).toBeInTheDocument();
    expect(choice()).toHaveValue("");
    expect(apply()).toBeDisabled();
  });

  it.each(["Rename", "Duplicate"])("locks preset edits during a pending %s and keeps the staged choice if it fails", async (action) => {
    const mutate = action === "Rename" ? vi.mocked(renameGigPreset) : vi.mocked(duplicateGigPreset);
    let refuse = () => {};
    mutate.mockReturnValue(new Promise((_, reject) => {
      refuse = () => reject(new Error("gig refused the header write"));
    }));
    await openLegacyPreset();
    fireEvent.change(choice(), { target: { value: "fast" } });
    fireEvent.click(within(editor()).getByRole("button", { name: action }));
    fireEvent.change(nameInput(), { target: { value: `${name}-edited` } });
    fireEvent.keyDown(nameInput(), { key: "Enter" });
    await waitFor(() => expect(mutate).toHaveBeenCalledOnce());

    expect(choice()).toBeDisabled();
    expect(apply()).toBeDisabled();
    expect(control("fast CLI")).toBeDisabled();
    fireEvent.click(apply());
    expect(putGigPreset).not.toHaveBeenCalled();

    await act(async () => refuse());
    expect(within(nameForm()).getByRole("alert")).toHaveTextContent("gig refused the header write");
    expect(choice()).toBeEnabled();
    expect(choice()).toHaveValue("fast");
    expect(apply()).toBeEnabled();
  });

  it.each(["roles.quick", "roles.quick.cli", "roles.quick.model", "roles.quick.effort"])(
    "shows a refusal for %s on the unknown row when another role is edited",
    async (field) => {
      const message = `${field}: gig refused this saved role`;
      vi.mocked(putGigPreset).mockRejectedValueOnce(new ApiError(message, 400, undefined, undefined, field));
      await openLegacyPreset();
      fireEvent.change(control("fast CLI"), { target: { value: "claude" } });
      const alert = await within(unknownRow()).findByRole("alert");
      expect(alert).toHaveTextContent(message);
      expect(within(editor()).getAllByRole("alert")).toEqual([alert]);
      expect(control("fast CLI")).toHaveValue("codex");
    },
  );

  it("keeps the chosen move after a refusal naming the target effort", async () => {
    const message = "gig refused the effort";
    vi.mocked(putGigPreset).mockRejectedValueOnce(new ApiError(message, 400, undefined, undefined, "roles.fast.effort"));
    await openLegacyPreset();
    fireEvent.change(choice(), { target: { value: "fast" } });
    fireEvent.click(apply());
    const alert = await within(screen.getByTestId("role-row-fast")).findByRole("alert");
    expect(alert).toHaveTextContent(message);
    expect(alert.closest("td")).toContainElement(control("fast effort"));
    expect(choice()).toHaveValue("fast");
    expect(control("fast CLI")).toHaveValue("codex");
    expect(apply()).toBeEnabled();
  });

  it("shows an unnamed repair refusal beside Apply", async () => {
    vi.mocked(putGigPreset).mockRejectedValueOnce(new Error("gig refused the repair"));
    await openLegacyPreset();
    fireEvent.change(choice(), { target: { value: "fast" } });
    fireEvent.click(apply());
    const alert = await within(editor()).findByRole("alert");
    expect(alert).toHaveTextContent("gig refused the repair");
    expect(alert.closest("td")).toContainElement(apply());
    expect(choice()).toHaveValue("fast");
  });
});

describe("usage note", () => {
  const APPLIES = "A change applies to the next stage dispatched in every tab launched with this preset.";

  it("names the machine default, workspaces, groups and tabs that use the preset", async () => {
    await renderPanel(gigDoc(), {
      servers: [server("default"), server("work", "night-shift")],
      sessionsByServer: new Map([
        [
          "default",
          [
            session("hexokit", "night-shift", [
              { windowId: "@1", name: "main", agentPreset: "night-shift" },
              { windowId: "@2", name: "side", agentPreset: "claude" },
            ]),
            session("other"),
          ],
        ],
      ]),
    });
    choosePreset("night-shift");
    expect(within(editor()).getByTestId("preset-usage-note")).toHaveTextContent(
      `Used by the machine default, workspace work, group hexokit, tab main. ${APPLIES}`,
    );
  });

  it("counts a tab-only binding as used", async () => {
    await renderPanel(gigDoc({ machineDefault: "claude" }), {
      sessionsByServer: new Map([["default", [session("g", undefined, [{ windowId: "@7", name: "scratch", agentPreset: "night-shift" }])]]]),
    });
    choosePreset("night-shift");
    expect(within(editor()).getByTestId("preset-usage-note")).toHaveTextContent(`Used by tab scratch. ${APPLIES}`);
  });

  it("says a preset is not used anywhere yet", async () => {
    await renderPanel(gigDoc({ machineDefault: "claude" }));
    choosePreset("claude-codex");
    expect(within(editor()).getByTestId("preset-usage-note")).toHaveTextContent(`Not used anywhere yet. ${APPLIES}`);
  });
});

describe("name form", () => {
  const openNew = () => fireEvent.click(screen.getByRole("button", { name: "+ New preset" }));

  it("opens focused with the placeholder and a 64-character limit, and disables the New button", async () => {
    await renderPanel();
    openNew();
    expect(screen.getByText("New preset")).toBeInTheDocument();
    expect(nameInput()).toHaveFocus();
    expect(nameInput()).toHaveAttribute("placeholder", "name, e.g. night-shift");
    expect(nameInput()).toHaveAttribute("maxlength", "64");
    expect(screen.getByRole("button", { name: "+ New preset" })).toBeDisabled();
    expect(screen.getByRole("button", { name: "Create" })).toBeInTheDocument();
  });

  it.each([
    ["night shift", "Use letters, digits, - and _ only; no spaces."],
    ["-x", "Use letters, digits, - and _ only; no spaces."],
    ["none", '"none" is reserved; it means no preset.'],
    ["claude", "A preset named claude already exists."],
    ["night-shift", "A preset named night-shift already exists."],
  ])("refuses %j inline and sends nothing", async (name, message) => {
    await renderPanel();
    openNew();
    fireEvent.change(nameInput(), { target: { value: name } });
    fireEvent.change(descInput(), { target: { value: "A description" } });
    fireEvent.click(screen.getByRole("button", { name: "Create" }));
    expect(await screen.findByText(message)).toBeInTheDocument();
    expect(putGigPreset).not.toHaveBeenCalled();
  });

  it("requires a description for a new preset", async () => {
    await renderPanel();
    openNew();
    fireEvent.change(nameInput(), { target: { value: "late-shift" } });
    fireEvent.keyDown(nameInput(), { key: "Enter" });
    expect(await screen.findByText("Add a one-line description; it is shown wherever the preset is picked.")).toBeInTheDocument();
    expect(putGigPreset).not.toHaveBeenCalled();
  });

  it("creates a description-only preset with one put on Enter and opens it", async () => {
    const created = { name: "late-shift", description: "Later", source: "user", default: false };
    vi.mocked(putGigPreset).mockResolvedValue(gigWrite({ presets: [CLAUDE_ROW, CLAUDE_CODEX_ROW, NIGHT_SHIFT_ROW, created] }, { ...DEFINITIONS.solo, ...created }));
    await renderPanel();
    openNew();
    fireEvent.change(nameInput(), { target: { value: "late-shift" } });
    fireEvent.change(descInput(), { target: { value: "Later" } });
    fireEvent.keyDown(descInput(), { key: "Enter" });
    await waitFor(() => expect(putGigPreset).toHaveBeenCalledWith("late-shift", { description: "Later" }));
    await waitFor(() => expect(within(editor()).getByText("late-shift")).toBeInTheDocument());
    expect(control("Description")).toHaveValue("Later");
    expect(showGigPreset).not.toHaveBeenCalledWith("late-shift");
    expect(screen.queryByTestId("preset-name-form")).not.toBeInTheDocument();
  });

  it("shows gig's refusal inline and keeps the form", async () => {
    vi.mocked(putGigPreset).mockRejectedValue(new Error("description: must be a single line"));
    await renderPanel();
    openNew();
    fireEvent.change(nameInput(), { target: { value: "late-shift" } });
    fireEvent.change(descInput(), { target: { value: "a b" } });
    fireEvent.click(screen.getByRole("button", { name: "Create" }));
    expect(await within(screen.getByTestId("preset-name-form")).findByRole("alert")).toHaveTextContent("single line");
    expect(screen.getByTestId("preset-name-form")).toBeInTheDocument();
  });

  it("Escape cancels the form without closing anything else", async () => {
    await renderPanel();
    openNew();
    const outer = vi.fn();
    document.addEventListener("keydown", outer);
    fireEvent.keyDown(nameInput(), { key: "Escape" });
    document.removeEventListener("keydown", outer);
    expect(screen.queryByTestId("preset-name-form")).not.toBeInTheDocument();
    expect(outer).not.toHaveBeenCalled();
    expect(screen.getByRole("button", { name: "+ New preset" })).toBeEnabled();
  });

  it("duplicates a built-in preset in the header with the loaded description and one request", async () => {
    const copy = { ...CLAUDE_CODEX_ROW, name: "claude-codex-copy", source: "user" };
    vi.mocked(duplicateGigPreset).mockResolvedValue(gigWrite(
      { presets: [CLAUDE_ROW, CLAUDE_CODEX_ROW, NIGHT_SHIFT_ROW, copy] },
      { ...DEFINITIONS["claude-codex"], ...copy, editable: true },
    ));
    defineShow({ "claude-codex": { ...DEFINITIONS["claude-codex"], description: "Current description" } });
    await renderPanel();
    choosePreset("claude-codex");
    await editorReady();
    fireEvent.click(within(editor()).getByRole("button", { name: "Duplicate as custom" }));
    expect(screen.getByText("Duplicate claude-codex as")).toBeInTheDocument();
    expect(nameForm()).toHaveAccessibleName("Duplicate claude-codex");
    expect(nameInput()).toHaveValue("claude-codex-copy");
    expect(screen.queryByLabelText("Preset description")).not.toBeInTheDocument();
    fireEvent.click(within(nameForm()).getByRole("button", { name: "Create copy" }));
    await waitFor(() => expect(duplicateGigPreset).toHaveBeenCalledExactlyOnceWith("claude-codex", "claude-codex-copy", "Current description"));
    await waitFor(() => expect(within(editor()).getByText("claude-codex-copy")).toBeInTheDocument());
    expect(within(editor()).getByRole("button", { name: "Rename" })).toBeEnabled();
    expect(showGigPreset).not.toHaveBeenCalledWith("claude-codex-copy");
  });

  it.each([["", "Copy of claude"], ["List description", "List description"]])(
    "duplicates before the definition arrives using the list description %j",
    async (description, expected) => {
      vi.mocked(showGigPreset).mockReturnValue(new Promise(() => {}));
      vi.mocked(duplicateGigPreset).mockRejectedValue(new Error("write refused"));
      await renderPanel(gigDoc({ presets: [{ ...CLAUDE_ROW, description }] }));
      fireEvent.click(within(editor()).getByRole("button", { name: "Duplicate as custom" }));
      expect(nameInput()).toHaveFocus();
      fireEvent.click(within(nameForm()).getByRole("button", { name: "Create copy" }));
      expect(await within(nameForm()).findByRole("alert")).toHaveTextContent("write refused");
      expect(duplicateGigPreset).toHaveBeenCalledExactlyOnceWith("claude", "claude-copy", expected);
    },
  );

  it("reads a fresh definition if an editor opened from a write reply remounts", async () => {
    const copy = { ...CLAUDE_ROW, name: "claude-copy", source: "user" };
    const definition = { ...DEFINITIONS.claude, ...copy, editable: true };
    const presets = [CLAUDE_ROW, CLAUDE_CODEX_ROW, NIGHT_SHIFT_ROW];
    vi.mocked(duplicateGigPreset).mockResolvedValue(gigWrite({ presets: [...presets, copy] }, definition));
    vi.mocked(setGigMachineDefault)
      .mockResolvedValueOnce(gigWrite({ machineDefault: "claude", presets }))
      .mockResolvedValueOnce(gigWrite({ machineDefault: "night-shift", presets: [...presets, copy] }));
    defineShow({ [copy.name]: { ...definition, description: "Current description from gig" } });
    await renderPanel();
    fireEvent.click(within(editor()).getByRole("button", { name: "Duplicate as custom" }));
    fireEvent.click(within(nameForm()).getByRole("button", { name: "Create copy" }));
    await waitFor(() => expect(within(editor()).getByText(copy.name)).toBeVisible());
    expect(control("Description")).toHaveValue(copy.description);
    expect(showGigPreset).not.toHaveBeenCalledWith(copy.name);

    const machineDefault = screen.getByRole("combobox", { name: "Agent preset" });
    fireEvent.change(machineDefault, { target: { value: "claude" } });
    await waitFor(() => expect(screen.queryByTestId("preset-editor")).not.toBeInTheDocument());
    fireEvent.change(machineDefault, { target: { value: "night-shift" } });
    await waitFor(() => expect(control("Description")).toHaveValue("Current description from gig"));
    expect(vi.mocked(showGigPreset).mock.calls.filter(([name]) => name === copy.name)).toHaveLength(1);
  });

  it("Duplicate makes the prefilled name unique", async () => {
    await renderPanel(gigDoc({ presets: [CLAUDE_ROW, { name: "claude-copy", source: "user", description: "d", default: false }] }));
    fireEvent.click(within(editor()).getByRole("button", { name: "Duplicate as custom" }));
    expect(nameInput()).toHaveValue("claude-copy-2");
  });

  it("Rename of a preset in use names every binding, tabs included, and says they follow", async () => {
    await renderPanel(gigDoc(), {
      servers: [server("work", "night-shift")],
      sessionsByServer: new Map([["default", [session("hexokit", "night-shift", [{ windowId: "@1", name: "main", agentPreset: "night-shift" }])]]]),
    });
    choosePreset("night-shift");
    await editorReady();
    fireEvent.click(within(editor()).getByRole("button", { name: "Rename" }));
    expect(nameForm()).toHaveAccessibleName("Rename night-shift");
    expect(within(nameForm()).getByText("Editing")).toBeVisible();
    expect(within(nameForm()).getByText("custom")).toBeVisible();
    expect(nameInput()).toHaveValue("night-shift");
    expect(screen.queryByLabelText("Preset description")).not.toBeInTheDocument();
    expect(screen.getByText(/Used by the machine default, workspace work, group hexokit, tab main; they follow the new name\./)).toBeInTheDocument();
    for (const name of ["Rename", "Duplicate", "Delete"]) {
      expect(within(editor()).queryByRole("button", { name })).not.toBeInTheDocument();
    }
  });

  it("Rename sends one request and opens the renamed preset; the same name just closes", async () => {
    vi.mocked(renameGigPreset).mockResolvedValue(
      gigWrite({ machineDefault: "late-shift", presets: [CLAUDE_ROW, CLAUDE_CODEX_ROW, { ...NIGHT_SHIFT_ROW, name: "late-shift" }] }, { ...DEFINITIONS["night-shift"], name: "late-shift" }),
    );
    await renderPanel();
    choosePreset("night-shift");
    await editorReady();
    fireEvent.click(within(editor()).getByRole("button", { name: "Rename" }));
    fireEvent.keyDown(nameInput(), { key: "Enter" });
    expect(renameGigPreset).not.toHaveBeenCalled();
    expect(screen.queryByTestId("preset-name-form")).not.toBeInTheDocument();

    fireEvent.click(within(editor()).getByRole("button", { name: "Rename" }));
    fireEvent.change(nameInput(), { target: { value: "late-shift" } });
    fireEvent.keyDown(nameInput(), { key: "Enter" });
    await waitFor(() => expect(renameGigPreset).toHaveBeenCalledWith("night-shift", "late-shift"));
    await waitFor(() => expect(within(editor()).getByText("late-shift")).toBeInTheDocument());
    expect(option("late-shift")).toHaveTextContent("default");
    expect(showGigPreset).not.toHaveBeenCalledWith("late-shift");
  });

  it.each([
    { clicked: "night-shift", selected: "late-shift" },
    { clicked: "claude", selected: "claude" },
  ])("keeps $selected selected when Rename finishes after clicking $clicked", async ({ clicked, selected }) => {
    const written = { ...DEFINITIONS["night-shift"], name: "late-shift" };
    const response = gigWrite({ presets: [CLAUDE_ROW, { ...NIGHT_SHIFT_ROW, name: written.name }] }, written);
    let finishWrite = () => {};
    vi.mocked(renameGigPreset).mockReturnValue(new Promise((resolve) => {
      finishWrite = () => resolve(response);
    }));
    const onOpenAddress = vi.fn();
    await renderPanel(gigDoc(), { address: agentPresetAddress("night-shift"), onOpenAddress });
    await editorReady();
    fireEvent.click(within(editor()).getByRole("button", { name: "Rename" }));
    fireEvent.change(nameInput(), { target: { value: written.name } });
    fireEvent.keyDown(nameInput(), { key: "Enter" });
    await waitFor(() => expect(renameGigPreset).toHaveBeenCalledExactlyOnceWith("night-shift", written.name));

    choosePreset(clicked);
    expect(screen.queryByTestId("preset-name-form")).not.toBeInTheDocument();
    expect(option(clicked)).toHaveFocus();
    await act(async () => finishWrite());

    expect(option(selected)).toHaveAttribute("aria-selected", "true");
    expect(editor()).toHaveTextContent(`${selected === "claude" ? "Viewing" : "Editing"} ${selected}`);
    expect(onOpenAddress.mock.calls).toEqual(clicked === "night-shift"
      ? [[agentPresetAddress(clicked), { quiet: true }], [agentPresetAddress(written.name)]]
      : [[agentPresetAddress(clicked), { quiet: true }]]);
  });

  it("a refused or partial rename shows gig's message inline and re-reads the panel", async () => {
    vi.mocked(renameGigPreset).mockRejectedValue(new Error("repoint group hexokit (default) failed: no such session. Already done: rename preset night-shift to late-shift"));
    await renderPanel();
    choosePreset("night-shift");
    await editorReady();
    fireEvent.click(within(editor()).getByRole("button", { name: "Rename" }));
    fireEvent.change(nameInput(), { target: { value: "late-shift" } });
    fireEvent.keyDown(nameInput(), { key: "Enter" });
    expect(await within(screen.getByTestId("preset-name-form")).findByRole("alert")).toHaveTextContent("Already done");
    await waitFor(() => expect(getGigPresets).toHaveBeenCalledTimes(2));
  });

  it("validates Rename and restores the appropriate trigger after Escape or Cancel", async () => {
    await renderPanel(gigDoc(), { address: agentPresetAddress("night-shift") });
    await editorReady();
    fireEvent.click(within(editor()).getByRole("button", { name: "Rename" }));
    expect(nameInput().selectionStart).toBe(0);
    expect(nameInput().selectionEnd).toBe("night-shift".length);
    fireEvent.change(nameInput(), { target: { value: "has spaces" } });
    fireEvent.click(within(nameForm()).getByRole("button", { name: "Save" }));
    expect(within(nameForm()).getByRole("alert")).toHaveTextContent("no spaces");
    expect(renameGigPreset).not.toHaveBeenCalled();
    fireEvent.keyDown(nameInput(), { key: "Escape" });
    expect(within(editor()).getByRole("button", { name: "Rename" })).toHaveFocus();

    fireEvent.click(within(editor()).getByRole("button", { name: "Duplicate" }));
    fireEvent.click(within(nameForm()).getByRole("button", { name: "Cancel" }));
    expect(within(editor()).getByRole("button", { name: "Duplicate" })).toHaveFocus();
  });
});

describe("delete confirm", () => {
  it("asks first, naming every binding including tabs, and says their choice is cleared", async () => {
    await renderPanel(gigDoc(), {
      servers: [server("work", "night-shift")],
      sessionsByServer: new Map([["default", [session("hexokit", "night-shift", [{ windowId: "@1", name: "main", agentPreset: "night-shift" }])]]]),
    });
    choosePreset("night-shift");
    await editorReady();
    fireEvent.click(within(editor()).getByRole("button", { name: "Delete" }));
    const confirm = screen.getByRole("alertdialog", { name: "Delete preset" });
    expect(confirm).toHaveTextContent("Delete night-shift?");
    expect(confirm).toHaveTextContent("It is used by the machine default, workspace work, group hexokit, tab main.");
    expect(confirm).toHaveTextContent(/cleared/);
    expect(deleteGigPreset).not.toHaveBeenCalled();
    fireEvent.click(within(confirm).getByRole("button", { name: "Cancel" }));
    expect(screen.queryByRole("alertdialog")).not.toBeInTheDocument();
  });

  it("deletes an unused preset in one request and selects the first remaining", async () => {
    vi.mocked(deleteGigPreset).mockResolvedValue(gigWrite());
    await renderPanel(gigDoc({ presets: [CLAUDE_ROW, CLAUDE_CODEX_ROW, NIGHT_SHIFT_ROW, SOLO_ROW] }));
    choosePreset("solo");
    await editorReady();
    fireEvent.click(within(editor()).getByRole("button", { name: "Delete" }));
    const confirm = screen.getByRole("alertdialog", { name: "Delete preset" });
    expect(confirm).toHaveTextContent("Delete solo?");
    expect(confirm).not.toHaveTextContent("It is used by");
    fireEvent.click(within(confirm).getByRole("button", { name: "Delete" }));
    await waitFor(() => expect(deleteGigPreset).toHaveBeenCalledWith("solo"));
    await waitFor(() => expect(option("solo")).toBeNull());
    expect(option("claude")).toHaveAttribute("aria-selected", "true");
    expect(screen.queryByRole("alertdialog")).not.toBeInTheDocument();
  });

  it("a refused delete shows gig's message in the confirm and re-reads the panel", async () => {
    vi.mocked(deleteGigPreset).mockRejectedValue(new Error("clear tab @1 (default) failed: tmux refused"));
    await renderPanel();
    choosePreset("night-shift");
    await editorReady();
    fireEvent.click(within(editor()).getByRole("button", { name: "Delete" }));
    fireEvent.click(within(screen.getByRole("alertdialog")).getByRole("button", { name: "Delete" }));
    expect(await within(screen.getByRole("alertdialog")).findByRole("alert")).toHaveTextContent("tmux refused");
    await waitFor(() => expect(getGigPresets).toHaveBeenCalledTimes(2));
  });

  it("Escape cancels the confirm", async () => {
    await renderPanel();
    choosePreset("night-shift");
    await editorReady();
    fireEvent.click(within(editor()).getByRole("button", { name: "Delete" }));
    fireEvent.keyDown(screen.getByRole("alertdialog"), { key: "Escape" });
    expect(screen.queryByRole("alertdialog")).not.toBeInTheDocument();
  });
});

describe("palette intents", () => {
  it("returns focus to Rename when its still-loading definition enables the trigger", async () => {
    let finishRead: (definition: GigPresetDefinition) => void = () => {};
    vi.mocked(showGigPreset).mockReturnValue(new Promise((resolve) => { finishRead = resolve; }));
    requestPresetsIntent({ action: "rename", name: "night-shift" });
    await renderPanel(gigDoc(), { address: agentPresetAddress("night-shift") });
    // Mount-time focus lands in a passive effect after the commit renderPanel waits on.
    await waitFor(() => expect(nameInput()).toHaveFocus());
    fireEvent.keyDown(nameInput(), { key: "Escape" });
    const rename = within(editor()).getByRole("button", { name: "Rename" });
    expect(rename).toBeDisabled();
    await act(async () => finishRead(DEFINITIONS["night-shift"]));
    expect(rename).toHaveFocus();
  });

  it("the presets/new address opens the New form on mount", async () => {
    await renderPanel(gigDoc(), { address: SETTINGS_PLACES.newAgentPreset });
    expect(screen.getByText("New preset")).toBeInTheDocument();
    // Mount-time focus lands in a passive effect after the commit renderPanel waits on.
    await waitFor(() => expect(nameInput()).toHaveFocus());
  });

  it("opens Duplicate, Rename and Delete for the named preset", async () => {
    // The palette opens the preset's address and records the one-shot intent.
    requestPresetsIntent({ action: "rename", name: "night-shift" });
    await renderPanel(gigDoc(), { address: agentPresetAddress("night-shift") });
    expect(nameForm()).toHaveAccessibleName("Rename night-shift");
    expect(option("night-shift")).toHaveAttribute("aria-selected", "true");

    act(() => requestPresetsIntent({ action: "delete", name: "night-shift" }));
    expect(await screen.findByRole("alertdialog", { name: "Delete preset" })).toBeInTheDocument();
    expect(screen.queryByTestId("preset-name-form")).not.toBeInTheDocument();

    act(() => {
      navigate(agentPresetAddress("claude-codex"));
      requestPresetsIntent({ action: "duplicate", name: "claude-codex" });
    });
    expect(await screen.findByText("Duplicate claude-codex as")).toBeInTheDocument();
  });

  it("starting Duplicate from the New form moves to the preset's address and shows only its form", async () => {
    const onOpenAddress = vi.fn();
    await renderPanel(gigDoc(), { address: SETTINGS_PLACES.newAgentPreset, onOpenAddress });
    expect(screen.getByText("New preset")).toBeInTheDocument();
    fireEvent.click(within(editor()).getByRole("button", { name: "Duplicate as custom" }));
    expect(onOpenAddress).toHaveBeenLastCalledWith(agentPresetAddress("claude"));
    expect(await screen.findByText("Duplicate claude as")).toBeInTheDocument();
    expect(screen.queryByText("New preset")).not.toBeInTheDocument();
    expect(screen.getAllByTestId("preset-name-form")).toHaveLength(1);
  });

  it("a named address selects the editor and choosing another preset updates the address", async () => {
    const onOpenAddress = vi.fn();
    await renderPanel(gigDoc(), {
      address: agentPresetAddress("night-shift"),
      onOpenAddress,
    });
    expect(option("night-shift")).toHaveAttribute("aria-selected", "true");
    choosePreset("claude-codex");
    expect(onOpenAddress).toHaveBeenCalledWith(agentPresetAddress("claude-codex"), { quiet: true });
    expect(option("claude-codex")).toHaveFocus();
  });

  it("an unknown preset name resolves to the generic list without selecting an editor", async () => {
    await renderPanel(gigDoc(), { address: agentPresetAddress("not-a-preset") });
    expect(screen.queryByTestId("preset-editor")).not.toBeInTheDocument();
    expect(option("claude")).toHaveAttribute("aria-selected", "false");
    expect(option("claude")).toHaveAttribute("tabindex", "0");
  });

  it("ignores an intent naming a preset that is not listed", async () => {
    requestPresetsIntent({ action: "rename", name: "gone" });
    await renderPanel(gigDoc(), { address: agentPresetAddress("gone") });
    expect(screen.queryByTestId("preset-name-form")).not.toBeInTheDocument();
  });
});
