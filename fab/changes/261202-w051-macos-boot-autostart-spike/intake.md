# Intake: macOS Boot-Time Autostart Spike (H5)

**Change**: 261202-w051-macos-boot-autostart-spike
**Created**: 2026-12-02

## Origin

> Execute step H5 (Spike: boot-time autostart on macOS (LaunchDaemon)) of the plan at /Users/sahil/code/sahil87/hexokit/fab/plans/sahil/26-12-02-install-and-autostart-fixes.md. Read the whole plan first (Decisions and Rules bind you), then implement only the H5 Brief.

`/fab-new`, dispatched by the operator into worktree `iaf-h5`. V1 has since merged to `main` (#1220, `257a1c98`). The branch was moved onto `origin/main` and the operator's cherry-pick of V1 was dropped, so the plan's `## Verification results (V1)` section on `main` is the one in force. After the intake was first written, the user answered two questions (see § VM handling): **keep the macOS VM in the state V1 left it** rather than switching to the snapshot, and **use a throwaway VM user** for the GUI-login checks.

The plan's **Decisions** table and **Rules** bind this change and are not reopened. The ones that matter here:

- **"autostart on" means the daemon starts at system boot**, on every platform. Login-only never counts as on.
- **macOS until this spike lands:** `on` keeps installing the LaunchAgent, and `status`, doctor, the API and the Host card say `login only (not boot)` (H4 does that, not H5).
- **Desktop recover page:** the "Start at boot" checkbox is hidden on macOS **until H5's result ships**. So H5's recommendation decides whether macOS ever gets it.
- **Rule 3:** one agent per VM at a time. The macOS VM goes V1 → H5. H5 never deletes or retakes the snapshot, and shuts the VM down when done. **The user approved one deviation:** H5 doesn't switch to the snapshot first (see § VM handling).
- **Rule 4:** never run `rk daemon autostart on|off`, `launchctl bootstrap` or a reboot on the host (this Mac mini) or on a fleet machine. Everything runs inside the `macOS` Parallels VM.
- **Rule 6:** update the memory and spec files this step touches, in the same change.
- **Rule 7:** docs-only steps say `No recording: <reason>`.

The H5 brief, verbatim:

> Spike only, run in the macOS VM. Output: a short findings doc (`docs/wiki/macos-boot-autostart-spike.md`) plus a recommendation, in a docs PR.
>
> - Does a LaunchDaemon in `/Library/LaunchDaemons` with `UserName=<user>` start `rk daemon start` at boot with nobody logged in?
> - Can that daemon, and the agents it spawns, reach what they need without a GUI session: the `gh` token in the login keychain, the user's PATH and Homebrew, tmux?
> - What does installing it need (root, an admin prompt, `launchctl bootstrap system`), and can the desktop app request it?
> - Recommend one of: ship a LaunchDaemon (with its install path), or keep macOS at `login only (not boot)` and document auto-login as the workaround.

## Why

1. **Problem.** The plan redefines `rk daemon autostart on` as "starts at system boot". On macOS today `on` writes a per-user **LaunchAgent** (`~/Library/LaunchAgents/ai.shll.hexokit.daemon.plist`, domain `gui/<uid>`), which only runs once someone logs in to the GUI. A headless Mac (a Mac mini in a closet, a cloud Mac, the user's own host) that reboots and sits at the login window has no daemon, so no operator, no cron and no remote dashboard until someone logs in physically or over screen sharing. H4 makes the status honest (`login only (not boot)`) but doesn't fix it.
2. **What's unknown.** The original autostart plan (`fab/plans/sahil/26-11-11-rk-daemon-autostart.md`, Decisions: "A boot-time job on macOS (LaunchDaemon) runs as root") and the current memory (`docs/memory/run-kit/daemon-autostart.md` § macOS: "a boot-time LaunchDaemon would run as root") dismissed LaunchDaemons without testing the `UserName` key, which runs a system-domain job as a named user. Whether that job gives rk a working environment is the open question. The likely blockers are:
   - **The login keychain.** It is locked until the user logs in to the GUI, and a system-domain process may not be able to reach it even after the user logs in, because it runs in a different security/audit session. `gh` on macOS stores its token in the keychain by default, and Claude Code stores its OAuth credentials there too. If those reads fail, agents the daemon spawns can't authenticate.
   - **Environment.** LaunchDaemons get a minimal environment (no `HOME` unless `UserName` sets it, a bare `PATH`). The existing start script runs `<login shell> -lc …`, which should pick up `~/.zprofile` (`brew shellenv`), but that is unverified in the system domain.
   - **Install privilege.** `/Library/LaunchDaemons` is root-owned, so installing needs root or an admin prompt. That's a new UX for `rk daemon autostart on` and for the desktop recover page, which has no TTY.
   - **FileVault.** On a FileVault-enabled Mac, a cold boot stops at pre-boot authentication until a user unlocks the disk. So "boot with nobody logged in" may not happen on most real Macs.
3. **Why a spike, not code.** If the keychain or FileVault answer is "no", a LaunchDaemon buys little and costs a root install path. The spike decides that before anyone writes a backend. Its output feeds a later implementation change (if recommended) and Z1, which updates `hexokit_todo.md` item 13's macOS half.

## What Changes

H5 is a **throwaway experiment whose deliverable is a findings doc with a recommendation**. No Go code, no CLI surface, no change under `app/`. The experiment's plists, scripts and test users exist only inside the VM.

### Deliverable: `docs/wiki/macos-boot-autostart-spike.md`

A short markdown doc in the style of the existing `docs/wiki/competitive-landscape.md` (H1 title, a blockquote header saying when, where and against which hexokit version it ran, then sections). Contents:

1. **Setup.** VM name `macOS`, macOS version, the state it started from (V1's post-M8 state, **not** snapshot `64cc4d63`, a Rule 3 deviation the user approved, stated plainly), how rk/tmux/Homebrew got there (V1 M3: the post-S1 one-liner with CLT 27.2.0 installed by hand), FileVault state, hexokit version, and the throwaway test user.
2. **Results table**, one row per check: `# | Check | What ran | What was seen | Verdict`, matching the V1 tables in the plan (`M1`…`M4` style IDs; use `D1`… for this spike).
3. **The candidate plist, verbatim** (the one that worked, or the best attempt).
4. **Install path**: exactly what installing needs, and whether the desktop app can trigger it.
5. **Recommendation**: one of the two options in the brief, with the reason, and if "ship", the install path and what the implementation change must cover.
6. **What this means for later steps** (H4's macOS status text, the recover-page checkbox, Z1/`hexokit_todo.md` item 13).

### Candidate LaunchDaemon

Start from the shipped LaunchAgent (`internal/daemon/autostart/launchd.go`), moved to the system domain:

```xml
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>Label</key><string>ai.shll.hexokit.daemon</string>
  <key>UserName</key><string>USER</string>
  <key>GroupName</key><string>staff</string>
  <key>ProgramArguments</key>
  <array>
    <string>/bin/zsh</string>
    <string>-lc</string>
    <string>exec env -u XPC_SERVICE_NAME -u XPC_FLAGS -u OSLogRateLimit '/opt/homebrew/bin/rk' daemon start --if-not-running</string>
  </array>
  <key>RunAtLoad</key><true/>
  <key>AbandonProcessGroup</key><true/>
  <key>StandardOutPath</key><string>/Users/USER/.local/state/hexokit/logs/autostart.log</string>
  <key>StandardErrorPath</key><string>/Users/USER/.local/state/hexokit/logs/autostart.log</string>
</dict>
</plist>
```

Installed as `/Library/LaunchDaemons/ai.shll.hexokit.daemon.plist`, `root:wheel`, mode `0644` (launchd refuses group- or world-writable daemon plists), loaded with `sudo launchctl bootstrap system <plist>`. Variants to try if the first fails: adding `EnvironmentVariables` `HOME`/`USER`, `InitGroups`, and `SessionCreate`. Check the real logs dir with `rk` (`apphome.LogsDir()`) rather than assuming the path above.

### Checks (in order)

**Baseline (already settled by V1, not re-run):** M5 (`rk`/`shll`/`wt`/`fab`/`tmux` resolve in interactive and non-interactive zsh login shells) passed. M7 (`autostart on` reports `on (login)` for the LaunchAgent) and M8 (reboot without auto-login: login window, `0 users`, no daemon, no `gui/501` domain) are done. Cite them; don't repeat them.

- **D1 / V1 M9 (the one open baseline row):** today's LaunchAgent with **auto-login on**, run as the throwaway user (`rk daemon autostart on` as that user, **inside the VM**). Reboot → is the daemon up after the automatic login? Then remove that LaunchAgent (`rk daemon autostart off` as that user) and turn auto-login off again before D2.

**Question 1: boot start with nobody logged in.**

- **D2:** install the candidate LaunchDaemon, disable auto-login, reboot. Over ssh, without logging in to the GUI (an ssh login is not a GUI session, but check `who`/`last` and record it): is `tmux -L rk-daemon` running as the user, is `:6123` listening, what does the job's log say, and what does `launchctl print system/ai.shll.hexokit.daemon` report (last exit code, state)?
- **D3:** process identity. `ps -o user,pid,ppid,command` for the tmux server and `hexokit serve`. Do they run as the user, reparented to launchd, with the job exited?
- **D4:** environment. Diff `tmux -L rk-daemon show-environment -g` from the boot start against a manual `rk daemon start` from an interactive login shell (V1/A5 did the same comparison for the LaunchAgent). Cover `HOME`, `USER`, `PATH` (does `/opt/homebrew/bin` appear via `~/.zprofile`?), `TMPDIR`, `SSH_AUTH_SOCK`, `LANG`, and the tmux socket path (`/private/tmp/tmux-<uid>/`), which must match what an interactive `rk` later uses.

**Question 2: what the daemon and its agents can reach without a GUI session.**

- **D5:** keychain. In a GUI session, put a dummy secret in the login keychain (`security add-generic-password -s hexokit-spike -a spike -w dummy`) and give `gh` a dummy token (`echo dummy | gh auth login --with-token`, which stores it in the keychain). **Never put a real credential in the VM.** Then reboot with nobody logged in. From a pane inside the boot-started tmux server, run `security find-generic-password -s hexokit-spike -w` and `gh auth status` (a dummy token reads as invalid, which proves it was read. "No token" or a keychain error proves it wasn't). Also record `security list-keychains` and `security show-keychain-info ~/Library/Keychains/login.keychain-db`.
- **D6:** same reads **after** the user then logs in to the GUI (keychain unlocked in the user's session). Does a pane in the system-domain-started tmux server now see it? A "no" here means agents started at boot can never use keychain credentials until the daemon restarts in the user's session.
- **D7:** a pane in the boot-started server resolves `brew`, `tmux`, `gh`, `rk`, and whatever agent CLI is installed (`command -v`). Does `rk doctor` pass?
- **D8:** if the dummy-keychain read fails, check the obvious fallbacks and record them, without implementing them: `gh auth login --insecure-storage` (token in `~/.config/gh/hosts.yml`), `GH_TOKEN` in `~/.zprofile`, `security unlock-keychain` from the login profile (and why that's a bad idea: a password in a dotfile).

**Question 3: what installing needs.**

- **D9:** record what each step needs: writing `/Library/LaunchDaemons` (root), `chown root:wheel`, `launchctl bootstrap system` (root), whether macOS 13+ Background Task Management shows a "Background Items Added" notification and a Login Items entry for it, and what `sudo` asks for over ssh with no TTY (`sudo -n` failure text).
- **D10:** from the GUI, without a TTY: does `osascript -e 'do shell script "…" with administrator privileges'` show the admin password prompt and install the plist? This is the path the Electron recover page could use (it has no TTY). Note `SMAppService.daemon(plistName:)` (macOS 13+, plist bundled inside the signed app at `Contents/Library/LaunchDaemons`, user approves in System Settings > Login Items) as the Apple-sanctioned alternative. Check from Apple's docs whether it needs a signed, notarized app, and say whether the desktop app could use it. Don't build it.
- **D11:** `off`: `sudo launchctl bootout system/ai.shll.hexokit.daemon` plus deleting the plist leaves a running daemon untouched (matches the LaunchAgent's `off` contract).

**FileVault (document, test only if cheap).** V1 recorded FileVault off in this VM. Find out from Apple's docs (and test if enabling FileVault in the VM is quick) whether a FileVault Mac, after a cold boot, runs LaunchDaemons before anyone unlocks the disk. Expected: no; the boot stops at pre-boot auth, and `fdesetup authrestart` only covers one planned restart. This decides how much a LaunchDaemon helps on real (FileVault-on) Macs and goes in the recommendation.

### Recommendation rule

- **Ship a LaunchDaemon** only if D2–D4 and D7 pass **and** the keychain story (D5/D6/D8) has a fallback a user can live with, **and** the install path is acceptable from both the CLI (sudo prompt with a TTY, clear `sudo -n` failure without one) and the desktop app (D10). Say what the implementation change must cover: plist install and uninstall, `status` reading `system/` instead of `gui/<uid>`, migrating an existing LaunchAgent, the doctor/API/Host-card text, and the recover-page checkbox.
- **Otherwise keep macOS at `login only (not boot)`** and document the workaround: auto-login (System Settings > Users & Groups > Automatic login, which is unavailable with FileVault on), and say which docs page should carry it (`docs/site/install.md` § Start at boot or login). Writing that docs page is the follow-up's job, not H5's.

### VM handling (Rules 3 and 4)

- **Start from V1's state, not the snapshot (user decision, a Rule 3 deviation).** `prlctl start macOS` with **no** `snapshot-switch`. V1 left the VM with CLT 27.2.0 installed by hand, the full post-S1 toolkit in `/opt/homebrew` (hexokit 3.24.2, tmux 3.8), sshd, a throwaway key and VM-only passwordless sudo for `parallels`. Switching to the snapshot would erase all of that and bring back the slow (about 80 min) CLT download. Never `snapshot-delete` or take a new snapshot. Record the deviation in the doc's Setup section.
- **Clean V1's leftovers first.** V1 M7 ran `rk daemon autostart on` as `parallels`, so `~/Library/LaunchAgents/ai.shll.hexokit.daemon.plist` exists for that user. Run `rk daemon autostart off` as `parallels` inside the VM before anything else, and check that no `ai.shll.hexokit.daemon` plist is left in either user's LaunchAgents or in `/Library/LaunchDaemons`. Otherwise a LaunchAgent and the LaunchDaemon would both start a daemon, both fighting for :6123.
- **One daemon per VM at a time.** Only one user's daemon can bind :6123. Before each reboot, make sure exactly one registration exists (D1: the throwaway user's LaunchAgent; D2 onward: the LaunchDaemon), and stop any other user's daemon.
- **Access.** Use ssh with V1's throwaway key as `parallels` (passwordless sudo). `prlctl exec` runs as root but was intermittent in V1 (`PRL_ERR_IO_STOPPED`), so use it only as a fallback.
- **Throwaway test user (user decision).** `parallels`' password is unknown, and resetting it with `dscl . -passwd` would leave its login keychain encrypted with the old password, which would corrupt the keychain checks. Create a dedicated admin user as root (`sudo sysadminctl -addUser hkspike -password <throwaway> -admin`), log it in to the GUI once so its login keychain exists, and add `eval "$(/opt/homebrew/bin/brew shellenv)"` to its `~/.zprofile` (the line V1 M4 saw the installer write for `parallels`). It runs the toolkit from `parallels`' `/opt/homebrew`, read and execute only. The LaunchDaemon's `UserName`, the auto-login (D1) and the keychain checks (D5/D6) all use this user. Say in the doc that the brew prefix belongs to another user, and whether that made any difference.
- **Auto-login** needs the user's password, which the throwaway user has: `sudo sysadminctl -autologin set -userName hkspike -password <throwaway>` (and `-autologin off` afterwards).
- Use only throwaway keys, passwords and dummy tokens. Never copy the host's or the user's real credentials into the VM.
- End: `prlctl stop macOS`. Never run `rk daemon autostart`, `launchctl` or a reboot on the host.

### Memory touch (Rule 6)

`docs/memory/run-kit/daemon-autostart.md` § macOS says "so `starts_at` is always `login`: a boot-time LaunchDaemon would run as root". The spike tests that claim. Correct that one sentence to match the finding (for example, "a LaunchDaemon can run as the user via `UserName` but [finding]; see `docs/wiki/macos-boot-autostart-spike.md`") and leave the rest of the file alone. H4 is rewriting the same file in parallel, so keep the edit to that sentence to keep the rebase trivial.

## Affected Memory

- `run-kit/daemon-autostart`: (modify) Correct the macOS rationale sentence ("a boot-time LaunchDaemon would run as root") to the spike's finding about `UserName`, and point at the findings doc. No behavior change.

## Impact

- **Files**: new `docs/wiki/macos-boot-autostart-spike.md`. One sentence in `docs/memory/run-kit/daemon-autostart.md`. Nothing under `app/`, `docs/site/` or `docs/specs/`.
- **Consumers**: a possible later implementation change (macOS LaunchDaemon backend), H4's macOS status wording and the recover-page checkbox visibility, and Z1, which uses the recommendation to decide what's left of `hexokit_todo.md` item 13.
- **Risk**: the VM work. Installing a LaunchDaemon or rebooting on the host would break Rule 4. Every privileged command runs through ssh into the VM or `prlctl exec`, never in a local shell. Real credentials must not leak into the VM.
- **Toolkit standards**: `docs/wiki/` is not `docs/site/` or the CLI surface, so the `shll standards` check (Constitution § Toolkit Standards) doesn't apply. Note that in the PR.
- **PR evidence**: `No recording: documentation-only spike findings, no UI or shell behavior change`.
- **Time**: dominated by three or four VM reboots. No CLT download, because V1's state already has CLT and the toolkit.

## Open Questions

- Does enabling FileVault in the VM take minutes or hours? This decides whether the FileVault row is tested or only cited from Apple docs.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | This change covers H5 only, on a branch moved onto `origin/main` (V1 merged in #1220; the cherry-pick was dropped) | User: "implement only the H5 Brief" and "fetch latest"; plan Rules make each step its own change | S:95 R:90 A:95 D:95 |
| 2 | Certain | The plan's Decisions table is not reopened (boot means on; macOS stays `login only (not boot)` until this ships; the recover-page checkbox is hidden on macOS) | Plan: "do not reopen at intake" | S:95 R:70 A:95 D:95 |
| 3 | Certain | The deliverable is `docs/wiki/macos-boot-autostart-spike.md` with a recommendation, shipped in a docs PR; no Go code | H5 brief names the path and says "Spike only" | S:95 R:90 A:95 D:95 |
| 4 | Certain | Every experiment runs inside the `macOS` Parallels VM; nothing on the host or fleet; the VM is shut down at the end and the snapshot is never deleted or retaken | Plan Rules 3 and 4 | S:95 R:30 A:95 D:95 |
| 5 | Certain | Only V1's open row M9 (LaunchAgent with auto-login) runs, as D1; M5, M7 and M8 are cited, not re-run | Merged V1 results: M5/M7/M8 done, item 4 says M9 is "still open for H5/Z1" | S:85 R:85 A:90 D:85 |
| 6 | Certain | GUI, auto-login, keychain and LaunchDaemon `UserName` checks run as a throwaway admin user created as root inside the VM | Asked: user chose a throwaway user over giving `parallels`' password or skipping the GUI checks | S:95 R:90 A:90 D:90 |
| 7 | Confident | Keychain access is tested with a dummy generic-password item and a dummy `gh` token, never real credentials | Proves the read path without putting secrets in a VM; an invalid-token result still proves the keychain read | S:70 R:90 A:85 D:80 |
| 8 | Certain | Start from the state V1 left the VM in (CLT and the post-S1 toolkit installed), without switching to the snapshot, and record it as a Rule 3 deviation; first remove V1's leftover LaunchAgent | Asked: user chose to keep V1's state over switching to the snapshot | S:95 R:80 A:90 D:90 |
| 9 | Confident | The desktop-app install path is assessed (osascript admin prompt tested; SMAppService researched, not built) | Brief asks "can the desktop app request it?"; building SMAppService needs signing work outside a spike | S:70 R:85 A:70 D:70 |
| 10 | Tentative | Memory touch is one sentence in `run-kit/daemon-autostart.md` § macOS, correcting "a boot-time LaunchDaemon would run as root" and pointing at the doc <!-- assumed: Rule 6 is met by correcting the one claim the spike tests; H4 owns the rest of that file --> | Rule 6 wants touched memory updated, H4 rewrites the same file in parallel, and the spike tests exactly that claim | S:50 R:85 A:60 D:50 |
| 11 | Tentative | FileVault behavior is cited from Apple docs and tested in the VM only if enabling it is quick <!-- assumed: FileVault is outside the brief's literal questions but decides the recommendation's value --> | Not in the brief's bullets, but it decides whether boot start is reachable on real Macs | S:40 R:90 A:60 D:55 |
| 12 | Confident | Not a micro change; proceed in fab | Plan Rule 2 mandates `/fab-new` for hexokit steps, and the change touches memory | S:80 R:85 A:90 D:85 |

12 assumptions (7 certain, 3 confident, 2 tentative, 0 unresolved).
