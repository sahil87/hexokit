import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import {
  getSettingsEntries,
  postSettings,
  type SettingsEntry,
} from "@/api/client";
import { commitTelemetryPreference, onTelemetryPreferenceCommit, TELEMETRY_ENABLED_KEY } from "@/lib/palette/telemetry";
import { setEasterEggsEnabled } from "@/lib/screen-break-store";
import { useInstanceAccent } from "@/contexts/instance-accent-context";
import { useInstanceName } from "@/contexts/instance-name-context";
import { useTheme, useThemeActions } from "@/contexts/theme-context";
import { useToast } from "@/components/toast";
import { invalidateOpenContext } from "@/hooks/use-open-targets";

/**
 * The settings dialog's ONE registry seam (the drift-guard rule): the
 * SettingsEntry[] fetch + write routing live here, hoisted to the dialog body
 * (one fetch per open, mount-gated on `isOpen`), and every settings surface in
 * the dialog — the curated General/Appearance rows and the All-settings table
 * rows of the same key — reads and writes through this value, so the two
 * presentations cannot disagree within an open dialog.
 *
 * Read path: `settingValue` (and the exposed `entries`, which the table's
 * modified-dot computation reads) derive from ONE effective list — the fetched
 * entries overlaid with the live values of context-backed keys (theme /
 * theme_dark / theme_light / instance_name / instance_color) — so a write
 * through ANY route (context setter or generic POST) reflects in the row's
 * control and its modified dot alike. Per-key mirror logic in consumers is
 * forbidden (the rework-cycle-1/3 defect class); context-less keys update the
 * fetched list optimistically via `commitSetting`. A commit landing while the
 * mount fetch is still in flight is recorded and reapplied over the fetched
 * list — a stale read never clobbers a newer write.
 *
 * Write routing: keys with an existing optimistic context POST through that
 * context's setter (theme via `setTheme`, `instance_color` via
 * `useInstanceAccent().setColor`, `instance_name` via
 * `useInstanceName().setInstanceName`); context-less keys (`auto_name`,
 * `ssh_host`, `log_level`, `tmux_conf`) POST via `postSettings` and update the
 * shared list on success. The `gui.enabled` off direction detours through the
 * injected off-confirm seam before its POST. An `easter_eggs` commit mirrors
 * the value into the screen-break store after the POST (a null unset mirrors
 * the registry default — on — into both the store and the entry) — the
 * trigger hook reads the store, not the fetched list, so the flip applies
 * without a reload. A backend rejection rejects `commitSetting`, so the
 * row surfaces the 400 inline (the TextSetting contract) without clobbering
 * the stored value.
 */
export function useSettingsRegistry(options?: {
  /** The GUI off-confirm seam (app.tsx's GuiOffDialog). When provided, the
   *  `gui.enabled` off direction (false while currently true) routes through
   *  it instead of posting directly; a cancel resolves without posting, so
   *  the toggle's read path never moved and it snaps back to on. */
  requestGuiOff?: () => Promise<boolean>;
}) {
  const { preference, themeDark, themeLight } = useTheme();
  const { setTheme } = useThemeActions();
  const accent = useInstanceAccent();
  const { instanceName, setInstanceName } = useInstanceName();
  const { addToast } = useToast();

  const [entries, setEntries] = useState<SettingsEntry[]>([]);
  // Values committed while the mount fetch is still in flight are newer than
  // whatever the fetch returns — the read resolution reapplies them over the
  // fetched list instead of clobbering them.
  const committedRef = useRef(new Map<string, unknown>());
  useEffect(() => {
    let alive = true;
    getSettingsEntries()
      .then((list) => {
        if (!alive) return;
        const committed = committedRef.current;
        setEntries(
          committed.size === 0
            ? list
            : list.map((e) => (committed.has(e.key) ? { ...e, value: committed.get(e.key) } : e)),
        );
      })
      .catch(() => {
        // A failed registry fetch leaves the table empty; the curated rows
        // still render from their contexts.
      });
    return () => {
      alive = false;
    };
  }, []);

  const updateEntryValue = useCallback((key: string, value: unknown) => {
    committedRef.current.set(key, value);
    setEntries((prev) => prev.map((e) => (e.key === key ? { ...e, value } : e)));
  }, []);

  useEffect(() => onTelemetryPreferenceCommit((enabled) => {
    updateEntryValue(TELEMETRY_ENABLED_KEY, enabled);
  }), [updateEntryValue]);

  const entriesWithMirrors = useMemo(() => {
    // The effective registry = the fetched list with live context values
    // overlaid. A key appears here ONLY when its context is the authoritative
    // read for that key — the overlay is derived, not a per-key write mirror.
    const mirrors = new Map<string, unknown>([
      ["theme", preference],
      ["theme_dark", themeDark],
      ["theme_light", themeLight],
      ["instance_name", instanceName],
    ]);
    // The accent context's `color` falls back to the localStorage echo seed
    // while its fetch pends — only an explicit setting is authoritative.
    if (accent.isExplicit) mirrors.set("instance_color", accent.color);
    return entries.map((e) => (mirrors.has(e.key) ? { ...e, value: mirrors.get(e.key) } : e));
  }, [entries, preference, themeDark, themeLight, instanceName, accent.isExplicit, accent.color]);

  const settingValue = useCallback(
    (key: string): unknown =>
      entriesWithMirrors.find((e) => e.key === key)?.value ?? null,
    [entriesWithMirrors],
  );

  const commitSetting = useCallback(
    async (key: string, value: string | boolean | null): Promise<void> => {
      switch (key) {
        case "theme": {
          // Mode values are not theme ids — map them to the per-mode slot id
          // exactly as the Appearance tab's mode buttons do (a bare "dark"/
          // "light" hits setTheme's unknown-id branch and persists system).
          const mode = value === null || value === "" ? "system" : String(value);
          setTheme(mode === "dark" ? themeDark : mode === "light" ? themeLight : "system");
          return;
        }
        case "theme_dark":
        case "theme_light":
          if (value === null) {
            // Empty clears the slot back to its registry default.
            await postSettings({ [key]: null });
            updateEntryValue(key, null);
            return;
          }
          // The theme setter owns both slots' persistence contract.
          setTheme(String(value));
          return;
        case "instance_color": {
          // setColor returns void (optimistic, failure toasts) — resolve
          // immediately so the control never shows a stale error.
          const color = value === null || value === "" ? null : String(value);
          accent.setColor(color);
          // A clear flips isExplicit false and drops the overlay — write
          // through to the fetched list (the instance_name shape) so the
          // effective read path keeps the cleared value instead of falling
          // back to the pre-clear fetch.
          updateEntryValue("instance_color", color);
          return;
        }
        case "instance_name": {
          const name = value === null || value === "" ? null : String(value);
          setInstanceName(name);
          // The context setter is fire-and-forget (failure toasts globally);
          // mirror the write into the list so table rows and the modified dot
          // never wait on a refetch.
          updateEntryValue("instance_name", name);
          return;
        }
        case "ssh_host": {
          const host = value === null || value === "" ? null : String(value);
          await postSettings({ ssh_host: host });
          updateEntryValue("ssh_host", host);
          // The Open control's cached context embeds the SSH host in editor
          // deeplinks — refresh it at the one seam where it changes. Success
          // only: a rejected commit left the server value unchanged.
          invalidateOpenContext();
          return;
        }
        case "gui.enabled": {
          // The off direction kills the rk-gui session and its apps — it
          // routes through the off-confirm dialog when the seam is injected;
          // a cancel resolves without the POST (the toggle snaps back), and a
          // confirm falls through to the shared write below. The on direction
          // and the null-unset post directly.
          if (value === false && settingValue("gui.enabled") === true && options?.requestGuiOff) {
            const confirmed = await options.requestGuiOff();
            if (!confirmed) return;
          }
          await postSettings({ "gui.enabled": value });
          updateEntryValue("gui.enabled", value);
          return;
        }
        case "easter_eggs": {
          await postSettings({ easter_eggs: value });
          // null (unset) restores the registry default — mirror the default
          // (on), not null, so the All-settings row's `value === true` read
          // and its modified dot agree with the General row's `!== false`.
          updateEntryValue("easter_eggs", value === null ? true : value);
          // The trigger hook reads the store, not the fetched list — mirror the
          // committed value so the next automatic occasion respects the toggle
          // without a reload. null (unset) restores the registry default: on.
          setEasterEggsEnabled(value !== false);
          return;
        }
        case TELEMETRY_ENABLED_KEY: {
          try {
            const warning = await commitTelemetryPreference(value !== false);
            if (warning) addToast(warning, "error");
          } catch (err: unknown) {
            addToast(err instanceof Error ? err.message : "Failed to change telemetry", "error");
            throw err;
          }
          return;
        }
        default: {
          // Draft-less controls (toggle, select) must not snap back during
          // the round trip: apply optimistically, roll back on rejection.
          let prev: unknown = null;
          committedRef.current.set(key, value);
          setEntries((cur) => {
            prev = cur.find((e) => e.key === key)?.value ?? null;
            return cur.map((e) => (e.key === key ? { ...e, value } : e));
          });
          try {
            await postSettings({ [key]: value });
          } catch (err: unknown) {
            updateEntryValue(key, prev);
            addToast(err instanceof Error && err.message ? err.message : "Failed to save", "error");
            throw err;
          }
        }
      }
    },
    [setTheme, themeDark, themeLight, accent, setInstanceName, addToast, updateEntryValue, settingValue, options?.requestGuiOff],
  );

  return { entries: entriesWithMirrors, settingValue, commitSetting };
}

export type SettingsRegistry = ReturnType<typeof useSettingsRegistry>;
