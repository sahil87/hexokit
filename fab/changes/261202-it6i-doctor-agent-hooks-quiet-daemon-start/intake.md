# Intake: Doctor flags agent CLIs without hooks; first daemon start is quiet

**Change**: 261202-it6i-doctor-agent-hooks-quiet-daemon-start
**Created**: 2026-12-02

## Origin

> Execute step H3 (Doctor flags agent CLIs without hooks; first daemon start is quiet) of the plan at /Users/sahil/code/sahil87/hexokit/fab/plans/sahil/26-12-02-install-and-autostart-fixes.md. Read the whole plan first (Decisions and Rules bind you), then implement only the H3 Brief.

One-shot invocation. The plan (written 2026-12-02 from a `/fab-discuss` session, triaging lifetracker's `hexokit_todo.md`) is the source of truth. Its H3 Brief, verbatim:

> - `cmd/rk/doctor.go` agent hooks row: for each agent in the registry, binary on PATH but no hooks installed → warn and hint `rk agent setup`. No agent CLI on PATH → keep today's "optional" wording.
> - `internal/daemon/daemon.go` `reapStaleDaemonSocket`: run `has-session` first and log the teardown audit line (and kill) only for a session that exists. A fresh machine's first `rk daemon start` logs no WARN.
> - Tests for both. `No recording: CLI behavior`.

Binding plan rules relevant to H3: each step updates the memory and spec files it touches in the same change (Rule 6); CLI-only steps say `No recording: <reason>` in the PR (Rule 7); never run `rk daemon autostart on|off`, `loginctl enable-linger`, `launchctl bootstrap` or a reboot on the host (Rule 4 — H3 needs none of these). H3 has no dependencies and no VM use.

## Why

1. **Missing hooks go unnoticed.** On the four fleet machines the agent CLI (Claude Code, Codex, …) was often installed *after* HexoKit, so `rk agent setup` — which only wires harnesses whose binary is on PATH — skipped it. `rk doctor` then reports the agent-hooks row as `not installed (optional — install with \`rk agent setup\`)` regardless of whether an agent CLI is present, so nothing tells the user that pane agent state (active/waiting/idle) will never arrive. Without hooks, the dashboard's agent state is blank for that agent.
2. **First start looks broken.** On a fresh machine `rk daemon start` logs two `WARN tmux teardown … audit=kill` lines (one for `rk-daemon`, one for the legacy `rk` name) because `reapStaleDaemonSocket` emits the audit line before *every* `kill-session`, even when no such session (or no server) exists. Users read these as errors during setup.
3. **Why this approach.** The doctor already knows the registry and the binary-on-PATH gate (`agentBinaryOnPath`, used by `rk agent setup` itself), so the warning uses the same predicate the installer uses — doctor and installer can't disagree. For the reap, a `has-session` probe (`sessionExistsCtx`, already used across the package) keeps the audit line meaningful: it is logged exactly when a kill actually happens.

## What Changes

### 1. `rk doctor` agent hooks row — flag on-PATH agents without hooks

`agentHooksCheck` in `app/backend/cmd/rk/doctor.go` gains a binary-on-PATH seam (keeping the function pure, in the existing injected `(home, readFile, stat)` style — e.g. an added `onPath func(provider string) bool` parameter; production passes `agentBinaryOnPath`, tests pass a stub).

Per registry agent, after the existing `agentHooksStatus` classification:

- Broken artifacts (stale gen-1/gen-2, all embedded rk paths dangling, unreadable/malformed) → **FAIL, unchanged**, takes precedence.
- Hooks installed → counted as installed, unchanged.
- No hooks installed **and** the agent's binary on PATH → collected as "missing".

Row outcomes:

| State | OK | Note |
|---|---|---|
| Any broken artifact | false (FAIL, existing hint) | — |
| No agent CLI on PATH, nothing installed | true | `not installed (optional — install with \`rk agent setup\`)` — today's wording, unchanged |
| ≥1 on-PATH agent missing hooks | true (WARN-shaped) | leads with `WARNING: <name> (<binary>)[, …] on PATH without hooks — run \`rk agent setup\``; when other agents are installed, the existing `installed (generation 3): …` text follows |
| All on-PATH agents installed | true | existing `installed (generation 3): …` note, unchanged |

"Warn" is the doctor's established WARN shape: `OK: true` with a `WARNING: …` note (precedent: the reserved-port note at `doctor.go:311`, the held-back `~/.rk` tenant note at `doctor.go:744`). It is not a FAIL: hooks remain optional, and doctor's exit code / `--json` `ok` must not flip because an agent CLI is installed. The partial case (Claude hooked, Codex on PATH unhooked) also warns — the brief says "for each agent in the registry".

Exact note wording is an implementation detail within that shape; the hint must name `rk agent setup`.

### 2. `reapStaleDaemonSocket` — kill (and audit) only existing sessions

In `app/backend/internal/daemon/daemon.go`, for each of `SessionName`, `LegacySessionName`:

```go
if !sessionExistsCtx(ctx, session) {
    continue
}
slog.Warn("tmux teardown", "audit", "kill", "op", "kill-session", ...)
if err := runTmux(ctx, "kill-session", "-t", "="+session); err != nil {
    slog.Debug(...)
}
```

`sessionExistsCtx` is the existing exact-match `has-session -t =<name>` probe on `serverSocket`; a dead/absent server reads as "not exists". A session that vanishes between probe and kill still hits the existing Debug-suppressed error path. Session-scoped semantics (never `kill-server`, siblings spared) are unchanged. Update the function's doc comment (it currently says both kills are no-ops in the common path).

### 3. Tests

- `cmd/rk/doctor_test.go`: extend the `agentHooksFixture` cases — (a) no agent on PATH, nothing installed → OK with the unchanged optional note; (b) an agent on PATH without hooks → OK, note contains `WARNING` and `rk agent setup` and the agent's name; (c) one agent installed + another on PATH unhooked → OK, warns naming only the unhooked one, still lists the installed one; (d) a broken artifact still FAILs even with an unhooked agent on PATH. Existing call sites gain the new seam argument.
- `internal/daemon/daemon_test.go`: on the isolated test socket (existing `useTestSocket`/`withServerSocket` helpers, skipped without tmux), capture slog output and assert that reaping with no server / no daemon session emits no `tmux teardown` WARN; and that reaping with a live stale daemon session emits the audit line for that session only and kills it (siblings spared — the existing `SparesSiblings` test continues to pass).

PR body: `No recording: CLI behavior`.

## Affected Memory

- `run-kit/daemon-lifecycle`: (modify) § Stale-session reaping — the audit WARN and kill now run only for sessions `has-session` finds; cold start is silent. § `rk doctor` `agent hooks` row — add the on-PATH-without-hooks WARN outcome and the binary-on-PATH seam.
- `run-kit/agent-state`: (modify) § Doctor aggregation — note the per-agent on-PATH-without-hooks warning (same predicate as the installer's PATH gate).

## Impact

- `app/backend/cmd/rk/doctor.go` (`agentHooksCheck` signature + caller in `runDoctorChecks`), `app/backend/cmd/rk/doctor_test.go` (all `agentHooksCheck` call sites).
- `app/backend/internal/daemon/daemon.go` (`reapStaleDaemonSocket`), `app/backend/internal/daemon/daemon_test.go`.
- `docs/specs/agent-state.md` § doctor row only if its outcome list needs the new case (check during hydrate).
- No API, frontend, or desktop change. `--json` shape unchanged (only the note text differs).

## Open Questions

- None blocking.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Scope is the H3 Brief only: doctor agent-hooks row + `reapStaleDaemonSocket` + tests | Plan says implement only the H3 Brief; H1/H4/H6 own the neighbouring items | S:95 R:90 A:95 D:95 |
| 2 | Confident | "Warn" = doctor's WARN shape (`OK: true`, note starting `WARNING:`), not FAIL | Hooks are optional; existing WARN rows use this shape; a FAIL would flip `rk doctor`'s exit code on every machine that installs an agent CLI before running setup | S:80 R:85 A:85 D:75 |
| 3 | Certain | "On PATH" uses the installer's predicate `agentBinaryOnPath(provider)` via an injected seam | Same gate `rk agent setup` uses to skip agents — doctor and installer agree by construction; seam keeps the check host-independent like the existing (readFile, stat) seams | S:90 R:90 A:90 D:90 |
| 4 | Confident | Partial case (some agents hooked, another on PATH unhooked) also warns, naming only the unhooked ones | Brief: "for each agent in the registry, binary on PATH but no hooks installed → warn" | S:85 R:90 A:85 D:80 |
| 5 | Certain | Broken-artifact FAILs keep precedence over the new warning | Existing FAIL semantics are untouched by the brief | S:90 R:90 A:90 D:90 |
| 6 | Certain | Reap probes with existing `sessionExistsCtx` and skips both the audit line and the kill when absent | Brief: "run `has-session` first and log the teardown audit line (and kill) only for a session that exists"; helper already exists in the package | S:95 R:90 A:95 D:95 |
| 7 | Confident | Daemon test is tmux-backed on the isolated test socket with captured slog output | Matches the existing `TestReapStaleDaemonSocket_*` pattern (skip without tmux) | S:80 R:90 A:85 D:80 |
| 8 | Certain | PR states `No recording: CLI behavior` | Plan Rule 7 and the brief | S:95 R:95 A:95 D:95 |

8 assumptions (5 certain, 3 confident, 0 tentative, 0 unresolved).
