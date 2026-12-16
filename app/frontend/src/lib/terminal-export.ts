/**
 * Pure helpers for agent chat export (`TtyOverflowMenu` + Command Palette):
 * filename building, the shared `EXPORT_EVENT` CustomEvent seam, and the one
 * DOM edge (Blob download trigger).
 */

import { finalizeSafeName, toSafeWindowName } from "@/lib/names";

/** The actions the TTY overflow menu + palette entries share (the one-CustomEvent
 *  seam: palette entries dispatch `EXPORT_EVENT` with `detail.action`, the
 *  SurfaceLayout export cluster listens). */
export type ExportAction = "chat-md" | "chat-bundle";

export const EXPORT_EVENT = "terminal-export";

/** `{session}-{window}-{YYMMDD-HHmmss}.{ext}` from the route context and the
 *  client clock. Both name tokens are safe-name sanitized (the names.ts window
 *  rule — hyphens kept); an empty token falls back to `session` / `window`. */
export function buildExportFilename(
  session: string,
  windowName: string,
  date: Date,
  ext: "md" | "tar.gz",
): string {
  const pad = (n: number) => String(n).padStart(2, "0");
  const stamp =
    `${pad(date.getFullYear() % 100)}${pad(date.getMonth() + 1)}${pad(date.getDate())}` +
    `-${pad(date.getHours())}${pad(date.getMinutes())}${pad(date.getSeconds())}`;
  const clean = (raw: string) => finalizeSafeName(toSafeWindowName(raw));
  const sessionPart = clean(session) || "session";
  const windowPart = clean(windowName) || "window";
  return `${sessionPart}-${windowPart}-${stamp}.${ext}`;
}

export function downloadBlobFile(filename: string, blob: Blob): void {
  const url = URL.createObjectURL(blob);
  const anchor = document.createElement("a");
  anchor.href = url;
  anchor.download = filename;
  document.body.appendChild(anchor);
  anchor.click();
  anchor.remove();
  URL.revokeObjectURL(url);
}
