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
export const FIT_BUTTON_LABEL = "Remove the size pin so this tab follows its viewers";
const CURSOR_MARKER = "Cursor at bottom";

export function createPinnedFitWindow(session: string): string {
  // Wait for the harness to pin the window before painting at its bottom.
  const command = String.raw`sh -c 'read -r ready
    i=1
    while [ "$i" -lt 49 ]; do
      printf "\033[%s;1H%02d  Long terminal output in a wide pinned window. Each line extends beyond the smaller viewer." "$i" "$i"
      i=$((i + 1))
    done
    printf "\033[49;1H%s\r" "${CURSOR_MARKER}"
    exec sleep 600'`;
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
