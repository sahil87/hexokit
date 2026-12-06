import type { Page } from "@playwright/test";
import type { AnnouncementNotice, AnnouncementSlot } from "../../src/lib/announcements";
import { emitAnnouncements, mockStateSocket } from "./_state-socket-mock";

const BASE = "https://releases.hexokit.com/";
// Mirrors WELCOME_POST_ID in src/lib/whats-new.ts, which reads import.meta.env
// and so cannot load in Playwright's Node runtime.
export const WELCOME_POST_ID = "welcome";
export const newestTitle = "A smaller way to find the bigger changes";
export const olderTitle = "The previous what's-new post";
export const laterTitle = "A post from a later minor";
export const welcomeTitle = "Welcome. Here is where everything is.";
export const notice: AnnouncementNotice = {
  id: "test-notice", kind: "must-see", since: "3.27.1",
  title: "A notice about this host", body: "A change you should see.",
  links: [{ label: "Host settings", href: "?settings=general" }],
  dismissed: false,
};
export const telemetryNotice: AnnouncementNotice = {
  id: "telemetry-notice",
  kind: "must-see",
  since: "3.26.4",
  title: "HexoKit now sends anonymous usage pings",
  body: "Once a day while you use it, this install reports its version, platform and the kind of client connected. No names, paths or terminal content. Sending starts 24 hours after this notice first appears.",
  links: [
    { label: "What is sent", href: "https://hexokit.com/docs/telemetry/" },
    { label: "Settings", href: "?settings=all/telemetry.enabled" },
  ],
  dismissed: false,
};
const posts = [
  { id: "3.28", title: laterTitle, teaser: "Coming later", thumb: false },
  { id: "3.27", title: newestTitle, teaser: "Browse the release highlights and catch up on older posts.", thumb: false },
  { id: "3.26", title: olderTitle, teaser: "Older release highlights.", thumb: false },
];
const welcomePost = { id: WELCOME_POST_ID, title: welcomeTitle, teaser: "Four things to know, then the tour.", thumb: false };

export async function mockAnnouncements(
  page: Page,
  options: {
    slot?: Partial<AnnouncementSlot>;
    /** Publish the welcome post in the feed, after every release post as the generator does. */
    welcomeInFeed?: boolean;
    /** Arm the slot's welcome flag on the first mark, as the daemon does for a mark-less state file. */
    freshInstall?: boolean;
    failList?: boolean;
    deferSlot?: boolean;
    feedGate?: Promise<void>;
    failMutations?: boolean;
    injectSlot?: (slot: AnnouncementSlot) => Promise<(slot: AnnouncementSlot) => void | Promise<void>>;
  } = {},
) {
  const slot: AnnouncementSlot = {
    minor: "3.27", whats_new: true, entries: [], posts_read: [], welcome: false, ...options.slot,
  };
  const feed = options.welcomeInFeed ? [...posts, welcomePost] : posts;
  let marked = false;
  let listRequests = 0;
  const mutations: string[] = [];
  let broadcast: (next: AnnouncementSlot) => void | Promise<void> = emitAnnouncements;
  if (options.injectSlot) broadcast = await options.injectSlot(slot);
  else await mockStateSocket(page, { announcements: options.deferSlot ? undefined : slot });

  // Every request to the release origin is either served here or aborted.
  await page.route(`${BASE}**`, async (route) => {
    const path = new URL(route.request().url()).pathname;
    if (path === "/index.json") {
      listRequests++;
      if (options.feedGate) await options.feedGate;
      await route.fulfill({
        status: options.failList ? 503 : 200,
        headers: { "access-control-allow-origin": "*" },
        json: { schema: 1, generated_at: "2026-12-05T12:00:00Z", posts: feed },
      });
      return;
    }
    const post = feed.find(({ id }) => path === `/${id}/`);
    if (!post) {
      await route.abort();
      return;
    }
    await route.fulfill({
      contentType: "text/html",
      body: `<!doctype html><meta charset="utf-8"><style>
        body { margin: 0; padding: 24px; font: 16px system-ui; color: var(--fg); background: var(--bg) }
        h1 { max-width: 24ch; margin-top: 12px; font-size: clamp(24px, 6vw, 38px); }
        small { color: var(--accent); font: 12px monospace }
        button { color: inherit; border: 1px solid var(--line); background: transparent; padding: 8px; border-radius: 4px }
      </style>
      <small>HEXOKIT ${post.id}</small><h1>${post.title.replaceAll("&", "&amp;").replaceAll("<", "&lt;")}</h1>
      <p>${post.teaser}</p><button>Focus post</button>
      <script>
        const theme = new URLSearchParams(location.hash.slice(1));
        for (const name of ["bg", "fg", "line", "accent"]) {
          const hex = theme.get(name);
          if (/^[0-9a-f]{6}$/.test(hex)) document.documentElement.style.setProperty("--" + name, "#" + hex);
        }
        addEventListener("keydown", (event) => {
          if (["Escape", "ArrowLeft", "ArrowRight"].includes(event.key)) {
            parent.postMessage({source:"hexokit-whats-new", type:"key", key:event.key}, "*");
          }
        });
      </script>`,
    });
  });

  const updateSlot = (patch: Partial<AnnouncementSlot>) => {
    // Reconnecting sockets replay the latest marks from this same slot.
    Object.assign(slot, patch);
    return broadcast(slot);
  };
  await page.route("**/api/announcements/**", async (route) => {
    const path = new URL(route.request().url()).pathname.slice("/api/announcements/".length);
    mutations.push(path);
    if (options.failMutations) {
      await route.fulfill({ status: 500, json: { error: "Could not save announcement" } });
      return;
    }
    await route.fulfill({ json: { status: "ok" } });
    if (options.freshInstall && !marked) await updateSlot({ welcome: true });
    marked = true;
    const match = /^posts\/([^/]+)\/read$/.exec(path);
    if (match?.[1]) {
      const welcome = slot.welcome && match[1] !== WELCOME_POST_ID;
      await updateSlot({ posts_read: [...slot.posts_read, match[1]], welcome });
    }
    if (path.endsWith("/dismiss")) {
      await updateSlot({ entries: slot.entries.map((entry) => path === `${entry.id}/dismiss` ? { ...entry, dismissed: true } : entry) });
    }
  });
  return { mutations, requests: () => listRequests, updateSlot };
}
