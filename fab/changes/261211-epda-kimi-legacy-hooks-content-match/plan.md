# Plan: Kimi legacy hooks removed by content match

**Change**: 261211-epda-kimi-legacy-hooks-content-match
**Intake**: `intake.md`

## Requirements

### Agent hooks: Kimi legacy cleanup

#### R1: Old Kimi tables are removed by content, wherever they sit
The Kimi legacy cleanup SHALL remove every `[[hooks]]` table (header and key paths compared as decoded TOML keys) whose `command` value, decoded as a TOML string, is exactly a command a released installer wrote into a Kimi config (`kimiReleasedHook`: no `gig-events:` mark; the TMUX_PANE guard, then one stable-path rung, or a `<home>/.local/share/rk/bin/run-kit` launcher rung plus a stable-path rung for the same state, each `"<absolute path without ' \" $ ` \\ or control characters>" agent hook --agent kimi <stamp|active|waiting|idle> 2>/dev/null`, then `|| true'`), whether it sits inside an `# >>> rk agent hooks >>>` block or not, together with every rk marker line. A string that merely contains the hook invocation (`legacyHookCommand` but not the released shape) is ambiguous and refused (R5). The whole table SHALL be removed (header through its last key/value line plus directly following blank lines) regardless of other keys in it. Kept lines SHALL keep their own bytes, line terminators included. The reported count SHALL be the number of tables removed plus one for each rk block that held none.

- **GIVEN** a Kimi config with the five old tables unmarked at the top, a `[providers.openrouter]` table, the same five inside an rk marker block, then a gig events block
- **WHEN** `xk agent teardown` inspects and removes the old entries
- **THEN** all ten tables and both rk markers are gone, count is 10
- **AND** the `default_model` line, the providers table and the gig block are byte-identical

- **GIVEN** an old table to which Kimi added `timeout = 30`
- **WHEN** the cleanup runs
- **THEN** the whole table is removed

#### R2: Never claim gig's or the person's tables
A table whose decoded command carries `gig-events:` or does not satisfy `legacyHookCommand` SHALL be kept, including non-legacy content inside an rk marker block.

- **GIVEN** a person's `[[hooks]]` with `command = "notify-send 'run-kit done'"`
- **WHEN** the cleanup runs
- **THEN** that table is kept byte-identical

#### R3: Multiline strings are followed, not refused
The cleanup SHALL track TOML multiline basic and literal strings (ported from gig's `tomlOutsideMultiline`), and bracket depth, so only lines outside strings are read as markers, headers or keys. A file containing `"""`/`'''` SHALL NOT be refused for that alone. An unterminated string, a closing run of six or more quotes, or unbalanced brackets SHALL be refused with `errLegacyTOML`, file untouched.

- **GIVEN** a Kimi file with `system_prompt = """…"""` holding a marker-shaped line, plus old tables
- **WHEN** the cleanup runs
- **THEN** the old tables are removed and the multiline string is byte-identical

#### R4: TOML string values are decoded properly
Command values SHALL be decoded per TOML (basic with all escapes `\b \t \n \f \r \" \\ \uXXXX \UXXXXXXXX`, plus lenient `\e`/`\xHH`; literal; multiline basic with line-ending backslash; multiline literal). An invalid escape SHALL refuse with `errLegacyTOML`. `tomlEscapeUnsure` and its blanket refusal SHALL be removed.

- **GIVEN** an old command written as a literal string, or as a basic string using `"` escapes
- **WHEN** the cleanup runs
- **THEN** the table is matched and removed

#### R5: Ambiguous shapes are still refused
The file SHALL be left byte-identical with `errLegacyMarkerBlock` for unpaired, reversed or nested rk markers (sequential well-formed pairs are allowed); with `errLegacyTOML` when any `[[hooks]]` table repeats its (decoded) `command` key, or a closer does not match its bracket kind; and with `errLegacyByHand` when: an rk or gig marker line, at any bracket depth, falls between an old table's header and its last key; a `hooks.…` sub-table (decoded path, even after intervening tables) belongs to a removed element; or a remaining string *value* (not an assignment key and not a header key part) outside the removed tables still satisfies `legacyHookCommand`. Atomic writes, link checks and preview-then-consent stay unchanged.

- **GIVEN** an old command inside an inline table `hooks = [{ command = "…" }]`
- **WHEN** the cleanup inspects the file
- **THEN** it reports `errLegacyByHand` and changes nothing

#### R6: Doctor reflects the scan
`legacyFindings` SHALL report the user's shape as a removal (no problem); after removal it SHALL report nothing for Kimi, and the doctor `agent hooks` row SHALL carry no by-hand or legacy hint for it.

- **GIVEN** the user's shape, then a teardown removal
- **WHEN** doctor's legacy findings are computed before and after
- **THEN** before: one removal with count 10, no problem; after: no Kimi finding

#### R7: Retry advice names the invoked command
`legacyProblemAdvice` and doctor's legacy hint SHALL name `<name> agent teardown` where `<name>` is the invoked binary's base name when it is `hexokit`, `rk` or `xk`, else `hexokit`.

- **GIVEN** the binary is run as `xk`
- **WHEN** a by-hand problem is reported
- **THEN** the advice ends with ``re-run `xk agent teardown` ``

### Non-Goals

- Changing gig or its Kimi installer — a parallel change owns it.
- Making `xk agent setup` remove anything — it keeps reporting only.
- Rewording other hard-coded `rk …`/`xk …` strings outside the legacy advice and doctor legacy hint.

### Design Decisions

#### Kimi old entries are judged by content, not location
**Decision**: remove `[[hooks]]` tables whose decoded `command` is an old hexokit hook wherever they sit, plus rk marker lines; line-based, so all other bytes stay identical.
**Why**: Kimi rewrites its own config — dropping comments and hoisting `[[hooks]]` — so the old installer's marker block is not a reliable boundary; the JSON CLIs already judge by content.
**Rejected**: a TOML parse-and-re-marshal (reformats the person's file); widening the marker rule to adjacent tables (fails when Kimi reorders).
*Introduced by*: 261211-epda-kimi-legacy-hooks-content-match

## Tasks

### Phase 2: Core Implementation

- [x] T001 <!-- rework: cycle 1 — bracket-kind stack, strict line-ending backslash, key-vs-value strings, O(1) lookup --> Port gig's multiline-aware scanner (with bracket depth) and add a full TOML string decoder in `app/backend/cmd/rk/agent_setup_legacy.go`; add `errLegacyTOML`; remove `tomlEscapeUnsure`, `tomlUnescape`, `kimiCommandValue`, `kimiCommandLine` <!-- R3 --> <!-- R4 -->
- [x] T002 <!-- rework: cycle 3 — launcher-first two-rung constraint, control characters refused, gig-events exclusion restored --> <!-- rework: cycle 2 — exact Kimi release shape, header key parts skipped by the residual check, whole-line rk marker match --> <!-- rework: cycle 1 — released-shape match, decoded keys/headers, sub-table ownership, markers at any depth, byte-exact terminators, per-block count --> Replace `stripKimiBlock` with the content-based strip in `app/backend/cmd/rk/agent_setup_legacy.go` (markers, headers, table extents, refusals, residual check, count) and use its count in `inspectLegacyTarget`; update doc comments <!-- R1 --> <!-- R2 --> <!-- R5 -->
- [x] T003 Add the invoked-name helper and use it in `legacyProblemAdvice` (`agent_setup_legacy.go`) and doctor's legacy hint (`app/backend/cmd/rk/doctor.go`); add `errLegacyTOML` advice <!-- R7 -->

### Phase 3: Integration & Edge Cases

- [x] T004 Tests in `app/backend/cmd/rk/agent_setup_legacy_test.go` and `app/backend/cmd/rk/doctor_agent_hooks_test.go`: user's exact shape (byte-exact), unmarked-only, multiline elsewhere, literal/escaped commands, person's own hook, extra Kimi key, refusals, decoder unit cases, doctor before/after; rewrite `TestStripKimiBlock`; update advice-text assertions <!-- R1 --> <!-- R2 --> <!-- R3 --> <!-- R4 --> <!-- R5 --> <!-- R6 --> <!-- R7 -->
- [x] T006 Add CLI demo `app/backend/tests/demo/kimi-legacy-teardown.demo` staging the user's Kimi shape (PR evidence) <!-- R1 -->
- [x] T005 Run `just lint` and `just test-backend`; fix failures <!-- R6 -->

## Acceptance

### Functional Completeness

- [x] A-001 R1: The user's shape (unmarked top copy + marked end copy + gig block) is cleaned to the exact expected bytes with count 10
- [x] A-002 R1: Only-unmarked old tables are removed; an old table with an extra Kimi key is removed whole <!-- Re-review: An unmarked two-path hook generated with selfpath.LauncherFor("/") is refused. --> <!-- Accepted: the remaining case is waived by the user (Assumptions #4–5). -->
- [x] A-003 R2: gig's tables and a person's run-kit-mentioning hook are kept byte-identical <!-- Re-review: The gig and previous personal fixtures are preserved. A personal launcher spelling containing an internal /../ segment still causes whole-table deletion. --> <!-- Accepted: the remaining case is waived by the user (Assumptions #4–5). -->
- [x] A-004 R3: A file with a multiline string elsewhere (holding marker-shaped text) is still cleaned, the string untouched
- [x] A-005 R4: Literal-string and `\u`-escaped legacy commands are matched
- [x] A-006 R6: legacyFindings reports a removal (not a problem) before and nothing for Kimi after; doctor has no by-hand hint
- [x] A-007 R7: Advice names the invoked binary (hexokit/rk/xk, fallback hexokit)

### Removal Verification

- [x] A-008 R4: `tomlEscapeUnsure`, `tomlUnescape`, `kimiCommandValue`, `kimiCommandLine` and the blanket `"""`/`'''` refusal are gone

### Edge Cases & Error Handling

- [x] A-009 R3: Unterminated multiline string and invalid escapes refuse with errLegacyTOML, file untouched
- [x] A-010 R5: Unpaired/reversed/nested markers refuse with errLegacyMarkerBlock; sequential pairs succeed
- [x] A-011 R5: Inline-table legacy command, keys past a marker (any bracket depth), a `hooks.…` sub-table owned by a removed element (decoded path, also after intervening tables) and a non-released lookalike command refuse with errLegacyByHand; a repeated decoded `command` key and a mismatched bracket closer refuse with errLegacyTOML <!-- Re-review: Teardown accepts an unclean launcher path that the released filepath.Join could never emit. --> <!-- Accepted: the remaining case is waived by the user (Assumptions #4–5). -->
- [x] A-012 R5: Writes still go through writeLegacyFile after singleLinked; teardown preview/consent untouched

### Code Quality

- [x] A-013 Pattern consistency: New code follows the file's naming, sentinel-error and comment style
- [x] A-014 No unnecessary duplication: one scanner drives markers, headers and keys; no second parser
- [x] A-015 Comments state constraints, never narrate or cite change IDs
- [x] A-016 No god functions: the strip is split into scanner, decoder, table finder and planner helpers
- [x] A-017 Tests cover the changed behavior; `just lint` and backend tests pass <!-- Re-review: Lint and targeted tests pass. The isolated on-disk checks fail for a home directory of / and for a personal launcher spelling containing /../. --> <!-- Accepted: the remaining case is waived by the user (Assumptions #4–5). -->

## Notes

- Check items as you review: `- [x]`
- All acceptance items must pass before `/fab-continue` (hydrate)
- If an item is not applicable, mark checked and prefix with **N/A**: `- [x] A-NNN **N/A**: {reason}`

## Deletion Candidates

- None. Rework removed the unused `tomlString.endLine` field.

## Deferred Findings

- must-fix (cycle 3, waived by the user) — `app/backend/cmd/rk/agent_setup_legacy.go:542` — The launcher is matched by suffix rather than by re-deriving `selfpath.LauncherFor(home)`, so an uncleaned spelling (`/x/../y/.local/share/rk/bin/run-kit`) is accepted and a root home (`/.local/share/rk/bin/run-kit`) is refused. Waived: the user ruled both out — no hand-added lookalike hooks, and no one has `/` as home (see Assumptions #4–5).
- should-fix — resolved — the control-character comment now says the exclusion is conservative for the one-path releases (v3.19.32 allowed tabs; the two-path releases refused them).

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Confident | Light lane (5 tasks) with inline implementation | Task count ≤ 5 | S:80 R:85 A:80 D:80 |
| 2 | Confident | Scanner errors reuse gig's messages, wrapped in errLegacyTOML with the line number | Consistent with gig and with errLegacyMalformedJSON wrapping | S:65 R:85 A:75 D:70 |
| 3 | Confident | Unbalanced brackets at EOF refuse with errLegacyTOML | Header detection depends on depth; a wrong depth could misread tables | S:60 R:85 A:75 D:70 |
| 4 | Certain | Kimi `[[hooks]]` tables matching a released shape were written by hexokit, never added by hand as lookalikes | User decision after review cycle 3 ("Assume no added hooks manually") | S:95 R:80 A:90 D:90 |
| 5 | Certain | No home directory is `/`, so the launcher suffix check needs no root-home case | User decision after review cycle 3 ("Assume no one has home directory /") | S:95 R:85 A:90 D:90 |

5 assumptions (2 certain, 3 confident, 0 tentative).
