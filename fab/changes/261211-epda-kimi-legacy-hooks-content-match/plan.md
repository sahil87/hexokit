# Plan: Kimi legacy hooks removed by content match

**Change**: 261211-epda-kimi-legacy-hooks-content-match
**Intake**: `intake.md`

## Requirements

### Agent hooks: Kimi legacy cleanup

#### R1: Old Kimi tables are removed by content, wherever they sit
The Kimi legacy cleanup SHALL remove every `[[hooks]]` table whose `command` value, decoded as a TOML string, satisfies `legacyHookCommand`, whether it sits inside an `# >>> rk agent hooks >>>` block or not, together with every rk marker line. The whole table SHALL be removed (header through its last key/value line plus directly following blank lines) regardless of other keys in it. Bytes outside removed lines SHALL be unchanged. The reported count SHALL be the number of tables removed (an rk block holding no old table counts 1).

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
The file SHALL be left byte-identical with `errLegacyMarkerBlock` for unpaired, reversed or nested rk markers (sequential well-formed pairs are allowed), and with `errLegacyByHand` when: an rk or gig marker line falls between an old table's header and its last key; a `[hooks.…]` sub-table directly follows an old table; a table repeats `command`; or a remaining string value outside the removed tables (e.g. an inline table) still decodes to a legacy command. Atomic writes, link checks and preview-then-consent stay unchanged.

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

- [x] T001 Port gig's multiline-aware scanner (with bracket depth) and add a full TOML string decoder in `app/backend/cmd/rk/agent_setup_legacy.go`; add `errLegacyTOML`; remove `tomlEscapeUnsure`, `tomlUnescape`, `kimiCommandValue`, `kimiCommandLine` <!-- R3 --> <!-- R4 -->
- [x] T002 Replace `stripKimiBlock` with the content-based strip in `app/backend/cmd/rk/agent_setup_legacy.go` (markers, headers, table extents, refusals, residual check, count) and use its count in `inspectLegacyTarget`; update doc comments <!-- R1 --> <!-- R2 --> <!-- R5 -->
- [x] T003 Add the invoked-name helper and use it in `legacyProblemAdvice` (`agent_setup_legacy.go`) and doctor's legacy hint (`app/backend/cmd/rk/doctor.go`); add `errLegacyTOML` advice <!-- R7 -->

### Phase 3: Integration & Edge Cases

- [x] T004 Tests in `app/backend/cmd/rk/agent_setup_legacy_test.go` and `app/backend/cmd/rk/doctor_agent_hooks_test.go`: user's exact shape (byte-exact), unmarked-only, multiline elsewhere, literal/escaped commands, person's own hook, extra Kimi key, refusals, decoder unit cases, doctor before/after; rewrite `TestStripKimiBlock`; update advice-text assertions <!-- R1 --> <!-- R2 --> <!-- R3 --> <!-- R4 --> <!-- R5 --> <!-- R6 --> <!-- R7 -->
- [x] T005 Run `just lint` and `just test-backend`; fix failures <!-- R6 -->

## Acceptance

### Functional Completeness

- [ ] A-001 R1: The user's shape (unmarked top copy + marked end copy + gig block) is cleaned to the exact expected bytes with count 10
- [ ] A-002 R1: Only-unmarked old tables are removed; an old table with an extra Kimi key is removed whole
- [ ] A-003 R2: gig's tables and a person's run-kit-mentioning hook are kept byte-identical
- [ ] A-004 R3: A file with a multiline string elsewhere (holding marker-shaped text) is still cleaned, the string untouched
- [ ] A-005 R4: Literal-string and `\u`-escaped legacy commands are matched
- [ ] A-006 R6: legacyFindings reports a removal (not a problem) before and nothing for Kimi after; doctor has no by-hand hint
- [ ] A-007 R7: Advice names the invoked binary (hexokit/rk/xk, fallback hexokit)

### Removal Verification

- [ ] A-008 R4: `tomlEscapeUnsure`, `tomlUnescape`, `kimiCommandValue`, `kimiCommandLine` and the blanket `"""`/`'''` refusal are gone

### Edge Cases & Error Handling

- [ ] A-009 R3: Unterminated multiline string and invalid escapes refuse with errLegacyTOML, file untouched
- [ ] A-010 R5: Unpaired/reversed/nested markers refuse with errLegacyMarkerBlock; sequential pairs succeed
- [ ] A-011 R5: Inline-table legacy command, keys past a marker, a following `[hooks.…]` sub-table and duplicate `command` refuse with errLegacyByHand
- [ ] A-012 R5: Writes still go through writeLegacyFile after singleLinked; teardown preview/consent untouched

### Code Quality

- [ ] A-013 Pattern consistency: New code follows the file's naming, sentinel-error and comment style
- [ ] A-014 No unnecessary duplication: one scanner drives markers, headers and keys; no second parser
- [ ] A-015 Comments state constraints, never narrate or cite change IDs
- [ ] A-016 No god functions: the strip is split into scanner, decoder, table finder and planner helpers
- [ ] A-017 Tests cover the changed behavior; `just lint` and backend tests pass

## Notes

- Check items as you review: `- [x]`
- All acceptance items must pass before `/fab-continue` (hydrate)
- If an item is not applicable, mark checked and prefix with **N/A**: `- [x] A-NNN **N/A**: {reason}`

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Confident | Light lane (5 tasks) with inline implementation | Task count ≤ 5 | S:80 R:85 A:80 D:80 |
| 2 | Confident | Scanner errors reuse gig's messages, wrapped in errLegacyTOML with the line number | Consistent with gig and with errLegacyMalformedJSON wrapping | S:65 R:85 A:75 D:70 |
| 3 | Confident | Unbalanced brackets at EOF refuse with errLegacyTOML | Header detection depends on depth; a wrong depth could misread tables | S:60 R:85 A:75 D:70 |

3 assumptions (0 certain, 3 confident, 0 tentative).
