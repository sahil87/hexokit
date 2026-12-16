# Plan: Tmux Global `-a` Queries & Persistent `tmux -C` Command Pipe

**Change**: 261216-4bjr-tmux-global-queries-and-cmd-pipe
**Intake**: `intake.md`

## Requirements

### Non-Goals

- Modifying `internal/tmuxctl` (`-CC` event listener) or sending commands over `writeGuardedPTY` — `tmuxctl` stays a dedicated read-only async event listener.
- Batching `cmd/xk/agent_hook.go` or moving `ChatStats` to the daemon (Step P3).
- Refactoring `cmd/xk/` for in-process MCP dispatch (Step P4).
- Detecting or using custom `sahil87/tmux` `#{hexokit_features}` / `%option-changed` / `no-target` / `no-pty` (Step P5).

### Design Decisions

#### Dedicated `internal/tmux/cmdpipe.go` over plain `-C` pipes instead of sharing `tmuxctl`'s `-CC` PTY
**Decision**: Implement a dedicated, daemon-opt-in per-server `tmux -C` command pipe pool inside `internal/tmux/cmdpipe.go` using plain stdin/stdout pipes and `-f ignore-size`, completely separate from `internal/tmuxctl`'s `-CC` event listener.
**Why**: `internal/tmuxctl` enforces a strict read-only listener invariant (`writeGuardedPTY`) so event delivery is never coupled to command timeouts or kills. Stock `tmux -C attach-session` operates cleanly over plain stdin/stdout pipes with zero PTY allocation, zero echo, and zero DCS escapes, while keeping request/response framing, quoting, and subprocess fallback encapsulated inside `internal/tmux`.
**Rejected**: Reusing `tmuxctl`'s `-CC` connection (couples command timeout kills to SSE notification teardown and breaks `writeGuardedPTY`); replacing subprocesses unconditionally including CLI one-shots (adds pipe startup overhead to short-lived `xk` CLI invocations).
*Introduced by*: 261216-4bjr-tmux-global-queries-and-cmd-pipe

#### Session-prefixed global `-a` enumeration reusing `parseWindows` and `parsePanes`
**Decision**: `ListAllWindowsAndPanes` issues `list-windows -a` and `list-panes -a` with `#{session_name}` prepended before the existing window/pane format strings, splits once on `listDelim` to bucket rows by session, and delegates to the existing `parseWindows` and `parsePanes` functions.
**Why**: Reusing the exact existing format builders and parsers guarantees field-for-field equivalence (PR-nudge prefix, window-size prefix, 16-slot web tabs, legacy-note tail rejoin, dual-read agent options) and prevents pane duplication when a window is linked into multiple sessions (`_rk-pin-*`, `_rk-iso-*`, session groups).
**Rejected**: Grouping panes globally by `window_id` alone (would duplicate `PaneInfo` entries whenever `list-panes -a` emits a linked window once per session); writing a parallel parser (duplication drift hazard).
*Introduced by*: 261216-4bjr-tmux-global-queries-and-cmd-pipe

### Tmux Global Enumeration (`internal/tmux` & `internal/sessions`)

#### R1: Server-Wide Window and Pane Enumeration in `FetchSessions`
`internal/tmux` SHALL expose `ListAllWindowsAndPanes(ctx context.Context, server string) (map[string][]WindowInfo, error)` using two server-wide tmux reads — `list-windows -a -F "#{session_name}\t<windowListFormat>"` (via `tmuxExecList`) and `list-panes -a -F "#{session_name}\t<paneFormat>"` (via `tmuxExecServer`) — grouped by session name and reconciled via `reconcileAgentStatus`. `sessions.FetchLiveSessions` (`FetchSessions`) SHALL invoke `listAllWindowsFn` (`tmux.ListAllWindowsAndPanes`) instead of fanning out `listWindowsFn` per session, reducing a full derive pass to 4 server-wide tmux queries (`list-sessions`, `list-clients`, `list-windows -a`, `list-panes -a`). Single-session `tmux.ListWindows` and `tmux.ListWindowsStrict` MUST remain intact.

- **GIVEN** a live tmux server with `S` sessions (including multi-pane windows, user options, and windows linked across sessions such as `_rk-pin-*` or session groups)
- **WHEN** `sessions.FetchSessions(ctx, server, provider, resolve)` runs
- **THEN** at most 4 server-wide tmux queries are issued (`list-sessions`, `list-clients`, `list-windows -a`, `list-panes -a`)
- **AND** every session's `[]WindowInfo` and each window's `[]PaneInfo` (with no duplicated panes for linked windows) match per-session `ListWindows` field-for-field

- **GIVEN** `list-windows -a` returns non-empty output containing no `listDelim` tab delimiter
- **WHEN** `ListAllWindowsAndPanes` or `FetchLiveSessions` runs
- **THEN** `tmux.ErrNoFieldDelimiter` MUST propagate as an error rather than degrading to empty windows

- **GIVEN** `list-panes -a` fails transiently while `list-windows -a` succeeded
- **WHEN** `ListAllWindowsAndPanes` runs
- **THEN** windows are returned with empty `Panes` (matching `ListWindows`'s non-fatal pane-read contract)

### Persistent `tmux -C` Command Pipe (`internal/tmux/cmdpipe.go`)

#### R2: Daemon-Opt-In Persistent Per-Server Command Pipe & Routing
`internal/tmux` SHALL provide a concurrency-safe per-server `tmux -C` command pipe pool controlled by `EnableCommandPipe()`, `DisableCommandPipe()`, `CloseCommandPipes() error`, and `EvictCommandPipe(server string)`. The pipe MUST default to disabled so short-lived CLI commands stay on direct `exec.CommandContext`. When enabled, `tmuxExecServer` and `tmuxExecRawServer` (and transitively `tmuxExecList`) SHALL execute eligible commands over the target server's persistent `tmux -C` pipe, maintaining at most 1 pipe process per server and serializing concurrent callers safely.

- **GIVEN** `EnableCommandPipe()` has NOT been called
- **WHEN** `tmuxExecServer`, `tmuxExecRawServer`, or `tmuxExecList` runs
- **THEN** the command executes directly via `RunOutput` (`exec.CommandContext`) and no `tmux -C` child process is spawned

- **GIVEN** `EnableCommandPipe()` is active and a live server has at least one session
- **WHEN** multiple goroutines concurrently execute eligible commands (e.g., `list-sessions`, `list-windows -a`, `show-option`, `set-option`) against that server
- **THEN** commands share a single persistent `tmux -C` child process for that server, execute serially with zero data races under `-race`, and return output matching subprocess `RunOutput`

#### R3: Safety Invariants, Quoting, Framing & Subprocess Fallback
Before spawning a `tmux -C` pipe, the pool MUST probe the target server via a side-effect-free `list-sessions` call (bounded by a 2 s timeout) and MUST decline to spawn if the server is dead or has no sessions — never starting a dead server or creating sessions. The spawned client MUST run `ResolveBinary(nil)` with scrubbed child env (`TMUX`/`TMUX_PANE` removed), `serverArgs(server)`, `-C attach-session -t =<bootstrap> -f ignore-size` (NEVER `-r` / `read-only`), and drain the initial `%begin`/`%end` attach block before sending commands.

`formatTmuxCommand(args)` MUST strictly double-quote arguments (`\\`, `\"`, `\$`, `\t` escaped; bare `";"` argv tokens emitted as unquoted command separators) and MUST reject (triggering transparent `RunOutput` fallback) empty args, arguments containing `\n`/`\r`/`\x00`, malformed `;` placement, client-level flags (`-f`, `-L`, `-S`, `-C`, `-CC`, `-V`), and subprocess-only commands (`kill-server`, `start-server`, `new-session`, `attach-session`, `attach`, `detach-client`, `refresh-client`, `source-file`, `load-buffer`, `save-buffer`).

The response parser MUST use an unbounded-line `bufio.Reader` (`ReadString('\n')`), skip interleaved async `%*` notifications (`%output`, `%window-*`, `%session-*`, `%layout-change`, etc.), match exact `%begin <ts> <num> <flags>` to `%end`/`%error <ts> <num> <flags>`, return `%end` output preserving trailing newline semantics, and return `%error` lines as a Go error preserving tmux diagnostic text.

- **GIVEN** a dead or non-existent tmux socket
- **WHEN** `tmuxExecServer` runs with command pipe enabled
- **THEN** no `tmux -C` process is spawned, no tmux server is resurrected, and execution falls back transparently to `RunOutput`

- **GIVEN** a command with special characters (`$HOME`, `"quotes"`, `\backslash`, `;semi`, `#{format}`, `\t`, empty string `""`) or bare `";"` chained `SetWindowOptions`
- **WHEN** executed over the command pipe
- **THEN** values round-trip byte-identically without shell or variable expansion

- **GIVEN** an argument containing a raw newline `\n` or an ineligible command (`new-session`, `kill-server`, `source-file`)
- **WHEN** passed to `tmuxExecServer` / `tmuxExecRawServer` with command pipe enabled
- **THEN** execution falls back transparently to `RunOutput`

- **GIVEN** a `tmux -C` stream emitting interleaved `%output` / `%window-renamed` / `%session-changed` notifications and >128 KiB responses
- **WHEN** the response parser reads a command reply
- **THEN** async notifications are ignored cleanly and the full payload between matching `%begin` and `%end` is returned intact

#### R4: Cancellation, Timeout Kill & Eviction Semantics
If the caller's `ctx` expires or is cancelled while a command is in flight on a pipe, the pool MUST immediately kill the pipe process (`cmd.Process.Kill()` + bounded wait), evict it from the pool, and return `ctx.Err()` — a wedged or half-read pipe MUST NEVER be returned to the pool. If a cached pipe dies before completing a command (EOF / `%exit` / broken pipe), it MUST be evicted cleanly (never leaking zombie processes); a subsequent call opens a fresh pipe. `tmux.KillServer(server)` MUST evict `server`'s command pipe so teardown does not race or leak handles.

- **GIVEN** a command in flight on a server's `tmux -C` pipe whose caller `ctx` times out
- **WHEN** the timeout fires
- **THEN** the pipe process is killed immediately, removed from the pool, `ctx.Err()` is returned, and the next call against the server succeeds with a freshly opened pipe

- **GIVEN** a live server with an active command pipe
- **WHEN** `tmux.KillServer(server)` or `tmux.EvictCommandPipe(server)` is called
- **THEN** the server's `tmux -C` process exits and is removed from the pool with zero leaked processes

### Daemon Lifecycle Wiring (`cmd/xk/serve.go`)

#### R5: Daemon Startup, Socket-Removal Eviction & Graceful Shutdown
`cmd/xk/serve.go` SHALL call `tmux.EnableCommandPipe()` at daemon startup, close all pipes via `tmux.CloseCommandPipes()` on graceful shutdown (`defer` + explicit shutdown path), and wire `tmux.EvictCommandPipe` onto `tmuxctl`'s `supervisor.OnSocketRemoved` (chained with `snapshotter.OnServerRemoved` when snapshotting is enabled, and registered standalone when snapshotting is disabled).

- **GIVEN** `xk serve` starts up and shuts down gracefully
- **WHEN** a managed tmux server socket is later removed externally (`OnSocketRemoved`) or the daemon receives SIGINT/SIGTERM
- **THEN** removed servers' command pipes are evicted immediately and daemon shutdown closes every remaining command pipe with zero orphaned `tmux -C` processes

## Tasks

### Phase 1: Core Command Pipe & Global Enumeration

- [x] T001 Implement `app/backend/internal/tmux/cmdpipe.go` — daemon-opt-in per-server `tmux -C` command pipe pool (`EnableCommandPipe`, `DisableCommandPipe`, `CloseCommandPipes`, `EvictCommandPipe`), side-effect-free liveness probe + bootstrap selection, `-f ignore-size` plain-pipe attach + initial `%begin`/`%end` drain, strict `quoteTmuxArg`/`formatTmuxCommand` (bare `;` chains, ineligible commands & `\r`/`\n`/`\x00` fallback), `bufio.Reader` `%begin`/`%end`/`%error` framing parser skipping async notifications, and immediate kill+evict on `ctx` cancellation/timeout or EOF <!-- R2, R3, R4 -->
- [x] T002 Update `app/backend/internal/tmux/tmux.go` — extract `windowListFormat()`, add `ListAllWindowsAndPanes(ctx, server)` + pure `parseWindowsBySession`/`parsePanesBySession` (`list-windows -a` via `tmuxExecList` + `list-panes -a` grouped by `(sessionName, windowID)` with `reconcileAgentStatus`), route `tmuxExecServer` and `tmuxExecRawServer` through the command pipe when enabled and eligible with `RunOutput` fallback, and call `EvictCommandPipe(server)` in `KillServer` <!-- R1, R2, R4 -->

### Phase 2: Integration & Daemon Wiring

- [x] T003 Update `app/backend/internal/sessions/sessions.go`, `app/backend/internal/sessions/sessions_test.go`, and `app/backend/internal/sessions/operatorstate_test.go` — add `listAllWindowsFn = tmux.ListAllWindowsAndPanes`, replace `FetchLiveSessions`'s per-session `listWindowsFn` goroutine fan-out with server-wide `listAllWindowsFn` (propagating `ErrNoFieldDelimiter`), and update session unit-test stubs <!-- R1 -->
- [x] T004 Update `app/backend/cmd/xk/serve.go` — enable command pipe on daemon startup (`tmux.EnableCommandPipe()`), chain `tmux.EvictCommandPipe` onto `supervisor.OnSocketRemoved` (regardless of snapshotter availability), and close all command pipes on graceful shutdown (`tmux.CloseCommandPipes()`) <!-- R5 -->

### Phase 3: Tests, Race & Benchmark Verification

- [x] T005 Add `app/backend/internal/tmux/cmdpipe_test.go` — unit tests for `quoteTmuxArg`, `formatTmuxCommand`, and `%begin`/`%end`/`%error` framing parser (interleaved async notifications, `%error`, >128 KiB payload, `%exit`/EOF); isolated `rk-test-*` tmux integration tests verifying `ListAllWindowsAndPanes` vs `ListWindows` equivalence (multi-session, linked windows, `ErrNoFieldDelimiter`), concurrent pipe calls under `-race`, special chars + `;` chains, newline/ineligible subprocess fallback, timeout kill & respawn recovery, `KillServer`/`EvictCommandPipe` cleanup, and a `FetchSessions` before-vs-after benchmark; run `just lint` and `just test-backend-race` <!-- R1, R2, R3, R4, R5 -->

## Acceptance

### Functional Completeness

- [x] A-001 R1: `ListAllWindowsAndPanes` fetches windows and panes server-wide via `list-windows -a` (`tmuxExecList`) and `list-panes -a`, grouped by session name, and `sessions.FetchLiveSessions` uses it so a derive pass issues 4 server-wide tmux queries while `ListWindows`/`ListWindowsStrict` remain intact
- [x] A-002 R2: `internal/tmux/cmdpipe.go` provides `EnableCommandPipe`, `DisableCommandPipe`, `CloseCommandPipes`, and `EvictCommandPipe`; disabled by default; when enabled, `tmuxExecServer`/`tmuxExecRawServer`/`tmuxExecList` reuse at most 1 persistent `tmux -C` pipe per server safely across concurrent callers
- [x] A-003 R3: Pipe attach probes server liveness first (never starting a dead server), attaches with `-f ignore-size` (never `-r`), drains initial `%begin`/`%end`, quotes arguments strictly with bare `;` chain support, parses `%begin`/`%end`/`%error` while skipping async notifications, and falls back to `RunOutput` for ineligible commands or newline/NUL arguments
- [x] A-004 R4: Context cancellation/timeout mid-command kills and evicts the pipe immediately without returning a wedged pipe to the pool, dead pipes recover cleanly on subsequent calls, and `KillServer` evicts the server's pipe
- [x] A-005 R5: `cmd/xk/serve.go` enables the command pipe at startup, chains `EvictCommandPipe` onto `supervisor.OnSocketRemoved`, and closes all pipes cleanly on shutdown

### Behavioral Correctness

- [x] A-006 R1: Multi-session integration test proves `ListAllWindowsAndPanes` produces field-for-field equivalent `WindowInfo` and `PaneInfo` structs as per-session `ListWindows`, with zero duplicated panes for windows linked across sessions
- [x] A-007 R3: Round-trip integration test proves special characters (`$HOME`, quotes, backslashes, `;`, `#`, tabs, empty strings) and chained `SetWindowOptions` behave identically over the command pipe and via subprocess fallback

### Scenario Coverage

- [x] A-008 R2: Concurrent stress test (16+ goroutines) against a real isolated `rk-test-*` socket passes under `just test-backend-race` with zero data races
- [x] A-009 R3: Unit tests cover `quoteTmuxArg`, `formatTmuxCommand` (including bare `;` and ineligible fallbacks), and the framing parser with interleaved `%output`/`%window-*`/`%session-*` notifications, `%error`, and >128 KiB payloads
- [x] A-010 R1: Benchmark measures before (per-session subprocess) vs after (4 global `-a` queries over persistent `tmux -C` pipe) latency

### Edge Cases & Error Handling

- [x] A-011 R1: `ErrNoFieldDelimiter` propagates from `ListAllWindowsAndPanes` and `FetchLiveSessions`; transient `list-panes -a` failure degrades gracefully to windows with empty `Panes`
- [x] A-012 R3: Calling `tmuxExecServer` against a dead/non-existent socket with command pipe enabled does not resurrect a tmux server and falls back cleanly to `RunOutput`
- [x] A-013 R4: Timeout/cancellation integration test proves a wedged pipe is killed and evicted and the next call succeeds; `KillServer` and `CloseCommandPipes` leave zero orphaned `tmux -C` processes

### Code Quality

- [x] A-014 Pattern consistency: New code follows naming, test-seam, `rk-test-*` socket isolation, and error-wrapping conventions of `internal/tmux` and `internal/sessions`
- [x] A-015 No unnecessary duplication: `windowListFormat`, `parseWindows`, `parsePanes`, `serverArgs`, `ResolveBinary`, and `RunOutput` are reused rather than duplicated
- [x] A-016 Verification gates: `just lint` and `just test-backend-race` pass cleanly with zero new warnings or race findings
- [x] A-017 Constitution I (Process Execution): All `exec.CommandContext` calls use explicit argument slices and bounded timeouts — zero shell strings

### Security

- [x] A-018 R3: `quoteTmuxArg` and `formatTmuxCommand` prevent command injection over control-mode stdin by rejecting `\n`/`\r`/`\x00` (falling back to argv-slice `RunOutput`) and strictly escaping `\\`, `\"`, `\$` inside double quotes

## Notes

- Check items as you review: `- [x]`
- All acceptance items must pass before `/fab-continue` (hydrate)

## Deletion Candidates

- None — this change adds new functionality without making existing code redundant

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Use `strings.Cut(line, listDelim)` to peel off leading `#{session_name}` from `list-windows -a` and `list-panes -a` lines before feeding existing `parseWindows`/`parsePanes` | Reuses exact existing parsers without duplicating format-offset logic and handles linked windows per session | S:95 R:95 A:95 D:95 |
| 2 | Certain | Keep `cmdpipe` bootstrap selection side-effect-free (prefer `_rk-ctl` if present in `list-sessions`, else first existing session; never run `new-session`) | Preserves dead-server non-resurrection invariant (Constitution VI) and avoids extra tmux calls | S:90 R:90 A:95 D:90 |
| 3 | Certain | Use `bufio.Reader.ReadString('\n')` instead of `bufio.Scanner` for control-mode stdout framing | Avoids 64 KiB token limit on large `list-windows -a` / `capture-pane` replies | S:95 R:95 A:95 D:95 |
| 4 | Certain | Count `plan.md` tasks (5 tasks ≤ 5) → select LIGHT lane for `/fab-fff` (inline apply/hydrate/ship; separate review worker) | Matches `_pipeline.md` § Step 1 hardcoded threshold (`≤ 5 → LIGHT lane`) | S:95 R:90 A:95 D:95 |

4 assumptions (4 certain, 0 confident, 0 tentative).
