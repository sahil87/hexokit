/**
 * The tile fixture starts a literal loopback page and a fresh Electron shell
 * with isolated userData and a single web tile on the rig's tmux server.
 * The local guest server holds the real navigation until the test releases
 * it. The tests read Electron events directly and subscribe to the SPA's
 * bridge during the user-facing checks.
 */
import { expect } from "@playwright/test";
import { findPage } from "./_shell";
import { guestView, READY_TIMEOUT, test } from "./_web-guest";

let releaseNavigation: () => void;
const nextDocument = new Promise<void>((resolve) => { releaseNavigation = resolve; });
test.use({
  guestResponse: {
    serve: async (request, response) => {
      if (request.url === "/next") await nextDocument;
      response.setHeader("Content-Type", "text/html");
      response.end("<!doctype html><title>Navigation test</title><p>Find this guest text</p>");
    },
  },
});

/**
 * Proves: Electron's event order when a native guest changes its fragment
 * and uses the History API.
 * Steps:
 * 1. Wait for the guest's initial load to settle.
 * 2. Trace fragment, pushState, main-frame and subframe navigations.
 * 3. Assert each loading and navigation sequence.
 */
test("traces native guest same-document navigation", async ({ tile }) => {
  const { app, host, guestOrigin } = tile;
  await expect(host.getByTestId("web-load-progress")).toHaveCount(0, { timeout: READY_TIMEOUT });
  const guestId = (await guestView(app, guestOrigin))?.id;
  const traces = await app.evaluate(async ({ webContents }, id) => {
    const guest = id && webContents.fromId(id);
    if (!guest) throw new Error("guest webContents is missing");
    const events: string[] = [];
    guest.on("did-start-loading", () => events.push(`did-start-loading main=${guest.isLoadingMainFrame()}`));
    guest.on("did-stop-loading", () => events.push("did-stop-loading"));
    guest.on("did-start-navigation", (details) =>
      events.push(`did-start-navigation same=${details.isSameDocument} main=${details.isMainFrame}`),
    );
    guest.on("did-navigate-in-page", () => events.push("did-navigate-in-page"));
    const trace = async (script: string) => {
      const navigated = new Promise<void>((resolve) => guest.once("did-navigate-in-page", () => resolve()));
      await guest.executeJavaScript(script);
      await navigated;
      if (guest.isLoading()) await new Promise<void>((resolve) => guest.once("did-stop-loading", resolve));
      await guest.executeJavaScript("new Promise(resolve => requestAnimationFrame(() => resolve()))");
      return events.splice(0);
    };
    const sameDocument = {
      fragment: await trace("void (location.hash = 'fragment')"),
      pushState: await trace("history.pushState({}, '', '/pushed')"),
    };
    const subframeStopped = new Promise<void>((resolve) => guest.once("did-stop-loading", resolve));
    await guest.executeJavaScript(`const iframe = document.createElement("iframe");
      iframe.src = "/subframe"; document.body.append(iframe); void 0`);
    await subframeStopped;
    const subframe = events.splice(0);
    const mainFrameStopped = new Promise<void>((resolve) => guest.once("did-stop-loading", resolve));
    await guest.loadURL(new URL("/full-document", guest.getURL()).href);
    await mainFrameStopped;
    return { ...sameDocument, subframe, mainFrame: events };
  }, guestId);
  const inPage = [
    "did-start-loading main=false",
    "did-start-navigation same=true main=true",
    "did-navigate-in-page",
    "did-stop-loading",
  ];
  expect(traces.fragment).toEqual(inPage);
  expect(traces.pushState).toEqual(inPage);
  expect(traces.subframe).toEqual([
    "did-start-loading main=false",
    "did-start-navigation same=false main=false",
    "did-stop-loading",
  ]);
  expect(traces.mainFrame).toEqual([
    "did-start-loading main=true",
    "did-start-navigation same=false main=true",
    "did-stop-loading",
  ]);
});

/**
 * Proves: fragment and History API changes preserve the guest slot, the find
 * query and idle chrome while updating the address. A real navigation
 * immediately following an in-page change shows and clears loading feedback.
 * Steps:
 * 1. Wait for the guest, open find and enter a matching query.
 * 2. Record loading relays, progress and spinner mounts, and native bounds.
 * 3. Change the hash and push a new history entry. Verify the address and
 *    find query after each update, with no loading feedback or bounds change.
 * 4. Push another history entry and immediately start a real navigation.
 *    Observe progress while the response is held, then let it clear.
 */
test("in-page changes preserve find and only a document load shows progress", async ({ tile }) => {
  const { app, host, guestOrigin } = tile;
  const guestPage = await findPage(app, (url) => url.startsWith(`${guestOrigin}/`), READY_TIMEOUT);
  const progress = host.getByTestId("web-load-progress");
  const spinner = host.getByTestId("web-tab-spinner");
  const address = host.getByRole("textbox", { name: "URL", exact: true });
  const find = host.getByPlaceholder("Find in page");
  await expect(progress).toHaveCount(0, { timeout: READY_TIMEOUT });
  await expect(guestPage.getByText("Find this guest text")).toBeVisible();
  await host.getByRole("button", { name: "Find in page" }).click();
  await find.fill("guest text");
  await expect(find).toHaveValue("guest text");

  const guestId = (await guestView(app, guestOrigin))?.id;
  await app.evaluate(({ BrowserWindow, WebContentsView }, id) => {
    const view = BrowserWindow.getAllWindows()[0].contentView.children.find(
      (child) => child instanceof WebContentsView && child.webContents.id === id,
    );
    if (!view) throw new Error("native guest view is missing");
    const changes: Electron.Rectangle[] = [];
    Reflect.set(view, "observedBounds", changes);
    view.on("bounds-changed", () => changes.push(view.getBounds()));
  }, guestId);

  await host.evaluate(() => {
    const trace = { loading: [] as boolean[], mounts: [] as string[] };
    Reflect.set(window, "webLoadingTrace", trace);
    Reflect.get(window, "runkitShell").web.onEvent((event: { kind: string; loading: boolean }) => {
      if (event.kind === "loading") trace.loading.push(event.loading);
    });
    const selectors = '[data-testid="web-load-progress"], [data-testid="web-tab-spinner"]';
    const observer = new MutationObserver((records) => {
      for (const record of records) {
        for (const node of record.addedNodes) {
          if (!(node instanceof Element)) continue;
          if (node.matches(selectors)) trace.mounts.push(node.getAttribute("data-testid")!);
          for (const match of node.querySelectorAll(selectors)) {
            trace.mounts.push(match.getAttribute("data-testid")!);
          }
        }
      }
    });
    observer.observe(document.body, { childList: true, subtree: true });
  });
  const readTrace = () => host.evaluate(() => Reflect.get(window, "webLoadingTrace"));

  await guestPage.evaluate(() => { location.hash = "fragment"; });
  await expect(address).toHaveValue(/#fragment$/);
  await expect(find).toHaveValue("guest text");
  await guestPage.evaluate(() => { history.pushState({}, "", "/pushed"); });
  await expect(address).toHaveValue(/\/pushed$/);
  await expect(find).toHaveValue("guest text");
  await expect(progress).toHaveCount(0);
  await expect(spinner).toHaveCount(0);
  expect(await readTrace()).toEqual({ loading: [], mounts: [] });
  const boundsChanges = await app.evaluate(({ BrowserWindow, WebContentsView }, id) => {
    const view = BrowserWindow.getAllWindows()[0].contentView.children.find(
      (child) => child instanceof WebContentsView && child.webContents.id === id,
    );
    if (!view) throw new Error("native guest view is missing");
    return Reflect.get(view, "observedBounds");
  }, guestId);
  expect(boundsChanges).toEqual([]);

  try {
    await guestPage.evaluate(() => {
      history.pushState({}, "", "#last");
      location.assign("/next");
    });
    await expect(progress.locator(".rk-web-progress-track")).toBeVisible();
    await expect(spinner).toBeVisible();
    expect((await readTrace()).loading).toEqual([true]);
  } finally {
    releaseNavigation();
  }

  await expect(address).toHaveValue(/\/next$/);
  await expect(progress).toHaveCount(0);
  await expect(spinner).toHaveCount(0);
  expect((await readTrace()).loading).toEqual([true, false]);
});
