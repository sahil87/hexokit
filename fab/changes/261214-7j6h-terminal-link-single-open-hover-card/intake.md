# Intake: Terminal Link Single-Open, Adaptive Hover Card & Mobile Link Bar

**Change**: 261214-7j6h-terminal-link-single-open-hover-card
**Created**: 2026-12-14

## Origin

Conversational exploration (`/fab-discuss`) followed by interactive HTML design study (`docs/wiki/terminal-link-opening-studies.html`) where the user locked in all product decisions:

> Check how links are opened by clicking on them on the terminal. Currently a lot of times, link open both in the integrated browswer AND externally. Every link ends up opening twice. Come up with what the current product experience should be instead.

User decisions confirmed after reviewing `docs/wiki/terminal-link-opening-studies.html`:
> 2. I would keep all behaviors the same - irrespective of public URL or otherwise. (Eg: if click reliably opens a link internally, and Cmd+Click opens externally, I can choose where I want to open to link)
> A. M2. Yes, canonical jumping in-app feels right. Proceed with the change.

## Why

1. **Double-opening bug**: Clicking a link inside a mouse-tracking TUI (Claude Code, OpenCode, etc.) currently triggers **two** independent opens on the same mouse click:
   - `TerminalClient` (`app/frontend/src/components/terminal-client.tsx`) wires both `Terminal.options.linkHandler` (OSC 8 hyperlinks) and `WebLinksAddon` (bare URLs) to `window.open(uri, "_blank", "noopener,noreferrer")` → opens in the **external browser** (new browser tab in web viewer; `setWindowOpenHandler` → `shell.openExternal` in Electron Desktop Shell).
   - Simultaneously, because `configs/tmux/default.conf` sets `set -g mouse on`, xterm's `CoreMouseService` streams SGR `mousedown` (`\x1b[<0;col;rowM`) and `mouseup` (`\x1b[<0;col;rowm`) to tmux → the TUI → the TUI's click-on-link handler invokes `xdg-open` / `$BROWSER=rk-browser` → `xk browse` → `POST /api/windows/{windowId}/open-url` → opens in the **integrated Web Tile** (or opens a second external tab on macOS when calling `/usr/bin/open`).
2. **Inconsistent plain-shell behavior**: In non-mouse-tracking output (bash, git, test logs), plain click previously opened externally even for remote `http://localhost:PORT` URLs, which fail with `ERR_CONNECTION_REFUSED` from a remote laptop or phone.
3. **Why this unified approach**: Instead of splitting behavior by pane type (TUI vs bash) or URL domain (public vs local), HexoKit becomes the single click authority for terminal links across every pane and URL:
   - **Plain click** → opens **once, internally** in the tab's Integrated Web Tile (or jumps in-app for canonical HexoKit tab URLs).
   - **`Cmd+Click` (macOS) / `Ctrl+Click` (Linux & Windows)** → opens **once, externally** (`window.open(uri, "_blank", "noopener,noreferrer")`).
   - Capture-phase `mousedown`/`mouseup` suppression while hovering a link prevents tmux/TUIs from ever receiving the click, mechanically eliminating double-opens.

## What Changes

### 1. Pure Terminal Link Helper (`app/frontend/src/lib/terminal-links.ts`)

Create a pure, DOM-light helper module (with colocated Vitest suite `app/frontend/src/lib/terminal-links.test.ts`) owning:
- **Constants**:
  - `TERMINAL_LINK_DRAG_THRESHOLD_PX = 5` — pointer travel beyond this cancels a link press.
  - `TERMINAL_LINK_HOVER_OPEN_DELAY_MS = 250` — hover delay before showing the card (0 ms while warm within `TERMINAL_LINK_HOVER_WARM_MS = 500`).
  - `TERMINAL_LINK_HOVER_CLOSE_GRACE_MS = 150` — hover-bridge leave grace so the pointer can glide from the hovered link cells into the card's buttons.
  - `TERMINAL_LINK_EVENT = "rk:terminal-link"` — cancelable window `CustomEvent` (mirroring `HELP_TOPIC_EVENT` in `app/frontend/src/lib/help-topics.ts`) so `AppShell` handles in-tile Web Tile opening and canonical tab in-app jumps cleanly regardless of where `TerminalClient` mounts.
- **Link metadata & classification**:
  - `TerminalLinkKind = "osc8" | "bare"` and `HoveredTerminalLink`: `{ uri, text, kind, wrapped, range: { start: { x, y }, end: { x, y } } }` (1-based xterm buffer cell coords).
  - `classifyTerminalLink(uri, selfOrigins, remoteHosts)`: returns `{ kind: "tab", server, windowId, hostId?, label, chip }` when `uri` is a canonical HexoKit tab URL matching the current host or a registered remote host (reusing `parseTabRef` / `normalizeTabOrigin` from `app/frontend/src/lib/tab-ref.ts`); `{ kind: "proxy", port, chip: ":<port> proxy" }` for loopback `http(s)://localhost:N` / `127.0.0.1:N` / `0.0.0.0:N` / `[::1]:N`; `{ kind: "external", chip: "external" }` otherwise.
  - `shouldShowLinkCardUriHeader(link, classification)`: **Option A (Adaptive)** rule — returns `true` when `link.kind === "osc8"` (display text may differ from URI), `link.wrapped` (`range.start.y !== range.end.y`), or `classification.kind === "tab"`; returns `false` for single-line bare URLs.
  - `isExternalLinkClick(event, platform)`: returns `event.metaKey && !event.ctrlKey` on macOS, `event.ctrlKey && !event.metaKey` on Linux/Windows.
  - `clampLinkCardPosition(anchorRect, cardSize, containerSize, gapPx = 6, padPx = 8)`: positions the card 6 px above the link row (flipping 6 px below when top space is insufficient) and clamps horizontally and vertically strictly inside the terminal tile's container rect so it never overlaps a sibling native `WebContentsView` web tile in the Desktop Shell.

### 2. Capture-Phase Click Ownership & Hover Tracking (`app/frontend/src/components/terminal-client.tsx`)

- **Hover tracking on both link providers**:
  - `Terminal.options.linkHandler`: implement `{ activate, hover, leave }`. Keep `allowNonHttpProtocols` unset (security boundary unchanged).
  - `WebLinksAddon`: pass `{ hover, leave }` options alongside the activation handler (`new WebLinksAddon(activateFn, { hover, leave })`).
  - Record the active `HoveredTerminalLink` in `hoveredLinkRef` (plus React state for rendering the hover card). Compute `wrapped = range.start.y !== range.end.y` and anchor rect from xterm's screen element and cell dimensions (`screenEl.getBoundingClientRect()` / `terminal.cols` / `terminal.rows`, offset by `terminal.buffer.active.viewportY`).
  - Clear `hoveredLinkRef` and dismiss the hover card on: xterm `leave` (with hover-bridge grace when moving into the card), container `mouseleave`, `wheel`, `keydown`, `Escape`, and window switches (`[server, windowId]`).
- **Capture-phase `mousedown` / `mouseup` swallow (fine pointer / desktop)**:
  - Register capture-phase `mousedown` and `mouseup` listeners on `terminalRef.current` (the exact pattern already used for `wheel` zoom and coarse-pointer focus gating).
  - On left `mousedown` (`e.button === 0 && !e.shiftKey`) while `hoveredLinkRef.current` is non-null and pointer is not coarse:
    - Call `e.preventDefault()` and `e.stopPropagation()` so xterm's `CoreMouseService` NEVER emits SGR mouse bytes to tmux/TUI.
    - Store `pendingPress = { uri, x: e.clientX, y: e.clientY, external: isExternalLinkClick(e, platform) }`.
    - Focus the terminal (`xtermRef.current?.focus()`).
  - On `mouseup` (window capture listener while `pendingPress` is set):
    - Call `e.preventDefault()` and `e.stopPropagation()` if the target is inside the terminal container so tmux never sees an unmatched release.
    - Clear `pendingPress`. If `Math.hypot(e.clientX - press.x, e.clientY - press.y) > TERMINAL_LINK_DRAG_THRESHOLD_PX`, cancel (open nothing).
    - Otherwise dismiss the hover card and dispatch the single open (`mode: press.external ? "external" : "internal"`).
  - **Fallback `activate` callback on `linkHandler` & `WebLinksAddon`**:
    - On desktop (fine pointer): if `activate` ever fires without capture-phase having already swallowed the press (e.g. unit-test synthetic invocation or direct xterm activation), route through the exact same single opener (`isExternalLinkClick(event, platform) ? "external" : "internal"`), guarded by a short timestamp/token dedupe against double-firing after capture-phase `mouseup`.
    - On coarse pointer (mobile / touch): tapping a link (when not scroll-locked) captures and opens the **M2 Mobile Link Action Bar** instead of directly launching a browser or letting tmux/TUI fire `rk-browser`.
  - **`Shift+Click` / `Shift+Drag`** and non-left clicks (`e.button !== 0`) are never intercepted — local selection and right-click behavior stay untouched.

### 3. Adaptive Hover Card — Option A (`app/frontend/src/components/terminal-link-card.tsx`)

Create a focused presentational component (with colocated tests `app/frontend/src/components/terminal-link-card.test.tsx`):
- Rendered **inside the terminal tile container** (`position: absolute`, clamped by `clampLinkCardPosition`) so it never crosses into a neighboring native web tile and never needs `useOccludes("transient")` (zero native-guest flicker on hover).
- Styled in HexoKit's Tier-2 card language: `bg-bg-card border border-border rounded-md shadow-lg font-mono text-[11px]`.
- **Option A (Adaptive) layout**:
  - **URI header row** (rendered only when `shouldShowLinkCardUriHeader` is true — OSC 8 masked links, wrapped multi-line URLs, or canonical HexoKit tab URLs): optional kind chip (`external` / `:PORT proxy` / `<server> / @N`) + truncated URI (`text-text-secondary`).
  - **Action row**: three hairline-separated buttons, all `onMouseDown={(e) => { e.preventDefault(); e.stopPropagation(); }}` so clicking never steals terminal focus:
    1. Primary button: **`Web tile`** (or **`Jump to tab`** for canonical HexoKit tab URLs) — invokes internal open and dismisses.
    2. Secondary button: **`Open ↗`** with `<kbd>` keycap (`⌘` on macOS, `Ctrl` on Linux/Windows) — invokes external open (`window.open(uri, "_blank", "noopener,noreferrer")`) and dismisses.
    3. **`Copy`** — calls `copyToClipboard(uri)`, briefly flashes `Copied ✓` (900 ms) or toast, without closing unexpectedly if the user is copying.
- Hover-bridge: card `onMouseEnter` cancels the pending leave-close timer; card `onMouseLeave` restarts the 150 ms grace timer.

### 4. Mobile Docked Link Action Bar — M2 (`app/frontend/src/components/terminal-link-bar.tsx`)

On coarse pointers (`useCoarsePointer()`), tapping a link in the terminal (when not scroll-locked) opens a compact docked action bar anchored above the bottom bar (inside the terminal tile / route footer, z-stacked above the terminal):
- Displays the single-line truncated destination URI (`text-[10.5px] font-mono text-text-secondary`) and a dismiss `×`.
- Three touch-sized buttons (`min-h-[36px]`): **`Web tile`** (or **`Jump to tab`** for canonical tab URLs), **`Open ↗`**, and **`Copy`**.
- Dismisses automatically on action click, outside tap, scroll/touchmove, Escape, or window switch.
- Note: capture-phase tap handling on coarse pointers prevents the TUI from also firing `rk-browser` on the same tap.

### 5. App-Level Link Routing (`app/frontend/src/app.tsx`)

Mirror the proven `HELP_TOPIC_EVENT` pattern in `AppShell`:
- Listen for `TERMINAL_LINK_EVENT` (`detail: { uri, mode: "internal" | "external", server, windowId }`):
  - **`mode === "external"`**: call `window.open(uri, "_blank", "noopener,noreferrer")` synchronously on the user gesture. (Note: for canonical HexoKit tab URLs, Desktop Shell's `setWindowOpenHandler` normally intercepts `window.open` to jump in-shell; on explicit external open we open via `window.open` — consistent with existing shell policy.)
  - **`mode === "internal"`**:
    1. **Canonical HexoKit tab URL check**: classify via `classifyTerminalLink` / `parseTabRef` against current host origins and registered shell hosts.
       - If same host → navigate in-app via `navigateToWindow(ref.windowId)` (same server) or `navigate({ to: "/$server/$window", ... })` (other workspace on same host).
       - If registered remote host in Desktop Shell → `openShellHostPath(matchedHost.id, tabRoutePath(ref.server, ref.windowId))`.
       - Never nest HexoKit inside a web tile.
    2. **Terminal route with matching current window (`windowParam === detail.windowId && server === detail.server`)**:
       - Check layout capacity synchronously (exact `handleHelpTopic` pattern): if `web` is absent and `addSurface(layout, "web", ...)` is `null`, fall back to `window.open(uri, "_blank", "noopener,noreferrer")` synchronously BEFORE awaiting (preserving user activation) while still adding the tab.
       - Call `addWebTab(server, windowParam, uri)` (backend `present.ParseTargetWithOrigins` automatically proxies `localhost:PORT` → `/proxy/PORT/…`, `file://` → `/present/…`, and stores external `http(s)` URLs verbatim, deduping existing tabs).
       - Expand `web` surface if absent (`switchToTile("web")` on mobile; `applyLayout(grown)` on desktop) and call `selectWebTab(server, windowParam, index)`.
       - On 409 (`web tabs full (16)`) or other error: show an error toast with an **`Open ↗`** action so the link is never silently dropped.
    3. **Non-terminal-route mounts (Board panes, Quake drawer, or foreign tty tile whose home ≠ route window)**:
       - Call `addWebTab(detail.server, detail.windowId, uri)` + `selectWebTab(...)` (or open in the current route's web tile if on a terminal route) — wait: for Board panes & Quake drawer (no co-located web tile visible), add+select on the backing tab and raise an info toast (`"Opened <host> in <tab>"` with **`Show`** action navigating to `/{server}/{windowId}`), falling back to external if `detail.server`/`detail.windowId` is unavailable.

### 6. Documentation & Index

- Register `docs/wiki/terminal-link-opening-studies.html` in `docs/specs/index.md` under `## Wiki`.
- Update `docs/memory/hexokit/ui/terminal.md` during hydrate with the new terminal link click ownership, adaptive hover card (Option A), canonical tab jump, and mobile link bar (M2).

## Affected Memory

- `hexokit/ui/terminal`: (modify) Update `WebLinksAddon Explicit Handler` and `OSC 8 Hyperlinks` sections and Design Decisions to document single-open capture-phase click ownership, unified Plain = Web Tile / `Cmd/Ctrl+Click` = External routing, canonical tab URL in-app jump, Adaptive Hover Card (Option A), and Mobile Link Action Bar (M2).

## Impact

- `app/frontend/src/lib/terminal-links.ts` + `terminal-links.test.ts` (new pure helper + unit tests)
- `app/frontend/src/components/terminal-link-card.tsx` + `terminal-link-card.test.tsx` (new adaptive hover card + tests)
- `app/frontend/src/components/terminal-link-bar.tsx` + `terminal-link-bar.test.tsx` (new mobile M2 link bar + tests)
- `app/frontend/src/components/terminal-client.tsx` + `terminal-client.test.tsx` (hover tracking, capture-phase click swallow, drag-cancel, coarse-pointer M2 trigger, card/bar mounts)
- `app/frontend/src/app.tsx` + `app.test.tsx` (`TERMINAL_LINK_EVENT` listener: canonical jump, Web Tile open, Board/Quake toast fallback, full-strip error toast with Open action)
- `app/frontend/tests/demo/` (PR evidence demo recording for web UI — desktop + mobile per Constitution § PR Evidence)
- `docs/specs/index.md` (Wiki row for `terminal-link-opening-studies.html`)
- No backend Go changes required: `POST /api/windows/{windowId}/web` (`addWebTab`) already parses external URLs, `localhost:PORT` → `/proxy/PORT/…`, and `file://` → `/present/…`, dedupes existing slots, and returns 409 when full.

## Open Questions

None — all product decisions were resolved in `/fab-discuss` and confirmed against `docs/wiki/terminal-link-opening-studies.html`.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Plain click opens in Integrated Web Tile; `Cmd+Click` (macOS) / `Ctrl+Click` (Linux/Win) opens externally, uniformly across all URLs and panes | Explicitly confirmed by user in discussion ("I would keep all behaviors the same — click opens internally, Cmd+Click opens externally") | S:100 R:90 A:95 D:100 |
| 2 | Certain | Capture-phase `mousedown`/`mouseup` swallow on hovered links (when `!shiftKey`, left button) stops tmux/TUI double-opens; drag > 5 px cancels | Directly addresses the root cause (xterm forwarding SGR mouse events to tmux/TUI while activating links); `Shift+drag` stays free for local selection | S:95 R:90 A:95 D:95 |
| 3 | Certain | Adaptive Hover Card (Option A) clamped inside the terminal tile rect | User selected Option A after reviewing `docs/wiki/terminal-link-opening-studies.html`; container-clamping respects Desktop Shell native `WebContentsView` layering without `useOccludes` flicker | S:100 R:95 A:95 D:100 |
| 4 | Certain | Mobile / coarse-pointer uses M2 docked Link Action Bar above the bottom bar | User selected M2 after reviewing `docs/wiki/terminal-link-opening-studies.html` | S:100 R:95 A:95 D:100 |
| 5 | Certain | Canonical HexoKit tab URLs jump in-app on plain click instead of nesting HexoKit in a web tile | User explicitly confirmed ("Yes, canonical jumping in-app feels right") | S:100 R:95 A:95 D:100 |
| 6 | Confident | Frontend reuses `addWebTab` + `applyLayout`/`switchToTile("web")` + `selectWebTab` (the `handleHelpTopic` pattern) via cancelable `TERMINAL_LINK_EVENT` | `POST /api/windows/{id}/web` already runs `present.ParseTargetWithOrigins` (handles external, `localhost:PORT` proxy, `file://`, dedupe, 409 full) with no backend change needed, and `AppShell` already owns layout growth + mobile `switchToTile` | S:85 R:90 A:95 D:85 |
| 7 | Confident | Board panes & Quake terminal (no co-located web tile) open internal clicks in the backing tab + show `"Opened <host> in <tab> · Show"` toast (with external fallback if no tab context) | Mirrors `useAgentLinkNotice` so clicking a link on a board or in Quake never silently disappears or navigates away unexpectedly | S:75 R:90 A:85 D:80 |
| 8 | Confident | Web strip full (16 tabs, HTTP 409) surfaces an error toast with an `Open ↗` fallback button | Preserves existing 16-tab cap contract while ensuring a user click on a full strip still has a 1-click escape hatch | S:80 R:95 A:90 D:85 |

8 assumptions (5 certain, 3 confident, 0 tentative, 0 unresolved).
