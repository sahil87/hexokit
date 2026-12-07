import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { TELEMETRY_NOTICE_ID, type AnnouncementNotice } from "@/lib/announcements";
import { NoticeStrip } from "./notice-strip";

const spies = vi.hoisted(() => ({
  commit: vi.fn<(enabled: boolean) => Promise<void>>(),
  addToast: vi.fn(),
}));

vi.mock("@/lib/palette/telemetry", () => ({ commitTelemetryPreference: spies.commit }));
vi.mock("@/components/toast", () => ({ useToast: () => ({ addToast: spies.addToast }) }));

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
  spies.commit.mockReset().mockResolvedValue(undefined);
  spies.addToast.mockReset();
});
afterEach(cleanup);

function renderStrip(overrides: Partial<Parameters<typeof NoticeStrip>[0]> = {}) {
  const props = {
    notice,
    expanded: false,
    onToggleDetails: vi.fn(),
    onDismiss: vi.fn(),
    onShown: vi.fn(),
    onFollowLink: vi.fn(),
    ...overrides,
  };
  return { ...render(<NoticeStrip {...props} />), props };
}

it("reports the displayed notice on mount and when the notice changes", () => {
  const view = renderStrip();
  expect(view.props.onShown).toHaveBeenCalledExactlyOnceWith(TELEMETRY_NOTICE_ID);
  view.rerender(<NoticeStrip
    {...view.props}
    notice={{ ...notice, id: "another-notice" }}
  />);
  expect(view.props.onShown).toHaveBeenLastCalledWith("another-notice");
});

it("stays collapsed by default and toggles its details", () => {
  const { props } = renderStrip();
  expect(screen.getByText(notice.title)).toBeVisible();
  expect(screen.queryByText("First paragraph.")).toBeNull();
  fireEvent.click(screen.getByRole("button", { name: "Details" }));
  expect(props.onToggleDetails).toHaveBeenCalledOnce();
});

it("renders the body paragraphs and links when expanded", () => {
  renderStrip({ expanded: true });
  expect(screen.getByText("First paragraph.")).toBeVisible();
  expect(screen.getByText("Second paragraph with shll telemetry disable.")).toBeVisible();
  expect(screen.getByRole("link", { name: "Details and public numbers" }))
    .toHaveAttribute("rel", "noopener noreferrer");
  expect(screen.getByRole("button", { name: "Settings" })).toBeVisible();
});

it("hands a search link to the provider, which merges it and dismisses", () => {
  const { props } = renderStrip({ expanded: true });
  fireEvent.click(screen.getByRole("button", { name: "Settings" }));
  expect(props.onFollowLink).toHaveBeenCalledExactlyOnceWith("?settings=all/telemetry.enabled");
  expect(props.onDismiss).not.toHaveBeenCalled();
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
