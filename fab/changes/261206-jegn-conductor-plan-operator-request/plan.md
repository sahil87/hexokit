# Plan: The Conductor can hand an operator a plan (`conductor-plan` request template)

**Change**: 261206-jegn-conductor-plan-operator-request
**Intake**: `intake.md`

## Requirements

### Operator request lane: the `conductor-plan` template

#### R1: Registry entry and descriptor
The closed registry `operatorTemplates` in `app/backend/api/operator.go` MUST gain a tenth entry, `conductor-plan`, declared `serverScoped`, `acceptsText` and `acceptsMode`, rendering through `renderConductorPlan`. `acceptsMode` MUST be a new declared flag on `operatorTemplate` and MUST be exported on `OperatorTemplateInfo` as `AcceptsMode` with JSON name `acceptsMode`. No other template declares it.

- **GIVEN** the registry
- **WHEN** `OperatorTemplateList()` is called
- **THEN** it returns ten descriptors sorted by id, and the `conductor-plan` row has `ServerScoped`, `AcceptsText` and `AcceptsMode` true and every other flag false
- **AND** every other row has `AcceptsMode` false

#### R2: The `mode` input
`operatorRequestBody` MUST accept an optional `mode` string. A non-empty `mode` on a template that does not declare `acceptsMode` MUST be a 400 (`operator template %q does not accept a merge mode`). On an `acceptsMode` template a non-empty `mode` MUST satisfy `operator.ValidMergeMode`; otherwise the route MUST answer 400 with a message naming the valid set (`cherry-pick-ladder, stacked-prs, merge-auto`, built from `operator.MergeModes`). An empty `mode` means "not stated". Both operator-request routes MUST apply the closed posture (the window-scoped route has no acceptor, so any non-empty `mode` there is a 400).

- **GIVEN** an idle operator on the server
- **WHEN** `POST /api/operator-request` carries `{"template":"conductor-plan","text":"<existing absolute file>","mode":"auto-merge"}`
- **THEN** the response is 400, the message lists the three valid modes, and nothing is delivered or queued

- **GIVEN** any server
- **WHEN** the body is `{"template":"brief-me","mode":"merge-auto"}`
- **THEN** the response is 400 and no session fetch happens

#### R3: The plan-path check
The `conductor-plan` text MUST be the plan's path. After the existing `validateOperatorText` rules, a per-template text check, declared on the registry entry (a field on `operatorTemplate`, not an id comparison in a handler), MUST require: one line with no control characters (400); an absolute path per `filepath.IsAbs` (400, the message says the template takes the plan's absolute path); and, after `filepath.Clean`, an existing regular file with symlinks followed (missing ⇒ 404 `plan file not found: <path>`; a directory or other non-regular file ⇒ 400). The cleaned path is what the prompt renders.

- **GIVEN** a server with an idle operator
- **WHEN** the text is `fab/plans/x.md`
- **THEN** the response is 400 and nothing is delivered or queued

- **GIVEN** a server with an idle operator
- **WHEN** the text is an absolute path with no file behind it
- **THEN** the response is 404 with `plan file not found: <path>`

- **GIVEN** a server with an idle operator
- **WHEN** the text is an absolute path to a directory, or contains a newline
- **THEN** the response is 400

#### R4: The rendered prompt
`renderConductorPlan` MUST be pure string composition over `serverOperatorFacts` (which gains `Mode string`) and MUST produce exactly the text in `intake.md` § What Changes → 2: the mode-stated variant when `Mode` is non-empty (the mode appears on the `Merge mode:` line and in both `--mode <mode>` commands), and the not-stated variant otherwise (the three differing spans given in the intake). The path MUST be rendered with `%q`. The prompt MUST NOT render the window fact table.

- **GIVEN** facts with text `/src/app/fab/plans/26-12-06-retry-poll.md` and mode `merge-auto`
- **WHEN** the template renders
- **THEN** the output starts with `[hexokit request] The Conductor on this machine is handing you a plan to execute on this server.`, contains `Plan: "/src/app/fab/plans/26-12-06-retry-poll.md"`, `Merge mode: merge-auto`, `queue --dry-run --mode merge-auto`, and the four bounds

- **GIVEN** the same facts with an empty mode
- **WHEN** the template renders
- **THEN** the output contains `Merge mode: not stated — your own default applies`, names no specific mode in a `--mode` command, and says the live call uses the mode the dry-run resolved

#### R5: Delivery posture
`conductor-plan` MUST ride the standard request lane unchanged: it is not `chatDelivery`, an idle operator receives the rendered prompt through `deliverOperatorPrompt`, and a busy operator or held composer queues it (`202 {"queued":true}`). Validation failures (R2, R3) MUST be fail-fast before the session fetch and MUST never queue. Availability MUST NOT depend on a Conductor existing: no role lookup, no new refusal.

- **GIVEN** a server whose operator is `active`
- **WHEN** a valid `conductor-plan` request arrives
- **THEN** the response is 202 and the queued entry carries the template, the text and the mode

- **GIVEN** a server with no window in any `conductor` role
- **WHEN** a valid request arrives for an idle operator
- **THEN** the response is 200 and the operator pane received the rendered prompt

#### R6: Queue support
`queuedOperatorRequest` MUST carry `mode`, and `operatorQueueKey` MUST include it, so the same plan in two modes is two entries and an exact repeat coalesces. `operatorQueueDeliver` in `app/backend/api/router.go` MUST re-validate a drained entry: `mode` only on an `acceptsMode` template and still valid, and the template's text check again. A failed re-validation drops the entry through the existing non-retry path.

- **GIVEN** a queued `conductor-plan` entry whose plan file was deleted before the drain
- **WHEN** the queue delivers it
- **THEN** nothing is injected and the entry is consumed, not retried

### CLI: `rk operator request`

#### R7: The `--mode` flag and `--list`
`rk operator request` MUST gain `--mode <mode>`. In the verb's handler, before the daemon request (where the existing `--window` / `--text` / `--session` pre-flight checks run), a non-empty `--mode` on a template without `AcceptsMode` MUST be a usage error (`operator template %q does not accept --mode`), and an invalid value MUST be a usage error naming the valid set (exit 2). The body MUST carry `mode` only when non-empty. The CLI MUST NOT resolve a relative `--text`. `Use`, `Long` (which templates take which flag, a `--mode` line under Flags, one `conductor-plan` example) and the flag help MUST describe the new input. `--list` MUST print `acceptsMode` after `acceptsSession` in the flag-word order; `--list --json` rows carry `acceptsMode`. The receipt is unchanged. Under the root `--host` flag the whole verb is dispatched to the other machine before any local handler runs, as for every verb and every existing pre-flight check; that machine's handler applies the same pre-flight against its own registry. `--host` MUST forward `--mode` to the remote `operator_request` tool.

- **GIVEN** `--host` names another machine
- **WHEN** `rk operator request conductor-plan -L work --text /abs/plan.md --mode merge-auto --json --host <h>` runs
- **THEN** the remote `operator_request` tool call carries `mode: merge-auto` beside `template`, `text` and `server`

- **GIVEN** no daemon contact allowed
- **WHEN** `rk operator request brief-me --mode merge-auto` runs
- **THEN** it exits 2 with the does-not-accept message and makes no HTTP call

- **GIVEN** a daemon stub answering 200
- **WHEN** `rk operator request conductor-plan --text /abs/plan.md --mode merge-auto --json` runs
- **THEN** the POST body is `{"template":"conductor-plan","text":"/abs/plan.md","mode":"merge-auto"}` on `/api/operator-request` and stdout is the receipt `{"template":"conductor-plan","queued":false}` in the success envelope

- **GIVEN** `rk operator request --list`
- **WHEN** it prints
- **THEN** there are ten lines and the `conductor-plan` line reads scope `server` with `acceptsText acceptsMode`

### MCP: the `operator_request` tool

#### R8: Enum, `mode` arg and description
`operatorTemplateIDs` in `app/backend/internal/mcp/policy.go` MUST include `conductor-plan` in sorted position. The `operator_request` row MUST gain an optional `mode` arg (`--mode`, string, enum of the three merge modes, kept in step with `operator.MergeModes` by import or by a drift test). `operatorRequestDescription` MUST name `conductor-plan`, say its `text` is the plan's absolute path on the operator's machine, and say `mode` is accepted only by it.

- **GIVEN** the policy table
- **WHEN** `TestOperatorRequestEnumMatchesRegistry` runs
- **THEN** it passes with ten ids
- **AND** an `operator_request` call with `mode` builds argv containing `--mode <value>`

### Skill pages and specs

#### R9: Operator skill and lane pages
`docs/site/skill/operator.md` § Plans MUST gain the paragraph in `intake.md` § What Changes → 6 after the paragraph beginning "Then the queue flow above"; § Principles and § Queues MUST gain the two pointer edits given there. `docs/site/skill.md` (the `[hexokit request]` gotcha) and `docs/site/skill/messaging.md` § Handing the operator a request MUST be updated as the intake describes. The embedded copies under `app/backend/cmd/rk/skill/` MUST be regenerated with `scripts/sync-skill.sh` and be byte-identical to the canonical pages.

- **GIVEN** the edited pages
- **WHEN** `diff docs/site/skill/operator.md app/backend/cmd/rk/skill/operator.md` (and the same for `skill.md`, `messaging.md`) runs
- **THEN** there is no difference
- **AND** `rk skill operator` prints the "A plan from the Conductor" paragraph

#### R10: Specs
Spec lines that the change would make false MUST be updated and nothing else: `docs/specs/mcp.md` (verb signature gains `[--mode <m>]`, the `--list` flag set gains `acceptsMode`, the `operator_request` row and the target-rule sentence if it enumerates inputs), `docs/specs/cli-layering.md` (the `rk operator request` row), `docs/specs/api.md` where it documents the server-scoped route body, and one sentence in `docs/specs/agent-messaging.md` § Messaging the operator saying a request may come from the Conductor (`conductor-plan`) and the lane count stays three.

- **GIVEN** the specs after the change
- **WHEN** a reader looks up `rk operator request`
- **THEN** the signature shows `--mode` and the declared-flag list shows `acceptsMode`

### Evidence

#### R11: CLI transcript command list
`app/backend/tests/demo/conductor-plan.demo` MUST exist and run under `just demo conductor-plan --before`. It covers `--list`, the two pre-flight refusals, and, with the rig's own daemon started as `host-flag.demo` does, a relative path, a missing file and "no operator on this server". If a fixture operator window can receive the request on the rig, it also shows the delivered prompt with `rk mux capture`.

- **GIVEN** the demo rig
- **WHEN** `just demo conductor-plan` runs
- **THEN** it writes `.demo/conductor-plan-cli.md` with every command's output and exit code

### Non-Goals

- No Conductor: no launcher, no `conductor` role, no home server, no `rk skill conductor` (M2, M3, M6)
- No dashboard, palette or frontend surface (M7)
- No change to merge authority, `rk operator autopilot queue`, or the `plan-done` event
- The request does not carry the group and the receipt gains no field

### Design Decisions

#### The merge mode is a declared, validated input
**Decision**: `conductor-plan` takes the mode as its own input (`--mode`, body `mode`, declared flag `acceptsMode`), validated against the existing merge-mode set at the CLI and the daemon.
**Why**: The mode is a closed set in the destructive tier; a mistyped mode must be refused at the door, not interpreted by the operator from prose.
**Rejected**: Carrying the mode inside the text (the plan's "takes text") — the daemon could not render or validate it.
*Introduced by*: 261206-jegn-conductor-plan-operator-request

#### The text is an absolute plan path the daemon checks
**Decision**: The text is the plan's absolute path only; the daemon requires one line, an absolute path and an existing regular file.
**Why**: The lane has no reply channel, so a bad path must fail where the caller sees it; a relative path is ambiguous between the two agents' directories.
**Rejected**: Free text fenced as data (errors surface only in the operator's pane); resolving a relative path in the CLI (wrong over MCP, where the process cwd means nothing).
*Introduced by*: 261206-jegn-conductor-plan-operator-request

#### Always available, not gated on a Conductor existing
**Decision**: The template is served whether or not a Conductor exists on the machine.
**Why**: The daemon is authless, so a gate proves nothing about the caller; it would add refusals during a Conductor respawn and for a remote Conductor; the template grants nothing a local shell caller lacks.
**Rejected**: A runtime 409 when no `conductor`-role window exists — needs M2 and M3, which this step must not depend on.
*Introduced by*: 261206-jegn-conductor-plan-operator-request

## Tasks

### Phase 2: Core Implementation

- [x] T001 In `app/backend/api/operator.go`: add `acceptsMode` and a per-template text-check field to `operatorTemplate`; add `Mode` to `serverOperatorFacts` and `mode` to `operatorRequestBody`; add `AcceptsMode` to `OperatorTemplateInfo` and `OperatorTemplateList`; add the plan-path check function (one line, absolute, existing regular file; returns an `*operatorReject` with 400 or 404); register `conductor-plan` <!-- R1 R3 -->
- [x] T002 In `app/backend/api/operator.go`: implement `renderConductorPlan` with both variants, the exact text from `intake.md` § What Changes → 2 <!-- R4 --> <!-- rework: the duplicate-plan bound now names `rk operator autopilot status --json` (intake § 2 was corrected: the human list is capped at 20 entries, JSON is complete); also pick the variant before formatting instead of formatting the stated-mode command and discarding it; update the expected text in the render test -->
- [x] T003 In `app/backend/api/operator.go`: add a mode validator beside `validateOperatorText` and wire both handlers — window-scoped route rejects any non-empty `mode`; server-scoped route validates mode, runs the template's text check, fills `facts.Mode` and the cleaned path, and passes `mode` into the enqueue. Keep all validation before `FetchSessions` <!-- R2 R3 R5 -->
- [x] T004 In `app/backend/api/operator_queue.go` add `mode` to `queuedOperatorRequest` and `operatorQueueKey`; in `app/backend/api/router.go` `operatorQueueDeliver` re-validate mode and the text check and set `facts.Mode` before rendering <!-- R6 -->
- [x] T005 In `app/backend/cmd/rk/operator_request.go`: add `--mode`, the two pre-flight usage errors, the body field, the `acceptsMode` word in `--list`, and the help text (`Use`, `Long`, Flags, one example) <!-- R7 -->
- [x] T006 In `app/backend/internal/mcp/policy.go`: add `conductor-plan` to `operatorTemplateIDs`, the `mode` arg on the `operator_request` row, and update `operatorRequestDescription` <!-- R8 -->

### Phase 3: Integration & Edge Cases

- [x] T007 Tests in `app/backend/api/operator_test.go` and `app/backend/api/operator_queue_test.go`: `TestRenderConductorPlan` (both variants), route guards (cross-scope, missing text, relative, multi-line, missing file, directory, invalid mode, mode on another template, validation failures do not queue), success delivery, busy ⇒ 202 with the mode on the queued entry, queue key separates modes, drain re-validates the path, list mirror covers `AcceptsMode`; update any count pinned to nine templates <!-- R1 R2 R3 R4 R5 R6 --> <!-- rework: add a drain test in `operator_queue_test.go` — enqueue a valid `conductor-plan` with a held mode (`stacked-prs`), advance an idle snapshot through `server.operatorQueueDeliver()`, and assert the prompt injected into the operator pane contains `Merge mode: stacked-prs` and the `%q` path -->
- [x] T008 Tests in `app/backend/cmd/rk/operator_request_test.go`, `app/backend/cmd/rk/mcp_test.go` and the `app/backend/internal/mcp` schema/policy tests: `--mode` pre-flight errors make no HTTP call, happy-path body and receipt, `--list` ten lines with `acceptsText acceptsMode`, `--list --json` carries `acceptsMode`, help names `--mode`, MCP enum and `mode` arg <!-- R7 R8 --> <!-- rework: add a `--host` case in `host_dispatch_test.go` proving `operator request conductor-plan --mode …` forwards `mode` to the remote `operator_request` tool call. Do NOT add a local template check ahead of host dispatch: `--host` hands every verb's pre-flight to the remote -->

### Phase 4: Polish

- [x] T009 Edit `docs/site/skill/operator.md`, `docs/site/skill.md`, `docs/site/skill/messaging.md` per `intake.md` § What Changes → 6 (check `shll standards skill` first), then run `scripts/sync-skill.sh` <!-- R9 -->
- [x] T010 [P] Update `docs/specs/mcp.md`, `docs/specs/cli-layering.md`, `docs/specs/api.md`, `docs/specs/agent-messaging.md`, only the lines the change makes false <!-- R10 -->
- [x] T011 Add `app/backend/tests/demo/conductor-plan.demo` and run `just demo conductor-plan` once to confirm it produces a transcript <!-- R11 -->
- [x] T012 Run `just lint`, then the touched packages' tests through `just` (see Notes), and fix what they report <!-- R1 R7 R8 -->

## Execution Order

- T001 blocks T002–T004 and T005 (the CLI reads `AcceptsMode`)
- T007 and T008 follow the code they test; T012 runs last

## Acceptance

### Functional Completeness

- [x] A-001 R1: `operatorTemplates` has a `conductor-plan` entry declared `serverScoped`, `acceptsText`, `acceptsMode`; `OperatorTemplateInfo` exports `AcceptsMode` as `acceptsMode`
- [x] A-002 R2: `mode` is accepted only by an `acceptsMode` template and validated with `operator.ValidMergeMode`; both refusals are 400 and the invalid-value message lists the valid set
- [x] A-003 R3: the plan-path check is declared on the registry entry and enforces one line, absolute, existing regular file with the stated status codes
- [x] A-004 R4: `renderConductorPlan` output matches the intake text for both variants, with the path rendered by `%q` — Both complete outputs match the revised intake word for word, including the three default-mode substitutions and the duplicate-plan check with `status --json`.
- [x] A-005 R5: the template is not `chatDelivery`, delivers through `deliverOperatorPrompt`, and no code path checks for a Conductor
- [x] A-006 R6: the queue entry and key carry `mode`, and `operatorQueueDeliver` re-validates mode and path before rendering
- [x] A-007 R7: `rk operator request` has `--mode` with both pre-flight errors in its handler, sends `mode` only when set, forwards `--mode` to the remote tool under `--host`, and `--list` / `--list --json` show `acceptsMode` — The isolated receiving handler rejected `brief-me --mode merge-auto` with exit 2. The remote `conductor-plan` call delivered `merge-auto` to the fixture pane and exited 0.
- [x] A-008 R8: the MCP enum has ten ids including `conductor-plan`, the row has a `mode` enum arg, and the description names the template and its inputs
- [x] A-009 R9: the operator skill carries the "A plan from the Conductor" paragraph and the two pointer edits; the core bundle and messaging page are updated; embedded copies are byte-identical — Verified the paragraph and its position against the intake, and compared all three canonical pages with their embedded copies byte for byte.
- [x] A-010 R10: the four spec files show `--mode` / `acceptsMode` / `conductor-plan` where they enumerate the verb, and no unrelated spec text changed — The four spec diffs describe the new input. The affected memory still describes the previous registry and flags, as anticipated by the intake for hydration.
- [x] A-011 R11: `app/backend/tests/demo/conductor-plan.demo` exists and `just demo conductor-plan` produces a transcript — Ran `just demo conductor-plan` on the isolated rig and inspected the existing Before/After transcripts. The fixture pane received the prompt with the stated mode.

### Scenario Coverage

- [x] A-012 R4: a Go test asserts both prompt variants, including that the not-stated variant names no specific mode in a `--mode` command
- [x] A-013 R5: Go tests cover idle ⇒ 200 with the prompt in the operator pane, and busy ⇒ 202 with the mode on the queued entry
- [x] A-014 R7: a CLI test asserts the exact POST body and the unchanged receipt for the happy path

### Edge Cases & Error Handling

- [x] A-015 R3: tests cover relative path, multi-line text, missing file (404) and directory (400), and that none of them queue
- [x] A-016 R2: tests cover an invalid mode and `mode` on a non-acceptor on the server-scoped route, and a non-empty `mode` on the window-scoped route
- [x] A-017 R6: a test covers a queued entry whose file vanished being dropped, and two modes for one plan producing two entries

### Code Quality

- [x] A-018 Pattern consistency: the new flag, validator, render func and tests follow the shape of `acceptsSession`, `validateOperatorText` and the existing render funcs
- [x] A-019 No unnecessary duplication: the merge-mode set comes from `operator.MergeModes` / `operator.ValidMergeMode` (or a mirror pinned by a drift test), never a new literal list in `api` or `cmd/rk`
- [x] A-020 No magic strings: the template id and new messages are not repeated as unexplained literals across handler branches
- [x] A-021 Focused functions: the handler does not grow an id-specific branch; template-specific behaviour hangs off the registry entry
- [x] A-022 Comments state constraints, not narration, and cite no change ids or PR numbers
- [x] A-023 Tests accompany every added behaviour, and `just lint` passes — `TestOperatorQueueDeliversConductorPlanWithMode` drained a valid plan to pane `%9` and checked the quoted path and original `stacked-prs` mode. The scoped API and CLI tests passed, and `just lint` reported zero issues.

### Security

- [x] A-024 R3: client text reaches the prompt only as a validated single-line path rendered with `%q`; the stat uses no subprocess
- [x] A-025 R2: every new input is validated before any session fetch or tmux call (Constitution I)

## Notes

- Check items as you review: `- [x]`
- All acceptance items must pass before `/fab-continue` (hydrate)
- If an item is not applicable, mark checked and prefix with **N/A**: `- [x] A-NNN **N/A**: {reason}`
- Tests run only through `just` recipes (Constitution, `fab/project/context.md` § Testing). `just test-backend` takes 8–10 minutes on this machine and timing tests in `rk/api` (websocket relay) and `TestMCPEndToEnd` fail under load in code this change does not touch; `GOFLAGS=-p=2 just test-backend` has given green runs. Do not edit Go source while the suite runs: one test rebuilds the `rk` binary mid-run. Report a failure as it is; for a failing test outside the touched code, rerun that package alone before deciding.
- Run `just setup` once in this worktree before any test or demo if it has not been run.
- Never touch the live daemon or the user's tmux server: no `rk serve`, no `rk daemon` outside the `just demo` rig.

## Deletion Candidates

- None — this change adds new functionality without making existing code redundant

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Confident | The text check is a function field on `operatorTemplate` (nil for every other template) returning an `*operatorReject`, and it also returns the cleaned path | The intake asks for a registry declaration, not an id branch; `operatorReject` already carries status and message for the handler | S:70 R:90 A:80 D:70 |
| 2 | Confident | The window-scoped route rejects any non-empty `mode` through the same validator as the server-scoped route | Closed posture as for `session`; one validator keeps the two routes from drifting | S:65 R:90 A:85 D:75 |
| 3 | Confident | A directory or other non-regular file is a 400 and only a missing path is a 404 | The intake states it; a directory is a malformed request, a missing file is state | S:75 R:90 A:75 D:65 |
| 4 | Confident | The MCP `mode` enum imports `operator.MergeModes` if `internal/mcp` can import `rk/internal/operator` without a cycle, else it is a mirrored list pinned by a `cmd/rk` drift test | Follows the existing template-id mirror; the choice depends on the import graph found at apply | S:70 R:90 A:75 D:65 |
| 5 | Confident | The demo shows delivery into a fixture operator pane only if the rig can host one; otherwise the PR body says so and the Go tests carry the rendered text | The plan asks for CLI transcripts; the rig's limits are known only by trying | S:60 R:90 A:65 D:60 |
| 6 | Certain | No frontend, palette or route change | Intake § Not in this change; the route already exists | S:90 R:90 A:90 D:90 |

6 assumptions (1 certain, 5 confident, 0 tentative).
