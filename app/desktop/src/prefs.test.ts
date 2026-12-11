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

test("loadPrefs defaults to glow, slide, glint on and Actual Size for a missing file", () => {
  assert.deepEqual(loadPrefs(tmpDataDir()), {
    strip: { effect: "glow", motion: "slide", glint: true },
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
    JSON.stringify({ version: 1, strip: { effect: "plaid", motion: "cut", glint: true } }),
    "utf8",
  );
  assert.deepEqual(loadPrefs(dir), {
    strip: { effect: "glow", motion: "cut", glint: true },
    view: { zoomLevel: 0 },
    viewer: {},
  });
});

test("an absent glint key infers motion === sweep; a non-boolean glint falls back to the default", () => {
  const dir = tmpDataDir();
  const path = join(dir, "prefs.json");
  writeFileSync(path, JSON.stringify({ strip: { effect: "edge", motion: "sweep" } }));
  // A stored sweep keeps its highlight; the motion stays raw for older host SPAs.
  assert.deepEqual(loadPrefs(dir).strip, { effect: "edge", motion: "sweep", glint: true });
  writeFileSync(path, JSON.stringify({ strip: { effect: "edge", motion: "slide" } }));
  assert.deepEqual(loadPrefs(dir).strip, { effect: "edge", motion: "slide", glint: false });
  // Present but malformed: the key's default (true), NOT the legacy inference.
  writeFileSync(path, JSON.stringify({ strip: { effect: "edge", motion: "cut", glint: "yes" } }));
  assert.deepEqual(loadPrefs(dir).strip, { effect: "edge", motion: "cut", glint: true });
  writeFileSync(path, JSON.stringify({ strip: { effect: "edge", motion: "slide", glint: 1 } }));
  assert.deepEqual(loadPrefs(dir).strip, { effect: "edge", motion: "slide", glint: true });
  writeFileSync(path, JSON.stringify({ strip: { effect: "edge", motion: "sweep", glint: "yes" } }));
  assert.deepEqual(loadPrefs(dir).strip, { effect: "edge", motion: "sweep", glint: true });
});

test("loadPrefs tolerates a wrong-shape strip value", () => {
  const dir = tmpDataDir();
  writeFileSync(join(dir, "prefs.json"), JSON.stringify({ strip: "hex", view: { zoomLevel: 1 } }), "utf8");
  assert.deepEqual(loadPrefs(dir), { ...defaultPrefs(), view: { zoomLevel: 1 } });
});

test("savePrefs round-trips and leaves no tmp file behind", () => {
  const dir = tmpDataDir();
  const prefs = { strip: { effect: "hex", motion: "sweep", glint: true }, view: { zoomLevel: 1.25 }, viewer: {} } as const;
  savePrefs(dir, prefs);
  assert.deepEqual(loadPrefs(dir), prefs);
  assert.deepEqual(readdirSync(dir), ["prefs.json"]);
  assert.deepEqual(JSON.parse(readFileSync(join(dir, "prefs.json"), "utf8")), { version: 1, ...prefs });
});

test("setPref persists a valid update and returns the new prefs", () => {
  const dir = tmpDataDir();
  const next = setPref(dir, "strip.effect", "edge");
  assert.deepEqual(next, { ...defaultPrefs(), strip: { effect: "edge", motion: "slide", glint: true } });
  assert.equal(loadPrefs(dir).strip.effect, "edge");
  assert.equal(setPref(dir, "strip.motion", "cut")?.strip.motion, "cut");
  assert.deepEqual(loadPrefs(dir), { ...defaultPrefs(), strip: { effect: "edge", motion: "cut", glint: true } });
});

test("setPref rejects keys and values outside the closed sets without writing", () => {
  const dir = tmpDataDir();
  assert.equal(setPref(dir, "strip.effect", "plaid"), null);
  assert.equal(setPref(dir, "strip.motion", "glow"), null);
  assert.equal(setPref(dir, "strip.glint", "yes"), null);
  assert.equal(setPref(dir, "strip.glint", 1), null);
  assert.equal(setPref(dir, "strip.size", "glow"), null);
  assert.equal(setPref(dir, "view.zoomLevel", 1), null);
  assert.equal(setPref(dir, 7, "glow"), null);
  assert.deepEqual(readdirSync(dir), []);
});

test("a stored sweep stays raw on load and write, and normalizes on the next strip write", () => {
  const dir = tmpDataDir();
  const path = join(dir, "prefs.json");
  writeFileSync(path, JSON.stringify({ strip: { effect: "glow", motion: "sweep", glint: true } }));
  // An older host SPA's write of `sweep` is still accepted and stored raw.
  assert.equal(setPref(dir, "strip.motion", "sweep")?.strip.motion, "sweep");
  assert.equal(loadPrefs(dir).strip.motion, "sweep");
  // A new-style motion write rewrites the legacy pair first, then applies.
  assert.deepEqual(setPref(dir, "strip.motion", "fade")?.strip, { effect: "glow", motion: "fade", glint: true });
  // A Glint toggle while sweep is stored is applied, not swallowed.
  writeFileSync(path, JSON.stringify({ strip: { effect: "glow", motion: "sweep", glint: true } }));
  assert.deepEqual(setPref(dir, "strip.glint", false)?.strip, { effect: "glow", motion: "slide", glint: false });
  // A plain stored motion is untouched by the glint write.
  writeFileSync(path, JSON.stringify({ strip: { effect: "glow", motion: "slide", glint: true } }));
  assert.deepEqual(setPref(dir, "strip.glint", false)?.strip, { effect: "glow", motion: "slide", glint: false });
});

test("the new effect and motion ids round-trip through the store", () => {
  const dir = tmpDataDir();
  for (const effect of ["harlequin", "rays"] as const) {
    assert.equal(setPref(dir, "strip.effect", effect)?.strip.effect, effect);
  }
  for (const motion of ["cut", "fade", "slide", "flash", "wipe"] as const) {
    assert.equal(setPref(dir, "strip.motion", motion)?.strip.motion, motion);
  }
  assert.equal(setPref(dir, "strip.glint", false)?.strip.glint, false);
  assert.equal(setPref(dir, "strip.glint", true)?.strip.glint, true);
  assert.deepEqual(loadPrefs(dir).strip, { effect: "rays", motion: "wipe", glint: true });
});

test("loadPrefs validates stored zoom independently of strip settings", () => {
  const dir = tmpDataDir();
  const path = join(dir, "prefs.json");
  const strip = { effect: "edge", motion: "cut", glint: false };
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
    strip: { effect: "edge", motion: "slide", glint: true },
    view: { zoomLevel: ZOOM_LEVEL_MAX },
    viewer: {},
  });
  assert.equal(setPref(dir, "strip.motion", "cut")?.view.zoomLevel, ZOOM_LEVEL_MAX);
  assert.deepEqual(setZoomLevelPref(dir, NaN), {
    strip: { effect: "edge", motion: "cut", glint: true },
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
    strip: { effect: "glow", motion: "cut", glint: true },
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
  const expected = { strip: { effect: "glow", motion: "cut", glint: false }, view: { zoomLevel: 1 }, viewer: { sidebarWidth: 260 } };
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

test("left-panel section, panel open, panel height, and sessions-scope keys round-trip and use prefs:viewer-changed", () => {
  const dir = tmpDataDir();
  assert.equal(setPref(dir, "viewer.sidebarSectionBoards", false)?.viewer.sidebarSectionBoards, false);
  assert.equal(setPref(dir, "viewer.sidebarSectionServer", false)?.viewer.sidebarSectionServer, false);
  assert.equal(setPref(dir, "viewer.sidebarSectionPane", true)?.viewer.sidebarSectionPane, true);
  assert.equal(setPref(dir, "viewer.sidebarSectionHost", true)?.viewer.sidebarSectionHost, true);
  assert.equal(setPref(dir, "viewer.panelBoardsOpen", false)?.viewer.panelBoardsOpen, false);
  assert.equal(setPref(dir, "viewer.panelServerOpen", false)?.viewer.panelServerOpen, false);
  assert.equal(setPref(dir, "viewer.panelWindowOpen", false)?.viewer.panelWindowOpen, false);
  assert.equal(setPref(dir, "viewer.panelHostOpen", false)?.viewer.panelHostOpen, false);
  assert.equal(setPref(dir, "viewer.panelBoardsHeight", 10)?.viewer.panelBoardsHeight, 48);
  assert.equal(setPref(dir, "viewer.panelServerHeight", 10)?.viewer.panelServerHeight, 50);
  assert.equal(setPref(dir, "viewer.panelWindowHeight", 142.6)?.viewer.panelWindowHeight, 143);
  assert.equal(setPref(dir, "viewer.panelHostHeight", 5000)?.viewer.panelHostHeight, 1200);
  assert.equal(setPref(dir, "viewer.sessionsScope", "all")?.viewer.sessionsScope, "all");

  assert.equal(setPref(dir, "viewer.sidebarSectionBoards", "false"), null);
  assert.equal(setPref(dir, "viewer.panelBoardsHeight", NaN), null);
  assert.equal(setPref(dir, "viewer.sessionsScope", "bogus"), null);

  assert.deepEqual(loadPrefs(dir).viewer, {
    sidebarSectionBoards: false,
    sidebarSectionServer: false,
    sidebarSectionPane: true,
    sidebarSectionHost: true,
    panelBoardsOpen: false,
    panelServerOpen: false,
    panelWindowOpen: false,
    panelHostOpen: false,
    panelBoardsHeight: 48,
    panelServerHeight: 50,
    panelWindowHeight: 143,
    panelHostHeight: 1200,
    sessionsScope: "all",
  });

  assert.deepEqual(
    prefChangeChannels([
      "viewer.sidebarSectionBoards",
      "viewer.panelServerOpen",
      "viewer.panelServerHeight",
      "viewer.sessionsScope",
    ]),
    new Set(["prefs:viewer-changed"]),
  );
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
