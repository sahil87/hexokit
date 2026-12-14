# HexoKit skill: cron

Depth for one job: **scheduling a prompt for later or on a cadence** — durable, per-tmux-server cron entries whose fire types the prompt into a target agent's chat. This is a static topic page (`xk skill cron`); the [core bundle](../skill.md) covers when to reach for HexoKit at all. Everything here is byte-identical on every invocation.

Gate first — HexoKit is optional and may be absent:

```sh
command -v xk >/dev/null 2>&1 || exit 0
```

## What a cron entry is

An entry is **a prompt plus a schedule**, stored in the resolved server's intent file (`$XDG_STATE_HOME/hexokit/cron/<server>.yaml`). At fire time HexoKit types the prompt into the target agent's chat through the injection engine and presses Enter, exactly as if a person had typed it — to run a command, ask the agent to run it in the prompt text. A daemon ticker evaluates the entries; an occurrence the daemon was down for is logged `missed`, never fired late. There are two exceptions: a `--cron` entry with `--catch-up once` fires once late after a gap, and a timed one-shot (`--in` / `--at`) always fires late rather than never.

Reach for it for **periodic checks** ("check on PR #123 every 30 minutes"), **idle nudges** ("if the build session has been quiet for 5m, ask it for a status"), **wall-clock reminders** ("remind me at 9am"), **one-shot timers** ("wake me in 20 minutes to re-check the deploy"), **plan completions** (wake an agent once when a queue group finishes), and wake-on-state work — a backoff ladder plus `--wake-on agent-state-change` reviews when agents finish instead of polling. The operator's clock is the daemon-seeded `operator loop` entry (on a server with HexoKit's operator state file; it mutes any older typed `operator tick` entry). It has no target or prompt — it runs a check and, only on a change, a one-shot run — and appears in `xk cron list` with target `operator loop`; tune it with `xk cron edit`/`mute`, but `xk cron add` cannot create it.

## `xk cron add` — one prompt, one schedule

```sh
xk cron add "check PRs" --every 1h
xk cron add "wake up" --idle-every 3m
xk cron add "tick" --backoff --min 2m --max 30m
xk cron add "standup" --cron "0 9 * * *" --catch-up once
xk cron add "re-check the deploy and report" --in 20m
xk cron add "anything waiting on me? one line" --backoff --min 3m --max 24m --wake-on agent-state-change --deliver skip-if-busy --session 4fe2abc-1c3b-4f7e-9a2d-8b5c4e1f0a37 --if-absent respawn
```

Exactly one schedule flag per entry:

- `--every <dur>` — a fixed interval (positive Go duration: `90s`, `1h`, `30m`).
- `--idle-every <dur>` — fire every `<dur>` of agent quiet: a flat backoff ladder whose count restarts on genuine activity (the clock's own deliveries never restart it).
- `--backoff [--min <dur>] [--max <dur>]` — a backoff ladder keyed on the target pane's idle epoch — resets on genuine activity, continues otherwise; `60s`→`30m` by default.
- `--cron "<expr>"` — a 5-field cron expression in the daemon's local time, validated at add time; `--catch-up once` opts into one late fire after a gap.
- `--in <dur>` or `--at <time>` — a **one-shot**: it fires once and its entry is then removed. `--in 20m` is turned into an absolute time when you add it, so a daemon restart does not move it. `--at` takes an RFC 3339 time with a zone (`2026-12-06T09:25:00+05:30`, or the output of `date -Iseconds -d '+2 hours'`) and must be in the future.

- `--once --wake-on plan-done --group <name>` — fire once when an autopilot queue group finishes.

On a repeating schedule, the wake flags add an agent-state trigger:

- `--wake-on agent-state-change` — the entry also fires on an actionable agent-state edge: a pane in scope going `waiting`/`idle` or vanishing (a pane going `active` never fires — an agent starting work needs nobody).
- `--wake-scope server` — the fingerprint scope (today only `server`).
- `--wake-debounce <dur>` (default `60s`) — hold the fire this long after the entry's own newest delivery; a burst coalesces into one fire. The knobs are a usage error without `--wake-on`. On `edit`, `--wake-on <event>` replaces the whole block and `--wake-on none` clears it.

### One-shot timers

Use a one-shot when you want one wake-up, not a cadence; a repeating entry that you plan to `rm` after its first fire is the wrong tool.

- **It fires late rather than never.** If the daemon was down, or the entry was muted, when its time passed, it fires on the first tick after that.
- **It waits for an idle agent by default.** `--deliver` defaults to `when-idle` for a one-shot, and the hold has no time limit. Pass `--deliver immediate` to type into a busy agent, or `--deliver skip-if-busy` to drop the timer if the agent is busy at that moment.
- **The first final outcome removes the entry.** `delivered`, `failed`, `skipped-busy`, `skipped-absent`, `notified-absent`, `rate-capped`, and a non-pending `respawn-failed` settle the timer. A pending respawn receipt keeps it due. A session resume without an argv delivers the prompt as part of the resume and settles the timer.
- **The delivery log is the record.** The entry no longer appears in `xk cron list`; the Cron Log line keeps its name, its outcome and how late it fired.
- Timed one-shots accept only a time. Use the untimed form below for a plan completion.

`--name` defaults to a prompt prefix. Success prints `<id> <name> [<schedule> -> <target>]`; `--json` prints the receipt `{"id","name","schedule","target"}` (the same four fields, as the same strings).

### Plan-done subscriptions

```sh
xk cron add "Review the auth plan PRs and report." --once --wake-on plan-done --group auth --role operator
```

`plan-done` means every item queued with `xk operator autopilot queue --group auth`
finished its pipeline. PRs are ready for review and may still be open. A paused or
skipped item keeps the group from completing. Items queued without a group produce
no plan event.

The subscription sees matching events recorded at or after creation. If the target might disappear, choose `--if-absent notify` or `respawn`. The default `skip` settles the subscription when the target is absent. An idle hold or pending respawn keeps it due for delivery. The list and add receipt show `once on plan-done auth`.

Cron appends a blank line and one machine-readable line to the prompt:

```text
[rk event] plan-done server=work group=auth items=2 prs=https://github.com/example/repo/pull/42
```

The fields always appear in this order. `prs` is a comma-separated list of up
to 20 URLs or `none`. Extra URLs are counted in a final `prs_omitted=<n>` field.
`server` names the entry's server, where the plan completed.

## Targets: auto-capture down the ladder

Run inside a tmux pane, the target defaults down a ladder — your window's role when it carries any `@rk_win_role`, else your pane's agent session, else your own pane — and the creator is auto-captured (`$TMUX_PANE` + now). Explicit flags override (mutually exclusive):

- `--role <role>` — a server role (the `@rk_win_role` value, e.g. `operator`)
- `--session <ref>` — an agent session ref
- `--pane %N` — a pane id

**Outside tmux an explicit target flag is required** — a typed command must not guess a target.

### Deliver to an agent on another tmux server

```sh
xk cron add "Review the auth plan PRs" --once --wake-on plan-done --group auth --role conductor --target-server home -L work
```

`--target-server` requires `--role`, `--session`, or `--pane`. Both tmux servers are on the same machine. `-L` selects the entry file, events, and log. The target above displays as `role:conductor@home`.

## Delivery and absent-target policies

- `--deliver immediate|when-idle|skip-if-busy` (default `immediate`; `when-idle` for a one-shot): `when-idle` holds the fire while the target pane's agent reads busy; `skip-if-busy` reads the state once at due time and drops a busy-pane fire (logged `skipped-busy`).
- `--if-absent skip|notify|respawn` (default `skip`) applies when the target server is down or the target fails to resolve. Foreign-target notifications name both servers. With `respawn`, role and pane targets require `--respawn <arg>` at add time. Repeat the flag once per argv element. `{server}` resolves to the tmux server the target lives on, the entry's own unless `--target-server` names another. An absent raw pane target degrades to `notify` even with an argv. A session target with no argv resumes its closed session on a live target server and degrades to `notify` when that server is down.

### Restart a stale target

Use `--fresh-after <duration>` on a one-shot with a role target and `--if-absent respawn` with a command. `1h` matches Claude Code's prompt-cache lifetime. Cron rechecks the idle epoch before closing a single-pane window, running the respawn argv, and logging a pending `respawned (fresh: idle …)`. The last window closes its session, and the last session closes its tmux server, so the command must recreate them as needed, as `xk conductor` does. Fires for the retired pane wait for the next tick to resolve the replacement. A changed state, another pane, a retirement error, or an earlier delivery attempt to the same pane sends the fire through its normal delivery policy.

```sh
xk cron add "The auth plan finished." --once --wake-on plan-done --group auth \
  --role conductor --target-server rk-daemon \
  --if-absent respawn --respawn xk --respawn conductor --fresh-after 1h -L work
```

## Managing entries

```sh
xk cron list [--json]              # one row per entry: id, name, schedule, target, deliver, flags, last-fired
xk cron mute a3f9                  # indefinite mute (the evaluator skips its fires)
xk cron mute a3f9 --for 2h         # lease: muted until now+2h, resumes on its own
xk cron mute a3f9 --off            # unmute (clears flag and lease)
xk cron pin a3f9                   # exempt from orphan expiry; --off unpins
xk cron edit a3f9 --idle-every 3m  # replace one field in place, keeping id + history
xk cron edit k7q2 --in 45m         # re-arm a one-shot (keeps its stored --deliver policy)
xk cron rm a3f9                    # remove by id
```

`list` reads disk only. `list --json` emits a JSON array in the standard envelope (`{"ok":true,"result":[…]}`) with `target_server` on every record, set to `""` for local targets. Fire log lines include `target_server` for foreign targets. The delivery rate cap counts by target server and pane within each entry server's log. `rm --json` prints `{"id","removed":true}` and `mute --json` prints `{"id","muted","until"?}` inside the same envelope. `until` (RFC 3339) appears on a `--for` lease and `muted:false` on `--off`. `edit` replaces the fields you pass and rejects a bare `edit <id>`. **Target and creator are immutable**. To retarget, `rm` + `add`. Schedule and delivery policy changes log `rescheduled` and reset the schedule anchor. `--wake-on <event>` replaces the wake block and `--wake-on none` clears it. Both forms leave the schedule anchor intact. `--fresh-after 0` clears the idle threshold. Changing `--if-absent` to `skip` or `notify` clears both the argv and the threshold.

Every entry-file verb resolves one server via `-L/--server` — else your own server (from `$TMUX`), else `default`. `xk cron tick` runs one flock-guarded evaluation sweep across every live server (the debug invoker — the daemon ticks on its own, so `tick` rejects `-L`).

## Worked examples

```sh
# Check on PR #123 every 30 minutes and tell me if CI fails (targets this pane by auto-capture):
xk cron add "check on PR #123 with gh and tell me if CI fails" --every 30m

# Idle nudge to a specific session:
xk cron add "post a status line on where you are" --idle-every 5m --session 4fe2abc-1c3b-4f7e-9a2d-8b5c4e1f0a37

# A 9am wall-clock reminder, catching up once if the daemon was down:
xk cron add "morning standup soon — summarize what I have open" --cron "0 9 * * *" --catch-up once --role operator

# Mute the operator loop for 2h (the lease lapses on its own):
xk cron mute "$(xk cron list --json | jq -r '.result[] | select(.name == "operator loop") | .id')" --for 2h
```

## Gotchas

- **A mute lease beats an indefinite mute** — `--for` writes `muted_until` and clears the flag; when the lease lapses the entry resumes with no write needed. An in-session loop that renews the lease each tick holds the entry back while it is alive.
- A plain `mute` clears any lease (indefinite wins); `mute --off` clears both.
- An entry whose target has vanished fires its `--if-absent` disposition and, unpinned, accrues an orphan streak toward expiry — `pin` the entries that must survive a closed session.
- Unparsable schedules fail at add time, not fire time; a `--cron` entry without `--catch-up` logs missed occurrences and waits for the next one.
