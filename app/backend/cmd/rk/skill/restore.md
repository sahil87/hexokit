# HexoKit skill: restore

Depth for one job: **bringing tmux servers and their agent sessions back after an update or restart killed them**. This is a static topic page (`xk skill restore`); the [core bundle](../skill.md) covers when to reach for HexoKit at all. Everything here is byte-identical on every invocation.

Gate first, since HexoKit is optional and may be absent:

```sh
command -v xk >/dev/null 2>&1 || exit 0
```

Restore is **user-initiated only**: run this page when the user asks for it, never from a timer or a hook. A server or window the user killed on purpose stays dead.

**The UI's Recovery section (Restore, Restore all) brings back layouts, never agents.** Every pane returns as a fresh shell at its recorded cwd, and the latest snapshot then shows those shells. After a UI restore, go to step 2 at once for the pre-kill history entry (the fresh shells push it out within minutes), then continue at step 4: matching, resuming and prompting each agent is still yours.

## What survives a kill

The daemon snapshots each covered tmux server's layout (sessions, windows, pane cwds, HexoKit window options) under `${XDG_STATE_HOME:-$HOME/.local/state}/hexokit/snapshots/<server>/` on every change. Processes are not kept: a restore gives **fresh shells** at the recorded cwds, and every agent in them has to be resumed. The snapshot records each pane's foreground command **name** (`claude`, `codex`, `doppler`), never its arguments or the agent's conversation id.

Why servers die together:

- **The daemon runs under a systemd unit.** Every tmux server it started lives in the unit's cgroup, and systemd's default `KillMode=control-group` kills them all when the unit stops: `xk daemon stop --force`, `systemctl restart`, an upgrade that restarts it. `KillMode=process` keeps them alive across restarts. The unit `xk daemon autostart on` writes already has it; a hand-written unit needs the drop-in under **Before a planned update or restart**.
- **The host rebooted.** Nothing survives.

When the daemon dies **with** its servers, nothing observes the deaths: no `died` tombstone is written and `xk mux snapshot list` still reports `live`. Trust the socket, not the STATE column.

**An upgrade can instead leave the daemon running stale.** `brew upgrade` does not restart it and removes the old keg. MCP `initialize` and `tools/list` still answer, with the old version, but every `tools/call` fails with `exit -1: ` or an empty `operational` message, because each call execs the deleted binary; the `xk` CLI still works. Compare `xk --version` with `readlink /proc/<pid>/exe`, the pid from `systemctl show hexokit -p MainPID --value` or the port owner `xk daemon status` names. A `(deleted)` path means the daemon needs a restart: do the KillMode check under **Before a planned update or restart** first.

## 1. Find the dead servers

```sh
xk mux snapshot list --json | jq -r '.result[] | select(.audited_kill | not) | .server'   # has a snapshot
xk mux inventory --json | jq -r '.result.servers[].server'                                # alive now
```

Dead = in the first list, missing from the second (`inventory` lists live servers only). Leave out:

- `audited_kill: true` rows: killed through HexoKit on purpose (`xk mux reap`, a UI kill), already filtered above.
- `rk-daemon`: the daemon recreates its own server on `xk daemon start`.
- Anything the user says is retired. When unsure, list the dead servers and ask before restoring.

## 2. Pick the snapshot

```sh
xk mux snapshot show <server>                     # latest: session → window → pane  cwd  [command]
ls "${XDG_STATE_HOME:-$HOME/.local/state}/hexokit/snapshots/<server>/"   # history: <unix>.json, oldest first
xk mux snapshot show <server> --at <unix>         # one history entry
```

The latest is right when nothing touched the server after it died. If it was brought back once already (panes show `[zsh]` where agents ran), use the last history entry from **before** the kill: its `[claude]` panes are your work list.

History keeps 10 entries per server, and a running daemon snapshots every change, so a restored server's fresh shells push the pre-kill entry out within minutes. Copy that `<unix>.json` somewhere safe before you restore anything.

## 3. Restore the layout

```sh
xk mux snapshot restore <server>                  # add --at <unix> for a history entry
```

It refuses a server that is alive with sessions and touches nothing. The report names each window's former command (`was running: claude`). Restore one server at a time and keep each report.

## 4. Match each agent pane to its conversation

Snapshots carry no conversation id, so ask gig, which locates every agent CLI's chats:

```sh
# conversations in this checkout, newest first; live:true = a running process still holds it
gig chat ls --cwd /path/from/snapshot --limit 100 --json | jq -r '.result[] | "\(.modified) \(.chat) live=\(.live) \(.path)"'
# one chat's file path on its own
gig chat path claude:<session-id> --json | jq -r '.result.path'
```

The rows carry `chat` (`<cli>:<id>`), `cli`, `id`, `path`, `cwd`, `modified` and `live`. The `chat` reference is the thing you resume in step 5.

- **`live: true`** means a running process still holds that conversation — never resume those twice. A row freshly `live` after a restart may be another window's agent on the same checkout.
- **`live: null`** means that CLI gives no way to tell (most readers, Codex among them) — inconclusive, never a reason to skip a row. Resume it only if nothing else claims the same chat.
- The listing is capped (`--limit`, 20 by default) and skips CLIs whose chats cannot be listed (opencode exports them; the `warnings` array says so). A conversation you cannot see here is not absent — `gig chat path <cli>:<id>` resolves an id you already know.
- **Several chats shared one cwd** (two windows in `$HOME`): match `modified` to when the kill happened (a chat modified within seconds was open when it happened) and the pane's recorded command in `snapshot show` to the row's `cli`.
- **No row for a pane's CLI**: that agent either never received a prompt or that CLI does not list — check `warnings` before concluding.

gig locates chats and never prints their content. `gig --version` on the box confirms the definitions behind it; check `gig chat ls --cwd . --json` before relying on it.

## 5. Resume one pane at a time

Get pane ids from `xk mux inventory --json -L <server>`, and skip the `_rk-ctl` session (role `control`; it is HexoKit's own). A window with several panes makes a window target ambiguous: map the snapshot's `pane <index>:` to its live id with `tmux -L <server> list-panes -t '=<session>:<window>' -F '#{pane_index} #{pane_id}'` and target that `%N`.

```sh
# the argv first, then the same reference through gig start
gig who session --resume <cli>:<id> --json | jq -r '.result.command.start | map(@sh) | join(" ")'  # inspect
xk mux send -L <server> %N --raw "gig start --resume <cli>:<id>"
xk mux send -L <server> %N --key Enter
xk mux await -L <server> --ready %N               # ready | settled (inspect) | parked | narrow
xk mux send -L <server> %N --key Down --key Enter # only after identifying the trust prompt
```

- Resume with the CLI that wrote the chat — the reference's `<cli>` half names it, and gig composes that CLI's resume arguments (`--resume`, `resume`, `--session`, `--conversation`… per CLI).
- A shell pane has no agent state. Expect the `sending ungated` warning, then `pasted` for the launch command and `sent` for Enter. For the same reason `await` can report `settled` within seconds, before the agent has drawn anything: the resume took only when `tmux -L <server> display -p -t %N '#{pane_current_command}'` prints the agent's process name (`claude`, `codex`, …) and `xk mux capture -L <server> %N` shows its composer.
- A trust prompt for `$HOME` opens on **No, exit**: `Down` then `Enter` accepts. Inspect the pane before answering a wall, including after a `settled` report.
- A resumed agent loads its conversation and waits. It does nothing until prompted.

## 6. Before you prompt anyone

- **Read the agent's last turn first.** If its last tool call is what killed the servers (`xk daemon stop`, `daemon restart`, `brew upgrade`, `systemctl restart`, `kill-server`), it may run it again. Its first message from you says when the kill happened, that the daemon is back, and not to stop or restart it.
- **Workers belong to their operator.** Resume the operator or coordinator, tell it its worker panes are back, and let it choose which to resume. Never prompt a worker directly.
- **A window closed after the restore was closed on purpose.** Check `${XDG_STATE_HOME:-$HOME/.local/state}/hexokit/snapshots/<server>.closed/` for records newer than the restore before you recreate anything.
- **Non-agent commands** (`doppler`, tunnels, dev servers): the report names only the binary. Tell the user; never guess the arguments.

## 7. Verify and report

```sh
xk mux inventory --json | jq -r '.result.servers[] | .server as $s | .panes[] | "\($s) \(.session):\(.window_index) \(.command) \(.cwd)"'
```

Tell the user, per server and window: resumed `<uuid>`, left alone (and why), or not resumable (no transcript, non-agent command). A pane whose command still reads as the shell never launched its agent.

## Over MCP

An MCP client runs the same steps through this server's tools. Pass `server` to every pane tool: the MCP server has no pane of its own.

| Step | Tools |
|------|-------|
| 1. Find | `snapshot_list()` rows missing from `inventory()` |
| 2. Pick | `snapshot_show(server)`, or `snapshot_show(server, at)` for a history entry |
| 3. Restore | `snapshot_restore(server)` or `snapshot_restore(server, at)` |
| 4. Match | `send(server, target, message)` the step-4 commands into a restored shell pane, then `capture(server, target, lines)` |
| 5. Resume | `send(server, target, message)` the launch command, `await(server, target, ready)`, then `answer(server, target, key)` for a wall. On `submit_unverified`, capture the pane to check whether the shell started the launcher before resending |
| 6. Read first | `capture(server, target, lines)` the resumed agent's screen before you send it anything |
| 7. Verify | `inventory(server)` |

No tool reads files, so anything in steps 2 and 4 that lists chats or reads a history entry runs in a restored pane's own shell: `send` types the `gig chat ls` / `gig chat path` command, `capture` reads the output. A server that is still dead never needs a history entry (nothing touched it, so its latest is right), and one that is already alive has shell panes to run them in.

## Before a planned update or restart

Check the daemon's unit: under `KillMode=control-group` the restart itself kills every tmux server. A hand-written system unit (`hexokit` below) needs this drop-in, which takes root, and a `daemon-reload` before the restart:

```sh
systemctl show hexokit -p KillMode                # want KillMode=process
sudo mkdir -p /etc/systemd/system/hexokit.service.d && printf '[Service]\nKillMode=process\n' | sudo tee /etc/systemd/system/hexokit.service.d/killmode.conf && sudo systemctl daemon-reload
```

Then record which conversation each pane holds, the one fact snapshots lack. The authoritative map is the pane's own agent-session identity, plus the session/window/pane indices that let you match each restored pane after tmux assigns new ids. Capture it per server and pane; the current option wins, and a pane from before the rename carries only the legacy option, which production still reads:

```sh
for s in $(xk mux inventory --json | jq -r '.result.servers[].server'); do
  tmux -L "$s" list-panes -a -F "$s #{session_name} #{window_index} #{pane_index} #{pane_id} #{pane_current_command} #{@rk_pane_agent_session} #{@rk_pane_chat}"
done > ~/pane-chats-before-restart.txt
# supplement: the CLIs' own listings (inconclusive where live is null or a CLI is unlisted)
gig chat ls --limit 100 --json | jq -r '.result[] | "\(.chat) \(.cwd) live=\(.live)"' >> ~/pane-chats-before-restart.txt
```

Match a restored pane by its `session:window.pane` indices (the restore keeps names and indices where it can) or by its former command. After the kill, each pane with a `<cli>:<id>` in either identity column resumes in step 5 by that reference. Only a pane with BOTH option columns empty was mid-boot or idle-unprompted — treat that as no conversation. A listing marked `live: null` (or a CLI the listing skipped) is unknown liveness, not proof the chat is gone.
