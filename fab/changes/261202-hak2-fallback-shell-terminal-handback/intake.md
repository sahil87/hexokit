# Intake: Fallback Shell Terminal Handback

**Change**: 261202-hak2-fallback-shell-terminal-handback
**Created**: 2026-12-02

## Origin

> Fix the frozen/spinning fallback shell in rk pane commands (backlog hak2, widened to the root cause).

Conversational. Backlog `[hak2]` (filed 2026-12-02 in the main checkout's `fab/backlog.md`) described a **test leak**. The fix it proposed: `withTabTestServer` in `app/backend/cmd/rk/tab_test.go` should kill pane processes before `tmux kill-server`.

While reproducing it, the agent found the leak comes from a **product bug** in the pane-command composition. It proposed widening the scope:

1. Fix the composition.
2. Add a regression test.
3. Keep the test-cleanup kill as a backstop.

The user chose: "wider scope - actual fix".

## Why

**The bug.** `rk tab new -- CMD…` and riff's agent/skill panes build their pane command from two helpers in `app/backend/internal/shellq/shellq.go`: `Interactive` and `WithShellFallback`. The result is:

```sh
${SHELL:-/bin/sh} -i -c '<cmd>'; exec "${SHELL:-/bin/sh}"
```

tmux runs this under its non-interactive `default-shell -c`. This shell is the pane's **session leader**, and its process group is **orphaned**: its parent, the tmux server, is in another session.

When `$SHELL` is macOS's bash 3.2 (`/bin/sh` or `/bin/bash`) or dash, and `<cmd>` is a **single external command**, this happens:

1. The inner `-i -c` shell turns on job control. It moves itself into its own process group and makes that group the terminal's foreground group.
2. It then **execs** `<cmd>` directly (bash's one-command `-c` optimization). That means no shell is left to return the terminal when `<cmd>` exits.
3. `<cmd>` exits. The terminal's foreground process group is now an empty, dead group.
4. The outer shell runs `exec "${SHELL}"`. The new interactive shell sees that it isn't in the foreground group (`tcgetpgrp != its pgrp`), so it sends itself `SIGTTIN` and retries. The kernel discards `SIGTTIN` for an orphaned process group, so it **loops forever**.

`sample` confirmed the stack: `tcgetpgrp` → `kill(SIGTTIN)` → `sigaction`, repeating.

**Consequences, all observed on 2026-12-02 on the Mac mini host:**

- **While tmux is alive**, the fallback shell spins at ~75–100% CPU and **never answers keystrokes**. The pane looks alive (`pane_dead=0`) but is unusable. This defeats the purpose of the fallback, which is to drop the user into a working shell.
- **After `tmux kill-server`**, the shell survives as a PID-1 orphan on a dead pty. It ignores SIGHUP and SIGTERM (an interactive bash ignores SIGTERM), and only `kill -9` stops it.
- **Tests:** `withTabTestServer` forces `SHELL=/bin/sh`, so every `go test ./cmd/rk` run leaks one spinning orphan per `rk tab new -- <external cmd>` test. These include `TestTabNewCommandRunsArgvVerbatim`, `TestTabNewCommandSeesShellProfile` and `TestTabNewShellFallbackKeepsPaneAlive`.
  - Across sessions, 33 orphans piled up and pushed the host's load average past 320. That starved a Parallels VM until it was unreachable.
  - During this investigation another worktree's test runs (iaf-h4) kept adding more. 16 were killed with `kill -9`.
- **Users** whose login shell is bash 3.2 or dash get a frozen, CPU-burning pane every time a riff agent or a `rk tab new` command exits. zsh (the macOS default) and Homebrew bash 5.3 are not affected, which is why this went unnoticed.

**Why fix the composition, not just the test cleanup.** Killing pane processes in test cleanup only hides the symptom in tests. Real panes would still freeze, and the test would still pass while the fallback is broken. `TestTabNewShellFallbackKeepsPaneAlive` already passes today because it only checks `pane_dead=0`.

## What Changes

### 1. `shellq.Interactive` hands the terminal back before the fallback runs

Change the wrap so the inner interactive shell always runs `<cmd>` as a **child** and then exits through its own `exit` builtin. A job-control shell that waits for a child takes the terminal back when the child finishes. Its exit then returns the terminal to the pane's original process group (bash's `end_job_control`). The `exec "${SHELL}"` fallback then starts in the foreground.

New composition (newline, then a bare `exit`, inside the single-quoted `-c` word):

```go
// Interactive wraps cmd for the user's interactive shell:
// `${SHELL:-/bin/sh} -i -c <Quote(cmd + "\nexit")>`. ... (keep the existing
// rc-file rationale) ... The trailing `exit` stops a job-control shell
// (bash 3.2, dash) from exec-ing a lone external cmd in its own foreground
// process group: run as a child, the shell reclaims the terminal when cmd
// exits and returns it to the pane's process group on exit, so the
// WithShellFallback shell that follows starts in the foreground instead of
// spinning in job-control init.
func Interactive(cmd string) string {
	return "${SHELL:-/bin/sh} -i -c " + Quote(cmd+"\nexit")
}
```

Rendered example for `rk tab new -- claude`:

```
${SHELL:-/bin/sh} -i -c ''\''claude'\''
exit'; exec "${SHELL:-/bin/sh}"
```

Design points (decided in conversation, from experiments):

- **Bare `exit`** (no `$?`) exits with the status of the last command (POSIX, and fish's `exit` too), so the inner shell's exit status is unchanged. `exit $?` was rejected because `$?` is a syntax error in fish.
- **Newline separator, not `;`.** `<cmd>` may come from a config-supplied riff launcher. If it ended in `&`, `cmd &; exit` would be a syntax error in bash. If it ended in a `# comment`, the comment would swallow `; exit`. A newline is safe in both cases. Inside single quotes the newline is literal, and tmux takes the shell-command as one argv element (rk execs tmux with an argument slice), so nothing re-splits it.
- **`+m` (disable job control) was rejected.** Tested: `${SHELL} -i +m -c '<cmd>'` still spins under bash 3.2. fish also doesn't accept `+m`.
- **Experiment results** (pane command run directly in an isolated tmux server, inner command `sleep 0.2`, then `send-keys 'echo X$((40+2))X' Enter` and `capture-pane`):

  | `$SHELL` | today (`-i -c 'cmd'`) | with `cmd\nexit` |
  |---|---|---|
  | /bin/sh (bash 3.2) | spins ~100%, no response, orphan after kill-server | idle `Ss+`, responds, no orphan |
  | /bin/bash (3.2) | spins, no response, orphan | idle, responds, no orphan |
  | /bin/dash | spins, no response (dies on kill-server) | idle, responds |
  | /bin/zsh | fine | fine |
  | Homebrew bash 5.3 | fine | fine |

  An inner **builtin** (`true`) never reproduced the bug. It needs an external command that bash execs.
- **Scope of the fix.** `Interactive` is the right place: the bug is caused by the interactive wrap, and every caller gets the fix. These are `rk tab new` (`app/backend/cmd/rk/tab_new.go` ~L396–406), riff's `buildSkillShellString` / `SkillPaneCommand` (`app/backend/internal/riff/shell.go`; the latter is also used by `rk tutorial`), and any other `shellq.Interactive` caller. `WithShellFallback` is unchanged. `--no-shell-profile` (no inner interactive shell) was never affected.

### 2. Regression test: the fallback shell is usable, not merely alive

Strengthen `TestTabNewShellFallbackKeepsPaneAlive` in `app/backend/cmd/rk/tab_test.go`, or add a sibling test. It already runs `rk tab new -- sh -c 'exit 0'` under `SHELL=/bin/sh` (an external command, so it reproduces the bug today). After the fallback lands it must also prove the shell **responds**:

- `send-keys -t <id> 'echo X$((40+2))X' Enter`, then poll `capture-pane -p -t <id>` until it contains `X42X`, with a timeout of a few seconds.
  - The arithmetic keeps the typed text (`X$((40+2))X`) different from the output (`X42X`), so an echo of the keystrokes can't pass the check.
  - Today the shell never prints a prompt or runs the line, so the test fails.
- Optionally also assert the pane's process isn't busy-looping (`ps -o stat=` not starting with `R` after the response). The response check is the primary assertion.

It must pass on macOS (where `/bin/sh` is bash 3.2) and on Linux CI (where `/bin/sh` is usually dash, which also froze in the experiment).

Unit tests in `app/backend/internal/shellq/shellq_test.go`:

- Update `TestInteractive`'s expected strings (`'claude'` becomes `'claude` + newline + `exit'`, etc.) and the `WithShellFallback(Interactive("x"))` expectation.
- `TestInteractiveRoundTripKeepsTokensLiteral` must still pass unchanged in meaning: the argv tokens, including the one with an embedded newline, `"x\ny"`, still reach `printf` literally.
- Add a round-trip case proving the exit status survives: `Interactive("exit 3")` run by `/bin/sh -c` exits 3, and `Interactive("false")` exits 1.

### 3. Test cleanup kills pane processes (backstop)

In `withTabTestServer`'s `t.Cleanup`, before `tmux -L <server> kill-server`:

- Collect `tmux -L <server> list-panes -a -F '#{pane_pid}'`.
- `SIGKILL` each pane pid and its process group, ignoring errors. Use `syscall.Kill(-pid, SIGKILL)` and `syscall.Kill(pid, SIGKILL)`, since each pane's shell is a session/group leader.

That way a future regression in the composition can't leave CPU-burning orphans on developer machines. Use contexts with timeouts (constitution: Process Execution).

This is test infrastructure only. It doesn't change implementation code to fit tests (constitution: Test Integrity), and the regression test in §2 runs **before** cleanup, so the backstop can't mask the bug.

### 4. Exact-string test fixtures and help text

Every test asserting the old literal `-i -c '<x>'` form must expect the new form:

- `app/backend/internal/riff/riff_test.go` (~9 sites)
- `internal/riff/deliver_test.go` (1)
- `cmd/rk/tab_new_test.go` (3)
- `cmd/rk/operator_test.go` (4)
- `cmd/rk/tutorial_test.go` (2)
- `internal/shellq/shellq_test.go`

Prefer building expectations through `shellq.Interactive(...)` where a test isn't specifically pinning the literal shape. Keep one literal-shape pin in `shellq_test.go`.

`rk tab new` help text (`tab_new.go` ~L81/L125) says `${SHELL:-/bin/sh} -i -c '…'`. That stays accurate with the ellipsis, so no change is needed unless a literal is shown. `cmd/rk/skill/skill.md` likewise.

## Affected Memory

- `run-kit/architecture/backend-packages`: (modify) the `internal/shellq` row: `Interactive` now appends a newline plus `exit` inside the `-c` word, and why (the terminal handback for job-control shells).
- `run-kit/architecture/cli`: (modify) the "`rk tab new` launches its command through the user's interactive shell" decision. Its composition quote changes, and it gains a note on why the fallback needs the inner shell to exit through `exit`.
- `run-kit/rk-riff`: (modify) the skill-pane composition description (~L94) and the `shellq` design-decision entries (~L451, ~L491) that quote `${SHELL:-/bin/sh} -i -c '...'`.
- `run-kit/tmux-sessions`: (modify) the "Pane shell strings" bullet (~L550) that quotes the wrap.

## Impact

- **Code:**
  - `app/backend/internal/shellq/shellq.go` (one function plus its doc comment).
  - Tests across `cmd/rk` and `internal/riff`.
  - `cmd/rk/tab_test.go`: cleanup backstop and regression assertion.
- **Behavior:**
  - Pane commands from `rk tab new -- CMD…`, riff agent/skill panes, and `rk tutorial` now carry a trailing `\nexit` inside the `-c` word.
  - For zsh and bash 5 users nothing visible changes.
  - For bash 3.2 and dash users the fallback shell now works instead of freezing.
  - Exit status is preserved.
- **Not affected:** `--no-shell-profile` panes, `--no-shell-fallback` semantics (the pane still dies when the command exits), `WithShellFallback`, the fab dispatch pane path (if it builds its own string, it's out of scope; apply should check with `grep` and note any separate composition), and `docs/specs/ui-state.md:432`, which describes the wrap generically.
- **Backlog:** `[hak2]` lives in the main checkout's `fab/backlog.md` (uncommitted there), not in this worktree's copy.

## Open Questions

- Does fish behave? It isn't installed on the host. `fish -i -c 'cmd\nexit'` should parse (newline-separated commands, bare `exit` uses the last status). Whether fish's job control has the same handback problem is untested. Apply may `brew install fish` to check; if it doesn't, record it as untested.
- If `<cmd>` leaves a stopped or background job, an interactive bash or zsh may refuse the first `exit` ("There are stopped jobs" / "you have running jobs"). The `-c` string then ends and the shell exits anyway, so the outcome should be the same. Verify once with zsh and bash 3.2 during apply.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Widen hak2 from a test-cleanup fix to the root-cause fix in `shellq.Interactive`, keeping the cleanup kill as a backstop | Discussed: the user chose "wider scope - actual fix" | S:95 R:85 A:95 D:95 |
| 2 | Confident | The fix is `Quote(cmd + "\nexit")` inside `Interactive` | Experiments: it fixes bash 3.2, dash, zsh and bash 5.3. `+m` doesn't fix bash 3.2. `exit $?` breaks fish. `;` breaks on trailing `&`/comment | S:80 R:85 A:85 D:75 |
| 3 | Confident | The fix lives in `Interactive`, not `WithShellFallback` or the callers | The interactive wrap causes the problem. One seam covers `rk tab new`, riff and tutorial. `--no-shell-profile` was never affected | S:75 R:85 A:85 D:80 |
| 4 | Confident | The regression assertion is "the fallback shell answers a typed command" (`echo X$((40+2))X` → `X42X`) in the existing tab test, which already forces `SHELL=/bin/sh` | It reproduces today on macOS (bash 3.2) and should on Linux (dash). `pane_dead=0` alone passes while the bug is present | S:75 R:90 A:80 D:75 |
| 5 | Confident | Test cleanup SIGKILLs each pane pid and process group before `kill-server` | It is the backlog item's own proposed fix, kept as a backstop. It runs after the assertions, so it can't mask the bug | S:80 R:95 A:85 D:80 |
| 6 | Tentative | fish works with the new wrap | Not installed and untested. The syntax is valid fish. Apply verifies if cheap, else records it as untested | S:50 R:80 A:60 D:70 |

6 assumptions (1 certain, 4 confident, 1 tentative, 0 unresolved).
