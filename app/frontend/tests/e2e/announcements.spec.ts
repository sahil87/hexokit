/**
 * Announcement workflows run on the isolated rig's Host page. Each case
 * installs a mock state socket, POST handlers and route stubs for every release
 * site request before navigation. The POST handlers mirror the daemon's marks
 * into the slot, including the welcome flag: armed by the first mark when a
 * case opts into a fresh install, and cleared when the welcome post is read.
 * The mobile case sets a 375 × 812 viewport. Each test gets a new browser
 * context and no host-global settings are changed. The compose-strip case is
 * the exception to the Host page and the full socket mock: it needs a live
 * terminal, so `beforeAll` creates a tmux session on the rig server, the real
 * state socket passes through with only its announcements slot replaced, and
 * `afterAll` kills the session.
 */
import { expect, test } from "@playwright/test";
import {
  laterTitle, liveStateSocketWithSlot, mockAnnouncements, newestTitle, notice, olderTitle, telemetryNotice, WELCOME_POST_ID, welcomeTitle,
} from "./_announcements";
import { openPalette, resolveWindow, seedComposeStrip } from "./_ready";
import { TMUX_SERVER, createSession, killSession } from "./_tmux";

/**
 * Proves: the desktop card opens the matching post, and history can be
 * navigated from both the parent dialog and the focused sandboxed frame.
 *
 * Steps:
 * 1. Navigate with a current, older and future post, then open the card.
 * 2. Check the iframe contract and verify the post was marked read.
 * 3. Use the older button, then ArrowRight from inside the frame.
 * 4. Refocus the newest frame, press Escape and verify the card is gone.
 */
test("desktop card reads and pages through hosted posts", async ({ page }) => {
  const fake = await mockAnnouncements(page);
  await page.goto("/");
  const preview = page.getByRole("complementary", { name: "Announcement" });
  await expect(preview).toHaveAttribute("data-announcement-preview", "card");
  await expect(preview).toContainText(newestTitle);
  const aboveStatus = await preview.evaluate((card) => {
    const status = document.querySelector(".rk-status-bar");
    return !status || card.getBoundingClientRect().bottom < status.getBoundingClientRect().top;
  });
  expect(aboveStatus).toBe(true);
  await preview.getByRole("button", { name: "Read" }).click();

  const dialog = page.getByRole("dialog", { name: "What's new" });
  const iframe = dialog.locator("iframe");
  await expect(iframe).toHaveAttribute("title", newestTitle);
  await expect(iframe).toHaveAttribute("sandbox", "allow-scripts allow-popups allow-popups-to-escape-sandbox");
  await expect(iframe).toHaveAttribute("referrerpolicy", "no-referrer");
  await expect(iframe).toHaveAttribute("src", /\/3\.27\/#mode=(light|dark)&bg=[0-9a-f]{6}/);
  await expect.poll(() => fake.mutations).toEqual(["posts/3.27/read"]);
  await expect(dialog.getByText("2 of 2")).toBeVisible();

  await dialog.getByRole("button", { name: "Older announcement" }).click();
  await expect(iframe).toHaveAttribute("title", olderTitle);
  await dialog.frameLocator("iframe").getByRole("button", { name: "Focus post" }).press("ArrowRight");
  await expect(iframe).toHaveAttribute("title", newestTitle);

  await dialog.frameLocator("iframe").getByRole("button", { name: "Focus post" }).press("Escape");
  await expect(dialog).toBeHidden();
  await expect(preview).toBeHidden();
  expect(fake.mutations).toEqual(["posts/3.27/read"]);
});

/**
 * Proves: a fresh install sees the telemetry notice as a strip with no
 * What's-new card, the welcome post appears as the corner card once the notice
 * is dismissed, and reading it opens first in history and hands the card to
 * the release post.
 *
 * Steps:
 * 1. Load a fresh install whose only notice is the telemetry notice and whose feed has the welcome post.
 * 2. Verify the strip shows the notice, no reader opens, and the shown mark is written.
 * 3. Click Got it, confirm the strip clears, and check the dismiss mark.
 * 4. Check the card shows the welcome title with a Welcome chip, then press Read.
 * 5. Verify the reader opens the welcome frame first in history and the welcome read mark.
 * 6. Close the reader and verify the card now offers the running minor's post.
 */
test("fresh install shows the welcome post after the telemetry notice", async ({ page }) => {
  const fake = await mockAnnouncements(page, {
    slot: { entries: [telemetryNotice] }, welcomeInFeed: true, freshInstall: true,
  });
  await page.goto("/");
  const strip = page.getByRole("complementary", { name: "Notice" });
  await expect(strip).toContainText(telemetryNotice.title);
  await expect(page.getByRole("dialog", { name: "What's new" })).toBeHidden();
  await expect(page.getByRole("complementary", { name: "Announcement" })).toBeHidden();
  await expect.poll(() => fake.mutations).toEqual([`${telemetryNotice.id}/shown`]);

  await strip.getByRole("button", { name: "Got it" }).click();
  await expect(strip).toBeHidden();
  await expect.poll(() => fake.mutations).toEqual([`${telemetryNotice.id}/shown`, `${telemetryNotice.id}/dismiss`]);

  const preview = page.getByRole("complementary", { name: "Announcement" });
  await expect(preview).toHaveAttribute("data-announcement-preview", "card");
  await expect(preview).toContainText(welcomeTitle);
  await expect(preview.getByText("Welcome", { exact: true })).toBeVisible();
  await preview.getByRole("button", { name: "Read" }).click();

  const dialog = page.getByRole("dialog", { name: "What's new" });
  const iframe = dialog.locator("iframe");
  await expect(iframe).toHaveAttribute("title", welcomeTitle);
  await expect(iframe).toHaveAttribute("src", new RegExp(`/${WELCOME_POST_ID}/#mode=(light|dark)&bg=[0-9a-f]{6}`));
  await expect(dialog.getByText("1 of 3")).toBeVisible();
  await expect.poll(() => fake.mutations).toEqual([
    `${telemetryNotice.id}/shown`, `${telemetryNotice.id}/dismiss`, `posts/${WELCOME_POST_ID}/read`,
  ]);

  await dialog.getByRole("button", { name: "Close announcement" }).click();
  await expect(dialog).toBeHidden();
  await expect(preview).toContainText(newestTitle);
});

/**
 * Proves: after skipping minors, the card offers the newest unread post up to
 * the running minor, and reading it leaves older unread posts in history only.
 *
 * Steps:
 * 1. Load a 3.30 host that last read 3.26, with posts for 3.28, 3.27 and 3.26.
 * 2. Check the card offers 3.28 with its version chip, then press Read.
 * 3. Verify the reader opens the 3.28 frame and the read mark.
 * 4. Close the reader and verify no card offers the still-unread 3.27.
 */
test("skipped minors fall back to the newest unread post once", async ({ page }) => {
  const fake = await mockAnnouncements(page, { slot: { minor: "3.30", posts_read: ["3.26"] } });
  await page.goto("/");
  const preview = page.getByRole("complementary", { name: "Announcement" });
  await expect(preview).toContainText(laterTitle);
  await expect(preview.getByText("3.28", { exact: true })).toBeVisible();
  await preview.getByRole("button", { name: "Read" }).click();

  const dialog = page.getByRole("dialog", { name: "What's new" });
  await expect(dialog.locator("iframe")).toHaveAttribute("src", /\/3\.28\/#mode=/);
  await expect.poll(() => fake.mutations).toEqual(["posts/3.28/read"]);

  await dialog.getByRole("button", { name: "Close announcement" }).click();
  await expect(dialog).toBeHidden();
  await expect(preview).toBeHidden();
  expect(fake.mutations).toEqual(["posts/3.28/read"]);
});

/**
 * Proves: the phone ticker fits the viewport, has a solid background, and its
 * dismiss control clears the announcement. The overflow menu can still open
 * the reader on demand.
 *
 * Steps:
 * 1. Open the Host page at 375 px and check the ticker, page width and
 *    background.
 * 2. Dismiss the ticker using its control and verify the read mark.
 * 3. Open What's new from the overflow menu and verify a fresh list request.
 */
test("mobile ticker fits and Help reopens the reader on demand", async ({ page }) => {
  await page.setViewportSize({ width: 375, height: 812 });
  const fake = await mockAnnouncements(page);
  await page.goto("/");
  const preview = page.getByRole("complementary", { name: "Announcement" });
  await expect(preview).toHaveAttribute("data-announcement-preview", "ticker");
  await expect(preview).toContainText(newestTitle);
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(375);
  expect(await preview.evaluate((el) => getComputedStyle(el).backgroundColor)).not.toBe("rgba(0, 0, 0, 0)");

  await preview.getByRole("button", { name: "Dismiss announcement" }).click();
  await expect(preview).toBeHidden();
  expect(fake.mutations).toEqual(["posts/3.27/read"]);

  await page.getByRole("button", { name: "More controls" }).click();
  await page.getByRole("menuitem", { name: "What's new" }).click();
  const dialog = page.getByRole("dialog", { name: "What's new" });
  await expect(dialog.locator("iframe")).toHaveAttribute("title", newestTitle);
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(375);
  expect(fake.requests()).toBe(2);
  expect(fake.mutations).toEqual(["posts/3.27/read"]);
});

/**
 * Proves: the palette can dismiss a visible announcement using the same mark.
 *
 * Steps:
 * 1. Wait for the desktop announcement card.
 * 2. Invoke Announcements: Dismiss through the command palette.
 * 3. Confirm the card clears and the post is marked read once.
 */
test("palette dismissal updates the host mark", async ({ page }) => {
  const fake = await mockAnnouncements(page);
  await page.goto("/");
  const preview = page.getByRole("complementary", { name: "Announcement" });
  await expect(preview).toBeVisible();
  const search = await openPalette(page);
  await search.fill("Announcements: Dismiss");
  await search.press("Enter");
  await expect(preview).toBeHidden();
  expect(fake.mutations).toEqual(["posts/3.27/read"]);
});

/**
 * Proves: a compiled notice renders in the inline strip even with hosted
 * previews disabled, and a later notice replaces it in the same strip without
 * opening the reader.
 *
 * Steps:
 * 1. Load a host with a notice and the feed setting off.
 * 2. Verify the strip shows the notice, the reader stays closed, and the shown mark is written.
 * 3. Follow the notice's Settings link and confirm the URL and dismissal mark.
 * 4. Inject a later notice and verify the strip carries it with no reader.
 */
test("compiled notices use the strip and never open the reader", async ({ page }) => {
  const fake = await mockAnnouncements(page, { slot: { entries: [notice], whats_new: false } });
  await page.goto("/");
  const strip = page.getByRole("complementary", { name: "Notice" });
  const dialog = page.getByRole("dialog", { name: "What's new" });
  await expect(strip).toContainText(notice.title);
  await expect(dialog).toBeHidden();
  await expect.poll(() => fake.mutations).toEqual([`${notice.id}/shown`]);
  expect(fake.requests()).toBe(0);

  await strip.getByRole("button", { name: "Details" }).click();
  await strip.getByRole("button", { name: "Host settings" }).click();
  await expect(page).toHaveURL(/\?settings=general/);
  await expect(strip).toBeHidden();
  await expect.poll(() => fake.mutations).toEqual([`${notice.id}/shown`, `${notice.id}/dismiss`]);
  await page.keyboard.press("Escape");
  await expect(page).not.toHaveURL(/\?settings=/);

  fake.updateSlot({ entries: [{ ...notice, id: "another-notice", title: "A later notice" }] });
  await expect(strip).toContainText("A later notice");
  await expect(dialog).toBeHidden();
});

/**
 * Proves: a failed ambient fetch stays quiet, while Help explains the failure
 * and offers the archive link.
 *
 * Steps:
 * 1. Load with a failed list and a dismissed notice in the slot.
 * 2. Confirm the ambient fetch occurred without a small form or strip.
 * 3. Open What's new from Help and check the error copy and archive link.
 */
test("feed failure is quiet until Help opens the reader", async ({ page }) => {
  const fake = await mockAnnouncements(page, { slot: { entries: [{ ...notice, dismissed: true }] }, failList: true });
  await page.goto("/");
  await expect.poll(fake.requests).toBe(1);
  await expect(page.getByRole("complementary", { name: "Announcement" })).toBeHidden();
  await expect(page.getByRole("complementary", { name: "Notice" })).toBeHidden();
  await page.getByRole("button", { name: "More controls" }).click();
  await page.getByRole("menuitem", { name: "What's new" }).click();
  const dialog = page.getByRole("dialog", { name: "What's new" });
  await expect(dialog.getByText("Could not load what's new")).toBeVisible();
  await expect(dialog.getByRole("link", { name: "Open archive" })).toHaveAttribute("href", "https://releases.hexokit.com/");
  expect(fake.mutations).toEqual([]);
});

/**
 * Proves: Help can fetch the list before the host slot arrives, and it waits
 * for the host version before loading any post frame.
 *
 * Steps:
 * 1. Hold the replay, open What's new, and wait for the loaded list.
 * 2. Verify that the reader waits for the version with no post iframe.
 * 3. Send the 3.27 release slot and verify that Help opens 3.27 with 3.26 in history.
 */
test("Help waits for the host minor before loading a post frame", async ({ page }) => {
  const fake = await mockAnnouncements(page, { deferSlot: true, slot: { whats_new: false } });
  await page.goto("/");
  await page.getByRole("button", { name: "More controls" }).click();
  await page.getByRole("menuitem", { name: "What's new" }).click();
  const reader = page.getByRole("dialog", { name: "What's new" });
  await expect(reader.getByText("Waiting for the host version…")).toBeVisible();
  await expect(reader.locator("iframe")).toHaveCount(0);

  await fake.updateSlot({});
  await expect(reader.locator("iframe")).toHaveAttribute("title", newestTitle);
  await expect(reader.getByText("2 of 2")).toBeVisible();
  expect(fake.requests()).toBe(1);
});

/**
 * Proves: an open second tab uses the last good list while the first tab
 * refreshes it, then picks up the completed list without a second fetch.
 *
 * Steps:
 * 1. Start a stalled refresh with an older good list in browser storage.
 * 2. Open another tab and check that it shows the cached post.
 * 3. Release the fetch and verify the refreshed title in both tabs.
 */
test("open tabs share the cached post and its completed refresh", async ({ page, context }) => {
  const cachedTitle = "An announcement from the last good feed";
  await page.addInitScript((title) => {
    localStorage.setItem("hexokit-whats-new-feed:https://releases.hexokit.com/:3.27", JSON.stringify({
      attemptedAt: Date.now() - 25 * 60 * 60 * 1000,
      succeeded: true,
      posts: [{ id: "3.27", title, teaser: "Cached teaser", thumb: false }],
    }));
  }, cachedTitle);
  // A promise released by hand: `Promise.withResolvers` needs Node 22 and CI runs Node 20.
  let releaseFeed!: () => void;
  const feedGate = new Promise<void>((resolve) => {
    releaseFeed = resolve;
  });
  const first = await mockAnnouncements(page, { feedGate });
  try {
    await page.goto("/");
    await expect.poll(first.requests).toBe(1);
    const secondTab = await context.newPage();
    const second = await mockAnnouncements(secondTab);
    await secondTab.goto("/");
    const preview = (viewer: typeof page) => viewer.getByRole("complementary", { name: "Announcement" });
    await expect(preview(secondTab)).toContainText(cachedTitle);
    expect(second.requests()).toBe(0);

    releaseFeed();
    await expect(preview(page)).toContainText(newestTitle);
    await expect(preview(secondTab)).toContainText(newestTitle);
    expect(second.requests()).toBe(0);
  } finally {
    releaseFeed();
  }
});

/**
 * Proves: two open tabs claim one ambient fetch even when both initially
 * see an empty cache and the secure-context Web Locks API is unavailable.
 *
 * Steps:
 * 1. Open two same-origin tabs with the slot held and an empty initial cache read.
 * 2. Replay the release slot to both tabs.
 * 3. Verify that both render the post and that one request served them.
 */
test("simultaneous tabs claim one announcement fetch on HTTP", async ({ page, context }) => {
  await context.addInitScript(() => {
    Object.defineProperty(navigator, "locks", { value: undefined });
    const getItem = Storage.prototype.getItem;
    let firstRead = true;
    Storage.prototype.getItem = function (key) {
      if (firstRead && key === "hexokit-whats-new-feed:https://releases.hexokit.com/:3.27") {
        firstRead = false;
        return null;
      }
      return getItem.call(this, key);
    };
  });
  const otherTab = await context.newPage();
  const first = await mockAnnouncements(page, { deferSlot: true });
  const second = await mockAnnouncements(otherTab, { deferSlot: true });
  await Promise.all([page.goto("/"), otherTab.goto("/")]);
  for (const tab of [page, otherTab]) {
    await expect(tab.getByRole("button", { name: "More controls" })).toBeVisible();
  }

  await first.updateSlot({});
  for (const tab of [page, otherTab]) {
    await expect(tab.getByRole("complementary", { name: "Announcement" })).toContainText(newestTitle);
  }
  expect(first.requests() + second.requests()).toBe(1);
});

/**
 * Proves: the desktop card clears a growing error toast stack and returns to
 * its prior position as the stack closes.
 *
 * Steps:
 * 1. Load the desktop card and record its resting bottom edge.
 * 2. Trigger two failed dismissals and check the card clears the two toasts.
 * 3. Advance the toast timers and verify the card returns to its resting edge.
 */
test("desktop card clears a growing toast stack", async ({ page }) => {
  await page.clock.install();
  await mockAnnouncements(page, { failMutations: true });
  await page.goto("/");
  const preview = page.getByRole("complementary", { name: "Announcement" });
  await expect(preview).toHaveAttribute("data-announcement-preview", "card");
  const cardBottom = () => preview.evaluate((card) => card.getBoundingClientRect().bottom);
  const restingBottom = await cardBottom();
  const dismiss = preview.getByRole("button", { name: "Dismiss announcement" });
  const stack = page.getByTestId("toast-stack");
  await dismiss.click();
  await expect(stack.getByRole("alert")).toHaveCount(1);
  await dismiss.click();
  await expect(stack.getByRole("alert")).toHaveCount(2);
  await expect.poll(async () => (await stack.evaluate((el) => el.getBoundingClientRect().top)) - (await cardBottom())).toBeGreaterThanOrEqual(11);

  await page.clock.fastForward(4_100);
  await expect(stack).toBeHidden();
  await expect.poll(cardBottom).toBeCloseTo(restingBottom);
});

test.describe("desktop card and the compose strip", () => {
  const session = `e2e-announce-compose-${Date.now()}`;
  test.beforeAll(() => createSession(session));
  test.afterAll(() => killSession(session));

  /**
   * Proves: on the terminal route the desktop card has a solid background and
   * sits above the docked compose strip instead of covering its input and Send
   * button, and keeps clear as the strip grows with a multi-line draft.
   *
   * Steps:
   * 1. Seed the strip on, pass the live state socket through with a 3.27 slot,
   *    and open the session's window.
   * 2. Wait for the terminal, the strip's textarea and the card.
   * 3. Check the card's background is not transparent and its bottom edge is
   *    at least 11 px above the strip's top.
   * 4. Type three Shift+Enter lines so the strip grows, and check again.
   */
  test("desktop card clears the docked compose strip as it grows", async ({ page }) => {
    test.setTimeout(60_000);
    await seedComposeStrip(page, true);
    await mockAnnouncements(page, { injectSlot: liveStateSocketWithSlot(page) });
    const { windowId } = await resolveWindow(page, TMUX_SERVER, session);
    await page.goto(`/${TMUX_SERVER}/${encodeURIComponent(windowId)}`, { waitUntil: "domcontentloaded" });
    await expect(page.locator(".xterm-screen")).toBeVisible({ timeout: 15_000 });
    const input = page.getByTestId("compose-strip-input");
    await expect(input).toBeVisible();
    const preview = page.getByRole("complementary", { name: "Announcement" });
    await expect(preview).toHaveAttribute("data-announcement-preview", "card");
    await expect(preview).toContainText(newestTitle);
    expect(await preview.evaluate((el) => getComputedStyle(el).backgroundColor)).not.toBe("rgba(0, 0, 0, 0)");

    const gap = () => page.evaluate(() => {
      const card = document.querySelector("[data-announcement-preview=card]")!.getBoundingClientRect();
      const strip = document.querySelector("[data-compose-strip]")!.getBoundingClientRect();
      return strip.top - card.bottom;
    });
    await expect.poll(gap).toBeGreaterThanOrEqual(11);

    const stripTop = () => page.getByTestId("compose-strip").evaluate((el) => el.getBoundingClientRect().top);
    const restingTop = await stripTop();
    await input.click();
    for (const line of ["one", "two", "three"]) {
      await input.pressSequentially(line);
      await input.press("Shift+Enter");
    }
    await expect.poll(stripTop).toBeLessThan(restingTop);
    await expect.poll(gap).toBeGreaterThanOrEqual(11);
  });
});
