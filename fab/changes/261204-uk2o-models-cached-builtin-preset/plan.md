# Plan: Models Without the Wait; the Built-in Preset From gig

**Change**: 261204-uk2o-models-cached-builtin-preset
**Intake**: `intake.md`

Binding context: step K2 of gig's `fab/plans/sahil/26-12-04-gig-settings-contract.md` (read from
`/home/sahil/code/sahil87/gig/fab/plans/sahil/26-12-04-gig-settings-contract.md`). Its Rules 4–6 and 11 bind:
each part's failing tests are written and committed FIRST in their own commit whose message starts `test:`,
ahead of that part's code commit; hexokit tests run against the fake gig (`internal/testutil/gig.go`) and the
browser stub (`tests/e2e/_gig-stub.ts`), both updated to gig's real shapes (recorded in `intake.md` § Rule 6);
nothing is installed and no real config is touched.

## Requirements

### Settings client: models read

#### R1: The models read never discovers
`gigsettings.Client.Models` SHALL run `gig models --json --cached` under the ordinary settings timeout
(`gigsettings.Timeout`, 5 s). It MUST NOT pass `--refresh`. `GET /api/gig/models` keeps its response shape
(`{"models": [{cli, discovery?, from?, fetched_at?, models: [...]}], "warnings"?}`).

- **GIVEN** a fake gig that records its argv
- **WHEN** `GET /api/gig/models` is served
- **THEN** gig was run exactly once with `models --json --cached`
- **AND** the call's deadline is the 5 s settings timeout, not the refresh bound

#### R2: An explicit refresh
`gigsettings.Client.RefreshModels` SHALL run `gig models --json --refresh` under a refresh bound of 15 s
(the existing constant, renamed `RefreshTimeout`, `Client.RefreshTimeout` field; the `ModelsTimeout` name is
removed). `POST /api/gig/models/refresh` (`handleRefreshGigModels`, registered beside `GET /api/gig/models`)
SHALL return the same document shape as the GET, carrying gig's envelope `warnings`. A gig failure (exit 1 —
no CLI answered — or any `ExitError`) SHALL be reported through the existing `writeGigError` mapping.

- **GIVEN** a fake gig whose `models --json --refresh` prints a schema-1 envelope with one CLI
  `{"cli":"codex","from":"stale-cache","fetched_at":"2026-12-03T08:00:00Z",…}` and the warning
  `codex: model discovery failed: boom; using models cached at 2026-12-03T08:00:00Z`
- **WHEN** `POST /api/gig/models/refresh` is called
- **THEN** gig ran `models --json --refresh` and the response is `200` with that CLI and that warning
- **AND** when the fake exits 1 with an error envelope, the response is the mapped gig error (non-2xx) with gig's message

### Settings > Agents: models strip

#### R3: Each CLI's source and age are shown
The Agents tab SHALL show a **Models** strip listing each CLI from the models document with where its list
came from: `cache` or `discovered` → `fetched <relative time>` from `fetched_at`; `stale-cache` →
`fetched <relative time>` plus a visible **refresh due** mark; `definition` → `from its definition`.
Opening the tab reads `GET /api/gig/models` once and never calls refresh.

- **GIVEN** the stub's models document with `claude` at `cache`, `codex` at `stale-cache` and `agy` at `definition`
- **WHEN** the Agents tab opens
- **THEN** the strip shows a fetched time for `claude` and `codex`, a "refresh due" mark on `codex` only, and `agy` as from its definition
- **AND** no request is made to `/api/gig/models/refresh`

#### R4: Refresh models action
The strip SHALL carry a **Refresh models** button that POSTs `/api/gig/models/refresh`. While in flight it is
disabled and reads `Refreshing…`. On success the strip and every model cell in the preset editor redraw from
the reply, and gig's `warnings` are listed under the strip. On a failed request the previous models are kept
unchanged and gig's error message is shown under the strip. The action SHALL also be registered in the command
palette as `Settings: Refresh agent models` (Constitution V), which opens the Agents tab and runs the same refresh.

- **GIVEN** the Agents tab is open with the stub's models
- **WHEN** Refresh models is pressed and the stub answers with `codex` now `discovered` and one warning
- **THEN** `codex` loses its "refresh due" mark and the warning text is shown
- **AND** **GIVEN** the stub is told to fail the refresh, **WHEN** Refresh models is pressed, **THEN** the strip still shows the previous list and gig's error message is visible

### Built-in preset (option (a), decided at intake)

#### R5: The hook names the built-in by mark, not by name
`xk gig-context` (`pickGigContextAnswer`, `cmd/rk/gig_context.go`) SHALL answer a stored `none` at any scope
with exactly `{"builtin":true,"source":"<tab W|group S|workspace V>"}` — no `preset` key. Every other answer is
unchanged: `{"preset":"<name>","source":"…"}` with no `builtin` key. The hook still runs only its one tmux query.

- **GIVEN** a pane whose tab option `@rk_win_agent_preset` is `none`
- **WHEN** the hook runs
- **THEN** it prints `{"builtin":true,"source":"tab <window>"}` followed by a newline
- **AND** a tab set to `mine` still prints `{"preset":"mine","source":"tab <window>"}`

#### R6: The daemon takes the built-in name from gig
`riff`'s spawn-path resolution (`resolveGig`, used by `ResolveAgent`, `ResolveAgentOr`, `ResolveHeadlessAgent`)
SHALL, for the reserved `none`, run `gig preset ls --json` (through `ListPresets`) and pass the name of the row
with `builtin: true` as `--preset` to `gig who`, and that same name to `gig start` / `gig run` (the existing
`usedPreset` flow). `riff.GigPreset` and `gigsettings.Preset` gain `Builtin bool \`json:"builtin"\``. When the
list cannot be read or no row is marked, resolution SHALL proceed without `--preset` (gig's own chain) and log a
warning. `GigBuiltinPreset` SHALL be deleted; no `"claude"` literal remains as the built-in stand-in.

- **GIVEN** a fake gig whose `preset ls --json` marks a preset named `house` as `builtin: true`
- **WHEN** a spawn resolves the `session` role with preset `none`
- **THEN** gig is called `preset ls --json`, then `who session --preset house --json`, and the launcher is `gig start session --preset house --`
- **AND** **GIVEN** `preset ls` fails or marks no row, **THEN** `who session --json` runs without `--preset` and a warning is logged

#### R7: The Settings label names gig's built-in from gig
The machine-default select's unset option SHALL read `None — gig's built-in default (<name>)` with `<name>` from
the `builtin: true` row of the preset list the Agents panel already reads (`GigPresetRow.builtin?: boolean`), and
`None — gig's built-in default` when no row is marked. The `(claude)` literal is removed.

- **GIVEN** the stub's preset rows mark `claude` as built-in
- **WHEN** the Agents tab renders the machine default select
- **THEN** its first option reads `None — gig's built-in default (claude)`
- **AND** with no marked row it reads `None — gig's built-in default`

### Non-Goals

- Any gig or fab-kit change — K2 consumes C2 as shipped.
- Periodic or automatic model refresh — the page re-reads only on open and on the explicit action (no polling, per the anti-patterns).
- A new doctor floor — `minGigPresetVersion = v0.5.0` already names the release carrying C1 and C2.
- Changing the spawn-dialog / chooser wording that describes `none` (`no preset, even the machine default`).

### Design Decisions

#### The models read is cache-only; discovery is an explicit action
**Decision**: The Agents tab reads `gig models --json --cached` under the ordinary 5 s bound; discovery runs only from the Refresh models action (`gig models --json --refresh`, 15 s bound).
**Why**: A cold `gig models --json` runs discovery (up to 3 s per CLI) and stalled the tab's open; gig now answers from disk and marks stale entries, so the cost moves to the moment the user asks for it.
**Rejected**: Keeping the 15 s read with discovery on a miss — the stall the plan names as problem 6.
*Introduced by*: 261204-uk2o-models-cached-builtin-preset

#### hexokit asks gig which preset is built-in
**Decision**: A stored `none` is answered by the context hook as `{"builtin": true}` and resolved by the daemon and the Settings label from the `builtin` row of `gig preset ls --json`; hexokit holds no copy of the name.
**Why**: gig owns its default; a copy in hexokit silently answers the wrong preset if gig's built-in changes. The hook has 300 ms and cannot ask gig, so it answers with the mark and gig resolves it.
**Rejected**: (b) daemon-only, keeping the hook's constant — leaves one copy and buys little; (c) keeping the constant everywhere.
*Introduced by*: 261204-uk2o-models-cached-builtin-preset

## Tasks

### Phase 1: Part 1 tests (commit `test: …` before any Part 1 code)

- [x] T001 Update the fakes for the models reads: `app/backend/internal/testutil/gig.go` (helpers to answer `models --json --cached` / `--refresh` and to fail a refresh; argv recorded via the existing call log) and `app/frontend/tests/e2e/_gig-stub.ts` (`MODELS` entries with `from`/`fetched_at` — one `cache`, one `stale-cache`, one `definition`; route `POST models/refresh`; a switch to fail it) plus `app/frontend/src/test-utils/gig-fixtures.ts` <!-- R1 R2 R3 R4 -->
- [x] T002 [P] Failing Go tests: `app/backend/internal/gigsettings/gigsettings_test.go` (Models passes `--cached`, never `--refresh`, uses `Timeout`; RefreshModels passes `--refresh`, uses `RefreshTimeout`, carries warnings, maps exit 1) and `app/backend/api/gig_presets_test.go` (GET reads cached; POST `/api/gig/models/refresh` returns the doc / maps a failure) <!-- R1 R2 -->
- [x] T003 [P] Failing frontend tests: `app/frontend/src/api/client.test.ts` (`refreshGigModels` POSTs `/api/gig/models/refresh`), `app/frontend/src/components/settings-agents-panel.test.tsx` and/or `settings-agent-presets.test.tsx` (strip rows, refresh-due mark on stale-cache only, refresh redraws and shows warnings, failure keeps the old list and shows the error, open never refreshes), palette test for `Settings: Refresh agent models` <!-- R3 R4 -->
- [x] T004 Failing Playwright spec in `app/frontend/tests/e2e/settings-agents.spec.ts` (with Constitution intent comments): opening the tab makes no refresh request; Refresh models updates the strip; a failed refresh keeps the list. Commit T001–T004 together as `test: models from gig's cache with a refresh action` <!-- R3 R4 -->

### Phase 2: Part 1 code (commit `feat: …` after the Part 1 test commit)

- [x] T005 `app/backend/internal/gigsettings/{exec.go,client.go}`: consts `flagCached`, `flagRefresh`; `Models` → `--cached` under `c.Timeout`; rename `ModelsTimeout` → `RefreshTimeout` (const + `Client` field, doc comment on refresh); add `RefreshModels` <!-- R1 R2 -->
- [x] T006 `app/backend/api/gig_presets.go` + `app/backend/api/router.go`: update `handleGetGigModels` doc comment; add `handleRefreshGigModels` at `POST /api/gig/models/refresh`; add the route row to `docs/specs/api.md` <!-- R1 R2 -->
- [x] T007 `app/frontend/src/api/client.ts`: `refreshGigModels()`; update `getGigModels` doc comment <!-- R4 -->
- [x] T008 `app/frontend/src/components/settings-agent-presets.tsx` (and the Agents panel): replace `useModelsByCli` with a hook exposing per-CLI entries, `refresh()`, busy flag, warnings and error; render the Models strip with per-CLI source/relative `fetched_at`, the refresh-due mark and the Refresh models button; model cells redraw from the refreshed list; keep the old list on failure <!-- R3 R4 -->
- [x] T009 Register `Settings: Refresh agent models` in the palette (`app/frontend/src/lib/palette/agent-presets-settings.ts` or the global palette hook, following the existing presets-intent pattern) so it opens the Agents tab and runs the refresh. Then run Go tests, `npx tsc --noEmit`, the frontend unit tests and the e2e spec green; commit as `feat: models from gig's cache with a refresh action` <!-- R4 -->

### Phase 3: Part 2 tests (commit `test: …` before any Part 2 code)

- [x] T010 Failing tests for the built-in preset: `app/backend/cmd/rk/gig_context_test.go` (tab/group/workspace `none` → `{"builtin":true,"source":…}` with no `preset` key; named presets unchanged with no `builtin` key); `app/backend/internal/riff/gig_test.go` (a `none` spawn runs `preset ls --json` then `who … --preset <builtin row>` with a non-`claude` built-in name, `gig start … --preset <that name>`; unreadable list / no marked row → `who` without `--preset` and a warning); `GigPresets` helper in `testutil/gig.go` gains a way to mark the built-in row; `_gig-stub.ts` preset rows carry `builtin`; frontend test for the machine-default label with and without a marked row. Commit as `test: the built-in preset from gig` <!-- R5 R6 R7 -->

### Phase 4: Part 2 code (commit `feat: …` after the Part 2 test commit)

- [x] T011 `app/backend/cmd/rk/gig_context.go`: `gigContextAnswer` → `Preset string json:"preset,omitempty"`, `Builtin bool json:"builtin,omitempty"`, `Source string json:"source"`; a stored `none` sets `Builtin: true` and no preset; drop the `riff` import if unused <!-- R5 -->
- [x] T012 `app/backend/internal/riff/gig.go`: `GigPreset.Builtin`; replace `whoPreset` with a context-taking lookup that, for `none`, reads `ListPresets(ctx, repoRoot)` and returns the `builtin` row's name (empty + `slog.Warn` when unreadable or unmarked); delete `GigBuiltinPreset`; `app/backend/internal/gigsettings/types.go`: `Preset.Builtin bool json:"builtin"` <!-- R6 -->
- [x] T013 `app/frontend/src/api/client.ts` (`GigPresetRow.builtin?: boolean`) and `app/frontend/src/components/settings-agents-panel.tsx`: build the unset label from the built-in row; remove the `(claude)` literal. Run Go tests, `just lint`, `npx tsc --noEmit`, frontend unit + e2e green; commit as `feat: the built-in preset from gig` <!-- R7 -->

### Phase 5: Polish

- [x] T014 Update the demo `app/frontend/tests/demo/agents-settings.demo.ts` (or add a scene) to show the Models strip, a refresh-due CLI and a Refresh models press, so `just demo` can record the PR evidence; verify `just build` <!-- R3 R4 -->

## Execution Order

- T001 → T002/T003/T004 → one `test:` commit → T005–T009 → one `feat:` commit (Part 1)
- T010 → one `test:` commit → T011–T013 → one `feat:` commit (Part 2); T014 last

## Acceptance

### Functional Completeness

- [x] A-001 R1: `Client.Models` runs `gig models --json --cached` under `gigsettings.Timeout`; no code path in the models read passes `--refresh` — `gigsettings/client.go:317` (`readModels(ctx, c.Timeout, flagCached)`); `TestModels_runsCachedWithTheOrdinaryTimeout`, `TestModels_cachedReadUsesTheSettingsTimeout`
- [x] A-002 R2: `Client.RefreshModels` and `POST /api/gig/models/refresh` exist, run `gig models --json --refresh` under `RefreshTimeout` (15 s) and return the models document with gig's warnings — `client.go:322`, `exec.go:24`, `api/gig_presets.go:115`, `router.go:1247`; `TestRefreshModels_*`, `TestGigPresets_refreshModels*`
- [x] A-003 R3: The Agents tab shows the Models strip with per-CLI source, relative fetched time and a refresh-due mark on `stale-cache` CLIs only — `settings-agent-models.tsx:56-97`; panel unit test "reads cached models on open…" and e2e `reads cached models and refreshes only on request`
- [x] A-004 R4: Refresh models redraws the strip and the preset editor's model cells from the reply and lists gig's warnings; the palette has `Settings: Refresh agent models` — `useAgentModels` feeds both the strip and `PresetEditor.modelsByCli`; `agent-presets-settings.ts:79`; tests "redraws the editor's model choices from an explicit refresh", "redraws from refresh, shows warnings…"
- [x] A-005 R5: The context hook answers a stored `none` with `{"builtin":true,"source":…}` and no `preset` key — `cmd/rk/gig_context.go:93`; `TestGigContextNoneMarksTheBuiltinAtEveryScope` (tab, group, workspace)
- [x] A-006 R6: A `none` spawn passes the `builtin` row's name as `--preset` to `gig who` and to `gig start` / `gig run` — `riff/gig.go:118` feeds `resolveGig`'s `usedPreset`; `TestResolveAgent_NoneUsesGigsBuiltin`, `TestResolveHeadlessAgent_CarriesTheAcceptedPreset`, `TestSpawn_AgentPresetHandoff`
- [x] A-007 R7: The machine-default unset option names the built-in from gig's `builtin` row — `settings-agents-panel.tsx:374`; panel test "names only the preset marked built-in"

### Behavioral Correctness

- [x] A-008 R1: Opening the Agents tab no longer waits on discovery — the read is the 5 s cached call — same as A-001; the strip renders from the cached read only
- [x] A-009 R5: Hook answers for named presets are byte-identical to before (`{"preset":"<name>","source":"…"}`) — `omitempty` on `Builtin`, field order preserved; `TestGigContextNamedPresetKeepsItsWireShape`

### Removal Verification

- [x] A-010 R6: `GigBuiltinPreset` and the `ModelsTimeout` name are gone; no `"claude"` literal stands in for gig's built-in in the daemon, the hook or the Settings label — grep finds neither name in `app/`; the remaining `Provider: "claude"` in `riff/gig.go:192` is the never-errors launcher floor, not the built-in preset

### Scenario Coverage

- [x] A-011 R1: A test asserts the fake gig's recorded argv for opening the tab is `models --json --cached` and contains no `--refresh` — `TestGigPresets_modelsAreASeparateCachedRead` (exact call list) and the e2e `modelsRequests` assertion
- [x] A-012 R4: A test asserts Refresh passes `--refresh` and that a failed refresh shows gig's message and keeps the old list — Go: `TestGigPresets_refreshModelsReturnsDiscoveryWarnings` / `…MapsGigFailure`; UI: panel unit test and e2e step 3
- [x] A-013 R6: A test uses a built-in row not named `claude` and asserts it is followed — `house` in `TestResolveAgent_NoneUsesGigsBuiltin` and the headless/spawn tests
- [x] A-014 R3: A Playwright spec covers open-without-refresh and the refresh action, with intent comments — `tests/e2e/settings-agents.spec.ts:101`; `just test-e2e settings-agents` 36 passed (a first run under heavy host load timed out on two tests stuck at `Loading…`, including an unchanged one; the rerun was clean)

### Edge Cases & Error Handling

- [x] A-015 R6: With `preset ls` failing or no marked row, a `none` spawn resolves without `--preset` and logs a warning; it never errors — `TestResolveAgent_NoneFallsBackWhenTheBuiltinIsUnavailable`
- [x] A-016 R4: A refresh whose request fails leaves the previously shown models intact — `useAgentModels.refresh` only sets the doc on success; unit + e2e
- [x] A-017 R7: With no marked row the label reads `None — gig's built-in default` — panel test second case

### Code Quality

- [x] A-018 Pattern consistency: New code follows the naming and structure of `gigsettings`, `api/gig_presets.go` and the Agents components
- [x] A-019 No unnecessary duplication: the refresh reuses `decodeResult`, `writeGigError`, `gigGet`-style helpers and `ListPresets`; no second preset-list reader — `readModels`/`respondGigModels` shared by both routes; `gigGet`/`gigPost` folded into `gigRequest`; `whoPreset` reuses `ListPresets`
- [x] A-020 Subprocess calls go through `gigsettings.Exec` / `runGig` with timeouts and argv slices
- [x] A-021 No magic strings: `--cached`/`--refresh` are named consts; the refresh bound is a named constant — `flagCached`, `flagRefresh`, `RefreshTimeout`
- [x] A-022 No client polling: models are read on open and on the explicit action only
- [x] A-023 Tests-first: the branch history has a `test:` commit ahead of each part's code commit — `63e2cfdf` → `3e9f55f0` (Part 1), `2eb00552` → `c08911c9` (Part 2); test commits touch only tests and fakes
- [x] A-024 Comments state constraints, not narration or change IDs
- [x] A-025 Every new mutating route is `POST` and is documented in `docs/specs/api.md` — `docs/specs/api.md:611`

## Notes

- Check items as you review: `- [x]`
- All acceptance items must pass before `/fab-continue` (hydrate)
- If an item is not applicable, mark checked and prefix with **N/A**: `- [x] A-NNN **N/A**: {reason}`

## Deletion Candidates

- None — this change adds new functionality without making existing code redundant (`useModelsByCli`, `gigGet`, `GigBuiltinPreset` and the `riff` import in `gig_context.go` were already removed by the change itself)

## Deferred Findings

- should-fix — `app/frontend/tests/e2e/_gig-stub.ts:298-311` — the stub's refresh reply is not gig's real shape (plan Rule 6). It keeps `claude` at `from: "cache"` while warning that claude's discovery failed, and the warning text is `…; using cached models`. Real gig serves a CLI whose refresh discovery failed as `stale-cache` with `<cli>: model discovery failed: <err>; using models cached at <time>` (gig `src/internal/models/lookup.go:150-151`, recorded in intake § Rule 6). The e2e spec and the `agents-settings` PR-evidence demo therefore show a state gig never produces: a fresh `claude` with no refresh-due mark beside a discovery-failed warning. Serve the warned CLI as `stale-cache` with the real message format, then re-check the e2e and demo assertions.
- should-fix — `app/frontend/src/lib/agent-presets-intent.ts:28-38` — the new `refresh-models` intent branches (`takeModelsRefreshIntent`, `takePresetsIntent` refusing a refresh intent, `discardPresetsIntentOutside` keeping it only on the Agents tab) have no unit tests in `agent-presets-intent.test.ts`. No test covers the palette path where the dialog is closed (`Settings: Refresh agent models` → navigation → `useAgentModels` takes the intent on mount). Existing tests cover only the builder's `open` call and a request to an already-mounted panel. Add intent-store cases, and an e2e or panel test for the closed-dialog path.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Confident | The palette action is `Settings: Refresh agent models`, opening the Agents tab and running the refresh | Constitution V requires every UI action in the palette; naming follows the `Settings: … agent preset…` family | S:60 R:85 A:70 D:60 |
| 2 | Confident | The Models strip lives in the Agents tab beside the Presets section, where the model cells are | Brief says "a refresh action in the Agents tab"; the models hook lives in `settings-agent-presets.tsx` | S:55 R:85 A:65 D:55 |
| 3 | Confident | The built-in lookup runs `ListPresets` from the spawn's repo root on each `none` resolution, uncached | One extra gig call only on a `none` spawn; caching would add daemon state for little gain (Constitution II) | S:60 R:85 A:70 D:60 |
| 4 | Confident | Two parts → two `test:` commits and two `feat:` commits made by the apply worker | Plan Rule 4 (gig Constitution IX analogue), as K1 did | S:80 R:80 A:80 D:75 |

4 assumptions (0 certain, 4 confident, 0 tentative).
