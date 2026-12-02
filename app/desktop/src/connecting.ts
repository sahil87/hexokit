/**
 * Connecting overlay — what a window shows while its active host view's
 * main-frame load is pending. Without it the window is an empty dark view
 * (the SPA draws the strip, so nothing is draggable either) until the page
 * commits or the load watchdog hands over to the recover page.
 *
 * Deliberately electron-free: the page markup and the show/hide timing are
 * pure and covered by `connecting.test.ts`. The overlay WebContentsView and
 * its per-window lifecycle live in `main.ts`.
 */

/** Pending loads shorter than this never show the overlay (no flash). */
export const CONNECTING_DELAY_MS = 400;

export type ConnectingAction =
  | { kind: "hide" }
  | { kind: "show" }
  | { kind: "wait"; ms: number };

/**
 * What the overlay should do for the window's active host view, given when
 * its pending main-frame load started (null when nothing is pending).
 */
export function connectingAction(
  pendingSince: number | null,
  now: number,
  delayMs: number = CONNECTING_DELAY_MS,
): ConnectingAction {
  if (pendingSince === null) return { kind: "hide" };
  const elapsed = now - pendingSince;
  return elapsed >= delayMs ? { kind: "show" } : { kind: "wait", ms: delayMs - elapsed };
}

function escapeHtml(text: string): string {
  return text
    .replace(/&/g, "&amp;")
    .replace(/</g, "&lt;")
    .replace(/>/g, "&gt;")
    .replace(/"/g, "&quot;")
    .replace(/'/g, "&#39;");
}

/** `host[:port]` for display; the raw input when it is not a URL. */
function displayOrigin(origin: string): string {
  try {
    return new URL(origin).host;
  } catch {
    return origin;
  }
}

/**
 * The overlay document as a `data:` URL: script-free (CSP `default-src
 * 'none'`), every interpolated string HTML-escaped, the whole page a window
 * drag region, and a CSS-only spinner that holds still under
 * prefers-reduced-motion.
 */
export function connectingPageUrl(hostName: string, origin: string): string {
  const name = escapeHtml(hostName);
  const where = escapeHtml(displayOrigin(origin));
  const html = `<!doctype html><html lang="en"><head><meta charset="utf-8">
<meta http-equiv="Content-Security-Policy" content="default-src 'none'; style-src 'unsafe-inline'">
<title>Connecting to ${name}</title>
<style>
:root{color-scheme:light dark;--bg:#0f1117;--text:#e8eaf0;--muted:#7a8394;--track:#2a3040;--accent:#5b8af0}
@media (prefers-color-scheme:light){:root{--bg:#f8f9fb;--text:#1a1d24;--muted:#6b7280;--track:#d1d5db;--accent:#4a7ae8}}
html,body{height:100%;margin:0}
body{display:grid;place-items:center;background:var(--bg);color:var(--text);font-family:ui-monospace,SFMono-Regular,Menlo,monospace;font-size:14px;-webkit-app-region:drag;user-select:none;cursor:default}
main{display:grid;justify-items:center;gap:14px;text-align:center;padding:0 24px}
.spinner{width:22px;height:22px;border-radius:50%;border:2px solid var(--track);border-top-color:var(--accent);animation:spin .9s linear infinite}
@keyframes spin{to{transform:rotate(360deg)}}
@media (prefers-reduced-motion:reduce){.spinner{animation:none;border-color:var(--accent)}}
h1{margin:0;font-size:14px;font-weight:500}
p{margin:0;color:var(--muted);font-size:12px}
</style></head><body><main role="status" aria-live="polite">
<div class="spinner" aria-hidden="true"></div>
<h1>Connecting to ${name}…</h1>
<p>${where}</p>
</main></body></html>`;
  return `data:text/html;charset=utf-8,${encodeURIComponent(html)}`;
}
