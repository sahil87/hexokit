import assert from "node:assert/strict";
import test from "node:test";
import type { DaemonStatus } from "./local-daemon";
import {
  canAutostartAtBoot,
  isLoopbackOrigin,
  recoverCopy,
  recoverCycleHint,
  recoverFacts,
  shortOrigin,
} from "./recover";

const stopped: DaemonStatus = {
  installed: true,
  state: "stopped",
  version: "1.0.0",
  origin: "http://127.0.0.1:6123",
};
const running: DaemonStatus = {
  installed: true,
  state: "running",
  version: "1.0.0",
  origin: "http://127.0.0.1:6123",
  hostname: "mac",
  sessions: 2,
};
const wedged: DaemonStatus = {
  installed: true,
  state: "wedged",
  version: "1.0.0",
  origin: "http://127.0.0.1:6123",
};

test("boot autostart is Linux-only, so macOS hides the recover checkbox", () => {
  assert.equal(canAutostartAtBoot("linux"), true);
  assert.equal(canAutostartAtBoot("darwin"), false);
  assert.equal(canAutostartAtBoot("win32"), false);
});

test("loopback forms classify as local on unix regardless of port", () => {
  for (const platform of ["darwin", "linux"]) {
    for (const url of [
      "http://localhost:3000",
      "http://127.0.0.1:3000",
      "http://127.8.9.10:4000",
      "http://[::1]:6123",
    ]) {
      assert.equal(recoverFacts({ name: "local", url }, platform, null, null).kind, "local");
    }
  }
});

test("remote and non-loopback classification precede local detection", () => {
  assert.equal(
    recoverFacts(
      { name: "buildbox", url: "http://127.0.0.1:3100", remote: "buildbox" },
      "darwin",
      "http://127.0.0.1:6123",
      stopped,
    ).variant,
    "ssh",
  );
  assert.equal(
    recoverFacts({ name: "public", url: "https://rk.example.com" }, "darwin", null, stopped).variant,
    "url",
  );
  // DNS names that merely start with "127." are not loopback.
  for (const url of ["http://127.example.com:6123", "http://127.0.0.1.nip.io:3000"]) {
    assert.equal(recoverFacts({ name: "dns", url }, "darwin", null, stopped).kind, "url", url);
  }
  // Every IPv4 spelling of 127/8 still is (URL canonicalizes it).
  assert.equal(recoverFacts({ name: "short", url: "http://127.1:3000" }, "darwin", null, stopped).kind, "local");
});

test("dev sentinel always uses URL recovery instead of local daemon actions", () => {
  for (const platform of ["darwin", "linux", "win32"]) {
    for (const [localOrigin, status] of [[stopped.origin, stopped], ["http://127.0.0.1:3000", running]] as const) {
      const host = { name: "dev rig", url: "http://127.0.0.1:3000", devSentinel: true };
      const facts = recoverFacts(host, platform, localOrigin, status);
      assert.equal(facts.kind, "url");
      assert.equal(facts.variant, "url");
      assert.equal(recoverCopy(host, facts).primary, "Retry now");
    }
  }
});

test("win32 always uses URL recovery, including loopback and missing rk", () => {
  for (const status of [null, stopped, { installed: false } as DaemonStatus]) {
    const facts = recoverFacts({ name: "local", url: "http://localhost:6123" }, "win32", null, status);
    assert.equal(facts.kind, "url");
    assert.equal(facts.variant, "url");
  }
});

test("local variants distinguish missing, stale, stopped and wedged", () => {
  const host = { name: "This Mac", url: "http://127.0.0.1:6123" };
  assert.equal(recoverFacts(host, "darwin", null, { installed: false }).variant, "not-installed");
  assert.equal(recoverFacts(host, "darwin", stopped.origin, stopped).variant, "stopped");
  assert.equal(recoverFacts(host, "darwin", wedged.origin, wedged).variant, "wedged");
  assert.equal(
    recoverFacts({ ...host, url: "http://127.0.0.1:3000" }, "darwin", stopped.origin, stopped).variant,
    "stale-port",
  );
});

test("stale copy selects start-or-use from the probed daemon state", () => {
  const host = { name: "This Mac", url: "http://127.0.0.1:3000" };
  const staleStopped = recoverFacts(host, "darwin", stopped.origin, stopped);
  assert.equal(recoverCopy(host, staleStopped).primary, "Start the daemon on :6123 and use it");
  assert.equal(recoverCopy(host, staleStopped).secondary, "Keep :3000 and retry");
  assert.match(recoverCopy(host, staleStopped).detail, /is set up for 127\.0\.0\.1:6123 and is stopped/);
  const staleRunning = recoverFacts(host, "darwin", running.origin, running);
  assert.equal(recoverCopy(host, staleRunning).primary, "Use :6123");
  assert.match(recoverCopy(host, staleRunning).detail, /and is running/);
  // Busy copy follows the action: only a stopped daemon is "started".
  assert.equal(recoverCopy(host, staleStopped).busy, "Starting the daemon…");
  assert.equal(recoverCopy(host, staleRunning).busy, "Connecting…");
});

test("approved stopped, wedged, missing, SSH and URL copy is preserved", () => {
  const host = { name: "This Mac", url: "http://127.0.0.1:6123" };
  assert.equal(
    recoverCopy(host, recoverFacts(host, "darwin", stopped.origin, stopped)).headline,
    "The HexoKit daemon isn't running on this Mac",
  );
  assert.equal(
    recoverCopy(host, recoverFacts(host, "linux", wedged.origin, wedged)).headline,
    "The HexoKit daemon on this machine isn't responding",
  );
  const missing = recoverCopy(host, recoverFacts(host, "darwin", null, { installed: false }));
  assert.equal(missing.primary, "Copy command");
  assert.equal(missing.installCommand, "curl -fsSL https://hexokit.com/install | sh");
  assert.equal(missing.checking, true);
  const sshHost = { name: "buildbox", url: "http://127.0.0.1:3100", remote: "buildbox" };
  assert.equal(recoverCopy(sshHost, recoverFacts(sshHost, "linux", null, null)).headline, "Can't reach buildbox over SSH");
  const urlHost = { name: "public", url: "https://rk.example.com" };
  const url = recoverCopy(urlHost, recoverFacts(urlHost, "darwin", null, null));
  assert.equal(url.headline, "Can't reach public");
  assert.equal(url.primary, "Retry now");
  assert.equal(url.checking, true);
});

test("cycle hints derive from the host-cycle accelerator table", () => {
  assert.equal(recoverCycleHint("darwin"), "⌥⌘← ⌥⌘→ also switch hosts");
  assert.equal(recoverCycleHint("linux"), "Alt+PageUp Alt+PageDown also switch hosts");
  assert.equal(recoverCycleHint("win32"), "Alt+PageUp Alt+PageDown also switch hosts");
});

test("origin display preserves IPv6 brackets and rejects no input silently", () => {
  assert.equal(shortOrigin("http://[::1]:6123"), "[::1]:6123");
  assert.equal(shortOrigin("http://127.0.0.1:6123"), "127.0.0.1:6123");
  assert.equal(isLoopbackOrigin("not a URL"), false);
});
