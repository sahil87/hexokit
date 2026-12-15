# Plan: Terminal Link Single-Open, Adaptive Hover Card & Mobile Link Bar

**Change**: 261214-7j6h-terminal-link-single-open-hover-card
**Intake**: `intake.md`

## Requirements

### HexoKit UI: Terminal Links

#### R1: Single-Open Capture-Phase Click Ownership
`TerminalClient` MUST own desktop terminal link clicks at the container capture phase so tmux and foreground TUIs never receive a click that HexoKit handles, eliminating double-opening (integrated Web Tile + external browser).
- Both `Terminal.options.linkHandler` (OSC 8 hyperlinks, keeping `allowNonHttpProtocols` unset) and `WebLinksAddon` (bare URLs) SHALL register `hover` and `leave` callbacks tracking the currently hovered link (`uri`, `text`, `kind`, `wrapped`, `range`) in a ref.
- On a fine-pointer device, left `mousedown` (`button === 0 && !shiftKey`) while a link is hovered SHALL call `preventDefault()` and `stopPropagation()` in the capture phase so xterm's `CoreMouseService` never sends SGR press bytes to tmux/TUI, focus the terminal, and record the press coordinates and modifier intent (`external`).
- On the matching `mouseup` (captured on `window`), the handler SHALL call `preventDefault()` and `stopPropagation()` when the target is inside the terminal container, cancel without opening if pointer travel exceeds `TERMINAL_LINK_DRAG_THRESHOLD_PX` (5 px), and otherwise dispatch exactly one terminal-link open event.
- `Shift+Click` / `Shift+Drag`, non-left mouse buttons (`button !== 0`), and clicks when no link is hovered MUST pass through to tmux/TUI untouched.
- Hover state MUST clear on xterm `leave` (after the hover-bridge grace when desktop hover card is open), container `mouseleave`, `wheel`, `keydown`, `Escape`, and window switches (`[server, windowId]`).

- **GIVEN** a desktop terminal pane with `set -g mouse on` running a mouse-tracking TUI displaying a bare URL or OSC 8 link
- **WHEN** the user left-clicks the hovered link without holding `Shift`
- **THEN** `mousedown` and `mouseup` are stopped in the capture phase before reaching xterm's mouse reporter (zero SGR mouse bytes sent to tmux/TUI)
- **AND** exactly one terminal-link open event is dispatched.

- **GIVEN** the user presses left mouse down on a hovered terminal link and drags more than 5 px before releasing
- **WHEN** `mouseup` fires
- **THEN** the press is cancelled and no link is opened.

- **GIVEN** the user holds `Shift` while clicking or dragging on a terminal link, or clicks non-link terminal text
- **WHEN** `mousedown` fires
- **THEN** the capture-phase link handler does not stop propagation and tmux/TUI receives the event normally.

#### R2: Unified Click Destination Model (Plain = Internal, Modifier = External)
Every terminal link click MUST follow one uniform rule across all panes and URLs:
- **Plain left-click** SHALL dispatch `mode: "internal"` (opening in the Integrated Web Tile, or jumping in-app for canonical HexoKit tab URLs per R5).
- **`Cmd+Click` (macOS) / `Ctrl+Click` (Linux & Windows)** (`isExternalLinkClick(event, platform)`) SHALL dispatch `mode: "external"` (`window.open(uri, "_blank", "noopener,noreferrer")`).
- The fallback `activate` callbacks on `Terminal.options.linkHandler` and `WebLinksAddon` MUST route through the same opener (deduped against a capture-phase open in the same gesture so `activate` never double-fires) so synthetic activations and tests share one path.

- **GIVEN** a hovered terminal link (public HTTPS URL, `localhost:PORT`, or OSC 8 hyperlink) on macOS
- **WHEN** the user plain-clicks the link
- **THEN** a `TERMINAL_LINK_EVENT` is dispatched with `mode: "internal"` and `window.open` is NOT called by `TerminalClient` when handled.

- **GIVEN** a hovered terminal link on macOS (or Linux/Windows)
- **WHEN** the user `Cmd+Click`s (or `Ctrl+Click`s on Linux/Windows)
- **THEN** a `TERMINAL_LINK_EVENT` is dispatched with `mode: "external"` and opens via `window.open(uri, "_blank", "noopener,noreferrer")`.

#### R3: Adaptive Hover Card (Option A)
On fine-pointer (desktop) devices, hovering a terminal link SHALL display an interactive Tier-2 hover card (`TerminalLinkCard`) after `TERMINAL_LINK_HOVER_OPEN_DELAY_MS` (250 ms; 0 ms while warm within `TERMINAL_LINK_HOVER_WARM_MS` = 500 ms), positioned 6 px above the link row (flipping 6 px below near the top edge) and strictly clamped inside the terminal container bounds (`clampLinkCardPosition`) so it never overlaps a sibling native `WebContentsView` web tile in the Desktop Shell and never registers `useOccludes("transient")`.
- **Option A (Adaptive) layout**:
  - For single-line bare non-tab URLs, render ONLY the 1-line action bar (`Web tile | Open ↗ <kbd> | Copy`).
  - For OSC 8 links, wrapped multi-line URLs (`range.start.y !== range.end.y`), and canonical HexoKit tab URLs, render a 2-line card with a truncated destination URI header row (with kind chip: `external`, `:<port> proxy`, or `<server> / @N`) above the action bar.
- Primary button label SHALL read `Jump to tab` for canonical HexoKit tab URLs and `Web tile` otherwise; secondary button reads `Open ↗` with platform keycap (`⌘` on macOS, `Ctrl` on Linux/Windows); third button reads `Copy` (writes via `copyToClipboard` and briefly shows `Copied ✓`).
- All card buttons MUST prevent `mousedown` propagation/default so clicking never steals terminal focus or forwards bytes to tmux.
- Moving the pointer from the link cells into the card SHALL be bridged by `TERMINAL_LINK_HOVER_CLOSE_GRACE_MS` (150 ms); scrolling, keypresses, Escape, and action clicks dismiss the card immediately.

- **GIVEN** a desktop user hovers a single-line bare URL in the terminal for 250 ms
- **WHEN** the hover card opens
- **THEN** it renders the 1-line action bar (`Web tile`, `Open ↗` with platform keycap, `Copy`) with no URI header row, clamped inside the terminal tile container.

- **GIVEN** a desktop user hovers an OSC 8 masked link or a wrapped 2-row URL for 250 ms
- **WHEN** the hover card opens
- **THEN** it renders the 2-line card showing the full destination URI header (truncated cleanly) above the action bar.

#### R4: Mobile Docked Link Action Bar (M2)
On coarse-pointer devices (`evaluateMediaQuery(COARSE_POINTER_QUERY)`), tapping a terminal link (when not scroll-locked) SHALL NOT immediately launch a browser or let tmux/TUI fire `rk-browser`:
- Capture-phase tap handling MUST intercept the link tap (when `!scrollLocked`) and populate the docked `TerminalLinkBar` at the bottom of the terminal container (directly above the route's BottomBar / ComposeStrip).
- `TerminalLinkBar` MUST display the single-line truncated destination URI, a dismiss `×`, and three touch-sized (`min-h-[36px]`) buttons: `Web tile` (or `Jump to tab` for canonical tab URLs), `Open ↗`, and `Copy`.
- The bar MUST dismiss on any action click, dismiss button, outside tap inside the terminal, touch scroll (`touchmove`), Escape, or window switch.
- Desktop hover cards MUST NOT mount on coarse-pointer devices.

- **GIVEN** a mobile / coarse-pointer viewer on an unlocked terminal pane
- **WHEN** the user taps a rendered link
- **THEN** the tap is intercepted before tmux/TUI sees it and `TerminalLinkBar` appears docked at the bottom of the terminal with the URI and `Web tile` / `Open ↗` / `Copy` actions.

- **GIVEN** `TerminalLinkBar` is open on mobile
- **WHEN** the user taps `Open ↗` (or `Web tile` or `Copy`)
- **THEN** the chosen action executes once and the bar dismisses.

#### R5: App-Level Internal Link Routing & Canonical Tab In-App Jump
`AppShell` / `RootLayout` MUST handle `TERMINAL_LINK_EVENT` (`mode: "internal"` and `mode: "external"`):
- **`mode === "external"`**: invoke `window.open(uri, "_blank", "noopener,noreferrer")` synchronously during the event dispatch so browser popup blockers preserve transient user activation.
- **Canonical HexoKit tab URL (`mode === "internal"`)**: recognize canonical tab URLs matching the current host's `[canonicalUrl, windowOrigin]` or a registered remote host (reusing `parseTabRef` / `normalizeTabOrigin` from `lib/tab-ref.ts`).
  - Same host: navigate in-app via `navigateToWindow` (same workspace) or TanStack Router `navigate` (other workspace on the same host) — never nest HexoKit inside a web tile.
  - Registered remote host in Desktop Shell: invoke `openShellHostPath(hostId, path)` (or `switchShellServer` fallback).
- **Terminal route matching `{server, windowId}` (`mode === "internal"`)**: follow the `handleHelpTopic` contract — synchronously check layout capacity (`leaves(layout).includes("web")` or `addSurface(layout, "web", ...) !== null`); if no room exists, open externally synchronously via `window.open` before awaiting while still adding the tab; otherwise call `addWebTab(server, windowId, uri)`, ensure the `web` surface is shown (`switchToTile("web")` on mobile; `applyLayout(grown)` on desktop), and call `selectWebTab(server, windowId, index)`.
- **Non-terminal-route mounts (Board panes, Quake drawer, or foreign tty tile whose home ≠ route window)**: call `addWebTab(detail.server, detail.windowId, uri)` + `selectWebTab(...)` on the backing window and raise an info toast (`"Opened <host> in <tab>"` with a `Show` action navigating to `/{server}/{windowId}`), falling back to external `window.open` when no server/window context is available.
- **Web strip full (HTTP 409) or add failure**: surface an error toast carrying an `Open ↗` action calling `window.open(uri, "_blank", "noopener,noreferrer")` so the user's click is never silently dropped.
- **Uncancelled event fallback**: if `dispatchTerminalLink` runs in an isolated mount without an `AppShell` listener (e.g. standalone unit tests), fall back to `window.open(uri, "_blank", "noopener,noreferrer")` so `TerminalClient` degrades safely.

- **GIVEN** a viewer on a terminal route `/{server}/{windowId}`
- **WHEN** `TERMINAL_LINK_EVENT` fires with `mode: "internal"` and `uri: "http://localhost:5173/dashboard"`
- **THEN** `addWebTab` is called with the URI, the `web` tile is expanded if absent, and `selectWebTab` selects the returned slot without calling `window.open`.

- **GIVEN** a viewer clicking a canonical tab URL `https://loom2.tail.ts.net/work/@5` matching the current host
- **WHEN** `TERMINAL_LINK_EVENT` fires with `mode: "internal"`
- **THEN** the app navigates directly to `/work/5` in-app and does NOT call `addWebTab`.

- **GIVEN** a window whose web strip already holds 16 tabs (`addWebTab` rejects with HTTP 409)
- **WHEN** `TERMINAL_LINK_EVENT` fires with `mode: "internal"`
- **THEN** an error toast appears with an `Open ↗` action that opens the URI externally.

#### R6: Wiki Study Index Registration
`docs/specs/index.md` SHALL include a row under `## Wiki` referencing `docs/wiki/terminal-link-opening-studies.html`.

- **GIVEN** `docs/wiki/terminal-link-opening-studies.html` exists in the repository
- **WHEN** `docs/specs/index.md` is inspected
- **THEN** a Wiki table row links to `../wiki/terminal-link-opening-studies.html` with a concise summary of the recorded decisions.

### Non-Goals
- Changing `xk browse` / `rk-browser` / `xdg-open` agent-initiated opens — agent CLI opens still route to the calling tab's Web Tile via `/api/windows/{windowId}/open-url`.
- Adding a new Settings toggle for terminal link destination — the unified plain = Web Tile / `Cmd/Ctrl+Click` = External rule works uniformly with zero extra config surface (Constitution IV).
- Modifying Desktop Shell's `setWindowOpenHandler` allowlist — external opens continue through `window.open(uri, "_blank", "noopener,noreferrer")`.

### Design Decisions

#### Capture-phase link click swallow in TerminalClient over TUI-side deduplication
**Decision**: Track the hovered link from xterm's `linkHandler` and `WebLinksAddon` `hover`/`leave` callbacks and swallow left `mousedown`/`mouseup` (when `!shiftKey`) in a container capture-phase listener, dispatching a single `TERMINAL_LINK_EVENT`.
**Why**: Under tmux `set -g mouse on`, xterm forwards every mouse press/release to tmux and mouse-tracking TUIs concurrently with `Linkifier2` link activation; stopping the DOM event in capture phase before xterm's `CoreMouseService` runs guarantees tmux and the TUI never see the click — preventing both Linux `rk-browser`/`xdg-open` and macOS `/usr/bin/open` double-opens in one place with no tmux or backend changes.
**Rejected**: Letting plain clicks pass through to TUIs (inconsistent split: links work on plain click in Claude Code/OpenCode via `rk-browser` but do nothing in bash); deduplicating in the backend `/open-url` handler (cannot stop xterm's external `window.open` or macOS `/usr/bin/open`).
*Introduced by*: 261214-7j6h-terminal-link-single-open-hover-card

#### Container-clamped Adaptive Hover Card (Option A) and Mobile Docked Bar (M2)
**Decision**: Mount `TerminalLinkCard` inside `TerminalClient`'s own `relative` wrapper clamped strictly within its container rect (1-line action bar for bare single-line URLs, 2-line URI + actions for OSC 8 masked, wrapped, and canonical tab URLs), and mount `TerminalLinkBar` docked at the bottom of `TerminalClient` on coarse pointers.
**Why**: Keeping the hover card inside the terminal tile guarantees it never overlaps a sibling Desktop Shell native `WebContentsView` web tile and never needs `useOccludes("transient")` (avoiding guest flicker on hover); the adaptive 1/2-line split avoids repeating visible bare URLs while revealing masked OSC 8 destinations; M2 prevents accidental touch focus-taps from hijacking the viewport and exposes `Open ↗` and `Copy` without a modifier key.
**Rejected**: Always-2-line card (redundant noise on single-line bare URLs); hint-only `Tip` (no one-click `Copy` or mouse-only external open); direct mobile tap open (M1 — accidental opens on keyboard-focus taps and no external/copy affordance on phones).
*Introduced by*: 261214-7j6h-terminal-link-single-open-hover-card

## Tasks

### Phase 1: Pure Helper & Presentational Components

- [x] T001 Create pure terminal link helper (`app/frontend/src/lib/terminal-links.ts`) with constants, `classifyTerminalLink`, `shouldShowLinkCardUriHeader`, `isExternalLinkClick`, `clampLinkCardPosition`, and cancelable `TERMINAL_LINK_EVENT` dispatcher + type guard, with unit tests in `app/frontend/src/lib/terminal-links.test.ts` <!-- R1, R2, R3, R4, R5 -->
- [x] T002 [P] Create Adaptive Hover Card component (`app/frontend/src/components/terminal-link-card.tsx`) implementing Option A layout, focus-preserving `mousedown`, `Copy` feedback, and hover-bridge callbacks, with unit tests in `app/frontend/src/components/terminal-link-card.test.tsx` <!-- R3 -->
- [x] T003 [P] Create Mobile Docked Link Action Bar (`app/frontend/src/components/terminal-link-bar.tsx`) implementing M2 touch-sized bar (`Web tile` / `Jump to tab`, `Open ↗`, `Copy`, dismiss `×`), with unit tests in `app/frontend/src/components/terminal-link-bar.test.tsx` <!-- R4 -->

### Phase 2: Terminal & App Integration

- [x] T004 Wire hover tracking (`linkHandler.{hover,leave}` and `WebLinksAddon` `{hover,leave}`), capture-phase `mousedown`/`mouseup` click swallow with 5 px drag-cancel, `Shift`/non-left bypass, coarse-pointer M2 tap interception, and `TerminalLinkCard`/`TerminalLinkBar` rendering in `app/frontend/src/components/terminal-client.tsx`, updating and expanding unit tests in `app/frontend/src/components/terminal-client.test.tsx` <!-- R1, R2, R3, R4 -->
- [x] T005 Register root/app `TERMINAL_LINK_EVENT` handler in `app/frontend/src/app.tsx` (synchronous external `window.open`, canonical HexoKit tab in-app jump for same-host and shell remote hosts, terminal-route `addWebTab` + layout grow + `selectWebTab`, board/quake backing-tab open + toast `Show`, 409 full-strip error toast with `Open ↗`), register `docs/wiki/terminal-link-opening-studies.html` in `docs/specs/index.md`, and add unit tests in `app/frontend/src/app.test.tsx` <!-- R2, R5, R6 -->

## Acceptance

### Functional Completeness

- [x] A-001 R1: Capture-phase `mousedown`/`mouseup` listener swallows unmodified left-clicks and `Cmd/Ctrl+Click`s on hovered terminal links before xterm's mouse reporter runs, while passing `Shift+Click`, non-left clicks, and non-link clicks through to tmux/TUI
- [x] A-002 R2: Plain left-click dispatches `mode: "internal"` and `Cmd+Click` (macOS) / `Ctrl+Click` (Linux & Windows) dispatches `mode: "external"` uniformly across both OSC 8 (`linkHandler`) and bare URL (`WebLinksAddon`) sources with zero double-opening
- [x] A-003 R3: Desktop hover card (`TerminalLinkCard`) implements Option A (1-line for bare single-line URLs; 2-line with kind chip and URI header for OSC 8, wrapped multi-line, and canonical tab URLs), clamps strictly inside the terminal tile container, and preserves terminal focus on click
- [x] A-004 R4: Mobile / coarse-pointer link tap (when `!scrollLocked`) intercepts the tap before tmux/TUI and opens the M2 `TerminalLinkBar` with `Web tile` / `Jump to tab`, `Open ↗`, `Copy`, and dismiss `×`
- [x] A-005 R5: `AppShell` / `RootLayout` routes `TERMINAL_LINK_EVENT` internal clicks to in-app tab navigation for canonical HexoKit tab URLs (never nesting HexoKit in a web tile), to `addWebTab` + expand + `selectWebTab` on matching terminal routes, and to backing-tab open + `Show` toast from Board/Quake mounts
- [x] A-006 R6: `docs/specs/index.md` lists `docs/wiki/terminal-link-opening-studies.html` under `## Wiki`

### Behavioral Correctness & Edge Cases

- [x] A-007 R1: Pressing on a hovered link and dragging > 5 px cancels the click without opening any link
- [x] A-008 R1: Hover state and card dismiss cleanly on `wheel`, `keydown`, `Escape`, container `mouseleave`, and window switch (`[server, windowId]`)
- [x] A-009 R3: Hover card bridges pointer travel from link cells into the card via the 150 ms leave grace without flashing on quick cursor sweeps (250 ms open delay) and never calls `useOccludes`
- [x] A-010 R5: When a terminal layout has no room to add a `web` surface, `mode: "internal"` opens externally synchronously before awaiting while still adding the tab; when `addWebTab` fails (including HTTP 409 web strip full), an error toast renders with an `Open ↗` action
- [x] A-011 R2: `allowNonHttpProtocols` remains unset on `Terminal.options.linkHandler`

### Code Quality & Verification

- [x] A-012 Type safety: Frontend passes `tsc --noEmit` with zero type errors and uses type guards / discriminated unions rather than unsafe `as` casts
- [x] A-013 Pattern consistency: Reuses `parseTabRef`/`normalizeTabOrigin` (`lib/tab-ref.ts`), `copyToClipboard` (`lib/clipboard.ts`), `addWebTab`/`selectWebTab` (`api/client.ts`), and `HELP_TOPIC_EVENT` cancelable-event idiom without duplicating utilities
- [x] A-014 Verification gates: `just test-frontend` and `just lint` pass cleanly, and production frontend build succeeds

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Plain click = Integrated Web Tile (or in-app jump for canonical tab URLs); `Cmd+Click` (macOS) / `Ctrl+Click` (Linux/Win) = External browser | Explicitly confirmed by user in discussion and design study review | S:100 R:90 A:95 D:100 |
| 2 | Certain | Adaptive Hover Card (Option A) clamped strictly inside `TerminalClient`'s `relative` wrapper | User chose Option A; container-clamping respects Desktop Shell native `WebContentsView` layering | S:100 R:95 A:95 D:100 |
| 3 | Certain | Mobile M2 docked Link Action Bar rendered inside `TerminalClient`'s wrapper above the route BottomBar | User chose M2; keeps bar co-located with the terminal without altering route shell geometry | S:100 R:95 A:95 D:100 |
| 4 | Confident | `TerminalClient` computes link anchor rect from xterm `.xterm-screen` bounds divided by `cols × rows` using `range` minus `buffer.active.viewportY`, falling back to pointer coordinates when screen metrics are unavailable (jsdom/tests) | Uses only public xterm API (`cols`, `rows`, `buffer.active.viewportY`) — zero private `_core` access, testable cleanly in jsdom | S:85 R:95 A:90 D:90 |
| 5 | Confident | Root-level `TERMINAL_LINK_EVENT` handler lives in `RootLayout` (handling canonical tab jumps, external opens, and Board/Quake backing-tab opens) while `AppShell` handles matching terminal-route layout growth (`addSurface` + `applyLayout` / `switchToTile`), using capture/bubble or a shared hook | Mirrors `HELP_TOPIC_EVENT` where `AppShell` cancels while mounted on a terminal route and root handles all other mounts cleanly | S:85 R:90 A:90 D:85 |

5 assumptions (3 certain, 2 confident, 0 tentative).

## Deletion Candidates

- None — this change replaces `TerminalClient`'s direct `window.open` handlers with capture-phase link ownership, adaptive hover card, and mobile link bar without making other existing code redundant.
