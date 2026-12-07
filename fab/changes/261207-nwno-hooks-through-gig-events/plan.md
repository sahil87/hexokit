# Plan: Hooks through gig events (step KC)

**Change**: 261207-nwno-hooks-through-gig-events
**Intake**: `intake.md`

## Requirements

### Hooks: the gig events client

#### R1: One gig client for lifecycle events
`internal/gigfacts` SHALL gain the events calls — `EventsInstall`, `EventsRemove`, `EventsStatus` — built on the shared runner `gigsettings.Exec`, so no second place in hexokit builds a gig argv. A non-zero exit carrying a valid schema-1 envelope SHALL be data (parsed), not a transport error; a missing gig SHALL be `gigsettings.ErrNotInstalled`.

- **GIVEN** the installed gig (v0.5.4) and a throwaway HOME
- **WHEN** `EventsInstall` runs with `--dry-run`
- **THEN** it returns one row per visited CLI with `cli`, `path`, `action`, `entries`, `note`/`reason`
- **AND** `EventsStatus` parses exit 1 rows as data

#### R2: The payload facts reach the seed cache
`gigfacts.CLI` SHALL decode `events.payload` (`chat_field`, `mid_turn_sources`, `idle_field`), and the seed cache format version SHALL be bumped 1 → 2 so a KA-era cache without `events` is refetched rather than trusted.

- **GIVEN** a cache document with `"cache": 1`
- **WHEN** `ReadCache` runs
- **THEN** it reports the cache unusable
- **AND** `Load` refetches through gig and rewrites the cache

#### R3: The installed hook line
`xk agent setup` SHALL run, through the one client, `gig events install --by hexokit --json -- <rk> agent hook --agent {cli} --chat-field={chat_field} --mid-turn-sources={mid_turn_sources} --idle-field={idle_field} {moment}`. `<rk>` SHALL be the rk-owned launcher when the launcher-pointer step reports it in place, else the stable `resolveRkPath()` path; both validated by `validateHookPath`.

- **GIVEN** an install run with the launcher in place
- **WHEN** the hooks step runs
- **THEN** the recorded argv's first element is `selfpath.LauncherFor(home)`
- **AND** a foreign/declined pointer records the stable path instead

### Hooks: the hook writer

#### R4: Flags and moment names
`xk agent hook` SHALL gain `--chat-field`, `--mid-turn-sources`, `--idle-field`, and SHALL accept gig's moment names beside today's tokens. The moment→token mapping SHALL be a named type with constants, a `Parse` function and an `//exhaustive:enforce` switch. The never-fail machinery SHALL be unchanged.

- **GIVEN** token `session_start`
- **WHEN** the hook fires
- **THEN** it behaves as `stamp`
- **AND** `turn_start`, `tool_start`, `tool_end` behave as `active`; `session_end` as `idle`; an unknown token is a silent no-op

#### R5: Fact resolution per fire (no gig run)
A present flag SHALL be authoritative even when empty; an absent flag SHALL be read from the seed cache's `events.payload`; with neither, the state write SHALL proceed, the session stamp SHALL be skipped and the stamp token's boot idle write SHALL be withheld. `--agent` SHALL accept any token matching `^[a-z][a-z0-9-]*$`, canonicalized through the cache's `LookupComm`.

- **GIVEN** a legacy `--agent claude stamp` line and a seed cache
- **WHEN** the hook fires
- **THEN** the chat field, mid-turn sources and idle field come from the cache
- **AND** with no flags and no cache, no session stamp is written and no boot idle write lands

### Hooks: setup's hand-over and consent

#### R6: The run-kit hand-over
`xk agent setup` SHALL keep the legacy removal half in `cmd/rk/agent_setup_legacy.go` for one release and SHALL run it before `gig events install` (and before `gig events rm` on uninstall). The install builders SHALL be deleted: `mergeHooks`, `rkHookEntry`, `mergeNamedHook`, `agyNamedHookEntry`, `copilotHooks`/`copilotHooksFile`, `kimiHooks`/`kimiHooksBlock` body, `opencodePluginFile`, the `agentRegistry` table, `postInstallNote`, `renderHooksSummary`, and `agent_registry.go`.

- **GIVEN** a settings file with an old `run-kit` wrapper
- **WHEN** setup installs
- **THEN** the old entry is removed and `gig events install` runs afterwards
- **AND** a foreign handler beside it survives

#### R7: Consent, dry-run and output
The hooks step SHALL keep setup's consent model: preview via legacy findings plus `gig events ... --dry-run --json`; one chatter line and no prompt when every CLI is `unchanged`/`absent` and nothing legacy remains; a per-CLI summary (never file contents); one consent; then legacy writes and the real gig call. A CLI gig reports `failed` SHALL be reported on stderr, the remaining steps SHALL still run, and the command SHALL exit non-zero at the end. `--dry-run` SHALL write nothing. The install timeout SHALL be a named 30 s constant.

- **GIVEN** `--dry-run`
- **WHEN** the hooks step runs
- **THEN** gig receives `--dry-run`, no file is written, and the summary is on the data channel

### Doctor

#### R8: `agent hooks` from `gig events status`
`xk doctor`'s `agent hooks` row SHALL be computed from `gig events status --json`, pure over an injected status reader, per the intake's 1e table: gig missing/too old → skipped-OK naming the gig row; a stale/dangling/error hexokit row → FAIL with the CLI, path and `re-run xk agent setup`; legacy entries present → FAIL naming the count and path; a recorded installed CLI with `present:false` → OK with a WARNING; all current → OK naming the CLIs; no rows → OK `not installed`.

- **GIVEN** a status row `{tool:"hexokit", present:true, current:false}`
- **WHEN** the check runs
- **THEN** it fails with a re-run hint
- **AND** the `onPath`/`agentBinaryOnPath` dependency is gone

### Closing

#### R9: Specs, constitution and site docs
`docs/specs/cli-layering.md` SHALL gain gig as the third layer; `fab/project/constitution.md` Principle III SHALL name gig and bump to 3.1.0; `docs/specs/agent-state.md` SHALL replace the per-agent registry with the moment→token table and point at gig for native events; `docs/site/agent-hooks.md` SHALL replace the capability matrix with the moment→state table and a link to gig's supported-CLI page.

- **GIVEN** the changed hook model
- **WHEN** a reader opens the spec or site page
- **THEN** it names gig as the owner of agent CLI facts and links to gig

#### R10: The regrowth guard
A Go test in a new package `internal/agentnameguard` SHALL parse every non-test `.go` file under `app/backend/` with `go/parser` and fail when a string literal whose trimmed, lower-cased value exactly equals an agent CLI name (from KA's committed `gig clis` fixture) appears outside a per-path allowlist with reasons. A stale allowlist entry SHALL fail too.

- **GIVEN** a new table row `provider: "claude"`
- **WHEN** the guard runs
- **THEN** it fails naming the file and literal

### Design Decisions

#### The events client parses non-zero exits as data
**Decision**: `gigfacts` events calls run through `gigsettings.Exec` directly and decode a schema-1 envelope even on exit 1, treating an error envelope as a refusal.
**Why**: `gig events status` and `install` exit 1 when a row is stale or a CLI failed while printing a valid result; `ReadJSON`'s classifier treats that as unavailable.
**Rejected**: Extending `ReadJSON` for every caller — that would weaken the settings client's error contract for code that genuinely expects exit 0.
*Introduced by*: 261207-nwno-hooks-through-gig-events

### Non-Goals

- No gig change; no new version floor (v0.5.3 already carries `events`).
- No change to what a hook writes or to the `@rk_pane_agent_*` options.
- No hardening of gig's installers or the delivery mechanism (use them as-is).

## Tasks

### Phase 1: Setup and tests

- [x] T001 Extend `app/backend/internal/testutil/gig.go` `GigStub` to answer `events install|rm [--dry-run] --json` and `events status --json` with gig's shapes (including exit 1 + envelope for a stale status and a `failed` install row), recording argv. <!-- R1 -->
- [x] T002 Write `app/backend/internal/gigfacts/events_test.go` and extend `gigfacts_test.go`: events decode/argv/exit-1 parsing, `events.payload` decode, cache v1 refused and refetched. <!-- R1, R2 -->

### Phase 2: Core implementation

- [x] T003 Add `app/backend/internal/gigfacts/events.go` (`EventsInstall`, `EventsRemove`, `EventsStatus`, `HookArgv`, `ToolName`, `EventsTimeout`) and `Events` payload types in `gigfacts.go`; bump `cacheVersion` to 2 in `cache.go`. <!-- R1, R2 -->
- [x] T004 Rewrite `app/backend/cmd/rk/agent_hook.go`: `agentHookMoment` type + `Parse` + `//exhaustive:enforce` token switch; `--chat-field`/`--mid-turn-sources`/`--idle-field` flags; generic payload decode; fact resolution flag → cache → fail-safe; canonical agent name; process facts from the cache; `codexstate.CLIName`. <!-- R4, R5 -->
- [x] T005 Create `app/backend/cmd/rk/agent_setup_legacy.go`: legacy target table, ownership recognizers (moved from `agent_setup_ownership.go`, `legacy…` wrapper builders), `legacyFindings`, and the removal functions (`unmergeHooks`, `unmergeNamedHook`, owned-file removal, `removeMarkerBlock`), header noting deletion one release on. <!-- R6 -->
- [x] T006 Rewrite setup's hooks step in `app/backend/cmd/rk/agent_setup.go` (`agentHooksStep`): legacy preview/removal, gig preview + consent, real install/rm, failure accumulation; delete `removeLegacySkill` and the install builders; drop `agent_registry.go`. <!-- R3, R6, R7 -->
- [x] T007 Rework `app/backend/cmd/rk/agent_setup_test.go` and `agent_setup_markers_test.go`: delete installer tests, keep/rework removal tests in `agent_setup_legacy_test.go`, add setup hook-step tests (argv, launcher, dry-run, nothing-to-do, non-TTY refusal, failed row, missing gig). <!-- R3, R6, R7 -->
- [x] T008 Rewrite `agentHooksCheck` in `app/backend/cmd/rk/doctor.go` over an injected `gig events status` reader plus legacy findings; delete the per-format status functions and their tests; add one table test per row of intake 1e. <!-- R8 -->

### Phase 3: Closing docs, guard and evidence

- [x] T009 Update `docs/specs/cli-layering.md` (third layer) and `docs/specs/agent-state.md` (moment→token table, gig pointer). <!-- R9 -->
- [x] T010 Update `fab/project/constitution.md` Principle III and version 3.1.0. <!-- R9 -->
- [x] T011 Update `docs/site/agent-hooks.md`: moment→state table, link to gig's supported-CLI page; check against `shll standards`. <!-- R9 -->
- [x] T012 Add `app/backend/internal/agentnameguard/` (`doc.go`, `guard_test.go`) reading the fixture names, with a per-path allowlist and stale-entry failure. <!-- R10 -->
- [x] T013 Add `app/backend/tests/demo/agent-setup-gig.demo`; extend `scripts/demo.sh`'s gig stub with `events` answers. <!-- R3, R7, R8 -->

### Phase 4: Verification

- [x] T014 Run `just lint` and `just test-backend`, fix failures, and confirm the guard's allowlist is exactly what the tree yields. <!-- R1, R2, R3, R4, R5, R6, R7, R8, R10 -->

## Execution Order

- T001 → T002 → T003
- T003 blocks T004 and T006
- T005 blocks T006 and T008
- T004 and T005 are independent of each other
- T006 and T007 pair; T008 depends on T005
- T012 depends on T006 (deletions settle the allowlist)
- T013 depends on T003 and T008
- T014 last

## Acceptance

### Functional Completeness

- [ ] A-001 R1: `gigfacts.EventsInstall/Remove/Status` exist, build their argv inside `gigfacts`, and parse exit-1 envelopes as data
- [ ] A-002 R2: `events.payload` decodes and a `"cache": 1` document is refused and refetched
- [ ] A-003 R3: setup installs through `gig events install --by hexokit --json -- <launcher|stable> agent hook … {moment}` with the placeholders verbatim
- [ ] A-004 R4: every gig moment maps to its token; unknown tokens no-op; the mapping switch is exhaustive
- [ ] A-005 R5: flags beat the cache; absent flags read the cache; no flags and no cache withhold the stamp boot write and skip the session stamp
- [ ] A-006 R6: `agent_registry.go` and every install builder are gone; the legacy removal half lives in `agent_setup_legacy.go` and runs before the gig call
- [ ] A-007 R7: preview/consent/no-write dry-run/failed-row/non-TTY behaviour match the intake
- [ ] A-008 R8: the `agent hooks` row is computed from `gig events status` over an injected reader
- [ ] A-009 R9: cli-layering, constitution (3.1.0), agent-state and agent-hooks all name gig's ownership
- [ ] A-010 R10: the guard fails on an agent CLI name literal outside the allowlist and on a stale allowlist entry

### Behavioral Correctness

- [ ] A-011 R5: old `--agent claude stamp` lines behave as today against the seed cache
- [ ] A-012 R3: a foreign/declined launcher records the stable path in the argv
- [ ] A-013 R7: a gig `failed` row still lets the remaining setup steps run and exits non-zero
- [ ] A-014 R8: a dangling hexokit row fails naming the path; a missing gig is skipped-OK

### Removal Verification

- [ ] A-015 R6: no installer builder, `agentRegistry`, `agentRuntimes`, `providerRuntime`, `agentRuntimeForName`, `agentBinaryOnPath`, `registeredProvider` or `removeLegacySkill` remains

### Scenario Coverage

- [ ] A-016 R4: a test exercises every moment→token pair and every token's write path
- [ ] A-017 R8: a table test covers every row of intake 1e
- [ ] A-018 R10: the guard runs green against the tree and fails on a synthetic table row

### Edge Cases & Error Handling

- [ ] A-019 R1: gig missing from `EventsInstall` returns the install hint; setup refuses install before any write
- [ ] A-020 R5: an idle write with an `--idle-field=fullyIdle` payload gate stays `active` unless the field is true
- [ ] A-021 R7: uninstall without gig still removes legacy files and reports that gig is needed

### Code Quality

- [ ] A-022 Pattern consistency: new code follows the surrounding naming, output-sink and seam patterns
- [ ] A-023 No unnecessary duplication: the events argv and the run-kit recognizers each live in one place
- [ ] A-024 Closed sets: the moment type and the legacy installer kind are named types with constants; enforced switches are default-less

### Security

- [ ] A-025 Any hook path embedded in a gig argv is validated by `validateHookPath`; no shell string is built

## Notes

- Check items as you review: `- [x]`

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | The events client parses exit-1 schema-1 envelopes as data | gig's status/install contract; intake 1d/1e | S:90 R:85 A:90 D:90 |
| 2 | Certain | `removeLegacySkill` is deleted (its one-release window elapsed at #381, July 2026) | Intake 1c/assumption 15; `git log -S` | S:85 R:80 A:95 D:90 |
| 3 | Confident | Commands that need flags use `hookFlagSet` with per-flag `Changed` booleans | `cmd.Flags().Changed` is the only presence signal cobra gives | S:80 R:85 A:85 D:80 |
| 4 | Confident | Setup accumulates a hooks-step failure and returns it after the other steps | Intake 1d point 5 ("remaining steps still run, exits non-zero at the end") | S:80 R:80 A:80 D:75 |
| 5 | Confident | The guard allowlist is exactly the KB-owned files plus `internal/tmux/agent_codex.go` and the legacy file | Grep of exact literals at apply time; parked codexstate/codexstatus carry no exact literal | S:75 R:85 A:80 D:70 |
| 6 | Confident | Doctor treats tool `""` and `"*"` status rows as hexokit-attributable file errors | gig's `problemTool = "*"` and empty conflict tool | S:75 R:85 A:75 D:70 |
| 7 | Confident | `agentHooksCheck` skips with a note when the gig version is missing or below the floor | Intake 1e row 1; avoids double-failing one cause | S:80 R:85 A:85 D:80 |
| 8 | Confident | The demo's stub gig answers `events install|rm|status` with fixed envelopes | Demo rig has no real gig config; intake 1g | S:70 R:85 A:80 D:75 |

8 assumptions (2 certain, 6 confident).
