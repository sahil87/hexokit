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
  prefChangeChannels,
  seedViewerPrefs,
  loadPrefs,
  parseZoomStep,
  savePrefs,
  setPref,
  setZoomLevelPref,
  ZOOM_LEVEL_MAX,
  ZOOM_LEVEL_MIN,
  ZOOM_LEVEL_STEP,
  zoomChangeFor,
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

test("viewer keys round-trip with clamping and retain the other preference blocks", () => {
  const dir = tmpDataDir();
  setPref(dir, "strip.motion", "cut");
  setZoomLevelPref(dir, 2);
  setPref(dir, "viewer.terminalFontSize", 100);
  setPref(dir, "viewer.sidebarOpen", false);
  setPref(dir, "viewer.sidebarWidth", -100);
  const prefs = loadPrefs(dir);
  assert.deepEqual(prefs, {
    strip: { effect: "glow", motion: "cut" },
    view: { zoomLevel: 2 },
    viewer: { terminalFontSize: 24, sidebarOpen: false, sidebarWidth: 160 },
  });
  assert.equal(setPref(dir, "viewer.sidebarWidth", 500)?.viewer.sidebarWidth, 400);
  assert.equal(setPref(dir, "viewer.terminalFontSize", 0)?.viewer.terminalFontSize, 8);
  assert.equal(setPref(dir, "viewer.terminalFontSize", null)?.viewer.terminalFontSize, null);
  assert.equal(loadPrefs(dir).viewer.terminalFontSize, null);
  assert.equal(JSON.parse(readFileSync(join(dir, "prefs.json"), "utf8")).version, 1);
});

test("invalid viewer values leave adjacent keys and the other blocks intact", () => {
  const dir = tmpDataDir();
  writeFileSync(join(dir, "prefs.json"), '{"strip":{"motion":"cut"},"view":{"zoomLevel":1},"viewer":{"terminalFontSize":1e309,"sidebarOpen":"false","sidebarWidth":260}}');
  const expected = { strip: { effect: "glow", motion: "cut" }, view: { zoomLevel: 1 }, viewer: { sidebarWidth: 260 } };
  assert.deepEqual(loadPrefs(dir), expected);
  assert.equal(setPref(dir, "viewer.terminalFontSize", Infinity), null);
  assert.equal(setPref(dir, "viewer.sidebarWidth", "240"), null);
  assert.equal(setPref(dir, "viewer.sidebarOpen", 0), null);
  assert.equal(setPref(dir, "viewer.unknown", true), null);
  assert.equal(setPref(dir, "viewer.__proto__", {}), null);
  assert.deepEqual(loadPrefs(dir), expected);
});

test("the retired shortcuts key is ignored on load and rejected on set and seed", () => {
  const dir = tmpDataDir();
  const path = join(dir, "prefs.json");
  const shortcuts = { overrides: {}, macros: [] };
  const stored = JSON.stringify({ version: 1, viewer: { terminalFontSize: 15, shortcuts } });
  writeFileSync(path, stored);

  assert.deepEqual(loadPrefs(dir).viewer, { terminalFontSize: 15 });
  assert.equal(setPref(dir, "viewer.shortcuts", shortcuts), null);
  assert.equal(seedViewerPrefs(dir, { sidebarOpen: false, shortcuts }), null);
  assert.equal(readFileSync(path, "utf8"), stored);

  assert.deepEqual(setPref(dir, "viewer.sidebarWidth", 260)?.viewer, { terminalFontSize: 15, sidebarWidth: 260 });
  assert.deepEqual(JSON.parse(readFileSync(path, "utf8")).viewer, { terminalFontSize: 15, sidebarWidth: 260 });
});

test("seed fills only absent keys, keeps explicit null, and reports the keys it wrote", () => {
  const dir = tmpDataDir();
  assert.equal(seedViewerPrefs(dir, { sidebarOpen: false, unknown: 42 }), null);
  assert.deepEqual(readdirSync(dir), []);
  assert.deepEqual(seedViewerPrefs(dir, { terminalFontSize: null, sidebarWidth: 200 })?.changedKeys, [
    "viewer.terminalFontSize", "viewer.sidebarWidth",
  ]);
  const result = seedViewerPrefs(dir, { terminalFontSize: 15, sidebarWidth: 300, sidebarOpen: false });
  assert.deepEqual(result, {
    changedKeys: ["viewer.sidebarOpen"],
    prefs: { ...defaultPrefs(), viewer: { terminalFontSize: null, sidebarWidth: 200, sidebarOpen: false } },
  });
  assert.deepEqual(seedViewerPrefs(dir, { terminalFontSize: 18, sidebarOpen: true })?.changedKeys, []);
  assert.deepEqual(loadPrefs(dir), result?.prefs);
});

test("notification and quake values round-trip with validation and opacity clamping", () => {
  const dir = tmpDataDir();
  writeFileSync(join(dir, "prefs.json"), '{"viewer":{"sidebarOpen":true,"shellNotifications":1,"quakeOpacity":1e309}}');
  assert.deepEqual(loadPrefs(dir).viewer, { sidebarOpen: true });
  assert.equal(setPref(dir, "viewer.shellNotifications", "on"), null);
  assert.equal(setPref(dir, "viewer.quakeOpacity", NaN), null);
  assert.equal(setPref(dir, "viewer.quakeOpacity", "0.7"), null);
  assert.equal(seedViewerPrefs(dir, { shellNotifications: true, quakeOpacity: Infinity }), null);
  assert.deepEqual(loadPrefs(dir).viewer, { sidebarOpen: true });
  assert.equal(setPref(dir, "viewer.quakeOpacity", 4)?.viewer.quakeOpacity, 1);
  assert.equal(setPref(dir, "viewer.quakeOpacity", -1)?.viewer.quakeOpacity, 0.5);
  setPref(dir, "viewer.quakeOpacity", 0.77);
  setPref(dir, "viewer.shellNotifications", false);
  assert.deepEqual(loadPrefs(dir).viewer, { sidebarOpen: true, shellNotifications: false, quakeOpacity: 0.77 });
});

test("new keys use only their dedicated channel, including seeds that skip present keys", () => {
  const dir = tmpDataDir();
  setPref(dir, "viewer.shellNotifications", false);
  setPref(dir, "viewer.sidebarOpen", true);
  const seed = seedViewerPrefs(dir, { sidebarOpen: false, shellNotifications: true, quakeOpacity: 0.8 });
  assert.deepEqual(seed?.prefs.viewer, { sidebarOpen: true, shellNotifications: false, quakeOpacity: 0.8 });
  assert.deepEqual(prefChangeChannels(seed?.changedKeys ?? []), new Set(["prefs:viewer-changed"]));
  assert.deepEqual(prefChangeChannels(["viewer.shellNotifications"]), new Set(["prefs:viewer-changed"]));
  const mixed = seedViewerPrefs(tmpDataDir(), { sidebarWidth: 255, shellNotifications: false, quakeOpacity: 0.8 });
  assert.deepEqual(prefChangeChannels(mixed?.changedKeys ?? []), new Set(["prefs:changed", "prefs:viewer-changed"]));
  assert.deepEqual(prefChangeChannels(["strip.effect"]), new Set(["prefs:changed"]));
  assert.deepEqual(prefChangeChannels([]), new Set());
});

test("parseZoomStep accepts only in, out and reset", () => {
  assert.equal(parseZoomStep("in"), "in");
  assert.equal(parseZoomStep("out"), "out");
  assert.equal(parseZoomStep("reset"), "reset");
  for (const bad of ["IN", "", "up", 1, null, undefined, {}, ["in"]]) {
    assert.equal(parseZoomStep(bad), null);
  }
});

test("zoomChangeFor maps a step to the menu's level delta or reset", () => {
  assert.equal(zoomChangeFor("in"), ZOOM_LEVEL_STEP);
  assert.equal(zoomChangeFor("out"), -ZOOM_LEVEL_STEP);
  assert.equal(zoomChangeFor("reset"), "reset");
});
