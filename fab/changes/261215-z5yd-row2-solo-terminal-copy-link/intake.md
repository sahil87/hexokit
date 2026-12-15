# Intake: Show Copy Tab Link Icon in Row 2 on Solo Desktop Terminal Tabs

**Change**: 261215-z5yd-row2-solo-terminal-copy-link
**Created**: 2026-12-15

## Origin

User reported via screenshot (`.uploads/261215122038-image.png`) that on a solo desktop terminal tab under the permanent two-row desktop chrome, there is no visible Copy tab link icon in either Row 1 or Row 2:

> There's no link icon here: `/home/sahil/code/sahil87/hexokit.worktrees/scarlet-grouse/.uploads/261215122038-image.png`
> recommended?
> go ahead

Settled decision: render `CopyLinkButton` (`variant="verb"`, matching `PopOutButton` / `tile-header-copy-link`) in Row 2's right-side `paneActions` cluster between `PaneSegment` (`[|] [=] [x]`) and `PopOutButton` (`[↗]`) on solo desktop terminal tabs (`singleTerminal`), while keeping `Copy tab link` in the Row 1 `⋮` overflow menu as well.

## Why

1. **Pain point**: Commit `45457c513` (permanent two-row desktop chrome) set `menuOnly: showAgentTab` on `copy-link` in `app/frontend/src/components/top-bar.tsx:1317`, hiding the top-bar Copy-Link button inside the `⋮` overflow menu on desktop terminal tabs. Meanwhile, `app/frontend/src/components/surface-layout.tsx:3803` only renders `tile-header-copy-link` when `arity > 1 || leafHome !== windowId`, assuming the top bar owns solo home tabs. As a result, a solo desktop terminal tab has no visible one-click Copy Link icon anywhere in the chrome.
2. **Why Row 2 beside `PopOutButton`**: On split tabs (`arity > 1`), each tile header already places its Copy-Link verb button in its right-side action cluster beside PopOut. On a solo terminal tab (`singleTerminal`), Row 2 is the promoted tile header (`18% · 95 t/s | [|] [=] [x] [↗]`). Placing `CopyLinkButton` between `PaneSegment` and `PopOutButton` establishes exact visual parity between solo and split tabs, avoids duplicating the button in split views, keeps Row 1 uncluttered, and leaves non-tty solo tabs (`showAgentTab === false`) using Row 1's `top-bar-copy-link` unchanged.

## What Changes

### 1. Export `CopyLinkButton` with `variant?: "icon" | "verb"` (`app/frontend/src/components/top-bar.tsx`)
- Export `CopyLinkButton` from `app/frontend/src/components/top-bar.tsx` with an optional `variant?: "icon" | "verb"` prop (default `"icon"`).
- When `variant === "icon"` (default — Row 1 top bar): keep existing `controlClass({ variant: "icon", pressed: copied })`.
- When `variant === "verb"` (Row 2 solo terminal action cluster): use `${VERB_BUTTON_CLASS} ${copied ? "text-accent-green" : "hover:text-text-primary"}` (matching `PopOutButton` in `pane-segment.tsx` and `tile-header-copy-link` in `surface-layout.tsx`).
- Keep `data-testid={probe ? undefined : "top-bar-copy-link"}`, `aria-label="Copy tab link"`, `LinkGlyph` / `CheckGlyph` 1500 ms confirmation, `Copied <url>` toast, and `menuOnly: showAgentTab` on Row 1's `copy-link` registry entry so `Copy tab link` remains available in the `⋮` overflow menu.

### 2. Mount `CopyLinkButton` in Row 2 `paneActions` on Solo Desktop Terminal Tabs (`app/frontend/src/app.tsx`)
- Inside `topBarSlot` in `app/frontend/src/app.tsx`, when `singleTerminal` is true, render `<CopyLinkButton server={server} windowId={currentWindow.windowId} variant="verb" />` between `<PaneSegment inToolbar ... />` and `<PopOutButton ... />`.
- When `splitActive` (`arity >= 2`), `paneActions` remains `undefined` so there is zero duplication with per-tile `tile-header-copy-link`.

### 3. Tests & Demo Verification (`app/frontend/src/components/top-bar.test.tsx`, `app/frontend/tests/e2e/canonical-tab-links.spec.ts`, `app/frontend/tests/demo/canonical-tab-links.demo.ts`)
- Add unit test coverage in `app/frontend/src/components/top-bar.test.tsx` for `CopyLinkButton` with `variant="verb"` (geometry, copy behavior, checkmark feedback, fallback on cleared `canonicalUrl`).
- Update/add Playwright e2e test coverage in `app/frontend/tests/e2e/canonical-tab-links.spec.ts` (with Constitution-compliant JSDoc intent comments) asserting that `[data-testid="top-bar-copy-link"]` is directly visible in Row 2 on a solo desktop terminal tab, copies live canonical URL and falls back to `window.location.origin`, and remains absent from Row 2 in split mode where per-tile `tile-header-copy-link` owns it, while `Copy tab link` in `More controls` also continues to work.
- Verify `app/frontend/tests/demo/canonical-tab-links.demo.ts` runs cleanly on `--before` and `after` (note: line 134 already clicks `top-bar-copy-link` on desktop — verify `--before` guard if needed so `just demo canonical-tab-links --before` produces clean Before/After desktop + mobile evidence).

## Affected Memory

- `hexokit/ui/top-bar`: (modify) Document that under two-row desktop chrome (`showAgentTab`), solo terminal tabs render `CopyLinkButton` (`variant="verb"`, `data-testid="top-bar-copy-link"`) in Row 2's `paneActions` cluster between `PaneSegment` and `PopOutButton`, while Row 1 keeps `copy-link` `menuOnly: showAgentTab` (so `Copy tab link` stays in `⋮`) and split tabs delegate copy-link to per-tile headers (`tile-header-copy-link`).

## Impact

- `app/frontend/src/components/top-bar.tsx`, `app/frontend/src/components/top-bar.test.tsx`
- `app/frontend/src/app.tsx`
- `app/frontend/tests/e2e/canonical-tab-links.spec.ts`
- `app/frontend/tests/demo/canonical-tab-links.demo.ts`
- `docs/memory/hexokit/ui/top-bar.md`

## Open Questions

None.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Place `CopyLinkButton` (`variant="verb"`) in Row 2's right-side `paneActions` between `PaneSegment` and `PopOutButton` on solo desktop terminal tabs (`singleTerminal`) | Discussed — user approved Option 1 recommendation ("go ahead") | S:95 R:95 A:95 D:95 |
| 2 | Certain | Keep `Copy tab link` in Row 1's `⋮` overflow menu (`menuOnly: showAgentTab`) and leave split views using per-tile `tile-header-copy-link` with zero duplication | Discussed — explicitly confirmed in recommendation ("keeping Copy tab link in ⋮ as well") | S:95 R:95 A:95 D:95 |
| 3 | Confident | Reuse `data-testid="top-bar-copy-link"` on the Row 2 `CopyLinkButton` | Only one `CopyLinkButton` ever renders visibly at a time (Row 1 when `!showAgentTab`, Row 2 when `singleTerminal`), matching existing demo selector `canonical-tab-links.demo.ts:134` | S:90 R:95 A:95 D:90 |

3 assumptions (2 certain, 1 confident, 0 tentative, 0 unresolved).
