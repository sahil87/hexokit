/**
 * Pure builders for the fork & agent-switch palette actions — `Tab: Fork`,
 * `Tab: Fork in New Worktree`, `Tab: Switch Agent…`, and
 * `Tab: Switch Agent in New Worktree…`.
 * `buildForkWindowActions` shares `canForkWindow` with the row flyout and
 * `+ Tab` caret menu so palette/flyout parity holds by construction.
 * `buildSwitchAgentActions` gates on `win.agentCanExport === true` and
 * available gig presets (Constitution V).
 */
import type { FabAgentPreset, ForkWhere, GigCli } from "@/api/client";
import type { PaletteAction } from "@/components/command-palette";
import { canForkWindow } from "@/components/sidebar/row-flyout-card";
import {
  buildCliCapsMap,
  formatPresetSession,
  resolveTransferMode,
} from "@/lib/tab-launcher";
import type { WindowInfo } from "@/types";

export function buildForkWindowActions(win: WindowInfo, onFork: (where: ForkWhere) => void): PaletteAction[] {
  if (!canForkWindow(win)) return [];
  return [
    { id: "fork-window", label: "Tab: Fork", onSelect: () => onFork("checkout") },
    { id: "fork-window-worktree", label: "Tab: Fork in New Worktree", onSelect: () => onFork("worktree") },
  ];
}

export function buildSwitchAgentActions(
  win: WindowInfo,
  opts: {
    presets: readonly FabAgentPreset[] | undefined;
    clis?: readonly GigCli[];
    onSwitch: (where: ForkWhere, agentPreset: string) => void;
  },
): PaletteAction[] {
  if (win.agentCanExport !== true || !opts.presets || opts.presets.length === 0) {
    return [];
  }
  const cliCaps = buildCliCapsMap(opts.clis);
  const presets = opts.presets;

  const buildRows = (where: ForkWhere, idPrefix: string): PaletteAction[] =>
    presets.map((preset) => {
      const sessionBits = formatPresetSession(preset);
      const sessionText = preset.session?.cli
        ? `${preset.session.cli}${sessionBits ? ` · ${sessionBits}` : ""}`
        : preset.description ?? "";
      const mode = win.agentProvider
        ? resolveTransferMode(win.agentProvider, preset.session?.cli, cliCaps)
        : null;
      const description = mode
        ? sessionText
          ? `${sessionText} · ${mode}`
          : mode
        : sessionText || undefined;
      return {
        id: `${idPrefix}-${preset.name}`,
        label: preset.name,
        description,
        onSelect: () => opts.onSwitch(where, preset.name),
      };
    });

  return [
    {
      id: "switch-agent-window",
      label: "Tab: Switch Agent…",
      subList: {
        placeholder: "Choose an agent preset (same directory)",
        rows: buildRows("checkout", "switch-agent"),
      },
      onSelect: () => {},
    },
    {
      id: "switch-agent-window-worktree",
      label: "Tab: Switch Agent in New Worktree…",
      subList: {
        placeholder: "Choose an agent preset (new worktree)",
        rows: buildRows("worktree", "switch-agent-wt"),
      },
      onSelect: () => {},
    },
  ];
}
