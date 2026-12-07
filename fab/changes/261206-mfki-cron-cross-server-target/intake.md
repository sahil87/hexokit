# Intake: A cron entry can deliver to another tmux server

**Change**: 261206-mfki-cron-cross-server-target
**Created**: 2026-12-06

## Origin

> Execute step M1 (a cron entry can deliver to another tmux server) of the plan at
> fab/plans/sahil/26-12-06-conductor-one-machine.md in your own worktree (repo-relative; on main
> since b3b8def3). Read the whole plan first: 'Decisions already taken' binds you and is not
> reopened at intake. The step's 'Proposed design' is a proposal: at intake, confirm or change it,
> and record in the intake how each 'Settle at intake' point was settled and why. The design record
> fab/plans/sahil/26-12-05-conductor.md is context only. Then implement only the M1 section.

One-shot invocation of `/fab-new` with no prior discussion in the session. The plan
(`fab/plans/sahil/26-12-06-conductor-one-machine.md`, § M1) is the source. Its table "Decisions
already taken" binds this change and is not reopened. The design record
(`fab/plans/sahil/26-12-05-conductor.md`) was read as context only.

The plan's M1 section, verbatim:

> **Proposed design.**
>
> - `Target` gains an optional server. `rk cron add … --target-server <name>` names the tmux server
>   the target is resolved and delivered on. The entry still lives on the server whose events and
>   clock it uses.
> - Same machine only. Target facts are gathered on the target server; delivery goes through the same
>   injection engine with that server.
> - `--if-absent` applies to the target server: `skip`, `notify`, or `respawn` with the entry's argv.
> - The log line records the target server. The MCP `cron_add` row gains the input.
>
> **Settle at intake.** The flag name. Whether `{server}` in a respawn argv means the entry's server or
> the target's, and whether a second placeholder is needed. What orphan cleanup does with an entry
> whose target server is gone.
>
> **Evidence.** CLI transcripts before and after (`just demo <name> --before`, command list under
> `app/backend/tests/demo/`).

### How the proposed design was settled

The proposed design is **confirmed**, with the additions listed under § What Changes. The three
"Settle at intake" points:

| Point | Settled as | Why |
|---|---|---|
| The flag name | **`--target-server <name>`**, no short form. On disk `target.server`, over HTTP `target.server`, over MCP `target_server`. | It qualifies the target, and the existing target flags (`--role`, `--session`, `--pane`) say what the target is while `-L/--server` already means "the entry's server". The plan's M6 already writes it this way. A short flag would spend a letter on a rarely typed option. |
| What `{server}` means in a respawn argv | **The server the target lives on**: the entry's own server when the entry has no target server, the target server when it has one. | A respawn argv is "the command that brings the target back", so the server it needs is the one the target is missing from. Every existing entry has no target server, so nothing changes for them. The alternative (always the entry's server) makes the copied idiom `rk operator -L {server}` revive an agent on the wrong server and report success, after which the target is still absent and the respawn repeats every due period. |
| Whether a second placeholder is needed | **No.** | The entry's server is the only other candidate, and nothing in M3–M6 has a respawn argv that needs it. The revived agent learns which workspace woke it from the payload's `[rk event] … server=<entry server>` line, which it receives on the next tick. A placeholder can be added later without breaking stored entries. |
| What orphan cleanup does when the target server is gone | **Nothing special.** A target on a server that is not live is unresolved, like any other unresolved target. Role targets never orphan. Unpinned session and pane targets accrue the same streak and expire after the same 7-day TTL. | One rule is easier to reason about than two. The Conductor's subscriptions are role targets, so they are never expired by this. For session and pane targets a dead server means the pane cannot exist, which is what "orphaned" already means, and `rk cron pin` remains the way to keep one. |

## Why

A Conductor is one agent per machine that lives on its own tmux server (the `rk-daemon` server,
subject to M2). It starts a workspace and an operator for each plan and must be told when the plan
finishes. The event that says so, `plan-done`, is raised on the workspace's tmux server, and a cron
entry can only deliver to an agent on the server it is stored on: `cron.GatherFacts` resolves every
target on the entry's server, and the deliverer types into a pane on that same server. So the
report cannot reach the Conductor.

Without this change the Conductor would have to poll each workspace, which the binding decision
"What wakes it: events and messages, never a polling loop" rules out, or a person would have to
relay the report, which defeats the goal ("with no polling and no human relay").

The fix keeps the entry where its inputs are and lets only the target be elsewhere. The entry stays
on the server whose event file, delivery log, wake cursor and clock it uses. That keeps every
existing derivation (one-shot receipts, schedule anchors, the event cursor) untouched. Moving the
entry to the target's server was the alternative; it would need the tick to read another server's
event file and would split a workspace's subscriptions across two files.

## What Changes

Everything is in `app/backend/` unless stated. "Entry server" is the tmux server the entry file
belongs to (`-L`). "Target server" is where the target is resolved and delivered. An entry with no
target server behaves exactly as it does today, byte for byte, including its entry-file YAML and
its log lines.

### 1. Schema: `Target.Server`

`internal/cron/schema.go`:

```go
type Target struct {
	Kind    string `yaml:"kind"`
	Role    string `yaml:"role,omitempty"`
	Session string `yaml:"session,omitempty"`
	Pane    string `yaml:"pane,omitempty"`
	// Server names the tmux server the target is resolved and delivered on.
	// Empty means the entry's own server.
	Server  string `yaml:"server,omitempty"`
}
```

On disk:

```yaml
- id: p3x8
  name: auth plan finished
  schedule: { kind: once }
  wake_on: { event: plan-done, group: auth }
  target: { kind: role, role: conductor, server: rk-daemon }
  payload: "The auth plan finished. Read your note and decide what is next."
  deliver: when-idle
  if_absent: respawn
  respawn: ["rk", "conductor"]
```

Rules:

- All three target kinds (`role`, `session`, `pane`) accept a server. The plan says "`Target` gains
  an optional server", and nothing in the resolution of a session or a pane depends on which server
  it is done on.
- `validate()` rejects a non-empty `Target.Server` that fails `cron.ValidSlug` (the socket-name
  alphabet `^[A-Za-z0-9_-]+$` that `-L` already has to pass). The loop entry's "must not carry a
  target" check already covers the new field, because it compares against the zero `Target`.
- `cron.Add(dir, slug, e)` normalizes `e.Target.Server == slug` to `""`. A non-empty stored value
  therefore always names a different server, and `Add` is the one place this lives, so the CLI and
  the HTTP API agree.
- A hand-edited entry whose `server` equals its own file's slug is treated as local at run time.
  Put the test in one helper (for example `func (t Target) ServerOr(entryServer string) string` and
  a "foreign" predicate built on it) and use it everywhere a server is chosen.
- `Target` stays a comparable struct. The removal guards in `tick.go` that compare
  `stored.Target == e.Target` keep working.
- The target stays immutable on edit, server included. `cron.Update` already restores `Target` from
  the stored entry.

`Fire` keeps `Server` as the entry server. Add a method (for example `func (f Fire) TargetServer()
string`) that returns the server to resolve, respawn and deliver on. A method, not a field, so the
many tests that build a `Fire` literal keep meaning "local".

### 2. Fact gathering on the target server

`internal/cron/facts.go`. `GatherFacts` today enumerates the entry server once and resolves every
entry against that enumeration. It gains knowledge of the live-server set and does this for an
entry whose target server is foreign:

- **Target server not in the live set**: the target is unresolved with the detail
  `target server <name> is not live`, and **no tmux command is issued against that server**. This
  extends the existing guard (spec § Delivery, "Live-server filter first": a tmux command against a
  dead socket resurrects it as a fresh server).
- **Target server live**: enumerate it through the same `TmuxSeam` calls and resolve the role, the
  session or the pane there with the same rules as today. `PaneFacts` and `PaneExists` are called
  with the target server.
- Enumerate each foreign server at most once per `GatherFacts` call, however many entries name it.
  A cache shared across the whole tick is not needed: the cost is one extra enumeration per entry
  server per 30-second tick.
- `ServerFacts.States` and `RunPanes` stay the entry server's. They feed the wake fingerprint and
  the loop entry, which are about the entry server.

The exact signature is the plan's to choose. The tick has the live set as a map and can pass a
predicate. `GatherFactsLive` (used by `GET /api/cron`) has no live set today: it should fetch one
with `tmux.ListServers` only when some entry has a foreign target server, and treat a failed fetch
as "not live" for those entries. Without this the API would show every cross-server entry as
orphaned, and with a naive fix it would resurrect dead servers.

### 3. Evaluation

`internal/cron/evaluate.go`:

- `wake_on: agent-state-change` excludes the entry's own target pane from the fingerprint so that
  its own delivery does not read as the next edge. For a foreign target there is nothing to
  exclude: the fingerprint is of the entry server's panes and the target is not among them. Pass no
  exclusion in that case. Passing the pane id would drop an unrelated local pane that happens to
  share the `%N` id, because pane ids are per server.
- A `backoff` schedule is keyed on the target pane's idle epoch, which now comes from the target
  server through `TargetFacts.StateEpoch`. No change in the math.
- Everything keyed on the entry id (one-shot receipts, the event cursor, `every` anchors) is
  untouched.

### 4. Delivery

`internal/cron/deliver.go`:

- `EngineDeliverer.Deliver` reads the agent state and sends on `fire.TargetServer()` instead of
  `fire.Server`. Same engine, same `inject.SendOpts{Submit: true, Unattended: true}`, same
  `when-idle` and `skip-if-busy` gates. The paste, probe and submit mechanics do not change.
- `Fire.Text()` keeps writing the **entry** server in the event line:
  `[rk event] plan-done server=<entry server> group=<group> items=<n> prs=<urls|none>`. That field
  tells the receiver where the plan ran, which is the whole point for a Conductor.

### 5. Absent targets (`if_absent`)

`internal/cron/tick.go`. A due fire is absent when the target server is not live, or is live and
the target does not resolve on it. The three dispositions then apply as they do today:

- **`skip`**: `skipped-absent`.
- **`notify`**: the push body names the target server when it is foreign, for example
  `target absent on rk-daemon (entry on work)`. The deep link stays the entry server's operator
  window Cron tab (`operatorPushURL(ctx, slug, seam)`): the entry and its log are there.
- **`respawn` with an argv**: `RespawnArgv` substitutes `{server}` with `fire.TargetServer()`. The
  argv runs whether or not the target server is live: the command owns the bring-back, and the tick
  itself issues no tmux command. The rest is as today (`respawned`, `pending: true` on a one-shot,
  the absent-fire rate cap).
- **`respawn` without an argv, session target**: the built-in resume
  (`cmd/rk/cron_respawn_session.go`) uses `fire.Server` for the closed-window lookup, the spawn and
  the delivery. It must use `fire.TargetServer()` for all three, and the tick must call it **only
  when the target server is live**. When it is not, degrade to the existing notify path with a
  diagnostic, as `respawn-uncommanded` does today. A resume against a dead socket would resurrect
  it.

`tickServer` needs the live set for that last rule, and to pass to `GatherFacts`.

### 6. Delivery log and the rate cap

`internal/cron/log.go`, `tick.go`:

- `LogLine` gains `TargetServer string` with JSON key `target_server,omitempty`. The tick sets it
  on every line it writes for a fire of an entry with a foreign target: resolved outcomes, absent
  dispositions and `rate-capped`. Lines of local entries are unchanged.

  ```json
  {"ts":1796475600,"entry":"p3x8","target":"%4","target_server":"rk-daemon","reason":"event:plan-done","outcome":"delivered","name":"auth plan finished","event":"plan-done:auth:1796475590"}
  ```

- The per-target rate cap (`DefaultTargetRatePerHour`, 30 per hour) keys resolved fires on the
  target pane id across all entries in the entry server's log. With a foreign target the key must
  be the pair (target server, pane id), or `%4` on `rk-daemon` and `%4` on the entry server would
  share a budget. `rateCount` matches on both `Target` and `TargetServer`.
- Known limit, accepted: the cap is counted in one entry server's log. Ten workspaces that each
  deliver to the same Conductor are each capped at 30 per hour, not 30 in total.

### 7. Orphan GC

No code change beyond what § 2 gives it. The GC pass in `tick.go` reads this tick's facts: a
session or pane entry whose target server is gone is unresolved, accrues the log-derived streak and
expires after `OrphanTTL` (7 days) unless pinned, with the usual `expired-orphan` line. Role
entries never orphan. Add tests that pin this.

### 8. CLI

`cmd/rk/cron_add.go`, `cron.go`, `cron_list.go`:

- New flag on `rk cron add`: `--target-server <name>`: "Resolve and deliver the target on this tmux
  server instead of the entry's own (same machine)".
- Usage errors (exit 2), checked before any write and before the auto-capture ladder:
  - the value fails `cron.ValidSlug`;
  - none of `--role`, `--session`, `--pane` is given. The auto-capture ladder reads the caller's
    own window role, session and pane, which are on the caller's server, so a captured target would
    never resolve on another one.
- A value equal to the resolved entry server is accepted and stored as local (§ 1). A script can
  pass the same flag whether or not it runs on the target server.
- No liveness probe at add time. Targets are resolved at fire time, and a probe against a dead
  socket would resurrect it.
- The target summary carries the server after an `@`: `role:conductor@rk-daemon`,
  `session:<ref>@rk-daemon`, `pane:%4@rk-daemon`. It appears in the add line, the `--json` receipt
  (still exactly `{id, name, schedule, target}`) and the `rk cron list` TARGET column.

  ```
  $ rk cron add "The auth plan finished." -L work --once --wake-on plan-done --group auth \
        --role conductor --target-server rk-daemon --if-absent respawn --respawn rk --respawn conductor
  p3x8 The auth plan finished. [once on plan-done auth -> role:conductor@rk-daemon]
  ```

- `rk cron list --json` records gain a fixed key `target_server` (`""` for a local target), beside
  the `target` string. The record's key set is fixed by contract, so the key is always present.
- Help text: the `add` Long, the `--respawn` flag usage and the family Long describe `{server}` as
  "the entry's stamped tmux server name". Reword to "the tmux server the target lives on (the
  entry's own unless `--target-server` names another)". Add one example with `--target-server`.
- `rk cron edit` is unchanged: the target is immutable.

Check the changed help against the toolkit standards before finishing (`shll standards`, at least
`principles` and `help-dump`), as the constitution requires for any CLI surface change.

### 9. HTTP API and the Cron List chip

`api/cron.go`, `app/frontend/`:

- `cronTargetJSON` gains `Server string` with key `server,omitempty`. `GET /api/cron` emits it.
- `POST /api/cron/create` accepts `target.server` and passes it to `cron.Add`, which validates it.
  The route's body is documented as "the `rk cron add` schema fields", so the two stay equal.
- `cronDeliveryJSON` gains `targetServer` (`omitempty`).
- `app/frontend/src/api/client.ts`: `CronEntry.target` gains `server?: string`; `CronDelivery`
  gains `targetServer?: string`.
- `app/frontend/src/lib/cron-list-model.ts` `targetChip`: append the server when present, so the
  chip reads `role: conductor @ rk-daemon`. Without this the Cron List on a workspace would show a
  cross-server entry as if it targeted a local role. The chip is used by the Cron List and by the
  dialog's read-only target line; both pick the change up.
- No control in the create dialog. Cross-server entries are created through the CLI or MCP, as plan
  subscriptions are.

### 10. MCP

`internal/mcp/policy.go`, the `cron_add` row: one new input after `session`.

```go
{Name: "target_server", Flag: "--target-server", Type: ArgString, Pattern: `^[A-Za-z0-9_-]+$`,
	Description: "Resolve and deliver the target on this tmux server instead of the entry's own (same machine)"},
```

`cronAddDescription` gains one sentence. `if_absent` stays `skip|notify` and `--respawn` stays
unexposed over MCP. Update the tests that pin the row and the schema.

### 11. Documentation

- `docs/specs/cron.md`: the § Cron State example, § Targets & Fire-Time Resolution (the server, the
  `if_absent` ladder, what `{server}` means), § Delivery (the log field, the live-server guard for
  target servers, the rate-cap key), § API & CLI.
- `docs/site/skill/cron.md` and its embedded copy `app/backend/cmd/rk/skill/cron.md`: a short
  "Deliver to an agent on another tmux server" section under Targets, the reworded `{server}`
  sentence, and the `target_server` key of `list --json`.
- `docs/specs/mcp.md`: the `cron_add` row.

### 12. Tests

Go tests beside the code (run through `just`, never `go test` directly):

- `internal/cron`: schema validation and YAML round trip; `Add` normalization; facts on a live and
  a dead target server, including "zero tmux calls against a dead target server" pinned on the fake
  seam; the evaluate fingerprint with colliding pane ids; the deliverer's server; `RespawnArgv`
  with and without a target server; the rate-cap key; orphan GC for a session entry whose target
  server is gone and for a role entry; log lines with and without `target_server`.
- `cmd/rk`: the flag's usage errors, the receipt and list output, the session respawner's server.
- `api`: the list projection, create with `target.server`, the deliveries field.
- `internal/mcp`: the row and schema tests.
- Frontend: a unit test for `targetChip`.

### 13. Evidence

- **CLI transcripts** (the plan's requirement, and Constitution § PR Evidence for changed command
  output): `app/backend/tests/demo/cron-target-server.demo`, run with
  `just demo cron-target-server --before`. The CLI lane has no daemon and `rk cron tick` wires no
  deliverer, so the transcript shows the add receipt, the list, the usage errors, and a tick whose
  log line resolves a pane on the second server (outcome `no-deliverer`) and, after that server is
  killed, the absent disposition. A second server in the rig's socket family is
  `"${E2E_TMUX_FAMILY}1"` (`DEMO_TMUX_SERVER` is `"${E2E_TMUX_FAMILY}0"`). A starting point:

  ```sh
  # Two tmux servers on the rig: the entry's and the target's.
  tmux -f /dev/null -L "$DEMO_TMUX_SERVER" new-session -d -s work 'exec cat'
  tmux -f /dev/null -L "${E2E_TMUX_FAMILY}1" new-session -d -s home -n conductor 'exec cat'
  tmux -L "${E2E_TMUX_FAMILY}1" set-option -w -t '=home:conductor' @rk_win_role conductor
  rk cron add "The plan finished." --in 1s --deliver immediate --role conductor --target-server "${E2E_TMUX_FAMILY}1" -L "$DEMO_TMUX_SERVER"
  rk cron list -L "$DEMO_TMUX_SERVER"
  rk cron list -L "$DEMO_TMUX_SERVER" --json
  sleep 2; rk cron tick
  cat "$XDG_STATE_HOME/hexokit/cron/$DEMO_TMUX_SERVER.log"
  # Usage errors.
  rk cron add "x" --every 1h --target-server "${E2E_TMUX_FAMILY}1" -L "$DEMO_TMUX_SERVER"
  rk cron add "x" --every 1h --role conductor --target-server "bad/name" -L "$DEMO_TMUX_SERVER"
  # The target server is gone: the fire is absent and nothing touches the dead socket.
  tmux -L "${E2E_TMUX_FAMILY}1" kill-server
  rk cron add "The plan finished." --in 1s --role conductor --target-server "${E2E_TMUX_FAMILY}1" --if-absent notify -L "$DEMO_TMUX_SERVER"
  sleep 2; rk cron tick
  cat "$XDG_STATE_HOME/hexokit/cron/$DEMO_TMUX_SERVER.log"
  tmux -L "${E2E_TMUX_FAMILY}1" list-sessions
  ```

- **A web recording of the delivery landing**: `app/frontend/tests/demo/cron-target-server.demo.ts`
  under the same name, so one `just demo` run produces both lanes. The constitution requires
  Playwright verification for "backend or CLI changes whose effects are visible in the UI, such as
  delivery into an agent's terminal", and only the daemon has a deliverer, so this is the only
  place the text is seen to arrive. Model it on `app/frontend/tests/demo/cron-once.demo.ts`: two
  servers on the rig, an entry on the first targeting a role window on the second, the Cron List
  showing the `role: conductor @ <server>` chip, then the second server's terminal showing the
  payload after the tick. Desktop and mobile. On the `--before` pass the add is rejected and
  nothing arrives.

## Affected Memory

- `run-kit/cron`: (modify) `Target.Server` and its normalization; fact gathering and the
  live-server guard for target servers; delivery, respawn and the `{server}` meaning; the
  `target_server` log field and the rate-cap key; orphan GC for a gone target server;
  `--target-server` on `rk cron add`; the list and receipt format; the HTTP fields.
- `run-kit/mcp`: (modify) the `cron_add` row's `target_server` input.
- `run-kit/ui/cron-console-tabs`: (modify) the target chip shows the target server.

## Impact

- **Backend**: `internal/cron` (`schema.go`, `store.go`, `facts.go`, `evaluate.go`, `deliver.go`,
  `tick.go`, `respawn.go`, `log.go`), `cmd/rk` (`cron.go`, `cron_add.go`, `cron_list.go`,
  `cron_respawn_session.go`), `api/cron.go`, `internal/mcp/policy.go`, and their tests.
- **Frontend**: `src/api/client.ts` (two optional fields), `src/lib/cron-list-model.ts`
  (`targetChip`) and its test. No Control classes change, so the control-gallery baselines are not
  affected.
- **Docs**: `docs/specs/cron.md`, `docs/specs/mcp.md`, `docs/site/skill/cron.md` and the embedded
  `app/backend/cmd/rk/skill/cron.md`.
- **Demos**: `app/backend/tests/demo/cron-target-server.demo`,
  `app/frontend/tests/demo/cron-target-server.demo.ts`.
- **Compatibility**: additive. Existing entry files, log lines, API responses and MCP calls are
  unchanged. An older binary reading an entry with `target.server` ignores the unknown key and
  would resolve it on the entry server; that only matters on a downgrade.
- **Later steps that build on this**: M5 (`--fresh-after`, which runs the respawn argv on the
  target server) and M6 (the Conductor's subscription line).

### Out of scope

- Delivery between machines, and everything else under the plan's "Out of scope".
- M2–M7. In particular no `conductor` role constant, no launcher and no skill topic: the role
  target accepts any `@rk_win_role` value already.
- A rate cap counted across entry servers.
- Cleaning up the entry file of a workspace that has been killed. A dead entry server's file is
  skipped by the tick today and that does not change.
- A control for the target server in the create dialog.

## Open Questions

None block the plan. One adjacent defect was seen and is deliberately not fixed here:

- `rk cron add -L <other server>` run from inside a pane reads the creator's agent session with
  the caller's `$TMUX_PANE` id on the `-L` server (`cronAddTarget` →
  `cronPaneSessionFn(ctx, callerPane, slug)`). When `-L` names a server other than the caller's,
  `created_by.session` is read from an unrelated pane that shares the id, or the read fails with a
  note. `created_by` is provenance only, so nothing misfires, but the Conductor's own use
  (`-L <workspace>` from a pane on its home server) will hit it every time. It predates this
  change. Decide separately whether to fix it before M6.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | The flag is `--target-server <name>` with no short form; `target.server` on disk and over HTTP, `target_server` over MCP and in `list --json` | Settle-at-intake point. It qualifies the target, `-L/--server` already means the entry's server, and the plan's M6 already writes it this way | S:85 R:85 A:80 D:85 |
| 2 | Confident | `{server}` in a respawn argv resolves to the server the target lives on (the target server when set, else the entry's) | Settle-at-intake point. The argv's job is to bring the target back; existing entries are unaffected; the other reading makes the copied `-L {server}` idiom revive on the wrong server and loop | S:70 R:80 A:70 D:60 |
| 3 | Confident | No second placeholder for the entry's server | Settle-at-intake point. Nothing in M3–M6 needs it, the payload's event line already carries the entry server, and adding one later breaks nothing | S:70 R:90 A:70 D:70 |
| 4 | Confident | Orphan GC has no special case for a gone target server: role never orphans, session and pane keep the 7-day TTL and the pin exemption | Settle-at-intake point. One rule; the Conductor's role-target subscriptions are never expired; a dead server means the pane cannot exist | S:70 R:85 A:70 D:60 |
| 5 | Certain | A target server that is not live makes the target unresolved with zero tmux commands against it; `if_absent` then applies | The plan says `--if-absent` applies to the target server, and the spec's live-server guard forbids touching a dead socket | S:80 R:75 A:90 D:85 |
| 6 | Certain | Same machine only; the entry stays on the server whose events, log, cursor and clock it uses | Stated in the plan's proposed design and its out-of-scope list | S:95 R:80 A:95 D:95 |
| 7 | Certain | The `[rk event] … server=` field stays the entry's server | The plan: the event is raised on the workspace where the plan runs, and the Conductor must learn which one | S:85 R:70 A:90 D:90 |
| 8 | Confident | All three target kinds accept a server, not only `role` | The plan says "`Target` gains an optional server"; resolution of a session or pane does not depend on the server | S:65 R:80 A:70 D:65 |
| 9 | Confident | `--target-server` requires an explicit `--role`, `--session` or `--pane`; a value equal to the entry server is stored as local; no liveness probe at add | The auto-capture ladder reads the caller's own server; normalizing in `cron.Add` keeps CLI and API equal; a probe could resurrect a dead socket | S:50 R:90 A:80 D:70 |
| 10 | Confident | Log lines of a cross-server entry carry `target_server`; the rate cap keys on (target server, pane); the cap is counted per entry server | The plan asks for the log to record the target server; pane ids are per server, so the old key would collide | S:75 R:80 A:80 D:70 |
| 11 | Certain | A foreign target pane is not excluded from the `agent-state-change` fingerprint | The fingerprint is of the entry server's panes; excluding by id would drop an unrelated local pane with the same `%N` | S:45 R:90 A:90 D:85 |
| 12 | Confident | The built-in session resume runs on the target server, and only when it is live; otherwise the fire degrades to notify | The resume issues tmux commands itself, so the dead-socket guard applies; the notify degrade already exists for an uncommanded respawn | S:45 R:85 A:80 D:65 |
| 13 | Confident | The target summary is `<kind>:<value>@<server>`; the add receipt keeps its four fields; `list --json` gains an always-present `target_server` | The receipt is documented as exactly the four printed fields, and the list record has a fixed key set | S:40 R:85 A:65 D:50 |
| 14 | Confident | The HTTP API reads and accepts `target.server`, deliveries carry `targetServer`, and the Cron List chip shows the server; no create-dialog control | The create body is documented as the `rk cron add` fields; a chip without the server misstates the entry; subscriptions are already CLI/MCP-only | S:40 R:85 A:70 D:55 |
| 15 | Certain | MCP gains only the `target_server` input; `--respawn` and `if_absent: respawn` stay unexposed | The plan says the row gains the input; the row deliberately exposes no respawn today | S:80 R:80 A:85 D:80 |
| 16 | Confident | Evidence is the CLI transcript the plan asks for plus a web recording of the payload arriving in a pane on the second server | Constitution § PR Evidence names delivery into an agent's terminal; the CLI lane has no deliverer; `cron-once` set the same precedent in this series | S:65 R:90 A:85 D:70 |
| 17 | Confident | The all-supported-agents delivery matrix is not required | The injection engine's paste and submit mechanics do not change; only the server argument passed to it does | S:45 R:90 A:75 D:70 |
| 18 | Certain | The target, server included, stays immutable on `rk cron edit` and `POST /api/cron/edit` | `cron.Update` already restores the stored `Target`; to retarget, remove and add | S:70 R:85 A:90 D:90 |
| 19 | Confident | Each foreign server is enumerated once per `GatherFacts` call, with no tick-wide cache | One extra enumeration per entry server per 30-second tick is cheap, and a shared cache would add staleness rules | S:40 R:95 A:80 D:70 |
| 20 | Confident | The `created_by` read against the `-L` server is left as it is and reported | It predates this change and is provenance only; the request limits the work to M1 | S:55 R:95 A:75 D:65 |

20 assumptions (7 certain, 13 confident, 0 tentative, 0 unresolved).
