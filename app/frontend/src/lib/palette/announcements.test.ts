import { expect, it, vi } from "vitest";
import { buildAnnouncementActions } from "./announcements";

it("offers Help always and the other actions only while available", () => {
  const open = vi.fn();
  const dismiss = vi.fn();
  const older = vi.fn();
  const newer = vi.fn();
  expect(buildAnnouncementActions(open).map((action) => action.label)).toEqual(["Help: What's new"]);
  const actions = buildAnnouncementActions(open, dismiss, older, newer);
  expect(actions.map((action) => action.label)).toEqual([
    "Help: What's new", "Announcements: Dismiss", "Announcements: Older post", "Announcements: Newer post",
  ]);
  expect(actions.map((action) => action.onSelect)).toEqual([open, dismiss, older, newer]);
});
