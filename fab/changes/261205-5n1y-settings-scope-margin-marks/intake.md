# Intake: Settings Panel Shows Where Each Value Is Stored (Treatment C — Margin Marks)

**Change**: 261205-5n1y-settings-scope-margin-marks
**Created**: 2026-12-05

## Origin

Dispatched by `/fab-proceed` (promptless, defer-and-surface) with a description synthesized from a design discussion. The user's request was: *"make it clear on the settings panel which properties get stored where — App vs Host"*. A design study was produced and committed to the worktree as `docs/wiki/settings-scope-studies.html` (plus a new row for it in `docs/specs/index.md`). The study holds a live mock of the Settings overlay with three treatments — **A** named headings, **B** row tags, **C** margin marks — a scope strip, a desktop-app/browser switch, a wording table, a full inventory of settings by store, and a § Decisions list dated 2026-12-05. **The user reviewed the study and chose treatment C.** The study is the design authority for this change; this intake records the decisions and the places where the real code differs from the mock.

User decisions (not open for reinterpretation):

1. **Treatment C ships: margin marks, with the strip.** Rows grouped by topic (not by store). Each row carries a mark in its left margin and a rail running down the margin: host = the host's colour square + a solid rail in the host colour; app = the hexagon mark + a double rail; only here = a dashed circle + a dotted rail. A and B are not built.
2. **A strip under the Settings title**: one cell per place — the app, the host under its real name, "Only here" — each with mark, name, role and one-line meaning. Clicking a cell dims every row stored elsewhere; clicking it again clears the dimming. In a browser: two cells (the host and "This browser"); no app cell.
3. **"Only here"** names values kept for one host inside the desktop app ("saved for {host} inside this app · not shared"). In a browser the same group is **"This browser"** ("saved in this browser for {host} · not shared"). "This device — stored in this browser only" goes away.
4. Host wording: "{host name} · this host — saved on {host} · same on every device that opens it". App wording: "HexoKit Desktop · this app — saved on this computer · same on every host".
5. **All settings gains a "Stored in" column** and lists app values that have no row (overall zoom, sidebar open, sidebar width) as read-only lines saying where they are changed from.
6. **Agents heading and Notifications sublabel corrected** per the study's wording table. Shortcuts tab carries the same scope marking as every other tab, not only a footer.
7. **Out of scope**: moving notifications and quake terminal opacity into the app store (the very next change — here they stay where they are and are marked "Only here"); keybindings and macros (stay per host); any new setting; any change to where a value is stored.

Rejected alternatives (from the study): **A** (named headings grouped by store — smallest change and the study's own recommendation, but rows about one topic split across groups, e.g. terminal font under app and quake opacity under only-here); **B** (row tags — the same tag repeated down every run of rows reads as noise).

## Why

HexoKit keeps settings in three places:

- **The host** — `~/.config/hexokit/config.yaml` via the `internal/settings` registry, plus host-side files HexoKit fronts (gig's `~/.config/gig/`, fab-kit's machine config, the daemon state dir for the OpenAI API key). Same on every device that opens the host.
- **The desktop app** — `<userData>/prefs.json` (`app/desktop/src/prefs.ts`: `strip.effect`, `strip.motion`, `view.zoomLevel`, `viewer.terminalFontSize|sidebarOpen|sidebarWidth`). Follows the viewer across every host opened in that app.
- **Per-origin localStorage** — one host inside one app or one browser (`hexokit-shell-notifications`, `hexokit-quake-terminal-opacity`, `hexokit-keybindings`, `hexokit-macros`, and in a browser or older shell `hexokit-terminal-font-size` and the sidebar keys). Inside the shell every host is its own origin, so these change when you switch hosts.

The user now moves across several hosts in one desktop app and has app settings that follow them next to settings that belong to a host. Today the Settings overlay signals scope only through `ScopeHeading` groups (10px uppercase label, grey hint right-aligned on the same baseline, no icon, no name), and several statements are wrong or missing (verified against the code):

- `GeneralPanel` and `AppearancePanel` (`settings-dialog.tsx`) render `ScopeHeading label="This device" hint="stored in this browser only"` — also inside the desktop app, where those values are per host (per-origin localStorage), not per browser.
- `NotificationsControl` sublabel is `"OS notifications from this app"` in the shell — but the flag is `localStorage["hexokit-shell-notifications"]` (`lib/shell-notifications.ts`), i.e. per host.
- `TerminalFontControl` appends `", stored in this browser only"` to its sublabel when not app-wide — redundant once the row carries a mark (not in the original description; found in code).
- `settings-agents-panel.tsx` renders `ScopeHeading label="Agents" hint={GIG_CONFIG_HINT}` with `GIG_CONFIG_HINT = "~/.config/gig/ · machine-wide"` — but Dispatch lives in fab-kit's machine config, a different file.
- `settings-shortcuts-panel.tsx` states storage only in its footer: "app & custom bindings are stored in this browser (localStorage · hexokit-keybindings) · tmux keys are read live from the server".
- `SettingsAllPanel` renders registry (host) keys only, so app values with no row (overall zoom, sidebar open/width) appear nowhere.

If not fixed, a value that does not follow the user to another host (or that does) reads as a bug, and the panel actively misstates where several values live. Treatment C was chosen over A/B for how it looks: topic grouping keeps related rows together, and the margin marks make runs of one scope read as one block without repeating words.

## What Changes

### 1. One shared scope vocabulary

A typed closed set and pure info function, e.g. `app/frontend/src/lib/settings-scope.ts`:

```ts
export const SETTING_SCOPES = ["host", "app", "local"] as const;
export type SettingScope = (typeof SETTING_SCOPES)[number];
export type SettingsSurface = "shell" | "browser";

export type ScopeInfo = {
  name: string;          // "ws-02" | "HexoKit Desktop" | "Only here" | "This browser"
  role: string;          // "this host" | "this app" | ""
  hint: string;          // one-line meaning (wording below)
  accessibleName: string; // the mark's accessible name
};
export function scopeInfo(scope: SettingScope, ctx: { surface: SettingsSurface; hostName: string }): ScopeInfo;
```

Exact wording (from the study's wording table and `scopeInfo()` in the mock; `{host}` = the host's display name):

| Scope | Desktop app | Browser |
|-------|-------------|---------|
| host | name `{host}`, role `this host`, hint `saved on {host} · same on every device that opens it` | same |
| app | name `HexoKit Desktop`, role `this app`, hint `saved on this computer · same on every host` | not shown |
| local | name `Only here`, hint `saved for {host} inside this app · not shared` | name `This browser`, hint `saved in this browser for {host} · not shared` |

Strip cells render the name uppercase in the mock (`WS-02 · this host`, `HEXOKIT DESKTOP · this app`, `ONLY HERE`, `THIS BROWSER`).

Accessible names (the mark must not be colour-only — shape differs per scope, and each mark carries a name): host `Stored on {host} (this host)`; app `Stored in HexoKit Desktop (this app)`; local `Stored only here, for {host} in this app` / `Stored in this browser, for {host}`.

One mark component (e.g. `components/settings-scope-mark.tsx` → `ScopeMark`), shapes from the study CSS (`.mk.*`, 11×11px):

- **host** — rounded square (radius 3px) filled with the host colour, 1px border `color-mix(fg 35%)`.
- **app** — hexagon: `clip-path: polygon(50% 0, 95% 25%, 95% 75%, 50% 100%, 5% 75%, 5% 25%)` filled with the foreground colour.
- **local** — circle with a 1.5px dashed border in the secondary text colour.

Rails (study `.row.gut::before`): row gets `padding-left: 22px`; a pseudo-element at `left: 6px` spanning the row height: host `border-left: 3px solid <host colour>`; app `3px double <fg>` (starting below the hexagon, `top: 28px`); local `2px dotted <secondary>`. The mark sits absolutely at `left: 1px; top: 12px`, with a 2px ring in the background colour so it punches through the rail. Consecutive rows of the same scope therefore read as one continuous rail.

### 2. Where marks live in the component tree

- `PreferenceRow` (`components/text-setting-core.tsx`) gains an optional `scope?: SettingScope` prop. When set it renders the gutter padding, the rail and the `ScopeMark`; when absent the row renders as today (no mark, no rail — the rail breaks). Every curated row in General and Appearance passes its scope.
- A `SettingsScopeProvider` mounted inside `SettingsDialogBody` supplies `{ surface, hostName, hostColor, appAvailable, spotlight, setSpotlight }` so deep components (Agents sections, Shortcuts rows, All-settings rows) read the same values without prop drilling:
  - `surface` = `isShell() ? "shell" : "browser"` (`lib/shell.ts`).
  - `hostName` = `useInstanceName().displayName` (instance name, else the health-reported hostname; `contexts/instance-name-context.tsx`).
  - `hostColor` = `useInstanceAccent().stripeHex` (`contexts/instance-accent-context.tsx`); `null` (host colour **None**) falls back to a neutral fill (secondary text colour) — the square shape still identifies the scope.
  - `appAvailable` = shell AND (`useStripPrefs().canSet` OR `useViewerPrefs().confirmed !== null`) — i.e. at least one app-scoped value exists in this shell.
- Terminal font size and sidebar open/width are scope **app** when `useViewerPrefs().confirmed !== null`, else **local** (the existing `appWide` rule in `AppearancePanel`).
- Agents and Shortcuts have their own row components; they consume the same `ScopeMark` and rail styling (a shared class helper or a small `ScopeGutter` wrapper), never per-panel copies.

### 3. The strip under the Settings title

Rendered between the title bar (`h2#settings-title` + Close) and the tab rail/panel body, spanning the dialog width (study `.legend`: `grid-template-columns: repeat(auto-fit, minmax(190px, 1fr))`, 1px gaps on the line colour, cells on the card colour).

- Cell order: desktop app `app, host, local` (app cell only when `appAvailable`); browser `host, local`.
- Each cell: `ScopeMark` + name (uppercase) + ` · role` + the one-line hint underneath.
- Each cell is a toggle button (`aria-pressed`). Clicking/Enter/Space sets the **spotlight** to that scope; activating the pressed cell clears it. While a spotlight is set, every row (and every All-settings line) whose scope differs is dimmed (`opacity ≈ .28`, study `.row.dim`); rows with no scope are dimmed too. Dimmed rows stay interactive and focusable — dimming is visual only. No transition under `prefers-reduced-motion`.
- Spotlight state lives with the open dialog: it persists across tab switches while Settings is open and resets when Settings closes. It is not part of the `?settings=` address.
- Pressed styling: study `.lg[aria-pressed=true]` = `color-mix(green 14%, card)`. Use existing tokens/classes; do **not** change classes emitted by the Control primitive (`components/control.tsx`), so the control-gallery screenshot baselines are not affected.
- **Narrow widths** (dialog stacks below 480px): the strip renders as one compact horizontal row of cells (mark + name only); the hint line is visually hidden but kept as the cell's accessible description. The rail keeps its 22px gutter and spans the stacked label-above-control row.

**Constitution V — a user-decided exception for this one control ("Strip only").** The strip cells are real buttons: reachable by Tab, toggled by Enter/Space, with `aria-pressed` exposing the pressed state. That is the whole of the spotlight's interface. **No command-palette entries are added for it, and there is no palette-parity test for it.** The user was shown that Constitution V requires every user-facing action reachable from a UI control to be registered in the palette too, and that this option is "simpler, but an exception to the project rule", and chose it. The reasoning: the dimming is a transient view filter inside the settings surface. It changes nothing, is not persisted, is not in the URL, and lasts only while the dialog is open. No constitution amendment is proposed. **Review must treat the missing palette entries as decided, not flag them as a Constitution V violation. Hydrate must record the exception as a Design Decision in memory** (`run-kit/ui/dialogs-and-state`). Because no palette entry reads the spotlight, its state can live inside the dialog body (the `SettingsScopeProvider`). It does not need to be in `SettingsDialogContext`.

**Constitution IV.** This restyles the single registry-driven settings surface; no new route, page or second surface.

### 4. Topic groups and per-row scope, tab by tab

Topic headings reuse the existing `ScopeHeading` markup with the topic as label and an empty hint (it already supports `hint=""`, used by the All-settings category headers). Every real row is placed:

**General** (rows reorder; anchors in `SETTINGS_PLACES` still resolve by `data-settings-anchor`, so addresses are unaffected):

| Topic | Row | Scope |
|-------|-----|-------|
| Identity | Instance name (`instance_name`) | host |
| Identity | SSH host (`ssh_host`) | host |
| Connections | MCP endpoint (display-only, derived from the page origin) | none |
| Connections | ChatGPT connector (`openai_mcp.enabled`) | host |
| Connections | Tunnel ID (`openai_mcp.tunnel_id`) | host |
| Connections | API key (write-only; daemon state dir, 0600) | host |
| Connections | Connector status (live `openai-mcp` stream) | none |
| Daemon | Daemon autostart (read-only; the host's service manager state) | host |
| Behaviour | Auto-name tabs (`auto_name`) | host |
| Behaviour | Easter eggs (`easter_eggs`) | host |
| Notifications | Notifications (`hexokit-shell-notifications` in the shell / Web Push subscription in a browser) | local |


Notifications sublabel: shell `OS notifications for {host}`; browser `Web Push to this browser for {host}` (replaces `OS notifications from this app` / `Web Push to this browser`).

**Appearance:**

| Topic | Row | Scope |
|-------|-----|-------|
| Theme and colour | Theme (`theme` · `theme_dark` · `theme_light`) | host |
| Theme and colour | Host color (`instance_color`) | host |
| Titlebar | Host strip effect (`strip.effect`) — shell with `useStripPrefs().canSet` only | app |
| Titlebar | On switch (`strip.motion`) — same gate | app |
| Terminal | Terminal font size (`viewer.terminalFontSize` / `hexokit-terminal-font-size`) | app if viewer prefs confirmed, else local |
| Terminal | Quake terminal opacity (`hexokit-quake-terminal-opacity`) | local |

`SettingsAppPrefs` (`components/settings-strip-prefs.tsx`) stops rendering its own `This app` `ScopeHeading`/section; its strip rows move under the Titlebar topic and Terminal font moves under Terminal. `TerminalFontControl` sublabel drops `", stored in this browser only"` (stays `8–24px`).

Each stored row shows its storage key as the `PreferenceRow` `meta` line (as the study's C mock does on every stored row, and as the strip rows already do), e.g. `instance_name`, `openai_mcp.tunnel_id`, `hexokit-quake-terminal-opacity`, `viewer.terminalFontSize`.

**Agents** (`settings-agents-panel.tsx`): the existing three `SettingsSection` boxes (`settings-agents-shared.tsx`) — **Use a preset**, **Presets**, **Dispatch** — are the topic groups (the study mock's "Presets · Dispatch" collapses Use a preset into Presets; the real panel's boxes already group by topic). The `ScopeHeading label="Agents" hint={GIG_CONFIG_HINT}` and the `GIG_CONFIG_HINT` constant are removed. Every box is host scope: the mark + rail sit on the box's left margin and run its full height (the preset list/editor grid is not row-shaped). Use a preset and Presets name `~/.config/gig/` in the header; Dispatch names fab's reported machine-config path from `FabConfigDocument.systemPath` (returned by `GET /api/fab-config`, `internal/fabsysconfig`), abbreviated with `~` — **not** a hard-coded `~/.fab-kit/config.yaml` (see Code corrections). Dispatch's `PreferenceRow`s keep their existing `meta` key lines (`dispatch.mode` etc.). When gig or fab is not installed, the not-installed lines keep the box's host mark.

**Shortcuts** (`settings-shortcuts-panel.tsx`): the panel's existing `[ SECTION ]` heads (`SectionHead`) are the topic groups (study mock: "Bindings"). Marks:

- Rebindable binding rows in GLOBAL / TERMINAL / other scope sections → **local** (an override lands in `localStorage["hexokit-keybindings"]`, per origin).
- CUSTOM macro rows → **local** (`hexokit-macros`).
- TMUX locked rows → **host** (read live from the host's tmux server; HexoKit stores nothing).
- Shell-owned locked rows (accelerators in the desktop shell menu) → no mark (not stored).
- The keyboard map grid and toolbar carry no marks.
- The footer's storage sentence ("app & custom bindings are stored in this browser (localStorage · hexokit-keybindings) · tmux keys are read live from the server") is removed; **reset all** stays.

**All settings** (`settings-all-panel.tsx`): the real tab is a list of editable registry rows (`RegistryRow`) grouped under category `ScopeHeading`s with a search field — not the table in the study mock. Every registry row carries the **host** mark + rail (every registry key lives in the host's `config.yaml`); "Stored in" is shown by the mark on those rows. A new trailing read-only group (e.g. "Kept elsewhere") lists the values with no row of their own, each with its value, a `Stored in` label (mark + scope name) and `Changed from`:

| Line | Scope | Changed from | Shown |
|------|-------|--------------|-------|
| Overall zoom | app | View menu | shell only |
| Sidebar open | app if viewer prefs confirmed, else local | the sidebar toggle button | always |
| Sidebar width | app if viewer prefs confirmed, else local | drag the sidebar edge | always |

The search filter applies to these lines too. The escape-hatch footer stays.
<!-- clarified: "Stored in column" realised as the host mark on every registry row plus a trailing read-only "Kept elsewhere" group — user confirmed, after being told the real tab is a list of editable rows, over rebuilding it as a table -->

Overall zoom's value (user-decided: show the live value, e.g. `Overall zoom 110% — changed from the View menu`; the user accepted the desktop-app change): the SPA does not read `view.zoomLevel` today. `prefs:get` already returns the whole `prefs.json` (`view` included), but View-menu zoom (`setZoomLevelPref` in `app/desktop/src/main.ts`) does not broadcast `prefs:changed`. The line reads `view.zoomLevel` from the prefs snapshot and the shell broadcasts `prefs:changed` after a View-menu zoom so the value stays current without polling; display as a percentage (Chromium zoom level → factor `1.2^level`, rounded). The zoom key stays main-only for writes: the View menu remains the only writer, and the SPA only reads it.
<!-- clarified: live zoom value — read view.zoomLevel from the prefs snapshot, shell broadcasts prefs:changed after a View-menu zoom; user accepted the app/desktop/src/main.ts change -->

### 5. Tests and evidence

- Colocated Vitest: `lib/settings-scope.test.ts` (wording per scope × surface, accessible names, `null` colour fallback); `ScopeMark`/rail rendering; updated `settings-dialog.test.tsx` (topic headings, marks per row, strip cells per surface, spotlight dim/clear, Notifications sublabel), `settings-agents-panel.test.tsx` (no `machine-wide` heading, gig path and `systemPath` shown), `settings-shortcuts-panel.test.tsx` (marks, footer sentence gone), `settings-strip-prefs.test.tsx`, and an All-settings test for the read-only lines (including the live zoom line). No palette tests: the spotlight has no palette entries (§ 3). Run through `just` (`VITEST_MAX_WORKERS=3 just test-frontend` is stable on this machine).
- Playwright e2e: update `app/frontend/tests/e2e/settings-dialog.spec.ts` (it asserts `This host` / `This device` text today) — browser surface: two strip cells, "This browser" naming, spotlight dimming, narrow-width layout. Each `test()` carries the Proves/Steps JSDoc (Constitution § Test Intent Comments).
- PR evidence (Constitution § PR Evidence): web recording on desktop and mobile viewports with `just demo <name> --before` (spec under `app/frontend/tests/demo/`), plus a **shell recording** (spec under `app/desktop/tests/demo/`) because the app cell and "Only here" wording exist only inside the desktop shell (the surface differs across engines) — and the zoom broadcast touches `app/desktop/src/`. Existing precedent specs: `app/desktop/tests/demo/settings-deep-links.demo.ts`, `viewer-prefs-across-hosts.demo.ts`.
- Known machine quirks: the Linux host-cycle desktop e2e test needs `libXtst.so.6`; `app/frontend/tests/e2e/compose-strip.spec.ts:213` fails locally and passes in CI.

### 6. Docs already in the worktree

`docs/wiki/settings-scope-studies.html` (new) and its row in `docs/specs/index.md` are part of this change and ship in its PR.

### Code corrections (where the code differs from the description or study)

- **fab-kit machine config path**: fab 2.32.7 prints `reading ~/.fab-kit/config.yaml — run fab config upgrade --system to move it to ~/.config/fab-kit/config.yaml (the old location is read for one more release)`. The path is moving, and `GET /api/fab-config` already returns `systemPath`. The Dispatch label uses `systemPath`, not the literal `~/.fab-kit/config.yaml` from the wording table.
- **All settings is a row list of editable registry controls**, not a table with Value / Stored in / Changed from columns as in the mock. See § 4.
- **Overall zoom is not visible to the SPA today**: `prefs:get` returns it but the SPA ignores `view`, and View-menu zoom changes do not broadcast `prefs:changed`.
- **The real dialog has rows the mock omits**: MCP endpoint, Daemon autostart, Tunnel ID, API key and Connector status in General; three Agents boxes and more Dispatch knobs (`column_width`, `min_cols` × `min_rows`); shell-owned locked rows (not stored) and TMUX rows (host, read-only) in Shortcuts.
- **Terminal font's browser sublabel** also says `", stored in this browser only"`. The description did not mention it; it is removed.
- **The OpenAI API key** lives in the daemon's state dir, not `config.yaml`. It is still host scope.

## Affected Memory

- `run-kit/ui/dialogs-and-state`: (modify) § Settings Overlay — the scope groups become topic groups with per-row scope marks and rails, the scope strip with its spotlight, "Only here" / "This browser" naming, Notifications sublabel, `SettingsAppPrefs` no longer a scope section, Agents boxes marked host with gig path + fab `systemPath`, Shortcuts marks and footer change, All settings host marks plus the "Kept elsewhere" read-only lines; the tab table's scope annotations; Design Decisions for topic-grouping-with-marks over store-grouping, and for the strip's spotlight as a user-decided Constitution V exception (strip only, no palette entries — a transient view filter that changes nothing and is not persisted or addressable).
- `run-kit/ui/visual-design`: (modify) the scope mark vocabulary (square/hexagon/dashed circle, solid/double/dotted rails, colour-not-only rule).
- `run-kit/desktop-shell`: (modify) § Desktop App Prefs — the shell broadcasts `prefs:changed` after a View-menu zoom, and the SPA reads `view.zoomLevel` (still written by main only).

## Impact

- **Frontend** (`app/frontend/src/`): new `lib/settings-scope.ts` (+ test) and `components/settings-scope-mark.tsx` (+ strip component); `components/text-setting-core.tsx` (`PreferenceRow` `scope` prop), `components/settings-dialog.tsx` (General/Appearance regroup, strip, provider, Notifications/terminal font sublabels), `components/settings-strip-prefs.tsx`, `components/settings-openai-mcp.tsx`, `components/settings-autostart-row.tsx`, `components/settings-host-color.tsx`, `components/settings-agents-panel.tsx` + `settings-agents-shared.tsx`, `components/settings-shortcuts-panel.tsx`, `components/settings-all-panel.tsx`, `lib/viewer-prefs*.ts` (zoom read), colocated tests. No palette files change (`hooks/use-global-palette-actions.ts` is untouched).
- **Desktop shell** (`app/desktop/src/main.ts`): a `prefs:changed` broadcast after View-menu zoom (user-accepted). This also makes the shell recording mandatory under § PR Evidence.
- **E2E/demo**: `app/frontend/tests/e2e/settings-dialog.spec.ts`; new web demo spec and shell demo spec.
- **No backend, API or storage changes**; no change to where any value is stored. Control primitive classes unchanged, so the control-gallery baselines are unaffected.

## Open Questions

None remaining. The zoom line and the All-settings interpretation were decided by the user.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Treatment C ships: topic groups, left-margin mark + rail per row (host square + solid host-colour rail, app hexagon + double rail, only-here dashed circle + dotted rail); A and B are not built | Discussed — user chose C after reviewing the study; study § Decisions 1–2 | S:95 R:70 A:90 D:95 |
| 2 | Certain | Strip under the Settings title: one cell per place (app, host by real name, Only here); click dims rows stored elsewhere, click again clears; browser shows host + This browser only | Discussed — user decision 2; study mock `legend()` | S:95 R:75 A:90 D:90 |
| 3 | Certain | Wording verbatim: host `{host} · this host — saved on {host} · same on every device that opens it`; app `HexoKit Desktop · this app — saved on this computer · same on every host`; `Only here — saved for {host} inside this app · not shared`; `This browser — saved in this browser for {host} · not shared`; "This device" removed | Discussed — user decisions 3–4; study wording table | S:95 R:85 A:90 D:95 |
| 4 | Certain | Notifications sublabel `OS notifications for {host}` (shell) / `Web Push to this browser for {host}` (browser); Agents misleading `~/.config/gig/ · machine-wide` heading removed in favour of host marks with gig and fab paths; Shortcuts marked like every tab, footer sentence removed | Discussed — user decision 6; study wording table | S:90 R:85 A:85 D:85 |
| 5 | Certain | No storage moves: notifications and quake opacity stay local and are marked Only here; keybindings/macros stay per host; no new setting | Discussed — user decision 7; the store move is the next change | S:95 R:80 A:95 D:95 |
| 6 | Certain | Restyle within the single settings surface (Constitution IV); no new route or surface | Constitution IV; the change only re-renders the existing overlay | S:90 R:90 A:95 D:95 |
| 7 | Certain | Docs files already in the worktree (`docs/wiki/settings-scope-studies.html`, `docs/specs/index.md` row) ship in this change's PR | Stated in the dispatch description | S:95 R:90 A:95 D:95 |
| 8 | Certain | Tests: colocated Vitest for the scope vocabulary and each panel; Playwright e2e update with Proves/Steps JSDoc; `just demo --before` web (desktop + mobile) plus a shell demo under `app/desktop/tests/demo/`; all through `just` | Constitution § PR Evidence + § Test Intent Comments; code-quality.md; app scope exists only in the shell | S:90 R:85 A:95 D:90 |
| 9 | Certain | Appearance topics: Theme and colour (Theme, Host color) · Titlebar (strip effect, On switch; shell with strip prefs) · Terminal (font size, quake opacity) | Matches the study's mock exactly and the real rows one-to-one | S:85 R:85 A:80 D:80 |
| 10 | Confident | Scope vocabulary: `SETTING_SCOPES = ["host","app","local"] as const` with named type `SettingScope`, pure `scopeInfo(scope, {surface, hostName})` in `lib/settings-scope.ts`, one `ScopeMark` component; `PreferenceRow` gains optional `scope` prop rendering mark + rail | Description asks for a typed closed set with one mark component; `PreferenceRow` is the shared row; code-quality.md closed-set rule | S:80 R:75 A:80 D:70 |
| 11 | Confident | `SettingsScopeProvider` in `SettingsDialogBody` supplies surface (`isShell()`), hostName (`useInstanceName().displayName`), hostColor (`useInstanceAccent().stripeHex`), appAvailable and spotlight to every panel | Providers verified in code; avoids prop-drilling into Agents/Shortcuts row components | S:70 R:80 A:75 D:65 |
| 12 | Confident | Host colour `null` (None) → neutral square fill; marks differ by shape and carry accessible names (`Stored on {host} (this host)` etc.) | Description requires non-colour-only marks with accessible names; `stripeHex` is nullable in code | S:75 R:85 A:80 D:70 |
| 13 | Confident | App cell shown only when the shell has an app-scoped value (strip prefs `canSet` or viewer prefs confirmed); terminal font and sidebar are app when viewer prefs are confirmed, else local | Mirrors the existing `appWide` / `SettingsAppPrefs` gates; older shells have no app store | S:65 R:85 A:80 D:70 |
| 14 | Confident | Rows that store nothing (MCP endpoint, Connector status, shell-owned accelerator rows) get no mark and the rail breaks there | Description asks for a rule; a mark would claim a store that does not exist; reversible styling | S:55 R:85 A:65 D:55 |
| 15 | Confident | Daemon autostart, API key and Tunnel ID rows get the host mark (service-manager state, daemon state dir, config.yaml — all on the host, same for every device) | Verified in `settings-autostart-row.tsx` / `settings-openai-mcp.tsx` | S:50 R:85 A:70 D:60 |
| 16 | Certain | General topics: Identity (instance name, SSH host) · Connections (MCP endpoint, ChatGPT connector, Tunnel ID, API key, Connector status) · Daemon (autostart) · Behaviour (auto-name, easter eggs) · Notifications | Asked — user confirmed as written | S:95 R:85 A:80 D:80 |
| 17 | Confident | Agents: the three existing `SettingsSection` boxes (Use a preset, Presets, Dispatch) are the topics; each box carries the host mark + rail; gig boxes name `~/.config/gig/`, Dispatch names fab's `systemPath` | Real panel is box-shaped, not row-shaped; `systemPath` already in `FabConfigDocument` | S:60 R:80 A:65 D:50 |
| 18 | Certain | Shortcuts: existing `[ SECTION ]` heads are the topics; rebindable and CUSTOM rows local, TMUX rows host, shell-owned rows unmarked; footer storage sentence removed, reset all kept | Asked — user confirmed as written | S:95 R:80 A:80 D:80 |
| 19 | Certain | Strip only, no palette entries: strip cells are Tab-reachable `aria-pressed` buttons toggled by Enter/Space; no `Settings: Show values stored …` palette entries and no parity test; a user-decided Constitution V exception for this one transient view filter (changes nothing, not persisted, not in the URL, lasts while the dialog is open); review treats it as decided, hydrate records it as a Design Decision; spotlight state lives in the dialog body | Asked — user chose "Strip only" after being told it is an exception to the project rule | S:95 R:80 A:85 D:85 |
| 20 | Confident | Dimmed rows stay interactive and focusable (opacity only); strip cells are `aria-pressed` toggle buttons; no transition under reduced motion | Study CSS `.row.dim` + reduced-motion rule; keyboard-first | S:60 R:90 A:70 D:60 |
| 21 | Confident | Control primitive classes unchanged (strip uses existing tokens / its own classes), so control-gallery baselines need no regeneration | code-quality.md baseline rule; nothing in the design requires a primitive change | S:60 R:80 A:80 D:75 |
| 22 | Confident | Topic headings reuse `ScopeHeading` with an empty hint (the All-settings category-header usage) | Existing shared component already supports `hint=""` | S:55 R:90 A:70 D:60 |
| 23 | Certain | Below 480px the strip collapses to one compact row (mark + name), hints visually hidden but kept as accessible descriptions; rails keep a 22px gutter across stacked rows | Asked — user confirmed as written | S:95 R:85 A:80 D:80 |
| 24 | Certain | Every stored curated row shows its storage key as the `meta` line, as the C mock does | Asked — user confirmed as written | S:95 R:90 A:80 D:80 |
| 25 | Certain | All settings "Stored in": host mark on every registry row plus a trailing read-only "Kept elsewhere" group (Overall zoom — shell only; Sidebar open; Sidebar width) with value, Stored in label and Changed from | Asked — user confirmed after being told the real tab is a list of editable rows, choosing this over rebuilding it as a table | S:95 R:70 A:80 D:85 |
| 26 | Certain | Overall zoom shows its live value (e.g. `Overall zoom 110% — changed from the View menu`): SPA reads `view.zoomLevel` from the prefs snapshot, shell broadcasts `prefs:changed` after View-menu zoom (`app/desktop/src/main.ts`); zoom stays main-only for writes | Asked — user chose the live value and accepted the desktop-app change | S:95 R:70 A:80 D:85 |

26 assumptions (16 certain, 10 confident, 0 tentative, 0 unresolved).
