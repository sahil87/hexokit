/**
 * Pure builder for the command-palette recovery verbs (Constitution V — every
 * Recovery-section control is keyboard-reachable).
 */
import type { PaletteAction } from "@/components/command-palette";
import type { RecoveryOffer } from "@/api/client";

export type RecoveryHandlers = {
  onRestore: (server: string) => void;
  onRestoreAll: () => void;
  onRestoreAllShellsOnly?: () => void;
  onToggleResumeAgents?: () => void;
  resumeAgents?: boolean;
  onDismiss: (server: string) => void;
  onDismissAll: () => void;
};

export function buildRecoveryActions(
  offers: RecoveryOffer[],
  handlers: RecoveryHandlers,
): PaletteAction[] {
  if (offers.length === 0) return [];
  const actions: PaletteAction[] = offers.map((offer) => ({
    id: `recovery-restore-${offer.server}`,
    label: `Workspace: Restore ${offer.server}`,
    onSelect: () => handlers.onRestore(offer.server),
  }));
  if (offers.length > 1) {
    actions.push({
      id: "recovery-restore-all",
      label: "Restore all previous workspaces",
      onSelect: handlers.onRestoreAll,
    });
  }
  if (handlers.onRestoreAllShellsOnly) {
    actions.push({
      id: "recovery-restore-all-shells-only",
      label: "Recovery: Restore all (shells only)",
      onSelect: handlers.onRestoreAllShellsOnly,
    });
  }
  if (handlers.onToggleResumeAgents) {
    const state = handlers.resumeAgents ?? true ? "on" : "off";
    actions.push({
      id: "recovery-toggle-resume-agents",
      label: `Recovery: Toggle resume agents (${state})`,
      onSelect: handlers.onToggleResumeAgents,
    });
  }
  for (const offer of offers) {
    actions.push({
      id: `recovery-dismiss-${offer.server}`,
      label: `Workspace: Dismiss recovery ${offer.server}`,
      onSelect: () => handlers.onDismiss(offer.server),
    });
  }
  if (offers.length > 1) {
    actions.push({
      id: "recovery-dismiss-all",
      label: "Dismiss all previous workspaces",
      onSelect: handlers.onDismissAll,
    });
  }
  return actions;
}
