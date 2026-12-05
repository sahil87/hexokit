const configuredBase = import.meta.env.VITE_WHATS_NEW_BASE?.trim();
export const WHATS_NEW_BASE = `${(configuredBase || "https://releases.hexokit.com").replace(/\/+$/, "")}/`;

const POST_ID = /^[0-9]{1,3}\.[0-9]{1,4}(?:-[a-z0-9]{1,16})?$/;
export const RELEASE_MINOR = /^[0-9]+\.[0-9]+$/;
const DAY_MS = 24 * 60 * 60 * 1000;
const FETCH_TIMEOUT_MS = 5_000;

export type WhatsNewPost = {
  id: string;
  title: string;
  teaser: string;
  thumb: boolean;
};

export function isPostID(value: unknown): value is string {
  return typeof value === "string" && POST_ID.test(value);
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
  succeeded: boolean;
  posts: WhatsNewPost[];
};

const recentInThisPage = new Map<string, CachedFeed>();
const pending = new Map<string, Promise<WhatsNewPost[] | null>>();

function loadCache(key: string): CachedFeed | undefined {
  const inMemory = recentInThisPage.get(key);
  try {
    const raw: unknown = JSON.parse(localStorage.getItem(key) ?? "null");
    if (
      raw && typeof raw === "object" && "attemptedAt" in raw && typeof raw.attemptedAt === "number" &&
      "succeeded" in raw && typeof raw.succeeded === "boolean" && "posts" in raw && Array.isArray(raw.posts) &&
      (!inMemory || raw.attemptedAt >= inMemory.attemptedAt)
    ) {
      return { attemptedAt: raw.attemptedAt, succeeded: raw.succeeded, posts: parsePosts(raw.posts) };
    }
  } catch {
    // Storage can be unavailable in a private or embedded viewer.
  }
  return inMemory;
}

function saveCache(key: string, feed: CachedFeed) {
  recentInThisPage.set(key, feed);
  try {
    localStorage.setItem(key, JSON.stringify(feed));
  } catch {
    // The page still deduplicates requests when storage is unavailable.
  }
}

export function loadAmbientWhatsNew(minor: string): Promise<WhatsNewPost[] | null> {
  if (!RELEASE_MINOR.test(minor)) return Promise.resolve(null);
  const key = `hexokit-whats-new-feed:${WHATS_NEW_BASE}:${minor}`;
  const underway = pending.get(key);
  if (underway) return underway;
  const cached = loadCache(key);
  const now = Date.now();
  if (cached && now - cached.attemptedAt >= 0 && now - cached.attemptedAt < DAY_MS) {
    return Promise.resolve(cached.succeeded ? cached.posts : null);
  }

  const lastGood = cached?.posts ?? [];
  saveCache(key, { attemptedAt: now, succeeded: false, posts: lastGood });
  const request = fetchWhatsNew().then((posts) => {
    saveCache(key, { attemptedAt: now, succeeded: posts !== null, posts: posts ?? lastGood });
    pending.delete(key);
    return posts;
  });
  pending.set(key, request);
  return request;
}
