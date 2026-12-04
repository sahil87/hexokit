# Intake: The Preset Editor on the New Contract

**Change**: 261204-gaym-preset-editor-new-contract
**Created**: 2026-12-04

## Origin

> Execute step K1 (The preset editor on the new contract) of the plan at /home/sahil/code/sahil87/gig/fab/plans/sahil/26-12-04-gig-settings-contract.md. Read the whole plan first (Decisions and Rules bind you), then implement only the K1 Brief.

One-shot `/fab-new` from the operator. The plan is gig's "settings contract" plan (written 2026-12-04, gig `main`). Its Decisions table is closed ("do not reopen at intake") and its Rules bind every step; this change is **K1 only**. K2 (models from cache with a refresh action; the built-in preset from gig) is a separate later change and is **out of scope** here, even though gig's C2 has also merged.

Prerequisites checked at intake:

- The plan file is on gig `origin/main` (last touched by `6f841f5`). Plan Rule 1 satisfied.
- **C1 is merged** on gig `main` as `db359ce feat: The preset write contract (#27)` (C2 is also merged as `d1a1b09`). Plan Rule 3 (a K step starts after its C step is on gig `main`) satisfied.
- The installed `gig` on this host is `v0.4.0` (pre-C1). Latest gig tag `v0.4.0`; RG is `just release minor`, so the first release carrying C1 is **v0.5.0**.

### Plan text that binds this change (verbatim)

The K1 Brief:

> `app/backend/internal/gigsettings` and the Settings > Agents components.
>
> - `Client.Show` becomes one call: `gig preset show <name> --json`. Drop the `role ls` read and the per-role `who` calls. `Definition` takes `editable`, `applies` and `options` from gig.
> - A write's reply is the preset document. The editor redraws from it; the list refresh after a write reads `gig preset ls --json` only, since a preset write changes no role and no CLI.
> - `Client.Duplicate` is one call: `gig preset cp <from> <to> --description <text> --json`. The `show`, the follow-up `put` and that `PartialWriteError` path go.
> - `isReadOnlyPreset` (`app/frontend/src/lib/agent-presets-editor.ts`) reads `editable`.
> - `effortChoices` (`app/frontend/src/components/settings-agent-roles.tsx`) returns `options.<role>.efforts`. Its own rule (the model's efforts when the preset pins a model, else `can.effort`) is removed.
> - A refusal with `field` is shown on that row and field; one without is shown as today.
> - At intake, count the gig runs for opening a preset, one field edit and a duplicate, before and after, with a fake gig that logs its calls.
>
> Behavior to test:
> - Opening a preset runs gig once. A field edit runs it twice. Duplicate runs it twice.
> - The editor shows the same values it showed before for a preset with inherited fields.
> - A refused write leaves the editor as it was, with gig's message.
> - A role whose model is inherited offers the efforts gig lists for that model.
> - A role on a CLI that takes no effort shows no effort control.
> - A refusal with `field: roles.review.effort` appears on the review row's effort; the fixtures in the stub and the demos carry `field`.

Binding Decisions (from the plan's closed table) relevant here: one preset document returned by `show`/`put`/`put --check`/`set`/`unset`/`cp`/`mv`; the document adds `editable`, `applies`, `options`; reads stay separate (`preset ls`, `role ls`, `clis` remain three small reads — no combined screen-shaped read); duplicate is `cp <from> <to> [--description <text>]`; the error body gains an optional `field`, `message` text unchanged; JSON schema stays 1; `who`, `start`, `run`, hooks unchanged.

Binding Rules relevant here:

- **Rule 4 — tests first, visibly**: this step's failing tests are written before its code and **committed separately, first, with a message starting `test:`**. K1 is one part, so one `test:` commit ahead of the code commit(s).
- **Rule 6** — hexokit tests run against fake gig scripts and the browser stub (`app/backend/internal/testutil/gig.go`, `app/frontend/tests/e2e/_gig-stub.ts`); this step updates the fakes to the Reference shapes. The intake ran the changed calls once against gig built from `main` (recorded below).
- **Rule 8** — fab-kit parses `gig who --json` and starts agents through gig; K1 changes neither (checked: K1 only stops *calling* `gig who` from the Settings editor; `internal/riff` and the spawn path are untouched).
- **Rule 11** — nothing installs or restarts; no edit to the user's real `~/.config/gig/` or state dir.

### Open decisions resolved at intake (plan's "Open decisions" table, K1 rows — recommendations adopted)

| Question | Resolution |
|---|---|
| Must hexokit work against a gig older than RG? | **No** — gig and hexokit release together. Add **one doctor line** naming the gig version hexokit needs (gig ≥ **v0.5.0**). |
| Should a "new preset" form refuse an existing name in gig? | **Leave as is** — the page keeps checking its own list; no gig flag in this step. |

### gig runs measured at intake (Brief: "count … before and after, with a fake gig that logs its calls")

Measured with a logging wrapper (`echo "$*" >> $LOG; exec gig "$@"`) around a gig binary built from gig `origin/main` (`d1a1b09`), temp `$HOME`, driving `gigsettings.Client` through a throwaway test file (removed afterwards). The frontend's follow-up `show` re-read (the editor re-reads on every new list document) is included, since that is what the page does.

**Before (hexokit `main` `d937be41`):**

| Action | Runs | Calls |
|---|---|---|
| Open a preset | **7** | `preset show mine --json`, `role ls --json`, `who {orchestrator,quick,review,session,worker} --preset mine --json` |
| One field edit | **11** | `preset put mine --json`, `clis --json`, `role ls --json`, `preset ls --json`, then the editor's re-read: `preset show`, `role ls`, 5× `who` |
| Duplicate | **13** | `preset cp mine mine-copy --json`, `preset show mine-copy --json`, `preset put mine-copy --json`, `role ls`, `clis`, `preset ls`, then the editor opening the copy: `preset show`, `role ls`, 5× `who` |

**After (target; apply re-measures with the same wrapper and records the result):**

| Action | Runs | Calls |
|---|---|---|
| Open a preset | **1** | `preset show <name> --json` |
| One field edit | **2** | `preset put <name> --json` (reply = the document the editor redraws from), `preset ls --json` |
| Duplicate | **2** | `preset cp <from> <to> --description <text> --json` (reply = the copy's document; the editor opens the copy from it, no `show`), `preset ls --json` |

Incidental finding during the measurement, which is exactly the plan's Problem 2 drift: a first attempt set `roles.review.effort: max` on a preset whose review role resolves to codex; gig refused with `roles.review.effort: CLI "codex" does not offer effort "max" (offers: low, medium, high, xhigh)`. Today's `effortChoices` would offer `max` whenever the preset's own pinned model's cached efforts include it, regardless of the effective CLI's resolution through `extends`.

### What gig `main` actually returns (Rule 6 record — run once against gig built from `origin/main`, temp `$HOME`)

`gig preset show claude-codex --json` (shipped preset; `path` absent for shipped):

```json
{"schema":1,"result":{
  "name":"claude-codex","source":"shipped","default":false,
  "description":"Session and orchestrator on Claude Code; worker, review and quick on Codex",
  "extends":"claude","roles":{"worker":{"cli":"codex"}},
  "editable":false,
  "applies":{
    "orchestrator":{"cli":"claude","model":"sonnet","effort":"medium"},
    "quick":{"cli":"codex","model":"gpt-5.6-luna","effort":"low"},
    "review":{"cli":"codex","model":"gpt-5.6-sol","effort":"xhigh"},
    "session":{"cli":"claude","model":"opus","effort":"high"},
    "worker":{"cli":"codex","model":"gpt-6-astra","effort":"high"}},
  "options":{
    "orchestrator":{"efforts":["low","medium","high","xhigh","max"]},
    "quick":{"efforts":["low","medium","high","xhigh"]},
    "review":{"efforts":["low","medium","high","xhigh"]},
    "session":{"efforts":["low","medium","high","xhigh","max"]},
    "worker":{"efforts":["low","medium","high","xhigh"]}}},
 "warnings":[]}
```

Notes: `applies` / `options` are JSON **objects** (gig marshals Go maps, so keys come out sorted) — **row order still comes from `role ls`** (the list document's `roles`), never from object key order. A user preset additionally carries `"path"` and `"editable":true`.

- A role on a CLI that takes no effort (`claude-kimi` worker on `kimi`): `applies.worker = {"cli":"kimi","model":"","effort":""}`, `options.worker = {"efforts":[]}`.
- A role gig cannot resolve (user preset with `review.cli: ghostcli`): exit 0, `review` **absent** from `applies` and `options`, warning `role "review": unknown CLI "ghostcli" (known: agy, claude, codex, kimi)` in the envelope and on stderr.
- `gig preset cp claude-codex mine --description "Night shift" --json` → exit 0, `result` = the full preset document for `mine` (`description: "Night shift"`, `editable: true`, `applies`, `options`). Without the flag the description is `Copy of claude`. `--description ""` → exit 2, `{"error":{"code":"usage","message":"the value of \"description\" must not be empty (use unset to remove it)","field":"description"}}`.
- `echo '{"extends":"claude","roles":{"review":{"effort":"max"}}}' | gig preset put mine --json` → exit 0, `result` = the stored document (`roles.review.effort: max`, `applies.review = {cli: claude, model: opus, effort: max}`).
- Refusals (exit 1, stderr `gig: <message>`):

  ```json
  {"schema":1,"error":{"code":"operational",
    "message":"roles.review.effort: CLI \"codex\" does not offer effort \"bogus\" (offers: low, medium, high, xhigh); gig models codex lists each model's efforts",
    "field":"roles.review.effort"}}
  ```

  `roles.review.cli: unknown CLI "nope" (known: agy, claude, codex, kimi)` → `"field":"roles.review.cli"`; `extends unknown preset "ghost" (known: …)` → `"field":"extends"`.
- A refusal not about one field has **no** `field` key: `gig preset show nope --json` → exit 1, `{"code":"operational","message":"unknown preset \"nope\" (known: …)"}`.
- `gig preset ls --json` rows are `{name, source, description?, extends?, default, builtin}` — **no `editable`** on list rows (`builtin` belongs to K2; ignore it here).
- `gig role ls --json` order: `session, orchestrator, worker, review, quick`. `gig clis --json`: `agy` (no effort), `claude` (`low…max`), `codex` (`low…xhigh`), `kimi` (no effort).

## Why

1. **Too many gig processes per action.** Opening one preset runs gig 7 times; one field edit 11; duplicate 13 (measured above). Each run is a process start plus YAML loads; the page feels it, and every extra call is another chance of a timeout or partial answer.
2. **hexokit copies gig's rules, and one copy has drifted.** `effortChoices` picks efforts from the preset's *own* model pin, while gig's write check uses the model the role *resolves to* through `extends` and the CLI definition. The page can offer an effort gig refuses (reproduced at intake). gig now publishes the exact list it will accept (`options.<role>.efforts`), built by the same code as its refusal.
3. **Duplicate is three calls with a partial-write failure mode.** `cp`, then `show`, then `put` to set the description — a failure after the copy leaves a half-done duplicate and a `502` partial-write. gig now does it in one `cp --description`.
4. **A refusal is one sentence the page cannot place.** gig now names the field (`field: roles.review.effort`), so the page can show the message on the exact row and control instead of on whichever row sent the write.
5. **hexokit decides editability itself** (`source !== "user"`); gig now says `editable` on the document.

If we don't do this: the page stays slow, keeps offering values gig refuses, and keeps the duplicate partial-write path. gig's C1 work buys nothing until hexokit reads it. Approach is dictated by the plan (C1 shipped the contract; K1 consumes it); alternatives (a combined screen-shaped read, hexokit-side rule copies) are explicitly rejected by the plan's Decisions/Non-goals.

## What Changes

### 1. Backend — `app/backend/internal/gigsettings`

#### 1a. Types (`types.go`)

`Definition` becomes gig's preset document, decoded straight from `result`:

```go
// RoleOptions is what a write would accept for one role.
type RoleOptions struct {
	Efforts []string `json:"efforts"` // [] = the CLI takes no effort setting
}

// Definition is gig's preset document: `gig preset show --json`'s result, and
// the result of every preset write.
type Definition struct {
	Name        string                 `json:"name"`
	Source      string                 `json:"source"`
	Path        string                 `json:"path,omitempty"`
	Default     bool                   `json:"default"`
	Editable    bool                   `json:"editable"`
	Description string                 `json:"description,omitempty"`
	Extends     string                 `json:"extends,omitempty"`
	Roles       map[string]RoleSetting `json:"roles"`
	Applies     map[string]Applied     `json:"applies"`
	Options     map[string]RoleOptions `json:"options"`
	Warnings    []string               `json:"warnings,omitempty"`
}
```

Nil `Roles`/`Applies`/`Options` maps normalize to empty maps; a nil `Efforts` slice inside an entry normalizes to `[]` so the frontend can tell "takes no effort" (`[]`) from "unknown" (role absent from `options`). The private `showResult` type goes.

A preset write's reply (new type; name at apply's discretion, e.g. `WriteResult`):

```go
// WriteResult answers a preset write: the fresh `gig preset ls` rows and
// machine default, and — for put, duplicate and rename — the written preset's
// document. Roles and CLIs are not re-read: a preset write changes neither.
type WriteResult struct {
	Presets        []Preset    `json:"presets"`
	MachineDefault string      `json:"machine_default"`
	Preset         *Definition `json:"preset,omitempty"`
	Warnings       []string    `json:"warnings,omitempty"`
}
```

`Document` (the GET list: presets + roles + CLIs) is unchanged and still served by `List` for `GET /api/gig/presets`.

#### 1b. `Client.Show` — one call

```go
func (c *Client) Show(ctx context.Context, name string) (*Definition, error)
```

`checkPresetName(name)` as today, then exactly `gig preset show <name> --json`; decode `result` into `Definition`, attach the reply's warnings. **No** `role ls`, **no** `who`. The `cmdRole`/`cmdWho`/`flagPreset` constants and the concurrent who-loop go if nothing else uses them (`cmdRole` is still used by `List`).

#### 1c. Writes — the reply is the document; the list refresh is `preset ls` only

- `withFresh(ctx, warnings)` (which ran the 3-read `List`) is replaced by a list refresh that runs **only** `gig preset ls --json`, fills `Presets`, derives `MachineDefault` from the `default: true` row (same rule as `List`), and puts the write's warnings first then ls's (deduped, as today). Not-installed during the refresh → `ErrNotInstalled` as today.
- `Put(ctx, name, body)` → validation unchanged (`checkPresetName`, `normalizeBody`) → `gig preset put <name> --json` with the body on stdin (under `writeMu`) → decode `result` as `Definition` → `WriteResult{Preset: &def, …}` after the ls refresh. **2 gig runs.**
- `Duplicate(ctx, from, to, description)` → validation unchanged (both names, `checkDescription`; description trimmed) → exactly `gig preset cp <from> <to> --description <text> --json` (under `writeMu`) → decode `result` as the copy's `Definition` → ls refresh. **2 gig runs.** The `show` of the copy, the conditional follow-up `put`, and both `PartialWriteError` returns in `duplicate()` are deleted. The argv carries `--description` and its value as two separate slice elements (Constitution I — never a shell string).
- `Rename` (`gig preset mv … --json`) also returns the moved preset's document (`mv` returns the same shape per the plan's Decisions) in `WriteResult.Preset`; tmux repointing and its `PartialWriteError` are unchanged. `Delete` and `Use` return `WriteResult` with `Preset` nil. All five writes use the ls-only refresh.
- `PartialWriteError` stays (rename/delete still use it); only duplicate's use of it goes.

#### 1d. Errors name the field (`client.go`, `errors.go`)

- The `envelope.Error` struct gains `Field string \`json:"field"\``.
- `RefusedError` gains `Field string` (empty when gig gave none). Both refusal paths set it: `run()`'s `env.Error != nil` branch and `classify()`'s exit-1-with-envelope branch (`envelopeMessage` returns the field too). `Message` stays gig's text verbatim.
- `UsageError` (exit 2) is unchanged (a usage error is hexokit's bug → 500).

#### 1e. One doctor line (`app/backend/cmd/rk/doctor_gig.go` + `doctor.go`)

Resolution of the plan's K1 open decision: hexokit does not support a gig older than RG; `rk doctor` gains one check naming the gig version it needs:

- Named constant for the minimum, `v0.5.0` (the minor release RG cuts from `v0.4.0`).
- Reads `gig --version` (output form `gig version v0.4.0`; a source build prints `gig version dev`) through `exec.CommandContext` with a timeout (Constitution I / Process Execution).
- gig not installed → OK with a "gig not installed — skipped" note (same posture as the existing `gig context hook` check). Version ≥ minimum, or a non-semver dev build → OK. Older → fail with a hint naming the needed version and how to update (e.g. `hexokit needs gig ≥ v0.5.0 for the Settings > Agents preset editor; update gig`). Unreadable version → fail with the error.
- Follows `doctor_gig.go`'s pattern (a `…Fn` seam variable for tests).

### 2. API — `app/backend/api/gig_presets.go`

- `GET /api/gig/presets/show?name=` → the `Definition` as above (adds `editable`, `options`; `applies` now straight from gig).
- `POST /api/gig/presets/put|duplicate|rename|delete|use` → `200` with the `WriteResult` JSON: `{"presets":[…], "machine_default":"…", "preset"?: {…the document…}, "warnings"?:[…]}`. `respondGigDocument` becomes a write-result responder.
- `writeGigError`: a `RefusedError` with a non-empty `Field` answers `400 {"error": "<gig's message>", "field": "<field>"}`; without a field, `400 {"error": "<message>"}` exactly as today (no `field` key).
- `handleDuplicateGigPreset` loses its partial-write path implicitly (the client no longer returns one for duplicate).

### 3. Frontend API client — `app/frontend/src/api/client.ts`

- `ApiError` gains an optional `field?: string`; `throwOnError` reads a string `field` from the JSON error body (alongside `error`, `code`, `windowId`).
- `GigPresetDefinition` gains `editable: boolean` and `options: Record<string, { efforts: string[] }>`; `applies` doc comment updated (from gig, not per-role `who`).
- New `GigPresetWrite = { presets: GigPresetRow[]; machine_default: string; preset?: GigPresetDefinition; warnings?: string[] }`. `putGigPreset`, `duplicateGigPreset`, `renameGigPreset`, `deleteGigPreset`, `setGigMachineDefault` return `Promise<GigPresetWrite>`.

### 4. Frontend — the Agents panel and the preset editor

#### 4a. Panel write path (`settings-agents-panel.tsx`, `settings-agent-presets.tsx`)

- `applyGig` (the queued gig write runner) takes an op returning `GigPresetWrite`. On success it merges the reply into the shown list document: `presets` and `machine_default` replaced, `roles` and `clis` **kept from the current document** (a preset write changes no role and no CLI), warnings from the reply. On failure it keeps today's behavior (re-read the full list with `getGigPresets()`, then rethrow) — the failure path is not part of the run counts.
- `RunOp` / the write callbacks hand the reply's `preset` document back to whoever started the write, so the editor can redraw from it.
- **Duplicate opens the copy from cp's reply**: the section holds the written document and the editor for the chosen preset (`runAndChoose` → `choose(name)`) starts from it instead of calling `showGigPreset`. Same for rename (mv's reply) and New (the `put` reply). Selecting a preset any other way (clicking the list, an address change, after delete) calls `showGigPreset` once.

#### 4b. The editor's definition (`settings-agent-preset-editor.tsx`)

- `useDefinition(name, version)` stops re-reading on every new list document. The definition is read **once per preset open** (`showGigPreset(name)`, 1 gig run) and thereafter **replaced by each successful write's reply document** (no `show` after a write). The `version`/`revision` prop that triggered re-reads is removed from the editor (it may stay on the panel if something else uses it).
- A refused write leaves the editor's definition exactly as it was (no re-read, values unchanged) and shows gig's message (see 4d).
- The "one write at a time" guard (`writing`, `locked`) stays.
- Read-only state, the `shipped · read-only` / `yours` tag, the read-only note, and the Rename/Delete buttons come from `definition.editable` (via `isReadOnlyPreset`). Until the definition has loaded, Rename/Delete stay disabled and the controls locked (they already lock while `!ready`).

#### 4c. `isReadOnlyPreset` and `effortChoices`

- `isReadOnlyPreset` (`app/frontend/src/lib/agent-presets-editor.ts`) reads `editable`: `(preset: { editable: boolean }) => !preset.editable`. Its unit tests change accordingly.
- `preset ls` rows carry no `editable`, so the two list-row consumers — the list's tag (`presetTag` in `settings-agent-presets.tsx`) and the palette's rename/delete filter (`src/lib/palette/agent-presets-settings.ts`, `changeableOnly`) — use a separate, explicitly-named list-row predicate on gig's `source` (`"user"`), documented as "list rows carry no `editable`".
- `effortChoices` (`settings-agent-roles.tsx`) is replaced by reading the definition's `options`:
  - `options[role]` present → its `efforts` are the choices; `efforts.length === 0` means the CLI takes no effort.
  - `options[role]` absent (role gig could not resolve, or definition not loaded yet) → no choices but the select is **not** locked (today's "unknown never locks" rule kept).
  - The old rule (pinned-model efforts from the models cache, else `can.effort`) is deleted; `RoleRow`/`RoleTable` no longer need `clis` or `modelsByCli` **for effort** (they still need `clis` for the CLI select and `modelsByCli` for the model list).
  - The options for a row are always the document's — after a write they are the reply's, so changing a row's CLI or model updates its effort choices from gig.
- **No effort control for a no-effort CLI**: when `options[role].efforts` is `[]` the effort cell renders **no select** — a muted placeholder (e.g. `—`) carrying the existing `this CLI takes no effort setting` text as its title / accessible label. Exception: when the preset itself has an `effort` saved on that row (a hand-edited file), the select is still rendered (inherit + the saved value) so the user can clear it.

#### 4d. Refusals with `field` shown on that row and field

Field → place in the editor:

| `field` | Shown at |
|---|---|
| `description` | the Description row |
| `extends` | the Extends row |
| `roles.<role>` | that role's row (where today's row error shows, under the model cell) |
| `roles.<role>.cli` / `.model` / `.effort` | that role row's CLI / model / effort cell |
| no `field`, `name`, or a field naming a role not in the table | shown as today — on the row/control that sent the write |

The editor holds the last refusal as `{ field, message }`; each row/cell shows the message when the field matches it; the sending row does **not** also show it when a field matched elsewhere (one message, one place). It clears when the next write starts. Example: changing Extends so `review` resolves to codex while it carries `effort: max` → gig refuses with `field: roles.review.effort` → the message appears under the review row's effort cell, not under Extends. The name forms (New / Duplicate / Rename) keep showing their own errors as today.

### 5. Tests (Rule 4: one `test:` commit, first, before any code)

**Backend** (`app/backend/internal/gigsettings/gigsettings_test.go`, `app/backend/api/gig_presets_test.go`, `app/backend/cmd/rk/doctor_test.go`), fake gig via `testutil.GigScriptOnPath` rules (fixtures updated to the Reference shapes: show with `editable`/`applies`/`options`; put/cp results = the document; refusal envelopes with `field`). The fake's call log asserts exact argv:

- `Show` runs gig **once** (`preset show <name> --json`) and returns `editable`, `applies`, `options` from it; no `role ls`, no `who`.
- `Put` runs gig **twice**: `preset put <name> --json`, then `preset ls --json`; the result carries the put's document as `preset` and the ls rows/machine default; no `role ls`/`clis`.
- `Duplicate` runs gig **twice**: `preset cp <from> <to> --description <text> --json`, then `preset ls --json`; the result's `preset` is cp's document; no `show`, no `put`.
- A refusal envelope with `field` yields `RefusedError{Message, Field}`; without `field`, `Field == ""`; the API answers `400 {"error","field"}` and `400 {"error"}` (no `field` key) respectively.
- Rename/Delete/Use refresh with `preset ls` only.
- Doctor: missing gig → OK/skipped; `v0.4.0` → fail naming v0.5.0; `v0.5.0`/newer/`dev` → OK.
- Existing tests that encode the old flows change in the same `test:` commit (`TestShow_returnsDefinitionAndWhatAppliesPerRole`, `TestShow_aWhoFailureLeavesThatRoleUnresolved`, `TestPut_stdinIsTheWholePresetThenAFreshListIsRead`, `TestDuplicate_copiesThenPutsOnlyWhenTheDescriptionDiffers`, and any asserting a 3-read refresh).

**Frontend unit** (Vitest — `settings-agent-presets.test.tsx`, `settings-agents-panel.test.tsx`, `agent-presets-editor.test.ts`, `client.test.ts`):

- Opening a preset calls `showGigPreset` once; a field edit calls `putGigPreset` once and **does not** call `showGigPreset` or `getGigPresets` afterwards; a duplicate calls `duplicateGigPreset` once and the copy opens **without** `showGigPreset`.
- The editor shows the same values as before for a preset with inherited fields (dimmed `↳` applies values, own values, order from `roles`).
- A refused write leaves every value as it was and shows gig's message.
- A role whose model is inherited offers the efforts in `options.<role>.efforts` (e.g. a model-specific `ultra`), not `can.effort`.
- A role on a no-effort CLI (`options.<role>.efforts: []`) shows no effort select.
- A refusal with `field: "roles.review.effort"` appears on the review row's effort cell; one without `field` appears on the sending row.
- `isReadOnlyPreset` reads `editable`; `throwOnError` carries `field` onto `ApiError`.

**Browser stub and e2e** (`app/frontend/tests/e2e/_gig-stub.ts`, `settings-agents.spec.ts`, and specs using the stub): `presets/show` returns `editable` and `options` (efforts computed from the CLI defs/model efforts the stub already knows); writes return the `WriteResult` shape with `preset`; refusals return `{error, field}` where the stub knows the field (e.g. an effort refusal → `roles.<role>.effort`); `refuseNextWrite` accepts an optional field. Demo fixtures (`app/frontend/tests/demo/settings-agents-gig.demo.ts`, `agents-settings.demo.ts`, and the other demos that install the stub) carry `field` where they script a refusal. Every changed/added Playwright `test()` keeps its **Proves / Steps** intent comment (Constitution § Test Intent Comments).

### 6. Docs

`docs/specs/api.md` § Gig Presets (show shape, write reply shape, `field` on 400, duplicate = one `cp --description`) is human-curated — update the touched routes to match. Memory updates happen at hydrate (see Affected Memory).

## Affected Memory

- `run-kit/api-and-sockets`: (modify) `/api/gig/presets/show` is one `gig preset show` (adds `editable`, `options`); writes answer `{presets, machine_default, preset?, warnings?}` with an ls-only refresh; duplicate is one `cp --description`; refusals carry `field`; `ApiError.field`; the client write functions' return type.
- `run-kit/ui/dialogs-and-state`: (modify) the Agents tab editor: definition read once per open and replaced by write replies (no re-read on list change), read-only from `editable`, effort choices from `options`, no effort control for no-effort CLIs, refusals placed by `field`, duplicate/rename open the copy from the reply.
- `run-kit/configuration`: (modify) § gig Agent Settings — the gig call counts/contract (one show, ls-only refresh, `cp --description`) and the minimum gig version hexokit needs.
- `run-kit/architecture/backend-packages`: (modify) `gigsettings` — `Definition` mirrors gig's document; `WriteResult`; `RefusedError.Field`; duplicate no longer a multi-step partial-write operation.
- `run-kit/architecture/cli`: (modify) `rk doctor` gains the gig version check.

## Impact

- **Backend**: `app/backend/internal/gigsettings/{types,client,errors,bindings}.go` (+ tests), `app/backend/api/gig_presets.go` (+ `gig_presets_test.go`), `app/backend/cmd/rk/{doctor,doctor_gig}.go` (+ `doctor_test.go`). `app/backend/internal/testutil/gig.go` only if a helper is needed for the new fixtures. `internal/riff` (spawn path, `gig who`) untouched.
- **Frontend**: `src/api/client.ts` (+ test), `src/components/settings-agents-panel.tsx`, `settings-agent-presets.tsx`, `settings-agent-preset-editor.tsx`, `settings-agent-roles.tsx`, `settings-agents-shared.tsx` (if `useRowWrite` needs to route field errors), `src/lib/agent-presets-editor.ts` (+ test), `src/lib/palette/agent-presets-settings.ts`; component tests `settings-agent-presets.test.tsx`, `settings-agents-panel.test.tsx`.
- **Test rigs**: `tests/e2e/_gig-stub.ts`, `tests/e2e/settings-agents.spec.ts` (and `agent-preset-card.spec.ts` if it depends on the write shape), demos under `tests/demo/` that install the stub.
- **Compatibility**: requires gig ≥ v0.5.0 (C1); against v0.4.0 the show lacks `editable`/`options` and `cp --description` is an unknown flag. Accepted by the plan (they release together, RH after RG); the doctor line names it.
- **PR evidence** (Constitution § PR Evidence): user-visible change in Settings > Agents (effort cell for no-effort CLIs, field-placed refusals, effort choices) → `just demo settings-agents-gig` (or a new demo) with `--before`, desktop + mobile; the demo runs against the browser stub, so the PR body states that real-gig compatibility was checked separately (the intake/apply runs against gig built from `main`).
- **Not touched**: models read and its 15 s timeout, the built-in `claude` constant, `GigBuiltinPreset` (all K2); `gig who`/`start`/`run`/hooks; fab-kit.

## Open Questions

- None blocking. The two K1 rows of the plan's Open decisions were resolved by adopting the plan's recommendations (see Origin). The list-row editability predicate and the stale-effort exception are the lowest-scored assumptions (#14, #15) — revisit with `/fab-clarify` if the operator wants them otherwise.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Scope is K1 only; models (`--cached`, refresh action) and the built-in preset (`builtin`, `GigBuiltinPreset`) stay for K2 | Operator: "implement only the K1 Brief"; plan splits K2 out | S:95 R:85 A:95 D:95 |
| 2 | Certain | Prerequisites hold: plan on gig `main`, C1 merged (`db359ce`) | Checked against gig `origin/main` at intake (Rules 1, 3) | S:90 R:90 A:95 D:95 |
| 3 | Certain | Tests first: one `test:` commit with the failing tests, committed before any code | Plan Rule 4 binds every step | S:95 R:70 A:95 D:90 |
| 4 | Certain | `Show` is exactly one `gig preset show <name> --json`; `Definition` takes `editable`/`applies`/`options` from gig | Brief, verbatim; contract verified against gig `main` | S:95 R:80 A:95 D:95 |
| 5 | Certain | Duplicate is exactly `gig preset cp <from> <to> --description <text> --json`; its show/put/PartialWriteError path goes | Brief, verbatim | S:95 R:80 A:95 D:95 |
| 6 | Certain | Effort choices come from `options.<role>.efforts`; the pinned-model/`can.effort` rule is deleted | Brief, verbatim; fixes the drift reproduced at intake | S:95 R:80 A:95 D:95 |
| 7 | Confident | Write replies are `{presets, machine_default, preset?, warnings?}` from one `preset ls` refresh; the panel keeps `roles`/`clis` from its current document | Brief: "list refresh after a write reads `gig preset ls --json` only"; exact JSON shape is hexokit-internal | S:75 R:75 A:80 D:65 |
| 8 | Confident | The ls-only refresh applies to every preset write (put, duplicate, rename, delete, use), not just put | Brief's reason ("a preset write changes no role and no CLI") covers all five | S:65 R:80 A:80 D:70 |
| 9 | Confident | The editor reads the definition once per open and redraws from each write reply; no re-read on list changes; duplicate/rename/New open from the reply without `show` | Required to hit 1/2/2; Brief: "The editor redraws from it" | S:80 R:70 A:80 D:70 |
| 10 | Confident | A failed write still re-reads the full list (today's safety for partial rename/delete); the editor's values stay as they were | Brief only requires the editor unchanged + message; counts cover success paths | S:60 R:80 A:75 D:70 |
| 11 | Certain | `field` is carried as `RefusedError.Field` → API `400 {"error","field"}` (key omitted when absent) → `ApiError.field` | Plan Reference "Errors name the field"; message text unchanged | S:80 R:80 A:85 D:75 |
| 12 | Confident | Field-to-place map: description/extends rows, `roles.<role>` row, `roles.<role>.cli`/`.model`/`.effort` cell; unmatched/no field → sending row as today; one message, one place, cleared on next write | Brief: "shown on that row and field; one without is shown as today" | S:75 R:80 A:70 D:65 |
| 13 | Confident | A role absent from `options` (unresolved or not loaded) offers no choices but is not locked | Keeps today's "unknown never locks" rule; gig omits unresolved roles | S:60 R:85 A:75 D:70 |
| 14 | Confident | List rows and the palette's rename/delete filter keep a separate `source === "user"` predicate, since `preset ls` rows have no `editable`; the editor reads `editable` | Brief names only `isReadOnlyPreset`; gig's ls rows lack the field (verified) — the alternative (gig refusing shipped renames from the palette) is worse UX | S:45 R:80 A:55 D:45 |
| 15 | Confident | "No effort control" = no select rendered (muted placeholder with the existing no-effort title), except when the preset has an effort saved on that row, which stays clearable | Brief: "shows no effort control"; today renders a disabled select; the exception protects a hand-edited file | S:55 R:85 A:55 D:45 |
| 16 | Confident | K1 open decision 1: no support for gig older than RG; add one `rk doctor` check requiring gig ≥ v0.5.0 (dev builds pass; missing gig is a skipped note) | Plan recommendation; RG is `just release minor` from v0.4.0 | S:70 R:85 A:70 D:65 |
| 17 | Certain | K1 open decision 2: the New preset form keeps checking its own list; no gig-side existing-name refusal | Plan recommendation ("Leave as is for now") | S:80 R:90 A:85 D:85 |
| 18 | Certain | PR carries `just demo` before/after recordings (desktop + mobile) of the Agents tab against the stub, plus a note that real-gig compatibility was run against gig built from `main` | Constitution § PR Evidence; user-visible editor changes | S:70 R:85 A:85 D:75 |

18 assumptions (9 certain, 9 confident, 0 tentative, 0 unresolved).
