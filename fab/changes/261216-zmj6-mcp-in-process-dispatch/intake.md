# Intake: In-Process MCP Dispatch & Re-Entrant `cmd/xk` Command Factory

**Change**: 261216-zmj6-mcp-in-process-dispatch
**Created**: 2026-12-16

## Origin

> Execute step P4 (Refactor cmd/xk/ to newRootCmd() factory + wire in-process MCP dispatch in internal/mcp + update docs/specs/mcp.md) of the plan at /home/sahil/code/sahil87/hexokit/fab/plans/sahil/26-12-16-zero-overhead-ipc-and-custom-tmux.md. Read the whole plan first (Decisions, Rules, and P4 Spec bind you), then implement only P4.

Step **P4** of Wave 4 in `fab/plans/sahil/26-12-16-zero-overhead-ipc-and-custom-tmux.md` (serialized in `hexokit` after P1 `261216-nks6-stdioexec-ndjson-worker-pool`, P2 `261216-4bjr-tmux-global-queries-and-cmd-pipe`, and P3 `261216-393a-agent-hook-batch-and-daemon-chatstats`). All design decisions are locked in the plan doc.

## Why

1. **Self-exec on every `/mcp` tool call breaks the zero-overhead IPC stack.** Today `internal/mcp/exec.go` runs every MCP tool call by spawning `os.Executable()` (`hexokit` forking a cold `hexokit` child) via `exec.CommandContext` because `cmd/xk/` declares ~146 package-level `*cobra.Command` globals and ~204 package-level flag variables.
2. **Cold children throw away all daemon IPC pools.** A forked `hexokit` child process cannot inherit the daemon's warm `stdioexec.DefaultPool` (`gig`/`fab`/`hop`/`wt` persistent `--stdio` NDJSON workers from P1) or its persistent per-server `tmux -C` command pipe (from P2). Every MCP tool call therefore pays a cold Go binary fork **plus** cold `tmux` / `gig` / `fab` / `hop` / `wt` forks all the way down.
3. **Why in-process re-entrant command factories instead of bypassing verbs.** Principle 1 of `docs/specs/mcp.md` (*The CLI is the single contract*) remains inviolable: every MCP tool still executes exactly one `xk` verb through Cobra argument parsing, validation, and `--json` envelope formatting. Refactoring `cmd/xk/` to a re-entrant `newRootCmd()` factory (matching the existing `newWhoamiCmd()`, `newTailscaleCmd()`, `newTelemetryCmd()`, `newContextCmd()`, and `newShellInitCmd()` pattern already in `cmd/xk/`) makes concurrent in-process execution race-free while preserving the exact CLI contract, subprocess fallback for stub-Exe tests, and strict MCP isolation.

## What Changes

### 1. Re-entrant `newRootCmd()` factory in `app/backend/cmd/xk/`

- Replace the package-level `var rootCmd`, the ~146 package-level `var ...Cmd = &cobra.Command` globals, and the ~204 package-level flag variables (`commandHost`, `quiet`, and every subcommand's bound flag vars) across `app/backend/cmd/xk/*.go` with constructor functions returning fresh `*cobra.Command` trees whose flags bind to local per-command option structs (matching the existing `newWhoamiCmd()`, `newTailscaleCmd()`, `newTelemetryCmd()`, `newContextCmd()`, and `newShellInitCmd()` idiom).
- `newRootCmd()` MUST:
  - Build a completely fresh root `*cobra.Command` and attach all child command trees freshly (so two concurrent `newRootCmd()` instances share zero mutable Cobra/pflag/option-struct state).
  - Bind `--quiet`/`-q` and `--host` to root-local option variables rather than package globals (`output.go`'s `newSink(cmd)` reads `--quiet` from `cmd.Flags()`, with no mutable package-level `quiet` written during flag parsing).
  - Set `root.SetFlagErrorFunc(...)`, wrap direct children's `Args` with `usageArgs`, and call `installHostDispatch(root)` **directly** at the end of `newRootCmd()` — NEVER via `cobra.OnInitialize(...)` (which mutates Cobra's package-level `initializers` slice and would leak closures and race under concurrent calls).
  - Replace all pointer-identity comparisons against package-level `*Cmd` globals with command-path / name checks:
    - `host_dispatch.go`: `installHostDispatch` skips `mcp tools`, `mcp call`, `agent hook`, `agent-hook`, `tmux-guard` by command path; `noHostTool` checks `cmd.Parent() == nil || cmd.CommandPath() == cmd.Root().Name()+" serve"` and uses `cmd.Root().Name()`.
    - `run_log.go`: `skipRunLog` matches `agent hook`, `agent-hook`, `gig-context` by command path.
    - `target_resolve.go`: use `cmd.Root().Name()` instead of `rootCmd.Name()`.
    - `help_dump.go`, `doctor.go`, `shell_init.go`, `mcp.go`: use `cmd.Root()` or `newRootCmd()`.
- `execute()` in `cmd/xk/root.go` constructs `root := newRootCmd()`, attaches `runLogTee` to it, executes `root.ExecuteC()`, writes `jsonErrorEnvelope` if needed, records run log, and calls `os.Exit(exitCode(err))` once at the top level.

### 2. Zero `os.Exit` / `exitRecorded` inside subcommand `RunE` & clean stream / concurrency hygiene

- Remove all `exitRecorded(...)` / `os.Exit(...)` calls reachable from subcommand `RunE` handlers so a failing verb can NEVER terminate the daemon or `xk mcp` process:
  - Audit and convert `riff.go:280`, `operator.go:286`, `tutorial.go:136`, `shell_init.go:197`, and `tmux_guard.go:617` to return typed exit-code errors (`*exitCodeError`, with an already-printed wrapper if needed so Cobra does not double-print stderr, while `exitCode(err)` returns the exact code including `riff`'s code `3`).
  - Keep `serve.go:618` (daemon top-level fatal listen/supervisor path — `serve` is a never-tool) and `root.go`'s `execute()` top-level exit untouched.
- Ensure every MCP-allowlisted subcommand (`internal/mcp/policy.go`'s 35 tool rows) uses isolated per-command streams and context:
  - **Stdin**: Update `cmd/xk/mux_send.go` so `runMuxSend` reads from `cmd.InOrStdin()` by default (keeping `muxStdinFn` as an optional non-nil test override seam, nil by default, or reading `cmd.InOrStdin()` unless overridden) so concurrent `send`/`answer` MCP calls never touch process `os.Stdin`.
  - **Stdout / Stderr**: All MCP verbs write exclusively through `cmd.OutOrStdout()` / `cmd.ErrOrStderr()` (via `outputSink` / `newSink(cmd)`).
  - **Context propagation**: Every MCP-allowlisted verb derives its working context from `cmd.Context()` (falling back to `context.Background()` only when `cmd.Context() == nil`) so the 45 s MCP timeout cancels downstream `tmux`, `gig`, `fab`, `hop`, `wt`, and HTTP calls.
  - **Concurrent buffer names in `mux_send.go`**: Replace `fmt.Sprintf("rk-send-%d", os.Getpid())` in `muxBufferNameFn` with a process-unique monotonic sequence (`fmt.Sprintf("rk-send-%d-%d", os.Getpid(), muxBufferSeq.Add(1))`) so concurrent in-process `mux send` calls within the same daemon PID never collide on tmux buffer names.

### 3. Context-based MCP tool-child isolation (`mcp.WithToolChild` / `mcp.IsToolChild`)

- Add `WithToolChild(ctx context.Context) context.Context` and `IsToolChild(ctx context.Context) bool` to `app/backend/internal/mcp/` (e.g., in `exec.go`).
- Under subprocess execution (`Executor`), the child inherits `RK_MCP_TOOL_CHILD=1` and stripped `TMUX`/`TMUX_PANE`. Under in-process execution inside `xk serve` (which itself runs inside the `rk-daemon` tmux server with non-empty `tmux.OriginalTMUX` and `os.Getenv("TMUX_PANE")`) or `xk mcp` (which may be invoked from inside tmux), `mcp.IsToolChild(ctx)` MUST provide identical isolation:
  - **`host_dispatch.go`**: Refuse `--host` when `startedAsMCPToolChild || mcp.IsToolChild(cmd.Context())` with the exact same exit-2 usage error (`--host is not available inside an MCP tool call`).
  - **`target_resolve.go`**: Refuse non-self canonical tab URLs and host-shorthand targets when `startedAsMCPToolChild || mcp.IsToolChild(ctx)` (preserving exact exit-2 refusal).
  - **Suppress ambient `$TMUX` / `$TMUX_PANE` when `mcp.IsToolChild(ctx)` is true** across every MCP-reachable reader in `cmd/xk/`:
    - `mux.go` (`resolveMuxServer` / `muxOriginalTMUXFn` → treat as empty when `mcp.IsToolChild(ctx)`).
    - `cron.go` (`resolveCronServer` / `cronOriginalTMUXFn`) and `cron_add.go` (`cronTmuxPaneFn`).
    - `owntab.go` (`callerContext` / `ownWindowID` — treat `$TMUX` and `$TMUX_PANE` as empty when `mcp.IsToolChild(ctx)`).
    - `tab_new.go` (`os.Getenv("TMUX_PANE")`), `tab_url.go` (`os.Getenv("TMUX_PANE")`).
    - `operator.go`, `operator_request.go`, `operator_track.go`, `operator_adopt.go` (`operatorOriginalTMUXFn`).
    - `riff.go` (`tmux.OriginalTMUX`).
    - `origin.go` (`resolveOrigin`: skip rung-2 `coveredOrigin(tmuxSocketArgs(originOriginalTMUXFn()))` when `mcp.IsToolChild(ctx)` so in-process MCP calls resolve the daemon origin identically to a `withoutTmuxEnv` child).
  - `internal/tmux` already scrubs `TMUX`/`TMUX_PANE` for child processes via `RunOpts`.

### 4. `mcp.Runner` interface & `inProcessMCPRunner` wiring

- In `app/backend/internal/mcp/exec.go` and `server.go`:
  - Define:
    ```go
    type Runner interface {
        Run(ctx context.Context, argv []string, stdin string, timeout time.Duration) Outcome
    }
    ```
  - `Executor` satisfies `Runner` with its existing `Run` method unchanged.
  - Add optional `Runner Runner` field to `mcp.Config`. In `mcp.New(cfg)`: if `cfg.Runner != nil`, use `cfg.Runner`; otherwise default to `Executor{Exe: cfg.Exe}` (so all existing stub-Exe unit tests in `internal/mcp/*_test.go` keep passing unchanged!).
  - Replace `s.executor Executor` on `mcp.Server` with `s.runner Runner`.
- Create `app/backend/cmd/xk/mcp_runner.go` implementing `inProcessMCPRunner`:
  - Satisfies `mcp.Runner`:
    ```go
    type inProcessMCPRunner struct{}

    func (inProcessMCPRunner) Run(parentCtx context.Context, argv []string, stdin string, timeout time.Duration) mcp.Outcome
    ```
  - Creates `ctx, cancel := context.WithTimeout(mcp.WithToolChild(parentCtx), timeout); defer cancel()`.
  - Instantiates a fresh `root := newRootCmd()`, sets `root.SetArgs(argv)`, binds `&writeTracker{w: &stdout}` via `root.SetOut(...)`, `&stderr` via `root.SetErr(...)`, and `strings.NewReader(stdin)` via `root.SetIn(...)` (when `stdin != ""`, else empty `strings.NewReader("")` so a verb never accidentally reads parent `os.Stdin`).
  - Runs `execCmd, err := root.ExecuteContextC(ctx)` inside a `defer recover()` panic catcher (on panic: writes panic diagnostic to `stderr`, sets `ExitCode = 1`, never crashes the daemon).
  - Replicates `execute()`'s central `--json` failure envelope behavior: if `err != nil && !out.wrote`, calls `jsonErrorEnvelope(execCmd, err)`.
  - Note on Cobra stderr output: Cobra writes `"Error: " + err.Error() + "\n"` to `cmd.ErrOrStderr()` when `SilenceErrors` is false, matching subprocess behavior; if `SilenceErrors` is true, errors still map via `exitCode(err)` and stdout carries any envelope written by the verb or `jsonErrorEnvelope`.
  - Sets `Outcome{Stdout: stdout.Bytes(), Stderr: stderr.Bytes(), ExitCode: exitCode(err), TimedOut: errors.Is(ctx.Err(), context.DeadlineExceeded)}` (and if `TimedOut && err == nil` / killed semantics match `Executor`, `ExitCode = -1` when cancelled by deadline without a clean exit).
- Wire `inProcessMCPRunner{}` in **both** entry points:
  - `app/backend/cmd/xk/serve.go` (`wireMCP`): pass `Runner: inProcessMCPRunner{}` in `mcp.Config` (so `/mcp` runs in-process and inherits P1's warm `stdioexec.DefaultPool` and P2's persistent `tmux -C` command pipe!).
  - `app/backend/cmd/xk/mcp.go` (`runMCP`): pass `Runner: inProcessMCPRunner{}` in `mcp.Config` (so stdio `xk mcp` also runs in-process with zero self-exec!).

### 5. Documentation & Specification updates

- **`docs/specs/mcp.md`**:
  - Amend **Principle 8** (replacing *"argv exec, never in-process re-entry … Cobra flag globals are not re-entrant, so calling a verb's `RunE` in-process is forbidden"* with *"isolated per-call command tree executed in-process; subprocess fallback retained for test stubs"* — explaining that every tool call constructs a fresh re-entrant Cobra command tree via `newRootCmd()` with isolated `in`/`out`/`err` buffers and `mcp.WithToolChild(ctx)` isolation, inheriting the daemon's warm `--stdio` workers and persistent `tmux -C` pipe, while `internal/mcp.Executor` subprocess execution remains the default when `Config.Runner == nil` for stub-Exe tests).
  - Update **Security mapping** (Constitution I bullet) and **Client** (`--host` child-boundary paragraph) where they refer to child-process-only execution so they reflect both in-process `WithToolChild(ctx)` isolation and subprocess `RK_MCP_TOOL_CHILD=1` isolation.
- **`docs/memory/hexokit/mcp.md`**:
  - Update the execution requirement and design notes during hydrate to document `Runner`, `inProcessMCPRunner`, `newRootCmd()`, and `WithToolChild(ctx)`/`IsToolChild(ctx)` isolation.

### 6. Tests & Verification

- Migrate existing `app/backend/cmd/xk/*_test.go` references to package-level `rootCmd` / `*Cmd` / flag globals cleanly to `newRootCmd()` / per-command constructors so every test constructs isolated command trees (and keeps passing under `-race`).
- Add **`TestMCPConcurrentInProcess`** (in `app/backend/cmd/xk/mcp_runner_test.go` or `mcp_test.go`):
  - Runs 16+ concurrent MCP tool calls (mixed read/write verbs with different flags, arguments, and stdin payloads) through `inProcessMCPRunner` / `mcp.Server` under `go test -race`.
  - Proves: zero data races, zero flag bleeding across concurrent calls, zero stdout/stderr cross-talk, working timeout cancellation (`TimedOut: true`), panic containment (returns `ExitCode: 1` without crashing the caller), and enforced no-own-pane (`TMUX`/`TMUX_PANE` ignored even when set in process env) and no-`--host`-pivot isolation.
- Verify existing `mcp_e2e_test.go` and `mcp_restore_e2e_test.go` pass against the built binary (now executing in-process inside `xk mcp` with zero `hexokit` self-execs!).
- Run `just lint` and `just test-backend-race` (plus `just test-demo` if applicable — no CLI output changes expected).
- PR body note per plan rules: `No evidence: internal IPC/daemon performance refactor — no observable UI or CLI output change`, plus before/after benchmark or latency numbers.

## Affected Memory

- `hexokit/mcp`: (modify) Document `mcp.Runner` interface, `inProcessMCPRunner` wired for both `/mcp` and `xk mcp`, `WithToolChild(ctx)`/`IsToolChild(ctx)` context isolation alongside `Executor` subprocess fallback, and re-entrant per-call command tree execution.
- `hexokit/architecture/cli`: (modify) Document `newRootCmd()` factory and per-command option struct pattern replacing package-level Cobra/flag globals in `cmd/xk/`.

## Impact

- **`app/backend/cmd/xk/*.go` & `*_test.go`**: Large mechanical refactor converting ~146 package-level `*cobra.Command` globals and ~204 flag bindings to constructor functions with local option structs; converting 5 `exitRecorded` sites (`riff.go`, `operator.go`, `tutorial.go`, `shell_init.go`, `tmux_guard.go`) to return exit-code errors; updating `mux_send.go` stdin + buffer naming; threading `mcp.IsToolChild(ctx)` through `$TMUX`/`TMUX_PANE` readers and `host_dispatch.go`/`target_resolve.go`; adding `mcp_runner.go` and wiring it in `serve.go` and `mcp.go`.
- **`app/backend/internal/mcp/`**: Small, clean addition in `exec.go` (`Runner` interface, `WithToolChild`, `IsToolChild`) and `server.go` (`Config.Runner` defaulting to `Executor{Exe: cfg.Exe}`). Zero breaking changes to existing `internal/mcp` tests.
- **`docs/specs/mcp.md`**: Amend Principle 8 and child-isolation wording.
- **No frontend, desktop, HTTP route shape, CLI flag/output, or wire protocol changes.**

## Open Questions

None — all design decisions are locked in `fab/plans/sahil/26-12-16-zero-overhead-ipc-and-custom-tmux.md` (Decisions Already Taken + P4 Spec + Operator Unattended Execution Rules).

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Refactor all of `cmd/xk/` to `newRootCmd()` factory + per-command option structs and run MCP in-process via `mcp.Runner` | Locked in plan doc (`Decisions Already Taken` & `P4` spec); matches existing `newWhoamiCmd`/`newTailscaleCmd`/`newTelemetryCmd`/`newContextCmd`/`newShellInitCmd` pattern in `cmd/xk/` | S:95 R:75 A:90 D:95 |
| 2 | Certain | Keep `internal/mcp.Executor` subprocess runner as default when `Config.Runner == nil` | Locked in plan doc (`P4` §3): preserves all existing stub-Exe unit tests in `internal/mcp/` unchanged while production `serve.go` and `mcp.go` inject `inProcessMCPRunner{}` | S:95 R:95 A:95 D:95 |
| 3 | Certain | Thread `mcp.WithToolChild(ctx)` / `mcp.IsToolChild(ctx)` through `host_dispatch.go`, `target_resolve.go`, and all `$TMUX`/`TMUX_PANE` readers in `cmd/xk/` | Plan doc requires exact parity with `withoutTmuxEnv` + `RK_MCP_TOOL_CHILD=1`; daemon (`xk serve`) runs inside the `rk-daemon` tmux server where `tmux.OriginalTMUX` and `TMUX_PANE` are non-empty, so suppressing them on `mcp.IsToolChild(ctx)` is mandatory | S:90 R:85 A:90 D:90 |
| 4 | Certain | Convert `exitRecorded` calls in `riff.go`, `operator.go`, `tutorial.go`, `shell_init.go`, and `tmux_guard.go` to return `*exitCodeError` instead of calling `os.Exit` | Plan doc (`P4` §1) requires zero `os.Exit` calls reachable from subcommand `RunE`; `riff` and `operator` are MCP-allowlisted tools and calling `os.Exit` in-process would crash the daemon | S:90 R:85 A:90 D:95 |
| 5 | Certain | Wire `inProcessMCPRunner` in both `cmd/xk/serve.go` (`/mcp`) and `cmd/xk/mcp.go` (`xk mcp` stdio) | Explicitly specified in plan doc (`P4` §3) | S:95 R:95 A:95 D:95 |
| 6 | Certain | Make `muxBufferNameFn` append a process-local `atomic.Uint64` sequence (`rk-send-<pid>-<seq>`) and default `mux_send` stdin to `cmd.InOrStdin()` | Under in-process concurrent MCP calls, multiple `mux send` invocations share the daemon PID and cannot read `os.Stdin`; atomic buffer suffix + `cmd.InOrStdin()` prevents cross-talk under `go test -race` | S:80 R:90 A:90 D:85 |
| 7 | Certain | Call `installHostDispatch(root)` directly inside `newRootCmd()` instead of `cobra.OnInitialize` | `cobra.OnInitialize` appends to a package-level slice and would leak closures / race when `newRootCmd()` is invoked per concurrent MCP call; direct call after adding all subcommands is race-free and deterministic | S:80 R:90 A:95 D:90 |
| 8 | Certain | Amend `docs/specs/mcp.md` Principle 8 and mark PR with `No evidence: internal IPC/daemon performance refactor — no observable UI or CLI output change` | Explicitly mandated by plan doc (`P4` §4 and Operator Unattended Execution Rules #4) | S:95 R:95 A:95 D:95 |

8 assumptions (8 certain, 0 confident, 0 tentative, 0 unresolved).
