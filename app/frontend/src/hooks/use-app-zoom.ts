import { useCallback } from "react";
import {
  APP_ZOOM_LEVEL_MAX,
  APP_ZOOM_LEVEL_MIN,
  formatZoomPercent,
  type AppZoomStep,
} from "@/lib/app-zoom";
import { detectPlatform, type BindingPlatform } from "@/lib/keybindings";
import { canChangeShellZoom, changeShellZoom, isShell } from "@/lib/shell";
import { useShellZoomLevel } from "@/hooks/use-shell-zoom-level";

/** `live`: the desktop app can step its zoom. `old-app`: a desktop app without
 *  `view.change`. `browser`: the page cannot read or set the browser's zoom. */
export type AppZoomMode = "live" | "old-app" | "browser";

export type AppZoom = {
  mode: AppZoomMode;
  /** `110%`; undefined until the shell has reported its level. */
  percent: string | undefined;
  atMin: boolean;
  atMax: boolean;
  step: (step: AppZoomStep) => void;
  /** The native zoom chords (⌘= ⌘− ⌘0 on mac, Ctrl+= Ctrl+− Ctrl+0 elsewhere). */
  chords: { in: string; out: string; reset: string };
};

export function appZoomChords(platform: BindingPlatform): AppZoom["chords"] {
  return platform === "mac"
    ? { in: "⌘=", out: "⌘−", reset: "⌘0" }
    : { in: "Ctrl+=", out: "Ctrl+−", reset: "Ctrl+0" };
}

function appZoomMode(): AppZoomMode {
  if (!isShell()) return "browser";
  return canChangeShellZoom() ? "live" : "old-app";
}

export function useAppZoom(): AppZoom {
  const level = useShellZoomLevel();
  const mode = appZoomMode();
  const step = useCallback((next: AppZoomStep) => {
    void changeShellZoom(next);
  }, []);
  return {
    mode,
    percent: level === undefined ? undefined : formatZoomPercent(level),
    atMin: level !== undefined && level <= APP_ZOOM_LEVEL_MIN,
    atMax: level !== undefined && level >= APP_ZOOM_LEVEL_MAX,
    step,
    chords: appZoomChords(detectPlatform()),
  };
}
