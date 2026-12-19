/**
 * node:test suite for the host-list store (run via `pnpm run test` after
 * compile — Node's built-in runner keeps app/desktop at exactly three
 * devDependencies). Compiled output is excluded from packaging via the
 * electron-builder `files` pattern.
 */
import assert from "node:assert/strict";
import test from "node:test";
import { mkdtempSync, readdirSync, readFileSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import {
  addHost,
  canAutoSwitchHostUrl,
  findHostByIdentity,
  findHostByOrigin,
  hostInfos,
  isDirectRemoteEntry,
  isHostAccentHex,
  isTsnetOrigin,
  loadHosts,
  mergeSettingsTabIntoRoute,
  migrateHostUrl,
  moveHost,
  normalizeOrigin,
  refreshCachedHostName,
  removeHost,
  resolveActiveHost,
  saveHosts,
  setActiveHost,
  setHostAccentColor,
  setHostCanonicalUrl,
  setHostLastPath,
  setHostName,
  setHostUrl,
  syncHostsWithYaml,
} from "./hosts";
import { loadHostsYaml, saveHostsYaml } from "./hosts-yaml";

function tmpDataDir(): string {
  return mkdtempSync(join(tmpdir(), "rk-desktop-hosts-"));
}

test("normalizeOrigin strips path/query and lowercases scheme+host", () => {
  const result = normalizeOrigin("HTTP://Host:3000/some/path?x=1");
  assert.deepEqual(result, { ok: true, origin: "http://host:3000" });
});

test("normalizeOrigin accepts https and preserves explicit ports", () => {
  const result = normalizeOrigin("https://100.101.2.3:8443");
  assert.deepEqual(result, { ok: true, origin: "https://100.101.2.3:8443" });
});

test("normalizeOrigin rejects non-http(s) schemes", () => {
  const result = normalizeOrigin("ftp://host");
  assert.equal(result.ok, false);
});

test("normalizeOrigin rejects garbage input", () => {
  const result = normalizeOrigin("not a url");
  assert.equal(result.ok, false);
});

test("loadHosts returns an empty list for a missing file", () => {
  const dir = tmpDataDir();
  assert.deepEqual(loadHosts(dir), { version: 1, activeId: null, hosts: [] });
});

test("loadHosts returns an empty list for corrupt JSON", () => {
  const dir = tmpDataDir();
  writeFileSync(join(dir, "hosts.json"), "{ not json !!", "utf8");
  assert.deepEqual(loadHosts(dir), { version: 1, activeId: null, hosts: [] });
});

test("loadHosts returns an empty list for wrong-shape JSON", () => {
  const dir = tmpDataDir();
  writeFileSync(join(dir, "hosts.json"), JSON.stringify({ version: 2, hosts: "nope" }), "utf8");
  assert.deepEqual(loadHosts(dir), { version: 1, activeId: null, hosts: [] });
});

test("loadHosts never reads the pre-rename servers.json (no migration, no fallback)", () => {
  const dir = tmpDataDir();
  const legacy = {
    version: 1,
    activeId: "s1",
    servers: [{ id: "s1", name: "one", url: "http://one:1" }],
  };
  writeFileSync(join(dir, "servers.json"), JSON.stringify(legacy), "utf8");
  const before = readFileSync(join(dir, "servers.json"), "utf8");
  assert.deepEqual(loadHosts(dir), { version: 1, activeId: null, hosts: [] });
  // The old file is left on disk untouched — never read, never deleted.
  assert.equal(readFileSync(join(dir, "servers.json"), "utf8"), before);
});

test("addHost normalizes, persists, sets active, and round-trips through load", () => {
  const dir = tmpDataDir();
  const result = addHost(dir, "studio-mac", "http://100.101.2.3:3000/dashboard");
  assert.equal(result.ok, true);
  if (!result.ok) return;
  assert.equal(result.host.url, "http://100.101.2.3:3000");
  assert.equal(result.list.activeId, result.host.id);

  const loaded = loadHosts(dir);
  assert.deepEqual(loaded, result.list);
});

test("addHost with an invalid URL persists nothing", () => {
  const dir = tmpDataDir();
  const result = addHost(dir, "bad", "ftp://host");
  assert.equal(result.ok, false);
  assert.deepEqual(loadHosts(dir), { version: 1, activeId: null, hosts: [] });
});

test("addHost falls back to the origin as display name when name is blank", () => {
  const dir = tmpDataDir();
  const result = addHost(dir, "   ", "http://localhost:3000");
  assert.equal(result.ok, true);
  if (!result.ok) return;
  assert.equal(result.host.name, "http://localhost:3000");
});

test("saveHosts writes atomically to hosts.json and leaves no tmp files behind", () => {
  const dir = tmpDataDir();
  saveHosts(dir, { version: 1, activeId: null, hosts: [] });
  assert.deepEqual(readdirSync(dir), ["hosts.json"]);
  const raw: unknown = JSON.parse(readFileSync(join(dir, "hosts.json"), "utf8"));
  assert.deepEqual(raw, { version: 1, activeId: null, hosts: [] });
});

test("removeHost of the active entry activates the first remaining", () => {
  const dir = tmpDataDir();
  const a = addHost(dir, "a", "http://a:1");
  const b = addHost(dir, "b", "http://b:2");
  assert.equal(a.ok && b.ok, true);
  if (!a.ok || !b.ok) return;

  const next = removeHost(dir, b.host.id); // b was active (added last)
  assert.equal(next.activeId, a.host.id);
  assert.equal(next.hosts.length, 1);
});

test("removeHost of the last entry empties the list (welcome route)", () => {
  const dir = tmpDataDir();
  const a = addHost(dir, "a", "http://a:1");
  assert.equal(a.ok, true);
  if (!a.ok) return;

  const next = removeHost(dir, a.host.id);
  assert.deepEqual(next, { version: 1, activeId: null, hosts: [] });
});

test("setActiveHost switches active; unknown ids are a no-op", () => {
  const dir = tmpDataDir();
  const a = addHost(dir, "a", "http://a:1");
  const b = addHost(dir, "b", "http://b:2");
  assert.equal(a.ok && b.ok, true);
  if (!a.ok || !b.ok) return;

  assert.equal(setActiveHost(dir, a.host.id).activeId, a.host.id);
  assert.equal(setActiveHost(dir, "nope").activeId, a.host.id);
});

test("loadHosts keeps a pre-lastPath file unchanged (no field added, no entry dropped)", () => {
  const dir = tmpDataDir();
  const stored = {
    version: 1,
    activeId: "h1",
    hosts: [{ id: "h1", name: "one", url: "http://one:1" }],
  };
  writeFileSync(join(dir, "hosts.json"), JSON.stringify(stored), "utf8");
  assert.deepEqual(loadHosts(dir), stored);
});

test("loadHosts keeps a string lastPath", () => {
  const dir = tmpDataDir();
  const stored = {
    version: 1,
    activeId: "h1",
    hosts: [{ id: "h1", name: "one", url: "http://one:1", lastPath: "/board/main" }],
  };
  writeFileSync(join(dir, "hosts.json"), JSON.stringify(stored), "utf8");
  assert.deepEqual(loadHosts(dir), stored);
});

test("loadHosts drops a wrong-typed lastPath but keeps the entry and the list", () => {
  const dir = tmpDataDir();
  const stored = {
    version: 1,
    activeId: "h1",
    hosts: [
      { id: "h1", name: "one", url: "http://one:1", lastPath: 42 },
      { id: "h2", name: "two", url: "http://two:2", lastPath: "/w" },
    ],
  };
  writeFileSync(join(dir, "hosts.json"), JSON.stringify(stored), "utf8");
  assert.deepEqual(loadHosts(dir), {
    version: 1,
    activeId: "h1",
    hosts: [
      { id: "h1", name: "one", url: "http://one:1" },
      { id: "h2", name: "two", url: "http://two:2", lastPath: "/w" },
    ],
  });
});

test("setHostLastPath sets, overwrites, and round-trips through load", () => {
  const dir = tmpDataDir();
  const a = addHost(dir, "a", "http://a:1");
  assert.equal(a.ok, true);
  if (!a.ok) return;

  setHostLastPath(dir, a.host.id, "/s1/w1");
  const next = setHostLastPath(dir, a.host.id, "/board/b?x=1");
  assert.equal(next.hosts[0].lastPath, "/board/b?x=1");
  assert.deepEqual(loadHosts(dir), next);
  assert.deepEqual(loadHosts(dir).hosts[0], {
    id: a.host.id,
    name: "a",
    url: "http://a:1",
    lastPath: "/board/b?x=1",
  });
});

test("setHostLastPath with an unknown id writes nothing", () => {
  const dir = tmpDataDir();
  const a = addHost(dir, "a", "http://a:1");
  assert.equal(a.ok, true);
  if (!a.ok) return;

  const before = readFileSync(join(dir, "hosts.json"), "utf8");
  const result = setHostLastPath(dir, "nope", "/x");
  assert.deepEqual(result, a.list);
  assert.equal(readFileSync(join(dir, "hosts.json"), "utf8"), before);
});

test("setHostLastPath with an unchanged value writes nothing", () => {
  const dir = tmpDataDir();
  const a = addHost(dir, "a", "http://a:1");
  assert.equal(a.ok, true);
  if (!a.ok) return;

  const first = setHostLastPath(dir, a.host.id, "/w");
  const before = readFileSync(join(dir, "hosts.json"), "utf8");
  const again = setHostLastPath(dir, a.host.id, "/w");
  assert.deepEqual(again, first);
  assert.equal(readFileSync(join(dir, "hosts.json"), "utf8"), before);
});

test("setHostUrl re-points the origin, drops lastPath, and round-trips", () => {
  const dir = tmpDataDir();
  const a = addHost(dir, "a", "http://a:1");
  assert.equal(a.ok, true);
  if (!a.ok) return;
  setHostLastPath(dir, a.host.id, "/w");

  const next = setHostUrl(dir, a.host.id, "http://new:4100");
  assert.equal(next.hosts[0].url, "http://new:4100");
  assert.equal("lastPath" in next.hosts[0], false);
  assert.deepEqual(loadHosts(dir), next);
});

test("setHostUrl leaves other fields, other entries, and the list order untouched", () => {
  const dir = tmpDataDir();
  const a = addHost(dir, "a", "http://a:1");
  const b = addHost(dir, "b", "http://b:2");
  assert.equal(a.ok && b.ok, true);
  if (!a.ok || !b.ok) return;
  setHostAccentColor(dir, a.host.id, "#ff0044");

  const before = loadHosts(dir);
  const next = setHostUrl(dir, a.host.id, "http://new:4100");
  assert.deepEqual(next.hosts, [
    { ...before.hosts[0], url: "http://new:4100" },
    before.hosts[1],
  ]);
  assert.equal(next.activeId, before.activeId);
});

test("setHostUrl with an unknown id or the unchanged origin writes nothing", () => {
  const dir = tmpDataDir();
  const a = addHost(dir, "a", "http://a:1");
  assert.equal(a.ok, true);
  if (!a.ok) return;

  const before = readFileSync(join(dir, "hosts.json"), "utf8");
  assert.deepEqual(setHostUrl(dir, "nope", "http://x:1"), a.list);
  assert.deepEqual(setHostUrl(dir, a.host.id, "http://a:1"), a.list);
  assert.equal(readFileSync(join(dir, "hosts.json"), "utf8"), before);
});

test("setHostName renames, trims, and round-trips through load", () => {
  const dir = tmpDataDir();
  const a = addHost(dir, "a", "http://a:1");
  assert.equal(a.ok, true);
  if (!a.ok) return;

  const next = setHostName(dir, a.host.id, "  studio  ");
  assert.equal(next.hosts[0].name, "studio");
  assert.deepEqual(loadHosts(dir), next);
});

test("setHostName leaves every other field and the list order untouched", () => {
  const dir = tmpDataDir();
  const a = addHost(dir, "a", "http://a:1");
  const b = addHost(dir, "b", "http://b:2");
  assert.equal(a.ok && b.ok, true);
  if (!a.ok || !b.ok) return;
  setHostLastPath(dir, a.host.id, "/w");
  setHostAccentColor(dir, a.host.id, "#ff0044");

  const before = loadHosts(dir);
  const next = setHostName(dir, a.host.id, "renamed");
  assert.deepEqual(next.hosts, [
    { ...before.hosts[0], name: "renamed" },
    before.hosts[1],
  ]);
  assert.equal(next.activeId, before.activeId);
});

test("setHostName with an unknown id writes nothing", () => {
  const dir = tmpDataDir();
  const a = addHost(dir, "a", "http://a:1");
  assert.equal(a.ok, true);
  if (!a.ok) return;

  const before = readFileSync(join(dir, "hosts.json"), "utf8");
  const result = setHostName(dir, "nope", "x");
  assert.deepEqual(result, a.list);
  assert.equal(readFileSync(join(dir, "hosts.json"), "utf8"), before);
});

test("setHostName with the unchanged name writes nothing", () => {
  const dir = tmpDataDir();
  const a = addHost(dir, "a", "http://a:1");
  assert.equal(a.ok, true);
  if (!a.ok) return;

  const before = readFileSync(join(dir, "hosts.json"), "utf8");
  const again = setHostName(dir, a.host.id, " a ");
  assert.deepEqual(again, a.list);
  assert.equal(readFileSync(join(dir, "hosts.json"), "utf8"), before);
});

test("setHostName with an empty or whitespace-only name keeps the current name", () => {
  const dir = tmpDataDir();
  const a = addHost(dir, "a", "http://a:1");
  assert.equal(a.ok, true);
  if (!a.ok) return;

  const before = readFileSync(join(dir, "hosts.json"), "utf8");
  assert.deepEqual(setHostName(dir, a.host.id, ""), a.list);
  assert.deepEqual(setHostName(dir, a.host.id, "   "), a.list);
  assert.equal(readFileSync(join(dir, "hosts.json"), "utf8"), before);
});

test("findHostByOrigin prefers the active entry among same-origin duplicates", () => {
  const first = { id: "h1", name: "one", url: "http://a:1" };
  const second = { id: "h2", name: "two", url: "http://a:1" };
  assert.equal(
    findHostByOrigin({ version: 1, activeId: "h2", hosts: [first, second] }, "http://a:1"),
    second,
  );
});

test("findHostByOrigin falls back to the first match when the active entry has another origin", () => {
  const first = { id: "h1", name: "one", url: "http://a:1" };
  const second = { id: "h2", name: "two", url: "http://a:1" };
  const other = { id: "h3", name: "three", url: "http://b:2" };
  assert.equal(
    findHostByOrigin(
      { version: 1, activeId: "h3", hosts: [first, second, other] },
      "http://a:1",
    ),
    first,
  );
});

test("findHostByOrigin returns null when no entry matches the origin", () => {
  const one = { id: "h1", name: "one", url: "http://a:1" };
  assert.equal(
    findHostByOrigin({ version: 1, activeId: "h1", hosts: [one] }, "http://b:2"),
    null,
  );
});

test("resolveActiveHost: active entry, dangling-id fallback to first, null when empty", () => {
  const one = { id: "h1", name: "one", url: "http://one:1" };
  const two = { id: "h2", name: "two", url: "http://two:2" };
  assert.equal(
    resolveActiveHost({ version: 1, activeId: "h2", hosts: [one, two] }),
    two,
  );
  assert.equal(
    resolveActiveHost({ version: 1, activeId: "gone", hosts: [one, two] }),
    one,
  );
  assert.equal(resolveActiveHost({ version: 1, activeId: null, hosts: [] }), null);
});

test("hostInfos flags the active entry", () => {
  const one = { id: "h1", name: "one", url: "http://one:1" };
  const two = { id: "h2", name: "two", url: "http://two:2" };
  assert.deepEqual(hostInfos({ version: 1, activeId: "h2", hosts: [one, two] }), [
    { id: "h1", name: "one", url: "http://one:1", active: false },
    { id: "h2", name: "two", url: "http://two:2", active: true },
  ]);
});

test("hostInfos marks the first host active when activeId dangles", () => {
  const one = { id: "h1", name: "one", url: "http://one:1" };
  const two = { id: "h2", name: "two", url: "http://two:2" };
  const infos = hostInfos({ version: 1, activeId: "gone", hosts: [one, two] });
  assert.deepEqual(
    infos.map((h) => h.active),
    [true, false],
  );
});

test("hostInfos of an empty list is empty", () => {
  assert.deepEqual(hostInfos({ version: 1, activeId: null, hosts: [] }), []);
});

test("loadHosts silently drops legacy remote-tagged SSH tunnel entries and falls back activeId", () => {
  const dir = tmpDataDir();
  const stored = {
    version: 1,
    activeId: "old",
    hosts: [
      { id: "local", name: "mac", url: "http://127.0.0.1:6123" },
      { id: "old", name: "box", url: "http://127.0.0.1:3100", remote: "box" },
      { id: "peer", name: "loom2", url: "https://hk-loom2.tail1234.ts.net" },
    ],
  };
  writeFileSync(join(dir, "hosts.json"), JSON.stringify(stored), "utf8");
  const loaded = loadHosts(dir);
  assert.deepEqual(loaded, {
    version: 1,
    activeId: "local",
    hosts: [
      { id: "local", name: "mac", url: "http://127.0.0.1:6123" },
      { id: "peer", name: "loom2", url: "https://hk-loom2.tail1234.ts.net" },
    ],
  });
});

test("loadHosts clears activeId to null when all entries were legacy remote-tagged", () => {
  const dir = tmpDataDir();
  const stored = {
    version: 1,
    activeId: "old",
    hosts: [{ id: "old", name: "box", url: "http://127.0.0.1:3100", remote: "box" }],
  };
  writeFileSync(join(dir, "hosts.json"), JSON.stringify(stored), "utf8");
  assert.deepEqual(loadHosts(dir), { version: 1, activeId: null, hosts: [] });
});

test("loadHosts ignores wrong-typed or empty remote field without dropping entry", () => {
  const dir = tmpDataDir();
  const stored = {
    version: 1,
    activeId: "a",
    hosts: [
      { id: "a", name: "bad", url: "http://h:1", remote: 42 },
      { id: "b", name: "empty", url: "http://h:2", remote: "   " },
    ],
  };
  writeFileSync(join(dir, "hosts.json"), JSON.stringify(stored), "utf8");
  const loaded = loadHosts(dir);
  assert.equal(loaded.hosts.length, 2);
  assert.equal("remote" in loaded.hosts[0], false);
  assert.equal("remote" in loaded.hosts[1], false);
});

test("loadHosts keeps a pre-remote file unchanged (schema still version 1)", () => {
  const dir = tmpDataDir();
  const stored = {
    version: 1,
    activeId: "a",
    hosts: [{ id: "a", name: "old", url: "http://h:1" }],
  };
  writeFileSync(join(dir, "hosts.json"), JSON.stringify(stored), "utf8");
  const loaded = loadHosts(dir);
  assert.equal(loaded.version, 1);
  assert.equal(loaded.hosts.length, 1);
});

test("loadHosts keeps a string accentColor and drops a wrong-typed one (schema still version 1)", () => {
  const dir = tmpDataDir();
  const stored = {
    version: 1,
    activeId: "a",
    hosts: [
      { id: "a", name: "bad", url: "http://h:1", accentColor: 42 },
      { id: "b", name: "good", url: "http://h:2", accentColor: "#8b7ff0" },
      { id: "c", name: "plain", url: "http://h:3" },
    ],
  };
  writeFileSync(join(dir, "hosts.json"), JSON.stringify(stored), "utf8");
  const loaded = loadHosts(dir);
  assert.equal(loaded.version, 1);
  assert.equal(loaded.hosts.length, 3);
  assert.equal("accentColor" in loaded.hosts[0], false);
  assert.equal(loaded.hosts[1].accentColor, "#8b7ff0");
  assert.equal("accentColor" in loaded.hosts[2], false);
});

test("setHostAccentColor sets, overwrites, and round-trips through load", () => {
  const dir = tmpDataDir();
  const a = addHost(dir, "a", "http://a:1");
  const b = addHost(dir, "b", "http://b:2");
  assert.equal(a.ok && b.ok, true);
  if (!a.ok || !b.ok) return;

  setHostAccentColor(dir, a.host.id, "#8b7ff0");
  const next = setHostAccentColor(dir, a.host.id, "#4a4468");
  assert.equal(next.hosts[0].accentColor, "#4a4468");
  // Only the target entry is patched.
  assert.equal("accentColor" in next.hosts[1], false);
  assert.deepEqual(loadHosts(dir), next);
});

test("setHostAccentColor with an unknown id writes nothing", () => {
  const dir = tmpDataDir();
  const a = addHost(dir, "a", "http://a:1");
  assert.equal(a.ok, true);
  if (!a.ok) return;

  const before = readFileSync(join(dir, "hosts.json"), "utf8");
  const result = setHostAccentColor(dir, "nope", "#8b7ff0");
  assert.deepEqual(result, a.list);
  assert.equal(readFileSync(join(dir, "hosts.json"), "utf8"), before);
});

test("setHostAccentColor with an unchanged value writes nothing", () => {
  const dir = tmpDataDir();
  const a = addHost(dir, "a", "http://a:1");
  assert.equal(a.ok, true);
  if (!a.ok) return;

  const first = setHostAccentColor(dir, a.host.id, "#8b7ff0");
  const before = readFileSync(join(dir, "hosts.json"), "utf8");
  const again = setHostAccentColor(dir, a.host.id, "#8b7ff0");
  assert.deepEqual(again, first);
  assert.equal(readFileSync(join(dir, "hosts.json"), "utf8"), before);
});

test("moveHost reorders by id and leaves activeId untouched", () => {
  const dir = tmpDataDir();
  const a = addHost(dir, "a", "http://a:1");
  assert.equal(a.ok, true);
  if (!a.ok) return;
  const b = addHost(dir, "b", "http://b:2");
  const c = addHost(dir, "c", "http://c:3");
  assert.equal(b.ok && c.ok, true);
  if (!b.ok || !c.ok) return;

  const next = moveHost(dir, c.host.id, 0);
  assert.deepEqual(
    next.hosts.map((h) => h.id),
    [c.host.id, a.host.id, b.host.id],
  );
  assert.equal(next.activeId, c.host.id); // c was active (added last)
  assert.deepEqual(loadHosts(dir), next);
});

test("moveHost clamps an out-of-range target index", () => {
  const dir = tmpDataDir();
  const a = addHost(dir, "a", "http://a:1");
  const b = addHost(dir, "b", "http://b:2");
  const c = addHost(dir, "c", "http://c:3");
  assert.equal(a.ok && b.ok && c.ok, true);
  if (!a.ok || !b.ok || !c.ok) return;

  const next = moveHost(dir, a.host.id, 5);
  assert.deepEqual(
    next.hosts.map((h) => h.id),
    [b.host.id, c.host.id, a.host.id],
  );
});

test("moveHost with an unknown id or a same-index move writes nothing", () => {
  const dir = tmpDataDir();
  const a = addHost(dir, "a", "http://a:1");
  const b = addHost(dir, "b", "http://b:2");
  assert.equal(a.ok && b.ok, true);
  if (!a.ok || !b.ok) return;

  const before = readFileSync(join(dir, "hosts.json"), "utf8");
  assert.deepEqual(moveHost(dir, "nope", 0).hosts, b.list.hosts);
  assert.equal(readFileSync(join(dir, "hosts.json"), "utf8"), before);
  assert.deepEqual(moveHost(dir, a.host.id, 0).hosts, b.list.hosts);
  assert.equal(readFileSync(join(dir, "hosts.json"), "utf8"), before);
});

test("isHostAccentHex accepts exactly the strict #RGB/#RRGGBB/#RRGGBBAA shapes", () => {
  for (const good of ["#fff", "#8b7ff0", "#8B7FF0", "#8b7ff0cc"]) {
    assert.equal(isHostAccentHex(good), true, good);
  }
  for (const bad of [
    "",
    "8b7ff0",
    "#8b7f",
    "#8b7ff", // 5 digits
    "#8b7ff0c", // 7 digits
    "#gggggg",
    " #8b7ff0",
    "#8b7ff0 ",
    "javascript:alert(1)",
    "rgb(1,2,3)",
  ]) {
    assert.equal(isHostAccentHex(bad), false, bad);
  }
});

test("hostInfos carries accentColor when the entry has one (and never fills waiting)", () => {
  const colored = { id: "h1", name: "one", url: "http://one:1", accentColor: "#8b7ff0" };
  const plain = { id: "h2", name: "two", url: "http://two:2" };
  const infos = hostInfos({ version: 1, activeId: "h1", hosts: [colored, plain] });
  assert.deepEqual(infos, [
    { id: "h1", name: "one", url: "http://one:1", active: true, accentColor: "#8b7ff0" },
    { id: "h2", name: "two", url: "http://two:2", active: false },
  ]);
  for (const info of infos) assert.equal("waiting" in info, false);
});

test("tolerant parse for canonicalUrl and hostsYamlSeeded + hostInfos projection of canonicalUrl", () => {
  const dir = tmpDataDir();
  saveHosts(dir, {
    version: 1,
    activeId: "h1",
    hostsYamlSeeded: true,
    hosts: [
      {
        id: "h1",
        name: "mac",
        url: "http://127.0.0.1:6123",
        canonicalUrl: "https://hk-mac.tail1234.ts.net",
      },
    ],
  });
  const loaded = loadHosts(dir);
  assert.equal(loaded.hostsYamlSeeded, true);
  assert.equal(loaded.hosts[0].canonicalUrl, "https://hk-mac.tail1234.ts.net");
  assert.deepEqual(hostInfos(loaded), [
    {
      id: "h1",
      name: "mac",
      url: "http://127.0.0.1:6123",
      active: true,
      canonicalUrl: "https://hk-mac.tail1234.ts.net",
    },
  ]);

  // Wrong types for optional fields are dropped without failing the file.
  writeFileSync(
    join(dir, "hosts.json"),
    JSON.stringify({
      version: 1,
      activeId: "h1",
      hostsYamlSeeded: "yes",
      hosts: [{ id: "h1", name: "mac", url: "http://127.0.0.1:6123", canonicalUrl: 123 }],
    }),
    "utf8",
  );
  const tolerated = loadHosts(dir);
  assert.equal("hostsYamlSeeded" in tolerated, false);
  assert.equal("canonicalUrl" in tolerated.hosts[0], false);
});

test("isDirectRemoteEntry excludes loopback entries", () => {
  assert.equal(
    isDirectRemoteEntry({ id: "1", name: "local", url: "http://127.0.0.1:6123" }),
    false,
  );
  assert.equal(
    isDirectRemoteEntry({ id: "2", name: "local2", url: "http://localhost:6123" }),
    false,
  );
  assert.equal(
    isDirectRemoteEntry({ id: "3", name: "local6", url: "http://[::1]:6123" }),
    false,
  );
  assert.equal(
    isDirectRemoteEntry({ id: "5", name: "peer", url: "https://hk-loom2.tail1234.ts.net" }),
    true,
  );
});

test("findHostByIdentity matches origin or canonicalUrl across stored url and canonicalUrl", () => {
  const local = {
    id: "local-1",
    name: "macbook",
    url: "http://127.0.0.1:6123",
    canonicalUrl: "https://hk-macbook.tail1234.ts.net",
  };
  const peer = {
    id: "peer-1",
    name: "loom2",
    url: "https://hk-loom2.tail1234.ts.net",
  };
  const list = { version: 1 as const, activeId: "local-1", hosts: [local, peer] };

  assert.equal(findHostByIdentity(list, "HTTPS://HK-MACBOOK.tail1234.ts.net:443/"), local);
  assert.equal(
    findHostByIdentity(list, "http://10.0.0.5:6123", "https://hk-macbook.tail1234.ts.net"),
    local,
  );
  assert.equal(findHostByIdentity(list, "https://hk-loom2.tail1234.ts.net"), peer);
  assert.equal(findHostByIdentity(list, "https://hk-other.tail1234.ts.net"), null);
});

test("syncHostsWithYaml first-launch upgrade seed preserves loopback, metadata, and merges canonicalUrl", () => {
  const dir = tmpDataDir();
  const yamlPath = join(dir, "config", "hosts.yaml");
  saveHosts(dir, {
    version: 1,
    activeId: "direct-1",
    hosts: [
      {
        id: "local-1",
        name: "macbook",
        url: "http://127.0.0.1:6123",
        canonicalUrl: "https://hk-macbook.tail1234.ts.net",
      },
      {
        id: "direct-1",
        name: "Loom 2",
        url: "https://hk-loom2.tail1234.ts.net",
        lastPath: "/work/@1",
        accentColor: "#8b7ff0",
      },
    ],
  });
  saveHostsYaml(yamlPath, {
    version: 1,
    hosts: [
      {
        name: "self-dup",
        url: "https://hk-macbook.tail1234.ts.net",
      },
      {
        name: "box3",
        url: "https://hk-box3.tail1234.ts.net",
        canonical_url: "https://hk-box3.tail1234.ts.net",
      },
    ],
  });

  const synced = syncHostsWithYaml(dir, yamlPath);
  assert.equal(synced.yamlError, undefined);
  assert.equal(synced.changed, true);
  assert.deepEqual(synced.removedIds, []);
  assert.equal(synced.list.hostsYamlSeeded, true);
  assert.equal(synced.list.activeId, "direct-1");

  // Loopback, direct-1 (with metadata), and imported box3 — self-dup skipped.
  assert.equal(synced.list.hosts.length, 3);
  assert.equal(synced.list.hosts[0].id, "local-1");
  assert.deepEqual(synced.list.hosts[1], {
    id: "direct-1",
    name: "Loom 2",
    url: "https://hk-loom2.tail1234.ts.net",
    lastPath: "/work/@1",
    accentColor: "#8b7ff0",
  });
  assert.equal(synced.list.hosts[2].name, "box3");
  assert.equal(synced.list.hosts[2].url, "https://hk-box3.tail1234.ts.net");
  assert.equal(synced.list.hosts[2].canonicalUrl, "https://hk-box3.tail1234.ts.net");

  // hosts.yaml gained loom-2 (sanitized) and never gained loopback entries.
  const yamlAfter = loadHostsYaml(yamlPath);
  assert.equal(yamlAfter.ok, true);
  if (!yamlAfter.ok) return;
  assert.deepEqual(yamlAfter.file.hosts, [
    { name: "self-dup", url: "https://hk-macbook.tail1234.ts.net" },
    {
      name: "box3",
      url: "https://hk-box3.tail1234.ts.net",
      canonical_url: "https://hk-box3.tail1234.ts.net",
    },
    { name: "loom-2", url: "https://hk-loom2.tail1234.ts.net" },
  ]);
});

test("syncHostsWithYaml subsequent sync reconciles external rename, URL update via canonical_url, add, and remove", () => {
  const dir = tmpDataDir();
  const yamlPath = join(dir, "config", "hosts.yaml");
  saveHosts(dir, {
    version: 1,
    activeId: "u1",
    hostsYamlSeeded: true,
    hosts: [
      {
        id: "local-1",
        name: "mac",
        url: "http://127.0.0.1:6123",
        canonicalUrl: "https://hk-mac.tail1234.ts.net",
      },
      {
        id: "u1",
        name: "loom2",
        url: "https://hk-loom2.tail1234.ts.net",
        lastPath: "/work/@1",
        accentColor: "#8b7ff0",
        canonicalUrl: "https://hk-loom2.tail1234.ts.net",
      },
      {
        id: "u2",
        name: "gone",
        url: "https://hk-gone.tail1234.ts.net",
      },
      {
        id: "u3",
        name: "moved",
        url: "http://100.100.1.2:6123",
        lastPath: "/old",
        accentColor: "#22c55e",
        canonicalUrl: "https://hk-moved.tail1234.ts.net",
      },
    ],
  });
  saveHostsYaml(yamlPath, {
    version: 1,
    hosts: [
      {
        name: "buildbox",
        url: "https://hk-loom2.tail1234.ts.net",
        canonical_url: "https://hk-loom2.tail1234.ts.net",
      },
      {
        name: "moved_renamed",
        url: "https://hk-moved.tail1234.ts.net",
        canonical_url: "https://hk-moved.tail1234.ts.net",
      },
      {
        name: "fresh",
        url: "https://hk-fresh.tail1234.ts.net",
      },
      {
        name: "self-ts",
        url: "https://hk-mac.tail1234.ts.net",
      },
    ],
  });

  const res = syncHostsWithYaml(dir, yamlPath);
  assert.equal(res.changed, true);
  assert.deepEqual(res.removedIds, ["u2"]);
  assert.equal(res.list.activeId, "u1");
  assert.equal(res.list.hosts.length, 4);

  // u1 renamed in place keeping id, accentColor, and lastPath.
  assert.deepEqual(res.list.hosts[1], {
    id: "u1",
    name: "buildbox",
    url: "https://hk-loom2.tail1234.ts.net",
    lastPath: "/work/@1",
    accentColor: "#8b7ff0",
    canonicalUrl: "https://hk-loom2.tail1234.ts.net",
  });
  // u3 matched via canonical_url fallback: keeps id, accentColor, and lastPath, updates url/name.
  assert.deepEqual(res.list.hosts[2], {
    id: "u3",
    name: "moved_renamed",
    url: "https://hk-moved.tail1234.ts.net",
    lastPath: "/old",
    accentColor: "#22c55e",
    canonicalUrl: "https://hk-moved.tail1234.ts.net",
  });
  // fresh appended; self-ts skipped.
  assert.equal(res.list.hosts[3].name, "fresh");
  assert.equal(res.list.hosts[3].url, "https://hk-fresh.tail1234.ts.net");
});

test("syncHostsWithYaml fails soft on corrupt hosts.yaml and suppresses no-op writes", () => {
  const dir = tmpDataDir();
  const yamlPath = join(dir, "config", "hosts.yaml");
  saveHostsYaml(yamlPath, {
    version: 1,
    hosts: [{ name: "loom2", url: "https://hk-loom2.tail1234.ts.net" }],
  });
  saveHosts(dir, {
    version: 1,
    activeId: "u1",
    hostsYamlSeeded: true,
    hosts: [{ id: "u1", name: "loom2", url: "https://hk-loom2.tail1234.ts.net" }],
  });

  // No-op sync: hosts.json must not be rewritten (verify via sentinel whitespace).
  const beforeJson = readFileSync(join(dir, "hosts.json"), "utf8") + "   \n";
  writeFileSync(join(dir, "hosts.json"), beforeJson, "utf8");
  const noop = syncHostsWithYaml(dir, yamlPath);
  assert.equal(noop.changed, false);
  assert.equal(readFileSync(join(dir, "hosts.json"), "utf8"), beforeJson);

  // Corrupt YAML: fail soft and leave both files untouched.
  const corruptYaml = "version: 2\nhosts: []\n";
  writeFileSync(yamlPath, corruptYaml, "utf8");
  const bad = syncHostsWithYaml(dir, yamlPath);
  assert.equal(bad.changed, false);
  assert.deepEqual(bad.removedIds, []);
  assert.equal(typeof bad.yamlError, "string");
  assert.equal(readFileSync(yamlPath, "utf8"), corruptYaml);
  assert.equal(readFileSync(join(dir, "hosts.json"), "utf8"), beforeJson);
});

test("addHost, removeHost, setHostName, setHostUrl, and setHostCanonicalUrl align with hosts.yaml", () => {
  const dir = tmpDataDir();
  const yamlPath = join(dir, "config", "hosts.yaml");

  // Loopback entry stays out of hosts.yaml.
  const local = addHost(dir, "mac", "http://127.0.0.1:6123", {
    canonicalUrl: "https://hk-mac.tail1234.ts.net",
    yamlPath,
  });
  assert.equal(local.ok, true);
  if (!local.ok) return;

  // Direct remote writes to hosts.yaml with setActive: false preserving activeId.
  const peer = addHost(dir, "Loom 2", "https://hk-loom2.tail1234.ts.net", {
    canonicalUrl: "https://hk-loom2.tail1234.ts.net",
    accentColor: "#8b7ff0",
    setActive: false,
    yamlPath,
  });
  assert.equal(peer.ok, true);
  if (!peer.ok) return;
  assert.equal(peer.list.activeId, local.host.id);

  let y = loadHostsYaml(yamlPath);
  assert.equal(y.ok, true);
  if (!y.ok) return;
  assert.deepEqual(y.file.hosts, [
    {
      name: "loom-2",
      url: "https://hk-loom2.tail1234.ts.net",
      canonical_url: "https://hk-loom2.tail1234.ts.net",
    },
  ]);

  setHostName(dir, peer.host.id, "box2", yamlPath);
  setHostCanonicalUrl(dir, peer.host.id, "", yamlPath);
  setHostUrl(dir, peer.host.id, "https://hk-box2.tail1234.ts.net", yamlPath);
  y = loadHostsYaml(yamlPath);
  assert.equal(y.ok, true);
  if (!y.ok) return;
  assert.deepEqual(y.file.hosts, [
    { name: "box2", url: "https://hk-box2.tail1234.ts.net" },
  ]);

  setHostCanonicalUrl(dir, local.host.id, "https://hk-mac-2.tail1234.ts.net", yamlPath);
  assert.equal(
    loadHosts(dir).hosts.find((h) => h.id === local.host.id)?.canonicalUrl,
    "https://hk-mac-2.tail1234.ts.net",
  );

  removeHost(dir, peer.host.id, yamlPath);
  y = loadHostsYaml(yamlPath);
  assert.equal(y.ok, true);
  if (!y.ok) return;
  assert.deepEqual(y.file.hosts, []);
});

test("isTsnetOrigin and canAutoSwitchHostUrl enforce strict *.ts.net eligibility", () => {
  assert.equal(isTsnetOrigin("https://loom2.tail1234.ts.net"), true);
  assert.equal(isTsnetOrigin("HTTPS://HK-LOOM2.TAIL1234.TS.NET:443/api"), true);
  assert.equal(isTsnetOrigin("https://ts.net"), false);
  assert.equal(isTsnetOrigin("https://rk.company.com"), false);
  assert.equal(isTsnetOrigin("http://127.0.0.1:6123"), false);

  const tsEntry = { id: "1", name: "loom2", url: "https://loom2.tail1234.ts.net" };
  assert.equal(canAutoSwitchHostUrl(tsEntry, "https://hk-loom2.tail1234.ts.net"), true);
  assert.equal(canAutoSwitchHostUrl(tsEntry, "HTTPS://LOOM2.tail1234.ts.net:443"), false);
  assert.equal(canAutoSwitchHostUrl(tsEntry, "https://rk.company.com"), false);
  assert.equal(canAutoSwitchHostUrl(tsEntry, undefined), false);

  assert.equal(
    canAutoSwitchHostUrl(
      { id: "2", name: "local", url: "http://127.0.0.1:6123" },
      "https://hk-mac.tail1234.ts.net",
    ),
    false,
  );
  assert.equal(
    canAutoSwitchHostUrl(
      { id: "4", name: "corp", url: "https://rk.company.com" },
      "https://hk-corp.tail1234.ts.net",
    ),
    false,
  );
});

test("migrateHostUrl updates url and canonicalUrl in place, preserves metadata and order, and rejects collisions", () => {
  const dir = tmpDataDir();
  const yamlPath = join(dir, "config", "hosts.yaml");
  const a = addHost(dir, "alpha", "https://alpha.tail1234.ts.net", {
    canonicalUrl: "https://alpha.tail1234.ts.net",
    yamlPath,
  });
  const b = addHost(dir, "loom2", "https://loom2.tail1234.ts.net", {
    canonicalUrl: "https://loom2.tail1234.ts.net",
    accentColor: "#8b7ff0",
    yamlPath,
  });
  assert.equal(a.ok && b.ok, true);
  if (!a.ok || !b.ok) return;
  setHostLastPath(dir, b.host.id, "/work/@3");

  const migrated = migrateHostUrl(
    dir,
    b.host.id,
    "HTTPS://HK-LOOM2.tail1234.ts.net:443/extra",
    yamlPath,
  );
  assert.equal(migrated.ok, true);
  if (!migrated.ok) return;
  assert.equal(migrated.changed, true);
  assert.deepEqual(migrated.host, {
    id: b.host.id,
    name: "loom2",
    url: "https://hk-loom2.tail1234.ts.net",
    canonicalUrl: "https://hk-loom2.tail1234.ts.net",
    lastPath: "/work/@3",
    accentColor: "#8b7ff0",
  });
  assert.deepEqual(
    migrated.list.hosts.map((h) => h.id),
    [a.host.id, b.host.id],
  );

  const yamlLoaded = loadHostsYaml(yamlPath);
  assert.equal(yamlLoaded.ok, true);
  if (!yamlLoaded.ok) return;
  assert.deepEqual(yamlLoaded.file.hosts[1], {
    name: "loom2",
    url: "https://hk-loom2.tail1234.ts.net",
    canonical_url: "https://hk-loom2.tail1234.ts.net",
  });

  // Collision against alpha fails without mutating hosts.json or hosts.yaml.
  const collision = migrateHostUrl(
    dir,
    b.host.id,
    "https://alpha.tail1234.ts.net",
    yamlPath,
  );
  assert.equal(collision.ok, false);
  assert.equal(loadHosts(dir).hosts[1].url, "https://hk-loom2.tail1234.ts.net");
});

test("mergeSettingsTabIntoRoute preserves pathname and search params while setting settings tab", () => {
  assert.equal(mergeSettingsTabIntoRoute(undefined, "hosts"), "/?settings=hosts");
  assert.equal(mergeSettingsTabIntoRoute("", "hosts"), "/?settings=hosts");
  assert.equal(mergeSettingsTabIntoRoute("/", "hosts"), "/?settings=hosts");
  assert.equal(mergeSettingsTabIntoRoute("/work/@3", "hosts"), "/work/@3?settings=hosts");
  assert.equal(
    mergeSettingsTabIntoRoute("/work/@3?layout=split&settings=general", "hosts"),
    "/work/@3?layout=split&settings=hosts",
  );
  assert.equal(mergeSettingsTabIntoRoute("//evil.com/path", "hosts"), "/?settings=hosts");
});

test("refreshCachedHostName updates hosts.json and hosts.yaml when changed and skips on collision", () => {
  const dir = tmpDataDir();
  const yamlPath = join(dir, "config", "hosts.yaml");
  const alpha = addHost(dir, "alpha", "https://alpha.tail1234.ts.net", { yamlPath });
  const peer = addHost(dir, "old-name", "https://loom2.tail1234.ts.net", { yamlPath });
  const local = addHost(dir, "macbook", "http://127.0.0.1:6123", { yamlPath });
  assert.equal(alpha.ok && peer.ok && local.ok, true);
  if (!alpha.ok || !peer.ok || !local.ok) return;

  // Unambiguous direct-remote rename updates both hosts.yaml and hosts.json.
  const renamed = refreshCachedHostName(dir, peer.host.id, "New Name", yamlPath);
  assert.equal(renamed.changed, true);
  assert.equal(renamed.name, "new-name");
  assert.equal(loadHosts(dir).hosts[1].name, "new-name");
  const yamlAfter = loadHostsYaml(yamlPath);
  assert.equal(yamlAfter.ok, true);
  if (!yamlAfter.ok) return;
  assert.deepEqual(
    yamlAfter.file.hosts.map((h) => h.name),
    ["alpha", "new-name"],
  );

  // Collision against existing "alpha" preserves "new-name" untouched.
  const collided = refreshCachedHostName(dir, peer.host.id, "Alpha", yamlPath);
  assert.equal(collided.changed, false);
  assert.equal(collided.name, "new-name");
  assert.equal(loadHosts(dir).hosts[1].name, "new-name");

  // Loopback host refreshes in hosts.json without entering hosts.yaml.
  const localRenamed = refreshCachedHostName(dir, local.host.id, "Mac Studio", yamlPath);
  assert.equal(localRenamed.changed, true);
  assert.equal(localRenamed.name, "Mac Studio");
  assert.equal(loadHosts(dir).hosts[2].name, "Mac Studio");
});

test("nameOverride persists tolerantly in hosts.json, guards OS-hostname refresh, and yields to forceInstanceName", () => {
  const dir = tmpDataDir();
  const yamlPath = join(dir, "config", "hosts.yaml");

  // Auto-derived host (no nameOverride) updates from ip-10-12-4-88 -> aws-02.
  const autoHost = addHost(dir, "ip-10-12-4-88", "https://hk-aws-02.tail1234.ts.net", {
    yamlPath,
  });
  // Manually aliased host (nameOverride: true) stays pinned across OS hostname updates.
  const customHost = addHost(dir, "my-box", "https://hk-aws-03.tail1234.ts.net", {
    nameOverride: true,
    yamlPath,
  });
  assert.equal(autoHost.ok && customHost.ok, true);
  if (!autoHost.ok || !customHost.ok) return;

  assert.equal(loadHosts(dir).hosts[0].nameOverride, undefined);
  assert.equal(loadHosts(dir).hosts[1].nameOverride, true);

  const autoRefreshed = refreshCachedHostName(dir, autoHost.host.id, "aws-02", yamlPath);
  assert.equal(autoRefreshed.changed, true);
  assert.equal(autoRefreshed.name, "aws-02");
  assert.equal(loadHosts(dir).hosts[0].name, "aws-02");

  // OS hostname update without forceInstanceName does not overwrite manual alias.
  const customSkipped = refreshCachedHostName(dir, customHost.host.id, "aws-03", yamlPath);
  assert.equal(customSkipped.changed, false);
  assert.equal(customSkipped.name, "my-box");
  assert.equal(loadHosts(dir).hosts[1].name, "my-box");

  // Explicit instance_name (forceInstanceName: true) overrides manual alias and clears nameOverride.
  const customForced = refreshCachedHostName(dir, customHost.host.id, "Build 03", yamlPath, {
    forceInstanceName: true,
  });
  assert.equal(customForced.changed, true);
  assert.equal(customForced.name, "build-03");
  assert.equal(loadHosts(dir).hosts[1].name, "build-03");
  assert.equal(loadHosts(dir).hosts[1].nameOverride, undefined);

  // Tolerant parse drops wrong-typed or false nameOverride without failing file.
  writeFileSync(
    join(dir, "hosts.json"),
    JSON.stringify({
      version: 1,
      activeId: autoHost.host.id,
      hosts: [
        { id: "h1", name: "one", url: "https://one.tail1234.ts.net", nameOverride: "yes" },
        { id: "h2", name: "two", url: "https://two.tail1234.ts.net", nameOverride: false },
        { id: "h3", name: "three", url: "https://three.tail1234.ts.net", nameOverride: true },
      ],
    }),
    "utf8",
  );
  const parsed = loadHosts(dir);
  assert.equal("nameOverride" in parsed.hosts[0], false);
  assert.equal("nameOverride" in parsed.hosts[1], false);
  assert.equal(parsed.hosts[2].nameOverride, true);

  // setHostName does not lock nameOverride and clears it when requested.
  const renamed = setHostName(dir, "h3", "three-new", undefined, { clearNameOverride: true });
  assert.equal(renamed.hosts[2].name, "three-new");
  assert.equal("nameOverride" in renamed.hosts[2], false);
});
