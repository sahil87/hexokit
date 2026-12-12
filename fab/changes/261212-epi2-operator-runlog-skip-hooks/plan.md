# Plan: Skip Ambient Hooks in Operator Run Self-Log and Preserve Failure-Note Error Tails

**Change**: 261212-epi2-operator-runlog-skip-hooks
**Intake**: `intake.md`

## Requirements

### run-kit: Operator Run Self-Log and Failure Tail

#### R1: Exclude ambient harness and gig hooks from `RK_OPERATOR_RUN_LOG` self-logging
When `RK_OPERATOR_RUN_LOG` holds an absolute path, `cmd/rk`'s `execute()` SHALL NOT append a self-log record when the executed command is `agentHookFamilyCmd` (`rk agent hook`), `agentHookAliasCmd` (`rk agent-hook`), or `gigContextCmd` (`rk gig-context`). All other `rk` subcommands SHALL continue to append their self-log record on exit.

- **GIVEN** `RK_OPERATOR_RUN_LOG` is set to an absolute path
- **WHEN** `rk agent hook --agent pi session_end`, `rk agent-hook --agent pi session_end`, or `rk gig-context` executes
- **THEN** no self-log record is appended to `RK_OPERATOR_RUN_LOG`
- **AND** ordinary `rk` invocations (e.g. `rk notify`, `rk mux capture`, `rk operator track note`) still append their self-log record

#### R2: Exclude the `run-exec:` header line from `logTail` and widen `failureTailBytes` to 400
In `internal/operatorloop`, `logTail` SHALL strip a leading `run-exec: ` header line before computing the failure tail and SHALL cap the whitespace-collapsed valid-UTF-8 tail at `failureTailBytes = 400` bytes. When the run log is absent, empty, or contains only the `run-exec:` header line and whitespace, `logTail` SHALL return `"no output"`.

- **GIVEN** a run log containing the `run-exec: ...` header line followed by a 365-byte multi-line provider auth error (`No API key found for google-vertex.` plus two trailing doc paths)
- **WHEN** `reportFailure` formats the failure note via `logTail`
- **THEN** the failure note retains the leading `No API key found for google-vertex.` message without the `run-exec:` header prefix
- **AND** when the launcher exits non-zero without writing any stdout or stderr after the `run-exec:` header, `logTail` returns `"no output"`

### Design Decisions

#### Skip ambient hook commands at `execute()` record time
**Decision**: `skipRunLog(execCmd)` in `cmd/rk/run_log.go` checks `execCmd` against `agentHookFamilyCmd`, `agentHookAliasCmd`, and `gigContextCmd`, and `execute()` skips `activeRunLog.record` when it returns true.
**Why**: Agent lifecycle hooks (`session_start`, `session_end`, `active`, `idle`, etc.) and `gig`'s context hook are invoked by the agent harness or `gig` around the headless launcher itself — never as tool calls by the operator run — and `session_end` fires as the launcher exits, overwriting the end of `<run-id>.log`.
**Rejected**: Unsetting `RK_OPERATOR_RUN_LOG` inside `run-exec` (would disable self-logging for actual `rk` tool calls the operator run makes).
*Introduced by*: 261212-epi2-operator-runlog-skip-hooks

## Tasks

### Phase 1: Core Implementation

- [x] T001 Skip `RK_OPERATOR_RUN_LOG` self-logging for `agentHookFamilyCmd`, `agentHookAliasCmd`, and `gigContextCmd` in `app/backend/cmd/rk/run_log.go` and `app/backend/cmd/rk/root.go`, with unit tests in `app/backend/cmd/rk/run_log_test.go` <!-- R1 -->
- [x] T002 Strip the leading `run-exec: ` header line in `logTail` and raise `failureTailBytes` to `400` in `app/backend/internal/operatorloop/exec.go`, with unit tests in `app/backend/internal/operatorloop/exec_test.go` <!-- R2 -->

## Acceptance

### Functional Completeness

- [x] A-001 R1: `skipRunLog` in `app/backend/cmd/rk/run_log.go` returns true for `agentHookFamilyCmd`, `agentHookAliasCmd`, and `gigContextCmd`, and `execute()` in `app/backend/cmd/rk/root.go` skips recording them to `RK_OPERATOR_RUN_LOG`
- [x] A-002 R2: `logTail` in `app/backend/internal/operatorloop/exec.go` strips a leading `run-exec: ` header line and caps the whitespace-collapsed tail at `failureTailBytes = 400` bytes

### Behavioral Correctness

- [x] A-003 R1: Ordinary `rk` subcommands still write their self-log record when `RK_OPERATOR_RUN_LOG` is set
- [x] A-004 R2: A failing launcher that prints nothing after the `run-exec:` header produces `run failed: exit <n> — no output`, and a 365-byte provider error retains its opening error line in the failure note

### Scenario Coverage

- [x] A-005 R1: Unit tests in `app/backend/cmd/rk/run_log_test.go` verify that `rk agent hook`, `rk agent-hook`, and `rk gig-context` write no run-log record under `RK_OPERATOR_RUN_LOG`
- [x] A-006 R2: Unit tests in `app/backend/internal/operatorloop/exec_test.go` verify header stripping on silent launcher failure and preservation of multi-line startup errors within the 400-byte tail

### Edge Cases & Error Handling

- [x] A-007 R2: `logTail` handles logs without a `run-exec: ` header, header-only logs without a trailing newline, and multi-byte UTF-8 boundary truncation within 400 bytes

### Code Quality

- [x] A-008 Pattern consistency: New code follows naming and structural patterns of surrounding code in `cmd/rk` and `internal/operatorloop`
- [x] A-009 No unnecessary duplication: Existing helpers and test rigs are reused without comment narration

## Notes

- Check items as you review: `- [x]`
- All acceptance items must pass before `/fab-continue` (hydrate)
- If an item is not applicable, mark checked and prefix with **N/A**: `- [x] A-NNN **N/A**: {reason}`

## Deletion Candidates

- None — this change adds new functionality without making existing code redundant

## Assumptions

0 assumptions.
