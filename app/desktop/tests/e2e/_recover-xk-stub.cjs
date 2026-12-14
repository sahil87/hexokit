const childProcess = require("node:child_process");
const fs = require("node:fs");
const http = require("node:http");
const { promisify } = require("node:util");

const originalExecFile = childProcess.execFile;
const originalExistsSync = fs.existsSync;
let daemonServer = null;

function startDaemon(origin) {
  if (daemonServer !== null) return Promise.resolve();
  const url = new URL(origin);
  daemonServer = http.createServer((req, res) => {
    res.setHeader("content-type", "application/json");
    if (req.url === "/api/health") {
      res.end(JSON.stringify({ status: "ok", hostname: "recover-e2e", tunnel: Number(url.port) }));
      return;
    }
    if (req.url === "/api/sessions") {
      res.end("[]");
      return;
    }
    res.setHeader("content-type", "text/html");
    res.end("<html><body>recover connected</body></html>");
  });
  return new Promise((resolve, reject) => {
    daemonServer.once("error", reject);
    daemonServer.listen(Number(url.port), url.hostname, resolve);
  });
}

fs.existsSync = (path) => {
  if (typeof path === "string" && /^\/(opt\/homebrew|home\/linuxbrew\/\.linuxbrew|usr\/local)\/bin\/rk$/.test(path)) {
    return false;
  }
  return originalExistsSync(path);
};

const execFileStub = (file, args, options, callback) => {
  if (file !== "rk") return originalExecFile(file, args, options, callback);
  const answer = (error, stdout = "", stderr = "") => queueMicrotask(() => callback(error, stdout, stderr));
  if (args[0] === "--version") return answer(null, "hexokit version v0.0.0-e2e\n");
  if (args[0] === "url") return answer(null, `${process.env.RK_E2E_DEAD_ORIGIN}\n`);
  if (args[0] === "daemon" && args[1] === "status") {
    return answer(null, JSON.stringify({ ok: true, result: { daemon: { running: false } } }));
  }
  if (args[0] === "daemon" && args[1] === "start") {
    return startDaemon(process.env.RK_E2E_DEAD_ORIGIN).then(() => answer(null, ""), answer);
  }
  if (args[0] === "daemon" && args[1] === "autostart" && args[2] === "on") {
    const stderr = "daemon autostart: could not enable lingering for parallels; nothing was installed.\n" +
      "Run this, then re-run 'rk daemon autostart on':\n  sudo loginctl enable-linger parallels";
    const error = new Error("Command failed: rk daemon autostart on");
    error.stderr = stderr;
    return answer(error, "", stderr);
  }
  return answer(new Error(`rk e2e stub: unsupported: ${args.join(" ")}`));
};

execFileStub[promisify.custom] = (file, args, options) => new Promise((resolve, reject) => {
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
