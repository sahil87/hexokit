import { fileURLToPath } from "node:url";
import { expect, type Page } from "@playwright/test";
import { READY_TIMEOUT } from "./_ready";
import {
  createSession,
  listWindows,
  paneIdForWindow,
  resizeWindow,
  sendKeysToPane,
  setWindowOption,
  TMUX_SERVER,
} from "./_tmux";

export const FIT_PANE_HEADER = "Pinned fixture pane header";
export const FIT_BUTTON_LABEL = "Fit to viewers";
const CURSOR_MARKER = "Cursor at bottom";
const PINNED_FIXTURE_SCRIPT = fileURLToPath(new URL("./_pinned-window-fit.sh", import.meta.url));

export function createPinnedFitWindow(session: string): string {
  const command = ["sh", PINNED_FIXTURE_SCRIPT, CURSOR_MARKER];
  createSession(session, { windows: [{ name: "pinned-window", command }] });
  const windowId = listWindows(session)[0].windowId;
  setWindowOption(windowId, "pane-border-status", "top");
  setWindowOption(windowId, "pane-border-format", FIT_PANE_HEADER);
  setWindowOption(windowId, "window-size", "manual");
  resizeWindow(windowId, 200, 50);
  sendKeysToPane(paneIdForWindow(windowId), ["Enter"]);
  return windowId;
}

export async function openPinnedFitWindow(page: Page, windowId: string): Promise<void> {
  // Use the same readable font in both projects and keep their grids under
  // 50 rows so tmux clips vertically as well as horizontally.
  await page.addInitScript(() => localStorage.setItem("hexokit-terminal-font-size", "16"));
  await page.goto(`/${TMUX_SERVER}/${encodeURIComponent(windowId)}`);
  await expect.poll(() => visibleTerminalText(page, windowId), { timeout: READY_TIMEOUT }).toContain(CURSOR_MARKER);
}

export function visibleTerminalText(page: Page, windowId: string): Promise<string> {
  return page.evaluate((id) => {
    const terminal = window.__rkTerminals?.[id];
    if (!terminal) return "";
    const buffer = terminal.buffer.active;
    const lines: string[] = [];
    for (let y = buffer.viewportY; y < buffer.viewportY + terminal.rows; y++) {
      lines.push(buffer.getLine(y)?.translateToString(true) ?? "");
    }
    return lines.join("\n");
  }, windowId);
}
