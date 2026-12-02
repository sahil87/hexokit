# Plan: `autostart on` means boot — Linux enables lingering; honest status everywhere

**Change**: 261202-h8s5-autostart-on-means-boot
**Intake**: `intake.md`

## Requirements

### Backend: Shared status vocabulary

#### R1: Honest summary states
`Status.Summary()` SHALL expose only `on (boot)`, `login only (not boot)`, `off (lingering is off)`, `off (lingering unknown)`, `off (registered but disabled)`, and `off`, using only fields on `Status`. `SummaryOnLogin` and `SummaryLoginOnly` MUST be removed.

- **GIVEN** registrations covering boot-capable Linux, login-only macOS, lingering off or unknown, disabled, and absent states
- **WHEN** any CLI, doctor, API, or UI consumer requests a summary
- **THEN** it receives the matching vocabulary above and never an `on (login…)` or unprefixed disabled state

### Backend: Linux login-shell preflight

#### R2: `on` proves tmux resolves before installing
Linux `On` MUST run `<login shell> -lc 'command -v tmux'` before writing or enabling anything, with a 30-second bound and an explicit minimal service-like environment containing only `HOME`, `USER`, `LOGNAME`, `SHELL`, and systemd's default user-manager `PATH`. The probe MUST use the existing runner seam or an environment-capable sibling so tests execute no real shell.

- **GIVEN** a bash account whose interactive PATH contains Homebrew tmux but whose login profile does not
- **WHEN** the user runs `rk daemon autostart on`
- **THEN** the command fails before any unit write, enable, lingering attempt, or restart
- **AND** the error names `~/.bash_profile` or `~/.profile`, explains that tmux must resolve there, and shows the Homebrew `brew shellenv` fix

### Backend: Linux enable and rollback

#### R3: `on` enables verified lingering or leaves nothing installed
After the existing unit write/enable sequence, Linux `On` MUST read `Linger`; when it is not `yes`, it MUST try unprivileged `loginctl enable-linger <user>`, then `sudo loginctl enable-linger <user>` with an attached TTY and a two-minute bound, or `sudo -n …` without a TTY and a short bound. It MUST re-read after each attempt and treat zero exit without `Linger=yes` as failure. Failure MUST disable and remove the managed unit, reload systemd, and return the last reason plus the exact manual sudo command. `--now` restart SHALL occur only after verified lingering, and newly enabled lingering SHALL set `Result.Changed`.

- **GIVEN** a valid tmux login shell and a managed unit with lingering off
- **WHEN** unprivileged enable-linger succeeds, a sudo fallback is needed, or every attempt fails
- **THEN** success ends with `Linger=yes` and no obsolete lingering hint, while total failure rolls back the unit and returns an actionable non-zero error
- **AND** an already-enabled, already-lingering second `on` performs no enable-linger subprocess and reports no change

### Backend: Linux status and removal

#### R4: Linux status is on only for actual boot readiness; `off` preserves lingering
Linux `Status` MUST set `starts_at=boot` only for a registered, enabled unit with `Linger=yes`; enabled registrations with lingering off or unknown MUST produce their respective off summaries and remediation to re-run `on`, including the manual sudo fallback. `Off` MUST retain its existing unit removal semantics and MUST NOT change lingering.

- **GIVEN** enabled units with lingering on, off, or unreadable, plus disabled and absent registrations
- **WHEN** status or off runs
- **THEN** status distinguishes every state honestly and off removes only the registration

### Backend: macOS

#### R5: LaunchAgent behavior stays login-only and is labeled honestly
macOS `On`, `Off`, and service-manager behavior MUST remain unchanged. Registered and enabled LaunchAgents MUST summarize as `login only (not boot)`, and `On` hints MUST say the daemon starts at login, not boot.

- **GIVEN** a registered, enabled macOS LaunchAgent
- **WHEN** status or on output is rendered
- **THEN** no surface claims boot readiness

### CLI: Help and text

#### R6: Autostart help explains the real platform contract
The autostart parent and `on` help MUST describe boot on Linux, including the login-shell tmux preflight and possible sudo fallback, and login-only-not-boot behavior on macOS. The `off` help MUST state that lingering is left alone. Existing status/on text shapes and the `Linger:` line SHALL remain.

- **GIVEN** the published Cobra help tree
- **WHEN** a user or the help-dump consumer reads autostart help
- **THEN** the text matches actual behavior and toolkit help standards

### CLI: Doctor

#### R7: Doctor remediation follows summary prefixes
The always-OK-shaped doctor row MUST add `enable with 'rk daemon autostart on'` to every summary beginning `off`, and `details: 'rk daemon autostart status'` to `login only (not boot)`, while preserving stale and last-exit notes.

- **GIVEN** every new summary vocabulary value
- **WHEN** the autostart doctor check is evaluated
- **THEN** its note contains the correct summary and remediation without changing the doctor verdict

### API: Read-only report

#### R8: API keeps its shape and publishes only the new enum
`GET /api/daemon/autostart` MUST keep its response schema and read-only behavior while its `summary` uses R1's vocabulary. `docs/specs/api.md` MUST update both the enum and example payload.

- **GIVEN** supported backend status fixtures for each new summary
- **WHEN** the API handler responds
- **THEN** the existing `supported`, `summary`, `status`, and `error` shape is unchanged and no retired summary appears

### Frontend: Host card

#### R9: Every off-prefixed summary gets remediation
The Host system card MUST append ` — rk daemon autostart on` to every summary beginning `off`, render `login only (not boot)` verbatim, and preserve unavailable/hidden behavior. Unit, Playwright, and demo fixtures MUST cover the new values.

- **GIVEN** API summaries for off, lingering off/unknown, registered-disabled, login-only macOS, and boot-on Linux
- **WHEN** the Host card renders on desktop or mobile
- **THEN** off states carry remediation and non-off states render verbatim

### Desktop: Recover opt-in

#### R10: Boot opt-in is Linux-only
The stopped local recover page MUST label its unchecked opt-in `Start at boot`, expose `canAutostart` only on Linux, and say `start at boot could not be enabled` in its warning while preserving the backend error detail with the exact sudo command. Existing daemon timeout behavior SHALL remain sufficient for the no-TTY path.

- **GIVEN** stopped-local recover pages on Linux and macOS
- **WHEN** the page renders or Linux autostart fails after a successful daemon start
- **THEN** Linux shows the new checkbox and warning, macOS shows no checkbox, and the daemon connection is not rolled back

### Documentation: Install and skill

#### R11: User and agent docs describe boot semantics without expanding scope
`docs/site/install.md`, `docs/site/skill.md`, and `app/backend/cmd/rk/skill/skill.md` MUST document Linux preflight, lingering and rollback, the summary vocabulary, macOS login-only status, and `off` preserving lingering. The agent rule that users alone choose to enable autostart or lingering MUST remain. The two skill files MUST stay byte-identical and conform to toolkit documentation standards. `docs/memory/` MUST NOT be edited during apply.

- **GIVEN** the existing install guide and embedded skill bundle
- **WHEN** a user or agent reads the autostart guidance
- **THEN** the guidance matches the implementation and remains within the skill line budget

### Verification: Ubuntu VM

#### R12: Real Linux behavior is verified only in the designated VM
The five intake VM checks MUST be attempted last against `Ubuntu 26.04 ARM64 Fresh`, restored to its single existing snapshot without deleting or retaking it. Results MUST be recorded in `fab/changes/261202-h8s5-autostart-on-means-boot/vm-verification.md`, and the VM MUST be stopped afterward. Unavailable or incomplete checks MUST be recorded honestly.

- **GIVEN** a linux/arm64 build from this branch and the restored VM harness
- **WHEN** fresh-install preflight, successful enable, real reboot, forced no-TTY failure, and off are exercised
- **THEN** the report records commands, observations, and verdicts for all five checks, including no-user boot readiness and lingering preservation

### Verification: Project gates

#### R13: Standard automated gates cover every touched surface
Scoped and full Go tests, frontend type and Vitest checks, desktop unit and type checks, the touched Playwright spec through `just`, and `just build` MUST run on the deliverable. Failures affecting this change MUST be fixed before apply succeeds.

- **GIVEN** the completed implementation and tests
- **WHEN** the required verification gates run
- **THEN** each gate passes or any external blockage is reported explicitly

### Evidence: Before/after recordings

#### R14: UI changes have comparable before/after evidence
`just demo` MUST produce a Linux shell recording of the recover checkbox and desktop plus mobile web recordings/screenshots of the Host autostart row using throwaway rigs. Media MUST remain uncommitted and output paths MUST be reported.

- **GIVEN** base and changed trees with updated demo scenarios
- **WHEN** the desktop-shell and web demo recipes run with before/after capture
- **THEN** the resulting media show the old and new behavior under comparable conditions

### Non-Goals

- No macOS LaunchDaemon or other H5 spike work.
- No `--boot` flag and no autostart mutation from the Host card.
- No memory hydration under `docs/memory/` during apply.
- No autostart, lingering, launchctl, or reboot mutation on the host Mac or fleet machines.
- No unrelated installer, daemon lifecycle, or documentation changes.

### Deprecated Requirements

#### Login-only registrations may read as on
**Reason**: Login-only cannot satisfy the boot-readiness contract.
**Migration**: Linux reports an off-prefixed reason until lingering is verified; macOS reports `login only (not boot)`.

#### Users manually enable lingering after `on`
**Reason**: A successful Linux `on` must itself close the reboot hole.
**Migration**: `on` verifies and enables lingering with unprivileged and sudo fallbacks, rolling back on failure.

## Tasks

### Phase 2: Core Implementation

- [x] T001 Replace the summary vocabulary and platform-field tests in `app/backend/internal/daemon/autostart/autostart.go` and `autostart_test.go`. <!-- R1 -->
- [x] T002 Add the minimal-environment login-shell tmux preflight, actionable profile error, and fake-runner tests in `app/backend/internal/daemon/autostart/systemd.go` and `systemd_test.go`. <!-- R2 --> <!-- rework: probe-failure tests must seed an existing managed unit + linger state and assert bytes/enabled/linger unchanged (A-026) -->
- [x] T003 Implement verified lingering, TTY-aware sudo seams, rollback, idempotence, `--now` ordering, and tests in `app/backend/internal/daemon/autostart/systemd.go` and `systemd_test.go`. <!-- R3 --> <!-- rework: idempotent second-On test must assert f.calls has no `loginctl enable-linger` invocation, not just f.mutating() -->
- [x] T004 Update Linux status/off hints and state tests in `app/backend/internal/daemon/autostart/systemd.go` and `systemd_test.go`. <!-- R4 -->
- [x] T005 Update macOS login-only reporting and hints in `app/backend/internal/daemon/autostart/launchd.go` and `launchd_test.go` without changing registration behavior. <!-- R5 -->
- [x] T006 Update help and text tests in `app/backend/cmd/rk/daemon_autostart.go` and `daemon_autostart_test.go`. <!-- R6 -->
- [x] T007 Update doctor summary remediation and cases in `app/backend/cmd/rk/doctor.go` and `doctor_test.go`. <!-- R7 -->
- [x] T008 Update API summary fixtures and the enum/example in `app/backend/api/autostart_test.go` and `docs/specs/api.md`. <!-- R8 -->
- [x] T009 Implement off-prefix remediation and update `app/frontend/src/components/system-card.tsx`, `system-card.test.tsx`, `app/frontend/tests/e2e/host-system-card.spec.ts`, and `app/frontend/tests/demo/daemon-autostart-row.demo.ts`. <!-- R9 --> <!-- rework: add Host card Playwright scenarios for `on (boot)`, `off (lingering unknown)`, `off (registered but disabled)` on desktop+mobile, and cover them in the after demo (A-024) -->
- [x] T010 Implement the Linux-only recover opt-in and update `app/desktop/src/main.ts`, `app/desktop/src/welcome/welcome.html`, affected unit/e2e tests, and `app/desktop/tests/demo/dead-host-recovery.demo.ts`. <!-- R10 --> <!-- rework: add recover coverage for macOS canAutostart:false (checkbox hidden), the start-at-boot warning dialog with rk error detail, and preserved connection after a failed registration (A-010/A-019/A-021); fix the demo so the dead-host recover window is in front (the recorder window occludes it) -->

### Phase 3: Integration & Edge Cases

- [x] T011 Run the scoped backend/frontend/desktop tests and full Go tests; fix all change-related failures. <!-- R13 --> <!-- rework: re-run scoped tests after the rework -->
- [x] T012 Run frontend and desktop type checks, the touched Vitest and Playwright specs through repository recipes, and `just build`; fix all change-related failures. <!-- R13 --> <!-- rework: re-run type checks, touched specs and just build after the rework -->

### Phase 4: Polish and Evidence

- [x] T013 Rewrite `docs/site/install.md`, `docs/site/skill.md`, and `app/backend/cmd/rk/skill/skill.md`; verify toolkit standards and skill drift tests. <!-- R11 -->
- [x] T014 Produce uncommitted before/after media with `just demo dead-host-recovery --before` and `just demo daemon-autostart-row --before`, covering shell, desktop web, and mobile web. <!-- R14 --> <!-- rework: re-record the shell before/after in the Ubuntu VM so the recover page and checkbox are visibly on screen; re-record the Host card after demo with the new scenarios; verify frames with ffmpeg before reporting -->
- [x] T015 Build linux/arm64 `rk`, perform and record all five VM checks in `fab/changes/261202-h8s5-autostart-on-means-boot/vm-verification.md`, and stop the VM. <!-- R12 -->

## Execution Order

- T001–T010 execute sequentially because the systemd tasks share implementation and test files.
- T011 and T012 follow all code changes; T013 follows their code-focused gates and is re-covered by the final build.
- T014 follows T013 and uses the completed UI.
- T015 is last, after every code task and automated gate passes.

## Acceptance

### Functional Completeness

- [x] A-001 R1: All six summary states are implemented from `Status` fields and both retired summary constants are absent.
- [x] A-002 R2: Linux `on` rejects a login shell that cannot resolve tmux before any mutation, with the correct profile and Homebrew remediation.
- [x] A-003 R3: Linux `on` verifies lingering through the required attempt order, supports TTY and no-TTY sudo, rolls back total failure, and remains idempotent.
- [x] A-004 R4: Linux status never reports on without verified boot readiness, and off never alters lingering.
- [x] A-005 R5: macOS registration behavior is unchanged and enabled LaunchAgents report `login only (not boot)`.
- [x] A-006 R6: Parent, on, and off help accurately document the new platform behavior.
- [x] A-007 R7: Doctor handles every new summary with the specified note and remains OK-shaped.
- [x] A-008 R8: The autostart API schema is unchanged and its documentation and fixtures contain only the new enum.
- [x] A-009 R9: Host card unit, e2e, and demo coverage prove off-prefix remediation and verbatim non-off summaries.
- [x] A-010 R10: Recover behavior and tests prove the new Linux-only checkbox and warning semantics.
- [x] A-011 R11: Install and skill documentation match the shipped behavior, and embedded skill copies are byte-identical.
- [x] A-012 R12: The VM report contains honest outcomes for all five designated checks and the VM is stopped.
- [x] A-013 R13: Every required automated gate passes on the final deliverable or has an explicit recorded external blockage. Autostart, API autostart, CLI autostart/doctor, skill drift, system-card Vitest and desktop recover unit tests pass; remaining full-suite Go failures are unrelated macOS host-environment cases (`/var` vs `/private/var`, gui/preset tests) in untouched files, and the desktop e2e lane is recorded as passing on Linux only.
- [x] A-014 R14: Uncommitted before/after shell, desktop-web, and mobile-web evidence exists and its paths are reported. Review frame extraction confirms "Also start at login" (before) and "Start at boot" (after) on screen, and the Host card after pass shows lingering-off, on (boot), lingering-unknown and registered-disabled.

### Behavioral Correctness

- [x] A-015 R3: A zero-exit enable-linger attempt that leaves `Linger` unset or `no` is treated as failure and triggers the next fallback or rollback.
- [x] A-016 R3: `systemctl --user restart` never runs before lingering succeeds, including failure after unit installation.
- [x] A-017 R4: Enabled plus lingering-off and enabled plus lingering-unknown states start with `off` and point to both re-running `on` and the manual sudo command.
- [x] A-018 R5: macOS `On --now` retains its existing bootstrap/kickstart behavior and changes only user-facing reporting.
- [x] A-019 R10: A recover autostart failure leaves the successfully started daemon connected and includes the rk error detail in the warning.

### Removal Verification

- [x] A-020 R1: No production source, current fixture, API spec, install doc, or skill text contains `SummaryLoginOnly`, `SummaryOnLogin`, `on (login)`, or `on (login only`; explicitly labeled Before evidence may retain the retired text for comparison.
- [x] A-021 R10: macOS recover pages no longer offer an autostart checkbox.

### Scenario Coverage

- [x] A-022 R2: Tests prove the probe uses the exact minimal environment and a bounded context rather than inheriting rk's PATH.
- [x] A-023 R3: Tests cover already lingering, unprivileged success, sudo success, total failure with rollback, no-TTY `sudo -n`, and idempotent re-run.
- [x] A-024 R9: Host card scenarios cover every new summary on both required web viewports.
- [x] A-025 R12: VM scenarios cover the fresh `.profile` failure and fix, unattended real reboot, forced polkit/no-TTY failure, and off preserving lingering.

### Edge Cases & Error Handling

- [x] A-026 R2: Probe non-zero exit and timeout both fail without touching an existing unit or lingering state.
- [x] A-027 R3: Rollback targets only the managed unit and its error does not hide the original lingering failure and manual remediation.
- [x] A-028 R4: Unreadable lingering yields `off (lingering unknown)`, not an on summary or a failed status verb.
- [x] A-029 R13: Tests use fake runner seams and never execute real systemctl, loginctl, sudo, launchctl, getent, or login shells.

### Code Quality

- [x] A-030 Pattern consistency: New code follows the existing backend seam, CLI renderer, React fixture, and desktop pure-logic patterns.
- [x] A-031 No unnecessary duplication: Existing profile-hint, subprocess, output, and test helpers are reused.
- [x] A-032 Readability: New helpers remain focused and avoid god functions or clever control flow.
- [x] A-033 Process safety: Every new Go subprocess uses `exec.CommandContext`, explicit argv, and a timeout; every new desktop subprocess has a timeout.
- [x] A-034 Test integrity: Tests implement the intake contract and run alongside each behavior change.
- [x] A-035 UI verification: Observable UI behavior has Playwright coverage and required before/after recordings.
- [x] A-036 Frontend narrowing: TypeScript changes use narrowing and existing response types rather than unsafe assertions.
- [x] A-037 Comment hygiene: New and edited comments state only non-obvious constraints and carry no change-ID narration.
- [x] A-038 Documentation standards: CLI help, docs/site, and skill changes satisfy the applicable `shll standards` contracts.

### Security

- [x] A-039 R2: The login-shell probe uses a fixed argv and fixed command string with a clean environment; no user input is interpolated into shell text.
- [x] A-040 R3: The sudo argv is fixed apart from the validated current username, no-TTY mode always uses `sudo -n`, and tests execute no real privilege command.

## Notes

- Apply checks off tasks only; review owns Acceptance.
- Media are generated under `.demo/` and are not committed.
- `docs/memory/` remains untouched until hydrate.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | `Summary()` distinguishes macOS by the existing `Platform` field rather than adding API state | `Status.Platform` already carries `darwin`/`linux` and is populated by both backends | S:90 R:90 A:95 D:90 |
| 2 | Certain | The existing systemd runner gains an environment-and-terminal-capable sibling seam while current callers retain their shape | Intake explicitly permits a sibling seam and existing fake-runner style minimizes churn | S:85 R:80 A:85 D:85 |
| 3 | Confident | Rollback is best-effort and the returned error preserves the original lingering failure, adding rollback detail only when needed | The required user action is the lingering fix; a secondary cleanup error must not obscure it | S:65 R:75 A:75 D:70 |
| 4 | Certain | Demo media stay in the repository's gitignored `.demo/` output directory and VM evidence lives in the change folder | Dispatch and Constitution define these artifact destinations | S:95 R:95 A:95 D:95 |
| 5 | Confident | Desktop e2e changes are limited to existing recover specs unless a missing assertion requires a focused addition | Intake names affected unit/e2e tests but no new surface | S:70 R:80 A:75 D:70 |

5 assumptions (4 certain, 1 confident, 0 tentative).

## Deletion Candidates

None — this change adds new behavior without making existing code redundant.
