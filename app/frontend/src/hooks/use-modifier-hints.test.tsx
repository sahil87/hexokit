import { act, cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import {
  ModifierHintsProvider,
  useModifierHint,
  useModifierHoldTier,
} from "./use-modifier-hints";
import { MODIFIER_HINT_DELAY_MS } from "@/lib/modifier-hints";

vi.mock("@/lib/overlay-presence", () => ({
  isModalOpen: vi.fn(() => false),
}));

import { isModalOpen } from "@/lib/overlay-presence";

function Probe() {
  const tier = useModifierHoldTier();
  const sidebar = useModifierHint("sidebar-toggle");
  const code = useModifierHint("code-toggle");
  return (
    <div>
      <span data-testid="tier">{tier ?? "none"}</span>
      <span data-testid="sidebar">{sidebar ?? "none"}</span>
      <span data-testid="code">{code ?? "none"}</span>
    </div>
  );
}

describe("ModifierHintsProvider", () => {
  beforeEach(() => {
    vi.useFakeTimers();
    vi.mocked(isModalOpen).mockReturnValue(false);
    Object.defineProperty(navigator, "platform", {
      value: "MacIntel",
      configurable: true,
    });
  });

  afterEach(() => {
    cleanup();
    vi.useRealTimers();
  });

  it("activates after MODIFIER_HINT_DELAY_MS and switches tiers live once active", () => {
    render(
      <ModifierHintsProvider>
        <Probe />
      </ModifierHintsProvider>,
    );

    fireEvent.keyDown(window, { key: "Meta", code: "MetaLeft", metaKey: true });
    // Before delay: no flash
    act(() => {
      vi.advanceTimersByTime(MODIFIER_HINT_DELAY_MS - 10);
    });
    expect(screen.getByTestId("tier").textContent).toBe("none");

    // After delay: cmd active
    act(() => {
      vi.advanceTimersByTime(20);
    });
    expect(screen.getByTestId("tier").textContent).toBe("cmd");
    expect(screen.getByTestId("sidebar").textContent).toBe("S");
    expect(screen.getByTestId("code").textContent).toBe("none");

    // Adding Option switches immediately to optcmd
    fireEvent.keyDown(window, { key: "Alt", code: "AltLeft", metaKey: true, altKey: true });
    expect(screen.getByTestId("tier").textContent).toBe("optcmd");
    expect(screen.getByTestId("code").textContent).toBe("2");
    expect(screen.getByTestId("sidebar").textContent).toBe("none");

    // Releasing clears immediately
    fireEvent.keyUp(window, { key: "Meta", code: "MetaLeft", metaKey: false, altKey: false });
    expect(screen.getByTestId("tier").textContent).toBe("none");
  });

  it("cancels and never flashes when a non-modifier key is pressed during hold", () => {
    render(
      <ModifierHintsProvider>
        <Probe />
      </ModifierHintsProvider>,
    );

    fireEvent.keyDown(window, { key: "Meta", code: "MetaLeft", metaKey: true });
    act(() => {
      vi.advanceTimersByTime(100);
    });
    fireEvent.keyDown(window, { key: "c", code: "KeyC", metaKey: true });
    act(() => {
      vi.advanceTimersByTime(MODIFIER_HINT_DELAY_MS + 100);
    });
    expect(screen.getByTestId("tier").textContent).toBe("none");
  });

  it("suppresses hints while a modal is open and clears on blur", () => {
    vi.mocked(isModalOpen).mockReturnValue(true);
    render(
      <ModifierHintsProvider>
        <Probe />
      </ModifierHintsProvider>,
    );

    fireEvent.keyDown(window, { key: "Meta", code: "MetaLeft", metaKey: true });
    act(() => {
      vi.advanceTimersByTime(MODIFIER_HINT_DELAY_MS + 50);
    });
    expect(screen.getByTestId("tier").textContent).toBe("none");

    vi.mocked(isModalOpen).mockReturnValue(false);
    fireEvent.keyDown(window, { key: "Meta", code: "MetaLeft", metaKey: true });
    act(() => {
      vi.advanceTimersByTime(MODIFIER_HINT_DELAY_MS + 50);
    });
    expect(screen.getByTestId("tier").textContent).toBe("cmd");

    fireEvent(window, new Event("blur"));
    expect(screen.getByTestId("tier").textContent).toBe("none");
  });
});
