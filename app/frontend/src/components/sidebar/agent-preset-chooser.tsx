import { Fragment, useEffect, useId, useLayoutEffect, useMemo, useRef, useState, type RefObject } from "react";
import { createPortal } from "react-dom";
import { autoUpdate, flip, hide, offset, shift, useFloating } from "@floating-ui/react";
import type { FabAgentPreset } from "@/api/client";
import { useAgentPresetList } from "@/hooks/use-agent-preset-list";
import { useMachineAgentPresetInfo } from "@/hooks/use-machine-agent-preset-info";
import { useOccludes } from "@/hooks/use-occludes";
import { useSettingsDialog } from "@/contexts/settings-dialog-context";
import {
  buildAgentPresetChoices,
  loadGroupAgentPresets,
  NO_AGENT_PRESET,
  resolveAgentPreset,
  type AgentPresetChoice,
} from "@/lib/agent-presets";
import { useAnchoredPopoverPos } from "./anchored-popover";
import { agentPresetAddress } from "@/lib/settings-address";
import { controlClass } from "@/components/control";
import { GearIcon } from "./icons";

// Must match the container's `w-[min(320px,calc(100vw-8px))]` class.
const CHOOSER_MAX_WIDTH = 320;
const DESCRIPTION_DELAY_MS = 400;
const DESCRIPTION_GAP_PX = 8;
const POPOVER_EDGE_PX = 4;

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

function PresetDescriptionCard({ choice, row }: { choice: AgentPresetChoice; row: HTMLElement }) {
  const { refs, floatingStyles, middlewareData } = useFloating({
    elements: { reference: row },
    placement: "right-start",
    strategy: "fixed",
    whileElementsMounted: autoUpdate,
    middleware: [
      offset(DESCRIPTION_GAP_PX),
      flip({ padding: POPOVER_EDGE_PX, fallbackPlacements: ["left-start", "bottom-start", "top-start"] }),
      shift({ padding: POPOVER_EDGE_PX }),
      hide(),
    ],
  });
  return createPortal(
    <div
      ref={refs.setFloating}
      aria-hidden="true"
      data-testid="preset-description-card"
      className="pointer-events-none z-[101] w-[min(260px,calc(100vw-8px))] border border-border bg-bg-card px-3 py-2 text-xs shadow-[2px_2px_0_rgba(0,0,0,.4)]"
      style={{ ...floatingStyles, visibility: middlewareData.hide?.referenceHidden ? "hidden" : undefined }}
    >
      <p className="font-medium text-text-primary">{choice.label}</p>
      <p className="mt-1 break-words text-text-secondary">{choice.description}</p>
    </div>,
    document.body,
  );
}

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
  const descriptionId = useId();
  const descriptionTimer = useRef<ReturnType<typeof setTimeout> | undefined>(undefined);
  const [hoveredKey, setHoveredKey] = useState<string>();
  const [describedFocus, setDescribedFocus] = useState<string>();

  useEffect(() => () => clearTimeout(descriptionTimer.current), []);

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
      choiceRefs.current[index]?.focus();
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

  const descriptionIndex = choices.findIndex((choice) => choiceKey(choice) === (hoveredKey ?? describedFocus));
  const describedChoice = choices[descriptionIndex];
  const descriptionRow = choiceRefs.current[descriptionIndex];

  return (
    <div
      ref={containerRef}
      className="z-50 flex w-[min(320px,calc(100vw-8px))] flex-col border border-border bg-bg-primary text-xs shadow-[3px_3px_0_rgba(0,0,0,.35)]"
      style={{ maxHeight }}
      onKeyDown={(event) => {
        if (event.key !== "," || event.altKey || event.ctrlKey || event.metaKey || event.shiftKey) return;
        event.preventDefault();
        event.stopPropagation();
        managePresets();
      }}
    >
      <div className="flex shrink-0 items-center gap-2 border-b border-border px-2 py-1.5 font-medium">
        <span className="shrink-0 text-text-secondary">Agent preset · {kind}</span>
        <span className="min-w-0 flex-1 truncate" title={entityName}>{entityName}</span>
        <button
          type="button"
          aria-label="Manage presets"
          onClick={managePresets}
          className={controlClass({ variant: "icon", className: "shrink-0" })}
        >
          <GearIcon />
        </button>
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
            clearTimeout(descriptionTimer.current);
            setHoveredKey(undefined);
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
          setDescribedFocus(undefined);
          if (!(event.relatedTarget instanceof Node) || !event.currentTarget.contains(event.relatedTarget)) {
            hadFocusRef.current = false;
          }
        }}
        className="min-h-0 overflow-y-auto bg-bg-inset"
      >
        {choices.map((choice, index) => (
          <Fragment key={choiceKey(choice)}>
            {choice.group && choice.group !== choices[index - 1]?.group && (
              <div role="presentation" className="px-2 pb-0.5 pt-2 text-[10px] uppercase tracking-wider text-text-secondary">
                {choice.group}
              </div>
            )}
            {choice.value === NO_AGENT_PRESET && <div role="presentation" className="mt-1 border-t border-border" />}
            <button
              ref={(node) => {
                choiceRefs.current[index] = node;
              }}
              type="button"
              role="radio"
              aria-checked={choice.checked}
              aria-describedby={choice.description ? `${descriptionId}-${choice.value}` : undefined}
              tabIndex={index === activeIndex ? 0 : -1}
              onFocus={(event) => {
                hadFocusRef.current = true;
                focusedKeyRef.current = choiceKey(choice);
                setActiveIndex(index);
                if (event.currentTarget.matches(":focus-visible")) setDescribedFocus(choiceKey(choice));
              }}
              onPointerEnter={(event) => {
                if (event.pointerType === "touch") return;
                descriptionTimer.current = setTimeout(() => setHoveredKey(choiceKey(choice)), DESCRIPTION_DELAY_MS);
              }}
              onPointerLeave={() => {
                clearTimeout(descriptionTimer.current);
                setHoveredKey(undefined);
              }}
              onClick={() => pick(index)}
              className={`flex min-h-[32px] w-full items-center gap-1.5 border-l-2 px-2 py-1.5 text-left text-text-primary hover:bg-[color-mix(in_srgb,var(--color-text-primary)_8%,transparent)] hover:border-l-accent-green focus:border-l-accent-green focus:outline-none coarse:min-h-[36px] ${choice.checked ? "border-l-accent-green" : "border-l-transparent"}`}
            >
              <span aria-hidden="true" className={`w-[2ch] shrink-0 ${choice.checked ? "text-accent-green" : "text-text-secondary"}`}>
                {choice.checked ? "●" : "○"}
              </span>
              <span className="min-w-0 flex-1 truncate">{choice.label}</span>
              {choice.hint && <span className="max-w-[72%] shrink-0 truncate text-[11px] text-text-secondary" title={choice.hint}>{choice.hint}</span>}
              {choice.description && (
                <span hidden id={`${descriptionId}-${choice.value}`}>
                  {choice.description}
                </span>
              )}
            </button>
          </Fragment>
        ))}
      </div>
      <div className="shrink-0 border-t border-border">
        <button
          type="button"
          onClick={managePresets}
          className="flex w-full items-center justify-between px-2 py-1.5 text-left text-[11px] text-text-secondary hover:bg-bg-inset hover:text-text-primary coarse:min-h-[36px]"
        >
          Manage presets…
          <kbd aria-hidden="true" className="rounded border border-border px-1">,</kbd>
        </button>
        <div className="px-2 pb-1.5 text-[11px] text-text-secondary">
          Applies to tabs created from now on. Running tabs keep theirs.
        </div>
      </div>
      {describedChoice?.description && descriptionRow && <PresetDescriptionCard choice={describedChoice} row={descriptionRow} />}
    </div>
  );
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
