# Intake: Deflake TestListAllWindowsAndPanes_Equivalence on sahil87/tmux

**Change**: 261217-wxpc-deflake-cmdpipe-allwin-equivalence
**Created**: 2026-12-17

## Origin

> Execute step H2 (Diagnose and deflake TestListAllWindowsAndPanes_Equivalence in internal/tmux/cmdpipe_test.go on sahil87/tmux 3.8a-hk1) of the plan at /home/sahil/code/sahil87/hexokit/fab/plans/sahil/26-12-17-tmux-kill-hang-and-test-pin.md. Read the whole plan first (Decisions and Rules bind you), then implement only the H2 Brief.

Initiated as Wave 1 step **H2** (`[c5bx]` prep) of `fab/plans/sahil/26-12-17-tmux-kill-hang-and-test-pin.md`, running in parallel with H1 and S1 to eliminate flakes before Wave 2 (`H3`) pins all CI and local test lanes to `sahil87/tmux`.

## Why

`TestListAllWindowsAndPanes_Equivalence` (`app/backend/internal/tmux/cmdpipe_test.go`) is flaky on `sahil87/tmux` `3.8a-hk1`, which would turn CI red as soon as Wave 2 (`H3` / `[c5bx]`) pins the backend test lanes to `sahil87/tmux`.

Empirical reproduction against `sahil87/tmux` `3.8a-hk1` (`/home/sahil/.local/share/shll/bin/tmux`), stock `tmux 3.8a`, and stock `tmux 3.6` under 16-way parallel `go test -race` load isolated **three concrete root causes**, all caused by the test spawning uncontrolled interactive `$SHELL` panes without `-f /dev/null` or startup settling — and confirmed **zero** defects in `cmdpipe.go` or `ListAllWindowsAndPanes`:

1. **Wall-clock `ActivityTimestamp` (`#{window_activity}`) drift**: The test zeros `g.Activity, w.Activity = "", ""` to guard against second-boundary ticks, but leaves `ActivityTimestamp` compared via `reflect.DeepEqual`. Newly spawned interactive shells (`bash`/`zsh`) print startup prompts across second boundaries between the baseline `ListWindows` (`want`) and `ListAllWindowsAndPanes` (`got`), advancing `ActivityTimestamp` by `+1s`.
2. **Shell startup `PaneCommand` / `Panes[j].Command` (`#{pane_current_command}`) drift**: `startIsolatedCmdPipeServer` and `TestListAllWindowsAndPanes_Equivalence`'s setup `cmds` omit a command argument, so tmux launches the ambient `$SHELL` in all 6 panes (and loads any ambient `~/.tmux.conf` because `-f /dev/null` is absent). Between `want` and `got`, `#{pane_current_command}` transiently flips from `tmux` (pre-`execve` forked child) to shell startup subcommands (`dircolors`, `lesspipe`, `mkdir`, `cat`, `bash_completion`, `run-kit gui env`) and back to the shell.
3. **tmux 3.8 `FORMAT_TIME_LIMIT` (100 ms) silent line truncation under interactive-shell `/proc/<pgrp>/cmdline` contention**: tmux 3.8 introduced `#define FORMAT_TIME_LIMIT 100` (ms) in `format.c:140`, checked in `format_skip1()` (`format.c:4968`). When 6 interactive shells per test server concurrently fork/exec rc subcommands under parallel `-race` load, `osdep_get_name()` (`fopen("/proc/<pgrp>/cmdline")`) inside `#{pane_current_command}` stalls or gets preempted ≥ 100 ms; the immediately following `#{...}` (`#{pane_active}` in `paneFormat`, `#{@rk_win_color}` in `windowListFormat()`) hits `format_skip1() == NULL` and breaks out of `format_expand1()`, emitting a half-expanded line ending right after `bash\t\n` with exit code 0. In `list-panes`, `len(parts) < 12` drops that pane (`Panes: []` or 1 pane instead of 2); in `list-windows`, `len(parts) == 8` with empty `parts[7]` parses `Color: nil, Note: ""`. (Verified via raw stdout hex dumps on both `3.8a-hk1` and stock `3.8a`, absent on `3.6`, and verified eliminated — 800/800 passes under 16-way parallel `-race` load with `SHELL=/bin/bash` on `3.8a-hk1` — when panes run `"sleep", "60"` and settle before baseline capture.)

Fixing the test fixture cleanly (without altering production code for test infrastructure, per Constitution § Test Integrity) removes all three flake sources while preserving full equivalence testing across both `subprocess` and `cmdpipe` paths.

## What Changes

### 1. Deterministic isolated server startup in `startIsolatedCmdPipeServer` (`app/backend/internal/tmux/cmdpipe_test.go`)

Update `startIsolatedCmdPipeServer(t, role)` so the throwaway tmux server starts with `-f /dev/null` and an explicit silent command `"sleep", "60"` (direct exec without spawning `$SHELL` or loading `~/.tmux.conf`, matching sibling tests `pane_status_wedge_test.go:154` and `pane_target_test.go:575`):

```go
if err := Run(ctx, append(serverArgs(sock), "-f", "/dev/null", "new-session", "-d", "-s", "alpha", "-n", "win0", "sleep", "60"), RunOpts{}); err != nil {
    t.Fatalf("new-session on %s: %v", sock, err)
}
```

All 7 callers of `startIsolatedCmdPipeServer` (6 tests in `cmdpipe_test.go` plus `TestPaneOptionReadAndUnset` in `app/backend/internal/tmux/tmux_test.go`) only inspect sessions, windows, panes, and options — none require an interactive shell.

### 2. Deterministic panes and startup settling in `TestListAllWindowsAndPanes_Equivalence` (`app/backend/internal/tmux/cmdpipe_test.go`)

1. Pass `"sleep", "60"` to every pane-creating command in `cmds`:
   ```go
   cmds := [][]string{
       {"new-window", "-d", "-t", "=alpha:", "-n", "win1", "sleep", "60"},
       {"split-window", "-d", "-t", "=alpha:=win0", "sleep", "60"},
       {"new-session", "-d", "-s", "beta", "-n", "b0", "sleep", "60"},
       {"new-window", "-d", "-t", "=beta:", "-n", "b1", "sleep", "60"},
       {"new-session", "-d", "-s", "_rk-pin-test", "-n", "pin-placeholder", "sleep", "60"},
       {"link-window", "-s", "=alpha:=win0", "-t", "=_rk-pin-test:"},
   }
   ```
2. After running `cmds` (and before calling `SetWindowOptions` and collecting the `want` baseline via `ListWindows`), poll with a bounded timeout (e.g., up to 2 s at 10 ms intervals) until `ListAllWindowsAndPanes(ctx, sock)` reports all 3 sessions (`alpha`, `beta`, `_rk-pin-test`) with 2 windows each, every window has `PaneCommand == "sleep"` and `len(Panes) > 0`, `alpha`'s `win0` (and its linked window in `_rk-pin-test`) has 2 panes, and every pane has `Command == "sleep"`. Fail clearly if the deadline expires before panes finish `exec("sleep")`. This eliminates the post-`fork()` / pre-`execve()` `tmux` → `sleep` window without any blind `time.Sleep`.
3. Retain `g.Activity, w.Activity = "", ""` (for `ActivityThresholdSeconds` boundary safety) and keep `ActivityTimestamp` asserted verbatim — because `sleep 60` writes zero PTY output, `ActivityTimestamp` stays constant across `want`, `subprocess`, and `cmdpipe`, keeping equivalence coverage strict.

### 3. Verification (on `sahil87/tmux` `3.8a-hk1`)

- Run 50 consecutive `-race` iterations against `3.8a-hk1` (`PATH="/home/sahil/.local/share/shll/bin:$PATH"` or whichever `sahil87/tmux` `3.8a-hk1` binary is installed, confirming `tmux -V` prints `3.8a-hk1` and `ResolveBinary` selects it):
  ```bash
  cd app/backend && env -u TMUX -u TMUX_PANE PATH="/home/sahil/.local/share/shll/bin:$PATH" \
    go test -race -count=50 -run TestListAllWindowsAndPanes_Equivalence ./internal/tmux
  ```
- Also stress-test under parallel `-race` load with `SHELL=/bin/bash` (the shell whose heavy rc startup reproduced all three failure modes) on `3.8a-hk1`, plus run `just lint` and `just test-backend-race`.
- Note on production code: `app/backend/internal/tmux/cmdpipe.go` and `app/backend/internal/tmux/tmux.go` are intentionally untouched. The upstream tmux 3.8 `FORMAT_TIME_LIMIT` (100 ms) silent truncation observation is outside H2's scope and can be tracked separately if production hosts ever encounter truncated rows under heavy load (or raised in `sahil87/tmux`).

## Affected Memory

*(None — test-only deflake in `app/backend/internal/tmux/cmdpipe_test.go`; no spec-level or production behavior changes.)*

## Impact

- **Files modified**: `app/backend/internal/tmux/cmdpipe_test.go` only.
- **Shared test helper impact**: `startIsolatedCmdPipeServer` is also called by 5 other tests in `cmdpipe_test.go` and `TestPaneOptionReadAndUnset` in `app/backend/internal/tmux/tmux_test.go`; all audited and compatible with `-f /dev/null` and `"sleep", "60"`.
- **Downstream unblocking**: Satisfies the H2 prerequisite for Wave 2 (`H3` / `[c5bx]`).
- **Backlog hygiene**: Per plan rule #4, `[c5bx]` stays unchecked in `fab/backlog.md` until `H3` merges.

## Open Questions

*(None — all three failure modes were empirically reproduced and verified fixed on `3.8a-hk1`.)*

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Fix is test-only in `app/backend/internal/tmux/cmdpipe_test.go`; no production changes to `cmdpipe.go` or `tmux.go` | Constitution § Test Integrity prohibits modifying production code solely for test infrastructure, and empirical testing confirmed 0/800 failures in `ListAllWindowsAndPanes` (both subprocess and `cmdpipe`) once test panes run `sleep 60` and settle | S:90 R:95 A:95 D:95 |
| 2 | Certain | Add `-f /dev/null` and `"sleep", "60"` to shared `startIsolatedCmdPipeServer` helper as well as all pane-creating `cmds` in `TestListAllWindowsAndPanes_Equivalence` | Audited all 7 callers (6 in `cmdpipe_test.go` + `TestPaneOptionReadAndUnset` in `tmux_test.go`); none depend on an interactive shell or `~/.tmux.conf`, and sibling tests (`pane_status_wedge_test.go`, `pane_target_test.go`) already use `-f /dev/null` + `sleep` | S:80 R:95 A:90 D:85 |
| 3 | Certain | Keep `ActivityTimestamp` compared verbatim in `reflect.DeepEqual` (zeroing only derived `Activity` string) | `sleep 60` emits zero PTY output so `window_activity` never ticks after pane creation; verified 800/800 passes under 16-way parallel `-race` load while preserving stronger equivalence coverage | S:75 R:95 A:90 D:80 |
| 4 | Certain | Leave `[c5bx]` unchecked in `fab/backlog.md` and keep upstream tmux 3.8 `FORMAT_TIME_LIMIT` production hardening out of scope for H2 | Plan § Operator Execution Rules #4 explicitly states `[c5bx]` is marked done when `H3` merges, and H2 Brief scopes this change strictly to diagnosing and deflaking `TestListAllWindowsAndPanes_Equivalence` | S:95 R:95 A:95 D:95 |

4 assumptions (4 certain, 0 confident, 0 tentative, 0 unresolved).
