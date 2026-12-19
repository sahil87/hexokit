import assert from "node:assert/strict";
import test from "node:test";
import {
  HOST_DISPLAY_NAME_MAX_LENGTH,
  parseExpectRenameOrigin,
  parseHostIdentityPayload,
  runTailscaleRenamePoll,
  shouldStartTailscaleRenameHandoff,
} from "./tailscale-handoff";

test("parseExpectRenameOrigin accepts strict https://*.ts.net origins and normalizes", () => {
  assert.equal(
    parseExpectRenameOrigin("HTTPS://HK-BUILD-02.bat-ordinal.ts.net:443"),
    "https://hk-build-02.bat-ordinal.ts.net",
  );
  assert.equal(
    parseExpectRenameOrigin("  https://hk-aws-02.tail1234.ts.net  "),
    "https://hk-aws-02.tail1234.ts.net",
  );
});

test("parseExpectRenameOrigin rejects http, non-ts.net, bare ts.net, paths, and credentials", () => {
  for (const bad of [
    "",
    "   ",
    null,
    42,
    "http://hk-aws-02.tail1234.ts.net",
    "https://ts.net",
    "https://example.com",
    "http://127.0.0.1:6123",
    "https://hk-aws-02.tail1234.ts.net/api/health",
    "https://user:pass@hk-aws-02.tail1234.ts.net",
  ]) {
    assert.equal(parseExpectRenameOrigin(bad), null, String(bad));
  }
});

test("parseHostIdentityPayload validates displayName bounds and optional hasInstanceName", () => {
  assert.deepEqual(parseHostIdentityPayload({ displayName: "  aws-02  " }), {
    displayName: "aws-02",
    hasInstanceName: false,
  });
  assert.deepEqual(
    parseHostIdentityPayload({ displayName: "Build 02", hasInstanceName: true }),
    { displayName: "Build 02", hasInstanceName: true },
  );

  for (const bad of [
    null,
    "aws-02",
    {},
    { displayName: "" },
    { displayName: "   " },
    { displayName: "a".repeat(HOST_DISPLAY_NAME_MAX_LENGTH + 1) },
    { displayName: "aws\n02" },
    { displayName: "aws\x0002" },
    { displayName: "aws-02", hasInstanceName: "true" },
  ]) {
    assert.equal(parseHostIdentityPayload(bad), null);
  }
});

test("runTailscaleRenamePoll resolves ok as soon as probe succeeds", async () => {
  const controller = new AbortController();
  let calls = 0;
  let elapsed = 0;
  const outcome = await runTailscaleRenamePoll({
    signal: controller.signal,
    intervalMs: 1500,
    timeoutMs: 30_000,
    now: () => elapsed,
    sleep: async (ms) => {
      elapsed += ms;
    },
    probe: async () => {
      calls++;
      if (calls < 3) return { ok: false };
      return { ok: true, canonicalUrl: "https://hk-build-02.bat-ordinal.ts.net" };
    },
  });
  assert.deepEqual(outcome, {
    ok: true,
    canonicalUrl: "https://hk-build-02.bat-ordinal.ts.net",
  });
  assert.equal(calls, 3);
  assert.equal(elapsed, 3000);
});

test("runTailscaleRenamePoll stops cleanly on timeout", async () => {
  const controller = new AbortController();
  let calls = 0;
  let elapsed = 0;
  const outcome = await runTailscaleRenamePoll({
    signal: controller.signal,
    intervalMs: 1500,
    timeoutMs: 4500,
    now: () => elapsed,
    sleep: async (ms) => {
      elapsed += ms;
    },
    probe: async () => {
      calls++;
      return { ok: false };
    },
  });
  assert.deepEqual(outcome, { ok: false, reason: "timeout" });
  assert.equal(calls, 4); // t=0, 1500, 3000, 4500
  assert.equal(elapsed, 4500);
});

test("runTailscaleRenamePoll stops immediately when aborted", async () => {
  const controller = new AbortController();
  let calls = 0;
  const outcome = await runTailscaleRenamePoll({
    signal: controller.signal,
    intervalMs: 1500,
    timeoutMs: 30_000,
    probe: async () => {
      calls++;
      return { ok: false };
    },
    sleep: async () => {
      controller.abort();
    },
  });
  assert.deepEqual(outcome, { ok: false, reason: "aborted" });
  assert.equal(calls, 1);
});

test("shouldStartTailscaleRenameHandoff rejects undefined, loopback, custom-domain, and same-origin hosts while allowing distinct *.ts.net hosts", () => {
  const expected = "https://hk-build-02.bat-ordinal.ts.net";
  assert.equal(shouldStartTailscaleRenameHandoff(undefined, expected), false);
  assert.equal(
    shouldStartTailscaleRenameHandoff(
      { id: "local", name: "mac", url: "http://127.0.0.1:6123" },
      expected,
    ),
    false,
  );
  assert.equal(
    shouldStartTailscaleRenameHandoff(
      { id: "corp", name: "corp", url: "https://box.corp.example" },
      expected,
    ),
    false,
  );
  assert.equal(
    shouldStartTailscaleRenameHandoff(
      { id: "same", name: "build-02", url: "https://hk-build-02.bat-ordinal.ts.net" },
      expected,
    ),
    false,
  );
  assert.equal(
    shouldStartTailscaleRenameHandoff(
      { id: "remote", name: "aws-02", url: "https://hk-aws-02.bat-ordinal.ts.net" },
      expected,
    ),
    true,
  );
});
