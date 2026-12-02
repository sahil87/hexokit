# Plan: Settings and preset choosers through gig

**Change**: 261202-ey33-settings-choosers-through-gig
**Intake**: `intake.md`

> Binding context: the whole plan `/home/sahil/code/sahil87/gig/fab/plans/sahil/26-12-01-gig-first-cut.md` (Decisions, Rules for the operator, Reference contracts) and this change's `intake.md`. Only the **H2 Brief** is in scope. Base branch: `main` (H1 is merged as #1219).

## Requirements

### Backend: gig settings client

#### R1: Settings talks to gig only through its CLI
The daemon SHALL read and write agent presets, the machine default, roles, CLIs and models exclusively by executing `gig` (`preset ls|show|put|cp|mv|rm|use`, `role ls`, `clis`, `models`, `who`) with `--json`, via `exec.CommandContext` with an argv slice and a timeout (~5 s; ~15 s for `gig models`), `Dir=$HOME`, and `TMUX`/`TMUX_PANE` stripped from the environment. It SHALL decode only stdout, require `schema == 1`, hold no cache, and share one exec runner with `internal/riff/gig.go` rather than duplicating it.

- **GIVEN** gig is on `PATH`
- **WHEN** the Settings list is read
- **THEN** the daemon runs `gig preset ls --json` (plus `role ls`, `clis`) in `$HOME` with no `TMUX`/`TMUX_PANE` in the child env and returns gig's rows and the `default: true` name as the machine default

#### R2: Writes validate first, report gig's refusal verbatim, and re-read
Every write SHALL validate names (`validate.ValidateAgentPresetName`, not `none`), role keys and CLI names (identifier rule), and model/effort/description (single-line, ≤128, no control chars) before any exec. A gig exit 1 with an error envelope SHALL map to HTTP 400 carrying `error.message` verbatim and SHALL cause no follow-on writes (no tmux repoint). Exit 2 → 500; timeout, non-JSON or `schema != 1` → 502. A successful write SHALL respond with a fresh list read plus gig's `warnings` (envelope `warnings` and stderr `warning:` lines).

- **GIVEN** a user preset `mine`
- **WHEN** the UI puts `roles.review.effort = "bogus"` for CLI `codex`
- **THEN** the response is 400 with `roles.review.effort: CLI "codex" does not offer effort "bogus" (offers: low, medium, high, xhigh)` and the preset is unchanged

#### R3: gig missing degrades to an explicit "not installed" document
When `gig` is not on `PATH`, `GET /api/gig/presets` SHALL return `{"installed": false}` (HTTP 200) and every gig write route SHALL fail with a clear 4xx/5xx message without exec.

- **GIVEN** no `gig` on `PATH`
- **WHEN** the Agents tab loads
- **THEN** the list endpoint returns `{"installed": false}`

### Backend: API routes

#### R4: gig preset routes
The API SHALL expose (GET for reads, POST for writes — Constitution IX): `GET /api/gig/presets` (list document: `installed`, `presets`, `machine_default`, `roles`, `clis`, `warnings`), `GET /api/gig/presets/show?name=` (definition + `applies: {<role>: {cli, model, effort}}` from `gig who <role> --preset <name> --json` per listed role), `GET /api/gig/models` (gig's models result), `POST /api/gig/presets/put` (`{name, preset}` → `gig preset put <name>` with the JSON preset on stdin), `POST /api/gig/presets/duplicate` (`{from, to, description}` → `cp`, then `put` with the new description when it differs), `POST /api/gig/presets/rename` (`{from, to}`), `POST /api/gig/presets/delete` (`{name}`), `POST /api/gig/presets/use` (`{name}` → `use <name>`; `null` → `use --clear`).

- **GIVEN** a fake gig recording argv and stdin
- **WHEN** `POST /api/gig/presets/put {"name":"mine","preset":{"description":"d","roles":{"review":{"cli":"codex"}}}}`
- **THEN** gig is invoked as `gig preset put mine --json` with exactly that preset object on stdin, then `gig preset ls --json` is run and its result returned

#### R5: Tab preset route
`POST /api/windows/{windowId}/agent-preset?server=<s>` with `{"agent_preset": "<name>" | "none" | null | ""}` SHALL set or clear `@rk_win_agent_preset` on that window: window ID and server validated, preset charset-checked, then membership-checked via `riff.CheckPickedPreset` against the window's group repo-scoped list (skipped when gig cannot list), `none` accepted, `null`/`""` clears without calling gig; then wake SSE and return `{"ok": true}`. All tmux interaction goes through `internal/tmux` (add `UnsetWindowAgentPreset` if missing).

- **GIVEN** a tab `@3` on server `rk`
- **WHEN** `POST /api/windows/@3/agent-preset?server=rk {"agent_preset": "claude-codex"}`
- **THEN** `@rk_win_agent_preset` on `@3` is `claude-codex`; a following `{"agent_preset": null}` unsets it

#### R6: fab preset and leftover routes removed; `/api/fab-config` is dispatch-only
`GET /api/fab-config/presets/resolve`, `POST /api/fab-config/presets/{duplicate,rename,delete}` and `POST /api/fab-config/leftovers/{move,clear}` SHALL be removed. `GET`/`POST /api/fab-config` SHALL carry only `installed`, `system_path`, the five `dispatch.*` fields and `warnings`, and SHALL reject any non-`dispatch.*` key.

- **GIVEN** the daemon
- **WHEN** a client POSTs `{"agent.preset": "x"}` to `/api/fab-config`
- **THEN** the request is a 400 (unknown key) and no fab exec runs

### Backend: rename/delete bindings

#### R7: Rename and delete repoint or clear tab, group and workspace options
Rename and delete SHALL first list every binding of the preset across all servers `tmux.ListServers` returns — workspace `@rk_srv_agent_preset`, group `@rk_ses_agent_preset`, tab `@rk_win_agent_preset` — aborting with nothing changed on a listing failure (a gone server is skipped). Then run `gig preset mv|rm` (a refusal stops here, nothing changed), then set every binding to the new name (rename) or unset it (delete). A tmux failure mid-repoint SHALL return a partial-write error naming landed and failed steps (HTTP 502). gig's own machine-default repoint/clear warning is passed through in `warnings`.

- **GIVEN** preset `p` bound by workspace `rk`, group `rk:dev`, and tab `rk:@4`
- **WHEN** the UI renames `p` to `q`
- **THEN** gig runs `preset mv p q --json` and all three options read `q`
- **AND** a delete of `q` instead unsets all three after `gig preset rm q --json`

### Backend: fabsysconfig reduced

#### R8: `internal/fabsysconfig` serves `dispatch.*` only
`fabsysconfig` SHALL read/write only `dispatch.mode`, `dispatch.column_width`, `dispatch.min_cols`, `dispatch.min_rows`, `dispatch.reap_done` via `fab config show --origin --json` / `explain --json` / `set|unset --system`. All `agent.*`, `agent_presets.*`, `clis`/`providers`, `fab agent models|presets`, `fab agent <role> --preset` resolution, leftovers, preset multi-write operations (`presets.go`) and `FAB_AGENT_PRESET` handling SHALL be deleted, with their tests.

- **GIVEN** the reduced package
- **WHEN** searched for `agent_presets`, `agent.preset`, `agent.session`, `agent.workers`, `agent.profiles`, `agent models`, `agent presets`, `Leftover`
- **THEN** no match remains in `internal/fabsysconfig`, `api/fab_config.go` or the Settings frontend

### Frontend: Settings > Agents

#### R9: Agents tab is gig-backed
The Agents tab SHALL render, when gig is installed: the heading (hint `~/.config/gig/ · machine-wide`), **Use a preset** (one `Machine default` select keeping `id`/`data-testid="agent-preset-select"` and `aria-label="Agent preset"`; options `None — gig's built-in default (claude)` → `use` with `null`, then `name — description` per preset; an unlisted current default as `<name> (unknown)`), **Presets** (listbox with tags `default` and `shipped`/`yours`, plus the editor), then **Dispatch** (fab-backed, unchanged UI). When gig is missing it SHALL show `gig isn't installed on this host. Install it with \`shll install gig\` to manage agent presets here.` instead of the two gig sections, and Dispatch still renders when fab is installed (fab missing → Dispatch shows fab's not-installed line). It SHALL fetch on every mount and hold no cache.

- **GIVEN** gig lists `claude` (default) and a user preset `mine`
- **WHEN** the user picks `mine` in Machine default
- **THEN** `POST /api/gig/presets/use {"name":"mine"}` is sent and the panel re-renders from the response with `mine` tagged `default`

#### R10: Preset editor edits whole presets through `put`
The editor (keyed by preset name) SHALL show Description, **Extends** (select: `(none)` + the other listed presets) and a role table whose rows are `gig role ls` names in gig's order (columns role · CLI · model · effort · reset). CLI options come from `gig clis`; model options from `gig models` for the row's effective CLI (`↳ inherit (<applies>)`, each model `label · id`, a saved off-list value as `<value> (not offered)`, `Custom…`; the existing searchable list above the threshold); effort options are the selected model's `efforts`, else the CLI's `can.effort`, the select disabled with `this CLI takes no effort setting` when the CLI lists none. An unset cell SHALL show what applies dimmed with `↳`, from the show endpoint's `applies`. Every field change SHALL post the whole preset (current definition from `show` with the one change applied) to `put`; a refusal shows gig's message inline on that row and the panel re-reads. Shipped presets render read-only with `Shipped presets are read-only. Duplicate this one to change it.`. The usage note SHALL include tab bindings (`tab <window name>`). The last-field guard and fab's `tool-default` model option SHALL be removed. New and Duplicate SHALL require a non-empty description; New `put`s `{"description": …}` only.

- **GIVEN** user preset `mine` with `roles.review.cli = codex`
- **WHEN** the user picks effort `xhigh` on the review row
- **THEN** `put` receives `{"description": …, "extends"?: …, "roles": {"review": {"cli": "codex", "effort": "xhigh"}}}`
- **AND** the unset model cell shows `↳ gpt-5.6-sol` from `applies.review.model`

#### R11: Leftovers and fab agent config gone from the UI
The Leftover settings box, the plain Session/Worker CLI knobs, the fab role-table fallback, the editor's Session/Worker CLI depth knobs, `toolChangePatch`'s fab key shapes, the fab model suggestions/tool defaults/effort-capable plumbing and the footer about fab's CLI table SHALL be removed (files deleted where they only served these, e.g. `settings-agent-leftovers.tsx`). The `FabConfigDocument` type SHALL shrink to the dispatch document.

- **GIVEN** the built SPA
- **WHEN** the Agents tab renders with any document
- **THEN** no `leftover-settings` element and no `agent.*`-keyed control exists

#### R12: Settings preset palette actions follow gig
`Settings: Agent preset…`, `Settings: Agent presets` and its New/Duplicate/Rename/Delete entries SHALL keep working against the new section with sub-steps listing gig's presets (Rename/Delete: user presets only), and SHALL be hidden when gig is not installed.

- **GIVEN** gig installed with user preset `mine`
- **WHEN** the user runs `Settings: Rename Agent Preset…` and picks `mine`
- **THEN** the Agents tab opens with the rename form pre-opened for `mine`

### Frontend: tab-level preset UI

#### R13: Tab flyout card, chooser, and marker
The tab row's flyout card SHALL carry the always-present `AgentPresetLine` (`agent preset: <name> · <source>`), the `Agent preset…` `CardActionRow` after `Change color…`, and `Clear agent preset` when the tab has its own, reusing `sidebar/agent-preset-card.tsx`. The row opens the shared `AnchoredAgentPresetChooser` anchored at the tab row (close-then-open). The tab row SHALL show `AgentPresetMarker` with the tab's own preset only when `window.agentPreset` is non-empty.

- **GIVEN** a tab with no own preset in a group whose preset is `codex`
- **WHEN** the user opens the tab's card
- **THEN** the line reads `agent preset: codex · group` and `Agent preset…` is present with no clear row

#### R14: Tab inherit ladder
The tab ladder SHALL be `tab > group > workspace > machine default (gig's default) > gig's built-in`; the pure helpers (`resolveAgentPreset`, `buildAgentPresetChoices` in `lib/agent-presets.ts`) SHALL gain a `group` rung and a `tab` source label, so the tab chooser's `inherit` reads `uses <name> (group|workspace|machine default)`. The machine default SHALL come from gig's list (`default: true`) via the machine preset hooks, not fab's `agent.preset`. Chooser entries stay `inherit`, presets, `none`; the tab's list source is the group's repo-scoped list.

- **GIVEN** a tab whose group and workspace have no preset and gig's default is `claude-codex`
- **WHEN** the tab chooser opens
- **THEN** `inherit` is described `uses claude-codex (machine default)`

#### R15: Tab set/clear through the route and the palette
Picking in the tab chooser SHALL POST the window route (`null` for inherit, `"none"`, or the name) and toast on error. The palette SHALL offer `Tab: Set Agent Preset…` (sub-step presets + `none`) and `Tab: Clear Agent Preset` (only when the current tab has its own), built by extending `buildAgentPresetActions` with a tab scope and composed beside the group/workspace actions in `app.tsx`.

- **GIVEN** the current tab has preset `codex`
- **WHEN** the user runs `Tab: Clear Agent Preset`
- **THEN** `POST /api/windows/<id>/agent-preset {"agent_preset": null}` is sent and the marker disappears after the SSE update

#### R16: Choosers hide without gig
When gig is not installed (machine list undefined / `installed: false`), the tab, group and workspace card preset lines, `Agent preset…` rows, clear rows and all `Tab:`/`Group:`/`Workspace:` agent-preset palette actions SHALL be hidden. The source of "undefined" SHALL be gig's list.

- **GIVEN** `GET /api/gig/presets` returns `{"installed": false}`
- **WHEN** any card or the palette is opened
- **THEN** no agent-preset line, row or action appears

### Process

#### R17: Tests first, docs with the code, PR evidence
Failing tests covering R1–R16 SHALL be committed first in a commit whose message starts with `test:`; implementation follows in later commits. Go tests use a fake `gig` on `PATH` and a temp `$HOME`; e2e tests stub `/api/gig/*` at the browser (`page.route`, a stateful `_gig-stub` helper like `_fab-config-stub`) so no run touches the real `~/.config/gig/`. Every new/modified Playwright `test()` carries the **Proves:/Steps:** intent comment. `docs/site/` / `cmd/rk/skill/` / `README.md` are updated where they describe Settings > Agents or preset choosers (skill sync recipe run if present). A `just demo` spec exists for the Agents tab and the tab chooser (desktop + mobile, before/after recorded at ship).

- **GIVEN** the branch history
- **WHEN** reviewed
- **THEN** the first implementation-era commit is a `test:` commit containing the failing tests

### Non-Goals

- The spawn dialog (asked at intake: unchanged; no tab-preset default).
- The spawn path, `xk gig-context`, `rk agent setup`/`rk doctor` (H1).
- fab-kit or gig changes; F2's key removal; installing or restarting anything; editing real user config.
- A models "refresh" control (`gig models --refresh` is never invoked from the UI).

### Design Decisions

#### Settings writes whole presets through `gig preset put`
**Decision**: every editor field change posts the full preset (from `show`, one field changed) to `gig preset put`; duplicate is `cp` (+ `put` for a new description); rename/delete are `mv`/`rm`; the machine default is `use`/`use --clear`.
**Why**: the plan's Decisions table assigns whole-preset writes to tools; gig validates the whole result atomically, so a refused write changes nothing.
**Rejected**: `gig preset set|unset` per field (the plan reserves field edits for people; multiple execs per change).
*Introduced by*: 261202-ey33-settings-choosers-through-gig

#### hexokit repoints only its tmux bindings on rename/delete
**Decision**: list workspace, group and tab bindings first, then `gig preset mv|rm`, then repoint/clear the tmux options; gig repoints/clears its own `config.yaml` default.
**Why**: gig owns its machine default and already maintains it; listing first keeps "a refused or unlistable operation changes nothing".
**Rejected**: hexokit rewriting gig's default (duplicates gig, Constitution III).
*Introduced by*: 261202-ey33-settings-choosers-through-gig

#### Dispatch stays on `fab config`
**Decision**: `internal/fabsysconfig` and `/api/fab-config` shrink to `dispatch.*`.
**Why**: `dispatch.*` is fab's and untouched by the plan; agent config is gig's.
**Rejected**: moving dispatch into gig (not gig's concern per the plan's non-goals).
*Introduced by*: 261202-ey33-settings-choosers-through-gig

## Tasks

### Phase 1: Tests first (one `test:` commit)

- [x] T001 Write failing Go tests for the gig settings client in a new package `app/backend/internal/gigsettings/gigsettings_test.go` (fake `gig` via `testutil.WriteStub` recording argv/stdin/cwd/env, `$HOME` temp): list/show/put(stdin)/cp(+put)/mv/rm/use/use --clear/role ls/clis/models/who-per-role; `Dir=$HOME`; no `TMUX`/`TMUX_PANE`; exit 1 → refusal error with message; exit 2, timeout, bad JSON, schema≠1 classified; gig missing → not-installed; pre-exec validation refusals <!-- R1 R2 R3 -->
- [x] T002 Write failing Go API tests `app/backend/api/gig_presets_test.go` for every `/api/gig/*` route (status codes per R2, fresh-list response, warnings passthrough, `{"installed": false}`), the rename/delete binding flows with workspace + group + tab bindings over the fake tmux ops (listing failure aborts before gig; gig refusal touches no option; mid-repoint failure → 502 landed/failed), and `POST /api/windows/{windowId}/agent-preset` (set, `none`, null/"" clear without gig, bad name 400, unknown preset 400) <!-- R4 R5 R7 -->
- [x] T003 Update `app/backend/internal/fabsysconfig/*_test.go` and `app/backend/api/fab_config_test.go` to the dispatch-only contract (agent keys rejected, no `fab agent` exec, removed routes 404/405) <!-- R6 R8 -->
- [x] T004 Write failing frontend unit tests: `settings-agents-panel.test.tsx` / `settings-agent-presets.test.tsx` (gig document rendering, Machine default use/clear, gig-missing line + Dispatch still shown, editor whole-preset put payloads, Extends, gig role rows, effort options/disable, `applies` dimmed values, refused-write inline message + re-read, shipped read-only, tab bindings in usage note, no leftovers), `lib/agent-presets.test.ts` (tab ladder, group rung), `lib/palette/agent-preset.test.ts` (tab scope actions), `lib/palette/agent-presets-settings.test.ts` (hidden without gig), `sidebar/window-row.test.tsx` + `agent-preset-chooser.test.tsx` (tab card line/row/clear/marker, hidden without gig), `api/client.test.ts` (new client functions) <!-- R9 R10 R11 R12 R13 R14 R15 R16 -->
- [x] T005 Write failing Playwright specs: rewrite `app/frontend/tests/e2e/settings-agents.spec.ts` over a new stateful browser stub `app/frontend/tests/e2e/_gig-stub.ts` (plus the reduced `_fab-config-stub.ts` for Dispatch), and extend `agent-preset-card.spec.ts` / `agent-preset-palette.spec.ts` with tab set/inherit/clear and rename/delete bindings; each `test()` with Proves:/Steps:. Commit T001–T005 together as `test: …` <!-- R9 R10 R13 R15 R16 R17 -->

### Phase 2: Backend

- [x] T006 Create `app/backend/internal/gigsettings/gigsettings.go`: shared exec runner (export/move `runGig`+`gigEnv` from `internal/riff/gig.go` so riff and gigsettings use one runner), typed results, error classification (refusal/usage/operational/missing), pre-exec validation, timeouts constants <!-- R1 R2 R3 -->
- [x] T007 Add `app/backend/api/gig_presets.go` with the `/api/gig/*` handlers and register them in `app/backend/api/router.go`; inject the client seam on `Server` for tests (as `fabSys` is) <!-- R4 R2 R3 -->
- [x] T008 Move the bindings seam out of `api/fab_config.go` into the gig rename/delete flow with tab bindings (`ListWindows` per session per server, `WindowInfo.AgentPreset`), add `tmux.UnsetWindowAgentPreset` if missing and a `PartialWriteError`-equivalent in `gigsettings` <!-- R7 -->
- [x] T009 Add `POST /api/windows/{windowId}/agent-preset` in `app/backend/api/agent_preset.go` (+ router), reusing the session route's validation/membership pattern and the SSE wake <!-- R5 -->
- [x] T010 Reduce `app/backend/internal/fabsysconfig/fabsysconfig.go` to `dispatch.*`, delete `presets.go`, prune `api/fab_config.go` (remove the preset/leftover handlers and routes) <!-- R6 R8 -->

### Phase 3: Frontend

- [x] T011 Add API client functions and types in `app/frontend/src/api/client.ts` (`getGigPresets`, `showGigPreset`, `getGigModels`, `putGigPreset`, `duplicateGigPreset`, `renameGigPreset`, `deleteGigPreset`, `useGigPreset`, `setWindowAgentPreset`); shrink `FabConfigDocument`; remove fab preset/leftover client functions <!-- R4 R5 R6 -->
- [x] T012 Rebuild Settings > Agents on gig: `settings-agents-panel.tsx`, `settings-agent-presets.tsx`, `settings-agent-preset-editor.tsx`, `settings-agent-preset-forms.tsx`, `settings-agent-roles.tsx`, `settings-agents-shared.tsx`, `lib/agent-presets-editor.ts`; delete `settings-agent-leftovers.tsx` and dead fab-only code <!-- R9 R10 R11 -->
- [x] T013 Switch the machine preset hooks (`hooks/use-machine-agent-presets.ts`, `use-machine-agent-preset-info.ts`, `use-agent-preset-list.ts`) to gig's list/default; extend `lib/agent-presets.ts` with the tab/group rung; update `lib/palette/agent-presets-settings.ts` + `lib/agent-presets-intent.ts` <!-- R12 R14 R16 -->
- [x] T014 Tab-level UI: `components/sidebar/window-row.tsx` (+ `row-flyout-card.tsx` as needed) card line/row/clear/marker and the anchored chooser; `lib/palette/agent-preset.ts` tab scope; compose in `app.tsx`; hide everything without gig <!-- R13 R14 R15 R16 -->

### Phase 4: Polish

- [x] T015 Add demo specs `app/frontend/tests/demo/settings-agents-gig.demo.ts` and `tab-agent-preset.demo.ts` (browser-stubbed gig); update `docs/site/` / `app/backend/cmd/rk/skill/` / `README.md` mentions of Settings > Agents and preset choosers, run the skill-sync recipe if present; verify help-dump unchanged <!-- R17 -->
- [x] T016 Run the verification gates via `just`: `just test-backend`, `just test-frontend`, `cd app/frontend && npx tsc --noEmit`, `just test-e2e` for the touched specs, `just build`; fix failures <!-- R17 -->

## Execution Order

- T001–T005 land first as one `test:` commit before any implementation file changes.
- T006 blocks T007–T009; T010 is independent of T006.
- T011 blocks T012–T014.
- T015–T016 last.

## Acceptance

### Functional Completeness

- [x] A-001 R1: gig settings calls go through one shared runner with argv slices, timeouts, `Dir=$HOME`, no `TMUX`/`TMUX_PANE`, stdout-only `schema: 1` decode, no cache
- [x] A-002 R2: refused gig writes return 400 with gig's message verbatim and trigger no further writes; successes return a fresh list plus warnings
- [x] A-003 R3: gig missing yields `{"installed": false}` and no exec
- [x] A-004 R4: every `/api/gig/*` route exists with the specified method, body, gig argv and stdin
- [x] A-005 R5: the window route sets/clears `@rk_win_agent_preset` with validation, membership, `none`, and SSE wake
- [x] A-006 R7: rename and delete repoint/clear workspace, group and tab bindings in the specified order
- [x] A-007 R9: the Agents tab renders the gig sections, the gig-missing line, and Dispatch independently
- [x] A-008 R10: the editor writes whole presets via `put`, shows Extends, gig role rows, gig model/effort options and `applies` values
- [x] A-009 R12: Settings preset palette actions work on gig and hide without gig
- [x] A-010 R13: the tab card has the line, `Agent preset…` row, clear row and the row marker
- [x] A-011 R15: tab set/clear works from the chooser and the palette

### Behavioral Correctness

- [x] A-012 R14: the tab inherit ladder reads tab > group > workspace > gig machine default > built-in, and the machine default comes from gig
- [x] A-013 R6: `/api/fab-config` accepts and returns only `dispatch.*`

### Removal Verification

- [x] A-014 R8: no `agent_presets`, `agent.preset`, `agent.session`, `agent.workers`, `agent.profiles`, `fab agent models|presets`, leftover code remains in `fabsysconfig`, `api/fab_config.go` or the Settings frontend; `presets.go` and `settings-agent-leftovers.tsx` are deleted
- [x] A-015 R11: the leftover box, depth knobs, tool-default option and fab footer are gone; the removed fab routes are unregistered

### Scenario Coverage

- [x] A-016 R17: tests for each Brief behavior exist — each Settings action's gig command + re-read; refused write message + no change; tab chooser set/inherit/clear; rename/delete with tab, group and workspace bindings; gig-missing states
- [x] A-017 R17: e2e specs stub gig at the browser and carry Proves:/Steps: comments; demo specs exist for the Agents tab and tab chooser

### Edge Cases & Error Handling

- [x] A-018 R7: a binding-listing failure aborts before gig runs; a mid-repoint tmux failure reports landed/failed (502)
- [x] A-019 R2: gig exit 2 → 500, timeout/bad JSON/schema≠1 → 502; a slow `gig models` does not block the list
- [x] A-020 R16: with gig missing no agent-preset line, row or palette action renders anywhere

### Code Quality

- [x] A-021 Pattern consistency: new code follows the naming and structure of the surrounding packages and components (SettingsSection, CardActionRow, palette builders, handler shape)
- [x] A-022 No unnecessary duplication: one gig exec runner shared with `internal/riff`; chooser/card components reused for tabs
- [x] A-023: all subprocesses use `exec.CommandContext` with argv slices and timeouts; tmux access only via `internal/tmux`
- [x] A-024: frontend uses type narrowing, not `as` casts, for the gig document; no client polling (SSE for tab option updates)
- [x] A-025: no god functions; no magic strings for gig subcommands/timeouts (named constants); comments state constraints only, no change IDs
- [x] A-026: tests-first commit history: a `test:` commit precedes the implementation commits

### Security

- [x] A-027 R2: every name, role, CLI, model, effort and description is validated before it reaches gig's argv or stdin; preset JSON is marshalled, never string-built

## Notes

- Check items as you review: `- [x]`
- All acceptance items must pass before `/fab-continue` (hydrate)
- If an item is not applicable, mark checked and prefix with **N/A**: `- [x] A-NNN **N/A**: {reason}`

## Deletion Candidates

- `app/backend/internal/riff/gig.go:23` (`gigBinary`) — duplicates `gigsettings.binary`; its only remaining use is `GigInstalled`'s `exec.LookPath`, which could go through the shared package so "gig" is spelled once
- `app/backend/internal/gigsettings/client.go:172` (`decodeResult`'s inline `strings.Join(args[:min(len(args), 2)], " ")`) — re-implements `subcommand()` from `exec.go:66`
- `app/backend/internal/riff/gig.go:82` (`fmt.Errorf("%w", exitErr)`) — a wrap that adds nothing; return `exitErr` (or `err`) directly
- `app/frontend/src/api/client.ts:1891` (`FabAgentPreset`) — the name now describes a gig preset row; superseded in meaning by `GigPresetRow` (rename, or alias to a `Pick<GigPresetRow, …>`), so the fab prefix no longer misleads callers

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Confident | New package `internal/gigsettings` holds the Settings client; the exec runner is shared with `internal/riff` | Intake #18; avoids a second gig exec copy | S:55 R:85 A:75 D:60 |
| 2 | Confident | Route names: `/api/gig/presets`, `/presets/show?name=`, `/models`, `/presets/{put,duplicate,rename,delete,use}` | Intake § 2 suggestion; Constitution IX; mirrors the old `/api/fab-config/presets/*` shape | S:60 R:85 A:75 D:60 |
| 3 | Confident | e2e stubs `/api/gig/*` at the browser with a stateful `_gig-stub.ts`, mirroring `_fab-config-stub.ts` | Resolves the intake's open question: the existing Agents e2e stubs at the browser, so no fake gig binary on the rig is needed | S:65 R:85 A:80 D:70 |
| 4 | Confident | If `gig preset put` refuses registered (non-shipped) role keys, the editor still lists them and surfaces gig's refusal inline | Intake open question; gig is the validator | S:50 R:85 A:70 D:65 |
| 5 | Confident | `applies` comes from one `gig who <role> --preset <name> --json` per listed role, run concurrently in the show handler | Brief names `gig who <role> --preset <name> --json`; concurrency keeps latency to one call's worth | S:65 R:85 A:80 D:70 |
| 6 | Confident | The group rung's source label reads `from group` (beside `from workspace`), so a tab inheriting its group's preset shows `agent preset: <name> · from group`, not the plan's bare `· group` | One label grammar for every rung; the plan's wording in R13 is illustrative | S:60 R:90 A:75 D:60 |
| 7 | Certain | `gig preset put` accepts registered (non-shipped) role keys; the editor lists registered roles and gig's refusal, if any, still shows inline | Verified against installed gig v0.2.0 with a scratch `$HOME`: `put` with `roles.triage` after `gig role add triage --by …` succeeded | S:90 R:85 A:90 D:90 |
| 8 | Confident | The tab clear row shows whenever the tab has its own preset (a group's clear row shows only for an unknown name) | A tab's own preset is its only way back to inherit besides the chooser; the chooser's `inherit` entry still works too | S:55 R:90 A:70 D:60 |
| 9 | Confident | `gig` models, `who` and `show` failures degrade the editor (no model list / no dimmed values), never the panel; editor controls stay disabled while a write is in flight or the definition is being re-read | A second edit built from a stale definition would silently undo the first whole-preset put | S:60 R:90 A:75 D:65 |
| 10 | Confident | A tab seen through several grouped sessions is bound once when rename/delete list bindings; binding listing order is workspace, then each group followed by its tabs | `ListWindows` repeats a window across grouped sessions; one write per tab keeps the partial-write report exact | S:55 R:90 A:80 D:65 |
| 11 | Confident | Duplicate runs `cp`, reads the copy with `show`, and `put`s only when the new description differs | Matches "put with the new description when it differs"; avoids a redundant write | S:60 R:90 A:80 D:70 |
| 12 | Confident | Model and effort values must not start with `-` (a flag once gig substitutes them), in addition to the single-line, ≤128-character rule | Mirrors fab-era hardening of subprocess-bound free text; `#` is allowed because gig marshals the YAML | S:50 R:90 A:75 D:65 |

12 assumptions (1 certain, 11 confident, 0 tentative).
