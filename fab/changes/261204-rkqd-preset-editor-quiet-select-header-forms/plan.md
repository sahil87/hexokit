# Plan: Preset Editor — In-Place List Selection and In-Header Rename/Duplicate Forms

**Change**: 261204-rkqd-preset-editor-quiet-select-header-forms
**Intake**: `intake.md`

## Requirements

Frontend only (`app/frontend/`). File paths below are relative to `app/frontend/` unless they start with another top-level directory.

### Settings: Quiet address updates

#### R1: `openSettings` can update the address without an arrival
`openSettings` SHALL accept an optional second argument `{ quiet?: boolean }`. While Settings is open, a quiet request for a different address MUST replace the `?settings=` value (history `replace`, as in-place address changes do today) and record that address as quietly reached. A quiet request for the address already showing MUST be a no-op and MUST NOT increment `arrival`. Any non-quiet `openSettings` request (including `setActiveTab`) and `closeSettings` MUST clear the quiet record. The record MUST be in-memory only, so reload, Back/Forward and a pasted link are arrivals. A quiet request while Settings is closed SHALL behave as an ordinary open.

- **GIVEN** Settings is open at `agents/preset/a`
- **WHEN** `openSettings(agentPresetAddress("b"), { quiet: true })` is called
- **THEN** the address becomes `agents/preset/b` with a replaced history entry
- **AND** `arrival` is unchanged

- **GIVEN** Settings is open at `agents/preset/b`, reached quietly
- **WHEN** `openSettings(agentPresetAddress("b"))` is called without `quiet`
- **THEN** `arrival` increments and the quiet record is cleared, so the place receives a full arrival

- **GIVEN** Settings is open at `agents/preset/b`
- **WHEN** `openSettings(agentPresetAddress("b"), { quiet: true })` is called
- **THEN** nothing changes: no navigation and no `arrival` increment

#### R2: The anchor resolver skips the arrival for a quietly reached address
`useSettingsAnchor` MUST skip the whole arrival when the current address was reached quietly: no `scrollTop` reset, no target resolution, no `scrollIntoView`, no focus move, no focus-keeper and no `rk-settings-anchor-flash`. The previous arrival's cleanup MUST still run on the address change (pending-target observer disconnected, focus-keeper stopped, flash removed). The quiet record MUST NOT be a trigger of the resolver effect: setting or clearing it while the address is unchanged MUST NOT re-run the arrival. Reading it MUST be a pure read (not consume-once), so a StrictMode effect replay stays quiet.

- **GIVEN** an arrival at `agents/preset/a` focused the editor's Rename button and installed the focus-keeper
- **WHEN** the address changes quietly to `agents/preset/b`
- **THEN** the panel's `scrollTop` is unchanged, nothing is scrolled into view, focused or flashed
- **AND** a later DOM mutation does not pull focus into the editor

#### R3: A same-tab arrival whose target is present does not jump to the top first
On a non-quiet arrival `useSettingsAnchor` SHALL reset the panel's scroll to the top only when (a) the address has no anchor (a tab-top request), (b) the tab changed or Settings just opened, or (c) the anchored target is not present in the panel at arrival (including an unknown place). When the tab is unchanged and the target is already present, it MUST leave `scrollTop` alone and scroll the target into view from the current position. Focus and flash behavior of every arrival is unchanged.

- **GIVEN** the Agents panel is scrolled down and a Rename completes, moving the address to `agents/preset/<new>` whose editor publishes its anchor on first render
- **WHEN** the arrival runs
- **THEN** `scrollTop` is not set to 0 before the editor is scrolled into view, focused and flashed

- **GIVEN** a same-tab request for the tab top, or for a section that does not exist
- **WHEN** the arrival runs
- **THEN** the panel's scroll resets to the top, as today

### Presets: List selection

#### R4: Selecting a preset in the list is an in-place selection
Selecting a row of the "All presets" listbox (click, Enter or Space) MUST update the address quietly (R1) at every viewport width, clear any pending action (`pendingAction`) and any `writtenPreset`, and leave DOM focus on the selected row — focusing it explicitly when the engine did not focus the button on click. The keyboard model is unchanged: ArrowDown/ArrowUp move focus between rows and wrap; selection does not follow focus.

- **GIVEN** the Agents panel is scrolled so the Presets section is in view and preset `a` is selected
- **WHEN** the user clicks the row for preset `b`
- **THEN** `?settings=agents/preset/b`, the editor shows `b`, the panel's `scrollTop` is unchanged, no element carries `rk-settings-anchor-flash`, and the `b` row has focus
- **AND** pressing ArrowDown moves focus to the next row in the list

- **GIVEN** a Rename form or Delete confirm is open for preset `a`
- **WHEN** the user selects preset `b` in the list
- **THEN** the form or confirm closes and `b` is shown

#### R5: Every other preset navigation stays an arrival
Completion of New / Duplicate / Rename / Delete (`runAndChoose`), `startAction` moving to a preset's address, `+ New preset`, and Cancel on the New form MUST keep requesting their address non-quietly.

- **GIVEN** the user submits the Duplicate form
- **WHEN** the write succeeds
- **THEN** the copy's address is requested without `quiet` and the copy's editor is scrolled into view, focused and flashed

### Presets: In-header forms

#### R6: Rename opens in the editor header
The Rename form MUST render inside the editor (`data-testid="preset-editor"`) header row, with the name in `Editing <name>` replaced by the name input (prefilled with the current name, selected), followed by **Save** and **Cancel**. While it is open the Rename / Duplicate / Delete buttons MUST NOT be rendered, and no form bar is rendered above the list + editor grid. The `Editing` label and the source badge stay. Existing rules are kept: same-name submit closes without a request; `presetNameError` refusals POST nothing; the note `Used by <…>; they follow the new name.` shows when the preset is in use; Enter submits; one `renameGigPreset(from, to)` request; a refused rename shows the message inline; there is no blur-commit. The error and the note take full-width lines inside the header.

- **GIVEN** an editable preset `night-shift` is shown
- **WHEN** the user activates Rename
- **THEN** the header shows `Editing [night-shift]` with the text selected, plus Save and Cancel, and no Rename / Duplicate / Delete buttons
- **AND** the list and editor do not move down

#### R7: Duplicate opens in the editor header and asks only for a name
The Duplicate form MUST render in the same header row as `Duplicate <name> as [name input]` with **Create copy** and **Cancel**, replacing the `Editing <name>` label and the three buttons. The name is prefilled by `duplicateName` and selected. No description input is rendered. The request MUST send the source preset's description (the loaded definition's when present, else the list row's), and `Copy of <name>` when that is blank. `duplicateGigPreset(from, to, description)` keeps its signature. Duplicate stays available on shipped/read-only presets.

- **GIVEN** the shipped preset `codex` with description `OpenAI Codex for session and worker`
- **WHEN** the user activates Duplicate and presses Create copy
- **THEN** one request `duplicateGigPreset("codex", "codex-copy", "OpenAI Codex for session and worker")` is sent and the copy opens selected

- **GIVEN** a preset `bare` whose description is blank
- **WHEN** the user duplicates it
- **THEN** the request carries the description `Copy of bare`

#### R8: New and Delete are unchanged
The New-preset form MUST keep its bar above the list, the **Create** verb and its required description input. `+ New preset` MUST stay disabled while any name form is open. The Delete confirm MUST keep rendering in the pane body through the `confirm` slot.

- **GIVEN** the Presets section
- **WHEN** the user activates `+ New preset`
- **THEN** the form renders above the list with name and description inputs and a Create button

#### R9: Focus-owner, arrival and intent contracts survive the move
The in-header form MUST keep `FOCUS_OWNER_ATTR` and its initial-focus rule (yield while a higher modal owns focus). While a Rename/Duplicate form is open, an arrival at the preset's address MUST put focus in the form's name input, never on a header button, and MUST NOT wait for the editor's definition read. The form MUST open immediately, including before the definition has loaded. A palette intent (`Settings: Rename/Duplicate agent preset…`) MUST open the form in the header with focus in the name input and MUST bring the form itself into view (not the Presets section top).

- **GIVEN** the palette runs `Settings: Rename agent preset…` for `night-shift` while the panel is scrolled elsewhere
- **WHEN** the palette closes
- **THEN** the in-header Rename form is visible in the panel and its name input has focus

#### R10: Closing a header form returns focus to its trigger
Cancel and Escape on an in-header form MUST close only the form (Escape does not close Settings) and return focus to the header button the form replaced (Rename → Rename, Duplicate → Duplicate) once the buttons are rendered again.

- **GIVEN** the Rename form is open in the header
- **WHEN** the user presses Escape
- **THEN** the form closes, Settings stays open, and the Rename button has focus

#### R11: Accessible name and stable test hooks
The in-header form container SHALL be a labelled group (`Rename <name>` / `Duplicate <name>`). `data-testid="preset-name-form"` on the form container, `aria-label="Preset name"` on the name input, `aria-label="Preset description"` on New's description input and `data-testid="preset-editor"` on the editor MUST be kept.

- **GIVEN** the Duplicate form is open for `codex`
- **WHEN** assistive technology reads the form
- **THEN** it is announced as the group `Duplicate codex` containing the `Preset name` input

### Verification

#### R12: Tests cover the new behavior and pin the unchanged arrivals
Unit and Playwright tests MUST cover R1–R11. Every added or modified Playwright `test()` MUST carry an updated `Proves:` / `Steps:` JSDoc with no change IDs. The existing real-arrival e2e cases MUST keep passing unchanged.

- **GIVEN** the change is implemented
- **WHEN** `just test-frontend` and `just test-e2e` run
- **THEN** both pass, including the deep-link, late-fab-response, phone-drawer and missing-preset cases in `tests/e2e/settings-agents.spec.ts`

#### R13: A demo spec exists for PR evidence
A demo spec under `tests/demo/` MUST show (1) selecting several presets with the panel scrolled and (2) Rename → Save and Duplicate → Create copy in the header, and MUST branch on `process.env.DEMO_VARIANT === "before"` wherever base and new UI differ so `just demo <name> --before` records both. `tests/demo/settings-agents-gig.demo.ts` MUST keep working against the new UI.

- **GIVEN** the demo spec
- **WHEN** `just demo <name> --before` runs
- **THEN** it produces before/after videos for the desktop and mobile projects

### Non-Goals

- No Go/backend, HTTP API or gig contract change.
- No change to the New-preset flow or the Delete confirm beyond R8.
- No selection-follows-focus in the list.
- No change to which surfaces deep-link to a preset, to the palette entries or to the address grammar.

### Design Decisions

#### List selection is a quiet address update, not an arrival
**Decision**: `openSettings` takes a `quiet` option that only the preset list passes; `useSettingsAnchor` skips the arrival for an address reached that way.
**Why**: The address lives in the URL, so the resolver cannot tell a click from a deep link; an opt-in flag keeps every other caller's arrival behavior and keeps presets addressable.
**Rejected**: Keeping selection in component state without updating the URL — reload and copied links would lose the selected preset.
*Introduced by*: 261204-rkqd-preset-editor-quiet-select-header-forms

#### Rename and Duplicate forms replace the header buttons
**Decision**: The Rename and Duplicate forms render in the editor header in place of the Rename / Duplicate / Delete buttons; submit labels are `Save` and `Create copy`; Duplicate copies the description silently.
**Why**: The trigger is never on screen beside a submit button with the same label, nothing above the list shifts, and it matches the inline tab rename on the heading.
**Rejected**: Relabel-only (Save / Create copy with the header buttons disabled) — it keeps the layout shift and the form far from its trigger.
*Introduced by*: 261204-rkqd-preset-editor-quiet-select-header-forms

#### Scroll reset depends on tab change and target presence
**Decision**: The pre-scroll reset to the top runs for a tab-top request, a tab change or open, or a target not yet present; a same-tab arrival with its target present scrolls from the current position.
**Why**: Completion arrivals should show where the write landed without jumping to the top and back, while the tab-top reset and the unknown-place fallback stay.
**Rejected**: Reset only when the tab changed — it would break the same-tab tab-top reset and the unknown-place fallback.
*Introduced by*: 261204-rkqd-preset-editor-quiet-select-header-forms

## Tasks

### Phase 1: Setup

- [x] T001 Run `just setup` in this worktree (`app/frontend/node_modules` is absent) so Vitest, Playwright and the demo rig are available <!-- R12 -->

### Phase 2: Core Implementation

- [x] T002 Add the `quiet` option and the in-memory quiet record to `openSettings` in `src/contexts/settings-dialog-context.tsx` (`SettingsDialogState`, provider, `INERT_SETTINGS_DIALOG`); expose the record so the resolver can read it without it being an effect dependency; mirror the option in `src/test-utils/settings-dialog.tsx` <!-- R1 --> <!-- rework: a quiet request for the place already showing must cancel a pending arrival there without changing the URL or bumping arrival (A-013) -->
- [x] T003 Honor the quiet record in `src/hooks/use-settings-anchor.ts` and pass it from `src/components/settings-dialog.tsx` (the `useSettingsAnchor(address, overlayRef, arrival)` call) <!-- R2 --> <!-- rework: a quiet selection must cancel the previous arrival's in-flight smooth scroll and its pending-target observer (A-004, A-013) -->
- [x] T004 Replace the unconditional `panel.scrollTop = 0` in `src/hooks/use-settings-anchor.ts` with the R3 rule (tab-top request, tab change/open, or target absent at arrival) <!-- R3 -->
- [x] T005 Widen the `onOpenAddress` prop type through `src/components/settings-agents-panel.tsx` and `src/components/settings-agent-presets.tsx`; give `PresetList` its own selection handler in `settings-agent-presets.tsx` that clears `pendingAction`/`writtenPreset`, requests the address quietly and focuses the selected row; keep `runAndChoose`, `startAction`, `+ New preset` and Cancel-New non-quiet <!-- R4, R5 --> <!-- rework: a click on the still-selected row during a pending Rename or Duplicate write must not drop the completion's destination request (A-005) -->
- [x] T006 Give `NameForm` in `src/components/settings-agent-preset-forms.tsx` an in-header presentation: labelled group, optional leading title, no description input when not asked, `FOCUS_OWNER_ATTR` and the initial-focus rule kept, full-width error and note rows <!-- R6, R11 -->
- [x] T007 Add a header-form slot to `PresetEditor` in `src/components/settings-agent-preset-editor.tsx`: when set it replaces the name (Rename) or the whole `Editing <name>` label (Duplicate) and the three buttons; hold refs to Rename and Duplicate and return focus to the right one when the form closes <!-- R6, R10 -->
- [x] T008 In `src/components/settings-agent-presets.tsx` render the Rename and Duplicate forms through the editor's header slot with verbs `Save` / `Create copy`; drop the description input from Duplicate and send the source description or `Copy of <name>`; keep the New form as the bar above the list; keep the form as the arrival anchor owner while open; make `applyIntent` bring the form into view <!-- R7, R8, R9 -->

### Phase 3: Integration & Edge Cases

- [x] T009 [P] Extend `src/contexts/settings-dialog-context.test.tsx` for the quiet option (replace without arrival, no-op on the showing place, non-quiet afterwards arrives) <!-- R1 -->
- [x] T010 [P] Extend `src/hooks/use-settings-anchor.test.tsx`: quiet change does not reset/scroll/focus/flash and ends the previous keeper and flash; explicit re-request of a quietly selected place is a full arrival; R3 cases (target present keeps scroll, tab-top and missing target reset) <!-- R2 --> <!-- rework: cover cancelling an in-flight smooth scroll and a pending-target observer on a quiet selection -->
- [x] T011 [P] Update `src/components/settings-agent-presets.test.tsx`, `src/components/settings-agent-preset-forms.test.tsx`, `src/components/settings-agents-panel.test.tsx` and `src/components/settings-dialog.test.tsx` for quiet list selection, the in-header forms, the labels, Duplicate's description, focus return and the accessible group name <!-- R12 --> <!-- rework: cover reselecting the showing row during a held definition read and during a held rename write -->
- [x] T012 Update `tests/e2e/settings-agents.spec.ts` (create/edit/duplicate/rename/delete, shipped read-only, rename bindings, palette entries) and add a test for in-place list selection (scrollTop kept, focus on the row, no flash, URL updated, ArrowDown continues); check `tests/e2e/settings-dialog.spec.ts` against R3; update intent comments <!-- R12 --> <!-- rework: run the no-flash selection assertion with motion enabled after proving a real arrival flashes; add the 375 px mid-arrival click case -->
- [x] T013 Update `tests/demo/settings-agents-gig.demo.ts` for the header form and add `tests/demo/preset-editor-select-forms.demo.ts` covering list selection with the panel scrolled plus Rename → Save and Duplicate → Create copy, branching on `DEMO_VARIANT` <!-- R13 -->

### Phase 4: Polish

- [x] T014 Run the gates: `cd app/frontend && npx tsc --noEmit`, `just test-frontend`, `just test-e2e` for the `settings-agents` and `settings-dialog` specs, `just build`; fix what they surface <!-- R12 -->
- [x] T015 Record PR evidence with `just demo preset-editor-select-forms --before` (desktop and mobile); leave the videos in `.demo/` and paste the script's printed PR-body block and `gh pr edit --attach` line under `## Notes` <!-- R13 -->

## Execution Order

- T002 blocks T003 and T005; T006 and T007 block T008
- T009–T011 are independent of each other; T012 and T013 need T002–T008
- T015 needs T013 and a passing T014

## Acceptance

### Functional Completeness

- [x] A-001 R1: `openSettings` accepts `{ quiet }`; a quiet request replaces the address without incrementing `arrival`, and the inert default and the test provider accept the option

  The URL-adapter tests verify history replacement for a different quiet address. For the displayed address, reselection cancels pending arrival work and preserves the router location, history length and arrival counter.

- [x] A-002 R2: `useSettingsAnchor` performs no scroll reset, scroll-into-view, focus, keeper or flash for a quietly reached address

  A quiet request invokes the active resolver’s cleanup synchronously, including for the displayed address. The pending-target, focus-keeper and StrictMode tests cover cleanup and replay.

- [x] A-003 R3: The pre-scroll reset runs only for a tab-top request, a tab change/open or an absent target

  The resolver checks the tab, anchor and target presence. Same-tab target, tab-top and missing-target unit cases passed.

- [x] A-004 R4: Selecting a list row updates `?settings=` to the preset, shows its editor, and leaves scroll position and row focus unchanged

  The 375 px browser test kept the URL, editor and row focus aligned and held the panel at the offset recorded during the click. In an independent Chromium pointer check, `scrollTop` was 269 at selection and still 269 after the previous animation would have finished. `use-settings-anchor.ts` stops that animation with an instant scroll to the current position. Dismissing New can still change the numeric offset as the browser keeps the selected row at the same screen coordinate when the form bar disappears.

- [x] A-005 R5: Completion, `startAction`, `+ New preset` and Cancel-New request their address without `quiet`

  `selectPreset` now invalidates the pending write only when the destination changes. After a held rename from `mine` to `renamed`, reselecting `mine` led to the new URL, selected row and editor with Rename focused. The unit case for choosing a different row kept that row selected when the response arrived.

- [x] A-006 R6: The Rename form renders inside `preset-editor`'s header with the prefilled, selected name input and Save / Cancel; the three header buttons are absent while it is open

  The header slot replaces all three triggers. The Rename unit cases verify the badge, selected name and Save/Cancel controls.

- [x] A-007 R7: The Duplicate form renders in the header as `Duplicate <name> as` with Create copy / Cancel and no description input

  The shipped-preset unit and browser cases verify the labelled Duplicate group, unique prefill, Create copy, and absence of a description input.

- [x] A-008 R8: The New form is a bar above the list with Create and a required description; Delete's confirm renders in the pane body

  Inspected the New form before the grid and the Delete confirm in the editor body. Both viewport workflows passed.

- [x] A-009 R9: A palette Rename/Duplicate intent opens the header form with focus in the name input and the form in view

  The palette test held the definition response and verified the Rename group in the viewport with input focus. Duplicate uses the same form and intent scroll.

- [x] A-010 R10: Cancel and Escape close the form and focus the button it replaced

  The unit tests verify Rename after Escape and Duplicate after Cancel, including delayed enablement. The browser also verified Escape kept Settings open.

- [x] A-011 R11: The header form is a group named `Rename <name>` / `Duplicate <name>` and the four test hooks are present

  The shared form provides the group name and input labels. The editor and form test IDs are exercised by both viewport workflows.

- [x] A-012 R13: `tests/demo/preset-editor-select-forms.demo.ts` exists, branches on `DEMO_VARIANT`, and `settings-agents-gig.demo.ts` matches the new UI

  The demo branches on `DEMO_VARIANT`, and the gig demo targets the header. All four before/after recordings contain a video stream of more than 12 seconds.


### Behavioral Correctness

- [x] A-013 R4: A click on a list row no longer moves focus to the editor's Rename/Duplicate button and no longer flashes the editor

  With the deep-linked `mine` definition held, reselecting its row canceled the pending observer. In Chromium, releasing the response enabled Rename while the row kept focus and the editor stayed free of the flash class.

- [x] A-014 R1: A click on the already-selected row no longer re-runs the arrival (no `arrival` increment)

  The URL-adapter test verifies that same-place reselection cancels the active resolver while retaining the same history location, history length and arrival counter.

- [x] A-015 R7: Duplicate sends the source description without asking for one

  The shipped-preset write test verifies exactly one request with the loaded source description. The pending-read case uses the list description.

- [x] A-016 R6: Opening Rename or Duplicate no longer inserts a bar above the list + editor grid

  The Rename and Duplicate forms share the editor header slot. New is the only form rendered above the grid.


### Scenario Coverage

- [x] A-017 R2: A unit test shows a quiet change after an arrival stops the previous focus-keeper and removes a flash in flight

  The hook test verifies cleanup of the previous focus-keeper, flash and scroll. Replacing the old focused control after quiet selection leaves focus on the body.

- [x] A-018 R4: An e2e test selects presets with the panel scrolled and asserts `scrollTop`, row focus, absence of the flash class, the URL, and ArrowDown continuing in the list

  The desktop and phone browser cases enable motion, observe a real deep-link flash, and watch for a flash throughout quiet selection. Both passed the URL, focus, scroll and ArrowDown checks.

- [x] A-019 R12: The deep-link, late-fab-response, phone-drawer and missing-preset e2e cases pass unchanged

  The unchanged deep-link, reload, delayed-response, phone-drawer and missing-preset cases passed in the two-spec run.

- [x] A-020 R6: Unit tests cover same-name close, a name refusal with no request, the in-use note and an inline write refusal in the header form

  The Rename unit cases exercise same-name dismissal, invalid-name refusal without a request, the binding note and a write error inside the form.


### Edge Cases & Error Handling

- [x] A-021 R1: A non-quiet request for a quietly selected place is a full arrival; a quiet request while Settings is closed opens it normally

  The URL-adapter tests cover a quiet open from closed, explicit same-place re-request and Back/Forward. The hook test verifies focus and flash on re-request.

- [x] A-022 R7: Duplicating a preset with a blank description sends `Copy of <name>`

  The pending-definition Duplicate unit test verifies exactly one write carrying `Copy of claude` for a blank list description.

- [x] A-023 R9: The header form opens and takes focus while the editor's definition is still loading

  The gated palette browser test observed the focused name input before releasing the preset definition and checked it again afterward.

- [x] A-024 R3: A same-tab request for the tab top and for a missing section still resets scroll to the top

  The hook test seeded a nonzero scroll position for a missing same-tab section and a tab-top request. Both reset it.

- [x] A-025 R4: Selecting a row while a Rename form or Delete confirm is open closes it

  The updated desktop and phone cases passed with motion enabled. Choosing another row dismissed the open Rename form or Delete confirm and kept focus on that row.


### Code Quality

- [x] A-026 Pattern consistency: New code follows the naming and structural patterns of the surrounding settings components (slot props like `confirm`, shared button classes)

  The header slot uses the existing form, button classes and confirm-slot convention.

- [x] A-027 No unnecessary duplication: One `NameForm` serves New, Rename and Duplicate; no second form component or copied validation

  New, Rename and Duplicate use `NameForm`, `presetNameError` and the same submit/error path.

- [x] A-028 Readability: No god functions; `PresetsSection`, `PresetEditor` and `useSettingsAnchor` stay readable after the change

  Reviewed the section’s navigation handlers, editor header slot and anchor effect. The form validation and persistence paths remain identifiable.

- [x] A-029 Type narrowing: No new `as` casts where a guard or discriminated union works

  `just check` passed. The new test’s `as const` preserves literal types, and no new unchecked narrowing cast was introduced.

- [x] A-030 Named constants: New user-visible strings (`Save`, `Create copy`, `Copy of`) are named constants, not repeated literals

  `RENAME_VERB`, `DUPLICATE_VERB` and `COPY_DESCRIPTION_PREFIX` define the three labels in `settings-agent-presets.tsx`.

- [x] A-031 Comments: New comments state constraints the code cannot show; none narrate, address the reviewer or cite change IDs / PR numbers

  The new focus and history comments explain delayed trigger enablement and same-address traversal. The Playwright comments describe the scenarios and steps.

- [x] A-032 Tests included: The changed behavior is covered by unit tests and Playwright e2e tests with intent comments

  The three new Playwright cases passed, and each has a Proves/Steps comment. The initial runs had two unit failures and two browser timeouts. The full unit rerun passed all 6,737 tests with three workers. The two browser cases passed with the original timeout on rerun, bringing coverage to 61 of 61.

- [x] A-033 No client polling and no new routes are introduced

  The production diff uses the existing route search parameter, history subscription and observer lifecycle.


## Notes

- Check items as you review: `- [x]`
- All acceptance items must pass before `/fab-continue` (hydrate)
- If an item is not applicable, mark checked and prefix with **N/A**: `- [x] A-NNN **N/A**: {reason}`

The recordings show scrolled preset selection, Rename → Save, and Duplicate → Create copy on desktop and mobile.

### Before

**Desktop**

![](.demo/preset-editor-select-forms-before-desktop.webm)

**Mobile**

![](.demo/preset-editor-select-forms-before-mobile.webm)

### After

**Desktop**

![](.demo/preset-editor-select-forms-after-desktop.webm)

**Mobile**

![](.demo/preset-editor-select-forms-after-mobile.webm)

```sh
gh pr edit --attach .demo/preset-editor-select-forms-before-desktop.webm --attach .demo/preset-editor-select-forms-before-mobile.webm --attach .demo/preset-editor-select-forms-after-desktop.webm --attach .demo/preset-editor-select-forms-after-mobile.webm
```

## Deletion Candidates

- `app/frontend/src/components/settings-agent-presets.tsx:169` — After the list gained its own selection handler, `runAndChoose` became the sole caller of `choose`. Its three success updates could live beside the completion guard.

## Deferred Findings

- should-fix — `docs/memory/run-kit/ui/dialogs-and-state.md:189` — During hydrate, update the scroll-reset rule and quiet list selection, the form layout and copy description at line 231, and the preset-list exception to Delete’s inert layer in docs/memory/run-kit/ui/focus-ownership.md:61.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Confident | A quiet request while Settings is closed behaves as an ordinary open (arrival) | The intake defines quiet only for in-place changes while open; nothing has been "selected in place" before the dialog exists | S:45 R:90 A:75 D:75 |
| 2 | Confident | The quiet record is exposed from the context as a stable ref-like reader, not as state, and is cleared by any non-quiet request and by close | Intake's pitfall: the record must not trigger the resolver effect and must survive a StrictMode replay | S:65 R:85 A:75 D:65 |
| 3 | Confident | PR evidence uses a new demo spec `preset-editor-select-forms.demo.ts` rather than extending `settings-agents-gig.demo.ts` | The existing spec demonstrates the gig contract; a focused spec keeps the before/after short and readable | S:45 R:95 A:75 D:60 |
| 4 | Confident | Duplicate's description comes from the loaded definition when present, else the list row | The row's description is what the form is seeded from today; the definition is fresher after an edit in the same session | S:50 R:90 A:75 D:65 |
| 5 | Certain | Recording the demo is an apply task; attaching it to the PR happens after the draft PR exists | Constitution § PR Evidence requires `gh pr edit --attach`, which needs a PR | S:75 R:90 A:85 D:85 |
| 6 | Confident | Preset list rows remain clickable during Delete. The confirmation still traps Tab and Escape and renders in the editor body. | Selecting a row must dismiss Delete under R4. The inert rule blocked that click, so only the list gets a dismissal exception. | S:60 R:90 A:85 D:70 |
| 7 | Confident | When a palette-opened Rename closes before the definition loads, return focus when Rename becomes enabled, provided focus is still on the body. | The normal trigger remains disabled while the definition loads. Delaying focus preserves both the loading behavior and the user's ability to move elsewhere. | S:60 R:90 A:85 D:75 |

7 assumptions (1 certain, 6 confident, 0 tentative).
