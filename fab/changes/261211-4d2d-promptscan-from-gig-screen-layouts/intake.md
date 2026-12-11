# Intake: Drive Promptscan Composer and Dialog Recognition from Gig Screen Facts

**Change**: 261211-4d2d-promptscan-from-gig-screen-layouts
**Created**: 2026-12-11

## Origin

> User requested after shipping PR #1341 (`261211-da6d-pi-composer-and-paste-chips`):
> "once the PR for that is ready, also scope out gig's screen schme update - and the corresponding changes in hexokit as two intakes."
>
> Companion to `gig` change `261211-x4gw-screen-layouts-and-pi-facts`, which adds `screen.layouts` and `screen.dialogs` across `gig`'s 8 shipped CLI definitions (including `pi.yaml`).

## Why

1. **Per-CLI composer layout rules are still hardcoded in `internal/promptscan/composer.go`**:
   Constitution Principle III (*Wrap, Don't Reinvent*) states:
   > *"gig is the toolkit's owner of agent CLI facts — roles, launchers, chats, lifecycle events, skills directories, screen facts... A CLI that gig defines is supported without a hexokit release."*
   While `gig` already supplies `screen.composer` glyphs, `paste_chips`, `image_chips`, `walls`, and `popups`, `app/backend/internal/promptscan/composer.go` still hardcodes per-CLI layout branches and constants:
   - `lastDialogRow` hardcodes `"Copilot needs information."`, `"Confirm folder trust"`, `"Welcome back! You are currently not signed in."`, and `"Trust this project?"`.
   - `scanBorderedComposer` hardcodes Copilot's `" · @ files/ses"` / `"Run on: "` markers and `wrapWidth -= 4`, Codex's `›` `wrapWidth--`, Kimi's `leftBorderDim` and `width - 5`, and `pi`'s `width - 1` / `statusDivider` / `scrollDivider`.
   - `scanOpenCode` and `applySGR` hardcode OpenCode's `width - 5` and RGB `[128, 128, 128]` placeholder color.

2. **`internal/gigfacts/testdata/clis-full.json` predates `pi` and `screen.layouts` / `screen.dialogs`**:
   Once `gig` ships `261211-x4gw-screen-layouts-and-pi-facts`, `gig clis --json --full` includes all 8 shipped CLIs (`agy`, `claude`, `codex`, `copilot`, `gemini`, `kimi`, `opencode`, `pi`) with `screen.layouts`, `screen.dialogs`, and `pi`'s `screen.paste_chips`. Consuming those facts in `gigfacts` and `promptscan` removes the remaining per-CLI screen constants from `hexokit` and drops the temporary `\[paste#\d+chars?\]` normalization shim in `gigfacts.ScreenSet()`.

## What Changes

### 1. Decode `screen.layouts` and `screen.dialogs` in `internal/gigfacts` (`app/backend/internal/gigfacts/gigfacts.go`)

Extend `gigfacts.Screen` and `gigfacts.ScreenSet`:

```go
type Screen struct {
	Composer   []string       `json:"composer"`
	Layouts    []ScreenLayout `json:"layouts"`
	Dialogs    []string       `json:"dialogs"`
	Walls      []Wall         `json:"walls"`
	PasteChips []string       `json:"paste_chips"`
	ImageChips []string       `json:"image_chips"`
	Popups     []string       `json:"popups"`
}

type ScreenLayout struct {
	Frame              string `json:"frame"`
	Glyph              string `json:"glyph,omitempty"`
	Indent             int    `json:"indent,omitempty"`
	WrapMargin         int    `json:"wrap_margin,omitempty"`
	TopMarker          string `json:"top_marker,omitempty"`
	BottomMarker       string `json:"bottom_marker,omitempty"`
	StatusTop          bool   `json:"status_top,omitempty"`
	ScrollBorders      bool   `json:"scroll_borders,omitempty"`
	DimBorderKeepsText bool   `json:"dim_border_keeps_text,omitempty"`
	PlaceholderRGB     []int  `json:"placeholder_rgb,omitempty"`
}
```

- `Facts.ScreenSet()` collects deduplicated `Layouts []ScreenLayout` and `Dialogs []string` across all CLI definitions (alongside `Composer`, `Walls`, `PasteChips`, `ImageChips`, `Popups`).
- Remove the `\[paste#\d+chars?\]` → `\[paste#\d+(?:\+\d+lines?|chars?)\]` normalization shim from `ScreenSet()` once `testdata/clis-full.json` and the minimum `gig` fixture include `pi`'s `paste_chips` directly.
- Refresh `app/backend/internal/gigfacts/testdata/clis-full.json` from the new `gig clis --json --full` output (8 CLIs including `pi`, `screen.layouts`, and `screen.dialogs`).

### 2. Drive `promptscan` from Installed `ScreenLayout` and `Dialogs` Facts (`app/backend/internal/promptscan/`)

- Add `promptscan.SetScreenLayouts(layouts []Layout, dialogs []string)` (and clear it in `ClearComposerGlyphs()`), wired from `cmd/rk/gig_facts.go` (`applyGigScreenFacts`) and test fixtures (`internal/promptscan/fixture_test.go`, `internal/inject/fixture_test.go`, `api/main_test.go`).
- Replace the hardcoded dialog title switch in `lastDialogRow` with membership in the installed `dialogs` set.
- Replace the hardcoded wrap-margin, indent, marker, dim-border, and placeholder-RGB branches in `scanBorderedComposer`, `scanOpenCode`, and `applySGR` with lookups against the installed `layouts` table.
- Preserve fallback compatibility when a caller or test only calls `SetComposerGlyphs` without `SetScreenLayouts` (defaulting to the standard glyph rules so unit tests that set only glyphs continue to work).

### 3. Tests (`app/backend/internal/gigfacts/`, `app/backend/internal/promptscan/`)

- Update `app/backend/internal/gigfacts/gigfacts_test.go` for the 8-CLI `clis-full.json` fixture and assert `ScreenSet().Layouts` and `ScreenSet().Dialogs`.
- Add unit tests in `app/backend/internal/promptscan/fixture_test.go` verifying that a custom `ScreenLayout` (e.g. a custom `divider` glyph/wrap-margin or a custom `dialogs` title) installed via `SetScreenLayouts` is recognized by `ScanComposerAtCursor` with no code change.

## Affected Memory

- `run-kit/agent-send`: (modify) Document that `promptscan` composer layouts and dialog titles are driven by `gig`'s `screen.layouts` and `screen.dialogs` facts.
- `run-kit/architecture/backend-packages`: (modify) Update `internal/gigfacts` and `internal/promptscan` package descriptions for `ScreenLayout` and `Dialogs`.

## Impact

- `app/backend/internal/gigfacts/gigfacts.go`
- `app/backend/internal/gigfacts/gigfacts_test.go`
- `app/backend/internal/gigfacts/testdata/clis-full.json`
- `app/backend/internal/promptscan/composer.go`
- `app/backend/internal/promptscan/scan.go`
- `app/backend/internal/promptscan/fixture_test.go`
- `app/backend/cmd/rk/gig_facts.go`
- `docs/memory/run-kit/agent-send.md`
- `docs/memory/run-kit/architecture/backend-packages.md`

## Open Questions

None.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Keep `promptscan` in-process in `hexokit` and feed it declarative `screen.layouts` and `screen.dialogs` from `gigfacts` | `inject.Engine.Send` runs `ScanComposerAtCursor` 10–20× per send in a tight 80ms loop; in-process table evaluation over cached `gig` facts avoids subprocess overhead and preserves `gig`'s tmux-free boundary | S:95 R:90 A:95 D:95 |
| 2 | Confident | Sequence after `gig` ships `261211-x4gw-screen-layouts-and-pi-facts` | `hexokit` refreshes `testdata/clis-full.json` from `gig clis --json --full` once the `gig` change lands | S:90 R:90 A:90 D:85 |
| 3 | Certain | Preserve `SetComposerGlyphs`-only fallback defaults for isolated unit tests | Keeps existing glyph-only unit tests working without boilerplate | S:85 R:95 A:90 D:90 |

3 assumptions (2 certain, 1 confident, 0 tentative, 0 unresolved).
