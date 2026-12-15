import { describe, it, expect, beforeEach, afterEach, vi } from "vitest";
import { render, screen, fireEvent, cleanup } from "@testing-library/react";
import { SectionRail } from "./section-rail";
import { stubMatchMedia } from "@/test-utils/match-media";

// Fine pointer — the tier-1 `Tip` machinery is active (hover labels exist
// only here); coarse suppression is covered by `tip.test.tsx`.
stubMatchMedia();

beforeEach(() => {
  localStorage.clear();
});

afterEach(() => {
  cleanup();
  localStorage.clear();
});

function railButtons(): HTMLElement[] {
  return screen.getAllByRole("button");
}

function sectionToggleButtons(): HTMLElement[] {
  const group = screen.getByRole("group", { name: "Sidebar sections" });
  return Array.from(group.querySelectorAll("button"));
}

describe("SectionRail", () => {
  it("renders Open settings on the left and the three flush segmented toggles (Boards · Pane · Host) on the right", () => {
    render(<SectionRail />);
    expect(railButtons().map((b) => b.getAttribute("aria-label"))).toEqual([
      "Open settings",
      "Toggle Boards section",
      "Toggle Pane section",
      "Toggle Host section",
    ]);
    expect(sectionToggleButtons().map((b) => b.getAttribute("aria-label"))).toEqual([
      "Toggle Boards section",
      "Toggle Pane section",
      "Toggle Host section",
    ]);
    expect(screen.queryByRole("button", { name: /Workspaces section/ })).not.toBeInTheDocument();
  });

  it("omits Open settings when showSettings is false (mobile drawer)", () => {
    render(<SectionRail showSettings={false} />);
    expect(screen.queryByRole("button", { name: "Open settings" })).not.toBeInTheDocument();
    expect(railButtons().map((b) => b.getAttribute("aria-label"))).toEqual([
      "Toggle Boards section",
      "Toggle Pane section",
      "Toggle Host section",
    ]);
  });

  it("aria-pressed reflects the defaults (Settings closed, Boards on, Pane/Host off)", () => {
    render(<SectionRail />);
    expect(screen.getByRole("button", { name: "Open settings" }).getAttribute("aria-pressed")).toBe("false");
    expect(sectionToggleButtons().map((b) => b.getAttribute("aria-pressed"))).toEqual([
      "true",
      "false",
      "false",
    ]);
  });

  it("click flips the persisted boolean and aria-pressed", () => {
    render(<SectionRail />);
    const pane = screen.getByRole("button", { name: "Toggle Pane section" });

    fireEvent.click(pane);
    expect(pane.getAttribute("aria-pressed")).toBe("true");
    expect(localStorage.getItem("hexokit-sidebar-section-pane")).toBe("true");

    fireEvent.click(pane);
    expect(pane.getAttribute("aria-pressed")).toBe("false");
    expect(localStorage.getItem("hexokit-sidebar-section-pane")).toBe("false");
  });

  it("reads persisted values", () => {
    localStorage.setItem("hexokit-sidebar-section-boards", "false");
    render(<SectionRail />);
    expect(screen.getByRole("button", { name: "Toggle Boards section" }).getAttribute("aria-pressed")).toBe("false");
  });

  it("carries no native title attribute (the tier-1 Tip is the label)", () => {
    render(<SectionRail />);
    for (const button of railButtons()) {
      expect(button).not.toHaveAttribute("title");
    }
  });

  it("renders Expand (›) and Collapse (‹) status bar toggle when wired", () => {
    const onToggle = vi.fn();
    const { rerender } = render(<SectionRail statusBarToggle="expand" onToggleStatusBar={onToggle} />);
    const expandBtn = screen.getByRole("button", { name: "Expand status bar" });
    expect(expandBtn).toHaveTextContent("›");
    fireEvent.click(expandBtn);
    expect(onToggle).toHaveBeenCalledTimes(1);

    rerender(<SectionRail statusBarToggle="collapse" onToggleStatusBar={onToggle} />);
    const collapseBtn = screen.getByRole("button", { name: "Collapse status bar" });
    expect(collapseBtn).toHaveTextContent("‹");
    fireEvent.click(collapseBtn);
    expect(onToggle).toHaveBeenCalledTimes(2);
  });
});
