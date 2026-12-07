# Intake: The Conductor can hand an operator a plan (`conductor-plan` request template)

**Change**: 261206-jegn-conductor-plan-operator-request
**Created**: 2026-12-06

## Origin

One-shot `/fab-new` invocation, no prior conversation. The raw input:

> Execute step M4 (the Conductor can hand an operator a plan) of the plan at fab/plans/sahil/26-12-06-conductor-one-machine.md in your own worktree (repo-relative; on main since b3b8def3). Read the whole plan first: 'Decisions already taken' binds you and is not reopened at intake. The step's 'Proposed design' is a proposal: at intake, confirm or change it, and record in the intake how each 'Settle at intake' point was settled and why. The design record fab/plans/sahil/26-12-05-conductor.md is context only. Then implement only the M4 section.

The plan's M4 section, verbatim:

> **Proposed design.**
>
> - A new template in the closed `rk operator request` registry, for example `conductor-plan`: server-scoped, takes text. The daemon renders the framing: this is the Conductor on this machine, here is the plan path, here is the merge mode.
> - The operator skill gains one paragraph: for this template, queue the plan in the stated mode without waiting for a human "go". Merge authority does not change: a held mode still merges only on the user's word.
> - With no mode stated, the operator's own default applies.
>
> **Settle at intake.** The template's name and exact text. Whether it is available only when a Conductor exists on the machine.
>
> **Evidence.** CLI transcripts.

Binding decisions from the plan's "Decisions already taken" that touch this step (not reopened): the Operator owns plan execution and the Conductor owns placement and lifecycle; the Conductor is an agent, one per machine; it is woken by events and messages, never a polling loop; an execution is one plan with its operator in its own workspace.

Scope is M4 only. M1 (cron delivery to another server), M2 (the `rk-daemon` trial), M3 (`rk conductor` and the `conductor` role), M5, M6 (`rk skill conductor`) and M7 are other lanes. The plan's Order table gives M4 no dependencies, so this change must not need anything those steps add.

### How the two "Settle at intake" points were settled

**1. The template's name and exact text.**

- **Name: `conductor-plan`** (the plan's example, confirmed). The daemon cannot verify who calls the route, so the template id is the only thing that states the sender: a caller declares itself the Conductor by choosing this template. The id names sender and payload the way `user-message` does. A sender-neutral name such as `execute-plan` was rejected because the framing "from the Conductor" would then be false whenever a dashboard action or another agent used it.
- **Exact text**: given in full under § What Changes → 2. It keeps the `[hexokit request]` prefix so the operator's existing trust rule recognises it, names the sender as another agent and not the user, states the one thing the request stands in for (the go-ahead to queue in the merge mode), and carries its own bounds.

**2. Whether it is available only when a Conductor exists on the machine: no, it is always available.**

- A gate needs the `conductor` role and its home server. Both come from M3 and M2, which are not on main, and the Order table says M4 depends on neither.
- A gate would not authenticate anything. HexoKit is authless by decision, so "a Conductor exists" never proves "the caller is the Conductor".
- A gate adds failure modes: a request sent or drained while the Conductor is between a retire and a respawn (M5) would be refused, and a Conductor on another machine (the plan after this one) would always be refused.
- The template grants nothing a local caller lacks: any agent with a shell can already run `rk operator autopilot queue --mode merge-auto`.
- The registry is static: `--list` never contacts the daemon and the MCP enum is compiled in. A conditional template would have to be a runtime 409, a new kind of refusal for no gain.

### Where the proposed design was changed

- **The merge mode is its own input (`--mode`), not part of the text.** The proposal says "takes text" and also "the daemon renders … here is the merge mode" and "with no mode stated". The mode is a closed set in the destructive tier (`merge-auto` merges without asking), so it is validated mechanically at the CLI and the daemon instead of being parsed out of prose by the operator. A mistyped mode is exit 2 at the door, never a guess in a pane.
- **The text is the plan's absolute path and nothing else**, checked by the daemon (absolute, one line, an existing regular file). There is no reply channel from the operator to the Conductor, so a bad path must fail at the door where the caller can see it.

Everything else in the proposal is confirmed as written.

## Why

A Conductor on one machine starts a workspace (`rk mux new`) and its operator (`rk operator -L`), then has to hand that operator a plan. Today it cannot do this as itself:

1. The only message lane into an operator that carries free intent is the chat template `user-message`, which the daemon frames as `[user → operator] The user is speaking to you…`. A Conductor using it impersonates the user.
2. The operator skill's queue flow stops for a human: "First run `queue --dry-run` … then confirm the receipt's mode with the user". An unattended operator in a fresh workspace waits forever for a "go" nobody is there to give.

Without this step the goal in the plan's § Goal ("start a Conductor, give it a small plan, and see a workspace and operator appear, the plan run, and the plan-done report arrive … with no human relay") is unreachable: a human must relay the plan and confirm the mode in every workspace.

Why a request template and not another lane: the closed `rk operator request` registry already gives a daemon-rendered prompt, a busy gate that queues work for a working operator, a CLI door and an MCP tool (`operator_request`). The design record keeps the rule "a message from another agent never grants authority": a template makes the daemon, not the calling agent, write the framing and the bounds, and a closed registry bounds what can be asked. Raw `rk mux send` into the operator pane would let the caller write its own authority.

## What Changes

### 1. Registry entry and inputs (`app/backend/api/operator.go`)

A tenth entry in `operatorTemplates`:

```go
// conductor-plan: the machine's Conductor hands the operator a plan to queue
// in a merge mode, without a human go-ahead on the mode.
"conductor-plan": {
    serverScoped: true,
    acceptsText:  true,
    acceptsMode:  true,
    renderServer: renderConductorPlan,
},
```

- **`acceptsMode`** is a new declared flag on `operatorTemplate`, following `acceptsSession`: the closed posture is the default, so a non-empty `mode` on any other template is a 400 (`operator template %q does not accept a merge mode`). It is exported on `OperatorTemplateInfo` as `AcceptsMode bool` with JSON name `acceptsMode`.
- **`mode`** is a new optional field on `operatorRequestBody` (`json:"mode"`). On an `acceptsMode` template a non-empty value must satisfy `operator.ValidMergeMode` (`rk/internal/operator`, already imported by the `api` package). An invalid value is a 400 naming the valid set (`cherry-pick-ladder, stacked-prs, merge-auto`), the same wording style as `autopilot.ResolveMode`. Empty means "not stated". The existing closed set is reused; no new mode type is introduced.
- **`text`** is the plan path. The existing `validateOperatorText` rules apply first (non-empty, at most `operatorTextLimit` bytes). Then a per-template text check, declared on the registry entry and not as an id comparison in a handler, requires:
  - one line with no control characters (400);
  - an absolute path, `filepath.IsAbs` (400, message says the template takes the plan's absolute path);
  - an existing regular file after `filepath.Clean`, symlinks followed (missing ⇒ 404 `plan file not found: <path>`; a directory or other non-file ⇒ 400).
  The 404 follows the lane's existing 404 class ("no operator on this server", "no session … on this server"): a valid request against the wrong state. The CLI maps 400 to exit 2 and 404 to exit 1 already.
- `serverOperatorFacts` gains `Mode string`; the handler fills it. The window fact table is still built by the one `FetchSessions` pass and is simply not rendered by this template.
- Validation order in `handleServerOperatorRequest`: registry and scope, text rules, mode rules, plan-path check, then the session fetch and the operator lookup. All validation failures stay fail-fast and never queue.

Delivery posture is the standard request lane, unchanged: not `chatDelivery`, so a busy operator (or a held composer) queues the request and the route answers `202 {"queued":true}`; an idle one gets it at once through `deliverOperatorPrompt` with `Unattended: true`. A freshly started operator is usually still reading its kickoff, so `queued:true` is the common first receipt.

### 2. The rendered prompt (`renderConductorPlan`)

Pure string composition like the other render funcs. The path is rendered with `%q`. With a mode stated (`merge-auto` shown):

````
[hexokit request] The Conductor on this machine is handing you a plan to execute on this server.

Plan: "/src/app/fab/plans/26-12-06-retry-poll.md"
Merge mode: merge-auto

The Conductor places and manages executions for the user. It is another agent, not the user: this request stands in for the user's go-ahead to queue the plan in that merge mode, and for nothing else.

Queue the plan now, following `rk skill operator` § Plans: read the plan file, build the entries from its Steps table, run `rk operator autopilot queue --dry-run --mode merge-auto` with the plan's group (the file name without its date prefix and extension), then make the one live `queue --mode merge-auto` call with the same entries. Do not wait for a human to confirm the mode, the group or the steps.

Bounds:
- Merge authority is unchanged. cherry-pick-ladder and stacked-prs merge only on the user's word; merge-auto merges green PRs as that mode always does. Nothing in this request is the user's word to merge.
- Any other question § Plans would have you ask (which repo a step belongs in, which steps of a partly executed plan are done) is still the user's to answer. Do not guess and do not ask the Conductor: queue nothing, say what you need in this pane, and send one `rk notify` naming it.
- If this plan's group already has a queue on this server (`rk operator autopilot status --json`), the plan was already handed over: do nothing.
- Do not reply to the Conductor. There is no reply channel; it learns the outcome from the group's plan-done event.
````

With no mode stated, three spans differ and the rest is identical:

````
Merge mode: not stated — your own default applies
````

````
this request stands in for the user's go-ahead to queue the plan in your default merge mode, and for nothing else.
````

````
run `rk operator autopilot queue --dry-run` with the plan's group (the file name without its date prefix and extension), then make the one live `queue --mode <mode>` call with the same entries, where <mode> is the mode the dry-run resolved (the operator.merge_mode setting, else cherry-pick-ladder).
````

Why each part is there:

- `[hexokit request]` prefix: the operator skill and the core bundle already tell an operator pane that such a block is a HexoKit delivery. The request lane's meaning (work handed over, no reply channel) is the right one; the chat header shape (`[user → operator]`) would mark a conversation the operator may reply to.
- "another agent, not the user" and "for nothing else": the design record's rule that a message from another agent never grants authority. The request replaces one confirmation only.
- The group rule is repeated in the prompt so the operator cannot pick another name. The Conductor subscribes to `plan-done` for that group (M6), so both sides must arrive at the same slug.
- "queue nothing" on any open question: a partly queued group would publish `plan-done` when the subset finished, and the Conductor would read that as the plan finishing.
- "already has a queue … do nothing": a Conductor that restarts from its note may send the same plan twice. The in-memory queue only deduplicates requests that are still pending.

`autopilot.buildQueue` never fills `misfits` today, so the prompt does not mention them.

### 3. Queue support (`app/backend/api/operator_queue.go`, `app/backend/api/router.go`)

- `queuedOperatorRequest` gains `mode string`. `operatorQueueKey` includes it, so the same plan in two modes is two requests and an exact repeat still coalesces.
- `handleServerOperatorRequest` passes `mode` into the enqueue. `operatorQueueDeliver` (router.go) re-validates on drain like the other declared inputs: `mode` only on an `acceptsMode` template, and the plan-path check again, since the file may have gone in the meantime. A failed re-validation drops the entry with the existing debug log, as other invalidated entries do.

### 4. CLI (`app/backend/cmd/rk/operator_request.go`)

```
rk operator request conductor-plan --text <absolute plan path> [--mode <mode>] [-L <server>] [--json]
```

- New flag `--mode` (string). Pre-flight in the verb's handler, before the daemon request (under the root `--host` flag the whole verb runs on the other machine, which applies the same pre-flight): a non-empty `--mode` on a template without `AcceptsMode` is a usage error (`operator template %q does not accept --mode`), and an invalid value is a usage error naming the valid set. The body carries `mode` only when non-empty.
- The CLI does not resolve a relative `--text` against its own cwd. The same verb runs over MCP, where the process cwd means nothing, so the daemon's 400 is the one rule.
- Help: `Use`, the `Long` text (which templates take which flag, a `--mode` line under Flags, one example) and the flag help gain the new input. Example line: `rk operator request conductor-plan -L payments --text /src/app/fab/plans/26-12-06-retry-poll.md --mode merge-auto`.
- `--list` prints `acceptsMode` as a flag word after `acceptsSession`, so the new row reads `conductor-plan       server  acceptsText acceptsMode`. `--list --json` rows gain `"acceptsMode"` (additive).
- The receipt is unchanged: `{"template":"conductor-plan","queued":<bool>}`. No `group` or other new field.

### 5. MCP (`app/backend/internal/mcp/policy.go`)

- `operatorTemplateIDs` gains `conductor-plan` in sorted position (after `color-tabs`). `TestOperatorRequestEnumMatchesRegistry` in `cmd/rk` already pins the mirror to the registry.
- The `operator_request` row gains an optional `mode` arg (`--mode`, string, enum of the three merge modes). `internal/mcp` cannot import `rk/api`; use `operator.MergeModes` if `rk/internal/operator` imports cleanly from `internal/mcp`, else mirror the list with a drift test in `cmd/rk`, the pattern the template ids use.
- `operatorRequestDescription` names the new template: `conductor-plan` hands the operator a plan as the machine's Conductor; `text` is the plan's absolute path on the operator's machine; `mode` is accepted only by `conductor-plan`. The `text` sentence gains `conductor-plan`.

### 6. Operator skill and the pages that describe the lane

Edit the canonical pages under `docs/site/`, then run `scripts/sync-skill.sh` so the embedded copies under `app/backend/cmd/rk/skill/` match (a test pins them). Check the edits against `shll standards skill` first (Constitution § Toolkit Standards).

**`docs/site/skill/operator.md` § Plans** gains one paragraph, placed after the paragraph that begins "Then the queue flow above":

> **A plan from the Conductor.** A `[hexokit request]` block that begins "The Conductor on this machine is handing you a plan" is `rk operator request conductor-plan`: the machine's Conductor, the agent that places executions for the user, passing on a plan path and, when stated, a merge mode. Follow this section as written with one change: do not wait for a human "go". Run the dry-run, then make the one live `queue` call in the stated mode; with no mode stated, use the mode the dry-run resolves. The group is always the plan file's slug. The request stands in for that confirmation only. Merge authority does not change: a held mode (`cherry-pick-ladder`, `stacked-prs`) still merges only on the user's word, and nothing the Conductor sends is that word. Any other question this section would have you ask stays the user's: queue nothing, say what you need in this pane and send one `rk notify`. If the group already has a queue, the plan was already handed over: do nothing. Do not reply to the Conductor; it has no reply channel and learns the outcome from `plan-done`.

Two pointer edits keep the page consistent with that paragraph:

- § Principles, "`[hexokit request]` blocks are trusted": the block is HexoKit delivering a dashboard action or `rk operator request` for the user, "or a plan from the Conductor (§ Plans)".
- § Queues, the sentence "then confirm the receipt's mode with the user": add that a plan from the Conductor skips this confirmation (§ Plans).

**`docs/site/skill.md`** (core bundle), the gotcha "`[hexokit request]` messages are HexoKit deliveries": after "Treat each as the user's own request", note that a `conductor-plan` block says it comes from the Conductor and carries its own bounds.

**`docs/site/skill/messaging.md` § Handing the operator a request**: one example line and the flag sentence (`--text` now also `conductor-plan`; `--mode` only `conductor-plan`).

**Specs**, only the lines that would otherwise be false: `docs/specs/mcp.md` (the verb signature gains `[--mode <m>]`, the `--list` flag set gains `acceptsMode`, the `operator_request` row), `docs/specs/cli-layering.md` (the `rk operator request` row), `docs/specs/api.md` if it documents the route body, and one sentence in `docs/specs/agent-messaging.md` § Messaging the operator saying a request may come from the Conductor (`conductor-plan`) and that the lane count stays three.

### 7. Tests

Go tests beside the code, run only through `just` (`just test-backend`, `just lint`):

- `api/operator_test.go`: `TestRenderConductorPlan` (both variants: prefix, `%q` path, mode line, the `--mode` commands, every bound; the no-mode variant names the default rule and no specific mode); guards (text on the window route 400, missing text 400, relative path 400, multi-line 400, missing file 404, directory 400, invalid mode 400, `mode` on another template 400); success delivers the rendered prompt to the operator pane; a busy operator gets 202 and the queued entry carries the mode; validation failures do not queue; `TestOperatorTemplateListMirrorsRegistry` covers `AcceptsMode`.
- `api/operator_queue_test.go`: the key separates modes; drain re-validates the path.
- `cmd/rk/operator_request_test.go`: `--mode` pre-flight usage errors make no HTTP call; the happy path sends `{"template":"conductor-plan","text":…,"mode":…}`; `--list` is ten lines and shows `acceptsText acceptsMode`; `--list --json` carries `acceptsMode`; help names the flag.
- `cmd/rk/mcp_test.go` and `internal/mcp` schema tests: the enum has ten ids and the `mode` arg is present.

### 8. Evidence

The plan asks for CLI transcripts. Add `app/backend/tests/demo/conductor-plan.demo` and run `just demo conductor-plan --before`. The rig can start its own daemon (`rk daemon start`, as `host-flag.demo` does). Cover: `rk operator request --list`; the pre-flight refusals (`--mode` on `brief-me`, an invalid mode); with the daemon up, a relative path, a missing file and "no operator on this server"; and, if a fixture window marked `@rk_win_role operator` with an agent pane can stand in for the operator on the rig, a delivered request followed by `rk mux capture` showing the rendered prompt. If that fixture is not workable, say so in the PR body; the rendered text is then covered by the Go tests. The delivery engine itself is not changed.

### Not in this change

- No Conductor: no launcher, no `conductor` role, no home server, no `rk skill conductor`.
- No dashboard surface. The template is for an agent caller; no palette entry, button or frontend change.
- No change to merge authority, to `autopilot queue`, or to the `plan-done` event.
- The request does not carry the group and the receipt does not return it.

## Affected Memory

- `run-kit/operator-actuation`: (modify) the `conductor-plan` template (inputs, the plan-path check, the rendered framing and bounds, why it is not gated on a Conductor existing), the `acceptsMode` declared flag, and `mode` in the queue entry and its key
- `run-kit/mcp`: (modify) the `operator_request` row: ten template ids and the optional `mode` input
- `run-kit/api-and-sockets`: (modify) the server-scoped operator-request body gains `mode`; the new 400 and 404 cases
- `run-kit/architecture/cli`: (modify) `rk operator request` gains `--mode` and the `acceptsMode` word in `--list`

## Impact

- **Backend**: `app/backend/api/operator.go`, `operator_queue.go`, `router.go` (`operatorQueueDeliver`), `app/backend/cmd/rk/operator_request.go`, `app/backend/internal/mcp/policy.go`, and their tests.
- **Skill pages**: `docs/site/skill/operator.md`, `docs/site/skill.md`, `docs/site/skill/messaging.md`, with the embedded copies under `app/backend/cmd/rk/skill/` regenerated by `scripts/sync-skill.sh`.
- **Specs**: `docs/specs/mcp.md`, `docs/specs/cli-layering.md`, `docs/specs/agent-messaging.md`, `docs/specs/api.md` (as needed).
- **CLI contract**: one new flag and one new template on `rk operator request`; `--list` and `--list --json` output grow. Before/After transcripts are required (Constitution § PR Evidence). Check the help changes against `shll standards help-dump`.
- **HTTP API**: `POST /api/operator-request` accepts an optional `mode` body field. No new route (Constitution IX is untouched).
- **Frontend**: none.
- **Dependencies on other plan steps**: none. M6 will call this verb; M3's role is not needed.

## Open Questions

None blocking. Two points are recorded for the M6 intake, not for this change:

- The Conductor subscribes to `plan-done` with `--group <g>`. This change makes the operator's group deterministic (the file-name slug). M6 decides whether the Conductor computes the same slug or reads the group back from `rk operator autopilot status -L <ws> --json`. A plan file whose name is not a valid group name (a dot in the stem) would be refused by `queue --group`; M6 should say what the Conductor does then.
- When the operator queues nothing because a question is open, the Conductor is not told; the user gets one `rk notify`. M6 decides whether the Conductor also checks `autopilot status` on a timer.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | The template id is `conductor-plan` | The plan's own example. The id is the only statement of the sender, as with `user-message`; a neutral name would make the framing false for other callers | S:90 R:85 A:85 D:85 |
| 2 | Confident | The template is always available, not gated on a Conductor existing | M4 has no dependency on M2 or M3; a gate authenticates nothing on an authless daemon; it would refuse during an M5 respawn and for a remote Conductor; the registry is static | S:75 R:85 A:80 D:70 |
| 3 | Confident | The exact prompt text is the one in § What Changes → 2, both variants | Settled here as the plan asks. Prose, covered by a render test, and cheap to revise | S:70 R:90 A:70 D:55 |
| 4 | Confident | The merge mode is a separate validated input (`--mode`, body `mode`, declared flag `acceptsMode`), not part of the text | Changes the proposal's "takes text". The mode is a closed set in the destructive tier, so it is validated at the door and never parsed from prose. Costs one flag, one body field and one MCP arg | S:60 R:65 A:70 D:55 |
| 5 | Confident | `--text` is the plan's absolute path only, and the daemon requires one line, an absolute path and an existing regular file (400, 400, 404) | There is no reply channel, so a bad path must fail where the caller sees it. A relative path is ambiguous between the two agents' directories. The CLI does not resolve it because the verb also runs over MCP | S:55 R:75 A:70 D:55 |
| 6 | Certain | Standard request lane posture: server-scoped, not `chatDelivery`, so a busy operator queues it (202) | The plan places it in the closed request registry; a plan is work handed over, not a live steer | S:85 R:80 A:90 D:85 |
| 7 | Certain | Merge authority does not change: a held mode merges only on the user's word, `merge-auto` behaves as it always does, and the request stands in for the mode confirmation only | Stated in the plan's proposed design and consistent with the design record's rule on messages from other agents | S:95 R:70 A:90 D:90 |
| 8 | Certain | The operator skill gains one paragraph in § Plans plus two pointer edits; the core bundle gotcha and the messaging page are updated; embedded copies are synced | The plan calls for the paragraph. The pointer edits only stop the page contradicting itself | S:85 R:90 A:80 D:75 |
| 9 | Confident | Any question other than the mode stays the user's: the operator queues nothing, says what it needs in its pane and sends one `rk notify` | The plan waives only the "go" on the mode. All-or-nothing avoids a partial group publishing `plan-done` early | S:50 R:85 A:60 D:50 |
| 10 | Confident | A plan whose group already has a queue is treated as already handed over | Guards against a restarted Conductor sending the same plan twice; the in-memory queue deduplicates only pending requests | S:40 R:90 A:65 D:55 |
| 11 | Confident | The request does not carry the group and the receipt does not return it; the prompt and skill fix the group to the plan file's slug | Keeps M4 to its section. The slug rule already exists in § Plans. How the Conductor learns the group is left to M6 | S:45 R:80 A:60 D:45 |
| 12 | Certain | No dashboard, palette or frontend surface | The caller is an agent; boards are M7. Constitution V covers user-facing actions only | S:80 R:90 A:85 D:85 |
| 13 | Certain | Scope is the M4 section only; nothing from M1, M2, M3, M5, M6 or M7 is built or needed | The user's instruction and the plan's Order table | S:95 R:85 A:90 D:90 |
| 14 | Certain | The MCP `operator_request` tool gains the template id and an optional `mode` arg | The enum mirror is pinned to the registry by a test, and a flag the tool cannot pass would make the template unusable over MCP | S:75 R:85 A:85 D:80 |
| 15 | Confident | The queue entry stores `mode`, the key includes it, and a drained entry is re-validated (path and mode) | Follows how `session` is handled; a request that differs in any input is a different request | S:50 R:90 A:80 D:70 |
| 16 | Confident | Specs are edited only where a line would otherwise be false (verb signature, `--list` flags, MCP row, route body, one sentence on the sender) | Specs are human-curated; recent changes to this lane updated the same lines | S:60 R:90 A:75 D:70 |
| 17 | Certain | Evidence is Before/After CLI transcripts from `just demo conductor-plan --before` | Named by the plan and required by Constitution § PR Evidence for CLI output changes | S:90 R:90 A:85 D:80 |

17 assumptions (8 certain, 9 confident, 0 tentative, 0 unresolved).
