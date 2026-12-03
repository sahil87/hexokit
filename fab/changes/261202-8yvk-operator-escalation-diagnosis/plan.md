# Plan: Operator Escalation Diagnosis (evidence gathered into the escalation note, shown in the Needs-you row)

**Change**: 261202-8yvk-operator-escalation-diagnosis
**Intake**: `intake.md`

> Step S3 of `fab/plans/sahil/26-12-02-operator-quiet-runs.md` (main checkout). That plan's Decisions
> and Rules bind. **Review bar (plan Rule 4 — quoted in every review dispatch):** must-fix = merges,
> pushes, deletes or spawns the wrong thing; loses or corrupts state; crashes the CLI; breaks a plan
> requirement. Should-fix = everything else.

## Requirements

### Operator brief: escalation diagnosis

#### R1: An escalation is one diagnosis note and one notify
The embedded run rules (`app/backend/internal/operator/brief_rules.md`, § Notifications and
escalation) MUST tell a run that, before an escalation notify, it gathers a **diagnosis** of about 800
characters from evidence the tools already print: the pane's last lines from the capture it already
took (for a prompt, the first line and options, up to 300 characters); for a red check `gh pr checks
<n>` plus the failed job's tail `gh run view <run-id> --log-failed | tail -n 40`, with `<run-id>` read
from the failing check's link (`…/actions/runs/<run-id>/job/…`) and a check with no Actions run stated
as having no log; for a conflict the files from its resolution attempt (`git diff --name-only
--diff-filter=U` in the temporary worktree, read before the rebase is aborted); and what it tried.
The rules MUST tell the run to write that on the item as **one** `by: run` note whose first line is
`escalated: <the one action you need>` followed by the diagnosis lines, passed on stdin
(`rk operator track note -L <server> <id> - --by run`), and to keep the whole note within 1000
characters because a longer note is refused, not trimmed. The notify MUST carry the action plus
"details in Tasks": `rk notify "<the one action you need> — details in Tasks" --title "<item id>"`.
The `gh` lookups in the diagnosis take `--repo <owner/name>` from the item's `probe.argv` when it has
one, as § Conflicts does. The reminder ladder, the fail-silent `command -v rk` guard and "never go quiet
while a prompt waits on the user" MUST survive unchanged in substance.

- **GIVEN** a rendered brief
- **WHEN** its Rules section is read
- **THEN** § Notifications and escalation carries the diagnosis rule: each evidence source and its
  command, the `escalated: <the one action you need>` first line, the stdin note form, the
  1000-character cap, and the `— details in Tasks` notify
- **AND** the reminder ladder text (30 minutes, 1 hour, 2 hours, 4 hours, then every 4 hours) is still
  present

#### R2: The Role rule forbids reading source, not collecting evidence
§ Role MUST replace "Never read code to reproduce or diagnose" with "Never read source to reproduce or
diagnose; collect the evidence the tools already print (Notifications and escalation)", keeping the
no-file-editing rule and its one conflict-resolution exception.

- **GIVEN** a rendered brief
- **WHEN** § Role is read
- **THEN** it contains "Never read source to reproduce or diagnose" and the pointer to Notifications
  and escalation
- **AND** the phrase "Never read code to reproduce or diagnose" appears nowhere in the rules

#### R3: The new read-only commands are allowed
`gh run view <run-id> --log-failed` MUST appear in § Role's direct-action allowlist, in the Read-only
row of § Confirmation tiers, and in § Allowed tools (with its output piped through `tail`).
`git diff --name-only --diff-filter=U` MUST appear in § Allowed tools' git reads. The literal string
`gh pr ready|merge|edit|checks|view` MUST stay intact (an existing test asserts it).

- **GIVEN** a rendered brief
- **WHEN** the Read-only tier row and § Allowed tools are read
- **THEN** both name `gh run view <run-id> --log-failed`
- **AND** § Allowed tools names `git diff --name-only --diff-filter=U`

#### R4: The brief carries one escalation form
Sections that end in an escalation (§ Merging's conflict and red-check paragraphs, § Conflicts,
§ Stuck agents, § Answering prompts' strategic rows that leave a prompt open, § Queue items step 5,
§ Bounded retries) keep their triggers and MUST NOT contradict R1's form. § Stuck agents' fixed notify
text (`"{item} appears stuck at {stage}. Manual investigation recommended."`) MUST be reworded to the
R1 form. An informational notify (the strategic row "a defensible recommendation … notify, naming the
pick and why") MUST stay as it is and write no `escalated:` note. The rules file MUST stay within its
40,960-byte budget.

- **GIVEN** a rendered brief
- **WHEN** § Stuck agents is read
- **THEN** it escalates through the Notifications and escalation rule and no longer quotes
  "Manual investigation recommended."
- **AND** the defensible-recommendation row still says to notify naming the pick and why

#### R5: The brief's tests pin the new rules
`brief_test.go` MUST assert the R1–R4 strings (present and absent), and
`testdata/brief_golden.md` MUST be regenerated from the new rules (`UPDATE_GOLDEN=1`).

- **GIVEN** the backend test suite
- **WHEN** `just test-backend` runs
- **THEN** the golden comparison, the new render assertions, the existing
  `gh pr ready|merge|edit|checks|view` assertion and the size-budget test all pass

### Tasks UI: Needs-you band

#### R6: A Needs-you row splits the escalation note into action and detail
`collectNeedsYou` (`app/frontend/src/components/server-watched-zone/model.ts`) MUST, for a `by: run`
note starting with `escalated:`, strip the prefix, normalise `\r\n` to `\n`, take the first non-empty
line (trimmed) as `action`, and carry the following lines as an optional `detail` string joined with
`\n`, with leading and trailing blank lines removed and inner blank lines and leading spaces kept.
`detail` MUST be absent (not `""`) when nothing remains. A single-line note MUST yield exactly today's
row. The merged waiting-and-escalated row keeps `answer the prompt in <window> · <first line>` as its
action and also carries `detail`. Sorting, `windowId`, the `by: user` exclusion and the done exclusion
are unchanged.

- **GIVEN** an item whose newest note is `by: run` with text
  `escalated: resolve the conflict\ntried: one rebase round\nconflicts: a.md`
- **WHEN** `collectNeedsYou` runs
- **THEN** the row has `action: "resolve the conflict"` and
  `detail: "tried: one rebase round\nconflicts: a.md"`

- **GIVEN** an item whose newest note is `by: run` `escalated: spawn interrupted: x`
- **WHEN** `collectNeedsYou` runs
- **THEN** the row equals today's row and has no `detail` key

#### R7: The band shows the detail under the row, collapsed to one line
`NeedsYouBand` (`app/frontend/src/components/needs-you-band.tsx`) MUST render a row without `detail`
with exactly today's markup. For a row with `detail` it MUST render one block directly under the row's
line and above the note composer: collapsed by default to one line — a `▸` glyph and the first line of
`detail`, truncated when it overflows; expanded — a `▾` glyph and every line, newlines and leading
spaces preserved, long lines wrapping, no horizontal scroll, monospace in the secondary text color.
The same component serves the mobile route, full width. Test ids: `needs-you-detail-toggle` (the
button) and `needs-you-detail` (the text block).

- **GIVEN** a band row with a three-line `detail`
- **WHEN** it first renders
- **THEN** the toggle has `aria-expanded="false"` and only the first detail line is shown
- **WHEN** the toggle is activated
- **THEN** `aria-expanded` is `true` and all three lines are shown
- **WHEN** it is activated again
- **THEN** the block is collapsed

- **GIVEN** a band row with no `detail`
- **WHEN** it renders
- **THEN** no `needs-you-detail-toggle` exists in that row

#### R8: The expander is keyboard reachable and row-local
The expander MUST be a native `<button type="button">` with `aria-expanded` and `aria-controls`, in the
tab order, toggling on Enter and Space without a custom key handler. It MUST NOT be registered in the
command palette. Expanded state MUST be component state in the band keyed by item id, default
collapsed, persisted nowhere; expanding one row MUST NOT expand another.

- **GIVEN** two band rows with `detail`
- **WHEN** the first row's toggle is focused and Enter is pressed
- **THEN** the first row expands and the second stays collapsed

#### R9: One Playwright test covers the expander
`app/frontend/tests/e2e/operator-tasks-band.spec.ts` MUST gain one test, with the Constitution's
**Proves** / **Steps** intent comment and an updated file header, that drives the expander from the
keyboard against a mocked payload whose `pr-41` newest note is a multi-line `escalated:` run note.

- **GIVEN** the mocked operator route on `?tab=tasks`
- **WHEN** the toggle is focused and Enter is pressed, then pressed again
- **THEN** the row first shows the action and one collapsed detail line, then every diagnosis line with
  `aria-expanded="true"`, then collapses

#### R10: A demo spec records the change for PR evidence
`app/frontend/tests/demo/operator-escalation-diagnosis.demo.ts` MUST exist and run under
`just demo operator-escalation-diagnosis` on the desktop and mobile projects: it seeds rk's operator
state file under the rig's per-run `XDG_STATE_HOME` (refusing to run without it) with one item whose
newest note is a multi-line `escalated:` run note and one item with a single-line escalation, opens the
Tasks segment, shows the band, expands and collapses the diagnosis. Its steps MUST tolerate the base
ref (no toggle there) so `--before` records the old rendering.

- **GIVEN** the throwaway rig
- **WHEN** `just demo operator-escalation-diagnosis --before` runs
- **THEN** before/after videos are written for desktop and mobile under `.demo/`

### Non-Goals

- Anything outside the S3 Brief: S1/S2 behavior, R1/R2 roll-outs, M2.
- Go-side evidence gathering, a second diagnosis run, or any change to the ledger schema,
  `NoteTextCap`, `rk operator track note`, `rk notify`, the sessions payload or an API route.
- Changing when a Needs-you row clears (any newer note, or completion, still clears it).
- `watched-table.tsx`, the `rk skill operator` topic, `rk help-dump` fixtures, the command palette.
- Launch-time enforcement of the allowed-tool list.

### Design Decisions

#### The diagnosis rides the escalation note itself
**Decision**: A run escalation is one `by: run` note: first line `escalated: <action>`, remaining lines
the diagnosis. The band splits it client-side into `action` and `detail`.
**Why**: The band derives open escalations from each item's newest note alone, and the sessions
payload carries only that note. One note needs no payload field, no extra fetch and no change to the
"newest note" rule.
**Rejected**: A paired `diagnosis:` note — written after the `escalated:` note it becomes the newest
note and clears the row; written before, it never reaches the client.
*Introduced by*: 261202-8yvk-operator-escalation-diagnosis

#### Evidence is gathered inside the escalating run
**Decision**: The run that escalates collects the evidence from tool output it already has or can read
with read-only commands, and never reads source.
**Why**: Zero extra runs; the run already holds the context.
**Rejected**: A separate read-only diagnosis run — it rebuilds the same context at double the cost.
*Introduced by*: 261202-8yvk-operator-escalation-diagnosis

## Tasks

### Phase 1: Brief rules

- [x] T001 Edit `app/backend/internal/operator/brief_rules.md`: rewrite the "Escalating is the job" paragraph of § Notifications and escalation into the diagnosis rule (evidence sources and commands, `--repo` from `probe.argv`, the one multi-line `escalated:` note on stdin, the 1000-character cap, the `— details in Tasks` notify), keeping the reminder-ladder text <!-- R1 -->
- [x] T002 Edit `app/backend/internal/operator/brief_rules.md`: amend the § Role diagnose sentence; add `gh run view <run-id> --log-failed` to the § Role allowlist, the Read-only tier row and § Allowed tools (with `tail`); add `git diff --name-only --diff-filter=U` to git reads; reword § Stuck agents' fixed notify text to the escalation form and check the other escalation sites do not contradict it <!-- R2 R3 R4 -->
- [x] T003 Update `app/backend/internal/operator/brief_test.go` with render assertions for R1–R4 (present and absent strings, `gh run view` in the tier row and Allowed tools), regenerate `app/backend/internal/operator/testdata/brief_golden.md` with `UPDATE_GOLDEN=1`, and run `just test-backend` <!-- R5 -->

### Phase 2: Needs-you band

- [x] T004 [P] In `app/frontend/src/components/server-watched-zone/model.ts` add `detail?: string` to `NeedsYouRow` and the action/detail split in `collectNeedsYou`; cover it in `model.test.ts` (single-line unchanged with no `detail` key, multi-line split, blank-edge trimming, `\r\n`, leading blank line, merged waiting row) <!-- R6 -->
- [x] T005 In `app/frontend/src/components/needs-you-band.tsx` render the detail block with the native-button `▸`/`▾` toggle (`aria-expanded`, `aria-controls`, test ids, band-local expanded state keyed by item id); cover it in `needs-you-band.test.tsx` (no toggle without detail, collapsed default, expand, collapse, keyboard-focusable button, independent rows, composer still opens); run `just test-frontend` <!-- R7 R8 -->

### Phase 3: End-to-end and evidence

- [x] T006 Add the expander test (with its Proves/Steps comment and the header update) to `app/frontend/tests/e2e/operator-tasks-band.spec.ts`; run `just test-e2e "operator-tasks-band"` <!-- R9 -->
- [x] T007 Add `app/frontend/tests/demo/operator-escalation-diagnosis.demo.ts` (state-file seeding per `operator-tasks-band.demo.ts`, base-ref tolerant steps) and record with `just demo operator-escalation-diagnosis --before`; leave the videos in `.demo/` (gitignored) for the ship stage <!-- R10 -->

### Phase 4: Gates

- [x] T008 Run the verification gates from `fab/project/code-quality.md`: `just lint`, `just test-backend`, the frontend type check, `just test-frontend`, `just test-e2e`, `just build`; fix what they find <!-- R5 R7 R9 --> <!-- gate note: lint, backend, type check, frontend, build and the focused band e2e pass. The full `just test-e2e` run on this box left 3 persistent timeouts in `tests/e2e/compose-strip.spec.ts` (lines 175, 245, 1261); 175 and 245 also fail with the base e4aa643d app on the same rig, CI on main at e4aa643d is green, and the change touches no compose file. Not fixed here (out of scope); the PR's CI run is the full-suite gate. -->

## Execution Order

- T001 and T002 edit the same file; T003 depends on both.
- T004 blocks T005; T005 blocks T006 and T007.

## Acceptance

### Functional Completeness

- [ ] A-001 R1: § Notifications and escalation carries the diagnosis rule with every evidence source, the one multi-line `escalated:` note written on stdin, the 1000-character cap and the `— details in Tasks` notify
- [ ] A-002 R2: § Role says "Never read source to reproduce or diagnose" with the pointer to Notifications and escalation, and keeps the conflict-resolution editing exception
- [ ] A-003 R3: `gh run view <run-id> --log-failed` is in the § Role allowlist, the Read-only tier row and § Allowed tools; `git diff --name-only --diff-filter=U` is in git reads
- [ ] A-004 R6: `NeedsYouRow` has an optional `detail`, and `collectNeedsYou` splits a multi-line escalation note into first-line action and remaining-lines detail
- [ ] A-005 R7: a band row with `detail` renders the block under the row line, collapsed to one line with `▸`, expandable to every line with `▾`
- [ ] A-006 R9: the e2e spec has one keyboard-driven expander test with a Proves/Steps comment
- [ ] A-007 R10: the demo spec exists and records desktop and mobile, before and after

### Behavioral Correctness

- [ ] A-008 R4: § Stuck agents escalates through the one rule and no longer quotes "Manual investigation recommended."; no section fixes a second escalation notify form
- [ ] A-009 R6: a single-line `escalated:` note yields exactly the row it yielded before (same `action`, no `detail` key)
- [ ] A-010 R7: a row without `detail` renders the same markup as before — the six pre-existing band unit tests pass unmodified

### Removal Verification

- [ ] A-011 R2: "Never read code to reproduce or diagnose" appears nowhere in the rules or the golden file

### Scenario Coverage

- [ ] A-012 R5: `brief_test.go` asserts the R1–R4 strings and the golden file matches the rendered brief
- [ ] A-013 R6: model unit tests cover single-line, multi-line, blank-edge trimming, `\r\n`, a leading blank line and the merged waiting row
- [ ] A-014 R7: band unit tests cover collapsed default, expand, collapse and the composer opening under a row with detail
- [ ] A-015 R8: a test shows the toggle is a focusable native button that expands from the keyboard, and that expanding one row leaves another collapsed

### Edge Cases & Error Handling

- [ ] A-016 R6: a note that is only `escalated: <action>` followed by blank lines yields no `detail`
- [ ] A-017 R1: the brief states that an over-length note is refused, so a run knows to cut the log tail
- [ ] A-018 R4: the rules file stays within the 40,960-byte budget and the informational strategic-pick notify is unchanged
- [ ] A-019 R10: the demo spec refuses to run without the rig's `XDG_STATE_HOME` and tolerates the base ref

### Code Quality

- [ ] A-020 Pattern consistency: new code follows the naming and structure of the surrounding band, model and brief-test code
- [ ] A-021 No unnecessary duplication: the toggle follows the `tracked-item-expand` plain-button precedent; no new shared primitive, and the `Control` primitive's emitted classes are untouched
- [ ] A-022 Type narrowing over assertions: the frontend changes use guards, no `as` casts
- [ ] A-023 Tests included: every changed behavior has a unit or e2e test
- [ ] A-024 No magic strings: the escalation prefix stays the single `ESCALATION_NOTE_PREFIX` constant
- [ ] A-025 No comment narration: comments state constraints, never change ids or PR numbers
- [ ] A-026 Keyboard-first: the expander is reachable and operable from the keyboard; nothing is added to the palette, as the plan requires for this row-local control
- [ ] A-027 PR evidence: `just demo` recordings (desktop and mobile, before and after) are produced for the PR body

## Notes

- Check items as you review: `- [x]`
- All acceptance items must pass before `/fab-continue` (hydrate)
- If an item is not applicable, mark checked and prefix with **N/A**: `- [x] A-NNN **N/A**: {reason}`

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | The plan follows the intake's 17 graded decisions unchanged | The intake is the authoritative scoring source; nothing new surfaced at plan time | S:90 R:90 A:95 D:95 |
| 2 | Confident | The brief's rule text follows the intake's required content; wording may be tightened as long as every asserted string in R1–R4 survives | The intake allows tightening; the tests pin the load-bearing strings | S:75 R:90 A:85 D:75 |
| 3 | Confident | `gh run view` in the diagnosis rule carries `--repo <owner/name>` in prose (from `probe.argv` when present) rather than in the one example command | Keeps the example identical to the plan's wording while stating the repo rule once | S:60 R:90 A:80 D:70 |
| 4 | Confident | Recordings are produced at apply (T007) and attached at ship; they are never committed | Constitution § PR Evidence; `.demo/` is gitignored | S:75 R:90 A:85 D:80 |

4 assumptions (1 certain, 3 confident, 0 tentative).
