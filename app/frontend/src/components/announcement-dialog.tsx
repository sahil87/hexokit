import { useEffect, useRef } from "react";
import { useNavigate } from "@tanstack/react-router";
import { Dialog } from "@/components/dialog";
import { AnnouncementVersionChip } from "@/components/announcement-preview";
import { noticeLinkKind, type AnnouncementItem } from "@/lib/announcements";
import { WHATS_NEW_BASE, whatsNewPostURL } from "@/lib/whats-new";

export function announcementThemeHash(root: HTMLElement = document.documentElement): string {
  const tokens = getComputedStyle(root);
  const params = new URLSearchParams({ mode: root.dataset.theme === "light" ? "light" : "dark" });
  for (const [name, token] of [
    ["bg", "--color-bg-primary"],
    ["fg", "--color-text-primary"],
    ["muted", "--color-text-secondary"],
    ["line", "--color-border"],
    ["accent", "--color-accent-green"],
  ]) {
    const value = tokens.getPropertyValue(token).trim();
    if (/^#[a-f\d]{6}$/i.test(value)) params.set(name, value.slice(1).toLowerCase());
  }
  return `#${params}`;
}

type BannerKey = "Escape" | "ArrowLeft" | "ArrowRight";

export function announcementFrameKey(
  event: Pick<MessageEvent, "source" | "data">,
  frame: Window | null,
): BannerKey | null {
  if (!frame || event.source !== frame) return null;
  const data: unknown = event.data;
  if (!data || typeof data !== "object" || Object.keys(data).length !== 3 ||
    !("source" in data) || data.source !== "hexokit-whats-new" ||
    !("type" in data) || data.type !== "key" || !("key" in data)) return null;
  return data.key === "Escape" || data.key === "ArrowLeft" || data.key === "ArrowRight" ? data.key : null;
}

type Props = {
  item: AnnouncementItem | undefined;
  position: number;
  count: number;
  status: "loading" | "waiting-for-version" | "ready" | "error";
  themeHash: string;
  onClose: () => void;
  onOlder: () => void;
  onNewer: () => void;
};

const LINK = "inline-flex min-h-8 items-center rounded border border-border px-3 text-xs hover:border-accent-green";
const PAGER_BUTTON = "h-8 min-w-8 rounded border border-border text-lg leading-none enabled:hover:border-accent-green disabled:opacity-35";

export function AnnouncementDialog({
  item, position, count, status, themeHash, onClose, onOlder, onNewer,
}: Props) {
  const frame = useRef<HTMLIFrameElement>(null);
  const navigate = useNavigate();
  const notice = item?.type === "notice" ? item.notice : undefined;
  const post = item?.type === "post" ? item.post : undefined;

  useEffect(() => {
    function handleMessage(event: MessageEvent) {
      const element = frame.current;
      if (!element) return;
      const key = announcementFrameKey(event, element.contentWindow);
      if (key === "Escape") onClose();
      if (key === "ArrowLeft") onOlder();
      if (key === "ArrowRight") onNewer();
    }
    window.addEventListener("message", handleMessage);
    return () => window.removeEventListener("message", handleMessage);
  }, [onClose, onOlder, onNewer]);

  function followSearch(href: string) {
    const params = Object.fromEntries(new URLSearchParams(href));
    onClose();
    void navigate({
      to: ".",
      unsafeRelative: "path",
      search: (previous: Record<string, unknown>) => ({ ...previous, ...params }),
      hash: true,
      resetScroll: false,
      hashScrollIntoView: false,
    });
  }

  return (
    <Dialog
      title="What's new"
      size="wide-sheet"
      onClose={onClose}
      headerEnd={<>
        {item && <AnnouncementVersionChip item={item} />}
        <button
          type="button"
          aria-label="Close announcement"
          className="ml-auto h-8 w-8 rounded text-lg text-text-secondary hover:bg-bg-tertiary hover:text-text-primary"
          onClick={onClose}
        >×</button>
      </>}
      onKeyDown={(event) => {
        if (event.defaultPrevented || event.altKey || event.ctrlKey || event.metaKey || event.shiftKey) return;
        if (event.key === "ArrowLeft" || event.key === "ArrowRight") {
          event.preventDefault();
          if (event.key === "ArrowLeft") onOlder();
          else onNewer();
        }
      }}
    >
      {status === "loading" && <p className="px-1 py-3 text-xs" role="status">Loading what's new…</p>}
      {status === "waiting-for-version" && <p className="px-1 py-3 text-xs" role="status">Waiting for the host version…</p>}
      {status === "error" && (
        <p className="px-1 pb-3 text-xs" role="status">
          Could not load what's new{" · "}
          <a className="text-accent-green-ink underline" href={WHATS_NEW_BASE} target="_blank" rel="noopener noreferrer">Open archive</a>
        </p>
      )}
      {status === "ready" && !item && <p className="px-1 py-3 text-xs">No announcements yet.</p>}
      {post && (
        <iframe
          key={post.id}
          ref={frame}
          src={whatsNewPostURL(post.id) + themeHash}
          title={post.title}
          tabIndex={0}
          sandbox="allow-scripts allow-popups allow-popups-to-escape-sandbox"
          referrerPolicy="no-referrer"
          className="block h-[max(360px,calc(100dvh-7rem))] min-h-[360px] w-full rounded border border-border bg-bg-primary sm:h-[420px]"
        />
      )}
      {notice && (
        <article className="rounded border border-border border-t-2 border-t-accent-yellow bg-bg-secondary p-4 text-sm">
          <h3 className="mb-2 text-base font-semibold">{notice.title}</h3>
          <p className="whitespace-pre-wrap text-text-secondary">{notice.body}</p>
          {notice.links.length > 0 && (
            <div className="mt-4 flex flex-wrap gap-2">
              {notice.links.map(({ label, href }) => noticeLinkKind(href) === "external" ? (
                <a key={href} className={LINK} href={href} target="_blank" rel="noopener noreferrer">{label}</a>
              ) : noticeLinkKind(href) === "search" && (
                <button key={href} type="button" className={LINK} onClick={() => followSearch(href)}>{label}</button>
              ))}
            </div>
          )}
        </article>
      )}
      {count > 0 && (
        <footer className="mt-2 flex items-center justify-between gap-2 text-text-secondary">
          <button type="button" aria-label="Older announcement" className={PAGER_BUTTON} disabled={position <= 1} onClick={onOlder}>‹</button>
          <div className="flex min-w-0 items-center gap-2">
            <div aria-hidden="true" className="flex max-w-[30vw] items-center gap-1 overflow-hidden">
              {Array.from({ length: count }, (_, i) => (
                <span key={i} className={`h-1.5 w-1.5 shrink-0 rounded-full ${i + 1 === position ? "bg-accent-green" : "bg-border"}`} />
              ))}
            </div>
            <span aria-live="polite" className="shrink-0 tabular-nums">{position} of {count}</span>
          </div>
          <button type="button" aria-label="Newer announcement" className={PAGER_BUTTON} disabled={position >= count} onClick={onNewer}>›</button>
        </footer>
      )}
    </Dialog>
  );
}
