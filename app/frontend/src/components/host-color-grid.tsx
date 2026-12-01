import { useEffect, useRef, useState } from "react";
import {
  HOST_COLOR_CELLS,
  HOST_COLOR_HUES,
  HOST_COLOR_STEPS,
  hostColorCell,
  hostColorInk,
  hostColorOutline,
  type HostCellUse,
  type HostColorCell,
} from "@/lib/host-colors";

const GRID_CELLS = HOST_COLOR_STEPS.flatMap(({ step }) =>
  HOST_COLOR_HUES.map((hue) => hostColorCell(`${hue}-${step}`)!),
);
const NONE_INDEX = GRID_CELLS.length;

export function HostColorGrid({
  selected,
  onSelect,
  used = new Map(),
  chrome,
  compact = false,
  autoFocus = false,
}: {
  selected: HostColorCell | null;
  onSelect: (cell: HostColorCell | null) => void;
  used?: ReadonlyMap<string, HostCellUse>;
  chrome: string;
  compact?: boolean;
  autoFocus?: boolean;
}) {
  const selectedIndex = selected === null ? NONE_INDEX : GRID_CELLS.findIndex((cell) => cell.value === selected.value);
  const [focusIndex, setFocusIndex] = useState(selectedIndex < 0 ? 0 : selectedIndex);
  const refs = useRef<(HTMLButtonElement | null)[]>([]);
  const cellHeight = compact ? "h-[18px] coarse:h-[28px]" : "h-[22px] coarse:h-[32px]";
  const cellWidth = compact ? "w-[18px] coarse:w-[28px]" : "w-[22px] coarse:w-[32px]";

  useEffect(() => {
    if (autoFocus) refs.current[focusIndex]?.focus();
    // Mount-only: popovers seat focus on their opening selection.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  const focus = (index: number) => {
    setFocusIndex(index);
    refs.current[index]?.focus();
  };

  const onKeyDown = (event: React.KeyboardEvent, index: number) => {
    let next: number | null = null;
    if (index < NONE_INDEX) {
      const rowStart = Math.floor(index / HOST_COLOR_HUES.length) * HOST_COLOR_HUES.length;
      if (event.key === "ArrowRight") next = Math.min(index + 1, rowStart + HOST_COLOR_HUES.length - 1);
      if (event.key === "ArrowLeft") next = Math.max(index - 1, rowStart);
    }
    if (event.key === "ArrowUp") next = Math.max(0, index - HOST_COLOR_HUES.length);
    if (event.key === "ArrowDown") next = Math.min(NONE_INDEX, index + HOST_COLOR_HUES.length);
    if (event.key === "Home") next = 0;
    if (event.key === "End") next = NONE_INDEX;
    if (next === null) return;
    event.preventDefault();
    focus(next);
  };

  const button = (cell: HostColorCell | null, index: number) => {
    const isSelected = cell === null ? selected === null : selected?.value === cell.value;
    const usedBy = cell === null ? undefined : used.get(cell.value);
    const name = cell === null
      ? "None"
      : `${cell.hue}, ${cell.stepName}${usedBy ? `, used by ${usedBy.names.join(", ")}` : ""}`;
    const digit = usedBy?.digits.find((value) => value !== null) ?? "";
    return (
      <button
        key={cell?.value ?? "none"}
        ref={(element) => { refs.current[index] = element; }}
        type="button"
        role="radio"
        aria-checked={isSelected}
        aria-label={name}
        data-color-value={cell?.value ?? ""}
        tabIndex={focusIndex === index ? 0 : -1}
        onFocus={() => setFocusIndex(index)}
        onKeyDown={(event) => onKeyDown(event, index)}
        onClick={() => {
          setFocusIndex(index);
          onSelect(cell);
        }}
        className={`${cellHeight} ${cell === null ? "w-auto px-1.5" : cellWidth} flex shrink-0 items-center justify-center text-[9px] font-bold leading-none ${
          cell === null ? "border border-border text-[10px] font-normal text-text-secondary" : ""
        }`}
        style={{
          ...(cell === null ? {} : {
            backgroundColor: cell.hex,
            color: hostColorInk(cell.hex),
            boxShadow: hostColorOutline(cell.hex, chrome) ?? undefined,
          }),
          outline: isSelected ? "2px solid var(--color-text-primary)" : undefined,
          outlineOffset: isSelected ? "1px" : undefined,
        }}
      >
        {cell === null ? "None" : digit}
      </button>
    );
  };

  return (
    <div className="min-w-0 max-w-full">
      <div
        role="radiogroup"
        aria-label="Host color"
        data-testid="host-color-grid"
        className="rk-band-scroll max-w-full"
      >
        <div className="grid w-max gap-[3px]" style={{ gridTemplateColumns: `repeat(${HOST_COLOR_HUES.length}, max-content)` }}>
          {GRID_CELLS.map((cell, index) => button(cell, index))}
        </div>
        <div className="mt-2">{button(null, NONE_INDEX)}</div>
      </div>
      <span className="sr-only">{HOST_COLOR_CELLS.length} fixed host colors</span>
    </div>
  );
}
