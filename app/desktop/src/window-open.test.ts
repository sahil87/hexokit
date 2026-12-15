/**
 * node:test suite for the window-open policy (run via `pnpm run test` after
 * compile — the `hosts.test.ts` convention). Compiled output is excluded
 * from packaging via the electron-builder `files` pattern.
 */
import assert from "node:assert/strict";
import test from "node:test";
import {
  guestNavigationAction,
  isEditorDeeplink,
  isHttpUrl,
  parseCanonicalTabUrl,
  resolveHostTabDeeplink,
  validateOpenPath,
  windowOpenAction,
} from "./window-open";
import type { HostList } from "./hosts";

test("https URLs open externally", () => {
  assert.equal(windowOpenAction("https://github.com/sahil87/run-kit/pull/1"), "open-external");
});

test("http URLs open externally", () => {
  assert.equal(windowOpenAction("http://localhost:8080/docs"), "open-external");
});

test("about:blank is denied (the addon-default URL that used to swallow links)", () => {
  assert.equal(windowOpenAction("about:blank"), "deny");
});

test("file: URLs are denied", () => {
  assert.equal(windowOpenAction("file:///etc/passwd"), "deny");
});

test("smb: URLs are denied — arbitrary schemes never reach openExternal", () => {
  assert.equal(windowOpenAction("smb://fileserver/share"), "deny");
});

test("a registered-origin http URL opens externally — no in-window branch exists", () => {
  // The policy takes no origin set at all: a URL on a registered rk server's
  // origin is routed exactly like any other http(s) URL (system browser).
  assert.equal(windowOpenAction("http://100.101.2.3:3000/utils2/rk-dev?x=1"), "open-external");
});

test("isHttpUrl accepts only http/https", () => {
  assert.equal(isHttpUrl("http://host"), true);
  assert.equal(isHttpUrl("https://host"), true);
  assert.equal(isHttpUrl("ftp://host"), false);
  assert.equal(isHttpUrl(""), false);
});

// Editor deeplinks (260801-sm6g): the fixed allowlist mirroring the SPA's
// DEEPLINK_APPS — vscode/cursor/windsurf open externally; everything else
// (including near-miss editor schemes) stays denied.

test("allowlisted editor deeplinks open externally (windowOpenAction)", () => {
  assert.equal(
    windowOpenAction("vscode://vscode-remote/ssh-remote+devbox/home/u/repo"),
    "open-external",
  );
  assert.equal(
    windowOpenAction("cursor://vscode-remote/ssh-remote+devbox/home/u/repo"),
    "open-external",
  );
  assert.equal(
    windowOpenAction("windsurf://vscode-remote/ssh-remote+devbox/home/u/repo"),
    "open-external",
  );
});

test("isEditorDeeplink matches exactly the allowlisted schemes (guardNavigation's gate)", () => {
  assert.equal(isEditorDeeplink("vscode://vscode-remote/ssh-remote+h/p"), true);
  assert.equal(isEditorDeeplink("cursor://vscode-remote/ssh-remote+h/p"), true);
  assert.equal(isEditorDeeplink("windsurf://vscode-remote/ssh-remote+h/p"), true);
  // Near-miss / arbitrary schemes never qualify — allowlist, not pass-through.
  assert.equal(isEditorDeeplink("vscode-insiders://vscode-remote/ssh-remote+h/p"), false);
  assert.equal(isEditorDeeplink("jetbrains-gateway://connect"), false);
  assert.equal(isEditorDeeplink("file:///etc/passwd"), false);
  assert.equal(isEditorDeeplink("https://host"), false);
  assert.equal(isEditorDeeplink(""), false);
});

test("non-allowlisted schemes stay denied — openExternal is never a pass-through", () => {
  assert.equal(windowOpenAction("vscode-insiders://vscode-remote/ssh-remote+h/p"), "deny");
  assert.equal(windowOpenAction("smb://fileserver/share"), "deny");
  assert.equal(windowOpenAction("file:///etc/passwd"), "deny");
});

// Guest (web tile) navigation: a scheme allowlist, NOT the host-origin
// allowlist — guests browse any http(s) in place; every other scheme is
// dropped (never forwarded to openExternal — that forward exists for the
// SPA's own deeplink targets, and a guest is an arbitrary web page).

test("guests navigate http(s) in place", () => {
  assert.equal(guestNavigationAction("https://github.com/sahil87/run-kit"), "allow");
  assert.equal(guestNavigationAction("http://localhost:8080/docs"), "allow");
});

test("guest navigation to a non-http(s) scheme is denied, not forwarded", () => {
  assert.equal(guestNavigationAction("vscode://vscode-remote/ssh-remote+h/p"), "deny");
  assert.equal(guestNavigationAction("mailto:user@example.com"), "deny");
  assert.equal(guestNavigationAction("file:///etc/passwd"), "deny");
  assert.equal(guestNavigationAction("about:blank"), "deny");
  assert.equal(guestNavigationAction("javascript:alert(1)"), "deny");
  assert.equal(guestNavigationAction("smb://fileserver/share"), "deny");
});

test("parseCanonicalTabUrl parses canonical, @N, %40N, #%N, #<surface>, and #web/<n> fragments", () => {
  assert.deepEqual(parseCanonicalTabUrl("https://hk-loom2.tail1234.ts.net/hexokit/12"), {
    origin: "https://hk-loom2.tail1234.ts.net",
    server: "hexokit",
    windowId: "@12",
    path: "/hexokit/12",
  });
  assert.deepEqual(parseCanonicalTabUrl("HTTPS://HK-Loom2.tail1234.ts.net:443/hexokit/%4012#%7"), {
    origin: "https://hk-loom2.tail1234.ts.net",
    server: "hexokit",
    windowId: "@12",
    path: "/hexokit/12#%7",
  });
  assert.deepEqual(parseCanonicalTabUrl("http://127.0.0.1:6123/work/@3#%12"), {
    origin: "http://127.0.0.1:6123",
    server: "work",
    windowId: "@3",
    path: "/work/3#%12",
  });
  for (const surface of ["tty", "code", "gui", "web"]) {
    assert.deepEqual(parseCanonicalTabUrl(`https://hk-loom2.tail1234.ts.net/hexokit/12#${surface}`), {
      origin: "https://hk-loom2.tail1234.ts.net",
      server: "hexokit",
      windowId: "@12",
      path: `/hexokit/12#${surface}`,
    });
  }
  assert.deepEqual(parseCanonicalTabUrl("https://hk-loom2.tail1234.ts.net/hexokit/12#web/2"), {
    origin: "https://hk-loom2.tail1234.ts.net",
    server: "hexokit",
    windowId: "@12",
    path: "/hexokit/12#web/2",
  });
  assert.deepEqual(parseCanonicalTabUrl("https://hk-loom2.tail1234.ts.net/hexokit/12#web/02"), {
    origin: "https://hk-loom2.tail1234.ts.net",
    server: "hexokit",
    windowId: "@12",
    path: "/hexokit/12#web/2",
  });
  assert.deepEqual(parseCanonicalTabUrl("http://127.0.0.1:6123/hexokit/@12#web/16"), {
    origin: "http://127.0.0.1:6123",
    server: "hexokit",
    windowId: "@12",
    path: "/hexokit/12#web/16",
  });
});

test("parseCanonicalTabUrl rejects malformed, query-bearing, and hostile tab URLs", () => {
  const bad = [
    "",
    " https://box.ts.net/hexokit/12",
    "https://user:pass@box.ts.net/hexokit/12",
    "https://box.ts.net/hexokit/12?x=1",
    "https://box.ts.net/hexokit/12?",
    "https://box.ts.net/hexokit",
    "https://box.ts.net/hexokit/12/",
    "https://box.ts.net/hexokit/12/extra",
    "https://box.ts.net/bad.server/12",
    "https://box.ts.net/../12",
    "https://box.ts.net/hexokit%2Fevil/12",
    "https://box.ts.net/hexokit/%254012",
    "https://box.ts.net/hexokit/12#",
    "https://box.ts.net/hexokit/12#foo",
    "https://box.ts.net/hexokit/12#@12",
    "https://box.ts.net/hexokit/12#2",
    "https://box.ts.net/hexokit/12#web/0",
    "https://box.ts.net/hexokit/12#web/17",
    "https://box.ts.net/hexokit/12#web/+2",
    "https://box.ts.net/hexokit/12#tty/1",
    "https://box.ts.net/hexokit/12#code/1",
    "https://box.ts.net/hexokit/12#gui/1",
    "https://box.ts.net/hexokit/12#%7/web",
    "https://box.ts.net/hexokit/12#tty/%7",
    "vscode://vscode-remote/ssh-remote+h/p",
  ];
  for (const input of bad) {
    assert.equal(parseCanonicalTabUrl(input), null, `expected null for ${input}`);
  }
});

test("validateOpenPath accepts safe relative paths and rejects unsafe targets", () => {
  assert.equal(validateOpenPath("/hexokit/12"), "/hexokit/12");
  assert.equal(validateOpenPath("/hexokit/12#web/2"), "/hexokit/12#web/2");
  assert.equal(validateOpenPath("/hexokit/12#%7"), "/hexokit/12#%7");
  assert.equal(validateOpenPath("/hexokit/12?tab=cron"), "/hexokit/12?tab=cron");
  assert.equal(validateOpenPath("/"), "/");

  for (const bad of [
    null,
    undefined,
    123,
    "",
    "hexokit/12",
    "//evil.com/hexokit/12",
    "/\\evil.com",
    "/hexokit/12\n",
    "/hexokit/12 foo",
    "/hexokit/../12",
  ]) {
    assert.equal(validateOpenPath(bad), null, `expected null for ${String(bad)}`);
  }
});

test("resolveHostTabDeeplink matches registered hosts by url or canonicalUrl (active wins)", () => {
  const list: HostList = {
    version: 1,
    activeId: "h2",
    hosts: [
      {
        id: "h1",
        name: "local",
        url: "http://127.0.0.1:6123",
        canonicalUrl: "https://hk-loom1.tail1234.ts.net",
      },
      {
        id: "h2",
        name: "loom2",
        url: "http://127.0.0.1:6223",
        canonicalUrl: "https://hk-loom2.tail1234.ts.net",
      },
      {
        id: "h3",
        name: "loom2-dup",
        url: "https://hk-loom2.tail1234.ts.net",
      },
    ],
  };

  assert.deepEqual(
    resolveHostTabDeeplink("https://hk-loom1.tail1234.ts.net/hexokit/12#%7", list),
    { hostId: "h1", path: "/hexokit/12#%7" },
  );
  assert.deepEqual(
    resolveHostTabDeeplink("https://hk-loom1.tail1234.ts.net/hexokit/12#web/2", list),
    { hostId: "h1", path: "/hexokit/12#web/2" },
  );
  assert.deepEqual(
    resolveHostTabDeeplink("https://hk-loom2.tail1234.ts.net/work/@5", list),
    { hostId: "h2", path: "/work/5" },
  );
  assert.deepEqual(
    resolveHostTabDeeplink("http://127.0.0.1:6123/hexokit/12", list),
    { hostId: "h1", path: "/hexokit/12" },
  );
  assert.equal(
    resolveHostTabDeeplink("https://unregistered.tail1234.ts.net/hexokit/12", list),
    null,
  );
  assert.equal(
    resolveHostTabDeeplink("https://hk-loom2.tail1234.ts.net/board/conductors", list),
    null,
  );
});
