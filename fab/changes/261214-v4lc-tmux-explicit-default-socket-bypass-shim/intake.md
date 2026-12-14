# Intake: Explicit `-L default` Socket Addressing and Real-tmux Resolution in `internal/tmux`

**Change**: 261214-v4lc-tmux-explicit-default-socket-bypass-shim
**Created**: 2026-12-14

## Origin

> User reported screenshots from both `ws-01` and `ws-02` where attempting to kill the tmux server named `default` from the HexoKit UI failed with:
> `exit status 1: rk mux guard: BLOCKED: 'tmux kill-server' without an explicit -L/-S socket. Socket resolution is -L/-S > $TMUX > TMUX_TMPDIR – inside a tmux pane this command targets the HOST server ($TMUX), even under TMUX_TMPDIR. Re-run with an explicit socket: tmux -L <scratch-name> kill-server Bypass (you are sure): RK_TMUX_GUARD=off tmux kill-server`
>
> Discussed interactively via `/fab-discuss`. Two scopes were presented:
> 1. Minimal: change `serverArgs` in `internal/tmux` to always emit `-L <server>` (including `-L default`).
> 2. Recommended (#1 + #2): always emit `-L default` in `serverArgs` AND resolve the real `tmux` binary in `internal/tmux` (sharing `findRealTmux` with `cmd/rk/tmux_guard.go`) so the daemon and CLI stop hopping through `/bin/sh` (shim) → `rk mux guard` (Go binary startup) → `syscall.Exec(real tmux)` on every single tmux subprocess call.
>
> User chose the recommended scope: "Go for recommended - proceed".

## Why

1. **Daemon self-block on `default` server teardown**: When a user clicks Kill on the `default` tmux server in HexoKit (`POST /api/servers/kill` → `tmux.KillServer("default")`), `serverArgs("default")` in `app/backend/internal/tmux/tmux.go` returns `nil` (no `-L` flag). `RunOutput` therefore invokes bare `tmux kill-server` via `PATH`. On hosts with `rk agent setup` / `rk shell-init` active, the daemon's `PATH` places `~/.local/share/rk/shims` ahead of the real `tmux`, so `rk mux guard` blocks the daemon's own command with exit status 1.
2. **Hidden per-call shim recursion overhead**: The live screenshots from both `ws-01` and `ws-02` prove that production `rk serve` daemons resolve `"tmux"` through the PATH shim. Every tmux subprocess call the daemon makes (SSE derive ticks, session/window/pane listing, control-mode attach, terminal relay, liveness probes) currently forks `/bin/sh ~/.local/share/rk/shims/tmux` → execs a fresh `rk mux guard` Go process → `syscall.Exec`s the real `tmux`.
3. **Why both fixes together (defense in depth)**:
   - Fixing `serverArgs` alone fixes the self-block and ensures HexoKit obeys its own explicit-socket rule everywhere (`tmux -L default` targets the exact same `/tmp/tmux-<uid>/default` socket as bare `tmux` when `$TMUX` is unset, and beats `$TMUX` even if it ever leaked), without relying on shim bypass.
   - Sharing real-tmux resolution in `internal/tmux` eliminates the unnecessary `sh` + Go-process hop on every daemon/CLI tmux invocation while preserving testability (only the `rk` shim is skipped; test stub `tmux` binaries on `PATH` still resolve normally).

## What Changes

### 1. Explicit `-L <server>` in `serverArgs` (`app/backend/internal/tmux/tmux.go`)

Update `serverArgs(server string) []string`:

```go
// serverArgs returns the argument prefix for commands targeting a given server.
// Always emits ["-L", server] for any non-empty server name — including
// "default" — so invocations never rely on implicit socket resolution and
// satisfy `rk mux guard`'s explicit-socket rule.
func serverArgs(server string) []string {
	if server == "" {
		return nil
	}
	return []string{"-L", server}
}
```

- Update `app/backend/internal/tmux/socket_path_test.go`: the `"default"` subtest currently asserts bare `["display-message", "-p", "#{socket_path}"]`; update it to assert `["-L", "default", "display-message", "-p", "#{socket_path}"]`.
- Add unit tests in `app/backend/internal/tmux/` verifying:
  - `serverArgs("default")` returns `["-L", "default"]`, `serverArgs("runKit")` returns `["-L", "runKit"]`, and `serverArgs("")` returns `nil`.
  - `KillServer("default")` invokes tmux with `-L default kill-server` (explicit socket, passes through `rk mux guard`).

### 2. Shared Real-tmux Binary Resolution (`app/backend/internal/tmux/binary.go` + `app/backend/cmd/rk/tmux_guard.go`)

Extract the pure real-tmux resolution logic from `app/backend/cmd/rk/tmux_guard.go` into `app/backend/internal/tmux/binary.go`:

- Export constants as the single source of truth:
  - `ShimMarker = "managed-by: rk agent-setup (tmux guard shim)"` (frozen ownership marker)
  - `ShimsRelDir = ".local/share/rk/shims"`
- Export `FindRealBinary(pathEnv, shimDir string) (string, error)`:
  - Scans `filepath.SplitList(pathEnv)` in order.
  - Skips empty entries (POSIX cwd).
  - Skips entries whose `filepath.Clean(dir)` matches `filepath.Clean(shimDir)` (when `shimDir != ""`).
  - Checks `os.Stat(filepath.Join(dir, "tmux"))` for executable regular file (`info.Mode().IsRegular() && info.Mode().Perm()&0o111 != 0`).
  - Sniffs the first 512 bytes for `ShimMarker` or `"tmux-guard"` (catches relocated or legacy shim copies).
  - Returns the first surviving candidate path, or an error (`no real tmux found on PATH (the rk shim itself is excluded); install tmux or fix PATH ordering`).
- Export `ResolveBinary(env []string) string` (or `BinaryForEnv(env []string) string` + `Binary() string`):
  - Resolves `PATH` from `env` when non-nil (falling back to `os.Getenv("PATH")` if `PATH=` is absent in `env`), or `os.Getenv("PATH")` when `env == nil`.
  - Resolves `shimDir` from `os.UserHomeDir()` joined with `ShimsRelDir` (empty if home cannot be determined — marker sniffing still guards against the shim).
  - Caches positive resolutions keyed by `(pathEnv, shimDir)` behind a `sync.RWMutex` so production calls avoid repeated `stat`+head-read overhead while tests using `t.Setenv("PATH", ...)` or custom `RunOpts.Env` remain completely isolated. Never caches negative lookups so installing `tmux` takes effect immediately.
  - Falls back to `"tmux"` when `FindRealBinary` returns an error so `exec.CommandContext` preserves standard `exec.ErrNotFound` semantics.
- Wire `cmd/rk/tmux_guard.go` to delegate to `tmux`:
  - `const tmuxShimMarker = tmux.ShimMarker`
  - `const rkShimsRelDir = tmux.ShimsRelDir`
  - `findRealTmux(pathEnv, shimDir)` calls `tmux.FindRealBinary(pathEnv, shimDir)` and prefixes `"rk mux guard: "` on error so existing error-message contracts and `tmux_guard_test.go` / `doctor.go` stay byte-compatible.

### 3. Route Backend `tmux` Exec Sites Through `tmux.Binary()` / `tmux.ResolveBinary`

Update the backend subprocess sites that invoke `"tmux"` directly so none of them pay the `sh` → `rk mux guard` hop:

1. `app/backend/internal/tmux/run.go` (`newRunCmd`): use `ResolveBinary(cmd.Env)` instead of `"tmux"` — covers every `Run`/`RunOutput` caller across `internal/tmux`, `internal/daemon`, `internal/riff`, `cmd/rk`, etc.
2. `app/backend/internal/tmux/tmux.go` (`probeServerAlive`, line ~4283): use `Binary()` instead of `"tmux"`.
3. `app/backend/internal/tmuxctl/client.go` (3 sites: `productionDial`, `resolveBootstrap`, `createAnchor`): use `tmux.Binary()` instead of `"tmux"`.
4. `app/backend/api/terminals_ws.go` (terminal attach relay, line ~733): use `tmux.Binary()` instead of `"tmux"`.
5. `app/backend/cmd/rk/gui_supervise.go` (line ~123): use `tmux.Binary()` instead of `"tmux"`.

Note: `CurrentVersion(ctx)` in `app/backend/internal/tmux/version.go` calls `RunOutput` and automatically gets the real binary too (same binary `rk` runs, without the shim hop). `attachArgv` in `api/terminals_ws.go` and `tmuxctl/client.go`'s `-L` checks for `"default"` do not invoke `kill-server` and have pinned unit tests (`terminals_ws_test.go:1140`), so leaving those argv builders untouched avoids unnecessary churn.

### 4. Tests

- Unit tests in `app/backend/internal/tmux/binary_test.go`:
  - `FindRealBinary` skips shim dir, skips relocated shim by marker and by `"tmux-guard"`, skips empty `PATH` entries, resolves a plain test stub `tmux`, and errors when only the shim exists.
  - `ResolveBinary` bypasses a shim placed ahead of a real/stub `tmux` on `PATH`, respects custom `PATH` in `env` slice, caches positive lookups, does not cache failures, and falls back to `"tmux"` when missing.
  - End-to-end `RunOutput` test with a shim ahead of a stub `tmux` on `PATH` proving `RunOutput` invokes the stub directly without invoking the shim.
- Update `app/backend/internal/tmux/socket_path_test.go` for explicit `-L default`.
- Add `KillServer("default")` test proving explicit `-L default kill-server` argv is emitted (and would pass `rk mux guard`).
- Run `just lint`, `just test-backend`, and `go test -race` on touched packages.

## Affected Memory

- `run-kit/architecture/tmux-runner`: (modify) Update `serverArgs` behavior (always `-L <server>`, including `"default"`), document `FindRealBinary`/`Binary`/`ResolveBinary` real-tmux resolution in `internal/tmux` skipping the `rk` shim, and update the `CurrentVersion` note.
- `run-kit/tmux-guard-shim`: (modify) Note that `findRealTmux` delegates to the shared `tmux.FindRealBinary` helper in `internal/tmux` so `rk`'s own subprocess calls skip the shim directly.

## Impact

- **Backend packages**: `app/backend/internal/tmux/` (`tmux.go`, `run.go`, new `binary.go`, `binary_test.go`, `socket_path_test.go`, `tmux_test.go`), `app/backend/internal/tmuxctl/client.go`, `app/backend/api/terminals_ws.go`, `app/backend/cmd/rk/tmux_guard.go`, `app/backend/cmd/rk/gui_supervise.go`.
- **No frontend / desktop / API schema / CLI flag changes**: Pure backend fix. `POST /api/servers/kill` with `{"name": "default"}` now succeeds when the tmux guard shim is installed on `PATH`.
- **PR Evidence**: Backend-only bug fix (no CLI output format change, no UI/shell change); verify with Go tests (including shim-ahead-of-tmux test) and note whether UI/CLI demo applies. Wait — since clicking Kill on `default` in the UI was the user-visible failure reported, note in PR evidence whether a backend test or demo applies per Constitution § PR Evidence.

## Open Questions

None — all design choices were settled in discussion.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Always emit `["-L", server]` in `serverArgs(server)` for any non-empty server name, including `"default"` | Discussed — user chose recommended scope; in tmux `-L default` targets the identical default socket when `$TMUX` is unset and satisfies `rk mux guard` | S:95 R:95 A:95 D:95 |
| 2 | Certain | Extract `FindRealBinary` (marker + shim-dir + `"tmux-guard"` sniff) into `internal/tmux` and have `cmd/rk/tmux_guard.go` delegate to it | Discussed — user chose recommended scope; single source of truth avoids duplicating shim-sniffing rules | S:95 R:90 A:95 D:95 |
| 3 | Confident | Cache positive `ResolveBinary` results by `(pathEnv, shimDir)` key with `sync.RWMutex`, never caching failures, and fall back to `"tmux"` on error | Avoids per-call stat/read overhead in daemon while preserving `t.Setenv("PATH", ...)` and custom `RunOpts.Env` isolation in tests and `exec.ErrNotFound` error behavior | S:80 R:95 A:90 D:85 |
| 4 | Confident | Update all 5 backend direct `"tmux"` exec sites (`run.go`, `tmux.go` probe, `tmuxctl/client.go`, `api/terminals_ws.go`, `cmd/rk/gui_supervise.go`) to use `tmux.Binary()` / `tmux.ResolveBinary` | Complete elimination of daemon/CLI shim hops across the entire production backend; only 5 files affected | S:85 R:95 A:95 D:85 |
| 5 | Confident | Leave `attachArgv` (`api/terminals_ws.go`) and `tmuxctl/client.go`'s `socket != "default"` argv checks unchanged | Neither runs `kill-server`, both now invoke real `tmux` directly via `tmux.Binary()`, and `terminals_ws_test.go` pins `attachArgv("default", ...)` | S:75 R:95 A:90 D:80 |

5 assumptions (2 certain, 3 confident, 0 tentative, 0 unresolved).
