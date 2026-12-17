import assert from "node:assert/strict";
import { mkdtempSync, readdirSync, readFileSync, statSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import test from "node:test";
import {
  HOSTS_YAML_MAX_NAME_LENGTH,
  loadHostsYaml,
  mutateHostsYaml,
  normalizeStrictOrigin,
  parseHostsYaml,
  resolveHostsYamlPath,
  sanitizeYamlHostName,
  saveHostsYaml,
  serializeHostsYaml,
  shortHostLabel,
  validateStrictOrigin,
  validateYamlHostName,
} from "./hosts-yaml";

function tmpDir(): string {
  return mkdtempSync(join(tmpdir(), "rk-desktop-hosts-yaml-"));
}

test("resolveHostsYamlPath honors RK_CONFIG_DIR over HOME and XDG_CONFIG_HOME", () => {
  const path = resolveHostsYamlPath(
    { RK_CONFIG_DIR: "  /tmp/e2e-config  ", XDG_CONFIG_HOME: "/tmp/custom-xdg" },
    "/Users/tester",
    () => false,
  );
  assert.equal(path, join("/tmp/e2e-config", "hosts.yaml"));
});

test("resolveHostsYamlPath uses dual-read hexokit vs run-kit and ignores XDG_CONFIG_HOME", () => {
  const home = "/Users/tester";
  const hexokitDir = join(home, ".config", "hexokit");
  const legacyDir = join(home, ".config", "run-kit");
  const env = { XDG_CONFIG_HOME: "/tmp/custom-xdg" };

  assert.equal(
    resolveHostsYamlPath(env, home, () => false),
    join(hexokitDir, "hosts.yaml"),
  );
  assert.equal(
    resolveHostsYamlPath(env, home, (p) => p === legacyDir),
    join(legacyDir, "hosts.yaml"),
  );
  assert.equal(
    resolveHostsYamlPath(env, home, (p) => p === hexokitDir || p === legacyDir),
    join(hexokitDir, "hosts.yaml"),
  );
});

test("normalizeStrictOrigin normalizes valid URLs and rejects invalid or credentialed inputs", () => {
  const valid: [string, string][] = [
    ["https://hk-loom2.tail1234.ts.net", "https://hk-loom2.tail1234.ts.net"],
    ["HTTPS://HK-Loom2.tail1234.ts.net:443/api/health?x=1#frag", "https://hk-loom2.tail1234.ts.net"],
    ["  http://127.0.0.1:80/mcp  ", "http://127.0.0.1"],
    ["http://127.0.0.1:6123/some/path", "http://127.0.0.1:6123"],
    ["https://[::1]:443/api", "https://[::1]"],
    ["https://[2001:DB8::1]:8443/", "https://[2001:db8::1]:8443"],
  ];
  for (const [raw, want] of valid) {
    assert.deepEqual(normalizeStrictOrigin(raw), { ok: true, origin: want }, raw);
  }

  const invalid = [
    "",
    "   ",
    "ssh://box",
    "ftp://box.local",
    "box.local:6123",
    "https://user:pass@box.ts.net",
    "https://user@box.ts.net",
    "https://:@box.ts.net",
    "https://box.ts.net/foo bar",
    "https://box\t.ts.net",
    "https://box\n.ts.net",
    "https://box.ts.net:0",
    "https://box.ts.net:70000",
    "https://box.ts.net:abc",
  ];
  for (const raw of invalid) {
    assert.equal(normalizeStrictOrigin(raw).ok, false, raw);
  }
});

test("validateStrictOrigin rejects non-canonical origins", () => {
  assert.equal(validateStrictOrigin("https://hk-loom2.tail1234.ts.net"), "");
  assert.equal(validateStrictOrigin("http://[::1]:6123"), "");
  for (const nonCanonical of [
    "",
    " https://box.ts.net",
    "https://BOX.ts.net",
    "https://box.ts.net:443",
    "http://box.local:80",
    "https://box.ts.net/",
    "https://box.ts.net/api",
    "https://box.ts.net?",
    "https://box.ts.net#",
    "https://u:p@box.ts.net",
  ]) {
    assert.notEqual(validateStrictOrigin(nonCanonical), "", nonCanonical);
  }
});

test("validateYamlHostName enforces length and identifier characters", () => {
  assert.equal(validateYamlHostName("loom2"), "");
  assert.equal(validateYamlHostName("hk-loom_2"), "");
  assert.equal(validateYamlHostName("a".repeat(HOSTS_YAML_MAX_NAME_LENGTH)), "");

  for (const bad of [
    "",
    "-leading",
    "has space",
    "has.dot",
    "has:colon",
    "has/slash",
    "a".repeat(HOSTS_YAML_MAX_NAME_LENGTH + 1),
  ]) {
    assert.notEqual(validateYamlHostName(bad), "", bad);
  }
});

test("shortHostLabel strips FQDN suffixes while preserving IPv4, leading-dot, and plain labels", () => {
  assert.equal(
    shortHostLabel("dev-ws-sahil-04.asia-south1-a.c.dev2-k8s.internal"),
    "dev-ws-sahil-04",
  );
  assert.equal(shortHostLabel("MacBook-Pro.local"), "MacBook-Pro");
  assert.equal(shortHostLabel("  loom2  "), "loom2");
  assert.equal(shortHostLabel("10.0.0.1"), "10.0.0.1");
  assert.equal(shortHostLabel(".local"), ".local");
  assert.equal(shortHostLabel("   "), "");
});

test("sanitizeYamlHostName slugifies, falls back to origin hostname, and resolves collisions", () => {
  const empty = new Set<string>();
  assert.equal(sanitizeYamlHostName("My.Box/1!", "https://1.2.3.4", empty), "my-box-1");
  assert.equal(sanitizeYamlHostName("   ", "https://hk-loom2.tail1234.ts.net", empty), "hk-loom2");
  assert.equal(sanitizeYamlHostName("---", "http://127.0.0.1:6123", empty), "127-0-0-1");

  const existing = new Set(["loom", "loom-2"]);
  assert.equal(sanitizeYamlHostName("loom", "https://loom.ts.net", existing), "loom-3");

  const long = "a".repeat(HOSTS_YAML_MAX_NAME_LENGTH);
  const longExisting = new Set([long]);
  const suffixed = sanitizeYamlHostName(long, "https://a.ts.net", longExisting);
  assert.equal(suffixed.length, HOSTS_YAML_MAX_NAME_LENGTH);
  assert.equal(suffixed.endsWith("-2"), true);
  assert.equal(validateYamlHostName(suffixed), "");
});

test("parseHostsYaml accepts Go yaml.v3 4-space output and round-trips cleanly", () => {
  const goYaml = [
    "version: 1",
    "hosts:",
    "    - name: loom2",
    "      url: https://hk-loom2.tail1234.ts.net",
    "      canonical_url: https://hk-loom2.tail1234.ts.net",
    "    - name: studio_mac",
    "      url: http://100.101.2.3:6123",
    "",
  ].join("\n");
  const parsed = parseHostsYaml(goYaml);
  assert.equal(parsed.ok, true);
  if (!parsed.ok) return;
  assert.deepEqual(parsed.file, {
    version: 1,
    hosts: [
      {
        name: "loom2",
        url: "https://hk-loom2.tail1234.ts.net",
        canonical_url: "https://hk-loom2.tail1234.ts.net",
      },
      {
        name: "studio_mac",
        url: "http://100.101.2.3:6123",
      },
    ],
  });

  const reserialized = serializeHostsYaml(parsed.file);
  assert.deepEqual(parseHostsYaml(reserialized), parsed);
});

test("parseHostsYaml handles 2-space indent, comments, quoted scalars, CRLF, and empty lists", () => {
  const handEdited = [
    "# Shared hosts file",
    "version: 1 # schema",
    "hosts:",
    "  - url: 'https://hk-box.tail1234.ts.net' # url first",
    '    name: "hk_box"',
    "    canonical_url: https://hk-box.tail1234.ts.net",
    "",
  ].join("\r\n");
  const parsed = parseHostsYaml(handEdited);
  assert.equal(parsed.ok, true);
  if (!parsed.ok) return;
  assert.deepEqual(parsed.file.hosts, [
    {
      name: "hk_box",
      url: "https://hk-box.tail1234.ts.net",
      canonical_url: "https://hk-box.tail1234.ts.net",
    },
  ]);

  assert.deepEqual(parseHostsYaml("version: 1\nhosts: []\n"), {
    ok: true,
    file: { version: 1, hosts: [] },
  });
  assert.deepEqual(parseHostsYaml("version: 1\nhosts:\n"), {
    ok: true,
    file: { version: 1, hosts: [] },
  });
  assert.equal(serializeHostsYaml({ version: 1, hosts: [] }), "version: 1\nhosts: []\n");
});

test("parseHostsYaml rejects corrupt, unsupported-version, credentialed, or duplicate entries", () => {
  const badDocs = [
    "version: 2\nhosts: []\n",
    "hosts: []\n",
    "version: 1\nhosts:\n\t- name: a\n\t  url: https://a.ts.net\n",
    "version: 1\nhosts:\n  - name: a\n    url: https://u:p@box.ts.net\n",
    "version: 1\nhosts:\n  - name: dup\n    url: https://a.ts.net\n  - name: dup\n    url: https://b.ts.net\n",
    "version: 1\nhosts:\n  - name: -bad\n    url: https://a.ts.net\n",
    "version: 1\nhosts:\n  - name: a\n    url: https://a.ts.net/path\n",
  ];
  for (const doc of badDocs) {
    assert.equal(parseHostsYaml(doc).ok, false, doc);
  }
});

test("loadHostsYaml, saveHostsYaml, and mutateHostsYaml persist atomically and never clobber corrupt files", () => {
  const dir = tmpDir();
  const yamlPath = join(dir, "nested", "hosts.yaml");

  const missing = loadHostsYaml(yamlPath);
  assert.deepEqual(missing, {
    ok: true,
    file: { version: 1, hosts: [] },
    missing: true,
  });

  saveHostsYaml(yamlPath, {
    version: 1,
    hosts: [{ name: "loom2", url: "https://hk-loom2.tail1234.ts.net" }],
  });
  assert.deepEqual(readdirSync(join(dir, "nested")), ["hosts.yaml"]);
  if (process.platform !== "win32") {
    assert.equal(statSync(yamlPath).mode & 0o777, 0o644);
  }

  // No-op mutation leaves file byte-identical.
  const beforeNoop = readFileSync(yamlPath, "utf8");
  const noop = mutateHostsYaml(yamlPath, () => false);
  assert.equal(noop.ok, true);
  assert.equal(readFileSync(yamlPath, "utf8"), beforeNoop);

  // Corrupt file is rejected without overwriting disk contents.
  const corruptContent = "version: 2\nhosts:\n  - name: broken\n";
  writeFileSync(yamlPath, corruptContent, "utf8");
  const loadedCorrupt = loadHostsYaml(yamlPath);
  assert.equal(loadedCorrupt.ok, false);
  const mutatedCorrupt = mutateHostsYaml(yamlPath, (f) => {
    f.hosts.push({ name: "added", url: "https://added.ts.net" });
    return true;
  });
  assert.equal(mutatedCorrupt.ok, false);
  assert.equal(readFileSync(yamlPath, "utf8"), corruptContent);
});
