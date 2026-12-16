import { useEffect, useMemo, useRef, useState } from "react";
import { controlClass } from "@/components/control";
import { MENU_ROW_KBD_CLASS, POPOVER_SECTION_LABEL_CASED, POPOVER_SHELL } from "@/components/controls";
import { ModifierHintBadge } from "@/components/modifier-hint-badge";
import { Tip } from "@/components/tip";
import type { TopBarMode } from "@/components/top-bar";
import { useFocusedPane } from "@/contexts/focused-pane-context";
import { usePaletteActionsApi } from "@/contexts/palette-actions-context";
import { useCurrentServerFromRoute, useSessionContext } from "@/contexts/session-context";
import { useTopBarSlot } from "@/contexts/top-bar-slot-context";
import { useKeybindings } from "@/hooks/use-keybindings";
import { useModifierHint, useModifierHoldTier } from "@/hooks/use-modifier-hints";
import { useOccludes } from "@/hooks/use-occludes";
import { formatCombo } from "@/lib/keybindings";
import { modifierHintForBinding } from "@/lib/modifier-hints";
import { newSplitPrimary, newSplitSections, type NewSplitTarget } from "@/lib/new-split";

/** Effective chord for a palette action id, or undefined when unbound,
 *  disabled or browser-reserved (a tip advertising a dead chord would lie). */
function useChordFor(): (actionId: string) => string | undefined {
  const { byAction, host } = useKeybindings();
  return (actionId) => {
    const b = byAction.get(actionId);
    return b?.enabled ? formatCombo({ code: b.code, tier: b.tier }, host.platform) : undefined;
  };
}

/** Lightweight server resolver for NewSplitButton / SidebarHead — reads
 *  route/slot/focused-pane without subscribing to SSE sessionsByServer. */
export function useNewSplitServer(mode: TopBarMode): string {
  const slot = useTopBarSlot();
  const focused = useFocusedPane();
  const routeServer = useCurrentServerFromRoute();
  if (mode === "board") return focused?.server ?? "";
  return routeServer ?? slot?.server ?? "";
}

/** Where the menu's results land: the route's workspace and group. The board
 *  has no group of its own — it is the focused pane's. Read only while the
 *  menu is open (the session list changes on every SSE tick). */
function useNewSplitTarget(mode: TopBarMode): NewSplitTarget {
  const slot = useTopBarSlot();
  const focused = useFocusedPane();
  const { sessionsByServer } = useSessionContext();
  const routeServer = useCurrentServerFromRoute();
  if (mode === "board") {
    if (!focused) return { server: "", group: null };
    const group =
      (sessionsByServer.get(focused.server) ?? []).find((s) =>
        s.windows.some((w) => w.windowId === focused.windowId),
      )?.name ?? null;
    return { server: focused.server, group };
  }
  const server = routeServer ?? slot?.server ?? "";
  return { server, group: mode === "terminal" ? slot?.sessionName || null : null };
}

const PLUS_GLYPH = (
  <svg width="12" height="12" viewBox="0 0 12 12" fill="none" stroke="currentColor" strokeWidth="1.6" strokeLinecap="round" aria-hidden="true">
    <line x1="6" y1="2" x2="6" y2="10" />
    <line x1="2" y1="6" x2="10" y2="6" />
  </svg>
);

const CARET_GLYPH = (
  <svg width="10" height="10" viewBox="0 0 10 10" fill="none" stroke="currentColor" strokeWidth="1.5" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
    <polyline points="2,3.5 5,6.5 8,3.5" />
  </svg>
);

/** The accent-green outline shared by the `+ New ▾` and `+ Workspace` chips. */
const NEW_CHIP_CLASS = "rounded border border-accent-green bg-accent-green/10 text-accent-green";

/**
 * NewSplitButton — the persistent Creation Triad hub (`+ New ▾` on terminal,
 * board, and server routes; plain `+ Workspace` on Host / `rk-daemon`).
 *
 * Clicking `+ New ▾` opens the Creation Triad menu directly in one click
 * (Tab, Tab launcher, Split new tab, Workspaces & repos, New group, Reopen,
 * Tab at folder, Web tab). Every row invokes a palette action by id
 * (Constitution V) so the menu never offers an action the palette lacks.
 *
 * When the user holds the creation modifier tier (`⌘` on macOS, `⇧Ctrl` on
 * Win/Linux) for ≥320 ms, a zero-layout-shift overlay badge displays the
 * enabled triad completion keys (`T·D·N` on `+ New ▾`, `N` on `+ Workspace`).
 */
export function NewSplitButton({
  mode,
  iconOnly = false,
  align = "start",
}: {
  mode: TopBarMode;
  iconOnly?: boolean;
  /** Which edge of the control the dropdown aligns to: `start` opens
   *  rightward, `end` leftward — for a mount at a container's right edge (the
   *  mobile drawer's brand row), where a rightward menu would be clipped. */
  align?: "start" | "end";
}) {
  const [open, setOpen] = useState(false);
  const containerRef = useRef<HTMLDivElement>(null);
  const triggerRef = useRef<HTMLButtonElement>(null);
  const { getAllActions } = usePaletteActionsApi();
  const { byAction } = useKeybindings();
  const chordFor = useChordFor();
  const heldTier = useModifierHoldTier();
  const wsHint = useModifierHint("create-server");
  const targetServer = useNewSplitServer(mode);
  const primary = newSplitPrimary(mode, targetServer);

  useEffect(() => {
    if (!open) return;
    function handleClick(e: MouseEvent) {
      if (containerRef.current && !containerRef.current.contains(e.target as Node)) setOpen(false);
    }
    function handleKey(e: KeyboardEvent) {
      if (e.key === "Escape") {
        e.stopPropagation();
        setOpen(false);
        triggerRef.current?.focus();
      }
    }
    document.addEventListener("mousedown", handleClick);
    document.addEventListener("keydown", handleKey, { capture: true });
    return () => {
      document.removeEventListener("mousedown", handleClick);
      document.removeEventListener("keydown", handleKey, { capture: true });
    };
  }, [open]);

  // Menus register `transient` so a native guest composited above the DOM
  // hides while the menu is open.
  useOccludes("transient", open);

  const run = (actionId: string) => {
    setOpen(false);
    const action = getAllActions().find((a) => a.id === actionId);
    if (action && !action.disabled) action.onSelect();
  };

  const showLabel = !iconOnly;

  // Build compact triad completion hint for `+ New ▾` when its modifier tier is held.
  const triadHint = useMemo(() => {
    if (!heldTier) return null;
    const ids = mode === "server" ? ["create-server"] : ["create-window", "split-new-tab", "create-server"];
    const keys: string[] = [];
    for (const id of ids) {
      const k = modifierHintForBinding(byAction.get(id), heldTier);
      if (k && !keys.includes(k)) keys.push(k);
    }
    return keys.length > 0 ? keys.join("·") : null;
  }, [heldTier, mode, byAction]);

  if (!primary.caret) {
    const wsChord = chordFor(primary.actionId);
    return (
      <Tip label={primary.tip} kbd={wsChord}>
        <button
          type="button"
          data-testid="new-split-primary"
          aria-label={primary.tip}
          onClick={() => run(primary.actionId)}
          className={`relative rk-glint px-2 text-xs font-mono inline-flex items-center justify-center gap-1 h-[28px] coarse:h-[40px] transition-colors hover:bg-accent-green/15 ${NEW_CHIP_CLASS}`}
        >
          {showLabel ? primary.label : PLUS_GLYPH}
          <ModifierHintBadge label={wsHint} />
        </button>
      </Tip>
    );
  }

  const tabChord = chordFor("create-window");
  const splitChord = chordFor("split-new-tab");
  const wsChord = chordFor("create-server");
  const noteParts = [
    tabChord ? `hold ${tabChord}: tab launcher` : null,
    splitChord ? `${splitChord}: split` : null,
    wsChord ? `${wsChord}: workspaces` : null,
  ].filter(Boolean);
  const tipNote = noteParts.length > 0 ? noteParts.join(" · ") : undefined;

  return (
    <div ref={containerRef} className="relative inline-flex items-center shrink-0" data-testid="new-split">
      <Tip label={open ? undefined : primary.tip} kbd={tabChord} note={tipNote}>
        <button
          ref={triggerRef}
          type="button"
          data-testid="new-split-caret"
          onClick={() => setOpen((v) => !v)}
          aria-haspopup="menu"
          aria-expanded={open}
          aria-label={primary.tip}
          className={`relative rk-glint ${showLabel ? "px-2" : "px-1.5"} h-[28px] coarse:h-[40px] text-xs font-mono inline-flex items-center justify-center gap-1 whitespace-nowrap transition-colors hover:bg-accent-green/15 ${NEW_CHIP_CLASS} ${open ? "bg-accent-green/15" : ""}`}
        >
          {showLabel ? primary.label : PLUS_GLYPH}
          {CARET_GLYPH}
          <ModifierHintBadge label={triadHint} />
        </button>
      </Tip>
      {open && <NewSplitMenu mode={mode} align={align} chordFor={chordFor} onRun={run} />}
    </div>
  );
}

/** The Creation Triad menu — mounted only while open, so the session
 *  subscription its header needs does not tax the always-mounted button. */
function NewSplitMenu({
  mode,
  align,
  chordFor,
  onRun,
}: {
  mode: TopBarMode;
  align: "start" | "end";
  chordFor: (actionId: string) => string | undefined;
  onRun: (actionId: string) => void;
}) {
  const { getAllActions } = usePaletteActionsApi();
  const { server, group } = useNewSplitTarget(mode);
  const sections = useMemo(() => {
    const registered = new Set(getAllActions().map((a) => a.id));
    return newSplitSections(mode, { server, group })
      .map((s) => ({ ...s, rows: s.rows.filter((r) => registered.has(r.actionId)) }))
      .filter((s) => s.rows.length > 0);
  }, [mode, server, group, getAllActions]);

  return (
    <div
      role="menu"
      aria-label="New"
      data-testid="new-split-menu"
      className={`absolute top-full ${align === "end" ? "right-0" : "left-0"} mt-1 min-w-[240px] ${POPOVER_SHELL}`}
    >
      {sections.map((section, i) => (
        <div key={section.header ?? `section-${i}`} role="group" aria-label={section.header}>
          {i > 0 && <div aria-hidden="true" className="my-1 border-t border-border" />}
          {section.header && (
            <div aria-hidden="true" className={POPOVER_SECTION_LABEL_CASED}>
              {section.header}
            </div>
          )}
          {section.rows.map((row) => {
            const directChord = chordFor(row.actionId);
            const holdChord = row.holdBadgeFor ? chordFor(row.holdBadgeFor) : undefined;
            const badge = holdChord ? `hold ${holdChord}` : directChord;
            return (
              <button
                key={row.actionId}
                type="button"
                role="menuitem"
                data-action-id={row.actionId}
                onClick={() => onRun(row.actionId)}
                className={controlClass({ variant: "menu-row" })}
              >
                <span aria-hidden="true" className="w-4 shrink-0 text-center">
                  {row.glyph}
                </span>
                <span className="flex-1 whitespace-nowrap">{row.label}</span>
                {badge && (
                  <kbd aria-hidden="true" className={MENU_ROW_KBD_CLASS}>
                    {badge}
                  </kbd>
                )}
              </button>
            );
          })}
        </div>
      ))}
    </div>
  );
}
