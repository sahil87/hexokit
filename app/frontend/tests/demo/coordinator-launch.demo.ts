/**
 * Record the coordinator singleton on the throwaway rig. Each viewport gets
 * its own tmux server, private home and offline receiver. The receiver reads
 * the kickoff and acknowledges it without calling a model or running its text.
 * The CLI binary is built from the tree under test, including the base pass.
 */
import { execFileSync, spawnSync } from "node:child_process";
import { mkdirSync, mkdtempSync, rmSync, symlinkSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { test, expect, beat } from "./_demo";
import { REPO_ROOT } from "./_agent-injection";
import { caption } from "./_fork-demo";
import { TMUX_FAMILY, capturePane, killServer, paneIdForWindow } from "../e2e/_tmux";

/**
 * Proves: the new command opens one coordinator and reuses it. Desktop shows
 * kickoff delivery. A narrow mobile pane can defer delivery for the owner.
 * Steps:
 * 1. Open the fixture workspace and run the launcher from this revision.
 * 2. Show the base command error or verify the receiver in the new window.
 * 3. Launch again and compare the returned window IDs.
 */
test("launch and reopen the coordinator", async ({ page }, info) => {
  const scratch = mkdtempSync(join(tmpdir(), "coordinator-demo-"));
  const server = TMUX_FAMILY + "coordinator-" + info.project.name;
  const project = join(scratch, "project-a");
  const bin = join(scratch, "bin");
  const mobile = info.project.name === "mobile";
  const tmux = (args: string[]) => execFileSync("tmux", ["-L", server, ...args], { encoding: "utf8", timeout: 5_000 }).trim();
  const env = { TMUX_TMPDIR: process.env.TMUX_TMPDIR, PATH: bin + ":/usr/bin:/bin", HOME: scratch, SHELL: "/bin/sh", TERM: "xterm-256color", LANG: "C" };
  let started = false;
  try {
    mkdirSync(bin);
    mkdirSync(project);
    const cli = join(bin, "rk");
    execFileSync("go", ["build", "-o", cli, "./cmd/rk"], { cwd: join(process.env.RK_E2E_APP_ROOT || REPO_ROOT, "app/backend"), timeout: 90_000 });
    const tmuxPath = execFileSync("/usr/bin/which", ["tmux"], { encoding: "utf8", timeout: 5_000 }).trim();
    symlinkSync(tmuxPath, join(bin, "tmux"));
    writeFileSync(join(bin, "claude"), [
      "#!/bin/sh",
      "printf 'Coordinator - offline receiver\\nReady for the startup instruction.\\n'",
      "while IFS= read -r line; do",
      "  case \"$line\" in *coordinator*) printf 'Startup instruction received.\\n' ;; esac",
      "done",
    ].join("\n"), { mode: 0o700 });
    execFileSync("tmux", ["-L", server, "-f", "/dev/null", "new-session", "-d", "-x", "100", "-y", "32", "-s", "project-a", "-n", "work", "-c", project, "/bin/sh", "-c", "printf 'Project workspace\\n'; exec cat"], { env, timeout: 5_000 });
    started = true;
    tmux(["set-option", "-s", "@rk_srv_ephemeral", "1"]);
    tmux(["set-option", "-s", "@rk_srv_managed", "1"]);
    tmux(["set-option", "-g", "default-shell", "/bin/sh"]);
    const navigate = async (win: string) => {
      await page.goto("/" + server + "/" + encodeURIComponent(win));
      await expect(page.locator(".xterm-screen").first()).toBeVisible({ timeout: 30_000 });
    };
    const settings = await page.request.post("/api/settings", { data: { instance_name: "build-1" } });
    expect(settings.ok()).toBe(true);
    await navigate(tmux(["display-message", "-p", "-t", "=project-a:work", "#{window_id}"]));
    await caption(page, "Open the project coordinator", mobile);
    await beat(page);
    const launch = () => spawnSync(cli, ["coordinator", "-L", server, "--dir", project, "--json"], { env, encoding: "utf8", timeout: 60_000 });
    const first = launch();
    if (process.env.DEMO_VARIANT === "before") {
      expect(first.status).not.toBe(0);
      expect(first.stderr + first.stdout).toMatch(/unknown command.*coordinator/i);
      await caption(page, "rk coordinator · unavailable on the base revision", mobile);
      await beat(page, 1_800);
      return;
    }
    expect(first.status, first.stderr).toBe(0);
    const opened = JSON.parse(first.stdout).result;
    expect(opened.created).toBe(true);
    await navigate(opened.window);
    const pane = paneIdForWindow(opened.window, { server });
    if (mobile && /kickoff undelivered \(narrow\)/i.test(first.stderr)) {
      expect(capturePane(pane, { server })).not.toContain("Startup instruction received.");
      await caption(page, "Coordinator opened · terminal too narrow for verified startup", mobile);
    } else {
      await expect.poll(() => capturePane(pane, { server }), { message: first.stderr, timeout: 15_000 }).toContain("Startup instruction received.");
      await caption(page, "Coordinator opened · startup instruction acknowledged", mobile);
    }
    await beat(page, 1_200);
    const second = launch();
    expect(second.status, second.stderr).toBe(0);
    expect(JSON.parse(second.stdout).result).toMatchObject({ created: false, window: opened.window });
    await caption(page, "Open again · same coordinator " + opened.window, mobile);
    await beat(page, 1_800);
  } finally {
    if (started) killServer(server);
    rmSync(scratch, { recursive: true, force: true });
  }
});
