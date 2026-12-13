import {
  createContext,
  useContext,
  useState,
  useCallback,
  useMemo,
  useRef,
  type ReactNode,
} from "react";
import type { ProjectSession, WindowInfo } from "@/types";
import { evaluateIsMobile } from "@/hooks/use-is-mobile";
import { markComposeStripFocusOnOpen } from "@/lib/compose-strip-events";
import { clampViewerNumber, SIDEBAR_WIDTH_BOUNDS, TERMINAL_FONT_BOUNDS } from "@/lib/viewer-prefs";
import {
  readCachedSidebarOpen,
  readCachedViewerNumber,
  SIDEBAR_OPEN_STORAGE_KEY,
  SIDEBAR_WIDTH_STORAGE_KEY,
  TERMINAL_FONT_STORAGE_KEY,
  writeCachedViewerValue,
} from "@/lib/viewer-prefs-cache";
import { getViewerPrefsSnapshot, useViewerPrefs, writeBrowserViewerPref, writeViewerPref } from "@/lib/viewer-prefs-store";

export { SIDEBAR_WIDTH_BOUNDS, TERMINAL_FONT_BOUNDS };

export type BreadcrumbDropdownItem = {
  label: string;
  href: string;
  current?: boolean;
  icon?: ReactNode;
};

const MINIMAL_UI_STORAGE_KEY = "hexokit-minimal-ui";
const FIXED_WIDTH_STORAGE_KEY = "hexokit-fixed-width";
const COMPOSE_STRIP_STORAGE_KEY = "hexokit-compose-strip";
const SCROLL_LOCK_STORAGE_KEY = "hexokit-scroll-lock";

// Device defaults used when no font preference is stored.
const TERMINAL_FONT_DEFAULT_MOBILE = 11;
const TERMINAL_FONT_DEFAULT_DESKTOP = 13;

function readStoredFlag(key: string): boolean {
  try {
    return localStorage.getItem(key) === "true";
  } catch {
    return false;
  }
}

/** Whether the docked compose strip is enabled (a global chrome preference,
 * persisted like `fixedWidth`). The default is ON: only an explicit stored
 * `"false"` — what `toggleComposeStrip` writes on the on→off transition —
 * reads off, so every existing opt-out survives the default without a
 * migration. An absent, unreadable, or corrupt value reads as the default. */
function readComposeStrip(): boolean {
  try {
    return localStorage.getItem(COMPOSE_STRIP_STORAGE_KEY) !== "false";
  } catch {
    return true;
  }
}

/** Whether the compose preference was DEFAULTED at mount — no stored value
 * (or an unreadable store) — as opposed to chosen. Read once: the first-render
 * notice fires only when the default is what put the strip on screen. */
function readComposeStripDefaulted(): boolean {
  try {
    return localStorage.getItem(COMPOSE_STRIP_STORAGE_KEY) === null;
  } catch {
    return true;
  }
}

/** Whether terminal scroll-lock is engaged (a global chrome preference,
 * persisted like `composeStripEnabled`). Absent or unreadable key defaults to
 * unlocked. */
function readScrollLocked(): boolean {
  try {
    return localStorage.getItem(SCROLL_LOCK_STORAGE_KEY) === "true";
  } catch {
    return false;
  }
}

/** Whether the current viewport should be treated as mobile for layout
 * defaults. `useIsMobile`'s rule (narrow width OR coarse pointer) evaluated
 * once at state init, where hooks can't run. Guarded for non-browser envs. */
function isMobileViewport(): boolean {
  return evaluateIsMobile();
}

function readSidebarWidth(): number {
  const cached = readCachedViewerNumber(SIDEBAR_WIDTH_STORAGE_KEY);
  return cached === undefined ? SIDEBAR_WIDTH_BOUNDS.default : clampViewerNumber(cached, SIDEBAR_WIDTH_BOUNDS);
}

/** Device default terminal font size when no explicit preference is stored.
 * Reuses the same mobile rule as the rest of the chrome (narrow width OR
 * coarse pointer) via the shared `isMobileViewport()` helper. */
function deviceDefaultFontSize(): number {
  return isMobileViewport() ? TERMINAL_FONT_DEFAULT_MOBILE : TERMINAL_FONT_DEFAULT_DESKTOP;
}

/** Stored terminal-font preference (clamped) if present; otherwise null = "no
 * preference, use the device default". A null/absent key is the unset state
 * that `resetTerminalFont` returns to. */
function readTerminalFontSize(): number | null {
  const cached = readCachedViewerNumber(TERMINAL_FONT_STORAGE_KEY);
  return cached === undefined ? null : clampViewerNumber(cached, TERMINAL_FONT_BOUNDS);
}

type ChromeState = {
  currentSession: ProjectSession | null;
  currentWindow: WindowInfo | null;
  sidebarOpen: boolean;
  sidebarWidth: number;
  isConnected: boolean;
  minimalUI: boolean;
  fixedWidth: boolean;
  /** Effective terminal font size in px — the stored preference if set, else
   * the device default (11 mobile / 13 desktop). This is what `TerminalClient`
   * reads and what the top-bar combo control displays. */
  terminalFontSize: number;
  /** Whether the docked compose strip is enabled — a global chrome preference
   * persisted to `hexokit-compose-strip`, ON by default. The compose surface
   * always mounts; this picks the expanded strip over the collapsed tongue. */
  composeStripEnabled: boolean;
  /** True when `composeStripEnabled` came from the default rather than a
   * stored choice, read once at provider mount and never updated. Gates the
   * one-time "on by default" notice. */
  composeStripDefaulted: boolean;
  /** Whether terminal scroll-lock is engaged — a global chrome preference
   * persisted to `hexokit-scroll-lock` so the lock survives remounts, route
   * changes, and mobile tab reloads. Every TerminalClient (single-terminal
   * and board panes) suppresses tap-to-focus while this is on. */
  scrollLocked: boolean;
};

type ChromeDispatch = {
  setCurrentSession: (session: ProjectSession | null) => void;
  setCurrentWindow: (win: WindowInfo | null) => void;
  /** A manual toggle or focus action saves the viewer preference. */
  setSidebarOpen: (open: boolean) => void;
  /** Navigation and drawer dismissal affect only this view in the desktop app. */
  dismissSidebar: () => void;
  /** In-memory only — does NOT touch localStorage. Use during drag for live
   * resize updates; call `persistSidebarWidth` once the drag completes to
   * commit the final value. Persisting on every pointermove (40-100/s)
   * regresses the pre-change behavior where the value was only written at
   * drag-end. */
  setSidebarWidth: (width: number) => void;
  /** Save the current sidebar width once the drag ends. */
  persistSidebarWidth: (width: number) => void;
  setIsConnected: (connected: boolean) => void;
  setMinimalUI: (enabled: boolean) => void;
  toggleFixedWidth: () => void;
  /** Step the terminal font up/down by one step from the *effective* size,
   * clamped into TERMINAL_FONT_BOUNDS and saved as a viewer preference. The first
   * step from the unset state operates on the device default. */
  increaseTerminalFont: () => void;
  decreaseTerminalFont: () => void;
  /** Forget the preference: removes the stored key so the effective size falls
   * back to the device default. */
  resetTerminalFont: () => void;
  /** Toggle the docked compose strip on/off, persisting to localStorage. */
  toggleComposeStrip: () => void;
  /** Set terminal scroll-lock on/off, persisting to localStorage. */
  setScrollLocked: (locked: boolean) => void;
};

const ChromeStateContext = createContext<ChromeState | null>(null);
const ChromeDispatchContext = createContext<ChromeDispatch | null>(null);

export function ChromeProvider({ children }: { children: React.ReactNode }) {
  const [currentSession, setCurrentSession] = useState<ProjectSession | null>(null);
  const [currentWindow, setCurrentWindow] = useState<WindowInfo | null>(null);
  const viewer = useViewerPrefs();
  const [defaultSidebarOpen] = useState(() => !isMobileViewport());
  const [localSidebarOpen, setLocalSidebarOpen] = useState(() => readCachedSidebarOpen() ?? defaultSidebarOpen);
  const [localSidebarWidth, setLocalSidebarWidth] = useState(readSidebarWidth);
  const [dismissedAt, setDismissedAt] = useState<number | null>(null);
  const [dragWidth, setDragWidth] = useState<number | null>(null);
  const appWide = viewer.confirmed !== null;
  const sidebarOpen = dismissedAt !== viewer.sidebarOpenRevision &&
    (viewer.effective.sidebarOpen ?? (appWide ? defaultSidebarOpen : localSidebarOpen));
  const sidebarWidth = dragWidth ?? viewer.effective.sidebarWidth ??
    (appWide ? SIDEBAR_WIDTH_BOUNDS.default : localSidebarWidth);

  const setSidebarOpen = useCallback((open: boolean) => {
    setDismissedAt(null);
    writeViewerPref("sidebarOpen", open, () => {
      writeCachedViewerValue(SIDEBAR_OPEN_STORAGE_KEY, open);
      setLocalSidebarOpen(open);
    });
  }, []);

  const dismissSidebar = useCallback(() => {
    setDismissedAt(getViewerPrefsSnapshot().sidebarOpenRevision);
    writeBrowserViewerPref(() => {
      writeCachedViewerValue(SIDEBAR_OPEN_STORAGE_KEY, false);
      setLocalSidebarOpen(false);
    });
  }, []);

  const setSidebarWidth = useCallback((width: number) => {
    setDragWidth(clampViewerNumber(width, SIDEBAR_WIDTH_BOUNDS));
  }, []);

  const persistSidebarWidth = useCallback((width: number) => {
    const clamped = clampViewerNumber(width, SIDEBAR_WIDTH_BOUNDS);
    setDragWidth(null);
    writeViewerPref("sidebarWidth", clamped, () => {
      writeCachedViewerValue(SIDEBAR_WIDTH_STORAGE_KEY, clamped);
      setLocalSidebarWidth(clamped);
    });
  }, []);

  const [isConnected, setIsConnected] = useState(false);
  // Local to this viewer and host. Read before layout, and commit each choice
  // immediately so reloads and restarts never depend on an unload event.
  const [minimalUI, setMinimalUIState] = useState(() => readStoredFlag(MINIMAL_UI_STORAGE_KEY));
  const setMinimalUI = useCallback((enabled: boolean) => {
    try {
      localStorage.setItem(MINIMAL_UI_STORAGE_KEY, String(enabled));
    } catch {
      // BoolToggle surfaces the failure and keeps the last saved value.
      throw new Error("Could not save Minimal UI. Allow local storage and try again.");
    }
    setMinimalUIState(enabled);
  }, []);

  const [fixedWidth, setFixedWidth] = useState(() => readStoredFlag(FIXED_WIDTH_STORAGE_KEY));

  const toggleFixedWidth = useCallback(() => {
    setFixedWidth((prev) => {
      const next = !prev;
      try { localStorage.setItem(FIXED_WIDTH_STORAGE_KEY, String(next)); } catch { /* noop */ }
      return next;
    });
  }, []);

  const [localFont, setLocalFont] = useState(readTerminalFontSize);
  const localFontRef = useRef(localFont);
  const font = viewer.effective.terminalFontSize;
  const terminalFontSize = (font === undefined && !appWide ? localFont : font) ?? deviceDefaultFontSize();

  const saveFont = useCallback((value: number | null) => {
    writeViewerPref("terminalFontSize", value, () => {
      writeCachedViewerValue(TERMINAL_FONT_STORAGE_KEY, value);
      localFontRef.current = value;
      setLocalFont(value);
    });
  }, []);

  const stepTerminalFont = useCallback((delta: number) => {
    const { confirmed, effective } = getViewerPrefsSnapshot();
    const current = effective.terminalFontSize;
    const preferred = current === undefined && confirmed === null ? localFontRef.current : current;
    saveFont(clampViewerNumber((preferred ?? deviceDefaultFontSize()) + delta, TERMINAL_FONT_BOUNDS));
  }, [saveFont]);

  const increaseTerminalFont = useCallback(() => stepTerminalFont(TERMINAL_FONT_BOUNDS.step), [stepTerminalFont]);
  const decreaseTerminalFont = useCallback(() => stepTerminalFont(-TERMINAL_FONT_BOUNDS.step), [stepTerminalFont]);
  const resetTerminalFont = useCallback(() => saveFont(null), [saveFont]);

  const [composeStripEnabled, setComposeStripEnabled] = useState(readComposeStrip);
  // Read-once by construction: `useState` with an initializer runs it at
  // mount only, and no setter exists.
  const [composeStripDefaulted] = useState(readComposeStripDefaulted);

  const toggleComposeStrip = useCallback(() => {
    setComposeStripEnabled((prev) => {
      const next = !prev;
      // OPEN transition (off→on): mark the focus-on-open flag so the strip's
      // mount effect focuses its textarea (260801-sm6g — every open path
      // funnels through this toggle: `>_` chip, palette, ⌘I/⇧Ctrl+E chord,
      // drag-drop enable, board twin). Idempotent, so StrictMode's
      // double-invoked updater is harmless. Route remounts never call this →
      // never focus.
      if (!prev) markComposeStripFocusOnOpen();
      try { localStorage.setItem(COMPOSE_STRIP_STORAGE_KEY, String(next)); } catch { /* noop */ }
      return next;
    });
  }, []);

  const [scrollLocked, setScrollLockedState] = useState(readScrollLocked);

  const setScrollLocked = useCallback((locked: boolean) => {
    try { localStorage.setItem(SCROLL_LOCK_STORAGE_KEY, String(locked)); } catch { /* noop */ }
    setScrollLockedState(locked);
  }, []);

  const stateValue = useMemo<ChromeState>(
    () => ({ currentSession, currentWindow, sidebarOpen, sidebarWidth, isConnected, fixedWidth, minimalUI, terminalFontSize, composeStripEnabled, composeStripDefaulted, scrollLocked }),
    [currentSession, currentWindow, sidebarOpen, sidebarWidth, isConnected, fixedWidth, minimalUI, terminalFontSize, composeStripEnabled, composeStripDefaulted, scrollLocked],
  );

  const dispatchRef = useRef<ChromeDispatch | null>(null);
  if (!dispatchRef.current) {
    dispatchRef.current = {
      setCurrentSession,
      setCurrentWindow,
      setSidebarOpen,
      dismissSidebar,
      setSidebarWidth,
      persistSidebarWidth,
      setIsConnected,
      setMinimalUI,
      toggleFixedWidth,
      increaseTerminalFont,
      decreaseTerminalFont,
      resetTerminalFont,
      toggleComposeStrip,
      setScrollLocked,
    };
  }

  return (
    <ChromeStateContext.Provider value={stateValue}>
      <ChromeDispatchContext.Provider value={dispatchRef.current}>
        {children}
      </ChromeDispatchContext.Provider>
    </ChromeStateContext.Provider>
  );
}

export function useChrome(): ChromeState & ChromeDispatch {
  const state = useContext(ChromeStateContext);
  const dispatch = useContext(ChromeDispatchContext);
  if (!state || !dispatch) throw new Error("useChrome must be used within ChromeProvider");
  return useMemo(() => ({ ...state, ...dispatch }), [state, dispatch]);
}

export function useChromeState(): ChromeState {
  const state = useContext(ChromeStateContext);
  if (!state) throw new Error("useChromeState must be used within ChromeProvider");
  return state;
}

export function useChromeDispatch(): ChromeDispatch {
  const dispatch = useContext(ChromeDispatchContext);
  if (!dispatch) throw new Error("useChromeDispatch must be used within ChromeProvider");
  return dispatch;
}
