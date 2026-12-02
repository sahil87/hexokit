# Plan: macOS Boot-Time Autostart Spike (H5)

**Change**: 261202-w051-macos-boot-autostart-spike
**Intake**: `intake.md`

## Requirements

### Spike: Findings document

#### R1: Findings doc exists at the brief's path with the required sections
The change SHALL add `docs/wiki/macos-boot-autostart-spike.md` containing, in order: an H1 title and a blockquote header (date, VM, macOS version, hexokit version); a Setup section that states the starting state (V1's post-M8 state, not snapshot `64cc4d63`) as a user-approved Rule 3 deviation and names the throwaway test user and the foreign brew prefix; a results table (`# | Check | What ran | What was seen | Verdict`, rows `D1`…); the candidate LaunchDaemon plist verbatim; an Install path section; a Recommendation; and a "What this means for later steps" section.

- **GIVEN** the spike has run in the VM
- **WHEN** a reader opens `docs/wiki/macos-boot-autostart-spike.md`
- **THEN** every section above is present and every row records what ran, what was seen, and a verdict
- **AND** a check that could not be run says so with the reason (no row is reported as passing without evidence)

#### R2: Question 1 — boot start with nobody logged in is answered empirically
The doc SHALL answer whether a `/Library/LaunchDaemons` plist with `UserName=<user>` starts `rk daemon start --if-not-running` at boot with no GUI login, with evidence from a real VM reboot: `who`, `launchctl print system/ai.shll.hexokit.daemon`, the job log, `tmux -L rk-daemon` liveness, :6123 listening, process owner/parent (D2, D3), and a `show-environment -g` comparison against a manual interactive start (D4).

- **GIVEN** the candidate LaunchDaemon is installed and auto-login is off
- **WHEN** the VM reboots and is inspected over ssh only
- **THEN** the doc records whether the daemon came up, as which user, and how its environment differs from a manual start

#### R3: Question 2 — what the daemon and its agents can reach without a GUI session
The doc SHALL record, from a pane inside the boot-started tmux server, whether a dummy login-keychain item and a dummy `gh` token are readable before any GUI login (D5) and after a later GUI login (D6); whether `brew`, `tmux`, `gh`, `rk` resolve and `rk doctor` passes (D7); and, if keychain reads fail, the fallbacks (D8: `gh --insecure-storage`, `GH_TOKEN`, `security unlock-keychain`) with their trade-offs. Only dummy secrets SHALL be used.

- **GIVEN** a dummy generic password and a dummy `gh` token stored in the throwaway user's login keychain
- **WHEN** a pane in the boot-started server reads them before and after a GUI login
- **THEN** the doc records each outcome verbatim (value read, invalid-token, or keychain error)

#### R4: Question 3 — install requirements and the desktop-app path
The doc SHALL record what installing needs (root for `/Library/LaunchDaemons`, `root:wheel 0644`, `launchctl bootstrap system`, Background Task Management notification/Login Items entry, `sudo -n` failure text with no TTY) (D9); whether an `osascript … with administrator privileges` prompt can install it from a GUI session without a TTY (D10), plus a researched assessment of `SMAppService.daemon` for the Electron app; and that `bootout` + delete leaves a running daemon untouched (D11).

- **GIVEN** a GUI session as the throwaway admin user
- **WHEN** `osascript -e 'do shell script "…" with administrator privileges'` runs
- **THEN** the doc records whether the admin prompt appeared and the plist installed

#### R5: Baseline — LaunchAgent with auto-login (V1 M9)
The doc SHALL record D1: today's LaunchAgent (`rk daemon autostart on` as the throwaway user) across a reboot with auto-login on, and cite V1 M5/M7/M8 rather than re-running them.

- **GIVEN** the throwaway user's LaunchAgent and auto-login set for that user
- **WHEN** the VM reboots
- **THEN** the doc records whether the daemon is up after the automatic login

#### R6: Recommendation follows the intake's rule
The Recommendation SHALL pick exactly one of: ship a LaunchDaemon (with its install path and the implementation change's scope: install/uninstall, `status` from `system/`, LaunchAgent migration, doctor/API/Host-card text, recover-page checkbox), or keep macOS at `login only (not boot)` and document auto-login as the workaround (naming `docs/site/install.md` § Start at boot or login as the page). It SHALL address FileVault (cited from Apple documentation; tested only if cheap).

- **GIVEN** the D1–D11 results
- **WHEN** the recommendation is written
- **THEN** it follows the intake's Recommendation rule and states its reasons from the evidence

#### R7: VM and host safety
All experiments SHALL run inside the `macOS` Parallels VM, started from V1's state with no `snapshot-switch`; V1's leftover LaunchAgent SHALL be removed first; exactly one daemon registration SHALL exist before each reboot; the snapshot SHALL NOT be deleted or retaken; the VM SHALL be stopped at the end. No `rk daemon autostart`, `launchctl` or reboot SHALL run on the host or fleet, and no real credential SHALL enter the VM.

- **GIVEN** the spike is complete
- **WHEN** `prlctl list -a` and `prlctl snapshot-list macOS` run on the host
- **THEN** the VM is stopped and its snapshot list is unchanged

### Memory: daemon-autostart

#### R8: Correct the LaunchDaemon claim in memory
`docs/memory/run-kit/daemon-autostart.md` § macOS SHALL replace "a boot-time LaunchDaemon would run as root" with the spike's finding about `UserName`, linking `docs/wiki/macos-boot-autostart-spike.md`, and change nothing else in that file.

- **GIVEN** the spike's D2/D3 finding
- **WHEN** the memory file is read
- **THEN** the macOS section states the tested behavior and points at the findings doc

### Non-Goals

- No Go code, CLI, API or UI change — a LaunchDaemon backend is a later change if recommended.
- No `docs/site/` edit — documenting auto-login is the follow-up's job.
- No plan-file edit — the findings live in the wiki doc.

## Tasks

### Phase 1: Setup

- [x] T001 Prepare the VM (no snapshot-switch): `prlctl start macOS`; ssh in as `parallels`; record macOS/hexokit/FileVault state; `rk daemon autostart off` for `parallels` and confirm no `ai.shll.hexokit.daemon` plist remains anywhere; create throwaway admin user `hkspike` with brew shellenv in `~/.zprofile`; give it a GUI login once (auto-login + reboot) so its login keychain exists; seed the dummy keychain item and dummy `gh` token <!-- R7 -->

### Phase 2: Core Implementation

- [x] T002 Run D1 (LaunchAgent + auto-login reboot as `hkspike`), then remove that agent and turn auto-login off; install the candidate LaunchDaemon (`UserName=hkspike`) and run D2–D4 across a no-login reboot, trying the variants only if the first shape fails <!-- R2 -->
- [x] T003 Run D5–D8 from a pane in the boot-started server (before and after a GUI login), then D9–D11 (install requirements, osascript admin prompt, SMAppService research, `bootout` leaves the daemon running) and the FileVault research; stop the VM <!-- R3 -->

### Phase 3: Integration & Edge Cases

- [x] T004 Write `docs/wiki/macos-boot-autostart-spike.md` with Setup, D1–D11 results, the verbatim plist, Install path, Recommendation and later-step notes <!-- R1 --> <!-- rework: cycle 1 — F1 and the Recommendation now cite Apple documentation for FileVault (Platform Security, Intro to FileVault, Mac User Guide, HT 102316, HT 102001, man fdesetup) per R6 -->
- [x] T005 Correct the one LaunchDaemon sentence in `docs/memory/run-kit/daemon-autostart.md` § macOS and link the findings doc <!-- R8 -->

## Execution Order

- T001 blocks T002; T002 blocks T003 (the LaunchDaemon from T002 is the subject of T003); T004 needs T001–T003's evidence; T005 needs T004's finding.

## Acceptance

### Functional Completeness

- [x] A-001 R1: `docs/wiki/macos-boot-autostart-spike.md` exists with title, header, Setup (deviation, test user, brew prefix), results table, plist, Install path, Recommendation and later-steps sections
- [x] A-002 R2: D2–D4 rows record a real no-login reboot with `who`, `launchctl print system/…`, log, tmux/:6123, process owner and environment-diff evidence
- [x] A-003 R3: D5–D8 rows record keychain and `gh` reads before and after GUI login, tool resolution and `rk doctor`, and fallbacks if reads fail
- [x] A-004 R4: D9–D11 rows record install privileges, BTM behavior, `sudo -n` text, the osascript prompt outcome, an SMAppService assessment, and the `off` behavior
- [x] A-005 R5: D1 records the LaunchAgent + auto-login reboot outcome, and M5/M7/M8 are cited not re-run
- [x] A-006 R6: The Recommendation picks exactly one option, follows the intake rule, and addresses FileVault
- [x] A-007 R8: The memory file's macOS LaunchDaemon sentence matches the finding and links the doc; no other memory line changed

### Scenario Coverage

- [x] A-008 R2: The D2 verdict is drawn from a reboot with auto-login off and no GUI login, verified by `who`/login-window evidence

### Edge Cases & Error Handling

- [x] A-009 R1: Any check not run is marked "Not run" with its reason; no unverified row reads as a pass
- [x] A-010 R7: The VM is stopped at the end, its snapshot list is unchanged, and no autostart/launchctl/reboot command ran on the host

### Code Quality

- [x] A-011 Pattern consistency: The doc follows the V1 results-table shape and `docs/wiki/` markdown style
- [x] A-012 No unnecessary duplication: The doc cites V1 rows and the memory file instead of restating them

### Security

- [x] A-013 R7: Only throwaway passwords, keys and dummy tokens were used in the VM; the doc contains no real secret (the throwaway password is not recorded)

## Notes

- Check items as you review: `- [x]`
- All acceptance items must pass before `/fab-continue` (hydrate)
- If an item is not applicable, mark checked and prefix with **N/A**: `- [x] A-NNN **N/A**: {reason}`

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Confident | Throwaway user is named `hkspike`; its throwaway password is never written into the repo | Intake names it; a password in a committed doc is pointless and looks like a secret | S:70 R:95 A:85 D:80 |
| 2 | Confident | Five tasks grouped by VM phase (prep, boot start, reach + install, doc, memory) | VM checks share reboots and state, so finer tasks would split one experiment across sessions | S:65 R:90 A:75 D:65 |
| 3 | Confident | No plan-file (`fab/plans/…`) edit; findings live only in the wiki doc | Brief names the wiki doc as the output; V1 owned the plan's results section | S:75 R:90 A:80 D:75 |

3 assumptions (0 certain, 3 confident, 0 tentative).
