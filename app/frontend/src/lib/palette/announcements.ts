import type { PaletteAction } from "@/components/command-palette";

export function buildAnnouncementActions(
  open: () => void,
  dismiss?: () => void,
  older?: () => void,
  newer?: () => void,
): PaletteAction[] {
  const actions: PaletteAction[] = [{ id: "whats-new", label: "Help: What's new", onSelect: open }];
  if (dismiss) actions.push({ id: "announcement-dismiss", label: "Announcements: Dismiss", onSelect: dismiss });
  if (older) actions.push({ id: "announcement-older", label: "Announcements: Older post", onSelect: older });
  if (newer) actions.push({ id: "announcement-newer", label: "Announcements: Newer post", onSelect: newer });
  return actions;
}

/** Palette parity for the notice strip's Details, settings link, and Got it controls. */
export function buildNoticeActions(
  hasNotice: boolean,
  expanded: boolean,
  toggleDetails: () => void,
  dismiss: () => void,
  openSettings?: () => void,
): PaletteAction[] {
  if (!hasNotice) return [];
  return [
    {
      id: "notice-details",
      label: expanded ? "Notice: Hide details" : "Notice: Show details",
      onSelect: toggleDetails,
    },
    ...(openSettings
      ? [{ id: "notice-open-settings", label: "Notice: Open settings", onSelect: openSettings }]
      : []),
    { id: "notice-dismiss", label: "Notice: Got it", onSelect: dismiss },
  ];
}
