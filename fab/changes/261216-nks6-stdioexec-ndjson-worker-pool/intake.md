# Intake: Pooled NDJSON v1 `--stdio` Worker Client (`internal/stdioexec`) & Shll Binary Wiring

**Change**: 261216-nks6-stdioexec-ndjson-worker-pool
**Created**: 2026-12-16

## Origin

> Execute step P1 (Add internal/stdioexec pooled NDJSON v1 client + wire into gigsettings, fabsysconfig, hop, wt, riff, autopilot, serve shutdown) of the plan at /home/sahil/code/sahil87/hexokit/fab/plans/sahil/26-12-16-zero-overhead-ipc-and-custom-tmux.md. Read the whole plan first (Decisions, Frozen Contract, Rules, and P1 Spec bind you), then implement only P1.

Initiated as **Wave 1 / Step P1** of the cross-repo zero-overhead IPC plan (`fab/plans/sahil/26-12-16-zero-overhead-ipc-and-custom-tmux.md`). All architectural decisions and the NDJSON v1 wire contract are pre-locked in that plan so that `hexokit` (P1) and the four sibling tool repos (`gig` G1, `fab-kit` F1, `hop` H1, `wt` W1) execute in parallel with zero cross-repo release gates.

## Why

HexoKit orchestrates four Go CLIs from the `shll` toolkit (`gig`, `fab`, `hop`, `wt`) via subprocess wrappers in `app/backend/internal/` (Constitution III — wrap, don't reinvent; independent binary upgrades without rebuilding `hexokit`). Today every single read or write pays a full cold `fork+exec` + Go runtime boot (3–16 ms on Linux, 15–50 ms on macOS), often in serial or fanned-out chains:

- `gigsettings.List` fans out 3 concurrent `gig` calls (`preset ls`, `role ls`, `clis`), and every mutation re-reads via `gig`; `gigfacts` and `riff` also route every `gig` invocation through `gigsettings.Exec`.
- `fabsysconfig.Client.Read` runs `fab config show --origin --json`, `fab config explain --json`, and per-env-key `fab config show <key> --origin --json` serially.
- `hop.Client.List` runs `hop config where` followed by `hop ls --json`.
- `wt.ListApps` runs `wt open --list --json` on every `GET /api/open-apps` and `wt.Open` spawns `wt` again on `POST /api/open`; `riff` and `autopilot` invoke `wt` and `fab` repeatedly.

Without a persistent worker pool, every daemon request stays bound by cold-process startup overhead, and later steps in the plan (`P3` daemon-side `ChatStats` over `gig`, `P4` in-process `/mcp` reusing daemon workers) cannot reach sub-millisecond steady-state RPC latency.

We chose a **persistent `--stdio` NDJSON v1 worker client** (`<binary> serve --stdio`) over Go module imports so each toolkit binary remains independently upgradeable on disk without rebuilding `hexokit` (Constitution III). Implementing the frozen 20-line wire contract directly with Go stdlib eliminates cross-repo Go module release gates, and probing once per binary `(path, size, mtime)` with transparent fallback to cold `exec.CommandContext` keeps `hexokit` 100% compatible with older binaries before `G1`/`F1`/`H1`/`W1` ship and automatically activates warm pipes as soon as an upgraded binary lands on disk.

## What Changes

Implement **only Step P1** from the plan: add the new `app/backend/internal/stdioexec/` package and wire `stdioexec.DefaultPool` into the six `shll` Go binary wrappers plus `cmd/xk/serve.go` startup/shutdown.

### 1. Frozen Wire Protocol (`serve --stdio` NDJSON v1)

`internal/stdioexec` MUST conform verbatim to the Frozen Contract in the plan:

- **Worker launch**: `<resolved-binary> serve --stdio` via `exec.CommandContext` with explicit argument slices (never shell strings — Constitution I).
- **Framing**: compact single-line JSON messages terminated by `\n`, read with `bufio.NewReaderSize(stdout, 64*1024)` using `ReadBytes('\n')` bounded at **16 MiB** per line (never `bufio.Scanner`'s 64 KiB cap).
- **Startup Banner (Worker → Client, Line 1)**:
  ```json
  {"protocol":1,"tool":"gig","version":"0.4.2"}
  ```
  Must arrive and decode with `protocol == 1` within **2 seconds** (configurable via `Options.HandshakeTimeout`). If the process exits before printing a valid `protocol == 1` banner or the handshake times out, terminate the child, mark the binary's current `Identity` as `unsupported`, and fall back silently to cold `exec.CommandContext`.
- **Request (Client → Worker)**:
  ```go
  type wireRequest struct {
      ID        uint64   `json:"id"`
      Args      []string `json:"args"`
      Dir       string   `json:"dir,omitempty"`
      Stdin     []byte   `json:"stdin_b64,omitempty"`
      EnvUnset  []string `json:"env_unset,omitempty"`
      TimeoutMS int      `json:"timeout_ms,omitempty"`
  }
  ```
  (Go's `encoding/json` marshals/unmarshals `[]byte` as standard base64 automatically.)
- **Response (Worker → Client)**:
  ```go
  type wireResponse struct {
      ID       uint64 `json:"id"`
      ExitCode int    `json:"exit_code"`
      Stdout   []byte `json:"stdout_b64,omitempty"`
      Stderr   []byte `json:"stderr_b64,omitempty"`
  }
  ```
- **Sequential per worker**: 1 request in flight per worker process at a time; closing worker stdin (EOF) triggers clean exit `0`.

### 2. New Package `app/backend/internal/stdioexec/`

Create `app/backend/internal/stdioexec/` with stdlib-only dependencies (`os/exec`, `bufio`, `bytes`, `context`, `encoding/json`, `errors`, `fmt`, `io`, `os`, `path/filepath`, `strings`, `sync`, `sync/atomic`, `time`).

#### Public API

```go
// Identity identifies an executable on disk via its symlink-resolved path,
// byte size, and modification time (mirrors internal/gigfacts.Identity).
type Identity struct {
    Path  string
    Size  int64
    Mtime time.Time
}

func (i Identity) Equal(o Identity) bool

// Call describes one tool invocation.
type Call struct {
    Binary   string
    Args     []string
    Dir      string
    Stdin    []byte
    Env      []string // optional custom env; non-empty bypasses warm pool and uses cold exec directly
    EnvUnset []string // e.g. ["TMUX", "TMUX_PANE"]
    Timeout  time.Duration
}

// Result holds the completed process's captured streams and exit status.
type Result struct {
    Stdout   []byte
    Stderr   []byte
    ExitCode int
}

// ExitError is returned alongside Result whenever a command exits non-zero
// (both warm-worker and cold-exec paths).
type ExitError struct {
    Binary   string
    ExitCode int
    Stderr   []byte
}

func (e *ExitError) Error() string

// Options configures a Pool. Zero values select defaults.
type Options struct {
    MaxWorkersPerBinary int           // default 2
    IdleTimeout         time.Duration // default 5 * time.Minute
    HandshakeTimeout    time.Duration // default 2 * time.Second
    WaitDelay           time.Duration // default 1 * time.Second
}

type Pool struct { ... }

func NewPool(opts Options) *Pool
func (p *Pool) Run(ctx context.Context, c Call) (Result, error)
func (p *Pool) Close() error
```

#### Daemon-Opt-In Default Pool

```go
// DefaultPool is the process-wide pool used by shll binary wrappers.
// It starts DISABLED so short-lived CLI commands and unit tests default to
// direct cold exec.CommandContext without worker-spawn overhead.
var DefaultPool = newDefaultPool()

// EnableDefaultPool enables warm worker pooling on DefaultPool (called by `xk serve`).
func EnableDefaultPool()

// CloseDefaultPool closes all warm workers in DefaultPool and disables pooling
// (deferred by `xk serve` on graceful shutdown).
func CloseDefaultPool() error
```

#### Behavioral Contracts

1. **Binary resolution & upgrade auto-respawn**:
   - Resolve `c.Binary` via `exec.LookPath(c.Binary)` (preserve `exec.ErrNotFound` via error wrapping so `errors.Is(err, exec.ErrNotFound)` works identically to `os/exec`).
   - Resolve symlinks via `filepath.EvalSymlinks` (fallback to raw path if `EvalSymlinks` fails) and `os.Stat` to construct `Identity{Path, Size, Mtime}`.
   - Each binary key (`c.Binary`) tracks its last seen `Identity`, `unsupported` flag, idle worker stack, and active worker count (bounded by `MaxWorkersPerBinary`, default 2).
   - When the current on-disk `Identity` differs from the bucket's recorded `Identity`: close all idle workers from the old identity, mark in-flight workers from the old identity so they close instead of returning to the pool on completion, reset `unsupported = false`, and update the bucket to the new `Identity`. Upgrading a binary on disk automatically activates (or respawns) the warm pipe on the very next call.
2. **Cold-exec bypass & fallback**:
   - Execute via direct cold `exec.CommandContext` (never spawning a worker) when:
     - the pool is disabled or closed, OR
     - `len(c.Env) > 0` (the NDJSON v1 `Request` only carries `EnvUnset`, not arbitrary env additions such as `riff.go`'s `noUpstreamEnv`), OR
     - `len(c.Args) > 0 && c.Args[0] == "serve"` (avoid recursive serve), OR
     - `bucket.unsupported == true` for the current `Identity`.
   - When executing cold:
     - Apply `c.Timeout` via `context.WithTimeout` if `c.Timeout > 0`.
     - Run `exec.CommandContext(execCtx, resolvedPath, c.Args...)` with `cmd.Dir = c.Dir` and `cmd.WaitDelay = waitDelay`.
     - Environment: if `len(c.Env) > 0`, start from `c.Env` and strip any `c.EnvUnset` keys; else if `len(c.EnvUnset) > 0`, start from `os.Environ()` and strip `c.EnvUnset` keys; else leave `cmd.Env = nil`.
     - Attach `bytes.NewReader(c.Stdin)` when `len(c.Stdin) > 0`.
     - Capture stdout and stderr into separate `bytes.Buffer`s.
     - On `execCtx.Err() != nil`, return `Result{Stdout, Stderr}, execCtx.Err()`.
     - On `*exec.ExitError`, return `Result{Stdout, Stderr, ExitCode: exitErr.ExitCode()}, &ExitError{Binary: c.Binary, ExitCode: exitErr.ExitCode(), Stderr: stderr}`.
3. **Bounded concurrency per binary**:
   - At most `MaxWorkersPerBinary` (default `2`) workers exist per binary name.
   - If all slots are busy, wait cleanly until a worker is released or `ctx` cancels (so concurrent fan-outs like `gigsettings.List`'s 3-way call wait sub-millisecond on a warm worker instead of cold-forking extra processes, while still honoring context deadlines).
4. **Timeout / cancellation safety**:
   - Derive `reqCtx` with `c.Timeout` if `c.Timeout > 0`. Set `wireRequest.TimeoutMS` from `time.Until(deadline)` when `reqCtx` has a deadline (minimum 1 ms).
   - If `reqCtx` cancels or times out while a worker is mid-request: **kill that worker immediately** (`cmd.Process.Kill()`, close pipes, wait bounded by `WaitDelay`), never return it to the pool, release the slot, and return `Result{}, reqCtx.Err()`.
5. **Panic / broken-pipe / protocol-error recovery**:
   - If a worker dies mid-request (EOF, broken pipe, JSON decode error, oversized line >16 MiB, or mismatched `Response.ID`), close and discard the dead worker, release the slot, and **do NOT silently retry** (non-idempotent commands like `wt create` or `fab config set` must never be re-executed silently). Return the error cleanly; the next call spawns a fresh worker.
6. **Idle reaper & graceful `Close()`**:
   - Idle workers unused longer than `IdleTimeout` (default `5m`) are closed cleanly (closing stdin so the worker exits `0`, with bounded wait + kill fallback) by a lightweight reaper goroutine (started lazily when enabled, stopped by `Close()`).
   - `Pool.Close()` stops the reaper, closes all idle workers, kills/waits any lingering workers, and ensures zero child processes survive daemon shutdown.

### 3. Wiring `stdioexec.DefaultPool` into Every `shll` Binary Wrapper & Daemon Lifecycle

Wire `stdioexec.DefaultPool` into all six internal wrapper packages and `cmd/xk/serve.go`, preserving every existing public signature, timeout, directory, env scrub, and error type verbatim:

1. **`app/backend/internal/gigsettings/exec.go`**:
   - Route `Exec(parent, c)` through `stdioexec.DefaultPool.Run(parent, stdioexec.Call{Binary: binary, Args: c.Args, Dir: c.Dir, Stdin: c.Stdin, EnvUnset: []string{"TMUX", "TMUX_PANE"}, Timeout: timeout})`.
   - Preserve error mapping:
     - `errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled)` → `fmt.Errorf("gig %s: %w", subcommand(c.Args), ctxErr)`
     - `errors.Is(err, exec.ErrNotFound)` → `ErrNotInstalled`
     - `*stdioexec.ExitError` → `&ExitError{Args: c.Args, Code: exitErr.ExitCode, Stdout: out.Stdout, Stderr: out.Stderr}`
   - Keep `Env()` exported for any existing callers/tests.
   - Because `internal/gigfacts`, `internal/gigsettings`, and `internal/riff` all share `gigsettings.Exec`, this wires **all** `gig` invocations in one place.
2. **`app/backend/internal/fabsysconfig/fabsysconfig.go`**:
   - Route `Client.execRunner` through `stdioexec.DefaultPool.Run(ctx, stdioexec.Call{Binary: "fab", Args: argv, Dir: dir, Timeout: FabTimeout})` returning `res.Stdout, res.Stderr, err` (`dir` set from `c.home()` when `err == nil`).
3. **`app/backend/internal/hop/hop.go`**:
   - Route `runExec(ctx, name, args...)` through `stdioexec.DefaultPool.Run(ctx, stdioexec.Call{Binary: name, Args: args})` returning `res.Stdout, res.Stderr, err` (callers already apply per-command timeouts via `context.WithTimeout`).
4. **`app/backend/internal/wt/wt.go`**:
   - Route `ListApps` through `stdioexec.DefaultPool.Run(parent, stdioexec.Call{Binary: "wt", Args: []string{"open", "--list", "--json"}, Timeout: ListTimeout})`, preserving `fmt.Errorf("wt open --list --json: %w: %s", err, strings.TrimSpace(string(res.Stderr)))`.
   - Route `Open` through `stdioexec.DefaultPool.Run(parent, stdioexec.Call{Binary: "wt", Args: []string{"open", path, "-a", app}, Timeout: OpenTimeout})`, preserving combined stdout+stderr in `fmt.Errorf("wt open %s -a %s: %w: %s", path, app, err, ...)`.
5. **`app/backend/internal/riff/wtversion.go`**:
   - Route `ensureWtVersion` through `stdioexec.DefaultPool.Run(parent, stdioexec.Call{Binary: "wt", Args: []string{"--version"}, Timeout: WtVersionTimeout})`, preserving exact `ExitCodeError` diagnostics.
6. **`app/backend/internal/riff/riff.go`**:
   - Route `runWtCreate` through `stdioexec.DefaultPool.Run(parent, call)` where `call.Binary = "wt"`, `call.Args = argv`, `call.Dir = spec.RepoRoot`, `call.Timeout = WtTimeout`, and `call.Env = append(os.Environ(), noUpstreamEnv...)` when `spec.Where != whereCheckout && spec.WorktreeNoUpstream` (causing `stdioexec` to safely cold-exec with the custom git config env, while ordinary `wt create` calls without `noUpstreamEnv` ride the warm worker).
   - Update `exitCodeOf(err)` to check `*stdioexec.ExitError` as well as `*exec.ExitError` so `WtCreateError.Code` retains exact `wt` exit codes.
   - Route `runWtDelete` through `stdioexec.DefaultPool.Run(parent, stdioexec.Call{Binary: "wt", Args: buildWtDeleteArgs(name), Dir: spec.RepoRoot, Timeout: WtTimeout})`, preserving combined stdout+stderr error formatting.
7. **`app/backend/internal/autopilot/autopilot.go`**:
   - In `ExecRunner.Run`, when `argv[0] == "wt" || argv[0] == "fab"`, route through `stdioexec.DefaultPool.Run(ctx, stdioexec.Call{Binary: argv[0], Args: argv[1:], Dir: dir, Timeout: timeoutFor(argv)})`, returning `string(res.Stdout)` and `&ExecError{Argv: argv, Dir: dir, Stderr: string(res.Stderr), Err: err}` on error. Leave `git`, `gh`, and all other binaries on direct `exec.CommandContext`.
8. **`app/backend/cmd/xk/serve.go`**:
   - Call `stdioexec.EnableDefaultPool()` on daemon startup (before `startGigFacts(ctx)` so startup `gig` reads also use warm workers) and `defer func() { _ = stdioexec.CloseDefaultPool() }()` (and explicitly close after `server.Shutdown(shutdownCtx)` during graceful shutdown, logging any close error as a warning).

### 4. Tests & Benchmarks (`app/backend/internal/stdioexec/stdioexec_test.go`)

Write comprehensive unit/integration tests and benchmarks using Go's self-reexec / compiled helper binary pattern in `t.TempDir()` (zero external tool dependencies):

- Banner handshake (`protocol == 1`), steady-state round-trip verifying the same worker PID serves repeated requests (zero extra spawns).
- Concurrent calls under `go test -race` exceeding `MaxWorkersPerBinary` (verifying bounded worker count + semaphore waiting + zero races).
- `Dir` switching, `EnvUnset` stripping, binary `Stdin`, large stdout (>256 KiB, exceeding 64 KiB `bufio.Scanner` limit), and non-zero `ExitCode` + `*ExitError`.
- Binary replacement / mtime change (`os.Chtimes` or swapping binary on disk) triggers automatic respawn with a new worker PID.
- Unsupported binary (exits non-zero / prints non-protocol output / hangs past handshake timeout) caches `unsupported` per `Identity`, falls back transparently to cold `exec`, and automatically upgrades to warm pipe when replaced on disk with a worker-capable binary.
- Custom `Call.Env` bypasses warm pool and executes with the exact custom env via cold exec.
- Request timeout / context cancellation kills a wedged worker immediately, never returns it to the pool, and returns `context.DeadlineExceeded` / `context.Canceled`.
- Worker crash / EOF mid-request discards the dead worker, returns an error without retrying, and spawns a fresh worker on the next call.
- Idle reaper closes idle workers after a short test TTL; `Pool.Close()` terminates all workers leaving zero lingering child processes.
- Disabled `DefaultPool` executes via cold exec without probing `serve --stdio`.
- Go benchmarks (`BenchmarkPoolRun` vs `BenchmarkColdExec`) recording warm-pipe vs cold-exec round-trip latency for the PR summary.

### 5. PR Evidence Posture

Per Plan Rule 4: P1 is an internal IPC/daemon performance refactor with no observable UI or CLI output change. The PR body will include `No evidence: internal IPC/daemon performance refactor — no observable UI or CLI output change` plus the Go benchmark numbers comparing warm `--stdio` pipe latency against cold `fork+exec`.

## Affected Memory

- `hexokit/architecture/backend-packages`: (modify) Add `internal/stdioexec` row describing the pooled NDJSON v1 `--stdio` worker client, identity-keyed auto-respawn, cold-exec fallback, and daemon-opt-in `DefaultPool`; note `stdioexec.DefaultPool` routing in the `internal/gigsettings`, `internal/fabsysconfig`, `internal/hop`, and `internal/wt` summaries where relevant.
- `hexokit/daemon-lifecycle`: (modify) Document `stdioexec.EnableDefaultPool()` on `xk serve` startup and `stdioexec.CloseDefaultPool()` on graceful daemon shutdown.

## Impact

- **New files**: `app/backend/internal/stdioexec/` (pool, worker, wire protocol, default pool, `stdioexec_test.go`).
- **Modified files**:
  - `app/backend/internal/gigsettings/exec.go`
  - `app/backend/internal/fabsysconfig/fabsysconfig.go`
  - `app/backend/internal/hop/hop.go`
  - `app/backend/internal/wt/wt.go`
  - `app/backend/internal/riff/wtversion.go`
  - `app/backend/internal/riff/riff.go`
  - `app/backend/internal/autopilot/autopilot.go`
  - `app/backend/cmd/xk/serve.go`
- **Dependencies**: Go standard library only (zero new `go.mod` dependencies).
- **Backward compatibility**: 100% compatible with pre-`serve` versions of `gig`, `fab`, `hop`, `wt`; zero UI or CLI contract changes.
- **Verification**: `just lint` and `just test-backend-race` (plus `go test -bench=. ./internal/stdioexec` for PR benchmark numbers).

## Open Questions

None — all design decisions, wire protocol details, API shapes, and wiring targets are fully specified in `fab/plans/sahil/26-12-16-zero-overhead-ipc-and-custom-tmux.md` and verified against the current codebase.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Implement frozen NDJSON v1 wire protocol (`serve --stdio`, line-delimited JSON up to 16 MiB, `protocol == 1` banner within 2 s, base64 `stdin_b64`/`stdout_b64`/`stderr_b64`) with stdlib Go only | Explicitly locked in Plan § Decisions and § Frozen Contract | S:98 R:90 A:98 D:98 |
| 2 | Certain | Return `(Result, *ExitError)` when a command exits non-zero on both warm-worker and cold-exec paths | Matches `os/exec` error conventions across all 6 wired callers (`gigsettings`, `fabsysconfig`, `hop`, `wt`, `riff`, `autopilot`) while preserving `Result.ExitCode` for callers that inspect exit codes | S:90 R:90 A:95 D:92 |
| 3 | Certain | Bypass warm worker pool and run cold `exec.CommandContext` when `len(Call.Env) > 0` (e.g., `riff.runWtCreate` with `noUpstreamEnv`) | Frozen NDJSON v1 `Request` only carries `EnvUnset`, not arbitrary env additions; cold-exec preserves exact `GIT_CONFIG_*` semantics for `WorktreeNoUpstream` | S:92 R:95 A:96 D:95 |
| 4 | Certain | `DefaultPool` starts disabled and is enabled only in `cmd/xk/serve.go` (`EnableDefaultPool` / `CloseDefaultPool`) | Explicitly specified in Plan § P1 so 1-shot CLI commands and unit tests never pay worker-spawn overhead | S:98 R:95 A:98 D:98 |
| 5 | Certain | When all `MaxWorkersPerBinary` (2) slots are busy, queue callers respecting `ctx` until a worker frees instead of spawning extra cold processes | Prevents thundering-herd cold forks on 3-way fan-outs like `gigsettings.List` while strictly honoring `MaxWorkersPerBinary` and `ctx` timeouts | S:85 R:90 A:90 D:85 |
| 6 | Certain | Route only `wt` and `fab` (not `git` or `gh`) through `stdioexec.DefaultPool` in `autopilot.ExecRunner` | Explicitly specified in Plan § P1 (`git` and `gh` are not `shll` NDJSON workers) | S:98 R:95 A:98 D:98 |
| 7 | Certain | Do not silently retry a request when a worker dies mid-request (EOF / broken pipe / crash) | Explicitly locked in Plan § P1 to avoid double-executing non-idempotent commands (`wt create`, `fab config set`, etc.) | S:98 R:95 A:98 D:98 |

7 assumptions (7 certain, 0 confident, 0 tentative, 0 unresolved).
