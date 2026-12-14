# Plan: Compose Box Enter-Key & Append Contract

**Change**: 261214-v5x4-compose-enter-append-contract
**Intake**: `intake.md`

## Requirements

### Backend: Injection Engine & Send Route

#### R1: Opt-In Draft Append in `internal/inject`
`inject.SendOpts` SHALL carry an opt-in `AllowDraft bool` field (default `false`). When `AllowDraft` is `true`, `Engine.Send` SHALL allow existing non-ghost text in the terminal's composer instead of returning `DraftPresent{}`, SHALL still verify that the newly pasted text echoed via novelty (`probeEcho`), and on `Submit: true` SHALL accept the combined staged composer without rejecting with `ComposerChanged{}` and verify post-Enter submission against the actual combined staged composer text (`staged.Text`). When `AllowDraft` is `false`, `Engine.Send` SHALL retain its existing `DraftPresent{}` hold and strict `verifyStagedComposer` equality unchanged.

- **GIVEN** a pane whose recognized composer already holds unsent text `"fix "`
- **WHEN** `Engine.Send` is called with `SendOpts{Submit: true, AllowDraft: true}` and text `"tests"`
- **THEN** `Engine.Send` pastes `"tests"` literally via bracketed paste, confirms novelty echo, sends Enter, and verifies submission of the combined composer text without returning `DraftPresent` or `ComposerChanged`

- **GIVEN** a pane whose recognized composer already holds unsent text `"fix "`
- **WHEN** `Engine.Send` is called with `SendOpts{Submit: false, AllowDraft: true}` and text `"tests"`
- **THEN** `Engine.Send` pastes `"tests"` literally via bracketed paste, confirms novelty echo, and returns `nil` without sending Enter

- **GIVEN** a pane whose recognized composer already holds unsent text `"fix "`
- **WHEN** `Engine.Send` is called with `SendOpts{Submit: true}` (`AllowDraft: false`, the default used by unattended/CLI/daemon callers)
- **THEN** `Engine.Send` returns `DraftPresent{}` without pasting or sending Enter

- **GIVEN** a pane that does not echo the newly pasted fragment
- **WHEN** `Engine.Send` is called with `SendOpts{Submit: true, AllowDraft: true}`
- **THEN** `Engine.Send` returns `ProbeFailure{}` and withholds Enter

#### R2: Interactive Append Policy on `POST /api/windows/:windowId/send`
`POST /api/windows/:windowId/send` SHALL allow appending onto existing composer drafts for interactive human compose calls (`target == ""` or explicit `"append": true`), and SHALL retain the `draft_present` hold for `target == "agent"` calls without `"append": true` (such as selection broadcast). The `"raw"` and `"enter"` modes SHALL remain intact. `docs/specs/api.md` and `app/frontend/src/api/client.ts` (`sendToWindow`) SHALL reflect the optional `append` boolean parameter.

- **GIVEN** a `POST /api/windows/@1/send` request with `{"text":"more","mode":"submit"}` (no `target`) against a pane with existing text
- **WHEN** `handleWindowSend` invokes `agentSendEngine.Send`
- **THEN** it passes `AllowDraft: true` and returns `200 {"ok":true}` on confirmed delivery

- **GIVEN** a `POST /api/windows/@1/send` request with `{"text":"more","mode":"insert-line","target":"agent","append":true}` (quake drawer human compose)
- **WHEN** `handleWindowSend` invokes `agentSendEngine.Send`
- **THEN** it resolves the agent pane, passes `Submit: false, AllowDraft: true`, and returns `200 {"ok":true}`

- **GIVEN** a `POST /api/windows/@1/send` request with `{"text":"prompt","mode":"submit","target":"agent"}` (`append` omitted/false — selection broadcast) against a pane with existing text
- **WHEN** `handleWindowSend` invokes `agentSendEngine.Send`
- **THEN** it passes `AllowDraft: false` and returns `409` with code `draft_present`

### Frontend: Shared Enter-Key Classifier & Compose Surfaces

#### R3: Unified Enter-Key Classifier (`lib/compose-keys.ts`)
`classifyComposeEnter(key, surface)` SHALL be the single authority for Enter classification across `"strip"`, `"quake"`, and `"broadcast"` with `ComposeEnterAction = "submit" | "insert" | "default"`:
- Non-Enter keys or `isComposing === true` SHALL return `"default"`.
- `Shift+Cmd+Enter` / `Shift+Ctrl+Enter` (any `altKey`) SHALL return `"default"` so the keydown bubbles to global `zen-toggle`.
- Shift-less `Cmd+Enter` / `Ctrl+Enter` SHALL return `"submit"` on all three surfaces.
- `Alt+Enter` (without Meta/Ctrl) SHALL return `"insert"` on `"strip"` and `"quake"`, and `"default"` on `"broadcast"`.
- `Shift+Enter` (without Meta/Ctrl/Alt) SHALL return `"default"` (native local `\n`) on all three surfaces.
- Plain `Enter` SHALL return `"submit"` on `"strip"` and `"quake"`, and `"default"` on `"broadcast"`.
`lib/compose-keys.ts` SHALL also export platform-aware keycap helpers (`composeSubmitKeycap()`, `composeInsertKeycap()`, and compact pill glyphs) so all compose surfaces render consistent platform keycaps.

- **GIVEN** `surface: "strip"` or `surface: "quake"`
- **WHEN** `classifyComposeEnter` classifies plain `Enter`, `Cmd/Ctrl+Enter`, `Alt+Enter`, `Shift+Enter`, and `Shift+Cmd/Ctrl+Enter`
- **THEN** it returns `"submit"`, `"submit"`, `"insert"`, `"default"`, and `"default"` respectively

- **GIVEN** `surface: "broadcast"`
- **WHEN** `classifyComposeEnter` classifies plain `Enter`, `Shift+Enter`, `Alt+Enter`, and `Cmd/Ctrl+Enter`
- **THEN** it returns `"default"`, `"default"`, `"default"`, and `"submit"` respectively

- **GIVEN** any surface with `isComposing: true`
- **WHEN** any Enter chord is pressed
- **THEN** `classifyComposeEnter` returns `"default"`

#### R4: Docked Compose Strip Delivery & Discoverability (`components/compose-strip.tsx`)
In terminal-target mode, `ComposeStrip` SHALL:
- Map `action === "submit"` (`Enter`, `Cmd/Ctrl+Enter`, and the **Send** button) to wire mode `"submit"` when non-empty and `"enter"` (bare `\r`) when empty or whitespace-only (covering both S1 and S2).
- Map `action === "insert"` (`Alt+Enter` and the **Insert** button) to a consumed no-op when empty or whitespace-only, and to wire mode `"insert-line"` (bracketed paste + echo probe, no Enter — NOT `"raw"`) when non-empty.
- Keep selection broadcast submit-only (`Cmd/Ctrl+Enter` and **Send** button; plain `Enter`, `Shift+Enter`, and `Alt+Enter` do not transmit; **Insert** disabled).
- On desktop (fine pointer) card form, render both **Insert** and **Send** buttons with visible keycap pills (`⌥⏎` / `Alt+⏎` on Insert; `⏎` on Send), informative `Tip` labels/keycaps, and updated placeholder microcopy accurately naming `Enter` (sends), `⇧Enter` (newline), and `Alt+Enter` / `⌥Enter` (inserts).
- On mobile (coarse pointer), render **Send** and the **`⏎`** local-newline chip while keeping **Insert** desktop-only.
- Preserve existing invariants: focus stays in compose after send, `Esc` blurs to terminal without closing, confirmed delivery clears draft (if unchanged) and pushes per-target history, failed delivery preserves draft.

- **GIVEN** a desktop terminal compose strip with text `"part 1"`
- **WHEN** the user presses `Alt+Enter` (or clicks **Insert**)
- **THEN** `sendToWindow` is called once with mode `"insert-line"`, the draft clears on success, and history records `"part 1"`

- **GIVEN** a desktop terminal compose strip that is empty
- **WHEN** the user presses plain `Enter` or `Cmd/Ctrl+Enter` (or clicks **Send**)
- **THEN** `sendToWindow` is called once with `text: ""` and mode `"enter"`

- **GIVEN** a desktop terminal compose strip with text `"part 2"`
- **WHEN** the user presses plain `Enter` or `Cmd/Ctrl+Enter` (or clicks **Send**)
- **THEN** `sendToWindow` is called once with `text: "part 2"` and mode `"submit"`

- **GIVEN** selection broadcast mode with 2 selected agents
- **WHEN** the user presses plain `Enter` or `Alt+Enter`
- **THEN** no send is issued (`Enter` inserts a local newline); only `Cmd/Ctrl+Enter` or clicking **Send** transmits

#### R5: Quake Drawer Docked Compose Parity (`lib/quake-terminal.ts`, `components/quake-terminal.tsx`)
The quake drawer's docked compose SHALL align with `docs/specs/compose.md`:
- `Enter` and `Cmd/Ctrl+Enter` on non-empty text submit via `sendOperatorMessage` (passing `append: true` on its direct `sendToWindow(..., "submit", "agent", { append: true })` path so human compose appends onto existing operator-pane text).
- `Enter` and `Cmd/Ctrl+Enter` on empty/whitespace-only text send bare Enter (`sendToWindow(..., "", "enter", "agent")`) when `segment === "terminal"`, and no-op on non-terminal segments (`Tasks`, `Activity`, `Cron`).
- `Alt+Enter` on non-empty text appends to the operator pane without sending via `insertOperatorMessage` (`sendToWindow(..., value, "insert-line", "agent", { append: true })`), clearing the target draft and recording sent history on success or surfacing errors on the inline error line; empty `Alt+Enter` is a consumed no-op.
- `Shift+Enter` falls through to native local newline in the textarea.
- Desktop quake compose displays updated chord hints and clickable **Insert** (`⌥⏎` / `Alt+⏎`) and **Send** (`⏎`) controls matching the compose strip's discoverability.

- **GIVEN** the quake drawer is open on the `Terminal` segment with text `"check logs"`
- **WHEN** the user presses `Alt+Enter` (or clicks **Insert**)
- **THEN** `sendToWindow` is called with mode `"insert-line"`, target `"agent"`, and `append: true`, and the draft clears on success

- **GIVEN** the quake drawer is open on the `Terminal` segment with an empty compose box
- **WHEN** the user presses `Enter` or `Cmd/Ctrl+Enter`
- **THEN** `sendToWindow` is called with `text: ""`, mode `"enter"`, and target `"agent"`

- **GIVEN** the quake drawer is open on the `Tasks` segment with an empty compose box
- **WHEN** the user presses `Enter` or `Cmd/Ctrl+Enter`
- **THEN** nothing is sent to the operator pane

### Verification & Evidence

#### R6: E2E Coverage & PR Evidence Demo
Playwright e2e tests (`app/frontend/tests/e2e/compose-strip.spec.ts`, `app/frontend/tests/e2e/quake-terminal.spec.ts`) SHALL verify the updated Enter-key and literal-append contract (including `Shift+Enter` multi-line → `Alt+Enter` bracketed append → `Enter` submit, and S4 append onto existing terminal text) with updated `Proves:`/`Steps:` intent comments per Constitution § Test Intent Comments. A demo spec `app/frontend/tests/demo/compose-enter.demo.ts` SHALL exercise the desktop and mobile compose workflows for PR evidence.

- **GIVEN** the throwaway e2e rig with a live terminal pane
- **WHEN** the compose-strip e2e suite runs
- **THEN** `Enter` submits, `Shift+Enter` inserts a local newline, `Alt+Enter` stages via bracketed paste without executing, `Alt+Enter` → `Enter` submits staged text, and appending onto existing pane text succeeds without `draft_present`

### Design Decisions

#### AllowDraft separates human compose-box append from unattended draft_present holds
**Decision**: Add an opt-in `AllowDraft bool` flag on `inject.SendOpts` (default `false`), enabled on `POST /api/windows/:windowId/send` when `target == ""` or `append == true`, and kept `false` on unattended/CLI/daemon/broadcast paths.
**Why**: Human compose-box sends sit directly below a visible pane where the user deliberately mixes direct terminal typing, `Alt+Enter` staging, and `Enter` submission. Unattended sends (`operator`, `cron`, `autopilot`, `pr-nudge`, `rk mux send`, multi-agent broadcast) cannot see or coordinate with a human's half-typed draft, so keeping `AllowDraft: false` as the default preserves safety everywhere by construction.
**Rejected**: Removing `DraftPresent` globally (lets background automation concatenate onto user drafts); routing `Alt+Enter` through unbracketed `SendRaw` (executes embedded newlines in shells and skips echo probing).
*Introduced by*: 261214-v5x4-compose-enter-append-contract

#### Plain Enter sends in strip and quake; Alt+Enter is the single bracketed append-without-send chord
**Decision**: Supersede `260802-lj98`'s `Enter = insert-line` policy in `classifyComposeEnter`. Both `"strip"` and `"quake"` map `Enter` and `Cmd/Ctrl+Enter` to `"submit"` (sending bare Enter when empty on visible panes) and `Alt+Enter` to `"insert"` (wire mode `"insert-line"`, bracketed paste without Enter); `"broadcast"` stays submit-only on `Cmd/Ctrl+Enter`.
**Why**: Aligning plain `Enter` across the main compose strip and quake drawer removes a jarring mental-model split and matches both chat UIs and plain shell execution, while keeping `Cmd/Ctrl+Enter` as a forgiving send alias and promoting `Alt+Enter` from unbracketed raw paste to safe bracketed append.
**Rejected**: Keeping `Enter = insert-line` in the strip while `Enter = submit` in quake (persistent muscle-memory mismatch); keeping unbracketed `"raw"` for `Alt+Enter` (breaks multi-line `Shift+Enter` staging in shells).
*Introduced by*: 261214-v5x4-compose-enter-append-contract

## Tasks

### Phase 2: Core Implementation

- [x] T001 Add `AllowDraft bool` to `inject.SendOpts` in `app/backend/internal/inject/inject.go` (skip `DraftPresent` in `guardComposer` when `AllowDraft` is true; when `AllowDraft` is true and baseline had existing non-ghost composer text, accept the combined staged composer in `submitStaged`/`verifyStagedComposer` and pass `staged.Text` to `verifySubmit`), and add unit tests in `app/backend/internal/inject/inject_test.go` covering append+submit, append-without-submit, default `DraftPresent` preservation, and `ProbeFailure` safety net <!-- R1 -->
- [x] T002 Wire `allowDraft := body.Target == "" || body.Append` with optional `Append bool` (`json:"append,omitempty"`) on `windowSendRequest` in `app/backend/api/send.go`, add tests in `app/backend/api/send_test.go`, update `sendToWindow` optional `opts?: { append?: boolean }` in `app/frontend/src/api/client.ts` and `app/frontend/src/api/client.test.ts`, and update `docs/specs/api.md` § `POST /api/windows/:windowId/send` <!-- R2 -->
- [x] T003 [P] Update `classifyComposeEnter` and `ComposeEnterAction` (`"submit" | "insert" | "default"`) plus add platform keycap helpers (`composeInsertKeycap`, compact pill helpers) in `app/frontend/src/lib/compose-keys.ts` and update unit tests in `app/frontend/src/lib/compose-keys.test.ts` <!-- R3 -->
- [x] T004 Update `ComposeStrip` in `app/frontend/src/components/compose-strip.tsx` to route `"submit"` (`Enter` / `Cmd+Enter` / Send button) to `"submit"`/`"enter"`, route `"insert"` (`Alt+Enter` / Insert button) to `"insert-line"` (empty = consumed no-op), add visible keycap pills + updated tooltips/placeholder microcopy on desktop Insert & Send buttons (keeping mobile Send + `⏎`), and update unit tests in `app/frontend/src/components/compose-strip.test.tsx` <!-- R4 -->
- [x] T005 Align quake drawer docked compose in `app/frontend/src/lib/quake-terminal.ts` and `app/frontend/src/components/quake-terminal.tsx` (`sendOperatorMessage` passes `{ append: true }`, add `insertOperatorMessage` for `Alt+Enter` bracketed append with `{ append: true }` and `sendOperatorBareEnter` for empty `Enter`/`Cmd+Enter` on `segment === "terminal"`, native `Shift+Enter`, desktop Insert & Send controls + chord hints), and update unit tests in `app/frontend/src/lib/quake-terminal.test.ts` and `app/frontend/src/components/quake-terminal.test.tsx` <!-- R5 -->

### Phase 3: Integration & Verification

- [x] T006 Update Playwright e2e specs (`app/frontend/tests/e2e/compose-strip.spec.ts`, `app/frontend/tests/e2e/quake-terminal.spec.ts`, and any other e2e spec asserting old Enter=insert-line behavior) with accurate `Proves:`/`Steps:` JSDoc comments, add PR-evidence demo spec `app/frontend/tests/demo/compose-enter.demo.ts`, and verify with `just lint`, `just test-backend`, `just test-frontend`, and `just test-e2e` <!-- R6 -->

## Execution Order

- T001 blocks T002
- T003 is parallelizable with T001–T002 and blocks T004–T005
- T002 blocks T005 (`sendToWindow` `append` option)
- T004 and T005 can run in parallel once T002 and T003 are complete
- T006 runs after T001–T005

## Acceptance

### Functional Completeness

- [x] A-001 R1: `inject.SendOpts` includes `AllowDraft bool` (default `false`); `AllowDraft: true` appends onto existing composer text for both `Submit: true` and `Submit: false` while verifying echo novelty and combined-buffer submission
- [x] A-002 R2: `POST /api/windows/:windowId/send` passes `AllowDraft: true` for `target == ""` and for `append: true`, passes `AllowDraft: false` for `target == "agent"` without `append`, preserves `"raw"` and `"enter"`, and `docs/specs/api.md` + `client.ts` match
- [x] A-003 R3: `classifyComposeEnter` classifies `Enter`, `Shift+Enter`, `Alt+Enter`, `Cmd/Ctrl+Enter`, `Shift+Cmd/Ctrl+Enter`, and IME composition per the `docs/specs/compose.md` surface matrix across `"strip"`, `"quake"`, and `"broadcast"`
- [x] A-004 R4: `ComposeStrip` sends `"submit"`/`"enter"` for `Enter` and `Cmd/Ctrl+Enter`, sends `"insert-line"` (no-op on empty) for `Alt+Enter` and **Insert**, keeps broadcast submit-only on `Cmd/Ctrl+Enter`, and displays visible keycap pills + tooltips + accurate placeholder on desktop (mobile keeps **Send** + **`⏎`**)
- [x] A-005 R5: Quake drawer docked compose handles `Enter`/`Cmd+Enter` (including empty bare Enter on `Terminal` tab only), `Alt+Enter` bracketed append to operator pane, native `Shift+Enter`, and displays desktop Insert/Send controls & hints
- [x] A-006 R6: Updated Playwright e2e specs (with compliant `Proves:`/`Steps:` comments) and `app/frontend/tests/demo/compose-enter.demo.ts` exist and pass alongside `just lint`, `just test-backend`, and `just test-frontend`

### Behavioral Correctness

- [x] A-007 R1: Unattended/default `Engine.Send` calls (`AllowDraft: false`) still return `DraftPresent{}` when the terminal composer holds non-ghost text, and `AllowDraft: true` still returns `ProbeFailure{}` when the pasted text fails to echo
- [x] A-008 R4: `Alt+Enter` uses bracketed paste (`"insert-line"`) rather than unbracketed `"raw"`, so multi-line drafts created with `Shift+Enter` stage without executing prior lines
- [x] A-009 R3: `Shift+Cmd/Ctrl+Enter` remains unconsumed in every compose surface so global `zen-toggle` still fires, and `isComposing === true` never intercepts Enter

### Scenario Coverage

- [x] A-010 R1: Go unit tests in `inject_test.go` and `send_test.go` exercise S4 append+submit, S4 append-no-submit, `target:"agent"` `draft_present` hold, and `target:"agent"` + `append:true`
- [x] A-011 R4: Frontend unit and Playwright e2e tests exercise all four matrix states (S1–S4) across `Enter`, `Shift+Enter`, `Alt+Enter`, and `Cmd/Ctrl+Enter` plus selection broadcast
- [x] A-012 R5: Quake terminal unit tests exercise `Alt+Enter` insert, empty `Enter` on `Terminal` vs non-terminal segments, and native `Shift+Enter`

### Edge Cases & Error Handling

- [x] A-013 R4: Whitespace-only compose text is treated as empty (bare `"enter"` on submit, consumed no-op on `Alt+Enter`, never transmitted or pushed to sent history)
- [x] A-014 R4: Failed sends preserve the compose draft and record no history; in-flight edits made during a round trip survive draft clearing on success

### Code Quality

- [x] A-015 Pattern consistency: New Go and TypeScript code follows existing package/component conventions, uses type narrowing (no unsafe `as` casts), and keeps functions focused
- [x] A-016 No unnecessary duplication: Existing `inject.Engine`, `classifyComposeEnter`, `sendToWindow`, and Control/Tip primitives are reused without duplicating delivery or keycap formatting logic
- [x] A-017 Constitution compliance: All Go subprocess calls remain in `internal/tmux` with `exec.CommandContext` timeouts; all mutating API endpoints remain `POST`; e2e specs carry accurate `Proves:`/`Steps:` JSDoc comments

## Notes

- Check items as you review: `- [x]`
- All acceptance items must pass before `/fab-continue` (hydrate)
- If an item is not applicable, mark checked and prefix with **N/A**: `- [x] A-NNN **N/A**: {reason}`

## Deletion Candidates

- `app/frontend/tests/demo/send-draft-conflict.demo.ts` — PR-evidence demo recording the superseded human-compose `409 draft_present` refusal, replaced by `AllowDraft: true` literal append and `app/frontend/tests/demo/compose-enter.demo.ts`.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Add optional `append?: boolean` on `POST /api/windows/:windowId/send` so quake drawer human compose (`target: "agent"`) can opt into `AllowDraft: true` while selection broadcast (`target: "agent"`, no `append`) retains the `draft_present` hold | Codebase inspection of `lib/quake-terminal.ts:801` and `app.tsx:4384` showed both use `target: "agent"` — one is interactive human compose and one is multi-agent broadcast; an explicit opt-in flag cleanly separates them without breaking either path | S:95 R:95 A:100 D:95 |
| 2 | Confident | Remove `"insert-line"` from frontend `ComposeEnterAction` (simplifying to `"submit" \| "insert" \| "default"`) while keeping backend `WindowSendMode` token `"insert-line"` unchanged | Frontend has only one non-submit append action (`Alt+Enter` / Insert button); keeping the backend wire token `"insert-line"` avoids churn in `api/send.go` and existing tests while preserving `"raw"` for quake file-upload paths | S:85 R:95 A:95 D:90 |

2 assumptions (1 certain, 1 confident, 0 tentative).
