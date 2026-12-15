import { INPUT_FOCUS } from "./controls";

/** Shared height axis for Settings buttons, toggles, inputs, and selects:
 *  28px fine / 40px coarse (lockstep: --ctl-h-bar / --ctl-h-bar-coarse). */
export const SETTINGS_CONTROL_H = "h-[28px] coarse:h-[40px]";

/** Base geometry for Settings toggle buttons passed to `controlClass({ variant: "toggle", base, pressed })`. */
export const SETTINGS_TOGGLE_BASE = `inline-flex items-center justify-center gap-1.5 ${SETTINGS_CONTROL_H} px-2.5 border rounded text-xs leading-none transition-colors shrink-0`;

const SETTINGS_BUTTON_BASE = `inline-flex items-center justify-center gap-1.5 ${SETTINGS_CONTROL_H} px-2.5 border rounded text-xs leading-none transition-colors shrink-0 disabled:opacity-40 disabled:cursor-not-allowed ${INPUT_FOCUS}`;

/** Neutral bordered Settings action button (28px fine / 40px coarse). */
export const settingsButtonClass = `${SETTINGS_BUTTON_BASE} border-border text-text-secondary hover:border-text-secondary hover:text-text-primary disabled:hover:border-border disabled:hover:text-text-secondary`;

/** Primary accent bordered Settings action button (28px fine / 40px coarse). */
export const settingsPrimaryButtonClass = `${SETTINGS_BUTTON_BASE} border-accent text-accent hover:bg-accent/10 disabled:hover:bg-transparent`;

/** Destructive bordered Settings action button (28px fine / 40px coarse). */
export const settingsDangerButtonClass = `${SETTINGS_BUTTON_BASE} border-signal-red text-signal-red hover:bg-signal-red/10 disabled:hover:bg-transparent`;
