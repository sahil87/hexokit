import { restoreWindowFocus } from "@/lib/sidebar-events";
import { useState, useEffect, useLayoutEffect, useMemo, useRef, useSyncExternalStore } from "react";
import { useMatches } from "@tanstack/react-router";
import { useFocusTrap } from "@/hooks/use-focus-trap";
import { useSettingsAnchor } from "@/hooks/use-settings-anchor";
import { useOccludes } from "@/hooks/use-occludes";
import { count as overlayCount, subscribe as subscribeOverlayPresence } from "@/lib/overlay-presence";
import { Tip, TipGroup } from "@/components/tip";
import { HostColorControl } from "@/components/settings-host-color";
import { SettingsAppPrefs } from "@/components/settings-strip-prefs";
import { useViewerPrefs } from "@/lib/viewer-prefs-store";
import { DaemonAutostartRow } from "@/components/settings-autostart-row";
import {
  SettingsShortcutsPanel,
  type MacroPaletteTarget,
} from "@/components/settings-shortcuts-panel";
import { useSettingsDialog, type SettingsTab } from "@/contexts/settings-dialog-context";
import { registrySettingKey, SETTINGS_PLACES, SETTINGS_TABS, type SettingsAddress } from "@/lib/settings-address";
import { useGuiOffRequest } from "@/contexts/gui-off-context";
import { useInstanceAccent } from "@/contexts/instance-accent-context";
import { useInstanceName } from "@/contexts/instance-name-context";
import { useSessionContext } from "@/contexts/session-context";
import { usePaletteActions } from "@/contexts/palette-actions-context";
import { useIsMobile } from "@/hooks/use-is-mobile";
import { useChromeState, useChromeDispatch, TERMINAL_FONT_BOUNDS } from "@/contexts/chrome-context";
import { useTheme, useThemeActions } from "@/contexts/theme-context";
import { usePushSubscription } from "@/hooks/use-push-subscription";
import { NOTIFICATIONS_HELP_URL } from "@/components/global-chrome";
import { ThemePickerList } from "@/components/theme-picker-list";
import { getRiffPresets } from "@/api/client";
import { TELEMETRY_ENABLED_KEY } from "@/lib/palette/telemetry";
import {
  QUAKE_OPACITY_KEY,
  QUAKE_OPACITY_MAX,
  QUAKE_OPACITY_MIN,
  useQuakeOpacity,
} from "@/lib/quake-terminal";
import { isMacroActionId } from "@/lib/macros";
import { canUseShellPrefs, isShell } from "@/lib/shell";
import { useStripPrefs } from "@/hooks/use-strip-prefs";
import { SHELL_NOTIFICATIONS_KEY } from "@/lib/shell-notifications";
import { TERMINAL_FONT_STORAGE_KEY } from "@/lib/viewer-prefs-cache";
import { scopeAccentStyle, SettingsScopeProvider, SettingsScopeStrip, useSettingsScope } from "@/components/settings-scope-mark";
import { useSettingsRegistry, type SettingsRegistry } from "@/components/settings-registry-seam";
import { SettingsAllPanel, BoolToggle, CopyValueButton } from "@/components/settings-all-panel";
import { mcpEndpointUrl } from "@/lib/mcp-endpoint";
import { controlClass } from "@/components/control";
import { MENU_ROW_KBD_CLASS } from "@/components/controls";
import { useAppZoom } from "@/hooks/use-app-zoom";
import { useActionChords } from "@/hooks/use-action-chord";
import {
  useTextSettingDraft,
  textSettingInputClass,
  TextSettingError,
  SettingsTopic,
  PreferenceRow,
} from "@/components/text-setting-core";
import { SettingsAgentsPanel } from "@/components/settings-agents-panel";
import { SettingsRemotePanel } from "@/components/settings-remote-panel";
import { OpenAIMCPSettingsRows } from "@/components/settings-openai-mcp";

/**
 * A labeled text setting committed on Enter/blur (the window-rename
 * vocabulary: Enter/blur commit, Escape cancels the edit without closing the
 * dialog). `commit` receives the trimmed value ("" = clear) and may reject —
 * the rejection message renders inline and the input keeps the typed value.
 * The former below-input hint is the row's SUBLABEL now (6j1v).
 */
function TextSetting({
  id,
  label,
  value,
  placeholder,
  hint,
  meta,
  anchor,
  commit,
}: {
  id: string;
  label: string;
  value: string;
  placeholder: string;
  hint?: string;
  meta: string;
  anchor?: SettingsAddress;
  commit: (trimmed: string) => Promise<void>;
}) {
  const { draft, error, handleCommit, onChange, onKeyDown } = useTextSettingDraft(value, commit);

  return (
    <PreferenceRow label={label} sublabel={hint} meta={meta} scope="host" htmlFor={id} anchor={anchor}>
      <input
        id={id}
        type="text"
        value={draft}
        onChange={onChange}
        onBlur={handleCommit}
        onKeyDown={onKeyDown}
        placeholder={placeholder}
        className={textSettingInputClass}
      />
      <TextSettingError error={error} />
    </PreferenceRow>
  );
}

/** Theme surface: mode buttons + the shared searchable picker rendered inline
 *  (the same `ThemePickerList` core the top-bar modal uses), all driving the
 *  existing `setTheme()` wiring. Both preferred slots stay visible at once —
 *  the DARK group checks `themeDark`, the LIGHT group checks `themeLight`. */
function ThemePairControl() {
  const { preference, resolved, theme, themeDark, themeLight } = useTheme();
  const { setTheme } = useThemeActions();
  const mode = preference === "system" ? "system" : resolved;

  const modeButton = (m: "system" | "light" | "dark", label: string, onPick: () => void) => (
    <button
      type="button"
      onClick={onPick}
      aria-pressed={mode === m}
      className={controlClass({
        variant: "toggle",
        base: "px-2 py-1 border rounded text-xs transition-colors",
        pressed: mode === m,
      })}
    >
      {label}
    </button>
  );

  return (
    <PreferenceRow
      label="Theme"
      sublabel="Mode plus the theme each mode resolves to"
      meta="theme · theme_dark · theme_light"
      scope="host"
      anchor={SETTINGS_PLACES.theme}
    >
      <div className="flex gap-1.5 mb-2" role="group" aria-label="Theme mode">
        {modeButton("system", "System", () => setTheme("system"))}
        {modeButton("light", "Light", () => setTheme(themeLight))}
        {modeButton("dark", "Dark", () => setTheme(themeDark))}
      </div>
      <div className="max-w-[420px]">
        <ThemePickerList
          checkedIds={[themeDark, themeLight]}
          initialSelectedId={theme.id}
          onConfirm={(t) => setTheme(t.id)}
          // Eat the Escape only when it just reverted a preview or closed the
          // list — an idle Escape must still bubble to the dialog's focus
          // trap and close it.
          onEscape={(e, consumed) => {
            if (consumed) e.stopPropagation();
          }}
          cancelOnLeave
          collapsible
        />
      </div>
    </PreferenceRow>
  );
}

function QuakeOpacityControl({ appWide }: { appWide: boolean }) {
  const [opacity, setOpacity] = useQuakeOpacity();
  return (
    <PreferenceRow
      label="Quake terminal opacity"
      sublabel="Desktop quake terminal background; 100% turns off the blur"
      meta={appWide ? "viewer.quakeOpacity" : QUAKE_OPACITY_KEY}
      scope={appWide ? "app" : "local"}
      htmlFor="settings-quake-opacity"
      anchor={SETTINGS_PLACES.quake}
    >
      <div className="flex items-center gap-2">
        <input
          id="settings-quake-opacity"
          type="range"
          min={QUAKE_OPACITY_MIN}
          max={QUAKE_OPACITY_MAX}
          step={0.05}
          value={opacity}
          onChange={(e) => setOpacity(Number(e.target.value))}
          className="w-40 accent-accent-green"
        />
        <span className="text-xs text-text-primary min-w-[4ch] text-center" aria-live="polite">
          {Math.round(opacity * 100)}%
        </span>
      </div>
    </PreferenceRow>
  );
}

const ZOOM_STEP_BUTTON_CLASS =
  "min-w-[24px] min-h-[24px] coarse:min-w-[30px] coarse:min-h-[30px] border border-border rounded text-text-secondary hover:border-text-secondary hover:text-text-primary transition-colors flex items-center justify-center disabled:opacity-40 disabled:cursor-not-allowed disabled:hover:border-border disabled:hover:text-text-secondary";
const ZOOM_RESET_BUTTON_CLASS =
  "ml-2 px-2 py-1 border border-border rounded text-xs text-text-secondary hover:border-text-secondary hover:text-text-primary transition-colors";

/** `−` / value / `+` / Reset — the stepper both Zoom rows share. Button names
 *  are per-row because both rows render in the same dialog. */
function ZoomStepper({
  value,
  decrease,
  increase,
  reset,
}: {
  value: string;
  decrease: { label: string; tip: string; onClick: () => void; disabled?: boolean };
  increase: { label: string; tip: string; onClick: () => void; disabled?: boolean };
  reset: { label: string; onClick: () => void };
}) {
  return (
    <div className="flex items-center gap-1.5">
      <Tip label={decrease.tip}>
        <button
          type="button"
          onClick={decrease.onClick}
          disabled={decrease.disabled}
          aria-label={decrease.label}
          className={ZOOM_STEP_BUTTON_CLASS}
        >
          −
        </button>
      </Tip>
      <span className="text-xs text-text-primary min-w-[4ch] text-center tabular-nums" aria-live="polite">
        {value}
      </span>
      <Tip label={increase.tip}>
        <button
          type="button"
          onClick={increase.onClick}
          disabled={increase.disabled}
          aria-label={increase.label}
          className={ZOOM_STEP_BUTTON_CLASS}
        >
          +
        </button>
      </Tip>
      <button type="button" onClick={reset.onClick} aria-label={reset.label} className={ZOOM_RESET_BUTTON_CLASS}>
        Reset
      </button>
    </div>
  );
}

const TERMINAL_ZOOM_ACTIONS = ["terminal-font-increase", "terminal-font-decrease", "terminal-font-reset"] as const;

function withChords(text: string, chords: string): string {
  return chords ? `${text} · ${chords}` : text;
}

function TerminalFontControl({ appWide }: { appWide: boolean }) {
  const { terminalFontSize } = useChromeState();
  const { increaseTerminalFont, decreaseTerminalFont, resetTerminalFont } = useChromeDispatch();
  const chords = useActionChords(TERMINAL_ZOOM_ACTIONS).join(" ");
  return (
    <PreferenceRow
      label="Terminal text"
      sublabel={withChords("Terminals only", chords)}
      meta={appWide ? "viewer.terminalFontSize" : TERMINAL_FONT_STORAGE_KEY}
      scope={appWide ? "app" : "local"}
      anchor={SETTINGS_PLACES.terminalFont}
    >
      <ZoomStepper
        value={`${terminalFontSize}px`}
        decrease={{
          label: "Decrease terminal font",
          tip: "Smaller terminal text",
          onClick: decreaseTerminalFont,
          disabled: terminalFontSize <= TERMINAL_FONT_BOUNDS.min,
        }}
        increase={{
          label: "Increase terminal font",
          tip: "Bigger terminal text",
          onClick: increaseTerminalFont,
          disabled: terminalFontSize >= TERMINAL_FONT_BOUNDS.max,
        }}
        reset={{ label: "Reset terminal font", onClick: resetTerminalFont }}
      />
    </PreferenceRow>
  );
}

const APP_ZOOM_READ_ONLY_HINT = { browser: "Your browser controls this", "old-app": "Use the View menu" } as const;

/** App zoom: a live stepper in a desktop app with `view.change`; otherwise a
 *  read-only row naming the native chords (a page cannot set the browser's
 *  zoom, and an older shell lacks the bridge method). */
function AppZoomControl() {
  const zoom = useAppZoom();
  if (zoom.mode !== "live") {
    return (
      <PreferenceRow label="App zoom" sublabel={APP_ZOOM_READ_ONLY_HINT[zoom.mode]}>
        <div className="flex items-center gap-1.5 pt-1">
          {[zoom.chords.in, zoom.chords.out, zoom.chords.reset].map((chord) => (
            <kbd key={chord} className={MENU_ROW_KBD_CLASS}>
              {chord}
            </kbd>
          ))}
        </div>
      </PreferenceRow>
    );
  }
  const { chords } = zoom;
  return (
    <PreferenceRow
      label="App zoom"
      sublabel={`Everything, terminals included · ${chords.in} ${chords.out} ${chords.reset}`}
      meta="view.zoomLevel"
      scope="app"
    >
      <ZoomStepper
        value={zoom.percent ?? "…"}
        decrease={{ label: "Zoom out", tip: "Zoom out", onClick: () => zoom.step("out"), disabled: zoom.atMin }}
        increase={{ label: "Zoom in", tip: "Zoom in", onClick: () => zoom.step("in"), disabled: zoom.atMax }}
        reset={{ label: "Reset app zoom", onClick: () => zoom.step("reset") }}
      />
    </PreferenceRow>
  );
}

/**
 * Notifications row (260724-6j1v — moved here from the retired top-bar bell).
 * Maps 1:1 from the bell popover's `usePushSubscription` model: subscription
 * status line, Enable action, subscribed-gated test send, the denied re-allow
 * note, and the setup-guide link. Unlike the bell (which rendered NOTHING
 * where push can't work), a settings pane explains absence: the unsupported
 * state keeps the row with a "Not supported in this browser" note.
 */
function NotificationsControl() {
  const { state, enable, sendTest, appWide } = usePushSubscription();
  const { surface, hostName } = useSettingsScope();
  const shell = surface === "shell";
  const localSublabel = shell ? `OS notifications for ${hostName}` : `Web Push to this browser for ${hostName}`;
  const localMeta = shell ? SHELL_NOTIFICATIONS_KEY : "Web Push subscription";
  const subscribed = state === "subscribed";
  const denied = state === "denied";

  const actionBtn =
    "px-2 py-1 border border-border rounded text-xs text-text-secondary hover:border-text-secondary hover:text-text-primary transition-colors disabled:opacity-40 disabled:cursor-not-allowed disabled:hover:border-border disabled:hover:text-text-secondary";

  return (
    <PreferenceRow
      label="Notifications"
      sublabel={appWide ? "OS notifications from this app" : localSublabel}
      meta={appWide ? "viewer.shellNotifications" : localMeta}
      scope={appWide ? "app" : "local"}
      anchor={SETTINGS_PLACES.notifications}
    >
      {state === "unsupported" && !shell ? (
        // Push needs a secure context + service-worker support. The bell chip
        // hid itself here; a settings pane explains the absence instead.
        <p className="text-xs text-text-secondary pt-1">Not supported in this browser</p>
      ) : (
        <div className="flex flex-col gap-2">
          <span className="flex items-center gap-2 text-xs text-text-primary" role="status">
            <span
              aria-hidden="true"
              className={`inline-block w-1.5 h-1.5 rounded-full ${
                subscribed ? "bg-accent-green" : "bg-text-secondary"
              }`}
            />
            {subscribed
              ? shell
                ? "Enabled on this device"
                : "Subscribed on this device"
              : denied && !shell
                ? "Blocked in browser settings"
                : shell
                  ? "Not enabled"
                  : "Not subscribed"}
          </span>
          <div className="flex items-center gap-1.5 flex-wrap">
            {!subscribed && (
              <button type="button" onClick={() => void enable()} className={actionBtn}>
                Enable notifications
              </button>
            )}
            <Tip label={subscribed ? "Send a local test notification" : "Enable notifications first"}>
              <button
                type="button"
                onClick={() => void sendTest()}
                disabled={!subscribed}
                className={actionBtn}
              >
                Send test notification
              </button>
            </Tip>
          </div>
          {denied && !shell && (
            <p className="text-[10px] text-text-secondary">
              Re-allow notifications for this site in your browser/OS settings.
            </p>
          )}
          {!shell && (
            <a
              href={NOTIFICATIONS_HELP_URL}
              target="_blank"
              rel="noopener noreferrer"
              className="text-[10px] text-accent hover:underline w-fit"
            >
              Setup &amp; troubleshooting guide ↗
            </a>
          )}
        </div>
      )}
    </PreferenceRow>
  );
}

const SETTINGS_TAB_LABELS: Record<SettingsTab, string> = {
  general: "General",
  appearance: "Appearance",
  agents: "Agents",
  remote: "Remote",
  shortcuts: "Shortcuts",
  all: "All settings",
};

/** The tab rail (260818-bncw) — ONE `role="tablist"` markup: a vertical left
 *  rail at ≥480px, a horizontal scrollable strip under the dialog title below
 *  (the same `min-[480px]:` single-breakpoint idiom the preference rows use).
 *  Roving tabindex: the active tab is the list's one Tab stop; arrow keys
 *  (both axes, both layouts) move focus and activate on focus. */
function SettingsTabList({
  activeTab,
  onSelect,
}: {
  activeTab: SettingsTab;
  onSelect: (tab: SettingsTab) => void;
}) {
  const tabRefs = useRef<Partial<Record<SettingsTab, HTMLButtonElement | null>>>({});

  const onKeyDown = (e: React.KeyboardEvent<HTMLDivElement>) => {
    const delta =
      e.key === "ArrowDown" || e.key === "ArrowRight"
        ? 1
        : e.key === "ArrowUp" || e.key === "ArrowLeft"
          ? -1
          : 0;
    if (delta === 0) return;
    e.preventDefault();
    const idx = SETTINGS_TABS.findIndex((tab) => tab === activeTab);
    const next = SETTINGS_TABS[(idx + delta + SETTINGS_TABS.length) % SETTINGS_TABS.length];
    onSelect(next);
    tabRefs.current[next]?.focus();
  };

  return (
    <div
      role="tablist"
      aria-label="Settings sections"
      onKeyDown={onKeyDown}
      className="flex gap-1 overflow-x-auto border-b border-border pb-2 min-[480px]:flex-col min-[480px]:w-[200px] min-[480px]:shrink-0 min-[480px]:overflow-visible min-[480px]:border-b-0 min-[480px]:border-r min-[480px]:pb-0 min-[480px]:pr-3"
    >
      {SETTINGS_TABS.map((tab) => {
        const active = tab === activeTab;
        return (
          <button
            key={tab}
            ref={(el) => {
              tabRefs.current[tab] = el;
            }}
            type="button"
            role="tab"
            id={`settings-tab-${tab}`}
            aria-selected={active}
            aria-controls={`settings-panel-${tab}`}
            tabIndex={active ? 0 : -1}
            onClick={() => onSelect(tab)}
            className={`text-left whitespace-nowrap text-xs px-2.5 py-1.5 rounded transition-colors ${
              active
                ? "bg-accent-green/15 text-text-primary"
                : "text-text-secondary hover:text-text-primary hover:bg-bg-inset/70"
            }`}
          >
            {SETTINGS_TAB_LABELS[tab]}
          </button>
        );
      })}
    </div>
  );
}

export function SettingsDialog() {
  const { isOpen, closeSettings } = useSettingsDialog();
  if (!isOpen) return null;
  return <SettingsDialogBody onClose={closeSettings} />;
}

/** The dialog body — mounted only while open, so per-open fetches (the
 *  registry list behind every settings row, the Shortcuts tab's riff presets)
 *  run on mount without any reopen-staleness bookkeeping. */
function SettingsDialogBody({ onClose }: { onClose: () => void }) {
  const { activeTab, address, arrival, quietAddress, cancelArrivalRef, setActiveTab } = useSettingsDialog();
  const { hostname, instanceName, displayName } = useInstanceName();
  const { stripeHex } = useInstanceAccent();
  const { confirmed } = useViewerPrefs();
  const shell = isShell();
  const appAvailable = shell && (canUseShellPrefs() || confirmed !== null);
  const overlayRef = useRef<HTMLDivElement>(null);
  const restoreFocusRef = useRef<HTMLElement | null>(null);
  const higherModalOpen = useSyncExternalStore(
    subscribeOverlayPresence,
    () => overlayCount("modal") > 1,
    () => false,
  );

  useOccludes("modal", true);
  useFocusTrap(overlayRef, !higherModalOpen, onClose);
  useSettingsAnchor(address, overlayRef, arrival, quietAddress, cancelArrivalRef);

  useLayoutEffect(() => {
    const active = document.activeElement;
    // Effect replay can leave focus in Settings before this setup runs again.
    if (active instanceof HTMLElement && !overlayRef.current?.contains(active)) {
      restoreFocusRef.current = active;
    }
    return () => {
      const origin = restoreFocusRef.current;
      if (origin?.isConnected && origin !== document.body) {
        origin.focus();
        if (document.activeElement === origin) return;
      }
      // The route may re-register its focus restorer during the closing commit.
      requestAnimationFrame(() => {
        if (document.activeElement === document.body) restoreWindowFocus();
      });
    };
  }, []);

  // The ONE registry seam: every settings row in every tab (curated and
  // All-settings table alike) reads/writes through it, so two presentations
  // of the same key cannot disagree within an open dialog. The GUI off-confirm
  // request reaches the AppLayout-owned dialog through its context.
  const registry = useSettingsRegistry({ requestGuiOff: useGuiOffRequest()?.request });

  return (
    <SettingsScopeProvider
      surface={shell ? "shell" : "browser"}
      hostName={displayName || window.location.hostname || "this host"}
      appAvailable={appAvailable}
    >
      <div
        ref={overlayRef}
        role="dialog"
        aria-modal="true"
        aria-labelledby="settings-title"
        style={scopeAccentStyle(stripeHex)}
        className="rk-settings-overlay absolute inset-0 z-30 flex flex-col bg-bg-primary text-[11px]"
      >
        <div className="flex shrink-0 items-center border-b border-border px-3 py-2.5">
          <h2 id="settings-title" className="text-xs font-medium">Settings</h2>
          <button
            type="button"
            aria-label="Close settings"
            onClick={onClose}
            className={`ml-auto ${controlClass({ variant: "icon" })}`}
          >
            ✕
          </button>
        </div>
        <SettingsScopeStrip />
        <TipGroup>
          <div className="flex flex-1 min-h-0 flex-col gap-3 p-3 min-[480px]:flex-row">
            <SettingsTabList activeTab={activeTab} onSelect={setActiveTab} />
            {/* One stable tabpanel per tab so every tab's `aria-controls` target
                exists; inactive panels are `hidden`, content stays mount-gated. */}
            {SETTINGS_TABS.map((tab) => {
              const active = tab === activeTab;
              return (
                <div
                  key={tab}
                  role="tabpanel"
                  id={`settings-panel-${tab}`}
                  aria-labelledby={`settings-tab-${tab}`}
                  hidden={!active}
                  className="flex-1 min-w-0 min-h-0 overflow-y-auto"
                >
                  <div className={tab === "general" || tab === "appearance" || tab === "remote" ? "max-w-3xl" : undefined}>
                    {active && tab === "general" && (
                      <GeneralPanel
                        hostname={hostname}
                        instanceName={instanceName}
                        registry={registry}
                      />
                    )}
                    {active && tab === "appearance" && <AppearancePanel />}
                    {active && tab === "agents" && <AgentsTabPanel />}
                    {active && tab === "remote" && <SettingsRemotePanel registry={registry} />}
                    {active && tab === "all" && <SettingsAllPanel registry={registry} initialQuery={registrySettingKey(address)} />}
                    {active && tab === "shortcuts" && <ShortcutsTabPanel />}
                  </div>
                </div>
              );
            })}
          </div>
        </TipGroup>
      </div>
    </SettingsScopeProvider>
  );
}

/** Read-only: the MCP streamable-HTTP endpoint as this browser reaches the
 *  daemon (display-only — no registry key behind it). */
function McpEndpointRow() {
  const url = mcpEndpointUrl();
  return (
    <PreferenceRow
      label="MCP endpoint"
      sublabel="For MCP clients on your tailnet (Claude Code). Claude Desktop uses ssh <host> xk mcp instead."
      anchor={SETTINGS_PLACES.mcp}
    >
      <div className="flex items-start gap-2 min-[480px]:pt-0.5">
        <code data-testid="settings-mcp-endpoint" className="min-w-0 break-all text-xs text-text-primary pt-1">
          {url}
        </code>
        <CopyValueButton value={url} label="Copy MCP endpoint" />
      </div>
    </PreferenceRow>
  );
}

function GeneralPanel({
  hostname,
  instanceName,
  registry,
}: {
  hostname: string;
  instanceName: string | null;
  registry: SettingsRegistry;
}) {
  const sshHostValue = registry.settingValue("ssh_host");
  const sshHost = typeof sshHostValue === "string" ? sshHostValue : "";
  const autoNameEntry = registry.entries.find((e) => e.key === "auto_name");
  const easterEggsEntry = registry.entries.find((e) => e.key === "easter_eggs");
  const telemetryEntry = registry.entries.find((e) => e.key === TELEMETRY_ENABLED_KEY);
  const whatsNewEntry = registry.entries.find((e) => e.key === "announcements.whats_new");
  return (
    <div className="space-y-4">
      <SettingsTopic label="Identity">
        <TextSetting
          id="settings-instance-name"
          label="Instance name"
          meta="instance_name"
          value={instanceName ?? ""}
          placeholder={hostname || "hostname"}
          hint="Display name for this instance; empty uses the hostname"
          anchor={SETTINGS_PLACES.instanceName}
          commit={(trimmed) => registry.commitSetting("instance_name", trimmed === "" ? null : trimmed)}
        />
        <TextSetting
          id="settings-ssh-host"
          label="SSH host"
          meta="ssh_host"
          value={sshHost}
          placeholder="alias or user@host"
          hint="Used verbatim in editor deeplinks; empty derives user@hostname"
          anchor={SETTINGS_PLACES.sshHost}
          commit={(trimmed) => registry.commitSetting("ssh_host", trimmed === "" ? null : trimmed)}
        />
      </SettingsTopic>
      <SettingsTopic label="Connections">
        <McpEndpointRow />
        <OpenAIMCPSettingsRows registry={registry} />
      </SettingsTopic>
      <DaemonAutostartRow />
      <SettingsTopic label="Behaviour">
        <PreferenceRow
          label="Auto-name tabs"
          sublabel={autoNameEntry?.description}
          meta="auto_name"
          scope="host"
          htmlFor="settings-auto-name"
          anchor={SETTINGS_PLACES.autoName}
        >
          <BoolToggle
            id="settings-auto-name"
            label="Auto-name tabs"
            on={registry.settingValue("auto_name") === true}
            commit={(on) => registry.commitSetting("auto_name", on)}
          />
        </PreferenceRow>
        <PreferenceRow
          label="Easter eggs"
          sublabel={easterEggsEntry?.description}
          meta="easter_eggs"
          scope="host"
          htmlFor="settings-easter-eggs"
          anchor={SETTINGS_PLACES.easterEggs}
        >
          <BoolToggle
            id="settings-easter-eggs"
            label="Easter eggs"
            on={registry.settingValue("easter_eggs") !== false}
            commit={(on) => registry.commitSetting("easter_eggs", on)}
          />
        </PreferenceRow>
        {telemetryEntry && typeof telemetryEntry.value === "boolean" && (
          <PreferenceRow
            label="Anonymous usage telemetry"
            sublabel={telemetryEntry.description}
            meta={TELEMETRY_ENABLED_KEY}
            scope="host"
            htmlFor="settings-telemetry"
          >
            <BoolToggle
              id="settings-telemetry"
              label="Anonymous usage telemetry"
              on={telemetryEntry.value}
              commit={(on) => registry.commitSetting(TELEMETRY_ENABLED_KEY, on)}
            />
          </PreferenceRow>
        )}
        {whatsNewEntry && (
          <PreferenceRow
            label={whatsNewEntry.description}
            meta="announcements.whats_new"
            scope="host"
            htmlFor="settings-whats-new"
          >
            <BoolToggle
              id="settings-whats-new"
              label={whatsNewEntry.description}
              on={whatsNewEntry.value !== false}
              commit={(on) => registry.commitSetting(whatsNewEntry.key, on)}
            />
          </PreferenceRow>
        )}
      </SettingsTopic>
      <SettingsTopic label="Notifications">
        <NotificationsControl />
      </SettingsTopic>
    </div>
  );
}

function AppearancePanel() {
  const isMobile = useIsMobile();
  const { minimalUI } = useChromeState();
  const { setMinimalUI } = useChromeDispatch();
  const { confirmed, sharesNotificationsAndOpacity } = useViewerPrefs();
  const { surface } = useSettingsScope();
  const stripPrefs = useStripPrefs();
  return (
    <div className="space-y-4">
      {!isMobile && (
        <SettingsTopic label="Layout">
          <PreferenceRow
            label="Minimal UI"
            sublabel="Less clutter. More room for your terminal."
            scope="local"
            htmlFor="settings-minimal-ui"
            anchor={SETTINGS_PLACES.minimalUI}
          >
            <BoolToggle
              id="settings-minimal-ui"
              label="Minimal UI"
              on={minimalUI}
              commit={async (on) => setMinimalUI(on)}
            />
          </PreferenceRow>
        </SettingsTopic>
      )}
      <SettingsTopic label="Theme and colour">
        <ThemePairControl />
        <HostColorControl />
      </SettingsTopic>
      {surface === "shell" && stripPrefs.canSet && (
        <SettingsTopic label="Titlebar">
          <SettingsAppPrefs prefs={stripPrefs} />
        </SettingsTopic>
      )}
      <SettingsTopic label="Zoom" anchor={SETTINGS_PLACES.zoom}>
        <TerminalFontControl appWide={confirmed !== null} />
        <AppZoomControl />
      </SettingsTopic>
      <SettingsTopic label="Terminal">
        <QuakeOpacityControl appWide={sharesNotificationsAndOpacity} />
      </SettingsTopic>
    </div>
  );
}

/** The Agents tab, fed the streamed servers and sessions its preset usage notes
 *  read. */
function AgentsTabPanel() {
  const { servers, sessionsByServer } = useSessionContext();
  const { address, openSettings } = useSettingsDialog();
  return <SettingsAgentsPanel servers={servers} sessionsByServer={sessionsByServer} address={address} onOpenAddress={openSettings} />;
}

/** The Shortcuts tab — the retired shortcuts-overlay's body plus the per-open
 *  data plumbing the old layout mount owned (260811-239r's
 *  `LayoutShortcutsOverlay`): the macro add-flow's palette-target candidates
 *  (every merged palette action except the macro entries themselves) and the
 *  best-effort riff-preset fetch. Both stay gated on a route with a server +
 *  session (the same deepest-first route-param walk + SSE snapshot), and the
 *  fetch runs only while the Shortcuts tab is the visible panel (this
 *  component mounts only then) — a board/host route keeps the CUSTOM rows
 *  read/rebind/delete-only, exactly as before. */
function ShortcutsTabPanel() {
  const ctx = useSessionContext();
  const matches = useMatches();
  const allActions = usePaletteActions();

  let serverParam: string | undefined;
  let windowParam: string | undefined;
  for (let i = matches.length - 1; i >= 0; i--) {
    const p = (matches[i]?.params ?? {}) as { server?: string; window?: string };
    if (serverParam === undefined && typeof p.server === "string") serverParam = p.server;
    if (windowParam === undefined && typeof p.window === "string") windowParam = p.window;
  }
  const server = ctx.currentServer ?? serverParam ?? "";
  // The session of the URL's window, derived from the streamed sessions.
  const sessionName = useMemo(() => {
    if (!windowParam || !server) return undefined;
    return (ctx.sessionsByServer.get(server) ?? []).find((s) =>
      s.windows.some((w) => w.windowId === windowParam),
    )?.name;
  }, [ctx.sessionsByServer, server, windowParam]);

  const macroPaletteTargets = useMemo<MacroPaletteTarget[] | undefined>(
    () =>
      server
        ? allActions
            .filter((a) => !isMacroActionId(a.id))
            .map((a) => ({ id: a.id, label: a.label }))
        : undefined,
    [server, allActions],
  );

  // Best-effort riff-preset names for the CUSTOM section (add-flow targets +
  // missing-preset badges); GET /api/riff/presets derives the repo from the
  // session's active pane — the same preflight seam the spawn dialog uses.
  // null = unknown: no badges, palette targets only. Mount-gated: the effect
  // runs only while the Shortcuts tab is visible, cancel-flagged on
  // unmount/server change.
  const [riffPresetNames, setRiffPresetNames] = useState<string[] | null>(null);
  useEffect(() => {
    if (!sessionName) {
      setRiffPresetNames(null);
      return;
    }
    let cancelled = false;
    getRiffPresets(server, sessionName)
      .then((data) => {
        if (!cancelled) setRiffPresetNames(data.riffPresets.map((p) => p.name));
      })
      .catch(() => {
        if (!cancelled) setRiffPresetNames(null);
      });
    return () => {
      cancelled = true;
    };
  }, [server, sessionName]);

  return (
    <SettingsShortcutsPanel
      paletteTargets={macroPaletteTargets}
      riffPresetNames={riffPresetNames}
    />
  );
}
