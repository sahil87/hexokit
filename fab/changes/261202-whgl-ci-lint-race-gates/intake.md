# Intake: CI Safety Gates — Lint + Race Over the Whole Suite

**Change**: 261202-whgl-ci-lint-race-gates
**Created**: 2026-12-02

## Origin

> Execute step C1 (CI safety gates: lint + race over the whole suite) of the plan at
> /home/sahil/code/sahil87/hexokit/fab/plans/sahil/26-12-02-go-type-safety.md. Read the whole plan
> first (Decisions and Rules bind you), then implement only the C1 Brief.

One-shot `/fab-new` invocation against a written plan (`fab/plans/sahil/26-12-02-go-type-safety.md`,
written 2026-12-02 from a `/fab-discuss` session; it is in the main checkout, not committed to this
branch — the relevant content is reproduced below). The plan grew out of a "should the backend move to
Rust?" discussion; the answer was no, and the plan takes the few Rust guarantees that would help
(exhaustive `match`, data-race freedom, `#[must_use]`) and gets them from Go tooling. The plan defines
three changes; **this change is C1 only**. C2 (typed closed sets `Marker`/`Role`/`Owner`/`Flair`/
`AgentState`, `//exhaustive:enforce`) and C3 (nilaway survey) are explicitly out of scope here.

The user stated the plan's **Decisions** bind this change. The relevant ones, verbatim in substance:

| Decision | Binding value |
|---|---|
| Exhaustiveness rule | Rust parity: a `default` satisfies the check (`default-signifies-exhaustive: true`). A switch with neither all cases nor a `default` fails CI. Strict mode is NOT turned on globally (it would churn 17 working switches) |
| Lint runner | `golangci-lint` **v2**, version **pinned**, config at `app/backend/.golangci.yml`; `just lint` → `scripts/lint.sh` (Constitution VIII thin justfile); a CI step in the `backend` job |
| Race detector scope | CI runs the **whole** backend suite once under `-race`, **replacing** the plain `go test` step so the suite does not run twice. `just test-backend` stays plain for fast local runs |
| nilaway | Advisory only, never a gate — not part of C1 |

## Why

1. **Problem.** The backend (~108k lines of Go, ~164k lines of tests) has no linter beyond the `go vet`
   subset that `go test` runs, and runs the race detector on only one package (`api`). Correctness
   findings that static analysis would catch today slip through review: the plan's baseline found 9
   staticcheck `SA` findings (e.g. `present_test.go:25` compares an expression with itself;
   `internal/mcp/schema.go:94` builds a `name` that is never used; `internal/tabaddr/tabaddr.go:91` has
   a dead `pos`), 18 `U1000` unused symbols, 9 real unchecked errors (e.g. `cron/lock.go:33` drops the
   `Flock` unlock error), and 8 `switch` statements with neither all cases nor a `default`.
2. **Consequence of not doing it.** Each new agent-written PR can add more of the same with nothing to
   stop it; races outside `api/...` are invisible until they bite in production; and C2 (typed closed
   sets) is pointless without a linter in CI to check exhaustiveness over the new types — C2 depends on
   this change.
3. **Why this approach.** The codebase is already close to clean (0 races over the whole suite, small
   finding counts), so the gate can go in with a small cleanup rather than a migration. One runner
   (golangci-lint v2) gives every analyzer one config and one pinned version. Whole-suite `-race` costs
   ~2 min locally and replaces the plain run, so CI does not get slower by a full suite run.

## What Changes

### 1. Lint gate — `app/backend/.golangci.yml` (new)

golangci-lint **v2** config format (`version: "2"`). Enabled linters (`linters.default: none` plus an
explicit `enable` list, so nothing else creeps in):

- `govet`
- `staticcheck` — correctness (`SA*`) checks on; style checks **off**: `-ST*`, `-S1*` (and the
  quick-fix family `-QF*`, which is also style). In v2, staticcheck subsumes the former
  `gosimple`/`stylecheck`, so this is configured via `linters.settings.staticcheck.checks`.
- `unused` (the `U1000` unused-code check — separate linter in golangci-lint)
- `ineffassign`
- `exhaustive` with `default-signifies-exhaustive: true`
- `errcheck` with exclusions for: `fmt.Fprint*` (`fmt.Fprintf`, `fmt.Fprintln`, `fmt.Fprint`),
  `io.Closer.Close` (and `(*os.File).Close`), `os.Remove`/`os.RemoveAll`, writes to
  `http.ResponseWriter` and `bytes.Buffer` (`Write`/`WriteString`/`WriteByte`/`WriteRune`),
  `(*os.Process).Kill`, and the `Set*Deadline` family (`SetDeadline`, `SetReadDeadline`,
  `SetWriteDeadline` on `net.Conn`/websocket conns). Expressed via
  `linters.settings.errcheck.exclude-functions`.

Illustrative shape (exact keys to be validated against the pinned version's schema with
`golangci-lint config verify`):

```yaml
version: "2"
linters:
  default: none
  enable: [govet, staticcheck, unused, ineffassign, exhaustive, errcheck]
  settings:
    staticcheck:
      checks: ["all", "-ST*", "-S1*", "-QF*"]
    exhaustive:
      default-signifies-exhaustive: true
    errcheck:
      exclude-functions:
        - fmt.Fprint
        - fmt.Fprintf
        - fmt.Fprintln
        - (io.Closer).Close
        - os.Remove
        - os.RemoveAll
        - (net/http.ResponseWriter).Write
        - (*bytes.Buffer).Write
        - (*bytes.Buffer).WriteString
        - (*os.Process).Kill
        # + Set*Deadline methods on the conn types actually used
```

Tests (`*_test.go`) are linted too — 4 of the 9 `SA` findings are in tests.

### 2. `scripts/lint.sh` (new) + `just lint` recipe

- `scripts/lint.sh` owns all logic: pins the golangci-lint version in one variable
  (e.g. `GOLANGCI_LINT_VERSION=v2.x.y`), installs that exact version if the available binary is
  missing or a different version, then runs `golangci-lint run ./...` from `app/backend/` against
  `.golangci.yml`. Exits non-zero on any finding. `set -euo pipefail`, consistent with sibling
  scripts in `scripts/`.
- `justfile`: a one-line `lint:` recipe under the `# ─── Quality ───` section delegating to
  `scripts/lint.sh` (Constitution VIII — recipes are one-liners).
- Whether `just verify` should also run `lint` is a natural extension (it currently is
  `check test build`); see Assumptions.


### 3. Baseline cleanup so the gate starts green

The plan's baseline counts were measured with standalone tools on 2026-12-02; apply MUST re-run the
configured `golangci-lint` and fix whatever it reports, using the plan's list as the expected set:

- **9 staticcheck `SA` findings** — fix each (e.g. the self-comparison in `present_test.go:25`, the
  unused `name` in `internal/mcp/schema.go:94`, the dead `pos` in `internal/tabaddr/tabaddr.go:91`).
- **18 `U1000` unused symbols** — delete them (or, if a symbol is genuinely needed, use it).
- **9 real `errcheck` hits** — handle the error, or assign to `_ =` with a one-line comment giving the
  reason: `cron/lock.go:33` (unchecked `Flock` unlock), 4× `updatecheck.checkOnce`,
  `push/send.go:90`, 3 channel receives in `cmd/rk/gui_supervise.go`.
- **8 non-exhaustive switches** — write the missing (no-op) cases out explicitly with a one-line
  comment each stating why it is a no-op. Locations: `internal/tmux/reaper.go:280`,
  `internal/tmux/tmux.go:419`, `internal/daemon/ghhooks.go:171`,
  `internal/prstatus/prstatus_detect.go:747` and `:772`, `api/codeserver.go:33`,
  `internal/autopilot/execute.go:21`, `cmd/rk/code_server.go:376` (paths relative to `app/backend/`;
  confirm against the linter output). Example from the plan: `api/codeserver.go` maps `EnsureNoPort`
  to `"started"` without a case — that outcome always arrives with an error on the CLI posture, so it
  never reaches the switch; that reasoning becomes the explicit case's comment.

Cleanup MUST NOT change observable behavior — every fix is either dead-code removal, an explicit
no-op case, or error handling on a path whose prior behavior (ignore) is preserved or made strictly
more correct (e.g. logging an unlock failure).

### 4. Race everywhere

- `justfile` `test-backend-race` → `cd app/backend && go test -race ./...` (whole suite; was
  `./api/...`). Update its comment line accordingly. `test-backend` stays plain `go test ./...`.
- `.github/workflows/ci.yml` `backend` job: **replace** the two steps `Run backend tests`
  (`just test-backend`) and `Run api package tests under -race` (`just test-backend-race`) with a
  single step running `just test-backend-race`, so the suite runs once. Add a `Lint` step
  (`just lint`) in the same job. Keep the job id `backend` (the `ci-gate` job's `needs:` list
  references it).
- **Before flipping**, confirm `cmd/rk TestPortPinRowRealPolicyValues`
  (`app/backend/cmd/rk/doctor_test.go:2791`) passes on the CI runner. It fails locally both with and
  without `-race` — it calls the real `runDoctorChecks()`, which probably reads the developer box's
  live port/daemon/config state beyond the `settings.ConfigDirEnv` and `RK_PORT` it isolates. If so,
  fix its isolation in this change (a test-side fix only — Constitution § Test Integrity forbids
  bending implementation code to suit a fixture).
- If the `backend` job exceeds ~5 minutes with race + lint, split the race run into its own job and
  add it to `ci-gate`'s `needs:`.

### 5. Docs

- `fab/project/code-quality.md` § Verification: add `just lint` as gate **0** (before Go tests), e.g.
  `0. **Go lint** — \`just lint\` (golangci-lint, config \`app/backend/.golangci.yml\`)`. Also note
  that CI runs the backend suite under `-race`.
- `fab/project/code-review.md` § Project-Specific Review Rules: add "a new `switch` over a typed enum
  must pass `exhaustive`" (no `//exhaustive:ignore` without a stated reason).

### Not in this change

- No new named types, no `Parse*` functions, no `//exhaustive:enforce` (all C2).
- No nilaway run (C3).
- No style linters (`ST*`, `S1*`, `gocritic`, `revive`).
- No frontend linting.

## Affected Memory

- `run-kit/architecture/testing`: (modify) record the backend lint gate (`just lint` →
  `scripts/lint.sh`, pinned golangci-lint v2, `app/backend/.golangci.yml`, enabled analyzers and the
  `default-signifies-exhaustive` rule) and that CI's `backend` job runs the whole Go suite once under
  `-race` (replacing the plain run), while `just test-backend` stays plain locally.

## Impact

- **New files**: `app/backend/.golangci.yml`, `scripts/lint.sh`.
- **Modified tooling**: `justfile` (`lint` recipe; `test-backend-race` scope), `.github/workflows/ci.yml`
  (`backend` job steps; possibly a new race job).
- **Backend source** (cleanup only, no behavior change): files named in § 3 across `internal/tmux`,
  `internal/daemon`, `internal/prstatus`, `internal/autopilot`, `internal/mcp`, `internal/tabaddr`,
  `internal/cron`, `internal/updatecheck`, `internal/push`, `api`, `cmd/rk`, plus whichever files hold
  the 18 unused symbols; `cmd/rk/doctor_test.go` if its isolation needs fixing.
- **Project docs**: `fab/project/code-quality.md`, `fab/project/code-review.md`.
- **CI time**: lint ~1–2 min + whole-suite race (~2 min locally, more on the 4-vCPU runner) replaces
  plain test + api-only race.
- **No user-visible behavior change** → PR body states `No recording: CI/tooling and lint cleanup
  only; no UI or shell behavior change` and lists the validation (`just lint` clean,
  `just test-backend-race` green, CI green).

## Open Questions

- Which exact golangci-lint v2 release to pin — the newest release at apply time that supports the
  module's Go version (`go 1.25.0` in `go.mod`; local toolchain is go1.27.4).
- Does `TestPortPinRowRealPolicyValues` pass on the GitHub runner, and if not, what live state does
  `runDoctorChecks()` read that the test fails to isolate?

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Scope is C1 only; C2/C3 work (typed enums, `//exhaustive:enforce`, nilaway) is excluded | User: "implement only the C1 Brief"; plan separates the three changes | S:95 R:85 A:95 D:95 |
| 2 | Certain | `exhaustive` runs with `default-signifies-exhaustive: true`; no global strict mode | Plan Decision (binding per user) | S:95 R:80 A:95 D:95 |
| 3 | Certain | Runner is golangci-lint v2, pinned, config at `app/backend/.golangci.yml`, invoked via `just lint` → `scripts/lint.sh`, plus a CI step in the `backend` job | Plan Decision + Constitution VIII | S:95 R:80 A:95 D:90 |
| 4 | Certain | CI runs the whole suite once under `-race`, replacing both the plain `go test` step and the api-only race step; `just test-backend` stays plain | Plan Decision; current ci.yml has both steps | S:95 R:85 A:90 D:90 |
| 5 | Confident | Enabled linter set: govet, staticcheck (SA on; ST*/S1*/QF* off), unused, ineffassign, exhaustive, errcheck with the plan's exclusion list; `linters.default: none` | Plan lists them; `unused` is golangci's separate U1000 linter and QF is the style-only quick-fix family — both inferred from v2's linter layout | S:80 R:85 A:75 D:75 |
| 6 | Certain | Baseline counts are re-measured with the configured golangci-lint at apply and every reported finding is fixed; the plan's list is the expected set, not a hard spec | Plan counts came from standalone tools; golangci-lint's own exclusions may shift counts slightly | S:75 R:85 A:80 D:80 |
| 7 | Certain | Unchecked errors are handled or assigned `_ =` with a one-line reason comment; non-exhaustive switches get explicit no-op cases with a one-line comment each | Plan text verbatim; code-quality's comment rule (state the non-obvious why) | S:90 R:85 A:85 D:85 |
| 8 | Confident | If `TestPortPinRowRealPolicyValues` fails due to live-environment reads, fix only the test's isolation | Plan says "fix its isolation here"; Constitution Test Integrity forbids bending implementation for fixtures | S:80 R:80 A:70 D:75 |
| 9 | Confident | `scripts/lint.sh` installs the pinned version with `go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@<pin>` (built with the local/CI toolchain) rather than downloading a prebuilt binary | A binary built by an older Go can refuse a newer module Go version; `go install` sidesteps that and needs no extra CI action. Upstream prefers binaries, so either is defensible | S:50 R:85 A:55 D:50 |
| 10 | Confident | `just verify` is left unchanged (does not gain `lint`) | Plan names only `just lint` + code-quality gate 0; adding to `verify` is a cheap, easily-reversed extension | S:40 R:90 A:50 D:55 |
| 11 | Certain | Race run stays in the `backend` job unless that job exceeds ~5 min, then it splits into its own job added to `ci-gate` `needs:` | Plan text; job id `backend` kept for `ci-gate` | S:85 R:85 A:80 D:80 |
| 12 | Certain | PR is `No recording:` (tooling/CI + dead-code cleanup, no UI/shell-observable change) | Plan says so; Constitution § PR Evidence exemption | S:95 R:90 A:95 D:95 |
| 13 | Confident | Affected memory is `run-kit/architecture/testing` only (it already documents the backend test layer and CI wiring) | testing.md owns the `just test` chain and CI lanes; build-and-release's CI section covers release jobs, not test gates | S:70 R:90 A:75 D:70 |

13 assumptions (8 certain, 5 confident, 0 tentative, 0 unresolved).
