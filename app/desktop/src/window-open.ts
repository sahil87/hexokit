import { findHostByIdentity, type HostList } from "./hosts";
import { normalizeStrictOrigin } from "./hosts-yaml";

/**
 * Window-open policy: what happens when a page in the shell requests a new
 * window (window.open / target="_blank").
 *
 * By default, any http(s) URL goes to the system browser and everything else
 * is dropped. Canonical tab URLs whose origin matches a registered host are
 * additionally parsed and resolved by `parseCanonicalTabUrl` /
 * `resolveHostTabDeeplink` so `main.ts` can route them in-shell via
 * `openHostPath` without touching `shell.openExternal`.
 *
 * Editor deeplinks (260801-sm6g): a FIXED allowlist of editor URL schemes
 * (`vscode:`, `cursor:`, `windsurf:`) also routes to `shell.openExternal` —
 * the SPA's "Open in app" deeplink targets navigate via
 * `window.location.href = "vscode://…"`, which the navigation guard blocks
 * in-window; without the forward the click was silently swallowed. The list
 * is an allowlist, NEVER a scheme pass-through (see `isEditorDeeplink`).
 *
 * Deliberately electron-free (the `hosts.ts` pattern) so the decision is
 * unit-testable under plain `node --test` — `main.ts` imports electron at
 * module top and cannot be loaded by the test runner.
 */

const SERVER_NAME_PATTERN = /^[A-Za-z0-9_-]{1,64}$/;
const WINDOW_ID_PATTERN = /^@[0-9]+$/;
const PANE_ID_PATTERN = /^%[0-9]+$/;
const SURFACE_KINDS = ["tty", "web", "code", "gui"] as const;
const MAX_WEB_TABS = 16;
const WHITESPACE_OR_CONTROL = /[\s\x00-\x1f\x7f]/;

export interface ParsedCanonicalTabUrl {
  origin: string;
  server: string;
  windowId: string;
  path: string;
}

function parseTabFragment(frag: string): string | null {
  if (frag === "") return null;
  if (frag.startsWith("%")) {
    return PANE_ID_PATTERN.test(frag) ? frag : null;
  }
  const segs = frag.split("/");
  if (segs.length === 1) {
    return (SURFACE_KINDS as readonly string[]).includes(segs[0]) ? segs[0] : null;
  }
  if (segs.length === 2) {
    if (segs[0] !== "web") return null;
    if (!/^[0-9]+$/.test(segs[1])) return null;
    const n = Number(segs[1]);
    if (n < 1 || n > MAX_WEB_TABS) return null;
    return `web/${n}`;
  }
  return null;
}

/**
 * Parse a canonical tab URL (`<origin>/{server}/{window}[#%N | #<surface> | #web/<n>]`)
 * strictly, mirroring Go `internal/tabaddr.ParseRef`'s URL arm.
 */
export function parseCanonicalTabUrl(rawUrl: string): ParsedCanonicalTabUrl | null {
  if (rawUrl === "" || WHITESPACE_OR_CONTROL.test(rawUrl)) return null;
  const lower = rawUrl.toLowerCase();
  if (!lower.startsWith("http://") && !lower.startsWith("https://")) return null;

  let baseRaw = rawUrl;
  let fragment = "";
  const hash = rawUrl.indexOf("#");
  if (hash >= 0) {
    baseRaw = rawUrl.slice(0, hash);
    const parsedFrag = parseTabFragment(rawUrl.slice(hash + 1));
    if (!parsedFrag) return null;
    fragment = parsedFrag;
  }
  if (baseRaw.includes("?")) return null;

  const norm = normalizeStrictOrigin(baseRaw);
  if (!norm.ok) return null;

  let url: URL;
  try {
    url = new URL(baseRaw);
  } catch {
    return null;
  }
  if (!url.pathname.startsWith("/")) return null;
  const segs = url.pathname.slice(1).split("/");
  if (segs.length !== 2 || segs[0] === "" || segs[1] === "") return null;

  let server: string;
  let winRaw: string;
  try {
    server = decodeURIComponent(segs[0]);
    winRaw = decodeURIComponent(segs[1]);
  } catch {
    return null;
  }
  if (!SERVER_NAME_PATTERN.test(server)) return null;

  const windowId = winRaw.startsWith("@") ? winRaw : `@${winRaw}`;
  if (!WINDOW_ID_PATTERN.test(windowId)) return null;

  const basePath = `/${server}/${windowId.slice(1)}`;
  return {
    origin: norm.origin,
    server,
    windowId,
    path: fragment !== "" ? `${basePath}#${fragment}` : basePath,
  };
}

/**
 * Validate `hosts:open-path` IPC path arguments: non-empty relative path
 * starting with `/`, never protocol-relative (`//`), free of whitespace,
 * control characters, backslashes, or `..` traversal segments.
 */
export function validateOpenPath(rawPath: unknown): string | null {
  if (typeof rawPath !== "string") return null;
  if (rawPath === "" || !rawPath.startsWith("/") || rawPath.startsWith("//")) return null;
  if (WHITESPACE_OR_CONTROL.test(rawPath) || rawPath.includes("\\")) return null;

  const rawPathname = rawPath.split(/[?#]/)[0];
  if (rawPathname.split("/").some((seg) => seg === "..")) return null;

  try {
    const parsed = new URL(rawPath, "http://hexokit.local");
    if (parsed.origin !== "http://hexokit.local") return null;
  } catch {
    return null;
  }
  return rawPath;
}

/**
 * Match a canonical tab URL against registered hosts by normalized `url` or
 * `canonicalUrl` (active host wins on tie). Returns `null` for non-tab URLs
 * or unregistered origins.
 */
export function resolveHostTabDeeplink(
  url: string,
  list: HostList,
): { hostId: string; path: string } | null {
  const parsed = parseCanonicalTabUrl(url);
  if (!parsed) return null;
  const host = findHostByIdentity(list, parsed.origin);
  if (!host) return null;
  return { hostId: host.id, path: parsed.path };
}

/**
 * True for http/https URLs only. Everything else (file:, smb:, about:blank,
 * garbage) must never reach `shell.openExternal` — passing arbitrary schemes
 * to openExternal is a known injection vector.
 */
export function isHttpUrl(url: string): boolean {
  return url.startsWith("http://") || url.startsWith("https://");
}

/**
 * Editor deeplink schemes the shell forwards to `shell.openExternal`
 * (260801-sm6g). HAND-MAINTAINED MIRROR of `DEEPLINK_APPS` in
 * `app/frontend/src/lib/open-in-app.ts` — the SPA composes exactly these
 * `<scheme>://vscode-remote/ssh-remote+…` URLs (lowercase scheme constants);
 * adding an editor there requires adding its scheme here (and a shell
 * release). MUST stay a fixed allowlist — handing arbitrary schemes to
 * `openExternal` is a known injection vector (Constitution I), so this is
 * never widened to a scheme pass-through.
 */
const EDITOR_DEEPLINK_SCHEMES = ["vscode://", "cursor://", "windsurf://"] as const;

/** True only for allowlisted editor-deeplink URLs (`vscode://…` etc.). */
export function isEditorDeeplink(url: string): boolean {
  return EDITOR_DEEPLINK_SCHEMES.some((scheme) => url.startsWith(scheme));
}

/** Decide a new-window intent: http(s) and allowlisted editor deeplinks open
 *  externally, anything else is dropped. */
export function windowOpenAction(url: string): "open-external" | "deny" {
  return isHttpUrl(url) || isEditorDeeplink(url) ? "open-external" : "deny";
}

/** Guest (web tile) navigation policy: guests browse anywhere http(s) in
 *  place; every other scheme is dropped — NOT forwarded to openExternal.
 *  Editor deeplinks and mailto: from a guest page are dropped too: the
 *  host-page forward exists for the SPA's own "Open in app" targets, and a
 *  guest is an arbitrary web page. */
export function guestNavigationAction(url: string): "allow" | "deny" {
  return isHttpUrl(url) ? "allow" : "deny";
}
