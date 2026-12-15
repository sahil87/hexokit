import { useLayoutEffect } from "react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { act, cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import {
  createMemoryHistory,
  createRootRoute,
  createRoute,
  createRouter,
  Outlet,
  RouterProvider,
} from "@tanstack/react-router";
import { SettingsDialogProvider, useSettingsDialog } from "./settings-dialog-context";
import { getQuakeMachineState, setQuakeMachineState } from "@/lib/quake-terminal";
import { agentPresetAddress, SETTINGS_PLACES, validateAppLayoutSearch } from "@/lib/settings-address";

const cancelArrival = vi.fn();

function Probe() {
  const { isOpen, activeTab, serializedAddress, arrival, quietAddress, cancelArrivalRef, openSettings, closeSettings, setActiveTab } = useSettingsDialog();
  useLayoutEffect(() => {
    cancelArrivalRef.current = cancelArrival;
    return () => { cancelArrivalRef.current = null; };
  }, [cancelArrivalRef]);
  return (
    <div>
      <span data-testid="state">{isOpen ? "open" : "closed"}</span>
      <span data-testid="tab">{activeTab}</span>
      <span data-testid="address">{serializedAddress}</span>
      <span data-testid="arrival">{arrival}</span>
      <span data-testid="quiet-address">{quietAddress.current}</span>
      <button onClick={() => openSettings()}>open</button>
      <button onClick={() => openSettings(agentPresetAddress("one"))}>open-named</button>
      <button onClick={() => openSettings(agentPresetAddress("one"), { quiet: true })}>select-named</button>
      <button onClick={() => setActiveTab(SETTINGS_PLACES.shortcuts.tab)}>tab-shortcuts</button>
      <button onClick={closeSettings}>close</button>
    </div>
  );
}

const root = createRootRoute();
const layout = createRoute({
  getParentRoute: () => root,
  id: "app-layout",
  validateSearch: validateAppLayoutSearch,
  component: () => <SettingsDialogProvider><Probe /><Outlet /></SettingsDialogProvider>,
  notFoundComponent: () => <p>Not Found</p>,
});
const index = createRoute({ getParentRoute: () => layout, path: "/" });
const board = createRoute({ getParentRoute: () => layout, path: "/board/$name" });
const routeTree = root.addChildren([layout.addChildren([index, board])]);

async function renderAt(initialEntry = "/") {
  const history = createMemoryHistory({ initialEntries: [initialEntry] });
  const router = createRouter({ routeTree, history });
  render(<RouterProvider router={router} />);
  await screen.findByTestId("state");
  return { history, router };
}

function click(name: string) {
  fireEvent.click(screen.getByRole("button", { name }));
}

afterEach(() => {
  cleanup();
  cancelArrival.mockClear();
  setQuakeMachineState("rest");
  delete window.runkitShell;
});

describe("SettingsDialogContext URL adapter", () => {
  it("cancels the showing address's arrival without changing the location or arrival counter", async () => {
    const { history, router } = await renderAt("/?settings=agents/preset/one");
    const location = router.state.location;
    expect(cancelArrival).not.toHaveBeenCalled();

    click("select-named");
    expect(cancelArrival).toHaveBeenCalledOnce();
    expect(router.state.location).toBe(location);
    expect(history.length).toBe(1);
    expect(screen.getByTestId("arrival")).toHaveTextContent("0");
  });

  it("replaces quietly and only reruns the arrival for an explicit re-request", async () => {
    const { history, router } = await renderAt("/?settings=agents/preset/two");
    click("select-named");
    await waitFor(() => expect(screen.getByTestId("address")).toHaveTextContent("agents/preset/one"));
    expect(history.length).toBe(1);
    expect(screen.getByTestId("arrival")).toHaveTextContent("0");
    expect(screen.getByTestId("quiet-address")).toHaveTextContent("agents/preset/one");

    const location = router.state.location;
    click("select-named");
    expect(router.state.location).toBe(location);
    expect(screen.getByTestId("arrival")).toHaveTextContent("0");

    click("open-named");
    expect(screen.getByTestId("arrival")).toHaveTextContent("1");
    expect(screen.getByTestId("quiet-address")).toBeEmptyDOMElement();
  });

  it("opens normally if closed and forgets a quiet selection on Back and Forward", async () => {
    const { history } = await renderAt();
    click("select-named");
    await waitFor(() => expect(screen.getByTestId("state")).toHaveTextContent("open"));
    expect(screen.getByTestId("quiet-address")).toBeEmptyDOMElement();
    expect(history.length).toBe(2);

    act(() => history.replace("/?settings=agents/preset/two"));
    await waitFor(() => expect(screen.getByTestId("address")).toHaveTextContent("agents/preset/two"));
    click("select-named");
    await waitFor(() => expect(screen.getByTestId("quiet-address")).toHaveTextContent("agents/preset/one"));
    act(() => history.back());
    await waitFor(() => expect(screen.getByTestId("state")).toHaveTextContent("closed"));
    act(() => history.forward());
    await waitFor(() => expect(screen.getByTestId("address")).toHaveTextContent("agents/preset/one"));
    expect(screen.getByTestId("quiet-address")).toBeEmptyDOMElement();
  });

  it("pushes on open, replaces in-place updates, and preserves unrelated search on Back", async () => {
    const { history, router } = await renderAt("/?view=web");
    expect(screen.getByTestId("state")).toHaveTextContent("closed");
    click("open");
    await waitFor(() => expect(router.state.location.search).toEqual({ view: "web", settings: "general" }));

    click("open-named");
    await waitFor(() => expect(screen.getByTestId("address")).toHaveTextContent("agents/preset/one"));
    expect(router.state.location.search).toEqual({ view: "web", settings: "agents/preset/one" });

    act(() => history.back());
    await waitFor(() => expect(screen.getByTestId("state")).toHaveTextContent("closed"));
    expect(router.state.location.search).toEqual({ view: "web" });
  });

  it("keeps the current location on tab-less open and replaces on tab change and close", async () => {
    const { history, router } = await renderAt("/?settings=appearance");
    click("open");
    expect(screen.getByTestId("address")).toHaveTextContent("appearance");

    click("tab-shortcuts");
    await waitFor(() => expect(screen.getByTestId("tab")).toHaveTextContent("shortcuts"));
    expect(history.length).toBe(1);
    click("close");
    await waitFor(() => expect(screen.getByTestId("state")).toHaveTextContent("closed"));
    expect(router.state.location.search).toEqual({});
    expect(history.length).toBe(1);
  });

  it.each(["bogus", "123", "false", "null"])("opens a literal settings=%s on General", async (value) => {
    await renderAt(`/?settings=${value}`);
    expect(screen.getByTestId("state")).toHaveTextContent("open");
    expect(screen.getByTestId("tab")).toHaveTextContent("general");
  });

  it("preserves the fuzzy Not Found pathname, hash and independent keys throughout", async () => {
    const { router } = await renderAt("/board/x/y?keep=yes#marker");
    const checkLocation = (settings: string | undefined) => {
      expect(router.state.location).toMatchObject({ pathname: "/board/x/y", hash: "marker" });
      expect(router.state.location.search).toEqual({ keep: "yes", ...(settings && { settings }) });
    };
    checkLocation(undefined);
    click("open");
    await waitFor(() => checkLocation("general"));
    click("tab-shortcuts");
    await waitFor(() => checkLocation("shortcuts"));
    click("close");
    await waitFor(() => checkLocation(undefined));
  });

  it.each(["back", "forward"] as const)("rests the quake drawer when %s reopens Settings", async (direction) => {
    const { history } = await renderAt("/");
    setQuakeMachineState("open");
    click("open");
    await waitFor(() => expect(screen.getByTestId("state")).toHaveTextContent("open"));
    expect(getQuakeMachineState()).toBe("rest");

    if (direction === "back") {
      act(() => history.push("/"));
    } else {
      act(() => history.back());
    }
    await waitFor(() => expect(screen.getByTestId("state")).toHaveTextContent("closed"));
    setQuakeMachineState("open");
    act(() => history[direction]());
    await waitFor(() => expect(screen.getByTestId("state")).toHaveTextContent("open"));
    expect(getQuakeMachineState()).toBe("rest");
  });

  it("underlies isolated controls with an inert default", () => {
    render(<Probe />);
    click("open");
    expect(screen.getByTestId("state")).toHaveTextContent("closed");
  });

  it("opens Settings -> Hosts in place when desktop shell emits hosts:open-settings (including legacy remote)", async () => {
    let listener: ((payload: unknown) => void) | null = null;
    window.runkitShell = {
      version: "1.0.0",
      platform: "darwin",
      hosts: {
        list: async () => ({ ok: true, hosts: [] }),
        add: async () => ({ ok: false, error: "unused" }),
        remove: async () => ({ ok: true }),
        switch: async () => ({ ok: true }),
        probe: async () => ({ ok: false, error: "unused" }),
        check: async () => ({ ok: true, results: [] }),
        onOpenSettings: (cb: (payload: unknown) => void) => {
          listener = cb;
          return () => {
            listener = null;
          };
        },
      },
    };

    const { router } = await renderAt("/board/ops?keep=yes");
    expect(screen.getByTestId("state")).toHaveTextContent("closed");
    expect(listener).not.toBeNull();

    // Invalid tab payload is ignored.
    act(() => listener?.({ tab: "nonexistent" }));
    expect(screen.getByTestId("state")).toHaveTextContent("closed");

    // Legacy { tab: "remote" } normalizes to Hosts while keeping pathname and other search params.
    act(() => listener?.({ tab: "remote" }));
    await waitFor(() => expect(screen.getByTestId("state")).toHaveTextContent("open"));
    expect(screen.getByTestId("tab")).toHaveTextContent("hosts");
    expect(router.state.location.pathname).toBe("/board/ops");
    expect(router.state.location.search).toEqual({ keep: "yes", settings: "hosts" });
  });
});
