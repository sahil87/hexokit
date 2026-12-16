/**
 * Records Before (main) vs After (261216-8ks4) on desktop and mobile viewports:
 * 1. Host Overview (`/`): sidebar-less diagnostics-first layout vs persistent
 *    sidebar with Workspaces first and enriched group/tab/path cards.
 * 2. Create workspace from `/`: landing on collapsed Workspace Overview (`/$ws`)
 *    vs landing directly in the live terminal tab (`/$ws/0`).
 * 3. Workspace Overview (`/$ws`): collapsed group card (`1 window`) vs
 *    auto-expanded group card (`1 tab`) with immediate tab tile + preview.
 */
import { execFileSync } from "node:child_process";
import { beat, expect, test } from "./_demo";
import { TMUX_FAMILY, killServer } from "../e2e/_tmux";

const RUN_ID = `${process.pid}-${Date.now().toString(36).slice(-4)}`;
const WS_SEED = `${TMUX_FAMILY}demo-seed-${RUN_ID}`;
const WS_NEW = `${TMUX_FAMILY}demo-new-${RUN_ID}`;

test.beforeAll(() => {
  execFileSync("tmux", ["-L", WS_SEED, "new-session", "-d", "-s", "api", "-c", "/tmp"], {
    stdio: "pipe",
  });
});

test.afterAll(() => {
  killServer(WS_SEED);
  killServer(WS_NEW);
});

test("workspace tab landing, auto-expanded overview, and Host Overview sidebar", async ({ page }) => {
  // 1. Open Host Overview `/` — dwell so Before (no sidebar, Host Health first,
  //    `1 sess`) vs After (persistent sidebar, Workspaces first, color + `1 group · 1 tab` + path) is clear.
  await page.goto("/");
  await expect(page.getByRole("button", { name: "+ New workspace" })).toBeVisible({ timeout: 10_000 });
  await beat(page, 1_800);

  // 2. Create a new workspace from `/` — Before drops onto collapsed `/$ws`;
  //    After lands straight in the live terminal tab `/$ws/0`.
  await page.getByRole("button", { name: "+ New workspace" }).click();
  const nameInput = page.getByRole("textbox", { name: "Workspace name" });
  await expect(nameInput).toBeVisible({ timeout: 10_000 });
  await nameInput.fill(WS_NEW);
  await beat(page, 500);
  await page.getByRole("button", { name: "Create", exact: true }).click();
  await expect(page).toHaveURL(new RegExp(`/${WS_NEW}(?:/\\d+)?(?:$|[/?#])`), { timeout: 15_000 });
  await beat(page, 2_000);

  // 3. Visit Workspace Overview `/$WS_SEED` — Before shows collapsed `1 window ▶`;
  //    After auto-expands the group card (`1 tab ▼`) with its tab tile visible.
  await page.goto(`/${WS_SEED}`);
  await expect(page.getByTestId("session-tile-api")).toBeVisible({ timeout: 10_000 });
  await beat(page, 1_800);
});
