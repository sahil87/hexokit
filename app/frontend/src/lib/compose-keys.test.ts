import { describe, it, expect, vi, afterEach } from "vitest";
import {
  classifyComposeEnter,
  composeInsertKeycap,
  composeInsertPill,
  composeSubmitKeycap,
  composeSubmitPill,
  type ComposeKeyInput,
  type ComposeSurface,
} from "./compose-keys";

function key(overrides: Partial<ComposeKeyInput> = {}): ComposeKeyInput {
  return {
    key: "Enter",
    shiftKey: false,
    metaKey: false,
    ctrlKey: false,
    altKey: false,
    isComposing: false,
    ...overrides,
  };
}

const SINGLE_PANE_SURFACES: ComposeSurface[] = ["strip", "quake"];
const ALL_SURFACES: ComposeSurface[] = ["strip", "quake", "broadcast"];

describe("classifyComposeEnter", () => {
  it("plain Enter submits on strip and quake, stays default (local newline) on broadcast", () => {
    expect(classifyComposeEnter(key(), "strip")).toBe("submit");
    expect(classifyComposeEnter(key(), "quake")).toBe("submit");
    expect(classifyComposeEnter(key(), "broadcast")).toBe("default");
  });

  it("Cmd/Ctrl+Enter submits on all three surfaces", () => {
    for (const surface of ALL_SURFACES) {
      expect(classifyComposeEnter(key({ metaKey: true }), surface)).toBe("submit");
      expect(classifyComposeEnter(key({ ctrlKey: true }), surface)).toBe("submit");
    }
  });

  it("Alt+Enter inserts without sending on strip and quake, stays default (disabled) on broadcast", () => {
    for (const surface of SINGLE_PANE_SURFACES) {
      expect(classifyComposeEnter(key({ altKey: true }), surface)).toBe("insert");
    }
    expect(classifyComposeEnter(key({ altKey: true }), "broadcast")).toBe("default");
  });

  it("Shift+Enter stays default (local newline) on all three surfaces", () => {
    for (const surface of ALL_SURFACES) {
      expect(classifyComposeEnter(key({ shiftKey: true }), surface)).toBe("default");
    }
  });

  it("Shift+Cmd/Ctrl+Enter falls through (default) on all three surfaces so zen-toggle fires", () => {
    for (const surface of ALL_SURFACES) {
      expect(classifyComposeEnter(key({ metaKey: true, shiftKey: true }), surface)).toBe("default");
      expect(classifyComposeEnter(key({ ctrlKey: true, shiftKey: true }), surface)).toBe("default");
      expect(
        classifyComposeEnter(key({ metaKey: true, shiftKey: true, altKey: true }), surface),
      ).toBe("default");
    }
  });

  it("modifier precedence: shift-less meta/ctrl beats alt; alt outranks shift on single-pane surfaces", () => {
    for (const surface of ALL_SURFACES) {
      expect(classifyComposeEnter(key({ ctrlKey: true, altKey: true }), surface)).toBe("submit");
    }
    for (const surface of SINGLE_PANE_SURFACES) {
      expect(classifyComposeEnter(key({ altKey: true, shiftKey: true }), surface)).toBe("insert");
    }
    expect(classifyComposeEnter(key({ altKey: true, shiftKey: true }), "broadcast")).toBe("default");
  });

  it("IME-composing Enter is never intercepted on any surface", () => {
    for (const surface of ALL_SURFACES) {
      expect(classifyComposeEnter(key({ isComposing: true }), surface)).toBe("default");
      expect(classifyComposeEnter(key({ isComposing: true, metaKey: true }), surface)).toBe("default");
      expect(classifyComposeEnter(key({ isComposing: true, ctrlKey: true }), surface)).toBe("default");
      expect(classifyComposeEnter(key({ isComposing: true, altKey: true }), surface)).toBe("default");
    }
  });

  it("non-Enter keys always return default on all surfaces", () => {
    for (const surface of ALL_SURFACES) {
      expect(classifyComposeEnter(key({ key: "a" }), surface)).toBe("default");
      expect(classifyComposeEnter(key({ key: "Escape", metaKey: true }), surface)).toBe("default");
      expect(classifyComposeEnter(key({ key: "Tab", altKey: true }), surface)).toBe("default");
    }
  });
});

describe("compose keycap helpers", () => {
  afterEach(() => vi.unstubAllGlobals());

  it("formats submit, insert, and compact pills for macOS", () => {
    vi.stubGlobal("navigator", { platform: "MacIntel", userAgent: "test" });
    expect(composeSubmitKeycap()).toBe("⌘Enter");
    expect(composeInsertKeycap()).toBe("⌥Enter");
    expect(composeInsertPill()).toBe("⌥⏎");
    expect(composeSubmitPill()).toBe("⏎");
  });

  it("formats submit, insert, and compact pills for non-mac platforms", () => {
    expect(composeSubmitKeycap()).toBe("Ctrl+Enter");
    expect(composeInsertKeycap()).toBe("Alt+Enter");
    expect(composeInsertPill()).toBe("Alt+⏎");
    expect(composeSubmitPill()).toBe("⏎");
  });
});
