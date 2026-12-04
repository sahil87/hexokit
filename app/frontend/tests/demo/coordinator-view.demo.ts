/** Uses the demo rig's isolated socket, a throwaway coordinator terminal and
 * the installed topic's example. The before pass exercises the terminal-only
 * workflow. Each pass removes its window and presentation directory. */
import { execFileSync } from "node:child_process";
import { mkdtempSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join, resolve } from "node:path";
import { test, expect, beat } from "./_demo";
import { createSession, killSession, TMUX_SERVER } from "../e2e/_tmux";
import { resolveWindow } from "../e2e/_ready";

const session = "owner-view-demo";
const directory = mkdtempSync(join(tmpdir(), "owner-view-"));
const backend = resolve(process.env.RK_E2E_APP_ROOT || "../..", "app/backend");
function rk(args: string[]) {
  return execFileSync("go", ["run", "./cmd/rk", ...args], { cwd: backend, timeout: 60_000, encoding: "utf8" });
}

test.beforeAll(() => {
  createSession(session, { windows: [{ name: "coordinator", command: ["python3", "-u", "-c",
    "print('Coordinator · Q1: Which check runs next? Build or Docs?'); answer=input(); print('Answer received:',answer); input()"] }] });
});
test.afterAll(() => {
  killSession(session);
  rmSync(directory, { recursive: true, force: true });
});

test("read a question and answer in the coordinator terminal", async ({ page }, info) => {
  const id = (await resolveWindow(page, TMUX_SERVER, session, "coordinator")).windowId;
  const before = process.env.DEMO_VARIANT === "before";
  if (!before) {
    const topic = rk(["skill", "coordinator-view"]);
    const code = topic.split("\x60\x60\x60python\n")[1].split("\n\x60\x60\x60")[0];
    const example = topic.split("\x60\x60\x60json\n")[1].split("\n\x60\x60\x60")[0];
    const html = execFileSync("python3", ["-c", code], { input: example, timeout: 5000 });
    const file = join(directory, "index.html");
    writeFileSync(file, html);
    rk(["tab", "-L", TMUX_SERVER, "web", "add", id, file, "--show"]);
    rk(["tab", "-L", TMUX_SERVER, "layout", id, "v(web,tty)"]);
  }
  await page.goto(`/${TMUX_SERVER}/${encodeURIComponent(id)}`);
  if (!before) {
    const view = page.frameLocator('iframe[title="Proxied content"]');
    await expect(view.getByRole("heading", { name: "Coordinator status" })).toBeVisible();
    await view.getByText("Q1 · Which check runs next?").scrollIntoViewIfNeeded();
    await beat(page);
    await view.getByText("D1 · builder-a · Repeated the local check.").click();
    await expect(view.getByText(/Undo: Restore/)).toBeVisible();
    await view.getByText(/Unobserved: 30m/).scrollIntoViewIfNeeded();
    await beat(page);
  }
  if (!before && info.project.name === "mobile") {
    await page.getByRole("button", { name: "Terminal tile", exact: true }).click();
  }
  const terminal = page.locator(".xterm").first();
  await terminal.click();
  await page.keyboard.type("Q1 Build");
  await page.keyboard.press("Enter");
  await expect.poll(() => execFileSync("tmux", ["-L", TMUX_SERVER, "capture-pane", "-p", "-t", id],
    { timeout: 5000, encoding: "utf8" })).toContain("Answer received: Q1 Build");
  await beat(page);
});
