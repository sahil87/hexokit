# Plan: Typed closed sets, with exhaustiveness that bites

**Change**: 261202-6shg-typed-closed-sets-exhaustive
**Intake**: `intake.md`

## Requirements

### Backend types: closed sets as named types

#### R1: Named closed-set types in `internal/validate`
`internal/validate` SHALL define `type Marker string`, `type Role string`, `type Owner string`, and `type Flair string`, each with exported named constants for every member plus a `…None = ""` constant (unset), and a `String() string` method. Marker constants: `MarkerManual`, `MarkerManual1`…`MarkerManual3`, `MarkerAuto`, `MarkerAuto1`…`MarkerAuto3`, `MarkerBlocked`, `MarkerBlocked1`…`MarkerBlocked3` (flat string — no `{Mode, Stage}` struct). Role: `RoleOperator = "operator"` and `RoleOperatorRun = "operator-run"` (stored-only). Owner: `OwnerOperator`. Flair: one constant per the 16 tokens (`rain scan nyan naruto onepiece pacman matrix aquarium nemo roadrunner invaders cube warp spidey ironman noon`). The ordered token slices SHALL be typed (or derived from the constants) so one source defines both membership and the error-message order.

- **GIVEN** the `validate` package
- **WHEN** a test enumerates each type's constants and its ordered token slice
- **THEN** the two sets are equal (no constant missing from the slice, no slice entry without a constant)

#### R2: `Parse*` replaces `Validate*Value`
`validate` SHALL provide `ParseMarker`, `ParseRole`, `ParseOwner`, `ParseFlair` — each `func(string) (T, error)` — and SHALL remove `ValidateMarkerValue`, `ValidateRoleValue`, `ValidateOwnerValue`, `ValidateFlairValue`. `""` parses to the None value with a nil error. An unknown token returns the None value and an error whose `Error()` text is byte-identical to the former validator's message (`"{Label} must be one of: a, b, c (or empty to clear)"`). `ParseRole` SHALL reject `"operator-run"` (not user-settable).

- **GIVEN** `ParseMarker("manual:2")` **WHEN** called **THEN** it returns `(MarkerManual2, nil)`
- **GIVEN** `ParseFlair("bogus")` **WHEN** called **THEN** the error text equals `"Flair must be one of: rain, scan, …, noon (or empty to clear)"`
- **GIVEN** `ParseRole("operator-run")` **WHEN** called **THEN** it returns an error

#### R3: `AgentState` named type in `internal/tmux`
`internal/tmux` SHALL define `type AgentState string` with `AgentStateUnknown = ""`, `AgentStateActive`, `AgentStateWaiting`, `AgentStateIdle` (converting the untyped block at `tmux.go:655-659`). `parseAgentState` SHALL return `AgentState` (unknown token → `AgentStateUnknown`); `PaneAgentState`, the `AgentState` struct fields (`PaneInfo`, `WindowInfo`, `pane_target.go` struct, `api/operator.go`), and `sessions.rollupAgentState` SHALL carry `tmux.AgentState`. Agent-state-domain raw literals outside the constant block SHALL use the constants; same-spelled literals in other domains (window activity `WindowActivity*`, `FabDisplayState`, `internal/codexstate`, `internal/codexstatus`, `internal/fabstatus`, JS hook templates in `cmd/rk/agent_setup_markers.go`) SHALL NOT change.

- **GIVEN** a pane option value `"waiting:1700000000"` **WHEN** parsed **THEN** the state is `AgentStateWaiting`
- **GIVEN** `"bogus:1"` **WHEN** parsed **THEN** the state is `AgentStateUnknown`

### Backend write/read paths: typed at the boundary

#### R4: Setters take the type
No rk code path SHALL write `@rk_win_marker`, `@rk_win_role`, `@rk_win_flair`, `@rk_win_owner`, or `@rk_ses_flair` from an unparsed `string`. `tmux.SetSessionFlair` SHALL take `validate.Flair` (and the `api` tmux-ops interface + test fakes follow). `internal/tmux` SHALL provide typed op constructors `MarkerOp(validate.Marker)`, `RoleOp(validate.Role)`, `FlairOp(validate.Flair)`, `OwnerOp(validate.Owner)` returning `WindowOptionOp`, where the None value yields `Value: nil` (unset). All rk writers of these keys — `api/windows.go` (`validateWindowOption`/`buildWindowOptionOps`), `api/sessions.go` session flair handler, `cmd/rk/tab_mark.go`/`tab_flair.go`/`tab_owner.go` via `tab_signal.go` `runTabOptionSet`, `cmd/rk/role.go`, snapshot restore, and any operator/role writers — SHALL go through a `Parse*` result and these constructors/setters. The generic `WindowOptionOp{Key, Value}` remains for open-valued keys.

- **GIVEN** `POST /api/windows/@1/options` with `{"options":{"@rk_win_marker":"auto:3"}}` **WHEN** handled **THEN** tmux receives `set-option -w -t @1 @rk_win_marker auto:3` exactly as before
- **GIVEN** the same with `"@rk_win_marker":""` **WHEN** handled **THEN** the option is unset (as before)
- **GIVEN** `rk tab mark bogus` **WHEN** run **THEN** it exits with the same usage error text and code as before

#### R5: Read paths parse; legacy markers normalize at every boundary
`tmux.NormalizeMarker` SHALL return `validate.Marker`, mapping the 8 legacy flat tokens forward first (`pipe/dotted/dashed/solid→manual:1`, `double→manual:2`, `thick→manual:3`, `hatch→blocked:2`, `block→blocked:3`), passing valid tokens through, and returning `MarkerNone` otherwise. `WindowInfo.Marker/Role/Flair/Owner`, the session flair field, and the snapshot window struct SHALL use the typed fields; tolerant reads drop unknown values to the None value exactly as today (role read accepts `RoleOperatorRun`).

- **GIVEN** a window whose `@rk_win_marker` is `thick` **WHEN** listed **THEN** `WindowInfo.Marker == MarkerManual3`
- **GIVEN** a window whose `@rk_win_role` is `operator-run` **WHEN** listed **THEN** `WindowInfo.Role == RoleOperatorRun`

#### R6: Wire and user-visible contracts unchanged
JSON encoding of every affected struct SHALL be byte-identical (named string types, same tags/`omitempty`); HTTP status codes and error bodies, CLI stdout/stderr text and exit codes, and stored tmux option values SHALL be unchanged. The frontend is not modified.

- **GIVEN** the existing api/cmd test suites **WHEN** run after the change **THEN** they pass without changing any expected wire/output string

#### R7: Settings registry uses the typed flair
`internal/settings` `server_flairs` SHALL validate via `validate.ParseFlair` (thin adapter if `mapValue` keeps its `func(string) string` signature) and `normalizeFlairValue` SHALL use the typed set.

- **GIVEN** setting `server_flairs` to `{"a":"bogus"}` **WHEN** applied **THEN** it is rejected with the same message as before

### Lint: strict exhaustiveness where it matters

#### R8: Must-enforce switches
The three `cmd/rk` Ensure*Outcome switches (`code_server.go:397` over `daemon.EnsureOutcome`, `gui.go:421` over `daemon.GUIEnsureOutcome`, `openai_mcp.go:142` over `daemon.OpenAIMCPEnsureOutcome`) and every switch over a C2 type (`Marker`, `Role`, `Owner`, `Flair`, `AgentState`) SHALL have no `default`, list every enum value explicitly (each value keeping exactly its current behavior; a value impossible at that site gets an explicit case with a one-line comment why), and carry `//exhaustive:enforce` on the line directly above `switch`. Under this repo's config (`explicit-exhaustive-switch` off, `default-signifies-exhaustive: true`) the directive is NOT what makes lint fail — every enum switch is already checked and a `default` satisfies it even under the directive; the bite comes from the switch having no `default`. The directive is the marker that a switch must stay default-less, and R12 makes that marker mechanically enforced. The global `.golangci.yml` (`default-signifies-exhaustive: true`) SHALL NOT change.

- **GIVEN** a new constant is added to `daemon.EnsureOutcome` **WHEN** `just lint` runs **THEN** it fails on `cmd/rk/code_server.go` (because the switch is default-less)
- **GIVEN** an enforced switch **WHEN** it has an empty case whose behavior is the post-switch code **THEN** that case carries a one-line comment saying so (code-review.md no-op-case rule)

#### R9: Review the remaining default-only switches
Each of the other 13 default-only switches (`api/terminals_da.go:105`, `cmd/rk/agent_setup.go:767,1739`, `cmd/rk/doctor.go:678,1351`, `cmd/rk/reaper.go:194`, `internal/inject/inject.go:363`, `internal/mcp/exec.go:104,129`, `internal/mcp/result.go:156`, `internal/mcp/schema.go:322`, `internal/present/present.go:261`, `internal/tmux/tmux.go:3776`) SHALL be classified as genuine catch-all (left alone) or must-not-absorb (made strict per R8). Each classification SHALL be recorded in this plan's `## Assumptions`.

- **GIVEN** the 13 switches **WHEN** apply finishes **THEN** each has a recorded classification and the strict ones follow R8

#### R10: Gates green
`just lint` SHALL report `0 issues` and `cd app/backend && go test ./...` SHALL pass. `## Notes` SHALL record the measured mechanism accurately: adding an enum constant fails lint at every default-less switch over that enum (with or without the directive), and an `//exhaustive:enforce` switch that has a `default` passes `exhaustive` but fails the R12 guard.

- **GIVEN** the finished change **WHEN** `just lint` and `go test ./...` run **THEN** both pass

#### R12: Enforced switches cannot regain a `default`
A mechanical check SHALL fail when any switch statement in `app/backend` (non-generated `.go` files, tests included) that is annotated `//exhaustive:enforce` contains a `default` clause. It SHALL be a Go test using `go/parser`/`go/ast` (directive = a `//exhaustive:enforce` comment ending on the line immediately above the `switch`, matching the linter's own placement), living in a small dedicated package (e.g. `app/backend/internal/exhaustiveguard`, `doc.go` + `guard_test.go`) so `go test ./...` and CI run it. Its failure message names `file:line` and says to remove the `default` and list the cases. It SHALL also report an `//exhaustive:enforce` comment that is not directly followed by a switch (a misplaced directive).

- **GIVEN** an enforced switch with a `default:` **WHEN** `go test ./internal/exhaustiveguard` runs **THEN** it fails naming the file:line
- **GIVEN** the finished tree **WHEN** the guard runs **THEN** it passes and has found at least the 3 Ensure*Outcome switches (assert a non-zero enforced-switch count so a broken walker cannot pass vacuously)

#### R13: Review should-fix follow-through
- `internal/tmux/legacy_options.go` migration rows for `@rk_marker`, `@rk_flair`, `@rk_role`, `@rk_session_flair` SHALL copy through a parsing `Transform` (marker via `NormalizeMarker`, flair via `ParseFlair`, role via the stored-role parse) so no rk path writes an unparsed value onto a closed-set key (R4 completeness); a value that does not parse is a Transform miss (existing seam semantics).
- The flair "ParseFlair → message string" adapter SHALL exist once (shared by `api/sessions.go` and `internal/settings`), not twice.
- `api/windows.go` SHALL thread the value parsed in validation into op-building (no re-parse; remove the dead `!ok → continue` arm); the redundant re-parses at `cmd/rk/role.go` and the session-flair set closure SHALL go.
- Agent-state "unknown" comparisons SHALL use `tmux.AgentStateUnknown` rather than `""` (mux_capture, mux_panes, cron/facts, operator/check_pane, sessions, pane_target).
- `TestClosedSetConstantsMatchTokens` SHALL be non-tautological: e.g. a default-less switch over each type in the test file (so `exhaustive` flags a constant missing from it) combined with the slice comparison, or a go/ast scan of the const block.
- A `cmd/rk` test SHALL pin the empty-positional behavior of `rk tab mark|flair|owner ""` (unset op, no stdout) — the accepted CLI behavior change (Assumption 19).

- **GIVEN** a legacy window carrying `@rk_marker=thick` **WHEN** the migration sweep runs **THEN** `@rk_win_marker` becomes `manual:3`

### Docs

#### R11: Code-quality and review rules
`fab/project/code-quality.md` § Principles SHALL gain: "**Go backend**: A new closed set is a named type with constants and a `Parse` function, never a bare string; setters take the type." `fab/project/code-review.md` § Project-Specific Review Rules SHALL gain: a switch over a closed set that must never be silently absorbed carries `//exhaustive:enforce` and no `default` (the directive is a marker; the R12 guard test enforces the no-`default` part, and lint bites only because the switch is default-less); a raw conversion to a closed-set type (e.g. `validate.Marker(s)`) outside its defining package is a finding.

- **GIVEN** the two files **WHEN** read **THEN** both rules are present

### Non-Goals

- Unforgeable closed-set types (struct wrappers or a forbidigo/ruleguard rule) — plan Open question 1 option (a): raw conversions are flagged in review instead
- Typing other string closed sets (window activity, fab display state, codex state) — outside the plan's C2 table
- Changing the global exhaustive config, nilaway (C3), or frontend code

### Design Decisions

#### Typed op constructors over the generic option batch
**Decision**: Closed-set window options are written via `tmux.MarkerOp/RoleOp/FlairOp/OwnerOp(T) WindowOptionOp`, keeping the generic batch.
**Why**: `/api/windows/{id}/options` applies a multi-key batch in one tmux exec; constructors keep batching while making a parsed value the only input.
**Rejected**: Per-option tmux setter calls — would split one exec into several and lose the atomic batch.
*Introduced by*: 261202-6shg-typed-closed-sets-exhaustive

#### Per-switch `//exhaustive:enforce` instead of a strict global rule
**Decision**: Strictness is opt-in per switch for enums that must never be silently absorbed.
**Why**: Rust-parity default (a `default` counts) avoids churning working catch-alls. With every enum switch already checked, a default-less switch breaks lint on a new value; the `//exhaustive:enforce` directive marks the switches that must stay default-less, and a go/ast guard test fails if one regains a `default` (the directive alone does nothing under `default-signifies-exhaustive: true`).
**Rejected**: `default-signifies-exhaustive: false` globally — would force rewriting genuine catch-alls.
*Introduced by*: 261202-6shg-typed-closed-sets-exhaustive

## Tasks

### Phase 1: Setup

- [x] T001 Define `Marker`, `Role`, `Owner`, `Flair` types, constants (incl. `RoleOperatorRun`), typed token slices, `String()`, and `ParseMarker/ParseRole/ParseOwner/ParseFlair` in `app/backend/internal/validate/validate.go`; remove `Validate{Marker,Role,Flair,Owner}Value`; keep error text byte-identical; adapt or replace the exported `*Values` maps <!-- R1 R2 -->
- [x] T002 Update `app/backend/internal/validate/validate_test.go`: per-type parse tables (every constant, `""`, unknown → exact message), `ParseRole("operator-run")` rejection, constants⇔token-slice integrity tests <!-- R1 R2 -->

### Phase 2: Core Implementation

- [x] T003 Convert agent state to `type AgentState` in `app/backend/internal/tmux/tmux.go` (constants, `isAgentState`, `parseAgentState`, struct fields), `internal/tmux/pane_target.go` (`PaneAgentState` + struct), `internal/sessions/sessions.go` (`rollupAgentState`), `api/operator.go`; replace agent-state-domain literals with constants; update affected tests <!-- R3 -->
- [x] T004 In `app/backend/internal/tmux`: `NormalizeMarker` returns `validate.Marker`; `WindowInfo.Marker/Role/Flair/Owner` and session flair field typed; tolerant reads (`tmux.go` ~1266, ~1832-1858, `layout.go` ~343) parse; `SetSessionFlair(session string, flair validate.Flair, server string)`; add `MarkerOp/RoleOp/FlairOp/OwnerOp`; update `ClearWindowRoleExcept` if it writes role values; update tmux tests <!-- R4 R5 -->
- [x] T005 Update `app/backend/internal/snapshot` (`snapshot.go`, `restore.go`) to the typed fields and constructors <!-- R4 R5 -->
- [x] T006 Update `app/backend/api/windows.go` (`validateWindowOption` parses; `buildWindowOptionOps` builds the four keys via typed constructors from parsed values), `api/sessions.go` session flair handler (parse → typed `SetSessionFlair`; adjust `sessionStringOption` or give flair its own typed path), the api tmux-ops interface and fakes, and `api/operator.go` uses; update api tests only where signatures changed <!-- R4 R6 -->
- [x] T007 Update `app/backend/cmd/rk/tab_signal.go` `runTabOptionSet` + `tab_mark.go`, `tab_flair.go`, `tab_owner.go`, and `cmd/rk/role.go` to parse at the edge and write via the typed constructors; CLI text/exit codes unchanged; update cmd tests only where signatures changed <!-- R4 R6 -->
- [x] T008 Update `app/backend/internal/settings/settings.go` `server_flairs` validator to `ParseFlair` (adapter) and `normalizeFlairValue` to the typed set <!-- R7 -->
- [x] T009 Sweep remaining compile errors / raw writers across `app/backend` (`go build ./... && go vet ./...`), routing every closed-set write through `Parse*` + typed setters/constructors <!-- R4 R6 -->

### Phase 3: Integration & Edge Cases

- [x] T010 Make strict (`//exhaustive:enforce`, explicit cases, no `default`, identical per-value behavior) the switches in `app/backend/cmd/rk/code_server.go` (~397), `cmd/rk/gui.go` (~421), `cmd/rk/openai_mcp.go` (~142), and any switch over a C2 type <!-- R8 -->
- [x] T011 Classify the 13 other default-only switches (list in R9); make the must-not-absorb ones strict per R8; record each classification as a row in `## Assumptions` <!-- R9 -->
- [x] T012 Run `just lint` (from repo root; ensure `app/backend/build/tmux.conf` exists) and `cd app/backend && go test ./...`; verify `//exhaustive:enforce` bites by temporarily adding a constant to `daemon.EnsureOutcome`, confirming lint fails, reverting; record outcome in `## Notes` <!-- R10 -->

### Phase 4: Polish

- [x] T013 [P] Add the closed-set principle to `fab/project/code-quality.md` § Principles and the enforce/raw-conversion review rule to `fab/project/code-review.md` § Project-Specific Review Rules <!-- R11 -->

### Phase 5: Rework (review cycle 1)

- [x] T014 Correct `## Notes` (enforce-bites line) to the measured mechanism per R10, and update `fab/project/code-review.md` / `code-quality.md` wording if it implies the directive alone bites <!-- R10 R11 -->
- [x] T015 Add the enforced-switch guard: `app/backend/internal/exhaustiveguard/doc.go` + `guard_test.go` (go/ast walk of `app/backend` .go files; fail on `default` under `//exhaustive:enforce`; fail on a misplaced directive; assert enforced-switch count > 0); prove it fails by temporarily adding a `default` to one enforced switch, then revert; record in `## Notes` <!-- R12 -->
- [x] T016 Add one-line comments to the empty cases in enforced switches: `cmd/rk/doctor.go` (`case kindJSONHooksMerge:` ~1358), `internal/inject/inject.go` (`case observationNonSubmission:` ~369), `internal/present/present.go` (`case KindExternalURL:` ~281), `cmd/rk/mux_send.go` (`case tmux.AgentStateIdle:` ~370) — or move the post-switch body into the case <!-- R8 -->
- [x] T017 Parsing Transforms for the four closed-set rows in `app/backend/internal/tmux/legacy_options.go` + test (`@rk_marker=thick` → `manual:3`; unparseable flair → miss) <!-- R13 -->
- [x] T018 Consolidate the flair message adapter (`api/sessions.go`, `internal/settings/settings.go`); thread parsed values in `api/windows.go` (drop re-parse + dead arm); drop redundant re-parses in `cmd/rk/role.go` and the session-flair set closure <!-- R13 -->
- [x] T019 [P] Replace agent-state `""` unknown comparisons with `tmux.AgentStateUnknown` at the sites listed in R13 <!-- R13 -->
- [x] T020 [P] Make `TestClosedSetConstantsMatchTokens` (`internal/validate/validate_test.go`) non-tautological; add the `cmd/rk` empty-positional test for `rk tab mark|flair|owner ""` <!-- R13 -->
- [x] T021 Re-run gates: `just lint` → 0 issues; `cd app/backend && go test ./...` green <!-- R10 -->

## Execution Order

- T001 blocks T002–T009 (every caller depends on the new types)
- T003–T008 may proceed in any order after T001; T009 closes remaining compile errors
- T010–T011 after T009 (switch files must compile); T012 last
- Rework: T014–T020 any order; T021 last

## Acceptance

### Functional Completeness

- [x] A-001 R1: `validate` exports `Marker`, `Role`, `Owner`, `Flair` with the listed constants (Marker flat, 12 + None; Role incl. `RoleOperatorRun`) and `String()`; constants⇔token-slice integrity tests pass
- [x] A-002 R2: `ParseMarker/ParseRole/ParseOwner/ParseFlair` exist with `(T, error)`; the four `Validate*Value` functions are gone; error text is byte-identical to the former messages
- [x] A-003 R3: `tmux.AgentState` is a named type used by `parseAgentState`, `PaneAgentState`, struct fields, `rollupAgentState`, and `api/operator.go`; no agent-state raw literals remain outside the constant block; other domains' literals untouched
- [x] A-004 R4: `SetSessionFlair` takes `validate.Flair`; `MarkerOp/RoleOp/FlairOp/OwnerOp` exist and every rk writer of the five closed-set options goes through them or the typed setter — the cycle-0 caveat (legacy migration rows copying raw) is resolved by R13's parsing Transforms
- [x] A-005 R5: `NormalizeMarker` returns `validate.Marker`; typed `WindowInfo`/snapshot fields; tolerant reads parse
- [x] A-006 R7: `server_flairs` validates via `ParseFlair`
- [x] A-007 R8: the three Ensure*Outcome switches and all C2-type switches have `//exhaustive:enforce`, explicit cases, no `default`
- [x] A-008 R9: each of the 13 other default-only switches is classified in `## Assumptions`
- [x] A-009 R11: code-quality.md and code-review.md carry the new rules

### Behavioral Correctness

- [x] A-010 R6: JSON wire shape, HTTP error text/status, CLI output/exit codes and stored tmux values are unchanged — existing api/cmd tests pass with no expected-string edits — api/cmd test diffs are type-signature only, no expected-string edits; documented deviations A18 (restore drops unparseable values) and A19 (`rk tab mark/flair/owner ""` unsets, prints nothing) judged acceptable
- [x] A-011 R8: each exploded `default` preserves the prior per-value behavior (same message/action per outcome)

### Scenario Coverage

- [x] A-012 R5: tests cover all 8 legacy markers mapping forward and unknown → `MarkerNone`; role read accepts `operator-run`
- [x] A-013 R3: tests cover typed `parseAgentState` incl. unknown → `AgentStateUnknown`
- [x] A-014 R4: typed op constructors produce `Value == nil` for the None value (test)

### Edge Cases & Error Handling

- [x] A-015 R2: `""` parses to None with nil error for every type; `ParseRole("operator-run")` errors

### Verification

- [x] A-016 R10: `just lint` reports `0 issues`; `go test ./...` passes; the enforce-bites check is recorded in `## Notes` — re-assessed in cycle 1: `just lint` → `0 issues`; affected packages (exhaustiveguard, tmux, validate, settings, api, cmd/rk, inject, present, sessions, cron, operator) all `ok`; Notes now record the measured mechanism (bite = default-less switch; directive is a marker kept honest by the R12 guard), matching the cycle-0 probe

### Rework (cycle 1)

- [x] A-022 R12: `internal/exhaustiveguard` guard test exists, fails on a `default` under `//exhaustive:enforce` (demonstrated and recorded), reports misplaced directives, asserts a non-zero enforced count, and passes on the tree — `TestScanDetects` fixtures pin the default (switch + type switch), misplaced, and generated-file cases; `TestEnforcedSwitchesHaveNoDefault` passes on the tree (21 enforced switches, asserts ≥3); live demo recorded in Notes
- [x] A-023 R8: every empty case in an enforced switch carries a one-line comment (or the body moved into the case) — AST scan of all 21 `//exhaustive:enforce` switches: 11 empty cases, all commented (incl. the four added at doctor.go:1358, inject.go:369, present.go:281, mux_send.go:370)
- [x] A-024 R13: legacy migration rows for the four closed-set keys parse via Transform; test covers a legacy marker mapping forward — `legacyMarkerValue`/`legacyFlairValue`/`legacyRoleValue` on `@rk_marker`/`@rk_flair`/`@rk_role`/`@rk_session_flair` (`legacy_options.go:77-82`); `TestLegacyClosedSetTransforms` + `TestMigrateLegacyOptions_closedSetValuesParsed` (thick → manual:3, bogus flair → miss with Old unset)
- [x] A-025 R13: one flair message adapter; windows.go threads parsed values (no re-parse/dead arm); role.go and session-flair re-parses removed — `validate.FlairOrMessage` shared by `api/sessions.go` (generic `sessionStringOption[T]`) and `settings.validateFlairValue`; `parseClosedSetOp` runs once in the validation loop and `buildWindowOptionOps` consumes `closedOps`
- [x] A-026 R13: agent-state unknown comparisons use `tmux.AgentStateUnknown` — all listed non-test sites converted; only `_test.go` comparisons in `internal/tmux` still use `""` (outside R13's site list)
- [x] A-027 R13: constants⇔tokens test is non-tautological; empty-positional CLI test pins Assumption 19 — `constValuesByType` go/ast-scans validate.go's const blocks; `TestTabSignalEmptyPositionalUnsets` covers mark/flair/owner
- [x] A-028 R10: `## Notes` states the measured mechanism (no claim that the directive alone bites) — Notes, R8, R10, the Design Decision, `code-review.md` and `exhaustiveguard/doc.go` all state the bite is the absent `default`

### Code Quality

- [x] A-017 Pattern consistency: New code follows naming and structural patterns of surrounding code
- [x] A-018 No unnecessary duplication: Existing utilities (`closedSet`, `validateClosedSet`) reused rather than reimplemented
- [x] A-019 No magic strings: closed-set and agent-state values referenced via constants outside their defining blocks
- [x] A-020 Comment discipline: no narration or change-id citations in new comments; impossible-case comments state the constraint — the cycle-0 caveat (four uncommented fall-through cases) is resolved (A-023)
- [x] A-021 All tmux interaction stays in `internal/tmux` (no inline set-option construction elsewhere)

## Notes

- Check items as you review: `- [x]`
- All acceptance items must pass before `/fab-continue` (hydrate)
- If an item is not applicable, mark checked and prefix with **N/A**: `- [x] A-NNN **N/A**: {reason}`
- Measured enforcement mechanism (R10, corrected in rework): `exhaustive` checks every enum switch already, and under `default-signifies-exhaustive: true` a `default` satisfies it whether or not the switch carries `//exhaustive:enforce` — the directive alone changes nothing. With a temporary `EnsureBiteProbe` constant appended to `daemon.EnsureOutcome`, `just lint` failed with `missing cases in expression switch: daemon.EnsureBiteProbe (exhaustive)` at `cmd/rk/code_server.go:399` (restart switch), `cmd/rk/code_server.go:377` (start switch) and `api/codeserver.go:33` (3 issues) — every one a default-less switch. The bite is the absence of `default`; the directive marks the switches that must stay that way.
- Guard demonstration (R12): adding a temporary `default:` to the enforced switch in `cmd/rk/gui.go` left `just lint`/golangci-lint at `0 issues`, but `go test ./internal/exhaustiveguard` failed with `…/cmd/rk/gui.go:422:2: //exhaustive:enforce switch has a default clause (…/gui.go:438:2) — remove the default and list the cases explicitly`; reverted, guard green again. The guard's own fixture test (`TestScanDetects`) also pins the misplaced-directive and type-switch cases, and the tree scan asserts at least 3 enforced switches.
- Gates at apply end (after rework): `just lint` → `0 issues`; `cd app/backend && go test ./...` → all 55 packages `ok` (54 plus `internal/exhaustiveguard`). `app/backend/.golangci.yml` unchanged.

## Deletion Candidates

- `app/backend/internal/tmux/tmux.go:118` `tmux.RoleOperatorRun` — still just an alias of `validate.RoleOperatorRun`; its one non-test external use (`internal/snapshot/snapshot.go:181`) plus the cron/operatorloop/snapshot tests and tmux-internal users could reference the validate constant directly
- (cycle 0 entries resolved by the rework: the `closedSetOp` `!ok → continue` arm in `api/windows.go`, the `cmd/rk/role.go` `ParseRole` re-check, and the session-flair `set`-closure re-parse in `api/sessions.go` are all gone)

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | `RoleOperatorRun` moves to `validate` as a typed Role constant (tmux may alias it) | Intake assumption 8; a single typed home for every stored role value | S:75 R:85 A:80 D:80 |
| 2 | Confident | Unknown token parse returns the None value alongside the error | Callers ignore the value on error; None is the safe zero | S:70 R:90 A:80 D:70 |
| 3 | Confident | Exported `*Values` maps may be dropped if every user moves to `Parse*` | Intake leaves it to the implementer; fewer exports = less forgery surface | S:60 R:85 A:70 D:60 |
| 4 | Certain | R9 `api/terminals_da.go:105` — genuine catch-all (left alone) | `daMatchNone` is the default "not a query" arm: held bytes are forwarded unmodified, the safe fallthrough for a three-state matcher | S:80 R:90 A:85 D:80 |
| 5 | Certain | R9 `cmd/rk/agent_setup.go:769` — must-not-absorb (strict) | The default routed any installer kind through `applyAgentHooks`; a new kind must choose its own writer, so `kindJSONHooksMerge` is now explicit | S:80 R:90 A:85 D:80 |
| 6 | Confident | R9 `cmd/rk/agent_setup.go:1741` — must-not-absorb (strict) | The default (`guiPointerDeclined`) decides whether startup-file blocks are written; a new pointer state must pick a posture | S:70 R:90 A:80 D:70 |
| 7 | Confident | R9 `cmd/rk/doctor.go:678` — must-not-absorb (strict) | The default asserted "hand-edited" in a diagnostic; a new config state would be misreported as the user's edit | S:70 R:90 A:80 D:70 |
| 8 | Certain | R9 `cmd/rk/doctor.go:1351` — must-not-absorb (strict) | The default chose the JSON-hooks status checker for any agent kind, mirroring row 5 | S:80 R:90 A:85 D:80 |
| 9 | Confident | R9 `cmd/rk/reaper.go:194` — genuine catch-all (left alone) | Display-only label fallback; `ReapActionSkip` is never recorded in the dry-run plan and a mislabel executes nothing | S:70 R:90 A:80 D:70 |
| 10 | Certain | R9 `internal/inject/inject.go:363` — must-not-absorb (strict) | The default (`observationNonSubmission`) triggers a re-send; a new verdict silently resending text is a double-submit hazard | S:80 R:90 A:85 D:80 |
| 11 | Confident | R9 `internal/mcp/exec.go:104` — must-not-absorb (strict) | The default asserted `v.(string)`; a new `ArgType` would panic or render wrong argv, so `ArgString` is explicit | S:75 R:90 A:80 D:70 |
| 12 | Confident | R9 `internal/mcp/exec.go:129` — must-not-absorb (strict) | Same argv rule for positionals; `ArgBoolean` is an explicit no-op case (no policy row declares a positional boolean) | S:75 R:90 A:80 D:70 |
| 13 | Certain | R9 `internal/mcp/result.go:156` — genuine catch-all (left alone) | `ResultText` is the universal rendering: any outcome can be shown as text, so any other kind legitimately falls to it | S:80 R:90 A:85 D:80 |
| 14 | Confident | R9 `internal/mcp/schema.go:322` — must-not-absorb (strict) | The default advertised any `ArgType` to the model as `"string"`; `ArgString`/`ArgStringArray` are now explicit | S:70 R:90 A:80 D:70 |
| 15 | Certain | R9 `internal/present/present.go:261` — must-not-absorb (strict) | The default derived a slot URL for `KindExternalURL` only; a new target kind must define its own URL | S:80 R:90 A:85 D:80 |
| 16 | Certain | R9 `internal/tmux/tmux.go:3821` — must-not-absorb (strict) | The default (`probeTimeout`) decides whether a server is kept or dropped from `/api/servers`; a new probe result must choose | S:80 R:90 A:85 D:80 |
| 17 | Confident | `validate.ParseStoredRole` (accepts `operator-run`) and `tmux.ParseAgentState` are exported for tolerant reads and CLI tokens | Keeps every raw-string→closed-set conversion inside the defining package (no `validate.Role(s)` in callers) | S:65 R:85 A:75 D:65 |
| 18 | Confident | Snapshot restore re-parses captured closed-set values; unparseable flair/role/owner are dropped, legacy markers still normalize, restore still never unsets | The snapshot file is untrusted disk input and R4 forbids writing unparsed values; previously such values were written raw | S:60 R:80 A:70 D:60 |
| 19 | Confident | `rk tab mark/flair/owner ""` (an explicitly empty positional) now unsets the option and prints nothing instead of setting `""` and printing an empty line | R4 maps the None value to an unset op; stored option reads are identical (both read empty) and no test covers the empty positional | S:55 R:80 A:70 D:60 |
| 20 | Confident | `internal/inject` keeps a `string` state reader (`ReadyOpts.State`); the riff/cmd callers adapt `tmux.PaneAgentState` with `.String()` | inject deliberately does not import the tmux state layer and only tests for non-empty | S:70 R:85 A:80 D:70 |
| 21 | Confident | The existing sweep test seed `@rk_marker=solid` now expects `@rk_win_marker=manual:1` (previously `solid`) | R13 requires the marker migration row to parse via `NormalizeMarker`, so the legacy flat token maps forward; the old expectation encoded the unparsed copy this requirement removes | S:75 R:85 A:80 D:70 |

21 assumptions (8 certain, 13 confident, 0 tentative).
