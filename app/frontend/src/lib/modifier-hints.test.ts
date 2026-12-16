import { describe, expect, it } from "vitest";
import {
  classifyHeldModifier,
  completionKeyLabel,
  isHostSquareHintTier,
  isModifierOnlyKey,
  modifierHintForBinding,
} from "./modifier-hints";
import { DEFAULT_BINDINGS, resolveBindings, type BindingHost } from "./keybindings";

const SHELL_MAC: BindingHost = { platform: "mac", shell: true };
const SHELL_OTHER: BindingHost = { platform: "other", shell: true };

describe("isModifierOnlyKey", () => {
  it("recognizes modifier codes and keys while rejecting letters/digits", () => {
    expect(isModifierOnlyKey({ code: "MetaLeft", key: "Meta" })).toBe(true);
    expect(isModifierOnlyKey({ code: "AltRight", key: "Alt" })).toBe(true);
    expect(isModifierOnlyKey({ key: "Shift" })).toBe(true);
    expect(isModifierOnlyKey({ code: "KeyK", key: "k" })).toBe(false);
    expect(isModifierOnlyKey({ code: "Digit1", key: "1" })).toBe(false);
  });
});

describe("classifyHeldModifier", () => {
  it("classifies pure macOS modifier tiers", () => {
    const base = { metaKey: false, ctrlKey: false, shiftKey: false, altKey: false };
    expect(classifyHeldModifier({ ...base, metaKey: true }, "mac")).toBe("cmd");
    expect(classifyHeldModifier({ ...base, metaKey: true, altKey: true }, "mac")).toBe("optcmd");
    expect(classifyHeldModifier({ ...base, metaKey: true, shiftKey: true }, "mac")).toBe("shifted");
    expect(classifyHeldModifier({ ...base, ctrlKey: true }, "mac")).toBe("ctrl");
    expect(classifyHeldModifier({ ...base, metaKey: true, altKey: true, shiftKey: true }, "mac")).toBeNull();
    expect(classifyHeldModifier(base, "mac")).toBeNull();
  });

  it("classifies pure Win/Linux modifier tiers", () => {
    const base = { metaKey: false, ctrlKey: false, shiftKey: false, altKey: false };
    expect(classifyHeldModifier({ ...base, ctrlKey: true, shiftKey: true }, "other")).toBe("shifted");
    expect(classifyHeldModifier({ ...base, altKey: true }, "other")).toBe("alt");
    expect(classifyHeldModifier({ ...base, ctrlKey: true }, "other")).toBe("ctrl");
    expect(classifyHeldModifier({ ...base, ctrlKey: true, altKey: true }, "other")).toBeNull();
  });
});

describe("completionKeyLabel", () => {
  it("formats letters, digits, and punctuation concisely", () => {
    expect(completionKeyLabel("KeyS")).toBe("S");
    expect(completionKeyLabel("Digit2")).toBe("2");
    expect(completionKeyLabel("BracketLeft")).toBe("[");
    expect(completionKeyLabel("BracketRight")).toBe("]");
    expect(completionKeyLabel("Backslash")).toBe("\\");
    expect(completionKeyLabel("Semicolon")).toBe(";");
    expect(completionKeyLabel("Comma")).toBe(",");
    expect(completionKeyLabel("")).toBe("");
  });
});

describe("modifierHintForBinding", () => {
  it("returns completion key only when held tier matches the enabled binding tier", () => {
    const mac = resolveBindings(DEFAULT_BINDINGS, {}, SHELL_MAC);
    const byId = new Map(mac.map((b) => [b.actionId, b]));
    expect(modifierHintForBinding(byId.get("sidebar-toggle"), "cmd")).toBe("S");
    expect(modifierHintForBinding(byId.get("sidebar-toggle"), "optcmd")).toBeNull();
    expect(modifierHintForBinding(byId.get("code-toggle"), "optcmd")).toBe("2");
    expect(modifierHintForBinding(byId.get("code-toggle"), "cmd")).toBeNull();
    expect(modifierHintForBinding(byId.get("split-horizontal"), "cmd")).toBe("\\");
    expect(modifierHintForBinding(byId.get("split-vertical"), "shifted")).toBe("\\");
    expect(modifierHintForBinding(byId.get("split-vertical"), "cmd")).toBeNull();

    const win = resolveBindings(DEFAULT_BINDINGS, {}, SHELL_OTHER);
    const winById = new Map(win.map((b) => [b.actionId, b]));
    expect(modifierHintForBinding(winById.get("sidebar-toggle"), "shifted")).toBe("S");
    expect(modifierHintForBinding(winById.get("code-toggle"), "shifted")).toBe("2");
    expect(modifierHintForBinding(winById.get("sidebar-toggle"), "alt")).toBeNull();
  });
});

describe("isHostSquareHintTier", () => {
  it("maps cmd on darwin and alt on non-darwin", () => {
    expect(isHostSquareHintTier("cmd", "darwin")).toBe(true);
    expect(isHostSquareHintTier("optcmd", "darwin")).toBe(false);
    expect(isHostSquareHintTier("alt", "linux")).toBe(true);
    expect(isHostSquareHintTier("shifted", "linux")).toBe(false);
    expect(isHostSquareHintTier(null, "darwin")).toBe(false);
  });
});
