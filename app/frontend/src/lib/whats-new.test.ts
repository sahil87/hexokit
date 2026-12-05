import { afterEach, describe, expect, it, vi } from "vitest";
import { fetchWhatsNew, isPostID, loadAmbientWhatsNew, parseWhatsNewList, WHATS_NEW_BASE } from "./whats-new";

const post = { id: "3.1-b", title: "A post", teaser: "More", thumb: false };
const list = { schema: 1, posts: [post] };

afterEach(() => {
  localStorage.clear();
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

describe("what's-new feed", () => {
  it("accepts schema 1, strips unknown fields, and bounds text by code point", () => {
    expect(parseWhatsNewList({
      ...list,
      posts: [
        { ...post, title: "💡".repeat(81), teaser: "x".repeat(161), url: "https://example.invalid" },
        { ...post, id: "3.1.9" },
        { ...post, id: "3.2", title: null },
        { ...post, id: "3.3", teaser: 1 },
        { ...post, id: "3.4", thumb: "true" },
      ],
    })).toEqual([{ ...post, title: "💡".repeat(80), teaser: "x".repeat(160) }]);
    expect(parseWhatsNewList({ ...list, schema: 2 })).toBeNull();
    expect(parseWhatsNewList({ schema: 1 })).toBeNull();
    expect(parseWhatsNewList({ schema: 1, posts: [] })).toEqual([]);
  });

  it("validates the version and suffix bounds", () => {
    for (const id of ["v3.2", "1234.1", "3.12345", "3.1-", "3.1-b2/../", "3.1-B", "3.1-longerthan16charsx", "3.1\n"]) {
      expect(isPostID(id)).toBe(false);
    }
    expect(isPostID("123.1234-0123456789abcdef")).toBe(true);
  });

  it("fetches once per minor per day and bypasses the cache on demand", async () => {
    const clock = vi.spyOn(Date, "now").mockReturnValue(100);
    const fetch = vi.fn(async (_url: URL) => Response.json(list));
    vi.stubGlobal("fetch", fetch);
    await expect(loadAmbientWhatsNew("")).resolves.toBeNull();
    await expect(Promise.all([loadAmbientWhatsNew("3.1"), loadAmbientWhatsNew("3.1")])).resolves.toEqual([[post], [post]]);
    await expect(loadAmbientWhatsNew("3.1")).resolves.toEqual([post]);
    expect(fetch).toHaveBeenCalledTimes(1);
    expect(String(fetch.mock.calls[0]?.[0])).toBe(`${WHATS_NEW_BASE}index.json`);
    clock.mockReturnValue(100 + 24 * 60 * 60 * 1000);
    await loadAmbientWhatsNew("3.1");
    await loadAmbientWhatsNew("3.2");
    await fetchWhatsNew();
    await fetchWhatsNew();
    expect(fetch).toHaveBeenCalledTimes(5);
  });

  it("rate-limits unsuccessful ambient attempts and handles bad responses", async () => {
    const fetch = vi.fn(async () => new Response("not published", { status: 404 }));
    vi.stubGlobal("fetch", fetch);
    await expect(loadAmbientWhatsNew("4.18")).resolves.toBeNull();
    await expect(loadAmbientWhatsNew("4.18")).resolves.toBeNull();
    expect(fetch).toHaveBeenCalledTimes(1);
    fetch.mockRejectedValueOnce(new DOMException("Timed out", "TimeoutError"));
    await expect(fetchWhatsNew()).resolves.toBeNull();
    fetch.mockResolvedValueOnce(new Response("{"));
    await expect(fetchWhatsNew()).resolves.toBeNull();
  });
});
