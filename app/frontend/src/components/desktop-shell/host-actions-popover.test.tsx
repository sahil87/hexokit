import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { act, cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { HostActionsPopover } from "./host-actions-popover";
import { InstanceAccentValueProvider } from "@/contexts/instance-accent-context";
import type { InstanceAccent } from "@/contexts/instance-accent-context";
import { ThemeProvider } from "@/contexts/theme-context";
import { ToastProvider } from "@/components/toast";
import { hostColorCell } from "@/lib/host-colors";
import type { ShellServer } from "@/lib/shell";

vi.mock("@/api/client", () => ({
  getThemePreference: vi.fn().mockRejectedValue(new Error("no API in test")),
  setThemePreference: vi.fn().mockResolvedValue(undefined),
}));

const servers: ShellServer[] = [
  { id: "a", name: "studio", url: "http://a:3000", active: true },
  { id: "b", name: "lab", url: "http://b:3000", active: false, accentColor: hostColorCell("blue-2")!.hex },
];

function bridge({ rename = true, remove = true } = {}) {
  const calls = {
    list: vi.fn(() => Promise.resolve({ ok: true, servers })),
    switch: vi.fn(() => Promise.resolve({ ok: true })),
    rename: vi.fn(() => Promise.resolve({ ok: true })),
    setUrl: vi.fn(() => Promise.resolve({ ok: true })),
    remove: vi.fn(() => Promise.resolve({ ok: true })),
    removeConfirmed: vi.fn(() => Promise.resolve({ ok: true })),
  };
  window.runkitShell = {
    version: "1.2.3",
    platform: "linux",
    servers: {
      list: calls.list,
      switch: calls.switch,
      ...(rename ? { rename: calls.rename, setUrl: calls.setUrl } : {}),
      ...(remove ? { removeConfirmed: calls.removeConfirmed } : {}),
    },
  };
  return calls;
}

function renderPopover({
  accent = {},
  initialAction,
  onClose = vi.fn(),
}: {
  accent?: Partial<InstanceAccent>;
  initialAction?: "edit" | "remove";
  onClose?: () => void;
} = {}) {
  const setColor = vi.fn();
  const setServers = vi.fn();
  const fetchServers = vi.fn();
  const value: InstanceAccent = {
    color: "blue-2",
    isExplicit: true,
    stripeHex: hostColorCell("blue-2")!.hex,
    washHex: null,
    titlebarHex: null,
    setColor,
    ...accent,
  };
  render(
    <ThemeProvider>
      <ToastProvider>
        <InstanceAccentValueProvider value={value}>
          <HostActionsPopover
            servers={servers}
            setServers={setServers}
            fetchServers={fetchServers}
            platform="linux"
            anchorLeft={24}
            initialAction={initialAction}
            onClose={onClose}
          />
        </InstanceAccentValueProvider>
      </ToastProvider>
    </ThemeProvider>,
  );
  return { setColor, setServers, fetchServers, onClose };
}

beforeEach(() => {
  localStorage.clear();
  vi.stubGlobal("matchMedia", vi.fn().mockReturnValue({
    matches: true,
    media: "(prefers-color-scheme: dark)",
    addEventListener: vi.fn(),
    removeEventListener: vi.fn(),
    addListener: vi.fn(),
    removeListener: vi.fn(),
    onchange: null,
    dispatchEvent: vi.fn(),
  }));
});

afterEach(() => {
  cleanup();
  delete window.runkitShell;
  vi.unstubAllGlobals();
});

describe("HostActionsPopover", () => {
  it("writes canonical cells and None without closing", () => {
    bridge();
    const { setColor, onClose } = renderPopover();
    fireEvent.click(screen.getByRole("radio", { name: "green, mid-dark" }));
    expect(setColor).toHaveBeenCalledWith("green-3");
    fireEvent.click(screen.getByRole("radio", { name: "None" }));
    expect(setColor).toHaveBeenCalledWith(null);
    expect(onClose).not.toHaveBeenCalled();
    expect(screen.getByTestId("shell-host-actions")).toBeInTheDocument();
  });

  it("marks another host's used cell and shows the non-blocking clash advisory", async () => {
    bridge();
    renderPopover();
    const used = await screen.findByRole("radio", { name: "blue, mid-light, used by lab" });
    expect(used).toHaveTextContent("2");
    expect(screen.getByRole("status")).toHaveTextContent("Same color as lab");
  });

  it("gates Edit and Remove independently on shell capabilities", () => {
    bridge({ rename: false, remove: false });
    renderPopover();
    expect(screen.queryByRole("button", { name: "Edit host…" })).not.toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Remove host…" })).not.toBeInTheDocument();
  });

  it("edits the current host through the shared rename flow", async () => {
    const calls = bridge();
    const { fetchServers } = renderPopover();
    fireEvent.click(screen.getByRole("button", { name: "Edit host…" }));
    const dialog = screen.getByRole("dialog", { name: "Edit host" });
    fireEvent.change(within(dialog).getByRole("textbox", { name: "Name" }), {
      target: { value: "renamed" },
    });
    fireEvent.click(within(dialog).getByRole("button", { name: "Save" }));
    expect(calls.rename).toHaveBeenCalledExactlyOnceWith("a", "renamed");
    await waitFor(() => expect(fetchServers).toHaveBeenCalledOnce());
  });

  it("confirms removal of the current host through the shared themed dialog", async () => {
    const calls = bridge();
    renderPopover();
    fireEvent.click(screen.getByRole("button", { name: "Remove host…" }));
    const dialog = screen.getByRole("dialog", { name: "Remove host" });
    expect(dialog).toHaveTextContent("studio");
    fireEvent.click(within(dialog).getByRole("button", { name: "Remove" }));
    await waitFor(() => expect(calls.removeConfirmed).toHaveBeenCalledExactlyOnceWith("a"));
  });

  it("honors a palette-requested initial action", () => {
    bridge();
    renderPopover({ initialAction: "edit" });
    expect(screen.getByRole("dialog", { name: "Edit host" })).toBeInTheDocument();
  });

  it("Escape closes an open dialog before dismissing the popover", () => {
    bridge();
    const { onClose } = renderPopover({ initialAction: "edit" });
    fireEvent.keyDown(document, { key: "Escape" });
    expect(screen.queryByRole("dialog", { name: "Edit host" })).not.toBeInTheDocument();
    expect(screen.getByTestId("shell-host-actions")).toBeInTheDocument();
    expect(onClose).not.toHaveBeenCalled();
    fireEvent.keyDown(document, { key: "Escape" });
    expect(onClose).toHaveBeenCalledOnce();
  });

  it("closes on the header button, Escape, and outside mousedown", async () => {
    bridge();
    const { onClose } = renderPopover();
    fireEvent.click(screen.getByRole("button", { name: "Close picker" }));
    expect(onClose).toHaveBeenCalledOnce();
    fireEvent.keyDown(document, { key: "Escape" });
    expect(onClose).toHaveBeenCalledTimes(2);
    await act(() => new Promise((resolve) => setTimeout(resolve, 0)));
    fireEvent.mouseDown(document.body);
    expect(onClose).toHaveBeenCalledTimes(3);
  });
});
