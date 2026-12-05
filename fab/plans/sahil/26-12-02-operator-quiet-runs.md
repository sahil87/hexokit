# Operator quiet runs — answered notes, repeat suppression, conflict sweep, escalation diagnosis

> Plan doc, written 2026-12-02 from a `/fab-discuss` session (branch `glossy-bluff`, base 5b0cd443). It
> follows `26-11-20-operator-triggers.md`, whose code steps T1–T13 have all shipped (T9 #1185 · T10 #1188 ·
> T11 #1184 · T12 #1181 · T13 #1186) and whose M1 report (§ M1 — Result in that file) is the input here.
> Research behind the choices (how ChatGPT dots, Grok Bot, Hermes Agent, OpenClaw, Claude Code PR Steward,
> Codex, Cursor and gh-aw schedule unattended work) is summarised in § Background. "run-kit" in the step
> table means this repo (hexokit). Every step is in this repo.

**Your involvement.** None until the end. PRs merge when green (`merge-auto`); the operator rolls out the
binary itself (R1, R2) and notifies you before each daemon restart and after verification. You hear from
it only on a halt, at R1/R2, and when the M2 report lands.

**Problem.** M1 measured 12 days of the check-then-run loop on seven servers: 4,299 fires, 91 % a free
`no change`, 278 model runs — and **77 % of the model runs did nothing** (target < 20 %). Token volume is
down ~60 %, so the waste is no longer the clock or idle flicker; it is three narrower things:

1. **Answered notes never clear.** 158 of the 215 no-op runs had only the `new user or chat note`
   reason. `judgmentSet` (`internal/operatorloop/judgment.go`) adds every item for which
   `operator.PendingInstruction` holds to **every** run's judgment set. Only a later `by: run` note
   clears it, and a run that does nothing writes no note (the Observation-notes decision of the parent
   plan). A standing instruction ("waits on the user's release") therefore rides every run forever: on
   `gig` each of five plan notes was in 84 runs.
2. **Repeats are not suppressed.** An unanswered prompt re-enters a run every 30 minutes
   (`agent:waiting:aged:<bucket>`) and each run re-notifies; a run that looked at an item and found
   nothing to do can be offered the same item again on the next unrelated edge; nothing stops the same
   notification text reaching your phone again and again. The open-source agents both learned this the
   hard way (one Hermes watcher: 1,219 runs and 402 copies of the same message over 26 days).
3. **PR field noise, and a blind spot.** Every move of a tracked PR's `mergeable` / `mergeStateStatus`
   is a `changed` delta and therefore a run (`reasonNeedsJudgment`: `DeltaChanged` on a `github-pr`
   item), including `UNKNOWN` ↔ `MERGEABLE` flips GitHub produces while it lazily recomputes. Meanwhile
   only `merge-auto` items get their PR tracked (T11), so a `cherry-pick-ladder` / `stacked-prs` item's PR
   can go `CONFLICTING` and nobody notices. GitHub sends no webhook when a base branch moves under a PR,
   so polling is the only way to see it.

And one gap in what escalations carry: a "Needs you" row tells you *that* something needs you, not
*why* — you open the pane, the checks page and the diff yourself.

---

## Goal

```
trigger ─▶ operator.Check (Go, $0) ─▶ judgment set ─▶ claude -p run ─▶ notes · notify · Activity
                                          ▲                  │
       answered instructions leave it ────┤                  ├─ escalations carry a diagnosis
       quiet repeats leave it ────────────┤                  └─ notify deduped per item + cause
       UNKNOWN / non-actionable PR moves ─┘
       every queue item's PR is watched for conflicts
```

**The rule.** A condition reaches a model run once per *new* fact. A run that looked and decided
"nothing to do" closes the question until something new happens; the user hears about a thing once,
then on a lengthening reminder, never on every tick.

---

## Decisions already taken (do not reopen at intake)

| Decision | Choice | Why |
|---|---|---|
| Answered instruction | A run that **exits cleanly** (exit 0 and an `outcome:` line) answers every pending instruction it was briefed with. The wrapper (Go), not the model, records it on the item as `answered_note_at: <the instruction note's at>`. `judgmentSet` re-adds the pending-note reason only for an instruction **newer** than `answered_note_at`. A failed or lost run records nothing, so T12's `failed@` retry still carries it | The model cannot be trusted to write "I saw it" (that is exactly the no-op note the parent plan removed); the wrapper already writes the ledger (failure notes, `internal/operatorloop/notes.go`) and knows the run's judgment set from its record |
| Standing instructions stay visible | The instruction stays in every brief that includes the item for another reason (T4's "user notes always shown" is unchanged); it just stops being a *reason* to run | "Don't merge until I say" must still bind a later run that comes for a different edge |
| The check's `note@<at>` condition | Unchanged — still one edge per new instruction | It was already edge-triggered; the bug is only the blanket re-add in `judgmentSet` |
| Waiting-prompt reminders | `agent:waiting:aged` keeps re-offering an unanswered prompt, on a **doubling ladder**: 30 m · 1 h · 2 h · 4 h, then every 4 h. The key carries the ladder index instead of the 30-min bucket | The brief's "never go quiet while a prompt waits on the user" stays true; Hermes reminds every 6 h after the first alert; a prompt you have not answered in two hours does not need a phone buzz every half hour |
| Quiet-run suppression | Go counts, per item and reason kind, consecutive clean runs that left **no new `by: run` note, no autopilot action and no notify** on that item (`quiet` streak, stored with the item). At **3**, that reason kind on that item is no longer judgment until a condition key the item did not have before appears or a `by: user`/`by: chat` note lands; Activity shows `suppressed: <kind> after 3 quiet runs` | Hermes' repeat-pause turns the 4th identical result silent; the exit contract already says every action is recorded in a note, so "no note, no action, no notify" is a mechanical definition of a no-op |
| Notification dedupe | `rk notify` called from inside an operator run (the wrapper exports `RK_OPERATOR_RUN=<run-id>` and the server) is deduped per **(server, `--title` item id, normalised message)** — digits and durations stripped — on the same doubling ladder (30 m · 1 h · 2 h · 4 h, then 4 h). A suppressed send is written to the run log and counted in Activity, and still exits 0 (fail-silent contract). The dedupe state is a small file under the operator state dir; deleting it only lets one repeat through | Every product studied makes silence the default and repeats rare; outside a run (`rk notify` from a user script or agent) nothing changes |
| PR coverage | **Every** queue item with a PR gets the `pr-<n>` projection when it is recorded done, whatever its merge mode. `merge-auto` keeps T11's `then: merge-auto …`; the other modes get `then: "watch: route conflicts and red checks to the authoring agent; merge only on the user's word"`. Merge authority is unchanged (brief § Confirmation tiers) | A conflict under a ladder or a stack hurts as much as under merge-auto; tracking is not authority |
| PR field transitions | `UNKNOWN` is never an observation: a probe that reads `UNKNOWN` for `mergeable` or `mergeStateStatus` keeps the previous `last` value for that field and is not a delta. A `changed` delta on a `github-pr` item is judgment only for an **actionable transition** (table in S2's brief); other moves update `last` silently and are visible in the check record | The noise is GitHub's lazy recomputation, not a fact; the run only needs the moves it can act on |
| Conflict handling | A PR that becomes conflicting goes first to its **authoring agent** as a fix request ("rebase on `origin/<base>`, resolve, push") through Pre-send validation when the pane is alive and idle; otherwise the existing one-round temporary-worktree resolution; then note and notify. Same Bounded-retries rows as today | The authoring agent has the context; PR Steward and Mergefest show conflict-keeping is a well-received duty |
| Escalation diagnosis | Gathered **inside the escalating run** (no second run): before an escalation notify, the run collects evidence the tools already print — the pane's last lines, `gh pr checks`, the failed job log tail (`gh run view <run-id> --log-failed`, newly allowed, read-only tier), the conflicting files from its own resolution attempt — and writes it on the item. The Role rule "never read code to reproduce or diagnose" stays: evidence, not source reading | Zero extra runs; the run already holds the context; a separate read-only run would rebuild it at double the cost |
| Jev / a decision model before runs | **Not in this plan.** Revisit only if M2 still shows a no-op share above target | Would hide the logic bugs this plan fixes; needs an OpenRouter key HexoKit does not have |
| This plan's queue mode | **`merge-auto`**, queued in the step order below, group `operator-quiet-runs` | Same as the parent plan: the pipeline's sub-agent review and Copilot are the gate; serial by construction |
| Roll-out | **Twice, by the operator** (R1 after S1, R2 after S3): `rk update` (upgrades and restarts the daemon) → verify on each server running the loop → notify. CI tags every merge to `main`; no `just release` | S1 is the cost fix and should run in production while S2–S3 are built; a daemon restart loses nothing (Constitution II/VI) |
| Model | Sonnet 5.5 at medium for runs, unchanged | Measure (M2) before changing it |
| Review bar | Unchanged from `26-11-16-operator-autopilot-restructure.md` § Decisions: must-fix = merges, pushes, deletes or spawns the wrong thing; loses or corrupts state; crashes the CLI; breaks a plan requirement. Should-fix = everything else | Keeps reviews convergent |

---

## Current state (verified 2026-12-02)

- `main` at 5b0cd443 holds the whole parent plan (T1–T13) and the M1 result. The installed binary on this
  box is `v3.24.2`, which already contains T8–T13; the newest tag is `v3.24.5` (CI tags each merge).
- The live operator chat for this repo is the `operator` window in session `_rk-operator` on tmux server
  `lifetracker` (cwd `/home/sahil/code/sahil87/hexokit`). Find every server running the loop with
  `rk cron list -L <server>` (an `operator loop` entry); M1 saw `hexokit`, `hexokit2`, `loom`, `loom2`,
  `fab_kit`, `gig`, `wt`.
- Code:
  - `internal/operator/schema.go` — `Note`, `PendingInstruction`, `PendingFailure`, `FailureNotePrefix`,
    `TrackedItem` (field order pins YAML order; `reported` is written only by Check).
  - `internal/operator/check_conditions.go` — condition keys (`note@`, `failed@`, `agent:waiting:aged`
    with its 30-minute bucket, `agentAgedAfter`, `idleFloor`), `itemConditions`.
  - `internal/operator/check_probe.go` — `applyProbeOutcome`, `fieldChanges` (every declared-field move
    is a `DeltaChanged`).
  - `internal/operatorloop/judgment.go` — `judgmentSet`, `pendingNoteReason`, `reasonNeedsJudgment`.
  - `internal/operatorloop/exec.go`, `notes.go`, `record.go` — the run wrapper, the `outcome:` capture,
    failure notes, run records (`<run-id>.json`, newest 50 kept).
  - `internal/autopilot/prtrack.go` — T11's projection (`prTrackFields` already includes `isDraft`,
    `mergeStateStatus`; `prTrackThen`); `merge-auto` only today.
  - `internal/operator/brief_rules.md` — the run's rules (Role, tiers, Merging, Pre-send validation,
    Stuck agents, Bounded retries, Notifications and escalation, Allowed tools).
  - `cmd/rk/notify.go` — `rk notify`.
  - Frontend: `components/needs-you-band.tsx` (+ test), `watched-tasks.tsx`, `server-watched-zone/model.ts`.
- Memory: `docs/memory/run-kit/{operator-state,operator-loop,operator-brief,operator-autopilot,operator-triggers}.md`;
  the chat skill is `docs/site/skill/operator.md`, synced to `cmd/rk/skill/operator.md`.

---

## Rules for the operator executing this plan

1. **This plan changes the operator that runs it.** Workers build and test in their own worktrees. The
   live daemons keep the installed `rk` until **R1** / **R2**, which the operator chat runs itself; no
   code step installs a binary or restarts a daemon.
2. One fab change per code step (S1–S3), started with `/fab-new` in a fresh worktree off `main`, using the
   step's **Brief** plus this file's absolute path. **R1, R2 and M2 are executed by the operator chat
   itself**, woken by a cron entry (their briefs give the exact `rk cron add`) — never a queue entry and
   never a `note` item. If a cron delivery fails (M1's did: "agent input not ready"), the step is run by
   hand on the user's word; it is not retried blindly.
3. Queue mode **`merge-auto`**, group **`operator-quiet-runs`**, entries in table order, ids `oq-s1`,
   `oq-s2`, `oq-s3`. A halted PR (closed, red after one fix round) is an escalation to the user, not a wait.
4. Every step's intake copies the review bar into its non-goals; every review dispatch quotes it. A step at
   its third failed review stops and reports findings grouped by class.
5. Each step updates the memory files it touches and, where it changes a CLI surface or the brief, the
   help text, the `rk skill operator` topic, `rk help-dump` fixtures and brief golden files in the same
   change.
6. PR evidence per the constitution: **S3** changes the Needs-you band (desktop + mobile recordings via
   `just demo`). Include Before/After CLI transcripts via `just demo <name> --before` with a command list in `app/backend/tests/demo/` for changes to CLI output or exit status, including S1
   notification output and S2 check output. Document validation of the internal loop behavior.
7. The operator notifies the user (`rk notify`) on the happy path exactly five times: before and after each
   of R1 and R2, and when M2's report is written. Anything else is a halt.

---

## Steps and dependencies

| ID | Repo | Step | Depends on | Size | Gate |
|---|---|---|---|---|---|
| **S1** | ○ pending · run-kit | Condition lifecycle: answered instructions (`answered_note_at`, written by the wrapper on a clean exit) leave the judgment set; waiting reminders on a doubling ladder; quiet-run streak suppression at 3; in-run `rk notify` dedupe per item + cause | — | L | — |
| **R1** | ○ pending · — | Roll-out of S1: `rk update` (restarts the daemon), verify one fire per loop server, notify | S1 | S | operator chat, cron-woken |
| **S2** | ○ pending · run-kit | Conflict sweep: every queue item's PR projected (all modes, watch `then`); `UNKNOWN` is not an observation; only actionable PR transitions are judgment; brief's Conflicts rule routes to the authoring agent first | S1 | M | — |
| **S3** | ○ pending · run-kit | Escalation diagnosis: the escalating run gathers evidence (pane tail, checks, failed-job log tail, conflict files) into a note; `gh run view --log-failed` allowed; the Needs-you row shows it | S2 | M | — |
| **R2** | ○ pending · — | Roll-out of S2–S3: same as R1 | S3 | S | operator chat, cron-woken |
| **M2** | ○ pending · — | Report seven days after R2, M1's method: no-op share (< 20 %), tokens/run (< 60K), suppressed reasons and notifies, conflict events and their outcomes | R2 | S | operator chat, cron-woken |

```
S1 ── R1
 └─── S2 ── S3 ── R2 ── M2
```

S2 depends on S1 because both edit `judgment.go`; S3 on S2 because both edit `brief_rules.md`. Under
`merge-auto` the engine runs S1 → S2 → S3 serially; R1 runs in parallel with S2 (it is not a queue entry).

---

## Briefs

### S1 — Condition lifecycle (run-kit)

**Problem.** § Problem 1 and 2. M1: 158 of 215 no-op runs carried only `new user or chat note`.

- **Answered instructions** (`internal/operator`, `internal/operatorloop`):
  - `TrackedItem` gains `answered_note_at` (`omitempty`, after `reported`). Written **only** by the run
    wrapper, through the same locked ledger write path as the failure note, never by Check, the engine or
    a `track` verb.
  - After a run exits with exit 0 and an `outcome:` line, the wrapper re-reads the ledger and, for every
    item in the judgment set it rendered into this run's brief whose `PendingInstruction` holds with an `at` ≤ the run's
    `started_at`, sets `answered_note_at` to that `at` (never moving it backwards). An instruction written
    *during* the run is newer than `started_at` and stays pending.
  - `judgmentSet` adds `pendingNoteReason` only when the pending instruction's `at` is strictly newer
    than the item's `answered_note_at`. The check's `note@<at>` condition and `PendingInstruction`'s
    own definition are unchanged (the drawer's pending marker keeps meaning "no run note since").
  - Failed / lost runs (T12 path) write nothing here, so the next retry still carries the note.
- **Waiting reminders** (`check_conditions.go`): `agent:waiting:aged` keys carry a ladder index
  (`agent:waiting:aged:<n>`) over 30 m · 1 h · 2 h · 4 h, then +4 h each; `agent:idle:aged` unchanged.
  Update the brief's "Notifications and escalation" paragraph: re-notify on each reminder with the age,
  the reminders lengthen. Legacy bucket keys in `reported` are tolerated (they simply stop matching).
- **Quiet-run streak** (`internal/operatorloop`):
  - After a clean run, for each item in its judgment set: if the run added no `by: run` note to it, the
    run log shows no `rk notify --title <id>` and no autopilot action for it, increment
    `quiet[<reason kind>]` on the item (an `omitempty` map beside `answered_note_at`, wrapper-written);
    otherwise reset the item's whole map.
  - `judgmentSet` drops a reason whose kind has `quiet ≥ 3`, unless the item has a condition key it did
    not have at the last quiet run or a newer `by: user`/`by: chat` note — either resets the map.
  - A dropped reason is still in the check record; Activity renders `suppressed: <kind> after 3 quiet
    runs` on that fire's row.
  - Never suppressed: `failed`, `agent:waiting` (the prompt itself, not its reminders), `done` on a
    `github-pr` item, `pane_death` / `agent_exited` on non-queue items.
- **Notification dedupe** (`cmd/rk` notify, `internal/operatorloop`):
  - The wrapper exports `RK_OPERATOR_RUN=<run-id>` and `RK_OPERATOR_SERVER=<server>` into the launcher's
    environment. `rk notify` with both set and a `--title` dedupes on (server, title, normalised message)
    — normalise by lowercasing and replacing digit runs and `\d+[smhd]` durations with `#`.
  - State: `<state home>/operator/<slug>.notify.json` (0600, `fsatomic`), `{key: {first, last, n}}`; a
    send is allowed when `now − last ≥ ladder[n]` (30 m · 1 h · 2 h · 4 h, then 4 h), and resets when the
    key is unseen for 24 h. Corrupt or missing file ⇒ allow (cold start).
  - A suppressed send prints nothing, exits 0, and appends `notify suppressed: <title> (<n>×)` to the run
    log so Activity can count it. Without `RK_OPERATOR_RUN` nothing changes.
- Tests: `judgmentSet` table (pending answered ⇒ absent; newer instruction ⇒ present; failed run ⇒ still
  present); wrapper integration (clean run sets `answered_note_at`; failed run does not; mid-run note stays
  pending); ladder keys; quiet streak (3 quiet ⇒ suppressed; new condition key ⇒ back; user note ⇒ back;
  never-suppressed kinds); notify dedupe (ladder, normalisation, corrupt file, no env ⇒ untouched).
  Replay one of M1's `gig` ledgers through `judgmentSet` in a test fixture and assert the five plan notes
  reach at most one run each.
- Docs: `operator-state.md` (the two new wrapper-written fields, a Design Decision "a clean run answers
  what it was shown"), `operator-loop.md` (judgment set, quiet streak, notify env), `operator-brief.md`
  (reminder ladder), `cron.md` if the loop line format changes, the `rk notify` help text.

### R1 — Roll-out of S1 (operator chat, cron-woken, no fab change)

The chat adds this entry **when it queues the plan** (it learns nothing between messages, so it cannot
add it when S1 finishes). Each fire is one chat turn, so the cadence is hourly, not tighter:

```sh
rk cron add -L <this server> --name "oq r1" --every 1h --role operator --deliver when-idle \
  "operator: plan fab/plans/sahil/26-12-02-operator-quiet-runs.md — if oq-s1's PR is merged, execute step R1 now and then rk cron rm this entry; otherwise reply 'R1 waiting' and do nothing else."
```

R1: confirm `main` has S1's merge and a tag newer than it exists (`git ls-remote --tags origin`); `rk notify`
"R1: updating rk and restarting the daemon for operator S1"; run `rk update` (it upgrades through brew and
restarts the daemon — one daemon serves every tmux server on the box); verify with `rk --version`, then on
each server running the loop `rk operator wake -L <server> --reason r1-verify` and, after the next tick,
that the Activity row for that fire exists and the run record (if a run started) behaves as S1 says;
`rk notify` the result. A failed verification is a halt (notify, stop), never an improvised rollback — the
user decides.

### S2 — Conflict sweep (run-kit)

**Problem.** § Problem 3.

- **Projection for every mode** (`internal/autopilot/prtrack.go`, rules): the autopilot's Q1 row (`record-done`) executor
  projects the PR for `cherry-pick-ladder` and `stacked-prs` items too. `then` is per mode: `merge-auto`
  keeps `prTrackThen`; the others get `watch: route conflicts and red checks to the authoring agent;
  merge only on the user's word`. The collision rule, the `pr_tracked` marker and the no-PR retry are
  unchanged. Brief § Confirmation tiers: say explicitly that a `watch:` projection carries no merge
  authority (it needs a `by: user`/`by: chat` note, as any non-queue `github-pr` item).
- **`UNKNOWN` is not an observation** (`internal/operator/check_probe.go`): when a declared field's new
  value is the string `UNKNOWN` and the field is `mergeable` or `mergeStateStatus`, keep the previous
  value in `last` for that field; if nothing else moved, it is not a delta (`Unchanged++`). The first
  probe of an item with an empty `last` may store `UNKNOWN` (it has nothing to keep).
- **Actionable transitions** (`internal/operatorloop/judgment.go`): a `changed` delta on a `github-pr`
  item is judgment when any field change is in this table (from any value); otherwise it is recorded but
  not judgment.

  | Field | To | Why it is actionable |
  |---|---|---|
  | (first probe — `last` was empty) | any | new item, the run decides |
  | `state` | any | merged / closed / reopened |
  | `isDraft` | any | ready-for-review or back to draft |
  | `mergeable` | `CONFLICTING` | conflict appeared |
  | `mergeStateStatus` | `DIRTY` | conflict appeared |
  | `mergeStateStatus` | `CLEAN`, `UNSTABLE`, `HAS_HOOKS` | mergeable now — the merge-auto merge point |
  | `mergeStateStatus` | `BLOCKED` from `CLEAN` / `UNSTABLE` / `HAS_HOOKS` | a required check went red or a review is required |
  | `mergeStateStatus` | `BEHIND` | only when the item's queue mode is `merge-auto` (branch protection wants it up to date) |

  Before coding, measure from the M1 window's cron logs and check records how many runs had only a
  `changed` reason on a `pr-*` item and which transitions they were; put the counts in the intake. If the
  data shows a transition that led to a real action and is not in the table, add it and say why.
- **Brief § Merging → a `### Conflicts` subsection**: a PR item whose `mergeable` is `CONFLICTING` or
  `mergeStateStatus` is `DIRTY`: (1) authoring pane alive and idle → fix request through Pre-send
  validation: "PR #<n> conflicts with `origin/<base>`. Fetch, rebase onto `origin/<base>`, resolve the
  conflicts, run the tests, and push with `--force-with-lease`."; (2) otherwise, under any mode, the
  existing temporary-worktree resolution, one round; (3) then note and notify. A conflict on a `stacked-prs`
  successor whose predecessor just merged is the existing re-seat, not this rule.
- Tests: projection per mode (`then` text, idempotent second pass, collision); `UNKNOWN` retention
  (`MERGEABLE`→`UNKNOWN`→`MERGEABLE` is zero deltas; first probe `UNKNOWN` is stored); transition table
  as a judgment-set table test; a loop integration case: ladder item done → `pr-<n>` (watch) → probe
  flips to `CONFLICTING` → run launched with that reason; `UNKNOWN` flip → no run.
- Docs: `operator-autopilot.md` (projection for every mode, the `watch:` then), `operator-loop.md`
  (actionable PR transitions, `UNKNOWN`), `operator-state.md` (probe `last` retention),
  `operator-brief.md` (Conflicts, watch authority).

### S3 — Escalation diagnosis (run-kit)

**Problem.** An escalation tells the user *that* something needs them, not *why*.

- **Brief** (`brief_rules.md`):
  - § Notifications and escalation: before an escalation notify, gather a **diagnosis** from evidence
    the tools print, at most ~800 characters: the pane's last lines (the capture you already took),
    for a red check `gh pr checks <n>` plus the failed job's tail
    (`gh run view <run-id> --log-failed | tail -n 40`), for a conflict the file list from your
    resolution attempt (`git diff --name-only --diff-filter=U`), and what you tried. Write it on the item
    as one note: `escalated: <the one action you need>` on the first line, then the diagnosis lines.
    The notify carries the first line plus "details in Tasks".
  - § Role: amend "Never read code to reproduce or diagnose" to "Never read source to reproduce or
    diagnose; collect the evidence the tools already print (Notifications and escalation)".
  - § Allowed tools and § Confirmation tiers (read-only): add `gh run view <id> --log-failed`.
- **Needs-you band** (`components/needs-you-band.tsx`, `server-watched-zone/model.ts` if it derives the
  rows): an escalation row shows the note's first line as today; the remaining lines render under it,
  collapsed to one line with a `▸` expander (keyboard reachable; register nothing new in the palette —
  it is row-local). Long lines wrap; monospace as everywhere. Mobile: same, full width.
  Read first how the band derives escalation rows today (engine escalations are `escalated:` notes too)
  and keep single-line notes rendering exactly as now.
- Tests: brief golden file; band unit tests (single-line unchanged; multi-line collapsed/expanded;
  keyboard toggle); one Playwright e2e for the expander.
- PR evidence: `just demo` desktop + mobile, before/after, an escalation with a diagnosis.
- Docs: `operator-brief.md`, `ui/` memory for the Tasks band.

### R2 — Roll-out of S2–S3 (operator chat, cron-woken, no fab change)

Same as R1 with `--name "oq r2"`, also added at queue time, gated on `oq-s3`'s PR being merged. After
verification, add M2's entry (below) and remove this one.

### M2 — Report (operator chat, cron-woken, no fab change)

R2's last action:

```sh
rk cron add -L <this server> --name "oq m2 report" --cron "<minute> <hour> <day> <month> *" --role operator --deliver when-idle \
  "operator: plan fab/plans/sahil/26-12-02-operator-quiet-runs.md — execute step M2 (the one-week report) now, then rk cron rm this entry."
```

dated R2's completion plus seven days. Use M1's method exactly (parent plan § M1 — Result: cron logs for
counts, `claude -p` transcripts matched by run id, the same no-op classification) over the window from
R1 (S1's effect) and separately from R2. Report: loop fires/day and `no change` share; model runs/day;
no-op share (target < 20 %); tokens per run (target < 60K median total-in); reasons suppressed by the
quiet streak and how often a suppressed kind came back; notifies sent vs suppressed; conflict events and
what the run did with each; escalations carrying a diagnosis. Write one note on an `m2-report` item with
the table and a one-line verdict, append the same table to this file as § M2 — Result (a docs PR), then
`rk notify`. If the no-op share is still above target, name the top three remaining reason kinds — that is
the input for the next plan (and the point to reconsider a decision model before runs).

---

## Background (research, 2026-12-02)

- Every always-on agent studied separates a **gate** (code, no model) from a **fresh run** with notes as
  memory; the operator already has that shape. Hermes: `wakeAgent:false` scripts and output hashing;
  OpenClaw: condition scripts with `fire:false` and saved state, which is *not* saved when the fired run
  fails (T12's equivalent); silence markers (`NO_REPLY`, `[SILENT]`) only hide output — the model still runs.
- Repeat suppression in the wild: Hermes keys failures by error signature (one alert, a reminder every
  6 h, `ack` silences) and its repeat-pause plugin silences the 4th identical result; gh-aw closes older
  reports; Codex archives runs with nothing to report; Devin notifies on failure only; Grok Bot keeps runs
  with nothing to report quiet.
- Conflict keeping is a well-received duty (Claude Code PR Steward merges the base to resolve conflicts;
  gh-aw Mergefest); Claude's own docs note GitHub emits no webhook when the base moves, so it must be
  polled. Open-ended "find something to improve" work has the weakest reception and is not in this plan.

## Open decisions (resolve at each step's intake)

| Step | Question |
|---|---|
| S1 | Whether the quiet-streak map lives on the ledger item (wrapper-written, like `answered_note_at`) or in a sidecar file beside the run records — prefer the item unless the ledger write contention with Check is a problem |
| S1 | Whether notify dedupe belongs in `rk notify` (env-gated) or in a thin `rk operator notify` the brief switches to — prefer env-gated `rk notify` so the brief and the chat skill do not change their command |
| S2 | The exact transition table, after the M1-window measurement |
| S3 | One multi-line `escalated:` note vs a paired `diagnosis:` note, depending on how the band derives rows |

## Non-goals

- A decision model (Jev) or any second model tier before runs.
- Proactive work beyond the conflict sweep (digests, untracked-work suggestions) — a later plan if M2 is good.
- Changing the run model, the backoff ladder of the clock, or the trigger door.
- New drawer segments, routes or settings.
