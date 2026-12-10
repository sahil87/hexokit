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
<!-- rework: cycle 3 — revise requirements: install first, then remove legacy entries only where gig accepted every CLI sharing the file; replaces removal-before-install with snapshot/restore -->
`xk agent setup` SHALL keep the legacy removal half in `cmd/rk/agent_setup_legacy.go` for one release. On **install** the order SHALL be: (1) run the real `gig events install` restricted with `--cli` to exactly the CLI list approved at consent (never an unrestricted call after consent), excluding every CLI whose legacy file holds old entries that cannot be removed exactly (an old wrapper outside a unit the old installer would regenerate, an ambiguous Kimi marker block, a Copilot run-kit.json that does not parse). The rest of a config file is not judged by the cleanup — gig refuses a config it cannot parse; (2) only then remove the old `run-kit` entries, from a legacy file only when **every** CLI whose legacy target resolves to that file (same file identity: resolved path plus `os.SameFile`, so symlinks and hard links group together) is approved and gig reported it `written` or `unchanged`. A CLI gig refused, skipped or failed, or a call that failed outright, keeps every legacy file it maps to untouched — so no path ever leaves a CLI without a working hook, and no snapshot/restore logic is needed. A short window in which both the old and the gig entry fire is accepted: both write the same idempotent state. On **uninstall** the legacy removal and `gig events rm` are independent: legacy removal runs on consent, a gig rm failure is reported and never undoes it. The install builders SHALL be deleted: `mergeHooks`, `rkHookEntry`, `mergeNamedHook`, `agyNamedHookEntry`, `copilotHooks`/`copilotHooksFile`, `kimiHooks`/`kimiHooksBlock` body, `opencodePluginFile`, the `agentRegistry` table, `postInstallNote`, `renderHooksSummary`, and `agent_registry.go`.

- **GIVEN** a settings file with an old `run-kit` wrapper
- **WHEN** setup installs and gig reports that CLI `written`
- **THEN** `gig events install` ran first and the old entry is removed afterwards
- **AND** a foreign handler beside it survives
- **GIVEN** gig refuses, skips or fails a CLI (with or without a reported path), or the real call fails
- **WHEN** setup installs
- **THEN** every legacy file that CLI maps to, through any alias, is byte-identical afterwards
- **GIVEN** a legacy file whose old entries cannot be removed exactly (e.g. an unterminated Kimi block, or an old entry the person edited)
- **WHEN** setup installs
- **THEN** that CLI is excluded from gig's `--cli` list and the file is byte-identical afterwards

#### R7: Consent, dry-run and output
<!-- rework: cycle 3 — revise requirements: nothing is written before consent; preview names the post-install legacy rule -->
The hooks step SHALL keep setup's consent model: preview via legacy findings plus `gig events ... --dry-run --json`; one chatter line and no prompt when every CLI is `unchanged`/`absent`/`skipped`, the registration is current, and nothing legacy remains; a per-CLI summary (never file contents) whose legacy lines say the old entries are removed after gig accepts that CLI; one consent; then the real gig call and the legacy writes per R6. **Nothing** is written before consent — including the gig-facts seed cache: a refused, declined or non-TTY run writes no file; the cache refresh runs on the consented path (also when hooks are already current) and `--dry-run` writes nothing. A CLI gig reports `failed` SHALL be reported on stderr, the remaining steps SHALL still run, and the command SHALL exit non-zero at the end with every reason joined. Registration presence SHALL be decided from the record path gig reports, inspected with `Lstat` (a dangling symlink is present); an inspection error other than not-exist SHALL be returned, never read as absence. The install timeout SHALL be a named 30 s constant.

- **GIVEN** `--dry-run`
- **WHEN** the hooks step runs
- **THEN** gig receives `--dry-run`, no file is written, and the summary is on the data channel
- **GIVEN** stdin is not a TTY and no `--yes`
- **WHEN** hooks are pending
- **THEN** setup refuses and no file (including `gig-facts.json`) is created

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

#### Install first, then remove the old entries
**Decision**: Setup runs the real `gig events install` (restricted to the approved CLIs) before removing old `run-kit` entries, and removes them only from files whose every CLI gig accepted.
**Why**: Removal-before-install needed snapshots and restores to survive a refused or failed gig write, and each review cycle found another alias, lock or race in which a CLI lost its only working hook. Installing first makes the failure case a no-op.
**Rejected**: Removal-before-install with byte snapshots and restore — correct only if every failure path is anticipated; the plan's "runs it before" wording is kept in spirit (old entries never outlive a successful install).
*Introduced by*: 261207-nwno-hooks-through-gig-events

#### Config directories rearranged during one setup run are out of scope
**Decision**: The one-release hand-over decides each legacy file's fate from file identities read before consent. It does not defend against a person repointing a legacy config symlink while the consent prompt is open, nor against a symlink layout in which one CLI's gig destination is another CLI's legacy file (e.g. `~/.claude` linked to `~/.gemini` with `CLAUDE_CONFIG_DIR` elsewhere).
**Why**: Both need someone to rearrange agent config directories in the middle of a single `xk agent setup` run, or to share one CLI's config file with another through symlinks — neither is a supported layout. The code lives for one release, each review round found a further variant, and guarding them means re-resolving and re-proving every path at write time for code that is about to be deleted. The user accepted these limits (review of 2026-12-08).
**Rejected**: Re-resolving each cleanup path immediately before its edit and refusing any CLI whose gig destination resolves to a protected legacy file — correct, but disproportionate for a hand-over deleted one release on.
*Introduced by*: 261207-nwno-hooks-through-gig-events

#### Old entries are recognized by exact regeneration
**Decision**: Every legacy target is read once by `inspectLegacyTarget`, which both counting and removal use. A unit — one nested hook group, agy's named key, the Copilot file, the Kimi block, the OpenCode plugin — is the old xk's only when it is exactly what an old installer generates for the paths, provider and state parsed from it (the historical tables and both whole-file generator versions are kept as recognizers), and every old wrapper in a file must sit inside such a unit; otherwise the file is a named problem left byte-identical. Every change goes through one writer: `writeLegacyFile` (atomic temp-and-rename on the real file behind any symlink, mode restored, via `internal/fsatomic`) or `deleteLegacyFile` (a plain regular file only; the parent is never pruned).
**Why**: Shape checks approximated what the old installer wrote, and each review round found the next loophole (customized handlers, copied entries, value types, number decoding). Byte-for-byte regeneration has no gap to find: anything else is, by definition, not what we wrote. An old entry the person edited stays in place (firing alongside gig's, harmlessly) and is reported.
**Rejected**: Shape-based ownership checks, and validating the whole of another tool's config (a TOML parser) — the cleanup's job is its own entries; gig refuses configs it cannot parse.
*Introduced by*: 261207-nwno-hooks-through-gig-events

### Non-Goals

- No gig change; no new version floor (v0.5.3 already carries `events`).
- No change to what a hook writes or to the `@rk_pane_agent_*` options.
- No hardening of gig's installers or the delivery mechanism (use them as-is).
- No defence against legacy config symlinks repointed during a setup run, or against one CLI's gig destination being another CLI's legacy file through shared symlinks (see Design Decisions).

## Tasks

### Phase 1: Setup and tests

- [x] T001 Extend `app/backend/internal/testutil/gig.go` `GigStub` to answer `events install|rm [--dry-run] --json` and `events status --json` with gig's shapes (including exit 1 + envelope for a stale status and a `failed` install row), recording argv. <!-- R1 -->
- [x] T002 Write `app/backend/internal/gigfacts/events_test.go` and extend `gigfacts_test.go`: events decode/argv/exit-1 parsing, `events.payload` decode, cache v1 refused and refetched. <!-- R1, R2 -->

### Phase 2: Core implementation

- [x] T003 Add `app/backend/internal/gigfacts/events.go` (`EventsInstall`, `EventsRemove`, `EventsStatus`, `HookArgv`, `ToolName`, `EventsTimeout`) and `Events` payload types in `gigfacts.go`; bump `cacheVersion` to 2 in `cache.go`. <!-- rework: review: record_error + ErrNotInstalled hint in the events client --> <!-- rework: cycle 2 — EventsInstall takes an explicit --cli list --> <!-- rework: review 3: seed-cache read is bounded and non-blocking (internal/boundedfile); explicit repair verified with LoadCache --> <!-- R1, R2 -->
- [x] T004 Rewrite `app/backend/cmd/rk/agent_hook.go`: `agentHookMoment` type + `Parse` + `//exhaustive:enforce` token switch; `--chat-field`/`--mid-turn-sources`/`--idle-field` flags; generic payload decode; fact resolution flag → cache → fail-safe; canonical agent name; process facts from the cache; `codexstate.CLIName`. <!-- rework: review: decode common payload fields independently of the Codex struct; document the flagless no-op --> <!-- R4, R5 -->
- [x] T005 Create `app/backend/cmd/rk/agent_setup_legacy.go`: legacy target table, ownership recognizers (moved from `agent_setup_ownership.go`, `legacy…` wrapper builders), `legacyFindings`, and the removal functions (`unmergeHooks`, `unmergeNamedHook`, owned-file removal, `removeMarkerBlock`), header noting deletion one release on. <!-- rework: review: ownership only for historical provider tokens; surface malformed Kimi blocks --> <!-- rework: cycle 2 — problem files carry their installer kind for format-appropriate advice --> <!-- rework: cycle 3 — revise requirements: file-identity grouping helper for the install-first rule --> <!-- rework: review 2: Copilot ownership needs every handler to match a full historical wrapper; whole Kimi marker sequence validated; bounded non-blocking regular-file reads for legacy targets --> <!-- rework: review 3: ownership dispatched by legacy format (hook file vs plugin header line); malformed Copilot JSON is a legacy problem; removals continue past a failure; legacy cap scoped to legacy configs --> <!-- rework: review 4: one inspection per target and two rules — fail-closed ownership (exact historical shapes for the Copilot file, agy key and two-line OpenCode header; anything else is a problem) and one safe writer (atomic replace behind symlinks keeping mode via fsatomic; delete only a plain file; never prune the parent) --> <!-- rework: review 5: Kimi markers count only as comment lines outside TOML strings; handler values, events and required keys checked (Copilot matcher/version, agy timeout); nested hooks shape validated before counting; advice chosen by error class; published mode restored after the umask --> <!-- rework: review 6: ownership by exact regeneration (historical tables and both generator versions as recognizers; every wrapper must sit in an exact unit); R6 narrowed to our own entries --> <!-- R6 -->
- [x] T006 Rewrite setup's hooks step in `app/backend/cmd/rk/agent_setup.go` (`agentHooksStep`): legacy preview/removal, gig preview + consent, real install/rm, failure accumulation; delete `removeLegacySkill` and the install builders; drop `agent_registry.go`. <!-- rework: review: keep legacy hooks of refused CLIs, seed the facts cache on consent, registration-aware nothing-to-do, dry-run failure propagation, skipped rows --> <!-- rework: cycle 2 — per-file hand-over decided before consent, problem/refused files kept out of gig write, byte recovery on real-write failure, record-path uninstall detection, cache refresh before the nothing-to-do return, joined failure reasons --> <!-- rework: cycle 3 — install first then CLI-scoped legacy removal; approved --cli list; no writes before consent; Lstat record inspection; drop snapshot/restore --> <!-- rework: manual — cache repair only on affirmative consent (dry-run wins); uninstall legacy removal runs when gig rm preview fails; non-TTY refusal keeps preview/inspection diagnostics --> <!-- rework: manual — cache repair only on affirmative consent (dry-run wins); uninstall legacy removal runs when the gig rm preview fails; non-TTY refusal keeps preview/inspection diagnostics --> <!-- rework: review 2: launcher kept while gig entries may depend on it; cache write errors surfaced on the repair path; legacy problems joined when the rm preview is unavailable --> <!-- rework: review 3: cache repair re-checked with the identity test that triggered it; shell startup files keep plain reads --> <!-- R3, R6, R7 -->
- [x] T007 Rework `app/backend/cmd/rk/agent_setup_test.go` and `agent_setup_markers_test.go`: delete installer tests, keep/rework removal tests in `agent_setup_legacy_test.go`, add setup hook-step tests (argv, launcher, dry-run, nothing-to-do, non-TTY refusal, failed row, missing gig). <!-- rework: review: ordering assertions at mutation time; restore Codex runtime coverage; new rework tests --> <!-- rework: cycle 2 — reproduce each cycle-2 finding in a test; shellq reuse in fixtures --> <!-- rework: cycle 3 — tests for every cycle-3 finding under the install-first rule --> <!-- rework: manual — tests for the three fixes --> <!-- rework: manual — tests for the three fixes and the doctor advice --> <!-- rework: review 2: tests for each finding; replay runs the installed executable --> <!-- rework: review 3: tests for each finding; replay pane gets the throwaway XDG_STATE_HOME --> <!-- rework: review 4: a test per rule, incl. a real RLIMIT_FSIZE write failure and a symlinked plugins directory; replay parses the old wrapper for Before recordings --> <!-- rework: review 5: tests for each tightened rule, incl. a restrictive umask --> <!-- rework: review 6: exact-regeneration tests incl. agy through the real reader (json.Number), customized and copied entries --> <!-- R3, R6, R7 -->
- [x] T008 Rewrite `agentHooksCheck` in `app/backend/cmd/rk/doctor.go` over an injected `gig events status` reader plus legacy findings; delete the per-format status functions and their tests; add one table test per row of intake 1e. <!-- rework: review: path in file-level hints; share the gig floor check; one gig --version read --> <!-- rework: cycle 2 — gig rows before legacy problems; format-appropriate repair advice --> <!-- rework: cycle 3 — Kimi advice from reported ownership, with the retry --> <!-- rework: manual — structural config errors get structural advice, marker advice only for marker diagnostics --> <!-- rework: manual — structural config errors get structural advice; marker advice only for marker diagnostics --> <!-- R8 -->

### Phase 3: Closing docs, guard and evidence

- [x] T009 Update `docs/specs/cli-layering.md` (third layer) and `docs/specs/agent-state.md` (moment→token table, gig pointer). <!-- rework: review: link gig lifecycle page; reconcile the single-executable writer rules; flagless no-op --> <!-- rework: cycle 2 — link hexokit.com lifecycle page --> <!-- rework: review 3: retirement checklist names agent_setup_legacy.go --> <!-- R9 -->
- [x] T010 Update `fab/project/constitution.md` Principle III and version 3.1.0. <!-- R9 -->
- [x] T011 Update `docs/site/agent-hooks.md`: moment→state table, link to gig's supported-CLI page; check against `shll standards`. <!-- rework: review: point stale per-CLI claims at gig lifecycle table (site + README) --> <!-- rework: cycle 2 — link hexokit.com lifecycle page --> <!-- rework: review 2: OpenCode plugin runs the argv directly --> <!-- R9 -->
- [x] T012 Add `app/backend/internal/agentnameguard/` (`doc.go`, `guard_test.go`) reading the fixture names, with a per-path allowlist and stale-entry failure. <!-- rework: review: scan build/ and every non-test file; exclusions only per intake 2c --> <!-- R10 -->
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

- [x] A-001 R1: `gigfacts.EventsInstall/Remove/Status` exist, build their argv inside `gigfacts`, and parse exit-1 envelopes as data — The events client and its argv, exit-1, refusal and registration-error tests passed.
- [x] A-002 R2: `events.payload` decodes and a `"cache": 1` document is refused and refetched — The v1 rejection and refetch tests passed. KB already used format 2, so this branch writes format 3 to invalidate both older layouts. Real setup wrote format 3.
- [x] A-003 R3: setup installs through `gig events install --by hexokit --json -- <launcher|stable> agent hook … {moment}` with the placeholders verbatim — The argv tests passed. In a throwaway home, gig v0.5.4 reported all seven CLIs current and runnable after setup.
- [x] A-004 R4: every gig moment maps to its token; unknown tokens no-op; the mapping switch is exhaustive — The moment switch covers all seven gig moments. The mapping, unknown-token and Cobra invocation tests passed.
- [x] A-005 R5: flags beat the cache; absent flags read the cache; no flags and no cache withhold the stamp boot write and skip the session stamp — Flag precedence, cache fallback and the no-cache stamp tests passed. ReadCache also rejected a seed FIFO without blocking.
- [ ] A-006 R6: `agent_registry.go` and every install builder are gone; the legacy removal half lives in `agent_setup_legacy.go` and runs after the restricted gig install, only for files whose every CLI gig accepted — The ordering and shared-file tests passed. A base-version agy file was refused, uninstall deleted customized Claude and Copilot hooks, and setup misclassified both Kimi TOML and a null Claude settings document.
- [x] A-007 R7: preview/consent/no-write dry-run/failed-row/non-TTY behaviour match the intake — The consent and failed-row tests passed. A real dry run and a non-TTY refusal both left the throwaway home empty.
- [x] A-008 R8: the `agent hooks` row is computed from `gig events status` over an injected reader — The injected status checks passed, including actionable paths and distinct advice for structural errors and marker errors.
- [x] A-009 R9: cli-layering, constitution (3.1.0), agent-state and agent-hooks all name gig's ownership — The layering and state specs, constitution 3.1.0 and site guide identify gig’s role. The guide and state spec link to its lifecycle table.
- [x] A-010 R10: the guard fails on an agent CLI name literal outside the allowlist and on a stale allowlist entry — The repository scan and synthetic literal test passed. The guard checks each allowlist entry against the findings.

### Behavioral Correctness

- [x] A-011 R5: old `--agent claude stamp` lines behave as today against the seed cache — The old Claude stamp form read the cached payload facts, stamped the session and wrote the expected boot state.
- [x] A-012 R3: a foreign/declined launcher records the stable path in the argv — The foreign-launcher test passed. The install path selects the stable executable whenever the pointer step returns declined or foreign.
- [x] A-013 R7: a gig `failed` row still lets the remaining setup steps run and exits non-zero — The failed-row continuation test passed, as did the legacy FIFO, directory and size-limit regression tests.
- [x] A-014 R8: a dangling hexokit row fails naming the path; a missing gig is skipped-OK — The dangling-row and missing-gig tests passed. Both the CLI/path diagnostic and the skipped-OK result are covered.

### Removal Verification

- [x] A-015 R6: no installer builder, `agentRegistry`, `agentRuntimes`, `providerRuntime`, `agentRuntimeForName`, `agentBinaryOnPath`, `registeredProvider` or `removeLegacySkill` remains — The listed registry, installer and runtime symbols are absent from production code. Historical wrapper formatting remains in the removal recognizer.

### Scenario Coverage

- [x] A-016 R4: a test exercises every moment→token pair and every token's write path — The mapping tests and state-write tests passed. All 11 targeted browser cases passed across two runs, including the desktop and mobile approval cases with an isolated runtime socket.
- [x] A-017 R8: a table test covers every row of intake 1e — The doctor suite covers every intake 1e outcome, including foreign rows, structural errors and both marker owners.
- [x] A-018 R10: the guard runs green against the tree and fails on a synthetic table row — TestNoAgentCLITables and TestScanFindsExactLiteralsOnly passed. The scanner includes production Go files under build/.

### Edge Cases & Error Handling

- [x] A-019 R1: gig missing from `EventsInstall` returns the install hint; setup refuses install before any write — Missing gig returned the wrapped sentinel and the install hint. Setup checks the version before its first installation step.
- [x] A-020 R5: an idle write with an `--idle-field=fullyIdle` payload gate stays `active` unless the field is true — The idle gate tests covered a missing, false and true fullyIdle field and a flag-supplied field name.
- [ ] A-021 R7: uninstall without gig still removes legacy files and reports that gig is needed — The missing-gig path reported the install hint and removed other supported legacy fixtures. It left the genuine agy run-kit key written by the base version and described it as unrecognized.

### Code Quality

- [x] A-022 Pattern consistency: new code follows the surrounding naming, output-sink and seam patterns — Setup and doctor use the existing output sink and injection seams. The access-error advice test passed, including for an unreadable Kimi file.
- [x] A-023 No unnecessary duplication: the events argv and the run-kit recognizers each live in one place — HookArgv owns the installed command. Setup and doctor share the same legacy ownership recognizers.
- [x] A-024 Closed sets: the moment type and the legacy installer kind are named types with constants; enforced switches are default-less — The moment and installer types use named constants and default-less enforced switches. Lint reported zero issues.

### Security

- [x] A-025 Any hook path embedded in a gig argv is validated by `validateHookPath`; no shell string is built — Both candidate executables pass validateHookPath before setup sends argv to gig. The production install path uses an argument slice.

## Notes

- Check items as you review: `- [x]`

## Deletion Candidates

- `rkHandlerCommand` at app/backend/cmd/rk/agent_setup_legacy.go:703 returns command text that both production callers discard. Only an ownership test uses it.
- `legacyFinding.provider` and `legacyFinding.kind` at app/backend/cmd/rk/agent_setup_legacy.go:156 have no readers in doctor. The error-based advice also makes `legacyProblem.kind` redundant.
- `unmergeNamedHook` at app/backend/cmd/rk/agent_setup_legacy.go:811 serves one unit test. The production removal already deletes the key after checking ownership.
- `cloneJSONMap` at app/backend/cmd/rk/agent_setup.go:1924 can be removed. Each inspection owns the map it just decoded.
- `mustMarshalIndent` at app/backend/cmd/rk/agent_setup.go:1938 now serves only a test assertion and can move to the test file.

## Deferred Findings

- should-fix — `app/backend/cmd/rk/agent_setup_legacy.go:483` — Restore the original permissions on the temporary file before rename. The current post-rename chmod leaves a window in which the published file has narrower permissions. A chmod error reports failure after the edit has already taken effect.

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
- should — `cmd/rk/agent_setup_legacy.go` `writeLegacyFile`: the kept mode is restored by a chmod after the atomic rename rather than on the staged file, so an interruption between the two leaves the file stricter (0600-ish under a restrictive umask) and a chmod error is reported after the content was replaced. Deferred: setting the mode on the staged file needs `internal/fsatomic` to take a mode-applying hook, and hardening that shared mechanism is a separate change; the window only ever narrows permissions.

