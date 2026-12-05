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
  isPrefsUpdate,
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
  });
});

test("loadPrefs tolerates a wrong-shape strip value", () => {
  const dir = tmpDataDir();
  writeFileSync(join(dir, "prefs.json"), JSON.stringify({ strip: "hex", view: { zoomLevel: 1 } }), "utf8");
  assert.deepEqual(loadPrefs(dir), { ...defaultPrefs(), view: { zoomLevel: 1 } });
});

test("savePrefs round-trips and leaves no tmp file behind", () => {
  const dir = tmpDataDir();
  const prefs = { strip: { effect: "hex", motion: "sweep" }, view: { zoomLevel: 1.25 } } as const;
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

test("isPrefsUpdate pairs each key with its own closed set", () => {
  assert.equal(isPrefsUpdate("strip.effect", "flat"), true);
  assert.equal(isPrefsUpdate("strip.effect", "cut"), false);
  assert.equal(isPrefsUpdate("strip.motion", "cut"), true);
  assert.equal(isPrefsUpdate("strip.motion", "flat"), false);
  assert.equal(isPrefsUpdate("view.zoomLevel", 1), false);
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
    assert.deepEqual(loadPrefs(dir), { strip, view: { zoomLevel } });
  }
});

test("strip and zoom updates preserve each other", () => {
  const dir = tmpDataDir();
  setPref(dir, "strip.effect", "edge");
  assert.deepEqual(setZoomLevelPref(dir, 100), {
    strip: { effect: "edge", motion: "slide" },
    view: { zoomLevel: ZOOM_LEVEL_MAX },
  });
  assert.equal(setPref(dir, "strip.motion", "cut")?.view.zoomLevel, ZOOM_LEVEL_MAX);
  assert.deepEqual(setZoomLevelPref(dir, NaN), {
    strip: { effect: "edge", motion: "cut" },
    view: { zoomLevel: 0 },
  });
  assert.equal(loadPrefs(dir).view.zoomLevel, 0);
});
