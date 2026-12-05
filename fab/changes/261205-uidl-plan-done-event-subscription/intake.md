# Intake: Plan-complete reporting (`plan-done` event subscription)

**Change**: 261205-uidl-plan-done-event-subscription
**Created**: 2026-12-05

## Origin

One-shot `/fab-new` invocation, no prior conversation. The raw input:

> Execute step G2 (reporting plan complete) of the plan at fab/plans/sahil/26-12-05-conductor-groundwork.md (repo-relative; on main since e731288a). Read the whole plan first: 'Decisions already taken' binds you and is not reopened at intake. The step's 'Proposed design' is a proposal: at intake, confirm or change it, and record in the intake how each 'Settle at intake' point was settled and why. The companion file fab/plans/sahil/26-12-05-conductor.md is a design record for context only, not a plan to execute. Then implement only the G2 section. It builds on G1 (the once schedule kind), which your branch already carries.

The plan is `fab/plans/sahil/26-12-05-conductor-groundwork.md`. Its § "Decisions already taken"
binds this change and is not reopened: MCP over HTTP between machines, no auth, `rk` holds the MCP
connection, **events not polling** (a subscriber is told once when something becomes true), and the
first events are plan-finished, something-needs-you and a timer, with **a subscription firing once
by default**. This change builds the first of those events. `fab/plans/sahil/26-12-05-conductor.md`
was read as context only.

**Scope is G2 only.** Not in this change: G3 (`internal/mcpclient`, `rk mcp call`), G4 (`--host`),
the "something needs you" event, delivery to a subscriber on another machine (the Conductor plan's
K8), and everything the plan lists under "Out of scope".

**G1 is on this branch** (commit 92578b91, change `261205-nq9p-cron-one-shot-timer`): the `once`
schedule kind, receipts in the delivery log, and the tick's spent-one-shot removal. G2 builds on
that code as it was built, which differs from G1's intake in two ways that matter here:

- A one-shot with `wake_on` is rejected (`schema.go` `validateSchedule`:
  `wake_on does not apply to a once schedule`). `docs/specs/cron.md` gives the reason: "A wake fire
  that is held, or answered by a respawn command, has used up its edge without delivering … Event
  subscriptions that fire once need an event that stays pending." G2 has to supply that pending
  event.
- A receipt is a log line that carries the one-shot's own time (`LogLine.At == Schedule.At`,
  `once.go`). A subscription with no time has `at = 0`, so it needs its own receipt rule.

The plan's G2 "Proposed design" was checked against the autopilot and cron code on this branch. It
is **confirmed with three changes**, each recorded with its reason in § Changes to the proposed
design. The four "Settle at intake" points are settled in § Settled at intake.

## Why

The Conductor (the agent above the operator, one per machine) is woken by events, never by a polling
loop. The first event it needs is "the plan I started has finished". Today nothing delivers that.
`autopilot.Status` computes `Complete` and a summary (`Queue complete. N PRs ready for review`), but
only for a caller that asks. The engine's escalations go to the user as push notifications. An agent
that wants to know when a plan is done has to poll `rk operator autopilot status`, which is the
billing pattern the operator redesign removed (§ Decisions already taken: "Events, not polling … The
operator's billing history").

If this is not built, the Conductor's only options are a repeating cron entry that asks "is it done
yet?" (a polling loop with a model call per tick) or a person telling it.

It is built inside cron, not as a second system (the plan's rule: "Nothing here adds a second
system"). A plan-complete report is a cron entry, so it reuses the durable per-server entry file,
target resolution at fire time, the `deliver` and `if_absent` policies, the delivery log, the
entry-file lock, and G1's fire-once-then-remove behaviour. The one new piece of state is a small
per-server events file, which is the door between the process that sees the plan finish (a CLI
process running an autopilot pass) and the process that delivers (the daemon's cron tick).

## What Changes

### What "plan" and "complete" mean (from the plan, confirmed against the code)

- **A plan is a group.** `rk operator autopilot queue --group <name>` stamps `group` on every item
  of that call in the engine file (`engineItem.Group`, `internal/autopilot/enginefile.go`). The chat
  passes the plan's slug as the group. This is an existing recorded decision
  (`docs/memory/run-kit/operator-autopilot.md` § "A plan is a group"). The group is also the tmux
  session the plan's agent tabs land in. Several `queue` calls may share one group.
- **Complete means every item of the group is done**: each one derives `QueueDone`
  (`internal/autopilot/status.go`). An item is done when its pipeline reached its terminus or its
  `stop_stage`, or, for a plain agent, when its branch PR is merged or open with required checks not
  pending. A `skipped` or `paused` item is not done, so a plan with one never completes and never
  reports.
- **Done is not merged.** In `cherry-pick-ladder` and `stacked-prs` the PRs are waiting for the
  user's review. In `merge-auto` each item waits for its predecessor's PR to merge, but the last
  item's own PR may still be open when the plan completes. Merging is the operator run's work, not
  the engine's. Every place this change documents the event says so (§ 9).

### 1. The edge: `internal/autopilot`

`engine.pass` (`step.go`) runs observe → derive → decide → execute. Add one stage after `execute`,
skipped under `DryRun` and for the read-only status view: **report completed plans**.

- Group the engine file's queue items by `group`. Items with no group are ignored (settled point 3).
- A group is complete when it has at least one item and **every item has a stored `done_at`** in a
  fresh read of the engine file taken after the executors ran. The stage runs in the same pass that
  wrote the last `done_at` (`recordDone`), so the report is not delayed by a pass. Stored `done_at`
  is used instead of the pass's observed-but-unwritten completion so the report rests on a durable
  fact and cannot flap if a `done_at` write was refused (`errItemChanged`).
- **The completion's identity** is the group plus the newest `done_at` among its items. The event id
  is `plan-done:<group>:<unix seconds of that done_at>`.
- **The dedupe record** is a new top-level map in the engine file, beside `queue`:

```yaml
version: 1
plan_done:
  auth: "2026-12-05T19:04:11Z"     # newest done_at of the completion already reported
queue:
  - id: auth-1
    group: auth
    done_at: "2026-12-05T18:40:02Z"
  - id: auth-2
    group: auth
    done_at: "2026-12-05T19:04:11Z"
```

  `engineState` gains `PlanDone map[string]string` (`yaml:"plan_done,omitempty"`). A group is
  reported when it is complete and `plan_done[group]` differs from its newest `done_at`. This is the
  same idea as the escalate-once keys (`engineItem.Escalated`), keyed by group instead of by item.
  Storing the completion's identity instead of a boolean means there is nothing to clear: a later
  `queue --group auth` call adds unfinished items, the group stops being complete, and when it
  completes again its newest `done_at` is later, so it reports again. A `plan_done` key whose group
  has no items left is dropped by the same write.
- **Order of the two writes: the event first, then the record.** The pass hands the event to a new
  seam, `Env.ReportPlanDone func(ctx context.Context, ev PlanDone) error`. Only when it returns nil
  does the pass write `plan_done[group]` (through `mutateEngine`). A crash between the two leaves
  the record unwritten; the next pass reports again with the same event id, and the events file
  refuses a second line with an id it already holds (§ 2). The other order could lose the event for
  good, and "a timer that silently never fires is worse than a late one" (the plan, G1).
- A nil `ReportPlanDone` disables the stage (tests and any caller that wires none).
- A failed report is joined into the pass's returned error, the record is not written, and the next
  pass retries. No new escalation path.
- **The facts the event carries** are gathered here, because only the pass can read them:

```go
// PlanDone is one plan's completion, as the pass reports it.
type PlanDone struct {
    ID    string   // "plan-done:auth:1796497451"
    Group string   // "auth"
    Items int      // number of items in the group
    PRs   []string // PR URLs, in queue order; items without a PR are left out
}
```

  For each item with a repo and a branch, one `viewPR(ctx, repo, branch, "url,headRefName")`
  (`gate.go`), the same lookup `completionSummary` makes. A PR counts only when `headRefName` equals
  the branch (the existing guard against gh reading an all-digit ref as a PR number). A failed
  lookup or "no PR" leaves that item out; it never blocks the report. Items that stopped at a
  `stop_stage` before `ship` have no PR by design. The lookups happen once per completion, in the CLI
  process, at no model cost.
- The pass adds one `Action{Kind: "plan-done", Item: <group>, Detail: "<n> items"}` to its result
  (new constant `ActPlanDone`), so `rk operator autopilot step` and the run record show that the
  report was made.
- Every verb that runs a pass reports: `step`, `queue`, `stop`, `rm`, `resume`, and the pass inside
  `rk operator run-exec`. `status` and `--dry-run` never do.
- `cmd/rk/operator_autopilot.go` `autopilotEnvFn` wires the seam to the cron events file for
  `env.Server` (§ 2). `internal/autopilot` does not import `internal/cron` today and still does not.

### 2. The door: a per-server events file (`internal/cron`, new `events.go`)

`<state home>/cron/<slug>.events`, JSON lines, one per event, beside the entry file, the log, the
cursor and the wake marker. `dir.go` gains `EventsPath(dir, slug)` and the package comment's state
layout gains the row.

```json
{"id":"plan-done:auth:1796497451","ts":1796497455,"kind":"plan-done","group":"auth","items":3,"prs":["https://github.com/sahil87/hexokit/pull/1290","https://github.com/sahil87/hexokit/pull/1291"]}
```

- `Event{ID, TS, Kind, Group, Items, PRs}`. `ts` is when the line was appended (unix seconds). The
  server is the file's slug and is not repeated in the line.
- `Kind` is a new closed set, so it is a named type with constants and a parse function
  (`fab/project/code-quality.md`): `EventKind`, `EventPlanDone = "plan-done"`, `ParseEventKind`.
  The second event ("something needs you") is a later addition to this set.
- `AppendEvent(dir, slug string, ev Event) error`: under an exclusive flock on the events file
  (a short bounded wait, then an error), read the file; if a line with `ev.ID` is present, return
  nil without writing; otherwise append the line and, when the file then holds more than
  `maxEventLines` (200), rewrite it atomically (`fsatomic.WriteFile`) with the newest 200. The
  existing wake marker is not enough for this: it holds one pending reason and a later write
  overwrites it (`wake_marker.go`), and events must not overwrite each other.
- `ReadEvents(path) ([]Event, error)`: an absent file is `(nil, nil)`; a file that exists and cannot
  be read is an error; a line that does not parse is skipped. The tick reads without the lock
  (appends are single `O_APPEND` writes and the trim is a rename).
- **No subscriber, no change.** The line is written whether or not any entry subscribes, and nothing
  else happens.
- Class (Constitution II): durable state the daemon does not own alone. It is written before the
  pass acknowledges the completion (the `plan_done` record follows it), and a fresh daemon reads it
  from disk. Deleting it loses the events still pending in it and nothing else.

### 3. The subscription: schema (`internal/cron/schema.go`)

A subscription is a cron entry: a one-shot with no time and a `wake_on` naming the event.

```yaml
entries:
  - id: p3x8
    name: auth plan finished
    schedule: { kind: once }
    wake_on: { event: plan-done, group: auth }
    target: { kind: role, role: conductor }
    payload: "The auth plan finished. Check its PRs and report."
    deliver: when-idle
    if_absent: skip
    created_by: { pane: "%12", at: 1796474400 }
```

- New constant `WakePlanDone = "plan-done"` beside `WakeAgentStateChange`.
- `WakeOn` gains `Group string` (`yaml:"group,omitempty"`). `scope` is not reused for it: `scope` is
  the fingerprint scope of `agent-state-change` and its only value is `server`.
- `validateSchedule`:
  - kind `once` needs `at > 0`, **or** `at == 0` together with `wake_on.event == plan-done` (the
    untimed form).
  - The G1 rule "wake_on does not apply to a once schedule" narrows to: a **timed** one-shot carries
    no `wake_on`. `--in`/`--at` with any `--wake-on` stays rejected.
  - `wake_on.event == plan-done` requires the untimed one-shot form (settled point 4), a `group`
    that passes the same name rule as `autopilot queue --group`
    (`validate.ValidateNewName(name, "Group name")`, not starting with `tmux.ReservedSessionPrefix`;
    share the check, do not copy it), and an empty `scope` and zero `debounce`.
  - `group` on any other event is rejected (`group only applies to wake_on plan-done`).
- `validateLoop` already rejects `once` for the operator-loop entry.
- An older `rk` reading a file with a subscription skips that entry with an `entry-invalid`
  diagnostic (the tolerant load) and loads the rest.

### 4. Due math, receipts and derivation (`once.go`, `evaluate.go`, `derive.go`, `log.go`)

**Due.** `EvalInput` gains `Events []Event` and `EventsUnreadable bool`. A subscription `e` is due
when an event `E` exists with `E.Kind == plan-done`, `E.Group == e.WakeOn.Group` and
`E.TS >= e.CreatedBy.At`, and `e` is not spent. The oldest such event is the one it fires for.

- No cursor is involved (§ Changes to the proposed design, 1). The event stays in the file, so it
  stays pending for this entry until the entry's receipt is logged: a `when-idle` hold writes no
  line and the fire is recomputed as due on the next tick; a successful respawn command writes a
  `pending` line and the entry is due again on the next tick. This is the pending event G1's spec
  asked for.
- `created_by.at` bounds it: a subscription only sees events appended at or after it was added. An
  earlier plan that used the same group name cannot fire it.
- The schedule switch's `case ScheduleOnce` must not treat the untimed form as time-due:
  `onceTimePassed` is true for `at == 0`. Untimed means `schedDue = false`; only the event makes it
  due.
- The wake block gets a `plan-done` branch that never touches the wake cursor. Any other event on an
  untimed one-shot cannot load (validation).
- The existing order holds: spent check first (`once-spent`), then muted, then due math. A muted
  subscription stays and fires after unmute while its event is still in the file.
- `EventsUnreadable` holds subscriptions back with an `events-unreadable` diagnostic, the way
  `LogUnreadable` holds one-shots.
- The fire carries `Reason = "event:plan-done"` (a helper beside `TriggerFireReason`), `DueAt = now`
  (no `when-idle` hold bound, as for every one-shot), and the matched event in a new `Fire.Event`
  field.

**Receipts.** `LogLine` gains `Event string` (`json:"event,omitempty"`): the id of the event a fire
was for.

- `stampOnce` also stamps `Event` from `fire.Event` when the fire has one. For an untimed one-shot
  it sets `Late` to `now − event.ts` (how long after the plan finished the line was written), not
  `onceLate(0, now)`, which would be the unix time.
- `onceReceipt`: a timed one-shot keeps G1's rule (`l.At == e.Schedule.At`). An untimed one-shot's
  receipt is an own line with a non-empty `Event`. An edit's `rescheduled` line carries neither, so
  it never spends a subscription.
- `keepsReceipt` (the log-trim exemption) becomes `(l.At != 0 || l.Event != "") && ids[l.Entry]`.
- The one-fire rule is G1's, unchanged: the first logged outcome spends the subscription
  (`delivered`, `failed: …`, `skipped-busy`, `skipped-absent`, `notified-absent`,
  `respawn-failed: …`, `rate-capped`, `no-deliverer`), a successful respawn command is the one
  `pending` exception, and `removeSpentOnce` then removes the entry. No new removal code.

**Derivation.** `DeriveEntry` for an untimed one-shot: `HasNextFire = false` (it has no time; today
`time.Unix(0, 0)` would read as "due").

### 5. What arrives (`deliver.go`, `cmd/rk/cron_respawn_session.go`)

The subscriber gets the entry's own text, a blank line, then one line the daemon builds from the
event record:

```
The auth plan finished. Check its PRs and report.

[rk event] plan-done server=work group=auth items=3 prs=https://github.com/sahil87/hexokit/pull/1290,https://github.com/sahil87/hexokit/pull/1291
```

- Grammar (settled point 1): the literal prefix `[rk event] `, the event kind, then space-separated
  `key=value` tokens in a fixed order, always all present: `server`, `group`, `items`, `prs`. No
  value contains a space (group names and URLs cannot). `prs` is a comma-separated list of PR URLs,
  or the word `none`. When there are more than `maxEventLinePRs` (20), the first 20 are listed and a
  fifth token `prs_omitted=<n>` follows.
- One function renders the delivered text, `Fire.Text()` (payload, plus the line when `Fire.Event`
  is set), and both delivery paths use it: `EngineDeliverer.Deliver` (`deliver.go`) and the
  session-resume path (`cronSessionRespawnDeliverFn` in `cmd/rk/cron_respawn_session.go`). Today
  both read `fire.Entry.Payload` directly.
- The subscriber does not supply these facts and cannot change them.

### 6. Tick (`tick.go`)

- Read the events file once per server before `Evaluate`; pass `Events` and `EventsUnreadable`. A
  read failure adds an `events-unreadable` diagnostic.
- No other tick change: `appendFireLine` → `stampOnce` already runs for every fire and absent-fire
  disposition, and `removeSpentOnce` already sweeps spent one-shots.

### 7. CLI: `rk cron add | edit | list`

```sh
rk cron add "The auth plan finished. Check its PRs and report." \
    --once --wake-on plan-done --group auth --role conductor
```

- `--once` (bool) joins the exclusive schedule set, which grows from six flags to seven: `--every`,
  `--idle-every`, `--backoff`, `--cron`, `--in`, `--at`, `--once`. It builds
  `Schedule{Kind: once}` with no time. Update `cronScheduleFlagNames`, the `cronScheduleExactlyOne`
  message, `Use`, `Long`, `Example`, and the parent `rk cron` `Long`.
- `--wake-on` accepts `agent-state-change` or `plan-done`. Its help text carries the meaning:
  `plan-done: every item of --group finished its pipeline (PRs ready for review, not merged)`.
- `--group <name>`: the plan's group. Required with `--wake-on plan-done`; a usage error with
  anything else.
- Usage errors (exit 2), each naming the flag to add or drop:
  - `--once` without `--wake-on plan-done` (`--once needs --wake-on plan-done --group <name>`).
  - `--wake-on plan-done` without `--once` (settled point 4), or without `--group`.
  - `--wake-scope` or `--wake-debounce` with `--wake-on plan-done`. For `plan-done` the block is
    built with no scope and no debounce (the flag defaults are not applied).
  - `--in`/`--at` with any `--wake-on` (G1's rule, message unchanged).
  - A `--group` that fails the name rule.
- Default `--deliver` is `when-idle`, by the existing one-shot rule in `cron.Add`.
- `cronScheduleSummary` for a subscription reads `once on plan-done auth`, in the add receipt
  (`p3x8 auth plan finished [once on plan-done auth -> role:conductor]`), the `--json` receipt and
  the list table. `rk cron list --json`: `wake_on` gains `group` (`cronListWakeOn`).
- `rk cron edit`: a subscription is created with `add`; `edit` gets no `--once` and no `--group`.
  `edit --wake-on plan-done` is a usage error that says so. Editing a subscription's `--name`,
  `--deliver`, `--if-absent` and `--respawn` works as for any entry. `edit --wake-on none` alone on
  a subscription fails validation with a message that points at `rk cron rm`;
  `edit --wake-on none --in 20m` turns it into a timed one-shot. Update `edit`'s `--wake-on` help.

Before changing help text, check the surface against `shll standards` (Constitution § Toolkit
Standards): `principles`, `help-dump`, and `skill` for the skill topics.

### 8. MCP, HTTP API and frontend

- **MCP `cron_add` row** (`internal/mcp/policy.go`): three new args. `once` (`Flag: "--once"`,
  `ArgBoolean`, "Fire once on an event instead of at a time; needs wake_on and group"), `wake_on`
  (`Flag: "--wake-on"`, `ArgString`, `Enum: ["plan-done"]`), `group` (`Flag: "--group"`,
  `ArgString`, "The plan's group, as passed to operator autopilot queue"). `agent-state-change` is
  not exposed over MCP today and stays unexposed. `cronAddDescription` gains `once` in the
  exactly-one schedule list and two sentences: what `plan-done` means (not merged) and the line that
  is appended. The drift guards must pass (`cmd/rk/mcp_test.go` `TestMCPTableResolves`,
  `internal/mcp/policy_test.go`, `cmd/rk/mcp_e2e_test.go`); add a `cron_add` call with
  `once` + `wake_on` + `group` to the e2e test. No new tool. `docs/specs/mcp.md` lists the
  `cron add` flags; add the three.
- **HTTP API** (`app/backend/api/cron.go`): read shapes only. `cronWakeOnJSON` gains `Group`
  (`json:"group,omitempty"`); `cronDeliveryJSON` gains `Event` (`json:"event,omitempty"`).
  `POST /api/cron/create` takes no `wake_on` today and still takes none, so a subscription cannot be
  created from the dialog. No new route.
- **Frontend**: `app/frontend/src/api/client.ts` `CronWakeOn` gains `group?: string`.
  `app/frontend/src/lib/cron-schedule.ts` `describeSchedule`: a one-shot with no `at` and
  `wakeOn.event === "plan-done"` reads `once, when plan <group> is done` and does not get the
  generic `; wakes on …` suffix. Without this the Cron List row would read
  `once at an unknown time; wakes on plan-done`. The edit dialog (`cron-create-dialog.tsx`) already
  hides the Once kind for an entry with a wake trigger; verify that opening a subscription and
  saving a name or delivery change sends no `schedule`, and add a test for it. Vitest for the
  sentence and the dialog case.

### 9. Docs

- `app/backend/cmd/rk/skill/cron.md` and its mirror `docs/site/skill/cron.md` (a drift guard keeps
  them identical apart from the site header): `--once --wake-on plan-done --group`, what `plan-done`
  means (every item of the group finished its pipeline: PRs ready for review, **not merged**; a
  skipped or paused item keeps the plan from completing; items queued without `--group` report
  nothing), the appended line and its grammar, that a subscription only sees events newer than
  itself, that its first logged outcome is final (so pair it with `--if-absent notify` or `respawn`
  if the target may be gone), and a worked example. Replace the line "`--wake-on` does not combine
  with a one-shot" with the narrowed rule.
- `app/backend/cmd/rk/skill/operator.md` (and its site mirror if one exists): one short paragraph
  that a plan queued with `--group` reports `plan-done` when all its items are done, and that the
  operator itself does not need to subscribe.
- `docs/specs/cron.md`: § Cron State (the `.events` file and a subscription in the schema example),
  § Schedules (replace the "No `wake_on`" bullet under the one-shot with the untimed form; add a
  "Plan-done subscription" paragraph: the event, pending-until-receipt, `created_by.at` bound, the
  receipt rule, the appended line), § Delivery (the `event` line field and the `event:plan-done`
  reason), § API & CLI.
- `docs/site/cron-schedule-kinds.md` is not in G2's surfaces and gets no new panel; fix any sentence
  in it that this change makes false. Check `shll standards readme-extraction` before editing
  `docs/site/`.

### 10. Tests

Go, alongside the code (`fab/project/code-quality.md`):

- `internal/autopilot` (the existing harness in `harness_test.go`): a group reports once when its
  last item is recorded done, in that same pass; no report while an item is pending, held, paused or
  skipped; a second pass does not report again; items added to a reported group and then finished
  report again with a new id; ungrouped items never report; two groups report independently; a
  failing `ReportPlanDone` leaves `plan_done` unwritten and the next pass retries with the same id;
  `--dry-run` and `Status` never report; PR URLs come from the lookup, a failed lookup or a
  head-branch mismatch leaves the item out; the `plan-done` action is in the result;
  `enginefile_test.go` round-trips `plan_done`.
- `internal/cron`, new `events_test.go`: append, the same id twice writes one line, the trim keeps
  the newest 200, absent file, unreadable file, a torn or junk line is skipped, `ParseEventKind`.
- `schema_test.go`: the untimed form validates only with `plan-done` and a valid group; timed
  one-shot plus `wake_on` still rejected; `plan-done` on a repeating schedule rejected; `group` on
  `agent-state-change` rejected; scope or debounce with `plan-done` rejected.
- `once_test.go` / `evaluate_test.go`: a subscription is not due with no event, with another
  group's event, or with an event older than `created_by.at`; due with a matching event; never
  time-due; spent after an event-stamped receipt; an edit's `rescheduled` line does not spend it; a
  muted one waits and fires after unmute; `EventsUnreadable` holds it.
- `tick_test.go`: fire → line carries `event`, `name`, `late` → entry removed; a `when-idle` hold
  logs nothing and the next tick delivers the same event; a successful respawn command leaves it
  pending and the next tick delivers; `skipped-absent` removes; the delivered text is the payload
  plus the fixed line; `prs=none`; the `prs_omitted` token past the cap.
- `derive_test.go`, `deliver_test.go` (`Fire.Text`), `cmd/rk/cron_add_test.go` (each usage error,
  the receipt), `cron_edit_test.go`, `cron_list_test.go`, `api/cron_test.go` (`wakeOn.group`), the
  MCP tests in § 8, and a `cmd/rk` test that `autopilotEnvFn`'s seam writes the events file.

Run through `just` recipes only (`just lint`, `just test-backend`, `just test-frontend`,
`just test-e2e`); never `go test` or Playwright directly. Do not edit source while
`just test-backend` runs.

### Changes to the proposed design

Three departures from the plan's G2 proposal, each grounded in the code.

1. **No cursor. A subscription's pending state derives from the events file and its own receipt.**
   The plan proposed that the tick read new event lines from a cursor in the existing wake-cursor
   sidecar. That sidecar is seed-cache class (`wake.go`: "never authoritative, corrupt/absent
   degrades to a cold start … at worst one missed or duplicate edge"). For a subscription that fires
   once, a missed edge is the silent never-fires case. A cursor also consumes the event when the
   tick reads it, so a fire that is then held by `when-idle` or answered by a respawn has lost its
   event, which is the reason G1 rejected `wake_on` on a one-shot. Deriving instead ("a matching
   event at or after `created_by.at` exists, and no receipt is logged") keeps the event pending
   until delivery is logged, needs no new state file or field, and matches how every other cron fact
   is derived.
2. **The dedupe key is the completion's identity, not a flag, and the event is written before it.**
   The plan proposed a dedupe key "the way escalate-once rows are". A boolean per group would need
   clearing when items are added to a finished group. Storing the newest `done_at` that was reported
   makes re-arming automatic, and the same value gives the event a stable id, which lets the events
   file refuse a duplicate after a crash between the two writes.
3. **The receipt for an untimed one-shot binds to the event.** G1's receipts bind to the timer's
   time, and an untimed subscription has none, so its receipt is a line carrying an event id. "As in
   G1" holds for everything else: the one-fire rule, the `pending` exception, the removal sweep and
   the trim exemption are G1's code, extended by one condition each.

### Settled at intake

The plan's four "Settle at intake" points, and how each was settled.

1. **The exact appended line, and whether it is a fixed format an agent can parse.** *Settled: a
   fixed format.* `[rk event] plan-done server=<server> group=<group> items=<n> prs=<urls|none>`,
   one line, after a blank line, tokens always present and in that order (§ 5). Why: the subscriber
   may be a script or a test as well as an agent, and a fixed prefix lets a reader tell the
   daemon's line from the subscriber's own text. PR URLs are used instead of bare numbers because a
   plan can span repos, where `#1290` alone is ambiguous, and because the engine's own completion
   summary already prints URLs; a URL is also what `gh pr view` takes directly. The line carries no
   prose: the meaning of `plan-done` lives in the flag help, the skill and the spec, where it cannot
   go stale against a merge that happened a minute later.
2. **One event name, or `plan-ready` and `plan-merged`.** *Settled: one event, `plan-done`, in this
   change.* Why: the engine derives exactly one completion fact, "every item is done", and that is
   the same in all three merge modes. It does not derive "every PR is merged": merging is the
   operator run's work, the last item's PR is never a barrier for anything, and reading it would
   mean new `gh` lookups on every pass plus a rule for a PR closed without merging. Two names over
   one fact would be two spellings of the same event. The name stays `plan-done` because it is the
   engine's own word: `rk operator autopilot status` prints `done` for each item, and the plan is
   done when all of them are. The flag help, the MCP description, the skill and the spec all say
   "PRs ready for review, not merged". A `plan-merged` event can be added later through the same
   file when something derives that fact; `EventKind` is the place it goes.
3. **Queue entries with no group.** *Settled: no event.* `--group` is required with
   `--wake-on plan-done`. Why: the recorded decision is that a plan is a group. Ungrouped items come
   from unrelated `queue` calls, so "all ungrouped items on this server are done" names nothing
   anyone asked about, and it would be re-opened by every ad-hoc item. A caller who wants a report
   queues with `--group`, which the chat already does for plans. An implicit group can be added
   later without changing anything built here.
4. **`plan-done` on a repeating entry.** *Settled: only with `--once`.* Why: "a subscription fires
   once by default" is a decision already taken, and a one-shot's state derives fully from the entry,
   its receipt and the events file. A repeating subscription needs a per-entry mark of the last event
   it consumed. Neither existing store can hold it reliably: the delivery log is trimmed, and the
   cursor sidecar is a seed cache that restarts cold. It would also need a way to say "any group".
   An agent that wants the next plan too adds a new subscription when it is woken. Nothing in the
   Conductor design needs the repeating form yet.

Also decided here, beyond the four points: a timed one-shot still takes no `wake_on` ("the plan is
done, or 3 hours passed, whichever is first" is two entries today: one subscription and one `--in`
timer); `edit` cannot create a subscription; MCP exposes only `plan-done` on `wake_on`.

## Affected Memory

- `run-kit/cron`: (modify) the events file (path, line shape, idempotent append, 200-line bound),
  the `plan-done` wake event and `wake_on.group`, the untimed one-shot form and its validation, the
  event-bound receipt and the trim exemption, the due rule (`created_by.at` bound, pending until
  receipt, no cursor), the `event:plan-done` reason, the appended line, `--once` / `--group` on
  `rk cron add`, list output
- `run-kit/operator-autopilot`: (modify) the report stage after execute, `plan_done` in the engine
  file, the event-then-record order, the `ReportPlanDone` seam, the `plan-done` action, which verbs
  report
- `run-kit/mcp`: (modify) the `cron_add` row's `once`, `wake_on` and `group` inputs
- `run-kit/api-and-sockets`: (modify) `wakeOn.group` on the entry read shape, `event` on deliveries
- `run-kit/ui/cron-console-tabs`: (modify) the Cron List sentence for a plan-done subscription

## Impact

- **Backend**: `app/backend/internal/autopilot/` (`step.go`, `enginefile.go`, `autopilot.go`, a new
  file for the report stage, tests), `app/backend/internal/cron/` (new `events.go`, `schema.go`,
  `once.go`, `evaluate.go`, `derive.go`, `log.go`, `tick.go`, `deliver.go`, `dir.go`, tests),
  `app/backend/cmd/rk/` (`operator_autopilot.go`, `cron.go`, `cron_add.go`, `cron_edit.go`,
  `cron_list.go`, `cron_respawn_session.go`, `skill/cron.md`, `skill/operator.md`, tests),
  `app/backend/api/cron.go`, `app/backend/internal/mcp/policy.go`.
- **Frontend**: `app/frontend/src/api/client.ts`, `src/lib/cron-schedule.ts`, their tests, one
  dialog test, and the demo spec.
- **Docs**: `docs/specs/cron.md`, `docs/specs/mcp.md`, `docs/site/skill/cron.md`.
- **Compatibility**: additive. Existing entries, log lines and API clients are unaffected. An engine
  file written by this binary and then by an older one loses `plan_done` (unknown keys are dropped
  on the next write); a later report of the same completion carries the same event id, which the
  events file refuses while the line is still within its 200.
- **New state**: one file per server, `cron/<slug>.events`, and one key in the engine file. No new
  dependency, route, tool, or tmux option.
- **Cost**: one `gh pr view` per item, once per plan completion, in the CLI pass. No model call.
- **PR evidence** (Constitution § PR Evidence). The plan says `No recording: backend event delivery,
  no new UI`, "unless the Cron List renders the new wake event differently, in which case it rides
  G1's recording". It does render differently (§ 8), and the delivery lands in an agent's terminal,
  so a recording is required. Extend `app/frontend/tests/demo/cron-once.demo.ts` (G1's spec, on this
  branch) with a subscription scene, recorded with `just demo cron-once`, desktop and mobile, before
  and after: add the subscription with `rk cron add --once --wake-on plan-done --group <g>` in the
  rig, show its Cron List row (`once, when plan <g> is done`), append one event line to the rig's
  events file under the per-run `XDG_STATE_HOME` (the rig has no real plan to finish, and the spec
  already writes cron files there), then show the payload and the `[rk event]` line arriving in the
  target shell, the row gone, and the Cron Log line. The before pass runs the base ref, where the
  subscription cannot be added; the spec must end there without failing, as it already does for the
  missing Once kind. The PR body states that the event line was written by the spec, not by an
  autopilot pass, and that the pass's side is covered by the Go tests.

## Open Questions

None blocking. Two assumptions are worth a second look in review: row 6 (the event name stays
`plan-done`) and row 13 (the first logged outcome is final even when the target is absent).

## Clarifications

### Session 2026-12-05 (bulk confirm)

Asked at the `/fab-fff` intake gate; the user confirmed the four "Settle at intake" points as written.

| # | Action | Detail |
|---|--------|--------|
| 5 | Confirmed | — |
| 6 | Confirmed | — |
| 7 | Confirmed | — |
| 8 | Confirmed | — |

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Scope is G2 only: no MCP client, no `--host`, no "something needs you" event, no cross-machine delivery | The request says "implement only the G2 section"; the plan gives the rest to G3, G4 and the Conductor plan | S:95 R:85 A:95 D:95 |
| 2 | Certain | A plan is an autopilot queue group; complete means every item of the group is done; done is not merged | The plan's own definition, and the recorded decision "A plan is a group" in `run-kit/operator-autopilot` | S:95 R:70 A:95 D:90 |
| 3 | Certain | The subscription is a cron entry: a one-shot with no time and `wake_on: {event: plan-done, group}`; it fires once and is removed by G1's sweep | The plan's proposed design, confirmed; "a subscription fires once by default" is a decision already taken | S:90 R:70 A:90 D:85 |
| 4 | Certain | The pass writes one line per event to `cron/<slug>.events`; with no subscriber nothing else happens; the file keeps its newest 200 lines | The plan's proposed design, confirmed; the wake marker holds one pending reason and cannot carry events | S:85 R:75 A:85 D:85 |
| 5 | Confident | Settle 1: the appended line is `[rk event] plan-done server= group= items= prs=`, fixed order, PR URLs comma-separated or `none`, `prs_omitted=` past 20 | Clarified — user confirmed. The plan lists the facts; URLs instead of numbers because a plan can span repos and the engine's summary already prints URLs. The exact spelling is a presentation choice | S:95 R:65 A:70 D:55 |
| 6 | Confident | Settle 2: one event, named `plan-done`; no `plan-ready` / `plan-merged` split in this change | Clarified — user confirmed. The engine derives one completion fact in every merge mode and none for "all merged". `plan-done` matches the item state `done`. The plan's Goal line uses this name. A rename is cheap before agents learn it, less so after | S:95 R:55 A:65 D:55 |
| 7 | Certain | Settle 3: items with no group emit no event; `--group` is required with `--wake-on plan-done` | Clarified — user confirmed. The plan defines a plan as a queue group, and "A plan is a group" is the recorded decision; ungrouped items are unrelated calls. Additive to change later | S:95 R:85 A:80 D:65 |
| 8 | Confident | Settle 4: `plan-done` is accepted only on the untimed one-shot (`--once`), not on a repeating entry | Clarified — user confirmed. Fires-once is the decided default; a repeating subscription needs a durable per-entry consumed mark that the trimmed log and the seed-cache cursor cannot hold | S:95 R:80 A:75 D:65 |
| 9 | Confident | No cursor: a subscription is due when a matching event at or after `created_by.at` is in the file and no receipt is logged | A cursor is seed-cache class and consumes the event before delivery is certain, which is why G1 rejected `wake_on` on a one-shot. This departs from the plan's "reads new event lines from a cursor" | S:55 R:70 A:80 D:60 |
| 10 | Confident | Completion is judged on stored `done_at` after the executors ran; the dedupe record is `plan_done[group] = newest done_at`; the event is written before the record and carries a stable id | Durable facts cannot flap; identity-as-key re-arms a reused group with no clearing step; event-first cannot lose a report, and the id makes the retry idempotent | S:55 R:70 A:75 D:60 |
| 11 | Confident | The receipt of an untimed one-shot is an own log line carrying an event id (`LogLine.Event`); the trim exemption covers it | Forced by G1's code: its receipts bind to the timer's time, which an untimed entry does not have, and `0 == 0` would let an edit's `rescheduled` line spend it | S:55 R:75 A:90 D:85 |
| 12 | Confident | PR URLs are looked up by the pass at report time, one `gh pr view` per item; a failed lookup leaves the item out and never delays the event | Only the pass can read them; the same lookup `completionSummary` makes; waiting for every lookup would risk never reporting | S:55 R:80 A:70 D:60 |
| 13 | Confident | The first logged outcome is final for a subscription too, including `skipped-absent`; the default `deliver` is `when-idle` and `if_absent` is `skip` | The plan says "as in G1"; one rule for every one-shot. The skill tells the caller to add `--if-absent notify` or `respawn` when the target may be gone | S:70 R:70 A:65 D:55 |
| 14 | Confident | A timed one-shot still takes no `wake_on`; "event or deadline, whichever first" is two entries | Keeps G1's rule and its message; the combined form is additive later | S:50 R:85 A:70 D:60 |
| 15 | Confident | `rk cron edit` cannot create a subscription and has no `--once` or `--group`; other fields of a subscription stay editable | Receipts rely on a subscription being born as one, with an id that had no log lines; the plan's surfaces list only `rk cron add` flags | S:55 R:85 A:75 D:65 |
| 16 | Confident | MCP `cron_add` gains `once`, `wake_on` (enum `plan-done` only) and `group`; the HTTP create route gains nothing | The plan lists the MCP row as a surface; `agent-state-change` is not exposed over MCP today and exposing it is a separate decision | S:65 R:85 A:75 D:65 |
| 17 | Certain | The Cron List sentence changes (`once, when plan <g> is done`), so the PR carries a recording that extends G1's `cron-once` demo | Without the change the row reads "once at an unknown time"; the plan names this exact case and says it rides G1's recording, and Constitution § PR Evidence requires one | S:75 R:85 A:85 D:75 |
| 18 | Confident | The pass adds a `plan-done` action to its result; a failed report is part of the pass error and is retried on the next pass | Makes the report visible in `autopilot step` output and the run record without a new escalation path | S:45 R:90 A:70 D:60 |

18 assumptions (6 certain, 12 confident, 0 tentative, 0 unresolved).
