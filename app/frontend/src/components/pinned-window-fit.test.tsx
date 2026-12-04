import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { fitWindow } from "@/api/client";
import { ToastProvider } from "@/components/toast";
import { buildFitWindowActions, PinnedWindowFit } from "./pinned-window-fit";

vi.mock("@/api/client", () => ({ fitWindow: vi.fn() }));

const pinned = { sizePinned: true, width: 200, height: 50 };
const grid = { cols: 57, rows: 43 };
const fitName = "Fit to viewers";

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
    { name: "larger pinned window", window: pinned, shown: true },
    { name: "smaller pinned window", window: { ...pinned, width: 40, height: 20 }, shown: true },
    { name: "matching pinned window", window: { ...pinned, width: grid.cols, height: grid.rows }, shown: true },
    { name: "unpinned window", window: { ...pinned, sizePinned: false }, shown: false },
    { name: "unknown width", window: { ...pinned, width: undefined }, shown: false },
    { name: "unknown height", window: { ...pinned, height: undefined }, shown: false },
    { name: "nonpositive dimensions", window: { ...pinned, width: 0, height: -1 }, shown: false },
  ])("shows the action as expected for $name", ({ window, shown }) => {
    mount(window);
    expect(screen.queryByRole("button", { name: fitName }) !== null).toBe(shown);
  });

  it("shows Fit and the pinned dimensions while the view grid is unknown", () => {
    mount(pinned, null);
    expect(screen.getByText("Pinned 200×50")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: fitName })).toBeEnabled();
    expect(screen.queryByText(/this view/)).not.toBeInTheDocument();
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
