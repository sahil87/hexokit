/**
 * App zoom (the desktop shell's whole-window zoom) as the SPA reads it.
 * Chromium's zoom factor is `1.2 ** level`; the shell stores and broadcasts the
 * level, and every surface shows it as a percentage through `zoomLevelToPercent`.
 * `APP_ZOOM_LEVEL_MIN`/`MAX` and `APP_ZOOM_LEVEL_STEP` are hand-maintained
 * mirrors of `ZOOM_LEVEL_MIN`/`ZOOM_LEVEL_MAX`/`ZOOM_LEVEL_STEP` in
 * `app/desktop/src/prefs.ts` — update them in the same change; they only drive
 * which stepper button is disabled, the shell still clamps.
 */

export type AppZoomStep = "in" | "out" | "reset";

export const CHROMIUM_ZOOM_BASE = 1.2;
export const APP_ZOOM_LEVEL_MIN = -7.5;
export const APP_ZOOM_LEVEL_MAX = 8.5;
export const APP_ZOOM_LEVEL_STEP = 0.5;

export function zoomLevelToPercent(level: number): number {
  return Math.round(100 * CHROMIUM_ZOOM_BASE ** level);
}

export function formatZoomPercent(level: number): string {
  return `${zoomLevelToPercent(level)}%`;
}
