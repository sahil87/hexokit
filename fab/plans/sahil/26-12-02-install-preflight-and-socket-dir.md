# Install preflight, shim wiring and the tmux socket folder — what's left of the machine-setup list

> Plan doc, written 2026-12-02 from a `/fab-discuss` session in hexokit. Source: lifetracker's
> `hexokit_todo.md` (14 entries), re-checked against hexokit `main` (920a7cc6, latest tag v3.24.6), shll
> `main` (7e98c25, latest tag v0.2.1) and hexokit-site's `deploy.yml`. This plan carries on from
> `fab/plans/sahil/26-12-02-install-and-autostart-fixes.md` (the "earlier plan") and **replaces its three
> unfinished rows: X2, X3 and Z1**. Step IDs X2 and X3 are kept so the two plans line up.

**Your involvement.** Confirming the merge mode with the operator, answering the one open question below,
approving two releases (shll, hexokit) and a hexokit-site redeploy, and doing Z1 with the operator.

**Problem.** Of the 13 real items on the todo list (entry 12 is a note about item 6), nine are fixed and
released. Four are not:

| Todo item | State | Step here |
|---|---|---|
| 2. Homebrew's Linux prerequisites aren't installed or named | Not started | X2 |
| 3. Install fails without passwordless sudo, with no guidance | Not started | X2 |
| 8. `rk doctor` tmux-guard check depends on rc-file order | Half done: `rk shell-init` re-asserts the shim (v3.24.6), but nothing evals it | X3 |
| 14. `TMUX_TMPDIR` set → the daemon watches the wrong folder | Not started; not in the earlier plan | H7 |

The todo file itself still lists all 14 entries, because the earlier plan's clean-up step never ran (T1).

---

## Decisions already taken (do not reopen at intake)

| Decision | Choice | Source |
|---|---|---|
| Missing Homebrew prerequisites on Debian/Ubuntu | Print one `sudo apt-get install -y …` line for whatever is missing. Run it automatically only when `sudo -n true` succeeds | Earlier plan, X2 |
| Homebrew step without sudo | Stop before the Homebrew step with a message naming both ways out: passwordless sudo, or pre-creating `/home/linuxbrew/.linuxbrew` owned by the user | Todo item 3 |
| tmux on Linux | The installer never suggests `apt-get install tmux`. The hexokit formula depends on tmux and installs a current one | Earlier plan, X2 |
| How the shim re-assert reaches shells | Through shll: the roster gives hexokit a `ShellInit` entry, so `shll shell-init` evals `rk shell-init`. The `rk agent setup` block stays as it is | Earlier plan, H6 / X3 |
| tmux socket folder | One resolver, `<TMUX_TMPDIR or /tmp>/tmux-<uid>`, used by every reader in the daemon | Todo item 14 |
| macOS boot autostart | Closed. macOS stays `login only (not boot)`; no LaunchDaemon | H5 spike, `docs/wiki/macos-boot-autostart-spike.md` |
| `rk tailscale serve` helper | Parked (Constitution IV) | Earlier plan |

**Open — answer before X2 is queued.** With `NONINTERACTIVE=1`, Homebrew's installer only ever tries
`sudo -n`, so a password prompt never appears even on a terminal. Should the shll installer, when a
terminal is present, run `sudo -v` once to prompt for the password before the Homebrew step? It matches
what `rk daemon autostart on` does for lingering. Default if unanswered: **no** — print the message and
stop, as the todo item asks.

---

## Current state (verified 2026-12-02)

**shll** (`scripts/install.sh` on `main`)

- `preflight()` probes git, curl and tmux only. On Linux a missing tmux prints
  `tmux — fix: sudo apt-get install -y tmux   (Debian/Ubuntu; or brew install tmux once Homebrew is in place)`.
- `main()` goes straight from preflight to
  `NONINTERACTIVE=1 /bin/bash -c "$(curl … Homebrew/install/HEAD/install.sh)"`. There is no `sudo` check.
  On a fresh Ubuntu VM with password sudo this exits 1 at once with Homebrew's
  `Insufficient permissions to install Homebrew to "/home/linuxbrew/.linuxbrew".` and nothing else (earlier
  plan, row U3). It does not stall.
- `persist_brew_shellenv` (shll #102, in v0.2.1) writes the `brew shellenv` line and creates an empty
  `~/.zshrc` for zsh users who have none, so `shll setup shell` can wire its block on a fresh Mac. This
  closes the earlier plan's finding M4.
- `src/cmd/shll/tools.go`: the `hexokit` roster row has no `ShellInit`. `wt`, `tu` and `hop` have one, of
  the form `{"<tool>", "shell-init", shellPlaceholder}`. `runShellInit` (`src/cmd/shll/shell_init.go`)
  composes every installed tool's output; `doctor.go` runs a wiring check for tools that have a
  `ShellInit`.
- Tests: `scripts/test-install-rc.sh`, `src/cmd/shll/*_test.go` (`TestRosterOrder` among them), and the
  `.github/workflows/installer.yml` workflow.

**hexokit**

- `rk shell-init zsh|bash` prints completions plus `shimPathReassert` (`cmd/rk/shell_init.go`), which
  moves `~/.local/share/rk/shims` to the front of PATH when the folder exists. Released in v3.24.6.
- `internal/tmuxctl/supervisor.go:347` `resolveWatchDir()` returns `$TMUX_TMPDIR` itself when set, else
  `/tmp/tmux-<euid>`. tmux's socket folder is `$TMUX_TMPDIR/tmux-<uid>/`.
- `internal/tmux/tmux.go:3698` `socketDirPath()` returns `/tmp/tmux-<uid>` and never reads
  `TMUX_TMPDIR`. Its callers are `scanSocketDir` (so `ScanSocketDir` and `ListServers`) and
  `reaper.go:173`.
- The supervisor's start-up scan and its fsnotify loop filter by name only (`isTmuxSocketCandidate`);
  neither checks that an entry is a unix socket. `filterSocketEntries` in `internal/tmux` does.
- `scripts/test-e2e.sh:206,209` hard-code `/tmp/tmux-$(id -u)` when cleaning up rig sockets.

**Item 14 on a live machine.** ws-01 (Debian 12, hexokit v3.24.5) has `TMUX_TMPDIR=/tmp` in its login
shell. `/tmp` holds about 3,300 entries and `/tmp/tmux-<uid>/` holds the real sockets. In a pane there,
`tmux display -p '#{@rk_pane_pathtail}|#{@rk_pane_git_branch}|#{@rk_pane_git_worktree}'` prints `||`.
ws-02 and ws-03 are set up the same way; the Mac mini has no `TMUX_TMPDIR` and is fine.

**hexokit-site.** `deploy.yml` copies `https://raw.githubusercontent.com/sahil87/shll/main/scripts/install.sh`
to `public/install` at deploy time and serves it unmodified. A change to shll's `install.sh` reaches
`https://hexokit.com/install` only after the site is redeployed.

---

## Machines

- **Parallels VMs on the Mac mini:** `Ubuntu 26.04 ARM64 Fresh` and `macOS`, one snapshot each, driven
  with `prlctl` or ssh. VM steps (X2, X3, Z1) must run from an operator on the Mac mini.
- **Ubuntu VM from its snapshot:** no sshd, the `parallels` password is marked expired, sudo needs a
  password, and git and tmux are missing. The earlier plan's "Harness setup in the Ubuntu VM" paragraph
  has the fix-ups (install `openssh-server` as root via `prlctl exec`, reset password aging with `chage`,
  use a throwaway key).
- **macOS VM from its snapshot:** no Command Line Tools, and the in-VM download took over 80 minutes. The
  tools were installed by hand in the running VM, outside the snapshot. Check `xcode-select -p` first; if
  the tools are gone, ask the user instead of waiting on the download.
- **Fleet:** ws-01, ws-02, ws-03, agent1. All four have autostart on with lingering.

---

## Rules for the operator executing this plan

1. Repos: hexokit `~/code/sahil87/hexokit`, shll `~/code/sahil87/shll`, lifetracker
   `~/code/bootstrap/lifetracker`. Every task points at this plan in the hexokit checkout:
   `fab/plans/sahil/26-12-02-install-preflight-and-socket-dir.md`. The plan must be on hexokit `main`,
   with the checkout pulled, before anything is queued.
2. H7, X2 and X3 are fab changes (`/fab-new`) in their repos. T1 and Z1 are plain agents in lifetracker;
   follow lifetracker's `AGENTS.md` for how changes land there.
3. **One agent per VM at a time.** X2 uses the Ubuntu VM, X3 the macOS VM. A VM step starts from the
   snapshot (macOS exception above), never deletes or retakes the snapshot, and shuts the VM down when
   done.
4. **Never** change anything on the host or a fleet machine outside Z1: no daemon restart, no autostart or
   linger command, no rc-file edit, no reboot. Reading state there is fine.
5. Verification of hexokit behavior uses the throwaway rig through `just` recipes, never a live
   `rk serve` (Constitution § PR Evidence).
6. R1 and Z1 are user gates. Do not queue them until the user confirms.
7. Each step updates the memory and spec files it touches, in the same change. Docs that describe toolkit
   behavior are checked against `shll standards`.
8. Merge mode isn't set by this plan. Resolve it the usual way and confirm it with the user.

---

## Steps and dependencies

| ID | Repo | Step | Depends on | Size | Gate |
|---|---|---|---|---|---|
| **T1** | lifetracker | Trim `hexokit_todo.md` to the four open items | — | S | — |
| **H7** | hexokit | One tmux socket-folder resolver that honors `TMUX_TMPDIR` | — | M | — |
| **X2** | shll | Linux install preflight: prerequisites, sudo check, no apt tmux | open question answered | M | — |
| **X3** | shll | Roster gives hexokit a `ShellInit` entry | — (H6 is in v3.24.6) | S | — |
| **R1** | shll, hexokit, hexokit-site | Release shll and hexokit; redeploy the site | H7, X2, X3 merged | S | **user gate** |
| **Z1** | lifetracker | Post-release check, fleet update, empty the todo list | R1 | S | **user gate** |

```
T1, H7, X2, X3 start at once   (X2: Ubuntu VM · X3: macOS VM)
H7 + X2 + X3 merged ── R1 (user gate) ── Z1 (user gate)
```

---

## Briefs

### T1 — Trim the todo list (lifetracker, plain)

- In `hexokit_todo.md`, delete entries 1, 4, 5, 6, 7, 9, 10, 11, 12 and 13. They are fixed in shll v0.2.1
  and hexokit v3.24.6, or closed by decision (13's macOS half, the helper in 9 and 10).
- Keep 2, 3, 8 and 14 **with their numbers unchanged**, since both plans refer to them by number. Drop
  the now-empty section headings.
- Rewrite item 8 to say what is left: `rk shell-init` re-asserts the shim since v3.24.6; shll does not
  eval it yet.
- Add one line under the title pointing at this plan.

### H7 — One socket-folder resolver that honors `TMUX_TMPDIR` (hexokit)

- Make `internal/tmux` the single owner: `filepath.Join(<TMUX_TMPDIR or "/tmp">, "tmux-<uid>")`, using
  `os.Getuid()` as tmux does. `socketDirPath()` becomes that resolver (exported under whatever name fits),
  and `tmuxctl`'s `resolveWatchDir()` calls it. The supervisor's `watchDirOverride` test seam stays.
- The supervisor treats only unix-socket files as servers, in both the start-up scan and the fsnotify
  loop, reusing the mode check `filterSocketEntries` already has. A regular file in the watched folder
  must never reach `openSocket`.
- `scripts/test-e2e.sh`: build the clean-up path from `${TMUX_TMPDIR:-/tmp}/tmux-$(id -u)`.
- Fix the comments that state the old rule (`tmuxctl/doc.go`, `supervisor.go`, `tmux.go`, `reaper.go`,
  `cmd/rk/reaper.go`) and the memory files that describe the socket folder (start with
  `docs/memory/run-kit/tmux-sessions.md` and `daemon-lifecycle.md`).
- Tests: the resolver with `TMUX_TMPDIR` unset, `/tmp`, and another folder; the supervisor ignoring a
  regular file and a `.lock` file beside a real socket.
- **Show it working:** on the rig with `TMUX_TMPDIR=/tmp` in the daemon's environment, a new pane's
  `@rk_pane_pathtail`, `@rk_pane_git_branch` and `@rk_pane_git_worktree` are set, and the daemon log has
  no `PTY unavailable, control-mode disabled` lines for non-socket files. Also run once with
  `TMUX_TMPDIR` pointing at a fresh temp folder and confirm the server list is not empty. Pane borders
  are visible in the web terminal, so the PR needs before/after evidence per the constitution; base and
  PR must both run with `TMUX_TMPDIR=/tmp`.

### X2 — Linux install preflight (shll)

All in `scripts/install.sh`, Linux only, and only when Homebrew is not installed yet.

- **Prerequisites.** On a machine with `apt-get`, check `build-essential`, `procps`, `file`, `git` and
  `curl`, and print one `sudo apt-get install -y <the missing ones>` line. When `sudo -n true` succeeds,
  run it and carry on. On other distros keep today's per-tool lines.
- **sudo check.** Before the `NONINTERACTIVE=1` Homebrew step, pass if `sudo -n true` succeeds or
  `/home/linuxbrew/.linuxbrew` exists and is writable by the user. Otherwise exit non-zero with a message
  that names both ways out and the exact commands. Apply the answer to the open question above.
- **tmux.** On Linux, drop the `apt-get install tmux` suggestion. A missing tmux is not a problem when
  hexokit is being installed, because the formula brings one; say that, or say nothing.
- Update the fatality-matrix comment above `preflight()`, `scripts/test-install-rc.sh`, and the installer
  workflow. If the workflow can run a container, add a Debian 12 case: it is the one distro where the
  prerequisites are really missing and apt's tmux is too old (3.3a), and there is no Debian 12 VM.
- **Verify on the Ubuntu VM** from its snapshot, running the branch's script without a terminal
  (`ssh vm 'sh -s' < scripts/install.sh`): with password sudo it prints the early message and exits
  non-zero within seconds; with passwordless sudo it completes and `rk doctor` passes. Shut the VM down.

### X3 — Roster wires `rk shell-init` (shll)

- `src/cmd/shll/tools.go`: add `ShellInit: {"hexokit", "shell-init", shellPlaceholder}` to the hexokit
  row. Update the roster tests, the `doctor.go` wiring check and its comment that lists hexokit among the
  tools without shell integration, and any doc or standard that lists which tools have shell-init.
- An `rk` older than v3.24.6 prints completions only; that must stay harmless.
- Report the change in shell start-up time (`shll shell-init zsh` before and after) in the PR.
- **Verify on the macOS VM**, where a fresh install fails `rk doctor` today with
  `tmux-guard shim — … PATH resolves tmux to /opt/homebrew/bin/tmux` (earlier plan, row M6): install with
  the one-liner, put the branch's `shll` build ahead of brew's, open a new login shell, and confirm
  `command -v tmux` is the shim and `rk doctor` passes. Shut the VM down.

### R1 — Releases and redeploy (user gate)

- Cut a shll release containing X2 and X3 (`just release` in shll) and a hexokit release containing H7
  (`just release` in hexokit), each on the user's go-ahead.
- Redeploy hexokit-site so `https://hexokit.com/install` serves the new script. Confirm with
  `curl -fsSL https://hexokit.com/install | grep -c build-essential`.

### Z1 — Post-release check and fleet update (lifetracker, user gate)

- **Ubuntu VM from its snapshot:** the bare one-liner over non-interactive ssh prints the sudo message;
  with passwordless sudo it completes, and `rk`, `wt` and `fab` resolve in a new shell.
- **With the user, on ws-01, ws-02, ws-03 and agent1:** update the toolkit (`shll update`), then check
  - a new pane's border shows path and branch (item 14);
  - `rk doctor` passes its tmux-guard row (item 8). If it still fails, the dotfiles run `brew shellenv`
    after the shll block; move the shll block below it in the dotfiles.
- Delete items 2, 3, 8 and 14 from `hexokit_todo.md`. The list should end empty.

---

## Not in this plan

Found while checking; none is on the todo list. Say so if any should be added.

1. **bash users on Linux.** The installer writes `brew shellenv` to `~/.bashrc`, below Ubuntu's
   interactive-shell guard, so `bash -lc` has no brew on PATH (earlier plan, rows U7 and U12). Since
   v3.24.6 `rk daemon autostart on` refuses with a hint instead of installing a unit that can't start.
   The real fix is in `brew_rc_file` (write to `~/.profile` for bash), which sits next to X2.
2. **`tmux not found` hint.** `internal/tmux/install_hint.go` `InstallHint` suggests
   `sudo apt-get install tmux` on Debian, which installs 3.3a on Debian 12. `UpgradeHint` already
   prefers brew.
3. **Leaked test sockets on ws-01.** `/tmp/tmux-<uid>/` holds 138 `rk-test-gigctx-*` sockets, six from
   each of 23 test runs on 2026-12-02, beside 13 real ones.
4. **macOS auto-login reboot check** (earlier plan, row M9) was never run.
