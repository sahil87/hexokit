import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { TELEMETRY_NOTICE_ID, type AnnouncementNotice } from "@/lib/announcements";
import { NoticeStrip } from "./notice-strip";

const spies = vi.hoisted(() => ({
  mark: vi.fn<(id: string, action: string) => Promise<void>>(),
  commit: vi.fn<(enabled: boolean) => Promise<void>>(),
  addToast: vi.fn(),
  navigate: vi.fn(),
}));

vi.mock("@/api/client", () => ({ markAnnouncement: spies.mark }));
vi.mock("@/lib/palette/telemetry", () => ({ commitTelemetryPreference: spies.commit }));
vi.mock("@/components/toast", () => ({ useToast: () => ({ addToast: spies.addToast }) }));
vi.mock("@tanstack/react-router", () => ({ useNavigate: () => spies.navigate }));

const notice: AnnouncementNotice = {
  id: TELEMETRY_NOTICE_ID,
  kind: "must-see",
  since: "3.28.5",
  title: "HexoKit sends anonymous usage pings",
  body: "First paragraph.\n\nSecond paragraph with shll telemetry disable.",
  links: [
    { label: "Details and public numbers", href: "https://telemetry.hexokit.com" },
    { label: "Settings", href: "?settings=all/telemetry.enabled" },
  ],
  dismissed: false,
};

beforeEach(() => {
  spies.mark.mockReset().mockResolvedValue(undefined);
  spies.commit.mockReset().mockResolvedValue(undefined);
  spies.addToast.mockReset();
  spies.navigate.mockReset();
});
afterEach(cleanup);

function renderStrip(overrides: Partial<Parameters<typeof NoticeStrip>[0]> = {}) {
  const props = { notice, expanded: false, onToggleDetails: vi.fn(), onDismiss: vi.fn(), ...overrides };
  return { ...render(<NoticeStrip {...props} />), props };
}

it("reports the notice as shown once per page load, and again for a different notice", () => {
  const view = renderStrip();
  expect(spies.mark).toHaveBeenCalledExactlyOnceWith(TELEMETRY_NOTICE_ID, "shown");
  view.rerender(<NoticeStrip notice={notice} expanded={false} onToggleDetails={vi.fn()} onDismiss={vi.fn()} />);
  expect(spies.mark).toHaveBeenCalledOnce();
  view.rerender(<NoticeStrip
    notice={{ ...notice, id: "another-notice" }} expanded={false} onToggleDetails={vi.fn()} onDismiss={vi.fn()}
  />);
  expect(spies.mark).toHaveBeenLastCalledWith("another-notice", "shown");
  expect(spies.mark).toHaveBeenCalledTimes(2);
});

it("stays collapsed by default and toggles its details", () => {
  const { props } = renderStrip();
  expect(screen.getByText(notice.title)).toBeVisible();
  expect(screen.queryByText("First paragraph.")).toBeNull();
  fireEvent.click(screen.getByRole("button", { name: "Details" }));
  expect(props.onToggleDetails).toHaveBeenCalledOnce();
  expect(spies.mark).toHaveBeenCalledExactlyOnceWith(TELEMETRY_NOTICE_ID, "shown");
});

it("renders the body paragraphs and links when expanded", () => {
  renderStrip({ expanded: true });
  expect(screen.getByText("First paragraph.")).toBeVisible();
  expect(screen.getByText("Second paragraph with shll telemetry disable.")).toBeVisible();
  expect(screen.getByRole("link", { name: "Details and public numbers" }))
    .toHaveAttribute("rel", "noopener noreferrer");
  expect(screen.getByRole("button", { name: "Settings" })).toBeVisible();
});

it("dismisses and merges the route when a search link is followed", () => {
  const { props } = renderStrip({ expanded: true });
  fireEvent.click(screen.getByRole("button", { name: "Settings" }));
  expect(props.onDismiss).toHaveBeenCalledOnce();
  expect(spies.navigate.mock.calls[0]?.[0].search({ view: "web" }))
    .toEqual({ settings: "all/telemetry.enabled", view: "web" });
});

it("dismisses on Got it", () => {
  const { props } = renderStrip();
  fireEvent.click(screen.getByRole("button", { name: "Got it" }));
  expect(props.onDismiss).toHaveBeenCalledOnce();
});

it("turns telemetry off and then dismisses", async () => {
  const { props } = renderStrip();
  fireEvent.click(screen.getByRole("button", { name: "Turn off for HexoKit" }));
  await waitFor(() => expect(props.onDismiss).toHaveBeenCalledOnce());
  expect(spies.commit).toHaveBeenCalledExactlyOnceWith(false);
});

it("keeps the strip up and explains a failed turn-off", async () => {
  spies.commit.mockRejectedValue(new Error("Could not save settings"));
  const { props } = renderStrip();
  fireEvent.click(screen.getByRole("button", { name: "Turn off for HexoKit" }));
  await waitFor(() => expect(spies.addToast).toHaveBeenCalledWith("Could not save settings", "error"));
  expect(props.onDismiss).not.toHaveBeenCalled();
  expect(screen.getByRole("button", { name: "Turn off for HexoKit" })).toBeEnabled();
});

it("shows the telemetry action only on the telemetry notice", () => {
  renderStrip({ notice: { ...notice, id: "another-notice" } });
  expect(screen.queryByRole("button", { name: "Turn off for HexoKit" })).toBeNull();
  expect(screen.getByRole("button", { name: "Got it" })).toBeVisible();
});
