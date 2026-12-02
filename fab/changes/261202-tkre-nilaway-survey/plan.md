# Plan: Nilaway Survey — One-Off Nil-Safety Triage of the Go Backend

**Change**: 261202-tkre-nilaway-survey
**Intake**: `intake.md`

## Requirements

### Tooling: One-off nilaway run

#### R1: Run nilaway over non-test `rk` code, out-of-module
The survey SHALL run `nilaway -include-pkgs=rk -test=false ./...` from `app/backend/` with nilaway installed into a scratch `GOBIN` (never a global install, never a `go.mod` tool dependency). The resolved nilaway version and the commit the run was taken on MUST be recorded. `go.mod`, `go.sum`, `.golangci.yml`, `scripts/`, `justfile`, and `.github/workflows/` MUST NOT change.

- **GIVEN** the branch tree at HEAD
- **WHEN** nilaway is run as above
- **THEN** every reported diagnostic is captured to a scratch file, the version (`go version -m`) is recorded
- **AND** `git diff main -- app/backend/go.mod app/backend/go.sum app/backend/.golangci.yml justfile scripts .github` shows nothing introduced by this change

### Triage: Classification of every report

#### R2: Each report is classified Real, Latent, or False positive after reading the site
Every diagnostic SHALL be assigned exactly one class per the intake's table. Real and Latent classifications MUST be based on reading the reported nil source and dereference site, not the message alone.

- **GIVEN** the captured nilaway output
- **WHEN** triage completes
- **THEN** the per-class counts sum to the total report count
- **AND** each Real/Latent entry names its site (`file:line`) and the nil source → dereference flow (Real) or the implicit contract (Latent)

### Fixes: Real nil paths

#### R3: Real findings are fixed minimally, each with a regression test
Each Real finding SHALL be fixed with the smallest change that removes the panic and gives the nil case the behavior the surrounding code already implies. Each fix MUST carry a Go unit test in the package's `*_test.go` that drives the nil path (and would panic without the fix). No production hook may be added solely to enable a test. Latent and False-positive sites MUST NOT be changed, and no suppression annotations are added.

- **GIVEN** a Real finding at `pkg/file.go:NN`
- **WHEN** the fix lands
- **THEN** a test feeding the nil-producing input passes and no longer panics
- **AND** `just lint` and `just test-backend` pass

- **GIVEN** triage finds zero Real findings
- **WHEN** apply completes
- **THEN** no backend source file is modified by this change

### Reporting: PR body survey

#### R4: The survey result is recorded in the PR body
The PR body SHALL carry the `## nilaway survey` section in the intake's shape (tool + version + command, tree commit, total vs plan baseline 62, class-count table, Real-fixed table, Latent table, False-positive-by-category table) and a `No recording:` line (unless a Real fix is UI-observable). The raw output MUST NOT be committed. The survey text is staged in `fab/changes/261202-tkre-nilaway-survey/survey.md` so ship can paste it into the PR body.

- **GIVEN** triage is complete
- **WHEN** the PR is finalized
- **THEN** its body contains the survey tables with counts matching the triage

### Non-Goals

- A CI gate, golangci-lint plugin, `just` recipe, or script for nilaway — plan decision "advisory only, never a gate"
- Reshaping code to silence false positives or latent reports
- Memory/spec updates

### Design Decisions

#### Survey staged as a change-folder file
**Decision**: Write the survey tables to `fab/changes/261202-tkre-nilaway-survey/survey.md`, then paste them into the PR body at ship.
**Why**: The PR body is assembled by `/git-pr` at ship; staging the text in the change folder keeps it reviewable by the review stage and survives into the archive alongside the intake.
**Rejected**: Committing the raw nilaway output — goes stale immediately (intake §4).
*Introduced by*: 261202-tkre-nilaway-survey

## Tasks

### Phase 1: Setup

- [x] T001 Install nilaway into a scratch GOBIN, run `nilaway -include-pkgs=rk -test=false ./...` in `app/backend/`, capture output to the scratch dir, record the resolved version and HEAD sha <!-- R1 -->

### Phase 2: Core Implementation

- [x] T002 Triage every report into Real / Latent / False positive by reading each site; write the classification tables to `fab/changes/261202-tkre-nilaway-survey/survey.md` <!-- R2 -->
- [x] T003 Fix each Real finding minimally in its `app/backend/**` file and add a regression test in the package's `*_test.go` (skip when zero Real) — zero Real findings, no fix needed <!-- R3 -->

### Phase 3: Integration & Edge Cases

- [x] T004 Run `just lint` and `just test-backend`; confirm go.mod/go.sum/.golangci.yml/justfile/scripts/workflows untouched by this change <!-- R1 -->
- [x] T005 Finalize `survey.md` into the PR-body shape (tool/version/command, tree sha, counts vs 62, tables, `No recording:` line) <!-- R4 -->

## Acceptance

### Functional Completeness

- [x] A-001 R1: nilaway was run out-of-module with `-include-pkgs=rk -test=false`; version and tree sha are recorded in `survey.md`
- [x] A-002 R2: `survey.md` classifies every report; class counts sum to the total
- [x] A-003 R3: every Real finding has a minimal fix and a regression test; Latent/False-positive sites are untouched — zero Real findings (re-run confirms 39 reports, spot-checked sites hold); no backend file touched
- [x] A-004 R4: `survey.md` is in the PR-body shape and states `No recording:` (or carries evidence for a UI-observable fix)

### Scenario Coverage

- [x] A-005 **N/A**: zero Real findings, so no regression tests exist to exercise

### Edge Cases & Error Handling

- [x] A-006 R3: with zero Real findings, no backend source file is modified by this change
- [x] A-007 R1: `go.mod`, `go.sum`, `.golangci.yml`, `justfile`, `scripts/`, `.github/workflows/` have no changes introduced by this change

### Code Quality

- [x] A-008 **N/A**: no fixes (zero Real findings)
- [x] A-009 **N/A**: no fixes or tests added
- [x] A-010 **N/A**: no bug fixes
- [x] A-011 **N/A**: no code comments added (diff is fab artifacts only)
- [x] A-012 Verification gates: `just lint` and `just test-backend` pass — this change modifies no Go/source file (diff vs f27bca34 is fab/changes only), so gate outcomes are unaffected by it; apply reported both passing

## Notes

- Check items as you review: `- [x]`
- All acceptance items must pass before `/fab-continue` (hydrate)
- If an item is not applicable, mark checked and prefix with **N/A**: `- [x] A-NNN **N/A**: {reason}`

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Confident | Stage the survey text in `survey.md` in the change folder and paste it into the PR body at ship | Intake requires the PR body to carry the survey; a file keeps it reviewable and archived without committing raw output | S:60 R:90 A:75 D:65 |
| 2 | Confident | Use `@latest` nilaway and pin by recording the resolved version | Intake §1; nilaway publishes no semver releases worth pinning ahead of time | S:70 R:90 A:75 D:70 |

2 assumptions (0 certain, 2 confident, 0 tentative).
