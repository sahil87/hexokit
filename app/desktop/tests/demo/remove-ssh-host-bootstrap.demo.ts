/**
 * Demo: Desktop Shell Settings → Hosts → Link new host opens directly into the
 * command / Tailscale-gate panel without a Run over SSH tab.
 *
 * Shared setup: `_demo.ts` launches the compiled Electron shell against the
 * throwaway e2e rig and records the private Xvfb display.
 */
import { beat, expect, pace, READY_TIMEOUT, test } from "./_demo";

const BEFORE = process.env.DEMO_VARIANT === "before";

test.describe("remove ssh host bootstrap shell demo", () => {
  /**
   * Proves: Settings → Hosts → Link new host opens the command / Tailscale-gate
   * flow directly without the retired Run over SSH tab or SSH form.
   *
   * Steps:
   * 1. Open Settings and select the Hosts tab.
   * 2. Click Link new host to open link-host-panel.
   * 3. Assert the panel renders without link-host-tab-ssh or add-ssh-host-form
   *    (on the before variant, the tab strip still renders).
   */
  test("Settings → Hosts Link new host opens without Run over SSH tab", async ({
    hostPage: page,
  }) => {
    await page.getByRole("button", { name: "Open settings" }).click();
    await pace(page);
    const settings = page.getByRole("dialog", { name: "Settings" });
    await settings.getByRole("tab", { name: "Hosts" }).click();
    await beat(page, 1_000);

    await settings.getByRole("button", { name: "Link new host" }).click();
    await pace(page);

    const panel = settings.getByTestId("link-host-panel");
    await expect(panel).toBeVisible({ timeout: READY_TIMEOUT });

    if (BEFORE) {
      await beat(page, 1_500);
      return;
    }

    await expect(panel.getByTestId("link-host-tab-command")).toHaveCount(0);
    await expect(panel.getByTestId("link-host-tab-ssh")).toHaveCount(0);
    await expect(panel.getByTestId("add-ssh-host-form")).toHaveCount(0);
    await expect(panel.getByTestId("link-host-tailscale-gate")).toBeVisible();
    await expect(panel.getByTestId("link-host-tailscale-gate")).not.toContainText("Run over SSH");
    await beat(page, 1_500);
  });
});
