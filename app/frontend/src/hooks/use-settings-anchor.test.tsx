import { describe, it, expect, afterEach, vi } from "vitest";
import { act, cleanup, render, screen } from "@testing-library/react";
import { useRef } from "react";
import { useSettingsAnchor } from "./use-settings-anchor";
import { agentPresetAddress, settingsAnchorPath, SETTINGS_PLACES, type SettingsAddressInput } from "@/lib/settings-address";

const preset = agentPresetAddress("one");
function Harness({ address, showPreset = true, confirm = false }: {
  address: SettingsAddressInput;
  showPreset?: boolean;
  confirm?: boolean;
}) {
  const ref = useRef<HTMLDivElement>(null);
  useSettingsAnchor(address, ref);
  return (
    <div ref={ref}>
      <div role="tabpanel">
        <button data-settings-anchor={settingsAnchorPath(SETTINGS_PLACES.theme)} data-testid="theme">Theme</button>
        {showPreset && (
          <div data-settings-anchor={settingsAnchorPath(preset)} data-testid="preset">
            <button disabled>Rename</button>
            <button style={{ display: "none" }}>Hidden</button>
            <button data-testid="preset-focus">Duplicate</button>
          </div>
        )}
        {confirm && <div role="alertdialog" aria-modal="true"><button>Cancel</button></div>}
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
    render(<Harness address={SETTINGS_PLACES.theme} />);
    expect(screen.getByTestId("theme")).toHaveFocus();
    expect(screen.getByTestId("theme")).toHaveClass("rk-settings-anchor-flash");
    expect(scroll).toHaveBeenCalledWith({ block: "center", behavior: "smooth" });
  });

  it("skips disabled and hidden controls and omits the flash under reduced motion", () => {
    mockReducedMotion(true);
    const scroll = vi.fn();
    window.HTMLElement.prototype.scrollIntoView = scroll;
    render(<Harness address={preset} />);
    expect(screen.getByTestId("preset-focus")).toHaveFocus();
    expect(screen.getByTestId("preset")).not.toHaveClass("rk-settings-anchor-flash");
    expect(scroll).toHaveBeenCalledWith({ block: "center", behavior: "auto" });
  });

  it("focuses a target that appears after the first lookup in the same panel", () => {
    vi.useFakeTimers();
    mockReducedMotion(true);
    const { rerender } = render(<Harness address={preset} showPreset={false} />);
    expect(document.body).toHaveFocus();

    rerender(<Harness address={preset} />);
    expect(document.body).toHaveFocus();
    act(() => vi.advanceTimersByTime(50));
    expect(screen.getByTestId("preset-focus")).toHaveFocus();
  });

  it("leaves focus in a nested modal when a delayed anchor appears", () => {
    vi.useFakeTimers();
    mockReducedMotion(true);
    const { rerender } = render(<Harness address={preset} showPreset={false} confirm />);
    const cancel = screen.getByRole("button", { name: "Cancel" });
    cancel.focus();
    rerender(<Harness address={preset} confirm />);
    act(() => vi.advanceTimersByTime(50));
    expect(cancel).toHaveFocus();
  });

  it("resets scroll once per arrival, including a move to the same tab's top", () => {
    vi.useFakeTimers();
    mockReducedMotion(true);
    const { rerender } = render(<Harness address={SETTINGS_PLACES.theme} />);
    const panel = screen.getByRole("tabpanel");
    panel.scrollTop = 42;
    rerender(<Harness address={{ tab: "appearance", section: "missing" }} />);
    expect(panel.scrollTop).toBe(0);

    panel.scrollTop = 120;
    act(() => vi.advanceTimersByTime(250));
    expect(panel.scrollTop).toBe(120);

    rerender(<Harness address={SETTINGS_PLACES.appearance} />);
    expect(panel.scrollTop).toBe(0);
  });
});
