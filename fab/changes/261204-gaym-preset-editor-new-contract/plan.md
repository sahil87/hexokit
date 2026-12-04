# Plan: The Preset Editor on the New Contract

**Change**: 261204-gaym-preset-editor-new-contract
**Intake**: `intake.md`

## Requirements

### gigsettings: The preset document

#### R1: Show is one gig call
`Client.Show(name)` SHALL run exactly one gig process, `gig preset show <name> --json`, and SHALL return gig's preset document: `name`, `source`, `path`, `default`, `editable`, `description`, `extends`, `roles`, `applies`, `options`, plus the reply's warnings. It MUST NOT run `gig role ls` or `gig who`. Nil `roles`/`applies`/`options` maps SHALL normalize to empty maps and a nil `efforts` slice inside an `options` entry SHALL normalize to `[]`.

- **GIVEN** a fake gig whose `preset show mine --json` returns a document with `editable: true`, `applies` for 4 roles and `options` for the same roles
- **WHEN** `Show("mine")` runs
- **THEN** the fake's call log holds exactly one line, `preset show mine --json`
- **AND** the returned `Definition` carries `editable`, `applies` and `options` as gig gave them
- **GIVEN** gig omits a role it cannot resolve from `applies` and `options` and adds a warning
- **WHEN** `Show` runs
- **THEN** that role is absent from both maps, the warning is in `Warnings`, and no error is returned

#### R2: Writes answer with the document and an ls-only list refresh
Every preset write (`Put`, `Duplicate`, `Rename`, `Delete`, `Use`) SHALL refresh the list with exactly one `gig preset ls --json` (no `role ls`, no `clis`) and SHALL answer a `WriteResult{presets, machine_default, preset?, warnings?}`. `machine_default` is the name of the `default: true` row ("" when none). `preset` SHALL be the write's own `result` decoded as a `Definition` for `Put` (`preset put`), `Duplicate` (`preset cp`) and `Rename` (`preset mv`); it SHALL be absent for `Delete` and `Use`. Warnings: the write's first, then ls's, deduped.

- **GIVEN** a fake gig answering `preset put mine --json` with a document and `preset ls --json` with three rows
- **WHEN** `Put("mine", body)` runs
- **THEN** the call log is exactly `preset put mine --json`, `preset ls --json` (2 runs) and stdin carried the body
- **AND** the result's `preset` is the put's document and `presets`/`machine_default` come from ls
- **GIVEN** `Delete` or `Use` succeeds
- **WHEN** the result is built
- **THEN** the only post-write call is `preset ls --json` and `preset` is absent

#### R3: Duplicate is one cp call
`Client.Duplicate(from, to, description)` SHALL, after today's validation (both names, non-blank one-line description, trimmed), run exactly `gig preset cp <from> <to> --description <text> --json` (argv elements, never a shell string) then the ls refresh — 2 gig runs. It MUST NOT run `preset show` or `preset put`, and it SHALL NOT return `PartialWriteError` (that type remains for rename/delete).

- **GIVEN** a fake gig answering `preset cp claude-codex night --description Night shift --json` with the copy's document
- **WHEN** `Duplicate("claude-codex", "night", " Night shift ")` runs
- **THEN** the call log is exactly that cp line (description trimmed, passed as its own argv element) and `preset ls --json`
- **AND** the result's `preset` is the copy's document
- **GIVEN** gig refuses the cp (exit 1, error envelope)
- **WHEN** `Duplicate` runs
- **THEN** a `RefusedError` is returned, not a `PartialWriteError`, and no further gig call runs

#### R4: Refusals carry gig's field
gig's error envelope `field` SHALL be decoded and carried as `RefusedError.Field` on both refusal paths (an envelope with `error` on a zero exit, and exit 1 with an error envelope). `Message` SHALL stay gig's text verbatim. An envelope without `field` SHALL give `Field == ""`. Usage errors (exit 2) are unchanged.

- **GIVEN** gig exits 1 with `{"error":{"code":"operational","message":"roles.review.effort: CLI \"codex\" does not offer effort \"bogus\" (…)","field":"roles.review.effort"}}`
- **WHEN** `Put` runs
- **THEN** it returns `RefusedError{Message: <that message>, Field: "roles.review.effort"}` and no ls refresh runs

### API: `/api/gig/*`

#### R5: Route shapes
`GET /api/gig/presets/show` SHALL answer the `Definition` JSON (with `editable`, `applies`, `options`). Every write route (`put`, `duplicate`, `rename`, `delete`, `use`) SHALL answer `200` with the `WriteResult` JSON. A `RefusedError` with a non-empty field SHALL answer `400 {"error": <message>, "field": <field>}`; without a field, `400 {"error": <message>}` with no `field` key. All other error mappings are unchanged. `GET /api/gig/presets` is unchanged.

- **GIVEN** the fake gig refuses a put with `field: roles.review.effort`
- **WHEN** `POST /api/gig/presets/put` is called
- **THEN** the response is `400` with body `{"error": "...", "field": "roles.review.effort"}`
- **GIVEN** a refusal envelope with no `field`
- **WHEN** a write route is called
- **THEN** the `400` body has an `error` key and no `field` key

### Frontend: client and panel

#### R6: Client types and errors
`ApiError` SHALL gain an optional `field`; `throwOnError` SHALL set it from a string `field` in the JSON error body. `GigPresetDefinition` SHALL gain `editable: boolean` and `options: Record<string, { efforts: string[] }>`. A new `GigPresetWrite = { presets; machine_default; preset?; warnings? }` SHALL be the return type of `putGigPreset`, `duplicateGigPreset`, `renameGigPreset`, `deleteGigPreset` and `setGigMachineDefault`.

- **GIVEN** a `400` response `{"error":"m","field":"roles.review.effort"}`
- **WHEN** `putGigPreset` rejects
- **THEN** the rejection is an `ApiError` with `message === "m"` and `field === "roles.review.effort"`

#### R7: The panel applies a write reply without re-reading roles or CLIs
On a successful gig write the panel SHALL replace the shown document's `presets` and `machine_default` with the reply's and SHALL keep its current `roles` and `clis`; the reply's warnings are shown. It SHALL NOT call `getGigPresets()` after a successful write. On a failed write it keeps today's behavior (re-read the full list, rethrow). The reply's `preset` document SHALL be handed to the code that started the write.

- **GIVEN** the panel shows a document with roles R and CLIs C
- **WHEN** a put succeeds with a reply whose `presets` adds a row
- **THEN** the list shows the new row, the role table still has R's rows, and `getGigPresets` was called only once (the mount read)

### Frontend: the preset editor

#### R8: One show per preset open; writes redraw from the reply
The editor SHALL read the preset's document with `showGigPreset(name)` once when a preset is opened (selected from the list, reached by address, or after delete) and SHALL NOT re-read it when the panel's list document changes. A successful write from the editor SHALL replace the editor's document with the reply's `preset`. Duplicate, Rename and New SHALL open the resulting preset from the write reply's `preset` without calling `showGigPreset`. The one-write-at-a-time lock stays.

- **GIVEN** the editor shows `night-shift`
- **WHEN** the user changes one field and the put succeeds
- **THEN** `putGigPreset` was called once, `showGigPreset` was not called again, and the editor shows the reply's values
- **GIVEN** the user duplicates `claude-codex` as `claude-codex-copy`
- **WHEN** the duplicate succeeds
- **THEN** the editor shows `claude-codex-copy` from the reply and `showGigPreset("claude-codex-copy")` was never called

#### R9: Values unchanged for a preset with inherited fields
The editor SHALL render the same values it rendered before this change for a preset with inherited fields: own values as selected options, unset fields as the dimmed `↳ <applies value>` inherit label, rows in the list document's `roles` order (never `applies`/`options` key order).

- **GIVEN** a user preset with `extends: claude`, `roles.review.effort: high`, and `applies` for every role
- **WHEN** it is opened
- **THEN** the review effort select shows `high`, the other cells show `↳ <applies value>`, and rows follow `roles` order

#### R10: A refused write leaves the editor as it was
When a write from the editor is refused, every editor value SHALL stay as it was (no re-read of the document) and gig's message SHALL be shown (placed per R13).

- **GIVEN** the editor shows `night-shift`
- **WHEN** a put is rejected with gig's message
- **THEN** all controls show their previous values and the message is visible

#### R11: Editability from `editable`
`isReadOnlyPreset` SHALL read `editable` (`(preset: { editable: boolean }) => !preset.editable`). The editor's read-only state, its tag (`yours` / `<source> · read-only`), its read-only note and the Rename/Delete enablement SHALL come from the loaded document's `editable`; before the document loads, Rename/Delete are disabled and controls locked. `preset ls` rows carry no `editable`, so the preset list's tag and the palette's rename/delete filter SHALL use a separate, explicitly named list-row predicate on `source === "user"`.

- **GIVEN** a document with `editable: false`
- **WHEN** the editor renders
- **THEN** every control is disabled and Rename/Delete are disabled
- **GIVEN** a list row `{source: "user"}`
- **WHEN** the palette lists rename candidates
- **THEN** it is included; a `shipped` row is not

#### R12: Effort choices from `options`
A role row's effort choices SHALL be `options[role].efforts` from the editor's document. When `options[role].efforts` is `[]`, the row SHALL render no effort select — a muted placeholder carrying the `this CLI takes no effort setting` text as its title and accessible label — unless the preset has its own `effort` saved on that row, in which case the select (inherit + the saved value) is still rendered so it can be cleared. When `options` has no entry for the role, the select SHALL offer no choices beyond inherit/own and SHALL NOT be locked. The previous rule (the pinned model's cached efforts, else the CLI's `can.effort`) SHALL be removed.

- **GIVEN** `night-shift`'s review role pins no model and `options.review.efforts = ["low","high","ultra"]` while `can.effort` of its CLI is `["low","medium","high"]`
- **WHEN** the review effort select is opened
- **THEN** it offers exactly inherit, `low`, `high`, `ultra`
- **GIVEN** `options.quick.efforts = []` and no own quick effort
- **WHEN** the row renders
- **THEN** there is no `quick effort` select

#### R13: Refusals placed by `field`
The editor SHALL hold the last refusal as `{field, message}` and show the message at the place its `field` names: `description` → Description row; `extends` → Extends row; `roles.<role>` → that role's row error slot; `roles.<role>.cli|model|effort` → that cell. A refusal with no `field`, with `name`, or naming a role not in the table SHALL be shown on the row/control that sent the write, as today. The message SHALL appear in one place only and SHALL clear when the next write starts. The name forms keep their own error display.

- **GIVEN** the user changes Extends and the put is refused with `field: roles.review.effort`
- **WHEN** the refusal arrives
- **THEN** the message is shown under the review row's effort cell and not under Extends
- **GIVEN** a refusal without `field`
- **WHEN** it arrives
- **THEN** it is shown on the sending row as today

### Doctor

#### R14: rk doctor names the gig version hexokit needs
`rk doctor` SHALL include one check that reads `gig --version` (via `exec.CommandContext` with a timeout) and compares it to a named minimum constant `v0.5.0`. gig not on PATH → OK with a `gig not installed — skipped` note; version ≥ minimum or a non-semver build (e.g. `dev`) → OK; older → fail with a hint naming `v0.5.0` and that gig must be updated for the Settings > Agents preset editor; unreadable → fail with the error.

- **GIVEN** `gig --version` prints `gig version v0.4.0`
- **WHEN** `rk doctor` runs
- **THEN** the gig version check fails and its hint names v0.5.0
- **GIVEN** it prints `gig version v0.5.0` or `gig version dev`
- **WHEN** `rk doctor` runs
- **THEN** the check passes

### Test rigs and docs

#### R15: Fakes and stub speak the new contract
The backend fake-gig fixtures, the browser stub (`tests/e2e/_gig-stub.ts`) and the demos that script a refusal SHALL use the Reference shapes: `show` with `editable` and `options`; writes answer `WriteResult` with `preset`; refusals carry `field` where gig would. The stub's `refuseNextWrite` SHALL accept an optional field. Every changed or added Playwright `test()` keeps a Proves/Steps intent comment.

- **GIVEN** an e2e run that refuses a review effort write
- **WHEN** the stub answers
- **THEN** the body is `{error, field: "roles.review.effort"}` and the UI shows it on the review row's effort

#### R16: Tests first, in their own commit
The failing tests for R1–R15 SHALL be written before the code and committed alone, first, with a message starting `test:`; the code follows in later commit(s).

- **GIVEN** the branch history after apply
- **WHEN** it is read
- **THEN** a `test:` commit containing only test/fixture changes precedes the implementation commit(s)

#### R17: API docs
`docs/specs/api.md` § Gig Presets SHALL describe the new show shape, the write reply shape, the `field` on `400`, and duplicate as one `cp --description`.

- **GIVEN** the change is applied
- **WHEN** `docs/specs/api.md` is read
- **THEN** the show, put, duplicate, rename/delete/use and error paragraphs match R2–R5

### Non-Goals

- Models read (`--cached`, refresh action, its 15 s timeout) and the built-in preset (`builtin`, `GigBuiltinPreset`) — step K2.
- Any change to `gig who` use in `internal/riff`, the spawn path, hooks, or fab-kit.
- A gig-side existing-name refusal for the New form (plan open decision: leave as is).
- Support for gig older than v0.5.0.

### Design Decisions

#### The editor owns its preset document; writes replace it
**Decision**: The editor's preset document is read once per open and replaced by each write's reply; the section seeds a freshly chosen preset from the write that created/renamed it.
**Why**: gig now answers every preset write with the stored document, so a re-read is a second answer to the same question; dropping it is what brings field edits to 2 gig runs and duplicate to 2.
**Rejected**: Keeping the revision-driven re-read (costs 1 `show` per write and reintroduces a third run for duplicate); a combined screen-shaped read (plan Non-goal).
*Introduced by*: 261204-gaym-preset-editor-new-contract

#### Preset writes refresh with `preset ls` only
**Decision**: All five preset writes refresh the list with `gig preset ls --json` alone; the panel keeps its roles and CLIs.
**Why**: A preset write changes no role and no CLI (plan K1 Brief).
**Rejected**: Re-running the 3-read `List` after each write (the old 11/13-run behavior).
*Introduced by*: 261204-gaym-preset-editor-new-contract

#### hexokit reads gig's effort list instead of computing one
**Decision**: Effort choices are `options.<role>.efforts` from gig's document.
**Why**: gig builds that list with the same code as its write refusal; hexokit's own rule (pinned model, else `can.effort`) drifted from it.
**Rejected**: Keeping a hexokit copy of the rule.
*Introduced by*: 261204-gaym-preset-editor-new-contract

## Tasks

### Phase 1: Tests first (one `test:` commit)

- [x] T001 Backend tests in `app/backend/internal/gigsettings/gigsettings_test.go`: update fixtures (`showMineJSON` with `editable`/`applies`/`options`, put/cp/mv results = documents, refusal envelopes with `field`); rewrite `TestShow_*`, `TestPut_*`, `TestDuplicate_*` and any test asserting a 3-read refresh; add tests for: Show runs exactly 1 call and decodes the document (incl. an unresolved role absent + warning, nil-efforts → `[]`); Put = put + ls (2 calls) with `preset` from put; Duplicate = `cp <from> <to> --description <text> --json` + ls (2 calls), no show/put, refusal is `RefusedError` not partial; Rename result carries mv's document; Delete/Use refresh with ls only; `RefusedError.Field` set from envelope on exit-1 and zero-exit-envelope paths, empty when absent <!-- R1 R2 R3 R4 -->
- [x] T002 [P] API tests in `app/backend/api/gig_presets_test.go`: show route returns `editable`/`options`; write routes answer the `WriteResult` shape; refusal with field → `400 {"error","field"}`; without → `400` with no `field` key <!-- R5 -->
- [x] T003 [P] Doctor tests in `app/backend/cmd/rk/doctor_test.go` (via a new seam for the version read): missing gig → OK skipped; `v0.4.0` → fail naming v0.5.0; `v0.5.0`, `v0.6.1`, `dev` → OK; read error → fail <!-- R14 -->
- [x] T004 [P] Frontend unit tests: `src/api/client.test.ts` (`ApiError.field` from `throwOnError`; write functions resolve the `GigPresetWrite` shape); `src/lib/agent-presets-editor.test.ts` (`isReadOnlyPreset` reads `editable`; the list-row predicate reads `source`) <!-- R6 R11 -->
- [x] T005 Frontend component tests in `src/components/settings-agent-presets.test.tsx` and `settings-agents-panel.test.tsx` (fixtures gain `editable`/`options`; mocked writes resolve `GigPresetWrite`): opening a preset calls `showGigPreset` once; a field edit calls `putGigPreset` once and neither `showGigPreset` nor `getGigPresets` afterwards; duplicate opens the copy without `showGigPreset`; same values for an inherited-fields preset; refused write leaves values and shows the message; inherited-model role offers `options` efforts (e.g. `ultra`) not `can.effort`; no effort select when `options.<role>.efforts` is `[]` (select kept when an own effort is saved); `field: roles.review.effort` shown on review row's effort cell, no-field refusal on the sending row; `editable: false` locks controls and Rename/Delete; roles/clis kept after a write. Replace tests that assert the old re-read-after-write behavior <!-- R7 R8 R9 R10 R11 R12 R13 --> <!-- rework: add component tests for the R13 fallback — field `name` and field `roles.ghost.effort` show on the sending row (A-026) -->
- [x] T006 Browser stub + e2e: `app/frontend/tests/e2e/_gig-stub.ts` (show adds `editable` and `options` computed from the stub's CLI defs/model efforts; writes answer `{presets, machine_default, preset?, warnings}`; refusals carry `field` where known, e.g. effort → `roles.<role>.effort`; `refuseNextWrite(message, field?)`); `tests/e2e/settings-agents.spec.ts` gains/updates tests for field-placed refusal on the review effort cell and no effort select for a no-effort CLI (each with Proves/Steps comments); update other stub users (`agent-preset-card.spec.ts`, demos under `tests/demo/` that script refusals) to the new shapes with `field` <!-- R15 -->
- [x] T007 Confirm the new/changed tests fail for the right reasons against the current code (`just test-backend`, `just test-frontend`; run the touched e2e specs with `just pw test <spec>` if practical), then commit ONLY the test/fixture/stub/demo files with a message starting `test:` (e.g. `test: the preset editor on gig's preset document contract`), before any implementation code <!-- R16 -->

### Phase 2: Backend implementation

- [x] T008 `app/backend/internal/gigsettings/types.go`: `RoleOptions`; `Definition` gains `Editable`, `Options`; add `WriteResult`. `client.go`: `Show` = one `preset show` decoded into `Definition` with normalization; delete `showResult`, the who-loop, and unused constants (`cmdWho`, `flagPreset` if unused); `envelope.Error.Field`; `envelopeMessage` returns the field; `RefusedError.Field` set on both refusal paths (`errors.go`) <!-- R1 R4 --> <!-- rework: doc comments on Show and the new helpers (client.go refresh/decode/machineDefault/runWrite, doctor_gig.go readGigVersion/gigVersionCheck); copy before append at client.go:245 -->
- [x] T009 `client.go` / `bindings.go`: replace `withFresh` with an ls-only refresh returning `*WriteResult` (machine default from the `default` row, warnings write-first deduped, not-installed → `ErrNotInstalled`); `Put` decodes put's result into `Preset`; `Duplicate` = single `preset cp <from> <to> --description <text> --json` under `writeMu`, decoded into `Preset`, no show/put/PartialWriteError; `Rename` carries mv's document; `Delete`/`Use` return `WriteResult` <!-- R2 R3 -->
- [x] T010 `app/backend/api/gig_presets.go`: write handlers answer `WriteResult`; `writeGigError` adds `field` to the `400` body when `RefusedError.Field != ""` (no key otherwise); keep every other mapping <!-- R5 -->
- [x] T011 [P] `app/backend/cmd/rk/doctor_gig.go` + `doctor.go`: gig version check per R14 (named min constant `v0.5.0`, `exec.CommandContext` with timeout, a `…Fn` seam, semver compare, dev/non-semver passes, missing gig skipped) <!-- R14 --> <!-- rework: use updatecheck.AnyIncrease instead of golang.org/x/mod + custom parsing; drop x/mod from go.mod/go.sum; a short `v0.4` must fail -->

### Phase 3: Frontend implementation

- [x] T012 `app/frontend/src/api/client.ts`: `ApiError.field` + `throwOnError`; `GigPresetDefinition.editable`/`options`; `GigPresetWrite`; write functions return it <!-- R6 -->
- [x] T013 `src/lib/agent-presets-editor.ts`: `isReadOnlyPreset` reads `editable`; add the explicitly named list-row predicate (source `user`, documented as "`preset ls` rows carry no `editable`"); use it in `settings-agent-presets.tsx` `presetTag` and `src/lib/palette/agent-presets-settings.ts` <!-- R11 -->
- [x] T014 `src/components/settings-agents-panel.tsx`: `applyGig` takes a `GigPresetWrite` op, merges `presets`/`machine_default` into the current document keeping `roles`/`clis`, shows reply warnings, returns the reply (so callers get `preset`); failure path unchanged; `RunOp` type updated in `settings-agent-presets.tsx` <!-- R7 -->
- [x] T015 `src/components/settings-agent-presets.tsx` + `settings-agent-preset-editor.tsx`: the editor's document is read once per open via `showGigPreset` and replaced by each write reply's `preset`; remove the `version`/revision re-read; duplicate/rename/New seed the chosen preset's editor from the reply (no `show`); one-write lock kept; read-only/tag/note/Rename/Delete from `editable` <!-- R8 R9 R10 R11 --> <!-- rework: document useTextSettingDraft's followSavedValue in its JSDoc; fix RunOp doc; name the repo source constant; fix .then/.catch indentation; clear writtenPreset once the editor has mounted from it -->
- [x] T016 `src/components/settings-agent-roles.tsx`: remove `effortChoices`' old rule; effort choices from the document's `options[role].efforts`; no select (muted placeholder with the no-effort title/label) when efforts are `[]` and no own effort; unlocked when the role has no `options` entry <!-- R12 -->
- [x] T017 Field-placed refusals: editor-level `{field, message}` state set from a rejected write's `ApiError.field`; Description, Extends, role-row and role-cell error slots show matching messages; unmatched/no-field errors stay on the sending row (`useRowWrite` routing in `settings-agents-shared.tsx` or the editor); clear on next write <!-- R13 --> <!-- rework: must-fix A-032 — field names, the `roles.` prefix and a roleFieldPath(role, setting?) builder are named exports of src/lib/agent-presets-editor.ts, used by both editorField (parser) and RoleRow (builder); no bare field-path literals -->

### Phase 4: Integration & polish

- [x] T018 Make the full suite green: `just lint`, `just test-backend`, `just test-frontend`, frontend type check (`cd app/frontend && npx tsc --noEmit`), `just test-e2e` for the touched specs (`settings-agents`, `agent-preset-card`, and any other stub user), `just build` <!-- R15 -->
- [x] T019 Re-measure gig runs with the logging-wrapper method from the intake (gig built from gig `main` at `/tmp/claude-1000/-home-sahil-code-sahil87-hexokit-worktrees-sc-k1/826bd99e-1d3a-4c18-a0fc-286761ce98ec/scratchpad/bin/gig`, rebuild from `/home/sahil/code/sahil87/gig` `origin/main` via `git archive` if missing; temp `$HOME`; throwaway test file in `internal/gigsettings`, deleted afterwards) for open (Show), one field edit (Put), duplicate (Duplicate) and record the counts and argv in `## Notes` (expect 1 / 2 / 2) <!-- R1 R2 R3 -->
- [x] T020 [P] `docs/specs/api.md` § Gig Presets: show shape, write reply shape (ls-only refresh), `field` on `400`, duplicate as one `cp --description` <!-- R17 --> <!-- rework: restore still-true facts dropped from docs/specs/api.md (validation before exec, the 502 classes, refused rename touches no tmux option, listing-failure 502 message); revert churn on unchanged routes; straight apostrophes -->

## Execution Order

- T001–T006 precede T007; T007 (the `test:` commit) precedes every Phase 2/3 task.
- T008 blocks T009 blocks T010. T012 blocks T013–T017. T014 blocks T015. T015 blocks T017.
- T018 and T019 run after all implementation tasks.

## Acceptance

### Functional Completeness

- [x] A-001 R1: `Client.Show` runs exactly `gig preset show <name> --json` (1 call) and returns `editable`, `applies`, `options` with nil-normalization
- [x] A-002 R2: Put/Duplicate/Rename/Delete/Use refresh with exactly one `gig preset ls --json` and answer `WriteResult`; `preset` present for put/cp/mv, absent for rm/use
- [x] A-003 R3: `Duplicate` runs exactly `gig preset cp <from> <to> --description <text> --json` then ls (2 calls), never show/put
- [x] A-004 R4: `RefusedError.Field` carries gig's `field`; `Message` unchanged; empty when absent
- [x] A-005 R5: show/write routes answer the new shapes; refusal `400` bodies carry `field` only when gig gave one
- [x] A-006 R6: `ApiError.field`, `GigPresetDefinition.editable/options`, `GigPresetWrite` exist and are used by all five write functions
- [x] A-007 R7: after a successful write the panel keeps roles/clis and does not call `getGigPresets`
- [x] A-008 R8: one `showGigPreset` per open; none after a write; duplicate/rename/New open from the reply
- [x] A-009 R11: `isReadOnlyPreset` reads `editable`; editor read-only/tag/Rename/Delete from the document; list tag and palette use the named source predicate
- [x] A-010 R12: effort choices come from `options[role].efforts`; the old pinned-model/`can.effort` rule is gone
- [x] A-011 R13: a refusal with `field` is shown at its row/cell, once; without, on the sending row; cleared on next write
- [x] A-012 R14: `rk doctor` has the gig version check with min `v0.5.0`, missing gig skipped, dev passes
- [x] A-013 R15: backend fixtures, browser stub and refusal-scripting demos use the new shapes with `field`
- [x] A-014 R17: `docs/specs/api.md` § Gig Presets matches the new contract

### Behavioral Correctness

- [x] A-015 R2: a field edit costs 2 gig runs (put + ls) and duplicate 2 (cp + ls), measured with the logging wrapper and recorded in `## Notes`; open costs 1
- [x] A-016 R12: a role whose model is inherited offers gig's listed efforts for that model (test with an effort absent from `can.effort`)

### Removal Verification

- [x] A-017 R1: `showResult`, the per-role `who` loop and the `role ls` read in `Show` are gone; no unused constants remain
- [x] A-018 R3: duplicate's show/put/`PartialWriteError` path is gone (`PartialWriteError` still used by rename/delete)
- [x] A-019 R8: the editor's revision-driven re-read (`version` prop / `useDefinition(name, version)`) is gone

### Scenario Coverage

- [x] A-020 R9: a test shows the editor renders the same values for a preset with inherited fields (own values selected, `↳` inherit labels, `roles` order)
- [x] A-021 R10: a test shows a refused write leaves values unchanged with gig's message
- [x] A-022 R12: a test shows no effort select for a no-effort CLI (and the select kept when an own effort is saved)
- [x] A-023 R13: unit and e2e tests show `field: roles.review.effort` on the review row's effort cell
- [x] A-024 R16: the branch has a `test:` commit containing only tests/fixtures/stub/demos, ahead of the implementation commit(s)

### Edge Cases & Error Handling

- [x] A-025 R1: an unresolved role (absent from `applies`/`options`) leaves its row unlocked with no effort choices beyond inherit/own, and its warning passes through
- [x] A-026 R13: a refusal naming a role not in the table, or `name`, falls back to the sending row — `editorField` (src/lib/agent-presets-editor.ts); component tests cover `field: "name"` and `field: "roles.ghost.effort"` landing on the sending row
- [x] A-027 R7: a failed write still re-reads the full list and rethrows (partial rename/delete safety)

### Code Quality

- [x] A-028 Pattern consistency: new code follows naming and structural patterns of surrounding code (`gigsettings` error types, `doctor_gig.go` seam pattern, `settings-agents-*` component conventions)
- [x] A-029 No unnecessary duplication: existing utilities reused (`dedupe`, `decodeResult`, `useRowWrite`, `TextSettingError`, `testutil.GigScriptOnPath`) — and the doctor version compare reuses `updatecheck.AnyIncrease` (no new module dependency)
- [x] A-030 Subprocess safety: the doctor version read and the cp call use `exec.CommandContext`/`gigsettings.Exec` with argv slices and timeouts (Constitution I, Process Execution)
- [x] A-031 Frontend type narrowing: `field` and `editable` handled with type guards, no `as` casts
- [x] A-032 No magic strings: the minimum gig version, field-path prefixes and the no-effort label are named constants — `minGigPresetVersion`, `NO_EFFORT_TITLE`, and `PRESET_FIELDS` / `ROLE_FIELD_PREFIX` / `ROLE_FIELDS` / `roleFieldPath` in src/lib/agent-presets-editor.ts, shared by the parser (`editorField`) and the builder (`RoleRow`); round trip unit-tested
- [x] A-033 Comments state constraints only (no narration, no change IDs); Playwright tests carry Proves/Steps comments
- [x] A-034 Tests cover all added/changed behavior; `just lint`, backend, frontend, touched e2e specs and `just build` pass — rework cycle 1: lint 0 issues, `just check` clean, `just test-backend` green (rk/api, cmd/rk, gigsettings, cron, updatecheck), `just build` ok; `just test-frontend` 6713/6714 with the one failure the `layout-drop` N=4 exhaustive sweep timing out (untouched code; it timed out in every run on this host at load ~19); touched e2e specs 54/55 in the combined run, the miss being the deep-link reload test whose Settings dialog had not rendered inside its 10 s budget, and `settings-agents` 35/35 when re-run alone

## Notes

- Check items as you review: `- [x]`
- All acceptance items must pass before `/fab-continue` (hydrate)
- If an item is not applicable, mark checked and prefix with **N/A**: `- [x] A-NNN **N/A**: {reason}`
- Before counts (intake): open 7, field edit 11, duplicate 13.
- Measured against gig `origin/main` (`d1a1b09`) with temporary home and state directories and a wrapper that records each argv element.
  - Open (1 run) — `preset show mine --json`.
  - Field edit (2 runs) — `preset put mine --json`, then `preset ls --json`.
  - Duplicate (2 runs) — `preset cp mine mine-copy --description "Night shift" --json`, then `preset ls --json`. The description was one argv element.
  - The same binary refused an unsupported review effort with `field: roles.review.effort`.
- PR evidence (`just demo … --before`, desktop + mobile) is produced at ship by `/git-pr`, not in apply.

## Deletion Candidates

- `app/frontend/src/api/client.ts:1967` `GigModel.efforts` — no SPA reader remains now that effort choices come from the preset document's `options` (the old `effortChoices` was its only consumer); keep only if the type should mirror `GET /api/gig/models` verbatim (same for `Model.Efforts` in `app/backend/internal/gigsettings/types.go:118`)
- `app/frontend/src/api/client.ts:1915` `GigCli.can.effort` — the role table now reads only CLI names from `clis`; nothing in `src/` reads `can.effort` any more
- `app/backend/internal/gigsettings/gigsettings_test.go:48` `listRules()` in write tests (`TestPut_descriptionOnlyPresetOmitsEmptyFields`, `TestPut_dropsRolesWithNoSetting`, rename/delete tests) — still registers `role ls` and `clis` rules that no write path runs; the `preset ls` rule alone is what these tests need

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Confident | The `test:` commit is made by the apply worker itself mid-apply (T007); the implementation is committed by the apply-exit boundary | Plan Rule 4 requires tests committed first; the boundary commit only runs after apply | S:70 R:70 A:75 D:70 |
| 2 | Confident | Rename also seeds the editor from mv's reply and Delete re-opens via one `show` | Plan: mv returns the same document; delete has no document to show | S:65 R:85 A:75 D:70 |
| 3 | Confident | The doctor check fails (not warns) on gig older than v0.5.0 | Plan: hexokit does not support older gig; doctor's existing gig check fails on a real problem | S:60 R:85 A:70 D:60 |
| 4 | Confident | The New form's put reply seeds the new preset's editor too | Same reasoning as duplicate; avoids a needless show | S:60 R:85 A:80 D:75 |

4 assumptions (0 certain, 4 confident, 0 tentative).
