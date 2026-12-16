import { expect, type ElectronApplication, type Page } from "@playwright/test";
import type {} from "../../../frontend/src/components/terminal-client";
import { listWindows, TMUX_SERVER } from "../../../frontend/tests/e2e/_tmux";
import { attachedOrigin, pageByOrigin } from "./_shell";

export const READY_TIMEOUT = process.env.CI ? 20_000 : 10_000;

export function terminalPath(session: string): string {
  const [{ windowId }] = listWindows(session);
  return `/${TMUX_SERVER}/${encodeURIComponent(windowId)}`;
}

export async function openTerminal(page: Page, path: string, settings?: "appearance/terminal-font"): Promise<void> {
  const url = new URL(path, page.url());
  if (settings) url.searchParams.set("settings", settings);
  await page.goto(url.href);
  await expect(page.locator(".xterm-screen").first()).toBeVisible({ timeout: READY_TIMEOUT });
}

export async function switchHost(app: ElectronApplication, page: Page, origin: string): Promise<Page> {
  const detailsBtn = page.getByRole("button", { name: /Host details/ });
  await expect(detailsBtn).toBeVisible({ timeout: READY_TIMEOUT });
  const inactive = page.locator('[data-testid="shell-host-square"]:not([aria-current="true"])');
  if ((await page.locator("aside").count()) > 0) {
    await expect(inactive.first()).toBeVisible({ timeout: READY_TIMEOUT });
  } else if ((await inactive.count()) === 0) {
    await detailsBtn.click();
  }
  await inactive.last().click();
  await expect.poll(() => attachedOrigin(app), { timeout: READY_TIMEOUT }).toBe(origin);
  return pageByOrigin(app, origin, READY_TIMEOUT);
}

export const sidebarHandle = (page: Page) => page.getByRole("separator", { name: "Resize sidebar" });
export const settingsDialog = (page: Page) => page.getByRole("dialog", { name: "Settings" });

export async function dragSidebar(page: Page, delta: number): Promise<number> {
  const handle = sidebarHandle(page);
  await expect(handle).toBeVisible({ timeout: READY_TIMEOUT });
  const initial = Number(await handle.getAttribute("aria-valuenow"));
  const box = await handle.boundingBox();
  if (!box) throw new Error("sidebar handle has no bounds");
  const x = Math.round(box.x + box.width / 2);
  const y = Math.round(box.y + box.height / 2);
  await page.mouse.move(x, y);
  await page.mouse.down();
  await page.mouse.move(x + delta, y, { steps: 12 });
  await page.mouse.up();
  await expect(handle).toHaveAttribute("aria-valuenow", String(initial + delta));
  return initial + delta;
}

export function windowIdFromPath(path: string): string {
  return decodeURIComponent(path.slice(path.lastIndexOf("/") + 1));
}

export async function expectFont(page: Page, path: string, size: number): Promise<void> {
  await expect(settingsDialog(page).getByText(`${size}px`, { exact: true })).toBeVisible({ timeout: READY_TIMEOUT });
  await expect.poll(() => page.evaluate((id) => window.__rkTerminals?.[id]?.options.fontSize,
    windowIdFromPath(path)), { timeout: READY_TIMEOUT }).toBe(size);
}
