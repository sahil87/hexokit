# Plan: Fallback Shell Terminal Handback

**Change**: 261202-hak2-fallback-shell-terminal-handback
**Intake**: `intake.md`

## Requirements

### Shell composition: interactive wrap

#### R1: The interactive wrap returns the terminal before the fallback shell starts
`shellq.Interactive(cmd)` SHALL render `${SHELL:-/bin/sh} -i -c <Quote(cmd + "\nexit")>`: the caller's command, then a newline and a bare `exit`, all inside the one single-quoted `-c` word. The inner shell's exit status SHALL equal `cmd`'s exit status. Every caller (`rk tab new`, riff skill panes, `rk tutorial`) SHALL get the new form through `Interactive`, with no caller-side string building. `WithShellFallback` SHALL stay unchanged.

- **GIVEN** `$SHELL` is a job-control shell that exec-optimizes a lone `-c` command (macOS bash 3.2 at `/bin/sh` or `/bin/bash`, or dash)
- **WHEN** a pane runs `WithShellFallback(Interactive(QuoteArgv(["sh","-c","exit 0"])))` and the command exits
- **THEN** the fallback shell is in the terminal's foreground process group, idle, and runs typed commands
- **AND** after `tmux kill-server` no pane shell survives

- **GIVEN** `cmd` is `exit 3` (or `false`)
- **WHEN** `/bin/sh -c Interactive(cmd)` runs with `SHELL=/bin/sh`
- **THEN** it exits 3 (or 1)

- **GIVEN** argv tokens containing `$(…)`, `'`, spaces, backticks, or a newline
- **WHEN** they pass through `Interactive(QuoteArgv(argv))`
- **THEN** each reaches the program as one literal argument (the existing round-trip property holds)

### Tests: tab pane fallback

#### R2: The fallback regression test proves the shell is usable, not merely alive
`TestTabNewShellFallbackKeepsPaneAlive` (`app/backend/cmd/rk/tab_test.go`) SHALL, after its existing `pane_dead=0` check, type `echo X$((40+2))X` + Enter into the window and poll `capture-pane` until the output contains `X42X`, failing after a bounded timeout. It runs under the harness's `SHELL=/bin/sh`, so it fails on the pre-fix composition on macOS (bash 3.2) and Linux (dash).

- **GIVEN** `rk tab new -- sh -c 'exit 0'` under `SHELL=/bin/sh`
- **WHEN** the command exits and the fallback shell lands
- **THEN** a typed `echo X$((40+2))X` produces `X42X` in the pane within the timeout

#### R3: Test cleanup never leaves pane processes behind
`withTabTestServer`'s cleanup SHALL, before `tmux kill-server`, list every pane pid (`list-panes -a -F '#{pane_pid}'`) and SIGKILL each pid and its process group, ignoring errors, with context timeouts on every tmux call. This is a backstop: it runs after each test's assertions, so it cannot mask R2.

- **GIVEN** a test server whose pane shell would ignore SIGHUP
- **WHEN** the test's cleanup runs
- **THEN** no process from that server's panes survives

### Non-Goals

- No change to `WithShellFallback`, `--no-shell-profile` or `--no-shell-fallback` semantics.
- No change to compositions that don't go through `shellq.Interactive`.

### Design Decisions

- **Decision**: Append `"\nexit"` inside `Interactive`'s `-c` word.
  **Why**: A job-control inner shell that runs the command as a child reclaims the terminal when the child exits, and its `exit` returns the terminal to the pane's original process group. The `exec "${SHELL}"` fallback then starts in the foreground instead of looping `tcgetpgrp`→`SIGTTIN` in an orphaned process group. A bare `exit` keeps the last status (POSIX and fish). A newline separator survives a command that ends in `&` or a `# comment`.
  **Rejected**: `+m` (still spins under bash 3.2; fish rejects it); `exit $?` (a syntax error in fish); a `;` separator (breaks on a trailing `&` or comment); only killing panes in test cleanup (hides a user-facing freeze).
  *Introduced by*: 261202-hak2-fallback-shell-terminal-handback

## Tasks

### Phase 2: Core Implementation

- [x] T001 Change `Interactive` in `app/backend/internal/shellq/shellq.go` to `Quote(cmd+"\nexit")` and update its doc comment (the terminal-handback reason). In `app/backend/internal/shellq/shellq_test.go`, update the `TestInteractive` literal pins and the `WithShellFallback(Interactive("x"))` pin, and add an exit-status round trip (`exit 3` → 3, `false` → 1) <!-- R1 -->
- [x] T002 Update the exact-string fixtures that pin the old `-i -c '<x>'` form: `app/backend/internal/riff/riff_test.go`, `internal/riff/deliver_test.go`, `cmd/rk/tab_new_test.go`, `cmd/rk/operator_test.go` and `cmd/rk/tutorial_test.go`. Prefer building expectations through `shellq.Interactive(...)` where the test isn't pinning the literal shape <!-- R1 -->

### Phase 3: Integration & Edge Cases

- [x] T003 Extend `TestTabNewShellFallbackKeepsPaneAlive` in `app/backend/cmd/rk/tab_test.go` with the typed-echo responsiveness check (`echo X$((40+2))X` → `X42X`, polled), and confirm it fails against the old composition <!-- R2 -->
- [x] T004 In `withTabTestServer` (`app/backend/cmd/rk/tab_test.go`), kill pane pids and process groups before `kill-server`. Then verify that a `go test ./cmd/rk` run leaves no new PPID-1 `/bin/sh` <!-- R3 -->
- [x] T005 Edge verification: a stopped or background job before `exit` (bash 3.2 and zsh), fish if it can be installed cheaply (else record it as untested), and the `go test ./internal/shellq ./internal/riff ./cmd/rk` pass <!-- R1 -->

## Acceptance

### Functional Completeness

- [x] A-001 R1: `shellq.Interactive` renders `${SHELL:-/bin/sh} -i -c '<cmd>` + newline + `exit'`; `WithShellFallback` is unchanged; no caller builds the string itself
- [x] A-002 R2: `TestTabNewShellFallbackKeepsPaneAlive` asserts the fallback shell answers a typed command, and fails on the pre-fix composition
- [x] A-003 R3: `withTabTestServer` cleanup SIGKILLs pane pids and groups before `kill-server`, with timeouts

### Behavioral Correctness

- [x] A-004 R1: The inner shell's exit status equals the command's (tested: `exit 3` → 3, `false` → 1)
- [x] A-005 R1: The argv round trip still delivers every token literally, including one with an embedded newline

### Scenario Coverage

- [x] A-006 R1: Under `SHELL=/bin/sh` a `go test ./cmd/rk` run leaves no new PPID-1 `/bin/sh` process

### Edge Cases & Error Handling

- [x] A-007 R1: Stopped or background jobs before `exit` and fish are verified or explicitly recorded as untested

### Code Quality

- [x] A-008 Pattern consistency: Tests follow the existing `tab_test.go` helpers (`tabTmuxOut`, `tabPollUntil`), and every subprocess uses `exec.CommandContext` with a timeout
- [x] A-009 No unnecessary duplication: Fixtures reuse `shellq.Interactive` where they aren't pinning the literal shape (the updated fixtures are existing byte-identical composition pins, so literals are intended)
- [x] A-010 Comment narration: New comments state the constraint (why the `exit` is there), with no history or change IDs

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Root-cause fix in `shellq.Interactive`, plus the cleanup backstop | Intake #1: the user chose the wider scope | S:95 R:85 A:95 D:95 |
| 2 | Confident | `Quote(cmd+"\nexit")` | Intake #2: experiment table | S:80 R:85 A:85 D:75 |
| 3 | Confident | The regression check extends the existing fallback test rather than adding a new one | The existing test already sets up exactly this scenario (`sh -c 'exit 0'` under `SHELL=/bin/sh`) and only lacks the responsiveness check | S:75 R:90 A:85 D:75 |
| 4 | Tentative | fish works with the new wrap | Untested: fish isn't installed and T005 didn't install it on the host. The new text is valid fish syntax (newline-separated commands; bare `exit` keeps the last status) | S:50 R:80 A:60 D:70 |
| 5 | Confident | The `riffTargetFixture` tmux stub folds newlines with `/usr/bin/tr` | PATH holds only the stub dir; the pane command now carries a newline, and the test reads its log one call per line | S:75 R:95 A:85 D:80 |

5 assumptions (1 certain, 3 confident, 1 tentative).

## Notes

- T005 edge results (pane run directly in tmux, then `echo X$((40+2))X` typed): a background job (`sleep 30 &`) and a stopped job (C-z during `sleep 30`) before `exit` both leave a responsive fallback under /bin/sh (bash 3.2), zsh and dash. bash and zsh refuse the first `exit` ("There are stopped jobs" / "you have suspended jobs"), then the `-c` string ends and the shell exits anyway.
- Old composition + new test: `TestTabNewShellFallbackKeepsPaneAlive` fails ("never ran a typed command"). New composition with the old cleanup: 0 orphans after `go test ./cmd/rk -run TestTabNew`. Old composition with the old cleanup: 3 orphans.
- `TestGui*` and `TestPortPinRowRealPolicyValues` fail on macOS on unmodified `main` too (same 80 failures), so this change didn't cause them.

## Deletion Candidates

- None — this change adds new functionality without making existing code redundant
