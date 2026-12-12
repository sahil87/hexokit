/**
 * Seeds a Conductor and two operators on the isolated tmux socket family.
 * The two viewports use the same role stamps and settings API. The before
 * pass shows the sidebar and the operator route from the comparison build.
 */
import { beat, expect, test } from "./_demo";
import { READY_TIMEOUT } from "../e2e/_ready";
import { createSession, killServer, killSession, listWindows, setWindowOption, TMUX_FAMILY, TMUX_SERVER } from "../e2e/_tmux";

const WORKSPACE = "release-review";
const OTHER_SERVER = `${TMUX_FAMILY}role-demo`;
const CONDUCTOR_GROUP = "_rk-conductor";
const OPERATOR_GROUP = "_rk-operator";
const ROLE_OPTION = "@rk_win_role";

test.beforeAll(() => {
  createSession(WORKSPACE, { windows: ["review"] });
  createSession(CONDUCTOR_GROUP, { windows: ["release-conductor"] });
  createSession(OPERATOR_GROUP, { windows: ["review-operator"] });
  createSession(OPERATOR_GROUP, { server: OTHER_SERVER, windows: ["build-operator"] });
});

test.afterAll(() => {
  killSession(WORKSPACE);
  killSession(CONDUCTOR_GROUP);
  killSession(OPERATOR_GROUP);
  killServer(OTHER_SERVER);
});

/**
 * Proves: both role boards appear on desktop and mobile, the Conductor board
 * reacts to a role change, and the operator route fits its form factor.
 * Steps:
 * 1. Stamp the role windows, set the secondary workspace color and open the sidebar.
 * 2. Before: show the sidebar and visit the operator page.
 * 3. After: visit Operators and Conductors, then clear the Conductor role.
 * 4. Desktop: open the drawer and use its Operators board button.
 * 5. Visit the operator window to show the desktop terminal or mobile tab strip.
 */
test("role boards and the operator terminal", async ({ page }, testInfo) => {
  const mobile = testInfo.project.name === "mobile";
  const conductor = listWindows(CONDUCTOR_GROUP)[0];
  const operator = listWindows(OPERATOR_GROUP)[0];
  const secondary = listWindows(OPERATOR_GROUP, { server: OTHER_SERVER })[0];
  setWindowOption(conductor.windowId, ROLE_OPTION, "conductor");
  setWindowOption(operator.windowId, ROLE_OPTION, "operator");
  setWindowOption(secondary.windowId, ROLE_OPTION, "operator", { server: OTHER_SERVER });

  const operatorPath = `/${TMUX_SERVER}/${operator.windowId.slice(1)}`;
  const setColor = (color: string | null) => page.request.post("/api/settings", {
    data: { server_colors: { [OTHER_SERVER]: color, [TMUX_SERVER]: color } },
  });
  const sidebar = page.getByRole("navigation", { name: "Groups" });
  const showSidebar = async () => {
    if (!(await sidebar.isVisible())) await page.getByRole("button", { name: "Toggle navigation" }).click();
    await expect(sidebar).toBeVisible();
  };

  try {
    expect((await setColor("4")).ok()).toBe(true);
    await page.goto(`/${TMUX_SERVER}`);
    await showSidebar();
    await expect(sidebar.getByRole("button", { name: `Navigate to ${WORKSPACE}` })).toBeVisible();
    await beat(page);

    if (process.env.DEMO_VARIANT === "before") {
      await expect(sidebar.getByRole("button", { name: /^Conductors/ })).toHaveCount(0);
      await expect(sidebar.getByRole("button", { name: /^Operators/ })).toHaveCount(0);
      await page.goto(operatorPath);
      await expect(page.getByTestId("terminal-activity-tabs")).toBeVisible();
      await beat(page, 1700);
      return;
    }

    await sidebar.getByRole("button", { name: /^Operators,/ }).click({ timeout: READY_TIMEOUT });
    await expect(page).toHaveURL("/board/operators");
    if (mobile && await sidebar.isVisible()) {
      await page.getByRole("button", { name: "Toggle navigation" }).click();
    }
    await expect(page.getByRole("group", { name: /^board pane / }).first()).toBeVisible();
    await expect(page.getByRole("group", { name: "board pane review-operator", includeHidden: true }))
      .toHaveCount(1);
    await expect(page.getByRole("group", { name: "board pane build-operator", includeHidden: true }))
      .toHaveAttribute("style", /border-color:/);
    await beat(page, 1500);

    await showSidebar();
    await sidebar.getByRole("button", { name: /^Conductors,/ }).click({ timeout: READY_TIMEOUT });
    await expect(page).toHaveURL("/board/conductors");
    if (mobile && await sidebar.isVisible()) {
      await page.getByRole("button", { name: "Toggle navigation" }).click();
    }
    await expect(page.getByRole("group", { name: "board pane release-conductor" })).toBeVisible();
    await beat(page, 1500);
    setWindowOption(conductor.windowId, ROLE_OPTION, "");
    await expect(page.locator("code").filter({ hasText: /^(?:xk|rk) conductor$/ })).toBeVisible({ timeout: READY_TIMEOUT });
    await beat(page, 1800);

    if (!mobile) {
      await page.keyboard.press("Shift+Control+j");
      const drawer = page.getByTestId("quake-terminal");
      await expect(drawer).toBeVisible();
      await beat(page);
      await drawer.getByRole("button", { name: "Open Operators board" }).click();
      await expect(page).toHaveURL("/board/operators");
      await expect(drawer).toHaveCount(0);
      await beat(page);
    }

    await page.goto(operatorPath);
    if (mobile) {
      await expect(page.getByTestId("terminal-activity-tabs")).toBeVisible();
    } else {
      await expect(page.locator(".xterm").first()).toBeVisible();
      await expect(page.getByTestId("terminal-activity-tabs")).toHaveCount(0);
    }
    await beat(page, 1700);
  } finally {
    await setColor(null);
  }
});
