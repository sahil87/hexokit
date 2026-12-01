/**
 * Demo: current-host color and actions from the desktop titlebar's selected
 * square, recorded for PR evidence. The fixture seeds six extra hosts with
 * cached accent colors, launches the real Electron shell on the throwaway rig,
 * and records its 1280px display. On the base ref the selected-square click is
 * a no-op and right-click opens the full host menu. On the implementation the
 * same click opens the compact host grid; two picks repaint the square and
 * strip light, Edit host… opens and cancels the shared dialog, Remove host…
 * remains visible in the popover, and right-click opens nothing.
 */
import { test, expect, beat, pace, READY_TIMEOUT } from "./_demo";

const SEEDED = [
  { id: "build-1", name: "build 1", hex: "#92ddfe" },
  { id: "build-2", name: "build 2", hex: "#61b0fe" },
  { id: "build-3", name: "build 3", hex: "#1289e7" },
  { id: "gpu-1", name: "gpu 1", hex: "#98a2fd" },
  { id: "gpu-2", name: "gpu 2", hex: "#5152c1" },
  { id: "db-1", name: "db 1", hex: "#0e9b8f" },
];

// A multi-element array value must be wrapped as `[value, options]`.
test.use({
  extraHosts: [
    SEEDED.map(({ id, name, hex }) => ({ id, name, url: `http://${id}.invalid`, accentColor: hex })),
    { scope: "test" },
  ],
});

test.describe("host square actions demo", () => {
  /**
   * Proves: the selected host square opens a this-host-only color and actions
   * popover, color picks update the strip live, Edit uses the existing dialog,
   * and right-click no longer opens the full host menu.
   *
   * Steps:
   * 1. Wait for the seeded squares and click the selected one. On the base ref,
   *    show that nothing opened, then right-click to show the old full menu and
   *    stop.
   * 2. In the new popover, pick green mid-dark and then green light, waiting
   *    after each for the selected square and strip light to repaint.
   * 3. Open Edit host…, show the populated dialog, and cancel it.
   * 4. Show Remove host… in the still-open popover, right-click the selected
   *    square, and verify that neither the full menu nor a native action opens.
   */
  test("selected square color picks, host actions, and inert right-click", async ({ hostPage }) => {
    const squares = hostPage.getByTestId("shell-host-square");
    await expect(squares).toHaveCount(2 + SEEDED.length, { timeout: READY_TIMEOUT });
    const selected = hostPage.locator('[data-testid="shell-host-square"][aria-current="true"]');
    await expect(selected).toHaveCount(1);
    await beat(hostPage, 1_500);

    await selected.click();
    await beat(hostPage);
    const actions = hostPage.getByTestId("shell-host-actions");
    if ((await actions.count()) === 0) {
      await expect(hostPage.getByRole("menu")).toHaveCount(0);
      await selected.click({ button: "right" });
      await expect(hostPage.getByRole("menu", { name: "Switch host" })).toBeVisible();
      await beat(hostPage, 2_000);
      return;
    }

    await expect(actions.getByRole("radio")).toHaveCount(53);
    const squareColor = () => selected.evaluate((element) => (element as HTMLElement).style.backgroundColor);
    const stripColor = () => hostPage.getByTestId("shell-titlebar-strip")
      .evaluate((element) => (element as HTMLElement).style.getPropertyValue("--rk-acc"));
    const initialSquareColor = await squareColor();
    const initialStripColor = await stripColor();

    await actions.getByRole("radio", { name: "green, mid-dark" }).click();
    await pace(hostPage);
    await expect.poll(squareColor).not.toBe(initialSquareColor);
    await expect.poll(stripColor).not.toBe(initialStripColor);
    await beat(hostPage, 1_500);

    const firstSquareColor = await squareColor();
    const firstStripColor = await stripColor();
    await actions.getByRole("radio", { name: "green, light" }).click();
    await pace(hostPage);
    await expect.poll(squareColor).not.toBe(firstSquareColor);
    await expect.poll(stripColor).not.toBe(firstStripColor);
    await beat(hostPage, 1_500);

    await actions.getByRole("button", { name: "Edit host…" }).click();
    const edit = hostPage.getByRole("dialog", { name: "Edit host" });
    await expect(edit).toBeVisible();
    await expect(edit.getByRole("textbox", { name: "Name" })).toHaveValue("e2e A");
    await beat(hostPage, 1_500);
    await edit.getByRole("button", { name: "Cancel" }).click();
    await expect(edit).toHaveCount(0);

    await expect(actions.getByRole("button", { name: "Remove host…" })).toBeVisible();
    await beat(hostPage);
    await selected.click({ button: "right" });
    await expect(hostPage.getByRole("menu")).toHaveCount(0);
    await expect(actions).toBeVisible();
    await beat(hostPage, 1_500);
  });
});
