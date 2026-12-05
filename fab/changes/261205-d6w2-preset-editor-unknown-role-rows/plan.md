# Plan: Preset Editor Shows and Repairs Roles gig No Longer Knows

**Change**: 261205-d6w2-preset-editor-unknown-role-rows
**Intake**: `intake.md`

## Requirements

### Run Kit: Settings and gig Agent Presets

#### R1: Derive and resolve unknown saved roles

The editor MUST identify its own saved role keys with non-empty settings that are absent from gig's role list, in document order. A repair MUST preserve the rest of the body, replace a Move target's own settings wholesale, and omit the roles map if empty. Ordinary edits MUST keep the unknown keys.

- **GIVEN** a preset with a stale role, a configured target and an unrelated role
- **WHEN** a repair moves the stale role to the target
- **THEN** the target receives the exact stale settings, the stale key is omitted, and the unrelated role and preset fields are preserved.

#### R2: Show and repair unknown roles in the editor

The role table MUST show unknown rows after known rows on load, with plain-text values, an explanation and accessible unset values. On editable presets, native controls MUST stage one Remove or Move choice per row and send one guarded whole-preset put when Apply is activated with all choices made. Targets with own settings MUST disclose replacement and targets chosen elsewhere MUST be disabled. Actions MUST be absent for read-only presets and disabled during writes. Success MUST restore focus to the first moved-to CLI by document order, or the last known-role CLI after removals.

- **GIVEN** two stale roles in an editable preset
- **WHEN** the user stages a move and a removal and activates Apply
- **THEN** both keys are resolved in one put, the rows disappear, and the moved-to CLI receives focus.

#### R3: Place gig refusals on the relevant field

The guarded edit path MUST show gig's verbatim field refusal once, on the unknown row when gig names that row or its setting. Named known fields MUST keep their inline errors. Refusals without a visible field MUST fall back to the sending control, including Apply. Refused repairs MUST preserve the choices and document. Rename and Duplicate MUST continue to show refusals in their name forms.

- **GIVEN** the preset stores an unknown role
- **WHEN** an edit elsewhere is refused with that role's field path
- **THEN** the refusal appears once on the unknown row and the underlying preset is preserved.

### Run Kit: Browser Verification

#### R4: Mirror gig's stale-key contract in test doubles

Browser fixtures MUST allow stale keys on reads and report gig's field and wording when Put, Duplicate or Rename would retain them. A put with the stale keys removed MUST be allowed if otherwise valid.

- **GIVEN** a browser fixture with a saved role outside its role list
- **WHEN** a put retains the key or the fixture is renamed or duplicated
- **THEN** the stub returns HTTP 400 and preserves the saved state.

#### R5: Record and verify the repair

Playwright MUST exercise the refusal and keyboard repair flow and check the mobile layout. The demo MUST produce comparable Before and After recordings at 1280×800 and 375×812. The apply result MUST report the verification gates and recordings, including gaps. The later PR body MUST identify the gig CLI follow-up, the user-selected nature of the repair and the evidence.

- **GIVEN** the same stale preset on the base and changed apps
- **WHEN** the demo edits fast and attempts a repair
- **THEN** Before shows the refusal beneath fast and After shows it on the unknown row followed by a successful repair and edit.

### Non-Goals

- Automatic migration, a role-name mapping, direct editing of gig's files, or changes to gig and the backend.
- Repair of inherited stale roles from the child editor, or live refresh of an open document after an outside edit.

## Tasks

### Phase 1: Setup

- [x] T001 Mirror gig's unknown-role refusals in `app/frontend/tests/e2e/_gig-stub.ts` and add the saved unknown role fixture to `app/frontend/src/test-utils/gig-fixtures.ts`. <!-- R4 -->

### Phase 2: Core Implementation

- [x] T002 Implement and unit test unknown-row derivation and whole-body repair in `app/frontend/src/lib/agent-presets-editor.ts` and `app/frontend/src/lib/agent-presets-editor.test.ts`. <!-- R1 -->
- [x] T003 Render and wire staged repairs in `app/frontend/src/components/settings-agent-roles.tsx` and `app/frontend/src/components/settings-agent-preset-editor.tsx`, with coverage in `app/frontend/src/components/settings-agent-presets.test.tsx`. <!-- R2 -->
- [x] T004 Route refusals through visible role names in `app/frontend/src/lib/agent-presets-editor.ts` and `app/frontend/src/components/settings-agent-preset-editor.tsx`, and cover unknown fields and fallbacks in `app/frontend/src/lib/agent-presets-editor.test.ts` and `app/frontend/src/components/settings-agent-presets.test.tsx`. <!-- R3 -->

### Phase 3: Integration & Edge Cases

- [x] T005 Exercise the keyboard repair, write refusals, read-only display and phone layout in `app/frontend/tests/e2e/settings-agents.spec.ts`. <!-- R5 -->
- [x] T006 Create `app/frontend/tests/demo/preset-unknown-role.demo.ts`, record Before and After under `.demo/`, and run the gates from `fab/project/code-quality.md`. <!-- R5 -->

## Acceptance

### Functional Completeness

- [ ] A-001 R1: Derivation and repair follow the same non-empty own-role rules as the existing put body.
- [ ] A-002 R2: Editable presets show saved values and allow a single keyboard-accessible repair after every choice is set.
- [ ] A-003 R3: Refusals appear once at the named visible field or at the sending control.
- [ ] A-004 R4: Browser fixtures seed and show unknown roles and faithfully refuse writes retaining the key.
- [ ] A-005 R5: Both viewports have Before and After recordings, with gate results and any gaps recorded.

### Behavioral Correctness

- [ ] A-006 R1: Move replaces all target settings and Remove drops only the selected role.
- [ ] A-007 R2: A target claimed by another row is disabled and a preconfigured target discloses replacement.
- [ ] A-008 R3: A refused repair retains staged actions and the open document.
- [ ] A-009 R4: Rename and Duplicate refuse before mutating the fixture.

### Scenario Coverage

- [ ] A-010 R1: Unit coverage includes empty roles, missing documents, several repairs and input immutability.
- [ ] A-011 R2: Component coverage includes move, remove, read-only, multi-row gating and focus.
- [ ] A-012 R5: Playwright verifies load, refusal, a keyboard repair and a subsequent successful edit.

### Edge Cases & Error Handling

- [ ] A-013 R2: The role label, action, note and Apply fit at 375 px with the table at its initial horizontal position.
- [ ] A-014 R3: Known role fields, unnamed refusals and a role absent from the editor preserve their established routing.

### Code Quality

- [ ] A-015 Pattern consistency: The implementation follows existing native-control and guarded-write patterns.
- [ ] A-016 No unnecessary duplication: Shared body normalization and inline error components are reused.
- [ ] A-017 Readability and composition: Focused components and pure functions own their respective behavior.
- [ ] A-018 Type narrowing: Choice handling uses typed constants and narrowing.
- [ ] A-019 Durable writes: The editor adopts the document returned by gig after an accepted write.
- [ ] A-020 Evidence and tests: Unit, component and Playwright coverage accompany the just demo recordings.
- [ ] A-021 Named values: The choice sentinels and repair error field have named constants.
- [ ] A-022 Comment intent: Comments explain constraints and the Playwright intent blocks match the test bodies.

## Notes

- **Gates run for T006.** `just lint` passed. Go tests passed (on the retry inside `just test`). 6,830 frontend unit tests passed. `just check` and `just build` passed. The focused Settings > Agents Playwright checks passed, including the two new unknown-role cases. `just demo preset-unknown-role --before` recorded all four videos under `.demo/` (before and after, desktop and mobile).
- **`just test` did not pass.** Its browser phase ended with 667 passed, 8 skipped, 3 flaky and 10 failed out of 688. The 10 failures are 9 cases in `app/frontend/tests/e2e/compose-strip.spec.ts` and case (b) in `app/frontend/tests/e2e/focus-restore.spec.ts`. Every one times out clicking the status bar's `Compose` chip.
- **Why these are treated as outside this change.** Neither spec imports a file this change touches. The failing run's trace shows the e2e rig's windows carrying this worktree's active fab change (`fabChange: 261205-d6w2-…`, `fabStage: apply`), which puts the never-folding `fab` segment in the status bar while `compose` folds at priority 1. One of the compose cases passed in a replay at base commit `04f6be4a` in a worktree with no active change. The plan of `261205-5n1y-settings-scope-margin-marks` records the same failures (seven compose-strip cases and the compose focus-restore case). The link between the `fab` segment and the folded chip is an inference from that evidence; it was not isolated by a controlled run.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Confident | Keep one staged Apply flow for one or more unknown rows | Whole-document validation requires an atomic batch when several rows are present, and explicit activation protects keyboard users from accidental replacement | S:60 R:90 A:80 D:70 |
| 2 | Confident | Restore focus to the last known CLI after removals, with the Roles heading available when the role list is empty | The heading provides a focus destination if the roster has no CLI controls | S:50 R:90 A:75 D:65 |
| 3 | Confident | Use one browser regression for move and a second one for remove and read-only display | Keeps keyboard repair and read-only behavior independently diagnosable | S:65 R:95 A:80 D:75 |

3 assumptions (0 certain, 3 confident, 0 tentative, 0 unresolved).
