import { useCallback, useEffect, useRef } from "react";
import type { Dispatch, SetStateAction } from "react";
import { controlClass } from "@/components/control";
import { HostSwatchPopover } from "@/components/host-swatch-popover";
import { useInstanceAccent } from "@/contexts/instance-accent-context";
import { useSettingsDialog } from "@/contexts/settings-dialog-context";
import { shellHostMenuRows } from "@/lib/shell-strip";
import { canUseShellPrefs, isShell, type ShellServer } from "@/lib/shell";
import { HostEditRemoveDialogs, useHostEditRemove } from "./use-host-edit-remove";
import { SETTINGS_PLACES } from "@/lib/settings-address";

export type HostInitialAction = "edit" | "remove";

export function HostActionsPopover({
  servers,
  setServers,
  fetchServers,
  platform,
  anchorLeft,
  anchorTop,
  initialAction,
  onClose,
}: {
  servers: ShellServer[];
  setServers: Dispatch<SetStateAction<ShellServer[] | null>>;
  fetchServers: () => void;
  platform: string;
  anchorLeft: number;
  anchorTop?: number;
  initialAction?: HostInitialAction;
  onClose: () => void;
}) {
  const { color, setColor } = useInstanceAccent();
  const { openSettings } = useSettingsDialog();
  const current = shellHostMenuRows(servers, platform).find((row) => row.active) ?? null;
  const editRef = useRef<HTMLButtonElement>(null);
  const removeRef = useRef<HTMLButtonElement>(null);
  const lastActionRef = useRef<HostInitialAction>("edit");
  const refocus = useCallback(() => {
    requestAnimationFrame(() => {
      const target = lastActionRef.current === "edit" ? editRef.current : removeRef.current;
      target?.focus();
    });
  }, []);
  const editRemove = useHostEditRemove({
    servers,
    setServers,
    fetchServers,
    platform,
    refocus,
  });

  useEffect(() => {
    if (!current || !initialAction) return;
    lastActionRef.current = initialAction;
    if (initialAction === "edit" && editRemove.canRename) editRemove.openEdit(current);
    if (initialAction === "remove" && editRemove.canRemove) editRemove.requestRemove(current);
    // A palette request is consumed once, when this popover mount opens.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  const closePicker = useCallback(() => {
    // The dialog's focus trap owns Escape while it is open.
    if (!editRemove.dialogOpen) onClose();
  }, [editRemove.dialogOpen, onClose]);

  return (
    <div
      data-testid="shell-host-actions"
      className={anchorTop !== undefined ? "rk-shell-no-drag fixed z-50" : "rk-shell-no-drag absolute top-full z-50 mt-1"}
      style={
        anchorTop !== undefined
          ? { top: anchorTop, left: Math.max(8, Math.min(anchorLeft, window.innerWidth - 220)) }
          : { left: anchorLeft }
      }
    >
      <HostSwatchPopover
        ariaLabel="Current host actions"
        selectedColor={color ?? undefined}
        onSelect={setColor}
        onClose={closePicker}
        dismissDisabled={editRemove.dialogOpen}
        dismissIgnoreSelector="[data-host-actions-anchor]"
      >
        <div className="mt-1.5 border-t border-border pt-1">
          {isShell() && canUseShellPrefs() && (
            <button
              type="button"
              className={controlClass({ variant: "menu-row" })}
              onClick={() => {
                closePicker();
                openSettings(SETTINGS_PLACES.strip);
              }}
            >
              Strip appearance…
            </button>
          )}
          {current && editRemove.canRename && (
            <button
              ref={editRef}
              type="button"
              className={controlClass({ variant: "menu-row" })}
              onClick={() => {
                lastActionRef.current = "edit";
                editRemove.openEdit(current);
              }}
            >
              Edit host…
            </button>
          )}
          {current && editRemove.canRemove && (
            <button
              ref={removeRef}
              type="button"
              className={controlClass({ variant: "menu-row" })}
              onClick={() => {
                lastActionRef.current = "remove";
                editRemove.requestRemove(current);
              }}
            >
              Remove host…
            </button>
          )}
        </div>
        <HostEditRemoveDialogs flow={editRemove} />
      </HostSwatchPopover>
    </div>
  );
}
