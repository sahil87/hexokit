# HexoKit skill: restore

Depth for one job: **bringing pre-shutdown workspaces and their agent conversations back after a reboot or mass kill**. Static topic page (`xk skill restore`); the [core bundle](../skill.md) covers when to reach for HexoKit.

Gate first, since HexoKit is optional:

```sh
command -v xk >/dev/null 2>&1 || exit 0
```

Restore is **user-initiated only**: run this page when the user asks, never from a timer or hook. Workspaces closed before shutdown stay closed — `.active.json` tracks only servers with ≥1 user-facing session, and daemon startup seals dead members into `.last-shutdown.json` while auto-tombstoning strays.

**Idle-at-composer rule:** Resumed agents load their transcript (`gig start session --resume <cli>:<id> --`) and sit **idle at the composer** waiting for input. **Never auto-prompt** resumed agents (~90% of agents are idle when shutdown occurs; continuing finished work is dangerous). Only message a pane if the user explicitly asks.

## 1. Fast path: single host

Check the pre-shutdown cohort and restore all (or one workspace) with `--resume`:

```sh
xk mux snapshot offers --json                             # pre-shutdown cohort only ([] when none)
xk mux snapshot restore --all --resume                    # restore all + resume captured agents idle
xk mux snapshot restore <server> --resume                 # or one workspace; omit --resume for shells only
```

The Host Overview UI's **Recovery** section exposes the same cohort with **Resume agents** checked by default.

## 2. Fast path: multi-VM (Conductor / Operator)

When recovering across remote HexoKit VMs registered on this host:

```sh
xk hosts list --json                                      # enumerate registered VMs
xk --host <name> mux snapshot offers --json               # inspect that VM's pre-shutdown cohort
xk --host <name> mux snapshot restore --all --resume      # restore + resume idle at composer
```

Inspect each restored VM after restore:

```sh
xk --host <name> mux inventory --json --agents-only
```

Report per VM and workspace: restored groups/tabs, resumed `<cli>:<id>` agents (sitting idle at composer), any pane sitting on a trust prompt (`waiting` — confirm with the user before sending `Down` + `Enter`), and any non-agent commands (`doppler`, dev servers) left as fresh shells.

## Over MCP

An MCP client runs the same cohort workflow (and can fall back to pane tools for pre-upgrade snapshots):

| Step | Tools |
|------|-------|
| 1. Inspect cohort | `snapshot_offers()` (or `snapshot_list()` for full history / tombstones) |
| 2. Inspect layout | `snapshot_show(server)` or `snapshot_show(server, at)` |
| 3. Restore + resume | `snapshot_restore(all, resume)` or `snapshot_restore(server, resume)` |
| 4. Verify states | `inventory(server)` — report `waiting` trust prompts; never auto-prompt `idle` agents |
| 5. Legacy fallback | `send(server, target, message)` + `capture(server, target, lines)` + `await(server, target, ready)` + `answer(server, target, key)` |

## 4. Verify, trust prompts, and boundaries

- **Trust prompts** (e.g. `$HOME`): `xk mux inventory --json -L <server>` shows `waiting`. Capture the pane with `xk mux capture -L <server> %N`; only accept (`Down` + `Enter`) if the user asks.
- **Workers belong to their operator.** Do not prompt worker panes directly; resume the operator and let the user or operator drive.
- **Windows closed after restore** were closed on purpose — check `${XDG_STATE_HOME:-$HOME/.local/state}/hexokit/snapshots/<server>.closed/` before recreating anything.
- **Non-agent commands** (`doppler`, tunnels, dev servers) are never relaunched; list them from the restore report so the user can restart what they need.
- **Stale daemon after `brew upgrade`:** If MCP `tools/call` fails while `initialize` works, compare `xk --version` with `readlink /proc/<pid>/exe` (or `xk daemon status`) — `(deleted)` means restart the daemon after checking `KillMode` below.

## 5. Fallback for pre-upgrade snapshots (no `agentSession`)

Snapshots written by older binaries omit `@rk_pane_agent_session` (visible via `xk mux snapshot show <server>`):

```sh
xk mux snapshot list --json | jq -r '.result[] | select(.audited_kill | not) | .server'
xk mux snapshot show <server> --at <unix>                 # pick pre-kill history if latest already has shells
xk mux snapshot restore <server>                          # layout-only fresh shells
gig chat ls --cwd /path/from/snapshot --limit 100 --json  # match by cwd + modified time (skip live:true)
xk mux send -L <server> %N --raw "gig start --resume <cli>:<id>"
xk mux send -L <server> %N --key Enter
xk mux await -L <server> --ready %N
```

Match `modified` against the kill time (when multiple chats share `$HOME`), confirm `#{pane_current_command}` switches to the agent CLI and `xk mux capture` shows the composer, and sit idle without prompting.

## 6. Before a planned update or restart

Under systemd's default `KillMode=control-group`, stopping the daemon kills every tmux server it started. `xk daemon autostart on` sets `KillMode=process`; verify hand-written units first:

```sh
systemctl show hexokit -p KillMode                # want KillMode=process
sudo mkdir -p /etc/systemd/system/hexokit.service.d && printf '[Service]\nKillMode=process\n' | sudo tee /etc/systemd/system/hexokit.service.d/killmode.conf && sudo systemctl daemon-reload
```
