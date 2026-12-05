import { describe, expect, it } from "vitest";
import {
  announcementHistory, announcementKey, noticeLinkKind, parseAnnouncementSlot, pickAnnouncement,
  type AnnouncementNotice, type AnnouncementSlot,
} from "./announcements";

const notice: AnnouncementNotice = {
  id: "notice", kind: "must-see", since: "3.8.1", title: "Notice", body: "Message", links: [], dismissed: false,
};
const slot: AnnouncementSlot = { minor: "3.10", whats_new: true, entries: [notice], posts_read: [] };
const posts = ["3.11", "3.10-b", "3.10", "3.9", "3.8"].map((id) => ({ id, title: id, teaser: "", thumb: false }));

describe("announcements", () => {
  it("prioritizes an unread notice over the newest post for this minor", () => {
    expect(pickAnnouncement(slot, posts)).toEqual({ type: "notice", notice });
    const noNotices = { ...slot, entries: [{ ...notice, dismissed: true }] };
    expect(pickAnnouncement(noNotices, posts)).toEqual({ type: "post", post: posts[1] });
    expect(pickAnnouncement({ ...noNotices, posts_read: ["3.10-b"] }, posts)).toBeNull();
    expect(pickAnnouncement({ ...noNotices, whats_new: false }, posts)).toBeNull();
    expect(pickAnnouncement({ ...noNotices, minor: "" }, posts)).toBeNull();
    expect(pickAnnouncement({ ...noNotices, minor: "3.12" }, posts)).toBeNull();
  });

  it("merges dismissed notices and posts in version order, through the current minor", () => {
    const history = announcementHistory({ ...slot, entries: [{ ...notice, dismissed: true }] }, posts);
    expect(history.map(announcementKey)).toEqual(["post:3.8", "notice:notice", "post:3.9", "post:3.10", "post:3.10-b"]);
    expect(announcementHistory({ ...slot, minor: "" }, posts).at(-1)).toEqual({ type: "post", post: posts[0] });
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
});
