import { useMemo, useRef } from "react";
import type { ReactNode } from "react";
import { HostColorGrid } from "@/components/host-color-grid";
import { useTheme } from "@/contexts/theme-context";
import { useOccludes } from "@/hooks/use-occludes";
import { usePopoverDismiss } from "@/hooks/use-popover-dismiss";
import { useShellServers } from "@/hooks/use-shell-servers";
import { useSettingsDialog } from "@/contexts/settings-dialog-context";
import { hostCellClashMessage, hostCellValue, resolveHostColor, usedShellHostCells } from "@/lib/host-colors";
import { isShell } from "@/lib/shell";
import { deriveUIColors } from "@/themes";
import { SETTINGS_PLACES } from "@/lib/settings-address";

/** Fine-pointer panel width: the compact 13 × 18px grid on 3px gaps (270px)
 *  plus padding and border, so every hue shows without scrolling. Mirrors the
 *  `w-[284px]` literal below (Tailwind scans literals only). Coarse pointers
 *  widen to `coarse:w-[414px]`; both cap at the viewport. */
export const HOST_SWATCH_POPOVER_WIDTH = 284;

export function HostSwatchPopover({
  selectedColor,
  onSelect,
  onClose,
  children,
  ariaLabel = "Host color picker",
  dismissDisabled = false,
  dismissIgnoreSelector,
}: {
  selectedColor?: string;
  onSelect: (color: string | null) => void;
  onClose: () => void;
  children?: ReactNode;
  ariaLabel?: string;
  dismissDisabled?: boolean;
  dismissIgnoreSelector?: string;
}) {
  useOccludes("transient", true);
  const { openSettings } = useSettingsDialog();
  const { theme } = useTheme();
  const shellServers = useShellServers();
  const containerRef = useRef<HTMLDivElement>(null);
  const chrome = deriveUIColors(theme.palette, theme.category).bgChrome;
  const selected = resolveHostColor(selectedColor);
  const used = useMemo(
    () => usedShellHostCells(isShell() ? shellServers : []),
    [shellServers],
  );

  const clash = hostCellClashMessage(selected, used);

  usePopoverDismiss(containerRef, onClose, dismissIgnoreSelector, dismissDisabled);

  return (
    <div
      ref={containerRef}
      role="group"
      aria-label={ariaLabel}
      className="z-50 w-[284px] max-w-[calc(100vw-16px)] border border-border bg-bg-primary p-1.5 coarse:w-[414px]"
      style={{ boxShadow: "3px 3px 0 rgba(0,0,0,.35)" }}
    >
      <div className="mb-1 flex items-center justify-between">
        <span className="text-[10px] text-text-secondary">Host color</span>
        <button
          type="button"
          aria-label="Close picker"
          onClick={onClose}
          className="flex h-[18px] w-[18px] items-center justify-center text-[10px] text-text-secondary hover:text-text-primary coarse:h-[28px] coarse:w-[28px]"
        >
          &#x2715;
        </button>
      </div>
      <HostColorGrid
        compact
        autoFocus
        selected={selected}
        used={used}
        chrome={chrome}
        onSelect={(cell) => onSelect(cell === null ? null : hostCellValue(cell))}
      />
      {clash && (
        <p role="status" className="mt-1.5 text-[10px] text-amber-600">
          {clash}
        </p>
      )}
      {children}
      <div className="mt-1 border-t border-border pt-1">
        <button
          type="button"
          onClick={() => {
            onClose();
            openSettings(SETTINGS_PLACES.hostColor);
          }}
          className="w-full px-1 py-1 text-left text-[11px] text-text-secondary hover:text-text-primary coarse:min-h-[28px]"
        >
          More in Settings
        </button>
      </div>
    </div>
  );
}
