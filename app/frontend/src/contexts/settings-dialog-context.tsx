import { createContext, useContext, useCallback, useMemo, useState } from "react";
import { useNavigate, useSearch } from "@tanstack/react-router";
import {
  parseSettingsAddress,
  serializeSettingsAddress,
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
  openSettings: (address?: SettingsAddressInput) => void;
  closeSettings: () => void;
  setActiveTab: (tab: SettingsTab) => void;
};

const SettingsDialogContext = createContext<SettingsDialogState | null>(null);

export function SettingsDialogProvider({ children }: { children: React.ReactNode }) {
  const [fallbackAddress, setFallbackAddress] = useState<string>();
  let routerSearch: Record<string, unknown> | null = null;
  let routerNavigate: ReturnType<typeof useNavigate> | undefined;
  try {
    routerNavigate = useNavigate();
    routerSearch = useSearch({ strict: false });
  } catch {
    // Isolated component harnesses may not provide a router; production always has one.
  }

  const rawAddress = routerSearch
    ? routerSearch[SETTINGS_SEARCH_KEY]
    : fallbackAddress;
  const isOpen = typeof rawAddress === "string";
  const address = useMemo(() => parseSettingsAddress(rawAddress), [rawAddress]);
  const serializedAddress = useMemo(() => serializeSettingsAddress(address), [address]);

  const openSettings = useCallback(
    (input?: SettingsAddressInput) => {
      if (isOpen && input === undefined) return;
      const next = serializeSettingsAddress(input ?? { tab: "general" });
      if (isOpen && next === serializedAddress) return;
      if (!isOpen) setQuakeMachineState("rest");
      if (routerNavigate && routerSearch) {
        void routerNavigate({
          to: ".",
          search: (previous: Record<string, unknown>) => ({
            ...previous,
            [SETTINGS_SEARCH_KEY]: next,
          }),
          replace: isOpen,
        });
      } else {
        setFallbackAddress(next);
      }
    },
    [isOpen, serializedAddress, routerNavigate, routerSearch],
  );

  const closeSettings = useCallback(() => {
    if (!isOpen) return;
    if (routerNavigate && routerSearch) {
      void routerNavigate({
        to: ".",
        search: (previous: Record<string, unknown>) => {
          const next = { ...previous };
          delete next[SETTINGS_SEARCH_KEY];
          return next;
        },
        replace: true,
      });
    } else {
      setFallbackAddress(undefined);
    }
  }, [isOpen, routerNavigate, routerSearch]);

  const setActiveTab = useCallback(
    (tab: SettingsTab) => openSettings({ tab }),
    [openSettings],
  );

  const value = useMemo<SettingsDialogState>(
    () => ({
      isOpen,
      activeTab: address.tab,
      address,
      serializedAddress,
      openSettings,
      closeSettings,
      setActiveTab,
    }),
    [isOpen, address, serializedAddress, openSettings, closeSettings, setActiveTab],
  );

  return (
    <SettingsDialogContext.Provider value={value}>{children}</SettingsDialogContext.Provider>
  );
}

const INERT_SETTINGS_DIALOG: SettingsDialogState = {
  isOpen: false,
  activeTab: "general",
  address: { tab: "general" },
  serializedAddress: "general",
  openSettings: () => {},
  closeSettings: () => {},
  setActiveTab: () => {},
};

export function useSettingsDialog(): SettingsDialogState {
  return useContext(SettingsDialogContext) ?? INERT_SETTINGS_DIALOG;
}
