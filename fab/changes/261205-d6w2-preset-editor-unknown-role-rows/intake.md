# Intake: Preset Editor Shows and Repairs Roles gig No Longer Knows

**Change**: 261205-d6w2-preset-editor-unknown-role-rows
**Created**: 2026-12-05

## Origin

Dispatched by `/fab-proceed` (promptless, defer-and-surface) with a description synthesized from a conversation in which the bug was reproduced and the fix was decided.

User request, verbatim:

> Check this error - happened after the "quick" -> "fast" migration. And send PR to fix

The attached screenshot showed Settings > Agents > Presets, editing the user preset `opus-codex-kimi`. Under the `fast` role row's model cell the red error read:

```
roles.quick: "quick" is not a known role (known: session, orchestrator, worker, review, fast)
```

**Background.** PR #1256 (commit `feb2c74c`, change `261204-0wut-rename-gig-role-quick-fast`) renamed gig's shipped role `quick` to `fast` as a hard rename with no alias and no migration. Its intake's persisted-state audit noted that gig-owned user preset files may still key `roles: {quick: …}` and called handling them "the gig companion PR's concern, not hexokit's". gig did not migrate them.

**Decisions settled in the conversation (not open for reinterpretation):**

1. The fix is **generic, not `quick`-specific**. No hard-coded `quick` → `fast` mapping, alias or migration code anywhere in product code.
2. The role table gains, after the rows for known roles, **one row for every role key the preset's own `roles` saves that the role list (`gig role ls`) does not contain** ("unknown role" rows). This also covers a tool-registered role (`gig role add`) that is later unregistered.
3. An unknown-role row shows the role name and its saved CLI, model and effort as **plain text** (not editable selects), plus a short plain-language note that gig does not know this role and refuses every change to the preset (rename and duplicate included) until the row is moved or removed.
4. Two actions, both keyboard reachable, both resulting in a single whole-preset `put` through the editor's existing guarded write: **Remove** (the body without that role key) and **Move to <known role>** (the body without that key and with its saved settings placed on the chosen role, replacing whatever that role had of its own). gig still validates the result.
5. A gig refusal whose `field` names an unknown role (`roles.<name>` or `roles.<name>.<setting>`) is shown **on that unknown-role row**, not on the row that sent the write.
6. Read-only presets (shipped / repo) show the unknown-role row and its note with **no actions**.
7. The row is **visible on load**, before any save is attempted.
8. The deliverable is a PR prepared for review. Never merge.

**Alternatives rejected in the conversation:**

- *Silently dropping unknown role keys from the body on every write*: loses the user's saved settings without them seeing it.
- *A hard-coded `quick` → `fast` migration or alias in hexokit*: ruled out by the rename change's "no transition code" rule, and it would not cover unregistered tool roles.
- *Fixing it only in gig*: gig is a separate repo and out of scope here; hexokit can repair fully through `put`.
- *Editing the user's preset files directly*: they are user data outside this repo, and Constitution III forbids parsing or rewriting gig's files.

## Why

**Problem.** A user preset whose file still holds a role key that gig no longer lists cannot be edited at all in Settings > Agents. Every change (description, extends, any role field) is refused, and so are Rename and Duplicate. The refusal text names a role the editor does not show, and it appears under whichever row sent the write, so the user sees an error about `quick` under `fast` with nothing on screen called `quick`.

**Diagnosis (verified in the originating session against gig v0.5.1 in a throwaway HOME; do not redo):**

- The user's preset files (`~/.config/gig/presets/*.yaml`) still contain a `roles.quick` block, for example `quick: {cli: kimi, model: openrouter/moonshotai/kimi-k3.1-pro}`.
- `gig preset show <name> --json` succeeds with `warnings: []`. Its `roles` map includes the `quick` key. Its `applies` and `options` maps cover only known roles (session, orchestrator, worker, review, fast). gig ignores the stale key when resolving, so `fast` silently falls back (to codex / gpt-5.6-luna / low in the user's preset) instead of the Kimi settings saved under `quick`.
- Every gig write to a preset whose file holds an unknown role key is refused with exit 1 and this error envelope:

  ```json
  {"code":"operational","message":"roles.quick: \"quick\" is not a known role (known: session, orchestrator, worker, review, fast)","field":"roles.quick"}
  ```

  This applies to `gig preset put` with a body that still includes the key, `gig preset set <p> fast.cli kimi`, `gig preset unset <p> quick.cli`, `gig preset cp`, and `gig preset mv`.
- `gig preset put <name>` with a body that **omits** the unknown key **succeeds** and rewrites the file without it. So hexokit can repair such a preset through the existing put path. No gig change is needed.

**Why the editor is stuck (verified in code at intake):**

- `presetBody(def)` in `app/frontend/src/lib/agent-presets-editor.ts` copies **all** of `def.roles` through `nonEmptyRoles`, including keys gig does not list as roles. Every `with*` helper edits that body, and every edit is one whole-preset `put`.
- `roleRows(roles, def)` renders rows only for the roles from `gig role ls`. So the stale key is invisible and is re-sent on every write.
- `editorField(field, roles)` maps a refusal's `field` to a visible editor field only for listed roles. `roles.quick` matches none, so `guardedWrite` in `settings-agent-preset-editor.tsx` falls back to the sending field. A role row's sending field is `roles.<row>`, which renders in that row's error slot under Model. That is why the message appears under `fast`.

**Consequence of not fixing.** Any user with a preset saved before the rename cannot edit, rename or duplicate it from the UI, gets a misleading error, and silently runs the `fast` role on fallback settings. The same trap exists for any tool role that is registered, used in a preset, and later unregistered.

**Why this approach.** The preset document gig returns already carries everything needed: the saved key and its values. Showing the key and offering a repair that goes through `gig preset put` keeps gig as the only validator and the only writer (Constitution III), keeps the user's saved settings visible until the user decides what happens to them, and needs no knowledge of which role was renamed to what.

## What Changes

### 0. Facts verified at intake (the plan can rely on these)

1. **No backend change is expected.** `normalizeBody` in `app/backend/internal/gigsettings/validate.go` checks each role key only against the identifier shape (`validate.ValidateRole` → `ValidateIdentifier`), validates cli/model/effort values, and drops roles that set nothing. It has no known-role list, so a body that omits a role passes through unchanged and a body that keeps `quick` reaches gig, which refuses it. `Client.Put` (`client.go`) marshals the normalized body to stdin for `gig preset put <name> --json`. `app/backend/api/gig_presets.go` returns a gig refusal as HTTP 400 `{"error": <message>, "field": <field>}`. `Definition.Roles` is a `map[string]RoleSetting`, so `show` carries unknown keys to the SPA. If the plan finds any backend behavior that contradicts this, it records the finding instead of working around it in the frontend.
2. **The e2e stub already carries unknown keys on read.** `stubGig` in `app/frontend/tests/e2e/_gig-stub.ts` seeds `userPresets` without validation, `presetDocument` returns `roles: structuredClone(preset.roles ?? {})`, and `applies`/`options` cover only the stub's role list. Its `validate` already refuses a put naming a role outside the list, with the wrong wording (`roles.<role>: unknown role`). Its duplicate and rename branches do not refuse.
3. **An existing component test pins the fallback that must stay.** `settings-agent-presets.test.tsx` has `it.each(["name", "roles.ghost.effort"])("shows a refusal for %s on the sending role")`. `ghost` is neither a listed role nor a key of the fixture's own `roles`, so it keeps falling back to the sending row after this change.
4. **Row-level controls are not palette actions today.** `app/frontend/src/lib/palette/agent-presets-settings.ts` registers the preset-level places and operations (`Settings: Agent presets`, `New agent preset…`, `Edit agent preset…`, `Duplicate…`, `Rename…`, `Delete…`, `Refresh agent models`). The editor's per-row controls (the CLI, model and effort selects, the per-row `Reset <role>` link, Description, Extends) have no palette entries. They are reached with the keyboard through `Settings: Edit agent preset…` and then Tab.
5. **Refinement to settled decision 4, found at intake.** gig validates the whole document, so with two or more unknown role keys in one preset no single-row write can succeed: a put that resolves row A still carries row B and is refused, and the reverse. Immediate per-row actions would deadlock. See § 3 for how the actions are shaped to avoid this.

### 1. Pure rules — `app/frontend/src/lib/agent-presets-editor.ts`

Add the rules below. Names are proposed; the plan may refine them. Every new closed set or sentinel gets a named constant (no magic strings).

```ts
/** A role the preset saves that gig's role list lacks: its saved values, null when unset. */
export type UnknownRoleRow = { role: string; cli: string | null; model: string | null; effort: string | null };

/** The preset's own saved roles that the role list does not contain, in the
 *  document's key order. A key with no non-empty field is not listed: the
 *  body never re-sends it. */
export function unknownRoleRows(roles: readonly GigRole[], def: GigPresetDefinition | undefined): UnknownRoleRow[];

export type UnknownRoleResolution = { action: "remove" } | { action: "move"; to: string };

/** The body with each resolved unknown role dropped and each moved role's saved
 *  settings placed on its target, replacing the target's own. Never mutates its input. */
export function withUnknownRolesResolved(
  body: GigPresetBody,
  resolutions: Readonly<Record<string, UnknownRoleResolution>>,
): GigPresetBody;
```

Rules:

- `unknownRoleRows` reads the same non-empty view of `def.roles` that `presetBody` sends (`nonEmptyRoles`), so "has a row" and "is re-sent on every write" are the same set. It returns `[]` when `def` is `undefined`.
- Only the preset's **own** `roles` count. A stale key in a parent preset (via `extends`) is that parent's row, in the parent's editor.
- **Move replaces wholesale.** `roles[to]` becomes exactly the unknown role's saved settings. It is not a per-field merge. Reason: a merge can leave an effort from the target's old CLI next to the moved CLI, which gig then refuses (Kimi offers no effort). The user also decided "replacing whatever that role had of its own".
- `withUnknownRolesResolved` leaves `description`, `extends` and every other role untouched, and drops the `roles` key when nothing remains (same shape rules as `withoutRole`).
- `presetBody` is **not** changed: it keeps copying unknown keys, because every other edit must keep sending them (silently dropping them is a rejected alternative).

Worked example. The reported preset, as gig reports it (only the `quick` line is verbatim from the diagnosis; the rest is illustrative):

```json
{
  "description": "Opus session, Codex workers, Kimi for small work",
  "roles": {
    "session": { "cli": "claude", "model": "opus" },
    "worker": { "cli": "codex" },
    "quick": { "cli": "kimi", "model": "openrouter/moonshotai/kimi-k3.1-pro" }
  }
}
```

`unknownRoleRows` → `[{ role: "quick", cli: "kimi", model: "openrouter/moonshotai/kimi-k3.1-pro", effort: null }]`.

Body sent for **Move to fast** (`{ quick: { action: "move", to: "fast" } }`):

```json
{
  "description": "Opus session, Codex workers, Kimi for small work",
  "roles": {
    "session": { "cli": "claude", "model": "opus" },
    "worker": { "cli": "codex" },
    "fast": { "cli": "kimi", "model": "openrouter/moonshotai/kimi-k3.1-pro" }
  }
}
```

Body sent for **Remove** (`{ quick: { action: "remove" } }`): the same without the `fast` entry and without `quick`.

**`editorField`** changes so that the preset's unknown role keys count as visible fields. Proposed: it takes the role names that have a row instead of `GigRole[]`:

```ts
export function editorField(field: string | undefined, roleNames: readonly string[]): string | undefined;
```

The caller passes the listed role names plus `unknownRoleRows(roles, definition).map((r) => r.role)`. `roles.<name>` and `roles.<name>.<cli|model|effort>` resolve for any name in that list. A role that is neither listed nor saved in the open document still resolves to `undefined`, so the sending control keeps the error (fact 0.3).

### 2. Role table — `app/frontend/src/components/settings-agent-roles.tsx`

`RoleTable` renders, after the known-role rows and inside the same `<table>`, one row per `UnknownRoleRow`.

- **Row** (`data-testid="unknown-role-row-<role>"`): the role name followed by ` (unknown)` (the wording the editor already uses for an unlisted Extends parent and an unlisted machine default), then the saved CLI, model and effort as plain text under their columns. An unset value shows the muted dash the table already uses for "no effort", with an accessible "not set" name. There are **no** CLI, model or effort selects on this row and no `Reset <role>` link.
- **Note** (`data-testid="unknown-roles-note"`), rendered once after the last unknown row, in plain language. Proposed copy, each a named constant:
  - Editable preset: `gig does not know the roles marked (unknown), so their settings are ignored. gig refuses every change to this preset, rename and duplicate included, until each one is moved to a known role or removed. Choose what to do with each, then Apply.`
  - Read-only preset: `gig does not know the roles marked (unknown), so their settings are ignored.`

  The plan may tune the wording but keeps the three facts for an editable preset: the settings are ignored, gig refuses every change including rename and duplicate, and how to repair it.
- **Error slot**: each unknown-role row shows `errorAt` for `roles.<role>` and for `roles.<role>.cli`, `.model` and `.effort` (one slot; the row has no per-cell controls). It uses the existing `TextSettingError` (`role="alert"`).
- **Phone width**: the wrapper `role-table-wrap` keeps owning horizontal scroll and the page never scrolls sideways. The role name, the note, the per-row action control and Apply must be readable and reachable at 375 px without scrolling the table sideways (for example by keeping them in the first column or in a full-width cell whose content is left-aligned and width-capped so it wraps inside the viewport).
- **Empty case**: with no unknown rows the table renders exactly as today. No note, no Apply, no extra rows.

`RoleTable` needs to tell "read-only" apart from "busy" for these rows (today it receives one `disabled` flag that is `!definition || readOnly || writing`). Pass what is needed (for example a `readOnly` prop) so that actions are **absent** on a read-only preset and **disabled** while a write is in flight.

### 3. The two actions: choose per row, then one Apply

The two decided actions keep their decided meaning. Their controls are shaped as "choose per row, then Apply" so that a preset with several unknown roles can be repaired at all (fact 0.5) and so that a keyboard user cannot trigger a replace by arrowing through a closed native select (a closed `<select>` commits on each arrow key in Chromium on Linux and Windows, and Move overwrites the target role's settings).
<!-- assumed: choose-then-Apply control shape — immediate per-row actions deadlock when a preset has two or more unknown role keys because gig validates the whole document; one uniform shape was chosen over an immediate shape for one row plus a staged shape for several -->

- Each unknown-role row of an editable preset has one native `<select>` (`aria-label="What to do with <role>"`). Its options, in order: `Choose…` (no choice; the initial value), `Remove`, then `Move to <role>` for each known role in gig's order.
  - A known role that already has settings of its own reads `Move to <role> (replaces its settings)`.
  - A target already chosen by another unknown row is disabled in the other rows' selects, so two rows never target the same role. (`withUnknownRolesResolved` is still deterministic if it happens: the later row in document order wins.)
  - Choosing an option changes local state only. **Nothing is written.**
- One button, **Apply**, sits with the note after the last unknown row. It is disabled until every unknown row has a choice, and while a write is in flight.
- Apply sends **one** whole-preset `put` through the editor's existing `guardedWrite`: `withUnknownRolesResolved(body, choices)`. With one unknown row this is exactly the decided Remove or Move-to write.
- On success the reply's definition replaces the editor document as usual, the unknown rows disappear, and a moved-to role shows its new values in its normal editable row.
- On refusal nothing changes, the choices stay, and the message is placed by § 4. A refusal that names no visible field shows beside Apply (Apply passes its own named sending-field constant to `guardedWrite`).
- **Focus after a successful Apply**: the rows and the button unmount, so focus must not be left on `document.body`. Move it to the CLI select of the first role that received settings, or, when every row was removed, to the CLI select of the last known-role row. Controls are disabled while the write is in flight, so set focus after they are enabled again (the editor already does this for the Rename and Duplicate triggers with a ref and a layout effect keyed on `locked`).
- While unknown rows exist, **every other control stays enabled** (Description, Extends, the known-role selects, Reset links, Rename, Duplicate, Delete). gig remains the only judge of what it accepts; the editor does not mirror gig's rule by locking the form. A refused edit lands on the unknown-role row per § 4. Rename and Duplicate refusals keep showing in the header name form as they do today.

### 4. Refusal routing — `app/frontend/src/components/settings-agent-preset-editor.tsx`

`guardedWrite` resolves the refusal field with the widened `editorField` (§ 1): listed role names plus the open document's unknown role names.

| Refusal `field` | Where the message shows |
|---|---|
| `description`, `extends` | that field (unchanged) |
| `roles.<listed>` / `roles.<listed>.<setting>` | that role's row / cell (unchanged) |
| `roles.<unknown saved>` / `roles.<unknown saved>.<setting>` | **that unknown-role row** (new) |
| missing, `name`, or a role neither listed nor saved | the sending control (unchanged) |

So in the reported case, changing `fast CLI` while `quick` is still saved shows `roles.quick: "quick" is not a known role (known: …)` on the `quick (unknown)` row, and nothing under `fast`. A Move that gig refuses for the target (for example `roles.fast.effort`) shows on the target row's effort cell as usual. The message is gig's, verbatim, shown once, and cleared when the next write starts (unchanged rules).

The editor passes `unknownRoleRows(roles, definition)` to `RoleTable` beside `roleRows(roles, definition)`.

### 5. Read-only presets

A preset whose document says `editable: false` (shipped, repo) shows the unknown-role rows and the read-only note, with no select and no Apply. This matches every other control being disabled there. Duplicate stays available as today; if gig refuses the copy, its message shows in the Duplicate form as today.

### 6. Keyboard and the command palette (Constitution V)

- The select and Apply are native controls in the editor's tab order: reachable with Tab, operable with the keyboard, and Apply works with Enter and Space.
- **No new command-palette entries.** The decision follows how the existing row-level preset controls are treated (fact 0.4): the palette registers preset-level operations and places, and row-level controls of the open editor are form controls reached through `Settings: Edit agent preset…`. The unknown-role select and Apply are row-level controls of the same kind as the per-row `Reset <role>` link. A palette entry would also need a preset, a role and a target as arguments, which the palette's one-level sub-list does not model.

### 7. Backend — `app/backend/internal/gigsettings/`

No change (fact 0.1). No new route, no change to `/api/gig/presets/put`, no HexoKit-side list of known roles in Go.

### 8. Test doubles

- **`app/frontend/tests/e2e/_gig-stub.ts`** mirrors gig for unknown roles:
  - `validate` refuses a put whose body names a role outside the role list with gig's wording and field: `roles.<role>: "<role>" is not a known role (known: <the stub's roles joined by ", ">)`, `field: "roles.<role>"`.
  - `presets/duplicate` and `presets/rename` refuse with the same message and field (HTTP 400, nothing changed) when the source preset's stored `roles` hold a key outside the role list.
  - Seeding through `userPresets` keeps accepting such a key without validation (it models a file written before the role went away), and `presets/show` keeps returning it in `roles` and omitting it from `applies` and `options`.
  - The file-header comment gains these semantics.
- **`app/frontend/src/test-utils/gig-fixtures.ts`** gains one user preset row and definition whose `roles` hold a key outside `GIG_ROLES` (plus known roles), with `applies` and `options` covering only known roles, as gig reports it.
- Test data may use `quick` as the stale key where it documents the reported case. Product code contains no `quick` literal and no role-name mapping.

### 9. Tests

- **Unit — `app/frontend/src/lib/agent-presets-editor.test.ts`**
  - `unknownRoleRows`: lists saved keys outside the role list in document order with their values; excludes listed roles; excludes a key with no non-empty field; `[]` without a definition.
  - `withUnknownRolesResolved`: remove drops only that key; move drops the key and replaces the target's own settings wholesale; several resolutions apply in one body; description, extends and other roles are untouched; the `roles` key is dropped when empty; the input is never mutated.
  - `editorField`: resolves `roles.<unknown saved>` and each `roles.<unknown saved>.<setting>` when the name is passed; still `undefined` for a role that is neither listed nor passed.
- **Component — `app/frontend/src/components/settings-agent-presets.test.tsx`**
  - On load, before any write: the unknown row follows the known rows, shows the name with `(unknown)` and the saved values as text, has no CLI/model/effort selects, and the note is shown.
  - Read-only document with an unknown role: row and read-only note, no select, no Apply.
  - Apply is disabled until a choice is made. Remove → exactly one put whose body lacks the key and is otherwise unchanged; the row is gone after the reply.
  - Move → exactly one put with the key dropped and the target replaced; the target's row shows the moved values.
  - Two unknown rows: Apply stays disabled until both have a choice; one put resolves both; a target chosen by one row is disabled in the other.
  - A refusal with `field: "roles.<unknown>"` from an edit elsewhere (Description or a known role's select) shows on the unknown row and is the only alert; the existing "refusal for `roles.ghost.effort` on the sending role" test keeps passing.
  - A Move refused with a field naming the target shows on the target cell; the unknown row and the choice stay.
  - After a successful Apply, focus lands per § 3.
- **E2E — `app/frontend/tests/e2e/settings-agents.spec.ts`** (each `test()` carries the JSDoc **Proves:** / **Steps:** block; update the file-header comment if the shared setup description changes)
  - A preset seeded with a role key outside the role list: the unknown row and note are visible on load; an edit to a known role is refused with gig's message on the unknown row only and the stored preset is unchanged; choosing `Move to fast` and pressing Apply from the keyboard sends one put (asserted body: key gone, `fast` holds the saved settings); the row is gone; a following edit succeeds.
  - A Remove case and a read-only case may live in the same test or in a second one, at the plan's choice.
  - Run through `just test-e2e` / `just pw` only.

### 10. PR evidence and PR body (Constitution § PR Evidence)

- New demo spec `app/frontend/tests/demo/preset-unknown-role.demo.ts`, recorded with `just demo preset-unknown-role --before` on both projects (desktop 1280×800, mobile 375×812). The spec runs against the base app for the before pass, so it branches on `process.env.DEMO_VARIANT === "before"` the way `settings-agents-gig.demo.ts` does. It seeds a user preset shaped like the report (`quick: {cli: kimi, model: openrouter/moonshotai/kimi-k3.1-pro}` beside known roles).
  - **Before**: no row for `quick`; setting `fast CLI` shows gig's `roles.quick` refusal under `fast` (the reported bug).
  - **After**: the `quick (unknown)` row and note on load; the same edit shows the refusal on that row; choose `Move to fast`, Apply; `fast` shows the Kimi settings; a following edit succeeds.
- The PR body carries the Before / After recordings (attached with `gh pr edit --attach`, each video reference alone in its own paragraph), the scenarios and viewports exercised, the Playwright checks and their results, and anything unverified stated as such.
- The PR body notes, as a follow-up for the gig repo that this PR does not attempt: gig refuses `preset unset`, `set`, `cp` and `mv` on a preset because of the very key it rejects, so only a whole-preset `put` that omits the key can repair it.
- The PR body states that no hexokit code maps `quick` to `fast`; the repair is the user's choice per preset.
- Verification gates from `fab/project/code-quality.md`, run through `just` recipes. Go is unchanged, so the Go gates are expected to pass untouched.

### Non-goals

- Any change in the gig repo, and any direct read or write of `~/.config/gig/`.
- Migrating or rewriting the user's preset files automatically.
- Unknown keys in a parent preset reached through `extends`.
- Refreshing an already-open editor when a preset file changes outside the UI (the editor keeps the document it read; reopening the preset shows the new rows).
- Adding the `orchestrator` role to the e2e stub's role list, or any other stub drift unrelated to unknown roles.

## Affected Memory

- `run-kit/ui/dialogs-and-state`: (modify) § Settings storage scopes, Agents tab bullets. **Role table**: unknown-role rows after the known rows, plain-text values, the note, the per-row choice and the single Apply, read-only behavior, focus after Apply. **Refusals**: a refusal naming a role the document saves but gig does not list lands on that unknown-role row; the sending-control fallback now covers only a missing field, `name`, and roles neither listed nor saved. § Design Decisions: record that unknown saved roles are shown and repaired through one whole-preset put and are never dropped silently, with the rejected alternatives (silent drop, a hard-coded role mapping, locking the form, immediate per-row writes), and note Apply as the one explicit-commit control in an editor that otherwise saves each change as it is made.
- `run-kit/configuration`: (modify) § gig Agent Settings. Record gig's behavior for a preset whose file holds a role key outside `gig role ls`: `show` returns the key in `roles`, leaves it out of `applies` and `options` and warns about nothing; every write that keeps the key is refused (`put` with the key, `set`, `unset`, `cp`, `mv`) with `field: roles.<name>`; a `put` that omits the key succeeds and rewrites the file without it. No backend rule changes.

## Impact

- **Frontend source**: `app/frontend/src/lib/agent-presets-editor.ts` (new rules, `editorField` signature), `app/frontend/src/components/settings-agent-roles.tsx` (unknown rows, note, select, Apply), `app/frontend/src/components/settings-agent-preset-editor.tsx` (wiring, refusal routing, focus). `app/frontend/src/components/settings-agents-shared.tsx` only if a shared class or small control is reused.
- **Frontend tests**: `app/frontend/src/lib/agent-presets-editor.test.ts`, `app/frontend/src/components/settings-agent-presets.test.tsx`, `app/frontend/src/test-utils/gig-fixtures.ts`, `app/frontend/tests/e2e/_gig-stub.ts`, `app/frontend/tests/e2e/settings-agents.spec.ts`, new `app/frontend/tests/demo/preset-unknown-role.demo.ts`. Other specs and demos that use `stubGig` are affected only if they seed a role outside the stub's list (none found at intake).
- **Backend**: none expected (`app/backend/internal/gigsettings/`, `app/backend/api/gig_presets.go` read and verified, unchanged).
- **API / CLI surface**: none. No route, verb, flag or help text changes, so no toolkit-standards check is triggered.
- **External contract**: relies on gig accepting a `put` that omits a previously saved role key (verified on gig v0.5.1). The compatibility floor (gig v0.5.0 or newer for the preset editor) is unchanged.
- **User data**: the user's preset files change only when the user presses Apply, and only through gig.
- **Docs**: `docs/specs/` and `docs/site/` do not describe the role table at this level; no change.

## Open Questions

- Is "choose per row, then Apply" acceptable as the shape of the two decided actions? It was chosen at intake because immediate per-row writes cannot repair a preset with two or more unknown role keys. The alternative is an immediate write when there is one unknown row and a staged write only when there are several (two shapes for one control). Recorded as a Tentative assumption (#8); `/fab-clarify` can change it.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | The fix is generic: no `quick` → `fast` mapping, alias or migration in product code | Discussed — user decided; the rename change's "no transition code" rule; a mapping would not cover unregistered tool roles | S:95 R:80 A:90 D:95 |
| 2 | Certain | Repair goes only through the existing whole-preset put (`guardedWrite` → `POST /api/gig/presets/put` → `gig preset put`); gig's files are never parsed or rewritten and gig is not changed | Discussed — user decided; Constitution III; verified that a put omitting the key succeeds on gig v0.5.1 | S:95 R:85 A:95 D:95 |
| 3 | Certain | Unknown-role rows are the preset's own saved role keys missing from `gig role ls`, rendered after the known rows, visible on load, with saved CLI, model and effort as plain text | Discussed — user decided items 1, 2 and 6 of the fix | S:90 R:85 A:85 D:85 |
| 4 | Certain | Move places the unknown role's saved settings on the target and replaces the target's own settings wholesale (no per-field merge) | Discussed — user decided "replacing whatever that role had of its own"; a merge can pair a stale effort with the moved CLI and get refused | S:90 R:80 A:85 D:85 |
| 5 | Certain | A refusal naming a role the open document saves but gig does not list shows on that unknown-role row; a role neither listed nor saved keeps the sending-control fallback | Discussed — user decided; the existing `roles.ghost.effort` component test pins the remaining fallback | S:90 R:90 A:90 D:85 |
| 6 | Certain | Read-only presets show the unknown-role rows and a note with no actions | Discussed — user decided; consistent with every other control being disabled there | S:90 R:90 A:90 D:90 |
| 7 | Certain | No backend change: `normalizeBody` validates role keys by identifier shape only and passes a body that omits a role | Read `validate.go`, `client.go` and `api/gig_presets.go` at intake | S:80 R:85 A:90 D:85 |
| 8 | Tentative | The actions are "choose per row (Choose… / Remove / Move to <role>), then one Apply" that sends a single put resolving every unknown row | Not discussed. Immediate per-row writes deadlock with two or more unknown keys because gig validates the whole document; an explicit Apply also avoids a replace fired by arrowing a closed select. One uniform shape was preferred over two | S:25 R:60 A:55 D:40 |
| 9 | Confident | While unknown rows exist every other control, Rename, Duplicate and Delete stay enabled; a refused edit lands on the unknown-role row | The memory's design decision rejects HexoKit-side mirrors of gig's validation; the user's item 4 already defines where such a refusal shows | S:60 R:90 A:75 D:70 |
| 10 | Confident | No command-palette entries for the unknown-role select and Apply | Asked to judge by precedent: the per-row Reset link and the field selects are not palette actions; the palette registers preset-level operations and reaches rows through `Settings: Edit agent preset…` | S:65 R:90 A:75 D:75 |
| 11 | Confident | Note copy as proposed in § 2 (editable and read-only variants); the role cell reads `<role> (unknown)` | The user asked for a short plain-language note; `(unknown)` is the editor's existing word for an unlisted Extends parent and machine default | S:50 R:95 A:65 D:60 |
| 12 | Confident | A target that has its own settings reads `Move to <role> (replaces its settings)`; a target chosen by another unknown row is disabled | Keeps the overwrite visible before Apply, in line with rejecting silent loss of saved settings | S:40 R:90 A:65 D:60 |
| 13 | Confident | After a successful Apply focus moves to the first moved-to role's CLI select, else the last known-role row's CLI select | The rows unmount; the editor already restores focus for Rename and Duplicate with a ref and layout effect | S:35 R:90 A:60 D:50 |
| 14 | Certain | Tests at three levels (pure rules, component, e2e with Proves/Steps), a fixture with an out-of-list role, and the e2e stub refusing put, duplicate and rename with gig's wording | Discussed — required by the user; Constitution § Test Intent Comments; code-quality test rules | S:90 R:85 A:90 D:85 |
| 15 | Certain | PR carries before/after `just demo` recordings on desktop and mobile, the gig follow-up note, and is prepared for review, never merged | Discussed — user decided; Constitution § PR Evidence | S:95 R:80 A:90 D:90 |
| 16 | Confident | A new demo spec `preset-unknown-role.demo.ts` instead of extending `settings-agents-gig.demo.ts` | A focused before/after pair shows the reproduction and the repair; existing demos stay stable | S:55 R:95 A:75 D:70 |
| 17 | Confident | Test data may use `quick` as the stale key; product code has no `quick` literal | The reported case is the clearest reproduction; the generic rule applies to product code | S:55 R:95 A:70 D:65 |
| 18 | Certain | Affected memory is `run-kit/ui/dialogs-and-state` (role table, refusals, design decision) and `run-kit/configuration` (§ gig Agent Settings) | Located at intake: dialogs-and-state documents the role table, refusals and whole-preset writes; configuration documents gig's write contract | S:80 R:90 A:90 D:85 |
| 19 | Confident | Unknown rows live in the same table; the name, note, select and Apply are reachable at 375 px without sideways scroll of the table | The user decided "the role table gains rows"; the mobile recording must show the cause and the repair | S:50 R:90 A:65 D:55 |
| 20 | Confident | Only the preset's own `roles` are considered; a parent's stale key and an editor document gone stale after an outside edit are out of scope | `def.roles` is the preset's own map; the editor reads its document once per open by design | S:60 R:85 A:70 D:70 |
| 21 | Confident | An unknown key with no non-empty field gets no row | `presetBody` already drops it, so it is never re-sent and never causes a refusal | S:50 R:90 A:80 D:75 |
| 22 | Certain | Change type is `fix` | The user asked for a fix to a regression in observable behavior | S:85 R:95 A:90 D:90 |

22 assumptions (11 certain, 10 confident, 1 tentative, 0 unresolved).
