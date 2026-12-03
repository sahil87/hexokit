import { describe, it, expect, afterEach, vi } from "vitest";
import { render, screen, fireEvent, cleanup, waitFor, act } from "@testing-library/react";
import { useState } from "react";
import { SettingsDialogProvider, useSettingsDialog } from "./settings-dialog-context";
import { getQuakeMachineState, setQuakeMachineState } from "@/lib/quake-terminal";

let mockSearch: Record<string, unknown> = {};
let mockSetSearch: ((next: Record<string, unknown>) => void) | undefined;
let entries: Record<string, unknown>[] = [];
let entryIndex = 0;
const mockNavigate = vi.fn();

vi.mock("@tanstack/react-router", () => ({
  useNavigate: () => mockNavigate,
  useSearch: () => {
    const [search, setSearch] = useState(mockSearch);
    mockSetSearch = setSearch;
    return search;
  },
}));

function Probe() {
  const { isOpen, activeTab, serializedAddress, openSettings, closeSettings, setActiveTab } = useSettingsDialog();
  return (
    <div>
      <span data-testid="state">{isOpen ? "open" : "closed"}</span>
      <span data-testid="tab">{activeTab}</span>
      <span data-testid="address">{serializedAddress}</span>
      <button onClick={() => openSettings()}>open</button>
      <button onClick={() => openSettings("shortcuts")}>open-shortcuts</button>
      <button onClick={() => openSettings("appearance")}>open-appearance</button>
      <button onClick={() => openSettings({ tab: "agents", section: "presets", item: "one" })}>open-named</button>
      <button onClick={() => setActiveTab("shortcuts")}>tab-shortcuts</button>
      <button onClick={closeSettings}>close</button>
    </div>
  );
}

function query(entry: string): Record<string, unknown> {
  const output: Record<string, unknown> = {};
  for (const [key, value] of new URLSearchParams(entry.split("?")[1] ?? "")) output[key] = value;
  return output;
}

function renderAt(initialEntry = "/") {
  mockSearch = query(initialEntry);
  mockSetSearch = undefined;
  entries = [mockSearch];
  entryIndex = 0;
  mockNavigate.mockReset();
  mockNavigate.mockImplementation((options: {
    replace?: boolean;
    search: Record<string, unknown> | ((previous: Record<string, unknown>) => Record<string, unknown>);
  }) => {
    const next = typeof options.search === "function" ? options.search(mockSearch) : options.search;
    mockSearch = next;
    if (options.replace) {
      entries[entryIndex] = next;
    } else {
      entries = [...entries.slice(0, entryIndex + 1), next];
      entryIndex++;
    }
    mockSetSearch?.(next);
  });
  render(
    <SettingsDialogProvider>
      <Probe />
    </SettingsDialogProvider>,
  );
}

function back() {
  entryIndex = Math.max(0, entryIndex - 1);
  mockSearch = entries[entryIndex];
  mockSetSearch?.(mockSearch);
}

afterEach(() => {
  cleanup();
  setQuakeMachineState("rest");
});

describe("SettingsDialogContext URL adapter", () => {
  it("opens General with a push, preserves unrelated search, and Back closes", async () => {
    renderAt("/?view=web");
    expect(screen.getByTestId("state").textContent).toBe("closed");

    fireEvent.click(screen.getByRole("button", { name: "open" }));
    await waitFor(() => expect(screen.getByTestId("state").textContent).toBe("open"));
    expect(mockSearch).toEqual({ view: "web", settings: "general" });

    fireEvent.click(screen.getByRole("button", { name: "open-named" }));
    await waitFor(() => expect(screen.getByTestId("address").textContent).toBe("agents/presets/one"));
    expect(mockSearch).toEqual({ view: "web", settings: "agents/presets/one" });

    act(back);
    await waitFor(() => expect(screen.getByTestId("state").textContent).toBe("closed"));
    expect(mockSearch).toEqual({ view: "web" });
  });

  it("a tab-less open while already open is a location-preserving no-op", async () => {
    renderAt("/?settings=appearance");
    expect(screen.getByTestId("tab").textContent).toBe("appearance");
    fireEvent.click(screen.getByRole("button", { name: "open" }));
    await waitFor(() => expect(screen.getByTestId("address").textContent).toBe("appearance"));
    expect(mockNavigate).not.toHaveBeenCalled();
  });

  it("replaces in-place tab changes and close rather than adding history entries", async () => {
    renderAt("/?settings=general");
    const initialLength = entries.length;
    fireEvent.click(screen.getByRole("button", { name: "tab-shortcuts" }));
    await waitFor(() => expect(screen.getByTestId("tab").textContent).toBe("shortcuts"));
    expect(entries).toHaveLength(initialLength);

    fireEvent.click(screen.getByRole("button", { name: "close" }));
    await waitFor(() => expect(screen.getByTestId("state").textContent).toBe("closed"));
    expect(mockSearch).toEqual({});
    expect(entries).toHaveLength(initialLength);
  });

  it("a deep-linked load opens at the serialized address", () => {
    renderAt("/?settings=agents/presets/night-shift");
    expect(screen.getByTestId("state").textContent).toBe("open");
    expect(screen.getByTestId("tab").textContent).toBe("agents");
    expect(screen.getByTestId("address").textContent).toBe("agents/presets/night-shift");
  });

  it("an unknown tab normalizes to General", () => {
    renderAt("/?settings=bogus");
    expect(screen.getByTestId("tab").textContent).toBe("general");
  });

  it("opening rests the quake drawer but an in-place move does not reopen it", async () => {
    setQuakeMachineState("open");
    renderAt("/");
    fireEvent.click(screen.getByRole("button", { name: "open-appearance" }));
    await waitFor(() => expect(screen.getByTestId("address").textContent).toBe("appearance"));
    expect(getQuakeMachineState()).toBe("rest");
    setQuakeMachineState("open");
    fireEvent.click(screen.getByRole("button", { name: "open-named" }));
    await waitFor(() => expect(screen.getByTestId("address").textContent).toBe("agents/presets/one"));
    expect(getQuakeMachineState()).toBe("open");
  });

  it("useSettingsDialog is inert outside the provider for isolated controls", () => {
    mockNavigate.mockReset();
    render(<Probe />);
    expect(screen.getByTestId("state").textContent).toBe("closed");
    expect(screen.getByTestId("tab").textContent).toBe("general");
    fireEvent.click(screen.getByRole("button", { name: "open" }));
    expect(mockNavigate).not.toHaveBeenCalled();
  });
});
