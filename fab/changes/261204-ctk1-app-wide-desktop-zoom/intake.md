# Intake: App-wide overall zoom in the desktop app

**Change**: 261204-ctk1-app-wide-desktop-zoom
**Created**: 2026-12-04

## Origin

Conversational. A `/fab-discuss`-style session with the user produced a synthesized description, dispatched by `/fab-proceed` (promptless). Raw synthesized input, abridged:

> **Change: app-wide overall zoom in the desktop app.** This is change 1 of 2; change 2 (terminal font, sidebar open/width, keybindings and macros following the user across hosts) is explicitly OUT of scope here and will be a separate change afterwards.
>
> In the HexoKit desktop app (`app/desktop`, the Electron viewer shell), the overall zoom level is effectively per host. The View menu's Zoom In / Zoom Out / Actual Size call `contents.setZoomLevel(...)` on the focused host view's webContents (`zoomFocused` in `app/desktop/src/menu.ts`), and Chromium remembers zoom per hostname in the session, so each host with a distinct hostname keeps its own level. The user runs one desktop app against several hosts (ws-01, ws-02, ws-03, a Mac mini — each a distinct hostname) and supplied a screen recording: zooming in on ws-02 leaves ws-03, ws-01 and mini at the old size. A second visible symptom: the 28px titlebar strip (host colour squares + nameplate) is drawn by the SPA inside each host view, so it zooms with the host — the host squares are a different size and position on a zoomed host, and the host switcher moves under the cursor when switching between hosts at different zoom levels.

Decisions the user made in discussion:

- Scope is the desktop app only. The plain-browser case is unchanged (page zoom there belongs to the browser).
- One value for the whole app. No per-host override.
- Two changes, one after the other; this one is zoom only.
- Theme stays local to the host (out of scope for both changes, "for later").
- Mechanism accepted in outline: persist the level in the shell's `prefs.json`, apply it main-side to every host view in every window, View menu stays the control, no SPA or `runkitShell` bridge change.

Alternatives rejected in discussion are listed under **Why**. The technical claims in the description were checked against the code at intake time; where the code says something different, the **Verified against the code** subsection below says so.

## Why

**Problem.** Zoom is a preference of the person at this device, not a property of a host. Today it behaves like a property of the host's *hostname*:

- `zoomFocused` (`app/desktop/src/menu.ts`) calls `contents.setZoomLevel(contents.getZoomLevel() ± 0.5)` (or `0` for Actual Size) on `focusedWebContents()` — the attached host view in the focused window.
- Every host view is a `new WebContentsView({ webPreferences: hostWebPreferences() })` with no `partition`, so all host views share Electron's **default session**. Chromium's `HostZoomMap` for that session keys zoom by **hostname** (port-agnostic). Setting the level on one host view therefore changes every view on the same hostname (the same host in another window, its popouts) and no view on a different hostname.
- The user moves across ws-01 / ws-02 / ws-03 / mini (distinct hostnames). Zooming on ws-02 leaves the other three at the old size, and the SPA-drawn 28px titlebar strip (host squares + nameplate) zooms with its host, so the host switcher changes size and position under the cursor when switching between hosts at different levels.

**If we don't fix it**, the user re-zooms on every host, every session, and the titlebar switcher keeps jumping between hosts — the one piece of chrome that is meant to stay put during a host switch.

**Why this approach.** The shell's main process already owns every host view and already has an app-scoped preference store (`<userData>/prefs.json`, `app/desktop/src/prefs.ts`) for exactly this class of setting — "belongs to the desktop APP rather than to any one host". Holding one level there and applying it from main to every host view:

- works for every host immediately, whatever HexoKit version that host serves (no SPA change, no bridge change);
- makes the titlebar strip identical across hosts (same zoom everywhere), which removes the "switcher moves under the cursor" symptom;
- keeps the View menu as the single control.

**Alternatives rejected (in discussion):**

- **Per-host override on top of the app-wide value** — adds a second layer of "why is this different here"; the user wants set-once.
- **Solving it in the plain browser** (cross-origin preference sync through a host) — there is no notion of "the same user" across hosts (SSH is the only auth), and page zoom in a browser belongs to the browser.
- **One combined change with font/sidebar/keybindings** — zoom shares no mechanism with the rest (main-process vs SPA + bridge); bundling makes review and PR evidence heavier. Those are change 2.

## What Changes

### Verified against the code (corrections and refinements to the description)

1. **Zoom does not survive an app restart today.** Nothing in `app/desktop/src/` persists a zoom level (`windows.json`, `hosts.json`, `prefs.json` carry none), so the shell itself saves nothing. Whether Electron's default session carries Chromium's `HostZoomMap` across launches is **unverified** (it could not be checked in this worktree, and Electron may persist per-hostname levels in the session's `Preferences` file) — apply must check it on the desktop e2e lane (set a level, relaunch, read it back) and record the answer in memory. The design does not depend on the answer: the app value is re-applied on every host-view commit, so a Chromium-remembered level can never win. Consequence for the description's tentative first-run rule ("with no stored zoom key, start from the level of the host the user is on"): it is dropped in favour of **default = 0 (Actual Size)** — if Electron does not persist, the seed would always be 0 anyway; if it does, hosts the user had zoomed return to Actual Size once after the upgrade and one zoom action restores the preference everywhere. With this change the level is saved by the shell and survives a restart by design.
2. **"Each host keeps its own level" is per hostname, not per host.** Every SSH-tunnelled host (`rk remote`, `url` = `http://127.0.0.1:<port>`, see `app/desktop/src/hosts.ts` / `remote-host.ts`) and the local daemon on `127.0.0.1` already share ONE zoom entry, because `HostZoomMap` ignores the port. The user's hosts are reached on distinct hostnames, which is why they diverge. This matters for the PR evidence: a **Before** recording needs two hosts on different hostnames (e.g. one host registered as `http://127.0.0.1:<port>` and another as `http://localhost:<port>`), otherwise the base already looks app-wide.
3. **`focusedWebContents()` is not always a host view.** It returns `webContents.getFocusedWebContents()` first, which can be a **web-tile guest** (a sibling `WebContentsView` in a per-host `persist:rk-web:<host.id>` partition) when the guest has focus, and falls back to the window's own webContents (the welcome page). Today a View-menu zoom with a guest focused magnifies the guest, and `reapplyGuestBoundsAfterZoom` early-returns because the changed contents is not a registered host view. The app-wide design must decide what the menu does in those cases (see **Menu behaviour**).
4. **`reapplyGuestBoundsAfterZoom` already covers every attached host view in the session**, in every window: it loops all `webViews.entries`, skips hidden guests and guests whose host is not attached, and filters on `host.session === changed.session` — and all host views share the default session. So the guest re-placement already reaches cross-host guests once every host view's level has changed; the function's early-return on `findViewByWebContentsId(views, changed.id)` is the part that must not gate the app-wide path (a guest- or welcome-focused zoom would skip it).
5. **Popouts are already host views.** `shell:popout` calls `createWindow(...)` then `attachHostView(win, viewHost, route)`, which goes through `createHostView`. Anything applied to every host view (and in `createHostView`) covers popouts with no extra path.
6. **The SPA tolerates an extra `prefs.json` key.** `prefs:get` returns the whole `ShellPrefs` object and `prefs:changed` broadcasts it to every host view; the SPA's `parseStripPrefs` (`app/frontend/src/lib/shell-strip.ts`) reads only `strip` and ignores other top-level keys, so adding a top-level zoom key is wire-compatible with every shipped SPA.
7. **Constitution V (palette) — no new palette entries.** The View menu's zoom items are native shell chrome; `docs/memory/run-kit/desktop-shell.md` (View menu row) records them as "conventional shell chrome, a carve-out that predates the rule". This change adds no new user-facing action — it changes the scope of three existing ones.
8. **No other host-zoom path exists.** Host views register no `zoom-changed` handler (only guests do, relayed as a direction to the SPA), Electron does not zoom on Ctrl+wheel by itself, and visual (pinch) zoom is disabled by default. The View menu items are the only way the host level changes.

### Preference: one zoom level in `prefs.json`

Extend `app/desktop/src/prefs.ts` (keep it electron-free, same discipline: tmp-file-then-rename writes, missing/corrupt file → defaults, an invalid value for one key falls back to that key's default without discarding the others):

```ts
export interface ShellPrefs {
  strip: { effect: StripEffect; motion: StripMotion };
  view: { zoomLevel: number };
}

export const DEFAULT_ZOOM_LEVEL = 0;          // Actual Size
export const ZOOM_LEVEL_STEP = 0.5;           // the View menu's existing step
export const ZOOM_LEVEL_MIN = -7.5;           // ≈ factor 0.25 (Chromium's minimum), on the 0.5 grid
export const ZOOM_LEVEL_MAX = 8.5;            // ≈ factor 4.7 (just under Chromium's 5.0 maximum), on the 0.5 grid

export function clampZoomLevel(level: number): number; // finite → clamped to [MIN, MAX]
export function setZoomLevelPref(dir: string, level: number): ShellPrefs; // clamp, persist, return
```

On disk (schema stays `version: 1` — the new key is additive and absent-tolerant):

```json
{
  "version": 1,
  "strip": { "effect": "glow", "motion": "slide" },
  "view": { "zoomLevel": 1 }
}
```

- `parsePrefs` reads `view.zoomLevel` when it is a finite number and clamps it; anything else (absent, string, NaN, `null`) → `DEFAULT_ZOOM_LEVEL`. The existing `strip` keys keep their behaviour.
- The zoom key is **not** added to `PrefKey` / `isPrefsUpdate`: `prefs:set` from a host view still accepts only `strip.effect` / `strip.motion`. The level is written only by main (the View menu). Keeps the bridge surface unchanged and keeps an arbitrary host page from changing app zoom.
- `prefs:get` / `prefs:changed` will carry the `view` block as a side effect of returning the full object; harmless (see correction 6). Whether `setZoomLevelPref` should also broadcast `prefs:changed` is a plan detail — no SPA consumer needs it.

### Applying the level main-side

In `app/desktop/src/main.ts`, keep an in-memory copy of the level (loaded from `prefs.json` at startup; `prefs.json` is the durable copy, written before the menu action returns) and apply it with `webContents.setZoomLevel(level)`:

1. **On every host-view main-frame commit** — in `createHostView`, on the host view's `did-navigate` (alongside the existing handler). This covers: first load of a newly created view, reloads (View → Reload / Force Reload, the remote-tunnel heal reload), a host whose Chromium `HostZoomMap` entry is stale from earlier in the run, the dead-host recover page (a `file://` URL loaded into the host view), and popouts (they are host views). Chromium re-applies the per-hostname map entry on each cross-document navigation, so the commit is where the app value must win. In-page (history-API) navigations do not reset zoom and need no reapply. The plan should confirm the hook against Electron's ordering (an `isMainFrame` `did-finish-load`/`dom-ready` re-apply is the fallback if `did-navigate` proves too early); the e2e test below pins the behaviour.
2. **On a View-menu change** — compute the new level from the stored app value (not from the focused webContents' own level), clamp, persist via `setZoomLevelPref`, then apply to **every** host view in **every** window (`views.entries`, attached or detached, popouts included), so a later host switch never shows a stale level.
3. **Guest re-placement** — after applying, re-place every mounted, visible guest of every attached host (the existing `reapplyGuestBoundsAfterZoom` loop over `webViews.entries`, reading each owning host's `getZoomFactor()`), without the current early-return that requires the focused contents to be a registered host view. Guests of detached hosts need nothing: `attachHostView`'s `hostAttachPlan` loop and `adoptWebView` already convert stored CSS rects at the host's current factor at attach/adopt time.
4. **Guest content magnification is untouched.** Guests keep following the tile's own `web:zoom` factor (`setZoomFactor` on the guest, recorded on the entry, re-applied at adoption). Guests live in per-host `persist:rk-web:<host.id>` partitions, so host-view `setZoomLevel` calls never touch them.

Note on `HostZoomMap`: because all host views share the default session, `setZoomLevel` on one view also writes the per-hostname entry for its hostname. Applying the same value to every view keeps every entry equal to the app value, so the shared map can no longer produce a per-host difference; the `did-navigate` reapply covers entries for hosts with no live view.

### Menu behaviour (`app/desktop/src/menu.ts`)

`zoomFocused` stops reading/writing the focused webContents directly. The three items (mac: ⌘0 / ⌘+ / ⌘−; win/linux: accelerator-less, unchanged) call a main-side callback with the requested change (`+0.5`, `−0.5`, `"reset"`), and main owns the arithmetic, clamp, persistence, application and guest re-placement. Shape (plan may refine):

```ts
export interface MenuCallbacks {
  onZoom: (change: number | "reset") => void; // replaces onZoomChanged(contents)
  // …
}
```

- The menu action changes the **app-wide** level whatever is focused — a host view, a web-tile guest, or the welcome page. With a guest focused the View-menu zoom no longer magnifies that guest; the tile's own zoom controls (the SPA's `web:zoom` ladder) remain the way to magnify guest content.
- Reload / Force Reload / DevTools keep using `focusedWebContents()` — unchanged.
- Item labels, accelerators, item parity and the win/linux "no unshifted Ctrl accelerators" rule are unchanged.

### Welcome and recover pages

- **Recover page** (dead-host recovery, `welcome.html?recover=1` loaded **into the host view**): follows the app-wide level automatically via the host view's `did-navigate` reapply.
- **Welcome page** (the window's own webContents, `win.loadFile(WELCOME_PATH)`; also the blank underlay while a host view covers it): applies the app-wide level too, so "one value for the whole app" holds everywhere the shell shows content — re-apply on the window webContents' `did-navigate` (welcome load) and include the window webContents in the menu's apply loop.

### First run after upgrade

No stored `view.zoomLevel` → `DEFAULT_ZOOM_LEVEL` (0, Actual Size) everywhere. The description's tentative "seed from the current host's Chromium level" is dropped (correction 1): at worst every host shows Actual Size once after the upgrade, and one zoom action sets the app-wide value. No migration code.

### Tests

- **Unit (`app/desktop/src/prefs.test.ts`, `node --test` via the existing desktop unit recipe)**: default `view.zoomLevel` is 0 when absent; a stored finite level round-trips; out-of-range clamps to MIN/MAX; non-finite / wrong-type falls back to 0 without discarding valid `strip` keys (and vice versa); `setPref` still rejects any zoom key over `prefs:set`; the written file carries `version: 1` and both blocks.
- **Electron e2e (`just test-desktop-e2e`, beside `app/desktop/tests/e2e/web-host-zoom.spec.ts`)** — new spec (e.g. `app-zoom.spec.ts`), each `test()` with the constitution's Proves/Steps JSDoc and a file header:
  1. Two hosts on **different hostnames** (`127.0.0.1:<port>` and `localhost:<port>`): Zoom In on host A, switch to host B → B's `getZoomLevel()` equals A's; Actual Size resets both.
  2. Persistence: Zoom In, relaunch the app with the same `userData` → host views open at the stored level; `prefs.json` carries `view.zoomLevel`.
  3. A host view created after the change (host never visited this run) and a reload of an existing host view both land at the app level.
  4. A popout of a host lands at the app level.
  5. A mounted, visible guest stays aligned to its CSS slot (within 1 DIP, the existing `web-host-zoom.spec.ts` tolerance) after an app-wide zoom triggered while a *different* host's view is focused (extend `clickHostZoom` in `tests/e2e/_web-guest.ts` or add a sibling helper).
  The existing `web-host-zoom.spec.ts` tests must keep passing (their "shared host zoom re-places guests in both windows" case becomes a special case of app-wide).
- Always run tests through `just` recipes.

### PR evidence (Constitution § PR Evidence)

The diff touches `app/desktop/src/`, so a **shell recording** is required: `just demo <name> --before` with a spec at `app/desktop/tests/demo/<name>.demo.ts` (e.g. `app-wide-zoom`). Scenario: two registered hosts on **different hostnames** (see correction 2) — Zoom In on host A, switch to host B via the titlebar host squares; **Before** shows B at the old size and the host squares jumping; **After** shows B at the same level and the strip stable. Drive the zoom through the View menu items (via `Menu.getApplicationMenu()` in the Electron context, as `clickHostZoom` does) — the ⌘ chords and the macOS menu bar are macOS-only and not recordable by `just demo`; the PR body states that limitation for the ⌘0/⌘+/⌘− accelerators. Shell recordings have no mobile variant; the plain-browser web UI is unchanged, so no web-lane recording.

## Affected Memory

- `run-kit/desktop-shell`: (modify) § App prefs — add the `view.zoomLevel` key (range, default, main-only write, not a `prefs:set` key); § View menu / "View menu zoom re-places guests" — zoom is app-wide: one level held in `prefs.json`, applied by main to every host view (all windows, popouts, welcome, recover) on change and on every host-view main-frame commit, guest re-placement across all attached hosts; § Host Views — the `did-navigate` reapply; the related Design Decision (bounds at host zoom) wording that says "in the changed webContents' session".
- `run-kit/ui/dialogs-and-state`: (modify) only if the "This app" scope description enumerates the app's preferences exhaustively — note that app zoom is an app-scoped preference controlled from the View menu, not a Settings row.

## Impact

- `app/desktop/src/prefs.ts`, `app/desktop/src/prefs.test.ts` — new key, clamp, setter.
- `app/desktop/src/menu.ts` — `zoomFocused` → callback with the requested change; `MenuCallbacks.onZoomChanged` replaced.
- `app/desktop/src/main.ts` — in-memory level + load at startup; apply-to-all helper (host views in `views.entries` + window webContents); `did-navigate` reapply in `createHostView` and on the window's welcome load; `rebuildMenu` callback wiring; `reapplyGuestBoundsAfterZoom` no longer gated on the focused contents being a host view.
- `app/desktop/tests/e2e/` — new spec + helper; `app/desktop/tests/demo/` — new demo spec.
- No change to: the SPA (`app/frontend`), `preload.ts` / the `runkitShell` bridge, `web-views.ts`, the guest `web:zoom` path, the backend.
- Known limitation, unchanged by this change and out of scope: the SPA-drawn strip is 28 CSS px, so at a non-zero zoom it is `28 × factor` DIP tall while the win/linux `titleBarOverlay` (and macOS traffic-light placement) stays at 28 DIP. Today this mismatch shows only on zoomed hosts; after this change it is the same on every host.
- Out of scope (change 2): terminal font, sidebar open/width, keybindings and macros following the user across hosts. Out of scope (later): theme. Out of scope: a Settings row for zoom, any plain-browser behaviour.

## Open Questions

- Is `did-navigate` the right reapply point, or does Chromium apply the `HostZoomMap` entry after it (requiring `did-finish-load`/`dom-ready`)? To be pinned by the e2e test during apply.
- Should a View-menu zoom also broadcast `prefs:changed` to host views? No SPA consumer exists; lean no-op unless it falls out of a shared setter.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Scope is the desktop shell only; the plain-browser case is unchanged | Discussed — user decided; page zoom in a browser belongs to the browser | S:95 R:85 A:90 D:95 |
| 2 | Certain | One app-wide zoom value; no per-host override | Discussed — user rejected per-host override as a second "why is this different here" layer | S:95 R:75 A:90 D:95 |
| 3 | Certain | Zoom only; terminal font, sidebar, keybindings/macros are change 2; theme stays host-local | Discussed — user split the work into two sequential changes | S:95 R:85 A:90 D:95 |
| 4 | Confident | Persist the level in `<userData>/prefs.json` via `prefs.ts` as `view.zoomLevel`, schema `version: 1` unchanged, additive and absent-tolerant | Discussed mechanism; prefs.ts is the existing app-scoped store and the SPA parser ignores extra keys (verified) | S:80 R:75 A:80 D:65 |
| 5 | Confident | Main applies the level to every host view in every window (attached or not, popouts included) on change, and re-applies on each host-view main-frame commit | Discussed mechanism; code shows all host views share the default session's per-hostname HostZoomMap, so the commit is where the app value must win | S:80 R:75 A:75 D:70 |
| 6 | Confident | The zoom key is main-only: not added to `PrefKey`/`isPrefsUpdate`, so `prefs:set` cannot change it | Description keeps the View menu as the control and expects no bridge change; keeps host pages from setting app zoom | S:65 R:85 A:80 D:70 |
| 7 | Certain | No SPA change, no `runkitShell` bridge change, no Settings row, no palette entry | Discussed; Constitution V carve-out for native View-menu chrome is recorded in desktop-shell memory | S:85 R:80 A:85 D:80 |
| 8 | Certain | Guest content zoom stays on the tile's `web:zoom` factor; after an app zoom every visible guest of every attached host is re-placed, without the focused-contents-is-a-host-view gate | Discussed; code shows `reapplyGuestBoundsAfterZoom` already loops all attached hosts in the session but early-returns on a non-host focused contents | S:85 R:80 A:80 D:75 |
| 9 | Confident | First run after upgrade starts at level 0 (Actual Size); the "seed from the current host's Chromium level" idea is dropped | The shell persists no zoom today; whether Electron carries HostZoomMap across restarts is unverified, and a seed is not worth migration code either way — the cost of skipping it is one zoom action after upgrade | S:60 R:85 A:70 D:75 |
| 10 | Confident | Menu zoom drives the app-wide level whatever is focused (host view, web-tile guest, or welcome); it no longer magnifies a focused guest | Code shows `focusedWebContents()` can return a guest; guest magnification has its own control and is out of scope, but this removes a (minor) existing behaviour | S:45 R:75 A:55 D:45 |
| 11 | Confident | Welcome (window webContents) and recover (file:// in the host view) pages follow the app-wide level | Description asked to decide and record; "one value for the whole app" favours following; pinning them at Actual Size is the alternative | S:40 R:85 A:50 D:45 |
| 12 | Confident | Store a Chromium zoom level (not factor), clamped to [-7.5, 8.5] on the menu's 0.5 step | Menu already works in levels with ±0.5 steps; bounds approximate Chromium's 0.25–5.0 factor limits; exact bounds are a plan detail | S:35 R:85 A:60 D:50 |
| 13 | Confident | Evidence: `just demo --before` shell recording with two hosts on different hostnames, zoom driven through the View menu items; ⌘ chords documented as macOS-only and not recordable | Constitution § PR Evidence; code shows tunnelled/127.0.0.1 hosts already share zoom, so different hostnames are needed for a meaningful Before | S:80 R:85 A:80 D:70 |
| 14 | Certain | Tests: `prefs.test.ts` unit cases plus a new Electron e2e spec beside `web-host-zoom.spec.ts`, run via `just` recipes | Description + code-quality (new behaviour needs tests) + context.md (always via `just`) | S:80 R:85 A:85 D:75 |

14 assumptions (6 certain, 8 confident, 0 tentative, 0 unresolved).
