# Intake: `autostart on` means boot — Linux enables lingering; honest status everywhere

**Change**: 261202-h8s5-autostart-on-means-boot
**Created**: 2026-12-02

## Origin

> Execute step H4 (autostart on means boot — Linux enables lingering; honest status everywhere) of the plan at /Users/sahil/code/sahil87/hexokit/fab/plans/sahil/26-12-02-install-and-autostart-fixes.md. Read the whole plan first (Decisions and Rules bind you), then implement only the H4 Brief.

One-shot `/fab-new` from the operator. The plan (`fab/plans/sahil/26-12-02-install-and-autostart-fixes.md`, this branch is based on `origin/main` at `257a1c98`, which carries the final V1 results including the macOS rows M3–M9) is the binding source. Its **Decisions already taken** table and **Rules for the operator** are not reopened here. Only the **H4 Brief** is in scope. V1's `## Verification results (V1)` section was read first, as the brief requires.

Binding decisions from the plan (verbatim intent):

| Decision | Choice |
|---|---|
| What "autostart on" means | The daemon starts at **system boot**, on every platform. Starting at login never counts as on |
| Linux privilege | `on` enables lingering itself: `loginctl enable-linger` unprivileged first (polkit), then `sudo loginctl enable-linger $USER` with a password prompt when there is a TTY, `sudo -n` when there isn't. **No `--boot` flag** |
| Linux failure | If lingering can't be enabled, nothing is left installed, the command exits non-zero and says why. `status` says on only when the unit is enabled **and** lingering is on. The `on (login only — enable lingering for boot)` summary is removed everywhere (CLI, doctor, `/api/daemon/autostart`, Host card) |
| macOS until the H5 spike lands | `on` keeps installing the LaunchAgent, but `status`, doctor, the API and the Host card report `login only (not boot)`, not on |
| Desktop recover page | "Also start at login" becomes "Start at boot". Shown only where boot autostart is possible, so hidden on macOS until H5's result ships. On Linux, a failure shows the existing warning dialog with the exact sudo command |

Binding rules: **never** run `rk daemon autostart on|off`, `loginctl enable-linger`, `launchctl bootstrap` or a reboot on the host (this Mac mini) or any fleet machine. VM verification happens only on the `Ubuntu 26.04 ARM64 Fresh` Parallels VM, from its snapshot, which is never deleted or retaken; shut it down when done. The PR carries a shell recording (the desktop recover page changes). Each step updates the memory and spec files it touches; docs describing toolkit behavior are checked against `shll standards`.

This reverses the recorded decision in `docs/memory/run-kit/daemon-autostart.md` ("`on` never enables lingering"). H4 rewrites that memory.

## Why

1. **The problem.** `rk daemon autostart on` reports success and `status` says `on (login only — enable lingering for boot)` on a headless Linux box where nobody ever logs in. V1 reproduced it on Ubuntu 26.04 (U10, U11): exit 0, "on", then after a reboot with nobody logged in the daemon is down, :6123 not listening. On macOS V1 reproduced the same problem (M7/M8): `on` exits 0, `status` says `on (login)`, and after a reboot with nobody logged in at the GUI the daemon is down (`gui/501` domain absent, :6123 not listening). Users read "on" and believe the reboot hole is closed. On a headless VM, login-only means never.
2. **Consequence if not fixed.** After any unattended reboot every rk cron entry (reminders, operator ticks, respawns) stays silent until a human runs `rk daemon start`, while every surface (CLI, `rk doctor`, Host card) says autostart is on.
3. **Why this approach.** The previous design kept `on` unprivileged and printed the `loginctl enable-linger` command as a hint, on the theory that lingering is a privileged one-time step. V1 disproved the premise on modern distros: polkit's `org.freedesktop.login1.set-self-linger` is `implicit any/inactive/active: yes` on Ubuntu 26.04 (systemd 259), so **unprivileged `loginctl enable-linger` succeeds over ssh (U13) and from a desktop session (U14)**. So `on` can do the whole job in one command, with a sudo fallback for stricter polkit policies (Debian 12 / systemd 252 untested). A `--boot` flag was rejected in the plan: one command, no copy-paste hint. Honest status (never "on" unless it will start at boot) is the user-facing contract.

## What Changes

### 1. Linux backend `on` enables lingering (`app/backend/internal/daemon/autostart/systemd.go`)

Today `On` writes the unit, `daemon-reload`s, `enable`s, optionally `restart`s (`--now`), and returns hints that include `loginctl enable-linger <user>`. New sequence:

1. Preflight, resolve unit path, username, login shell, rk path, render unit — unchanged.
2. Write the unit (only when bytes differ) + `daemon-reload` after a write; `enable` unless already enabled — unchanged.
3. **Ensure lingering** (new). Read `loginctl show-user <user> -p Linger --value`. If `yes`, done (idempotent, no subprocess beyond the read). Otherwise try, in order, stopping at the first that leaves `Linger=yes`:
   1. **Unprivileged**: `loginctl enable-linger <user>` (polkit `set-self-linger`; V1 U13/U14 show it succeeds on Ubuntu 26.04 both over ssh and in a desktop session). 5–10 s timeout.
   2. **sudo**: when a TTY is available, `sudo loginctl enable-linger <user>` with the terminal attached so sudo can prompt for a password (a long timeout — the user is typing; e.g. 2 minutes). When no TTY is available, `sudo -n loginctl enable-linger <user>` (non-interactive; fails immediately when a password is needed), short timeout.
   - After each attempt, re-read `Linger` to confirm; a zero exit without `Linger=yes` counts as failure.
   - All calls are `exec.CommandContext` with explicit argv slices and timeouts (Constitution I and § Process Execution). The username comes from `user.Current()` (already validated in this backend's flow); no shell strings.
   - TTY detection: whether the process has a controlling terminal sudo can prompt on (e.g. `/dev/tty` openable, or stdin is a terminal). The desktop app's `runRk` has no TTY, so it always takes the `sudo -n` path.
4. **If lingering could not be enabled**: roll back so nothing is left installed — `systemctl --user disable hexokit-daemon.service`, remove the unit file (only the managed one we wrote), `daemon-reload` — then return a non-zero error that says **why** (the last attempt's error, e.g. polkit denial / `sudo: a password is required`) and the **exact command to run**:

   ```
   daemon autostart: could not enable lingering for <user>, so the daemon would not start at boot; nothing was installed.
   Run this, then re-run 'rk daemon autostart on':
     sudo loginctl enable-linger <user>
   ```

   (Exact wording is the plan's to choose; it MUST name the reason and the `sudo loginctl enable-linger <user>` command.) The rollback removes the unit even if an earlier `on` had registered it login-only — the decision is "nothing is left installed".
5. With `--now`, the `systemctl --user restart` runs only after lingering succeeded.
6. `Result.Hints` no longer carries the "lingering is off … run loginctl enable-linger" hint (it is either on, or `on` failed). The per-shell login-profile hint stays.
7. **Idempotent**: a second `on` with unit enabled and `Linger=yes` changes nothing and runs no enable-linger subprocess. `Result.Changed` should also be true when lingering was newly enabled.

Ordering follows the brief (install + enable unit, then enable lingering, roll back on failure) rather than lingering-first.

### 2. Linux `status` / `off`

- `status` says **on only when the unit is registered, enabled and `Linger=yes`**. Every other state is **off, with the reason**. `starts_at` stays a Status field (`boot` when enabled + lingering).
- `off` disables and removes the unit as today and **leaves lingering alone** (other services may rely on it). It already never touches lingering; keep it that way and make it explicit in help/docs.
- Status hints: when the unit is enabled but lingering is off/unknown, the hint says to re-run `rk daemon autostart on` (which now enables lingering), and names `sudo loginctl enable-linger <user>` as the manual fallback.

### 3. Summary vocabulary (`app/backend/internal/daemon/autostart/autostart.go`)

Remove `SummaryLoginOnly` and every `on (login …)` string. New `Status.Summary()` vocabulary (exported constants, U+2014 not used):

| Summary | When |
|---|---|
| `on (boot)` | registered, enabled, `starts_at` boot (Linux: lingering on) |
| `login only (not boot)` | macOS LaunchAgent registered and enabled (`starts_at` login on a platform without lingering) |
| `off (lingering is off)` | Linux: registered, enabled, `linger` known and off |
| `off (lingering unknown)` | Linux: registered, enabled, `linger` could not be read |
| `off (registered but disabled)` | registered, not enabled |
| `off` | not registered |

Every non-on Linux state begins with `off` so consumers can prefix-match. `SummaryOnLogin` (`on (login)`) and `SummaryLoginOnly` are deleted. `Summary()` keeps reading only `Status` fields; distinguishing macOS login-only from Linux lingering-unknown needs a field signal (e.g. `Platform`/`Manager`, or the launchd backend reporting `Linger` absent vs Linux reporting it unknown) — mechanism is the plan's choice, but the table above is the contract.

### 4. macOS (`launchd.go`)

`on` behaves exactly as today (installs the LaunchAgent, `--now` bootstraps/kickstarts). V1 M7/M8 (macOS 27.2.1) confirmed the gap: status read `on (login)` and the daemon was down after a reboot without a GUI login. Only reporting changes: `status`, doctor, `/api/daemon/autostart` and the Host card report `login only (not boot)`. The `on` text output should not claim boot (e.g. hint: the daemon starts at login, not at boot, on macOS). No LaunchDaemon work (that is H5).

### 5. CLI text (`app/backend/cmd/rk/daemon_autostart.go`)

- `autostart` Short/Long and `on` Short/Long: describe "start once at boot" — Linux enables lingering (may prompt for sudo when polkit refuses); macOS registers a LaunchAgent that starts at login only (not boot) for now. `off` Long: leaves lingering alone.
- `writeAutostartStatusText` prints `Autostart: <Summary()>` (already does) — strings change via §3. `Linger:` line stays.
- `writeAutostartOnText` unchanged in shape.
- Help output is a toolkit-standards surface: check against `shll standards` before changing.

### 6. `rk doctor` (`app/backend/cmd/rk/doctor.go` `autostartCheck`)

Still always OK-shaped. Replace the `case autostart.SummaryLoginOnly` branch: every `off…` summary gets `enable with 'rk daemon autostart on'`; `login only (not boot)` gets `details: 'rk daemon autostart status'`. Update `doctor_test.go` rows.

### 7. API (`app/backend/api/autostart.go`) + spec

`GET /api/daemon/autostart` shape is unchanged; only `summary`'s vocabulary changes. Update `api/autostart_test.go` and `docs/specs/api.md` (`summary` enum and the example payload at line ~68).

### 8. Host card (`app/frontend/src/components/system-card.tsx`)

Renders `summary` verbatim. Today only the exact `off` is replaced by `off — rk daemon autostart on`. New rule: any summary starting with `off` gets the ` — rk daemon autostart on` remediation (plain `off` → `off — rk daemon autostart on`; `off (lingering is off)` → `off (lingering is off) — rk daemon autostart on`). `login only (not boot)` renders verbatim. Update `system-card.test.tsx`, `tests/e2e/host-system-card.spec.ts` (intent comments per Constitution § Test Intent Comments), and `tests/demo/daemon-autostart-row.demo.ts` stubs (they hard-code the removed `on (login only — …)` string).

### 9. Desktop recover page (`app/desktop/src/`)

- `welcome/welcome.html:411-413`: label text `Also start at login` → `Start at boot`.
- `main.ts:2762`: `canAutostart: process.platform === "darwin" || process.platform === "linux"` → `process.platform === "linux"` (hidden on macOS until H5 ships a boot-capable backend).
- `main.ts:2820` warning dialog message: `The daemon started, but start at login could not be enabled` → `…start at boot could not be enabled`. `detail` stays the rk error, which now contains the exact `sudo loginctl enable-linger <user>` command (the recover page has no TTY, so rk takes the `sudo -n` path).
- `RK_DAEMON_TIMEOUT_MS` must still cover `on` (unprivileged enable-linger + `sudo -n` are fast; no password prompt in this path).
- Update `welcome` / `recover` unit tests and `tests/demo/dead-host-recovery.demo.ts` if it asserts the checkbox text.
- **Shell recording** required (Constitution § PR Evidence; plan rule 7): `just demo dead-host-recovery` (or a new spec under `app/desktop/tests/demo/`) showing the "Start at boot" checkbox on Linux, Before/After.

### 10. Docs

- `docs/site/install.md` § "Start at boot or login" (lines ~56-77): rewrite — `on` enables lingering on Linux (unprivileged, sudo fallback, exact failure behavior); status vocabulary from §3; macOS is `login only (not boot)` for now; `off` leaves lingering alone. Probably retitle "Start at boot". Remove the "a one-time privileged step that `autostart on` never takes for you" and `on (login only …)` text. Update the "Desktop app doesn't toggle autostart" sentence if inaccurate.
- `rk` skill text: `app/backend/cmd/rk/skill/skill.md:63` and `docs/site/skill.md:63` — "so it starts **once** at boot or login" → at boot (Linux: enables lingering; macOS: login only for now); the "turning it on (or `loginctl enable-linger`) is the user's decision — never run it yourself" rule stays.
- `README.md:216` command table needs no change unless wording says login.

### 11. Login-shell tmux check (V1 U12) — `on` fails when the login shell can't find tmux

V1 U12/U15/U16: on a bash user set up by the one-liner, the unit's `bash -lc` reads `~/.profile`, which lacks `brew shellenv` (shll writes it only into `.bashrc`, below the interactive guard), so even with lingering the daemon fails at boot with `tmux not found on PATH`. U16 proved lingering + brew in `~/.profile` is the whole fix. **Decided at intake (user): `on` fails.**

- Linux `on` probes `<login shell> -lc 'command -v tmux'` **before writing the unit**, so a failure leaves nothing installed (no unit, no enable, no lingering attempt).
- The probe MUST run with a **clean, service-like environment**, not rk's own: `rk` usually runs from an interactive shell whose PATH already has Homebrew, which would make the probe pass falsely. Run it via `exec.CommandContext` with an explicit minimal `cmd.Env` — e.g. `HOME`, `USER`, `LOGNAME`, `SHELL`, and `PATH=/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin` (systemd's default user-manager PATH) — so only what the login profile adds counts. A system tmux (e.g. apt's) on that default PATH passes; that is what the unit would use too.
- Bounded timeout (a login profile can block; the unit itself allows 90 s — the probe should use something like 30 s). A probe timeout or non-zero exit is a failure.
- On failure: exit non-zero, nothing installed, and say why with the fix — name the profile file for the shell (reuse `systemdProfileHint`'s mapping: bash → `~/.bash_profile` or `~/.profile`; zsh → `~/.zprofile`; others → the login profile) and that tmux must be on PATH there, e.g. for Homebrew on Linux: `eval "$(/home/linuxbrew/.linuxbrew/bin/brew shellenv)"` in that file. Wording is the plan's; it MUST name the file and the reason.
- **Linux only.** macOS `on` "behaves as today" per the plan's Decisions table; its `zsh -l` reads `~/.zprofile`, where the Homebrew installer writes shellenv.
- Through the backend's `run` seam (or a sibling seam that accepts env), so tests never execute a real shell.
- `status` does not re-run the probe (read-only, cheap); a unit that fails at boot already surfaces through `last_exit_code` / `last_result` and the doctor's "last start exited N" note.

### 12. Verification on the Ubuntu VM (plan rule 3; never on the host or fleet)

Switch `Ubuntu 26.04 ARM64 Fresh` to its single snapshot (`prlctl snapshot-switch`), never delete/retake it, shut it down when done. Install the PR build of `rk` (V1's harness notes: snapshot has no sshd; `parallels` password aging must be reset via `chage`; use a throwaway key). Checks:

1. `rk daemon autostart on` over non-interactive ssh with lingering off → unprivileged enable-linger succeeds, `Linger=yes`, `status` → `on (boot)`.
2. **U12 check**: on the fresh one-liner install (bash, no brew in `~/.profile`), `on` exits non-zero naming `~/.profile` and leaves nothing installed. Then append `eval "$(/home/linuxbrew/.linuxbrew/bin/brew shellenv)"` to `~/.profile` and re-run `on` → succeeds.
3. Real reboot, nobody logged in → daemon up (:6123 listening, `tmux -L rk-daemon` running), checked as root via `prlctl exec`.
4. **No-TTY failure path**: make unprivileged enable-linger fail (e.g. a VM-only polkit rule denying `org.freedesktop.login1.set-self-linger`) with sudo needing a password, lingering off → over non-interactive ssh `on` exits non-zero, names the reason and `sudo loginctl enable-linger <user>`, and leaves no unit file and nothing enabled.
5. `off` → unit gone, `Linger` still `yes`.

Results go in the PR body.

## Affected Memory

- `run-kit/daemon-autostart`: (modify) rewrite — `on` enables lingering (unprivileged → sudo TTY → `sudo -n`, rollback on failure), new summary vocabulary, macOS `login only (not boot)`, recover-page "Start at boot" Linux-only; reversed decision ("`on` never enables lingering") recorded under Design Decisions with V1 evidence; update the "Host health autostart is read-only" and "Desktop recover Start carries an explicit autostart opt-in" entries
- `run-kit/daemon-lifecycle`: (modify) "Boot and reboot" paragraph — remove "`on` never enables lingering" and the `on (login only …)` text
- `run-kit/api-and-sockets`: (modify) `/api/daemon/autostart` row's `summary` enum
- `run-kit/ui/sidebar`: (modify) HexoKit system card autostart row — summary values and the off-prefix remediation rule
- `run-kit/desktop-shell`: (modify) Local Daemon Control — "Start at boot" checkbox, Linux-only, dialog text
- `run-kit/architecture/cli`: (modify) `doctor` daemon autostart row notes, if it lists summaries

## Impact

- **Go backend**: `internal/daemon/autostart/{autostart,systemd,launchd}.go` + tests; `cmd/rk/daemon_autostart.go` + test; `cmd/rk/doctor.go` + test; `api/autostart_test.go` (handler likely unchanged). New subprocesses: `loginctl enable-linger`, `sudo [-n] loginctl enable-linger` — all through the backend's `run` seam so tests never touch a real loginctl/sudo; the sudo-with-TTY path needs a seam that attaches the terminal (stdin/stdout/stderr) and a longer timeout.
- **Frontend**: `system-card.tsx` + unit/e2e/demo specs (web UI text changes → web evidence too, desktop + mobile, alongside the required shell recording).
- **Desktop shell**: `main.ts`, `welcome/welcome.html`, possibly `welcome/welcome.ts` tests, `tests/demo/dead-host-recovery.demo.ts`.
- **Docs/specs**: `docs/site/install.md`, `docs/site/skill.md`, `app/backend/cmd/rk/skill/skill.md`, `docs/specs/api.md`.
- **Behavior contract change**: `autostart on` can now prompt for sudo and can fail where it used to succeed; summary strings change (any script grepping `on (login` breaks). Fleet machines already have `Linger=yes` (V1) so they read `on (boot)` unchanged.
- **Security**: invoking `sudo` from rk is new. Argv-only, fixed command (`loginctl enable-linger <user>`), user from `user.Current()`, never a shell string; `sudo -n` when there is no TTY so nothing can hang waiting for a password.

## Open Questions

- None blocking. Debian 12 (systemd 252) polkit behavior for `set-self-linger` is untested (V1); the sudo fallback covers a stricter policy.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Scope is the H4 Brief only; plan Decisions table and Rules are binding and not reopened | User instruction + plan header "do not reopen at intake" | S:95 R:80 A:95 D:95 |
| 2 | Certain | Linux `on` enables lingering: unprivileged `loginctl enable-linger` first, then `sudo` with TTY / `sudo -n` without; no `--boot` flag | Plan Decisions "Linux privilege"; V1 U13/U14 confirm unprivileged works on Ubuntu 26.04 | S:95 R:70 A:95 D:95 |
| 3 | Certain | If lingering can't be enabled: disable + remove the unit, exit non-zero, name the reason and `sudo loginctl enable-linger <user>` | Plan Decisions "Linux failure" + H4 brief | S:95 R:70 A:90 D:90 |
| 4 | Certain | `off` disables/removes the unit and leaves lingering untouched | H4 brief: other services may rely on lingering | S:95 R:85 A:95 D:95 |
| 5 | Certain | macOS `on` unchanged; status/doctor/API/Host card report `login only (not boot)` | Plan Decisions "macOS until the spike lands" | S:95 R:85 A:95 D:95 |
| 6 | Certain | Recover checkbox renamed "Start at boot", shown only on Linux (`canAutostart` = linux) | Plan Decisions "Desktop recover page" | S:95 R:85 A:95 D:95 |
| 7 | Certain | Never run autostart/linger/reboot on host or fleet; verify only on the Ubuntu VM from its snapshot, including a real reboot and the no-TTY failure path | Plan Rules 3–4 + H4 brief | S:95 R:40 A:95 D:95 |
| 8 | Certain | PR carries a shell recording of the recover page via `just demo` | Plan rule 7 + Constitution § PR Evidence (app/desktop/src touched) | S:90 R:85 A:95 D:90 |
| 9 | Confident | Linux non-on summaries are `off (lingering is off)`, `off (lingering unknown)`, `off (registered but disabled)`, plain `off`; on is `on (boot)` | Plan says "Otherwise off, with the reason"; exact strings unspecified — an `off` prefix keeps prefix-matching consumers simple | S:60 R:75 A:70 D:60 |
| 10 | Confident | Host card appends ` — rk daemon autostart on` to every `off…` summary (not just plain `off`) | Re-running `on` is now the fix for every off reason; mirrors the existing off-hint pattern | S:55 R:85 A:70 D:65 |
| 11 | Confident | Lingering is ensured after unit install+enable (brief's order), with rollback, rather than lingering-first | H4 brief lists that order explicitly | S:75 R:80 A:75 D:70 |
| 12 | Confident | A rollback removes a pre-existing login-only unit too | "Nothing is left installed"; a login-only registration is what the decision calls dishonest | S:60 R:70 A:70 D:65 |
| 13 | Confident | sudo with TTY runs with the terminal attached and a ~2 min timeout; `sudo -n` and unprivileged attempts use short timeouts; `Linger` re-read after each attempt | Constitution § Process Execution demands a timeout; a password prompt needs a human-scale one | S:55 R:85 A:75 D:70 |
| 14 | Confident | Doctor: every `off…` summary notes `enable with 'rk daemon autostart on'`; `login only (not boot)` notes `details: 'rk daemon autostart status'` | Extends the existing autostartCheck pattern | S:60 R:90 A:80 D:75 |
| 15 | Confident | Web evidence (desktop + mobile) of the Host card row is also captured, besides the shell recording | Constitution § PR Evidence: UI-visible text changes need web evidence; plan rule 7 names only the shell recording | S:50 R:85 A:75 D:70 |
| 16 | Certain | Linux `on` probes `<login shell> -lc 'command -v tmux'` before installing anything and fails (nothing installed, non-zero, names the profile file) when tmux doesn't resolve | Asked — user chose "Fail" over warn-only or out-of-scope (V1 U12/U16) | S:90 R:70 A:90 D:90 |
| 17 | Confident | The tmux probe runs with a clean minimal env (systemd default user PATH, HOME/USER/LOGNAME/SHELL), ~30 s timeout, Linux only, not re-run by `status` | rk's own PATH would make the probe pass falsely; macOS `on` is fixed "as today" by the Decisions table | S:60 R:80 A:75 D:65 |

17 assumptions (9 certain, 8 confident, 0 tentative, 0 unresolved).
