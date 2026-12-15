import { useState, useCallback, useRef, useEffect } from "react";
import { UNCOLORED_SELECTED_KEY, type RowTint } from "@/themes";
import { isExternalServer, isInfraServer, DAEMON_SERVER, type ServerInfo } from "@/api/client";
import { ExternalGlyph, ShieldGlyph } from "@/components/top-bar-icons";
import { useIsMobile } from "@/hooks/use-is-mobile";
import { useCoarsePointer } from "@/hooks/use-coarse-pointer";
import { useServerReorder, type ServerTileDragProps } from "@/hooks/use-server-reorder";
import { useToast } from "@/components/toast";
import { WaitingBadge } from "@/components/waiting-badge";
import { FlairOverlay } from "@/components/flair-overlay";
import { useRowFlyout } from "./row-flyout-card";
import { ServerCardContent } from "./server-card";
import { AnchoredSwatchPopover } from "./anchored-popover";
import { AnchoredAgentPresetChooser } from "./agent-preset-chooser";

export type WorkFilterBarProps = {
  servers: ServerInfo[];
  /** Currently selected workspace names; empty when `isAll` is true. */
  selectedWorkspaces: readonly string[];
  /** True when the filter is showing all workspaces (`All` chip active). */
  isAll: boolean;
  /** server name → color value descriptor ("4" / "1+3"). */
  serverColors: Record<string, string>;
  /** server name → flair token (universal set). */
  serverFlairs?: Record<string, string>;
  /** server name → count of waiting windows. */
  waitingCounts?: Map<string, number>;
  rowTints?: Map<string, RowTint>;
  /** Contrast-adjusted full-saturation border color per color value. */
  rowBorders?: Map<string, string>;
  onSelectAll: () => void;
  onToggleWorkspace: (name: string) => void;
  onServerColorChange?: (server: string, color: string | null) => void;
  onCreateSession?: (server: string) => void;
  onKillServer?: (name: string) => void;
  onToggleServerProtect?: (server: string, next: boolean) => void;
  onClearServerAgentPreset?: (server: string) => void;
  onSetServerAgentPreset?: (server: string, name: string | null) => void;
};

/**
 * Headerless collapsible workspace filter strip mounted inside the `WORK`
 * section directly beneath its header. Desktop renders single-line auto-width
 * flex-wrap chips; mobile renders a horizontal scrollable strip.
 */
export function WorkFilterBar({
  servers,
  selectedWorkspaces,
  isAll,
  serverColors,
  serverFlairs,
  waitingCounts,
  rowTints,
  rowBorders,
  onSelectAll,
  onToggleWorkspace,
  onServerColorChange,
  onCreateSession,
  onKillServer,
  onToggleServerProtect,
  onClearServerAgentPreset,
  onSetServerAgentPreset,
}: WorkFilterBarProps) {
  const isMobile = useIsMobile();
  const activeChipRef = useRef<HTMLButtonElement>(null);
  const { addToast } = useToast();
  const { orderedServers, getTileProps, isDragging, draggingName } = useServerReorder(servers, addToast);

  const selectedSet = new Set(selectedWorkspaces);
  const firstSelected = selectedWorkspaces[0] ?? null;

  useEffect(() => {
    const el = activeChipRef.current;
    if (!el || typeof el.scrollIntoView !== "function") return;
    el.scrollIntoView({ block: "nearest", inline: "nearest" });
  }, [firstSelected]);

  if (servers.length === 0) return null;

  const totalWindows = servers.reduce((sum, s) => sum + (s.windowCount ?? 0), 0);

  return (
    <div
      data-testid="work-filter-bar"
      className="px-1.5 py-1.5 border-b border-border bg-bg-inset/50 shrink-0"
    >
      <div
        role="group"
        aria-label="Workspace filter"
        className={
          isMobile
            ? "flex flex-nowrap items-center gap-1 overflow-x-auto overflow-y-hidden"
            : "flex flex-wrap items-center gap-1 max-h-[140px] overflow-y-auto overflow-x-hidden"
        }
        style={isMobile ? { scrollSnapType: "x mandatory" } : undefined}
      >
        {/* Leading All chip */}
        <button
          type="button"
          data-testid="work-filter-all"
          aria-pressed={isAll}
          onClick={onSelectAll}
          style={isMobile ? { scrollSnapAlign: "start" } : undefined}
          className={`relative flex items-stretch shrink-0 max-w-full rounded-[3px] border overflow-hidden transition-colors cursor-pointer font-mono min-h-[22px] coarse:min-h-[32px] ${
            isAll
              ? "border-accent-green/60 bg-accent-green/15 text-text-primary"
              : "border-border text-text-secondary hover:border-text-secondary hover:text-text-primary hover:bg-bg-chrome-raised"
          }`}
        >
          <span
            aria-hidden="true"
            className={`w-0.5 self-stretch shrink-0 ${isAll ? "bg-accent-green" : "bg-transparent"}`}
          />
          <span className="flex items-center gap-1 px-1.5 py-0.5 text-[10.5px] leading-[14px]">
            <span className="font-medium">All</span>
            <span className="text-[9.5px] leading-none text-text-secondary tabular-nums">
              {totalWindows}
            </span>
          </span>
        </button>

        {orderedServers.map((info) => {
          const { name, sessionCount, windowCount } = info;
          const color = serverColors[name];
          const tint = color != null && rowTints ? rowTints.get(color) ?? null : null;
          const uncoloredSelectedTint = rowTints?.get(UNCOLORED_SELECTED_KEY) ?? null;
          const isSelected = selectedSet.has(name);
          const stripeBg = !isSelected
            ? "transparent"
            : color != null && rowBorders
            ? rowBorders.get(color) ?? "var(--color-border)"
            : rowBorders
            ? rowBorders.get(UNCOLORED_SELECTED_KEY) ?? "var(--color-border)"
            : "var(--color-border)";
          const external = isExternalServer(info);
          const hatchStripe = external && color == null && isSelected ? "var(--color-border)" : undefined;
          return (
            <WorkspaceChip
              key={name}
              name={name}
              sessionCount={sessionCount}
              windowCount={windowCount ?? 0}
              color={color}
              waitingCount={waitingCounts?.get(name) ?? 0}
              tint={tint}
              uncoloredSelectedTint={uncoloredSelectedTint}
              stripeBg={stripeBg}
              hatchStripe={hatchStripe}
              flair={serverFlairs?.[name]}
              flairColor={color != null && rowBorders ? rowBorders.get(color) : undefined}
              isSelected={isSelected}
              isMobile={isMobile}
              isProtected={name === DAEMON_SERVER || info.protected === true}
              isExternal={external}
              dragProps={getTileProps(name)}
              isDragSource={isDragging && draggingName === name}
              chipRef={name === firstSelected ? activeChipRef : undefined}
              onClick={() => onToggleWorkspace(name)}
              onServerColorChange={onServerColorChange}
              onCreateSession={onCreateSession}
              onKillServer={onKillServer}
              onToggleServerProtect={onToggleServerProtect}
              agentPreset={info.agent_preset}
              onClearServerAgentPreset={onClearServerAgentPreset}
              onSetServerAgentPreset={onSetServerAgentPreset}
            />
          );
        })}
      </div>
    </div>
  );
}

type WorkspaceChipProps = {
  name: string;
  sessionCount: number;
  windowCount: number;
  color?: string;
  waitingCount: number;
  tint: RowTint | null;
  uncoloredSelectedTint: RowTint | null;
  stripeBg: string;
  hatchStripe?: string;
  isProtected: boolean;
  isExternal: boolean;
  flair?: string;
  flairColor?: string;
  isSelected: boolean;
  isMobile: boolean;
  dragProps: ServerTileDragProps;
  isDragSource: boolean;
  chipRef?: React.Ref<HTMLButtonElement>;
  onClick: () => void;
  onServerColorChange?: (server: string, color: string | null) => void;
  onCreateSession?: (server: string) => void;
  onKillServer?: (name: string) => void;
  onToggleServerProtect?: (server: string, next: boolean) => void;
  agentPreset?: string;
  onClearServerAgentPreset?: (server: string) => void;
  onSetServerAgentPreset?: (server: string, name: string | null) => void;
};

function WorkspaceChip({
  name,
  sessionCount,
  windowCount,
  color,
  waitingCount,
  tint,
  uncoloredSelectedTint,
  stripeBg,
  hatchStripe,
  isProtected,
  isExternal,
  flair,
  flairColor,
  isSelected,
  isMobile,
  dragProps,
  isDragSource,
  chipRef,
  onClick,
  onServerColorChange,
  onCreateSession,
  onKillServer,
  onToggleServerProtect,
  agentPreset,
  onClearServerAgentPreset,
  onSetServerAgentPreset,
}: WorkspaceChipProps) {
  const bodyBg = isSelected
    ? tint?.selected ?? uncoloredSelectedTint?.selected
    : tint?.base;
  const uncoloredHoverClass = !tint && !isSelected ? "hover:bg-bg-chrome-raised" : "";
  const nameClass = isInfraServer(name) || isExternal ? "text-text-secondary" : "text-text-primary";

  const coarse = useCoarsePointer();
  const [showColorPicker, setShowColorPicker] = useState(false);
  const [showPresetChooser, setShowPresetChooser] = useState(false);
  const chipAnchorRef = useRef<HTMLElement | null>(null);
  const flyout = useRowFlyout({
    suppressed: coarse || showColorPicker || showPresetChooser,
    edgeAnchor: true,
    content: ({ close }) => (
      <ServerCardContent
        server={name}
        sessionCount={sessionCount}
        external={isExternal}
        serverProtected={isProtected}
        agentPreset={agentPreset}
        onManageAgentPreset={close}
        onClearAgentPreset={onClearServerAgentPreset ? () => onClearServerAgentPreset(name) : undefined}
        onAgentPresetAction={
          onSetServerAgentPreset
            ? () => {
                close();
                setShowPresetChooser(true);
              }
            : undefined
        }
        onToggleProtect={
          onToggleServerProtect ? () => onToggleServerProtect(name, !isProtected) : undefined
        }
        onChangeColorAction={
          onServerColorChange
            ? () => {
                close();
                setShowColorPicker(true);
              }
            : undefined
        }
        onCreateSession={name === DAEMON_SERVER ? undefined : onCreateSession}
        onKillServer={onKillServer}
      />
    ),
  });

  const setChipRefs = useCallback(
    (node: HTMLElement | null) => {
      flyout.setReference(node);
      chipAnchorRef.current = node;
    },
    [flyout.setReference],
  );

  return (
    <div
      className={`relative shrink-0 max-w-full${isDragSource ? " opacity-50" : ""}`}
      style={{ scrollSnapAlign: isMobile ? "start" : undefined }}
      ref={setChipRefs}
      {...flyout.referenceProps}
      draggable={dragProps.draggable}
      onDragStart={
        dragProps.onDragStart
          ? (e) => {
              flyout.close();
              dragProps.onDragStart!(e);
            }
          : undefined
      }
      onDragOver={dragProps.onDragOver}
      onDragEnd={dragProps.onDragEnd}
      onDrop={dragProps.onDrop}
    >
      <button
        ref={chipRef}
        type="button"
        onClick={() => {
          // Dismiss an open hover card on click so consecutive multi-select
          // chip clicks are never intercepted by edgeAnchor's safePolygon.
          flyout.close();
          onClick();
        }}
        aria-pressed={isSelected}
        data-testid={`work-filter-chip-${name}`}
        className={`relative flex items-stretch max-w-full text-left rounded-[3px] border overflow-hidden transition-colors cursor-pointer font-mono min-h-[22px] coarse:min-h-[32px] ${
          isSelected ? "border-text-primary/35" : "border-border hover:border-text-secondary"
        } ${uncoloredHoverClass}`}
        style={bodyBg ? { backgroundColor: bodyBg } : undefined}
      >
        <FlairOverlay flair={flair} hidden={isDragSource} color={flairColor} />
        {/* Left color stripe — 2px signature when selected */}
        <span
          aria-hidden="true"
          className="w-0.5 self-stretch shrink-0"
          style={
            hatchStripe
              ? { backgroundImage: `repeating-linear-gradient(45deg, ${hatchStripe} 0 2px, transparent 2px 5px)` }
              : { backgroundColor: stripeBg }
          }
        />
        <span className="flex items-center gap-1 px-1.5 py-0.5 min-w-0 text-[10.5px] leading-[14px]">
          {isProtected && (
            <span
              role="img"
              aria-label={`${name} is protected`}
              className="inline-flex shrink-0 text-text-secondary"
              data-testid={`shield-${name}`}
            >
              <ShieldGlyph />
            </span>
          )}
          {isExternal && (
            <span
              role="img"
              aria-label={`${name} is external`}
              className="inline-flex shrink-0 text-text-secondary"
              data-testid={`external-${name}`}
            >
              <ExternalGlyph />
            </span>
          )}
          <span className={`min-w-0 truncate font-medium ${nameClass}`}>{name}</span>
          {agentPreset && (
            <span
              data-testid="agent-preset-dot"
              aria-label={`agent preset: ${agentPreset}`}
              title={`agent preset: ${agentPreset}`}
              className="w-1 h-1 rounded-full bg-accent-bright shrink-0 opacity-85"
            />
          )}
          <WaitingBadge count={waitingCount} compact />
          <span className="text-[9.5px] leading-none text-text-secondary tabular-nums shrink-0">
            {windowCount}
          </span>
        </span>
      </button>

      {showColorPicker && onServerColorChange && (
        <AnchoredSwatchPopover
          anchorRef={chipAnchorRef}
          selectedColor={color}
          rowName={name}
          onSelect={(c) => onServerColorChange(name, c)}
          onClose={() => setShowColorPicker(false)}
        />
      )}
      <AnchoredAgentPresetChooser
        open={showPresetChooser && Boolean(onSetServerAgentPreset)}
        kind="Workspace"
        entityName={name}
        own={agentPreset}
        server={name}
        anchorRef={chipAnchorRef}
        onPick={(value) => onSetServerAgentPreset?.(name, value)}
        onClose={() => setShowPresetChooser(false)}
      />
      {flyout.card}
    </div>
  );
}
