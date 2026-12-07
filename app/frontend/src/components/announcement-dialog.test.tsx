import { cleanup, render, screen } from "@testing-library/react";
import { afterEach, expect, it } from "vitest";
import { AnnouncementDialog, announcementFrameKey, announcementThemeHash } from "./announcement-dialog";

afterEach(cleanup);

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

it("renders a hosted post in the sandboxed frame with its version chip", () => {
  render(<AnnouncementDialog
    item={{ id: "3.27", title: "Release post", teaser: "", thumb: false }}
    status="ready" position={1} count={1} themeHash="#mode=dark" onClose={() => {}} onOlder={() => {}} onNewer={() => {}}
  />);
  expect(screen.getByText("3.27")).toBeVisible();
  expect(screen.getByTitle("Release post").getAttribute("src")).toMatch(/\/3\.27\/#mode=dark/);
});
