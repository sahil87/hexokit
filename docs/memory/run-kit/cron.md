---
type: memory
description: "Server-scoped cron intent, CLI and HTTP mutations, every, backoff, cron and one-shot evaluation, delivery receipts, and durable plan-done events and subscriptions. Covers catch-up, agent-state wakes, mute leases, cross-server tmux targets, delivery policies, idle-based role restarts, orphan expiry, circuit breakers, and the daemon operator-loop entry, idle-floor rechecks, and state reader."
---
# Cron

**Domain**: run-kit

## Overview

`internal/cron` (app/backend/internal/cron) is the server-scoped scheduling substrate from the cron spec (`docs/specs/cron.md`): durable cron entries in one intent file per tmux server, a stateless pure evaluator, an append-only delivery log, a tick driver, an injection-engine deliverer, and the daemon ticker goroutine that invokes ticks. The agent-facing surfaces are the `rk cron` CLI family below and the HTTP API (§ HTTP API). The clock's web UI is the quake terminal's segment strip — `Terminal | Tasks | Activity | Cron` — on both form factors (the desktop quake drawer — where the Cron segment renders whenever a server resolves, operator or not — and the mobile operator route; a mobile server with no operator window carries its registry in the tmux Server page's Cron section instead, [ui/routes-and-shell](/run-kit/ui/routes-and-shell.md) § Server Page WATCHED Zone): the one `Cron` segment stacks the registry (every entry with the API's live derived columns, sorted soonest-first, mute-with-lease / pin / edit / delete actions on the entry detail sheet, a `+ New entry` affordance) over the delivery history (the operator loop's own rows hidden behind a `show loop` toggle — the loop's view is Activity) — both pure projections over `GET /api/cron` and the payload's `monitored*`/`operatorStale`/`operatorLastTickAt` fields, documented in [ui/cron-console-tabs](/run-kit/ui/cron-console-tabs.md); the status-bar `◷` clock chip (opening `Cron`) and the palette's `Operator: Show cron` are the glance entry points ([ui/status-signals](/run-kit/ui/status-signals.md) § Status Bar) (hcon). The strip's Activity segment is the operator loop's read view ([operator-loop](/run-kit/operator-loop.md) § Activity), and its Tasks segment renders the operator's whole tracked list — worker rows (pane-bearing items) plus item rows (pane-less notes, queued changes, probes, tasks; done items dimmed) — through the shared `WatchedTable` component (entry points `Operator: Show tasks` and mobile `?tab=tasks`), and the tmux Server page's WATCHED zone is the workers-only fleet view ([ui/quake-terminal](/run-kit/ui/quake-terminal.md), [ui/routes-and-shell](/run-kit/ui/routes-and-shell.md) § Server Page WATCHED Zone) (2281). The sidebar's watched underbar + `opr` register and the cron palette actions (`Cron: new entry` / `mute…` / `pin…` / `delete…`) ride the same projection ([ui/sidebar](/run-kit/ui/sidebar.md), [ui/keyboard-and-palette](/run-kit/ui/keyboard-and-palette.md)). The Tasks segment's Needs-you band surfaces waiting prompts and escalations, including the requested action and any diagnosis carried in the latest note on `operatorTracked`. See [Quake Terminal](/run-kit/ui/quake-terminal.md). The spec records the agents-tile dashboard design as superseded (a tab-scoped tile for a server-scoped fact; the `agents` surface kind is not reserved — `SURFACE_KINDS` is `tty · web · code · gui`).

The entry server owns the schedule. Its target can resolve and receive deliveries on another tmux server on the same machine.

The operator is one consumer of the shared cron scheduler. The entry's `muted` flag or `muted_until` lease controls whether its schedule is enabled. The evaluator checks each schedule against its delivery history. Operator state feeds the watchlist projection (§ External Contracts) (upt2). The tick also uses the existence of rk's operator state file to seed the target-less operator-loop entry (§ Operator Loop Entry).

## CLI: the `rk cron` Family

The `rk cron` cobra family (`app/backend/cmd/rk/cron.go` + per-verb files, the `rk mux` layout) is the agent-facing mutation and invocation surface over the library:

| Verb | Behavior |
|---|---|
| `add <prompt>` | Records one entry via `cron.Add`; exactly one schedule flag — `--every <dur>`, `--idle-every <dur>` (sugar for a flat backoff ladder, min = max), bare `--backoff`, `--cron "<expr>"`, `--in <duration>`, `--at <time>`, or `--once --wake-on plan-done --group <name>`; creator and default target auto-captured inside a pane (the role → session → pane ladder), or an explicit `--role`/`--session`/`--pane` flag with optional `--target-server`; repeatable `--respawn <arg>` carries the caller-supplied respawn argv (§ Caller-Supplied Respawn); `--fresh-after <dur>` sets the idle restart threshold for an eligible one-shot; `--wake-on <event>` with `--wake-scope`/`--wake-debounce` builds the `wake_on` block; `--json` prints the envelope receipt `{"id","name","schedule","target"}` — exactly the four fields the human line prints, as the same strings (`schedule` via `cronScheduleSummary`, `target` via `cronTargetSummary`) (260911-fr5t-cli-spawn-and-steer-receipts) |
| `edit <id>` | Replaces one entry's schedule / `deliver` / name / `if_absent` / respawn argv / `fresh_after` / `wake_on` block in place via `cron.Edit` (§ In-Place Edit) — each flag given replaces that field, omitted fields keep their values; the six timed or repeating schedule flags are mutually exclusive via the shared `cronScheduleFromFlags` parser (zero schedule flags keeps the schedule); target and creator are immutable; a schedule or deliver change appends one `rescheduled` log line (the anchor reset) — edits limited to `wake_on` or `fresh_after` append none; unknown id ⇒ `no entry <id>`, exit 1 (9aup) |
| `list [--json]` | One row per entry — id, name, schedule summary, target, deliver, flags, last-fired — or the same records under `result` in the standard rk JSON envelope (`{"ok":true,"result":[…]}`, failures `{"ok":false,"error":{…}}`; the convention and its `ok`-mirrors-exit-code rule live in [architecture/cli](/run-kit/architecture/cli.md)) (260911-ehm2-cli-json-read-verbs). Each record's `schedule` is a structured object and the record carries the intent fields `wake_on`, `if_absent`, `respawn`, `fresh_after` (plus `schedule_summary`, the table's rendering) |
| `rm <id>` | Removes one entry via `cron.Remove`; `--json` prints the receipt `{"id","removed":true}` (260911-fr5t-cli-spawn-and-steer-receipts) |
| `mute <id> [--for <dur>] [--off]` / `pin <id> [--off]` | Set (bare) or unset (`--off`) the flag via `cron.SetMuted` / `cron.SetPinned`; `mute --for <dur>` leases the mute until now+dur via `cron.SetMuteLease`; `mute --json` prints the receipt `{"id","muted","until"?}` — `until` present only on the `--for` lease (the same RFC3339 string the human line prints), `muted:false` on `--off` (260911-fr5t-cli-spawn-and-steer-receipts) |
| `tick` | One `cron.Tick` sweep across every live server with zero-value `Deps` |

**The prompt is text for an agent, never a command** — the positional is `<prompt>` in usage and help (the on-disk schema key stays `payload`, unchanged); the `add` Long and the `cron` parent Long both state it, and the parent opens with "This is not a system cron: nothing is executed": at fire time rk types the prompt into the target agent's chat through the injection engine and presses Enter, exactly as if a person had typed it; it is never run as a command (to run a command, ask the agent to run it) (upt2). The parent Long closes with the agent-briefing pointer `Agent briefing: `run-kit skill cron`.` (hcon)

**Server resolution** follows the `rk mux` order: an explicit `-L/--server` wins, else the caller's own server derived from the original `$TMUX` socket basename (`tmux.OriginalTMUX`), else `default`. The resolved name is the cron file slug, validated by `cron.ValidSlug` before any path is built. `tick` takes no `-L` and rejects an explicitly-set one with a usage error — the sweep is all-live-servers by design.

**The add-flag ↔ schema mapping**: `--every` carries a positive Go duration into `schedule.interval`; `--idle-every <dur>` is input-side sugar for a FLAT backoff ladder — it writes `schedule: {kind: backoff, min: <dur>, max: <dur>}` with no schema or evaluator change, and renderers keep showing the on-disk truth (`backoff 3m→3m`); bare `--backoff` builds `{kind: backoff, min: 60s, max: 30m}` with `--min`/`--max` refining it (a usage error without `--backoff`, and so with `--idle-every`) — the ladder is keyed on the target pane's idle epoch and there is no anchor field (§ Entry Schema); `--cron "<expr>"` carries a 5-field expression in the daemon's local time, validated at add time via `robfig/cron/v3`'s `ParseStandard` (a non-parsing expression fails the add; the CLI's field-count pre-check fires first as a friendlier usage error); `--catch-up once` — a usage error without `--cron` or with any other value — opts the entry into one late fire after a gap (§ The Stateless Evaluator). `--in <duration>` adds a positive Go duration to the current time. `--at <time>` takes a future RFC 3339 timestamp with two-digit clock fields and a `Z` or numeric offset within a day. Both store `schedule: {kind: once, at: <unix seconds>}`. Bare `--once` stores an untimed `{kind: once}` and requires the plan trigger and group described below. The shared `cronScheduleFromFlags` parser requires one of the seven schedule flags on `add`. It accepts zero schedule flags on `edit` to keep the schedule. `--deliver`/`--if-absent` are validated against the schema's closed sets at parse time (enforced at fire time by the deliverer and the tick driver). A one-shot added without `--deliver` stores `when-idle` through `cron.Add`. The CLI defaults repeating entries to `immediate`; `--name` defaults to the payload truncated to 40 runes; `--pinned` sets the flag. Success prints the assigned id and a one-line entry summary on stdout — or, under `--json`, exactly one envelope document whose `result` is `{id, name, schedule, target}`, the four fields the human line prints as the same strings (`cronScheduleSummary`/`cronTargetSummary`); a failing RunE gets its `{"ok":false}` envelope from `execute()`'s central writer. (260911-fr5t-cli-spawn-and-steer-receipts)

**`--respawn` (repeatable)** — a pflag `StringArrayVar`: one argv element per occurrence, passed exactly as typed (no splitting, no quoting rules — a path with spaces survives); an empty `--respawn` set normalizes to nil so `respawn:` stays omitted on disk. Usage-error matrix (via `cron.ValidateRespawnIntent`, shared with the API): `--respawn` without `--if-absent respawn` is an error; `--if-absent respawn` without `--respawn` is an error for role and pane targets (no default exists for them) and allowed for session targets (the resume default, § Session-Target Respawn). The add and family help and the flag description define `{server}` as the server the target lives on.

**`--fresh-after <dur>`** sets `fresh_after` on a timed or plan-done one-shot with a role target and `--if-absent respawn` with a command. Add requires a positive Go duration. Edit replaces the threshold and accepts `--fresh-after 0` to clear it. A switch to a non-respawn policy clears both the threshold and the argv (§ In-Place Edit). Invalid combinations are usage errors. The help documents `1h` as a match for Claude Code's prompt-cache lifetime.

**Agent-state wake flags** apply to repeating entries. Both verbs use `cronWakeOnFromFlags` for `--wake-on agent-state-change`, with `--wake-scope server` and `--wake-debounce 60s` as defaults. Only the `server` scope and nonnegative debounce are valid. The helper uses explicit flag presence to reject either knob without the trigger, including an explicitly passed default. On edit, supplying an agent-state trigger replaces the whole block and fills omitted knobs with defaults. `--wake-on none` or its alias `off` clears the block on edit. These clear values reject knobs. A wake-only edit appends no `rescheduled` line.

**Plan subscriptions** use `rk cron add "review the plan PRs" --once --wake-on plan-done --group auth --role operator`. The group must pass tmux's `ValidateGroupName`, including its reserved `_rk-` prefix rule. `--group` requires the plan trigger, which rejects both agent-state knobs. Timed one-shots (`--in` or `--at`) reject a wake trigger. Invalid combinations exit 2 before any write. The add receipt and list render `once on plan-done auth`.

Edit can change a subscription's name or delivery and absence policies. To replace its schedule, clear the trigger and pass a replacement in the same command, for example `rk cron edit <id> --wake-on none --in 20m`. Clearing alone points to `rk cron rm`. Subscription creation is an add operation.

**Creator auto-capture and the default target**: inside a tmux pane, `add` stores `created_by: {pane: $TMUX_PANE, at: now}` and fills `session` with the caller pane's parsed `@rk_pane_agent_session` ref whenever one is stamped — regardless of the target kind the ladder or the flags select. The default target follows the role → session → pane ladder: `{kind: role, role: <value>}` when the caller's own window carries ANY non-empty `@rk_win_role` (resolved via `tmux.WindowIDForPane` + `tmux.GetWindowOption` with `tmux.RoleOption`); else `{kind: session, session: <ref>}` when the caller pane carries a parseable session ref (the `cronPaneSessionFn` seam over `tmux.GetPaneOption` + `tmux.ParseAgentSessionRef`); else `{kind: pane, pane: $TMUX_PANE}`. A failed option read degrades to the next rung with a stderr note, never aborts and never guesses. Explicit `--role <role>` / `--session <ref>` / `--pane %N` (the three target flags mutually exclusive; `--role` accepts any non-empty whitespace-free value — a role string is a tmux option discriminator other verbs read back — `--session` validated against `tmux.ValidAgentSessionRef`, `--pane` against `tmux.ValidPaneID`) override auto-capture; outside tmux an explicit target flag is required.

**`--target-server <name>`** selects the tmux server for an explicit `--role`, `--session`, or `--pane` target. For example, `rk cron add "Review the auth plan PRs" --in 20m --role conductor --target-server home -L work` stores the timer on `work` and resolves `conductor` on `home`. The flag value must match `^[A-Za-z0-9_-]+$`. A missing explicit target or an invalid value exits 2 before auto-capture or writing. Adding the entry requires no probe of the named target server.

The add and edit receipts and list TARGET column render a foreign target as `<kind>:<value>@<server>`, for example `role:conductor@home`. Local summaries omit the suffix. The foreign server appears inside the existing `target` string of the four-field add receipt.

**`list` is disk-derived only**: entry file + delivery log, zero tmux commands — a tmux probe against a dead socket would resurrect the server, and next-fire/rung/orphan derivations need live facts, derived behind the HTTP API instead (§ HTTP API). The FLAGS column renders `muted(<remaining>)` for a live lease (e.g. `muted(4m)`, via `cronDurationShort`), `muted` for the indefinite flag, `pinned`, and `fresh(<short duration>)` for a configured threshold, comma-joined. Under `--json` each record reports the EFFECTIVE `muted` (flag OR live lease) plus `muted_until` (snake_case, `omitempty` — emitted only while the lease is live, matching the record's existing snake_case keys), and additionally carries the raw log-derived orphan-streak fields `orphaned_since`/`expires_at` (§ Orphan TTL GC) — raw because the zero-tmux invariant bans resolution probes, so the API remains the live-gated surface. An absent or empty file is an empty listing (`{"ok":true,"result":[]}` under `--json`) with exit 0; load diagnostics print to stderr without failing the listing.

**`--json` intent fields are structured and keyed like the entry file** (`cronListRecord` + `cronListSchedule`/`cronListWakeOn` in `cron_list.go`, snake_case throughout — the HTTP API's camelCase projection is a separate type by design). The record array nests under `result` in the standard envelope (`sink.Envelope`), so machine consumers read `.result[]` (260911-ehm2-cli-json-read-verbs):

| Key | Shape | Presence |
|---|---|---|
| `schedule` | `{kind, interval?, min?, max?, expr?, catch_up?, at?}` — `kind` always; the parameters `omitempty`, so each kind carries only its own (`every` → `interval`; `backoff` → `min`/`max`; `cron` → `expr` + `catch_up`; timed `once` → `at` in Unix seconds, plan subscription `once` → kind only). Durations are `time.Duration.String()` (`"1m0s"`, `"30m0s"`), the same encoding as `GET /api/cron`; an unset duration is omitted, never `"0s"` | always |
| `schedule_summary` | the table's SCHEDULE rendering (`cronScheduleSummary`: `every 1h` / `backoff 1m→30m` / `cron <expr> (catch-up once)` / `once <RFC 3339>` / `once on plan-done <group>`) | always — **deprecated on arrival, kept for one release** (through the release after r5ao ships), then removed |
| `wake_on` | `{event, scope?, debounce?, group?}` when the entry has a block; JSON `null` when it does not — never omitted | always |
| `if_absent` | the stored string verbatim; `""` when unset (the raw intent, never the evaluator's effective default — `deliver` is emitted the same way) | always |
| `respawn` | the stored argv verbatim, `{server}` placeholder unsubstituted; `[]` when unset — never `null` | always |
| `fresh_after` | Duration string such as `"1h0m0s"`, or `""` when unset | always |
| `target` | `role:<r>`, `session:<id>`, or `pane:%N`, with `@<server>` for a foreign target. The loop entry reads `operator loop`. | always |
| `target_server` | foreign target server, or `""` for a local or target-less entry | always |

Everything else on the record (`id`, `name`, `deliver`, `pinned`, `muted`, `muted_until`, `last_fired`, `orphaned_since`, `expires_at`) keeps the fixed-key-set rule above — `muted_until` remains the sole `omitempty` scalar (r5ao).

**`tick` is the invoker verb**: it wraps `cron.Tick(ctx, cron.Deps{})` — flock, live-server filter, TMUX scrub, and tolerant load all inherited — under a bounded 60s context. Zero-value `Deps` wires no `Deliverer` (fires record outcome `no-deliverer` while the fire/log/cursor choreography exercises) — the CLI verb is the debug invoker; delivering ticks are the daemon Ticker's (§ Daemon Ticker Invoker), which passes the `EngineDeliverer`. A held lock exits 0 quietly with no output; otherwise stdout carries a one-line summary — servers swept, fires, diagnostics count. Real errors (dir resolution, lock creation) exit non-zero via RunE.

## HTTP API

The cron HTTP surface (`app/backend/api/cron.go`, registered beside the other resource routes in `api/router.go`) is a thin JSON translation layer over `internal/cron` — all schedule math stays in the library (`DeriveEntry` calls `JoinAnchor`/`Ladder.NextFire`/`everyAnchor`/`LastDelivery`), the handlers never reimplement it. The wire shape is camelCase (the on-disk YAML's snake_case never crosses the HTTP edge); the server resolves via `serverFromRequest` (`?server=`).

| Route | Behavior |
|---|---|
| `GET /api/cron` | Every entry's intent fields plus the derived facts `lastFired` (unix seconds, 0 = never), `nextFire` (omitted when unknowable), `rung`, `orphaned`, `orphanedSince`/`expiresAt` (`omitempty`, zero unless orphaned — § Orphan TTL GC) — `{"entries": [...]}`. A timed one-shot carries `schedule.at` in Unix seconds. A plan subscription carries `wakeOn: {event: "plan-done", group: "<name>"}` and omits both `schedule.at` and `nextFire`. The sibling `deliveries` array contains the newest delivery-log lines (the log is chronological, so the tail is newest) projected most-recent-first via `cronDeliveriesToJSON` off the log `handleCronList` already loads (`cron.ReadLog` ≡ read + `ParseLog` — no second disk read), capped at `maxCronDeliveries` (50, named constant), each `{ts, entry, name, target, targetServer?, reason, outcome, late?, event?, run?, runLog?, transcript?}` — `run` is the operator-loop run id on a transcribed line, and `runLog` (the absolute `<run-id>.log` path) and `transcript` are filled only while that run's record still exists on disk (read once per request through the `Server.cronRunsDirFn` seam; records prune to the newest 50) — with `name` from the live entry when present and the log line's stored name otherwise. `event` is the triggering event ID on a subscription receipt. `late` is the positive elapsed time in whole seconds from the timer deadline or the event append. `muted` reports the EFFECTIVE state (`Entry.EffectivelyMuted(s.now())` — stored flag OR unexpired lease), so every consumer (the quake terminal Cron segment's registry dimming, the entry detail sheet, the palette) stays correct without knowing about leases; `mutedUntil` (unix seconds, `omitempty`) is the additive lease fact, emitted only while the lease is live — an expired lease is indistinguishable from no lease on the wire (`cronEntryToJSON` takes `now` for both). `respawn` echoes the entry's argv (`omitempty`) and `freshAfter` is a Go duration string omitted when unset. A loop entry carries `run: "operator-loop"` (`omitempty`) with an empty target and no payload; the schedule shape is `{kind, interval?, min?, max?, expr?, catchUp?, at?}` with no `anchor` key. A live-server endpoint (unlike `rk cron list`): it gathers resolved-target facts via the `Server.cronFactsFn` seam (production wires `cron.GatherFactsLive`; nil on the test router), so backoff next-fire/rung and the orphaned flag reflect live facts. For a loop entry the handler joins `LoopWindows` with the operator ledger through `operatorloop.IdleRecheck` and passes the crossing to `DeriveEntry`. An absent/empty entry file or log yields `{"entries": [], "deliveries": []}` at 200, never 404; corrupt-entry diagnostics are logged server-side (`slog`), never surfaced |
| `POST /api/cron/create` | Body mirrors the `rk cron add` schema fields (name, schedule kind+params including `catchUp`, target kind+params including optional `target.server`, payload, deliver, ifAbsent, `respawn`, `freshAfter`, pinned). `created_by.at` is set to the current time to anchor `every` schedules before the first delivery. Validates and persists via `cron.Add`. Entry-lock timeout returns 409. Other `Add` errors return 400 with the underlying text, including the `cron.ValidateRespawnIntent` check for role or pane targets with `ifAbsent: respawn` and no `respawn` argv. Invalid `freshAfter` durations or entry combinations return 400. Success returns 201 with the created entry and its assigned 4-char id. |
| `POST /api/cron/delete` | `{"id": "<4char>"}` → `cron.Remove`. Unknown id returns 404, entry-lock timeout returns 409, and other store errors return 500. Success returns 200 `{"ok": true}`. |
| `POST /api/cron/mute` | `{"id": "<4char>", "muted": <bool>, "for"?: "<Go duration>"}` → `cron.SetMuted` / `cron.SetMuteLease`. `muted:true` without `for` sets the indefinite flag and clears the lease. With a positive `for`, it leases the mute until now+`for` through `cron.SetMuteLease`, the same helper as `mute --for`. `muted:false` clears both. An unparsable or non-positive `for` returns 400, unknown id returns 404, entry-lock timeout returns 409, and other store errors return 500. Success returns 200 `{"ok": true}`. (hcon) |
| `POST /api/cron/pin` | `{"id": "<4char>", "pinned": <bool>}` → `cron.SetPinned`. Unknown id returns 404, entry-lock timeout returns 409, and other store errors return 500. Success returns 200 `{"ok": true}`. |
| `POST /api/cron/edit` | `{"id": "<4char>", schedule?, deliver?, name?, ifAbsent?, respawn?, freshAfter?}` uses present-key partial merge (Constitution IX). `schedule` replaces the whole schedule. `respawn: []` clears the argv. `freshAfter: ""` or `"0s"` clears the idle threshold. `cron.Edit` clears both fields when the absent-target policy switches to a non-respawn value (§ In-Place Edit). The handler decodes pointer fields over a raw key map. It returns 400 for `target`, `createdBy`, `muted`, or `pinned` and names the immutable field or the route that sets the flag. Enum and duration checks precede `cron.Edit` (§ In-Place Edit). An unknown id returns 404 with `cron entry not found`, merged-entry validation failure (`EntryValidationError`) returns 400, and either lock timeout (`ErrEntriesBusy` or `ErrEditContention`) returns 409. Other store errors return 500. Success wakes SSE and returns 200 with the updated entry in the `create` response shape. (9aup, b0nz) |

The request's server selects the entry file and delivery history. List, create, and edit emit `target.server` only for a foreign target. Each delivery's optional `targetServer` comes from the logged `target_server`. Editing preserves the entire target, including its server.

Create and edit share the timed one-shot schedule parser. Use the CLI or MCP to create a plan subscription. HTTP edits to an existing subscription can update fields such as name and deliver while omitting the schedule. A request that supplies a `once` schedule requires exactly one of `at` (future Unix seconds as a JSON integer) and `in` (a positive Go duration string resolved against the server clock). Explicit `null` counts as a present key and is invalid as a value. Both keys, neither key, any invalid value, or either key on another kind returns 400. Timed one-shot responses carry the resolved `schedule.at`. Creation defaults an empty one-shot delivery policy to `when-idle`.

Each mutation route uses `writeCronMutationError` for `ErrEntriesBusy` and returns HTTP 409 with `cron entries busy — retry`. (b0nz)

Every mutation wakes the SSE hub explicitly on success (`s.initSSEHub(); s.sseHub.wake(server)` — the same wake-after-write pattern as `handleSessionStringOption`): entry-file writes emit no tmux control-mode event, so without the wake the repaint would wait for the safety poll. The CLI's `mute --for` lease mutator cannot wake the hub (as for every `rk cron` verb); the web surfaces catch up on the next sessions-slice broadcast.

**Trust note**: entries can be created over the localhost HTTP API, so the API can make the daemon exec a `respawn` command — but it could already type arbitrary text into an agent's chat (command execution by proxy), so the trust boundary does not move (upt2).

**Per-entry derivation** (`internal/cron/derive.go`): `DeriveEntry(e, log, facts, now) DerivedEntry` computes `{NextFire, HasNextFire, Rung, Orphaned, OrphanedSince, ExpiresAt, LastFired}` per entry from the delivery log plus resolved `TargetFacts`. An `every` next-fire is `everyAnchor(e, log) + interval`; a `backoff` rung/next-fire come from `JoinAnchor(StateEpoch, ScheduleHistory, min, max)` (§ `backoff` and the anchor-join rule — the reschedule-bounded view) — the reported rung is the ladder's + 1 (the upcoming fire's rung) — and are unknowable (`HasNextFire` false) without a resolved anchor epoch, except for a loop entry, whose rung comes from `LoopLadder` and whose next fire can be capped by `TargetFacts.LoopRecheckAt` (§ Operator Loop Entry); a `cron`-kind entry's next-fire is the next occurrence after now via `ParseStandard` + `Schedule.Next` (`Rung` stays 0) — `HasNextFire` holds false only when the expression fails to parse, never a fabricated time. A timed `once` reports its stored `at` as `nextFire` until a receipt spends it. An untimed subscription has no `nextFire`. `Orphaned` is a live per-call snapshot of target resolution (`!facts.Resolved()`, never true for a loop entry), never a persisted expiry state; `OrphanedSince`/`ExpiresAt` are the § Orphan TTL GC derivations (zero unless orphaned; `ExpiresAt` additionally zero for pinned and role entries).

**Watchlist reader** (`internal/cron/watchlist.go`): `ReadOperatorState(path)` tolerantly parses an operator state file — rk's own (primary) or fab's (the pre-adopt fallback), whichever `internal/sessions` selects (§ External Contracts) — into `OperatorState{Items []TrackedItem, LastTickAt}`; `ParseOperatorState(data)` is the bytes-level half. rk's schema is fab's ported `tracked:` list, so one reader serves both files. One parse, two projections. `Items` holds EVERY id-bearing `tracked:` item — pane-less, done, paused, or scope-less — in the list's own order (fab's insertion order, the operator's ledger), each a `TrackedItem{ID, Kind, Notes, Refs, Pane, Repo, Session, Stage, Agent, Branch, Paused, DoneAt, AddedAt, UpdatedAt}`: `Notes []Note{At, By, Text}` from the item's `notes:` list in file order (oldest first; `At` through `parseTickAt`, `By` verbatim `user|run|chat`; a non-list value yields none, a non-map element or an empty `text` is skipped, and the reader enforces no cap of its own — the writer's 50 × 1000-rune caps are `internal/operator`'s), with a `kind: note` item that has no `notes:` list but carries `text` getting ONE synthesized note `{At: updated_at, else added_at; By: user; Text: strings.TrimSpace(text)}` (whitespace-only text yields none — the same rule as `operator.convertItem`, so a fab-sourced drawer shows the notes the item will carry after `rk operator adopt`), `Refs` from `scope.refs` (string elements only, `nil` when absent), `Paused` from `paused == true`, the three timestamps through `parseTickAt` (`null`/absent ⇒ 0; a non-null but unparseable `done_at` decodes to 0 and the item reads as live — the binary writes RFC3339 and nothing else), and a missing or non-map `scope` keeps the item with empty scope fields (a note's scope is `{refs: [...]}`, a task may carry none). `OperatorState.WatchlistEntries()` is the pane join's input: the pane-bearing (`Pane != ""`), not-done (`DoneAt == 0`) subset sorted by ID — `paused` and `kind` never filter — as `[]WatchlistEntry{ChangeID, Pane, Repo, Session, Stage, Agent, Branch, Kind}`. The primary shape is fab-kit ≥ 2.25's top-level `tracked:` list (`parseTrackedItems`); the pre-2.25 `monitored:` map (`parseMonitoredMap`, `Kind` empty, every legacy entry pane-bearing and never done) is read ONLY when the `tracked` key is absent — a one-release dual read; with `tracked` present, even as `[]`, the map is ignored. Malformed items (a non-map element, a missing id) are skipped, never fatal; a non-list `tracked:` yields no items. `Kind` passes through verbatim (`pane` in rk's file, `fab-change` in fab's) and is display-only. Unknown keys ignored, absent/corrupt file ⇒ `(zero, false)`, never an error. The reader writes neither file; rk's is written only by `internal/operator`, and rk never writes fab's — § External Contracts. `DefaultWatchlistStaleThreshold` (15m) is the UI-facing "is the monitoring system dead" window over `last_tick_at` — a display threshold only; nothing in cron gates a fire on it. The sessions-payload projections this reader feeds (the `monitored*` join and `operatorTracked`) are documented in [tmux-sessions](/run-kit/tmux-sessions.md) § Fab-Tier Derivation.

## Entry file transactions

All entry-file writers take the same exclusive flock on the cron directory inode before loading the entries. They retain it through validation and atomic file replacement. This covers CLI and API mutations, operator-loop seeding, legacy sweeping, spent one-shot removal, and orphan expiry across all servers. The tick and edit paths acquire the separate `cron/.lock` before opening an entry transaction. Entry transactions acquire only the directory lock. (b0nz)

`internal/filelock.Exclusive` polls a non-blocking flock every 25 ms up to the caller's deadline. `internal/operator` shares it for the state-file sidecar lock. CLI and API writers wait up to 2 s (`entryLockWait`). On timeout, `openEntries` returns `ErrEntriesBusy` (`cron entries busy — retry`) and leaves the entries untouched. The five mutation routes return HTTP 409, and `rk cron add`, `rm`, `mute`, `pin`, and `edit` exit 1 with the retry message.

The tick waits up to 250 ms (`tickEntryLockWait`) for each seed, sweep, spent one-shot removal, or orphan expiry transaction. On contention it logs at debug level and defers the step for that server without a diagnostic. A busy seed also defers the sweep. A busy one-shot removal or orphan expiry defers the rest of its pass for that server. Later ticks retry eligible work.

## In-Place Edit

`rk cron edit <id>` and `POST /api/cron/edit` are the two surfaces of one helper, `cron.Edit(dir, slug, id, now, apply)` (`internal/cron/edit.go`), so they cannot drift (9aup):

- **The merge** — `cron.Edit` applies changes to a copy in the locked `updateEntry` transaction. It applies the shared respawn field rules before schema and respawn intent validation, then persists via `saveEntries` and `fsatomic`. Validation failure leaves the file untouched and returns `EntryValidationError` (CLI exit 2, HTTP 400). `ID`, `Target`, `CreatedBy`, `Muted`, `MutedUntil`, and `Pinned` are preserved.
- **The flock** — the entry write and the log append happen under the tick flock, which orders the reset relative to a tick's read-evaluate-append. `acquireEditLock` retries this non-blocking flock every 100 ms for up to 2 s. Tick-lock timeout returns `ErrEditContention` (`cron tick in progress — retry`). `updateEntry` opens the nested entry transaction with its own 2 s wait. Entry-lock timeout returns `ErrEntriesBusy` (`cron entries busy — retry`). Both errors surface as CLI exit 1 or HTTP 409. Ordinary add, remove, mute and pin use only the entry transaction.
- **The `rescheduled` log line — the anchor reset.** When the merged `Schedule` or `Deliver` differs from the stored one, `Edit` appends `LogLine{TS: now, Entry: id, Reason: "edit", Outcome: "rescheduled"}` (no `Target`). Name-, `if_absent`-, `respawn`-, `wake_on`-, and `fresh_after`-only edits, and no-op edits (merged schedule and deliver equal the stored values), append nothing. The line is schedule history, like `missed`: `every`/`cron` count from the edit (their anchor is `LastDelivery`, outcome-agnostic), a backoff streak is cut (§ `backoff` and the anchor-join rule — `ScheduleHistory`), `OrphanedSince` skips it (§ Orphan TTL GC), it never counts toward the rate cap (§ Circuit Breakers), and the wake cursor is untouched. `LAST-FIRED` / `lastFired` (both `LastDelivery`) show the edit time until the next outcome — the same precedent `missed`/`skipped-absent`/`rate-capped` set.
- **One-shot edits** preserve the delivery policy unless the caller supplies a replacement. Use `--wake-on none` in the same CLI edit to clear a repeating entry's wake trigger when converting it with `--in` or `--at`.
- **Field semantics** — each flag/key given REPLACES that field; omitted fields keep their values. The six timed or repeating schedule flags are mutually exclusive via the shared `cronScheduleFromFlags` parser: zero schedule flags keeps the stored schedule; more than one is the exactly-one usage error; `--min`/`--max` without `--backoff` is a usage error even when the stored schedule is a backoff (a refinement is spelled `--backoff --min …` and replaces the whole ladder, 60s/30m defaults for the knob not given). `--respawn` replaces the whole argv. `--fresh-after` replaces the idle threshold. `--wake-on <event>` replaces the whole `wake_on` block (the `server`/`60s` defaults fill the knob not given); `--wake-on none` (alias `off`) clears it. **Target and creator are immutable** — `--role`/`--session`/`--pane` are not defined on the verb (a target flag fails as an unknown flag, exit 2) and the route rejects the `target`/`createdBy` keys with 400; mute/pin keep their own verbs/routes. A bare `edit <id>` is the usage error `nothing to edit — pass a schedule flag, --deliver, --name, --if-absent, --respawn, --fresh-after, or --wake-on`.
- **Respawn field rules** — `cron.Edit` owns cleanup for both callers. A switch to a non-respawn `if_absent` policy clears `respawn` and `fresh_after`, including values supplied in that edit. With an unchanged non-respawn policy, a new argv or a nonzero threshold fails validation. The CLI adds a `--fresh-after 0` hint on a fresh-intent error when a threshold is already stored.
- **CLI output** — one stdout data line `edited <id> <name> [<schedule summary> -> <target summary>]` via `cronScheduleSummary`/`cronTargetSummary`; the `rescheduled` append is not separately announced. Unknown id ⇒ `no entry <id>`, exit 1 (the `rm`/`mute`/`pin` shape).
- **Owner tuning** — `edit` is also how the operator entry's owner tunes it: fab's clock reconcile applies its derived schedule and deliver policy through `rk cron edit` (§ External Contracts), and a user's `rk cron edit <op-id> --idle-every 3m` turns the operator tick into an idle reminder; nothing in rk re-seeds or rewrites the entry, so an edit survives every later `rk operator` launch.

## State Files

All cron state lives under `${XDG_STATE_HOME:-~/.local/state}/hexokit/cron/` (`DefaultDir`, resolved through `internal/apphome` — the `hexokit` state dir when it exists, else the legacy `run-kit` state dir when it exists, else the `hexokit` dir; XDG-honoring with the `~/.local/state` fallback; dir 0700, files 0600). For one release the legacy `$XDG_STATE_HOME/run-kit/cron/` tree stays active through that dual-read rule: `internal/homemigrate` copies `cron/` (entry files, delivery logs, and wake cursors) into the new state home at release-build serve start while leaving the legacy tree byte-unchanged, so a pre-migration process keeps reading and writing the legacy dir. The legacy read arm and the legacy tree are dropped next release. Server slugs are tmux socket names validated against `^[A-Za-z0-9_-]+$` (the snapshot-store rule) before any path is built — a validated slug can never traverse or split a path.

| Path | Content | Class |
|---|---|---|
| `<slug>.yaml` | cron entries — intent (the same class as `.status.yaml`) | intent |
| `<slug>.log` | delivery log, JSON lines | durable delivery history and schedule derivation source |
| `<slug>.events` | plan events, JSON lines | durable bounded event history |
| `<slug>.events.lock` | flock for event appends and trim | lock sidecar |
| `<slug>.cursor.yaml` | agent-state previous-observation cursor | startup seed cache (never authoritative) |
| `<slug>.wake` | pending operator-loop trigger marker — one line `<unix-ts> <reason>`, consumed by the tick (§ Operator Loop Entry → Trigger marker) | intent (a trigger that must survive a daemon restart) |
| `.lock` | non-blocking tick flock (no slug — one lock serializes a tick across all servers) | droppable |

The entry server's slug identifies the intent, delivery log, event history, and wake cursor even when an entry delivers to another server. The evaluator uses that entry server's events and schedule history.

### Server event history

`AppendEvent` writes a server-local JSON line `{id, ts, kind, group, items, prs}`. The closed kind set contains `plan-done`. The writer stamps an unset `ts` with the append time in Unix seconds. A bounded flock on the stable sibling `<slug>.events.lock` covers ID lookup, the single `O_APPEND` write, and any trim. The trim atomically replaces the file with its newest 200 lines. An ID already in the retained history acknowledges a retry without appending a second event.

`ReadEvents` reads without a lock, treats a missing file as empty, and reports other read failures. It skips malformed lines, empty IDs, and unknown kinds. Removing the events file discards any pending events it holds. [Operator Autopilot](/run-kit/operator-autopilot.md)

## Entry Schema

Entry files are INTENT: runtime facts (`last_fired`, `next_fire`, backoff rung, orphaned-since) are never schema fields — they derive from the delivery log, target facts, and trigger inputs. The typed schema (`schema.go`):

- `id` — 4-char rk-generated id (random from `[a-z0-9]`, unique within the server's file), assigned by `Add`.
- `name`, `payload` — display name and the text delivered on a fire (`payload` is required on a typed entry and forbidden on a loop entry).
- `run` — optional; its one legal value is `operator-loop` (`RunOperatorLoop`), which makes the entry fire a Go function instead of typing a payload (§ Operator Loop Entry). With `run` set, `payload`, `target`, `deliver`, `if_absent`, `respawn`, and `fresh_after` are all rejected with a per-field error and an unknown `run` value is rejected; without it the entry validates as a typed entry (payload and target required).
- `schedule` — `kind: every | backoff | cron | once`; `every` carries `interval`; `backoff` carries `min` + `max` (the ladder is keyed on the target pane's idle epoch by definition — there is no anchor field); `cron` carries a 5-field `expr` (parsed via `robfig/cron/v3`'s `ParseStandard` at validation time — a non-parsing expression fails per-entry validation: an `entry-invalid` diagnostic on tolerant load, an error on the strict mutation read) plus an optional `catch_up: once` (cron-kind only; any other value, or any value on another kind, fails validation) opting into one late fire after a gap. A timed `once` carries positive Unix seconds in `at` and accepts elapsed times on load. An untimed `once` has zero `at`, omitted on write, and requires a `plan-done` subscription. Other kinds reject nonzero `at`. Durations are Go `time.ParseDuration` strings (`60s`, `30m`). A retired `anchor:` key in an existing file is accepted and ignored on read (unknown key).
- `wake_on` — `{event: agent-state-change, scope: server, debounce}` adds an edge trigger to a repeating schedule. `{event: plan-done, group: <name>}` alone triggers an untimed `once`. Plan subscriptions require a valid group, empty scope, and zero debounce. Only `plan-done` accepts a group. Timed one-shots accept no wake trigger.
- `target` — `kind: role | session | pane`, its matching field (`role`, `session`, or `pane`), and optional `server`. A role matches the stored `@rk_win_role` value and a pane ID must pass `tmux.ValidPaneID`.
- `target.server` — a nonempty value must pass `cron.ValidSlug`. `Target.ServerOr(entryServer)` defaults an empty server to the entry server, and `Target.ForeignServer(entryServer)` projects either local spelling as empty. `Add` normalizes a matching slug to empty before storage, and YAML omits an empty server. A hand-edited matching slug resolves and renders as local. `Fire.Server` identifies the entry server and `Fire.TargetServer()` derives the delivery server with `ServerOr`.
- `deliver` (`immediate | when-idle | skip-if-busy`) — delivery gating enforced by the deliverer (§ EngineDeliverer): `immediate` (or empty) sends at fire time. `cron.Add` stores `when-idle` when a new one-shot supplies no policy; `when-idle` holds while the target pane's agent state reads busy; `skip-if-busy` reads the state once at due time and drops a busy-pane fire with a logged `skipped-busy` outcome that advances the anchor. The closed set is enforced by `Entry.validate()` (`""`, `immediate`, `when-idle`, `skip-if-busy` pass; anything else fails with `unknown deliver value %q` — so `POST /api/cron/create` rejects an unknown value with 400 instead of storing it) (9aup).
- `if_absent` (`skip | notify | respawn`) — disposition of a due fire whose target doesn't resolve, applied by the tick driver (§ Tick Orchestration's `if_absent` dispositions): `respawn` runs the entry's own `respawn` argv on a `role` or `session` target (§ Caller-Supplied Respawn), uses `Deps.SessionRespawner` on a live `session` target server without an argv (§ Session-Target Respawn), and follows the notify fallbacks in § Tick Orchestration.
- `respawn` — the caller-supplied argv (`[]string`) used only with `if_absent: respawn`; validation rejects a present-but-empty slice (`respawn needs at least one element`) and an empty `argv[0]`.
- `fresh_after` — an optional positive Go duration (`Entry.FreshAfter`), omitted when zero. `ValidateFreshIntent` requires a `once` schedule, a role target, and `if_absent: respawn` with a nonempty argv. Loop entries reject the field. See § Stale Role Targets.
- `pinned`, `muted`, `muted_until` — the flags plus the mute lease (unix seconds): `muted` is the indefinite mute, `muted_until` a bounded one (§ Mute Lease). Both are intent fields set only by mutation verbs.
- `created_by` — `{session, pane, at}` provenance; `session` is the caller pane's agent-session ref when one is stamped (§ CLI creator auto-capture), and `at` is the pre-delivery anchor for `every` and the orphan-streak fallback for a never-logged entry (§ Orphan TTL GC).

Per-entry validation gates id presence, schedule-kind shape (positive interval, `max ≥ min` — equality is allowed, so a `min == max` backoff is a legal flat ladder), then, for a `run` entry, the closed `run` value and the absence of the delivery-only fields, else the `deliver` closed set, target shape, the respawn argv shape, and the idle threshold constraints. `Add` refuses a second `run: operator-loop` entry in the same server file; `rk cron add` has no flag to create one, while `edit` (schedule/wake), `mute`, `pin`, and `rm` act on it like any entry. The mutation helpers `Add` / `updateEntry` / `Remove` / `SetMuted` / `SetMuteLease` / `SetPinned` hold the directory lock from load through atomic replacement via `fsatomic.WriteFile` (§ Entry file transactions); the mutation read path is strict — a corrupt file is an error (`refusing to mutate`), never a silent drop of existing intent. A `suppress_while:` key in an existing file is likewise accepted and ignored on read (unknown key); neither retired key is rewritten on read — it disappears the next time any mutation verb marshals that file.

### Mute Lease

`Entry.EffectivelyMuted(now)` is the single muted rule — `Muted || (MutedUntil > 0 && now.Unix() < MutedUntil)` — used by the evaluator, the API projection, and `rk cron list` alike. Write rules (`store.go`, all riding the shared atomic `setFlag` read-modify-write; a corrupt file refuses to mutate): `SetMuteLease(dir, slug, id, until)` sets `muted_until = until` AND clears `muted` (a lease is a bounded mute — an earlier indefinite mute does not outlive it); `SetMuted(…, true)` sets `muted` AND clears `muted_until` (indefinite wins); `SetMuted(…, false)` (the `--off` path and the HTTP `muted:false` body) clears both. Lease expiry needs no write and no wake: the evaluator reads an expired lease as unmuted on its next evaluation, and the stale `muted_until` value is scrubbed by whichever mutation next marshals the file (upt2).

## Operator-Tick Entry Ownership

Two operator entries can coexist on a server, with different owners: fab's typed `operator tick` entry and rk's target-less operator-loop entry (§ Operator Loop Entry).

**fab's typed tick** is a consumer's entry: rk defines the schema and the evaluator; fab seeds and tunes it. fab-kit's clock reconcile (`operator_clock.go`, fab-kit ≥ 2.26.2) seeds it when `rk cron list --json` shows no `role:operator` row — one fully explicit `rk cron add "operator tick" --backoff --min 3m --max 24m --wake-on agent-state-change --wake-scope server --wake-debounce 60s --deliver skip-if-busy --role operator --if-absent respawn --respawn rk --respawn operator --respawn -L --respawn '{server}' --pinned` — on zero candidates only (never on an rk failure or an ambiguous tie), from every reconcile entry point (`fab operator track` mutations, `tick-start --diff`, and `fab operator clock sync`, which `/fab-operator` §2 Init and every per-tick frame run), and then tunes it through `rk cron edit` (§ In-Place Edit). The `rk cron add --help` example shows the same entry, relying on the `server`/`60s` wake defaults for `--wake-scope`/`--wake-debounce`. The entry's `respawn: ["rk", "operator", "-L", "{server}"]` argv is the one place the chat launcher appears, and it runs only when the entry already exists and fires (§ Caller-Supplied Respawn).

**rk's loop entry** is seeded by the daemon's tick, never by a CLI verb: once rk's operator state file exists for a server, the tick adds the loop entry and mutes the typed tick, then sweeps the muted typed tick away once the loop entry exists (§ Operator Loop Entry → Seeding and the legacy sweep). `rk operator` itself (the chat launcher: singleton role window, gig `orchestrator` role with `session` as the unregistered-role fallback, kickoff delivery, promotion — [rk-riff](/run-kit/rk-riff.md) § Launcher Resolution) never reads or writes the cron state dir. Outside seeding and the legacy sweep, existing on-disk entries are never migrated or rewritten by rk except through the mutation verbs (pfo3).

## Operator Loop Entry

The `run: operator-loop` entry is the cron side of the operator loop: a target-less entry whose fire is a Go function (the `Deps.LoopRunner` seam) instead of a typed payload. The [operator loop runner](/run-kit/operator-loop.md) probes for work, launches unattended runs with gig's `fast` role, and records and transcribes those runs. The seeded entry is `{name: "operator loop", run: operator-loop, schedule: backoff min 3m / max 24m, wake_on: {agent-state-change, server, 60s}, pinned: true, created_by.at: now}` (`LoopSeedName`).

- **No target.** A loop entry is never target-resolved: `GatherFacts` skips it, `Evaluate` hands it empty `TargetFacts`, so it never reaches `EvalResult.Absent` and `if_absent`/respawn never apply. A due loop entry is emitted in `Fires` with an empty `PaneID`, reason `schedule`, `wake`, or `trigger:<why>` (§ Trigger marker). Mute (flag or lease) suppresses it like any entry, and orphan GC never expires it (`DeriveEntry` reports it never orphaned).
- **Log-derived ladder.** `LoopLadder(entry, log)` counts the trailing consecutive climbing lines in the entry's own log. `no change`, `run-failed: exit <n> · <duration>`, `run-lost: …`, and `check-failed: …` climb one rung each. Other lines, including `run-failed: no outcome line · <duration>`, reset the rung to zero. The ladder deadline is **the newest own line's timestamp + min(min·2ᵏ, max)** (`LoopRung.NextFire`), with `k` the climbing count. An empty history uses `created_by.at + min`. `LoopRungs(own)` replays the same `climbsLoopLadder` rule over chronological lines. The Activity view uses the rung in effect before each logged fire ([operator-loop](/run-kit/operator-loop.md) § Activity).
- **Idle-floor recheck.** `loopNextFire` chooses the earlier of the ladder deadline and the pending idle-floor crossing from the [operator ledger](/run-kit/operator-state.md) (§ Conditions and edge-triggered verdicts). The tick supplies `EvalInput.LoopRecheckAt` and `GET /api/cron` supplies `TargetFacts.LoopRecheckAt` to `DeriveEntry`. A zero crossing leaves the ladder deadline in effect. When a crossing drives a fire, the reason is `schedule` at the current ladder rung. Mute and in-flight suppression still apply. `operatorLoopLiveness` uses the ladder deadline for the staleness estimate.
- **In-flight suppression.** `Evaluate` skips a loop entry with a `run-in-flight` diagnostic while `EvalInput.RunInFlight` is true, leaving the wake cursor untouched so a pending edge still fires once the run is over. A launch returns a held outcome and writes no line, so without the suppression the entry would stay due and add a `skipped-busy` row on the next tick for a run that is simply still going; the runner's own busy gate remains as the race backstop.
- **Wake exclusion.** The loop entry's wake fingerprint excludes every pane in `EvalInput.RunPanes` (`fingerprintExcludingSet`) instead of a target pane, so a run's own agent going idle or vanishing never wakes the loop that launched it. Debounce and actionable-transition rules are unchanged.
- **Run-window facts.** On a server whose file holds a loop entry, `GatherFacts` calls `TmuxSeam.ListRunWindows` once (`tmux.ListOperatorRunWindows`) and fills `ServerFacts.RunInFlight` and `RunPanes`. `ServerFacts.LoopWindows` carries the enumerated window and pane data for the ledger join. A failed run-window listing degrades to an `enumeration-failed` diagnostic, never an aborted tick.
- **Seams.** `cron.Deps` carries five nil-safe seams so `internal/cron` imports neither `operator` nor `operatorloop`: `LoopRunner(ctx, Fire) Outcome` (a loop fire goes here instead of the `Deliverer`; nil logs `no-deliverer`, and a `Held` outcome is not logged), `LoopTranscribe(ctx, server) []LogLine`, `LoopLogged(ctx, server, runID)`, `LoopSeed(ctx, server) bool`, and `LoopIdleRecheck(ctx, server, windows) time.Time`. The per-target rate cap for a loop fire is keyed on the entry id.
- **Tick order per server.** The tick seeds and sweeps legacy entries, loads entries and live facts, reads the trigger marker and log, and appends transcribed run outcomes. It reads the pending idle crossing before evaluation, consumes any emitted trigger, then delivers and logs the fires. A transcribed line re-anchors the ladder for the same tick. A pending idle crossing can still make the loop due. The tick is the log's only writer (`AppendLog`'s cap trim rewrites the file by rename, so a second writer could lose lines): each transcribed line is appended, then reported back through `LoopLogged`, which marks the run record `logged`. A run id already present in the log is marked without a second line, and a failed append leaves the record unmarked for the next tick, so a crash anywhere between append and mark still yields exactly one line.
- **Outcome classes.** Loop lines use exactly: `no change`; `skipped-busy: run <run-id>`; `ran · <outcome> · <duration>`; `run-failed: exit <n> · <duration>` (or `run-failed: no outcome line · <duration>` for an exit-0 run without a parseable `outcome:` line); `run-lost: <reason>`; `check-failed: <detail>`. `<duration>` comes from the shared `DurationShort` formatter (`2m13s`, `45s`, `1h`) and `<outcome>` is capped at 200 runes. `ran`, `run-failed`, `run-lost`, and `check-failed` count toward the rate cap; `no change` and `skipped-busy` never do. Orphan GC treats every loop class as neutral.
- **The `run` and `fire` log fields.** `LogLine` carries an optional `run` (omitted when empty) naming the run id on a transcribed line; `GET /api/cron` joins it to the run record for `runLog` and `transcript` (§ HTTP API). It also carries an optional `fire` (omitted when empty) — the operator-loop fire id whose check record (`<fire>.check.json`) explains the line — set from `Outcome.Fire` by the tick's loop-line append on the outcomes logged at the fire itself that wrote a check record: `no change` and the immediately logged `run-lost: launch: …`; `skipped-busy` and `check-failed` fires ran no check and a fire whose id could not be generated wrote no record, so those lines carry none. A transcribed line's `run` is its fire id (the run reuses it), so the Activity join reads `fire`, else `run`. Both readers are tolerant: `ParseLog` skips unknown fields and a line from before the field parses with it empty.
- **Seeding and the legacy sweep.** Each tick, for every live server whose rk operator state file exists (`LoopSeed`) — including a server that has no cron file yet — `SeedOperatorLoop` adds the loop entry and sets `muted: true` (clearing any lease) on every legacy entry (`run` empty, local target, `target.kind == role`, `role == operator`, `payload == "operator tick"`) in one atomic write, so a crash cannot leave the loop live beside an unmuted typed tick. rk's state file is created by any of `rk operator adopt`, `rk operator track add`, or `rk operator check`; before one runs, the cron file is byte-unchanged and the typed tick keeps firing. An existing loop entry, muted or not, is never re-seeded or rewritten, so a user who muted the loop and unmuted the typed tick stays rolled back. A corrupt cron file is never written (diagnostic `loop-seed-failed` only), and a file at the entry cap yields the same refusal as `Add`.
- **Legacy sweep.** The same seed step calls `SweepLegacyOperatorTicks` for each swept live server when the seed seam is configured and any required seeding succeeds. A loop entry in the cron file is sufficient for the sweep, regardless of the state file or the loop's mute status. It removes every muted legacy entry in one atomic write (`loadForMutate` + `saveEntries`) and returns the removed ids. Unmuted legacy entries stay available for rollback. The seeding and sweep classifier treats a matching `target.server` slug as local and excludes foreign targets. The tick appends one `expired-legacy` log line (`Entry: <legacy id>`, no target) per removal. Entry-lock timeout defers the sweep (§ Entry file transactions). Other sweep errors produce a `legacy-sweep-failed` diagnostic and the tick continues. A corrupt file is never written.
- **Trigger marker.** `<slug>.wake` (`WakePath`) is the loop's one-shot trigger door: exactly one line `<unix-ts> <reason>\n`, written atomically at mode 0600 by `WriteWakeMarker` — from `rk operator wake`, `POST /api/operator/wake` (§ HTTP API), and the PR-event receiver ([operator-triggers](/run-kit/operator-triggers.md)), none needing the other half or a tick — and a later write overwrites, so one trigger is pending per server and the newest reason wins. `NormalizeWakeReason` is the one shared normalizer: trim, empty → `manual` (`DefaultWakeReason`), any control character (a newline would split the line) rejected, and reasons past 120 runes (`MaxWakeReasonRunes`) rejected. `ReadWakeMarker` reads an unparseable marker as present with reason `manual` (a false trigger costs one free check; discarding could lose a real one); `RemoveWakeMarker` treats an absent file as success. The marker is not an entry file (`entrySlugs` reads `.yaml` only).
- **Trigger consumption.** For each live server the tick reads the marker after transcription and before `Evaluate`, and passes its reason as `EvalInput.TriggerReason` (an unreadable marker is a `wake-marker-read-failed` diagnostic and reads as none). `Evaluate` makes the server's loop entry due for it after the muted check and the `RunInFlight` suppression, which still win: one fire with reason `trigger:<reason>` (`TriggerFireReason`), rung 0, `DueAt` now — when the schedule or wake edge is also due, there is still one fire and the trigger reason wins. The tick deletes the marker exactly when such a fire was emitted, before any fire is delivered or run, so a crash mid-run cannot fire the trigger twice; a rate-capped trigger fire still consumes it, and its `rate-capped` line carries the trigger reason. The marker is left in place while the loop entry is muted, a run is in flight, or no loop entry exists, and fires on a later tick; a dead server's marker is never read or touched (the live-server filter). A failed delete is a `wake-marker-remove-failed` diagnostic and the marker fires again next tick. The fire's log line carries `Reason: "trigger:<reason>"`, and the ladder needs no special case: a trigger fire's `no change` climbs and its `ran · …` resets like any other own line.

## Tolerant Load

`LoadEntries` never fails a tick: an absent file yields an empty set with no error; an unreadable or unparseable file yields an empty set plus a diagnostic (`entry-file-unreadable` / `entry-file-corrupt`); each entry is decoded from its own `yaml.Node` so one malformed entry (bad duration, unknown schedule kind, unknown target kind) is skipped with a per-entry `entry-invalid` diagnostic while the rest load. Unknown keys are ignored everywhere — including the retired `anchor:` and `suppress_while:` keys on files that carry them.

## The Stateless Evaluator

`Evaluate(EvalInput) EvalResult` is the pure core: no package-level mutable state, no I/O — equal inputs return deep-equal results (pinned by test), so every invoker (CLI tick, daemon ticker, manual) is equivalent. `EvalInput` carries everything disk-derivable: the server's entries, per-entry resolved `TargetFacts`, the server agent-state map `States` (pane id → state; each `wake_on` entry fingerprints its own target-excluded view of it), the parsed delivery log, the previous `WakeCursor`, and `Now`. `EvalResult` carries resolved due fires in `Fires []Fire` (entry, resolved reason `schedule | wake`, resolved target pane, backoff rung, fire time, `DueAt` — the scheduled time the fire came due), due-but-target-unresolved fires in `Absent []Fire` (emitted with an empty `PaneID`, exactly as resolved fires), stale cron occurrences in `Missed []Fire` (mute-gated, target-independent — schedule history for the tick to log as one `missed` line per gap), idle restart candidates in `Stale []Fire` (§ Stale Role Targets), `Diagnostic`s, and the `NextCursor` for the tick driver to persist. Evaluation checks one-shot history first, then checks the mute flag or lease, computes due fires, resolves the target, and emits the fires. A muted entry is skipped with a `muted` diagnostic whose detail distinguishes the two forms — `entry is muted` (the flag) vs `entry is muted until <RFC3339>` (a live lease); a skipped fire is a silent diagnostic, never an error, never a recorded miss.

### `every`

Fires when `now − anchor ≥ interval`, where the anchor is the entry's newest delivery-log line, or `created_by.at` before any delivery.

### `backoff` and the anchor-join rule

Fire times are `anchor + min·(2ⁿ − 1)` — gaps `min, 2·min, 4·min, …` with each gap capped at `max`. The effective anchor is *the last activity not caused by the clock*. `JoinAnchor` joins the raw idle epoch (the target pane's `@rk_pane_agent_state` epoch, supplied in facts) against the entry's own delivery log:

- A raw epoch within `attributionWindow` (named constant, 120s) after the entry's own latest delivery is attributed to that delivery (the agent going busy/idle because the payload landed) and does NOT reset the ladder — including the stale-option skew case where the epoch still predates the delivery.
- On an attributed epoch, the rung is recovered by a backward streak walk over the log: consecutive own deliveries whose spacing fits the ladder shape (a gap must not be SMALLER than the ladder gap at its rung minus the attribution tolerance; larger gaps are invoker lateness, which idempotent ticks absorb). The walk is **seeded from the newest gap** as the *largest* rung whose ladder gap is ≤ gap + `seedSkew` (`largestRungWithGapAtMost`; `seedSkew` is a named constant equal to `DefaultTickInterval`, 30s — lateness only ever inflates a gap, so the seed adds one poll of jitter and never subtracts a tolerance). A newest gap too small for any rung-to-rung spacing (below `2·min − seedSkew`) seeds no walk: the newest delivery is rung 1 of a fresh ladder and nothing older joins. Capped rungs are indistinguishable by gap — the seed takes the smallest capped rung, and the walk then counts each further capped gap (≥ `max − attributionWindow`) as one more rung *at* the cap rather than descending to the pre-cap rung below it, so a streak parked at `max` keeps its full rung count and keeps firing every `max`. The reconstructed anchor is the oldest streak delivery minus `min`. The jitter bound assumes `min ≥ DefaultTickInterval`; below that the ladder is unobservable at the poll cadence anyway (schema validation only requires `min > 0`). A consistency floor — next fire never earlier than last delivery + `min` — falls back to the conservative single-delivery streak when an ambiguous history would under-shoot it.
- No deliveries, or a non-attributed epoch (genuine activity): the ladder resets to rung 0 with the raw epoch as anchor.

Both inputs live on disk, so the schedule stays a pure function; a restart at worst re-fires one due tick. An implementation laddering off the raw epoch alone resets after every delivery (the self-resetting-ladder bug) and fails the shipped tests.

**Flat ladder = idle reminder**: `min == max` collapses the ladder — `gapAfter` returns `max` on every rung, so the entry fires `<dur>` after the last genuine idle moment and then every `<dur>` while the pane stays quiet; the anchor-join rule keeps the clock's own pings from restarting the count (a flip inside `attributionWindow` of the entry's newest own log line is clock-caused) and genuine activity resets it. `rk cron add --idle-every <dur>` is sugar writing exactly this entry. The two clocks differ at the boundaries: the flat backoff counts quiet time (an agent idle for 5 s at a grid boundary is NOT pinged until it has been quiet the full `<dur>`; an agent that went idle 5 s after a boundary is pinged `<dur>` after it went idle), while `--every <dur> --deliver skip-if-busy` fires at every grid point at which the agent happens to be idle (busy boundaries skipped, not held). (9aup)

**The join's log view is reschedule-bounded**: both `JoinAnchor` call sites (`evaluate.go`, `derive.go`) read `ScheduleHistory(log, id)` — the entry's own lines strictly newer than its newest `rescheduled` line (the boundary line itself excluded; identical to `OwnDeliveries` when no edit exists — `OwnDeliveries` stays the unfiltered view), so an edited ladder restarts from the target's raw idle epoch (`Ladder{Anchor: rawEpoch, Rung: 0}` when no lines postdate the edit) instead of walking pre-edit deliveries as rungs of the new ladder. (9aup)

### `cron` expressions

A `cron`-kind entry's due math (`cronexpr.go`, `cronScheduleDue`) is a pure function of (entry, delivery log, now) on the `everyAnchor` rule — the entry's newest own log line, else `created_by.at`. Occurrence math comes from `robfig/cron/v3` (`ParseStandard` + `Schedule.Next` only — its runtime scheduler is never used; the stateless evaluator remains the only clock), evaluated in the daemon's local time. The latest occurrence in `(anchor, now]` is pinpointed by a minute-granularity binary search over the existence probe `Next(t) ≤ now` (~log₂(span-minutes) `Next` calls — never an occurrence-by-occurrence scan from an ancient anchor; a zero `Next`, robfig's 5-year horizon, reads as no occurrence). The entry fires when that occurrence lies within its deliver-dependent window — `DefaultCronGrace` (2m, covering 30s-tick jitter and short daemon restarts) for `immediate` and `skip-if-busy` entries (a skip decides once at due time and needs no cross-tick retry room), `DefaultHoldWindow` (2h — § EngineDeliverer) for `when-idle` entries (a hold is realized as cross-tick retry) — carrying `DueAt` = the occurrence. Past the window: `catch_up: once` fires late exactly once per gap with `DueAt = now` (deliberately opting out of the hold bound); otherwise the occurrence surfaces in `EvalResult.Missed` and the tick logs one `missed` line — advancing the anchor past the gap, one line per gap rather than per tick, which is what keeps later walks short. Missed emission passes the same muted → due math gating as fires (a muted entry suppresses it silently) and is logged regardless of target resolution — schedule history, not delivery, so no `if_absent` disposition applies. Every `Fire` carries `DueAt` (`every`: anchor+interval; `backoff`: ladder next-fire; `cron`: the occurrence; `once`, wake and catch-up late fires: `now`) — the deliverer's hold bound derives from it.

### `once` timers and plan subscriptions

A timed one-shot is due with reason `schedule` at or after `schedule.at`. It can fire after an outage or after its mute clears. An untimed subscription is due with reason `event:plan-done` when the server history contains a `plan-done` for its exact group with `ts >= created_by.at`. The fire carries the oldest matching event by timestamp, with ties resolved in file order. Every matching subscription can use the same retained event. `DeriveEntry` supplies no next-fire time for a subscription.

Both forms set `DueAt` to the current tick time, so the 2h `when-idle` hold never expires. A spending receipt suppresses evaluation with `once-spent` even while the entry is muted. An unreadable delivery log holds one-shots with `once-history-unreadable`. An unreadable events file holds subscriptions with `events-unreadable`. A muted or held subscription, or one with a pending respawn receipt, can retry against the retained event. A terminal receipt spends the subscription, and the event is available only while retained.

### `wake_on` poll approximation

A `wake_on: agent-state-change` entry fires when its **per-entry** agent-state fingerprint differs from the entry's previous observation by an **actionable transition**, held for `debounce` after the entry's own newest delivery. The evaluator receives the raw server-scoped map (`EvalInput.States`, pane id → `@rk_pane_agent_state`) and renders one fingerprint per entry with `fingerprintExcluding(states, exclude)` — the canonical sorted `pane=state` rendering (`Fingerprint`, map order never leaks in; `parseFingerprint` is its lossless inverse) with the entry's resolved local target pane excluded. A delivery makes the local target busy, and that flip is excluded from the wake edges. A foreign or unresolved target uses the full entry-server fingerprint. Pane IDs are server-local, so a foreign `%4` leaves the entry server's `%4` in the fingerprint. The rule (`wakeEdge`), in order: no prior observation ⇒ cold start, no edge, the cursor seeds (`wake-cold-start`); unchanged ⇒ no edge; changed but **no actionable transition** ⇒ no edge, the cursor ADVANCES so the same transition is never re-judged (`wake-ignored-transition`); changed and actionable but `now − lastOwnDelivery < debounce` (`LastDelivery` — the entry's newest own log line, any reason/outcome; no line ⇒ no hold) ⇒ HOLD, keep the old observation so the edge stays pending (`wake-debounced`); otherwise fire and advance. Classification (`classifyDiff`) walks the union of both parsed fingerprints: a pane moving to `waiting` or `idle`, or vanishing, is actionable; a move to `active` — including a pane first appearing as `active` — is not (an agent starting work needs nobody; a completion or a question does); any other value fails open toward firing. A burst still coalesces into one fire, and a held edge is deferred, never dropped. The cursor is keyed by entry id so one entry's fire cannot advance (and thereby swallow) another entry's pending edge. The operator entry carries `debounce: 60s` — an edge landing right after a tick waits for the poll after next.

For a held non-loop wake, the cursor keeps the fingerprint that triggered it,
and stores the original due time in `pending_at` and `pending_since`. The
pending wake stays due across later ticks, even if the observed states change.
When a non-held disposition logs `wake_at` for that entry and due time, the
evaluator can retire the pending marker against its recorded fingerprint
after a restart between log append and cursor write. Later changes compare
against that fingerprint and use the ordinary debounce. An unreadable log
defers evaluation of a pending wake.

The cursor persists at `<slug>.cursor.yaml`, written atomically by the tick driver every tick. It is seed-cache class per Constitution II: absent/corrupt/empty degrades to a cold start (no edge fire that tick, cursor rewritten) — at worst one missed or duplicate edge, which tick idempotency absorbs.

## Delivery Log

`<slug>.log` is append-only, one JSON line per logged outcome: `{ts, entry, target, reason, outcome}` plus an optional `run` (the operator-loop run id) and an optional `fire` (the operator-loop fire id naming the line's check record) — each omitted on every other line; an operator-loop line's `reason` is `schedule`, `wake`, or `trigger:<why>`. The outcome classes are `delivered`, `failed: <detail>` (anchor advancement on failure is deliberate self-throttling — retry next due period, not next tick), `skipped-busy: <state>` (a `skip-if-busy` fire dropped on a busy pane — NON-held by design: logged so the anchor advances and the next attempt lands one full interval later, never on the next poll), `skipped-absent` / `notified-absent` (the `if_absent` dispositions), `respawned` / `respawn-failed: <detail>` (the respawn dispositions — an exit-0 argv respawn whose output tail carries the launcher's `kickoff: undelivered reason=<r>` line logs `respawned (kickoff undelivered: <reason>)` instead of the bare form (`respawnSuccessOutcome`), still `respawned`-prefixed for classification; on the argv path the failure detail is the error plus a ≤200-byte output tail (`respawnDetail`); on the session path the seam's returned `Outcome` rendered verbatim, its detail's phase prefix (`readiness:` vs `send:`) distinguishing a pre-delivery classification failure from a post-ready send error), `rate-capped` (circuit-breaker trips), `expired-orphan` (the orphan-GC removal audit — § Orphan TTL GC), `expired-legacy` (the legacy operator-tick sweep audit — § Operator Loop Entry), `no-deliverer`, `missed` (a stale cron occurrence past its window with no catch-up — schedule history, target-independent, one line per gap), `rescheduled` (an edit's anchor reset, `Reason: edit`, no target — the same schedule-history class as `missed`: it advances the `every`/`cron` anchor to the edit time, cuts the backoff streak (§ In-Place Edit), and is neutral to orphan GC), and `held-expired` (a `when-idle` hold that outlived `DefaultHoldWindow` — the fire is dropped and the anchor advances), and the operator-loop classes `no change`, `skipped-busy: run <id>`, `ran · …`, `run-failed: …`, `run-lost: …`, `check-failed: …` (§ Operator Loop Entry). **Held outcomes are never appended** — a `when-idle` hold (`held-busy`) or a retired-target hold (`held-target-retired`) records a `delivery-held` diagnostic, because the log is the derivation source for `every`'s last-delivery and the backoff anchor-join streak: logging a held attempt would advance anchors and silently delay the fire by a full period. The hold is realized as cross-tick retry — the fire re-computes as due on the next tick. (`skipped-busy` is the deliberate counter-example: a busy-pane outcome that MUST be logged because advancing the anchor is its purpose — § Design Decisions.) `ParseLog` skips unparseable lines tolerantly.

A foreign-target fire writes `target_server` on every logged disposition, including absent and rate-capped fires. The `target` field carries the resolved pane ID when available. Local fires omit `target_server`, and independent schedule-history, expiry, and loop lines omit it as well.

One-shot fire dispositions carry the firing entry's `name` plus its `at` for a timed fire or its `event` ID for a subscription fire. The tick stamps `late` in positive whole seconds from the deadline or the event append time. A logged disposition for a previously held agent-state wake carries
`wake_at`, the original due time at full precision. Transcribed operator
runs, expiry audits, and edits carry no receipt fields.

A receipt belongs to the entry id. For a timer it must match `schedule.at`. For a subscription it must carry a nonempty `event`. A successful caller-supplied respawn command sets `pending: true` because delivery is still owed. A command failure after a successful fresh retirement also sets `pending: true`. A one-shot's first non-pending receipt spends it, including a successful session resume, a delivery failure, or a drop.

Tick and edit appenders share the 512 KiB log trim. It atomically keeps the newest tail of roughly 256 KiB plus older receipts carrying a nonzero `at` or a nonempty `event` when the id is present in the stored entry file. The exemption uses the raw stored id, so it covers entries skipped by tolerant load or with a missing or invalid kind or time. If the file cannot be decoded far enough to establish its ids, the append proceeds without trimming.

A missing log is empty history. When the log exists and the read fails, the tick reports `log-unreadable`, holds one-shot fires and pending agent-state wakes, and skips orphan expiry. `cron.Add` rejects id allocation on the same read failure and otherwise excludes ids still present in either the entry file or the log.

## Tick Orchestration

`Tick(ctx, deps)` runs one evaluation sweep — short-lived, idempotent, serialized by the flock: flock → live-server set → per-server seed → load → facts → transcribe → read triggers and events → `Evaluate` → deliver → log → spent one-shot removal → orphan GC → cursor. `Deps` is all seams (`Dir`, `Now`, `ListServers`, `Tmux`, `Deliverer`, `Notifier`, `RunRespawn`, `SessionRespawner`, and the four operator-loop seams `LoopRunner`, `LoopTranscribe`, `LoopLogged`, `LoopSeed` — § Operator Loop Entry); zero values select the production defaults (`DefaultDir`, `tmux.ListServers`, the real tmux seam, `time.Now`, `runRespawnExec`, `push.Notify`). `RunRespawn` (`RunRespawnFunc`) is the caller-supplied-argv exec seam (nil ⇒ the production `runRespawnExec` — § Caller-Supplied Respawn); `SessionRespawner` has no package-level default: production wires `cmd/rk`'s `rkCronRespawnSession(store)` in `serve.go` (only when the snapshot store resolved — § Session-Target Respawn), and a nil seam keeps the notify-degrade path so a daemon built without it keeps working; `serve.go` fills the four loop seams from `internal/operatorloop` through `wireOperatorLoop` (best-effort: when `selfpath.Stable` cannot resolve the rk binary the seams stay nil with one Warn, so loop fires log `no-deliverer` and nothing else changes). A nil `Deliverer` records outcome `no-deliverer` — the fire/log/cursor choreography still exercises. Every diagnostic surfaces at debug via `slog` (the `rate-capped` circuit-breaker trip and the orphan-GC `expired-orphan` audit are the escalations, at Warn); a per-file or per-server failure is a diagnostic, never an aborted tick.

- **flock**: a non-blocking exclusive flock (`syscall.Flock`, `LOCK_EX|LOCK_NB`) on `cron/.lock`. A held lock returns the `ErrTickHeld` sentinel internally; `Tick` treats it as a clean, quiet exit — no fires, no writes, no error, a debug-level note (skip-on-contention is correct because ticks are idempotent). `TickResult.Held` reports the held-lock no-op and `TickResult.Servers` the count of live servers actually swept, so an invoker can stay silent on contention and summarize otherwise.
- **Live-server filter first**: the tick derives its server set from `tmux.ListServers` (the live-socket-probed enumeration — the same filter `rk mux reap` and the managed-conf sweep rely on) and skips entry files whose server is not in that set entirely (`server-not-live` diagnostic, ZERO tmux commands) — a tmux command against a dead socket resurrects it, so the evaluator can never be a zombie-server factory.
- **TMUX scrub**: every tmux operation routes through the `TmuxSeam` interface whose production implementation delegates to `internal/tmux` (which scrubs `TMUX`/`TMUX_PANE` from the subprocess env and targets explicit `-L <server>`). The respawn argv exec inherits the daemon's own (already TMUX-scrubbed) process environment.
- **Deliverer seam**: `Deliverer` (`Deliver(ctx, Fire) Outcome`) is supplied by the caller; production wires the `EngineDeliverer` (below) and tests use fakes — the interface substitutes the implementation without touching evaluation. `Tick` appends one log line per non-held delivery outcome and persists the next wake cursor after evaluation.
- **if_absent dispositions**: for each `EvalResult.Absent` fire, `Tick` applies the entry's `if_absent` policy per the disposition table:

  | Target kind | `respawn` argv present | Disposition |
  |---|---|---|
  | role / session | yes | Run the stored argv through `runEntryRespawn`, including when the target server is absent (§ Caller-Supplied Respawn). A successful command leaves a one-shot pending for delivery on a later tick. |
  | session | no | `SessionRespawner` runs a closed-ring plain resume on a live target server (§ Session-Target Respawn). An unavailable target server produces `respawn-server-not-live` and falls back to notify. A nil seam on a live target server falls back to notify with `respawn-uncommanded`. |
  | role | no | notify-degrade with a `respawn-uncommanded` diagnostic ("if_absent respawn has no respawn command; degraded to notify") |
  | pane | any | notify-degrade (a dead pane id never re-resolves, so a respawn can never land its payload) |

  The other policies: `skip` (or empty) appends `skipped-absent`; `notify` (and every respawn degrade) calls the `Deps.Notifier` seam (production default `internal/push.Notify`, fail-silent — a notify error is a diagnostic, never a tick error) with title `cron: <entry name>`, body `target absent on <target server>` with ` (entry on <entry server>)` appended for a foreign target, and a deep link to the entry server (§ Notify Deep-Links), then appends `notified-absent`. Logged dispositions advance recurring anchors. Both respawn outcomes count toward the absent-fire rate cap (entry-ID keyed).
- **Spent one-shot sweep** — after logging dispositions, the tick checks the loaded one-shots against its in-tick log mirror. It removes spent entries under the directory lock when the stored schedule and creator match the evaluated entry. The same sweep cleans up a receipt left by a crash or busy entry lock without delivering again. Removal writes no additional log line.
- **Orphan GC pass** — after the one-shot sweep, `tickServer` still holds the tick flock. It checks eligible session and pane entries under the directory lock before removal. Each successful expiry adds one `expired-orphan` audit line without a push notification (§ Orphan TTL GC).

### Stale Role Targets

`Evaluate` puts a due, resolved fire in `EvalResult.Stale` when the entry has a positive `fresh_after`, the pane is `idle` with a positive state epoch at least that old, and no matching one-shot receipt is pending. The fire carries the elapsed duration in `IdleFor`. Other resolved fires use `Fires`; unresolved fires use `Absent`.

The tick processes ordinary resolved fires before stale candidates within each entry file. It tracks actions by target server and pane ID across the entire sweep. A fire for a pane already retired in the sweep gets `held-target-retired` before the rate-cap check. The hold preserves a pending wake and writes no log line. The next tick resolves the target again. An earlier delivery attempt to the pane prevents retirement even while the agent reports the same idle epoch.

After the per-pane rate cap, the tick re-reads the candidate's pane on its target server. Retirement requires the same idle epoch and a gathered window with exactly one pane. `TmuxSeam.KillWindow` calls `tmux.KillWindowCtx`, which checks the pane count in the same tmux command queue as the kill. A prior delivery attempt, a changed state or epoch, a multi-pane window, or a pane-read or kill error records `fresh-declined` and invokes the normal deliverer in that tick. Retirement of the last window ends its session, and loss of the last session ends the tmux server. The respawn command recreates them as needed.

On successful retirement the tick marks the old pane as retired, runs the stored argv, and records exactly one pending receipt with the old pane, the fire reason, and the foreign `target_server` when applicable. Success logs `respawned (fresh: idle <duration>)`, with the duration truncated to seconds and a `; kickoff undelivered: <reason>` suffix inside the parentheses when reported. A command failure logs a pending `respawn-failed: <detail>`. The matching pending receipt prevents a second retirement for that fire. A later tick delivers to the resolved role using the stored policy, or uses the absent-target policy if the target is still missing. Failure of that absent-target command spends the one-shot.

## Notify Deep-Links

Cron's fail-silent notify calls carry a same-origin deep-link to the quake terminal's `Cron` segment (`internal/cron/push_url.go`). `PushURL(server, windowID)` — exported, pure — builds `/{server}/{N}?tab=cron` where the URL segment is the window id's numeric part (the tmux `@N` sans `@`), both segments path-escaped (the `waitingPushURL` shape); an empty windowID yields `""`. The router's `validateTerminalSearch` accepts `tab=cron` as the Cron segment and normalizes the legacy `tab=log` and `tab=list` aliases to Cron. `tab=activity` selects Activity. The desktop route opens the drawer on Cron and removes `tab` with a history replace. The mobile operator page selects Cron and keeps `tab=cron`. `operatorPushURL(ctx, server, seam)` — unexported — resolves the server's `role: operator` carrier window through the tick's `TmuxSeam` (the typed operator role) and returns its deep-link; the tick's absent-target notifier uses the entry server for the lookup. The session respawner's failure notification names the target server and links to the restored window there when a window exists. A failure before the spawn produces no URL. The fail-silent contract is absolute: an unresolvable operator window yields `""` and the notify fires URL-less — the tick never errors, blocks, or retries over a missing deep link. The `tab=cron` param and the segment it selects are documented in [ui/cron-console-tabs](/run-kit/ui/cron-console-tabs.md).

## Daemon Ticker Invoker

`Ticker` (`ticker.go`, `NewTicker(deps).Start(ctx)`) is the daemon invoker: a goroutine invoking `cron.Tick` every `DefaultTickInterval` (30s — well under the operator backoff schedule's 3m `min` rung, so the poll bounds fire lateness to a fraction of the smallest rung; `wake_on` is approximated by the same poll). It is isolated from the serving path: no shared locks (the only serialization is `Tick`'s own non-blocking flock), each iteration wrapped in panic recovery (a panicking tick logs at Error and skips the iteration — it never kills the daemon) and bounded by a per-tick context timeout (`tickTimeout`). A `cron_ticker` settings key (bool, default true, live — see [configuration](/run-kit/configuration.md)) gates every iteration via a fresh `settings.Load()`: off ⇒ the iteration skips with a debug note (no tmux or disk work), on ⇒ ticking resumes with no daemon restart. `serve.go` starts the ticker after the snapshotter block, bound to the serve context, with the snapshotter's best-effort posture: a `cron.DefaultDir()` resolution failure disables ticking with a single `slog.Warn`, never blocking serving. `rk doctor` renders an always-OK informational "cron ticker" row (the ephemeral/tmux-config posture) reporting the setting state and state-dir resolvability — doctor runs in a separate process, so it reports config + disk facts, not live goroutine state.

## EngineDeliverer

`EngineDeliverer` (`deliver.go`, `NewEngineDeliverer()`) is the production `Deliverer`: it sends through `internal/inject` — the one injection engine, never raw `send-keys` — via a dedicated `inject.Engine` on the per-client buffer `rk-cron-send` (the CLI/daemon precedent is `rk-agent-send`; see [agent-send](/run-kit/agent-send.md)) and a package-private `inject.Tmux` adapter (`cronInjectTmux`, mirroring `riffInjectTmux` since cron cannot import cmd or riff) delegating to `internal/tmux` context-bound primitives with `fire.TargetServer()`. Delivery inherits the pane-mode guard, `inject.Sanitize`, the novelty echo probe, and submit verification. Every delivery requests submission through the same shared engine the compose-send and operator routes drive, so a long or multiline payload the target TUI renders as a collapsed-paste chip submits through the engine's recognized chip set ([agent-send](/run-kit/agent-send.md) § Send Path) rather than stalling at the echo probe on a missing raw echo — recognition lives in the engine, not in cron, and scheduling, target resolution, persistence, and retry policy carry no recognition logic of their own.

`Fire.Text()` supplies the same text to normal delivery and session resume. For a plan event it follows the stored prompt with a blank line and `[rk event] plan-done server=<server> group=<group> items=<count> prs=<urls>`. The event line's `server=` names the entry server. The URLs are comma-separated in queue order, or `none` when empty. The line includes the first 20 URLs and adds `prs_omitted=<count>` when more exist.

Delivery uses `SendOpts{Submit: true, Unattended: true}`. Both busy-checking
policies read current pane state on the target server. An idle or unknown state reaches the
composer guard. A state-read error logs `failed: agent-state read: …`.
A non-hold send error logs `failed: <detail>`.

- `immediate` (or empty) skips the busy-state check. A composer hold follows
  the same bounded policy as `when-idle`.
- `when-idle` defers `active` and `waiting` panes and composer holds.
  `held-busy` sets `Outcome.Held` and appends no delivery line. When
  `now - Fire.DueAt` exceeds the 2-hour hold window, `held-expired` logs
  the drop and advances the anchor. A held wake keeps its original due time.
- `skip-if-busy` logs `skipped-busy` for busy state or a composer hold,
  advancing the anchor without waiting. Its cron-expression due window
  stays at `DefaultCronGrace`. (9aup, lx0f)

## Caller-Supplied Respawn

The absent-target and fresh restart paths share `runEntryRespawn`. Given `if_absent: respawn` and a nonempty `respawn` argv, it substitutes `Fire.TargetServer()` for every `{server}` in a copy of the argv and calls the `Deps.RunRespawn` seam under `DefaultRespawnTimeout` (90 s). The cwd is the user's home directory and the environment is the daemon's TMUX-scrubbed environment. The production `runRespawnExec` uses `exec.CommandContext` with an argument slice and captures combined output.

Exit 0 yields a `respawned`-prefixed outcome. `respawnSuccessOutcome` adds the fresh idle duration when supplied and the kickoff reason when output contains `kickoff: undelivered reason=<r>`. A nonzero exit, timeout, or exec error yields `respawn-failed: <detail>` with the error and a ≤200-byte output tail. The argv handles launch and its own kickoff. Cron leaves delivery to a later resolved fire. The command owns launch idempotency and can create an absent target server, as with `rk operator -L {server}` or `rk conductor -L {server}`.

`rk operator -L <server>` addresses the specified tmux server directly without requiring `$TMUX`. It opens in the recorded `@rk_srv_operator_root` when valid, with home as its fallback. A singleton hit reports `Operator tab already present.` and leaves the caller's tmux client in place. See [rk-riff](/run-kit/rk-riff.md). (upt2, t7vy, rrax)

## Session-Target Respawn

The production `Deps.SessionRespawner` is `rkCronRespawnSession(store)` (`cmd/rk/cron_respawn_session.go`), wired into the ticker's `cron.Deps` in `serve.go` with the same snapshot `Store` the snapshotter writes (only when the store resolved — otherwise the nil-seam notify degrade stands). It lives in `cmd/rk` because it needs `riff.Spawn`, `internal/snapshot`, and tmux calls `internal/cron` cannot import (the `cronInjectTmux` package-boundary rule). The tick calls this default for a `session` target with `if_absent: respawn`, no argv, and a live target server. The ring lookup, spawn, postlude, delivery, and failure notification all use `fire.TargetServer()`.

The respawner proceeds in five steps.

1. **Ring scan** — `store.ListClosed(server)` (newest-first) for the first record whose `AgentRef == fire.Entry.Target.Session`; the newest matching capture carries the freshest cwd/options ([layout-snapshots](/run-kit/layout-snapshots.md) § Recently-closed window ring). No matching record, a list error, or an unwired store ⇒ escalate — the record is the only source of the resume cwd, and the clock never guesses.
2. **Gates mirror `handleClosedResume`** (`api/closed.go`) — the record's `AgentProvider` must have the resume capability in the facts the daemon holds (`gigFactsStore`'s `can.resume`; a non-resumable CLI escalates with a message naming it — every CLI that can fork can also resume), the ref must pass the provider-agnostic floor (`gigfacts.ValidChatRef`, the one floor shared with the riff/api gates — the property must hold at the unescaped-launcher boundary, Constitution §I), and the record's first-pane cwd must be inside a git repo (`FindGitRoot`).
3. **Plain-resume spawn through the riff chat seam** — `riff.Spawn` with `Where: "checkout"`, `RepoRoot` = record cwd, `Session` = the record's owning session, `WindowNameBase` = the record's window name, `Chat` = `provider:ref`, `ChatMode: riff.ChatResume` — `gig start session --resume <chat> --` ([rk-riff](/run-kit/rk-riff.md) § Chat Seam), the SAME chat id, because the entry targets this id and a fork's fresh id would orphan it forever.
4. **Postlude, both best-effort** — re-stamp the record's `@rk_win_*` set (`snapshot.WindowOptionOps(rec.Window)`) on the spawned window and drop the consumed ring record (`DeleteClosed`); either failure logs at Warn and never fails the respawn (the `handleClosedResume` postlude — the record's purpose is consumed).
5. **Readiness composite, then the payload** — the restored session receives
   the fire text through unattended `inject.DeliverWhenReady`. A draft or
   unrecognized composer uses the fire's hold or skip policy. Other
   readiness or send failures escalate with phase-prefixed detail and a
   `respawn-failed` outcome. A confirmed submission records `respawned`.
   The outcome carries `Restored` once a window exists, independently of
   delivery. The tick uses it to exempt that entry from same-tick orphan GC,
   since the gathered facts predate the spawn. (lx0f)

## Orphan TTL GC

Session and pane targets use the same 7-day orphan TTL when the target server is absent or the target is unresolved on a live server. Pinned entries and role targets are exempt from expiry. The machinery lives in `internal/cron/orphan.go` and the GC pass in `tickServer`.

- **Derived orphaned-since, never stored** — `OrphanedSince(log, entry)` walks the entry's delivery-log lines newest→oldest; the trailing run is every line up to the newest resolved-class line (outcome prefix `delivered`/`respawned` — evidence the target resolved). Absent-class and neutral lines (`skipped-absent`, `notified-absent`, `respawn-failed`, `rate-capped`, `failed: …`) never terminate the run. `rescheduled` lines (an edit's anchor reset) are dropped before the walk — neither resolution evidence nor absent-class, so they never start or end a run, and an entry whose ONLY own line is `rescheduled` derives 0, never the `created_by.at` fallback (the log holds history, just no unresolved evidence). Orphaned-since is the OLDEST line in the trailing run; an entry with no log lines at all falls back to `created_by.at`; an entry whose newest own line is resolved-class derives 0 ("not orphaned") — returning a resolved line's timestamp would let log trimming derive an OLDER age. The 512 KiB log-cap trim can only make the derived age younger, so expiry degrades later, never premature. `OrphanTTL` is the 7-day named constant; `OrphanExpiresAt(since, pinned)` = `since + OrphanTTL`, zero for pinned.
- **Expiry rule** — after the dispositions, the tick considers unpinned `session` and `pane` entries that remain unresolved in its facts and have an orphan age of at least `OrphanTTL`. Muted entries are eligible. A successful respawn exempts an entry for that tick because the gathered facts and GC log view predate the respawn. Under the directory lock, the removal helper checks that the stored entry with the candidate's ID is still unpinned and has the same `Target` and `CreatedBy`. It skips missing entries, pins made during the tick, and same-ID replacements with a changed target or creator. These skips emit neither an expiry audit line nor a diagnostic. A successful expiry appends one `expired-orphan` line without a push notification. Explicit deletion through `Remove` removes by ID regardless of the pin. (b0nz)
- **Pre-disposition log view** — GC derives streaks from `gcLog`, the log as snapshotted before any disposition appends: a just-appended absent line would otherwise become a never-fired entry's only line, resetting its streak to now and defeating the `created_by.at` fallback. For entries with existing runs both views agree (the streak is the run's oldest timestamp). One-shot entries follow the same orphan expiry rules, including before their fire time. An unreadable log pauses the expiry pass for that server.
- **Read-side surfacing (additive)** — `DeriveEntry` gains `OrphanedSince`/`ExpiresAt` (zero unless currently orphaned; `ExpiresAt` additionally zero for `pinned` and role entries), carried through `GET /api/cron` as `orphanedSince`/`expiresAt` (`omitempty`) and `rk cron list --json` as `orphaned_since`/`expires_at` (raw log-derived, no live-resolution gate — the list verb's zero-tmux invariant; the API remains the live-gated surface). No frontend change required.

## Circuit Breakers

- **Per-target rate cap.** `Tick` counts qualifying lines in the trailing hour of the entry server's log. A resolved fire shares its budget with entries in that log whose lines have the same `(target_server, target pane ID)`. An empty `target_server` identifies a local pane, including in older logs. Absent and loop fires count by entry ID. `countsTowardRate` includes `delivered`, `failed: …`, `notified-absent`, `respawned`, `respawn-failed: …`, and the counted loop outcomes (§ Operator Loop Entry). At `DefaultTargetRatePerHour` (30) or above, the tick writes `rate-capped` to advance the anchor and reports the suppression at `slog.Warn`.
- **Per-server entry cap**: `Add` refuses to add an entry past `MaxEntriesPerServer` (50, named constant) with an error naming the cap. Defensively, evaluation processes at most the first cap-many entries of a hand-edited larger file, skipping the excess with per-entry `entry-cap-exceeded` diagnostics.

## Fact Gathering & Target Resolution

The tick passes its live-server set to `GatherFacts`. Each call enumerates the entry server and any referenced live foreign servers through `TmuxSeam` (sessions, then windows and panes). A per-call map caches the enumeration for every server, including failures. `ServerFacts.States`, `RunPanes`, `RunInFlight`, and `LoopWindows` come from the entry server. Each typed entry's `TargetFacts` carries the resolved pane, state, and idle epoch from its target server. The epoch anchors backoff and determines idle duration for stale-role classification.

- Role resolution compares the requested value to `WindowInfo.StoredRole()`, which reads the parsed raw `@rk_win_role` kept beside the typed `WindowInfo.Role`. A matching window supplies its agent pane via `tmux.ResolveAgentPane`. `TargetFacts.WindowID` and `WindowPanes` come from the enumerated window ID and pane list.
- Session resolution finds the pane carrying the `@rk_pane_agent_session` reference. A pane target validates the ID and checks it with `tmux.PaneExists`. Both use the target server, as does the final `tmux.PaneFactsCtx` lookup.
- A foreign server outside the live set yields `target-unresolved` with detail `target server <name> is not live` and causes zero seam calls to that server. An exhausted context leaves pending lookups unresolved. Unresolved targets with due fires use the tick's `if_absent` dispositions.

For `GET /api/cron`, `GatherFactsLive` calls `tmux.ListServers` only if the file has a foreign target. A failure leaves foreign targets outside the live set. Discovery and all local and foreign target fact lookups share one five-second context. The handler's subsequent operator idle recheck uses a separate five-second context.

**Shared tick deadline.** The daemon's 60-second tick budget spans the entire server sweep. Each entry server gathers its own facts, so several entry servers pointing to one stalled target server can each spend up to the 10-second tmux timeout in `ListSessions`. The stalled server's own entry file can incur another attempt. Once the shared deadline expires, later lookups can report live targets as unresolved and log absent dispositions for entries that are due.

## External Contracts

The operator state the watchlist join, the staleness projection, and the Tasks list read is **one of two files, chosen by existence, for DISPLAY only** — never read to decide whether a fire is emitted (upt2). The primary source is rk's own file `<state home>/operator/<slug>.yaml` (`operator.StatePath`; [operator-state](/run-kit/operator-state.md)); the fallback is the fab-owned `$XDG_STATE_HOME/fab/operator/<fab-slug>.yaml` (same XDG resolution root; `FabOperatorStatePath`), read only while no rk file exists on disk. The switch lives in `internal/sessions` (`resolveOperatorStatePath`), because `internal/operator` imports `internal/cron` and so `cron` cannot import it; a test pins the resolver's rk path to `operator.StatePath`. **Existence is the switch**: an rk file that exists but tracks nothing (`tracked: []`, or empty) is authoritative and yields an empty list, not fab's; a corrupt rk file degrades like any corrupt file — nil `OperatorTracked`, no watchlist join, tick 0 — and never falls back to fab's frozen copy. The read path never creates, locks, converts, or writes either file, and never adopts on read — import is the explicit `rk operator adopt` alone. One read per fetch serves both the sessions payload and `GET /api/operator/notes`, so the two cannot disagree on source. rk's read surfaces each item's `id`, `kind`, `notes` (and, for fab's note items, `text` as one synthesized note), `paused`, `done_at`, `added_at`, `updated_at`, and the `scope` block's `pane`/`repo`/`session`/`stage`/`agent`/`branch`/`refs`; every other key stays ignored. The fab file's owned shape since fab-kit 2.25.0 (kit migration `2.24.9-to-2.25.0`) is one `tracked:` list of generic items — `{id, kind, probe, scope: {pane, repo, session, stage, agent, branch, stop_stage, spawned_by, merge_mode}, paused, done_at, …}` — beside `branch_map`, `tick_count`, `last_tick_at`, `last_full_at`; the binary converts a legacy file (`monitored`/`watches`/`autopilot`/`notes` sections) on its first read-modify-write and deletes those keys in the same atomic write, so both shapes never coexist in a binary-written file. rk's file carries the same `tracked:` list with kind `pane` for pane items. The read class matches the `.status.yaml` and `.fab-dispatch/` reads: unknown keys ignored, `last_tick_at` accepted as unix seconds (number or string) or an RFC3339/ISO-8601 timestamp from the CHOSEN file's top level (absent ⇒ 0, never stale — an rk-sourced server shows no staleness banner until something stamps one), and an absent or unparseable file degrades to the empty watchlist, never an error. Cron writes neither file. The tick's one other touch of rk's file is an existence check (`os.Stat`) that decides loop seeding — never fab's file, never its contents (§ Operator Loop Entry).

The `<fab-slug>` is a **cross-repo naming contract**: fab-kit owns the file and derives the slug from the server's tmux socket path — escape literal `-` as `--` FIRST, strip the leading `/`, replace every remaining `/` with `-`, empty ⇒ `default` (e.g. `/tmp/tmux-1001/runKit` → `tmp-tmux--1001-runKit`, file `tmp-tmux--1001-runKit.yaml`). rk mirrors the rule exactly, split into the query half `tmux.SocketPath(ctx, server)` (`display-message -p '#{socket_path}'` through the server-addressed raw-exec core, argv slice, `TmuxTimeout`-bounded — errors propagate; the caller owns the degradation policy) and the pure half `cron.FabOperatorSlug(socketPath)` (table-tested); `sessions` derives both candidate files from that one slug (`FabOperatorStatePath(FabOperatorSlug(SocketPath(server)))` for fab's; `operator.StatePath` applies the same slug to rk's), falling back to slug `default` for both when the query errors (matching fab) and never surfacing the failure. `FabOperatorStatePath` validates path-safety by construction (non-empty, no `/`, no NUL — every `/` was already replaced, so traversal is structurally impossible) rather than `ValidSlug`'s socket-name alphabet (a socket path may legally contain `.`). The rule is pinned in `docs/specs/cron.md` § Watchlist (upt2).

**`rk cron list --json` is a fab-kit read contract.** fab-kit's operator clock (`operator_clock.go`) runs `rk cron list --json` and reads the envelope's `result` array to find the operator-tick entry — the row whose `target` equals `role:operator`, name `operator tick` as the tiebreak — and reads `id`, `name`, `target`, `muted`, `muted_until` to drive `rk cron mute`; its derived-schedule reconcile compares the structured `schedule` (`kind`/`interval`/`min`/`max`) against what it intends before applying a change through `rk cron edit` (§ In-Place Edit), whose schedule flags are `add`'s and so write the same `kind`/`interval`/`min`/`max` vocabulary the list emits (`--idle-every <d>` lands as `{kind: backoff, min: d, max: d}`). Those keys and the `target` summary string are therefore cross-repo stable, as is the envelope nesting itself; `schedule_summary` is the one field with a declared removal (§ CLI) (r5ao) (260911-ehm2-cli-json-read-verbs). The `wake_on` shape (`{event, scope, debounce}`, `null` when unset) is part of the same contract; fab's seed passes the wake flags through `rk cron add … --wake-on agent-state-change … --pinned` and reads the block back on the same listing (§ Operator-Tick Entry Ownership) (ntde, pfo3).

## Requirements

### Requirement: Tolerant entry-file load
Loading a server's entry file SHALL ignore unknown keys (including the retired `anchor:` and `suppress_while:` keys), SHALL skip an invalid entry with a per-entry diagnostic without failing the file, SHALL treat an absent file as an empty entry set with no error, and SHALL treat a whole-file parse failure as an empty set plus a diagnostic — a corrupt file MUST never abort a tick. Mutation helpers MUST refuse to mutate a corrupt file and MUST write atomically.

#### Scenario: Mixed file loads the good, diagnoses the bad
- **GIVEN** an entry file with one valid entry, one entry with an unknown schedule kind, and a top-level unknown key
- **WHEN** loaded
- **THEN** the valid entry is returned, the invalid entry appears only in diagnostics, and no error is returned

### Requirement: Stateless deterministic evaluation
`Evaluate` SHALL hold no package-level mutable state and perform no I/O; two calls with equal inputs MUST return deep-equal results. An effectively-muted entry (flag or live lease) MUST skip with a `muted` diagnostic distinguishing the two forms (`entry is muted` / `entry is muted until <RFC3339>`).

### Requirement: Mute lease semantics and write rules
`Entry.EffectivelyMuted(now)` SHALL return `Muted || (MutedUntil > 0 && now.Unix() < MutedUntil)` and SHALL be the single muted rule across evaluator, API, and CLI list. `SetMuteLease` SHALL set `muted_until` AND clear `muted`; `SetMuted(true)` SHALL set `muted` AND clear `muted_until`; `SetMuted(false)` SHALL clear both; all three SHALL share the atomic read-modify-write and refuse a corrupt file. Lease expiry SHALL require no write and no wake — the next evaluation reads an expired lease as unmuted. `rk cron mute <id> --for <dur>` SHALL lease until now+dur (a positive Go duration; a usage error with `--off`), printing `muted <id> until <RFC3339 local>`; bare `mute` stays indefinite; `--off` clears both. (upt2) Under `--json` the three forms instead print exactly one envelope document: `result` `{id, muted: true, until}` on the lease form (`until` the same RFC3339 string the human line prints — present only there), `{id, muted: true}` on the bare form, `{id, muted: false}` on `--off`; a failing RunE gets its `{"ok":false}` envelope from `execute()`'s central writer. (260911-fr5t-cli-spawn-and-steer-receipts)

#### Scenario: Live lease suppresses, expired lease fires
- **GIVEN** an entry with `muted_until = now+60s` and a due schedule
- **WHEN** evaluated at `now`
- **THEN** no fire is emitted and the diagnostic reads `muted — entry is muted until …`
- **AND GIVEN** the same entry evaluated at `now+61s`, **THEN** the fire is emitted and no file write occurred

### Requirement: Backoff anchor-join
A `backoff` entry SHALL fire on the ladder `anchor + min·(2ⁿ − 1)` with per-gap cap `max` — `min == max` collapses it to a flat "every `min` of quiet" idle reminder — where the effective anchor is derived by `JoinAnchor` from the raw idle epoch joined against the entry's `ScheduleHistory` (own log lines strictly newer than the newest `rescheduled` line, so an edit restarts the ladder from the raw epoch instead of ingesting pre-edit deliveries as rungs): an epoch within `attributionWindow` of the latest own delivery continues the trailing own-delivery streak; a non-attributed epoch resets to rung 0 with the epoch as anchor. The schema carries no anchor field — the ladder is keyed on the target pane's idle epoch by definition. The streak walk SHALL be seeded from the newest own-delivery gap as the largest rung whose ladder gap is ≤ gap + `seedSkew` (one `DefaultTickInterval`), so a clean own-delivery streak of any length reconstructs to its ladder rung; a gap too small for any rung SHALL seed a single-delivery streak. An implementation deriving the ladder from the raw epoch alone MUST fail the package's tests, and so MUST one whose seed subtracts a tolerance from the gap. (9aup)

#### Scenario: Attributed epoch continues the ladder
- **GIVEN** `min: 60s, max: 30m`, deliveries at T+1m and T+3m, and a raw idle epoch 5s after the T+3m delivery
- **WHEN** evaluated
- **THEN** the next fire is T+7m (rung 3), not T+3m+1m; **AND GIVEN** a raw epoch 10m after the T+3m delivery, **THEN** the rung resets and the next fire is epoch+60s

#### Scenario: A three-delivery streak climbs, and an alternation escapes
- **GIVEN** `min: 60s, max: 30m` and deliveries at T+1m, T+3m, T+7m with an attributed epoch
- **WHEN** evaluated
- **THEN** the ladder is anchor T, rung 3, next fire T+15m — not rung 2 / T+9m
- **AND GIVEN** the delivery history `0, 2m, 6m, 8m, 12m, 14m` replayed forward, **THEN** successive gaps read 4m, 8m, 16m, 30m, 30m, 30m, … — the cap holds
- **AND GIVEN** deliveries at +1, +3, +7, +15, +31, +61, +91m (the last two gaps capped), **THEN** the ladder is anchor T, rung 7, next fire +121m — not rung 6 / +93m

### Requirement: Cron-kind due math with bounded windows
A `cron`-kind entry SHALL fire when the latest occurrence in (anchor, now] — the anchor per the `everyAnchor` rule, occurrences via `ParseStandard` + `Schedule.Next` in the daemon's local time — lies within `DefaultCronGrace` (2m) for `immediate` and `skip-if-busy` entries or `DefaultHoldWindow` (2h) for `when-idle` entries, carrying `DueAt` = the occurrence. With `catch_up: once` the latest occurrence SHALL be due with no lateness bound — at most one late fire per gap, carrying `DueAt = now` (exempt from the hold bound); an on-time occurrence carries `DueAt` = the occurrence even with catch-up set. A stale occurrence without catch-up SHALL surface in `EvalResult.Missed`, and the tick SHALL append exactly one `missed` line per gap — mute-gated (a muted entry suppresses it silently), target-independent (no `if_absent` disposition), advancing the anchor. Occurrence walks MUST be bounded — a minute-granularity binary search over the existence probe `Next(t) ≤ now`, never an unbounded scan from an ancient anchor. Every `Fire` SHALL carry `DueAt` (`every`: anchor+interval; `backoff`: ladder next-fire; `cron`: the occurrence; `once`, wake and catch-up late fires: `now`).

#### Scenario: On-time fire, gap miss, catch-up
- **GIVEN** `{kind: cron, expr: "*/5 * * * *"}`, last own log line at 10:00:30, now 10:05:20
- **WHEN** evaluated
- **THEN** a schedule fire is emitted with `DueAt` 10:05:00 (within the 2m grace)
- **AND GIVEN** now 10:09:00 with no log line after 10:00:30, **THEN** no fire is emitted and exactly one `missed` line is appended for the gap — subsequent ticks append nothing until the next occurrence
- **AND GIVEN** the same entry with `catch_up: once`, **THEN** one late fire is emitted with `DueAt = now`, and after its log line the next due is the next future occurrence

### Requirement: One-shot receipt and removal

A stored `once` entry requires either a positive `at` or an untimed `plan-done` trigger. The operator-loop entry uses a repeating schedule. An unmuted one-shot fires when its deadline or matching event is due, provided its history is readable and no receipt has spent it.

#### Scenario: Recovery from deferred removal
- **GIVEN** a one-shot with a spending receipt still in the log and its id still in the entry file
- **WHEN** a tick runs after log rotation or a daemon restart
- **THEN** the receipt suppresses delivery and the tick removes the entry when the schedule, creator, and entry-file lock allow it

### Requirement: Wake-on delta with cold-start degradation
A `wake_on: agent-state-change` entry SHALL compare a per-entry fingerprint that excludes its own resolved local target pane (the full entry-server fingerprint for foreign or unresolved targets), SHALL fire only when the diff contains an actionable transition (a pane moving to `waiting` or `idle`, a pane vanishing, or any state other than `active`), SHALL advance its cursor without firing on a diff of only `→ active` transitions, SHALL hold (not fire, previous observation kept) an actionable edge while `now − lastOwnDelivery < debounce`, and MUST treat an absent/corrupt cursor as a cold start — no edge fire that tick, cursor rewritten, never an error.

#### Scenario: Own target flip is not an edge
- **GIVEN** an entry whose local target resolved to `%683`, cursor observation `%685=active`, states `{%683: active, %685: active}`
- **WHEN** evaluated
- **THEN** no fire, no diagnostic, the cursor is unchanged

#### Scenario: Worker completion fires, worker start does not
- **GIVEN** cursor observation `%685=active`
- **WHEN** `%685` reads `idle` and the entry's newest own delivery is ≥ `debounce` ago
- **THEN** one `wake` fire and the cursor advances
- **AND GIVEN** cursor observation `%685=idle` **WHEN** `%685` reads `active` **THEN** no fire, `wake-ignored-transition`, cursor advances — even inside the hold window

#### Scenario: Hold after own delivery
- **GIVEN** `debounce: 60s`, the entry's newest own log line at T, an actionable edge
- **WHEN** evaluated at T+20s
- **THEN** no fire, `wake-debounced`, the old observation is kept
- **AND WHEN** evaluated at T+70s **THEN** the edge fires

### Requirement: Live-server filter before any socket touch
The tick SHALL derive its server set from the live-socket-probed enumeration and MUST NOT issue any tmux command for a server outside that set; entry files for dead servers are skipped with a diagnostic only. Foreign targets outside that set SHALL be unresolved without a tmux probe. The package MUST NOT construct its own tmux `exec` calls — all tmux interaction routes through `internal/tmux` behind the `TmuxSeam` interface.

#### Scenario: Dead server's entry file is never probed
- **GIVEN** entry files for servers `live1` and `dead1` where only `live1` enumerates
- **WHEN** a tick runs
- **THEN** facts are gathered and fires evaluated for `live1` only, and zero tmux commands target `dead1`

### Requirement: Idempotent, serialized tick
A tick SHALL take the non-blocking flock on `cron/.lock` before evaluating; when the lock is held elsewhere it MUST exit cleanly and quietly — no fires, no log writes, no error. Repeating schedules may re-fire after a restart. A one-shot with a spending receipt remains spent across restarts.

### Requirement: Delivery log as derivation source
Each non-held delivery outcome SHALL append exactly one JSON line (`{ts, entry, target, reason, outcome}`); a held outcome MUST append nothing (a `delivery-held` diagnostic is recorded instead) so anchors and the backoff streak join are unchanged by holds and the fire is due again next tick — with the deliberate counter-example that a `skip-if-busy` drop logs `skipped-busy: <state>` precisely so the anchor advances to the skipped due point; a stale cron occurrence SHALL append exactly one `missed` line per gap; a `when-idle` hold past `DefaultHoldWindow` SHALL append `held-expired`; an edit that changes schedule or deliver SHALL append exactly one `rescheduled` line (`Reason: edit`, no target — § In-Place Edit); the parser SHALL expose per-entry last-delivery (`LastDelivery`, outcome-agnostic) and the trailing own-delivery streak while skipping unparseable lines, plus `ScheduleHistory` (own lines strictly newer than the newest `rescheduled` line, boundary excluded — the `JoinAnchor` view); an append past the 512 KiB cap SHALL atomically trim to the newest tail cut at a line boundary and retain older receipts for stored entry ids. If the set of stored ids is unknown, the writer SHALL defer trimming.

### Requirement: Daemon ticker invoker
A `Ticker` SHALL invoke `Tick` at `DefaultTickInterval` (30s), bound to the serve context, with panic recovery per iteration (a panic logs and skips the iteration) and a per-tick context timeout. Each iteration SHALL consult the `cron_ticker` setting (bool, default true, live) — when off, the iteration skips without tmux or disk work; when re-enabled, ticking resumes without a restart. Startup MUST follow the snapshotter's best-effort posture: a state-dir resolution failure disables ticking with a Warn, never blocking serving.

### Requirement: Injection-engine delivery with when-idle holds and skip-if-busy drops
Delivery SHALL use the unattended injection engine on `rk-cron-send`.
A typed draft or unidentified composer SHALL apply the fire's bounded hold
or skip policy before paste. Busy checks for `when-idle` and `skip-if-busy`
apply to `active` and `waiting`. Held outcomes append no log line, while
`skipped-busy` and `held-expired` advance the schedule as logged drops.
See § EngineDeliverer. (lx0f)

### Requirement: if_absent dispositions
Due-but-target-unresolved fires SHALL surface in `EvalResult.Absent` (emitted exactly like resolved fires, with an empty pane). `Tick` SHALL apply `skip` (log `skipped-absent`), `notify` (fail-silent notifier + `notified-absent`), and `respawn` per the disposition table: role/session target with a `respawn` argv ⇒ run it via the `RunRespawn` exec seam; session target without an argv ⇒ the `SessionRespawner` seam on a live target server, with a notify fallback for an unavailable server or a nil seam; role target without an argv ⇒ notify-degrade with a `respawn-uncommanded` diagnostic; pane target ⇒ notify-degrade always. Logged dispositions SHALL advance recurring anchors. On the absent path, only a successful command respawn leaves a one-shot pending.

### Requirement: Caller-supplied respawn argv
The `respawn` argv SHALL execute as an argument slice via `exec.CommandContext` (never a shell string) through the `Deps.RunRespawn` seam (nil ⇒ the production default), under `DefaultRespawnTimeout` (90s), with the user's home directory as the exec's cwd (the daemon has no project cwd; where the respawned operator WINDOW opens is `rk operator -L`'s own derivation — the recorded `@rk_srv_operator_root` launch directory when still valid, home as its fallback) and the daemon's TMUX-scrubbed environment; `{server}` in any element SHALL be substituted with the delivery server by `RespawnArgv(fire)`. An absent target server still permits caller-supplied argv. Exit 0 ⇒ `respawned` — or `respawned (kickoff undelivered: <reason>)` when the output tail carries the launcher's `kickoff: undelivered` line, still `respawned`-prefixed for orphan/rate classification — with NO delivery that tick; anything else ⇒ `respawn-failed: <detail>` with the error and a ≤200-byte output tail. Validation SHALL reject a present-but-empty argv and an empty `argv[0]`; `ValidateRespawnIntent` SHALL require the argv at add time for role/pane targets with `if_absent: respawn` (session targets keep the resume default) — enforced by `cron.Add` (the API's 400) and the CLI (a usage error), deliberately NOT in `validate()` so an existing on-disk entry in that state keeps loading and degrades to notify at fire time. The respawn command owns its own idempotency. (upt2)

#### Scenario: `{server}` substitution and failure detail
- **GIVEN** an absent role fire whose entry has `respawn: ["rk","operator","-L","{server}"]` on server `runKit`
- **WHEN** the tick disposes it
- **THEN** the exec seam receives `["rk","operator","-L","runKit"]`, the outcome is `respawned`, and no delivery is attempted
- **AND GIVEN** the command exits 1 printing `boom`, **THEN** the outcome is `respawn-failed: …boom…` and the anchor still advances

### Requirement: Idle restart for one-shot role targets

A positive `fresh_after` SHALL require a one-shot role target with `if_absent: respawn` and an argv. A stale fire MUST have been idle for at least the threshold and have no pending receipt. The tick MUST recheck the idle epoch and verify the single-pane window before retirement. The same tick MUST hold later fires for the retired pane and decline retirement after an earlier delivery attempt to that pane. See § Stale Role Targets.

#### Scenario: Two one-shots target one stale role
- **GIVEN** two due one-shots target the same stale pane
- **WHEN** the first retires the window and respawns the role
- **THEN** the first has one pending receipt and the second is held without a receipt
- **AND** a later tick resolves the revived role, applies each delivery policy, and removes each spent one-shot

#### Scenario: A delivery precedes a stale candidate
- **GIVEN** another fire reaches the same target server and pane earlier in the tick
- **WHEN** the stale candidate reaches retirement with its pane still idle
- **THEN** the tick logs a `fresh-declined` diagnostic and applies the candidate's normal delivery policy

#### Scenario: Respawn fails after retirement
- **GIVEN** the tick retires a stale pane
- **WHEN** the respawn argv fails
- **THEN** the failure receipt is pending and the next tick can use the absent-target policy if the role is still missing

### Requirement: Session-target respawn mechanics
The production SessionRespawner SHALL source the resume from the target server's recently-closed ring — the first (newest) record whose `AgentRef` matches the target session ref — and SHALL escalate (one fail-silent notify naming entry + server, outcome `respawn-failed`, no window created) on no matching record, a provider without the `can.resume` capability (the notify names the CLI), a ref failing the `gigfacts.ValidChatRef` floor, or a record cwd outside a git repo. The spawn SHALL go through the riff chat seam in checkout mode at the record cwd with plain resume (`Chat`/`ChatMode: ChatResume` — `gig start session --resume <chat> --`, never a fork); on success it SHALL re-stamp the record's `@rk_win_*` options and drop the consumed ring record (both best-effort, neither failing the respawn). Delivery SHALL run through `inject.DeliverWhenReady` and SHALL deliver the fire text; a pre-paste composer hold applies the fire's hold or skip policy. Other readiness or send errors SHALL escalate with a `readiness:`/`send:` phase-prefixed `respawn-failed`. A restored window SHALL be marked independently of the delivery outcome for same-tick orphan GC. The seam requires a live target server, a session target, `if_absent: respawn`, and an empty argv.

### Requirement: The daemon tick seeds the loop entry, the launcher never touches cron
The cron tick SHALL seed the `run: operator-loop` entry and mute the local legacy typed `operator tick` entries only for a live server whose rk operator state file exists, and SHALL sweep muted local legacy entries away on any live server whose cron file holds a loop entry. `rk operator` (the launcher) SHALL NOT read or write the cron state directory, and no `rk cron` verb creates a loop entry. An existing loop entry (muted or not) MUST NOT be re-seeded or rewritten. The tick also removes spent one-shots and expired orphans under their respective guards. (pfo3)

#### Scenario: Launcher on an empty server
- **GIVEN** a server whose cron state dir has no `role:operator` entry and no rk operator state file
- **WHEN** `rk operator` (or `rk operator -L <server>`) opens the operator window
- **THEN** the state dir is unchanged and no seed warning appears on stderr
- **AND** the entry appears on fab's next reconcile (`fab operator clock sync` at `/fab-operator` Init)

#### Scenario: Seeding follows rk's state file
- **GIVEN** a server with fab's `operator tick` role entry and no rk operator state file
- **WHEN** ticks run
- **THEN** the cron file is byte-unchanged
- **AND** after `rk operator adopt` (or `track add`, or `check`) creates the rk file, the next tick adds the loop entry and the typed entry reads `muted: true`
- **AND** after the user mutes the loop entry and unmutes the typed one, later ticks change nothing

#### Scenario: The legacy sweep removes muted entries only
- **GIVEN** a cron file with a loop entry, a muted legacy operator-tick entry A, and an unmuted legacy entry B
- **WHEN** the tick runs
- **THEN** A is removed, B remains, and the log gains exactly one `expired-legacy` line for A
- **AND** a file with no loop entry is not rewritten

### Requirement: Loop entries are target-less and follow a log-derived ladder
A `run: operator-loop` entry SHALL fire with an empty `PaneID` and bypass target resolution and `EvalResult.Absent`. Its next scheduled fire SHALL be the earliest of the log-derived ladder deadline and any pending idle-floor crossing. The evaluator SHALL suppress muted entries and entries with a live run window. The wake fingerprint SHALL exclude every run-window pane. Non-loop backoff entries MUST use the idle-epoch `JoinAnchor` rule.

#### Scenario: Quiet checks climb the ladder
- **GIVEN** a loop entry `min 3m max 24m` whose newest non-`no change` line is `ran …` at T, followed by `no change` lines at T+3m and T+9m
- **WHEN** evaluated at T+20m
- **THEN** the next fire is T+21m (k = 2, a 12m gap after T+9m), so the entry is not due, and at T+21m it is due

#### Scenario: Non-zero exits and probe failures climb the ladder
- **GIVEN** a loop entry `min 3m max 24m` whose own log ends `ran · …`, `run-failed: exit 1 · 4s`, `run-failed: exit 1 · 3s`, `check-failed: …`
- **WHEN** the next fire is projected
- **THEN** k = 3 and the next fire is the last line's time + 24m (rung 3 of min 3m / max 24m, capped at max), not + 3m
- **AND** a final `skipped-busy: run r1` ends the climbing streak

#### Scenario: An exit-zero run with no outcome resets the ladder
- **GIVEN** a climbing streak followed by `run-failed: no outcome line · 4s` at T
- **WHEN** the next ladder deadline is derived
- **THEN** the ladder is at rung zero and the deadline is T + `min`
- **AND** the line counts as a failure for push deduplication and toward the rate cap

#### Scenario: An idle-floor crossing makes the loop due at maximum backoff
- **GIVEN** a loop at its maximum ladder gap and a tracked pane whose idle-floor crossing T follows the ledger's last check
- **WHEN** the schedule is evaluated at T while the crossing is pending
- **THEN** the loop is due with reason `schedule` at its current rung and the live API projects T as `nextFire`
- **AND** a check that records `last_check_at` at or after T settles the crossing

#### Scenario: Off-schedule lines never stretch a gap past max
- **GIVEN** a loop entry `min 3m max 24m` with `ran …` at T followed by ten wake-fired `no change` lines 70 s apart, the last at T+10m30s
- **WHEN** the next fire is projected
- **THEN** it is T+10m30s+24m — never later than `max` after the newest own line

#### Scenario: A run in flight suppresses the fire
- **GIVEN** a due loop entry and a live run window
- **WHEN** the tick evaluates
- **THEN** no fire is emitted, a `run-in-flight` diagnostic is recorded, and a pending wake edge is kept for after the run

### Requirement: A wake marker fires the loop once
`WriteWakeMarker` SHALL write `cron/<slug>.wake` as exactly one line `<unix-ts> <reason>\n`, atomically at mode 0600; the reason SHALL be trimmed, empty SHALL become `manual`, control characters and reasons over 120 runes SHALL be rejected with nothing written. For each live server with a pending marker the tick SHALL pass its reason to `Evaluate`, which SHALL emit one loop fire with reason `trigger:<reason>` — after the muted and in-flight suppressions, which win — and the tick SHALL delete the marker once that fire is emitted, before the runner is called, including when the fire is rate-capped. The marker MUST be left in place for a muted loop entry, a run in flight, a server with no loop entry, and a server that is not live. A marker whose content does not parse SHALL still fire as `trigger:manual`.

#### Scenario: A marker fires once
- **GIVEN** a live server with a loop entry that is not otherwise due and a marker `<ts> manual`
- **WHEN** the tick runs
- **THEN** the runner is called once with `Reason == "trigger:manual"`, the logged line carries that reason, and the marker is gone
- **AND** a second tick with no new marker does not fire the trigger again

#### Scenario: A marker waits
- **GIVEN** a marker on a server that is not live, or on a live server whose run window is alive or whose loop entry is muted
- **WHEN** the tick runs
- **THEN** no trigger fire is emitted and the marker file is still present

### Requirement: The tick transcribes run outcomes before evaluating
Per live server the tick SHALL call `LoopTranscribe` after gathering facts and before `Evaluate`, append each returned line itself (stamping its time), and report each durably appended — or already-present — run id through `LoopLogged`. A run id already in the log MUST NOT get a second line, and a failed append MUST leave the run unmarked so the next tick retries it.

#### Scenario: Daemon killed mid-run
- **GIVEN** the daemon was killed mid-run and the wrapper recorded its end while no daemon ran
- **WHEN** a fresh daemon's first tick runs
- **THEN** exactly one `ran · … · …` line is appended for that run and its record reads `logged: true`, and a second tick appends nothing for it

### Requirement: Any-role targets
A role target SHALL accept ANY `@rk_win_role` value: resolution SHALL scan the target server for a window whose `StoredRole()` equals the entry's role (diagnostics `no window carries role <role>` / `role window %s: %v`), `--role` SHALL accept any non-empty whitespace-free value, and the auto-capture ladder SHALL target `{kind: role, role: <value>}` whenever the caller window carries any non-empty role. `RoleOperator` SHALL remain only where a call site names the operator role literally (the operator-window lookup in `push_url.go`). (upt2, pfo3)

#### Scenario: Non-operator role resolves
- **GIVEN** a window stamped `@rk_win_role=reviewer` and an entry `target: {kind: role, role: reviewer}`
- **WHEN** facts are gathered
- **THEN** the target resolves to that window's agent pane and its typed `WindowInfo.Role` is empty
- **AND GIVEN** `rk cron add x --every 1h --role "a b"`, **THEN** a usage error and no file write

### Requirement: Fab operator file slug mirrors fab (display only)
The watchlist/staleness/tracked-list read SHALL select ONE of two operator state files per fetch: rk's `<state home>/operator/<slug>.yaml` when it exists on disk (even empty or corrupt — a corrupt one yields nil and never falls back), else fab's `FabOperatorStatePath(FabOperatorSlug(SocketPath(server)))`. `tmux.SocketPath` queries `#{socket_path}` (argv slice, bounded); the pure `cron.FabOperatorSlug` SHALL mirror fab's rule exactly — escape `-`→`--` FIRST, strip the leading `/`, replace `/`→`-`, empty ⇒ `default` — and a query failure SHALL degrade to slug `default` for both candidates with no error surfaced. `FabOperatorStatePath` SHALL validate by construction (non-empty, no `/`, no NUL). The slug rule is a cross-repo contract pinned in `docs/specs/cron.md` § Watchlist: fab-kit owns its file; rk mirrors the slug. The read path SHALL NOT create, lock, convert, or write either file and SHALL NOT adopt on read. rk MUST NOT read either file for control (no fire decision depends on it). (upt2)

#### Scenario: Socket-path slug table
- **GIVEN** socket path `/tmp/tmux-1001/runKit`
- **WHEN** `FabOperatorSlug` runs
- **THEN** it returns `tmp-tmux--1001-runKit`; and `/tmp/tmux/1000/default` → `tmp-tmux-1000-default`; `""` → `default`
- **AND GIVEN** a fab state file at `fab/operator/tmp-tmux--1001-runKit.yaml` with a `tracked:` item whose `scope.pane` is `%5`, **WHEN** `FetchSessions` runs against `runKit`, **THEN** the window holding `%5` reports `monitored: true` and `operatorLastTickAt` is populated
- **AND GIVEN** an rk state file at `<state home>/operator/tmp-tmux--1001-runKit.yaml` beside that fab file, **THEN** the rk file is the source and fab's is not read; **AND** an rk file with `tracked: []` yields `operatorTracked: []`, not fab's list; **AND** a corrupt rk file yields no `operatorTracked` key and no watchlist join, with no fall back to fab's file; **AND** with no rk file, fab's file is read exactly as above

### Requirement: Orphan TTL expiry
`tickServer` SHALL consider an unpinned `session` or `pane` entry for expiry when its target is unresolved in the tick's facts and its derived orphan age reaches `OrphanTTL` (7 days). An absent target server counts as unresolved. Muted entries remain eligible. Orphaned-since MUST derive from the trailing absent run in the pre-disposition log snapshot. Resolved-class `delivered*` and `respawned*` lines terminate the run. `rescheduled` lines are skipped in the walk, and `created_by.at` is the fallback only for an entry with no log lines. The entry file stores no orphaned-since value. A successful respawn exempts the entry for that tick.

Before removing a candidate, the GC MUST reread the entry file under the directory lock. The stored entry with that ID MUST still be unpinned and match the candidate's `Target` and `CreatedBy`. A declined removal leaves the file untouched and emits no expiry record or diagnostic. A successful expiry SHALL append one `expired-orphan` line without sending a push notification. Explicit `Remove` SHALL delete by ID regardless of the pin. (b0nz)

#### Scenario: Orphan expiry truth table
- **GIVEN** an unpinned `session` entry unresolved for 8 days
- **WHEN** the tick runs
- **THEN** the entry is gone from the intent file and its newest log line is `expired-orphan`
- **AND GIVEN** the same entry but `pinned: true`, **THEN** it survives every tick
- **AND GIVEN** the entry is pinned after the tick loads it, **THEN** it survives with `pinned: true` and no `expired-orphan` line
- **AND GIVEN** a `muted`, unpinned entry unresolved ≥ 7d, **THEN** it expires
- **AND GIVEN** an entry whose respawn succeeded this tick, **THEN** it is not expired regardless of history

### Requirement: Circuit breakers
Before delivery, `Tick` SHALL suppress a fire at or past `DefaultTargetRatePerHour` (30 trailing-hour log lines within the entry server, keyed on target server and pane ID for resolved fires or entry ID for absent and loop fires) with a logged `rate-capped` outcome AND a `slog.Warn`. `Add` SHALL refuse past `MaxEntriesPerServer` (50) with a named-cap error, and evaluation SHALL process only the first cap-many entries of an oversized file with `entry-cap-exceeded` diagnostics.

### Requirement: CLI server resolution and slug validation
The entry-file-scoped verbs (`add`, `edit`, `list`, `rm`, `mute`, `pin`) SHALL resolve their tmux server as: explicit `-L/--server` wins, else the caller's own server from the original `$TMUX` socket basename, else `default`; the resolved name MUST pass `cron.ValidSlug` before any path is built. `tick` MUST reject an explicitly-set `-L` with a usage error — it sweeps every live server by design.

#### Scenario: Caller-socket resolution, tick refuses `-L`
- **GIVEN** a shell inside a tmux pane on socket `/tmp/tmux-1001/work,12,0`
- **WHEN** `rk cron list` runs with no `-L`
- **THEN** the entry file for slug `work` is read
- **AND** `rk cron tick -L work` exits non-zero with a usage error naming the flag

### Requirement: `add` schedule-flag and write contract
`rk cron add <prompt>` SHALL require exactly one schedule flag — `--every` (a positive Go duration), `--idle-every` (a positive Go duration, sugar for a flat backoff ladder: the entry file records `{kind: backoff, min: <dur>, max: <dur>}` — no schema field, no evaluator change, and renderers keep showing the on-disk truth `backoff 3m→3m`), bare `--backoff` (`min 60s`/`max 30m` defaults; `--min`/`--max` without `--backoff` are a usage error, including alongside `--idle-every`), `--cron` (a 5-field expression in the daemon's local time, validated at add time via `ParseStandard` — a non-parsing expression fails the add, the field-count pre-check firing first as a friendlier usage error; `--catch-up once`, a usage error without `--cron` or with any other value, opts into one late fire after a gap), `--in` (a positive relative duration), `--at` (a future RFC 3339 timestamp), or `--once` (an untimed plan subscription). The shared `cronScheduleFromFlags` parser names all seven flags in the add mutual-exclusion error. A new one-shot MUST default to `when-idle` and retain any explicit delivery policy. `--deliver`/`--if-absent` values MUST be validated against the schema's closed sets at parse time, and every write MUST go through `cron.Add`. Success prints the assigned id and a one-line entry summary on stdout — the schedule summary renders the expression with any catch-up (`cron <expr> (catch-up once)`), the timer deadline (`once <RFC 3339>`), or the subscription (`once on plan-done <group>`). The `add` and parent `cron` help SHALL state that the payload is prompt text typed into the target agent's chat (via the injection engine, submitted with Enter), never run as a command; the `--idle-every` help SHALL contrast it with `--every` (the count restarts on genuine activity; the clock's own deliveries never restart it). (9aup)

#### Scenario: Mutual exclusion and enum validation
- **GIVEN** `rk cron add "check PRs" --every 1h --backoff`
- **WHEN** parsed
- **THEN** the command exits non-zero with a mutual-exclusion usage error
- **AND GIVEN** `--deliver sometimes`, **THEN** the command exits non-zero naming the valid values and the entry file is untouched

### Requirement: Creator auto-capture and default target
Inside a tmux pane, `add` SHALL store `created_by: {pane: $TMUX_PANE, at: now}`, filling `session` with the caller pane's parsed `@rk_pane_agent_session` ref whenever one is stamped (regardless of the selected target kind), and SHALL default the target down the role → session → pane ladder: `role:<value>` when the caller's window carries any non-empty `@rk_win_role`, else `session:<ref>` when the caller pane carries a parseable session ref, else `pane:$TMUX_PANE`; a failed option read MUST degrade to the next rung, never abort. Explicit `--role <role>` / `--session <ref>` / `--pane %N` (the three mutually exclusive, each validated at parse time — the session ref against `tmux.ValidAgentSessionRef`, the role non-empty and whitespace-free) override auto-capture; outside tmux (`$TMUX_PANE` unset) an explicit target flag is REQUIRED — the command MUST NOT guess a target.

#### Scenario: Role window, agent pane, plain pane, outside tmux
- **GIVEN** an agent pane `%12` in a window with no role whose `@rk_pane_agent_session` carries `claude:4fe2…`, on server `work`
- **WHEN** `rk cron add "tick me" --every 5m` runs
- **THEN** the stored entry has `target: {kind: session, session: 4fe2…}` and `created_by: {session: 4fe2…, pane: "%12", at: <now>}`
- **AND GIVEN** a plain pane (no session ref), **THEN** the entry targets `{kind: pane, pane: "%12"}` and `created_by.session` stays empty
- **AND GIVEN** the same command from the window carrying `@rk_win_role=operator`, **THEN** the target is `{kind: role, role: operator}` (with `created_by.session` still filled when the pane carries a ref)
- **AND GIVEN** `$TMUX_PANE` unset and no target flag, **THEN** the command exits non-zero telling the caller to pass `--role`, `--session`, or `--pane`

### Requirement: `list` derives from disk only
`rk cron list` SHALL read only the entry file and the delivery log — zero tmux commands — rendering one row per entry (id, name, schedule summary, target — `operator loop` for a loop entry — deliver, flags, last-fired) or, under `--json`, the same records nested under `result` in the standard rk envelope on stdout (`{"ok":true,"result":[…]}` on success, `{"ok":false,"error":{"code","message"}}` on failure with `ok` mirroring the exit code — the convention in [architecture/cli](/run-kit/architecture/cli.md)). FLAGS SHALL render `muted(<remaining>)` for a live lease, `muted` for the indefinite flag, and `pinned`; `--json` SHALL report the effective `muted` and carry `muted_until` (omitempty, live leases only). Under `--json`, `schedule` SHALL be an object `{kind, interval?, min?, max?, expr?, catch_up?, at?}` (`kind` always present, parameters `omitempty`, durations as `time.Duration.String()`); `wake_on` SHALL be an object `{event, scope?, debounce?, group?}` or JSON `null`, never omitted; `if_absent` SHALL be the stored string verbatim (`""` when unset); `respawn` SHALL be the stored argv verbatim (`[]` when unset, never `null`); a loop entry's `target` SHALL read `operator loop` and its record SHALL carry a `run` key mirroring the on-disk one (omitted for typed entries). Foreign target summaries SHALL carry the `@<server>` suffix and every JSON record SHALL carry `target_server`, empty for local or target-less entries. The `schedule_summary` field SHALL carry the table's rendering, including `once <RFC 3339>` for timers, for one release. An absent or empty file yields an empty listing with exit 0; corrupt entries surface as stderr diagnostics without failing the listing.

#### Scenario: Each schedule kind carries only its own parameters
- **GIVEN** entries `{kind: every, interval: 1h}`, `{kind: backoff, min: 60s, max: 30m}` with `wake_on: {event: agent-state-change, scope: server, debounce: 2m}` and `respawn: ["rk", "operator", "-L", "{server}"]`, and `{kind: cron, expr: "0 9 * * *", catch_up: once}` with no `wake_on`
- **WHEN** `rk cron list --json` runs
- **THEN** the records under the envelope's `result` carry schedules exactly `{"kind":"every","interval":"1h0m0s"}`, `{"kind":"backoff","min":"1m0s","max":"30m0s"}`, and `{"kind":"cron","expr":"0 9 * * *","catch_up":"once"}`
- **AND** the backoff record's `wake_on` is `{"event":"agent-state-change","scope":"server","debounce":"2m0s"}` and its `respawn` is the four-element argv with `{server}` intact, while the other two records carry `"wake_on": null` and `"respawn": []`

### Requirement: Single-entry mutation verbs
`rk cron rm <id>` SHALL remove via `cron.Remove`; `mute <id> [--for <dur>] [--off]` SHALL set the indefinite flag via `cron.SetMuted`, lease via `cron.SetMuteLease(now+dur)`, and unset (`--off`) both via `cron.SetMuted(false)`; `pin <id> [--off]` SHALL set/unset via `cron.SetPinned`. An unknown id MUST exit non-zero with `no entry <id>` on stderr; each success prints a one-line confirmation on stdout (`muted <id> until <RFC3339 local>` for a lease, `muted <id>` / `unmuted <id>` for the flag).

### Requirement: `edit` in-place schedule/policy replacement
`rk cron edit <id>` SHALL replace the fields its flags name and keep the rest: the six timed or repeating schedule flags are mutually exclusive via the shared `cronScheduleFromFlags` parser (zero schedule flags keeps the stored schedule; `--min`/`--max` without `--backoff` is a usage error even when the stored schedule is a backoff), `--deliver`/`--if-absent` are validated with the same enum helper as `add`, `--respawn` replaces the whole argv, `--wake-on <event>` replaces the whole `wake_on` block (the `server`/`60s` defaults fill an omitted knob; `none`/`off` clears it), and a switch to a non-respawn policy clears `respawn` and `fresh_after`. The flag `--fresh-after 0` clears the threshold. A bare `edit <id>` MUST fail with the usage error `nothing to edit — pass a schedule flag, --deliver, --name, --if-absent, --respawn, --fresh-after, or --wake-on` (exit 2); target and creator are immutable (`--role`/`--session`/`--pane` are not defined and fail as unknown flags, exit 2; the help states the immutability rule). The write SHALL go through `cron.Edit` — the tick-flock hold (contention past the 2 s retry budget ⇒ `cron tick in progress — retry`, exit 1), the validated merge via `updateEntry` (identity fields `ID`/`Target`/`CreatedBy`/`Muted`/`MutedUntil`/`Pinned` byte-for-byte untouched), and exactly one `rescheduled` log line (`Reason: edit`, no target) only when the merged schedule or deliver differs from the stored values (edits limited to `wake_on` or `fresh_after` append no log line). Success prints one stdout data line `edited <id> <name> [<schedule summary> -> <target summary>]`; an unknown id MUST exit 1 with `no entry <id>`. (9aup, ntde)

#### Scenario: Schedule edit resets the anchors
- **GIVEN** an `every 1h` entry, **WHEN** `edit <id> --idle-every 3m` runs, **THEN** the stored schedule is `{backoff, 3m, 3m}`, every other field is unchanged, exactly one `rescheduled` line exists, and the success line shows `backoff 3m→3m`
- **AND GIVEN** a name-only edit, or a re-set of the identical schedule, **THEN** no log line is appended

### Requirement: Agent-state `wake_on` flags on `add` and `edit`
`rk cron add` and `rk cron edit` SHALL accept `--wake-on agent-state-change`, `--wake-scope <scope>` (only `server`, the default), and `--wake-debounce <dur>` (default `60s`, MUST be `≥ 0`), parsed and validated by the shared `cronWakeOnFromFlags` helper — enum checks via `cronAddValidateEnum`, all failures usage-classified (exit 2, state dir untouched). `--wake-scope`/`--wake-debounce` without `--wake-on` SHALL be a usage error, detected via `Flags().Changed` so an explicit default-value knob still errors. `add --wake-on <event>` SHALL persist `wake_on: {event, scope, debounce}` built from the three flags; without the flag the file MUST omit the `wake_on:` key. `edit --wake-on <event>` SHALL replace the whole block with the defaults filling any omitted knob; `edit --wake-on none` (alias `off`) SHALL clear the block so the file drops the key, and `none`/`off` combined with a knob SHALL be a usage error; `add` MUST reject `none`/`off`. A wake_on-only edit MUST append no `rescheduled` line (`cron.Edit` compares `Schedule`/`Deliver` only). (ntde)

#### Scenario: add persists the block or omits the key
- **GIVEN** a stubbed cron dir
- **WHEN** `rk cron add "operator tick" --backoff --role operator --wake-on agent-state-change` runs
- **THEN** the stored entry carries `wake_on: {agent-state-change, server, 60s}`; with `--wake-scope server --wake-debounce 2m` the block is `{agent-state-change, server, 2m}`; and without `--wake-on` the file has no `wake_on:` key
- **AND GIVEN** an unknown event, an unknown scope, a negative debounce, or a knob without `--wake-on`, **THEN** the exit is 2 and the state dir is untouched

#### Scenario: edit replaces the whole block, clears it, and logs nothing
- **GIVEN** a stored entry with `wake_on: {agent-state-change, server, 2m}`
- **WHEN** `rk cron edit <id> --wake-on agent-state-change` runs
- **THEN** the block is `{agent-state-change, server, 60s}` (the default fills the omitted knob) and the log gains no `rescheduled` line
- **AND WHEN** `rk cron edit <id> --wake-on none` (or `off`) runs, **THEN** the reloaded entry has no `wake_on`, the file drops the key, and the entry's other fields are untouched; `none` plus a knob exits 2

### Requirement: `tick` invoker posture
`rk cron tick` SHALL wrap `cron.Tick` with zero-value `Deps` under a bounded context; a held lock MUST exit 0 quietly with no output; otherwise stdout carries a one-line summary (servers swept, fires, diagnostics count). With no `Deliverer` wired, fires record outcome `no-deliverer`.

### Requirement: `GET /api/cron` derived-facts projection
`GET /api/cron?server=<slug>` SHALL return `{"entries": [...], "deliveries": [...]}` — each entry's intent fields with the derived facts (`nextFire`/`rung`/`orphaned`/`orphanedSince`/`expiresAt`/`lastFired`) computed by `cron.DeriveEntry` (the API layer MUST NOT reimplement schedule math), plus the recent delivery log projected most-recent-first, capped at the named `maxCronDeliveries` constant, each line carrying `{ts, entry, name, target, reason, outcome}` with `name` from the live entry when present and the stored log name otherwise. Positive one-shot lateness SHALL appear as `late` in whole seconds. `muted` SHALL report the effective state (`EffectivelyMuted` at request time) and `mutedUntil` SHALL be emitted only while the lease is live; the schedule SHALL carry no `anchor` key. An absent or empty entry file gives an empty `entries` array and an absent or empty log gives an empty `deliveries` array, both at HTTP 200; corrupt-entry diagnostics SHALL be logged server-side and never surfaced to the client. A `cron`-kind entry SHALL report its next occurrence as `nextFire`; an entry whose expression fails to parse SHALL omit `nextFire`. A timed one-shot reports `schedule.at` and derives its next fire from that deadline until spent. A plan subscription projects `wakeOn.group` and leaves both times unset. Its receipt carries the `event` ID. The projection SHALL include `target.server` on foreign entries, `targetServer` on their logged fire dispositions, and `freshAfter` on entries with a threshold.

### Requirement: cron mutation routes
`POST /api/cron/create` SHALL accept optional `target.server` and `freshAfter` and validate and persist via `cron.Add`. The handler sets `created_by.at` to the current time and returns 201 with the created entry on success. `Add` errors other than `ErrEntriesBusy` return 400 with the error text, including the `ValidateRespawnIntent` gate and the `deliver` closed-set check.

`POST /api/cron/delete` takes `{"id"}` and calls `cron.Remove`. `POST /api/cron/mute` takes `{"id", "muted", "for"?}` and calls `cron.SetMuted` or `cron.SetMuteLease`. True with no `for` sets the indefinite flag and clears the lease. True with a valid positive `for` leases the mute until now+`for`. An unparsable or non-positive `for` returns 400. False clears both. `POST /api/cron/pin` takes `{"id", "pinned"}` and calls `cron.SetPinned`. These three routes return 404 for an unknown id and 200 `{"ok": true}` on success.

`POST /api/cron/edit` takes `{"id", schedule?, deliver?, name?, ifAbsent?, respawn?, freshAfter?}` and SHALL partial-merge present keys via `cron.Edit`. Absent keys keep their values and `schedule` replaces the whole schedule. `respawn: []` clears the argv. An empty or zero duration clears `freshAfter`. A switch to a non-respawn policy clears both via `cron.Edit`. The route returns 400 for `target`, `createdBy`, `muted`, or `pinned` keys or a merged-entry validation failure (`EntryValidationError`). An unknown id returns 404, `ErrEditContention` returns 409, and success returns 200 with the updated entry in the `create` response shape. (9aup)

All five routes SHALL return 409 with `cron entries busy — retry` for `ErrEntriesBusy`. Delete, mute, pin, and edit return 500 for remaining store errors. Every successful mutation SHALL wake the SSE hub explicitly because an entry-file write emits no tmux control-mode event. (b0nz)

### Requirement: tolerant watchlist read
`cron.ParseOperatorState`/`cron.ReadOperatorState` SHALL parse an operator state file (rk's or fab's) tolerantly — an absent or corrupt file degrades to `(zero, false)`, never an error; a non-list `tracked:` yields no items. Every `tracked:` element that is a map with a non-empty string `id` SHALL be kept — pane-less, done, paused, or scope-less alike (a missing or non-map `scope` keeps the item with empty scope fields) — in list order, with `Notes` from the `notes:` list in file order (a non-map element or an empty `text` skipped; a `kind: note` item with `text` and no notes gets one synthesized `user` note at `updated_at`, else `added_at`, with the text trimmed), `Refs` from `scope.refs` (string elements only, `nil` when absent), `Paused` from `paused == true`, and `DoneAt`/`AddedAt`/`UpdatedAt` via `parseTickAt` (`null`/absent/unparseable ⇒ 0). `OperatorState.WatchlistEntries()` SHALL return exactly the pane-bearing, not-done subset (`Pane != ""`, `DoneAt == 0`) sorted by ID — `paused` and `kind` SHALL not filter. When the `tracked` key is absent the legacy `monitored:` map SHALL be parsed as before (one-release dual read — `Kind == ""` items, sorted by key); when it is present the map SHALL be ignored. The reader SHALL write neither file, and rk SHALL never write the fab-owned file.

#### Scenario: Tracked list read
- **GIVEN** a state file whose `tracked:` list holds a `fab-change` item with `scope.pane: '%180'` and `done_at: null`, a `note` item with `scope: {refs: [y60c]}` and a `text` but no pane and no notes, and a pane-bearing item with `done_at` set
- **WHEN** `ParseOperatorState` runs
- **THEN** `Items` holds all three in list order — the note with its `Refs` and one synthesized `user` note carrying its `text` — while `WatchlistEntries()` holds exactly the first item, with `Kind: fab-change` and its scope fields
- **AND GIVEN** `monitored: {legacy: {pane: "%1"}}` beside `tracked: []`, **THEN** no items are returned

## Design Decisions

### The clock is told, never infers
**Decision**: The only suppression of a fire is the entry's own `muted`/`muted_until`, written through `rk cron` verbs; cron never reads an operator state file to decide whether a fire is emitted (the files feed the watchlist projection only).
**Why**: rk parsing fab's private state-file schema for control is a CLI-layering violation (rk owns the tmux/agent substrate, fab owns choreography) with two concrete bugs behind it — a slug-rule mismatch that silently suppressed every fire on every server, and a `trackedLen` heuristic that counted a finished autopilot as tracked. Inversion of control keeps fab's knowledge in fab: fab TELLS the clock through the clock's own verbs (mute / lease / unmute).
**Rejected**: fixing only the file-path mismatch while keeping the guard read — restores the flawed coupling, and every future fab schema change becomes a latent cron regression in rk.
*Introduced by*: 260909-upt2-cron-decoupling-mute-lease

### Lease, not plain mute, for "my loop is alive"
**Decision**: `rk cron mute <id> --for <dur>` sets `muted_until` (unix seconds); expiry needs no write — the evaluator reads an expired lease as unmuted on the next tick.
**Why**: the in-session operator loop wants "I'm alive, hold off" semantics: a renewed lease lapses on its own when the loop dies, so the cron backstop resumes with no further call — the dead-man's-switch shape the staleness banner already uses. A plain mute would outlive a crashed operator and the incident class would return.
**Rejected**: plain mute + unmute on stop (loses the backstop on a crash); a heartbeat file (a new state store, Constitution II).
*Introduced by*: 260909-upt2-cron-decoupling-mute-lease

### `kind: backoff` carries no anchor field
**Decision**: the backoff schema is `{kind, min, max}`; bare `--backoff` selects the 60s→30m defaults with `--min`/`--max` refining them. The ladder is keyed on the target pane's idle epoch by definition — the mode switch is the schedule kind itself (`every` is the non-backoff mode).
**Why**: the anchor-join math never read the field; a field with one legal value that names nothing invites operator-specific readings.
**Rejected**: renaming the anchor to `target-idle` (still a field with one legal value); an `--anchor` flag (ceremony without choice).
*Introduced by*: 260909-upt2-cron-decoupling-mute-lease

### Respawn is a caller-supplied argv with `{server}`
**Decision**: `respawn: [argv...]` on the entry runs via `exec.CommandContext` through the `Deps.RunRespawn` exec seam (90s timeout, home-dir cwd for the exec itself, daemon env); the operator entry says `rk operator -L {server}`, whose own launch derivation picks the operator window's directory (the recorded `@rk_srv_operator_root` launch directory when still valid, home as the launcher's fallback); session-resume stays the no-command default for session targets.
**Why**: how to bring a target back is the creator's knowledge, not the clock's; the argv form keeps Constitution I (no shell strings) and lets any consumer respawn any role, with fab's launch knowledge living in fab's own entry.
**Rejected**: a per-role launch registry (more machinery than one field); a built-in operator respawner (fab knowledge inside the cron daemon); dropping the session-resume default (loses shipped behavior for no gain); a generic defensive re-probe in the tick (the command owns its idempotency — `rk operator` is already a per-server singleton).
*Introduced by*: 260909-upt2-cron-decoupling-mute-lease

### Command respawn leaves the payload for the next resolved fire
**Decision**: A successful respawn command appends `respawned` and leaves delivery to the next resolved fire. One-shot receipts for this branch carry `pending: true`.
**Why**: The command handles the fresh session's kickoff. A later tick resolves the agent and delivers the scheduled payload through the normal delivery path.
**Rejected**: a persisted kicked-off flag on the entry or in a sidecar (an intent file is the wrong place for a runtime fact, and the branch split already encodes it).
*Introduced by*: 260909-upt2-cron-decoupling-mute-lease

### Retirement requires a single-pane role window
**Decision**: Retire the role window only when the agent is its sole pane. Tmux checks the count in the kill queue.
**Why**: Other panes can contain user work. A role-marked window left behind after pane-only retirement can cause find-or-create launchers to reuse the shell.
**Rejected**: Killing only the agent pane or killing a multi-pane window.
*Introduced by*: 261207-s4j5-cron-fresh-after-idle-restart

### Idle restarts require one-shot role targets
**Decision**: Restrict `fresh_after` to one-shots with a role target and a caller-supplied respawn command.
**Why**: The pending one-shot receipt carries the owed payload across retirement. A replacement window can carry the same role, while pane and session identities can change.
**Rejected**: Repeating schedules that advance their anchor on respawn, and targets whose identity disappears during retirement.
*Introduced by*: 261207-s4j5-cron-fresh-after-idle-restart

### The idle restart threshold belongs to the entry
**Decision**: Each entry opts in with an explicit idle threshold. The CLI documents `1h` as the choice matching Claude Code's prompt cache.
**Why**: The creator knows the target harness and its cache lifetime.
**Rejected**: A cron-wide default or a settings key for the threshold.
*Introduced by*: 261207-s4j5-cron-fresh-after-idle-restart

### Pane actions constrain retirement for the whole tick
**Decision**: Track retired panes and attempted deliveries by target server and pane ID across entry files.
**Why**: An evaluated target may point to a retired pane, and a successful submit can precede the agent's active state stamp.
**Rejected**: Using the rechecked idle state as the sole decision about other fires in the sweep.
*Introduced by*: 261207-s4j5-cron-fresh-after-idle-restart

### Operator state files read only for display, slug mirrored from fab
**Decision**: `FabOperatorStatePath` stays for the fab fallback of the watchlist/staleness projection, deriving the file name via `tmux.SocketPath` + the pure `cron.FabOperatorSlug` that copies fab's slugify (`-`→`--` first, strip leading `/`, `/`→`-`, empty ⇒ `default`); the rule is pinned in the spec as a cross-repo contract, and a query failure degrades to slug `default`.
**Why**: the watched marks (the underbar + `opr` register) and the stale warning are projection, not control; mirroring the slug is cheaper than a second file format and fixes the same-term-two-meanings bug ("server-slug" resolved differently in the two repos) at its source.
**Rejected**: asking fab-kit to write server-name-keyed files (socket-path keying is deliberately collision-free across socket dirs); reading the file for fire suppression (the CLI-layering violation this change removes).
*Introduced by*: 260909-upt2-cron-decoupling-mute-lease

### Existence of rk's file is the source switch
**Decision**: rk's operator file existing on disk makes it the sole source, even when empty or corrupt; fab's file is read only while no rk file exists.
**Why**: After adopt (or the first `rk operator track add`), rk's file is the ledger. Falling back to fab's frozen file would present stale items as live.
**Rejected**: Falling back whenever rk's file is empty or corrupt, which would resurrect the pre-adopt ledger.
*Introduced by*: 261111-0982-operator-tasks-rk-state-notes

### Extend the tolerant cron reader instead of `operator.Load`
**Decision**: The display read stays `cron.ParseOperatorState` (tolerant map parse), extended with notes. Path choice lives in `internal/sessions`.
**Why**: rk's schema is fab's ported `tracked:` list, so one tolerant reader serves both files. `operator` already imports `cron`, so `cron` cannot import `operator`.
**Rejected**: Reading via `operator.Load`, which errors on parse failure and would put two reader shapes behind one surface.
*Introduced by*: 261111-0982-operator-tasks-rk-state-notes

### Anchor-join as a log-derived streak
**Decision**: rung = trailing streak of the entry's own deliveries whose following idle-epoch observations were attributed (within `attributionWindow` after a delivery); a non-attributed epoch resets rung 0 / anchor = epoch.
**Why**: the pre-delivery idle epoch is unrecoverable once tmux overwrites the option, so the log is the only durable record; the streak formulation is a pure function of (raw epoch, log) — both on disk, per the spec's statelessness requirement.
**Rejected**: persisting the effective anchor in a sidecar (a live-state store — Constitution II violation, and drift-prone); raw-epoch ladder (the self-resetting-ladder bug the plan's standing rule exists to reject).
*Introduced by*: 260906-3jtn-cron-core-evaluator

### Seed the streak walk from the largest fitting rung
**Decision**: the streak walk's seed is `largestRungWithGapAtMost(min, max, gap + seedSkew)` — the largest rung whose ladder gap fits inside the newest own-delivery gap plus one poll of jitter (`seedSkew = DefaultTickInterval`, 30s); a gap too small for any rung seeds a single-delivery streak; at the cap, each further capped gap counts as one more rung at the cap instead of a descent.
**Why**: lateness (a late poll, a daemon restart) only ever inflates an observed gap — a genuine rung-r gap is observed as `gapAfter(r) + [0, jitter]`, never smaller — so adding the jitter bound and taking the largest fitting rung is the one direction that never under-seeds, and a clean streak of any length reconstructs to its true rung.
**Rejected**: the smallest rung whose gap reaches `gap − attributionWindow` — with `attributionWindow` (120s) equal to the rung-1→2 gap at the default `min`, every three-delivery streak under-seeds by one rung, the walk stops a delivery early, and the operator ladder pins at rungs 2↔3 (a 2m/4m alternation that never decays toward `max`; an idle operator was ticked ~20×/hour for five hours instead of 2×/hour). `attributionWindow` is the epoch-attribution window, not a gap tolerance, and keeps that single role.
*Introduced by*: 260909-ts8e-backoff-ladder-rung-seeding

### Wake cursor as a seed-cache-class sidecar
**Decision**: the `wake_on` previous-observation fingerprint persists at `<slug>.cursor.yaml`; corrupt/absent = cold start (no edge fire that tick), rewritten every tick.
**Why**: a state-delta needs a previous observation; entry files must stay intent-only; Constitution II's seed-cache carve-out covers never-authoritative, droppable files.
**Rejected**: fingerprint in the entry file (runtime fact in an intent file); in-memory only (breaks the every-invoker-is-equivalent stateless contract).
*Introduced by*: 260906-3jtn-cron-core-evaluator

### Wake fingerprints exclude the entry's own local target
**Decision**: `Evaluate` renders a per-entry fingerprint from the shared state map with the entry's resolved target pane removed when local. The cursor stores that view.
**Why**: the entry's own delivery makes the target busy, and that flip is caused by the clock — with the target in the fingerprint every tick had a ~30–50 % chance of causing the next one, so ticks arrived in 30 s pairs and quadruples. This is the same principle as the backoff anchor-join rule.
**Rejected**: one server-wide fingerprint with fires suppressed by the target's state — cannot distinguish "target busy because of us" from "target busy because a worker finished"; a cursor migration for the new rendering — one spurious wake per entry after deploy is absorbed by tick idempotency.
*Introduced by*: 260909-4gt7-cron-wake-self-exclusion

### Debounce is hold-after-own-delivery
**Decision**: the wake hold window is measured from the entry's newest own delivery-log line (`LastDelivery`), not from the previous observation's age; classification runs before the hold so an ignored-only diff always advances the cursor.
**Why**: under a 30 s poll the previous observation is always older than any sub-poll debounce, so an observation-age hold is unreachable and the field in every entry file does nothing; the question the hold answers is "did we just act on this entry".
**Rejected**: deleting the `debounce` field — it exists in every entry file and hold-after-delivery is genuinely useful once the self-trigger is gone.
*Introduced by*: 260909-4gt7-cron-wake-self-exclusion

### `→ active` is not a wake edge
**Decision**: a transition to `waiting` or `idle`, or a pane vanishing, fires; a transition to `active` (including a pane first appearing as `active`) advances the cursor without firing; unknown state values fail open toward firing.
**Why**: an agent starting work never needs the target's attention; a completion or a question does. With several workers active the operator would otherwise be ticked every poll.
**Rejected**: fire only on `→ waiting` — the operator's autopilot depends on noticing completions, and the backoff anchor is the operator's own idle epoch, so worker completions would otherwise wait up to the 30 m rung.
*Introduced by*: 260909-4gt7-cron-wake-self-exclusion

### `muted` as a schema field
**Decision**: add `muted: bool` to the entry schema (default false); the evaluator skips muted entries.
**Why**: the spec fixes mute as a first-class verb (`rk cron mute`, `POST /api/cron/mute`, the UI toggle) and states the file changes on mute — the flag must live in the intent file.
**Rejected**: a separate muted-ids sidecar (splits intent across files for no gain).
*Introduced by*: 260906-3jtn-cron-core-evaluator

### Delivery boundary at the `Deliverer` interface
**Decision**: `Tick` computes fires, resolves targets, and calls a caller-supplied `Deliverer`; injection, `when-idle` gating, `if_absent` handling, and circuit breakers live behind the interface in the production `EngineDeliverer`, which substitutes in without touching evaluation.
**Why**: matches the cron clock plan's core/delivery split; keeps every core function testable without tmux delivery; the log-append and cursor-write choreography still exercises end-to-end in tests via the fake.
**Rejected**: stubbing `internal/inject` calls directly in the core (drags delivery scope into the core; injection gating decisions belong with the deliverer).
*Introduced by*: 260906-3jtn-cron-core-evaluator

### `cron list` never touches tmux
**Decision**: `list` derives from the entry file + delivery log only; no next-fire/rung/orphan columns.
**Why**: any tmux command against a dead socket resurrects it (the zombie-server rule); next-fire/rung need live facts, derived behind the HTTP surface instead (`GET /api/cron`, § HTTP API).
**Rejected**: probing live servers for next-fire in the CLI (zombie hazard + duplicates the HTTP API's derivation).
*Introduced by*: 260906-bi3v-rk-cron-cli

### List `--json` mirrors the on-disk schema keys
**Decision**: the structured `--json` fields use the entry file's own YAML key names (`kind`, `interval`, `min`, `max`, `expr`, `catch_up`, `wake_on`, `if_absent`, `respawn`) in snake_case, with durations as `time.Duration.String()`; `wake_on`/`respawn`/`if_absent` are always present (`null` / `[]` / `""`) while the schedule's parameters are `omitempty`.
**Why**: consumers compare these values against what they intend to write (fab-kit's derived-schedule reconcile), so sharing the schema vocabulary with the file and with `rk cron edit` (which writes through the same `cron.Schedule`) leaves nothing to keep in sync; one duration encoding across rk's JSON surfaces (the API already uses `d.String()`); the top-level fixed key set is the record's existing contract, and the per-kind parameter subset is the schedule's.
**Rejected**: parsing `schedule_summary` (a rendering, not a contract); integer-seconds durations (diverges from both the API and the YAML marshaller); reusing the API's camelCase `cronScheduleJSON` (different package and casing convention); a structured `target` (fab-kit matches the summary string and nothing asked for it).
*Introduced by*: 260910-r5ao-cron-list-structured-json

### `schedule_summary` is a one-release compatibility field
**Decision**: the display string the `schedule` key carried before it became an object survives under `schedule_summary` for one release, then is removed; the table's SCHEDULE column reads it so human output is unchanged.
**Why**: the `schedule` type change is the one non-additive part of the structured contract; the summary keeps any string-reading consumer working through one release without holding two encodings of one fact forever.
**Rejected**: dropping the string immediately (no grace period for unknown consumers); keeping it indefinitely (two encodings of one fact).
*Introduced by*: 260910-r5ao-cron-list-structured-json

### Mute/pin unset via `--off`
**Decision**: `mute <id> [--for <dur>] [--off]` and `pin <id> [--off]`; no `unmute`/`unpin` verbs.
**Why**: smallest surface satisfying the spec's mute toggle plus the lease; maps 1:1 onto `SetMuted`/`SetMuteLease`/`SetPinned(bool)`.
**Rejected**: separate un-verbs (doubles the surface); toggle-on-repeat (non-idempotent scripts).
*Introduced by*: 260906-bi3v-rk-cron-cli

### Outside-tmux adds require an explicit target
**Decision**: `$TMUX_PANE` unset + no `--role`/`--pane` ⇒ hard error.
**Why**: the `rk role` posture — a typed command must not guess a target; auto-capture without a pane has nothing to capture.
**Rejected**: defaulting to `role:operator` (writes intent against a server the caller may not mean).
*Introduced by*: 260906-bi3v-rk-cron-cli
### Held outcomes never reach the delivery log
**Decision**: `Outcome.Held` outcomes skip the log append; the hold is cross-tick retry via unchanged anchors. The `skip-if-busy` drop (`skipped-busy`, `Held` unset) is the deliberate counter-example — a busy-pane outcome that MUST be logged because advancing the anchor is its purpose (see "`skip-if-busy` is a logged, non-held outcome on the deliver axis").
**Why**: the log is the anchor-derivation source (`every` last-line, backoff streak join) — logging a held attempt advances anchors and silently delays the fire by a full period; not logging makes re-evaluation the retry mechanism for free. A drop has no retry to realize, so it needs the opposite treatment: the logged line IS the anchor advance.
**Rejected**: logging held attempts with an outcome filter in the schedule math (touches the pinned derivation semantics for no gain); in-tick waiting for idle (violates the short-lived-tick contract).
*Introduced by*: 260906-kl1g-daemon-ticker-cron-delivery; `skipped-busy` counter-example 260910-9aup-cron-idle-every-skip-if-busy

### Held wake edges retain their original observation
**Decision**: A non-loop wake that holds keeps its triggering fingerprint
and original due time. A matching log disposition retires the pending
marker against that fingerprint, including across a restart.
**Why**: An agent can become busy between evaluation and delivery or have
a draft in its composer. That hold leaves the wake's work pending.
Reconciliation against the original observation preserves later worker
edges and subjects them to the ordinary debounce.
**Rejected**: Advancing the wake cursor on a hold, replaying a settled
wake, and retiring the marker against the latest fingerprint. The restart
replay demonstrates that the last approach consumes another worker's edge.
*Introduced by*: 261206-lx0f-inject-delivery-robustness

### `when-idle` busy predicate is `active | waiting`
**Decision**: hold on `active` and `waiting`; pass `idle` and unknown ("") to the unattended composer guard.
**Why**: matches the operator request-lane busy gate (`api/operator.go`); typing into a `waiting` pane would stack a payload behind a pending question; hookless agents can still expose a recognizable composer.
**Rejected**: treating unknown lifecycle state as a busy state, which would strand hookless agents with a recognized composer.
*Introduced by*: 260906-kl1g-daemon-ticker-cron-delivery

### Rate-cap identity for resolved and unresolved fires
**Decision**: The trailing-hour count uses the target server and pane ID for resolved fires and the entry ID for absent and loop fires. The count uses the entry server's log.
**Why**: Pane IDs can coincide on different servers. Absent fires have no resolved pane and their notify path needs the cap.
**Rejected**: a separate notify-cursor sidecar (the pulse plan's design, obsoleted by the spec's "the rate cap covers notify throttling").
*Introduced by*: 260906-kl1g-daemon-ticker-cron-delivery

### The consumer owns the typed operator-tick entry; rk is substrate
**Decision**: rk defines the cron schema and evaluator and exposes the verbs; the typed operator-tick entry's whole lifecycle — seed, mute/unmute, schedule and deliver tuning — belongs to fab's clock reconcile, keyed on the `role:operator` row (the "one operator per server" radio invariant `@rk_win_role=operator` makes role-target presence the drift-proof idempotency key, and it survives a user renaming, muting, or hand-tuning the entry). `rk operator` is launcher-only and rk carries no copy of the typed entry's field values. The target-less operator-loop entry is the separate, daemon-seeded exception (§ Daemon seeds on the rk state file).
**Why**: a second seeder in rk is a frozen mirror of fab's policy constants — every tuning (ladder bounds, deliver policy, wake debounce) would need a lockstep rk release, or a fresh server ticks on the old policy until fab's first reconcile converges it; one owner ends the cross-repo tax and the overlap window.
**Rejected**: keeping an rk seed as a fallback for a fab that predates its own seed (re-creates the two-owner drift; an old fab's `/fab-operator` Init already STOPs loudly on a missing entry, so the failure is visible, not silent); a fab minimum-version probe in `rk operator` (new launcher surface for a transitional case, and fab's release history inside rk); a name/payload match or a reserved entry id as the key (breaks on rename; special-cases `Add`'s uniform random assignment).
*Introduced by*: 260906-kbbh-operator-tick-seed-respawn (the key); 260912-pfo3-drop-operator-tick-seed (the ownership)

### Respawn seams are nil-safe with a byte-identical degrade
**Decision**: `Deps.RunRespawn` (the caller-supplied argv exec; nil selects the production `runRespawnExec`) and `Deps.SessionRespawner` (session targets without an argv; nil keeps the notify-degrade path byte-for-byte), each consulted only for `if_absent: respawn` on its branch of the disposition switch.
**Why**: mirrors the `Deliverer`/`Notifier` seam shape — the disk/logic core stays testable via fakes while production wires the real implementations in `serve.go`; the per-kind gates live at explicit branches in the disposition switch.
**Rejected**: overloading `Deliverer` to also handle absent-fire respawn (conflates resolved-fire delivery with absent-fire disposition — different inputs and failure semantics).
*Introduced by*: 260906-kbbh-operator-tick-seed-respawn; session seam 260908-f89x-cron-session-targets-gc; argv seam 260909-upt2-cron-decoupling-mute-lease

### Escalate-don't-wait for respawn walls
**Decision**: A composer hold during session resume uses the fire's hold or
skip policy. Other readiness or send errors call the fail-silent notifier
and return `respawn-failed`. The tick performs no in-tick retry or judgment
round. (The argv respawn has no readiness classification to gate on — its failure detail comes from the process exit and output tail.)
**Why**: the judgment-round carve-out exists for a human-attended dispatch loop; the daemon tick has no human to answer a wall, and the spec's ladder rule is that the clock never auto-answers walls — escalation to a human is the only safe posture.
**Rejected**: cross-tick readiness retry without escalation (a silently-stuck respawn defeats the backstop's purpose); auto-answering common wall patterns (the spec's explicit prohibition).
*Introduced by*: 260906-kbbh-operator-tick-seed-respawn

### Derivation logic lives in `internal/cron`, not the `api` package
**Decision**: `DeriveEntry` (next-fire/rung/orphaned/last-fired) is an exported function in `internal/cron`; the `GET /api/cron` handler is a thin JSON translation layer over it.
**Why**: `internal/cron` already owns every piece of the underlying math (`JoinAnchor`, `Ladder.NextFire`, `everyAnchor`, `LastDelivery`); keeping the derivation there matches the existing package boundary and keeps the projection logic testable independent of HTTP.
**Rejected**: inlining the derivation in `api/cron.go` — duplicates package-private schedule math or forces exporting internals purely for one caller.
*Introduced by*: 260907-1jm6-cron-api-derivations

### Watchlist staleness attaches to every `ProjectSession`
**Decision**: `OperatorLastTickAt`/`OperatorStale` populate identically on every session returned for one server, rather than only the `Hidden` operator session.
**Why**: simpler consumer contract — no special-casing to locate the `Hidden` session first; the repeated bytes are negligible (one int64 + one bool × a handful of sessions per server).
**Rejected**: attaching only to the `Hidden` operator session — matches its "operator row's own data source" precedent more narrowly, but forces every consumer to filter for it first.
*Introduced by*: 260907-1jm6-cron-api-derivations

### `pin` rides the same HTTP contract as `mute`
**Decision**: `POST /api/cron/pin` takes `{"id", "pinned"}` and calls `cron.SetPinned`. It shares the mute route's 404 for an unknown id, 409 for entry-lock timeout, and 200 `{"ok": true}` with an SSE hub wake on success.
**Why**: the entry detail sheet's pin row (the spec's alarm-app anatomy — [ui/cron-console-tabs](/run-kit/ui/cron-console-tabs.md)) needs a pin mutation reachable from the browser; mirroring mute's contract keeps the mutation surface uniform and adds no new response shape.
**Rejected**: keeping `cron.SetPinned` CLI-only (strands the mobile sheet's pin row); a differently-shaped pin body (diverges from the mute precedent for no reason).
*Introduced by*: 260907-yxen-mobile-cron-activity-feed

### The pin route waited for a consumer
**Decision**: pin's HTTP endpoint exists only because a browser consumer appeared — the CLI-only posture held while no caller needed pin over HTTP and gave way when the mobile detail sheet became that caller. `POST /api/cron/edit` lands on a DECLARED consumer instead of a shipped one: the run-kit UI's future edit surface is named as the consumer at ship time, and the route goes in with the verb so both surfaces ride the shared `cron.Edit` helper from day one.
**Why**: speculative HTTP surface is avoided by policy (minimal surface, Constitution IV); the CLI-only stance was conditional ("no consumer"), and the condition expired rather than the principle breaking. For edit, the declared-consumer variant is the same policy with the condition relaxed one notch — the UI consumer is committed work, and splitting verb/route would duplicate the helper choreography or drift it.
**Rejected**: adding the route preemptively ahead of any consumer (speculative surface); silently overwriting the earlier CLI-only entry (a reversal recorded in place keeps the decision's history legible, FKF §3.3).
*Introduced by*: 260907-yxen-mobile-cron-activity-feed; edit-route amendment 260910-9aup-cron-idle-every-skip-if-busy

### Delivery history rides the existing `GET /api/cron` endpoint
**Decision**: recent deliveries project as a sibling `deliveries` array on the existing `GET /api/cron` response, not a new endpoint.
**Why**: Constitution IV (minimal surface) and the one-thin-read-endpoint pattern both favor extending; `handleCronList` already holds the parsed log (`cron.ReadLog`), so the projection is a pure slice of loaded data, not a new code path.
**Rejected**: a separate `GET /api/cron/log` endpoint (doubles the read surface for data always consumed alongside `entries`).
*Introduced by*: 260907-yxen-mobile-cron-activity-feed

### Notify deep-links target the Cron segment, not a specific entry
**Decision**: the cron notify deep-link is `/{server}/{operatorWindowNum}?tab=cron`, with no entry id in the URL; the helper is split into an exported pure `PushURL(server, windowID)` builder plus the unexported `operatorPushURL` resolver so the session respawner's escalation (which resolves windows through its own seam) reuses the builder without new `Deps` surface.
**Why**: the spec's notification deep-links to the quake terminal's log tab, not to a specific entry's detail sheet; the pure/seam split keeps `internal/cron`'s exported surface minimal and each half unit-testable through its existing fake.
**Rejected**: carrying `&entry=<id>` to auto-open a detail sheet (speculative surface beyond the stated requirement); one monolithic resolver (forces the `cmd/rk` caller through the tick's seam it doesn't hold).
*Introduced by*: 260907-yxen-mobile-cron-activity-feed

### Watchlist staleness threshold is 15 minutes
**Decision**: the named constant `DefaultWatchlistStaleThreshold` (15m) gates `OperatorStale`.
**Why**: the spec names `last_tick_at` as "the single staleness timestamp" but gives no number; a named constant keeps the value a one-line change.
**Rejected**: a short-fuse (120s-class) loop-liveness threshold — that answers a different, much-shorter-fuse question ("is the in-session loop still ticking") and would false-trip watchlist staleness constantly.
*Introduced by*: 260907-1jm6-cron-api-derivations

### The loop entry, not last_tick_at, is the watchdog once it exists
**Decision**: when the server's cron file holds a `run: operator-loop` entry, `internal/sessions.operatorLoopLiveness` supplies the watchdog: `OperatorLastTickAt` is the entry's newest delivery (`DeriveEntry`'s `LastFired`) and `OperatorStale` is true only when its next due fire (`DeriveEntry`'s `NextFire`, the `LoopLadder` math) is overdue by more than `DefaultWatchlistStaleThreshold`. Two states are never stale: an effectively-muted entry, and a run in flight (a launch writes no line and the evaluator skips the entry while the run window lives, so a run longer than the threshold would otherwise look overdue) — the run-window probe (`tmux.ListOperatorRunWindows`) runs only when the entry would read stale, and a failed probe keeps the stale verdict. The parsed entries file and log are cached per server on (mtime, size), so a fetch re-parses only after a write. Without a loop entry the state file's `last_tick_at` rule stands.
**Why**: rk's operator state file never carries `last_tick_at`, so after adopt the old rule read 0 and the banner could never show; and the loop's ladder idles up to 24m, so "last fire older than 15m" would flag a healthy idle loop.
**Rejected**: writing `last_tick_at` into rk's state file on every fire (a write per tick for a fact the delivery log already holds); a fixed age threshold above the ladder max (couples the watchdog to one seed's max).
*Introduced by*: PR #1143 (direct change, no fab intake)

### Plain resume, not fork, for session respawn
**Decision**: session respawn composes the chat seam's `ChatResume` — `gig start session --resume <cli>:<id> --` — never a fork.
**Why**: the entry targets this session id; the SessionStart hook re-stamps the resumed pane with the same id, so the entry resolves again on the next fire — a fork mints a fresh id and the entry stays orphaned forever.
**Rejected**: fork + rewriting the entry's target to the new id — mutates intent with a runtime fact, and a rewrite failure orphans permanently.
*Introduced by*: 260908-f89x-cron-session-targets-gc

### Orphaned-since derives from the delivery log
**Decision**: trailing-run derivation over the entry's log lines (resolved-class `delivered*`/`respawned*` prefixes terminate the run; `created_by.at` fallback); no schema field.
**Why**: Constitution II and the spec's rule that runtime facts are never entry-file fields; log trimming degrades expiry conservatively later, never premature.
**Rejected**: an `orphaned_since` entry-file field — contradicts the spec's mutation set (add/rm/pin/mute) and turns intent into a state store.
*Introduced by*: 260908-f89x-cron-session-targets-gc

### First delivery after a session resume is the fire text
**Decision**: the session respawner delivers `Fire.Text()` directly once ready, including the event line when present.
**Why**: resume restores the conversation's context, so the fresh-session "never the bare tick" rationale (no tick convention in context) does not apply; no kickoff is defined for arbitrary sessions.
**Rejected**: a synthetic preamble/kickoff — adds a convention no payload author expects; payloads are idempotent and self-contained by contract.
*Introduced by*: 260908-f89x-cron-session-targets-gc

### Hold bound as drop-with-visible-history
**Decision**: A `when-idle` fire with a fixed `DueAt` logs `held-expired` when the busy hold exceeds `DefaultHoldWindow` (2h). One-shots use the current tick time as `DueAt` and can wait through an outage or a long busy period.
**Why**: recurring schedules lose nothing (the next due period fires normally) and stale payloads never land mid-task hours later; the bound derives from `Fire.DueAt`, keeping evaluation stateless.
**Rejected**: A fixed hold deadline for one-shots would discard their only delivery after an outage. Forced delivery would interrupt a busy or waiting agent.
*Introduced by*: 260908-qyin-cron-schedule-completions

### Receipt identity and spent one-shot cleanup
**Decision**: Match receipts by entry id and fire time for timers, or by entry id and a nonempty event ID for plan subscriptions. Keep receipts while the id is stored and sweep spent entries after logging each tick's dispositions.
**Why**: Entry ids can be reused and edit-log appends can fail. The time binds a receipt to its timer. A subscription receipt records which event spent it and survives event-history trimming. Keeping the receipt until removal lets the next tick recover a delayed cleanup without another delivery.
**Rejected**: Using the newest `rescheduled` line as the receipt boundary depends on that append succeeding. Inline-only removal leaves no recovery path after an interrupted tick.
*Introduced by*: 261205-nq9p-cron-one-shot-timer

### Expression math via robfig/cron/v3, parse+next only
**Decision**: depend on `github.com/robfig/cron/v3` for `ParseStandard` + `Schedule.Next`; its runtime scheduler is never used.
**Why**: DOM/DOW union semantics, ranges, steps, and names are battle-tested there; the stateless evaluator remains the only clock.
**Rejected**: an in-house 5-field parser (~300 lines of subtle edge cases for zero dependency savings that matter — the lib has no transitive deps).
*Introduced by*: 260908-qyin-cron-schedule-completions

### Missed occurrences log rather than diagnose
**Decision**: a stale occurrence appends one `missed` log line (mute-gated, target-independent), advancing the anchor.
**Why**: one line per gap (not per tick) bounds the occurrence walk near now; the quake terminal's Cron segment surfaces visible missed history; a diagnostic alone repeats every tick and leaves the anchor stale.
**Rejected**: diagnostic-only (invisible, unbounded walk); one line per missed occurrence in a gap (log spam over long gaps for no derivation gain).
*Introduced by*: 260908-qyin-cron-schedule-completions

### The when-idle due window extends to the hold bound
**Decision**: a cron occurrence stays deliverable for `DefaultCronGrace` (2m) on immediate entries and `DefaultHoldWindow` (2h) on when-idle entries.
**Why**: a when-idle hold is realized as cross-tick re-evaluation — with only the 2m grace every held cron fire would expire before the pane could idle, making when-idle+cron useless.
**Rejected**: one shared window (either too lax for immediate or too strict for when-idle); persisted first-observed-due state (Constitution II violation).
*Introduced by*: 260908-qyin-cron-schedule-completions

### Idle reminder is a flat backoff, not a schedule kind
**Decision**: "Ping every X of quiet" is `{kind: backoff, min: X, max: X}`.
**Why**: `gapAfter` returns `max` on every rung when `min == max`; the anchor is the pane's idle epoch and the anchor-join rule keeps the clock's own pings from restarting the count — the wanted semantics, already shipped and tested.
**Rejected**: a fourth schedule kind (duplicates the anchor-join machinery); a skip-when-busy `every` variant (a delivery concern on the schedule axis).
*Introduced by*: 260910-9aup-cron-idle-every-skip-if-busy

### `--idle-every` is input-side CLI sugar over the unchanged schema
**Decision**: the flag expands in the CLI parser to a flat backoff; renderers keep showing the on-disk truth (`backoff 3m→3m`).
**Why**: discoverability was the gap; sugar keeps the format and evaluator untouched, and displaying the stored schedule keeps `list`/UI honest about what the file says.
**Rejected**: a `kind: idle-every` on disk (a second spelling the evaluator must normalize); round-trip rendering (`idle-every 3m`) — deferred as a display-only follow-up.
*Introduced by*: 260910-9aup-cron-idle-every-skip-if-busy

### `skip-if-busy` is a logged, non-held outcome on the deliver axis
**Decision**: a third `deliver` value checks agent state once at due time and drops a busy-pane fire with `Outcome{Status: "skipped-busy", Held: false}`, which the tick logs; rate-cap-exempt; ordinary `DefaultCronGrace` window.
**Why**: logging is the mechanism — the newest own log line is the anchor for every kind, so a logged skip moves the next attempt to the next period; an unlogged skip would re-fire on the next poll and degenerate into `when-idle`.
**Rejected**: `hold: 0` on `when-idle` — a sentinel is less readable and yields no distinct log outcome.
*Introduced by*: 260910-9aup-cron-idle-every-skip-if-busy

### `edit` logs `rescheduled` as the anchor reset point, through one shared helper
**Decision**: `cron.Edit` holds the tick flock, runs `updateEntry`, and appends one `rescheduled` line (`Reason: edit`) when schedule or deliver changed; both the CLI verb and `POST /api/cron/edit` call it.
**Why**: every kind anchors on the entry's newest own log line, so an edited entry would otherwise be judged against history produced under the old schedule; the lock orders the reset relative to a concurrent tick; a single helper keeps the two surfaces from drifting.
**Rejected**: mutating the delivery log or rewriting `created_by.at`; duplicating the choreography in the handler.
*Introduced by*: 260910-9aup-cron-idle-every-skip-if-busy

### `rescheduled` is a backoff streak boundary and orphan-neutral
**Decision**: `JoinAnchor` reads `ScheduleHistory` (own lines newer than the newest `rescheduled`); `LastDelivery` is unchanged; `OrphanedSince` skips `rescheduled` lines.
**Why**: the ladder walk is outcome-agnostic and would ingest pre-edit deliveries as rungs; `LastDelivery` must still see the line so `every`/`cron` anchor on the edit; a cut view fed to `OrphanedSince` would fall back to `created_by.at` and could expire an old edited entry on its first unresolved tick.
**Rejected**: filtering `OwnDeliveries` itself.
*Introduced by*: 260910-9aup-cron-idle-every-skip-if-busy

### Watched means pane-bearing and not done; `tracked` wins by key presence
**Decision**: The pane join consumes `OperatorState.WatchlistEntries()` — a tracked item is a watchlist entry exactly when it carries a `scope.pane` and its `done_at` is null; `paused` and `kind` do not affect inclusion. The legacy `monitored:` map is read only when the `tracked` key is absent — `tracked: []` beside a stale map yields nothing.
**Why**: The join's question is "is the operator watching this pane": a done-but-unacked item would pin a watched row onto a finished or dead pane, a paused item is still in the tracked set, and only `fab-change` carries a pane probe today so a kind filter would encode a fab-kit detail. fab deletes `monitored` in the same write that introduces `tracked`, so both-present is residue; falling back on an empty list would resurrect stale entries after the operator removes the last item.
**Rejected**: filtering the join to `kind: fab-change`; keeping done items in the join until `track rm`; merging both arms or falling back on emptiness; reading `fab operator track list --json` via a subprocess per fetch (a `fab` dependency on a per-request hot path for data already on disk).
*Introduced by*: 260911-owgh-watchlist-reader-tracked-list; join-scope amendment 260911-xy8b-operator-tasks-lists-all-tracked-items

### The Tasks list is the whole tracked set; the pane join stays pane-bearing and not-done
**Decision**: One tolerant read of the operator state file yields two projections — `Items` (every tracked item, for the Tasks segment, done items dimmed) and `WatchlistEntries()` (pane-bearing, not-done, for the `monitored` join). The Tasks segment lists `Items`; the sidebar underbar, `opr` register, and Server page WATCHED zone keep the join's meaning.
**Why**: A tab named Tasks must show what `fab operator track list` reports, and a done note's text ("archive once merged") stays useful until the operator removes it; a done pane-bearing item must still not pin a watched row onto a finished pane.
**Rejected**: Renaming the tab to "Watched Workers" and keeping it workers-only (the user wants the task list); a separate `GET /api/operator/tracked` endpoint (the sessions payload already carries server-scoped operator facts on the SSE cadence, and fab caps note text at 500 chars).
*Introduced by*: 260911-xy8b-operator-tasks-lists-all-tracked-items

### `operatorTracked` rides the sessions payload, stamped on every session
**Decision**: `ProjectSession.OperatorTracked` is stamped identically on every session of a server, like `operatorLastTickAt`/`operatorStale`, with `windowId` resolved server-side by pane.
**Why**: The Tasks segment stays a pure projection over data the frontend already holds; no new route, no client polling, no second clock; a missing key is the older-backend signal and the frontend falls back to the `monitored`-derived rows.
**Rejected**: A per-server top-level field (the sessions payload has no server envelope) or a dedicated endpoint (a second fetch path for a handful of items).
*Introduced by*: 260911-xy8b-operator-tasks-lists-all-tracked-items

### Target and creator are immutable under `edit`
**Decision**: `edit` (verb and route) accepts no target/creator/mute/pin keys — the target's server is part of the immutable target. The verb defines no target flags and the route rejects `target`/`createdBy`/`muted`/`pinned` keys with 400.
**Why**: a retarget is a different entry (the delivery-log history belongs to the old target); mute/pin keep their own verbs and routes.
**Rejected**: in-place retargeting (moves history onto a target that never produced it); accepting target flags as a rm+add shortcut (mints a new id silently, breaking anything that recorded the old one).
*Introduced by*: 260910-9aup-cron-idle-every-skip-if-busy

### wake_on is CLI-addressable; the generic backoff defaults stay
**Decision**: expose `wake_on` as three `rk cron add`/`edit` flags so a consumer can seed and tune the full operator entry through rk verbs alone, while the generic `--backoff` ladder defaults stay 60s→30m and only the operator spec moves to 3m→24m.
**Why**: fab's seed must not lose the reactive channel; the 3m→24m ladder is the operator consumer's tuning, not the substrate's default — moving the generic default would encode consumer policy in the substrate, the opposite of the ownership split.
**Rejected**: changing the generic defaults to agree (touches every "60s→30m by default" string and every user's future entries for one consumer's preference); a Go-only spec with no CLI path (blocks fab's seed).
*Introduced by*: 260911-ntde-cron-wake-on-flags-seed-tuning

### A wake_on edit is not a reschedule
**Decision**: `edit --wake-on …` replaces or clears the block without a `rescheduled` log line; `cron.Edit`'s Schedule/Deliver comparison is untouched.
**Why**: `rescheduled` is the anchor-reset point for `every`/`cron`/`backoff`; `wake_on` has no anchor — its cursor is entry-id keyed and cold-starts harmlessly.
**Rejected**: logging `rescheduled` on any field change (would restart a healthy backoff streak for a debounce tweak).
*Introduced by*: 260911-ntde-cron-wake-on-flags-seed-tuning

### Loop entry as a `run` discriminant, not a target kind
**Decision**: A top-level `run: operator-loop` key marks an entry that fires a Go function instead of typing a payload.
**Why**: `target` means "where to send"; overloading it would special-case resolution, orphan GC, and `if_absent`. A separate key leaves those paths untouched, and an older binary skips the entry as invalid instead of breaking.
**Rejected**: `target.kind: operator-loop`; a payload-level action flag.
*Introduced by*: 261112-xxvq-operator-loop-check-run-note

### The tick is the cron log's single writer
**Decision**: Run outcomes reach `<slug>.log` only through tick-time transcription of run records the wrapper writes.
**Why**: The cap trim rewrites the file via rename, so a second writer could lose lines. Transcription also lets a fresh daemon rebuild every outcome from files alone.
**Rejected**: The wrapper appending to the log directly (append-vs-trim race, a second lock protocol).
*Introduced by*: 261112-xxvq-operator-loop-check-run-note

### Log-derived ladder for target-less entries, anchored on the newest own line
**Decision**: Consecutive quiet checks, non-zero launcher exits, lost runs, and check failures climb the ladder. An exit-zero run without a parseable outcome resets the rung like a finished run. The ladder deadline is the newest own line plus the gap at the current rung. (g5vb)
**Why**: Quiet checks and execution failures benefit from a longer gap. An exit-zero launcher can do its work even when its final line is unreadable, so that outcome keeps the normal minimum gap. Anchoring on the newest line keeps the ladder deadline within `max` even when wakes produce off-schedule log lines.
**Rejected**: A flat interval repeatedly probes quiet servers. Resetting all failures retries a dead launcher at the minimum gap. Climbing on missing outcomes delays later checks after a formatting error. Summing gaps from an earlier log line can stretch the ladder past `max`.
*Introduced by*: 261112-xxvq-operator-loop-check-run-note

### Pending idle crossings cap the scheduled check
**Decision**: The evaluator and live cron API share one rule for capping the log-derived deadline at the earliest pending idle-floor crossing. The tick and API reuse the server's enumerated pane data. The crossing drives an ordinary scheduled fire at the current rung.
**Why**: A pane can stay idle as it crosses the floor without emitting a wake edge. One deadline rule keeps evaluation and the live next-fire projection aligned.
**Rejected**: A separate trigger marker adds stored state for a deadline the scheduler can derive from the ledger and pane epoch.
*Introduced by*: 261206-g5vb-operator-loop-outcome-idle-recheck

### Daemon seeds on the rk state file
**Decision**: The tick seeds the loop entry when rk's operator state file exists and mutes the local legacy typed tick in the seeding write; the sweep later removes muted local legacy entries once a loop entry exists, leaving an unmuted one alone.
**Why**: Existence of rk's file is already the display switch; before the operator is adopted no live server has one, so the loop stays dormant until `rk operator adopt` (or `track add` / `check`). Muting in the seeding write keeps the loop and the typed tick from running side by side; the sweep needs only the loop entry because fab's operator does not reconcile the typed tick, so nothing depends on the muted row, and the tick removing it spares the user a chore. An unmuted legacy entry is a deliberate rollback.
**Rejected**: An explicit `rk operator loop on|off` verb; adopt switching the entry; keeping the muted row for fab's reconcile.
*Introduced by*: 261112-xxvq-operator-loop-check-run-note

### The trigger door is a marker file the tick consumes
**Decision**: `rk operator wake` and `POST /api/operator/wake` write `cron/<slug>.wake`; the tick reads it before `Evaluate`, fires the loop with `trigger:<reason>`, and deletes it once the fire is emitted — before the runner call.
**Why**: The check consumes the edges it reports, so only a loop fire is a safe way to make the operator look; a file needs no daemon, survives a restart (Constitution II), and keeps the tick the cron log's single writer. Deleting before the runner call means a crash mid-run cannot fire the trigger twice, and a lost trigger is still covered by the edge-triggered conditions. Leaving the marker for a muted entry, an in-flight run, or a dead server mirrors a pending wake edge firing once the run is over.
**Rejected**: A bare `rk operator check` (swallows changes without starting a run); an HTTP call into the daemon (a dependency, lost on restart); a forced run (a paid no-op); discarding an unparseable marker (could lose a real trigger).
*Introduced by*: 261120-pgns-operator-trigger-door-failure-streaks

### A running run suppresses the loop entry at evaluation
**Decision**: `Evaluate` skips a loop entry while a run window is alive, in addition to the runner's own busy gate.
**Why**: A launch is held and writes no line, so the entry would stay due and add a `skipped-busy` row on every tick for a run that is simply still going; the runner's gate remains the race backstop.
**Rejected**: Logging `skipped-busy` per tick (log noise that also resets the ladder).
*Introduced by*: 261112-xxvq-operator-loop-check-run-note

### The loop line's `fire` id is the activity join key
**Decision**: The loop `no change` line and the immediately logged `run-lost: launch: …` line carry `fire: <id>`; transcribed run lines join on their existing `run`; lines from before the field render without a check summary.
**Why**: The runner's `fired_at` and the tick's line `ts` are taken at different instants, so a timestamp join would mis-pair fires; an additive JSON field is tolerant in both directions (an older binary ignores `fire`, `ParseLog` skips unknown fields).
**Rejected**: Joining check records to lines by nearest timestamp — fragile and silently wrong across clock-second boundaries.
*Introduced by*: 261120-ny0u-operator-activity-tab-check-now

### One directory lock for cron entry transactions
**Decision**: All servers share an exclusive flock on the cron directory inode for entry-file writes.
**Why**: The directory inode survives atomic replacement of individual entry files. Cross-server contention is acceptable at current write volume. Each transaction loads one server's file and performs at most one atomic replacement. CLI and API writes are occasional, and daemon ticks run every 30 s.
**Rejected**: Locking an entry-file inode directly. Atomic replacement gives later writers a different inode to lock.
*Introduced by*: 261205-b0nz-serialize-cron-entry-writes

### Scheduling history belongs to the entry server
**Decision**: The entry server owns the intent, delivery log, wake cursor, and event history. `Fire.TargetServer()` derives the destination from the stored target and `Fire.Server`. The respawn argv substitutes that destination for `{server}`.
**Why**: Schedule anchors and event receipts use the entry's history. A respawn command needs the server where the target should appear.
**Rejected**: Storing a separate delivery server on each fire would require callers to set redundant state. Storing the entry on the delivery server would move subscriptions away from their event history.
*Introduced by*: 261206-mfki-cron-cross-server-target

### Cron role resolution uses the stored option
**Decision**: The window parser keeps the raw role option alongside the typed role on `WindowInfo`, and cron resolves against `StoredRole()`.
**Why**: Cron can deliver to any stored label, including `conductor` or `reviewer`, while the sidebar, role radio, and JSON readers retain the typed role vocabulary.
**Rejected**: Adding a typed role for every value an entry can target would couple the role vocabulary to free-form scheduling input.
*Introduced by*: 261206-mfki-cron-cross-server-target

See [configuration](/run-kit/configuration.md) § Migrations & Breadcrumbs for the state-root inventory this tenant joins, [layout-snapshots](/run-kit/layout-snapshots.md) for the sibling state-root resolution pattern, and [test-sockets](/run-kit/test-sockets.md) for the tmux test-isolation conventions the package's tests follow.
