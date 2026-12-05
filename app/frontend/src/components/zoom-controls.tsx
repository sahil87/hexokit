import { controlClass } from "@/components/control";
import { Tip } from "@/components/tip";
import { PreferenceRow } from "@/components/text-setting-core";
import { detectPlatform, formatCombo } from "@/lib/keybindings";
import type { SettingsAddress } from "@/lib/settings-address";
import { canChangeShellZoom, changeShellZoom, isShell, shellInfo } from "@/lib/shell";

const CHROMIUM_ZOOM_BASE = 1.2;
// Keep the stepper limits aligned with the desktop preference clamp.
const APP_ZOOM_BOUNDS = { min: -7.5, max: 8.5 };
export const APP_ZOOM_PREF_KEY = "view.zoomLevel";

export function formatAppZoom(level: number): string {
  return `${Math.round(100 * CHROMIUM_ZOOM_BASE ** level)}%`;
}

export function appZoomChords() {
  const shell = shellInfo();
  // The Windows/Linux View menu items have no keyboard accelerators.
  if (shell && shell.platform !== "darwin") return;
  const platform = shell ? "mac" : detectPlatform();
  return {
    in: formatCombo({ code: "Equal", tier: "cmd" }, platform),
    out: formatCombo({ code: "Minus", tier: "cmd" }, platform).replace("-", "−"),
    reset: formatCombo({ code: "Digit0", tier: "cmd" }, platform),
  };
}

export function ZoomKeycaps({ chords }: { chords: readonly (string | undefined)[] }) {
  return (
    <span className="inline-flex shrink-0 items-center gap-1">
      {chords.map((chord) => chord && (
        <kbd key={chord} className="whitespace-nowrap rounded border border-border px-1 text-[10px]">
          {chord}
        </kbd>
      ))}
    </span>
  );
}

type ZoomAction = {
  label: string;
  tooltip?: string;
  chord?: string;
  run: () => void;
  disabled?: boolean;
};

export function ZoomStepper({ value, valueLabel, out, in: increase, reset }: {
  value: string;
  valueLabel?: string;
  out: ZoomAction;
  in: ZoomAction;
  reset?: ZoomAction;
}) {
  const stepClass = controlClass({ variant: "icon", glint: false, disabled: false, className: "shrink-0" });
  return (
    <div className="flex shrink-0 items-center gap-1.5">
      <Tip label={out.tooltip ?? out.label} kbd={out.chord}>
        <button type="button" tabIndex={reset ? undefined : -1} onClick={out.run} disabled={out.disabled} aria-label={out.label} className={stepClass}>−</button>
      </Tip>
      <span className="min-w-[4ch] select-none text-center text-xs tabular-nums text-text-primary" aria-live="polite" aria-label={valueLabel}>{value}</span>
      <Tip label={increase.tooltip ?? increase.label} kbd={increase.chord}>
        <button type="button" tabIndex={reset ? undefined : -1} onClick={increase.run} disabled={increase.disabled} aria-label={increase.label} className={stepClass}>+</button>
      </Tip>
      {reset && (
        <Tip label={reset.label} kbd={reset.chord}>
          <button type="button" aria-label={reset.label} onClick={reset.run} className="ml-1 px-2 py-1 border border-border rounded text-xs text-text-secondary hover:border-text-secondary hover:text-text-primary transition-colors">
            Reset
          </button>
        </Tip>
      )}
    </div>
  );
}

export function AppZoomStepper({ level, chords, reset = false }: {
  level: number | undefined;
  chords: ReturnType<typeof appZoomChords>;
  reset?: boolean;
}) {
  return (
    <ZoomStepper
      value={level === undefined ? "—" : formatAppZoom(level)}
      out={{ label: "Zoom out", chord: chords?.out, run: () => void changeShellZoom("out"), disabled: level !== undefined && level <= APP_ZOOM_BOUNDS.min }}
      in={{ label: "Zoom in", chord: chords?.in, run: () => void changeShellZoom("in"), disabled: level !== undefined && level >= APP_ZOOM_BOUNDS.max }}
      reset={reset ? { label: "Reset app zoom", chord: chords?.reset, run: () => void changeShellZoom("reset") } : undefined}
    />
  );
}

export function AppZoomPreference({ level, anchor }: { level: number | undefined; anchor?: SettingsAddress }) {
  const chords = appZoomChords();
  const keycaps = chords && <ZoomKeycaps chords={[chords.in, chords.out, chords.reset]} />;
  const editable = canChangeShellZoom();
  return (
    <PreferenceRow
      label="App zoom"
      anchor={anchor}
      scope={editable ? "app" : undefined}
      sublabel={editable ? <>Everything, terminals included{keycaps && <> · {keycaps}</>}</> : undefined}
    >
      {editable ? <AppZoomStepper level={level} chords={chords} reset /> : (
        <div className="flex flex-wrap items-center gap-1.5 text-xs text-text-secondary">
          <span>{isShell() ? "Use the View menu" : "Your browser controls this"}</span>
          {keycaps}
        </div>
      )}
    </PreferenceRow>
  );
}
