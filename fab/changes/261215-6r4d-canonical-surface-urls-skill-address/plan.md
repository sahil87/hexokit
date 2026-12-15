# Plan: Canonical Surface URLs & `xk skill address`

**Change**: 261215-6r4d-canonical-surface-urls-skill-address
**Intake**: `intake.md`

## Requirements

### Addressing: Canonical Surface & Web-Tab URL Grammar

#### R1: Fragment-based surface and web-tab canonical URL parsing and formatting
`app/backend/internal/tabaddr/ref.go`, `app/frontend/src/lib/tab-ref.ts`, and `app/desktop/src/window-open.ts` MUST parse and format canonical tab URLs carrying `#<surface>` (`tty`, `web`, `code`, `gui`) and `#web/<n>` (`1 ≤ n ≤ 16`) fragments alongside existing `#%P` pane fragments, while preserving strict 2-segment paths (`/{server}/{N}`) and rejecting query strings, userinfo, empty `#`, bare integer fragments (`#2`), non-`web` sub-indices (`#code/1`, `#tty/2`, `#gui/1`), and combined pane+surface fragments (`#%7/web`, `#tty/%7`).

- **GIVEN** `https://hk-loom2.tail1234.ts.net/hexokit/12#web/2`
- **WHEN** parsed by `tabaddr.ParseRef`, `parseTabRef`, and `parseCanonicalTabUrl`
- **THEN** Go/SPA return `Kind: "url"`, `Server: "hexokit"`, `WindowID: "@12"`, `Surface: "web"`, `Index: 2`, `PaneID: ""`
- **AND** Desktop Shell `parseCanonicalTabUrl` returns `path: "/hexokit/12#web/2"`

- **GIVEN** `https://hk-loom2.tail1234.ts.net/hexokit/12#2` or `#code/1` or `#` or `#%7/web`
- **WHEN** parsed by `tabaddr.ParseRef`, `parseTabRef`, or `parseCanonicalTabUrl`
- **THEN** all three reject the URL with an error / `null`

- **GIVEN** formatting a canonical URL or short address with `(origin, server, @12, surface="web", index=2)`
- **WHEN** formatted by `tabaddr` formatters and `buildCanonicalTabUrl` / `buildShortTabAddr`
- **THEN** canonical URL is `<origin>/{server}/12#web/2` and short address is `[<host>/]{server}/@12/web/2`
- **AND** providing both `paneID` and `surface` fails validation

### CLI: `xk tab url`, `xk mux #tty`, and Universal Target Resolution

#### R2: `xk tab url` emits canonical and short surface/web-tab addresses
`xk tab url` (`app/backend/cmd/xk/tab_url.go`) SHALL accept surface and web-tab references (`@12/web/2`, `web/2`, `2`, `code`, `hexokit/@12/code`, `loom2/hexokit/@12/web/2`, `https://…/hexokit/12#web/2`), resolve omitted `@N` to the caller's own tab, emit `<origin>/{server}/{N}#<surface>[/<n>]` (or `[<host>/]{server}/@N/<surface>[/<n>]` under `--short`), include `surface` and `index` (`omitempty`) in `--json` receipts, and reject `--pane` combined with a surface reference with exit code `2`.

- **GIVEN** a caller inside tmux tab `@12` on server `hexokit`
- **WHEN** running `xk tab url web/2` (and with `--short` and `--json`)
- **THEN** stdout prints `<origin>/hexokit/12#web/2`, `--short` prints `[<host>/]hexokit/@12/web/2`, and `--json` includes `"surface": "web", "index": 2`

- **GIVEN** `xk tab url @12/code --pane`
- **WHEN** executed
- **THEN** the command exits `2` with a usage error

#### R3: `xk mux` accepts `#tty` / `@N/tty` and `xk tab` / `xk board` accept `#<surface>[/<n>]`
`resolveMuxTarget` and `prepareHostDispatchTarget` (`app/backend/cmd/xk/target_resolve.go`) SHALL accept `Surface == "tty"` (with `Index == 0`) on `xk mux send|await|capture|kill|process` — resolving to the tab's agent pane locally and rewriting to `@N` for remote `/mcp` dispatch — while continuing to reject `web`, `code`, and `gui` surfaces with exit code `2`. `xk tab` verbs (`web rm|select|mv|add|ls`, `layout`, `code set`, `show`, `color|mark|note|flair|owner`) and `xk board` verbs SHALL accept canonical URLs carrying `#<surface>[/<n>]` both locally (`IsSelf`) and remotely over `/mcp`.

- **GIVEN** `xk mux capture https://hk-loom2.tail1234.ts.net/hexokit/12#tty` or `hexokit/@12/tty`
- **WHEN** target resolution runs
- **THEN** it resolves to tab `@12` (agent pane) locally on self or dispatches `target: "@12"` remotely over `/mcp`

- **GIVEN** `xk mux send https://hk-loom2.tail1234.ts.net/hexokit/12#code "hi"`
- **WHEN** target resolution runs
- **THEN** it exits `2` with a usage error

- **GIVEN** `xk tab web select https://hk-loom2.tail1234.ts.net/hexokit/12#web/2`
- **WHEN** executed locally (`IsSelf`) or remotely
- **THEN** web tab slot `2` on `@12` is selected

### Frontend & Desktop Shell: Fragment Preservation, Auto-Show Arrival & Tile Copy Link

#### R4: In-app navigation preserves canonical URL fragments
`⌘K` Paste-to-Jump (`app/frontend/src/lib/palette/tab-link.ts`, `app/frontend/src/app.tsx`), terminal link clicks (`app/frontend/src/lib/terminal-links.ts`, `app/frontend/src/app.tsx`), and Desktop Shell deep-link interception (`app/desktop/src/window-open.ts`) MUST preserve `#%P`, `#<surface>`, and `#web/<n>` fragments when navigating locally, switching Desktop Shell hosts (`openShellHostPath`), or opening external URLs.

- **GIVEN** a user pastes `https://<self>/hexokit/12#web/2` into `⌘K` or clicks it inside a terminal
- **WHEN** the jump executes
- **THEN** TanStack Router navigates to `/hexokit/12` with `hash: "web/2"` (and remote Desktop Shell opens pass `/hexokit/12#web/2` to `openShellHostPath`)

#### R5: SPA arrival auto-shows addressed surface, web tab, or pane and clears the hash
On `/$server/$window`, once the target window record is present from SSE, the SPA (`app/frontend/src/app.tsx`) SHALL consume a valid tab fragment (`#%P`, `#<surface>`, or `#web/<n>`) once per `(server, windowId, rawHash)` and clear the URL hash via `window.history.replaceState` so refreshes and SSE ticks do not replay it:
- For `#<surface>` (`tty`, `code`, `gui`, `web`): if absent from `effectiveLayout(win, guiEnabled)` and available, auto-show via `addSurface` + `setWindowOptions` (`@rk_win_layout`); on desktop focus the target surface tile (updating/clearing conflicting viewer-local zoom so the tile is visible); on mobile set viewer-local zoom (`rk-layout-zoom:{server}:{@N}`) to that surface.
- For `#web/<n>`: perform `#web` auto-show + focus/zoom, and if `1 <= n <= win.webTabs.length`, call `selectWebTab(server, windowId, n)` (out-of-range `n` lands on `#web` without error).
- For `#%P`: ensure `tty` is visible and focused; if `win.panes` contains `%P` and has more than one pane (or `%P` is not active), call `POST /api/windows/{windowId}/select-pane` (`app/backend/api/windows.go`, `router.go`, `app/frontend/src/api/client.ts`) to select `%P` on that server.

- **GIVEN** tab `@12` currently renders solo `tty` with two web tabs declared
- **WHEN** a viewer navigates to `/hexokit/12#web/2`
- **THEN** the SPA writes `@rk_win_layout` with `web` added, selects web tab `2` via `selectWebTab`, focuses the `web` tile (or zooms `web` on mobile), and clears `#web/2` from the URL bar

- **GIVEN** tab `@12` has split panes `%7` and `%8` with `%7` active
- **WHEN** a viewer navigates to `/hexokit/12#%8`
- **THEN** the SPA focuses `tty`, calls `POST /api/windows/@12/select-pane` with `{"paneId": "%8"}`, and clears `#%8` from the URL bar

#### R6: Tile-header Copy Link emits surface URLs and renders on solo non-`tty` tiles
In `app/frontend/src/components/surface-layout.tsx`, the tile-header Copy Link button (`data-testid="tile-header-copy-link"`) SHALL emit the tile's surface URL (`#tty`, `#code`, `#gui`, or `#web/<active>` / `#web` when the strip is empty) for `tileWinId`, and SHALL render whenever `arity > 1 || isForeign || kind !== "tty"`. The top-bar Copy Link button MUST remain the bare canonical tab URL (`/{server}/{N}`).

- **GIVEN** a split tab `@12` with `tty` and `web` (active web tab 2)
- **WHEN** clicking the `tty` tile header's Copy Link button and the `web` tile header's Copy Link button
- **THEN** `tty` copies `<origin>/{server}/12#tty` and `web` copies `<origin>/{server}/12#web/2`

- **GIVEN** a solo `code` tab (`arity === 1`, `kind === "code"`)
- **WHEN** rendered
- **THEN** both the top-bar tab Copy Link (`/{server}/12`) and the tile-header surface Copy Link (`/{server}/12#code`) are present
- **AND** on a solo `tty` tab (`arity === 1`, home tab, `kind === "tty"`), only the top-bar Copy Link button renders

### Skills & Docs: `xk skill address` and 200/250 Line Budgets

#### R7: Dedicated `xk skill address` topic and updated skill/spec docs
HexoKit MUST ship a static, embedded `address` skill topic (`docs/site/skill/address.md`, synced via `scripts/sync-skill.sh` into `app/backend/cmd/xk/skill/address.md`, registered in `app/backend/cmd/xk/skill.go` and verified in `skill_test.go`) covering the full addressing ladder, discovery verbs (`whoami`/`tab url`/`url`), routing & security rules (`IsSelf`, ad-hoc HTTPS URLs vs `hosts.yaml`, conflict exit `2`, `RK_MCP_TOOL_CHILD=1`, `canonical: false` loopback fallback), verb compatibility matrix (including explicit non-URL surfaces: `code --tab`, `cron`, raw MCP tools), and `@N` live-handle lifetime. `docs/site/skill.md`, `messaging.md`, `mux.md`, `display.md`, `code.md`, and `docs/specs/ui-state.md` MUST be updated and synced to reflect `#<surface>[/<n>]`, `#tty` on `mux`, and cross-links to `xk skill address`.

- **GIVEN** a compiled `hexokit` binary
- **WHEN** running `xk skill address` and `xk skill topics`
- **THEN** `xk skill address` prints `docs/site/skill/address.md` byte-identically to stdout with empty stderr and exit `0`
- **AND** `xk skill topics` includes `address` in sorted order

#### R8: Split skill line budgets (200 core / 250 topics)
`app/backend/cmd/xk/skill_test.go` SHALL enforce `skillCoreLineBudget = 200` on `docs/site/skill.md` and `skillTopicLineBudget = 250` on all topic pages except `skillTopicsOverBudget` (`operator`), aligning with the companion `sahil87/shll` skill standard amendment.

- **GIVEN** `docs/site/skill.md` (≤200 lines) and every non-exempt `docs/site/skill/*.md` (≤250 lines)
- **WHEN** `TestSkillTopicsWithinLineBudget` runs
- **THEN** it enforces 200 on core and 250 on topics and passes

### Design Decisions

#### Fragment-based canonical surface & web-tab URLs (`#<surface>[/<n>]`)
**Decision**: Encode surfaces and web-tab slots in canonical HTTPS URLs as `#tty`, `#code`, `#gui`, `#web`, and `#web/<n>` fragments alongside `#%P`, keeping paths strictly 2-segment `/{server}/{N}`.
**Why**: Preserves Constitution IV's fixed 4-route SPA surface, stays symmetric with `#%P` ("path = tab, fragment = inside-the-tab target"), and guarantees every copied surface link opens cleanly in browsers and Desktop Shell without 404s.
**Rejected**: Path-based `/{server}/{N}/<surface>[/<n>]` — 404s on the fixed route table, breaks relative SPA/shell assumptions, and splits pane (`#`) vs surface (`/`) syntax.
*Introduced by*: 261215-6r4d-canonical-surface-urls-skill-address

#### `POST /api/windows/{windowId}/select-pane` for `#%P` arrival
**Decision**: Add `POST /api/windows/{windowId}/select-pane` (validating pane ID, window ownership, and server; calling existing `TmuxOps.SelectPane`) so clicking a `#%P` canonical link selects `%P` in tmux.
**Why**: Reuses existing `tmux.SelectPane` on `TmuxOps`, follows Constitution IX (`POST` for all mutations) and `/api/windows/{windowId}/*` conventions, and makes `#%P` clickable end-to-end.
**Rejected**: Focusing `tty` without selecting `%P` — leaves `#%P` links indistinguishable from `#tty` on multi-pane windows.
*Introduced by*: 261215-6r4d-canonical-surface-urls-skill-address

## Tasks

### Phase 1: Core Parsers & Formatters

- [x] T001 Extend Go `app/backend/internal/tabaddr/ref.go` and `ref_test.go` to parse and format `#<surface>` (`tty`/`web`/`code`/`gui`) and `#web/<n>` (`1..16`) fragments alongside `#%P`, rejecting `#`, `#2`, non-`web` indices, and pane+surface combos <!-- R1 -->
- [x] T002 [P] Extend Frontend `app/frontend/src/lib/tab-ref.ts` and `tab-ref.test.ts` with matching `#<surface>[/<n>]` parsing, `buildCanonicalTabUrl` / `buildShortTabAddr` surface/index options, and `tabRefFragment` / fragment-aware `tabRoutePath` <!-- R1 -->
- [x] T003 [P] Extend Desktop Shell `app/desktop/src/window-open.ts` and `window-open.test.ts` so `parseCanonicalTabUrl` accepts `#%P`, `#<surface>`, and `#web/<n>` and preserves `#<frag>` in `parsed.path` <!-- R1 -->

### Phase 2: Backend CLI & Pane-Select API

- [x] T004 Extend `app/backend/cmd/xk/tab_url.go` and `tab_url_test.go` to accept surface/web-tab refs (including own-tab `code`, `web/2`, `2`), emit `#<surface>[/<n>]` / `--short` `/<surface>[/<n>]`, reject `--pane` + surface with exit `2`, and add `surface`/`index` (`omitempty`) to `--json` <!-- R2 -->
- [x] T005 Update `app/backend/cmd/xk/target_resolve.go` and `target_resolve_test.go` so `xk mux` accepts `#tty` / `@N/tty` (rewriting to `@N` on remote `/mcp` dispatch) while rejecting `#web`/`#code`/`#gui`, and verify `xk tab` / `xk board` accept `#<surface>[/<n>]` locally and remotely <!-- R3 --> <!-- rework: preserve /web/<n> only for slot-bearing tab web rm|select|mv; rewrite window-scoped tab and board verbs to @N for remote /mcp dispatch -->
- [x] T006 [P] Add `POST /api/windows/{windowId}/select-pane` in `app/backend/api/windows.go`, `app/backend/api/router.go`, and `app/backend/api/windows_test.go`, plus `selectPane` client method in `app/frontend/src/api/client.ts` and `client.test.ts` <!-- R5 -->

### Phase 3: SPA Fragment Navigation, Auto-Show & Tile Copy Link

- [x] T007 Preserve canonical URL fragments across `app/frontend/src/lib/palette/tab-link.ts` (`tab-link.test.ts`), `app/frontend/src/lib/terminal-links.ts` (`terminal-links.test.ts`), and `app/frontend/src/app.tsx` (`rk:terminal-link` + `LayoutCommandPalette` handlers) <!-- R4 -->
- [x] T008 Implement one-shot SPA arrival auto-show in `app/frontend/src/app.tsx` (consuming `#<surface>`, `#web/<n>`, `#%P` once per `(server, windowId, rawHash)` and clearing via `history.replaceState`: `addSurface` + `@rk_win_layout` when absent, desktop focus + zoom reconciliation, mobile `rk-layout-zoom`, `selectWebTab`, and `selectPane`), with unit tests in `app/frontend/src/app.test.tsx` <!-- R5 -->
- [x] T009 Update tile-header Copy Link in `app/frontend/src/components/surface-layout.tsx` (and unit tests) to copy `#tty` / `#code` / `#gui` / `#web/<active>` (`#web` when empty) and render on `arity > 1 || isForeign || kind !== "tty"` while top bar keeps bare tab URL <!-- R6 --> <!-- rework: avoid broad useWindowStore((s) => s.entries) subscription in SurfaceLayout -->

### Phase 4: Skills, Spec, Demos & Verification

- [x] T010 Create `docs/site/skill/address.md`, update `docs/site/skill.md` and `docs/site/skill/{messaging,mux,display,code}.md`, add `address.md` to `scripts/sync-skill.sh`, run `scripts/sync-skill.sh`, register `skillAddressTopic` (`"address"`) in `app/backend/cmd/xk/skill.go`, update `app/backend/cmd/xk/skill_test.go` to `skillCoreLineBudget = 200` / `skillTopicLineBudget = 250` (+ `help_dump_test.go` if needed), and update `docs/specs/ui-state.md` § Addressing Grammar <!-- R7, R8 -->
- [x] T011 Add Playwright e2e test coverage (`app/frontend/tests/e2e/`) with Proves/Steps intent comments for surface URL arrival auto-show (`#web/<n>`, `#code`) and tile-header surface Copy Link <!-- R5, R6 -->
- [x] T012 Run verification gates (`just lint`, `just test-backend`, `just test-frontend`, `just test-e2e` scoped + full checks, desktop unit tests, `just build`) and confirm all pass <!-- R1, R2, R3, R4, R5, R6, R7, R8 -->

## Execution Order

- T001 blocks T004 and T005.
- T002 blocks T007, T008, and T009.
- T006 blocks T008's `#%P` pane-select call.
- T003 and T010 can run in parallel with Phase 2/3 tasks; T011 runs after T007–T009; T012 runs last.

## Acceptance

### Functional Completeness

- [x] A-001 R1: `tabaddr.ParseRef`, `parseTabRef`, and `parseCanonicalTabUrl` all parse `#%P`, `#tty`, `#code`, `#gui`, `#web`, and `#web/1`..`#web/16` identically and format them back canonically
- [x] A-002 R2: `xk tab url` accepts surface/web-tab refs (with or without `@N`), emits `#<surface>[/<n>]` (and `--short` `/<surface>[/<n>]`), and includes `surface`/`index` in `--json`
- [x] A-003 R3: `xk mux` verbs accept `#tty` and `@N/tty` (locally and over remote `/mcp`), and `xk tab` / `xk board` verbs accept `#<surface>[/<n>]`
- [x] A-004 R4: `⌘K` Paste-to-Jump, terminal link clicks, and Desktop Shell deep-link interception preserve `#%P`, `#<surface>`, and `#web/<n>` fragments
- [x] A-005 R5: Navigating to `/$server/$window#<surface>`, `#web/<n>`, or `#%P` auto-shows absent surfaces, selects web tab `<n>` or tmux pane `%P`, focuses/zooms appropriately on desktop and mobile, and clears the hash once applied
- [x] A-006 R6: Tile-header Copy Link copies `#tty` / `#code` / `#gui` / `#web/<active>` (`#web` when empty) and renders on split, foreign, and solo non-`tty` tiles while top-bar Copy Link stays bare tab URL
- [x] A-007 R7: `xk skill address` prints canonical `docs/site/skill/address.md` byte-identically, `xk skill topics` lists `address`, and `skill.md` / `messaging.md` / `mux.md` / `display.md` / `code.md` / `docs/specs/ui-state.md` are updated and synced
- [x] A-008 R8: `TestSkillTopicsWithinLineBudget` enforces 200 lines for core and 250 lines for non-exempt topics and passes

### Behavioral Correctness

- [x] A-009 R3: `xk mux` still rejects `#web`, `#code`, and `#gui` surfaces with exit code `2`
- [x] A-010 R5: Consuming a hash fragment clears it via `history.replaceState` so subsequent SSE ticks or user surface/tab switches are never overridden
- [x] A-011 R6: Solo home `tty` tabs (`arity === 1`, `kind === "tty"`) do not render a duplicate tile-header Copy Link button

### Scenario Coverage

- [x] A-012 R1: Unit tests in `ref_test.go`, `tab-ref.test.ts`, and `window-open.test.ts` cover valid fragments (`#%7`, `#tty`, `#code`, `#gui`, `#web`, `#web/2`, `#web/16`) and format round-trips
- [x] A-013 R2: Unit tests in `tab_url_test.go` cover own-tab surface refs, remote surface refs, `--short`, `--json`, and `--pane` conflict
- [x] A-014 R5: Frontend unit and Playwright e2e tests exercise `#web/<n>` and `#code` auto-show arrival and tile-header surface Copy Link

### Edge Cases & Error Handling

- [x] A-015 R1: Empty `#`, bare `#2`, `#web/0`, `#web/17`, `#code/1`, `#tty/1`, `#%7/web`, and `#tty/%7` are rejected by all three parsers
- [x] A-016 R5: Out-of-range `#web/9` (when only 2 web tabs exist) lands on the `web` surface without erroring; unavailable surfaces (e.g. `#gui` when `guiEnabled` is false) do not corrupt `@rk_win_layout`
- [x] A-017 R5: `POST /api/windows/{windowId}/select-pane` validates `windowId`, `paneId`, and `server` and returns HTTP 400 on malformed input

### Code Quality

- [x] A-018 Pattern consistency: Go code passes `just lint` (including `exhaustive`), uses `exec.CommandContext` with timeouts, and follows existing `tabaddr` / `api` / `surface-layout` patterns
- [x] A-019 No unnecessary duplication: Reuses existing `tabaddr.Parse`, `tmux.SelectPane`, `addSurface`, `selectWebTab`, `focusOnLandingRef`, and `buildCanonicalTabUrl`
- [x] A-020 Test intent comments: Every added or modified Playwright e2e `test()` carries `Proves:` and `Steps:` JSDoc comments per Constitution § Test Intent Comments
- [x] A-021 Uniform HTTP verb: New pane-select route uses `POST` per Constitution IX

### Security

- [x] A-022 R1, R5: URL parsers continue rejecting userinfo, whitespace/control chars, non-http(s) schemes, and query strings; `select-pane` validates `paneId` (`^%[0-9]+$`), `windowId` (`^@[0-9]+$`), and `server` before any tmux call (Constitution I)

## Notes

- Touching `app/desktop/src/window-open.ts` means ship-time PR evidence must include CLI transcript, web recording (desktop + mobile), and shell recording per Constitution § PR Evidence.

## Deletion Candidates

None — this change adds new functionality without making existing code redundant (thin delegates `FormatCanonicalURL` and `FormatShort` remain actively used by non-surface callers).

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Add `POST /api/windows/{windowId}/select-pane` wrapping existing `TmuxOps.SelectPane` for `#%P` arrival | `TmuxOps.SelectPane` already exists (`app/backend/api/router.go:100`) and `/api/windows/{windowId}/*` uses `POST` per Constitution IX; resolves the intake open question cleanly | S:85 R:90 A:95 D:90 |
| 2 | Confident | Verify `%P` belongs to `{windowId}` (or validate `paneId` + `windowId` + `server` and confirm ownership via `ListPanes` / window pane membership) in `handleWindowSelectPane` before calling `SelectPane` | Prevents cross-window pane selection via crafted URLs while keeping handler lightweight | S:70 R:95 A:90 D:85 |
| 3 | Confident | Keep `tabaddr.FormatCanonicalURL(origin, server, windowID, paneID)` signature intact (or add `FormatCanonicalSurfaceURL` / `Ref.FormatCanonicalURL`) so existing callers don't churn unnecessarily | Minimizes diff churn across existing tests/callers while keeping formatting in `internal/tabaddr` | S:75 R:95 A:95 D:85 |

3 assumptions (1 certain, 2 confident, 0 tentative).
