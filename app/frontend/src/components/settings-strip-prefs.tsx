import { useRef } from "react";
import type { KeyboardEvent } from "react";
import { controlClass } from "@/components/control";
import { SETTINGS_TOGGLE_BASE } from "@/components/settings-controls";
import { PreferenceRow } from "@/components/text-setting-core";
import { useInstanceAccent } from "@/contexts/instance-accent-context";
import { useTheme } from "@/contexts/theme-context";
import type { StripPrefsState } from "@/hooks/use-strip-prefs";
import { hostColorOutline } from "@/lib/host-colors";
import { DEFAULT_STRIP_MOTION, STRIP_EFFECTS, STRIP_MOTIONS, stripLabelColor } from "@/lib/shell-strip";
import type { CssVarStyle, StripEffect, StripMotion } from "@/lib/shell-strip";
import { deriveUIColors } from "@/themes";
import { SETTINGS_PLACES } from "@/lib/settings-address";

const EFFECT_LABEL: Record<StripEffect, string> = {
  glow: "Glow",
  livery: "Livery",
  halftone: "Halftone",
  hex: "Hex mesh",
  scan: "Scanlines",
  edge: "Edge light",
  harlequin: "Harlequin",
  rays: "Rays",
  flat: "Flat",
};

const EFFECT_NOTE: Record<StripEffect, string> = {
  glow: "Radial light on the active square",
  livery: "Colour panel with a slanted cut",
  halftone: "Dot grids thinning outwards",
  hex: "Honeycomb fading from the square",
  scan: "Scanlines fading across",
  edge: "Light rising from the bottom edge",
  harlequin: "Diamond lattice in two tones",
  rays: "Light rays fanning from the square",
  flat: "Even fill across the band",
};

const MOTION_LABEL: Record<StripMotion, string> = {
  cut: "Cut",
  fade: "Fade",
  slide: "Slide",
  flash: "Flash",
  wipe: "Wipe",
};

const GLINT_HELP = "One highlight crosses the band on every switch. Works with any motion; off leaves the light's arrival bare.";

/** Sample light position/extent inside a preview card. */
const PREVIEW_AX_PX = 34;
const PREVIEW_DX_PX = 112;
const PREVIEW_SQUARE_COUNT = 3;
const PREVIEW_ACTIVE_INDEX = 1;
/** Colour a preview falls back to on a host with no color of its own. */
const PREVIEW_FALLBACK_COLOR = "#7d9afb";

function EffectCard({
  effect,
  selected,
  color,
  chrome,
  onSelect,
  cardRef,
}: {
  effect: StripEffect;
  selected: boolean;
  color: string;
  chrome: string;
  onSelect: () => void;
  cardRef: (el: HTMLButtonElement | null) => void;
}) {
  const style: CssVarStyle = {
    backgroundColor: chrome,
    color: stripLabelColor(chrome),
    "--rk-ax": `${PREVIEW_AX_PX}px`,
    "--rk-dx": `${PREVIEW_DX_PX}px`,
    "--rk-acc": color,
    "--rk-strip-bg": chrome,
  };
  return (
    <button
      ref={cardRef}
      type="button"
      aria-pressed={selected}
      aria-label={EFFECT_LABEL[effect]}
      data-effect={effect}
      onClick={onSelect}
      className={`flex flex-col gap-1 rounded border p-1.5 text-left transition-colors ${
        selected ? "border-text-primary" : "border-border hover:border-text-secondary"
      }`}
    >
      {/* The real treatment CSS, drawn at card size with this host's color. */}
      <span
        aria-hidden="true"
        className={`rk-strip rk-strip-fx-${effect} block h-7 w-full overflow-hidden rounded-sm`}
        style={style}
      >
        <span className="rk-strip-layer" />
        <span className="rk-strip-row flex items-center gap-[5px] px-2">
          {Array.from({ length: PREVIEW_SQUARE_COUNT }, (_, i) => {
            const active = i === PREVIEW_ACTIVE_INDEX;
            const squareStyle: CssVarStyle = { width: 10, height: 10 };
            if (active) {
              squareStyle.backgroundColor = color;
              const outline = hostColorOutline(color, chrome);
              if (outline !== null) squareStyle["--rk-sq-outline"] = outline;
            }
            return (
              <i
                key={i}
                className={`rk-strip-sq ${active ? "rk-strip-sq-on" : ""}`}
                style={squareStyle}
              />
            );
          })}
          <b className="rk-strip-nameplate ml-2 text-[9px]">host</b>
        </span>
      </span>
      <span className="text-xs text-text-primary">{EFFECT_LABEL[effect]}</span>
      <span className="text-[10px] leading-snug text-text-secondary">{EFFECT_NOTE[effect]}</span>
    </button>
  );
}

export function SettingsAppPrefs({ prefs }: { prefs: StripPrefsState }) {
  const { stripeHex } = useInstanceAccent();
  const { theme } = useTheme();
  const cardRefs = useRef<(HTMLButtonElement | null)[]>([]);

  const chrome = deriveUIColors(theme.palette, theme.category).bgChrome;

  // Roving arrow keys over the effect cards (Enter/Space select — native
  // button activation). Grid order is the DOM order, so ←/→ and ↑/↓ both step.
  function onCardKeyDown(e: KeyboardEvent<HTMLDivElement>) {
    const delta =
      e.key === "ArrowRight" || e.key === "ArrowDown" ? 1 : e.key === "ArrowLeft" || e.key === "ArrowUp" ? -1 : 0;
    if (delta === 0) return;
    const index = cardRefs.current.findIndex((el) => el === document.activeElement);
    if (index < 0) return;
    e.preventDefault();
    const next = Math.min(Math.max(index + delta, 0), STRIP_EFFECTS.length - 1);
    cardRefs.current[next]?.focus();
  }

  return (
    <>
      <PreferenceRow
        label="Host strip effect"
        sublabel="How the titlebar lights up for the active host."
        meta="strip.effect"
        scope="app"
        anchor={SETTINGS_PLACES.strip}
      >
        <div
          role="group"
          aria-label="Host strip effect"
          onKeyDown={onCardKeyDown}
          className="grid max-w-[600px] gap-2"
          style={{ gridTemplateColumns: "repeat(auto-fill, minmax(150px, 1fr))" }}
        >
          {STRIP_EFFECTS.map((effect, i) => (
            <EffectCard
              key={effect}
              effect={effect}
              selected={prefs.effect === effect}
              color={stripeHex ?? PREVIEW_FALLBACK_COLOR}
              chrome={chrome}
              onSelect={() => prefs.setEffect(effect)}
              cardRef={(el) => {
                cardRefs.current[i] = el;
              }}
            />
          ))}
        </div>
      </PreferenceRow>
      <PreferenceRow
        label="On switch"
        sublabel="Reduced motion always uses Cut, without the glint."
        meta="strip.motion"
        scope="app"
      >
        <div className="flex flex-wrap gap-1.5" role="group" aria-label="On switch">
          {STRIP_MOTIONS.map((motion) => (
            <button
              key={motion}
              type="button"
              onClick={() => prefs.setMotion(motion)}
              aria-pressed={prefs.motion === motion}
              aria-label={MOTION_LABEL[motion]}
              className={controlClass({
                variant: "toggle",
                base: SETTINGS_TOGGLE_BASE,
                pressed: prefs.motion === motion,
              })}
            >
              {MOTION_LABEL[motion]}
              {motion === DEFAULT_STRIP_MOTION && (
                <span className="ml-1 text-[9px] uppercase tracking-wide text-text-secondary">default</span>
              )}
            </button>
          ))}
        </div>
        <div className="mt-2">
          <div className="flex items-center gap-2">
            <input
              id="strip-glint"
              type="checkbox"
              checked={prefs.glint}
              onChange={(e) => prefs.setGlint(e.currentTarget.checked)}
              className="size-3.5 accent-[var(--color-accent)]"
            />
            {/* The "default on" tag sits outside the label so the checkbox's
                accessible name stays exactly "Glint highlight". */}
            <label htmlFor="strip-glint" className="text-xs text-text-primary">Glint highlight</label>
            <span className="text-[9px] uppercase tracking-wide text-text-secondary">default on</span>
          </div>
          <p className="text-[10px] leading-snug text-text-secondary mt-0.5">{GLINT_HELP}</p>
          <p className="text-[10px] font-mono text-text-secondary/70 mt-0.5">strip.glint</p>
        </div>
      </PreferenceRow>
    </>
  );
}
