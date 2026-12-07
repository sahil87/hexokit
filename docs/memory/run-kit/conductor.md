---
type: memory
description: "Machine-wide Conductor launcher on the rk-daemon tmux server. Covers role-based lookup, the daemon precondition, socket-directory locking, verified window creation and cleanup, agent selection and kickoff, CLI receipts, the Conductors board, and restart behavior."
---
# Conductor

**Domain**: run-kit

## Overview

The Conductor places and manages work across workspaces on one machine. `rk conductor` locates or starts its agent in tmux. The launcher creates a detached window named `conductor` in `_rk-conductor` on the `rk-daemon` server. The stored window option `@rk_win_role=conductor` identifies the Conductor. See [session roles and visibility](/run-kit/tmux-sessions.md#hidden-agent-sessions).

## Requirements

### Requirement: Daemon gate and singleton lookup

The command MUST first call `daemon.ProbeRunningSession`, a bounded `tmux -N` session listing on `rk-daemon` that prefers the exact `rk-daemon` session name and accepts the legacy `rk` name. Tmux's missing-server and missing-session diagnostics mean absence. Other probe errors, including failure to execute tmux, retain their diagnostic. An absent daemon session produces a message naming `rk daemon start`.

The command creates `<state home>/conductor` with mode `0700` when missing. It MUST hold an exclusive `flock` on `tmux.SocketDir()` from before lookup through creation, verification, and any cleanup. The directory is `tmux-<uid>` under `TMUX_TMPDIR`, defaulting to `/tmp` when unset. Lock acquisition is bounded by the setup context. `FindConductorWindow` returns the first role carrier in tmux listing order and its lowest-index pane. Lookup uses the role across the home server, so a surviving shell or a renamed or moved role carrier still resolves. A hit reports `created: false`, leaves the pane untouched, and leaves the client's current tmux target in place.

#### Scenario: Concurrent invocations

- **GIVEN** the daemon is running, no window carries the role, and two callers use different state homes with the same tmux socket
- **WHEN** both invoke `rk conductor --json`
- **THEN** both receipts identify the same window, one with `created: true` and one with `created: false`

### Requirement: Verify detached window creation

`tmux.LaunchConductorWindow` MUST use `-N` for each tmux call. The creation batch starts with an exact `has-session` check for the probed daemon session. It creates `_rk-conductor` with the Conductor as its first window or adds the window at the lowest free index in the existing session. The creation and role stamp run in the same invocation. Pane exit follows normal tmux behavior, with `remain-on-exit` left to the existing settings.

The birth receipt carries the server PID, session, window ID, and pane ID. A single read targeted at the receipt's window ID in `_rk-conductor` MUST confirm the ID, server PID, session membership, and `conductor` role. A linked or grouped window still verifies while it belongs to `_rk-conductor`. The verification read defines the boundary of the launch contract.

After a failed creation or verification, cleanup uses a fresh bounded context and deduplicates windows by ID. With a receipt, cleanup can kill its window if the ID was absent from the pre-launch listing and remove misplaced role stamps on other windows. Without a receipt, it can kill role carriers absent from the pre-launch listing and unset the role on pre-existing windows that carry it. Every mutation checks the server PID inside the tmux request through `if-shell -F`, using the receipt PID when available and the pre-launch PID otherwise.

### Requirement: Agent resolution and kickoff

On a miss, preset resolution uses the `_rk-conductor` group on `rk-daemon`, then the server preset, then the gig default. The bounded agent lookup uses an empty repository root and resolves gig's `orchestrator` role. An unregistered role falls back to `session`, and gig lookup failure uses the default launcher. The window runs `riff.SkillPaneCommand(agent.Launcher, "")` in the Conductor working directory, with an interactive shell fallback.

After releasing the lock and issuing a `created: true` receipt, the launcher sends the following text using the shared agent kickoff delivery. It waits through interactive gates up to the server-mode readiness deadline and stops if the pane disappears.

```text
Run `rk skill conductor` and follow its output as your Conductor skill for this session. If the command fails, tell the user and stop.
```

Delivery failure leaves the launch successful and prints the pasteable prompt and `kickoff: undelivered reason=<reason> prompt=%q dir=%q` on stderr. Reasons are `parked`, `narrow`, `gone`, `timeout`, and `send-error`. The launcher is CLI-only. The kickoff calls `rk skill conductor`, which returns an unknown-topic error with the shipped skill bundle.

### Requirement: Receipt and exit codes

`rk conductor [--json]` takes zero positional arguments. Its default output reports whether it started or found the Conductor and includes the window, pane, and server. The second line links to `<origin>/<server>/<window id without @>`. `--json` emits one shared-envelope document with exactly `server`, `window`, `pane`, and `created` in the result, for example `{"ok":true,"result":{"server":"rk-daemon","window":"@5","pane":"%7","created":false}}`. Command errors reported by `RunE` use the shared JSON error envelope in JSON mode.

| Exit | Meaning |
|------|---------|
| `0` | Existing or created window, including an undelivered kickoff |
| `1` | Daemon session absent or local setup failure |
| `2` | Usage error |
| `3` | Tmux probe, lookup, creation, or verification failure |

### Requirement: Session lifetime and addressing

`rk daemon stop` and a plain `rk daemon restart` leave the Conductor's sibling session alive. `rk daemon restart --full` kills the shared server and its windows. After a full restart or reboot, a caller can recreate the Conductor with `rk conductor` once the daemon is available. See [daemon lifecycle](/run-kit/daemon-lifecycle.md).

`rk mux sessions --all` reports the session role `conductor`. `rk cron add ... --role conductor -L rk-daemon` can target its window. The dashboard’s Conductors board at `/board/conductors` includes the window by its `conductor` role, including while `_rk-conductor` is hidden from the sidebar. The receipt URL opens the window directly. See [built-in boards](/run-kit/ui/boards.md#built-in-boards).

## Known Limitation

If the tmux server is replaced between the pre-launch listing and window creation, and the creation client times out before it receives a birth receipt, cleanup uses the pre-launch server PID. It skips the replacement server, where a newly stamped Conductor window can remain.

## Design Decisions

### Working directory in the state home

**Decision**: The agent starts in `<state home>/conductor`.
**Why**: The stable working directory lets Claude Code retain its trust decision across launches.
**Rejected**: The user's home directory, where Claude Code asks for trust on every start.
*Introduced by*: 261206-vobr-rk-conductor-launcher

### Lock the tmux socket directory

**Decision**: All callers lock the directory that holds the home server's socket.
**Why**: Callers sharing a tmux server resolve the same socket directory, including callers with different `XDG_STATE_HOME` values.
**Rejected**: A lock in the state home, which would allow callers with different state homes to launch concurrently.
*Introduced by*: 261206-vobr-rk-conductor-launcher

### Create the session with a role-stamped window

**Decision**: A missing session starts with the Conductor window. One tmux batch checks the daemon session, creates the window, and stamps the role. Each launch call uses `-N`.
**Why**: A separate create and stamp can leave a window that lookup cannot find. `-N` prevents the launch from starting a server when the daemon disappears.
**Rejected**: A placeholder session window that could survive an interruption and expose the session in the sidebar.
*Introduced by*: 261206-vobr-rk-conductor-launcher
