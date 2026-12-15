import {
  createContext,
  useCallback,
  useContext,
  useEffect,
  useMemo,
  useRef,
  useState,
  type Dispatch,
  type ReactNode,
  type RefObject,
  type SetStateAction,
} from "react";
import { useToast } from "@/components/toast";
import { useKeybindings } from "@/hooks/use-keybindings";
import { matchesCombo, shouldSuppressChord } from "@/lib/keybindings";
import {
  canReorderShellHosts,
  canSubscribeShellServers,
  isShell,
  listShellServers,
  onShellServersChanged,
  reorderShellHosts,
  shellInfo,
  switchShellServer,
  type ShellServer,
} from "@/lib/shell";
import {
  activeShellHostName,
  HOST_ACTIONS_OPEN_EVENT,
  HOST_EDIT_OPEN_EVENT,
  HOST_MENU_OPEN_EVENT,
  HOST_REMOVE_OPEN_EVENT,
  HOST_STRIP_FOCUS_EVENT,
  isHintChord,
  isSelfHost,
  moveInList,
  stripSwitcherEnabled,
} from "@/lib/shell-strip";
import { HostActionsPopover, type HostInitialAction } from "./host-actions-popover";
import { HostMenu, type HostMenuFocus } from "./host-menu";
import type { HostSquaresHandle } from "./host-squares";

interface MenuState {
  anchorLeft: number;
  anchorTop: number;
  focus: HostMenuFocus;
}

interface ActionsState {
  anchorLeft: number;
  anchorTop: number;
  initialAction?: HostInitialAction;
  requestId: number;
}

export interface ShellHostsContextValue {
  servers: ShellServer[] | null;
  setServers: Dispatch<SetStateAction<ShellServer[] | null>>;
  fetchServers: () => void;
  interactive: boolean;
  platform: string;
  canReorder: boolean;
  self: ShellServer | null;
  hostLabel: string;
  hoverId: string | null;
  setHoverId: (id: string | null) => void;
  holdHints: boolean;
  dragging: boolean;
  setDragging: (dragging: boolean) => void;
  selectHost: (id: string) => void;
  reorderHost: (id: string, from: number, to: number) => void;
  openMenu: (focus: HostMenuFocus, anchor: HTMLElement) => void;
  closeMenu: (restoreFocus: boolean) => void;
  openActions: (anchor: HTMLElement, initialAction?: HostInitialAction, toggle?: boolean) => void;
  closeActions: () => void;
  squaresRef: RefObject<HostSquaresHandle | null>;
  focusSquares: () => void;
  releaseSquares: () => void;
}

const ShellHostsContext = createContext<ShellHostsContextValue | null>(null);

export function useOptionalShellHosts(): ShellHostsContextValue | null {
  return useContext(ShellHostsContext);
}

export function useShellHosts(): ShellHostsContextValue {
  const ctx = useContext(ShellHostsContext);
  if (!ctx) throw new Error("useShellHosts must be used within ShellHostsProvider");
  return ctx;
}

/**
 * Shared Electron shell host-switcher state for Row 1 (`ShellTitlebarStrip`
 * nameplate peek + `HostDetails` closed-sidebar quick switcher) and Row 2
 * (`SidebarHead` width-adaptive folded `HostSquares`). Owns the single
 * `servers:list` subscription, `HostMenu`, and `HostActionsPopover`.
 */
export function ShellHostsProvider({ children }: { children: ReactNode }) {
  const inShell = isShell();
  const { addToast } = useToast();
  const { byAction } = useKeybindings();
  const [servers, setServers] = useState<ShellServer[] | null>(null);
  const [menu, setMenu] = useState<MenuState | null>(null);
  const [actions, setActions] = useState<ActionsState | null>(null);
  const [hoverId, setHoverId] = useState<string | null>(null);
  const [holdHints, setHoldHints] = useState(false);
  const [dragging, setDragging] = useState(false);

  const squaresRef = useRef<HostSquaresHandle | null>(null);
  const menuReturnRef = useRef<HTMLElement | null>(null);
  const actionsReturnRef = useRef<HTMLElement | null>(null);
  const actionRequestRef = useRef(0);
  const focusReturnRef = useRef<HTMLElement | null>(null);

  const platform = shellInfo()?.platform ?? "";
  const canReorder = inShell && canReorderShellHosts();

  const listSeqRef = useRef(0);
  const fetchServers = useCallback(() => {
    if (!isShell()) return;
    const seq = ++listSeqRef.current;
    void listShellServers().then((fresh) => {
      if (fresh !== null && seq === listSeqRef.current) setServers(fresh);
    });
  }, []);

  useEffect(() => {
    if (!inShell) return;
    fetchServers();
    return () => {
      listSeqRef.current++;
    };
  }, [inShell, fetchServers]);

  useEffect(() => {
    if (!inShell) return;
    if (canSubscribeShellServers()) return onShellServersChanged(fetchServers);
    window.addEventListener("focus", fetchServers);
    return () => window.removeEventListener("focus", fetchServers);
  }, [inShell, fetchServers]);

  const interactive = inShell && stripSwitcherEnabled(servers);
  const interactiveRef = useRef(interactive);
  interactiveRef.current = interactive;
  const self = servers?.find(isSelfHost) ?? null;
  const hostLabel = activeShellHostName(servers) ?? window.location.hostname;

  const selectHost = useCallback(
    (id: string) => {
      setMenu(null);
      setActions(null);
      void switchShellServer(id).then((ok) => {
        if (!ok) addToast("Host switch failed", "error");
      });
    },
    [addToast],
  );

  const reorderHost = useCallback(
    (id: string, from: number, to: number) => {
      setServers((prev) => (prev ? moveInList(prev, from, to) : prev));
      void reorderShellHosts(id, to).then((ok) => {
        if (!ok) {
          addToast("Shell host reorder failed", "error");
          fetchServers();
        }
      });
    },
    [addToast, fetchServers],
  );

  const actionsRef = useRef(actions);
  actionsRef.current = actions;
  const openActions = useCallback((anchor: HTMLElement, initialAction?: HostInitialAction, toggle = true) => {
    if (!interactiveRef.current) return;
    if (actionsRef.current !== null && initialAction === undefined) {
      if (!toggle) return;
      setActions(null);
      return;
    }
    const rect = anchor.getBoundingClientRect();
    actionsReturnRef.current = anchor;
    setMenu(null);
    setActions({
      anchorLeft: rect.left,
      anchorTop: rect.bottom + 4,
      initialAction,
      requestId: ++actionRequestRef.current,
    });
  }, []);

  const closeActions = useCallback(() => {
    setActions(null);
    actionsReturnRef.current?.focus();
  }, []);

  const menuRef = useRef(menu);
  menuRef.current = menu;
  const openMenu = useCallback(
    (focus: HostMenuFocus, anchor: HTMLElement) => {
      setActions(null);
      const prev = menuRef.current;
      if (prev !== null && focus.kind === "add" && prev.focus.kind === "add") {
        setMenu(null);
        return;
      }
      const rect = anchor.getBoundingClientRect();
      menuReturnRef.current = anchor;
      fetchServers();
      setMenu({
        anchorLeft: rect.left,
        anchorTop: rect.bottom + 4,
        focus,
      });
    },
    [fetchServers],
  );

  const closeMenu = useCallback((restoreFocus: boolean) => {
    setMenu(null);
    if (restoreFocus) menuReturnRef.current?.focus();
  }, []);

  useEffect(() => {
    if (!interactive) {
      setMenu(null);
      setActions(null);
    }
  }, [interactive]);

  useEffect(() => {
    if (!inShell) return;
    function onOpenRequest() {
      const add =
        document.querySelector<HTMLElement>('[data-testid="shell-host-add"]') ??
        document.querySelector<HTMLElement>("[data-host-menu-anchor]") ??
        document.querySelector<HTMLElement>('[data-testid="shell-nameplate"]') ??
        document.querySelector<HTMLElement>('[data-testid="shell-titlebar-strip"]');
      if (add && interactiveRef.current) openMenu({ kind: "add" }, add);
    }
    document.addEventListener(HOST_MENU_OPEN_EVENT, onOpenRequest);
    return () => document.removeEventListener(HOST_MENU_OPEN_EVENT, onOpenRequest);
  }, [inShell, openMenu]);

  useEffect(() => {
    if (!inShell) return;
    function openSelected(initialAction?: HostInitialAction, toggle = true) {
      const selected =
        document.querySelector<HTMLElement>('[data-host-id][aria-current="true"]') ??
        document.querySelector<HTMLElement>('[data-testid="shell-nameplate"]') ??
        document.querySelector<HTMLElement>('[data-testid="shell-titlebar-strip"]');
      if (selected) openActions(selected, initialAction, toggle);
    }
    const onOpenRequest = () => openSelected(undefined, false);
    const onEditRequest = () => openSelected("edit");
    const onRemoveRequest = () => openSelected("remove");
    document.addEventListener(HOST_ACTIONS_OPEN_EVENT, onOpenRequest);
    document.addEventListener(HOST_EDIT_OPEN_EVENT, onEditRequest);
    document.addEventListener(HOST_REMOVE_OPEN_EVENT, onRemoveRequest);
    return () => {
      document.removeEventListener(HOST_ACTIONS_OPEN_EVENT, onOpenRequest);
      document.removeEventListener(HOST_EDIT_OPEN_EVENT, onEditRequest);
      document.removeEventListener(HOST_REMOVE_OPEN_EVENT, onRemoveRequest);
    };
  }, [inShell, openActions]);

  const focusSquares = useCallback(() => {
    const active = document.activeElement;
    if (active instanceof HTMLElement && !squaresRef.current?.hasFocus()) {
      focusReturnRef.current = active;
    }
    setMenu(null);
    setActions(null);
    squaresRef.current?.focusActive();
  }, []);

  const releaseSquares = useCallback(() => {
    const back = focusReturnRef.current;
    focusReturnRef.current = null;
    if (back?.isConnected) back.focus();
    else if (document.activeElement instanceof HTMLElement) document.activeElement.blur();
  }, []);

  const chordBindingRef = useRef(byAction.get("host-strip-focus"));
  chordBindingRef.current = byAction.get("host-strip-focus");
  useEffect(() => {
    if (!inShell) return;
    function onKey(e: KeyboardEvent) {
      const binding = chordBindingRef.current;
      if (!binding?.enabled || !matchesCombo(e, binding)) return;
      if (shouldSuppressChord(e.target)) return;
      if (!interactiveRef.current || !squaresRef.current) return;
      e.preventDefault();
      if (squaresRef.current.hasFocus()) releaseSquares();
      else focusSquares();
    }
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [inShell, focusSquares, releaseSquares]);

  useEffect(() => {
    if (!inShell) return;
    function onFocusRequest() {
      if (interactiveRef.current && squaresRef.current) focusSquares();
    }
    document.addEventListener(HOST_STRIP_FOCUS_EVENT, onFocusRequest);
    return () => document.removeEventListener(HOST_STRIP_FOCUS_EVENT, onFocusRequest);
  }, [inShell, focusSquares]);

  useEffect(() => {
    if (!inShell) return;
    function onKey(e: KeyboardEvent) {
      setHoldHints(isHintChord(e, platform));
    }
    const clear = () => setHoldHints(false);
    window.addEventListener("keydown", onKey);
    window.addEventListener("keyup", onKey);
    window.addEventListener("blur", clear);
    return () => {
      window.removeEventListener("keydown", onKey);
      window.removeEventListener("keyup", onKey);
      window.removeEventListener("blur", clear);
    };
  }, [inShell, platform]);

  const value = useMemo<ShellHostsContextValue>(
    () => ({
      servers,
      setServers,
      fetchServers,
      interactive,
      platform,
      canReorder,
      self,
      hostLabel,
      hoverId,
      setHoverId,
      holdHints,
      dragging,
      setDragging,
      selectHost,
      reorderHost,
      openMenu,
      closeMenu,
      openActions,
      closeActions,
      squaresRef,
      focusSquares,
      releaseSquares,
    }),
    [
      servers,
      fetchServers,
      interactive,
      platform,
      canReorder,
      self,
      hostLabel,
      hoverId,
      holdHints,
      dragging,
      selectHost,
      reorderHost,
      openMenu,
      closeMenu,
      openActions,
      closeActions,
      focusSquares,
      releaseSquares,
    ],
  );

  return (
    <ShellHostsContext.Provider value={value}>
      {children}
      {interactive && menu !== null && servers !== null && (
        <HostMenu
          servers={servers}
          setServers={setServers}
          fetchServers={fetchServers}
          platform={platform}
          anchorLeft={menu.anchorLeft}
          anchorTop={menu.anchorTop}
          onClose={closeMenu}
        />
      )}
      {interactive && actions !== null && servers !== null && (
        <HostActionsPopover
          key={actions.requestId}
          servers={servers}
          setServers={setServers}
          fetchServers={fetchServers}
          platform={platform}
          anchorLeft={actions.anchorLeft}
          anchorTop={actions.anchorTop}
          initialAction={actions.initialAction}
          onClose={closeActions}
        />
      )}
    </ShellHostsContext.Provider>
  );
}
