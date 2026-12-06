# Plan: Delivery Robustness in the Injection Engine

**Change**: 261206-lx0f-inject-delivery-robustness
**Intake**: [intake.md](intake.md)

## Requirements

### Run Kit: Injection engine

#### R1: Preserve unsent drafts
Every probe-based text send MUST inspect the visible composer before pasting, including a recovery paste. A recognized composer MUST contain only the echoed paste before Enter. The engine MUST refuse typed input with a draft error and count a renderer's placeholder as empty. Unattended sends MUST hold when the composer cannot be identified, and interactive sends MAY proceed.

- **GIVEN** a pane with a typed draft
- **WHEN** any sender attempts a probe-based paste
- **THEN** the engine refuses before writing the buffer or sending Enter.

#### R2: Confirm submissions
After Enter, the engine MUST observe the pasted text or chip leaving a recognized composer, or a transition to active agent state. It MUST return an unverified outcome when the post-Enter evidence is ambiguous. Recovery MUST require a stable frame with the echo still present and a verified clear before re-pasting.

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

## Tasks

### Phase 2: Core Implementation

- [x] T001 Extend composer recognition and preserve drafts in `app/backend/internal/promptscan/composer.go`, `app/backend/internal/inject/inject.go` and adjoining tests. <!-- R1 -->
- [x] T002 Confirm submission with composer or state evidence in `app/backend/internal/inject/inject.go` and `app/backend/internal/inject/inject_test.go`. <!-- R2 -->
- [x] T003 Scope paste serialization by server in `app/backend/internal/inject/inject.go` and test same-server serialization and cross-server progress in `app/backend/internal/inject/inject_test.go`. <!-- R3 -->

### Phase 3: Integration & Edge Cases

- [x] T004 Wire sender intent and retryable outcomes in `app/backend/api/send.go`, `app/backend/api/operator.go`, `app/backend/api/pr_nudge.go`, `app/backend/internal/cron/deliver.go`, `app/backend/internal/riff/deliver.go`, `app/backend/cmd/rk/agent_kickoff.go` and `app/backend/cmd/rk/cron_respawn_session.go`. <!-- R4 -->
- [x] T005 Implement and test raw paste and JSON reasons in `app/backend/cmd/rk/mux_send.go`, `app/backend/cmd/rk/mux_send_test.go` and `app/backend/cmd/rk/help_dump_test.go`, update `docs/site/skill/mux.md` and `app/backend/cmd/rk/skill/mux.md` and prepare `app/backend/tests/demo/mux-send-delivery.demo`. <!-- R5 -->
- [x] T006 Exercise private-server delivery and test the desktop and mobile conflict in `app/frontend/tests/e2e/compose-strip.spec.ts`. Record outcomes in this plan. <!-- R6 -->

### Phase 4: Polish

- [x] T007 Update `docs/specs/cli-layering.md` with the Fab delegation and fallback. <!-- R7 -->

## Acceptance

### Functional Completeness

- [ ] A-001 R1: Typed drafts block normal sends and recovery pastes, and placeholders permit delivery.
- [ ] A-002 R2: Composer or active-state evidence confirms delivery and an unrelated repaint does not.
- [ ] A-003 R3: Sends on different servers can paste concurrently and same-server buffer operations remain serialized.
- [ ] A-004 R4: Conflict codes preserve the compose-strip message and unattended holds preserve the applicable pending work.
- [ ] A-005 R5: Raw paste reports `pasted` and sends no Enter, and invalid flag pairs exit with usage status.
- [ ] A-006 R6: Private-server results and desktop and mobile Playwright results are recorded with coverage gaps.
- [ ] A-007 R7: The spec records the two-repo release order and native dispatch fallback.

### Behavioral Correctness

- [ ] A-008 R2: A past message echoed in the transcript does not prevent confirmation when the recognized input clears.
- [ ] A-009 R4: The PR nudge round and operator queue item remain eligible after a composer hold.

### Scenario Coverage

- [ ] A-010 R6: The supported-agent matrix covers draft refusal and short, approximately 1,400-character, multiline, and successive sends.

### Edge Cases & Error Handling

- [ ] A-011 R2: A changed frame without evidence never triggers duplicate recovery, and a pre-existing active state cannot confirm a submit.
- [ ] A-012 R1: An unavailable composer holds unattended sends before paste while interactive sends may proceed.
- [ ] A-013 R5: Draft refusals carry `draft_present` and submit uncertainty carries `submit_unverified` in JSON.

### Code Quality

- [ ] A-014 Pattern consistency: Sender adapters share the existing capture, state and error conventions.
- [ ] A-015 No unnecessary duplication: Raw paste uses the existing engine and delivery policies reuse existing retry handling.
- [ ] A-016 Test coverage: Regression tests exercise observable behavior at the engine, delivery and CLI boundaries.
- [ ] A-017 Scope: Fab code and hydrate-owned memory stay outside the apply diff.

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
| Claude Code | 2.1.332 | Pass | `❯` between full-width dividers. With ANSI attributes enabled, the placeholder is dim. Applying `NO_COLOR` makes the placeholder indistinguishable from typed text, so the guard holds it as a draft. |
| Codex | 0.174.0 | Pass | Flush-left `›`, dim suggestion, indented continuation rows and a status footer. The transcript glyph carries dim styling. |
| Gemini CLI | — | Unavailable | No standalone `gemini` executable on PATH or installed in the gig roster. |
| OpenCode | 2.4.4 | Pass | Heavy left border and half-block bottom border, with the mode/model footer outside the input. The default grey foreground denotes its placeholder. |
| Kimi Code | 2.9.0 | Pass | Boxed `>` and bordered continuation rows. |
| Antigravity | 1.5.23 | Blocked | Startup showed “Welcome back! You are currently not signed in.” The login selector never reached a composer. |
| GitHub Copilot CLI | 1.0.121 | Pass | `❯` between dividers. A full-width question dialog has highlight glyphs but no composer. |

A raw paste into a private Bash pane returned `pasted` with `enter:false` while the command remained at the shell prompt. All private probe servers were stopped.

### Browser verification

The Playwright rig exercised the live `draft_present` HTTP 409 at 1280×800 and 375×812. The toast explained how to clear the pane draft, and both drafts remained present. Six focused checks passed, including plain terminal submission uncertainty and explicit raw staging. CLI evidence commands are in `app/backend/tests/demo/mux-send-delivery.demo`.

### Test results

- `just test-backend` passed, including the restored-shell CLI and MCP integration tests.
- `VITEST_MAX_WORKERS=3 just test-frontend` passed all 6,968 tests.
- `just lint`, `just test-demo` and `just build` passed.
