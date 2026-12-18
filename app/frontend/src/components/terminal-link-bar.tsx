import { OpenExternalGlyph } from "@/components/top-bar-icons";
import { copyToClipboard } from "@/lib/clipboard";
import type { TerminalLinkClassification } from "@/lib/terminal-links";

export interface TerminalLinkBarProps {
  uri: string;
  classification: TerminalLinkClassification;
  onOpenInternal: (uri: string) => void;
  onOpenExternal: (uri: string) => void;
  onDismiss: () => void;
}

/**
 * Coarse-pointer / mobile docked link action bar (M2).
 * Renders at the bottom of the terminal wrapper directly above the route's
 * BottomBar / ComposeStrip so tapping a link never accidentally hijacks the
 * viewport and exposes Web tile, Open externally, and Copy without a modifier.
 */
export function TerminalLinkBar({
  uri,
  classification,
  onOpenInternal,
  onOpenExternal,
  onDismiss,
}: TerminalLinkBarProps) {
  const isFile = classification.kind === "file";
  const primaryLabel = isFile
    ? "Open in Code"
    : classification.kind === "tab"
      ? "Jump to tab"
      : "Web tile";

  const stopMouseDown = (e: React.MouseEvent) => {
    e.preventDefault();
    e.stopPropagation();
  };

  return (
    <div
      role="region"
      aria-label="Terminal link actions"
      data-testid="terminal-link-bar"
      className="absolute inset-x-0 bottom-0 z-30 border-t border-accent-green/60 bg-bg-card px-2.5 py-2 font-mono text-[11px] text-text-primary shadow-lg"
      onMouseDown={stopMouseDown}
    >
      <div className="mb-1.5 flex items-center gap-2">
        <span
          data-testid="terminal-link-bar-uri"
          className="min-w-0 flex-1 truncate text-[10.5px] text-text-secondary"
          title={uri}
        >
          {uri}
        </span>
        <button
          type="button"
          aria-label="Dismiss link actions"
          data-testid="terminal-link-bar-dismiss"
          className="inline-flex min-h-[28px] min-w-[28px] shrink-0 items-center justify-center rounded text-text-secondary hover:bg-bg-inset hover:text-text-primary"
          onMouseDown={stopMouseDown}
          onClick={(e) => {
            e.stopPropagation();
            onDismiss();
          }}
        >
          ×
        </button>
      </div>
      <div className="flex items-center gap-1.5">
        <button
          type="button"
          data-testid="terminal-link-bar-internal"
          className="inline-flex min-h-[36px] flex-1 items-center justify-center rounded border border-accent-green/60 bg-accent-green/10 px-2 font-medium text-accent-green active:bg-accent-green/20"
          onMouseDown={stopMouseDown}
          onClick={(e) => {
            e.stopPropagation();
            onOpenInternal(uri);
            onDismiss();
          }}
        >
          {primaryLabel}
        </button>
        {!isFile && (
          <button
            type="button"
            data-testid="terminal-link-bar-external"
            className="inline-flex min-h-[36px] flex-1 items-center justify-center gap-1 rounded border border-border bg-bg-inset px-2 text-text-primary active:bg-bg-card"
            onMouseDown={stopMouseDown}
            onClick={(e) => {
              e.stopPropagation();
              onOpenExternal(uri);
              onDismiss();
            }}
          >
            <span>Open</span>
            <OpenExternalGlyph />
          </button>
        )}
        <button
          type="button"
          data-testid="terminal-link-bar-copy"
          className="inline-flex min-h-[36px] flex-1 items-center justify-center rounded border border-border bg-bg-inset px-2 text-text-secondary active:bg-bg-card active:text-text-primary"
          onMouseDown={stopMouseDown}
          onClick={(e) => {
            e.stopPropagation();
            void copyToClipboard(uri);
            onDismiss();
          }}
        >
          Copy
        </button>
      </div>
    </div>
  );
}
