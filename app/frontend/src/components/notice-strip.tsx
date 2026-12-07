import { useEffect, useRef, useState } from "react";
import { useNavigate } from "@tanstack/react-router";
import { markAnnouncement } from "@/api/client";
import { useToast } from "@/components/toast";
import { TELEMETRY_NOTICE_ID, noticeLinkKind, searchLinkParams, type AnnouncementNotice } from "@/lib/announcements";
import { commitTelemetryPreference } from "@/lib/palette/telemetry";

type Props = {
  notice: AnnouncementNotice;
  expanded: boolean;
  onToggleDetails: () => void;
  onDismiss: () => void;
};

const BUTTON =
  "shrink-0 rounded border border-border px-2 text-xs hover:border-accent-green hover:text-accent-green-ink disabled:opacity-50 coarse:min-h-9 coarse:min-w-9";
const LINK = "inline-flex min-h-7 items-center rounded border border-border px-3 text-xs hover:border-accent-green";

/**
 * The inline strip that carries compiled notices (a must-see disclosure such
 * as the telemetry notice). It sits in the app-layout flow under the top bar,
 * never as an overlay, so it works on mobile and beside a native web guest.
 */
export function NoticeStrip({ notice, expanded, onToggleDetails, onDismiss }: Props) {
  const { addToast } = useToast();
  const navigate = useNavigate();
  const shownRef = useRef<string | null>(null);
  const [turningOff, setTurningOff] = useState(false);

  // `shown` starts the daemon's notice grace period and arms the welcome post
  // on a fresh install. Once per page load, not once per render or remount.
  useEffect(() => {
    if (shownRef.current === notice.id) return;
    shownRef.current = notice.id;
    void markAnnouncement(notice.id, "shown").catch((err: unknown) => {
      addToast(err instanceof Error ? err.message : "Could not save announcement", "error");
    });
  }, [addToast, notice.id]);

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

  function followSearch(href: string) {
    const params = searchLinkParams(href);
    onDismiss();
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
    <aside
      aria-label="Notice"
      data-notice-strip=""
      className="flex shrink-0 flex-col gap-2 border-b border-l-2 border-border border-l-signal-yellow bg-bg-card px-2 py-1.5 text-xs"
    >
      <div className="flex min-w-0 flex-wrap items-center gap-2">
        <span className="min-w-0 flex-1 break-words font-medium sm:truncate" title={notice.title}>{notice.title}</span>
        <div className="flex shrink-0 items-center gap-2">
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
        <div data-notice-strip-body="" className="flex max-h-[40vh] flex-col gap-2 overflow-y-auto">
          {notice.body.split("\n\n").map((paragraph, i) => (
            <p key={i} className="break-words text-text-secondary">{paragraph}</p>
          ))}
          {notice.links.length > 0 && (
            <div className="flex flex-wrap gap-2">
              {notice.links.map(({ label, href }) => noticeLinkKind(href) === "external" ? (
                <a key={href} className={LINK} href={href} target="_blank" rel="noopener noreferrer">{label}</a>
              ) : noticeLinkKind(href) === "search" && (
                <button key={href} type="button" className={LINK} onClick={() => followSearch(href)}>{label}</button>
              ))}
            </div>
          )}
        </div>
      )}
    </aside>
  );
}
