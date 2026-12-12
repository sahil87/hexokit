# Intake: Skip Ambient Hooks in Operator Run Self-Log and Preserve Failure-Note Error Tails

**Change**: 261212-epi2-operator-runlog-skip-hooks
**Created**: 2026-12-12

## Origin

> Initiated from a `/fab-discuss` investigation of a failed operator run on `hexokit-2` (`20261212T074838-md8l`) where the Tasks table note displayed:
> `run failed: exit 1 — 'session_start' --- rk 2026-12-12T07:48:39Z pid=2867805 exit=0 argv: 'rk' 'agent' 'hook' '--agent' 'pi' '--chat-field=session_id' '--mid-turn-sources=' '--idle-field=' '--hook-format=1' 'session_end'`
> instead of the launcher's actual error (`No API key found for google-vertex.`).
>
> User instruction: "So we don't know the actual error yet? Do 2 atleast and send PR"

## Why

1. **Problem — ambient lifecycle hooks pollute `<run-id>.log` and overwrite the failure tail**:
   Inside `rk operator run-exec`, `RK_OPERATOR_RUN_LOG=<logPath>` is exported into the launcher's environment so `rk` tool calls made by the operator run (`rk mux`, `rk operator track`, `rk notify`, `rk operator autopilot`, etc.) self-log their argv, exit code, and output streams to `<run-id>.log`.
   However, agent CLIs (`pi`, `claude`, `codex`, `kimi`, `gemini`, `agy`) have HexoKit's lifecycle hooks installed (`rk agent hook --agent <cli> ... <moment>` / `rk agent-hook`), and `gig` has `rk gig-context` registered as its context hook. Because those hooks are `rk` subcommands and inherit `RK_OPERATOR_RUN_LOG`, every hook fire during or at the end of the headless launcher (`session_start`, `turn_start`, `tool_start`, `tool_end`, `waiting`, `idle`, `session_end`) appends a `--- rk ... argv: 'rk' 'agent' 'hook' ...` record to `<run-id>.log`.
   When a headless run fails on startup or mid-run, the agent harness fires `session_end` / `idle` on exit — appending ~180–360 bytes of hook self-log records *after* the launcher's stderr/stdout error message.

2. **Problem — `logTail` includes the `run-exec:` diagnostic header and truncates multi-line CLI startup errors to trailing doc paths**:
   In `app/backend/internal/operatorloop/exec.go`:
   - `runLauncher` writes the `run-exec: server=...` header line (~175 bytes) to `<run-id>.log` before starting the child, and `logTail` reads the raw file without stripping that header — so a silent launcher exit reports the `run-exec:` header instead of `"no output"`, violating `docs/memory/run-kit/operator-loop.md` (*"The header is not an `outcome:` line and takes no part in outcome capture or the failure contract"*).
   - `failureTailBytes` is `200`, which is smaller than a standard CLI startup error with trailing help paths (e.g. `pi`'s 365-byte `No API key found for google-vertex.` error followed by two `/home/linuxbrew/.../docs/*.md` paths totaling 267 bytes). At 200 bytes, slicing from the tail cuts off the first line (`No API key found for google-vertex.`) and keeps only the trailing doc paths.

3. **Why this approach**:
   - Excluding `agentHookFamilyCmd` (`rk agent hook`), `agentHookAliasCmd` (`rk agent-hook`), and `gigContextCmd` (`rk gig-context`) from `RK_OPERATOR_RUN_LOG` self-logging in `app/backend/cmd/rk/run_log.go` keeps `<run-id>.log` scoped strictly to operator tool calls and launcher output.
   - Stripping the leading `run-exec: ` header line in `logTail` and raising `failureTailBytes` from `200` to `400` (well within `operator.MaxNoteBytes = 1000`) ensures that silent exits report `"no output"` and multi-line CLI errors retain their actual error message in the failure note.

## What Changes

### 1. Skip Ambient Hook Commands in `cmd/rk` Run-Log Self-Logging (`app/backend/cmd/rk/run_log.go`, `app/backend/cmd/rk/root.go`)

- In `app/backend/cmd/rk/run_log.go`, add `skipRunLog(cmd *cobra.Command) bool` returning `true` when the executed `*cobra.Command` is `agentHookFamilyCmd` (`rk agent hook`), `agentHookAliasCmd` (`rk agent-hook`), or `gigContextCmd` (`rk gig-context`):
  ```go
  // skipRunLog reports whether cmd is an ambient harness or gig hook rather than
  // a tool call the operator run made. Hooks fire around and at the end of the
  // headless launcher itself (e.g. session_end on exit), so logging them would
  // bury the launcher's own output in the run log and its failure tail.
  func skipRunLog(cmd *cobra.Command) bool {
  	switch cmd {
  	case agentHookFamilyCmd, agentHookAliasCmd, gigContextCmd:
  		return true
  	}
  	return false
  }
  ```
- In `app/backend/cmd/rk/root.go` (`execute()`), guard `activeRunLog.record(os.Args[1:], err, exitCode(err))` with `if !skipRunLog(execCmd)`.
- Add unit tests in `app/backend/cmd/rk/run_log_test.go` proving that `rk agent hook`, `rk agent-hook`, and `rk gig-context` write nothing to `RK_OPERATOR_RUN_LOG` while ordinary `rk` subcommands continue to self-log.

### 2. Strip `run-exec:` Header and Widen `failureTailBytes` in `operatorloop.Exec` (`app/backend/internal/operatorloop/exec.go`)

- In `app/backend/internal/operatorloop/exec.go`:
  - Raise `failureTailBytes` from `200` to `400` bytes (still well below `operator.MaxNoteBytes = 1000` even with the `run failed: exit <n> — ` prefix).
  - In `logTail(path string) string`, strip the leading `run-exec: ...` header line (`headerPrefix + " "`) before slicing and collapsing whitespace:
    ```go
    func stripExecHeader(s string) string {
    	if !strings.HasPrefix(s, headerPrefix+" ") {
    		return s
    	}
    	if _, rest, ok := strings.Cut(s, "\n"); ok {
    		return rest
    	}
    	return ""
    }
    ```
  - When a launcher exits without writing any stdout/stderr after the `run-exec:` header, `logTail` returns `"no output"` rather than echoing the `run-exec:` header line.
- Add unit tests in `app/backend/internal/operatorloop/exec_test.go` covering:
  - Silent failure (`exit 1` with no stdout/stderr) producing `run failed: exit 1 — no output` (header excluded).
  - Multi-line CLI auth error (`No API key found for google-vertex.` followed by two long doc paths) preserving `No API key found for google-vertex.` in the failure note.

## Affected Memory

- `run-kit/operator-loop`: (modify) Update the `rk operator run-exec` wrapper's failure-note log-tail cap (`≤400-byte`, excluding the `run-exec:` header line) and note that ambient harness/gig hooks (`rk agent hook`, `rk agent-hook`, `rk gig-context`) are excluded from `RK_OPERATOR_RUN_LOG` self-logging.
- `run-kit/architecture/cli`: (modify) Update `§ Run-log self-log` to document that ambient machine-invoked hooks (`rk agent hook`, `rk agent-hook`, `rk gig-context`) do not write self-log records.

## Impact

- `app/backend/cmd/rk/root.go`
- `app/backend/cmd/rk/run_log.go`
- `app/backend/cmd/rk/run_log_test.go`
- `app/backend/internal/operatorloop/exec.go`
- `app/backend/internal/operatorloop/exec_test.go`
- `docs/memory/run-kit/operator-loop.md`
- `docs/memory/run-kit/architecture/cli.md`

## Open Questions

None.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Exclude `rk agent hook`, `rk agent-hook`, and `rk gig-context` from `RK_OPERATOR_RUN_LOG` self-logging in `cmd/rk` | Discussed — user requested fixing the `rk agent hook` run-log pollution; `gig-context` is the other machine-invoked hook registered by `rk agent setup` | S:95 R:95 A:95 D:95 |
| 2 | Confident | Strip the leading `run-exec:` header in `logTail` and raise `failureTailBytes` from 200 to 400 bytes | `operator-loop.md` already specifies that the `run-exec:` header takes no part in the failure contract, and 400 bytes keeps `pi`'s 365-byte startup error intact while staying well below the 1000-byte note limit | S:85 R:90 A:90 D:85 |

2 assumptions (1 certain, 1 confident, 0 tentative, 0 unresolved).
