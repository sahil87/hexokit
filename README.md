# <img src="https://raw.githubusercontent.com/sahil87/hexokit/main/assets/logo.svg" alt="HexoKit logo" width="32" height="32"> HexoKit

> Part of [HexoKit](https://hexokit.com) — see all projects there.

[![Latest release](https://img.shields.io/github/v/release/sahil87/hexokit)](https://github.com/sahil87/hexokit/releases) [![Downloads](https://img.shields.io/github/downloads/sahil87/hexokit/total)](https://github.com/sahil87/hexokit/releases) [![Stars](https://img.shields.io/github/stars/sahil87/hexokit?style=social)](https://github.com/sahil87/hexokit/stargazers)

**Your tmux, in the browser and on your phone.** HexoKit is a remote console for the machine you actually work on — every tmux session and pane as a live terminal, in a sidebar, from your desk or your couch. It's the modern, terminal-native answer to the old server web-console: nothing to configure, no database, state read straight from tmux.

What makes it so good right now is what tends to run in those panes: **AI coding agents, many at once.** `xk riff` spawns each one in its own [git worktree](https://github.com/sahil87/wt), and the dashboard lets you watch the whole fleet. But HexoKit never wraps the agent — a pane is just a pane. It's equally a build, a REPL, an ssh session, `htop`. **The agent is one of the things you run, not the thing HexoKit is.** That's the point: when the agent tooling churns underneath you (and it does, monthly), the terminal layer stays put.

## Install

```sh
curl -fsSL https://hexokit.com/install | sh
```

Installs the entire HexoKit toolkit via Homebrew, handling tap trust automatically. HexoKit relies on its sibling tools (`wt` for the riff worktree flow), so the full-toolkit install is the supported path. The formula installs the `hexokit` command with `xk` as its fully interchangeable short name (`rk` and `run-kit` are aliases too) — every command here works with any of them.

Install your agent CLI (Claude Code, Codex, …) before HexoKit, or run `xk agent setup` after installing one — the install wires dashboard hooks only for agent CLIs already on your `PATH`.

Requires **tmux ≥ 3.4** (checked at runtime; `xk doctor` reports your version). See the [install & access guide](docs/site/install.md) for prerequisites, upgrades, and troubleshooting.

## Quick start

Three commands from install to a guided tour:

```bash
xk daemon start                 # start the dashboard daemon on :6123
open http://localhost:6123      # open the dashboard (xdg-open on Linux)

# in a tmux session (tmux new -s work if you aren't in one):
xk tutorial                     # guided first run — an agent walks you through the product, act by act
```

Then spawn your first real agent workspace — a git worktree, a tmux window inside it, your agent launched:

```bash
xk riff                         # spawn an agent workspace (--skill /name picks the slash-command)
```

The new workspace appears in the sidebar; click into it to drive the agent — or any command — from the dashboard, on any device.

Two optional extras:

- `shll setup agent` (once per machine; run automatically at the end of a toolkit install) makes agent panes report live **busy/waiting/idle** state in the dashboard — see [Agent state](#agent-state).
- The [desktop app](#desktop-app) is an alternative front door on macOS and Linux: `xk desktop install`, then one **Start & connect** click replaces the `daemon start` + `open` steps.

To upgrade later, `xk update` pulls the latest version via Homebrew and restarts the daemon. Coming from the old `rk` Homebrew formula, or something failing? See the [install & access guide](docs/site/install.md) and `xk doctor`.

## Why HexoKit?

|  | HexoKit |
|--|---------|
| **It is** | A remote, phone-first **console for your tmux** — agent-agnostic, no database, state derived from tmux + filesystem. A spawner (`xk riff`) and a dashboard (`xk serve`) that compose. |
| **It isn't** | An agent wrapper. It doesn't speak any agent's protocol, parse any agent's output, or care what's in the pane. That's deliberate — it's what makes it outlive whichever agent you run. |

- **One command per parallel agent** — `xk riff` creates a worktree, opens a tmux window in it, and launches your agent. `xk riff -N 3` spawns three workspaces in parallel; failures roll back cleanly.
- **Watch a whole fleet, from anywhere** — every tmux session and pane shows up in a sidebar. Click for a live browser terminal; pin several into a [board](#boards--watch-many-panes-at-once); open the same dashboard on your phone over Tailscale.
- **Mobile-first, keyboard-first** — `Cmd+K` command palette is the primary discovery surface. Touch targets are tuned for mobile so you can steer a session from your phone while away from your desk.
- **The dashboard layer over [`fab-kit`](https://github.com/sahil87/fab-kit) and [`wt`](https://github.com/sahil87/wt)** — `xk riff --skill /fab-fff` launches a full fab-kit pipeline in an isolated worktree. Reach for HexoKit when you have more parallel changes than one terminal can hold.

## Screenshots

<img alt="Desktop — terminal session with sidebar (servers, sessions, panes) and host stats" src="https://github.com/user-attachments/assets/fbbe6171-e265-424a-b3fa-1a3194de3a09" />

<img alt="Desktop — driving an AI coding agent from the dashboard: boards and sessions in the sidebar, a live agent pane mid-task, host stats" src="https://raw.githubusercontent.com/sahil87/hexokit/main/docs/img/dashboard-agent-session.webp" />

<p>
  <img width="32%" alt="Mobile menu — drawer with servers, sessions, and panes" src="https://github.com/user-attachments/assets/1326355e-6031-4620-9ce9-355b82bf8313" />
  <img width="32%" alt="Mobile dashboard — session and window overview" src="https://github.com/user-attachments/assets/35645b54-d6d4-463f-8dc3-9d44e4c76dd5" />
  <img width="32%" alt="Mobile terminal session" src="https://github.com/user-attachments/assets/f07a0166-7674-41fe-8376-ef34fd2a1afb" />
</p>

## The mental model

HexoKit is two independent halves that compose:

```
xk riff              xk serve
  ▼                    ▼
spawns agent        runs the
workspaces ─────►   browser dashboard
(tmux + worktree)   (watches tmux)
```

You can run either alone. Run `xk riff` in any tmux session without ever starting `xk serve` — you get the spawning behavior, no dashboard. Run `xk serve` and never call `xk riff` — you get a tmux browser dashboard for sessions you spawn manually. The two are designed to compose, not depend on each other.

## `xk riff` — the spawner

One invocation gives you a git worktree, a tmux window inside it, and one or more panes ready to go. The default pane runs your coding agent, but a pane can run anything — `xk riff` is a workspace launcher, not an agent launcher.

- **Pane array**: `--skill` and `--cmd` are repeatable; each occurrence adds one pane, in argv order.
- **Layouts**: `--layout` picks `auto` (default), `tiled`, `even-*`, or `main-*`.
- **Riff presets**: built-ins `discuss`, `incognito`, `blank` ship in the binary; add or override skills under `riff_presets` in `~/.config/hexokit/config.yaml`; invoke as `xk riff <name>`.
- **Parallel**: `-N <N>` spawns N workspaces; failures roll back cleanly before exiting.
- **wt passthrough**: flags after `--` go to `wt create` verbatim (e.g. `--base`, `--name`).

```bash
xk riff --skill /fab-fff --cmd "just dev"       # 2 panes (agent + dev server)
xk riff discuss -N 3                            # 3 parallel 'discuss' riff preset workspaces
```

**Prerequisites:** must be inside a tmux session and a git repository (or pass `--repo <path>`), with [`wt`](https://github.com/sahil87/wt) and the launcher (default `claude --dangerously-skip-permissions`) on `PATH`. The launcher is resolved through [`gig`](https://github.com/sahil87/gig) (`gig who session --json`), which owns the agent CLI definitions, roles and presets — point it at any agent CLI it defines.

See the [riff guide](docs/site/workflows.md) for the full reference.

## `xk serve` — the HTTP server

Start the HTTP server in the foreground. Configurable via `RK_HOST` (default `127.0.0.1`) and `RK_PORT` (default `6123`). The port also has a durable home: set `port: 4000` in `~/.config/hexokit/config.yaml` and run `xk daemon restart` — `RK_PORT` still wins when set (precedence: default 6123 < config.yaml < `RK_PORT`).

`RK_HOST` and `RK_PORT` control the daemon's bind address. The global `--host` flag selects a machine for a command to run on over MCP.

```bash
xk serve                                # foreground on 127.0.0.1:6123
RK_HOST=0.0.0.0 RK_PORT=8080 xk serve   # bind all interfaces, port 8080
```

To run it in the background, use the `xk daemon` subcommands (`start`, `restart`, `stop`, `status`). The daemon runs in its own dedicated tmux server (`rk-daemon`), completely separate from your sessions; restarts are idempotent kill-and-restart with no polling loop or signal files. Restart the daemon and everything you're running keeps running — the console reconnects automatically. To have the OS start it once at boot, run `xk daemon autostart on` — see [Start at boot](docs/site/install.md#start-at-boot).

The daemon also manages a **code-server** beside it, powering the dashboard's `code` lens — a full editor at the window's git root, served same-origin behind `/code/`. It installs itself on first daemon start (or `xk code-server install`); a code-server you installed yourself is respected and never touched. Details in the [install & access guide](docs/site/install.md#code-server-the-code-lens).

## Status dots — read every window at a glance

Each window in the sidebar, dashboard, and pane panel carries a single **status dot** that tells the window's **local story** — which journey runs in the pane, whether anyone is working right now, and whether the pipeline failed here — using two orthogonal channels plus three additive overlays, and a right-edge **PR glyph** for the remote story:

- **Hue = journey**: ![](https://img.shields.io/badge/building-60a5fa?label=) fab **building** (intake/apply/review) → ![](https://img.shields.io/badge/PR--ready-9ece6a?label=) fab **PR-ready / done** (ship/review-pr/done) · ![](https://img.shields.io/badge/agent-facc15?label=) an ad-hoc agent. A plain window is gray — color is reserved for a journey.
- **Shape = liveness**, the same meaning in every hue: **solid** = work happening now (agent mid-turn; floor: output flowing) · **ring** = at rest (no live worker, idle or waiting agent, parked done, quiet shell).
- **Overlays = additive flags**: a small **red center** flags a failed review/review-pr — inside the ring at rest, or as a **bullseye** (dark gap ring) over a solid while a rework agent is live; a **yellow halo** means an agent is waiting on you; a neutral **underbar** beneath the dot (sidebar row only) means the window is on the fab operator's watchlist.
- **PR glyph** (right edge): the branch's PR on GitHub — green open · yellow checks running · red failing · purple merged · gray draft. The dot never renders PR state.

![StatusDot compositional reference](https://raw.githubusercontent.com/sahil87/hexokit/main/docs/img/status-dot-reference.svg)

See the [status dot reference](docs/site/status-dot.md) for the full legend, the per-state rendering, and the design rationale.

## Agent state

Windows running an AI agent can report a live lifecycle state in the sidebar and pane panel: **active** (turn in progress), **waiting** (blocked on you — a permission prompt or question), or **idle** (turn done, with elapsed duration). `waiting` is the state worth a glance at your phone: the agent isn't working, it's waiting for *you*.

This is opt-in and needs a one-time setup per machine — the toolkit-wide wiring covers it (and runs automatically at the end of a toolkit install):

```bash
shll setup agent            # places the shll toolkit skill + installs HexoKit's dashboard hooks
```

It delegates the hook install to `xk agent setup`, which asks `gig events install --by hexokit` to place the hook line and shows a summary before writing; `xk agent setup --uninstall` removes exactly the HexoKit-owned entries.

The setup installs agent-harness hooks into your user-global agent configs, for every agent CLI gig knows and finds installed (Claude Code, Codex, Gemini CLI, GitHub Copilot CLI, Kimi Code, OpenCode, Antigravity CLI, and any the toolkit adds later) — that stamp a `@rk_pane_agent_state` tmux pane option on lifecycle events. Each hook is a thin wrapper delegating to `xk agent hook`, so hook fixes ship in the binary and track `xk update` — no settings changes, no session restarts. Hooks work for any session, in any repo, under any workflow; re-running the setup is idempotent and never touches your other hooks. Until it's run (and agent sessions are restarted), agent state shows `—`. Codex additionally needs its native trust review: open `codex` and trust the HexoKit entries via `/hooks`.

Which native event each CLI reports — verified versions, event mappings, honest gaps — is gig's [Supported agent CLIs](https://hexokit.com/gig/clis/#lifecycle-events) table; what the hooks write is in the [agent hook integrations guide](docs/site/agent-hooks.md); the cross-repo convention is documented in [`docs/specs/agent-state.md`](https://github.com/sahil87/hexokit/blob/main/docs/specs/agent-state.md); upgrading from an older hook generation is covered in the [install & access guide](docs/site/install.md#upgrade).

## The operator — one agent to run the server

`xk operator` opens the **operator** — a per-tmux-server singleton window running the operator-tier agent (resolved through fab-kit when it is installed, else the default launcher), role-marked so the dashboard pins it, with the `/operator` skill typed in (the chat skill served by `xk skill operator`; `xk agent setup` places the `/operator` pointer). Where `xk riff` spawns workers, the operator is the coordinator you talk to: it watches the fleet, dispatches and unblocks changes, and escalates to your phone when something needs you. Re-running switches to the existing tab. Hand it a templated work item from the shell with `xk operator request <template>` (`--list` prints the registry; a busy operator queues the request and it drains when idle).

## Boards — watch many panes at once

A **board** shows live panes from multiple tmux workspaces. The dashboard fills **Conductors** and **Operators** by window role. On desktop, the quake drawer opens the Operators board with the current operator focused. To make a board of your own, pin windows using the sidebar pin icon or the `Cmd+K` palette. The names `conductors` and `operators` are reserved in any case. Pin state lives in tmux, so the same URL shows the same panes on your phone. See the [boards guide](docs/site/boards.md).

## GUI — the host's desktop in a tile

The GUI surface runs the host's desktop as a fourth tile beside `tty`/`code`/`web`, off by default and shared by every viewer and every agent. `xk gui on` starts a private X display with a window manager and reveals the 4th tile button (⌘4). IceWM is the default desktop; pick another (LXQt, XFCE, Plasma, LXDE, MATE, Cinnamon) from Settings → `gui.wm` or with `xk gui wm <name>` — `xk gui wm --list` shows what's installed and what each missing one takes to install. See the [GUI guide](docs/site/gui.md) for desktops, resolution, phone controls, and troubleshooting.

## Drive it from your phone (HTTPS over Tailscale)

Some browser features (clipboard, secure context) require HTTPS. Accessing HexoKit from another machine on your tailnet also requires HTTPS:

1. Enable HTTPS at [DNS > HTTPS Certificates](https://login.tailscale.com/admin/dns).
2. Run `sudo tailscale set --operator=$USER` (one-time — lets `tailscale serve` run without sudo).
3. Run `tailscale serve --bg http://localhost:6123`.
4. Open `https://<machine>.<tailnet>.ts.net` on your phone or another laptop.

For a stable custom hostname or public access via Funnel, see the [Tailscale guide](docs/site/install.md#tailscale-https).

## Desktop app

A native desktop shell — an Electron window that wraps your dashboard and frees the browser-reserved `⌘` keyboard tier. Install and update it with the CLI (macOS and Linux):

```sh
xk desktop install    # fetch the latest release and install it
xk desktop update     # same, but a no-op when already current
xk desktop status     # installed vs latest version (read-only)
```

The CLI path matters: on macOS it produces a quarantine-free, digest-verified install that opens cleanly — a browser-downloaded DMG gets blocked by Gatekeeper on every install and update. On Linux it downloads the AppImage, verifies the release digest, extracts it into `~/.local/state/hexokit/desktop`, and writes a launcher entry plus a `hexokit-desktop` symlink in `~/.local/bin` (`xk desktop uninstall` removes it). Updates ship through `xk desktop update` or the app's **Restart to Update** menu item — the app never updates itself.

The app's welcome page connects three ways: **This Mac / This Machine** (one-click daemon start), **over SSH** (bootstraps HexoKit on the remote box via `xk remote`), or **a URL**. It never starts, stops, or updates anything on its own, and your tmux sessions survive every daemon action. Details and the manual fallback are in the [install & access guide](docs/site/install.md#desktop-app).

## Push notifications

Any process on the box can push a real OS-level notification to your phone or desktop — even when the dashboard tab is **closed** — via Web Push:

```sh
xk notify "deploy finished" --title "CI"
```

It's **fail-silent**: if the server is unreachable it exits 0 and prints nothing, so it never stalls a calling script or agent loop. Opt in from the browser via the **bell icon** in the top bar or `Cmd+K` → **Notifications: Enable push** (requires HTTPS or `localhost`). See the [notifications guide](docs/site/notifications.md) for setup and troubleshooting.

## Shell completion

`shll setup shell` wires tab-completion for every installed shll tool — including `hexokit` and the `xk` and `rk` aliases — into your rc file (zsh, bash), and runs automatically at the end of a toolkit install. Re-running is a no-op when the block is already present.

Prefer wiring just this tool by hand? `xk shell-init <shell>` emits the eval-safe block on its own:

```sh
eval "$(xk shell-init zsh)"   # in ~/.zshrc — also: bash, fish, powershell
```

For zsh and bash the block also keeps the tmux guard shim (`~/.local/share/rk/shims`, installed by `xk agent setup`) first on `PATH`. See [the tmux guard and your dotfiles](docs/site/customizing-tmux.md#the-tmux-guard-and-your-dotfiles).

## Command reference

| Command | What it does |
|---------|--------------|
| `xk riff` | Create a worktree + tmux window + agent/command pane(s). |
| `xk tutorial` | Open the guided tour — an agent-run `tutorial` tab in this session. |
| `xk operator` | Open the operator — the server-wide orchestrator agent tab (singleton); `request <template>` hands it a templated work item; `autopilot queue|step|stop|status|rm|resume|pause` runs spawn-and-chain queues deterministically. |
| `xk conductor` | Start or locate this machine's Conductor agent in the `_rk-conductor` session on the daemon's tmux server. The Conductor follows `xk skill conductor`. |
| `xk serve` | Start the HTTP server (foreground). |
| `xk daemon` | Manage the background daemon (`start`, `restart`, `stop`, `status`, `autostart on\|off\|status`). |
| `xk status` | Show a tmux session summary. |
| `xk url` | Print the HexoKit server URL (config-derived; a heuristic for agents, not a liveness probe). `--mcp` prints the `/mcp` MCP endpoint. |
| `xk whoami` | Print this host's canonical HTTPS URL (`tsnet` or `tailscale-serve`), MCP endpoint, display name, and transport (`-q` prints only the bare URL; `--json` emits the standard envelope). |
| `xk tailscale` | Manage HexoKit's embedded Tailscale (`tsnet`) HTTPS endpoint on the running daemon (`on`, `off`, `logout`, `status`, `rename`). |
| `xk ports` | Print the port policy — reserved blocks, daemon default, effective port, and collision warnings (not a listing of listening ports). |
| `xk skill` | Print the agent skill bundle — a static usage briefing for agents operating HexoKit. |
| `xk context` | Save, load, or list private handoff notes for agents on the same host (`save`, `load`, `list`). |
| `xk mcp` | Serve allowlisted HexoKit verbs over stdio (Claude Desktop connector command `ssh <box> xk mcp`). Use `xk mcp tools` to list a daemon’s tools and `xk mcp call` to run one over HTTP. |
| `xk notify` | Send a Web Push notification to your subscribed devices. Fail-silent. |
| `xk telemetry` | Show whether HexoKit sends anonymous usage pings and change its own switch (`status`, `enable`, `disable`). [Telemetry and privacy](docs/site/telemetry.md). |
| `xk present` | Show a file, directory, `:port`, or URL to the user as a web tile on the current window. |
| `xk cron` | Scheduled agent prompts (`add`, `edit`, `list`, `rm`, `mute`, `pin`, `tick`). |
| `xk gui` | The host's desktop as a tile — `on`/`off`/`status`, `wm` (pick a desktop; `--list` shows installed and installable ones), `resize`, and the agent verbs (`exec`, `shot`, `key`). |
| `xk doctor` | Check runtime dependencies. Run this first when something breaks. |
| `xk agent` | Agent instrumentation — `setup` installs the state hooks + tmux guard shim, usually via `shll setup agent` (see [Agent state](#agent-state)). |
| `xk code` | Run VS Code palette commands in the open `code` lens editor from the shell. |
| `xk code-server` | Manage the HexoKit-owned code-server install (`install`, `update`). |
| `xk mux` | Tmux substrate operations — server create/adopt/reap, messaging, pane capture, config scaffold, tmux guard. |
| `xk tab` | Drive a tab's UI state — layout, web tabs, code root, sidebar signals (`color`/`mark`/`note`/`flair`/`owner`) — from the shell. |
| `xk board` | List and manage pinned boards across workspaces (`show`/`pin`/`unpin`/`reorder`). Pin and reorder reserve `conductors` and `operators`. Needs the daemon running. |
| `xk role` | Mark or unmark the current window as the server's operator. |
| `xk update` | Upgrade via Homebrew and restart the daemon. |
| `xk desktop` | Install/update the desktop app on macOS and Linux (`install`, `update`, `status`, `uninstall`). |
| `xk remote` | Use SSH-only machines as HexoKit hosts (`add`, `connect`, `list`, `status`, `disconnect`, `remove`). |
| `xk completion` | Generate shell completion scripts (or use `xk shell-init` for eval-safe output). |

Use the global `--host <name|url>` flag to run an allowlisted command through another machine's MCP endpoint. For example, `xk mux panes -L work --json --host build-1` lists panes on the remote machine's `work` server.

The `xk operator` chat and `xk conductor` both use gig's `orchestrator` role. Older gig releases that lack it use `session`.

Run `xk <command> --help` for full flag details, or see the [full command reference](https://hexokit.com/docs/commands/) for every command and flag.

## Troubleshooting

- **`xk riff` fails with "not in a tmux session"** — riff requires `$TMUX` to be set. Start tmux first (`tmux new -s work`), then run `xk riff` inside it.
- **`xk riff` fails with "wt not found"** — you installed the minimal HexoKit-only set, which leaves out `wt`. Add it with `shll install wt`, or re-run `curl -fsSL https://hexokit.com/install | sh` for the full toolkit (see [https://shll.ai](https://shll.ai)).
- **`xk riff` fails with "not inside a git repository"** — riff creates a worktree, so it needs a repo. `cd` into one, or pass `--repo <path>` naming the repo's top-level directory.
- **Agent state shows `—` for every window** — run `shll setup agent` once on the machine, then start a fresh agent session (hooks apply to new sessions, not already-running ones). A pane sitting at a plain shell also reads `—` by design.
- **Daemon misbehaving and a plain restart doesn't help** — `xk daemon restart --full` kills the entire rk-daemon tmux server (including the `rk-jobs`, `rk-code-server`, and `rk-remotes` sibling sessions) so the start births a genuinely fresh server, then reconnects any remote tunnels that were up. It refuses to run from a pane inside the rk-daemon server itself, where the kill would take down the invoking pane mid-restart.
- **Activity Monitor's Energy tab blames HexoKit for agent CPU (macOS)** — a daemon started as a child of an app puts its tmux server and every agent in that app's resource coalition. `xk daemon start --via-launchd` (and `xk daemon restart --via-launchd`) starts it through a one-off launchd job instead, so the agents get a coalition of their own. The desktop app passes it for you when your HexoKit CLI supports it; it can't be combined with `start --force`.
- **Anything else broken** — run `xk doctor`. It checks tmux, `wt`, the launcher binary, port availability, and prints per-dependency status.
