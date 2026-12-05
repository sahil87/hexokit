import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, expect, it, vi } from "vitest";
import { AnnouncementDialog, announcementFrameKey, announcementThemeHash } from "./announcement-dialog";

const navigate = vi.hoisted(() => vi.fn());
vi.mock("@tanstack/react-router", () => ({ useNavigate: () => navigate }));
afterEach(() => { cleanup(); navigate.mockClear(); });

it("serializes the current theme tokens as hex without hashes", () => {
  const root = document.createElement("div");
  root.dataset.theme = "light";
  root.style.setProperty("--color-bg-primary", "#F8F9FB");
  root.style.setProperty("--color-text-primary", "#1a1d24");
  root.style.setProperty("--color-text-secondary", "#6b7280");
  root.style.setProperty("--color-border", "#d1d5db");
  root.style.setProperty("--color-accent-green", "#16a34a");
  document.body.append(root);
  expect(announcementThemeHash(root)).toBe("#mode=light&bg=f8f9fb&fg=1a1d24&muted=6b7280&line=d1d5db&accent=16a34a");
  root.remove();
});

it("only accepts a supported key from the current frame", () => {
  const iframe = document.createElement("iframe");
  document.body.append(iframe);
  const frame = iframe.contentWindow;
  const data = { source: "hexokit-whats-new", type: "key", key: "ArrowLeft" };
  expect(announcementFrameKey({ source: frame, data }, frame)).toBe("ArrowLeft");
  expect(announcementFrameKey({ source: window, data }, frame)).toBeNull();
  expect(announcementFrameKey({ source: frame, data: { ...data, source: "other" } }, frame)).toBeNull();
  expect(announcementFrameKey({ source: frame, data: { ...data, type: "navigate" } }, frame)).toBeNull();
  expect(announcementFrameKey({ source: frame, data: { ...data, key: "Enter" } }, frame)).toBeNull();
  expect(announcementFrameKey({ source: frame, data: { ...data, extra: true } }, frame)).toBeNull();
  iframe.remove();
});

it("opens HTTPS links externally and applies search-param links in place", () => {
  const close = vi.fn();
  render(<AnnouncementDialog
    item={{ type: "notice", notice: {
      id: "notice", kind: "must-see", since: "3.26.0", dismissed: false, title: "Notice", body: "Message",
      links: [{ label: "More", href: "https://example.com/help" }, { label: "Settings", href: "?settings=general" }],
    } }}
    status="ready" position={1} count={1} themeHash="" onClose={close} onOlder={vi.fn()} onNewer={vi.fn()}
  />);
  expect(screen.getByRole("link", { name: "More" })).toHaveAttribute("target", "_blank");
  expect(screen.getByRole("link", { name: "More" })).toHaveAttribute("rel", "noopener noreferrer");
  fireEvent.click(screen.getByRole("button", { name: "Settings" }));
  expect(close).toHaveBeenCalledOnce();
  expect(navigate.mock.calls[0]?.[0].search({ view: "web" })).toEqual({ settings: "general", view: "web" });
});
