import { ScopeRow, useSettingsScope } from "@/components/settings-scope-mark";
import { scopeInfo, type ScopeContext, type SettingScope } from "@/lib/settings-scope";
import { useChromeState } from "@/contexts/chrome-context";
import { useViewerPrefs } from "@/lib/viewer-prefs-store";
import { useShellZoomLevel } from "@/hooks/use-shell-zoom-level";
import { AppZoomPreference, APP_ZOOM_PREF_KEY, formatAppZoom } from "@/components/zoom-controls";
import { canChangeShellZoom } from "@/lib/shell";
import { SIDEBAR_OPEN_STORAGE_KEY, SIDEBAR_WIDTH_STORAGE_KEY } from "@/lib/viewer-prefs-cache";
import { registrySettingAddress, settingsAnchorPath } from "@/lib/settings-address";
import { useEffect, useMemo, useRef, useState } from "react";
import type { SettingsEntry } from "@/api/client";
import { SwatchPopover } from "@/components/swatch-popover";
import {
  INPUT_FOCUS,
  SWITCH_KNOB_OFF,
  SWITCH_KNOB_ON,
  SWITCH_TRACK_OFF,
  SWITCH_TRACK_ON,
} from "@/components/controls";
import { Tip } from "@/components/tip";
import { copyToClipboard } from "@/lib/clipboard";
import { THEMES, getThemeById } from "@/themes";
import {
  useTextSettingDraft,
  textSettingInputClass,
  TextSettingError,
  ScopeHeading,
  PreferenceRow,
} from "@/components/text-setting-core";
import type { SettingsRegistry } from "@/components/settings-registry-seam";
import { GuiWMPicker } from "@/components/gui-wm-picker";

/**
 * The All-settings tab — the registry-driven everything-table: rows generated
 * from GET /api/settings in registry order (only `ui: true` entries), grouped
 * under title-cased category headers on ScopeHeading's underlined rule, with
 * a substring search over key/description/category (the palette haystack
 * precedent) that hides emptied headers. The curated tabs and this table read
 * and write through the dialog's single SettingsRegistry seam — never a
 * second fetch.
 */

/** The fixed config-root path — displayable as a constant because Phase 1
 *  pinned the root (`~/.config/hexokit/`); no API resolves it. */
const CONFIG_YAML_PATH = "~/.config/hexokit/config.yaml";

function titleCase(s: string): string {
  return s.length === 0 ? s : s.charAt(0).toUpperCase() + s.slice(1);
}

function stringValue(value: unknown): string {
  return typeof value === "string" ? value : "";
}

function mapEntries(value: unknown): [string, unknown][] {
  if (value === null || typeof value !== "object" || Array.isArray(value)) return [];
  return Object.entries(value);
}

function listNames(value: unknown): string[] {
  if (!Array.isArray(value)) return [];
  return value.filter((v): v is string => typeof v === "string");
}

/** Modified-from-default: `value` vs the registry `default` per kind — an
 *  unset scalar (null) compares as empty; maps/lists compare entry counts
 *  against the `{}`/`[]` text defaults. */
function isModified(entry: SettingsEntry): boolean {
  switch (entry.kind) {
    case "bool":
      return (entry.value === true) !== (entry.default === "true");
    case "map":
      return mapEntries(entry.value).length > 0 || entry.default !== "{}";
    case "list":
      return listNames(entry.value).length > 0 || entry.default !== "[]";
    default:
      return stringValue(entry.value) !== entry.default;
  }
}

/** The toggle control for `bool` kinds — commits immediately on flip. Also
 *  the curated General tab's Auto-name row control (one control, one seam). */
export function BoolToggle({ id, label, on, commit }: { id?: string; label: string; on: boolean; commit: (value: boolean) => Promise<void> }) {
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  return (
    <div className="flex items-center gap-2">
      <button
        type="button"
        id={id}
        role="switch"
        aria-checked={on}
        aria-label={label}
        disabled={busy}
        onClick={() => {
          setBusy(true);
          setError("");
          commit(!on)
            .catch((err: unknown) =>
              setError(err instanceof Error && err.message ? err.message : "Failed to save"),
            )
            .finally(() => setBusy(false));
        }}
        className={`relative w-8 h-[18px] rounded-full border transition-colors disabled:opacity-50 ${
          on ? SWITCH_TRACK_ON : SWITCH_TRACK_OFF
        }`}
      >
        <span
          aria-hidden="true"
          className={`absolute top-[2px] w-3 h-3 rounded-full transition-all ${
            on ? `left-[16px] ${SWITCH_KNOB_ON}` : `left-[2px] ${SWITCH_KNOB_OFF}`
          }`}
        />
      </button>
      <TextSettingError error={error} />
    </div>
  );
}

/** A closed-set select — used for `enum` kinds (over the entry's `options`)
 *  and the theme_dark/theme_light key overrides (over the client theme list,
 *  filtered to the slot's category so a pick can never land in the wrong
 *  slot). No empty option: every choice is a legal value. */
function ValueSelect({
  entry,
  value,
  options,
  commit,
}: {
  entry: SettingsEntry;
  value: string;
  options: { id: string; label: string }[];
  commit: (value: string | boolean | null) => Promise<void>;
}) {
  const [error, setError] = useState("");
  return (
    <div>
      <select
        id={`setting-${entry.key}`}
        aria-label={entry.key}
        value={value}
        onChange={(e) => {
          setError("");
          commit(e.target.value).catch((err: unknown) =>
            setError(err instanceof Error && err.message ? err.message : "Failed to save"),
          );
        }}
        className={`w-full max-w-[320px] bg-transparent text-text-primary p-2 border border-border rounded ${INPUT_FOCUS}`}
      >
        {options.map((o) => (
          <option key={o.id} value={o.id}>
            {o.label}
          </option>
        ))}
      </select>
      <TextSettingError error={error} />
    </div>
  );
}

/** The TextSetting contract for `string`/`path` kinds, on the shared core
 *  (`text-setting-core.tsx`): Enter/blur commits, Escape cancels the edit
 *  only, a rejection renders inline (`role="alert"`) and the input keeps the
 *  typed value. Exported for the gui.wm picker's pre-resolution fallback. */
export function TextEntryControl({
  entry,
  value,
  commit,
}: {
  entry: SettingsEntry;
  value: string;
  commit: (trimmed: string) => Promise<void>;
}) {
  const { draft, error, handleCommit, onChange, onKeyDown } = useTextSettingDraft(value, commit);

  return (
    <div>
      <input
        id={`setting-${entry.key}`}
        type="text"
        value={draft}
        onChange={onChange}
        onBlur={handleCommit}
        onKeyDown={onKeyDown}
        placeholder={entry.default || "unset"}
        className={textSettingInputClass}
      />
      <TextSettingError error={error} />
    </div>
  );
}

/** The color kind: the SwatchPopover control (a pick writes
 *  through the seam — the accent-context route repaints the top-bar stripe
 *  optimistically; the popover's Clear row clears). */
function ColorEntryControl({
  entry,
  value,
  commit,
}: {
  entry: SettingsEntry;
  value: string;
  commit: (value: string | boolean | null) => Promise<void>;
}) {
  const [showPicker, setShowPicker] = useState(false);
  return (
    <div className="relative">
      <Tip label={`Set ${entry.key}`}>
        <button
          type="button"
          onClick={() => setShowPicker((v) => !v)}
          aria-label={`Set ${entry.key}`}
          aria-expanded={showPicker}
          className="px-2 py-1 border border-border rounded text-xs text-text-primary hover:border-text-secondary transition-colors"
        >
          {value ? value : "None — choose…"}
        </button>
      </Tip>
      {showPicker && (
        <div className="absolute left-0 top-full mt-1 z-50">
          <SwatchPopover
            selectedColor={value || undefined}
            // instance_color is a host color: the fixed hue × step grid writing
            // canonical cell values, the same picker as Settings → Appearance.
            hostColorSet={entry.key === "instance_color"}
            // Selection does NOT close (the picker's dismissal contract).
            onSelect={(c) => void commit(c)}
            onClose={() => setShowPicker(false)}
          />
        </div>
      )}
    </div>
  );
}

/** map/list kinds are read-only here — their editing UX lives where the
 *  entities live (sidebar color/flair pickers, board sidebar reorder); the
 *  row summarizes the stored value and names that surface. */
function ReadOnlySummary({ entry }: { entry: SettingsEntry }) {
  let summary: string;
  let surface: string;
  if (entry.kind === "map") {
    const count = mapEntries(entry.value).length;
    summary = count === 0 ? "no entries" : `${count} ${count === 1 ? "entry" : "entries"}`;
    surface =
      entry.key === "server_flairs"
        ? "Edited from each workspace's flair picker in the sidebar"
        : "Edited from each workspace's color picker in the sidebar";
  } else {
    const names = listNames(entry.value);
    summary = names.length === 0 ? "default order" : names.join(" → ");
    surface = "Reorder boards from the board sidebar";
  }
  return (
    <div className="text-xs">
      <p className="text-text-primary">{summary}</p>
      <p className="text-[10px] text-text-secondary mt-0.5">
        {surface}, or edit config.yaml directly (see below).
      </p>
    </div>
  );
}

/** Kind → control resolution, with the named-key overrides. Discriminated on
 *  `kind` with guards — no casts. */
function EntryControl({ entry, registry }: { entry: SettingsEntry; registry: SettingsRegistry }) {
  const value = registry.settingValue(entry.key);
  const commit = (v: string | boolean | null) => registry.commitSetting(entry.key, v);

  // The desktop picker's named-key override (same precedent as theme_dark
  // below — no registry kind): the select + Other… reveal own the row.
  if (entry.key === "gui.wm") {
    return <GuiWMPicker entry={entry} value={stringValue(value)} commit={commit} />;
  }

  if (entry.key === "theme_dark" || entry.key === "theme_light") {
    const category = entry.key === "theme_dark" ? "dark" : "light";
    const options = THEMES.filter((t) => t.category === category).map((t) => ({
      id: t.id,
      label: t.name,
    }));
    const current = stringValue(value);
    // An out-of-list stored id can't be represented by the closed select;
    // fall back to the entry's registry default (always a valid theme id)
    // WITHOUT committing — the invalid stored value stays until the user
    // deliberately picks.
    const selected =
      getThemeById(current) && getThemeById(current)?.category === category
        ? current
        : entry.default;
    return <ValueSelect entry={entry} value={selected} options={options} commit={commit} />;
  }

  switch (entry.kind) {
    case "bool":
      return <BoolToggle id={`setting-${entry.key}`} label={entry.key} on={value === true} commit={commit} />;
    case "enum": {
      const options = (entry.options ?? []).map((o) => ({ id: o, label: o }));
      const current = stringValue(value);
      // An out-of-list effective value (e.g. theme holding a named theme id —
      // legal for the key) can't be represented by the closed select; fall
      // back to the entry's registry default WITHOUT committing.
      const selected = options.some((o) => o.id === current) ? current : entry.default;
      return <ValueSelect entry={entry} value={selected} options={options} commit={commit} />;
    }
    case "string":
    case "path":
      return <TextEntryControl entry={entry} value={stringValue(value)} commit={commit} />;
    case "color":
      return <ColorEntryControl entry={entry} value={stringValue(value)} commit={commit} />;
    default:
      // map, list, and any future non-scalar kind: read-only.
      return <ReadOnlySummary entry={entry} />;
  }
}

function RegistryRow({ entry, registry }: { entry: SettingsEntry; registry: SettingsRegistry }) {
  const modified = isModified(entry);
  return (
    <ScopeRow
      scope="host"
      data-testid={`setting-row-${entry.key}`}
      data-settings-anchor={settingsAnchorPath(registrySettingAddress(entry.key))}
      className="grid grid-cols-1 min-[480px]:grid-cols-[190px_1fr] gap-x-6 gap-y-1.5 py-2 items-start"
    >
      <div className="min-[480px]:pt-1 flex items-start gap-2">
        <span
          data-testid={`modified-${entry.key}`}
          className={`mt-1 w-1.5 h-1.5 rounded-full flex-none ${modified ? "bg-accent" : "bg-transparent"}`}
          title={modified ? "modified from default" : undefined}
        />
        <div className="min-w-0">
          <p className="text-xs text-text-primary">
            <label htmlFor={`setting-${entry.key}`}>{entry.key}</label>
            {!entry.live && (
              <span
                data-testid={`restart-badge-${entry.key}`}
                className="ml-2 px-1 py-px border border-border rounded text-[9px] uppercase tracking-wide text-text-secondary"
              >
                requires restart
              </span>
            )}
          </p>
          <p className="text-[10px] text-text-secondary mt-0.5 leading-relaxed">
            {entry.description}
          </p>
        </div>
      </div>
      <div className="min-w-0">
        <EntryControl entry={entry} registry={registry} />
      </div>
    </ScopeRow>
  );
}

/** A Copy button for a fixed value: writes it via `copyToClipboard` and
 *  flips its text to "Copied" for 1.5 s (the timer is cleared on unmount). */
export function CopyValueButton({ value, label }: { value: string; label: string }) {
  const [copied, setCopied] = useState(false);
  const timer = useRef<ReturnType<typeof setTimeout> | null>(null);
  useEffect(
    () => () => {
      if (timer.current) clearTimeout(timer.current);
    },
    [],
  );
  return (
    <Tip label={label}>
      <button
        type="button"
        aria-label={label}
        onClick={() => {
          void copyToClipboard(value).then((ok) => {
            if (!ok) return;
            setCopied(true);
            if (timer.current) clearTimeout(timer.current);
            timer.current = setTimeout(() => setCopied(false), 1500);
          });
        }}
        className="shrink-0 px-2 py-1 border border-border rounded text-xs text-text-secondary hover:border-text-secondary hover:text-text-primary transition-colors"
      >
        {copied ? "Copied" : "Copy"}
      </button>
    </Tip>
  );
}

/** The escape-hatch footer: the constant config path, a copy button, and a
 *  hint that map/list keys and comments are edited there. */
function ConfigYamlFooter() {
  return (
    <div data-testid="settings-config-path-footer" className="mt-6 border-t border-border pt-3">
      <div className="flex items-center gap-2">
        <code className="text-xs text-text-primary">{CONFIG_YAML_PATH}</code>
        <CopyValueButton value={CONFIG_YAML_PATH} label="Copy config path" />
      </div>
      <p className="text-[10px] text-text-secondary mt-1">
        Map/list keys and comments are edited directly in config.yaml.
      </p>
    </div>
  );
}

type ReadOnlySetting = {
  label: string;
  value?: string;
  key: string;
  scope: SettingScope;
  changedFrom: string;
};

function useReadOnlySettings(zoomValue: string | undefined, editableAppZoom: boolean): ReadOnlySetting[] {
  const { surface } = useSettingsScope();
  const { sidebarOpen, sidebarWidth } = useChromeState();
  const { confirmed } = useViewerPrefs();
  const scope: SettingScope = confirmed !== null ? "app" : "local";
  const entries: ReadOnlySetting[] = [
    {
      label: "Sidebar open",
      value: sidebarOpen ? "Open" : "Closed",
      key: scope === "app" ? "viewer.sidebarOpen" : SIDEBAR_OPEN_STORAGE_KEY,
      scope,
      changedFrom: "Sidebar toggle button",
    },
    {
      label: "Sidebar width",
      value: `${sidebarWidth}px`,
      key: scope === "app" ? "viewer.sidebarWidth" : SIDEBAR_WIDTH_STORAGE_KEY,
      scope,
      changedFrom: "Drag the sidebar edge",
    },
  ];
  if (surface === "shell" && !editableAppZoom) {
    entries.unshift({
      label: "Overall zoom",
      value: zoomValue,
      key: APP_ZOOM_PREF_KEY,
      scope: "app",
      changedFrom: "View menu",
    });
  }
  return entries;
}

function KeptElsewhere({ entries, context }: { entries: ReadOnlySetting[]; context: ScopeContext }) {
  if (entries.length === 0) return null;
  return (
    <section aria-label="Kept elsewhere" className="mt-4">
      <ScopeHeading label="Kept elsewhere" hint="" />
      <div className="divide-y divide-border/40">
        {entries.map((entry) => (
          <PreferenceRow key={entry.key} label={entry.label} scope={entry.scope} meta={entry.key}>
            {entry.value && <div className="text-xs text-text-primary">{entry.value}</div>}
            <dl className="grid grid-cols-[max-content_minmax(0,1fr)] gap-x-2 text-[10px] text-text-secondary">
              <dt>Stored in</dt>
              <dd>{scopeInfo(entry.scope, context).name}</dd>
              <dt>Changed from</dt>
              <dd>{entry.changedFrom}</dd>
            </dl>
          </PreferenceRow>
        ))}
      </div>
    </section>
  );
}

export function SettingsAllPanel({ registry, initialQuery }: { registry: SettingsRegistry; initialQuery?: string }) {
  const resolvedQuery = initialQuery && registry.entries.some((entry) => entry.ui && entry.key === initialQuery)
    ? initialQuery
    : "";
  const [search, setSearch] = useState({ initial: resolvedQuery, query: resolvedQuery });
  // Commit the filtered rows with the address so arrival never focuses a row
  // that the next render will replace under a different category key.
  if (search.initial !== resolvedQuery) {
    setSearch({ initial: resolvedQuery, query: resolvedQuery });
  }
  const { query } = search;
  const q = query.trim().toLowerCase();
  const context = useSettingsScope();
  const zoomLevel = useShellZoomLevel();
  const zoomValue = zoomLevel === undefined ? undefined : formatAppZoom(zoomLevel);
  const editableAppZoom = canChangeShellZoom();
  const showAppZoom = editableAppZoom &&
    ["App zoom", "Overall zoom", APP_ZOOM_PREF_KEY, "App preferences", scopeInfo("app", context).name, zoomValue]
      .some((field) => field?.toLowerCase().includes(q));
  const keptElsewhere = useReadOnlySettings(zoomValue, editableAppZoom).filter((entry) =>
    [entry.label, entry.value, entry.key, entry.changedFrom, scopeInfo(entry.scope, context).name, "Kept elsewhere"]
      .some((field) => field?.toLowerCase().includes(q)),
  );

  const groups = useMemo(() => {
    const visible = registry.entries.filter((e) => {
      if (!e.ui) return false;
      if (!q) return true;
      return (
        e.key.toLowerCase().includes(q) ||
        e.description.toLowerCase().includes(q) ||
        e.category.toLowerCase().includes(q)
      );
    });
    const out: { category: string; entries: SettingsEntry[] }[] = [];
    for (const e of visible) {
      const last = out[out.length - 1];
      if (last && last.category === e.category) last.entries.push(e);
      else out.push({ category: e.category, entries: [e] });
    }
    return out;
  }, [registry.entries, q]);

  return (
    <div data-testid="settings-all-panel">
      <input
        type="search"
        aria-label="Search settings"
        placeholder="Search settings"
        value={query}
        onChange={(e) => setSearch({ initial: resolvedQuery, query: e.target.value })}
        className={`w-full max-w-[320px] bg-transparent text-text-primary p-2 mb-3 border border-border rounded ${INPUT_FOCUS} placeholder:text-text-secondary`}
      />
      {(!showAppZoom && (registry.entries.length === 0 || (groups.length === 0 && keptElsewhere.length === 0))) && (
        <p className="text-xs text-text-secondary py-2">
          {registry.entries.length === 0 ? "Loading settings…" : `No settings match “${query}”`}
        </p>
      )}
      {groups.map((g) => (
        // Key on group identity, not the category name: the same category
        // can recur in split groups when the search filter drops the rows
        // between two same-category runs.
        <section
          key={`${g.category}:${g.entries[0]?.key ?? ""}`}
          aria-label={`${titleCase(g.category)} settings`}
        >
          <ScopeHeading label={titleCase(g.category)} hint="" />
          <div className="divide-y divide-border/40">
            {g.entries.map((e) => (
              <RegistryRow key={e.key} entry={e} registry={registry} />
            ))}
          </div>
        </section>
      ))}
      {showAppZoom && (
        <section aria-label="App preferences">
          <ScopeHeading label="App preferences" hint="" />
          <AppZoomPreference level={zoomLevel} />
        </section>
      )}
      <KeptElsewhere entries={keptElsewhere} context={context} />
      <ConfigYamlFooter />
    </div>
  );
}
