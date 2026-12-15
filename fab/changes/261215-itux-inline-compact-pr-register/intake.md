# Intake: Inline Compact PR Register

**Change**: 261215-itux-inline-compact-pr-register
**Created**: 2026-12-15

## Origin

Conversational — started from a `/fab-discuss` session with a screenshot of the sidebar `PANE` panel showing a two-PR tab:

> The PR line looks strange - "Checks passed/failed" is always on another line. it could be on the same line as the PR link. Ideally it should take as many lines as many PRs we have.

Follow-up confirmations from the user:
1. Prefer **shorter PR copy** (Option A: short English words) over the verbose `open (draft)` / `checks <c>` / `review: <r>` phrasing.
2. Apply the shorter copy in the shared `registers.ts` resolver so the PANE panel, row flyout card, and desktop status bar all share one compact vocabulary.
3. Align secondary PR rows and the `+N done ▸` / `show less ▴` toggle in the PANE panel from `pl-[4ch]` to `pl-[6ch]` so all PR numbers line up vertically under the primary PR identifier.
4. Run the change through `/fab-proceed`.

## Why

1. **Broken visual rhythm and stagger in the PANE panel.** The PANE panel's primary PR row is the only surface in HexoKit that still splits a single PR across two lines (`pr-line` for `#N · state` and `pr-line-cont` at `pl-[6ch]` for health facts). When multi-PR tabs landed (`261212-cvkd`), secondary PR rows were rendered single-line at `pl-[4ch]` (under the PR icon). Together, a two-PR tab renders three staggered lines (`#1410 · open ↗` → `checks pass` indented at `6ch` → `#1406 · merged ↗` back out at `4ch`), leaving wide blank space beside `#1410 · open ↗` while making a 2-PR tab occupy 3 rows.
2. **Inconsistency across PR surfaces.** The row flyout card (`row-flyout-card.tsx`), desktop status bar (`status-bar.tsx`), and the PANE panel's own secondary PR rows already render one line per PR using the joined segment list. Keeping the primary PANE PR row two-line is a leftover from the pre-multi-PR 22-char density pass (`260914-msji`).
3. **Verbose segment labels waste horizontal budget.** Labels like `open (draft)`, `checks pending`, and `review: changes requested` burn 45–60 characters for four small facts, forcing unnecessary wrapping or early truncation on every surface (PANE panel, flyout card, and status bar). Short words (`draft`, `pass` / `fail` / `pending`, `approved` / `changes` / `review`) stay completely self-explanatory, match the terse register vocabulary elsewhere in the PANE panel (`active`, `idle`, `high`, `ship · done`), and let a full PR line fit comfortably on one row.

## What Changes

### 1. Compact PR Segment Vocabulary (`app/frontend/src/components/sidebar/registers.ts`)

Update `getPrRefParts(pr: PrRef)` (and therefore `getPrRefSegments`, `getPrParts`, and `getPrSegments`, which delegate to it) to emit Option A short-word labels while preserving every existing color mapping (`PR_STATE_COLORS`, `PR_CHECKS_COLORS`, `PR_REVIEW_COLORS`) and the existing rule that non-open (`merged`/`closed`) PRs suppress health segments:

| Field | Raw value | Previous text | New text | Color token (unchanged) |
|---|---|---|---|---|
| `state` (non-draft) | `"open"` / `"merged"` / `"closed"` | `"open"` / `"merged"` / `"closed"` | `"open"` / `"merged"` / `"closed"` | `PR_STATE_COLORS[pr.state]` |
| `state` (`isDraft: true`) | `state: "open", isDraft: true` | `"open (draft)"` | `"draft"` | `PR_STATE_COLORS[pr.state]` (`text-accent-green` — preserves green = health) |
| `checks` (open PRs only) | `"pass"` / `"fail"` / `"pending"` | `"checks pass"` / `"checks fail"` / `"checks pending"` | `"pass"` / `"fail"` / `"pending"` | `PR_CHECKS_COLORS[pr.checks]` |
| `review` (open PRs only) | `"approved"` | `"review: approved"` | `"approved"` | `PR_REVIEW_COLORS.approved` (`text-accent-green`) |
| `review` (open PRs only) | `"changes_requested"` | `"review: changes requested"` | `"changes"` | `PR_REVIEW_COLORS.changes_requested` (`text-signal-red`) |
| `review` (open PRs only) | `"review_required"` | `"review: review required"` | `"review"` | `PR_REVIEW_COLORS.review_required` (`text-signal-yellow`) |
| `review` (unknown fallback) | any other non-`"none"` string | `` `review: ${r.replace(/_/g, " ")}` `` | `r.replace(/_/g, " ")` | `PR_REVIEW_COLORS[pr.review] ?? ""` |

Concrete rendered examples (across PANE panel, row flyout card, and desktop status bar):
- Open, passing: `#1410 · open · pass`
- Open, failing: `#1410 · open · fail`
- Open, pending: `#1410 · open · pending`
- Open, no checks/review: `#1410 · open`
- Draft + pending + changes requested: `#1410 · draft · pending · changes`
- Open + passing + approved: `#1410 · open · pass · approved`
- Open + failing + review required: `#1410 · open · fail · review`
- Merged / closed: `#1406 · merged` / `#1406 · closed`

Keep `getPrRefParts` / `getPrParts` / `PrParts` exported if needed for structure/tests, or note in `registers.ts` comments that every consumer now renders the joined one-line segments (`getPrSegments` / `getPrRefSegments`).

### 2. Single-Line Primary PR Row in PANE Panel (`app/frontend/src/components/sidebar/status-panel.tsx`)

- Render the primary PR row as a **single line** using the joined segments (`getPrSegments(win)` / `[...prParts.identity, ...prParts.health]`), removing `prContinuation` and `data-testid="pr-line-cont"` completely.
- **URL-present branch (`PrLinkRow`)**:
  - Remove the unused `continuation` prop from `PrLinkRow` and simplify the anchor back to a single-line flex row (`flex items-center w-full min-w-0 pr-6 hover:bg-bg-inset`).
  - `data-testid="pr-line"` holds all joined segments (`#1410 · open · pass`), with `min-w-0 truncate` and the `shrink-0` `↗` arrow immediately after it.
  - The hover-revealed copy button stays vertically centered on that single row (`top-0 h-[1lh]` or `top-1/2 -translate-y-1/2` — keeping `top-0 h-[1lh]` continues to center cleanly on one text line).
- **URL-absent branch (`CopyableRow`)**:
  - Pass no `continuation` prop; render all joined segments inside `data-testid="pr-line"`. Clicking copies `prText` (e.g. `#241 · open · pass`).
  - Keep `CopyableRow`'s `continuation` prop intact because the `fab` row still uses it for off-branch slugs (`fab-line-cont`).

### 3. Value-Column Alignment for Secondary PR Rows (`app/frontend/src/components/sidebar/status-panel.tsx`)

- Change `pl-[4ch]` to `pl-[6ch]` on:
  - `renderPanelSecondaryPrRow` (both the `<a>` URL-present branch `data-testid="pr-sub-link"` and the `<div>` no-URL branch `data-testid="pr-sub-line"`).
  - The collapsible done-PR toggle buttons (`data-testid="pr-more-done"`, both `+{N} done ▸` and `show less ▴`).
- Result in the PANE panel:
  ```
  pr   #1410 · open · pass ↗
        #1406 · merged ↗
  ```
  One line per PR (with the existing `>2` done-PR collapse unchanged), all PR identifiers aligned on the `6ch` value column matching `fab`'s continuation line.

### 4. Tests Updated to Match the New Contract

- **Unit tests**:
  - `app/frontend/src/components/sidebar/registers.test.ts` — update expected segment text for `draft`, `pass`/`fail`/`pending`, and `approved`/`changes`/`review`.
  - `app/frontend/src/components/sidebar/status-panel.test.tsx` — assert single-line primary PR (`pr-line` carries full joined segments, `pr-line-cont` is absent), compact copy text for no-URL rows, `pl-[6ch]` alignment on secondary PR rows and `pr-more-done` toggle, and unchanged per-segment color classes.
  - `app/frontend/src/components/sidebar/row-flyout-card.test.tsx` — update expected PR segment text to the compact vocabulary.
- **E2E tests**:
  - `app/frontend/tests/e2e/pane-register-panel.spec.ts` — update intent comment and assertion from two-line `pr-line` + `pr-line-cont` (`checks fail`) to single-line `pr-line` containing `#386 · open · fail` and asserting `pr-line-cont` has count 0.
  - `app/frontend/tests/e2e/row-flyout.spec.ts` — update expected secondary PR text from `fab-kit#512 · open · checks fail` to `fab-kit#512 · open · fail`.

## Affected Memory

- `hexokit/ui/status-signals`: (modify) Update the `PR` (L3) register section, continuation-lines section, register resolvers section, row-flyout-card PR description, and Design Decisions to document the single-line PANE PR row, `pl-[6ch]` secondary alignment, and compact PR segment vocabulary (`draft`, `pass`/`fail`/`pending`, `approved`/`changes`/`review`).
- `hexokit/ui/sidebar`: (modify) Update the `WindowPanel` description so `fab` (not `pr` and `fab`) is the panel's two-line row and `pr` renders one line per PR.

## Impact

- `app/frontend/src/components/sidebar/registers.ts` (PR segment text formatting; shared by PANE panel, row flyout card, and status bar)
- `app/frontend/src/components/sidebar/status-panel.tsx` (inline primary PR row, remove `PrLinkRow.continuation` and `pr-line-cont`, align secondary PR rows and `pr-more-done` to `pl-[6ch]`)
- Unit tests: `registers.test.ts`, `status-panel.test.tsx`, `row-flyout-card.test.tsx` (verify `status-bar.test.tsx` as well)
- E2E tests: `pane-register-panel.spec.ts`, `row-flyout.spec.ts`
- No backend, CLI, API, or desktop-shell changes. Existing `app/frontend/tests/demo/multi-pr-tabs.demo.ts` directly exercises the changed PANE panel, flyout card, and status bar on desktop and mobile for PR evidence.

## Open Questions

None — all design choices were confirmed in discussion.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Use Option A short-word PR segment copy (`draft`, `pass`/`fail`/`pending`, `approved`/`changes`/`review`) across all PR register surfaces via `registers.ts` | Discussed — user explicitly chose Option A and confirmed sharing it in `registers.ts` for PANE panel, flyout card, and status bar | S:95 R:95 A:95 D:95 |
| 2 | Certain | Inline the PANE panel primary PR row onto one line and remove `pr-line-cont` | Discussed — user requested checks on the same line as the PR link so the panel takes one line per PR | S:95 R:95 A:95 D:95 |
| 3 | Certain | Align PANE panel secondary PR rows and `+N done ▸` / `show less ▴` toggle to `pl-[6ch]` | Discussed — user confirmed aligning secondary PR identifiers vertically under the primary PR identifier | S:95 R:95 A:95 D:95 |
| 4 | Confident | Keep `PR_STATE_COLORS["open"]` (`text-accent-green`) on `"draft"` state segments | Codebase invariant in `registers.ts` and `status-signals.md` ("green = health, not merge-readiness"); user asked for shorter copy, not a color-model change | S:80 R:95 A:90 D:85 |
| 5 | Confident | Keep `getPrRefParts` / `getPrParts` exported in `registers.ts` with updated short-word output rather than removing them | Preserves the clean `identity`/`health` factoring used by `getPrRefSegments`/`getPrSegments` and existing unit tests with minimal churn | S:70 R:95 A:90 D:80 |
| 6 | Confident | Keep existing `>2 done PRs` collapse (`+N done ▸`) unchanged | Multi-PR collapse protects sidebar height when a tab accumulates many merged/closed PRs; user's request targeted the 2-line split per PR, not the done-PR collapse | S:75 R:95 A:90 D:85 |

6 assumptions (3 certain, 3 confident, 0 tentative, 0 unresolved).
