import { describe, it, expect } from "vitest";
import { parseLayoutTree } from "./layout-tree";
import { deriveSidebarSplitState, type SplitSessionLike } from "./sidebar-split";

function makeMap(
  entries: [string, SplitSessionLike[]][],
): Map<string, SplitSessionLike[]> {
  return new Map(entries);
}

describe("deriveSidebarSplitState", () => {
  it("returns empty maps when no windows host foreign leaves or are away", () => {
    const sessions = makeMap([
      [
        "ws",
        [
          {
            windows: [
              { windowId: "@1", name: "alpha", layout: "h(tty,code)" },
              { windowId: "@2", name: "beta", layout: "tty" },
            ],
          },
        ],
      ],
    ]);
    const res = deriveSidebarSplitState(sessions, "ws", "@1", parseLayoutTree("h(tty,code)"));
    expect(res.hostCountByKey.size).toBe(0);
    expect(res.onScreenPartnerKeys.size).toBe(0);
    expect(res.awayHolderNameByKey.size).toBe(0);
  });

  it("derives host tile count, on-screen partners, and away holder names across groups", () => {
    const sessions = makeMap([
      [
        "ws",
        [
          {
            windows: [
              { windowId: "@1", name: "tab-split-view", layout: "h(tty,@2/tty,@3/tty)" },
              { windowId: "@2", name: "tile-header-telemetry", awayIn: { tty: "@1" } },
            ],
          },
          {
            windows: [
              { windowId: "@3", name: "fab-core", awayIn: { tty: "@1" } },
              { windowId: "@4", name: "docs-index" },
            ],
          },
        ],
      ],
    ]);
    const currentLayout = parseLayoutTree("h(tty,@2/tty,@3/tty)");
    const res = deriveSidebarSplitState(sessions, "ws", "@1", currentLayout);
    expect(res.hostCountByKey.get("ws:@1")).toBe(3);
    expect(res.hostCountByKey.has("ws:@2")).toBe(false);
    expect(Array.from(res.onScreenPartnerKeys)).toEqual(["ws:@2", "ws:@3"]);
    expect(res.awayHolderNameByKey.get("ws:@2")).toBe("tab-split-view");
    expect(res.awayHolderNameByKey.get("ws:@3")).toBe("tab-split-view");
    expect(res.awayHolderNameByKey.has("ws:@4")).toBe(false);
  });

  it("uses optimistic currentLayout for active tab before SSE confirms awayIn", () => {
    const sessions = makeMap([
      [
        "ws",
        [
          {
            windows: [
              { windowId: "@1", name: "host", layout: "tty" },
              { windowId: "@2", name: "guest", layout: "tty" },
            ],
          },
        ],
      ],
    ]);
    const optimistic = parseLayoutTree("h(tty,@2/tty)");
    const res = deriveSidebarSplitState(sessions, "ws", "@1", optimistic);
    expect(res.hostCountByKey.get("ws:@1")).toBe(2);
    expect(res.onScreenPartnerKeys.has("ws:@2")).toBe(true);
    expect(res.awayHolderNameByKey.get("ws:@2")).toBe("host");
  });

  it("keeps host badge and away holder visible when viewing a different tab", () => {
    const sessions = makeMap([
      [
        "ws",
        [
          {
            windows: [
              { windowId: "@1", name: "host", layout: "h(tty,@2/tty)" },
              { windowId: "@2", name: "guest", awayIn: { tty: "@1" } },
              { windowId: "@3", name: "other", layout: "tty" },
            ],
          },
        ],
      ],
    ]);
    const res = deriveSidebarSplitState(sessions, "ws", "@3", parseLayoutTree("tty"));
    expect(res.hostCountByKey.get("ws:@1")).toBe(2);
    expect(res.onScreenPartnerKeys.size).toBe(0);
    expect(res.awayHolderNameByKey.get("ws:@2")).toBe("host");
  });
});
