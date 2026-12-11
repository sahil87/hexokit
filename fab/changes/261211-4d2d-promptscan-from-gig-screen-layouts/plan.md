# Plan: Drive Promptscan Composer and Dialog Recognition from Gig Screen Facts

**Change**: 261211-4d2d-promptscan-from-gig-screen-layouts
**Intake**: `intake.md`

## Requirements

### Agent Send & Promptscan: Data-Driven Screen Layouts and Dialogs

#### R1: Decode `screen.layouts` and `screen.dialogs` in `internal/gigfacts`
`gigfacts.Screen` and `gigfacts.ScreenSet` (`app/backend/internal/gigfacts/gigfacts.go`) SHALL decode and aggregate `layouts` (`[]ScreenLayout`) and `dialogs` (`[]string`) from `gig clis --json --full`:

- `ScreenLayout` SHALL carry `Frame`, `Glyph`, `Indent`, `WrapMargin`, `TopMarker`, `BottomMarker`, `StatusTop`, `ScrollBorders`, `DimBorderKeepsText`, and `PlaceholderRGB`.
- `Facts.ScreenSet()` SHALL deduplicate `Layouts` and non-empty `Dialogs` in definition order across `f.CLIs` (and also include any single-rune `Layout.Glyph` in `ScreenSet.Composer`).
- `app/backend/internal/gigfacts/testdata/clis-full.json` SHALL include all 8 shipped CLIs (`agy`, `claude`, `codex`, `copilot`, `gemini`, `kimi`, `opencode`, `pi`) with their `screen.layouts`, `screen.dialogs`, and `pi`'s `screen.paste_chips` (`\[paste#\d+(?:\+\d+lines?|chars?)\]`), and `Facts.ScreenSet()` SHALL drop the temporary `\[paste#\d+chars?\]` normalization shim.

- **GIVEN** the 8-CLI `testdata/clis-full.json` fixture
- **WHEN** `gigfacts.Parse` and `Facts.ScreenSet()` run
- **THEN** `ScreenSet().Layouts` and `ScreenSet().Dialogs` contain the deduplicated composer layouts and dialog titles across all 8 CLIs, and `ScreenSet().PasteChips` includes both `\[paste#\d+chars?\]` and `\[paste#\d+(?:\+\d+lines?|chars?)\]`.
- **AND GIVEN** `Facts{}` (empty facts)
- **THEN** `ScreenSet().Layouts` and `ScreenSet().Dialogs` are empty.

#### R2: Drive `promptscan` Composer and Dialog Recognition from Installed Layouts and Dialogs
`internal/promptscan` (`app/backend/internal/promptscan/composer.go`, `scan.go`) SHALL expose `Layout` and `SetScreenLayouts(layouts []Layout, dialogs []string)`:

- `ClearComposerGlyphs()` SHALL clear installed layouts and dialogs alongside composer glyphs.
- When `SetScreenLayouts` has not been called (or was called with empty `layouts` / `dialogs`, such as a glyph-only unit test or a minimal CLI stub without `screen.layouts`), `promptscan` SHALL fall back to its built-in default layout/dialog tables so existing glyph-only tests and older `gig` responses continue to work.
- `lastDialogRow` SHALL match dialog titles against the active `dialogs` set rather than a hardcoded string switch.
- `ScanComposerAtCursor`, `scanBorderedComposer`, `scanOpenCode`, and `applySGR` SHALL derive frame matching, prompt glyph matching, continuation `indent`, `wrap_margin` (`width - WrapMargin`), `top_marker` / `bottom_marker` disambiguation, `status_top` / `scroll_borders` divider matching, `dim_border_keeps_text`, and `placeholder_rgb` from the active `layouts` table rather than hardcoded per-CLI branches.

- **GIVEN** a custom `Layout` (e.g., `Frame: "divider", Glyph: "~", Indent: 4, WrapMargin: 7`) or custom dialog title installed via `SetScreenLayouts`
- **WHEN** `ScanComposerAtCursor` scans a frame using that layout or dialog title
- **THEN** it recognizes the custom composer layout (including its wrap width `width - 7` and 4-space continuation indent) and excludes the custom dialog title without any code change in `promptscan`.

#### R3: Wire `SetScreenLayouts` Across Engine Installers
`cmd/rk/gig_facts.go` (`applyGigFacts`), `api/main_test.go`, `internal/promptscan/fixture_test.go`, and `internal/inject/fixture_test.go` SHALL install `ScreenSet().Layouts` and `ScreenSet().Dialogs` into `promptscan.SetScreenLayouts`.

- **GIVEN** `applyGigFacts(facts)` called with loaded `gigfacts.Facts`
- **WHEN** `facts.CLIs` is non-empty
- **THEN** `promptscan.SetScreenLayouts` is called with the converted `set.Layouts` and `set.Dialogs`
- **AND GIVEN** `facts.CLIs` is empty
- **THEN** `promptscan.ClearComposerGlyphs()` clears glyphs, layouts, and dialogs.

### Design Decisions

#### In-process table-driven `promptscan` with structural fallback defaults
**Decision**: Keep `promptscan` in-process in `hexokit`, driven by `promptscan.SetScreenLayouts(layouts, dialogs)` populated from `gigfacts.ScreenSet()`, with built-in default layouts/dialogs used when `SetScreenLayouts` is given empty slices (e.g., `SetComposerGlyphs`-only unit tests or minimal `gig` stubs that omit `screen.layouts`).
**Why**: `inject.Engine.Send` calls `ScanComposerAtCursor` 10–20 times per send inside an 80ms probe loop, so in-process evaluation over cached `gig` facts avoids subprocess overhead while moving per-CLI layout parameters into `gig`'s data schema. Falling back to the structural defaults when `layouts` is empty keeps isolated glyph-only unit tests and older `gig` binaries working seamlessly.
**Rejected**: Shelling out to `gig` per frame (adds subprocess latency inside the 640ms echo-probe loop); requiring every unit test that calls `SetComposerGlyphs` to construct a full `[]Layout` slice.
*Introduced by*: 261211-4d2d-promptscan-from-gig-screen-layouts

## Tasks

### Phase 1: Core Implementation

- [x] T001 Update `app/backend/internal/gigfacts/gigfacts.go` and `app/backend/internal/gigfacts/testdata/clis-full.json` (plus `app/backend/internal/gigfacts/testdata/gig`) to add `ScreenLayout`, `Screen.Layouts`, `Screen.Dialogs`, `ScreenSet.Layouts`, `ScreenSet.Dialogs`, and the 8-CLI fixture with `pi` <!-- R1 -->
- [x] T002 Update `app/backend/internal/promptscan/scan.go` and `app/backend/internal/promptscan/composer.go` to add `Layout` and `SetScreenLayouts` and drive composer and dialog scanning from the active layout and dialog tables <!-- R2 -->
- [x] T003 Wire `promptscan.SetScreenLayouts` in `app/backend/cmd/rk/gig_facts.go`, `app/backend/api/main_test.go`, `app/backend/internal/promptscan/fixture_test.go`, and `app/backend/internal/inject/fixture_test.go` <!-- R3 -->

### Phase 2: Tests & Verification

- [x] T004 Update `app/backend/internal/gigfacts/gigfacts_test.go`, `app/backend/internal/gigfacts/events_test.go`, and `app/backend/cmd/rk/agent_hooks_step_test.go` for the 8-CLI `clis-full.json` fixture and assert `ScreenSet().Layouts` and `ScreenSet().Dialogs` <!-- R1 -->
- [x] T005 [P] Add unit tests in `app/backend/internal/promptscan/fixture_test.go` proving custom `Layout` and `dialogs` entries installed via `SetScreenLayouts` drive composer and dialog recognition <!-- R2 -->

## Acceptance

### Functional Completeness

- [x] A-001 R1: `gigfacts.Facts.ScreenSet()` decodes and deduplicates `Layouts` and `Dialogs` from `gig clis --json --full` and `testdata/clis-full.json` includes all 8 shipped CLIs (`agy`, `claude`, `codex`, `copilot`, `gemini`, `kimi`, `opencode`, `pi`)
- [x] A-002 R2: `promptscan.ScanComposerAtCursor` derives frame rules, wrap margins, continuation indents, marker disambiguators, placeholder RGB, and dialog titles from `SetScreenLayouts`
- [x] A-003 R3: `cmd/rk/gig_facts.go` and test fixtures wire `ScreenSet().Layouts` and `ScreenSet().Dialogs` into `promptscan.SetScreenLayouts`

### Behavioral Correctness

- [x] A-004 R2: Custom composer layouts and dialog titles installed via `SetScreenLayouts` are recognized by `ScanComposerAtCursor` without code changes in `promptscan`
- [x] A-005 R2: Calling `SetComposerGlyphs` without `SetScreenLayouts` (or with empty layouts/dialogs on a minimal CLI stub) preserves fallback layout and dialog behavior

### Scenario Coverage

- [x] A-006 R1: `TestParseFixture` and `TestScreenSet` in `app/backend/internal/gigfacts/gigfacts_test.go` verify the 8-CLI fixture, `Layouts`, `Dialogs`, and `PasteChips`
- [x] A-007 R2: Unit tests in `app/backend/internal/promptscan/fixture_test.go` cover custom `SetScreenLayouts` composer and dialog recognition as well as `ClearComposerGlyphs()` reset

### Edge Cases & Error Handling

- [x] A-008 R1: `Facts{}.ScreenSet()` returns empty `Layouts` and `Dialogs` slices, and `ClearComposerGlyphs()` leaves `promptscan` in its no-facts state (`ScanComposerAtCursor` returns `Found: false` for all frames)

### Code Quality

- [x] A-009 Pattern consistency: Changes follow `gigfacts` and `promptscan` conventions and pass `internal/agentnameguard` (`TestNoAgentCLITables`)
- [x] A-010 No unnecessary duplication: Per-CLI layout constants are consolidated into the layout table rather than duplicated across scanner branches
- [x] A-011 Verification gates: `just lint` and `cd app/backend && go test ./...` pass cleanly

## Notes

- Check items as you review: `- [x]`
- All acceptance items must pass before `/fab-continue` (hydrate)
- If an item is not applicable, mark checked and prefix with **N/A**: `- [x] A-NNN **N/A**: {reason}`

## Deletion Candidates

- `app/backend/internal/promptscan/composer.go:59-77` (`defaultScreenLayouts`, `defaultDialogTitles`) — Retained only as a structural fallback for unit tests that call `SetComposerGlyphs` without `SetScreenLayouts`; can be removed if those tests install layouts directly or via `applyFixtureGlyphs`.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Keep `promptscan` in-process in `hexokit` and feed it declarative `screen.layouts` and `screen.dialogs` from `gigfacts` | Avoids per-frame subprocess overhead inside `inject`'s 80ms probe loop while moving per-CLI screen facts to `gig` | S:95 R:90 A:95 D:95 |
| 2 | Confident | Refresh `testdata/clis-full.json` with all 8 CLIs (`pi` included) and `screen.layouts`/`screen.dialogs` | Aligns `hexokit`'s fixture with `gig`'s 8 shipped definitions and `261211-x4gw-screen-layouts-and-pi-facts` | S:90 R:90 A:90 D:85 |
| 3 | Certain | Preserve structural default layouts/dialogs when `SetScreenLayouts` receives empty slices | Keeps `SetComposerGlyphs`-only unit tests and older `gig` binaries working seamlessly | S:85 R:95 A:90 D:90 |

3 assumptions (2 certain, 1 confident, 0 tentative).
