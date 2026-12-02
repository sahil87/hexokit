# Intake: Typed closed sets, with exhaustiveness that bites

**Change**: 261202-6shg-typed-closed-sets-exhaustive
**Created**: 2026-12-02

## Origin

> Execute step C2 (Typed closed sets, with exhaustiveness that bites) of the plan at
> /home/sahil/code/sahil87/hexokit/fab/plans/sahil/26-12-02-go-type-safety.md. Read the whole plan
> first (Decisions and Rules bind you), then implement only the C2 Brief.

One-shot `/fab-new` from a plan document (`fab/plans/sahil/26-12-02-go-type-safety.md`, "Rust's safety
benefits, in Go"). The plan has three changes; C1 (lint gate + race everywhere,
`261202-whgl-ci-lint-race-gates`) is already present on this branch as the cherry-picked commit
`42a6ad73 operator: cherry-pick gts-c1 dependency` — `app/backend/.golangci.yml`, `scripts/lint.sh`
(golangci-lint v2.15.0, pinned) and `just lint` exist, and `just lint` reports `0 issues`. This change
is **C2 only**; C3 (nilaway survey) is out of scope.

The plan's **Decisions** table binds this change:

| Decision | Binding content |
|---|---|
| Exhaustiveness rule | Rust parity: `default-signifies-exhaustive: true` stays the global rule. C2 makes only the enums that matter strict (per-switch `//exhaustive:enforce`) |
| Typed closed sets | `type Marker string` (etc.) with named constants and `ParseMarker(string) (Marker, error)`; tmux setters take the type; JSON wire format unchanged |
| nilaway | advisory only — not touched here |

Interaction: the agent surveyed the code, then asked the one question the plan explicitly deferred to
C2 intake (Open question 2: "Marker as a struct?"). **User chose: flat `type Marker string`** with 12
named constants plus the empty value — not a `{Mode, Stage}` struct — because the backend never
interprets mode or stage (it only validates, normalizes legacy tokens, stores and passes the value
through; only the frontend splits it). Open question 1 (unforgeability) is taken at the plan's own
recommendation, option (a): accept that `validate.Marker(s)` is writable anywhere and flag raw
conversions in review.

## Why

The values that flow into `tmux set-option` for the window/session closed-set options
(`@rk_win_marker`, `@rk_win_role`, `@rk_win_flair`, `@rk_ses_flair`, `@rk_win_owner`) and the
agent-lifecycle state read from `@rk_pane_agent_state` are plain `string`s today:

- `validate.Validate{Marker,Role,Flair,Owner}Value(string) string` return an error **message** string;
  nothing ties "validated" to the value that later reaches `tmux.SetWindowOptions` /
  `tmux.SetSessionFlair`. An unvalidated string can reach a setter and the compiler cannot tell.
  Constitution I requires user input be validated before any subprocess — today that is enforced only
  by convention.
- The agent-state constants (`AgentStateActive/Waiting/Idle` at `internal/tmux/tmux.go:655-659`) are
  untyped string constants, so `exhaustive` cannot see any switch over them.
- 16 switches in the backend pass the C1 lint gate only because of a `default` clause (measured below).
  For the `Ensure*Outcome` families printed by `cmd/rk`, adding a new outcome today silently falls into
  the `default` branch's message (e.g. `cmd/rk/code_server.go:397` prints "Restarted code-server" for
  any unlisted outcome) — exactly the class of bug a Rust `match` without `_` would refuse to compile.

If not done: the closed sets stay convention-guarded, new enum values silently fall into catch-all
branches, and C1's `exhaustive` linter has nothing important to check.

Why this approach (from the plan): a named `type X string` gives newtype-style "only parsed values reach
tmux" *and* lets `exhaustive` see the set, while marshalling identically to JSON (frontend untouched).
A struct wrapper would be unforgeable but blocks `exhaustive` — rejected.

## What Changes

### 1. Named types with constants, `Parse*`, and `String()`

All in their owning packages; each `Parse*` **replaces** the corresponding `Validate*Value`
string-message function. The existing ordered token slices (`markerTokens`, `roleTokens`,
`flairTokens`, `ownerTokens` in `internal/validate/validate.go:290-298`) stay the single source of
truth for membership and for the error message (`"{Label} must be one of: a, b, c (or empty to
clear)"` — the exact current text from `validateClosedSet`, now returned as an `error`).

| Type | Package | Constants | Notes |
|---|---|---|---|
| `Marker` | `internal/validate` | `MarkerNone = ""`, `MarkerManual = "manual"`, `MarkerManual1 = "manual:1"`, `MarkerManual2`, `MarkerManual3`, `MarkerAuto`, `MarkerAuto1..3`, `MarkerBlocked`, `MarkerBlocked1..3` (12 + empty) | Flat string (user decision). Bare mode = stage 1, unchanged |
| `Role` | `internal/validate` | `RoleNone = ""`, `RoleOperator = "operator"` | See "operator-run" below |
| `Owner` | `internal/validate` | `OwnerNone = ""`, `OwnerOperator = "operator"` | |
| `Flair` | `internal/validate` | `FlairNone = ""` + the 16 tokens: `rain scan nyan naruto onepiece pacman matrix aquarium nemo roadrunner invaders cube warp spidey ironman noon` | Used by window flair, session flair, and the `server_flairs` setting |
| `AgentState` | `internal/tmux` | `AgentStateUnknown = ""`, `AgentStateActive = "active"`, `AgentStateWaiting = "waiting"`, `AgentStateIdle = "idle"` | Converts the existing untyped block at `tmux.go:655-659`; unknown token → empty |

Shape (per type; `Marker` shown):

```go
// internal/validate
type Marker string

const (
	MarkerNone     Marker = ""
	MarkerManual   Marker = "manual"
	MarkerManual1  Marker = "manual:1"
	// … through MarkerBlocked3
)

// ParseMarker parses a raw @rk_win_marker value; "" is valid (unset).
func ParseMarker(s string) (Marker, error) // error text == today's ValidateMarkerValue message

func (m Marker) String() string { return string(m) }
```

- The token slices become (or are derived from) typed slices so a constant and its token cannot drift;
  a unit test asserts every constant is in the set and the set has no extra entries.
- The exported membership maps (`MarkerValues`, `RoleValues`, `FlairValues`, `OwnerValues`) may stay
  for read-side tolerant checks, re-keyed by the type or replaced by `Parse*` — implementer's call;
  every current external use (`internal/tmux/tmux.go:225,1266,1839,1849,1858`,
  `internal/settings/settings.go:964`) must go through the typed form.
- **`operator-run`**: `tmux.RoleOperatorRun = "operator-run"` (`tmux.go:118`) is a stored role value
  that is NOT user-settable. It becomes a typed `validate.Role` constant (e.g. `RoleOperatorRun`) that
  `ParseRole` (the user-settable parse used by HTTP/CLI) **rejects**, while the read path
  (`tmux.go:1839`: `validate.RoleValues[r] || r == RoleOperatorRun`) accepts it. `ClearWindowRoleExcept`
  semantics are unchanged.
- `AgentState`: `parseAgentState` (`tmux.go:799`) returns `AgentState`; `isAgentState` (`tmux.go:762`)
  becomes a typed check; struct fields `PaneInfo.AgentState` (`tmux.go:932`), `WindowInfo.AgentState`
  (`tmux.go:961`), `pane_target.go:105`, `api/operator.go:48`, and `sessions.rollupAgentState`
  (`internal/sessions/sessions.go:449`) carry `tmux.AgentState`. `PaneAgentState`
  (`pane_target.go:89`) returns it. JSON tags unchanged.

### 2. Setters take the type; read paths parse; edges parse

**Write side** — an unparsed `string` must not be able to reach `set-option` for these options through
any rk API:

- `tmux.SetSessionFlair(session string, flair validate.Flair, server string)`.
- The window options go through the generic batch `tmux.WindowOptionOp{Key string; Value *string}` /
  `SetWindowOptions` (`tmux.go:3094,3135`). Add typed op constructors in `internal/tmux`, e.g.
  `MarkerOp(validate.Marker) WindowOptionOp`, `RoleOp(validate.Role)`, `FlairOp(validate.Flair)`,
  `OwnerOp(validate.Owner)` — where the empty value produces the unset op (Value nil), matching the
  current "empty clears" contract in `api/windows.go` `buildWindowOptionOps`. All rk write paths for
  these four keys use the constructors:
  - `api/windows.go`: `validateWindowOption` (`:557-584`) parses (`validate.ParseMarker` …) instead of
    calling `Validate*Value`, and `buildWindowOptionOps` builds the four keys' ops from the parsed
    typed values (thread the parsed value from validation to op-building rather than re-parsing a raw
    string). Wire format and HTTP error text unchanged (400 with the same message).
  - `api/sessions.go:196` (session flair handler, `validate: validate.ValidateFlairValue`) parses to
    `validate.Flair` and calls the typed `SetSessionFlair`.
  - `cmd/rk/tab_mark.go:28`, `tab_flair.go:29`, `tab_owner.go:32` (all via `runTabOptionSet` in
    `tab_signal.go`) and `cmd/rk/role.go:97` parse at the flag/arg edge and write through the typed
    constructor/setter. CLI stdout/stderr text and exit codes unchanged.
  - Any other writer of these keys (snapshot restore `internal/snapshot/restore.go:382`, operator paths,
    `ClearWindowRoleExcept`) is switched to the typed path where it writes one of these values.
  - The generic `WindowOptionOp{Key, Value}` stays for open-valued keys (color, layout, web slots, note,
    code root). Raw construction of a closed-set key's op is not compiler-prevented (Open question 1,
    option a) — flagged in review.
- `internal/settings/settings.go:770`: the `server_flairs` map validator (`mapValue(…,
  validate.ValidateFlairValue, normalizeFlairValue)`) is adapted to `ParseFlair` (a small adapter if
  `mapValue` keeps a `func(string) string` signature); `normalizeFlairValue` (`:964`) uses the typed set.

**Read side** — parse at every boundary, applying the existing rule "legacy marker values are normalized
at every boundary":

- `tmux.NormalizeMarker(raw string) validate.Marker` (`tmux.go:221`): legacy flat tokens
  (`pipe/dotted/dashed/solid → manual:1`, `double → manual:2`, `thick → manual:3`, `hatch → blocked:2`,
  `block → blocked:3`) map forward first; valid tokens pass through; anything else → `MarkerNone`.
  Callers: `tmux.go:1832`, `layout.go:343`, `snapshot/restore.go:382`.
- `WindowInfo.Marker/Role/Flair/Owner` (and the layout-snapshot window struct, `snapshot.go:236`)
  become the typed fields; tolerant reads (`tmux.go:1266,1839,1849,1858`) parse and drop unknown
  values to empty exactly as today.
- JSON wire format is byte-identical (named string types marshal as strings; `omitempty` unchanged) —
  the frontend is untouched.

**Literals**: replace raw agent-state `"active"`/`"waiting"`/`"idle"` literals **in the agent-state
domain** outside the constant block with the typed constants. Do NOT touch same-spelled literals in
other domains: `WindowActivityActive/Idle` (`tmux.go:535-536,1763-1765` — window activity, a different
set), `FabDisplayState` comparisons (`api/sortwindows.go:34`), codex/fab status packages
(`internal/codexstate`, `internal/codexstatus`, `internal/fabstatus`), and the JS hook template strings
in `cmd/rk/agent_setup_markers.go`.

### 3. Strict exhaustiveness where it matters

Measured on this branch (pinned golangci-lint v2.15.0, `exhaustive` with
`default-signifies-exhaustive: false`, `--enable-only exhaustive`): **16** switches pass the gate only
via `default`:

| # | Switch | Missing (covered by default) | Proposed |
|---|---|---|---|
| 1 | `cmd/rk/code_server.go:397` | `daemon.EnsureAlreadyRunning`, `EnsureNoPort`, `EnsureStarted` | **enforce** (Ensure*Outcome) |
| 2 | `cmd/rk/gui.go:421` | `daemon.GUIEnsureDisabled`, `GUIEnsureStateDirFailed` | **enforce** (Ensure*Outcome) |
| 3 | `cmd/rk/openai_mcp.go:142` | `daemon.OpenAIMCPEnsureUnconfigured`, `OpenAIMCPEnsureInstallJobSpawned`, `OpenAIMCPEnsureStarted` | **enforce** (Ensure*Outcome) |
| 4 | `api/terminals_da.go:105` | `daMatchNone` | review |
| 5 | `cmd/rk/agent_setup.go:767` | `kindJSONHooksMerge` | review |
| 6 | `cmd/rk/agent_setup.go:1739` | `guiPointerDeclined` | review |
| 7 | `cmd/rk/doctor.go:678` | `tmux.ConfHandEdited` | review |
| 8 | `cmd/rk/doctor.go:1351` | `kindJSONHooksMerge` | review |
| 9 | `cmd/rk/reaper.go:194` | `tmux.ReapActionSkip` | review |
| 10 | `internal/inject/inject.go:363` | `observationNonSubmission` | review |
| 11 | `internal/mcp/exec.go:104` | `ArgString` | review |
| 12 | `internal/mcp/exec.go:129` | `ArgString`, `ArgBoolean` | review |
| 13 | `internal/mcp/result.go:156` | `ResultText` | review |
| 14 | `internal/mcp/schema.go:322` | `ArgString`, `ArgStringArray` | review |
| 15 | `internal/present/present.go:261` | `KindExternalURL` | review |
| 16 | `internal/tmux/tmux.go:3776` | `probeTimeout` | review |

(The plan's "17" counted before C1 wrote out the 8 non-exhaustive switches; 25 − 8 = 17 at plan time,
16 measured now.)

Rules:

- **Must enforce**: the three `cmd/rk` `Ensure*Outcome` switches (rows 1–3) and **every switch over a
  new C2 type** (`Marker`, `Role`, `Owner`, `Flair`, `AgentState`) that exists or is introduced. For
  each: replace the `default` with explicit cases (each case prints/does exactly what the `default` did
  for that value today — no behavior change — unless the value is impossible at that site, in which
  case it is an explicit case with a one-line comment saying why) and annotate the switch with
  `//exhaustive:enforce` on the line immediately above `switch`, so adding a value breaks lint.
- **Review rows 4–16**: for each, decide catch-all vs. must-not-be-silently-absorbed. Make it strict the
  same way only when a new value of that enum should force a decision at that site; leave genuine
  catch-alls (e.g. "any other kind renders as text") alone. Record each decision as a one-line entry in
  the plan's Assumptions/Design Decisions so the review can check it.
- The `exhaustive` linter in golangci-lint v2 honours the `//exhaustive:enforce` directive even with
  `default-signifies-exhaustive: true`; verify by temporarily adding a constant to one enforced enum and
  confirming `just lint` fails (then revert) — record the result.
- `just lint` must end at `0 issues`; the global config (`app/backend/.golangci.yml`) is NOT changed
  (Decision: Rust parity default stays).

### 4. Tests

- `internal/validate/validate_test.go`: table tests for each `Parse*` — every constant parses to
  itself, `""` parses to the None value, unknown tokens return an error whose text equals the previous
  `Validate*Value` message (the HTTP 400 / CLI error text is a user-visible contract). `ParseRole`
  rejects `"operator-run"`. A set-integrity test per type (constants ⇔ token slice).
- `internal/tmux`: `NormalizeMarker` still maps all 8 legacy tokens forward and drops unknowns;
  `parseAgentState` returns typed states and unknown → `AgentStateUnknown`; typed op constructors
  produce `Value == nil` for the None value.
- Existing API/CLI tests for `/api/windows/{id}/options`, session flair, `rk tab mark/flair/owner`,
  `rk role` keep passing unchanged (error text and wire shape unchanged). Update only call sites that
  passed raw strings to now-typed functions.
- `cd app/backend && go test ./...` and `just lint` green.

### 5. Docs

- `fab/project/code-quality.md` § Principles (Go backend) gains: "A new closed set is a named type with
  constants and a `Parse` function, never a bare string; setters take the type."
- `fab/project/code-review.md` already gained the C1 exhaustive rule; extend if needed with "a switch
  over a closed set that must never be silently absorbed carries `//exhaustive:enforce` and no
  `default`; raw conversions to a closed-set type (`validate.Marker(s)`) outside its package are a
  finding".
- Memory at hydrate: `run-kit/architecture/backend-packages` and `run-kit/agent-state` (and
  `run-kit/tmux-sessions` if it documents the marker/role/flair/owner validators).

## Affected Memory

- `run-kit/architecture/backend-packages`: (modify) `internal/validate` exports typed closed sets
  (`Marker`, `Role`, `Owner`, `Flair` + `Parse*`) instead of `Validate*Value` string-message functions;
  `internal/tmux` setters/op constructors take the types; `AgentState` type
- `run-kit/agent-state`: (modify) `AgentState` is a named type in `internal/tmux` with
  `active|waiting|idle` constants and unknown → empty
- `run-kit/tmux-sessions`: (modify) window/session closed-set option values are typed and parsed at
  every boundary (only if this file documents the validators — check at hydrate)
- `run-kit/architecture/overview`, `run-kit/api-and-sockets`, `run-kit/architecture/cli`, `run-kit/operator-actuation`, `run-kit/ui/visual-design`: (modify) replace references to the removed `Validate{Marker,Role,Flair,Owner}Value` / `{Marker,Role,Flair,Owner}Values` symbols with the typed `Parse*` API (found by review)
- `run-kit/architecture/testing`: (modify) `//exhaustive:enforce` convention for closed sets that must
  never be silently absorbed (alongside C1's lint-gate notes) — the directive is a marker; lint bites because the
  switch is default-less, and the `internal/exhaustiveguard` go/ast test keeps enforced switches default-less

## Impact

- **Packages**: `internal/validate`, `internal/tmux` (tmux.go, layout.go, pane_target.go),
  `internal/sessions`, `internal/snapshot`, `internal/settings`, `api` (windows.go, sessions.go,
  operator.go, plus the switch at terminals_da.go if made strict), `cmd/rk` (tab_mark, tab_flair,
  tab_owner, tab_signal, role, code_server, gui, openai_mcp, and any reviewed switch files),
  possibly `internal/mcp`, `internal/inject`, `internal/present`.
- **No behavior change**: HTTP wire format, HTTP status codes and error messages, CLI output/exit codes,
  and stored tmux option values are all unchanged. This is a type-level refactor + lint tightening →
  PR states `No recording: internal type refactor, no UI-observable change` (Constitution § PR
  Evidence).
- **Frontend**: untouched.
- **Size**: M–L (plan estimate). Mostly mechanical signature changes rippling through call sites and
  tests.

## Open Questions

- None blocking. Per-switch strict-vs-catch-all calls for rows 4–16 are decided and recorded at apply.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Scope is C2 only; C1 already present on branch (cherry-pick 42a6ad73), C3 out of scope | User instruction "implement only the C2 Brief"; C1 files verified present and `just lint` = 0 issues | S:95 R:85 A:95 D:95 |
| 2 | Certain | Marker is a flat `type Marker string` with 12 constants + empty, not a `{Mode, Stage}` struct | Asked — user chose flat string; backend never interprets mode/stage | S:95 R:70 A:90 D:95 |
| 3 | Certain | Global `default-signifies-exhaustive: true` stays; strictness is per-switch via `//exhaustive:enforce` | Plan Decisions table (binding) | S:95 R:85 A:90 D:90 |
| 4 | Certain | JSON wire format, HTTP error text, CLI output unchanged; frontend untouched | Plan: "JSON wire stays plain strings … frontend is untouched"; named string types marshal identically | S:90 R:80 A:90 D:90 |
| 5 | Certain | Unforgeability: option (a) — accept raw `validate.Marker(s)` conversions, flag in review; no forbidigo/ruleguard rule | Plan Open question 1 recommendation "(a) now, (b) if a raw conversion ever slips through" | S:80 R:85 A:80 D:75 |
| 6 | Confident | Window-option setters become typed op constructors (`MarkerOp`/`RoleOp`/`FlairOp`/`OwnerOp`) over the existing generic `WindowOptionOp` batch, rather than per-option tmux calls | Writes are batched through `SetWindowOptions` (one tmux exec per request); constructors keep batching while making the typed value the only input. Generic op stays for open-valued keys | S:60 R:75 A:70 D:60 |
| 7 | Certain | `Parse*` returns `error` whose text equals today's `Validate*Value` message; token slices remain the single source for that message | Plan: "the closedSet token slices stay the single source for the error message"; message is a user-visible contract (HTTP 400 / CLI) | S:80 R:80 A:85 D:80 |
| 8 | Confident | `operator-run` becomes a typed `validate.Role` constant that `ParseRole` rejects but the read path accepts | Today `RoleValues` excludes it while `tmux.go:1839` accepts it; preserves the not-user-settable contract | S:60 R:80 A:75 D:65 |
| 9 | Confident | `AgentState` lives in `internal/tmux` with `AgentStateUnknown = ""`; only agent-state-domain literals replaced (not window activity, fab display state, codex/fab status, JS hook templates) | Plan table places it in `internal/tmux`; same-spelled literals in other domains are different closed sets | S:75 R:85 A:80 D:75 |
| 10 | Confident | Must-enforce set = 3 `cmd/rk` Ensure*Outcome switches + any switch over a C2 type; the other 13 default-only switches are reviewed individually and left as catch-alls unless a new value must force a decision | Plan: "the new types above and the Ensure*Outcome families printed by cmd/rk … Leave genuine catch-alls alone"; measured list of 16 | S:80 R:85 A:75 D:70 |
| 11 | Certain | Exploding the `default` into explicit cases preserves today's per-value behavior exactly; impossible values get an explicit case with a one-line comment | No-behavior-change refactor; mirrors how C1 wrote out the 8 non-exhaustive switches | S:75 R:85 A:80 D:80 |
| 12 | Confident | `settings.server_flairs` validator moves to `ParseFlair` via a thin adapter if `mapValue` keeps its `func(string) string` signature | Smallest change to the settings registry; alternative is retyping `mapValue` generically | S:50 R:85 A:60 D:45 |

12 assumptions (7 certain, 5 confident, 0 tentative, 0 unresolved).
