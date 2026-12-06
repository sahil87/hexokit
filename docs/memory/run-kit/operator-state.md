---
type: memory
description: "The per-server operator ledger and `internal/operator` state engine. Covers tracked-item fields, notes, atomic writes, `rk operator track`, read-only adopt, the two-phase check, probe deltas and mergeability retention, idle-floor rechecks, reminder conditions, and check and wake commands."
---
# Operator State

**Domain**: run-kit

## Overview

The operator's tracked-item ledger is a plain YAML file that rk owns and writes, one per tmux server, at `<apphome.StateDir()>/operator/<slug>.yaml` (`$XDG_STATE_HOME/hexokit/operator/<slug>.yaml`). `internal/operator` (`app/backend/internal/operator`) is the library behind it — schema, store, verbs, importer — and `rk operator track …` / `rk operator adopt` / `rk operator check` (`cmd/rk/operator_track.go`, `operator_adopt.go`, `operator_check.go`) are its CLI doors. `rk operator brief` is a read-only consumer: it loads the file and renders the run brief ([operator-brief](/run-kit/operator-brief.md)). The schema is the one fab-kit's operator already uses (ported), plus per-item **notes** as the operator's memory and a per-item `reported` list that makes the check edge-triggered. `operator.Check` is the deterministic gate of the operator loop — clock → check (Go, no model) → nothing changed → stop; changed → a model run — and has two callers: the daemon's operator loop, where a due `run: operator-loop` cron fire calls it on every fire and launches a run only on a change ([operator-loop](/run-kit/operator-loop.md)), and `rk operator check` from the CLI. There is no HTTP route for it. The file is also the display source: the sessions payload (the watchlist join, the staleness facts, `operatorTracked`) and `GET /api/operator/notes` read it read-only through the tolerant cron reader whenever it exists, with fab's file read only while it does not ([cron](/run-kit/cron.md) § External Contracts); nothing on the read path creates, converts, or writes it, and nothing adopts on read. The file is a plain-file durable source under Constitution II — a fresh daemon rebuilds from it with no cache. `rk operator autopilot` ([operator-autopilot](/run-kit/operator-autopilot.md)) keeps its own intent in a separate engine file, `<slug>.autopilot.yaml`, beside this one; the ledger holds only projection items for engine work (a pane's binding and identity, a PR's repo and number, their notes and check facts) and no engine field.

## Requirements

### Requirement: Schema

`TrackedItem` field order pins the YAML key order and the JSON tags mirror the YAML names:
`id, kind, probe{mode, argv, fields, instruction}, check_every, done_when, then, depends_on, scope, last, seen (omitempty), notes (omitempty), reported (omitempty), answered_note_at (omitempty), quiet (omitempty), checked_at, unchanged, failures, paused, done_at, added_at, updated_at`. `reported` is the condition keys the last check already surfaced; only `Check` writes it (adopt never sets it, `track list --json` shows it). `answered_note_at` and `quiet` are the run wrapper's fields — written only by `RecordRunEnd` after a clean run ([operator-loop](/run-kit/operator-loop.md) § Run-end update) — and every other writer (`Check`, the autopilot engine, `track add/update/note/pause/rm`, `adopt`) carries them through unchanged.
  - `answered_note_at` is the `at` of the newest instruction note a clean run has answered; the run's judgment set stops treating an instruction at or before it as a reason to run. `PendingInstruction`'s own meaning (no run note since) is untouched, so the drawer's pending marker and the `note@<at>` condition do not read it.
  - `quiet` is `{kinds: {<reason kind>: <consecutive quiet runs>}, keys: [<reported keys at the last quiet run>], at: <last quiet run's started_at>}` — the streak the judgment set suppresses on. The file's other typed top-level keys are `branch_map` (`{<change-id>: {branch, repo}}`) and `last_check_at` (RFC3339 UTC of the last successful check; omitted until the first check; every other verb preserves it). There is no `text` field and no `clock_override`.

- **Kinds**: `pane, github-pr, linear, slack, shell, task, note`. Each kind allows exactly its default probe mode — `pane`→`pane`, `github-pr`/`shell`→`shell`, `linear`/`slack`→`agent`, `task`/`note`→`none` — and a non-default `--probe` is rejected. `github-pr` defaults `done_when` to `state == "MERGED"` and its probe fields to `state,mergedAt,mergeable`; a `shell` item requires `--argv`, `--fields`, and `--done-when`.
- **Constants**: probe subprocess timeout 10s, failure-pause cap 3 (the third consecutive failure sets `paused`), `seen` cap 200 (oldest pruned), `check_every` floor 1m and default `5m` (shell/agent items; forced `null` for pane/none), staleness multiplier 2 (an agent item is stale when `now − checked_at > 2 × check_every`, `checked_at` null falling back to `added_at`).
- **Pane scope** seeds eleven pinned keys as `null`: `pane, pane_pid, change, repo, session, branch, stage, agent, stop_stage, spawned_by, merge_mode`.
- **Merge modes** (`cherry-pick-ladder`, `stacked-prs`, `merge-auto`) belong to the engine: `rk operator autopilot queue` resolves the mode (flag > `operator.merge_mode` setting > default) and stores it on the engine item, where it shapes how the item is spawned and tells the operator run its merge authority. The ledger library reads no config, and `track add` has no `--mode`.
- **Completion**: `done_at` is set once and never cleared; any writer may set it. Autopilot persists it for change-less items whose PR checks pass or that merged.
- **`done_when` grammar** (`predicate.go`, `Parse` / `Predicate.Eval`): one or more `<path> <op> <literal>` clauses joined by ` and `; `<op>` is `==` or `!=`; the literal is a JSON scalar; the path is a field name or dotted path, and a path absent from the evaluated object compares as null. `or`, comparison operators, regex, and functions are parse errors. An item is *done* when its persisted `done_at` is set (a pane item's built-in completion wins) or its `done_when` holds against `last`.
- **Errors** split into `InvalidError` (a caller mistake — bad flag value, schema violation) and everything else (IO, lock, missing item); the CLI maps the first to exit 2 and the rest to exit 1.

### Requirement: Notes

Every item carries `notes: [{at, by, text}]`, an append-only memory list. `at` is RFC3339 UTC set by the library; `by` is `user | run | chat` — `user` notes come from `rk operator track note`, from the daemon on the user's behalf (`POST /api/operator/notes` appends one through `operator.AddNote` to rk's file only, never fab's; [api-and-sockets](/run-kit/api-and-sockets.md)), and from the importer; `text` is trimmed, non-empty, and at most 1000 runes — over-length is an error, never truncated. At most 50 notes are kept per item: the 51st append drops the oldest. Appending touches `updated_at`. There is no per-note delete: a note leaves only by cap pruning or with its item (`track rm`). A `kind: note` item is an item whose content is its notes list, created with its first note.

`PendingInstruction(notes)` is the one owner of the unanswered-instruction rule: it returns the `at` of the newest `by: user` or `by: chat` note when that note is strictly newer than the newest `by: run` note (or no run note exists). Notes whose `at` does not parse are ignored, and so are run failure notes — a `by: run` note whose text starts with `FailureNotePrefix` (`run failed: `), which the loop writes when a launch or run fails — so a failure never answers an instruction and it stays pending for the next run that actually starts. Both the check's `note` condition and the run's judgment set read it.

`PendingFailure(notes)` is the one owner of the unanswered-failure rule: it returns the `at` of the item's newest `by: run` note when that note's text starts with `FailureNotePrefix`, and reports nothing when no run note exists or the newest run note is anything else. Only `by: run` notes with a parseable `at` count; `by: user` and `by: chat` notes neither set nor clear it. Among run notes with the same `at` the one appended last counts as newest (RFC3339 has one-second resolution and notes are append-only), so a success written in the same second as a failure clears it. Any later non-failure run note clears it — a run's own note and the engine's `escalated:` note alike. The check's `failed` condition reads it.

### Requirement: Store — path, tolerant read, locked atomic write

- **Path and slug**: `StatePath(socketPath)` joins the state home, `operator/`, and `cron.FabOperatorSlug(socketPath)` + `.yaml` — the same injective socket-path rule fab uses (`-`→`--`, strip the leading `/`, `/`→`-`, empty → `default`), so one server maps to one file and adopt is a 1:1 mapping. The socket path comes from `tmux.SocketPath` (seam `socketPathFn`); a query failure yields `""`. `StatePathFor(server, socketPath)` is the one resolution rule: the `default` label (or the empty server) with an unknown socket path keeps the slug `default`, so plain-shell use with no running default server still reads `default.yaml`, while any other server with an unknown socket path is an error — `tmux socket path for server "<name>" unavailable (is the server running?)` — because the fallback would read and write another server's ledger. `StatePathForServer` (behind `operator.Check`) and the CLI's `operatorStateTarget` (behind `rk operator track *`, `rk operator brief`, and `rk operator adopt`'s target) both route through it; the CLI error is operational (exit 1), and `rk operator brief --state <path>` bypasses resolution. The directory is mode `0700`, the data and lock files `0600` (notes can carry agent output).
- **Display read**: the daemon's read is not `Load` but the tolerant `cron.ReadOperatorState` over this same file, selected by existence (`sessions.resolveOperatorStatePath`): the file existing — even empty — makes it the source; a corrupt one yields no list and no fall back to fab's file. A note's `at` is read tolerantly to unix seconds, and the newest note and the note count ride the sessions payload while the full list is served on demand ([api-and-sockets](/run-kit/api-and-sockets.md) § `/api/operator/notes`).
- **Read** (`Load`): lock-free. A missing file is an empty state; an unparsable file is a hard error naming the path. `fsatomic` writes guarantee a reader sees the old or the complete new file.
- **Typed write**: the file is decoded into `tracked`, `branch_map` and `last_check_at` typed fields plus the remaining top-level keys. A mutation re-marshals the owned sections from the typed fields — a field invented inside `tracked` does not survive — and writes the other top-level keys back verbatim, so unknown top-level keys survive.
- **Mutate**: `Mutate(path, fn)` creates the directory, takes an exclusive `flock` on the sidecar `<slug>.yaml.lock`, re-reads the data file inside the lock (external writes win), applies `fn` to the typed state, writes with `fsatomic.WriteFile`, and releases the lock on every return path. A failing `fn` writes nothing; an `fn` returning the internal `errNoWrite` writes nothing and succeeds. Success is returned only after the rename — no cache, no write-behind. The lock is polled non-blocking every 25ms for at most 5s, then fails with `ErrBusy` ("operator state file busy"). The lock is never taken on the data file, because the rename-based write would orphan it; the lock file is created lazily and left in place.
- **Engine file and pass lock**: beside the ledger sit `<slug>.autopilot.yaml` (the autopilot engine's own state — queue items only, with no `prs` or `fixes` list — mode `0600`, written through `fsatomic` only by `rk operator autopilot` verbs holding the pass lock) and `<slug>.autopilot.lock` (an exclusive non-blocking `flock` those verbs hold for the whole verb, released by the OS when the process dies). Neither is touched by `Mutate`, and no ledger verb reads or writes the engine file ([operator-autopilot](/run-kit/operator-autopilot.md) § Engine state file, § Single-writer pass lock). `track`, `check` and the daemon keep writing the ledger under the sidecar lock while a pass runs.
- **Timestamps** (`added_at`, `updated_at`, `checked_at`, note `at`) come from one injectable `clock`, formatted `time.RFC3339` in UTC; no verb accepts a timestamp.

### Requirement: `rk operator track`

`track` is a child of `operatorCmd` with `-L/--server` as a persistent flag (default: the caller's own server from `$TMUX` via `cliServerLabel(operatorOriginalTMUXFn())`, else the default server; a named server is validated through `validate.ValidateServerName`, a usage error on failure). Verbs, each a thin flag-to-library layer:

| Verb | Behavior |
|---|---|
| `add <id> --kind <k>` | Flags `--probe --argv (repeatable) --fields --instruction --check-every --done-when --then --depends-on --scope (JSON object) --mode`, the pane flags `--pane --repo --session --branch --stage --agent --stop-stage --spawned-by --change`, and `--text`/`--by` (kind `note` only; `--by` defaults to `user`). Validation: known kind, kind-allowed probe, shell argv/fields/done-when, a parseable `done_when`, a unique id, `depends_on` existing and not self, `check_every` normalized. `github-pr` builds `gh pr view <n> [--repo <nwo>] --json state,mergedAt,mergeable` from `scope.pr`; `--repo` comes from `gh repo view --json nameWithOwner` run in `scope.repo` (argv-only `exec.CommandContext` under the 10s probe timeout, seam `ghNameWithOwnerFn`) and its failure is an add-time error. A pane item records `scope.pane_pid` through `tmux.PanePIDCtx` (seam `panePIDFn`, 5s bound; any failure stores `null`), and with both `branch` and `repo` writes `branch_map` keyed by `scope.change`, else the item id. Pane flags on a non-pane kind are usage errors, and `--mode` does not exist (passing it is a usage error naming `rk operator autopilot queue`). An id that names an autopilot engine item (a queue item in the engine file) is a usage error, so an unrelated ledger item is never overlaid onto engine work. `--scope` merges any key (§ Scope memo). The external lookups run before the lock is taken. |
| `update <id>` | `--check-every --done-when --then --depends-on --scope`; only flags given change; an empty `--done-when`/`--then` clears to null; `--scope` merges per key (`scope.memo` merges per member) and a changed `scope.pane` re-records `pane_pid`. |
| `observe <id>` | Exactly one of `--json <object>` (here the observed fields, not an output switch) or `--error <msg>`; `--seen <id>` repeatable. A success stores `last` per `probe.fields` (dotted paths, absent ⇒ null), applying the same `UNKNOWN` retention as a shell probe. It increments `unchanged` when `last` is unchanged and resets it otherwise, zeroes `failures`, appends unseen `seen` ids and prunes to 200. A failure counts toward the pause cap. |
| `rm <id>` | Removes the item and its notes. A *done* item is also dropped from every dependent's `depends_on` so the chain advances; a not-done removal keeps the edges. `branch_map` is untouched. Removing a projection item never removes engine work: the engine keeps managing the item from its own file and escalates the removal once (`autopilot rm` drops an unspawned queue item). |
| `show <id>` | A pure read like `list` — no lock, no write, no conversion, no state directory created. Plain output is the item's `list` line followed by one blank line and the item's detail block with every note (no cap), the brief's item-block rendering (`operator.ItemBlock`). `--json` emits the `outputSink` envelope around the single full item (the shape `list --json` emits per item, all notes). A missing item (an absent state file included) exits 1 with `no tracked item <id>`; a malformed state file exits 1; a missing or extra argument or an invalid `-L` exits 2. Runs re-read one item with it instead of `list --json`. |
| `list [--kind k]` | A pure read — never locks, writes, or converts. One line per item `id · kind · state · checked-age · next`; states `done, paused, held, pending, stale, live, watching`; `--json` emits the full items array including notes. |
| `note <id> <text> [--by user\|run\|chat]` | Appends a note; `<text>` of `-` reads stdin (capped at 64 KiB). |
| `pause <id>` / `resume <id>` | `pause` sets `paused`; `resume` clears it and zeroes `failures`. |

Mutating verbs print one `<action> <id>` line or, with `--json`, the shared `outputSink` envelope around `{id, action}`. Exit codes: 0 ok, 1 operational (duplicate id, no such item, state file busy or unreadable), 2 usage. `--force`, `track clock` and `update --text/--pause/--resume` do not exist.

### Requirement: Scope memo and projection items

`track add --scope` and `track update --scope` merge any key per key: the ledger has no allow-list, no key owner and no identity immutability. `scope.memo` is a free-form map owned by AI and people: runs, chat and the user keep anything extra about an item there (`--scope '{"memo":{"why":"…"}}'`), merged per member on update (a null member deletes it, null clears the map) and required to be a JSON object. No code path reads it for a decision; the run brief renders it on its own `memo:` line ([operator-brief](/run-kit/operator-brief.md)).

Engine work appears in the ledger as **projection items** only: a `pane` item carrying `pane`, `session`, `repo`, `change`, `branch`, `stop_stage` and `spawned_by`, with `depends_on: []`, plus notes and `rk operator check` fields. Engine-owned ids are queue item ids only. The `track` verbs manage both user-added and projected `github-pr` items, and `operator.Check` probes both. New PR projections in every merge mode carry `scope.item` naming the source queue item. See [Operator Autopilot](/run-kit/operator-autopilot.md#requirement-projection-items). PR `done` deltas and actionable `changed` deltas reach judgment. See [Operator Loop](/run-kit/operator-loop.md#actionable-pr-transitions). The engine's decisions never read a ledger item's `scope` beyond those projection keys, so a hand-written `scope.queue`, `merge_mode`, `spawning` or `respawned` on a ledger item is inert. A user control on a projection is a fact the engine reads — `paused` (`track pause`/`resume`), removal (`track rm`), `done_at` — and takes effect on the next pass. Notes are append-only and **code never decides anything from note text**.

#### Scenario: Any scope key merges
- **GIVEN** a tracked item `x`
- **WHEN** `rk operator track update x --scope '{"foo":1,"spawning":"t"}'` runs
- **THEN** it exits 0 and both keys are set on the ledger item; the engine never reads them

#### Scenario: An engine id is not overlaid
- **GIVEN** a queue item `a1` in the engine file
- **WHEN** `rk operator track add a1 --kind pane` runs
- **THEN** it exits 2 and nothing is written

#### Scenario: `--force` does not exist
- **GIVEN** any `rk operator track` verb
- **WHEN** `--force` is passed
- **THEN** cobra reports an unknown flag (exit 2)

### Requirement: Read-only consumers

`rk operator brief` reads the state file through `operator.Load` — lock-free, never writing — and shares `track`'s server-label resolution (`operatorServer`). A missing file is an empty ledger; a malformed one is exit 1. Lifecycle states shown in a brief come from the same `listState` derivation as `track list`. See [operator-brief](/run-kit/operator-brief.md).

### Requirement: `rk operator adopt`

`rk operator adopt [--from <fab-state.yaml>] [-L <server>] [--dry-run] [--json]` is the one explicit import of fab's operator state file into rk's. Nothing else calls `operator.Adopt` — no verb, the daemon, or the sessions payload adopts on read.

- **Source**: `--from`, else `cron.FabOperatorStatePath(cron.FabOperatorSlug(socketPath))`. A missing source prints `nothing to adopt (no fab operator state at <path>)` (under `--json`, the envelope with empty lists), exits 0, and creates no rk file.
- **Read-only against fab's file**: it is read with `os.ReadFile` — never written, locked, renamed, or converted on disk; conversion happens in memory.
- **Legacy shapes** convert in memory when `tracked` is absent and any of `monitored`, `watches`, `autopilot`, `notes` is present: `monitored` entries → `pane` items (`scope.change` = the id, `checked_at` = `last_transition`); `watches` → `linear`/`slack` agent items (`seen` = `known ∪ completed`, `paused = !enabled`, `then` = the watch's instructions); the not-yet-completed `autopilot` queue → chained `pane` items carrying `scope.merge_mode` (default `cherry-pick-ladder`), chained to the nearest same-repo predecessor; open `notes` → `kind: note` items keeping their ids (resolved ones dropped). A retired `kind: fab-change` item becomes `kind: pane` with `scope.change` = its id and `scope.pane_pid` null. A legacy file whose autopilot `state` is `running` is refused — exit 1, nothing written.
- **Notes seed**: a fab `kind: note` item's `text` becomes its first note `{at: updated_at (fallback added_at), by: user, text}`; the `text` field is not carried. A note item with no text is invalid.
- **Not carried / carried**: `clock_override` is dropped; `branch_map` is carried (a key is added only when absent); unknown top-level keys of fab's file are ignored.
- **Merge, never clobber**: the merge runs through `Mutate`. Items are matched by id; an id already present in rk's file is left untouched and reported skipped, an absent id is appended in source order. Re-running adopts only what is new, and a run that changes nothing writes nothing.
- **Validation on the way in**: each converted item passes `validateItem`; an invalid or unreadable item, or a duplicate id within the source, is skipped and reported `{id, reason}` rather than failing the run. Legacy note prose over the caps is trimmed (text to 1000 runes, newest 50 notes kept, unknown `by` ⇒ `user`) and recorded as a warning on stderr.
- **`--dry-run`** loads the target (no directory, no lock), computes the merge, and writes nothing.
- **Output**: `adopted <n> item(s), skipped <m> (already present)[, <k> invalid][ [dry run]]` plus one `skipped <id> (already present)` / `invalid <id>: <reason>` line per id; `--json` emits `{source, target, adopted, skipped, invalid, dry_run}` through the envelope. Exit codes: 0 adopted / nothing to adopt / dry-run complete, 1 operational (unreadable source, running legacy queue, state file busy), 2 usage.

### Requirement: `operator.Check` — two-phase gate

`Check(ctx, server, CheckOptions) (CheckResult, error)` probes every due item, diffs it against the stored baselines, writes the new baselines in one locked write, and returns what changed. `server` is the tmux server label (`""` = default), resolved to the state path with `StatePathForServer`. `CheckOptions.Budget` bounds the wall clock spent *starting* shell probes (zero ⇒ 60s). Test seams are package-level vars (`paneSnapshotFn`, `agentAliveFn`, `probeRunnerFn`, `ghAvailableFn`, `gitBranchFn`) plus the store's `clock`. The operator loop calls it with the zero `CheckOptions` and maps `CheckResult.Changes` onto the run brief's changed items; because the check consumes the edges it reports, the loop never calls it while a run is in flight.

- **Phase 1 — observe, lock-free**: `Load` the file; when some `probe.mode == pane` item has a non-null `scope.pane`, take ONE pane snapshot of the server, resolve `agent_exited` (the process-tree walk) and the branch lookups for the panes tracked items point at, then run every due shell probe sequentially. Nothing is written, and no subprocess or `/proc` crawl ever runs under the state lock — the lock gives up after 5s while a probe budget is 60s, and the chat, runs, and the daemon all write the same file.
- **Phase 2 — apply, under one `Mutate`**: re-read the file (external writes win), then for each item still present by id apply the probe outcome — only while the item's `probe.argv` and `checked_at` equal their phase-1 values, otherwise the result is discarded and the external observation stands — apply the pane baselines, derive the condition set and edge verdicts, and write `done_at`, `reported`, `branch_map` and `last_check_at` once. An item added during phase 1 is evaluated without a probe; an item added or re-pointed (`scope.pane` changed) during phase 1 skips the pane diff that round and keeps its stored pane condition keys, so it is never falsely reported `pane_death`. Success is returned only after the atomic rename. Two concurrent checks serialize in phase 2; the second sees the first's `reported` and reports no duplicate edges.
- An empty `tracked` list takes no snapshot, runs no probe, returns `changed: false`, and still writes `last_check_at`.
- A dead tmux server (an empty session list that fails `ServerAlive`) is a `Check` error, never an empty snapshot — that would report `pane_death` for every tracked pane.

### Requirement: Pane state comes from rk's own data

The pane snapshot is `tmux.ListSessions` + `ListWindowsStrict` on the server: per pane `PaneID`, its window's `WindowID`, `Cwd, Command, PanePID, AgentPID`, the reconciled `AgentState` and `AgentStateEpoch`, plus change / stage / display state from `fabstatus.Memo.Derive(cwd)`. fab's CLI is never invoked, so the operator watches panes with no fab installed (stage-derived deltas simply do not occur). Per pane item (`probe.mode == pane`, non-null `scope.pane`, no `done_at`), first match wins:

- **`pane_death`** — the pane id is absent from the snapshot; baselines untouched.
- **`pane_mismatch`** — recorded non-zero `scope.pane_pid` differs from the pane's current `PanePID` (tmux recycled `%N` across a server restart); `found` is the pane's observed change id or null. A null recorded pid, or an unknown current one, joins on the pane id alone.
- **`agent_exited`** — the foreground `Command` is a shell (`tmux.IsShellCommand`) and no live agent exists: the reconciled state is empty or `AgentPID` is 0 AND the `proctree` walk from `PanePID` finds no agent. A walk error counts as "agent alive" (no evidence must not fabricate an exit). `command` is the foreground command.
- **Clean join**, in order: (a) *change appear/switch* — an observed change id that is non-empty and differs from `scope.change` is a `changed` event `fields: {change: {from, to}}` and updates the baseline (an unresolved observation never clears it); (b) *`branch_map`* — an observed change without an entry, with a non-empty `scope.repo`, gains `{branch, repo}` from `git -C <cwd> branch --show-current` (argv-only, 10s; empty/failed results skip and retry next check); (c) *built-in completion* — only with a non-null `scope.change` and a resolved stage: `stop_stage` null ⇒ done at `ship` with display state `done`/`skipped`; `stop_stage` set ⇒ done when past it in stage order (`intake, apply, review, hydrate, ship, review-pr`) or at it with `done`/`skipped`, and an `intake` stop also at intake `ready` (where `/fab-new` parks; nothing advances it without an explicit command); `done_at` is persisted in the same write so the verdict survives the pane disappearing; (d) *`stage_advance` / `review_fail`* — an empty `scope.stage` is seeded from the resolved stage with no event (neither pane creation nor the autopilot projections write a stage); from then on a resolved stage differing from `scope.stage` is an event with `pane, from, to` (`review → apply` is `review_fail`) and updates the baseline; (e) *agent state* — `scope.agent` ← the observed state verbatim (null when unknown); `waiting` yields `agent:waiting` immediately; `idle` yields `agent:idle` only once the work has stopped — the idle has held `idleFloor` (3 minutes) by its epoch (no epoch counts as held) **and** no other pane with the same non-empty `WindowID` (tracked or not) is `active`; until then `idle` only moves the baseline, like `active` and unknown. Either state adds `agent:<state>:aged` once its epoch is 30 minutes old, independent of the idle gate. The `agent_state` delta carries `pane, from, to, duration` (`tmux.FormatAgentDuration` since `AgentStateEpoch`); `from` is null when the baseline already equals the observed state (a gated idle that moved it silently); once its key is already reported it lists under `open` with no `from`.
- A user-paused pane item still runs the diff (baselines and events advance, so resume does not fire a burst) but yields no conditions; a done item is inert.

### Requirement: Shell probe runner

- **Due rule**: `probe.mode == shell`, not paused, not done, and `checked_at` null/unparsable or `now − checked_at ≥ check_every` (missing or invalid `check_every` ⇒ 5m). One helper (`cadenceElapsed`) serves shell and agent items.
- **Runner**: argv-only `exec.CommandContext` bounded by the 10s `probeTimeout`, caller's environment inherited, `exec.LookPath(argv[0])` first. Errors compose to one line — `exit <n>: <first stderr line>`, `timeout after 10s`, or the lookup error. Probes run sequentially.
- **`github-pr`** items first consult `ghprobe.Available`; when gh is missing or logged out the item is skipped with `checked_at` and `failures` untouched and a `gh_unavailable` notice (other shell items still run).
- **Outcome** (`checked_at` ← completion time): a non-zero exit, timeout, or stdout that is not a JSON object is a failure — `failures++`, `paused` set at the cap of 3, a `probe_error` notice. A success zeroes `failures`, extracts and normalizes `probe.fields` (dotted paths, absent ⇒ null), then applies mergeability retention before comparing with `last`. Equal values increment `unchanged`. Different values emit a `changed` event with per-field `{from, to}`, reset `unchanged`, store the new `last` and set `updated_at`.
- **Budget**: items still due once the deadline passes record a `skipped` notice (`skipped (check budget)`) with `failures` untouched.
- `linear`/`slack` items (probe mode `agent`) are never executed by `Check`; they become `due`/`stale` conditions and the run does the query.

#### Mergeability retention

Both the check's shell probe and `operator.Observe` (`rk operator track observe`) use `retainUnknownMergeability` before comparing fields. An incoming string `UNKNOWN` for top-level `mergeable` or `mergeStateStatus` keeps that field's stored value if it is non-null. A missing or null stored value accepts `UNKNOWN`, including on the first probe, and a later known value is an ordinary field change. The rule applies by field name regardless of item kind. Other fields use the observed value directly.

If retention leaves the probe's `last` equal, the check increments `unchanged`, updates `checked_at`, resets `failures` and keeps `updated_at` without emitting a probe delta. An otherwise equal manual observation that retains a field also keeps `updated_at` unless it adds a new `seen` id. A change to another field appears on its own in the probe delta. For example, a PR moving from `OPEN` to `MERGED` while `mergeStateStatus` reads `UNKNOWN` retains the stored status. If the other probed fields are equal, `changed.fields` contains only `state`. The default PR completion predicate still produces the `done` edge from `state == "MERGED"`.

### Requirement: Conditions and edge-triggered verdicts

Each check derives every item's current condition-key set and compares it with the item's stored `reported`:

| Key | Holds when |
|---|---|
| `done` | `done_at` set, built-in completion fired this check, or `done_when` holds against `last` |
| `pane_death`, `pane_mismatch`, `agent_exited` | the pane cases above |
| `agent:waiting` | clean join with observed state `waiting` (`agent_state` delta) |
| `agent:idle` | clean join with observed state `idle` held ≥ `idleFloor` (3m; no epoch ⇒ held) and no other `active` pane in the same tmux window (`agent_state` delta); `CheckOptions.IgnoreIdleFloor` — set by the loop for a `trigger:manual` fire — waives the floor, never the sibling rule |
| `agent:waiting:aged:<n>`, `agent:idle:aged` | the state held for `agentAgedAfter` (30m) by the pane's agent-state epoch (`agent_aged` delta: `pane`, `to`, `duration`); waiting carries its reminder-ladder index (`waitingLadderIndex`: 0 for held ∈ [30m, 1h), 1 for [1h, 2h), 2 for [2h, 4h), 3 for [4h, 8h), then one more per further 4h), so an unanswered prompt is a change again at 30m, 1h, 2h, 4h and every 4h after; idle fires once per stretch; no epoch ⇒ never aged; a key from an older bucket scheme in `reported` simply stops matching |
| `paused` | `paused` with `failures ≥ 3` (the probe-failure pause) |
| `stale` | agent item with `now − (checked_at ?? added_at) > 2 × check_every` |
| `due@<checked_at ?? added_at>` | agent item, not paused/done, past `check_every` — keyed by the base timestamp, so it fires once per due period |
| `unknown_dep:<id>` | a `depends_on` id missing from the list (one key per missing id) |
| `note@<at>` | `PendingInstruction` holds: the item's newest user or chat note is newer than its newest run note; `<at>` is that instruction note's own `at` (`note` delta: `at`) |
| `failed@<at>` | `PendingFailure` holds: the item's newest run note is a failure note; `<at>` is that failure note's own `at` (`failed` delta: `at`) |

A done item yields only `done` plus any `unknown_dep:*`; a user-paused item below the failure cap yields only `unknown_dep:*`; the `note@<at>` and `failed@<at>` conditions are derived for every item, done and paused included, because a user instruction is never inert and a failed run's work is never settled. A newer run note clears `note@`, and a newer user or chat note is a new key and a change again; a later non-failure run note clears `failed@`, and a newer failure note is a new key and a change again. The `failed` delta serializes as `{"kind":"failed","id":…,"at":…}`, the same fields as `note`. A key absent from `reported` is **new** and goes into `changes`; a key already in `reported` goes into `open`. After evaluation `reported` is replaced by the current set, sorted (empty ⇒ omitted), so a condition that clears and returns fires again. **Event deltas** — `changed` probe fields, change appear/switch, `stage_advance`, `review_fail` — are always new; their baselines are consumed in the same write. **Notices** (a single probe failure below the cap, a budget skip, gh unavailable) never gate; reaching the cap produces the gating `paused` condition. `changed = len(changes) > 0`.

#### Idle-floor recheck

`operator.PendingIdleRecheck(state, windows)` returns the earliest pending `AgentStateEpoch + idleFloor` from the ledger's pane-probed items with `scope.pane`. An eligible item is unfinished and unpaused, joins to its current pane, and has idle state with a positive epoch. It shares the check's active-sibling rule and skips recycled panes whose shell PID differs from the stored PID. An active sibling in the same window blocks the crossing even when it has no tracked item.

A crossing strictly after `last_check_at` is pending. An empty or invalid timestamp behaves as zero time. An overdue crossing remains due until a check records `last_check_at` at or after the crossing or its pane stops qualifying. A check that fails before recording that timestamp leaves the crossing pending. The [cron evaluator](/run-kit/cron.md) uses the returned time to cap the next scheduled check.

### Requirement: `CheckResult` shape

`{checked_at, changed, changes, open, notices}`; the three lists marshal as `[]` when empty and are ordered by tracked-list order, then emission order. `CheckDelta` carries `kind, id` plus the kind's fields in a pinned key order: `pane` (pane kinds, `agent_state` and `agent_aged`), `fields` (`changed`), optional `first` (`changed` probe), `then` (`done`: the item's `then` or null), `age` (`stale`, `due`), `instruction` (`due`), `at` (`note`), `error`/`failures`/`paused` (`paused`), `found` (`pane_mismatch`, nullable), `command` (`agent_exited`, nullable), `from`/`to` (`stage_advance`, `review_fail`, `agent_state`; `agent_aged` carries only `to`), `duration` (`agent_state`, `agent_aged`), `dep` (`unknown_dep`). Kinds: `changed, done, pane_death, pane_mismatch, agent_exited, stage_advance, review_fail, agent_state, agent_aged, paused, stale, due, unknown_dep, note`. `CheckNotice` is `{id, kind, error, failures}` with kinds `probe_error`, `skipped`, `gh_unavailable`. fab's chat render frame (`tick_count`, `last_tick_at`, `fleet_summary`, rendered `items:` rows, `candidates:`) has no counterpart.

The check emits `"first": true` on a `changed` probe delta only when the re-read item's `last` is empty as the outcome is applied. A populated `last` with a null field is a nonempty baseline, so a later change to that field omits `first`. The mark is part of the check record's delta JSON and carries through to the wrapper's run record. See [Operator Loop](/run-kit/operator-loop.md#requirement-run-records-brief-and-log).

### Requirement: `rk operator check`

`rk operator check [-L <server>] [--json]` calls `operator.Check` in-process (no daemon needed) and writes the baselines exactly as the daemon's call does — it consumes the edges it reports, so an immediate second run lists them under `open`. Every check stamps `last_check_at` through the locked `Mutate`, so the first `rk operator check` on a server creates the state file just as `adopt` and `track add` do; the file's existence flips the display source and is the switch for the daemon's loop seeding ([cron](/run-kit/cron.md) § Operator Loop Entry). `-L/--server` is the same resolution as `track` (`operatorServer`: explicit and validated through `validate.ValidateServerName`, else the caller's own server from `$TMUX`). Human output: a header `no change` or `changed <n>`, followed by `, open <n>` and `, notices <n>` when non-zero, then one tab-aligned `<new|open|note>  <id>  <kind>  <detail>` row per change, open condition, and notice (the row label `note` marks a notice; a `note` delta is a `new` or `open` row of kind `note` whose detail is its `at`). `--json` emits `CheckResult` through the shared `outputSink` envelope. Exit codes: 0 checked (changed or not), 1 operational (state unreadable or busy, tmux listing failure), 2 usage. There is no `--dry-run`; `track list --json` is the read-only view. The check is never a way to make the operator look: it consumes the edges it reports, so a bare run swallows a change without starting a run — the door for that is `rk operator wake`.

### Requirement: `rk operator wake`

`rk operator wake [-L <server>] [--reason <text>] [--json]` is the trigger door: it writes the server's wake marker (`cron/<slug>.wake` — [cron](/run-kit/cron.md) § Operator Loop Entry → Trigger marker) with `cron.WriteWakeMarker` under `cron.DefaultDir()` (ensuring the directory), and the next cron tick fires the operator loop with `trigger:<reason>`. `-L/--server` resolves like `check` (`operatorServer`, validated through `validate.ValidateServerName`); `--reason` is normalized by `cron.NormalizeWakeReason` and defaults to `manual`. It needs no daemon and no tmux call, and does not check server liveness: a marker written for a dead server waits on disk and fires when that server is live again. Output is one confirmation line or, with `--json`, the shared `outputSink` envelope around `{server, reason}`. Exit codes: 0 written, 1 operational (the cron directory is not writable), 2 usage (bad server name, bad reason, extra arguments). Help text follows the `check` layout (Flags / Examples / Exit codes) and says it is the door, never a bare `rk operator check`. It is CLI-only like `check` and `brief`. The full trigger set — including the PR-event receiver that writes the same marker — is in [operator-triggers](/run-kit/operator-triggers.md). `POST /api/operator/wake` is the same write over HTTP ([api-and-sockets](/run-kit/api-and-sockets.md) § `/api/operator/wake`).

### Requirement: Surface conformance

`rk help-dump` walks the cobra tree, so `operator adopt`, `operator brief`, `operator check`, `operator wake`, and `operator track` with its nine verbs appear without a fixture change. Help text follows the toolkit conventions — Examples and Exit codes sections, no backticks in flag help ([toolkit-standards](/run-kit/toolkit-standards.md) § A new command surface is checked against help-dump and Principle 9). The verbs, `check`, `wake`, and `brief` are CLI-only: the MCP proxy's allowlisted table has no rows for them.

## Design Decisions

### Sidecar lock, locked re-read, lock-free reads
**Decision**: Writers hold `flock` on `<slug>.yaml.lock` and re-read the data file inside it; readers take no lock.
**Why**: `fsatomic` replaces the data file by rename, so a lock on it would be orphaned; the atomic rename gives readers a complete file; the re-read makes external writes win (Constitution II). The operator chat, scheduled runs, and the daemon write the same file concurrently.
**Rejected**: Locking the data file (broken by the rename); an in-memory cache (violates durable-before-acknowledged).
*Introduced by*: 261111-7iz0-operator-state-engine

### Named servers never fall back to the default ledger
**Decision**: An unknown socket path for a non-`default` server is an error in every state-path resolution; only `default` keeps the `default` slug fallback.
**Why**: A silent fallback has a run on a non-default server read an empty `default.yaml`, report that an item does not exist, and write its notes to the wrong ledger. It matches the operator loop's run-file path, which refuses an unknown socket ([operator-loop](/run-kit/operator-loop.md) § Run records, brief, and log).
**Rejected**: Dropping the fallback for `default` too (it breaks plain-shell `rk operator track` when no tmux server is running).
*Introduced by*: 261114-qxos-operator-run-explicit-server

### Notes replace `text`; `kind: note` stays
**Decision**: Prose lives only in `notes`; a note item is an item whose content is its notes list; adopt turns fab's old `text` into the first note.
**Why**: One concept and one place for prose; the notes list is the operator's memory across runs.
**Rejected**: Keeping both `text` and `notes` (two concepts for the same prose).
*Introduced by*: 261111-7iz0-operator-state-engine

### Count-capped, append-only notes
**Decision**: 50 notes per item (oldest pruned) and 1000 runes per note (error, never truncation); no per-note delete verb.
**Why**: Readers (run brief, drawer) want a bounded number of entries; the rune cap bounds bytes indirectly; literal append-only keeps a chat and a run from erasing each other's memory. A delete verb can be added later without a migration.
**Rejected**: A byte budget (harder to explain to a writer); a delete verb (a race over memory).
*Introduced by*: 261111-7iz0-operator-state-engine

### Adopt is explicit and merge-never-clobber
**Decision**: Adopt is invoked only by the user, reads fab's file read-only, matches by id, and never overwrites an id rk already holds; there is no `--force`.
**Why**: Until cutover the live operator keeps using fab's file through the installed binaries, so import must not disturb it; rk's copy may already have progressed past fab's (Constitution II — external/rk writes win); a legacy file on disk may be hand-drifted, so one bad item is skipped, not fatal.
**Rejected**: Automatic adopt on read (hidden writes, races the live operator); replace-on-readopt (clobbers progress).
*Introduced by*: 261111-7iz0-operator-state-engine

### Display reads rk's file when it exists, never adopting
**Decision**: The sessions payload and the notes route read rk's operator file whenever it exists on disk (even empty or corrupt, with no fall back) and fab's file otherwise; the read is tolerant and read-only.
**Why**: After adopt or the first `rk operator track add`, rk's file is the ledger, so fab's frozen copy must not be shown as live; before either, no server has an rk file, so live drawers keep reading fab's file unchanged and the display ships ahead of cutover.
**Rejected**: Auto-adopting on read (hidden writes that race the live operator); falling back to fab's file when rk's is empty or corrupt (resurrects the pre-adopt ledger).
*Introduced by*: 261111-0982-operator-tasks-rk-state-notes

### Port fab's schema, drop its clock and text
**Decision**: The schema, caps, predicate grammar, and legacy conversion are ported from fab-kit, while `clock_override`/`track clock` and the note `text` field are not; `branch_map` is carried with no `rm` verb, and kind `task` is kept.
**Why**: fab's code is battle-tested and keeping its shape lets adopt import files real operators already have; next-check timing is rk's own backoff, so a clock override has no owner here; `task` items and `branch_map` entries exist in live data and would be lost on adopt.
**Rejected**: Redesigning the schema (risk to live data); dropping `task` or `branch_map` (silent loss at adopt).
*Introduced by*: 261111-7iz0-operator-state-engine

### Edge-triggered standing conditions
**Decision**: Standing conditions (done, pane death/mismatch, agent exited, waiting/idle, failure-pause, stale, due, unknown dependency, unanswered note, unanswered failure) are reported in `changes` once, when their key first appears in an item's condition set, then listed in `open`; the item's `reported` field holds the last-reported set.
**Why**: Under the run loop every change launches a paid model run; fab's level-triggered re-emission would relaunch a run on every fire for a condition a run chose to leave alone.
**Rejected**: Porting fab's level-triggered deltas (cost repeats until a run acks); a separate cursor sidecar (memory split from the item, extra file to reconcile).
*Introduced by*: 261111-zm04-operator-check-probe-diff

### Probe outside the lock
**Decision**: The check observes (pane listing, process walk, probes) lock-free, then applies all results in one `Mutate`, discarding a probe outcome whose item's `checked_at` or argv moved meanwhile.
**Why**: Probes can take up to the 60s budget while the lock gives up after 5s; the chat, runs, and daemon all write the same file, and external writes must win (Constitution II).
**Rejected**: Probing inside the mutation as fab does (writers hit `ErrBusy`); raising the lock timeout (still blocks the chat for a minute).
*Introduced by*: 261111-zm04-operator-check-probe-diff

### Pane facts from rk, not fab
**Decision**: Pane state comes from rk's tmux listing, its reconciled agent state, its `.fab-status.yaml` derivation, and its process-tree walk, living in `internal/fabstatus` and `internal/proctree` so `internal/operator` can import them.
**Why**: The operator must work without fab; `cmd/rk` is package main and `internal/sessions` will import `internal/operator`, so the shared pieces need neutral homes.
**Rejected**: Shelling out to `fab pane map` (fab dependency, a subprocess per check); importing `internal/sessions` from `operator` (import cycle once the sessions payload reads operator state).
*Introduced by*: 261111-zm04-operator-check-probe-diff

### Scope writes are free, with a free-form `memo`
**Decision**: `track add/update --scope` merge any key with no allow-list, owner table or `--force`; `scope.memo` is the free-form area for AI and people, merged per member.
**Why**: The engine's intent lives in its own file ([operator-autopilot](/run-kit/operator-autopilot.md) § Engine state file), so no ledger scope key is something another writer can change under a running pass, and the allow-list that protected those keys has nothing left to protect. Giving the AI a sanctioned free-form place still keeps its extra facts in one inspectable spot.
**Rejected**: Keeping a deny-by-default allow-list with `--force` (covers writers by enumeration and grows with every key); claim/compare-and-set machinery in the engine (unbounded surface).
*Introduced by*: 261116-rxic-autopilot-own-state-mechanical-runs

### Code never decides from note text
**Decision**: Autopilot's escalation de-duplication uses a structured map on the engine item in its own file; notes are still written for humans and the run brief but are never read by a decision.
**Why**: Note text is an append-only log anyone may write; deciding from it lets a user note suppress or forge an escalation.
**Rejected**: Prefix-matching `escalated: …` notes.
*Introduced by*: 261114-8w1x-operator-autopilot-go

### Idle means the work stopped
**Decision**: `agent:idle` is a condition only when the idle has held `idleFloor` (3 minutes) and no other pane in the same tmux window is `active`; until then `scope.agent` advances silently, so the first idle past the gate is the edge and carries the real duration. `waiting` stays immediate and the 30-minute aged conditions are unchanged.
**Why**: 48 of 56 no-op operator runs fired on an idle under 60 s with a worker pane active in the same window — a `/fab-fff` parent idling between stages while its pane worker runs. Both facts are in the one pane snapshot the check already takes (Constitution X: derive, don't push).
**Rejected**: same worktree in another window as a sibling (start narrow; widen only if the data shows the gap); a model-side rule to ignore short idles (still pays for the run); a debounce in the cron wake path (the check, not the wake, decides whether a run launches).
*Introduced by*: 261120-9ypa-operator-check-idle-floor-stage-seed

### The ledger settles idle-floor crossings
**Decision**: Derive the crossing from the pane's epoch and settle it with the ledger's `last_check_at`. An unavailable crossing is zero time. The evaluator compares the deadline with its supplied tick time.
**Why**: A check can observe an idle pane under the floor even when the resulting run's log line is transcribed after the crossing. The ledger and pane epoch let the daemon derive the same crossing after a restart.
**Rejected**: The latest cron log timestamp conflates check and transcription time. An in-memory timer loses its deadline on a daemon restart.
*Introduced by*: 261206-g5vb-operator-loop-outcome-idle-recheck

### Aged agent states are a second condition, waiting on a lengthening ladder
**Decision**: A waiting state held 30 minutes adds `agent:waiting:aged:<n>`, where `<n>` is a ladder index over the thresholds 30m · 1h · 2h · 4h and then every 4h (`waitingLadderIndex`, named constants), reported as `agent_aged` once per rung and open in between; an idle state adds `agent:idle:aged` once per stretch. The keys drop out when the state changes, so each stretch starts over.
**Why**: Conditions are edge-triggered, so a prompt a run left open, or an idle agent nobody moved, never started another run; the brief rules' 30-minute auto-default and the stuck nudge need a run at that point. A prompt the user has not answered in two hours does not need a run every half hour, but it never goes quiet — the lengthening spacing keeps the escalation alive at a fraction of the model cost.
**Rejected**: re-reporting open conditions on every check (a model run per check while anything waits); a timer outside the check (a second clock beside the cron entry); a single aged report per stretch for waiting (a run that could not resolve the prompt went quiet for hours — on `loom`, five hours after two notifies — while the operator's job is to keep escalating until the agent moves); a fixed 30-minute bucket (an unanswered prompt cost a run, and a phone notification, every half hour indefinitely); repeating rungs for idle too (the check cannot tell finished work from stuck work, so every finished ad-hoc agent would cost a no-op run until untracked).
*Introduced by*: PR #1144 (direct change, no fab intake); ladder — 261202-wkzm-operator-condition-lifecycle

### An unanswered note is a condition with one owner
**Decision**: A user or chat note newer than the item's newest run note is the edge-triggered `note@<at>` condition on every item, and `PendingInstruction` is the only place the rule lives; run failure notes (`FailureNotePrefix`) are not answers.
**Why**: A note written from the drawer must start a run without waiting for an unrelated edge, and a key per instruction note makes each new note fire once. Judgment and check must never disagree about what is pending, so one helper serves both. The failure-note skip reads only `by: run` notes, which cannot suppress anyone's instruction — a forged one merely keeps it pending — so it does not break the rule that decisions never read note text for escalations.
**Rejected**: Leaving notes out of the check (a note alone never started a run); a second copy of the rule in the judgment scan; counting a failure note as an answer (the instruction would be dropped by a run that never read it).
*Introduced by*: 261120-pgns-operator-trigger-door-failure-streaks

### A failed run is retried, not forgotten
**Decision**: The wrapper's `run failed:` note is itself the condition: `failed@<at>` holds while the item's newest run note is a failure note, keyed by that note's `at`, on every item. The next fire reports it once as a judgment reason `failed <at>`. A newer non-failure `by: run` note clears it, including an escalation that records the retry in its diagnosis. A failed retry writes a newer failure note with a new key and one more fire. See [Operator Run Brief](/run-kit/operator-brief.md#requirement-exit-contract).
**Why**: The check consumes the edges it reports, so a run that failed after the check left the item's condition open forever — on a done item, permanently, because a done item yields no further edge. The failure note is already durable state on the item (Constitution II), so deriving the condition from it needs no new file, counter or timer; the failure-streak ladder already spaces consecutive failing fires.
**Rejected**: Un-consuming the edge on failure (the wrapper would have to rewrite `reported` and the check would need to know run outcomes); a forced re-run (the plan's no-forced-run rule); a fallback scan in the judgment set (an un-noted failure would ride every later run); counting a failure note as an answer to `note@` (see "An unanswered note is a condition with one owner" — the two rules stay separate).
*Introduced by*: 261124-5j8o-retry-after-failed-run

### A clean run answers what it was shown
**Decision**: The run wrapper (Go), not the model, records `answered_note_at` on each judgment-set item after a clean exit (exit 0 plus an `outcome:` line from a launcher that actually ran), for instructions dated at or before the run's `started_at`, in the same locked `Mutate` that updates the quiet streak. An instruction written during the run stays pending. Failed and lost runs and mechanical-only ends write nothing, so a retry (`failed@<at>`) still carries the note.
**Why**: Only a later `by: run` note cleared `PendingInstruction`, and a run that does nothing writes no note (the exit contract), so a standing instruction rode every run forever — on one server each of five plan notes was in 84 runs. The model cannot be trusted to write "I saw it" notes (exactly the no-op note the exit contract removed); the wrapper already writes the failure notes and knows the judgment set it rendered.
**Rejected**: Model-written acknowledgement notes (re-introduces no-op notes); clearing `PendingInstruction` itself (the drawer's pending marker means "no run note since"); recording the answer in the check (the check does not know which items a run was shown or how it ended).
*Introduced by*: 261202-wkzm-operator-condition-lifecycle

### Quiet streak on the ledger item
**Decision**: Per-item, per-reason-kind consecutive quiet-run counts live on the ledger item (`quiet`), wrapper-written under the ledger lock; a streak suppresses its kind at 3 until a new condition key or a newer user/chat note arrives.
**Why**: Ledger writes are already lock-serialized with `Check`, so contention is not a problem; the item is where the judgment set already reads from; "no run note, no notify, no autopilot action" is a mechanical no-op definition given the exit contract.
**Rejected**: A sidecar file beside the run records (a second source to reconcile, no contention benefit); a pre-run decision model (cost and a second judge before the judge).
*Introduced by*: 261202-wkzm-operator-condition-lifecycle

### A manual trigger waives the idle floor, not the sibling rule
**Decision**: `CheckOptions.IgnoreIdleFloor` reports an idle agent regardless of how long it has been idle; the operator loop sets it for a `trigger:manual` fire (Check now, `rk operator wake` with the default reason). An `active` pane in the same window still suppresses the idle.
**Why**: The floor filters automatic edges — a `/fab-fff` parent idles for seconds between stages. A manual trigger is the user saying "look now": on loom a Check now pressed 24 s after an agent finished its intake was a free no-op, and the `/fab-fff` send waited six minutes for the ladder. A worker still running beside the pane is "not stopped" whoever asked.
**Rejected**: lowering `idleFloor` (brings the no-op runs back for every automatic edge); waiving the floor for every `trigger:` reason (a PR event says nothing about the agent's idle).
*Introduced by*: PR (direct change, no fab intake) — manual-trigger-ignores-idle-floor
