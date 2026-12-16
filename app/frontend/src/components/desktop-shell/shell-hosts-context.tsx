import {
  createContext,
  useCallback,
  useContext,
  useEffect,
  useMemo,
  useRef,
  useState,
  type ReactNode,
  type RefObject,
} from "react";
import { useToast } from "@/components/toast";
import { useKeybindings } from "@/hooks/use-keybindings";
import { matchesCombo, shouldSuppressChord } from "@/lib/keybindings";
import {
  useHasModifierHintsProvider,
  useModifierHoldTier,
} from "@/hooks/use-modifier-hints";
import {
  isHostSquareHintTier,
  isModifierOnlyKey,
  MODIFIER_HINT_DELAY_MS,
} from "@/lib/modifier-hints";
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
  HOST_MENU_OPEN_EVENT,
  HOST_STRIP_FOCUS_EVENT,
  isHintChord,
  isSelfHost,
  moveInList,
  stripSwitcherEnabled,
} from "@/lib/shell-strip";
import { HostMenu, type HostMenuFocus } from "./host-menu";
import type { HostSquaresHandle } from "./host-squares";

interface MenuState {
  anchorLeft: number;
  anchorTop: number;
  focus: HostMenuFocus;
}

export interface ShellHostsContextValue {
  servers: ShellServer[] | null;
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
  squaresRef: RefObject<HostSquaresHandle | null>;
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
 * `servers:list` subscription and `HostMenu`.
 */
export function ShellHostsProvider({ children }: { children: ReactNode }) {
  const inShell = isShell();
  const { addToast } = useToast();
  const { byAction, host } = useKeybindings();
  const [servers, setServers] = useState<ShellServer[] | null>(null);
  const [menu, setMenu] = useState<MenuState | null>(null);
  const [hoverId, setHoverId] = useState<string | null>(null);
  const [dragging, setDragging] = useState(false);

  const squaresRef = useRef<HostSquaresHandle | null>(null);
  const menuReturnRef = useRef<HTMLElement | null>(null);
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

  const menuRef = useRef(menu);
  menuRef.current = menu;
  const openMenu = useCallback(
    (focus: HostMenuFocus, anchor: HTMLElement) => {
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

  const focusSquares = useCallback(() => {
    const active = document.activeElement;
    if (active instanceof HTMLElement && !squaresRef.current?.hasFocus()) {
      focusReturnRef.current = active;
    }
    setMenu(null);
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
  const platformRef = useRef(host.platform);
  platformRef.current = host.platform;
  useEffect(() => {
    if (!inShell) return;
    function onKey(e: KeyboardEvent) {
      const binding = chordBindingRef.current;
      if (!binding?.enabled || !matchesCombo(e, binding, platformRef.current)) return;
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

  const sharedHeldTier = useModifierHoldTier();
  const hasSharedModifierHints = useHasModifierHintsProvider();
  const [fallbackHoldHints, setFallbackHoldHints] = useState(false);

  useEffect(() => {
    if (!inShell || hasSharedModifierHints) return;
    let timer: number | null = null;
    const clearTimer = () => {
      if (timer !== null) {
        window.clearTimeout(timer);
        timer = null;
      }
    };
    const reset = () => {
      clearTimer();
      setFallbackHoldHints(false);
    };
    function onKeyDown(e: KeyboardEvent) {
      if (!isModifierOnlyKey(e)) {
        reset();
        return;
      }
      if (!isHintChord(e, platform)) {
        reset();
        return;
      }
      if (timer === null) {
        timer = window.setTimeout(() => {
          timer = null;
          setFallbackHoldHints(true);
        }, MODIFIER_HINT_DELAY_MS);
      }
    }
    function onKeyUp(e: KeyboardEvent) {
      if (!isHintChord(e, platform)) reset();
    }
    window.addEventListener("keydown", onKeyDown);
    window.addEventListener("keyup", onKeyUp);
    window.addEventListener("blur", reset);
    return () => {
      clearTimer();
      window.removeEventListener("keydown", onKeyDown);
      window.removeEventListener("keyup", onKeyUp);
      window.removeEventListener("blur", reset);
    };
  }, [inShell, hasSharedModifierHints, platform]);

  const effectiveHoldHints = hasSharedModifierHints
    ? inShell && isHostSquareHintTier(sharedHeldTier, platform)
    : fallbackHoldHints;

  const value = useMemo<ShellHostsContextValue>(
    () => ({
      servers,
      interactive,
      platform,
      canReorder,
      self,
      hostLabel,
      hoverId,
      setHoverId,
      holdHints: effectiveHoldHints,
      dragging,
      setDragging,
      selectHost,
      reorderHost,
      openMenu,
      squaresRef,
      releaseSquares,
    }),
    [
      servers,
      interactive,
      platform,
      canReorder,
      self,
      hostLabel,
      hoverId,
      effectiveHoldHints,
      dragging,
      selectHost,
      reorderHost,
      openMenu,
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
    </ShellHostsContext.Provider>
  );
}
