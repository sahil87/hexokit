# Plan: Canonical Tab Identity — UI Copy Link, Palette Paste-to-Jump & Desktop Shell Deep-Link Routing (T3)

**Change**: 261214-fp5s-canonical-tab-ui-shell-links
**Intake**: `intake.md`

## Requirements

### Design Decisions

#### Unified Row Flyout Carries Link Register & Copy Action
**Decision**: Place both the `link` register row (scannable short address + inline Copy button) and the `Copy tab link` `CardActionRow` inside `WindowFlyoutContent` (`app/frontend/src/components/sidebar/row-flyout-card.tsx`), rather than introducing a separate right-click context menu or second mobile sheet.
**Why**: HexoKit's sidebar uses `useRowFlyout` / `WindowFlyoutContent` as the single shared card for desktop fine-pointer row hover, roving keyboard focus, and mobile coarse-pointer status-rail tap/scrub; adding both rows there covers all three surfaces with zero new overlay chrome (Constitution IV & V).
**Rejected**: Building a standalone right-click context menu and a separate mobile bottom sheet — duplicates existing row actions, diverges pointer-class surfaces, and violates Minimal Surface Area.
*Introduced by*: 261214-fp5s-canonical-tab-ui-shell-links

#### Warm View Navigation via `hosts:navigate` Without Page Reload
**Decision**: Extend `runkitShell.hosts` with `openPath(hostId, path)` and `onNavigate(handler)` (`hosts:open-path` / `hosts:navigate`), loading `host.url + path` on cold or failed views and pushing `hosts:navigate` to warm healthy views so TanStack Router navigates in place.
**Why**: Matches R8's `hosts:configure` / `hosts:open-settings` warm-vs-cold seam and preserves live WebSockets, SSE streams, and xterm scrollback across cross-host tab jumps.
**Rejected**: Calling `webContents.loadURL(host.url + path)` on every jump — tears down live terminal streams and causes a 300–800 ms full SPA reboot on every warm host switch.
*Introduced by*: 261214-fp5s-canonical-tab-ui-shell-links

#### Top-Bar Copy-Link Placement & Overflow Participation
**Decision**: Register `copy-link` as a terminal-mode `RegistryEntry` in `TopBar` immediately before `update-chip` / `refresh` (`menuGroup: "window"`), styled with `controlClass({ variant: "icon" })` (`TOP_BAR_BUTTON*`) and a `CopyLinkMenuRow` in the overflow menu's **Tab** section.
**Why**: Keeps one-click copy visible at standard desktop widths while participating in the existing measured `computeFit` fold ladder on narrow and mobile viewports without wrapping or crowding L3 controls.
**Rejected**: Pinning Copy-Link next to the centered `Tab: <name>` heading or making it `pinned: true` — crowds mobile headings and breaks the right-cluster overflow priority model.
*Introduced by*: 261214-fp5s-canonical-tab-ui-shell-links

### Non-Goals

- Modifying CLI (`xk tab url`, `internal/tabaddr`) or backend receipt/push URLs — covered by T1 and T2.
- Custom OS URI schemes (`rk://` / `hexokit://`) — real `https://` canonical URLs are the sole identity format.
- Intercepting links inside arbitrary third-party web-tile guests — web-tile guests keep their existing `guestNavigationAction` policy.

### Tab Addressing: Pure TypeScript Grammar & Live Identity

#### R1: Pure TypeScript Tab-Ref Parser, Formatters & Live Context Hook
`app/frontend/src/lib/tab-ref.ts` SHALL provide a dependency-free TypeScript mirror of Go's `app/backend/internal/tabaddr/ref.go` (`normalizeTabOrigin`, `parseTabRef`, `buildCanonicalTabUrl`, `buildShortTabAddr`, `tabRoutePath`), and `app/frontend/src/hooks/use-tab-link-context.ts` SHALL provide a single live canonical-URL + short-host-name derivation (`event: tailscale` taking precedence over `/api/health`, falling back to `window.location.origin` when empty).

- **GIVEN** a canonical tab URL `https://hk-loom2.tail1234.ts.net/hexokit/12#%7` (or `/{server}/@12` or `/{server}/%4012`)
- **WHEN** `parseTabRef` parses it
- **THEN** it returns `{ kind: "url", origin: "https://hk-loom2.tail1234.ts.net", host: "hk-loom2.tail1234.ts.net", server: "hexokit", windowId: "@12", paneId: "%7", surface: "", index: 0 }`
- **AND** hostile or malformed URLs (userinfo, queries, non-http(s), invalid ports, `..` server names, wrong segment count, non-`%N` fragments) return `null`

- **GIVEN** slash-shorthand `loom2/hexokit/@12`, `hexokit/@12`, `loom2/hexokit/%7`, or `hexokit/@12/web/2`
- **WHEN** `parseTabRef` parses it
- **THEN** it returns the matching `host-short` or `workspace-short` `TabRef` with validated `host`, `server`, `windowId`/`paneId`, `surface`, and `index`, and rejects `%N` with any trailing surface suffix

- **GIVEN** a host with `canonicalUrl = "https://hk-loom2.tail1234.ts.net"` viewed at `http://127.0.0.1:6123`
- **WHEN** `buildCanonicalTabUrl` formats `(server="hexokit", windowId="@12")`
- **THEN** it emits `"https://hk-loom2.tail1234.ts.net/hexokit/12"`
- **AND** when `canonicalUrl` is empty or cleared by `event: tailscale`, it falls back to `"http://127.0.0.1:6123/hexokit/12"`

### Top Bar: Copy-Link Button & Overflow Menu Row

#### R2: Terminal-Mode Top Bar Copy-Link Control
`TopBar` (`app/frontend/src/components/top-bar.tsx`) SHALL render a compact Copy-Link button in terminal mode using `controlClass({ variant: "icon" })` (`TOP_BAR_BUTTON*` sizing) and `LinkGlyph` (`app/frontend/src/components/top-bar-icons.tsx`), positioned before `update-chip` / `refresh` and participating in the `computeFit` overflow ladder with a `CopyLinkMenuRow` under the overflow menu's **Tab** (`window`) section.

- **GIVEN** the user is on a terminal route (`/$server/$window`) at desktop width
- **WHEN** the user clicks the top-bar Copy-Link button (`data-testid="top-bar-copy-link"`)
- **THEN** the tab's canonical URL is written to the clipboard via `copyToClipboard`, the icon briefly switches to `CheckGlyph`, and a toast confirms `Copied <url>`
- **AND** on non-terminal routes (`host`, `server`, `board`), the button and menu row do not render

- **GIVEN** the viewport is narrow enough that the right cluster overflows `copy-link`
- **WHEN** the user opens the top-bar overflow menu (`⋯`)
- **THEN** a `Copy tab link` menu row appears under the **Tab** section and copies the same canonical URL with toast confirmation

### Sidebar Flyout & Mobile: Link Register & Copy Action

#### R3: Unified Row Flyout Link Register & Copy Tab Link Action
`WindowFlyoutContent` (`app/frontend/src/components/sidebar/row-flyout-card.tsx`, wired from `window-row.tsx`) SHALL render both a `link` register row (showing the scannable short address `[<host>/]{server}/@N` with an inline Copy button for the full canonical URL) and a `Copy tab link` `CardActionRow` in `CardActionList`, serving desktop hover/focus and mobile coarse-pointer rail tap/scrub uniformly.

- **GIVEN** a non-ghost sidebar window row for `(server="hexokit", windowId="@12")`
- **WHEN** the row flyout opens on desktop hover/focus or mobile coarse-pointer rail tap
- **THEN** the body displays the `link` register (`data-testid="row-flyout-link"`) with the short address and inline Copy button (`data-testid="row-flyout-link-copy"`), and the action list includes `Copy tab link` (`data-testid="row-flyout-copy-link-action"`)
- **AND** clicking either copy affordance copies the full canonical URL, shows feedback/toast, and does not trigger underlying row selection (`stopPropagation`)

### Command Palette: Copy Actions & Paste-to-Jump

#### R4: Keyboard-First Tab Link Copy Actions
When on a terminal route, `CommandPalette` (via `app/frontend/src/lib/palette/tab-link.ts` wired in `app.tsx`) SHALL register `Tab: Copy Canonical Link` (`id: "tab-copy-canonical-link"`) and `Tab: Copy Short Address` (`id: "tab-copy-short-address"`) with no colliding default keyboard chord (Constitution V).

- **GIVEN** an active terminal route for `hexokit` / `@12`
- **WHEN** the user opens `⌘K` and selects `Tab: Copy Canonical Link` or `Tab: Copy Short Address`
- **THEN** the canonical URL or short address (`[<host>/]hexokit/@12`) is copied to the clipboard and confirmed with a toast

#### R5: Palette Paste-to-Jump Across Same Host, Desktop Shell & Browser
`CommandPalette` (`app/frontend/src/components/command-palette.tsx`) SHALL support a `resolveQueryAction` hook that, whenever the trimmed query parses via `parseTabRef` as a `url`, `host-short`, or `workspace-short` reference, injects a top-ranked synthetic action (`Jump to <host> › <server> › @N` or `Jump to <server> › @N`) at index `0`.

- **GIVEN** the user pastes a same-host canonical URL, same-host `host/server/@N`, or `server/@N` into `⌘K`
- **WHEN** the user selects the top-ranked `Jump to …` row
- **THEN** TanStack Router navigates in place to `/{server}/{N}` (resolving pane-only `%N` to its owning window from `sessionsByServer` when available)

- **GIVEN** the user is inside Desktop Shell and pastes a registered remote host's canonical URL or `host/server/@N`
- **WHEN** the user selects the `Jump to …` row
- **THEN** the SPA invokes `openShellHostPath(host.id, "/{server}/{N}")` to switch the host view and navigate in place

- **GIVEN** the user is in a browser and pastes a remote canonical URL or registered `host/server/@N` (from `GET /api/hosts`), OR pastes an unregistered `host-short` alias on either surface
- **WHEN** the palette evaluates the query
- **THEN** a remote URL / registered browser host opens `<targetOrigin>/{server}/{N}` in a new tab via `window.open`, while an unrecognized `host-short` alias renders a disabled row with sub-label `Unknown host "<name>" — add in Settings → Remote`

### Desktop Shell: Deep-Link Parser, `hosts:open-path` IPC & Navigation Interception

#### R6: Pure Electron-Free Canonical Tab URL Parser & Host Matcher
`app/desktop/src/window-open.ts` SHALL export `parseCanonicalTabUrl`, `validateOpenPath`, and `resolveHostTabDeeplink` (pure, zero Electron imports, unit-tested under `node --test`), matching canonical tab URLs against registered hosts by normalized `url` or `canonicalUrl` via `findHostByIdentity`.

- **GIVEN** a canonical tab URL `https://hk-loom2.tail1234.ts.net/hexokit/12#%7` and a `HostList` containing a host with `canonicalUrl: "https://hk-loom2.tail1234.ts.net"` (even if `url` is `http://127.0.0.1:6123`)
- **WHEN** `resolveHostTabDeeplink(url, list)` runs
- **THEN** it returns `{ hostId: host.id, path: "/hexokit/12" }`
- **AND** unregistered origins, query-bearing URLs, invalid server/window segments, or non-tab paths return `null`, and `validateOpenPath` rejects protocol-relative (`//…`), non-leading-`/`, or whitespace/control-bearing paths

#### R7: `hosts:open-path` & `hosts:navigate` Shell Bridge Contract
`app/desktop/src/preload.ts`, `app/desktop/src/main.ts`, `app/frontend/src/lib/shell.ts`, and `app/frontend/src/app.tsx` SHALL expose and wire additive `runkitShell.hosts.openPath(hostId, path)` and `runkitShell.hosts.onNavigate(handler)` channels so switching to a host and navigating to `/{server}/{N}` loads `host.url + path` on cold or failed views and pushes `hosts:navigate` on warm healthy views without reloading, while preserving popout host pinning.

- **GIVEN** a target host has no live `WebContentsView` in the window (cold) or its last load failed
- **WHEN** `hosts:open-path` is invoked with `{ hostId, path: "/hexokit/12" }` from an allowed sender
- **THEN** main attaches the view and loads `host.url + "/hexokit/12"` directly

- **GIVEN** a target host already has a warm healthy `WebContentsView` in the window
- **WHEN** `hosts:open-path` is invoked with `{ hostId, path: "/hexokit/12" }`
- **THEN** main attaches/focuses the view and sends `hosts:navigate` `{ path: "/hexokit/12" }` (deferring to `did-finish-load` if loading), and the SPA calls `router.navigate({ to: "/hexokit/12" })` without reloading the page

- **GIVEN** `hosts:open-path` is invoked from a pinned popout window targeting a different host
- **WHEN** main handles the request
- **THEN** the popout stays pinned to its own host and main routes the jump to the most recently focused non-popout main window (or returns an error if none exists)

#### R8: Desktop Shell Canonical Tab URL Deep-Link Interception
In `app/desktop/src/main.ts` (`web-contents-created`), `setWindowOpenHandler`, `will-navigate`, and `will-redirect` on non-guest host views SHALL intercept any canonical tab URL whose origin matches a registered host (`resolveHostTabDeeplink`) and route it internally via `openHostPath` instead of opening the OS external browser.

- **GIVEN** a user clicks a canonical tab URL (e.g. in xterm `WebLinksAddon` or an SPA `<a target="_blank">`) whose origin matches a registered host's `url` or `canonicalUrl`
- **WHEN** `setWindowOpenHandler` or `will-navigate` fires on a host view
- **THEN** main routes the click internally via `openHostPath` and does not call `shell.openExternal`
- **AND** unregistered http(s) origins continue to open in the OS browser via `shell.openExternal`, and web-tile guests keep their existing `guestNavigationAction` policy

### Verification & PR Evidence

#### R9: Automated E2E Coverage & Dual-Lane `just demo` PR-Evidence Specs
The change SHALL ship with Playwright web e2e coverage, Electron desktop e2e coverage (both carrying Constitution § Test Intent Comments file headers and Proves/Steps JSDoc blocks), and committed `just demo` specs for both the web lane (desktop + mobile) and the desktop shell lane per Constitution § PR Evidence.

- **GIVEN** the implemented T3 changes
- **WHEN** `just check`, `just test-frontend`, `just test-desktop-unit`, `just test-e2e canonical-tab-links`, `just test-desktop-e2e tab-deeplink`, and `just build` run
- **THEN** all suites pass with zero regressions and both demo specs are ready for `just demo canonical-tab-links --before`

## Tasks

### Phase 1: Setup & Pure Leaf Modules

- [x] T001 Create pure TypeScript tab-ref parser/formatters in `app/frontend/src/lib/tab-ref.ts` with comprehensive unit tests in `app/frontend/src/lib/tab-ref.test.ts`, plus live canonical-URL and short-host-name hook in `app/frontend/src/hooks/use-tab-link-context.ts` <!-- R1 -->
- [x] T002 [P] Add `parseCanonicalTabUrl`, `validateOpenPath`, and `resolveHostTabDeeplink` to `app/desktop/src/window-open.ts` and unit tests to `app/desktop/src/window-open.test.ts` <!-- R6 -->

### Phase 2: Core UI & Shell Bridge Implementation

- [x] T003 Add `LinkGlyph` and `CheckGlyph` to `app/frontend/src/components/top-bar-icons.tsx`, add the `copy-link` registry entry (`CopyLinkButton` + `CopyLinkMenuRow`) to `app/frontend/src/components/top-bar.tsx`, and add unit tests to `app/frontend/src/components/top-bar.test.tsx` <!-- R2 -->
- [x] T004 [P] Add the `link` register row (short address + inline Copy button) and `Copy tab link` `CardActionRow` to `WindowFlyoutContent` in `app/frontend/src/components/sidebar/row-flyout-card.tsx`, pass `server` from `app/frontend/src/components/sidebar/window-row.tsx`, and add unit tests to `app/frontend/src/components/sidebar/row-flyout-card.test.tsx` <!-- R3 -->
- [x] T005 Expose `hosts:open-path` and `hosts:navigate` in `app/desktop/src/preload.ts` and `app/desktop/src/main.ts` (`openHostPath`, `attachHostView` `navigatePath` option, warm/cold/failed/popout handling), add narrowed `canOpenShellHostPath`/`openShellHostPath`/`onShellNavigate` helpers in `app/frontend/src/lib/shell.ts` + `app/frontend/src/lib/shell.test.ts`, and wire `onShellNavigate` into TanStack Router in `app/frontend/src/app.tsx` <!-- R7 -->
- [x] T006 Wire canonical tab URL deep-link interception in `app/desktop/src/main.ts` (`setWindowOpenHandler`, `will-navigate`, `will-redirect` on host views) preserving external-browser fallback for unregistered origins and guest policy for web-tile views <!-- R8 -->

### Phase 3: Command Palette Integration & Edge Cases

- [x] T007 Implement pure palette copy and Paste-to-Jump resolvers (`buildTabLinkActions`, `resolvePasteJumpAction`) in `app/frontend/src/lib/palette/tab-link.ts` with unit tests in `app/frontend/src/lib/palette/tab-link.test.ts` <!-- R4 -->
- [x] T008 Add the optional `resolveQueryAction` top-row hook to `app/frontend/src/components/command-palette.tsx` + tests in `app/frontend/src/components/command-palette.test.tsx`, and wire `Tab: Copy Canonical Link`, `Tab: Copy Short Address`, and Paste-to-Jump (same-host, Desktop Shell `listShellHosts`/`openShellHostPath`, browser `getHosts`/`window.open`, pane `%N` lookup, unknown-host sub-label) in `app/frontend/src/app.tsx` <!-- R5 -->

### Phase 4: E2E Tests, Demo Specs & Verification

- [x] T009 Add Playwright web e2e spec `app/frontend/tests/e2e/canonical-tab-links.spec.ts` (with file header and Proves/Steps JSDoc comments) verifying top-bar Copy Link, flyout `link` register + `Copy tab link` on desktop and mobile, and `⌘K` copy + Paste-to-Jump <!-- R9 -->
- [x] T010 [P] Add Electron desktop e2e spec `app/desktop/tests/e2e/tab-deeplink.spec.ts` (with file header and Proves/Steps JSDoc comments) verifying `hosts:open-path` cold/warm host switch + route handoff and canonical tab URL deep-link click interception (registered in-shell vs unregistered external) <!-- R9 -->
- [x] T011 [P] Add `just demo` PR-evidence specs `app/frontend/tests/demo/canonical-tab-links.demo.ts` (desktop + mobile web lane) and `app/desktop/tests/demo/canonical-tab-links.demo.ts` (Electron shell lane) <!-- R9 -->
- [x] T012 Run verification gates (`just check`, `just test-frontend`, `just test-desktop-unit`, `just test-e2e canonical-tab-links`, `just test-desktop-e2e tab-deeplink`, `just build`) and fix any issues until all pass cleanly <!-- R9 -->

## Execution Order

- T001 blocks T003, T004, T007, T008 (shared `tab-ref.ts` + `useTabLinkContext`).
- T002 blocks T005 and T006 (`parseCanonicalTabUrl`, `validateOpenPath`, `resolveHostTabDeeplink`).
- T005 blocks T006 and T008 (`openHostPath` and `openShellHostPath`).
- T007 blocks T008.
- T003, T004, T006, and T008 block T009–T012.

## Acceptance

### Functional Completeness

- [x] A-001 R1: `app/frontend/src/lib/tab-ref.ts` accurately parses canonical URLs (`/{server}/{N}`, `/{server}/@N`, `/{server}/%40N`, optional `#%P`), slash shorthand (`[host/]{server}/(@N|%N)[/<surface>[/<n>]]`), and bare refs, and formats canonical URLs (preferring `canonicalUrl` over `windowOrigin`) and short addresses identically to Go `internal/tabaddr`
- [x] A-002 R2: Terminal-mode `TopBar` renders the fixed-size Copy-Link button before `refresh`, copies the canonical URL with checkmark + toast feedback, hides on non-terminal routes, and provides `Copy tab link` in the overflow menu's **Tab** section when folded
- [x] A-003 R3: `WindowFlyoutContent` displays the `link` register row (short address + inline Copy button) and the `Copy tab link` `CardActionRow` on both desktop hover/focus and mobile coarse-pointer rail tap/scrub
- [x] A-004 R4: `⌘K` registers `Tab: Copy Canonical Link` and `Tab: Copy Short Address` on terminal routes without a colliding keyboard chord, copying and toasting accurately
- [x] A-005 R5: Pasting a canonical URL or `[host/]{server}/(@N|%N)` into `⌘K` surfaces a top-ranked `Jump to …` action that routes same-host jumps via TanStack Router, Desktop Shell remote jumps via `openShellHostPath`, and browser remote jumps via `window.open`
- [x] A-006 R6: `app/desktop/src/window-open.ts` exports `parseCanonicalTabUrl`, `validateOpenPath`, and `resolveHostTabDeeplink`, matching hosts by normalized `url` or `canonicalUrl`
- [x] A-007 R7: `runkitShell.hosts.openPath` / `onNavigate` switches hosts and navigates directly via `loadURL` on cold/failed views and via `hosts:navigate` + TanStack Router on warm healthy views without reloading
- [x] A-008 R8: Clicking or navigating to a registered host's canonical tab URL in a Desktop Shell host view routes internally via `openHostPath` without calling `shell.openExternal`, while unregistered origins open externally and web-tile guests remain unaffected

### Behavioral Correctness

- [x] A-009 R1: Live `event: tailscale` clearing `canonicalUrl` immediately falls back to `window.location.origin` across Top Bar, Flyout, and Palette (stale `/api/health` URL never leaks)
- [x] A-010 R3: Clicking either copy control in `WindowFlyoutContent` does not select the underlying sidebar row or fight row popovers
- [x] A-011 R7: A pinned popout window never re-homes to a different host when a cross-host tab link is opened; the jump routes to a main window (or refuses/opens externally cleanly)

### Scenario Coverage

- [x] A-012 R9: Vitest unit tests (`tab-ref.test.ts`, `tab-link.test.ts`, `top-bar.test.tsx`, `row-flyout-card.test.tsx`, `command-palette.test.tsx`, `shell.test.ts`) and Desktop `node --test` (`window-open.test.ts`) pass via `just test-frontend` and `just test-desktop-unit`
- [x] A-013 R9: Playwright web e2e (`canonical-tab-links.spec.ts`) and Electron desktop e2e (`tab-deeplink.spec.ts`) carry required file-header and Proves/Steps JSDoc comments and pass via `just test-e2e` and `just test-desktop-e2e`
- [x] A-014 R9: Both web (`app/frontend/tests/demo/canonical-tab-links.demo.ts`) and desktop shell (`app/desktop/tests/demo/canonical-tab-links.demo.ts`) demo specs exist and `just check` + `just build` succeed

### Edge Cases & Error Handling

- [x] A-015 R1: `parseTabRef` and `parseCanonicalTabUrl` reject userinfo (`user@host`), query strings, invalid ports, path traversal (`..`), extra path segments, whitespace/control chars, invalid `#` fragments, and surface suffixes on `%N` pane refs
- [x] A-016 R5: Unrecognized `host-short` aliases in `⌘K` render a clear disabled row (`Unknown host "<name>" — add in Settings → Remote`), and bare `@N` queries do not hijack ordinary palette search
- [x] A-017 R7: `hosts:open-path` rejects non-hosts senders, malformed payloads, unknown host IDs, and protocol-relative (`//evil.com`) or control-character paths

### Code Quality

- [x] A-018 Pattern consistency: Frontend uses type narrowing over `as` casts, `controlClass({ variant: "icon" | "menu-row" })` for chrome controls, and structural narrowing for additive `runkitShell` bridge members
- [x] A-019 No unnecessary duplication: Live `canonicalUrl` derivation is centralized in `useTabLinkContext`, clipboard writes reuse `lib/clipboard.ts`, and desktop host matching reuses `findHostByIdentity` + `normalizeStrictOrigin`
- [x] A-020 Comment hygiene: Comments state invariants and non-obvious constraints only — no change IDs, PR numbers, or line-by-line narration

### Security

- [x] A-021 R6: `hosts:open-path` enforces `isHostsSender` gating and `validateOpenPath` strict relative-path validation before any `loadURL` or IPC send, and `window-open.ts` preserves the strict `http(s)` + editor-deeplink scheme allowlist (Constitution I)

## Notes

- Check items as you review: `- [x]`
- All acceptance items must pass before `/fab-continue` (hydrate)
- If an item is not applicable, mark checked and prefix with **N/A**: `- [x] A-NNN **N/A**: {reason}`

## Deletion Candidates

- None — this change adds new functionality without making existing code redundant

## Deferred Findings

- should-fix — `app/frontend/src/app.tsx:718,749-769` — `hostsLoadedRef.current = true` is set before `getHosts()` resolves and is never reset, so cancelling/failing on the first palette open permanently leaves browser `remoteHosts` empty, and hosts added later in Settings → Remote are not picked up without a page reload; refresh on palette open (matching the `listShellHosts()` branch) or only latch after a successful non-cancelled fetch
- should-fix — `app/desktop/src/main.ts:4723-4727` — `guardNavigation` runs `tryRouteCanonicalTabDeeplink` on both `will-navigate` and `will-redirect` before `isAllowedNavigation(url)`; if a cold host view receives a same-host 3xx redirect to `/{server}/{N}` during its initial load, `event.preventDefault()` would cancel the redirect while `openHostPath` waits on `did-finish-load`

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Mirror Go `internal/tabaddr` grammar in `app/frontend/src/lib/tab-ref.ts` and `app/desktop/src/window-open.ts`, emitting `<canonicalUrl>/{server}/{N}` with `window.location.origin` fallback | Bound by plan decisions and T1's shipped `internal/tabaddr/ref.go` | S:95 R:90 A:95 D:95 |
| 2 | Certain | Keep `window-open.ts` electron-free and test under `node --test` via `just test-desktop-unit` | Existing `app/desktop` architecture pattern documented in `docs/memory/run-kit/desktop-shell.md` | S:95 R:95 A:100 D:95 |
| 3 | Confident | Place `copy-link` in `TopBar` right cluster immediately before `update-chip` / `refresh` with `menuGroup: "window"` | Plan § T3 proposed default; keeps button visible at desktop widths and folds cleanly into the **Tab** section on narrow viewports | S:75 R:85 A:75 D:65 |
| 4 | Confident | Register `Tab: Copy Canonical Link` and `Tab: Copy Short Address` in `⌘K` without default keyboard chords | Plan § T3 proposed default; avoids clashing with terminal copy bindings | S:70 R:85 A:80 D:65 |
| 5 | Confident | Host both the `link` register row and `Copy tab link` action row inside unified `WindowFlyoutContent` | Verified codebase architecture: `WindowFlyoutContent` serves desktop hover/focus and mobile coarse rail | S:70 R:80 A:85 D:70 |
| 6 | Confident | Name the dual-lane demo specs `canonical-tab-links.demo.ts` under both `app/frontend/tests/demo/` and `app/desktop/tests/demo/` so `just demo canonical-tab-links --before` runs both lanes together | Matches `just demo` shared-name multi-lane contract in `fab/project/context.md` | S:80 R:95 A:90 D:85 |

6 assumptions (2 certain, 4 confident, 0 tentative).
