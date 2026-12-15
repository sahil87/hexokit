# Plan: Inline Compact PR Register

**Change**: 261215-itux-inline-compact-pr-register
**Intake**: `intake.md`

## Requirements

### PR Register Vocabulary (`sidebar/registers.ts`)

#### R1: Compact Short-Word PR Segment Labels
`getPrRefParts` (and therefore `getPrRefSegments`, `getPrParts`, and `getPrSegments`) SHALL emit the compact short-word vocabulary while preserving all existing color tokens (`PR_STATE_COLORS`, `PR_CHECKS_COLORS`, `PR_REVIEW_COLORS`) and open-only gating for health segments:
- State: `"draft"` when `pr.isDraft` is true (using `PR_STATE_COLORS[pr.state]`, so an open draft stays `text-accent-green`); otherwise `pr.state` (`"open"`, `"merged"`, `"closed"`).
- Checks (open PRs only, `checks !== "none"`): `pr.checks` directly (`"pass"`, `"fail"`, `"pending"` — no `"checks "` prefix).
- Review (open PRs only, `review !== "none"`): `"approved"` for `"approved"`, `"changes"` for `"changes_requested"`, `"review"` for `"review_required"`, and `pr.review.replace(/_/g, " ")` fallback for any other value (no `"review: "` prefix).
- Non-open (`merged` or `closed`) PRs SHALL continue to emit an empty `health` array.

- **GIVEN** an open PR with `checks: "pass"` and `review: "approved"`
- **WHEN** `getPrSegments` resolves the window
- **THEN** it returns segments `[#N, open, pass, approved]` with colors `text-text-primary`, `text-accent-green`, `text-accent-green`, `text-accent-green`

- **GIVEN** an open draft PR with `checks: "pending"` and `review: "changes_requested"`
- **WHEN** `getPrSegments` resolves the window
- **THEN** it returns segments `[#N, draft, pending, changes]` with colors `text-text-primary`, `text-accent-green`, `text-signal-yellow`, `text-signal-red`

- **GIVEN** an open PR with `review: "review_required"` and `checks: "none"`
- **WHEN** `getPrParts` resolves the window
- **THEN** `health` contains `[{ text: "review", color: "text-signal-yellow" }]`

- **GIVEN** a merged or closed PR with historical `checks: "fail"` and `review: "changes_requested"`
- **WHEN** `getPrSegments` resolves the window
- **THEN** only `[#N, merged]` or `[#N, closed]` is returned with no health segments

### PANE Panel PR Row Layout (`sidebar/status-panel.tsx`)

#### R2: Single-Line Primary PR Row in the PANE Panel
`WindowContent` in `status-panel.tsx` SHALL render the primary PR row as a single line containing all joined segments (`getPrSegments(win)` / `[...prParts.identity, ...prParts.health]`) inside `data-testid="pr-line"`, with no continuation line (`data-testid="pr-line-cont"` SHALL NOT render). Both the URL-present `PrLinkRow` branch and the URL-absent `CopyableRow` branch SHALL follow this single-line layout. `PrLinkRow` SHALL drop its unused `continuation` prop and render its anchor as a single-line flex row preserving `min-w-0 truncate` on `pr-line`, the `shrink-0` `↗` sibling, and the hover-revealed copy button; `CopyableRow` SHALL retain its `continuation` prop for the `fab` row.

- **GIVEN** a window with an open PR `#1410` having `prUrl`, `prState: "open"`, and `prChecks: "pass"`
- **WHEN** `WindowPanel` renders
- **THEN** `pr-line` contains `#1410 · open · pass` inside a single-line `PrLinkRow` anchor with `↗` and the hover copy button, and `pr-line-cont` is absent from the DOM

- **GIVEN** a window with an open PR `#241` having `prState: "open"`, `prChecks: "pass"`, and no `prUrl`
- **WHEN** `WindowPanel` renders and the user clicks the PR row
- **THEN** `pr-line` contains `#241 · open · pass`, `pr-line-cont` is absent, and clicking copies `"#241 · open · pass"` to the clipboard

#### R3: Value-Column Alignment for Secondary PR Rows and Done-PR Toggle
In `status-panel.tsx`, `renderPanelSecondaryPrRow` (both `pr-sub-link` anchor and no-URL `pr-sub-line` div) and the collapsible done-PR toggle buttons (`pr-more-done` for both `+{N} done ▸` and `show less ▴`) SHALL indent with `pl-[6ch]` so every secondary PR identifier aligns vertically with the primary PR identifier (`4ch` prefix + `2ch` icon cell). Each displayed PR SHALL occupy exactly one line, while keeping the existing `>2 done PRs` collapse unchanged.

- **GIVEN** a multi-PR window with primary PR `#1410` (`open`, `pass`) and secondary PR `#1406` (`merged`)
- **WHEN** `WindowPanel` renders
- **THEN** the primary PR takes 1 line (`#1410 · open · pass`) and the secondary PR takes 1 line (`#1406 · merged`) carrying `pl-[6ch]`

- **GIVEN** a multi-PR window with more than 2 done secondary PRs
- **WHEN** `WindowPanel` renders
- **THEN** the `pr-more-done` toggle button carries `pl-[6ch]` in both collapsed (`+N done ▸`) and expanded (`show less ▴`) states

### Cross-Surface Consistency & Test Suites

#### R4: Shared Vocabulary Across Flyout Card, Status Bar, and Tests
Because `row-flyout-card.tsx` and `status-bar.tsx` consume `getPrRefSegments` / `getPrSegments` from `registers.ts`, all three PR register surfaces SHALL display the compact Option A vocabulary, and all unit and Playwright E2E tests asserting PR register text or PANE PR row structure SHALL conform to R1–R3 (including updated Proves/Steps intent comments per Constitution § Test Intent Comments).

- **GIVEN** a window with primary PR `#1340` (`open`, `pending`) and secondary PR `fab-kit#512` (`open`, `fail`, `changes_requested`)
- **WHEN** the PANE panel, row flyout card, and status bar render
- **THEN** every surface renders the compact labels (`#1340 · open · pending`, `fab-kit#512 · open · fail · changes`) with existing color tokens

### Design Decisions

#### Single-line compact PR register in the PANE panel
**Decision**: Inline the PANE panel's primary PR row onto one line using the joined segments (`#N · state · checks · review`), align secondary PR rows and the `+N done ▸` toggle to `pl-[6ch]`, and shorten the shared PR segment labels in `registers.ts` (`draft`, `pass`/`fail`/`pending`, `approved`/`changes`/`review`).
**Why**: Splitting only the primary PR onto a `pl-[6ch]` continuation line while secondary PR rows rendered single-line at `pl-[4ch]` created a 3-line staggered layout for a 2-PR tab and wasted horizontal space; shortening the shared labels keeps full PR lines legible on one row across the PANE panel, row flyout card, and status bar without changing color semantics.
**Rejected**: Keeping the two-line `pr-line-cont` split (breaks 1-line-per-PR rhythm on multi-PR tabs); glyph-only check indicators like `✓`/`✗` or dropping `open` when checks exist (less consistent with the panel's short-word register vocabulary and the state-second column structure).
*Introduced by*: 261215-itux-inline-compact-pr-register

### Deprecated Requirements

#### PANE panel two-line `pr-line-cont` continuation
**Reason**: Superseded by single-line PR rows with compact short-word labels so multi-PR tabs occupy one line per PR without left-right-left indentation stagger.
**Migration**: All primary PR segments render inline in `data-testid="pr-line"` using `getPrSegments(win)` (`status-panel.tsx`).

## Tasks

### Phase 1: Core Implementation

- [x] T001 Update `getPrRefParts` in `app/frontend/src/components/sidebar/registers.ts` to emit compact Option A labels (`draft`, `pass`/`fail`/`pending`, `approved`/`changes`/`review`) and update `app/frontend/src/components/sidebar/registers.test.ts` to verify all state/draft/checks/review combinations and colors <!-- R1 -->
- [x] T002 Inline the primary PR row in `app/frontend/src/components/sidebar/status-panel.tsx` (render joined segments in `pr-line`, remove `prContinuation`/`pr-line-cont` and unused `PrLinkRow.continuation`, simplify `PrLinkRow` anchor to single-line flex) and change secondary PR rows (`pr-sub-link`, `pr-sub-line`) and `pr-more-done` toggle buttons from `pl-[4ch]` to `pl-[6ch]` <!-- R2, R3 -->

### Phase 2: Tests & Verification

- [x] T003 [P] Update unit tests in `app/frontend/src/components/sidebar/status-panel.test.tsx` and `app/frontend/src/components/sidebar/row-flyout-card.test.tsx` to verify single-line primary PR rendering, absence of `pr-line-cont`, `pl-[6ch]` alignment on secondary PR rows and `pr-more-done`, and compact PR copy across both surfaces <!-- R2, R3, R4 -->
- [x] T004 [P] Update Playwright E2E tests and their Proves/Steps JSDoc comments in `app/frontend/tests/e2e/pane-register-panel.spec.ts` and `app/frontend/tests/e2e/row-flyout.spec.ts` for single-line compact PR rendering, then run frontend typecheck, unit tests, and the affected Playwright specs <!-- R4 -->

## Acceptance

### Functional Completeness

- [x] A-001 R1: `getPrRefParts` / `getPrRefSegments` / `getPrParts` / `getPrSegments` in `registers.ts` emit `"draft"` for draft PRs (keeping `PR_STATE_COLORS[pr.state]`), bare `"pass"`/`"fail"`/`"pending"` for open checks, and `"approved"`/`"changes"`/`"review"` for open review states, suppressing health segments for merged/closed PRs
- [x] A-002 R2: `WindowContent` in `status-panel.tsx` renders the primary PR row on one line (`data-testid="pr-line"`) with all joined segments for both URL-present (`PrLinkRow`) and URL-absent (`CopyableRow`) branches, preserving open-first anchor + `↗` + hover copy button and no-URL click-to-copy
- [x] A-003 R3: Secondary PR rows (`pr-sub-link` / `pr-sub-line`) and `pr-more-done` toggle buttons in `status-panel.tsx` use `pl-[6ch]` indentation, aligning all PR identifiers under the primary PR value column

### Behavioral Correctness

- [x] A-004 R2: `data-testid="pr-line-cont"` is never rendered in `status-panel.tsx`, while `fab`'s `fab-line-cont` continuation remains intact on `CopyableRow`
- [x] A-005 R4: Row flyout card and desktop status bar automatically display the compact Option A PR labels via the shared `registers.ts` helpers without duplicating PR formatting logic

### Removal Verification

- [x] A-006 R2: `prContinuation`, `prIdentitySpans`, `data-testid="pr-line-cont"`, and `PrLinkRow`'s `continuation` prop are completely removed from `status-panel.tsx` with no dead code left behind

### Scenario Coverage

- [x] A-007 R1: `registers.test.ts` passes and covers open, draft, checks (`pass`/`fail`/`pending`/`none`), review (`approved`/`changes_requested`/`review_required`/`none`), merged, closed, and no-state PRs
- [x] A-008 R2: `status-panel.test.tsx` passes and covers URL-present single-line primary PR, no-URL single-line primary PR + compact copy text, `pr-line-cont` absence, multi-PR `pl-[6ch]` alignment, and `pr-more-done` toggle alignment
- [x] A-009 R4: `row-flyout-card.test.tsx`, `pane-register-panel.spec.ts`, and `row-flyout.spec.ts` pass with updated compact PR assertions and updated Proves/Steps JSDoc comments

### Edge Cases & Error Handling

- [x] A-010 R1: Unknown non-`"none"` review values gracefully strip underscores without a `"review: "` prefix, and `pr.state` absent treats the PR as open for health segments
- [x] A-011 R2: Long single-line PR rows truncate cleanly via `min-w-0 truncate` without clipping the `shrink-0` `↗` affordance or overlapping the right-edge hover copy button (`pr-6`)

### Code Quality

- [x] A-012 Pattern consistency: Modified TypeScript files follow existing naming, comment-conciseness (constraints/invariants only, no narration or change-ID citations in new comments), and type-narrowing conventions
- [x] A-013 No unnecessary duplication: All PR register surfaces share `registers.ts` without duplicating segment formatting
- [x] A-014 Verification gates: Frontend typecheck (`tsc --noEmit`), frontend unit tests (`just test-frontend`), and affected E2E tests pass

## Notes

- Check items as you review: `- [x]`
- All acceptance items must pass before `/fab-continue` (hydrate)
- If an item is not applicable, mark checked and prefix with **N/A**: `- [x] A-NNN **N/A**: {reason}`

## Deletion Candidates

- `app/frontend/src/components/sidebar/registers.ts:327` (`PrParts`, `getPrRefParts`, `getPrParts` exports) — with the PANE panel switched to `getPrSegments`, no production surface splits PR segments into `identity`/`health` anymore; only internal `registers.ts` helpers and `registers.test.ts` reference them, so they could be collapsed into `getPrRefSegments` / `getPrSegments` in a follow-up if the split is no longer desired.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Map `PR_REVIEW_LABELS` via a small `Record<string, string>` lookup (`approved`, `changes`, `review`) with `replace(/_/g, " ")` fallback | Matches `PR_REVIEW_COLORS` style in `pr-status-model.ts` / `registers.ts`, clean and type-safe without `as` casts | S:90 R:95 A:95 D:95 |
| 2 | Confident | Keep `top-0 h-[1lh]` on `PrLinkRow`'s hover copy button container | Centers the copy icon vertically on a single-line row identically to before without layout jitter | S:80 R:95 A:90 D:90 |

2 assumptions (1 certain, 1 confident, 0 tentative).
