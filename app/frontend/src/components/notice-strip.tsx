import { useEffect, useRef, useState } from "react";
import { useToast } from "@/components/toast";
import { TELEMETRY_NOTICE_ID, noticeLinkKind, type AnnouncementNotice } from "@/lib/announcements";
import { commitTelemetryPreference } from "@/lib/palette/telemetry";

type Props = {
  notice: AnnouncementNotice;
  expanded: boolean;
  onToggleDetails: () => void;
  onDismiss: () => void;
  /** Reports the notice as displayed; the provider dedupes per page load. */
  onShown: (id: string) => void;
  /** Hands a `?` link to the provider, which dismisses and merges its params. */
  onFollowLink: (href: string) => void;
};

const BUTTON =
  "shrink-0 rounded border border-border px-2 text-xs hover:border-accent-green hover:text-accent-green-ink disabled:opacity-50 coarse:min-h-9 coarse:min-w-9";
const LINK = "inline-flex min-h-7 items-center rounded border border-border px-3 text-xs hover:border-accent-green";

/**
 * The inline strip that carries compiled notices (a must-see disclosure such
 * as the telemetry notice). It sits in the app-layout flow under the top bar,
 * never as an overlay, so it works on mobile and beside a native web guest.
 */
export function NoticeStrip({ notice, expanded, onToggleDetails, onDismiss, onShown, onFollowLink }: Props) {
  const { addToast } = useToast();
  const [turningOff, setTurningOff] = useState(false);

  useEffect(() => {
    onShown(notice.id);
  }, [notice.id, onShown]);

  async function turnOff() {
    setTurningOff(true);
    try {
      await commitTelemetryPreference(false);
      onDismiss();
    } catch (err: unknown) {
      addToast(err instanceof Error ? err.message : "Failed to change telemetry", "error");
    } finally {
      setTurningOff(false);
    }
  }

  return (
    <aside
      aria-label="Notice"
      data-notice-strip=""
      className="flex shrink-0 flex-col gap-2 border-b border-l-2 border-border border-l-signal-yellow bg-bg-card px-2 py-1.5 text-xs"
    >
      <div className="flex min-w-0 flex-col gap-2 sm:flex-row sm:items-center">
        <span data-notice-strip-title="" className="min-w-0 break-words font-medium sm:flex-1 sm:truncate" title={notice.title}>{notice.title}</span>
        <div className="flex flex-wrap items-center gap-2 sm:shrink-0">
          <button type="button" aria-expanded={expanded} className={BUTTON} onClick={onToggleDetails}>
            Details <span aria-hidden="true">{expanded ? "▴" : "▾"}</span>
          </button>
          {notice.id === TELEMETRY_NOTICE_ID && (
            <button type="button" className={BUTTON} disabled={turningOff} onClick={() => void turnOff()}>
              Turn off for HexoKit
            </button>
          )}
          <button type="button" className={BUTTON} onClick={onDismiss}>Got it</button>
        </div>
      </div>
      {expanded && (
        <div data-notice-strip-body="" className="flex max-h-[40vh] min-h-0 flex-col gap-2 overflow-y-auto">
          {notice.body.split("\n\n").map((paragraph, i) => (
            <p key={i} className="break-words text-text-secondary">{paragraph}</p>
          ))}
          {notice.links.length > 0 && (
            <div className="flex flex-wrap gap-2">
              {notice.links.map(({ label, href }) => noticeLinkKind(href) === "external" ? (
                <a key={href} className={LINK} href={href} target="_blank" rel="noopener noreferrer">{label}</a>
              ) : noticeLinkKind(href) === "search" && (
                <button key={href} type="button" className={LINK} onClick={() => onFollowLink(href)}>{label}</button>
              ))}
            </div>
          )}
        </div>
      )}
    </aside>
  );
}
