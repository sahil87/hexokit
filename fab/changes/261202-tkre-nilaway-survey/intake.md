# Intake: Nilaway Survey — One-Off Nil-Safety Triage of the Go Backend

**Change**: 261202-tkre-nilaway-survey
**Created**: 2026-12-02

## Origin

> Execute step C3 (nilaway survey, optional) of the plan at fab/plans/sahil/26-12-02-go-type-safety.md. Read the whole plan first (Decisions and Rules bind you), then implement only the C3 Brief.

One-shot `/fab-new` invocation from an operator lane. The source is the plan doc
`fab/plans/sahil/26-12-02-go-type-safety.md` ("Rust's safety benefits, in Go"), written 2026-12-02 from a
`/fab-discuss` session. The plan has three changes: C1 (lint gate + race everywhere — shipped as #1229),
C2 (typed closed sets — in flight in another lane; its diff is cherry-picked onto this branch as commit
`f27bca34 operator: cherry-pick gts-c2 dependency`), and **C3, this change**, verbatim:

> ### C3 (optional) — nilaway survey · size S–M
>
> Run `nilaway` once over non-test code (62 reports), triage, fix any real nil paths, and record the
> result in the PR. No CI gate. Repeat only if a nil-panic bug ships.

Binding plan decisions that apply to C3:

| Plan decision | Binding effect on C3 |
|---|---|
| **nilaway: Advisory only, never a gate** — "Too many false positives at this codebase's style" | No CI step, no `.golangci.yml` entry, no `just` gate. The survey output lives in the PR body |
| Out of scope: style-only lint | Do not restructure code to satisfy nilaway where there is no real nil path |
| Baseline row: "nilaway — 117 reports, 55 in tests — sampled reports are false positives (e.g. `apphome.isDir`: `err == nil && info.IsDir()`); noisy" | Expect most of the ~62 non-test reports to be false positives; the value is in the few real ones |

## Why

**Problem.** Go has no null-safety: a nil map/pointer/interface dereference is a runtime panic. In the
daemon, a panic inside a request handler is recovered as a 500 at best; a panic in a background
goroutine (SSE hub, reaper, poller, cron) kills the whole `rk serve` process. The plan's table maps
Rust's "No null" guarantee to `nilaway` (Uber's static nil-flow analyzer) and marks it "not run" today.
Nobody has ever looked at what nilaway says about this ~108k-line backend.

**Consequence of not doing it.** Any real nil path nilaway can see stays latent until it ships as a
crash. The plan already ruled out gating on nilaway (too noisy), so without a one-time survey the tool's
signal is never harvested at all.

**Why this approach.** A single triage pass harvests the real findings at a fixed cost, while the
advisory-only decision avoids paying the false-positive tax on every PR forever. Alternatives rejected by
the plan: (a) a nilaway CI gate — rejected, too many false positives at this codebase's style;
(b) adding nilaway to golangci-lint — nilaway is not a built-in golangci-lint linter (it needs the module
plugin system), and it would be a gate by another name.

## What Changes

### 1. Run nilaway once over non-test backend code

Run from `app/backend/` (Go module `rk`, `go 1.25.0`; local toolchain go1.27.4), restricted to the
module's own packages and excluding test files:

```sh
# install the analyzer into a throwaway dir — NOT a go.mod tool dependency, NOT a global install
GOBIN="$SCRATCH/bin" go install go.uber.org/nilaway/cmd/nilaway@latest
cd app/backend
"$SCRATCH/bin/nilaway" -include-pkgs=rk -test=false ./... 2>&1 | tee "$SCRATCH/nilaway.txt"
```

- `-include-pkgs=rk` limits reports to the `rk` module (no third-party noise).
- `-test=false` is the standard `go/analysis` singlechecker flag that skips `_test.go` files — the plan
  scopes the survey to non-test code.
- nilaway exits **3** when it reports diagnostics (standard `go/analysis` behavior) — that is the
  expected outcome, not a tool failure.
- Record the exact resolved nilaway version (the pseudo-version `go install …@latest` resolves to; read
  it with `go version -m "$SCRATCH/bin/nilaway"`) so the survey is reproducible.
- Run against this branch's tree, which includes the C2 cherry-pick (`f27bca34`). The plan's "62 reports"
  was measured on base 774182dc; the fresh count will differ and the PR reports the fresh number.
- `go.mod` / `go.sum` MUST NOT change: nilaway is installed out-of-module.

### 2. Triage every report into exactly one class

| Class | Definition | Action |
|---|---|---|
| **Real** | A concrete input or state reachable in production — external data (tmux output, filesystem, JSON/HTTP bodies, `gh`/`git`/`fab` output, env, config.yaml) or a normal control-flow path — makes the reported dereference panic | **Fix** (§3) |
| **Latent** | Nil is possible only if an internal caller violates an implicit contract (e.g. an exported func in `internal/` that no caller ever passes nil to) | Do **not** fix; list in the PR with the contract that holds today |
| **False positive** | nilaway cannot see an invariant the code does guarantee — e.g. `apphome.isDir`'s `err == nil && info.IsDir()` (a non-nil `info` whenever `err == nil`), map-ok idioms, guarded-by-length, error-then-value conventions | Leave the code untouched; count by category in the PR |

Triage MUST read the code at each reported site and trace the flow nilaway describes (its report lists
the nil source and the dereference site) — classification by pattern-matching on the message alone is not
enough for anything marked Real or Latent.

### 3. Fix the Real findings — minimally, with a regression test

- Each fix is the smallest change that removes the panic and gives the nil case the behavior the
  surrounding code already implies (return an error the caller already handles, skip the item, use the
  zero value) — no refactors, no new abstractions.
- Each fix gets a Go unit test in the package's existing `*_test.go` that drives the nil path and would
  panic without the fix (code-quality: "New features and bug fixes MUST include tests"). If a nil path is
  only reachable through a tmux/process boundary with no existing test seam, use the package's existing
  fakes/test helpers; do not add production-code hooks solely for the test (Constitution § Test Integrity).
- No suppression annotations and no code reshaping to silence False-positive or Latent reports — there is
  no gate to keep green.
- If triage finds **zero** Real findings, the change ships with no code diff beyond the fab artifacts; the
  PR still records the survey (that is the deliverable).

### 4. Record the result in the PR body

The PR body carries the survey as its main content:

```markdown
## nilaway survey

- Tool: go.uber.org/nilaway <resolved version>, run `nilaway -include-pkgs=rk -test=false ./...` in app/backend
- Tree: <commit sha> (includes the C2 typed-closed-sets cherry-pick)
- Reports: <N> total (plan baseline on 774182dc: 62)

| Class | Count |
|---|---|
| Real (fixed) | n |
| Latent (contract holds today) | n |
| False positive | n |

### Real — fixed
| Site | Nil source → panic | Fix | Test |
|---|---|---|---|
| internal/x/y.go:NN | … | … | TestX… |

### Latent
| Site | Implicit contract |
|---|---|

### False positives by category
| Category | Count | Example |
|---|---|---|
| err==nil implies non-nil value | n | internal/apphome/…:NN |
```

- Visual evidence: `No recording: <reason>` — a nil-guard in backend code has nothing observable in the
  UI or shell, and the validation is the regression tests plus `just lint` / `just test-backend`. If a
  specific Real fix turns out to change behavior visible in the web UI (e.g. a handler that used to 500
  now renders), Constitution § PR Evidence applies to that fix and the PR must carry before/after evidence
  for it.
- The full raw nilaway output is NOT committed to the repo (it would go stale immediately); the PR body
  tables are the record.

### 5. Verification gates

Per `fab/project/code-quality.md` § Verification and the operator lane brief (L1 — run through `just`):
`just lint` (gate 0) and `just test-backend` must pass; CI runs the suite under `-race`. No frontend
change is expected, so the frontend gates are only needed if a fix unexpectedly touches it.

## Affected Memory

None. The survey adds no capability and changes no documented behavior; any Real fix restores the
behavior the code already intends (no panic) rather than defining a new contract. The plan assigns no
docs change to C3 (C1 owned `code-quality.md`/`code-review.md`, C2 owns the memory updates).

## Impact

- **Code**: `app/backend/**` non-test `.go` files at whichever sites triage classifies as Real — unknown
  until the run; plan sizing S–M implies a handful at most. Matching `*_test.go` files gain regression
  tests.
- **Dependencies**: none — nilaway is installed out-of-module into a scratch dir; `go.mod`/`go.sum`,
  `.golangci.yml`, `scripts/`, `justfile` and `.github/workflows/` are untouched.
- **CI**: no change (no gate, per the plan's binding decision).
- **Branch topology**: this branch carries the C2 dependency as cherry-picked commit `f27bca34`. Until C2
  merges, this PR's diff against `main` includes C2's changes; the operator owns restacking after C2 lands.
  Apply MUST NOT edit or revert anything in the cherry-picked C2 diff except where a Real nilaway finding
  sits inside it (then fix it here and note it in the PR so the C2 lane can pick it up).
- **Change type**: `chore` (the survey is the deliverable; fixes may be zero).

## Open Questions

- None blocking. Whether a repeatable `scripts/nilaway.sh` would be worth having is deferred to the first
  time the plan's "repeat only if a nil-panic bug ships" trigger fires (see Assumption #4).

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | No CI gate, no golangci-lint integration, no `just` gate — nilaway stays advisory | Plan § Decisions: "nilaway — Advisory only, never a gate"; C3 brief: "No CI gate" | S:95 R:90 A:95 D:95 |
| 2 | Certain | Scope is non-test code of the `rk` module only (`-include-pkgs=rk -test=false ./...`) | C3 brief: "Run `nilaway` once over non-test code"; module path is `rk` in app/backend/go.mod | S:90 R:90 A:90 D:90 |
| 3 | Certain | The survey result is recorded in the PR body, not committed as a repo file | C3 brief: "record the result in the PR"; raw output would go stale | S:90 R:85 A:85 D:85 |
| 4 | Confident | No `scripts/nilaway.sh` / `just nilaway` recipe — run one-off, record the exact command and resolved version in the PR for reproducibility | Brief frames it as "Run once … Repeat only if a nil-panic bug ships"; a recipe is unrequested surface. Easy to add later | S:65 R:85 A:70 D:60 |
| 5 | Confident | Install nilaway out-of-module (`GOBIN=<scratch> go install …@latest`), pin by recording the resolved pseudo-version; go.mod/go.sum untouched | Mirrors scripts/lint.sh's "never a global install" posture without adding a tool dependency for a one-off run | S:60 R:90 A:80 D:70 |
| 6 | Confident | Three-way triage (Real / Latent / False positive); only Real findings are fixed; Latent and false positives are documented, not changed | Brief: "fix any real nil paths"; plan rules out style-only churn and expects most reports to be false positives | S:70 R:85 A:75 D:65 |
| 7 | Confident | No suppression annotations or code reshaping to silence non-Real reports | No gate exists to keep green; reshaping would be style churn the plan puts out of scope | S:65 R:90 A:80 D:75 |
| 8 | Certain | Every Real fix is minimal and carries a regression unit test that panics without the fix | code-quality.md: bug fixes MUST include tests; Constitution § Test Integrity forbids test-only production hooks | S:70 R:85 A:85 D:80 |
| 9 | Confident | Survey runs on this branch's tree including the C2 cherry-pick; the PR reports the fresh count against the plan's 62 | Branch HEAD is `f27bca34` (C2 dependency); the plan's baseline predates C1/C2 so counts will drift | S:70 R:85 A:80 D:75 |
| 10 | Confident | PR is `No recording:` unless a specific Real fix is UI-observable, in which case PR Evidence applies to that fix | Constitution § PR Evidence exempts internal backend behavior; plan's C1 used the same posture | S:70 R:80 A:80 D:70 |
| 11 | Confident | No memory/spec updates (empty Affected Memory) | Survey restores intended behavior only; plan assigns no docs to C3 | S:70 R:85 A:75 D:75 |
| 12 | Confident | Change type `chore` — the deliverable is the survey; any fixes are incidental and may be zero | Could be `fix` if Real findings land; title prefix is cheap to change at ship | S:50 R:90 A:55 D:40 |

12 assumptions (4 certain, 8 confident, 0 tentative, 0 unresolved).
