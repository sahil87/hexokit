import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { HostColorGrid } from "./host-color-grid";
import { hostColorCell, usedHostCells } from "@/lib/host-colors";

afterEach(cleanup);

describe("HostColorGrid", () => {
  it("renders all 52 cells plus None with exact selection and fixed fills", () => {
    render(<HostColorGrid selected={hostColorCell("blue-2")} onSelect={vi.fn()} chrome="#ffffff" />);
    expect(screen.getAllByRole("radio")).toHaveLength(53);
    expect(screen.getByRole("radio", { name: "blue, mid-light" })).toHaveAttribute("aria-checked", "true");
    expect(screen.getByRole("radio", { name: "blue, mid-light" })).toHaveStyle({ backgroundColor: "#61b0fe" });
    expect(screen.getByRole("radio", { name: "slate, light" })).toHaveStyle({
      boxShadow: "inset 0 0 0 1px rgba(0,0,0,.35)",
    });
  });

  it("moves roving focus by hue and step and emits canonical cells", () => {
    const onSelect = vi.fn();
    render(<HostColorGrid selected={hostColorCell("blue-2")} onSelect={onSelect} chrome="#1a1b20" />);
    const start = screen.getByRole("radio", { name: "blue, mid-light" });
    fireEvent.keyDown(start, { key: "ArrowDown" });
    const next = screen.getByRole("radio", { name: "blue, mid-dark" });
    expect(next).toHaveFocus();
    expect(next).toHaveAttribute("tabindex", "0");
    fireEvent.click(next);
    expect(onSelect).toHaveBeenCalledWith(hostColorCell("blue-3"));
    fireEvent.click(screen.getByRole("radio", { name: "None" }));
    expect(onSelect).toHaveBeenCalledWith(null);
  });

  it("shows other hosts' strip digits and names on exact used cells only", () => {
    const blue = hostColorCell("blue-2")!;
    const used = usedHostCells([{ name: "lab", accentColor: blue.hex, digit: "2" }]);
    render(<HostColorGrid selected={null} onSelect={vi.fn()} used={used} chrome="#1a1b20" />);
    expect(screen.getByRole("radio", { name: "blue, mid-light, used by lab" })).toHaveTextContent("2");
    expect(screen.getByRole("radio", { name: "blue, mid-dark" })).toHaveTextContent("");
  });
});
