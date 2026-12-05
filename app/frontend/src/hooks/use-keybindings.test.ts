import { describe, it, expect, afterEach, vi } from "vitest";
import { cleanup, renderHook, act, waitFor } from "@testing-library/react";
import { useKeybindings } from "./use-keybindings";
import { useMacros } from "./use-macros";
import { KEYBINDINGS_STORAGE_KEY } from "@/lib/keybindings";
import type { MacroAction } from "@/lib/macros";
import type { ViewerShortcuts } from "@/lib/viewer-prefs";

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

  function desktopPrefs(viewer: object, get = async (): Promise<unknown> => ({ ok: true, prefs: { viewer } })) {
    let push: (payload: unknown) => void = () => {};
    const set = vi.fn().mockResolvedValue({ ok: true });
    const seed = vi.fn().mockResolvedValue({ ok: true });
    Object.assign(window, {
      runkitShell: {
        version: "test", platform: "linux",
        prefs: {
          get,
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
    // Hold replies to verify the working copy stays ahead of the confirmed write.
    const replies: (() => void)[] = [];
    shell.set.mockImplementation(() => new Promise((resolve) => replies.push(() => resolve({ ok: true }))));
    const { result } = renderHook(() => ({ keys: useKeybindings(), macros: useMacros() }));
    await waitFor(() => expect(result.current.keys.byAction.get(macro.actionId)?.code).toBe("F11"));

    localStorage.removeItem(KEYBINDINGS_STORAGE_KEY);
    act(() => window.dispatchEvent(new StorageEvent("storage", { key: KEYBINDINGS_STORAGE_KEY })));
    expect(result.current.keys.overrides).toEqual(incoming.overrides);

    const added = { actionId: "macro:new", label: "New", kind: "macro", target: { type: "riff", riff_preset: "new" } };
    const stolen = { [macro.actionId]: null, "palette-open": combo };
    let confirmation: Promise<string | null> | undefined;
    act(() => {
      expect(result.current.keys.setBinding("palette-open", combo)).toBe(macro.actionId);
      confirmation = result.current.macros.addMacroWithConfirmation("New", { type: "riff", riff_preset: "new" });
    });
    expect(shell.set.mock.calls).toEqual([
      ["viewer.shortcuts", { overrides: stolen, macros: [macro] }],
    ]);
    expect(result.current.macros.macros).toEqual([macro, added]);
    // The acknowledgement alone confirms the first write.
    await act(async () => replies[0]());
    expect(shell.set).toHaveBeenLastCalledWith("viewer.shortcuts", { overrides: stolen, macros: [macro, added] });

    await act(async () => {
      shell.broadcast({ shortcuts: { overrides: stolen, macros: [macro, added] } });
      replies[1]();
      expect(await confirmation).toBe(added.actionId);
    });
    act(() => result.current.macros.removeMacro(macro.actionId));
    const final = { overrides: { "palette-open": combo }, macros: [added] };
    expect(shell.set).toHaveBeenLastCalledWith("viewer.shortcuts", final);
    await act(async () => {
      shell.broadcast({ shortcuts: final });
      replies[2]();
    });
    expect(result.current.keys.overrides).toEqual(final.overrides);
    expect(result.current.macros.macros).toEqual([added]);
    expect(JSON.parse(localStorage.getItem(KEYBINDINGS_STORAGE_KEY) ?? "{}")).toEqual(final.overrides);
  });

  const oldMacro: MacroAction = {
    actionId: "macro:old", label: "Old", kind: "macro", target: { type: "riff", riff_preset: "plan" },
  };
  const newTarget = { type: "riff", riff_preset: "new" } as const;
  const nextCombo = { code: "F10", tier: "shifted" } as const;
  const oldCombo = { code: "F9", tier: "shifted" } as const;
  const initial: ViewerShortcuts = { overrides: { "macro:old": oldCombo }, macros: [oldMacro] };

  function heldWrites(get?: () => Promise<unknown>) {
    const shell = desktopPrefs({ shortcuts: initial }, get);
    const pending: { shortcuts: ViewerShortcuts; reply: (ack: unknown) => void }[] = [];
    shell.set.mockImplementation((_key: string, shortcuts: ViewerShortcuts) =>
      new Promise((reply) => { pending.push({ shortcuts, reply }); }),
    );
    async function settle(ok = true, afterWrite?: ViewerShortcuts) {
      const write = pending.shift();
      if (!write) throw new Error("No shortcut write to settle");
      await act(async () => {
        if (ok) shell.broadcast({ shortcuts: write.shortcuts });
        if (afterWrite) shell.broadcast({ shortcuts: afterWrite });
        write.reply({ ok });
      });
      return write.shortcuts;
    }
    return { ...shell, settle };
  }

  const newMacro: MacroAction = {
    actionId: "macro:new", kind: "macro", label: "New", target: newTarget,
  };

  function renderShortcuts() {
    return renderHook(() => ({ macros: useMacros(), keys: useKeybindings() }));
  }

  it("applies add and remove immediately and writes them in order", async () => {
    const shell = heldWrites();
    const { result } = renderShortcuts();
    await waitFor(() => expect(result.current.macros.macros).toEqual([oldMacro]));
    act(() => {
      expect(result.current.macros.addMacro("New", newTarget)).toBe(newMacro.actionId);
      result.current.macros.removeMacro(oldMacro.actionId);
    });
    expect(result.current.macros.macros).toEqual([newMacro]);
    expect(result.current.keys.overrides).toEqual({});
    expect(shell.set).toHaveBeenCalledTimes(1);
    expect(await shell.settle()).toEqual({ ...initial, macros: [oldMacro, newMacro] });
    expect(await shell.settle()).toEqual({ overrides: {}, macros: [newMacro] });
  });

  it("applies a removal before computing the id for a same-label add", async () => {
    const shell = heldWrites();
    const { result } = renderShortcuts();
    await waitFor(() => expect(result.current.macros.macros).toEqual([oldMacro]));
    act(() => {
      result.current.macros.removeMacro(oldMacro.actionId);
      expect(result.current.macros.addMacro("Old", newTarget)).toBe(oldMacro.actionId);
    });
    const replacement = { ...oldMacro, target: newTarget };
    expect(result.current.macros.macros).toEqual([replacement]);
    expect(shell.set).toHaveBeenCalledTimes(1);
    expect(await shell.settle()).toEqual({ overrides: {}, macros: [] });
    expect(await shell.settle()).toEqual({ overrides: {}, macros: [replacement] });
  });

  it("binds the macro created by this view when a foreign write claims its id", async () => {
    const shell = heldWrites();
    const { result } = renderShortcuts();
    await waitFor(() => expect(result.current.macros.macros).toEqual([oldMacro]));
    let confirmation!: Promise<string | null>;
    act(() => {
      result.current.keys.setBinding("window-next", nextCombo);
      confirmation = result.current.macros.addMacroWithConfirmation("New", newTarget);
      expect(result.current.keys.setBinding(newMacro.actionId, oldCombo)).toBe(oldMacro.actionId);
    });
    const working = {
      overrides: { [oldMacro.actionId]: null, "window-next": nextCombo, [newMacro.actionId]: oldCombo },
      macros: [oldMacro, newMacro],
    };
    const foreign = { ...initial, macros: [oldMacro, { ...newMacro, target: oldMacro.target }] };
    expect(result.current.keys.overrides).toEqual(working.overrides);
    expect(result.current.macros.macros).toEqual(working.macros);
    expect(shell.set).toHaveBeenCalledTimes(1);

    await shell.settle(true, foreign);
    expect(result.current.macros.macros).toEqual(working.macros);
    expect(await shell.settle()).toEqual(working);
    await expect(confirmation).resolves.toBe(newMacro.actionId);

    act(() => shell.broadcast({ shortcuts: foreign }));
    expect(result.current.macros.macros).toEqual(foreign.macros);
    expect(result.current.keys.overrides).toEqual(foreign.overrides);
  });

  it("returns a macro conflict synchronously while an unrelated write is in flight", async () => {
    const shell = heldWrites();
    const { result } = renderShortcuts();
    await waitFor(() => expect(result.current.macros.macros).toEqual([oldMacro]));
    act(() => {
      result.current.keys.setBinding("window-prev", nextCombo);
      expect(result.current.keys.setBinding("window-next", oldCombo)).toBe(oldMacro.actionId);
    });
    const overrides = { [oldMacro.actionId]: null, "window-prev": nextCombo, "window-next": oldCombo };
    expect(result.current.keys.overrides).toEqual(overrides);
    await shell.settle();
    expect(await shell.settle()).toEqual({ ...initial, overrides });
  });

  it("replays startup edits on the loaded snapshot and rejects a colliding add and its binding", async () => {
    localStorage.setItem(KEYBINDINGS_STORAGE_KEY, JSON.stringify({ "window-prev": oldCombo }));
    let read: (payload: unknown) => void = () => {};
    const shell = heldWrites(() => new Promise((resolve) => { read = resolve; }));
    const { result } = renderShortcuts();
    let confirmation!: Promise<string | null>;
    const bound = vi.fn();
    act(() => {
      confirmation = result.current.macros.addMacroWithConfirmation("New", newTarget);
      result.current.keys.setBindingWithConfirmation(newMacro.actionId, oldCombo, bound);
      expect(result.current.keys.setBinding("window-next", oldCombo)).toBe(newMacro.actionId);
    });
    expect(result.current.macros.macros).toEqual([newMacro]);
    expect(shell.set).not.toHaveBeenCalled();

    // Even an identical definition from another view is a different creation.
    const fromMain = { ...initial, macros: [oldMacro, newMacro] };
    await act(async () => read({ ok: true, prefs: { viewer: { shortcuts: fromMain } } }));
    const final = { ...fromMain, overrides: { [oldMacro.actionId]: null, "window-next": oldCombo } };
    expect(await shell.settle()).toEqual(final);
    await expect(confirmation).resolves.toBeNull();
    expect(bound).toHaveBeenCalledExactlyOnceWith(null);
    expect(shell.set).toHaveBeenCalledTimes(1);
    expect(result.current.keys.overrides).toEqual(final.overrides);
  });

  it("keeps the startup working copy visible and replays it over a newer app snapshot", async () => {
    localStorage.setItem("hexokit-macros", JSON.stringify([oldMacro]));
    let read: (payload: unknown) => void = () => {};
    const shell = heldWrites(() => new Promise((resolve) => { read = resolve; }));
    const { result } = renderShortcuts();
    act(() => {
      result.current.macros.addMacro("New", newTarget);
      result.current.macros.removeMacro(oldMacro.actionId);
    });

    const remote = { ...oldMacro, actionId: "macro:remote", label: "Remote" };
    act(() => shell.broadcast({ shortcuts: { ...initial, macros: [oldMacro, remote] } }));
    expect(result.current.macros.macros).toEqual([newMacro]);
    expect(shell.set).not.toHaveBeenCalled();

    await act(async () => read({ ok: true, prefs: { viewer: { shortcuts: initial } } }));
    expect(await shell.settle()).toEqual({ overrides: {}, macros: [remote, newMacro] });
  });

  it("rebases subsequent edits after app refuses an add and never writes its dependent binding", async () => {
    const shell = heldWrites();
    const { result } = renderShortcuts();
    await waitFor(() => expect(result.current.macros.macros).toEqual([oldMacro]));
    let confirmation!: Promise<string | null>;
    act(() => {
      confirmation = result.current.macros.addMacroWithConfirmation("New", newTarget);
      expect(result.current.keys.setBinding(newMacro.actionId, oldCombo)).toBe(oldMacro.actionId);
      result.current.keys.setBinding("window-next", nextCombo);
    });
    expect(result.current.keys.overrides).toEqual({
      [oldMacro.actionId]: null, [newMacro.actionId]: oldCombo, "window-next": nextCombo,
    });
    await shell.settle(false);
    await expect(confirmation).resolves.toBeNull();
    expect(result.current.macros.macros).toEqual([oldMacro]);
    const final = { ...initial, overrides: { ...initial.overrides, "window-next": nextCombo } };
    expect(await shell.settle()).toEqual(final);
    expect(result.current.keys.overrides).toEqual(final.overrides);
  });

  it("rejects every edit coalesced into a refused write and can save a fresh edit after rollback", async () => {
    const shell = heldWrites();
    const { result } = renderShortcuts();
    await waitFor(() => expect(result.current.macros.macros).toEqual([oldMacro]));
    let first!: Promise<string | null>;
    let second!: Promise<string | null>;
    act(() => {
      result.current.keys.setBinding("window-next", nextCombo);
      first = result.current.macros.addMacroWithConfirmation("New", newTarget);
      second = result.current.macros.addMacroWithConfirmation("Other", newTarget);
    });
    await shell.settle();
    expect((await shell.settle(false)).macros.map(({ actionId }) => actionId)).toEqual([
      oldMacro.actionId, newMacro.actionId, "macro:other",
    ]);
    await expect(Promise.all([first, second])).resolves.toEqual([null, null]);
    expect(result.current.macros.macros).toEqual([oldMacro]);
    expect(result.current.keys.overrides).toEqual({ ...initial.overrides, "window-next": nextCombo });

    act(() => result.current.macros.addMacro("New", newTarget));
    expect((await shell.settle()).macros).toEqual([oldMacro, newMacro]);
  });

  it("preserves the shortcut mirror and its cache for a font-only broadcast", async () => {
    const shortcuts = {
      overrides: { "window-next": { code: "F9", tier: "shifted" } },
      macros: [{ actionId: "macro:discuss", kind: "macro", label: "Discuss", target: { type: "riff", riff_preset: "discuss" } }],
    };
    const shell = desktopPrefs({ shortcuts });
    const { result } = renderHook(() => ({ keys: useKeybindings(), macros: useMacros() }));
    await waitFor(() => expect(result.current.keys.byAction.get("window-next")?.code).toBe("F9"));
    const before = result.current;
    const write = vi.spyOn(Storage.prototype, "setItem");
    try {
      act(() => shell.broadcast({ terminalFontSize: 16, shortcuts }));
      expect(write.mock.calls.map(([key]) => key)).toEqual(["hexokit-terminal-font-size"]);
      expect(result.current.keys.bindings).toBe(before.keys.bindings);
      expect(result.current.macros.macros).toBe(before.macros.macros);

      act(() => shell.broadcast({ terminalFontSize: 16, shortcuts: { ...shortcuts, macros: [] } }));
      expect(result.current.macros.macros).toEqual([]);
    } finally {
      write.mockRestore();
    }
  });
});
