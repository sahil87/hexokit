/**
 * Demo: a new workspace starts with a color, recorded for PR evidence. The
 * create flow assigns the least-used picker color among the live workspaces,
 * so the new tile and its group header show that tint. On the `--before` pass
 * both stay gray.
 *
 * Runs only under `just demo workspace-default-color` (playwright.demo.config.ts
 * — testDir ./tests/demo), against the throwaway e2e rig, once per project
 * (desktop 1280x800, mobile 375x812).
 *
 * Shared setup: afterAll kills the created workspace (named inside the
 * worktree's TMUX_FAMILY). The rig's config root is private to the run, so the
 * stored color needs no cleanup.
 */
import { test, expect, beat } from "./_demo";
import { READY_TIMEOUT } from "../e2e/_ready";
import { TMUX_FAMILY, killServer } from "../e2e/_tmux";

const WORKSPACE = `${TMUX_FAMILY}wdc-${process.pid}-${Date.now().toString().slice(-6)}`;

test.describe("workspace-default-color demo", () => {
  test.afterAll(() => {
    killServer(WORKSPACE);
  });

  /**
   * Proves: a reviewer can see a freshly created workspace's tile carry a
   * color without anyone picking one.
   *
   * Steps:
   * 1. Open the host page and click `+ New workspace`; type the name; `beat()`.
   * 2. Submit with `Create`; wait for the new workspace route.
   * 3. On mobile open the navigation drawer; show the workspace tile; `beat()`.
   * 4. Read the stored color from `/api/settings` and log it.
   */
  test("a new workspace gets a default color", async ({ page }, testInfo) => {
    const isMobile = testInfo.project.name === "mobile";
    await page.goto("/");
    await page.getByRole("button", { name: "+ New workspace" }).click();
    const nameInput = page.getByRole("textbox", { name: "Workspace name" });
    await expect(nameInput).toBeVisible({ timeout: READY_TIMEOUT });
    await nameInput.fill(WORKSPACE);
    await beat(page, 800);
    await page.getByRole("button", { name: "Create", exact: true }).click();
    await expect(page).toHaveURL(new RegExp(`/${WORKSPACE}(?:$|[/?#])`));

    if (isMobile) {
      const toggle = page.getByRole("button", { name: "Toggle navigation" });
      await expect(toggle).toBeVisible({ timeout: READY_TIMEOUT });
      await toggle.click();
    }
    const tile = page.getByRole("option", { name: new RegExp(WORKSPACE) }).first();
    await expect(tile).toBeVisible({ timeout: READY_TIMEOUT });
    await tile.scrollIntoViewIfNeeded();
    await beat(page, 2_000);

    const settings = await page.request.get("/api/settings");
    const entries: Array<{ key: string; value: unknown }> = (await settings.json()).settings;
    const colors = (entries.find((e) => e.key === "server_colors")?.value ?? {}) as Record<string, string>;
    console.log(`server_colors[${WORKSPACE}] = ${colors[WORKSPACE] ?? "(none)"}`);
  });
});
