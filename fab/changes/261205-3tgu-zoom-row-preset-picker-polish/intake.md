# Intake: Zoom Row, Terminal Zoom Chords, and Agent Preset Picker Polish

**Change**: 261205-3tgu-zoom-row-preset-picker-polish
**Created**: 2026-12-05

## Origin

Copied verbatim from change `261205-0tps-zoom-row-preset-picker-polish` (worktree quiet-kite) so this worktree can implement the same intake independently under its own change ID and branch; the user re-confirmed the approved design canvas (https://claude.ai/artifact/AvHtBgQCrMmiojZGB31wPF) for this run. The original origin follows.

Conversational. Started in `/fab-discuss` with three screenshots and this request (verbatim):

> 1. … what can be done about the font size menu item - its multi lined which doesn't look good. Change the link there to an icon? Also need a keyboard shortcut to change just terminal size (like we have Cmd + / - / 0 for overall zoon, we need Cmd + Alt + +/-/0 for only terminal zoom maybe? And maybe show both zooms over there (and in settings - where overall zoom seems missing)
>
> 2. … This UI is not the best to select agents. a) remove the long descriptions, just have name. b) Need a shortcut here to get to the Setting > Agents page.
>
> 3. … On the Settings > Agents page, this list is confusing. a) Rename shipped to built-in and "Yours" to custom b) Grey (or show some visual indication) to show that built in rows are read only c) Group all built ins at top - then show the custom ones
>
> Any other thoughts? Create an artifact first for all the fixes and show them to me here.

The agent read the current code, then published a design canvas with before/after mocks for every fix: https://claude.ai/artifact/AvHtBgQCrMmiojZGB31wPF (boards: "1 · Font size row + terminal zoom chords", "1b · Settings › Appearance › Zoom", "2 · Agent preset chooser", "3 · Settings › Agents preset list"). The user replied **"all ok"** to the canvas and to the three open decisions:

1. Mac terminal-zoom chords ⌥⌘= / ⌥⌘− / ⌥⌘0 — **approved**.
2. `,` as the chooser's key for opening Settings — **approved**.
3. Add the desktop-app bridge so the menu and Settings can set App zoom — **approved** (after the agent sized it as about half a day: one preload method + one IPC handler around the existing `changeAppZoom`).

The user then said "yes" to starting one fab change covering the three UI fixes plus the bridge addition.

## Why

1. **The overflow menu's font row wraps.** `TerminalFontMenuRow` (`app/frontend/src/components/top-bar.tsx` ~L3145) renders the label "Terminal font" and a text link "Font settings" in a 264 px menu; both break onto two lines, so the row is twice the height of its neighbours and looks broken. There is also no keyboard path to change *only* the terminal text size: ⌘= / ⌘− / ⌘0 are the browser's and the desktop app's whole-app zoom, and the palette actions `terminal-font-increase/decrease/reset` deliberately have no `shortcut` (see the comment at `hooks/use-global-palette-actions.ts:123`). Users who want bigger terminal text but normal chrome have to open the menu or the palette every time.
2. **Overall (app) zoom is nearly invisible.** In the desktop app it can only be changed from the native View menu, and Settings shows it only as a read-only line under All settings › "Kept elsewhere" (`components/settings-all-panel.tsx` ~L433, `changedFrom: "View menu"`). Users don't know where to change it, and the two zooms are never shown together.
3. **The agent preset chooser is hard to scan.** `components/sidebar/agent-preset-chooser.tsx` shows every preset with a 1–2 line description, so only ~7 of ~12 rows fit; the "Manage presets…" footer sits below the last row and scrolls off screen, so the way to Settings › Agents is effectively hidden. Several custom presets carry copied descriptions ("the built-in default"), which makes the long form actively misleading.
4. **The Settings › Agents preset list mixes kinds.** `components/settings-agent-presets.tsx` sorts by name with a `SHIPPED`/`YOURS` tag per row; shipped presets are read-only but look identical to editable ones, and the two kinds interleave. "Shipped" and "Yours" are also not the words users use; "Built-in" and "Custom" are.

If not fixed: the menu keeps looking broken, terminal-size changes stay a multi-step action, app zoom stays undiscoverable, and the preset UIs keep confusing which presets can be edited.

Alternatives considered and rejected in the discussion:
- Showing keycaps inline in the menu row — rejected: no room beside the stepper; chords go in the − / + tooltips instead.
- Win/Linux default chord Ctrl+Alt+= / − / 0 — rejected for now: AltGr reports as Ctrl+Alt on Windows, and AltGr+0 types `}` on German layouts, so a code-matched Ctrl+Alt+0 would steal that key. Ctrl+Shift+= collides with browser zoom-in (Ctrl++). Win/Linux gets no default chord (palette + menu, rebindable).
- Sending a raw zoom level from the page to the desktop app — rejected in favour of a step (`in`/`out`/`reset`) so the app keeps owning step size and clamping.
- Keeping preset descriptions in the chooser rows — rejected by the user ("just have name"); descriptions move to a hover/focus side card.

## What Changes

### 1. Overflow menu: one-line Terminal row + App zoom row

In `TerminalFontMenuRow` (`app/frontend/src/components/top-bar.tsx`):

- Label becomes **`Terminal`**, `whitespace-nowrap`, single line. Keep the `Aa` glyph (`TerminalFontGlyph`).
- Keep the `−` / `{size}px` / `+` stepper exactly as today (TERMINAL_FONT_BOUNDS clamping, `increaseTerminalFont`/`decreaseTerminalFont`, disabled at bounds).
- The `+` and `−` buttons get tooltips naming the action and its effective chord (via the keybinding registry's formatter, so a rebind or a disabled chord shows correctly), e.g. `Bigger terminal text ⌥⌘=` / `Smaller terminal text ⌥⌘−`; on Win/Linux with no chord bound, the tooltip shows the action name alone.
- The "Font settings" text link is replaced by an **icon-only cog button** (`aria-label="Zoom settings"`, `data-menuitem`, same 28 px icon-button geometry as the stepper but borderless/ghost), which closes the menu and opens Settings at the new **`appearance/zoom`** place (see § 3).
- A new **App zoom** row directly below, same column layout (magnifier-plus glyph, label `App zoom`, `−` / `{NNN}%` / `+`, cog → `appearance/zoom`):
  - **Desktop app with the new bridge method** (§ 2): live stepper. Value = `Math.round(100 * 1.2 ** level)` % (the existing `CHROMIUM_ZOOM_BASE = 1.2` conversion in `settings-all-panel.tsx` — move it to a shared helper). `−`/`+` call `changeShellZoom("out"|"in")`; disabled at the app's clamp bounds (ZOOM_LEVEL_MIN −7.5 / MAX 8.5 in `app/desktop/src/prefs.ts`; expose to the page as needed, or derive disabled state from "level didn't change"). Tooltips `Zoom out ⌘−` / `Zoom in ⌘=` (Ctrl on Win/Linux). The value updates live from `useShellZoomLevel` (which already subscribes to `view:zoom-changed`).
  - **Browser, or a desktop app too old to have `view.change`**: a read-only row — dim `App zoom` label, the word `browser` (or nothing extra inside an old desktop app), and keycaps `⌘=` `⌘−` (Ctrl+= Ctrl+− on Win/Linux). No buttons. A web page cannot read or set the browser's zoom.
- The row group stays in the menu's **View** section, in the order: Fixed width · Terminal · App zoom.
- The row must not wrap at the menu's current width on desktop or at 375 px mobile.

### 2. Desktop bridge: let the page change app zoom

`app/desktop/src/preload.ts` — add to the existing `view` group (next to `onZoomChanged`):

```ts
view: {
  onZoomChanged: …, // unchanged
  change: (step: "in" | "out" | "reset"): Promise<unknown> =>
    ipcRenderer.invoke("view:zoom-change", step),
},
```

`app/desktop/src/main.ts` — one handler registered beside the `prefs:*` handlers (~L3189):

```ts
ipcMain.handle("view:zoom-change", (event, step: unknown): IpcResult => {
  if (!isHostsSender(event)) return { ok: false, error: "Not allowed" };
  if (step !== "in" && step !== "out" && step !== "reset") return { ok: false, error: "Invalid request" };
  changeAppZoom(step === "reset" ? "reset" : step === "in" ? ZOOM_LEVEL_STEP : -ZOOM_LEVEL_STEP);
  return { ok: true };
});
```

`changeAppZoom` (`main.ts` ~L1646) already clamps, persists to `prefs.json` (`setZoomLevelPref`), applies to every host view and window, re-fits native web-tile guests (`reapplyGuestBoundsAfterZoom`) and broadcasts `view:zoom-changed`, so the menu and Settings rows repaint for free. The View menu keeps calling it as today.

`app/frontend/src/lib/shell.ts` — add `changeShellZoom(step: "in" | "out" | "reset"): Promise<boolean>` beside `getShellZoomLevel`/`setShellWebViewZoom`, plus a capability check (e.g. `canChangeShellZoom()` or a `null`-returning variant like `onShellZoomChange`) that is false in a browser and in a desktop app whose bridge lacks `view.change`. **Version skew is real**: the SPA is served by the connected host, so a new SPA can run inside an older desktop app; the UI MUST feature-detect and fall back to the read-only row rather than render dead buttons.

Keep the hand-maintained mirrors in sync per desktop-shell memory rules (preload API doc comment ~L37, the shell bridge typing in `lib/shell.ts`).

### 3. Settings › Appearance: a "Zoom" group with both values

Today Appearance's **Terminal** group holds terminal font size and quake opacity (`components/settings-dialog.tsx` ~L189, place `appearance/terminal-font` in `lib/settings-address.ts:37`).

- Add a **Zoom** group (place `appearance/zoom`, new `SETTINGS_PLACES.zoom`) containing two rows:
  - **Terminal text** — the existing terminal font size control (`[−] {size}px [+]` + Reset), with meta line `Terminals only · ⌥⌘= ⌥⌘− ⌥⌘0` (rendered from the registry, so it reflects rebinds / absence on Win/Linux). Keeps its current store (app store when supported, localStorage otherwise) and scope mark.
  - **App zoom** — desktop app with `view.change`: `[−] {NNN}% [+]` + Reset, meta `Everything, terminals included · ⌘= ⌘− ⌘0`, scope mark "this app" (it lives in `prefs.json`). Browser or old desktop app: read-only — `Your browser controls this` (browser) / `Use the View menu` (old app) plus keycaps `⌘=` `⌘−` `⌘0`.
- Quake opacity stays in the Terminal group (or the group is renamed to fit what remains — implementer's call, keep it minimal).
- The old `appearance/terminal-font` place keeps resolving (to the Zoom group's Terminal text row) so existing palette entries/links (`Settings: Terminal font`) don't break. Add a palette entry `Settings: Zoom` → `appearance/zoom`.
- Remove the "Overall zoom" entry from All settings › Kept elsewhere (`settings-all-panel.tsx` `useReadOnlySettings`) when it becomes an editable row; All settings should list it like other editable settings if that panel lists registry/app prefs (follow the existing pattern for app prefs).
- The menu rows' cog buttons open `appearance/zoom`.

### 4. Terminal-only zoom chords

In `app/frontend/src/lib/keybindings.ts`:

- Add three bindings for the existing palette actions (actionId = palette id, the established doubling):
  - `terminal-font-increase` — mac default **⌥⌘=** (`code: "Equal"`, `macTier: "optcmd"`)
  - `terminal-font-decrease` — mac default **⌥⌘−** (`code: "Minus"`, `macTier: "optcmd"`)
  - `terminal-font-reset` — mac default **⌥⌘0** (`code: "Digit0"`, `macTier: "optcmd"`)
  - Win/Linux: **no default chord** (keyless default, rebindable in Settings › Shortcuts). Use the registry's existing keyless mechanism (the `macCode: ""` pattern refines to a keyless MAC default; the mirror — keyless on Win/Linux, chord on mac — may need a small addition such as a base tier/code that resolves to keyless off-mac; implement in the registry's data-first style).
  - `scope: "global"`, `ignoreInputs: true` (chrome-level, modifier-only chord that never inserts text, like the other punch-through chrome toggles). Labels `Bigger terminal text` / `Smaller terminal text` / `Reset terminal text`, `mapLabel`s `term +` / `term −` / `term 0`.
- **Widen the `optcmd` tier** from "⌥⌘ + a letter" to also admit `Equal`, `Minus`, `Digit0`. Update the header comment and the `optcmd` description accordingly. ⌥⌘0 is free (the desktop app's host switcher uses ⌥⌘1–9; ⌥⌘H/⌥⌘I/⌥⌘←/→ are the other shell ⌥⌘ accelerators). Check that `matchesCombo`, `applyCapture`/`captureFromEvent`, `tiersCollide`, `formatCombo` (renders `⌥⌘=`, `⌥⌘−`, `⌥⌘0`), `shouldRefuseTerminalChord` (must not leak to a focused pane on mac), and the web chord table (`lib/web-chord-table.ts`, `alt: true`) all handle the three codes. Verify ⌥⌘= / ⌥⌘− are not swallowed by the desktop app's `CmdOrCtrl+Plus` / `CmdOrCtrl+-` menu accelerators (they require no Alt, so they should not match; confirm in the shell demo).
- Wire the palette actions' `shortcut` display to the bindings (remove the "deliberately no shortcut" comment at `use-global-palette-actions.ts:123`, since ⌘= / ⌘− / ⌘0 remain untouched — native zoom stays available).
- The dispatcher handlers call `increaseTerminalFont` / `decreaseTerminalFont` / `resetTerminalFont` from `useChromeDispatch`; they must work on every route that has terminals (window routes and boards).
- The Shortcuts panel lists the new rows. (Its visual key map has no ⌥⌘ layer — known, acceptable; the list shows them.)

### 5. Agent preset chooser: names only, grouped, Settings always reachable

In `components/sidebar/agent-preset-chooser.tsx` and `lib/agent-presets.ts` (`buildAgentPresetChoices`):

- **One line per row**: name only (`min-h-[32px]`, `coarse:min-h-[36px]` as today). Drop the description line from rows.
- **inherit** row keeps its target on the same line, dim, right-aligned or after the label: `inherit   → opus-nexus-kimi · workspace` (source words as `resolveAgentPreset` gives them: `workspace`, `group`, machine default; shorten "from workspace" → "workspace").
- **Grouping** with small uppercase group labels (non-focusable, `role="presentation"` or similar inside the radiogroup so arrow-key nav skips them): `inherit` first, then **Built-in** (source `shipped`), then **Repo** (source `repo`, only when present), then **Custom** (source `user`), then a divider and `none` last (dim hint `not even the default`). Within a group keep gig's order (alphabetical as listed). The `FabAgentPreset` list already carries `source` (`lib/agent-presets.ts:15,42`).
- **Descriptions** move to a side card shown on hover or keyboard focus (after ~400 ms hover; immediately on keyboard focus is fine), anchored beside the chooser, showing the preset name and its description; nothing shown when the description is empty. Use `aria-describedby` (or equivalent) so screen readers still get the description on focus.
- **Ways to Settings › Agents** (all close the chooser and call the existing `managePresets` → `openSettings(agentPresetAddress(name))`):
  - a **cog icon button** in the header row (`aria-label="Manage presets"`), right-aligned;
  - the existing **"Manage presets…"** footer, made **sticky/pinned** at the bottom of the popover (outside the scrolling list) with a keycap hint `,`;
  - the **`,` key** while focus is inside the chooser (handled in the chooser's own keydown, not a global binding; does not fire from text inputs — there are none in the chooser).
- Keep the existing note "Applies to tabs created from now on. Running tabs keep theirs." (may shorten to the first sentence).
- Keyboard contract otherwise unchanged (↑/↓ wrap over choices only, Enter/Space pick, Escape closes, initial focus on the checked choice).

### 6. Settings › Agents preset list: Built-in / Custom groups

In `components/settings-agent-presets.tsx` (`PresetList`, `presetTag`) and `components/settings-agent-preset-editor.tsx` (`sourceBadge`, ~L241):

- **Words**: `shipped` → **Built-in**, `yours` → **Custom** everywhere user-visible (list, editor badge, notes, aria-labels). `repo` → **Repo**. Internal source values (`shipped`/`user`/`repo` from gig) are unchanged.
- **Grouping**: list heading `All presets` → **`Presets`**. Rows grouped under non-focusable group headings: **`Built-in · read-only`** (with a small lock icon) first, then **`Repo · read-only`** (only when present), then **`Custom`**. Within each group keep gig's order. Arrow-key roving moves across all rows in display order, skipping headings (update `move()` to iterate the grouped display order).
- **Per-row tags removed** (the group heading carries the kind). The **`default`** tag stays on the machine default row.
- **Read-only rows are dimmed**: `text-text-secondary` at rest (custom rows `text-text-primary`); the selected read-only row still shows the accent border but keeps the dimmer text tone. Read-only = `!isEditablePresetRow(preset)`.
- **Editor header**: title `Viewing <name>` for read-only presets, `Editing <name>` for editable ones. Badge `built-in · read-only` / `repo · read-only` / `custom`. For read-only presets, show the existing read-only note plus **`Duplicate as custom`** as the editor's primary button (it opens the existing Duplicate name form — same as the current Duplicate action; no new write path).
- aria-label for rows becomes e.g. `"claude built-in read-only"`, `"opus-nexus-kimi default custom"`.

### Out of scope

- Win/Linux default chords for terminal zoom (deferred — see Why).
- Changing gig preset descriptions (user data).
- The Shortcuts panel's visual key map gaining an ⌥⌘ layer.

## Affected Memory

- `run-kit/ui/top-bar`: (modify) the View section's Terminal row (one-line label, cog → `appearance/zoom`, chord tooltips) and the new App zoom row with its desktop/browser/old-app variants; update the `terminal-font` menuOnly description.
- `run-kit/ui/terminal`: (modify) § Terminal Font Size control surfaces — mac ⌥⌘= / ⌥⌘− / ⌥⌘0 bindings on the palette actions, Win/Linux keyless default; the Zoom settings group.
- `run-kit/ui/keyboard-and-palette`: (modify) `optcmd` tier admits Equal/Minus/Digit0; the three new binding rows; `Settings: Zoom` palette entry.
- `run-kit/ui/dialogs-and-state`: (modify) Settings Appearance places (`appearance/zoom`, Zoom group with Terminal text + App zoom, `terminal-font` alias), All settings' Kept elsewhere no longer lists Overall zoom; § Agent-Preset Chooser (names only, grouping, side card, header cog, pinned footer, `,` key); Presets list (Built-in/Repo/Custom groups, dimmed read-only rows, renamed tags, Viewing/Editing title, Duplicate as custom).
- `run-kit/ui/sidebar`: (modify) chooser mount notes where they describe "Manage presets…" placement.
- `run-kit/desktop-shell`: (modify) runkitShell bridge `view.change(step)` → `view:zoom-change` IPC (isHostsSender-gated, step-validated) calling `changeAppZoom`; page-side feature detection for older apps.

## Impact

- **Frontend**: `components/top-bar.tsx` (TerminalFontMenuRow + new App zoom row), `components/settings-dialog.tsx` (Zoom group), `components/settings-all-panel.tsx` (drop Kept-elsewhere zoom entry; share the % helper), `lib/settings-address.ts` (zoom place + alias), `hooks/use-global-palette-actions.ts` (shortcut wiring, `Settings: Zoom`), `lib/keybindings.ts` (+ tests), `lib/web-chord-table.ts` if needed, `lib/shell.ts` (`changeShellZoom` + capability check), `hooks/use-shell-zoom-level.ts` (reuse), `components/sidebar/agent-preset-chooser.tsx`, `lib/agent-presets.ts`, `components/settings-agent-presets.tsx`, `components/settings-agent-preset-editor.tsx`, `components/settings-agent-preset-forms.tsx` (badge plumbing), and their colocated tests (`settings-agent-presets.test.tsx` asserts `yours` today — update to the new words).
- **Desktop app**: `app/desktop/src/preload.ts`, `app/desktop/src/main.ts`, and a node test for the handler's validation.
- **E2E / evidence** (Constitution § PR Evidence): web-UI change on desktop + mobile viewports (menu row, chooser, presets list, settings Zoom group) via `just demo`; and because `app/desktop/src/` changes, a **shell recording** (`app/desktop/tests/demo/<name>.demo.ts`) showing the menu's App zoom stepper and the Settings App zoom row changing the app zoom, plus ⌥⌘= changing only terminal text (macOS chord behaviour itself may need the `No recording: macOS-only` note if the Linux shell cannot exercise ⌥⌘ — on Linux the chord is keyless, so show the stepper path).
- **Control gallery**: if any Control primitive classes change, regenerate the control-gallery baselines (code-quality.md).
- No backend (Go) changes; no new routes; no new settings surface (Constitution IV — the Zoom group lives inside the single settings surface). Every new action is palette-reachable (Constitution V): terminal zoom (existing palette actions), app zoom (add palette actions `App zoom in` / `App zoom out` / `Reset app zoom` when the bridge is available, so the menu/settings buttons have palette parity).

## Open Questions

- None blocking. Implementation detail left to the implementer: exact mechanism for "chord on mac, keyless on Win/Linux" in the registry (data-first, following the `macCode`/`macTier` refinement style).

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Menu row label "Terminal", single line, "Font settings" link → cog icon button opening Settings | Discussed — user asked for an icon; approved the canvas ("all ok") | S:95 R:90 A:90 D:90 |
| 2 | Certain | Mac terminal-zoom chords ⌥⌘= / ⌥⌘− / ⌥⌘0 bound to the existing terminal-font palette actions | Discussed — user proposed Cmd+Alt, approved explicitly | S:95 R:85 A:85 D:90 |
| 3 | Confident | Win/Linux: no default terminal-zoom chord (palette + menu, rebindable) | Discussed — AltGr = Ctrl+Alt hazard; offered as the safe option, user said "all ok" | S:70 R:85 A:75 D:65 |
| 4 | Certain | Add desktop bridge `view.change("in"|"out"|"reset")` → `view:zoom-change`, isHostsSender-gated, calling existing `changeAppZoom` | Discussed — user approved the bridge after sizing; step not raw level | S:90 R:85 A:90 D:85 |
| 5 | Certain | App zoom row: live stepper in desktop app with bridge; read-only chord hint in browser / old app (feature-detected) | Discussed — browser zoom not page-settable; version skew noted and agreed | S:90 R:85 A:90 D:85 |
| 6 | Confident | Settings › Appearance gets a "Zoom" group (`appearance/zoom`) holding Terminal text + App zoom; `appearance/terminal-font` keeps resolving; quake opacity stays put | Canvas board 1b approved; place naming and alias are the obvious non-breaking choice | S:75 R:85 A:75 D:70 |
| 7 | Certain | Chooser rows show names only; descriptions move to a hover/focus side card | Discussed — user asked "just have name"; side card in approved canvas | S:90 R:90 A:85 D:85 |
| 8 | Certain | Chooser grouped inherit / Built-in / (Repo) / Custom / none; inherit target shown inline | Approved canvas board 2; mirrors the Settings grouping the user asked for | S:85 R:90 A:85 D:85 |
| 9 | Certain | Chooser → Settings › Agents via header cog, pinned "Manage presets…" footer, and the `,` key | Discussed — user approved `,` explicitly | S:90 R:90 A:85 D:85 |
| 10 | Certain | Presets list: shipped → Built-in, yours → Custom; built-ins grouped first, dimmed, under "Built-in · read-only" with lock; Custom last; per-row tags removed, `default` kept | User's explicit asks 3a–3c; approved canvas board 3 | S:95 R:90 A:90 D:90 |
| 11 | Confident | Repo-source presets get their own read-only group between Built-in and Custom | Raised as an "other thought" in the reply; covered by "all ok" | S:65 R:90 A:80 D:70 |
| 12 | Confident | Editor title "Viewing" (read-only) vs "Editing" (custom); "Duplicate as custom" primary button reusing the existing Duplicate form | In approved canvas board 3; no new write path | S:75 R:90 A:85 D:75 |
| 13 | Confident | New terminal-zoom bindings are `scope: global`, `ignoreInputs: true` | Matches the registry's chrome-toggle punch-through class; modifier chords never insert text | S:60 R:90 A:80 D:70 |
| 14 | Confident | Add palette actions for app zoom in/out/reset (when bridge available) and `Settings: Zoom` | Constitution V requires palette parity for every UI-reachable action | S:60 R:90 A:85 D:75 |

14 assumptions (8 certain, 6 confident, 0 tentative, 0 unresolved).
