import { describe, it, expect, vi, beforeEach, afterEach } from "vitest";
import { render, screen, cleanup, fireEvent, within } from "@testing-library/react";
import { NewSplitButton } from "./new-split-button";
import type { PaletteAction } from "@/components/command-palette";
import type { ProjectSession } from "@/types";
import type { EffectiveBinding } from "@/lib/keybindings";

let mockActions: PaletteAction[] = [];
let mockSlot: { server: string; sessionName: string } | null = null;
let mockFocused: { server: string; windowId: string } | null = null;
let mockSessionsByServer = new Map<string, ProjectSession[]>();
let mockRouteServer: string | null = null;
let mockBindings = new Map<string, Partial<EffectiveBinding>>();

vi.mock("@/contexts/palette-actions-context", () => ({
  usePaletteActionsApi: () => ({ getAllActions: () => mockActions, setRouteActions: () => {} }),
}));
vi.mock("@/contexts/top-bar-slot-context", () => ({
  useTopBarSlot: () => mockSlot,
}));
vi.mock("@/contexts/focused-pane-context", () => ({ useFocusedPane: () => mockFocused }));
vi.mock("@/contexts/session-context", () => ({
  useSessionContext: () => ({ sessionsByServer: mockSessionsByServer }),
  useCurrentServerFromRoute: () => mockRouteServer,
}));
vi.mock("@/hooks/use-keybindings", () => ({
  useKeybindings: () => ({ byAction: mockBindings, host: { platform: "mac", shell: false } }),
}));
vi.mock("@/hooks/use-occludes", () => ({ useOccludes: () => {} }));

function action(id: string, onSelect = vi.fn()): PaletteAction & { onSelect: ReturnType<typeof vi.fn> } {
  return { id, label: id, onSelect };
}

const win = (windowId: string) => ({ windowId }) as ProjectSession["windows"][number];

beforeEach(() => {
  mockActions = [];
  mockSlot = null;
  mockFocused = null;
  mockSessionsByServer = new Map();
  mockRouteServer = null;
  mockBindings = new Map();
});
afterEach(cleanup);

describe("NewSplitButton trigger", () => {
  it("terminal, board, and server render a single + New ▾ menu trigger", () => {
    for (const mode of ["terminal", "board", "server"] as const) {
      cleanup();
      render(<NewSplitButton mode={mode} />);
      const trigger = screen.getByTestId("new-split-caret");
      expect(trigger).toHaveTextContent("+ New");
      expect(trigger).toHaveAttribute("aria-haspopup", "menu");
      expect(screen.queryByTestId("new-split-primary")).not.toBeInTheDocument();
    }
  });

  it("host: a plain `+ Workspace` button with no caret runs create-server", () => {
    const createServer = action("create-server");
    mockActions = [createServer];
    render(<NewSplitButton mode="host" />);
    expect(screen.getByTestId("new-split-primary")).toHaveTextContent("+ Workspace");
    expect(screen.queryByTestId("new-split-caret")).not.toBeInTheDocument();
    fireEvent.click(screen.getByTestId("new-split-primary"));
    expect(createServer.onSelect).toHaveBeenCalledTimes(1);
  });

  it("iconOnly hides the label but keeps the accessible name and opens the menu", () => {
    mockActions = [action("create-server")];
    render(<NewSplitButton mode="terminal" iconOnly />);
    const trigger = screen.getByTestId("new-split-caret");
    expect(trigger).not.toHaveTextContent("+ New");
    expect(trigger).toHaveAttribute("aria-label", "Create tab, split, or workspace");
    fireEvent.click(trigger);
    expect(screen.getByTestId("new-split-menu")).toBeInTheDocument();
  });

  it("rk-daemon renders plain + Workspace with no caret across terminal, server, and board modes", () => {
    const createServer = action("create-server");
    mockActions = [createServer, action("create-window"), action("create-session-instant")];

    mockRouteServer = "rk-daemon";
    mockSlot = { server: "rk-daemon", sessionName: "rk-daemon" };
    const { rerender } = render(<NewSplitButton mode="terminal" />);
    expect(screen.getByTestId("new-split-primary")).toHaveTextContent("+ Workspace");
    expect(screen.queryByTestId("new-split-caret")).not.toBeInTheDocument();

    rerender(<NewSplitButton mode="server" />);
    expect(screen.getByTestId("new-split-primary")).toHaveTextContent("+ Workspace");
    expect(screen.queryByTestId("new-split-caret")).not.toBeInTheDocument();

    mockFocused = { server: "rk-daemon", windowId: "@1" };
    rerender(<NewSplitButton mode="board" />);
    expect(screen.getByTestId("new-split-primary")).toHaveTextContent("+ Workspace");
    expect(screen.queryByTestId("new-split-caret")).not.toBeInTheDocument();

    fireEvent.click(screen.getByTestId("new-split-primary"));
    expect(createServer.onSelect).toHaveBeenCalledTimes(1);
  });
});

describe("NewSplitButton Creation Triad menu", () => {
  const terminalActions = () => [
    action("create-window"),
    action("tab-launcher-open"),
    action("split-new-tab"),
    action("reopen-window"),
    action("create-server"),
    action("create-session"),
    action("create-session-at-folder"),
    action("create-window-at-folder"),
    action("create-iframe-window"),
  ];

  it("terminal: renders Creation Triad sections; every row invokes its palette id and closes the menu", () => {
    mockSlot = { server: "work", sessionName: "hexokit" };
    mockRouteServer = "work";
    mockActions = terminalActions();
    render(<NewSplitButton mode="terminal" />);
    fireEvent.click(screen.getByTestId("new-split-caret"));
    const menu = screen.getByTestId("new-split-menu");
    expect(within(menu).getByText("IN work › hexokit")).toBeInTheDocument();
    expect(within(menu).getByText("WORKSPACES & GROUPS")).toBeInTheDocument();
    expect(within(menu).getByText("OTHER")).toBeInTheDocument();
    const rows = within(menu).getAllByRole("menuitem");
    expect(rows.map((r) => r.getAttribute("data-action-id"))).toEqual([
      "create-window",
      "tab-launcher-open",
      "split-new-tab",
      "reopen-window",
      "create-server",
      "create-session",
      "create-window-at-folder",
      "create-iframe-window",
    ]);
    fireEvent.click(within(menu).getByText("Tab at folder…"));
    const atFolder = mockActions.find((a) => a.id === "create-window-at-folder")!;
    expect(atFolder.onSelect).toHaveBeenCalledTimes(1);
    expect(screen.queryByTestId("new-split-menu")).not.toBeInTheDocument();
  });

  it("omits rows whose palette id is not registered on the route (omit-not-disable)", () => {
    mockSlot = { server: "work", sessionName: "hexokit" };
    mockRouteServer = "work";
    mockActions = terminalActions().filter((a) => a.id !== "reopen-window" && a.id !== "split-new-tab");
    render(<NewSplitButton mode="terminal" />);
    fireEvent.click(screen.getByTestId("new-split-caret"));
    const ids = within(screen.getByTestId("new-split-menu"))
      .getAllByRole("menuitem")
      .map((r) => r.getAttribute("data-action-id"));
    expect(ids).not.toContain("reopen-window");
    expect(ids).not.toContain("split-new-tab");
    expect(ids).toContain("create-window");
  });

  it("server route: only the workspace section plus Workspaces & repos…", () => {
    mockRouteServer = "work";
    mockActions = terminalActions();
    render(<NewSplitButton mode="server" />);
    fireEvent.click(screen.getByTestId("new-split-caret"));
    const menu = screen.getByTestId("new-split-menu");
    expect(within(menu).queryByText(/›/)).not.toBeInTheDocument();
    expect(within(menu).getAllByRole("menuitem").map((r) => r.getAttribute("data-action-id"))).toEqual([
      "create-session",
      "create-session-at-folder",
      "create-server",
    ]);
  });

  it("board: the first section is keyed to the focused pane's workspace › group", () => {
    mockFocused = { server: "kit", windowId: "@7" };
    mockSessionsByServer = new Map([["kit", [{ name: "review", windows: [win("@7")] } as ProjectSession]]]);
    mockActions = terminalActions();
    render(<NewSplitButton mode="board" />);
    fireEvent.click(screen.getByTestId("new-split-caret"));
    expect(within(screen.getByTestId("new-split-menu")).getByText("IN kit › review")).toBeInTheDocument();
  });

  it("shows trailing keycaps and hold badges only for enabled bindings", () => {
    mockSlot = { server: "work", sessionName: "hexokit" };
    mockRouteServer = "work";
    mockActions = terminalActions();
    mockBindings = new Map<string, Partial<EffectiveBinding>>([
      ["create-session", { enabled: true, code: "KeyT", tier: "optcmd" }],
      ["create-window", { enabled: true, code: "KeyT", tier: "cmd" }],
      ["create-server", { enabled: false, code: "KeyN", tier: "cmd" }],
    ]);
    render(<NewSplitButton mode="terminal" />);
    fireEvent.click(screen.getByTestId("new-split-caret"));
    const menu = screen.getByTestId("new-split-menu");
    expect(within(within(menu).getByText("New group").closest("button")!).getByText("⌥⌘T")).toBeInTheDocument();
    expect(within(within(menu).getByText("New tab").closest("button")!).getByText("⌘T")).toBeInTheDocument();
    expect(within(within(menu).getByText("New tab… (launcher)").closest("button")!).getByText("hold ⌘T")).toBeInTheDocument();
    expect(within(within(menu).getByText("Workspaces & repos…").closest("button")!).queryByText("⌘N")).not.toBeInTheDocument();
  });

  it("section headers keep the real case of workspace and group names (no uppercase transform)", () => {
    mockSlot = { server: "Work", sessionName: "HexoKit" };
    mockRouteServer = "Work";
    mockActions = terminalActions();
    render(<NewSplitButton mode="terminal" />);
    fireEvent.click(screen.getByTestId("new-split-caret"));
    const header = within(screen.getByTestId("new-split-menu")).getByText("IN Work › HexoKit");
    expect(header.className).not.toMatch(/(^|\s)uppercase(\s|$)/);
  });

  it("align=end opens the menu leftward from the control's right edge; the default opens rightward", () => {
    mockActions = terminalActions();
    const { unmount } = render(<NewSplitButton mode="server" align="end" />);
    fireEvent.click(screen.getByTestId("new-split-caret"));
    expect(screen.getByTestId("new-split-menu").className).toContain("right-0");
    expect(screen.getByTestId("new-split-menu").className).not.toContain("left-0");
    unmount();
    render(<NewSplitButton mode="server" />);
    fireEvent.click(screen.getByTestId("new-split-caret"));
    expect(screen.getByTestId("new-split-menu").className).toContain("left-0");
  });

  it("Escape closes the menu and returns focus to the trigger", () => {
    mockActions = terminalActions();
    render(<NewSplitButton mode="server" />);
    fireEvent.click(screen.getByTestId("new-split-caret"));
    expect(screen.getByTestId("new-split-menu")).toBeInTheDocument();
    fireEvent.keyDown(document, { key: "Escape" });
    expect(screen.queryByTestId("new-split-menu")).not.toBeInTheDocument();
    expect(screen.getByTestId("new-split-caret")).toHaveFocus();
  });
});
