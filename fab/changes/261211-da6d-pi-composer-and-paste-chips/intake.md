# Intake: Fix Pi Composer Recognition and Paste-Chip Support

**Change**: 261211-da6d-pi-composer-and-paste-chips
**Created**: 2026-12-11

## Origin

> User reported after starting the operator on `pi+gemini` (`hexokit-2`):
> 1) It doesn't get the `/operator` (`/skill:operator`) message
> 2) It doesn't get the hexokit message to rename any tab when clicking "Fix tab name"
>
> Conversational investigation confirmed from live `rk-daemon:serve` logs and live `pi` pane captures that both failures are `pi`-specific (independent of the model behind `pi`) and asked to fix `pi`'s composer recognition and paste-chip support first, then scope out `gig`'s screen schema update and the corresponding `hexokit` changes as two follow-up intakes.

## Why

1. **Unattended prompt delivery to `pi` fails pre-paste with `ComposerUnrecognized`**:
   Both `rk operator` kickoff delivery (`inject.DeliverWhenReady` with `SendOpts{Submit: true, Unattended: true}`) and `POST /api/windows/{windowId}/operator-request` (`Fix tab name`, auto-name on idle, and all non-chat operator requests, plus cron fires, PR nudges, and `rk riff` typed task delivery) call `inject.Engine.Send` with `Unattended: true`.
   In unattended mode, `guardComposer` calls `promptscan.ScanComposerAtCursor` on the pre-paste baseline capture and returns `inject.ComposerUnrecognized{}` whenever `!c.Found`.
   `pi`'s TUI editor (`@earendil-works/pi-tui` `Editor` / `pi-coding-agent` `CustomEditor`) draws a top horizontal `───...───` border and a bottom horizontal `───...───` border with **no leading prompt glyph** (`paddingX = 0`, text and the inverse-video cursor `█` start at column `0`, wrapping at `width - 1`). When `pi` is working (`embedWorkingStatus: true`), `CustomEditor.renderTopBorder` embeds the status into the top border (`── <status> ──────...`), and when vertically scrolled, `Editor` embeds `─── ↑ N more ───` / `─── ↓ N more ───`.
   In `app/backend/internal/promptscan/composer.go`, `scanBorderedComposer` only matches a divider-framed region when `first.prompt()` finds a leading prompt glyph (`❯`, `›`, `>`). Because `pi` has no prompt glyph, `ScanComposerAtCursor` returns `Composer{Found: false}`:
   - `rk operator` fails kickoff delivery with `kickoff: undelivered reason=send-error prompt="/skill:operator"`.
   - `POST /api/windows/{windowId}/operator-request` (`fix-tab-name`) treats `ComposerUnrecognized{}` as a composer hold (`inject.IsComposerHold`), enqueues the request with `202 {"queued": true}`, and re-holds it on every idle tick forever.

2. **Multi-line pastes into `pi` (> 10 lines, including `fix-tab-name`) collapse into `[paste #N +M lines]`, which fails the echo probe**:
   In `@earendil-works/pi-tui`'s `Editor.handlePaste`, any paste with `> 10` lines or `> 1000` characters is collapsed into a marker:
   - `[paste #1 +13 lines]` when `pastedLines.length > 10` (`renderFixTabName` is 13 lines)
   - `[paste #1 1433 chars]` when `totalChars > 1000`
   When normalized by `stripForProbe` (all whitespace stripped), these become `[paste#1+13lines]` and `[paste#11433chars]`.
   Currently `gig`'s `screen.paste_chips` has `\[paste#\d+chars?\]` (on `kimi`, matching only the `chars` suffix) and no `paste_chips` entry on `pi`. Without `\[paste#\d+(?:\+\d+lines?|chars?)\]` in `ScreenSet().PasteChips`, a 13-line `fix-tab-name` paste into `pi` collapses to `[paste #1 +13 lines]` and fails `probeEcho` and `composerIsChip` (`409 probe_failure`, Enter withheld).

## What Changes

### 1. Recognize `pi`'s Glyph-Less Divider Composer (`app/backend/internal/promptscan/composer.go`)

Update `ScanComposerAtCursor` and `scanBorderedComposer` in `app/backend/internal/promptscan/composer.go`:

- **Bottom divider recognition (`composerBottomDivider`)**:
  Match both a pure horizontal rule `composerDivider(line)` (`len(line) >= 24 && strings.Trim(line, "─") == ""`) and `pi`'s downward scroll border (`piScrollDivider(line, "↓")` — `───... ↓ N more ...───`, ≥ 24 bytes).
- **Top divider recognition (`composerTopDivider(line, width)`)**:
  Match a pure `composerDivider(line)`, `pi`'s upward scroll border (`piScrollDivider(line, "↑")`), or `pi`'s working-status border (`piStatusDivider(line, width)` — `utf8.RuneCountInString(line) == width`, `strings.HasPrefix(line, "── ")`, and `strings.HasSuffix(line, "───")`).
- **Glyph-less divider composer branch in `scanBorderedComposer`**:
  When `!boxed` and `first.prompt()` is `false`:
  - Reject if the rows between `top` and `bottom` are a `pi` selector dialog (`isPiSelector(rows[top+1:])` — contains a row with `"↑↓"` or `"↑/↓"` alongside `"navigate"` or `"select"`).
  - Require either `cursorRow >= 0` (which `scanBorderedComposer` already bounds to `top < cursorRow && cursorRow < bottom`) or, when `cursorRow < 0` (cursor-less unit-test calls), `bottom >= len(allRows)-3` (at the bottom of the frame, leaving room only for `pi`'s 2-line cwd/stats footer) so historical dividers higher in scrollback are never matched without cursor evidence.
  - Read `rows[top+1:]` directly via `readComposer` (no 2-space prompt indent stripped), set `c.layout = dividerComposer`, `c.wrapWidth = width - 1` (`pi` reserves 1 column for the cursor when `paddingX == 0`), and `c.lastRow = len(rows) - 1`.
- **Dialog hint in `lastDialogRow`**:
  Accept `"↑↓"` alongside `"↑/↓"` when checking for selector navigation hints (`(strings.Contains(content, "↑/↓") || strings.Contains(content, "↑↓")) && (strings.Contains(content, "select") || strings.Contains(content, "navigate"))`).

### 2. Support `pi`'s `[paste #N +M lines]` and `[paste #N M chars]` Paste Chips (`app/backend/internal/gigfacts/`)

- In `app/backend/internal/gigfacts/gigfacts.go` (`Facts.ScreenSet()`):
  Normalize the `[paste #...]` chip pattern `\[paste#\d+chars?\]` to `\[paste#\d+(?:\+\d+lines?|chars?)\]` when building `ScreenSet.PasteChips` (and deduplicate via `pasteSeen`), so both `[paste #1 +13 lines]` (stripped: `[paste#1+13lines]`) and `[paste #1 1433 chars]` (stripped: `[paste#11433chars]`) match whether the host's installed `gig` binary emits the old `\[paste#\d+chars?\]` pattern or the widened `\[paste#\d+(?:\+\d+lines?|chars?)\]` pattern.
  This uses no agent CLI name literal in Go code (preserving `internal/agentnameguard`'s `TestNoAgentCLITables` invariant) and preserves the empty-facts invariant (`Facts{}.ScreenSet()` remains empty).
- Update `app/backend/internal/gigfacts/testdata/clis-full.json` to include the widened `\[paste#\d+(?:\+\d+lines?|chars?)\]` pattern.

### 3. Unit and Regression Tests (`app/backend/internal/promptscan/` and `app/backend/internal/inject/`)

- In `app/backend/internal/promptscan/composer_test.go`:
  - Test `pi` idle empty composer (`───\n\x1b[7m\x1b[39m \x1b[0m\n───` + 2-line footer, `Found: true, Text: "", Ghost: false`, `PadsInput() == true`, `EmptyAtCursor` and `MatchesSingleLineAtCursor` for `#rk-ready-probe`).
  - Test `pi` typed composer (`/skill:operator` with trailing inverse-video cursor space, multi-line wrapped input at `width - 1`, and `[paste #1 +13 lines]` chip).
  - Test `pi` working-status top border (`── ⠸ Working ───...───`) so post-Enter verification and active-pane steers recognize the cleared/occupied composer.
  - Test `pi` scroll borders (`─── ↑ 2 more ───` / `─── ↓ 1 more ───`).
  - Test `pi` selector dialog inside dividers (`↑↓ navigate  enter select  escape cancel`) is not mistaken for a composer.
- In `app/backend/internal/inject/inject_test.go`:
  - Add `"pi lines"` (`[paste #1 +13 lines]`) and `"pi chars"` (`[paste #1 1433 chars]`) to `TestSendObservedAgentChipEchoes`, including fresh chip submission, stale chip fail-closed, and unattended send into a `pi` divider composer.

## Affected Memory

- `run-kit/agent-send`: (modify) Document `pi`'s glyph-less divider composer (top/bottom `───` borders, working-status and scroll top borders, `width - 1` wrap width) and `[paste #N +M lines]` / `[paste #N M chars]` paste-chip recognition.

## Impact

- `app/backend/internal/promptscan/composer.go`
- `app/backend/internal/promptscan/composer_test.go`
- `app/backend/internal/gigfacts/gigfacts.go`
- `app/backend/internal/gigfacts/testdata/clis-full.json`
- `app/backend/internal/inject/inject_test.go`
- `docs/memory/run-kit/agent-send.md`

## Open Questions

None.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Recognize glyph-less `───` divider-framed composers in `promptscan` with `wrapWidth = width - 1` | Verified directly from `@earendil-works/pi-tui` `Editor.render` (`paddingX = 0`, `layoutWidth = width - 1`) and live `capture-pane -e` of `pi` on `hexokit-2` | S:95 R:90 A:95 D:95 |
| 2 | Certain | Recognize `pi`'s working-status (`── <status> ───...`) and scroll (`─── ↑/↓ N more ───`) borders | Verified from `CustomEditor.renderTopBorder` (`embedWorkingStatus: true` in `InteractiveMode`) and live working `pi` pane capture | S:95 R:90 A:95 D:95 |
| 3 | Certain | Widen `\[paste#\d+chars?\]` to `\[paste#\d+(?:\+\d+lines?|chars?)\]` in `gigfacts.ScreenSet()` and fixture | Verified from `@earendil-works/pi-tui` `Editor.handlePaste` (`[paste #N +M lines]` for `> 10` lines, `[paste #N M chars]` for `> 1000` chars) and `agentnameguard` constraints | S:95 R:90 A:95 D:95 |

3 assumptions (3 certain, 0 confident, 0 tentative, 0 unresolved).
