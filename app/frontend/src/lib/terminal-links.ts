/**
 * Pure terminal-link helpers: URL classification, Option-A adaptive hover-card
 * visibility, platform modifier detection, container-clamped popover geometry,
 * and the cancelable `rk:terminal-link` dispatch event.
 *
 * Pure data + one DOM-event seam (no React import), matching `lib/help-topics.ts`.
 */

import { normalizeTabOrigin, parseTabRef } from "@/lib/tab-ref";

/** Pointer travel beyond this threshold cancels a link press (drag-cancel). */
export const TERMINAL_LINK_DRAG_THRESHOLD_PX = 5;

/** Desktop hover open delay outside a warm window (matches Tip's crisp feel). */
export const TERMINAL_LINK_HOVER_OPEN_DELAY_MS = 250;

/** Warm window after closing a card during which hovering another link opens instantly. */
export const TERMINAL_LINK_HOVER_WARM_MS = 500;

/** Leave grace bridging pointer travel from link cells up into the hover card. */
export const TERMINAL_LINK_HOVER_CLOSE_GRACE_MS = 150;

/** Delay before retargeting an already-open card to a different link so
 *  crossing an adjacent link row en route to the card does not hijack it. */
export const TERMINAL_LINK_HOVER_RETARGET_DELAY_MS = 150;

/** Visual gap between the hovered link row and the floating card (spanned by
 *  the card wrapper's invisible hit-bridge so straight-up travel never drops
 *  back onto xterm on the adjacent row). */
export const TERMINAL_LINK_CARD_GAP_PX = 2;

/** Minimum inset from every edge of the terminal container. */
export const TERMINAL_LINK_CARD_PAD_PX = 8;

/** Target horizontal margin keeping the hovered pointer inside the card when
 *  shifting horizontally along a wide or wrapped link. */
export const TERMINAL_LINK_CARD_CURSOR_INSET_PX = 24;

/** Window CustomEvent name carrying a `TerminalLinkOpenDetail`. Cancelable: a
 *  mounted listener that takes ownership calls `preventDefault()` synchronously;
 *  otherwise `dispatchTerminalLink` falls back to `window.open`. */
export const TERMINAL_LINK_EVENT = "rk:terminal-link";

export type TerminalLinkKind = "osc8" | "bare" | "file";
export type TerminalLinkOpenMode = "internal" | "external";
export type TerminalLinkPlatform = "mac" | "other";

export interface TerminalLinkFileRef {
  path: string;
  line?: number;
  col?: number;
}

export interface TerminalLinkBufferRange {
  start: { x: number; y: number };
  end: { x: number; y: number };
}

export interface HoveredTerminalLink {
  uri: string;
  text: string;
  kind: TerminalLinkKind;
  /** File metadata when `kind === "file"`. */
  fileRef?: TerminalLinkFileRef;
  /** True when the link spans more than one buffer row. */
  wrapped: boolean;
  /** 1-based buffer coordinates reported by xterm. */
  range: TerminalLinkBufferRange;
  /** Anchor box in container-local CSS px (relative to the terminal wrapper). */
  anchor: TerminalLinkRect;
  /** Container-local CSS X of the pointer when the link was hovered. */
  pointerX?: number;
}

export type TerminalLinkCardPlacement = "above" | "below";

export interface TerminalLinkCardPosition {
  left: number;
  top: number;
  placement: TerminalLinkCardPlacement;
}

export interface TerminalLinkRect {
  left: number;
  top: number;
  width: number;
  height: number;
}

export interface TerminalLinkHost {
  id: string;
  name: string;
  url: string;
  canonicalUrl?: string;
}

export type TerminalLinkClassification =
  | {
      kind: "tab";
      scope: "self" | "remote";
      server: string;
      windowId: string;
      paneId?: string;
      surface?: string;
      index?: number;
      hostId?: string;
      chip: string;
    }
  | {
      kind: "proxy";
      port: string;
      chip: string;
    }
  | {
      kind: "external";
      chip: string;
    }
  | {
      kind: "file";
      path: string;
      line?: number;
      col?: number;
      chip: string;
    };

export type TerminalLinkOpenDetail =
  | {
      kind?: "url";
      uri: string;
      mode: TerminalLinkOpenMode;
      server: string;
      windowId: string;
    }
  | {
      kind: "file";
      uri: string;
      path: string;
      line?: number;
      col?: number;
      server: string;
      windowId: string;
    };

const LOOPBACK_HOSTS = new Set(["localhost", "127.0.0.1", "0.0.0.0", "::1", "[::1]"]);

function hostMatchesOrigin(host: TerminalLinkHost, origin: string): boolean {
  const hostUrl = normalizeTabOrigin(host.url);
  if (hostUrl && hostUrl === origin) return true;
  if (host.canonicalUrl) {
    const hostCanon = normalizeTabOrigin(host.canonicalUrl);
    if (hostCanon && hostCanon === origin) return true;
  }
  return false;
}

export function formatFileLinkChip(fileRef?: TerminalLinkFileRef): string {
  if (!fileRef?.line) return "file";
  return fileRef.col !== undefined ? `file :${fileRef.line}:${fileRef.col}` : `file :${fileRef.line}`;
}

/**
 * Classify a terminal link URI (or file link) into a file link, a canonical
 * HexoKit tab URL (matching `selfOrigins` or a registered `remoteHosts` entry),
 * a loopback proxy URL (`localhost:PORT`, `127.0.0.1:PORT`, `0.0.0.0:PORT`,
 * `[::1]:PORT`), or an ordinary external URL.
 */
export function classifyTerminalLink(
  uri: string,
  selfOrigins: ReadonlyArray<string | null | undefined>,
  remoteHosts: ReadonlyArray<TerminalLinkHost> = [],
  link?: Pick<HoveredTerminalLink, "kind" | "fileRef">,
): TerminalLinkClassification {
  if (link?.kind === "file" || link?.fileRef) {
    const ref = link.fileRef;
    return {
      kind: "file",
      path: ref?.path ?? uri,
      line: ref?.line,
      col: ref?.col,
      chip: formatFileLinkChip(ref),
    };
  }

  const ref = parseTabRef(uri);
  if (ref && ref.kind === "url" && ref.windowId) {
    const selfSet = new Set<string>();
    for (const raw of selfOrigins) {
      if (!raw) continue;
      const norm = normalizeTabOrigin(raw);
      if (norm) selfSet.add(norm);
    }
    if (selfSet.has(ref.origin)) {
      return {
        kind: "tab",
        scope: "self",
        server: ref.server,
        windowId: ref.windowId,
        paneId: ref.paneId || undefined,
        surface: ref.surface || undefined,
        index: ref.index || undefined,
        chip: `${ref.server} / ${ref.windowId}`,
      };
    }
    const matched = remoteHosts.find((h) => hostMatchesOrigin(h, ref.origin));
    if (matched) {
      return {
        kind: "tab",
        scope: "remote",
        server: ref.server,
        windowId: ref.windowId,
        paneId: ref.paneId || undefined,
        surface: ref.surface || undefined,
        index: ref.index || undefined,
        hostId: matched.id,
        chip: `${matched.name} › ${ref.server} / ${ref.windowId}`,
      };
    }
  }

  try {
    const parsed = new URL(uri);
    const hostname = parsed.hostname.toLowerCase();
    if (
      (parsed.protocol === "http:" || parsed.protocol === "https:") &&
      LOOPBACK_HOSTS.has(hostname)
    ) {
      const port = parsed.port || (parsed.protocol === "https:" ? "443" : "80");
      return {
        kind: "proxy",
        port,
        chip: `:${port} proxy`,
      };
    }
  } catch {
    // Non-URL string falls through to external classification.
  }

  return { kind: "external", chip: "external" };
}

/**
 * Option A (Adaptive) hover-card rule: show the destination URI header row for
 * OSC 8 masked links, wrapped multi-line URLs, and canonical HexoKit tab URLs;
 * omit it for single-line bare URLs already legible directly underneath.
 */
export function shouldShowLinkCardUriHeader(
  link: Pick<HoveredTerminalLink, "kind" | "wrapped">,
  classification: TerminalLinkClassification,
): boolean {
  return link.kind === "osc8" || link.wrapped || classification.kind === "tab";
}

/**
 * Platform external-link modifier: `Cmd+Click` on macOS, `Ctrl+Click` on
 * Linux/Windows. Rejects combined Cmd+Ctrl presses to avoid ambiguity.
 */
export function isExternalLinkClick(
  event: Pick<MouseEvent, "metaKey" | "ctrlKey">,
  platform: TerminalLinkPlatform,
): boolean {
  return platform === "mac"
    ? event.metaKey && !event.ctrlKey
    : event.ctrlKey && !event.metaKey;
}

/** Platform keycap glyph for the hover card's external-open button. */
export function externalLinkModifierLabel(platform: TerminalLinkPlatform): string {
  return platform === "mac" ? "⌘" : "Ctrl";
}

/** True when two hovered-link snapshots identify the same URI at the same buffer range. */
export function isSameTerminalLink(
  a: Pick<HoveredTerminalLink, "uri" | "range"> | null | undefined,
  b: Pick<HoveredTerminalLink, "uri" | "range"> | null | undefined,
): boolean {
  if (!a || !b) return false;
  return (
    a.uri === b.uri &&
    a.range.start.x === b.range.start.x &&
    a.range.start.y === b.range.start.y &&
    a.range.end.x === b.range.end.x &&
    a.range.end.y === b.range.end.y
  );
}

/**
 * Compute container-local `(left, top, placement)` for the hover card strictly
 * clamped inside `containerSize` so it never overflows into a sibling tile
 * (crucial for Desktop Shell native `WebContentsView` web tiles). Anchors at
 * `anchor.left` by default and shifts horizontally when `pointerX` falls
 * outside the card's span (wide or wrapped links) so moving straight toward
 * the card lands on its hit-bridge. Prefers `gapPx` above the link row and
 * flips `gapPx` below when top clearance is insufficient.
 */
export function clampLinkCardPosition(
  anchor: TerminalLinkRect,
  card: { width: number; height: number },
  container: { width: number; height: number },
  gapPx = TERMINAL_LINK_CARD_GAP_PX,
  padPx = TERMINAL_LINK_CARD_PAD_PX,
  pointerX?: number,
): TerminalLinkCardPosition {
  let desiredLeft = anchor.left;
  if (pointerX !== undefined && Number.isFinite(pointerX)) {
    const inset = Math.min(TERMINAL_LINK_CARD_CURSOR_INSET_PX, card.width / 2);
    if (pointerX > desiredLeft + card.width - inset) {
      desiredLeft = pointerX - card.width + inset;
    } else if (pointerX < desiredLeft) {
      desiredLeft = pointerX - inset;
    }
  }
  const maxLeft = Math.max(padPx, container.width - card.width - padPx);
  const left = Math.max(padPx, Math.min(desiredLeft, maxLeft));

  const aboveTop = anchor.top - card.height - gapPx;
  const belowTop = anchor.top + anchor.height + gapPx;
  const maxTop = Math.max(padPx, container.height - card.height - padPx);

  const placement: TerminalLinkCardPlacement = aboveTop >= padPx ? "above" : "below";
  const rawTop = placement === "above" ? aboveTop : belowTop;
  const top = Math.max(padPx, Math.min(rawTop, maxTop));

  return { left, top, placement };
}

/** Type guard for `TERMINAL_LINK_EVENT` details. */
export function isTerminalLinkOpenDetail(detail: unknown): detail is TerminalLinkOpenDetail {
  if (typeof detail !== "object" || detail === null) return false;
  const kind = "kind" in detail ? detail.kind : undefined;
  const uri = "uri" in detail ? detail.uri : undefined;
  const server = "server" in detail ? detail.server : undefined;
  const windowId = "windowId" in detail ? detail.windowId : undefined;
  if (typeof uri !== "string" || typeof server !== "string" || typeof windowId !== "string") {
    return false;
  }
  if (kind === "file") {
    const path = "path" in detail ? detail.path : undefined;
    const line = "line" in detail ? detail.line : undefined;
    const col = "col" in detail ? detail.col : undefined;
    return (
      typeof path === "string" &&
      path.length > 0 &&
      (line === undefined || (typeof line === "number" && Number.isFinite(line) && line >= 1)) &&
      (col === undefined || (typeof col === "number" && Number.isFinite(col) && col >= 1))
    );
  }
  if (kind !== undefined && kind !== "url") {
    return false;
  }
  const mode = "mode" in detail ? detail.mode : undefined;
  return mode === "internal" || mode === "external";
}

/**
 * Dispatch a terminal link open to the mounted shell listener. When no listener
 * cancels the event (isolated mounts, tests), URL links fall back to
 * `window.open` with `noopener,noreferrer`, while file links no-op safely.
 */
export function dispatchTerminalLink(detail: TerminalLinkOpenDetail): void {
  // Dispatch on `document` with `bubbles: true` rather than `window` directly
  // so `window` acts as an ancestor (capture runs strictly before bubble in
  // Chromium regardless of listener registration order, whereas AT_TARGET on
  // `window` fires listeners in registration order).
  const handled = !document.dispatchEvent(
    new CustomEvent<TerminalLinkOpenDetail>(TERMINAL_LINK_EVENT, {
      detail,
      bubbles: true,
      cancelable: true,
    }),
  );
  if (handled || detail.kind === "file") return;
  window.open(detail.uri, "_blank", "noopener,noreferrer");
}

/** Extract a concise display hostname for notices and toasts. */
export function terminalLinkHostLabel(uri: string): string {
  try {
    const parsed = new URL(uri);
    return parsed.host || uri;
  } catch {
    return uri;
  }
}
