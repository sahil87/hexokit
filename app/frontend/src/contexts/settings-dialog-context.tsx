import { createContext, useContext, useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState } from "react";
import { useNavigate, useRouter, useSearch } from "@tanstack/react-router";
import { discardPresetsIntentOutside } from "@/lib/agent-presets-intent";
import {
  agentPresetName,
  parseSettingsAddress,
  serializeSettingsAddress,
  SETTINGS_PLACES,
  SETTINGS_SEARCH_KEY,
  type SettingsAddress,
  type SettingsAddressInput,
  type SettingsTab,
} from "@/lib/settings-address";
import { onShellOpenSettings } from "@/lib/shell";
import { setQuakeMachineState } from "@/lib/quake-terminal";

export type { SettingsTab } from "@/lib/settings-address";

export type OpenSettings = (address?: SettingsAddressInput, options?: { quiet?: boolean }) => void;

export type SettingsDialogState = {
  isOpen: boolean;
  activeTab: SettingsTab;
  address: SettingsAddress;
  serializedAddress: string;
  /** Bumps when an explicit open names the place already showing, so the
   *  anchor resolver re-runs (focus + scroll) without a history entry. */
  arrival: number;
  quietAddress: { readonly current: string | undefined };
  cancelArrivalRef: React.RefObject<(() => void) | null>;
  openSettings: OpenSettings;
  closeSettings: () => void;
  setActiveTab: (tab: SettingsTab) => void;
};

export const SettingsDialogContext = createContext<SettingsDialogState | null>(null);

export function SettingsDialogProvider({ children, onOpenRequest }: {
  children: React.ReactNode;
  onOpenRequest?: () => void;
}) {
  const navigate = useNavigate();
  const { history } = useRouter();
  const rawSearch = useSearch({
    strict: false,
    select: (s) => (s as Record<string, unknown>)[SETTINGS_SEARCH_KEY],
  });
  const rawAddress =
    rawSearch !== null && typeof rawSearch === "object"
      ? (rawSearch as Record<string, unknown>)[SETTINGS_SEARCH_KEY]
      : rawSearch;
  const isOpen = rawAddress !== undefined;
  const address = useMemo(() => parseSettingsAddress(rawAddress), [rawAddress]);
  const serializedAddress = serializeSettingsAddress(address);
  const presetName = isOpen ? agentPresetName(address) : undefined;
  const [arrival, setArrival] = useState(0);
  const quietAddress = useRef<string>(undefined);
  const cancelArrivalRef = useRef<(() => void) | null>(null);

  useLayoutEffect(() => history.subscribe(({ action, location }) => {
    if (quietAddress.current === undefined) return;
    const sameAddress = new URLSearchParams(location.search).get(SETTINGS_SEARCH_KEY) === quietAddress.current;
    if (action.type === "REPLACE" && sameAddress) return;
    quietAddress.current = undefined;
    // Traversal can return to the same Settings address on another history entry.
    if (sameAddress && action.type !== "PUSH") setArrival((n) => n + 1);
  }), [history]);

  useLayoutEffect(() => {
    if (isOpen) setQuakeMachineState("rest");
  }, [isOpen]);

  useLayoutEffect(() => {
    discardPresetsIntentOutside(presetName, isOpen && address.tab === "agents");
  }, [isOpen, address.tab, presetName]);

  useLayoutEffect(() => {
    if (isOpen) onOpenRequest?.();
  }, [isOpen, onOpenRequest]);

  const updateSearch = useCallback((nextAddress: string | undefined, replace: boolean) => {
    void navigate({
      // Fuzzy Not Found matches can have a shorter route template than the URL.
      to: ".",
      unsafeRelative: "path",
      hash: true,
      resetScroll: false,
      hashScrollIntoView: false,
      search: (previous: Record<string, unknown>) => {
        const next = { ...previous };
        if (nextAddress === undefined) delete next[SETTINGS_SEARCH_KEY];
        else next[SETTINGS_SEARCH_KEY] = nextAddress;
        return next;
      },
      replace,
    });
  }, [navigate]);

  const openSettings = useCallback<OpenSettings>((input, options) => {
    const next = serializeSettingsAddress(input ?? SETTINGS_PLACES.general);
    if (isOpen && options?.quiet) {
      if (input === undefined) return;
      quietAddress.current = next;
      cancelArrivalRef.current?.();
      if (next !== serializedAddress) updateSearch(next, true);
      return;
    }
    quietAddress.current = undefined;
    onOpenRequest?.();
    if (isOpen && input === undefined) return;
    if (!isOpen || next !== serializedAddress) updateSearch(next, isOpen);
    else setArrival((n) => n + 1);
  }, [isOpen, onOpenRequest, serializedAddress, updateSearch]);

  const closeSettings = useCallback(() => {
    quietAddress.current = undefined;
    if (isOpen) updateSearch(undefined, true);
  }, [isOpen, updateSearch]);

  const setActiveTab = useCallback((tab: SettingsTab) => openSettings(tab), [openSettings]);
  const openSettingsRef = useRef(openSettings);
  openSettingsRef.current = openSettings;

  useEffect(() => {
    return onShellOpenSettings((tab) => {
      openSettingsRef.current(tab);
    });
  }, []);

  const value = useMemo<SettingsDialogState>(() => ({
    isOpen,
    activeTab: address.tab,
    address,
    serializedAddress,
    arrival,
    quietAddress,
    cancelArrivalRef,
    openSettings,
    closeSettings,
    setActiveTab,
  }), [isOpen, address, serializedAddress, arrival, openSettings, closeSettings, setActiveTab]);

  return <SettingsDialogContext.Provider value={value}>{children}</SettingsDialogContext.Provider>;
}

const INERT_SETTINGS_DIALOG: SettingsDialogState = {
  isOpen: false,
  activeTab: SETTINGS_PLACES.general.tab,
  address: SETTINGS_PLACES.general,
  serializedAddress: serializeSettingsAddress(SETTINGS_PLACES.general),
  arrival: 0,
  quietAddress: { current: undefined },
  cancelArrivalRef: { current: null },
  openSettings: () => {},
  closeSettings: () => {},
  setActiveTab: () => {},
};

export function useSettingsDialog(): SettingsDialogState {
  return useContext(SettingsDialogContext) ?? INERT_SETTINGS_DIALOG;
}
