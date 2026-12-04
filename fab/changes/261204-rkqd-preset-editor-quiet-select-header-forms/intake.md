# Intake: Preset Editor — In-Place List Selection and In-Header Rename/Duplicate Forms

**Change**: 261204-rkqd-preset-editor-quiet-select-header-forms
**Created**: 2026-12-04

## Origin

> Settings → Agents preset editor: selecting a preset must not scroll/steal focus, and Rename/Duplicate forms move into the editor header.

Conversational, then dispatched promptless through `/fab-proceed` (`{questioning-mode} = promptless-defer`). The user recorded the Settings → Agents → Presets section and reported two problems, verbatim:

1. "While selecting different options in the gig section — the whole page scrolls"
2. "Calling the 'Apply' button of 'Rename' 'Rename' is not very intuitive. Also for 'Duplicate'. It gets confusing if you see the duplicate button twice."

The agent diagnosed (1) by reading the code and matching it against the recording frame by frame, and offered two options for (2): (a) relabel the submit buttons and disable the header trio while a form is open, or (b) move the forms into the editor header. **The user chose "the in-head forms"** (option b). Everything under "Decided" below is a user decision from that discussion, not a suggestion. Items the user did not explicitly confirm are called out as such and graded in `## Assumptions`.

This is follow-up work on the surface built by `261124-arq5-agent-preset-settings-editor`, `261203-3n73-settings-full-stage-deep-links` and `261204-gaym-preset-editor-new-contract` (merged as PR #1250). It amends that surface; it does not duplicate or reopen those changes.

## Why

**Problem 1 — picking a preset in the list scrolls the panel and steals focus (bug).** A click on a row in the "All presets" list is handled as if the user had just arrived at that preset from a deep link:

- `choose()` in `app/frontend/src/components/settings-agent-presets.tsx` (line 164) calls `onOpenAddress(agentPresetAddress(name))`. `onOpenAddress` is `openSettings` from `app/frontend/src/contexts/settings-dialog-context.tsx`, wired at `app/frontend/src/components/settings-dialog.tsx:649` → `settings-agents-panel.tsx` (props at lines 478 / 615, passed to `PresetsSection` at line 634). The address lives in the URL search param `?settings=` (`agents/preset/<name>`), so the click is indistinguishable from a deep-link arrival.
- Every address change re-runs the arrival effect in `app/frontend/src/hooks/use-settings-anchor.ts` (deps `[serialized, containerRef, arrival]`), which:
  - sets `panel.scrollTop = 0` (line 42);
  - waits for the `data-settings-anchor` target — the editor only publishes its anchor once the definition (or its read error) has loaded (`settings-agent-preset-editor.tsx` line 210, `arrivalAnchor`);
  - smooth-scrolls it with `scrollIntoView({ block: "center" })` (line 88);
  - focuses the target's first live control and installs a focus-keeper `MutationObserver` (lines 89–95) — that control is **Rename** for an editable preset and **Duplicate** for a shipped/read-only one;
  - adds the `rk-settings-anchor-flash` class for 600 ms (`FLASH_MS`).
- Observed result: the panel jumps to the top, then scrolls back, the editor flashes green, and focus leaves the list row for the editor's Rename/Duplicate button.
- Secondary cost (Constitution V, keyboard-first): browsing the listbox by keyboard is broken by the focus theft — arrows only move focus, and selecting a row (Enter/Space/click) moves focus out of the list, so the next arrow key does nothing in the list; and pressing Enter right after selecting a row activates the now-focused **Rename** button.

**Problem 2 — Rename and Duplicate show the same label twice and shift the layout.** Today:

- The editor header (`settings-agent-preset-editor.tsx` lines 213–233) shows `Editing **<name>**` + a source badge + **Rename / Duplicate / Delete** buttons.
- Clicking Rename or Duplicate opens the shared `NameForm` (`app/frontend/src/components/settings-agent-preset-forms.tsx`) as a bar ABOVE the whole list + editor grid (`settings-agent-presets.tsx` lines 237–265): `Rename <name> to [input] [Rename] [Cancel]` / `Duplicate <name> as [name] [description] [Duplicate] [Cancel]`.
- The submit button reuses the trigger's verb, and the header's Rename / Duplicate / Delete stay enabled and visible ~60 px below in the same button style — so the same label shows twice on screen. The bar also pushes the list and the editor down under the pointer. `+ New preset` is disabled while a form is open; the header trio is not.
- Delete is already different: its `DeleteConfirm` renders inside the editor pane through the `confirm` slot (`settings-agent-preset-editor.tsx` line 235).

**If we don't fix it:** every selection in the list costs a jump-to-top-and-back animation and a lost keyboard position, and the Rename/Duplicate flow keeps reading as "press Rename, then press Rename again" with the form far from its trigger.

**Why this approach:** the relabel-only alternative (Save / Create copy labels + disabling the header trio while a form is open) was offered and **rejected by the user** — it removes the duplicate label but keeps the layout shift and keeps the form far from its trigger. Moving the forms into the header replaces the trigger with the form, so the trigger is never on screen beside the form's submit button and nothing above the list moves. Precedent in this app: tab rename is already an inline edit on the heading itself (click the name → input, Enter commits, Escape cancels; `fab/project/context.md`, top-bar center heading).

## What Changes

Frontend only (`app/frontend/`). No Go/backend change and no HTTP API change is expected.

### Part 1 — Selecting a preset in the list is an in-place selection, not an arrival

**Decided behavior (user):**

- Selecting a preset from the "All presets" list (click, Enter or Space on a `role="option"` row) is an in-place selection:
  - no scroll reset (`panel.scrollTop` is left alone),
  - no `scrollIntoView`,
  - no `rk-settings-anchor-flash`,
  - focus stays on the clicked/activated list row (no focus move into the editor, no focus-keeper).
- The URL address **still updates** to the preset's address (`?settings=agents/preset/<name>`), with `replace` as today for in-place address changes, so reload and a copied link land on that preset — presets stay addressable.
- Real arrivals keep today's scroll + focus + flash, unchanged: a deep link / reload / Forward into the URL, the command palette's preset entries, another surface opening `agents/preset/<name>` (`spawn-agent-dialog.tsx:314`, `sidebar/agent-preset-chooser.tsx:175`, `sidebar/agent-preset-card.tsx:48`), and an explicit re-request of the place already showing (the `arrival` counter in `SettingsDialogContext`).

**Mechanism (agent's recommendation; the user did not object; exact API shape is an implementation choice):** the hook cannot tell a list click from a deep link by the URL alone, so `openSettings` gets a way to update the address *quietly* — an option only the preset list passes — which the anchor resolver honors. A workable shape:

```ts
// contexts/settings-dialog-context.tsx
openSettings: (address?: SettingsAddressInput, options?: { quiet?: boolean }) => void;
```

- Quiet + a different address while Settings is open → `updateSearch(next, /* replace */ true)` and remember that `next` was reached quietly.
- Quiet + the address already showing → a no-op. In particular it MUST NOT bump `arrival` (today a click on the already-selected row re-requests the same place and re-runs scroll + focus + flash).
- Any non-quiet `openSettings` clears the quiet marker — so "select `mine` in the list, then run `Settings: Edit agent preset… → mine` from the palette" is a real arrival (same address → `arrival` bump → scroll + focus + flash).
- The marker is in-memory only: reload, Back/Forward and a pasted link carry no marker and are arrivals.
- `useSettingsAnchor` skips the whole arrival for a quietly reached address: no `scrollTop` reset, no target resolution, no focus, no keeper, no flash. The previous arrival's cleanup still runs on the address change (it disconnects the pending-target observer, stops the focus-keeper and removes a flash in flight) — a quiet selection must not leave a stale keeper that later pulls focus back into the editor.
- Pitfall to design around: the quiet marker must not itself be a trigger of the resolver effect. If setting or clearing it re-ran the effect while the address is unchanged, that run would be a full arrival at the place already showing. Read it through a ref (or compare inside the effect) rather than adding it as a state dependency, and keep it a pure read (not consume-once) so a StrictMode effect replay does not turn the replay into an arrival.
- Plumbing: `SettingsDialogState` (and `INERT_SETTINGS_DIALOG`), `settings-dialog.tsx` (`useSettingsAnchor(address, overlayRef, arrival)` at line 435 and the `onOpenAddress={openSettings}` wiring at line 649), the `onOpenAddress` prop type in `settings-agents-panel.tsx` (lines 478, 615) and `settings-agent-presets.tsx` (line 123), and `PresetList`'s `onSelect` (line 271 — today it is `choose` directly).

**Only the list passes quiet.** `choose()` is also the completion path of New / Duplicate / Rename / Delete (`runAndChoose`), and `startAction` / `+ New preset` / Cancel-New call `onOpenAddress` too — those stay non-quiet (see the next subsection). So the list needs its own selection handler (e.g. `choose(name)` semantics — clear `pendingAction`, clear `writtenPreset` — plus the quiet address update) distinct from the completion path.

**List focus after selection.** `PresetList` already makes the selected row the roving tab stop (`tabStop = selected || presets[0]?.name`, `active` follows it), and the list is not remounted by a selection (rows are keyed by name; only `PresetEditor` is keyed by preset name and remounts). With the focus theft gone, a clicked row keeps DOM focus in Chromium. The selected row SHOULD own focus after a pointer selection on every engine (WebKit/Firefox on macOS do not focus a `<button>` on click), so the arrow keys continue from it — focus it explicitly if the engine did not. The keyboard model is otherwise unchanged: ArrowDown/ArrowUp move focus between rows and wrap; Enter / Space / click select. Selection does **not** follow focus.

**Selecting a row still closes an open form/confirm** (`setPendingAction(null)`; unit test "selecting an item closes an open name form and delete confirm") and, from the New form's place (`agents/presets/new`), still leaves that place for the preset's address.

**Applies at every width.** Below 720 px the grid is one column (list above editor). The decided behavior is applied uniformly: a tap on a row does not scroll the editor into view there either.

### Part 1b — Completion arrivals stop jumping to the top first (agent's proposal — not explicitly confirmed by the user)

Completion of Rename / Duplicate / New / Delete goes through `runAndChoose` → `choose()` → address change (Delete lands on `agents/presets`, the others on `agents/preset/<resulting name>`). Today that also jumps to the top and back. Proposal: **keep these as arrivals** (scroll the result into view, focus it, flash it — the user should see where the write landed) but **remove the unconditional `panel.scrollTop = 0`** that precedes the scroll-into-view when the arrival stays inside the tab already showing.

The literal proposal was "stop resetting `scrollTop` to 0 unless the active tab actually changed". Two existing behaviors constrain how that is implemented, and both MUST survive:

- A request for the **tab top** (an address with no section — e.g. clicking the active tab in the rail → `setActiveTab(tab)`) resets scroll to the top even within the same tab. Unit test today: `use-settings-anchor.test.tsx` "resets scroll once per arrival, including a move to the same tab's top".
- An **unknown place** falls back to the tab top (`docs/memory/run-kit/ui/dialogs-and-state.md` § Settings addresses and arrival: "unknown places fall back to the tab top"). The same unit test asserts a same-tab move to a missing section resets scroll to 0.

A rule that satisfies the goal and both constraints: reset to the top when the address has no anchor, when the tab changed (or Settings just opened), or when the anchored target is **not present yet** at arrival; when the tab is unchanged and the target is already in the panel, skip the reset and scroll the target into view from the current position. The completion cases all have their target present at arrival: the resulting editor mounts with `initialDefinition` seeded from the write reply (so `arrivalAnchor` is published on its first render), and after Delete the list carries the `agents/presets` anchor. This refinement lives in the shared hook, so it also removes the jump for other same-tab in-place arrivals whose target is already rendered (e.g. an in-place All-settings jump); focus and flash behavior of every arrival is unchanged.

### Part 2 — Rename and Duplicate forms open in the editor header

**Decided (user):**

- The Rename and Duplicate forms open **in the editor's header row** and **replace the three header buttons** (Rename / Duplicate / Delete) while open. The trigger is therefore never on screen next to the form's submit button, and nothing above the list shifts (no bar above the list + editor grid for these two actions).
- **Rename**: the name in `Editing **<name>**` becomes the input (prefilled with the current name and selected), with **Save** and **Cancel**. Existing rules are kept verbatim:
  - submitting the same name is a no-op close (`sameName`);
  - name validation through `presetNameError` (`Use letters, digits, - and _ only; no spaces.`, `"none" is reserved; it means no preset.`, `A preset named <name> already exists.`), nothing POSTed on a refusal;
  - the note `Used by <…>; they follow the new name.` when the preset is in use (`RENAME_IN_USE_NOTE`);
  - Enter submits; Escape closes only the form, not the dialog (`stopPropagation`);
  - one `renameGigPreset(from, to)` request; the renamed preset opens seeded from the write reply; a refused or partial rename shows gig's message inline in the form.
- **Duplicate**: `Duplicate <name> as [name]` with **Create copy** and **Cancel**. The name is prefilled `<name>-copy` (`-copy-2`, … while taken — `duplicateName`) and selected. **The description is no longer asked** — it is copied silently from the source preset; the copy lands selected with its description editable in the editor's Description row. Duplicate stays available on shipped/read-only presets (it is the only way to change one).
- **New preset** keeps its bar above the list (there is no editor to host it), keeps the **Create** verb and keeps its required description field. `+ New preset` stays disabled while any name form is open.
- **Delete** is unchanged: the header button opens `DeleteConfirm` in the pane body through the `confirm` slot.
- **Rejected alternative**: only relabel the submit buttons (Save / Create copy) and disable the header trio while a form is open — it removes the duplicate label but keeps the layout shift and the form far from its trigger.

**Header states (target):**

```
Rest:        Editing **night-shift**  [yours]                         [Rename] [Duplicate] [Delete]

Rename:      Editing [night-shift________]  [yours]                              [Save] [Cancel]
             Used by the machine default, group dev; they follow the new name.     ← only when in use
             <inline error, role="alert">                                          ← only on a refusal

Duplicate:   Duplicate **night-shift** as [night-shift-copy______]        [Create copy] [Cancel]
             <inline error, role="alert">                                          ← only on a refusal

Delete:      Editing **night-shift**  [yours]                         [Rename] [Duplicate] [Delete]
             (confirm bar in the pane body, as today)
```

Details the user did not specify (graded in `## Assumptions`):

- In the Rename state the `Editing` label and the source badge stay; in the Duplicate state the form's title replaces the `Editing **<name>**` label (otherwise the name reads twice). The error and the in-use note take full-width lines inside the header (the header is already `flex flex-wrap`; the form's `basis-full` rows carry over), and the row wraps on a phone.
- No blur-commit: the tab-rename precedent commits on blur, but this form has explicit Save/Cancel buttons and async refusals, so only Enter and the Save / Create copy button submit.
- The form opens immediately, without waiting for the editor's definition read (as today: a palette Rename intent can arrive while the editor is still loading). The header Rename button itself stays `disabled={locked}` and Duplicate stays always enabled.
- Closing the form with Cancel or Escape returns focus to the header button the form replaced (Rename → **Rename**, Duplicate → **Duplicate**). Those buttons are re-mounted when the form closes, so without an explicit focus the focus would fall to `document.body` (Constitution V).
- **Duplicate's description source and the blank case.** `POST /api/gig/presets/duplicate` requires a non-blank `description` (`gigsettings.Client.Duplicate` → `checkDescription`; `docs/specs/api.md` § `POST /api/gig/presets/duplicate`: "A non-blank description is required") and `duplicateGigPreset(from, to, description)` keeps its signature. The form sends the source preset's description (the list row's `description` — what `initialDescription` is seeded from today — or the loaded definition's). A preset can legitimately have no description (the editor has no last-field guard; gig accepts an empty preset), so when the source's description is blank the form sends `Copy of <name>` — exactly gig's own default for `gig preset cp` without `--description` ("The description defaults to "Copy of <from>""). No description input is shown in either case.

**Component shape (implementation choice; one workable cut):** `PresetsSection` keeps owning `pendingAction` / `startAction` / `cancelAction` / `runAndChoose`; `PresetEditor` gains a header-form slot parallel to its existing `confirm` slot (when set, it renders in place of the title + trio as described above); `NameForm` gains an in-header presentation (title optional or leading, no description input when `askDescription` is false, verb `Save` / `Create copy`). The New form keeps using the same `NameForm` as a bar with `verb="Create"`. Stable hooks for tests stay: `data-testid="preset-name-form"` on the form container wherever it renders, `aria-label="Preset name"` on the name input, `aria-label="Preset description"` on New's description input, `data-testid="preset-editor"` on the editor. Since the Rename input replaces the visible name, the in-header form SHOULD carry an accessible name saying what it is (e.g. a group labelled `Rename <name>` / `Duplicate <name>`).

### Keyboard, palette intent and focus-ownership contracts that must survive the move

- **Constitution V (keyboard-first):** every action stays keyboard reachable. The palette's preset actions (`Settings: Rename agent preset…`, `Settings: Duplicate agent preset…`, `Settings: Delete agent preset…` → `openSettings(address)` + `requestPresetsIntent(intent)` in `hooks/use-global-palette-actions.ts`; consumed by `applyIntent` in `settings-agent-presets.tsx` via `@/lib/agent-presets-intent`) must still open the form — now in the editor header — with focus in the name input, including when the palette closes after the form mounted and when the Agents panel is still loading.
- **Focus owner:** `NameForm` marks itself with `FOCUS_OWNER_ATTR` (`data-focus-owner`, `hooks/use-focus-trap.ts`) so the Settings layer's trap hands focus to it when a higher modal (the palette) closes, and it yields initial focus while a higher modal owns focus (`MODAL_LAYER_SELECTOR` check in its mount effect). That contract moves with the form unchanged.
- **Arrival ownership:** while a Rename/Duplicate form is open, the form — not the editor — owns arrival at the preset's address (`nameFormAddress` in `PresetsSection`: the form gets `anchor`, the editor gets `anchor={undefined}`). After the move, a deep link / intent / re-request landing while the form is open must still put focus in the form's input, never on a header button. (With the trio replaced, the form's input is also the first live control in the header; the plan may keep the anchor on the form or rely on that, as long as arrival does not wait for the definition read while a form is open.)
- **Intent scroll:** `applyIntent` currently calls `sectionRef.current?.scrollIntoView?.({ block: "start" })` because the form bar sat at the top of the Presets section. With the form in the editor header — which sits below the list at phone width — the intent path must bring the form itself into view instead of the section top.
- **Unchanged:** an inline action started from another place first moves to that preset's address (`startAction`; unit test "starting Duplicate from the New form moves to the preset's address and shows only its form"); leaving the place dismisses the form; a pending action never follows navigation to another preset; an intent naming an unlisted preset is ignored.

### Tests

Unit (Vitest, colocated):

- `app/frontend/src/hooks/use-settings-anchor.test.tsx` — add: a quiet address change does not reset scroll, scroll into view, focus or flash; it still ends the previous arrival's focus-keeper and flash; an explicit re-request of a quietly selected place is a full arrival. Adjust/add cases for the Part 1b rule (same-tab arrival with the target present keeps the scroll position and scrolls the target into view; tab-top and missing-target arrivals still reset).
- `app/frontend/src/contexts/settings-dialog-context.test.tsx` — the quiet option replaces the address without bumping `arrival`; quiet on the showing place is a no-op; a non-quiet request afterwards arrives.
- `app/frontend/src/components/settings-agent-presets.test.tsx` — list selection requests the address quietly (today: "a named address selects the editor and choosing another preset updates the address" expects `onOpenAddress(agentPresetAddress(...))`); completion and `startAction` stay non-quiet; the Rename/Duplicate form renders inside `preset-editor`, the trio is not rendered while it is open, the submit buttons read `Save` / `Create copy`, Duplicate shows no description input and posts the source's description (and `Copy of <name>` for a blank one), cancel returns focus to the trigger. Existing cases to update include "Duplicate of a shipped preset prefills <name>-copy and its description, then copies through one request", "Rename of a preset in use names every binding…", "Rename sends one request and opens the renamed preset; the same name just closes", "opens Duplicate, Rename and Delete for the named preset".
- `app/frontend/src/components/settings-agent-preset-forms.test.tsx` — the focus-owner cases keep passing for the in-header presentation.
- `app/frontend/src/components/settings-agents-panel.test.tsx`, `app/frontend/src/components/settings-dialog.test.tsx` — update wherever the `onOpenAddress` / `openSettings` signature or the arrival wiring is exercised.

Playwright e2e (`app/frontend/tests/e2e/settings-agents.spec.ts`; Constitution § Test Intent Comments — every added or modified `test()` updates its `Proves:` / `Steps:` JSDoc in the same commit, no change IDs in comments):

- New: selecting presets in the list with the panel scrolled keeps the panel's `scrollTop`, keeps focus on the selected row, adds no `rk-settings-anchor-flash`, updates `?settings=`; ArrowDown from the selected row moves on within the list.
- Update: `creates, edits, duplicates, renames and deletes a preset (<viewport>)`, `a shipped preset is read-only until it is duplicated`, `rename names the workspace, group and tab bindings`, `palette entries open the New form and a preset's Rename form` (it asserts the text `Rename night-shift to` and `Editing night-shift` while the form is open) — for the in-header form, the `Save` / `Create copy` labels and the missing description input on Duplicate.
- Must keep passing unchanged (real arrivals): `a named-preset deep link selects the editor and survives reload`, `a shipped preset deep link focuses Duplicate`, `a named preset still receives arrival treatment after a late fab response` (asserts flash, Rename focused, `scrollTop > 0`), `gear and Manage presets dismiss the phone navigation drawer` (Rename focused), `a missing preset focuses the list without choosing an editor`.
- Check `app/frontend/tests/e2e/settings-dialog.spec.ts` (`an in-place All settings jump keeps the GUI switch focused` and the deep-link cases) against the Part 1b scroll rule.

Demo specs (`app/frontend/tests/demo/`): `settings-agents-gig.demo.ts` clicks the header **Rename** and reads `preset-name-form` — update it. PR evidence for this change needs a demo that shows (1) clicking through several presets with the panel scrolled (no jump, no flash, focus stays in the list) and (2) Rename → Save and Duplicate → Create copy in the header — either a new spec or an extension of an existing one. Because `just demo <name> --before` runs the same spec against the base tree, the spec must branch on `process.env.DEMO_VARIANT === "before"` (the convention already used in `settings-agents-gig.demo.ts`) wherever base and new UI differ (form location, submit labels, Duplicate's description input).

### PR evidence and verification

Constitution § PR Evidence applies (user-visible web-UI change): before/after recordings produced with `just demo <name> --before` on both the desktop (1280×800) and mobile (375×812) projects, attached with `gh pr edit --attach`, labeled **Before** / **After**; Playwright verification on the throwaway rig through `just` recipes only (`just test-frontend`, `just test-e2e`, `just pw …`), never a live `rk serve`. No shell recording is needed (no `app/desktop/src/` or shell-only SPA path is touched). Run `just setup` first in this worktree if `app/frontend/node_modules` is absent.

### Non-goals

- No Go/backend change, no HTTP API change, no gig contract change.
- No change to the New-preset flow beyond what is stated (bar stays, `Create` stays, description stays required).
- No change to the Delete confirm.
- No selection-follows-focus in the list.
- No change to which surfaces deep-link to a preset, to the palette entries, or to the address grammar.

## Affected Memory

- `run-kit/ui/dialogs-and-state`: (modify) § Settings addresses and arrival — `openSettings` can update the address quietly (in-place selection, no arrival), and the scroll-reset rule of `useSettingsAnchor`; § Settings Overlay → Agents → Presets — **List** (selection is in place: no scroll, flash or focus move; URL still updates), **Name form** (New stays a bar above the list; Rename and Duplicate render in the editor header replacing the trio; submit labels `Create` / `Save` / `Create copy`; Duplicate no longer asks a description and what it sends), **One-shot actions** (the intent brings the in-header form into view); Design Decisions — in-header forms over relabel-only, quiet selection over arrival-on-select.
- `run-kit/ui/focus-ownership`: (modify) § Settings and Modal Focus — the preset `NameForm` focus owner now lives in the editor header for Rename/Duplicate and keeps the preset's arrival anchor; list selection does not move focus; closing the form returns focus to its trigger.

Checked, no change expected: `run-kit/ui/keyboard-and-palette` (§ Settings palette destinations, DD "Preset palette entries open the target editor" — the palette contract is unchanged) and `run-kit/ui/routes-and-shell` (§ Settings search state — a quiet selection still replaces the current history entry). `docs/specs/` holds no statement of the settings-address arrival contract (no spec mentions `settings=`), and `docs/specs/api.md` § `POST /api/gig/presets/duplicate` stays accurate (the client still sends a non-blank description).

## Impact

- **Source** (all under `app/frontend/src/`):
  - `contexts/settings-dialog-context.tsx` — quiet option on `openSettings`, the marker, `SettingsDialogState` / `INERT_SETTINGS_DIALOG`.
  - `hooks/use-settings-anchor.ts` — honor the quiet marker; Part 1b scroll-reset rule.
  - `components/settings-dialog.tsx` — pass the marker to the hook; `onOpenAddress` wiring (line 649).
  - `components/settings-agents-panel.tsx` — `onOpenAddress` prop type pass-through (lines 478, 615).
  - `components/settings-agent-presets.tsx` — list selection handler (quiet), form placement (Rename/Duplicate into the editor), Duplicate's description, intent scroll target.
  - `components/settings-agent-preset-editor.tsx` — header form slot replacing title + trio; focus return to the trigger.
  - `components/settings-agent-preset-forms.tsx` — `NameForm` in-header presentation and verbs.
- **Tests**: the five unit files and `tests/e2e/settings-agents.spec.ts` listed above; `tests/demo/settings-agents-gig.demo.ts` plus the demo used for PR evidence.
- **Not touched**: `app/backend/`, `app/desktop/`, `app/code-bridge/`, `scripts/`, `docs/specs/`.
- **Shared-surface risk**: `useSettingsAnchor` and `openSettings` serve every Settings tab and ~25 call sites; the quiet path is opt-in (default behavior unchanged), but the Part 1b reset rule changes same-tab arrivals app-wide — the settings-dialog unit and e2e suites are the guard.
- **Verification gates** (`fab/project/code-quality.md`): frontend type check, `just test-frontend`, `just test-e2e` (at least the `settings-agents` and `settings-dialog` specs), `just build`. The control-gallery baselines are unaffected unless Control-primitive classes change.

## Open Questions

- Phone width (list stacked above the editor): should a tap on a list row bring the editor into view there, since the editor can be below the fold? Assumed no — the decided "no scroll-into-view" is applied at every width (assumption 14).
- Part 1b: is "completion stays an arrival, minus the jump to the top" the wanted behavior, and is the refined reset rule (reset only for a tab change, a tab-top request or a not-yet-present target) acceptable given it applies to every Settings tab? (assumption 12)
- Duplicate from a preset with a blank description: send `Copy of <name>` (gig's own default), or show the description input only in that case? (assumption 13)
- With selection now quiet, should arrow keys in the list also select (selection follows focus)? Assumed no. (assumption 15)

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Selecting a preset in the list is an in-place selection: no scroll reset, no scroll-into-view, no flash, focus stays on the row; the URL address still updates (replace) | Discussed — user decision after the frame-by-frame diagnosis of the recording | S:95 R:85 A:90 D:95 |
| 2 | Certain | Real arrivals (deep link, reload, palette, another surface, re-request via the `arrival` counter) keep today's scroll + focus + flash | Discussed — user decision; existing e2e cases pin it | S:90 R:85 A:90 D:90 |
| 3 | Certain | Rename and Duplicate forms open in the editor header and replace the Rename / Duplicate / Delete buttons while open; nothing above the list shifts | Discussed — user chose "the in-head forms" over the relabel-only option, which is recorded as rejected | S:95 R:75 A:90 D:90 |
| 4 | Certain | Rename: the name in `Editing <name>` becomes the input (prefilled, selected) with Save and Cancel; same-name no-op close, `presetNameError`, the in-use note, Enter submits, Escape closes only the form | Discussed — user decision; rules carried over from the existing `NameForm` | S:95 R:85 A:90 D:90 |
| 5 | Certain | Duplicate: `Duplicate <name> as [name]` with Create copy and Cancel; no description input — copied from the source; stays available on shipped/read-only presets | Discussed — user decision | S:95 R:85 A:85 D:90 |
| 6 | Certain | New preset keeps its bar above the list, the Create verb and the required description; Delete confirm unchanged | Discussed — user decision (no editor exists to host the New form) | S:95 R:90 A:90 D:95 |
| 7 | Certain | Frontend-only: no Go/backend or HTTP API change; `duplicateGigPreset(from, to, description)` keeps its signature | Caller's stated scope; the duplicate route already accepts what the form will send | S:80 R:80 A:85 D:85 |
| 8 | Certain | Palette preset intents still open the form (now in the header) with focus in the name input; `NameForm` stays the layer's `FOCUS_OWNER_ATTR` owner; the open form owns arrival at the preset | Constitution V plus the constraints surfaced in the discussion; existing e2e pins the palette Rename path | S:85 R:80 A:85 D:85 |
| 9 | Certain | PR carries before/after `just demo` recordings (desktop + mobile) and Playwright verification on the throwaway rig; modified/added Playwright tests update their intent comments | Constitution § PR Evidence and § Test Intent Comments | S:90 R:90 A:95 D:95 |
| 10 | Certain | Memory to update: `run-kit/ui/dialogs-and-state` and `run-kit/ui/focus-ownership`; no `docs/specs/` file states the arrival contract | Verified by reading the memory indexes and grepping `docs/specs/` for `settings=` | S:70 R:95 A:85 D:80 |
| 11 | Confident | Mechanism: a quiet option on `openSettings` (passed only by the list) that `useSettingsAnchor` honors; quiet on the showing place is a no-op with no `arrival` bump; any non-quiet request clears the marker; the marker is read without becoming an effect trigger | Agent's recommendation in the discussion, user did not object; exact API shape left to the plan | S:70 R:85 A:75 D:65 |
| 12 | Confident | Completion of New / Rename / Duplicate / Delete stays an arrival, but the pre-scroll reset to the top is skipped for a same-tab arrival whose target is already present; tab changes, tab-top requests and not-yet-present/unknown targets still reset | Agent's proposal, not explicitly confirmed by the user; refined from "unless the tab changed" because the literal rule would break the tab-top reset and the unknown-place fallback that tests and memory pin | S:50 R:85 A:65 D:50 |
| 13 | Confident | Duplicate sends the source's description; when it is blank it sends `Copy of <name>`; no description input in either case | Not discussed; the route requires a non-blank description and `Copy of <from>` is gig's own default for `gig preset cp` | S:30 R:85 A:75 D:65 |
| 14 | Confident | In-place selection applies at every width, including the one-column phone layout where the editor sits below the list (no scroll to the editor on tap) | The user's decision is stated without a width exception; phone behavior itself was not discussed and the mobile recording will show it | S:50 R:85 A:55 D:55 |
| 15 | Confident | The list keeps its keyboard model — arrows move focus only, Enter/Space/click select — and the selected row owns focus after a pointer selection on every engine | Existing documented model; "focus stays on the row" extended to engines that do not focus a button on click | S:60 R:90 A:70 D:65 |
| 16 | Confident | Header details: Rename keeps the `Editing` label and source badge; Duplicate's title replaces `Editing <name>`; error and in-use note take full-width lines in the header; no blur-commit; the form opens without waiting for the definition read | Presentational details the user left open; follows the existing `NameForm` layout and today's intent timing | S:55 R:90 A:70 D:60 |
| 17 | Confident | Structure: `PresetsSection` keeps the pending-action state and passes the form to `PresetEditor` through a header slot parallel to `confirm`; `NameForm` gains an in-header presentation; `preset-name-form`, `Preset name` and `Preset description` hooks are kept | Mirrors the existing `confirm` slot; implementation choice with one obvious cut | S:55 R:90 A:80 D:65 |
| 18 | Confident | The intent path brings the in-header form into view instead of scrolling the Presets section top into view | The form is no longer at the section top and sits below the list at phone width | S:45 R:90 A:70 D:60 |
| 19 | Confident | Cancel/Escape on an in-header form returns focus to the header button it replaced | The trio is re-mounted on close, so focus would otherwise fall to the body; Constitution V | S:40 R:90 A:75 D:70 |

19 assumptions (10 certain, 9 confident, 0 tentative, 0 unresolved).
