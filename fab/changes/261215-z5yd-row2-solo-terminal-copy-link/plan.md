# Plan: Show Copy Tab Link Icon in Row 2 on Solo Desktop Terminal Tabs

**Change**: 261215-z5yd-row2-solo-terminal-copy-link
**Intake**: `intake.md`

## Requirements

### UI: Top Bar & Row 2 Solo Terminal Copy-Link

#### R1: Exported `CopyLinkButton` with `variant="verb"` Styling
`CopyLinkButton` (`app/frontend/src/components/top-bar.tsx`) MUST be exported and accept an optional `variant?: "icon" | "verb"` prop defaulting to `"icon"`. When `variant === "icon"`, it SHALL retain `controlClass({ variant: "icon", pressed: copied })`. When `variant === "verb"`, it SHALL use `${VERB_BUTTON_CLASS} ${copied ? "text-accent-green" : "hover:text-text-primary"}` (matching `PopOutButton` in `pane-segment.tsx` and `tile-header-copy-link` in `surface-layout.tsx`). Both variants MUST preserve `data-testid={probe ? undefined : "top-bar-copy-link"}`, `aria-label="Copy tab link"`, `LinkGlyph`/`CheckGlyph` 1500 ms confirmation, `Copied <url>` toast, and live `useTabLinkContext()` canonical URL resolution with `window.location.origin` fallback.

- **GIVEN** `<CopyLinkButton server="runkit" windowId="@0" variant="verb" />` rendered with live `canonicalUrl`
- **WHEN** the user clicks `[data-testid="top-bar-copy-link"]`
- **THEN** it uses `VERB_BUTTON_CLASS` (`h-[24px] w-[24px]`), copies `https://hk-loom2.tail1234.ts.net/runkit/0`, swaps to `[data-icon="copy-link-check"]` with `text-accent-green`, and shows a `Copied …` toast.

#### R2: Row 2 `paneActions` Placement on Solo Desktop Terminal Tabs
In `app/frontend/src/app.tsx`, `topBarSlot.terminalToolbar.paneActions` (which renders only when `singleTerminal` is true) MUST mount `<CopyLinkButton server={server} windowId={currentWindow.windowId} variant="verb" />` between `<PaneSegment inToolbar ... />` and `<PopOutButton ... />`. Row 1's `copy-link` registry entry MUST keep `menuOnly: showAgentTab` so `Copy tab link` remains available in the `⋮` overflow menu on desktop terminal tabs while never duplicating the button in Row 1, and split tabs (`splitActive`, `arity >= 2`) MUST continue omitting `paneActions` so per-tile `tile-header-copy-link` owns split-view copying without duplication.

- **GIVEN** a desktop browser/shell on a solo terminal tab (`showAgentTab === true`, `singleTerminal === true`)
- **WHEN** Row 2 renders
- **THEN** `[data-testid="top-bar-copy-link"]` is visible in Row 2's right-side action cluster between `[data-testid="pane-segment"]` and `Pop out Terminal`
- **AND** `Copy tab link` also remains reachable in `More controls` (`⋮`) under **Tab**
- **AND** when split into ≥2 tiles (`splitActive === true`), `[data-testid="top-bar-copy-link"]` is not rendered in Row 2 and each tile header renders its own `[data-testid="tile-header-copy-link"]`.

#### R3: Unit and E2E Verification
Unit tests in `app/frontend/src/components/top-bar.test.tsx` and Playwright e2e tests in `app/frontend/tests/e2e/canonical-tab-links.spec.ts` (carrying Constitution-compliant JSDoc intent comments) MUST verify Row 2 solo-terminal visibility, live canonical URL copy + `event: tailscale` fallback, overflow-menu availability, and zero duplication in split mode.

- **GIVEN** `just test-frontend` and `just test-e2e "canonical-tab-links"` run
- **WHEN** the suites execute
- **THEN** all unit and e2e assertions pass cleanly.

### Design Decisions

#### Mount `CopyLinkButton` (`variant="verb"`) in Row 2 `paneActions` between `PaneSegment` and `PopOutButton`
**Decision**: Export `CopyLinkButton` from `top-bar.tsx` with `variant?: "icon" | "verb"` and render `<CopyLinkButton variant="verb" />` inside `app.tsx`'s `singleTerminal` `paneActions` between `PaneSegment` and `PopOutButton`, keeping Row 1's `copy-link` entry `menuOnly: showAgentTab`.
**Why**: Under two-row desktop chrome, Row 2 is the promoted tile header for solo terminal tabs (`arity === 1`), while split tabs (`arity >= 2`) render per-tile `tile-header-copy-link` buttons beside PopOut in each tile header. Placing `[🔗]` beside `[↗]` in Row 2 gives exact solo/split symmetry, zero duplication across all layout arities, and keeps Row 1 uncluttered.
**Rejected**: Removing `menuOnly: showAgentTab` on Row 1 (crowds Row 1's workspace strip and duplicates the home tile's copy-link button in split mode) or placing the icon next to the click-to-rename tab title (breaks the metadata row rhythm).
*Introduced by*: 261215-z5yd-row2-solo-terminal-copy-link

## Tasks

### Phase 1: Core Implementation

- [x] T001 Export `CopyLinkButton` with `variant?: "icon" | "verb"` (using `VERB_BUTTON_CLASS` from `pane-segment.tsx` when `variant === "verb"`) in `app/frontend/src/components/top-bar.tsx` and mount `<CopyLinkButton server={server} windowId={currentWindow.windowId} variant="verb" />` between `<PaneSegment />` and `<PopOutButton />` in `singleTerminal` `paneActions` in `app/frontend/src/app.tsx` <!-- R1 -->

### Phase 2: Tests & Verification

- [x] T002 Add unit test coverage for `CopyLinkButton` `variant="verb"` in `app/frontend/src/components/top-bar.test.tsx` and update Playwright e2e coverage (with Constitution-compliant JSDoc intent comments) in `app/frontend/tests/e2e/canonical-tab-links.spec.ts` covering Row 2 solo-terminal visibility, live copy + tailscale-clear fallback, overflow menu item, and split-mode non-duplication <!-- R3 -->
- [x] T003 Run frontend typecheck, `just test-frontend`, `just test-e2e "canonical-tab-links"`, `just test-e2e "minimal-ui"`, and `just build` to confirm all gates pass cleanly <!-- R2 -->

## Acceptance

### Functional Completeness

- [x] A-001 R1: `CopyLinkButton` is exported from `app/frontend/src/components/top-bar.tsx` with `variant?: "icon" | "verb"` using `VERB_BUTTON_CLASS` when `"verb"` and retaining existing `icon` variant styling when `"icon"` or omitted — verified at `app/frontend/src/components/top-bar.tsx:3099-3156`
- [x] A-002 R2: On solo desktop terminal tabs (`singleTerminal`), `app/frontend/src/app.tsx` renders `CopyLinkButton` (`variant="verb"`, `data-testid="top-bar-copy-link"`) in Row 2 `paneActions` between `PaneSegment` and `PopOutButton` — verified at `app/frontend/src/app.tsx:6705-6716`
- [x] A-003 R2: `Copy tab link` remains available in Row 1's `More controls` (`⋮`) overflow menu under **Tab**, and split views (`arity >= 2`) render no Row 2 copy-link button (per-tile `tile-header-copy-link` handles split tiles) — verified at `top-bar.tsx:1324-1336`, `app.tsx:6696-6716`, and `canonical-tab-links.spec.ts:190-217,454-496`

### Scenario Coverage

- [x] A-004 R3: Unit tests in `app/frontend/src/components/top-bar.test.tsx` verify `CopyLinkButton` `variant="verb"` geometry, canonical URL copy, checkmark confirmation, and `window.location.origin` fallback — verified at `app/frontend/src/components/top-bar.test.tsx:3211-3279`
- [x] A-005 R3: Playwright e2e tests in `app/frontend/tests/e2e/canonical-tab-links.spec.ts` verify solo desktop Row 2 `top-bar-copy-link` visibility, live canonical copy + fallback, overflow menu item, and split-view absence of Row 2 duplicate — verified at `app/frontend/tests/e2e/canonical-tab-links.spec.ts:140-217,454-496`

### Code Quality

- [x] A-006 Pattern consistency: Reuses `CopyLinkButton` and `VERB_BUTTON_CLASS` without duplicating clipboard/toast/canonical-URL logic; Playwright `test()` blocks carry Constitution-compliant JSDoc intent comments — verified across all touched files
- [x] A-007 Verification gates: `npx tsc --noEmit`, `just test-frontend`, `just test-e2e "canonical-tab-links"`, `just test-e2e "minimal-ui"`, and `just build` pass cleanly — verified (`tsc` clean; 338/338 vitest files / 7340 tests passed; `canonical-tab-links` 7/7 passed; `minimal-ui` 7/7 passed with 1 unrelated tmux-status-off retry; `tty-header-telemetry` 4/4 passed; `just build` succeeded)

## Notes

- Check items as you review: `- [x]`
- All acceptance items must pass before `/fab-continue` (hydrate)

## Deletion Candidates

- None — this change adds new functionality without making existing code redundant

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Mount `CopyLinkButton` with `variant="verb"` in `app.tsx` `paneActions` between `PaneSegment` and `PopOutButton` | Directly implements user's approved placement and shares `VERB_BUTTON_CLASS` with `PopOutButton` | S:95 R:95 A:95 D:95 |

1 assumptions (1 certain, 0 confident, 0 tentative).
