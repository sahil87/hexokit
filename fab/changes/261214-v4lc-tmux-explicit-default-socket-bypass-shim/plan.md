# Plan: Explicit `-L default` Socket Addressing and Real-tmux Resolution in `internal/tmux`

**Change**: 261214-v4lc-tmux-explicit-default-socket-bypass-shim
**Intake**: `intake.md`

## Requirements

### run-kit: tmux Runner & Guard Shim

#### R1: Explicit `-L <server>` prefix for `"default"`
`serverArgs(server string)` in `app/backend/internal/tmux/tmux.go` MUST return `[]string{"-L", server}` for every non-empty server name, including `"default"`, and `nil` only when `server == ""`.

- **GIVEN** `server == "default"`
- **WHEN** `serverArgs("default")` or `KillServer("default")` runs
- **THEN** the emitted tmux argv carries `["-L", "default", ...]` (for `KillServer`, `["-L", "default", "kill-server"]`)
- **AND** `rk mux guard` allows the invocation because an explicit `-L` socket flag is present

- **GIVEN** `server == ""`
- **WHEN** `serverArgs("")` runs
- **THEN** it returns `nil`

#### R2: Shared real-tmux resolution skipping the `rk` guard shim
`app/backend/internal/tmux/binary.go` SHALL export `ShimMarker`, `ShimsRelDir`, `FindRealBinary(pathEnv, shimDir string) (string, error)`, `ResolveBinary(env []string) string`, and `Binary() string`.
`FindRealBinary` MUST scan `filepath.SplitList(pathEnv)` in order, skipping empty entries, entries cleaning equal to `shimDir` (when non-empty), non-regular/non-executable candidates, and any candidate whose first 512 bytes contain `ShimMarker` or `"tmux-guard"`.
`ResolveBinary(env)` MUST resolve `PATH` from `env` when non-nil (falling back to `os.Getenv("PATH")` only when `env` carries no `PATH=` entry) or `os.Getenv("PATH")` when `env == nil`, cache positive hits keyed by `(pathEnv, shimDir)` safely under concurrent access (`sync.RWMutex`), never cache failures, and fall back to `"tmux"` when no real binary is found.

- **GIVEN** `PATH` places the `rk` shim dir ahead of a directory containing a real (or test stub) `tmux` binary
- **WHEN** `FindRealBinary` or `ResolveBinary` runs
- **THEN** it returns the path to the real/stub `tmux` binary and never returns the shim

- **GIVEN** a relocated copy of the `rk` shim outside `shimDir` ahead of a real `tmux` on `PATH`
- **WHEN** `FindRealBinary` runs
- **THEN** head-sniffing skips the relocated shim and resolves the real `tmux`

- **GIVEN** `PATH` contains only the `rk` shim and no real `tmux`
- **WHEN** `FindRealBinary` runs
- **THEN** it returns an error mentioning `"no real tmux"`
- **AND** `ResolveBinary` falls back to `"tmux"` without caching the miss

#### R3: Single owner for shim resolution (`cmd/rk/tmux_guard.go`)
`app/backend/cmd/rk/tmux_guard.go` MUST reference `tmux.ShimMarker`, `tmux.ShimsRelDir`, and delegate `findRealTmux(pathEnv, shimDir)` to `tmux.FindRealBinary(pathEnv, shimDir)`, preserving the `"rk mux guard: "` error prefix so existing CLI/doctor error messages and tests remain unchanged.

- **GIVEN** `rk mux guard` or `rk doctor` calls `findRealTmux`
- **WHEN** `PATH` has a shim ahead of a real `tmux` or no real `tmux`
- **THEN** `findRealTmux` behaves identically to before while sharing the single implementation in `internal/tmux`

#### R4: Backend `tmux` exec sites invoke the resolved real binary
All production backend `exec.CommandContext(..., "tmux", ...)` call sites (`internal/tmux/run.go` `newRunCmd`, `internal/tmux/tmux.go` `probeServerAlive`, `internal/tmuxctl/client.go` `productionDial`/`resolveBootstrap`/`createAnchor`, `api/terminals_ws.go` relay attach, `cmd/rk/gui_supervise.go` `guiRunTmux`) MUST use `tmux.ResolveBinary(cmd.Env)` (in `newRunCmd`) or `tmux.Binary()` instead of bare `"tmux"`.

- **GIVEN** the `rk` tmux guard shim is installed ahead of real `tmux` on `PATH`
- **WHEN** `tmux.RunOutput` (or `KillServer("default")`) runs
- **THEN** the subprocess executes the real `tmux` directly without executing the shim script

### Design Decisions

#### Always emit `-L default` in `serverArgs` and resolve real `tmux` in `internal/tmux`
**Decision**: Remove the `"default"` omission from `serverArgs` so every non-empty server name carries `["-L", server]`, and extract `FindRealBinary` into `internal/tmux` (`binary.go`) with `(pathEnv, shimDir)`-keyed positive caching for `Run`/`RunOutput` and the remaining direct backend `tmux` exec sites.
**Why**: Omitting `-L` for `"default"` caused `KillServer("default")` to emit bare `tmux kill-server`, which `rk mux guard` blocked on hosts with the PATH shim installed (`ws-01`, `ws-02`). It also revealed that every daemon tmux call was paying a `/bin/sh` → `rk mux guard` (Go runtime startup) → `syscall.Exec(tmux)` hop. Explicit `-L default` matches tmux's own default socket label while satisfying the guard independently of shim bypass; shared real-tmux resolution eliminates the per-call overhead without duplicating shim-sniffing logic or breaking test stubs on `PATH`.
**Rejected**: Patching only `KillServer` (leaves `"default"` inconsistent across `tmuxExecServer` and still pays the shim hop on every daemon call); bypassing the shim without fixing `serverArgs` (leaves `rk` violating its own explicit-socket invariant if `tmux` is externally wrapped); globally stripping the shims dir from `os.Setenv("PATH", ...)` in `rk serve` (would silently remove the guard from user/agent shells spawned from daemon-born servers).
*Introduced by*: 261214-v4lc-tmux-explicit-default-socket-bypass-shim

## Tasks

### Phase 1: Core Implementation

- [x] T001 Create `app/backend/internal/tmux/binary.go` with `ShimMarker`, `ShimsRelDir`, `FindRealBinary`, `ResolveBinary`, and `Binary` (with `(pathEnv, shimDir)`-keyed `sync.RWMutex` positive-hit cache) <!-- R2 -->
- [x] T002 Update `serverArgs` in `app/backend/internal/tmux/tmux.go` to emit `["-L", server]` for all non-empty server names including `"default"` <!-- R1 -->

### Phase 2: Integration

- [x] T003 Delegate `tmuxShimMarker`, `rkShimsRelDir`, and `findRealTmux` in `app/backend/cmd/rk/tmux_guard.go` to `internal/tmux` <!-- R3 -->
- [x] T004 Route all backend direct `"tmux"` exec sites (`app/backend/internal/tmux/run.go`, `app/backend/internal/tmux/tmux.go`, `app/backend/internal/tmuxctl/client.go`, `app/backend/api/terminals_ws.go`, `app/backend/cmd/rk/gui_supervise.go`) through `ResolveBinary`/`Binary` <!-- R4 -->

### Phase 3: Tests

- [x] T005 Add unit tests in `app/backend/internal/tmux/binary_test.go`, update `app/backend/internal/tmux/socket_path_test.go`, and add `serverArgs`/`KillServer("default")` regression tests in `app/backend/internal/tmux/tmux_test.go` <!-- R1, R2, R4 -->

## Acceptance

### Functional Completeness

- [x] A-001 R1: `serverArgs("default")` returns `["-L", "default"]`, `serverArgs("runKit")` returns `["-L", "runKit"]`, and `serverArgs("")` returns `nil`
- [x] A-002 R2: `tmux.FindRealBinary`, `tmux.ResolveBinary`, and `tmux.Binary` exist in `app/backend/internal/tmux/binary.go` and skip the `rk` shim by directory and head-sniffing
- [x] A-003 R3: `cmd/rk/tmux_guard.go` delegates shim constants and `findRealTmux` to `internal/tmux` with existing error wording preserved
- [x] A-004 R4: All 5 production backend `"tmux"` exec sites use `tmux.ResolveBinary` or `tmux.Binary` instead of literal `"tmux"`

### Behavioral Correctness

- [x] A-005 R1: `KillServer("default")` passes `["-L", "default", "kill-server"]` and succeeds even when the `rk` tmux guard shim is first on `PATH`
- [x] A-006 R2: `ResolveBinary` respects a custom `PATH` in `RunOpts.Env` and reflects `t.Setenv("PATH", ...)` changes across tests without cross-test cache pollution

### Scenario Coverage

- [x] A-007 R2: `binary_test.go` exercises shim-first `PATH`, relocated shim head-sniffing (`ShimMarker` and `"tmux-guard"`), empty `PATH` segments, plain test stub resolution, positive cache hits, uncached misses, and end-to-end `RunOutput` bypassing a shim
- [x] A-008 R1: `socket_path_test.go` and `tmux_test.go` verify `-L default` argv for `SocketPath("default")` and `KillServer("default")`

### Edge Cases & Error Handling

- [x] A-009 R2: When no real `tmux` exists on `PATH`, `FindRealBinary` returns a `"no real tmux"` error and `ResolveBinary` falls back to `"tmux"` without caching the failure

### Code Quality

- [x] A-010 Pattern consistency: All subprocess calls continue using `exec.CommandContext` with explicit argv slices and caller-owned timeouts (Constitution §I), and pass `just lint` + `go test -race`
- [x] A-011 No unnecessary duplication: Shim-sniffing and real-tmux PATH-walking logic live once in `internal/tmux/binary.go`

## Notes

- Check items as you review: `- [x]`
- All acceptance items must pass before `/fab-continue` (hydrate)

## Deletion Candidates

None — duplicate shim-resolution bodies in `app/backend/cmd/rk/tmux_guard.go` were replaced in place by thin delegation wrappers still referenced across `cmd/rk` (`doctor.go`, `browse.go`, `agent_setup.go`, `tmux_guard_test.go`).

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Confident | Key the positive resolution cache by `(pathEnv, shimDir)` and clear nothing on test `t.Setenv("PATH", ...)` since each `t.TempDir()` produces a distinct `pathEnv` | Zero extra test hooks needed, thread-safe under `-race`, and handles `RunOpts.Env` overrides cleanly | S:85 R:95 A:90 D:90 |

1 assumption (0 certain, 1 confident, 0 tentative).
