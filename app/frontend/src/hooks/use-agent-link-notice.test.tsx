import { act, fireEvent, render, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import { ToastProvider } from "@/components/toast";
import { StandaloneSessionContextProvider, type OpenURLNotice } from "@/contexts/session-context";
import type { TopBarSlot } from "@/contexts/top-bar-slot-context";
import { useAgentLinkNotice } from "./use-agent-link-notice";

const { navigate } = vi.hoisted(() => ({ navigate: vi.fn() }));
vi.mock("@tanstack/react-router", () => ({ useNavigate: () => navigate }));

const link: OpenURLNotice = {
  server: "work",
  windowId: "@12",
  tabName: "Agent workspace",
  host: "example.test",
};

function mount(currentWindow: string, slot?: TopBarSlot) {
  let receive: ((notice: OpenURLNotice) => void) | undefined;
  const unsubscribe = vi.fn();
  function Probe() {
    const action = useAgentLinkNotice("work", currentWindow, slot);
    return action && <button onClick={action.onSelect}>{action.label}</button>;
  }
  const view = render(
    <StandaloneSessionContextProvider value={{
      subscribeOpenURL: (handler) => {
        receive = handler;
        return unsubscribe;
      },
    }}>
      <ToastProvider><Probe /></ToastProvider>
    </StandaloneSessionContextProvider>,
  );
  return { emit: (notice: OpenURLNotice) => act(() => receive?.(notice)), unsubscribe, ...view };
}

describe("agent link notice", () => {
  it("shares a destination between the Show toast button and palette action", () => {
    navigate.mockClear();
    const view = mount("@8");
    expect(screen.queryByText("Link: Show last agent link")).toBeNull();
    view.emit(link);
    expect(screen.getByText("Agent opened example.test in Agent workspace")).toBeVisible();
    fireEvent.click(screen.getByRole("button", { name: /^Show$/ }));
    fireEvent.click(screen.getByRole("button", { name: "Link: Show last agent link" }));
    const destination = { to: "/$server/$window", params: { server: "work", window: "@12" }, search: {} };
    expect(navigate.mock.calls).toEqual([[destination], [destination]]);
    view.unmount();
    expect(view.unsubscribe).toHaveBeenCalledOnce();
  });

  it("uses the existing tab switcher to follow a same-server link", () => {
    navigate.mockClear();
    const onNavigate = vi.fn();
    const view = mount("@8", {
      server: "work",
      sessions: [],
      currentSession: null,
      currentWindow: null,
      sessionName: "",
      windowName: "",
      sidebarOpen: false,
      onToggleSidebar: vi.fn(),
      onNavigate,
    });
    view.emit(link);
    fireEvent.click(screen.getByRole("button", { name: /^Show$/ }));
    expect(onNavigate).toHaveBeenCalledWith("@12");
    expect(navigate).not.toHaveBeenCalled();
    view.unmount();
  });

  it("leaves the calling tab quiet unless its web strip is full", () => {
    const view = mount("@12");
    view.emit(link);
    expect(screen.queryByText("Agent opened example.test in Agent workspace")).toBeNull();
    view.emit({ ...link, fullUrl: "https://example.test/report" });
    expect(screen.getByText(/Web strip is full.*https:\/\/example.test\/report/)).toBeVisible();
    view.unmount();
  });
});
