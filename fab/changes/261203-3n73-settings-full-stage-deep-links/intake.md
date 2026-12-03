# Intake: Settings as a Full-Stage, URL-Addressable Overlay with Deep Links

**Change**: 261203-3n73-settings-full-stage-deep-links
**Created**: 2026-12-03

## Origin

Conversational. The change came out of a `/fab-discuss` session and fulfils backlog item **[3n73]**, which asked to "Promote the settings pane overlay to a linkable /settings route… needs a Constitution IV route-set amendment". The discussion kept the linkability goal and **rejected the route mechanism** in favour of a search param on an overlay, so no route-set amendment is needed. The user's raw turns:

> The setup page has gotten a LOT more meatier than what it was when we started. Is it time to make it a full page? What are the implications?

> sketch what the full viewport layout view looks like. And do both 1 and 2 (URL addressibility) in the same change.

> Also link the deep addresses from all call points (case in point - editing agents)

> Yes, proceed

"1" and "2" refer to the two options the agent proposed: (1) a full-viewport overlay instead of the `size="xl"` dialog, and (2) URL addressability via a root search param. The agent's sketch (desktop Appearance, desktop Agents, phone) was accepted as-is. It is reproduced under What Changes § 1.

## Why

**The problem.** Settings is a `Dialog` at `size="xl"`: `max-w-4xl` wide and at most `h-[min(40rem,calc(100vh-2rem))]` tall. It has five tabs and about 4.1k lines of component code (about 8.4k with tests). Content has outgrown the box:
- **Agents:** a preset list beside a role-table editor, plus Dispatch. The list-beside-editor layout is cramped inside a 4xl modal.
- **Appearance:** a 52-cell host-color grid with a strip preview, seven strip-effect preview cards and an inline theme picker.
- **Shortcuts:** about 1.1k lines on its own.

Settings also has no address. The only way in is to open it and click. Deep entry points exist, but each is a bespoke in-memory mechanism:
- `focusAgentPresetSelect()` (`lib/agent-preset-focus.ts`) uses a MutationObserver that waits up to 8 s for a DOM id.
- `requestPresetsIntent()` (`lib/agent-presets-intent.ts`) keeps a module-level pending intent with a 10 s TTL.

Surfaces that edit or show a setting in context have no link to its home in Settings. Examples: the sidebar's agent-preset chooser, the spawn dialog's preset dropdown, the host-panel color picker, and the system card's autostart row.

**If we don't fix it.** Each new setting makes the modal more cramped. Every new deep link needs another bespoke focus mechanism. Users keep reaching Settings by palette search rather than from where they are working.

**Why this approach.** A real `/settings/$tab` route was considered and rejected:
- It needs a Constitution IV route-set amendment.
- It unmounts the terminal, which breaks the live preview of theme, font, host color and strip effect on the real chrome.
- It shadows a tmux server named `settings` (`/$server` is a catch-all).
- It adds a fifth top-bar mode.

The chosen design is an overlay that fills the stage and is addressable through a root search param. It gets the room and the linkability (deep links, Back closes it, reload keeps it open) while keeping the page underneath mounted and the chrome live.

## What Changes

### 1. Full-stage overlay replaces the `size="xl"` dialog

`SettingsDialog` stops rendering through the shared `Dialog` primitive. It becomes a **stage-filling overlay**: an `absolute` overlay inside the root layout's `relative flex-1 min-h-0` main area, the region between the full-width top bar and the status bar. It is mounted once at `AppLayout`, the same layer and the same geometry contract as the quake terminal drawer (memory `run-kit/ui/routes-and-shell` § the drawer as the app shell's global overlay surface). It covers the sidebar and the page beneath. The host strip (desktop shell), top bar and status bar stay visible and live, so theme, host color, strip effect and font changes preview on the real chrome.

Desktop (≥ 1024px), Appearance tab:

```
┌ ● dev-mini ▬▬▬▬▬▬▬▬▬▬ host strip: live, shows host color + strip effect as you pick ──────────────┐
│ ☰ ◀ ▶  HexoKit ›            Tab: claude-main ▾                                 ⚙ (latched)  ⌄  │  top bar unchanged
├──────────────────────────────────────────────────────────────────────────────────────────────────┤
│ Settings                                                                              ✕  esc    │
│ ─────────────────────────────────────────────────────────────────────────────────────────────── │
│                    │                                                                            │
│   General          │  THIS HOST ──────────────────────────────── ~/.config/hexokit/config.yaml │
│ ▌ Appearance       │  Theme             [System] [Light] [Dark]                                 │
│   Agents           │                    ┌ ▣ Tokyo Night ▾ ───────────────┐                       │
│   Shortcuts        │  Host color        ▢▢▢▢▢▢▢▢▢▢▢▢▢   13 hues × 4 steps                     │
│   All settings     │                    ▢▢▢▢▢▢▢▢▢▢▢▢▢   + None                                 │
│                    │  THIS APP ──────────────────── stored in HexoKit Desktop · every host     │
│                    │  Host strip effect ┌Glow─┐┌Livery┐┌Halftone┐┌Hex mesh┐┌Scanlines┐ …       │
│                    │  On switch         [Light slides] [Slide + sweep] [Cut]                    │
│                    │  THIS DEVICE ──────────────────────────────── stored in this browser only │
│                    │  Terminal font     [−] 13px [+]  Reset                                     │
│                    │  Quake opacity     ───────────●── 95%                                      │
│   ~200px rail      │  ← rows capped at ~max-w-3xl so labels and controls don't drift apart →    │
├──────────────────────────────────────────────────────────────────────────────────────────────────┤
│ status bar: live                                                                                 │
└──────────────────────────────────────────────────────────────────────────────────────────────────┘
```

Desktop, Agents tab (full width; Presets becomes a real list-beside-editor split):

```
│   General          │  AGENTS ───────────────────────────────────── ~/.config/gig/ · machine-wide │
│   Appearance       │  ┌ Use a preset ─────────────────────────────────────────────────────────┐ │
│ ▌ Agents           │  │ Machine default   [ claude-default ▾ ]                                 │ │
│   Shortcuts        │  └────────────────────────────────────────────────────────────────────────┘ │
│   All settings     │  ┌ Presets ─────────────────────────────────────────────────── [+ New] ──┐ │
│                    │  │ ▌claude-default  built-in │ claude-default · built-in, read-only  ⧉ Dup │ │
│                    │  │  codex-review             │ role      cli      model         effort    │ │
│                    │  │  kimi-cheap               │ session   claude   opus-5-5      high      │ │
│                    │  │                           │ apply     claude   sonnet-5-5    medium    │ │
│                    │  │                           │ review    codex    gpt-…         high      │ │
│                    │  └───────────────────────────┴────────────────────────────────────────────┘ │
│                    │  ┌ Dispatch ────────────────────── fab-kit · ~/.fab-kit/config.yaml ─────┐ │
│                    │  │ Mode  [pane] [native] [headless]   Column width  45%   Reap done  ●   │ │
│                    │  └────────────────────────────────────────────────────────────────────────┘ │
```

Phone (375px). One code path: the existing `min-[480px]:` breakpoint still turns the rail into the horizontal strip.

```
┌─────────────────────────────┐
│ ☰ +▾        Host      ⚙  ⌄ │  top bar stays
├─────────────────────────────┤
│ Settings                ✕   │
│ General ▌Appearance  Agents ›│  scrollable tab strip
│─────────────────────────────│
│ THIS HOST                   │
│ Theme                       │
│ [System] [Light] [Dark]     │
│ …                           │
└─────────────────────────────┘
```

Concrete rules:
- **Header row:** the title "Settings" and a ✕ close button (`aria-label="Close settings"`). Escape closes. The existing text-field vocabulary is kept: the first Escape cancels an in-progress edit, the second closes.
- **Tab rail:** about 200px wide at `min-[480px]:` and up. Below 480px it is the existing horizontal scrollable strip. The single `role="tablist"`, roving tabindex and arrow-key navigation are unchanged, and `SETTINGS_TABS` stays the order source: General, Appearance, Agents, Shortcuts, All settings.
- **Width per tab:** General and Appearance cap their preference-row column at about `max-w-3xl`. Agents, Shortcuts and All settings use the full stage width. Each tab panel keeps its own `overflow-y-auto`.
- **Agents Presets layout:** with the extra width, Presets lays the preset list and the editor side by side (list about 220–260px, editor taking the rest). It stacks below about 720px.
- **Top bar:** unchanged, except the gear chip (`SettingsGearButton`) shows the latched/pressed state (`aria-pressed`, Control primitive latch) while Settings is open.
- **Occlusion:** the overlay MUST call `useOccludes("modal", true)` while mounted. `Dialog` did this before, and without it the desktop shell's native `WebContentsView` web tiles paint over Settings (`lib/overlay-presence.ts`).
- **Focus:** reuse `useFocusTrap` (`hooks/use-focus-trap.ts`, the hook `Dialog` uses) for focus-first-on-mount and Tab wrap. On close, focus returns to where it was before opening, or to the terminal per the focus-ownership rules.
- **Stacking:** dialogs opened from inside Settings (the GUI off-confirm, the GUI restart confirm, preset delete confirm bars) must still stack above it. The overlay's z-index sits below `Dialog`'s `z-40` layer.
- **Mounting:** `SettingsDialogBody` keeps mounting only while open, so per-open fetches still run on mount. The lazy import is kept.
- **Cleanup:** remove `Dialog`'s now-consumerless `size="xl"` variant and the already-consumerless `lg` variant (`components/dialog.tsx`).

### 2. URL addressability: the `?settings=` search param

Open state and location move from `SettingsDialogContext` component state into a root search param:

```
?settings=<tab>[/<section>[/<item>]]
```

- Declared in `validateSearch` on the pathless `app-layout` route (`router.tsx`, id `"app-layout"`), so it is valid on every route: `/`, `/$server`, `/$server/$window`, `/board/$name` and Not Found. The terminal route's `validateTerminalSearch` (`lib/router-url.ts`) must not drop it. It already owns keys `view`, `panel`, `layout`, `from`, `pop` and `tab` (the console tab), so the param is named `settings` to avoid the existing `tab` key.
- Validation: the tab segment must be one of `general | appearance | agents | shortcuts | all`; anything else normalises to `general`. Section and item segments pass through as strings and are resolved by the target tab at arrival (§ 3).

History semantics:

| Action | URL effect | History |
|---|---|---|
| Open (any opener) | set `settings=<address>`, preserving all other search params | **push**, so Back closes |
| Switch tab, or move to another section while open | update `settings` | **replace**, so Back does not step through tabs |
| Close (✕, Escape) | remove `settings` | **replace** |
| Back while open | browser pops to the pre-open entry, closing Settings | — |
| Reload, or open a shared link | Settings opens at that address | — |
| Unknown tab (`?settings=xyz`) | General | — |
| Unresolvable section or item | the tab's top; never an error | — |

Caller API stays stable. `openSettings(address?)`, `closeSettings()`, `setActiveTab(tab)`, `isOpen` and `activeTab` keep their names. `SettingsDialogContext` (`contexts/settings-dialog-context.tsx`) becomes a thin adapter that reads and writes router search. `openSettings` widens from `SettingsTab` to an address. `openSettings()` with no argument still lands on `general` when closed and is a no-op that keeps the current location when already open. The `shortcuts-overlay` three-state toggle maps directly onto the URL: closed → open on `shortcuts`; open on `shortcuts` → close; open elsewhere → `shortcuts`.

Constraint: Settings stays a per-viewer, ephemeral overlay (Constitution IV). The URL is the only carrier of its state: no localStorage, tmux or config writes for open state or location.

### 3. Deep-address grammar and arrival behavior

| Address | Lands on |
|---|---|
| `general` | General tab, top |
| `general/instance-name`, `general/ssh-host`, `general/mcp`, `general/autostart`, `general/openai-mcp`, `general/notifications`, `general/easter-eggs` | that row |
| `appearance/theme`, `appearance/host-color`, `appearance/strip`, `appearance/terminal-font`, `appearance/quake` | that row |
| `agents/default` | the machine-default preset dropdown (`AGENT_PRESET_SELECT_ID`) |
| `agents/presets` | the Presets list |
| `agents/presets/new` | the New preset form |
| `agents/presets/<preset-name>` | that preset selected, editor open |
| `agents/dispatch` | the Dispatch section |
| `shortcuts/<actionId>` | that binding's row (e.g. `shortcuts/quake-terminal`) |
| `all/<config.key>` | the All-settings registry row (e.g. `all/gui.enabled`), with the table's search pre-filled to the key |

**Arrival:** once the target tab's content has loaded, the addressed section or row scrolls into view, its first focusable control takes focus, and the row gets a brief accent flash (about 600ms). There is no flash under `prefers-reduced-motion`. Each tab resolves its own anchors through a small declarative mechanism. One suggested shape: rows carry `data-settings-anchor="<section>[/<item>]"`, and a shared resolver waits for tab load, which replaces the MutationObserver pattern.

**Places, not actions.** URLs name places only. `new` counts as a place (a form you can sit on). Rename, duplicate and delete are **not** addressable: they stay one-shot in-memory intents layered on `agents/presets/<name>`, so a reloaded or shared link never lands in a rename form or a delete confirm.

**What it replaces:**
- `focusAgentPresetSelect()` (`lib/agent-preset-focus.ts`) is retired in favour of `agents/default`.
- `requestPresetsIntent()` (`lib/agent-presets-intent.ts`) loses its `focus` and `new` variants, which become `agents/presets` and `agents/presets/new`. Only `duplicate | rename | delete` with a name remain as the one-shot intent.

### 4. Re-point every existing opener at its address

| Call point | File | Address |
|---|---|---|
| Top-bar gear chip `SettingsGearButton`, and the chevron App-section "Settings" row `SettingsMenuRow` | `components/top-bar.tsx` (~L3266, ~L3285) | `general` (tab-less opener semantics kept) |
| `settings-open` chord, and `Settings: Open` palette entry | `app.tsx` keybinding handlers, board key handlers, `hooks/use-global-palette-actions.ts` | `general` (tab-less) |
| Chevron "Keyboard shortcuts" row | `components/top-bar-overflow-menu.tsx` (~L211) | `shortcuts` |
| `shortcuts-overlay` chord, and `Help: Keyboard Shortcuts` | `use-global-palette-actions.ts` (~L168) | `shortcuts` (three-state toggle) |
| `Settings: Appearance` / `Settings: Agents` / `Settings: All` | `use-global-palette-actions.ts` | `appearance` / `agents` / `all` |
| `Settings: Agent preset…` | `use-global-palette-actions.ts` (~L229) | `agents/default` |
| `Settings: Agent presets` / `Settings: New agent preset…` | `lib/palette/agent-presets-settings.ts` | `agents/presets` / `agents/presets/new` |
| `Settings: Duplicate`/`Rename`/`Delete agent preset…` | `lib/palette/agent-presets-settings.ts` | `agents/presets/<name>` plus the one-shot intent |

### 5. New in-context deep links

Each new link is a visible control on the surface. Each also needs a command-palette twin (Constitution V: every action reachable by a UI control is registered in the palette), unless an existing `Settings: …` entry already reaches the same address.

| Surface | File | Link | Address |
|---|---|---|---|
| Agent preset chooser popover (tab, group and workspace cards) | `components/sidebar/agent-preset-chooser.tsx` | footer row "Manage presets…" | `agents/presets/<own preset, else the inherited one>`; `agents/presets` when neither resolves |
| Preset line on group and workspace cards | `components/sidebar/agent-preset-card.tsx` | the preset name, including the `(unknown)` state | `agents/presets/<name>` (an unknown name falls back to the list per § 3) |
| Spawn agent dialog, Agent preset dropdown | `components/spawn-agent-dialog.tsx` | an "Edit presets" link beside the dropdown | `agents/presets/<selected, else inherited>` |
| Host panel's host-color picker | `components/sidebar/host-panel.tsx` / `components/host-swatch-popover.tsx` | "More in Settings" | `appearance/host-color` |
| System card autostart row | `components/system-card.tsx` | link to its Settings twin | `general/autostart` |
| Top-bar theme selector modal | `components/theme-selector.tsx` | "Theme settings" | `appearance/theme` |
| Terminal font control (top bar / chevron menu) | `components/top-bar.tsx` | "Font settings" | `appearance/terminal-font` |
| Open-in-app when `ssh_host` is unset (falls back to `user@hostname`) | `lib/open-in-app.ts`, `components/top-bar.tsx` (Open control) | "Set SSH host" affordance | `general/ssh-host` |
| GUI palette group | `lib/palette/gui.ts` | `GUI: Settings` entry | `all/gui.enabled` |
| OpenAI MCP palette group | `lib/palette/openai-mcp.ts` | `OpenAI MCP: Settings` entry | `general/openai-mcp` |
| Desktop titlebar strip menu (to confirm) | `components/desktop-shell/titlebar-strip.tsx` | "Strip appearance…" row, only if the menu has a natural slot | `appearance/strip` |

Opening Settings from inside a popover or dialog (chooser, spawn dialog, theme selector, swatch popover) closes that surface first, then pushes the address.

### 6. Constitution and docs

- **Constitution IV** (`fab/project/constitution.md`): add a clarifying sentence to the settings carve-out. The single settings surface MAY be URL-addressable through a search param (`?settings=`) on any route, but it is an overlay, not a route, so the fixed route set is unchanged. Bump the version from 2.3.0 to 2.4.0 (MINOR) and set Last Amended to the amendment date.
- **PR evidence** (Constitution § PR Evidence): Before/After `just demo` recordings on desktop and mobile covering:
  - opening from the gear
  - deep-linking from the preset chooser's "Manage presets…" to a named preset
  - Back closing Settings
  - reload keeping the location
  
  Add a shell-lane recording (spec under `app/desktop/tests/demo/`), because the change touches the native web-tile occlusion path: Settings opened over a native web tile must hide the tile.

## Affected Memory

- `run-kit/ui/dialogs-and-state`: (modify) § Settings Dialog. The dialog becomes a stage-filling overlay; covers `?settings=` state, the deep-address grammar, the places-not-actions rule, the overlay-presence registration moving off `Dialog`, and the `Dialog` size variants losing `xl`/`lg`. Agents-tab notes change: the intent store narrows, `focusAgentPresetSelect` is retired, and the list-beside-editor layout is added. Design Decisions gets search-param-not-route (with the rejected `/settings` route), stage-fill vs whole-window, and places-not-actions.
- `run-kit/ui/routes-and-shell`: (modify) the `app-layout` route's `validateSearch` and the `settings` search key; the stage overlay inventory (Settings beside the quake drawer).
- `run-kit/ui/keyboard-and-palette`: (modify) Settings palette entries and chords now target addresses; the new palette twins for in-context links.
- `run-kit/ui/sidebar`: (modify) the agent-preset chooser's "Manage presets…" footer; the card preset line as a link.
- `run-kit/ui/top-bar`: (modify) the gear's latched state while open; the theme selector and font-control links; the "Set SSH host" affordance on the Open control.

## Impact

- **Frontend only.** No backend, API or daemon changes. No new config keys.
- **Main files:**
  - `components/settings-dialog.tsx`, `contexts/settings-dialog-context.tsx`, `components/dialog.tsx`
  - `router.tsx` (`app-layout` `validateSearch`), `lib/router-url.ts`
  - `app.tsx` (mount point)
  - `components/settings-agents-panel.tsx`, `settings-agent-presets.tsx`, `settings-agent-preset-editor.tsx` (anchors, layout)
  - `settings-all-panel.tsx` (row anchor and search pre-fill), `settings-shortcuts-panel.tsx` (row anchors)
  - `lib/agent-preset-focus.ts` (retire), `lib/agent-presets-intent.ts` (narrow)
  - `hooks/use-global-palette-actions.ts`, `lib/palette/agent-presets-settings.ts`, `lib/palette/gui.ts`, `lib/palette/openai-mcp.ts`
  - `components/top-bar.tsx`, `top-bar-overflow-menu.tsx`, `theme-selector.tsx`
  - `components/sidebar/agent-preset-chooser.tsx`, `sidebar/agent-preset-card.tsx`, `sidebar/host-panel.tsx`, `host-swatch-popover.tsx`, `spawn-agent-dialog.tsx`, `system-card.tsx`, possibly `desktop-shell/titlebar-strip.tsx`
- **Tests:**
  - Rewrite and extend `components/settings-dialog.test.tsx` (about 1.3k lines), `settings-agents-panel.test.tsx`, `settings-agent-presets.test.tsx`, and the palette-action tests.
  - Add unit tests for the address parser/serializer and the history semantics.
  - Update the Settings e2e specs under `app/frontend/tests/e2e/`: deep link on load, Back closes, reload persists, in-context links land on the right row, mobile strip.
  - If the Control primitive's classes change, the control-gallery baselines may need regenerating.
- **Desktop shell:** no `app/desktop/src/` changes are expected, but the native web-tile occlusion path is exercised, so it needs a shell demo recording.
- **Constitution:** IV clarification, 2.3.0 → 2.4.0.
- **Backlog:** this change closes [3n73] (linkable settings) by a different mechanism than the item named (a search param, not a `/settings` route).

## Open Questions

- Does the desktop titlebar strip menu have a natural slot for an "Strip appearance…" row (`appearance/strip`), or should that address be reachable only from the palette and Settings itself?
- When the quake terminal drawer is open and Settings opens, should Settings close the drawer or stack above it?

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Settings stays an overlay; no `/settings` route and no route-set amendment | Discussed: user picked options 1+2 (full-stage overlay + search param) over a real route; route costs (Constitution IV amendment, terminal unmount, `/$server` shadowing, 5th top-bar mode) were laid out | S:90 R:70 A:90 D:90 |
| 2 | Certain | Overlay fills the stage (between top bar and status bar), mounted at AppLayout like the quake drawer; chrome stays live | Discussed: sketch accepted with "stage, not whole window" so theme/host color/strip effect preview on real chrome | S:85 R:75 A:85 D:85 |
| 3 | Certain | Both the overlay and URL addressability ship in ONE change, plus deep links from all call points | User: "do both 1 and 2 … in the same change" and "Also link the deep addresses from all call points" | S:95 R:70 A:90 D:95 |
| 4 | Confident | Address grammar `?settings=<tab>[/<section>[/<item>]]` with the section/item vocabulary listed in § 3 | Presented to the user in discussion and accepted ("Yes, proceed") | S:85 R:70 A:80 D:80 |
| 5 | Certain | URLs name places, not actions: `new` is addressable; rename/duplicate/delete stay one-shot intents | Recommended in discussion and accepted; a shared/reloaded link must never land in a delete confirm | S:80 R:80 A:85 D:85 |
| 6 | Confident | History: open = push, tab/section change = replace, close = replace (remove param) | Presented in discussion table and accepted; standard overlay-in-URL pattern | S:75 R:85 A:75 D:70 |
| 7 | Certain | Caller API (`openSettings`/`closeSettings`/`isOpen`/`activeTab`) stays; context becomes an adapter over router search | Discussed; minimizes churn across ~10 call sites | S:80 R:85 A:85 D:85 |
| 8 | Certain | The overlay registers `useOccludes("modal", true)` and reuses `useFocusTrap` itself | `Dialog` provided both; without occlusion the shell's native web tiles paint over Settings (overlay-presence memory) | S:75 R:85 A:95 D:90 |
| 9 | Certain | Search key named `settings`, declared on the pathless `app-layout` route's `validateSearch` | Terminal route already owns `tab` (console tab) and `view/panel/layout/from/pop`; app-layout is the every-route layer | S:70 R:85 A:90 D:85 |
| 10 | Confident | Preference tabs cap rows at ~max-w-3xl; Agents/Shortcuts/All use full width; Presets gets list-beside-editor split stacking below ~720px | From the accepted sketch; exact breakpoint value is an implementation detail | S:70 R:90 A:70 D:65 |
| 11 | Confident | Arrival = scroll into view + focus first control + ~600ms accent flash, none under reduced motion | Proposed in discussion, accepted; matches existing reduced-motion conventions | S:70 R:90 A:75 D:70 |
| 12 | Confident | Retire `focusAgentPresetSelect()`; narrow `PresetsIntent` to duplicate/rename/delete | Follows from the grammar (`agents/default`, `agents/presets[/new]`) as discussed | S:75 R:80 A:80 D:75 |
| 13 | Confident | In-context link inventory per § 5, each with a palette twin unless an existing entry reaches the address | Inventory presented in discussion and accepted; Constitution V requires palette parity | S:75 R:80 A:75 D:70 |
| 14 | Confident | Opening Settings from a popover/dialog closes that surface first | Avoids stacked occluders over the stage overlay; conventional | S:50 R:85 A:70 D:70 |
| 15 | Confident | Constitution IV gets a clarifying sentence; MINOR bump 2.3.0 → 2.4.0 | Discussed; clarification adds permitted behavior (MINOR), not a route-set change | S:75 R:85 A:75 D:70 |
| 16 | Confident | Remove `Dialog`'s `xl` and `lg` size variants | `xl` loses its only consumer; `lg` is already consumerless per memory | S:65 R:85 A:85 D:75 |
| 17 | Confident | Change uses backlog ID 3n73 and closes it | 3n73's goal (linkable settings) is met; mechanism differs by explicit decision | S:65 R:70 A:75 D:70 |
| 18 | Confident | Titlebar strip menu gets an `appearance/strip` row only if it has a natural slot | User asked for "all call points"; the menu's structure wasn't confirmed in discussion | S:50 R:85 A:40 D:45 |
| 19 | Confident | When the quake drawer is open, opening Settings closes the drawer | Not discussed; both use the stage; closing avoids two stacked stage overlays | S:30 R:85 A:50 D:45 |
| 20 | Confident | PR evidence includes desktop + mobile web recordings and a shell-lane recording | Constitution § PR Evidence; the occlusion path is shell-observable | S:70 R:85 A:80 D:70 |

20 assumptions (7 certain, 13 confident, 0 tentative, 0 unresolved).
