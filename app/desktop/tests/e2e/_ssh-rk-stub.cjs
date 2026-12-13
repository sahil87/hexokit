const childProcess = require("node:child_process");
const fs = require("node:fs");
const path = require("node:path");
const { promisify } = require("node:util");

const originalExecFile = childProcess.execFile;
const originalExistsSync = fs.existsSync;

fs.existsSync = (p) => {
  if (
    typeof p === "string" &&
    /^\/(opt\/homebrew|home\/linuxbrew\/\.linuxbrew|usr\/local)\/bin\/rk$/.test(p)
  ) {
    return false;
  }
  return originalExistsSync(p);
};

function writeHostsYaml(name, url) {
  const dir = process.env.RK_CONFIG_DIR;
  if (!dir) return;
  fs.mkdirSync(dir, { recursive: true });
  const yamlPath = path.join(dir, "hosts.yaml");
  const entry = `version: 1\nhosts:\n  - name: ${name}\n    url: ${url}\n    canonical_url: ${url}\n`;
  fs.writeFileSync(yamlPath, entry, "utf8");
}

const execFileStub = (file, args, options, callback) => {
  if (file !== "rk") {
    return originalExecFile(file, args, options, callback);
  }
  const cb = typeof options === "function" ? options : callback;
  const directUrl = process.env.RK_E2E_SSH_DIRECT_URL || "";

  if (args[0] === "--version") {
    queueMicrotask(() => cb(null, "hexokit version v0.0.0-e2e\n", ""));
    return {};
  }
  if (args[0] === "daemon" && args[1] === "status") {
    queueMicrotask(() =>
      cb(null, JSON.stringify({ ok: true, result: { daemon: { running: false } } }), ""),
    );
    return {};
  }

  if (args[0] === "remote" && args[1] === "add") {
    const target = args[2] || "box";
    const name = target.includes("@") ? target.split("@")[1] : target;
    const out = `Name:   ${name}\nTarget: ${target}\nLocal:  http://127.0.0.1:3100\n`;
    queueMicrotask(() => cb(null, out, ""));
    return {};
  }

  if (args[0] === "remote" && args[1] === "connect") {
    const target = args[2] || "box";
    const name = target.includes("@") ? target.split("@")[1] : target;
    const hasTailscale = args.includes("--tailscale");
    const stderrLines = hasTailscale
      ? [
          `connecting to ${name}…`,
          "enabling built-in Tailscale…",
          "Sign in: https://login.tailscale.com/a/desktop123",
          `direct access verified at ${directUrl} — saved to hosts.yaml as ${name}`,
        ]
      : [
          `connecting to ${name}…`,
          `direct access verified at ${directUrl} — saved to hosts.yaml as ${name}`,
        ];
    const stdout = `${directUrl}\n`;

    const { PassThrough } = require("node:stream");
    const stderrStream = new PassThrough();
    queueMicrotask(() => {
      for (const line of stderrLines) {
        stderrStream.write(line + "\n");
      }
      stderrStream.end();
      writeHostsYaml(name, directUrl);
      cb(null, stdout, stderrLines.join("\n"));
    });
    return { stderr: stderrStream };
  }

  return originalExecFile(file, args, options, callback);
};

execFileStub[promisify.custom] = (file, args, options) =>
  new Promise((resolve, reject) => {
    execFileStub(file, args, options, (error, stdout, stderr) => {
      if (error) {
        error.stdout = stdout;
        error.stderr = stderr;
        reject(error);
        return;
      }
      resolve({ stdout, stderr });
    });
  });

childProcess.execFile = execFileStub;
