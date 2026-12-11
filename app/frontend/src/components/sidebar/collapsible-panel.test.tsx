import { describe, it, expect, afterEach, beforeEach, vi } from "vitest";
import { render, screen, cleanup, fireEvent, act, waitFor } from "@testing-library/react";
import { CollapsiblePanel } from "./collapsible-panel";

beforeEach(() => {
  localStorage.clear();
  delete window.runkitShell;
});

afterEach(() => {
  cleanup();
  localStorage.clear();
  delete window.runkitShell;
});

describe("CollapsiblePanel", () => {
  it("renders title in header", () => {
    render(
      <CollapsiblePanel title="Test" storageKey="test-panel">
        <span>Content</span>
      </CollapsiblePanel>,
    );
    expect(screen.getByText("Test")).toBeInTheDocument();
  });

  it.each([true, false])("uses defaultOpen=%s when storage is empty", (defaultOpen) => {
    render(
      <CollapsiblePanel title="Test" storageKey="test-panel" defaultOpen={defaultOpen}>
        <span>Content</span>
      </CollapsiblePanel>,
    );
    expect(screen.getByText("Content")).toBeInTheDocument();
    expect(screen.getByRole("button")).toHaveAttribute("aria-expanded", String(defaultOpen));
  });

  it("toggles content on header click", () => {
    render(
      <CollapsiblePanel title="Test" storageKey="test-panel" defaultOpen={true}>
        <span>Content</span>
      </CollapsiblePanel>,
    );

    const button = screen.getByRole("button");
    expect(button.getAttribute("aria-expanded")).toBe("true");

    fireEvent.click(button);
    expect(button.getAttribute("aria-expanded")).toBe("false");

    fireEvent.click(button);
    expect(button.getAttribute("aria-expanded")).toBe("true");
  });

  it("persists collapsed state to localStorage", () => {
    render(
      <CollapsiblePanel title="Test" storageKey="test-persist" defaultOpen={true}>
        <span>Content</span>
      </CollapsiblePanel>,
    );

    const button = screen.getByRole("button");
    fireEvent.click(button); // collapse

    expect(localStorage.getItem("test-persist")).toBe("false");

    fireEvent.click(button); // expand
    expect(localStorage.getItem("test-persist")).toBe("true");
  });

  it("reads initial state from localStorage", () => {
    localStorage.setItem("test-restore", "false");

    render(
      <CollapsiblePanel title="Test" storageKey="test-restore" defaultOpen={true}>
        <span>Content</span>
      </CollapsiblePanel>,
    );

    const button = screen.getByRole("button");
    expect(button.getAttribute("aria-expanded")).toBe("false");
  });

  it("header is always visible regardless of collapse state", () => {
    render(
      <CollapsiblePanel title="Always Visible" storageKey="test-header" defaultOpen={false}>
        <span>Content</span>
      </CollapsiblePanel>,
    );

    expect(screen.getByText("Always Visible")).toBeInTheDocument();
  });

  describe("resizable", () => {
    it("does not render a drag handle when resizable is false/omitted", () => {
      render(
        <CollapsiblePanel title="Test" storageKey="test-no-resize" defaultOpen={true}>
          <span>Content</span>
        </CollapsiblePanel>,
      );
      expect(screen.queryByRole("separator")).not.toBeInTheDocument();
    });

    it("does not read or write localStorage height when resizable is false", () => {
      localStorage.setItem("test-no-resize-height", "300");
      render(
        <CollapsiblePanel title="Test" storageKey="test-no-resize" defaultOpen={true}>
          <span>Content</span>
        </CollapsiblePanel>,
      );
      // Height key untouched
      expect(localStorage.getItem("test-no-resize-height")).toBe("300");
    });

    it("renders a drag handle when resizable is true and panel is open", () => {
      render(
        <CollapsiblePanel title="Test" storageKey="test-resize" defaultOpen={true} resizable defaultHeight={140}>
          <span>Content</span>
        </CollapsiblePanel>,
      );
      expect(screen.getByRole("separator", { name: /Resize Test panel/ })).toBeInTheDocument();
    });

    it("hides the drag handle when the panel is collapsed", () => {
      render(
        <CollapsiblePanel title="Test" storageKey="test-resize-collapsed" defaultOpen={false} resizable>
          <span>Content</span>
        </CollapsiblePanel>,
      );
      expect(screen.queryByRole("separator")).not.toBeInTheDocument();
    });

    it("initializes height from localStorage when a valid persisted value exists", () => {
      localStorage.setItem("test-init-height", "260");
      const { container } = render(
        <CollapsiblePanel title="Test" storageKey="test-init" defaultOpen={true} resizable defaultHeight={140}>
          <span>Content</span>
        </CollapsiblePanel>,
      );
      // The content area (div with transition-[height]) gets the inline height.
      const contentArea = container.querySelector("[class*='transition-[height]']") as HTMLElement;
      expect(contentArea).toBeTruthy();
      expect(contentArea.style.height).toBe("260px");
    });

    it("falls back to defaultHeight when persisted height is not a number", () => {
      localStorage.setItem("test-corrupt-height", "not-a-number");
      const { container } = render(
        <CollapsiblePanel title="Test" storageKey="test-corrupt" defaultOpen={true} resizable defaultHeight={140}>
          <span>Content</span>
        </CollapsiblePanel>,
      );
      const contentArea = container.querySelector("[class*='transition-[height]']") as HTMLElement;
      expect(contentArea.style.height).toBe("140px");
    });

    it("falls back to defaultHeight when persisted height is below minHeight", () => {
      localStorage.setItem("test-below-height", "50");
      const { container } = render(
        <CollapsiblePanel
          title="Test"
          storageKey="test-below"
          defaultOpen={true}
          resizable
          defaultHeight={140}
          minHeight={80}
          maxHeight={400}
        >
          <span>Content</span>
        </CollapsiblePanel>,
      );
      const contentArea = container.querySelector("[class*='transition-[height]']") as HTMLElement;
      expect(contentArea.style.height).toBe("140px");
    });

    it("falls back to defaultHeight when persisted height exceeds maxHeight", () => {
      localStorage.setItem("test-above-height", "5000");
      const { container } = render(
        <CollapsiblePanel
          title="Test"
          storageKey="test-above"
          defaultOpen={true}
          resizable
          defaultHeight={140}
          minHeight={80}
          maxHeight={400}
        >
          <span>Content</span>
        </CollapsiblePanel>,
      );
      const contentArea = container.querySelector("[class*='transition-[height]']") as HTMLElement;
      expect(contentArea.style.height).toBe("140px");
    });

    it("writes the clamped height to localStorage on drag end", () => {
      // jsdom does not compute layout, so we exercise the clamp logic by simulating
      // a pointer drag and asserting the persisted value.
      const { container } = render(
        <CollapsiblePanel
          title="Test"
          storageKey="test-drag"
          defaultOpen={true}
          resizable
          defaultHeight={140}
          minHeight={80}
          maxHeight={400}
        >
          <span>Content</span>
        </CollapsiblePanel>,
      );

      const handle = screen.getByRole("separator") as HTMLElement;
      const contentArea = container.querySelector("[class*='transition-[height]']") as HTMLElement;

      // Stub bounding rect to return a realistic starting height.
      vi.spyOn(contentArea, "getBoundingClientRect").mockReturnValue({
        top: 0, left: 0, right: 0, bottom: 140, width: 240, height: 140,
        x: 0, y: 0, toJSON: () => ({}),
      } as DOMRect);

      fireEvent.pointerDown(handle, { clientY: 300 });
      fireEvent.pointerMove(document, { clientY: 400 }); // +100
      fireEvent.pointerUp(document, { clientY: 400 });

      // 140 + 100 = 240, within [80, 400]
      expect(localStorage.getItem("test-drag-height")).toBe("240");
    });

    it("clamps drag height to minHeight", () => {
      const { container } = render(
        <CollapsiblePanel
          title="Test"
          storageKey="test-min"
          defaultOpen={true}
          resizable
          defaultHeight={140}
          minHeight={80}
          maxHeight={400}
        >
          <span>Content</span>
        </CollapsiblePanel>,
      );

      const handle = screen.getByRole("separator") as HTMLElement;
      const contentArea = container.querySelector("[class*='transition-[height]']") as HTMLElement;
      vi.spyOn(contentArea, "getBoundingClientRect").mockReturnValue({
        top: 0, left: 0, right: 0, bottom: 140, width: 240, height: 140,
        x: 0, y: 0, toJSON: () => ({}),
      } as DOMRect);

      fireEvent.pointerDown(handle, { clientY: 300 });
      fireEvent.pointerMove(document, { clientY: 100 }); // -200 → 140-200 = -60, clamps to 80
      fireEvent.pointerUp(document, { clientY: 100 });

      expect(localStorage.getItem("test-min-height")).toBe("80");
    });

    it("clamps drag height to maxHeight", () => {
      const { container } = render(
        <CollapsiblePanel
          title="Test"
          storageKey="test-max"
          defaultOpen={true}
          resizable
          defaultHeight={140}
          minHeight={80}
          maxHeight={300}
        >
          <span>Content</span>
        </CollapsiblePanel>,
      );

      const handle = screen.getByRole("separator") as HTMLElement;
      const contentArea = container.querySelector("[class*='transition-[height]']") as HTMLElement;
      vi.spyOn(contentArea, "getBoundingClientRect").mockReturnValue({
        top: 0, left: 0, right: 0, bottom: 140, width: 240, height: 140,
        x: 0, y: 0, toJSON: () => ({}),
      } as DOMRect);

      fireEvent.pointerDown(handle, { clientY: 300 });
      fireEvent.pointerMove(document, { clientY: 800 }); // +500 → 640, clamps to 300
      fireEvent.pointerUp(document, { clientY: 800 });

      expect(localStorage.getItem("test-max-height")).toBe("300");
    });

    it("renders a corner when onCornerPointerDown is supplied and invokes it plus the internal drag with nwse-resize cursor", () => {
      const onCornerPointerDown = vi.fn();
      const { container } = render(
        <CollapsiblePanel
          title="Test"
          storageKey="test-corner"
          defaultOpen={true}
          resizable
          defaultHeight={140}
          onCornerPointerDown={onCornerPointerDown}
        >
          <span>Content</span>
        </CollapsiblePanel>,
      );

      // Separator (horizontal handle) still renders as before.
      const handle = screen.getByRole("separator", { name: /Resize Test panel/ }) as HTMLElement;
      expect(handle).toBeInTheDocument();

      // Corner is a sibling element with the `cursor-nwse-resize` class.
      const corner = container.querySelector(".cursor-nwse-resize") as HTMLElement | null;
      expect(corner).toBeTruthy();

      // Pointerdown on the corner: fires the external callback and sets the body cursor.
      // Stub getBoundingClientRect so the internal handler's drag-state setup doesn't throw.
      const contentArea = container.querySelector("[class*='transition-[height]']") as HTMLElement;
      vi.spyOn(contentArea, "getBoundingClientRect").mockReturnValue({
        top: 0, left: 0, right: 0, bottom: 140, width: 240, height: 140,
        x: 0, y: 0, toJSON: () => ({}),
      } as DOMRect);

      fireEvent.pointerDown(corner!, { clientY: 300, clientX: 200 });

      expect(onCornerPointerDown).toHaveBeenCalledTimes(1);
      // The final write in the corner's pointerdown handler is `nwse-resize`, which
      // overrides the internal `row-resize` write and wins.
      expect(document.body.style.cursor).toBe("nwse-resize");

      // Clean up — release the pointer so the internal drag doesn't leak listeners
      // across tests, and the unmount cleanup clears the body cursor.
      fireEvent.pointerUp(document, { clientY: 300, clientX: 200 });
      expect(document.body.style.cursor).toBe("");
    });

    it("does not render a corner when onCornerPointerDown is not supplied (default path unchanged)", () => {
      const { container } = render(
        <CollapsiblePanel
          title="Test"
          storageKey="test-no-corner"
          defaultOpen={true}
          resizable
          defaultHeight={140}
        >
          <span>Content</span>
        </CollapsiblePanel>,
      );
      expect(container.querySelector(".cursor-nwse-resize")).toBeNull();
      // Separator still renders and is the sole handle (no flex wrapper around it).
      expect(screen.getByRole("separator", { name: /Resize Test panel/ })).toBeInTheDocument();
    });

    it("collapse animates to 0 and does not lose the persisted height", () => {
      localStorage.setItem("test-toggle-height", "260");
      const { container } = render(
        <CollapsiblePanel title="Test" storageKey="test-toggle" defaultOpen={true} resizable defaultHeight={140}>
          <span>Content</span>
        </CollapsiblePanel>,
      );

      const button = screen.getByRole("button", { name: /Test/ });
      const contentArea = container.querySelector("[class*='transition-[height]']") as HTMLElement;
      expect(contentArea.style.height).toBe("260px");

      fireEvent.click(button); // collapse
      expect(contentArea.style.height).toBe("0px");
      // Persisted value untouched
      expect(localStorage.getItem("test-toggle-height")).toBe("260");

      fireEvent.click(button); // re-expand
      expect(contentArea.style.height).toBe("260px");
    });

    it("uses maxHeight until resized when autoHeightWhenUnset is true, then switches to explicit height", () => {
      const { container } = render(
        <CollapsiblePanel
          title="Boards"
          storageKey="hexokit-panel-boards"
          defaultOpen={true}
          resizable
          defaultHeight={200}
          minHeight={48}
          maxHeight={400}
          autoHeightWhenUnset
        >
          <span>Content</span>
        </CollapsiblePanel>,
      );

      const handle = screen.getByRole("separator", { name: /Resize Boards panel/ });
      expect(handle).toBeInTheDocument();
      const beforeDrag = container.querySelector("[class*='transition-[max-height]']") as HTMLElement;
      expect(beforeDrag).toBeTruthy();
      expect(beforeDrag.style.maxHeight).toBe("200px");

      vi.spyOn(beforeDrag, "getBoundingClientRect").mockReturnValue({
        top: 0, left: 0, right: 0, bottom: 72, width: 240, height: 72,
        x: 0, y: 0, toJSON: () => ({}),
      } as DOMRect);

      fireEvent.pointerDown(handle, { clientY: 200 });
      fireEvent.pointerMove(document, { clientY: 260 }); // +60 -> 132px
      fireEvent.pointerUp(document, { clientY: 260 });

      expect(localStorage.getItem("hexokit-panel-boards-height")).toBe("132");
      const afterDrag = container.querySelector("[class*='transition-[height]']") as HTMLElement;
      expect(afterDrag).toBeTruthy();
      expect(afterDrag.style.height).toBe("132px");
    });

    it("syncs panel open state and height through desktop viewer prefs", async () => {
      let push: (payload: unknown) => void = () => {};
      const set = vi.fn(async (key: string, val: unknown) => {
        if (key === "viewer.panelServerHeight") push({ viewer: { panelServerHeight: val } });
        if (key === "viewer.panelServerOpen") push({ viewer: { panelServerOpen: val } });
        return { ok: true };
      });
      window.runkitShell = {
        version: "test",
        platform: "linux",
        prefs: {
          get: async () => ({ ok: true, prefs: { viewer: { panelServerHeight: 150, panelServerOpen: true } } }),
          set,
          seed: vi.fn(async () => ({ ok: true })),
          onChange: () => () => {},
          onViewerChange: (receive: typeof push) => {
            push = receive;
            return () => {};
          },
        },
      };
      const { container } = render(
        <CollapsiblePanel
          title="Workspaces"
          storageKey="hexokit-panel-server"
          defaultOpen={true}
          resizable
          defaultHeight={50}
          minHeight={50}
          maxHeight={400}
        >
          <span>Content</span>
        </CollapsiblePanel>,
      );

      const contentArea = container.querySelector("[class*='transition-[height]']") as HTMLElement;
      await waitFor(() => expect(contentArea.style.height).toBe("150px"));

      const handle = screen.getByRole("separator", { name: /Resize Workspaces panel/ });
      vi.spyOn(contentArea, "getBoundingClientRect").mockReturnValue({
        top: 0, left: 0, right: 0, bottom: 150, width: 240, height: 150,
        x: 0, y: 0, toJSON: () => ({}),
      } as DOMRect);

      fireEvent.pointerDown(handle, { clientY: 200 });
      fireEvent.pointerMove(document, { clientY: 230 });
      await act(async () => fireEvent.pointerUp(document, { clientY: 230 }));

      expect(set).toHaveBeenCalledWith("viewer.panelServerHeight", 180);
      expect(contentArea.style.height).toBe("180px");

      await act(async () => fireEvent.click(screen.getByRole("button", { name: /Workspaces/ })));
      expect(set).toHaveBeenCalledWith("viewer.panelServerOpen", false);
    });
  });

  describe("tint shade selection", () => {
    const fixtureTint = {
      base: "rgb(10, 20, 30)",
      hover: "rgb(20, 40, 60)",
      selected: "rgb(40, 80, 120)",
    };

    it("uses tint.selected on collapsed header when tintOnlyWhenCollapsed is true", () => {
      render(
        <CollapsiblePanel
          title="Test"
          storageKey="test-tint-selected"
          defaultOpen={false}
          tint={fixtureTint}
          tintOnlyWhenCollapsed
        >
          <span>Content</span>
        </CollapsiblePanel>,
      );
      const header = screen.getByRole("button", { name: /Test/ }).parentElement as HTMLElement;
      expect(header.style.backgroundColor).toBe(fixtureTint.selected);
    });

    it("applies no header background when open and tintOnlyWhenCollapsed is true", () => {
      render(
        <CollapsiblePanel
          title="Test"
          storageKey="test-tint-open"
          defaultOpen={true}
          tint={fixtureTint}
          tintOnlyWhenCollapsed
        >
          <span>Content</span>
        </CollapsiblePanel>,
      );
      const header = screen.getByRole("button", { name: /Test/ }).parentElement as HTMLElement;
      expect(header.style.backgroundColor).toBe("");
    });

    it("uses tint.base on header in legacy mode (tintOnlyWhenCollapsed omitted)", () => {
      render(
        <CollapsiblePanel
          title="Test"
          storageKey="test-tint-legacy"
          defaultOpen={true}
          tint={fixtureTint}
        >
          <span>Content</span>
        </CollapsiblePanel>,
      );
      const header = screen.getByRole("button", { name: /Test/ }).parentElement as HTMLElement;
      expect(header.style.backgroundColor).toBe(fixtureTint.base);
    });

    it("hover stays flat at tint.selected on collapsed tintOnlyWhenCollapsed header", () => {
      render(
        <CollapsiblePanel
          title="Test"
          storageKey="test-tint-hover-flat"
          defaultOpen={false}
          tint={fixtureTint}
          tintOnlyWhenCollapsed
        >
          <span>Content</span>
        </CollapsiblePanel>,
      );
      const header = screen.getByRole("button", { name: /Test/ }).parentElement as HTMLElement;
      expect(header.style.backgroundColor).toBe(fixtureTint.selected);
      fireEvent.mouseEnter(header);
      expect(header.style.backgroundColor).toBe(fixtureTint.selected);
      fireEvent.mouseLeave(header);
      expect(header.style.backgroundColor).toBe(fixtureTint.selected);
    });

    it("hover toggles base ↔ hover in legacy mode", () => {
      render(
        <CollapsiblePanel
          title="Test"
          storageKey="test-tint-hover-legacy"
          defaultOpen={true}
          tint={fixtureTint}
        >
          <span>Content</span>
        </CollapsiblePanel>,
      );
      const header = screen.getByRole("button", { name: /Test/ }).parentElement as HTMLElement;
      expect(header.style.backgroundColor).toBe(fixtureTint.base);
      fireEvent.mouseEnter(header);
      expect(header.style.backgroundColor).toBe(fixtureTint.hover);
      fireEvent.mouseLeave(header);
      expect(header.style.backgroundColor).toBe(fixtureTint.base);
    });
  });
});
