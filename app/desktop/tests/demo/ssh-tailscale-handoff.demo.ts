/** Record Settings → Remote Add via SSH with direct Tailscale handoff in Desktop Shell. */
import { join } from "node:path";
import { E2E_PORT } from "../e2e/_shell";
import { beat, expect, pace, READY_TIMEOUT, test } from "./_demo";

const BEFORE = process.env.DEMO_VARIANT === "before";
const DIRECT_PEER_ORIGIN = `http://peer-a.test:${E2E_PORT}`;

test.use({
  launchExtras: {
    args: ["--host-resolver-rules=MAP peer-a.test 127.0.0.1"],
    preloads: [join(__dirname, "..", "e2e", "_ssh-rk-stub.cjs")],
    env: { RK_E2E_SSH_DIRECT_URL: DIRECT_PEER_ORIGIN },
  },
});

test("desktop shell Settings → Remote Add via SSH Tailscale handoff", async ({
  hostPage: page,
}) => {
  await page.getByRole("button", { name: "Open settings" }).click();
  await pace(page);
  const settings = page.getByRole("dialog", { name: "Settings" });
  await settings.getByRole("tab", { name: "Remote" }).click();
  await beat(page, 1_200);

  const addSshBtn = settings.getByRole("button", { name: "Add via SSH" });
  if (BEFORE || (await addSshBtn.count()) === 0) {
    await beat(page, 2_500);
    return;
  }

  await addSshBtn.click();
  await pace(page);
  const form = settings.getByTestId("add-ssh-host-form");
  await form.getByLabel("SSH target").fill("user@freshbox");
  await pace(page);
  await form.getByLabel(/Enable built-in Tailscale/).click();
  await beat(page, 1_000);

  await form.getByRole("button", { name: "Connect" }).click();
  await expect(settings.getByTestId("other-host-row-freshbox")).toBeVisible({
    timeout: READY_TIMEOUT,
  });
  await beat(page, 2_000);
});
