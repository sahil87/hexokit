/** Record Settings → Hosts hosts.yaml alignment and reachability in the Electron shell. */
import { readFileSync, writeFileSync } from "node:fs";
import { join } from "node:path";
import { E2E_PORT } from "../e2e/_shell";
import { beat, expect, pace, READY_TIMEOUT, test } from "./_demo";

const BEFORE = process.env.DEMO_VARIANT === "before";
const PEER_ORIGIN = `http://peer-a.test:${E2E_PORT}`;

test.use({
  launchExtras: {
    args: ["--host-resolver-rules=MAP peer-a.test 127.0.0.1"],
  },
});

test("desktop hosts.yaml sync and Settings → Hosts", async ({
  app,
  configHome,
  hostPage: page,
}) => {
  await page.getByRole("button", { name: "Open settings" }).click();
  await pace(page);
  const settings = page.getByRole("dialog", { name: "Settings" });
  const tabName = BEFORE ? "Remote" : "Hosts";
  await settings.getByRole("tab", { name: tabName }).click();
  await beat(page, 1_000);

  if (!BEFORE) {
    await expect(settings.getByRole("button", { name: "Check reachability" })).toBeVisible();
  }

  await settings.getByRole("button", { name: "+ Add host" }).click();
  await pace(page);
  await settings.getByLabel("Host URL").fill(PEER_ORIGIN);
  await settings.getByLabel("Name (optional)").fill("peer-a");
  await beat(page, 1_000);

  await settings.getByRole("button", { name: "Save" }).click();

  if (BEFORE) {
    // Before: servers:add-direct switches away from the active view and writes nothing to hosts.yaml.
    await beat(page, 1_500);
    return;
  }

  await expect(settings.getByTestId("other-host-row-peer-a")).toBeVisible({ timeout: READY_TIMEOUT });
  await expect(settings).toBeVisible();
  expect(readFileSync(join(configHome, "hosts.yaml"), "utf8")).toContain("name: peer-a");
  await beat(page, 1_200);

  const row = settings.getByTestId("other-host-row-peer-a");
  await row.getByRole("button", { name: "Remove" }).click();
  await pace(page);
  await row.getByRole("button", { name: "Confirm remove" }).click();
  await expect(settings.getByTestId("other-host-row-peer-a")).toHaveCount(0);
  await beat(page, 800);

  // External write to hosts.yaml reconciles on window focus.
  writeFileSync(
    join(configHome, "hosts.yaml"),
    `version: 1\nhosts:\n  - name: peer-external\n    url: ${PEER_ORIGIN}\n`,
  );
  await app.evaluate(({ BrowserWindow }) => {
    BrowserWindow.getAllWindows()[0]?.emit("focus");
  });
  await expect(settings.getByTestId("other-host-row-peer-external")).toBeVisible({
    timeout: READY_TIMEOUT,
  });
  await beat(page, 1_500);
});
