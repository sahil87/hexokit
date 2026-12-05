import { useIsMobile } from "@/hooks/use-is-mobile";
import { useNativeGuestPresence } from "@/lib/native-guest-presence";
import { announcementVersion, type AnnouncementItem } from "@/lib/announcements";
import { whatsNewPostURL } from "@/lib/whats-new";

type Placement = "ticker" | "card";
type Props = {
  item: AnnouncementItem;
  placement: Placement;
  onRead: () => void;
  onDismiss: () => void;
};

export function useAnnouncementPreviewPlacement(): Placement {
  const mobile = useIsMobile();
  const nativeGuest = useNativeGuestPresence();
  return mobile || nativeGuest ? "ticker" : "card";
}

export function AnnouncementVersionChip({ item }: { item: AnnouncementItem }) {
  return (
    <span className="shrink-0 rounded border border-current px-1.5 py-0.5 font-mono text-[10px] leading-none text-accent-green-ink">
      {announcementVersion(item)}
    </span>
  );
}

const BUTTON = "shrink-0 rounded border border-border px-2 text-xs hover:border-accent-green hover:text-accent-green-ink";
const DISMISS = "shrink-0 rounded text-base leading-none text-text-secondary hover:bg-bg-tertiary hover:text-text-primary";

export function AnnouncementPreview({ item, placement, onRead, onDismiss }: Props) {
  const notice = item.type === "notice";
  const post = item.type === "post" ? item.post : null;
  const title = item.type === "notice" ? item.notice.title : item.post.title;
  if (placement === "ticker") {
    return (
      <aside
        aria-label="Announcement"
        data-announcement-preview="ticker"
        className={`flex min-w-0 shrink-0 items-center gap-2 border-b border-border bg-bg-secondary px-2 text-xs ${notice ? "border-l-2 border-l-accent-yellow" : ""}`}
      >
        <AnnouncementVersionChip item={item} />
        <span className="min-w-0 flex-1 truncate font-medium" title={title}>{title}</span>
        <button type="button" className={`${BUTTON} min-h-7 coarse:min-h-9 coarse:min-w-9`} onClick={onRead}>Read</button>
        <button type="button" aria-label="Dismiss announcement" className={`${DISMISS} min-h-7 min-w-7 coarse:min-h-9 coarse:min-w-9`} onClick={onDismiss}>×</button>
      </aside>
    );
  }
  return (
    <aside
      aria-label="Announcement"
      data-announcement-preview="card"
      className={`rk-announcement-card absolute right-3 bottom-3 z-10 w-72 max-w-[calc(100%-24px)] rounded-lg border border-border bg-bg-secondary p-2.5 shadow-xl ${notice ? "border-t-2 border-t-accent-yellow" : ""}`}
    >
      <header className="mb-2 flex items-center gap-2 text-xs text-text-secondary">
        <span>What's new</span>
        <AnnouncementVersionChip item={item} />
        <button type="button" aria-label="Dismiss announcement" className={`${DISMISS} ml-auto h-6 w-6`} onClick={onDismiss}>×</button>
      </header>
      {post?.thumb && (
        <img
          className="aspect-video w-full rounded border border-border object-cover"
          src={`${whatsNewPostURL(post.id)}thumb.webp`}
          alt={title}
          loading="lazy"
          referrerPolicy="no-referrer"
        />
      )}
      <h2 className="my-1.5 line-clamp-2 break-words text-sm font-semibold">{title}</h2>
      {post && <p className="mb-2 line-clamp-2 break-words text-xs text-text-secondary">{post.teaser}</p>}
      <button type="button" className={`${BUTTON} h-7 border-accent-green/60 text-accent-green-ink`} onClick={onRead}>Read</button>
    </aside>
  );
}
