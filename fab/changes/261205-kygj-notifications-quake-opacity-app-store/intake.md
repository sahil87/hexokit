# Intake: Notifications and Quake Terminal Opacity Move to the Desktop App's Store

**Change**: 261205-kygj-notifications-quake-opacity-app-store
**Created**: 2026-12-05

## Origin

Dispatched by `/fab-proceed` (promptless, defer-and-surface) with a description synthesized from a discussion. It is the follow-on the user asked for after the Settings scope work (`261205-5n1y-settings-scope-margin-marks`, PR #1264): *"notifications and quake should later move to the app — if small do it as a follow-on now"*. The design study `docs/wiki/settings-scope-studies.html` § Decisions already records "Notifications and quake terminal opacity move to the app in a follow-on change, so that shortcuts are the only values left in 'Only here'".

**Starting point**: this change is built on `main` right after PR #1264 (5n1y) squash-merges. That PR's branch `261205-5n1y-settings-scope-margin-marks` is the starting point, and the code was read there. Before it, `261204-sfqw-viewer-prefs-follow-across-hosts` (PR #1262, merged) added the `viewer` block to `prefs.json` for terminal font size and sidebar open/width.

Decisions made by the user (not open for reinterpretation):

1. **Both values move to the app store in the desktop app.** One value for the whole app, no per-host override. This is the same rule as terminal font and sidebar.
2. **The plain browser is unchanged.** Web Push stays a per-browser, per-host subscription, and quake opacity stays in this browser's localStorage.
3. **Keybindings and macros are NOT part of this change** (they stay per host), and neither is any other localStorage key (quake geometry included).
4. **Keep it small.**

The rejected alternatives are inherited from the sfqw intake: a per-host override on top of the app value, syncing through a host, and the shell writing into each host's localStorage.

## Why

**Problem.** Inside the desktop app every registered host is its own web origin (scheme + host + port), so localStorage is per host. Two per-viewer preferences still live there:

| Preference | Storage key | Owner | Settings row |
|---|---|---|---|
| Desktop-shell notifications switch | `hexokit-shell-notifications` (`"on"` = enabled, absent = disabled) | `lib/shell-notifications.ts` (`isShellNotificationsEnabled` / `setShellNotificationsEnabled`), consumed by `hooks/use-push-subscription.ts` and `showShellNotification` | General → Notifications |
| Quake terminal opacity | `hexokit-quake-terminal-opacity` (0.5–1.0, default 0.95; retired fallback key `runkit-operator-console-opacity`) | `lib/quake-terminal.ts` (`readQuakeOpacity` / `writeQuakeOpacity` / `useQuakeOpacity`, in-module pub/sub + cross-tab `storage` event) | Appearance → Terminal → Quake terminal opacity |

When notifications are enabled on one host, they stay off on the others. An opacity set on one host does not apply on the next. Since 5n1y, Settings marks both rows **Only here** ("saved for {host} inside this app · not shared"), which is truthful but not what the user wants.

**Why.** Both are preferences of the person at this device, like terminal font size and sidebar width, which already follow the user across hosts. The user decided these two should too.

**If not fixed**, the user has to turn on notifications and set the glass on every host separately, and the values drift.

**Why this approach.** The desktop app already has the validated, atomic `prefs.json` store with a per-key validator table (`VIEWER_VALIDATORS` in `app/desktop/src/prefs.ts`), main-side set-if-absent seeding (`seedViewerPrefs`), and a renderer viewer-prefs store that keeps localStorage as a first-paint cache. Adding two keys follows the path sfqw built. The work is mainly in **mixed versions**: hosts serve their own pages, and the desktop app updates separately.

## What Changes

### Verified against the code (corrections and refinements to the description)

1. **An older page DOES get disturbed by any `prefs:changed` broadcast. Its parser ignoring unknown keys is not enough.** An older page (the 5n1y page about to merge) parses broadcasts with `parseViewerPrefs` (`lib/viewer-prefs.ts`), which keeps only `terminalFontSize`, `sidebarOpen` and `sidebarWidth`. Unknown keys in the snapshot are therefore ignored. However, `viewer-prefs-store.ts` increments `broadcastCount` on **every** `prefs:changed` broadcast (line ~65). `ChromeProvider` computes `sidebarOpen = dismissedAt !== viewer.broadcastCount && …` (`contexts/chrome-context.tsx` ~181), so any broadcast, whatever it carries, reopens a sidebar drawer that was dismissed in a narrow window. This is the same failure 5n1y hit with zoom (5n1y plan R6a). **Consequence: a write or seed of either new key MUST NOT be broadcast on `prefs:changed`.** If it were, dragging the quake opacity slider on one host would reopen dismissed drawers on every host that still serves an older page. (Strip pref writes and font/sidebar writes already broadcast `prefs:changed` today. That behaviour predates this change and stays as it is.)
2. **An older app rejects a whole seed batch that contains an unknown key, not just that key.** `seedViewerPrefs` returns `null` (→ `{ok:false,"Invalid request"}`) as soon as one entry fails `isViewerKey`. A new page that adds the new keys to its seed batch on a 5n1y/sfqw app would therefore silently lose its font/sidebar seed too. `setPref` likewise rejects an unknown `viewer.*` key. The new keys may enter a seed batch or a `set` only when the app's capability for them has been detected.
3. **Absent-in-snapshot is ambiguous on its own.** The 5n1y/sfqw app's `prefs:get` returns a `viewer` block that never contains the new keys. The new page cannot tell "never set (seedable)" from "this app does not know the key" from the snapshot alone. The capability therefore has to come from somewhere other than key presence (see § Capability signal).
4. **There is no disable action today.** `setShellNotificationsEnabled(false)` exists (it removes the key), but nothing calls it with `false`. `usePushSubscription` offers only Enable and Send test (palette: `Notifications: Enable notifications` / `Notifications: Enabled ✓` + `Notifications: Send test notification`). The current per-host flag has no UI to turn it off either.
5. **No permission step in the shell.** Main grants `notifications` through `session.defaultSession.setPermissionRequestHandler` (`ALLOWED_PERMISSIONS` in `app/desktop/src/main.ts`) for every host view. `showShellNotification` calls `new Notification(...)` directly. Moving the flag adds no permission prompt.
6. **What "enabled" gates.** `showShellNotification(payload, navigate)` returns early unless `isShell() && isShellNotificationsEnabled() && typeof Notification === "function"`. It is called by `useShellNotifications()` for each host-global `notify` event on that host view's own `/ws/state` socket (`SessionContext.subscribeNotify`). It dedupes through `localStorage["hexokit-notify-claim-<id>"]`, which is per origin: views of the same host in several windows/popouts converge on one popup. Different hosts send different events, so no cross-host dedupe is needed and the claim keys stay in localStorage, unchanged. `usePushSubscription` reads the flag **once on mount** (`useEffect` → `setState(isShellNotificationsEnabled() ? "subscribed" : "default")`). It must start following the store, because another host can now change the flag.
7. **The Notifications sublabel is already host-specific.** On the 5n1y branch the shell sublabel reads `OS notifications for {host}` (meta `hexokit-shell-notifications`, `scope="local"`), not the older `OS notifications from this app`. The browser sublabel reads `Web Push to this browser for {host}`.
8. **The strip shows no counts.** The 5n1y scope strip (`components/settings-scope-mark.tsx`) renders one cell per scope with a mark, name, role and hint, and no row counts. The description says "counts follow automatically", but there are none, so the strip needs no change. "Kept elsewhere" (`settings-all-panel.tsx`) lists only Overall zoom and sidebar open/width. It does not list either of these two values, since both have their own rows, so it needs no change either.
9. **Confirmed as described**: `VIEWER_VALIDATORS` per-key table, and unknown keys rejected on write and dropped on read. `isHostsSender` gate on `prefs:get/set/seed`. `broadcastToHostViews` reaches every host view in every window, detached views and popouts included. localStorage is the first-paint cache (`cacheViewerPrefs` / `readViewerSeed` in `viewer-prefs-cache.ts`). Main-side set-if-absent with first-valid-seed-wins. Quake opacity bounds are 0.5–1.0, step 0.05 (slider), default 0.95, clamp-only on read and write. Same-tab `notifyPref` + cross-tab `storage` event. `hexokit-quake-terminal-geometry` has its own store and stays per origin.

### Store shape (`app/desktop/src/prefs.ts`)

Add two keys to `ViewerValues` and `VIEWER_VALIDATORS`. Names are proposed and the plan may refine them, keeping both sides mirrored:

```ts
interface ViewerValues {
  terminalFontSize: number | null;
  sidebarOpen: boolean;
  sidebarWidth: number;
  shellNotifications: boolean;   // new — true = OS notifications on for every host view
  quakeOpacity: number;          // new — finite number clamped to [0.5, 1.0]
}

// Keep aligned with app/frontend/src/lib/quake-terminal.ts (QUAKE_OPACITY_MIN/MAX).
const QUAKE_OPACITY_BOUNDS = { min: 0.5, max: 1.0 };

const VIEWER_VALIDATORS = {
  …,
  shellNotifications: (value) => typeof value === "boolean" ? value : undefined,
  quakeOpacity: (value) => parseBoundedNumber(value, QUAKE_OPACITY_BOUNDS),
};
```

On disk (schema stays `version: 1`, additive):

```json
{
  "version": 1,
  "strip": { "effect": "glow", "motion": "slide" },
  "view": { "zoomLevel": 0 },
  "viewer": { "terminalFontSize": 15, "sidebarWidth": 260, "shellNotifications": true, "quakeOpacity": 0.85 }
}
```

- Validation on every set, seed and load, exactly as for the existing viewer keys. Invalid → `{ok:false,error:"Invalid request"}`, nothing written, nothing broadcast. Unknown keys stay rejected. A retired `shortcuts` key is still dropped.
- Absent = never set (seedable). `shellNotifications: false` is a valid explicit value. It blocks seeding, and a later disable control could write it with no shell change.
- `parseBoundedNumber` clamps and does not snap to 0.05, which matches the browser path (`clampQuakeOpacity`).

### Broadcast routing and the capability signal (`app/desktop/src/main.ts`, `preload.ts`)

**Requirement (correction 1):** a successful `prefs:set` of `viewer.shellNotifications` / `viewer.quakeOpacity`, or a seed that changed only those keys, MUST NOT send `prefs:changed`. It is announced on a **dedicated event** that only pages built for it subscribe to, following the 5n1y `view:zoom-changed` precedent. Main saves before announcing (durable before acknowledged). A seed that changed one of the sfqw keys still sends `prefs:changed` as today, and also sends the dedicated event if a new key changed.

**Capability signal:** the preload exposes the dedicated event as a new subscription member on the `prefs` group, for example `prefs.onViewerChange(handler) → disposer` on channel `prefs:viewer-changed`. The channel, member and payload names are plan decisions. **Member presence is the capability for both new keys.** It ships in the same app release as the two validators, so a page that sees the member knows that this app stores both keys, and an absent key in its snapshot means "never set". A 5n1y/sfqw app has no such member, so the page treats both keys as local. This is the sfqw "viewer prefs and seed invoker shipped together" reasoning applied to a member that also delivers the changes. It is detected synchronously at load, before `prefs:get` resolves. If subscription registration throws or returns no callable disposer, the page falls back to localStorage for both keys. This follows the 5n1y cycle-2 rule that a value which could go stale is never shown. The payload is a plan decision. Suggestion: the persisted `viewer` block, or just the two new keys, parsed and validated renderer-side like `parseViewerPrefs`.

- `prefs:get` and the `prefs:changed` snapshots (sent for strip/font/sidebar writes) will contain the new keys inside `viewer`. Older pages drop them in `parseViewerPrefs` (verified), so that is harmless.
- Preload doc comment: `prefs` covers strip, viewer prefs **and** the new subscription. Gating stays `isHostsSender`.

### SPA (`app/frontend/src/`)

**Mode per key-pair, resolved per page load:**

| Environment | Notifications flag | Quake opacity |
|---|---|---|
| Browser | Web Push, unchanged | localStorage, unchanged |
| Desktop app without the new subscription member (sfqw/5n1y app, or no `prefs` group, or registration failed) | localStorage `hexokit-shell-notifications`, exactly as today | localStorage, exactly as today |
| Desktop app with the member | app value authoritative; localStorage = first-paint cache | app value authoritative; localStorage = first-paint cache |

**Capable-app flow.** This extends the existing viewer-prefs store (`viewer-prefs.ts`, `viewer-prefs-store.ts`, `viewer-prefs-cache.ts`, `shell.ts` helpers). Whether the two keys join the existing snapshot or sit in a sibling slice is a plan decision:

1. First paint reads localStorage exactly as today (`readQuakeOpacity()` with its retired-key fallback, `isShellNotificationsEnabled()`).
2. When `prefs:get` resolves, a present key is applied and echoed to localStorage (notifications: `true` → `"on"`, `false` → removeItem; opacity → `String(value)`, also removing the retired key as `writeQuakeOpacity` does). An absent key with a local value is seeded. Notifications seeds only when localStorage holds `"on"` (absent locally = no value, so it does not seed `false`). Opacity seeds only when the current or retired key holds a parseable value, never the 0.95 default. With no local value the key stays at its default and nothing is written.
3. The dedicated event applies and echoes the value. A `prefs:changed` snapshot that carries the keys may be applied too (same persisted state, ordered IPC).
4. Writes go to the bridge (`viewer.shellNotifications` / `viewer.quakeOpacity`). The quake slider's `onChange` sends the absolute clamped value. Because of the 0.05 step, a full sweep sends at most 11 writes, and the store's existing latest-edit-visible projection keeps the slider from flickering (no drag-end split is needed; the plan may coalesce).
5. **Neither new key may supersede a transient sidebar dismissal.** A change to these keys must not increment `broadcastCount`, or anything else `ChromeProvider` keys the dismissal on. Otherwise new pages would reopen dismissed drawers when another host moves the slider.
6. The echo writes fire `storage` events in same-origin windows. In app mode those must stay idempotent and must not become a second source of truth: the quake hook's `storage` listener rereads the same echoed value, or ignores it in app mode.
7. The new keys are added to the seed batch (`readViewerSeed`) **only** in app mode (correction 2). On an older app the batch keeps exactly today's three keys.

**Notifications.**

- `isShellNotificationsEnabled()` (used synchronously by `showShellNotification` per event) returns the effective value in app mode: the confirmed app value, or the localStorage cache until `prefs:get` resolves. Because the store echoes into the same key, reading localStorage stays correct once the value has landed.
- Enabling in app mode writes `viewer.shellNotifications = true` through the bridge. A refused write keeps the row at "Not enabled" and shows an error toast. This replaces today's "storage is blocked" read-back, and the plan decides the exact copy.
- `usePushSubscription` follows the store: the palette entries and the Settings row switch to Enabled live when another host turns the flag on. Browser `getPushState()` behaviour is unchanged.
- With one app-wide flag, every host view in every window that serves the new page starts notifying together (each on its own state-socket events, deduped per origin as today).
- **No disable control is added** (correction 4; the user said not to add one unless it falls out naturally). The store accepts `false`, so a later disable action needs no shell change.

**Quake opacity.** `useQuakeOpacity()` keeps its `[value, setter]` API. In app mode it reads the store's effective value and writes through the bridge. Elsewhere it keeps today's localStorage pub/sub. The open drawer (`components/quake-terminal.tsx` ~807) and the Settings slider both update live from the store. `useQuakeGeometry` / `hexokit-quake-terminal-geometry` is untouched.

### Settings (`components/settings-dialog.tsx`)

| Row | Desktop app with capability | Desktop app without it | Browser |
|---|---|---|---|
| Notifications | `scope="app"`, meta `viewer.shellNotifications`, sublabel `OS notifications from this app` | unchanged: `scope="local"` (Only here), meta `hexokit-shell-notifications`, sublabel `OS notifications for {host}` | unchanged: This browser, `Web Push to this browser for {host}` |
| Quake terminal opacity | `scope="app"`, meta `viewer.quakeOpacity` | unchanged: `scope="local"`, meta `hexokit-quake-terminal-opacity` | unchanged: This browser |

The status line `Enabled on this device` stays as it is.

- This follows the existing `TerminalFontControl` pattern (`appWide ? "viewer.terminalFontSize" : TERMINAL_FONT_STORAGE_KEY`, `scope={appWide ? "app" : "local"}`).
- The strip, "Kept elsewhere" and the All-settings panel need no change (correction 8). After this change, inside a capable desktop app, the only rows left marked Only here are the Shortcuts rows (keybindings, macros).
- No new surface, tab or palette action (Constitution IV and V).

### Mixed versions (the main risk; each is a requirement)

| Page \ App | sfqw/5n1y app (has `viewer`, lacks new keys and member) | New app |
|---|---|---|
| **5n1y page (older)** | as today | As today: both values stay in localStorage. Writes of the new keys by other hosts never reach this page on `prefs:changed`, so no dismissed drawer reopens. `prefs:changed` snapshots for font/strip writes carry the new keys, which `parseViewerPrefs` drops. |
| **New page** | Detects that the member is absent, uses localStorage for both keys, never sends them in `set`/`seed`, and keeps the font/sidebar seed batch exactly as today. No stale value is shown: the row marks Only here with today's meta and sublabel. | Full app mode. |

During the transition, a host still serving an older page keeps its own per-host notifications flag and opacity. The app mark on a new page reads "same on every host", which is true for every host serving the new page. This is accepted mixed-version skew and needs no special code.

### Security (Constitution I)

`prefs:set` / `prefs:seed` stay behind `isHostsSender` (every registered host origin plus the welcome page). With the new keys, any registered host page can turn OS notifications on for **every** host view and set the glass app-wide. That stays within the cross-host reach already accepted in sfqw (any host can already re-point, rename or remove another host's registration via `servers:*`, and write the font/sidebar viewer keys). The notification contents still come only from each host's own state socket. Main validates shape and bounds (boolean; finite number clamped 0.5–1.0) on every write and seed, and unknown keys are rejected. This reasoning is recorded in `desktop-shell.md` § Security Wiring.

### Tests (always through `just` recipes)

- **Desktop unit** (`app/desktop/src/prefs.test.ts`, `just test-desktop-unit`): each new key round-trips. Opacity clamps at both ends, and non-finite or wrong-type input drops just that key. `shellNotifications: false` survives and blocks a seed. The seed fills only absent new keys. The main-side routing helper (if extracted) sends `prefs:changed` only when an sfqw key changed and the dedicated event when a new key changed. Unknown keys are still rejected, and `view.zoomLevel` is still not settable.
- **Frontend unit** (`VITEST_MAX_WORKERS=3 just test-frontend`, stubbed `window.runkitShell`):
  - Capability: member present → app mode; absent, throwing or no disposer → localStorage mode.
  - Seed: the batch includes the new keys only in app mode, and the older-app batch equals today's.
  - Notifications seed only `"on"`; opacity seeds from the retired key and never seeds the default.
  - A new-key event does not reopen a dismissed drawer (`ChromeProvider`).
  - `usePushSubscription` follows a store change, and enable in app mode writes the bridge and handles a refusal.
  - `showShellNotification` gates on the app value.
  - `useQuakeOpacity` in app mode reads and writes the store, and rapid steps do not flicker.
  - Settings rows: scope, meta and sublabel per environment (`settings-dialog.test.tsx`).
  - Existing browser and localStorage tests stay green unchanged.
- **Desktop Electron e2e** (`just test-desktop-e2e`, a new spec or cases beside `viewer-prefs.spec.ts`, reusing `_viewer-prefs.ts`; Proves/Steps JSDoc and file header per Constitution § Test Intent Comments). Two hosts on distinct loopback origins:
  - Set quake opacity on A, switch to B → B's slider and drawer glass match.
  - Enable notifications on A → B's Notifications row shows Enabled with the app mark. Optionally, a `notify` event on B's rig raises a `Notification`, checked by spying on the renderer's `Notification` constructor.
  - A host with pre-existing local values seeds on first open, and a second host's different values are ignored.
  - Values persist across relaunch.
  - A new-key write leaves a dismissed narrow-window drawer on the other host dismissed.

  **Older-app fallback**: one checkout runs only the new app, so the fallback is pinned by frontend units with a member-less bridge. The plan should also run the mixed-version probes 5n1y used (base page on the new app via `RK_E2E_APP_ROOT`; new page on the base app via the `--before` shell build / `DEMO_SHELL_APP_DIR`) and record the results in plan Notes.
- Machine quirks: the Linux host-cycle desktop e2e needs `libXtst.so.6` (supplied via `LD_LIBRARY_PATH` in earlier runs). The compose-strip browser e2e cases fail locally and pass in CI.

### PR evidence (Constitution § PR Evidence)

- **Shell recording required**: the diff touches `app/desktop/src/` and the `runkitShell` bridge. Run `just demo <name> --before` (e.g. `notifications-quake-across-hosts`) with a spec at `app/desktop/tests/demo/<name>.demo.ts`, reusing `viewer-prefs-across-hosts.demo.ts`'s two-host setup.
  - Scenario: on host A, open Settings, move Quake terminal opacity and enable Notifications, then switch to host B via the titlebar squares and open Settings and the quake drawer.
  - **Before**: B shows its own opacity and "Not enabled", with Only here marks. **After**: B matches A, with app marks.
- **What cannot be shown**: OS notification popups. Under the demo's private Xvfb there is no notification daemon, so Electron's Linux `Notification` has nowhere to draw. The recording shows the flag's state (row status and mark) on both hosts, not a popup. The PR body states this, and the e2e `Notification`-constructor spy (if implemented) is the delivery check.
- **No web recording**: browser behaviour is unchanged from the base (same localStorage/Web Push paths). Before and After would be identical, so per the sfqw precedent the PR body states `No web recording: browser behaviour unchanged — localStorage / Web Push paths, covered by unit tests`.

### Design study

`docs/wiki/settings-scope-studies.html` is left as a point-in-time record (its inventory and mock show both values under "Only here" as of 2026-12-05, and § Decisions already announces this follow-on). Memory owns present truth. No dated note is added.

## Affected Memory

- `run-kit/desktop-shell`: (modify) § Desktop App Prefs: the two new `viewer` keys and their validators, the dedicated change event (not `prefs:changed`) and why (older pages reopen dismissed drawers on any `prefs:changed`), and member presence as the capability. § `window.runkitShell` Bridge: the new `prefs` subscription member. § Security Wiring: app-wide notifications reach. Design Decision → Shared viewer preferences now cover notifications and quake opacity.
- `run-kit/pwa-and-push`: (modify) § Notification Delivery: the desktop-shell leg's enabled flag is app-wide (app store) in a capable desktop app, per-origin localStorage otherwise. Browser Web Push is unchanged.
- `run-kit/ui/updates-and-notifications`: (modify) the shell-disabled palette row and the shell event consumer gate: the flag comes from the app store in a capable app (it currently says it writes localStorage `hexokit-shell-notifications="on"`). Design Decision on the flag shape.
- `run-kit/ui/quake-terminal`: (modify) Requirement "Glass background with a per-viewer opacity setting": app-wide in a capable desktop app (app store authoritative, localStorage cache, seeding), localStorage in a browser or older app. Geometry stays per origin.
- `run-kit/ui/dialogs-and-state`: (modify) § Settings: the Notifications and Quake opacity rows' scope, meta and sublabel per environment. Inside a capable desktop app only the Shortcuts rows remain Only here.

## Impact

- `app/desktop/src/prefs.ts`, `prefs.test.ts`: two validator rows and bounds constants.
- `app/desktop/src/main.ts`: broadcast routing for set and seed (dedicated event for the new keys).
- `app/desktop/src/preload.ts`: new `prefs` subscription member and doc comment.
- `app/frontend/src/lib/shell.ts` (+ `shell.test.ts`): capability check and subscription helper (optional-invoker pattern, never throws, no `as` casts).
- `app/frontend/src/lib/viewer-prefs.ts`, `viewer-prefs-store.ts`, `viewer-prefs-cache.ts` (+ tests): the new keys, gated seed, dismissal isolation.
- `app/frontend/src/lib/shell-notifications.ts` (+ test), `hooks/use-push-subscription.ts` (+ test): app-mode flag.
- `app/frontend/src/lib/quake-terminal.ts` (+ test): app-mode opacity in `useQuakeOpacity`.
- `app/frontend/src/contexts/chrome-context.tsx` (+ test), only if needed for dismissal isolation.
- `app/frontend/src/components/settings-dialog.tsx` (+ `settings-dialog.test.tsx`): two rows.
- `app/desktop/tests/e2e/` (new spec or cases + helper), `app/desktop/tests/demo/` (new demo spec).
- No backend change, no constitution change (Principle IV already names `<userData>/prefs.json` as the app-wide viewer store inside the desktop app), no palette change, and no change to keybindings, macros, quake geometry, theme, zoom or any other key.

## Open Questions

- Channel, member and payload naming for the dedicated event, and whether the store keeps the two keys in the existing snapshot or a sibling slice (plan decisions under the requirements above).
- Whether the quake slider's writes are coalesced or sent per step (at most 11 per sweep). This is a plan decision, and either way the slider must not flicker.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Notifications flag and quake opacity become one app-wide value in the desktop app, with no per-host override | Discussed — user decided; same rule as font and sidebar | S:95 R:80 A:90 D:95 |
| 2 | Certain | Plain browser unchanged: Web Push stays per browser per host, quake opacity stays in localStorage | Discussed — user decided | S:95 R:85 A:90 D:95 |
| 3 | Certain | Out of scope: keybindings, macros, quake geometry and every other localStorage key; keep it small | Discussed — user decided | S:95 R:85 A:95 D:95 |
| 4 | Certain | Two new `viewer` keys in `prefs.json` (proposed `shellNotifications: boolean`, `quakeOpacity: number` clamped 0.5–1.0) via the `VIEWER_VALIDATORS` table, schema `version: 1`, validated on every set, seed and load | Description mechanism; code has the per-key table built for this; bounds mirror `QUAKE_OPACITY_MIN/MAX` | S:85 R:75 A:85 D:75 |
| 5 | Confident | New-key writes and seeds are announced on a dedicated event, never on `prefs:changed`; a seed that changes an sfqw key still sends `prefs:changed` | Code: older pages bump `broadcastCount` on every `prefs:changed` and `ChromeProvider` reopens a dismissed drawer; 5n1y R6a zoom precedent | S:70 R:70 A:85 D:70 |
| 6 | Confident | Capability = presence of the new `prefs` subscription member (one signal for both keys, shipped with the validators); a missing member or failed registration falls back to localStorage | Absent-in-snapshot is ambiguous (code); sfqw "shipped together" and 5n1y `view.onZoomChanged` precedents; synchronous detection | S:65 R:70 A:80 D:65 |
| 7 | Certain | New keys join a `set` or seed batch only in app mode; on an older app the seed batch stays exactly today's three keys | Code: older `seedViewerPrefs` rejects the whole batch on one unknown key | S:80 R:85 A:95 D:90 |
| 8 | Confident | localStorage stays the first-paint cache; the app value is applied and echoed into the same keys (`"on"`/removeItem; opacity string, retired key removed) | Description; sfqw `cacheViewerPrefs` precedent; keeps the synchronous `isShellNotificationsEnabled()` read correct | S:80 R:80 A:80 D:75 |
| 9 | Confident | First-run seeding is main-side set-if-absent per key; notifications seed only from `"on"` (absent locally is no value), opacity only from a stored current/retired value, never the default | Description rule ("from its own localStorage value"); sfqw seed semantics; absent = no value | S:70 R:75 A:75 D:65 |
| 10 | Confident | A change to either new key never supersedes a transient sidebar dismissal on new pages (no `broadcastCount` bump) | Code: dismissal is keyed on `broadcastCount`; slider drags on another host would otherwise reopen drawers | S:60 R:80 A:85 D:75 |
| 11 | Confident | `usePushSubscription` and `showShellNotification` follow the store's effective value in app mode; enable writes the bridge and toasts on refusal | Code: state is read once on mount; with a shared flag another host can change it | S:65 R:80 A:80 D:70 |
| 12 | Confident | No disable control is added; the store accepts `false` so a later disable needs no shell change | User guidance "do not add one unless it falls out naturally"; a new action needs palette + tests (Constitution V), against "keep it small" | S:55 R:85 A:55 D:45 |
| 13 | Confident | `useQuakeOpacity` keeps its API; app mode reads/writes the store, per-step writes (≤ 11 per sweep, plan may coalesce); echo `storage` events stay idempotent | Code: slider step 0.05 bounds writes; store's latest-edit projection prevents flicker | S:65 R:85 A:80 D:70 |
| 14 | Certain | Settings rows: app mark + `viewer.*` meta in a capable app; unchanged Only here / This browser rows otherwise; strip, Kept elsewhere and All settings unchanged | Description; `TerminalFontControl` pattern; code: no counts in strip, Kept elsewhere lists neither value | S:80 R:85 A:85 D:80 |
| 15 | Confident | App-mode Notifications sublabel reads exactly `OS notifications from this app`; status line `Enabled on this device` unchanged | Description's wording; the app mark's hint already says "same on every host" | S:60 R:90 A:60 D:50 |
| 16 | Confident | Older page on the new app and new page on an older app both behave exactly as today; host pages still on older versions keep per-host values during transition (accepted skew) | Description; verified `parseViewerPrefs` drops unknown keys; dedicated event keeps older pages undisturbed | S:75 R:75 A:80 D:75 |
| 17 | Certain | Cross-host write reach accepted under `isHostsSender` with main-side shape/bounds validation; stated in Security Wiring | Constitution I; sfqw user-accepted trust model; `servers:*` already grants stronger reach | S:85 R:80 A:90 D:90 |
| 18 | Confident | Evidence: shell recording via `just demo <name> --before` (two hosts, opacity + notifications row); no web recording (browser unchanged); OS popups not recordable under Xvfb, stated in the PR | Constitution § PR Evidence (diff touches `app/desktop/src/` + bridge); sfqw precedent for no web lane | S:75 R:85 A:75 D:70 |
| 19 | Certain | Tests via `just` only: desktop units, frontend vitest (`VITEST_MAX_WORKERS=3`), desktop e2e with Proves/Steps JSDoc; older-app fallback pinned by units plus recorded mixed-version probes | code-quality.md; constitution § Test Intent Comments; context.md; one checkout cannot run two app versions | S:80 R:85 A:90 D:80 |
| 20 | Certain | Leave the design study as a point-in-time record; memory owns present truth | Description lean; study § Decisions already announces the follow-on | S:70 R:95 A:80 D:70 |
| 21 | Certain | No constitution amendment: Principle IV already names `<userData>/prefs.json` as the desktop app's app-wide viewer store | Code: constitution 2.5.0 Principle IV text | S:80 R:90 A:95 D:90 |

21 assumptions (10 certain, 11 confident, 0 tentative, 0 unresolved).
