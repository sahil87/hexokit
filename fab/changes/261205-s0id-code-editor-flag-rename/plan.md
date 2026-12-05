# Plan: Rename `rk code --host` to `--editor` (and `rk code hosts` to `rk code editors`)

**Change**: 261205-s0id-code-editor-flag-rename
**Intake**: `intake.md`

## Requirements

One rule covers the whole change (intake § What Changes): **what a user or a model types and reads says "editor"; what is stored or parsed keeps "host".**

### CLI: `rk code` flag and verb

#### R1: `--editor` replaces `--host` on `rk code exec` and `rk code commands`
`rk code exec` and `rk code commands` MUST register a string flag `--editor <id>` in place of `--host`. The value MUST feed `codebridge.Selector.HostID` unchanged. `--editor` MUST be mutually exclusive with `--folder` and with `--tab` on both verbs; the `--tab`/`--folder` exclusion stays. No `--host` flag, alias, or special hint SHALL remain on either verb.

- **GIVEN** two live editors `aa01` and `bb02`
- **WHEN** `rk code exec x --editor bb02` runs
- **THEN** the request goes to `bb02` and the exit code is 0
- **AND** `rk code commands --editor bb02` resolves the same editor

- **GIVEN** any state
- **WHEN** `rk code exec x --host h1` or `rk code commands --host h1` runs
- **THEN** the command fails as a usage error (exit 2) with Cobra's `unknown flag: --host`

- **GIVEN** any state
- **WHEN** `rk code exec x --editor aa01 --folder /p` or `rk code exec x --tab --editor aa01` runs
- **THEN** the command fails as a usage error (exit 2)

#### R2: `rk code editors` is the listing verb
The listing verb MUST be `rk code editors [--json]`. Its stdout, `--json` envelope, pruning side effect and exit codes MUST be identical to the former `rk code hosts`.

- **GIVEN** one live editor
- **WHEN** `rk code editors` runs
- **THEN** stdout carries the `ID FOLDER TAB SERVER PID AGE EXT` header and one row, exit 0
- **AND** `rk code editors --json` prints the host records as a JSON array inside the `{"ok":true,"result":…}` envelope

- **GIVEN** zero live editors
- **WHEN** `rk code editors` runs
- **THEN** stdout is empty (`[]` in the envelope under `--json`) and the exit code is 0

#### R3: `rk code hosts` stays as a hidden deprecation alias
`rk code hosts` MUST remain as a separate hidden Cobra command (not an `Aliases` entry) with `Deprecated: "use `rk code editors` instead"`, sharing the listing `RunE` core and binding its own `--json` variable, following the two-instance constructor pattern of `newInitConfCmd` in `app/backend/cmd/rk/initconf.go`. It MUST be registered under `codeCmd` before the `usageArgs` wrap loop so a stray argument is exit 2. It MUST NOT appear in `-h` or in `help-dump`.

- **GIVEN** one live editor
- **WHEN** `rk code hosts` runs
- **THEN** stdout is identical to `rk code editors`, the exit code is 0, and stderr carries ``Command "hosts" is deprecated, use `rk code editors` instead``
- **AND** `rk code hosts --json` writes one clean envelope on stdout

- **GIVEN** any state
- **WHEN** `rk code editors` runs
- **THEN** no deprecation text is printed

- **GIVEN** the Cobra tree
- **WHEN** `rk help-dump` walks the `code` subtree
- **THEN** it lists exactly `exec`, `editors`, `commands`

#### R4: Stored and parsed names keep "host"; behaviour is unchanged
JSON field names (`hostId` in `--all --json` rows, every field of the records under `editors --json`), the `<hostId>\t<result JSON>` rows, the `cb/hosts/` registry and sockets, every `internal/codebridge` identifier, and everything under `app/code-bridge/` and `app/frontend/` MUST stay as they are. Resolution order, liveness and pruning, exit codes, stdout layouts, timeouts and the mutual-exclusion rules MUST NOT change. The `pruned dead code-bridge host record %s (%s)` notice and the legacy-home text about records under `cb/` MUST keep "host".

- **GIVEN** two live editors
- **WHEN** `rk code exec x --all --json` runs
- **THEN** each array entry still has the keys `hostId`, `folder`, `response`

- **GIVEN** a dead record in `cb/hosts/`
- **WHEN** any `rk code` verb enumerates
- **THEN** stderr still reads `pruned dead code-bridge host record <id> (<folder>)`

#### R5: Help text, messages and the doctor row say "editor"
`rk code` help (`Short`, `Long`, flag usage) and runtime messages MUST say "editor" for what the caller targets, per intake § 5:

| Where | After |
|---|---|
| ambiguous resolution | `error: multiple live editors — pass --editor to pick one:` |
| unknown id | `error: no editor with id %s` |
| none (resolve and `--all`) | ``error: no live editor — open the code lens on %s (or check `rk doctor`)`` |
| single-editor fallback note | `using editor %s (%s)` |
| `--all --json` verdict message | `at least one editor failed` |
| `--json` envelope `error.message` on a resolution failure (ambiguous, unknown id, none; also the empty `--all` path) | the same editor wording as the stderr line for that case, never `no code-bridge host` or `multiple code-bridge hosts` |
| `rk doctor` code-bridge row | `installed v%s; %d live editor(s)` and `live editor count unavailable — enumeration failed` |

The `rk code` `Long` MUST define the term once: an editor is one open code-server window with the extension active; the bridge's own records call it a host (`hostId` in JSON output). Flag usage strings MUST contain no backticks. The candidate lists printed under the ambiguous and unknown-id errors keep their layout.

- **GIVEN** two live editors and no selector that matches one
- **WHEN** `rk code exec x` runs
- **THEN** stderr starts `error: multiple live editors — pass --editor to pick one:` followed by the `<id>  <folder>  <tab>` rows, exit 1

- **GIVEN** no live editor
- **WHEN** `rk code exec x --folder /nope` runs
- **THEN** stderr reads ``error: no live editor — open the code lens on /nope (or check `rk doctor`)``, exit 1

- **GIVEN** no live editor
- **WHEN** `rk code exec x --editor unknown --json` runs, directly or through the MCP `code_exec` tool
- **THEN** the exit code is 1 and the envelope's `error.message` says "editor" and does not contain `code-bridge host`
- **AND** the envelope shape, the exit code and `errors.Is(err, codebridge.ErrNoHost)` for callers are unchanged

- **GIVEN** an installed bridge with two live editors
- **WHEN** `rk doctor` renders the `code bridge` row
- **THEN** it reads `installed v<v>; 2 live editor(s)`

#### R6: `cmd/rk` identifiers named after the renamed flag or verb follow the rename
In `app/backend/cmd/rk/` only: `codeExecHostFlag` → `codeExecEditorFlag`, `codeCmdsHostFlag` → `codeCmdsEditorFlag`, `codeHostsCmd` → `codeEditorsCmd`, `codeHostsJSONFlag` → `codeEditorsJSONFlag` (or its per-instance equivalent), `runCodeHosts` → `runCodeEditors`, and the tests `TestCodeHosts*`, `TestCodeCommandsByHostFlag`, `TestCodeExecTabHostConflictExitsTwo` MUST be renamed. Helpers that name a bridge host rather than the flag (`resolveCodeHost`, `codeLiveHosts`, `codeCallHost`, `fakeCodeHost`, `codeBridgeLiveHostCount`) MUST stay. Comments that name the retired flag or verb MUST be updated so they stay true (`code.go`, `doctor.go` line 959, `internal/codebridge/resolve.go`, `resolve_test.go` messages, `internal/homemigrate/legacyhomes.go` line 44).

- **GIVEN** the tree after apply
- **WHEN** `grep -rn 'codeExecHostFlag\|codeCmdsHostFlag\|codeHostsCmd\|codeHostsJSONFlag\|runCodeHosts' app/backend` runs
- **THEN** it finds nothing

### MCP: `code_exec` tool

#### R7: `code_exec` input `host` becomes `editor`, with no alias
The `code_exec` policy row MUST map input `editor` to flag `--editor` at the same position in `Args`. No `host` input SHALL remain; the strict schema rejects it.

- **GIVEN** the `code_exec` row
- **WHEN** `ValidateArgs` receives `{"command":"x","editor":"aa01"}`
- **THEN** it passes and `BuildArgv` yields `code exec x --editor aa01 --json`

- **GIVEN** the `code_exec` row
- **WHEN** `ValidateArgs` receives `{"command":"x","host":"aa01"}`
- **THEN** it fails with `unknown argument "host"`

### Docs: skill pages and specs

#### R8: Skill pages say `--editor` and `rk code editors`
`docs/site/skill/code.md` and `docs/site/skill.md` MUST replace every literal `--host` and `rk code hosts` with `--editor` and `rk code editors`, say "editor" for what the caller targets, and define the term once ("An editor is one open code-server window with the bridge extension active (the bridge's records call it a host)"). `<hostId>` and `{hostId, folder, response}` stay. The embedded copies under `app/backend/cmd/rk/skill/` MUST be regenerated with `./scripts/sync-skill.sh`, never edited by hand, and each page MUST stay within 150 lines.

- **GIVEN** the tree after apply
- **WHEN** `TestSkillTopicsMatchCanonical` and `TestSkillTopicsWithinLineBudget` run
- **THEN** both pass

- **GIVEN** the tree after apply
- **WHEN** `grep -rn -- '--host\|code hosts' docs/site/skill.md docs/site/skill/code.md` runs
- **THEN** it finds nothing

#### R9: Specs record the rename
`docs/specs/code-bridge.md` (§ CLI surface, § Host resolution, the listing verb, the P2 row, line 248, plus the one-line definition of "editor"), `docs/specs/mcp.md` (`code editors` in the `--json` verb list and the tier-two list, plus one sentence that the `code_exec` input `editor` was `host`, not aliased, rejected by the strict schema), `docs/specs/cli-layering.md` (the rename recorded where the other moves are: `rk code editors` ← `rk code hosts` with a deprecation alias; `--editor` ← `--host` with no alias because the root flag takes the name) and `docs/specs/ui-state.md` line 364 MUST be updated. Architecture text about the extension host, host records and `cb/hosts/<hostId>.json` stays. `README.md` is not touched.

- **GIVEN** the tree after apply
- **WHEN** a reader follows `docs/specs/code-bridge.md` § Host resolution
- **THEN** step 1 names `--editor` and the listing verb is `rk code editors`

### Non-Goals

- G4 (the persistent root flag `--host <name|url>`) and G3 (`rk mcp tools`, `rk mcp call`) — separate changes; this one only frees the name.
- Renaming JSON fields, registry paths, sockets, `internal/codebridge` identifiers, or anything in `app/code-bridge/`, `app/frontend/`, `app/desktop/`.
- `rk <group> <unknown word>` printing group help with exit 0, and the `code_exec` row's description of its `command` input — noticed in the intake and left alone.
- An announcement or what's-new post.

### Design Decisions

#### Editor is the typed word, host is the stored word
**Decision**: The CLI surface, help, messages and docs call one open code-server window an "editor"; JSON fields, the `cb/hosts/` registry, `internal/codebridge` identifiers and the extension keep "host". The two words are defined as the same thing once each in `rk code --help`, `docs/site/skill/code.md` and `docs/specs/code-bridge.md`.
**Why**: "Host" means a machine everywhere else in HexoKit, and the Conductor groundwork (G4) gives `--host` that meaning on every verb with an MCP policy row. Machine formats are stable (toolkit principle №2), and the listing prints the same struct the extension writes to disk.
**Rejected**: A token-only rename that leaves "code-bridge host" in messages — once G4 lands, "no code-bridge host" printed for a command run with `--host build-1` reads as a machine error. Renaming the JSON fields — needs a second output type or a wire-format change to the installed extension.
*Introduced by*: 261205-s0id-code-editor-flag-rename

#### No alias for `--host`, hidden deprecation alias for `rk code hosts`
**Decision**: `--host` on `rk code exec` / `rk code commands` and the `host` input of `code_exec` are removed outright. `rk code hosts` stays as a hidden, deprecated second command instance.
**Why**: pflag keeps a local flag over an inherited one of the same name, so an alias would shadow G4's root flag on exactly these verbs. Nothing needs the verb name `hosts` back, `docs/specs/cli-layering.md` requires every command rename to ship with its alias, and without one `rk code hosts` would print group help on stdout with exit 0 and pass the documented liveness gate.
**Rejected**: A deprecated `--host` spelling (the `rk riff --preset` practice) — it would hide the root flag. A Cobra `Aliases` entry for `hosts` — visible in help and in `help-dump`.
*Introduced by*: 261205-s0id-code-editor-flag-rename

## Tasks

### Phase 2: Core Implementation

- [x] T001 In `app/backend/cmd/rk/code.go`: rename the flag variables (`codeExecHostFlag` → `codeExecEditorFlag`, `codeCmdsHostFlag` → `codeCmdsEditorFlag`), register `--editor` in place of `--host` on `codeExecCmd` and `codeCommandsCmd`, and update the three `MarkFlagsMutuallyExclusive` calls per verb (`editor`/`folder`, `tab`/`editor`, `tab`/`folder`). No `--host` alias. <!-- R1 -->
- [x] T002 In `app/backend/cmd/rk/code.go`: replace `codeHostsCmd` with a two-instance constructor in the shape of `newInitConfCmd` (`app/backend/cmd/rk/initconf.go`) — `codeEditorsCmd` (`Use: "editors [--json]"`) and a hidden alias (`Use: "hosts [--json]"`, `Hidden: true`, ``Deprecated: "use `rk code editors` instead"``) sharing the `runCodeEditors` core with a per-instance `--json` variable; register both under `codeCmd` before the `usageArgs` wrap loop. <!-- R2 -->
- [x] T003 In `app/backend/cmd/rk/code.go`: rewrite `Short`/`Long`/flag usage for `code`, `exec`, `editors`, `commands` and the runtime messages (lines 323, 358, 366, 373, 512, 550) per intake § 5; add the one defining sentence to the `rk code` `Long`; keep the prune notice (line 258) and `{hostId, folder, response}`; update the comments at lines 33, 283, 286 and any other comment that names the retired flag or verb; no backticks in flag usage strings. <!-- R5 -->
- [x] T004 [P] In `app/backend/cmd/rk/doctor.go`: `installed v%s; %d live editor(s)` (line 1004), `live editor count unavailable — enumeration failed` (line 1002), and the comment at line 959 names `rk code editors`. Keep the legacy-home row at line 829. <!-- R5 -->
- [x] T005 [P] In `app/backend/internal/mcp/policy.go`: the `code_exec` row's arg becomes `{Name: "editor", Flag: "--editor", Type: ArgString}` at the same position. <!-- R7 -->
- [x] T006 [P] Update comments and test messages that name the retired flag or verb: `app/backend/internal/codebridge/resolve.go` (lines 35, 122), `app/backend/internal/codebridge/resolve_test.go` (lines 27, 32, 37), `app/backend/internal/homemigrate/legacyhomes.go` (line 44: `rk code hosts` → `rk code editors`). No identifier in `internal/codebridge` is renamed. <!-- R6 -->

### Phase 3: Integration & Edge Cases

- [x] T007 Update `app/backend/cmd/rk/code_test.go` for the rename: every `"--host"` argument and the messages beside it, every `runCodeCmd(t, "hosts", …)` call, the pinned messages (`no live editor — open the code lens on /nope`, `using editor`), `resetCodeFlagState` for the renamed variables and so it also resets the alias command, and the test names `TestCodeHosts*`, `TestCodeCommandsByHostFlag`, `TestCodeExecTabHostConflictExitsTwo`. Keep `fakeCodeHost`. <!-- R6 -->
- [x] T008 Add tests in `app/backend/cmd/rk/code_test.go`: the retired flag is a usage error (`rk code exec x --host h1` and `rk code commands --host h1` exit 2); `TestCodeExecAmbiguousHostsListThem` also asserts `pass --editor to pick one`. <!-- R1 -->
- [x] T009 Add the alias-contract test in `app/backend/cmd/rk/code_test.go`, in the shape of `TestInitConfAliasRunsWithDeprecationPointer` (`app/backend/cmd/rk/initconf_test.go`): `rk code hosts` prints the same stdout as `rk code editors`, exits 0, and prints ``Command "hosts" is deprecated, use `rk code editors` instead``; `rk code editors` prints no deprecation text; `rk code hosts --json` writes one clean envelope on stdout; a stray argument on the alias is exit 2. <!-- R3 -->
- [x] T010 [P] Update `app/backend/cmd/rk/help_dump_test.go` (the `code` subtree is exactly `exec`, `editors`, `commands`, count 3) and `app/backend/cmd/rk/doctor_test.go` (lines 1546, 1557, 1566: `live editor(s)` and the unavailable text). <!-- R2 -->
- [x] T011 [P] Add `TestCodeExecEditorArgRenamed` in `app/backend/internal/mcp/exec_test.go`, in the shape of `TestRiffPresetArgRenamed`: `{"command":"x","editor":"aa01"}` validates and builds `code exec x --editor aa01 --json`; `{"command":"x","host":"aa01"}` fails with `unknown argument "host"`. <!-- R7 -->

- [x] T017 In `app/backend/cmd/rk/code.go`: make every resolution-failure path (`codeResolveError` for the ambiguous, unknown-id and none cases, and the empty `--all` path in `runCodeExecAll`) return an error whose message uses the editor wording of its stderr line, so the `--json` envelope and the MCP `code_exec` response no longer read `no code-bridge host` / `multiple code-bridge hosts`. Keep the `internal/codebridge` sentinels, their text and their identifiers as they are, keep `errors.Is` against them working for any caller that relies on it, and keep the exit code and envelope shape. Add tests in `app/backend/cmd/rk/code_test.go` that pin the envelope `error.message` for each case. <!-- R5 --> <!-- rework: review cycle 1 — the JSON error message still said code-bridge host -->

### Phase 4: Polish

- [x] T012 Edit `docs/site/skill/code.md` (gate at line 11, the `rk code editors` section with its defining sentence, the resolution list, the exit-code line, the quoted `using editor <id> (<folder>)` note, the doctor-row line) and `docs/site/skill.md` line 63, then run `./scripts/sync-skill.sh` to regenerate `app/backend/cmd/rk/skill/code.md` and `app/backend/cmd/rk/skill/skill.md`. Keep `<hostId>` and `{hostId, folder, response}`. Check the changed pages against `shll standards skill` (static, byte-identical to the canonical file, at most 150 lines). <!-- R8 -->
- [x] T013 [P] Edit `docs/specs/code-bridge.md`: § CLI surface, § Host resolution (step 1 `--editor`; step 3 "With no `--editor`/`--tab`/`--folder`"), the listing verb, the P2 row, line 248; add the one-line definition of "editor". Architecture text and the diagram stay. <!-- R9 -->
- [x] T014 [P] Edit `docs/specs/mcp.md` (`code editors` at lines 116 and 339; one sentence beside the riff sentence that the `code_exec` input `editor` was `host`, not aliased, rejected by the strict schema), `docs/specs/cli-layering.md` (record `rk code editors` ← `rk code hosts` with its deprecation alias and `--editor` ← `--host` with no alias, where the other moves are recorded), `docs/specs/ui-state.md` line 364 (`# editor = the one registered with tab @N`). <!-- R9 -->
- [x] T015 Add `"code"` to the topic list of `TestSkillTopicCommandsResolve` in `app/backend/cmd/rk/skill_test.go` only if the page's existing fenced examples pass without changes to the test's parser; otherwise leave the test as is and record why in the result summary. <!-- R8 -->
- [x] T018 Fix the comment in `app/backend/internal/codebridge/resolve.go` (line 128) that quotes the fallback notice as "using host …"; the CLI prints "using editor …". <!-- R6 --> <!-- rework: review cycle 1 -->
- [x] T019 In `docs/site/skill/code.md`, keep the page to the rename: restore the facts the rewording dropped (the own-tab step is skipped silently outside tmux; the prefix match is path-component aware; tab-less editors are user-opened windows and the `?folder=` degrade path; HexoKit is optional, so the gate comes first), and state that an exact folder match must be unique — several editors on the same folder are ambiguous and are picked with `--editor <id>`. Then rerun `./scripts/sync-skill.sh`; the page stays at 150 lines or fewer. <!-- R8 --> <!-- rework: review cycle 1 -->
- [x] T016 Run the gates and fix what they find: `just lint`, then the touched packages' tests from `app/backend` (`go test ./cmd/rk/ ./internal/mcp/ ./internal/codebridge/ ./internal/homemigrate/`). Sweep for leftovers: `grep -rn -- '--host' app/backend/cmd/rk/code*.go docs/site docs/specs/code-bridge.md` and `grep -rn 'code hosts' app/backend docs/site docs/specs` must show only the hidden alias, its test, and the `cli-layering.md` / `mcp.md` rename records. Do not edit Go source while a test run is in flight (`TestSkillRestoreProcedureE2E` rebuilds the binary mid-run). <!-- R4 --> <!-- rework: review cycle 1 — rerun after T017–T019 -->

## Execution Order

- T001 → T002 → T003 touch the same file and run in that order; T007–T009 depend on them.
- T012's sync step must run after both canonical skill files are edited and before T015/T016.
- T017, T018 and T019 were added in review cycle 1 and run before T016.
- T016 runs last.

## Acceptance

### Functional Completeness

- [x] A-001 R1: `rk code exec` and `rk code commands` register `--editor`, its value reaches `codebridge.Selector.HostID`, and the `editor`/`folder`, `tab`/`editor`, `tab`/`folder` exclusions are declared on both verbs
- [x] A-002 R2: `rk code editors [--json]` exists and prints the same rows and envelope the former `hosts` verb printed <!-- Verified against the merge-base binary with two live editors and one dead record. Both listing formats matched byte for byte and all three commands pruned the dead record. -->
- [x] A-003 R3: `rk code hosts` is a separate hidden, deprecated command instance sharing the listing core, registered before the `usageArgs` wrap loop
- [x] A-004 R5: every string in the R5 table reads as specified in `code.go` and `doctor.go`, and the `rk code` `Long` defines "editor" once <!-- The built CLI returned the R5 diagnostic in stderr and JSON for ambiguous selection, an unknown ID, an empty registry and empty fan-out. Candidate rows retained their original columns. -->
- [x] A-005 R6: the listed `cmd/rk` identifiers and tests are renamed, the listed bridge-host helpers are not, and no comment names the retired flag or verb as current
- [x] A-006 R7: the `code_exec` row maps `editor` → `--editor` at the same position, with no `host` input
- [x] A-007 R8: both canonical skill pages use `--editor` / `rk code editors`, define the term once, and the embedded copies match byte for byte <!-- The rebuilt CLI served the canonical 93-line code topic byte for byte. It documents explicit ID selection for tabless editors, unique exact folder matches, component-aware prefixes, the own-tab fallback and the optional HexoKit gate. The core was verified on the initial pass. -->
- [x] A-008 R9: `code-bridge.md`, `mcp.md`, `cli-layering.md` and `ui-state.md` record the rename as specified; `README.md` is untouched <!-- The five memory topics listed in the intake still describe the previous interface and are due for hydration. -->

- [x] A-028 R5: on every resolution-failure path the `--json` envelope `error.message` (and so the MCP `code_exec` error) uses editor wording, a test pins it for each case, and the exit code, envelope shape and `internal/codebridge` sentinels are unchanged <!-- TestCodeExecResolutionErrorEnvelope passed all four cases, including exit 1 and errors.Is for the original sentinels. A stdio MCP code_exec call with editor=unknown returned the operational message “no editor with id unknown”. -->

### Behavioral Correctness

- [x] A-009 R1: `--host` on either code verb is a usage error (exit 2) with no special hint, covered by a test
- [x] A-010 R5: the ambiguous-resolution error prints `pass --editor to pick one` and a test asserts it
- [x] A-011 R4: no JSON key, stdout layout, exit code, registry path or `internal/codebridge` identifier changed; `app/code-bridge/` and `app/frontend/` have no diff

### Removal Verification

- [x] A-012 R1: no `"host"` flag registration remains under `app/backend/cmd/rk`, and no `codeExecHostFlag` / `codeCmdsHostFlag` / `codeHostsCmd` / `runCodeHosts` identifier remains
- [x] A-013 R7: no `{Name: "host", Flag: "--host"}` arg remains in `app/backend/internal/mcp/policy.go`

### Scenario Coverage

- [x] A-014 R3: a test proves the alias prints the same stdout as `editors`, exits 0, prints the deprecation pointer, and that `editors` prints none; `hosts --json` yields one clean envelope <!-- Also compared the built CLI with zero, one and two live editors. Both spellings produced identical stdout, and only the alias emitted the deprecation on stderr. -->
- [x] A-015 R2: `help_dump_test.go` pins the `code` subtree at exactly `exec`, `editors`, `commands`
- [x] A-016 R7: `TestCodeExecEditorArgRenamed` covers both the accepted `editor` input and the rejected `host` input
- [x] A-017 R5: `doctor_test.go` pins `live editor(s)` and the unavailable text
- [x] A-018 R8: `TestSkillTopicsMatchCanonical` and `TestSkillTopicsWithinLineBudget` pass

### Edge Cases & Error Handling

- [x] A-019 R1: an `--editor` id that matches nothing stays operational (exit 1) and still lists the live ids
- [x] A-020 R3: a stray positional on `rk code hosts` and on `rk code editors` is a usage error (exit 2)
- [x] A-021 R5: no flag usage string in `code.go` contains a backtick
- [x] A-022 R4: `TestMCPTableResolves`, `TestTableShape`, `TestMutationAnnotations` pass unchanged

### Code Quality

- [x] A-023 Pattern consistency: the alias follows the existing two-instance constructor pattern (`newInitConfCmd`); new tests follow the shape of their named models
- [x] A-024 No unnecessary duplication: the two listing instances share one `RunE` core; no message string is duplicated where a shared one existed
- [x] A-025 Comment discipline: comments state constraints, not narration, and cite no change IDs or PR numbers
- [x] A-026 Tests cover the changed behaviour: the retired flag, the alias contract, the `--editor` hint and the MCP rename each have a test
- [x] A-027 Gates: `just lint` is clean and the touched packages' tests pass <!-- Lint reported zero issues. The four-package run passed all tests except TestMCPEndToEnd, which reported submit_unverified at mcp_e2e_test.go:338 and passed on the prescribed isolated rerun. The focused rename checks also passed. -->

## Notes

- Check items as you review: `- [x]`
- All acceptance items must pass before `/fab-continue` (hydrate)
- If an item is not applicable, mark checked and prefix with **N/A**: `- [x] A-NNN **N/A**: {reason}`
- The intake lists nine recommendations as awaiting the owner's confirmation (rows 2–9 and 13 of its `## Assumptions`). This plan implements all nine as recommended.
- PR evidence: nothing is observable in the web UI or the desktop shell; the PR states `No recording: CLI only`.

## Deletion Candidates

- None. The retired flag bindings are gone and both listing commands use the same handler.

## Deferred Findings

- should-fix — `docs/site/skill/code.md:64` — For plain `--all` output, change “row per editor” to “row per successful editor”. With two editors and one failure, stdout contained one row. The JSON result contained both editors.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Confident | The nine intake recommendations awaiting confirmation (hidden `hosts` alias, full "editor" wording, no `--host` alias, MCP rename, kept JSON and internal names, `cmd/rk` identifier renames, no announcement) are implemented as recommended | The owner merged the intake and started the full pipeline on it; each recommendation carries a checked rationale and is reversible in review of the PR | S:55 R:80 A:70 D:65 |
| 2 | Certain | The alias uses a two-instance constructor with a per-instance `--json` variable rather than a shared package variable | Intake § 2 names the `newInitConfCmd` pattern; a shared variable would let one instance's parse leak into the other in tests | S:85 R:90 A:90 D:85 |
| 3 | Confident | Exact help wording may be adjusted at apply as long as the "editor typed, host stored" rule and the pinned message strings in R5 hold | Intake § 5: "the rule is the contract, the exact words may be adjusted at apply"; the R5 table strings are pinned because tests and docs quote them | S:70 R:90 A:80 D:70 |
| 4 | Confident | `TestSkillTopicCommandsResolve` gains `"code"` only if it passes with no parser change | Intake § 6 marks it optional with exactly this condition | S:75 R:95 A:80 D:80 |
| 5 | Confident | Apply runs `just lint` plus the touched packages' Go tests, not the whole backend suite | The full suite takes 8–10 minutes on this machine and its timing tests are load-flaky in packages this change does not touch; CI runs the whole suite on the PR | S:50 R:90 A:75 D:65 |

5 assumptions (1 certain, 4 confident, 0 tentative).
