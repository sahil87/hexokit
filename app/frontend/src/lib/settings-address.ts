import { PRESET_NONE } from "@/lib/agent-presets-editor";

export const SETTINGS_SEARCH_KEY = "settings";
export const AGENT_PRESET_SELECT_ID = "agent-preset-select";

export const SETTINGS_TABS = ["general", "appearance", "agents", "hosts", "shortcuts", "all"] as const;
export type SettingsTab = (typeof SETTINGS_TABS)[number];

export type SettingsAddress = {
  readonly tab: SettingsTab;
  readonly section?: string;
  readonly item?: string;
};

export type SettingsAddressInput = SettingsTab | SettingsAddress;

const PRESETS_SECTION = "presets";
const NAMED_PRESET_SECTION = "preset";

export const SETTINGS_PLACES = {
  general: { tab: "general" },
  appearance: { tab: "appearance" },
  agents: { tab: "agents" },
  hosts: { tab: "hosts" },
  hostsList: { tab: "hosts", section: "list" },
  addHost: { tab: "hosts", section: "list", item: "add" },
  hostsThisHost: { tab: "hosts", section: "this-host" },
  mcp: { tab: "hosts", section: "mcp" },
  openaiMcp: { tab: "hosts", section: "openai-mcp" },
  shortcuts: { tab: "shortcuts" },
  all: { tab: "all" },
  sshHost: { tab: "hosts", section: "ssh-host" },
  autostart: { tab: "general", section: "autostart" },
  autorestore: { tab: "general", section: "autorestore" },
  notifications: { tab: "general", section: "notifications" },
  autoName: { tab: "general", section: "auto-name" },
  prWatch: { tab: "general", section: "pr-watch" },
  easterEggs: { tab: "general", section: "easter-eggs" },
  theme: { tab: "appearance", section: "theme" },
  hostColor: { tab: "appearance", section: "host-color" },
  strip: { tab: "appearance", section: "strip" },
  zoom: { tab: "appearance", section: "zoom" },
  terminalFont: { tab: "appearance", section: "terminal-font" },
  quake: { tab: "appearance", section: "quake" },
  agentDefault: { tab: "agents", section: "default" },
  agentPresets: { tab: "agents", section: PRESETS_SECTION },
  newAgentPreset: { tab: "agents", section: PRESETS_SECTION, item: "new" },
  agentDispatch: { tab: "agents", section: "dispatch" },
  gui: { tab: "all", section: "gui.enabled" },
} as const satisfies Record<string, SettingsAddress>;

/** The reserved opt-out (`none`) is not a preset, so it addresses the list. */
export function agentPresetAddress(name: string | null | undefined): SettingsAddress {
  return name && name !== PRESET_NONE
    ? { tab: "agents", section: NAMED_PRESET_SECTION, item: name }
    : SETTINGS_PLACES.agentPresets;
}

export function agentPresetName(address: SettingsAddress | undefined): string | undefined {
  return address?.tab === "agents" && address.section === NAMED_PRESET_SECTION ? address.item : undefined;
}

export function shortcutAddress(actionId: string): SettingsAddress {
  return { tab: "shortcuts", section: actionId };
}

export function registrySettingAddress(key: string): SettingsAddress {
  return { tab: "all", section: key };
}

export function registrySettingKey(address: SettingsAddress): string | undefined {
  return address.tab === "all" && address.item === undefined ? address.section : undefined;
}

export function isSettingsTab(value: string): value is SettingsTab {
  return SETTINGS_TABS.some((tab) => tab === value);
}

/** Resolve a tab string, normalizing legacy `"remote"` to `"hosts"`. */
export function parseSettingsTab(value: string): SettingsTab | null {
  if (isSettingsTab(value)) return value;
  if (value === "remote") return "hosts";
  return null;
}

function decodeSegment(value: string): string {
  try {
    return decodeURIComponent(value);
  } catch {
    return value;
  }
}

export function parseSettingsAddress(value: unknown): SettingsAddress {
  if (typeof value !== "string") return SETTINGS_PLACES.general;
  const [rawTab = "", rawSection, rawItem, ...extra] = value.split("/");
  const tab = parseSettingsTab(rawTab);
  if (!tab) return SETTINGS_PLACES.general;
  if (!rawSection || rawItem === "" || extra.length > 0) return { tab };
  const section = decodeSegment(rawSection);
  const item = rawItem ? decodeSegment(rawItem) : undefined;
  if (rawTab === "remote") {
    const mappedSection = section === "other-hosts" ? "list" : section;
    return { tab: "hosts", section: mappedSection, ...(item ? { item } : {}) };
  }
  if (tab === "general" && item === undefined) {
    if (section === "ssh-host") return SETTINGS_PLACES.sshHost;
    if (section === "instance-name") return SETTINGS_PLACES.hostsList;
  }
  return { tab, section, ...(item ? { item } : {}) };
}

export function serializeSettingsAddress(input: SettingsAddressInput): string {
  if (typeof input === "string") return input;
  const anchor = settingsAnchorPath(input);
  return anchor ? `${input.tab}/${anchor}` : input.tab;
}

export function settingsAnchorPath(address: SettingsAddress): string | undefined {
  if (!address.section) return undefined;
  const section = encodeURIComponent(address.section);
  return address.item ? `${section}/${encodeURIComponent(address.item)}` : section;
}

export function validateAppLayoutSearch(search: Record<string, unknown>): { settings?: string } {
  if (!(SETTINGS_SEARCH_KEY in search)) return {};
  const value = search[SETTINGS_SEARCH_KEY];
  return { [SETTINGS_SEARCH_KEY]: typeof value === "string" ? value : SETTINGS_PLACES.general.tab };
}
