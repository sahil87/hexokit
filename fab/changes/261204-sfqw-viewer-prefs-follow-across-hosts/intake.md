# Intake: Per-viewer preferences follow the user across hosts in the desktop app

> **Scope change — 2026-12-05 (user decision).** Keybindings and macros are **removed from this change** and move to a follow-up change. After the automatic rework budget (three rounds) and one extra user-approved round, review still found defects, every one of them in the combined shortcut store (edits racing in-flight writes, the start-up window before the app's value loads, refusal recovery). The user had chosen, when asked, to split in that case: this change ships **terminal font size and sidebar open/width only**; keybindings and macros stay in per-origin localStorage exactly as on the base branch. Everything below about the `viewer.shortcuts` key, shortcut/macro validation limits, the combined shortcut store, legacy shortcut normalization before seeding, the Shortcuts footer hint and the missing-preset badge wording is **superseded** and kept only as background for the follow-up. The decisions that still apply: desktop app only; one app-wide value, no per-host override; `viewer` block in `prefs.json` with per-key validation (font null or 8–24px, sidebar width 160–400px); capability detection from the `prefs:get` payload; localStorage as first-paint cache; absent-vs-reset for font; main-side set-if-absent seeding; only manual sidebar toggles save app-wide; cross-host writes accepted with main-side validation; the Constitution IV amendment.


**Change**: 261204-sfqw-viewer-prefs-follow-across-hosts
**Created**: 2026-12-04

## Origin

Conversational. A discussion session with the user produced a synthesized description, dispatched by `/fab-proceed` (promptless — no questions could be asked; genuine unknowns are recorded as deferred rows). Raw synthesized input, abridged:

> **Change: per-viewer preferences follow the user across hosts in the desktop app.** This is change 2 of 2. Change 1 (`261204-ctk1-app-wide-desktop-zoom`, draft PR #1255, not yet merged) made overall zoom app-wide. Change 2 will be **stacked on change 1's branch** (base branch `261204-ctk1-app-wide-desktop-zoom`), because both extend `app/desktop/src/prefs.ts`.
>
> In the HexoKit desktop app every host is a separate web origin, and the SPA keeps per-viewer preferences in `localStorage`, which is per-origin. So a preference set on one host silently applies only to that host. The user runs one desktop app against several hosts and supplied a screen recording: stepping the terminal font from 12px to 15px on one host leaves the other hosts unchanged, and sidebar widths have drifted between hosts. Settings already labels terminal font size "stored in this browser only" under "This device", so the UI promises device scope but delivers device-and-host scope.
>
> In scope — exactly: terminal font size, sidebar open/closed, sidebar width, custom keybindings, macros (macros move together with keybindings).

Decisions the user made in discussion:

- Desktop app only. The plain-browser case is unchanged (two origins cannot share localStorage; there is no notion of "the same user" across hosts — SSH is the only auth).
- One value for the whole app. No per-host override.
- Keybindings (and therefore macros) are included in this change.
- Theme stays local to the host — out of scope, "for later".
- Zoom was change 1 and is done.
- Mechanism accepted in outline: app-scoped store `<userData>/prefs.json` (`app/desktop/src/prefs.ts`), read/written by the SPA through the existing `prefs` bridge group; localStorage remains the browser path and the first-paint cache; first host opened after upgrade seeds the app values.

Alternatives rejected in discussion are listed under **Why**. The technical claims in the description were checked against the code at intake time; **Verified against the code** below records where the code says something different or more specific.

## Why

**Problem.** Terminal font size, sidebar open/width, keybindings and macros are preferences of the person at this device, not properties of a host. In the desktop shell each registered host is a distinct origin (`http://<host>:<port>` — localStorage is keyed by scheme+host+**port**, so even two SSH-tunnelled hosts on `127.0.0.1` with different ports diverge), and every one of these preferences is read from and written to `localStorage` by the SPA:

| Preference | Storage key | Owner |
|---|---|---|
| Terminal font size | `hexokit-terminal-font-size` | `ChromeProvider` (`app/frontend/src/contexts/chrome-context.tsx`) |
| Sidebar open | `hexokit-sidebar-open` | `ChromeProvider` |
| Sidebar width | `hexokit-sidebar-width` | `ChromeProvider` |
| Keybinding overrides | `hexokit-keybindings` | `lib/keybindings.ts` + `hooks/use-keybindings.ts` |
| Macros | `hexokit-macros` | `lib/macros.ts` + `hooks/use-macros.ts` |

So the user sets the font on ws-02 and ws-03 still shows the old size; sidebar widths drift; a macro created on one host does not exist on the next. The Settings row promises "stored in this browser only" (device scope) but the shell delivers device-and-host scope.

**If we don't fix it**, the user re-applies the same preferences on every host and they drift whenever one is changed; keybinding customization in particular is effectively unusable across a multi-host setup.

**Why this approach.** The desktop shell already owns an app-scoped, validated, atomic preference store (`prefs.json`) and a bridge group (`prefs.get/set/onChange`) whose successful `set` broadcasts to every host view in every window — the titlebar strip settings already use exactly this path to be app-wide. Extending it gives one value for the whole app, live propagation, and a natural fallback (no bridge / older shell → localStorage as today).

**Alternatives rejected (in discussion):**

- **Per-host override on top of the app-wide value** — a second layer of "why is this different here"; the user wants set-once.
- **Store preferences on a host and sync between hosts** (would cover the plain browser) — needs a cross-host user identity that does not exist.
- **The shell writes the values into each host's localStorage** — reaches older SPAs, but is a hack that fights the SPA's own writes; rejected in favour of the bridge.
- **Moving theme too** — the user wants theme host-local.

## What Changes

### Verified against the code (corrections and refinements to the description)

1. **Only the font row is a Settings row.** Settings has rows for terminal font size (`TerminalFontControl` in `app/frontend/src/components/settings-dialog.tsx`, Appearance tab, under the "This device" `ScopeHeading` with sublabel `8–24px, stored in this browser only`) and for keybindings/macros (the Shortcuts tab, `settings-shortcuts-panel.tsx`, whose footer reads `app & custom bindings are stored in this browser (localStorage · hexokit-keybindings) · tmux keys are read live from the server`). **Sidebar open and sidebar width have no Settings row at all** — they are set by the toggle/chord/palette and the drag handle. So "these rows move to This app" concretely means: the font row moves; the Shortcuts footer text changes; nothing to move for the sidebar.
2. **`canUseShellPrefs()` cannot detect the new keys.** It checks only that `prefs.get` and `prefs.set` are functions — true on every shell that ships the strip prefs (and on change 1's shell). An SPA cannot tell from it whether the shell accepts the new keys; an older shell's `prefs:set` simply returns `{ok:false, error:"Invalid request"}` for an unknown key (`setPref` → `isPrefsUpdate` false). Detection must be **by payload**: the new shell's `prefs:get` / `prefs:changed` carry a new top-level block (proposed `viewer`), and the SPA treats "block present" as "this shell stores viewer prefs". This is the optional-bridge narrowing precedent applied to payload shape rather than member presence.
3. **"Unset" and "never set" must be distinct in the app store.** The SPA stores the font as `number | null` where `null`/absent = device default and Reset = `localStorage.removeItem`. With seeding ("seed the app store when the app key is unset"), conflating the two breaks Reset: reset on host A → app key unset → open host B whose old localStorage says 15 → B re-seeds 15. The app store therefore needs **absent = never set (seedable)** vs **explicit `null` = the user chose the device default (not seedable)**. Same for sidebar open (absent = device default rule `!isMobileViewport()`; no reset exists today, but the absent state must not be confused with a value).
4. **Seeding needs a set-if-absent operation main-side.** Several windows restore at launch, each attaching a host view; two hosts on new SPAs can both find the app key absent and both try to seed with different localStorage values. A plain `prefs:set` would let the second seeder overwrite the first. Seeding must be an atomic main-side "write only if absent" (main's IPC handlers run sequentially, and `setPref` is load-modify-save synchronous, so a per-key absence check inside the handler is atomic).
5. **The preload and SPA setter are typed for strings / strip keys only.** `preload.ts` declares `prefs.set(key: string, value: string)` and `shell.ts`'s `setShellPref` takes `key: "strip.effect" | "strip.motion"`. The IPC itself carries any structured-clonable value, but both signatures widen (value `unknown`), and the SPA gets new typed helpers for the viewer keys.
6. **Keybinding/macro writes are read-modify-write against localStorage, synchronously.** `useKeybindings.setBinding` re-reads `readStoredOverrides()` and `readStoredMacros()` "CURRENT stored" before `applyCapture`; `useMacros.addMacro/removeMacro` re-read the stored list; `removeMacro` also deletes the macro's override entry in the *other* key. With an async IPC store these reads must come from an in-memory mirror kept current by `prefs.get` + `prefs:changed` + this view's own writes — and the two stores must be written together (see § Store shape: one `shortcuts` key).
7. **`prefs:set` is gated by `isHostsSender`, which admits every registered host origin AND the welcome page** (`isAllowedNavigation`: `WELCOME_URL` prefix or a registered origin). The broadcast (`broadcastToHostViews`) goes to every entry in `views.entries` — every host view in every window, attached or detached, popouts included — not to the welcome page and not to web-tile guests.
8. **Cross-host trust is already broader than this change.** Any registered host page can already call `servers:set-url`, `servers:rename`, `servers:reorder`, `servers:remove(-confirmed)` (`isHostsMutationSender` = `isHostsSender` minus recover mode) — i.e. re-point or remove *another* host's registration. Writing another host's keybindings is a weaker capability than that. Destructive palette targets reachable by a macro or rebinding open confirm dialogs (`kill-session` → `dialogs.openKillSessionConfirm`, `kill-window` → `dialogs.openKillConfirm`). See § Security.
9. **Missing riff preset — what the UI does today.** Riff presets are per host (`GET /api/riff/presets?session=` — built-ins plus user `riff_presets` in that host's `~/.config/hexokit/config.yaml`; the session param only derives the repo root). The Shortcuts panel's CUSTOM section already shows a **`missing riff preset`** badge when `riffPresetNames` is known and lacks the macro's preset (title: "…is not among this group's riff presets — running the macro will fail with an error toast"). The names are fetched only while the Shortcuts tab is visible on a route with a server + session; otherwise `null` = unknown = no badge. The macro's palette entry (`Macro: <label>`) and chord remain; running it POSTs `/api/riff` and a 400 surfaces as an error toast. Nothing is hidden or deleted today — this change builds on that.
10. **Mobile-mode auto-close persists.** Eight call sites do `if (isMobile) setSidebarOpen(false)` after navigation (app.tsx, sidebar, board-page), and `setSidebarOpen` persists. `isMobile` is "narrow width OR coarse pointer", so a narrow desktop-app window auto-closes and persists `false`. Today that stays on one host; app-wide it would close the sidebar on every host in every window. **Resolved by the user** (asked): only manual toggles save — see § Sidebar open: only manual toggles save. Note: the user named the chord as Cmd+\ / Ctrl+\, but the code's `sidebar-toggle` binding defaults to **⌘B on macOS and ⇧Ctrl+B on Windows/Linux** (`lib/keybindings.ts` `DEFAULT_BINDINGS`: `code: "KeyB", tier: "shifted", macTier: "cmd"`) and is user-rebindable; the requirement attaches to the `sidebar-toggle` binding whatever its combo, so the code wins on the key name.
11. **Constitution IV's layering line says "per-viewer state lives in localStorage".** This change puts per-viewer state in the shell's `prefs.json` when running in the desktop app. The strip prefs (also viewer-chosen, app-scoped) already live there without an amendment. **Resolved by the user** (asked): amend Principle IV in this change — see § Constitution amendment.
12. **Confirmed as described:** the two-setter sidebar width pattern (`setSidebarWidth` in-memory during drag, `persistSidebarWidth` at drag end, app.tsx ~2513/2522); bounds font 8–24 step 1, defaults 11 mobile / 13 desktop; sidebar width 160–400 default 220; keybindings stored as a diff map `Record<actionId, {code, tier} | null>`; macros as `MacroAction[]` with combos in the keybindings map keyed by `macro:<slug>`; `prefs:changed` broadcast on successful `prefs:set`; `useStripPrefs().canSet` precedent; `hexokit-instance-color` as a never-authoritative paint cache; the SPA's `parseStripPrefs` ignores extra top-level keys (so older SPAs tolerate a new `viewer` block); Zen mode never writes `hexokit-sidebar-open` (stays per-host transient). `just test-desktop-unit` and `just test-desktop-e2e` exist.

### Store shape (`app/desktop/src/prefs.ts`)

Add a `viewer` block to `ShellPrefs`, keep the file electron-free, schema `version: 1` (additive, absent-tolerant), keep tmp+rename writes and per-key fallback. Proposed shape (plan may refine names):

```ts
export interface ViewerShortcuts {
  overrides: Record<string, { code: string; tier: BindingTier } | null>;
  macros: Array<{
    actionId: string;            // "macro:<slug>"
    kind: "macro";
    label: string;
    target: { type: "riff"; riff_preset: string } | { type: "palette"; paletteActionId: string };
  }>;
}

/** Absent key = never set (seedable). Present = the user's app-wide choice. */
export interface ViewerPrefs {
  terminalFontSize?: number | null; // null = explicit "device default" (Reset)
  sidebarOpen?: boolean;
  sidebarWidth?: number;
  shortcuts?: ViewerShortcuts;      // keybindings + macros: ONE key, written together
}

export interface ShellPrefs {
  strip: { effect: StripEffect; motion: StripMotion };
  view: { zoomLevel: number };      // change 1, main-only
  viewer: ViewerPrefs;              // always present in a new shell's payload (possibly {})
}
```

On disk:

```json
{
  "version": 1,
  "strip": { "effect": "glow", "motion": "slide" },
  "view": { "zoomLevel": 0 },
  "viewer": {
    "terminalFontSize": 15,
    "sidebarOpen": true,
    "sidebarWidth": 260,
    "shortcuts": {
      "overrides": { "palette-open": { "code": "KeyP", "tier": "cmd" }, "macro:discuss": { "code": "KeyD", "tier": "optcmd" } },
      "macros": [{ "actionId": "macro:discuss", "kind": "macro", "label": "Discuss", "target": { "type": "riff", "riff_preset": "discuss" } }]
    }
  }
}
```

- **Extensible without a schema change**: main holds a per-key validator table (e.g. `VIEWER_PREF_KEYS: Record<ViewerPrefKey, (v: unknown) => ParsedOrInvalid>`); `parsePrefs` keeps each valid present key and drops invalid ones (per-key fallback to absent); `prefs:set` accepts `viewer.<key>` for keys in the table. A later key = one table row (and its SPA consumer). Add no keys beyond the five preferences in this change.
- **Keybindings and macros are one key (`viewer.shortcuts`)** so the "move together" invariant is structural: one write carries both, so a macro and its combo can never land in different states, and `removeMacro`'s two-store cleanup becomes one write.
- **Validation (main-side, whole-value, on EVERY write)** — user-confirmed requirement (asked: accept cross-host reach with main-side validation, no extra prompt). Every `prefs:set` (and seed) of a viewer key runs its validator in main before anything is persisted or broadcast; an invalid value is rejected with `{ok:false, error:"Invalid request"}`, nothing is written, nothing is broadcast. `parsePrefs` applies the same validators on load, so a hand-edited or corrupt `prefs.json` cannot inject an invalid value either. The three checks the user named are concrete below — **shape** (exact types, discriminated union, no unknown fields kept), **size limits** (entry counts and string lengths), and **the fixed set of binding tiers**:
  - `terminalFontSize`: `null`, or a finite number clamped to `[8, 24]` (mirror of `TERMINAL_FONT_BOUNDS`).
  - `sidebarOpen`: boolean.
  - `sidebarWidth`: finite number clamped to `[160, 400]` (mirror of `SIDEBAR_WIDTH_BOUNDS`).
  - `shortcuts`: whole-or-nothing (the `nameplate:set` posture — reject the write rather than silently dropping entries, since a partial accept of a shortcuts blob would orphan macros or bindings). `overrides`: ≤ 256 entries; key a string 1–128 chars; value `null` or `{code, tier}` with `code` matching `^[A-Za-z0-9]{1,32}$` (KeyboardEvent.code names) and `tier ∈ {"shifted","cmd","ctrl","optcmd"}` (closed set, mirrored from `lib/keybindings.ts` `BindingTier`). `macros`: ≤ 100 entries; `actionId` starts `macro:` and is ≤ 128 chars and unique; `kind === "macro"`; `label` 1–128 chars; `target` exactly one of the two discriminants, `riff_preset` / `paletteActionId` a non-empty string ≤ 128 chars, and a palette target must not itself be a `macro:` id (no recursion — mirrors `executeMacro`). Re-project (drop unknown fields).
  - The palette-action-id vocabulary is **not** closed main-side: it is SPA-version-dependent and differs between hosts on different HexoKit versions; an unknown id already resolves to "no handler" in the SPA (`fromPalette` → undefined; `resolveBindings` maps only known `defaults`). The shell is version-independent of the hosts, so it cannot own that list.
- **Mirrored constants**: the SPA and desktop packages share no code; the bounds/tier set are mirrored the way `STRIP_EFFECTS` is mirrored in `lib/shell-strip.ts` today, with a cross-reference comment on both sides.

### Bridge (`app/desktop/src/main.ts`, `preload.ts`)

- `prefs:get` / `prefs:changed` payloads carry the `viewer` block (always present, possibly `{}`) — this is the SPA's capability signal (correction 2).
- `prefs:set` accepts `viewer.terminalFontSize | viewer.sidebarOpen | viewer.sidebarWidth | viewer.shortcuts` with the validators above; `strip.*` unchanged; `view.zoomLevel` stays main-only (change 1). Success → persist → `broadcastToHostViews("prefs:changed", next)` as today.
- **Seed**: a set-if-absent operation for first-run seeding (correction 4). Shape is a plan decision — either a new member `prefs.seed(entries)` → `prefs:seed` channel, or an `ifAbsent` flag on the `prefs:set` payload; both need a preload change. Main applies each entry only when that viewer key is absent, persists once, and broadcasts only if anything changed.
- Preload: widen `set`'s value type to `unknown`; update the group doc comment (`prefs`: strip effect/motion **and viewer prefs**). Gating stays `isHostsSender` (see § Security).

### SPA (`app/frontend/src/`)

**Mode selection** (per page load, resolved asynchronously):

- **Browser, or shell without the `prefs` group, or a shell whose `prefs:get` payload lacks `viewer`** → today's behaviour exactly: localStorage read at init, localStorage writes, `storage`-event cross-tab sync.
- **Shell with `viewer`** → app store authoritative; localStorage is a **first-paint cache** (the `hexokit-instance-color` precedent — never authoritative).

**Shell flow** (new helper module, e.g. `lib/viewer-prefs.ts`, plus typed helpers in `lib/shell.ts` beside `getShellStripPrefs` / `setShellPref` / `onShellPrefsChange`, all following the optional-invoker pattern — structural narrowing, `null`/`false`/no-op disposer, never a throw, no `as` casts):

1. First render reads localStorage synchronously exactly as today (no flash of a different default).
2. `prefs.get()` resolves → parse the `viewer` block (validated, type-narrowed). For each key:
   - **present** → apply to state (overriding the localStorage value) and echo to localStorage (keeps the next first paint of this host close to the app value);
   - **absent** and this origin's localStorage holds a value → **seed** it (set-if-absent); the broadcast then applies whatever won.
   - **absent** and no local value → stay at the device default; nothing written.
3. Subscribe to `prefs:changed` → apply + echo. A change on any host in any window updates every open host live (no polling — push only).
4. Writes go to the bridge (`viewer.<key>`), not to localStorage-as-truth. Font steps compute from the current effective value and send the absolute result; Reset sends `null`; sidebar width is sent once at drag end (`persistSidebarWidth`), in-memory during drag as today; sidebar toggle sends the boolean.
5. Keybindings/macros: `useKeybindings` and `useMacros` keep their public API. In shell mode their "current stored" reads come from a module-level mirror (populated by get/changed and updated by this view's own writes), and every mutation (`setBinding`, `resetBinding`, `resetAll`, `addMacro`, `removeMacro`) writes the whole `shortcuts` value `{overrides, macros}` in one `prefs:set`. The legacy normalizations (`parseOverrides`' `operator-console` → `quake-terminal`, `migrateLegacyMacros`' `preset` → `riff_preset`) run on the local values **before** seeding so the app store only ever holds the current shape. Echo writes into localStorage fire `storage` events in same-origin windows; in shell mode the hooks follow the app store, so those events must not become a second source of truth (plan detail: ignore them in shell mode or make them idempotent).
6. Concurrency: last-writer-wins per key across hosts (single user at one device). Whether the writing view applies its own change optimistically or follows the broadcast (the `useStripPrefs` precedent, IPC is ordered) is a plan detail; the plan must avoid a visible flicker on rapid font steps.

**First run after upgrade**: the app values start from the first host opened on the new shell + new SPA (step 2's seed). Other hosts' older localStorage values are then ignored — not merged, not deleted (they are overwritten by the echo the first time each host loads in the shell). Seeding is per key, so a host with only a stored font seeds only the font; another host may later seed the width.

**Version skew** (both directions, no special code beyond mode selection): a host serving an older SPA keeps its per-host localStorage behaviour until that host is updated; a newer SPA in an older shell (no `prefs` group, or `prefs:get` without `viewer` — e.g. change 1's shell) falls back to localStorage.

### Settings and copy

- **Appearance tab**: in shell mode with viewer prefs, `TerminalFontControl` renders inside the existing **"This app"** group (`ScopeHeading` label `This app`, hint `stored in HexoKit Desktop · applies to every host you open in it`, currently rendered by `SettingsStripPrefs` only when `isShell() && prefs.canSet`) with a sublabel that no longer says "stored in this browser only" (e.g. `8–24px`). In a browser — or a shell without viewer prefs — it stays under **"This device"** with today's sublabel. The "This app" section must render when either the strip prefs or the viewer prefs are available (today it renders only for strip prefs). No new surface, no new tab (Constitution IV — rows/labels on the single settings surface).
- **Shortcuts tab footer**: stays truthful in both environments — browser keeps `app & custom bindings are stored in this browser (localStorage · hexokit-keybindings)`; shell mode reads e.g. `app & custom bindings are stored in HexoKit Desktop (prefs.json · viewer.shortcuts) and apply to every host`. "Reset all" resets the app-wide value in shell mode.
- **Missing riff preset**: keep the existing `missing riff preset` badge and its behaviour (never hide, never delete; palette entry and chord stay; running fails with the existing error toast). Reword the badge title from "this group's riff presets" to a host-accurate phrase (e.g. "not defined on this host — riff presets are per host; running it here fails with an error toast"), because app-wide macros will now routinely land on hosts that lack their preset.
- Sidebar: no Settings row exists (correction 1); no row is added.

### Sidebar open: only manual toggles save (user decision)

Asked and decided by the user: option (b). **In the desktop app (shell with viewer prefs)**, only explicit user toggles write the app-wide `viewer.sidebarOpen`:

- the top-bar sidebar toggle button (`onToggleSidebar` in `app.tsx` ~5672 and the board twin in `board-page.tsx` ~902);
- the `sidebar-toggle` chord handled in `components/shell/shell.tsx` (default ⌘B on macOS, ⇧Ctrl+B on Windows/Linux, rebindable — correction 10);
- the palette actions `Sidebar: Toggle` (`sidebar-toggle`) and `Sidebar: Focus` (`sidebar-focus`, which opens the sidebar) in `hooks/use-global-palette-actions.ts`.

Every **automatic** close — the eight `if (isMobile) setSidebarOpen(false)` navigation sites (app.tsx ~394, ~2886, ~2924, ~3260, ~5042, ~5587; `components/sidebar/index.tsx` ~320; `board-page.tsx` ~981) — changes the sidebar state **in memory only** for that view: no bridge write, no localStorage echo, no broadcast. The mobile-drawer dismiss paths (backdrop tap `shell.tsx` ~392, the focus-trap escape ~253) are not in the user's list and are treated as in-memory too (they close an overlay drawer; reopening it is a manual toggle). The in-memory state is overwritten by the next `prefs:changed` broadcast or the next manual toggle.

Implementation shape (plan may refine): split `ChromeDispatch.setSidebarOpen` the way sidebar width is already split — an in-memory setter for automatic closes and a persisting setter for the manual sites (e.g. `setSidebarOpen(open, { persist: false })` or a separate `toggleSidebarManual`), so each call site states its intent.

**Browser behaviour outside the shell stays exactly as today**: every `setSidebarOpen` call, automatic or manual, persists to `localStorage["hexokit-sidebar-open"]` as now. Tests: a frontend unit test that, in shell mode, a mobile auto-close does not call `prefs.set` while the toggle/chord/palette do; and that in browser mode the auto-close still writes localStorage.

### Constitution amendment (user decision — an apply task)

Asked and decided by the user: amend Principle IV in this change. Apply edits `fab/project/constitution.md` (this intake does not):

- **Principle IV** — after the clause "per-viewer state lives in localStorage", add one sentence naming the desktop app's own store as the per-viewer store inside the desktop app, e.g.: *"Inside the desktop app (`app/desktop`), per-viewer state lives in the app's own store (`<userData>/prefs.json`), so it follows the viewer across every host the app opens; in a browser, localStorage remains the per-viewer store."* Exact wording is an apply detail; it must name `<userData>/prefs.json` and keep localStorage as the browser's per-viewer store.
- **Governance line** — bump the version by a **minor** step and set `Last Amended` to the date the change lands. Versioning practice from the file's git history: substantive rule additions or new carve-outs bump minor (2.2.0→2.3.0 Agents settings tab, 2.3.0→2.4.0 settings deep-link overlay, 1.14.0→1.15.0 daemon port config key); patch bumps are used for renames/wording sweeps (1.15.0→1.15.1 home migration, 1.15.1→1.15.2 brand-string sweep, 1.15.2→1.15.3 state-home move). Adding a new per-viewer storage location is a substantive layering addition → minor. Current line: `**Version**: 2.4.0 | **Ratified**: 2026-03-02 | **Last Amended**: 2026-12-03` → expected `2.5.0` with `Last Amended` = landing date (2026-12-05 if it lands today). Change 1's branch does not touch the constitution; if another change bumps it first, take the next minor from whatever is current at landing.

### Security (Constitution I)

- **What a host page can now do**: write the app-wide `viewer.shortcuts`, which takes effect on every other host the user opens in the app — rebinding existing builtin actions to other chords, unbinding them, or adding a macro whose target is a riff preset **name** or a palette action id, and binding it.
- **What bounds it**: no shell strings anywhere (riff targets are preset names; the skill lives in the *target host's own* preset definitions, and `/api/riff` validates them server-side); palette targets dispatch existing in-app actions, and the destructive ones (`Group: Kill`, `Tab: Kill`) open confirm dialogs; macro→macro recursion is rejected; chords are modifier tiers only (no bare keys); the Shortcuts panel shows every binding and macro. Main validates shape, size and the tier closed set (above) so a hostile payload cannot bloat `prefs.json` or break parsing for other hosts.
- **Trust model — user-confirmed** (asked: accept, with main-side validation; no extra prompt): registered hosts are already mutually trusted by the shell — any registered host page can already re-point (`servers:set-url`), rename, reorder or remove another host's registration (correction 8). Cross-host reach through viewer prefs is accepted with no additional gate or confirmation prompt; the requirement is the main-side validation on every write (§ Store shape → Validation: shape, size limits, fixed tier set). Record this reasoning in `desktop-shell.md` § Security Wiring.

### Tests (always via `just` recipes)

- **Desktop unit** (`app/desktop/src/prefs.test.ts`, `just test-desktop-unit`): absent `viewer` → `{}`; each key round-trips; font `null` survives and is distinct from absent; clamps for font and width; non-finite / wrong type drops just that key without touching `strip`/`view`/other viewer keys; `shortcuts` whole-or-nothing (over-cap, bad tier, bad code, non-`macro:` id, duplicate id, macro-recursive palette target → rejected); unknown viewer key rejected by `setPref`; set-if-absent writes only absent keys and reports whether anything changed; `view.zoomLevel` still not settable; written file keeps `version: 1` and all blocks.
- **Frontend unit** (`just test-frontend`, vitest with a stubbed `window.runkitShell`): `lib/shell.ts` viewer helpers (narrowing, rejection, malformed payload); ChromeProvider in shell mode — first paint from localStorage, app value overrides + echoes, seeds when absent, does not seed over explicit `null`, follows `prefs:changed`, falls back to localStorage when `viewer` is missing; keybindings/macros in shell mode — `setBinding`/`addMacro`/`removeMacro` write one combined `shortcuts` value, steal-detection uses the mirror, legacy shapes normalized before seed; Settings — font row under "This app" in shell mode and under "This device" otherwise; Shortcuts footer text per mode; missing-preset badge copy. Existing localStorage-mode tests stay green unchanged (browser behaviour unchanged).
- **Desktop Electron e2e** (`just test-desktop-e2e`, new spec beside `app-zoom.spec.ts`, Proves/Steps JSDoc + file header per Constitution § Test Intent Comments): two hosts on different origins — step the font on host A, switch to B → B's terminal font matches; drag the sidebar on A → B's width matches after switch; a host with pre-existing localStorage values seeds the app store on first open and a second host's different old values are ignored; relaunch with the same `userData` → values persist; a keybinding override and a macro created on A exist on B. Known environment notes: the Linux host-cycle e2e test needs `libXtst` supplied on this machine; the browser e2e `app/frontend/tests/e2e/compose-strip.spec.ts:213` fails independently of these changes.

### PR evidence (Constitution § PR Evidence)

- The diff touches `app/desktop/src/` and the `runkitShell` bridge path → **shell recording required**: `just demo <name> --before` with a spec at `app/desktop/tests/demo/<name>.demo.ts` (e.g. `viewer-prefs-across-hosts`), reusing change 1's two-host demo setup (`app-wide-zoom.demo.ts`). Scenario: step the terminal font and resize the sidebar on host A, switch to host B via the titlebar host squares. **Before**: B unchanged. **After**: B matches. Note: unlike zoom, two hosts on the same hostname with different ports already diverge (localStorage is per-origin incl. port), so the Before needs no hostname trick. Because the change is stacked, `--before`'s default base is the merge-base with the change's base branch (change 1's branch) — that is the correct Before.
- **Web lane**: browser behaviour is intended to be unchanged (fallback path), so there is no Before/After difference to record; the PR body states `No web recording: browser behaviour unchanged — localStorage path, covered by unit tests` and lists the frontend tests.
- macOS-only shell behaviour (⌘ chords for the rebinding demo, if shown) is not recordable by `just demo`; state it if relevant.

## Affected Memory

- `run-kit/desktop-shell`: (modify) § Desktop App Prefs — the `viewer` block, its keys, validation, absent-vs-null, set-if-absent seed, extensible key table; § `window.runkitShell` Bridge — `prefs` group carries viewer prefs, `viewer` block as capability signal, widened `set`, seed member/flag; § Security Wiring — cross-host write reach accepted, reasoning.
- `run-kit/ui/dialogs-and-state`: (modify) scope groups — font row under "This app" in the shell / "This device" in a browser; "This app" renders for strip OR viewer prefs; Shortcuts tab storage footer per environment.
- `run-kit/ui/terminal`: (modify) § Terminal Font Size — app-wide in the desktop app (app store authoritative, localStorage first-paint cache, seeding, Reset = explicit null).
- `run-kit/ui/routes-and-shell`: (modify) ChromeProvider — shell-mode persistence for sidebar open/width and font; sidebar width persistence at drag end goes to the app store.
- `run-kit/ui/keyboard-and-palette`: (modify) keybindings/macros persistence — `viewer.shortcuts` in the shell (one combined key), localStorage in a browser; missing-preset badge copy.
- `run-kit/ui/sidebar`: (modify) sidebar open/width are app-wide in the desktop app; in the shell only manual toggles (button, `sidebar-toggle` chord, palette) save sidebar-open, automatic mobile-mode closes stay in memory; browser unchanged.

## Impact

- `app/desktop/src/prefs.ts`, `prefs.test.ts` — `viewer` block, key validator table, seed op.
- `app/desktop/src/main.ts` — `prefs:set` accepts viewer keys; seed handling; comments.
- `app/desktop/src/preload.ts` — widen `set`, add seed member (or payload flag), doc comment.
- `app/frontend/src/lib/shell.ts` — typed viewer-prefs helpers (get/set/seed/onChange).
- New `app/frontend/src/lib/viewer-prefs.ts` (parse/validate the `viewer` payload, mirrored bounds) + tests.
- `app/frontend/src/contexts/chrome-context.tsx` (+ test) — shell-mode font/sidebar persistence.
- `app/frontend/src/lib/keybindings.ts`, `hooks/use-keybindings.ts`, `lib/macros.ts`, `hooks/use-macros.ts` (+ tests) — store abstraction (localStorage vs app store mirror).
- `app/frontend/src/components/settings-dialog.tsx`, `settings-strip-prefs.tsx`, `settings-shortcuts-panel.tsx` (+ tests) — grouping, footer, badge copy.
- `app/desktop/tests/e2e/` — new spec; `app/desktop/tests/demo/` — new demo spec.
- `app/frontend/src/app.tsx`, `components/sidebar/index.tsx`, `components/board/board-page.tsx`, `components/shell/shell.tsx`, `hooks/use-global-palette-actions.ts` — sidebar-open call sites declare manual (persist) vs automatic (in-memory).
- `fab/project/constitution.md` — Principle IV sentence (desktop app store is the per-viewer store inside the desktop app) + governance line minor bump and `Last Amended` (apply task).
- No backend change. No change to theme, zoom, or any out-of-scope key.
- **Stacking**: branch from `261204-ctk1-app-wide-desktop-zoom` (base branch = that branch); if change 1 merges first, retarget to `main`.
- **Explicitly out of scope** (possible follow-ups): sidebar section toggles and panel heights, quake terminal opacity/geometry, compose-strip on/off, palette MRU, any other `hexokit-*` key; per-host entity state (`hexokit-last-window:{server}`, collapsed groups, `rk-layout:` keys, drafts, sent history) which must stay per host; theme; the plain browser; overall zoom.

## Open Questions

- Seed channel shape: a new `prefs.seed` member/channel vs an `ifAbsent` flag on `prefs:set` (plan decision; both require a preload change).
- Writer-side update: optimistic local apply vs follow-the-broadcast (plan decision; must not flicker on rapid font steps).

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Desktop app only; plain-browser behaviour unchanged (localStorage path kept as-is) | Discussed — user decided; two origins cannot share localStorage and there is no cross-host user identity | S:95 R:85 A:90 D:95 |
| 2 | Certain | One app-wide value per preference; no per-host override | Discussed — user rejected per-host override | S:95 R:75 A:90 D:95 |
| 3 | Certain | Scope is exactly font size, sidebar open, sidebar width, keybindings, macros; theme/zoom/other keys out | Discussed — user listed the set and the exclusions | S:95 R:85 A:90 D:90 |
| 4 | Confident | Store in `<userData>/prefs.json` under a new `viewer` block via `prefs.ts`, schema `version: 1`, with a per-key validator table so later keys need no schema change | Discussed mechanism; prefs.ts is the app-scoped store; change 1 added `view` the same additive way | S:80 R:70 A:80 D:65 |
| 5 | Confident | SPA reads/writes through the existing `prefs` bridge group; `prefs:changed` broadcast gives live updates to every host view in every window | Discussed; verified `broadcastToHostViews` covers every `views.entries` host view | S:85 R:70 A:85 D:75 |
| 6 | Confident | Capability detection by the `viewer` block in the `prefs:get` payload, not by `canUseShellPrefs()` | Code: `canUseShellPrefs` is true on every strip-prefs shell; older `setPref` rejects unknown keys | S:60 R:80 A:85 D:75 |
| 7 | Confident | localStorage stays the first-paint cache; app value overrides when it lands and is echoed back to localStorage | Discussed; `hexokit-instance-color` paint-cache precedent verified | S:80 R:80 A:80 D:70 |
| 8 | Confident | Absent key = never set (seedable); explicit `null` font = Reset (not seedable) | Code: SPA conflates null/absent today; seeding would otherwise undo a Reset | S:50 R:75 A:80 D:70 |
| 9 | Confident | First run: first host opened on new shell+SPA seeds each absent key from its localStorage; other hosts' old values ignored, not merged or deleted | Discussed — user's rule; per-key granularity is the natural reading | S:85 R:75 A:75 D:70 |
| 10 | Certain | Seeding is a main-side set-if-absent operation (new `prefs:seed` member or `ifAbsent` flag) | Asked — user confirmed: main-side set-if-absent, once per setting, only for settings never set app-wide; channel shape (`prefs:seed` vs `ifAbsent`) stays a plan decision. SPA-side check-then-set would race across windows restoring at launch | S:90 R:75 A:80 D:80 |
| 11 | Certain | Keybindings + macros stored as ONE key `viewer.shortcuts = {overrides, macros}`, written whole | Asked — user confirmed: keybindings and macros stored and validated together as one unit, written whole; makes the move-together invariant atomic | S:90 R:70 A:80 D:85 |
| 12 | Certain | Main validation: font null or clamp [8,24]; width clamp [160,400]; shortcuts whole-or-nothing with caps (≤256 overrides, ≤100 macros, strings ≤128, code `^[A-Za-z0-9]{1,32}$`, tier closed set); palette ids not closed | Asked — user confirmed the exact limits after being shown the numbers; a write breaking any limit is rejected whole. Tier is the only version-stable closed set; palette ids stay open | S:90 R:80 A:80 D:85 |
| 13 | Certain | Accept cross-host write reach of viewer prefs with main-side validation (shape, size limits, fixed tier set) on every write; no extra gate or prompt | Asked — user chose accept with main-side validation; consistent with code (`servers:*` already grants stronger cross-host reach; no shell strings; destructive palette actions confirm) | S:95 R:75 A:90 D:90 |
| 14 | Confident | Missing riff preset: keep the existing Shortcuts badge + error-toast behaviour (never hide/delete), reword the badge title to be host-accurate; no palette-entry disabling | Code: badge exists today; description says build on it; palette-time disabling would need a new fetch | S:70 R:85 A:70 D:55 |
| 15 | Confident | Settings: font row moves to "This app" in shell-with-viewer mode, stays "This device" otherwise; "This app" renders for strip OR viewer prefs; Shortcuts footer per mode; sidebar gets no row | Description + code (sidebar has no Settings row; footer hint exists); Constitution IV — no new surface | S:75 R:85 A:80 D:70 |
| 16 | Confident | Keybinding/macro hooks keep their API; in shell mode reads come from an in-memory mirror and each mutation writes the whole shortcuts value | Code: hooks read-modify-write localStorage synchronously; async IPC needs a mirror | S:55 R:75 A:75 D:65 |
| 17 | Confident | Legacy normalizations (operator-console→quake-terminal, preset→riff_preset) run before seeding | Code: both migrations exist SPA-side; keeps the app store in the current shape | S:45 R:85 A:80 D:75 |
| 18 | Certain | Amend Constitution Principle IV in this change: one sentence naming `<userData>/prefs.json` as the per-viewer store inside the desktop app (localStorage stays the browser's), governance line minor bump (2.4.0 → 2.5.0 expected) + `Last Amended` = landing date; edited at apply, not intake | Asked — user chose amend in this change; minor-vs-patch from the file's git history (rule additions minor, wording sweeps patch) | S:95 R:80 A:85 D:85 |
| 19 | Confident | Evidence: shell recording via `just demo <name> --before` (two hosts, font + sidebar width); no web-lane recording, stated in PR body | Constitution § PR Evidence (diff touches `app/desktop/src/` + bridge); browser behaviour unchanged | S:70 R:85 A:70 D:60 |
| 20 | Certain | Tests: prefs.test.ts units, frontend vitest for shell/fallback modes, new desktop e2e spec with Proves/Steps JSDoc, all via `just` recipes | code-quality.md (new behaviour needs tests), constitution Test Intent Comments, context.md (`just` only) | S:80 R:85 A:90 D:80 |
| 21 | Certain | Stack on change 1's branch (base `261204-ctk1-app-wide-desktop-zoom`) | Discussed — both changes extend prefs.ts | S:90 R:80 A:85 D:90 |
| 22 | Certain | In the desktop app only manual toggles save sidebar-open (toggle button, `sidebar-toggle` chord — default ⌘B / ⇧Ctrl+B, palette `Sidebar: Toggle`/`Sidebar: Focus`); the 8 `if (isMobile) setSidebarOpen(false)` auto-closes stay in memory; browser unchanged | Asked — user chose (b) "only manual toggles save"; user named the chord Cmd+\ / Ctrl+\ but the code's binding is KeyB — code wins | S:95 R:80 A:85 D:85 |
| 23 | Certain | Mobile-drawer dismiss paths (backdrop tap, focus-trap escape) count as automatic (in-memory), since they are not in the user's list of saving actions | Asked — user confirmed: backdrop tap and Escape on the narrow-window drawer are automatic closes, kept in memory, not saved app-wide | S:90 R:85 A:80 D:85 |

23 assumptions (12 certain, 11 confident, 0 tentative, 0 unresolved).
