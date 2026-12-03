import { describe, it, expect, afterEach } from "vitest";
import { cleanup, render, screen } from "@testing-library/react";
import { useRef } from "react";
import { useInertOutside } from "./use-inert-outside";

function Confirm() {
  const ref = useRef<HTMLDivElement>(null);
  useInertOutside(ref);
  return (
    <div ref={ref} role="alertdialog" aria-modal="true" data-testid="confirm">
      <button>Cancel</button>
    </div>
  );
}

function Layer({ confirm }: { confirm: boolean }) {
  return (
    <div>
      <button data-testid="outside-layer">Palette</button>
      <div role="dialog" aria-modal="true" data-testid="layer">
        <button data-testid="close">Close settings</button>
        <div data-testid="editor">
          <select aria-label="Machine default" data-testid="select" />
          {confirm && <Confirm />}
        </div>
      </div>
    </div>
  );
}

afterEach(cleanup);

describe("useInertOutside", () => {
  it("makes the rest of the enclosing modal layer inert while mounted, and restores it", () => {
    const { rerender } = render(<Layer confirm />);
    expect(screen.getByTestId("close")).toHaveAttribute("inert");
    expect(screen.getByTestId("select")).toHaveAttribute("inert");
    expect(screen.getByTestId("confirm")).not.toHaveAttribute("inert");
    expect(screen.getByTestId("editor")).not.toHaveAttribute("inert");
    // Outside the layer (e.g. the command palette) stays interactive.
    expect(screen.getByTestId("outside-layer")).not.toHaveAttribute("inert");

    rerender(<Layer confirm={false} />);
    expect(screen.getByTestId("close")).not.toHaveAttribute("inert");
    expect(screen.getByTestId("select")).not.toHaveAttribute("inert");
  });
});
