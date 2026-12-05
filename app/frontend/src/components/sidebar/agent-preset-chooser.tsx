import { Fragment, useEffect, useId, useLayoutEffect, useMemo, useRef, useState, type RefObject } from "react";
import { createPortal } from "react-dom";
import type { FabAgentPreset } from "@/api/client";
import { useAgentPresetList } from "@/hooks/use-agent-preset-list";
import { useMachineAgentPresetInfo } from "@/hooks/use-machine-agent-preset-info";
import { useOccludes } from "@/hooks/use-occludes";
import { useSettingsDialog } from "@/contexts/settings-dialog-context";
import { GearIcon } from "@/components/sidebar/icons";
import { Tip } from "@/components/tip";
import {
  AGENT_PRESET_GROUP_LABEL,
  buildAgentPresetChoices,
  loadGroupAgentPresets,
  NO_AGENT_PRESET,
  resolveAgentPreset,
  type AgentPresetChoice,
} from "@/lib/agent-presets";
import { useAnchoredPopoverPos } from "./anchored-popover";
import { agentPresetAddress } from "@/lib/settings-address";

// Must match the container's `w-[min(320px,calc(100vw-8px))]` class.
const CHOOSER_MAX_WIDTH = 320;
/** Hover delay before the description card opens; keyboard focus opens it at once. */
const CARD_HOVER_DELAY_MS = 400;
const CARD_WIDTH_PX = 240;
const CARD_GAP_PX = 8;
const MANAGE_PRESETS_KEY = ",";

type AgentPresetChooserProps = {
  kind: "Group" | "Workspace" | "Tab";
  entityName: string;
  own?: string;
  /** The group's own preset — the rung under a tab. */
  group?: string;
  workspace?: string;
  server: string;
  session?: string;
  anchorRef: RefObject<HTMLElement | null>;
  onPick: (value: string | null) => void;
  onClose: () => void;
  maxHeight?: number;
  onHeightChange?: (height: number) => void;
};

const choiceKey = (choice: AgentPresetChoice) => choice.value ?? "\u0000inherit";

export function AgentPresetChooser({
  kind,
  entityName,
  own,
  group,
  workspace,
  server,
  session,
  anchorRef,
  onPick,
  onClose,
  maxHeight,
  onHeightChange,
}: AgentPresetChooserProps) {
  useOccludes("transient", true);
  const { openSettings } = useSettingsDialog();
  const heldList = useAgentPresetList(server, session);
  const machine = useMachineAgentPresetInfo();
  const [presets, setPresets] = useState<FabAgentPreset[] | undefined>(heldList);
  const [initialListSettled, setInitialListSettled] = useState(heldList !== undefined);
  const containerRef = useRef<HTMLDivElement>(null);
  const choiceRefs = useRef<Array<HTMLButtonElement | null>>([]);
  const didInitialFocusRef = useRef(false);
  const hadFocusRef = useRef(false);
  const focusedKeyRef = useRef<string | undefined>(undefined);
  const cardId = useId();
  const hoverTimerRef = useRef<ReturnType<typeof setTimeout> | undefined>(undefined);
  const [card, setCard] = useState<{ key: string; top: number } | undefined>();

  const close = () => {
    const anchor = anchorRef.current;
    const focusTarget = anchor?.matches("button, [tabindex]")
      ? anchor
      : anchor?.querySelector<HTMLElement>("button, [tabindex]");
    focusTarget?.focus({ preventScroll: true });
    onClose();
  };

  useLayoutEffect(() => {
    const element = containerRef.current;
    if (!element || !onHeightChange) return;
    const measure = () => onHeightChange(element.getBoundingClientRect().height);
    measure();
    if (typeof ResizeObserver === "undefined") return;
    const observer = new ResizeObserver(measure);
    observer.observe(element);
    return () => observer.disconnect();
  }, [onHeightChange]);

  useEffect(() => {
    if (heldList) {
      setPresets(heldList);
      setInitialListSettled(true);
    }
  }, [heldList]);

  useEffect(() => {
    if (!session) return;
    let cancelled = false;
    void loadGroupAgentPresets(server, session).then((list) => {
      if (!cancelled) {
        setPresets(list);
        setInitialListSettled(true);
      }
    });
    return () => {
      cancelled = true;
    };
  }, [server, session]);

  const inherited = resolveAgentPreset({ group, workspace, machineDefault: machine?.machineDefault });
  const choices = useMemo(
    () => buildAgentPresetChoices({ presets, own, inherited }),
    [presets, own, inherited.name, inherited.source],
  );
  const checkedIndex = choices.findIndex((choice) => choice.checked);
  const initialIndex = checkedIndex >= 0 ? checkedIndex : 0;
  const [activeIndex, setActiveIndex] = useState(initialIndex);
  const choiceSignature = choices.map((choice) => `${choiceKey(choice)}:${choice.checked}`).join("|");

  useEffect(() => {
    if (own && own !== "none" && !initialListSettled) return;
    if (didInitialFocusRef.current) {
      if (!hadFocusRef.current) return;
      const focusedIndex = choices.findIndex((choice) => choiceKey(choice) === focusedKeyRef.current);
      if (focusedIndex >= 0) {
        setActiveIndex(focusedIndex);
        return;
      }
    }
    const next = choices.findIndex((choice) => choice.checked);
    const index = next >= 0 ? next : 0;
    setActiveIndex(index);
    const timer = setTimeout(() => {
      choiceRefs.current[index]?.focus({ preventScroll: true });
      didInitialFocusRef.current = true;
    }, 0);
    return () => clearTimeout(timer);
    // Focus follows the opening choice, and a later list update only replaces
    // focus when its entry disappeared.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [choiceSignature, initialListSettled]);

  useEffect(() => {
    const timer = setTimeout(() => {
      const handleOutside = (event: MouseEvent) => {
        if (event.target instanceof Node && !containerRef.current?.contains(event.target)) close();
      };
      document.addEventListener("mousedown", handleOutside);
      outsideCleanup = () => document.removeEventListener("mousedown", handleOutside);
    }, 0);
    let outsideCleanup: (() => void) | undefined;
    return () => {
      clearTimeout(timer);
      outsideCleanup?.();
    };
  }, [onClose]);

  useEffect(() => {
    const handleEscape = (event: KeyboardEvent) => {
      if (event.key !== "Escape") return;
      event.preventDefault();
      event.stopPropagation();
      close();
    };
    document.addEventListener("keydown", handleEscape, true);
    return () => document.removeEventListener("keydown", handleEscape, true);
  }, [onClose]);

  useEffect(() => () => clearTimeout(hoverTimerRef.current), []);

  const showCard = (index: number, delayMs: number) => {
    clearTimeout(hoverTimerRef.current);
    const choice = choices[index];
    const row = choiceRefs.current[index];
    if (!choice?.description || !row) {
      setCard(undefined);
      return;
    }
    const reveal = () => setCard({ key: choiceKey(choice), top: row.getBoundingClientRect().top });
    if (delayMs === 0) reveal();
    else hoverTimerRef.current = setTimeout(reveal, delayMs);
  };

  const hideCard = (key?: string) => {
    clearTimeout(hoverTimerRef.current);
    setCard((current) => (key === undefined || current?.key === key ? undefined : current));
  };

  const pick = (index: number) => {
    const choice = choices[index];
    if (!choice) return;
    onPick(choice.value);
    close();
  };

  const managePresets = () => {
    const name = own && own !== NO_AGENT_PRESET ? own : inherited.name;
    close();
    openSettings(agentPresetAddress(name));
  };

  const cardChoice = card ? choices.find((choice) => choiceKey(choice) === card.key) : undefined;
  const cardPlacement = card && cardChoice?.description ? placeCard(containerRef.current, card.top) : undefined;
  const manageButton = (
    <Tip label="Manage presets" kbd={MANAGE_PRESETS_KEY}>
      <button
        type="button"
        aria-label="Manage presets"
        onClick={managePresets}
        className="ml-auto flex h-[28px] w-[28px] shrink-0 items-center justify-center rounded border border-border text-text-secondary hover:border-text-secondary hover:text-text-primary coarse:h-[36px] coarse:w-[36px]"
      >
        <GearIcon size={14} />
      </button>
    </Tip>
  );

  return (
    <div
      ref={containerRef}
      className="relative z-50 flex w-[min(320px,calc(100vw-8px))] flex-col border border-border bg-bg-primary text-xs shadow-[3px_3px_0_rgba(0,0,0,.35)]"
      style={{ maxHeight }}
      onKeyDown={(event) => {
        if (event.key !== MANAGE_PRESETS_KEY || event.ctrlKey || event.metaKey || event.altKey) return;
        event.preventDefault();
        event.stopPropagation();
        managePresets();
      }}
    >
      <div className="flex shrink-0 items-center gap-2 border-b border-border px-2 py-1.5 font-medium">
        <span className="min-w-0 flex-1 truncate">
          <span className="text-text-secondary">Agent preset · {kind} </span>
          {entityName}
        </span>
        {manageButton}
      </div>
      <div
        role="radiogroup"
        aria-label={`Agent preset for ${entityName}`}
        onKeyDown={(event) => {
          const focusedIndex = choiceRefs.current.findIndex((node) => node === document.activeElement);
          const currentIndex = focusedIndex >= 0 ? focusedIndex : activeIndex;
          if (event.key === "ArrowDown" || event.key === "ArrowUp") {
            event.preventDefault();
            event.stopPropagation();
            const delta = event.key === "ArrowDown" ? 1 : choices.length - 1;
            const next = (currentIndex + delta) % choices.length;
            setActiveIndex(next);
            choiceRefs.current[next]?.focus();
          } else if (event.key === "Enter" || event.key === " ") {
            event.preventDefault();
            event.stopPropagation();
            pick(currentIndex);
          }
        }}
        onBlur={(event) => {
          if (!(event.relatedTarget instanceof Node) || !event.currentTarget.contains(event.relatedTarget)) {
            hadFocusRef.current = false;
            hideCard();
          }
        }}
        className="min-h-0 flex-1 overflow-y-auto bg-bg-inset"
      >
        {choices.map((choice, index) => {
          const key = choiceKey(choice);
          const previous = choices[index - 1];
          const startsGroup = choice.group !== previous?.group;
          const groupLabel =
            startsGroup && (choice.group === "built-in" || choice.group === "repo" || choice.group === "custom")
              ? AGENT_PRESET_GROUP_LABEL[choice.group]
              : undefined;
          return (
            <Fragment key={key}>
              {groupLabel && (
                <div
                  role="presentation"
                  className="border-t border-border pb-0.5 pr-2 pt-2 pl-[calc(0.5rem+2ch+0.375rem)] text-[10px] uppercase tracking-widest text-text-secondary"
                >
                  {groupLabel}
                </div>
              )}
              <button
                ref={(node) => {
                  choiceRefs.current[index] = node;
                }}
                type="button"
                role="radio"
                aria-checked={choice.checked}
                aria-describedby={card?.key === key && choice.description ? cardId : undefined}
                tabIndex={index === activeIndex ? 0 : -1}
                onFocus={(event) => {
                  hadFocusRef.current = true;
                  focusedKeyRef.current = key;
                  setActiveIndex(index);
                  if (isKeyboardFocus(event.currentTarget)) showCard(index, 0);
                }}
                onMouseEnter={() => showCard(index, CARD_HOVER_DELAY_MS)}
                onMouseLeave={() => {
                  if (document.activeElement !== choiceRefs.current[index]) hideCard(key);
                  else clearTimeout(hoverTimerRef.current);
                }}
                onClick={() => pick(index)}
                className={`grid min-h-[32px] w-full grid-cols-[2ch_minmax(0,1fr)_auto] items-center gap-x-1.5 border-l-2 border-l-transparent px-2 py-1.5 text-left text-text-primary hover:bg-[color-mix(in_srgb,var(--color-text-primary)_8%,transparent)] hover:border-l-accent-green focus:border-l-accent-green focus:outline-none coarse:min-h-[36px] ${
                  choice.group === "none" ? "border-t border-t-border" : ""
                }`}
              >
                <span aria-hidden="true" className={choice.checked ? "text-accent-green" : "text-text-secondary"}>
                  {choice.checked ? "●" : "○"}
                </span>
                <span className="min-w-0 truncate">{choice.label}</span>
                {choice.hint && <span className="min-w-0 truncate text-[11px] text-text-secondary">{choice.hint}</span>}
              </button>
            </Fragment>
          );
        })}
      </div>
      <div className="shrink-0 border-t border-border bg-bg-card">
        <button
          type="button"
          onClick={managePresets}
          className="flex w-full items-center justify-between px-2 py-1.5 text-left text-[11px] text-text-secondary hover:bg-bg-inset hover:text-text-primary coarse:min-h-[36px]"
        >
          Manage presets…
          <kbd aria-hidden="true" className="rounded border border-border bg-bg-inset px-1.5 text-[10px] text-text-secondary">
            {MANAGE_PRESETS_KEY}
          </kbd>
        </button>
        <div className="px-2 pb-1.5 text-[11px] text-text-secondary">Applies to tabs created from now on.</div>
      </div>
      {cardChoice?.description && cardPlacement && (
        <div
          id={cardId}
          role="tooltip"
          style={cardPlacement}
          className="fixed z-50 border border-border bg-bg-card px-2.5 py-2 text-[11px] leading-relaxed text-text-secondary shadow-[2px_2px_0_rgba(0,0,0,.35)]"
        >
          <div className="mb-1 break-words text-text-primary">{cardChoice.label}</div>
          {cardChoice.description}
        </div>
      )}
    </div>
  );
}

/** Whether focus arrived by keyboard: a mouse-opened chooser focuses its checked
 *  choice programmatically and must not pop the card at once. Engines without
 *  `:focus-visible` read as keyboard so the card is never lost. */
function isKeyboardFocus(element: HTMLElement): boolean {
  try {
    return element.matches(":focus-visible");
  } catch {
    return true;
  }
}

/** Where the description card sits beside the chooser: right when it fits,
 *  else left, aligned to the row; null when neither side has room. */
function placeCard(container: HTMLElement | null, rowTop: number): { top: number; left: number; width: number } | undefined {
  if (!container) return undefined;
  const rect = container.getBoundingClientRect();
  const right = rect.right + CARD_GAP_PX;
  const left = rect.left - CARD_GAP_PX - CARD_WIDTH_PX;
  const x = right + CARD_WIDTH_PX <= window.innerWidth ? right : left >= 0 ? left : undefined;
  if (x === undefined) return undefined;
  return { top: Math.max(4, rowTop), left: x, width: CARD_WIDTH_PX };
}

export function AnchoredAgentPresetChooser({
  open,
  ...props
}: AgentPresetChooserProps & { open: boolean }) {
  const [measuredHeight, setMeasuredHeight] = useState<number>();
  const pos = useAnchoredPopoverPos(open, props.anchorRef, {
    width: CHOOSER_MAX_WIDTH,
    height: measuredHeight ?? 380,
  });

  useEffect(() => {
    if (!open) setMeasuredHeight(undefined);
  }, [open]);

  if (!open || !pos) return null;
  const maxHeight = Math.max(80, window.innerHeight - pos.top - 4);
  return createPortal(
    <div
      style={{
        position: "fixed",
        top: pos.top,
        left: pos.left,
        zIndex: 100,
      }}
    >
      <AgentPresetChooser {...props} maxHeight={maxHeight} onHeightChange={setMeasuredHeight} />
    </div>,
    document.body,
  );
}
