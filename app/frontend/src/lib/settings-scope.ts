export const SETTING_SCOPES = ["host", "app", "local"] as const;
export type SettingScope = (typeof SETTING_SCOPES)[number];
export type SettingsSurface = "shell" | "browser";

export type ScopeContext = { surface: SettingsSurface; hostName: string };

type ScopeInfo = {
  name: string;
  role?: string;
  hint: string;
  accessibleName: string;
};

export function parseSettingScope(value: unknown): SettingScope | undefined {
  return SETTING_SCOPES.find((scope) => scope === value);
}

export function scopeInfo(scope: SettingScope, { surface, hostName }: ScopeContext): ScopeInfo {
  switch (scope) {
    case "host":
      return {
        name: hostName,
        role: "this host",
        hint: `saved on ${hostName} · same on every device that opens it`,
        accessibleName: `Stored on ${hostName} (this host)`,
      };
    case "app":
      return {
        name: "HexoKit Desktop",
        role: "this app",
        hint: "saved on this computer · same on every host",
        accessibleName: "Stored in HexoKit Desktop (this app)",
      };
    case "local":
      return surface === "shell"
        ? {
            name: "Only here",
            hint: `saved for ${hostName} inside this app · not shared`,
            accessibleName: `Stored only here, for ${hostName} in this app`,
          }
        : {
            name: "This browser",
            hint: `saved in this browser for ${hostName} · not shared`,
            accessibleName: `Stored in this browser, for ${hostName}`,
          };
  }
}
