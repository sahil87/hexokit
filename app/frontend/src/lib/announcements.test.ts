import { describe, expect, it } from "vitest";
import {
  announcementHistory, announcementKey, announcementVersion, noticeLinkKind, parseAnnouncementSlot, pickAnnouncement,
  type AnnouncementNotice, type AnnouncementSlot,
} from "./announcements";
import { WELCOME_POST_ID, type WhatsNewPost } from "./whats-new";

const notice: AnnouncementNotice = {
  id: "notice", kind: "must-see", since: "3.8.1", title: "Notice", body: "Message", links: [], dismissed: false,
};
const slot: AnnouncementSlot = { minor: "3.10", whats_new: true, entries: [notice], posts_read: [], welcome: false };
const feed = (...ids: string[]): WhatsNewPost[] => ids.map((id) => ({ id, title: id, teaser: "", thumb: false }));
const posts = feed("3.11", "3.10-b", "3.10", "3.9", "3.8");
const welcomePost = feed(WELCOME_POST_ID)[0]!;
const quiet = { ...slot, entries: [{ ...notice, dismissed: true }] };
const pickedID = (current: AnnouncementSlot, available: WhatsNewPost[]) => {
  const item = pickAnnouncement(current, available);
  return item?.type === "post" ? item.post.id : item?.notice.id ?? null;
};

describe("announcements", () => {
  it("prioritizes an unread notice over the newest post for this minor", () => {
    expect(pickAnnouncement(slot, posts)).toEqual({ type: "notice", notice });
    const noNotices = { ...slot, entries: [{ ...notice, dismissed: true }] };
    expect(pickAnnouncement(noNotices, posts)).toEqual({ type: "post", post: posts[1] });
    expect(pickAnnouncement({ ...noNotices, posts_read: ["3.10-b"] }, posts)).toBeNull();
    expect(pickAnnouncement({ ...noNotices, whats_new: false }, posts)).toBeNull();
    expect(pickAnnouncement({ ...noNotices, minor: "" }, posts)).toBeNull();
    expect(pickAnnouncement({ ...noNotices, minor: "3.12" }, posts)).toEqual({ type: "post", post: posts[0] });
  });

  it("falls back to the newest unread release post newer than the newest read one", () => {
    const skipped = { ...quiet, minor: "3.37" };
    const archive = feed("3.36", "3.30", "3.27");
    expect(pickedID({ ...skipped, posts_read: ["3.27"] }, archive)).toBe("3.36");
    expect(pickedID({ ...skipped, posts_read: ["3.36", "3.27"] }, archive)).toBeNull();
    expect(pickedID({ ...skipped, posts_read: ["3.27"] }, feed("3.37", ...archive.map(({ id }) => id)))).toBe("3.37");
    expect(pickedID({ ...skipped, posts_read: ["3.37", "3.27"] }, feed("3.37", "3.36"))).toBeNull();
    expect(pickedID({ ...skipped, posts_read: [] }, archive)).toBe("3.36");
  });

  it("offers the bare post of the running minor first, and any read mark for it silences the minor", () => {
    const running = { ...quiet, minor: "3.37", posts_read: ["3.36"] };
    const twoPosts = feed("3.37", "3.37-b", "3.36");
    expect(pickedID(running, twoPosts)).toBe("3.37");
    expect(pickedID({ ...running, posts_read: ["3.37", "3.36"] }, twoPosts)).toBeNull();
    expect(pickedID({ ...running, posts_read: ["3.37-b"] }, twoPosts)).toBeNull();
  });

  it("never offers a post newer than the running minor, and compares minors numerically", () => {
    expect(pickedID({ ...quiet, minor: "3.37" }, feed("3.38", "3.37", "3.36"))).toBe("3.37");
    expect(pickedID({ ...quiet, minor: "3.37" }, feed("3.38"))).toBeNull();
    expect(pickedID({ ...quiet, minor: "3.10", posts_read: ["3.9"] }, feed("3.10", "3.9"))).toBe("3.10");
    expect(pickedID({ ...quiet, minor: "10.1", posts_read: ["9.99"] }, feed("10.1", "9.99"))).toBe("10.1");
  });

  it("ignores the welcome read mark when bounding release posts", () => {
    expect(pickedID({ ...quiet, minor: "3.37", posts_read: [WELCOME_POST_ID] }, feed("3.36", "3.30"))).toBe("3.36");
  });

  it("ranks the welcome post after notices and before release posts", () => {
    const withWelcome = [...feed("3.10"), welcomePost];
    const pending = { ...slot, welcome: true };
    expect(pickAnnouncement(pending, withWelcome)).toEqual({ type: "notice", notice });
    expect(pickAnnouncement({ ...quiet, welcome: true }, withWelcome)).toEqual({ type: "post", post: welcomePost });
    expect(pickedID({ ...quiet, welcome: false }, withWelcome)).toBe("3.10");
    expect(pickedID({ ...quiet, welcome: true }, feed("3.10"))).toBe("3.10");
    expect(pickAnnouncement({ ...quiet, welcome: true, whats_new: false }, withWelcome)).toBeNull();
    expect(pickAnnouncement({ ...quiet, welcome: true, minor: "" }, withWelcome)).toBeNull();
    expect(pickedID({ ...quiet, welcome: true, minor: "3.37" }, withWelcome)).toBe(WELCOME_POST_ID);
    expect(pickedID({ ...quiet, minor: "" }, withWelcome)).toBeNull();
  });

  it("labels the welcome post Welcome and release posts by minor", () => {
    expect(announcementVersion({ type: "post", post: welcomePost })).toBe("Welcome");
    expect(announcementVersion({ type: "post", post: feed("3.37-b")[0]! })).toBe("3.37");
    expect(announcementVersion({ type: "notice", notice })).toBe("3.8");
  });

  it("merges dismissed notices and posts in version order, through the current minor", () => {
    const history = announcementHistory({ ...slot, entries: [{ ...notice, dismissed: true }] }, posts);
    expect(history.map(announcementKey)).toEqual(["post:3.8", "notice:notice", "post:3.9", "post:3.10", "post:3.10-b"]);
    expect(announcementHistory({ ...slot, minor: "" }, posts).at(-1)).toEqual({ type: "post", post: posts[0] });
  });

  it("always lists the welcome post first, regardless of the running minor", () => {
    const history = announcementHistory(
      { ...slot, minor: "3.26", entries: [{ ...notice, since: "3.26.4", dismissed: true }] },
      [...feed("3.27", "3.25"), welcomePost],
    );
    expect(history.map(announcementKey)).toEqual(["post:welcome", "post:3.25", "notice:notice"]);
    expect(announcementHistory({ ...slot, minor: "" }, [welcomePost, ...posts]).map(announcementKey)[0]).toBe("post:welcome");
  });

  it("withholds hosted posts until an explicit release or development slot arrives", () => {
    expect(announcementHistory(null, posts)).toEqual([]);
    expect(announcementHistory({ ...slot, minor: "" }, posts).at(-1)).toEqual({ type: "post", post: posts[0] });
  });

  it("accepts only the supported notice link forms and skips malformed entries", () => {
    expect(noticeLinkKind("?settings=general")).toBe("search");
    expect(noticeLinkKind("https://example.com/help")).toBe("external");
    expect(noticeLinkKind("javascript:alert(1)")).toBeNull();
    expect(noticeLinkKind("http://example.com/help")).toBeNull();
    expect(parseAnnouncementSlot({
      ...slot,
      posts_read: ["3.8", "nope"],
      entries: [
        { ...notice, links: [{ label: "Settings", href: "?settings=general" }, { label: "Bad", href: "//other" }] },
        { ...notice, since: "garbage" },
      ],
    })).toMatchObject({
      posts_read: ["3.8"],
      entries: [{ id: notice.id, links: [{ label: "Settings", href: "?settings=general" }] }],
    });
    expect(parseAnnouncementSlot({ ...slot, minor: "dev" })).toBeNull();
  });

  it("reads the welcome flag only when it is boolean true", () => {
    const { welcome: _omitted, ...olderDaemon } = slot;
    expect(parseAnnouncementSlot(olderDaemon)?.welcome).toBe(false);
    expect(parseAnnouncementSlot({ ...slot, welcome: "true" })?.welcome).toBe(false);
    expect(parseAnnouncementSlot({ ...slot, welcome: 1 })?.welcome).toBe(false);
    expect(parseAnnouncementSlot({ ...slot, welcome: true })?.welcome).toBe(true);
    expect(parseAnnouncementSlot({ ...slot, posts_read: ["welcome", "hello"] })?.posts_read).toEqual(["welcome"]);
  });
});
