# macOS Boot-Time Autostart Spike

> Step H5 of [the install and autostart plan](../../fab/plans/sahil/26-12-02-install-and-autostart-fixes.md).
> Run 2026-12-02 in the `macOS` Parallels VM (macOS 27.2.1, build 26B131, Apple silicon guest) against
> hexokit v3.24.2 installed by the post-S1 one-liner. Question: can a LaunchDaemon start the daemon at
> boot with nobody logged in, and should `rk daemon autostart on` use one on macOS?

**Answer: keep macOS at `login only (not boot)` and document auto-login as the workaround.** A
LaunchDaemon with `UserName` does start the daemon at boot, with a correct environment. But the daemon
and every agent it starts can never read the user's login keychain, not even after the user logs in. So
`gh` and keychain-backed agent logins fail silently on every boot. On FileVault Macs, Apple documents
that nothing runs before someone unlocks the disk, and the unlock logs that person in anyway.

---

## Setup

- **Starting state (Rule 3 deviation, approved by the user).** The VM was **not** switched to snapshot
  `64cc4d63`. It started in the state V1 left it: CLT 27.2.0 installed by hand, the full post-S1 toolkit
  in `/opt/homebrew` (hexokit 3.24.2, tmux 3.8), sshd, a throwaway key and VM-only passwordless sudo for
  `parallels`. Switching back would have erased CLT, whose in-VM download takes about 80 minutes (V1 M2).
  The snapshot itself was not touched. Before any check ran, V1's leftover LaunchAgent for `parallels`
  was removed with `rk daemon autostart off`.
- **Throwaway test user.** `parallels`' password is unknown, and resetting it would leave its login
  keychain encrypted with the old password. So every check ran as a new admin user, `hkspike` (UID 502,
  shell `/bin/zsh`, throwaway password), created with `sysadminctl -addUser`. Its `~/.zprofile` carries
  the same `brew shellenv` block the installer wrote for `parallels`.
- **Foreign brew prefix.** `/opt/homebrew` belongs to `parallels`. `hkspike` only reads and executes it.
  No check depended on writing to the prefix, so this made no difference to any result.
- **Dummy credentials only.** The keychain checks used a generic-password item
  (`-s hexokit-spike -w dummy-spike-secret`) and a dummy `gh` token stored the way `gh` stores one on
  macOS: a `gh:github.com` keychain item plus `users:` in `~/.config/gh/hosts.yml`. A dummy token can't
  go through `gh auth login --with-token`, because gh checks the token against the GitHub API before
  storing it. `gh auth token`, which reads the keychain and never touches the network, is the probe. No
  real credential entered the VM. No agent CLI (Claude Code, Codex) is installed in the VM.
- **FileVault** was off and stayed off (see F1).
- **Probe.** Each "pane" check ran a script in a new session of the daemon's own tmux server
  (`tmux -L rk-daemon new-session -d …`), so the probe is a child of that server and inherits its
  security session, exactly like an agent the daemon spawns.

## Results

V1 already covered three macOS rows, which were not re-run. M5: `rk`, `shll`, `wt`, `fab` and `tmux`
resolve in interactive and non-interactive zsh login shells. M7: `autostart on` reports `on (login)` for
the LaunchAgent. M8: after a reboot with no auto-login, no daemon runs and the `gui/501` domain doesn't
exist.

| # | Check | What ran | What was seen | Verdict |
|---|---|---|---|---|
| D0 | Login keychain in an ssh session | As `hkspike`, logged in at the console, over ssh: `security show-keychain-info`, then `unlock-keychain` | Every new ssh session sees the login keychain **locked** ("User interaction is not allowed", rc 36). After `unlock-keychain` the item reads, and so does `gh auth token`. The next ssh session sees it locked again | The keychain unlock state belongs to a security session, not to the user. A GUI login does not unlock it for other sessions |
| D1 (V1 M9) | LaunchAgent with auto-login | `rk daemon autostart on` as `hkspike`, auto-login set for `hkspike`, reboot | Auto-login at 14:44. Job `gui/502/ai.shll.hexokit.daemon` ran once, last exit 0. tmux server and `hexokit serve` run as `hkspike`, the server reparented to PID 1. :6123 listening, `Autostart: on (login)`, `Last: exit 0 (success)`. Pane probe: the dummy item and the `gh` token both read (rc 0), all tools resolve, `rk doctor` rc 0 | **Pass.** Auto-login plus today's LaunchAgent gives a daemon whose agents can use the keychain |
| D2 | LaunchDaemon, reboot, nobody logged in | The plist below in `/Library/LaunchDaemons` (`root:wheel 0644`), auto-login off, `shutdown -r now`, checks over ssh as `parallels` only | 33 s after boot: `who` empty, `/dev/console` owned by root, login window on screen (screenshot), no `gui/502` domain. `launchctl print system/ai.shll.hexokit.daemon`: `domain = system`, `username = hkspike`, `runs = 1`, `last exit code = 0`, `job state = exited`. Log: `run-kit daemon started`. `/api/health` returns 200 | **Pass.** The daemon starts at boot with nobody logged in |
| D3 | Process identity | `ps -o user,pid,ppid,lstart` | `tmux -L rk-daemon` (PID 373, parent 1), `hexokit serve` (374, parent 373) and code-server all run as `hkspike`, started 14:48:22. The job's shell has exited | Pass. Same shape as the LaunchAgent: `AbandonProcessGroup` keeps the server alive after the job exits |
| D4 | Environment vs a login start | `tmux -L rk-daemon show-environment -g`, D2 compared with D1 | Identical except that **`SSH_AUTH_SOCK` is missing** at boot (launchd's per-session agent socket). `HOME=/Users/hkspike`, `USER`, `LOGNAME`, `SHELL=/bin/zsh`, `TMPDIR` (the user's `/var/folders/…`), `LANG=C.UTF-8`, and `PATH` with `/opt/homebrew/bin` from `~/.zprofile` all match. Socket `/private/tmp/tmux-502/rk-daemon` either way | Pass. `UserName` makes launchd set the user's `HOME`/`USER`/`TMPDIR`, and `zsh -lc` loads brew. D1 matched an interactive start in A5, so D2 does too, except for ssh-agent |
| D5 | Keychain before any GUI login | Pane probe in the boot-started server | `launchctl managername` = `Background`. `security default-keychain` and `list-keychains` = **`/Library/Keychains/System.keychain` only**. Login keychain: "User interaction is not allowed" (rc 36). Dummy item: "could not be found" (rc 44). `gh auth token`: "no oauth token found for github.com" (rc 1) | **Fail.** The boot-started daemon's panes have no login keychain at all |
| D6 | Keychain after a later GUI login | The user logs in at the login window (password typed through Parallels key events) at 14:49. The daemon from D2 keeps running. Probe again | `/dev/console` = `hkspike`, Finder and Dock running, `gui/502` exists. In the boot-started server's panes, everything is the same as D5: System keychain only, rc 36 / 44 / 1 | **Fail.** A GUI login never fixes a daemon started at boot. Only a restart inside the user's session would, and `--if-not-running` makes the LaunchAgent path a no-op while the boot daemon is up |
| D7 | Tools and doctor at boot | Pane probe | `brew`, `tmux`, `gh`, `rk`, `hexokit` resolve from `/opt/homebrew/bin`. `rk doctor` rc 0 (no FAIL or WARN rows) | Pass for PATH and Homebrew. No agent CLI was installed, so agent logins were not exercised directly. D5 covers their keychain path |
| D8 | Credential fallbacks | Pane in the boot-started server | `GH_TOKEN=… gh auth token` works. A token in `hosts.yml` (what `gh auth login --insecure-storage` writes) works. `security unlock-keychain -p <pw>` inside the pane unlocks the keychain and an explicit-path read works, but `gh` still finds no token even after `list-keychains -d user -s` | Plain-text tokens work. Keychain unlocking needs the password in plain text and still doesn't fix `gh`. Every fallback moves secrets out of the keychain |
| D9 | What installing needs | As `hkspike` (an admin, but sudo needs a password) and then as root | No root: `sudo -n` says "a password is required". `cp` into `/Library/LaunchDaemons` gets "Permission denied". `launchctl bootstrap system` fails with `Bootstrap failed: 5: Input/output error`. Root with the plist owned `parallels:staff 0664`: also error 5. Root with `root:wheel 0644`: rc 0, and the job runs at once (`RunAtLoad`); with the daemon already up it logs `run-kit daemon already running`, exit 0 | Install = root, a `root:wheel 0644` plist, `launchctl bootstrap system`. From the CLI that's a `sudo` prompt, and with no TTY a clear `sudo -n` failure |
| D9b | Background Task Management | `sfltool dumpbtm` | Listed as a **legacy daemon named `zsh`**, developer "Unknown Developer", `Disposition: [enabled, allowed, not notified]`. No "Background Items Added" banner appeared at the GUI login, and the disposition still read "not notified" afterwards | Login Items would show the entry as "zsh" from an unknown developer. `AssociatedBundleIdentifiers` only fixes that for a Team-ID-signed app (see Install path) |
| D10 | Admin prompt from a GUI process, no TTY | From the GUI session: `osascript -e 'do shell script "…" with administrator privileges with prompt "…"'` | The standard admin dialog appeared (screenshot): **"Allow administrator access for a script started by "sudo"?"**, with **"Apple could not verify this script is free of malware that may harm your Mac or compromise your privacy."** The custom `with prompt` text was not shown. After the password, the script ran as uid 0 | The desktop app *can* install the plist this way, but macOS 27 frames it as an unverified script asking for admin rights. "sudo" was the test harness's parent; from the app the dialog would name the app |
| D11 | `off` | `launchctl bootout system/ai.shll.hexokit.daemon`, delete the plist | bootout rc 0, `print` then rc 113 (gone). The boot-started daemon kept running, health 200 | Pass. Same "off never stops the daemon" contract as the LaunchAgent |
| F1 | FileVault | `fdesetup enable -inputplist` over ssh as root, then Apple documentation | **Not run in the VM.** `Error: FileVault can not be enabled due to privilege protections` (rc 31) over ssh. Enabling it through System Settings with synthetic keystrokes wasn't cheap, so the row is cited, not tested. What Apple documents: "After a user turns on FileVault on a Mac, their credentials are required during the boot process", and the data volume (which holds `/Library/LaunchDaemons` and the user's Homebrew) "remains protected by encryption" ([Platform Security: Volume encryption with FileVault](https://support.apple.com/guide/security/volume-encryption-with-filevault-sec4c6dc1b6e/web), [Intro to FileVault](https://support.apple.com/guide/deployment/intro-to-filevault-dep82064ec40/web)). "When FileVault is turned on, automatic login is disabled" ([Mac User Guide](https://support.apple.com/guide/mac-help/a-login-window-start-mac-mchlp1158/mac), [HT 102316](https://support.apple.com/en-us/102316)). After the disk is unlocked, the user who unlocked it is logged in automatically unless `DisableFDEAutoLogin` is set ([HT 102001](https://support.apple.com/en-us/102001)). Two ways past the unlock prompt: `fdesetup authrestart` unlocks one restart (`man fdesetup`: "upon successful unlock, the unlock key will be removed"), and macOS 26+ on Apple silicon "can be unlocked over ssh after a restart if Remote Login is turned on" ([Intro to FileVault](https://support.apple.com/guide/deployment/intro-to-filevault-dep82064ec40/web)). A developer forum report agrees that LaunchDaemons start only after the unlock ([forum 724955](https://developer.apple.com/forums/thread/724955)) | On FileVault Macs, nothing on the data volume runs until someone unlocks the disk, and a normal unlock also logs that user in, which runs today's LaunchAgent. "Boot with nobody logged in" exists only after `authrestart` or an SSH unlock |

**Harness notes (not findings).** `sysadminctl -autologin set` over ssh failed with
`SACSetAutoLoginPassword error:22`, so auto-login was set by writing `/etc/kcpassword` and
`autoLoginUser` directly. After the first reboot the host couldn't reach the VM for about 16 minutes. The
host's load average was above 300, caused by orphaned test shells from other sessions (backlog `[hak2]`).
`prlctl reset` isn't supported for macOS guests on Apple silicon. `prlctl capture` failed with
`PRL_ERR_IO_STOPPED` until the host load dropped.

## Candidate LaunchDaemon (worked, D2)

`/Library/LaunchDaemons/ai.shll.hexokit.daemon.plist`, `root:wheel 0644`. It's today's generated
LaunchAgent plus `UserName` and `GroupName`. No `EnvironmentVariables`, `InitGroups` or `SessionCreate`
variant was needed.

```xml
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<!-- H5 spike: LaunchDaemon candidate (not managed by rk) -->
<plist version="1.0">
<dict>
  <key>Label</key>
  <string>ai.shll.hexokit.daemon</string>
  <key>UserName</key>
  <string>hkspike</string>
  <key>GroupName</key>
  <string>staff</string>
  <key>ProgramArguments</key>
  <array>
    <string>/bin/zsh</string>
    <string>-lc</string>
    <string>exec env -u &#39;XPC_SERVICE_NAME&#39; -u &#39;XPC_FLAGS&#39; -u &#39;OSLogRateLimit&#39; &#39;/opt/homebrew/bin/hexokit&#39; daemon start --if-not-running</string>
  </array>
  <key>RunAtLoad</key>
  <true/>
  <key>AbandonProcessGroup</key>
  <true/>
  <key>StandardOutPath</key>
  <string>/Users/hkspike/.local/state/hexokit/logs/autostart.log</string>
  <key>StandardErrorPath</key>
  <string>/Users/hkspike/.local/state/hexokit/logs/autostart.log</string>
</dict>
</plist>
```

## Install path

- **CLI:** `sudo` to write the plist as `root:wheel 0644` and run `launchctl bootstrap system <plist>`.
  `off` is `sudo launchctl bootout system/<label>` and deletes the file. Without a TTY, `sudo -n` fails
  with "a password is required". That's the same shape as H4's Linux `sudo loginctl enable-linger`
  fallback.
- **Desktop app (no TTY):** `osascript … with administrator privileges` works (D10), but the dialog warns
  that Apple can't verify the script is free of malware, and the app can't set the wording.
  `SMAppService.daemon(plistName:)` (macOS 13+) is Apple's supported route. Its plist must live in the
  calling app's `Contents/Library/LaunchDaemons` and name its program with a bundle-relative
  `BundleProgram`. An admin approves it in System Settings > Login Items before launchd bootstraps it,
  and it then runs on every boot ([register()](https://developer.apple.com/documentation/servicemanagement/smappservice/register()),
  [updating helper executables](https://developer.apple.com/documentation/servicemanagement/updating-helper-executables-from-earlier-versions-of-macos)).
  The HexoKit desktop app is ad-hoc signed only (`identity: null`, no Developer ID, no notarization;
  `app/desktop/electron-builder.yml`), and `rk` lives in Homebrew, not in the app bundle. Using
  SMAppService would need a Team-ID-signed app shipping a wrapper `BundleProgram`. That wasn't built or
  tested here. Apple ties legacy-plist attribution (`AssociatedBundleIdentifiers`) to a matching Team ID
  too.

## Recommendation

**Keep macOS at `login only (not boot)` and document auto-login as the workaround.** Don't ship a
LaunchDaemon.

The intake's ship rule needs D2–D4 and D7 to pass (they do), **and** a keychain story users can live
with, **and** an acceptable install path. The last two fail:

1. **The keychain is gone for the daemon's whole lifetime (D5, D6).** A daemon started by launchd in the
   system domain sits in a `Background` security session. Its search list is the System keychain only.
   A later GUI login doesn't change that, and `--if-not-running` stops the login-time path from
   replacing it. Every agent it spawns inherits this: `gh` loses its token, and any CLI that keeps its
   login in the macOS keychain (Claude Code does on macOS) loses that too. The workarounds (D8) move
   secrets into plain-text files or environment variables, which is a bigger change than autostart
   should impose. And because it fails silently (the daemon is "up", the agents just can't
   authenticate), it's worse than a daemon that clearly isn't running.
2. **The install path is heavy for what it buys (D9, D9b, D10).** Root on the CLI. From the desktop app,
   either a "could not verify … free of malware" admin dialog, or SMAppService, which needs signing work
   the app doesn't have. Login Items would list it as "zsh" from "Unknown Developer".
3. **On FileVault Macs the gain mostly disappears (F1).** Apple documents that credentials are needed
   during boot and that a normal unlock logs that user in. So nothing runs before the unlock, and after
   it today's LaunchAgent starts anyway. "Boot with nobody logged in" only happens after
   `fdesetup authrestart` or an SSH unlock (macOS 26+).

Auto-login (D1) gives a daemon whose agents have the keychain, with no new install path. Its limit:
macOS disables automatic login while FileVault is on (F1). That's worth one sentence in the docs. On a
FileVault Mac, whoever unlocks the disk at boot is logged in automatically (Apple HT 102001), which
starts today's LaunchAgent.

The workaround docs go in `docs/site/install.md` § Start at boot or login. The steps are System Settings
> Users & Groups > "Automatically log in as", plus the FileVault caveat. Writing them is a follow-up, not
part of H5.

If boot start becomes a hard requirement later, the plist above works as is. The blocker to solve first
is credentials (agents that don't depend on the login keychain), not launchd.

## What this means for later steps

1. **H4 / macOS status:** `login only (not boot)` is the permanent macOS answer, not a stopgap. The
   desktop recover page's "Start at boot" checkbox stays hidden on macOS.
2. **Docs follow-up:** add the auto-login workaround and the FileVault caveat to `docs/site/install.md`
   § Start at boot or login. A boot-time LaunchDaemon is not planned.
3. **Z1 / `hexokit_todo.md` item 13 (macOS half):** resolved as "won't do: documented workaround", once
   the docs follow-up lands.
4. **Memory:** `run-kit/daemon-autostart` § macOS now states the tested reason (a `UserName` daemon runs
   as the user but has no login keychain), not "would run as root".
