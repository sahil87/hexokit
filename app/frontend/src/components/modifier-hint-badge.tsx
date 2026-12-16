/**
 * Zero-layout-shift completion keycap overlay rendered inside `relative` chrome
 * controls while the user holds the control's modifier tier for ≥320 ms.
 */
export function ModifierHintBadge({
  label,
  className = "",
}: {
  label: string | null;
  className?: string;
}) {
  if (!label) return null;
  return (
    <span
      aria-hidden="true"
      data-testid="modifier-hint-badge"
      className={`pointer-events-none select-none absolute inset-0 z-20 flex items-center justify-center rounded-[inherit] bg-bg-primary/95 text-accent-green font-mono text-[10.5px] font-semibold tracking-tight ring-1 ring-inset ring-accent-green/70 ${className}`}
    >
      {label}
    </span>
  );
}
