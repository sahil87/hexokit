import { useEffect, useLayoutEffect, useRef, useState } from "react";
import { OpenExternalGlyph } from "@/components/top-bar-icons";
import { copyToClipboard } from "@/lib/clipboard";
import {
  TERMINAL_LINK_CARD_GAP_PX,
  TERMINAL_LINK_CARD_PAD_PX,
  clampLinkCardPosition,
  externalLinkModifierLabel,
  shouldShowLinkCardUriHeader,
  type HoveredTerminalLink,
  type TerminalLinkCardPosition,
  type TerminalLinkClassification,
  type TerminalLinkPlatform,
} from "@/lib/terminal-links";

const COPIED_RESET_MS = 900;

export interface TerminalLinkCardProps {
  link: HoveredTerminalLink;
  classification: TerminalLinkClassification;
  platform: TerminalLinkPlatform;
  containerRef: React.RefObject<HTMLDivElement | null>;
  onOpenInternal: (uri: string) => void;
  onOpenExternal: (uri: string) => void;
  onMouseEnter: () => void;
  onMouseLeave: () => void;
}

function kindChipClass(kind: TerminalLinkClassification["kind"]): string {
  switch (kind) {
    case "tab":
    case "file":
      return "border-accent-green/50 text-accent-green";
    case "proxy":
      return "border-accent-amber/50 text-accent-amber";
    case "external":
      return "border-accent/50 text-accent";
  }
}

/**
 * Desktop Tier-2 adaptive hover card for terminal links (Option A).
 * Mounted inside the terminal wrapper and clamped strictly to its container
 * bounds so it never crosses onto a neighboring Desktop Shell native web tile
 * and never triggers `useOccludes` guest hiding.
 */
export function TerminalLinkCard({
  link,
  classification,
  platform,
  containerRef,
  onOpenInternal,
  onOpenExternal,
  onMouseEnter,
  onMouseLeave,
}: TerminalLinkCardProps) {
  const cardRef = useRef<HTMLDivElement>(null);
  const [pos, setPos] = useState<TerminalLinkCardPosition>(() =>
    clampLinkCardPosition(
      link.anchor,
      { width: 240, height: 34 },
      { width: 640, height: 400 },
      TERMINAL_LINK_CARD_GAP_PX,
      TERMINAL_LINK_CARD_PAD_PX,
      link.pointerX,
    ),
  );
  const [copied, setCopied] = useState(false);
  const copyTimerRef = useRef<ReturnType<typeof setTimeout> | null>(null);

  useEffect(() => {
    setCopied(false);
    return () => {
      if (copyTimerRef.current !== null) {
        clearTimeout(copyTimerRef.current);
        copyTimerRef.current = null;
      }
    };
  }, [link.uri]);

  useLayoutEffect(() => {
    const cardEl = cardRef.current;
    const containerEl = containerRef.current;
    if (!cardEl || !containerEl) return;
    const containerW = containerEl.clientWidth || containerEl.getBoundingClientRect().width;
    const containerH = containerEl.clientHeight || containerEl.getBoundingClientRect().height;
    if (containerW <= 0 || containerH <= 0) return;
    const cardW = cardEl.offsetWidth || cardEl.getBoundingClientRect().width || 240;
    const cardH = cardEl.offsetHeight || cardEl.getBoundingClientRect().height || 34;
    setPos(
      clampLinkCardPosition(
        link.anchor,
        { width: cardW, height: cardH },
        { width: containerW, height: containerH },
        TERMINAL_LINK_CARD_GAP_PX,
        TERMINAL_LINK_CARD_PAD_PX,
        link.pointerX,
      ),
    );
  }, [link, classification.kind, containerRef]);

  const showHeader = shouldShowLinkCardUriHeader(link, classification);
  const isFile = classification.kind === "file";
  const primaryLabel = isFile
    ? "Open in Code"
    : classification.kind === "tab"
      ? "Jump to tab"
      : "Web tile";
  const modKey = externalLinkModifierLabel(platform);

  // Invisible hit-bridge spanning the gap between the link row and the visible
  // card so moving straight toward the card never drops mousemove onto xterm
  // on the adjacent row.
  const wrapperTop =
    pos.placement === "below" ? Math.max(0, pos.top - TERMINAL_LINK_CARD_GAP_PX) : pos.top;
  const topBridgePx = pos.placement === "below" ? pos.top - wrapperTop : 0;
  const bottomBridgePx = pos.placement === "above" ? TERMINAL_LINK_CARD_GAP_PX : 0;

  const stopMouseDown = (e: React.MouseEvent) => {
    e.preventDefault();
    e.stopPropagation();
  };

  const handleCopy = (e: React.MouseEvent) => {
    e.stopPropagation();
    void copyToClipboard(link.uri);
    setCopied(true);
    if (copyTimerRef.current !== null) clearTimeout(copyTimerRef.current);
    copyTimerRef.current = setTimeout(() => {
      copyTimerRef.current = null;
      setCopied(false);
    }, COPIED_RESET_MS);
  };

  return (
    <div
      role="dialog"
      aria-label="Terminal link actions"
      data-testid="terminal-link-card"
      data-placement={pos.placement}
      className="xterm-hover absolute z-30 max-w-[min(390px,calc(100%-16px))]"
      style={{
        left: `${pos.left}px`,
        top: `${wrapperTop}px`,
        paddingTop: topBridgePx > 0 ? `${topBridgePx}px` : undefined,
        paddingBottom: bottomBridgePx > 0 ? `${bottomBridgePx}px` : undefined,
      }}
      onMouseEnter={onMouseEnter}
      onMouseLeave={onMouseLeave}
      onMouseDown={stopMouseDown}
    >
      <div
        ref={cardRef}
        className="overflow-hidden rounded-md border border-border bg-bg-card font-mono text-[11px] text-text-primary shadow-lg"
      >
      {showHeader && (
        <div
          data-testid="terminal-link-card-uri"
          className="flex items-center gap-1.5 border-b border-border/60 bg-bg-inset/50 px-2 py-1 text-[10.5px] text-text-secondary"
        >
          <span
            className={`shrink-0 rounded border px-1 py-px text-[9.5px] leading-tight ${kindChipClass(classification.kind)}`}
          >
            {classification.chip}
          </span>
          <span className="min-w-0 truncate" title={link.uri}>
            {link.uri}
          </span>
        </div>
      )}
      <div className="flex items-stretch divide-x divide-border/60">
        <button
          type="button"
          data-testid="terminal-link-open-internal"
          className="inline-flex items-center gap-1 whitespace-nowrap px-2.5 py-1.5 font-medium text-accent-green transition-colors hover:bg-bg-inset"
          onMouseDown={stopMouseDown}
          onClick={(e) => {
            e.stopPropagation();
            onOpenInternal(link.uri);
          }}
        >
          {primaryLabel}
        </button>
        {!isFile && (
          <button
            type="button"
            data-testid="terminal-link-open-external"
            className="inline-flex items-center gap-1 whitespace-nowrap px-2.5 py-1.5 text-text-primary transition-colors hover:bg-bg-inset hover:text-accent-green"
            onMouseDown={stopMouseDown}
            onClick={(e) => {
              e.stopPropagation();
              onOpenExternal(link.uri);
            }}
          >
            <span>Open</span>
            <OpenExternalGlyph />
            <kbd className="rounded border border-border bg-bg-inset px-1 text-[10px] leading-tight text-text-secondary">
              {modKey}
            </kbd>
          </button>
        )}
        <button
          type="button"
          data-testid="terminal-link-copy"
          className={`inline-flex items-center whitespace-nowrap px-2.5 py-1.5 transition-colors hover:bg-bg-inset ${
            copied ? "text-accent-green" : "text-text-secondary hover:text-text-primary"
          }`}
          onMouseDown={stopMouseDown}
          onClick={handleCopy}
        >
          {copied ? "Copied ✓" : "Copy"}
        </button>
      </div>
      </div>
    </div>
  );
}
