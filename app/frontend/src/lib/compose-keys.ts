import { detectPlatform, formatCombo } from "./keybindings";

/**
 * Shared Enter-key policy for run-kit's compose text inputs — the compose
 * strip's two modes (normal terminal composition and selection broadcast) and
 * the quake terminal's docked compose all route Enter through this ONE
 * classifier, so it stays the single authority for every compose surface's
 * Enter policy (docs/specs/compose.md).
 *
 *   - `"strip"` & `"quake"` — plain Enter and Cmd/Ctrl+Enter = `"submit"`
 *     (append to terminal and send; on empty compose over a visible terminal
 *     pane, bare `\r`), Alt+Enter = `"insert"` (bracketed append without
 *     sending; desktop-only, empty = no-op), Shift+Enter = `"default"` (local
 *     newline `\n`).
 *   - `"broadcast"` — plain Enter = `"default"` (local newline), Alt+Enter =
 *     `"default"` (disabled/no-op — no single visible pane to stage into),
 *     Cmd/Ctrl+Enter = `"submit"` (sole send chord across selected agents).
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
 * submit; meta/ctrl WITH shift → default (bubbles to zen-toggle); alt (without
 * meta/ctrl) → insert on strip/quake, default on broadcast; shift → default
 * (local newline); plain Enter → submit on strip/quake, default on broadcast.
 */
export function classifyComposeEnter(
  key: ComposeKeyInput,
  surface: ComposeSurface,
): ComposeEnterAction {
  if (key.key !== "Enter" || key.isComposing) return "default";
  if (key.metaKey || key.ctrlKey) return key.shiftKey ? "default" : "submit";
  if (key.altKey) return surface === "broadcast" ? "default" : "insert";
  if (key.shiftKey) return "default";
  return surface === "broadcast" ? "default" : "submit";
}

/**
 * Platform-formatted keycap for the submit alias chord (`⌘Enter` on mac,
 * `Ctrl+Enter` elsewhere) — used in tooltips and placeholder microcopy.
 */
export function composeSubmitKeycap(): string {
  return formatCombo({ code: "Enter", tier: "cmd" }, detectPlatform());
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
