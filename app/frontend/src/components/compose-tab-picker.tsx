import { useEffect, useRef } from "react";
import {
  FloatingFocusManager,
  FloatingPortal,
  autoUpdate,
  flip,
  offset,
  shift,
  size,
  useDismiss,
  useFloating,
  useInteractions,
  useRole,
} from "@floating-ui/react";
import { useOccludes } from "@/hooks/use-occludes";
import { buildCanonicalTabUrl, buildShortTabAddr } from "@/lib/tab-ref";
import type { ProjectSession } from "@/types";

export interface TabMentionTrigger {
  /** Inclusive start offset of `@tab` in the textarea value. */
  start: number;
  /** Exclusive end offset (equals the current caret). */
  end: number;
  /** Trimmed filter query typed after `@tab `. */
  query: string;
}

export interface ComposeTabItem {
  key: string;
  server: string;
  sessionName: string;
  windowId: string;
  windowName: string;
  shortAddr: string;
  canonicalUrl: string;
}

const MAX_TRIGGER_QUERY_LEN = 48;

/**
 * Detect an active `@tab` caret trigger in the Compose Strip textarea.
 * Triggers only when `@tab` begins at index 0 or immediately after whitespace,
 * and is either at the caret (`@tab`) or followed by a single space and an
 * optional single-line filter (`@tab back`). Prevents false positives on
 * emails (`foo@tab`) and ordinary words (`@table`).
 */
export function detectTabMentionTrigger(text: string, caret: number): TabMentionTrigger | null {
  if (caret < 4 || caret > text.length) return null;
  const lineStart = text.lastIndexOf("\n", caret - 1) + 1;
  const prefix = text.slice(lineStart, caret);
  const match = /(?:^|\s)(@tab)(?: ([^\n]*))?$/.exec(prefix);
  if (!match) return null;
  const query = match[2] ?? "";
  if (query.length > MAX_TRIGGER_QUERY_LEN) return null;
  const tokenStartInPrefix = match.index + (match[0].startsWith("@") ? 0 : 1);
  return {
    start: lineStart + tokenStartInPrefix,
    end: caret,
    query: query.trim(),
  };
}

/**
 * Collect unique live tabs across all loaded servers, ordering the current
 * server first so local tabs surface at the top of the picker.
 */
export function collectComposeTabItems(
  sessionsByServer: ReadonlyMap<string, ProjectSession[]>,
  opts: {
    canonicalUrl: string | null;
    windowOrigin: string;
    shortHostName: string;
    currentServer?: string | null;
  },
): ComposeTabItem[] {
  const serverNames = [...sessionsByServer.keys()].sort((a, b) => {
    if (a === opts.currentServer) return -1;
    if (b === opts.currentServer) return 1;
    return a.localeCompare(b);
  });

  const items: ComposeTabItem[] = [];
  const seen = new Set<string>();
  for (const server of serverNames) {
    const sessions = sessionsByServer.get(server) ?? [];
    for (const session of sessions) {
      for (const win of session.windows) {
        if (!win.windowId) continue;
        const key = `${server}:${win.windowId}`;
        if (seen.has(key)) continue;
        seen.add(key);
        const canonicalUrl = buildCanonicalTabUrl({
          canonicalUrl: opts.canonicalUrl,
          windowOrigin: opts.windowOrigin,
          server,
          windowId: win.windowId,
        });
        if (!canonicalUrl) continue;
        const shortAddr = buildShortTabAddr({
          hostName: opts.shortHostName,
          server,
          windowId: win.windowId,
        });
        items.push({
          key,
          server,
          sessionName: session.name,
          windowId: win.windowId,
          windowName: win.name || win.windowId,
          shortAddr,
          canonicalUrl,
        });
      }
    }
  }
  return items;
}

/**
 * Multi-token case-insensitive substring filter over tab name, session,
 * workspace, window ID, short address, and canonical URL.
 */
export function filterComposeTabItems(
  items: readonly ComposeTabItem[],
  query: string,
): ComposeTabItem[] {
  const tokens = query
    .trim()
    .toLowerCase()
    .split(/\s+/)
    .filter(Boolean);
  if (tokens.length === 0) return [...items];
  return items.filter((item) => {
    const haystack = `${item.windowName} ${item.sessionName} ${item.server} ${item.windowId} ${item.shortAddr} ${item.canonicalUrl}`.toLowerCase();
    return tokens.every((tok) => haystack.includes(tok));
  });
}

/**
 * Build the text to insert into the textarea so pasted/inserted tab links have
 * clean spacing around neighboring tokens without doubling existing spaces.
 */
export function padInsertedTabLinks(before: string, after: string, inserted: string): string {
  const needsLeadingSpace = before.length > 0 && !/\s$/.test(before);
  const needsTrailingSpace = after.length === 0 || !/^\s/.test(after);
  return `${needsLeadingSpace ? " " : ""}${inserted}${needsTrailingSpace ? " " : ""}`;
}

export interface ComposeTabPickerProps {
  anchor: HTMLElement | null;
  items: readonly ComposeTabItem[];
  activeIndex: number;
  onActiveIndexChange: (index: number) => void;
  /** When true (toolbar button mode), renders a filter input inside the popover. */
  showFilterInput: boolean;
  filterQuery: string;
  onFilterQueryChange: (query: string) => void;
  onSelect: (item: ComposeTabItem) => void;
  onClose: () => void;
}

/**
 * Anchored popover for inserting a tab's canonical link into the Compose Strip
 * (via the `Insert tab link` toolbar button or typing `@tab` at the caret).
 * Registers with `useOccludes("transient", true)` so Electron native web-tile
 * guests hide cleanly while the picker is open.
 */
export function ComposeTabPicker({
  anchor,
  items,
  activeIndex,
  onActiveIndexChange,
  showFilterInput,
  filterQuery,
  onFilterQueryChange,
  onSelect,
  onClose,
}: ComposeTabPickerProps) {
  useOccludes("transient", true);
  const filterRef = useRef<HTMLInputElement>(null);
  const listRef = useRef<HTMLUListElement>(null);

  const { refs, floatingStyles, context } = useFloating({
    open: true,
    onOpenChange: (open) => {
      if (!open) onClose();
    },
    elements: { reference: anchor },
    placement: "top-start",
    strategy: "fixed",
    middleware: [
      offset(6),
      flip({ fallbackPlacements: ["bottom-start"] }),
      shift({ padding: 8 }),
      size({
        apply({ availableWidth, availableHeight, elements }) {
          elements.floating.style.maxWidth = `${Math.max(availableWidth, 0)}px`;
          elements.floating.style.maxHeight = `${Math.min(320, Math.max(availableHeight, 120))}px`;
        },
      }),
    ],
    whileElementsMounted: autoUpdate,
  });

  const dismiss = useDismiss(context);
  const role = useRole(context, { role: "dialog" });
  const { getFloatingProps } = useInteractions([dismiss, role]);

  useEffect(() => {
    if (showFilterInput) {
      filterRef.current?.focus();
    }
  }, [showFilterInput]);

  useEffect(() => {
    const activeEl = listRef.current?.querySelector<HTMLElement>(
      `[data-tab-picker-idx="${activeIndex}"]`,
    );
    activeEl?.scrollIntoView?.({ block: "nearest" });
  }, [activeIndex]);

  const clampedIndex = items.length > 0 ? Math.min(Math.max(activeIndex, 0), items.length - 1) : -1;

  return (
    <FloatingPortal>
      <FloatingFocusManager
        context={context}
        modal={false}
        initialFocus={showFilterInput ? filterRef : -1}
        returnFocus={false}
        order={["reference", "content"]}
      >
        <div
          ref={refs.setFloating}
          style={floatingStyles}
          {...getFloatingProps()}
          data-testid="compose-tab-picker"
          aria-label="Insert tab link"
          className="z-50 flex w-[min(24rem,calc(100vw-1rem))] flex-col overflow-hidden rounded-md border border-border bg-bg-card rk-popup-elev"
        >
          {showFilterInput && (
            <div className="border-b border-border p-1.5">
              <input
                ref={filterRef}
                type="text"
                value={filterQuery}
                onChange={(e) => onFilterQueryChange(e.target.value)}
                onKeyDown={(e) => {
                  if (e.key === "Escape") {
                    e.preventDefault();
                    e.stopPropagation();
                    onClose();
                  } else if (e.key === "ArrowDown" && items.length > 0) {
                    e.preventDefault();
                    onActiveIndexChange((clampedIndex + 1) % items.length);
                  } else if (e.key === "ArrowUp" && items.length > 0) {
                    e.preventDefault();
                    onActiveIndexChange((clampedIndex - 1 + items.length) % items.length);
                  } else if ((e.key === "Enter" || e.key === "Tab") && clampedIndex >= 0) {
                    e.preventDefault();
                    onSelect(items[clampedIndex]);
                  }
                }}
                placeholder="Filter tabs by name, workspace, or @N…"
                aria-label="Filter tabs"
                data-testid="compose-tab-picker-filter"
                className="w-full rounded border border-border bg-bg-inset px-2 py-1 font-mono text-xs text-text-primary placeholder:text-text-secondary/60 focus:border-accent-green focus:outline-none"
              />
            </div>
          )}
          <ul
            ref={listRef}
            role="listbox"
            aria-label="Tabs"
            className="flex flex-1 flex-col gap-0.5 overflow-y-auto p-1"
          >
            {items.length === 0 ? (
              <li className="px-2 py-2 font-mono text-xs text-text-secondary">
                No matching tabs
              </li>
            ) : (
              items.map((item, idx) => {
                const isSelected = idx === clampedIndex;
                return (
                  <li key={item.key} role="option" aria-selected={isSelected}>
                    <button
                      type="button"
                      data-testid="compose-tab-picker-option"
                      data-tab-picker-idx={idx}
                      onMouseDown={(e) => e.preventDefault()}
                      onMouseEnter={() => onActiveIndexChange(idx)}
                      onClick={() => onSelect(item)}
                      className={`flex w-full items-center justify-between gap-2 rounded px-2 py-1.5 text-left font-mono text-xs transition-colors coarse:min-h-[36px] ${
                        isSelected
                          ? "bg-accent-green/15 text-text-primary"
                          : "text-text-primary hover:bg-bg-inset"
                      }`}
                    >
                      <span className="min-w-0 truncate">
                        <span className="font-medium">{item.windowName}</span>
                        <span className="ml-1.5 text-[10.5px] text-text-secondary">
                          {item.sessionName}
                        </span>
                      </span>
                      <span className="shrink-0 text-[10.5px] text-text-secondary">
                        {item.shortAddr}
                      </span>
                    </button>
                  </li>
                );
              })
            )}
          </ul>
        </div>
      </FloatingFocusManager>
    </FloatingPortal>
  );
}
