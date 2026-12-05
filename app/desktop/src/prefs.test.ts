/**
 * node:test suite for the desktop prefs store (run via `just test-desktop-unit`).
 */
import assert from "node:assert/strict";
import test from "node:test";
import { mkdtempSync, readdirSync, readFileSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import {
  defaultPrefs,
  seedViewerPrefs,
  loadPrefs,
  savePrefs,
  setPref,
  setZoomLevelPref,
  ZOOM_LEVEL_MAX,
  ZOOM_LEVEL_MIN,
} from "./prefs";

function tmpDataDir(): string {
  return mkdtempSync(join(tmpdir(), "rk-desktop-prefs-"));
}

test("loadPrefs defaults to glow, slide and Actual Size for a missing file", () => {
  assert.deepEqual(loadPrefs(tmpDataDir()), {
    strip: { effect: "glow", motion: "slide" },
    view: { zoomLevel: 0 },
    viewer: {},
  });
});

test("loadPrefs returns the defaults for corrupt JSON", () => {
  const dir = tmpDataDir();
  writeFileSync(join(dir, "prefs.json"), "{ not json", "utf8");
  assert.deepEqual(loadPrefs(dir), defaultPrefs());
});

test("loadPrefs falls back per key: an unknown value keeps the other key", () => {
  const dir = tmpDataDir();
  writeFileSync(
    join(dir, "prefs.json"),
    JSON.stringify({ version: 1, strip: { effect: "plaid", motion: "cut" } }),
    "utf8",
  );
  assert.deepEqual(loadPrefs(dir), {
    strip: { effect: "glow", motion: "cut" },
    view: { zoomLevel: 0 },
    viewer: {},
  });
});

test("loadPrefs tolerates a wrong-shape strip value", () => {
  const dir = tmpDataDir();
  writeFileSync(join(dir, "prefs.json"), JSON.stringify({ strip: "hex", view: { zoomLevel: 1 } }), "utf8");
  assert.deepEqual(loadPrefs(dir), { ...defaultPrefs(), view: { zoomLevel: 1 } });
});

test("savePrefs round-trips and leaves no tmp file behind", () => {
  const dir = tmpDataDir();
  const prefs = { strip: { effect: "hex", motion: "sweep" }, view: { zoomLevel: 1.25 }, viewer: {} } as const;
  savePrefs(dir, prefs);
  assert.deepEqual(loadPrefs(dir), prefs);
  assert.deepEqual(readdirSync(dir), ["prefs.json"]);
  assert.deepEqual(JSON.parse(readFileSync(join(dir, "prefs.json"), "utf8")), { version: 1, ...prefs });
});

test("setPref persists a valid update and returns the new prefs", () => {
  const dir = tmpDataDir();
  const next = setPref(dir, "strip.effect", "edge");
  assert.deepEqual(next, { ...defaultPrefs(), strip: { effect: "edge", motion: "slide" } });
  assert.equal(loadPrefs(dir).strip.effect, "edge");
  assert.equal(setPref(dir, "strip.motion", "cut")?.strip.motion, "cut");
  assert.deepEqual(loadPrefs(dir), { ...defaultPrefs(), strip: { effect: "edge", motion: "cut" } });
});

test("setPref rejects keys and values outside the closed sets without writing", () => {
  const dir = tmpDataDir();
  assert.equal(setPref(dir, "strip.effect", "plaid"), null);
  assert.equal(setPref(dir, "strip.motion", "glow"), null);
  assert.equal(setPref(dir, "strip.size", "glow"), null);
  assert.equal(setPref(dir, "view.zoomLevel", 1), null);
  assert.equal(setPref(dir, 7, "glow"), null);
  assert.deepEqual(readdirSync(dir), []);
});

test("loadPrefs validates stored zoom independently of strip settings", () => {
  const dir = tmpDataDir();
  const path = join(dir, "prefs.json");
  const strip = { effect: "edge", motion: "cut" };
  for (const [rawLevel, zoomLevel] of [
    ["100", ZOOM_LEVEL_MAX],
    ["-100", ZOOM_LEVEL_MIN],
    ["1e309", 0],
    ['"1"', 0],
    ["null", 0],
  ] as const) {
    writeFileSync(path, `{"strip":${JSON.stringify(strip)},"view":{"zoomLevel":${rawLevel}}}`);
    assert.deepEqual(loadPrefs(dir), { strip, view: { zoomLevel }, viewer: {} });
  }
});

test("strip and zoom updates preserve each other", () => {
  const dir = tmpDataDir();
  setPref(dir, "strip.effect", "edge");
  assert.deepEqual(setZoomLevelPref(dir, 100), {
    strip: { effect: "edge", motion: "slide" },
    view: { zoomLevel: ZOOM_LEVEL_MAX },
    viewer: {},
  });
  assert.equal(setPref(dir, "strip.motion", "cut")?.view.zoomLevel, ZOOM_LEVEL_MAX);
  assert.deepEqual(setZoomLevelPref(dir, NaN), {
    strip: { effect: "edge", motion: "cut" },
    view: { zoomLevel: 0 },
    viewer: {},
  });
  assert.equal(loadPrefs(dir).view.zoomLevel, 0);
});

const macro = {
  actionId: "macro:demo",
  kind: "macro",
  label: "Demo",
  target: { type: "riff", riff_preset: "demo" },
};
const binding = { code: "KeyQ", tier: "cmd" };
const shortcuts = { overrides: { "macro:demo": binding, "some-action": null }, macros: [macro] };

test("viewer keys round-trip with clamping and retain the other preference blocks", () => {
  const dir = tmpDataDir();
  setPref(dir, "strip.motion", "cut");
  setZoomLevelPref(dir, 2);
  setPref(dir, "viewer.terminalFontSize", 100);
  setPref(dir, "viewer.sidebarOpen", false);
  setPref(dir, "viewer.sidebarWidth", -100);
  setPref(dir, "viewer.shortcuts", shortcuts);
  const prefs = loadPrefs(dir);
  assert.deepEqual(prefs, {
    strip: { effect: "glow", motion: "cut" },
    view: { zoomLevel: 2 },
    viewer: { terminalFontSize: 24, sidebarOpen: false, sidebarWidth: 160, shortcuts },
  });
  assert.equal(setPref(dir, "viewer.sidebarWidth", 500)?.viewer.sidebarWidth, 400);
  assert.equal(setPref(dir, "viewer.terminalFontSize", 0)?.viewer.terminalFontSize, 8);
  assert.equal(setPref(dir, "viewer.terminalFontSize", null)?.viewer.terminalFontSize, null);
  assert.equal(loadPrefs(dir).viewer.terminalFontSize, null);
  assert.equal(JSON.parse(readFileSync(join(dir, "prefs.json"), "utf8")).version, 1);
});

test("invalid viewer values leave adjacent keys and the other blocks intact", () => {
  const dir = tmpDataDir();
  writeFileSync(join(dir, "prefs.json"), '{"strip":{"motion":"cut"},"view":{"zoomLevel":1},"viewer":{"terminalFontSize":1e309,"sidebarOpen":"false","sidebarWidth":260,"shortcuts":[]}}');
  const expected = { strip: { effect: "glow", motion: "cut" }, view: { zoomLevel: 1 }, viewer: { sidebarWidth: 260 } };
  assert.deepEqual(loadPrefs(dir), expected);
  assert.equal(setPref(dir, "viewer.terminalFontSize", Infinity), null);
  assert.equal(setPref(dir, "viewer.sidebarWidth", "240"), null);
  assert.equal(setPref(dir, "viewer.sidebarOpen", 0), null);
  assert.equal(setPref(dir, "viewer.unknown", true), null);
  assert.equal(setPref(dir, "viewer.__proto__", {}), null);
  assert.deepEqual(loadPrefs(dir), expected);
});

test("shortcut validation rejects the entire value and projects accepted fields", () => {
  const dir = tmpDataDir();
  const projected = {
    overrides: { "macro:demo": { ...binding, extra: false }, "some-action": null },
    macros: [{ ...macro, extra: 1, target: { ...macro.target, extra: 1 } }],
    extra: true,
  };
  assert.deepEqual(setPref(dir, "viewer.shortcuts", projected)?.viewer.shortcuts, shortcuts);
  const invalid = [
    { ...shortcuts, overrides: Object.fromEntries(Array.from({ length: 257 }, (_, i) => [String(i), null])) },
    { ...shortcuts, macros: Array.from({ length: 101 }, (_, i) => ({ ...macro, actionId: `macro:m${i}` })) },
    { ...shortcuts, overrides: { id: { ...binding, tier: "bare" } } },
    { ...shortcuts, overrides: { id: { ...binding, code: "Key-Q" } } },
    { ...shortcuts, overrides: { ["x".repeat(129)]: binding } },
    { ...shortcuts, macros: [{ ...macro, actionId: "builtin" }] },
    { ...shortcuts, macros: [macro, macro] },
    { ...shortcuts, macros: [{ ...macro, label: "" }] },
    { ...shortcuts, macros: [{ ...macro, target: { type: "palette", paletteActionId: "macro:other" } }] },
  ];
  for (const value of invalid) {
    assert.equal(setPref(dir, "viewer.shortcuts", value), null);
    assert.deepEqual(loadPrefs(dir).viewer.shortcuts, shortcuts);
  }
  const newAction = { ...macro, target: { type: "palette", paletteActionId: "newer-palette-action" } };
  assert.deepEqual(setPref(dir, "viewer.shortcuts", { overrides: {}, macros: [newAction] })?.viewer.shortcuts,
    { overrides: {}, macros: [newAction] });
});

test("seed fills only absent keys, keeps explicit null, and reports whether it wrote", () => {
  const dir = tmpDataDir();
  assert.equal(seedViewerPrefs(dir, { sidebarOpen: false, unknown: 42 }), null);
  assert.deepEqual(readdirSync(dir), []);
  assert.equal(seedViewerPrefs(dir, { terminalFontSize: null, sidebarWidth: 200 })?.changed, true);
  const result = seedViewerPrefs(dir, { terminalFontSize: 15, sidebarWidth: 300, sidebarOpen: false });
  assert.deepEqual(result, {
    changed: true,
    prefs: { ...defaultPrefs(), viewer: { terminalFontSize: null, sidebarWidth: 200, sidebarOpen: false } },
  });
  assert.equal(seedViewerPrefs(dir, { terminalFontSize: 18, sidebarOpen: true })?.changed, false);
  assert.deepEqual(loadPrefs(dir), result?.prefs);
});
