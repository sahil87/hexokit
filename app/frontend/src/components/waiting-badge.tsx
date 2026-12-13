/**
 * Attention rollup badge (260706-y1ar; status-pyramid.md § Attention
 * Propagation). A small count chip surfacing how many windows/panes below this
 * surface are `waiting` (an agent blocked on a human). Rendered on the session
 * row, the Host server tile, and the board header. Renders NOTHING when the
 * count is 0 (attention badges are present only when they mean "something needs
 * you"), so callers can mount it unconditionally.
 *
 * Styling follows the existing count-chip vocabulary (session-tiles' fab-stage
 * chip: `text-xs px-1.5 py-0.5 rounded`) but in the signal yellow of the
 * waiting overlay — the same "yellow = an agent needs you now" glance language
 * the status-dot halo uses (semantic constant; value per-theme via
 * `--color-signal-yellow`). It is text, not
 * motion — the count is legible with color and the accessible label, never
 * color-only. No pulse here (the pulse lives on the per-window dot/seam); the
 * rollup is a quiet count.
 */
import { Tip } from "@/components/tip";

export function WaitingBadge({
  count,
  label,
  compact = false,
  onClick,
}: {
  count: number;
  label?: string;
  /** Compact variant for single-line workspace filter chips and Quiet Swatch
   *  tree headers so the rollup fits inside 22–24px rows without inflating height. */
  compact?: boolean;
  /**
   * Optional click affordance (260714-r7rq). When provided, the badge becomes a
   * button that navigates to the next waiting window within this surface's scope
   * (the caller supplies the navigation, reusing the `nextWaitingTarget`
   * semantics; the target renders its own stored layout). Mount
   * sites with no navigable context (e.g. the board header) pass none and keep
   * today's display-only, non-interactive behavior.
   */
  onClick?: () => void;
}) {
  if (count <= 0) return null;
  const resolvedLabel = label ?? `${count} agent${count === 1 ? "" : "s"} waiting for input`;
  const sizeClass = compact ? "text-[9.5px] px-1 py-px" : "text-xs px-1.5 py-0.5";
  const className =
    `shrink-0 ${sizeClass} leading-none rounded bg-signal-yellow/15 text-signal-yellow font-medium tabular-nums`;
  // Placement `right` — the sidebar-row tooltip convention (the badge's mount
  // sites are row/tile trailing chips); flip()/shift() handle tight edges.
  if (onClick) {
    // The old "— go to next waiting" title suffix becomes the dim modifier
    // note so the label stays inside the tier-1 one-line ≤40ch cap.
    return (
      <Tip label={resolvedLabel} note="click: next waiting" placement="right">
        <button
          type="button"
          data-testid="waiting-badge"
          className={`${className} rk-glint hover:bg-signal-yellow/25 transition-colors cursor-pointer`}
          aria-label={`${resolvedLabel} — go to next waiting`}
          onClick={(e) => {
            // Don't let the click bubble to a parent row/tile navigation.
            e.stopPropagation();
            onClick();
          }}
        >
          {count}
          <span aria-hidden="true">{"⚠"}</span>
        </button>
      </Tip>
    );
  }
  return (
    // Display-only variant: non-focusable span, hover-only tip (matches the
    // native-title behavior it replaces).
    <Tip label={resolvedLabel} placement="right">
      <span
        data-testid="waiting-badge"
        className={className}
        aria-label={resolvedLabel}
      >
        {count}
        <span aria-hidden="true">{"⚠"}</span>
      </span>
    </Tip>
  );
}
