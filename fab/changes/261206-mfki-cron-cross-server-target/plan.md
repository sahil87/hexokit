# Plan: A cron entry can deliver to another tmux server

**Change**: 261206-mfki-cron-cross-server-target
**Intake**: `intake.md`

Terms used below. **Entry server**: the tmux server whose entry file holds the entry (`-L`, the
file's slug). **Target server**: the server the target is resolved and delivered on. A target is
**foreign** when `Target.Server` is non-empty and differs from the entry server, and **local**
otherwise. All paths are under `app/backend/` unless they start with `app/frontend/`, `docs/` or
`scripts/`.

## Requirements

### Cron: target server in the schema

#### R1: `Target.Server` is an optional, validated field
`cron.Target` MUST carry an optional `Server string` (`yaml:"server,omitempty"`). `Entry.validate()`
MUST reject a non-empty `Target.Server` that fails `cron.ValidSlug`. An entry with an empty
`Target.Server` MUST marshal to exactly the YAML it marshals to today, and every behaviour of a
local entry (resolution, delivery, log lines, API and CLI output) MUST be unchanged, with the one
exception R25 states for role values outside the typed role set.

- **GIVEN** an entry `target: { kind: role, role: conductor, server: rk-daemon }`
- **WHEN** the entry file is loaded and saved again
- **THEN** the entry loads without a diagnostic and the `server` key round-trips
- **AND** an entry with `server: "bad/name"` is skipped with an `entry-invalid` diagnostic

- **GIVEN** an entry with no `server` key
- **WHEN** it is saved
- **THEN** the written YAML has no `server` key

#### R2: One rule decides which server a target is on
`cron.Add(dir, slug, e)` MUST store `Target.Server` as empty when it equals `slug`. A stored
`Target.Server` equal to the entry's own slug (a hand edit) MUST be treated as local at run time.
The choice of server MUST come from one helper used at every site that picks a server (facts,
evaluation, delivery, respawn, notify text, log stamping, rate-cap key), and `cron.Fire` MUST expose
the delivery server as a method derived from `Fire.Server` and `Fire.Entry.Target`, not as a field
callers have to set.

- **GIVEN** `cron.Add(dir, "work", e)` with `e.Target.Server == "work"`
- **WHEN** the entry is stored
- **THEN** the stored entry has an empty `Target.Server`

- **GIVEN** a `Fire{Server: "work", Entry: {Target: {Server: ""}}}`
- **WHEN** its delivery server is asked for
- **THEN** it is `work`; with `Target.Server: "home"` it is `home`

Every surface that renders a target MUST use the same local/foreign projection: the add receipt,
`rk cron list`, the `rk cron edit` receipt, and the HTTP list, create and edit responses.

- **GIVEN** a hand-edited `work` entry with `target.server: work`
- **WHEN** it is listed and then edited by name through the CLI and through `POST /api/cron/edit`
- **THEN** every one of those outputs shows a local target (no `@work`, no `target.server`)

#### R3: The target stays immutable on edit, server included
`cron.Update` and the two edit surfaces MUST NOT change `Target.Server`.

- **GIVEN** a stored entry with `target.server: home`
- **WHEN** an edit's apply function sets `Target.Server` to another value
- **THEN** the merged entry keeps `home`

### Cron: resolving a foreign target

#### R4: A foreign target resolves on its target server
For a foreign target whose server is in the live set, `GatherFacts` MUST enumerate the target
server through the `TmuxSeam` and resolve the role, session or pane there with the same rules it
uses for a local target, calling `PaneFacts` / `PaneExists` / `ResolveAgentPane` with the target
server. `ServerFacts.States`, `RunPanes` and `RunInFlight` MUST remain the entry server's.

- **GIVEN** entry server `work` and live server `home` with a window whose `@rk_win_role` is `conductor`
- **WHEN** facts are gathered for a `work` entry targeting `role: conductor, server: home`
- **THEN** the entry's `TargetFacts` carries the agent pane of that `home` window, with its state and epoch read from `home`
- **AND** `States` contains only `work` panes

#### R5: A target server that is not live is never touched
For a foreign target whose server is not in the live set, the target MUST be unresolved with the
detail `target server <name> is not live` and a `target-unresolved` diagnostic, and no `TmuxSeam`
method may be called with that server.

- **GIVEN** a `work` entry targeting `server: gone` where only `work` is live
- **WHEN** facts are gathered
- **THEN** the entry is unresolved with `target server gone is not live`
- **AND** the fake seam records zero calls for server `gone`

#### R6: A foreign server is enumerated at most once per call
Within one `GatherFacts` call each foreign server MUST be enumerated at most once, however many
entries name it.

- **GIVEN** three `work` entries that all target `server: home`
- **WHEN** facts are gathered
- **THEN** the seam's `ListSessions` is called once for `home`

#### R7: The API's fact gathering honours the same guard
`GatherFactsLive` MUST obtain the live-server set (`tmux.ListServers`) only when at least one entry
has a foreign target, and MUST treat a failed fetch as "not live" for those entries. The tick MUST
pass the live set it already computed. Fact gathering for `GET /api/cron` (live-set discovery plus
every lookup, local and foreign) MUST run under one 5-second deadline, the project's bound for an
API route waiting on tmux.

- **GIVEN** a foreign server whose enumeration takes longer than 5 seconds
- **WHEN** `GET /api/cron` is served
- **THEN** the response returns within about 5 seconds and the affected entries are unresolved

- **GIVEN** `GET /api/cron?server=work` with one entry targeting a live `home` and one targeting a dead `gone`
- **WHEN** the list is served
- **THEN** the first entry is not orphaned, the second is orphaned, and no tmux command targets `gone`

### Cron: evaluation

#### R8: A foreign target pane is not excluded from the wake fingerprint
For `wake_on: agent-state-change`, the entry's own target pane MUST be excluded from the
fingerprint only when the target is local. For a foreign target the fingerprint MUST cover every
entry-server pane.

- **GIVEN** entry server `work` with pane `%4`, and a foreign target that resolved to `%4` on `home`
- **WHEN** `work`'s `%4` goes from `active` to `idle`
- **THEN** the entry sees the edge (subject to the usual debounce)

### Cron: delivery

#### R9: Delivery goes to the target server through the same engine
`EngineDeliverer.Deliver` MUST read the agent state and send on the fire's delivery server (R2),
with the same `inject.SendOpts{Submit: true, Unattended: true}` and the same `when-idle` /
`skip-if-busy` gates.

- **GIVEN** a fire on entry server `work` whose target is `%4` on `home`
- **WHEN** it is delivered
- **THEN** the state read and the send are both called with server `home` and pane `%4`

#### R10: The event line names the entry server
`Fire.Text()` MUST keep writing the entry server in `[rk event] <kind> server=<server> …`.

- **GIVEN** a plan-done fire on `work` targeting `home`
- **WHEN** its text is rendered
- **THEN** the event line contains `server=work`

### Cron: absent targets

#### R11: `if_absent` applies to the target server
A due fire MUST be absent when its target server is not live or its target does not resolve there,
and `skip`, `notify` and `respawn` MUST then apply as they do for a local target. For a foreign
target the notify body MUST name the target server and the entry server
(`target absent on <target server> (entry on <entry server>)`); the deep link stays the entry
server's operator window.

- **GIVEN** a due `work` entry targeting dead server `home` with `if_absent: notify`
- **WHEN** the tick runs
- **THEN** one `notified-absent` line is logged and the notifier is called with a body naming `home` and `work`

#### R12: `{server}` in a respawn argv is the target's server
`RespawnArgv` MUST replace `{server}` with the fire's delivery server: the target server for a
foreign target, the entry server otherwise. The argv MUST run whether or not the target server is
live, and the tick itself MUST issue no tmux command against a dead target server.

- **GIVEN** a `work` entry targeting `server: home` with `respawn: ["rk", "operator", "-L", "{server}"]`
- **WHEN** the target is absent and the fire is due
- **THEN** the exec seam receives `["rk", "operator", "-L", "home"]`

- **GIVEN** the same argv on an entry with no target server
- **WHEN** it runs
- **THEN** the exec seam receives `["rk", "operator", "-L", "work"]`

#### R13: The built-in session resume runs on a live target server only
For `if_absent: respawn` on a session target with no argv, the session respawner
(`cmd/rk/cron_respawn_session.go`) MUST use the fire's delivery server for the closed-window lookup,
the spawn, the delivery and its escalation text. The tick MUST call the respawner only when the
delivery server is live; otherwise it MUST take the existing notify-degrade path and record a
diagnostic.

- **GIVEN** a due `work` entry targeting `session: <ref>, server: home`, `if_absent: respawn`, no argv, `home` live
- **WHEN** the tick runs
- **THEN** the respawner looks the session up in `home`'s closed ring and spawns on `home`

- **GIVEN** the same entry with `home` not live
- **WHEN** the tick runs
- **THEN** the respawner is not called, the line is `notified-absent`, and a diagnostic records the degrade

### Cron: delivery log and rate cap

#### R14: Lines of a foreign-target entry record the target server
`cron.LogLine` MUST gain `TargetServer` (`json:"target_server,omitempty"`). The tick MUST set it on
every line it writes for a fire of an entry with a foreign target: resolved outcomes, absent
dispositions and `rate-capped`. Lines for local entries MUST be byte-identical to today's.

- **GIVEN** a delivered fire of a `work` entry targeting `%4` on `home`
- **WHEN** its line is appended
- **THEN** the line has `"target":"%4"` and `"target_server":"home"`

#### R15: The rate cap keys on target server and pane
For a resolved fire the per-target cap MUST count log lines whose `Target` and `TargetServer` both
match the fire's pane and (foreign) target server. A local pane and a foreign pane with the same
`%N` MUST NOT share a budget.

- **GIVEN** 30 counted lines in the trailing hour for local pane `%4`
- **WHEN** a fire for `%4` on `home` is due
- **THEN** it is not rate-capped

### Cron: orphan GC

#### R16: A gone target server is an ordinary unresolved target
The orphan GC pass MUST treat a session or pane entry whose target server is not live like any
other unresolved entry (same streak, same `OrphanTTL`, pinned exempt, `expired-orphan` line). Role
entries MUST never expire, whatever their target server.

- **GIVEN** an unpinned `work` entry targeting `session: <ref>, server: gone` created 8 days ago with no deliveries
- **WHEN** the tick runs
- **THEN** the entry is removed and one `expired-orphan` line is logged

- **GIVEN** a role entry targeting `server: gone` created 8 days ago
- **WHEN** the tick runs
- **THEN** the entry stays

### CLI

#### R17: `rk cron add --target-server <name>`
`rk cron add` MUST accept `--target-server <name>` and store it in `Target.Server`. Before any
write and before the auto-capture ladder it MUST fail with a usage error (exit 2) when the value
fails `cron.ValidSlug`, or when none of `--role`, `--session`, `--pane` is given. It MUST NOT probe
the target server.

- **GIVEN** `rk cron add "x" --in 20m --role conductor --target-server home -L work`
- **WHEN** it runs
- **THEN** the stored entry has `target: { kind: role, role: conductor, server: home }`

- **GIVEN** `--target-server "bad/name"`, or `--target-server home` with no explicit target flag
- **WHEN** it runs
- **THEN** it exits 2 with a message naming the problem and writes nothing

#### R18: The target summary and list show the server
The target summary MUST render a foreign target as `<kind>:<value>@<server>` in the add line, the
`--json` receipt (still exactly `id`, `name`, `schedule`, `target`) and the `rk cron list` TARGET
column. `rk cron list --json` records MUST carry a `target_server` key that is always present
(`""` for a local target).

- **GIVEN** the entry from R17
- **WHEN** it is added and listed
- **THEN** the add line ends `-> role:conductor@home]` and the list's TARGET column reads `role:conductor@home`
- **AND** `list --json` has `"target":"role:conductor@home"` and `"target_server":"home"`

#### R19: Help text states the new meaning
The `add` Long, the `--respawn` flag usage and the family Long MUST describe `{server}` as the
server the target lives on (the entry's own unless `--target-server` names another), and the `add`
examples MUST include one with `--target-server`. The changed help MUST be checked against the
toolkit standards (`shll standards principles`, `shll standards help-dump`).

- **GIVEN** `rk cron add --help`
- **WHEN** it is read
- **THEN** it documents `--target-server` and the `{server}` meaning above

### HTTP API and the Cron List

#### R20: The HTTP API carries the target server
`GET /api/cron` MUST emit `target.server` (omitted when empty) and `targetServer` on delivery
records (omitted when empty). `POST /api/cron/create` MUST accept `target.server` and pass it to
`cron.Add`.

- **GIVEN** a `work` entry targeting `server: home` with one delivered line
- **WHEN** `GET /api/cron?server=work` is served
- **THEN** the entry has `"target":{"kind":"role","role":"conductor","server":"home"}` and the delivery has `"targetServer":"home"`

#### R21: The target chip shows the server
`targetChip` in `app/frontend/src/lib/cron-list-model.ts` MUST append ` @ <server>` when the entry's
target carries a server (`role: conductor @ home`), and the client types MUST declare the two new
optional fields.

- **GIVEN** a `CronEntry` with `target: { kind: "role", role: "conductor", server: "home" }`
- **WHEN** `targetChip` renders it
- **THEN** the result is `role: conductor @ home`

### MCP

#### R22: `cron_add` gains `target_server`
The `cron_add` row MUST gain a `target_server` string input mapped to `--target-server` with the
pattern `^[A-Za-z0-9_-]+$`, placed after `session`. `cronAddDescription` MUST mention it. The row
MUST NOT expose `--respawn` or `if_absent: respawn`.

- **GIVEN** a `cron_add` call with `role: "conductor"`, `target_server: "home"`
- **WHEN** argv is built
- **THEN** it contains `--target-server home`

### Documentation

#### R23: Spec and skill text describe the feature
`docs/specs/cron.md`, `docs/specs/mcp.md` and `docs/site/skill/cron.md` MUST describe the target
server, the `if_absent` rules for it, the `{server}` meaning, the `target_server` log field and
`list --json` key, and the rate-cap key. The embedded `cmd/rk/skill/cron.md` MUST equal the site
copy (`scripts/sync-skill.sh`).

- **GIVEN** `rk skill cron`
- **WHEN** it is read
- **THEN** it explains how to deliver to an agent on another tmux server

### Evidence

#### R24: Demos produce the PR evidence
`app/backend/tests/demo/cron-target-server.demo` (CLI lane) and
`app/frontend/tests/demo/cron-target-server.demo.ts` (web lane) MUST exist and pass under
`just demo cron-target-server`. The web demo MUST show a payload arriving in a pane on a second
tmux server after the daemon's tick, on desktop and mobile.

- **GIVEN** the rig with two tmux servers in its socket family
- **WHEN** `just demo cron-target-server` runs
- **THEN** the CLI transcript shows the receipt, the list, the usage errors and the log lines, and the recordings show the payload in the second server's terminal

### Cron: findings from review

#### R25: A role target resolves any stored `@rk_win_role` value
A role target MUST resolve against the raw `@rk_win_role` value a window carries, on the entry
server and on a target server alike, including values outside the typed role set (`conductor`,
`reviewer`). This is the documented contract (`docs/memory/run-kit/cron.md` § Requirement: Any-role
targets) that the window parser did not honour: it dropped untyped values, so only `operator` and
`operator-run` resolved. The consequence for existing entries MUST be stated in the spec: a local
entry whose role is not a typed role took its absent-target path before and now delivers once a
window carries that role. `WindowInfo.Role`, and everything else that reads it (the sidebar, the
role radio, JSON output), MUST stay unchanged.

- **GIVEN** a `work` window whose `@rk_win_role` is `reviewer` and a local entry `target: {kind: role, role: reviewer}`
- **WHEN** facts are gathered from real parsed window lines
- **THEN** the target resolves to that window's agent pane
- **AND** the parsed `WindowInfo.Role` for that window is still empty

#### R26: Legacy operator-tick cleanup only touches local targets
The legacy operator-tick match used by loop seeding (mute) and the legacy sweep (remove) MUST apply
only to an entry whose target is local. An entry with a foreign target MUST never be muted or
removed by it, whatever its role and payload.

- **GIVEN** a pinned `work` entry `target: {kind: role, role: operator, server: home}` with payload `operator tick`
- **WHEN** the loop entry is seeded on `work` and later ticks run
- **THEN** the entry is neither muted nor removed, and no `expired-legacy` line is logged for it

### Non-Goals

- Delivery between machines.
- M2–M7 of the plan: no `conductor` role constant, launcher or skill topic.
- A rate cap counted across entry servers.
- Cleaning up the entry file of a workspace whose server is gone.
- A target-server control in the create dialog.
- Changing how `created_by` is captured when `-L` names another server (noted in the intake's Open Questions).

### Design Decisions

#### `{server}` in a respawn argv means the target's server
**Decision**: `{server}` resolves to the server the target lives on, and there is no second placeholder.
**Why**: The argv brings the target back, so it needs the server the target is missing from. Existing entries have no target server and are unaffected.
**Rejected**: Keeping `{server}` as the entry's server and adding `{target-server}`. The copied idiom `rk operator -L {server}` would then revive an agent on the wrong server, exit 0, and repeat every due period.
*Introduced by*: 261206-mfki-cron-cross-server-target

#### The entry stays on the server whose events it uses
**Decision**: Only the target can be on another server. The entry file, delivery log, wake cursor and event file stay with the entry server.
**Why**: Every derivation keyed on the entry (one-shot receipts, schedule anchors, the event cursor) keeps working untouched.
**Rejected**: Storing the entry on the target's server and reading another server's event file at tick time. It splits one workspace's subscriptions across two files.
*Introduced by*: 261206-mfki-cron-cross-server-target

#### No special orphan rule for a gone target server
**Decision**: A target on a server that is not live is unresolved like any other; the existing GC rules apply.
**Why**: One rule. Role targets, which the Conductor uses, never orphan; session and pane targets keep the 7-day TTL and the pin exemption.
**Rejected**: Exempting entries whose target server is gone, or expiring them sooner.
*Introduced by*: 261206-mfki-cron-cross-server-target

#### Cron role targets match the raw role option
**Decision**: Cron resolves a role target against the raw `@rk_win_role` value, kept privately on the parsed window beside the typed `Role`.
**Why**: The documented contract is that any role value resolves, and M1's target is a `conductor` window before any typed constant for it exists. The typed `Role` stays a closed set for the surfaces that need one.
**Rejected**: Leaving resolution on the typed `Role` until M3 adds a `conductor` constant. It keeps the code at odds with its documented requirement and makes M1 unusable for the role it was built for.
*Introduced by*: 261206-mfki-cron-cross-server-target

#### The delivery server is derived, not stored on the fire
**Decision**: `Fire` gets a method that derives the delivery server from `Fire.Server` and `Fire.Entry.Target`.
**Why**: Existing code and tests build `Fire` literals; a new field would silently default to empty in all of them.
**Rejected**: A `Fire.TargetServer` field set by the evaluator.
*Introduced by*: 261206-mfki-cron-cross-server-target

## Tasks

### Phase 1: Schema

- [x] T001 Add `Target.Server` to `internal/cron/schema.go` with slug validation in `validateDelivery`, the single "which server" helper on `Target`, and the delivery-server method on `Fire` in `internal/cron/evaluate.go`; normalize in `(*entryTransaction).add` in `internal/cron/store.go`; cover with tests in `internal/cron/schema_test.go` and `internal/cron/store_test.go` (round trip, bad slug, no `server` key for a local entry, normalization, `Update` keeps the server) <!-- R1 R2 R3 -->

### Phase 2: Core Implementation

- [x] T002 Make `GatherFacts` in `internal/cron/facts.go` live-set aware (resolve foreign targets on a live target server, unresolved with zero seam calls on a dead one, one enumeration per foreign server per call) and make `GatherFactsLive` fetch the live set only when an entry is foreign; update the call in `internal/cron/tick.go` and any other caller; tests in `internal/cron/facts_test.go` <!-- R4 R5 R6 R7 -->
- [x] T003 In `internal/cron/evaluate.go`, exclude the target pane from the `agent-state-change` fingerprint only for a local target; test in `internal/cron/evaluate_test.go` with colliding pane ids <!-- R8 -->
- [x] T004 In `internal/cron/deliver.go`, read state and send on the fire's delivery server while `Fire.Text()` keeps the entry server; tests in `internal/cron/deliver_test.go` <!-- R9 R10 -->
- [x] T005 In `internal/cron/tick.go` and `internal/cron/respawn.go`: pass the live set into `tickServer`, render the respawn argv with the delivery server, name both servers in the foreign notify body, and call the session respawner only when the delivery server is live (else notify-degrade with a diagnostic); tests in `internal/cron/tick_test.go` and `internal/cron/respawn_test.go` <!-- R11 R12 R13 -->
- [x] T006 In `cmd/rk/cron_respawn_session.go`, use the fire's delivery server for the closed-window lookup, spawn, delivery and escalation text; tests in `cmd/rk/cron_respawn_session_test.go` <!-- R13 -->
- [x] T007 Add `LogLine.TargetServer` in `internal/cron/log.go`, stamp it in the tick's fire-line path for foreign-target entries, and key `rateCount` on target server plus pane in `internal/cron/tick.go`; tests in `internal/cron/log_test.go` and `internal/cron/tick_test.go` <!-- R14 R15 -->
- [x] T008 Add orphan-GC tests in `internal/cron/gc_test.go` for a session entry and a role entry whose target server is not live <!-- R16 -->

### Phase 3: Surfaces

- [x] T009 CLI: add `--target-server` with its two usage errors and reworded help in `cmd/rk/cron_add.go`, render `@<server>` in `cronTargetSummary` in `cmd/rk/cron.go` (family Long reworded), add the always-present `target_server` key in `cmd/rk/cron_list.go`; tests in `cmd/rk/cron_add_test.go`, `cmd/rk/cron_list_test.go`, `cmd/rk/cron_test.go`; check the help against `shll standards principles` and `shll standards help-dump` <!-- R17 R18 R19 -->
- [x] T010 [P] HTTP API: `target.server` on list and create, `targetServer` on deliveries in `api/cron.go`; tests in `api/cron_test.go` including the live/dead target-server list case through the facts seam <!-- R20 R7 -->
- [x] T011 [P] Frontend: optional `server` / `targetServer` fields in `app/frontend/src/api/client.ts`, the ` @ <server>` suffix in `app/frontend/src/lib/cron-list-model.ts`, and a unit test beside it <!-- R21 -->
- [x] T012 [P] MCP: the `target_server` arg and the description sentence in `internal/mcp/policy.go`; update the row, schema and argv tests in `internal/mcp/` and the end-to-end want-list in `cmd/rk/` if it pins the schema <!-- R22 -->

### Phase 4: Docs and evidence

- [x] T013 Update `docs/specs/cron.md` (§ Cron State example, § Targets & Fire-Time Resolution, § Delivery, § API & CLI), `docs/specs/mcp.md` (the `cron_add` row) and `docs/site/skill/cron.md`, then run `scripts/sync-skill.sh` so `cmd/rk/skill/cron.md` matches <!-- R23 -->
- [x] T014 Write `tests/demo/cron-target-server.demo` from the intake's § 13 command list, run `just demo cron-target-server --cli-only` if that flag exists (else the full recipe after T015) and fix the list until the transcript shows what the intake describes <!-- R24 -->
- [x] T015 Write `app/frontend/tests/demo/cron-target-server.demo.ts` modelled on `app/frontend/tests/demo/cron-once.demo.ts` (two servers in the rig family, a role window on the second, an entry on the first created through the CLI or API, the chip, then the payload in the second server's terminal), with the file-header and intent comments the constitution requires; run `just setup` if `app/frontend/node_modules` is missing, then `just demo cron-target-server` and fix until both viewports pass <!-- R24 -->
- [x] T016 Run the gates and fix what they find: `just lint`; `cd app/backend && go test ./internal/cron/... ./internal/mcp/... ./api/... ./cmd/rk/...`; `just test-frontend`; `cd app/frontend && npx tsc --noEmit`; `just test-demo`. Record in the result any failure that is in code this change does not touch <!-- R1 R17 R20 R21 R22 -->

### Phase 5: Review rework (cycle 1)

- [x] T017 In `internal/cron/seed.go`, make the legacy operator-tick match local-only (it needs the entry server, so thread the slug to `isLegacyOperatorTick` and use the R2 helper); tests in the seed and loop test files for the mute and the sweep with a foreign-target entry that otherwise matches <!-- R26 -->
- [x] T018 Use one local/foreign target projection for every rendered target: `cmd/rk/cron.go` (`cronTargetSummary` and its callers in add, list and `cmd/rk/cron_edit.go`) and `api/cron.go` (`cronEntryToJSON` on the list, create and edit paths); tests in `cmd/rk/cron_edit_test.go`, `cmd/rk/cron_list_test.go` and `api/cron_test.go` for a hand-edited same-server entry <!-- R2 -->
- [x] T019 Keep the raw-role match and pin it: a test in `internal/cron/facts_test.go` (or `internal/tmux/tmux_test.go` plus facts) that goes through real parsed window lines for a local untyped role, a comment on `WindowInfo.StoredRole` stating why the raw value is kept, and a sentence in `docs/specs/cron.md` § Targets & Fire-Time Resolution stating that any stored role value resolves and what that changes for an existing entry with an untyped role <!-- R25 --> <!-- rework: TestGatherFactsLocalStoredRole puts its tmux socket under t.TempDir(), so it fails with "File name too long" when TMPDIR is long; use a short private socket root with cleanup -->
- [x] T020 Give `GET /api/cron` fact gathering one 5-second deadline across live-set discovery and all lookups (`api/cron.go` and, if the bound belongs there, `internal/cron/facts.go`); test in `api/cron_test.go` with a slow foreign lookup <!-- R7 -->
- [x] T021 Restore in `docs/site/skill/cron.md` the add-time rule that role and pane targets need a `--respawn` argv with `--if-absent respawn`, and say that an absent raw pane target degrades to notify even with an argv; run `scripts/sync-skill.sh` <!-- R23 -->
- [x] T022 Rerun the gates for what this phase touched and fix what they find: `just lint`; `cd app/backend && go test ./internal/cron/... ./internal/tmux/... ./api/... ./cmd/rk/...` <!-- R2 R7 R25 R26 -->

## Execution Order

- T001 blocks everything else.
- T002 blocks T005, T008 and T010 (they need the live-set-aware facts).
- T007 touches the same tick code as T005: do T005 first.
- T009 blocks T014; T010 and T011 block T015.
- T016 is last of phases 1–4.
- T017–T021 are independent of each other; T022 is last.

## Acceptance

### Functional Completeness

- [x] A-001 R1: `Target.Server` exists, round-trips through the entry file, is rejected when it is not a valid slug, and is absent from the YAML of a local entry
  *`TestTargetServerYAML` covers the foreign round trip, invalid-slug diagnostic and exact local YAML.*
- [x] A-002 R2: `cron.Add` stores a same-server value as empty, and one helper decides the server at every site that picks one
  *Add stores the result of `Target.ForeignServer(slug)`. That projection delegates to `Target.ServerOr`, which also supplies the runtime server for facts, evaluation and delivery. `TestAddNormalizesLocalTargetServer` passed.*
- [x] A-003 R3: `cron.Update` cannot change `Target.Server`
  *`TestUpdateMergesFields` exercises replacement of the target. `store.go:310` restores the complete stored target, and both edit surfaces preserve it.*
- [x] A-004 R4: A foreign role, session and pane target each resolve on a live target server with state and epoch read there
  *`TestGatherFactsForeignTargets` resolves all three target kinds on `home` and checks the state and epoch there.*
- [x] A-005 R5: A dead target server yields `target server <name> is not live` and zero seam calls for that server
  *`TestGatherFactsForeignTargets` compares the exact diagnostic and counts zero seam calls to `gone`.*
- [x] A-006 R6: A foreign server named by several entries is enumerated once per `GatherFacts` call
  *`TestGatherFactsForeignTargets` counts one `ListSessions home` call for three entries.*
- [x] A-007 R7: `GatherFactsLive` fetches the live set only when an entry is foreign, and the tick passes its own
  *The tick passes its live set at `internal/cron/tick.go:330`. On HTTP list, discovery and the local and foreign lookups receive the same request deadline. The lazy-discovery and slow-lookup tests passed.*
- [x] A-008 R9: The deliverer's state read and send use the delivery server
  *`TestEngineDelivererForeignTarget` checks the server and pane for the state read and send, plus the submit and unattended options.*
- [x] A-009 R11: `skip`, `notify` and `respawn` each apply to a foreign target that is absent, and the notify body names both servers
  *`TestTickAbsentForeignTargets` exercises all three dispositions, both server names in the notification and the entry-server deep link.*
- [x] A-010 R12: `{server}` renders as the target server for a foreign target and as the entry server otherwise
  *`TestRespawnArgv` checks substitution for both local and foreign fires.*
- [x] A-011 R13: The session respawner works on the delivery server and is only called when that server is live
  *`TestCronRespawnSessionUsesForeignTargetServer` checks lookup, spawn, delivery and escalation. `TestTickAbsentForeignTargets` checks the liveness gate.*
- [x] A-012 R14: Every tick-written line of a foreign-target fire carries `target_server`
  *At `internal/cron/tick.go:378`, `appendFireLine` assigns the projected server for every fire disposition. The absent-target and rate-cap tests passed.*
- [x] A-013 R15: `rateCount` matches on target server and pane
  *The rate-cap lookup at `internal/cron/tick.go:439` uses the same server projection as log stamping. `TestTickRateCapUsesTargetServerAndPane` passed.*
- [x] A-014 R17: `rk cron add --target-server` stores the server and rejects a bad slug and a missing explicit target with exit 2
  *`TestCronAddTargetServer` checks storage. `TestCronAddTargetServerUsageErrors` checks exit 2, no creator capture and an empty state directory.*
- [x] A-015 R18: The add line, receipt and list render `<kind>:<value>@<server>`, and `list --json` always has `target_server`
  *The CLI add and list tests passed. They verify the foreign suffix, a local pane without a suffix in the table, and the always-present JSON key.*
- [x] A-016 R19: The `add` help, `--respawn` usage and family Long carry the new `{server}` wording and a `--target-server` example
  *`TestCronTargetServerHelp` and the built binary's help confirm the wording and example. Checked the toolkit principles and help-dump standards. The dump includes the flag, its usage and the example. Its pre-existing `UsageString()` projection omits command Long text.*
- [x] A-017 R20: `GET /api/cron` emits `target.server` and `targetServer`; `POST /api/cron/create` accepts `target.server`
  *The HTTP list, create and edit tests passed. They cover the foreign server field, its omission on local targets and the delivery record on list.*
- [x] A-018 R21: `targetChip` renders `role: conductor @ home` and the client types declare the new fields
  *The 11 `cron-list-model` tests passed, including the foreign chip. `tsc --noEmit` passed with both optional fields.*
- [x] A-019 R22: The `cron_add` row has `target_server` after `session`, builds `--target-server <name>`, and exposes no respawn
  *`TestCronAddTargetServerRow`, `TestInputSchemaCronTargetServer` and `TestBuildArgvCronTargetServer` cover order, validation, argv and the allowed absence policies.*
- [x] A-020 R23: The cron spec, the MCP spec and both copies of the cron skill topic describe the feature, and the two skill copies are identical
  *The cron spec documents delivery to custom roles. The site and embedded skill topics match byte for byte and describe both the required respawn argv and the absent raw-pane outcome.*
- [x] A-021 R24: Both demo files exist and `just demo cron-target-server` passes on the CLI lane and on both web viewports
  *The CLI transcript contains the foreign pane, both exit-2 errors, `no-deliverer` and `notified-absent`. Desktop and mobile both observed submitted output on the second server. The first CLI run selected a tmux shim that could not find its binary. The full `just demo cron-target-server` rerun passed with the installed tmux first on PATH and a private socket directory.*
  *Review: the earlier recordings predated the final rework edits, so the demo was rerun on the final tree with linuxbrew tmux first on PATH. The CLI transcript has no `tmux guard` lines. It shows `%0` resolved with `target_server`, both exit-2 usage errors, `notified-absent` after the target server is killed, and `no server running` for that socket. Desktop passed in 30.4 s and mobile in 28.9 s.*

### Behavioral Correctness

- [x] A-022 R1: Log lines, entry YAML, CLI output and API JSON of a local entry are unchanged (existing tests pass without edits to their expected values, apart from the new always-present `target_server: ""` in `list --json` and the role resolution R25 states)
  *The scoped suites passed. R25 accounts for the local custom-role change at `internal/cron/facts.go:201`. The local log, storage and receipt tests retain their expected values.*
- [x] A-023 R8: A foreign target pane id that collides with a local pane does not hide that local pane's state change
  *`TestEvaluateWakeIncludesPaneIDThatMatchesForeignTarget` observes the entry-server transition when both panes have the same ID.*
- [x] A-024 R10: A plan-done fire delivered to another server still prints `server=<entry server>` in its event line
  *`TestEngineDelivererForeignTarget` checks `server=live1` in the payload sent on `home`.*

### Scenario Coverage

- [x] A-025 R5: A test pins "zero tmux commands at a dead target server" on the fake seam
  *`TestGatherFactsForeignTargets` explicitly asserts `fk.callsFor("gone") == 0`.*
- [x] A-026 R12: A tick test shows the exec seam receiving the target server in place of `{server}`
  *`TestTickAbsentForeignTargets` checks the exact argv passed to the exec seam on a dead foreign server.*
- [x] A-027 R13: Tick tests cover the live and the not-live branch of the session respawn
  *`TestTickAbsentForeignTargets` exercises both live and dead session targets and checks the diagnostic and notification on the dead branch.*
- [x] A-028 R15: A tick test shows a local `%N` budget not capping a foreign `%N`
  *`TestTickRateCapUsesTargetServerAndPane` delivers to a foreign pane after the local pane with the same ID has used its full budget.*
- [x] A-029 R16: GC tests cover the expiring session entry and the surviving role entry with a gone target server
  *`TestTickOrphanGC` covers an expired session, a pinned session and a surviving role with the foreign server gone.*

### Edge Cases & Error Handling

- [x] A-030 R2: A hand-edited entry whose `target.server` equals its own slug behaves as a local entry (no `target_server` on its lines, local resolution)
  *An explicit same-server value resolves locally through `ServerOr`. `ForeignServer` yields an empty value for fire logs and receipts. CLI and HTTP edit tests also verify the hand-edited value survives a rename on disk.*
- [x] A-031 R7: A failed live-set fetch in `GatherFactsLive` makes foreign entries unresolved without touching their servers
  *`TestGatherFactsLiveDiscoversOnlyForForeignTargets` injects a discovery error with partial results and checks that neither foreign server is touched.*
- [x] A-032 R17: `--target-server` equal to the entry server is accepted and stored as local
  *`TestCronAddTargetServer` checks the local add receipt and persisted target for `--target-server work -L work`.*

- [x] A-041 R26: A foreign-target entry with role `operator` and payload `operator tick` is neither muted by loop seeding nor removed by the legacy sweep, and a test pins both
  *`TestSeedOperatorLoopKeepsForeignOperatorTickUnmuted` preserves the pinned foreign entry. `TestTickSweepsMutedLegacyEntries` preserves a muted foreign entry and records exactly one legacy expiry, for the explicit local target. Both passed.*
- [x] A-042 R2: The CLI edit receipt and the HTTP edit and create responses render a hand-edited same-server target as local, through the same projection the list uses
  *CLI add, list and edit use `ForeignServer` for the displayed target. HTTP list, create and edit all pass the entry slug to `cronEntryToJSON`. The focused receipt tests passed for local and foreign targets.*
- [x] A-043 R25: A local role target with an untyped role resolves through real parsed window lines, `WindowInfo.Role` is unchanged, and the spec states the behaviour
  *With a 52-character `TMPDIR`, `TestGatherFactsLocalStoredRole` resolved the local `reviewer` target to the pane reported by tmux and verified that the parsed window's typed `Role` was empty. `docs/specs/cron.md:391` states the effect on existing entries.*
- [x] A-044 R7: `GET /api/cron` fact gathering is bounded by one 5-second deadline, and a test with a slow foreign lookup pins it
  *`api/cron.go:271` starts one five-second context before fact gathering. `TestCronListBoundsForeignLookup` returned HTTP 200 in 5.001 seconds, retained the earlier resolved target and marked the slow and subsequent targets unresolved.*
- [x] A-045 R23: Both copies of the cron skill topic state the respawn-argv rule for role and pane targets and the raw-pane degrade
  *`cmp` confirmed both skill topics match. Line 104 describes the add-time argv requirement for role and pane targets and the notify fallback for an absent raw pane even when argv is present.*

### Code Quality

- [x] A-033 Pattern consistency: New code follows the naming, comment and seam patterns of `internal/cron` and `cmd/rk`
  *The added resolution, notification and CLI code follows the surrounding naming and seam conventions. `just lint` reported zero issues.*
- [x] A-034 No unnecessary duplication: The server choice lives in one helper; existing utilities (`cron.ValidSlug`, `cronAddValidateEnum`, the summary helpers) are reused
  *`Target.ForeignServer` in `internal/cron/schema.go:145` delegates to `ServerOr` and supplies storage, CLI and HTTP rendering, log stamping and the rate-cap key. The previous fire-log helper and per-list normalization branches are gone.*
- [x] A-035 Subprocess rules: No new tmux command construction outside `internal/tmux`, no shell strings, every exec under a context with a timeout
  *The production changes use the existing tmux, injection and bounded respawn calls. The demo's direct CLI spawn uses an argv array and a five-second timeout.*
- [x] A-036 Comments: New comments state constraints the code cannot show, with no narration, change ids or PR numbers
  *The `StoredRole` comment explains why cron needs the raw option and why the sidebar needs the typed role. The `ForeignServer` comment documents the representation of local targets.*
- [x] A-037 Function size: `tickServer` and `GatherFacts` do not grow a new god-function branch; extracted helpers are focused
  *The rework keeps enumeration and resolution in the existing helpers. The tick uses the shared projection for logging and rate limiting.*
- [x] A-038 Tests: New behaviour is covered by tests beside the code, and no existing test's expectation was changed to fit the implementation except where this plan changes the contract
  *The legacy cleanup and same-server receipt tests passed in the prior review. `TestGatherFactsLocalStoredRole` passed uncached with a 52-character `TMPDIR`. Its tmux socket now lives under a private directory created in `/tmp` and removed after server shutdown. The role assertions are unchanged.*
- [x] A-039 Demo intent comments: The web demo spec opens with a file-header comment covering shared setup and each `test()` carries a Proves/Steps block
  *The web demo starts with the shared setup and teardown description and its test carries a Proves/Steps block at `app/frontend/tests/demo/cron-target-server.demo.ts:55`.*

### Security

- [x] A-040 R1: A target server name can only reach a tmux `-L` argument or a path after passing `cron.ValidSlug`, on the CLI, the HTTP create route and the entry-file load
  *`runCronAdd` validates the flag before capture, HTTP create uses `cron.Add`, and file loading runs `validateDelivery`. The CLI, HTTP and YAML tests reject `bad/name`.*

## Notes

- Check items as you review: `- [x]`
- All acceptance items must pass before `/fab-continue` (hydrate)
- If an item is not applicable, mark checked and prefix with **N/A**: `- [x] A-NNN **N/A**: {reason}`

## Deletion Candidates

- None — this change adds new functionality without making existing code redundant. `RespawnArgv(e, server)` was replaced in place by `RespawnArgv(fire)` and the per-kind resolution in `GatherFacts` was moved, not duplicated, into `resolveTargetPane`; no caller of the old shapes remains.

## Deferred Findings

- scope — `app/backend/internal/cron/facts.go:140` — A foreign target server is enumerated once per entry server per tick (R6 chose per-call), and every entry server shares the one 60 s tick context (`internal/cron/ticker.go:26`). When K workspaces subscribe to a Conductor on one tmux server and that server is wedged, each tick pays about (K+1) × the 10 s `ListSessions` timeout. With K ≥ 5 the tick context expires, so later servers in the sweep have live targets marked unresolved and log absent dispositions. A tick-wide memo of per-server enumeration results, or skipping a server for the rest of the tick after it times out, would bound the cost to one timeout.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Confident | The delivery server is a method on `Fire`, with the rule in one helper on `Target` | Existing tests build `Fire` literals; a field would default to empty everywhere | S:50 R:90 A:85 D:75 |
| 2 | Confident | The live set reaches `GatherFacts` as a parameter (a predicate or a set); the exact signature is the implementer's choice | The tick already has the set; the API has to fetch it lazily | S:50 R:90 A:80 D:65 |
| 3 | Confident | The foreign notify body reads `target absent on <target server> (entry on <entry server>)` | The intake gives this wording as an example; the push text is not a parsed contract | S:60 R:95 A:75 D:70 |
| 4 | Confident | A session-resume degrade on a dead target server reuses the notify path with a new diagnostic reason | The intake names the `respawn-uncommanded` precedent | S:60 R:90 A:80 D:70 |
| 5 | Confident | `target_server` is stamped where the tick stamps one-shot fields, on fire lines only; `missed`, `rescheduled`, `expired-orphan` and loop lines do not carry it | Those lines are schedule history or have no target | S:50 R:90 A:80 D:70 |
| 6 | Tentative | The CLI demo can run without the web lane through a `--cli-only` style flag; if no such flag exists the full recipe is used | `scripts/demo.sh` has `--desktop-only` / `--mobile-only`; a CLI-only switch was not confirmed | S:30 R:95 A:50 D:50 |
| 7 | Confident | Scoped `go test` on the four touched packages is the working loop, and the full `just test-backend` is left to the review and ship stages | The full suite takes 8–10 minutes on this machine and is load-flaky in untouched packages | S:55 R:95 A:80 D:70 |

7 assumptions (0 certain, 6 confident, 1 tentative).
