# Plan: Unify Broadcast Enter=Send & Three-Chord Compose Contract

**Change**: 261214-fi8x-broadcast-enter-send-three-chords
**Intake**: `intake.md`

## Requirements

### Product Spec

#### R1: Three-Chord Compose Contract in Spec (`docs/specs/compose.md`, `docs/specs/index.md`)
`docs/specs/compose.md` SHALL document a 3-chord compose contract (`Enter` = send, `Shift+Enter` = local newline, `Alt+Enter` = append without sending on single-pane surfaces), with `Cmd/Ctrl+Enter` documented only as a silent `Enter` alias (preserving `Shift+Cmd/Ctrl+Enter` → `zen-toggle`). The Surface Contract SHALL specify that Selection Broadcast (`broadcast`) sends on plain `Enter` (empty = no-op, text required), inserts local `\n` on `Shift+Enter`, and disables `Alt+Enter`. `docs/specs/index.md` SHALL reflect the 3-chord contract.

- **GIVEN** a reader consulting `docs/specs/compose.md`
- **WHEN** they read Core Mental Model, Enter-Key Matrix, Surface Contract, and On-Screen Affordances
- **THEN** only 3 primary chords (`Enter`, `Shift+Enter`, `Alt+Enter`) are taught, `Cmd/Ctrl+Enter` is noted as a silent alias, and Selection Broadcast specifies `Enter` = send to all selected (text required)

### Frontend: Classifier & Compose Surfaces

#### R2: Unified Plain-Enter Submit in `classifyComposeEnter` (`lib/compose-keys.ts`)
`classifyComposeEnter(key, surface)` SHALL return `"submit"` for plain `Enter` and for shift-less `Cmd/Ctrl+Enter` on all three surfaces (`"strip"`, `"quake"`, `"broadcast"`), `"default"` for `Shift+Enter`, `Shift+Cmd/Ctrl+Enter`, and IME-composing Enter on all three surfaces, and `"insert"` for `Alt+Enter` on `"strip"`/`"quake"` (`"default"` on `"broadcast"`). Unused `composeSubmitKeycap()` SHALL be removed.

- **GIVEN** `surface: "broadcast"`
- **WHEN** `classifyComposeEnter` classifies plain `Enter`, `Cmd/Ctrl+Enter`, `Shift+Enter`, `Alt+Enter`, and `Shift+Cmd/Ctrl+Enter`
- **THEN** it returns `"submit"`, `"submit"`, `"default"`, `"default"`, and `"default"` respectively

- **GIVEN** `surface: "strip"` or `"quake"`
- **WHEN** `classifyComposeEnter` classifies plain `Enter` and `Cmd/Ctrl+Enter`
- **THEN** both return `"submit"`

#### R3: ComposeStrip & QuakeTerminal 3-Chord UI & Broadcast Alignment (`compose-strip.tsx`, `quake-terminal.tsx`)
In `ComposeStrip`:
- Selection broadcast SHALL submit on plain `Enter` (and silent alias `Cmd/Ctrl+Enter`) when non-empty, treat empty `Enter` / `Cmd/Ctrl+Enter` as a consumed no-op, insert local `\n` on `Shift+Enter`, and leave `Alt+Enter` disabled/no-op.
- `enterKeyHint` SHALL be `"send"` across both terminal-target and broadcast modes.
- Broadcast fine-pointer placeholder SHALL read `Compose prompt — Enter sends to all selected · ⇧Enter newline`.
- `sendChip` SHALL render `Tip` `kbd="Enter"` and desktop card keycap pill `⏎` (`composeSubmitPill()`) across both terminal-target and broadcast modes (preserving mode-specific label `"Send to selected agents"` vs `"Append to terminal and send"`).
- Coarse-pointer `newlineChip` (`⏎`) SHALL render in selection broadcast card when non-empty as well as in terminal-target mode.
In `QuakeTerminal`:
- `Send` button `Tip` SHALL render `kbd="Enter"` (dropping `composeSubmitKeycap()`).

- **GIVEN** `ComposeStrip` in selection-broadcast mode with text `"run tests"`
- **WHEN** the user presses plain `Enter`
- **THEN** `selectionTarget.onSend("run tests")` is called once and the draft clears on non-zero delivery

- **GIVEN** `ComposeStrip` in selection-broadcast mode with an empty textarea
- **WHEN** the user presses plain `Enter` or `Cmd/Ctrl+Enter`
- **THEN** the keydown is consumed (no local `\n`) and `selectionTarget.onSend` is not called

- **GIVEN** `ComposeStrip` on a coarse pointer in selection-broadcast mode with non-empty text
- **WHEN** the card renders
- **THEN** the `⏎` local-newline chip (`compose-strip-newline`) is visible and inserts `\n` locally

- **GIVEN** `ComposeStrip` or `QuakeTerminal` on desktop
- **WHEN** the Send button renders
- **THEN** its tooltip `kbd` is `"Enter"` and its card keycap pill is `"⏎"`

### Verification

#### R4: Unit & Playwright E2E Verification
Colocated unit tests (`compose-keys.test.ts`, `compose-strip.test.tsx`, `quake-terminal.test.tsx`) and Playwright e2e (`sidebar-multiselect.spec.ts`, `compose-strip.spec.ts`, `quake-terminal.spec.ts`) SHALL verify broadcast plain-`Enter` submission, `Shift+Enter` local newline, silent `Cmd/Ctrl+Enter` alias, and `Enter` / `⏎` button hints, with accurate `Proves:`/`Steps:` JSDoc comments per Constitution § Test Intent Comments.

- **GIVEN** the throwaway e2e rig
- **WHEN** `just check`, `just test-frontend`, and `just test-e2e compose-strip quake-terminal sidebar-multiselect` run
- **THEN** all checks and tests pass

### Design Decisions

#### Broadcast aligns on Enter=send so all compose surfaces share one 3-chord contract
**Decision**: Map plain `Enter` to `"submit"` on `"broadcast"` in `classifyComposeEnter`, document 3 chords (`Enter`, `Shift+Enter`, `Alt+Enter`) across all surfaces, keep `Cmd/Ctrl+Enter` as a silent `Enter` alias, remove unused `composeSubmitKeycap()`, set `enterKeyHint="send"` everywhere, and show the mobile `⏎` chip in broadcast.
**Why**: Broadcast's original plain-`Enter` = newline divergence was inherited from the pre-PR-#1382 strip where plain `Enter` was `insert-line`. Now that both `strip` and `quake` send on plain `Enter`, keeping broadcast as the lone exception adds surprise despite explicit multi-select opt-in. Keeping `Cmd/Ctrl+Enter` as a silent alias preserves muscle memory at zero code cost while decluttering button tooltips and docs.
**Rejected**: Keeping `broadcast` on `Cmd+Enter`-only (unnecessary inconsistency across compose surfaces); removing the `Cmd+Enter` alias entirely (causes unhandled `Cmd+Enter` to insert a surprise newline in `<textarea>` for users with muscle memory).
*Introduced by*: 261214-fi8x-broadcast-enter-send-three-chords

## Tasks

### Phase 2: Core Implementation

- [x] T001 Update `docs/specs/compose.md` and `docs/specs/index.md` to specify the 3-chord contract (`Enter`, `Shift+Enter`, `Alt+Enter`), `Cmd/Ctrl+Enter` as a silent alias, and Selection Broadcast `Enter` = send (empty = no-op) <!-- R1 -->
- [x] T002 [P] Update `classifyComposeEnter` in `app/frontend/src/lib/compose-keys.ts` so plain `Enter` returns `"submit"` on `"broadcast"` too, remove unused `composeSubmitKeycap()` (and unused `formatCombo` import), and update `app/frontend/src/lib/compose-keys.test.ts` <!-- R2 -->
- [x] T003 Update `app/frontend/src/components/compose-strip.tsx` (broadcast placeholder, `enterKeyHint="send"`, `sendChip` `kbd="Enter"` and `⏎` pill, coarse `newlineChip` enabled in broadcast) and `app/frontend/src/components/quake-terminal.tsx` (`Send` `Tip` `kbd="Enter"`, remove `composeSubmitKeycap` import), and update `app/frontend/src/components/compose-strip.test.tsx` and `app/frontend/src/components/quake-terminal.test.tsx` <!-- R3 -->

### Phase 3: Integration & Verification

- [x] T004 Update `app/frontend/tests/e2e/sidebar-multiselect.spec.ts` (exercise plain `Enter` broadcast send + update `Proves:`/`Steps:` JSDoc) and verify with `just check`, `just test-frontend`, and `just test-e2e compose-strip quake-terminal sidebar-multiselect` <!-- R4 -->

## Acceptance

### Functional Completeness

- [x] A-001 R1: `docs/specs/compose.md` and `docs/specs/index.md` specify the 3-chord contract, `Cmd/Ctrl+Enter` as a silent `Enter` alias, and Selection Broadcast `Enter` = send
- [x] A-002 R2: `classifyComposeEnter` returns `"submit"` for plain `Enter` and shift-less `Cmd/Ctrl+Enter` on `"strip"`, `"quake"`, and `"broadcast"`, `"default"` for `Shift+Enter`, `Shift+Cmd/Ctrl+Enter`, IME, and broadcast `Alt+Enter`; `composeSubmitKeycap` is removed
- [x] A-003 R3: `ComposeStrip` submits broadcast on plain `Enter` (and silent `Cmd/Ctrl+Enter`), no-ops on empty broadcast `Enter`, uses `enterKeyHint="send"`, renders updated broadcast placeholder, renders `kbd="Enter"` + `⏎` pill on desktop Send, and shows coarse `⏎` newline chip in broadcast; `QuakeTerminal` renders `kbd="Enter"` on Send
- [x] A-004 R4: Unit tests and Playwright e2e (`compose-strip`, `quake-terminal`, `sidebar-multiselect`) pass alongside `just check`

### Behavioral Correctness

- [x] A-005 R2: `Shift+Cmd/Ctrl+Enter` stays unconsumed for `zen-toggle` and `isComposing === true` stays unintercepted on every surface
- [x] A-006 R3: Empty/whitespace-only `Enter` or `Cmd/Ctrl+Enter` in broadcast never calls `selectionTarget.onSend` and never inserts a local newline

### Removal Verification

- [x] A-007 R2: `composeSubmitKeycap` has zero remaining references across `app/frontend/src/`

### Scenario Coverage

- [x] A-008 R4: `compose-strip.test.tsx` covers broadcast plain `Enter` send, `Shift+Enter` local newline, empty `Enter` no-op, silent `Cmd/Ctrl+Enter` alias, `Enter`/`⏎` button hints, and coarse `⏎` chip; `sidebar-multiselect.spec.ts` exercises plain `Enter` broadcast

### Code Quality

- [x] A-009 Pattern consistency: Changes follow surrounding TypeScript/React patterns, type narrowing, and concise comments
- [x] A-010 No unnecessary duplication: Shared `classifyComposeEnter` and `composeSubmitPill` remain the single authorities with no dead exports

## Notes

- Check items as you review: `- [x]`
- All acceptance items must pass before `/fab-continue` (hydrate)
- If an item is not applicable, mark checked and prefix with **N/A**: `- [x] A-NNN **N/A**: {reason}`

## Deletion Candidates

None — the only symbol made redundant (`composeSubmitKeycap`) was removed in this change.

## Deferred Findings

- should-fix — `docs/memory/run-kit/ui/status-signals.md`, `docs/memory/run-kit/ui/keyboard-and-palette.md` — Missing cross-references: both memory files still reference the deleted `composeSubmitKeycap()` helper (update during hydrate alongside `compose-and-bottom-bar.md` and `quake-terminal.md`).
- should-fix — `app/frontend/tests/e2e/compose-strip.spec.ts:34-35` — File-header comment still states that selection broadcast keeps plain `Enter` as a local newline and `Cmd/Ctrl+Enter` as the sole send chord.

## Assumptions

0 assumptions.
