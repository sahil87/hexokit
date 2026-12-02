# Plan: Doctor flags agent CLIs without hooks; first daemon start is quiet

**Change**: 261202-it6i-doctor-agent-hooks-quiet-daemon-start
**Intake**: `intake.md`

## Requirements

### Doctor: agent hooks row

#### R1: Warn for an on-PATH agent CLI without hooks
`agentHooksCheck` SHALL, for each `agentRegistry(home)` agent whose artifacts carry no rk-owned hooks and whose harness binary is on PATH (the installer's `agentBinaryOnPath` predicate, injected as a seam), report the row WARN-shaped: `OK: true` with a note that starts `WARNING:`, names each such agent (display name and binary), and hints `rk agent setup`. When other agents are installed, the existing `installed (generation 3): …` text SHALL follow the warning. The row MUST NOT flip to FAIL for this case.

- **GIVEN** Claude Code's binary on PATH and no rk hooks in `~/.claude/settings.json`
- **WHEN** `rk doctor` runs
- **THEN** the agent hooks row is `[ OK ]` with a note starting `WARNING:` naming `Claude Code (claude)` and `rk agent setup`
- **AND** `rk doctor`'s overall verdict is unaffected

- **GIVEN** Claude Code hooked (gen-3, live path) and Codex on PATH without hooks
- **WHEN** `rk doctor` runs
- **THEN** the note warns about Codex only and still lists `claude` as installed

#### R2: Keep today's optional wording when no agent CLI is on PATH
When no agent has hooks and no registry agent's binary is on PATH, the note SHALL remain exactly `not installed (optional — install with \`rk agent setup\`)`.

- **GIVEN** no agent binary on PATH and no rk hooks anywhere
- **WHEN** `rk doctor` runs
- **THEN** the note is the unchanged optional wording

#### R3: Broken artifacts still fail first
Existing FAIL outcomes (stale gen-1/gen-2 entries, every embedded rk path dangling, unreadable/malformed artifacts) SHALL keep precedence over the new warning.

- **GIVEN** a stale gen-2 Claude entry and Codex on PATH without hooks
- **WHEN** `rk doctor` runs
- **THEN** the row FAILs with the existing generation-2 hint

### Daemon: stale-session reap

#### R4: Audit and kill only existing daemon sessions
`reapStaleDaemonSocket` SHALL probe each of `SessionName`, `LegacySessionName` with the existing exact-match `sessionExistsCtx` (`has-session -t =<name>` on `serverSocket`) and SHALL emit the `tmux teardown` audit WARN and run `kill-session` only for a session that exists. It MUST remain session-scoped (never `kill-server`, siblings spared).

- **GIVEN** a fresh machine with no server on the `rk-daemon` socket
- **WHEN** `rk daemon start` reaps
- **THEN** no `tmux teardown` WARN is logged and no kill is attempted

- **GIVEN** a leftover `rk-daemon` session plus sibling sessions on the socket
- **WHEN** the reap runs
- **THEN** exactly one audit WARN is logged (target `rk-daemon`), that session is killed, and the siblings survive

### Non-Goals

- No change to `rk agent setup`, the registry, or the `--json` shape — only the note text differs.
- No other part of the install/autostart plan (H1, H4, H6 own those).

### Design Decisions

#### On-PATH warning is WARN-shaped, not a FAIL
**Decision**: An agent CLI on PATH without rk hooks keeps the agent hooks row `OK` with a `WARNING:` note naming the agent and `rk agent setup`.
**Why**: Hooks stay optional; a FAIL would flip `rk doctor`'s exit code on every machine where the agent CLI was installed after HexoKit. The `WARNING:` note is the doctor's established WARN shape (reserved-port and held-back `~/.rk` rows).
**Rejected**: FAIL — makes an optional integration a dependency failure.
*Introduced by*: 261202-it6i-doctor-agent-hooks-quiet-daemon-start

#### Doctor reuses the installer's PATH gate
**Decision**: `agentHooksCheck` takes an `onPath func(provider string) bool` seam; production passes `agentBinaryOnPath`, the predicate `rk agent setup` uses to skip unwired harnesses.
**Why**: Doctor warns exactly when setup would now wire the agent — the two can't disagree. An injected seam keeps the check pure like its `(readFile, stat)` seams.
**Rejected**: Calling `agentBinaryOnPath` directly — existing fixtures would then depend on the host's installed CLIs.
*Introduced by*: 261202-it6i-doctor-agent-hooks-quiet-daemon-start

## Tasks

### Phase 2: Core Implementation

- [x] T001 Add the `onPath` seam to `agentHooksCheck` in `app/backend/cmd/rk/doctor.go`, collect on-PATH unhooked agents, emit the `WARNING:` note (alone or ahead of the installed note), keep the optional note when none; pass `agentBinaryOnPath` from `runDoctorChecks`; update the doc comment <!-- R1 -->
- [x] T002 Probe `sessionExistsCtx` before the audit WARN + `kill-session` in `reapStaleDaemonSocket` (`app/backend/internal/daemon/daemon.go`); update its doc comment <!-- R4 -->

### Phase 3: Integration & Edge Cases

- [x] T003 Update every `agentHooksCheck` call in `app/backend/cmd/rk/doctor_test.go` for the new seam (a nothing-on-PATH stub) and add tests: on-PATH unhooked warns; nothing on PATH keeps the optional note; partial (claude hooked, codex on PATH) warns about codex only; stale entry + unhooked on-PATH agent still FAILs <!-- R1 -->
- [x] T004 Add tmux-backed tests in `app/backend/internal/daemon/daemon_test.go` capturing slog output: no server → no `tmux teardown` line; stale `rk-daemon` session + sibling → one audit line for `rk-daemon`, session killed, sibling alive <!-- R4 -->

## Acceptance

### Functional Completeness

- [x] A-001 R1: An on-PATH agent without hooks yields `OK: true` and a note starting `WARNING:` naming the agent and `rk agent setup`
- [x] A-002 R2: With nothing on PATH and nothing installed, the note is exactly the previous optional wording
- [x] A-003 R4: `reapStaleDaemonSocket` logs the audit WARN and kills only for sessions `sessionExistsCtx` reports present

### Behavioral Correctness

- [x] A-004 R1: `runDoctorChecks` passes the installer's `agentBinaryOnPath` predicate to `agentHooksCheck`

### Scenario Coverage

- [x] A-005 R1: A test covers the partial case — the warning names only the unhooked on-PATH agent and the installed list still appears
- [x] A-006 R4: A test asserts no `tmux teardown` WARN on a socket with no server, and one for a live stale session with the sibling surviving

### Edge Cases & Error Handling

- [x] A-007 R3: A stale/dangling/unreadable artifact still FAILs even when an unhooked agent is on PATH (tested)
- [x] A-008 R4: A session that disappears between probe and kill still takes the existing Debug-suppressed error path (never blocks start)

### Code Quality

- [x] A-009 Pattern consistency: The new seam follows the existing injected-seam style; the reap reuses `sessionExistsCtx` rather than a new probe
- [x] A-010 No unnecessary duplication: The PATH check reuses `agentBinaryOnPath`; no second tmux has-session helper
- [x] A-011 Comments state constraints only — no narration, no change IDs
- [x] A-012 New behavior is covered by tests (code-quality principle)

## Notes

- Check items as you review: `- [x]`
- All acceptance items must pass before `/fab-continue` (hydrate)
- If an item is not applicable, mark checked and prefix with **N/A**: `- [x] A-NNN **N/A**: {reason}`

## Deletion Candidates

- None — this change adds new behavior without making existing code redundant.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Confident | Inject the PATH predicate as a new `agentHooksCheck` parameter rather than reading the package seam inside the check | Keeps the check pure like its `(readFile, stat)` seams; reading `agentBinaryOnPathFn` directly would make the ~20 existing fixtures depend on host binaries | S:80 R:90 A:85 D:75 |
| 2 | Confident | Warning wording: `WARNING: <name> (<binary>)[, …] on PATH without hooks — run \`rk agent setup\`` | Matches existing `WARNING:` notes and the skip message `rk agent setup` prints (`name` + binary) | S:75 R:95 A:85 D:75 |
| 3 | Certain | Daemon tests are tmux-backed on the isolated test socket, capturing slog via a temporary default logger | Existing `TestReapStaleDaemonSocket_*` pattern; skip without tmux | S:90 R:95 A:90 D:90 |

3 assumptions (1 certain, 2 confident, 0 tentative).
