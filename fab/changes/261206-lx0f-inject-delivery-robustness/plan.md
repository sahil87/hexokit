# Plan: Delivery Robustness in the Injection Engine

**Change**: 261206-lx0f-inject-delivery-robustness
**Intake**: [intake.md](intake.md)

## Requirements

### Run Kit: Injection engine

#### R1: Preserve unsent drafts
Every probe-based text send MUST inspect the visible composer before pasting. A recognized composer MUST contain only the echoed paste before Enter. The engine MUST refuse typed input with a draft error and count a renderer's placeholder as empty. Unattended sends MUST hold when the composer cannot be identified, and interactive sends MAY proceed.

**Ownership rule (revised, review cycle 3).** The engine and the readiness probe MUST NOT erase input they did not stage. They MAY send an input-erasing key (Ctrl-U or backspace) at most ONCE per delivery or probe attempt, and only when the latest successful capture shows the recognized input consisting solely of the text this attempt staged (its paste, chip or sentinel). On a failed or stale capture, unrecognized input, or input that differs in any way from what was staged, they MUST stop without sending another key and return the uncertain outcome (hold, staged or unverified) for the caller to surface. The readiness sentinel MUST be pasted only into a recognized empty composer. A pane whose input cannot be recognized as empty (an opaque shell included) MUST be classified without typing, from hook state and settle only.

- **GIVEN** a readiness probe has sent its cleanup key
- **WHEN** the next capture is stale, fails, or shows any text the attempt did not stage (including a prefix of the message)
- **THEN** no further erasing key is sent and the outcome is uncertain, not success.

- **GIVEN** a pane with a typed draft
- **WHEN** any sender attempts a probe-based paste
- **THEN** the engine refuses before writing the buffer or sending Enter.

#### R2: Confirm submissions
After Enter, the engine MUST observe the pasted text or chip leaving a recognized composer, or a transition to active agent state. It MUST return an unverified outcome when the post-Enter evidence is ambiguous. Recovery (revised, review cycle 3) MUST NOT clear or re-paste: when a stable frame shows the recognized composer holding exactly the staged text and nothing else, recovery MAY press Enter once more; in every other case it returns unverified. Once tmux has acknowledged any Enter for this attempt, every later capture failure, foreign or changed input, or ambiguous frame MUST surface as `submit_unverified` — never `staged_send_failure` or `composer_changed`.

- **GIVEN** the paste echoed and Enter was sent
- **WHEN** a spinner or other unrelated redraw leaves the same composer contents
- **THEN** the engine returns an unverified result without attempting another submission.

#### R3: Scope paste serialization to the server
The engine MUST serialize the named buffer's set and paste on the same tmux server for both raw and normal sends. It MUST retain per-pane serialization for each delivery sequence.

- **GIVEN** a sender is blocked inside a paste on one server
- **WHEN** another sender targets a different server
- **THEN** that sender can complete its paste independently.

### Run Kit: Delivery surfaces

#### R4: Surface holds without advancing unattended delivery
The dashboard MUST return structured conflict codes for draft and composer holds and preserve the message in the compose strip. Operator queue, auto-name, PR nudge, cron, riff and kickoff MUST treat holds as undelivered and preserve pending work according to their existing policies.
A held cron wake's pending marker MUST be retired against the observation it was recorded for once that wake's delivery is durably logged; later transitions (another worker's edge included) are evaluated under the normal debounce, with or without a restart between the delivery log and the cursor write.

- **GIVEN** a PR nudge or a queued operator request targets a pane with unsent input
- **WHEN** the engine returns a hold
- **THEN** the nudge round stays eligible and the request remains queued.

#### R5: Expose raw paste through mux send
The CLI MUST support bracketed paste with `--raw`, retain the agent-state gate unless bypassed by `--force`, and reject combining raw paste with `--key` or `--await`. Raw paste MUST report `pasted`, with Enter false in the JSON receipt. The probe-based command MUST report draft conflicts and unverified submits as operational failures.

- **GIVEN** a plain shell pane
- **WHEN** the caller sends text with `--raw`
- **THEN** the text is pasted without Enter and the command reports `pasted`.

#### R6: Test real delivery and the dashboard conflict
Apply MUST exercise the installed supported agent CLIs in private tmux servers, check empty and drafted composers, and confirm short, long, multiline and successive submissions. The plan MUST record versions, outcomes and blocked checks. The dashboard draft conflict MUST be tested at desktop and mobile widths.

- **GIVEN** an installed and authenticated supported CLI
- **WHEN** the private-server checks run
- **THEN** the agent's composer and the delivery results are independently visible in captures.

### HexoKit and Fab: CLI layering

#### R7: Record the released-rk dependency
The CLI layering spec MUST describe retiring Fab's duplicate pane mechanics, delegating pane dispatch to released rk, and falling back to native dispatch when rk is unavailable or too old.

- **GIVEN** the Fab follow-up runs after the rk release
- **WHEN** the installed rk cannot support pane dispatch
- **THEN** Fab uses native dispatch.

### Design Decisions

#### Fail closed instead of recognizing more (review cycle 3)
**Decision**: Erasing keys are sent at most once and only over input the attempt itself staged; recovery presses Enter again but never clears or re-pastes; the readiness sentinel goes only into a recognized empty composer.
**Why**: Two Fix-code cycles closed each reported edge case by adding recognition, and each re-review found new ways the added clear/retry machinery could erase or corrupt a person's draft. Removing the multi-step clear loops removes the class.
**Rejected**: Further heuristics for stale captures, shell redraws and prefix attribution (each one reopened the same data-loss class).
*Supersedes*: the clear-and-re-paste recovery of 260830-nyvm-mux-send-submit-verification.

## Tasks

### Phase 2: Core Implementation

- [x] T001 Extend composer recognition and preserve drafts in `app/backend/internal/promptscan/composer.go`, `app/backend/internal/inject/inject.go` and adjoining tests. <!-- R1 --> <!-- rework: review cycle 1 — draft guard must also cover the readiness probe (ready.go DeliverWhenReady), scope dialog detection to the live input region (composer.go:71), validate the latest composer on both attempts incl. after consumePopup and withhold Enter on a lost composer for unattended sends, compare staged input without stripping user characters, stop the clear loop on unrelated new input --> <!-- rework: review cycle 2 — recovery must track chip identity; readiness cleanup must inspect the latest composer; a dialog title inside a live boxed (Kimi) draft must not discard the input region; display-cell widths for wrap matching and trailing blanks before an explicit newline --> <!-- rework: review cycle 3 (revise requirements) — implement R1's ownership rule: one erasing key max, only over solely-staged input; readiness sentinel only into a recognized empty composer, opaque panes classified without typing; remove the backspace batches and the capture-retry re-probe --> <!-- rework: manual cycle 4 — a bare `>` continuation prompt without agent composer layout is unrecognized (hold unattended before any paste); readiness cleanup must check the captured cursor column and withhold Ctrl-U when input or cursor extends past the staged sentinel --> <!-- rework: manual cycle 5 (sequencer) — typed text on a bare > cursor row is a draft for every sender; readiness ownership keeps trailing blanks (padding calibrated from the pre-paste frame) and requires the cursor at the empty input start after cleanup; Codex footer with a home-relative cwd no longer read as input -->
- [x] T002 Confirm submission with composer or state evidence in `app/backend/internal/inject/inject.go` and `app/backend/internal/inject/inject_test.go`. <!-- R2 --> <!-- rework: review cycle 1 — recovery evidence must require the echo in the live input (not frame-wide), and AgentStateUnknown baseline must not count as a known non-active state --> <!-- rework: review cycle 2 — popup detection must use controls outside the input (not prompt text) and count submission evidence after the first Enter --> <!-- rework: review cycle 3 (revise requirements) — replace clear+re-paste recovery with at most one extra Enter over exactly-staged input; after any acknowledged Enter all later failures/ambiguity map to submit_unverified -->
- [x] T003 Scope paste serialization by server in `app/backend/internal/inject/inject.go` and test same-server serialization and cross-server progress in `app/backend/internal/inject/inject_test.go`. <!-- R3 -->

### Phase 3: Integration & Edge Cases

- [x] T004 Wire sender intent and retryable outcomes in `app/backend/api/send.go`, `app/backend/api/operator.go`, `app/backend/api/pr_nudge.go`, `app/backend/internal/cron/deliver.go`, `app/backend/internal/riff/deliver.go`, `app/backend/cmd/rk/agent_kickoff.go` and `app/backend/cmd/rk/cron_respawn_session.go`. <!-- R4 --> <!-- rework: review cycle 1 — cron: a held draft must not advance the persisted wake cursor (tick.go:627); session respawn success must be tracked independently of the fire disposition (tick.go:547) --> <!-- rework: review cycle 2 — unattended kickoff must keep polling (no writes) through a hookless trust wall within its budget; cron pending wake must reconcile with its durable delivery disposition before re-authorizing --> <!-- rework: review cycle 3 (revise requirements) — retire a held wake's pending marker against its recorded observation; later transitions under normal debounce across a restart -->
- [x] T005 Implement and test raw paste and JSON reasons in `app/backend/cmd/rk/mux_send.go`, `app/backend/cmd/rk/mux_send_test.go` and `app/backend/cmd/rk/help_dump_test.go`, update `docs/site/skill/mux.md` and `app/backend/cmd/rk/skill/mux.md` and prepare `app/backend/tests/demo/mux-send-delivery.demo`. <!-- R5 -->
- [x] T006 Exercise private-server delivery and test the desktop and mobile conflict in `app/frontend/tests/e2e/compose-strip.spec.ts`. Record outcomes in this plan. <!-- R6 -->

### Phase 4: Polish

- [x] T007 Update `docs/specs/cli-layering.md` with the Fab delegation and fallback. <!-- R7 -->

## Acceptance

### Functional Completeness

- [x] A-001 R1: Typed drafts block normal sends, readiness and recovery preserve unrelated input, and placeholders permit delivery. <!-- Re-review cycle 8: all six cycle-6 replays and all four cycle-7 footer replays (directory, model-only first or second row, key hint only) returned draft_present with the private editor's draft unchanged and nothing submitted. The unfilled scanner now delimits the footer by position. One footerless frame is deferred below: no observed Codex state produces it, and the user must first move the cursor into the draft's leading blank lines. -->
- [x] A-002 R2: Composer or active-state evidence confirms delivery and an unrelated repaint does not. <!-- The popup, cursor-only repaint and state-transition checks passed. A failed capture or newly typed draft after the popup Enter returned submit_unverified. -->
- [x] A-003 R3: Sends on different servers can paste concurrently and same-server buffer operations remain serialized.
- [x] A-004 R4: Conflict codes preserve the compose-strip message and unattended holds preserve the applicable pending work. <!-- The second worker’s wake survived the debounce with and without a restart between log and cursor writes. Both the desktop and mobile browser checks preserved the compose-strip and pane drafts. -->
- [x] A-005 R5: Raw paste reports `pasted` and sends no Enter, and invalid flag pairs exit with usage status.
- [x] A-006 R6: Private-server results and desktop and mobile Playwright results are recorded with coverage gaps. <!-- Review: Both viewport checks passed again in review. The live matrix records the two blocked agents. -->
- [x] A-007 R7: The spec records the two-repo release order and native dispatch fallback.

### Behavioral Correctness

- [x] A-008 R2: A past message echoed in the transcript does not prevent confirmation when the recognized input clears. <!-- Review: The quoted popup text appeared in both the old transcript and the new submission. The engine confirmed the cleared composer after exactly one Enter. -->
- [x] A-009 R4: The PR nudge round and operator queue item remain eligible after a composer hold.

### Scenario Coverage

- [x] A-010 R6: The supported-agent matrix covers draft refusal and short, approximately 1,400-character, multiline, and successive sends. <!-- Review: The recorded matrix covers all scenarios for five agents. Gemini was unavailable and Antigravity was blocked at sign-in. -->

### Edge Cases & Error Handling

- [x] A-011 R2: A changed frame without evidence never triggers duplicate recovery, and a pre-existing active state cannot confirm a submit. <!-- A new one-character draft during observation stopped the retry after one Enter. An unchanged staged input allowed one additional Enter. The engine still requires an observed idle or waiting state for active-state confirmation. -->
- [x] A-012 R1: An unavailable composer holds unattended sends before paste while interactive sends may proceed. <!-- Re-review cycle 8: in the private opaque-terminal replay (an old › with the cursor two rows below at column zero), readiness settled and the unattended send returned ComposerUnrecognized. The terminal received zero bytes in both runs. Without a fill, the cursor now extends the input by at most the one empty row above a found footer. -->
- [x] A-013 R5: Draft refusals carry `draft_present` and submit uncertainty carries `submit_unverified` in JSON. <!-- The CLI JSON reason tests and the post-popup capture-failure and foreign-draft reproductions passed. Both post-Enter reproductions returned SubmitUnverified after a single acknowledged Enter. -->

### Code Quality

- [x] A-014 Pattern consistency: Sender adapters share the existing capture, state and error conventions.
- [x] A-015 No unnecessary duplication: Raw paste uses the existing engine and delivery policies reuse existing retry handling.
- [x] A-016 Test coverage: Regression tests exercise observable behavior at the engine, delivery and CLI boundaries.
- [x] A-017 Scope: Fab code and hydrate-owned memory stay outside the apply diff.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Confident | Raw paste reports `pasted`. | The receipt distinguishes an unprobed paste from an echo-verified `staged` message. | S:60 R:85 A:80 D:75 |
| 2 | Certain | The engine uses separate `DraftPresent` and `ComposerUnrecognized` types. | Callers share the hold policy and user-facing surfaces need distinct, stable reasons. | S:85 R:90 A:90 D:85 |
| 3 | Certain | Only a transition from an observed non-active state can confirm delivery. | This ties the hook result to the attempt, including for sends that bypass the gate. | S:85 R:85 A:95 D:90 |
| 4 | Certain | Use the capture's viewport and cursor to locate the live input. | A plain-terminal regression showed that old prompts can sit above the active cursor. The parsed composer regions preserve multiline text within the viewport. | S:85 R:90 A:90 D:85 |
| 5 | Certain | Withhold Enter if the recognized composer changes during paste. | A private-pane run exposed input arriving between the baseline capture and paste. The second check compares the full staged text or chip. | S:95 R:90 A:90 D:85 |
| 6 | Certain | Use bracketed paste for CLI raw mode and preserve the dashboard's byte-exact raw mode. | The existing raw primitive preserves LF without bracketed-paste markers. The CLI explicitly selects bracketed paste through the same engine. | S:85 R:90 A:95 D:90 |

6 assumptions (5 certain, 1 confident, 0 tentative).

### Private tmux verification

Each installed CLI ran on a private tmux server. The final verification used a separate socket directory and scratch working directories. The five working agents each refused a visible draft with `draft_present`, preserved the original text, and confirmed short, roughly 1,400-character, multiline and two successive submissions. Response markers were checked in pane transcripts. The capture parser initially missed response markers prefixed with the harness's bullet, so those markers were also checked directly or during the earlier private run.

| Agent | Version | Draft and submission results | Composer form |
|-------|---------|------------------------------|---------------|
| Claude Code | 2.1.332 | Pass in cycle 4, including sentinel echo with hooks disabled | `❯` between full-width dividers. With ANSI attributes enabled, the placeholder is dim. Applying `NO_COLOR` makes the placeholder indistinguishable from typed text, so the guard holds it as a draft. |
| Codex | 0.174.0 | Pass in cycle 4 | Flush-left `›`, dim suggestion, indented continuation rows and a status footer. The bordered layout reserves a column for the cursor. The transcript glyph carries dim styling. |
| Gemini CLI | — | Unavailable | No standalone `gemini` executable on PATH or installed in the gig roster. |
| OpenCode | 2.4.4 | Pass in cycle 4 | Heavy left border and half-block bottom border, with the mode/model footer outside the input. The default grey foreground denotes its placeholder. |
| Kimi Code | 2.9.0 | Pass in cycle 4 | Boxed `>` and bordered continuation rows. |
| Antigravity | 1.5.23 | Blocked | Startup showed “Welcome back! You are currently not signed in.” The login selector never reached a composer. |
| GitHub Copilot CLI | 1.0.121 | Pass in cycle 4 at 80 and 120 columns | `❯` between dividers. A question dialog has highlight glyphs but no composer. Both widths exercised word wraps and the 80-column pane showed the shortened footer. |

A raw paste into a private Bash pane returned `pasted` with `enter:false` while the command remained at the shell prompt. All private probe servers were stopped.

#### Manual cycle 5 (sequencer, live)

Built `rk` from the worktree and ran it against a private tmux server (`tmux -L lx0f-live-*`, killed afterwards) with Claude Code, Codex, Kimi Code and a plain Bash pane, cwd under `$HOME`:

- `mux await --ready`: Claude `ready (state)`; Codex and Kimi `ready (echo)` (sentinel cleared once, cursor back at the input start, Codex's fill-coloured row treated as padding).
- `mux send` with a reply token: delivered and the token answered on all three.
- Typed draft then `mux send`: `draft_present` on all three; the draft stayed and nothing was pasted.
- Bash continuation (`printf draft > receipt &&` then `true` typed at `> `), interactive `mux send --force`: `draft_present`; the pending command did not run (no receipt file).
- Found and fixed live: Codex's status footer renders the cwd home-relative (`· ~/…`), which the continuation scan read as input, so every send to Codex in a repo under `$HOME` was refused as a draft. Earlier private runs used `/tmp` cwds and missed it.

#### Manual cycle 6 (sequencer, live)

- Codex's input now ends at its first row without the input area's background fill (tmux `capture -e` carries the fill across lines; the status footer resets it with `49m`), so user text such as `meeting notes · ~/Documents` stays part of the draft. Without a fill the old indent/footer-text heuristic still applies. Live (codex 0.174, cwd under `$HOME`, private socket): the two-line draft was refused with `draft_present`, nothing pasted; after clearing it, readiness reported `ready (echo)` and a token prompt was `delivered` and answered.
- Renderer padding is the ASCII space only; U+3000, NBSP and other blanks after the sentinel or in a cleared input are typed input.
- `rk mux capture --classify` has a checked-in CLI regression for the cursor row (older prompt above, typed and empty continuation).
- `just test-backend` (one known terminals flake, `TestTerminals_IsoSharedSessionSurvivesFirstClientDeath`, failed once and passed 3/3 on re-run; untouched code), `just lint` and `just test-demo` pass.

#### Manual cycle 7 (sequencer)

- Codex input without a background fill: only the LAST indented cwd row (` · /`, ` · ~`) or the key-hint row is the footer, so an earlier footer-like draft line stays input; the draft's first line always sits on the prompt row.
- Filled or not, the Codex input extends to the cursor's editing row, so a draft ending in an empty line is refused (`draft_present`) instead of being appended to.
- The reviewer's private replay (`TestCycleSixPrivateDraftReplay`, all six cases) passes; `just test-backend`, `just lint` and `just test-demo` pass.

#### Manual cycle 8 (sequencer)

- Codex input without a background fill is delimited by position alone: the footer is the trailing group of non-empty rows after the last blank row, whatever it says (directory, model only, or key hint only); everything above that blank row is input. With no blank row every indented row is input. The cursor extends the input only to the empty row directly below it and above a found footer, so a stray `›` in a plain terminal is never an input.
- The reviewer's private replays for cycles 6 and 7 (`TestCycleSixPrivateDraftReplay`, `TestCycleSevenPrivateFooter`, `TestCycleSevenPrivateOpaqueInput`) all pass; new checked-in regression `TestCodexUnfilledNeedsPositionalEvidence`. `just test-backend`, `just lint` and `just test-demo` pass.

### Browser verification

The Playwright rig exercised the live `draft_present` HTTP 409 at 1280×800 and 375×812. The toast explained how to clear the pane draft, and both drafts remained present. Six focused checks passed, including plain terminal submission uncertainty and explicit raw staging. CLI evidence commands are in `app/backend/tests/demo/mux-send-delivery.demo`.

### Test results

- `just test-backend` passed, including the restored-shell CLI and MCP integration tests.
- `VITEST_MAX_WORKERS=3 just test-frontend` passed all 6,968 tests.
- `just lint`, `just test-demo` and `just build` passed.


### Review cycle 1 rework

- Regression coverage reproduced the readiness draft loss, stale dialog masking, lost unattended input, changed popup dismissal input on both submission attempts, unexpected staged characters and spacing, unrelated recovery input, stale cursor echo, unknown initial lifecycle state, discarded wake retries, and expired recurring entries after session restoration.
- Held agent-state wakes retain their original due time. The built-in session respawner records a restored session independently of its delivery outcome so the orphan collector can ignore the stale snapshot.
- Both operator request routes return the structured `submit_unverified` code. The published and embedded mux and operator topics, MCP send description, and messaging spec use the current delivery vocabulary.
- Repeated the five working agents on private sockets after the guard changes. They preserved a live draft during readiness and refusal, delivered short, long, multiline and successive prompts, and returned the expected response markers. Copilot also completed the same scenarios at 80 columns. Gemini remained unavailable and Antigravity remained blocked at sign-in. All probe servers were stopped.
- The full backend suite, focused regressions, lint and six compose-strip Playwright checks passed. The browser coverage included the structured draft conflict at desktop and mobile widths. The MCP receipt guidance passed its unit and end-to-end checks.

### Review cycle 2 rework

- Recovery keeps the identity of the staged chip and stops when a new chip or composer appears. Readiness clears a verified sentinel from a recognized input and uses backspaces for an exact echo after the shell cursor, including when that echo wraps. A missing echo leaves the current input alone.
- Boxed composer drafts retain dialog titles inside their input region. Popup detection looks below the live input and checks for submission evidence after the first Enter. Input matching uses Unicode display-cell widths and accounts for padding tmux drops before a hard line break.
- Hookless unattended kickoff waits without writing to a trust dialog and resumes after the composer appears. Cron records a receipt tied to the held wake's original due time and reconciles it before retrying after a restart.
- The full backend suite, the review overlay and the checked-in regressions passed, including both restored-shell integration tests. Six focused compose-strip browser checks passed, including draft conflict at 1280×800 and 375×812. Lint passed.
- Five agents passed the private-socket matrix again. One parallel Codex check returned `submit_unverified` with its input still staged. Fresh private Codex runs passed the full matrix and the three 80-column checks. Private Bash preserved both an empty prompt and an existing draft while restoring its wrapped probe echo. All probe servers were stopped.

### Review cycle 3 rework

- The readiness probe types only into a recognized empty composer, clears a verified sentinel with one Ctrl-U, and stops on an uncertain capture or cleanup. An opaque shell reports `settled` with its draft intact.
- Submit recovery uses one additional Enter after stable, exact input evidence. A failed capture, changed draft, or failed second Enter after the first Enter was acknowledged reports `submit_unverified`.
- Cron reconciles the logged disposition against the held wake's original fingerprint, then applies ordinary debounce to newer transitions. The regression covers both a restart between log append and cursor write and uninterrupted operation.
- The checked-in reproductions assert the revised behavior. The original overlay still expects shell probe writes to activate its fault injector and one Ctrl-U in send recovery. The replacement private Bash and prefix tests verify that both paths preserve input without any erasing keys.
- The five working agents passed private-socket readiness on an empty composer, draft preservation, and short, long, multiline and successive delivery. Copilot repeated the matrix at 80 columns. Codex also passed quoted popup text, wide-character wrapping, and a Markdown hard break at 80 columns. All probe servers were stopped.
- The full backend suite and lint passed. Six focused compose-strip checks passed, including desktop and mobile conflicts.

### Review cycle 4 rework

- A bare `>` is opaque. The private Bash regression held an unattended send at an unfinished command without writing to the pane or creating the receipt file. Boxed and divider-framed `>` composers remain recognized, including the Gemini fixture with two side borders.
- The readiness probe checks the cursor row and display column at the end of the exact sentinel before cleanup. Private Bash and divider-framed regressions preserved an extra space and reported uncertainty without Ctrl-U.
- The CLI counts acknowledged Enter keys at its adapter boundary and reports a confirmed second Enter on stderr. The regression drives the engine through a real retry and checks that quiet mode suppresses the note.
- The review overlay and checked-in regressions passed. All five working agents passed empty-composer readiness, draft preservation, and short, long, multiline and successive sends on private tmux sockets. Copilot repeated the matrix at 80 columns. Claude Code also returned verified echo readiness on a private pane with hooks disabled. Gemini remained unavailable and Antigravity remained blocked at sign-in.
- The full backend suite and lint passed. All private test servers were stopped.

## Deletion Candidates

- None identified in this rework.

## Deferred Findings

- should-fix — `app/backend/internal/promptscan/composer.go:426-450` — Without a fill, `codexContinuation` always treats the trailing non-empty group after the last blank row as the footer, even when no footer is drawn. An input can then read as empty while it holds a draft. In a private-tmux replay of an unfilled Codex-shaped editor with no footer row, the draft `\n\npara 2` and the cursor moved to the empty prompt row, `rk mux send --force` and an unattended `Engine.Send` both submitted `addition\n\npara 2` and reported delivered. The previous snapshot refused this frame with `draft_present`. Every observed Codex frame draws a pad row and a footer, and the filled path is unaffected. Treating a trailing group that is not a recognized footer as input would restore the fail-closed property the function comment claims.
- should-fix — `app/backend/internal/promptscan/composer.go:445-449` — Without a fill, the cursor extends the input by only one empty row. An unfilled Codex draft that ends in two or more empty lines, with the cursor on the last one, is therefore unrecognized. The previous snapshot returned `draft_present`. In the private replay, the unattended send held without writing. An interactive `rk mux send` pasted after the draft and withheld Enter with `composer_changed`, which left the message appended to the person's draft.
- should-fix — `app/backend/internal/promptscan/composer_test.go:239` — The plain-terminal assertion in `TestCodexUnfilledNeedsPositionalEvidence` passes through the range guard rather than `codexContinuation`. The frame `"$ printf '›\\n'\n›\n\n"` has three lines, so cursor row 3 is out of range. The previous snapshot would have read a frame that includes the cursor row (`…›\n\n\n`, cursor 3) as input, so that frame would pin the fix. Only the reviewers' private replay covers this today.
