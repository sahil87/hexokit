import { describe, expect, it, vi } from "vitest";
import { render, screen, fireEvent } from "@testing-library/react";
import {
  ComposeTabPicker,
  collectComposeTabItems,
  detectTabMentionTrigger,
  filterComposeTabItems,
  padInsertedTabLinks,
} from "./compose-tab-picker";
import { makeWindowWithPanes } from "@/test-utils/fixtures";
import type { ProjectSession } from "@/types";

vi.mock("@/hooks/use-occludes", () => ({
  useOccludes: vi.fn(),
}));

describe("detectTabMentionTrigger", () => {
  it("matches bare @tab at start of input or after whitespace", () => {
    expect(detectTabMentionTrigger("@tab", 4)).toEqual({ start: 0, end: 4, query: "" });
    expect(detectTabMentionTrigger("check @tab", 10)).toEqual({ start: 6, end: 10, query: "" });
    expect(detectTabMentionTrigger("line 1\n@tab", 11)).toEqual({ start: 7, end: 11, query: "" });
  });

  it("matches @tab followed by space and filter text", () => {
    expect(detectTabMentionTrigger("ask @tab back", 13)).toEqual({
      start: 4,
      end: 13,
      query: "back",
    });
    expect(detectTabMentionTrigger("@tab hexokit 19", 15)).toEqual({
      start: 0,
      end: 15,
      query: "hexokit 19",
    });
  });

  it("ignores emails and words starting with @tab", () => {
    expect(detectTabMentionTrigger("foo@tab", 7)).toBeNull();
    expect(detectTabMentionTrigger("foo@tab bar", 11)).toBeNull();
    expect(detectTabMentionTrigger("@table", 6)).toBeNull();
    expect(detectTabMentionTrigger("@tab\nnext", 9)).toBeNull();
  });
});

describe("collectComposeTabItems & filterComposeTabItems", () => {
  const sessionsByServer = new Map<string, ProjectSession[]>([
    [
      "fab-kit",
      [
        {
          name: "review",
          windows: [makeWindowWithPanes({ windowId: "@4", name: "pr-review" })],
        },
      ],
    ],
    [
      "hexokit",
      [
        {
          name: "main",
          windows: [
            makeWindowWithPanes({ windowId: "@12", name: "proud-puffin" }),
            makeWindowWithPanes({ windowId: "@19", name: "backend-api" }),
          ],
        },
      ],
    ],
  ]);

  it("orders current server first and builds canonical URLs + short addresses", () => {
    const items = collectComposeTabItems(sessionsByServer, {
      canonicalUrl: "https://hk-loom2.tail1234.ts.net",
      windowOrigin: "http://127.0.0.1:6123",
      shortHostName: "loom2",
      currentServer: "hexokit",
    });
    expect(items.map((i) => i.key)).toEqual(["hexokit:@12", "hexokit:@19", "fab-kit:@4"]);
    expect(items[1].canonicalUrl).toBe("https://hk-loom2.tail1234.ts.net/hexokit/19");
    expect(items[1].shortAddr).toBe("loom2/hexokit/@19");
  });

  it("filters across name, workspace, session, and @N", () => {
    const items = collectComposeTabItems(sessionsByServer, {
      canonicalUrl: "https://hk-loom2.tail1234.ts.net",
      windowOrigin: "http://127.0.0.1:6123",
      shortHostName: "loom2",
      currentServer: "hexokit",
    });
    expect(filterComposeTabItems(items, "back").map((i) => i.windowId)).toEqual(["@19"]);
    expect(filterComposeTabItems(items, "fab @4").map((i) => i.windowId)).toEqual(["@4"]);
    expect(filterComposeTabItems(items, "nope")).toEqual([]);
  });
});

describe("padInsertedTabLinks", () => {
  it("adds leading/trailing spaces only when needed", () => {
    expect(padInsertedTabLinks("", "", "https://a/b/1")).toBe("https://a/b/1 ");
    expect(padInsertedTabLinks("check", "", "https://a/b/1")).toBe(" https://a/b/1 ");
    expect(padInsertedTabLinks("check ", " please", "https://a/b/1")).toBe("https://a/b/1");
  });
});

describe("ComposeTabPicker", () => {
  it("supports keyboard navigation, Enter selection, and Escape dismissal", () => {
    const anchor = document.createElement("div");
    document.body.appendChild(anchor);
    const onSelect = vi.fn();
    const onClose = vi.fn();
    const onActiveIndexChange = vi.fn();
    const items = [
      {
        key: "hexokit:@12",
        server: "hexokit",
        sessionName: "main",
        windowId: "@12",
        windowName: "proud-puffin",
        shortAddr: "loom2/hexokit/@12",
        canonicalUrl: "https://hk-loom2.tail1234.ts.net/hexokit/12",
      },
      {
        key: "hexokit:@19",
        server: "hexokit",
        sessionName: "main",
        windowId: "@19",
        windowName: "backend-api",
        shortAddr: "loom2/hexokit/@19",
        canonicalUrl: "https://hk-loom2.tail1234.ts.net/hexokit/19",
      },
    ];

    render(
      <ComposeTabPicker
        anchor={anchor}
        items={items}
        activeIndex={0}
        onActiveIndexChange={onActiveIndexChange}
        showFilterInput={true}
        filterQuery=""
        onFilterQueryChange={vi.fn()}
        onSelect={onSelect}
        onClose={onClose}
      />,
    );

    const filterInput = screen.getByTestId("compose-tab-picker-filter");
    fireEvent.keyDown(filterInput, { key: "ArrowDown" });
    expect(onActiveIndexChange).toHaveBeenCalledWith(1);

    fireEvent.keyDown(filterInput, { key: "Enter" });
    expect(onSelect).toHaveBeenCalledWith(items[0]);

    fireEvent.keyDown(filterInput, { key: "Escape" });
    expect(onClose).toHaveBeenCalledTimes(1);

    anchor.remove();
  });
});
