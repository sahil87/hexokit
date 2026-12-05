import { ZOOM_LEVEL_STEP } from "./prefs";

export function requestAppZoom(
  allowed: boolean,
  step: unknown,
  changeZoom: (change: number | "reset") => boolean,
): { ok: true } | { ok: false; error: string } {
  if (!allowed) return { ok: false, error: "Not allowed" };
  if (step !== "in" && step !== "out" && step !== "reset") {
    return { ok: false, error: "Invalid request" };
  }
  const change = step === "reset" ? "reset" : step === "in" ? ZOOM_LEVEL_STEP : -ZOOM_LEVEL_STEP;
  return changeZoom(change) ? { ok: true } : { ok: false, error: "Could not save app zoom" };
}
