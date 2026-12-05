/**
 * A real native guest runs inside the isolated Electron rig. The announcement
 * fixture injects its slot into the real rig state socket. It
 * stubs the release origin and mutations on the SPA page, and a private
 * loopback listener serves the guest in its separate Electron partition.
 */
import type { Page } from "@playwright/test";
import type { AnnouncementSlot } from "../../../frontend/src/lib/announcements";
import { test, expect, beat, READY_TIMEOUT } from "./_demo";
import { hostOrigins, startGuestStub, viewTree, type GuestStub } from "../e2e/_shell";
import { mockAnnouncements, newestTitle } from "../../../frontend/tests/e2e/_announcements";
import { TMUX_SERVER, createSession, killSession, listWindows, setWindowOption, stampWebTab } from "../../../frontend/tests/e2e/_tmux";

const SESSION = "demo-announcements";
let guest: GuestStub;

test.beforeAll(async () => {
  createSession(SESSION);
  guest = await startGuestStub((_request, response) => {
    response.setHeader("Content-Type", "text/html");
    response.end('<!doctype html><title>Native guest</title><body style="margin:0;background:#202e43;color:white;display:grid;place-items:center;height:100vh;font:700 32px system-ui">Native web tile</body>');
  });
});

test.afterAll(async () => {
  killSession(SESSION);
  if (guest) await new Promise<void>((resolve) => guest.server.close(() => resolve()));
});

// Playwright's WebSocket route installer waits on an Electron debugger
// binding. Inject a host-global frame at the renderer's own WebSocket seam
// so the daemon still supplies real window, layout and host information.
async function injectAnnouncements(page: Page, slot: AnnouncementSlot) {
  const source = `
    (() => {
      const NativeWebSocket = window.WebSocket;
      window.WebSocket = class AnnouncementWebSocket extends NativeWebSocket {
        constructor(url, protocols) {
          super(url, protocols);
          if (new URL(url, location.href).pathname !== "/ws/state") return;
          const publish = (data) => this.dispatchEvent(new MessageEvent("message", {
            data: JSON.stringify({op: "event", kind: "global", type: "announcements", data}),
          }));
          this.addEventListener("message", (event) => {
            if (event.isTrusted && typeof event.data === "string" && JSON.parse(event.data).type === "announcements") {
              event.stopImmediatePropagation();
              publish(announcements);
            }
          });
          let announcements = ${JSON.stringify(slot)};
          this.addEventListener("open", () => publish(announcements));
          window.addEventListener("mock-announcements", (event) => {
            if (this.readyState !== WebSocket.OPEN) return;
            announcements = event.detail;
            publish(announcements);
          });
        }
      };
    })();
  `;
  await page.addInitScript({ content: source });
  return (next: AnnouncementSlot) => page.evaluate((detail) => {
    window.dispatchEvent(new CustomEvent("mock-announcements", { detail }));
  }, next);
}

test("ticker stays above a native guest and the release iframe opens in Electron", async ({ app, hostPage }) => {
  const windowId = listWindows(SESSION)[0]?.windowId;
  if (!windowId) throw new Error("No tmux window for the guest");
  stampWebTab(windowId, guest.literalUrl);
  setWindowOption(windowId, "@rk_win_layout", "single:web");
  const origin = hostOrigins().a;
  const fake = await mockAnnouncements(hostPage, { injectSlot: (slot) => injectAnnouncements(hostPage, slot) });
  await hostPage.goto(`${origin}/${TMUX_SERVER}/${encodeURIComponent(windowId)}`, { waitUntil: "domcontentloaded" });
  await expect(hostPage.getByTestId("web-native-placeholder")).toBeVisible({ timeout: READY_TIMEOUT });

  const guestVisible = async () => (await viewTree(app)).some(
    (node) => node.url === guest.literalUrl && node.visible && node.bounds.width > 0,
  );
  await expect.poll(guestVisible, { timeout: READY_TIMEOUT }).toBe(true);
  const preview = hostPage.getByRole("complementary", { name: "Announcement" });
  if (process.env.DEMO_VARIANT === "before") {
    await expect(preview).toHaveCount(0);
    await beat(hostPage, 2500);
    return;
  }

  expect(await hostPage.evaluate(() => WebSocket.name)).toBe("AnnouncementWebSocket");
  await expect.poll(fake.requests).toBe(1);
  await expect(preview).toHaveAttribute("data-announcement-preview", "ticker");
  await beat(hostPage, 1500);
  await preview.getByRole("button", { name: "Read" }).click();
  const reader = hostPage.getByRole("dialog", { name: "What's new" });
  await expect(reader.frameLocator("iframe").getByRole("heading", { name: newestTitle })).toBeVisible();
  await expect.poll(guestVisible).toBe(false);
  await beat(hostPage, 1500);
  await reader.getByRole("button", { name: "Close announcement" }).click();
  await expect.poll(guestVisible).toBe(true);
  await beat(hostPage);
});
