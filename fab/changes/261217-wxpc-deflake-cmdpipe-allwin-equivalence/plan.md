# Plan: Deflake TestListAllWindowsAndPanes_Equivalence on sahil87/tmux

**Change**: 261217-wxpc-deflake-cmdpipe-allwin-equivalence
**Intake**: `intake.md`

## Requirements

### Testing: Isolated tmux Server & Equivalence Test Determinism

#### R1: Deterministic Isolated Test Server Startup
`startIsolatedCmdPipeServer` in `app/backend/internal/tmux/cmdpipe_test.go` SHALL launch its throwaway `rk-test-*` tmux server with `-f /dev/null` and direct pane command `sleep 60` (`"sleep", "60"`), so neither the host's ambient `~/.tmux.conf` nor the ambient `$SHELL` startup scripts execute in test panes.

- **GIVEN** a developer host or CI runner with an arbitrary `$SHELL` (e.g., `bash` with `/etc/bash_completion`, or `zsh` with `.zshrc`) and/or a custom `~/.tmux.conf`
- **WHEN** `startIsolatedCmdPipeServer(t, role)` starts an isolated `rk-test-*` tmux server
- **THEN** the server starts with `-f /dev/null` and initial session `alpha` window `win0` executing `sleep 60` directly
- **AND** all existing callers of `startIsolatedCmdPipeServer` (`cmdpipe_test.go` and `TestPaneOptionReadAndUnset` in `tmux_test.go`) continue to pass without modification

#### R2: Deterministic Panes and Startup Settling in Equivalence Test
`TestListAllWindowsAndPanes_Equivalence` in `app/backend/internal/tmux/cmdpipe_test.go` SHALL pass `"sleep", "60"` to every pane-creating command (`new-window`, `split-window`, `new-session`) and SHALL wait (via a bounded poll with a clear failure on deadline expiry, never a fixed `time.Sleep`) until all 3 sessions (`alpha`, `beta`, `_rk-pin-test`) report expected window and pane counts and every window and pane reports `Command == "sleep"` before capturing the `ListWindows` baseline.

- **GIVEN** an isolated `sahil87/tmux` `3.8a-hk1` (or stock `3.8a`/`3.6`) server with 3 sessions (`alpha`, `beta`, `_rk-pin-test`), 6 windows including a linked 2-pane window `@0`, and window options on `alpha:win0`
- **WHEN** `TestListAllWindowsAndPanes_Equivalence` creates the windows and panes and waits for pane command settling before collecting `ListWindows` baseline and invoking `ListAllWindowsAndPanes` over both `subprocess` and `cmdpipe`
- **THEN** every pane runs silent `sleep 60`, eliminating shell-rc `PaneCommand` churn, `ActivityTimestamp` ticks, and `/proc/<pgrp>/cmdline` contention that triggers tmux 3.8 `FORMAT_TIME_LIMIT` truncation
- **AND** `ListAllWindowsAndPanes` matches `ListWindows` across all fields (with only wall-clock-derived `Activity` zeroed, preserving `ActivityTimestamp`, `Color`, `Note`, `PaneCommand`, and `Panes` assertions) for both `subprocess` and `cmdpipe`

#### R3: Zero Flakes on `sahil87/tmux` `3.8a-hk1` Without Production Test Workarounds
Production code in `app/backend/internal/tmux/cmdpipe.go` and `app/backend/internal/tmux/tmux.go` MUST remain unchanged (Constitution § Test Integrity), and `TestListAllWindowsAndPanes_Equivalence` MUST pass 50 consecutive `-race` runs on `sahil87/tmux` `3.8a-hk1` as well as parallel `-race` stress under `SHELL=/bin/bash`.

- **GIVEN** `sahil87/tmux` `3.8a-hk1` is first on `PATH` and `TMUX` / `TMUX_PANE` are unset
- **WHEN** `go test -race -count=50 -run TestListAllWindowsAndPanes_Equivalence ./internal/tmux` runs inside `app/backend`
- **THEN** all 50 consecutive iterations pass with zero failures
- **AND** `just lint` and `just test-backend-race` pass cleanly

### Non-Goals

- Modifying production `windowListFormat()`, `paneFormat`, `parseWindows`, `parsePanes`, or `cmdpipe.go` — empirical testing confirmed zero production defects on settled panes; any future production guard for tmux 3.8 `FORMAT_TIME_LIMIT` is separate work.
- Pinning CI/justfile recipes to `sahil87/tmux` or marking `[c5bx]` done in `fab/backlog.md` — owned by Wave 2 (`H3`).

## Tasks

### Phase 1: Core Implementation

- [x] T001 Update `startIsolatedCmdPipeServer` in `app/backend/internal/tmux/cmdpipe_test.go` to pass `"-f", "/dev/null"` and `"sleep", "60"` when starting the throwaway `rk-test-*` tmux server <!-- R1 -->
- [x] T002 Update `TestListAllWindowsAndPanes_Equivalence` in `app/backend/internal/tmux/cmdpipe_test.go` to pass `"sleep", "60"` to all 5 pane-creating setup commands and add a bounded settling poll (`waitForEquivalencePanesSettled` or inline bounded helper, up to 2 s) confirming all 3 sessions, window/pane counts, and `sleep` commands before setting options and capturing the `ListWindows` baseline <!-- R2 -->

### Phase 2: Verification

- [x] T003 Verify `app/backend/internal/tmux/cmdpipe_test.go` with 50 consecutive `-race` runs of `TestListAllWindowsAndPanes_Equivalence` on `sahil87/tmux` `3.8a-hk1`, parallel `-race` stress with `SHELL=/bin/bash`, `just lint`, and `just test-backend-race` <!-- R1, R2, R3 -->

## Acceptance

### Functional Completeness

- [x] A-001 R1: `startIsolatedCmdPipeServer` in `app/backend/internal/tmux/cmdpipe_test.go` passes `"-f", "/dev/null"` and `"sleep", "60"` to `new-session`, and all callers (`cmdpipe_test.go` and `TestPaneOptionReadAndUnset` in `tmux_test.go`) pass. *(Verified: `cmdpipe_test.go:254`; all 7 callers pass under `-race` on `sahil87/tmux` `3.8a-hk1` and full `just test-backend-race`.)*
- [x] A-002 R2: All pane-creating setup commands in `TestListAllWindowsAndPanes_Equivalence` pass `"sleep", "60"`, and a bounded poll verifies all 3 sessions, expected window/pane counts, and `"sleep"` commands before capturing the `ListWindows` baseline. *(Verified: `cmdpipe_test.go:320-338`, `waitForPanesCommand` / `panesCommandSettled` at `cmdpipe_test.go:266-308`.)*
- [x] A-003 R3: No production files (`cmdpipe.go`, `tmux.go`, etc.) are modified, and `fab/backlog.md` `[c5bx]` remains unchecked. *(Verified: `git diff --name-only` touches only `cmdpipe_test.go` and change artifacts; `fab/backlog.md:61` has `- [ ] [c5bx]`.)*

### Scenario Coverage

- [x] A-004 R3: `env -u TMUX -u TMUX_PANE` 50 consecutive `-race` runs of `TestListAllWindowsAndPanes_Equivalence` pass 50/50 against `sahil87/tmux` `3.8a-hk1` (`PATH` with `3.8a-hk1` first), including under `SHELL=/bin/bash`. *(Verified: 50/50 in 3.816s plus 8×10 parallel `-race` stress runs under `SHELL=/bin/bash` on `/home/sahil/.local/share/shll/bin/tmux` `3.8a-hk1`.)*
- [x] A-005 R2: Both `subprocess` and `cmdpipe` subtests in `TestListAllWindowsAndPanes_Equivalence` continue to assert full `WindowInfo` equivalence (including `ActivityTimestamp`, `Color`, `Note`, `PaneCommand`, and `Panes`) and 2-pane deduplication on the linked window in `_rk-pin-test`. *(Verified: `cmdpipe_test.go:361-405`.)*

### Edge Cases & Error Handling

- [x] A-006 R2: The bounded settling poll fails the test cleanly via `t.Fatalf` with diagnostic details if panes do not reach `"sleep"` within the deadline (no infinite loop, no fixed `time.Sleep` reliance). *(Verified: `cmdpipe_test.go:266-285`, 2 s deadline + `ctx.Done()` select + `t.Fatalf` with `cmd`, `lastErr`/`ctx.Err()`, and `last`.)*

### Code Quality

- [x] A-007 Pattern consistency: Changes in `app/backend/internal/tmux/cmdpipe_test.go` match sibling test conventions (`pane_status_wedge_test.go`, `pane_target_test.go`) with focused helper code and concise comments explaining the "why" without narration. *(Verified against `pane_status_wedge_test.go:154` and `pane_target_test.go:575`.)*
- [x] A-008 Go lint and race suite: `just lint` and `just test-backend-race` pass with zero warnings or failures. *(Verified: `just lint` -> 0 issues; `just test-backend-race` -> 71/71 packages pass.)*

## Notes

- Check items as you review: `- [x]`
- All acceptance items must pass before `/fab-continue` (hydrate)
- If an item is not applicable, mark checked and prefix with **N/A**: `- [x] A-NNN **N/A**: {reason}`

## Deletion Candidates

None — this change hardens existing test fixtures and adds a startup settling wait without making existing code redundant.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Use 2 s bounded poll at 10 ms intervals for pane command settling in `TestListAllWindowsAndPanes_Equivalence` | Matches the 10 s test context budget while failing fast with clear diagnostics if `exec("sleep")` ever stalls; avoids brittle fixed sleeps | S:85 R:95 A:95 D:90 |
| 2 | Certain | Keep `startIsolatedCmdPipeServer` signature unchanged (`(t *testing.T, role string) string`) | All 7 callers work identically with `-f /dev/null` and `"sleep", "60"`, so no caller edits are needed | S:90 R:95 A:95 D:95 |

2 assumptions (2 certain, 0 confident, 0 tentative).
