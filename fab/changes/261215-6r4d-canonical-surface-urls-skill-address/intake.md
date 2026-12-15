# Intake: Canonical Surface URLs & `xk skill address`

**Change**: 261215-6r4d-canonical-surface-urls-skill-address
**Created**: 2026-12-15

## Origin

> Understand how new technique of canonical links works in hexokit - every host, workspace and tab has a unique address.
> Qn1: do individual surfaces and tty panes also have unique addresses?
> Qn2: is there enough information about this addressing technique present in `xk skill` ?
> [Follow-up decisions]
> Part 1: Option A (`#<surface>[/<n>]` fragment-based). Follow-on qn 1: (b) SPA focus/auto-show on arrival. Follow-on qn 2: Tile header should copy the tile's surface URL.
> Part 2: Extend skill line budget to 200 core / 250 topics; add dedicated `xk skill address` topic.
> Locked-in answers: 1 auto-show · 2 copy `#tty` (with `xk mux` accepting `#tty`) · 3 show both (solo non-`tty` tile header + top bar) · 4 200 core / 250 topics.
> "kick off the hexokit side next (you yourself proceed with it)"

Conversational `/fab-discuss` session exploring HexoKit's canonical tab identity layer (`internal/tabaddr`, `app/frontend/src/lib/tab-ref.ts`, `app/desktop/src/window-open.ts`, `xk tab url`, and `xk skill`). The companion toolkit-standard amendment in `sahil87/shll` (raising `docs/site/standards/skill.md` from uniform ≤150 to ≤200 core / ≤250 topics) was kicked off in parallel via the operator.

## Why

1. **Asymmetric addressing between canonical URLs and slash shorthand.** Today `internal/tabaddr.ParseRef`, `app/frontend/src/lib/tab-ref.ts`, and `app/desktop/src/window-open.ts` accept `#%P` for specific tty panes on canonical HTTPS URLs (`https://<host>/{server}/{N}#%P`), but reject surface and web-tab addresses on canonical URLs — forcing callers to drop back to slash shorthand (`[host/]{server}/@N/web/2`, `[host/]{server}/@N/code`) whenever addressing a surface or web tab across hosts/workspaces.
2. **Dead fragments on click and non-specific tile links.** Clicking a canonical link with `#%P` or pasting one into `⌘K` Paste-to-Jump drops the fragment during SPA navigation, and split-view tile headers copy the bare tab URL rather than the surface URL of the tile the user clicked.
3. **Fragmented, underspecified addressing documentation in `xk skill`.** Agents reading `xk skill` have to piece canonical addressing together across `skill.md`, `messaging.md`, `mux.md`, and `display.md`. Key rules are undocumented: canonical URL vs. shorthand surface rules, ad-hoc HTTPS URLs vs. `hosts.yaml` alias lookup, `canonical: false` loopback fallback, explicit non-URL verbs (`xk code exec --tab`, `xk cron add`, raw MCP tools), and `@N`'s live-handle lifetime. Meanwhile existing topic pages (`cron.md` 150/150, `mux.md` 142/150, `change`/`conductor`/`gui` 140/150) are pinned against the old 150-line cap.
4. **Why fragment-based (`#<surface>[/<n>]`) over path segments (`/{server}/{N}/<surface>[/<n>]`)**: preserves Constitution IV's fixed 4-route SPA surface (`/`, `/$server`, `/$server/$window`, `/board/$name`), stays 100% consistent with `#%P` ("path = tab, fragment = inside-the-tab target"), and guarantees every canonical surface URL opens cleanly in browsers and Desktop Shell without 404s.

## What Changes

### 1. Unified Canonical Fragment Grammar (Go, Frontend TS, Desktop Shell TS)

Extend canonical HTTPS/HTTP tab URLs across all three parser/formatter mirrors:
- **Go**: `app/backend/internal/tabaddr/ref.go` (and `ref_test.go`)
- **Frontend SPA**: `app/frontend/src/lib/tab-ref.ts` (and `tab-ref.test.ts`)
- **Desktop Shell**: `app/desktop/src/window-open.ts` (and `window-open.test.ts`)

Accepted canonical URL shapes:

```text
https://<host>/{server}/{N}            # tab (@N)
https://<host>/{server}/{N}#%P         # tty pane (%P)
https://<host>/{server}/{N}#tty        # tty surface
https://<host>/{server}/{N}#code       # code surface
https://<host>/{server}/{N}#gui        # gui surface
https://<host>/{server}/{N}#web        # web surface
https://<host>/{server}/{N}#web/<n>    # web tab slot (1 ≤ n ≤ 16)
```

Fragment rules:
- Split optional `#<frag>` before URL parsing (preserving literal `%P` without percent-decoding).
- Empty `#` is invalid (rejected).
- If `<frag>` begins with `%`: must match `^%[0-9]+$` → sets `PaneID = frag`, `Surface = ""`, `Index = 0`.
- Otherwise: `<frag>` must be `<surface>` where `<surface>` is a valid surface kind (`tty`, `web`, `code`, `gui`), OR `web/<n>` where `1 ≤ n ≤ 16` (`tmux.MaxWebTabs` / `MAX_WEB_TABS`).
  - Bare integer fragments (`#2`) are **rejected** (only explicit `#web/2`).
  - Surface sub-indices on non-`web` surfaces (`#tty/1`, `#code/2`, `#gui/1`) are **rejected**.
  - Pane + surface combinations (`#%7/web`, `#tty/%7`) are **rejected**; `PaneID` and `Surface` remain mutually exclusive on `Ref`.
- **Formatters**:
  - Go `tabaddr`: keep `FormatCanonicalURL(origin, server, windowID, paneID)` working or extend cleanly (e.g., `FormatCanonicalSurfaceURL` / `FormatCanonicalRef` or adding surface/index support without breaking existing callers) and `FormatShort` so:
    - pane → `<origin>/{server}/{N}#%P` · short `[<host>/]{server}/%P`
    - surface + index (`web`, `1..16`) → `<origin>/{server}/{N}#web/<n>` · short `[<host>/]{server}/@N/web/<n>`
    - surface only → `<origin>/{server}/{N}#<surface>` · short `[<host>/]{server}/@N/<surface>`
    - tab only → `<origin>/{server}/{N}` · short `[<host>/]{server}/@N`
    - Setting both `paneID` and `surface` returns an error.
  - Frontend `buildCanonicalTabUrl` / `buildShortTabAddr` (`app/frontend/src/lib/tab-ref.ts`): accept optional `surface?: string` and `index?: number` (mutually exclusive with `paneId`), emitting `#<surface>` / `#web/<n>` and `/<surface>` / `/web/<n>`.
  - `tabRoutePath(server, windowId, fragment?)` (or `tabRefFragment(ref)`): helper producing `/{server}/{N}` or `/{server}/{N}#<frag>` so local/remote navigation preserves fragments cleanly.
  - Desktop Shell `parseCanonicalTabUrl` (`app/desktop/src/window-open.ts`): accept `#%P`, `#<surface>`, `#web/<n>` and include the `#<frag>` suffix on the returned `path` (e.g. `/hexokit/12#web/2`, `/hexokit/12#%7`). `validateOpenPath` already permits `#` fragments.

### 2. CLI Verbs (`app/backend/cmd/xk/`)

- **`xk tab url`** (`tab_url.go`, `tab_url_test.go`):
  - Accept surface and web-tab references in positional arg: `@12/web/2`, `web/2`, `code`, `hexokit/@12/code`, `loom2/hexokit/@12/web/2`, `https://…/hexokit/12#web/2`, bare `2` (resolves to own tab's `web/2`).
  - When a surface/web-tab ref has no explicit `@N` (e.g. `code`, `web/2`, `2`), resolve the caller's own tab (`ownWindowID`).
  - Emit `<origin>/{server}/{N}#<surface>[/<n>]` (and with `--short`: `[<host>/]{server}/@N/<surface>[/<n>]`).
  - Combining `--pane` with a surface/web-tab ref is a usage error (exit `2`).
  - `--json` (`tabURLResult`) adds additive `surface,omitempty` (`string`) and `index,omitempty` (`int`).
- **`xk mux` verbs** (`target_resolve.go`, `target_resolve_test.go`):
  - `resolveMuxTarget` and `prepareHostDispatchTarget` (when `!tabOnly`): accept `Surface == "tty"` (with `Index == 0`) — treating `#tty` / `@N/tty` identically to the bare tab `@N` (resolving to the tab's agent pane via `ResolveAgentPane`). Still reject `Surface` ∈ `{web, code, gui}` with exit `2`.
  - When dispatching a remote `mux` call whose input had `#tty` or `@N/tty`, rewrite to `@N` (the local tab target) so remote MCP `send`/`capture`/`await`/`kill`/`process` succeed cleanly.
- **`xk tab` & `xk board` verbs**:
  - Verify `resolveTabTarget`, `resolveWebSlot`, `tab_web.go`, `tab_layout.go`, `tab_code.go`, `tab_show.go`, `tab_signal.go`, `board.go`, and `dispatchRemoteTarget` accept canonical URLs with `#<surface>[/<n>]` (e.g., `xk tab web select https://…/hexokit/12#web/2`, `xk tab web rm https://…/hexokit/12#web/2`, `xk tab web mv https://…/hexokit/12#web/2 1`) both locally (`IsSelf`) and remotely over `/mcp`.

### 3. SPA Fragment Preservation & Auto-Show Arrival (`app/frontend/src/`)

- **Preserve fragments through every in-app navigation path**:
  - `app/frontend/src/lib/palette/tab-link.ts` (`resolvePasteJumpAction`): pass the normalized fragment (`%P`, `<surface>`, or `web/<n>`) to `onNavigateLocal(server, windowId, fragment?)` and include `#<fragment>` in `onNavigateShellHost(hostId, path)` and `onOpenExternal`. Update palette description/label cleanly (e.g. `Jump to … › @12#web/2` or `… › @12`).
  - `app/frontend/src/lib/terminal-links.ts` (`classifyTerminalLink`): carry optional `surface?: string` and `index?: number` (alongside existing `paneId?: string`) on `kind: "tab"` classifications; `app/frontend/src/app.tsx`'s `rk:terminal-link` handler forwards the fragment on both self navigation (`hash: frag`) and remote shell host opens (`tabRoutePath(server, windowId, frag)`).
  - `app/frontend/src/app.tsx` (`LayoutCommandPalette`): `onNavigateLocal` passes `hash: fragment` to TanStack Router's `navigate({ to: "/$server/$window", params: ..., hash: fragment })`.
- **Auto-show arrival behavior on `/$server/$window`**:
  - When a terminal route is active and `location.hash` parses as a valid tab target fragment (`#%P`, `#<surface>`, or `#web/<n>`), apply it **once** per `(server, windowId, rawHash)` once the target window record is loaded from SSE, then strip the hash via `window.history.replaceState(window.history.state, "", window.location.pathname + window.location.search)` (so refreshes and SSE ticks never re-trigger or fight subsequent user clicks):
    - **`#<surface>` (`tty`, `code`, `gui`, `web`)**:
      - Compute `backingLayout = effectiveLayout(win, guiEnabled)`.
      - If `<surface>` is NOT present in `backingLayout` (and is available — e.g. `gui` requires `guiEnabled`; `code` requires `inGitRepo`/available): auto-show by calling `addSurface(backingLayout, surface)` and writing `@rk_win_layout` via `setWindowOptions(server, windowId, { "@rk_win_layout": serializeLayoutTree(grown) })` (same growth mutation as clicking the top-bar surface toggle / terminal-link web auto-open).
      - Desktop: focus the target surface tile; if a different leaf is locally zoomed (`rk-layout-zoom`), switch zoom to the target surface (or clear zoom) so the addressed tile is actually visible.
      - Mobile (narrow / coarse single-tile degradation): set viewer-local zoom (`rk-layout-zoom:{server}:{@N}`) to the target surface leaf so mobile immediately displays it.
    - **`#web/<n>`**:
      - Perform `#web` auto-show + focus/zoom above.
      - If `1 <= n <= win.webTabs.length` (when web tabs exist), select slot `n` via `selectWebTab(server, windowId, n)` (writes `@rk_win_web_active`, same as clicking tab `n` in the strip). Out-of-range `n` gracefully lands on the `web` surface without erroring.
    - **`#%P`**:
      - Ensure `tty` is visible & focused (auto-show `tty` if somehow absent, though R3 keeps `tty` reachable; clear conflicting zoom / set mobile zoom to `tty`).
      - If the window has multiple tmux panes and `%P` belongs to `win.panes`, select pane `%P` via the existing backend pane-selection API (check if an endpoint exists; if none exists, check whether selecting via `POST` route or focusing `tty` is needed — note in Assumptions).

### 4. Tile Header Copy Link (`app/frontend/src/components/surface-layout.tsx`)

- Update the tile header `Link2` copy button (`data-testid="tile-header-copy-link"`):
  - Compute the tile's **surface URL** using `buildCanonicalTabUrl` with the tile's owning `tileWinId`:
    - `tty` → `<origin>/{server}/{N}#tty`
    - `code` → `<origin>/{server}/{N}#code`
    - `gui` → `<origin>/{server}/{N}#gui`
    - `web` → `<origin>/{server}/{N}#web/<active>` when the owning window has at least one declared web tab (`active` clamped to `1..tabs.length`, defaulting to `1`), else `<origin>/{server}/{N}#web`.
  - Update tooltip and `aria-label` to reflect surface link copy (e.g. `Copy surface link (${tileSurfaceUrl})` / `Copied ${tileSurfaceUrl}`).
  - **Render condition**: show when `arity > 1 || (leafHome !== undefined && leafHome !== windowId) || kind !== "tty"` — i.e., always on split tiles, foreign tiles, AND solo non-`tty` tiles (`web`, `code`, `gui`), while solo `tty` keeps only the top-bar Copy Link button (avoiding duplicate buttons on a bare solo terminal). Top-bar Copy Link continues to copy the bare tab URL (`/{server}/{N}`).

### 5. `xk skill address` Topic & Skill Line Budget (`200` Core / `250` Topics)

- **Line budgets** (`app/backend/cmd/xk/skill_test.go`):
  - Replace single `skillLineBudget = 150` with `skillCoreLineBudget = 200` (for `docs/site/skill.md`) and `skillTopicLineBudget = 250` (for `docs/site/skill/*.md`), keeping `skillTopicsOverBudget = map[string]bool{"operator": true}` intact. (Aligns with the companion `sahil87/shll` standard amendment kicked off in parallel.)
- **New canonical topic page**: `docs/site/skill/address.md`, synced via `scripts/sync-skill.sh` into `app/backend/cmd/xk/skill/address.md`, embedded and registered as `"address"` in `app/backend/cmd/xk/skill.go` (`skillTopics`, `skillAddressTopic`), and covered in `app/backend/cmd/xk/skill_test.go` + `help_dump_test.go` (if help-dump snapshots topic list).
  - Covers:
    1. **Addressing hierarchy table**: Host → Workspace → Tab → Pane / Surface / Web Tab with canonical HTTPS URL, slash shorthand, and bare local forms.
    2. **Discovery verbs**: `xk whoami [-q]` (host), `xk tab url [@N | <ref>] [--short] [--pane] [--json]` (tab/pane/surface/web-tab), `xk url` (local bind origin) and how they differ.
    3. **Routing & security contract**: `IsSelf` local fast-path (zero HTTP/MCP hop), ad-hoc remote HTTPS URLs (no `hosts.yaml` registration required; Tailscale auth is the boundary) vs. `[host/]` alias lookup (`hosts.yaml` or self-name required), fail-closed `--host`/`-L` conflict check (exit `2`), `RK_MCP_TOOL_CHILD=1` no-transitive-hop guard (exit `2`), and `canonical: false` loopback fallback (`http://127.0.0.1:<port>/…` — local-only, non-routable across devices).
    4. **Verb compatibility matrix**: full canonical/shorthand verbs (`xk mux`, `xk tab`, `xk board`), pane vs. tab vs. surface rules (`#tty` accepted on `mux`; `#web`/`#code`/`#gui` rejected on `mux`; bare `%P` rejected on `tab`/`board`; `tab web rm/select/mv` accept `#web/<n>` or `@N/web/<n>`), and **explicit non-URL surfaces** (`xk code exec --tab` takes a raw local tmux target; `xk cron add` uses `--role`/`--session`/`--pane` + `--target-server`; raw MCP tools take separate `server` + `target` fields).
    5. **Live-handle lifetime contract**: `@N` survives renames, reorders, group moves, and daemon restarts; resets on `kill-server`/snapshot restore — durable work identity stays in fab change IDs, git branches, and PR URLs.
- **Core & sibling topic updates** (canonical under `docs/site/` + synced into `app/backend/cmd/xk/skill/` via `scripts/sync-skill.sh`):
  - `docs/site/skill.md`: add `address` entry to `## Topics`; add a compact **Addressing** summary block covering the canonical URL + fragment shape (`#%P`, `#<surface>`, `#web/<n>`) and pointing to `xk skill address`; update `xk tab url` and `xk tab web` capability lines.
  - `docs/site/skill/messaging.md`: update Paste-a-URL handoff pattern to note `#tty` / `#%P`, ad-hoc URLs vs `hosts.yaml`, and cross-link `xk skill address`.
  - `docs/site/skill/mux.md`: note `#tty` / `@N/tty` acceptance and cross-link `xk skill address`.
  - `docs/site/skill/display.md`: show `#web/<n>` canonical URLs alongside `@N/web/<n>` and cross-link `xk skill address`.
  - `docs/site/skill/code.md`: clarify `--tab` takes a local tmux target (`@N`, not a canonical URL) and cross-link `xk skill address`.
- **Spec update**: update `docs/specs/ui-state.md` § Addressing Grammar to document `#<surface>[/<n>]` canonical fragments and `xk tab url` surface support.

## Affected Memory

- `hexokit/architecture/backend-packages`: (modify) — `internal/tabaddr` canonical URL fragment grammar (`#<surface>[/<n>]` alongside `#%P`) and formatters
- `hexokit/architecture/cli`: (modify) — `xk tab url` surface/web-tab ref emission + `--json` `surface`/`index`, `xk mux` accepting `#tty`/`@N/tty`, `xk skill address` topic registration
- `hexokit/agent-messaging`: (modify) — `xk mux` target grammar accepting `#tty`/`@N/tty`
- `hexokit/toolkit-standards`: (modify) — `xk skill address` topic and `200` core / `250` topic skill line budgets
- `hexokit/desktop-shell`: (modify) — `app/desktop/src/window-open.ts` `parseCanonicalTabUrl` fragment parity (`#%P`, `#<surface>`, `#web/<n>`) and fragment-preserving `path`
- `hexokit/ui/routes-and-shell`: (modify) — SPA hash-fragment arrival auto-show (`#<surface>`, `#web/<n>`, `#%P`, consumed once via `history.replaceState`) and fragment preservation across terminal links and Paste-to-Jump
- `hexokit/ui/lenses-and-layout`: (modify) — tile-header Copy Link emitting surface URLs (`#tty`, `#code`, `#gui`, `#web/<active>`/`#web`) and rendering on solo non-`tty` tiles
- `hexokit/ui/keyboard-and-palette`: (modify) — `⌘K` Paste-to-Jump preserving `#<surface>[/<n>]` and `#%P` fragments

## Impact

- **Go backend**: `app/backend/internal/tabaddr/` (`ref.go`, `ref_test.go`), `app/backend/cmd/xk/` (`tab_url.go`, `tab_url_test.go`, `target_resolve.go`, `target_resolve_test.go`, `skill.go`, `skill_test.go`, `skill/*.md`, `help_dump_test.go` if affected).
- **Frontend SPA**: `app/frontend/src/lib/tab-ref.ts`, `app/frontend/src/lib/tab-ref.test.ts`, `app/frontend/src/lib/terminal-links.ts`, `app/frontend/src/lib/terminal-links.test.ts`, `app/frontend/src/lib/palette/tab-link.ts`, `app/frontend/src/lib/palette/tab-link.test.ts`, `app/frontend/src/app.tsx`, `app/frontend/src/app.test.tsx`, `app/frontend/src/components/surface-layout.tsx`, plus Playwright e2e & demo coverage.
- **Desktop Shell**: `app/desktop/src/window-open.ts`, `app/desktop/src/window-open.test.ts` (note Constitution § PR Evidence: touching `app/desktop/src/` requires a shell demo recording in addition to web demo recording and CLI demo transcript).
- **Docs / Specs**: `docs/site/skill.md`, `docs/site/skill/address.md`, `docs/site/skill/{messaging,mux,display,code}.md`, `scripts/sync-skill.sh`, `docs/specs/ui-state.md`.
- **Cross-repo coordination**: companion PR in `sahil87/shll` amends `docs/site/standards/skill.md` to 200 core / 250 topics (in flight via operator).

## Open Questions

- Does an HTTP endpoint already exist to select a specific tmux pane `%P` on arrival at `#%P` (or does `POST /api/windows/{id}/...` / terminal client handle pane selection), and if not, should `#%P` arrival focus `tty` + select the pane via existing pane endpoint or add a small `POST` action? (Inspect during plan generation.)

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Encode surfaces and web tabs in canonical URLs as `#<surface>` / `#web/<n>` fragments alongside `#%P` (Option A) | Discussed — user explicitly chose Option A; keeps Constitution IV's fixed 4-route SPA intact and stays consistent with `#%P` | S:100 R:85 A:95 D:100 |
| 2 | Certain | SPA arrival auto-shows absent surfaces (`addSurface` → `@rk_win_layout`), selects `#web/<n>` (`@rk_win_web_active`), focuses/zooms on desktop & mobile, and clears the hash once applied | Discussed — user explicitly chose `(b)` + `1 auto-show`; clearing hash prevents SSE/refresh loops | S:95 R:85 A:90 D:95 |
| 3 | Certain | Tile-header Copy Link copies `#tty`, `#code`, `#gui`, `#web/<active>` (or `#web`), and `xk mux` accepts `#tty` / `@N/tty` as targeting the tab's agent pane | Discussed — user explicitly chose `2 copy #tty` and tile-header surface URLs; accepting `#tty` on `mux` preserves paste composability | S:100 R:90 A:95 D:95 |
| 4 | Certain | Render tile-header surface Copy Link on split tiles, foreign tiles, and solo non-`tty` tiles (`arity > 1 \|\| isForeign \|\| kind !== "tty"`), while top bar stays bare tab URL | Discussed — user explicitly chose `3 show both` for solo non-`tty` tiles; solo `tty` avoids redundant button directly under top bar | S:90 R:95 A:90 D:85 |
| 5 | Certain | Add dedicated `xk skill address` topic (`docs/site/skill/address.md`) and raise skill line budgets to `200` core / `250` topics (keeping `operator` exempt) | Discussed — user explicitly chose dedicated `xk skill address` and `4 Make it 200 core / 250 topics`, and kicked off the companion `shll` standard amendment | S:100 R:95 A:95 D:100 |
| 6 | Confident | Reject bare integer URL fragments (`#2`) — require explicit `#web/2` | URL fragments should be self-describing; `#web/2` avoids ambiguity with window/pane numbers while bare `2` remains valid in CLI shorthand | S:70 R:90 A:90 D:85 |
| 7 | Confident | Update Desktop Shell `app/desktop/src/window-open.ts` `parseCanonicalTabUrl` alongside Go and SPA parsers to preserve `#<surface>[/<n>]` and `#%P` on deep links | Codebase shows `window-open.ts` explicitly mirrors `tabaddr.ParseRef`'s URL arm and `validateOpenPath` already permits `#` fragments | S:75 R:90 A:95 D:90 |
| 8 | Confident | On `#%P` arrival, focus the `tty` tile and select pane `%P` if a pane-select API exists (otherwise focus `tty` or wire a minimal `select-pane` call if already supported) | Consistent with auto-show arrival; exact backend route availability will be verified during plan generation | S:65 R:85 A:85 D:75 |

8 assumptions (5 certain, 3 confident, 0 tentative, 0 unresolved).
