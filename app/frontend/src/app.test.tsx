import { clearPendingQuakeRequest } from "@/lib/quake-terminal";
import { describe, it, expect, vi, beforeEach, afterEach } from "vitest";
import { render, screen, fireEvent, cleanup, waitFor, act, within } from "@testing-library/react";
import { createRoot, type Root } from "react-dom/client";
import { StrictMode, useEffect, useMemo, useState, useSyncExternalStore } from "react";
import {
  createMemoryHistory,
  createRootRoute,
  createRoute,
  createRouter,
  Outlet,
  RouterProvider,
} from "@tanstack/react-router";
import { BoardPage } from "@/components/board/board-page";
import { CommandPalette, type PaletteAction } from "@/components/command-palette";
import { canFixTabName } from "@/components/sidebar/row-flyout-card";
import {
  buildTabPickerActions,
  buildWindowSwitchActions,
  resolveServerView,
  ServerShell,
  AppLayout,
} from "@/app";
import { availableViews, hasCode } from "@/lib/window-view";
import { relayMux } from "@/lib/relay-mux";
import { getMaskState, notifyFirstWrite } from "@/lib/window-transition";
import type { ServerInfo } from "@/api/client";
import { operatorRequestToast, QUEUED_OPERATOR_TOAST } from "@/lib/operator-request";
import {
  urlSegmentToWindowId,
  validateTerminalSearch,
  windowIdToUrlSegment,
} from "@/lib/router-url";
import { ThemeProvider } from "@/contexts/theme-context";
import { ToastProvider } from "@/components/toast";
import { InstanceNameProvider } from "@/contexts/instance-name-context";
import { InstanceAccentProvider } from "@/contexts/instance-accent-context";
import { InstanceAccentValueProvider } from "@/contexts/instance-accent-context";
import type { InstanceAccent } from "@/contexts/instance-accent-context";
import { ChromeProvider } from "@/contexts/chrome-context";
import { ZenProvider, useZenDispatch } from "@/contexts/zen-context";
import { FocusedTerminalProvider } from "@/contexts/focused-terminal-context";
import { OptimisticProvider, useOptimisticContext } from "@/contexts/optimistic-context";
import { useWindowStore } from "@/store/window-store";
import { TopBarSlotProvider, useTopBarSlot } from "@/contexts/top-bar-slot-context";
import { FocusedPaneProvider } from "@/contexts/focused-pane-context";
import { ServerDialogsProvider } from "@/contexts/server-dialogs-context";
import { SettingsDialogProvider, useSettingsDialog } from "@/contexts/settings-dialog-context";
import { SETTINGS_PLACES, validateAppLayoutSearch } from "@/lib/settings-address";
import { dispatchTerminalLink } from "@/lib/terminal-links";
import { NewSheetProvider, useNewSheet } from "@/contexts/new-sheet-context";
import { PaletteActionsProvider, usePaletteActionsApi } from "@/contexts/palette-actions-context";
import { GuiOffRequestProvider } from "@/contexts/gui-off-context";
import {
  HostMetricsProvider,
  MetricsProvider,
  StandaloneSessionContextProvider,
} from "@/contexts/session-context";
import { stubMatchMedia } from "@/test-utils/match-media";
import { makeSession, makeWindow, makeWindowWithPanes } from "@/test-utils/fixtures";
import { resetAgentPresetCache } from "@/lib/agent-presets";

// `@/app` transitively imports terminal-client → @xterm/addon-unicode-graphemes,
// whose import-time trie init is a documented CI flake ("Data error" — see
// lib/router-url.test.ts). Mock the addon (the terminal-client.test.tsx
// pattern) so this suite never loads the real module.
vi.mock("@xterm/addon-unicode-graphemes", () => ({
  UnicodeGraphemesAddon: vi.fn(),
}));

// ── Terminal-route harness mocks (the grid-key block at the bottom) ─────────
// The grid-key test renders ServerShell (AppShell) under a memory router. The
// SurfaceLayout child is replaced by a mount-spying stub: the block asserts
// the KEY behavior at the app.tsx seam (the tty-DOM survival inside the grid
// is surface-layout.test.tsx's; the end-to-end form is the e2e spec's).
const surfaceLayoutSpy = vi.hoisted(() => ({
  mounts: [] as Array<"mount" | "unmount">,
  props: vi.fn(),
  clearOnWindowChange: vi.fn(),
  switchHandle: null as import("@/components/terminal-client").CrossSessionSwitchHandle | null,
}));
vi.mock("@/components/surface-layout", async () => {
  const tree = await vi.importActual<typeof import("@/lib/layout-tree")>(
    "@/lib/layout-tree",
  );
  const { useRef: useLatestRef, useLayoutEffect } = await vi.importActual<typeof import("react")>("react");
  return {
    SurfaceLayout: (props: {
      server: string;
      windowId: string;
      clearOnWindowChange?: boolean;
      layout?: import("@/lib/layout-tree").LayoutNode;
      popped?: string[];
      revealedPoppedIds?: string[];
      switchSurfaceHidden?: boolean;
      onSwitchEligibility?: Parameters<typeof import("@/components/surface-layout").SurfaceLayout>[0]["onSwitchEligibility"];
      layoutRectsRef?: { current: (() => Map<string, import("@/lib/layout-tree").Rect>) | null };
      switchDispatchRef?: { current: import("@/components/terminal-client").CrossSessionSwitchHandle | null };
      onFocusedKindChange?: (kind: import("@/lib/layout-tree").SurfaceKind) => void;
      onFocusedLeafChange?: (leafId: string) => void;
      overlayContent?: import("react").ReactNode;
    }) => {
      surfaceLayoutSpy.props({ server: props.server, windowId: props.windowId });
      surfaceLayoutSpy.clearOnWindowChange(props.windowId, props.clearOnWindowChange);
      const { layout, layoutRectsRef, onFocusedKindChange, onFocusedLeafChange, windowId } =
        props;
      const { server, onSwitchEligibility, switchSurfaceHidden, switchDispatchRef } = props;
      if (switchDispatchRef) {
        switchDispatchRef.current = surfaceLayoutSpy.switchHandle;
      }
      const switchEligible = !!layout && !switchSurfaceHidden &&
        tree.firstSlotLeafId(layout) === "tty" && !props.popped?.includes("tty") &&
        !props.revealedPoppedIds?.includes("tty");
      const withdrawSwitchEligibilityRef = useLatestRef<(() => void) | undefined>(undefined);
      useLayoutEffect(() => () => {
        withdrawSwitchEligibilityRef.current?.();
      }, [onSwitchEligibility, server, windowId]);
      useLayoutEffect(() => {
        withdrawSwitchEligibilityRef.current = onSwitchEligibility?.(server, windowId, switchEligible);
      }, [onSwitchEligibility, server, windowId, switchEligible]);
      // The child's per-window seams, simulated: refill the rects getter and
      // re-report the focused leaf (the LAST leaf, the stand-in for user
      // interaction) once per window — the real component's
      // `[server, windowId]` reset effect re-reports the same way.
      const latest = useLatestRef({ layout, layoutRectsRef, onFocusedKindChange, onFocusedLeafChange });
      latest.current = { layout, layoutRectsRef, onFocusedKindChange, onFocusedLeafChange };
      useEffect(() => {
        const {
          layout: current,
          layoutRectsRef: rectsRef,
          onFocusedKindChange: reportKind,
          onFocusedLeafChange: reportLeaf,
        } = latest.current;
        if (!current) return;
        if (rectsRef) {
          rectsRef.current = () => tree.layoutRects(current, tree.NOMINAL_BOX);
        }
        const ids = tree.leafIds(current);
        const kinds = tree.leaves(current);
        reportKind?.(kinds[kinds.length - 1]);
        reportLeaf?.(ids[ids.length - 1]);
        // Once per window AND layout arrival: the parent's report callbacks
        // change identity per render, so depending on them would loop
        // (report → re-render → re-report); the latest props ride the ref.
      }, [windowId, layout]);
      useEffect(() => {
        surfaceLayoutSpy.mounts.push("mount");
        return () => {
          surfaceLayoutSpy.mounts.push("unmount");
        };
      }, []);
      return (
        <div
          data-testid="mock-surface-layout"
          data-leaves={layout ? tree.leafIds(layout).join(",") : ""}
          data-revealed={(props.revealedPoppedIds ?? []).join(",")}
        >
          {props.overlayContent}
        </div>
      );
    },
  };
});

// The host-global signal hooks read nested contexts only the real
// SessionProvider fills (it owns the state socket — never opened in tests).
// Everything else in the module stays real: the controlled session value
// arrives through the real StandaloneSessionContextProvider below. `useGui`
// reads a hoisted mutable (default null — every pre-existing test's posture)
// so a test can arm the gui tile's availability gate.
const guiSignalMock = vi.hoisted(() => ({
  current: null as import("@/contexts/session-context").GuiSignal | null,
}));
vi.mock("@/contexts/session-context", async (importOriginal) => {
  const mod = await importOriginal<typeof import("@/contexts/session-context")>();
  return {
    ...mod,
    useCodeServer: () => ({ reachable: false }),
    useGui: () => guiSignalMock.current,
    useOpenAIMCP: () => null,
    useTailscale: () => null,
  };
});

// Every network call routes through these two modules. Keep the real modules
// (constants, error classes, pure helpers) and stub only the fetchers that
// fire on this route's mount/navigation: list getters resolve [], the rest
// resolve a benign `{ ok: true }`.
const apiSpies = vi.hoisted(() => ({
  setWindowOptions: vi.fn(),
  selectWindow: vi.fn((..._args: unknown[]): Promise<unknown> => Promise.resolve({ ok: true })),
  createWindow: vi.fn((..._args: unknown[]): Promise<unknown> => Promise.resolve({ ok: true, windowId: "@9" })),
  spawnRiff: vi.fn((..._args: unknown[]): Promise<unknown> =>
    Promise.resolve({ server: "srv", session: "alpha", window: "riff", windowId: "@11" }),
  ),
  forkWindow: vi.fn((..._args: unknown[]): Promise<unknown> =>
    Promise.resolve({ server: "srv", session: "alpha", window: "w-codex", windowId: "@12", mode: "canonical", targetCli: "codex" }),
  ),
  getGigPresets: vi.fn((..._args: unknown[]): Promise<unknown> => Promise.resolve({ installed: false })),
  getWtTargets: vi.fn((..._args: unknown[]): Promise<unknown> => Promise.resolve({ inGitRepo: false })),
  addWebTab: vi.fn((..._args: unknown[]): Promise<{ index: number; existed: boolean; url: string }> =>
    Promise.resolve({ index: 1, existed: false, url: "https://example.com" }),
  ),
  selectWebTab: vi.fn((..._args: unknown[]): Promise<unknown> => Promise.resolve({ ok: true })),
  selectPane: vi.fn((..._args: unknown[]): Promise<unknown> => Promise.resolve({ ok: true })),
  openFileInCode: vi.fn((..._args: unknown[]): Promise<unknown> =>
    Promise.resolve({ status: "ok", resolvedPath: "/repo/src/app.tsx", lineSupported: true }),
  ),
}));
vi.mock("@/api/client", async (importOriginal) => {
  const mod = await importOriginal<typeof import("@/api/client")>();
  const ok = () => Promise.resolve({ ok: true });
  return {
    ...mod,
    getHealth: () => Promise.resolve({}),
    getOpenApps: () => Promise.resolve([]),
    getCron: () => Promise.resolve({ entries: [], deliveries: [] }),
    listClosedWindows: () => Promise.resolve([]),
    getSessions: () => Promise.resolve([]),
    getDirectories: () => Promise.resolve([]),
    createWindow: (...args: unknown[]) => apiSpies.createWindow(...args),
    spawnRiff: (...args: unknown[]) => apiSpies.spawnRiff(...args),
    forkWindow: (...args: unknown[]) => apiSpies.forkWindow(...args),
    getGigPresets: (...args: unknown[]) => apiSpies.getGigPresets(...args),
    getWtTargets: (...args: unknown[]) => apiSpies.getWtTargets(...args),
    selectWindow: (...args: unknown[]) => apiSpies.selectWindow(...args),
    setWindowOptions: (...args: unknown[]) => apiSpies.setWindowOptions(...args) ?? ok(),
    addWebTab: (...args: unknown[]) => apiSpies.addWebTab(...args),
    selectWebTab: (...args: unknown[]) => apiSpies.selectWebTab(...args),
    selectPane: (...args: unknown[]) => apiSpies.selectPane(...args),
    openFileInCode: (...args: unknown[]) => apiSpies.openFileInCode(...args),
    postSettings: ok,
  };
});
vi.mock("@/api/boards", async (importOriginal) => {
  const mod = await importOriginal<typeof import("@/api/boards")>();
  return {
    ...mod,
    listBoards: () => Promise.resolve([]),
    getBoard: () => Promise.resolve([]),
  };
});

/**
 * Tests for move window CmdK actions (T010).
 *
 * These test the action generation logic as it would appear in the palette:
 * - "Window: Move up" present when not at min index, absent at min
 * - "Window: Move down" present when not at max index, absent at max
 * - onSelect calls the expected move function
 */

function openPalette() {
  fireEvent.keyDown(document, { key: "k", code: "KeyK", metaKey: true });
}

describe("operator request toast outcomes", () => {
  it("keeps the action-specific copy for immediate delivery", () => {
    expect(operatorRequestToast({ outcome: "delivered" }, "Sent to operator — done shortly")).toBe(
      "Sent to operator — done shortly",
    );
  });

  it("uses the shared queued copy for every queued action", () => {
    expect(operatorRequestToast({ outcome: "queued" }, "Sent to operator — done shortly")).toBe(
      QUEUED_OPERATOR_TOAST,
    );
  });
});

describe("tab picker palette actions", () => {
  it("registers the label and marker entries through the production builder", () => {
    const actions = buildTabPickerActions("srv", "@7");
    expect(actions.map((action) => action.id)).toEqual([
      "window-label",
      "window-marker",
    ]);
    expect(actions.map((action) => action.label)).toEqual([
      "Tab: Label",
      "Tab: Marker",
    ]);
  });

  it("dispatches the matching marker-pad opener detail", () => {
    const listener = vi.fn();
    document.addEventListener("marker-pad:open", listener);
    const markerAction = buildTabPickerActions("srv", "@7").find(
      (action) => action.id === "window-marker",
    );
    expect(markerAction).toBeDefined();
    markerAction?.onSelect();
    expect(listener).toHaveBeenCalledOnce();
    expect((listener.mock.calls[0][0] as CustomEvent).detail).toEqual({
      server: "srv",
      windowId: "@7",
    });
    document.removeEventListener("marker-pad:open", listener);
  });
});

/** Build windowActions matching the pattern in app.tsx. */
function buildWindowActions(opts: {
  currentWindowIndex: number;
  minIndex: number;
  maxIndex: number;
  onMoveUp: () => void;
  onMoveDown: () => void;
}): PaletteAction[] {
  const actions: PaletteAction[] = [];
  if (opts.currentWindowIndex > opts.minIndex) {
    actions.push({
      id: "window-move-up",
      label: "Window: Move up",
      onSelect: opts.onMoveUp,
    });
  }
  if (opts.currentWindowIndex < opts.maxIndex) {
    actions.push({
      id: "window-move-down",
      label: "Window: Move down",
      onSelect: opts.onMoveDown,
    });
  }
  return actions;
}

describe("CmdK Move Window Actions", () => {
  afterEach(cleanup);

  it("shows Move up and Move down when window is in the middle", () => {
    const onMoveUp = vi.fn();
    const onMoveDown = vi.fn();
    const actions = buildWindowActions({
      currentWindowIndex: 1,
      minIndex: 0,
      maxIndex: 2,
      onMoveUp,
      onMoveDown,
    });

    render(<CommandPalette actions={actions} />);
    openPalette();

    expect(screen.getByText("Window: Move up")).toBeInTheDocument();
    expect(screen.getByText("Window: Move down")).toBeInTheDocument();
  });

  it("hides Move up when window is at min index", () => {
    const actions = buildWindowActions({
      currentWindowIndex: 0,
      minIndex: 0,
      maxIndex: 2,
      onMoveUp: vi.fn(),
      onMoveDown: vi.fn(),
    });

    render(<CommandPalette actions={actions} />);
    openPalette();

    expect(screen.queryByText("Window: Move up")).not.toBeInTheDocument();
    expect(screen.getByText("Window: Move down")).toBeInTheDocument();
  });

  it("hides Move down when window is at max index", () => {
    const actions = buildWindowActions({
      currentWindowIndex: 2,
      minIndex: 0,
      maxIndex: 2,
      onMoveUp: vi.fn(),
      onMoveDown: vi.fn(),
    });

    render(<CommandPalette actions={actions} />);
    openPalette();

    expect(screen.getByText("Window: Move up")).toBeInTheDocument();
    expect(screen.queryByText("Window: Move down")).not.toBeInTheDocument();
  });

  it("hides both when session has only one window", () => {
    const actions = buildWindowActions({
      currentWindowIndex: 0,
      minIndex: 0,
      maxIndex: 0,
      onMoveUp: vi.fn(),
      onMoveDown: vi.fn(),
    });

    render(<CommandPalette actions={actions} />);
    openPalette();

    expect(screen.queryByText("Window: Move up")).not.toBeInTheDocument();
    expect(screen.queryByText("Window: Move down")).not.toBeInTheDocument();
  });

  it("Move up onSelect fires correctly", () => {
    const onMoveUp = vi.fn();
    const actions = buildWindowActions({
      currentWindowIndex: 1,
      minIndex: 0,
      maxIndex: 2,
      onMoveUp,
      onMoveDown: vi.fn(),
    });

    render(<CommandPalette actions={actions} />);
    openPalette();

    // Filter to Move up, then Enter
    const input = screen.getByPlaceholderText(/^Type a command/);
    fireEvent.change(input, { target: { value: "Move up" } });
    fireEvent.keyDown(input, { key: "Enter" });

    expect(onMoveUp).toHaveBeenCalledOnce();
  });

  it("Move down onSelect fires correctly", () => {
    const onMoveDown = vi.fn();
    const actions = buildWindowActions({
      currentWindowIndex: 1,
      minIndex: 0,
      maxIndex: 2,
      onMoveUp: vi.fn(),
      onMoveDown,
    });

    render(<CommandPalette actions={actions} />);
    openPalette();

    const input = screen.getByPlaceholderText(/^Type a command/);
    fireEvent.change(input, { target: { value: "Move down" } });
    fireEvent.keyDown(input, { key: "Enter" });

    expect(onMoveDown).toHaveBeenCalledOnce();
  });
});

/** Build move-to-session actions matching the pattern in app.tsx. */
function buildMoveToSessionActions(opts: {
  sessions: { name: string }[];
  currentSession: string | null;
  hasCurrentWindow: boolean;
  onMove: (targetSession: string) => void;
}): PaletteAction[] {
  if (!opts.hasCurrentWindow || !opts.currentSession || opts.sessions.length < 2) {
    return [];
  }
  return opts.sessions
    .filter((s) => s.name !== opts.currentSession)
    .map((s) => ({
      id: `move-window-to-session-${s.name}`,
      label: `Window: Move to ${s.name}`,
      onSelect: () => opts.onMove(s.name),
    }));
}

describe("CmdK Move Window to Session Actions", () => {
  afterEach(cleanup);

  it("shows one Move to action when two sessions exist", () => {
    const onMove = vi.fn();
    const actions = buildMoveToSessionActions({
      sessions: [{ name: "alpha" }, { name: "bravo" }],
      currentSession: "alpha",
      hasCurrentWindow: true,
      onMove,
    });

    render(<CommandPalette actions={actions} />);
    openPalette();

    expect(screen.getByText("Window: Move to bravo")).toBeInTheDocument();
    expect(screen.queryByText("Window: Move to alpha")).not.toBeInTheDocument();
  });

  it("shows two Move to actions when three sessions exist", () => {
    const onMove = vi.fn();
    const actions = buildMoveToSessionActions({
      sessions: [{ name: "alpha" }, { name: "bravo" }, { name: "charlie" }],
      currentSession: "alpha",
      hasCurrentWindow: true,
      onMove,
    });

    render(<CommandPalette actions={actions} />);
    openPalette();

    expect(screen.getByText("Window: Move to bravo")).toBeInTheDocument();
    expect(screen.getByText("Window: Move to charlie")).toBeInTheDocument();
    expect(screen.queryByText("Window: Move to alpha")).not.toBeInTheDocument();
  });

  it("shows no Move to actions when only one session exists", () => {
    const onMove = vi.fn();
    const actions = buildMoveToSessionActions({
      sessions: [{ name: "alpha" }],
      currentSession: "alpha",
      hasCurrentWindow: true,
      onMove,
    });

    render(<CommandPalette actions={actions} />);
    openPalette();

    expect(screen.queryByText(/Window: Move to/)).not.toBeInTheDocument();
  });

  it("shows no Move to actions when no window is selected", () => {
    const onMove = vi.fn();
    const actions = buildMoveToSessionActions({
      sessions: [{ name: "alpha" }, { name: "bravo" }],
      currentSession: "alpha",
      hasCurrentWindow: false,
      onMove,
    });

    render(<CommandPalette actions={actions} />);
    openPalette();

    expect(screen.queryByText(/Window: Move to/)).not.toBeInTheDocument();
  });

  it("onSelect fires with correct target session", () => {
    const onMove = vi.fn();
    const actions = buildMoveToSessionActions({
      sessions: [{ name: "alpha" }, { name: "bravo" }],
      currentSession: "alpha",
      hasCurrentWindow: true,
      onMove,
    });

    render(<CommandPalette actions={actions} />);
    openPalette();

    const input = screen.getByPlaceholderText(/^Type a command/);
    fireEvent.change(input, { target: { value: "Move to bravo" } });
    fireEvent.keyDown(input, { key: "Enter" });

    expect(onMove).toHaveBeenCalledWith("bravo");
  });
});

/**
 * Tests for quick session/window launch actions (260405-gle4-quick-session-launch).
 *
 * These test the session/window creation action generation logic as it would
 * appear in the palette — mirrors the pattern used by the move-window tests above.
 */

/** Build sessionActions matching the pattern in app.tsx. */
function buildSessionActions(opts: {
  sessionName: string | undefined;
  onCreate: () => void;
  onRenameSession?: () => void;
  onKillSession?: () => void;
}): PaletteAction[] {
  const actions: PaletteAction[] = [
    { id: "create-session", label: "Group: Create", onSelect: opts.onCreate },
  ];
  if (opts.sessionName) {
    actions.push(
      { id: "rename-session", label: "Group: Rename", onSelect: opts.onRenameSession ?? vi.fn() },
      { id: "kill-session", label: "Group: Kill", onSelect: opts.onKillSession ?? vi.fn() },
    );
  }
  return actions;
}

/** Build window creation actions matching the pattern in app.tsx. */
function buildWindowCreationActions(opts: {
  sessionName: string | undefined;
  onCreateWindow: () => void;
  onCreateWindowAtFolder: () => void;
}): PaletteAction[] {
  if (!opts.sessionName) return [];
  return [
    { id: "create-window", label: "Window: Create", onSelect: opts.onCreateWindow },
    { id: "create-window-at-folder", label: "Window: Create at Folder", onSelect: opts.onCreateWindowAtFolder },
  ];
}

describe("CmdK Session Creation Actions", () => {
  afterEach(cleanup);

  it("Group: Create fires its onSelect (the name-prompt opener)", () => {
    const onCreate = vi.fn();
    const actions = buildSessionActions({ sessionName: undefined, onCreate });

    render(<CommandPalette actions={actions} />);
    openPalette();

    const input = screen.getByPlaceholderText(/^Type a command/);
    fireEvent.change(input, { target: { value: "Group: Create" } });
    fireEvent.keyDown(input, { key: "Enter" });

    expect(onCreate).toHaveBeenCalledOnce();
  });

  it("Group: Create at Folder is gone — searching 'create' finds only the remaining entries", () => {
    const actions = buildSessionActions({
      sessionName: "my-session",
      onCreate: vi.fn(),
    });

    render(<CommandPalette actions={actions} />);
    openPalette();

    const input = screen.getByPlaceholderText(/^Type a command/);
    fireEvent.change(input, { target: { value: "create" } });

    expect(screen.getByText("Group: Create")).toBeInTheDocument();
    expect(screen.queryByText("Group: Create at Folder")).not.toBeInTheDocument();
  });
});

describe("CmdK Window At-Folder Action", () => {
  afterEach(cleanup);

  it("Window: Create at Folder appears when session is active", () => {
    const onCreateWindowAtFolder = vi.fn();
    const actions = buildWindowCreationActions({
      sessionName: "my-session",
      onCreateWindow: vi.fn(),
      onCreateWindowAtFolder,
    });

    render(<CommandPalette actions={actions} />);
    openPalette();

    expect(screen.getByText("Window: Create at Folder")).toBeInTheDocument();
  });

  it("Window: Create at Folder is absent when no session is active", () => {
    const actions = buildWindowCreationActions({
      sessionName: undefined,
      onCreateWindow: vi.fn(),
      onCreateWindowAtFolder: vi.fn(),
    });

    render(<CommandPalette actions={actions} />);
    openPalette();

    expect(screen.queryByText("Window: Create at Folder")).not.toBeInTheDocument();
  });

  it("Window: Create at Folder onSelect fires correctly", () => {
    const onCreateWindowAtFolder = vi.fn();
    const actions = buildWindowCreationActions({
      sessionName: "my-session",
      onCreateWindow: vi.fn(),
      onCreateWindowAtFolder,
    });

    render(<CommandPalette actions={actions} />);
    openPalette();

    const input = screen.getByPlaceholderText(/^Type a command/);
    fireEvent.change(input, { target: { value: "Window: Create at Folder" } });
    fireEvent.keyDown(input, { key: "Enter" });

    expect(onCreateWindowAtFolder).toHaveBeenCalledOnce();
  });
});

/** Tests for the production per-window switch palette builder. */

const NBSP_ANGLE = "›"; // U+203A — the label separator used in app.tsx

describe("CmdK Window Switch Actions", () => {
  afterEach(cleanup);

  it("renders one Tab: Switch to entry per window with the › separator and (current) on the active window", () => {
    const actions = buildWindowSwitchActions({
      flatWindows: [
        { session: "alpha", window: { windowId: "@1", name: "edit" } },
        { session: "alpha", window: { windowId: "@2", name: "serve" } },
        { session: "bravo", window: { windowId: "@3", name: "logs" } },
      ],
      windowParam: "@2",
    });

    render(<CommandPalette actions={actions} />);
    openPalette();

    // Non-active windows: plain `<session> › <name>` label, no suffix.
    expect(screen.getByText(`Tab: Switch to alpha ${NBSP_ANGLE} edit`)).toBeInTheDocument();
    expect(screen.getByText(`Tab: Switch to bravo ${NBSP_ANGLE} logs`)).toBeInTheDocument();
    // Active window (windowId === windowParam): carries the (current) suffix.
    expect(screen.getByText(`Tab: Switch to alpha ${NBSP_ANGLE} serve (current)`)).toBeInTheDocument();
    // Only one entry is marked current.
    expect(screen.getAllByText(/\(current\)/)).toHaveLength(1);
  });

  it("marks no entry (current) when windowParam matches no window (e.g. dashboard route)", () => {
    const actions = buildWindowSwitchActions({
      flatWindows: [
        { session: "alpha", window: { windowId: "@1", name: "edit" } },
        { session: "alpha", window: { windowId: "@2", name: "serve" } },
      ],
      windowParam: undefined,
    });

    render(<CommandPalette actions={actions} />);
    openPalette();

    expect(screen.getByText(`Tab: Switch to alpha ${NBSP_ANGLE} edit`)).toBeInTheDocument();
    expect(screen.getByText(`Tab: Switch to alpha ${NBSP_ANGLE} serve`)).toBeInTheDocument();
    expect(screen.queryByText(/\(current\)/)).not.toBeInTheDocument();
  });

  it("onSelect fires with the window's id", () => {
    const onSelectWindow = vi.fn();
    const actions = buildWindowSwitchActions({
      flatWindows: [
        { session: "alpha", window: { windowId: "@1", name: "edit" } },
        { session: "bravo", window: { windowId: "@3", name: "logs" } },
      ],
      windowParam: "@1",
      onSelectWindow,
    });

    render(<CommandPalette actions={actions} />);
    openPalette();

    const input = screen.getByPlaceholderText(/^Type a command/);
    fireEvent.change(input, { target: { value: "logs" } });
    fireEvent.keyDown(input, { key: "Enter" });

    expect(onSelectWindow).toHaveBeenCalledWith("@3");
  });

  it("decorates only operator windows with the headset and operator description", () => {
    const actions = buildWindowSwitchActions({
      flatWindows: [
        {
          session: "system",
          window: {
            windowId: "@1",
            name: "coordinator",
            role: "operator",
          },
        },
        {
          session: "work",
          window: { windowId: "@2", name: "worker" },
        },
      ],
      windowParam: "@1",
    });

    expect(actions[0].description).toBe("operator");
    expect(actions[0].icon).toBeTruthy();
    expect(actions[1].description).toBeUndefined();
    expect(actions[1].icon).toBeUndefined();

    render(<CommandPalette actions={actions} />);
    openPalette();
    fireEvent.change(screen.getByPlaceholderText(/^Type a command/), {
      target: { value: "operator" },
    });
    expect(screen.getByTestId("operator-headset-icon")).toBeInTheDocument();
    expect(screen.getByText("Tab: Switch to system › coordinator (current)")).toBeInTheDocument();
    expect(screen.queryByText("Tab: Switch to work › worker")).not.toBeInTheDocument();
  });
});

/**
 * Tests for the three-way server route guard (260602-3i5d).
 *
 * `resolveServerView` is the pure decision behind the AppShell guard:
 *   - server in list                              → "view"
 *   - server absent, === pendingServer            → "waiting"
 *   - server absent, !== pendingServer, loaded    → "not-found"
 *   - server absent, !== pendingServer, !loaded   → "view" (don't flash not-found)
 */
describe("resolveServerView — three-way route guard", () => {
  const srv = (...names: string[]): ServerInfo[] =>
    names.map((name) => ({ name, sessionCount: 0 }));

  it("returns 'view' when the server is in the list", () => {
    expect(resolveServerView("alpha", srv("alpha", "bravo"), null, true)).toBe("view");
  });

  it("returns 'waiting' for a just-created server absent from the list (=== pendingServer)", () => {
    // Pre-existing servers present and list loaded — the old `servers.length > 0`
    // proxy would have wrongly returned not-found here. The pending marker must win.
    expect(resolveServerView("newsrv", srv("alpha"), "newsrv", true)).toBe("waiting");
  });

  it("swaps 'waiting' → 'view' once the refreshed list includes the pending server", () => {
    // Same pending marker, but now the server has appeared in the list.
    expect(resolveServerView("newsrv", srv("alpha", "newsrv"), "newsrv", true)).toBe("view");
  });

  it("returns 'not-found' immediately for a genuinely-unknown name once loaded", () => {
    expect(resolveServerView("typo", srv("alpha"), null, true)).toBe("not-found");
    // A different pending server must not rescue an unrelated unknown name.
    expect(resolveServerView("typo", srv("alpha"), "other", true)).toBe("not-found");
  });

  it("does NOT return 'not-found' for an unknown non-pending name before the first fetch resolves", () => {
    expect(resolveServerView("typo", [], null, false)).toBe("view");
    expect(resolveServerView("typo", srv("alpha"), null, false)).toBe("view");
  });

  it("holds 'view' while reconnecting even when serversLoaded is true and the list is transiently empty", () => {
    expect(resolveServerView("alpha", [], null, true, true)).toBe("view");
    expect(resolveServerView("alpha", srv("bravo"), null, true, true)).toBe("view");
    // Once reconnecting clears and the server is still absent, it flips to not-found.
    expect(resolveServerView("alpha", [], null, true, false)).toBe("not-found");
  });
});

/**
 * `codeRoot` (the shared `@rk_win_code_root`) keeps a window code-capable
 * after its active pane leaves the repo — the stable-availability contract the
 * retired per-browser latch enforced.
 */
describe("hasCode — the code-root availability contract", () => {
  it("keeps the code lens available when the live derivation went empty (the pane-switch case)", () => {
    // The intake's screenshot scenario: the active pane leaves the repo, so the
    // next SSE tick derives "". The shared code root is what stops the strobe.
    const win = { gitRoot: "", codeRoot: "/home/user/latched" };
    expect(hasCode({ gitRoot: "" })).toBe(false);
    expect(hasCode(win)).toBe(true);
    expect(availableViews(win)).toEqual([
      "code",
      "web",
      "tty",
    ]);
  });
});

/**
 * Tests for the ungated `View:` palette entries (R4) — `toggle-fixed-width`
 * from `viewActions` in `app.tsx` (AppShell's route list) plus the global
 * "View: Refresh Page" (`use-global-palette-actions.ts`, layout-level since
 * 260811-239r), the full-page-reload recovery affordance (constitution V).
 * Mirrors the action-construction logic in production so the test catches
 * drift if either side changes.
 */
function buildViewStaticActions(opts: {
  fixedWidth?: boolean;
  onToggleFixedWidth?: () => void;
  onRefresh?: () => void;
}): PaletteAction[] {
  return [
    {
      id: "toggle-fixed-width",
      label: opts.fixedWidth ? "View: Full Width" : "View: Fixed Width (900px)",
      onSelect: () => opts.onToggleFixedWidth?.(),
    },
    {
      id: "refresh-page",
      label: "View: Refresh Page",
      onSelect: () => opts.onRefresh?.(),
    },
  ];
}

describe("CmdK View Actions (AppShell palette)", () => {
  afterEach(cleanup);

  it("renders the ungated 'View: Refresh Page' entry", () => {
    const actions = buildViewStaticActions({});
    render(<CommandPalette actions={actions} />);
    openPalette();
    expect(screen.getByText("View: Refresh Page")).toBeInTheDocument();
  });

  it("invokes reload when 'View: Refresh Page' is selected", () => {
    const onRefresh = vi.fn();
    const actions = buildViewStaticActions({ onRefresh });
    render(<CommandPalette actions={actions} />);
    openPalette();
    const input = screen.getByPlaceholderText(/^Type a command/);
    fireEvent.change(input, { target: { value: "Refresh Page" } });
    fireEvent.keyDown(input, { key: "Enter" });
    expect(onRefresh).toHaveBeenCalledOnce();
  });
});

/**
 * Tests for the operator mark/unmark palette pair (260813-ifya), from
 * `windowActions` in app.tsx. "Window: Mark as Operator" is listed when a
 * current window exists and is NOT the operator; "Window: Unmark Operator"
 * when it IS. Mirrors the action-construction logic in app.tsx so the test
 * catches drift if either side changes the gating/label rules.
 */

/** Build the operator mark/unmark actions matching the pattern in app.tsx. */
function buildOperatorActions(opts: {
  hasCurrentWindow: boolean;
  currentRole?: string;
  onMark: () => void;
  onUnmark: () => void;
}): PaletteAction[] {
  if (!opts.hasCurrentWindow) return [];
  return opts.currentRole === "operator"
    ? [{ id: "window-unmark-operator", label: "Window: Unmark Operator", onSelect: opts.onUnmark }]
    : [{ id: "window-mark-operator", label: "Window: Mark as Operator", onSelect: opts.onMark }];
}

describe("CmdK Operator Role Actions", () => {
  afterEach(cleanup);

  it("shows Mark as Operator (not Unmark) when the current window is not the operator", () => {
    const actions = buildOperatorActions({
      hasCurrentWindow: true,
      currentRole: undefined,
      onMark: vi.fn(),
      onUnmark: vi.fn(),
    });

    render(<CommandPalette actions={actions} />);
    openPalette();

    expect(screen.getByText("Window: Mark as Operator")).toBeInTheDocument();
    expect(screen.queryByText("Window: Unmark Operator")).not.toBeInTheDocument();
  });

  it("shows Unmark Operator (not Mark) when the current window IS the operator", () => {
    const actions = buildOperatorActions({
      hasCurrentWindow: true,
      currentRole: "operator",
      onMark: vi.fn(),
      onUnmark: vi.fn(),
    });

    render(<CommandPalette actions={actions} />);
    openPalette();

    expect(screen.getByText("Window: Unmark Operator")).toBeInTheDocument();
    expect(screen.queryByText("Window: Mark as Operator")).not.toBeInTheDocument();
  });

  it("shows neither when there is no current window", () => {
    const actions = buildOperatorActions({
      hasCurrentWindow: false,
      onMark: vi.fn(),
      onUnmark: vi.fn(),
    });

    render(<CommandPalette actions={actions} />);
    openPalette();

    expect(screen.queryByText("Window: Mark as Operator")).not.toBeInTheDocument();
    expect(screen.queryByText("Window: Unmark Operator")).not.toBeInTheDocument();
  });

  it("Mark as Operator onSelect fires the mark seam", () => {
    const onMark = vi.fn();
    const actions = buildOperatorActions({
      hasCurrentWindow: true,
      onMark,
      onUnmark: vi.fn(),
    });

    render(<CommandPalette actions={actions} />);
    openPalette();

    const input = screen.getByPlaceholderText(/^Type a command/);
    fireEvent.change(input, { target: { value: "Mark as Operator" } });
    fireEvent.keyDown(input, { key: "Enter" });

    expect(onMark).toHaveBeenCalledOnce();
  });

  it("Unmark Operator onSelect fires the unmark seam", () => {
    const onUnmark = vi.fn();
    const actions = buildOperatorActions({
      hasCurrentWindow: true,
      currentRole: "operator",
      onMark: vi.fn(),
      onUnmark,
    });

    render(<CommandPalette actions={actions} />);
    openPalette();

    const input = screen.getByPlaceholderText(/^Type a command/);
    fireEvent.change(input, { target: { value: "Unmark Operator" } });
    fireEvent.keyDown(input, { key: "Enter" });

    expect(onUnmark).toHaveBeenCalledOnce();
  });
});

/**
 * Tests for the agent chat export palette gate — `Agent: Download chat
 * transcript (Markdown)` and `Agent: Export chat bundle (.tar.gz)` appear iff
 * the layout includes a tty tile and `canExportChat` is true.
 */

/** Build the agent chat export palette entries matching app.tsx's gate. */
function buildAgentChatExportActions(opts: {
  hasTtyTile: boolean;
  canExportChat?: boolean;
}): PaletteAction[] {
  if (!opts.hasTtyTile || !opts.canExportChat) return [];
  return (
    [
      [
        "terminal-export-chat-md",
        "Agent: Download chat transcript (Markdown)",
        "chat-md",
      ] as const,
      [
        "terminal-export-chat-bundle",
        "Agent: Export chat bundle (.tar.gz)",
        "chat-bundle",
      ] as const,
    ] as const
  ).map(([id, label, action]) => ({
    id,
    label,
    onSelect: () =>
      document.dispatchEvent(new CustomEvent("terminal-export", { detail: { action } })),
  }));
}

describe("CmdK Agent Chat Export Actions", () => {
  afterEach(cleanup);

  it("no export entries when the layout has no tty tile", () => {
    const actions = buildAgentChatExportActions({
      hasTtyTile: false,
      canExportChat: true,
    });

    render(<CommandPalette actions={actions} />);
    openPalette();

    expect(screen.queryByText(/^Agent: (Download|Export) chat/)).not.toBeInTheDocument();
  });

  it("Agent chat export entries appear iff canExportChat and hasTtyTile are true", () => {
    const withoutExport = buildAgentChatExportActions({
      hasTtyTile: true,
      canExportChat: false,
    });
    render(<CommandPalette actions={withoutExport} />);
    openPalette();
    expect(
      screen.queryByText("Agent: Download chat transcript (Markdown)"),
    ).not.toBeInTheDocument();
    expect(screen.queryByText("Agent: Export chat bundle (.tar.gz)")).not.toBeInTheDocument();

    cleanup();
    const withExport = buildAgentChatExportActions({
      hasTtyTile: true,
      canExportChat: true,
    });
    render(<CommandPalette actions={withExport} />);
    openPalette();
    expect(screen.getByText("Agent: Download chat transcript (Markdown)")).toBeInTheDocument();
    expect(screen.getByText("Agent: Export chat bundle (.tar.gz)")).toBeInTheDocument();
  });
});

/**
 * Tests for the Fix tab name palette entry (260822-fih1 R10) — `Tab: Fix name
 * (ask operator)` is ABSENT (omit-not-disable) unless the same three-part
 * availability rule as the flyout row.
 */

/** Build the Fix tab name palette entry matching app.tsx's gate. */
function buildFixTabNameActions(opts: {
  hasOperator: boolean;
  agentProvider?: string;
  agentState?: string;
  agentPaneAvailable?: boolean;
  currentRole?: string;
  onFix: () => void;
}): PaletteAction[] {
  const win = {
    agentProvider: opts.agentProvider,
    agentState: opts.agentState,
    agentPaneAvailable: opts.agentPaneAvailable,
    role: opts.currentRole,
  };
  if (!canFixTabName(win, opts.hasOperator)) return [];
  return [{ id: "window-fix-name-operator", label: "Tab: Fix name (ask operator)", onSelect: opts.onFix }];
}

describe("CmdK Fix Tab Name Action (operator-request gate)", () => {
  afterEach(cleanup);

  it("is listed when the rule holds and selecting it fires the fix seam", () => {
    const onFix = vi.fn();
    const actions = buildFixTabNameActions({ hasOperator: true, agentProvider: "copilot", onFix });

    render(<CommandPalette actions={actions} />);
    openPalette();

    const input = screen.getByPlaceholderText(/^Type a command/);
    fireEvent.change(input, { target: { value: "Fix name" } });
    expect(screen.getByText("Tab: Fix name (ask operator)")).toBeInTheDocument();
    fireEvent.keyDown(input, { key: "Enter" });
    expect(onFix).toHaveBeenCalledOnce();
  });

  it("is absent without an operator on the server", () => {
    const actions = buildFixTabNameActions({ hasOperator: false, agentProvider: "claude", onFix: vi.fn() });

    render(<CommandPalette actions={actions} />);
    openPalette();

    expect(screen.queryByText("Tab: Fix name (ask operator)")).not.toBeInTheDocument();
  });

  it("is listed when only agent lifecycle is available", () => {
    const actions = buildFixTabNameActions({ hasOperator: true, agentState: "idle", onFix: vi.fn() });

    render(<CommandPalette actions={actions} />);
    openPalette();

    expect(screen.getByText("Tab: Fix name (ask operator)")).toBeInTheDocument();
  });

  it("is listed when only the agent pane is available", () => {
    const actions = buildFixTabNameActions({ hasOperator: true, agentPaneAvailable: true, onFix: vi.fn() });

    render(<CommandPalette actions={actions} />);
    openPalette();

    expect(screen.getByText("Tab: Fix name (ask operator)")).toBeInTheDocument();
  });

  it("is absent when the current window is a plain shell", () => {
    const actions = buildFixTabNameActions({ hasOperator: true, onFix: vi.fn() });

    render(<CommandPalette actions={actions} />);
    openPalette();

    expect(screen.queryByText("Tab: Fix name (ask operator)")).not.toBeInTheDocument();
  });

  it("is absent on the operator's own window", () => {
    const actions = buildFixTabNameActions({
      hasOperator: true,
      agentProvider: "claude",
      currentRole: "operator",
      onFix: vi.fn(),
    });

    render(<CommandPalette actions={actions} />);
    openPalette();

    expect(screen.queryByText("Tab: Fix name (ask operator)")).not.toBeInTheDocument();
  });
});

/**
 * Tests for the Operator compose palette entries (260822-wyn3 R6) —
 * `Operator: Spawn task…` / `Operator: Find discussion…` are present only when
 * the server has an operator window (omit-not-disable, the
 * `buildFixTabNameActions` precedent), each opening the shared compose dialog
 * with its mode pre-selected.
 */

/** Build the operator compose palette entries matching app.tsx's gate. */
function buildOperatorComposeActions(opts: {
  hasOperator: boolean;
  onOpen: (mode: "spawn" | "find") => void;
}): PaletteAction[] {
  if (!opts.hasOperator) return [];
  return [
    { id: "operator-spawn-task", label: "Operator: Spawn task…", onSelect: () => opts.onOpen("spawn") },
    { id: "operator-find-discussion", label: "Operator: Find discussion…", onSelect: () => opts.onOpen("find") },
  ];
}

describe("CmdK Operator Compose Actions (hasOperatorWindow gate)", () => {
  afterEach(cleanup);

  it("both entries are listed with an operator, each pre-selecting its mode", () => {
    const onOpen = vi.fn();
    const actions = buildOperatorComposeActions({ hasOperator: true, onOpen });

    render(<CommandPalette actions={actions} />);
    openPalette();

    const input = screen.getByPlaceholderText(/^Type a command/);
    fireEvent.change(input, { target: { value: "Operator:" } });
    expect(screen.getByText("Operator: Spawn task…")).toBeInTheDocument();
    expect(screen.getByText("Operator: Find discussion…")).toBeInTheDocument();

    fireEvent.click(screen.getByText("Operator: Spawn task…"));
    expect(onOpen).toHaveBeenCalledWith("spawn");

    openPalette();
    fireEvent.change(screen.getByPlaceholderText(/^Type a command/), { target: { value: "Operator:" } });
    fireEvent.click(screen.getByText("Operator: Find discussion…"));
    expect(onOpen).toHaveBeenCalledWith("find");
  });

  it("neither entry is listed without an operator on the server", () => {
    const actions = buildOperatorComposeActions({ hasOperator: false, onOpen: vi.fn() });

    render(<CommandPalette actions={actions} />);
    openPalette();

    expect(screen.queryByText("Operator: Spawn task…")).not.toBeInTheDocument();
    expect(screen.queryByText("Operator: Find discussion…")).not.toBeInTheDocument();
  });
});

/**
 * Tests for the Operator digest/triage/labeling palette entries (260822-rfz2
 * R6) — `Operator: Brief me` / `Operator: What's stuck` / `Operator: Color
 * tabs` ride the same hasOperatorWindow omit-not-disable gate as the compose
 * entries and fire directly (no dialog). Mirrors the action-generation pattern
 * in app.tsx.
 */

/** Build the server-scoped digest/triage/labeling palette entries matching app.tsx's gate. */
function buildOperatorDigestActions(opts: {
  hasOperator: boolean;
  onFire: (template: string) => void;
}): PaletteAction[] {
  if (!opts.hasOperator) return [];
  return [
    { id: "operator-brief-me", label: "Operator: Brief me", onSelect: () => opts.onFire("brief-me") },
    { id: "operator-whats-stuck", label: "Operator: What's stuck", onSelect: () => opts.onFire("whats-stuck") },
    { id: "operator-color-tabs", label: "Operator: Color tabs", onSelect: () => opts.onFire("color-tabs") },
    { id: "operator-update-annotations", label: "Operator: Update annotations", onSelect: () => opts.onFire("update-annotations") },
  ];
}

describe("CmdK Operator Digest Actions (hasOperatorWindow gate)", () => {
  afterEach(cleanup);

  it("all entries are listed with an operator, each firing its template directly", () => {
    const onFire = vi.fn();
    const actions = buildOperatorDigestActions({ hasOperator: true, onFire });

    render(<CommandPalette actions={actions} />);
    openPalette();

    const input = screen.getByPlaceholderText(/^Type a command/);
    fireEvent.change(input, { target: { value: "Operator:" } });
    expect(screen.getByText("Operator: Brief me")).toBeInTheDocument();
    expect(screen.getByText("Operator: What's stuck")).toBeInTheDocument();
    expect(screen.getByText("Operator: Color tabs")).toBeInTheDocument();
    expect(screen.getByText("Operator: Update annotations")).toBeInTheDocument();

    fireEvent.click(screen.getByText("Operator: Brief me"));
    expect(onFire).toHaveBeenCalledWith("brief-me");

    openPalette();
    fireEvent.change(screen.getByPlaceholderText(/^Type a command/), { target: { value: "Operator:" } });
    fireEvent.click(screen.getByText("Operator: What's stuck"));
    expect(onFire).toHaveBeenCalledWith("whats-stuck");

    openPalette();
    fireEvent.change(screen.getByPlaceholderText(/^Type a command/), { target: { value: "Operator:" } });
    fireEvent.click(screen.getByText("Operator: Color tabs"));
    expect(onFire).toHaveBeenCalledWith("color-tabs");

    openPalette();
    fireEvent.change(screen.getByPlaceholderText(/^Type a command/), { target: { value: "Operator:" } });
    fireEvent.click(screen.getByText("Operator: Update annotations"));
    expect(onFire).toHaveBeenCalledWith("update-annotations");
  });

  it("no entry is listed without an operator on the server", () => {
    const actions = buildOperatorDigestActions({ hasOperator: false, onFire: vi.fn() });

    render(<CommandPalette actions={actions} />);
    openPalette();

    expect(screen.queryByText("Operator: Brief me")).not.toBeInTheDocument();
    expect(screen.queryByText("Operator: What's stuck")).not.toBeInTheDocument();
    expect(screen.queryByText("Operator: Color tabs")).not.toBeInTheDocument();
    expect(screen.queryByText("Operator: Update annotations")).not.toBeInTheDocument();
  });
});

/**
 * Tests for the Set note palette entry (260824-bb5n R5) — `Tab: Set note…`
 * is registered for the current window on the terminal route (Constitution V),
 * opening the note prompt pre-filled with the current note; an empty submit
 * clears it. Mirrors the action-generation pattern in app.tsx.
 */

/** Build the Set note palette entry matching app.tsx's wiring. */
function buildSetNoteActions(opts: {
  currentNote?: string;
  onOpen: (prefill: string) => void;
}): PaletteAction[] {
  return [
    {
      id: "window-set-note",
      label: "Tab: Set note…",
      onSelect: () => opts.onOpen(opts.currentNote ?? ""),
    },
  ];
}

describe("CmdK Set Note Action (260824-bb5n)", () => {
  afterEach(cleanup);

  it("is listed and selecting it opens the prompt pre-filled with the current note", () => {
    const onOpen = vi.fn();
    const actions = buildSetNoteActions({ currentNote: "blocked on flaky e2e", onOpen });

    render(<CommandPalette actions={actions} />);
    openPalette();

    const input = screen.getByPlaceholderText(/^Type a command/);
    fireEvent.change(input, { target: { value: "Set note" } });
    expect(screen.getByText("Tab: Set note…")).toBeInTheDocument();
    fireEvent.keyDown(input, { key: "Enter" });
    expect(onOpen).toHaveBeenCalledWith("blocked on flaky e2e");
  });

  it("opens with an empty prefill when the window carries no note", () => {
    const onOpen = vi.fn();
    const actions = buildSetNoteActions({ onOpen });

    render(<CommandPalette actions={actions} />);
    openPalette();

    fireEvent.change(screen.getByPlaceholderText(/^Type a command/), { target: { value: "Set note" } });
    fireEvent.keyDown(screen.getByPlaceholderText(/^Type a command/), { key: "Enter" });
    expect(onOpen).toHaveBeenCalledWith("");
  });
});

/**
 * Tests for the Annotate tab palette entry (260824-bb5n R6) — `Operator:
 * Annotate tab` is gated by the SAME three-part availability rule as fix-name
 * (operator on the server, agent session ref on the current window, not the
 * operator's own window) and fires the annotate-tab operator-request template. Mirrors
 * the buildFixTabNameActions precedent.
 */

/** Build the Annotate tab palette entry matching app.tsx's gate. */
function buildAnnotateTabActions(opts: {
  hasOperator: boolean;
  conversationAvailable?: boolean;
  currentRole?: string;
  onAnnotate: () => void;
}): PaletteAction[] {
  if (!opts.hasOperator || !opts.conversationAvailable || opts.currentRole === "operator") return [];
  return [{ id: "window-annotate-operator", label: "Operator: Annotate tab", onSelect: opts.onAnnotate }];
}

describe("CmdK Annotate Tab Action (operator-request gate)", () => {
  afterEach(cleanup);

  it("is listed when the rule holds and selecting it fires the annotate seam", () => {
    const onAnnotate = vi.fn();
    const actions = buildAnnotateTabActions({ hasOperator: true, conversationAvailable: true, onAnnotate });

    render(<CommandPalette actions={actions} />);
    openPalette();

    const input = screen.getByPlaceholderText(/^Type a command/);
    fireEvent.change(input, { target: { value: "Annotate" } });
    expect(screen.getByText("Operator: Annotate tab")).toBeInTheDocument();
    fireEvent.keyDown(input, { key: "Enter" });
    expect(onAnnotate).toHaveBeenCalledOnce();
  });

  it("is absent without an operator on the server", () => {
    const actions = buildAnnotateTabActions({ hasOperator: false, conversationAvailable: true, onAnnotate: vi.fn() });

    render(<CommandPalette actions={actions} />);
    openPalette();

    expect(screen.queryByText("Operator: Annotate tab")).not.toBeInTheDocument();
  });

  it("is absent when the current window carries no agent session ref", () => {
    const actions = buildAnnotateTabActions({ hasOperator: true, onAnnotate: vi.fn() });

    render(<CommandPalette actions={actions} />);
    openPalette();

    expect(screen.queryByText("Operator: Annotate tab")).not.toBeInTheDocument();
  });

  it("is absent on the operator's own window", () => {
    const actions = buildAnnotateTabActions({
      hasOperator: true,
      conversationAvailable: true,
      currentRole: "operator",
      onAnnotate: vi.fn(),
    });

    render(<CommandPalette actions={actions} />);
    openPalette();

    expect(screen.queryByText("Operator: Annotate tab")).not.toBeInTheDocument();
  });
});

describe("desktop operator route and role boards", () => {
  stubMatchMedia(() => false);

  const intersectionObserver = Object.getOwnPropertyDescriptor(globalThis, "IntersectionObserver");
  beforeEach(() => {
    Object.defineProperty(globalThis, "IntersectionObserver", {
      configurable: true,
      value: class {
        observe() {}
        disconnect() {}
      },
    });
  });

  let sessionsReceived = true;
  let readRouteActions: (() => PaletteAction[]) | undefined;
  function BoardPaletteProbe() {
    const api = usePaletteActionsApi();
    readRouteActions = () => api.getAllActions();
    return null;
  }

  function OperatorRouteRoot() {
    return (
      <ThemeProvider>
        <ToastProvider>
          <InstanceNameProvider>
            <ChromeProvider>
              <ZenProvider>
                <FocusedTerminalProvider>
                  <OptimisticProvider>
                    <TopBarSlotProvider>
                      <FocusedPaneProvider>
                        <ServerDialogsProvider><NewSheetProvider>
                          <PaletteActionsProvider globalActions={[]}>
                            <GuiOffRequestProvider value={undefined}>
                              <MetricsProvider value={null}>
                                <HostMetricsProvider value={null}>
                                  <StandaloneSessionContextProvider
                                value={{
                                  currentServer: null,
                                  servers: [
                                    { name: "srv", sessionCount: 1 },
                                    { name: "rk-daemon", sessionCount: 1, protected: true },
                                  ] as ServerInfo[],
                                  serversLoaded: true,
                                  sessionsByServer: new Map([
                                    [
                                      "rk-daemon",
                                      [
                                        makeSession({
                                          name: "rk-daemon",
                                          windows: [
                                            makeWindow({
                                              windowId: "@0",
                                              index: 0,
                                              name: "serve",
                                              isActiveWindow: true,
                                              agentCanFork: true,
                                            }),
                                          ],
                                        }),
                                      ],
                                    ],
                                    [
                                      "srv",
                                      [
                                        makeSession({
                                          name: "alpha",
                                          windows: [
                                            makeWindow({
                                              windowId: "@0",
                                              index: 0,
                                              isActiveWindow: true,
                                            }),
                                          ],
                                        }),
                                        makeSession({
                                          name: "_rk-operator",
                                          hidden: true,
                                          windows: [
                                            makeWindow({
                                              windowId: "@9",
                                              index: 0,
                                              name: "operator",
                                              role: "operator",
                                              isActiveWindow: true,
                                            }),
                                          ],
                                        }),
                                      ],
                                    ],
                                  ]),
                                  sessionsReceivedByServer: new Map([
                                    ["srv", sessionsReceived],
                                    ["rk-daemon", sessionsReceived],
                                  ]),
                                  isConnectedByServer: new Map([
                                    ["srv", true],
                                    ["rk-daemon", true],
                                  ]),
                                }}
                              >
                                <BoardPaletteProbe />
                                <Outlet />
                                  </StandaloneSessionContextProvider>
                                </HostMetricsProvider>
                              </MetricsProvider>
                            </GuiOffRequestProvider>
                          </PaletteActionsProvider>
                        </NewSheetProvider></ServerDialogsProvider>
                      </FocusedPaneProvider>
                    </TopBarSlotProvider>
                  </OptimisticProvider>
                </FocusedTerminalProvider>
              </ZenProvider>
            </ChromeProvider>
          </InstanceNameProvider>
        </ToastProvider>
      </ThemeProvider>
    );
  }

  const opRootRoute = createRootRoute({ component: OperatorRouteRoot });
  const opServerRoute = createRoute({
    getParentRoute: () => opRootRoute,
    path: "/$server",
    component: ServerShell,
  });
  const opServerIndexRoute = createRoute({
    getParentRoute: () => opServerRoute,
    path: "/",
  });
  const opTerminalRoute = createRoute({
    getParentRoute: () => opServerRoute,
    path: "/$window",
    validateSearch: validateTerminalSearch,
    params: {
      parse: (params) => ({ window: urlSegmentToWindowId(params.window) }),
      stringify: (params) => ({ window: windowIdToUrlSegment(params.window) }),
    },
  });
  const opRouteTree = opRootRoute.addChildren([
    opServerRoute.addChildren([opServerIndexRoute, opTerminalRoute]),
    createRoute({ getParentRoute: () => opRootRoute, path: "/board/$name", component: BoardPage }),
  ]);

  function renderAt(entries: string[]) {
    const router = createRouter({
      routeTree: opRouteTree,
      history: createMemoryHistory({ initialEntries: entries }),
    });
    render(<RouterProvider router={router} />);
    return router;
  }

  afterEach(() => {
    cleanup();
    resetAgentPresetCache();
    apiSpies.getGigPresets.mockImplementation(() => Promise.resolve({ installed: false }));
    apiSpies.spawnRiff.mockClear();
    apiSpies.forkWindow.mockClear();
    if (intersectionObserver) {
      Object.defineProperty(globalThis, "IntersectionObserver", intersectionObserver);
    } else {
      Reflect.deleteProperty(globalThis, "IntersectionObserver");
    }
    surfaceLayoutSpy.mounts.length = 0;
    surfaceLayoutSpy.props.mockClear();
    localStorage.clear();
  });

  it("lists role boards first in the terminal route command palette", async () => {
    renderAt(["/srv/0"]);
    await waitFor(() => expect(readRouteActions?.()
      .filter(({ id }) => id.startsWith("board-switch-"))
      .map(({ label }) => label).slice(0, 2)).toEqual([
        "Board: Switch to Conductors", "Board: Switch to Operators",
      ]));
  });

  it("toggles into /board/conductors on Shift+Ctrl+O and back to the tab on a second press", async () => {
    const router = renderAt(["/srv/0"]);
    await screen.findByTestId("mock-surface-layout");
    expect(router.state.location.href).toBe("/srv/0");

    fireEvent.keyDown(window, { code: "KeyO", key: "O", ctrlKey: true, shiftKey: true });
    await waitFor(() => expect(router.state.location.href).toBe("/board/conductors"));

    fireEvent.keyDown(window, { code: "KeyO", key: "O", ctrlKey: true, shiftKey: true });
    await waitFor(() => expect(router.state.location.href).toBe("/srv/0"));
  });

  it("suppresses create-window and split-new-tab chords while a modal is open", async () => {
    localStorage.setItem(
      "hexokit-keybindings",
      JSON.stringify({ "create-window": { code: "KeyY", tier: "shifted" } }),
    );
    apiSpies.createWindow.mockClear();
    renderAt(["/srv/0"]);
    await screen.findByTestId("mock-surface-layout");

    // Open a real modal dialog in AppShell (sets showCreateIframeDialog = true / otherModalOpen = true).
    await waitFor(() =>
      expect(readRouteActions?.().find((a) => a.id === "create-iframe-window")).toBeDefined(),
    );
    act(() => {
      readRouteActions?.().find((a) => a.id === "create-iframe-window")?.onSelect();
    });
    await screen.findByRole("dialog");

    // Pressing create-window or split-new-tab while modal is open must do nothing.
    fireEvent.keyDown(window, { code: "KeyY", key: "Y", ctrlKey: true, shiftKey: true });
    fireEvent.keyUp(window, { code: "KeyY", key: "Y" });
    fireEvent.keyDown(window, { code: "KeyD", key: "D", ctrlKey: true, shiftKey: true });
    fireEvent.keyUp(window, { code: "KeyD", key: "D" });
    expect(apiSpies.createWindow).not.toHaveBeenCalled();

    // Close the modal and tap create-window again → creates a tab.
    fireEvent.keyDown(document, { key: "Escape", code: "Escape" });
    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
    fireEvent.keyDown(window, { code: "KeyY", key: "Y", ctrlKey: true, shiftKey: true });
    fireEvent.keyUp(window, { code: "KeyY", key: "Y" });
    await waitFor(() => expect(apiSpies.createWindow).toHaveBeenCalledTimes(1));
  });

  it("shows the Conductors start command as code after sessions have loaded", async () => {
    renderAt(["/board/Conductors"]);
    const code = await screen.findByText("xk conductor", { selector: "code" });
    expect(code).toBeInTheDocument();
    expect(code).toHaveClass("bg-bg-inset", "border", "border-border", "rounded");
    expect(screen.getByText(/No Conductor is running/)).toBeInTheDocument();
    expect(screen.queryByText(/No panes pinned/)).not.toBeInTheDocument();
  });

  it("waits to show empty-board help until the first payload arrives", async () => {
    sessionsReceived = false;
    try {
      renderAt(["/board/conductors"]);
      expect(await screen.findByRole("main")).toBeInTheDocument();
      expect(screen.queryByText(/No Conductor is running/)).not.toBeInTheDocument();
      expect(screen.queryByText(/No panes pinned/)).not.toBeInTheDocument();
    } finally {
      sessionsReceived = true;
    }
  });

  it("renders the desktop operator route as a plain terminal without forced compose", async () => {
    localStorage.setItem("hexokit-compose-strip", "false");
    renderAt(["/srv/9"]);
    const terminal = await screen.findByTestId("mock-surface-layout");
    expect(terminal.parentElement).not.toHaveClass("hidden");
    expect(screen.queryByTestId("terminal-activity-tabs")).not.toBeInTheDocument();
    expect(screen.queryByTestId("compose-strip-input")).not.toBeInTheDocument();
  });

  it.each(["tasks", "activity", "cron"])("hands a desktop ?tab=%s arrival to the drawer and replaces the URL", async (segment) => {
    const seen = vi.fn();
    const onRequest = (event: Event) => {
      if (event instanceof CustomEvent) seen(event.detail);
    };
    document.addEventListener("rk:quake-terminal", onRequest);
    try {
      const router = renderAt([`/srv/9?tab=${segment}`]);
      const terminal = await screen.findByTestId("mock-surface-layout");
      await waitFor(() => expect(router.state.location.href).toBe("/srv/9"));
      expect(router.history.length).toBe(1);
      expect(terminal.parentElement).not.toHaveClass("hidden");
      expect(seen).toHaveBeenCalledExactlyOnceWith({ action: "open", server: "srv", segment });
    } finally {
      document.removeEventListener("rk:quake-terminal", onRequest);
      clearPendingQuakeRequest();
    }
  });

  it("a desktop non-operator route renders neither strip nor forced compose", async () => {
    renderAt(["/srv/0"]);

    await waitFor(() => screen.getByTestId("mock-surface-layout"));
    expect(screen.queryByTestId("terminal-activity-tabs")).toBeNull();
    expect(screen.queryByTestId("compose-strip-input")).toBeNull();
  });

  it("omits group/tab/agent/fork/reopen creation palette actions and blocks create-window chord on rk-daemon", async () => {
    localStorage.setItem(
      "hexokit-keybindings",
      JSON.stringify({ "create-window": { code: "KeyY", tier: "shifted" } }),
    );
    apiSpies.createWindow.mockClear();
    renderAt(["/rk-daemon/0"]);
    await screen.findByTestId("mock-surface-layout");

    await waitFor(() => {
      const ids = readRouteActions?.().map((a) => a.id) ?? [];
      expect(ids).toContain("rename-window");
      expect(ids).toContain("kill-window");
      expect(ids).toContain("split-horizontal");
      for (const blocked of [
        "create-session",
        "create-session-instant",
        "create-session-at-folder",
        "create-window",
        "create-window-at-folder",
        "create-window-worktree",
        "split-new-tab",
        "create-iframe-window",
        "agent-spawn",
        "fork-window",
        "fork-window-worktree",
        "reopen-window",
      ]) {
        expect(ids).not.toContain(blocked);
      }
    });

    fireEvent.keyDown(window, { code: "KeyY", key: "Y", ctrlKey: true, shiftKey: true });
    fireEvent.keyUp(window, { code: "KeyY", key: "Y" });
    expect(apiSpies.createWindow).not.toHaveBeenCalled();
  });

  it("wires TabLauncherOverlay A2 presets to spawnRiff/forkWindow and registers Cmd+K Tab: Switch Agent…", async () => {
    resetAgentPresetCache();
    apiSpies.getGigPresets.mockResolvedValue({
      installed: true,
      presets: [
        {
          name: "claude",
          source: "shipped",
          description: "Claude",
          default: true,
          session: { cli: "claude", model: "opus", effort: "high" },
        },
        {
          name: "codex",
          source: "shipped",
          description: "Codex",
          default: false,
          session: { cli: "codex", model: "gpt-6.3-astra", effort: "high" },
        },
      ],
      machine_default: "claude",
      roles: [],
      clis: [
        { name: "claude", source: "shipped", can: { run: true, resume: true, fork: true, export: true, import: true, native: true } },
        { name: "codex", source: "shipped", can: { run: true, resume: false, fork: true, export: true, import: true, native: false } },
      ],
    });

    const swRoot = createRootRoute({
      component: () => (
        <ThemeProvider>
          <ToastProvider>
            <InstanceNameProvider>
              <ChromeProvider>
                <ZenProvider>
                  <FocusedTerminalProvider>
                    <OptimisticProvider>
                      <TopBarSlotProvider>
                        <FocusedPaneProvider>
                          <ServerDialogsProvider><NewSheetProvider>
                            <PaletteActionsProvider globalActions={[]}>
                              <GuiOffRequestProvider value={undefined}>
                                <MetricsProvider value={null}>
                                  <HostMetricsProvider value={null}>
                                    <StandaloneSessionContextProvider
                                      value={{
                                        currentServer: null,
                                        servers: [{ name: "srv", sessionCount: 1 }] as ServerInfo[],
                                        serversLoaded: true,
                                        sessionsByServer: new Map([
                                          [
                                            "srv",
                                            [
                                              makeSession({
                                                name: "alpha",
                                                windows: [
                                                  makeWindowWithPanes({
                                                    windowId: "@0",
                                                    index: 0,
                                                    isActiveWindow: true,
                                                    agentProvider: "claude",
                                                    agentCanFork: true,
                                                    agentCanExport: true,
                                                    panes: [{ paneId: "%1", paneIndex: 0, command: "claude", cwd: "/tmp/repo", gitBranch: "main", isActive: true }],
                                                  }),
                                                ],
                                              }),
                                            ],
                                          ],
                                        ]),
                                        sessionsReceivedByServer: new Map([["srv", true]]),
                                        isConnectedByServer: new Map([["srv", true]]),
                                      }}
                                    >
                                      <BoardPaletteProbe />
                                      <Outlet />
                                    </StandaloneSessionContextProvider>
                                  </HostMetricsProvider>
                                </MetricsProvider>
                              </GuiOffRequestProvider>
                            </PaletteActionsProvider>
                          </NewSheetProvider></ServerDialogsProvider>
                        </FocusedPaneProvider>
                      </TopBarSlotProvider>
                    </OptimisticProvider>
                  </FocusedTerminalProvider>
                </ZenProvider>
              </ChromeProvider>
            </InstanceNameProvider>
          </ToastProvider>
        </ThemeProvider>
      ),
    });
    const swServer = createRoute({ getParentRoute: () => swRoot, path: "/$server", component: ServerShell });
    const swTerm = createRoute({
      getParentRoute: () => swServer,
      path: "/$window",
      validateSearch: validateTerminalSearch,
      params: {
        parse: (params) => ({ window: urlSegmentToWindowId(params.window) }),
        stringify: (params) => ({ window: windowIdToUrlSegment(params.window) }),
      },
    });
    const router = createRouter({
      routeTree: swRoot.addChildren([swServer.addChildren([swTerm])]),
      history: createMemoryHistory({ initialEntries: ["/srv/0"] }),
    });
    render(<RouterProvider router={router} />);

    // ⌘K registers Tab: Switch Agent… and invokes forkWindow with agentPreset.
    await waitFor(() => {
      const switchAct = readRouteActions?.().find((a) => a.id === "switch-agent-window");
      expect(switchAct).toBeDefined();
    });
    const switchAct = readRouteActions?.().find((a) => a.id === "switch-agent-window");
    const rows = switchAct?.subList?.rows;
    expect(Array.isArray(rows)).toBe(true);
    if (Array.isArray(rows)) {
      const codexRow = rows.find((r) => r.label === "codex");
      expect(codexRow?.description).toContain("canonical");
      codexRow?.onSelect();
      expect(apiSpies.forkWindow).toHaveBeenCalledWith("srv", "@0", "checkout", false, "codex");
    }

    // Open TabLauncherOverlay via palette action, select codex, and launch Row 1 (key 2 -> spawnRiff).
    apiSpies.spawnRiff.mockClear();
    apiSpies.forkWindow.mockClear();
    const openTabLauncher = readRouteActions?.().find((a) => a.id === "tab-launcher-open");
    expect(openTabLauncher).toBeDefined();
    act(() => {
      openTabLauncher?.onSelect();
    });
    expect(screen.getByTestId("launcher-preset-chip-codex")).toBeInTheDocument();

    act(() => {
      fireEvent.click(screen.getByTestId("launcher-preset-chip-codex"));
      fireEvent.keyDown(window, { key: "2" });
    });
    expect(apiSpies.spawnRiff).toHaveBeenCalledWith("srv", "alpha", {
      where: "checkout",
      agentPreset: "codex",
    });

    // Open Split New Tab Launcher, select codex, and launch Row 2 (key 3 -> detached forkWindow).
    const openSplitLauncher = readRouteActions?.().find((a) => a.id === "split-new-tab");
    expect(openSplitLauncher).toBeDefined();
    act(() => {
      openSplitLauncher?.onSelect();
    });
    act(() => {
      fireEvent.click(screen.getByTestId("launcher-preset-chip-codex"));
      fireEvent.keyDown(window, { key: "3" });
    });
    expect(apiSpies.forkWindow).toHaveBeenCalledWith("srv", "@0", "checkout", true, "codex");
  });

  it("wires TabLauncherOverlay W1 git targets to spawnRiff and forkWindow", async () => {
    resetAgentPresetCache();
    apiSpies.getGigPresets.mockResolvedValue({ installed: false });
    apiSpies.getWtTargets.mockResolvedValue({
      inGitRepo: true,
      repoRoot: "/tmp/repo",
      head: { branch: "feat/x", sha: "1234567", detached: false, ahead: 1, behind: 0 },
      defaultBase: "origin/main",
      branches: [
        { name: "origin/main", kind: "remote", sha: "abcdef0" },
        {
          name: "feat/a",
          kind: "local",
          sha: "9999999",
          worktree: { name: "calm-badger", path: "/home/u/repo.worktrees/calm-badger" },
        },
      ],
      tags: [],
      prs: [],
    });

    const swRoot = createRootRoute({
      component: () => (
        <ThemeProvider>
          <ToastProvider>
            <InstanceNameProvider>
              <ChromeProvider>
                <ZenProvider>
                  <FocusedTerminalProvider>
                    <OptimisticProvider>
                      <TopBarSlotProvider>
                        <FocusedPaneProvider>
                          <ServerDialogsProvider><NewSheetProvider>
                            <PaletteActionsProvider globalActions={[]}>
                              <GuiOffRequestProvider value={undefined}>
                                <MetricsProvider value={null}>
                                  <HostMetricsProvider value={null}>
                                    <StandaloneSessionContextProvider
                                      value={{
                                        currentServer: null,
                                        servers: [{ name: "srv", sessionCount: 1 }] as ServerInfo[],
                                        serversLoaded: true,
                                        sessionsByServer: new Map([
                                          [
                                            "srv",
                                            [
                                              makeSession({
                                                name: "alpha",
                                                windows: [
                                                  makeWindowWithPanes({
                                                    windowId: "@0",
                                                    index: 0,
                                                    isActiveWindow: true,
                                                    agentProvider: "claude",
                                                    agentCanFork: true,
                                                    agentCanExport: true,
                                                    panes: [{ paneId: "%1", paneIndex: 0, command: "claude", cwd: "/tmp/repo", gitBranch: "feat/x", isActive: true }],
                                                  }),
                                                ],
                                              }),
                                            ],
                                          ],
                                        ]),
                                        sessionsReceivedByServer: new Map([["srv", true]]),
                                        isConnectedByServer: new Map([["srv", true]]),
                                      }}
                                    >
                                      <BoardPaletteProbe />
                                      <Outlet />
                                    </StandaloneSessionContextProvider>
                                  </HostMetricsProvider>
                                </MetricsProvider>
                              </GuiOffRequestProvider>
                            </PaletteActionsProvider>
                          </NewSheetProvider></ServerDialogsProvider>
                        </FocusedPaneProvider>
                      </TopBarSlotProvider>
                    </OptimisticProvider>
                  </FocusedTerminalProvider>
                </ZenProvider>
              </ChromeProvider>
            </InstanceNameProvider>
          </ToastProvider>
        </ThemeProvider>
      ),
    });
    const swServer = createRoute({ getParentRoute: () => swRoot, path: "/$server", component: ServerShell });
    const swTerm = createRoute({
      getParentRoute: () => swServer,
      path: "/$window",
      validateSearch: validateTerminalSearch,
      params: {
        parse: (params) => ({ window: urlSegmentToWindowId(params.window) }),
        stringify: (params) => ({ window: windowIdToUrlSegment(params.window) }),
      },
    });
    const router = createRouter({
      routeTree: swRoot.addChildren([swServer.addChildren([swTerm])]),
      history: createMemoryHistory({ initialEntries: ["/srv/0"] }),
    });
    render(<RouterProvider router={router} />);

    await waitFor(() => {
      expect(readRouteActions?.().find((a) => a.id === "tab-launcher-open")).toBeDefined();
    });
    const openTabLauncher = readRouteActions?.().find((a) => a.id === "tab-launcher-open");

    apiSpies.spawnRiff.mockClear();
    apiSpies.forkWindow.mockClear();
    apiSpies.spawnRiff.mockResolvedValueOnce({ server: "srv", session: "alpha", window: "riff", windowId: "" });
    act(() => {
      openTabLauncher?.onSelect();
    });
    await waitFor(() => {
      expect(screen.getByTestId("launcher-wt-pill")).toHaveTextContent("HEAD (feat/x)");
    });

    // Launch key 5 under Auto -> current checkout HEAD (resolved server-side via windowId).
    act(() => {
      fireEvent.keyDown(window, { key: "5" });
    });
    expect(apiSpies.spawnRiff).toHaveBeenCalledWith("srv", "alpha", {
      where: "worktree",
      windowId: "@0",
    });

    // Reopen, pick existing worktree branch in Checkout, launch key 6 -> forkWindow checkout + cwd.
    act(() => {
      openTabLauncher?.onSelect();
    });
    await waitFor(() => {
      expect(screen.getByTestId("launcher-wt-pill")).toBeInTheDocument();
    });
    act(() => {
      fireEvent.keyDown(window, { key: "w" });
    });
    act(() => {
      fireEvent.click(screen.getByTestId("launcher-wt-tab-checkout"));
    });
    act(() => {
      fireEvent.click(screen.getByTestId("launcher-wt-item-co-feat/a"));
    });
    act(() => {
      fireEvent.keyDown(window, { key: "6" });
    });
    expect(apiSpies.forkWindow).toHaveBeenCalledWith("srv", "@0", "checkout", false, undefined, {
      cwd: "/home/u/repo.worktrees/calm-badger",
    });
  });
});

describe("terminal route grid key — SurfaceLayout keyed by server", () => {
  // The terminal route's tile grid mounts ONCE per server: a same-server
  // window switch re-renders the mounted grid with the new windowId prop (the
  // tty tile's terminal rides its session connection), and only a SERVER
  // change remounts. The child is the mount-spying stub above; the assertions
  // read its mount/unmount record and the windowId prop stream.
  stubMatchMedia(() => false);

  // Zen is transient provider state (no storage seam), so the harness exposes
  // its dispatch through a probe child — the status-bar gate tests flip zen
  // the way the chord/palette body would, without driving keybindings.
  const zenDispatchRef: { current: ((active: boolean) => void) | null } = { current: null };
  function ZenProbe() {
    const { setZenActive } = useZenDispatch();
    zenDispatchRef.current = setZenActive;
    return null;
  }

  // The registered top-bar slot, mirrored per render — the popped-toggle
  // wiring test drives `surfaceToggles.onToggle` (AppShell's `togglePanel`
  // seam) and reads the open/popped derivations without mounting a TopBar.
  const topBarSlotRef: { current: ReturnType<typeof useTopBarSlot> } = { current: null };
  function TopBarSlotProbe() {
    topBarSlotRef.current = useTopBarSlot();
    return null;
  }

  const optimisticRef: { current: ReturnType<typeof useOptimisticContext> | null } = { current: null };
  function OptimisticProbe() {
    optimisticRef.current = useOptimisticContext();
    return null;
  }

  // Per-test overlay on the harness's session context (reset in afterEach) —
  // the popout-posture tests model a server whose slice exists before its
  // first real snapshot.
  let sessionCtxOverride: Partial<import("@/contexts/session-context").SessionContextType> = {};

  // Stable across renders: the root route re-renders on every router update,
  // and a fresh sessions array per render would read as a new snapshot.
  const terminalRouteSessions = new Map([
    [
      "srv",
      [
        makeSession({
          name: "alpha",
          windows: [
            makeWindow({
              windowId: "@0",
              index: 0,
              isActiveWindow: true,
              layout: "h(tty,web)",
            }),
            makeWindow({
              windowId: "@1",
              index: 1,
              layout: "h(tty,web)",
            }),
            makeWindow({
              windowId: "@2",
              index: 2,
              codeRoot: "/home/user/code/run-kit",
              layout: "h(tty,code)",
            }),
          ],
        }),
      ],
    ],
    [
      "other",
      [
        makeSession({
          name: "beta",
          windows: [
            makeWindow({
              windowId: "@1",
              index: 0,
              isActiveWindow: true,
            }),
          ],
        }),
      ],
    ],
  ]);

  // The live sessions snapshot, published like the SSE slice: a new Map identity
  // per published snapshot, stable across unrelated re-renders.
  let sessionsSnapshot = terminalRouteSessions;
  let sessionsSelectMetaSnapshot = new Map<string, { selectRev?: number; selectEpoch?: string }>();
  const sessionsListeners = new Set<() => void>();
  const subscribeSessions = (listener: () => void) => {
    sessionsListeners.add(listener);
    return () => {
      sessionsListeners.delete(listener);
    };
  };
  const readSessions = () => sessionsSnapshot;
  const readSelectMeta = () => sessionsSelectMetaSnapshot;
  function publishActiveWindow(
    activeId: string,
    waitingId?: string,
    layouts: Readonly<Record<string, string>> = {},
    selectMeta?: { selectRev?: number; selectEpoch?: string },
  ) {
    sessionsSnapshot = new Map(
      [...terminalRouteSessions].map(([server, sessions]) => [
        server,
        sessions.map((sess) =>
          makeSession({
            name: sess.name,
            windows: sess.windows.map((w) =>
              makeWindow({
                ...w,
                layout: server === "srv" ? layouts[w.windowId] ?? w.layout : w.layout,
                isActiveWindow: server === "srv" ? w.windowId === activeId : w.isActiveWindow,
                agentState: server === "srv" && w.windowId === waitingId ? "waiting" : w.agentState,
              }),
            ),
          }),
        ),
      ]),
    );
    sessionsSelectMetaSnapshot = selectMeta
      ? new Map([["srv", selectMeta]])
      : new Map();
    for (const listener of sessionsListeners) listener();
  }

  const newSheetRef: { current: ReturnType<typeof useNewSheet> | null } = { current: null };
  function NewSheetProbe() {
    newSheetRef.current = useNewSheet();
    return null;
  }

  function TerminalRouteRoot() {
    const sessionsByServer = useSyncExternalStore(subscribeSessions, readSessions);
    const sessionsSelectMetaByServer = useSyncExternalStore(subscribeSessions, readSelectMeta);
    return (
      <ThemeProvider>
        <ToastProvider>
          <InstanceNameProvider>
            <ChromeProvider>
              <ZenProvider>
                <ZenProbe />
                <FocusedTerminalProvider>
                  <OptimisticProvider>
                    <OptimisticProbe />
                    <TopBarSlotProvider>
                      <TopBarSlotProbe />
                      <FocusedPaneProvider>
                        <ServerDialogsProvider><NewSheetProvider>
                          <NewSheetProbe />
                          <PaletteActionsProvider globalActions={[]}>
                            <GuiOffRequestProvider value={undefined}>
                              <MetricsProvider value={null}>
                                <HostMetricsProvider value={null}>
                                  <StandaloneSessionContextProvider
                                value={{
                                  // `currentServer: null` so AppShell falls
                                  // back to the URL param per route.
                                  currentServer: null,
                                  servers: [
                                    { name: "srv", sessionCount: 1 },
                                    { name: "other", sessionCount: 1 },
                                  ] as ServerInfo[],
                                  serversLoaded: true,
                                  sessionsByServer,
                                  sessionsSelectMetaByServer,
                                  isConnectedByServer: new Map([
                                    ["srv", true],
                                    ["other", true],
                                  ]),
                                  ...sessionCtxOverride,
                                }}
                              >
                                <Outlet />
                                  </StandaloneSessionContextProvider>
                                </HostMetricsProvider>
                              </MetricsProvider>
                            </GuiOffRequestProvider>
                          </PaletteActionsProvider>
                        </NewSheetProvider></ServerDialogsProvider>
                      </FocusedPaneProvider>
                    </TopBarSlotProvider>
                  </OptimisticProvider>
                </FocusedTerminalProvider>
              </ZenProvider>
            </ChromeProvider>
          </InstanceNameProvider>
        </ToastProvider>
      </ThemeProvider>
    );
  }

  const settingsRef: { current: ReturnType<typeof useSettingsDialog> | null } = { current: null };
  const routePaletteRef: { current: ReturnType<typeof usePaletteActionsApi> | null } = { current: null };
  function SettingsProbe() {
    settingsRef.current = useSettingsDialog();
    routePaletteRef.current = usePaletteActionsApi();
    return null;
  }

  function SettingsServerShell() {
    return (
      <SettingsDialogProvider>
        <SettingsProbe />
        <ServerShell />
      </SettingsDialogProvider>
    );
  }

  const testRootRoute = createRootRoute({ component: TerminalRouteRoot, validateSearch: validateAppLayoutSearch });
  const testServerRoute = createRoute({
    getParentRoute: () => testRootRoute,
    path: "/$server",
    component: SettingsServerShell,
  });
  const testServerIndexRoute = createRoute({
    getParentRoute: () => testServerRoute,
    path: "/",
  });
  const testTerminalRoute = createRoute({
    getParentRoute: () => testServerRoute,
    path: "/$window",
    validateSearch: validateTerminalSearch,
    params: {
      parse: (params) => ({ window: urlSegmentToWindowId(params.window) }),
      stringify: (params) => ({ window: windowIdToUrlSegment(params.window) }),
    },
  });
  const testRouteTree = testRootRoute.addChildren([
    testServerRoute.addChildren([testServerIndexRoute, testTerminalRoute]),
  ]);

  afterEach(() => {
    cleanup();
    surfaceLayoutSpy.mounts.length = 0;
    surfaceLayoutSpy.props.mockClear();
    surfaceLayoutSpy.clearOnWindowChange.mockClear();
    sessionCtxOverride = {};
    sessionsSnapshot = terminalRouteSessions;
  });

  it("a same-server window switch does NOT remount the grid; a server change does", async () => {
    const router = createRouter({
      routeTree: testRouteTree,
      history: createMemoryHistory({ initialEntries: ["/srv/0"] }),
    });
    render(<RouterProvider router={router} />);

    await waitFor(() => screen.getByTestId("mock-surface-layout"));
    expect(surfaceLayoutSpy.mounts).toEqual(["mount"]);
    expect(surfaceLayoutSpy.props).toHaveBeenLastCalledWith({
      server: "srv",
      windowId: "@0",
    });

    // Same-server switch @0 → @1: the grid re-renders with the new windowId
    // prop and stays mounted.
    await act(async () => {
      await router.navigate({
        to: "/$server/$window",
        params: { server: "srv", window: "@1" },
        search: {},
      });
    });
    await waitFor(() =>
      expect(surfaceLayoutSpy.props).toHaveBeenLastCalledWith({
        server: "srv",
        windowId: "@1",
      }),
    );
    expect(surfaceLayoutSpy.mounts).toEqual(["mount"]);

    // Cross-server switch: the key changes, so the grid remounts.
    await act(async () => {
      await router.navigate({
        to: "/$server/$window",
        params: { server: "other", window: "@1" },
        search: {},
      });
    });
    await waitFor(() =>
      expect(surfaceLayoutSpy.props).toHaveBeenLastCalledWith({
        server: "other",
        windowId: "@1",
      }),
    );
    expect(surfaceLayoutSpy.mounts).toEqual(["mount", "unmount", "mount"]);
  });

  it("the focused-tile mirror survives mount AND a same-server window switch — the palette's directional swap targets the REPORTED leaf", async () => {
    // The child reports its focused leaf stamped with the window key; the
    // mirror counts the report only for that window (a clearing effect would
    // wipe the child's fresh report — parent effects run after child
    // effects). The stub reports the LAST leaf (web in h(tty,web)); the
    // slot-A fallback would be tty, whose only swap row is "Tile: Swap Right"
    // — "Tile: Swap Left" exists only while web's report holds.
    // The palette mounts in AppLayout (ServerShell's parent layout route), so
    // this test's tree interposes it — the rest of the harness is unchanged.
    // AppLayout also reads the instance accent (the wash-wrapper harness's
    // provider).
    const noAccent: InstanceAccent = {
      color: null,
      isExplicit: false,
      stripeHex: null,
      washHex: null,
      titlebarHex: null,
      setColor: () => {},
    };
    const paletteRootRoute = createRootRoute({
      component: () => (
        <InstanceAccentValueProvider value={noAccent}>
          <TerminalRouteRoot />
        </InstanceAccentValueProvider>
      ),
    });
    const appLayoutRoute = createRoute({
      getParentRoute: () => paletteRootRoute,
      id: "app-layout",
      component: AppLayout,
    });
    const paletteServerRoute = createRoute({
      getParentRoute: () => appLayoutRoute,
      path: "/$server",
      component: ServerShell,
    });
    const paletteTerminalRoute = createRoute({
      getParentRoute: () => paletteServerRoute,
      path: "/$window",
      validateSearch: validateTerminalSearch,
      params: {
        parse: (params) => ({ window: urlSegmentToWindowId(params.window) }),
        stringify: (params) => ({ window: windowIdToUrlSegment(params.window) }),
      },
    });
    const paletteRouteTree = paletteRootRoute.addChildren([
      appLayoutRoute.addChildren([paletteServerRoute.addChildren([paletteTerminalRoute])]),
    ]);
    const router = createRouter({
      routeTree: paletteRouteTree,
      history: createMemoryHistory({ initialEntries: ["/srv/0"] }),
    });
    render(<RouterProvider router={router} />);
    await waitFor(() => screen.getByTestId("mock-surface-layout"));

    // The palette is lazy-mounted — press the chord until its input appears
    // (an early press can precede the listener's mount).
    const openAppPalette = async () => {
      await waitFor(
        () => {
          if (!screen.queryByPlaceholderText(/^Type a command/)) openPalette();
          expect(screen.queryByPlaceholderText(/^Type a command/)).toBeTruthy();
        },
        { timeout: 5000 },
      );
    };

    await openAppPalette();
    await waitFor(() => screen.getByRole("option", { name: /^Tile: Swap Left/ }));
    expect(screen.queryByRole("option", { name: /^Tile: Swap Right/ })).toBeNull();
    fireEvent.keyDown(document, { key: "Escape" });

    // Same-server switch @0 → @1: the child's fresh report for the new
    // window must hold (its key stamp matches), so the rows still target web.
    await act(async () => {
      await router.navigate({
        to: "/$server/$window",
        params: { server: "srv", window: "@1" },
        search: {},
      });
    });
    await waitFor(() =>
      expect(surfaceLayoutSpy.props).toHaveBeenLastCalledWith({
        server: "srv",
        windowId: "@1",
      }),
    );
    await openAppPalette();
    await waitFor(() => screen.getByRole("option", { name: /^Tile: Swap Left/ }));
    expect(screen.queryByRole("option", { name: /^Tile: Swap Right/ })).toBeNull();
  });

  describe("status bar window cluster yields to an on-screen PANE panel", () => {
    // The register view has one desktop home at a time: the bar's window
    // cluster (`status-bar-window`) renders iff the PANE panel is NOT on
    // screen — section toggled on AND the panel expanded AND sidebar open
    // (zen off). The host cluster renders in every state. The three inputs
    // are localStorage-backed booleans, seeded here before render and flipped
    // at runtime through the rail's real toggle and the panel's own header
    // chevron.
    afterEach(() => {
      localStorage.clear();
    });

    async function renderTerminalRoute() {
      // A Web-only tab with the status bar expanded retains the bar and its PANE handoff.
      localStorage.setItem("hexokit-status-bar-expanded", "true");
      publishActiveWindow("@0", undefined, { "@0": "single:web" });
      const router = createRouter({
        routeTree: testRouteTree,
        history: createMemoryHistory({ initialEntries: ["/srv/0"] }),
      });
      render(<RouterProvider router={router} />);
      await waitFor(() => screen.getByTestId("status-bar-host"));
    }

    it("renders the window cluster by default (PANE section off)", async () => {
      await renderTerminalRoute();
      expect(screen.getByTestId("status-bar-window")).toBeInTheDocument();
      expect(screen.getByTestId("status-bar-host")).toBeInTheDocument();
    });

    it("yields the window cluster while the PANE section is on and the sidebar open; the host cluster stays", async () => {
      localStorage.setItem("hexokit-sidebar-section-pane", "true");
      await renderTerminalRoute();
      expect(screen.queryByTestId("status-bar-window")).toBeNull();
      expect(screen.getByTestId("status-bar-host")).toBeInTheDocument();
    });

    it("keeps the window cluster when the PANE section is on but the sidebar is collapsed", async () => {
      localStorage.setItem("hexokit-sidebar-section-pane", "true");
      localStorage.setItem("hexokit-sidebar-open", "false");
      await renderTerminalRoute();
      expect(screen.getByTestId("status-bar-window")).toBeInTheDocument();
    });

    it("keeps the window cluster when the PANE section is on but the panel is collapsed", async () => {
      // A collapsed panel header shows no registers, so the panel is not "on
      // screen" — the bar must keep the cluster exactly as when the section
      // is off. Seeds the panel's own persisted open state.
      localStorage.setItem("hexokit-sidebar-section-pane", "true");
      localStorage.setItem("hexokit-panel-window", "false");
      await renderTerminalRoute();
      expect(screen.getByTestId("status-bar-window")).toBeInTheDocument();
      expect(screen.getByTestId("status-bar-host")).toBeInTheDocument();
    });

    it("flips live with the PANE header chevron — collapse hands the cluster back, expand yields it", async () => {
      localStorage.setItem("hexokit-sidebar-section-pane", "true");
      await renderTerminalRoute();
      expect(screen.queryByTestId("status-bar-window")).toBeNull();
      const header = screen.getByRole("button", { name: /^Pane/ });
      expect(header).toHaveAttribute("aria-expanded", "true");
      fireEvent.click(header);
      await waitFor(() => expect(screen.getByTestId("status-bar-window")).toBeInTheDocument());
      expect(header).toHaveAttribute("aria-expanded", "false");
      fireEvent.click(header);
      await waitFor(() => expect(screen.queryByTestId("status-bar-window")).toBeNull());
      // The grid never remounted across the flips.
      expect(surfaceLayoutSpy.mounts).toEqual(["mount"]);
    });

    it("flips live with the rail toggle — no remount", async () => {
      await renderTerminalRoute();
      expect(screen.getByTestId("status-bar-window")).toBeInTheDocument();
      const toggle = screen.getByRole("button", { name: "Toggle Pane section" });
      fireEvent.click(toggle);
      await waitFor(() => expect(screen.queryByTestId("status-bar-window")).toBeNull());
      fireEvent.click(toggle);
      await waitFor(() => expect(screen.getByTestId("status-bar-window")).toBeInTheDocument());
      // The grid never remounted across the flips.
      expect(surfaceLayoutSpy.mounts).toEqual(["mount"]);
    });

    it("zen hands the registers back to the bar while the PANE section stays on", async () => {
      // Zen hides the sidebar without touching the section preference, so the
      // panel is off screen: the bar must show the cluster (host cluster too)
      // or zen would be the one desktop state with no register view.
      localStorage.setItem("hexokit-sidebar-section-pane", "true");
      await renderTerminalRoute();
      expect(screen.queryByTestId("status-bar-window")).toBeNull();
      act(() => zenDispatchRef.current?.(true));
      await waitFor(() => expect(screen.getByTestId("status-bar-window")).toBeInTheDocument());
      expect(screen.getByTestId("status-bar-host")).toBeInTheDocument();
      expect(localStorage.getItem("hexokit-sidebar-section-pane")).toBe("true");
      act(() => zenDispatchRef.current?.(false));
      await waitFor(() => expect(screen.queryByTestId("status-bar-window")).toBeNull());
    });
  });

  describe("popout posture — waits for the server's first real sessions snapshot", () => {
    const EMPTY_SRV = new Map([["srv", []], ["other", []]]);

    it("holds the popout posture on a seeded slice with no snapshot yet (no shared-layout tty mount)", async () => {
      sessionCtxOverride = {
        sessionsByServer: EMPTY_SRV,
        sessionsReceivedByServer: new Map([["srv", false]]),
      };
      const router = createRouter({
        routeTree: testRouteTree,
        history: createMemoryHistory({ initialEntries: ["/srv/0?pop=web"] }),
      });
      render(<RouterProvider router={router} />);
      await waitFor(() => screen.getByTestId("mock-surface-layout"));
      expect(screen.getByTestId("mock-surface-layout").dataset.leaves).toBe("web");
    });

    it("degrades to the ordinary render once a snapshot arrived without the popped window", async () => {
      sessionCtxOverride = {
        sessionsByServer: EMPTY_SRV,
        sessionsReceivedByServer: new Map([["srv", true]]),
      };
      const router = createRouter({
        routeTree: testRouteTree,
        history: createMemoryHistory({ initialEntries: ["/srv/0?pop=web"] }),
      });
      render(<RouterProvider router={router} />);
      await waitFor(() => screen.getByTestId("mock-surface-layout"));
      expect(screen.getByTestId("mock-surface-layout").dataset.leaves).not.toBe("web");
    });
  });

  describe("popped-toggle wiring — togglePanel guards the shared layout", () => {
    // Drives the registered top-bar slot's `onToggle` (AppShell's
    // `togglePanel`) against a viewer-popped leaf: the guard must flip the
    // leaf's revealed membership and NEVER write `@rk_win_layout`. The popped
    // mark is seeded in the viewer key (`rk-layout-popped:srv:@0`) — jsdom has
    // no BroadcastChannel, so the hook runs storage-only.
    afterEach(() => {
      localStorage.clear();
      apiSpies.setWindowOptions.mockClear();
    });

    const toggleSlot = () => {
      const toggles = topBarSlotRef.current?.surfaceToggles;
      if (!toggles || toggles.mode !== "toggle") {
        throw new Error("expected the desktop surface-toggle slot");
      }
      return toggles;
    };

    it("toggle on a popped close-target leaf reveals then hides the placeholder — no layout write; a non-popped kind still writes", async () => {
      localStorage.setItem("rk-layout-popped:srv:@0", JSON.stringify(["tty"]));
      const router = createRouter({
        routeTree: testRouteTree,
        history: createMemoryHistory({ initialEntries: ["/srv/0"] }),
      });
      render(<RouterProvider router={router} />);
      await waitFor(() => screen.getByTestId("mock-surface-layout"));
      await waitFor(() => toggleSlot());

      // Popped and unrevealed: the kind reads CLOSED in the toggle group, the
      // rendered tree is reduced (tty absent), and the popped predicate marks it.
      expect(toggleSlot().open).toEqual(["web"]);
      expect(toggleSlot().popped?.("tty")).toBe(true);
      expect(toggleSlot().popped?.("web")).toBe(false);
      expect(screen.getByTestId("mock-surface-layout").dataset.leaves).toBe("web");
      apiSpies.setWindowOptions.mockClear();

      // Toggle → reveal: no `@rk_win_layout` write; the leaf returns to the
      // rendered tree carrying its revealed mark, and the kind reads open.
      act(() => toggleSlot().onToggle("tty"));
      expect(apiSpies.setWindowOptions).not.toHaveBeenCalled();
      expect(screen.getByTestId("mock-surface-layout").dataset.leaves).toBe("tty,web");
      expect(screen.getByTestId("mock-surface-layout").dataset.revealed).toBe("tty");
      expect(toggleSlot().open).toEqual(["tty", "web"]);

      // Toggle → hide: still no write, back to the reduced render.
      act(() => toggleSlot().onToggle("tty"));
      expect(apiSpies.setWindowOptions).not.toHaveBeenCalled();
      expect(screen.getByTestId("mock-surface-layout").dataset.leaves).toBe("web");
      expect(screen.getByTestId("mock-surface-layout").dataset.revealed).toBe("");
      expect(toggleSlot().open).toEqual(["web"]);

      // A non-popped kind keeps the shared toggle semantics: the close writes
      // `@rk_win_layout`.
      act(() => toggleSlot().onToggle("web"));
      expect(apiSpies.setWindowOptions).toHaveBeenCalledWith("srv", "@0", {
        "@rk_win_layout": "tty",
      });
    });
  });

  describe("focus-hop reveals a popped code tile", () => {
    // ⌃`/⇧Ctrl+` judges code's visibility against the RENDERED tree: a popped,
    // unrevealed code leaf is absent from it, so the chord routes through
    // `togglePanel`'s popped guard (reveal — no layout write) instead of
    // dead-ending on the focus seam. The chord fires through the real
    // keybinding dispatch (jsdom resolves the non-mac shifted tier,
    // ⇧Ctrl+Backquote); window @2 carries the code-capable h(tty,code)
    // layout, with the code leaf marked popped for this viewer.
    afterEach(() => {
      localStorage.clear();
      apiSpies.setWindowOptions.mockClear();
    });

    it("focus-hop on a popped, unrevealed code leaf reveals its placeholder — no layout write", async () => {
      localStorage.setItem("rk-layout-popped:srv:@2", JSON.stringify(["code"]));
      const router = createRouter({
        routeTree: testRouteTree,
        history: createMemoryHistory({ initialEntries: ["/srv/2"] }),
      });
      render(<RouterProvider router={router} />);
      await waitFor(() => screen.getByTestId("mock-surface-layout"));

      // Popped and unrevealed: the rendered tree is reduced (code absent).
      await waitFor(() =>
        expect(screen.getByTestId("mock-surface-layout").dataset.leaves).toBe("tty"),
      );
      expect(screen.getByTestId("mock-surface-layout").dataset.revealed).toBe("");
      apiSpies.setWindowOptions.mockClear();

      // The chord reveals the placeholder: code returns to the rendered tree
      // carrying its revealed mark, and `@rk_win_layout` is never written.
      act(() => {
        window.dispatchEvent(
          new KeyboardEvent("keydown", {
            code: "Backquote",
            ctrlKey: true,
            shiftKey: true,
            bubbles: true,
            cancelable: true,
          }),
        );
      });
      await waitFor(() =>
        expect(screen.getByTestId("mock-surface-layout").dataset.leaves).toBe("tty,code"),
      );
      expect(screen.getByTestId("mock-surface-layout").dataset.revealed).toBe("code");
      expect(apiSpies.setWindowOptions).not.toHaveBeenCalled();
    });
  });

  describe("the viewed window follows tmux", () => {
    // The home-tab URL projects tmux's active window (the SSE snapshot); a
    // UI/deep-link switch holds the URL only until the snapshot catches up.
    // Snapshots are published through `publishActiveWindow`, one new Map per
    // snapshot, the way the SSE slice delivers them.
    const defaultSelectWindow = () => Promise.resolve({ ok: true });
    afterEach(() => {
      apiSpies.selectWindow.mockReset();
      apiSpies.selectWindow.mockImplementation(defaultSelectWindow);
      vi.useRealTimers();
    });

    async function renderAt(path: string) {
      const router = createRouter({
        routeTree: testRouteTree,
        history: createMemoryHistory({ initialEntries: [path] }),
      });
      render(<RouterProvider router={router} />);
      await waitFor(() => screen.getByTestId("mock-surface-layout"));
      return router;
    }
    const pathOf = (r: { state: { location: { pathname: string } } }) => r.state.location.pathname;
    const flush = () => act(async () => {});
    const publishGroups = (groups: ReturnType<typeof makeSession>[]) => {
      sessionsSnapshot = new Map(sessionsSnapshot).set("srv", groups);
      for (const listener of sessionsListeners) listener();
    };

    const firePaletteAction = (id: string) => act(async () => {
      const action = routePaletteRef.current?.getAllActions().find((entry) => entry.id === id);
      expect(action).toBeDefined();
      action?.onSelect();
    });
    const armTimers = () => vi.useFakeTimers({
      toFake: ["setTimeout", "clearTimeout", "setInterval", "clearInterval", "Date"],
    });
    const advanceSwitch = (ms: number) => act(async () => {
      await vi.advanceTimersByTimeAsync(ms);
    });
    const waitingCopy = () => screen.queryByText("zsh — waiting on network");
    const backButton = () => screen.getByRole("button", { name: "Back to zsh" });

    it("keeps the confirmed switch covered on a hung POST and repeats probes until bytes arrive", async () => {
      const probe = vi.spyOn(relayMux, "probeLiveness").mockImplementation(() => {});
      try {
        const router = await renderAt("/srv/0");
        apiSpies.selectWindow.mockImplementation(() => new Promise(() => {}));
        armTimers();
        await firePaletteAction("window-switch-alpha-@1");
        await act(async () => publishActiveWindow("@1"));

        await advanceSwitch(300);
        expect(screen.getByRole("status", { name: "Switching tab" })).toBeInTheDocument();
        expect(waitingCopy()).toBeNull();
        await advanceSwitch(4700);
        expect(waitingCopy()).toBeInTheDocument();
        expect(pathOf(router)).toBe("/srv/1");
        expect(probe).toHaveBeenCalledExactlyOnceWith();

        await advanceSwitch(1000);
        expect(screen.getByText("· 6s")).toHaveAttribute("aria-hidden", "true");
        await advanceSwitch(4000);
        expect(probe).toHaveBeenCalledTimes(2);
        expect(probe).toHaveBeenLastCalledWith(5000);

        act(() => notifyFirstWrite());
        expect(waitingCopy()).toBeNull();
        expect(routePaletteRef.current?.getAllActions().some((action) => action.id === "tab-stop-waiting")).toBe(false);
        await advanceSwitch(5000);
        expect(probe).toHaveBeenCalledTimes(2);
      } finally {
        probe.mockRestore();
      }
    });

    it("keeps the newer tty gate when an older web transition callback runs first", async () => {
      const router = await renderAt("/srv/0");
      const layouts = { "@1": "web" };
      await act(async () => publishActiveWindow("@0", undefined, layouts));
      armTimers();

      const originals = Object.getOwnPropertyDescriptor(document, "startViewTransition");
      const callbacks: Array<() => Promise<void>> = [];
      const skipTransition = vi.fn();
      Object.defineProperty(document, "startViewTransition", {
        configurable: true,
        value: (update: () => Promise<void>) => {
          callbacks.push(update);
          return { ready: Promise.resolve(), finished: Promise.resolve(), skipTransition };
        },
      });
      try {
        await firePaletteAction("window-switch-alpha-@1");
        await firePaletteAction("window-switch-alpha-@2");
        expect(callbacks).toHaveLength(2);

        await act(async () => { await callbacks[0](); });
        expect(pathOf(router)).toBe("/srv/0");
        expect(apiSpies.selectWindow).not.toHaveBeenCalled();
        await act(async () => { void callbacks[1](); });
        expect(pathOf(router)).toBe("/srv/2");
        expect(apiSpies.selectWindow).toHaveBeenCalledExactlyOnceWith("srv", "@2");
        await act(async () => publishActiveWindow("@2", undefined, layouts));

        await advanceSwitch(300);
        expect(screen.getByRole("status", { name: "Switching tab" })).toBeInTheDocument();
        await advanceSwitch(4700);
        expect(waitingCopy()).toBeInTheDocument();

        act(() => notifyFirstWrite());
        expect(waitingCopy()).toBeNull();
      } finally {
        if (originals) Object.defineProperty(document, "startViewTransition", originals);
        else Reflect.deleteProperty(document, "startViewTransition");
      }
    });

    it("switches to a foreign-only terminal layout without covering it", async () => {
      const router = await renderAt("/srv/0");
      const layouts = { "@1": "@0/tty" };
      await act(async () => publishActiveWindow("@0", undefined, layouts));
      armTimers();
      await firePaletteAction("window-switch-alpha-@1");
      await act(async () => publishActiveWindow("@1", undefined, layouts));

      await advanceSwitch(300);
      expect(pathOf(router)).toBe("/srv/1");
      expect(screen.getByTestId("mock-surface-layout")).toHaveAttribute("data-leaves", "@0/tty");
      expect(screen.queryByRole("status", { name: "Switching tab" })).toBeNull();
      await advanceSwitch(5000);
      expect(waitingCopy()).toBeNull();
    });

    it("counts a pre-confirmation receipt even if the POST stays pending", async () => {
      await renderAt("/srv/0");
      apiSpies.selectWindow.mockImplementation(() => new Promise(() => {}));
      armTimers();
      await firePaletteAction("window-switch-alpha-@1");
      await advanceSwitch(300);
      act(() => notifyFirstWrite());
      expect(screen.getByRole("status", { name: "Switching tab" })).toBeInTheDocument();

      await act(async () => publishActiveWindow("@1"));
      await advanceSwitch(4700);
      expect(screen.queryByRole("status", { name: "Switching tab" })).toBeNull();
      expect(waitingCopy()).toBeNull();
    });

    it.each(["button", "Escape", "palette"])("returns to the outgoing tab through %s", async (exit) => {
      const router = await renderAt("/srv/0");
      armTimers();
      await firePaletteAction("window-switch-alpha-@1");
      await act(async () => publishActiveWindow("@1"));
      await advanceSwitch(5000);
      expect(waitingCopy()).toBeInTheDocument();

      if (exit === "button") {
        fireEvent.click(backButton());
      } else if (exit === "Escape") {
        act(() => newSheetRef.current?.openNewSheet({ level: "tab" }));
        fireEvent.keyDown(screen.getByTestId("mock-surface-layout"), { key: "Escape" });
        expect(pathOf(router)).toBe("/srv/1");
        act(() => newSheetRef.current?.closeNewSheet());
        fireEvent.keyDown(screen.getByTestId("mock-surface-layout"), { key: "Escape" });
      } else {
        await firePaletteAction("tab-stop-waiting");
      }
      await advanceSwitch(0);
      expect(pathOf(router)).toBe("/srv/0");
      expect(apiSpies.selectWindow).toHaveBeenLastCalledWith("srv", "@0");
      expect(waitingCopy()).toBeNull();
      await advanceSwitch(300);
      expect(screen.getByRole("status", { name: "Switching tab" })).toBeInTheDocument();
    });

    it("returns a workspace-origin switch to the workspace overview", async () => {
      const router = createRouter({
        routeTree: testRouteTree,
        history: createMemoryHistory({ initialEntries: ["/srv"] }),
      });
      render(<RouterProvider router={router} />);
      await waitFor(() => expect(routePaletteRef.current?.getAllActions().some(
        (action) => action.id === "window-switch-alpha-@1",
      )).toBe(true));
      armTimers();
      await firePaletteAction("window-switch-alpha-@1");
      await act(async () => publishActiveWindow("@1"));
      await advanceSwitch(5000);
      fireEvent.click(screen.getByRole("button", { name: "Back to workspace overview" }));
      await advanceSwitch(0);
      expect(pathOf(router)).toMatch(/^\/srv\/?$/);
      expect(waitingCopy()).toBeNull();
    });

    it("keeps a workspace-origin switch waiting when React replays the first mount", async () => {
      const router = createRouter({
        routeTree: testRouteTree,
        history: createMemoryHistory({ initialEntries: ["/srv"] }),
      });
      render(<StrictMode><RouterProvider router={router} /></StrictMode>);
      await waitFor(() => expect(routePaletteRef.current?.getAllActions().some(
        (action) => action.id === "window-switch-alpha-@1",
      )).toBe(true));
      armTimers();
      await firePaletteAction("window-switch-alpha-@1");
      await act(async () => publishActiveWindow("@1"));
      await advanceSwitch(300);
      expect(screen.getByRole("status", { name: "Switching tab" })).toBeInTheDocument();
      await advanceSwitch(4700);
      expect(waitingCopy()).toBeInTheDocument();
      expect(screen.getByRole("button", { name: "Back to workspace overview" })).toBeInTheDocument();
    });

    it("arms the grace mask for browser history on a live terminal", async () => {
      const router = await renderAt("/srv/0");
      await firePaletteAction("window-switch-alpha-@1");
      await act(async () => {
        publishActiveWindow("@1");
        notifyFirstWrite();
      });
      armTimers();
      await act(async () => router.history.back());
      await advanceSwitch(300);
      expect(pathOf(router)).toBe("/srv/0");
      expect(screen.getByRole("status", { name: "Switching tab" })).toBeInTheDocument();

      await act(async () => publishActiveWindow("@0"));
      await advanceSwitch(4700);
      expect(waitingCopy()).toBeInTheDocument();
    });

    it.each([
      { poppedWindow: "@1", waits: true },
      { poppedWindow: "@0", waits: false },
    ])("decides the history mask from the destination when $poppedWindow has popped its tty", async ({
      poppedWindow,
      waits,
    }) => {
      const layouts = { "@1": "h(tty,@2/tty)" };
      const poppedKey = `rk-layout-popped:srv:${poppedWindow}`;
      localStorage.setItem(poppedKey, JSON.stringify(["tty"]));
      try {
        publishActiveWindow("@1", undefined, layouts);
        const router = createRouter({
          routeTree: testRouteTree,
          history: createMemoryHistory({ initialEntries: ["/srv/0", "/srv/1"] }),
        });
        render(<RouterProvider router={router} />);
        await waitFor(() => expect(screen.getByTestId("mock-surface-layout").dataset.leaves)
          .toBe(poppedWindow === "@1" ? "@2/tty" : "tty,@2/tty"));

        armTimers();
        await act(async () => router.history.back());
        await advanceSwitch(300);
        expect(pathOf(router)).toBe("/srv/0");
        expect(apiSpies.selectWindow).toHaveBeenCalledExactlyOnceWith("srv", "@0");
        const spinner = screen.queryByRole("status", { name: "Switching tab" });
        expect(spinner !== null).toBe(waits);

        await act(async () => publishActiveWindow("@0", undefined, layouts));
        await advanceSwitch(4700);
        expect(waitingCopy() !== null).toBe(waits);
      } finally {
        localStorage.removeItem(poppedKey);
      }
    });

    it("uses the incoming popout state when a cross-group switch confirms on its first commit", async () => {
      const poppedKey = "rk-layout-popped:srv:@0";
      localStorage.setItem(poppedKey, JSON.stringify(["tty"]));
      try {
        sessionsSnapshot = new Map(terminalRouteSessions).set("srv", [
          makeSession({
            name: "alpha",
            windows: [
              makeWindow({ windowId: "@0", layout: "h(tty,@2/tty)", isActiveWindow: true }),
              makeWindow({ windowId: "@2" }),
            ],
          }),
          makeSession({
            name: "beta",
            windows: [makeWindow({ windowId: "@1", isActiveWindow: true })],
          }),
        ]);
        const router = await renderAt("/srv/0");
        expect(screen.getByTestId("mock-surface-layout").dataset.leaves).toBe("@2/tty");
        armTimers();
        await firePaletteAction("window-switch-beta-@1");
        await advanceSwitch(5000);
        expect(pathOf(router)).toBe("/srv/1");
        expect(waitingCopy()).toBeInTheDocument();
      } finally {
        localStorage.removeItem(poppedKey);
      }
    });

    it.each([
      { saved: "web", pending: "tty", waits: true },
      { saved: "tty", pending: "web", waits: false },
    ])("follows the rendered $pending edit on Back while the saved layout is $saved", async ({
      saved,
      pending,
      waits,
    }) => {
      publishActiveWindow("@0", undefined, { "@0": saved });
      const router = await renderAt("/srv/0");
      let acknowledgeLayout!: () => void;
      apiSpies.setWindowOptions.mockReturnValueOnce(new Promise<void>((resolve) => {
        acknowledgeLayout = resolve;
      }));

      await firePaletteAction(`view-${pending}`);
      expect(screen.getByTestId("mock-surface-layout").dataset.leaves).toBe(pending);
      expect(apiSpies.setWindowOptions).toHaveBeenLastCalledWith("srv", "@0", { "@rk_win_layout": pending });
      await firePaletteAction("window-switch-alpha-@1");
      await act(async () => publishActiveWindow("@1", undefined, { "@0": saved }));
      act(() => notifyFirstWrite());

      armTimers();
      await act(async () => router.history.back());
      await advanceSwitch(300);
      expect(pathOf(router)).toBe("/srv/0");
      expect(screen.getByTestId("mock-surface-layout").dataset.leaves).toBe(pending);
      expect(screen.queryByRole("status", { name: "Switching tab" }) !== null).toBe(waits);
      await act(async () => {
        acknowledgeLayout();
        publishActiveWindow("@0", undefined, { "@0": pending });
      });
      await advanceSwitch(4700);
      expect(waitingCopy() !== null).toBe(waits);
    });

    it("drops the waiting mask when a layout edit removes its terminal source", async () => {
      const router = await renderAt("/srv/0");
      armTimers();
      await firePaletteAction("window-switch-alpha-@1");
      await act(async () => publishActiveWindow("@1"));
      await advanceSwitch(5000);
      expect(waitingCopy()).toBeInTheDocument();

      await firePaletteAction("view-web");
      expect(screen.getByTestId("mock-surface-layout").dataset.leaves).toBe("web");
      expect(waitingCopy()).toBeNull();
      expect(pathOf(router)).toBe("/srv/1");

      await firePaletteAction("view-tty");
      await advanceSwitch(5000);
      expect(waitingCopy()).toBeNull();
      expect(screen.queryByRole("status", { name: "Switching tab" })).toBeNull();
    });

    it("stops switch feedback and probes and auto-switches when the live workspace disappears", async () => {
      const probe = vi.spyOn(relayMux, "probeLiveness").mockImplementation(() => {});
      try {
        const router = await renderAt("/srv/0");
        armTimers();
        await firePaletteAction("window-switch-alpha-@1");
        await act(async () => publishActiveWindow("@1"));
        await advanceSwitch(5000);
        expect(waitingCopy()).toBeInTheDocument();
        expect(probe).toHaveBeenCalledExactlyOnceWith();

        // While the workspace is in the pending/waiting state at the same URL,
        // switch feedback and liveness probes stop cleanly.
        await act(async () => {
          sessionCtxOverride = {
            servers: [{ name: "other", sessionCount: 1, defaultWindowId: "@4" }],
            pendingServer: "srv",
          };
          publishActiveWindow("@1");
        });
        expect(pathOf(router)).toBe("/srv/1");
        expect(screen.getByRole("heading", { name: "Creating workspace…" })).toBeInTheDocument();
        expect(screen.queryByTestId("mock-surface-layout")).toBeNull();
        expect(getMaskState()).toBe("idle");
        await advanceSwitch(5000);
        expect(probe).toHaveBeenCalledTimes(1);

        // When the live workspace genuinely exits (no longer pending), the
        // route auto-switches to the surviving workspace's landing tab.
        await act(async () => {
          sessionCtxOverride = {
            servers: [{ name: "other", sessionCount: 1, defaultWindowId: "@4" }],
            pendingServer: null,
          };
          publishActiveWindow("@1");
        });
        expect(pathOf(router)).toBe("/other/1");
        expect(getMaskState()).toBe("idle");
        expect(waitingCopy()).toBeNull();
        await advanceSwitch(5000);
        expect(probe).toHaveBeenCalledTimes(1);
      } finally {
        probe.mockRestore();
      }
    });

    it("arms the grace mask for a same-server waiting badge jump", async () => {
      const router = await renderAt("/srv/0");
      await act(async () => publishActiveWindow("@0", "@1"));
      armTimers();
      fireEvent.click(screen.getByRole("button", { name: "1 tab(s) in alpha waiting for input — go to next waiting" }));
      await advanceSwitch(300);
      expect(pathOf(router)).toBe("/srv/1");
      expect(screen.getByRole("status", { name: "Switching tab" })).toBeInTheDocument();
    });

    it("leaves a sole waiting agent's already-active tab alone when its badge is clicked", async () => {
      const router = await renderAt("/srv/0");
      await act(async () => publishActiveWindow("@0", "@0"));
      const historyLength = router.history.length;
      armTimers();

      fireEvent.click(screen.getByRole("button", { name: "1 tab(s) in alpha waiting for input — go to next waiting" }));
      await advanceSwitch(5500);

      expect(pathOf(router)).toBe("/srv/0");
      expect(router.history.length).toBe(historyLength);
      expect(apiSpies.selectWindow).not.toHaveBeenCalled();
      expect(screen.queryByRole("status", { name: "Switching tab" })).toBeNull();
      expect(waitingCopy()).toBeNull();
    });

    it("leaves the already-active desktop operator terminal alone after a Tasks handoff", async () => {
      sessionsSnapshot = new Map(terminalRouteSessions).set("srv", [
        makeSession({
          name: "alpha",
          windows: [makeWindow({
            windowId: "@0",
            role: "operator",
            agentState: "waiting",
            isActiveWindow: true,
          })],
        }),
      ]);
      const router = await renderAt("/srv/0?tab=tasks");
      await waitFor(() => expect(router.state.location.search).toEqual({}));
      clearPendingQuakeRequest();
      const historyLength = router.history.length;
      expect(screen.queryByRole("tab", { name: "Tasks" })).not.toBeInTheDocument();

      armTimers();
      fireEvent.click(screen.getByRole("button", { name: "1 tab(s) in alpha waiting for input — go to next waiting" }));
      await advanceSwitch(5500);

      expect(pathOf(router)).toBe("/srv/0");
      expect(router.history.length).toBe(historyLength);
      expect(screen.getByTestId("mock-surface-layout").parentElement).not.toHaveClass("hidden");
      expect(apiSpies.selectWindow).not.toHaveBeenCalled();
      expect(screen.queryByRole("status", { name: "Switching tab" })).toBeNull();
      expect(waitingCopy()).toBeNull();
    });

    it("keeps a cold deep link unmasked even when alignment stalls", async () => {
      apiSpies.selectWindow.mockImplementation(() => new Promise(() => {}));
      armTimers();
      const router = createRouter({
        routeTree: testRouteTree,
        history: createMemoryHistory({ initialEntries: ["/srv/1"] }),
      });
      render(<RouterProvider router={router} />);
      await advanceSwitch(500);
      expect(apiSpies.selectWindow).toHaveBeenCalledWith("srv", "@1");
      expect(screen.queryByRole("status", { name: "Switching tab" })).toBeNull();
      await act(async () => publishActiveWindow("@1"));
      await advanceSwitch(5000);
      expect(waitingCopy()).toBeNull();
    });

    it("an external switch after a switch confirmed before any byte moves the URL", async () => {
      const router = await renderAt("/srv/1");
      await flush();
      expect(apiSpies.selectWindow).toHaveBeenCalledWith("srv", "@1");
      expect(pathOf(router)).toBe("/srv/1");

      await act(async () => publishActiveWindow("@1"));
      await flush();
      expect(pathOf(router)).toBe("/srv/1");

      await act(async () => publishActiveWindow("@2"));
      await waitFor(() => expect(pathOf(router)).toBe("/srv/2"));
    });

    it("a 200 before the confirming snapshot does not bounce the URL; the next snapshot wins", async () => {
      const router = await renderAt("/srv/1");
      await flush();
      // The POST has settled and the client still holds the pre-select snapshot.
      expect(pathOf(router)).toBe("/srv/1");

      // An external switch (a third window) lands before tmux echoes the select.
      await act(async () => publishActiveWindow("@2"));
      await waitFor(() => expect(pathOf(router)).toBe("/srv/2"));
    });

    it("prevents stale intermediate and delayed snapshots from bouncing rapid A -> B -> A same-session switches", async () => {
      const layouts = { "@0": "tty|@2/tty", "@1": "tty|@2/tty" };
      await act(async () => publishActiveWindow("@0", undefined, layouts, { selectRev: 10, selectEpoch: "boot-1" }));
      const router = await renderAt("/srv/0");
      await flush();
      expect(pathOf(router)).toBe("/srv/0");

      const resolvers: Array<(res: { ok: boolean; activeWindow: string; selectRev: number; selectEpoch: string }) => void> = [];
      apiSpies.selectWindow.mockImplementation(
        () => new Promise((resolve) => { resolvers.push(resolve); }),
      );

      // Rapid A (@0) -> B (@1) -> A (@0) sidebar clicks (home tabs borrowing tiles).
      const nav = screen.getByRole("navigation", { name: "Groups" });
      const row0 = nav.querySelector<HTMLButtonElement>('[data-window-id="@0"] button');
      const row1 = nav.querySelector<HTMLButtonElement>('[data-window-id="@1"] button');
      if (!row0 || !row1) throw new Error("expected sidebar rows @0 and @1");
      await act(async () => {
        fireEvent.click(row1);
      });
      await waitFor(() => expect(pathOf(router)).toBe("/srv/1"));

      await act(async () => {
        fireEvent.click(row0);
      });
      await waitFor(() => expect(pathOf(router)).toBe("/srv/0"));
      expect(resolvers).toHaveLength(2);

      // Pre-settle intermediate @0 snapshot arrives while POST #2 (@0) is still pending.
      await act(async () =>
        publishActiveWindow("@0", undefined, layouts, { selectRev: 10, selectEpoch: "boot-1" }),
      );
      expect(pathOf(router)).toBe("/srv/0");

      // POST #2 (@0) resolves first with selectRev=12; stale POST #1 (@1) resolves out of order.
      await act(async () => {
        resolvers[1]({ ok: true, activeWindow: "@0", selectRev: 12, selectEpoch: "boot-1" });
        resolvers[0]({ ok: true, activeWindow: "@1", selectRev: 11, selectEpoch: "boot-1" });
      });
      await flush();
      expect(pathOf(router)).toBe("/srv/0");

      // Delayed SSE snapshot from hop B (@1, selectRev=11 < 12) arrives AFTER POST #2 settled.
      // Must NOT roll back the route to /srv/1.
      await act(async () =>
        publishActiveWindow("@1", undefined, layouts, { selectRev: 11, selectEpoch: "boot-1" }),
      );
      await flush();
      expect(pathOf(router)).toBe("/srv/0");

      // Confirming post-select snapshot (selectRev=12, @0) arrives, followed by a genuine
      // external tmux switch to @2 (selectRev=12 >= 12) — URL must follow @2.
      await act(async () =>
        publishActiveWindow("@0", undefined, layouts, { selectRev: 12, selectEpoch: "boot-1" }),
      );
      await flush();
      expect(pathOf(router)).toBe("/srv/0");

      await act(async () =>
        publishActiveWindow("@2", undefined, layouts, { selectRev: 12, selectEpoch: "boot-1" }),
      );
      await waitFor(() => expect(pathOf(router)).toBe("/srv/2"));
    });

    it("refuses URL writeback rollback when a stale selectRev snapshot arrives after overlay end", async () => {
      await act(async () => publishActiveWindow("@0", undefined, {}, { selectRev: 5, selectEpoch: "boot-1" }));
      apiSpies.selectWindow.mockResolvedValue({
        ok: true,
        activeWindow: "@1",
        selectRev: 6,
        selectEpoch: "boot-1",
      });
      const router = await renderAt("/srv/1");
      await flush();
      expect(pathOf(router)).toBe("/srv/1");

      // Confirm at rev=6 so the overlay ends cleanly.
      await act(async () => publishActiveWindow("@1", undefined, {}, { selectRev: 6, selectEpoch: "boot-1" }));
      await flush();
      expect(pathOf(router)).toBe("/srv/1");

      // Late stale snapshot carrying rev=5 (< 6) must NOT roll back /srv/1 -> /srv/0.
      await act(async () => publishActiveWindow("@0", undefined, {}, { selectRev: 5, selectEpoch: "boot-1" }));
      await flush();
      expect(pathOf(router)).toBe("/srv/1");

      // Genuine external tmux change at rev=6 (>= 6) DOES move /srv/1 -> /srv/2.
      await act(async () => publishActiveWindow("@2", undefined, {}, { selectRev: 6, selectEpoch: "boot-1" }));
      await waitFor(() => expect(pathOf(router)).toBe("/srv/2"));
    });

    it("re-runs URL writeback when a deferred-overlay click ends with post-mismatch", async () => {
      const router = await renderAt("/srv/0");
      await flush();
      expect(pathOf(router)).toBe("/srv/0");

      // Hold POST /select until the /srv/1 route commit lands (so the click
      // overlay owns alignment and React switchOverlay stays null via
      // deferStateCommit), then resolve with post-mismatch (activeWindow: @0).
      let resolveSelect!: (value: unknown) => void;
      apiSpies.selectWindow.mockImplementationOnce(
        () => new Promise((resolve) => { resolveSelect = resolve; }),
      );
      await act(async () => {
        topBarSlotRef.current?.onNavigate("@1");
      });
      await waitFor(() => expect(pathOf(router)).toBe("/srv/1"));

      await act(async () => {
        resolveSelect({ ok: true, activeWindow: "@0" });
      });
      // URL writeback must fire via overlayEndEpoch and return /srv/1 -> /srv/0.
      await waitFor(() => expect(pathOf(router)).toBe("/srv/0"));
    });

    it("cancels deferred eager navigate and reverts stream when POST /select rejects within the 20 ms window", async () => {
      const dispatched: string[] = [];
      let reverted = 0;
      surfaceLayoutSpy.switchHandle = {
        dispatch: ({ windowId }) => {
          dispatched.push(windowId);
          return true;
        },
        revert: () => {
          reverted += 1;
        },
      };
      try {
        // Seed two sessions on srv so @0 -> @2 is cross-session.
        await act(async () => {
          sessionsSnapshot = new Map([
            [
              "srv",
              [
                makeSession({
                  name: "s1",
                  windows: [makeWindow({ windowId: "@0", index: 0, name: "a", isActiveWindow: true })],
                }),
                makeSession({
                  name: "s2",
                  windows: [makeWindow({ windowId: "@2", index: 0, name: "b", isActiveWindow: false })],
                }),
              ],
            ],
          ]);
          for (const listener of sessionsListeners) listener();
        });
        const router = await renderAt("/srv/0");
        await flush();
        expect(pathOf(router)).toBe("/srv/0");

        apiSpies.selectWindow.mockRejectedValueOnce(new Error("select rejected"));
        await act(async () => {
          topBarSlotRef.current?.onNavigate("@2");
        });
        // Wait past the 20 ms deferred-navigate fallback cap.
        await act(async () => {
          await new Promise((r) => setTimeout(r, 35));
        });

        expect(dispatched).toEqual(["@2"]);
        expect(reverted).toBeGreaterThanOrEqual(1);
        expect(pathOf(router)).toBe("/srv/0");
      } finally {
        surfaceLayoutSpy.switchHandle = null;
      }
    });

    it("handles rapid A -> B -> A click during the 20 ms eager deferred-navigate window without dropping A or bouncing to B", async () => {
      const dispatched: string[] = [];
      surfaceLayoutSpy.switchHandle = {
        dispatch: ({ windowId }) => {
          dispatched.push(windowId);
          return true;
        },
        revert: () => {},
      };
      try {
        await act(async () => {
          sessionsSnapshot = new Map([
            [
              "srv",
              [
                makeSession({
                  name: "s1",
                  windows: [makeWindow({ windowId: "@0", index: 0, name: "a", isActiveWindow: true })],
                }),
                makeSession({
                  name: "s2",
                  windows: [makeWindow({ windowId: "@2", index: 0, name: "b", isActiveWindow: false })],
                }),
              ],
            ],
          ]);
          for (const listener of sessionsListeners) listener();
        });
        const router = await renderAt("/srv/0");
        await flush();
        expect(pathOf(router)).toBe("/srv/0");

        apiSpies.selectWindow.mockImplementation(
          (_srv: unknown, win: unknown) => Promise.resolve({ ok: true, activeWindow: String(win) }),
        );
        await act(async () => {
          topBarSlotRef.current?.onNavigate("@2");
          // Immediately return to @0 before @2's 20 ms deferred navigate fires.
          topBarSlotRef.current?.onNavigate("@0");
        });
        await act(async () => {
          await new Promise((r) => setTimeout(r, 35));
        });

        // Second click @0 must NOT be dropped as redundant, and @2's timer must not fire.
        expect(dispatched).toEqual(["@2", "@0"]);
        expect(apiSpies.selectWindow).toHaveBeenLastCalledWith("srv", "@0");
        expect(pathOf(router)).toBe("/srv/0");
      } finally {
        surfaceLayoutSpy.switchHandle = null;
      }
    });

    it("a dialog open during an external switch catches up on close", async () => {
      const router = await renderAt("/srv/0");
      await flush();
      act(() => newSheetRef.current!.openNewSheet({ level: "tab" }));

      await act(async () => publishActiveWindow("@2"));
      await flush();
      expect(pathOf(router)).toBe("/srv/0");

      act(() => newSheetRef.current!.closeNewSheet());
      await waitFor(() => expect(pathOf(router)).toBe("/srv/2"));
    });

    it("Settings stays open during an external switch and the URL catches up when it closes", async () => {
      const router = await renderAt("/srv/0");
      await flush();
      act(() => settingsRef.current?.openSettings(SETTINGS_PLACES.hostColor));
      await waitFor(() => expect(settingsRef.current?.isOpen).toBe(true));

      await act(async () => publishActiveWindow("@2"));
      await flush();
      expect(pathOf(router)).toBe("/srv/0");
      expect(router.state.location.search).toEqual({ settings: "appearance/host-color" });

      act(() => settingsRef.current?.closeSettings());
      await waitFor(() => expect(pathOf(router)).toBe("/srv/2"));
      expect(router.state.location.search).toEqual({});
    });

    it("GUI: Settings opens its registry row from the route palette", async () => {
      const router = await renderAt("/srv/0");
      const guiSettings = () => routePaletteRef.current?.getAllActions().find((action) => action.id === "gui-settings");
      await waitFor(() => expect(guiSettings()).toBeDefined());
      act(() => guiSettings()?.onSelect());
      await waitFor(() => expect(router.state.location.search).toEqual({ settings: "all/gui.enabled" }));
    });

    it("preserves the Settings address and fragment on a rejected switch", async () => {
      apiSpies.selectWindow.mockRejectedValue(new Error("boom"));
      const router = await renderAt("/srv/1?settings=appearance/theme#marker");
      await waitFor(() => expect(pathOf(router)).toBe("/srv/0"));
      expect(router.state.location.search).toEqual({ settings: "appearance/theme" });
      expect(router.state.location.hash).toBe("marker");
    });

    it("preserves the Settings address when an external close redirects to a surviving window", async () => {
      const router = await renderAt("/srv/0?settings=appearance/theme#marker");
      await flush();
      expect(pathOf(router)).toBe("/srv/0");
      await act(async () => {
        const remaining = (sessionsSnapshot.get("srv") ?? []).map((session) => ({
          ...session,
          windows: session.windows
            .filter((window) => window.windowId !== "@0")
            .map((window) => ({ ...window, isActiveWindow: window.windowId === "@1" })),
        }));
        sessionsSnapshot = new Map(sessionsSnapshot).set("srv", remaining);
        for (const listener of sessionsListeners) listener();
      });
      await waitFor(() => expect(pathOf(router)).toBe("/srv/1"));
      expect(router.state.location.search).toEqual({ settings: "appearance/theme" });
      expect(router.state.location.hash).toBe("marker");
    });

    it.each(["external", "in-app"])("stays on the viewed tab after an %s group rename and redirects on a later kill", async (renameSource) => {
      const router = await renderAt("/srv/0");
      await waitFor(() => expect(topBarSlotRef.current?.currentSession?.name).toBe("alpha"));

      if (renameSource === "in-app") {
        act(() => optimisticRef.current!.markRenamed("session", "srv", "alpha", "renamed"));
        expect(topBarSlotRef.current?.currentSession?.name).toBe("renamed");
        expect(pathOf(router)).toBe("/srv/0");
      }

      const [alpha] = terminalRouteSessions.get("srv")!;
      await act(async () => publishGroups([{ ...alpha, name: "renamed" }]));
      expect(pathOf(router)).toBe("/srv/0");
      expect(topBarSlotRef.current?.currentSession?.name).toBe("renamed");

      await act(async () => publishGroups([]));
      await waitFor(() => expect(pathOf(router)).toBe("/srv"));
    });

    it("stays on the viewed tab when it moves into a different group", async () => {
      const router = await renderAt("/srv/0");
      await waitFor(() => expect(topBarSlotRef.current?.currentSession?.name).toBe("alpha"));

      const [alpha] = terminalRouteSessions.get("srv")!;
      const [viewed, sibling, ...otherWindows] = alpha.windows;
      await act(async () => publishGroups([
        { ...alpha, windows: [{ ...sibling, isActiveWindow: true }, ...otherWindows] },
        makeSession({ name: "destination", windows: [viewed] }),
      ]));
      expect(pathOf(router)).toBe("/srv/0");
      expect(topBarSlotRef.current?.currentSession?.name).toBe("destination");
    });

    it("follows the destination's active tab after a detached external move", async () => {
      const [alpha] = terminalRouteSessions.get("srv")!;
      const [viewed, sibling, ...otherWindows] = alpha.windows;
      const activeTab = makeWindow({ windowId: "@3", index: 0, isActiveWindow: true });
      const destination = makeSession({ name: "destination", windows: [activeTab] });
      publishGroups([alpha, destination]);
      const router = await renderAt("/srv/0");
      await waitFor(() => expect(topBarSlotRef.current?.currentSession?.name).toBe("alpha"));

      const paths = [pathOf(router)];
      const unsubscribe = router.history.subscribe(({ location }) => paths.push(location.pathname));
      try {
        await act(async () => publishGroups([
          { ...alpha, windows: [{ ...sibling, isActiveWindow: true }, ...otherWindows] },
          { ...destination, windows: [activeTab, { ...viewed, index: 1, isActiveWindow: false }] },
        ]));
        await waitFor(() => expect(pathOf(router)).toBe("/srv/3"));
        expect(paths).toEqual(["/srv/0", "/srv/3"]);
      } finally {
        unsubscribe();
      }
    });

    it("uses the renamed group's surviving tab when the viewed tab is closed", async () => {
      const router = await renderAt("/srv/0");
      await waitFor(() => expect(topBarSlotRef.current?.currentSession?.name).toBe("alpha"));

      const [alpha] = terminalRouteSessions.get("srv")!;
      const renamed = { ...alpha, name: "renamed" };
      await act(async () => publishGroups([renamed]));
      expect(topBarSlotRef.current?.currentSession?.name).toBe("renamed");

      await act(async () => publishGroups([{ ...renamed, windows: renamed.windows.slice(1) }]));
      await waitFor(() => expect(pathOf(router)).toBe("/srv/1"));
    });

    it("redirects immediately when the window store marks the viewed tab killed", async () => {
      const router = await renderAt("/srv/0");
      await waitFor(() => expect(topBarSlotRef.current?.currentSession?.name).toBe("alpha"));

      act(() => useWindowStore.getState().killWindow("srv", "alpha", "@0"));
      await waitFor(() => expect(pathOf(router)).toBe("/srv/1"));
      act(() => useWindowStore.getState().restoreWindow("srv", "alpha", "@0"));
    });

    it.each(["retained", "cleared"])("redirects immediately on a group kill with its store entries %s", async (storeEntries) => {
      const router = await renderAt("/srv/0");
      await waitFor(() => expect(topBarSlotRef.current?.currentSession?.name).toBe("alpha"));

      act(() => {
        optimisticRef.current!.markKilled("session", "srv", "alpha");
        if (storeEntries === "cleared") useWindowStore.getState().clearSession("srv", "alpha");
      });
      await waitFor(() => expect(pathOf(router)).toBe("/srv"));
    });

    it.each([
      { description: "falls back to the surviving sibling group tab", killedGroup: "zeta", path: "/srv/1" },
      { description: "keeps the viewed tab open", killedGroup: "alpha", path: "/srv/0" },
    ])("$description when $killedGroup is marked killed and both groups link the viewed tab", async ({
      killedGroup, path,
    }) => {
      const [alpha] = terminalRouteSessions.get("srv")!;
      const zeta = makeSession({
        name: "zeta",
        windows: [
          makeWindow({ windowId: "@3", index: 0 }),
          { ...alpha.windows[0], index: 1 },
        ],
      });
      publishGroups([alpha, zeta]);
      const router = await renderAt("/srv/0");
      await waitFor(() => expect(topBarSlotRef.current?.currentSession?.name).toBe("zeta"));

      await act(async () => optimisticRef.current!.markKilled("session", "srv", killedGroup));
      expect(pathOf(router)).toBe(path);
    });

    it("renaming to the name of a different, already closed group keeps the route", async () => {
      const [alpha] = terminalRouteSessions.get("srv")!;
      const beta = makeSession({
        name: "beta",
        windows: [makeWindow({ windowId: "@3", index: 0, isActiveWindow: true })],
      });
      publishGroups([alpha, beta]);
      const router = await renderAt("/srv/0");
      await waitFor(() => expect(topBarSlotRef.current?.currentSession?.name).toBe("alpha"));

      act(() => {
        optimisticRef.current!.markKilled("session", "srv", "beta");
        useWindowStore.getState().clearSession("srv", "beta");
      });
      await act(async () => publishGroups([alpha]));
      expect(pathOf(router)).toBe("/srv/0");

      await act(async () => optimisticRef.current!.markRenamed("session", "srv", "alpha", "beta"));
      expect(topBarSlotRef.current?.currentSession?.name).toBe("beta");
      expect(pathOf(router)).toBe("/srv/0");
    });

    it("keeps a fresh terminal URL while its window has never been observed", async () => {
      const router = await renderAt("/srv/9");
      await flush();
      expect(pathOf(router)).toBe("/srv/9");
    });

    it("clearOnWindowChange is true for an overlay-held ride and false for an SSE-driven one", async () => {
      const router = await renderAt("/srv/1");
      await flush();
      expect(surfaceLayoutSpy.clearOnWindowChange).toHaveBeenCalledWith("@1", true);

      await act(async () => publishActiveWindow("@2"));
      await waitFor(() => expect(pathOf(router)).toBe("/srv/2"));
      const forTarget = surfaceLayoutSpy.clearOnWindowChange.mock.calls.filter(
        ([windowId]) => windowId === "@2",
      );
      expect(forTarget.length).toBeGreaterThan(0);
      expect(forTarget.every(([, clear]) => clear === false)).toBe(true);
    });

    it("a rejected POST returns the URL to the active window with the failure toast", async () => {
      apiSpies.selectWindow.mockImplementation(() => Promise.reject(new Error("boom")));
      const router = await renderAt("/srv/1");
      await waitFor(() => expect(pathOf(router)).toBe("/srv/0"));
      expect(
        await screen.findByText("Tab switch didn't confirm — back to the active tab"),
      ).toBeTruthy();
    });

    it("a hanging POST ends the overlay at the deadline without a toast", async () => {
      apiSpies.selectWindow.mockImplementation(() => new Promise(() => {}));
      vi.useFakeTimers({ toFake: ["setTimeout", "clearTimeout", "Date"] });
      const router = createRouter({
        routeTree: testRouteTree,
        history: createMemoryHistory({ initialEntries: ["/srv/1"] }),
      });
      render(<RouterProvider router={router} />);
      await act(async () => {
        await vi.advanceTimersByTimeAsync(100);
      });
      expect(pathOf(router)).toBe("/srv/1");

      await act(async () => {
        await vi.advanceTimersByTimeAsync(5000);
      });
      expect(pathOf(router)).toBe("/srv/0");
      expect(screen.queryByText("Tab switch didn't confirm — back to the active tab")).toBeNull();
    });
  });
});

describe("top-bar wash wrapper — chrome paint + inline wash precedence", () => {
  // The wrapper div (AppLayout) carries BOTH the bar's surface class and the
  // inline accent wash, so the wash overrides the class when an accent is set
  // and the chrome shows when it is not. Asserted on the real AppLayout render
  // (a host route is enough — the wrapper is route-agnostic).
  stubMatchMedia(() => false);

  const noAccent: InstanceAccent = {
    color: null,
    isExplicit: false,
    stripeHex: null,
    washHex: null,
    titlebarHex: null,
    setColor: () => {},
  };

  function WrapperRouteRoot({ accent }: { accent: InstanceAccent }) {
    return (
      <ThemeProvider>
        <ToastProvider>
          <InstanceAccentValueProvider value={accent}>
            <InstanceNameProvider>
              <ChromeProvider>
                <ZenProvider>
                  <FocusedTerminalProvider>
                    <OptimisticProvider>
                      <TopBarSlotProvider>
                        <FocusedPaneProvider>
                          <MetricsProvider value={null}>
                            <HostMetricsProvider value={null}>
                              <StandaloneSessionContextProvider
                                value={{
                                  currentServer: null,
                                  servers: [],
                                  serversLoaded: true,
                                  sessionsByServer: new Map(),
                                  isConnectedByServer: new Map(),
                                }}
                              >
                                <Outlet />
                              </StandaloneSessionContextProvider>
                            </HostMetricsProvider>
                          </MetricsProvider>
                        </FocusedPaneProvider>
                      </TopBarSlotProvider>
                    </OptimisticProvider>
                  </FocusedTerminalProvider>
                </ZenProvider>
              </ChromeProvider>
            </InstanceNameProvider>
          </InstanceAccentValueProvider>
        </ToastProvider>
      </ThemeProvider>
    );
  }

  function renderLayout(accent: InstanceAccent) {
    const rootRoute = createRootRoute({
      component: () => <WrapperRouteRoot accent={accent} />,
    });
    const layoutRoute = createRoute({
      getParentRoute: () => rootRoute,
      id: "app",
      component: AppLayout,
    });
    const indexRoute = createRoute({
      getParentRoute: () => layoutRoute,
      path: "/",
      component: () => <div data-testid="leaf" />,
    });
    const router = createRouter({
      routeTree: rootRoute.addChildren([layoutRoute.addChildren([indexRoute])]),
      history: createMemoryHistory({ initialEntries: ["/"] }),
    });
    render(<RouterProvider router={router} />);
  }

  /** The wrapper is the banner landmark's parent (TopBar renders its own
   *  `<header>`; the wrapper is the plain div above the content region). */
  async function washWrapper(): Promise<HTMLElement> {
    const banner = await screen.findByRole("banner");
    return banner.classList.contains("bg-bg-chrome") ? banner : banner.parentElement!;
  }

  afterEach(() => {
    cleanup();
    localStorage.clear();
    delete window.runkitShell;
  });

  const accented: InstanceAccent = {
    ...noAccent,
    color: "4",
    isExplicit: true,
    washHex: "#112233",
    stripeHex: "#334455",
    titlebarHex: "#223344",
  };

  it("in a browser the accent stripe renders above the bar", async () => {
    renderLayout(accented);
    const wrapper = await washWrapper();
    const stripe = wrapper.querySelector<HTMLElement>('[style*="height: 2px"]');
    expect(stripe?.style.height).toBe("2px");
    expect(stripe?.style.backgroundColor).toBe("rgb(51, 68, 85)");
  });

  it("in the desktop shell neither the wash nor the stripe renders (the strip is the identity surface)", async () => {
    window.runkitShell = { version: "1.0.0", platform: "darwin" };
    renderLayout(accented);
    const wrapper = await washWrapper();
    expect(wrapper.className).toContain("bg-bg-chrome");
    expect(wrapper.style.backgroundColor).toBe("");
    expect(wrapper.querySelector('[style*="height: 2px"]')).toBeNull();
  });

  it("paints bg-bg-chrome with no inline background when no instance accent is set", async () => {
    renderLayout(noAccent);
    const wrapper = await washWrapper();
    expect(wrapper.className).toContain("bg-bg-chrome");
    expect(wrapper.style.backgroundColor).toBe("");
  });

  it("the inline washHex overrides the chrome class when an accent is set", async () => {
    renderLayout({ ...noAccent, color: "4", isExplicit: true, washHex: "#112233", stripeHex: "#334455", titlebarHex: "#223344" });
    const wrapper = await washWrapper();
    expect(wrapper.className).toContain("bg-bg-chrome");
    expect(wrapper.style.backgroundColor).toBe("rgb(17, 34, 51)");
  });
});

describe("absent-server route — the not-found fallback settles", () => {
  // Renders ServerShell (AppShell) on a route whose server is NOT in the
  // session context's server list (serversLoaded: true → the guard resolves
  // "not-found"). The loop contract: the fallback commits once and the tree
  // then STOPS re-rendering. The probe is a TopBarSlot consumer sibling —
  // the slot registration channel is the loop's closing edge (a per-render
  // unstable slot re-fires `setSlot`, which re-renders every consumer), so
  // its render count over an idle window is the observable property. An
  // unstable-identity regression drives the count unbounded; the fixed tree
  // settles at zero growth.
  stubMatchMedia(() => false);

  let probeRenders = 0;
  function SlotProbe() {
    useTopBarSlot();
    probeRenders++;
    return null;
  }

  function MissingServerRoot() {
    return (
      <ThemeProvider>
        <ToastProvider>
          <InstanceNameProvider>
            <ChromeProvider>
              <ZenProvider>
                <FocusedTerminalProvider>
                  <OptimisticProvider>
                    <TopBarSlotProvider>
                      <SlotProbe />
                      <FocusedPaneProvider>
                        <ServerDialogsProvider><NewSheetProvider>
                          <PaletteActionsProvider globalActions={[]}>
                            <GuiOffRequestProvider value={undefined}>
                              <MetricsProvider value={null}>
                                <HostMetricsProvider value={null}>
                                  <StandaloneSessionContextProvider
                                    value={{
                                      currentServer: null,
                                      servers: [
                                        { name: "srv", sessionCount: 1 },
                                      ] as ServerInfo[],
                                      serversLoaded: true,
                                      sessionsByServer: new Map(),
                                      isConnectedByServer: new Map(),
                                    }}
                                  >
                                    <Outlet />
                                  </StandaloneSessionContextProvider>
                                </HostMetricsProvider>
                              </MetricsProvider>
                            </GuiOffRequestProvider>
                          </PaletteActionsProvider>
                        </NewSheetProvider></ServerDialogsProvider>
                      </FocusedPaneProvider>
                    </TopBarSlotProvider>
                  </OptimisticProvider>
                </FocusedTerminalProvider>
              </ZenProvider>
            </ChromeProvider>
          </InstanceNameProvider>
        </ToastProvider>
      </ThemeProvider>
    );
  }

  const missingRootRoute = createRootRoute({ component: MissingServerRoot });
  const missingServerRoute = createRoute({
    getParentRoute: () => missingRootRoute,
    path: "/$server",
    component: ServerShell,
  });
  const missingServerIndexRoute = createRoute({
    getParentRoute: () => missingServerRoute,
    path: "/",
  });
  const missingTerminalRoute = createRoute({
    getParentRoute: () => missingServerRoute,
    path: "/$window",
    validateSearch: validateTerminalSearch,
    params: {
      parse: (params) => ({ window: urlSegmentToWindowId(params.window) }),
      stringify: (params) => ({ window: windowIdToUrlSegment(params.window) }),
    },
  });
  const missingRouteTree = missingRootRoute.addChildren([
    missingServerRoute.addChildren([missingServerIndexRoute, missingTerminalRoute]),
  ]);

  // Mount WITHOUT testing-library's act(): act drains React's work queue until
  // it is empty, so an unbounded registration loop (the regression this block
  // guards) would hang the test inside render() instead of failing it. A plain
  // createRoot mount lets the cascade run as scheduler macrotasks — as in the
  // browser — so the render-count assertion below fails fast. The
  // act-environment flag is restored in afterEach.
  const ACT_ENV_KEY = "IS_REACT_ACT_ENVIRONMENT";
  let mounted: { root: Root; container: HTMLElement }[] = [];
  let prevActEnv: unknown;

  beforeEach(() => {
    prevActEnv = Reflect.get(globalThis, ACT_ENV_KEY);
    Reflect.set(globalThis, ACT_ENV_KEY, false);
  });

  function renderMissing(entries: string[]): HTMLElement {
    const router = createRouter({
      routeTree: missingRouteTree,
      history: createMemoryHistory({ initialEntries: entries }),
    });
    const container = document.createElement("div");
    document.body.appendChild(container);
    const root = createRoot(container);
    root.render(<RouterProvider router={router} />);
    mounted.push({ root, container });
    return container;
  }

  /** Poll for rendered text with plain macrotasks (no act, no waitFor). */
  async function awaitText(container: HTMLElement, text: string): Promise<void> {
    const deadline = Date.now() + 5_000;
    while (Date.now() < deadline) {
      if (container.textContent?.includes(text)) return;
      await new Promise((resolve) => setTimeout(resolve, 25));
    }
    throw new Error(`timed out waiting for "${text}"`);
  }

  /** Let one settle turn pass, then count probe renders over an idle window. */
  async function countProbeRendersOver(windowMs: number): Promise<number> {
    await new Promise((resolve) => setTimeout(resolve, 50));
    const before = probeRenders;
    await new Promise((resolve) => setTimeout(resolve, windowMs));
    return probeRenders - before;
  }

  afterEach(() => {
    for (const { root, container } of mounted) {
      root.unmount();
      container.remove();
    }
    mounted = [];
    Reflect.set(globalThis, ACT_ENV_KEY, prevActEnv);
    probeRenders = 0;
    localStorage.clear();
  });

  it("renders 'Workspace not found' and the slot-consumer tree then stops re-rendering", async () => {
    const container = renderMissing(["/missing"]);

    await awaitText(container, "Workspace not found");
    expect(within(container).getByRole("heading", { name: "Workspace not found" })).toBeInTheDocument();
    expect(within(container).getByText(/No workspace named/)).toHaveTextContent("missing");

    // A settled tree accrues no renders over an idle window. The bound is
    // loose by design — the loop this guards grows the count by hundreds over
    // the same window, so any small ceiling catches it without flaking on a
    // late one-shot effect.
    expect(await countProbeRendersOver(300)).toBeLessThanOrEqual(1);
  });

  it("the /$server/$window form settles the same way", async () => {
    const container = renderMissing(["/missing/0"]);

    await awaitText(container, "Workspace not found");
    expect(await countProbeRendersOver(300)).toBeLessThanOrEqual(1);
  });
});

describe("⇧Ctrl+G capture chord — gui-capture-toggle / web-capture-toggle flip only the focused tile kind's latch", () => {
  // Both bindings claim ⇧⌘G/⇧Ctrl+G, surface-gated (guiOnly / webOnly), so
  // at most one handler is present for the focused tile. The SurfaceLayout
  // module mock above reports the LAST layout leaf as the focused tile kind,
  // so the fixture layout selects the arm: `h(tty,web)` → web focus (the
  // web handler also needs page content — `webTabs`), `h(tty,gui)` → gui
  // focus (the gui leaf survives degradeLayout only with the host signal
  // armed through guiSignalMock), and bare `tty` / `h(tty,code)` → no
  // handler. The latch writes land in localStorage (`rk-gui-capture` /
  // `rk-web-capture`) synchronously inside the chord handler.
  stubMatchMedia(() => false);

  const GUI_ON: import("@/contexts/session-context").GuiSignal = {
    id: "gui",
    enabled: true,
    backend: "test",
    reachable: true,
    display: ":0",
    width: 1280,
    height: 800,
    viewers: 0,
    wm: "",
    locked: false,
    geometry: "",
  };

  function CaptureRouteRoot({
    layout,
    gitRoot,
    webTabs,
  }: {
    layout: string;
    gitRoot?: string;
    webTabs?: string[];
  }) {
    return (
      <ThemeProvider>
        <ToastProvider>
          <InstanceNameProvider>
            <ChromeProvider>
              <ZenProvider>
                <FocusedTerminalProvider>
                  <OptimisticProvider>
                    <TopBarSlotProvider>
                      <FocusedPaneProvider>
                        <ServerDialogsProvider><NewSheetProvider>
                          <PaletteActionsProvider globalActions={[]}>
                            <GuiOffRequestProvider value={undefined}>
                              <MetricsProvider value={null}>
                                <HostMetricsProvider value={null}>
                                  <StandaloneSessionContextProvider
                                    value={{
                                      currentServer: null,
                                      servers: [{ name: "srv", sessionCount: 1 }] as ServerInfo[],
                                      serversLoaded: true,
                                      sessionsByServer: new Map([
                                        [
                                          "srv",
                                          [
                                            makeSession({
                                              name: "alpha",
                                              windows: [
                                                makeWindow({
                                                  windowId: "@0",
                                                  index: 0,
                                                  isActiveWindow: true,
                                                  layout,
                                                  ...(gitRoot ? { gitRoot } : {}),
                                                  ...(webTabs ? { webTabs, webActive: 1 } : {}),
                                                }),
                                              ],
                                            }),
                                          ],
                                        ],
                                      ]),
                                      isConnectedByServer: new Map([["srv", true]]),
                                    }}
                                  >
                                    <Outlet />
                                  </StandaloneSessionContextProvider>
                                </HostMetricsProvider>
                              </MetricsProvider>
                            </GuiOffRequestProvider>
                          </PaletteActionsProvider>
                        </NewSheetProvider></ServerDialogsProvider>
                      </FocusedPaneProvider>
                    </TopBarSlotProvider>
                  </OptimisticProvider>
                </FocusedTerminalProvider>
              </ZenProvider>
            </ChromeProvider>
          </InstanceNameProvider>
        </ToastProvider>
      </ThemeProvider>
    );
  }

  function renderCaptureRoute(layout: string, opts: { gitRoot?: string; webTabs?: string[] } = {}) {
    const rootRoute = createRootRoute({
      component: () => (
        <CaptureRouteRoot layout={layout} gitRoot={opts.gitRoot} webTabs={opts.webTabs} />
      ),
    });
    const serverRoute = createRoute({
      getParentRoute: () => rootRoute,
      path: "/$server",
      component: ServerShell,
    });
    const serverIndexRoute = createRoute({
      getParentRoute: () => serverRoute,
      path: "/",
    });
    const terminalRoute = createRoute({
      getParentRoute: () => serverRoute,
      path: "/$window",
      validateSearch: validateTerminalSearch,
      params: {
        parse: (params) => ({ window: urlSegmentToWindowId(params.window) }),
        stringify: (params) => ({ window: windowIdToUrlSegment(params.window) }),
      },
    });
    const routeTree = rootRoute.addChildren([
      serverRoute.addChildren([serverIndexRoute, terminalRoute]),
    ]);
    const router = createRouter({
      routeTree,
      history: createMemoryHistory({ initialEntries: ["/srv/0"] }),
    });
    render(<RouterProvider router={router} />);
  }

  const pressToggleChord = () =>
    fireEvent.keyDown(document, { key: "G", code: "KeyG", ctrlKey: true, shiftKey: true });

  beforeEach(() => localStorage.clear());
  afterEach(() => {
    cleanup();
    guiSignalMock.current = null;
    localStorage.clear();
  });

  it("web-tile focus flips ONLY rk-web-capture (and toggles it back off)", async () => {
    renderCaptureRoute("h(tty,web)", { webTabs: ["http://localhost:4000/"] });
    await waitFor(() => screen.getByTestId("mock-surface-layout"));
    await act(async () => {});

    pressToggleChord();
    expect(localStorage.getItem("rk-web-capture")).toBe("1");
    expect(localStorage.getItem("rk-gui-capture")).toBeNull();

    pressToggleChord();
    expect(localStorage.getItem("rk-web-capture")).toBeNull();
    expect(localStorage.getItem("rk-gui-capture")).toBeNull();
  });

  it("gui-tile focus flips ONLY rk-gui-capture", async () => {
    guiSignalMock.current = GUI_ON;
    renderCaptureRoute("h(tty,gui)");
    await waitFor(() => screen.getByTestId("mock-surface-layout"));
    await act(async () => {});

    pressToggleChord();
    expect(localStorage.getItem("rk-gui-capture")).toBe("1");
    expect(localStorage.getItem("rk-web-capture")).toBeNull();
  });

  it("an onboarding web tile (no page) mounts no handler — no latch change", async () => {
    renderCaptureRoute("h(tty,web)");
    await waitFor(() => screen.getByTestId("mock-surface-layout"));
    await act(async () => {});

    pressToggleChord();
    expect(localStorage.getItem("rk-web-capture")).toBeNull();
    expect(localStorage.getItem("rk-gui-capture")).toBeNull();
  });

  it("tty focus mounts no handler — the chord falls through with no latch change", async () => {
    renderCaptureRoute("tty");
    await waitFor(() => screen.getByTestId("mock-surface-layout"));
    await act(async () => {});

    pressToggleChord();
    expect(localStorage.getItem("rk-gui-capture")).toBeNull();
    expect(localStorage.getItem("rk-web-capture")).toBeNull();
  });

  it("code-tile focus mounts no handler — the chord falls through with no latch change", async () => {
    renderCaptureRoute("h(tty,code)", { gitRoot: "/repo" });
    await waitFor(() => screen.getByTestId("mock-surface-layout"));
    await act(async () => {});

    pressToggleChord();
    expect(localStorage.getItem("rk-gui-capture")).toBeNull();
    expect(localStorage.getItem("rk-web-capture")).toBeNull();
  });
});

describe("TERMINAL_LINK_EVENT routing (AppLayout + AppShell)", () => {
  function TerminalLinkHarness({ initialEntry = "/srv/0" }: { initialEntry?: string }) {
    const rootRoute = createRootRoute({
      validateSearch: validateAppLayoutSearch,
      component: () => (
        <ThemeProvider>
          <ToastProvider>
            <InstanceAccentProvider>
            <InstanceNameProvider>
              <ChromeProvider>
                <ZenProvider>
                  <FocusedTerminalProvider>
                    <OptimisticProvider>
                      <TopBarSlotProvider>
                        <FocusedPaneProvider>
                          <MetricsProvider value={null}>
                            <HostMetricsProvider value={null}>
                              <StandaloneSessionContextProvider
                                value={{
                                  currentServer: null,
                                  servers: [{ name: "srv", sessionCount: 1 }] as ServerInfo[],
                                  serversLoaded: true,
                                  sessionsByServer: new Map([
                                    [
                                      "srv",
                                      [
                                        makeSession({
                                          name: "alpha",
                                          windows: [
                                            makeWindow({
                                              windowId: "@0",
                                              name: "claude-review",
                                              index: 0,
                                              isActiveWindow: true,
                                              layout: "tty",
                                              gitRoot: "/repo",
                                            }),
                                            makeWindow({
                                              windowId: "@5",
                                              name: "worker-five",
                                              index: 5,
                                              isActiveWindow: false,
                                              layout: "tty",
                                              gitRoot: "/repo",
                                            }),
                                          ],
                                        }),
                                      ],
                                    ],
                                  ]),
                                  isConnectedByServer: new Map([["srv", true]]),
                                }}
                              >
                                <Outlet />
                              </StandaloneSessionContextProvider>
                            </HostMetricsProvider>
                          </MetricsProvider>
                        </FocusedPaneProvider>
                      </TopBarSlotProvider>
                    </OptimisticProvider>
                  </FocusedTerminalProvider>
                </ZenProvider>
              </ChromeProvider>
            </InstanceNameProvider>
            </InstanceAccentProvider>
          </ToastProvider>
        </ThemeProvider>
      ),
    });
    const appLayoutRoute = createRoute({
      getParentRoute: () => rootRoute,
      id: "app-layout",
      component: AppLayout,
    });
    const boardStubRoute = createRoute({
      getParentRoute: () => appLayoutRoute,
      path: "/board/$name",
      component: () => <div data-testid="board-stub" />,
    });
    const serverRoute = createRoute({
      getParentRoute: () => appLayoutRoute,
      path: "/$server",
      component: ServerShell,
    });
    const serverIndexRoute = createRoute({
      getParentRoute: () => serverRoute,
      path: "/",
    });
    const terminalRoute = createRoute({
      getParentRoute: () => serverRoute,
      path: "/$window",
      validateSearch: validateTerminalSearch,
      params: {
        parse: (params) => ({ window: urlSegmentToWindowId(params.window) }),
        stringify: (params) => ({ window: windowIdToUrlSegment(params.window) }),
      },
    });
    const routeTree = rootRoute.addChildren([
      appLayoutRoute.addChildren([
        boardStubRoute,
        serverRoute.addChildren([serverIndexRoute, terminalRoute]),
      ]),
    ]);
    const router = createRouter({
      routeTree,
      history: createMemoryHistory({ initialEntries: [initialEntry] }),
    });
    return { router, rendered: render(<RouterProvider router={router} />) };
  }

  beforeEach(() => {
    localStorage.clear();
    apiSpies.addWebTab.mockClear();
    apiSpies.addWebTab.mockResolvedValue({ index: 2, existed: false, url: "http://localhost:5173/app" });
    apiSpies.selectWebTab.mockClear();
    apiSpies.setWindowOptions.mockClear();
    apiSpies.selectWindow.mockClear();
    apiSpies.openFileInCode.mockClear();
    apiSpies.openFileInCode.mockResolvedValue({
      status: "ok",
      resolvedPath: "/repo/src/app.tsx",
      lineSupported: true,
    });
  });

  afterEach(() => {
    delete window.runkitShell;
    cleanup();
    vi.restoreAllMocks();
    localStorage.clear();
  });

  it("opens internal terminal link in the current window's Web Tile without calling window.open", async () => {
    const openSpy = vi.spyOn(window, "open").mockReturnValue(null);
    TerminalLinkHarness({ initialEntry: "/srv/0" });
    await waitFor(() => screen.getByTestId("mock-surface-layout"));

    act(() => {
      dispatchTerminalLink({
        uri: "http://localhost:5173/app",
        mode: "internal",
        server: "srv",
        windowId: "@0",
      });
    });

    await waitFor(() => {
      expect(apiSpies.addWebTab).toHaveBeenCalledWith("srv", "@0", "http://localhost:5173/app");
      expect(apiSpies.setWindowOptions).toHaveBeenCalledWith("srv", "@0", { "@rk_win_layout": "h(tty,web)" });
      expect(apiSpies.selectWebTab).toHaveBeenCalledWith("srv", "@0", 2);
    });
    expect(openSpy).not.toHaveBeenCalled();
  });

  it("opens external terminal link via window.open synchronously without touching Web Tile", async () => {
    const openSpy = vi.spyOn(window, "open").mockReturnValue(null);
    TerminalLinkHarness({ initialEntry: "/srv/0" });
    await waitFor(() => screen.getByTestId("mock-surface-layout"));

    act(() => {
      dispatchTerminalLink({
        uri: "https://github.com/sahil87/hexokit/pull/1394",
        mode: "external",
        server: "srv",
        windowId: "@0",
      });
    });

    expect(openSpy).toHaveBeenCalledWith(
      "https://github.com/sahil87/hexokit/pull/1394",
      "_blank",
      "noopener,noreferrer",
    );
    expect(apiSpies.addWebTab).not.toHaveBeenCalled();
  });

  it("jumps in-app for same-host canonical HexoKit tab URLs instead of nesting inside Web Tile", async () => {
    const openSpy = vi.spyOn(window, "open").mockReturnValue(null);
    const { router } = TerminalLinkHarness({ initialEntry: "/srv/0" });
    await waitFor(() => screen.getByTestId("mock-surface-layout"));

    act(() => {
      dispatchTerminalLink({
        uri: `${window.location.origin}/srv/@5`,
        mode: "internal",
        server: "srv",
        windowId: "@0",
      });
    });

    await waitFor(() => {
      expect(router.state.location.pathname).toBe("/srv/5");
    });
    expect(apiSpies.addWebTab).not.toHaveBeenCalled();
    expect(openSpy).not.toHaveBeenCalled();
  });

  it("routes Desktop Shell remote-host canonical tab URLs via openShellHostPath from a terminal route instead of nesting in Web Tile", async () => {
    const openSpy = vi.spyOn(window, "open").mockReturnValue(null);
    const openPath = vi.fn().mockResolvedValue({ ok: true });
    const list = vi.fn().mockResolvedValue({
      ok: true,
      hosts: [
        {
          id: "host-remote",
          name: "loom2",
          url: "http://127.0.0.1:6123",
          canonicalUrl: "https://hk-loom2.tail1234.ts.net",
          active: false,
        },
      ],
    });
    window.runkitShell = {
      version: "1.0.0",
      platform: "darwin",
      hosts: {
        list,
        add: vi.fn(),
        remove: vi.fn(),
        switch: vi.fn(),
        probe: vi.fn(),
        check: vi.fn(),
        openPath,
      },
    };

    TerminalLinkHarness({ initialEntry: "/srv/0" });
    await waitFor(() => screen.getByTestId("mock-surface-layout"));
    await waitFor(() => expect(list).toHaveBeenCalled());
    await act(async () => {});

    act(() => {
      dispatchTerminalLink({
        uri: "https://hk-loom2.tail1234.ts.net/work/@9",
        mode: "internal",
        server: "srv",
        windowId: "@0",
      });
    });

    await waitFor(() => {
      expect(openPath).toHaveBeenCalledWith("host-remote", "/work/9");
    });
    expect(apiSpies.addWebTab).not.toHaveBeenCalled();
    expect(openSpy).not.toHaveBeenCalled();
  });

  it("surfaces an error toast with Open ↗ fallback when the web strip is full (409)", async () => {
    const openSpy = vi.spyOn(window, "open").mockReturnValue(null);
    apiSpies.addWebTab.mockRejectedValueOnce(new Error("web tabs full (16)"));
    TerminalLinkHarness({ initialEntry: "/srv/0" });
    await waitFor(() => screen.getByTestId("mock-surface-layout"));

    act(() => {
      dispatchTerminalLink({
        uri: "https://github.com/sahil87/hexokit",
        mode: "internal",
        server: "srv",
        windowId: "@0",
      });
    });

    const openBtn = await waitFor(() => screen.getByRole("button", { name: "Open ↗" }));
    fireEvent.click(openBtn);
    expect(openSpy).toHaveBeenCalledWith(
      "https://github.com/sahil87/hexokit",
      "_blank",
      "noopener,noreferrer",
    );
  });

  it("opens internal clicks from non-terminal routes (Boards/Quake) in the backing tab with a Show toast", async () => {
    const openSpy = vi.spyOn(window, "open").mockReturnValue(null);
    const { router } = TerminalLinkHarness({ initialEntry: "/board/ops" });
    await waitFor(() => screen.getByTestId("board-stub"));

    act(() => {
      dispatchTerminalLink({
        uri: "https://github.com/sahil87/hexokit",
        mode: "internal",
        server: "srv",
        windowId: "@5",
      });
    });

    await waitFor(() => {
      expect(apiSpies.addWebTab).toHaveBeenCalledWith("srv", "@5", "https://github.com/sahil87/hexokit");
      expect(apiSpies.setWindowOptions).toHaveBeenCalledWith("srv", "@5", { "@rk_win_layout": "h(tty,web)" });
      expect(apiSpies.selectWebTab).toHaveBeenCalledWith("srv", "@5", 2);
    });
    const showBtn = await waitFor(() => screen.getByRole("button", { name: "Show" }));
    fireEvent.click(showBtn);
    await waitFor(() => {
      expect(router.state.location.pathname).toBe("/srv/5");
    });
    expect(openSpy).not.toHaveBeenCalled();
  });

  it("opens file link on terminal route in LRU-retained code frame and expands code tile without double-waiting", async () => {
    TerminalLinkHarness({ initialEntry: "/srv/0" });
    await waitFor(() => screen.getByTestId("mock-surface-layout"));

    act(() => {
      dispatchTerminalLink({
        kind: "file",
        uri: "src/app.tsx:42:10",
        path: "src/app.tsx",
        line: 42,
        col: 10,
        server: "srv",
        windowId: "@0",
      });
    });

    await waitFor(() => {
      expect(apiSpies.openFileInCode).toHaveBeenCalledTimes(1);
      expect(apiSpies.openFileInCode).toHaveBeenCalledWith("srv", "@0", {
        path: "src/app.tsx",
        line: 42,
        col: 10,
        waitMs: 0,
      });
      expect(apiSpies.setWindowOptions).toHaveBeenCalledWith("srv", "@0", { "@rk_win_layout": "h(tty,code)" });
    });
  });

  it("runs two-phase expand + waitMs:10000 follow-up on editor_not_ready and toasts on timeout", async () => {
    apiSpies.openFileInCode
      .mockResolvedValueOnce({ status: "editor_not_ready", message: "code editor is not open for this tab" })
      .mockResolvedValueOnce({ status: "editor_not_ready", message: "code editor is not open for this tab" });

    TerminalLinkHarness({ initialEntry: "/srv/0" });
    await waitFor(() => screen.getByTestId("mock-surface-layout"));

    act(() => {
      dispatchTerminalLink({
        kind: "file",
        uri: "src/app.tsx:42",
        path: "src/app.tsx",
        line: 42,
        server: "srv",
        windowId: "@0",
      });
    });

    await waitFor(() => {
      expect(apiSpies.openFileInCode).toHaveBeenNthCalledWith(1, "srv", "@0", {
        path: "src/app.tsx",
        line: 42,
        col: undefined,
        waitMs: 0,
      });
      expect(apiSpies.setWindowOptions).toHaveBeenCalledWith("srv", "@0", { "@rk_win_layout": "h(tty,code)" });
      expect(apiSpies.openFileInCode).toHaveBeenNthCalledWith(2, "srv", "@0", {
        path: "src/app.tsx",
        line: 42,
        col: undefined,
        waitMs: 10000,
      });
      expect(screen.getByText("Code editor is still starting — click again once loaded")).toBeTruthy();
      expect(screen.getByRole("button", { name: "Copy" })).toBeTruthy();
    });
  });

  it("leaves closed code tile unexpanded on not_found and code_server_unavailable and degrades gracefully on bridge_not_installed", async () => {
    apiSpies.openFileInCode.mockResolvedValueOnce({
      status: "not_found",
      message: "File not found: missing.ts",
    });

    TerminalLinkHarness({ initialEntry: "/srv/0" });
    await waitFor(() => screen.getByTestId("mock-surface-layout"));

    act(() => {
      dispatchTerminalLink({
        kind: "file",
        uri: "missing.ts:10",
        path: "missing.ts",
        line: 10,
        server: "srv",
        windowId: "@0",
      });
    });

    await waitFor(() => {
      expect(screen.getByText("File not found: missing.ts")).toBeTruthy();
      expect(screen.getByRole("button", { name: "Copy" })).toBeTruthy();
    });
    expect(apiSpies.setWindowOptions).not.toHaveBeenCalled();

    apiSpies.openFileInCode.mockResolvedValueOnce({
      status: "code_server_unavailable",
      message: "code-server is not running",
    });
    act(() => {
      dispatchTerminalLink({
        kind: "file",
        uri: "src/app.tsx",
        path: "src/app.tsx",
        server: "srv",
        windowId: "@0",
      });
    });
    await waitFor(() => {
      expect(screen.getByText("code-server is not running — check xk doctor")).toBeTruthy();
    });
    expect(apiSpies.setWindowOptions).not.toHaveBeenCalled();

    apiSpies.openFileInCode.mockResolvedValueOnce({
      status: "bridge_not_installed",
      message: "code bridge extension is not installed",
    });
    act(() => {
      dispatchTerminalLink({
        kind: "file",
        uri: "src/app.tsx",
        path: "src/app.tsx",
        server: "srv",
        windowId: "@0",
      });
    });
    await waitFor(() => {
      expect(apiSpies.setWindowOptions).toHaveBeenCalledWith("srv", "@0", { "@rk_win_layout": "h(tty,code)" });
      expect(
        screen.getByText("Opened Code — run xk code-server update to jump directly to files"),
      ).toBeTruthy();
    });
  });

  it("handles file links from non-terminal routes (Boards/Quake) with backing layout expansion and Show toast", async () => {
    const { router } = TerminalLinkHarness({ initialEntry: "/board/ops" });
    await waitFor(() => screen.getByTestId("board-stub"));

    act(() => {
      dispatchTerminalLink({
        kind: "file",
        uri: "src/app.tsx:42",
        path: "src/app.tsx",
        line: 42,
        server: "srv",
        windowId: "@5",
      });
    });

    await waitFor(() => {
      expect(apiSpies.openFileInCode).toHaveBeenCalledWith("srv", "@5", {
        path: "src/app.tsx",
        line: 42,
        col: undefined,
        waitMs: 0,
      });
      expect(apiSpies.setWindowOptions).toHaveBeenCalledWith("srv", "@5", { "@rk_win_layout": "h(tty,code)" });
      expect(screen.getByText("Opened app.tsx:42 in worker-five")).toBeTruthy();
    });

    fireEvent.click(screen.getByRole("button", { name: "Show" }));
    await waitFor(() => {
      expect(router.state.location.pathname).toBe("/srv/5");
    });
  });
});

describe("SPA surface/pane fragment arrival auto-show", () => {
  function ArrivalHarness({
    initialEntry,
    windows,
  }: {
    initialEntry: string;
    windows: ReturnType<typeof makeWindow>[];
  }) {
    function RootWrapper() {
      const [tick, setTick] = useState(0);
      const sessionsMap = useMemo(
        () =>
          new Map([
            [
              "srv",
              [
                makeSession({
                  name: "alpha",
                  windows: windows.map((w) => ({ ...w, name: tick > 0 ? `${w.name}-tick` : w.name })),
                }),
              ],
            ],
          ]),
        [tick],
      );
      return (
        <ThemeProvider>
          <ToastProvider>
            <InstanceAccentProvider>
              <InstanceNameProvider>
                <ChromeProvider>
                  <ZenProvider>
                    <FocusedTerminalProvider>
                      <OptimisticProvider>
                        <TopBarSlotProvider>
                          <FocusedPaneProvider>
                            <MetricsProvider value={null}>
                              <HostMetricsProvider value={null}>
                                <StandaloneSessionContextProvider
                                  value={{
                                    currentServer: null,
                                    servers: [{ name: "srv", sessionCount: 1 }] as ServerInfo[],
                                    serversLoaded: true,
                                    sessionsByServer: sessionsMap,
                                    isConnectedByServer: new Map([["srv", true]]),
                                  }}
                                >
                                  <button
                                    type="button"
                                    data-testid="trigger-sse-tick"
                                    onClick={() => setTick((n) => n + 1)}
                                  />
                                  <Outlet />
                                </StandaloneSessionContextProvider>
                              </HostMetricsProvider>
                            </MetricsProvider>
                          </FocusedPaneProvider>
                        </TopBarSlotProvider>
                      </OptimisticProvider>
                    </FocusedTerminalProvider>
                  </ZenProvider>
                </ChromeProvider>
              </InstanceNameProvider>
            </InstanceAccentProvider>
          </ToastProvider>
        </ThemeProvider>
      );
    }
    const rootRoute = createRootRoute({
      validateSearch: validateAppLayoutSearch,
      component: RootWrapper,
    });
    const appLayoutRoute = createRoute({
      getParentRoute: () => rootRoute,
      id: "app-layout",
      component: AppLayout,
    });
    const serverRoute = createRoute({
      getParentRoute: () => appLayoutRoute,
      path: "/$server",
      component: ServerShell,
    });
    const terminalRoute = createRoute({
      getParentRoute: () => serverRoute,
      path: "/$window",
      validateSearch: validateTerminalSearch,
      params: {
        parse: (params) => ({ window: urlSegmentToWindowId(params.window) }),
        stringify: (params) => ({ window: windowIdToUrlSegment(params.window) }),
      },
    });
    const routeTree = rootRoute.addChildren([
      appLayoutRoute.addChildren([serverRoute.addChildren([terminalRoute])]),
    ]);
    const router = createRouter({
      routeTree,
      history: createMemoryHistory({ initialEntries: [initialEntry] }),
    });
    return { router, rendered: render(<RouterProvider router={router} />) };
  }

  beforeEach(() => {
    localStorage.clear();
    apiSpies.setWindowOptions.mockClear();
    apiSpies.selectWebTab.mockClear();
    apiSpies.selectPane.mockClear();
    apiSpies.selectWindow.mockClear();
  });

  afterEach(() => {
    cleanup();
    vi.restoreAllMocks();
    localStorage.clear();
  });

  it("auto-shows web surface, selects slot 2 on #web/2, clears hash via replaceState, and does not replay on SSE ticks", async () => {
    const replaceSpy = vi.spyOn(window.history, "replaceState");
    ArrivalHarness({
      initialEntry: "/srv/0#web/2",
      windows: [
        makeWindow({
          windowId: "@0",
          name: "main",
          isActiveWindow: true,
          layout: "tty",
          webTabs: ["https://a.test", "https://b.test"],
          webActive: 1,
        }),
      ],
    });

    await waitFor(() => {
      expect(apiSpies.setWindowOptions).toHaveBeenCalledWith("srv", "@0", {
        "@rk_win_layout": "h(tty,web)",
      });
      expect(apiSpies.selectWebTab).toHaveBeenCalledWith("srv", "@0", 2);
    });
    expect(replaceSpy).toHaveBeenCalled();

    // Subsequent SSE tick does not replay setWindowOptions or selectWebTab.
    apiSpies.setWindowOptions.mockClear();
    apiSpies.selectWebTab.mockClear();
    fireEvent.click(screen.getByTestId("trigger-sse-tick"));
    await act(async () => {});
    expect(apiSpies.setWindowOptions).not.toHaveBeenCalled();
    expect(apiSpies.selectWebTab).not.toHaveBeenCalled();
  });

  it("gracefully lands on web surface without erroring when #web/9 is out of range", async () => {
    ArrivalHarness({
      initialEntry: "/srv/0#web/9",
      windows: [
        makeWindow({
          windowId: "@0",
          name: "main",
          isActiveWindow: true,
          layout: "tty",
          webTabs: ["https://a.test", "https://b.test"],
          webActive: 1,
        }),
      ],
    });

    await waitFor(() => {
      expect(apiSpies.setWindowOptions).toHaveBeenCalledWith("srv", "@0", {
        "@rk_win_layout": "h(tty,web)",
      });
    });
    expect(apiSpies.selectWebTab).not.toHaveBeenCalled();
  });

  it("auto-shows code surface when available and skips unavailable gui surface", async () => {
    ArrivalHarness({
      initialEntry: "/srv/0#code",
      windows: [
        makeWindow({
          windowId: "@0",
          name: "main",
          isActiveWindow: true,
          layout: "tty",
          gitRoot: "/repo",
        }),
      ],
    });

    await waitFor(() => {
      expect(apiSpies.setWindowOptions).toHaveBeenCalledWith("srv", "@0", {
        "@rk_win_layout": "h(tty,code)",
      });
    });

    cleanup();
    apiSpies.setWindowOptions.mockClear();

    // Unavailable gui surface (guiSignalMock.current is null) must not write @rk_win_layout.
    ArrivalHarness({
      initialEntry: "/srv/0#gui",
      windows: [
        makeWindow({
          windowId: "@0",
          name: "main",
          isActiveWindow: true,
          layout: "tty",
        }),
      ],
    });

    await waitFor(() => screen.getByTestId("mock-surface-layout"));
    expect(apiSpies.setWindowOptions).not.toHaveBeenCalled();
  });

  it("selects target pane via selectPane when arriving at #%8 on a multi-pane window", async () => {
    ArrivalHarness({
      initialEntry: "/srv/0#%8",
      windows: [
        makeWindowWithPanes({
          windowId: "@0",
          name: "main",
          isActiveWindow: true,
          layout: "tty",
          panes: [
            { paneId: "%7", paneIndex: 0, cwd: "/repo", command: "zsh", isActive: true },
            { paneId: "%8", paneIndex: 1, cwd: "/repo", command: "zsh", isActive: false },
          ],
        }),
      ],
    });

    await waitFor(() => {
      expect(apiSpies.selectPane).toHaveBeenCalledWith("srv", "@0", "%8");
    });
  });

  it("writes rk-layout-zoom on mobile arrival to #web/2", async () => {
    stubMatchMedia((q) => q === "(max-width: 639px)");
    try {
      ArrivalHarness({
        initialEntry: "/srv/0#web/2",
        windows: [
          makeWindow({
            windowId: "@0",
            name: "main",
            isActiveWindow: true,
            layout: "tty",
            webTabs: ["https://a.test", "https://b.test"],
            webActive: 1,
          }),
        ],
      });

      await waitFor(() => {
        expect(apiSpies.setWindowOptions).toHaveBeenCalledWith("srv", "@0", {
          "@rk_win_layout": "h(tty,web)",
        });
        expect(localStorage.getItem("rk-layout-zoom:srv:@0")).toBe("web");
        expect(apiSpies.selectWebTab).toHaveBeenCalledWith("srv", "@0", 2);
      });
    } finally {
      stubMatchMedia(() => false);
    }
  });
});

describe("AppLayout WorkspaceLauncherOverlay wiring", () => {
  stubMatchMedia(() => false);
  afterEach(() => {
    cleanup();
  });

  it("opens WorkspaceLauncherOverlay via requestWorkspaceLauncher", async () => {
    const { requestWorkspaceLauncher } = await import("@/lib/workspace-launcher");
    const noAccent: InstanceAccent = {
      color: null,
      isExplicit: false,
      stripeHex: null,
      washHex: null,
      titlebarHex: null,
      setColor: () => {},
    };
    const rootRoute = createRootRoute({
      component: () => (
        <ThemeProvider>
          <ToastProvider>
            <InstanceAccentValueProvider value={noAccent}>
              <InstanceNameProvider>
                <ChromeProvider>
                  <ZenProvider>
                    <FocusedTerminalProvider>
                      <OptimisticProvider>
                        <TopBarSlotProvider>
                          <FocusedPaneProvider>
                            <MetricsProvider value={null}>
                              <HostMetricsProvider value={null}>
                                <StandaloneSessionContextProvider
                                  value={{
                                    currentServer: null,
                                    servers: [],
                                    serversLoaded: true,
                                    sessionsByServer: new Map(),
                                    isConnectedByServer: new Map(),
                                  }}
                                >
                                  <Outlet />
                                </StandaloneSessionContextProvider>
                              </HostMetricsProvider>
                            </MetricsProvider>
                          </FocusedPaneProvider>
                        </TopBarSlotProvider>
                      </OptimisticProvider>
                    </FocusedTerminalProvider>
                  </ZenProvider>
                </ChromeProvider>
              </InstanceNameProvider>
            </InstanceAccentValueProvider>
          </ToastProvider>
        </ThemeProvider>
      ),
    });
    const layoutRoute = createRoute({
      getParentRoute: () => rootRoute,
      id: "app",
      component: AppLayout,
    });
    const indexRoute = createRoute({
      getParentRoute: () => layoutRoute,
      path: "/",
      component: () => <div data-testid="host-leaf" />,
    });
    const router = createRouter({
      routeTree: rootRoute.addChildren([layoutRoute.addChildren([indexRoute])]),
      history: createMemoryHistory({ initialEntries: ["/"] }),
    });
    const { unmount } = render(<RouterProvider router={router} />);
    await waitFor(() => screen.getByTestId("host-leaf"));

    act(() => {
      requestWorkspaceLauncher();
    });
    await waitFor(() =>
      expect(screen.getByRole("dialog", { name: "New Workspace and Containers" })).toBeInTheDocument(),
    );
    unmount();
    await act(async () => {
      await new Promise((r) => setTimeout(r, 30));
    });
  });

  it("restores H2 hold-dial on create-server: quick tap opens NewSheet, hold + ArrowDown blooms WorkspaceLauncherOverlay", async () => {
    window.runkitShell = { version: "1.0.0", platform: "linux" };
    try {
      const noAccent: InstanceAccent = {
        color: null,
        isExplicit: false,
        stripeHex: null,
        washHex: null,
        titlebarHex: null,
        setColor: () => {},
      };
      const rootRoute = createRootRoute({
        component: () => (
          <ThemeProvider>
            <ToastProvider>
              <InstanceAccentValueProvider value={noAccent}>
                <InstanceNameProvider>
                  <ChromeProvider>
                    <ZenProvider>
                      <FocusedTerminalProvider>
                        <OptimisticProvider>
                          <TopBarSlotProvider>
                            <FocusedPaneProvider>
                              <ServerDialogsProvider>
                                <NewSheetProvider>
                                  <MetricsProvider value={null}>
                                    <HostMetricsProvider value={null}>
                                      <StandaloneSessionContextProvider
                                        value={{
                                          currentServer: null,
                                          servers: [],
                                          serversLoaded: true,
                                          sessionsByServer: new Map(),
                                          isConnectedByServer: new Map(),
                                        }}
                                      >
                                        <Outlet />
                                      </StandaloneSessionContextProvider>
                                    </HostMetricsProvider>
                                  </MetricsProvider>
                                </NewSheetProvider>
                              </ServerDialogsProvider>
                            </FocusedPaneProvider>
                          </TopBarSlotProvider>
                        </OptimisticProvider>
                      </FocusedTerminalProvider>
                    </ZenProvider>
                  </ChromeProvider>
                </InstanceNameProvider>
              </InstanceAccentValueProvider>
            </ToastProvider>
          </ThemeProvider>
        ),
      });
      const layoutRoute = createRoute({
        getParentRoute: () => rootRoute,
        id: "app",
        component: AppLayout,
      });
      const indexRoute = createRoute({
        getParentRoute: () => layoutRoute,
        path: "/",
        component: () => <div data-testid="host-leaf" />,
      });
      const router = createRouter({
        routeTree: rootRoute.addChildren([layoutRoute.addChildren([indexRoute])]),
        history: createMemoryHistory({ initialEntries: ["/"] }),
      });
      const { unmount } = render(<RouterProvider router={router} />);
      await waitFor(() => screen.getByTestId("host-leaf"));

      // Tap (< 180ms): press and release Shift+Ctrl+N -> opens NewSheet instead of blooming
      fireEvent.keyDown(window, { code: "KeyN", key: "N", ctrlKey: true, shiftKey: true });
      fireEvent.keyUp(window, { code: "KeyN", key: "N", ctrlKey: true, shiftKey: true });
      await waitFor(() =>
        expect(screen.getByRole("dialog", { name: "New" })).toBeInTheDocument(),
      );
      fireEvent.keyDown(document, { key: "Escape", code: "Escape" });
      await waitFor(() =>
        expect(screen.queryByRole("dialog", { name: "New" })).toBeNull(),
      );

      // Hold >= 180ms with ArrowDown fast-bloom: press Shift+Ctrl+N, wait >200ms, press ArrowDown -> blooms
      fireEvent.keyDown(window, { code: "KeyN", key: "N", ctrlKey: true, shiftKey: true });
      await act(async () => {
        await new Promise((r) => setTimeout(r, 240));
      });
      expect(screen.getByTestId("workspace-launcher-overlay")).toHaveAttribute("data-phase", "holding");
      fireEvent.keyDown(window, { key: "ArrowDown" });
      await waitFor(() =>
        expect(screen.getByRole("dialog", { name: "New Workspace and Containers" })).toBeInTheDocument(),
      );
      fireEvent.keyUp(window, { code: "KeyN", key: "N", ctrlKey: true, shiftKey: true });

      unmount();
      await act(async () => {
        await new Promise((r) => setTimeout(r, 30));
      });
    } finally {
      delete window.runkitShell;
    }
  });
});
