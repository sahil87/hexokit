import { describe, it, expect, vi, afterEach } from "vitest";
import { cleanup, renderHook } from "@testing-library/react";
import { useKeybindingDispatch } from "./use-keybinding-dispatch";
import { KEYBINDINGS_STORAGE_KEY } from "@/lib/keybindings";
import { MACROS_STORAGE_KEY } from "@/lib/macros";

function press(
  init: KeyboardEventInit & { code: string },
  target: Window | HTMLElement = window,
): KeyboardEvent {
  const event = new KeyboardEvent("keydown", { bubbles: true, cancelable: true, ...init });
  target.dispatchEvent(event);
  return event;
}

afterEach(() => {
  // No vitest globals in this project, so RTL cannot auto-register its
  // cleanup — unmount explicitly or window listeners leak across tests.
  cleanup();
  localStorage.clear();
  document.body.innerHTML = "";
});

describe("useKeybindingDispatch", () => {
  it("runs the handler and prevents default for a matched enabled binding", () => {
    const next = vi.fn();
    renderHook(() => useKeybindingDispatch({ "window-next": next }));
    const event = press({ code: "ArrowDown", shiftKey: true, ctrlKey: true });
    expect(next).toHaveBeenCalledTimes(1);
    expect(event.defaultPrevented).toBe(true);
  });

  it("falls through (no preventDefault) when the matched binding has no handler", () => {
    renderHook(() => useKeybindingDispatch({ "window-next": undefined }));
    const event = press({ code: "ArrowDown", shiftKey: true, ctrlKey: true });
    expect(event.defaultPrevented).toBe(false);
  });

  it("ignores events something else already claimed (defaultPrevented)", () => {
    const next = vi.fn();
    renderHook(() => useKeybindingDispatch({ "window-next": next }));
    const claimed = new KeyboardEvent("keydown", {
      code: "ArrowDown",
      shiftKey: true,
      ctrlKey: true,
      bubbles: true,
      cancelable: true,
    });
    claimed.preventDefault();
    window.dispatchEvent(claimed);
    expect(next).not.toHaveBeenCalled();
  });

  it("ignoreInputs bindings fire even inside a text input (overlay toggle)", () => {
    const toggle = vi.fn();
    renderHook(() => useKeybindingDispatch({ "shortcuts-overlay": toggle }));
    const input = document.createElement("input");
    document.body.appendChild(input);
    press({ code: "Slash", shiftKey: true, ctrlKey: true }, input);
    expect(toggle).toHaveBeenCalledTimes(1);
  });

  it("compose-toggle (⌘I mac / ⇧Ctrl+E) closes the strip from its own focused textarea (260801-sm6g)", () => {
    // The compose strip is a plain <textarea> — exactly what shouldSuppressChord
    // gates. compose-toggle carries ignoreInputs so the chord can CLOSE the
    // strip while the user is typing in it; this pins that end-to-end through
    // the real DEFAULT_BINDINGS entry (not a stand-in binding).
    const toggle = vi.fn();
    renderHook(() => useKeybindingDispatch({ "compose-toggle": toggle }));
    const textarea = document.createElement("textarea");
    document.body.appendChild(textarea);
    textarea.focus();
    const event = press({ code: "KeyE", shiftKey: true, ctrlKey: true }, textarea);
    expect(toggle).toHaveBeenCalledTimes(1);
    expect(event.defaultPrevented).toBe(true);
  });

  it("the tile toggles (⇧Ctrl+1/2/3) fire from the compose textarea (ignoreInputs)", () => {
    // Same rationale as compose-toggle: chrome toggles are modifier combos
    // that never insert text, so drafting in the strip must not swallow them.
    // Pinned through the real DEFAULT_BINDINGS rows, one per surface digit.
    const handlers = { "tty-toggle": vi.fn(), "code-toggle": vi.fn(), "web-toggle": vi.fn() };
    renderHook(() => useKeybindingDispatch(handlers));
    const textarea = document.createElement("textarea");
    document.body.appendChild(textarea);
    textarea.focus();
    for (const [code, handler] of [
      ["Digit1", handlers["tty-toggle"]],
      ["Digit2", handlers["code-toggle"]],
      ["Digit3", handlers["web-toggle"]],
    ] as const) {
      press({ code, shiftKey: true, ctrlKey: true }, textarea);
      expect(handler).toHaveBeenCalledTimes(1);
    }
  });

  it("the navigation family (arrows + history) fires from the compose textarea (ignoreInputs)", () => {
    // A fresh desktop navigation lands focus in the compose strip's textarea,
    // so the NEXT tab/session/history chord targets a TEXTAREA; without the
    // flag the walk would die after one step. Pinned through the real
    // DEFAULT_BINDINGS rows on the base (Win/Linux) face — jsdom is a non-mac
    // host, so the shifted tier is the one that resolves here.
    const handlers = {
      "window-prev": vi.fn(),
      "window-next": vi.fn(),
      "session-prev": vi.fn(),
      "session-next": vi.fn(),
      "go-back": vi.fn(),
      "go-forward": vi.fn(),
    };
    renderHook(() => useKeybindingDispatch(handlers));
    const textarea = document.createElement("textarea");
    document.body.appendChild(textarea);
    textarea.focus();
    for (const [code, handler] of [
      ["ArrowUp", handlers["window-prev"]],
      ["ArrowDown", handlers["window-next"]],
      ["ArrowLeft", handlers["session-prev"]],
      ["ArrowRight", handlers["session-next"]],
      ["BracketLeft", handlers["go-back"]],
      ["BracketRight", handlers["go-forward"]],
    ] as const) {
      const event = press({ code, shiftKey: true, ctrlKey: true }, textarea);
      expect(handler, code).toHaveBeenCalledTimes(1);
      expect(event.defaultPrevented, code).toBe(true);
    }
  });

  it("non-ignoreInputs bindings and user macros fire inside [data-compose-strip] but stay suppressed in other textareas", () => {
    // Rebind window-fix-name-operator and a user macro onto Win/Linux-enabled
    // combos (jsdom is a non-mac browser host); fork-window already ships on
    // Shift+Ctrl+B without ignoreInputs.
    localStorage.setItem(
      MACROS_STORAGE_KEY,
      JSON.stringify([
        { actionId: "macro:quick", kind: "macro", label: "Quick", target: { type: "riff", riff_preset: "discuss" } },
      ]),
    );
    localStorage.setItem(
      KEYBINDINGS_STORAGE_KEY,
      JSON.stringify({
        "window-fix-name-operator": { code: "KeyU", tier: "shifted" },
        "rename-window": { code: "KeyY", tier: "shifted" },
        "macro:quick": { code: "KeyM", tier: "shifted" },
      }),
    );

    const fixName = vi.fn();
    const rename = vi.fn();
    const nextWaiting = vi.fn();
    const macro = vi.fn();
    renderHook(() =>
      useKeybindingDispatch({
        "window-fix-name-operator": fixName,
        "rename-window": rename,
        "agent-next-waiting": nextWaiting,
        "macro:quick": macro,
      }),
    );

    const strip = document.createElement("div");
    strip.setAttribute("data-compose-strip", "");
    const composeTextarea = document.createElement("textarea");
    strip.appendChild(composeTextarea);
    const plainTextarea = document.createElement("textarea");
    document.body.append(strip, plainTextarea);

    // Inside [data-compose-strip], every non-ignoreInputs binding fires.
    composeTextarea.focus();
    for (const [code, handler] of [
      ["KeyU", fixName],
      ["KeyY", rename],
      ["KeyA", nextWaiting],
      ["KeyM", macro],
    ] as const) {
      const event = press({ code, shiftKey: true, ctrlKey: true }, composeTextarea);
      expect(handler, `compose:${code}`).toHaveBeenCalledTimes(1);
      expect(event.defaultPrevented, `compose:${code}`).toBe(true);
    }

    // Outside [data-compose-strip] (e.g., Quake drawer or form textarea), all stay suppressed.
    plainTextarea.focus();
    for (const [code, handler] of [
      ["KeyU", fixName],
      ["KeyY", rename],
      ["KeyA", nextWaiting],
      ["KeyM", macro],
    ] as const) {
      const event = press({ code, shiftKey: true, ctrlKey: true }, plainTextarea);
      expect(handler, `plain:${code}`).toHaveBeenCalledTimes(1);
      expect(event.defaultPrevented, `plain:${code}`).toBe(false);
    }
  });

  it("honors overrides (rebound chord dispatches, default chord falls through)", () => {
    localStorage.setItem(
      KEYBINDINGS_STORAGE_KEY,
      JSON.stringify({ "window-next": { code: "KeyU", tier: "shifted" } }),
    );
    const next = vi.fn();
    renderHook(() => useKeybindingDispatch({ "window-next": next }));
    press({ code: "ArrowDown", shiftKey: true, ctrlKey: true });
    expect(next).not.toHaveBeenCalled();
    press({ code: "KeyU", shiftKey: true, ctrlKey: true });
    expect(next).toHaveBeenCalledTimes(1);
  });

  it("browser-reserved bindings never dispatch (jsdom is a browser host)", () => {
    const create = vi.fn();
    renderHook(() => useKeybindingDispatch({ "create-server": create }));
    const event = press({ code: "KeyN", shiftKey: true, ctrlKey: true });
    expect(create).not.toHaveBeenCalled();
    expect(event.defaultPrevented).toBe(false);
  });

  it("unregisters on unmount", () => {
    const next = vi.fn();
    const { unmount } = renderHook(() => useKeybindingDispatch({ "window-next": next }));
    unmount();
    press({ code: "ArrowDown", shiftKey: true, ctrlKey: true });
    expect(next).not.toHaveBeenCalled();
  });

  describe("scoped-beats-global precedence (260730-n789)", () => {
    // jsdom is a non-mac host, so recreate the mac ⌘[ shape via an override:
    // go-back (global) rebound onto the board pane-cycle's cmd+[ combo.
    const shareBracketLeft = () =>
      localStorage.setItem(
        KEYBINDINGS_STORAGE_KEY,
        JSON.stringify({ "go-back": { code: "BracketLeft", tier: "cmd" } }),
      );

    it("fires the scoped handler over the global one on a shared combo", () => {
      shareBracketLeft();
      const cyclePrev = vi.fn();
      const goBack = vi.fn();
      renderHook(() =>
        useKeybindingDispatch({ "board-cycle-prev": cyclePrev, "go-back": goBack }),
      );
      const event = press({ code: "BracketLeft", ctrlKey: true });
      expect(cyclePrev).toHaveBeenCalledTimes(1);
      expect(goBack).not.toHaveBeenCalled();
      expect(event.defaultPrevented).toBe(true);
    });

    it("falls back to the global handler when the scoped match has none (paneless board)", () => {
      shareBracketLeft();
      const goBack = vi.fn();
      renderHook(() =>
        useKeybindingDispatch({ "board-cycle-prev": undefined, "go-back": goBack }),
      );
      press({ code: "BracketLeft", ctrlKey: true });
      expect(goBack).toHaveBeenCalledTimes(1);
    });

    it("falls through untouched when NO match has a handler", () => {
      shareBracketLeft();
      renderHook(() => useKeybindingDispatch({}));
      const event = press({ code: "BracketLeft", ctrlKey: true });
      expect(event.defaultPrevented).toBe(false);
    });

    it("a suppressed scoped match yields to a shared-chord ignoreInputs binding in an input", () => {
      // Rebind the scoped board pane-cycle onto the overlay's shifted+Slash
      // chord: in a text input the scoped match is suppressed (no
      // ignoreInputs) and must yield, letting the overlay toggle fire.
      localStorage.setItem(
        KEYBINDINGS_STORAGE_KEY,
        JSON.stringify({ "board-cycle-prev": { code: "Slash", tier: "shifted" } }),
      );
      const cyclePrev = vi.fn();
      const toggle = vi.fn();
      renderHook(() =>
        useKeybindingDispatch({ "board-cycle-prev": cyclePrev, "shortcuts-overlay": toggle }),
      );
      const input = document.createElement("input");
      document.body.appendChild(input);
      const event = press({ code: "Slash", shiftKey: true, ctrlKey: true }, input);
      expect(cyclePrev).not.toHaveBeenCalled();
      expect(toggle).toHaveBeenCalledTimes(1);
      expect(event.defaultPrevented).toBe(true);
    });

    it("board-scoped pane-cycle wins over global ignoreInputs history inside [data-compose-strip]", () => {
      shareBracketLeft();
      const cyclePrev = vi.fn();
      const goBack = vi.fn();
      renderHook(() =>
        useKeybindingDispatch({ "board-cycle-prev": cyclePrev, "go-back": goBack }),
      );
      const strip = document.createElement("div");
      strip.setAttribute("data-compose-strip", "");
      const composeTextarea = document.createElement("textarea");
      strip.appendChild(composeTextarea);
      document.body.appendChild(strip);

      const event = press({ code: "BracketLeft", ctrlKey: true }, composeTextarea);
      expect(cyclePrev).toHaveBeenCalledTimes(1);
      expect(goBack).not.toHaveBeenCalled();
      expect(event.defaultPrevented).toBe(true);
    });
  });

  describe("holdHandlers seam", () => {
    function releaseKey(init: KeyboardEventInit & { code: string }) {
      window.dispatchEvent(new KeyboardEvent("keyup", { bubbles: true, cancelable: true, ...init }));
    }

    it("starts hold once on initial keydown, ignores e.repeat, and releases on trigger keyup", () => {
      const onHoldStart = vi.fn();
      const onHoldRelease = vi.fn();
      renderHook(() =>
        useKeybindingDispatch({}, { "split-new-tab": { onHoldStart, onHoldRelease } }),
      );

      const first = press({ code: "KeyD", shiftKey: true, ctrlKey: true });
      expect(first.defaultPrevented).toBe(true);
      expect(onHoldStart).toHaveBeenCalledTimes(1);
      expect(onHoldRelease).not.toHaveBeenCalled();

      // OS key-repeat events must not double-trigger onHoldStart.
      const rep = press({ code: "KeyD", shiftKey: true, ctrlKey: true, repeat: true });
      expect(rep.defaultPrevented).toBe(true);
      expect(onHoldStart).toHaveBeenCalledTimes(1);

      releaseKey({ code: "KeyD" });
      expect(onHoldRelease).toHaveBeenCalledTimes(1);

      // Subsequent release is a no-op once already released.
      releaseKey({ code: "ControlLeft" });
      expect(onHoldRelease).toHaveBeenCalledTimes(1);
    });

    it("releases on Meta or Control keyup even when letter keyup was swallowed", () => {
      const onHoldStart = vi.fn();
      const onHoldRelease = vi.fn();
      renderHook(() =>
        useKeybindingDispatch({}, { "split-new-tab": { onHoldStart, onHoldRelease } }),
      );

      press({ code: "KeyD", shiftKey: true, ctrlKey: true });
      expect(onHoldStart).toHaveBeenCalledTimes(1);

      releaseKey({ code: "MetaLeft", key: "Meta" });
      expect(onHoldRelease).toHaveBeenCalledTimes(1);
    });

    it("releases on window blur", () => {
      const onHoldStart = vi.fn();
      const onHoldRelease = vi.fn();
      renderHook(() =>
        useKeybindingDispatch({}, { "split-new-tab": { onHoldStart, onHoldRelease } }),
      );

      press({ code: "KeyD", shiftKey: true, ctrlKey: true });
      window.dispatchEvent(new Event("blur"));
      expect(onHoldRelease).toHaveBeenCalledTimes(1);
    });

    it("falls back to tap handler when holdHandlers entry is undefined (off-terminal routes)", () => {
      const tapCreate = vi.fn();
      localStorage.setItem(
        KEYBINDINGS_STORAGE_KEY,
        JSON.stringify({ "create-window": { code: "KeyY", tier: "shifted" } }),
      );
      renderHook(() =>
        useKeybindingDispatch({ "create-window": tapCreate }, { "create-window": undefined }),
      );
      press({ code: "KeyY", shiftKey: true, ctrlKey: true });
      expect(tapCreate).toHaveBeenCalledTimes(1);
    });
  });

  describe("macOS platform separation (⌘ vs ⌃)", () => {
    it("does not let mac cmd/shifted bindings capture plain Ctrl or Shift+Ctrl chords in the compose strip", () => {
      const origPlatform = Object.getOwnPropertyDescriptor(navigator, "platform");
      Object.defineProperty(navigator, "platform", { value: "MacIntel", configurable: true });
      try {
        const fixName = vi.fn();
        const rename = vi.fn();
        const fork = vi.fn();
        const splitNew = vi.fn();
        const findTerm = vi.fn();
        const focusHop = vi.fn();
        renderHook(() =>
          useKeybindingDispatch({
            "window-fix-name-operator": fixName,
            "rename-window": rename,
            "fork-window": fork,
            "split-new-tab": splitNew,
            "terminal-find": findTerm,
            "focus-hop": focusHop,
          }),
        );
        const strip = document.createElement("div");
        strip.setAttribute("data-compose-strip", "");
        const textarea = document.createElement("textarea");
        strip.appendChild(textarea);
        document.body.appendChild(strip);
        textarea.focus();

        // Cocoa Emacs chords (Ctrl+E/A/B/D/F) pass through untouched.
        for (const code of ["KeyE", "KeyA", "KeyB", "KeyD", "KeyF"]) {
          const ev = press({ code, ctrlKey: true }, textarea);
          expect(ev.defaultPrevented, `Ctrl+${code}`).toBe(false);
        }
        expect(fixName).not.toHaveBeenCalled();
        expect(fork).not.toHaveBeenCalled();
        expect(splitNew).not.toHaveBeenCalled();
        expect(findTerm).not.toHaveBeenCalled();

        // Shift+Ctrl+E does not trigger ⇧⌘E (rename-window).
        const shiftCtrlE = press({ code: "KeyE", shiftKey: true, ctrlKey: true }, textarea);
        expect(shiftCtrlE.defaultPrevented).toBe(false);
        expect(rename).not.toHaveBeenCalled();

        // Genuine ⌘E and ⇧⌘E still fire.
        const cmdE = press({ code: "KeyE", metaKey: true }, textarea);
        expect(cmdE.defaultPrevented).toBe(true);
        expect(fixName).toHaveBeenCalledTimes(1);

        const shiftCmdE = press({ code: "KeyE", shiftKey: true, metaKey: true }, textarea);
        expect(shiftCmdE.defaultPrevented).toBe(true);
        expect(rename).toHaveBeenCalledTimes(1);

        // Explicit ctrl-tier bindings (⌃` focus-hop) still fire on plain Ctrl.
        const ctrlBackquote = press({ code: "Backquote", ctrlKey: true }, textarea);
        expect(ctrlBackquote.defaultPrevented).toBe(true);
        expect(focusHop).toHaveBeenCalledTimes(1);
      } finally {
        if (origPlatform) Object.defineProperty(navigator, "platform", origPlatform);
        else delete (navigator as unknown as Record<string, unknown>).platform;
      }
    });
  });
});
