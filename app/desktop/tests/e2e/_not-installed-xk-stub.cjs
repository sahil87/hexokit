const childProcess = require("node:child_process");
const fs = require("node:fs");
const { promisify } = require("node:util");

const originalExecFile = childProcess.execFile;
const originalExistsSync = fs.existsSync;

fs.existsSync = (path) => {
  if (typeof path === "string" && /^\/(opt\/homebrew|home\/linuxbrew\/\.linuxbrew|usr\/local)\/bin\/rk$/.test(path)) {
    return false;
  }
  return originalExistsSync(path);
};

function notFoundError() {
  const err = new Error("spawn rk ENOENT");
  err.code = "ENOENT";
  return err;
}

const execFileStub = (file, args, options, callback) => {
  if (file !== "rk") return originalExecFile(file, args, options, callback);
  const cb = typeof options === "function" ? options : callback;
  queueMicrotask(() => cb(notFoundError(), "", ""));
};

execFileStub[promisify.custom] = (file, args, options) => {
  if (file !== "rk") return promisify(originalExecFile)(file, args, options);
  return Promise.reject(notFoundError());
};

childProcess.execFile = execFileStub;
