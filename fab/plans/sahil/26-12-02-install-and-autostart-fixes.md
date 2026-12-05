# Install and autostart fixes — from the machine-setup todo list

> Plan doc, written 2026-12-02 from a `/fab-discuss` session in hexokit. Source: the 14 items in
> lifetracker's `hexokit_todo.md` (`/Users/sahil/code/bootstrap/lifetracker/hexokit_todo.md`), triaged
> against hexokit `main` (e570549b), shll `main` (701ac7a), hexokit-site `main` (19d523b) and the
> `sahil87/tap` formula. Triage page: https://claude.ai/artifact/SL3jtpU6exmFKadA2owuYF. Steps span four
> repos: hexokit, shll, hexokit-site and lifetracker.

**Your involvement.** Merging under the queue mode you confirm with the operator, approving the two
released dependencies (X3, Z1), and running Z1 yourself or approving it.

**Problem.** Setting up four Linux machines (ws-01, ws-02, ws-03, agent1) hit the same install and daemon
gaps every time:

1. The one-liner installs shll + HexoKit only. People miss the second `shll install`, so `wt` is missing
   and `rk riff` fails.
2. `rk daemon autostart on` reports on, but on a headless Linux box without lingering the daemon never
   starts after a reboot.
3. The Linux bootstrap doesn't name Homebrew's prerequisites, stalls when sudo needs a password, and still
   suggests apt's tmux, which is too old on Debian 12.
4. `rk doctor`'s tmux-guard check fails depending on rc-file order.
5. Smaller things: noisy WARN lines on the first daemon start, no hint to re-run `rk agent setup` after
   installing an agent CLI, and Tailscale docs that assume an untagged node and don't say a runner URL is
   a shell.

---

## Decisions already taken (do not reopen at intake)

| Decision | Choice | Why |
|---|---|---|
| What the bare one-liner installs | The full shll roster (hexokit, rk-desktop, fab-kit, wt, idea, tu, hop) plus shell and agent setup. `sh -s -- hexokit` stays as the way to install less | Users miss the second `shll install` step |
| What "autostart on" means | The daemon starts at **system boot**, on every platform. Starting at login never counts as on | On a headless VM, login-only means never |
| Linux privilege | `on` enables lingering itself: `loginctl enable-linger` unprivileged first (polkit), then `sudo loginctl enable-linger $USER` with a password prompt when there is a TTY, `sudo -n` when there isn't. No `--boot` flag | One command, no copy-paste hint |
| Linux failure | If lingering can't be enabled, nothing is left installed, the command exits non-zero and says why. `status` says on only when the unit is enabled **and** lingering is on. The `on (login only — enable lingering for boot)` summary is removed everywhere (CLI, doctor, `/api/daemon/autostart`, Host card) | "On" must be true |
| macOS until the spike lands | `on` keeps installing the LaunchAgent, but `status`, doctor, the API and the Host card report `login only (not boot)`, not on | Honest status without a half-built LaunchDaemon |
| Desktop recover page | The "Also start at login" checkbox becomes "Start at boot". It is shown only where boot autostart is possible, so it is hidden on macOS until H5's result ships. On Linux, a failure shows the existing warning dialog with the exact sudo command | The recover page has no TTY and can't prompt |
| Installing through an agent | Not a replacement for the script. Out of scope here; a repair runbook as a `shll skill` topic is a later idea | No TTY for sudo, needs an agent first, not reproducible |
| `rk tailscale serve` helper | Parked (Constitution IV). Item 9 and 11 are docs only | Minimal surface |

This reverses `docs/memory/run-kit/daemon-autostart.md` ("`on` never enables lingering"). H4 rewrites
that memory.

---

## Current state (verified 2026-12-02)

**hexokit**

- `internal/daemon/autostart/` (`autostart.go`, `systemd.go`): Linux reads lingering but never enables it;
  `SummaryLoginOnly = "on (login only — enable lingering for boot)"`. macOS writes
  `~/Library/LaunchAgents/ai.shll.hexokit.daemon.plist`.
- `app/desktop/src/main.ts` `recover:use-local` runs `rk daemon autostart on` with no TTY when the
  checkbox is ticked. `app/desktop/src/recover.ts:136` suggests `brew install sahil87/tap/hexokit`.
- `internal/daemon/daemon.go` `reapStaleDaemonSocket` logs a `WARN tmux teardown … audit=kill` line
  before `kill-session` for both `SessionName` and `LegacySessionName`, whether or not they exist.
- `cmd/rk/doctor.go` `agentHooksCheck` reports "not installed (optional …)" without looking at which agent
  CLIs are on PATH.
- `cmd/rk/agent_setup.go` writes the `# >>> rk tmux guard >>>` block (a plain PATH prepend of
  `~/.local/share/rk/shims`) into `.zshenv`, `~/.bashrc` and `.bash_profile`. A later `brew shellenv`
  prepends Homebrew's bin again, and the doctor's tmux-guard row then fails. `cmd/rk/shell_init.go`
  prints completions only, and shll's roster doesn't wire it.
- `docs/site/install.md` lines 10 and 103 document `sh -s -- hexokit`; README line 14 shows `| sh`. The
  Tailscale "Custom hostname" steps always re-tag the node `tag:server` with `tailscale up`.

**shll** (`scripts/install.sh`, `src/cmd/shll/tools.go`, `src/cmd/shll/install.go`)

- Preflight checks git, curl and tmux. A missing tmux on Linux suggests `apt-get install tmux`.
- There is no `sudo -n true` check before the `NONINTERACTIVE=1` Homebrew step.
- `persist_shellenv` (shll #107/#108) already writes `brew shellenv` into the rc file when the installer
  bootstrapped Homebrew. This fixes todo item 1, pending a VM check.
- The script header documents hexokit.com's product-first default.
- The roster entry for hexokit has no `ShellInit`.

**hexokit-site** (`sites/astro-starlight-terminal1/`)

- `deploy.yml` fetches shll's `install.sh`, then `scripts/compose-install.mjs` replaces the final
  `main "$@"` with `scripts/install-epilogue.sh`, which defaults no-args to `hexokit` and prints a toolkit
  hint. Memory: `docs/memory/build-deploy/install-endpoint.md`.

**Formula.** `sahil87/tap` `hexokit.rb` has `depends_on "tmux"`, so a brew install brings a current tmux.

---

## Machines

- **Parallels VMs on this Mac mini:** `Ubuntu 26.04 ARM64 Fresh` (stopped; sudo needs a password in its
  snapshot) and `macOS` (running). Each has **one** snapshot. Drive them with `prlctl`
  (`prlctl snapshot-list`, `snapshot-switch`, `start`, `exec`, `stop`) or ssh. Ubuntu 26.04 ships a recent
  tmux, so it can't reproduce Debian 12's tmux 3.3a.
- **Fleet:** ws-01, ws-02, ws-03, agent1. Autostart was turned on on all four on 2026-12-01.
- **The host (this Mac mini)** runs the live daemon.

---

## Rules for the operator executing this plan

1. Repos (absolute paths): hexokit `/Users/sahil/code/sahil87/hexokit`, shll `/Users/sahil/code/sahil87/shll`,
   hexokit-site `/Users/sahil/code/sahil87/hexokit-site`, lifetracker
   `/Users/sahil/code/bootstrap/lifetracker`. Every task points at this plan's absolute path in the
   hexokit checkout: `/Users/sahil/code/sahil87/hexokit/fab/plans/sahil/26-12-02-install-and-autostart-fixes.md`.
   The plan must be on hexokit `main`, with the hexokit checkout pulled, before anything is queued.
2. hexokit, shll and hexokit-site steps are fab changes (`/fab-new`). V1 is a plain agent: its output is
   a results section in this plan, merged as a docs PR. Z1 is a plain agent in lifetracker.
3. **One agent per VM at a time.** Ubuntu is used by V1, then H4, then X2. macOS is used by V1, then H5.
   The Depends-on column encodes this; don't loosen it. A VM step starts by switching the VM to its
   snapshot, never deletes or retakes the snapshot, and shuts the VM down when done. No other step
   touches a VM.
4. **Never** run `rk daemon autostart on|off`, `loginctl enable-linger`, `launchctl bootstrap` or a reboot
   on the host or on a fleet machine. Fleet access in V1 is read-only. The fleet is switched over in Z1,
   with the user.
5. X3 waits for a hexokit **release** that contains H6. Z1 waits for releases of S1 (deployed), H1, H4
   and X2, and is a user gate. Neither is queued until the user confirms the release.
6. Each step updates the memory and spec files it touches, in the same change. Docs that describe toolkit
   behavior are checked against `shll standards` (Constitution § Toolkit Standards).
7. PR evidence per the constitution: H1 and H4 change the desktop recover page, so each carries a shell
   recording. Changes to CLI output or exit status carry Before/After CLI transcripts via `just demo <name> --before` with a command list in `app/backend/tests/demo/`. Docs-only steps state
   `No evidence: documentation` and describe the validation.
8. Merge mode isn't set by this plan. Resolve it the usual way and confirm it with the user.

---

## Steps and dependencies

| ID | Repo | Step | Depends on | Size | Gate |
|---|---|---|---|---|---|
| **V1** | hexokit | Verify on clean VMs and read fleet lingering; write the results into this plan | — | S | — |
| **S1** | hexokit-site | Bare one-liner installs the full toolkit | — | S | — |
| **H1** | hexokit | Install docs and the recover page point to the bare one-liner | — | S | — |
| **X1** | shll | Install prose: drop the product-first default and the "then run `shll install`" step | — | S | — |
| **H2** | hexokit | Tailscale docs: already-tagged node path; a runner URL is a shell | — | S | — |
| **H3** | hexokit | Doctor flags agent CLIs without hooks; first daemon start is quiet | — | S | — |
| **H6** | hexokit | `rk shell-init` re-asserts the tmux-guard shim at the front of PATH | — | S | — |
| **H4** | hexokit | `autostart on` means boot — Linux enables lingering; honest status everywhere | V1 | L | — |
| **H5** | hexokit | Spike: boot-time autostart on macOS (LaunchDaemon) | V1 | S | — |
| **X2** | shll | Linux install preflight: prerequisites, sudo check, no apt tmux | X1, H4 | M | — |
| **X3** | shll | Roster gives hexokit a `ShellInit` entry | X2, H6 released | S | — |
| **Z1** | lifetracker | Post-release check on both VMs, fleet switch-over, update `hexokit_todo.md` | S1, H1, H4, X2 released | S | **user gate** |

```
V1 ──┬── H4 ──┐            (Ubuntu VM: V1 → H4 → X2)
     └── H5   │            (macOS VM: V1 → H5)
X1 ───────────┴── X2 ── X3 (X3 also waits for an H6 release)
S1, H1, H2, H3, H6 start at once
all released ── Z1 (user gate)
```

---

## Briefs

### V1 — Verify on clean VMs and read fleet lingering (hexokit, plain)

Write findings only; change no code. Add a `## Verification results (V1)` section at the end of this plan
with one row per check (what ran, what was seen, verdict) and open a docs PR with it.

- **Ubuntu, from its snapshot:** run `curl -fsSL https://hexokit.com/install | sh` over a
  **non-interactive** ssh (`ssh host 'curl … | sh'`). Record: does it stall or fail at the Homebrew sudo
  step (item 3), which Homebrew prerequisites were missing (item 2), whether a new login shell finds
  `rk` and `shll` (item 1), `tmux -V` and which tmux is first on PATH (item 4), and `rk doctor` output.
  If sudo blocks the install, record that, then give the user passwordless sudo **in the VM only** to
  continue.
- **Ubuntu lingering:** `rk daemon autostart on`, confirm lingering is off, reboot, confirm the daemon is
  down. Then try `loginctl enable-linger` without sudo twice: over ssh, and from the VM's desktop session
  (`prlctl exec` or the console). Record which succeed. H4 depends on this answer.
- **macOS, from its snapshot:** run the one-liner in zsh and confirm `rk`/`shll` resolve in a new shell
  (shll #108). Turn on autostart, reboot with and without auto-login, and record whether the daemon comes
  back each time.
- **Fleet, read-only:** `loginctl show-user $USER -p Linger` and `rk daemon autostart status` on ws-01,
  ws-02, ws-03 and agent1. If a host can't be reached, say so and move on.
- Shut both VMs down when done.

### S1 — Bare one-liner installs the full toolkit (hexokit-site)

- Change the composed epilogue so that no tool arguments means the full roster: either compose nothing
  and serve shll's script as-is (the raw script's default is already everything), or keep the epilogue
  and default to everything. Prefer the simpler option if the toolkit hint still has a job; drop the hint
  if the full install makes it pointless.
- Keep the anchor checks and their tests. Update `compose-install` tests and
  `docs/memory/build-deploy/install-endpoint.md`.
- Update any site page that documents `sh -s -- hexokit` as the default or "then run `shll install`" as
  step two. `sh -s -- hexokit` stays documented as the way to install less.
- After merge and deploy, `curl -fsSL https://hexokit.com/install | grep` should show the new default.
  Z1 does the full VM check.

### H1 — Install docs and the recover page point to the bare one-liner (hexokit)

- `docs/site/install.md` (lines 10 and 103) and `README.md`: the documented command is
  `curl -fsSL https://hexokit.com/install | sh`, which installs the whole toolkit. Remove the "then run
  `shll install`" step; mention `sh -s -- hexokit` once as the minimal option. Keep the README "wt not
  found" troubleshooting entry, reworded for someone who installed the minimal set.
- Add a sentence: install your agent CLI (Claude Code, Codex, …) before HexoKit, or run `rk agent setup`
  after installing one.
- `app/desktop/src/recover.ts:136`: suggest the one-liner instead of `brew install sahil87/tap/hexokit`.
  Shell recording of the recover page.
- Check the `shll skill hexokit` bundle and `docs/site/skill*` for the same two-step wording.

### X1 — Install prose without the two-step install (shll)

- `scripts/install.sh` header: it no longer describes a product-first default on hexokit.com (after S1
  the served script behaves like the raw one). Keep the subset examples.
- `src/cmd/shll/install.go` help text, README and any docs that teach "bootstrap, then `shll install`":
  one command installs everything.
- If `shll standards` requires the two-step wording, update the standard in the same change.

### H2 — Tailscale access docs (hexokit, docs only)

- `docs/site/install.md` § Custom hostname: add the path for a node that already has a tag (for example
  `tag:dev`). Skip the re-tag steps, since the service host only needs some tag, and warn that
  `tailscale up --advertise-tags` resets other prefs. Keep the existing operator (`sudo tailscale set
  --operator=$USER`) step.
- Next to the existing Funnel warning: anyone who can reach the dashboard gets a terminal as the daemon's
  user, so grant the service to trusted devices only. Link `guides/access-model.md` rule 7.
- `No evidence: documentation`.

### H3 — Doctor flags agent CLIs without hooks; quiet first start (hexokit)

- `cmd/rk/doctor.go` agent hooks row: for each agent in the registry, binary on PATH but no hooks
  installed → warn and hint `rk agent setup`. No agent CLI on PATH → keep today's "optional" wording.
- `internal/daemon/daemon.go` `reapStaleDaemonSocket`: run `has-session` first and log the teardown
  audit line (and kill) only for a session that exists. A fresh machine's first `rk daemon start` logs no
  WARN.
- Tests for both. Include Before/After CLI transcripts via `just demo <name> --before` with a command list in `app/backend/tests/demo/` for the doctor warning and the quiet first-start output.

### H6 — `rk shell-init` re-asserts the tmux-guard shim (hexokit)

- `rk shell-init <shell>` also prints a line that removes `~/.local/share/rk/shims` from PATH (all
  occurrences) and puts it first, only when the shims dir exists. It must be idempotent and safe to eval
  more than once.
- The `rk agent setup` block stays as it is; shell-init is the second assertion that runs later in rc
  files.
- `docs/site/customizing-tmux.md`: a dotfiles note that `brew shellenv` after the shll block still
  wins, and that the installer writes brew first.
- X3 wires this into `shll shell-init` after a hexokit release.

### H4 — `autostart on` means boot (hexokit)

Follow the Decisions table. Read V1's results first; they say whether polkit lets an unprivileged
`loginctl enable-linger` succeed over ssh and in a desktop session.

- **Linux `on`:** install and enable the unit, then enable lingering: unprivileged first, then
  `sudo loginctl enable-linger $USER` with a TTY, `sudo -n` without one. If lingering can't be enabled,
  remove the unit, exit non-zero and say why, with the exact command to run. Idempotent.
- **Linux `status`:** on only when the unit is enabled and lingering is on. Otherwise off, with the reason.
  `off` disables the unit but leaves lingering alone (other services may rely on it).
- **macOS:** `on` behaves as today; `status`, doctor, `/api/daemon/autostart` and the Host card report
  `login only (not boot)`.
- **Desktop recover page:** rename the checkbox "Start at boot". Show it only where the platform supports
  boot autostart, so it is hidden on macOS for now. Shell recording.
- Remove `SummaryLoginOnly` and every place that shows "on (login only …)".
- Rewrite `docs/memory/run-kit/daemon-autostart.md` (the reversed decision goes under Design Decisions),
  the install docs' autostart section, and the `rk` skill text.
- **Verify on the Ubuntu VM** from its snapshot, with a real reboot: daemon up after boot with nobody
  logged in. Also test the no-TTY failure path. Never on the host.

### H5 — Spike: boot-time autostart on macOS (hexokit)

Spike only, run in the macOS VM. Output: a short findings doc (`docs/wiki/macos-boot-autostart-spike.md`)
plus a recommendation, in a docs PR.

- Does a LaunchDaemon in `/Library/LaunchDaemons` with `UserName=<user>` start `rk daemon start` at boot
  with nobody logged in?
- Can that daemon, and the agents it spawns, reach what they need without a GUI session: the `gh` token
  in the login keychain, the user's PATH and Homebrew, tmux?
- What does installing it need (root, an admin prompt, `launchctl bootstrap system`), and can the desktop
  app request it?
- Recommend one of: ship a LaunchDaemon (with its install path), or keep macOS at `login only (not boot)`
  and document auto-login as the workaround.

### X2 — Linux install preflight (shll)

- On Debian/Ubuntu, print one `sudo apt-get install -y build-essential procps file git curl` line up front
  for whatever's missing. Run it automatically only when `sudo -n true` succeeds.
- Before the `NONINTERACTIVE=1` Homebrew step on Linux, check `sudo -n true` (or that
  `/home/linuxbrew/.linuxbrew` already exists and is owned by the user). If neither, stop early with a
  clear message naming both ways out: passwordless sudo, or pre-creating `/home/linuxbrew/.linuxbrew`
  owned by the user. Don't stall.
- Linux with tmux missing: don't suggest `apt-get install tmux`. The hexokit formula installs a current
  tmux.
- **Verify on the Ubuntu VM** from its snapshot (sudo needs a password there): a non-interactive ssh
  install prints the early message instead of stalling; with passwordless sudo it completes. Shut the VM
  down when done.

### X3 — Roster wires `rk shell-init` (shll)

- `src/cmd/shll/tools.go`: give hexokit a `ShellInit` entry, so the composed `shll shell-init` evals
  `rk shell-init` (completions plus the shim re-assert from H6).
- Requires a hexokit release with H6. Older `rk` without the shim line must stay harmless.

### Z1 — Post-release check and fleet switch-over (lifetracker, user gate)

- Both VMs from their snapshots: a bare `curl -fsSL https://hexokit.com/install | sh` leaves `wt`, `fab`
  and `rk riff` working; on Ubuntu, `rk daemon autostart on` survives a reboot with nobody logged in.
- With the user: on each fleet machine that V1 found without lingering, run `rk daemon autostart on`.
- Update `hexokit_todo.md`: delete the fixed items (1, 4, 6, 10, 12 and every item shipped here), and
  leave only what's left (item 13's macOS half, if H5 recommended a follow-up).

---

## Verification results (V1)

Run 2026-12-02 against hexokit v3.24.2 as served by `https://hexokit.com/install` (product-first
epilogue, pre-S1). Both VMs were switched to their single snapshot first. Neither snapshot was deleted or
retaken, and both VMs are shut down. Nothing was changed on the host or the fleet.

**Harness setup in the Ubuntu VM** (needed before any check could run, not product findings): the snapshot
has no sshd, so `openssh-server` was installed as root via `prlctl exec`. The `parallels` user's password
was marked expired, which blocks every ssh login ("Password change required but no TTY available"), so
its aging was reset with `chage`. A throwaway ed25519 key was used, not a personal one. `prlctl exec` runs
as root, so it was used for checks that must not open a user session.

### Ubuntu 26.04 ARM64 (snapshot `1ce77717`)

| # | Check | What ran | What was seen | Verdict |
|---|---|---|---|---|
| U1 | Fresh-image prerequisites | `prlctl exec` as root: `dpkg -l`, `command -v` | `build-essential`, `procps`, `file`, `curl` present. **`git` and `tmux` missing** | Of Homebrew's prerequisites, only git is missing on this image (item 2) |
| U2 | One-liner, sudo needs a password | `ssh vm 'curl -fsSL https://hexokit.com/install \| sh'` (no TTY) | Stops in **preflight** and never reaches Homebrew: `git — fix: sudo apt-get install -y git`, plus the tmux line suggesting `apt-get install tmux`. Exit 1 | Fails fast, no stall. Preflight exits before the sudo step (item 3) |
| U3 | Same, after `apt-get install git` | same command | Preflight passes (tmux is warn-only), then Homebrew's own `==> Checking for sudo access...` → `Insufficient permissions to install Homebrew to "/home/linuxbrew/.linuxbrew".` Exit 1, about 0s | **No stall, but no guidance**: Homebrew's terse error only. Nothing names passwordless sudo or pre-creating the prefix (X2) |
| U4 | Same, with passwordless sudo (`/etc/sudoers.d`, VM only) | same command | Completes in 39s, exit 0. Installs shll + hexokit only and ends with the `shll install  # fab-kit, wt, idea, tu, hop` hint | Works. Confirms item 1 (no `wt`/`fab`) |
| U5 | rc files written | `grep` over dotfiles | `.bashrc` (login shell is bash): `# >>> homebrew >>>` `brew shellenv` → `# >>> shll >>>` → `# >>> rk tmux guard >>>` → gui display block, all appended **after** Ubuntu's `case $- in *i*) ;; *) return;; esac` guard. `.zshenv` gets the guard and gui blocks. **Nothing in `.profile`**, and there is no `.bash_profile` | `persist_shellenv` (shll #107/#108) writes into `.bashrc` only. See U12 for why that matters |
| U6 | New shell finds `rk` / `shll` | `bash -lic 'command -v rk shll'` | Both resolve from `/home/linuxbrew/.linuxbrew/bin` | Pass for interactive login shells (todo item 1) |
| U7 | Non-interactive login shell | `bash -lc 'command -v rk shll tmux'` | **Nothing resolves**. PATH is the stock system PATH | Fail: the `.bashrc` guard returns before the brew block. This is the shell the systemd unit uses (U12) |
| U8 | tmux on PATH | `bash -lic 'type -a tmux; tmux -V'` | `~/.local/share/rk/shims/tmux` first, then `/home/linuxbrew/.linuxbrew/bin/tmux`. `tmux 3.8` (brew) | Pass here. Rc order is brew → guard, so the shim wins. The item-4 failure needs `brew shellenv` to run after the guard, which this fresh install doesn't do |
| U9 | `rk doctor` | `bash -lic 'rk doctor'` | All 20 rows OK, including `tmux-guard shim — installed; PATH resolves tmux to the shim`, `agent hooks — not installed (optional …)`, `daemon autostart — off` | Pass |
| U10 | `autostart on` without lingering | `rk daemon autostart on`, then `status` | Exit 0. `Autostart: on (login only — enable lingering for boot)`, `Linger: off`, plus hints for `loginctl enable-linger parallels` and the `bash -l` / `.profile` rule. Unit enabled | Reports "on" while lingering is off (the H4 decision) |
| U11 | Reboot, nobody logged in | `systemctl reboot` via `prlctl exec`; checked only as root afterwards | `0 users`, `User ID 1000 is not logged in or lingering`, no `parallels` processes, :6123 not listening | **Daemon down after boot** without lingering. Caveat: a transient boot-time session `c1` for `parallels` (source not identified, likely Parallels Tools) briefly started `user@1000` for about 10s. The unit ran and failed (U12), then the manager stopped |
| U12 | Unit at login / boot | `journalctl -b` | Every start, at boot (with lingering) and at login (ssh, GDM auto-login), fails: `Error: tmux not found on PATH — … install with: sudo apt-get install tmux`, `status=1/FAILURE` | **New finding:** on a bash user installed by the one-liner, the unit can't start even with lingering. `bash -lc` reads `.profile`, which doesn't put brew on PATH (U5/U7). The error text also suggests apt tmux |
| U13 | `loginctl enable-linger` without sudo, over ssh | `ssh vm 'loginctl enable-linger; loginctl enable-linger $USER'`, sudo needing a password | Both exit 0, `Linger=yes`. polkit `org.freedesktop.login1.set-self-linger` is `implicit any/inactive/active: yes` (systemd 259, no local rules) | **Succeeds** |
| U14 | Same, from the desktop session | Disabled lingering as root. Enabled GDM auto-login for `parallels`, with a `~/.config/autostart` entry running `loginctl enable-linger`. Rebooted | Ran in session 2 (`seat0`, `tty2`, `State: active`, `Service: gdm-autologin`): exit 0, `Linger=no` → `Linger=yes` | **Succeeds** |
| U15 | Reboot with lingering on (auto-login off again) | reboot, check as root | `State=lingering`, the unit runs at boot, fails with the U12 tmux error, and :6123 isn't listening | Lingering alone is not enough (U12) |
| U16 | Reboot with lingering + `brew shellenv` in `~/.profile` | appended `eval "$(/home/linuxbrew/.linuxbrew/bin/brew shellenv)"` to `.profile`, rebooted, checked as root | `Finished hexokit-daemon.service` at boot, :6123 listening, `tmux -L rk-daemon` + `hexokit serve` + code-server running, 0 users logged in | **Daemon up at boot with nobody logged in.** Lingering plus a login-shell PATH that has brew is the whole fix |

### macOS 27.2.1 (snapshot `64cc4d63`)

**Deviation from Rule 3:** the second run (M3 onward) did **not** start from the snapshot. The user
installed the Command Line Tools in the running VM by hand after M2's download stalled, so switching back
to the snapshot would have erased them. That state also carries M0's harness changes and the
`/opt/homebrew` prefix left over from M2. The snapshot itself was not touched.

**hexokit.com changed mid-run:** S1 was deployed between M2 and M3. M3 ran the new served script (shll's
raw `install.sh`, no product-first epilogue), so it shows **post-S1** behavior. The Ubuntu rows are
pre-S1.

| # | Check | What ran | What was seen | Verdict |
|---|---|---|---|---|
| M0 | Access | `prlctl exec` (root) | The VM boots to the login window (user `parallels`, password unknown, no auto-login, FileVault off). `prlctl exec` was intermittent, then failed every call with `PRL_ERR_IO_STOPPED`. After a restart, sshd, a throwaway key and VM-only passwordless sudo were set up in one exec | Harness only |
| M1 | Fresh-image state | ssh, `zsh` user | No CLT (`xcode-select -p` errors), `/usr/bin/git` is the CLT stub, no `/opt/homebrew` | — |
| M2 | One-liner in zsh, no CLT | `ssh mac 'zsh -lc "curl -fsSL https://hexokit.com/install \| sh"'` | Preflight passes. Homebrew creates `/opt/homebrew` and starts `softwareupdate` for "Command Line Tools for Xcode 27.2". The download ran at about 40 KB/s, about 187 MB in about 80 min | Not completed. The CLT download is the bottleneck on a fresh Mac |
| M3 | One-liner in zsh, CLT installed by hand (CLT 27.2.0), post-S1 | same command | Exit 0 in 127s. Homebrew bootstrapped, then `shll install` with no args installed the **full roster**: tmux 3.8 (formula dependency), hexokit 3.24.2, fab-kit, gig, wt, idea and the rest. "Done — 7 of 7", then the update pass "8 of 8" | **S1 works**: the bare one-liner installs the whole toolkit (item 1) |
| M4 | rc files written | `grep` over dotfiles | `.zprofile`: `# >>> homebrew >>>` `brew shellenv`. `.zshenv`: rk tmux guard + gui display. `.bashrc`: same rk blocks. **No `.zshrc`**, and `shll setup shell: /Users/parallels/.zshrc does not exist. shll won't create rc files.` → fell back to the `shll setup shell` nudge | **The shll shell integration is not wired on a fresh Mac** (no `.zshrc` by default). X3's `ShellInit` path depends on this block |
| M5 | New shell finds `rk` / `shll` (shll #108) | `zsh -lic 'command -v rk shll wt fab tmux'`; `zsh -lc …` | All resolve from `/opt/homebrew/bin` in both interactive and non-interactive login shells | Pass: `.zprofile` is read by login shells |
| M6 | tmux on PATH / `rk doctor` | `zsh -lic 'rk doctor'` | `[FAIL] tmux-guard shim — shim installed … but PATH resolves tmux to /opt/homebrew/bin/tmux`. Exit non-zero | **Item 4 reproduces on a fresh install.** zsh reads `.zshenv` (guard prepends the shim) before `.zprofile` (`brew shellenv` prepends brew again), so brew wins. H6 + X3 fix this, but only once a shll block that runs after `.zprofile` exists (M4) |
| M7 | `autostart on` | `zsh -lc 'rk daemon autostart on; rk daemon autostart status'` over ssh, user also logged in at the console | Exit 0. `Autostart on: ai.shll.hexokit.daemon (~/Library/LaunchAgents/…plist)`, `Hint: starts at your next login; add --now`. Status `on (login)`, `Last: not loaded` | Reports "on" for a login-only agent (the H4/H5 decision) |
| M8 | Reboot, no auto-login | `sudo shutdown -r now`, then checks over ssh (an ssh login doesn't load Aqua LaunchAgents) | Login window on screen, `0 users`, no hexokit process, :6123 not listening, `gui/501` domain doesn't exist | **Daemon down after boot** without a GUI login |
| M9 | Reboot with auto-login | — | — | **Not run** (needs the VM user's password; the user chose to skip it) |

H5's operator should pre-install CLT (the in-VM download is very slow) and will need the VM user's
password for an auto-login test.

### Fleet (read-only)

`loginctl show-user $USER -p Linger` and `rk daemon autostart status` over ssh. No autostart, linger or
reboot commands were run.

| Host | Linger | `rk daemon autostart status` | Version | Note |
|---|---|---|---|---|
| ws-01 | yes | `on (boot)`, unit enabled, last `exit 0 (success)` | v3.24.2 | — |
| ws-02 | yes | `on (boot)`, unit enabled, last `unknown` | v3.24.2 | — |
| ws-03 | yes | `on (boot)`, unit enabled, last `unknown` | v3.24.2 | Host key wasn't in `~/.ssh/known_hosts`. Read with a throwaway known_hosts file (`accept-new`), so the user's file is unchanged. Key: ED25519 `SHA256:V3hqwWNjTt44pFx5Zekx0iPmuWXlgaU2pDuF9cFfEsw` |
| agent1 | yes | `on (boot)`, unit enabled, last `unknown` | v3.24.2 | — |

All four already have lingering on and log in with zsh (the units run `zsh -lc`), so the U12 bash problem
doesn't apply to them. **Z1 has no fleet machine to switch over.**

### What this means for later steps

1. **H4:** unprivileged `loginctl enable-linger` works over ssh and in a desktop session on Ubuntu 26.04
   (polkit `set-self-linger` allows it). Try it first. The sudo fallback stays for distros whose polkit
   policy is stricter. Debian 12 (systemd 252) was not tested. H4 also has to deal with U12: `on` should
   check that the login shell it uses (`$SHELL -lc`) resolves tmux, and fail or warn if it doesn't.
   Otherwise "on" with lingering still never starts the daemon on a bash box set up by the one-liner.
2. **X2:** preflight's git check fires before the sudo problem on a fresh Ubuntu image. The no-TTY
   Homebrew step already fails fast instead of stalling, so the job is the message (name passwordless
   sudo or pre-creating `/home/linuxbrew/.linuxbrew`), not stall-prevention. The daemon's own
   `tmux not found` error also suggests `apt-get install tmux`.
3. **shll `persist_shellenv` (follow-up, not in this plan):** for bash it should write `brew shellenv`
   to `~/.profile` (or `~/.bash_profile`), not only below `.bashrc`'s interactive guard. Otherwise
   non-interactive login shells, including the autostart unit, have no brew on PATH (U7, U12, U16).
4. **Z1:** no fleet switch-over is needed (all four have lingering on). The macOS auto-login reboot (M9)
   is still open for H5/Z1.
5. **H6 / X3:** on a fresh Mac the tmux guard loses to `.zprofile`'s `brew shellenv` (M6), and shll's
   shell integration isn't wired at all because there is no `~/.zshrc` (M4). X3 adds `rk shell-init` to
   that block, so it only fixes M6 once the block exists. Either shll creates `.zshrc` (or writes the
   block to `.zprofile` after brew), or the rk guard moves out of `.zshenv`. X2/X3 should decide which.
