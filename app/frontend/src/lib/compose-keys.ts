import { detectPlatform } from "./keybindings";

/**
 * Shared Enter-key policy for run-kit's compose text inputs — the compose
 * strip's two modes (normal terminal composition and selection broadcast) and
 * the quake terminal's docked compose all route Enter through this ONE
 * classifier, so it stays the single authority for every compose surface's
 * Enter policy (docs/specs/compose.md).
 *
 * Three documented chords across all surfaces, plus a silent submit alias:
 *   - Plain `Enter` = `"submit"` on all three surfaces (`"strip"`, `"quake"`,
 *     and `"broadcast"` — empty behavior lives at the call site: bare `\r` on
 *     visible panes, no-op on broadcast and non-terminal quake segments).
 *   - `Shift+Enter` = `"default"` (local newline `\n`) on all three surfaces.
 *   - `Alt+Enter` = `"insert"` (bracketed append without sending) on `"strip"`
 *     and `"quake"`, `"default"` (disabled/no-op) on `"broadcast"`.
 *   - `Cmd/Ctrl+Enter` (shift-less) = `"submit"` on all three surfaces as a
 *     silent alias of `Enter` so editor/form muscle memory never inserts a
 *     surprise newline.
 *
 * Shared invariants across all surfaces:
 *   - Shift+Cmd/Ctrl+Enter = `"default"` (unconsumed so it bubbles to global
 *     `zen-toggle`, ⇧⌘⏎ / ⇧Ctrl+⏎).
 *   - `isComposing === true` = `"default"` (IME candidate confirmation never
 *     transmits).
 */

/** What a keydown should do: submit (append + send), insert (append without
 * sending), or leave the textarea's native behavior (newline insertion)
 * untouched. */
export type ComposeEnterAction = "submit" | "insert" | "default";

/** Which compose surface is classifying the keydown. Required (no default) so
 * every caller declares its policy explicitly. */
export type ComposeSurface = "strip" | "broadcast" | "quake";

/** The subset of a keyboard event the classifier reads — structural so both
 * React synthetic events and plain objects (tests) satisfy it. */
export interface ComposeKeyInput {
  key: string;
  shiftKey: boolean;
  metaKey: boolean;
  ctrlKey: boolean;
  altKey: boolean;
  /** From `e.nativeEvent.isComposing` — an IME-composing Enter is never
   * intercepted. */
  isComposing: boolean;
}

/**
 * Classify an Enter keydown for a given surface. Precedence (first match
 * wins): non-Enter / IME-composing → default; meta/ctrl WITHOUT shift →
 * submit (silent Enter alias); meta/ctrl WITH shift → default (bubbles to
 * zen-toggle); alt (without meta/ctrl) → insert on strip/quake, default on
 * broadcast; shift → default (local newline); plain Enter → submit on all
 * surfaces.
 */
export function classifyComposeEnter(
  key: ComposeKeyInput,
  surface: ComposeSurface,
): ComposeEnterAction {
  if (key.key !== "Enter" || key.isComposing) return "default";
  if (key.metaKey || key.ctrlKey) return key.shiftKey ? "default" : "submit";
  if (key.altKey) return surface === "broadcast" ? "default" : "insert";
  if (key.shiftKey) return "default";
  return "submit";
}

/**
 * Platform-formatted keycap for the insert-without-sending chord (`⌥Enter` on
 * mac, `Alt+Enter` elsewhere) — used in tooltips and placeholder microcopy.
 */
export function composeInsertKeycap(): string {
  return detectPlatform() === "mac" ? "⌥Enter" : "Alt+Enter";
}

/**
 * Compact keycap pill rendered inside the Insert button (`⌥⏎` on mac, `Alt+⏎`
 * elsewhere).
 */
export function composeInsertPill(): string {
  return detectPlatform() === "mac" ? "⌥⏎" : "Alt+⏎";
}

/**
 * Compact keycap pill rendered inside the Send button (`⏎`).
 */
export function composeSubmitPill(): string {
  return "⏎";
}
