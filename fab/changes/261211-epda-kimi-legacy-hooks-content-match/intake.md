# Intake: Kimi legacy hooks removed by content match

**Change**: 261211-epda-kimi-legacy-hooks-content-match
**Created**: 2026-12-11

## Origin

One-shot brief pasted by the user, asking for `/fab-new` with the brief and then `/fab-fff` to ship a PR. Verbatim core:

> let `xk agent teardown` remove old-format run-kit Kimi hooks by matching their content, not only inside the comment-marked block.
>
> `xk agent teardown` fails with:
> `Error: agent hooks: /home/sahil/.kimi-code/config.toml: old run-kit hook entries sit where they cannot be removed automatically — remove the run-kit entries by hand, then re-run `rk agent teardown``
>
> The user's `~/.kimi-code/config.toml` holds the five old run-kit hooks (SessionStart, TurnStarted, PreToolUse, PermissionRequest, Stop; commands like `/bin/sh -c '[ -n "$TMUX_PANE" ] || exit 0; "/home/sahil/.local/share/rk/bin/run-kit" agent hook --agent kimi stamp 2>/dev/null || ... || true'`) twice: once unmarked at the top of the file (lines 3-21, between `default_model` and `[providers.openrouter]`), and once inside the `# >>> rk agent hooks >>>` / `# <<< rk agent hooks <<<` block near the end. Kimi-code appears to rewrite config.toml (dropping comments, hoisting `[[hooks]]`), after which the old installer appended a fresh marked block. [...] Do not edit the user's real config; reproduce in tests.
>
> What to change (removal only; `xk agent setup` keeps only reporting old entries): (1) remove every `[[hooks]]` table whose decoded `command` is an old-format hexokit hook (`legacyHookCommand`), wherever it sits, plus the marker block lines; remove the whole table even if Kimi added extra keys; never touch gig's tables (`gig-events:` tag) or the person's own hooks. (2) Stop refusing any file containing `"""`/`'''`; port gig's `tomlOutsideMultiline` (gig repo `src/internal/events/install_toml.go`); refuse only what genuinely cannot be parsed safely. (3) Replace the `tomlEscapeUnsure` refusal with proper decoding of the TOML string value (basic and literal, all escapes). (4) Keep the safety posture: `writeLegacyFile`, hard-link/symlink checks, preview-then-consent, `errLegacyMarkerBlock` for genuinely malformed marker arrangements. (5) `xk doctor` uses the same scan (`legacyFindings`) — verify its report improves. (6) Minor: the repair advice hard-codes `rk agent teardown`; name the command the person actually ran (or a neutral form) if cheap.
>
> Tests: unmarked copy at top + marked copy at end (the user's exact shape) → both removed, gig block and other content byte-identical; only-unmarked legacy tables → removed; a Kimi file with a multiline string elsewhere → still cleaned; a legacy command written as a literal string or with other escapes → still matched; a person's own hook mentioning run-kit but not matching the old form → left alone; doctor reports no by-hand problem afterwards.
>
> Context: a parallel agent is changing gig's Kimi installer to match gig's own hooks by content. Don't change gig from here.

## Why

**Pain.** On the user's machine `xk agent teardown` aborts its Kimi half with `errLegacyByHand`. `stripKimiBlock` (`app/backend/cmd/rk/agent_setup_legacy.go:543`) only ever removes the comment-delimited `# >>> rk agent hooks >>>` … `# <<< rk agent hooks <<<` block, and refuses the whole file when an old command appears anywhere outside it. Kimi-code rewrites `config.toml` on its own (it drops comments and hoists `[[hooks]]` tables to the top), so after one rewrite plus one more run of the old installer the file holds the same five old tables twice — once unmarked at the top, once in a fresh marked block at the end. That is the normal, expected end state of the old installer on Kimi, not a corner case.

**Consequence.** Because the Kimi file is then a "problem", `protectGigRows` (`agent_setup.go:947`) also keeps gig's Kimi row out of `gig events rm`, so teardown leaves Kimi entirely untouched — neither the old entries nor gig's go. `xk doctor` (`legacyFindings` → `agentHooksCheck`, `doctor.go:1358`) reports the same by-hand problem forever. The only remedy today is hand-editing a TOML file the person did not write.

**Why this approach.** The old entries are recognizable by content — `legacyHookCommand` already defines them for every JSON CLI; the Kimi path is the only one that judges by location (inside the markers) instead of by what the entry is. Switching Kimi to the same content rule makes teardown claim exactly what the old installer wrote, wherever Kimi moved it, and nothing else. The two blanket refusals (any `"""`/`'''` in the file; any command line with an escape other than `\"`/`\\`) were stand-ins for a real TOML string scanner and decoder; with those in place the cleanup can judge the bytes instead of refusing them.

**Rejected alternatives.** Keeping location-based removal and only widening it to "also remove unmarked tables directly adjacent to the block" (still fails when Kimi reorders); a full TOML parse-and-re-marshal (would reformat the person's file — the byte-identical guarantee for everything else would be lost, and no TOML library is vendored); changing gig (explicitly out of scope — a parallel agent owns gig's Kimi installer).

## What Changes

All production changes are in `app/backend/cmd/rk/agent_setup_legacy.go` (plus one helper for the retry command name, see §6). Tests in `agent_setup_legacy_test.go`, `agent_setup_legacy_fixtures_test.go`, `doctor_agent_hooks_test.go`, and any teardown test that asserts Kimi counts or advice text.

### 1. Kimi legacy removal by content (`stripKimiBlock` → content-based strip)

Replace `stripKimiBlock(content) (string, bool, error)` with a content-based routine (suggested name `stripKimiLegacy(content string) (next string, count int, err error)`; the `legacyMarkerBlock` case of `inspectLegacyTarget` uses `count` instead of the hard-coded `1`). Algorithm, line-based so every byte not removed stays byte-identical:

1. `lines := strings.Split(content, "\n")`.
2. Run the ported TOML scanner (§2) to get, per line: whether it starts outside any multiline string, and the bracket depth (`[`/`{` minus `]`/`}`, counted outside strings and comments) at line start. A scanner error → refuse with a new sentinel (see §2).
3. **Markers.** Only lines that start outside a multiline string count. Collect lines whose trimmed text equals `kimiHooksBlockBegin` / `kimiHooksBlockEnd`. They must form a sequence of well-formed, non-nested begin/end pairs (zero or more pairs). An unpaired begin, a stray end, an end before its begin, or a begin inside an open block → `errLegacyMarkerBlock` (existing messages kept: "a block has no end marker", "a stray end marker without a begin marker", "the end marker comes before the begin marker", plus "a begin marker inside another block"). Several sequential well-formed pairs are allowed (not "genuinely malformed"). A marker-shaped line inside a multiline string is string content, never a marker.
4. **Table headers.** A line is a table header when it starts outside a multiline string, at bracket depth 0, and its trimmed text starts with `[`. (Depth tracking is what keeps a continuation line of a multi-line array such as `  ["x"],` from being read as a header.) A `[[hooks]]` header is recognized after stripping a trailing comment and all whitespace: `[[hooks]]` exactly.
5. **A `[[hooks]]` table's TOML extent** is its header line up to (not including) the next table header, or EOF — TOML's own rule; comments and markers do not end a table.
6. **Judging a table.** Within the extent, find the key/value lines at depth 0 outside multiline strings. The table is an old hexokit hook when its `command` key's value decodes (§3) to a string `s` with `legacyHookCommand(s) == true`. `legacyHookCommand` already returns false for anything carrying `gig-events:`, so gig's tables are never claimed; a person's hook that merely mentions `run-kit` (e.g. `command = "notify-send run-kit done"`) is not matched. A `command` that is not a string (array, number) → not an old hook. Other keys in the table (`event`, `matcher`, a `timeout` Kimi added, anything) do not matter: the whole table was hexokit's.
7. **Removed lines for an old table:** the header line through the last key/value line of the table (including a multi-line value's continuation lines), plus the blank lines directly after it. Comment lines between the header and the last key go with it; comment lines after the last key (and anything after them) stay.
8. **Refusals inside a table (errLegacyByHand, file untouched):**
   - an rk marker line or a gig marker line (`# >>> gig events:` / `# <<< gig events:` prefixes) lies between an old table's header and its last key/value line — i.e. keys of that TOML table continue past a block boundary, so the table's ownership is mixed;
   - an old table is followed (as its next header) by a sub-table of the array element (`[hooks.…]` / `[[hooks.…]]`), which would re-attach to the previous element once the table is gone;
   - a table has two `command` keys (invalid TOML; cannot judge).
9. **Marker lines** of every rk block are removed. Non-legacy content inside a marked block (a person's own table or comment) is kept in place.
10. **Residual check.** After the planned removals, decode every string value that remains outside comments (all four TOML string forms). If any remaining one is `legacyHookCommand` → `errLegacyByHand` (an old command in a shape the cleanup does not edit: an inline table `hooks = [{…}]`, a `command` under some other table, etc.). This replaces the old `outside(lo, hi)` check.
11. `count` = number of old `[[hooks]]` tables removed. An rk marker block with no old tables in it (an empty or person-edited block) still counts as 1 so the markers get removed and the preview says something. `count == 0` → `found == false`, nothing to write.
12. Unchanged around it: `inspectLegacyTarget` still reads through `readLegacyFile`, checks `singleLinked(t.blockPath)` before planning a write, returns `legacyInspection{count, next}`; `removeLegacyTarget` re-inspects at write time and writes through `writeLegacyFile` (atomic, symlink-following, mode kept). Preview-then-consent in `agentTeardownStep` is unchanged. `xk agent setup` still only reports (`reportLegacyEntries`).

Worked example — the user's shape (abridged; `CMD(x)` = `tomlBasicString(legacyAgentStateHookCommand(launcher, stable, x, "kimi"))`):

```toml
default_model = "kimi-k2"

[[hooks]]
event = "SessionStart"
command = CMD(stamp)

[[hooks]]
event = "TurnStarted"
command = CMD(active)
… (PreToolUse, PermissionRequest, Stop)

[providers.openrouter]
api_key = "…"

# >>> rk agent hooks >>>
[[hooks]]
event = "SessionStart"
command = CMD(stamp)

… (the other four)
# <<< rk agent hooks <<<
# >>> gig events: hexokit >>>
[[hooks]]
event = "SessionStart"
command = "… gig-events:hexokit …"

# <<< gig events: hexokit <<<
```

After: `default_model = "kimi-k2"\n\n[providers.openrouter]\napi_key = "…"\n\n` followed by the gig block byte-identical; count = 10.

### 2. Port gig's multiline-aware scanner

Port `tomlOutsideMultiline`, `scanTOMLStrings`, `findTOMLQuote`, `findTOMLMultilineClose` from `~/code/sahil87/gig/src/internal/events/install_toml.go` (lines 140–286) into `agent_setup_legacy.go` (hexokit cannot import gig's `internal` package). Adaptations:
- The scanner also tracks bracket depth (`[`, `{` vs `]`, `}`) outside strings and comments, so step 4 can tell headers from array continuation lines.
- gig refuses a *gig* marker-shaped line inside a multiline string; here a marker-shaped line inside a multiline string is simply string content (the scanner already knows it is inside a string), so it is ignored, not refused.
- Errors the scanner raises — an unterminated single-line string, a multiline string with no end, a closing run of six or more quotes, unbalanced brackets at EOF — become a new sentinel, e.g. `errLegacyTOML = errors.New("the file's TOML strings or brackets cannot be followed safely")`, wrapped with the line number. Its advice (`legacyProblemAdvice`): "fix the file's TOML (or remove the run-kit entries by hand), then re-run `<teardown command>`". The file is left byte-identical.
- The old blanket refusal `strings.Contains(content, `"""`) || strings.Contains(content, "'''")` is deleted.

### 3. Proper TOML string decoding

Delete `tomlEscapeUnsure`, `tomlUnescape`, `kimiCommandValue`, `kimiCommandLine`. Add a decoder for a TOML value that starts at a given position, returning the decoded string (or "not a string"):
- basic `"…"`: escapes `\b \t \n \f \r \" \\ \uXXXX \UXXXXXXXX` (TOML 1.0) and, leniently, `\e` and `\xHH` (TOML 1.1). An invalid escape or a `\u`/`\U` that is not a valid Unicode scalar → `errLegacyTOML` (the file is not valid TOML; it cannot be judged safely).
- literal `'…'`: verbatim.
- multiline basic `"""…"""`: first newline directly after the opening delimiter trimmed; line-ending backslash trims the newline and following whitespace; same escapes; closing run of 3–5 quotes per the TOML spec (one or two quotes before the delimiter are content).
- multiline literal `'''…'''`: verbatim, first newline trimmed.

So a command Kimi re-quoted (literal string) or re-escaped (`"` for `"`, `\t`) is judged as the command it holds.

### 4. Safety posture kept

`writeLegacyFile`, `deleteLegacyFile`, `singleLinked`, `requirePlainFile`, `readLegacyFile` (bounded, regular-file) are unchanged and still on the Kimi path. Every refusal leaves the file byte-identical and is reported as a `legacyProblem`. `errLegacyMarkerBlock` stays for genuinely malformed marker arrangements. The update of `errLegacyByHand`'s doc comment drops "a Kimi command outside its block, or a Kimi file holding TOML multiline strings" and names the remaining Kimi by-hand cases (§1 step 8 and step 10).

### 5. Doctor

`agentHooksCheck` (`doctor.go`) consumes `legacyFindings`, which wraps `scanLegacy` → `countLegacyEntries` → `inspectLegacyTarget`. No doctor code change is expected: for the user's shape the finding becomes a removal (count 10) instead of a problem, so the row says "10 entries an older xk installed in …/config.toml — run `… agent teardown && … agent setup`", and after teardown it reports no legacy finding at all. Verify with a test.

### 6. Retry command naming (cheap)

`legacyProblemAdvice` hard-codes ``re-run `rk agent teardown` `` in every branch, and doctor's hint says `rk agent teardown && rk agent setup`. Add one helper (e.g. `cliName()` in `cmd/rk`) returning `filepath.Base(os.Args[0])` when it is one of `hexokit`, `rk`, `xk` (all three are installed names — Homebrew links `hexokit`, `rk`, `xk`), else `hexokit` (the cobra root `Use`; covers `rk.test` under `go test` and renamed binaries). Use it in `legacyProblemAdvice` (`re-run `<name> agent teardown``) and in the doctor legacy hint. Other hard-coded `rk …` / `xk …` strings elsewhere stay out of scope. Tests asserting the literal `rk agent teardown` are updated to assert the helper's output.

### Tests to add (all in Go unit tests; never touch the real `~/.kimi-code`)

Using `legacyKimiBlock` / `legacyAgentStateHookCommand` / `tomlBasicString` from the fixtures file, plus a fixture for gig's block (`# >>> gig events: hexokit >>>` … with a command containing `gig-events:hexokit`):

1. **User's exact shape**: `default_model` line, blank, five unmarked old tables, `[providers.openrouter]` table, the marked block, a gig block → all ten old tables and both rk markers removed; output equals the expected string exactly (gig block and other content byte-identical); count 10; via `removeLegacyTarget` the file on disk matches.
2. **Only unmarked old tables** (no markers) → removed, count 5.
3. **Multiline string elsewhere** (`system_prompt = """\nline\n# >>> rk agent hooks >>>\n"""` plus old tables) → old tables removed, the multiline string byte-identical, the marker-shaped text inside it untouched.
4. **Re-quoted/re-escaped commands**: a legacy command written as a TOML literal string `'…'` (where the command has no `'`; use the inline-form or a hand-built `agent hook --agent kimi` command without single quotes), and as a basic string with `"` / `\t`-style escapes → matched and removed.
5. **Person's own hook** mentioning run-kit but not the old form (`command = "notify-send 'run-kit done'"`) → kept; an extra key Kimi added to an old table (`timeout = 30`) → whole table removed.
6. **Doctor**: with the user's shape, `legacyFindings` yields a removal (no problem) for Kimi; after `removeLegacyTarget`, `legacyFindings` yields nothing for Kimi, and `agentHooksCheck` reports no by-hand / no legacy hint.
7. Refusals still refuse (byte-identical file): unterminated multiline string → `errLegacyTOML`; unpaired / nested / reversed markers → `errLegacyMarkerBlock`; old command in an inline table → `errLegacyByHand`; old table whose keys continue past an rk end marker → `errLegacyByHand`; invalid escape in a string → `errLegacyTOML`.
8. Rewrite `TestStripKimiBlock` cases to the new semantics: "markers inside a string value" now finds nothing (no error); "an old command outside the block" and "an old command and no block" now succeed; "a command line with a \u escape" (not a legacy command once decoded) succeeds; "two blocks" (two well-formed sequential pairs) now succeeds.

## Affected Memory

- `run-kit/agent-state`: (modify) § Teardown — Kimi old entries are recognized by content (`[[hooks]]` tables whose decoded `command` is an old hook, wherever they sit, plus the rk marker lines) rather than only the marker block; the list of files left byte-identical drops "TOML multiline strings that could hold marker-shaped text" and "an old command outside the Kimi block", and gains "TOML strings/brackets the scanner cannot follow" and the remaining Kimi by-hand shapes; § Design Decisions "Teardown claims only what the old installers wrote" updated for Kimi's content rule (why: Kimi rewrites its own config, hoisting tables and dropping comments).

## Impact

- `app/backend/cmd/rk/agent_setup_legacy.go` — Kimi strip rewritten; TOML scanner + string decoder added; `tomlEscapeUnsure`/`tomlUnescape`/`kimiCommandValue`/`kimiCommandLine` removed; new `errLegacyTOML` + advice; retry-command helper used in advice.
- `app/backend/cmd/rk/doctor.go` — legacy hint uses the retry-command helper (text-only change).
- `app/backend/cmd/rk/agent_setup.go` — no logic change expected (`protectGigRows` simply stops protecting Kimi when the scan no longer flags it).
- Tests: `agent_setup_legacy_test.go`, `doctor_agent_hooks_test.go`, possibly teardown tests asserting Kimi counts.
- CLI output changes (teardown/doctor text, Kimi removal count) → per Constitution § PR Evidence, a CLI demo command list under `app/backend/tests/demo/` with Before/After transcripts is required if the demo rig can stage a Kimi config in its fresh HOME; otherwise state the reason with `No evidence:`.
- No frontend, API, or gig changes.

## Open Questions

- None blocking; the extent and refusal rules above are the agent's resolution of "remove the whole table" vs. "never touch the person's content".

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Match old Kimi tables by decoded `command` via `legacyHookCommand`, wherever they sit; remove the whole table regardless of extra keys | Stated verbatim in the brief (item 1) | S:95 R:80 A:90 D:90 |
| 2 | Certain | Do not change gig; port its scanner instead of importing | Brief says so; gig's package is `internal` | S:95 R:85 A:95 D:95 |
| 3 | Certain | Keep writeLegacyFile, link checks, preview-then-consent, errLegacyMarkerBlock; setup keeps only reporting | Brief item 4 and the "removal only" scope | S:95 R:85 A:90 D:90 |
| 4 | Confident | Table extent = header to next header (TOML rule); removed lines = header..last key + trailing blanks; trailing comments kept; refuse when keys continue past a marker or a `[hooks.…]` sub-table follows | Agent's resolution of "whole table" vs byte-identical other content; refusing ambiguous ownership matches the existing posture | S:60 R:75 A:70 D:60 |
| 5 | Confident | Marker-shaped text inside a multiline string is ignored as string content (gig refuses instead) | Brief: refuse only what genuinely cannot be parsed safely; the scanner knows it is inside a string | S:65 R:80 A:70 D:65 |
| 6 | Confident | Several sequential well-formed rk marker pairs are allowed; nesting/unpaired/reversed stays errLegacyMarkerBlock | "genuinely malformed" wording; sequential pairs are unambiguous | S:55 R:80 A:70 D:65 |
| 7 | Confident | Non-legacy content inside a marked block is kept (only markers and old tables removed) | "Never touch … the person's own hooks" | S:70 R:80 A:75 D:70 |
| 8 | Confident | New `errLegacyTOML` sentinel for scanner/decoder failures, with its own advice | Distinct repair from "by hand"; mirrors errLegacyMalformedJSON | S:60 R:85 A:75 D:70 |
| 9 | Confident | Count = number of old tables removed (an empty rk block counts 1) | Matches other CLIs' per-entry counts and the "removed N run-kit entries" message | S:55 R:90 A:75 D:70 |
| 10 | Confident | Retry advice names `filepath.Base(os.Args[0])` when it is hexokit/rk/xk, else `hexokit`; applied to legacyProblemAdvice and doctor's legacy hint only | Brief item 6 "if cheap"; all three names are installed links | S:60 R:90 A:75 D:60 |
| 11 | Confident | Decoder accepts TOML 1.0 escapes plus lenient `\e`/`\xHH`; invalid escapes refuse with errLegacyTOML | Brief: "all escapes"; an invalid string genuinely cannot be judged | S:65 R:85 A:75 D:70 |
| 12 | Confident | Residual check: any remaining string value decoding to a legacy command → errLegacyByHand | Replaces the old outside-block check for shapes the strip does not edit (inline tables) | S:60 R:80 A:75 D:70 |

12 assumptions (3 certain, 9 confident, 0 tentative, 0 unresolved).
