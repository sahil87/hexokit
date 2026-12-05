import { useMemo, useRef, useState, type ReactNode } from "react";
import { SettingsDialogContext, type OpenSettings } from "@/contexts/settings-dialog-context";
import {
  parseSettingsAddress,
  serializeSettingsAddress,
  SETTINGS_PLACES,
} from "@/lib/settings-address";

export function TestSettingsDialogProvider({ children, onSearchChange }: {
  children: ReactNode;
  onSearchChange?: (search: { settings?: string }) => void;
}) {
  const [settings, setSettings] = useState<string>();
  const [arrival, setArrival] = useState(0);
  const address = useMemo(() => parseSettingsAddress(settings), [settings]);
  const quietAddress = useRef<string>(undefined);
  const cancelArrivalRef = useRef<(() => void) | null>(null);
  const update = (next: string | undefined) => {
    setSettings(next);
    onSearchChange?.(next === undefined ? {} : { settings: next });
  };
  const openSettings: OpenSettings = (input, options) => {
    const next = serializeSettingsAddress(input ?? SETTINGS_PLACES.general);
    if (settings !== undefined && options?.quiet) {
      if (input === undefined) return;
      quietAddress.current = next;
      cancelArrivalRef.current?.();
      if (next !== settings) update(next);
      return;
    }
    quietAddress.current = undefined;
    if (input === undefined && settings !== undefined) return;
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
      quietAddress,
      cancelArrivalRef,
      openSettings,
      closeSettings: () => {
        quietAddress.current = undefined;
        update(undefined);
      },
      setActiveTab: (tab) => openSettings(tab),
    }}>
      {children}
    </SettingsDialogContext.Provider>
  );
}
