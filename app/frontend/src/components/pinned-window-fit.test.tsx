import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { fitWindow } from "@/api/client";
import { ToastProvider } from "@/components/toast";
import { buildFitWindowActions, PinnedWindowFit } from "./pinned-window-fit";

vi.mock("@/api/client", () => ({ fitWindow: vi.fn() }));

const pinned = { sizePinned: true, width: 200, height: 50 };
const grid = { cols: 57, rows: 43, rowsWithoutNotice: 43 };
const fitName = "Remove the size pin so this tab follows its viewers";

function mount(window: Parameters<typeof PinnedWindowFit>[0]["window"], view: typeof grid | null = grid) {
  return render(
    <PinnedWindowFit server="test-server" windowId="@7" window={window} grid={view} />,
    { wrapper: ToastProvider },
  );
}

afterEach(() => {
  cleanup();
  vi.resetAllMocks();
});

describe("Pinned window notice", () => {
  it.each([
    { name: "larger pinned window", window: pinned, view: grid, shown: true },
    { name: "smaller pinned window", window: { ...pinned, width: 40, height: 20 }, view: grid, shown: true },
    { name: "unpinned window", window: { ...pinned, sizePinned: false }, view: grid, shown: false },
    { name: "matching pinned window", window: { ...pinned, width: 57, height: 42 }, view: grid, shown: false },
    { name: "matching the grid after the notice shrinks it", window: { ...pinned, width: 57, height: 39 },
      view: { ...grid, rows: 40 }, shown: true },
    { name: "matching the full tile with a notice showing", window: { ...pinned, width: 57, height: 42 },
      view: { ...grid, rows: 40 }, shown: false },
    { name: "no grid", window: pinned, view: null, shown: false },
    { name: "unknown window size", window: { sizePinned: true }, view: grid, shown: false },
  ])("shows the action as expected for $name", ({ window, view, shown }) => {
    mount(window, view);
    expect(screen.queryByRole("button", { name: fitName }) !== null).toBe(shown);
  });

  it("posts once while pending and waits for the unpinned snapshot", async () => {
    let finishFit!: (result: { ok: boolean }) => void;
    vi.mocked(fitWindow).mockReturnValue(new Promise((resolve) => { finishFit = resolve; }));
    const { rerender } = mount(pinned);
    expect(screen.getByText("Pinned 200×50")).toBeInTheDocument();
    expect(screen.getByText("· this view 57×43")).toBeInTheDocument();
    const fit = screen.getByRole("button", { name: fitName });
    fireEvent.click(fit);
    expect(fit).toBeDisabled();
    fireEvent.click(fit);
    expect(fitWindow).toHaveBeenCalledExactlyOnceWith("test-server", "@7");

    finishFit({ ok: true });
    await waitFor(() => expect(fit).toBeEnabled());
    rerender(<PinnedWindowFit server="test-server" windowId="@7" window={{ ...pinned, sizePinned: false }} grid={grid} />);
    expect(fit).not.toBeInTheDocument();
  });

  it("shows the error and keeps Fit available after a rejection", async () => {
    vi.mocked(fitWindow).mockRejectedValue(new Error("No such window"));
    mount(pinned);
    const fit = screen.getByRole("button", { name: fitName });
    fireEvent.click(fit);
    expect(await screen.findByRole("alert")).toHaveTextContent("No such window");
    expect(fit).toBeEnabled();
  });
});

describe("Fit palette action", () => {
  it("lists Fit only for a pinned current window and targets that window on selection", () => {
    const onFit = vi.fn();
    expect(buildFitWindowActions(null, onFit)).toEqual([]);
    expect(buildFitWindowActions({ windowId: "@7" }, onFit)).toEqual([]);
    expect(buildFitWindowActions({ windowId: "@7", sizePinned: false }, onFit)).toEqual([]);

    const actions = buildFitWindowActions({ windowId: "@7", sizePinned: true }, onFit);
    expect(actions).toHaveLength(1);
    expect(actions[0]).toMatchObject({ id: "window-fit-size", label: "Tab: Fit to Viewers" });
    actions[0].onSelect();
    expect(onFit).toHaveBeenCalledExactlyOnceWith("@7");
  });
});
