# Plan: Pooled NDJSON v1 `--stdio` Worker Client (`internal/stdioexec`) & Shll Binary Wiring

**Change**: 261216-nks6-stdioexec-ndjson-worker-pool
**Intake**: `intake.md`

## Requirements

### IPC Substrate: `internal/stdioexec`

#### R1: NDJSON v1 Wire Protocol & Public Pool API
`app/backend/internal/stdioexec` SHALL implement the frozen `serve --stdio` NDJSON v1 client protocol using Go stdlib only and expose `Identity`, `Call`, `Result`, `ExitError`, `Options`, `Pool`, `NewPool`, `(*Pool).Run`, and `(*Pool).Close`. Workers MUST be spawned via `exec.CommandContext` with explicit argv (`<resolvedPath> serve --stdio`), never shell strings. Responses MUST be framed as newline-delimited JSON objects read via `bufio.NewReaderSize(..., 64*1024)` with a 16 MiB per-line cap (not `bufio.Scanner`'s 64 KiB default). `Stdin`, `Stdout`, and `Stderr` fields MUST serialize as base64 (`stdin_b64`, `stdout_b64`, `stderr_b64`). A startup banner `{"protocol":1,...}` MUST arrive within `HandshakeTimeout` (default `2s`). Non-zero exit codes MUST populate `Result.ExitCode` and return `*ExitError` alongside `Result`.

- **GIVEN** a worker-capable binary emitting `{"protocol":1,"tool":"fake","version":"1.0.0"}\n` on startup
- **WHEN** `Pool.Run(ctx, Call{Binary, Args, Dir, Stdin, EnvUnset, Timeout})` is called repeatedly
- **THEN** the pool reuses the warm worker process across calls, transfers `Dir`, `Stdin`, `EnvUnset`, and `TimeoutMS` in JSON requests, decodes `ExitCode`, `Stdout`, and `Stderr` byte-for-byte (including payloads >256 KiB), and returns `(Result, *ExitError)` when `ExitCode != 0`

#### R2: Binary Identity Auto-Respawn & Cold-Exec Fallback
`Pool.Run` SHALL resolve `Call.Binary` via `exec.LookPath`, `filepath.EvalSymlinks` (best-effort fallback to raw path), and `os.Stat` into `Identity{Path, Size, Mtime}` (preserving `exec.ErrNotFound` on lookup failure). Whenever the on-disk `Identity` differs from the binary's pooled `Identity`, the pool MUST discard and close old idle workers, mark in-flight old workers to close upon completion, clear any `unsupported` mark, and probe/spawn against the new binary. If `<binary> serve --stdio` fails handshake or exits before printing a valid `protocol == 1` banner, the pool MUST cache `unsupported` keyed on `Identity` and execute transparently via cold `exec.CommandContext`. Calls MUST also run via cold `exec.CommandContext` when the pool is disabled or closed, when `len(Call.Env) > 0` (NDJSON v1 `Request` carries `EnvUnset` only, not arbitrary env additions), or when `len(Call.Args) > 0 && Call.Args[0] == "serve"`.

- **GIVEN** a binary on `PATH` that does not implement `serve --stdio`
- **WHEN** `Pool.Run` invokes it
- **THEN** the failed handshake is cached for that `Identity` and the call succeeds via cold `exec.CommandContext`
- **AND** when that binary is replaced on disk with a worker-capable binary (different size/mtime/target), the next `Pool.Run` automatically re-probes and activates the warm worker pipe
- **GIVEN** a warm worker running for an existing binary
- **WHEN** the binary's on-disk `Identity` changes (e.g., mtime bump or replacement)
- **THEN** the next `Pool.Run` spawns a fresh worker process for the new identity and closes stale workers
- **GIVEN** a `Call` with non-empty `Env` (such as `riff`'s `noUpstreamEnv`)
- **WHEN** `Pool.Run` executes it
- **THEN** it bypasses warm workers and runs cold `exec.CommandContext` with the caller's exact `Env` (minus any `EnvUnset` keys)

#### R3: Bounded Concurrency, Timeout Kill, Crash Non-Retry & Idle Reaping
Each binary bucket SHALL cap live workers at `Options.MaxWorkersPerBinary` (default `2`). Concurrent callers exceeding the cap MUST wait cleanly for a freed slot while respecting `ctx.Done()`. If a call's context cancels or times out mid-request, the pool MUST immediately kill that worker (`Process.Kill()` + bounded wait via `WaitDelay`), never return it to the idle queue, release the pool slot, and return `ctx.Err()`. If a worker exits/crashes mid-request (EOF, broken pipe, malformed/oversized response, or mismatched `Response.ID`), the pool MUST discard the dead worker, release the slot, and return an error **without** silently retrying the command. Idle workers unused longer than `Options.IdleTimeout` (default `5m`) MUST be reaped cleanly by closing stdin and waiting with kill fallback. `Pool.Close()` MUST stop the reaper, close/kill all idle and active workers, and leave zero lingering child processes.

- **GIVEN** a pool with `MaxWorkersPerBinary = 2` and 6 concurrent `Pool.Run` calls
- **WHEN** all 6 execute under `-race`
- **THEN** at most 2 worker processes are spawned, all 6 calls succeed with zero data races, and workers are reused
- **GIVEN** a worker blocked on a slow request
- **WHEN** the caller's context deadline expires
- **THEN** the wedged worker process is killed immediately, never reused, the pool slot is released, and `Pool.Run` returns `context.DeadlineExceeded`
- **GIVEN** a worker that exits/crashes mid-request before sending a response
- **WHEN** `Pool.Run` is awaiting its response
- **THEN** `Pool.Run` returns an error without retrying, discards the dead worker, and spawns a fresh worker on the subsequent call
- **GIVEN** idle workers sitting past `IdleTimeout` or a call to `Pool.Close()`
- **WHEN** the idle reaper ticks or `Close()` returns
- **THEN** all reaped/closed worker processes have exited cleanly with zero lingering PIDs

### Daemon Lifecycle & Wrapper Integration

#### R4: Daemon-Opt-In `DefaultPool` & `cmd/xk/serve.go` Lifecycle
`stdioexec` SHALL export a process-wide `DefaultPool` together with `EnableDefaultPool()` and `CloseDefaultPool() error`. `DefaultPool` MUST start disabled so short-lived CLI commands and unit tests default to direct cold `exec.CommandContext` without worker-spawn overhead. `app/backend/cmd/xk/serve.go` MUST call `stdioexec.EnableDefaultPool()` on daemon startup before `startGigFacts(ctx)` and ensure `stdioexec.CloseDefaultPool()` runs on graceful shutdown (both via `defer` and explicitly after `server.Shutdown(shutdownCtx)`).

- **GIVEN** a short-lived CLI invocation (`xk ...`) that never runs `serve`
- **WHEN** any wired wrapper calls `stdioexec.DefaultPool.Run`
- **THEN** it executes via direct cold `exec.CommandContext` without probing `serve --stdio`
- **GIVEN** `xk serve` starting up and later receiving `SIGINT`/`SIGTERM`
- **WHEN** startup runs and then graceful shutdown completes
- **THEN** `DefaultPool` is enabled before `startGigFacts(ctx)` and closed cleanly on exit leaving zero orphaned worker processes

#### R5: Shll Binary Wrapper Wiring
The six `shll` Go binary wrappers SHALL route their invocations through `stdioexec.DefaultPool.Run` while preserving every existing public function signature, timeout, working directory, env scrub, output stream separation, and typed error contract:
- `app/backend/internal/gigsettings/exec.go` (`Exec` passing `EnvUnset: []string{"TMUX", "TMUX_PANE"}`; preserving `ErrNotInstalled`, wrapped `ctx.Err()`, `*ExitError`, and exported `Env()`)
- `app/backend/internal/fabsysconfig/fabsysconfig.go` (`Client.execRunner` passing `Binary: "fab"`, `Dir: home`, `Timeout: FabTimeout`)
- `app/backend/internal/hop/hop.go` (`runExec` passing `Binary: name`, `Args: args`)
- `app/backend/internal/wt/wt.go` (`ListApps` with `ListTimeout`, `Open` with `OpenTimeout` and combined-output error formatting)
- `app/backend/internal/riff/wtversion.go` (`ensureWtVersion` with `WtVersionTimeout`)
- `app/backend/internal/riff/riff.go` (`runWtCreate` with `Dir: spec.RepoRoot`, `Timeout: WtTimeout`, conditional `Env: append(os.Environ(), noUpstreamEnv...)`, and `exitCodeOf` handling `*stdioexec.ExitError` alongside `*exec.ExitError`; `runWtDelete` with `Dir: spec.RepoRoot`, `Timeout: WtTimeout`)
- `app/backend/internal/autopilot/autopilot.go` (`ExecRunner.Run` routing `wt` and `fab` through `stdioexec.DefaultPool.Run` while leaving `git`, `gh`, and other commands on direct `exec.CommandContext`)

- **GIVEN** existing unit tests for `gigsettings`, `gigfacts`, `fabsysconfig`, `hop`, `wt`, `riff`, and `autopilot`
- **WHEN** `just test-backend-race` runs
- **THEN** all existing tests pass unchanged with identical error types, exit-code propagation, stderr handling, and zero races

### Verification & Benchmarks

#### R6: Unit/Integration Test Suite & Benchmarks
`app/backend/internal/stdioexec/stdioexec_test.go` SHALL exercise all protocol, pooling, respawn, fallback, timeout, crash, reaper, close, disabled-pool, and concurrency behaviors using a self-reexec/compiled fake worker binary (zero external tool dependencies), and SHALL include warm-vs-cold Go benchmarks (`BenchmarkPoolRun` and `BenchmarkColdExec`). The full backend lint (`just lint`) and race test suite (`just test-backend-race`) MUST pass.

- **GIVEN** the test suite in `app/backend/internal/stdioexec/stdioexec_test.go`
- **WHEN** `just lint`, `just test-backend-race`, and `go test -bench=. ./internal/stdioexec` run
- **THEN** every test passes with `-race`, `just lint` reports zero issues, and benchmarks report warm-pipe vs cold-exec ns/op latency

### Non-Goals

- Implementing `serve --stdio` inside `gig`, `fab`, `hop`, or `wt` — owned by sibling Wave 1 units `G1`, `F1`, `H1`, `W1`.
- Adding worker-internal caching inside `--stdio` workers — deferred per Plan § Decisions.
- Changing tmux queries (`P2`), `agent_hook.go` (`P3`), MCP dispatch (`P4`), or custom tmux features (`P5`) — subsequent serialized waves in `hexokit`.

### Design Decisions

#### Non-Zero Exit Returns Both `Result` and `*ExitError`
**Decision**: `Pool.Run` always populates `Result{Stdout, Stderr, ExitCode}` and returns `(res, &ExitError{Binary, ExitCode, Stderr})` whenever `ExitCode != 0` on both warm-worker and cold-exec paths.
**Why**: Every existing `os/exec` wrapper expects `err != nil` on non-zero exit; returning `nil` error on non-zero exit risks silent failure bugs in callers while returning `*ExitError` alongside `Result` gives exit-code-aware callers (`gigsettings`, `riff`) both `Result.ExitCode` and `errors.As(*ExitError)`.
**Rejected**: Returning `(Result{ExitCode: N}, nil)` on non-zero exit — forces every caller to duplicate `if res.ExitCode != 0` checks and breaks drop-in parity with `os/exec`.
*Introduced by*: 261216-nks6-stdioexec-ndjson-worker-pool

#### Custom `Call.Env` Bypasses Warm Workers via Cold Exec
**Decision**: When `len(Call.Env) > 0` (e.g., `riff.runWtCreate`'s `noUpstreamEnv` git config overrides), `Pool.Run` bypasses warm workers and executes via cold `exec.CommandContext` with the caller's exact `Env` (minus any `EnvUnset`).
**Why**: The frozen NDJSON v1 `Request` schema carries `env_unset` only, not arbitrary per-request env overrides; routing custom-env calls to a warm worker would silently drop `GIT_CONFIG_*` overrides.
**Rejected**: Extending the wire schema with an `env` map — violates the frozen cross-repo v1 wire contract shared with `G1`/`F1`/`H1`/`W1`.
*Introduced by*: 261216-nks6-stdioexec-ndjson-worker-pool

## Tasks

### Phase 1: Core `internal/stdioexec` Package

- [x] T001 Implement NDJSON v1 wire types, 16 MiB bounded line reader, `Identity` resolution, `ExitError`, and cold `exec.CommandContext` runner in `app/backend/internal/stdioexec/wire.go` and `app/backend/internal/stdioexec/cold.go` <!-- R1 -->
- [x] T002 Implement worker process lifecycle (argv-slice spawn `<bin> serve --stdio`, 2 s banner handshake, sequential request/response round-trip, context timeout kill, mid-request crash discard, clean close) in `app/backend/internal/stdioexec/worker.go` <!-- R1 -->
- [x] T003 Implement bounded `Pool` (per-binary buckets, `MaxWorkersPerBinary` concurrency cap with ctx-aware waiting, binary identity invalidation & auto-respawn, unsupported-binary cache, idle reaper, `Close()`) and daemon-opt-in `DefaultPool` (`EnableDefaultPool`, `CloseDefaultPool`) in `app/backend/internal/stdioexec/pool.go` <!-- R2 --> <!-- rework: fix TOCTOU race in registerSpawnedWorker (check !p.isActive() inside b.mu.Lock()) and check !p.isActive() before popping idle worker in acquireSlot -->

### Phase 2: Wrapper & Daemon Wiring

- [x] T004 [P] Wire `stdioexec.DefaultPool` into `app/backend/internal/gigsettings/exec.go`, `app/backend/internal/fabsysconfig/fabsysconfig.go`, and `app/backend/internal/hop/hop.go` preserving all existing error types, timeouts, dirs, and `TMUX`/`TMUX_PANE` env scrub <!-- R5 -->
- [x] T005 [P] Wire `stdioexec.DefaultPool` into `app/backend/internal/wt/wt.go`, `app/backend/internal/riff/wtversion.go`, `app/backend/internal/riff/riff.go` (including `exitCodeOf` `*stdioexec.ExitError` support and conditional `noUpstreamEnv`), and `app/backend/internal/autopilot/autopilot.go` (`wt` and `fab` only) <!-- R5 -->
- [x] T006 Wire `stdioexec.EnableDefaultPool()` on startup (before `startGigFacts`) and `stdioexec.CloseDefaultPool()` on graceful shutdown in `app/backend/cmd/xk/serve.go` <!-- R4 -->

### Phase 3: Tests, Benchmarks & Verification

- [x] T007 Write comprehensive unit/integration tests and warm-vs-cold benchmarks in `app/backend/internal/stdioexec/stdioexec_test.go`, then run `just lint`, `just test-backend-race`, and `go test -bench=. ./internal/stdioexec` <!-- R6 --> <!-- rework: add -race test calling Pool.Close() concurrently with an in-flight sleeping worker (no caller deadline) proving Close() aborts active workers promptly without hanging -->

## Execution Order

- T001 → T002 → T003 build `internal/stdioexec` sequentially.
- T004, T005, and T006 depend on T003; T004 and T005 are parallelizable (`[P]`).
- T007 runs after T003–T006 and verifies the full backend suite under `-race` and `just lint`.

## Acceptance

### Functional Completeness

- [x] A-001 R1: `app/backend/internal/stdioexec` compiles with stdlib-only imports and exports `Identity`, `Call`, `Result`, `ExitError`, `Options`, `Pool`, `NewPool`, `(*Pool).Run`, `(*Pool).Close`, `DefaultPool`, `EnableDefaultPool`, and `CloseDefaultPool` conforming to the frozen NDJSON v1 wire contract (16 MiB line bound, base64 payloads, `protocol == 1` banner within `HandshakeTimeout`) — verified in `wire.go`, `cold.go`, `worker.go`, `pool.go`
- [x] A-002 R2: Binary resolution uses `exec.LookPath` + `filepath.EvalSymlinks` + `os.Stat`, invalidates/respawns workers when `Identity` changes, caches unsupported binaries per `Identity` with silent cold-exec fallback, and bypasses warm workers on disabled/closed pools, non-empty `Call.Env`, or recursive `serve` args — verified in `wire.go`, `pool.go`, and `TestPool_IdentityChangeAutoRespawn`/`TestPool_UnsupportedFallbackAndAutoUpgrade`/`TestPool_BypassCases`
- [x] A-003 R3: `Pool` caps live workers per binary at `MaxWorkersPerBinary` (default 2) with ctx-aware slot waiting, kills wedged workers on timeout/cancel without returning them to the pool, discards crashed workers without retrying, reaps idle workers after `IdleTimeout`, and leaves zero lingering processes after `Close()` — verified in `pool.go`, `worker.go`, `TestPool_ConcurrentBoundedWorkersRace`, `TestPool_TimeoutKillsWedgedWorker`, `TestPool_CrashAndProtocolErrorsDoNotRetry`, `TestPool_IdleReaper`, `TestPool_CloseTerminatesAllWorkers`, and `TestPool_CloseAbortsInFlightWorker` (5x `-race` pass)
- [x] A-004 R4: `DefaultPool` starts disabled; `app/backend/cmd/xk/serve.go` calls `stdioexec.EnableDefaultPool()` before `startGigFacts(ctx)` and closes `DefaultPool` on graceful shutdown — verified in `pool.go:100-115` and `cmd/xk/serve.go:400-405,625-627`
- [x] A-005 R5: `gigsettings/exec.go`, `fabsysconfig/fabsysconfig.go`, `hop/hop.go`, `wt/wt.go`, `riff/wtversion.go`, `riff/riff.go`, and `autopilot/autopilot.go` (`wt` & `fab` only) route through `stdioexec.DefaultPool` while preserving existing signatures, timeouts, dirs, env handling, and error contracts — verified across all 7 files

### Behavioral Correctness

- [x] A-006 R5: `gigsettings.Exec` preserves `ErrNotInstalled`, wrapped `ctx.Err()`, `*ExitError`, and `TMUX`/`TMUX_PANE` scrubbing; `riff.runWtCreate` preserves `noUpstreamEnv` and `exitCodeOf` for `*stdioexec.ExitError`; `autopilot.ExecRunner` leaves `git` and `gh` on direct `exec.CommandContext` — verified by code inspection and `just test-backend-race`

### Scenario Coverage

- [x] A-007 R6: `app/backend/internal/stdioexec/stdioexec_test.go` covers banner handshake & warm PID reuse, concurrent calls under `-race`, `Dir`/`EnvUnset`/`Stdin`, >256 KiB stdout, non-zero exit codes, binary replacement/mtime auto-respawn, unsupported binary cold fallback & auto-upgrade, custom `Env` bypass, timeout kill, crash non-retry, idle reaper, `Pool.Close()`, disabled `DefaultPool`, and warm-vs-cold benchmarks — verified (`BenchmarkPoolRun` 42.7 µs/op vs `BenchmarkColdExec` 1.13 ms/op)
- [x] A-008 R6: `just lint` and `just test-backend-race` both pass with zero warnings/failures — verified (`just lint`: 0 issues; `just test-backend-race`: all 71 packages pass)

### Edge Cases & Error Handling

- [x] A-009 R3: Worker responses exceeding 16 MiB, carrying malformed JSON, returning a mismatched `Response.ID`, or closing stdout mid-request discard the worker cleanly and return a non-nil error without retrying or leaking goroutines/processes — verified in `wire.go:125-156`, `worker.go:148-184`, and `TestPool_CrashAndProtocolErrorsDoNotRetry`
- [x] A-010 R2: `exec.LookPath` failure returns an error matching `errors.Is(err, exec.ErrNotFound)` on both enabled and disabled pools — verified in `wire.go:103-107`, `TestPool_BypassCases`, and `TestDefaultPool_EnableAndClose`

### Code Quality

- [x] A-011 Pattern consistency: New code follows surrounding `app/backend/internal/` naming, error-wrapping, and package doc conventions with focused functions and no god functions — verified across all added and modified files
- [x] A-012 No unnecessary duplication: Shared env-filtering, identity-comparison, and error-mapping helpers are cleanly factored without duplicating logic across warm and cold paths — verified in `wire.go`, `cold.go`, `worker.go`, `pool.go`
- [x] A-013 Comment hygiene: Comments state invariants and non-obvious constraints only (no line narration or change-ID provenance) — verified across all added and modified files

### Security

- [x] A-014 R1: Every subprocess spawn (`serve --stdio` worker and cold-exec fallback) uses `exec.CommandContext` with explicit argument slices and bounded timeouts/WaitDelay — zero shell strings (Constitution I) — verified in `worker.go:37` and `cold.go:25`

## Notes

- Check items as you review: `- [x]`
- All acceptance items must pass before `/fab-continue` (hydrate)
- If an item is not applicable, mark checked and prefix with **N/A**: `- [x] A-NNN **N/A**: {reason}`

## Deletion Candidates

- `app/backend/internal/gigsettings/exec.go:Env` — exported helper previously called only by `gigsettings.Exec`; now unused across the repository since `Exec` passes `EnvUnset: []string{"TMUX", "TMUX_PANE"}` to `stdioexec.DefaultPool` (retained for backward compatibility per R5).

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Split `internal/stdioexec` into focused files (`wire.go`, `cold.go`, `worker.go`, `pool.go`, `stdioexec_test.go`) | Avoids god functions and keeps wire framing, cold exec, worker lifecycle, and pool management cleanly separated per `fab/project/code-quality.md` | S:90 R:95 A:95 D:92 |
| 2 | Certain | Use `exec.CommandContext` with a worker-lifetime cancellable context for `<bin> serve --stdio` and per-request deadline enforcement + immediate `Process.Kill()` on caller timeout | Satisfies Constitution I (every `exec.CommandContext` has context/timeout control) and guarantees wedged workers are killed immediately on request cancellation | S:95 R:90 A:95 D:95 |
| 3 | Confident | Use a lazy-started ticker goroutine (ticking at `min(IdleTimeout/2, 30s)`, minimum `10ms` for short test TTLs) for idle worker reaping, stopped cleanly by `Pool.Close()` | Simple, race-free idle cleanup that works smoothly for both production 5 m TTLs and millisecond unit-test TTLs without spawning background goroutines when the pool is disabled | S:85 R:95 A:92 D:88 |

3 assumptions (2 certain, 1 confident, 0 tentative).
