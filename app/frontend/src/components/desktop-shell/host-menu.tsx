import { useCallback, useEffect, useLayoutEffect, useRef, useState } from "react";
import type { Dispatch, SetStateAction } from "react";
import { Tip } from "@/components/tip";
import { useToast } from "@/components/toast";
import { useSettingsDialog } from "@/contexts/settings-dialog-context";
import { SETTINGS_PLACES } from "@/lib/settings-address";
import {
  canAddShellHost,
  canAddShellHostDirect,
  canReorderShellHosts,
  canUseShellHosts,
  reorderShellHosts,
  switchShellServer,
} from "@/lib/shell";
import type { ShellServer } from "@/lib/shell";
import { moveInList, shellHostMenuRows } from "@/lib/shell-strip";
import type { ShellHostMenuRow } from "@/lib/shell-strip";
import { useOccludes } from "@/hooks/use-occludes";
import { HostEditRemoveDialogs, useHostEditRemove } from "./use-host-edit-remove";

/**
 * The host-management dropdown of the desktop-shell titlebar strip. The strip
 * itself is the one-click switcher (a square per host); this menu keeps what a
 * square cannot carry — rows with the origin and accelerator hint, the accent
 * bar, the waiting chip, per-row Edit / Remove / drag-grip, the `+ Add Host…`
 * footer (routing into Settings → Hosts), the Remove confirm, and the Edit
 * dialog — and opens from the `+` square or the palette's `Host: Switcher`. It
 * is mounted only while open: its dialog state dies with it.
 *
 * Reorder, Remove and Edit are independently capability-gated on their
 * optional invokers, so an older shell degrades to plain
 * marker/name/origin/hint rows. Selecting a host hands off to the shell's
 * `switchToHost` seam (a full page swap with lastPath restore), so there is no
 * optimistic UI for a switch; reorder and rename ARE optimistic through
 * `setServers`, reconciled by `fetchServers`.
 *
 * Row order IS the ⌥⌘1–9/Alt+1–9 accelerator map, so a reorder renumbers the
 * hints live and the shell rebuilds its native menu on each committed move.
 * Keys while open: ↑/↓ roving focus (wraps), ⌥↑/⌥↓ reorder, digits 1–9 select,
 * Delete/Backspace Remove, F2 Edit, Escape closes.
 */

/** Custom MIME so a host-reorder drag never collides with the other
 *  drag-reorder payloads (server/session/board-list). */
const HOST_REORDER_MIME = "application/x-shell-host-reorder";

/** Selects the strip elements that open or toggle the menu (they carry a
 *  `data-host-menu-anchor` attribute): a mousedown on one is not an "outside
 *  click" — the element's own handler decides. */
const HOST_MENU_ANCHOR_SELECTOR = "[data-host-menu-anchor]";

/** Where focus lands when the menu opens. */
export type HostMenuFocus = { kind: "add" };

export interface HostMenuProps {
  servers: ShellServer[];
  setServers: Dispatch<SetStateAction<ShellServer[] | null>>;
  fetchServers: () => void;
  platform: string;
  /** Left edge of the menu, in px (viewport left when `anchorTop` is set). */
  anchorLeft: number;
  /** Viewport top edge when positioned fixed above portals/overflow containers. */
  anchorTop?: number;
  /** Close the menu; `restoreFocus` returns focus to the element that opened it. */
  onClose: (restoreFocus: boolean) => void;
}

export function HostMenu({
  servers,
  setServers,
  fetchServers,
  platform,
  anchorLeft,
  anchorTop,
  onClose,
}: HostMenuProps) {
  const { addToast } = useToast();
  const { openSettings } = useSettingsDialog();
  const [focusedIndex, setFocusedIndex] = useState(-1);
  const containerRef = useRef<HTMLDivElement>(null);
  const itemRefs = useRef<(HTMLButtonElement | null)[]>([]);

  // Menus register `transient` (overlay-presence): while the host menu is
  // open, a native guest composited above the DOM hides so the menu never
  // paints underneath it.
  useOccludes("transient", true);

  const rows = shellHostMenuRows(servers, platform);
  const canAdd = canAddShellHost() || canAddShellHostDirect() || canUseShellHosts();
  // The reorder affordances (drag grip, ⌥↑/⌥↓) ride the optional
  // `servers.reorder` invoker — an older shell renders plain rows.
  const canReorder = canReorderShellHosts();


  // Hand off to the shell's single switch seam. The whole page navigates
  // (lastPath capture/restore is shell-side), so there is nothing to update
  // optimistically; a denial/failure surfaces the palette's toast precedent.
  const selectHost = useCallback(
    (id: string) => {
      onClose(false);
      void switchShellServer(id).then((ok) => {
        if (!ok) addToast("Host switch failed", "error");
      });
    },
    [addToast, onClose],
  );

  // Latest COMMITTED host-row count, read live inside the capture-phase
  // keydown handler: that handler stays attached from a commit until the
  // passive-effect flush swaps the subscription, so a closure capture would
  // observe the OLD count in that window. A layout effect writes the ref at
  // commit time — before any keydown dispatched after an emptied-list commit
  // can reach the stale handler.
  const hostCountRef = useRef(0);
  useLayoutEffect(() => {
    hostCountRef.current = rows.length;
  }, [rows.length]);

  // Live copy of the derived rows for the reorder gestures (the keydown
  // handler's subscription can lag a reorder commit the same way it lags a
  // count change — the ref always reads the committed order).
  const rowsRef = useRef<ShellHostMenuRow[]>([]);
  useLayoutEffect(() => {
    rowsRef.current = rows;
  });

  // One committed shell invocation per gesture; a denial/failure surfaces
  // the toast precedent and refetches so the list reconciles with the store.
  const commitReorder = useCallback(
    (id: string, toIndex: number) => {
      void reorderShellHosts(id, toIndex).then((ok) => {
        if (!ok) {
          addToast("Shell host reorder failed", "error");
          fetchServers();
        }
      });
    },
    [addToast, fetchServers],
  );

  // Closing a dialog re-seats the roving focus on its target's row —
  // key-driven round-trips (Delete → Escape, F2 → Save/Escape) must not
  // strand document focus on <body> while the menu stays open.
  const refocusRow = useCallback((id: string) => {
    const idx = rowsRef.current.findIndex((r) => r.id === id);
    if (idx >= 0) requestAnimationFrame(() => itemRefs.current[idx]?.focus());
  }, []);

  const editRemove = useHostEditRemove({
    servers,
    setServers,
    fetchServers,
    platform,
    refocus: refocusRow,
  });
  const { canRename, canRemove, canEditRow, openEdit, requestRemove } = editRemove;
  const affordanceCount = (canReorder ? 1 : 0) + (canRemove ? 1 : 0) + (canRename || editRemove.canSetUrl ? 1 : 0);

  // Shared move commit (⌥↑/⌥↓ per keypress): the local list reorders
  // OPTIMISTICALLY so the accelerator hints re-number immediately, and the
  // roving-tabindex seat follows the moved row (DOM focus follows on its
  // own — the row's keyed element moves with it).
  const moveHostRow = useCallback(
    (from: number, to: number) => {
      const row = rowsRef.current[from];
      if (!row) return;
      setServers((prev) => (prev ? moveInList(prev, from, to) : prev));
      setFocusedIndex(to);
      commitReorder(row.id, to);
    },
    [commitReorder],
  );

  // Drag-grip reorder (the board-tile/session-reorder precedent): the local
  // order reorders optimistically during the drag (presentation state — the
  // open-time refetch reconciles), and exactly ONE reorder invocation
  // commits at drop, keyed on the immutable host id.
  const dragIdRef = useRef<string | null>(null);

  const onRowDragStart = useCallback((e: React.DragEvent, id: string) => {
    dragIdRef.current = id;
    e.dataTransfer.setData(HOST_REORDER_MIME, id);
    e.dataTransfer.effectAllowed = "move";
    // A grip-initiated drag would default to the tiny dots as its drag
    // image; the row (the handler's wrapper) is what moves. Optional call:
    // jsdom/test DataTransfer mocks carry no setDragImage.
    const rect = e.currentTarget.getBoundingClientRect();
    e.dataTransfer.setDragImage?.(
      e.currentTarget,
      e.clientX - rect.left,
      e.clientY - rect.top,
    );
  }, []);

  const onRowDragOver = useCallback((e: React.DragEvent, targetId: string) => {
    const dragId = dragIdRef.current;
    if (!dragId || !e.dataTransfer.types.includes(HOST_REORDER_MIME)) return;
    // Accept the drop BEFORE the self-target bail: the final dragover lands
    // on the dragged row's own element, and only a preventDefaulted dragover
    // registers the release as a drop.
    e.preventDefault();
    e.dataTransfer.dropEffect = "move";
    if (dragId === targetId) return;
    // Resolve indexes by id INSIDE the functional updater: React can batch
    // several dragover updates before a commit refreshes `rowsRef`, so
    // ref-derived indexes could be stale relative to the `prev` being spliced.
    setServers((prev) => {
      if (!prev) return prev;
      const from = prev.findIndex((s) => s.id === dragId);
      const to = prev.findIndex((s) => s.id === targetId);
      if (from === -1 || to === -1 || from === to) return prev;
      return moveInList(prev, from, to);
    });
  }, []);

  const onRowDrop = useCallback(
    (e: React.DragEvent) => {
      const dragId = dragIdRef.current;
      if (!dragId || !e.dataTransfer.types.includes(HOST_REORDER_MIME)) return;
      e.preventDefault();
      dragIdRef.current = null;
      // The optimistic dragover splices already landed the row at its drop
      // position — commit exactly that index.
      const to = rowsRef.current.findIndex((r) => r.id === dragId);
      if (to === -1) return;
      commitReorder(dragId, to);
    },
    [commitReorder],
  );

  const onRowDragEnd = useCallback(() => {
    dragIdRef.current = null;
  }, []);

  // A refetch can EMPTY the list: the rows unmount while the menu would stay
  // mounted with nothing to act on — release it.
  useEffect(() => {
    if (rows.length === 0) onClose(false);
  }, [rows.length, onClose]);

  // Outside-click closes (the BreadcrumbDropdown contract); the strip's own
  // anchors decide for themselves (they toggle or re-anchor the menu).
  useEffect(() => {
    function handleClick(e: MouseEvent) {
      const target = e.target;
      if (!(target instanceof Element)) return;
      if (containerRef.current?.contains(target)) return;
      if (target.closest(HOST_MENU_ANCHOR_SELECTOR)) return;
      onClose(false);
    }
    document.addEventListener("mousedown", handleClick);
    return () => document.removeEventListener("mousedown", handleClick);
  }, [onClose]);
  // Escape closes + returns focus to the opener; ArrowDown/ArrowUp move focus with
  // wraparound (capture-phase, mirroring BreadcrumbDropdown). With the
  // reorder capability, ⌥↑/⌥↓ instead MOVES the focused host row. Enter
  // needs no handler — the focused row is a native <button>. Delete/Backspace
  // opens the focused row's remove confirm and F2 its Edit Host dialog.
  const dialogOpen = editRemove.dialogOpen;
  useEffect(() => {
    function handleKey(e: KeyboardEvent) {
      // While a dialog is up its focus trap owns every key.
      if (dialogOpen) return;
      if (e.key === "Escape") {
        e.stopPropagation();
        onClose(true);
        return;
      }
      if (e.key === "Delete" || e.key === "Backspace") {
        // Disconnect the focused host row — the themed dialog (or the native
        // one on older shells) is the accident guard. The Add-Host footer is
        // not bound, and a shell without any remove capability falls through.
        if (!canRemove) return;
        const idx = itemRefs.current.findIndex((el) => el === document.activeElement);
        if (idx < 0 || idx >= hostCountRef.current) return;
        e.preventDefault();
        e.stopPropagation();
        const row = rowsRef.current[idx];
        if (row) requestRemove(row);
        return;
      }
      if (e.key === "F2") {
        // Edit the focused host row — same gating as Delete/Backspace.
        const idx = itemRefs.current.findIndex((el) => el === document.activeElement);
        if (idx < 0 || idx >= hostCountRef.current) return;
        const row = rowsRef.current[idx];
        if (!row || !canEditRow(row)) return;
        e.preventDefault();
        e.stopPropagation();
        openEdit(row);
        return;
      }
      // Plain digits select the Nth host row — rendered-list order IS the
      // ⌥⌘1–9/Alt+1–9 accelerator order, so `⇧⌘H, 3` mirrors ⌥⌘3. The
      // no-modifier guard keeps the shell's own accelerators and every chord
      // tier untouched; a digit past the live committed count releases the
      // key (the arrow guard's hostCountRef read, same staleness reasoning).
      if (
        /^Digit[1-9]$/.test(e.code) &&
        !e.metaKey &&
        !e.ctrlKey &&
        !e.altKey &&
        !e.shiftKey
      ) {
        const n = Number(e.code.slice(5));
        const row = n <= hostCountRef.current ? rowsRef.current[n - 1] : undefined;
        if (!row) return;
        e.preventDefault();
        e.stopPropagation();
        selectHost(row.id);
        return;
      }
      if (e.key === "ArrowDown" || e.key === "ArrowUp") {
        // Never swallow arrows the menu cannot act on: an emptied-list
        // refetch unmounts the rows one render before the close-on-empty
        // effect flips `open`, and this handler may still be the STALE
        // subscription (attached until the passive-effect flush swaps it).
        // The guard therefore reads the live committed count from
        // `hostCountRef` — written at commit time — so even a stale
        // subscription sees the zero and releases the key instead of
        // preventDefaulting app-wide. Keyed on the HOST count — the menu
        // (footer included) unmounts when it hits zero.
        const hostCount = hostCountRef.current;
        if (hostCount === 0) return;
        e.preventDefault();
        e.stopPropagation();
        const delta = e.key === "ArrowDown" ? 1 : -1;
        // ⌥↑/⌥↓ moves the focused HOST row (all platforms — arrows compose
        // no characters): one committed move per keypress, hints re-number
        // live via the optimistic reorder. The Add-Host footer is NOT
        // movable — Alt-arrows there (and ALL Alt-arrows on an older shell
        // without the capability) fall through to the roving cycle. No wrap
        // at the list edges: a move past either end swallows the key
        // without invoking the shell.
        if (e.altKey && canReorder) {
          const from = itemRefs.current.findIndex((el) => el === document.activeElement);
          if (from >= 0 && from < hostCount) {
            const to = from + delta;
            if (to < 0 || to >= hostCount) return;
            moveHostRow(from, to);
            return;
          }
        }
        // The roving set spans the host rows PLUS the footer actions
        // (`+ Add Host…` when available, plus `Edit Hosts` always).
        const count = hostCount + (canAdd ? 2 : 1);
        setFocusedIndex((prev) => {
          const next = (prev + delta + count) % count;
          itemRefs.current[next]?.focus();
          return next;
        });
      }
    }
    document.addEventListener("keydown", handleKey, { capture: true });
    return () => document.removeEventListener("keydown", handleKey, { capture: true });
  }, [rows.length, canAdd, canReorder, canRemove, canEditRow, dialogOpen, moveHostRow, requestRemove, openEdit, selectHost, onClose]);

  // Focus lands on the `+ Add Host…` footer when an add path exists, else the
  // active row.
  useEffect(() => {
    const activeIdx = Math.max(
      rows.findIndex((r) => r.active),
      0,
    );
    let idx = activeIdx;
    if (canAdd) idx = rows.length;
    setFocusedIndex(idx);
    requestAnimationFrame(() => {
      itemRefs.current[idx]?.focus();
    });
    // Keys on mount only — re-running on a refetched row set would yank focus
    // while the user is arrowing through the menu.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  // Re-clamp the roving-tabindex seat when a refetch SHRINKS the host list:
  // a seat that was on a removed host row clamps to the last surviving host
  // row rather than spilling onto the footer; a footer seat clamps within bounds.
  const prevHostCountRef = useRef(rows.length);
  useEffect(() => {
    const prevHostCount = prevHostCountRef.current;
    prevHostCountRef.current = rows.length;
    if (rows.length === 0) return;
    const itemCount = rows.length + (canAdd ? 2 : 1);
    setFocusedIndex((prev) => {
      let clamped = prev;
      if (rows.length < prevHostCount && prev >= 0 && prev < prevHostCount && prev >= rows.length) {
        clamped = rows.length - 1;
      } else if (prev >= itemCount) {
        clamped = itemCount - 1;
      }
      if (clamped === prev) return prev;
      itemRefs.current[clamped]?.focus();
      return clamped;
    });
  }, [rows.length, canAdd]);

  // Add Host footer: close the menu and open Settings → Hosts with the Add
  // host form expanded (the unified Add/Link host surface).
  const openAddHost = useCallback(() => {
    onClose(false);
    openSettings(SETTINGS_PLACES.addHost);
  }, [onClose, openSettings]);

  // Edit Hosts footer: close the menu and open Settings → Hosts.
  const openEditHosts = useCallback(() => {
    onClose(false);
    openSettings(SETTINGS_PLACES.hosts);
  }, [onClose, openSettings]);

  const editHostsIndex = rows.length + (canAdd ? 1 : 0);
  return (
    // Anchored under the opener inside the strip (which clips nothing below
    // it); both dialogs render inside the container so their backdrop
    // mousedown never trips the outside-click close.
    <div
      ref={containerRef}
      data-testid="shell-host-menu"
      className={anchorTop !== undefined ? "rk-shell-no-drag fixed z-50" : "rk-shell-no-drag absolute top-full z-50 mt-1"}
      style={
        anchorTop !== undefined
          ? { top: anchorTop, left: Math.max(8, Math.min(anchorLeft, window.innerWidth - 288)) }
          : { left: anchorLeft }
      }
    >
            <div
              role="menu"
              aria-label="Switch host"
              // The menu paints over SPA content below the band, so it uses
              // theme surface colors, not the strip's light.
              className="max-h-72 min-w-[200px] max-w-[280px] overflow-y-auto rounded-md border border-border bg-bg-primary py-1 font-mono shadow-xl"
            >
              {rows.map((row, i) => (
                // Row wrapper owns the hover/focus group and drag handlers;
                // icon buttons are SIBLINGS of the button (never nested).
                <div
                  key={row.id}
                  className="group relative"
                  onDragStart={(e) => onRowDragStart(e, row.id)}
                  onDragOver={(e) => onRowDragOver(e, row.id)}
                  onDrop={onRowDrop}
                  onDragEnd={onRowDragEnd}
                >
                  <button
                    ref={(el) => {
                      itemRefs.current[i] = el;
                    }}
                    type="button"
                    // menuitemradio + aria-checked: the active host is a
                    // single-select state AT must hear, not a color-only cue
                    // (the view-switcher precedent; aria-pressed is invalid on
                    // a menu item).
                    role="menuitemradio"
                    aria-checked={row.active}
                    tabIndex={focusedIndex === i ? 0 : -1}
                    onClick={() => selectHost(row.id)}
                    draggable={canReorder}
                    className={`relative flex w-full items-center gap-1.5 min-h-[28px] coarse:min-h-[40px] py-1.5 pl-2.5 pr-11 text-left text-xs transition-colors ${
                      row.active
                        ? "text-accent-green"
                        : "text-text-secondary hover:bg-bg-card hover:text-text-primary"
                    }`}
                  >
                    {/* Accent edge bar — overlaid so colorless rows keep
                        alignment; hex-validated in the row model. */}
                    {row.accentColor !== null && (
                      <span
                        aria-hidden="true"
                        data-testid="shell-host-accent-bar"
                        className="absolute bottom-1 left-0 top-1 w-[3px] rounded-full"
                        style={{ backgroundColor: row.accentColor }}
                      />
                    )}
                    {/* Active marker column — fixed width so names align. */}
                    <span aria-hidden="true" className="w-3 shrink-0 text-[11px]">
                      {row.active ? "✓" : ""}
                    </span>
                    <span className="min-w-0 shrink-0 truncate">{row.name}</span>
                    {/* Dimmed origin — display names are not unique, the
                        origin disambiguates. */}
                    <span className="min-w-0 truncate text-[10.5px] opacity-60">{row.origin}</span>
                    {/* Waiting count — background rows only; yields the
                        trailing zone while the cluster shows. */}
                    {row.waiting !== null && (
                      <span
                        className={`ml-auto shrink-0 pl-1.5 text-[10.5px] text-amber-600${
                          affordanceCount > 0
                            ? " group-hover:invisible group-has-[:focus-visible]:invisible"
                            : ""
                        }`}
                      >
                        ● {row.waiting}
                      </span>
                    )}
                    {/* Accelerator hint — the row's at-rest data, right-
                        aligned identically on every row; the hover cluster
                        takes over the zone. */}
                    {row.hint && (
                      <span
                        className={`absolute right-2 top-1/2 -translate-y-1/2 text-[10.5px] text-text-secondary${
                          affordanceCount > 0
                            ? " group-hover:invisible group-has-[:focus-visible]:invisible"
                            : ""
                        }`}
                      >
                        {row.hint}
                      </span>
                    )}
                  </button>
                  {/* Hover/focus action cluster: edit · remove · grip.
                      Instant reveal (visibility, no fade) on a solid chip;
                      buttons tab-skip — Delete/Backspace and F2 are the
                      keyboard paths. Reveal is hover + :focus-visible (NOT
                      focus-within): the open-transition effect focuses the
                      active row programmatically, and after a pointer open
                      that focus must show the ⌥⌘n hint, not the cluster —
                      keyboard navigation still matches :focus-visible, and
                      `has` covers the cluster's own buttons when tabbed. */}
                  {affordanceCount > 0 && (
                    <div className="invisible absolute right-1 top-1/2 flex -translate-y-1/2 items-center gap-1 rounded bg-bg-card px-1 py-0.5 group-hover:visible group-has-[:focus-visible]:visible">
                      {canEditRow(row) && (
                        <Tip label={row.active ? "Edit" : "Edit URL"}>
                          <button
                            type="button"
                            aria-label="Edit"
                            tabIndex={-1}
                            onClick={() => openEdit(row)}
                            className="flex h-5 w-5 items-center justify-center rounded text-text-secondary transition-colors hover:bg-bg-inset hover:text-text-primary"
                          >
                            <svg
                              aria-hidden="true"
                              width="12"
                              height="12"
                              viewBox="0 0 24 24"
                              fill="none"
                              stroke="currentColor"
                              strokeWidth="2"
                              strokeLinecap="round"
                              strokeLinejoin="round"
                            >
                              <path d="M21.174 6.812a1 1 0 0 0-3.986-3.987L3.842 16.174a2 2 0 0 0-.5.83l-1.321 4.352a.5.5 0 0 0 .623.622l4.353-1.32a2 2 0 0 0 .83-.497z" />
                              <path d="m15 5 4 4" />
                            </svg>
                          </button>
                        </Tip>
                      )}
                      {canRemove && (
                        <Tip label="Remove">
                          <button
                            type="button"
                            aria-label="Remove"
                            tabIndex={-1}
                            onClick={() => requestRemove(row)}
                            className="flex h-5 w-5 items-center justify-center rounded text-text-secondary transition-colors hover:bg-bg-inset hover:text-text-primary"
                          >
                            <svg
                              aria-hidden="true"
                              width="12"
                              height="12"
                              viewBox="0 0 24 24"
                              fill="none"
                              stroke="currentColor"
                              strokeWidth="2"
                              strokeLinecap="round"
                              strokeLinejoin="round"
                            >
                              <path d="M5 12h14" />
                            </svg>
                          </button>
                        </Tip>
                      )}
                      {/* Drag grip — a REAL handle, not decoration: the
                          cluster is a SIBLING of the draggable row button, so
                          a pointer-events-none grip would drop presses on the
                          non-draggable cluster div and no drag could ever
                          start from the dots. Its dragstart bubbles to the
                          wrapper's shared handler; clicks on it stay inert
                          (a grip never selects the host). */}
                      {canReorder && (
                        <span
                          aria-hidden="true"
                          draggable
                          data-testid="shell-host-grip"
                          className="cursor-grab text-[10px] leading-none tracking-[-2px] text-text-secondary opacity-60"
                        >
                          ⋮⋮
                        </span>
                      )}
                    </div>
                  )}
                </div>
              ))}
              <div className="mt-1 border-t border-border pt-1">
                {canAdd && (
                  <button
                    ref={(el) => {
                      itemRefs.current[rows.length] = el;
                    }}
                    type="button"
                    role="menuitem"
                    tabIndex={focusedIndex === rows.length ? 0 : -1}
                    onClick={openAddHost}
                    className="flex w-full items-center gap-1.5 min-h-[28px] coarse:min-h-[40px] px-2.5 py-1.5 text-left text-xs text-text-secondary transition-colors hover:bg-bg-card hover:text-text-primary"
                  >
                    <span aria-hidden="true" className="w-3 shrink-0 text-center">
                      +
                    </span>
                    <span className="min-w-0 truncate">Add Host…</span>
                  </button>
                )}
                <button
                  ref={(el) => {
                    itemRefs.current[editHostsIndex] = el;
                  }}
                  type="button"
                  role="menuitem"
                  tabIndex={focusedIndex === editHostsIndex ? 0 : -1}
                  onClick={openEditHosts}
                  className="flex w-full items-center gap-1.5 min-h-[28px] coarse:min-h-[40px] px-2.5 py-1.5 text-left text-xs text-text-secondary transition-colors hover:bg-bg-card hover:text-text-primary"
                >
                  <span aria-hidden="true" className="w-3 shrink-0 inline-flex items-center justify-center">
                    <svg
                      width="11"
                      height="11"
                      viewBox="0 0 24 24"
                      fill="none"
                      stroke="currentColor"
                      strokeWidth="2"
                      strokeLinecap="round"
                      strokeLinejoin="round"
                    >
                      <path d="M21.174 6.812a1 1 0 0 0-3.986-3.987L3.842 16.174a2 2 0 0 0-.5.83l-1.321 4.352a.5.5 0 0 0 .623.622l4.353-1.32a2 2 0 0 0 .83-.497z" />
                      <path d="m15 5 4 4" />
                    </svg>
                  </span>
                  <span className="min-w-0 truncate">Edit Hosts</span>
                </button>
              </div>
            </div>
          {/* Dialogs stay inside the container so their backdrop mousedown
              never trips the menu's outside-click close. */}
          <HostEditRemoveDialogs flow={editRemove} />
    </div>
  );
}
