# Plan: Adopt the Toolkit PR-Evidence Standard

**Change**: 261205-eq6q-adopt-pr-evidence-standard
**Intake**: `intake.md`

## Requirements

### Governance: Constitution § PR Evidence

#### R1: Pointer to the standard, no restatement
`fab/project/constitution.md` § PR Evidence SHALL open with one sentence stating that the toolkit's pr-evidence standard (`shll standards pr-evidence`, bound via § Toolkit Standards) governs the shared contract — Before/After from the merge base vs the PR build in the same scenario, bug reproduction / feature absence, the medium per behavior, the isolated rig, attachments not commits, the `No evidence: <reason>` escape label, incomplete-evidence disclosure, and the `just demo <name> [--before [<ref>]]` interface — and that hexokit's rules only tighten it. The section MUST NOT restate those rules (no "Before evidence MUST show the base branch…", no "For bugs, show the reproduction…", no Before/After labeling rule, no screenshots-vs-recordings medium rule, no attachments-not-commits rule, no "unverified cases MUST NOT be reported as passing", no "If a required before/after run cannot be completed…", no generic documentation/refactor exemption sentence).

- **GIVEN** the rewritten section
- **WHEN** a reader compares it with `shll standards pr-evidence`
- **THEN** every shared-contract rule appears only by reference in the pointer sentence
- **AND** no MUST/SHALL in the section loosens the standard

#### R2: hexokit-specific rules kept
The section MUST keep, at their current strength: Playwright verification of the affected user workflow (including backend/CLI changes visible in the UI, e.g. delivery into an agent's terminal); the PR body describing the Playwright checks and their results and listing scenarios and agents exercised, their results, and unavailable/blocked coverage; exercising a real external integration where correctness depends on it (mocked browser tests alone do not establish compatibility; a pasted prompt or successful API response alone does not prove an agent received and acted on a submission); all supported agents for shared agent delivery changes; evidence via `just demo` on the throwaway rig reached only through `just` recipes, never a live `rk serve` or the user's tmux server; desktop + mobile viewport coverage for web-UI evidence unless the surface does not render on mobile; the desktop-shell recording lane (diff touching `app/desktop/src/` or a shell-only SPA path — `runkitShell` bridge, native web-tile engine, popout — needs `just demo` with a spec under `app/desktop/tests/demo/`, recorded on a private Xvfb display); both web and shell recordings for engine-divergent changes; shell recordings have no mobile variant; screenshots inline and each video reference in its own paragraph; the macOS-only escape `No evidence: macOS-only shell behavior not recordable by just demo` with the verification performed documented.

- **GIVEN** the rewritten section
- **WHEN** each rule listed above is searched for
- **THEN** each is present with MUST/SHALL strength unchanged from the current text

#### R3: CLI output changes need transcripts
The "internal backend/CLI behavior" exemption SHALL be removed. The section MUST state that a change to what an `rk`/`hexokit` command prints or how it exits carries Before/After text transcripts, and how they are produced (by `just demo` with a command list under `app/backend/tests/demo/` when the lane ships; otherwise by hand under the standard's rules with the PR body saying the lane is not yet available — see R11).

- **GIVEN** a PR that changes `rk` CLI stdout, stderr or exit code and nothing in the UI
- **WHEN** its author reads § PR Evidence
- **THEN** the section requires Before/After transcripts and names `just demo` with `app/backend/tests/demo/<name>.demo` as the way to produce them
- **AND** no sentence exempts CLI behavior

#### R4: Governance version bump
The Governance line SHALL read `**Version**: 3.0.0 | **Ratified**: 2026-03-02 | **Last Amended**: 2026-12-05`.

- **GIVEN** the amended constitution
- **WHEN** the Governance line is read
- **THEN** it shows version 3.0.0 and Last Amended 2026-12-05

### Process docs: escape label

#### R5: `No recording:` renamed to `No evidence:` in living docs and plans
Every `No recording` occurrence outside `fab/changes/` (including `fab/changes/archive/`), `node_modules`, and `.git` SHALL become `No evidence`. In scope: `fab/project/constitution.md`, `fab/project/context.md`, `fab/project/operator.md`, `fab/project/code-quality.md` (if it names the label), `docs/memory/**` (via hydrate), skills and docs prose, and the 10 `fab/plans/sahil/*.md` files. Where a plan step uses the label for a change to CLI output (e.g. "`No recording: CLI only`", "`No recording: CLI telemetry, no UI behavior`", "`No recording: CLI setup behavior, no UI change`", "`No recording: CLI behavior`", "`No recording: internal CLI/engine behavior`"), the step SHALL instead require Before/After CLI transcripts (`just demo <name> --before` with a command list in `app/backend/tests/demo/`), unless that step's CLI output genuinely does not change, in which case `No evidence: <reason>` is used. Other changes' folders under `fab/changes/` MUST NOT be edited. Unrelated runtime "no evidence" phrases in Go code and `docs/memory/run-kit/agent-messaging.md` MUST NOT be touched.

- **GIVEN** the finished branch
- **WHEN** `grep -rn "No recording" --exclude-dir=node_modules --exclude-dir=.git . | grep -v '^./fab/changes/'` runs
- **THEN** it prints nothing
- **AND** `git diff --stat` shows no file under `fab/changes/` other than this change's own folder

#### R6: Operator brief and context name the transcript lane
`fab/project/operator.md` L2 table SHALL carry a row for "changes what an `rk`/`hexokit` command prints or how it exits" → `just demo <name> --before` with a command list in `app/backend/tests/demo/` (transcript, pasted as text), and its "nothing observable" row SHALL say `No evidence: <reason>`. `fab/project/context.md` § Testing SHALL describe the cli lane next to the web/shell lane paragraphs (inputs dir, rig env, output files, report shape) and add it to the `just demo` bullet; the macOS-only clause there says `No evidence:`. `fab/project/code-quality.md`'s PR-evidence principle line SHALL also mention CLI transcripts.

- **GIVEN** a lane agent reading operator.md L2
- **WHEN** its diff changes `rk` CLI output only
- **THEN** the table tells it to produce a transcript with `just demo <name> --before`, not to write an escape label

### Tooling: `just demo` cli transcript lane

#### R7: Lane routing and inputs
`scripts/demo.sh` SHALL route a name to a `cli` lane when `app/backend/tests/demo/<name>.demo` exists. Command-list format: one shell command per line run via `bash -c`; blank lines and lines whose first non-whitespace character is `#` are skipped. A name present in several lane directories runs all present lanes in one invocation, cli first, with one combined report. The unknown-demo error SHALL list demos from all three directories tagged `(cli)`, `(web)`, `(shell)`. `--desktop-only`/`--mobile-only` SHALL remain web-only flags and error on a name with no web lane. The `justfile` recipe stays a one-liner (Constitution VIII); its comment and `demo.sh`'s header comment and `usage()` describe the cli lane. At least one real demo SHALL be committed under `app/backend/tests/demo/` with stable output (no `--version`, timestamps, or paths that differ run to run).

- **GIVEN** `app/backend/tests/demo/foo.demo` exists and no `foo.demo.ts` exists elsewhere
- **WHEN** `just demo foo` runs
- **THEN** only the cli lane runs — no Playwright, no Xvfb, no `pnpm install`
- **GIVEN** `just demo nosuch`
- **WHEN** it runs
- **THEN** it exits non-zero listing available demos with `(cli)`, `(web)`, `(shell)` tags

#### R8: Isolated rig
Each cli pass SHALL run under a fresh `mktemp -d` scratch dir removed on EXIT (failure included) with: `HOME=rig/home`; `XDG_CONFIG_HOME`, `XDG_STATE_HOME`, `XDG_DATA_HOME`, `XDG_CACHE_HOME` under `rig/home`; `RK_CONFIG_DIR` not inherited (unset or under the rig); `TMUX_TMPDIR=rig/tmux` with `TMUX` and `TMUX_PANE` unset; `E2E_TMUX_FAMILY` (from sourcing `scripts/e2e-env.sh`) and a server name in that `rk-test-e2e-<token>-` family (e.g. `DEMO_TMUX_SERVER`) exported to commands; `RK_PORT` = `PORTPOLICY_SENTINEL` read from `app/backend/internal/portpolicy/ports.env` (21999, never hard-coded) and `RK_HOST=127.0.0.1`; `PATH` = `rig/bin`, then `/usr/bin:/bin`, plus the directories of the caller's `tmux` and `git`; `rig/bin` holding the built binary as `hexokit` with an `rk` symlink plus fake executables (at least `gh`, `gig`, `fab`, `wt`, `code-server`, `claude`, `codex`) printing `fake <name>: <args>`; commands run from `rig/work` via `env -i` with only those variables plus `TERM=xterm-256color`, `LANG=C.UTF-8`, `NO_COLOR=1`, stdin `/dev/null`, under `timeout 10s` (`gtimeout` fallback, no limit if neither exists). EXIT cleanup SHALL kill every tmux server whose socket lies under `rig/tmux`.

- **GIVEN** a command list containing `printenv HOME XDG_CONFIG_HOME XDG_STATE_HOME TMUX_TMPDIR RK_PORT` and `echo "${TMUX:-unset}"`
- **WHEN** the cli lane runs
- **THEN** every printed path lies under the scratch dir, `RK_PORT` is 21999, and `TMUX` prints `unset`
- **AND** after the script exits the scratch dir no longer exists

#### R9: Builds for After and Before
After SHALL copy `configs/tmux/default.conf` to `app/backend/build/tmux.conf` and `go build -ldflags "-X main.version=<git describe>" -o <rig>/bin/hexokit ./cmd/rk` from `app/backend` — no frontend build and no `pnpm install` for a cli-only run. With `--before [<ref>]`, the same build SHALL run in the existing temporary detached worktree at the resolved ref (demo.sh's `resolve_before_ref` and `before_wt`). A cli-only `--before` MUST NOT run the web lane's `pnpm install`. A Before build failure SHALL be reported in the output and never abort the After pass; an After build failure SHALL make the script exit non-zero.

- **GIVEN** `--before <ref>` where `<ref>` does not build
- **WHEN** the cli lane runs
- **THEN** the report says Before was not produced and why, the After transcript is still produced, and the exit status reflects only After

#### R10: Transcript format, outputs and report
Each pass SHALL write a transcript where every command appears as `$ <command>`, then its stdout (newline appended if missing), then `[stderr]` and its stderr only when stderr is non-empty, then `[exit N]`. A non-zero command exit is data, not a script failure. Files: `.demo/<name>-cli.md` without `--before`, `.demo/<name>-before-cli.md` / `.demo/<name>-after-cli.md` with it; a run first removes exactly this run's expected transcript paths so a failed pass never surfaces a stale file. The report SHALL list transcript files under "Recorded:" (or an equivalent produced-files list) and put each transcript in the "Markdown for the PR body:" block in a ```` ```console ```` fence under a Before heading carrying the short SHA and an After heading naming the working tree (alongside that pass's recordings when other lanes ran). Transcripts never appear on the `gh pr edit --attach` line; a cli-only run prints `(nothing to attach)`. Report on stdout, diagnostics on stderr.

- **GIVEN** a command that prints `out` to stdout, `err` to stderr and exits 3
- **WHEN** it is transcribed
- **THEN** the transcript reads `$ <cmd>` / `out` / `[stderr]` / `err` / `[exit 3]`
- **GIVEN** a cli-only `just demo <name> --before`
- **WHEN** it completes
- **THEN** the Markdown block has a `### Before (<sha>)` section and a `### After (working tree)` section each with a console fence, and the attach line says `(nothing to attach)`

#### R11: Fallback if the lane is too large
If apply judges the lane too large (e.g. the rig cannot isolate the rk CLI without code changes, or tests balloon), it SHALL NOT build it; instead the constitution, context.md and operator.md describe hand-made transcripts under the standard's rules (same commands, merge-base build vs PR build, temp HOME/XDG, private `TMUX_TMPDIR`, `RK_PORT=21999`, the R10 transcript shape, PR body saying the `just demo` transcript lane is not yet available), and `fab/backlog.md` gains an item (`- [ ] [xxxx] 2026-12-05: …`) carrying this plan's lane design and the gig reference path (`sahil87/gig scripts/demo.sh`). The choice and reason SHALL be recorded in `## Notes`.

- **GIVEN** apply chose the fallback
- **WHEN** a reviewer reads `## Notes`, the constitution and the backlog
- **THEN** the reason is recorded, the docs describe hand-made transcripts, and a backlog item for the lane exists

#### R12: Lane tests in CI
A `scripts/test-demo.sh` (mirroring `scripts/test-release.sh`) driven by a one-line `just test-demo` recipe SHALL test the lane; `scripts/test-all.sh` SHALL include it as a phase and `.github/workflows/ci.yml`'s backend job (which has Go and tmux) SHALL run `just test-demo`. Tests cover: transcript shape (stdout, `[stderr]` only when non-empty, `[exit N]`, missing trailing newline, comment/blank skipping); isolation (R8 scenario); unknown-name listing with lane tags; `--before <ref>` producing both sections; a non-building ref reporting Before not produced while After still runs; scratch dir removed after exit. `demo.sh` MUST NOT gain test-only seams (Test Integrity); fixtures are real `.demo` files the test places under `app/backend/tests/demo/` and removes on exit (or a copied fixture repo, as `test-release.sh` does).

- **GIVEN** `just test-demo`
- **WHEN** it runs on Linux with Go and tmux
- **THEN** it exits 0 and every case above is asserted

### Non-Goals

- Updating the standard's Conformance section in sahil87/shll — a follow-up in that repo after merge.
- Editing other changes' folders under `fab/changes/` or anything in `fab/changes/archive/` — user decision.
- Transcript demos that need a running daemon — the rig fails closed on `RK_PORT=21999`; commands that need the daemon show that failure honestly.
- Recording transcripts as GIF/video (gig's `.tape` lane) — hexokit's visual lanes are Playwright/Xvfb.

### Design Decisions

#### Transcript lane lives in demo.sh, routed by input location
**Decision**: Add a `cli` lane to `scripts/demo.sh`, selected when `app/backend/tests/demo/<name>.demo` exists; all present lanes run in one invocation, cli first.
**Why**: Matches the standard's single `just demo <name> [--before [<ref>]]` interface and hexokit's existing by-location lane routing; gig's demo.sh proves the transcript shape.
**Rejected**: Hand-made transcripts only — leaves the standard's interface unmet for CLI evidence and invites inconsistent rigs.
*Introduced by*: 261205-eq6q-adopt-pr-evidence-standard

#### Sentinel port and private TMUX_TMPDIR isolate the CLI rig
**Decision**: Commands run with `RK_PORT` set to the port policy's fail-closed sentinel and a per-run `TMUX_TMPDIR`, under `env -i`.
**Why**: direnv exports a live `RK_PORT` on dev boxes, and rk resolves `-L` names inside `TMUX_TMPDIR`, so these two settings make reaching the live daemon or the user's tmux server impossible by construction.
**Rejected**: Reusing the e2e rig's dev server — the CLI lane needs no daemon or browser, and starting one would cost minutes per demo.
*Introduced by*: 261205-eq6q-adopt-pr-evidence-standard

## Tasks

### Phase 1: Governance and docs

- [x] T001 Rewrite `### PR Evidence` in `fab/project/constitution.md` per the intake's proposed wording: pointer sentence, kept hexokit rules, CLI-transcript rule naming `just demo` + `app/backend/tests/demo/`, macOS-only `No evidence:` escape; remove restated rules and the CLI exemption <!-- R1 -->
- [x] T002 Bump the Governance line in `fab/project/constitution.md` to `**Version**: 3.0.0 | **Ratified**: 2026-03-02 | **Last Amended**: 2026-12-05` <!-- R4 -->
- [x] T003 [P] Rename `No recording:` → `No evidence:` in the 10 `fab/plans/sahil/*.md` files, rewording CLI-output steps to require Before/After transcripts per R5 <!-- R5 -->
- [x] T004 [P] Update `fab/project/operator.md` L2 (new CLI-transcript row, `No evidence:` row, paste-transcripts-as-text note) and `fab/project/code-quality.md` PR-evidence principle line <!-- R6 -->

### Phase 2: Transcript lane

- [x] T005 Add the cli lane to `scripts/demo.sh`: lane detection for `app/backend/tests/demo/<name>.demo`, three-directory unknown-demo listing with tags, web-only flag guard, header comment and `usage()` <!-- R7 -->
- [x] T006 Implement the cli rig in `scripts/demo.sh` (scratch dir, env, fake CLIs, PATH, sentinel port from ports.env, private TMUX_TMPDIR + family server name, EXIT cleanup killing rig tmux servers) <!-- R8 --> <!-- rework: rig must stub service managers (launchctl/systemctl) and other machine-mutating CLIs; teardown must resolve tmux with the same PATH as the commands -->
- [x] T007 Implement After/Before builds in `scripts/demo.sh` (tmux.conf copy, `go build` into rig bin with `rk` symlink, reuse `before_wt`, skip `pnpm install` when no web lane, Before failure reported, After failure fatal) <!-- R9 --> <!-- rework: bare --before must use the base branch's remote-tracking ref (origin/<base>) before the local branch, which can be stale -->
- [x] T008 Implement transcript writing, stale-file sweep, and report integration (produced-files list, console fences under Before/After headings with SHA, no attach entries) in `scripts/demo.sh` <!-- R10 -->
- [x] T009 Commit at least one stable demo at `app/backend/tests/demo/<name>.demo` and update the `justfile` comment above `demo *args:` (recipe stays one line) <!-- R7 -->

### Phase 3: Tests and wiring

- [x] T010 Add `scripts/test-demo.sh` covering transcript shape, isolation, unknown-name listing, `--before <ref>`, non-building ref, and scratch cleanup; add one-line `test-demo` recipe in `justfile` <!-- R12 -->
- [x] T011 Wire `test-demo` into `scripts/test-all.sh` phases and the backend job of `.github/workflows/ci.yml` <!-- R12 -->
- [x] T012 Run `just test-demo`, `just lint`, and a manual `just demo <committed-name> --before` and fix failures <!-- R12 -->

### Phase 4: Context docs and sweep

- [x] T013 Update `fab/project/context.md` § Testing: cli lane in the `just demo` bullet, a cli-lane paragraph, `No evidence:` in the macOS clause <!-- R6 -->
- [x] T014 Re-grep the repo for `No recording` (excluding `fab/changes/`, `node_modules`, `.git`); fix remaining non-memory hits (memory files are hydrate's), confirm no other change folder was edited <!-- R5 -->
- [x] T015 **N/A**: The CLI lane ships. If the lane was judged too large instead of T005–T012: apply the R11 fallback (hand-made transcript wording in constitution/context/operator, backlog item, reason in `## Notes`) <!-- R11 -->

## Execution Order

- T005 → T006 → T007 → T008 (same file, layered); T009 can follow T005.
- T010–T012 follow T008. T001 and T013 wording depends on whether the lane ships (T015 replaces T005–T012 only on fallback).

## Acceptance

### Functional Completeness

- [x] A-001 R1: § PR Evidence opens with one pointer sentence to the pr-evidence standard naming the shared contract items, and contains none of the removed restated rules
- [x] A-002 R2: Every hexokit-specific rule listed in R2 is present with its original MUST/SHALL strength
- [x] A-003 R3: § PR Evidence requires Before/After transcripts for `rk`/`hexokit` output/exit changes and names how to produce them; no CLI exemption remains
- [x] A-004 R4: Governance line reads version 3.0.0, Ratified 2026-03-02, Last Amended 2026-12-05
- [x] A-005 R5: No `No recording` hit remains outside `fab/changes/`, `node_modules`, `.git` (memory files included after hydrate)
  - Review verification. The repo sweep found three legacy labels, all in the two memory files assigned to hydrate.
  - Hydrate verification. The memory tree and tracked files outside the change folders contain no legacy labels.
- [x] A-006 R6: operator.md L2 has the CLI-transcript row and a `No evidence:` row; context.md documents the cli lane; code-quality.md mentions CLI transcripts
- [x] A-007 R7: `just demo <name>` with only `app/backend/tests/demo/<name>.demo` runs the cli lane alone; a committed stable demo exists; justfile recipe is still one line
- [x] A-008 R8: The rig env matches R8 (verified by `test-demo.sh`'s isolation case)
- [x] A-009 R9: After builds rk from the working tree without frontend/pnpm; `--before` builds the base in the temp worktree
  - `just demo cli-completion --before` built both transcripts. Its Before heading matched the independently computed merge base with `origin/main`, `3476b1f2`. The explicit-ref and configured release-branch cases also passed.
- [x] A-010 R10: Transcript shape, file names, Markdown block and attach line match R10
- [x] A-011 R12: `just test-demo` passes and runs in `scripts/test-all.sh` and the CI backend job

### Behavioral Correctness

- [x] A-012 R5: Plan steps that change CLI output now require transcripts rather than an escape label
- [x] A-013 R7: Existing web and shell lane behavior (routing, sweeps, Markdown, attach line, shell-path warning) is unchanged for names without a `.demo` command list

### Removal Verification

- [x] A-014 R3: The "internal backend/CLI behavior … exempt" sentence is gone from the constitution, context.md, operator.md and memory
  - Review verification. The three project documents pass. docs/memory/run-kit/architecture/testing.md:104 still exempts CLI-only changes. R5 assigns that edit to hydrate.
  - Hydrate verification. Testing memory requires Before/After transcripts for CLI output and exit changes, matching the project documents.
- [x] A-015 R5: No file under `fab/changes/` other than this change's folder is modified

### Scenario Coverage

- [x] A-016 R10: A test asserts the stdout/`[stderr]`/`[exit N]` shape including a non-zero exit and missing trailing newline
- [x] A-017 R9: A test asserts that a non-building `--before` ref reports Before not produced while After completes

### Edge Cases & Error Handling

- [x] A-018 R8: The scratch dir and any rig tmux server are gone after the script exits, including on failure
  - `just test-demo` on Linux verified that both private tmux servers exited and the scratch directory was removed on success and failure. Teardown exercised a tmux wrapper that requires the rig's extended PATH.
- [x] A-019 R7: Unknown-name error lists demos from all three directories with lane tags; `--desktop-only` on a cli-only name errors

### Code Quality

- [x] A-020 Pattern consistency: New demo.sh code follows the script's existing structure (named constants, `run_pass`-style functions, explicit paths, no globs over `.demo/`)
- [x] A-021 No unnecessary duplication: `resolve_before_ref`, `before_wt`, name/ref validation and the report printer are reused, not copied
- [x] A-022 Thin justfile: new recipes are one-liners delegating to `scripts/`
- [x] A-023 Comments state constraints, not narration or change IDs
- [x] A-024 Test Integrity: `demo.sh` has no test-only environment seams

### Security

- [x] A-025 R8: Commands run under `env -i` with no inherited credentials or live `RK_PORT`; transcripts cannot reach the user's daemon or tmux server
  - The isolation fixture verified the sentinel port, private tmux directory, cleared credentials and resolution of both service managers to rig stubs. Source inspection confirmed the macOS autostart backend resolves `launchctl` through that PATH.

## Notes

- Check items as you review: `- [x]`
- All acceptance items must pass before `/fab-continue` (hydrate)
- If an item is not applicable, mark checked and prefix with **N/A**: `- [x] A-NNN **N/A**: {reason}`
- Fallback items (T015, R11) are N/A when the lane ships; T005–T012 and A-007–A-011, A-013, A-016–A-019 become N/A under the fallback.
- Apply built the CLI lane. `just test-demo`, `just lint`, and `just demo cli-completion --before` passed. A fixture with stub visual runners verified shared-name routing, the combined report, media attachments, scoped output cleanup, and the shell-path warning.
- The three old-label references in `docs/memory/run-kit/architecture/testing.md` and `docs/memory/run-kit/desktop-shell.md` are in scope for hydrate.

## Deletion Candidates

- None — this change adds new functionality without making existing code redundant.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Confident | Lane tests use a `scripts/test-demo.sh` + `just test-demo` pair wired into test-all.sh and the CI backend job | Mirrors the `test-release.sh` / `just test-release` precedent; the backend job already has Go and tmux | S:60 R:85 A:80 D:70 |
| 2 | Confident | `fab/project/code-quality.md`'s PR-evidence principle line is updated to mention CLI transcripts | Request covers "skill and docs prose"; code-quality.md restates the evidence rule for apply/review | S:60 R:90 A:80 D:75 |
| 3 | Certain | Report headings become `### Before (<sha>)` / `### After (working tree)` for all lanes | Standard requires each section to identify what it was built from | S:80 R:85 A:85 D:80 |

3 assumptions (1 certain, 2 confident, 0 tentative).
