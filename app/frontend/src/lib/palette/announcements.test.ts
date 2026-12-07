import { expect, it, vi } from "vitest";
import { buildAnnouncementActions, buildNoticeActions } from "./announcements";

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

it("offers the notice controls only while a notice is undismissed", () => {
  const toggle = vi.fn();
  const dismiss = vi.fn();
  expect(buildNoticeActions(false, false, toggle, dismiss)).toEqual([]);
  const collapsed = buildNoticeActions(true, false, toggle, dismiss);
  expect(collapsed.map((action) => action.label)).toEqual(["Notice: Show details", "Notice: Got it"]);
  expect(collapsed.map((action) => action.id)).toEqual(["notice-details", "notice-dismiss"]);
  collapsed.forEach((action) => action.onSelect());
  expect(toggle).toHaveBeenCalledOnce();
  expect(dismiss).toHaveBeenCalledOnce();
  expect(buildNoticeActions(true, true, toggle, dismiss).map((action) => action.label)[0]).toBe("Notice: Hide details");
});

it("offers the notice's settings link when it has one", () => {
  const toggle = vi.fn();
  const dismiss = vi.fn();
  const openSettings = vi.fn();
  const actions = buildNoticeActions(true, false, toggle, dismiss, openSettings);
  expect(actions.map((action) => action.id)).toEqual(["notice-details", "notice-open-settings", "notice-dismiss"]);
  expect(actions.map((action) => action.label)).toEqual([
    "Notice: Show details", "Notice: Open settings", "Notice: Got it",
  ]);
  actions[1].onSelect();
  expect(openSettings).toHaveBeenCalledOnce();
});
