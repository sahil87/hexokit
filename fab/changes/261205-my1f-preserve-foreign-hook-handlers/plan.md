# Plan: Preserve Foreign Hook Handlers in `rk agent setup`

**Change**: 261205-my1f-preserve-foreign-hook-handlers
**Intake**: `intake.md`

## Requirements

### Agent setup: hook ownership

#### R1: Removal is per handler
`removeRkEntries` MUST remove only the handlers setup owns. A matcher group that also holds
handlers setup does not own MUST keep those handlers in their original order, together with the
group's `matcher` and every other key, at the group's original position in the event array. A
group left with no handlers MUST be dropped. `unmergeHooks` MUST leave an event whose array was
already empty as it found it.

- **GIVEN** a settings file whose `Stop` array holds a group `{matcher, description, hooks: [foreign, rk]}`
- **WHEN** `rk agent setup` runs, runs again, and then `rk agent setup --uninstall` runs
- **THEN** after every step the group is still present at the same index with `matcher` and `description` intact and `foreign` byte-identical at index 0
- **AND** after each install there is exactly one set of rk handlers; after uninstall there is none

- **GIVEN** a settings file with `"Stop": []`
- **WHEN** `unmergeHooks` runs
- **THEN** the `Stop` key and its empty array are still present

#### R2: Ownership is decided on the whole command
A handler is setup's only when its `command` equals a wrapper the installer itself generates or
generated in a released version (`rkHandlerCommand`). A command with anything before, after or
inside the wrapper, or one that merely mentions `@rk_agent_state`, ` agent-hook ` or ` agent hook `,
MUST be treated as the user's and survive install, rerun and uninstall.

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
setup owns it. Released forms keep their classification: inline forms are generation 1 (stale,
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

#### Doctor reuses setup's ownership predicate
**Decision**: `jsonHooksStatus` skips any command for which `rkOwnedHookCommand` is false before classifying its generation.
**Why**: Doctor's stale-entry hint tells the user to re-run `rk agent setup`; that only helps for commands setup will replace. One predicate keeps the two from disagreeing.
**Rejected**: Leaving doctor on marker substrings — a user command mentioning `@rk_agent_state` would fail the row permanently, since setup now leaves it in place.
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

## Acceptance

### Functional Completeness

- [ ] A-001 R1: A mixed group keeps its foreign handlers, their order, its matcher and other keys, and its position through install, rerun and uninstall; a group left empty is dropped
- [ ] A-002 R2: Ownership is decided by `rkHandlerCommand` on the whole command; no remaining caller of `removeRkEntries`/`rkEntryCommands` decides ownership by substring
- [ ] A-003 R3: Each of the eight released wrapper forms has a literal-string test case and is owned
- [ ] A-004 R4: `jsonHooksStatus` classifies only setup-owned commands

### Behavioral Correctness

- [ ] A-005 R1: `unmergeHooks` leaves a pre-existing empty event array in place
- [ ] A-006 R4: Forms 1–3 classify as generation 1, 4–5 as generation 2, 6–8 as generation 3; agy's named entry still reads as installed

### Scenario Coverage

- [ ] A-007 R1: Tests drive install, rerun and uninstall through the installer entry point against a file holding a foreign handler alone in a group and one sharing a group with an older rk handler
- [ ] A-008 R2: Tests cover a prefixed wrapper, a suffixed wrapper and a command that only reads `@rk_agent_state`, each surviving all three steps
- [ ] A-009 R4: A doctor test shows a user-wrapped generation-1 and generation-2 command neither fails the row nor counts as an install

### Edge Cases & Error Handling

- [ ] A-010 R1: Rerun over an older-generation rk handler in a mixed group leaves exactly one rk handler set (no duplicate state writes)

### Code Quality

- [ ] A-011 Pattern consistency: New tests follow the table and helper patterns of the neighbouring tests in `cmd/rk`
- [ ] A-012 No unnecessary duplication: Doctor reuses the ownership functions rather than restating them
- [ ] A-013 Comments state constraints, not history; none cites a change ID or PR number
- [ ] A-014 `just lint` and `just test-backend` pass
- [ ] A-015 The ported code is one commit authored `ashish kumar <ashish.kumar@noon.design>`; later commits do not rewrite it

## Notes

- Check items as you review: `- [x]`
- All acceptance items must pass before `/fab-continue` (hydrate)
- If an item is not applicable, mark checked and prefix with **N/A**: `- [x] A-NNN **N/A**: {reason}`

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Confident | Five tasks, one per plan step or check, run in the light lane | Each maps to one of H1, checks 1–3 and H3; the context needed is already in the sequencer | S:70 R:90 A:80 D:75 |
| 2 | Confident | A small named predicate (`rkOwnedHookCommand`) is added beside `rkHandlerCommand` so doctor does not repeat `legacyOwnedHook(cmd) \|\| delegatedOwnedHook(cmd)` | Doctor walks raw command strings, not handler maps; one definition of ownership | S:60 R:90 A:80 D:70 |

2 assumptions (0 certain, 2 confident, 0 tentative).
