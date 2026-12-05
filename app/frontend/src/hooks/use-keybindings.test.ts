import { describe, it, expect, afterEach, vi } from "vitest";
import { cleanup, renderHook, act, waitFor } from "@testing-library/react";
import { useKeybindings } from "./use-keybindings";
import { useMacros } from "./use-macros";
import { KEYBINDINGS_STORAGE_KEY } from "@/lib/keybindings";

afterEach(() => {
  cleanup();
  localStorage.clear();
});

describe("useKeybindings", () => {
  it("resolves the default map (jsdom = non-mac browser host)", () => {
    const { result } = renderHook(() => useKeybindings());
    expect(result.current.host.shell).toBe(false);
    expect(result.current.byAction.get("window-next")).toMatchObject({
      code: "ArrowDown",
      tier: "shifted",
      enabled: true,
      isDefault: true,
    });
    // Browser host: shifted N is browser-reserved.
    expect(result.current.byAction.get("create-session")).toMatchObject({
      enabled: false,
      disabledReason: "reserved",
    });
  });

  it("hydrates from stored diffs", () => {
    localStorage.setItem(
      KEYBINDINGS_STORAGE_KEY,
      JSON.stringify({ "window-next": { code: "KeyU", tier: "shifted" } }),
    );
    const { result } = renderHook(() => useKeybindings());
    expect(result.current.byAction.get("window-next")).toMatchObject({
      code: "KeyU",
      isDefault: false,
    });
  });

  it("setBinding persists the diff and re-renders", () => {
    const { result } = renderHook(() => useKeybindings());
    act(() => {
      result.current.setBinding("window-next", { code: "KeyU", tier: "shifted" });
    });
    expect(result.current.byAction.get("window-next")).toMatchObject({ code: "KeyU" });
    expect(JSON.parse(localStorage.getItem(KEYBINDINGS_STORAGE_KEY) ?? "{}")).toEqual({
      "window-next": { code: "KeyU", tier: "shifted" },
    });
  });

  it("setBinding reports and unbinds the steal victim", () => {
    const { result } = renderHook(() => useKeybindings());
    let stolen: string | null = null;
    act(() => {
      stolen = result.current.setBinding("window-next", { code: "KeyA", tier: "shifted" });
    });
    expect(stolen).toBe("agent-next-waiting");
    expect(result.current.byAction.get("agent-next-waiting")).toMatchObject({
      enabled: false,
      disabledReason: "user",
    });
  });

  it("keeps sibling subscribers in sync within the tab", () => {
    const first = renderHook(() => useKeybindings());
    const second = renderHook(() => useKeybindings());
    act(() => {
      first.result.current.setBinding("window-prev", { code: "KeyJ", tier: "shifted" });
    });
    expect(second.result.current.byAction.get("window-prev")).toMatchObject({ code: "KeyJ" });
  });

  it("resetBinding drops one diff; resetAll drops them all (and the storage key)", () => {
    const { result } = renderHook(() => useKeybindings());
    act(() => {
      result.current.setBinding("window-next", { code: "KeyU", tier: "shifted" });
      result.current.setBinding("window-prev", { code: "KeyJ", tier: "shifted" });
    });
    act(() => {
      result.current.resetBinding("window-next");
    });
    expect(result.current.byAction.get("window-next")).toMatchObject({ code: "ArrowDown", isDefault: true });
    expect(result.current.byAction.get("window-prev")).toMatchObject({ code: "KeyJ" });
    act(() => {
      result.current.resetAll();
    });
    expect(result.current.overrides).toEqual({});
    expect(localStorage.getItem(KEYBINDINGS_STORAGE_KEY)).toBeNull();
  });

  it("re-syncs on the cross-tab storage event", () => {
    const { result } = renderHook(() => useKeybindings());
    act(() => {
      localStorage.setItem(
        KEYBINDINGS_STORAGE_KEY,
        JSON.stringify({ "window-next": { code: "KeyU", tier: "shifted" } }),
      );
      window.dispatchEvent(
        new StorageEvent("storage", { key: KEYBINDINGS_STORAGE_KEY }),
      );
    });
    expect(result.current.byAction.get("window-next")).toMatchObject({ code: "KeyU" });
  });
});

describe("useKeybindings macro-awareness (260730-hbyh)", () => {
  const DISCUSS = {
    actionId: "macro:discuss",
    kind: "macro",
    label: "riff: discuss",
    target: { type: "riff", riff_preset: "discuss" },
  };

  it("surfaces a stored macro in the effective map (unbound without a diff)", () => {
    localStorage.setItem("hexokit-macros", JSON.stringify([DISCUSS]));
    const { result } = renderHook(() => useKeybindings());
    expect(result.current.byAction.get("macro:discuss")).toMatchObject({
      kind: "macro",
      enabled: false,
      disabledReason: "user",
    });
  });

  it("a stored combo diff makes the macro live", () => {
    localStorage.setItem("hexokit-macros", JSON.stringify([DISCUSS]));
    localStorage.setItem(
      KEYBINDINGS_STORAGE_KEY,
      JSON.stringify({ "macro:discuss": { code: "KeyD", tier: "shifted" } }),
    );
    const { result } = renderHook(() => useKeybindings());
    expect(result.current.byAction.get("macro:discuss")).toMatchObject({
      code: "KeyD",
      tier: "shifted",
      enabled: true,
    });
  });

  it("capturing a macro-owned combo for a builtin steals from the macro", () => {
    localStorage.setItem("hexokit-macros", JSON.stringify([DISCUSS]));
    localStorage.setItem(
      KEYBINDINGS_STORAGE_KEY,
      JSON.stringify({ "macro:discuss": { code: "KeyD", tier: "shifted" } }),
    );
    const { result } = renderHook(() => useKeybindings());
    let stolen: string | null = null;
    act(() => {
      stolen = result.current.setBinding("window-next", { code: "KeyD", tier: "shifted" });
    });
    expect(stolen).toBe("macro:discuss");
    expect(result.current.byAction.get("macro:discuss")).toMatchObject({
      enabled: false,
      disabledReason: "user",
    });
  });

  it("setBinding binds a macro (stored as an ordinary diff entry)", () => {
    localStorage.setItem("hexokit-macros", JSON.stringify([DISCUSS]));
    const { result } = renderHook(() => useKeybindings());
    act(() => {
      result.current.setBinding("macro:discuss", { code: "KeyD", tier: "shifted" });
    });
    expect(JSON.parse(localStorage.getItem(KEYBINDINGS_STORAGE_KEY) ?? "{}")).toEqual({
      "macro:discuss": { code: "KeyD", tier: "shifted" },
    });
    expect(result.current.byAction.get("macro:discuss")).toMatchObject({ enabled: true, code: "KeyD" });
  });
});

describe("desktop shortcut preferences", () => {
  afterEach(() => {
    cleanup();
    delete window.runkitShell;
    localStorage.clear();
  });

  function desktopPrefs(viewer: object) {
    let push: (payload: unknown) => void = () => {};
    const set = vi.fn().mockResolvedValue({ ok: true });
    const seed = vi.fn().mockResolvedValue({ ok: true });
    Object.assign(window, {
      runkitShell: {
        version: "test", platform: "linux",
        prefs: {
          get: async () => ({ ok: true, prefs: { viewer } }),
          onChange: (receive: typeof push) => { push = receive; return () => {}; },
          set, seed,
        },
      },
    });
    return { set, seed, broadcast: (next: object) => push({ viewer: next }) };
  }

  it("normalizes old override IDs and riff presets before seeding one value", async () => {
    localStorage.setItem(KEYBINDINGS_STORAGE_KEY, JSON.stringify({
      "operator-console": { code: "KeyJ", tier: "shifted" },
    }));
    localStorage.setItem("hexokit-macros", JSON.stringify([{
      actionId: "macro:plan", label: "Plan", kind: "macro", target: { type: "riff", preset: "plan" },
    }]));
    const shell = desktopPrefs({});
    renderHook(useKeybindings);
    await waitFor(() => expect(shell.seed).toHaveBeenCalledExactlyOnceWith({
      shortcuts: {
        overrides: { "quake-terminal": { code: "KeyJ", tier: "shifted" } },
        macros: [{ actionId: "macro:plan", label: "Plan", kind: "macro", target: { type: "riff", riff_preset: "plan" } }],
      },
    }));
  });

  it("uses the live mirror for stealing, add and remove, and ignores cache storage events", async () => {
    const combo = { code: "F11", tier: "shifted" } as const;
    const macro = { actionId: "macro:existing", label: "Existing", kind: "macro", target: { type: "riff", riff_preset: "plan" } };
    const incoming = { overrides: { [macro.actionId]: combo }, macros: [macro] };
    const shell = desktopPrefs({ shortcuts: incoming });
    // Hold replies so edits must compose against the optimistic mirror.
    const replies: (() => void)[] = [];
    shell.set.mockImplementation(() => new Promise((resolve) => replies.push(() => resolve({ ok: true }))));
    const { result } = renderHook(() => ({ keys: useKeybindings(), macros: useMacros() }));
    await waitFor(() => expect(result.current.keys.byAction.get(macro.actionId)?.code).toBe("F11"));

    localStorage.removeItem(KEYBINDINGS_STORAGE_KEY);
    act(() => window.dispatchEvent(new StorageEvent("storage", { key: KEYBINDINGS_STORAGE_KEY })));
    expect(result.current.keys.overrides).toEqual(incoming.overrides);

    act(() => {
      expect(result.current.keys.setBinding("palette-open", combo)).toBe(macro.actionId);
      result.current.macros.addMacro("New", { type: "riff", riff_preset: "new" });
      result.current.macros.removeMacro(macro.actionId);
    });
    const added = { actionId: "macro:new", label: "New", kind: "macro", target: { type: "riff", riff_preset: "new" } };
    const stolen = { [macro.actionId]: null, "palette-open": combo };
    const final = { overrides: { "palette-open": combo }, macros: [added] };
    expect(shell.set.mock.calls).toEqual([
      ["viewer.shortcuts", { overrides: stolen, macros: [macro] }],
      ["viewer.shortcuts", { overrides: stolen, macros: [macro, added] }],
      ["viewer.shortcuts", final],
    ]);
    await act(async () => {
      shell.broadcast({ shortcuts: final });
      for (const reply of replies) reply();
    });
    expect(result.current.keys.overrides).toEqual(final.overrides);
    expect(result.current.macros.macros).toEqual([added]);
    expect(JSON.parse(localStorage.getItem(KEYBINDINGS_STORAGE_KEY) ?? "{}")).toEqual(final.overrides);
  });
});
