# Rust's safety benefits, in Go — lint gate, race everywhere, typed closed sets

> Plan doc, written 2026-12-02 from a `/fab-discuss` session in hexokit (branch `smooth-salmon`, base
> 774182dc). Came out of a "should the backend move to Rust?" discussion: the answer was no (the backend
> is I/O- and subprocess-bound, and recent fixes are integration/semantic bugs a borrow checker would not
> catch). This plan takes the few Rust guarantees that *would* help and gets them from Go tooling instead.
> Baseline numbers below were measured on this branch the same day.

**Your involvement.** Confirm the four proposed decisions (§ Decisions), then run C1 and C2 through the
pipeline. C3 is an optional follow-up.

**Problem.** The backend (~108k lines of Go, ~164k lines of tests) has no linter beyond the vet subset
`go test` runs, runs the race detector on one package (`api`), and models its most important closed sets
— the values that flow into `tmux set-option` — as untyped strings checked by `validate.Validate*` and
returning an error *message string*. Nothing stops an unvalidated string from reaching a setter, and no
tool can check that a `switch` over those values handles every case.

The Rust features worth having, and their Go equivalents:

| Rust guarantee | Go equivalent | Today |
|---|---|---|
| `match` must be exhaustive | `exhaustive` linter over typed enums | not run; the key closed sets are not typed, so it can't see them |
| Data races are compile errors | `go test -race` | `api/...` only |
| Newtypes: an unvalidated value can't reach a function wanting a validated one | named type + `Parse` constructor; setters take the type | plain `string` everywhere |
| `#[must_use]` / unused-result warnings | `errcheck`, staticcheck `SA4006`/`SA4017` | not run |
| No null | `nilaway` (advisory) | not run |

---

## Baseline (measured 2026-12-02)

| Check | Result | Notes |
|---|---|---|
| `go vet ./...` | clean | 16 s |
| staticcheck | 45 findings | 9 `SA` correctness (4 in tests — e.g. `present_test.go:25` compares an expression with itself; prod: `internal/mcp/schema.go:94` builds a `name` that is never used, `internal/tabaddr/tabaddr.go:91` dead `pos`), 18 `U1000` unused code, the rest style |
| exhaustive (default counts as exhaustive — Rust parity) | 8 switches | `tmux/reaper.go:280`, `tmux/tmux.go:419`, `daemon/ghhooks.go:171`, `prstatus/prstatus_detect.go:747,772`, `api/codeserver.go:33`, `autopilot/execute.go:21`, `cmd/rk/code_server.go:376`. Spot-checked: the missing cases are intentional no-ops today (e.g. `api/codeserver.go` maps `EnsureNoPort` to `"started"`, but that outcome always arrives with an error on the CLI posture, so it never reaches the switch), which is exactly what should be written down as explicit cases |
| exhaustive (strict — default does not count) | 25 switches | the 8 above + 17 that are covered only by a `default` |
| typed enums today | 28 `type X string\|int` | all are internal outcome/kind enums; none of marker/role/flair/owner/agent-state |
| errcheck | 539 raw, 342 non-test | after excluding `fmt.Fprint*`, `Close`, `Remove`, `Write`, `Kill`, deadlines: **9** real (`cron/lock.go:33` unchecked `Flock` unlock, 4× `updatecheck.checkOnce`, `push/send.go:90`, 3 channel receives in `cmd/rk/gui_supervise.go`) |
| nilaway | 117 reports, 55 in tests | sampled reports are false positives (e.g. `apphome.isDir`: `err == nil && info.IsDir()`); noisy |
| `go test -race ./...` | **0 races**, 1 m 51 s locally | one failure, `cmd/rk TestPortPinRowRealPolicyValues`, fails the same way without `-race` on this machine (environment-dependent, not a race) |

The codebase is in good shape: the gate can go in with a small cleanup, not a migration.

---

## Decisions (proposed — confirm before intake)

| Decision | Proposal | Why |
|---|---|---|
| Exhaustiveness rule | Rust parity: a `default` satisfies the check (`default-signifies-exhaustive: true`). A switch with neither all cases nor a `default` fails CI | Matches `match` + `_ =>`; strict mode everywhere would churn 17 working switches; C2 makes only the enums that matter strict |
| Lint runner | `golangci-lint` v2, version pinned, config at `app/backend/.golangci.yml`; `just lint` → `scripts/lint.sh` (Constitution VIII); a CI step in the `backend` job | One runner for all analyzers, one config, one pinned version |
| Race detector scope | CI runs the **whole** backend suite once under `-race` (replacing the plain `go test` step, so the suite doesn't run twice). `just test-backend` stays plain for fast local runs | 0 races today, ~2 min — cheap to keep it that way |
| Typed closed sets | `type Marker string` (etc.) with named constants and `ParseMarker(string) (Marker, error)`; tmux setters take the type; JSON wire format unchanged | Gives newtype-style "only validated values reach tmux" (Constitution I) *and* makes `exhaustive` see the sets. A struct wrapper would be unforgeable but blocks `exhaustive`; see Open questions |
| nilaway | Advisory only, never a gate | Too many false positives at this codebase's style |

---

## Changes

Three fab changes, in order: two required, one optional. Each groups work that touches the same files
and is reviewed with the same question.

### C1 — CI safety gates: lint + race over the whole suite · size M

Use `No evidence: tooling and CI only` and describe the checks run.

- **Lint gate.** Add `app/backend/.golangci.yml` (golangci-lint v2, pinned) enabling `govet`,
  `staticcheck` (SA + unused), `ineffassign`, `exhaustive` (`default-signifies-exhaustive: true`), and
  `errcheck` with exclusions for `fmt.Fprint*`, `io.Closer.Close`, `os.Remove*`, writes to
  `http.ResponseWriter`/`bytes.Buffer`, `Process.Kill`, `Set*Deadline`. Style checks (`ST*`, `S1*`) off.
  `scripts/lint.sh` (installs/uses the pinned version) + `just lint`; a CI step in the `backend` job.
- **Baseline cleanup so the gate starts green.** The 9 `SA` findings, the 18 unused symbols, the 9 real
  `errcheck` hits (handle, or `_ =` with a reason), and the 8 non-exhaustive switches: write the no-op
  cases out explicitly with a one-line comment each.
- **Race everywhere.** `test-backend-race` → `go test -race ./...`; CI's `backend` job runs it instead
  of the plain run, so the suite still runs once. Before flipping, confirm
  `TestPortPinRowRealPolicyValues` passes on the runner (it fails locally with and without `-race`,
  probably reading the developer box's real port/config — if so, fix its isolation here). If the job
  passes ~5 min, split the race run into its own job.
- **Docs.** `fab/project/code-quality.md` § Verification gains `just lint` as gate 0;
  `fab/project/code-review.md` gains "a new `switch` over a typed enum must pass `exhaustive`".

### C2 — Typed closed sets, with exhaustiveness that bites · size M–L

Make the compiler and `exhaustive` cover the values that matter. Depends on C1 (the linter must be in CI
for the new types to be checked).

- **Named types**, parsed once at the boundary:

  | Type | Values | Lives in |
  |---|---|---|
  | `AgentState` | `active`, `waiting`, `idle` (+ unknown → empty) | `internal/tmux` (constants exist at `tmux.go:648`, untyped) |
  | `Marker` | `<mode>[:<stage>]` — consider parsing into `{Mode, Stage}` with `Mode ∈ manual/auto/blocked`, `Stage ∈ 1..3` | `internal/validate` |
  | `Role`, `Owner` | `operator` | `internal/validate` |
  | `Flair` | the 16 flair tokens | `internal/validate` |

  Each gets constants, `Parse*(string) (T, error)` (replacing the `Validate*` string-message functions;
  the `closedSet` token slices stay the single source for the error message) and `String()`.
- **Setters take the type.** `internal/tmux` setters accept only the named types, so an unparsed
  `string` cannot reach `set-option`. Read paths parse, applying the existing "legacy marker values are
  normalized at every boundary" rule. HTTP handlers and CLI flags parse at the edge; the JSON wire stays
  plain strings (`type X string` marshals identically), so the frontend is untouched. Replace the raw
  `"waiting"`/`"idle"`/… literals outside the constant blocks with the constants.
- **Strict where it matters.** Review the 17 switches that pass only because of a `default`. For enums
  that must never be silently absorbed — the new types above and the `Ensure*Outcome` families printed
  by `cmd/rk` — replace the `default` with explicit cases and annotate the switch
  `//exhaustive:enforce`, so adding a value breaks the build. Leave genuine catch-alls alone.
- **Docs.** `code-quality.md` gains "a new closed set is a named type with constants and a `Parse`
  function, never a bare string"; memory (`architecture/backend-packages`, `agent-state`) updated at
  hydrate.

### C3 (optional) — nilaway survey · size S–M

Run `nilaway` once over non-test code (62 reports), triage, fix any real nil paths, and record the
result in the PR. No CI gate. Repeat only if a nil-panic bug ships.

---

## Out of scope

- Rewriting any part of the backend in Rust (the discussion's conclusion).
- Style-only lint (`ST*`, `S1*`, `gocritic`, `revive`) — noise for agent-written code with no bug
  payoff; revisit after C1 settles.
- Frontend type-safety (TypeScript strictness is a separate topic).

## Open questions

1. **How unforgeable should the C2 types be?** `type Marker string` can still be made with
   `validate.Marker(s)` anywhere. Options: (a) accept it and flag raw conversions in review, (b) a
   `forbidigo`/`ruleguard` rule banning the conversion outside its package (needs a spike to confirm it
   doesn't also flag type references), (c) a struct wrapper — fully unforgeable, but `exhaustive` can't
   check switches over it. Recommendation: (a) now, (b) if a raw conversion ever slips through.
2. **Marker as a struct?** Parsing `<mode>[:<stage>]` into `{Mode, Stage}` is the more Rust-like model
   (two small exhaustive enums instead of 12 flat tokens) but touches more call sites. Decide at C2 intake.
3. **CI budget.** Lint (~1–2 min) + whole-suite race (~2 min locally, more on a 4-vCPU runner) — fine as
   one job, or split?
