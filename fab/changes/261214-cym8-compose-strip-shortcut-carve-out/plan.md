# Plan: Carve Out Docked Compose Strip from `shouldSuppressChord`

**Change**: 261214-cym8-compose-strip-shortcut-carve-out
**Intake**: `intake.md`

## Requirements

### Keyboard & Input Gating: Docked Compose Strip Carve-Out

#### R1: Docked Compose strip does not suppress keyboard shortcuts
`shouldSuppressChord(target)` in `app/frontend/src/lib/keybindings.ts` SHALL return `false` when `target` is inside `[data-compose-strip]` (mirroring the existing `.xterm` carve-out), so all enabled registry bindings (including `window-fix-name-operator` `⌘E`, `rename-window` `⇧⌘E`, `kill-window` `⌘W`, `fork-window` `⌘B`, `split-horizontal` `⌘\`, and user-defined macros) fire while the docked Compose strip `<textarea>` owns focus.

- **GIVEN** the docked Compose strip `<textarea>` (inside `[data-compose-strip]`) is focused on a terminal route
- **WHEN** the user presses a non-`ignoreInputs` keyboard shortcut such as `⌘E` (`window-fix-name-operator`) or `⇧⌘E` (`rename-window`) or a bound user macro
- **THEN** `shouldSuppressChord` returns `false` and `useKeybindingDispatch` invokes the matching handler
- **AND** Compose's own textarea key handlers (`Enter`, `Shift+Enter`, `Alt+Enter`, `Esc`, bare `↑`/`↓`, `Ctrl+*` readline) and native Edit chords (`⌘A`/`⌘C`/`⌘V`/`⌘X`/`⌘Z`) continue working unchanged

#### R2: Real form inputs and overlay inputs remain suppressed
`shouldSuppressChord(target)` SHALL continue returning `true` for `<input>`, `<textarea>`, and `contentEditable` elements that are outside both `.xterm` and `[data-compose-strip]` — including Settings inputs, Dialog fields, Command Palette search, Web URL/find bars, inline tab rename `<input>`, `OperatorNoteComposer`, and the Quake drawer's docked compose `<textarea>` (`quake-terminal.tsx`).

- **GIVEN** focus is inside an `<input>`, `<textarea>`, or `contentEditable` element that is not a descendant of `.xterm` or `[data-compose-strip]` (e.g., the inline tab rename `<input>` or Quake drawer compose `<textarea>`)
- **WHEN** the user presses a non-`ignoreInputs` shortcut such as `⌘E` (`window-fix-name-operator`)
- **THEN** `shouldSuppressChord` returns `true` and `useKeybindingDispatch` does NOT invoke the non-`ignoreInputs` handler
- **AND** `ignoreInputs: true` bindings (such as `⌘K`, `⌘J`, `⌘S`, `⌘/`) continue to fire as before

#### R3: `focusIsEngaged` stays decoupled from `shouldSuppressChord`
`focusIsEngaged(active)` in `app/frontend/src/lib/keybindings.ts` SHALL check editability via a shared internal `isEditableElement(el)` helper rather than delegating to `shouldSuppressChord(active)`, so a focused `<textarea>` inside `[data-compose-strip]` STILL evaluates as engaged (`true`) and the restore router never steals focus away from a user typing in Compose.

- **GIVEN** the docked Compose strip `<textarea>` inside `[data-compose-strip]` is the active element
- **WHEN** `focusIsEngaged(activeElement)` is called
- **THEN** it returns `true` even though `shouldSuppressChord(activeElement)` returns `false`

#### R4: Board-scoped `⌘[` / `⌘]` precedence holds inside docked Compose
On a board route with the docked Compose strip focused, board-scoped bindings (`board-cycle-prev`, `board-cycle-next`) SHALL NOT be suppressed by `shouldSuppressChord`, so they take precedence over lower-priority global `ignoreInputs` bindings (`go-back`, `go-forward`) on shared combos rather than yielding to browser history.

- **GIVEN** a board route mounts handlers for both `board-cycle-prev` (scope `board`, no `ignoreInputs`) and `go-back` (scope `global`, `ignoreInputs: true`) sharing a combo
- **WHEN** the chord is pressed while focus is inside `[data-compose-strip]`
- **THEN** `board-cycle-prev` fires and `go-back` does not
- **AND** when the same chord is pressed inside a plain `<input>` outside `[data-compose-strip]`, `board-cycle-prev` remains suppressed and yields to `go-back`

### Non-Goals

- Changing or removing existing `ignoreInputs: true` flags on chrome, navigation, or tab-launcher bindings — those still punch through real form inputs (URL bar, find bars, Quake drawer, palette).
- Carving out the Quake drawer's compose `<textarea>` (`quake-terminal.tsx`) — Quake is an overlay targeting the operator, so background tab shortcuts must stay suppressed there.
- Changing any backend, desktop-shell (`app/desktop/src/`), API, or CLI code.

### Design Decisions

#### Docked Compose strip is carved out of `shouldSuppressChord`, decoupled from `focusIsEngaged`
**Decision**: Extract an internal `isEditableElement(el)` helper in `app/frontend/src/lib/keybindings.ts`, add `target.closest("[data-compose-strip]") != null` as a second carve-out beside `.xterm` in `shouldSuppressChord`, and point `focusIsEngaged` at `isEditableElement(active)` instead of `shouldSuppressChord(active)`.
**Why**: On desktop, the docked Compose strip is on by default and receives first-visit focus as the primary terminal input surface, peer to `.xterm`. Requiring per-binding `ignoreInputs: true` meant every newly added shortcut (`⌘E`, `⇧⌘E`, `⌘B`, `⌘N`, etc.) and every user-defined macro silently failed in Compose while `ignoreInputs` also over-punched through real form fields (Settings, Dialogs, inline rename, Quake). Decoupling `focusIsEngaged` via `isEditableElement` eliminates the earlier concern that a compose carve-out would break restore-router engagement checks.
**Rejected**: Adding `ignoreInputs: true` to individual bindings (opt-in whitelist that regresses on every new shortcut, leaves user macros broken, and requires ad-hoc `!externalModalOpen` guards to re-block dialogs/inputs); carving out the Quake drawer compose as well (Quake is an overlay targeting the operator, so tab chords should not act on the background tab).
*Introduced by*: 261214-cym8-compose-strip-shortcut-carve-out

## Tasks

### Phase 2: Core Implementation

- [x] T001 Extract internal `isEditableElement(el)` helper, carve out `[data-compose-strip]` in `shouldSuppressChord`, and decouple `focusIsEngaged` to call `isEditableElement` in `app/frontend/src/lib/keybindings.ts` (updating JSDoc comments to match) <!-- R1 --> <!-- R2 --> <!-- R3 -->

### Phase 3: Verification & Tests

- [x] T002 Add unit tests in `app/frontend/src/lib/keybindings.test.ts` and `app/frontend/src/hooks/use-keybinding-dispatch.test.ts` covering `[data-compose-strip]` shortcut dispatch (including `window-fix-name-operator`, `rename-window`, and macros), plain-input/non-strip textarea suppression, `focusIsEngaged` returning `true` for Compose, and board-scoped `board-cycle-prev` winning over `go-back` inside `[data-compose-strip]` <!-- R1 --> <!-- R2 --> <!-- R3 --> <!-- R4 -->
- [x] T003 Add Playwright E2E test (with JSDoc `Proves:` and `Steps:` intent comment) in `app/frontend/tests/e2e/shortcut-registry.spec.ts` verifying `⌘E` (`window-fix-name-operator`) and `⇧⌘E` (`rename-window`) fire from the focused docked Compose strip `<textarea>` and that `⌘E` stays suppressed inside the inline tab rename `<input>` <!-- R1 --> <!-- R2 -->
- [x] T004 Add Playwright demo spec `app/frontend/tests/demo/compose-strip-shortcuts.demo.ts` exercising `⌘E` and `⇧⌘E` while Compose is focused for `just demo compose-strip-shortcuts --before` PR evidence <!-- R1 --> <!-- R2 -->

## Acceptance

### Functional Completeness

- [x] A-001 R1: `shouldSuppressChord` returns `false` for a `<textarea>` inside `[data-compose-strip]`, allowing non-`ignoreInputs` bindings (including `⌘E`, `⇧⌘E`, `⌘B`, macros) to dispatch while Compose is focused
- [x] A-002 R2: `shouldSuppressChord` returns `true` for `<input>`, `<textarea>`, and `contentEditable` elements outside `.xterm` and `[data-compose-strip]` (including inline rename `<input>` and Quake drawer compose `<textarea>`)
- [x] A-003 R3: `focusIsEngaged` returns `true` for a `<textarea>` inside `[data-compose-strip]` via the decoupled `isEditableElement` helper
- [x] A-004 R4: On a board route with focus inside `[data-compose-strip]`, board-scoped `board-cycle-prev`/`board-cycle-next` fires over global `go-back`/`go-forward`, while plain `<input>` focus still yields to `go-back`/`go-forward`

### Behavioral Correctness

- [x] A-005 R1: Existing Compose strip editing keys (`Enter`, `Shift+Enter`, `Alt+Enter`, `Esc`, readline `Ctrl+*`) and existing `ignoreInputs` shortcuts continue to pass all frontend unit and E2E tests

### Scenario Coverage

- [x] A-006 R1: Unit tests in `app/frontend/src/lib/keybindings.test.ts` and `app/frontend/src/hooks/use-keybinding-dispatch.test.ts` cover R1–R4 and pass via `just test-frontend`
- [x] A-007 R2: Playwright E2E test in `app/frontend/tests/e2e/shortcut-registry.spec.ts` verifies `⌘E` and `⇧⌘E` from focused Compose strip and suppression inside inline rename `<input>`, passing via `just pw test shortcut-registry`
- [x] A-008 R1: Demo spec `app/frontend/tests/demo/compose-strip-shortcuts.demo.ts` runs cleanly via `just demo`

### Edge Cases & Error Handling

- [x] A-009 R2: Non-element / `null` targets continue returning `false` from `shouldSuppressChord` and `focusIsEngaged`; `contentEditable = "true"` fallback continues working in jsdom

### Code Quality

- [x] A-010 Pattern consistency: New code and JSDoc comments in `app/frontend/src/lib/keybindings.ts` match surrounding conventions; comments state invariants/contracts without narrating history or citing change IDs / PR numbers
- [x] A-011 No unnecessary duplication: Editability logic is factored into a single `isEditableElement` helper shared by `shouldSuppressChord` and `focusIsEngaged`
- [x] A-012 Test intent comments: New Playwright `test()` in `app/frontend/tests/e2e/shortcut-registry.spec.ts` carries a JSDoc block with **Proves:** and **Steps:** per Constitution § Test Intent Comments
- [x] A-013 Typecheck & verification: `cd app/frontend && npx tsc --noEmit`, `just test-frontend`, and targeted E2E tests pass

## Notes

- Check items as you review: `- [x]`
- All acceptance items must pass before `/fab-continue` (hydrate)
- If an item is not applicable, mark checked and prefix with **N/A**: `- [x] A-NNN **N/A**: {reason}`

## Deletion Candidates

- `app/frontend/tests/e2e/macro-riff-bindings.spec.ts:126-131` (`leaveTextInput` and its three call sites at lines 203, 286, 337) — existed only to blur the docked compose strip textarea after closing Settings because macro chords were previously suppressed there by `shouldSuppressChord`; with `[data-compose-strip]` carved out, macro chords now fire directly from Compose.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Place the new Playwright E2E test in `app/frontend/tests/e2e/shortcut-registry.spec.ts` under a dedicated `test.describe` that opts Compose back on via `seedComposeStrip(page, true)` | `shortcut-registry.spec.ts` already owns shortcut-registry E2E coverage and has the macOS spoof + backend mock helpers (`spoofMacPlatform`, `mockBackend`) | S:85 R:95 A:95 D:90 |
| 2 | Certain | Use `data-compose-strip` as the DOM marker for `shouldSuppressChord` | `data-compose-strip` is already documented and tested as the production DOM marker on `ComposeStrip`'s root container (`compose-strip.tsx` lines 291 & 1413) | S:95 R:95 A:95 D:95 |

2 assumptions (2 certain, 0 confident, 0 tentative).
