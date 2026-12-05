# Plan: Zoom Row, Terminal Zoom Chords, and Agent Preset Picker Polish

**Change**: 261205-0tps-zoom-row-preset-picker-polish
**Intake**: `intake.md`

## Requirements

### Desktop bridge: App zoom step

#### R1: Desktop preload exposes `view.change`
The desktop preload's `view` group MUST expose `change(step: "in" | "out" | "reset"): Promise<unknown>` invoking the `view:zoom-change` IPC channel, next to the existing `onZoomChanged`. The preload API doc comment MUST describe it.

- **GIVEN** the desktop shell is running
- **WHEN** a host page calls `runkitShell.view.change("in")`
- **THEN** the call is forwarded as `ipcRenderer.invoke("view:zoom-change", "in")`

#### R2: Main handler validates and applies the step
`main.ts` MUST register `view:zoom-change`, gated by `isHostsSender`, accepting only `"in" | "out" | "reset"`, and calling `changeAppZoom` (which clamps, persists, applies to every host view and window, and broadcasts `view:zoom-changed`). The step→change mapping and validation MUST live in a pure, node-tested helper.

- **GIVEN** a registered host page
- **WHEN** it sends `"out"`
- **THEN** `changeAppZoom(-ZOOM_LEVEL_STEP)` runs and `view:zoom-changed` is broadcast
- **AND** an unknown step returns `{ ok: false, error: "Invalid request" }` and a non-host sender returns `{ ok: false, error: "Not allowed" }`

#### R3: SPA feature-detects the bridge method
`lib/shell.ts` MUST expose `canChangeShellZoom()` (false in a browser and in a desktop app whose `view` group lacks a `change` function) and `changeShellZoom(step): Promise<boolean>` (never throws; resolves false on absence, rejection, or a non-ok reply). The shared percent conversion (`CHROMIUM_ZOOM_BASE = 1.2`) and the app's level bounds MUST live in one shared helper used by every zoom surface.

- **GIVEN** a desktop app whose bridge lacks `view.change`
- **WHEN** the SPA asks `canChangeShellZoom()`
- **THEN** it is false and no zoom buttons render

### Keyboard: terminal-only zoom chords

#### R4: Terminal zoom bindings
`lib/keybindings.ts` MUST register `terminal-font-increase`, `terminal-font-decrease`, `terminal-font-reset` with mac defaults ⌥⌘= / ⌥⌘− / ⌥⌘0 (`optcmd` tier, codes `Equal`/`Minus`/`Digit0`), keyless on Win/Linux (rebindable), `scope: "global"`, `ignoreInputs: true`, labels `Bigger terminal text` / `Smaller terminal text` / `Reset terminal text`, mapLabels `term +` / `term −` / `term 0`. The header comment and tier doc MUST say the `optcmd` tier admits `Equal`/`Minus`/`Digit0` as well as letters.

- **GIVEN** a mac host
- **WHEN** the user presses ⌥⌘=
- **THEN** `matchesCombo` matches `terminal-font-increase`, `formatCombo` renders `⌥⌘=`, and `shouldRefuseTerminalChord` refuses it so a focused pane never sees it
- **AND** on a Win/Linux host the three bindings resolve unbound until the user binds a chord

#### R5: Chords act on terminal font on every route
The terminal font handlers (`increaseTerminalFont`/`decreaseTerminalFont`/`resetTerminalFont`) MUST be wired into the layout-level dispatcher so the chords work on window routes and boards. The palette actions' hint MUST show the effective chord, and the "deliberately no shortcut" comment MUST be removed.

- **GIVEN** the user is on a board or a window route
- **WHEN** they press ⌥⌘= on mac
- **THEN** the terminal font size increases by one step and the page does not otherwise react

#### R6: Web chord table and capture cover the new codes
`buildWebChordTable` MUST emit `alt: true, meta: true` specs for the three bindings on mac; capture of ⌥⌘+`=`/`−`/`0` MUST yield `optcmd` combos.

- **GIVEN** a mac host with the web tile native engine
- **WHEN** the chord table is built
- **THEN** it contains the three `optcmd` specs

### Overflow menu: View section

#### R7: One-line Terminal row with chord tooltips and zoom-settings cog
`TerminalFontMenuRow` MUST render label `Terminal` (single line, `whitespace-nowrap`), keep the `Aa` glyph and the `−`/`{n}px`/`+` stepper (clamped, disabled at bounds), give `−`/`+` tooltips `Smaller terminal text` / `Bigger terminal text` plus the registry-formatted chord (action name alone when no chord is bound), and replace the "Font settings" link with an icon-only ghost cog (`aria-label="Zoom settings"`, `data-menuitem`, 28px geometry) that opens Settings at `appearance/zoom`.

- **GIVEN** the overflow menu is open
- **WHEN** the View section renders at desktop width or 375px
- **THEN** the Terminal row is exactly as tall as its neighbours and nothing wraps

#### R8: App zoom row with live and read-only variants
A new `App zoom` row MUST follow the Terminal row (order Fixed width · Terminal · App zoom), same column layout, magnifier-plus glyph. With the bridge: `−`/`{NNN}%`/`+` live (tooltips `Zoom out`/`Zoom in` + chord, disabled at the level bounds), cog → `appearance/zoom`. In a browser: read-only, dim label, the word `browser`, keycaps for the browser zoom chords. In an old desktop app: read-only with no extra word and keycaps. No buttons are rendered unless the bridge supports them.

- **GIVEN** a desktop app with `view.change`
- **WHEN** the user clicks `+` on App zoom
- **THEN** the shell zoom rises one step and the row's percent repaints from the `view:zoom-changed` broadcast

### Settings: Zoom group

#### R9: Appearance › Zoom group
Settings › Appearance MUST contain a `Zoom` group (place `appearance/zoom`, `SETTINGS_PLACES.zoom`) with a `Terminal text` row (existing store and scope mark, `−`/`{n}px`/`+`/Reset, meta `Terminals only` + registry-rendered chords) and an `App zoom` row (bridge: `−`/`{NNN}%`/`+`/Reset, meta `Everything, terminals included` + chords, scope "this app"; browser: `Your browser controls this` + keycaps; old desktop app: `Use the View menu` + keycaps). Quake opacity stays in the Terminal group. `appearance/terminal-font` MUST keep resolving to the Terminal text row. A palette entry `Settings: Zoom` MUST open `appearance/zoom`.

- **GIVEN** the Settings dialog is open on a desktop app with the bridge
- **WHEN** the user clicks App zoom `+`
- **THEN** the percent rises and the app zoom changes

#### R10: All settings no longer lists Overall zoom when editable
All settings › Kept elsewhere MUST NOT list `Overall zoom` when the zoom is editable from Settings; it keeps the entry only on a desktop app without `view.change`, and uses the shared percent helper.

- **GIVEN** a desktop app with the bridge
- **WHEN** All settings renders
- **THEN** Kept elsewhere lists only the sidebar rows

### Palette parity

#### R11: App zoom palette actions
When the bridge supports `view.change`, the palette MUST register `App zoom in`, `App zoom out`, `Reset app zoom`, each calling `changeShellZoom`. They are absent in a browser and in an old app.

- **GIVEN** a browser
- **WHEN** the palette opens
- **THEN** no app-zoom action is listed

### Agent preset chooser

#### R12: Names-only, grouped rows
`AgentPresetChooser` rows MUST show the name only on one line (`min-h-[32px]`, `coarse:min-h-[36px]`). The `inherit` row keeps its target inline and dim (`→ <preset> · workspace`; sources `workspace`, `group`, `machine default`, `gig's defaults`). Rows are grouped, with non-focusable `role="presentation"` uppercase labels: `inherit` first, then `Built-in` (source `shipped`), `Repo` (source `repo`, only when present), `Custom` (source `user`), then a divider and `none` last with the dim hint `not even the default`. Order within a group follows gig's order.

- **GIVEN** a list with shipped, repo and user presets
- **WHEN** the chooser opens
- **THEN** the rows appear under Built-in, Repo, Custom group labels and arrow keys move over choices only

#### R13: Description side card
The description MUST appear in a card beside the chooser on hover (after ~400 ms) or keyboard focus (immediately), showing the preset name and description, nothing when the description is empty, with `aria-describedby` linking the focused choice to the description.

- **GIVEN** a preset with a description
- **WHEN** its row receives keyboard focus
- **THEN** the card shows its name and description

#### R14: Settings always reachable from the chooser
The chooser MUST offer a header cog button (`aria-label="Manage presets"`), a sticky pinned footer `Manage presets…` with a `,` keycap outside the scrolling list, and the `,` key while focus is inside the chooser, all closing the chooser and opening `agentPresetAddress(name)`. The note `Applies to tabs created from now on.` stays (first sentence).

- **GIVEN** the chooser is open
- **WHEN** the user presses `,`
- **THEN** the chooser closes and Settings opens on the current preset

### Settings › Agents presets list

#### R15: Built-in / Custom grouping and words
`PresetList` MUST rename `All presets` → `Presets`, group rows under non-focusable headings `Built-in · read-only` (lock icon), `Repo · read-only` (only when present), `Custom`, drop the per-row kind tags (keeping the `default` tag), dim read-only rows (`text-text-secondary`; custom `text-text-primary`; selected read-only keeps the accent border and dim text), roll arrow keys across all rows in display order, and word every user-visible string `Built-in` / `Repo` / `Custom` (aria-label like `claude built-in read-only`, `opus-nexus-kimi default custom`). Internal source values are unchanged.

- **GIVEN** presets interleaved by name
- **WHEN** the list renders
- **THEN** built-ins are first, then repo, then custom, each under its heading

#### R16: Editor header
`PresetEditor` MUST title read-only presets `Viewing <name>` and editable ones `Editing <name>`, with badge `built-in · read-only` / `repo · read-only` / `custom`, and for read-only presets show the read-only note with `Duplicate as custom` as the primary button, opening the existing Duplicate form (no new write path). Notes use `Built-in` wording.

- **GIVEN** a built-in preset is selected
- **WHEN** the editor renders
- **THEN** the header reads `Viewing claude`, the badge `built-in · read-only`, and `Duplicate as custom` opens the Duplicate name form

### Non-Goals

- Win/Linux default chords for terminal zoom — AltGr = Ctrl+Alt hazard.
- Changing gig preset descriptions (user data).
- An ⌥⌘ layer in the Shortcuts panel's visual key map.

### Design Decisions

#### App zoom crosses the bridge as a step
**Decision**: The page sends `in`/`out`/`reset`; the shell maps to `±ZOOM_LEVEL_STEP`/reset and keeps clamping.
**Why**: The app owns step size and bounds; a raw level from the page would duplicate them.
**Rejected**: Sending a raw zoom level — duplicates clamping in the page.
*Introduced by*: 261205-0tps-zoom-row-preset-picker-polish

#### Keyless-off-mac chord via the `macCode` pattern
**Decision**: The terminal-zoom bindings use `code: ""` with `macCode`/`macTier: "optcmd"` (the `reopen-window` idiom).
**Why**: Data-first registry, no new mechanism; Win/Linux stays rebindable.
**Rejected**: Ctrl+Alt+= on Win/Linux — AltGr reports as Ctrl+Alt.
*Introduced by*: 261205-0tps-zoom-row-preset-picker-polish

## Tasks

### Phase 1: Setup — bridge and shared helpers

- [x] T001 Add the pure `parseZoomStep` / `zoomChangeFor` helpers to `app/desktop/src/prefs.ts` with node tests in `app/desktop/src/prefs.test.ts` <!-- R2 -->
- [x] T002 Register `view:zoom-change` in `app/desktop/src/main.ts` beside the `prefs:*` handlers (isHostsSender gate, step validation, `changeAppZoom`) <!-- R2 -->
- [x] T003 Add `view.change` to `app/desktop/src/preload.ts` and update the preload API doc comment (`view` group bullet) <!-- R1 -->
- [x] T004 [P] Create `app/frontend/src/lib/app-zoom.ts` (CHROMIUM_ZOOM_BASE, `zoomLevelToPercent`, level bounds mirror, `AppZoomStep`) with `app-zoom.test.ts` <!-- R3 --> <!-- rework: delete dead export APP_ZOOM_LEVEL_STEP (zero call sites) and its header-comment mention -->
- [x] T005 Add `canChangeShellZoom()` and `changeShellZoom()` to `app/frontend/src/lib/shell.ts` with tests in `app/frontend/src/lib/shell.test.ts` <!-- R3 -->
- [x] T006 Create `app/frontend/src/hooks/use-app-zoom.ts` (mode `live | browser | old-app`, percent, step, bounds, chord hints) with a test <!-- R3, R8 -->

### Phase 2: Core Implementation

- [x] T007 Add the three terminal-zoom bindings and doc updates to `app/frontend/src/lib/keybindings.ts`; extend `keybindings.test.ts` (match, format, refuse seam, keyless off-mac, no conflicts, capture) <!-- R4, R6 --> <!-- rework: BindingTier doc must list optcmd admitting Equal/Minus/Digit0 -->
- [x] T008 [P] Extend `app/frontend/src/lib/web-chord-table.test.ts` for the ⌥⌘ = − 0 specs <!-- R6 -->
- [x] T009 Wire the terminal-font handlers into the layout dispatcher in `app/frontend/src/app.tsx` <!-- R5 -->
- [x] T010 Update `app/frontend/src/hooks/use-global-palette-actions.ts`: drop the no-shortcut comment, add `Settings: Zoom`, add app-zoom palette actions gated on `canChangeShellZoom()`; extend its test <!-- R5, R9, R11 -->
- [x] T011 Add `SETTINGS_PLACES.zoom` in `app/frontend/src/lib/settings-address.ts` (keep `terminalFont`) with `settings-address.test.ts` coverage <!-- R9 -->
- [x] T012 Rework `TerminalFontMenuRow` and add `AppZoomMenuRow` in `app/frontend/src/components/top-bar.tsx` (registered in the View group, cog icon in `top-bar-icons.tsx`) <!-- R7, R8 -->
- [x] T013 Add the Zoom group (Terminal text + App zoom rows) to `AppearancePanel` in `app/frontend/src/components/settings-dialog.tsx`; support a group anchor in `text-setting-core.tsx` <!-- R9 --> <!-- rework: useChordsText duplicates top-bar useActionChord; share one hook -->
- [x] T014 Update `app/frontend/src/components/settings-all-panel.tsx` (shared helper, drop Overall zoom unless old app) <!-- R10 -->
- [x] T015 Extend `buildAgentPresetChoices` in `app/frontend/src/lib/agent-presets.ts` with groups, inherit hint and side-card description; update `agent-presets.test.ts` <!-- R12, R13 -->
- [x] T016 Rework `app/frontend/src/components/sidebar/agent-preset-chooser.tsx` (one-line grouped rows, side card, header cog, pinned footer, `,` key) and its test <!-- R12, R13, R14 --> <!-- rework: side card opens instantly on programmatic initial focus after a mouse open; instant card only for keyboard focus (R13) -->
- [x] T017 Group, dim and rename the list in `app/frontend/src/components/settings-agent-presets.tsx` <!-- R15 -->
- [x] T018 Update `app/frontend/src/components/settings-agent-preset-editor.tsx` (Viewing/Editing, badge, Duplicate as custom primary, notes) and `settings-agent-preset-forms.tsx` badge plumbing <!-- R16 -->

### Phase 3: Integration & Edge Cases

- [x] T019 Update existing tests asserting old wording or rows (`top-bar.test.tsx`, `settings-agent-presets.test.tsx`, `settings-dialog` tests, e2e specs) and add component tests for the Terminal/App zoom rows and the Zoom group <!-- R7, R8, R9, R15, R16 --> <!-- rework: desktop app-zoom e2e flaky: opens More controls before the terminal route is ready -->
- [x] T020 Run `just test-frontend`, `just test-desktop-unit`, the frontend `tsc --noEmit`, `just lint`; regenerate control-gallery baselines if Control classes changed <!-- R1, R2, R3, R4, R5, R6, R7, R8, R9, R10, R11, R12, R13, R14, R15, R16 --> <!-- rework: re-run gates after rework -->

### Phase 4: Polish — PR evidence

- [x] T021 Add the web demo `app/frontend/tests/demo/zoom-row-preset-picker.demo.ts` (menu rows, Settings Zoom group, preset chooser, presets list; desktop + mobile) with intent JSDoc <!-- R7, R8, R9, R12, R14, R15, R16 -->
- [x] T022 Add the shell demo `app/desktop/tests/demo/app-zoom-stepper.demo.ts` (menu App zoom stepper and Settings App zoom row change app zoom; terminal stepper changes only terminal text) <!-- R1, R2, R8, R9 -->
- [x] T023 Record the web demo with `just demo zoom-row-preset-picker --before` and the shell demo with `just demo app-zoom-stepper --before` and write `.fab-dispatch/0tps/apply-evidence.md` <!-- R7, R8, R9, R12, R14, R15, R16 -->

## Execution Order

- T001 blocks T002; T004/T005 block T006; T006 blocks T012/T013
- T007 blocks T009 and T010
- T015 blocks T016; T017 blocks T018 for the shared badge wording

## Acceptance

### Functional Completeness

- [x] A-001 R1: The preload `view` group exposes `change(step)` invoking `view:zoom-change`, and its doc comment names it
- [x] A-002 R2: `view:zoom-change` is isHostsSender-gated, validates the step, and drives `changeAppZoom`
- [x] A-003 R3: `canChangeShellZoom`/`changeShellZoom` feature-detect the bridge, never throw, and share one percent/bounds helper
- [x] A-004 R4: The three terminal-zoom bindings exist with the specified chords, labels and flags
- [x] A-005 R5: The chords change terminal font on window routes and boards; the palette hint shows the chord
- [x] A-006 R6: The web chord table and capture handle ⌥⌘ + Equal/Minus/Digit0
- [x] A-007 R7: The Terminal menu row is one line with chord tooltips and a `Zoom settings` cog to `appearance/zoom`
- [x] A-008 R8: The App zoom row is live with the bridge, read-only otherwise, with no dead buttons
- [x] A-009 R9: Settings › Appearance › Zoom holds Terminal text and App zoom; `terminal-font` still resolves; `Settings: Zoom` exists
- [x] A-010 R10: All settings › Kept elsewhere drops Overall zoom when it is editable
- [x] A-011 R11: App-zoom palette actions exist only when the bridge supports them
- [x] A-012 R12: Chooser rows are names-only, grouped, with the inherit target inline and `none` last
- [x] A-013 R13: The description card appears on hover/focus with `aria-describedby`
- [x] A-014 R14: Header cog, pinned footer and `,` all open Settings › Agents
- [x] A-015 R15: The presets list is grouped Built-in/Repo/Custom with dimmed read-only rows and renamed words
- [x] A-016 R16: The editor header reads Viewing/Editing with the new badge and `Duplicate as custom`

### Behavioral Correctness

- [x] A-017 R4: No default terminal-zoom chord resolves on Win/Linux; rebinding works
- [x] A-018 R7: The Terminal row's stepper still clamps at TERMINAL_FONT_BOUNDS and disables at bounds
- [x] A-019 R15: `shipped`/`yours` no longer appear in any user-visible string

### Removal Verification

- [x] A-020 R7: The `Font settings` text link and `Terminal font` label are gone from the menu
- [x] A-021 R10: `Overall zoom` is not listed under Kept elsewhere for a bridge-capable shell

### Scenario Coverage

- [x] A-022 R2: A node test covers valid steps, invalid steps and step→change mapping
- [x] A-023 R4: Keybinding unit tests cover match/format/refuse/keyless/conflict for the three bindings
- [x] A-024 R14: A chooser test presses `,` and observes the Settings open call
- [x] A-025 R8: Component tests cover the live, browser and old-app variants of the App zoom row

### Edge Cases & Error Handling

- [x] A-026 R3: A rejected or non-ok `view.change` reply resolves false without throwing
- [x] A-027 R13: An empty description shows no card
- [x] A-028 R12: The `Repo` group appears only when repo-source presets exist

### Code Quality

- [x] A-029 Pattern consistency: New code follows naming and structural patterns of surrounding code
- [x] A-030 No unnecessary duplication: The percent conversion and bounds exist in one helper; existing utilities are reused — percent/bounds live once in `lib/app-zoom.ts`; the chord lookup is one shared hook (`hooks/use-action-chord.ts`) used by the top bar and Settings
- [x] A-031 Type narrowing: no `as` casts for bridge payloads; guards instead
- [x] A-032 Named constants: no magic numbers/strings for hover delay, bounds, step words
- [x] A-033 Comment narration: comments state constraints only; no change IDs
- [x] A-034 Palette parity: every new UI action has a palette entry
- [x] A-035 Tests alongside: new behavior has unit/component tests; PR evidence demos recorded — unit/component/e2e tests added; web demo recorded before/after (desktop+mobile); shell demo `app-zoom-stepper` authored but not recorded on this box (no ffmpeg) — ship carries that evidence gap

### Security

- [x] A-036 R2: The IPC handler rejects non-host senders and any payload other than the three step strings — `isHostsSender` gate + `parseZoomStep` (node-tested); desktop e2e checks the `bogus` refusal

## Notes

- Check items as you review: `- [x]`
- All acceptance items must pass before `/fab-continue` (hydrate)
- If an item is not applicable, mark checked and prefix with **N/A**: `- [x] A-NNN **N/A**: {reason}`

## Deletion Candidates

- `app/frontend/src/hooks/use-global-palette-actions.ts:274` (`settings-terminal-font`, `Settings: Terminal font`) — now lands one row below where `Settings: Zoom` lands, in the same group; kept so existing links keep working, so drop it once nothing links to `appearance/terminal-font`

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Terminal-zoom bindings use `code: ""` + `macCode: "Equal"/"Minus"/"Digit0"` + `macTier: "optcmd"` | `reopen-window` already ships exactly this keyless-off-mac idiom | S:85 R:90 A:90 D:85 |
| 2 | Confident | App zoom level bounds are mirrored in the SPA (`lib/app-zoom.ts`) instead of exposed through the bridge | Hand-maintained mirrors are the established pattern; avoids a second bridge method | S:70 R:85 A:80 D:70 |
| 3 | Confident | Terminal-font chord handlers are wired into the layout-level dispatcher with direct `useChromeDispatch` bodies | Layout dispatcher runs on every route (quake-terminal precedent); handlers in AppShell/BoardPage would duplicate | S:70 R:85 A:85 D:75 |
| 4 | Confident | The "Overall zoom" Kept-elsewhere entry stays only for desktop apps lacking `view.change` | It is no longer editable there; Settings has no other place to show it | S:65 R:90 A:80 D:70 |
| 5 | Confident | The Zoom group anchor is the group section; the Terminal text row keeps the `terminal-font` anchor | Both places must resolve; the alias must land on the Terminal text row | S:75 R:90 A:80 D:80 |
| 6 | Confident | Side-card hover delay is a named 400 ms constant; focus shows immediately | Intake states ~400 ms hover / immediate focus | S:80 R:95 A:85 D:80 |
| 7 | Confident | Repo-source rows in the chooser get a `Repo` group; unknown sources fall under `Repo` (read-only), matching `isEditablePresetRow` | Intake groups by `shipped`/`repo`/`user`; unknown values must still render | S:60 R:90 A:75 D:65 |

7 assumptions (1 certain, 6 confident, 0 tentative).
