import type { ComponentType } from "react";
import { Tip } from "@/components/tip";
import { controlClass } from "@/components/control";
import { useSettingsDialog } from "@/contexts/settings-dialog-context";
import { useKeybindings } from "@/hooks/use-keybindings";
import { ModifierHintBadge } from "@/components/modifier-hint-badge";
import { useModifierHint } from "@/hooks/use-modifier-hints";
import { chordHintFor } from "@/lib/keybindings";
import {
  SIDEBAR_SECTIONS,
  useSidebarSectionVisible,
  type SidebarSection,
} from "@/hooks/use-sidebar-sections";
import {
  BoardsSectionIcon,
  GearIcon,
  HostSectionIcon,
  PaneSectionIcon,
} from "./icons";

const SECTION_ICONS: Record<SidebarSection, ComponentType<{ size?: number }>> = {
  boards: BoardsSectionIcon,
  pane: PaneSectionIcon,
  host: HostSectionIcon,
};

/**
 * Section-visibility & settings rail — `[ ⚙ Settings ··· ⊞ | ⬒ | 〽 ]`.
 * On desktop it renders in the bottom-left `sidebarRailWidth` slot of
 * `StatusBar` (`showSettings = true`); on mobile it renders at the bottom of
 * the drawer above `SidebarFooter` (`showSettings = false`, since `TopBar`
 * keeps its in-bar Settings gear on mobile). Toggling a segment flips the
 * section's persisted visibility boolean; Work has no rail toggle (its
 * workspace filter bar toggles from the Work header).
 */
export function SectionRail({
  showSettings = true,
  statusBarToggle,
  onToggleStatusBar,
}: {
  showSettings?: boolean;
  statusBarToggle?: "expand" | "collapse";
  onToggleStatusBar?: () => void;
}) {
  const { isOpen, openSettings, closeSettings } = useSettingsDialog();
  const { bindings, host } = useKeybindings();
  const chord = chordHintFor("settings-open", bindings, host.platform);
  const settingsHint = useModifierHint("settings-open");
  const showStatusBarButton = Boolean(statusBarToggle && onToggleStatusBar);

  return (
    <div
      data-testid="section-rail"
      className="flex items-center justify-between gap-1.5 w-full shrink-0"
    >
      {showSettings && (
        <Tip label="Settings" kbd={chord} placement="top">
          <button
            type="button"
            onClick={() => (isOpen ? closeSettings() : openSettings())}
            aria-label="Open settings"
            aria-pressed={isOpen}
            className={`relative ${controlClass({
              variant: "toggle",
              base: "inline-flex items-center gap-1 rounded border px-1.5 h-[22px] coarse:h-[30px] text-[11px] font-mono transition-colors shrink-0",
              rest: "border-border text-text-secondary hover:border-text-secondary hover:text-text-primary",
              pressed: isOpen,
            })}`}
          >
            <GearIcon size={12} />
            <span>Settings</span>
            <ModifierHintBadge label={settingsHint} />
          </button>
        </Tip>
      )}
      <div
        role="group"
        aria-label="Sidebar sections"
        className="ml-auto inline-flex items-stretch h-[22px] coarse:h-[30px] rounded border border-border shrink-0"
      >
        {SIDEBAR_SECTIONS.map((entry, idx) => (
          <SectionRailButton
            key={entry.section}
            entry={entry}
            isFirst={idx === 0}
            isLast={idx === SIDEBAR_SECTIONS.length - 1 && !showStatusBarButton}
          />
        ))}
        {showStatusBarButton && (
          <Tip
            label={statusBarToggle === "expand" ? "Expand status bar" : "Collapse status bar"}
            placement="top"
          >
            <button
              type="button"
              onClick={onToggleStatusBar}
              aria-label={statusBarToggle === "expand" ? "Expand status bar" : "Collapse status bar"}
              className={controlClass({
                variant: "toggle",
                base: "flex items-center justify-center w-[22px] h-[20px] coarse:w-[28px] coarse:h-[28px] border-l border-border rounded-r-[3px] p-0 text-[13px] leading-none transition-colors",
                rest: "text-accent-green hover:bg-bg-card",
                ringed: true,
              })}
            >
              <span aria-hidden="true">{statusBarToggle === "expand" ? "›" : "‹"}</span>
            </button>
          </Tip>
        )}
      </div>
    </div>
  );
}

function SectionRailButton({
  entry,
  isFirst,
  isLast,
}: {
  entry: (typeof SIDEBAR_SECTIONS)[number];
  isFirst: boolean;
  isLast: boolean;
}) {
  const [visible, setVisible] = useSidebarSectionVisible(entry.section);
  const Icon = SECTION_ICONS[entry.section];
  const cornerClass = `${isFirst ? "rounded-l-[3px]" : "border-l border-border"} ${isLast ? "rounded-r-[3px]" : ""}`;
  return (
    // Tier-1 Tip (fine pointers only — suppressed on coarse): the label names
    // what a CLICK does (state-flipping, the scope-chip pattern), so no
    // native `title` (never both); the aria-label stays state-stable.
    <Tip label={visible ? `Hide ${entry.label} section` : `Show ${entry.label} section`} placement="top">
      <button
        type="button"
        onClick={() => setVisible(!visible)}
        aria-label={`Toggle ${entry.label} section`}
        aria-pressed={visible}
        className={controlClass({
          variant: "toggle",
          base: `flex items-center justify-center w-[25px] h-[20px] coarse:w-[30px] coarse:h-[28px] p-0 transition-colors ${cornerClass}`,
          rest: "text-text-secondary hover:text-text-primary",
          ringed: true,
          pressed: visible,
        })}
      >
        <Icon />
      </button>
    </Tip>
  );
}
