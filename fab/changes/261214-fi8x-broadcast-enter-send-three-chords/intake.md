# Intake: Unify Broadcast Enter=Send & Three-Chord Compose Contract

**Change**: 261214-fi8x-broadcast-enter-send-three-chords
**Created**: 2026-12-14

## Origin

> "In that multiselect compose box, why not just broadcast using simple Enter?"
> "Do 2. Se we have only 3 chords, and Cmd+Enter is an Enter alias."
> "update the spec also. Once done, send a PR"

Follow-up immediately after PR #1382 (`261214-v5x4-compose-enter-append-contract`) merged. Now that both the normal compose strip and the quake drawer use `Enter` = send and `Shift+Enter` = local newline, keeping selection broadcast (`broadcast`) as the lone exception where plain `Enter` inserts a newline creates unnecessary friction. The user chose to unify all three compose surfaces on a **3-chord contract** (`Enter` = send, `Shift+Enter` = local newline, `Alt+Enter` = append without sending on single-pane surfaces) while retaining `Cmd/Ctrl+Enter` as a silent `Enter` alias.

## Why

1. **Eliminate the last plain-Enter inconsistency**: Having plain `Enter` send in `strip` and `quake` but insert a newline in `broadcast` forces users to remember a hidden surface exception even though they already explicitly opted into broadcast via multi-select → Command Palette → `→ N selected` footer bar.
2. **Simpler mental model & cleaner UI**: Documenting only 3 chords (`Enter`, `Shift+Enter`, `Alt+Enter`) removes `"Enter / ⌘Enter"` tooltip clutter from `Send` buttons across `ComposeStrip` and `QuakeTerminal` while keeping `Cmd/Ctrl+Enter` working silently for muscle memory.
3. **Mobile broadcast parity**: Since plain `Enter` now sends in broadcast, `enterKeyHint` becomes `"send"` everywhere and the coarse-pointer `⏎` local-newline chip becomes available in broadcast mode too.

## What Changes

### 1. Product Spec (`docs/specs/compose.md`, `docs/specs/index.md`)
- Update `docs/specs/compose.md`:
  - Core Mental Model table lists the **3 chords** (`Enter`, `Shift+Enter`, `Alt+Enter`) and notes `Cmd+Enter` / `Ctrl+Enter` as a silent alias of `Enter` (preserving `Shift+Cmd/Ctrl+Enter` → `zen-toggle`).
  - Surface Contract table updates Selection Broadcast (`broadcast`): `Enter` = send to all selected (empty = no-op, text required), `Shift+Enter` = local `\n`, `Alt+Enter` = disabled/no-op, `Cmd/Ctrl+Enter` = silent alias of `Enter`.
  - On-Screen Affordances updates desktop **Send** tooltip/pill to `Enter` (`⏎`) and notes mobile `⏎` newline chip also renders in broadcast.
- Update `docs/specs/index.md` Compose Box row description to reflect the 3-chord contract.

### 2. Shared Enter-Key Classifier (`app/frontend/src/lib/compose-keys.ts`, `app/frontend/src/lib/compose-keys.test.ts`)
- In `classifyComposeEnter(key, surface)`:
  - Plain `Enter` returns `"submit"` on **all three surfaces** (`"strip"`, `"quake"`, AND `"broadcast"`).
  - Shift-less `Cmd/Ctrl+Enter` remains `"submit"` on all three surfaces (silent alias of `Enter`).
  - `Shift+Cmd/Ctrl+Enter` remains `"default"` (unconsumed, bubbles to `zen-toggle`).
  - `Alt+Enter` returns `"insert"` on `"strip"` and `"quake"`, and `"default"` on `"broadcast"` (disabled/no-op).
  - `Shift+Enter` returns `"default"` (local `\n`) on all three surfaces.
- Remove now-unused `composeSubmitKeycap()` (and unused `formatCombo` import) from `compose-keys.ts`; keep `composeInsertKeycap()`, `composeInsertPill()`, and `composeSubmitPill()`.
- Update `compose-keys.test.ts` to cover the unified 3-chord matrix and silent `Cmd/Ctrl+Enter` alias.

### 3. Docked Compose Strip & Quake Drawer UI (`app/frontend/src/components/compose-strip.tsx`, `app/frontend/src/components/quake-terminal.tsx`, unit tests)
- `compose-strip.tsx`:
  - Broadcast placeholder (fine pointer): `Compose prompt — Enter sends to all selected · ⇧Enter newline` (coarse stays `Compose prompt…`).
  - `enterKeyHint="send"` unconditionally (truthful in both terminal-target and broadcast modes).
  - `sendChip`: `Tip` `kbd="Enter"` everywhere, label `isSelectionTarget ? "Send to selected agents" : "Append to terminal and send"`, desktop card keycap pill always `composeSubmitPill()` (`⏎`).
  - Coarse-pointer `newlineChip` (`⏎`): render in broadcast card when non-empty as well (`coarsePointer && isCard && !composerEmpty && newlineChip`), since plain `Enter` now sends in broadcast.
  - Empty plain `Enter` in broadcast: `classifyComposeEnter` returns `"submit"`, `compose-strip.tsx` consumes the keydown (`preventDefault`/`stopPropagation`) and `send("submit")` returns early because `empty` is true (no-op — never sends bare `\r` to N agents and never inserts a stray newline).
- `quake-terminal.tsx`:
  - Remove `composeSubmitKeycap` import; `Send` button `Tip` `kbd="Enter"` (pill remains `⏎`).
- Update `compose-strip.test.tsx` and `quake-terminal.test.tsx`.

### 4. Playwright E2E Verification (`app/frontend/tests/e2e/sidebar-multiselect.spec.ts`)
- Verify plain `Enter` broadcasts in selection-broadcast mode (and update `Proves:`/`Steps:` JSDoc comments if touched), and run `just check`, `just test-frontend`, and `just test-e2e compose-strip quake-terminal sidebar-multiselect`.

## Affected Memory

- `run-kit/ui/compose-and-bottom-bar`: (modify) Update selection-broadcast Enter policy (`Enter` sends, `Shift+Enter` local `\n`, `Cmd/Ctrl+Enter` silent alias, `enterKeyHint="send"`, mobile `⏎` chip enabled in broadcast, `Send` button tooltip `kbd="Enter"` / pill `⏎`), and record design decision.
- `run-kit/ui/quake-terminal`: (modify) Note `Send` button `Tip` `kbd="Enter"` with `Cmd/Ctrl+Enter` as silent alias.

## Impact

- **Docs**: `docs/specs/compose.md`, `docs/specs/index.md`, `docs/memory/run-kit/ui/compose-and-bottom-bar.md`, `docs/memory/run-kit/ui/quake-terminal.md`.
- **Frontend**: `app/frontend/src/lib/compose-keys.ts`, `app/frontend/src/components/compose-strip.tsx`, `app/frontend/src/components/quake-terminal.tsx`, plus colocated unit tests and `app/frontend/tests/e2e/sidebar-multiselect.spec.ts`.
- **No backend or desktop-shell changes.**

## Open Questions

None.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Plain `Enter` sends in selection broadcast (`broadcast`), `Shift+Enter` inserts local `\n`, `Alt+Enter` stays disabled/no-op, and `Cmd/Ctrl+Enter` stays as a silent `Enter` alias across all 3 surfaces | Discussed — user explicitly selected option 2 ("Do 2. Se we have only 3 chords, and Cmd+Enter is an Enter alias") and requested updating the spec and opening a PR | S:100 R:95 A:100 D:100 |
| 2 | Certain | Empty plain `Enter` (and empty `Cmd/Ctrl+Enter`) in selection broadcast stays a consumed no-op (never sends bare `\r` to N agents) | Consistent with `broadcast` text-required submit invariant (`canSubmit = !composerEmpty`) | S:95 R:95 A:100 D:100 |
| 3 | Certain | Remove unused `composeSubmitKeycap()` once `Send` tooltips and broadcast placeholder standardize on `Enter` / `⏎` | Avoids leaving a zero-call-site export; `Cmd/Ctrl+Enter` is now a silent alias | S:90 R:95 A:100 D:95 |
| 4 | Confident | Enable the coarse-pointer `⏎` local-newline chip in selection broadcast card when non-empty and set `enterKeyHint="send"` unconditionally | Now that plain `Enter` sends in broadcast too, touch keyboards need the `⏎` chip for multi-line broadcast prompts and `enterKeyHint="send"` is truthful everywhere | S:90 R:95 A:95 D:95 |

4 assumptions (3 certain, 1 confident, 0 tentative, 0 unresolved).
