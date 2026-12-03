import { useState, type ReactNode } from "react";
import { SettingsDialogContext } from "@/contexts/settings-dialog-context";
import {
  parseSettingsAddress,
  serializeSettingsAddress,
  SETTINGS_PLACES,
  type SettingsAddressInput,
} from "@/lib/settings-address";

export function TestSettingsDialogProvider({ children, onSearchChange }: {
  children: ReactNode;
  onSearchChange?: (search: { settings?: string }) => void;
}) {
  const [settings, setSettings] = useState<string>();
  const [arrival, setArrival] = useState(0);
  const address = parseSettingsAddress(settings);
  const update = (next: string | undefined) => {
    setSettings(next);
    onSearchChange?.(next === undefined ? {} : { settings: next });
  };
  const openSettings = (input?: SettingsAddressInput) => {
    if (input === undefined && settings !== undefined) return;
    const next = serializeSettingsAddress(input ?? SETTINGS_PLACES.general);
    // Like production, re-requesting the place already showing is an arrival,
    // not a navigation; `onSearchChange` still reports every requested place.
    if (next === settings) {
      setArrival((n) => n + 1);
      onSearchChange?.({ settings: next });
    } else update(next);
  };
  return (
    <SettingsDialogContext.Provider value={{
      isOpen: settings !== undefined,
      activeTab: address.tab,
      address,
      serializedAddress: serializeSettingsAddress(address),
      arrival,
      openSettings,
      closeSettings: () => update(undefined),
      setActiveTab: openSettings,
    }}>
      {children}
    </SettingsDialogContext.Provider>
  );
}
