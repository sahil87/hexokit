# Plan: CI Safety Gates — Lint + Race Over the Whole Suite

**Change**: 261202-whgl-ci-lint-race-gates
**Intake**: `intake.md`

## Requirements

### Tooling: Backend lint gate

#### R1: golangci-lint v2 configuration
`app/backend/.golangci.yml` SHALL exist in golangci-lint v2 format (`version: "2"`) with
`linters.default: none` and exactly these linters enabled: `govet`, `staticcheck`, `unused`,
`ineffassign`, `exhaustive`, `errcheck`. staticcheck SHALL run correctness checks with the style
families off (`checks: ["all", "-ST*", "-S1*", "-QF*"]`). `exhaustive` SHALL set
`default-signifies-exhaustive: true`. errcheck SHALL NOT report the plan's excluded families —
`fmt.Fprint*`, any `Close`, `os.Remove`/`os.RemoveAll`, writes to `http.ResponseWriter` /
`bytes.Buffer`, `(*os.Process).Kill`, and the `Set*Deadline` family — expressed with the v2
`linters.exclusions.presets: [std-error-handling]` preset (which covers `.*Close`, `.*Flush`,
`os.Remove(All)?`, `.*print(f|ln)?`, `os.(Un)?Setenv`) plus `linters.settings.errcheck.exclude-functions`
for the remainder. errcheck SHALL NOT run on `*_test.go` files (a `linters.exclusions.rules` entry
`path: _test\.go` / `linters: [errcheck]`); every other linter runs on tests. `issues.max-issues-per-linter`
and `issues.max-same-issues` SHALL be `0` so no finding is hidden. The file SHALL pass
`golangci-lint config verify`.

- **GIVEN** the config at the pinned version
- **WHEN** `golangci-lint config verify` runs in `app/backend/`
- **THEN** it exits 0
- **AND** a deliberately introduced `switch` over a typed enum with a missing case and no `default` is reported by `exhaustive`

A probe run of this shape (golangci-lint v2.15.0, built with go1.27.4) against `main` at 3162e692
took ~15 s and reported 76 findings with the preset alone: errcheck 42 (11 non-test, 31 test),
exhaustive 8, ineffassign 5, staticcheck 3, unused 18, govet 0. With the test-file errcheck rule
the expected baseline is **45**: 11 errcheck + 8 exhaustive + 5 ineffassign + 3 staticcheck + 18 unused.

#### R2: `just lint` → `scripts/lint.sh` with a pinned version
`scripts/lint.sh` SHALL hold the pinned version in one variable (`GOLANGCI_LINT_VERSION=v2.15.0`),
install exactly that version when the resolved binary is missing or reports a different version,
and run `golangci-lint run ./...` from `app/backend/`, exiting non-zero on any finding. Install is
`GOBIN=<repo>/.cache/bin go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@$GOLANGCI_LINT_VERSION`
(or an equivalent repo-local, gitignored tool dir) so the binary is built by the same toolchain that
builds the module and never depends on a global install. The `justfile` SHALL gain a one-line
`lint: _ensure-tmux-conf` recipe under `# ─── Quality ───` delegating to `scripts/lint.sh`
(the `_ensure-tmux-conf` dependency is required — `build/embed.go` embeds `build/tmux.conf`, and
without it typecheck fails before any linter runs).

- **GIVEN** a fresh checkout with no golangci-lint installed
- **WHEN** `just lint` runs
- **THEN** the pinned version is installed into the repo-local tool dir and the lint runs
- **AND** a second run reuses the installed binary without reinstalling

- **GIVEN** a different golangci-lint version on `PATH`
- **WHEN** `just lint` runs
- **THEN** the pinned version is used, not the one on `PATH`

### Backend: Baseline cleanup

#### R3: Non-exhaustive switches become explicit
Each of the 8 switches `exhaustive` reports SHALL list the missing values as explicit cases with a
one-line comment stating why the case is a no-op (or what it does). No `default` is added to silence
the check, and runtime behavior is unchanged. Locations (relative to `app/backend/`):
`api/codeserver.go:33` (EnsureAlreadyRunning, EnsureNoPort, EnsureStarted),
`cmd/rk/code_server.go:376` (EnsureNoPort, EnsureInstallJobSpawned),
`internal/autopilot/execute.go:21` (ActionWait), `internal/daemon/ghhooks.go:171` (ghhooks.AdminNo),
`internal/prstatus/prstatus_detect.go:747` and `:772` (outcomeUnchanged, outcomeTransient,
outcomeUnauthorized), `internal/tmux/reaper.go:280` (ReapActionSkip),
`internal/tmux/tmux.go:419` (ConfManagedCurrent, ConfHandEdited).

- **GIVEN** a switch that previously fell through silently for value V
- **WHEN** V is written as an explicit empty case with a comment
- **THEN** the function's behavior for V is identical (no statement executes that did not before)

#### R4: Dead and ineffective code removed
The 18 `unused` findings SHALL be deleted (all but one are test helpers; the non-test one is
`internal/tmux/tmux.go:1714` const `listWindowsLegacyPresentRootField`). The 5 `ineffassign` findings
(`internal/mcp/schema.go:94` `name`, `internal/tabaddr/tabaddr.go:91` `pos`,
`internal/codeserver/install_test.go:63`, `internal/remote/connect_test.go:233,254`) and 3
`staticcheck` findings (`api/tunnel_ws_test.go:196` SA1019 deprecated `websocket.NewClient`,
`internal/codeworkspace/codeworkspace_test.go:136` SA4006, `internal/present/present_test.go:25`
SA4000 self-comparison) SHALL be fixed so that the code does what it evidently meant — e.g. a test
that compared an expression with itself SHALL compare the intended pair, and a dead assignment in
production code SHALL be removed only after confirming the value is genuinely unneeded (if it reveals a
real bug, fix the bug). A `//nolint:<linter> // <reason>` is permitted only where the fix would be
worse than the finding (e.g. a deprecated API the test deliberately exercises), and MUST carry the reason.

- **GIVEN** `internal/present/present_test.go:25` compares an expression with itself
- **WHEN** it is fixed
- **THEN** the assertion compares actual vs expected and the test still passes

#### R5: Unchecked production errors handled
The 11 non-test errcheck findings SHALL each be handled (return/log the error) or assigned to `_ =`
with a one-line comment giving the reason it is safe to drop: `internal/cron/lock.go:33`
(`syscall.Flock` unlock), `internal/updatecheck/updatecheck.go:277,286,449,485` (`c.checkOnce`),
`internal/push/send.go:90` (`io.Copy`), `cmd/rk/gui_supervise.go:472,586,590` (receives of an error
value from a channel), `api/router.go:1340` (`json.Encoder.Encode` to a ResponseWriter),
`internal/mcp/http.go:51` (`io.WriteString` to a ResponseWriter). Observable behavior SHALL be
preserved or made strictly more correct (e.g. logging a failure that was silently dropped);
no new error is propagated where callers would now fail a path that previously succeeded.

- **GIVEN** `updatecheck`'s background loop calls `c.checkOnce` and ignored its error
- **WHEN** the finding is fixed
- **THEN** the loop still continues after a failed check (behavior unchanged), with the drop explicit

### CI: Race detector over the whole suite

#### R6: `test-backend-race` covers the whole suite
`justfile` `test-backend-race` SHALL run `cd app/backend && go test -race ./...` and its comment
SHALL describe whole-suite scope. `test-backend` SHALL stay `go test ./...` (plain).

- **GIVEN** the change is applied
- **WHEN** `just test-backend-race` runs on a dev box
- **THEN** every backend package runs under `-race` and the run is green (0 races)

#### R7: Environment-independent backend suite
`cmd/rk TestPortPinRowRealPolicyValues` (`app/backend/cmd/rk/doctor_test.go:2791`) SHALL pass on a
developer machine with a live rk daemon/config as well as on CI. If it fails because
`runDoctorChecks()` reads live state the test does not isolate (e.g. `XDG_*` dirs, a running daemon on
the default port, `RK_*` env), the fix SHALL be test-side isolation only (Constitution § Test
Integrity: implementation code is not bent to suit a fixture). If the failure turns out to be a real
implementation bug, fix the implementation per the spec instead and record that in `## Assumptions`.

- **GIVEN** a developer box with a running rk daemon and a real `~/.config/hexokit/config.yaml`
- **WHEN** `go test ./cmd/rk -run TestPortPinRowRealPolicyValues` runs (with and without `-race`)
- **THEN** it passes

#### R8: CI `backend` job: lint step + one race run
`.github/workflows/ci.yml` job `backend` SHALL replace the two steps `Run backend tests`
(`just test-backend`) and `Run api package tests under -race` (`just test-backend-race`) with a single
`Run backend tests under -race` step (`just test-backend-race`), and SHALL gain a `Lint` step
(`just lint`) before the tests. The job id `backend` SHALL be kept (the `ci-gate` job's `needs:`
references it). Existing comments in the job SHALL be updated to match (the "api package owns the SSE
hub's concurrency surface" comment no longer applies). If the job's wall time exceeds ~5 min after the
change, the race run SHALL be split into its own job added to `ci-gate`'s `needs:` — otherwise it stays
in `backend`.

- **GIVEN** a PR that introduces a data race in any backend package
- **WHEN** CI runs
- **THEN** the `backend` job fails
- **AND** a PR that introduces a `switch` with a missing case and no `default` fails the `Lint` step

### Docs: Project rules

#### R9: code-quality and code-review rules
`fab/project/code-quality.md` § Verification SHALL list `just lint` as gate **0** (before Go tests),
and note that CI runs the backend suite under `-race` (`just test-backend-race`).
`fab/project/code-review.md` § Project-Specific Review Rules SHALL gain: a new `switch` over a typed
enum must pass `exhaustive` — list every case (a no-op case carries a one-line comment), and a
`//exhaustive:ignore` or `//nolint` needs a stated reason.

- **GIVEN** an agent reading code-quality.md before completing a change
- **WHEN** it walks § Verification
- **THEN** `just lint` is the first gate

### Non-Goals

- Typed closed sets, `Parse*` functions, `//exhaustive:enforce` — plan C2
- nilaway — plan C3 (advisory only, never a gate)
- Style linters (`ST*`, `S1*`, `QF*`, `gocritic`, `revive`) and frontend lint
- Adding `lint` to `just verify` or `scripts/test-all.sh` — not in the plan's C1 brief

### Design Decisions

#### Lint runner and exhaustiveness rule
**Decision**: golangci-lint v2 at a pinned version, one config at `app/backend/.golangci.yml`, `exhaustive` with `default-signifies-exhaustive: true`, run by `just lint` → `scripts/lint.sh` and a CI step in the `backend` job.
**Why**: one runner, one config, one version for every analyzer; a `default` counting as exhaustive matches Rust's `match` + `_ =>` and avoids churning 17 working switches — strictness is added per-enum in C2 via `//exhaustive:enforce`.
**Rejected**: standalone staticcheck/errcheck invocations (several versions and configs to keep in step); global strict exhaustiveness (churn with no bug payoff).
*Introduced by*: 261202-whgl-ci-lint-race-gates

#### Pinned linter built from source with the module's toolchain
**Decision**: `scripts/lint.sh` installs the pinned version via `go install …/v2/cmd/golangci-lint@<pin>` into a repo-local gitignored tool dir.
**Why**: a prebuilt golangci-lint binary built by an older Go can refuse a module whose Go version is newer than its own; building with the local/CI toolchain avoids that and needs no extra CI action or network-fetched binary.
**Rejected**: `golangci/golangci-lint-action` (CI-only, diverges from local); a global `go install` (unpinned in practice, pollutes the developer's GOPATH/bin).
*Introduced by*: 261202-whgl-ci-lint-race-gates

#### errcheck exclusions: std-error-handling preset, tests exempt
**Decision**: errcheck uses golangci v2's `std-error-handling` exclusion preset plus explicit `exclude-functions`, and does not run on `*_test.go`.
**Why**: the plan's exclusion list (Close, Remove, Fprint, writes, Kill, deadlines) targets concrete types (`*websocket.Conn`, `*gzip.Writer`, …) that an `(io.Closer).Close` entry does not match; the preset expresses "any Close" directly. Ignored errors in tests are mostly fake-server plumbing where a failure surfaces as a failed assertion anyway — the plan's baseline of 9 real hits was measured on non-test code.
**Rejected**: enumerating every concrete `Close` method (brittle); linting tests for errcheck (31 noise findings, no bug payoff).
*Introduced by*: 261202-whgl-ci-lint-race-gates

#### CI runs the whole suite once, under -race
**Decision**: CI's `backend` job runs `just test-backend-race` (`go test -race ./...`) in place of the plain run; `just test-backend` stays plain for fast local iteration.
**Why**: 0 races today across the whole suite and ~2 min locally; replacing (not adding) keeps CI from running the suite twice.
**Rejected**: race on `api/...` only (leaves every other package's concurrency unchecked); running both plain and race (doubles backend CI time).
*Introduced by*: 261202-whgl-ci-lint-race-gates

## Tasks

### Phase 1: Setup

- [x] T001 Create `app/backend/.golangci.yml` per R1 (v2 format, the six linters, staticcheck checks, `default-signifies-exhaustive: true`, `std-error-handling` preset, `exclude-functions` for `(*os.Process).Kill`, `bytes.Buffer` writes and the `Set*Deadline` methods actually used — gorilla `*websocket.Conn` and `net.Conn` — plus the `_test.go` errcheck exclusion rule, `max-issues-per-linter: 0`, `max-same-issues: 0`). Verify with `golangci-lint config verify` <!-- R1 -->
- [x] T002 Create `scripts/lint.sh` (`#!/usr/bin/env bash`, `set -euo pipefail`, `GOLANGCI_LINT_VERSION=v2.15.0`, repo-local install dir added to `.gitignore` if not already ignored, version check, `cd app/backend && golangci-lint run ./...`) and add the `lint: _ensure-tmux-conf` one-liner recipe to `justfile` § Quality. Run `just lint` and confirm it reproduces the ~45-finding baseline <!-- R2 -->

### Phase 2: Core Implementation

- [x] T003 [P] Make the 8 `exhaustive` switches explicit per R3 in `api/codeserver.go`, `cmd/rk/code_server.go`, `internal/autopilot/execute.go`, `internal/daemon/ghhooks.go`, `internal/prstatus/prstatus_detect.go` (2), `internal/tmux/reaper.go`, `internal/tmux/tmux.go` — read each switch and its enum first; comment states why each added case is a no-op <!-- R3 -->
- [x] T004 [P] Delete the 18 `unused` symbols and fix the 5 `ineffassign` + 3 `staticcheck` findings per R4 (files listed in R4); investigate each production finding (`internal/mcp/schema.go:94`, `internal/tabaddr/tabaddr.go:91`, `internal/tmux/tmux.go:1714`) for a hidden bug before removing <!-- R4 -->
- [x] T005 [P] Fix the 11 non-test errcheck findings per R5 in `internal/cron/lock.go`, `internal/updatecheck/updatecheck.go`, `internal/push/send.go`, `cmd/rk/gui_supervise.go`, `api/router.go`, `internal/mcp/http.go` <!-- R5 -->
- [x] T006 Run `just lint` until it exits 0; run `just test-backend` to confirm the cleanup changed no behavior <!-- R1 -->

### Phase 3: Integration & Edge Cases

- [x] T007 Investigate `TestPortPinRowRealPolicyValues` (`app/backend/cmd/rk/doctor_test.go:2791`) — run it with and without `-race`; if it fails on this box, find the un-isolated live state `runDoctorChecks()` reads and isolate it in the test (R7). If it passes, record that in `## Assumptions` <!-- R7 -->
- [x] T008 Change `justfile` `test-backend-race` to `cd app/backend && go test -race ./...` with an updated comment; run `just test-backend-race` and confirm the whole suite is green with 0 races; record wall time <!-- R6 -->
- [x] T009 Update `.github/workflows/ci.yml` `backend` job per R8: add `Lint` step (`just lint`) after `Install tmux`; replace the plain-test and api-race steps with one `Run backend tests under -race` step (`just test-backend-race`); update comments; keep job id `backend`. Validate YAML (e.g. `python3 -c 'import yaml,sys; yaml.safe_load(open(".github/workflows/ci.yml"))'`) <!-- R8 -->

### Phase 4: Polish

- [x] T010 [P] Update `fab/project/code-quality.md` § Verification (gate 0 `just lint`; CI runs backend suite under `-race`) and `fab/project/code-review.md` § Project-Specific Review Rules (exhaustive rule) per R9 <!-- R9 -->

## Execution Order

- T001 → T002 → (T003, T004, T005 in parallel) → T006
- T007 before T008 (the race run should already be environment-clean)
- T009 after T002 and T008 (both recipes it calls must exist in final form)

## Acceptance

### Functional Completeness

- [x] A-001 R1: `app/backend/.golangci.yml` exists, is v2 format, enables exactly govet/staticcheck/unused/ineffassign/exhaustive/errcheck, and passes `golangci-lint config verify`
- [x] A-002 R2: `scripts/lint.sh` pins one version in one variable, installs it repo-locally when absent or mismatched, and `just lint` is a one-line recipe delegating to it
- [x] A-003 R3: all 8 previously non-exhaustive switches list every enum value explicitly, each added no-op case carrying a one-line comment
- [x] A-004 R4: the 18 unused symbols are gone and the ineffassign/staticcheck findings are fixed (no blanket `//nolint`)
- [x] A-005 R5: the 11 non-test errcheck findings are handled or `_ =`-assigned with a reason comment
- [x] A-006 R6: `just test-backend-race` runs `go test -race ./...`; `just test-backend` remains plain `go test ./...`
- [x] A-007 R8: ci.yml `backend` job has a `Lint` step and exactly one backend test step (under `-race`); job id `backend` unchanged and `ci-gate` still depends on it
- [x] A-008 R9: code-quality.md lists `just lint` as gate 0; code-review.md carries the exhaustive-switch rule

### Behavioral Correctness

- [x] A-009 R3: no switch gained a `default` and no behavior changed for any previously-unlisted value
- [x] A-010 R5: error-handling fixes preserve prior control flow (no previously-succeeding path now fails)

### Scenario Coverage

- [x] A-011 R1: `just lint` exits 0 on the final tree
- [x] A-012 R6: `just test-backend-race` is green on the final tree (0 races reported)
- [x] A-013 R7: `TestPortPinRowRealPolicyValues` passes locally with and without `-race`, or the plan records why it already did

### Edge Cases & Error Handling

- [x] A-014 R2: `just lint` works with no prior golangci-lint install and with a different version on `PATH` (pinned one wins); the install dir is gitignored
- [x] A-015 R7: any isolation fix is test-side only, unless a genuine implementation bug was found and recorded

### Code Quality

- [x] A-016 Pattern consistency: `scripts/lint.sh` follows sibling `scripts/*.sh` conventions (`#!/usr/bin/env bash`, `set -euo pipefail`); justfile recipe is a one-liner (Constitution VIII)
- [x] A-017 No unnecessary duplication: no second lint config or version pin anywhere (CI uses `just lint`)
- [x] A-018 Comments state constraints, not narration: added case/`_ =` comments explain why a value is ignored, with no change IDs or reviewer-addressed prose
- [x] A-019 Readability over cleverness: cleanup edits are minimal and local; no unrelated refactors ride along

## Notes

- Check items as you review: `- [x]`
- All acceptance items must pass before `/fab-continue` (hydrate)
- If an item is not applicable, mark checked and prefix with **N/A**: `- [x] A-NNN **N/A**: {reason}`
- Probe-run artifacts (draft config + full findings list) from plan generation are not committed; re-run `just lint` after T002 for the authoritative list.
- `build/tmux.conf` is a gitignored copy made by `_ensure-tmux-conf`; lint fails typecheck without it.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Confident | Pin golangci-lint v2.15.0 | Newest v2 release at plan time; builds and verifies against this module with go1.27.4 (probe run) | S:70 R:90 A:80 D:70 |
| 2 | Confident | errcheck exclusions via the `std-error-handling` preset + `exclude-functions` | `(io.Closer).Close` does not match concrete-type Close calls (probe: 163 → 42 hits with the preset); preset matches the plan's intent | S:70 R:90 A:80 D:70 |
| 3 | Confident | errcheck does not run on `*_test.go` | Plan's "9 real" baseline was non-test only; 31 test hits are fake-server plumbing | S:65 R:90 A:70 D:65 |
| 4 | Certain | `lint` recipe depends on `_ensure-tmux-conf` | Probe: typecheck fails on `build/embed.go` without `build/tmux.conf`; same dep `test-backend` uses | S:90 R:95 A:95 D:90 |
| 5 | Confident | Install via `go install` into a repo-local gitignored dir | Carried from intake assumption 9; avoids toolchain-version mismatch and global pollution | S:60 R:85 A:70 D:60 |
| 6 | Confident | `just verify` / `scripts/test-all.sh` unchanged | Carried from intake assumption 10; not in the C1 brief | S:55 R:90 A:65 D:60 |
| 7 | Certain | Actual baseline is 45 findings (11 errcheck, 8 exhaustive, 5 ineffassign, 3 staticcheck, 18 unused) vs the plan's standalone-tool counts | golangci-lint dedupes overlapping SA4006/ineffassign checks; the linter output is authoritative | S:75 R:90 A:80 D:80 |
| 8 | Certain | `TestPortPinRowRealPolicyValues` failed on this box with and without `-race` because `runDoctorChecks()` read the real `$HOME`: the `tmux-guard shim` check fails the report when the rk shim is installed but another tmux precedes it on PATH. Fixed test-side with `t.Setenv("HOME", t.TempDir())`; no implementation bug | Reproduced and isolated the failing check; passes with and without `-race` after the fix; CI has no shim so it already passed there | S:90 R:90 A:90 D:85 |
| 9 | Confident | `scripts/lint.sh` always runs the repo-local binary at `.cache/bin/golangci-lint` (already covered by the `.cache` gitignore entry), reinstalling when `golangci-lint version` differs from the pin | The PATH copy is never consulted, so a different version on PATH cannot win | S:75 R:90 A:80 D:70 |
| 10 | Confident | The unused `listWindowsLegacyPresentRootField` const is deleted and replaced by a two-line comment that offset +9 is the retired present-root slot (read via `parseWindows`'s own offset) | The const was never referenced; the comment keeps the positional gap explained | S:70 R:90 A:80 D:70 |
| 11 | Confident | Channel receives in `cmd/rk/gui_supervise.go` become `_ = <-ch` / `case _ = <-ch:` with a reaping-only comment; `updatecheck` ambient callers use `_, _ = c.checkOnce(...)` | errcheck has no channel-specific exclusion; ignoring is the pre-existing behavior, now explicit | S:70 R:90 A:75 D:70 |
| 12 | Confident | `api/tunnel_ws_test.go` replaces deprecated `websocket.NewClient` with a `websocket.Dialer{NetDialContext}` over the tunnel conn instead of a `//nolint` | Same handshake over the same conn without the deprecation; test passes under -race | S:70 R:90 A:75 D:70 |
| 13 | Confident | The CI job display name `Backend (go test)` is kept | Branch protection may reference the check name; the job id is what `ci-gate` needs | S:60 R:90 A:70 D:65 |

13 assumptions (3 certain, 10 confident, 0 tentative).
