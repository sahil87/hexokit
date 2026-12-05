import { describe, it, expect, afterEach, vi } from "vitest";
import { cleanup, render, screen, waitFor } from "@testing-library/react";
import { StrictMode, useRef } from "react";
import { useSettingsAnchor } from "./use-settings-anchor";
import { agentPresetAddress, serializeSettingsAddress, settingsAnchorPath, SETTINGS_PLACES, type SettingsAddressInput } from "@/lib/settings-address";

const preset = agentPresetAddress("one");
function Harness({ address, showPreset = true, confirm = false, cancelArrivalRef }: {
  address: SettingsAddressInput;
  showPreset?: boolean;
  confirm?: boolean;
  cancelArrivalRef?: React.RefObject<(() => void) | null>;
}) {
  const ref = useRef<HTMLDivElement>(null);
  useSettingsAnchor(address, ref, 0, undefined, cancelArrivalRef);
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

  it("focuses a target that appears after the first lookup in the same panel", async () => {
    mockReducedMotion(true);
    const { rerender } = render(<Harness address={preset} showPreset={false} />);
    expect(document.body).toHaveFocus();

    rerender(<Harness address={preset} />);
    await waitFor(() => expect(screen.getByTestId("preset-focus")).toHaveFocus());
  });

  it("leaves focus in a nested modal when a delayed anchor appears", async () => {
    mockReducedMotion(false);
    const { rerender } = render(<Harness address={preset} showPreset={false} confirm />);
    const cancel = screen.getByRole("button", { name: "Cancel" });
    cancel.focus();
    rerender(<Harness address={preset} confirm />);
    await waitFor(() => expect(screen.getByTestId("preset")).toHaveClass("rk-settings-anchor-flash"));
    expect(cancel).toHaveFocus();
  });

  it("cancels arrival when the address changes before the target appears", async () => {
    mockReducedMotion(true);
    const { rerender } = render(<Harness address={preset} showPreset={false} />);
    rerender(<Harness address={SETTINGS_PLACES.theme} />);
    await Promise.resolve();
    expect(screen.getByTestId("theme")).toHaveFocus();
  });

  it("cancels a pending lookup when the selected address stays the same", async () => {
    mockReducedMotion(false);
    const scroll = vi.fn();
    window.HTMLElement.prototype.scrollIntoView = scroll;
    const cancelArrivalRef: React.RefObject<(() => void) | null> = { current: null };
    const { rerender } = render(<Harness address={preset} showPreset={false} cancelArrivalRef={cancelArrivalRef} />);
    const row = screen.getByTestId("theme");
    row.focus();
    expect(cancelArrivalRef.current).toBeTypeOf("function");
    cancelArrivalRef.current?.();
    expect(cancelArrivalRef.current).toBeNull();
    rerender(<Harness address={preset} cancelArrivalRef={cancelArrivalRef} />);
    await Promise.resolve();
    expect(row).toHaveFocus();
    expect(scroll).not.toHaveBeenCalled();
    expect(screen.getByTestId("preset")).not.toHaveClass("rk-settings-anchor-flash");
  });

  it("resets scroll once per arrival, including a move to the same tab's top", async () => {
    mockReducedMotion(true);
    const { rerender } = render(<Harness address={SETTINGS_PLACES.theme} />);
    const panel = screen.getByRole("tabpanel");
    panel.scrollTop = 42;
    const missing = { ...SETTINGS_PLACES.appearance, section: "missing" };
    rerender(<Harness address={missing} showPreset={false} />);
    expect(panel.scrollTop).toBe(0);

    panel.scrollTop = 120;
    rerender(<Harness address={missing} />);
    await Promise.resolve();
    expect(panel.scrollTop).toBe(120);

    rerender(<Harness address={SETTINGS_PLACES.appearance} />);
    expect(panel.scrollTop).toBe(0);
  });

  it("scrolls to an existing target from the current position on a same-tab arrival", () => {
    mockReducedMotion(true);
    const scroll = vi.fn();
    window.HTMLElement.prototype.scrollIntoView = scroll;
    const { rerender } = render(<Harness address={SETTINGS_PLACES.agents} />);
    const panel = screen.getByRole("tabpanel");
    panel.scrollTop = 42;
    rerender(<Harness address={preset} />);
    expect(panel.scrollTop).toBe(42);
    expect(scroll).toHaveBeenCalledOnce();
    expect(screen.getByTestId("preset-focus")).toHaveFocus();
  });
});

/** A row whose focused control is replaced after arrival (a late lookup
 *  swaps "Enable" for "Send test"), and an unrelated control elsewhere. */
function SwapHarness({ swapped, enableDisabled, arrival = 0, address = SETTINGS_PLACES.notifications, quietAddress }: {
  swapped: boolean;
  enableDisabled?: boolean;
  arrival?: number;
  address?: SettingsAddressInput;
  quietAddress?: { current: string | undefined };
}) {
  const ref = useRef<HTMLDivElement>(null);
  useSettingsAnchor(address, ref, arrival, quietAddress);
  return (
    <div ref={ref}>
      <div role="tabpanel">
        <button data-testid="elsewhere">Elsewhere</button>
        <button data-testid="preset" data-settings-anchor={settingsAnchorPath(preset)}>Preset</button>
        <div data-settings-anchor={settingsAnchorPath(SETTINGS_PLACES.notifications)}>
          {swapped
            ? <button key="send-test" data-testid="send-test">Send test notification</button>
            : <button key="enable" data-testid="enable" disabled={enableDisabled}>Enable notifications</button>}
          <button>Notification settings</button>
        </div>
      </div>
    </div>
  );
}

describe("useSettingsAnchor — keeping the arrival's focus", () => {
  it("cleans up an active arrival and leaves a quiet target untouched until re-requested", async () => {
    mockReducedMotion(false);
    const scroll = vi.fn();
    window.HTMLElement.prototype.scrollIntoView = scroll;
    const quietAddress: { current: string | undefined } = { current: undefined };
    const { rerender } = render(<SwapHarness swapped={false} quietAddress={quietAddress} />);
    expect(screen.getByTestId("enable")).toHaveFocus();
    expect(screen.getByTestId("enable").parentElement).toHaveClass("rk-settings-anchor-flash");
    scroll.mockClear();
    const panel = screen.getByRole("tabpanel");
    panel.scrollTop = 73;
    panel.scrollLeft = 4;
    const stopScroll = vi.fn();
    panel.scrollTo = stopScroll;

    quietAddress.current = serializeSettingsAddress(preset);
    rerender(<SwapHarness swapped={false} address={preset} quietAddress={quietAddress} />);
    expect(screen.getByTestId("enable")).toHaveFocus();
    rerender(<SwapHarness swapped address={preset} quietAddress={quietAddress} />);
    await Promise.resolve();
    expect(panel.scrollTop).toBe(73);
    expect(stopScroll).toHaveBeenCalledExactlyOnceWith({ top: 73, left: 4, behavior: "instant" });
    expect(scroll).not.toHaveBeenCalled();
    expect(document.body).toHaveFocus();
    expect(panel.querySelector(".rk-settings-anchor-flash")).toBeNull();

    quietAddress.current = undefined;
    rerender(<SwapHarness swapped address={preset} quietAddress={quietAddress} />);
    expect(scroll).not.toHaveBeenCalled();

    rerender(<SwapHarness swapped address={preset} quietAddress={quietAddress} arrival={1} />);
    expect(scroll).toHaveBeenCalledOnce();
    expect(screen.getByTestId("preset")).toHaveFocus();
    expect(screen.getByTestId("preset")).toHaveClass("rk-settings-anchor-flash");
  });

  it("keeps a quiet target quiet across StrictMode effect replay", () => {
    const scroll = vi.fn();
    window.HTMLElement.prototype.scrollIntoView = scroll;
    render(
      <StrictMode>
        <SwapHarness swapped={false} address={preset} quietAddress={{ current: serializeSettingsAddress(preset) }} />
      </StrictMode>,
    );
    expect(scroll).not.toHaveBeenCalled();
    expect(screen.getByTestId("preset")).not.toHaveFocus();
  });

  it("moves focus to the row's new control when the focused one is replaced", async () => {
    mockReducedMotion(true);
    const { rerender } = render(<SwapHarness swapped={false} />);
    expect(screen.getByTestId("enable")).toHaveFocus();
    rerender(<SwapHarness swapped />);
    await waitFor(() => expect(screen.getByTestId("send-test")).toHaveFocus());
  });

  it("moves focus within the row when the focused control is disabled in place", async () => {
    mockReducedMotion(true);
    const { rerender } = render(<SwapHarness swapped={false} />);
    const original = screen.getByTestId("enable");
    expect(original).toHaveFocus();
    rerender(<SwapHarness swapped={false} enableDisabled />);
    expect(screen.getByTestId("enable")).toBe(original);
    expect(original).toBeDisabled();
    await waitFor(() => expect(screen.getByRole("button", { name: "Notification settings" })).toHaveFocus());
  });

  it("stops keeping focus once the user focuses something else", async () => {
    mockReducedMotion(true);
    const { rerender } = render(<SwapHarness swapped={false} />);
    screen.getByTestId("elsewhere").focus();
    rerender(<SwapHarness swapped />);
    await new Promise<void>((resolve) => setTimeout(resolve, 0));
    expect(screen.getByTestId("elsewhere")).toHaveFocus();
  });

  it("re-resolves an explicit request of the place already showing (a new arrival)", async () => {
    mockReducedMotion(true);
    const { rerender } = render(<SwapHarness swapped={false} />);
    screen.getByTestId("elsewhere").focus();
    rerender(<SwapHarness swapped={false} arrival={1} />);
    await waitFor(() => expect(screen.getByTestId("enable")).toHaveFocus());
  });
});
