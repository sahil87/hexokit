# Intake: Workspace Header Opens Overview

**Change**: 261203-z6wa-workspace-header-opens-overview
**Created**: 2026-12-03

## Origin

Conversational, dispatched promptlessly (`promptless-defer`) as a synthesized description. Follow-up to the shipped change `261202-m1g3-workspace-overview-card-and-tile-nav` (PR #1227, merged), which made the WORKSPACES-panel tile of the *current* workspace open its `/$server` overview and made the overview a floating card on desktop.

> In the sidebar's GROUPS pane, each workspace has a header row (e.g. `▼ LIFETRACKER` + agent-preset marker + shield/external glyphs) rendered by `ServerGroup` in `app/frontend/src/components/sidebar/index.tsx`. The WHOLE header row is ONE button whose only action is collapse/expand of that workspace's group list. The user expected clicking the workspace name (LIFETRACKER) to open the workspace overview. Worse: in the `current` sessions scope (the `CUR` chip), the current workspace's group is force-opened at render, so clicking the header does nothing visible — a dead click.
>
> **Decision (user approved: "yes")**: split the workspace header the same way the group row is split — the ▼ chevron is its own collapse/expand button; the workspace name (and the rest of the header body: preset marker, glyphs) opens that workspace's overview (`/$server`, history push; no-op when already there; closes the mobile drawer). In ALL scope, clicking ANOTHER workspace's header name opens THAT workspace's overview directly — tiles switch/resume, headers open the overview.

Key decisions from the discussion (all user-approved unless marked as deferred in § Assumptions):
- Split header: chevron = collapse/expand; name/body = open overview. Mirrors the group row split in `session-row.tsx`.
- Already on that workspace's overview → do nothing (no duplicate history entry), mirroring the m1g3 tile rule.
- Mobile → also close the drawer (it covers the overview), as the m1g3 tile branch does.
- One job per surface: WORKSPACES tiles switch/resume; GROUPS headers open the overview. Record as a Design Decision.
- The fine-pointer hover/focus server card, the coarse-pointer right-edge status rail (tap/scrub opens the card), and the header's tint hover all keep working on the whole row.
- On CUR scope the chevron must not be a dead control (hidden or non-interactive — pick one; recorded as Assumption #5).
- Rejected: a group overview page (new route — Constitution IV; the group card already plays that role); making the GROUPS label / CUR chip a link (second affordance; the header is the natural target); leaving the whole header as a toggle (dead click on CUR scope).
- No recorded design rationale exists for the header being a single toggle; it predates the overview being a destination.

## Why

**The problem.** The GROUPS-pane workspace header is a single `<button>` (`index.tsx` ~line 3008) whose only action is `onToggleOpen(server)` — collapse/expand of that workspace's group list. Its accessible name is `Collapse {server} groups` / `Expand {server} groups` (plus `, agent preset: {preset}` when one is set). The name is the most prominent text in the pane, and users read it as a link to the workspace (the overview at `/$server` has been a first-class destination since 260818-54lp and got a visible card in m1g3), but clicking it only folds the list.

**The dead click.** The sessions-pane scope defaults to `current` (`CUR` chip; `docs/memory/run-kit/ui/sidebar.md` § Sessions-pane scope defaults to `current`). In that scope the current workspace's group is the ONLY group rendered and it is force-opened at render:

```tsx
// index.tsx ~line 2011
isOpen={currentOnly ? true : readServerOpen(srvInfo.name)}
onToggleOpen={toggleServerSection}
```

The force-open is render-time only — the click still flows through `toggleServerSection(currentServer)` and flips the persisted `hexokit-panel-sessions-{server}` key, but nothing visible changes. On a fresh install (CUR is the default) the header click is therefore a visible no-op every time.

**Consequence if unfixed.** The most natural pointer gesture in the GROUPS pane ("click my workspace") does nothing on the default scope, and the overview's pointer entry points remain the top-bar Workspace crumb (hidden below `md`, folds under width pressure) and the m1g3 current-tile click in the WORKSPACES panel (which itself can be collapsed/hidden via the section rail).

**Why this approach.** The GROUP row (`session-row.tsx` ~lines 437–458) already splits two hit targets: a `▼` chevron `<button>` toggles collapse (`onToggleCollapse`, `aria-expanded`, `aria-label` "Collapse/Expand {name}"), and the name `<button>` navigates (`onSelectFirstWindow`, `aria-label` "Navigate to {name}"). Applying the same split to the workspace header makes the tree's two parent tiers behave alike: chevron folds, name goes somewhere. There is no group overview page — a group (tmux session) has no route of its own, and that stays true (no new routes — Constitution IV); the workspace has one (`/$server`), so the workspace name's destination is that overview.

**Why other headers open the overview rather than resume.** The WORKSPACES tile for a *different* workspace resumes its last-viewed tab (260818-54lp — `resolveServerLandingWindow`). The GROUPS header deliberately does not: the header sits directly above that workspace's group list — the user can already click any group/tab below it to resume work — so the header's distinct, non-redundant job is the workspace-level view. One job per surface: tiles switch/resume, headers open the overview.

## What Changes

### 1. Split the `ServerGroup` header into two buttons

File: `app/frontend/src/components/sidebar/index.tsx`, `ServerGroupInner`'s header JSX (~lines 2960–3060). Today:

```tsx
<div className="group relative flex items-stretch w-full transition-colors coarse:pr-[56px]"
     aria-current={isCurrent ? "true" : undefined}
     data-current-server={isCurrent ? "true" : undefined}
     data-server={server}
     data-rail-row=""
     ref={setHeaderRefs}
     {...flyout.getReferenceProps({ onMouseEnter: …tint…, onMouseLeave: …tint… })}
     style={{ backgroundColor: headerBg, borderTop: … }}>
  <FlairOverlay … />
  <button type="button"
          onClick={() => onToggleOpen(server)}
          aria-expanded={isOpen}
          aria-label={`${isOpen ? `Collapse ${server} groups` : `Expand ${server} groups`}${serverInfo?.agent_preset ? `, agent preset: ${serverInfo.agent_preset}` : ""}`}
          className="flex-1 min-w-0 flex items-center gap-1.5 pl-2 pr-1.5 text-left text-[10px] uppercase tracking-wider font-semibold min-h-[26px] coarse:min-h-[28px] …">
    <span aria-hidden="true" style={{ transform: isOpen ? "rotate(0deg)" : "rotate(-90deg)" }}>&#x25BC;</span>
    <span className="min-w-0 truncate …">{server}</span>
    <AgentPresetMarker name={serverInfo?.agent_preset} />
    {serverProtected && <span role="img" aria-label={`${server} is protected`} data-testid={`shield-${server}`}><ShieldGlyph /></span>}
    {serverExternal && <span role="img" aria-label={`${server} is external`} data-testid={`external-${server}`}><ExternalGlyph /></span>}
  </button>
  {groupCoarsePointer && <span data-testid="status-rail" … {...scrub.handlers} onClick={(e) => e.stopPropagation()}>…</span>}
  …popovers…
</div>
```

Target shape (sketch — exact classes settle in apply):

```tsx
<div /* container unchanged: tint, data-*, aria-current, flyout reference, rail column */>
  <FlairOverlay … />
  {collapsible ? (
    <button
      type="button"
      onClick={() => onToggleOpen(server)}
      aria-expanded={isOpen}
      aria-label={isOpen ? `Collapse ${server} groups` : `Expand ${server} groups`}
      className="shrink-0 flex items-center justify-center pl-2 pr-0.5 min-h-[26px] coarse:min-h-[28px] …"
    >
      <span aria-hidden="true" style={{ transform: isOpen ? "rotate(0deg)" : "rotate(-90deg)" }}>&#x25BC;</span>
    </button>
  ) : (
    // CUR scope: the group is force-open and cannot visibly collapse — no control,
    // just a same-width spacer so the name column stays where it is.
    <span aria-hidden="true" className="shrink-0 pl-2 pr-0.5 invisible">&#x25BC;</span>
  )}
  <button
    type="button"
    onClick={() => onOpenOverview(server)}
    aria-label={`Open ${server} overview${serverInfo?.agent_preset ? `, agent preset: ${serverInfo.agent_preset}` : ""}`}
    className="flex-1 min-w-0 flex items-center gap-1.5 pr-1.5 text-left text-[10px] uppercase tracking-wider font-semibold min-h-[26px] coarse:min-h-[28px] …"
    style={!isCurrent && headerAccent ? { color: headerAccent } : undefined}
  >
    <span className="min-w-0 truncate …">{server}</span>
    <AgentPresetMarker name={serverInfo?.agent_preset} />
    {serverProtected && …shield…}
    {serverExternal && …external…}
  </button>
  {/* rail + popovers unchanged */}
</div>
```

Rules:
- **Chevron button** — keeps today's collapse/expand semantics exactly: `onClick={() => onToggleOpen(server)}`, `aria-expanded={isOpen}`, `aria-label` "Collapse {server} groups" / "Expand {server} groups". The `, agent preset: …` suffix moves OFF the chevron (it describes the name/marker, which now live in the other button). The `▼` glyph and its rotate transform move into it unchanged. Visual position of the glyph at rest is unchanged on fine pointers (it keeps the `pl-2` leading inset). It carries a hit-area floor at both pointer classes (the header's `min-h-[26px] coarse:min-h-[28px]`, and a minimum width so the target is not just the ~7px glyph — mirror the reasoning of the session-row chevron's `min-w-[22px] coarse:min-w-[36px]` comment, exact width decided in apply; see Assumption #14).
- **Name button** — `flex-1 min-w-0`, the dominant click target; wraps the server-name span, `AgentPresetMarker`, the shield glyph, and the external glyph (all unchanged, including the `text-text-secondary` external-name dimming and `data-testid`s). Its accessible name is `Open {server} overview` plus the existing `, agent preset: {preset}` suffix when a preset is set (Assumption #6). Inherits today's text classes / color rules (`text-text-primary` when `isCurrent`, guarded `headerAccent` inline color otherwise). The current-server `aria-current="true"` stays on the container.
- **Container unchanged** — the tint background, `borderTop` accent, the `onMouseEnter`/`onMouseLeave` tint swap chained through `flyout.getReferenceProps` (so the hover tint still applies to the WHOLE row, both buttons), `data-server`/`data-current-server`/`data-rail-row`/`aria-current`, `ref={setHeaderRefs}` (server card reference + popover anchor), `coarse:pr-[56px]` rail column reservation.
- **Server card (fine pointer)** — hover/focus wiring stays on the container, so hovering or Tab-focusing EITHER button opens the card exactly as today (React focus events bubble to the container's `onFocus`). Opening the card still neither toggles the group nor navigates.
- **Status rail (coarse pointer)** — unchanged: the absolutely positioned 56px rail keeps its `onClick={(e) => e.stopPropagation()}` and the `useRailScrub` handlers, so a rail tap/scrub opens the card and never reaches the name button (no accidental navigation) nor the chevron.
- **`role="presentation"` section, no treeitem** — the header stays a structural wrapper, NOT a treeitem (decision 260811-exsp; `sidebar.md` § Server tree wrappers are presentational sections, not groups). Two `<button>`s instead of one inside the wrapper changes nothing about that decision.

### 2. New `ServerGroup` props: `collapsible` and `onOpenOverview`

`ServerGroupProps` (~line 2403) gains:

```ts
/** False when the group is force-open (CUR scope): the chevron renders as an
 *  inert spacer instead of a control, since the group cannot visibly collapse. */
collapsible: boolean;
/** Open this workspace's `/$server` overview (the header name button). Stable
 *  identity-arg callback — one reference serves every group (memo contract). */
onOpenOverview: (server: string) => void;
```

Render site (~line 2003):

```tsx
<ServerGroup
  …
  isOpen={currentOnly ? true : readServerOpen(srvInfo.name)}
  collapsible={!currentOnly}
  onToggleOpen={toggleServerSection}
  onOpenOverview={openServerOverview}
  …
/>
```

`collapsible` is a scalar and `onOpenOverview` must be referentially stable so the `React.memo(ServerGroupInner)` contract holds (`sidebar.md` § Render Performance and § `ServerGroup` memo contract with the header-card props — an SSE tick or a tab switch must not re-render every group). Because "already on the overview" depends on `currentServer`/`currentWindowId`, which change on every tab switch, the callback reads them through refs (or an equivalent latest-value pattern) rather than listing them as `useCallback` deps (Assumption #10).

### 3. One shared "open workspace overview" action in `Sidebar`

The m1g3 current-tile branch of `handleSwitchServer` (`index.tsx` ~lines 306–316) already implements the exact behavior the header name needs:

```tsx
if (name === currentServer) {
  if (currentWindowId !== null) {
    navigate({ to: "/$server", params: { server: name } });
  }
  // The drawer covers the page on mobile; the overview is the point.
  if (isMobile) setSidebarOpen(false);
  return;
}
```

Extract it into one `openServerOverview(name)` callback used by BOTH the tile's current-server branch and the header name button (no duplicated navigation logic — code-quality.md anti-pattern "Duplicating existing utilities"). Generalised behavior:

```tsx
const openServerOverview = useCallback((name: string) => {
  // Already on this workspace's overview → no navigate (no duplicate history entry).
  const alreadyThere = name === currentServerRef.current && currentWindowIdRef.current === null;
  if (!alreadyThere) navigate({ to: "/$server", params: { server: name } }); // history PUSH
  // The drawer covers the page on mobile; the overview is the point.
  if (isMobile) setSidebarOpen(false);
}, [navigate, isMobile, setSidebarOpen]);
```

Behavior matrix for the header name button:

| Route / scope | Header clicked | Result |
|---|---|---|
| `/$A/$window` (any scope) | A (current) | push `/$A` |
| `/$A` overview | A (current) | no navigate (mobile: close drawer) |
| `/$A/...` ALL scope | B (other) | push `/$B` — the overview directly, NOT B's resumed tab |
| `/board/$name` (`currentServer === null`, sidebar falls back to all groups) | any X | push `/$X` |
| any, mobile | any | navigate as above AND `setSidebarOpen(false)` |

- History **push**, never `replace` (consistent with 54lp/m1g3 switch posture — ◀ returns to the tab you were on).
- No `search` param is passed (the overview has none; mirrors the m1g3 call exactly).
- The WORKSPACES tile's OTHER-workspace path (resume via `resolveServerLandingWindow`) is untouched.
- Clicking another workspace's header does NOT expand/collapse it; the chevron is the only toggle.

### 4. CUR-scope chevron

In `currentOnly` mode (`sessionsScope === "current" && currentServer !== null && servers.some(...)`) the single rendered group is force-open and cannot visibly collapse. The chevron renders as an `aria-hidden` invisible spacer of the same width (Assumption #5), so:
- there is no dead control (no focusable button whose click does nothing visible);
- the name column stays exactly where it is in ALL scope (no horizontal jump when flipping the CUR/ALL chip);
- consequence: while in CUR scope the persisted `hexokit-panel-sessions-{server}` key can no longer be flipped from the header (today it silently flips with no visible effect). `toggleServerSection` itself is unchanged; ALL scope behaves exactly as today. The `sidebar.md` line "chevron clicks still flow through `toggleServerSection(currentServer)` so the persisted state advances" is updated at hydrate.
- In the `current` fallback-to-all case (board route, stale route param) `currentOnly` is false, so every header has a live chevron.

### 5. Keyboard (Constitution V)

Verified current behavior:
- The header is NOT a treeitem (`index.tsx` ~line 2982 comment; `sidebar.md` § Keyboard Navigation & Tree ARIA — "server collapse/expand remains mouse/Tab-button only for v1"). Arrow keys never land on it: `getVisibleRows()` enumerates `[role="treeitem"]` only, and ArrowLeft on a collapsed session row is a no-op ("the server header is a wrapper").
- Its button is natively `Tab`-focusable inside the `role="tree"` container. `handleTreeKeyDown`'s Enter/Space branch does `const innerButton = target.closest("button"); if (innerButton && innerButton !== anchorRow) break;` — for the header, `anchorRow` (`target.closest('[role="treeitem"]')`) is `null`, so the handler breaks out WITHOUT `preventDefault()` and the button's native Enter/Space click fires.

Specified behavior after the split:
- **Tab** reaches the chevron button (when `collapsible`) and then the name button — both are ordinary inner controls (same posture as the session row's chevron + name buttons; `sidebar.md` § APG caveats).
- **Enter/Space on the name button** → native click → `openServerOverview(server)`.
- **Enter/Space on the chevron button** → native click → `onToggleOpen(server)` (collapse/expand, as today).
- **Arrow keys** — unchanged; the header does not become a treeitem (no change to the exsp decision, the roving `rovingKey` model, or `RowIdentity`).
- Focus on either button opens the fine-pointer server card (unchanged container wiring).

Palette: see § 6.

### 6. Palette parity — gap found (deferred decision)

Constitution V: "every user-facing action reachable via a keyboard shortcut or a UI control MUST also be registered in the command palette." Existing entries:
- `Go: Workspace` (`lib/palette/nav.ts`, id `go-tmux-server`) — opens the CURRENT workspace's overview, terminal mode only.
- `Workspace: Switch to {name}` (`app.tsx` `serverActions`, ids `switch-server-{name}`) — resumes the target's landing tab via `resolveServerLandingWindow`; `(current)` entry is a no-op (m1g3 kept it so).

Gap: "open ANOTHER workspace's overview directly" (the new ALL-scope header behavior) has no palette entry; the closest path is two steps (`Workspace: Switch to B` then `Go: Workspace`). Deferred (Assumption #9). **Default if unclarified**: add one palette action per workspace, `Workspace: Overview {name}` (ids `overview-server-{name}`, unquoted name, same `Noun: Verb` idiom and same server list/order as the `Workspace: Switch to` block in `app.tsx`), whose `onSelect` navigates to `/$server` for that workspace (push), no-op when already on that overview. If added, `keyboard-and-palette.md` § Tmux server-switch palette entries gets a sibling paragraph.

### 7. Tests

**Vitest** (`app/frontend/src/components/sidebar/index.test.tsx`; the file already mocks `useNavigate` as `mockNavigate` and has a mobile `stubMatchMedia` + `hexokit-sidebar-open` harness in the `Sidebar — workspace tile click` describe ~line 4173):

Update existing tests that locate the header by the single toggle's accessible name:
- `getServerGroupHeader(name)` (~line 258) — today `queryByRole("button", { name: /Collapse {name} groups|Expand {name} groups/ })`; callers use it both as "the group is rendered" (scope tests ~lines 303–425 — still valid against the chevron in ALL scope, but in CUR scope the chevron is absent, so these must locate the header via the container `[data-server='{name}']` or the name button) and as "the element containing the name/marker/glyphs" (~lines 2750–2767 — must move to the name button).
- `toggleButton(server)` (~line 2149) — still valid in ALL scope.
- "renders no hover action cluster in the header — the collapse toggle is its only button" (~line 2305) — now two buttons: chevron `(Expand|Collapse) alpha groups` + name `Open alpha overview`; still none of the retired cluster buttons.
- "keeps the header preset chip case-sensitive and exposes it in the toggle's accessible name" (~line 2760) — the suffix moves to the name button: `Open primary overview, agent preset: Codex-Review`; chevron is `Collapse primary groups` with no suffix. Note: this test renders the default scope (CUR when nothing is stored) — check which scope each existing test runs in before rewriting its locator.
- External-name dimming test (~line 2750) — `within(nameButton).getByText("ext")`.

New tests:
- Name click on a tab route → `mockNavigate` called once with `{ to: "/$server", params: { server: "primary" } }`.
- Name click while already on the overview (`currentWindowId: null`) → `mockNavigate` not called.
- ALL scope: another workspace's name click → `{ to: "/$server", params: { server: "alpha" } }` (NOT a `/$server/$window` resume) and the group's `aria-expanded` is unchanged.
- Mobile: name click closes the drawer (`localStorage hexokit-sidebar-open === "false"`), both from a tab and when already on the overview.
- Chevron click still toggles (`aria-expanded` flips, persisted key written) in ALL scope and does not navigate.
- CUR scope: no `(Collapse|Expand) {server} groups` button is rendered for the current group; the name button is present and navigates.
- Card: focusing the name button opens the server card on a fine pointer and does not navigate.

**Playwright e2e** (`app/frontend/tests/e2e/`; candidates: `sessions-scope-toggle.spec.ts` and `multi-server-sidebar.spec.ts` already stand up two tmux servers A/B; `server-panel-grid.spec.ts` holds the m1g3 current-tile test). Each new `test()` carries the JSDoc **Proves:** / **Steps:** block and the file header documents shared setup (Constitution § Test Intent Comments):
- CUR scope, on a tab of A: clicking A's header name lands on `/A` with the Workspace Overview heading; Back returns to the tab; no collapse chevron button is present in the header.
- ALL scope: clicking B's header name lands on `/B` (overview, not B's last tab); clicking B's chevron expands/collapses without navigating.
- Mobile (375×812): header name tap opens the overview and the drawer closes.
- Existing e2e locators stay valid: `multi-server-sidebar.spec.ts` ~line 106 (`[data-server=B] button[aria-label*='Expand']` — ALL-scope chevron) and `row-flyout.spec.ts` ~lines 840/1322/1385 (`/Collapse default groups/` — verify which scope those tests run in; in CUR the chevron is gone, so they must switch to the name button or the container).

### 8. PR evidence

User-visible UI change → Constitution § PR Evidence: a `just demo <name> --before` web-lane recording (desktop 1280×800 + mobile 375×812) showing (a) before: clicking the workspace header name on CUR scope does nothing; (b) after: it opens the overview, and on mobile closes the drawer; plus ALL-scope other-workspace header → overview and the chevron still folding. New demo spec under `app/frontend/tests/demo/` (or extend `workspace-overview-card.demo.ts`). No desktop-shell paths are touched → web lane only.

## Affected Memory

- `run-kit/ui/sidebar`: (modify) § Per-server `ServerGroup`s / § Server-group header tint (Variant D) / § Server-group header card — the header is now two buttons (chevron = collapse/expand with the `Collapse/Expand {server} groups` name; name button = open overview, carrying the preset marker, shield/external glyphs and the `, agent preset:` suffix); the tint/card/rail container is unchanged. § Sessions-pane scope `current` bullet — the chevron is an inert spacer in CUR scope (the "chevron clicks still flow through `toggleServerSection`" sentence changes). § Keyboard Navigation & Tree ARIA — header stays a non-treeitem wrapper; both buttons Tab-reachable, Enter/Space native. New Design Decision: *The workspace header's name opens the overview; the chevron folds* (one job per surface: tiles switch/resume, headers open the overview; rejected alternatives).
- `run-kit/ui/routes-and-shell`: (modify) § URL as Resumable Bookmark item 3 — add the GROUPS header name to the non-switch paths that reach bare `/$server` (and note it opens ANY workspace's overview, not only the current one); amend the m1g3 Design Decision *The current workspace's sidebar tile opens its overview* (its "overview's only pointer entry" premise and the GROUPS-heading rejection now sit beside the header-name entry).
- `run-kit/ui/keyboard-and-palette`: (modify, conditional) § Tmux server-switch palette entries — only if the per-workspace `Workspace: Overview {name}` palette action is added (Assumption #9).

## Impact

- `app/frontend/src/components/sidebar/index.tsx` — `ServerGroupInner` header JSX (~2960–3060), `ServerGroupProps` (+`collapsible`, +`onOpenOverview`), the `<ServerGroup>` render site (~2003), `handleSwitchServer` (~306, current branch delegates to the new shared `openServerOverview`).
- Possibly `app/frontend/src/app.tsx` `serverActions` block (~4844) if the palette gap is closed (Assumption #9).
- Tests: `app/frontend/src/components/sidebar/index.test.tsx` (locator updates + new cases); Playwright e2e under `app/frontend/tests/e2e/` (new cases; verify `row-flyout.spec.ts` / `multi-server-sidebar.spec.ts` / `popover-viewport-fit.spec.ts` header locators); a demo spec under `app/frontend/tests/demo/`.
- No backend, API, route-table, tmux, or settings changes. No new routes (Constitution IV). The sidebar tree's roving model, `RowIdentity`, and `handleTreeKeyDown` are untouched.
- Risk: the memo contract — an unstable `onOpenOverview` identity would re-render every `ServerGroup` on each tab switch; keep it ref-stable. Risk: e2e/vitest tests that click the header container's centre to expand a group would now hit the name button and navigate — grep for header clicks that are not chevron-targeted.

## Open Questions

- Should the palette gain a per-workspace `Workspace: Overview {name}` action so "open another workspace's overview" has palette parity (Constitution V), or is the two-step `Workspace: Switch to` + `Go: Workspace` acceptable?
- On CUR scope, should the chevron be hidden (inert spacer) or shown as a static, non-interactive `▼`?
- Exact accessible name for the name button (`Open {server} overview` vs `Navigate to {server}` to mirror the group row)?

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Split the workspace header into two buttons: the `▼` chevron toggles collapse/expand (keeps `onToggleOpen`, `aria-expanded`, "Collapse/Expand {server} groups"); the name + preset marker + glyphs form a second button that opens the workspace overview | Discussed — user approved ("yes"); mirrors the existing group-row split in `session-row.tsx` | S:95 R:85 A:90 D:90 |
| 2 | Certain | Name click navigates to `/$server` for that workspace with a history push; when already on that workspace's overview (current server AND `currentWindowId === null`) it does not navigate; on mobile it also closes the drawer (`setSidebarOpen(false)`) | Discussed — mirrors the m1g3 tile rule (`handleSwitchServer` current branch) | S:90 R:85 A:90 D:85 |
| 3 | Certain | In ALL scope, another workspace's header name opens THAT workspace's overview directly (not its resumed tab); tiles switch/resume, headers open the overview — recorded as a Design Decision | Discussed — user decision, one job per surface | S:95 R:80 A:90 D:90 |
| 4 | Certain | No new routes, no group overview page; rejected: group overview route, GROUPS label / CUR chip link, whole-header toggle | Discussed — Constitution IV; rejected alternatives listed by the user | S:95 R:90 A:95 D:95 |
| 5 | Confident | On CUR scope (`currentOnly`) the chevron renders as an `aria-hidden` invisible same-width spacer, not a button (no dead control, name column stays aligned); the persisted collapse key can then no longer be flipped from the header while in CUR | Deferred — promptless dispatch. Brief allowed hidden or non-interactive and leaned hidden/non-interactive with alignment kept; hidden avoids a glyph that looks clickable but isn't. One-line reversal | S:60 R:85 A:55 D:45 |
| 6 | Confident | The name button's accessible name is `Open {server} overview` and carries the existing `, agent preset: {preset}` suffix (moved off the chevron, since the marker lives in the name button) | Deferred — promptless dispatch. Wording mirrors the action; `Navigate to {server}` (group-row idiom) is the alternative. Cheap to change; tests key on it | S:55 R:90 A:65 D:50 |
| 7 | Certain | The header container (tint + hover tint swap via `flyout.getReferenceProps`, `data-*`, `aria-current`, card reference/anchor, coarse rail with its click `stopPropagation`) is unchanged, so the hover tint covers the whole row, focus/hover on either button opens the card, and a rail tap never navigates or toggles | Discussed requirement; verified in `index.tsx` header code | S:85 R:85 A:90 D:85 |
| 8 | Confident | Keyboard: the header stays a non-treeitem structural wrapper (exsp decision); both buttons are Tab-reachable and activate natively on Enter/Space (`handleTreeKeyDown` breaks out for inner buttons since `anchorRow` is null); arrow-key behavior and `RowIdentity` are unchanged | Verified in code (`handleTreeKeyDown` Enter/Space branch, `getVisibleRows` reads treeitems only) and `sidebar.md` § Keyboard Navigation & Tree ARIA | S:70 R:80 A:85 D:75 |
| 9 | Tentative | Palette parity gap: no palette action opens a NON-current workspace's overview directly. Default if unclarified: add one `Workspace: Overview {name}` action per workspace (ids `overview-server-{name}`) beside the `Workspace: Switch to` block, navigating to `/$server` (push; no-op when already there) | Deferred — promptless dispatch. Constitution V requires palette registration of every UI-control action; the brief said no new palette semantics unless a gap is found, and this is one. Alternative: accept the two-step `Switch to` + `Go: Workspace` path | S:35 R:80 A:40 D:30 |
| 10 | Confident | One shared `openServerOverview(name)` callback in `Sidebar` serves both the m1g3 current-tile branch and the header name; it reads `currentServer`/`currentWindowId` via refs so its identity is stable and the `ServerGroup` memo contract holds | Code-quality anti-pattern (no duplicated logic) + `sidebar.md` § Render Performance memo contract | S:60 R:90 A:75 D:65 |
| 11 | Confident | On the board route (`currentServer === null`, all groups shown), a header name click navigates to that workspace's overview (never a no-op), leaving the board | Follows from the rule (no current server → never "already there"); consistent with tile clicks navigating away from the board | S:50 R:85 A:70 D:65 |
| 12 | Certain | Tests: update vitest locators that key on the single toggle (`getServerGroupHeader`, the "only button" test, the preset accessible-name test, the external-name test) and add vitest + Playwright e2e cases (Proves/Steps JSDoc); PR evidence via `just demo <name> --before`, desktop + mobile, web lane only | code-quality.md, Constitution § Test Intent Comments / § PR Evidence; no desktop-shell paths touched | S:90 R:85 A:95 D:90 |
| 13 | Confident | Change type is `fix` (the dead click on CUR scope), not `feat` | Brief named `fix` first ("or feat if your type step decides"); the user-reported symptom is a broken interaction | S:70 R:95 A:70 D:60 |
| 14 | Confident | Header layout at rest is visually unchanged on fine pointers (glyph keeps its `pl-2` inset); the chevron button gets a hit-area floor (header min-height plus a minimum width, coarse floor larger) with exact widths decided in apply | Deferred — promptless dispatch. Mirrors the session-row chevron's width-floor reasoning; no visual change requested | S:45 R:90 A:60 D:50 |

14 assumptions (6 certain, 7 confident, 1 tentative, 0 unresolved).
