# Intake: Settings and preset choosers through gig

**Change**: 261202-ey33-settings-choosers-through-gig
**Created**: 2026-12-02

## Origin

> Execute step H2 (Settings > Agents and the preset choosers through gig; tab-level preset UI) of the plan at /home/sahil/code/sahil87/gig/fab/plans/sahil/26-12-01-gig-first-cut.md. Read the whole plan first (Decisions and Rules bind you), then implement only the H2 Brief.

This change is step **H2** of the cross-repo plan `/home/sahil/code/sahil87/gig/fab/plans/sahil/26-12-01-gig-first-cut.md` ("gig, first cut"). **Apply and review must read that whole plan.** Its **Decisions** table and **Rules for the operator** bind this change, and its Reference section ("the contracts") is the specification of gig's CLI. Only the **H2 Brief** is in scope. F2 (removing fab's agent config keys, `fab dispatch resolve`) is a later step in fab-kit and MUST NOT be pulled in.

It builds on **H1** (`261202-lous-hexokit-asks-gig`, PR https://github.com/sahil87/hexokit/pull/1219), merged to `main` as 8302e0fd; the change's base branch is `main`. H1 already delivered:

- launcher resolution through `gig who <role> --json` (`app/backend/internal/riff/gig.go` — the `runGig` exec seam, `ListPresets` over `gig preset ls --json`, `CheckPresetMember`/`CheckPickedPreset`, `GigHooks`/`GigHookAdd`/`GigHookRemove`, `GigInstalled`, the `ErrGigMissing` sentinel, `gigSchema = 1`);
- the window option `@rk_win_agent_preset` (`tmux.WindowAgentPresetOption`, `tmux.SetWindowAgentPreset`/`SetWindowAgentPresetArgv`, in the window list format, in `WindowInfo` as `agentPreset`, in layout snapshots, and on the frontend window type as `agentPreset?: string` in `app/frontend/src/types.ts`) — **storage only, no UI**;
- the hidden `xk gig-context` hook (tab → group → workspace) and its registration in `rk agent setup` / `rk doctor`;
- the spawn dialog's preset list and the group/workspace set routes' membership check reading `gig preset ls` (`riff.ListPresets`, `checkPresetMembership` in `app/backend/api/agent_preset.go`).

H1 deliberately left **Settings > Agents** fab-backed (`internal/fabsysconfig`, `/api/fab-config*`) and gave the tab option no UI. H2 finishes the move.

Prerequisite state, checked at intake against the installed `gig v0.2.0` with `$HOME` pointed at a scratch directory (never the real `~/.config/gig/`):

- `gig preset ls --json` → `{"schema":1,"result":[{"name","source":"shipped|user|repo","description","extends"?,"default":bool}],"warnings":[]}`. Shipped presets: `claude`, `claude-codex`, `claude-kimi`, `codex`.
- `gig preset show <name> --json` → `result: {name, source, path?, default, description, extends?, roles: {<role>: {cli?, model?, effort?}}}`.
- `gig preset put <name> --json` reads `{"description"?, "extends"?, "roles"?: {<role>: {"cli"?, "model"?, "effort"?}}}` on stdin and **replaces the whole preset**. A refused write exits **1** and prints `{"schema":1,"error":{"code":"operational","message":"roles.review.effort: CLI \"codex\" does not offer effort \"bogus\" (offers: low, medium, high, xhigh)"}}` on stdout (and the message on stderr); nothing is written. Malformed input exits 2.
- `gig preset cp <from> <to> --json` copies any preset (shipped included) into a user preset; `mv` and `rm` refuse shipped presets with exit 1 (`"claude" is a shipped preset and cannot be renamed`).
- **gig itself repoints its own machine default**: `gig preset mv mine mine2` rewrote `~/.config/gig/config.yaml` to `preset: mine2`; `gig preset rm mine2` cleared it with stderr `warning: machine default "mine2" cleared`. hexokit therefore only repoints its **tmux** options on rename/delete.
- `gig preset use <name> --json` → `result: {"preset": "<name>"}`; `gig preset use --clear --json` → `result: {"preset": ""}`.
- `gig role ls --json` → `result: [{name, source, by: [...], about}]` (four shipped: `session`, `worker`, `review`, `quick`).
- `gig who <role> --preset <name> --json` → the envelope from the plan Reference, with `sources` showing which layer (`preset` vs `cli`) set each field.
- `gig models --json` → `result: [{cli, discovery, from: "discovered|definition", fetched_at?, models: [{id, label, efforts: [...], default, source}]}]`; discovery is cached.
- `gig clis --json` → `result: [{name, source, can: {run, effort?: [...], resume, native}, …}]` (`claude`, `codex` list efforts; `agy`, `kimi` do not).

## Why

**The problem.** After H1, hexokit launches every agent through gig, and gig reads the group, workspace and tab preset through hexokit's context hook. But the place a user *manages* presets — Settings > Agents — still reads and writes **fab's** config (`~/.fab-kit/config.yaml`) through `fab config set|unset`, `fab agent presets --json`, `fab agent models --json` and `fab agent <role> --preset <name> -o yaml`. Those are fab's preset definitions, fab's `agent.preset` machine default, and fab's `agent.*` loose values. Since F1, fab itself asks gig, so none of what that tab writes decides any agent's CLI any more. The tab edits a dead config: a user who picks a machine default or edits a preset there sees no effect anywhere. Meanwhile gig's presets (the ones that actually apply) have no UI at all.

Separately, H1 gave a tab its own preset (`@rk_win_agent_preset`) but only the spawn dialog can set it, at creation time. There is no way to see a tab's preset, change it, or clear it, unlike groups and workspaces, which have a card line, a chooser and palette actions.

**If we don't do this.** The Agents tab keeps editing config that no longer applies, and F2 (the next fab-kit step) deletes fab's `agent.*`, `agent_presets` and `clis` keys and `fab agent presets|models` — at which point the tab breaks outright. Rename and delete of a preset would leave tab options pointing at names that no longer exist.

**Why this approach.** The plan fixes the shape: gig owns presets, so Settings reads and writes them only through gig's CLI (plan Decisions: "The CLI and its JSON are the only contract"; whole-preset writes for tools via `gig preset put`). That mirrors Constitution III ("wrap, don't reinvent") and II (gig's files are the durable source; hexokit holds no cache, re-reads after every write). The Dispatch section stays on `fab config` because `dispatch.*` is fab's and is untouched by the plan. The tab-level UI reuses the group/workspace chooser so the three scopes behave identically.

## What Changes

### 1. Backend: a gig client for Settings

Add a backend wrapper over gig's preset, role and model commands for the Settings surface. Recommended home: a new package `app/backend/internal/gigsettings` (or an extension of `internal/riff/gig.go`), reusing H1's exec conventions — `exec.CommandContext` with an argv slice and a timeout (Constitution I, § Process Execution), stdout-only JSON decode, `schema == 1` check, `ErrGigMissing` when `gig` is not on `PATH`, `Dir = $HOME` so the view is machine-wide and a daemon started inside a repo never sees that repo's `gig.yaml` (same reasoning as `fabsysconfig`'s `Dir=$HOME`). Prefer sharing one exec runner with `riff/gig.go` (export it, or move it into the new package and have `riff` import it) over a second copy. **Strip `TMUX` and `TMUX_PANE`** from the environment of every gig call here too (H1's `gigEnv()`), so the context hook never answers for the daemon's own pane.

Operations (each one gig invocation unless noted):

| Operation | gig command | Notes |
|---|---|---|
| List presets | `gig preset ls --json` | rows `{name, source, description, extends?, default}` |
| Show a preset | `gig preset show <name> --json` | the definition: `description`, `extends`, `roles` |
| Put a preset | `gig preset put <name> --json` with the JSON preset on stdin | whole-preset replace; used by every editor field change and by New |
| Duplicate | `gig preset cp <from> <to> --json`, then (when a description was given) `put` with the new description | a description is required on duplicate (see § 3) |
| Rename | `gig preset mv <from> <to> --json`, then repoint tmux options (§ 4) | gig repoints its own `config.yaml` |
| Delete | `gig preset rm <name> --json`, then clear tmux options (§ 4) | gig clears its own `config.yaml` |
| Set machine default | `gig preset use <name> --json` | |
| Clear machine default | `gig preset use --clear --json` | |
| Roles | `gig role ls --json` | the editor's rows: shipped first, then registered, gig's order |
| CLIs | `gig clis --json` | the CLI select's options; `can.effort` drives the effort select |
| Models | `gig models --json` | the model cell's options and per-model efforts; never `--refresh` from the UI |
| What applies | `gig who <role> --preset <name> --json`, once per role | the dimmed "↳ what applies" values; on demand for the preset open in the editor only |

**Errors.** A gig exit 1 with an error envelope is a refused write: surface `error.message` verbatim as an HTTP **400** and change nothing else (no tmux repoint after a refused `mv`/`rm`). Exit 2 (usage) is a hexokit bug: HTTP 500 with gig's message. A timeout, a non-JSON stdout, or `schema != 1` is a 502 with a clear message. gig's `warnings` array (and stderr `warning:` lines, e.g. `machine default "x" cleared`) are passed back to the UI in the response's `warnings`.

**Validation before exec** (Constitution I): preset names pass `validate.ValidateAgentPresetName` (`^[A-Za-z0-9_][A-Za-z0-9_-]{0,63}$`, gig's rule) and are not the reserved `none`; role keys pass the same identifier rule; `cli` passes the identifier rule; `model`, `effort` and `description` are single-line, ≤ 128 characters, no control characters (reuse the existing free-text check). gig does the semantic validation (shipped name, unknown CLI/role/parent, effort not offered, cycle, chain length) and hexokit reports its message — hexokit does not duplicate gig's semantic rules.

**Timeouts.** About 5 s for `ls`/`show`/`put`/`cp`/`mv`/`rm`/`use`/`role ls`/`clis`/`who`; about 15 s for `gig models --json` (cached in gig; a cold discovery can be slow). A slow models call never blocks the rest of the read: run it concurrently and treat a timeout as "no model list" with a warning.

No cache in hexokit (Constitution II): every GET re-runs gig, every write is followed by a fresh read whose result is the response.

### 2. Backend: API routes (Constitution IX — GET reads, POST everything else)

New routes under `/api/gig/…` (names are a suggestion; keep them consistent):

| Route | Body | Response |
|---|---|---|
| `GET /api/gig/presets` | — | `{"installed": true, "presets": [...], "machine_default": "<name>"\|"", "roles": [...], "clis": [...], "warnings": [...]}`; `{"installed": false}` when gig is missing |
| `GET /api/gig/presets/{name}` (or `?name=`) | — | the preset definition (`show`) plus `applies: {<role>: {cli, model, effort}}` from `gig who` per role |
| `GET /api/gig/models` | — | `gig models --json` result (separate so the slow call never delays the list) |
| `POST /api/gig/presets/put` | `{"name", "preset": {description?, extends?, roles?}}` | the fresh list document |
| `POST /api/gig/presets/duplicate` | `{"from", "to", "description"}` | the fresh list document |
| `POST /api/gig/presets/rename` | `{"from", "to"}` | the fresh list document (+ `warnings`) |
| `POST /api/gig/presets/delete` | `{"name"}` | the fresh list document (+ `warnings`) |
| `POST /api/gig/presets/use` | `{"name": "<name>" \| null}` | the fresh list document; `null` → `use --clear` |
| `POST /api/windows/{windowId}/agent-preset?server=<s>` | `{"agent_preset": "<name>" \| null}` | `{"ok": true}`; sets/clears `@rk_win_agent_preset` (§ 5) |

Remove the routes that served fab's agent config: `GET /api/fab-config/presets/resolve`, `POST /api/fab-config/presets/{duplicate,rename,delete}`, `POST /api/fab-config/leftovers/{move,clear}`. **Keep** `GET`/`POST /api/fab-config` for the Dispatch section only (§ 6).

The existing group/workspace set routes (`POST /api/sessions/{session}/agent-preset`, `POST /api/servers/agent-preset`) stay as H1 left them (membership via `gig preset ls`). The new window route follows the same pattern: charset check, then membership check via `riff.CheckPickedPreset` against the group's repo-scoped list (`groupPresetDir`), `"none"` accepted, `null`/`""` clears without consulting gig, then wake SSE (set-option emits no control-mode event).

### 3. Frontend: Settings > Agents rebuilt on gig

`app/frontend/src/components/settings-agents-panel.tsx` and its siblings (`settings-agent-presets.tsx`, `settings-agent-preset-editor.tsx`, `settings-agent-preset-forms.tsx`, `settings-agent-roles.tsx`, `settings-agents-shared.tsx`, `lib/agent-presets-editor.ts`) move to the gig document. Keep the existing look and interaction vocabulary (boxed `SettingsSection`s, the listbox + editor grid, the inline `NameForm`, the `ConfirmBar`, the queued writes, the inline row errors, the panel re-read after a failure) — the change is the data source and the fields, not a redesign.

Layout, top to bottom:

- **Agents** heading, hint `~/.config/gig/ · machine-wide`.
- **gig missing** (`installed: false`): only the line `gig isn't installed on this host. Install it with \`shll install gig\` to manage agent presets here.` — no Use-a-preset, no Presets. (Dispatch still renders if fab is installed.)
- **Use a preset** — one select, label `Machine default`, sublabel `used when a workspace, group or tab does not pick its own`. Options: `None — gig's built-in default (claude)` (value `""` → `POST …/use {"name": null}` → `gig preset use --clear`), then one `name — description` per listed preset. A current default gig no longer lists shows as `<name> (unknown)`. Keep `id="agent-preset-select"` / `data-testid="agent-preset-select"` / `aria-label="Agent preset"` so the `Settings: Agent preset…` palette action (`focusAgentPresetSelect`) keeps working. Drop the fab provenance chip, modified dot, reset link and `FAB_AGENT_PRESET` env-shadow warning (gig reads no environment).
- **Presets** — the list (every preset gig lists from `$HOME`; tags `default`, and `shipped` or `yours` — gig's `source: shipped|user`; a `repo`-source row cannot appear because the daemon runs gig from `$HOME`, but if one does it is read-only) beside the editor.
  - **Editor**, keyed by preset name. Header `Editing <name>`, a tag (`shipped · read-only` or `yours`), and Rename / Duplicate / Delete (Rename and Delete only for `user`-source presets). Fields:
    - **Description** — text input, commit on blur/Enter.
    - **Extends** — a select of the other listed presets plus `(none)`; writing it sends the whole preset with the new `extends`; gig refuses a cycle or a chain over 5 and the message shows inline.
    - **Role table** — columns role · CLI · model · effort · reset; rows are `gig role ls` names in gig's order (the four shipped plus any registered). Each cell is the preset's own value or unset. An unset cell shows **what applies** dimmed with `↳`, taken from `gig who <role> --preset <name> --json` for that preset (fetched on demand when the editor opens and after each write). CLI options come from `gig clis --json`; model options from `gig models --json` for the row's effective CLI (`↳ inherit (<what applies>)`, each model `label · id`, the saved value as `<value> (not offered)` when the list does not contain it, then `Custom…`); effort options are the selected model's `efforts`, else the CLI's `can.effort`, and the select is disabled (`this CLI takes no effort setting`) when the CLI lists no efforts. Drop fab's `tool-default` model option (gig has no reserved value: an unset model already means "the CLI definition's entry for the role, else the CLI's own default").
    - **Every field change is one whole-preset `put`**: the editor holds the preset's current definition (from `show`), applies the one-field change, and posts the full object. On a refused write, gig's message shows inline on that row and the panel re-reads; nothing else changes.
    - Shipped presets render every control disabled with the note `Shipped presets are read-only. Duplicate this one to change it.`
    - The **usage note** (`Used by the machine default, workspace <server>, group <session>, tab <window>, …` / `Not used anywhere yet.`) now includes **tab** bindings (`@rk_win_agent_preset`) alongside workspace and group ones.
    - The **last-field guard** goes away (gig allows a preset with no fields; a description-only or empty preset is valid). Keep requiring a non-empty description on New/Duplicate (it is what every picker shows).
  - **New** — `NameForm` (name + description) → `put {"description": …}` (an empty-roles preset; the user then fills roles). Optional: `extends: claude` seeded so a new preset starts from the built-in default <!-- assumed: New creates a preset with only the description (no extends seeded); the user picks Extends in the editor -->.
  - **Duplicate** — `cp`, then `put` with the edited description when it differs from the source's.
  - **Rename / Delete** — confirm text names every binding (machine default, workspaces, groups, **tabs**) and states they follow the new name / are cleared.
- **Remove**: the **Leftover settings** box (`settings-agent-leftovers.tsx`) and every read or write of fab's `agent.*`, `agent_presets` and `clis`: the plain Session CLI / Worker CLI knobs, the fab role table fallback, the `agent.session`/`agent.workers` depth knobs in the editor, `toolChangePatch`'s fab key shapes, `FabModelSuggestion`/`toolDefaults`/`effortCapable` from the fab document, the footer about fab's CLI table. Delete code that only served them.
- **Dispatch** — unchanged UI, still `GET`/`POST /api/fab-config` (`fab config … --system`), now the only thing that endpoint carries. When fab is not installed, the Dispatch section shows `fab isn't installed on this host…` and the gig sections still render.

The `Settings: Agent presets` / New / Duplicate / Rename / Delete palette actions (`lib/palette/agent-presets-settings.ts`, `lib/agent-presets-intent.ts`) keep working against the new section; their preset sub-steps list gig's presets. Hidden when gig is missing.

### 4. Backend: rename and delete repoint tab options too

The `PresetBindings` seam (today `tmuxPresetBindings` in `app/backend/api/fab_config.go` over `@rk_srv_agent_preset` and `@rk_ses_agent_preset`) moves with the operations and gains **window** bindings: every window on every server `tmux.ListServers` returns whose `@rk_win_agent_preset` equals the name (`WindowInfo.AgentPreset` from the window list, already populated by H1). Binding kinds: workspace (`Server`), group (`Server`, `Session`), tab (`Server`, `WindowID`).

Order (create-before-remove, fail before any write when listing fails, as today):

- **Rename**: validate → list bindings (a listing failure other than a gone server aborts with nothing changed) → `gig preset mv from to` (a refusal stops here; nothing changed) → set every bound workspace, group and tab option to the new name. A tmux failure mid-repoint returns a partial-write error naming what landed and what failed (keep the existing `PartialWriteError{Landed, Failed}` shape and the 502 the UI already renders).
- **Delete**: validate → list bindings → `gig preset rm name` → unset every bound workspace, group and tab option. Same partial-write reporting.
- The machine default is gig's: `mv` repoints and `rm` clears `config.yaml` itself; hexokit passes gig's warning through.

### 5. Frontend: tab-level preset UI (same experience as groups)

- **Tab flyout card** (`components/sidebar/window-row.tsx` → `row-flyout-card.tsx`): add the always-present `AgentPresetLine` (`agent preset: <name> · <source>`) and the `AgentPresetActionRow` (`Agent preset…`, placed after `Change color…`), reusing `components/sidebar/agent-preset-card.tsx`; plus `AgentPresetClearRow` when the tab has its own preset. The row opens the shared `AnchoredAgentPresetChooser` anchored at the tab row (close-then-open, as group/workspace rows do).
- **Inherit ladder for a tab**: `tab (@rk_win_agent_preset) > group (@rk_ses_agent_preset) > workspace (@rk_srv_agent_preset) > machine default (gig's config.yaml default) > gig's built-in (claude)`. Extend the pure `resolveAgentPreset` / `buildAgentPresetChoices` (`lib/agent-presets.ts`) with a `group` rung so the tab chooser's `inherit` entry reads `uses <name> (group|workspace|machine default)`; source labels gain `tab`. The machine default now comes from gig's list (`default: true` row) via the machine preset hook (`hooks/use-machine-agent-presets.ts`, `use-machine-agent-preset-info.ts`) instead of fab's `agent.preset`.
- **Chooser entries** stay `inherit`, the presets, `none` (the H1 meaning: `none` resolves to gig's built-in `claude` in the hook). List source for a tab is the group's repo-scoped list (`loadGroupAgentPresets(server, session)`), as for its group.
- **Picking** POSTs `POST /api/windows/{windowId}/agent-preset?server=<s>` (`null` for inherit = clear, `"none"`, or the name) and toasts on error.
- **Tab row marker**: the tab row shows `AgentPresetMarker` (the small neutral chip) with the tab's own preset name, only when the tab has its own (`window.agentPreset` non-empty), as group rows do.
- **Palette** (Constitution V): `Tab: Set Agent Preset…` (sub-step lists the presets + `none`) and `Tab: Clear Agent Preset` (only when the current tab has its own), built by extending `buildAgentPresetActions` (`lib/palette/agent-preset.ts`) with a tab scope and composed where the group/workspace actions are (`app.tsx` `agentPresetActions`). They act on the current tab.
- **gig missing** (the choosers hide): the card line, the `Agent preset…` row, the clear row, the markers' chooser access and all `Group:`/`Workspace:`/`Tab:` agent-preset palette actions hide when gig is not installed (the machine preset list is undefined / `installed: false`). The group/workspace surfaces already hide when the list is undefined; make sure the source of "undefined" is now gig's list, not fab's.

### 6. Backend: shrink `internal/fabsysconfig` to dispatch

`fabsysconfig` keeps only what the Dispatch section needs: `dispatch.mode`, `dispatch.column_width`, `dispatch.min_cols`, `dispatch.min_rows`, `dispatch.reap_done` read via `fab config show --origin --json` / `explain --json` and written via `fab config set|unset … --system`. Remove: `agent.preset`, `agent.session`, `agent.workers`, `agent.profiles.*`, `agent_presets.*`, the `clis`/`providers` tool table probing, `fab agent models --json` discovery, `fab agent presets --json`, `ResolvePreset` (`fab agent <role> --preset … -o yaml`), the leftovers move/clear, the duplicate/rename/delete operations (`presets.go` — delete the file), `Roles`, `effortCapable`, `toolDefaults`, `modelSuggestions`, and the `FAB_AGENT_PRESET` env-provenance handling. Keep `ErrNotInstalled`, the `Runner` seam, `ValidationError`/`CommandError`, the write mutex and the `--system` `Dir=$HOME` posture. The frontend `FabConfigDocument` type shrinks to match. The wire document keeps `installed`, `system_path`, the dispatch `fields`, and `warnings`.

### 7. Spawn dialog — the plan's open decision

Plan § Open decisions, row H2: "Whether a tab's preset is shown in the spawn dialog as the pick's default." **Answer (asked at intake): no.** The spawn dialog is unchanged: its default stays `inherit` (group → workspace → machine default). A tab's own preset is a one-off for that tab and does not propagate to new tabs opened from it; a new tab is a new scope. The dialog does not read the current tab's `@rk_win_agent_preset`.

### 8. Tests first, separately committed (plan Rule 5)

All failing tests are written and committed **first**, in a commit whose message starts with `test:`; the implementation follows in later commits. Minimum set — the Brief's "Behavior to test":

- **Each Settings action issues the right gig command and re-reads**: Go tests over a fake `gig` on `PATH` (`testutil.WriteStub`, recording argv, stdin and cwd; `$HOME` at a temp dir) for list, show, put (stdin JSON is the whole preset), duplicate (`cp` then `put`), rename (`mv`), delete (`rm`), use and use `--clear`, role ls, clis, models, and `who … --preset` per role; each handler's response is a fresh list read after the write.
- **A refused write shows gig's message and changes nothing**: gig exit 1 + error envelope → HTTP 400 with `error.message` verbatim; after a refused `mv`/`rm`, no tmux option is touched (assert the fake tmux ops recorded no set/unset). Frontend: the editor/form shows the message inline and the panel re-reads.
- **The tab chooser's set, inherit and clear**: the window route sets/clears `@rk_win_agent_preset` (charset, membership, `none`, `null` clears without calling gig); frontend tests that the tab card line, the `Agent preset…` row, the chooser's `inherit` description (group > workspace > machine default) and the clear row behave; the palette tab actions.
- **Rename and delete with a tab, a group and a workspace using the preset**: all three bindings repointed (rename) or cleared (delete); a binding-listing failure aborts before gig is called; a tmux failure mid-repoint reports landed/failed.
- **The gig-missing states**: `GET /api/gig/presets` → `{"installed": false}`; the Agents tab shows the install line and still renders Dispatch; the sidebar card lines, `Agent preset…` rows and agent-preset palette actions hide.
- Removal checks: no remaining reference to `agent_presets`, `agent.preset`, `agent.session`, `agent.workers`, `agent.profiles`, `fab agent presets`, `fab agent models` or `leftovers` in `internal/fabsysconfig`, `api/fab_config.go` or the Settings frontend.

Go tests never touch the real `~/.config/gig/`, `~/.fab-kit/` or a live hexokit (plan Rule 6). Every new or modified Playwright `test()` carries the Constitution's **Proves:/Steps:** intent comment.

### 9. Docs and evidence (plan Rules 7 and 9, Constitution § PR Evidence)

- Update `app/backend/cmd/rk/skill/` / `docs/site/` and `README.md` wherever they describe Settings > Agents editing fab's config, the leftover box, or preset choosers only for groups/workspaces; run the repo's skill-sync recipe if one exists. No help-dump change is expected (no CLI change) — verify.
- **PR evidence**: Playwright e2e of Settings > Agents (list, edit a role, refused write message, rename/delete with bindings) and of the tab chooser (set, inherit, clear, palette), against the throwaway rig with a **fake gig** on the rig's `PATH` (never the real `~/.config/gig/`). `just demo` before/after recordings on **desktop and mobile** for (a) the Agents tab and (b) the tab chooser. The PR body lists scenarios and anything unverified.

## Affected Memory

- `run-kit/configuration`: (modify) replace "fab-kit System Config" agent/preset content with gig: Settings reads/writes presets, the machine default, roles, CLIs and models only through gig's CLI; fab's config is surfaced for `dispatch.*` only; leftovers, loose values and fab preset operations removed; Design Decisions updated.
- `run-kit/ui/dialogs-and-state`: (modify) the Agents tab (gig sections, gig-missing state, extends field, gig role rows, no leftovers, Dispatch still fab), and the Agent-Preset Chooser's tab scope and inherit ladder.
- `run-kit/ui/sidebar`: (modify) tab flyout card preset line/row/clear row, tab row marker, inheritance ladder with the tab rung, gig as the list source.
- `run-kit/ui/keyboard-and-palette`: (modify) `Tab: Set Agent Preset…` / `Tab: Clear Agent Preset`; Settings preset actions now gig-backed and hidden without gig.
- `run-kit/api-and-sockets`: (modify) new `/api/gig/*` routes and `POST /api/windows/{windowId}/agent-preset`; removed `/api/fab-config/presets/*` and `/leftovers/*`; `/api/fab-config` reduced to dispatch.
- `run-kit/architecture/backend-packages`: (modify) the new gig settings package (or riff/gig.go extension); `fabsysconfig` reduced to dispatch.
- `run-kit/rk-riff`: (modify) Agent Presets § — the tab rung is user-settable after spawn; rename/delete repoint tab options.

## Impact

- **Backend Go**: new gig settings package (or `internal/riff/gig.go`), `api/` (new `gig_presets.go` or similar, `agent_preset.go` window route, `fab_config.go` reduced, `router.go`), `internal/fabsysconfig` (large removal, `presets.go` deleted), `internal/tmux` (window preset unset helper if missing; listing windows per server for bindings).
- **Frontend**: `components/settings-agents-panel.tsx`, `settings-agent-presets.tsx`, `settings-agent-preset-editor.tsx`, `settings-agent-preset-forms.tsx`, `settings-agent-roles.tsx`, `settings-agents-shared.tsx`, delete `settings-agent-leftovers.tsx`; `lib/agent-presets.ts`, `lib/agent-presets-editor.ts`, `lib/palette/agent-preset.ts`, `lib/palette/agent-presets-settings.ts`; `hooks/use-machine-agent-presets.ts`, `use-machine-agent-preset-info.ts`, `use-agent-preset-list.ts`; `components/sidebar/window-row.tsx`, `row-flyout-card.tsx`, `agent-preset-card.tsx`, `agent-preset-chooser.tsx`; `api/client.ts`; `app.tsx`; and their tests; e2e specs and a demo spec.
- **External dependency**: `gig` on `PATH` (optional; every gig surface degrades to the "not installed" state). `fab` (optional; only Dispatch).
- **Not touched**: fab-kit and gig repos; the spawn path and the context hook (H1); `dispatch.*` semantics. Nothing installs, restarts or edits real user config (plan Rule 10).

## Open Questions

- Does `gig preset put` accept registered (non-shipped) role keys? Its help says "roles must be shipped roles", while the plan says registered roles count for preset validation (G4). Apply verifies against the installed gig with a temp `$HOME`; if gig refuses registered roles, the editor still lists them (from `role ls`) and shows gig's refusal inline.
- Does the e2e rig already put a fake `gig` on `PATH` (H1 may have added one for the spawn dialog)? If not, add one under the rig's scripts so no e2e run reads the developer's real `~/.config/gig/`.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Scope is the H2 Brief only; F2 (fab-kit key removal, `fab dispatch resolve`) is out; base branch is H1's `261202-lous-hexokit-asks-gig` | User instruction plus the plan's step table; H1 has since merged, so the base branch is `main` | S:95 R:85 A:95 D:95 |
| 2 | Certain | Settings reads/writes presets only through gig's CLI: `use`/`use --clear`, `ls --json`, `put` (whole preset, stdin JSON), `cp`, `mv`, `rm`; "what applies" from `gig who <role> --preset <name> --json`; models from `gig models --json`; Dispatch stays on `fab config` | Stated verbatim in the H2 Brief | S:95 R:75 A:95 D:95 |
| 3 | Certain | Spawn dialog unchanged: default stays `inherit`; a tab's own preset is not preselected or offered for new tabs | Asked — user chose "No, keep inherit" (plan open decision H2) | S:95 R:80 A:90 D:95 |
| 4 | Certain | Remove the Leftover settings box and every read/write of fab's `agent.*`, `agent_presets`, `clis`; shrink `fabsysconfig` to `dispatch.*` | Brief: "Remove the leftover-settings box and every read or write of fab's agent.*, agent_presets and clis" | S:95 R:70 A:90 D:90 |
| 5 | Certain | Rename/delete repoint/clear tab (`@rk_win_agent_preset`), group and workspace options; gig itself repoints/clears its `config.yaml` default | Brief line; gig's mv/rm behavior verified at intake | S:90 R:75 A:90 D:90 |
| 6 | Certain | gig missing: Agents tab shows "not installed" with `shll install gig`; all preset choosers, card lines, rows and palette actions hide; Dispatch still renders when fab is installed | Brief: "The Agents tab says gig is not installed and how to install it; the choosers hide" | S:85 R:85 A:85 D:80 |
| 7 | Certain | Tab-level UI mirrors groups: always-present card line, `Agent preset…` row, the shared chooser with `inherit` → group → workspace → machine default, set/clear palette actions, row marker when the tab has its own | Brief describes it explicitly | S:90 R:80 A:85 D:85 |
| 8 | Certain | Tests first in a separate `test:` commit; fake `gig` on `PATH`; temp `$HOME`; Playwright + `just demo` before/after on desktop and mobile | Plan Rules 5, 6, 9 and Constitution § PR Evidence | S:95 R:70 A:95 D:95 |
| 9 | Confident | Every editor field change is one whole-preset `gig preset put` built from the current `show` definition; no field-level `gig preset set` | Plan Decisions: "Whole-preset writes for tools (gig preset put), field edits for people" | S:80 R:80 A:85 D:75 |
| 10 | Confident | gig is run with `Dir=$HOME` and `TMUX`/`TMUX_PANE` stripped, so Settings shows the machine-wide view and the context hook never answers for the daemon's pane | Mirrors fabsysconfig's `Dir=$HOME` posture and H1's `gigEnv()` | S:60 R:85 A:80 D:75 |
| 11 | Confident | gig exit 1 → HTTP 400 with gig's message verbatim and no follow-on tmux writes; exit 2 → 500; timeout/bad JSON/schema≠1 → 502 | Brief: "a refused write shows gig's message and changes nothing"; gig's exit-code contract | S:65 R:85 A:80 D:70 |
| 12 | Confident | New API surface under `/api/gig/*` plus `POST /api/windows/{windowId}/agent-preset`; remove `/api/fab-config/presets/*` and `/leftovers/*`; keep `/api/fab-config` for dispatch | Constitution IX (POST for writes); mirrors the session/server preset routes; route names are internal | S:55 R:80 A:75 D:60 |
| 13 | Confident | The editor gains an **Extends** select (other presets + none); the old Session CLI / Worker CLI depth knobs go | gig presets have `description`, `extends`, `roles`; depth knobs were fab's `agent.session`/`agent.workers` | S:55 R:85 A:75 D:65 |
| 14 | Confident | Role table rows = `gig role ls` (shipped then registered); CLI options = `gig clis`; effort options = model's `efforts`, else CLI's `can.effort`, disabled when the CLI lists none; drop fab's `tool-default` model option | Brief: "shows the four roles plus any registered ones"; gig has no reserved tool-default value | S:65 R:80 A:80 D:70 |
| 15 | Confident | Drop the last-field guard (gig allows empty presets) but keep requiring a description on New/Duplicate | The guard existed because fab deleted a preset whose last leaf was unset; the description is what pickers show | S:50 R:85 A:70 D:65 |
| 16 | Confident | Keep the chooser's `none` entry with H1's meaning (resolves to gig's built-in `claude`) | H1 decided `none` → `claude`; H2 reuses "the same chooser" | S:55 R:85 A:70 D:60 |
| 17 | Tentative | New creates a preset holding only the description (no `extends` seeded) | Least surprising; the user sets Extends and roles in the editor next | S:35 R:90 A:55 D:50 |
| 18 | Confident | Gig settings client lives in a new backend package sharing one exec runner with `riff/gig.go` | Avoids a second gig exec copy; package boundary is internal and easy to change | S:40 R:90 A:70 D:60 |

18 assumptions (9 certain, 8 confident, 1 tentative, 0 unresolved).
