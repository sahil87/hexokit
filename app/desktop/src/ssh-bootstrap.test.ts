/**
 * node:test suite for the SSH-bootstrap pure logic (run via `pnpm test`
 * after compile).
 */
import assert from "node:assert/strict";
import test from "node:test";
import {
  createLineSplitter,
  parseHostsBootstrapError,
  parseHostsBootstrapJson,
} from "./ssh-bootstrap";

test("parseHostsBootstrapJson parses a valid envelope with optional fields", () => {
  const stdout = JSON.stringify({
    ok: true,
    result: {
      name: "freshbox",
      url: "HTTPS://HK-FRESHBOX.tail1234.ts.net:443/",
      canonicalUrl: "https://hk-freshbox.tail1234.ts.net",
      transport: "tailnet",
      installed: true,
      probed: false,
      warning: "registered with warning",
    },
  });
  assert.deepEqual(parseHostsBootstrapJson(stdout), {
    name: "freshbox",
    url: "https://hk-freshbox.tail1234.ts.net",
    canonicalUrl: "https://hk-freshbox.tail1234.ts.net",
    transport: "tailnet",
    warning: "registered with warning",
  });
});

test("parseHostsBootstrapJson derives transport when omitted and omits empty optional fields", () => {
  const stdout = JSON.stringify({
    ok: true,
    result: {
      name: "corp",
      url: "https://rk.company.com",
      warning: "   ",
    },
  });
  assert.deepEqual(parseHostsBootstrapJson(stdout), {
    name: "corp",
    url: "https://rk.company.com",
    transport: "https",
  });
});

test("parseHostsBootstrapJson returns null on malformed, empty, or ok:false envelopes", () => {
  assert.equal(parseHostsBootstrapJson(""), null);
  assert.equal(parseHostsBootstrapJson("{not-json"), null);
  assert.equal(parseHostsBootstrapJson("https://hk-box.tail1234.ts.net\n"), null);
  assert.equal(
    parseHostsBootstrapJson(
      JSON.stringify({ ok: false, error: { code: "operational", message: "ssh failed" } }),
    ),
    null,
  );
  assert.equal(parseHostsBootstrapJson(JSON.stringify({ ok: true, result: null })), null);
  assert.equal(
    parseHostsBootstrapJson(JSON.stringify({ ok: true, result: { name: "box", url: "ssh://box" } })),
    null,
  );
  assert.equal(
    parseHostsBootstrapJson(JSON.stringify({ ok: true, result: { name: "", url: "https://a.ts.net" } })),
    null,
  );
});

test("parseHostsBootstrapError extracts error message from ok:false envelope", () => {
  assert.equal(
    parseHostsBootstrapError(
      JSON.stringify({ ok: false, error: { code: "operational", message: "tailscale timed out" } }),
    ),
    "tailscale timed out",
  );
  assert.equal(parseHostsBootstrapError(JSON.stringify({ ok: true, result: {} })), null);
  assert.equal(parseHostsBootstrapError("not json"), null);
});

test("createLineSplitter emits completed lines per chunk and drains on flush", () => {
  const splitter = createLineSplitter();
  assert.deepEqual(splitter.push("connecting to build"), []);
  assert.deepEqual(splitter.push("box…\nSign in at "), ["connecting to buildbox…"]);
  assert.deepEqual(splitter.push("https://login.tailscale.com/a/123\nWaiting"), [
    "Sign in at https://login.tailscale.com/a/123",
  ]);
  assert.deepEqual(splitter.flush(), ["Waiting"]);
  assert.deepEqual(splitter.flush(), []);
});

test("createLineSplitter drops blank lines and handles CRLF", () => {
  const splitter = createLineSplitter();
  assert.deepEqual(splitter.push("a\r\n\r\n  \r\nb\r\n"), ["a", "b"]);
  assert.deepEqual(splitter.flush(), []);
});
