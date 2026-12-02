# Ubuntu VM verification — H4 autostart

**VM**: `Ubuntu 26.04 ARM64 Fresh`
**Snapshot restored**: `1ce77717-3b4e-42be-8080-f728b4169e8b` (the only snapshot; not deleted or retaken)
**Build**: `CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -o .fab-dispatch/h8s5/rk-linux-arm64 ./cmd/rk`, copied to `/home/parallels/rk-h4`
**Harness**: Installed `openssh-server` and `git` as root with `prlctl exec`; reset the expired `parallels` password aging with `chage`; used a throwaway ed25519 key and a change-local known-hosts file. Temporarily enabled VM-only passwordless sudo for the one-liner install and removed it before the no-TTY check.
**Fresh install**: Non-interactive `ssh … 'curl -fsSL https://hexokit.com/install | sh'` completed successfully. It installed the full toolkit and Homebrew tmux 3.8, writing shellenv only to `.bashrc`, not `.profile`.
**Safety**: No autostart, lingering, or reboot command ran on the host Mac or any fleet machine. All such commands ran only inside this VM. The VM was stopped after the checks.

| # | Check | What ran | What was seen | Verdict |
|---|---|---|---|---|
| 1 | Enable over non-interactive SSH | After the U12 profile fix below, `/home/parallels/rk-h4 daemon autostart on`, `status`, and `loginctl show-user "$USER" -p Linger --value` | `Autostart on: hexokit-daemon.service`; `Autostart: on (boot)`; `Linger: on`; loginctl `yes` | **Pass** — unprivileged enable-linger succeeded and status reported actual boot readiness |
| 2 | U12 login-shell preflight and `.profile` fix | Fresh one-liner state, before editing `.profile`: `rk-h4 daemon autostart on`; then appended `eval "$(/home/linuxbrew/.linuxbrew/bin/brew shellenv)"` to `.profile` and re-ran | Initial exit 1 named `~/.bash_profile or ~/.profile`, missing tmux, and the exact brew-shellenv fix; `UNIT_ABSENT=0`. After the profile edit, `on` succeeded | **Pass** — failure happened before installation and the documented fix enabled success |
| 3 | Real reboot with nobody logged in | `prlctl exec … 'systemctl reboot'`; afterwards, root-only checks with `who`, `loginctl`, `ss`, process listing, and absolute-path tmux | `who` listed no users; `State=lingering`, `Linger=yes`; `rk-h4` listening on `127.0.0.1:6123`; `rk-daemon`, `_rk-ctl`, and `rk-jobs` tmux sessions live; `rk-h4 serve` running | **Pass** — daemon started at boot without a user login |
| 4 | Forced no-TTY failure and rollback | Removed the VM-only NOPASSWD rule; installed VM-only polkit rule returning `polkit.Result.NO` for `org.freedesktop.login1.set-self-linger`; disabled lingering; ran `rk-h4 daemon autostart on` over non-interactive SSH | Exit 1: `sudo -n … sudo: interactive authentication is required`; error included `sudo loginctl enable-linger parallels` and `nothing was installed`; unit absent, `systemctl --user is-enabled` returned `not-found` (exit 4), status `off` | **Pass** — both attempts failed honestly and rollback removed the registration |
| 5 | `off` preserves lingering | Removed the polkit denial, enabled lingering, ran `rk-h4 daemon autostart on`, then `off`, `loginctl show-user`, and `status` | Unit removed; `A running daemon is left running`; loginctl `yes`; `Autostart: off` with `Linger: on` | **Pass** — `off` removed only the unit and left lingering enabled |

## Shell recording

The host's direct `just demo dead-host-recovery --before` attempt failed fast because the shell lane requires Linux/Xvfb and the host is Darwin. The same VM was then restarted without restoring or replacing its snapshot, provisioned with the demo prerequisites, and used to run `just demo dead-host-recovery --before df2c0499436804b90704bba530784253ceb82d76` against a clone of this branch. Both the base and changed shell demos passed, and the videos were copied back before the VM was stopped again:

- `.demo/dead-host-recovery-before-shell.webm`
- `.demo/dead-host-recovery-after-shell.webm`

The desktop Electron e2e lane on the host failed before assertions with repeated startup timeouts and was stopped after confirming the environment blockage; desktop compilation and all 368 desktop unit tests passed.
