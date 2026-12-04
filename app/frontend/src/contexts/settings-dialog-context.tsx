import { createContext, useContext, useCallback, useLayoutEffect, useMemo, useState } from "react";
import { useNavigate, useSearch } from "@tanstack/react-router";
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
import { setQuakeMachineState } from "@/lib/quake-terminal";

export type { SettingsTab } from "@/lib/settings-address";

export type SettingsDialogState = {
  isOpen: boolean;
  activeTab: SettingsTab;
  address: SettingsAddress;
  serializedAddress: string;
  /** Bumps when an explicit open names the place already showing, so the
   *  anchor resolver re-runs (focus + scroll) without a history entry. */
  arrival: number;
  openSettings: (address?: SettingsAddressInput) => void;
  closeSettings: () => void;
  setActiveTab: (tab: SettingsTab) => void;
};

export const SettingsDialogContext = createContext<SettingsDialogState | null>(null);

export function SettingsDialogProvider({ children, onOpenRequest }: {
  children: React.ReactNode;
  onOpenRequest?: () => void;
}) {
  const navigate = useNavigate();
  const rawAddress = useSearch({ strict: false })[SETTINGS_SEARCH_KEY];
  const isOpen = rawAddress !== undefined;
  const address = useMemo(() => parseSettingsAddress(rawAddress), [rawAddress]);
  const serializedAddress = serializeSettingsAddress(address);
  const presetName = isOpen ? agentPresetName(address) : undefined;
  const [arrival, setArrival] = useState(0);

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

  const openSettings = useCallback((input?: SettingsAddressInput) => {
    onOpenRequest?.();
    if (isOpen && input === undefined) return;
    const next = serializeSettingsAddress(input ?? SETTINGS_PLACES.general);
    if (!isOpen || next !== serializedAddress) updateSearch(next, isOpen);
    else setArrival((n) => n + 1);
  }, [isOpen, onOpenRequest, serializedAddress, updateSearch]);

  const closeSettings = useCallback(() => {
    if (isOpen) updateSearch(undefined, true);
  }, [isOpen, updateSearch]);

  const setActiveTab = useCallback((tab: SettingsTab) => openSettings(tab), [openSettings]);
  const value = useMemo<SettingsDialogState>(() => ({
    isOpen,
    activeTab: address.tab,
    address,
    serializedAddress,
    arrival,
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
  openSettings: () => {},
  closeSettings: () => {},
  setActiveTab: () => {},
};

export function useSettingsDialog(): SettingsDialogState {
  return useContext(SettingsDialogContext) ?? INERT_SETTINGS_DIALOG;
}
