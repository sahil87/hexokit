import assert from "node:assert/strict";
import test from "node:test";
import { CONNECTING_DELAY_MS, connectingAction, connectingPageUrl } from "./connecting";

function decode(url: string): string {
  const prefix = "data:text/html;charset=utf-8,";
  assert.ok(url.startsWith(prefix));
  return decodeURIComponent(url.slice(prefix.length));
}

test("nothing pending hides the overlay", () => {
  assert.deepEqual(connectingAction(null, 10_000), { kind: "hide" });
});

test("a fresh pending load waits out the delay, then shows", () => {
  assert.deepEqual(connectingAction(1000, 1000), { kind: "wait", ms: CONNECTING_DELAY_MS });
  assert.deepEqual(connectingAction(1000, 1150), { kind: "wait", ms: CONNECTING_DELAY_MS - 150 });
  assert.deepEqual(connectingAction(1000, 1000 + CONNECTING_DELAY_MS), { kind: "show" });
  assert.deepEqual(connectingAction(1000, 9000), { kind: "show" });
});

test("the page names the host and its address, with no script", () => {
  const html = decode(connectingPageUrl("buildbox", "http://10.0.0.9:6123"));
  assert.match(html, /Connecting to buildbox…/);
  assert.match(html, /10\.0\.0\.9:6123/);
  assert.match(html, /default-src 'none'/);
  assert.doesNotMatch(html, /<script/i);
  assert.match(html, /-webkit-app-region:drag/);
  assert.match(html, /prefers-reduced-motion/);
});

test("host names are HTML-escaped", () => {
  const html = decode(connectingPageUrl(`<img src=x onerror="a">&'`, "not a url"));
  assert.doesNotMatch(html, /<img/);
  assert.match(html, /&lt;img src=x onerror=&quot;a&quot;&gt;&amp;&#39;/);
  assert.match(html, /<p>not a url<\/p>/);
});
