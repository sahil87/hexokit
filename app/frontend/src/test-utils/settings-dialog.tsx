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
  const address = parseSettingsAddress(settings);
  const update = (next: string | undefined) => {
    setSettings(next);
    onSearchChange?.(next === undefined ? {} : { settings: next });
  };
  const openSettings = (input?: SettingsAddressInput) => {
    if (input !== undefined || settings === undefined) {
      update(serializeSettingsAddress(input ?? SETTINGS_PLACES.general));
    }
  };
  return (
    <SettingsDialogContext.Provider value={{
      isOpen: settings !== undefined,
      activeTab: address.tab,
      address,
      serializedAddress: serializeSettingsAddress(address),
      openSettings,
      closeSettings: () => update(undefined),
      setActiveTab: openSettings,
    }}>
      {children}
    </SettingsDialogContext.Provider>
  );
}
