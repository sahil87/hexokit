# Plan: In-Process MCP Dispatch & Re-Entrant `cmd/xk` Command Factory

**Change**: 261216-zmj6-mcp-in-process-dispatch
**Intake**: `intake.md`

## Requirements

### MCP Transport & Execution

#### R1: `internal/mcp` Runner Abstraction & Context Isolation
`app/backend/internal/mcp` SHALL define a `Runner` interface (`Run(ctx context.Context, argv []string, stdin string, timeout time.Duration) Outcome`) that `Executor` implements unchanged. `Config` SHALL accept an optional `Runner Runner` field; when `Config.Runner == nil`, `mcp.New` MUST default to `Executor{Exe: cfg.Exe}` so all existing subprocess/stub-Exe tests continue passing unchanged. `internal/mcp` SHALL export `WithToolChild(ctx context.Context) context.Context` and `IsToolChild(ctx context.Context) bool` to mark in-process tool-call contexts identically to `RK_MCP_TOOL_CHILD=1`.

- **GIVEN** an `mcp.Config` with `Runner: nil` and `Exe: "/path/to/stub"`
- **WHEN** `mcp.New` constructs a server and handles a `tools/call`
- **THEN** it executes via `Executor{Exe}` as a child process with `RK_MCP_TOOL_CHILD=1` and `TMUX`/`TMUX_PANE` stripped
- **GIVEN** an `mcp.Config` with a custom `Runner`
- **WHEN** `mcp.New` handles a `tools/call`
- **THEN** it invokes `cfg.Runner.Run(ctx, argv, stdin, timeout)` and maps the returned `Outcome` via `MapResult` without spawning any child process
- **GIVEN** a context wrapped with `mcp.WithToolChild(ctx)`
- **WHEN** `mcp.IsToolChild(ctx)` is queried
- **THEN** it returns `true`, and returns `false` for a plain or nil context

#### R2: Re-Entrant `newRootCmd()` Command Factory in `cmd/xk`
`app/backend/cmd/xk/` SHALL replace the package-level `var rootCmd`, all package-level `*cobra.Command` globals, and all package-level flag variables (`commandHost`, `quiet`, and every subcommand's bound flag vars) with constructor functions returning fresh `*cobra.Command` trees whose flags bind to per-command local option structs. Two concurrent calls to `newRootCmd()` MUST share zero mutable Cobra, pflag, or option-struct state. `newRootCmd()` MUST install host dispatch directly on the returned root (never via `cobra.OnInitialize`), MUST replace package-var command-pointer comparisons (`host_dispatch.go`, `run_log.go`, `target_resolve.go`) with command-path checks, and `help_dump.go`, `doctor.go`, `shell_init.go`, `mcp.go`, `serve.go`, and `execute()` MUST use `newRootCmd()` or `cmd.Root()`.

- **GIVEN** two goroutines calling `newRootCmd()` and executing different subcommands with distinct flags concurrently
- **WHEN** run under `go test -race`
- **THEN** zero data races occur and neither invocation observes the other's flag values or stdout/stderr bytes
- **GIVEN** `newRootCmd()` is called
- **WHEN** `mcp.Resolve(newRootCmd(), mcp.Table)` and `buildDump(newRootCmd(), displayVersion())` run
- **THEN** every policy row resolves and the full command tree / help output / flag defaults match the CLI contract identically

#### R3: Zero Subcommand `os.Exit` and Isolated Streams / Buffers / Context
Every subcommand `RunE` reachable from `newRootCmd()` (excluding top-level `execute()` and `serve.go`'s daemon listener exit) MUST NOT call `os.Exit` or `exitRecorded` — `riff.go`, `operator.go`, `tutorial.go`, `shell_init.go`, and `tmux_guard.go` SHALL return typed exit-code errors (`*exitCodeError`, preserving exact exit codes including `riff`'s code `3` and avoiding duplicate stderr printing when already printed). Every MCP-allowlisted subcommand SHALL read stdin via `cmd.InOrStdin()` (updating `mux_send.go` so `muxStdinFn` defaults to `cmd.InOrStdin()` rather than `os.Stdin`), write stdout/stderr via `cmd.OutOrStdout()` / `cmd.ErrOrStderr()`, propagate `cmd.Context()` to downstream `tmux`/`gig`/`fab`/`hop`/`wt`/HTTP calls, and generate process-unique tmux paste buffer names in `mux_send.go` (`rk-send-<pid>-<seq>` via `atomic.Uint64`) so concurrent in-process sends within one PID never collide.

- **GIVEN** an in-process MCP invocation of `riff` or `operator` that fails with a validation or subprocess error
- **WHEN** the verb's `RunE` returns
- **THEN** the error maps to its exact exit code (`2` or `3`) and JSON error envelope without terminating the host process
- **GIVEN** two concurrent in-process `mux send` calls on the same server with different stdin payloads
- **WHEN** executed under `go test -race`
- **THEN** each reads its own `cmd.InOrStdin()` payload and allocates a distinct `rk-send-<pid>-<seq>` buffer name with no cross-talk

#### R4: In-Process MCP Tool-Child Isolation (`--host`, Canonical Targets, and Ambient `$TMUX`/`TMUX_PANE`)
When `mcp.IsToolChild(ctx)` is true (alongside `startedAsMCPToolChild` for subprocess compatibility):
1. `host_dispatch.go` MUST refuse `--host` with exit code `2` (`--host is not available inside an MCP tool call`).
2. `target_resolve.go` MUST refuse non-self canonical tab URLs and host-shorthand targets with exit code `2` before any host lookup or HTTP dial.
3. Every MCP-reachable reader of `tmux.OriginalTMUX` or `os.Getenv("TMUX_PANE")` in `cmd/xk/` (`mux.go`, `cron.go`, `cron_add.go`, `owntab.go`, `tab_new.go`, `tab_url.go`, `operator.go`, `operator_request.go`, `operator_track.go`, `operator_adopt.go`, `riff.go`, `origin.go`) MUST treat both `$TMUX` and `$TMUX_PANE` as empty when `mcp.IsToolChild(ctx)` is true, even when the host daemon runs inside the `rk-daemon` tmux server.

- **GIVEN** a host process where `tmux.OriginalTMUX` and `TMUX_PANE` are non-empty (such as `xk serve` inside `rk-daemon`)
- **WHEN** an in-process MCP tool call runs without `-L` or with `--host` or a non-self canonical tab URL
- **THEN** `--host` and non-self targets fail with exit code `2` and no own-pane/own-server fallback from ambient `$TMUX`/`TMUX_PANE` leaks into the call

#### R5: `inProcessMCPRunner` Wired Into `/mcp` and `xk mcp`
`app/backend/cmd/xk/mcp_runner.go` SHALL implement `inProcessMCPRunner` satisfying `mcp.Runner`. For each call, `Run` MUST derive `ctx, cancel := context.WithTimeout(mcp.WithToolChild(parentCtx), timeout)`, construct a fresh `root := newRootCmd()`, bind `SetArgs(argv)`, `&writeTracker{w: &stdout}` (`SetOut`), `&stderr` (`SetErr`), and `strings.NewReader(stdin)` (`SetIn` — always bound, even when `stdin == ""`, so no verb reads parent `os.Stdin`), execute `root.ExecuteContextC(ctx)` inside a `defer recover()` panic catcher (on panic: append panic message to `stderr` and return `ExitCode: 1`), emit `jsonErrorEnvelope(execCmd, err)` if `err != nil && !out.wrote`, and return `mcp.Outcome` with exact `ExitCode` and `TimedOut` semantics matching `Executor`. Both `cmd/xk/serve.go` (`wireMCP`) and `cmd/xk/mcp.go` (`runMCP`) MUST wire `Runner: inProcessMCPRunner{}` so `/mcp` inherits the daemon's warm `stdioexec.DefaultPool` and persistent `tmux -C` command pipe and neither transport spawns a `hexokit` child process.

- **GIVEN** the daemon serving `/mcp` or `xk mcp` serving stdio
- **WHEN** an MCP client invokes any allowlisted tool
- **THEN** the call executes in-process via `inProcessMCPRunner` with zero `os.Executable()` child spawns and returns the exact `--json` envelope / text / image MCP result
- **GIVEN** a tool execution panics or exceeds its timeout
- **WHEN** `inProcessMCPRunner.Run` returns
- **THEN** a panic is contained (`ExitCode: 1`, panic detail on stderr, host process survives) and a deadline expiry sets `TimedOut: true`

#### R6: Concurrency, Race Safety, and Regression Verification
`app/backend/cmd/xk/` SHALL include `TestMCPConcurrentInProcess` exercising 16+ concurrent in-process MCP tool calls (mixed read/write verbs with distinct flags, arguments, and stdin payloads) under `go test -race`, verifying zero data races, zero flag bleeding, zero stdout/stderr cross-talk, working timeout cancellation, panic containment, and enforced no-own-pane / no-`--host`-pivot isolation. All existing `cmd/xk` unit tests, `mcp_e2e_test.go`, `mcp_restore_e2e_test.go`, `internal/mcp` tests, and `just lint` MUST pass under `-race`.

- **GIVEN** `TestMCPConcurrentInProcess` running 16+ concurrent MCP tool calls across mixed verbs
- **WHEN** executed via `just test-backend-race`
- **THEN** all assertions pass with zero race-detector warnings and `just lint` passes cleanly

#### R7: Spec Documentation Update (`docs/specs/mcp.md`)
`docs/specs/mcp.md` MUST amend Principle 8 (and update the Security mapping and Client `--host` child-boundary paragraphs where they state subprocess-only execution) to specify isolated per-call command trees executed in-process via `newRootCmd()` and `mcp.WithToolChild(ctx)`, while retaining `Executor` subprocess execution as the default fallback when `Config.Runner == nil` for test stubs.

- **GIVEN** `docs/specs/mcp.md`
- **WHEN** inspected after the change
- **THEN** Principle 8 accurately documents in-process isolated per-call command tree execution and the retained subprocess test-stub fallback, with no contradictory "never in-process re-entry" prohibition

### Design Decisions

#### Per-Command Constructor Factories vs. Global Mutex Serialization
**Decision**: Refactor `cmd/xk/` to `newRootCmd()` + per-command option structs so concurrent MCP calls execute genuinely in parallel with isolated Cobra trees.
**Why**: Serializing MCP calls behind a global mutex would head-of-line block every `/mcp` caller behind a 40 s `await` or slow `capture`/`riff`, defeating concurrency for multi-agent fleets while leaving latent global-state races.
**Rejected**: Wrapping `rootCmd.Execute()` in a package-level `sync.Mutex` — serializes all MCP calls (blocked by `await`) and requires brittle manual flag-reset logic across 204 flags.
*Introduced by*: 261216-zmj6-mcp-in-process-dispatch

#### Direct `installHostDispatch(root)` in `newRootCmd()` vs. `cobra.OnInitialize`
**Decision**: Call `installHostDispatch(root)` directly at the end of `newRootCmd()` after all children are registered.
**Why**: `cobra.OnInitialize` mutates Cobra's package-level `initializers` slice on every call, which would leak closures on every MCP tool call and trigger data races under concurrent execution.
**Rejected**: Retaining `cobra.OnInitialize(sync.OnceFunc(...))` — runs only once for the first root and leaves every subsequent `newRootCmd()` tree unwrapped.
*Introduced by*: 261216-zmj6-mcp-in-process-dispatch

#### Context-Based `mcp.WithToolChild(ctx)` Alongside `RK_MCP_TOOL_CHILD=1`
**Decision**: Carry MCP child isolation in `context.Context` via `mcp.WithToolChild` / `mcp.IsToolChild`, checked alongside `startedAsMCPToolChild`.
**Why**: `xk serve` runs inside the `rk-daemon` tmux server with non-empty `tmux.OriginalTMUX` and `TMUX_PANE` in process memory; mutating process-wide `os.Setenv`/`os.Unsetenv` per call is unsafe under concurrency. Context propagation isolates each call cleanly while preserving subprocess `RK_MCP_TOOL_CHILD=1` parity for `Executor`.
**Rejected**: Scrubbing process env vars at daemon startup or mutating env per call — breaks daemon tmux awareness and races across concurrent goroutines.
*Introduced by*: 261216-zmj6-mcp-in-process-dispatch

### Non-Goals

- Changing any CLI flag names, defaults, help text, exit codes, human output, or `--json` envelope shapes.
- Changing any MCP tool names, schemas, annotations, or policy rows in `internal/mcp/policy.go`.
- Modifying `internal/stdioexec` (P1), `internal/tmux` command pipe (P2), `cmd/xk/agent_hook.go` batching (P3), or custom tmux capability probing (P5).

## Tasks

### Phase 1: `internal/mcp` Runner Interface & Context Isolation

- [x] T001 Add `Runner` interface, `WithToolChild(ctx)`/`IsToolChild(ctx)` helpers, and `Config.Runner` field (defaulting to `Executor{Exe: cfg.Exe}` when nil) in `app/backend/internal/mcp/exec.go` and `app/backend/internal/mcp/server.go`, with unit tests in `app/backend/internal/mcp/exec_test.go` and `app/backend/internal/mcp/server_test.go` <!-- R1 -->

### Phase 2: Refactor `cmd/xk/` Command Families to Re-Entrant Constructors

- [x] T002 Refactor root and plumbing commands (`app/backend/cmd/xk/root.go`, `output.go`, `host_dispatch.go`, `run_log.go`, `target_resolve.go`, `help_dump.go`, `doctor.go`, `shell_init.go`, `mcp.go`, `mcp_tools.go`, `mcp_call.go`, `serve.go`, `status.go`, `url.go`, `ports.go`, `skill.go`, `notify.go`, `present.go`, `browse.go`, `role.go`, `tutorial.go`, `upgrade.go`, `initconf.go`, `reaper.go`, `tmux_guard.go`, `gig_context.go`, `conductor.go`, `hosts.go`, `openai_mcp.go`, `code_server.go`, `desktop.go`) to constructor factories with per-command local option structs, removing package-level `*Cmd`/flag vars, calling `installHostDispatch(root)` directly in `newRootCmd()`, and replacing pointer comparisons with command-path checks <!-- R2 -->
- [x] T003 [P] Refactor `mux` and `snapshot` command families (`app/backend/cmd/xk/mux.go`, `mux_adopt.go`, `mux_await.go`, `mux_capture.go`, `mux_inventory.go`, `mux_kill.go`, `mux_new.go`, `mux_panes.go`, `mux_process.go`, `mux_send.go`, `mux_sessions.go`, `snapshot.go`) to constructor factories with per-command local option structs <!-- R2 -->
- [x] T004 [P] Refactor `tab`, `board`, `code`, and `riff` command families (`app/backend/cmd/xk/tab.go`, `tab_code.go`, `tab_color.go`, `tab_flair.go`, `tab_layout.go`, `tab_mark.go`, `tab_new.go`, `tab_note.go`, `tab_owner.go`, `tab_show.go`, `tab_url.go`, `tab_wake.go`, `tab_web.go`, `board.go`, `code.go`, `riff.go`) to constructor factories with per-command local option structs <!-- R2 -->
- [x] T005 [P] Refactor `cron`, `operator`, `gui`, `daemon`, and `agent` command families (`app/backend/cmd/xk/cron.go`, `cron_add.go`, `cron_edit.go`, `cron_list.go`, `cron_mut.go`, `cron_tick.go`, `operator.go`, `operator_adopt.go`, `operator_autopilot.go`, `operator_autopilot_admin.go`, `operator_brief.go`, `operator_check.go`, `operator_hooks.go`, `operator_request.go`, `operator_run_exec.go`, `operator_track.go`, `operator_wake.go`, `gui.go`, `gui_clip.go`, `gui_exec.go`, `gui_input.go`, `gui_launch.go`, `gui_open.go`, `gui_resize.go`, `gui_shot.go`, `gui_supervise.go`, `gui_wait.go`, `gui_window.go`, `gui_wm.go`, `daemon.go`, `daemon_autostart.go`, `daemon_restart.go`, `daemon_run.go`, `daemon_start.go`, `daemon_status.go`, `daemon_stop.go`, `agent.go`, `agent_hook.go`, `agent_setup.go`, `agent_teardown.go`) to constructor factories with per-command local option structs <!-- R2 -->

### Phase 3: Subcommand Safety, MCP Isolation & In-Process Runner Wiring

- [x] T006 Remove all `exitRecorded` / `os.Exit` calls reachable from subcommand `RunE` (`app/backend/cmd/xk/riff.go`, `operator.go`, `tutorial.go`, `shell_init.go`, `tmux_guard.go`), returning typed exit-code errors cleanly while preserving stderr formatting and exact exit codes; update `app/backend/cmd/xk/mux_send.go` to default stdin to `cmd.InOrStdin()` and generate unique atomic buffer names (`rk-send-<pid>-<seq>`) and verify `cmd.Context()` propagation across all MCP-allowlisted verbs <!-- R3 -->
- [x] T007 Thread `mcp.IsToolChild(ctx)` isolation through `app/backend/cmd/xk/host_dispatch.go`, `target_resolve.go`, `mux.go`, `cron.go`, `cron_add.go`, `owntab.go`, `tab_new.go`, `tab_url.go`, `operator.go`, `operator_request.go`, `operator_track.go`, `operator_adopt.go`, `riff.go`, and `origin.go` so in-process MCP calls refuse `--host` / non-self targets and ignore ambient `$TMUX` / `$TMUX_PANE` <!-- R4 -->
- [x] T008 Implement `inProcessMCPRunner` in `app/backend/cmd/xk/mcp_runner.go` (fresh `newRootCmd()`, `mcp.WithToolChild(ctx)` + timeout, isolated stdin/stdout/stderr buffers, panic recovery, `jsonErrorEnvelope` parity, `Outcome` mapping) and wire `Runner: inProcessMCPRunner{}` in both `app/backend/cmd/xk/serve.go` (`wireMCP`) and `app/backend/cmd/xk/mcp.go` (`runMCP`) <!-- R5 -->

### Phase 4: Test Migration, Concurrency Verification & Spec Update

- [x] T009 Migrate `app/backend/cmd/xk/*_test.go` references from removed package-level `rootCmd` / `*Cmd` / flag globals to `newRootCmd()` and per-command constructors so the entire `cmd/xk` test suite compiles and runs cleanly with isolated command trees <!-- R2 -->
- [x] T010 Add `TestMCPConcurrentInProcess` (and targeted isolation/timeout/panic tests) in `app/backend/cmd/xk/mcp_runner_test.go` exercising 16+ concurrent MCP tool calls across mixed read/write verbs under `-race` <!-- R6 -->
- [x] T011 Update `docs/specs/mcp.md` Principle 8, Security mapping, and Client child-boundary prose to reflect in-process isolated per-call command tree execution with retained `Executor` test-stub fallback <!-- R7 -->
- [x] T012 Run `just lint` and `just test-backend-race` (and fix any lint/race/test regressions until green) <!-- R6 -->

## Execution Order

- T001 blocks T007 and T008.
- T002–T005 form the `cmd/xk` factory refactor (T003, T004, T005 can be implemented in any order alongside T002; `root.go` wires all family constructors together in T002).
- T006 and T007 depend on T002–T005 (and T001 for T007).
- T008 depends on T001, T002–T005, T006, T007.
- T009 and T010 depend on T002–T008; T012 runs after T009–T011.

## Acceptance

### Functional Completeness

- [x] A-001 R1: `internal/mcp` exports `Runner`, `WithToolChild`, `IsToolChild`, and `Config.Runner` defaulting to `Executor{Exe: cfg.Exe}` when nil, and all existing `internal/mcp` tests pass unchanged
- [x] A-002 R2: `app/backend/cmd/xk/` constructs the entire CLI tree via `newRootCmd()` and per-command constructors with zero package-level `*cobra.Command` or Cobra-bound flag variables remaining in non-test files, and `installHostDispatch(root)` runs directly in `newRootCmd()` (no `cobra.OnInitialize`)
- [x] A-003 R3: Zero `os.Exit` or `exitRecorded` calls are reachable from any subcommand `RunE` (`riff`, `operator`, `tutorial`, `shell_init`, `tmux_guard` return exit-code errors), `mux_send` defaults stdin to `cmd.InOrStdin()` with atomic unique buffer names, and MCP verbs propagate `cmd.Context()`
- [x] A-004 R4: `mcp.IsToolChild(ctx)` blocks `--host` and non-self canonical/shorthand targets with exit 2 and suppresses ambient `tmux.OriginalTMUX` and `TMUX_PANE` across all MCP-reachable `cmd/xk` readers
- [x] A-005 R5: `cmd/xk/mcp_runner.go` implements `inProcessMCPRunner` with timeout, panic recovery, isolated stdin/stdout/stderr, and `--json` error envelope parity, and both `cmd/xk/serve.go` (`wireMCP`) and `cmd/xk/mcp.go` (`runMCP`) wire `Runner: inProcessMCPRunner{}`
- [x] A-006 R7: `docs/specs/mcp.md` Principle 8 (and child-boundary / Security mapping references) accurately reflects isolated per-call in-process execution with retained `Executor` subprocess fallback for test stubs

### Behavioral Correctness

- [x] A-007 R2: `mcp.Resolve(newRootCmd(), mcp.Table)`, `xk help-dump`, `xk doctor`, and `xk shell-init` produce exact expected command trees and outputs with no regressions
- [x] A-008 R5: Existing `mcp_e2e_test.go` and `mcp_restore_e2e_test.go` pass end-to-end against the built `hexokit` binary running tool calls in-process

### Scenario Coverage

- [x] A-009 R6: `TestMCPConcurrentInProcess` runs 16+ concurrent mixed read/write MCP tool calls under `go test -race` verifying zero data races, zero flag bleeding, and zero stdout/stderr cross-talk
- [x] A-010 R6: `just lint` and `just test-backend-race` pass with zero failures and zero race warnings

### Edge Cases & Error Handling

- [x] A-011 R5: `inProcessMCPRunner` recovers a panicking handler cleanly (returning `ExitCode: 1` with panic message on stderr without crashing the host) and reports `TimedOut: true` when the call deadline expires
- [x] A-012 R4: An in-process MCP call invoked while `TMUX_PANE` and `tmux.OriginalTMUX` are populated in the process never falls back to the host's own pane/server and rejects `--host` with exit 2

### Code Quality

- [x] A-013 Pattern consistency: New constructors and option structs follow the existing `newWhoamiCmd`/`newTailscaleCmd`/`newContextCmd` conventions in `app/backend/cmd/xk/`
- [x] A-014 No unnecessary duplication: Shared error, sink, and target-resolution helpers are reused rather than duplicated across constructors
- [x] A-015 Constitution I & Process Execution: All remaining subprocess invocations continue to use `exec.CommandContext` with explicit argument slices and bounded timeouts (no shell strings)
- [x] A-016 Comment hygiene: Added comments state invariants and non-obvious "why" only — no line-by-line narration, change IDs, or PR numbers

### Security

- [x] A-017 R4: MCP tool arguments cannot pivot to another host via `--host` or non-self canonical URLs and cannot hijack the daemon's own tmux pane/server via inherited `TMUX`/`TMUX_PANE`

## Notes

- Check items as you review: `- [x]`
- All acceptance items must pass before `/fab-continue` (hydrate)
- If an item is not applicable, mark checked and prefix with **N/A**: `- [x] A-NNN **N/A**: {reason}`

## Deletion Candidates

- `app/backend/cmd/xk/serve.go:728` & `app/backend/cmd/xk/mcp.go:40-48` (`os.Executable()` / `mcp.Config.Exe`) — redundant in production callers now that both wire `Runner: inProcessMCPRunner{}` and never construct `mcp.Executor`
- `app/backend/cmd/xk/mcp_runner_test.go:464` (`var _ = errors.New` and `"errors"` import) — unused placeholder with no effect
- `app/backend/cmd/xk/code.go:266`, `tab_web.go:214`, `gui.go:389`, `operator_track.go:433` (`codeContext`, `tabContext`, `guiCmdCtx`, `operatorTrackContext`) — identical nil-safe `cmd.Context()` wrappers duplicating `cmdContext` (`tailscale.go:678`)

## Deferred Findings

- should-fix — `app/backend/cmd/xk/mux.go:134` (`muxServerFlagValue`, `cronServerFlagValue` in `cron.go:70`, `tabServerFlagValue` in `tab.go:73`) — three identical 7-line helpers reading `cmd.Flags().GetString("server")` in `package main`; consolidate into one shared `serverFlagValue(cmd)` helper
- should-fix — `app/backend/cmd/xk/serve.go:334-662` — extracting `runServe` out of the `cobra.Command` literal left its body double-indented; run `gofmt -w app/backend/cmd/xk/serve.go`

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Refactor all of `cmd/xk/` to `newRootCmd()` + per-command option structs and run MCP in-process via `mcp.Runner` | Locked in plan doc (`Decisions Already Taken` & `P4` spec) and `intake.md` | S:95 R:75 A:90 D:95 |
| 2 | Certain | Default `mcp.Config.Runner` to `Executor{Exe: cfg.Exe}` when nil | Preserves all existing stub-Exe tests in `internal/mcp/` unchanged | S:95 R:95 A:95 D:95 |
| 3 | Certain | Suppress ambient `tmux.OriginalTMUX` and `TMUX_PANE` when `mcp.IsToolChild(ctx)` is true | Daemon runs inside `rk-daemon` tmux server with both set; parity with `withoutTmuxEnv` requires context-scoped suppression | S:90 R:85 A:90 D:90 |
| 4 | Certain | Convert `exitRecorded` calls in subcommands (`riff`, `operator`, `tutorial`, `shell_init`, `tmux_guard`) to return typed exit-code errors | Prevents in-process subcommand failures from calling `os.Exit` and crashing the daemon | S:90 R:85 A:90 D:95 |
| 5 | Certain | Use `atomic.Uint64` suffix in `muxBufferNameFn` and default `mux_send` stdin to `cmd.InOrStdin()` | Prevents concurrent same-PID buffer collision and `os.Stdin` sharing under in-process MCP | S:85 R:90 A:90 D:90 |

5 assumptions (5 certain, 0 confident, 0 tentative).
