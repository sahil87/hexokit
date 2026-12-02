# Intake: Workspace Overview Card and Current-Tile Navigation

**Change**: 261202-m1g3-workspace-overview-card-and-tile-nav
**Created**: 2026-12-02

## Origin

Conversational. The user shared a screenshot of the Workspace overview (`/$server`) and the discussion produced two linked fixes, dispatched promptlessly (`promptless-defer`) as a synthesized description:

> Two related fixes to the Workspace overview page (`/$server`, rendered by `SessionTiles` in `app/frontend/src/components/session-tiles/session-tiles.tsx`, mounted from `app/frontend/src/app.tsx` ~line 6250):
>
> 1. **Card fix** — the overview needs a visible boundary against the sidebar. On the Workspace overview there is no visible distinction between where the left sidebar ends and the page begins. Decision: the server overview ALWAYS renders inside the floating-card family (`rounded-md border rk-card-border bg-bg-primary`), matching terminal tiles, so the 6px stage gap and the sidebar edge read the same on every Shell route. Keep the existing fixedWidth 900px column behavior intact. Scope only the `/$server` (no-window) view; do not change terminal-route or board rendering.
>
> 2. **Navigation** — clicking the current workspace's tile opens its overview. Decision (user chose option 1): clicking the sidebar workspace tile of the workspace you are ALREADY IN navigates to that workspace's overview (`/$server`, history push). Clicking a DIFFERENT workspace's tile keeps today's resume-last-tab behavior unchanged.

A follow-up requirement arrived from the coordinator mid-intake: **the card fix must look good in BOTH dark and light themes** — the card's boundary against the `bg-bg-chrome` ground must be clearly visible on both theme categories (verified against a few real palettes), and PR evidence must include screenshots in both dark and light themes, desktop + mobile.

Key decisions from the discussion:
- Navigation option 1 chosen (current-tile click → overview).
- Rejected: making the sidebar `GROUPS` heading / `CUR` chip a link to the overview (option 2, not now); un-hiding / un-collapsing the top-bar Workspace crumb (option 3); a route-level redirect (already rejected in 260818-54lp because it deletes the overview).

## Why

**Problem 1 — no boundary on the overview.** The flush-stage design (`docs/memory/run-kit/ui/visual-design.md` § Design Decisions → *Two-family chrome vocabulary* and *Flush stage: the ground is the chrome*) makes the desktop sidebar a FLAT column of the `bg-bg-chrome` ground — no border, no radius. The sidebar's right edge is therefore only visible against a *floating content card*. Terminal routes (`/$server/$window`) render `SurfaceLayout` tiles, each an absolutely positioned `rounded-md border rk-card-border` card (`components/surface-layout.tsx` ~line 3256), so the 6px gap reads. The `/$server` overview instead renders `SessionTiles` directly on the chrome ground: the content wrapper in `app.tsx` (~line 5966) only applies the card classes when `fixedWidth` is on:

```tsx
<div
  className={`relative flex-1 min-h-0 flex flex-col ${fixedWidth ? "rounded-md border rk-card-border bg-bg-primary overflow-hidden" : ""}`}
  style={{ viewTransitionName: "terminal-surface", ...(fixedWidth ? { maxWidth: 900, width: "100%", marginInline: "auto" } : {}) }}
  ...
>
```

With `fixedWidth` off, the overview's background is the chrome ground itself, so sidebar and page are one undifferentiated gray surface — exactly the user's screenshot. Consequence if unfixed: the overview is the one Shell route where the two-family vocabulary breaks (content sitting on the frame material), and the page has no visible start.

**Problem 2 — no reliable way back to the overview.** Today's entry points to `/$server`:
- the top-bar Workspace crumb (`components/top-bar.tsx` ~1667) — terminal route only, hidden below `md`, folds into `… ▾` under width pressure;
- the palette `Go: Workspace` (`lib/palette/nav.ts` ~line 58, id `go-tmux-server`) — terminal mode only;
- incidental redirects (kill tab, move tab to group, workspace create).

Clicking a workspace tile — the sidebar WORKSPACES tile (`components/sidebar/index.tsx` `handleSwitchServer` ~line 301), the palette `Workspace: Switch to {name}` (`app.tsx` `handleSwitchServer` ~line 3487), and the Host-page tile (`host-overview-page.tsx` ~line 97) — deliberately resumes the last-viewed tab via `resolveServerLandingWindow` (decision 260818-54lp; `docs/memory/run-kit/ui/routes-and-shell.md` line 70 and § Design Decisions → *Switch window resolution is scoped to the switch entry points*). The sidebar handler does this even for the ALREADY-CURRENT workspace's tile, so clicking "the workspace I'm in" re-resolves to (usually) the tab you're already on — effectively a no-op. The most natural pointer gesture ("click my workspace") does nothing useful.

**Why this approach.** The card fix reuses the existing floating-card family (no new token, no new surface). The navigation fix gives the already-current tile a meaning without touching the 54lp resume contract for real switches (different workspace) — the resume decision's rationale ("the window I was on") only applies when you are *leaving* a workspace. A route-level redirect was rejected in 54lp because it deletes the overview; un-hiding the crumb and linking the GROUPS heading were weighed and not chosen.

## What Changes

### 1. `/$server` overview always renders as a floating card (desktop)

File: `app/frontend/src/app.tsx`, the content-surface wrapper `<div>` at ~line 5966 (inside `<main style={{ gridArea: "content" }}>`).

Today the card classes are gated on `fixedWidth` only. Change the gate so the card family applies when `fixedWidth` is on (unchanged) **OR** when the view is the server overview — i.e. no `windowParam` (the `/$server` route), on desktop. Sketch:

```tsx
// `/$server` (no window) is a content surface like a terminal tile: it floats
// as a card on the stage ground so the flat sidebar's edge reads against it.
const overviewCard = !windowParam && !isMobile;
const cardSurface = fixedWidth || overviewCard;

<div
  className={`relative flex-1 min-h-0 flex flex-col ${cardSurface ? "rounded-md border rk-card-border bg-bg-primary overflow-hidden" : ""}`}
  style={{
    viewTransitionName: "terminal-surface",
    ...(fixedWidth ? { maxWidth: 900, width: "100%", marginInline: "auto" } : {}),
  }}
  ...
>
```

Exact classes: `rounded-md border rk-card-border bg-bg-primary overflow-hidden` — the same string the fixedWidth column already uses and the same family as `SurfaceLayout` tiles (`absolute border rounded-md rk-card-border`) and board panes.

Constraints:
- **fixedWidth behavior unchanged** — the 900px centered column (`maxWidth: 900`, `marginInline: auto`) still applies only under `fixedWidth`; on the overview with fixedWidth on, the result is identical to today.
- **Scope = `/$server` only.** Terminal routes (`windowParam` set) keep today's rendering (the wrapper stays un-carded; `SurfaceLayout` tiles are the cards). Board route (`/board/$name`, `BoardPage`) is not touched.
- **Mobile.** Mobile has no stage (`components/shell/shell.tsx` ~line 262: single column, no `bg-bg-chrome` padding) and mobile terminal tiles are not cards (`surface-layout.tsx` `mobile ? " flex-1"` — no border/radius). Matching terminal tiles means the overview card is **desktop-only**; mobile rendering stays as today. (See Assumptions #5.)
- The overview's existing internal padding (`session-tiles.tsx` line 92: `px-4 sm:px-6 pt-4 sm:pt-6 pb-4 sm:pb-6`) stays; `overflow-hidden` on the card is fine because `SessionTiles` owns its own `overflow-y-auto` scroll area.
- The wrapper also hosts the non-terminal console tab bodies (`WatchedTasks`, `OperatorActivity`, `CronConsole` — gated by `quakeTab`) and the operator page header; the card gate keys on the route (`!windowParam`), so whatever renders on `/$server` gets the card, and terminal-route rendering of those tabs is unchanged. Verify those tab bodies render correctly inside the card if they can appear on `/$server`.
- Update the comment above `<main>` (~line 5950) that says the fixedWidth card "is also what frames the server route's SessionTiles column" — the server route is now always framed.

### 2. Dark AND light theme legibility of the card boundary (explicit requirement)

The overview card's boundary against the sidebar/stage — card `bg-bg-primary` + `rk-card-border` (55% dimmed border, `globals.css` ~line 2993) against the `bg-bg-chrome` ground — MUST be clearly visible in **both dark and light themes**.

Context the plan must account for: `visual-design.md` § *OKLCH ΔL derivation with partial chroma* derives chrome as `oklch(L ± 0.045, C × 0.6, h)` of the background, with a dark-palette floor `CHROME_MIN_L = 0.16`; the sidebar-material study (`docs/wiki/sidebar-material-studies.html`) recorded that the *old* stage ground's ΔL was ~0.005 on dark (perceptually nothing). The current ΔL 0.045 step plus the card border is what terminal tiles already rely on, so the overview card should inherit the same legibility — but this MUST be verified, not assumed:
- Verify on at least a few real palettes from each theme category (e.g. a near-black dark theme such as ayu-dark/#000-background, a mid-dark tinted one such as Tokyo Night or Nord, and the default light + one tinted light such as Solarized Light) that the card edge is clearly distinguishable from the sidebar/ground.
- If a palette fails visibly, the fix is in the shared card family (it would equally affect terminal tiles) — flag it rather than introducing an overview-only treatment.

### 3. Clicking the current workspace's sidebar tile opens its overview

File: `app/frontend/src/components/sidebar/index.tsx`, `handleSwitchServer` (~line 301), which `ServerPanel` calls via `onSwitchServer(name)` from each tile's `onClick` (`server-panel.tsx` ~line 189).

New branch at the top of the handler:

```tsx
const handleSwitchServer = useCallback(
  (name: string) => {
    // The tile of the workspace you are already in opens its overview;
    // a different workspace resumes its last-viewed tab (resolveServerLandingWindow).
    if (name === currentServer) {
      navigate({ to: "/$server", params: { server: name } });
      return;
    }
    // ...existing resolveServerLandingWindow path, unchanged...
  },
  [navigate, sessionsByServer, ctx.sessionOrderByServer, currentServer],
);
```

- History **push** (no `replace`) — consistent with the 54lp switch posture, so ◀ returns to the tab you were on.
- `currentServer` is the existing `Sidebar` prop (~line 151/225), derived from the route param. On the board route `currentServer === null`, so no tile is "current" and every tile click keeps the resume path.
- When already ON `/$server` (no window) for that workspace, clicking the current tile should not push a duplicate history entry for the identical location (see Assumptions #9).
- A DIFFERENT workspace's tile: behavior byte-identical to today (remembered window → derived fallback → bare `/$server`).
- Keyboard: the tile's existing keyboard activation (it is a `role=option` in the grid) goes through the same `onClick`/`onSwitchServer`, so it inherits the branch.

### 4. Other switch entry points — scope check

- **Host-page WORKSPACES tile** (`host-overview-page.tsx`): on `/` there is no current server (`currentServer` is null), so the "already-current" case cannot arise — unchanged.
- **Palette `Workspace: Switch to {name}`** (`app.tsx` ~line 4844): lists ALL servers including the current one, labelled `Workspace: Switch to {name} (current)`; selecting the current entry is a no-op today (`if (name !== server)` guard in `app.tsx` `handleSwitchServer` ~line 3489). Whether the `(current)` entry should mirror the sidebar and open the overview is an open decision (Assumptions #7). Keyboard reach to the overview already exists via `Go: Workspace` on terminal routes (Constitution V).
- **Palette `Go: Workspace`** (`lib/palette/nav.ts`): terminal mode only — already the keyboard path for this action; no new palette semantics required (the sidebar tile click is a mouse path for an action that already has a palette entry).

### 5. Tests

- **Vitest unit** (`app/frontend/src/components/sidebar/server-panel.test.tsx` or `index.test.tsx` / `index.core.test.tsx` — whichever already mounts `Sidebar` with a router/navigate mock): clicking the tile whose name equals `currentServer` navigates to `{ to: "/$server", params: { server } }`; clicking a different tile still calls `resolveServerLandingWindow` and navigates to `/$server/$window` (or `/$server` when nothing resolves).
- **Vitest unit** (app shell): the overview wrapper carries the card classes on `/$server` (desktop) and not on a terminal route — only if an existing `app.tsx` render test harness makes this cheap; otherwise covered by e2e.
- **Playwright e2e** (`app/frontend/tests/e2e/`, new spec or extend an existing server-panel / navigation spec): on a terminal route, click the current workspace's sidebar tile → URL becomes `/$server`, the "Workspace Overview" heading renders; Back returns to the tab. Click a different workspace tile → resumes its last tab (where the rig allows a second server). Optionally assert the overview wrapper has the `rk-card-border` class on desktop. Every new `test()` carries the JSDoc **Proves:** / **Steps:** block (Constitution § Test Intent Comments).

### 6. PR evidence (for the plan / ship stage)

User-visible UI change → Constitution § PR Evidence applies: `just demo <name> --before` recordings on desktop (1280×800) and mobile (375×812) of (a) the overview card on `/$server` and (b) current-tile click → overview. Per the added requirement, **before/after screenshots in BOTH dark and light themes, desktop + mobile**, showing the sidebar/card boundary. Not a desktop-shell change (no `app/desktop/src/`, no shell-only paths) → web lane only.

## Affected Memory

- `run-kit/ui/routes-and-shell`: (modify) § URL as Resumable Bookmark item 3 (server-switch window resolution) — the sidebar tile of the ALREADY-CURRENT workspace navigates to bare `/$server` (push) instead of resolving a landing window; add it to the list of non-switch paths that reach the overview. Add/extend a Design Decision next to *Switch window resolution is scoped to the switch entry points* recording the current-tile → overview rule and the rejected alternatives (GROUPS-heading/CUR-chip link, un-hiding the top-bar crumb, route redirect). Record the palette `(current)` entry outcome.
- `run-kit/ui/visual-design`: (modify) § Two-family chrome vocabulary + the gap-seam row (~line 100) — the server route's content is ALWAYS a floating card on desktop (not only the 900px `fixedWidth` column); note the dark/light legibility verification.
- `run-kit/ui/sidebar`: (modify) the `ServerPanel` / server-tile description — tile click semantics: current workspace → overview, other workspace → resume last tab.
- `run-kit/ui/keyboard-and-palette`: (modify, conditional) the *Tmux server-switch palette entries* paragraph — only if the `(current)` palette entry's behavior changes (Assumptions #7).

## Impact

- `app/frontend/src/app.tsx` — content wrapper class gate (~5966) + comment (~5950); possibly `handleSwitchServer` (~3487) if the palette `(current)` entry changes.
- `app/frontend/src/components/sidebar/index.tsx` — `handleSwitchServer` current-server branch (~301).
- Tests: sidebar vitest (`components/sidebar/*.test.tsx`), new/extended Playwright e2e spec in `app/frontend/tests/e2e/`; a `just demo` spec under `app/frontend/tests/demo/` for evidence.
- No backend, API, routing-table, or settings changes. No new routes or surfaces (Constitution IV). No new palette actions required (Constitution V already covered by `Go: Workspace`).
- Risk: `overflow-hidden` + rounded card on the overview could clip the WATCHED footer zone or console tab bodies if they render there — verify in apply. The view-transition name on the wrapper is unchanged.

## Open Questions

- Should the palette `Workspace: Switch to {name} (current)` entry also open the overview (mirroring the sidebar), or stay a no-op?
- On mobile, should the overview stay flat (matching mobile terminal tiles, which are not cards) or also gain a card edge?
- When already on `/$server` for the current workspace, should a current-tile click be a strict no-op (no history entry) — or is a duplicate push acceptable?

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | The `/$server` overview renders inside the floating-card family `rounded-md border rk-card-border bg-bg-primary overflow-hidden` | Discussed — user decision; reuses the exact class string of the fixedWidth column and terminal tiles | S:95 R:90 A:90 D:90 |
| 2 | Certain | fixedWidth 900px column behavior stays byte-identical; terminal-route and board rendering untouched | Discussed — explicit scope constraint | S:95 R:90 A:90 D:95 |
| 3 | Certain | Clicking the sidebar tile of the ALREADY-CURRENT workspace navigates to `/$server` with a history push; a different workspace's tile keeps the 54lp resume-last-tab path unchanged | Discussed — user chose option 1; push matches the 54lp switch posture | S:95 R:85 A:90 D:90 |
| 4 | Certain | Rejected: GROUPS heading / CUR chip as overview link, un-hiding the top-bar crumb, route-level redirect | Discussed — options 2/3 not chosen; redirect rejected in 260818-54lp | S:95 R:85 A:95 D:95 |
| 5 | Confident | Overview card is desktop-only (gated `!isMobile`); mobile stays flat | Mobile Shell has no stage ground and mobile terminal tiles are not cards (`surface-layout.tsx` `mobile ? " flex-1"`), so "matching terminal tiles" implies desktop-only | S:60 R:85 A:70 D:60 |
| 6 | Certain | Host-page WORKSPACES tile is unchanged | On `/` `currentServer` is null, so the already-current case cannot occur | S:85 R:90 A:95 D:90 |
| 7 | Tentative | Whether the palette `Workspace: Switch to {name} (current)` entry should also navigate to `/$server` (today a no-op via the `name !== server` guard) | Deferred — promptless dispatch. Palette lists the current server with a `(current)` suffix; `Go: Workspace` already covers keyboard reach on terminal routes, and the brief says not to invent palette semantics beyond need. Graded Tentative by composite (a one-line, easily reversed choice); default if unclarified: leave the `(current)` entry a no-op | S:30 R:80 A:25 D:30 |
| 8 | Certain | Card boundary must be clearly visible in BOTH dark and light themes, verified against several real palettes per category; PR evidence includes dark + light screenshots on desktop + mobile | Coordinator-relayed user requirement | S:90 R:80 A:85 D:85 |
| 9 | Confident | Clicking the current tile while already on that workspace's `/$server` overview pushes no duplicate history entry (no-op when the location is identical) | Avoids a dead Back step; TanStack same-location navigate semantics to be confirmed in apply | S:40 R:85 A:55 D:50 |
| 10 | Confident | Card gate keys on the route (`!windowParam`), so console tab bodies / WATCHED footer rendering on `/$server` sit inside the card; verify no clipping | Wrapper hosts those bodies; route-keyed gate is the simplest correct scope | S:55 R:80 A:65 D:65 |
| 11 | Confident | If a palette shows an illegible card edge, the fix belongs in the shared card family, not an overview-only treatment | Two-family vocabulary: one rule for all cards; terminal tiles would share the defect | S:55 R:70 A:70 D:65 |
| 12 | Certain | Tests: vitest for the sidebar current-tile branch + Playwright e2e for current-tile → overview with Proves/Steps JSDoc; PR needs `just demo --before` desktop + mobile, web lane only | code-quality.md + Constitution § Test Intent Comments / § PR Evidence; no desktop-shell paths touched | S:90 R:85 A:95 D:90 |
| 13 | Confident | No new palette action is added; sidebar keyboard activation of the tile inherits the branch via the same `onSwitchServer` | Constitution V satisfied by existing `Go: Workspace`; brief says not to invent palette semantics | S:70 R:85 A:75 D:70 |

13 assumptions (7 certain, 5 confident, 1 tentative, 0 unresolved).
