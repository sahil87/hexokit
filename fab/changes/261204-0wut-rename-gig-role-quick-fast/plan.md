# Plan: Rename gig Role `quick` to `fast`

**Change**: 261204-0wut-rename-gig-role-quick-fast
**Intake**: `intake.md`

## Requirements

### Riff: gig role constant

#### R1: The small-runs role is `fast`
`internal/riff` SHALL export the unattended/small-runs gig role as `RoleFast = "fast"`. The identifier `RoleQuick` and the value `"quick"` SHALL NOT exist as a role anywhere in hexokit code, and there SHALL be no alias, fallback lookup, or migration from `quick`.

- **GIVEN** the operator loop fires an unattended run
- **WHEN** it resolves its headless launcher
- **THEN** it calls `riff.ResolveHeadlessAgent(ctx, cwd, "fast", preset)`, which runs `gig who fast [--preset P] --json` and yields `gig run fast [--preset P]`
- **AND** no code path asks gig about `quick`

#### R2: `rk tutorial` defaults to the `fast` role
`rk tutorial`'s `--role` flag SHALL default to `riff.RoleFast`, and its help text SHALL name the `fast` role.

- **GIVEN** a user inside tmux
- **WHEN** they run `rk tutorial` without `--role`
- **THEN** the tour launcher resolves `gig start fast --`
- **AND** `rk tutorial --help` shows `(default "fast")` and "on the fast role"

### Tests: role name in fixtures, stubs and assertions

#### R3: Backend tests model gig's shipped role as `fast`
Every Go test that names the role SHALL use `fast` (gig role lists in the order `session, worker, review, fast`, with about-text "who does the small stuff").

- **GIVEN** the backend test suite
- **WHEN** `go test ./...` runs
- **THEN** it passes, with every role assertion naming `fast`

#### R4: Frontend fixtures, unit tests, e2e stubs/specs and demos model `fast`
Fixtures, unit tests, e2e stubs and specs, and demo specs SHALL name the role `fast` (testids `role-row-fast`, labels `fast CLI` / `fast effort`). Production SPA code SHALL be unchanged because it renders gig's list verbatim. Intent comments naming the role SHALL be updated in the same commit.

- **GIVEN** the frontend suites
- **WHEN** vitest and the affected Playwright specs run
- **THEN** they pass against `fast`

### Docs: specs

#### R5: Specs name the `fast` role
`docs/specs/cron.md` SHALL describe the operator-loop headless launcher as `gig who fast --json`'s run command. Memory files are updated at hydrate.

- **GIVEN** a reader of the cron spec
- **WHEN** they read the operator-loop launch path
- **THEN** it names `gig who fast --json`

### Scope

#### R6: Only the role is renamed
English uses of "quick" (quick-launch, quick-picks, Quick start, quickly, poweruser.conf comment, log history, wiki) SHALL remain unchanged, and docs/site and the skill bundle SHALL be left alone when they name no role.

- **GIVEN** the finished change
- **WHEN** `git grep -n -w -i quick` runs outside `fab/`
- **THEN** every remaining hit is the English word, none is the gig role

### Non-Goals

- Production SPA changes: the spawn dialog and Settings > Agents render gig's role list verbatim.
- Tab auto-naming: it routes to the operator chat and resolves no gig role.
- Migrating gig preset files that still key `quick`: they are owned by gig, and the gig companion PR handles them.

### Design Decisions

#### Hard rename, no transition
**Decision**: rename `RoleQuick`/`"quick"` to `RoleFast`/`"fast"` with no alias, fallback, or migration.
**Why**: gig, fab-kit and hexokit release together; a fallback would be dead transition code on day one.
**Rejected**: a `quick` → `fast` fallback lookup — the user explicitly ruled out transition code.
*Introduced by*: 261204-0wut-rename-gig-role-quick-fast

## Tasks

### Phase 2: Core Implementation

- [x] T001 Rename `RoleQuick = "quick"` to `RoleFast = "fast"` (and its doc comment) in `app/backend/internal/riff/gig.go`; update callers `app/backend/internal/operatorloop/runner.go` and `app/backend/cmd/rk/tutorial.go` (flag default plus the two help-text mentions) <!-- R1 -->
- [x] T002 Update backend tests naming the role: `app/backend/internal/riff/gig_test.go`, `app/backend/api/riff_test.go`, `app/backend/internal/gigsettings/gigsettings_test.go`, `app/backend/internal/operatorloop/runner_test.go`, `app/backend/cmd/rk/tutorial_test.go` <!-- R3 -->
- [x] T003 [P] Update frontend fixtures/tests/stubs/demos: `app/frontend/src/test-utils/gig-fixtures.ts`, `src/components/settings-agent-presets.test.tsx`, `src/components/spawn-agent-dialog.test.tsx`, `src/lib/agent-presets-editor.test.ts`, `src/api/client.test.ts`, `tests/e2e/_gig-stub.ts`, `tests/e2e/settings-agents.spec.ts`, `tests/e2e/spawn-agent.spec.ts`, `tests/demo/{spawn-agent-role,settings-agents-gig,agent-preset-dropdown,group-agent-preset}.demo.ts` <!-- R4 -->
- [x] T004 [P] Update `docs/specs/cron.md` operator-loop launcher text to `gig who fast --json` <!-- R5 -->

### Phase 3: Integration & Edge Cases

- [x] T005 Verify scope and gates: residual `git grep -n -w -i quick` shows English-only hits (docs/site, skill bundle, poweruser.conf untouched); run `just lint`, `go test ./...`, `npx tsc --noEmit`, vitest, and the settings-agents / spawn-agent e2e specs <!-- R6 -->

## Acceptance

### Functional Completeness

- [x] A-001 R1: `riff.RoleFast == "fast"` exists, and `RoleQuick` appears nowhere in the repo's Go code <!-- verified: app/backend/internal/riff/gig.go:35; `git grep RoleQuick -- '*.go'` empty -->
- [x] A-002 R1: `operatorloop.launcherRole` is `riff.RoleFast` <!-- verified: app/backend/internal/operatorloop/runner.go:26 -->
- [x] A-003 R2: `rk tutorial --role` defaults to `fast` and the help text says "fast role" <!-- verified: `go run ./cmd/rk tutorial --help` shows `(default "fast")`, "The default fast role keeps", "on the fast role" -->
- [x] A-004 R3: Backend tests assert `fast` and `go test ./...` passes <!-- verified: `just test-backend` exit 0, 55 packages ok (riff, api, gigsettings, operatorloop, cmd/rk); `just lint` 0 issues -->
- [x] A-005 R4: Frontend fixtures/tests/stubs/demos use `fast`; tsc, vitest and the affected e2e specs pass <!-- verified: `just check` clean; `just test-e2e settings-agents spawn-agent` 48/48 on a quiet rerun; vitest 299/300 files incl. every touched test file — the lone failure is the untouched layout-drop.test.ts N=4 sweep timing out at 30s under host load avg ~17/16 cores, green in main CI at the merge base -->
- [x] A-006 R5: `docs/specs/cron.md` names `gig who fast --json` <!-- verified: docs/specs/cron.md:260 -->

### Removal Verification

- [x] A-007 R1: No alias, fallback or migration code for `quick` exists <!-- verified: no `"quick"` literal in app/, scripts/, configs/; diff is a pure value/identifier swap -->

### Scenario Coverage

- [x] A-008 R6: Residual `quick` hits outside `fab/` are all English (quick-launch, quick-picks, Quick start, quickly, comments) <!-- verified: `git grep -n -w -i quick` outside fab/ and docs/memory is English only (quick-launch, quick-picks, Quick start, quick-lru lockfile entries, wiki prose); docs/memory role hits are expected pending hydrate -->

### Code Quality

- [x] A-009 Pattern consistency: renamed identifiers and comments follow surrounding code; no comment narrates the rename <!-- verified: comments swap the name only; runner_test locals renamed tier→role -->
- [x] A-010 No unnecessary duplication: no new constants or helpers introduced beyond the rename <!-- verified: 0 net added code lines in app/ -->

## Notes

- Check items as you review: `- [x]`
- All acceptance items must pass before `/fab-continue` (hydrate)
- If an item is not applicable, mark checked and prefix with **N/A**: `- [x] A-NNN **N/A**: {reason}`

## Deletion Candidates

- None — this change renames the role in place (constant, callers, fixtures) and makes no existing code redundant

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Rename the Go identifier along with the value (`RoleFast`) | Intake assumption #4; three in-repo references | S:75 R:90 A:90 D:85 |
| 2 | Confident | PR evidence states `No recording`: no SPA code changes, role labels render verbatim from gig; affected e2e/demo specs are run green instead | Intake assumption #11; Constitution exempts changes with nothing observable from hexokit's own code | S:55 R:85 A:65 D:55 |
| 3 | Confident | Rename the stale `gotTier`/`tier` locals in runner_test.go to role naming while touching those lines | Cosmetic and harmless, so the test names the concept it checks | S:50 R:95 A:80 D:70 |

3 assumptions (1 certain, 2 confident, 0 tentative).
