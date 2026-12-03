import { describe, it, expect, afterEach, vi } from "vitest";
import { act, cleanup, render, screen } from "@testing-library/react";
import { useRef } from "react";
import { useSettingsAnchor } from "./use-settings-anchor";
import type { SettingsAddressInput } from "@/lib/settings-address";

function Harness({ address }: { address: SettingsAddressInput }) {
  const ref = useRef<HTMLDivElement>(null);
  useSettingsAnchor(address, ref);
  return (
    <div ref={ref}>
      <div role="tabpanel">
        <button data-settings-anchor="theme" data-testid="theme">Theme</button>
        <div data-settings-anchor="presets/one" data-testid="preset">
          <button data-settings-focus data-testid="preset-focus">Edit</button>
        </div>
      </div>
    </div>
  );
}

const originalScrollIntoView = window.HTMLElement.prototype.scrollIntoView;

function mockReducedMotion(reduced: boolean) {
  vi.stubGlobal("matchMedia", vi.fn().mockReturnValue({ matches: reduced }));
}

afterEach(() => {
  cleanup();
  window.HTMLElement.prototype.scrollIntoView = originalScrollIntoView;
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
  vi.useRealTimers();
});

describe("useSettingsAnchor", () => {
  it("scrolls and focuses the declared row and flashes with motion allowed", () => {
    mockReducedMotion(false);
    const scroll = vi.fn();
    window.HTMLElement.prototype.scrollIntoView = scroll;
    render(<Harness address={{ tab: "appearance", section: "theme" }} />);
    expect(screen.getByTestId("theme")).toHaveFocus();
    expect(screen.getByTestId("theme").classList.contains("rk-settings-anchor-flash")).toBe(true);
    expect(scroll).toHaveBeenCalledWith({ block: "center", behavior: "smooth" });
  });

  it("uses the explicit focus target and no flash under reduced motion", () => {
    mockReducedMotion(true);
    const scroll = vi.fn();
    window.HTMLElement.prototype.scrollIntoView = scroll;
    render(<Harness address={{ tab: "agents", section: "presets", item: "one" }} />);
    expect(screen.getByTestId("preset-focus")).toHaveFocus();
    expect(screen.getByTestId("preset").classList.contains("rk-settings-anchor-flash")).toBe(false);
    expect(scroll).toHaveBeenCalledWith({ block: "center", behavior: "auto" });
  });

  it("waits for the target to appear", async () => {
    vi.useFakeTimers();
    mockReducedMotion(true);
    function LateHarness() {
      const ref = useRef<HTMLDivElement>(null);
      useSettingsAnchor({ tab: "agents", section: "presets", item: "one" }, ref);
      return (
        <div ref={ref}>
          <div role="tabpanel">
            {false && <button data-settings-anchor="presets/one">Late</button>}
          </div>
        </div>
      );
    }
    const { rerender } = render(<LateHarness />);
    expect(document.activeElement).toBe(document.body);
    function ResolvedHarness() {
      const ref = useRef<HTMLDivElement>(null);
      useSettingsAnchor({ tab: "agents", section: "presets", item: "one" }, ref);
      return (
        <div ref={ref}>
          <div role="tabpanel">
            <button data-settings-anchor="presets/one" data-testid="late">Late</button>
          </div>
        </div>
      );
    }
    rerender(<ResolvedHarness />);
    await act(async () => {
      await vi.advanceTimersByTimeAsync(50);
    });
    expect(screen.getByTestId("late")).toHaveFocus();
  });

  it("resets the panel to its top when a valid deep link becomes unresolved", () => {
    mockReducedMotion(true);
    const { container, rerender } = render(<Harness address={{ tab: "appearance", section: "theme" }} />);
    const panel = container.querySelector<HTMLElement>('[role="tabpanel"]')!;
    panel.scrollTop = 42;
    rerender(<Harness address={{ tab: "appearance", section: "missing" }} />);
    expect(panel.scrollTop).toBe(0);
  });
});
