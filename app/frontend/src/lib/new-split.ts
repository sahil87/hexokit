/**
 * Pure model of the `+ New ▾` creation button: which action/shape renders on
 * each route, the Creation Triad dropdown's sections and rows, and the head's
 * measured fold decision. The component (components/new-split-button.tsx) owns
 * rendering and DOM measurement; this module owns only the decisions, so they
 * are unit-testable without a layout engine.
 *
 * Every row names a PALETTE ACTION ID (Constitution V — no toolbar-only
 * functionality): the component resolves the id against the live palette list
 * at click time, so the control can never drift from the palette.
 */
import { DAEMON_SERVER } from "@/api/client";
import type { TopBarMode } from "@/components/top-bar";

/** Button spec per route. `caret: false` is the host / `rk-daemon` plain
 *  `+ Workspace` button (opens `WorkspaceLauncherOverlay` directly);
 *  `caret: true` renders the unified `+ New ▾` Triad dropdown trigger. */
export type NewSplitPrimary = {
  label: string;
  /** Tooltip text before the chord suffix. */
  tip: string;
  actionId: string;
  caret: boolean;
};

export function newSplitPrimary(mode: TopBarMode, server?: string | null): NewSplitPrimary {
  if (server === DAEMON_SERVER || mode === "host") {
    return {
      label: "+ Workspace",
      tip: "Workspaces & repos",
      actionId: "create-server",
      caret: false,
    };
  }
  return {
    label: "+ New",
    tip: "Create tab, split, or workspace",
    actionId: "create-window",
    caret: true,
  };
}

export type NewSplitRow = {
  /** Palette action id the row invokes. Doubles as the keycap's binding id. */
  actionId: string;
  label: string;
  /** Leading glyph (aria-hidden decoration — the top bar's mirrored-row rule). */
  glyph: string;
  /** Optional action id whose effective chord is rendered as a `hold <chord>`
   *  badge (used for the `⌘T` Tab Launcher row). */
  holdBadgeFor?: string;
};

export type NewSplitSection = {
  /** Section header naming where the result lands (or category); absent on a
   *  standalone trailing group. */
  header?: string;
  rows: NewSplitRow[];
};

/** The workspace/group the menu's results land in. `group` is null when the
 *  route has none (server route; an empty board). */
export type NewSplitTarget = { server: string; group: string | null };

const WORKSPACE_ROW: NewSplitRow = {
  actionId: "create-server",
  label: "Workspaces & repos…",
  glyph: "⊞",
};

/** Creation Triad menu sections for a route. */
export function newSplitSections(mode: TopBarMode, target: NewSplitTarget): NewSplitSection[] {
  if (mode === "host") return [];
  const sections: NewSplitSection[] = [];
  const { server, group } = target;
  if (server === DAEMON_SERVER) {
    return [{ rows: [WORKSPACE_ROW] }];
  }
  if ((mode === "terminal" || mode === "board") && server && group) {
    sections.push({
      header: `IN ${server} › ${group}`,
      rows: [
        { actionId: "create-window", label: "New tab", glyph: "＋" },
        {
          actionId: "tab-launcher-open",
          label: "New tab… (launcher)",
          glyph: "✦",
          holdBadgeFor: "create-window",
        },
        { actionId: "split-new-tab", label: "Split new tab…", glyph: "◫" },
        { actionId: "reopen-window", label: "Reopen closed tab", glyph: "↺" },
      ],
    });
    sections.push({
      header: "WORKSPACES & GROUPS",
      rows: [
        WORKSPACE_ROW,
        {
          actionId: mode === "board" ? "create-session-instant" : "create-session",
          label: "New group",
          glyph: "▤",
        },
      ],
    });
    sections.push({
      header: "OTHER",
      rows: [
        { actionId: "create-window-at-folder", label: "Tab at folder…", glyph: "▱" },
        { actionId: "create-iframe-window", label: "Web tab…", glyph: "◎" },
      ],
    });
    return sections;
  }
  if (server) {
    sections.push({
      header: `IN ${server}`,
      rows: [
        {
          actionId: mode === "board" ? "create-session-instant" : "create-session",
          label: "New group",
          glyph: "▤",
        },
        { actionId: "create-session-at-folder", label: "Group at folder…", glyph: "▱" },
      ],
    });
  }
  sections.push({ rows: [WORKSPACE_ROW] });
  return sections;
}

/** Fold rungs of the sidebar head: 1 = logo + wordmark + full button,
 *  2 = wordmark hidden, 3 = icon-only button. */
export type HeadRung = 1 | 2 | 3;

/** One-sided hysteresis on the EXPAND edge, in px (the gui-toolbar-fold and
 *  crumb-collapse precedent). */
export const NEW_SPLIT_FOLD_HYSTERESIS_PX = 24;

export function nextHeadRung(
  prev: HeadRung,
  available: number,
  needed: Partial<Record<HeadRung, number>>,
  hysteresisPx: number = NEW_SPLIT_FOLD_HYSTERESIS_PX,
): HeadRung {
  const current = needed[prev];
  if (available <= 0 || current === undefined || current <= 0) return prev;
  if (current > available) return prev < 3 ? ((prev + 1) as HeadRung) : prev;
  if (prev > 1) {
    const wider = needed[(prev - 1) as HeadRung];
    if (wider !== undefined && wider > 0 && wider + hysteresisPx <= available) {
      return (prev - 1) as HeadRung;
    }
  }
  return prev;
}
