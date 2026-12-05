import { createContext, useContext, useId, useState, type CSSProperties, type ComponentProps } from "react";
import { parseSettingScope, scopeInfo, type ScopeContext, type SettingScope } from "@/lib/settings-scope";
import "./settings-scope.css";

type SettingsScopeState = ScopeContext & {
  appAvailable: boolean;
  spotlight: SettingScope | undefined;
  toggleSpotlight: (scope: SettingScope) => void;
};

const SettingsScopeContext = createContext<SettingsScopeState>({
  surface: "browser",
  hostName: "this host",
  appAvailable: false,
  spotlight: undefined,
  toggleSpotlight: () => {},
});

export function SettingsScopeProvider({
  surface, hostName, appAvailable, children,
}: ScopeContext & { appAvailable: boolean; children: React.ReactNode }) {
  const [spotlight, setSpotlight] = useState<SettingScope>();
  return (
    <SettingsScopeContext.Provider value={{
      surface,
      hostName,
      appAvailable,
      spotlight,
      toggleSpotlight: (scope) => setSpotlight((current) => current === scope ? undefined : scope),
    }}>
      {children}
    </SettingsScopeContext.Provider>
  );
}

export function useSettingsScope() {
  return useContext(SettingsScopeContext);
}

export function scopeAccentStyle(stripeHex: string | null) {
  const style: CSSProperties & { "--settings-host-color"?: string } = {};
  if (stripeHex !== null) style["--settings-host-color"] = stripeHex;
  return style;
}

export function ScopeMark({ scope }: { scope: SettingScope }) {
  const context = useSettingsScope();
  return (
    <span className="settings-scope-mark" data-scope-mark={scope} role="img"
      aria-label={scopeInfo(scope, context).accessibleName} />
  );
}

export function ScopeRow({ scope, className, children, ...props }: ComponentProps<"div"> & { scope?: SettingScope }) {
  const { spotlight } = useSettingsScope();
  const dimmed = spotlight !== undefined && spotlight !== scope;
  return (
    <div {...props} className={["settings-scope-row", className].filter(Boolean).join(" ")}
      data-setting-scope={scope} data-scope-dimmed={dimmed || undefined}>
      {scope && <ScopeMark scope={scope} />}
      {children}
    </div>
  );
}

export function SettingsScopeStrip() {
  const context = useSettingsScope();
  const id = useId();
  const scopes: readonly SettingScope[] = context.appAvailable ? ["app", "host", "local"] : ["host", "local"];
  return (
    <div className="settings-scope-strip" role="group" aria-label="Where settings are stored">
      {scopes.map((scope) => {
        const { name, role, hint } = scopeInfo(scope, context);
        const label = role ? `${name} · ${role}` : name;
        const hintId = `${id}-${scope}-hint`;
        return (
          <button key={scope} type="button" value={scope} className="settings-scope-cell"
            aria-pressed={context.spotlight === scope} aria-label={label} aria-describedby={hintId}
            onClick={(event) => {
              const selected = parseSettingScope(event.currentTarget.value);
              if (selected) context.toggleSpotlight(selected);
            }}>
            <span className="settings-scope-cell-head">
              <ScopeMark scope={scope} />
              <span className="settings-scope-cell-label">
                <span className="settings-scope-cell-name">{name}</span>
                {role && <span className="settings-scope-cell-role"> · {role}</span>}
              </span>
            </span>
            <span id={hintId} className="settings-scope-cell-hint">{hint}</span>
          </button>
        );
      })}
    </div>
  );
}
