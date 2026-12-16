/**
 * Pure model for tier-aware modifier-hold keycap hints:
 * holding a pure modifier chord (`⌘`, `⌥⌘`, `⇧⌘`, `⌃` on macOS; `⇧Ctrl`, `Alt`
 * on Win/Linux) for `MODIFIER_HINT_DELAY_MS` lights up matching visible chrome
 * controls with their single-key completion badge (e.g. `S`, `[`, `]`, `1`–`4`,
 * `\`, `;`, `,`, `J`, `T·D·N`) — unified with the Host Squares hold digits.
 */

import type { BindingPlatform, BindingTier, EffectiveBinding } from "./keybindings";

/** Deliberate-hold threshold (ms) — long enough that everyday `⌘C`/`⌘V`/`⌘T`/`⌘Tab`
 *  never flashes, short enough to feel responsive when pausing to inspect chords. */
export const MODIFIER_HINT_DELAY_MS = 320;

/** Held modifier tier: the four SPA binding tiers plus Win/Linux `alt` (which
 *  drives desktop-shell Host Squares `Alt+1–9`). */
export type HeldModifierTier = BindingTier | "alt";

const MODIFIER_CODES = new Set([
  "MetaLeft",
  "MetaRight",
  "ControlLeft",
  "ControlRight",
  "ShiftLeft",
  "ShiftRight",
  "AltLeft",
  "AltRight",
]);

const MODIFIER_KEYS = new Set(["Meta", "Control", "Shift", "Alt", "AltGraph"]);

/** True when a keyboard event represents a modifier key itself (not a letter/digit/symbol). */
export function isModifierOnlyKey(e: { code?: string; key?: string }): boolean {
  if (e.code && MODIFIER_CODES.has(e.code)) return true;
  if (e.key && MODIFIER_KEYS.has(e.key)) return true;
  return false;
}

/**
 * Classify which modifier tier is currently held on a keyboard event, or `null`
 * when no pure hint tier is held.
 */
export function classifyHeldModifier(
  e: { metaKey: boolean; ctrlKey: boolean; shiftKey: boolean; altKey: boolean },
  platform: BindingPlatform,
): HeldModifierTier | null {
  if (platform === "mac") {
    if (e.metaKey && !e.ctrlKey && !e.altKey && !e.shiftKey) return "cmd";
    if (e.metaKey && e.altKey && !e.ctrlKey && !e.shiftKey) return "optcmd";
    if (e.metaKey && e.shiftKey && !e.ctrlKey && !e.altKey) return "shifted";
    if (e.ctrlKey && !e.metaKey && !e.altKey && !e.shiftKey) return "ctrl";
    return null;
  }
  if (e.ctrlKey && e.shiftKey && !e.altKey && !e.metaKey) return "shifted";
  if (e.altKey && !e.ctrlKey && !e.shiftKey && !e.metaKey) return "alt";
  if (e.ctrlKey && !e.shiftKey && !e.altKey && !e.metaKey) return "ctrl";
  return null;
}

const CODE_LABELS: Record<string, string> = {
  BracketLeft: "[",
  BracketRight: "]",
  Backslash: "\\",
  Semicolon: ";",
  Comma: ",",
  Slash: "/",
  Backquote: "`",
  Minus: "−",
  Equal: "=",
  Enter: "⏎",
  ArrowUp: "↑",
  ArrowDown: "↓",
  ArrowLeft: "←",
  ArrowRight: "→",
};

/**
 * Compact single-key completion label for a `KeyboardEvent.code` (just the key
 * to press next, since the modifier is already held).
 */
export function completionKeyLabel(code: string): string {
  if (!code) return "";
  if (code.startsWith("Key") && code.length === 4) return code.slice(3).toUpperCase();
  if (code.startsWith("Digit") && code.length === 6) return code.slice(5);
  return CODE_LABELS[code] ?? code;
}

/**
 * Resolve the completion badge for one binding given the currently active held
 * modifier tier, or `null` when the binding is disabled or belongs to another tier.
 */
export function modifierHintForBinding(
  binding: EffectiveBinding | undefined,
  heldTier: HeldModifierTier | null,
): string | null {
  if (!heldTier || !binding || !binding.enabled || !binding.code) return null;
  if (binding.tier !== heldTier) return null;
  const label = completionKeyLabel(binding.code);
  return label || null;
}

/**
 * True when the held modifier tier matches the desktop-shell Host Squares
 * switch chord (`⌘` on macOS, `Alt` on Win/Linux).
 */
export function isHostSquareHintTier(
  heldTier: HeldModifierTier | null,
  platform: string,
): boolean {
  if (!heldTier) return false;
  return platform === "darwin" ? heldTier === "cmd" : heldTier === "alt";
}
