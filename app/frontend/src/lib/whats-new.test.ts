import { afterEach, describe, expect, it, vi } from "vitest";
import {
  fetchWhatsNew, isPostID, isReleasePostID, loadAmbientWhatsNew, watchAmbientWhatsNew, parseWhatsNewList, WELCOME_POST_ID,
  WHATS_NEW_BASE,
} from "./whats-new";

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

  it("accepts the reserved welcome ID as a post but not as a release post", () => {
    expect(isPostID(WELCOME_POST_ID)).toBe(true);
    expect(isReleasePostID(WELCOME_POST_ID)).toBe(false);
    expect(isReleasePostID("3.26-b")).toBe(true);
    for (const id of ["Welcome", "welcome-b", "hello", " welcome"]) expect(isPostID(id)).toBe(false);
    const feed = { schema: 1, posts: [{ id: WELCOME_POST_ID, title: "Welcome", teaser: "", thumb: false }] };
    expect(parseWhatsNewList(feed)).toEqual(feed.posts);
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

  it("keeps a peer tab's last good list while it refreshes, then follows its completed attempt", async () => {
    const minor = "7.2";
    const key = `hexokit-whats-new-feed:${WHATS_NEW_BASE}:${minor}`;
    const attemptedAt = Date.now();
    const fetch = vi.fn();
    vi.stubGlobal("fetch", fetch);
    localStorage.setItem(key, JSON.stringify({ attemptedAt, status: "pending", posts: [post] }));
    const onPosts = vi.fn();
    const unsubscribe = watchAmbientWhatsNew(minor, onPosts);
    try {
      expect(onPosts).toHaveBeenLastCalledWith([post]);
      const refreshed = { ...post, title: "Refreshed" };
      const update = (status: "succeeded" | "failed") => {
        const newValue = JSON.stringify({ attemptedAt, status, posts: [refreshed] });
        localStorage.setItem(key, newValue);
        window.dispatchEvent(new StorageEvent("storage", { key, newValue, storageArea: localStorage }));
      };
      update("succeeded");
      expect(onPosts).toHaveBeenLastCalledWith([refreshed]);
      await Promise.resolve();
      expect(onPosts).toHaveBeenLastCalledWith([refreshed]);
      update("failed");
      expect(onPosts).toHaveBeenLastCalledWith(null);
      expect(fetch).not.toHaveBeenCalled();
    } finally {
      unsubscribe();
    }
  });

  it("delivers a successful response when only the pending cache write fits", async () => {
    const minor = "7.3";
    const key = `hexokit-whats-new-feed:${WHATS_NEW_BASE}:${minor}`;
    const realSetItem = Storage.prototype.setItem;
    vi.spyOn(Storage.prototype, "setItem").mockImplementation(function (this: Storage, itemKey, value) {
      if (itemKey === key && JSON.parse(value).status === "succeeded") {
        throw new DOMException("Storage is full", "QuotaExceededError");
      }
      realSetItem.call(this, itemKey, value);
    });
    const fetch = vi.fn(async () => Response.json(list));
    vi.stubGlobal("fetch", fetch);
    const onPosts = vi.fn();
    const unsubscribe = watchAmbientWhatsNew(minor, onPosts);
    try {
      await expect(loadAmbientWhatsNew(minor)).resolves.toEqual([post]);
      expect(JSON.parse(localStorage.getItem(key) ?? "null")).toMatchObject({ status: "pending" });
      expect(onPosts).toHaveBeenLastCalledWith([post]);
      await expect(loadAmbientWhatsNew(minor)).resolves.toEqual([post]);
      expect(fetch).toHaveBeenCalledTimes(1);
    } finally {
      unsubscribe();
    }
  });

  it("settles simultaneous storage claims when IndexedDB is unavailable", async () => {
    vi.stubGlobal("indexedDB", undefined);
    vi.resetModules();
    const otherTab = await import("./whats-new");
    const minor = "7.4";
    const key = `hexokit-whats-new-feed:${WHATS_NEW_BASE}:${minor}`;
    const realGetItem = Storage.prototype.getItem;
    let staleReads = 4;
    vi.spyOn(Storage.prototype, "getItem").mockImplementation(function (this: Storage, itemKey) {
      // Both tabs saw an empty cache before either got the other tab's write.
      if (itemKey === key && staleReads > 0) {
        staleReads--;
        return null;
      }
      return realGetItem.call(this, itemKey);
    });
    const fetch = vi.fn(async () => Response.json(list));
    vi.stubGlobal("fetch", fetch);
    await Promise.all([loadAmbientWhatsNew(minor), otherTab.loadAmbientWhatsNew(minor)]);
    expect(fetch).toHaveBeenCalledTimes(1);
    await expect(loadAmbientWhatsNew(minor)).resolves.toEqual([post]);
    await expect(otherTab.loadAmbientWhatsNew(minor)).resolves.toEqual([post]);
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
