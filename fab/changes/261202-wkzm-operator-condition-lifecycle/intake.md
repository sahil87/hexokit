# Intake: Operator Condition Lifecycle (answered instructions, reminder ladder, quiet-run streak, in-run notify dedupe)

**Change**: 261202-wkzm-operator-condition-lifecycle
**Created**: 2026-12-02

## Origin

> Execute step S1 (Condition lifecycle: answered instructions, waiting reminder ladder, quiet-run streak
> suppression, in-run rk notify dedupe) of the plan at
> /home/sahil/code/sahil87/hexokit/fab/plans/sahil/26-12-02-operator-quiet-runs.md. Read the whole plan
> first (Decisions and Rules bind you), then implement only the S1 Brief.

One-shot `/fab-new`, queued by the operator as entry `oq-s1` (mode `merge-auto`, group
`operator-quiet-runs`). The plan file (`fab/plans/sahil/26-12-02-operator-quiet-runs.md` in the main
checkout) is the binding source: its **§ Decisions already taken** table is not reopened here, its
**§ Rules for the operator** bind, and only the **§ Briefs → S1** scope is implemented. S2 (conflict
sweep, `UNKNOWN` retention, actionable PR transitions), S3 (escalation diagnosis), R1/R2/M2 are out of
scope.

**Review bar (Rule 4 — every review dispatch quotes it):** must-fix = merges, pushes, deletes or spawns
the wrong thing; loses or corrupts state; crashes the CLI; breaks a plan requirement. Should-fix =
everything else. A step at its third failed review stops and reports findings grouped by class.

## Why

M1 (12 days, seven servers: 4,299 loop fires, 278 model runs) found **77 % of operator model runs did
nothing** (target < 20 %). Two of the three causes are this step:

1. **Answered notes never clear.** 158 of the 215 no-op runs carried only the `new user or chat note`
   reason. `judgmentSet` (`app/backend/internal/operatorloop/judgment.go`) adds every item for which
   `operator.PendingInstruction` holds to **every** run's judgment set (`pendingNoteReason`). Only a later
   `by: run` note clears `PendingInstruction`, and a run that does nothing writes no note (the parent
   plan's exit contract: no note when nothing was done). A standing instruction ("waits on the user's
   release") therefore rides every run forever — on server `gig` each of five plan notes was in 84 runs.
2. **Repeats are not suppressed.** An unanswered agent prompt re-enters a run every 30 minutes
   (`agent:waiting:aged:<bucket>`, `held/30m`) and each run re-notifies; a run that looked at an item and
   found nothing to do is offered the same item again on the next unrelated edge; nothing stops the same
   notification text reaching the user's phone again and again (Hermes' watcher: 1,219 runs, 402 copies
   of one message in 26 days).

If not fixed: model cost stays ~4× what it needs to be, and the user's phone keeps buzzing with repeats,
eroding trust in escalations. The approach (Go wrapper records what a clean run answered; mechanical
quiet-streak; env-gated dedupe in `rk notify`) was chosen in the plan's Decisions table because the model
cannot be trusted to write "I saw it" notes (exactly the no-op note the parent plan removed), the wrapper
already writes the ledger (failure notes) and knows the run's judgment set, and "no note, no action, no
notify" is a mechanical definition of a no-op given the exit contract. A pre-run decision model (Jev) is
explicitly rejected (Non-goal).

**The rule.** A condition reaches a model run once per *new* fact. A run that looked and decided "nothing
to do" closes the question until something new happens; the user hears about a thing once, then on a
lengthening reminder, never on every tick.

## What Changes

All paths below are under `app/backend/` unless stated.

### 1. Answered instructions (`internal/operator`, `internal/operatorloop`)

**Schema** — `internal/operator/schema.go` `TrackedItem` gains, immediately **after `Reported`** (field
order pins YAML key order):

```go
Reported       []string          `yaml:"reported,omitempty" json:"reported,omitempty"`
AnsweredNoteAt string            `yaml:"answered_note_at,omitempty" json:"answered_note_at,omitempty"`
Quiet          *QuietStreak      `yaml:"quiet,omitempty" json:"quiet,omitempty"` // § 3
CheckedAt      *string           `yaml:"checked_at" json:"checked_at"`
```

Both new fields are **wrapper-written only**: never written by `operator.Check`, the autopilot engine, or
any `rk operator track` verb — those paths must *preserve* them (they load typed items and write them back
under the lock; verify `track add/update/note/pause/rm`, `adopt`, `export.go` and Check's item rewrite do
not drop or zero them). The doc comment on `TrackedItem` states this ownership, like `Reported`'s
"written only by Check".

**Wrapper write** — new library op in `internal/operator` (e.g. `RecordRunAnswers(statePath string,
answers map[string]string) error` / a combined `RecordRunEnd`, name at apply's discretion) that goes
through the **same locked atomic write path** as `AddNote` (the one `NoteFailure` uses — `operator.Mutate`
under the state-file lock). `internal/operatorloop/notes.go` gets the loop-side caller beside
`NoteFailure`.

**When** — in `operatorloop.Exec` (`internal/operatorloop/exec.go`), after the launcher returns and only
when the run is **clean**: `exit == 0 && outcome != ""` (i.e. `!res.Failed`) **and the launcher actually
ran** (a mechanical-only end — judgment set empty, outcome `mechanical · N actions` — answers nothing,
because no brief was rendered). The wrapper re-reads the ledger and, for every item in **the judgment set
it rendered into this run's brief** whose `operator.PendingInstruction(it.Notes)` holds with an instruction
`at` **≤ the run record's `started_at`**, sets `answered_note_at = at` — **never moving it backwards**
(compare parsed RFC3339; keep the newer). An instruction written *during* the run is newer than
`started_at` and stays pending (it is a new `note@<at>` condition on the next check anyway).

**Judgment set persisted on the record** — `mechanicalPhase` computes the judgment set; it is recorded on
the run record so the end-of-run step (and Activity) know it without recomputation:

```go
// Record (internal/operatorloop/record.go)
Judgment   []ChangeRecord `json:"judgment,omitempty"`   // ids + reasons rendered into the brief
Suppressed []Suppression  `json:"suppressed,omitempty"` // § 3, reasons dropped by the quiet streak
```

**judgmentSet** — the blanket pending-note add becomes:

```go
if at, pending := operator.PendingInstruction(it.Notes); pending &&
    newerThan(at, it.AnsweredNoteAt) &&            // strictly newer; empty AnsweredNoteAt ⇒ true
    !hasReasonKind(out, pos, it.ID, operator.DeltaNote) {
    add(it.ID, pendingNoteReason)
}
```

Unchanged: the check's `note@<at>` condition (still one edge per new instruction), `PendingInstruction`'s
own definition (the drawer's pending marker keeps meaning "no run note since"), and T4's "user notes
always shown" in the brief — a standing instruction stays in every brief that includes the item for
another reason; it just stops being a *reason* to run.

**Failed / lost runs** (non-zero exit, no `outcome:` line, launch failure, lost window — the T12 path)
write nothing here, so the next retry (`failed@<at>`) still carries the note.

### 2. Waiting reminders on a doubling ladder (`internal/operator/check_pane.go`, `check_conditions.go`)

`trackAgent` today keys waiting-aged by the 30-minute bucket:
`agedKey = fmt.Sprintf("%s:%d", agedKey, int(held/agentAgedAfter))`. Replace the bucket with a **ladder
index** over the thresholds **30 m · 1 h · 2 h · 4 h, then +4 h each** (8 h, 12 h, 16 h, …):

| held | key |
|---|---|
| < 30 m | (none) |
| 30 m – < 1 h | `agent:waiting:aged:0` |
| 1 h – < 2 h | `agent:waiting:aged:1` |
| 2 h – < 4 h | `agent:waiting:aged:2` |
| 4 h – < 8 h | `agent:waiting:aged:3` |
| 8 h – < 12 h | `agent:waiting:aged:4` |
| 12 h – < 16 h | `agent:waiting:aged:5` … |

A pure helper (e.g. `waitingLadderIndex(held time.Duration) int`) with named constants (no magic numbers)
owns the table; `agentAgedAfter` (30 m) stays the first rung. `agent:idle:aged` is **unchanged** (once
per stretch). Legacy 30-minute-bucket keys already in an item's `reported` are tolerated — they simply stop
matching (a numeric collision at rollout can at most skip one reminder; acceptable). Update the comments on
`condAgentWaitingAged` and `trackAgent`.

**Brief** — `internal/operator/brief_rules.md` § Notifications and escalation: replace "The check reports
`agent_aged waiting <duration>` again every 30 minutes while a prompt stays unanswered" with the ladder
(again at 30 m, 1 h, 2 h, 4 h, then every 4 h); keep "on each repeat re-check the pane, apply the
auto-default once it applies, spend a retry only within the Bounded retries table, and otherwise re-notify
with the age"; say the reminders lengthen; keep "never go quiet while a prompt waits on the user". Regenerate
the brief golden file(s) under `internal/operator/testdata`.

### 3. Quiet-run streak (`internal/operatorloop`)

**State** — on the ledger item (the plan's preferred option; ledger writes are lock-serialized with Check,
so contention is not a problem), wrapper-written, `omitempty`, beside `answered_note_at`:

```go
// QuietStreak counts consecutive clean runs that did nothing for this item, per reason kind.
type QuietStreak struct {
    Kinds map[string]int `yaml:"kinds" json:"kinds"`        // reason kind → consecutive quiet runs
    Keys  []string       `yaml:"keys,omitempty" json:"keys,omitempty"` // item's Reported at the last quiet run
    At    string         `yaml:"at" json:"at"`              // last quiet run's started_at
}
```

**Update (after every clean launched run)** — for each item in the run's judgment set:

- The item is **not quiet** if any of: the run added a `by: run` note to it (a run note with
  `at ≥ started_at`); the run log shows `rk notify … --title <id>` (parse the self-logged `argv:` lines
  the rk binary appends to the run log via `RK_OPERATOR_RUN_LOG`, `internal/operatorloop/runlog.go`); the
  run log shows an autopilot action for it (a self-logged `rk operator autopilot …` invocation whose argv
  names the item id). → **reset the item's whole map** (clear `Quiet`).
- Otherwise the item **is quiet**: first apply the reset rule below, then increment
  `Kinds[reasonKind(r)]` once per distinct reason kind the item carried in the judgment set, set
  `Keys = item.Reported` and `At = record.StartedAt`.

Failed/lost runs and mechanical-only ends neither increment nor reset.

**Reset rule** — the map resets (is treated as empty) when the item has a condition key in `Reported`
that is not in `Quiet.Keys` (a new fact — e.g. a new `note@<at>`, a new reminder rung
`agent:waiting:aged:<n>`, a new `failed@<at>`), or a `by: user`/`by: chat` note newer than `Quiet.At`.

**judgmentSet drop** — `judgmentSet` drops a reason whose kind has `Quiet.Kinds[kind] ≥ 3` (named const
`quietSuppressAfter = 3`), **unless** the reset rule holds for that item. The drop is returned alongside
the set (signature grows, e.g. `judgmentSet(...) (set []operator.ChangedItem, suppressed []Suppression)`,
`Suppression{ID, Kind, Reason, Quiet int}`), recorded on the run record's `suppressed`, and an item left
with no reasons is not in the set. If every reason is suppressed, the judgment set is empty and the run
ends mechanically (no launcher, no model cost).

**Never suppressed** (exempt regardless of count):

| Reason | How it is recognised |
|---|---|
| `failed` | `reasonKind == operator.DeltaFailed` |
| `agent:waiting` — the prompt itself | `agent_state …→waiting` (kind `DeltaAgentState` with the `→waiting` suffix); its *reminders* (`agent_aged`) are suppressible |
| `done` on a `github-pr` item | kind `DeltaDone` and `item.Kind == operator.KindGitHubPR` |
| `pane_death` / `agent_exited` on non-queue items | kind `DeltaPaneDeath` / `DeltaAgentExited` and the item is not engine-owned (`!engineOwned[id]`) |

**Activity** — the dropped reason is still in the check record (the check is unchanged). The Activity
view renders `suppressed: <kind> after 3 quiet runs` on that fire's row: `api/operator_activity.go`
`activityRun` passes the run record's `suppressed` through (`json:"suppressed,omitempty"`), and
`app/frontend/src/components/operator-activity.tsx` renders one line per suppressed kind (deduped by kind
per row) plus the `OperatorActivityRun` type in `app/frontend/src/api/client.ts`; unit test in
`operator-activity.test.tsx`. No new route, segment or setting.

### 4. In-run notification dedupe (`cmd/rk/notify.go`, `internal/operatorloop`)

**Env** — `launcherEnv` (`internal/operatorloop/exec.go`) additionally exports
`RK_OPERATOR_RUN=<run-id>` and `RK_OPERATOR_SERVER=<server>` (named constants beside `RunLogEnv`).

**Gate** — `rk notify` dedupes only when **both** env vars are set **and** `--title` is non-empty.
Otherwise behaviour is byte-for-byte unchanged (user scripts, agents, the chat).

**Key** — `(server, title, normalised message)`; normalise = lowercase, then replace `\d+[smhd]\b`
durations and remaining digit runs with `#` (durations first, so `45m` → `#`, not `#m`). E.g.
`"Agent waiting 2h on PR 1229"` and `"agent waiting 4h on pr 1230"` share a key.

**State** — `<state home>/operator/<slug>.notify.json`, the same slug/dir as the server's operator state
file (`<slug>.yaml`), mode 0600, written with `fsatomic`:

```json
{ "<key>": { "first": "2026-12-02T10:00:00Z", "last": "2026-12-02T10:30:00Z", "n": 2 } }
```

`n` = sends delivered for the key, `last` = the last delivered send. A send is **allowed** when the key is
unseen, or `now − last ≥ ladder[min(n−1, 3)]` with ladder **30 m · 1 h · 2 h · 4 h** (then 4 h forever),
or `now − last ≥ 24 h` (key reset: n restarts at 1). Corrupt or missing file ⇒ allow (cold start);
deleting the file only lets one repeat through. The state is updated only on a **delivered** send (a
daemon-down failure does not consume a rung). Entries older than 24 h may be pruned on write.

**Suppressed send** — prints nothing, exits 0 (fail-silent contract), does not POST, and appends one line
`notify suppressed: <title> (<n>×)` to the run log (`RK_OPERATOR_RUN_LOG`) so Activity/M2 can count it.
Under `--json` the receipt is `{"delivered":false,"suppressed":true}` (still exactly one document).

**Help** — `rk notify` Long text gains one sentence describing the in-run dedupe; regenerate the
`rk help-dump` fixture (`cmd/rk/help_dump_test.go` golden) and the `rk skill` notify contract if it
documents behaviour.

### 5. Tests (Go table tests beside the code; frontend Vitest)

- `judgmentSet` table: pending instruction answered (`at ≤ answered_note_at`) ⇒ absent; newer instruction
  ⇒ present; failed run (answered not written) ⇒ still present; item in set for another reason still gets
  its brief (standing instruction visible).
- Wrapper integration (`exec_test.go` style): clean run sets `answered_note_at` on judgment-set items
  only; failed run (non-zero exit / no outcome) does not; a note added mid-run (after `started_at`) stays
  pending; `answered_note_at` never moves backwards; mechanical-only end writes nothing.
- Ladder keys: held 29 m / 30 m / 59 m / 1 h / 2 h / 4 h / 8 h / 12 h → none / 0 / 0 / 1 / 2 / 3 / 4 / 5;
  idle aged unchanged.
- Quiet streak: 3 quiet runs ⇒ kind suppressed and recorded; new condition key ⇒ back; newer user note ⇒
  back; run note / notify / autopilot action ⇒ map reset; every never-suppressed kind stays.
- Notify dedupe: ladder spacing (30 m, 1 h, 2 h, 4 h, 4 h), normalisation cases, 24 h reset, corrupt file ⇒
  allow, missing title ⇒ untouched, no env ⇒ untouched (no file written), failed POST ⇒ no state update,
  suppressed send logs the line and exits 0.
- **M1 replay**: a fixture shaped like M1's `gig` ledger (five items each carrying a standing `by: user`
  plan note, plus an unrelated edge per fire) replayed through `judgmentSet` + the answered-note update
  over a sequence of fires: assert each of the five plan notes reaches **at most one** run. If a real `gig`
  ledger is not reachable from this box (it was not found under `~/.local/state/hexokit/operator/`), build
  the fixture synthetically to that shape under `internal/operatorloop/testdata`.

### 6. Docs (Rule 5 — same change)

- `docs/memory/run-kit/operator-state.md`: the two wrapper-written fields (`answered_note_at`, `quiet`)
  in the schema table with their ownership; the waiting-aged condition row and its Design Decision updated
  to the ladder; a new Design Decision **"a clean run answers what it was shown"**.
- `docs/memory/run-kit/operator-loop.md`: judgment set (answered filter, quiet-streak drop, never-suppressed
  table), the run record's `judgment` / `suppressed`, the post-run answered/quiet update, the
  `RK_OPERATOR_RUN` / `RK_OPERATOR_SERVER` env and notify dedupe, Activity's suppressed line.
- `docs/memory/run-kit/operator-brief.md`: reminder ladder in Notifications and escalation.
- `rk notify` help text (+ help-dump fixture); `docs/site/skill/operator.md` → `cmd/rk/skill/operator.md`
  only if it states the 30-minute reminder or notify behaviour.
- `docs/memory/run-kit/cron.md` only if the loop line format changes (it should not — a fully suppressed
  fire still ends `mechanical · N actions`).

### PR evidence

Rule 6: `No recording: internal operator loop behavior` (the Activity line is a small text addition on an
existing row, covered by a unit test) plus the validation run (`just lint`, `just test-backend`,
`just test-frontend`).

## Affected Memory

- `run-kit/operator-state`: (modify) `answered_note_at` + `quiet` wrapper-written item fields; waiting reminder ladder keys; Design Decision "a clean run answers what it was shown"
- `run-kit/operator-loop`: (modify) judgment-set answered filter and quiet-streak suppression, run record `judgment`/`suppressed`, post-run update, `RK_OPERATOR_RUN`/`RK_OPERATOR_SERVER`, in-run `rk notify` dedupe, Activity suppressed line
- `run-kit/operator-brief`: (modify) Notifications and escalation — reminders on a lengthening ladder

## Impact

- **Go**: `internal/operator/schema.go` (fields, `QuietStreak`), a new locked write op in
  `internal/operator` (store/notes), `check_pane.go` + `check_conditions.go` (ladder), `brief_rules.md` +
  brief golden; `internal/operatorloop/{judgment,exec,notes,record}.go` (+ a small run-log argv scanner);
  `cmd/rk/notify.go` (+ a dedupe helper, likely in `internal/operatorloop` or a small new file under
  `internal/operator` so it is unit-testable without the HTTP send); `api/operator_activity.go`.
- **Frontend**: `operator-activity.tsx`, `api/client.ts` type, one unit test.
- **CLI surface**: `rk notify` help text only (no new flags/commands); `--json` receipt gains an optional
  `suppressed` key.
- **State files**: new `<slug>.notify.json` beside the ledger; two new optional ledger keys — older binaries
  reading the ledger drop them on their next write (tolerated: the effect is one extra run).
- **Risk**: ledger corruption/loss is must-fix territory — all ledger writes stay in the locked atomic path;
  Check and track verbs must preserve the new fields (test it).
- Not touched: the check's `note@` condition, `PendingInstruction`, the clock/backoff ladder, the trigger
  door, PR probing (S2), brief Conflicts/diagnosis (S2/S3).

## Open Questions

- None blocking. Plan's S1 open decisions resolved here: quiet map lives on the ledger item; dedupe is
  env-gated `rk notify` (no `rk operator notify`).

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Scope is the plan's S1 Brief only; plan Decisions table, Rules and review bar bind; S2/S3/R*/M2 out of scope | User instruction + plan Rule 2/4 | S:95 R:90 A:95 D:95 |
| 2 | Certain | `answered_note_at` written only by the wrapper on a clean run (exit 0 + outcome line) via the locked ledger write path; set for judgment-set items with a pending instruction `at ≤ started_at`, never moved backwards | Plan Decisions "Answered instruction" + S1 Brief verbatim | S:95 R:75 A:90 D:90 |
| 3 | Certain | `judgmentSet` re-adds `pendingNoteReason` only for an instruction strictly newer than `answered_note_at`; `note@` condition, `PendingInstruction` and the brief's notes-shown rule unchanged | Plan Decisions + S1 Brief | S:95 R:80 A:90 D:95 |
| 4 | Certain | Notify dedupe is env-gated inside `rk notify` (`RK_OPERATOR_RUN` + `RK_OPERATOR_SERVER` + `--title`), not a new `rk operator notify` | Plan open decision states the preference; keeps brief and chat skill command unchanged | S:85 R:80 A:85 D:85 |
| 5 | Confident | Quiet streak stored on the ledger item (`quiet`), not a sidecar file | Plan prefers the item unless contention is a problem; writes are lock-serialized with Check, so it is not | S:80 R:70 A:80 D:75 |
| 6 | Confident | Run record gains `judgment` and `suppressed`; Activity reads `suppressed` from the run record via `activityRun` | Plan: wrapper "knows the run's judgment set from its record"; suppression happens in the wrapper's judgmentSet, not the check | S:70 R:85 A:80 D:70 |
| 7 | Confident | Ladder key index is 0-based over 30m·1h·2h·4h then +4h (`aged:0` at 30 m); plain integer suffix per plan, accepting a one-time numeric collision with legacy bucket keys | Plan names `agent:waiting:aged:<n>`; a collision can skip at most one reminder at rollout | S:65 R:85 A:75 D:60 |
| 8 | Confident | Quiet "reset rule" uses a snapshot of the item's `Reported` keys and the last quiet run's time stored in the streak (`keys`, `at`) | Plan requires detecting "a condition key it did not have at the last quiet run" and a newer user/chat note — needs both snapshots | S:70 R:80 A:75 D:65 |
| 9 | Tentative | "Autopilot action for it" = a self-logged `rk operator autopilot …` invocation in the run log whose argv names the item id; notify detection = self-logged `rk notify … --title <id>` | Plan names the signals but not their parse; the rk self-log (`RK_OPERATOR_RUN_LOG`) records every rk argv, so the log is the mechanical source | S:55 R:80 A:60 D:50 |
| 10 | Tentative | Mechanical pass escalation reasons are suppressible like other kinds (not in the plan's never-suppressed list) | Plan's never-suppressed list is explicit; a run that saw the escalation and did nothing three times is a no-op | S:50 R:80 A:55 D:50 |
| 11 | Tentative | Dedupe state `n` = delivered sends, `last` = last delivered; allowed when unseen, `now−last ≥ ladder[min(n−1,3)]`, or `now−last ≥ 24h`; only delivered sends update state; log line `(<n>×)` uses that `n` | Plan gives `{first,last,n}` and `ladder[n]` without fixing the off-by-one or failure handling; this keeps "first send immediate, second ≥30 m later" | S:55 R:85 A:65 D:50 |
| 12 | Tentative | `--json` on a suppressed send emits `{"delivered":false,"suppressed":true}` | Plan says "prints nothing"; `--json` contract is "exactly one JSON document", so the receipt is kept with an added key | S:45 R:85 A:60 D:50 |
| 13 | Confident | A fully suppressed fire keeps the existing `mechanical · N actions` outcome, so the cron loop line format (and `cron.md`) is unchanged | Avoids a CLI/log surface change; Activity shows the suppressed line | S:60 R:85 A:75 D:70 |
| 14 | Confident | If M1's `gig` ledger is unavailable on this box, the replay test uses a synthetic fixture of the same shape | Not found under `~/.local/state/hexokit/operator/`; the assertion (five plan notes ≤ one run each) is what matters | S:70 R:90 A:75 D:70 |
| 15 | Certain | PR states `No recording: internal operator loop behavior` with validation | Plan Rule 6 names S1 explicitly | S:95 R:90 A:95 D:95 |

15 assumptions (5 certain, 6 confident, 4 tentative, 0 unresolved).
