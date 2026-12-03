# Intake: Operator Escalation Diagnosis (evidence gathered into the escalation note, shown in the Needs-you row)

**Change**: 261202-8yvk-operator-escalation-diagnosis
**Created**: 2026-12-02

## Origin

> Execute step S3 (Escalation diagnosis: evidence gathered into the escalation note, shown in the
> Needs-you row) of the plan at
> /home/sahil/code/sahil87/hexokit/fab/plans/sahil/26-12-02-operator-quiet-runs.md. Read the whole plan
> first (Decisions and Rules bind you), then implement only the S3 Brief.

One-shot `/fab-new`, queued by the operator as entry `oq-s3` (mode `merge-auto`, group
`operator-quiet-runs`), in worktree `oq-s3` off `main` at e4aa643d (S1 #1233 and S2 #1236 + its
follow-up #1238 are merged). The plan file (`fab/plans/sahil/26-12-02-operator-quiet-runs.md` in the main
checkout) is the binding source: its **§ Decisions already taken** table is not reopened here, its
**§ Rules for the operator** bind, and only the **§ Briefs → S3** scope is implemented. S1 and S2
(shipped), R1/R2 (roll-outs) and M2 (report) are out of scope.

**Review bar (Rule 4 — every review dispatch quotes it):** must-fix = merges, pushes, deletes or spawns
the wrong thing; loses or corrupts state; crashes the CLI; breaks a plan requirement. Should-fix =
everything else. A step at its third failed review stops and reports findings grouped by class.

**PR evidence (Rule 6):** S3 changes the Needs-you band, so the PR body carries `just demo` recordings,
desktop and mobile, before and after, of an escalation that has a diagnosis.

The plan's one open decision for S3 ("one multi-line `escalated:` note vs a paired `diagnosis:` note,
depending on how the band derives rows") is resolved here from the code: **one multi-line note** (see
What Changes § 2 and Assumption 2).

## Why

An escalation today tells the user *that* something needs them, not *why*. A run that gives up on a
conflict, a red check, a stuck agent or an open prompt writes a short note and sends `rk notify`; the
user then opens the pane, the PR's checks page and the diff to find out what happened. The run already
held all of that on its screen when it escalated: the pane capture it took before acting, the
`gh pr checks` table, the list of conflicting files from its own rebase attempt, and what it tried.
That context is thrown away when the run exits.

If this is not done, every escalation costs the user a manual investigation that repeats work the run
already paid for, and the Needs-you band stays a list of pointers rather than something the user can
decide from.

Why this approach (plan § Decisions, "Escalation diagnosis"): the evidence is gathered **inside the
escalating run**, so it costs zero extra runs. A separate read-only diagnosis run would rebuild the
same context at double the cost. The Role rule against diagnosing stays in spirit: the run collects
what the tools already print (pane tail, checks table, failed-job log tail, conflict file list) and
never reads source to reproduce or explain a failure. The one new tool, `gh run view <run-id>
--log-failed`, is read-only.

## What Changes

### 1. Brief rules (`app/backend/internal/operator/brief_rules.md`)

The rules file is embedded into every run's brief (`operator.RenderBrief`). Four edits. The text below
is the required content; exact wording may be tightened at apply as long as each stated fact survives
and the file stays under its 40,960-byte cap (it is 19,105 bytes now).

**1a. § Role — the diagnose rule.** Today (the "Coordinate, don't execute" bullet):

```
Never read code to reproduce or diagnose, and never edit files — except resolving a merge conflict
in a temporary worktree (Merging, below).
```

Becomes:

```
Never read source to reproduce or diagnose; collect the evidence the tools already print
(Notifications and escalation). Never edit files — except resolving a merge conflict in a temporary
worktree (Merging, below).
```

**1b. § Role — the direct-action allowlist bullet** gains `gh run view <run-id> --log-failed` beside
`gh pr ready|merge|edit|checks|view`. Keep the literal string `gh pr ready|merge|edit|checks|view`
intact: `TestRenderBrief_NoAutopilotSectionAndPRToolsRestored` in `brief_test.go` asserts it.

**1c. § Confirmation tiers — the Read-only row** gains `gh run view <run-id> --log-failed`:

```
| Read-only | status, capture, `gh pr view`, `gh pr checks`, `gh run view <run-id> --log-failed`, `rk operator track show -L <server>` | free |
```

**1d. § Allowed tools** gains:

- `gh run view <run-id> --log-failed` (its output piped through `tail`) on the `gh` line;
- `git diff --name-only --diff-filter=U` on the "git reads" line. The S3 Brief names this command as
  the source of the conflict file list, and the section ends "Anything outside this list is out of
  bounds for a run", so the command must be listed for the rule to be followable.

**1e. § Notifications and escalation — the diagnosis rule.** The paragraph beginning "Escalating is the
job when you cannot resolve something yourself" is rewritten so an escalation is **one note and one
notify**, and the detail that used to ride the notify (pane, question, options, what was tried) moves
into the note. Required content:

```
Escalating is the job when you cannot resolve something yourself: a prompt you leave open, an answer
that did not land, an agent you may not nudge again, and every "notify" end of the Bounded retries
table. An escalation is one note and one notify.

Before the notify, gather a **diagnosis** from evidence the tools already print, about 800 characters
at most:

- the pane's last lines, from the capture you already took; for a prompt, its first line and its
  options (up to 300 characters);
- for a red check: `gh pr checks <n>` and the failed job's tail,
  `gh run view <run-id> --log-failed | tail -n 40`. `<run-id>` is in the failing check's link
  (`…/actions/runs/<run-id>/job/…`). A check with no Actions run has no log to read: say so;
- for a conflict: the files from your resolution attempt, `git diff --name-only --diff-filter=U` in the
  temporary worktree, read before you abort the rebase;
- what you tried.

Write it on the item as one note. The first line is `escalated: <the one action you need>`; the
diagnosis lines follow. Pass the note on stdin so its lines survive, and keep the whole note within
1000 characters (a longer note is refused, not trimmed):

    printf '%s\n' "escalated: <the one action you need>" "<diagnosis line>" "<diagnosis line>" |
      rk operator track note -L <server> <id> - --by run

Then notify with the action and where the rest is:
`rk notify "<the one action you need> — details in Tasks" --title "<item id>"`.
```

The rest of the section is unchanged in substance: `rk notify` stays behind `command -v rk` and
fail-silent; the reminder ladder (30 minutes, 1 hour, 2 hours, 4 hours, then every 4 hours) and "never
go quiet while a prompt waits on the user" stay; a reminder re-notifies with the age.

Details the rule must carry or respect:

| Point | Requirement |
|---|---|
| What counts as an escalation | A notify that asks the user to act because the run could not resolve something: the "notify" / "note and notify" ends of every Bounded retries row, a strategic prompt left open, a prompt whose keystrokes cannot be determined, a conflict that could not be confirmed (Conflicts), an item left at intake (Queue items that finish their intake), a stuck agent already nudged (Stuck agents) |
| What does not | An informational notify: the strategic-prompt row "a defensible recommendation … notify, naming the pick and why". It writes its ordinary note, no `escalated:` first line, and its notify text is unchanged |
| Evidence by cause | Table below |
| `--repo` | `gh pr checks` and `gh run view` in the diagnosis take `--repo <owner/name>` from the `--repo` argument of the item's `probe.argv` when the item has one, exactly as § Conflicts does; without one they run as the rest of § Merging does today |
| Size | The diagnosis is about 800 characters; the whole note, first line included, fits `operator.NoteTextCap` (1000 runes). `validateNote` errors on over-length text and never truncates, so the brief must state the cap; the run cuts the log tail first |
| Distil, do not dump | 40 log lines are read; only the failing lines (verbatim) go into the note |
| Other sections | Sections that end in an escalation (§ Merging's conflict and red-check paragraphs, § Conflicts step 3 and its could-not-confirm stop, § Stuck agents, § Answering prompts' strategic rows, § Queue items step 5) keep their own triggers and point at this one rule for the form. Where an existing sentence fixes a notify text that contradicts "action + details in Tasks" (§ Stuck agents quotes `"{item} appears stuck at {stage}. Manual investigation recommended."`), reword it so the brief does not carry two forms |

Evidence gathered, by what was escalated:

| Escalation | Evidence in the diagnosis |
|---|---|
| Prompt left open / keystrokes unknown / answer did not land | pane id, the prompt's first line and options from the classify capture (≤ 300 chars), what was sent and the send result |
| Stuck agent, already nudged | pane id and its last lines, the stage, when the nudge went |
| Red required check after the fix round | the failing rows of `gh pr checks <n>`, the failing lines from `gh run view <run-id> --log-failed \| tail -n 40`, whether the fix request or the recovery spawn was used |
| Conflict after the resolution round | `git diff --name-only --diff-filter=U` from the temporary worktree, the base it was rebased onto, whether the authoring pane was asked first |
| Conflict that could not be confirmed | what each `gh pr view` lookup returned |
| Item left at intake | the gate result, the unresolved or doubtful assumption, or the scope drift, named |

Example of a note a run writes after a failed conflict round (one note, `by: run`):

```
escalated: resolve the conflict on PR #1236 by hand
tried: fix request to pane %12 (gone), then one rebase round onto origin/main in tmp-oq-s2
conflicts: app/backend/internal/operator/brief_rules.md
           docs/memory/run-kit/operator-brief.md
checks: 3 passed before the conflict; none ran on the rebased head
```

and its notify: `rk notify "resolve the conflict on PR #1236 by hand — details in Tasks" --title "pr-1236"`.

**No Go code changes are needed for the note itself.** Verified in the tree:

- `rk operator track note <id> - --by run` reads the text from stdin (`operatorTrackStdinMarker = "-"`,
  cap 64 KiB; `cmd/rk/operator_track.go`), so newlines reach `operator.AddNote` intact.
- `validateNote` only trims the ends and enforces the 1000-rune cap; inner newlines are kept, and the
  YAML ledger round-trips them.
- The brief already renders a multi-line note with continuation indent (`writeNotes` in `brief.go`:
  `strings.ReplaceAll(n.Text, "\n", "\n    ")`), so a later run reads the diagnosis in its item block.
- The sessions payload carries the newest note whole (`projectTrackedItems` in
  `internal/sessions/sessions.go` copies `Text` untruncated into `latestNote`).
- Nothing in Go reads the `escalated:` prefix; the engine (`internal/autopilot/autopilot.go`,
  `recordEscalation`) only writes it. The S1 run-end bookkeeping sees the note as any `by: run` note
  (it resets the item's quiet streak), and the S1 notify dedupe keys on (server, title, normalised
  message), so a repeated identical escalation notify falls on the ladder as designed.

### 2. The Needs-you band shows the diagnosis (`app/frontend/src/components/`)

**How rows are derived today.** `collectNeedsYou` (`server-watched-zone/model.ts`) yields an escalation
row for a not-done item whose **newest** note is `by: run` and starts with `escalated:`
(`ESCALATION_NOTE_PREFIX`); `action` is the whole text after the prefix, trimmed. The payload carries
only the newest note (`latestNote`), by design (memory `ui/quake-terminal.md` § "Needs-you derives from
the newest note"). Engine escalations (`escalated: <reason>`, written by `recordEscalation`) and, after
this change, run escalations both arrive this way.

**Why one multi-line note.** A paired `diagnosis:` note cannot work with this derivation: written after
the `escalated:` note it becomes the newest note and the row clears; written before it, the band never
sees it, because only the newest note crosses the wire. One note whose first line is the action and
whose remaining lines are the diagnosis needs no payload field, no extra fetch and no change to the
"newest note" rule.

**Model (`server-watched-zone/model.ts`).**

- `NeedsYouRow` gains an optional `detail?: string`.
- For a `by: run` note starting with `escalated:`: strip the prefix, normalise `\r\n` to `\n`, then
  `action` is the first non-empty line (trimmed) and `detail` is the lines after it, joined with `\n`,
  with leading and trailing blank lines removed. Inner blank lines and leading spaces inside the
  detail are kept (the example above aligns file names with spaces). When nothing remains, `detail` is
  absent (not an empty string).
- A single-line note therefore produces exactly today's row: same `action`, no `detail`.
- The merged row (an item both waiting and escalated) keeps its action `answer the prompt in <window>
  · <first line>` and also carries `detail`.
- Sorting, the `windowId` rule, the `by: user` exclusion and the done-item exclusion are unchanged.

**Band (`needs-you-band.tsx`).** A row with no `detail` renders exactly the markup it renders today. A
row with `detail` renders one more block directly under the row's line (above the note composer when
that is open):

```
Needs you · 2
pr-1236  resolve the conflict on PR #1236 by hand                    [note…]
  ▸ tried: fix request to pane %12 (gone), then one rebase round onto origin/ma…
pr-41    spawn interrupted: no pane                                  [note…]
```

expanded:

```
pr-1236  resolve the conflict on PR #1236 by hand                    [note…]
  ▾ tried: fix request to pane %12 (gone), then one rebase round onto origin/main
    in tmp-oq-s2
    conflicts: app/backend/internal/operator/brief_rules.md
               docs/memory/run-kit/operator-brief.md
    checks: 3 passed before the conflict; none ran on the rebased head
```

- **Collapsed (the default):** one line — a `▸` glyph and the first line of `detail`, truncated with an
  ellipsis when it overflows.
- **Expanded:** a `▾` glyph and every line of `detail`, newlines and leading spaces preserved
  (`whitespace-pre-wrap`), long lines wrapping (`break-words`), no horizontal scroll. Monospace, as the
  rest of the band (`font-mono text-xs`), in the secondary text color.
- **The expander is a native `<button type="button">`** carrying `aria-expanded` and `aria-controls`,
  so it is in the tab order and toggles on Enter and Space with no key handler of its own. The whole
  collapsed line is the button (the precedent is `tracked-item-expand` in `watched-table.tsx`, a plain
  button, not the `Control` primitive — so the control-gallery screenshot baselines are not touched).
- **Nothing is registered in the command palette.** The plan says so explicitly: the expander is
  row-local, like the row's `note…` button and the table's note expander.
- **State:** which rows are expanded is component state in `NeedsYouBand`, keyed by item id, default
  collapsed, written nowhere (no URL, tmux option or localStorage). It survives sessions payloads while
  the row stays, and goes with the row.
- **Test ids:** `needs-you-detail-toggle` on the button, `needs-you-detail` on the text block.
- **Mobile:** the same component (the operator route's `?tab=tasks` mounts the same `WatchedTasks`);
  the block is full width under the row. The band keeps its `max-h-[45%] overflow-y-auto`, so a long
  expanded diagnosis scrolls inside the band and never pushes the table off screen.

`watched-tasks.tsx` needs no change (it passes `collectNeedsYou(rows)` straight to the band).
`watched-table.tsx` is not changed: its collapsed note cell already truncates to one line and its
expanded note list is already `whitespace-pre-wrap`, so a multi-line note reads correctly there.

### 3. Tests

- **Brief** (`app/backend/internal/operator/`): regenerate `testdata/brief_golden.md`
  (`UPDATE_GOLDEN=1`, `brief_test.go`). Add render assertions: the rules contain `gh run view`,
  `--log-failed`, `git diff --name-only --diff-filter=U`, `escalated: <the one action you need>`,
  `details in Tasks` and "Never read source to reproduce or diagnose"; they no longer contain "Never
  read code to reproduce or diagnose"; `gh run view` appears in the Read-only tier row and in § Allowed
  tools. The existing size-cap test keeps passing.
- **Model unit tests** (`server-watched-zone/model.test.ts`): a single-line escalation yields the same
  row as today with no `detail` key; a multi-line note yields `action` = first line and `detail` = the
  rest; trailing and leading blank lines are dropped; `\r\n` is handled; a note whose text after the
  prefix starts with a blank line takes the first non-empty line as the action; the merged waiting row
  carries `detail`.
- **Band unit tests** (`needs-you-band.test.tsx`): a row without `detail` renders no toggle (and the
  existing six tests pass unchanged); a row with `detail` renders collapsed — toggle
  `aria-expanded="false"`, only the first detail line shown; a click expands — `aria-expanded="true"`,
  every line present; a second click collapses; the toggle is a focusable `button` and expands from the
  keyboard (`userEvent` Tab to it, Enter; or `fireEvent.keyDown`/`click` per the file's existing style —
  the assertion is that it is a real button reachable by Tab); expanding one row leaves another row
  collapsed; the composer still opens under a row that has a detail block.
- **Playwright e2e** (`app/frontend/tests/e2e/operator-tasks-band.spec.ts`): one new test with the
  Constitution's intent comment (**Proves** / **Steps**), and the file header updated for the new
  fixture note. Mocked sessions payload where `pr-41`'s newest note is a multi-line `escalated:` run
  note. Steps: land on `?tab=tasks`; assert the row shows the first line as its action and the detail
  collapsed to one line; focus the toggle with the keyboard and press Enter; assert every diagnosis
  line is visible and `aria-expanded` is `true`; press Enter again; assert it is collapsed. Run with
  `just test-e2e "operator-tasks-band"`.
- Gates per `fab/project/code-quality.md` § Verification: `just lint`, `just test-backend`,
  `just test-frontend`, the frontend type check, `just test-e2e`, `just build`.

### 4. PR evidence

A demo spec for `just demo`, desktop (1280×800) and mobile (375×812), with `--before`:

- Seed rk's operator state file under the rig's per-run `XDG_STATE_HOME` (the pattern
  `tests/demo/operator-tasks-band.demo.ts` already uses, including its refusal to run without the
  harness's state home) with one item whose newest note is a multi-line `escalated:` run note (the
  conflict example above) and one item with a single-line engine escalation.
- Steps: open the Tasks segment; show the band; expand the diagnosis; collapse it.
- **Before** (base ref): the same note renders as one run-on action line with no expander. **After**:
  first line as the action, the diagnosis collapsed under it, then expanded. The spec's steps must
  tolerate the base ref, which has no toggle (skip the expand step when the toggle is absent).
- A new focused spec, `app/frontend/tests/demo/operator-escalation-diagnosis.demo.ts`, rather than
  extending `operator-tasks-band.demo.ts`, whose before-pass comment and Cron steps describe a
  different change.
- The PR body labels the recordings **Before** / **After** per viewport, lists the Playwright checks
  and results, and attaches the videos with `gh pr edit --attach` (never committed).

## Affected Memory

- `run-kit/operator-brief`: (modify) Embedded run rules — the diagnosis rule in Notifications and
  escalation (evidence sources, the one multi-line `escalated:` note, the 1000-character cap, the notify
  form), the amended Role sentence, `gh run view <run-id> --log-failed` in the read-only tier and the
  allowed tools, `git diff --name-only --diff-filter=U` in git reads; the render-test assertions
- `run-kit/ui/quake-terminal`: (modify) the Tasks segment's Needs-you band — `NeedsYouRow.detail`, the
  first-line / remaining-lines split, the collapsed `▸` expander and its keyboard behavior, the local
  expanded state; the Design Decision "Needs-you derives from the newest note" gains the reason a paired
  `diagnosis:` note was rejected

## Impact

**Backend** (`app/backend/`), text and tests only:

- `internal/operator/brief_rules.md` — the four rule edits
- `internal/operator/testdata/brief_golden.md` — regenerated
- `internal/operator/brief_test.go` — new assertions

**Frontend** (`app/frontend/`):

- `src/components/server-watched-zone/model.ts` and `model.test.ts` — `detail`, the split
- `src/components/needs-you-band.tsx` and `needs-you-band.test.tsx` — the detail block and toggle
- `tests/e2e/operator-tasks-band.spec.ts` — one test, header comment
- `tests/demo/operator-escalation-diagnosis.demo.ts` — new

**Docs:** `docs/memory/run-kit/operator-brief.md`, `docs/memory/run-kit/ui/quake-terminal.md` (hydrate).

**Not touched:** the ledger schema, `NoteTextCap`, `rk operator track note`, `rk notify`, the sessions
payload, any API route, `rk help-dump` fixtures (no CLI surface changes), the `rk skill operator` chat
topic (`docs/site/skill/operator.md` describes neither run escalations nor the band), the engine's own
`escalated:` notes, `watched-table.tsx`, the command palette.

**Roll-out:** none in this change. R2 (the operator chat, cron-woken) updates the binary after S3
merges. Until then live runs keep the installed brief; the new band renders their single-line
escalations exactly as before.

### Non-goals

- Anything outside the S3 Brief: S1 and S2 behavior, R1/R2, M2.
- A second (read-only) diagnosis run, or any Go-side evidence gathering. The run gathers it; the
  wrapper and the engine are unchanged, and the engine's own escalation notes stay single-line.
- Reading source to explain a failure. Evidence only.
- A new payload field, API route, drawer segment, route, setting or palette entry.
- Changing when a Needs-you row clears. The existing rule stays: any newer note on the item, or its
  completion, clears the row — including a later `by: run` note that is not an escalation.
- Truncating or auto-splitting an over-length note in the CLI. The cap stays an error; the brief states
  it.
- Launch-time enforcement of the allowed-tool list (it stays declarative; the launcher is
  provider-opaque).
- Review bar, as above: must-fix = merges, pushes, deletes or spawns the wrong thing; loses or corrupts
  state; crashes the CLI; breaks a plan requirement. Should-fix = everything else.

## Open Questions

None blocking. The plan's S3 open decision (one note vs a paired note) is settled by the band's
derivation (What Changes § 2). The remaining choices are recorded as assumptions below.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Scope is the plan's S3 Brief only; the plan's Decisions table, Rules and review bar bind; S1, S2, R1/R2, M2 are out of scope | User instruction and plan Rules 2 and 4 | S:95 R:90 A:95 D:95 |
| 2 | Certain | One multi-line `escalated:` note (first line the action, remaining lines the diagnosis), not a paired `diagnosis:` note | The band derives from `latestNote` alone: a later paired note would clear the row and an earlier one never reaches the client. The S3 Brief also says "as one note" | S:90 R:75 A:95 D:90 |
| 3 | Certain | No Go code change for the note: stdin form, validation, YAML, brief rendering and the sessions payload already carry multi-line text; `NoteTextCap` stays 1000 | Verified in `operator_track.go`, `track.go`, `brief.go`, `sessions.go` | S:85 R:85 A:95 D:90 |
| 4 | Confident | Split rule: `action` = first non-empty line after the prefix; `detail` = the following lines with blank edges trimmed, `\r\n` tolerated, absent when empty; a single-line note renders exactly as today | The Brief requires single-line notes unchanged; the rest is the obvious reading of "first line / remaining lines" | S:70 R:90 A:80 D:70 |
| 5 | Confident | A row that is both waiting and escalated carries the detail block too | It already carries the escalation reason; hiding the diagnosis there would lose it on exactly the rows that most need it | S:55 R:90 A:75 D:70 |
| 6 | Confident | The expander is a native button (`aria-expanded`, `aria-controls`), `▸` collapsed / `▾` expanded, the whole collapsed line clickable; expanded state is band-local, keyed by item id, default collapsed, not persisted | Brief: "collapsed to one line with a `▸` expander (keyboard reachable …) — it is row-local"; precedent `tracked-item-expand` | S:70 R:90 A:80 D:70 |
| 7 | Certain | Nothing new in the command palette | The Brief says so explicitly; the row's `note…` control is the precedent | S:95 R:90 A:90 D:95 |
| 8 | Confident | "Escalation notify" means a notify asking the user to act because the run could not resolve something; an informational notify (a defensible strategic pick) keeps its text and writes no `escalated:` note | The Brief says "before an escalation notify"; the brief's existing section defines escalating as "when you cannot resolve something yourself" | S:60 R:85 A:75 D:65 |
| 9 | Confident | § Allowed tools also gains `git diff --name-only --diff-filter=U` (git reads) and names `tail` on the log command | The Brief uses both commands in the diagnosis rule, and the allowed-tool list is closed ("anything outside this list is out of bounds") | S:60 R:90 A:80 D:80 |
| 10 | Confident | `gh pr checks` / `gh run view` in the diagnosis take `--repo <owner/name>` from the item's `probe.argv` when present, as § Conflicts does; `<run-id>` is read from the failing check's link; a check with no Actions run gets no log tail and the diagnosis says so | A run's working directory is not always the PR's repository; S2 set the `--repo` precedent | S:55 R:90 A:80 D:70 |
| 11 | Confident | The note is written through stdin (`rk operator track note -L <server> <id> - --by run`, the text piped in) and the brief states the 1000-character cap for the whole note | The stdin form is the documented way to pass long text; `validateNote` errors on over-length text and never truncates | S:65 R:90 A:85 D:70 |
| 12 | Confident | The notify text is `<the one action you need> — details in Tasks`: the first line without its `escalated:` marker | The Brief says "the first line plus 'details in Tasks'"; the marker is a ledger prefix, not prose for a phone notification | S:65 R:95 A:75 D:65 |
| 13 | Confident | `watched-table.tsx`, the `rk skill operator` topic and `rk help-dump` fixtures are unchanged | The table already truncates collapsed and pre-wraps expanded; the chat topic describes neither run escalations nor the band; no CLI surface changes | S:65 R:90 A:80 D:75 |
| 14 | Confident | A later non-escalation `by: run` note still clears the row; this change does not add a "keep the `escalated:` first line while it stands" rule | Not in the S3 Brief; the clearing rule is a recorded Design Decision of the band | S:60 R:85 A:80 D:75 |
| 15 | Confident | PR evidence is a new focused demo spec (`operator-escalation-diagnosis.demo.ts`) whose steps tolerate the base ref, not an extension of `operator-tasks-band.demo.ts` | The existing demo's before-pass narrative and Cron steps belong to another change; a new file is trivially reversible | S:50 R:95 A:75 D:60 |
| 16 | Certain | The e2e is one new test in the existing `operator-tasks-band.spec.ts` | The Brief asks for "one Playwright e2e for the expander"; the file already mocks the band's payload | S:80 R:95 A:85 D:85 |
| 17 | Certain | Affected memory is `run-kit/operator-brief` and `run-kit/ui/quake-terminal` | The Brief names `operator-brief.md` and "`ui/` memory for the Tasks band"; the band is documented in `ui/quake-terminal.md` | S:90 R:90 A:95 D:90 |

17 assumptions (6 certain, 11 confident, 0 tentative, 0 unresolved).
