# Intake: Tmux Global `-a` Queries & Persistent `tmux -C` Command Pipe

**Change**: 261216-4bjr-tmux-global-queries-and-cmd-pipe
**Created**: 2026-12-16

## Origin

> Execute step P2 (Collapse FetchSessions + persistent per-server tmux -C command pipe with subprocess fallback) of the plan at /home/sahil/code/sahil87/hexokit/fab/plans/sahil/26-12-16-zero-overhead-ipc-and-custom-tmux.md. Read the whole plan first (Decisions, Rules, and P2 Spec bind you), then implement only P2.

This change executes **Step P2** of the multi-repo plan `fab/plans/sahil/26-12-16-zero-overhead-ipc-and-custom-tmux.md` (Wave 2 in `hexokit`, immediately following merged Step P1 `261216-nks6-stdioexec-ndjson-worker-pool` at commit `eebfef9d9`). All architectural decisions, compatibility invariants, and execution rules are locked in that plan. Scope is strictly **P2 only** — `P3` (`agent_hook.go` batching + daemon `ChatStats`), `P4` (in-process MCP), and `P5` (custom `sahil87/tmux` capability detection) remain separate sequential changes.

## Why

1. **Tmux subprocess storm on every SSE derive pass.**
   Today `sessions.FetchLiveSessions` (`app/backend/internal/sessions/sessions.go`) calls `listSessionsFn` (1 fork), `listClientsFn` (1 fork), and then spawns a goroutine per session calling `listWindowsFn` (`internal/tmux.ListWindows`), which itself runs `list-windows -t =<session>` + `list-panes -s -t =<session>` (2 forks per session). For a server with `S` sessions, a single derive pass spawns **`2 + 2×S` cold `tmux` subprocesses** (22 forks for 10 sessions, ~60–300 ms).
2. **Every daemon tmux read/write pays cold `fork+exec` overhead.**
   Even after collapsing `FetchSessions` to 4 global queries, every daemon tmux operation (`tmuxExecServer`, `tmuxExecRawServer`, `tmuxExecList`) still forks a cold `tmux` client binary on every call, whereas `tmux -C` control mode supports persistent line-oriented command execution over stdin/stdout pipes (~0.2–0.5 ms per command, ~1 ms total for all 4 `FetchSessions` reads).
3. **Why dedicated `cmdpipe` + global `-a` queries rather than reusing `tmuxctl`'s `-CC` PTY.**
   - `internal/tmuxctl` intentionally enforces a read-only listener invariant in Go (`writeGuardedPTY` / `errBridgeWriteForbidden`) and consumes `-CC` DCS-framed async events continuously on a dedicated read loop. Mixing synchronous request/response commands onto `tmuxctl`'s event loop would couple command timeouts/kills to SSE notification delivery.
   - A dedicated, daemon-opt-in per-server `tmux -C` command pipe in `internal/tmux/cmdpipe.go` keeps request/response serialization, quoting, timeout-kill recovery, and transparent subprocess fallback completely encapsulated inside `internal/tmux` — while short-lived CLI one-shots (`xk ...`) stay on direct `exec.CommandContext` with zero pipe-startup overhead.

## What Changes

### 1. Collapse `FetchSessions` from `2 + 2×S` tmux calls to 4 global `-a` calls

#### `app/backend/internal/tmux/tmux.go`
- Extract the window `-F` format builder currently inlined in `listWindows` into a shared helper `windowListFormat() string` so single-session `ListWindows` and server-wide `ListAllWindows` / `ListAllWindowsAndPanes` stay byte-identical in field layout.
- Add server-wide enumeration API:
  ```go
  // ListAllWindowsAndPanes fetches every window and pane on server in 2 tmux
  // calls (`list-windows -a` + `list-panes -a`), grouped by session name.
  // Returns nil, nil when the server has no windows or disappears mid-tick
  // (except ErrNoFieldDelimiter, which always propagates).
  func ListAllWindowsAndPanes(ctx context.Context, server string) (map[string][]WindowInfo, error)
  ```
  (Helper functions `parseWindowsBySession(lines []string, nowUnix int64) map[string][]WindowInfo` and `parsePanesBySession(lines []string) map[string]map[string][]PaneInfo` stay pure and unit-testable, mirroring `parseWindows` and `parsePanes`.)
- **Exact `-a` query formats**:
  1. `list-windows -a -F "#{session_name}" + listDelim + windowListFormat()` via `tmuxExecList` (preserving `ErrNoFieldDelimiter` guard).
     - Split each line once on the first `listDelim` (`sessionName, rest, ok := strings.Cut(line, listDelim)`), group `rest` lines by `sessionName`, and parse each session's slice with `parseWindows(sessionLines, nowUnix)` — preserving every `WindowInfo` field, PR-nudge prefix, window-size prefix, 16-slot web-tab parsing, legacy-note tail-rejoin, ordering, and active-window (`#{window_active}`) semantics verbatim.
  2. `list-panes -a -F "#{session_name}" + listDelim + paneFormat` via `tmuxExecServer` (non-fatal on pane query failure, matching `ListWindows`'s existing contract: windows are still returned with empty `Panes`).
     - Split each line once on the first `listDelim` (`sessionName, rest, ok := strings.Cut(line, listDelim)`), group `rest` lines by `sessionName`, and parse each session's lines via `parsePanes(sessionLines)`.
     - **Linked-window / session-group safety**: grouping panes by `(sessionName, windowID)` ensures that a window linked into multiple sessions (e.g., `_rk-pin-*`, `_rk-iso-*`, or grouped sessions) never gets duplicated `PaneInfo` entries and each session's `WindowInfo.Panes` matches `list-panes -s -t =<session>` identically.
     - Run `reconcileAgentStatus(ctx, paneGroups...)` once across all collected pane slices (same reconciliation behavior as `ListWindows`).
- Keep `ListWindows` and `ListWindowsStrict` completely intact for single-session callers and CLI commands.

#### `app/backend/internal/sessions/sessions.go`
- Add package-level test seam `listAllWindowsFn = tmux.ListAllWindowsAndPanes` alongside `listSessionsFn`, `listClientsFn`, `listWindowsFn`, `socketPathFn`.
- Update `FetchLiveSessions` (`FetchSessions`) to call the 4 server-wide reads instead of spawning a per-session goroutine fan-out:
  1. `listSessionsFn(ctx, server)` (`list-sessions`)
  2. `listClientsFn(ctx, server)` (`list-clients`)
  3. `listAllWindowsFn(ctx, server)` (`list-windows -a` + `list-panes -a`)
  - For each session `si` in `sessionInfos`, look up `windows := bySession[si.Name]` (defaulting `nil` to `[]tmux.WindowInfo{}`).
  - **Test-seam compatibility**: existing tests in `sessions_test.go` and `operatorstate_test.go` stub `listWindowsFn`. Either update those tests cleanly to stub `listAllWindowsFn` (or have `FetchLiveSessions` use `listAllWindowsFn` by default and update tests alongside) so every existing test exercises the real 4-query path.
  - Propagate `ErrNoFieldDelimiter` from `listAllWindowsFn` (never silently degrade undelimited output to empty windows); swallow non-delimiter transient errors to empty windows matching existing per-session tolerance.

### 2. Persistent Per-Server `tmux -C` Command Pipe (`app/backend/internal/tmux/cmdpipe.go`)

- **Daemon opt-in lifecycle API** (mirrors `internal/stdioexec.EnableDefaultPool()` / `CloseDefaultPool()`):
  ```go
  func EnableCommandPipe()
  func DisableCommandPipe()          // for tests / clean teardown
  func CloseCommandPipes() error     // closes all open server pipes cleanly
  func EvictCommandPipe(server string) // closes & removes one server's pipe
  ```
  - Disabled by default so short-lived CLI commands (`xk ...`) stay on direct `exec.CommandContext` and never pay pipe-spawn cost.
  - Enabled in `app/backend/cmd/xk/serve.go` on daemon startup (right alongside `stdioexec.EnableDefaultPool()`), with `defer tmux.CloseCommandPipes()` and explicit close during graceful shutdown.
  - Evicted automatically on:
    1. `tmux.KillServer(server)` (evict before/after running `kill-server` so the pipe does not linger or race the teardown).
    2. `tmuxctl`'s `supervisor.OnSocketRemoved` callback in `cmd/xk/serve.go` (chain `tmux.EvictCommandPipe(name)` alongside `snapshotter.OnServerRemoved(name)` — and register `supervisor.OnSocketRemoved = tmux.EvictCommandPipe` even if `snapshotter` is disabled).

- **Pipe establishment & tmux ≥3.7 safety invariants**:
  - Maintain at most **1** persistent `tmux -C` process per server name in a concurrency-safe manager (`cmdPipePool`).
  - **Never start a dead server**: before spawning `tmux -C`, probe the target server via a side-effect-free `list-sessions -F "#{session_name}"` subprocess (2 s timeout, using `RunOutput` with `serverArgs(server)`). If the server is not running (`IsServerGone` or no sessions exist), return `errPipeUnavailable` and let the caller fall back to subprocess `RunOutput` — never run `new-session` or resurrect a dead server.
  - Choose bootstrap target from the returned session list (preferring `_rk-ctl` if present, else the first existing session).
  - Spawn `exec.CommandContext(pipeCtx, ResolveBinary(nil), <serverArgs>..., "-C", "attach-session", "-t", "="+bootstrap, "-f", "ignore-size")` with:
    - Scrubbed child env (`os.Environ()` minus `TMUX` and `TMUX_PANE`, matching `newRunCmd`).
    - Plain `cmd.StdinPipe()` and `cmd.StdoutPipe()` (verified empirically on stock tmux 3.8a: `tmux -C attach-session` works cleanly over plain pipes with zero PTY allocation, zero echo, and zero DCS escapes; if a host tmux version ever requires a PTY or fails initial attach, pipe startup fails cleanly and the call falls back transparently to subprocess `RunOutput`).
    - **Writable `ignore-size` policy (NEVER `-r` / `read-only`)**: preserves the tmux ≥3.7 `send-keys` target-client safety invariant documented in `internal/tmuxctl/client.go:394`.
  - **Initial attach handshake**: before sending any command, read until the initial attach block `%begin <ts> <num> <flags>` ... `%end <ts> <num> <flags>` completes (bounded by a 2 s startup deadline). If attach returns `%error`, EOF, or times out, kill and discard the pipe and fall back to subprocess.

- **Command serialization, quoting & framing**:
  - Per-pipe `sync.Mutex` serializes commands on a single server's pipe (tmux control mode is strictly FIFO request/response per connection).
  - **Strict argument quoting (`formatTmuxCommand(args []string) (string, bool)`)**:
    - Reject / mark ineligible (`ok = false` → subprocess fallback) when:
      - `len(args) == 0`
      - Any argument contains `\n`, `\r`, or `\x00` (cannot be safely framed on a single control-mode line).
      - The command is in the subprocess-only set: `kill-server`, `start-server`, `new-session`, `attach-session`, `attach`, `detach-client`, `refresh-client`, `source-file`, `load-buffer`, `save-buffer`, or any invocation starting with a client-level flag (`-f`, `-L`, `-S`, `-C`, `-CC`, `-V`).
    - Handle bare `";"` argv tokens (used by `MoveWindow`, `SetWindowOptions`, `CreateWindowWithOptions` for `\;`-chained atomic sequences) by emitting an unquoted `;` separator between commands (rejecting leading/trailing/consecutive bare `;`).
    - Quote every other argument with `quoteTmuxArg(arg string) string`:
      - Wrap in double quotes `"..."` and escape `\` → `\\`, `"` → `\"`, `$` → `\$`, `\t` → `\t` (note: inside tmux double quotes, `#` is literal so `-F "#{session_name}\t..."` passes format strings intact, `;` is literal, `~` is not expanded, and empty args become `""`).
      - Verify no unescaped control characters remain.
  - **Response parser (`readResponse`)**:
    - Use `bufio.Reader` (`ReadString('\n')`, large buffer — never `bufio.Scanner`'s 64 KiB cap) so large `list-windows -a` / `capture-pane` payloads never truncate.
    - After writing `<line>\n` to stdin, skip all interleaved async notifications (`%output`, `%window-*`, `%session-*`, `%layout-change`, `%unlinked-window-*`, `%sessions-changed`, `%client-*`, `%pause`, `%continue`, etc.) until `%begin <ts> <num> <flags>` arrives (matching `flags == 1` for stdin-originated commands, or any `%begin` after the initial attach block has been drained).
    - Accumulate output lines until matching `%end <ts> <num> <flags>` or `%error <ts> <num> <flags>` (matching exact `<ts> <num> <flags>` header so a line of output starting with `%end` cannot prematurely close the block).
    - On `%end`: return accumulated lines joined with `\n` (plus trailing `\n` when non-empty, matching `tmux` stdout semantics for both `tmuxExecRawServer` and `tmuxExecServer`).
    - On `%error`: return an error containing the joined diagnostic text (e.g., `invalid option: ...`, `can't find window: ...`) so all existing `strings.Contains(err.Error(), ...)` checks work identically to `wrapStderr`.
    - On `%exit` or EOF: mark pipe dead, close process, return error.
  - **Per-call `ctx` cancellation & timeout safety**:
    - Run the blocking read/write with `ctx.Done()` watch: if `ctx` cancels or times out while waiting on `%end`/`%error`, immediately **kill the pipe process** (`cmd.Process.Kill()` + bounded `Wait` with `WaitDelay`), evict the dead pipe from the pool, and return `ctx.Err()` — a wedged or half-read pipe is NEVER returned to the pool.
  - **Dead-pipe recovery**:
    - If a cached pipe fails on write/read because the server restarted or the anchor session died (EOF / `%exit` before receiving `%begin`), evict the dead pipe and fall back once to subprocess `RunOutput` (or retry pipe open only on read-only / pre-send failure; never retry a mutating command after bytes were written to a dying pipe).

- **Routing in `internal/tmux/tmux.go`**:
  - Route `tmuxExecServer` and `tmuxExecRawServer` (and therefore `tmuxExecList`, which calls `tmuxExecServer`) through the command pipe when `commandPipeEnabled()` && `server != ""` && command is pipe-eligible; otherwise fall back seamlessly to `RunOutput(ctx, append(serverArgs(server), args...), RunOpts{})`.
  - Call sites that explicitly pass custom `RunOpts{Env, Dir}` (like `CreateSession`) or bypass `tmuxExecServer` continue using `Run` / `RunOutput` untouched.
  - Note: `ListServers` probes sockets via `probeServerAlive` (not `tmuxExecServer`), so it never opens pipes on dead or foreign sockets.

### 3. Tests & Verification

- **Unit tests (`app/backend/internal/tmux/cmdpipe_test.go`)**:
  - `quoteTmuxArg` & `formatTmuxCommand`: empty string, spaces, quotes, backslashes, `$VAR`, `#{format}`, tabs, embedded `;`, bare `;` chaining, rejection/fallback on `\n`/`\r`/`\x00` and subprocess-only commands (`kill-server`, `new-session`, `source-file`, etc.).
  - Control-mode `%begin`/`%end`/`%error` framing parser (over in-memory pipes / fake streams): multi-line output, empty output, `%error` diagnostic text, interleaved async notifications (`%output`, `%window-renamed`, `%session-changed`, `%layout-change`), large payloads (>128 KiB), `%exit`/EOF handling, output line starting with `%end ` with non-matching token.
- **Integration tests against isolated `rk-test-*` tmux sockets**:
  - `FetchSessions` / `ListAllWindowsAndPanes` equivalence test: multi-session server (including grouped/linked windows, multiple panes, user options, special characters in window names/notes) verifying `ListAllWindowsAndPanes` produces byte-for-byte equivalent `WindowInfo` + `PaneInfo` structs as per-session `ListWindows` (and exercises `ErrNoFieldDelimiter`).
  - Command pipe integration tests under `go test -race`:
    - Concurrent reads/writes over the command pipe (16+ goroutines) with zero races.
    - Round-trip of special characters (`$HOME`, `"quotes"`, `\\backslash`, `;semi`, `#hash`, `\t` tab delimiter in `-F`, `SetWindowOptions` chained `;`).
    - Subprocess fallback for newline-containing arguments and ineligible commands (`new-session`, `kill-server`).
    - Timeout/context cancellation kills the wedged pipe and the subsequent call recovers cleanly.
    - `KillServer` and `EvictCommandPipe` clean up the pipe with zero leaked processes or sockets.
    - Benchmark comparing `FetchSessions` before (per-session subprocess) vs after (4 global `-a` queries over persistent `tmux -C` pipe) for reporting in PR summary.
- **Update `internal/sessions` tests** (`sessions_test.go`, `operatorstate_test.go`) for the `listAllWindowsFn` seam.
- **Verification gates**: `just lint`, `just test-backend-race`.
- **PR Evidence**: Per plan rule 4, internal IPC/daemon performance refactor with no observable UI or CLI output change → `No evidence: internal IPC/daemon performance refactor — no observable UI or CLI output change`, plus Go benchmark / latency before-vs-after numbers in the PR summary.

## Affected Memory

- `hexokit/architecture/tmux-runner`: (modify) Document `ListAllWindowsAndPanes` (`list-windows -a` + `list-panes -a`), `cmdpipe.go` persistent per-server `tmux -C` command pipe, daemon opt-in lifecycle (`EnableCommandPipe`/`CloseCommandPipes`/`EvictCommandPipe`), quoting/eligibility rules, timeout-kill recovery, and `KillServer` eviction.
- `hexokit/tmux-sessions`: (modify) Document `FetchSessions` using 4 server-wide queries (`list-sessions`, `list-clients`, `list-windows -a`, `list-panes -a`) instead of per-session `ListWindows` fan-out.
- `hexokit/daemon-lifecycle`: (modify) Document `xk serve` enabling the persistent tmux command pipe at startup, evicting pipes on `tmuxctl`'s `OnSocketRemoved`, and closing all command pipes on graceful shutdown.

## Impact

- `app/backend/internal/tmux/tmux.go` — extract `windowListFormat()`, add `ListAllWindowsAndPanes` + pure session-grouped parsers, route `tmuxExecServer`/`tmuxExecRawServer` through `cmdpipe`, evict pipe in `KillServer`.
- `app/backend/internal/tmux/cmdpipe.go` *(new)* — persistent per-server `tmux -C` command pipe pool, quoting, `%begin`/`%end`/`%error` framing parser, cancellation/kill recovery, subprocess fallback.
- `app/backend/internal/tmux/cmdpipe_test.go` *(new)* — unit, integration, race, and benchmark tests.
- `app/backend/internal/sessions/sessions.go` — switch `FetchLiveSessions` from per-session `listWindowsFn` goroutine fan-out to server-wide `listAllWindowsFn`.
- `app/backend/internal/sessions/sessions_test.go` & `operatorstate_test.go` — update test stubs for `listAllWindowsFn`.
- `app/backend/cmd/xk/serve.go` — call `tmux.EnableCommandPipe()` on startup, chain `tmux.EvictCommandPipe` onto `supervisor.OnSocketRemoved`, and call `tmux.CloseCommandPipes()` on shutdown.
- No frontend, desktop shell, CLI output, HTTP API, or SSE wire-format changes.

## Open Questions

None — all design decisions, invariants, and fallback semantics are locked by `fab/plans/sahil/26-12-16-zero-overhead-ipc-and-custom-tmux.md` and empirically verified against the codebase and stock `tmux 3.8a`.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Collapse `FetchSessions` from `2 + 2×S` calls to 4 server-wide queries (`list-sessions`, `list-clients`, `list-windows -a`, `list-panes -a`) | Explicitly specified in plan P2 spec (`26-12-16-zero-overhead-ipc-and-custom-tmux.md`) | S:95 R:90 A:95 D:95 |
| 2 | Certain | Implement persistent per-server `tmux -C` command pipe in `internal/tmux/cmdpipe.go`, daemon-opt-in via `EnableCommandPipe()` / `CloseCommandPipes()` in `cmd/xk/serve.go`, leaving CLI one-shots on direct `exec.CommandContext` | Explicitly specified in plan P2 spec and mirrors P1 `stdioexec.EnableDefaultPool()` pattern | S:95 R:90 A:95 D:95 |
| 3 | Certain | Attach `tmux -C` with `-f ignore-size` (never `-r` / `read-only`) and probe server liveness first without creating sessions or resurrecting dead servers | Required by tmux ≥3.7 `send-keys` invariant (`internal/tmuxctl/client.go:394`), Constitution VI, and plan P2 spec | S:95 R:85 A:95 D:95 |
| 4 | Certain | Use plain stdin/stdout pipes for `tmux -C attach-session` (with transparent subprocess fallback if attach fails on any host tmux) | Empirically verified on stock `tmux 3.8a` (clean `%begin`/`%end`/`%error` framing without PTY echo or DCS escapes); avoids PTY allocation overhead while falling back safely | S:90 R:90 A:90 D:90 |
| 5 | Certain | Group `list-windows -a` and `list-panes -a` rows by leading `#{session_name}` prefix before passing remainders to `parseWindows`/`parsePanes` | Reuses exact existing parsers and prevents pane duplication on windows linked across multiple sessions (`_rk-pin-*`, `_rk-iso-*`, session groups) | S:90 R:95 A:95 D:95 |
| 6 | Certain | Route `tmuxExecServer`, `tmuxExecRawServer`, and `tmuxExecList` through the command pipe when enabled and eligible; fall back transparently to `RunOutput` for ineligible commands (`new-session`, `kill-server`, `start-server`, `source-file`, etc.), arguments containing `\r`/`\n`/`\x00`, or unavailable pipe | Explicitly specified in plan P2 spec; preserves Constitution I and zero-regression compatibility | S:95 R:90 A:95 D:90 |
| 7 | Certain | On `ctx` cancellation/timeout mid-command, immediately kill and evict the pipe process and never reuse a wedged pipe; evict pipes on `KillServer` and `tmuxctl`'s `OnSocketRemoved` | Explicitly specified in plan P2 spec and Constitution § Process Execution | S:95 R:90 A:95 D:95 |
| 8 | Certain | Handle bare `";"` argv tokens in `formatTmuxCommand` as unquoted tmux command separators while quoting `";"` inside normal arguments | Matches how `MoveWindow`, `SetWindowOptions`, and `CreateWindowWithOptions` pass `";"` to `tmuxExecServer`, letting batched mutations also ride the command pipe safely | S:85 R:90 A:90 D:85 |
| 9 | Certain | No PR visual/CLI demo evidence needed; include `No evidence: internal IPC/daemon performance refactor — no observable UI or CLI output change` plus Go benchmark numbers in PR summary | Explicitly specified in plan Operator Unattended Execution Rule 4 | S:95 R:95 A:95 D:95 |

9 assumptions (9 certain, 0 confident, 0 tentative, 0 unresolved).
