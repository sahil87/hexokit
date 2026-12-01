# Plan: Desktop Dead-Host Recovery Page

**Change**: 261201-l2uq-desktop-dead-host-recovery-page
**Intake**: `intake.md`

## Requirements

### Desktop Shell: Recovery Classification

#### R1: Main-derived recovery state and variants
The shell SHALL classify a failed host from its registered view entry and current platform, never from renderer-supplied identity. SSH hosts SHALL use the `ssh` variant; loopback HTTP origins on darwin/linux SHALL be local regardless of port; win32 and other origins SHALL use `url`. Local state SHALL distinguish `not-installed`, `stale-port`, `stopped`, and `wedged`, including whether the configured daemon is running. An electron-free module SHALL own this decision and the approved presentation copy.

- **GIVEN** a saved loopback host whose port differs from `rk url`
- **WHEN** its main-frame load fails on darwin or linux
- **THEN** main reports the local `stale-port` variant with the real saved and configured origins
- **AND** the renderer cannot select another host or variant through query parameters

#### R2: Recover mode replaces the interstitial without losing healing
A real main-frame failure SHALL load `welcome.html?recover=1` into the failed host view. The separate interstitial files, channels, bridge, constants, and compile copy SHALL be removed. Recover-page navigation SHALL preserve `viewLoadFailed`; host-origin navigation SHALL clear it; origin guards SHALL keep the file URL out of titles and persistence; and the per-view 3-second health poll SHALL heal non-SSH recover views without performing lifecycle actions.

- **GIVEN** a failed host view showing recover mode
- **WHEN** the daemon starts externally or an SSH/local connect heal completes
- **THEN** the existing health poll or reload gate loads the host URL and remembered route
- **AND** no recover-page URL is captured as `lastPath`, a window route, or a window title

### Desktop Shell: Recovery Actions and Security

#### R3: Sender-scoped privileged recovery actions
Every retry, reconnect, daemon, edit, remove, and stale-port action SHALL resolve `(window, host)` from `event.sender`'s registered view and SHALL require the sender's current frame to be the recover page. In-view daemon actions SHALL be allowed only for main-classified local hosts. Existing welcome/remote/server handlers SHALL act on the sender's window, and recover mode SHALL grant no capability to host-origin pages.

- **GIVEN** a recover renderer attempts an action with no host id, or supplies a different host id to an existing list/switch flow
- **WHEN** main handles the request
- **THEN** this-host actions affect only the sender's failed host and other-host switches affect only the sender's window
- **AND** non-local or non-recover senders receive `Not allowed` for recovery-only actions

#### R4: Explicit retry, stale-port re-point, edit, and removal
URL retry SHALL reload the saved origin and SSH retry SHALL reconnect through `ensureRemoteConnected`. The stale-port primary SHALL start/wait for the configured daemon when needed, switch to an existing registration of that origin when present, otherwise explicitly re-point the failed registration without duplication. “Keep” retry SHALL leave the saved address unchanged. Inline edit SHALL validate and save the new origin then re-attach it in the sender window; SSH and dev-sentinel hosts SHALL NOT offer edit/removal. Confirmed removal SHALL use `removeHostEverywhere` and its existing fallback.

- **GIVEN** a stale `:3000` registration while `rk url` reports `:6123`
- **WHEN** the user chooses the primary action
- **THEN** the daemon is healthy before the window switches to an existing `:6123` registration or re-points this registration to `:6123`
- **AND** choosing keep-and-retry never writes `hosts.json`

#### R5: User-initiated daemon lifecycle and autostart
Stopped local recovery SHALL offer Start, wedged recovery SHALL offer full Restart, and not-installed recovery SHALL offer the copyable Homebrew command. The unchecked “Also start at login” control SHALL appear only on darwin/linux beside Start; after a successful start, main SHALL run `rk daemon autostart on` through `runRk` with an argument slice and timeout. Autostart failure SHALL be reported without undoing the successful start/connect. No app-initiated daemon start SHALL be introduced. Normal welcome daemon wording SHALL match “the HexoKit daemon”.

- **GIVEN** a stopped local daemon and the opt-in checkbox selected
- **WHEN** Start succeeds
- **THEN** main requests idempotent OS autostart registration and connects to the healthy daemon
- **AND** a registration failure is surfaced as an autostart error rather than a daemon-start failure

### Welcome Page: Recover Experience

#### R6: Three-part recovery layout and approved copy
Recover mode SHALL render Fix it, Or open another host (Or add a host when empty), and This host where a stored registration exists. Fix-it copy SHALL match the approved stopped/stale/wedged/not-installed/SSH/URL variants, using “this machine” on Linux. This host SHALL provide inline Edit address → Save and retry plus confirmed Remove `<name>`. The footer SHALL derive its cycle hint from `host-cycle.ts`'s accelerator table. Normal welcome mode SHALL retain its existing flow.

- **GIVEN** a failed host with at least one other registration
- **WHEN** recover state resolves
- **THEN** the page shows the variant-specific Fix-it action, the other-host list, and This-host controls in that order
- **AND** add forms are folded and the primary action receives initial focus

#### R7: Other hosts, reachability, and folded add forms
The other-host list SHALL exclude the failed host, reuse Your Hosts row styling and keyboard behavior, and switch through `switchToHost`. Main SHALL probe each listed host once on page open with a 2-second `/api/health` timeout; dots SHALL be hollow while pending, green when answering, and dim otherwise, with no re-ping. “+ Add a host…” SHALL unfold the existing SSH and URL forms; SSH remains suppressed on win32; Escape folds the form or cancels edit.

- **GIVEN** recover mode opens with healthy and unreachable alternate hosts
- **WHEN** the one-shot probes settle
- **THEN** each row displays its corresponding reachability state and Enter/click switches to that host
- **AND** no interval or renderer-side cross-origin fetch performs the probes

#### R8: Keyboard and locked-down shell-page operation
Primary, host rows, add forms, edit, and removal SHALL be keyboard reachable in Fix-it → hosts → add → edit → remove order, with Enter activation and roving host-row arrows. Recover mode SHALL retain the sandboxed preload, structural bridge narrowing, locked CSP, copied design tokens, no external renderer fetches, and authoritative `[hidden]` behavior.

- **GIVEN** a keyboard-only user on recover mode
- **WHEN** they Tab, use arrows/Enter, or press Escape in an unfolded form/edit
- **THEN** every action is reachable and the appropriate control folds/cancels without navigation

### Documentation and Verification

#### R9: Preserve the approved design study and verify the workflow
The self-contained study SHALL live at `docs/wiki/dead-host-recovery-studies.html` with a Wiki row in `docs/specs/index.md`. Unit tests SHALL cover classification/copy/platform matrices. Desktop e2e SHALL cover recover rendering, alternate-host switching, add-form folding, editing, and confirmed removal with required intent comments. A Linux/Xvfb demo spec SHALL be supplied under `app/desktop/tests/demo/` and compile on macOS without attempting the unsupported recording lane here.

- **GIVEN** the completed change on the macOS apply host
- **WHEN** scoped verification runs through repository `just` recipes
- **THEN** the pure suite and relevant desktop e2e pass and the demo/e2e sources typecheck
- **AND** the Wiki link opens the preserved self-contained study

### Non-Goals

- Repointing or deleting legacy userData migration code; the `Run Kit` carry-forward defect is follow-up only.
- Editing `docs/memory/` during apply; hydrate owns those updates.
- Adding static host squares to the recovery titlebar.
- Running the Linux-only shell demo lane or touching the Parallels VM from this macOS worker.
- Changing backend/CLI behavior or silently rewriting saved host addresses.

### Deprecated Requirements

#### Standalone dead-host interstitial
**Reason**: Two shell recovery surfaces drifted and the standalone page could not reuse welcome's host and add flows.
**Migration**: Welcome recover mode and sender-scoped `recover:*` IPC replace the standalone files, retry channel, and preload group.

## Tasks

### Phase 1: Setup

- [x] T001 Add `app/desktop/src/recover.ts` and `app/desktop/src/recover.test.ts` with electron-free kind/variant/copy/cycle-hint decisions and the full platform/status/loopback matrix. <!-- R1 -->
- [x] T002 [P] Copy the approved self-contained study to `docs/wiki/dead-host-recovery-studies.html` and add its Wiki row to `docs/specs/index.md`. <!-- R9 -->

### Phase 2: Core Implementation

- [x] T003 Rework `app/desktop/src/welcome/welcome.html` and `app/desktop/src/welcome/welcome.ts` for the three-part recover layout, main-supplied copy/state, other-host dots/switching, folded add forms, edit/remove controls, keyboard behavior, and normal-welcome daemon wording. <!-- R6 -->
- [x] T004 Replace `__interstitial` with a narrowed `__recover` bridge in `app/desktop/src/preload.ts`, exposing state, one-shot reachability, retry, daemon autostart choice, edit, and removal without renderer host identity. <!-- R3 -->
- [x] T005 Retarget failed-view loading/healing in `app/desktop/src/main.ts` and `app/desktop/src/views.ts` terminology to welcome recover mode, preserving failed flags, route/title guards, health polling, SSH heal, and removing interstitial constants/files. <!-- R2 -->
- [x] T006 Implement sender-scoped `recover:*` state/action handlers and local-only daemon gating in `app/desktop/src/main.ts`, including retry/reconnect, stale-port dedupe-or-re-point, edit/re-attach, confirmed removal, and post-start autostart through `runRk`. <!-- R3 -->
- [x] T007 Implement one-shot 2-second alternate-host health probes in `app/desktop/src/main.ts` and connect the recover renderer's pending/green/dim dots without polling. <!-- R7 -->

### Phase 3: Integration & Edge Cases

- [x] T008 Audit all `welcome:*`, `daemon:*`, `remote:*`, `servers:*`, and related host-window handlers for in-view recover senders; enforce recover/current-frame gates, win32/SSH/dev restrictions, keyboard ordering, and no host-origin privilege widening. <!-- R3 -->
- [x] T009 Remove `app/desktop/src/interstitial/` and update `app/desktop/package.json` compilation so only welcome HTML is copied and no retired channel/bridge references remain. <!-- R2 -->
- [x] T010 Add `app/desktop/tests/e2e/dead-host-recovery.spec.ts` with file setup and per-test Proves/Steps comments covering variant rendering, other-host switching, add folding, edit/retry, and removal. <!-- R9 -->
- [x] T011 Add `app/desktop/tests/demo/dead-host-recovery.demo.ts` for the Linux shell-evidence workflow, including a base-compatible dead-host view and the new recovery interactions, without running `just demo` on macOS. <!-- R9 -->

### Phase 4: Verification

- [x] T012 Run setup if needed, then compile/typecheck and run the desktop `node --test` suite plus the scoped recovery e2e through `just`; fix failures and confirm the study/spec artifacts and retired-file references. <!-- R9 -->

## Execution Order

- T001 supplies the state model consumed by T003–T007.
- T003 and T004 precede T006–T008; T005 establishes the recover URL those handlers gate on.
- T009 follows all main/preload renderer replacements so retired references are removed coherently.
- T010–T011 follow the implementation; T012 is last.

## Acceptance

### Functional Completeness

- [ ] A-001 R1: Every approved failure variant is selected main-side from host/platform/daemon facts, including any-port loopback and win32/SSH precedence.
- [ ] A-002 R2: Recover mode replaces the interstitial while failed-view reload, health healing, and route/title/persistence guards remain intact.
- [ ] A-003 R3: All privileged this-host actions resolve their target from the sender view and reject unauthorized/non-local senders.
- [ ] A-004 R4: Retry/reconnect, stale-port switch-or-re-point, edit/re-attach, and confirmed removal work without duplicates or silent rewrites.
- [ ] A-005 R5: Start/restart/install actions and opt-in autostart behave as approved, with no app-initiated start and consistent daemon wording.
- [ ] A-006 R6: Recover mode presents the three sections and exact variant copy; This-host and cycle hints honor platform/SSH/dev constraints.
- [ ] A-007 R7: Other hosts are switchable with one-shot reachability dots and folded SSH/URL forms.
- [ ] A-008 R8: All recovery actions are keyboard operable within the existing sandbox/CSP posture.
- [ ] A-009 R9: The study is preserved/indexed and unit, e2e, and demo evidence sources exist.

### Behavioral Correctness

- [ ] A-010 R1: A stale loopback port no longer degrades to generic URL recovery.
- [ ] A-011 R4: Stale-port primary never adds a duplicate when the configured origin is already registered.
- [ ] A-012 R5: Autostart failure is distinguishable from daemon start failure and does not roll back a healthy connection.
- [ ] A-013 R6: Normal welcome behavior remains available outside recover mode.

### Removal Verification

- [ ] A-014 R2: `interstitial.*`, `interstitial:retry`, `__interstitial`, and interstitial-only constants/compile references are gone.

### Scenario Coverage

- [ ] A-015 R1: Node tests cover all variants, loopback forms, running/stopped stale ports, platforms, and copy choices.
- [ ] A-016 R6: Desktop e2e covers rendering, alternate-host switch, add folding, edit, and removal.
- [ ] A-017 R9: The demo spec typechecks; unsupported macOS recording and external VM verification are explicitly not claimed.

### Edge Cases & Error Handling

- [ ] A-018 R4: SSH edit is refused/hidden, dev-sentinel This-host actions are absent, and failed edits/actions leave usable recovery controls.
- [ ] A-019 R7: Empty alternates changes the heading to Or add a host; probe failure is dim and no re-ping occurs.
- [ ] A-020 R8: Escape cancels/folds and roving host keyboard behavior does not fire while typing in inputs.

### Code Quality

- [ ] A-021 Readability: Focused pure decisions and main/renderer helpers match surrounding module structure and naming.
- [ ] A-022 Type safety: Bridge payloads are structurally narrowed without `as` casts.
- [ ] A-023 Lifecycle discipline: No automatic daemon start, database, or new supervision path is introduced.
- [ ] A-024 Test coverage: New behavior has node tests and affected user workflow e2e coverage with current intent comments.
- [ ] A-025 Focused structure: New logic is decomposed rather than adding god functions.
- [ ] A-026 No unnecessary duplication: Existing daemon, remote, host store, view, health, cycle, and removal utilities are reused.
- [ ] A-027 No polling anti-pattern: Alternate-host reachability is one-shot; only the approved existing recovery/daemon health mechanisms poll.
- [ ] A-028 No route/feature creep: Recover mode reuses the welcome shell page and existing backend routes.
- [ ] A-029 Comments: Updated comments describe current invariants, not retired interstitial behavior or change history.
- [ ] A-030 Subprocess safety: Every new rk invocation uses `runRk`/`execFile` argument slices and explicit timeouts.
- [ ] A-031 Pattern consistency: New code follows naming and structural patterns of surrounding code.
- [ ] A-032 Baseline duplication check: Existing utilities are reused where applicable.

### Security

- [ ] A-033 R3: Recover/welcome/daemon/remote/server sender gates preserve the pre-change privilege boundary for host-origin pages.
- [ ] A-034 R8: CSP, sandbox, navigation allowlist, and main-side network/subprocess boundaries remain enforced.

## Notes

- Apply executes Tasks only; Acceptance is for review.
- Linux/Xvfb recording and Parallels VM checks remain for the orchestrator; they are not verified by this macOS worker.
- The intake's memory-file corrections are intentionally left for hydrate per dispatch instructions.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Use `welcome.html?recover=1` as a layout-only marker; `recover:state` derives all privileged/display facts from the sender view | Intake permits the exact query shape and forbids query-selected privileged identity | S:90 R:90 A:90 D:90 |
| 2 | Confident | Recover uses a dedicated `__recover` bridge for this-host actions while reusing existing servers/welcome/remote groups for list/switch/add | Keeps immutable SPA channels intact and prevents renderer-selected this-host identity | S:80 R:75 A:85 D:80 |
| 3 | Confident | Autostart registration runs after daemon health succeeds but before the recover-specific connect/navigation tail; failure returns to the still-visible recovery page without undoing the start | Satisfies reporting without rolling back the user's primary successful start or losing the error during navigation | S:70 R:80 A:70 D:65 |
| 4 | Certain | Recover edit uses the shared `setHostUrl`/proxy-reset/view-destroy path and then explicitly attaches the updated host in the sender window | Required because destroyHostViews removes the recover view itself | S:85 R:75 A:90 D:85 |
| 5 | Confident | Remove confirmation is inline in the recovery page before an argument-less `recover:remove` invokes the shared removal tail | Matches the approved page and each-surface-confirms precedent without adding a native second dialog | S:75 R:85 A:80 D:75 |
| 6 | Confident | Dev sentinel hosts show Fix it and alternate hosts but no This-host edit/remove section | No hosts.json registration exists for those mutators | S:70 R:90 A:80 D:75 |
| 7 | Certain | Memory edits and userData-migration changes are excluded from apply | Dispatch explicitly reserves memory for hydrate and intake excludes the migration code fix | S:95 R:95 A:95 D:95 |
| 8 | Confident | The Linux WM_CLASS question stays unverified on this macOS worker and does not alter packaging code | Intake calls it an open question; the permitted docs work does not require changing it | S:70 R:90 A:75 D:70 |
| 9 | Confident | Existing recover-accessible add/SSH flows switch within the sender window; `welcome:cancel` remains normal-window-only and is not exposed in recover UI | senderWindow already resolves view ownership; recover add has its own fold/Escape behavior | S:75 R:80 A:85 D:75 |
| 10 | Confident | The unsupported demo is validated by TypeScript/Playwright compilation only; no behavioral recording claim is made on macOS | Dispatch explicitly forbids `just demo` here and requires only compilation | S:90 R:95 A:90 D:90 |
| 11 | Certain | `destroyHostViews` captures the displayed-host mapping before removing registry entries, then computes the fallback | Code truth: reading active state after removal loses which window showed the removed host and stranded recovery on a blank underlay | S:90 R:85 A:95 D:90 |
| 12 | Certain | Desktop tests pass an explicit isolated `--user-data-dir` on macOS and derive the store path per platform | Code truth: macOS ignores XDG_CONFIG_HOME for Electron userData; the installed app's single-instance lock otherwise prevents every e2e launch | S:95 R:90 A:95 D:95 |

12 assumptions (7 certain, 5 confident, 0 tentative).
