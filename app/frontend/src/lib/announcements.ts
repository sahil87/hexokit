import { isPostID, isReleasePostID, RELEASE_MINOR, WELCOME_POST_ID, type WhatsNewPost } from "./whats-new";

export type NoticeLink = { label: string; href: string };

export type AnnouncementNotice = {
  id: string;
  kind: "must-see";
  since: string;
  title: string;
  body: string;
  links: NoticeLink[];
  dismissed: boolean;
};

export type AnnouncementSlot = {
  minor: string;
  whats_new: boolean;
  entries: AnnouncementNotice[];
  posts_read: string[];
  welcome: boolean;
};

export type AnnouncementItem =
  | { type: "post"; post: WhatsNewPost }
  | { type: "notice"; notice: AnnouncementNotice };

const NOTICE_ID = /^[a-z0-9-]{1,48}$/;
const NOTICE_VERSION = /^[0-9]+\.[0-9]+\.[0-9]+$/;
const WELCOME_LABEL = "Welcome";

export function noticeLinkKind(href: string): "external" | "search" | null {
  if (href.startsWith("?")) return "search";
  return href.startsWith("https://") && URL.canParse(href) ? "external" : null;
}

function isNoticeLink(raw: unknown): raw is NoticeLink {
  return !!raw && typeof raw === "object" &&
    "label" in raw && typeof raw.label === "string" &&
    "href" in raw && typeof raw.href === "string" && noticeLinkKind(raw.href) !== null;
}

function parseNotice(raw: unknown): AnnouncementNotice | null {
  if (
    !raw || typeof raw !== "object" ||
    !("id" in raw) || typeof raw.id !== "string" || !NOTICE_ID.test(raw.id) || raw.id === "posts" ||
    !("kind" in raw) || raw.kind !== "must-see" ||
    !("since" in raw) || typeof raw.since !== "string" || !NOTICE_VERSION.test(raw.since) ||
    !("title" in raw) || typeof raw.title !== "string" ||
    !("body" in raw) || typeof raw.body !== "string" ||
    !("dismissed" in raw) || typeof raw.dismissed !== "boolean"
  ) return null;
  const links: unknown[] = "links" in raw && Array.isArray(raw.links) ? raw.links : [];
  return {
    id: raw.id, kind: raw.kind, since: raw.since, title: raw.title, body: raw.body,
    dismissed: raw.dismissed, links: links.filter(isNoticeLink).slice(0, 2),
  };
}

export function parseAnnouncementSlot(raw: unknown): AnnouncementSlot | null {
  if (
    !raw || typeof raw !== "object" ||
    !("minor" in raw) || typeof raw.minor !== "string" || (raw.minor !== "" && !RELEASE_MINOR.test(raw.minor)) ||
    !("whats_new" in raw) || typeof raw.whats_new !== "boolean" ||
    !("entries" in raw) || !Array.isArray(raw.entries) ||
    !("posts_read" in raw) || !Array.isArray(raw.posts_read)
  ) return null;
  return {
    minor: raw.minor, whats_new: raw.whats_new,
    entries: raw.entries.map(parseNotice).filter((notice) => notice !== null),
    posts_read: raw.posts_read.filter(isPostID),
    // Older daemons omit the field, which means no welcome post.
    welcome: "welcome" in raw && raw.welcome === true,
  };
}

export function firstUnreadNotice(slot: AnnouncementSlot | null): AnnouncementNotice | undefined {
  return slot?.entries.find((entry) => !entry.dismissed);
}

/** The release minor of a release post ID, or null for the welcome post and anything else without one. */
function releaseMinor(id: string): string | null {
  return isReleasePostID(id) ? id.split("-", 1)[0] ?? "" : null;
}

function newestReadMinor(postsRead: string[]): string | null {
  let newest: string | null = null;
  for (const id of postsRead) {
    const minor = releaseMinor(id);
    if (minor !== null && (newest === null || compareVersions(minor, newest) > 0)) newest = minor;
  }
  return newest;
}

/**
 * Picks the automatic preview: the newest undismissed notice, then the pending
 * welcome post, then the first release post in feed order (newest first) that
 * is no newer than the running minor and newer than every read release post.
 * The bound on the newest read post limits an upgrade to one card, so older
 * unread posts stay in Help history instead of chaining.
 */
export function pickAnnouncement(slot: AnnouncementSlot | null, posts: WhatsNewPost[]): AnnouncementItem | null {
  const notice = firstUnreadNotice(slot);
  if (notice) return { type: "notice", notice };
  // Hosted posts need the feature enabled and a release minor; dev builds get none.
  if (!slot?.whats_new || !slot.minor) return null;
  const welcome = slot.welcome ? posts.find((item) => item.id === WELCOME_POST_ID) : undefined;
  if (welcome) return { type: "post", post: welcome };
  const running = slot.minor;
  const newestRead = newestReadMinor(slot.posts_read);
  const post = posts.find((item) => {
    const minor = releaseMinor(item.id);
    return minor !== null && compareVersions(minor, running) <= 0 &&
      (newestRead === null || compareVersions(minor, newestRead) > 0);
  });
  return post ? { type: "post", post } : null;
}

function compareVersions(a: string, b: string): number {
  const [aMajor = 0, aMinor = 0, aPatch = 0] = a.split(".").map(Number);
  const [bMajor = 0, bMinor = 0, bPatch = 0] = b.split(".").map(Number);
  return aMajor - bMajor || aMinor - bMinor || aPatch - bPatch;
}

export function announcementVersion(item: AnnouncementItem): string {
  if (item.type === "notice") return item.notice.since.split(".").slice(0, 2).join(".");
  return releaseMinor(item.post.id) ?? WELCOME_LABEL;
}

export function announcementKey(item: AnnouncementItem): string {
  return item.type === "post" ? `post:${item.post.id}` : `notice:${item.notice.id}`;
}

/** Oldest first. The welcome post is always first and exempt from the running-minor bound. */
export function announcementHistory(slot: AnnouncementSlot | null, posts: WhatsNewPost[]): AnnouncementItem[] {
  if (!slot) return [];
  const { minor } = slot;
  const welcome: AnnouncementItem[] = posts
    .filter((post) => post.id === WELCOME_POST_ID)
    .map((post) => ({ type: "post", post }));
  const versioned: { version: string; item: AnnouncementItem }[] = [];
  // Feed is newest first. A stable sort retains this tie order.
  for (const post of [...posts].reverse()) {
    const version = releaseMinor(post.id);
    if (version !== null && (!minor || compareVersions(version, minor) <= 0)) {
      versioned.push({ version, item: { type: "post", post } });
    }
  }
  for (const notice of [...slot.entries].reverse()) versioned.push({ version: notice.since, item: { type: "notice", notice } });
  versioned.sort((a, b) => compareVersions(a.version, b.version));
  return [...welcome, ...versioned.map(({ item }) => item)];
}
