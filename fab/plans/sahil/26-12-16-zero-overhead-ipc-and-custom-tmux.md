# Zero-Overhead IPC (`--stdio` NDJSON Workers, Hook Batching, In-Process MCP) & Custom `sahil87/tmux`

> Plan doc, written 2026-12-16 from a `/fab-discuss` session in `hexokit` (HEAD `32086abc7`).
> Spans **`hexokit`** (`/home/sahil/code/sahil87/hexokit`), **`gig`** (`/home/sahil/code/sahil87/gig`),
> **`fab-kit`** (`/home/sahil/code/sahil87/fab-kit`), **`hop`** (`/home/sahil/code/sahil87/hop`),
> **`wt`** (`/home/sahil/code/sahil87/wt`), **`shll`** (`/home/sahil/code/sahil87/shll`),
> and a new **`sahil87/tmux`** fork of `tmux/tmux` (`/home/sahil/code/sahil87/tmux`, based on `3.8a`).
>
> **Status (2026-12-16).** Ready for unattended overnight operator execution.
> Wave 1 launches **6 repos in parallel** (`P1` in `hexokit`, `G1` in `gig`, `F1` in `fab-kit`,
> `H1` in `hop`, `W1` in `wt`, and `TM1` in `sahil87/tmux`) with zero cross-repo release gates.
> Every change is independently ship-safe and backward-compatible with older binaries and stock `tmux`.

---

## Problem

HexoKit orchestrates an entire suite of Go CLIs (`gig`, `fab`, `hop`, `wt`, `xk` itself) plus `tmux`.
Today almost every boundary pays cold `fork+exec` + repeated work:

1. **Cold `fork+exec` to every `shll` Go binary.**
   Every read/write to `gig`, `fab`, `hop`, and `wt` spawns a fresh Go process (3–16 ms on Linux,
   15–50 ms on macOS), often in serial chains (`hop config where` → `hop ls`; `fab config show` →
   `explain` → per-key `show`; `gigsettings` 3-way fan-out + post-write re-read; `wt open --list`
   on every `GET /api/open-apps` and again on `POST /api/open`).
2. **Tmux subprocess storm on every SSE derive pass.**
   `FetchSessions` (`internal/sessions/sessions.go` + `internal/tmux/tmux.go:2504–2518`) spawns
   **`2 + 2×S` cold `tmux` subprocesses** per derive pass (`list-sessions` + `list-clients` +
   per-session `list-windows` + per-session `list-panes` = 22 forks for 10 sessions). Meanwhile,
   `internal/tmuxctl` already holds a persistent control-mode connection open to every managed
   server — and refuses to send commands on it (`writeGuardedPTY`).
3. **Hidden subprocess storm on every agent hook fire (`cmd/xk/agent_hook.go`).**
   `xk agent hook` is a short-lived CLI spawned by Claude/Codex/Pi on every `tool_start`, `idle`,
   `waiting`, and `session_end`. Today a single hook fire spawns **`gig chat stats <ref> --json`**
   synchronously (violating Constitution III's hot-path rule) **plus up to 8 sequential `tmux`
   subprocesses** (`show-options` × 3–4, `set-option`/`-u` × 3–4).
4. **Self-exec on every `/mcp` tool call (`internal/mcp/exec.go`).**
   Even when `/mcp` runs inside the daemon, every MCP tool call forks `os.Executable()` (`hexokit`
   spawning a cold `hexokit`) because `cmd/xk/` uses 144 package-level Cobra flag globals. That
   child cannot share the daemon's warm `gig`/`fab`/`hop`/`wt` pipes or persistent `tmux` pipe —
   so every MCP call reverts to cold execs all the way down.
5. **Stock `tmux` blind spots force 12-second polling and PTY hacks.**
   - `set-option` (`@rk_*`) is invisible to stock tmux control mode, so external writes (`xk agent
     hook`, `fab`, `xk tab`, CLI) wait up to `safetyPollInterval` (**12 s**) unless an HTTP handler
     explicitly calls `wake()`.
   - Stock tmux control mode requires a PTY (`creack/pty`) + a fake `_rk-ctl` bootstrap anchor
     session, and tmux ≥3.7 breaks `send-keys` when a read-only control client wins
     `cmd_find_best_client` recency (`internal/tmuxctl/client.go:394`).

---

## Goal

| Path | Before | After |
|---|---|---|
| Daemon → `gig` / `fab` / `hop` / `wt` | 3–50 ms cold `fork+exec` per call | **~0.2–0.5 ms** over persistent `--stdio` NDJSON pipe (auto-respawns on binary upgrade; cold-exec fallback) |
| `FetchSessions` (10 sessions) | 22 cold `tmux` forks (~60–300 ms) | **4 global `-a` queries over persistent `tmux -C` pipe (~1 ms)** |
| `xk agent hook` (per tool call / turn) | `gig chat stats` + up to 8 `tmux` forks | **0 `gig` calls, 1 `tmux` read + 1 batched `tmux` write**; daemon computes `ChatStats` asynchronously over warm `gig --stdio` |
| Daemon `/mcp` tool call | Cold `hexokit` self-exec + cold sub-tools | **In-process dispatch** reusing daemon's warm `--stdio` workers + `tmux -C` pipe (race-tested) |
| External `@rk_*` option write → SSE & `ChatStats` | Up to **12 s** (`safetyPollInterval`) | **<1 ms** via `%option-changed` in `sahil87/tmux` (feature-detected, graceful fallback on stock `tmux`) |

---

## Decisions Already Taken (Do Not Reopen at Intake)

| Decision | Choice | Why |
|---|---|---|
| Inter-tool binding mechanism | **Persistent `--stdio` NDJSON worker (`<tool> serve --stdio`)** — NOT Go module imports | Preserves Constitution III (*independent binary upgrades without rebuilding `hexokit`*) while dropping RPC latency to ~0.2–0.5 ms |
| Cross-repo protocol sharing | **Frozen 20-line NDJSON v1 wire contract** implemented standalone in each tool (~100 lines stdlib Go) — NOT a shared Go module tag dependency | Eliminates `GOPROXY` release gates so all 4 sibling repos + `hexokit` run in parallel in Wave 1 with zero coupling |
| Worker caching scope | **Defer worker-internal caching** (keep `--stdio` workers stateless per request for now) | User approved recommendations **#1, #3, #4** plus tmux improvements; `--stdio` workers can add internal caches in a future change without protocol changes |
| Compatibility with older binaries | **`internal/stdioexec` probes `serve --stdio` once per binary `(path, size, mtime)` and falls back silently to cold `exec.CommandContext`** | Every repo ships and passes CI independently in any order; upgrading a tool binary automatically activates the warm pipe on the next call |
| `xk agent hook` `ChatStats` | **Move `ChatStats` derivation out of `xk agent hook` into the daemon**; keep `@rk_pane_step_start` stamped by the hook inside its single batched tmux write | Honors Constitution III (zero `gig` runs on hot paths), preserves exact step-start timestamps, and lets the daemon use its warm `gig --stdio` + `tmux -C` pipes |
| MCP self-exec (`internal/mcp/exec.go`) | **Refactor `cmd/xk/` to `newRootCmd()` factory + per-command option structs** and run `/mcp` in-process inside the daemon; keep `Executor` subprocess fallback for stub-Exe tests | Eliminates `os.Executable()` self-exec so MCP calls inherit warm workers & `tmux -C` pipe; updates `docs/specs/mcp.md` Principle 8 |
| Custom `tmux` repo home | **`sahil87/tmux`** (GitHub fork of `tmux/tmux`, branch `hexokit` on top of `3.8a`) | Clean git rebase onto upstream tags, owns its own 4-platform static release CI, keeps `sahil87/shll` releases pure |
| Custom `tmux` patches | **Only 2 surgical patches**: (1) `%option-changed` for `@*` user options (opt-in client flag `option-notify`), (2) `no-target` / no-PTY control-mode client flag + `#{hexokit_features}` capability variable | Highest ROI, minimal rebase surface, 100% upstream-compatible for normal clients; **do NOT touch `api/terminals_ws.go` PTY attach** |
| Managed `tmux` in `shll` | Once `sahil87/tmux` release is live, **`shll` installs `sahil87/tmux` unconditionally** into `~/.local/share/shll/libexec/tmux/current/tmux` + `bin/tmux` | Ensures custom `hexokit_features` are active even on hosts that already have stock Homebrew `tmux 3.8a` |

---

## Frozen Contract: `serve --stdio` NDJSON v1 Wire Protocol

Every tool implementing `serve --stdio` (`gig`, `fab`, `hop`, `wt`) and `hexokit/internal/stdioexec`
MUST conform to this exact contract:

### 1. CLI Invocation
- Hidden Cobra subcommand: `<tool> serve --stdio` (`Hidden: true`, `SilenceUsage: true`, `SilenceErrors: true`).
- Must NOT appear in `--help` or `help-dump` output (preserves toolkit standards).
- Reject `--stdio` absent with exit code `2` (usage error).

### 2. Framing & Stream Isolation
- Immediately on entry into `serve --stdio`:
  - Save original `protoIn := os.Stdin` and `protoOut := os.Stdout`.
  - Redirect `os.Stdout` to `os.Stderr` (or `/dev/null`) before entering the request loop so stray writes outside a request can never corrupt NDJSON framing.
- Use `bufio.NewReaderSize(protoIn, 64*1024)` with `ReadBytes('\n')` bounded at **16 MiB** per line (never `bufio.Scanner`'s 64 KiB default).
- Every message is a single compact JSON object followed by `\n`.

### 3. Startup Banner (Worker → Client, Line 1)
```json
{"protocol":1,"tool":"gig","version":"0.4.2"}
```
Emitted immediately on startup and flushed before reading stdin. If the process exits before printing a valid `protocol == 1` banner, the client treats the binary as pre-`serve` and falls back to cold `exec`.

### 4. Request (Client → Worker)
```json
{"id":1,"args":["preset","ls","--json"],"dir":"/home/user","stdin_b64":"","env_unset":["TMUX","TMUX_PANE"],"timeout_ms":5000}
```
```go
type Request struct {
    ID        uint64   `json:"id"`
    Args      []string `json:"args"`
    Dir       string   `json:"dir,omitempty"`
    Stdin     []byte   `json:"stdin_b64,omitempty"`
    EnvUnset  []string `json:"env_unset,omitempty"`
    TimeoutMS int      `json:"timeout_ms,omitempty"`
}
```
Note: Go's `encoding/json` marshals/unmarshals `[]byte` as standard base64 automatically, giving byte-exact fidelity for arbitrary binary/ANSI/non-UTF-8 payloads.

### 5. Response (Worker → Client)
```json
{"id":1,"exit_code":0,"stdout_b64":"...","stderr_b64":"..."}
```
```go
type Response struct {
    ID       uint64 `json:"id"`
    ExitCode int    `json:"exit_code"`
    Stdout   []byte `json:"stdout_b64,omitempty"`
    Stderr   []byte `json:"stderr_b64,omitempty"`
}
```

### 6. Per-Request Execution Semantics (Sequential, 1 Request at a Time per Worker)
1. **Recursive guard**: if `len(req.Args) > 0 && req.Args[0] == "serve"`, respond immediately with `exit_code: 2` and stderr `"serve cannot be invoked recursively"`.
2. **Stdio capture**: create `os.Pipe()` pairs for stdout and stderr with concurrent drain goroutines (capped at 16 MiB) so BOTH `cmd.OutOrStdout()`/`cmd.ErrOrStderr()` AND raw `fmt.Println`/`os.Stdout`/`os.Stderr` AND inherited child subprocess output are captured cleanly without pipe deadlock. Restore `os.Stdin`/`os.Stdout`/`os.Stderr` on `defer`.
3. **Working directory**: if `req.Dir != ""`, `os.Chdir(req.Dir)` (on error → respond `exit_code: 1`, stderr `err.Error()`); restore original cwd on `defer`.
4. **Environment unset**: for each name in `req.EnvUnset`, save `(old, existed := os.LookupEnv(name))`, call `os.Unsetenv(name)`, and restore on `defer`.
5. **Context & timeout**: if `req.TimeoutMS > 0`, `ctx, cancel := context.WithTimeout(context.Background(), time.Duration(req.TimeoutMS)*time.Millisecond)`; pass via `cmd.SetContext(ctx)`.
6. **Fresh command tree**: construct a brand-new `newRootCmd(req.Args)` per request, bind `cmd.SetArgs(req.Args)`, `cmd.SetIn`, `cmd.SetOut`, `cmd.SetErr`, execute, and map returned error to the tool's exact CLI exit code (same mapping as `main()`).
7. **No `os.Exit` inside `RunE`**: audit every subcommand invoked by hexokit (and ideally all subcommands) so non-zero exits return the tool's `exitCodeError` instead of calling `os.Exit` (which would kill the worker).
8. **Panic containment**: recover panics around request execution, send `exit_code: 1` with panic message on stderr, flush, and **exit the worker process** (exit 1) so the client respawns a clean worker rather than reusing potentially corrupted state.
9. **Clean shutdown**: EOF on `protoIn` → exit `0`.

---

## Execution Plan, Dependencies & Parallelism

### Master Table

| ID | Repo | Summary | Depends On | Size | Wave / Notes |
|---|---|---|---|---|---|
| **P1** | `hexokit` | Add `internal/stdioexec` pooled NDJSON v1 client (upgrade auto-respawn, idle reaper, timeout kill, cold-exec fallback) + wire into `gigsettings`, `fabsysconfig`, `hop`, `wt`, `riff`, `autopilot`, `serve` shutdown | — | L | **Wave 1 (parallel across repos)** |
| **G1** | `gig` | Add hidden `gig serve --stdio` NDJSON v1 worker + `os.Exit` audit + round-trip & benchmark tests | — | M | **Wave 1 (parallel)** |
| **F1** | `fab-kit` | Add hidden `fab serve --stdio` NDJSON v1 worker in `src/go/fab/` + `os.Exit` audit + tests | — | M | **Wave 1 (parallel)** |
| **H1** | `hop` | Add hidden `hop serve --stdio` NDJSON v1 worker in `src/cmd/hop/` + `os.Exit` audit + tests | — | M | **Wave 1 (parallel)** |
| **W1** | `wt` | Extract `newRootCmd()` + add hidden `wt serve --stdio` NDJSON v1 worker in `src/cmd/wt/` + `os.Exit` audit + tests | — | M | **Wave 1 (parallel)** |
| **TM1** | `sahil87/tmux` | Fork `tmux/tmux` (`3.8a`) → `sahil87/tmux`, add `%option-changed` (`option-notify`), `no-target`/no-PTY control-mode flag, `#{hexokit_features}` format var, 4-platform static CI release workflow, cut `v3.8a-hk1` | — | L | **Wave 1 (parallel)** |
| **P2** | `hexokit` | Collapse `FetchSessions` (`2 + 2×S` → `4` global `-a` calls) + persistent per-server `tmux -C` command pipe with subprocess fallback (daemon-enabled) | `P1` | L | **Wave 2 (serialized in `hexokit`)** |
| **P3** | `hexokit` | Batch `cmd/xk/agent_hook.go` tmux reads/writes (8–10 forks → 1 read + 1 write) + move `gigfacts.ChatStats` derivation out of hook into daemon async worker | `P2` | M | **Wave 3 (serialized in `hexokit`)** |
| **P4** | `hexokit` | Refactor `cmd/xk/` to `newRootCmd()` factory (remove 144 package-level flag globals) + wire in-process MCP dispatch in `internal/mcp` (race-tested) + update `docs/specs/mcp.md` | `P3` | L | **Wave 4 (serialized in `hexokit`)** |
| **P5** | `hexokit` | Feature-detect `#{hexokit_features}` (`option-notify`, `no-target`, `no-pty`) in `internal/tmux` + `internal/tmuxctl`; handle `%option-changed` → instant SSE wake + instant `ChatStats` trigger; no-PTY / anchor-free control dial with stock fallback | `P4`, `TM1` | M | **Wave 5 (after `P4` + `TM1`)** |
| **SH1** | `shll` | Point managed `tmux` installer at `sahil87/tmux` releases (`v3.8a-hk1`), install unconditionally into `shll/libexec/tmux/current/tmux` + `bin/tmux`, surface `hexokit_features` in `shll doctor` | `TM1` release live | M | **Wave 2+ (parallel with `P2`–`P5`, once `TM1` release is live)** |

### Dependency Graph

```
Wave 1 (6 repos in parallel!)              Wave 2               Wave 3               Wave 4               Wave 5
─────────────────────────────              ──────               ──────               ──────               ──────
[P1: hexokit internal/stdioexec] ───────▶ [P2: tmux -a + -C] ─▶ [P3: agent_hook] ──▶ [P4: in-proc MCP] ──▶ [P5: custom tmux
[G1: gig serve --stdio]                                                                                     capabilities]
[F1: fab serve --stdio]                                                                                       ▲
[H1: hop serve --stdio]                                                                                       │
[W1: wt serve --stdio]                                                                                        │
[TM1: sahil87/tmux fork + patches + release] ─────────────────────────────────────────────────────────────────┤
                                               └──▶ [SH1: shll managed sahil87/tmux]
```

> **Key serialization invariant:** Inside `hexokit`, `P1 → P2 → P3 → P4 → P5` MUST run strictly
> one at a time on `main` (each merges before the next branches) so there are zero merge conflicts
> in `cmd/xk/serve.go`, `internal/tmux/`, and `internal/sessions/`. All 5 other repos (`gig`,
> `fab-kit`, `hop`, `wt`, `sahil87/tmux`, then `shll`) run completely in parallel with `hexokit`.

---

## Operator Unattended Execution Rules

1. **Autonomy**: All design decisions are locked above. Execute each unit through `/fab-fff` (or direct PR + CI merge for `sahil87/tmux` which does not use fab-kit) without asking for confirmation.
2. **Pull latest `main` first**: Before starting any sibling repo unit (`G1`, `F1`, `H1`, `W1`, `SH1`), `git fetch origin && git pull --ff-only origin main` (note `gig` and `shll` were behind `origin/main` at plan time).
3. **Never touch live `xk serve` or user's tmux server**: Always use `just lint`, `just test-backend-race`, `just test-frontend`, `just test-e2e` in `hexokit` and `go test -race ./...` in sibling repos.
4. **PR Evidence**:
   - `P1`–`P5` are internal IPC/daemon performance refactors with no UI or CLI-output changes. Include `No evidence: internal IPC/daemon performance refactor — no observable UI or CLI output change` in PR bodies, plus Go benchmark / latency before-vs-after numbers in the PR summary.
5. **Failure isolation**: If any independent track fails after bounded rework (e.g., macOS runner quirk in `TM1` CI, or a tricky Cobra edge case in `P4`), record exact diagnostics on that tracked item and **do not stall independent tracks**:
   - `G1`, `F1`, `H1`, `W1` are mutually independent.
   - `P1 → P2 → P3 → P4` NEVER depend on `TM1` or `SH1` and deliver ~90% of the total latency win on stock tmux alone!
   - If `P4` blocks, `P5` can still branch from `P3` once `TM1` is ready.
6. **Verify end-to-end fast path locally without waiting for GitHub Releases**:
   - In `P1`'s integration tests, compile a tiny Go test binary implementing the NDJSON v1 protocol (testing banner, round-trip, `dir`, `env_unset`, `stdin`, binary-mtime auto-respawn, timeout kill, panic respawn, and unsupported-binary cold fallback).
   - After `G1`/`F1`/`H1`/`W1` merge, run a smoke test placing freshly built local `gig`/`fab`/`hop`/`wt` binaries first on `PATH` and verifying `P1`'s pool hits the warm pipe (0 cold execs after startup!).

---

## Detailed Unit Specs

### `G1` — `gig`: Hidden `gig serve --stdio` NDJSON v1 Worker

**Target repo:** `/home/sahil/code/sahil87/gig` (Wave 1, parallel)
**Proposed change slug:** `gig-serve-stdio-worker`

1. Add `src/cmd/gig/serve_stdio.go` registering hidden `serve` command with `--stdio` flag (`Hidden: true`) inside `newRootCmd` (`src/cmd/gig/main.go`).
2. Implement the Frozen NDJSON v1 protocol above:
   - Banner: `{"protocol":1,"tool":"gig","version":version}`.
   - Per request: construct fresh `newRootCmd(req.Args)`, set stdin/stdout/stderr capture pipes + `os.Chdir` + `env_unset` + timeout context, run `root.ExecuteC()`, map errors through the exact same `exitCodeError` / `report(...)` path as `main()`.
   - Audit `src/cmd/gig/` and `src/internal/` for direct `os.Exit` calls reachable from subcommands and convert them to `exitCodeError` returns.
3. Verify `help-dump` and `--help` tests pass unchanged (`serve` is hidden).
4. Add `src/cmd/gig/serve_stdio_test.go`:
   - Round-trip tests: `--version`, `preset ls --json`, `role ls --json`, `clis --json --full`, `who agent --json` (with `dir` and `env_unset: ["TMUX", "TMUX_PANE"]`), error envelope (`exit_code: 1`), usage error (`exit_code: 2`), recursive `serve` rejection (`exit_code: 2`), large payload (>128 KiB), clean EOF exit `0`.
   - Benchmark proving <1 ms steady-state round-trip over the pipe.
5. Run `go test -race ./...`, open PR, merge.

---

### `F1` — `fab-kit`: Hidden `fab serve --stdio` NDJSON v1 Worker

**Target repo:** `/home/sahil/code/sahil87/fab-kit` (Wave 1, parallel)
**Proposed change slug:** `fab-serve-stdio-worker`

1. Add `src/go/fab/cmd/fab/serve_stdio.go` (matching the existing package directory of `newRootCmd()` in `src/go/fab/`) registering hidden `serve --stdio` on `newRootCmd()`.
2. Implement the Frozen NDJSON v1 protocol above:
   - Banner: `{"protocol":1,"tool":"fab","version":version}`.
   - Audit `os.Exit` calls inside subcommands (`config`, `resolve`, `status`, `change`, `preflight`) so non-zero exits return errors cleanly instead of terminating the worker.
   - Ensure `help-dump` / router-allowlist collision tests still pass (`Hidden: true` excluded).
3. Add `serve_stdio_test.go` covering: `--version`, `config show --origin --json`, `config explain --json`, `resolve --folder` (with `dir` pointing at a temp repo), non-zero exit codes, recursive `serve` rejection, EOF exit `0`.
4. Run `go test -race ./...`, open PR, merge.

---

### `H1` — `hop`: Hidden `hop serve --stdio` NDJSON v1 Worker

**Target repo:** `/home/sahil/code/sahil87/hop` (Wave 1, parallel)
**Proposed change slug:** `hop-serve-stdio-worker`

1. Add `src/cmd/hop/serve_stdio.go` registering hidden `serve --stdio` on `newRootCmd()`.
2. Implement the Frozen NDJSON v1 protocol above:
   - Banner: `{"protocol":1,"tool":"hop","version":version}`.
   - Map errors through `translateExit(err)` (preserving `0`, `1`, `2`, `3`, `130` exit codes verbatim!).
   - Audit `os.Exit` calls inside subcommands.
3. Add `src/cmd/hop/serve_stdio_test.go` covering: `--version`, `config where`, `ls --json` (against a temp `XDG_CONFIG_HOME` / `hop.yaml`), invalid args (`exit_code: 2`), recursive `serve` rejection, EOF exit `0`.
4. Run `go test -race ./...`, open PR, merge.

---

### `W1` — `wt`: Hidden `wt serve --stdio` NDJSON v1 Worker

**Target repo:** `/home/sahil/code/sahil87/wt` (Wave 1, parallel)
**Proposed change slug:** `wt-serve-stdio-worker`

1. Refactor `src/cmd/wt/main.go` to extract `newRootCmd() *cobra.Command` from `main()`.
2. Add `src/cmd/wt/serve_stdio.go` registering hidden `serve --stdio` on `newRootCmd()`.
3. Implement the Frozen NDJSON v1 protocol above:
   - Banner: `{"protocol":1,"tool":"wt","version":version}`.
   - Audit `os.Exit` calls in subcommands (`open`, `create`, `list`, `delete`) so they return exit-code errors cleanly.
4. Add `src/cmd/wt/serve_stdio_test.go` covering: `--version`, `open --list --json`, unknown flag (`exit_code != 0`), `dir` switching, recursive `serve` rejection, EOF exit `0`.
5. Run `go test -race ./...`, open PR, merge.

---

### `P1` — `hexokit`: `internal/stdioexec` Client Pool & Shll Binary Wiring

**Target repo:** `/home/sahil/code/sahil87/hexokit` (Wave 1, parallel with sibling repos)
**Proposed change slug:** `stdioexec-ndjson-worker-pool`

1. **New package `app/backend/internal/stdioexec/`:**
   - `Pool` managing warm `<binary> serve --stdio` child processes (default max 2 workers per binary name, idle timeout 5 m, daemon-opt-in via `DefaultPool` enabled in `cmd/xk/serve.go` — short-lived CLI commands default to direct `exec.CommandContext` so a 1-shot CLI never pays worker-spawn overhead!).
   - **API:**
     ```go
     type Call struct {
         Binary   string
         Args     []string
         Dir      string
         Stdin    []byte
         Env      []string // optional base env (used for fallback & worker spawn)
         EnvUnset []string // e.g. ["TMUX", "TMUX_PANE"]
         Timeout  time.Duration
     }
     type Result struct {
         Stdout   []byte
         Stderr   []byte
         ExitCode int
     }
     func (p *Pool) Run(ctx context.Context, c Call) (Result, error)
     func (p *Pool) Close() error
     ```
   - **Binary-upgrade auto-respawn**: resolve binary via `exec.LookPath` + `filepath.EvalSymlinks` + `os.Stat` → `Identity{Path, Size, Mtime}` (reuse the pattern from `internal/gigfacts/cache.go`). Whenever a worker's binary identity no longer matches disk, close old workers and spawn fresh ones automatically.
   - **Graceful cold-exec fallback**: if `<binary> serve --stdio` fails to emit `{"protocol":1,...}` within 2 s (or exits non-zero), cache `unsupported` keyed on `Identity` and execute via `exec.CommandContext(ctx, resolvedPath, c.Args...)` (Constitution I preserved!). When the binary is upgraded on disk, `Identity` changes and the pool automatically re-probes.
   - **Timeout / cancellation safety**: if `ctx` cancels while a worker is mid-request, **kill that worker immediately** (`cmd.Process.Kill()` + `Wait()` with `WaitDelay`), never return a wedged worker to the pool, and return `ctx.Err()`.
   - **Panic / broken-pipe recovery**: if a worker dies mid-request before returning a response (EOF/broken pipe), discard the dead worker; do NOT silently retry non-idempotent commands (return error cleanly so caller sees the failure, while the next call spawns a fresh worker).
2. **Wire `stdioexec.DefaultPool` into every shll Go binary wrapper:**
   - `internal/gigsettings/exec.go`: route `Exec` through `stdioexec.DefaultPool` (passing `EnvUnset: []string{"TMUX", "TMUX_PANE"}`). Because `gigfacts`, `gigsettings`, and `riff` all share `gigsettings.Exec`, this immediately accelerates **all** `gig` calls in one place!
   - `internal/fabsysconfig/fabsysconfig.go`: route `execRunner` through `stdioexec.DefaultPool`.
   - `internal/hop/hop.go`: route `runExec` through `stdioexec.DefaultPool`.
   - `internal/wt/wt.go`, `internal/riff/wtversion.go`, `internal/riff/riff.go` (`wt` calls): route through `stdioexec.DefaultPool`.
   - `internal/autopilot/autopilot.go`: route `wt` and `fab` invocations in `ExecRunner` through `stdioexec.DefaultPool`.
   - `cmd/xk/serve.go`: call `stdioexec.EnableDefaultPool()` on daemon startup and `defer stdioexec.CloseDefaultPool()` on graceful shutdown.
3. **Tests (`app/backend/internal/stdioexec/stdioexec_test.go`):**
   - Test with compiled fake worker helper (`TestMain` self-reexec pattern, zero external deps):
     - Banner handshake, concurrent pool calls (`go test -race`), `dir` & `env_unset` & `stdin`, large stdout (>256 KiB), non-zero exit codes.
     - Binary replacement / mtime bump triggers automatic respawn.
     - Unsupported binary falls back transparently to cold `exec` and upgrades automatically when replaced with a worker-capable binary.
     - Request timeout kills wedged worker cleanly and returns `context.DeadlineExceeded`.
     - Idle reaper closes workers after short test TTL; `Pool.Close()` leaves zero lingering processes.
4. Run `just lint` + `just test-backend-race`, open PR, merge.

---

### `P2` — `hexokit`: Tmux Global `-a` Queries & Persistent `tmux -C` Command Pipe

**Target repo:** `/home/sahil/code/sahil87/hexokit` (Wave 2, after `P1`)
**Proposed change slug:** `tmux-global-queries-and-cmd-pipe`

1. **Collapse `FetchSessions` from `2 + 2×S` tmux calls to `4` global calls:**
   - In `internal/tmux/tmux.go`, add `ListAllWindowsAndPanes(ctx, server)` (or `ListAllWindows` + `ListAllPanes`) issuing:
     - `list-windows -a -F "#{session_name}\t<existing window format>"` (1 call for all sessions)
     - `list-panes -a -F "#{session_name}\t#{window_id}\t<existing pane format>"` (1 call for all sessions)
   - Group windows and panes by `session_name` / `window_id` in Go, preserving exact existing `WindowInfo` / `PaneInfo` fields, sorting, active-window resolution, and delimiter-guard (`ErrNoFieldDelimiter`) semantics.
   - Update `internal/sessions/sessions.go` (`FetchSessions`) to call the 4 server-wide reads (`list-sessions`, `list-clients`, `list-windows -a`, `list-panes -a`) instead of looping `ListWindows` per session. Keep `ListWindows` intact for single-session callers.
2. **Add persistent per-server `tmux -C` command pipe (`internal/tmux/cmdpipe.go`):**
   - Daemon-opt-in (`tmux.EnableCommandPipe()` in `cmd/xk/serve.go`, `defer tmux.CloseCommandPipes()` on shutdown — CLI one-shots stay on direct `exec.CommandContext`).
   - Maintains at most 1 persistent `tmux -C -L <server> attach-session -t =<bootstrap> -f ignore-size` (or dedicated command-only `-C` client; note: wait for initial `%begin`/`%end` attach block before sending commands!).
   - **Important tmux ≥3.7 safety invariant**: reuse the exact `ignore-size` (never `-r` / `read-only`) policy from `internal/tmuxctl/client.go:394` so `send-keys` target-client resolution never breaks, AND do not start a dead server (`resolveBootstrap` checks `has-session` / server socket first, returning `errServerDead` when server doesn't exist).
   - **Command serialization & framing**:
     - Format each argv slice into a single tmux command line with strict tmux quoting (`quoteTmuxArg`: backslash-escape `\`, `"`, `$`, `;`, `#`, tabs/newlines; never allow unquoted control chars — reject `\r`/`\n` in non-`send-keys` or fall back to subprocess when an argument contains raw newlines!).
     - Send `<line>\n`, read until matching `%begin <ts> <num> <flags>` ... `%end <ts> <num> <flags>` or `%error <ts> <num> <flags>`, skipping interleaved async notifications (`%output`, `%window-*`, `%layout-change`, `%session-*`, etc.) cleanly.
     - Per-call `ctx` timeout: if `ctx` expires while waiting on `%end`/`%error`, kill the pipe process immediately and return `ctx.Err()`.
     - **Automatic fallback**: if the server has no running pipe (e.g., `new-session` creating a brand-new server, `kill-server`, `start-server`, custom `opts.Env`, or an argument containing raw newlines), fall back transparently to `tmux.Run` (`exec.CommandContext`).
   - Route `tmuxExecServer`, `tmuxExecRawServer`, and `tmuxExecList` through the command pipe when enabled and eligible!
   - Close and evict a server's command pipe on `KillServer` and on `tmuxctl`'s socket-removed event so dead servers never leak pipes.
3. **Tests:**
   - Unit tests for `quoteTmuxArg` (special chars, spaces, quotes, `$`, `#`, `;`, empty args, newline fallback).
   - Unit tests for `%begin`/`%end`/`%error` parser with interleaved `%output` / `%window-renamed` notifications.
   - Integration tests against an isolated `rk-test-*` tmux socket verifying `FetchSessions` equivalence (`2 + 2×S` vs 4 global `-a` calls), concurrent command pipe calls under `-race`, timeout kill & respawn, and `KillServer` pipe cleanup.
4. Run `just lint` + `just test-backend-race`, open PR, merge.

---

### `P3` — `hexokit`: Batch `xk agent hook` & Move `ChatStats` to Daemon

**Target repo:** `/home/sahil/code/sahil87/hexokit` (Wave 3, after `P2`)
**Proposed change slug:** `agent-hook-batch-and-daemon-chatstats`

1. **Batch tmux reads & writes in `app/backend/cmd/xk/agent_hook.go`:**
   - Replace the 3–4 separate `hookPaneOptionGetFn` (`tmux show-options`) subprocesses on a hook fire with **1** `tmux display-message -p -t <pane> "#{@rk_pane_agent_state}\t#{@rk_pane_agent_session}\t#{@rk_pane_context_usage}\t#{@rk_pane_step_start}"` read!
   - Replace the 3–4 separate `hookPaneOptionSetFn` / `hookPaneOptionUnsetFn` / `agentHookTmuxRun` subprocesses with **1** batched tmux invocation chaining commands with `\;` (e.g. `tmux -L <sock> set-option -p -t %3 @rk_pane_agent_state ... \; set-option -p -t %3 @rk_pane_step_start ... \; set-option -p -t %3 @rk_pane_agent_turn ...`), keeping `agentHookTmuxRun` as the single test seam.
   - Keep `@rk_pane_step_start` stamped and cleared inside that single batched write (and clear `@rk_pane_context_usage` on `clear` / mid-turn compaction / session change) so exact hook-fire timestamps are preserved.
2. **Remove synchronous `gigfacts.ChatStats` call from `cmd/xk/agent_hook.go`:**
   - `xk agent hook` MUST NEVER invoke `gig` on any moment (`idle`, `tool_start`, `waiting`, `session_end`). Delete `hookChatStatsFn` invocation from `updateHookContextUsage` so Constitution III's zero-`gig`-on-hot-path rule is 100% honored!
3. **Add daemon-side async `ChatStats` stamper (`app/backend/internal/daemon/chatstats.go`):**
   - Wired in `cmd/xk/serve.go` and hooked into the SSE/session observation path (so it triggers automatically whenever a pane's `@rk_pane_agent_state` transitions to `idle` / `waiting` / `unknown` or its `@rk_pane_step_start` / state epoch advances — and later instantaneously on `%option-changed` in `P5`!).
   - Deduplicates in-flight queries per `(server, paneID)` with bounded concurrency (e.g., max 4 concurrent workers), tracks last-stamped `(paneID, stateEpoch, stepStartMS)` so steady-state polls never re-query `gig`.
   - Calls `gigfacts.ChatStats(ctx, ref)` (which rides `P1`'s warm `gig --stdio` pipe!) and stamps `@rk_pane_context_usage` (plus unsets `@rk_pane_step_start`) over `P2`'s persistent `tmux -C` pipe — preserving the exact `|"-delimited` `@rk_pane_context_usage` wire format and TPS calculation (`preservedSameObservationTPS`, `stepTPSMaxElapsedMS`) previously in `agent_hook.go`!
   - If `gigfacts.ChatStats` returns `ErrChatStatsUnavailable`, unsets `@rk_pane_context_usage` just as before.
4. **Tests:**
   - Update `agent_hook_test.go` / `agent_hooks_step_test.go` to assert: (a) **0 `gig` invocations** on every hook moment, (b) **≤2 tmux subprocess invocations** per hook fire (1 read + 1 batched write).
   - Add `internal/daemon/chatstats_test.go` verifying transition triggers, deduplication, exact `@rk_pane_context_usage` format & TPS preservation, and `ErrChatStatsUnavailable` cleanup under `-race`.
   - Update `docs/memory/hexokit/agent-state.md`.
5. Run `just lint` + `just test-backend-race`, open PR, merge.

---

### `P4` — `hexokit`: In-Process MCP Dispatch (Eliminate `os.Executable()` Self-Exec)

**Target repo:** `/home/sahil/code/sahil87/hexokit` (Wave 4, after `P3`)
**Proposed change slug:** `mcp-in-process-dispatch`

1. **Refactor `app/backend/cmd/xk/` to a re-entrant `newRootCmd()` factory:**
   - Replace package-level `var rootCmd` and the 144 package-level flag variables across `cmd/xk/*.go` with constructor functions returning fresh `*cobra.Command` trees whose flags bind to local per-command option structs.
   - Ensure every MCP-allowlisted subcommand (`internal/mcp/policy.go`'s 38 tool paths) reads stdin via `cmd.InOrStdin()`, writes stdout/stderr via `cmd.OutOrStdout()` / `cmd.ErrOrStderr()` (using `outputSink` bound to `cmd`'s writers), and propagates `cmd.Context()` to every downstream `tmux` / `gig` / `fab` / `hop` / `wt` / HTTP call.
   - Ensure zero `os.Exit` calls are reachable from any subcommand `RunE` (return `ExitCodeError` / `usageError` mapped by `main()` and by the in-process runner).
   - Keep `cmd/xk/help_dump.go`, `doctor.go`, and `shell_init.go` using `newRootCmd()` (exact same command tree).
2. **Thread MCP execution isolation via `context.Context`:**
   - Add `mcp.WithToolChild(ctx)` / `mcp.IsToolChild(ctx)` (equivalent to `withoutTmuxEnv` + `RK_MCP_TOOL_CHILD=1`).
   - Honor `mcp.IsToolChild(ctx)` in:
     - `cmd/xk/host_dispatch.go` (never pivot `--host` inside an MCP child call).
     - `cmd/xk/target_resolve.go` (ignore `TMUX` / `TMUX_PANE` env vars — explicit target rule enforced verbatim).
     - `internal/tmux` (`RunOpts` already scrubs `TMUX`/`TMUX_PANE` for child procs).
3. **Wire `InProcessRunner` into `internal/mcp/`:**
   - Add `Runner` interface to `internal/mcp` (`Run(ctx, argv, stdin, timeout) Outcome`); keep `Executor` (subprocess `os.Executable()`) as default when `Config.Runner == nil` so all existing stub-Exe unit tests keep passing unchanged!
   - Implement `cmd/xk/mcp_runner.go` (`inProcessMCPRunner`): creates `ctx, cancel := context.WithTimeout(mcp.WithToolChild(parentCtx), timeout)`, instantiates `root := newRootCmd()`, binds `bytes.Buffer` for stdout/stderr + `strings.NewReader(stdin)`, calls `root.ExecuteContext(ctx)`, maps returned error to exact CLI exit code (`exitCode(err)`), catches panics cleanly, and returns `mcp.Outcome`.
   - Wire `inProcessMCPRunner` in **both** `cmd/xk/serve.go` (HTTP `/mcp` — now inherits `P1`'s warm `--stdio` workers + `P2`'s persistent `tmux -C` pipe!) and `cmd/xk/mcp.go` (stdio `xk mcp`).
4. **Update spec & docs:**
   - Amend `docs/specs/mcp.md` Principle 8 (replacing "never in-process re-entry because Cobra globals aren't re-entrant" with "isolated per-call command tree executed in-process; subprocess fallback retained for test stubs").
   - Update `docs/memory/hexokit/mcp.md`.
5. **Tests:**
   - Add `TestMCPConcurrentInProcess` running 16+ concurrent MCP tool calls (mixed read/write verbs with different flags and arguments) under `go test -race` proving zero data races, zero flag bleeding, zero stdout/stderr cross-talk, working 45 s timeout cancellation, and enforced no-own-pane / no-host-pivot isolation.
6. Run `just lint` + `just test-backend-race`, open PR, merge.

---

### `TM1` — `sahil87/tmux`: Fork, Custom Control-Mode Patches & 4-Platform Static Release

**Target repo:** `/home/sahil/code/sahil87/tmux` (Wave 1, parallel with all other repos!)

1. **Clone existing fork `sahil87/tmux` locally** (already forked on GitHub with `WRITE` access for `sahil-noon` — do NOT run `gh repo fork`):
   - `git clone git@github.com:sahil87/tmux.git /home/sahil/code/sahil87/tmux`
   - `git remote add upstream https://github.com/tmux/tmux.git && git fetch upstream --tags`
   - Create branch `hexokit` starting from tag `3.8a` (`git checkout -b hexokit 3.8a`).
2. **Apply 2 surgical, upstream-clean patches (each in its own clean commit on `hexokit`):**
   - **Commit 1 — `option-notify` (`%option-changed`) & `#{hexokit_features}`:**
     - Add client flag `CLIENT_CONTROL_OPTION_NOTIFY` parsed by `refresh-client -f option-notify` / `attach-session -f option-notify` (`client.c`, `tmux.h`).
     - In `options.c` (`options_set_string`, `options_remove_or_default` — wherever `@*` user options are added, modified, or removed), call a new `notify_option_changed(scope, target_id, name)` helper when `name[0] == '@'`.
     - In `control-notify.c`, emit `%option-changed <scope> <target-id> <name>\n` **only** to control-mode clients with `CLIENT_CONTROL_OPTION_NOTIFY` set, where:
       - `scope` ∈ `server` (`-`), `session` (`$<id>`), `window` (`@<id>`), `pane` (`%<id>`).
     - Add format variable `#{hexokit_features}` in `format.c` expanding to `"option-notify,no-target,no-pty"`.
   - **Commit 2 — `no-target` & `no-pty` control-mode client:**
     - Add client flag `CLIENT_CONTROL_NO_TARGET` parsed by `-f no-target`:
       - In `cmd-find.c` (`cmd_find_best_client` / `cmd_find_client`), skip clients carrying `CLIENT_CONTROL_NO_TARGET` so a control client never hijacks recency-based `send-keys` / target-client resolution.
       - Implies `CLIENT_IGNORE_SIZE` so it never constrains window geometry.
     - Add `no-pty` support for `-C` control mode when stdin/stdout are pipes (non-TTY) and `-f no-target` is active, plus allow `attach-session -f no-target,ignore-size,option-notify` (or server-level `control-attach` / attaching even with 0 sessions without requiring a `_rk-ctl` anchor session).
   - **Commit 3 — Version tag & C/shell test suite (`tests/hexokit-features.sh`):**
     - Stamp version suffix `3.8a-hk1` in `configure.ac` (so `tmux -V` prints `tmux 3.8a-hk1`, which still parses as `>= 3.8` in every version parser!).
     - Automated test script verifying:
       1. `tmux display-message -p "#{hexokit_features}"` prints `option-notify,no-target,no-pty`.
       2. Subscribing with `-f option-notify` receives `%option-changed pane %N @rk_pane_agent_state`, `%option-changed window @N @rk_win_layout`, `%option-changed session $N @rk_ses_color`, `%option-changed server - @rk_srv_origin` on both `set-option` and `set-option -u`.
       3. Stock control-mode client *without* `option-notify` receives **zero** `%option-changed` lines (100% backward compatibility).
       4. Control client with `-f no-target` does NOT break `send-keys` when read-only or writable, and works over plain stdin/stdout pipes with no PTY (`< /dev/null` / pipe).
3. **Add `.github/workflows/release.yml` (4 native static builds + `checksums.txt`):**
   - Triggered on tags `v*` and `workflow_dispatch`:
     - `linux-amd64` (Alpine/musl static build of `libevent` + `ncurses` + `utf8proc` + `tmux --enable-static`; verify `ldd` reports static executable + run `tests/hexokit-features.sh`).
     - `linux-arm64` (`ubuntu-24.04-arm`, same static musl build + `tests/hexokit-features.sh`).
     - `darwin-arm64` (`macos-14`, static `.a` archives of `libevent`/`ncurses`/`utf8proc`, verify `otool -L` only links `/usr/lib/libSystem.B.dylib`, ad-hoc `codesign --force --sign -`, run `tests/hexokit-features.sh`).
     - `darwin-amd64` (`macos-15-intel` or cross-arch build, same static `.a` link + ad-hoc codesign).
   - Package `tmux-{version}-{os}-{arch}.tar.gz` + `checksums.txt` and publish GitHub Release on `sahil87/tmux` (tag `v3.8a-hk1`).
4. Push `hexokit` branch (set as default branch or keep `hexokit`), tag `v3.8a-hk1`, verify all 4 build jobs succeed and release assets + `checksums.txt` are published.

---

### `P5` — `hexokit`: Custom `sahil87/tmux` Capability Integration (`%option-changed`, `no-target`, `no-pty`)

**Target repo:** `/home/sahil/code/sahil87/hexokit` (Wave 5, after `P4` and `TM1`)
**Proposed change slug:** `tmux-custom-capabilities`

1. **Capability probe (`app/backend/internal/tmux/features.go`):**
   - Probe `tmux display-message -p "#{hexokit_features}"` once per resolved tmux binary `(path, size, mtime)` (cached in memory; stock tmux prints empty string → all custom features `false`).
   - Expose `Features{OptionNotify, NoTarget, NoPTY bool}`.
2. **`%option-changed` parsing & instant dispatch (`internal/tmuxctl/` + `api/tmuxctl_bridge.go`):**
   - Parse `%option-changed <scope> <target> <name>` in `internal/tmuxctl/parser.go` → `OptionChangedEvent{Scope, Target, Name}`.
   - Add `OnOptionChanged(scope, target, name string)` to `tmuxctl.EventSink`.
   - In `api/tmuxctl_bridge.go`:
     - On any `@rk_*` option change: bump generation / wake the SSE hub immediately (**<1 ms** instead of 12 s!).
     - On `@rk_pane_agent_state` or `@rk_pane_step_start` change: notify the daemon's `ChatStats` worker (`P3`) immediately with `(server, paneID)`!
3. **`no-target` & `no-pty` control-mode dial (`internal/tmuxctl/client.go` + `internal/tmux/cmdpipe.go`):**
   - When `Features.OptionNotify` & `Features.NoTarget` are present: attach with `-f ignore-size,no-target,option-notify`.
   - When `Features.NoPTY` is present: dial control-mode over plain `cmd.StdinPipe()` / `cmd.StdoutPipe()` (no `creack/pty` allocation, works in PTY-less containers!) and skip creating `_rk-ctl` anchor sessions when no sessions exist.
   - When running against stock system `tmux` (`Features` all false): keep the existing PTY + `_rk-ctl` + `safetyPollInterval` path 100% intact.
4. **Tests:**
   - Unit tests for `Features` parsing and `%option-changed` parser + bridge routing (instant SSE wake + instant `ChatStats` trigger).
   - Integration test (auto-skipped if local `tmux` lacks `hexokit_features`, executed when `TM1`'s built binary is on `PATH`) verifying live `%option-changed` delivery in <50 ms!
   - Update `docs/memory/hexokit/architecture/tmux-runner.md` and `docs/memory/hexokit/daemon-lifecycle.md`.
5. Run `just lint` + `just test-backend-race`, open PR, merge.

---

### `SH1` — `shll`: Managed `sahil87/tmux` Distribution

**Target repo:** `/home/sahil/code/sahil87/shll` (Wave 2+, after `TM1` release `v3.8a-hk1` is live)
**Proposed change slug:** `shll-managed-custom-tmux`

1. Coordinate with `fab/plans/sahil/26-12-16-fast-host-link-and-direct-install.md` (`S1`):
   - Source managed `tmux` from `sahil87/tmux` GitHub Releases (`tmux-{ver}-{os}-{arch}.tar.gz` + `checksums.txt`) instead of building/hosting `tmux-v*` inside `sahil87/shll`.
   - Install `sahil87/tmux` **unconditionally** into `~/.local/share/shll/libexec/tmux/<ver>/` + atomic `current` symlink + `bin/tmux` (even when stock Homebrew/apt `tmux >= 3.8` exists on `PATH`, so `hexokit_features` are always available).
   - Update `shll update` to upgrade managed `tmux` alongside the roster when a newer `sahil87/tmux` release exists.
   - Surface managed `tmux` version + `hexokit_features` in `shll doctor`.
2. Run `go test -race ./...`, open PR, merge.

---

## End-to-End Verification Checklist (Post-Overnight Run)

- [ ] **Shll `--stdio` workers (`P1` + `G1` + `F1` + `H1` + `W1`):**
  - Steady-state `gig`, `fab`, `hop`, `wt` calls from the daemon measure **<1 ms** (down from 3–50 ms).
  - Replacing a binary on disk (`touch` / swap) triggers automatic worker respawn on the next call.
  - Older binary without `serve --stdio` degrades silently to cold `exec` with zero errors.
  - Daemon shutdown leaves zero orphaned worker processes.
- [ ] **Tmux zero-patch speedups (`P2`):**
  - `FetchSessions` issues 4 global `-a` queries over the persistent `tmux -C` pipe (~1 ms for 10 sessions, down from 22 forks).
  - `just test-backend-race` passes with zero races and zero leaked sockets/pipes.
- [ ] **Agent hooks (`P3`):**
  - `xk agent hook` makes **0 `gig` calls** and **≤2 `tmux` calls** on every moment.
  - `@rk_pane_context_usage` and TPS still populate accurately via the daemon's async `ChatStats` worker.
- [ ] **In-process MCP (`P4`):**
  - `/mcp` tool calls spawn **0 `hexokit` child processes**, reuse the daemon's warm workers & `tmux -C` pipe, and pass `TestMCPConcurrentInProcess` under `-race`.
- [ ] **Custom `sahil87/tmux` (`TM1` + `P5` + `SH1`):**
  - `sahil87/tmux` release `v3.8a-hk1` has all 4 static tarballs + `checksums.txt`.
  - Writing `@rk_pane_agent_state` externally via `tmux set-option -p` triggers SSE broadcast & `ChatStats` in **<50 ms** (down from up to 12 s).
  - Running `hexokit` against stock `tmux` still passes the full test suite cleanly (graceful fallback verified).
