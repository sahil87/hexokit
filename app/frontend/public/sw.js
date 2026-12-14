// HexoKit service worker — Web Push delivery.
//
// Served at the origin root (/sw.js) so its scope covers the whole app. It is
// registered on app load (see src/lib/push.ts). Web Push requires a secure
// context (HTTPS or localhost); registration is skipped silently otherwise.

const DEFAULT_ICON = "/generated-icons/icon-192.png";
const DEFAULT_TITLE = "HexoKit";
const TAB_ROUTE_RE = /^\/[^/]+\/\d+$/;

// Normalize an untrusted deep-link value to `{ url, sameOrigin }`.
// Accepts:
// - relative same-origin paths (`/` and not `//` or `/\`)
// - same-origin absolute `http:` / `https:` URLs without userinfo
// - cross-origin `https:` URLs without userinfo whose pathname matches a tab
//   route (`/{server}/{N}`), so a localhost-subscribed desktop PWA can open a
//   canonical `https://<host>.ts.net/{server}/{N}` deep link directly
// Everything else falls back safely to the SW's own root URL (`sameOrigin: true`).
function normalizeNotificationTarget(value) {
  const rootURL = new URL("/", self.location.origin).href;
  const fallback = { url: rootURL, sameOrigin: true };
  if (typeof value !== "string" || !value) {
    return fallback;
  }

  if (value.startsWith("/")) {
    if (value.startsWith("//") || value.startsWith("/\\")) {
      return fallback;
    }
    try {
      const resolved = new URL(value, self.location.origin);
      if (resolved.origin !== self.location.origin) {
        return fallback;
      }
      return { url: resolved.href, sameOrigin: true };
    } catch (_e) {
      return fallback;
    }
  }

  try {
    const resolved = new URL(value);
    if (resolved.username || resolved.password) {
      return fallback;
    }
    if (
      resolved.origin === self.location.origin &&
      (resolved.protocol === "http:" || resolved.protocol === "https:")
    ) {
      return { url: resolved.href, sameOrigin: true };
    }
    if (resolved.protocol === "https:" && TAB_ROUTE_RE.test(resolved.pathname)) {
      return { url: resolved.href, sameOrigin: false };
    }
    return fallback;
  } catch (_e) {
    return fallback;
  }
}

// `push`: the browser's push service wakes the SW even when the PWA tab is
// closed, delivering the payload POSTed via `rk notify` → /api/notify.
self.addEventListener("push", (event) => {
  let data = {};
  try {
    if (event.data) data = event.data.json();
  } catch (_e) {
    // Non-JSON or empty payload — fall back to a plain-text body if present.
    try {
      data = { body: event.data ? event.data.text() : "" };
    } catch (_e2) {
      data = {};
    }
  }

  const title = (data && data.title) || DEFAULT_TITLE;
  const body = (data && data.body) || "";
  const icon = (data && data.icon) || DEFAULT_ICON;
  const target = normalizeNotificationTarget(data && data.url);

  event.waitUntil(
    self.registration.showNotification(title, {
      body,
      icon,
      data: { url: target.url },
    }),
  );
});

// `notificationclick`: focus an already-open HexoKit tab and navigate it when
// the target shares the SW's origin; for cross-origin canonical HTTPS tab links
// (e.g. a localhost SW receiving `https://*.ts.net/{server}/{N}`), open a new
// window directly without attempting a cross-origin `client.navigate`.
self.addEventListener("notificationclick", (event) => {
  event.notification.close();
  const data = event.notification.data || {};
  const target = normalizeNotificationTarget(data.url);

  if (!target.sameOrigin) {
    event.waitUntil(
      self.clients.openWindow
        ? self.clients.openWindow(target.url)
        : Promise.resolve(undefined),
    );
    return;
  }

  event.waitUntil(
    self.clients
      .matchAll({ type: "window", includeUncontrolled: true })
      .then((clientList) => {
        for (const client of clientList) {
          if ("focus" in client) {
            // Focus the existing tab and navigate it to the target when we can.
            // `client.navigate()` REJECTS for uncontrolled clients (matchAll
            // above includes them) and may be unavailable in some browsers —
            // in both cases fall back to a plain focus, which at least
            // surfaces the app; a rejection must never propagate into
            // waitUntil (it would surface as an unhandled SW error).
            if ("navigate" in client) {
              return client
                .navigate(target.url)
                .then((c) => (c || client).focus())
                .catch(() => client.focus());
            }
            return client.focus();
          }
        }
        if (self.clients.openWindow) return self.clients.openWindow(target.url);
        return undefined;
      }),
  );
});
