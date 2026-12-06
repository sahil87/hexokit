import { notifyLocalStorageKey, subscribeLocalStorageKey } from "./local-storage-subscription";

const configuredBase = import.meta.env.VITE_WHATS_NEW_BASE?.trim();
export const WHATS_NEW_BASE = `${(configuredBase || "https://releases.hexokit.com").replace(/\/+$/, "")}/`;

const POST_ID = /^[0-9]{1,3}\.[0-9]{1,4}(?:-[a-z0-9]{1,16})?$/;
export const RELEASE_MINOR = /^[0-9]+\.[0-9]+$/;
const DAY_MS = 24 * 60 * 60 * 1000;
const FETCH_TIMEOUT_MS = 5_000;
const CLAIM_SETTLE_MS = 25;
const ATTEMPT_DB = "hexokit-whats-new";
const ATTEMPT_STORE = "attempts";

export type WhatsNewPost = {
  id: string;
  title: string;
  teaser: string;
  thumb: boolean;
};

/** The one reserved non-release post ID: the fresh-install welcome post. It has no release minor. */
export const WELCOME_POST_ID = "welcome";

export function isReleasePostID(value: unknown): value is string {
  return typeof value === "string" && POST_ID.test(value);
}

export function isPostID(value: unknown): value is string {
  return value === WELCOME_POST_ID || isReleasePostID(value);
}

function truncate(value: string, max: number): string {
  return Array.from(value).slice(0, max).join("");
}

function parsePosts(raw: unknown[]): WhatsNewPost[] {
  const seen = new Set<string>();
  return raw.flatMap((post: unknown) => {
    if (
      !post || typeof post !== "object" ||
      !("id" in post) || !isPostID(post.id) || seen.has(post.id) ||
      !("title" in post) || typeof post.title !== "string" ||
      !("teaser" in post) || typeof post.teaser !== "string" ||
      !("thumb" in post) || typeof post.thumb !== "boolean"
    ) return [];
    seen.add(post.id);
    return [{ id: post.id, title: truncate(post.title, 80), teaser: truncate(post.teaser, 160), thumb: post.thumb }];
  });
}

export function parseWhatsNewList(raw: unknown): WhatsNewPost[] | null {
  if (
    !raw || typeof raw !== "object" || !("schema" in raw) || raw.schema !== 1 ||
    !("posts" in raw) || !Array.isArray(raw.posts)
  ) return null;
  return parsePosts(raw.posts);
}

export function whatsNewPostURL(id: string): string {
  return new URL(`${id}/`, WHATS_NEW_BASE).href;
}

export async function fetchWhatsNew(): Promise<WhatsNewPost[] | null> {
  try {
    const res = await fetch(new URL("index.json", WHATS_NEW_BASE), {
      signal: AbortSignal.timeout(FETCH_TIMEOUT_MS),
      credentials: "omit",
      referrerPolicy: "no-referrer",
      cache: "no-cache",
    });
    return res.status === 200 ? parseWhatsNewList(await res.json()) : null;
  } catch {
    return null;
  }
}

type CachedFeed = {
  attemptedAt: number;
  status: "pending" | "succeeded" | "failed";
  posts: WhatsNewPost[];
  claim?: string;
};

const recentInThisPage = new Map<string, CachedFeed>();
const pending = new Map<string, Promise<WhatsNewPost[] | null>>();

function readStoredFeed(key: string): CachedFeed | undefined {
  try {
    const raw: unknown = JSON.parse(localStorage.getItem(key) ?? "null");
    if (
      !raw || typeof raw !== "object" || !("attemptedAt" in raw) || typeof raw.attemptedAt !== "number" ||
      !("posts" in raw) || !Array.isArray(raw.posts)
    ) return undefined;

    const { attemptedAt } = raw;
    if ("status" in raw && (raw.status === "pending" || raw.status === "succeeded" || raw.status === "failed")) {
      const claim = "claim" in raw && typeof raw.claim === "string" ? raw.claim : undefined;
      return { attemptedAt, status: raw.status, posts: parsePosts(raw.posts), claim };
    }
    // Lists cached before fetch progress had its own state.
    if ("succeeded" in raw && typeof raw.succeeded === "boolean") {
      return { attemptedAt, status: raw.succeeded ? "succeeded" : "failed", posts: parsePosts(raw.posts) };
    }
  } catch {
    // Storage can be unavailable in a private or embedded viewer.
  }
}

function loadCache(key: string): CachedFeed | undefined {
  const local = recentInThisPage.get(key);
  const stored = readStoredFeed(key);
  if (!local || !stored) return local ?? stored;
  if (stored.attemptedAt < local.attemptedAt) return local;
  // A quota error can leave this attempt's pending marker on disk.
  if (
    stored.attemptedAt === local.attemptedAt && stored.claim === local.claim &&
    stored.status === "pending" && local.status !== "pending"
  ) return local;
  return stored;
}

function writeStoredFeed(key: string, feed: CachedFeed): boolean {
  try {
    localStorage.setItem(key, JSON.stringify(feed));
    return true;
  } catch {
    return false;
  }
}

function publishFeed(key: string, feed: CachedFeed) {
  recentInThisPage.set(key, feed);
  writeStoredFeed(key, feed);
  notifyLocalStorageKey(key);
}

function feedKey(minor: string): string {
  return `hexokit-whats-new-feed:${WHATS_NEW_BASE}:${minor}`;
}

function visiblePosts(feed: CachedFeed | undefined): WhatsNewPost[] | null {
  return feed && feed.status !== "failed" ? feed.posts : null;
}

function attemptedRecently(timestamp: number | undefined): boolean {
  if (timestamp === undefined) return false;
  const age = Date.now() - timestamp;
  return age >= 0 && age < DAY_MS;
}

// IndexedDB read-write transactions serialize claims on the same origin,
// including plain HTTP. Only the attempt timestamp goes here. The reservation
// survives a full localStorage even when the pending feed cannot be saved.
async function reserveAttempt(key: string): Promise<boolean | null> {
  if (typeof indexedDB === "undefined") return null;
  let db: IDBDatabase | undefined;
  try {
    db = await new Promise<IDBDatabase | undefined>((resolve) => {
      const request = indexedDB.open(ATTEMPT_DB, 1);
      request.onupgradeneeded = () => request.result.createObjectStore(ATTEMPT_STORE);
      request.onsuccess = () => resolve(request.result);
      request.onerror = () => resolve(undefined);
    });
    if (!db) return null;

    const transaction = db.transaction(ATTEMPT_STORE, "readwrite");
    return await new Promise<boolean | null>((resolve) => {
      const attempts = transaction.objectStore(ATTEMPT_STORE);
      const read = attempts.get(key);
      let reserved = false;
      read.onsuccess = () => {
        const prior: unknown = read.result;
        if (attemptedRecently(typeof prior === "number" ? prior : undefined)) return;
        if (attemptedRecently(loadCache(key)?.attemptedAt)) return;
        attempts.put(Date.now(), key);
        reserved = true;
      };
      transaction.oncomplete = () => resolve(reserved);
      transaction.onabort = () => resolve(null);
    });
  } catch {
    return null;
  } finally {
    db?.close();
  }
}

async function refreshAmbient(key: string): Promise<WhatsNewPost[] | null> {
  const cached = loadCache(key);
  if (attemptedRecently(cached?.attemptedAt)) return visiblePosts(cached);
  const reserved = await reserveAttempt(key);
  const latest = loadCache(key);
  if (reserved === false || attemptedRecently(latest?.attemptedAt)) return visiblePosts(latest);

  const attempt: CachedFeed = {
    attemptedAt: Date.now(),
    status: "pending",
    posts: latest?.posts ?? [],
    claim: Math.random().toString(36).slice(2),
  };
  if (reserved === null && writeStoredFeed(key, attempt)) {
    // Some privacy settings disable IndexedDB. Give simultaneous storage
    // claims time to settle, then yield to the owner of the stored marker.
    notifyLocalStorageKey(key);
    await new Promise<void>((resolve) => setTimeout(resolve, CLAIM_SETTLE_MS));
    const stored = readStoredFeed(key);
    if (stored && stored.claim !== attempt.claim) return visiblePosts(stored);
  } else {
    publishFeed(key, attempt);
  }

  const posts = await fetchWhatsNew();
  publishFeed(key, { ...attempt, status: posts === null ? "failed" : "succeeded", posts: posts ?? attempt.posts });
  return posts;
}

export function loadAmbientWhatsNew(minor: string): Promise<WhatsNewPost[] | null> {
  if (!RELEASE_MINOR.test(minor)) return Promise.resolve(null);
  const key = feedKey(minor);
  const underway = pending.get(key);
  if (underway) return underway;
  const request = refreshAmbient(key).finally(() => pending.delete(key));
  pending.set(key, request);
  return request;
}

export function watchAmbientWhatsNew(minor: string, onPosts: (posts: WhatsNewPost[] | null) => void): () => void {
  const key = feedKey(minor);
  const publish = () => onPosts(visiblePosts(loadCache(key)));
  const unsubscribe = subscribeLocalStorageKey(key, publish);
  void loadAmbientWhatsNew(minor);
  publish();
  return unsubscribe;
}
