import { cleanup, fireEvent, render, renderHook, screen } from "@testing-library/react";
import { afterEach, expect, it, vi } from "vitest";
import { useReportNativeGuest } from "@/lib/native-guest-presence";
import type { AnnouncementItem } from "@/lib/announcements";
import { AnnouncementPreview, useAnnouncementPreviewPlacement } from "./announcement-preview";

const viewport = vi.hoisted(() => ({ mobile: false }));
vi.mock("@/hooks/use-is-mobile", () => ({ useIsMobile: () => viewport.mobile }));
afterEach(() => { cleanup(); viewport.mobile = false; });

it("selects the ticker for a mobile viewport or an active native guest", () => {
  const { result, rerender } = renderHook(useAnnouncementPreviewPlacement);
  expect(result.current).toBe("card");
  viewport.mobile = true;
  rerender();
  expect(result.current).toBe("ticker");
  viewport.mobile = false;
  rerender();
  const guest = renderHook(() => useReportNativeGuest(true));
  expect(result.current).toBe("ticker");
  guest.unmount();
  expect(result.current).toBe("card");
});

it("shows thumbnail and teaser only in the card and leaves initial focus in place", () => {
  const item: AnnouncementItem = { type: "post", post: { id: "3.26", title: "Version post", teaser: "Teaser", thumb: true } };
  const read = vi.fn();
  const dismiss = vi.fn();
  const view = render(<><button>Terminal control</button><AnnouncementPreview item={item} placement="card" onRead={read} onDismiss={dismiss} /></>);
  screen.getByRole("button", { name: "Terminal control" }).focus();
  expect(screen.getByRole("img", { name: "Version post" })).toHaveAttribute("loading", "lazy");
  expect(screen.getByText("Teaser")).toBeVisible();
  view.rerender(<><button>Terminal control</button><AnnouncementPreview item={item} placement="ticker" onRead={read} onDismiss={dismiss} /></>);
  expect(screen.queryByRole("img")).toBeNull();
  expect(screen.queryByText("Teaser")).toBeNull();
  expect(screen.getByRole("button", { name: "Terminal control" })).toHaveFocus();
  fireEvent.click(screen.getByRole("button", { name: "Read" }));
  fireEvent.click(screen.getByRole("button", { name: "Dismiss announcement" }));
  expect(read).toHaveBeenCalledOnce();
  expect(dismiss).toHaveBeenCalledOnce();
});
