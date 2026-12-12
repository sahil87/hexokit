# `xk riff` — spawn agent workspaces

`xk riff` creates a git worktree, opens a new tmux window inside it, and launches one or more Claude Code panes — all in a single command. It's the primary way to start agent work in HexoKit.

A "riff" is one disposable workspace: one branch, one worktree, one tmux window, one or more agent panes. Tear it down by closing the window and deleting the worktree (`wt delete`).

## Prerequisites

- You must be running inside a tmux session (`$TMUX` set).
- You must be inside a git repository, or pass `--repo <path>` naming the repo's top-level directory.
- [`wt`](https://github.com/sahil87/wt) must be on your `PATH`.
- The launcher (`claude --dangerously-skip-permissions` by default) must be available.

The launcher is resolved through [`gig`](https://github.com/sahil87/gig), which owns the agent CLI definitions, roles and presets: riff asks `gig who session --json` for the agent CLI, model and effort the session role gets, so it can point at any agent CLI gig defines. On a resolution failure riff falls back to the default launcher; a machine without gig stops riff with an install hint, because delivery and agent detection also read gig's facts.

## Quick start

```bash
xk riff                                   # 1 pane, default skill (/fab-discuss)
xk riff --skill /review                   # 1 pane, specific slash-command
xk riff --skill /fab-fff --cmd "just dev" # 2 panes (agent + dev server)
```

Open the resulting window in the browser to drive it from the HexoKit UI, or stay in tmux — both work, since the agent is just a tmux pane.

## Pane array model

`--skill` and `--cmd` are repeatable. Argv order (left to right) becomes pane order (pane 0, pane 1, …). The flags can be interleaved:

```bash
xk riff --skill /a --cmd htop --skill /b --cmd "tail -f log"
# pane 0: claude /a   pane 1: htop   pane 2: claude /b   pane 3: tail
```

- **Bare `--skill`** (no value) launches a blank Claude session.
- **Bare `--cmd`** drops into `$SHELL` (fallback `/bin/sh`).

## Layouts

`--layout` controls pane arrangement. Default is `auto` (1 pane = none, 2 = even-horizontal, 3+ = tiled).

| Name | Shortform | Shape |
|------|-----------|-------|
| `auto` | `a` | pane-count-based default |
| `tiled` | `t` | grid |
| `even-horizontal` | `h` | side-by-side |
| `even-vertical` | `v` | stacked |
| `main-horizontal` | `deck-h` | main on top, deck below |
| `main-vertical` | `deck-v` | main on left, deck on right |

```bash
xk riff --skill /a --cmd x --cmd y --layout main-vertical
```

## Riff presets

Three built-in riff presets ship with the binary: `discuss` (→ `/fab-discuss`), `incognito` (→ `/fab-incognito`), and `blank` (a bare agent, nothing typed into it). Add your own — or override a built-in's skill — under `riff_presets` in `~/.config/hexokit/config.yaml`:

```yaml
riff_presets:
  review: "/code-review high"   # an addition: xk riff review
  blank: "/fab-discuss"         # an override of the built-in
```

Each riff preset is exactly one skill pane (`""` = a bare agent).

Invoke by name (positional or via `--riff-preset`):

```bash
xk riff incognito              # positional riff preset name
xk riff --riff-preset blank    # explicit form
xk riff --list-riff-presets    # list the merged riff presets (built-ins + user)
```

CLI `--skill` / `--cmd` flags **replace** the riff preset's pane entirely.

The older spellings `--preset` and `--list-presets` still work for one more release: they behave identically and print a deprecation notice on stderr. Passing `--preset` and `--riff-preset` with different values is a usage error. Riff presets are unrelated to the agent presets that gig offers for assigning CLIs to roles — those are created and edited in Settings → Agents, which reads and writes `gig preset` (the list, the machine default, whole-preset edits, duplicate, rename and delete); renaming or deleting a preset repoints or clears every tab, group and workspace using it. Without gig installed the tab says so and the preset choosers hide.

## Agent presets

`--agent-preset <name>` picks the gig preset the new window's agent resolves under — a name from `gig preset ls`, or `none` for gig's built-in default. The pick is recorded on the new tab (`@rk_win_agent_preset`), and gig's context hook (registered by `xk agent setup`) answers with it for any `gig` lookup made in that tab, whether from the agent, a fab worker or a command you type.

Without the flag, a group's preset (`@rk_ses_agent_preset`) applies, then the workspace's (`@rk_srv_agent_preset`), then gig's own configuration; the web UI sets both from the command palette (`Group: Set Agent Preset…`, `Workspace: Set Agent Preset…`) and from each card's `Agent preset…` row. A tab can also carry its own preset after it is created — the tab card's `Agent preset…` row or `Tab: Set Agent Preset…` — which takes precedence over its group's; a tab's `inherit` entry reads group, then workspace, then the machine default. The same inheritance applies to the spawn dialog, the autopilot and the operator. Resumed and forked conversations ignore group and workspace presets. A group or workspace still holding a preset name gig does not define (fab's old `codex-review` and `codex-workers`) falls through to gig's own configuration; an unknown `--agent-preset` name (checked against `gig preset ls`) exits `2` before anything is created, and without gig the check is skipped.

The operator chat resolves gig's `orchestrator` role using the preset inherited by its hidden tmux session. If gig does not recognize the role, the chat resolves `session`.

## Parallel spawning with `--count`

`-N <N>` (or `--count <N>`) creates N worktree/window pairs in parallel, each with the same pane shape:

```bash
xk riff discuss --count 3   # 3 parallel discuss workspaces
xk riff -N 5 --skill /fab-fff
```

Worktree names come from `wt`'s adjective-noun generator (e.g. `swift-fox`, `zippy-yak`). On any failure, successful worktrees and windows are rolled back before exit.

## Passing flags to `wt`

Anything after `--` is forwarded verbatim to `wt create`. Useful for:

```bash
xk riff -- --name pacing-canyon            # name the worktree
xk riff -- --base main                     # branch off main
xk riff -- --reuse                         # reuse an existing branch
```

Run `wt create --help` for the full passthrough flag list.

## Exit codes

| Code | Meaning |
|------|---------|
| 0 | success |
| 1 | precondition failure (`$TMUX` unset, `wt` not found) |
| 2 | validation/usage error (unknown layout, invalid `--count`, unknown/conflicting preset, bad flag) |
| 3 | subprocess failure (`wt` or `tmux` non-zero, parse failure, timeout) |

## Common patterns

```bash
# Solo planning session
xk riff --skill /fab-discuss

# Implement + watch dev server + watch tests
xk riff --skill /fab-fff --cmd "just dev" --cmd "just test-watch" --layout main-vertical

# Three parallel attempts at the same change
xk riff discuss --count 3

# Investigate a bug with a shell pane handy
xk riff --skill /fab-discuss --cmd

# Branch off a specific base
xk riff --skill /fab-fff -- --base release/v2
```
