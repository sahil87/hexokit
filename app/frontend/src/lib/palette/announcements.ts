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
