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

### Hooks: setup, teardown and consent

#### R6: Setup installs; teardown removes; old entries are never edited by setup
<!-- rework: user decision 2026-12-11 — the automatic one-release hand-over is replaced by an explicit teardown; R6 before this read "install first, then remove old entries where gig accepted every CLI" -->
`xk agent setup` SHALL install only through gig (`gig events install --by hexokit`, the real call restricted with `--cli` to the CLIs its preview showed) and SHALL NOT edit the hook entries an older xk wrote itself; when any remain it SHALL name their files and point at `xk agent teardown && xk agent setup`. A new `xk agent teardown` SHALL remove every hook hexokit installed: gig's (`gig events rm --by hexokit`) and the old entries, found by what the old installers wrote — a handler command calling `agent hook --agent` or `agent-hook --agent` or writing `@rk_agent_state` inline and not carrying gig's `gig-events:` mark, Copilot's `hooks/run-kit.json`, OpenCode's `plugins/run-kit.js` (first line `// managed-by: rk agent-setup —`), Kimi's `# >>> rk agent hooks >>>` block and agy's `"run-kit"` key. Only those entries are removed and the rest of each file is kept; a file the cleanup cannot edit safely (not valid JSON, a repeated JSON member, an ambiguous Kimi marker sequence, Kimi TOML multiline strings or an old command outside the block, an OpenCode plugin calling the old invocation without the header, a whole file that is a symlink or not a regular file) is named and left byte-identical. The two halves are independent: old entries are removed on consent even when gig is missing or its preview fails, and a gig failure never undoes them. `xk agent setup --uninstall` removes hooks the same way. The legacy half lives in `cmd/rk/agent_setup_legacy.go` and is deleted one release on.

- **GIVEN** a settings file holding an old run-kit entry and other content
- **WHEN** `xk agent setup` runs
- **THEN** gig installs, the old entry and the file are untouched, and the output names the file and `xk agent teardown && xk agent setup`
- **GIVEN** the same file
- **WHEN** `xk agent teardown --yes` runs
- **THEN** the old entry is removed, the rest of the file is kept, and `gig events rm --by hexokit` runs
- **GIVEN** a legacy file that cannot be edited safely
- **WHEN** teardown runs
- **THEN** the file is byte-identical afterwards and its path and repair advice are reported

#### R7: Consent, dry-run and output
The setup install step and teardown SHALL keep setup's consent model: gig's dry run (and, for teardown, the old entries found) as the preview, one prompt, `--yes` or an interactive yes to write, `--dry-run` writes nothing, a non-TTY run without `--yes` refuses and keeps the diagnostics already obtained. Nothing is written before consent — the gig-facts seed cache included; on the consented install path the seed is refreshed by reading gig afresh (`gigfacts.Reload`), never reused because gig's identity is unchanged, so a hand-edited CLI definition reaches hook lines an older xk wrote. A CLI gig reports `failed` SHALL be reported on stderr, the remaining steps SHALL still run, and the command SHALL exit non-zero with every reason joined. Teardown decides whether gig's registration remains from the record path gig reports (Lstat; an inspection error other than not-exist is returned), and keeps gig's real rm away (with `--cli`) from any CLI whose gig config is a file the old-entry scan protected. On the already-current install path a consented rerun refreshes a seed whose facts differ from gig's, not only an unusable one. The events timeout SHALL be a named 30 s constant.

- **GIVEN** `--dry-run`
- **WHEN** setup or teardown runs
- **THEN** gig receives `--dry-run`, no file is written, and the summary is on the data channel
- **GIVEN** a CLI definition edited by hand, gig's executable unchanged
- **WHEN** `xk agent setup --yes` installs
- **THEN** the seed cache holds gig's current facts

#### R11: The installed line carries a hook-format version
The installed argv SHALL carry `--hook-format=<N>` (`gigfacts.HookFormat`), a constant that changes only when the installed line itself changes — never the xk release — so re-running setup after an ordinary upgrade finds every entry unchanged and writes nothing. `xk agent hook` SHALL declare the flag (an undeclared flag would fall through as an argument and turn the fire into a no-op) and read nothing from it.

- **GIVEN** an installed line with `--hook-format=1`
- **WHEN** the hook fires
- **THEN** it writes the state exactly as without the flag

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

#### Old hooks are removed by an explicit teardown, not by setup
**Decision**: `xk agent setup` only installs through gig. `xk agent teardown` removes every hook hexokit installed — gig's through `gig events rm`, and the entries an older xk wrote, found by pattern (the `agent hook`/`agent-hook --agent` invocation or inline `@rk_agent_state` write, minus gig's mark; the run-kit file names, Kimi markers and agy key) — after a preview and consent. The move is one command, once: `xk agent teardown && xk agent setup`.
**Why**: Hook placement needs intimate knowledge of every agent CLI, which is gig's. An automatic hand-over inside setup had to prove ownership of entries in other tools' configs with no person in the loop, and each review round found another edge case (aliases, races, customized or copied entries, value types). An explicit, previewed command can use a simple greppable rule: the person sees exactly what goes and confirms it.
**Rejected**: The automatic hand-over in setup — first removal-before-install with snapshot/restore, then install-first with per-file approval, then shape checks, then exact regeneration — each correct only as far as its edge cases were anticipated.
*Introduced by*: 261207-nwno-hooks-through-gig-events

#### The hook line carries a format version, not the release version
**Decision**: The installed argv carries `--hook-format=<N>`, bumped only when the line changes.
**Why**: gig compares installed entries exactly, so a release version in the line would rewrite every entry on each upgrade — Codex would ask to re-trust its hooks and harnesses would need restarts — although nothing about the hook changed. A format constant gives the same grep handle and keeps an upgrade a no-op; gig's `gig-events:hexokit` mark identifies the owner.
**Rejected**: `--version=<xk release>` (churn on every release); teaching gig to ignore a version token (a caller-specific rule, which gig's Constitution IV forbids).
*Introduced by*: 261207-nwno-hooks-through-gig-events

#### Review ended with crafted-input risk accepted for teardown
**Decision**: After the teardown redesign, review rounds found 11, 7, 3, 1 and 2 findings, each fixed and confirmed on re-check. The user ended the review loop on 2026-12-11 and accepted the remaining risk that further crafted files (hooks built to resemble the old installers' output, unusual encodings) could be misjudged by `xk agent teardown`.
**Why**: The later findings were constructed inputs against an explicit command that previews every removal and waits for consent, in code deleted one release on; old entries are recognized only by exactly what the old installers wrote, and anything unclear is left for the person.
**Rejected**: Continuing narrow re-reviews until one passed clean.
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

- [x] T015 Add `xk agent teardown` (`cmd/rk/agent_teardown.go`) and the shared `agentTeardownStep`; make setup's hooks step install-only with the old-entry note; rewrite `agent_setup_legacy.go` as pattern-based removal with the safe writer; move the old generators into `agent_setup_legacy_fixtures_test.go`. <!-- rework: teardown review: gig rm restricted by --cli away from files the scan protects; inline pattern limited to the set-option write; Kimi/OpenCode detection widened; duplicate members judged before any decision; UTF-8 and single-link checks before a rewrite; old hooks and inspection failures in the preview; advice on every returned problem --> <!-- R6, R7 -->
- [x] T016 Add `--hook-format` (`gigfacts.HookFormat`) to the installed argv and declare it on `xk agent hook`. <!-- R11 -->
- [x] T017 Add `gigfacts.Reload` and refresh the seed through it on the consented install path. <!-- rework: teardown review: the current-hooks rerun refreshes a seed whose facts differ from gig's (not only an unusable one) --> <!-- R7 -->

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
- [x] A-006 R6: `agent_registry.go` and every install builder are gone; setup never edits old entries and names them with the teardown hint; `xk agent teardown` removes gig's and the old entries (pattern, rest of each file kept) and leaves unsafe files byte-identical — The original grep reproduction survived and a released inline wrapper was removed. Teardown still deleted a guarded grep handler whose search argument contained the installer’s setter. It also changed a Kimi file whose outside-block command decoded to the released wrapper when quote characters used TOML Unicode escapes. — Verified by the re-reviews of the teardown design (seven-CLI install, teardown and uninstall in isolated homes); residual crafted-input risk accepted by the user (Design Decision "Review ended with crafted-input risk accepted for teardown").
- [x] A-007 R7: preview/consent/no-write dry-run/failed-row/non-TTY behaviour match the intake — In isolated CLI runs, teardown preserved the sole Kimi config and registration when it became unsafe at the prompt. A Kimi config marked as kept stayed byte-identical after repair at the prompt while Claude’s approved gig hooks were removed. Uninstall kept the launcher runnable in the corresponding legacy-only Claude case.
- [x] A-008 R8: the `agent hooks` row is computed from `gig events status` over an injected reader — The injected status checks passed, including actionable paths and distinct advice for structural errors and marker errors.
- [x] A-009 R9: cli-layering, constitution (3.1.0), agent-state and agent-hooks all name gig's ownership — The layering and state specs, constitution 3.1.0 and site guide identify gig’s role. The guide and state spec link to its lifecycle table.
- [x] A-010 R10: the guard fails on an agent CLI name literal outside the allowlist and on a stale allowlist entry — The repository scan and synthetic literal test passed. The guard checks each allowlist entry against the findings.

- [x] A-026 R11: the installed argv carries `--hook-format=` + `gigfacts.HookFormat`, and a fire with the flag writes the same state as without it — HookArgv includes the HookFormat constant. TestAgentHookAcceptsTheHookFormatFlag observed an active write through Cobra. The browser replay exercised the installed argv.
- [x] A-027 R7: the consented install refreshes the seed through `gigfacts.Reload`, so facts changed without a gig identity change reach the seed — With current Claude hooks using chat_id and a matching-identity seed holding session_id, setup --yes returned exit 1 with the gig facts-read failure. After the read recovered, the same command exited 0 and the seed held chat_id.

### Behavioral Correctness

- [x] A-011 R5: old `--agent claude stamp` lines behave as today against the seed cache — The old Claude stamp form read the cached payload facts, stamped the session and wrote the expected boot state.
- [x] A-012 R3: a foreign/declined launcher records the stable path in the argv — The foreign-launcher test passed. The install path selects the stable executable whenever the pointer step returns declined or foreign.
- [x] A-013 R7: a gig `failed` row still lets the remaining setup steps run and exits non-zero — The failed-row continuation test passed, as did the legacy FIFO, directory and size-limit regression tests.
- [x] A-014 R8: a dangling hexokit row fails naming the path; a missing gig is skipped-OK — The dangling-row and missing-gig tests passed. Both the CLI/path diagnostic and the skipped-OK result are covered.

### Removal Verification

- [x] A-015 R6: no installer builder, `agentRegistry`, `agentRuntimes`, `providerRuntime`, `agentRuntimeForName`, `agentBinaryOnPath`, `registeredProvider` or `removeLegacySkill` remains — The removed production symbols are absent. Historical wrapper generators now live in test fixtures.

### Scenario Coverage

- [x] A-016 R4: a test exercises every moment→token pair and every token's write path — The mapping and write-path tests passed. All nine browser cases passed, including desktop and mobile approval with a private runtime socket.
- [x] A-017 R8: a table test covers every row of intake 1e — The doctor suite covers every intake 1e outcome, including foreign rows, structural errors and both marker owners.
- [x] A-018 R10: the guard runs green against the tree and fails on a synthetic table row — TestNoAgentCLITables and TestScanFindsExactLiteralsOnly passed. The scanner includes production Go files under build/.

### Edge Cases & Error Handling

- [x] A-019 R1: gig missing from `EventsInstall` returns the install hint; setup refuses install before any write — Missing gig returned the wrapped sentinel and the install hint. Setup checks the version before its first installation step.
- [x] A-020 R5: an idle write with an `--idle-field=fullyIdle` payload gate stays `active` unless the field is true — The idle gate tests covered a missing, false and true fullyIdle field and a flag-supplied field name.
- [x] A-021 R7: uninstall without gig still removes legacy files and reports that gig is needed — With gig absent from PATH, uninstall removed all seven sets of base-generated hooks, including the agy run-kit key. It exited 1 and printed the gig installation hint.

### Code Quality

- [x] A-022 Pattern consistency: new code follows the surrounding naming, output-sink and seam patterns — With real gig in an isolated home, setup --quiet --dry-run printed the legacy path and teardown command on stdout. It described malformed configurations separately as inspection failures.
- [x] A-023 No unnecessary duplication: the events argv and the run-kit recognizers each live in one place — HookArgv owns the installed command. Setup and doctor share the same legacy ownership recognizers.
- [x] A-024 Closed sets: the moment type and the legacy installer kind are named types with constants; enforced switches are default-less — The moment and installer types use named constants and default-less enforced switches. Lint reported zero issues.

### Security

- [x] A-025 Any hook path embedded in a gig argv is validated by `validateHookPath`; no shell string is built — Both candidate executables pass validateHookPath before setup sends argv to gig. The production install path uses an argument slice.

## Notes

- Check items as you review: `- [x]`

## Deletion Candidates

- `app/backend/cmd/rk/agent_setup_legacy.go:227` — Doctor consumes the path, count, problem and advice. The unused provider and kind fields also leave `legacyProblem.kind` with no reader that acts on its value.
- `app/backend/cmd/rk/agent_setup.go:489` and `app/backend/cmd/rk/agent_setup.go:1822` — Only tests call `readSettings` and `mustMarshalIndent`. They can live with their callers.

## Deferred Findings

- should-fix — `app/backend/cmd/rk/agent_setup_legacy.go:686` — Apply the original permissions to the staged file before rename. Interruption can leave narrower permissions, and a chmod error is reported after the contents have changed. Deferred by decision.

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

