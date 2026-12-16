import { ModifierHintBadge } from "@/components/modifier-hint-badge";
import { Tip } from "@/components/tip";
import { PopOutGlyph, ClosePaneBoxedGlyph, SplitHorizontalGlyph, SplitVerticalGlyph } from "@/components/top-bar-icons";
import { useActionChord } from "@/hooks/use-action-chord";
import { useModifierHint } from "@/hooks/use-modifier-hints";

/** Verb button chrome: fixed-size boxed buttons — 24×24 (WCAG 2.2 SC 2.5.8
 *  target minimum), 26×26 on coarse pointers (the Control primitive's `icon`
 *  variant fixed-size
 *  precedent: rendered size must not drift with content) — visible at rest at
 *  FULL opacity in `text-text-secondary` (contrast-passing over `bg-bg-card`
 *  in both themes; a rest-state alpha dim compounds against the ground and
 *  fails SC 1.4.11, so muted looks must be solid tokens tuned ≥3:1 per theme,
 *  never opacity). Hover gives an inset background + `text-text-primary`.
 *  Decomposed so latched verbs compose BASE + the ring-inset arm with NO
 *  competing hover utility (the Control primitive's `toggle` variant swaps the
 *  REST out):
 *
 *  - `VERB_BUTTON_BASE` — geometry, radius, transition. No color tokens.
 *  - `VERB_BUTTON_CLASS` — the default composition (base + hover) used by
 *    every plain verb. */
export const VERB_BUTTON_BASE =
  "inline-flex shrink-0 items-center justify-center h-[24px] w-[24px] coarse:h-[26px] coarse:w-[26px] rounded transition-colors";
export const VERB_BUTTON_CLASS = `${VERB_BUTTON_BASE} hover:bg-bg-card`;

export function PaneSegment({ onSplit, onClose }: {
  onSplit: (horizontal: boolean) => void;
  onClose: () => void;
}) {
  const splitHChord = useActionChord("split-horizontal");
  const splitVChord = useActionChord("split-vertical");
  const splitHHint = useModifierHint("split-horizontal");
  const splitVHint = useModifierHint("split-vertical");
  return (
    <div
      data-testid="pane-segment"
      data-no-tile-drag
      className="inline-flex shrink-0 items-center rounded border border-border h-[24px] coarse:h-[28px] [&_button]:h-[22px] [&_button]:w-[24px] coarse:[&_button]:h-[26px] coarse:[&_button]:w-[26px]"
    >
      <Tip label="Split pane horizontally" kbd={splitHChord}>
        <button
          type="button"
          aria-label="Split pane horizontally"
          onClick={() => onSplit(true)}
          className={`relative ${VERB_BUTTON_CLASS} hover:text-text-primary`}
        >
          <SplitHorizontalGlyph />
          <ModifierHintBadge label={splitHHint} />
        </button>
      </Tip>
      <Tip label="Split pane vertically" kbd={splitVChord}>
        <button
          type="button"
          aria-label="Split pane vertically"
          onClick={() => onSplit(false)}
          className={`relative ${VERB_BUTTON_CLASS} hover:text-text-primary`}
        >
          <SplitVerticalGlyph />
          <ModifierHintBadge label={splitVHint} />
        </button>
      </Tip>
      <Tip label="Close pane — kills the tmux pane">
        <button
          type="button"
          aria-label="Close pane"
          onClick={onClose}
          className={`${VERB_BUTTON_CLASS} hover:text-signal-red`}
        >
          <ClosePaneBoxedGlyph />
        </button>
      </Tip>
    </div>
  );
}

export function PopOutButton({ label, onClick }: { label: string; onClick: () => void }) {
  return (
    <Tip label={`Pop out ${label}`}>
      <button
        type="button"
        aria-label={`Pop out ${label}`}
        onClick={onClick}
        className={`${VERB_BUTTON_CLASS} hover:text-text-primary`}
      >
        <PopOutGlyph />
      </button>
    </Tip>
  );
}
