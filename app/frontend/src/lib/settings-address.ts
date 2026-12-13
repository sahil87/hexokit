import { PRESET_NONE } from "@/lib/agent-presets-editor";

export const SETTINGS_SEARCH_KEY = "settings";
export const AGENT_PRESET_SELECT_ID = "agent-preset-select";

export const SETTINGS_TABS = ["general", "appearance", "agents", "remote", "shortcuts", "all"] as const;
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
  remote: { tab: "remote" },
  remoteThisHost: { tab: "remote", section: "this-host" },
  remoteOtherHosts: { tab: "remote", section: "other-hosts" },
  shortcuts: { tab: "shortcuts" },
  all: { tab: "all" },
  instanceName: { tab: "general", section: "instance-name" },
  sshHost: { tab: "general", section: "ssh-host" },
  mcp: { tab: "general", section: "mcp" },
  autostart: { tab: "general", section: "autostart" },
  openaiMcp: { tab: "general", section: "openai-mcp" },
  notifications: { tab: "general", section: "notifications" },
  autoName: { tab: "general", section: "auto-name" },
  easterEggs: { tab: "general", section: "easter-eggs" },
  minimalUI: { tab: "appearance", section: "minimal-ui" },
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

function decodeSegment(value: string): string {
  try {
    return decodeURIComponent(value);
  } catch {
    return value;
  }
}

export function parseSettingsAddress(value: unknown): SettingsAddress {
  if (typeof value !== "string") return SETTINGS_PLACES.general;
  const [tab = "", section, item, ...extra] = value.split("/");
  if (!isSettingsTab(tab)) return SETTINGS_PLACES.general;
  if (!section || item === "" || extra.length > 0) return { tab };
  return { tab, section: decodeSegment(section), ...(item ? { item: decodeSegment(item) } : {}) };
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
