import { useEffect, useMemo, useRef } from "react";
import { HostColorGrid } from "@/components/host-color-grid";
import { useTheme } from "@/contexts/theme-context";
import { useOccludes } from "@/hooks/use-occludes";
import { useShellServers } from "@/hooks/use-shell-servers";
import { hostCellValue, resolveHostColor, usedShellHostCells } from "@/lib/host-colors";
import { isShell } from "@/lib/shell";
import { deriveUIColors } from "@/themes";

export function HostSwatchPopover({
  selectedColor,
  onSelect,
  onClose,
}: {
  selectedColor?: string;
  onSelect: (color: string | null) => void;
  onClose: () => void;
}) {
  useOccludes("transient", true);
  const { theme } = useTheme();
  const shellServers = useShellServers();
  const containerRef = useRef<HTMLDivElement>(null);
  const chrome = deriveUIColors(theme.palette, theme.category).bgChrome;
  const selected = resolveHostColor(selectedColor);
  const used = useMemo(
    () => usedShellHostCells(isShell() ? shellServers : []),
    [shellServers],
  );

  useEffect(() => {
    const escape = (event: KeyboardEvent) => {
      if (event.key !== "Escape") return;
      event.preventDefault();
      event.stopPropagation();
      onClose();
    };
    const outside = (event: MouseEvent) => {
      if (containerRef.current && !containerRef.current.contains(event.target as Node)) onClose();
    };
    document.addEventListener("keydown", escape, true);
    const timer = setTimeout(() => document.addEventListener("mousedown", outside), 0);
    return () => {
      clearTimeout(timer);
      document.removeEventListener("keydown", escape, true);
      document.removeEventListener("mousedown", outside);
    };
  }, [onClose]);

  return (
    <div
      ref={containerRef}
      role="group"
      aria-label="Host color picker"
      className="z-50 w-[190px] border border-border bg-bg-primary p-1.5"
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
    </div>
  );
}
