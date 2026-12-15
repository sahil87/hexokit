# Intake: Carve Out Docked Compose Strip from `shouldSuppressChord`

**Change**: 261214-cym8-compose-strip-shortcut-carve-out
**Created**: 2026-12-14

## Origin

> "Cmd+E doesn't work when the Compose box is activated. Is that correct behaviour?"
> Followed by discussion of Option 1 (per-binding `ignoreInputs: true` whitelist) vs Option 2 (carving out `[data-compose-strip]` from `shouldSuppressChord`, decoupled from `focusIsEngaged`). User confirmed Option 2, including keeping the Quake drawer compose suppressed and letting board `⌘[`/`⌘]` cycle panes consistently while Compose is focused, and requested `/fab-proceed`.

Conversational origin from `/fab-discuss`.

## Why

1. **The pain point**: On desktop, the docked Compose strip (`ComposeStrip`) is enabled by default and receives first-visit focus via the restore router — it is the primary resting input surface of a tab, peer to `.xterm`. Yet `shouldSuppressChord(target)` in `app/frontend/src/lib/keybindings.ts` only carves out `.xterm`, treating the Compose strip's `<textarea>` like a form field. As a result, every non-`ignoreInputs` keyboard shortcut — 21 builtin bindings (`⌘E` Fix tab name, `⇧⌘E` Rename tab, `⌘W` Close tab, `⌘B`/`⇧⌘B` Fork, `⌘\`/`⇧⌘\` Split pane, `⌘N` New workspace, `⇧⌘T` Reopen closed tab, `⌥⌘T` New group, `⇧⌘A` Next waiting agent, `⇧⌘H` Focus host squares, `⌘;` Cycle layout, `⌃\`` Focus hop, board `⌘[`/`⌘]`) **plus every user-defined macro** — silently fails whenever Compose is focused.
2. **Consequence of not fixing or continuing with per-binding `ignoreInputs: true`**: Adding `ignoreInputs: true` binding-by-binding is an opt-in whitelist that continually regresses whenever new shortcuts are added (e.g., `#1348` added `⌘E`/`⇧⌘E`/`⌘B`/`⇧⌘B`/`⌘N` without it) and cannot help user macros (`macroToBinding` does not set `ignoreInputs`). Worse, `ignoreInputs: true` punches through *every* text input in the app (Settings fields, Dialogs, Command Palette search, URL bar, inline tab rename), forcing ad-hoc `!externalModalOpen` guards in `app.tsx` to re-suppress chords in overlays.
3. **Why a `[data-compose-strip]` carve-out in `shouldSuppressChord` over alternatives**: Treating `[data-compose-strip]` like `.xterm` flips Compose to allow-by-default for all registry shortcuts and user macros while keeping real form inputs (Settings, Dialogs, Palette search, URL bar, inline rename, operator note composer, Quake drawer overlay) protected by `shouldSuppressChord`. Extracting an internal `isEditableElement(el)` helper decouples `focusIsEngaged()` from `shouldSuppressChord()`, addressing the concern that previously motivated rejecting a compose carve-out (keeping the restore router's engaged-focus check intact for a focused Compose textarea).

## What Changes

### 1. Decouple `isEditableElement` and carve out `[data-compose-strip]` in `shouldSuppressChord` (`app/frontend/src/lib/keybindings.ts`)

Extract a module-private helper `isEditableElement(el: HTMLElement): boolean` that checks `el.tagName === "INPUT" || el.tagName === "TEXTAREA" || el.isContentEditable || el.contentEditable === "true"`.

Update `shouldSuppressChord(target: EventTarget | null): boolean`:

```ts
function isEditableElement(el: HTMLElement): boolean {
  const tag = el.tagName;
  if (tag === "INPUT" || tag === "TEXTAREA") return true;
  // `isContentEditable` is the browser truth; fall back to the attribute value
  // (`"true"` / `""`) since jsdom does not implement the getter.
  return el.isContentEditable || el.contentEditable === "true";
}

export function shouldSuppressChord(target: EventTarget | null): boolean {
  if (!(target instanceof HTMLElement)) return false;
  if (target.closest(".xterm") != null) return false;
  if (target.closest("[data-compose-strip]") != null) return false;
  return isEditableElement(target);
}
```

Update `focusIsEngaged(active: Element | null): boolean` to call `isEditableElement(active)` instead of `shouldSuppressChord(active)`:

```ts
export function focusIsEngaged(active: Element | null): boolean {
  if (!(active instanceof HTMLElement)) return false;
  if (active === document.body) return false;
  if (active.tagName === "IFRAME") return true;
  if (active.closest(".xterm") != null) return true;
  if (active.closest('[role="dialog"], [aria-modal="true"], [role="menu"], [role="listbox"]') != null) return true;
  return isEditableElement(active);
}
```

Key behavioral invariants preserved and changed:
- **Docked Compose strip (`[data-compose-strip]`)**: `shouldSuppressChord` returns `false`, so all enabled registry bindings (including `⌘E`, `⇧⌘E`, `⌘W`, `⌘B`, `⌘\`, `⌘N`, `⇧⌘A`, `⌘;`, `⌃\``, macros, etc.) fire normally when the docked Compose `<textarea>` is focused. Compose's own textarea keydown handlers (`Enter`/`Shift+Enter`/`Alt+Enter`, `Esc`, bare `↑/↓`, `Ctrl+*` readline) still run first on the textarea and call `preventDefault()` as before; native Edit chords (`⌘A/C/V/X/Z`) are not in the registry and continue working natively.
- **Restore router engagement**: `focusIsEngaged(composeTextarea)` STILL returns `true` (because it delegates to `isEditableElement`, not `shouldSuppressChord`), so the restore router never steals focus away from a user typing in Compose.
- **Real form inputs stay suppressed**: Plain `<input>`, `<textarea>`, `contentEditable` outside `.xterm` and `[data-compose-strip]` — including Settings fields, Dialogs, Command Palette search, Web URL/find bars, inline tab rename input, `OperatorNoteComposer`, and the Quake drawer's docked compose (`quake-terminal.tsx`, which does NOT carry `data-compose-strip`) — still return `true` from `shouldSuppressChord`. Only `ignoreInputs: true` chrome toggles (`⌘K`, `⌘J`, `⌘S`, `⌘,`, `⌘/`, etc.) punch through those.
- **Board route `⌘[` / `⌘]` consistency**: Because `shouldSuppressChord` returns `false` inside `[data-compose-strip]`, `board-cycle-prev` / `board-cycle-next` (board-scoped) no longer yield to `go-back` / `go-forward` (global, `ignoreInputs`) when Compose is focused on a board — `⌘[` / `⌘]` consistently cycles board panes whether `.xterm` or Compose has focus.
- **Existing `ignoreInputs: true` flags on chrome/navigation/launcher bindings remain untouched**: Those bindings still need to punch through real form inputs (Command Palette, URL bar, find bars, Quake drawer compose, etc.) as before.

### 2. Unit & E2E Tests

- **`app/frontend/src/lib/keybindings.test.ts`**:
  - Add unit test in `describe("shouldSuppressChord ...")` verifying `shouldSuppressChord` returns `false` for a `<textarea>` inside `[data-compose-strip]`, while continuing to return `true` for plain `<input>`, `<textarea>` (e.g., Quake drawer or note composer), and `contentEditable`.
  - Add unit test in `describe("focusIsEngaged ...")` verifying `focusIsEngaged` STILL returns `true` for a `<textarea>` inside `[data-compose-strip]`.
- **`app/frontend/src/hooks/use-keybinding-dispatch.test.ts`**:
  - Add unit test verifying non-`ignoreInputs` bindings (such as `window-fix-name-operator` / `rename-window` / `fork-window` and a user macro) fire when the target is a `<textarea>` inside `[data-compose-strip]`, while still being suppressed on a plain `<textarea>` outside `[data-compose-strip]`.
  - Add unit test verifying board-scoped `board-cycle-prev` wins over global `go-back` when the target is inside `[data-compose-strip]`, while still yielding inside a plain `<input>`.
- **Playwright E2E (`app/frontend/tests/e2e/`)** + **`just demo` PR Evidence**:
  - Add an E2E test (with required JSDoc `Proves:` + `Steps:` intent comment per Constitution § Test Intent Comments) exercising a non-`ignoreInputs` shortcut (e.g. `rename-window` / `window-fix-name-operator` / `fork-window` or `kill-window`) while the docked Compose strip `<textarea>` is focused — verifying the shortcut fires from Compose and remains suppressed when a real form input (e.g., inline rename input or Settings input) is focused.
  - Add a demo spec under `app/frontend/tests/demo/` and record Before/After web UI evidence via `just demo <name> --before` (desktop + mobile if applicable; note keyboard shortcut is desktop fine-pointer focused, confirm desktop/mobile coverage per Constitution § PR Evidence).

### 3. Memory Documentation Updates

- **`docs/memory/hexokit/ui/keyboard-and-palette.md`**:
  - Update `shouldSuppressChord(target)` documentation to reflect BOTH carve-outs (`.xterm` and `[data-compose-strip]`) and the decoupled `focusIsEngaged` predicate.
  - Update the Board `⌘[`/`⌘]` precedence note (pane-cycle now holds inside `[data-compose-strip]` too; yielding applies only to real form inputs like plain `<input>` / `<textarea>` outside `.xterm` and `[data-compose-strip]`).
  - Update the Design Decision (`Navigation chords punch through text inputs via per-binding ignoreInputs, not a compose carve-out`) to reflect the present-truth design: `[data-compose-strip]` is carved out of `shouldSuppressChord` (while decoupled from `focusIsEngaged`), and `ignoreInputs` remains the mechanism for chrome/navigation chords that must punch through real form inputs and overlay inputs (like the Quake drawer, palette, URL bar, and find bars).

## Affected Memory

- `hexokit/ui/keyboard-and-palette`: (modify) Update `shouldSuppressChord`, `focusIsEngaged`, board `⌘[/]` input precedence, and the compose-carve-out design decision

## Impact

- `app/frontend/src/lib/keybindings.ts` — `shouldSuppressChord`, `focusIsEngaged`, new internal `isEditableElement` helper, JSDoc comments
- `app/frontend/src/lib/keybindings.test.ts` — unit tests for `[data-compose-strip]` carve-out and `focusIsEngaged` decoupling
- `app/frontend/src/hooks/use-keybinding-dispatch.test.ts` — unit tests for non-`ignoreInputs` bindings and board-scoped precedence inside `[data-compose-strip]` vs plain inputs
- `app/frontend/tests/e2e/` — Playwright e2e test verifying shortcut dispatch from focused Compose strip vs suppression in real inputs
- `app/frontend/tests/demo/` — Playwright demo spec for Before/After PR evidence (`just demo ... --before`)
- `docs/memory/hexokit/ui/keyboard-and-palette.md` — memory hydration

No backend, desktop-shell (`app/desktop/src/`), API, or CLI changes.

## Open Questions

None — all design points and edge cases were confirmed in discussion.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Carve out `[data-compose-strip]` in `shouldSuppressChord` alongside `.xterm` rather than whitelisting `ignoreInputs: true` per binding | Discussed — user explicitly chose Option 2 so all tab/workspace shortcuts (including `⌘E`, `⇧⌘E`, `⌘W`, `⌘B`, `⌘\`, etc.) and user macros work in Compose by default while real form inputs remain protected | S:95 R:95 A:95 D:95 |
| 2 | Certain | Decouple `focusIsEngaged` from `shouldSuppressChord` using an internal `isEditableElement` helper | Discussed — user confirmed the restore router must still treat a focused Compose textarea as engaged so it never steals focus | S:95 R:95 A:95 D:95 |
| 3 | Certain | Keep the Quake drawer compose (`quake-terminal.tsx`) suppressed (no `[data-compose-strip]` carve-out) | Discussed — user confirmed Quake is an overlay targeting the operator, so background tab chords like `⌘E`/`⌘W` should not fire while typing in Quake | S:90 R:95 A:95 D:95 |
| 4 | Certain | Allow board-scoped `⌘[`/`⌘]` (`board-cycle-prev`/`next`) to fire inside `[data-compose-strip]` rather than yielding to `go-back`/`go-forward` | Discussed — user confirmed consistent pane-cycling on board routes whether `.xterm` or Compose is focused | S:90 R:95 A:95 D:95 |
| 5 | Confident | Retain existing `ignoreInputs: true` flags on chrome/navigation/launcher bindings | Existing bindings (`⌘K`, `⌘J`, `⌘S`, `⌘1-4`, `⌘T`, `⌘D`, arrows, history, etc.) still need to punch through real form inputs (URL bar, find bars, Quake compose, palette) | S:75 R:95 A:90 D:90 |

5 assumptions (4 certain, 1 confident, 0 tentative, 0 unresolved).
