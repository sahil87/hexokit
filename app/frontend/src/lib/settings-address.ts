export const SETTINGS_SEARCH_KEY = "settings";
export const AGENT_PRESET_SELECT_ID = "agent-preset-select";

export const SETTINGS_TABS = ["general", "appearance", "agents", "shortcuts", "all"] as const;
export type SettingsTab = (typeof SETTINGS_TABS)[number];

export type SettingsAddress = {
  tab: SettingsTab;
  section?: string;
  item?: string;
};

export type SettingsAddressInput = SettingsTab | SettingsAddress;

export function isSettingsTab(value: string): value is SettingsTab {
  return (SETTINGS_TABS as readonly string[]).includes(value);
}

function decodeSegment(value: string): string {
  try {
    return decodeURIComponent(value);
  } catch {
    return value;
  }
}

export function parseSettingsAddress(value: unknown): SettingsAddress {
  if (typeof value !== "string") return { tab: "general" };
  const [rawTab = "", rawSection, rawItem] = value.split("/");
  const tab = isSettingsTab(rawTab) ? rawTab : "general";
  const section = rawSection ? decodeSegment(rawSection) : undefined;
  const item = rawItem ? decodeSegment(rawItem) : undefined;
  return {
    tab,
    ...(section ? { section } : {}),
    ...(item ? { item } : {}),
  };
}

export function serializeSettingsAddress(input: SettingsAddressInput): string {
  const address = typeof input === "string" ? { tab: input } : input;
  return [
    address.tab,
    ...(address.section ? [encodeURIComponent(address.section)] : []),
    ...(address.item ? [encodeURIComponent(address.item)] : []),
  ].join("/");
}

export function settingsAnchorPath(address: SettingsAddress): string | undefined {
  if (!address.section) return undefined;
  return address.item ? `${address.section}/${address.item}` : address.section;
}

export function validateAppLayoutSearch(search: Record<string, unknown>): { settings?: string } {
  return typeof search[SETTINGS_SEARCH_KEY] === "string"
    ? { [SETTINGS_SEARCH_KEY]: search[SETTINGS_SEARCH_KEY] }
    : {};
}
