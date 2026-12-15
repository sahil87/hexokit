import { describe, it, expect } from "vitest";
import {
  DEFAULT_BINDINGS,
  resolveBindings,
  type EffectiveBinding,
  type KeyBinding,
} from "@/lib/keybindings";
import { buildWebChordTable, type WebChordSpec } from "./web-chord-table";

// buildWebChordTable is the native engine's half of the reclaim predicate: it
// must expand tiers exactly as matchesCombo accepts them, apply the same
// kind-"web" gating hasReclaimableMatch applies (ttyOnly/guiOnly out, webOnly
// in, disabled out), and always end with the focus-return Escape spec.

function binding(overrides: Partial<KeyBinding> & { enabled?: boolean }): EffectiveBinding {
  const { enabled = true, ...rest } = overrides;
  return {
    actionId: "x",
    code: "KeyX",
    tier: "cmd",
    scope: "global",
    kind: "builtin",
    label: "x",
    ...rest,
    enabled,
    isDefault: true,
  };
}

describe("buildWebChordTable tier expansion", () => {
  it("expands cmd to plain Ctrl and Meta without Shift off macOS", () => {
    expect(buildWebChordTable([binding({ code: "KeyK", tier: "cmd" })], "other")).toEqual([
      { code: "KeyK", ctrl: true, meta: false, shift: false, alt: false },
      { code: "KeyK", ctrl: false, meta: true, shift: false, alt: false },
      { code: "Escape", ctrl: false, meta: false, shift: false, alt: false },
    ]);
  });

  it("expands cmd and shifted to Meta-only on macOS (leaves plain Ctrl / Shift+Ctrl with the page)", () => {
    expect(buildWebChordTable([binding({ code: "KeyE", tier: "cmd" })], "mac")).toEqual([
      { code: "KeyE", ctrl: false, meta: true, shift: false, alt: false },
      { code: "Escape", ctrl: false, meta: false, shift: false, alt: false },
    ]);
    expect(buildWebChordTable([binding({ code: "KeyN", tier: "shifted" })], "mac")).toEqual([
      { code: "KeyN", ctrl: false, meta: true, shift: true, alt: false },
      { code: "Escape", ctrl: false, meta: false, shift: false, alt: false },
    ]);
  });

  it("expands optcmd to Meta+Alt only", () => {
    expect(buildWebChordTable([binding({ code: "KeyT", tier: "optcmd" })], "mac")).toEqual([
      { code: "KeyT", ctrl: false, meta: true, shift: false, alt: true },
      { code: "Escape", ctrl: false, meta: false, shift: false, alt: false },
    ]);
  });

  it("expands shifted to Shift+Ctrl and Shift+Meta off macOS", () => {
    expect(buildWebChordTable([binding({ code: "KeyN", tier: "shifted" })], "other")).toEqual([
      { code: "KeyN", ctrl: true, meta: false, shift: true, alt: false },
      { code: "KeyN", ctrl: false, meta: true, shift: true, alt: false },
      { code: "Escape", ctrl: false, meta: false, shift: false, alt: false },
    ]);
  });

  it("expands ctrl to plain Ctrl only on every platform", () => {
    for (const platform of ["mac", "other"] as const) {
      expect(buildWebChordTable([binding({ code: "Equal", tier: "ctrl" })], platform)).toEqual([
        { code: "Equal", ctrl: true, meta: false, shift: false, alt: false },
        { code: "Escape", ctrl: false, meta: false, shift: false, alt: false },
      ]);
    }
  });
});

describe("buildWebChordTable gating", () => {
  it("skips disabled, ttyOnly, and guiOnly bindings; keeps webOnly and ungated ones", () => {
    const table = buildWebChordTable([
      binding({ actionId: "off", code: "KeyO", tier: "cmd", enabled: false }),
      binding({ actionId: "tty", code: "KeyT", tier: "cmd", ttyOnly: true }),
      binding({ actionId: "gui", code: "KeyG", tier: "ctrl", guiOnly: true }),
      binding({ actionId: "web", code: "KeyF", tier: "cmd", webOnly: true }),
      binding({ actionId: "global", code: "KeyK", tier: "cmd" }),
    ], "other");
    const codes = table.map((s) => s.code);
    expect(codes).not.toContain("KeyO");
    expect(codes).not.toContain("KeyT");
    expect(codes).not.toContain("KeyG");
    expect(codes).toContain("KeyF");
    expect(codes).toContain("KeyK");
  });

  it("skips a keyless binding (code empty — palette-only on this host)", () => {
    expect(buildWebChordTable([binding({ code: "" })], "other")).toEqual([
      { code: "Escape", ctrl: false, meta: false, shift: false, alt: false },
    ]);
  });
});

describe("buildWebChordTable table shape", () => {
  it("dedupes by the five-tuple and keeps registry order, Escape last", () => {
    const table = buildWebChordTable([
      binding({ actionId: "a", code: "KeyK", tier: "cmd" }),
      binding({ actionId: "b", code: "KeyK", tier: "ctrl" }), // dupes a's ctrl arm
      binding({ actionId: "c", code: "KeyK", tier: "shifted" }),
    ], "other");
    const tuple = (s: WebChordSpec) => `${s.code}:${s.ctrl}:${s.meta}:${s.shift}:${s.alt}`;
    expect(new Set(table.map(tuple)).size).toBe(table.length);
    expect(table).toEqual([
      { code: "KeyK", ctrl: true, meta: false, shift: false, alt: false },
      { code: "KeyK", ctrl: false, meta: true, shift: false, alt: false },
      { code: "KeyK", ctrl: true, meta: false, shift: true, alt: false },
      { code: "KeyK", ctrl: false, meta: true, shift: true, alt: false },
      { code: "Escape", ctrl: false, meta: false, shift: false, alt: false },
    ]);
    expect(table[table.length - 1]?.code).toBe("Escape");
  });
});

describe("buildWebChordTable over the default registry", () => {
  // The shipped defaults resolved for a Win/Linux shell host: browser-reserved
  // chords stay enabled inside the shell, so the full set is in play.
  const bindings = resolveBindings(DEFAULT_BINDINGS, {}, { platform: "other", shell: true });

  it("contains the ⌘K palette chord's ctrl and meta arms off macOS", () => {
    const table = buildWebChordTable(bindings, "other");
    expect(table).toContainEqual({ code: "KeyK", ctrl: true, meta: false, shift: false, alt: false });
    expect(table).toContainEqual({ code: "KeyK", ctrl: false, meta: true, shift: false, alt: false });
  });

  it("on macOS keeps plain Ctrl+E/Ctrl+K with the web guest (only Meta arms reclaimed)", () => {
    const macBindings = resolveBindings(DEFAULT_BINDINGS, {}, { platform: "mac", shell: true });
    const table = buildWebChordTable(macBindings, "mac");
    expect(table).toContainEqual({ code: "KeyE", ctrl: false, meta: true, shift: false, alt: false });
    expect(table).not.toContainEqual({ code: "KeyE", ctrl: true, meta: false, shift: false, alt: false });
    expect(table).toContainEqual({ code: "KeyK", ctrl: false, meta: true, shift: false, alt: false });
    expect(table).not.toContainEqual({ code: "KeyK", ctrl: true, meta: false, shift: false, alt: false });
  });

  it("contains the webOnly ⌘F/⌘L arms and no ttyOnly/guiOnly codes", () => {
    const table = buildWebChordTable(bindings, "other");
    expect(table).toContainEqual({ code: "KeyF", ctrl: true, meta: false, shift: false, alt: false });
    expect(table).toContainEqual({ code: "KeyL", ctrl: true, meta: false, shift: false, alt: false });
    // The ttyOnly split pair and the guiOnly zoom trio are pane/gui chords —
    // they must not be reclaimed from a web guest.
    expect(table.find((s) => s.code === "Backslash")).toBeUndefined();
    expect(table.find((s) => s.code === "Equal")).toBeUndefined();
    expect(table.find((s) => s.code === "Minus" && s.ctrl && !s.shift)).toBeUndefined();
  });

  it("uncaptured carries the web-capture-toggle release chord (⌘⇧G) alongside the rest", () => {
    const table = buildWebChordTable(bindings, "other");
    expect(table).toContainEqual({ code: "KeyG", ctrl: true, meta: false, shift: true, alt: false, keepFocus: true });
    expect(table).toContainEqual({ code: "KeyG", ctrl: false, meta: true, shift: true, alt: false, keepFocus: true });
  });

  it("only the capture toggle's arms carry keepFocus (every other reclaim hops focus to rk)", () => {
    const table = buildWebChordTable(bindings, "other");
    expect(table.filter((s) => s.keepFocus).map((s) => s.code)).toEqual(["KeyG", "KeyG"]);
  });
});

describe("buildWebChordTable captured (web keyboard capture)", () => {
  const bindings = resolveBindings(DEFAULT_BINDINGS, {}, { platform: "other", shell: true });

  it("narrows to the release chord ALONE — both ⌘⇧G arms off macOS, Meta-only on macOS", () => {
    const table = buildWebChordTable(bindings, "other", true);
    expect(table).toEqual([
      { code: "KeyG", ctrl: true, meta: false, shift: true, alt: false, keepFocus: true },
      { code: "KeyG", ctrl: false, meta: true, shift: true, alt: false, keepFocus: true },
    ]);
    const macBindings = resolveBindings(DEFAULT_BINDINGS, {}, { platform: "mac", shell: true });
    expect(buildWebChordTable(macBindings, "mac", true)).toEqual([
      { code: "KeyG", ctrl: false, meta: true, shift: true, alt: false, keepFocus: true },
    ]);
  });

  it("drops Escape while captured, so the page receives it", () => {
    const table = buildWebChordTable(bindings, "other", true);
    expect(table.find((s) => s.code === "Escape")).toBeUndefined();
  });

  it("the palette ⌘K and webOnly ⌘F no longer reclaim once captured", () => {
    const table = buildWebChordTable(bindings, "other", true);
    expect(table.find((s) => s.code === "KeyK")).toBeUndefined();
    expect(table.find((s) => s.code === "KeyF")).toBeUndefined();
  });

  it("follows a remapped release binding", () => {
    const remapped = resolveBindings(
      DEFAULT_BINDINGS,
      { "web-capture-toggle": { code: "KeyU", tier: "shifted" } },
      { platform: "other", shell: true },
    );
    const table = buildWebChordTable(remapped, "other", true);
    expect(table).toEqual([
      { code: "KeyU", ctrl: true, meta: false, shift: true, alt: false, keepFocus: true },
      { code: "KeyU", ctrl: false, meta: true, shift: true, alt: false, keepFocus: true },
    ]);
  });

  it("an unbound release binding leaves an empty captured table (no route back but the verb/palette)", () => {
    const unbound = resolveBindings(
      DEFAULT_BINDINGS,
      { "web-capture-toggle": null },
      { platform: "other", shell: true },
    );
    expect(buildWebChordTable(unbound, "other", true)).toEqual([]);
  });
});

describe("buildWebChordTable terminal zoom chords", () => {
  const zoomSpec = (code: string): WebChordSpec => ({ code, ctrl: false, meta: true, shift: false, alt: true });

  it("carries the mac ⌥⌘ = / − / 0 specs", () => {
    const table = buildWebChordTable(
      resolveBindings(DEFAULT_BINDINGS, {}, { platform: "mac", shell: true }),
      "mac",
    );
    for (const code of ["Equal", "Minus", "Digit0"]) {
      expect(table).toContainEqual(zoomSpec(code));
    }
  });

  it("omits them on Win/Linux where no default chord resolves", () => {
    const table = buildWebChordTable(
      resolveBindings(DEFAULT_BINDINGS, {}, { platform: "other", shell: true }),
      "other",
    );
    for (const code of ["Equal", "Digit0"]) {
      expect(table.some((spec) => spec.code === code && spec.alt)).toBe(false);
    }
  });
});
