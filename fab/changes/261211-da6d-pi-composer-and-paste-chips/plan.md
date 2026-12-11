# Plan: Fix Pi Composer Recognition and Paste-Chip Support

**Change**: 261211-da6d-pi-composer-and-paste-chips
**Intake**: `intake.md`

## Requirements

### Agent Send: Pi Composer and Paste-Chip Recognition

#### R1: Recognize Pi's Glyph-Less Divider Composer in `promptscan`
`promptscan.ScanComposerAtCursor` SHALL recognize `pi`'s divider-framed composer (`@earendil-works/pi-tui` `Editor` / `pi-coding-agent` `CustomEditor`), which frames input between a top horizontal `───` border and a bottom horizontal `───` border with no leading prompt glyph and zero horizontal padding (`wrapWidth = width - 1`):

- The bottom border SHALL match either a pure horizontal rule (`composerDivider(line)`) or `pi`'s downward scroll border (`piScrollDivider(line, "↓")`, e.g., `───... ↓ N more ...───`, ≥ 24 bytes).
- The top border SHALL match a pure `composerDivider(line)`, `pi`'s upward scroll border (`piScrollDivider(line, "↑")`), or `pi`'s working-status border (`piStatusDivider(line, width)`: `utf8.RuneCountInString(line) == width`, `strings.HasPrefix(line, "── ")`, and `strings.HasSuffix(line, "───")`).
- When `!boxed` and `first.prompt()` is false, `scanBorderedComposer` SHALL read `rows[top+1:]` directly via `readComposer` (without stripping a 2-column prompt indent), set `c.layout = dividerComposer`, `c.wrapWidth = width - 1`, and `c.lastRow = len(rows) - 1`, provided that:
  1. The enclosed rows are not a `pi` selector dialog (`!isPiSelector(rows[top+1:])` — no row containing `"↑↓"` or `"↑/↓"` alongside `"navigate"` or `"select"`), and
  2. Either `cursorRow >= 0` (which `scanBorderedComposer` bounds to `top < cursorRow && cursorRow < bottom`) or, when `cursorRow < 0`, the bottom border sits within 3 rows of the end of the capture (`bottom >= len(rows)-3`) or `top` is a `pi` working/scroll border.
- `lastDialogRow` SHALL also recognize `"↑↓"` alongside `"↑/↓"` for selector navigation hints.

- **GIVEN** a `pi` pane capture with a top `───` border (or `── ⠸ Working ───...` / `─── ↑ N more ───`), one or more input rows with no leading prompt glyph (empty with inverse-video cursor space `\x1b[7m\x1b[39m \x1b[0m` or containing text such as `/skill:operator`), a bottom `───` border (or `─── ↓ N more ───`), and `pi`'s 2-line footer
- **WHEN** `ScanComposerAtCursor` (or `ScanComposer`) runs
- **THEN** it returns `Composer{Found: true}` with `layout == dividerComposer`, `wrapWidth == width - 1`, `PadsInput() == true` when empty, and the exact trimmed `Text` when occupied
- **AND GIVEN** a `pi` selector dialog inside `───` borders containing `↑↓ navigate  enter select  escape cancel`
- **WHEN** `ScanComposerAtCursor` runs
- **THEN** it returns `Composer{Found: false}`.

#### R2: Support Pi's `[paste #N +M lines]` and `[paste #N M chars]` Paste Chips
`gigfacts.Facts.ScreenSet()` SHALL normalize the `[paste #...]` paste-chip pattern `\[paste#\d+chars?\]` to `\[paste#\d+(?:\+\d+lines?|chars?)\]` (deduplicated via `pasteSeen`), and `app/backend/internal/gigfacts/testdata/clis-full.json` SHALL carry the widened pattern, so `inject.CountOccurrences` and `composerIsChip` recognize both `[paste #1 +13 lines]` (`> 10` lines in `pi`, such as `fix-tab-name`) and `[paste #1 1433 chars]` (`> 1000` chars in `pi` and `kimi`).

- **GIVEN** a collapsible paste (`> 10` lines or `>= 200` runes) into a `pi` composer that collapses the paste into `[paste #1 +13 lines]` or `[paste #1 1433 chars]`
- **WHEN** `inject.Engine.Send` runs with `SendOpts{Submit: true, Unattended: true}`
- **THEN** `probeEcho` and `verifyStagedComposer` (`composerIsChip`) recognize the fresh chip, send `Enter`, and confirm submission when the composer clears.

### Design Decisions

#### Glyph-less divider recognition in `scanBorderedComposer`
**Decision**: Extend `scanBorderedComposer` to accept a glyph-less `!boxed` region with `wrapWidth = width - 1` when `cursorRow >= 0` is inside `(top, bottom)` (or at the bottom of the frame / with a `pi` top border when `cursorRow < 0`), while also recognizing `pi`'s working-status (`── <status> ───...`) and scroll (`─── ↑/↓ N more ───`) borders and rejecting selector dialogs (`↑↓ navigate`).
**Why**: `pi`'s `Editor` draws top and bottom `─` borders with `paddingX = 0` (`layoutWidth = width - 1`) and embeds working status in the top border (`embedWorkingStatus: true`). Requiring `top < cursorRow < bottom` on live captures (and bottom-of-frame proximity on cursor-less captures) prevents markdown horizontal rules in scrollback from matching.
**Rejected**: Adding a synthetic prompt glyph for `pi` (`pi` renders no glyph before column 0).
*Introduced by*: 261211-da6d-pi-composer-and-paste-chips

#### Widening `\[paste#\d+chars?\]` to `\[paste#\d+(?:\+\d+lines?|chars?)\]` in `gigfacts.ScreenSet()`
**Decision**: Normalize `\[paste#\d+chars?\]` to `\[paste#\d+(?:\+\d+lines?|chars?)\]` in `gigfacts.Facts.ScreenSet()` and update `testdata/clis-full.json`.
**Why**: `@earendil-works/pi-tui` renders `[paste #N +M lines]` for pastes over 10 lines (`fix-tab-name` is 13 lines) and `[paste #N M chars]` for single/short-line pastes over 1,000 chars. Normalizing the pattern in `ScreenSet()` makes `hexokit` work immediately against both the currently installed `gig` binary and a `gig` release that publishes the widened pattern, without introducing any agent CLI name literal into Go code (`internal/agentnameguard`).
**Rejected**: Hardcoding `"pi"` in `gigfacts.go` (violates `TestNoAgentCLITables`) or waiting for a `gig` release before `fix-tab-name` can submit on `pi`.
*Introduced by*: 261211-da6d-pi-composer-and-paste-chips

## Tasks

### Phase 1: Core Implementation

- [x] T001 Update `app/backend/internal/promptscan/composer.go` to recognize `pi`'s glyph-less divider composer, working-status and scroll borders, and `↑↓` selector dialog hints <!-- R1 -->
- [x] T002 [P] Update `app/backend/internal/gigfacts/gigfacts.go` and `app/backend/internal/gigfacts/testdata/clis-full.json` to widen `\[paste#\d+chars?\]` to `\[paste#\d+(?:\+\d+lines?|chars?)\]` <!-- R2 -->

### Phase 2: Tests & Verification

- [x] T003 Add unit tests in `app/backend/internal/promptscan/composer_test.go` for `pi`'s empty/typed/wrapped composer, working-status and scroll borders, `#rk-ready-probe` ownership, and selector dialog exclusion <!-- R1 -->
- [x] T004 [P] Add `pi` paste-chip and unattended divider-composer delivery tests in `app/backend/internal/inject/inject_test.go` <!-- R2 -->

## Acceptance

### Functional Completeness

- [x] A-001 R1: `promptscan.ScanComposerAtCursor` recognizes `pi`'s glyph-less divider composer (idle, working-status top border, and scroll borders) with `wrapWidth = width - 1`
- [x] A-002 R2: `gigfacts.Facts.ScreenSet()` and `inject` recognize `pi`'s `[paste #N +M lines]` and `[paste #N M chars]` paste chips

### Behavioral Correctness

- [x] A-003 R1: Unattended `inject.DeliverWhenReady` and `inject.Engine.Send` succeed against a `pi` composer for both single-line kickoffs (`/skill:operator`) and multi-line requests (`fix-tab-name`)
- [x] A-004 R2: A 13-line paste that `pi` collapses into `[paste #1 +13 lines]` passes `probeEcho` and `verifyStagedComposer` (`composerIsChip`) and submits with Enter

### Scenario Coverage

- [x] A-005 R1: Unit tests in `app/backend/internal/promptscan/composer_test.go` cover empty `pi` composer with inverse-video cursor space, typed/wrapped input, working-status border, scroll borders, `#rk-ready-probe` ownership, and selector dialog rejection
- [x] A-006 R2: Unit tests in `app/backend/internal/inject/inject_test.go` cover fresh `[paste #1 +13 lines]` chip submission, stale chip fail-closed, and unattended `pi` delivery

### Edge Cases & Error Handling

- [x] A-007 R1: Historical `───` dividers in scrollback above the cursor (or above the bottom of a cursor-less capture) and `pi` selector dialogs (`↑↓ navigate`) are not mistaken for a live composer

### Code Quality

- [x] A-008 Pattern consistency: Changes follow existing `promptscan`, `gigfacts`, and `inject` conventions and pass `internal/agentnameguard`
- [x] A-009 No unnecessary duplication: Existing border/chip helpers are reused without duplicating scanner logic
- [x] A-010 Verification gates: `just lint` and `cd app/backend && go test ./...` pass cleanly

## Notes

- Check items as you review: `- [x]`
- All acceptance items must pass before `/fab-continue` (hydrate)
- If an item is not applicable, mark checked and prefix with **N/A**: `- [x] A-NNN **N/A**: {reason}`

## Deletion Candidates

- None — this change adds new functionality without making existing code redundant

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Recognize glyph-less `───` divider-framed composers in `promptscan` with `wrapWidth = width - 1` | Verified from `@earendil-works/pi-tui` `Editor.render` and live `capture-pane -e` of `pi` | S:95 R:90 A:95 D:95 |
| 2 | Certain | Recognize `pi`'s working-status (`── <status> ───...`) and scroll (`─── ↑/↓ N more ───`) borders | Verified from `CustomEditor.renderTopBorder` and live working `pi` pane capture | S:95 R:90 A:95 D:95 |
| 3 | Certain | Widen `\[paste#\d+chars?\]` to `\[paste#\d+(?:\+\d+lines?|chars?)\]` in `gigfacts.ScreenSet()` and fixture | Verified from `@earendil-works/pi-tui` `Editor.handlePaste` and `agentnameguard` constraints | S:95 R:90 A:95 D:95 |

3 assumptions (3 certain, 0 confident, 0 tentative).
