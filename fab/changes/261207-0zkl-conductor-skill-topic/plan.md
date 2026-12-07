# Plan: `rk skill conductor` (Conductor plan, step M6)

**Change**: 261207-0zkl-conductor-skill-topic
**Intake**: `intake.md`

## Requirements

### Skill: the `conductor` topic page

#### R1: The page exists and carries the Conductor's rules
`docs/site/skill/conductor.md` SHALL be a static topic page (`# HexoKit skill: conductor`, the `command -v rk` gate) of at most 150 lines that states, in sections: the Role (one per machine on `rk-daemon`, place and manage executions, never execute plan steps, spawn workers, merge or edit repositories; woken by events and messages, never a loop; re-run the page after a compaction); the confirmation tiers (read-only / recoverable / destructive); On waking (four wake reasons; derive with `rk mux inventory --json`, `rk operator autopilot status -L <ws> --json`, `rk cron list -L <ws> --json`, then `rk context load conductor`, reconcile with live state winning, first-start behaviour on a missing note); Start an execution (slug = workspace = group; `rk mux new`, `rk operator -L --dir --json`, the plan-done subscription with `--role conductor --target-server rk-daemon --if-absent respawn --respawn rk --respawn conductor --fresh-after 1h`, then `rk operator request conductor-plan`; before subscribing, check `rk operator autopilot status -L <slug> --json` and stop and ask the user when the group is already listed (a workspace's queue state outlives `kill-server`); subscribe before hand-over and remove the subscription if hand-over fails; tell the user when `rk operator` reports `kickoff: undelivered`; `--mode` only when the user named one; default repo = plan's git root; a name clash is asked); reusing a workspace only when the user names it (`created: no`, never retired); plan-done handling; timers (one-shot `--in`/`--at` on `rk-daemon`, only on the user's request, never repeating); questions and changes inside an execution (no typing into operator/worker panes, no `user-message`; `conductor-plan` is the only lane); Before going idle (save the whole note with `rk context save --name conductor`, the note template); Tell the user (`rk notify … --title Conductor`, once per fact, deduped by the note); Retire (only `created: yes`, after confirmation, no `active`/`waiting` agent, `tmux -L <workspace> kill-server`); a short gotchas list.

- **GIVEN** a Conductor agent started by `rk conductor`
- **WHEN** it runs `rk skill conductor`
- **THEN** stdout is the page, byte-identical to `docs/site/skill/conductor.md`, exit 0, empty stderr
- **AND** the page names the subscription, hand-over, note and notify commands above

#### R2: The topic is registered and embedded
The page SHALL be synced by `scripts/sync-skill.sh` into `app/backend/cmd/rk/skill/conductor.md`, embedded in `cmd/rk/skill.go` as `skillConductorTopic`, and keyed `conductor` in `skillTopics`, so `rk skill topics`, the `rk skill --help` Topics line and the unknown-topic error name it.

- **GIVEN** a build of this branch
- **WHEN** `rk skill topics` runs
- **THEN** `conductor` is listed between `code` and `context`

#### R3: Discovery surfaces name the topic
The core bundle `docs/site/skill.md` § Topics SHALL carry a line ending `` `rk skill conductor` `` (bundle within 150 lines); `internal/mcp/policy.go` `skillTopicIDs` SHALL include `conductor` in sorted order; `README.md`'s `rk conductor` row SHALL say the Conductor follows `rk skill conductor`.

- **GIVEN** an MCP client
- **WHEN** it calls `skill_topic` with topic `conductor`
- **THEN** the schema accepts it and returns the page

#### R4: Drift guards cover the page
`cmd/rk/skill_test.go` SHALL cover the topic in the byte-identity, canonical-match and line-budget tables and the unknown-topic list; `TestSkillTopicCommandsResolve` SHALL include `conductor` and SHALL resolve every flag of a fenced invocation, including flags after a `<placeholder>`, on `\`-continued lines and inside `[--flag …]` brackets; a `TestConductorTopicRules` test SHALL pin the load-bearing strings and forbid repeating schedules (`--every`, `--backoff`, `--idle-every`, `--cron`) and `rk mux send` in the page.

- **GIVEN** a later edit renames a flag the page uses, or drops a pinned rule
- **WHEN** `just test-backend` runs
- **THEN** a skill test fails

#### R5: Evidence walks the page's commands on the rig
`app/backend/tests/demo/conductor-skill.demo` SHALL show `rk skill topics` and `rk skill conductor`, then walk the § Start an execution commands on the rig with stand-in agents, publish a `plan-done` event as autopilot does, let the rig daemon's own 30-second cron tick fire (no manual tick), and show the wake delivered to a Conductor stand-in on `rk-daemon` with the subscription consumed. It SHALL be run with `just demo conductor-skill --before`.

- **GIVEN** the CLI demo rig
- **WHEN** `just demo conductor-skill --before` runs
- **THEN** the Before transcript shows `unknown topic "conductor"` and the After transcript shows the page and the `[rk event] plan-done` line in the Conductor stand-in's pane

### Non-Goals

- Any change to `rk conductor`, cron, `rk operator request`, autopilot, or the operator topic — M6 is the page only
- An rk verb that kills a workspace — the page uses `tmux -L <ws> kill-server`
- A real-agent end-to-end run — not possible on the throwaway rig; disclosed in the PR

### Design Decisions

#### One workspace per plan, named after the plan's slug
**Decision**: The Conductor creates a new workspace for each plan, named with the plan file's slug, which is also the autopilot group; it reuses a workspace only when the user names one, and never retires a reused workspace.
**Why**: One operator, autopilot state and plan-done subscription per execution; one name for user, operator, subscription and board; the operator queues a Conductor's plan under that slug (M4).
**Rejected**: Reusing workspaces by default (retiring one execution would touch another); suffixing a clashing name automatically (the clash may be the same plan started by hand).
*Introduced by*: 261207-0zkl-conductor-skill-topic

#### Subscribe before handing over the plan
**Decision**: The plan-done subscription is created before `rk operator request conductor-plan`, and removed if the hand-over fails.
**Why**: A subscription only sees events recorded at or after its creation; this order cannot miss the event.
**Rejected**: Hand over first, then subscribe (the plan's listing order), which leaves a theoretical gap.
*Introduced by*: 261207-0zkl-conductor-skill-topic

## Tasks

### Phase 1: Core Implementation

- [x] T001 Write `docs/site/skill/conductor.md` (≤150 lines, all R1 rules, fenced commands that resolve against the live tree), add its row to `scripts/sync-skill.sh`, run the script, and register `skillConductorTopic` + the `conductor` key in `app/backend/cmd/rk/skill.go` <!-- R1 R2 -->
- [x] T002 Add the `conductor` Topics line to `docs/site/skill.md` (re-sync), `"conductor"` to `skillTopicIDs` in `app/backend/internal/mcp/policy.go`, and one clause to the `rk conductor` row in `README.md` <!-- R3 -->

### Phase 2: Tests and Evidence

- [x] T003 Extend `app/backend/cmd/rk/skill_test.go` (topic tables, unknown-topic list, `TestSkillTopicCommandsResolve`, new `TestConductorTopicRules`) and any literal topic list in `cmd/rk/mcp_test.go`; run `just lint` and `just test-backend` <!-- R4 -->
- [x] T004 Write `app/backend/tests/demo/conductor-skill.demo` and run `just demo conductor-skill --before`; keep the transcripts for the PR <!-- R5 -->

### Phase 3: Rework (review cycle 1)

- [x] T005 Fix `skillTopicInvocations` in `app/backend/cmd/rk/skill_test.go`: join `\`-continued lines, blank `<placeholder>` words, drop `[…]` around optional flags; add `TestSkillTopicInvocationsKeepEveryFlag`; tighten the `--cron` ban <!-- R4 -->
- [x] T006 Add the old-queue check and the `kickoff: undelivered` rule to `docs/site/skill/conductor.md` § Start an execution (and a pointer in § Retire), re-sync; fix the `skillConductorTopic` doc comment in `app/backend/cmd/rk/skill.go` <!-- R1 -->

## Acceptance

### Functional Completeness

- [x] A-001 R1: `docs/site/skill/conductor.md` exists, is static, ≤150 lines, and states every rule listed in R1
- [x] A-002 R2: `rk skill conductor` prints the page byte-identically; `rk skill topics` and the help Topics line include `conductor`; the embedded copy matches the canonical file
- [x] A-003 R3: The core bundle names `` `rk skill conductor` `` and stays ≤150 lines; `skillTopicIDs` includes `conductor` in sorted order; README's `rk conductor` row names the topic
- [x] A-004 R4: The skill tests cover the topic, resolve its fenced commands, and pin its rules; `just test-backend` and `just lint` pass <!-- re-review: skillTopicInvocations joins continued lines, blanks placeholders and drops optional brackets; scoped skill/MCP tests pass -->
- [x] A-005 R5: `conductor-skill.demo` exists and `just demo conductor-skill --before` produced Before/After transcripts

### Scenario Coverage

- [x] A-006 R5: The After transcript shows the plan-done wake text and `[rk event] plan-done` line delivered to the Conductor stand-in on `rk-daemon`, and the subscription consumed
- [x] A-007 R1: The page's subscription command matches `rk cron add --help`'s Conductor example flags (`--target-server rk-daemon`, `--respawn rk --respawn conductor`, `--fresh-after 1h`)

### Edge Cases & Error Handling

- [x] A-008 R1: The page covers a failed hand-over (remove the subscription), a live-name clash (ask the user), a missing note (first start), and a workspace with active agents at retirement (do not kill)
- [x] A-009 R4: The page contains no repeating-schedule flag and no `rk mux send`
- [x] A-015 R1: The page checks `rk operator autopilot status -L <slug> --json` before subscribing and stops to ask the user when group `<slug>` is already listed; it tells the user about an undelivered operator kickoff <!-- re-review: docs/site/skill/conductor.md:49 and § Start an execution bullets; pinned in TestConductorTopicRules -->
- [x] A-016 R4: A misspelt flag after a placeholder, on a continued line, or inside `[--flag …]` fails `TestSkillTopicCommandsResolve` <!-- re-review: scratch copy with --dirx, --jsonx, --groupx, --target-serverx, --fresh-afterx, --textx and --modex fails TestSkillTopicCommandsResolve/conductor at every site -->

### Code Quality

- [x] A-010 Pattern consistency: The embed var, doc comment, sync row and test rows follow the sibling topics' shape
- [x] A-011 No unnecessary duplication: The page points at `rk skill cron`, `rk skill mux` and `rk skill context` for mechanics instead of restating them
- [x] A-012 Comment hygiene: New Go comments state constraints, not narration or change IDs
- [x] A-013 New features include tests: the new topic is covered by the skill test suite
- [x] A-014 PR evidence: CLI Before/After transcripts via `just demo`, run only on the throwaway rig

## Notes

- Check items as you review: `- [x]`
- All acceptance items must pass before `/fab-continue` (hydrate)
- If an item is not applicable, mark checked and prefix with **N/A**: `- [x] A-NNN **N/A**: {reason}`

## Deletion Candidates

- None — this change adds new functionality without making existing code redundant

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Requirements follow the intake's § What Changes and § Settled at intake one-to-one | The intake is the state transfer; nothing new was decided at apply entry | S:90 R:85 A:90 D:90 |
| 2 | Confident | Four tasks, light lane | The work is one page, its registration, tests and a demo; no runtime code changes | S:75 R:90 A:85 D:80 |
| 3 | Confident | The plan-done event in the demo is appended to the workspace's `.events` file in the `cron.Event` JSON shape | Autopilot's completion needs real workers and GitHub, which the rig lacks; this is the file autopilot's publisher writes | S:60 R:90 A:75 D:65 |

3 assumptions (1 certain, 2 confident, 0 tentative).
