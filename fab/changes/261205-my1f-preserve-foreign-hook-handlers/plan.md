# Plan: Preserve Foreign Hook Handlers in `rk agent setup`

**Change**: 261205-my1f-preserve-foreign-hook-handlers
**Intake**: `intake.md`

## Requirements

### Agent setup: hook ownership

#### R1: Removal is per handler
`removeRkEntries` MUST remove only the handlers setup owns. A matcher group that also holds
handlers setup does not own MUST keep those handlers in their original order, together with the
group's `matcher` and every other key, in its original order among the groups that remain. A
group left with no handlers MUST be dropped. `unmergeHooks` MUST leave an event whose array was
already empty as it found it. Setup rewrites the whole settings file, so it MUST write every
number back exactly as it was written, including integers beyond 2^53.

- **GIVEN** a settings file whose `Stop` array holds a group `{matcher, description, hooks: [foreign, rk]}`
- **WHEN** `rk agent setup` runs, runs again, and then `rk agent setup --uninstall` runs
- **THEN** after every step the group is still present at the same index with `matcher` and `description` intact and `foreign` byte-identical at index 0
- **AND** after each install there is exactly one set of rk handlers; after uninstall there is none

- **GIVEN** a settings file with `"Stop": []`
- **WHEN** `unmergeHooks` runs
- **THEN** the `Stop` key and its empty array are still present

#### R2: Ownership is decided on the whole command
A handler is setup's only when its `command` equals a wrapper form a release wrote
(`rkHandlerCommand`), filled in with a registered provider token (not a process name), one of
the state tokens and a binary path the releases that wrote that form accepted: absolute with none
of `' " $ ` \` for the single-path forms, and additionally free of control characters for the
two-path forms. A command with
anything before, after or inside the wrapper, one that merely mentions `@rk_agent_state`,
` agent-hook ` or ` agent hook `, and any form no release wrote (a bare `tmux set-option` write,
the inline form with extra statements) MUST be treated as the user's and survive install, rerun
and uninstall.

- **GIVEN** a handler whose command is `:; ` followed by the current wrapper
- **WHEN** setup installs, reruns and uninstalls
- **THEN** that handler is still present and unchanged

#### R3: Every released wrapper form is owned
Each wrapper form the installer wrote in a released version (v2.5.7 inline, v2.5.10 `$PPID`,
v2.5.11 ancestor walk, v2.5.12 `agent-hook`, v3.15.3 `/bin/sh` `agent-hook`, v3.16.23 `agent hook`,
v3.19.32 JSON, v3.20.7 two-path plain and JSON) MUST be recognised by `rkHandlerCommand`, pinned by
tests whose inputs are string literals rather than output of the current generators.

- **GIVEN** the literal command string a release wrote, for each state token it shipped with
- **WHEN** it is passed to `rkHandlerCommand` as a `command` handler
- **THEN** it is reported as owned

### Doctor: agent-hooks row

#### R4: Doctor classifies only what setup owns
In the JSON-hooks path (`jsonHooksStatus`), a command MUST be assigned a hook generation only when
setup owns it: doctor inspects the handlers setup itself would replace or remove (`command`
handlers of the nested shape, and only the `run-kit` entry of agy's named-hooks document), and
takes the generation and the binary paths it checks from the wrapper form that was recognised,
never from a substring. Doctor reads the file with the decoder setup uses. Released forms keep their classification: inline forms are generation 1 (stale,
fail), `agent-hook` forms generation 2 (stale, fail), `agent hook` forms generation 3 (installed).
A user-authored command MUST NOT make the row fail as stale, count as an install, or have its
embedded path checked.

- **GIVEN** claude settings whose only hook command is a user wrapper around a generation-1 or generation-2 form
- **WHEN** the agent-hooks check runs
- **THEN** the row passes and reports claude as not installed

- **GIVEN** an agy named-hooks document holding the installer's `run-kit` entry
- **WHEN** the agent-hooks check runs
- **THEN** agy is reported installed, as before

### Non-Goals

- `--coordinator`, `--coordinator-records`, `coordinatorSetupPreview`, `consent.preview`, the pointer-skill loop — these stay in #1261.
- Ownership rules for copilot/opencode (`markerFileOwned`), kimi's marker block and agy's named key — unchanged.
- H5 (asking for #1261 to be rebased) and any write to #1261.

### Design Decisions

#### Doctor reuses setup's ownership and traversal
**Decision**: `jsonHooksStatus` collects commands the way setup does (`rkEntryCommands` per matcher group; only the `run-kit` entry of agy's document) and takes each command's generation from `rkHookGeneration`, which returns zero for anything that is not an installer wrapper.
**Why**: Doctor's stale and dangling hints tell the user to re-run `rk agent setup`; that only helps for commands setup will replace. One definition of ownership and generation keeps the two from disagreeing, and a generation taken from the wrapper form cannot be changed by text inside a quoted path.
**Rejected**: Leaving doctor on marker substrings over every `command` string in the file — a user command mentioning `@rk_agent_state`, another tool's named hook, or a path containing a marker would fail or mislabel the row, and setup leaves all of them in place.
*Introduced by*: 261205-my1f-preserve-foreign-hook-handlers

## Tasks

### Phase 1: Port

- [x] T001 Port from `refs/pr/1261`: add `app/backend/cmd/rk/agent_setup_ownership.go` and `agent_setup_ownership_test.go` verbatim; port the `rkHookMarker` comment, `mergeHooks` comment line, `unmergeHooks` guard, `removeRkEntries`, `isRkEntry`, `rkEntryCommands` hunks into `app/backend/cmd/rk/agent_setup.go`; port the four hook-ownership wording hunks into `docs/memory/run-kit/agent-state.md` (tags `(my1f)`); adjust existing tests only as needed to pass; commit as `ashish kumar <ashish.kumar@noon.design>` with date `2026-12-05T05:00:54+05:30` <!-- R1 R2 -->

### Phase 2: Checks

- [x] T002 Check 1: add a frozen-literal table test per released wrapper form to `app/backend/cmd/rk/agent_setup_ownership_test.go` <!-- R3 -->
- [x] T003 Check 2: add mixed-group install / rerun / uninstall cases, user-wrapped command cases and the empty-event-array case to `app/backend/cmd/rk/agent_setup_test.go` <!-- R1 R2 -->
- [x] T004 Check 3: add doctor cases for each generation and for user-wrapped commands to `app/backend/cmd/rk/doctor_test.go`; if they show misclassification, gate `jsonHooksStatus` in `app/backend/cmd/rk/doctor.go` on setup's ownership predicate <!-- R4 -->

### Phase 3: Verify

- [x] T005 Correct comments left false by the port in `app/backend/cmd/rk/agent_setup.go` / `doctor.go`, check `docs/specs/agent-state.md` and `docs/site/agent-hooks.md` for the old substring rule, then run `just lint` and `just test-backend` <!-- R1 R2 R4 -->

### Phase 4: Review rework

- [x] T006 Narrow ownership to released forms in `app/backend/cmd/rk/agent_setup_ownership.go` (drop the bare `tmux set-option` matcher and the `p=$PPID; ` variant; recognise old wrappers by the path rules of the releases that wrote them); move the fixtures in `agent_setup_test.go` and `doctor_test.go` that relied on those forms to released forms; add install/uninstall cases showing the dropped forms survive as the user's <!-- R2 R3 -->
- [x] T007 Keep numbers as written when setup reads, clones and rewrites a settings file (`readSettings`, `cloneJSONMap` in `app/backend/cmd/rk/agent_setup.go`), with a test that checks the bytes on disk <!-- R1 -->
- [x] T008 Doctor: collect commands through setup's own handler traversal (nested shape) and from the `run-kit` entry only (agy), and take the generation from the recognised wrapper form; remove the substring classifier; add the single-path JSON row and the reviewer's counter-examples to `doctor_test.go` <!-- R4 -->
- [x] T009 Re-run `just lint` and `just test-backend` <!-- R1 R2 R4 -->
- [x] T010 Second review rework: apply the control-character path rule to two-path wrappers only and match provider tokens only (`app/backend/cmd/rk/agent_setup_ownership.go`); have the doctor row check the paths the wrapper parser captured and read the file with setup's decoder (`app/backend/cmd/rk/doctor.go`); cover each in `agent_setup_ownership_test.go`, `agent_setup_test.go` and `doctor_test.go`; re-run the gates <!-- R2 R4 -->

## Acceptance

### Functional Completeness

- [x] A-001 R1: A mixed group keeps its foreign handlers, their order, its matcher and other keys, and its position through install, rerun and uninstall; a group left empty is dropped
  - TestSetupKeepsForeignHandlersInMixedGroups passed. Install, rerun and uninstall preserved the surviving groups’ relative order, matcher, metadata and exact numeric ID. A separate on-disk replay preserved all six foreign commands in order.
- [x] A-002 R2: Ownership is decided by `rkHandlerCommand` on the whole command; no remaining caller of `removeRkEntries`/`rkEntryCommands` decides ownership by substring
  - Whole-command matching accepted the released single-path form with a tab and the historical wrapper for the registered Codex provider. It rejected tabs in either path of a two-path form and rejected the process names node and kimi-code.
- [x] A-003 R3: Each of the eight released wrapper forms has a literal-string test case and is owned
  - TestHookOwnershipCoversEveryReleasedWrapper passed for all eight release forms, including both two-path variants. The generation test also recognized an early single-path wrapper with a tab.
- [x] A-004 R4: `jsonHooksStatus` classifies only setup-owned commands
  - Doctor selects nested handlers through rkEntryCommands and limits agy to its run-kit key. The foreign-key, non-command handler and user-authored command tests passed with the revised ownership predicate.

### Behavioral Correctness

- [x] A-005 R1: `unmergeHooks` leaves a pre-existing empty event array in place
  - TestUnmergeHooksLeavesEmptyEventArrays passed with and without a managed handler under another event.
- [x] A-006 R4: Forms 1–3 classify as generation 1, 4–5 as generation 2, 6–8 as generation 3; agy's named entry still reads as installed
  - All released wrapper generation tests passed. Doctor reported agy installed for its single-path and two-path JSON forms and accepted a live generation-3 wrapper under /opt/my agent hook builds/.

### Scenario Coverage

- [x] A-007 R1: Tests drive install, rerun and uninstall through the installer entry point against a file holding a foreign handler alone in a group and one sharing a group with an older rk handler
  - TestSetupKeepsForeignHandlersInMixedGroups exercised all three operations via applyAgentConfig and read the file after each.
- [x] A-008 R2: Tests cover a prefixed wrapper, a suffixed wrapper and a command that only reads `@rk_agent_state`, each surviving all three steps
  - TestSetupKeepsForeignHandlersInMixedGroups verified the prefixed wrapper, suffixed wrapper and option reader at every step.
- [x] A-009 R4: A doctor test shows a user-wrapped generation-1 and generation-2 command neither fails the row nor counts as an install
  - TestAgentHooksCheckIgnoresUserAuthoredCommands passed for wrapped generation-1 and generation-2 commands.

### Edge Cases & Error Handling

- [x] A-010 R1: Rerun over an older-generation rk handler in a mixed group leaves exactly one rk handler set (no duplicate state writes)
  - TestSetupKeepsForeignHandlersInMixedGroups replaced the old generation-2 handler with a tab in its path. It found one current Stop handler after each install and none after uninstall.

- [x] A-016 R2: A bare `tmux set-option … @rk_agent_state` write and the inline form with an added `p=$PPID; ` statement survive install, rerun and uninstall
  - The mixed-group test preserved the bare tmux write and the inline wrapper with the added p=$PPID statement through install, rerun and uninstall. Doctor ignored both.
- [x] A-017 R1: An integer beyond 2^53 elsewhere in the settings file is byte-identical on disk after install and after uninstall
  - The mixed-group test compared the digits 9007199254740993 on disk after install, rerun and uninstall. A separate decode-and-clone check also preserved -0 and exponent notation.
- [x] A-018 R3: A released wrapper whose path contains a character only later releases reject (a tab) is still owned, replaced on install and removed on uninstall
  - The frozen generation-2 wrapper with a tab was recognized by the ownership test, replaced on install in a mixed group, and removed by a direct uninstall fixture.
- [x] A-019 R4: An exact old-generation wrapper under a foreign key of agy's document, or on a nested handler whose `type` is not `command`, does not fail the doctor row
  - TestAgentHooksCheckAgyIgnoresForeignNamedHooks and TestAgentHooksCheckSkipsHandlersSetupDoesNotOwn passed for an exact old wrapper under the agy team key and a Claude prompt handler.
- [x] A-020 R4: A current wrapper whose binary path contains `@rk_agent_state` classifies as generation 3
  - TestAgentHooksCheckIgnoresPathText passed for paths containing @rk_agent_state. Generation 3 remained installed when the paths were live and the hint named both whole paths when they were missing.
- [x] A-021 R2: A two-path wrapper with a control character in either path, and a wrapper whose `--agent` value is a process name (`node`, `kimi-code`), are the user's and survive uninstall
  - A temporary settings file retained both process-name wrappers and all four combinations of plain/JSON two-path wrappers with a tab in the launcher or fallback. Each remained in order after install, rerun and uninstall.
- [x] A-022 R4: A healthy current wrapper whose binary path contains ` agent hook ` passes the doctor row, and a dangling one fails naming the whole paths
  - An independent doctor fixture recorded the exact single path and the launcher/fallback pair in order, including /opt/my agent hook builds/rk. Live executables passed and missing executables failed with each full path in the hint, for plain and JSON wrappers.
- [x] A-023 R4: Doctor parses a settings file holding a number float64 cannot represent
  - TestAgentHooksCheckReadsNumbersSetupAccepts passed with foreign settings of 1e400 and 9007199254740993 beside a live hook. Doctor uses the same number-preserving decoder as setup.

### Code Quality

- [x] A-011 Pattern consistency: New tests follow the table and helper patterns of the neighbouring tests in `cmd/rk`
  - The release and doctor cases use named table subtests and the neighboring filesystem and doctor fixtures.
- [x] A-012 No unnecessary duplication: Doctor reuses the ownership functions rather than restating them
  - Doctor uses rkEntryCommands to select nested handlers and rkHookGeneration to classify them. The test helper ownedHookCommands also uses rkEntryCommands.
- [x] A-013 Comments state constraints, not history; none cites a change ID or PR number
  - The added ownership comments explain the wrapper shape, the Claude-only ancestor walk and the frozen test inputs. The added source comments contain no change ID or PR number.
- [x] A-014 `just lint` passes, and `go test` passes for every package this change touches or that imports it (`rk/cmd/rk`); a failure in a package that is identical to `main` and does not import the changed code is recorded with that evidence rather than treated as this change's
  - Review reran just lint (zero issues) and the focused cmd/rk tests including TestMCPEndToEnd (passed). In the sequencer’s full backend run, 54 packages passed, including rk/api, and TestMCPEndToEnd timed out on list-windows. The sequencer then reran the entire changed package with go test ./cmd/rk/ -count=1 and it passed in 328 seconds. No Go package imports rk/cmd/rk.
- [x] A-015 The ported code is one commit authored `ashish kumar <ashish.kumar@noon.design>`; later commits do not rewrite it
  - Verified the author and original author date of 35b6606c. Both whole-file ports match refs/pr/1261 at that commit, which is an ancestor of the reviewed HEAD.

## Notes

- Check items as you review: `- [x]`
- All acceptance items must pass before `/fab-continue` (hydrate)
- If an item is not applicable, mark checked and prefix with **N/A**: `- [x] A-NNN **N/A**: {reason}`

## Deletion Candidates

- `app/backend/cmd/rk/agent_setup_test.go:504` — The inner loop in `findRkCommands` can use `rkEntryCommands` to return only the owned handlers in a mixed group.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Confident | Five tasks, one per plan step or check, run in the light lane | Each maps to one of H1, checks 1–3 and H3; the context needed is already in the sequencer | S:70 R:90 A:80 D:75 |
| 2 | Confident | `rkHookGeneration` in `agent_setup_ownership.go` is the single ownership-and-generation function; `rkHandlerCommand` and doctor both call it | One definition of ownership for setup and doctor | S:60 R:90 A:80 D:70 |

| 3 | Confident | The `agent-hook` wrapper is owned for any registered provider, though only `claude` was registered while it shipped | Ownership is "an installer wrapper form for a registered provider"; an exact installer-shaped line for another provider can only be a copy of rk's own, and replacing it avoids two state writes per event | S:55 R:85 A:70 D:60 |
| 4 | Confident | The two forms no release wrote are dropped from the ported ownership file in a follow-up commit; the port commit itself is untouched | They existed to match test fixtures; claiming them deletes a user-written command, which is the defect this change removes | S:60 R:85 A:75 D:65 |

4 assumptions (0 certain, 4 confident, 0 tentative).
