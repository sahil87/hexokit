# Intake: Restart a cron target that has sat idle (`--fresh-after`)

**Change**: 261207-s4j5-cron-fresh-after-idle-restart
**Created**: 2026-12-07

## Origin

> Execute step M5 (restart a target that has sat idle) of the plan at
> fab/plans/sahil/26-12-06-conductor-one-machine.md in your own worktree (repo-relative; on main
> since b3b8def3). Read the whole plan first: 'Decisions already taken' binds you and is not reopened
> at intake. The step's 'Proposed design' is a proposal: at intake, confirm or change it, and record
> in the intake how each 'Settle at intake' point was settled and why. The design record
> fab/plans/sahil/26-12-05-conductor.md is context only. Then implement only the M5 section. It
> builds on M1 (PR #1317), which is merged and already on main.

One-shot `/fab-new` invocation. No prior discussion in the session. The plan's M5 section reads:

> **Proposed design.**
> - A delivery option on a cron entry, for example `--fresh-after <duration>`. At fire time, if the
>   resolved target has been idle longer than that, the tick retires it, runs the entry's respawn
>   argv, and delivers to the new agent once it is ready.
> - Never while the target is busy or waiting.
> - The idle time comes from the agent-state epoch the tick already reads.
>
> This is the idle half of the reset rule. The agent's part is in M6: write its note before it goes idle.
>
> **Settle at intake.** The default duration, chosen from the prompt-cache lifetime of the harness in
> use, and whether it is a setting. What "retire" does when the window has other panes.
>
> **Evidence.** CLI transcripts.

Binding decisions from the plan's "Decisions already taken" table that this step implements:
**Reset** — "Restart from notes once it has sat idle past a threshold. A 100k-token backstop follows
when a context-usage reading exists; it is not in this plan." **What wakes it** — events and
messages, never a polling loop. **Memory** — notes (`rk context`); the conversation can be
discarded. M6 (later) will subscribe with
`rk cron add "<text>" -L <ws> --once --wake-on plan-done --group <g> --role conductor --target-server <home> --if-absent respawn …, with M5's option`.

## Why

The Conductor (M3, `rk conductor`) is a long-lived agent woken only by cron deliveries: a
plan-done subscription or a timer (both one-shots). Between wakes it can sit idle for hours. When a
delivery then lands in that old conversation, the harness resumes a large context whose prompt
cache has long expired, so the whole conversation is re-read at full price, and the context keeps
growing across wakes until it degrades. The plan's reset rule says the Conductor's memory lives in
its note and in re-derived live state, so its conversation is disposable: past an idle threshold it
is cheaper and cleaner to throw the conversation away and start a fresh agent that reads its note.

Today cron can only bring an agent back when the target is **absent** (`if_absent: respawn` with a
caller-supplied argv). A present-but-stale target always gets the payload typed into the old
conversation. Without this step the Conductor either grows without bound or needs a human to kill
it, which contradicts "no human relay".

Doing it inside the cron tick (rather than in the Conductor's own skill, or in a separate reaper) is
right because the tick is the one place that knows a delivery is about to happen, already reads the
target's agent state and idle epoch, already owns the respawn argv and its exec seam, and already
has a durable receipt mechanism (the pending one-shot line) that carries the payload to the revived
agent. A periodic reaper would be a polling loop and would restart agents nobody is about to talk
to.

## What Changes

### Settled at intake (record of the "Settle at intake" points and the scope decisions)

1. **Flag name — confirmed `--fresh-after <duration>`**; schema key `fresh_after` (Go duration
   string, like every other duration in the entry file); API key `freshAfter`.
2. **Default duration and whether it is a setting — no implicit default and no setting; the entry
   names its threshold explicitly. The documented recommended value is `1h`.** Reasoning: the
   threshold exists to match the target harness's prompt-cache lifetime, and only the entry's
   creator knows which harness it is targeting (the Conductor's launcher resolves through the agent
   presets). Claude Code — the default agent — runs with a 1-hour prompt-cache TTL on subscription
   plans (dropping to 5 minutes only in usage overage); after the cache lapses, resuming costs a full
   uncached re-read, which is exactly when a fresh start from the note becomes cheaper. A cron-wide
   default or a settings-registry key would apply one harness's number to entries whose harness cron
   cannot know, and would add a settings surface for a single consumer (Constitution IV/VII). So:
   the flag requires a value; its help text, the cron skill and the spec name `1h` as the value that
   matches Claude Code's cache lifetime; M6's skill text will write `--fresh-after 1h`. A named
   constant `cron.FreshAfterRecommended = time.Hour` is NOT added (nothing in code would consume it).
3. **What "retire" does when the window has other panes — it does not retire.** Retire means
   killing the target's **window**, and it happens only when the resolved agent pane is the window's
   only pane. With other panes present the tick declines the restart and delivers to the existing
   agent as a normal delivery (with a debug diagnostic `fresh-declined`, detail
   `window @N has other panes`). Reasoning: (a) the other panes are someone's work (a shell the user
   split in), and killing them is the destructive class the operator/Conductor confirmation tiers
   reserve for the user; (b) killing only the agent pane would leave a role-marked window behind, and
   the find-or-create launchers (`rk conductor` finds by `@rk_win_role conductor`;
   `rk operator` is a per-server singleton) would then report the old window as "already present"
   and the next delivery would resolve to a shell pane. Declining is safe because a fresh restart is
   a cost optimisation, never a correctness requirement: the payload still arrives.
4. **Scope narrowed from "a delivery option on a cron entry" to one-shot entries with a role target
   and a respawn argv.** `fresh_after` is valid only when ALL hold:
   - `schedule.kind: once` (timed `--in`/`--at`, or a `--once --wake-on plan-done` subscription);
   - `target.kind: role` (with or without `target.server`);
   - `if_absent: respawn` with a non-empty `respawn` argv.

   Reasoning: after a restart the tick logs a `respawned` line and delivers nothing that tick (the
   respawn argv's own kickoff has just made the new agent busy, and the tick budget — 60 s
   `tickTimeout` — is already spent on the respawn). A one-shot carries the owed payload across that
   gap through the existing **pending receipt** (`LogLine.Pending`, `once.go`); a repeating schedule
   has no such carrier — every own log line advances its anchor, so the period's payload would be
   dropped, and with `fresh_after ≈ interval` every other fire would be lost. Session targets break
   identity (the fresh agent has a new session ref, so the entry would never resolve again and the
   absent path would respawn again); pane targets never re-resolve after a kill. Role targets keep
   identity because the launcher re-marks the new window with the same role. The Conductor's
   wake-ups (plan-done subscriptions and timers) are all one-shots with `--role conductor`, so the
   narrowing covers every planned use. Extending to repeating entries would need an anchor rule and
   is left for when a consumer needs it.
5. **The fresh restart reuses the respawn argv**, not a separate argv: the plan says "runs the entry's
   respawn argv", and the argv is already the creator's knowledge of how to bring the target back.
6. **MCP gains no input.** The MCP `cron_add` row deliberately exposes `if_absent` only as
   `skip|notify` and no respawn argv (an MCP caller may not name a command to execute); a
   `fresh_after` that requires a respawn argv is therefore unreachable there. The MCP description is
   unchanged.

### Schema (`app/backend/internal/cron/schema.go`)

```go
// Entry gains, after Respawn:
// FreshAfter restarts the target before delivery once it has been idle at
// least this long: the tick retires the target window, runs the respawn
// argv, and the payload reaches the new agent on a later tick. Valid only on
// a one-shot with a role target and if_absent: respawn with an argv.
FreshAfter Duration `yaml:"fresh_after,omitempty"`
```

A zero `Duration` is omitted under `omitempty` (yaml.v3 omits a struct whose public fields are all
zero — the existing `schedule.interval/min/max` keys rely on this), so existing files round-trip
byte-identically and entries without the key never gain `fresh_after: 0s`. A round-trip test pins it.

`validateDelivery` gains, after the respawn-argv checks:

| Condition | Error text |
|---|---|
| `FreshAfter < 0` | `fresh_after must be positive` |
| `FreshAfter > 0 && Schedule.Kind != once` | `fresh_after only applies to a one-shot (kind once), got kind %q` |
| `FreshAfter > 0 && Target.Kind != role` | `fresh_after only applies to a role target, got %q` |
| `FreshAfter > 0 && (IfAbsent != respawn \|\| len(Respawn) == 0)` | `fresh_after needs if_absent respawn with a respawn command` |

Loop entries (`run: operator-loop`) reject `fresh_after` in `validateLoop`
(`run %q entry must not carry fresh_after`). Tolerant load skips an entry that fails, as for every
other per-entry error; strict mutation reads (Add/Edit) surface the error.

### Facts (`app/backend/internal/cron/facts.go`, `evaluate.go`)

`TargetFacts` gains the resolved window id and its pane count, filled for role targets in
`resolveTargetPane`/`resolveTargetFacts` from the already-enumerated `tmux.WindowInfo`
(`w.WindowID`, `len(w.Panes)`). No new tmux calls at gather time.

```go
// TargetFacts gains:
WindowID    string // the resolved window (role targets)
WindowPanes int    // panes in that window when facts were gathered
```

### Evaluation (`evaluate.go`)

A due, **resolved** fire for an entry with `FreshAfter > 0` is classified as **stale** — routed to a
new `EvalResult.Stale []Fire` instead of `Fires` — when all hold:

- `facts.AgentState == tmux.AgentStateIdle` (never `active`, `waiting` or unknown — "never while the
  target is busy or waiting"; unknown means no hook evidence, so no restart);
- `facts.StateEpoch > 0` and `in.Now.Sub(time.Unix(facts.StateEpoch, 0)) >= FreshAfter`;
- the entry has **no pending receipt** on the log for this fire (`onceReceipt(e, l) && l.Pending`):
  a one-shot is respawned at most once per fire, whichever path (absent respawn or fresh restart)
  did it. This bounds any retire/respawn loop (e.g. a launcher that re-finds an old window) to one
  attempt.

`Fire` gains `IdleFor time.Duration` (now − epoch) for the outcome text. Evaluate stays pure.

### Tick (`tick.go`)

New handling for `eval.Stale`, in the resolved-fire pass (after the rate-cap check, keyed on the pane
like every resolved fire; before the Deliverer):

1. **Re-check** the target right before acting, through the seam: `seam.PaneFacts(ctx, pane,
   targetServer)`. Proceed only if the state is still `idle` and the epoch equals the gathered
   `facts.StateEpoch` (a turn in between — e.g. the user typed to it — moves the epoch).
2. **Window check**: `facts.WindowPanes == 1`. Otherwise decline.
3. **Retire**: kill the window through a new seam method
   `TmuxSeam.KillWindow(ctx, windowID, server string) error`, delegating to `internal/tmux`
   (add a context-bound `KillWindowCtx(ctx, windowID, server)` beside the existing `KillWindow`, the
   `KillPaneCtx` precedent; `KillWindow` may delegate to it). Killing on a protected server
   (`rk-daemon`) is the daemon's own action and needs no `--force` (that guard is the `rk mux kill`
   CLI's).
4. **Respawn**: run `RespawnArgv(fire)` through `Deps.RunRespawn` exactly as the absent path does
   (`DefaultRespawnTimeout`, `os.UserHomeDir()` as cwd, `{server}` = target server). Factor the
   existing absent-path exec block into a shared helper (`runEntryRespawn(ctx, fire, runRespawn)
   (out []byte, err error)`) — no copy.
5. **Log one line** via `appendFireLine` (so it is stamped as the one-shot's receipt, with
   `TargetServer` for a foreign target), `Target` = the OLD pane id, `Reason` = the fire reason:
   - success → `Outcome: "respawned (fresh: idle <d>)"`, or
     `"respawned (fresh: idle <d>; kickoff undelivered: <reason>)"` when the output carries the
     launcher's `kickoff: undelivered reason=<r>` line (extend `respawnSuccessOutcome` to take the
     note, keeping the `respawned` prefix that `resolvedOutcome` and `countsTowardRate` classify on).
     `<d>` is `IdleFor` truncated to the second (`2h5m0s`). `Pending: true`.
   - respawn failure after a successful retire → `Outcome: "respawn-failed: <detail>"`
     (`respawnDetail`), **also `Pending: true`**: the old agent is gone by cron's own action and the
     payload is still owed, so the next tick sees the target absent and the entry's normal
     `if_absent: respawn` path takes over (one retry; a second `respawn-failed` there is not pending
     and spends the one-shot, as today).
   - Mark `respawnedThisTick[entry]` on success (orphan GC exemption — role targets are GC-exempt
     anyway, but keep the invariant uniform).
6. **Decline → normal delivery in the same tick.** Any of: re-check read error, state no longer idle,
   epoch moved, other panes, kill-window error. The fire goes to the Deliverer unchanged (its
   `deliver` policy applies, `when-idle` by default for one-shots), and the tick records a debug
   diagnostic `fresh-declined` with the reason. No extra log line beyond the delivery's own.

**Next tick after a successful fresh restart**: the one-shot is still due (its only receipt is
pending), the role resolves to the new window, the at-most-once guard prevents another restart, and
the Deliverer delivers under the entry's policy — `when-idle` holds while the new agent works through
its kickoff (`rk skill conductor`, then `rk context load conductor`) and delivers once it is idle
("delivers to the new agent once it is ready"). A one-shot's hold never expires (`DueAt = now`).

### CLI (`app/backend/cmd/rk/cron_add.go`, `cron_edit.go`, `cron_list.go`, `cron.go`)

- `rk cron add … --fresh-after <dur>`: positive Go duration. Usage errors (exit 2, before any write),
  via a shared `cron.ValidateFreshIntent(e Entry) error` used by add, edit and the API (beside
  `ValidateRespawnIntent` in `store.go`), producing the same messages as the schema table above.
  Flag help: `Restart the target first when it has been idle at least this long (one-shot, role
  target, --if-absent respawn); 1h matches Claude Code's prompt-cache lifetime`.
  Example to add to the `add` help:

  ```
  rk cron add "The auth plan finished." --once --wake-on plan-done --group auth \
    --role conductor --target-server rk-daemon \
    --if-absent respawn --respawn rk --respawn conductor --fresh-after 1h -L work
  ```
- `rk cron edit <id> --fresh-after <dur>` replaces it; `--fresh-after 0` clears it. A non-respawn
  `--if-absent` already clears the respawn argv; it also clears `fresh_after` (same rule: the field
  is meaningless without a respawn). An edit whose merged result fails the rule (e.g. turning the
  schedule into `--every`) is a usage error naming `--fresh-after 0` as the way to clear it.
  `--fresh-after` joins the "nothing to edit" flag list. A `fresh_after`-only edit appends no
  `rescheduled` line (it is neither schedule nor deliver).
- `rk cron list`: the FLAGS column renders `fresh(1h)` (via the existing `cronDurationShort`) when
  set. `--json` records gain `fresh_after`: the duration string (`"1h0m0s"`, the same
  `time.Duration.String()` encoding as `schedule`), `""` when unset — always present, never omitted
  (the `if_absent` convention; the fab-kit read contract is additive-safe).
- The add receipt keeps its four fields (`id, name, schedule, target`) unchanged.
- The `cron` parent Long's policy paragraph (where `--if-absent` is described) gains one sentence
  on `--fresh-after`.

### HTTP API (`app/backend/api/cron.go`)

- `GET /api/cron` entry projection gains `freshAfter` (duration string, `omitempty`).
- `POST /api/cron/create` body gains `freshAfter` (duration string; parse error or rule violation →
  400 with the validator's message).
- `POST /api/cron/edit` body gains `freshAfter *string` (present `""`/`"0s"` clears). When the merged
  `ifAbsent` is non-respawn, the merge clears `freshAfter` along with `respawn` (the existing
  respawn-clearing branch).
- No frontend change: the Cron console does not render or edit respawn argv today, and
  `freshAfter` is additive on the projection. `app/frontend/src/api/client.ts` MAY gain the optional
  field for type parity; no UI.

### MCP

No change (settled point 6).

### Docs shipped with the change

- `docs/site/skill/cron.md` (synced to the embedded `app/backend/cmd/rk/skill/cron.md` — check the
  repo's sync mechanism, M1 edited both): a short "Restart a stale target" paragraph with the example
  above and the rule.
- `docs/specs/cron.md`: the entry schema (`fresh_after`), the delivery section (the stale
  classification, retire rules, outcomes, pending receipt), the CLI table.

### Tests

- `schema_test.go`: the validation table (each failing combination; a valid one; loop rejects;
  round-trip omits the key when unset).
- `evaluate_test.go`: stale classification truth table — idle past threshold → `Stale`; idle under
  threshold → `Fires`; active/waiting/unknown → `Fires`; epoch 0 → `Fires`; prior pending receipt →
  `Fires`; unresolved → `Absent` (fresh never applies); entry without `fresh_after` unaffected.
- `tick_test.go` with the fake seam/RunRespawn: success path (kill-window called with the window and
  target server, argv run with `{server}` substituted, one `respawned (fresh: idle …)` line with
  `Pending`, entry not removed); next tick with the new window resolves and delivers through the
  Deliverer, and the entry is removed; decline paths (state moved, epoch moved, other panes, kill
  error) each deliver normally the same tick with no respawn; respawn failure after retire → pending
  `respawn-failed` line, next tick absent path runs; foreign target server (M1) — kill and respawn
  use the target server, the log line carries `target_server`; kickoff-undelivered note.
- `cron_add_test.go` / `cron_edit_test.go` / `cron_list_test.go`: flag parsing, usage errors, clear
  with `0`, `--if-absent notify` clears, list FLAGS and `--json` `fresh_after`.
- `api/cron_test.go`: create/edit/projection.
- `internal/tmux`: `KillWindowCtx` argv test if the package has the pattern.

### Evidence

CLI transcripts via `just demo cron-fresh-after` (and `--before`) with a command list at
`app/backend/tests/demo/cron-fresh-after.demo`, modelled on `cron-target-server.demo`:

```
# A target window marked conductor whose agent went idle two hours ago.
tmux -f /dev/null -L "$DEMO_TMUX_SERVER" new-session -d -s work 'exec cat'
tmux -f /dev/null -L "${E2E_TMUX_FAMILY}1" new-session -d -s home -n conductor 'exec cat'
tmux -L "${E2E_TMUX_FAMILY}1" set-option -w -t '=home:conductor' @rk_win_role conductor
tmux -L "${E2E_TMUX_FAMILY}1" set-option -p -t '=home:conductor' @rk_pane_agent_state "idle:$(( $(date +%s) - 7200 ))"
# The respawn argv opens a new conductor window (stand-in for rk conductor).
rk cron add "The plan finished." --in 1s --role conductor --target-server "${E2E_TMUX_FAMILY}1" \
  --if-absent respawn --respawn tmux --respawn -L --respawn '{server}' --respawn new-window … \
  --fresh-after 1h -L "$DEMO_TMUX_SERVER"
rk cron list -L "$DEMO_TMUX_SERVER"; rk cron list -L "$DEMO_TMUX_SERVER" --json
sleep 2; rk cron tick
cat "$XDG_STATE_HOME/hexokit/cron/$DEMO_TMUX_SERVER.log"      # respawned (fresh: idle 2h…) pending
tmux -L "${E2E_TMUX_FAMILY}1" list-windows -F '#{window_id} #{window_name} #{@rk_win_role}'
# Rejections: repeating schedule, pane target, no respawn.
```

The exact respawn stand-in (it must re-mark the new window with `@rk_win_role conductor`, e.g. via a
small `sh -c`-free argv chain or `rk tab new … --role`-equivalent available in the rig) is the
plan's to pin; the apply agent verifies the reconcile accepts the stand-in's agent-state value
(`agentStateStale(pid, command)` — a two-segment legacy value is checked against the pane's
foreground command). The Before transcript shows `unknown flag: --fresh-after`. No Playwright:
nothing in the web UI changes (the API field is additive and unrendered).

## Affected Memory

- `run-kit/cron`: (modify) Entry Schema (`fresh_after` and its rule), CLI (`--fresh-after` on add/edit,
  list FLAGS and `--json` `fresh_after`), Tick Orchestration (stale fires: re-check, retire, respawn,
  decline-to-deliver, outcomes, pending receipt, at-most-once), Caller-Supplied Respawn (shared exec
  helper, the fresh path), HTTP API (`freshAfter`), Requirements (new requirement + scenarios).
- `run-kit/api-and-sockets`: (modify) the cron create/edit bodies and projection gain `freshAfter`
  — only if that file enumerates the cron body fields (check during hydrate).

## Impact

- `app/backend/internal/cron/`: `schema.go`, `facts.go`, `evaluate.go`, `tick.go`, `respawn.go`,
  `store.go` (validator), plus tests. `TmuxSeam` gains `KillWindow` — every fake seam in the package's
  tests must implement it.
- `app/backend/internal/tmux/tmux.go`: `KillWindowCtx`.
- `app/backend/cmd/rk/`: `cron.go`, `cron_add.go`, `cron_edit.go`, `cron_list.go`, tests; the
  embedded skill copy `cmd/rk/skill/cron.md`.
- `app/backend/api/cron.go` + test.
- Docs: `docs/site/skill/cron.md`, `docs/specs/cron.md`; demo command list.
- No frontend behavior, no MCP, no settings key, no new route. Constitution I holds (argv exec
  through the existing seam), II holds (the restart decision derives from tmux options + the log;
  nothing new is stored but the intent field), VI holds (the tick acts on tmux only through
  `internal/tmux`).
- Risk: killing a window is destructive. It is bounded to: an entry the creator explicitly opted in
  with `fresh_after` + a respawn argv, a role-resolved window whose only pane is the idle agent,
  re-checked idle with an unchanged epoch immediately before the kill, at most once per one-shot fire.

## Open Questions

- None blocking. The recommended `1h` assumes the Conductor runs Claude Code on a subscription
  plan; a user on API-key billing (5-minute cache) may prefer a shorter value, which the per-entry
  flag already allows.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Plan "Decisions already taken" bind (reset from notes after idle threshold; event-woken; one Conductor on rk-daemon); not reopened | User instruction and plan text | S:95 R:85 A:95 D:95 |
| 2 | Certain | Flag `--fresh-after <duration>`, schema `fresh_after`, API `freshAfter` | Plan's proposed name; repo conventions for duration keys (snake_case file, camelCase API) | S:85 R:85 A:90 D:90 |
| 3 | Confident | No implicit default and no settings key; entry states its threshold; `1h` documented as the value matching Claude Code's prompt-cache lifetime | Only the creator knows the target harness; settings surface for one consumer conflicts with Constitution IV/VII; Claude Code's cache TTL is 1h on subscription | S:70 R:85 A:70 D:60 |
| 4 | Confident | Retire = kill the target window, only when the agent pane is its only pane; otherwise decline and deliver to the existing agent | Other panes are user work (destructive); pane-only kill leaves a role-marked window that find-or-create launchers re-find | S:65 R:80 A:80 D:65 |
| 5 | Confident | Scope narrowed to one-shots with a role target and `if_absent respawn` + argv | Only one-shots carry an owed payload across the restart (pending receipt); session/pane targets lose identity; every planned Conductor use is a role-targeted one-shot | S:65 R:75 A:80 D:60 |
| 6 | Certain | Restart reuses the entry's respawn argv | Plan says "runs the entry's respawn argv"; argv is the creator's knowledge | S:90 R:85 A:85 D:85 |
| 7 | Confident | Delivery after restart happens on a later tick under the entry's deliver policy (when-idle holds through the kickoff) | The respawn consumes the tick budget and leaves the new agent busy with its kickoff; the pending receipt already models "payload still owed" | S:70 R:80 A:80 D:70 |
| 8 | Certain | Idle only (`idle` state, epoch > 0, now − epoch ≥ threshold); re-checked with an unchanged epoch right before the kill; never active/waiting/unknown | Plan: "never while busy or waiting"; epoch is the reconciled `@rk_pane_agent_state` segment the tick already reads | S:85 R:80 A:85 D:80 |
| 9 | Confident | At most one respawn per one-shot fire (a prior pending receipt suppresses the fresh check) | Bounds any retire/respawn loop to one attempt without new state | S:60 R:85 A:80 D:70 |
| 10 | Confident | Any decline (moved state/epoch, other panes, kill error) falls back to a normal same-tick delivery with a debug `fresh-declined` diagnostic | Restart is a cost optimisation; the payload must still arrive | S:65 R:85 A:80 D:70 |
| 11 | Confident | Respawn failure after a successful retire logs a pending `respawn-failed`, so the absent path retries once next tick | Cron removed the old agent itself; spending the one-shot would silently drop the payload | S:55 R:80 A:75 D:60 |
| 12 | Confident | Success outcome `respawned (fresh: idle <d>)` (+ `; kickoff undelivered: <r>`), keeping the `respawned` prefix | Orphan/rate classification keys on the prefix; distinguishes fresh restarts from absent respawns in the log | S:60 R:90 A:80 D:65 |
| 13 | Certain | No MCP input | MCP `cron_add` exposes no respawn argv by policy, and the option requires one | S:70 R:85 A:85 D:80 |
| 14 | Confident | API create/edit/projection gain `freshAfter`; no frontend UI | Parity with the mutation surface (M1 precedent); Cron console does not render respawn argv | S:60 R:85 A:75 D:65 |
| 15 | Confident | CLI edit: `--fresh-after 0` clears; non-respawn `--if-absent` clears it too; list FLAGS `fresh(1h)` and `--json` `fresh_after` always present | Mirrors the respawn-argv clearing rule and the list's fixed-key convention | S:60 R:85 A:80 D:65 |
| 16 | Certain | Evidence: `just demo cron-fresh-after` CLI transcripts, no Playwright | Constitution PR Evidence: CLI output changes need Before/After transcripts; no UI surface changes | S:85 R:85 A:85 D:80 |

16 assumptions (6 certain, 10 confident, 0 tentative, 0 unresolved).
