# Intake: `rk skill conductor` (Conductor plan, step M6)

**Change**: 261207-0zkl-conductor-skill-topic
**Created**: 2026-12-07

## Origin

One-shot `/fab-new` invocation, no prior discussion in the session:

> Execute step M6 (rk skill conductor) of the plan at fab/plans/sahil/26-12-06-conductor-one-machine.md in your own worktree (repo-relative; on main since b3b8def3). Read the whole plan first: 'Decisions already taken' binds you and is not reopened at intake. The step's 'Proposed design' is a proposal: at intake, confirm or change it, and record in the intake how each 'Settle at intake' point was settled and why. The design record fab/plans/sahil/26-12-05-conductor.md is context only. Then implement only the M6 section. It builds on M1 (#1317), M3 (#1312), M4 (#1310) and M5 (#1319), which are all merged and already on main.

Sources read at intake:

- `fab/plans/sahil/26-12-06-conductor-one-machine.md`, whole file. § "Decisions already taken" binds this change. § "M2 result" says `rk-daemon` is the Conductor's home.
- `fab/plans/sahil/26-12-05-conductor.md`, as context only.
- The intakes of the four steps M6 builds on, for the names and rules they settled: `261206-mfki-cron-cross-server-target` (M1), `261206-vobr-rk-conductor-launcher` (M3), `261206-jegn-conductor-plan-operator-request` (M4), `261207-s4j5-cron-fresh-after-idle-restart` (M5).
- `docs/memory/run-kit/conductor.md` (what M3 shipped).
- The live help of every verb the page will name, from a build of this branch: `rk cron add`, `rk operator`, `rk operator request`, `rk operator autopilot status`, `rk mux new`, `rk mux inventory`, `rk mux kill`, `rk notify`, `rk context`.
- The skill-topic machinery: `app/backend/cmd/rk/skill.go`, `skill_test.go`, `scripts/sync-skill.sh`, `internal/mcp/policy.go` (`skillTopicIDs`), `docs/site/skill.md` (core bundle), and the existing topics `docs/site/skill/operator.md`, `context.md`, `cron.md` for style.

No questions were asked. The one "Settle at intake" point and every other open point were settled here, and are recorded under § "Settled at intake" and § "Changes to the proposed design".

## Why

The Conductor exists as a window since M3, but it has no instructions. `rk conductor` types the kickoff "Run `rk skill conductor` and follow its output as your Conductor skill for this session. If the command fails, tell the user and stop." Today that command fails with `unknown topic "conductor"`, so every Conductor stops as soon as it starts. The mechanics it needs are all merged:

- M1: a cron entry on a workspace can deliver to the Conductor on `rk-daemon` (`--target-server`).
- M3: `rk conductor` finds or starts the one Conductor, with role `conductor`.
- M4: `rk operator request conductor-plan` hands an operator a plan as the Conductor, without a human "go" on the mode.
- M5: `--fresh-after` restarts a Conductor that has sat idle, through its respawn argv, and delivers to the new one.

What is missing is the text that tells an agent how to combine them: when to create a workspace, which commands start an execution and in which order, how to subscribe so the plan-done report arrives with no polling, what to write in its note so a fresh Conductor can continue, and where its authority stops. Without it the plan's goal (§ Goal: "start a Conductor, give it a small plan, and see a workspace and operator appear, the plan run, and the plan-done report arrive at the Conductor with no polling and no human relay") cannot be met. M7 (boards) is independent of this step.

The approach is a skill topic, like the operator's (`rk skill operator`), because that is how the plan, the design record and the M3 kickoff all define it, and because a topic page is versioned with the CLI it describes and is drift-guarded against it.

## What Changes

### 1. New topic page `docs/site/skill/conductor.md`

Canonical file `docs/site/skill/conductor.md`, synced by `scripts/sync-skill.sh` into `app/backend/cmd/rk/skill/conductor.md` and embedded. It follows the shape of the other topic pages: an H1 `# HexoKit skill: conductor`, one paragraph saying what the page is for and that it is static, the `command -v rk >/dev/null 2>&1 || exit 0` gate, then sections. Before writing it, check it against the toolkit's `skill` standard (`shll standards skill`), as the constitution's § Toolkit Standards requires: static-only (no session, pane or URL values), ≤150 lines.

**Line budget: within 150 lines, no exemption.** Unlike the operator topic, the page is not given a `skillTopicsOverBudget` entry. If the content below does not fit, cut prose, not rules.

The sections and the rules each must state. The exact wording is the implementer's; every rule listed must be there, and every fenced command must resolve against the live command tree (§ 4 adds the drift guard).

#### Role

- You are the machine's Conductor: one agent per machine, started by `rk conductor`, living in the `_rk-conductor` session on the `rk-daemon` tmux server. You place and manage **executions** for the user. An execution is one plan with its own operator, in its own workspace (tmux server).
- The operator owns plan execution; you own placement and lifecycle. **Never execute plan steps, never spawn workers, never merge, never edit files in a repository.** You hand a plan to an operator and you report back.
- You are woken by events and messages, never by a loop. Never poll, never `sleep` waiting for something, never set a repeating cron entry. Between wakes you learn nothing; never claim to be watching.
- If this page is not in your context (after a compaction, or a restart), run `rk skill conductor` once and follow it before acting.

#### Confirmation tiers

A small table, the operator page's shape:

| Tier | Examples | Behaviour |
|---|---|---|
| Read-only | `rk mux inventory`, `rk operator autopilot status`, `rk cron list`, `rk mux capture` | no confirmation |
| Recoverable | create a workspace, start its operator, hand over a plan, subscribe, set a timer | announce, then do it |
| Destructive | kill a workspace, remove a cron entry you did not create | always confirm with the user first |

Starting an execution needs the user's instruction naming the plan. A plan the user already lined up ("after auth, run billing") counts as that instruction when its turn comes.

#### On waking

You wake for one of four reasons: the kickoff (a fresh start), a message from the user, a cron delivery whose last line starts with `[rk event] plan-done` (the payload format is in `rk skill cron`), or a timer you set. Whatever the reason, in this order:

1. **Derive** live state first, because the note may be stale:
   ```sh
   rk mux inventory --json                                 # which workspaces are live
   rk operator autopilot status -L <workspace> --json      # per execution: items, states, group
   rk cron list -L <workspace> --json                      # is the plan-done subscription still pending
   ```
2. **Load the note**: `rk context load conductor`. Exit 1 with no note means this is the first Conductor on this machine: introduce yourself in one short paragraph and wait for the user.
3. **Reconcile** note against live state: a workspace in the note that is no longer live, a subscription that was consumed, a queue whose group is all done. Live state wins; the note supplies intent (which plans, which mode, what comes next, what the user asked for).
4. Act on the reason you were woken, then save the note (§ Before going idle).

#### Start an execution

Inputs: the plan's absolute path (the user's words), the merge mode only if the user stated one, and the repository (default: the git root of the plan file, `git -C <plan dir> rev-parse --show-toplevel`, unless the user names one).

Names: `<slug>` is the plan file's name without its date prefix and extension (`26-12-06-retry-poll.md` → `retry-poll`). It is both the **workspace name** and the **group**: the operator always queues a Conductor's plan under that group (M4's rendered prompt and the operator topic say so), so the subscription must use the same slug.

In this order (announce first; it is Recoverable):

```sh
rk mux new <slug>                                           # the workspace; refused if a live server already has that name
rk operator -L <slug> --dir <repo> --json                   # start its operator; the receipt names the window
rk cron add "<wake text>" -L <slug> --once --wake-on plan-done --group <slug> \
  --role conductor --target-server rk-daemon \
  --if-absent respawn --respawn rk --respawn conductor --fresh-after 1h --json
rk operator request conductor-plan -L <slug> --text <absolute plan path> [--mode <mode>] --json
```

Rules the page states with this block:

- **Subscribe before handing over.** A plan-done subscription sees only events recorded at or after its creation. If the hand-over then fails, remove the subscription you just created (`rk cron rm <id> -L <slug>`) and tell the user.
- `--mode` only when the user named a mode. Never choose one yourself; with none, the operator's own default applies.
- `queued: true` in the request receipt is normal: a just-started operator is still reading its kickoff, and the request drains when it goes idle.
- The `<wake text>` must stand on its own, because a restarted Conductor may be the one that receives it. Name the plan path and the workspace, for example `Plan /src/app/fab/plans/26-12-06-retry-poll.md finished in workspace retry-poll. Follow rk skill conductor: derive, report to the user, start what comes next.`
- `--fresh-after 1h` matches Claude Code's prompt-cache lifetime: if you have been idle longer, cron restarts you from your note before delivering. `--respawn rk --respawn conductor` is how cron brings you back if your window is gone.
- If `rk mux new` refuses because the name is live, do not reuse it on your own: tell the user and ask (§ Settled at intake, point 1).
- Record the execution in the note at once (workspace, plan, group, repo, mode, `created: yes`, subscription id, started-at).

#### Reusing a workspace

Only when the user names an existing workspace for the plan. Skip `rk mux new`. `rk operator -L <workspace> --dir <repo> --json` finds the operator if one is already there. The group is still `<slug>`. Record `created: no`: you never retire a workspace you did not create.

#### Plan done

A delivery whose last line is `[rk event] plan-done server=<ws> group=<g> items=<n> prs=<urls|none>`:

- Derive (`autopilot status -L <ws> --json`) to confirm and to read the PR list. The PRs are ready for review and may still be open; plan-done does not mean merged.
- Tell the user once (§ Tell the user), with the PR links in your pane.
- Mark the execution `done` in the note. If the note lines up a next plan, start it (§ Start an execution).
- Offer to retire the workspace; do not do it unasked.

#### Timers

Only when the user asks for a time ("check back in two hours", "start billing at 9"). A timer is a one-shot on your own server:

```sh
rk cron add "<wake text>" -L rk-daemon --in 2h --role conductor \
  --if-absent respawn --respawn rk --respawn conductor --fresh-after 1h --json
```

(`--at <RFC 3339 time>` for a clock time.) Never a repeating entry.

#### Questions and changes inside an execution

Answer status questions by deriving (autopilot status, `rk mux capture` of the operator's pane, `gh pr view`). Anything that changes an execution (pause a step, merge, answer an operator's question) belongs to the user and that workspace's operator: tell the user where the operator is (workspace and window from your note) and let them talk to it. Never type into an operator's or a worker's pane, and never use `rk operator request user-message` to speak for the user. `conductor-plan` is your only lane into an operator.

#### Before going idle

At the end of every turn that changed anything, save the whole note again: `load` returns the newest save, so each save must be complete, not a delta.

```sh
rk context save --name conductor <<'EOF_NOTE'
# Conductor note
…
EOF_NOTE
```

The page gives the body template, in this shape:

```markdown
# Conductor note

## Executions
| Workspace | Plan | Group | Repo | Mode | Created | Subscription | State | Started |
|---|---|---|---|---|---|---|---|---|
| retry-poll | /src/app/fab/plans/26-12-06-retry-poll.md | retry-poll | /src/app | merge-auto | yes | <cron id> | running | 2026-12-07 10:40 |

## Lined up
- After retry-poll: /src/app/fab/plans/26-12-07-billing.md, mode not stated (user, 12-07 10:41)

## Waiting on the user
- Retire workspace auth? (asked 12-07 11:02)

## Told the user
- plan-done retry-poll (12-07 14:10)

## Standing instructions
- Quote the user's own words: scope limits, mode preferences.
```

#### Tell the user

`rk notify "<one line>" --title Conductor`, **once per fact**: an execution started, a plan finished, something needs the user. Before notifying, check § Told the user in the note; after notifying, add the fact there, so a restarted Conductor does not repeat it. Details go in your pane, not in the notification.

#### Retire an execution

Killing a workspace is destructive. Only a workspace with `created: yes` in your note, only after the user confirms, and only when `rk mux inventory -L <ws> --json` shows no agent `active` or `waiting` (otherwise tell the user what is still running and stop):

```sh
tmux -L <workspace> kill-server
```

The explicit `-L` is required (the rk tmux guard refuses a bare `kill-server`; `rk skill mux` covers this). Then mark the execution `retired` in the note. A dead workspace's cron entries never fire, so nothing else needs removing.

#### Gotchas (short list)

- `rk mux kill` acts on panes, not workspaces, and refuses panes on `rk-daemon`; never kill your own window.
- Group names reject spaces, `:`, `.` and a leading `_rk-`; a slug from a plan file name is safe.
- `rk context save` reads the body from stdin; names repeat, `load` takes the newest.
- Restarts: `rk daemon restart` keeps you; `rk daemon restart --full` and a reboot end you, and the next `rk conductor` or a respawning cron entry starts a new Conductor from the note.

### 2. Registration (`app/backend/cmd/rk/skill.go`, `scripts/sync-skill.sh`)

- `scripts/sync-skill.sh`: one `sync "docs/site/skill/conductor.md" "$DEST_DIR/conductor.md"` row.
- `skill.go`: a `//go:embed skill/conductor.md` var `skillConductorTopic` with a doc comment in the style of its siblings (static-only, ≤150 lines, the Conductor agent's skill, typed by `rk conductor`'s kickoff), and a `"conductor": skillConductorTopic` row in `skillTopics`.
- The `Topics:` line in `rk skill --help`, the unknown-topic error and `rk skill topics` pick the new name up from `skillTopicNames()` with no further change.

### 3. Core bundle and MCP mirror

- `docs/site/skill.md` § Topics: one line, placed after the operator line, for example `- **be the machine's Conductor** (started by `rk conductor`: give each plan its own workspace and operator, subscribe to plan-done, keep the note) → `rk skill conductor``. Re-sync. The core bundle stays within its 150 lines (122 today). `TestSkillCoreIndexesEveryTopic` requires this line.
- `internal/mcp/policy.go`: `skillTopicIDs` gains `"conductor"` in sorted position (after `"code"`). `TestSkillTopicEnumMatchesTopics` pins the mirror. No other MCP change: `skill_topic`'s description is unchanged, and the launcher still has no MCP row (M3 settled that).

### 4. Tests (`app/backend/cmd/rk/skill_test.go`)

- Add `conductor` rows to `TestSkillTopicsPrintByteIdentical`, `TestSkillTopicsMatchCanonical` and `TestSkillTopicsWithinLineBudget`.
- `TestSkillUnknownTopicFailsFast`: the expected topic list string gains `conductor`.
- `TestSkillTopicCommandsResolve`: add `"conductor"` to its topic list, so every `rk …` command and flag in the page's fenced blocks must resolve against `rootCmd`. This is the drift guard for the page: a renamed flag in cron, operator request or mux fails the build. (`tmux -L … kill-server` and `git -C …` are not `rk` invocations and are not checked.)
- A content test in the style of `TestOperatorTopicWorktreeCommands`, `TestConductorTopicRules`, pinning the load-bearing strings so a later edit cannot silently drop them: the subscription flags (`--wake-on plan-done`, `--role conductor`, `--target-server rk-daemon`, `--if-absent respawn --respawn rk --respawn conductor`, `--fresh-after 1h`), `rk operator request conductor-plan`, `rk context save --name conductor`, `rk context load conductor`, `--title Conductor`, `tmux -L <workspace> kill-server`, and the subscribe-before-hand-over rule. Assert also that the page contains no `--every`, `--backoff`, `--idle-every` or `--cron` (no repeating entries) and no `rk mux send` (no typing into operators' panes).
- `cmd/rk/mcp_test.go`: the `skill_topic` enum test already compares against `skillTopicNames()`; nothing to add beyond the mirror. If a test lists the enum literally, update it.

Run tests through `just` only (`just test-backend`, `just lint`); see the memory note on the shared box's backend test duration.

### 5. Docs that ship with the code

- `README.md`, the `rk conductor` row M3 added: say that the Conductor follows `rk skill conductor`. One clause.
- `docs/specs/mcp.md` lists no topic names; no change unless a literal list of topics is found.
- Check `docs/site/` for any other list of topic pages (`git grep -n "skill restore"` found only the core bundle).

### 6. Evidence

The constitution requires Before/After CLI transcripts because `rk skill` output changes (new topic, `topics`, the `--help` Topics line, the unknown-topic error). The plan asks for "the end-to-end run from § Goal on the throwaway rig, as a `just demo` recording".

`app/backend/tests/demo/conductor-skill.demo`, run with `just demo conductor-skill --before`:

1. `rk skill topics`; `rk skill conductor | head -n 20` (Before: `unknown topic "conductor"`, exit 2).
2. **The page's commands walked on the rig**, with stand-ins for the agents, modelled on `conductor.demo`, `conductor-plan.demo` and `cron-fresh-after.demo`:
   - start the rig daemon;
   - a Conductor stand-in on `rk-daemon`: a window in `_rk-conductor` marked `@rk_win_role conductor` with the paste-echo fixture from `conductor-plan.demo` and an `idle` agent state, so a delivery is visible;
   - a git repo with a plan file `26-12-07-demo-plan.md` (slug `demo-plan`);
   - the § Start an execution block verbatim: `rk mux new demo-plan`, `rk operator -L demo-plan --dir <repo> --json` (stub agent; background it as `conductor.demo` does if the kickoff outlasts the per-line timeout), the subscription `rk cron add … -L demo-plan --once --wake-on plan-done --group demo-plan --role conductor --target-server rk-daemon --if-absent respawn --respawn rk --respawn conductor --fresh-after 1h`, `rk operator request conductor-plan -L demo-plan --text <abs plan>`;
   - `rk cron list -L demo-plan`;
   - **plan-done**: the operator, its workers and GitHub do not exist on the rig, so the completion is published the way autopilot publishes it: one `plan-done` line appended to the workspace's events file (`$XDG_STATE_HOME/hexokit/cron/demo-plan.events`, the `cron.Event` JSON shape, group `demo-plan`). Say so in a comment line;
   - `rk cron tick`, then `rk mux capture` of the Conductor stand-in: the wake text and the `[rk event] plan-done server=demo-plan group=demo-plan …` line arrived with no polling; `rk cron list -L demo-plan` shows the subscription consumed;
   - `tmux -L demo-plan kill-server` (the retire command), `rk daemon stop`.
3. The PR body states plainly that the rig has no real agents: the transcript proves the page's commands compose and deliver, and the Go drift guard proves they resolve; it does not show an LLM following the page. That part (a real Conductor, operator and workers running a plan to plan-done) cannot run on the throwaway rig, and the constitution forbids verifying against the live daemon or the user's tmux server. This is incomplete-evidence disclosure under the pr-evidence standard.

No Playwright: nothing in the web UI changes.

## Settled at intake

**1. One workspace per plan, or reuse when the user says so. — One new workspace per plan; reuse only an existing workspace the user names.**

- This is the plan's lean ("the Conductor creates a new workspace for each plan") and fits the binding unit ("an execution: one plan with its operator, in its own workspace"). A workspace per plan keeps one operator, one autopilot state and one plan-done subscription per execution, so retiring one execution never touches another.
- The workspace is named after the plan's slug, which is also the autopilot group, so the user, the operator, the subscription and the board (M7) all see one name. A slug from a plan file name is a valid server name (letters, digits, `-`, `_`).
- Reuse is allowed when the user names a workspace. It still works mechanically: the operator is a per-server singleton that `rk operator -L` finds, and plan-done is per group, so two plans in one workspace keep separate subscriptions. A reused workspace is recorded `created: no` and the Conductor never retires it, because it was the user's before the plan.
- A name clash (a live server already called `<slug>`) is not resolved by guessing a suffix: the Conductor asks the user whether to reuse it or pick another name. It may be the same plan started by hand.

### Changes to the proposed design

| Proposal in the plan | This intake | Why |
|---|---|---|
| Start an execution: `rk mux new`, `rk operator`, then the M4 request. Subscribe listed after | Subscribe **before** the hand-over; on a failed hand-over remove the subscription | A plan-done subscription sees only events at or after its creation (`rk skill cron`). Subscribing first cannot miss the event; the clean-up keeps a failed start from leaving a dangling entry |
| Subscribe: `--group <g>` | `<g>` is always the plan file's slug, and the workspace takes the same name | M4's rendered prompt makes the operator queue a Conductor's plan under that slug; the subscription must match it exactly |
| `rk operator -L <ws> --dir <repo>` (repo unspecified) | Default repo: the git root of the plan file, unless the user names one | The Conductor's own working directory is not a repository (M3). The plan file lives in the repo it is executed in, as plans in this toolkit do |
| Subscribe with "M5's option" | `--fresh-after 1h` on every Conductor wake entry, with `--respawn rk --respawn conductor` | M5 settled `1h` as the value matching Claude Code's prompt-cache lifetime and made the option require a role target and a respawn argv; `rk conductor` is that argv |
| Timers (named in the decisions, not in M6's content list) | A § Timers paragraph: one-shot `--in`/`--at` on `rk-daemon`, only when the user asks for a time | "First events: plan finished and a timer exist" is a binding decision; the page must say how to use the second |
| Retire: "confirm with the user" | Plus: only workspaces with `created: yes`, only when no agent there is `active` or `waiting`; the command is `tmux -L <ws> kill-server` | There is no rk verb that kills a server. `rk skill mux` names `tmux -L <name> kill-server` as the sanctioned form. The extra checks keep the Conductor from destroying the user's own workspace or running work |
| Tell the user: "`rk notify`, once per fact" | The note keeps a "Told the user" list that is checked before each notify | `rk notify` dedupes only inside operator runs; a restarted Conductor would otherwise repeat every notice |
| (not stated) | The Conductor never types into an operator's or worker's pane and never uses `user-message`; `conductor-plan` is its only lane in | The design record's rule that a message from another agent never grants authority; `user-message` would speak as the user |

Confirmed without change: the page location and sync, the role (place and manage, never execute, never merge), derive-then-load on waking, `rk context save --name conductor` before going idle, `rk notify` to tell the user, destructive retirement under confirmation.

### Not in this change

- Any change to `rk conductor`, cron, `rk operator request`, autopilot or the operator topic. If writing the page exposes a gap in one of them, it is recorded as an open question, not fixed here.
- An `rk` verb that kills a workspace. The page uses `tmux -L <ws> kill-server`.
- A `/conductor` pointer from `rk agent setup` and an MCP row for the launcher (both settled "no" at M3).
- The boards (M7), anything between machines, the 100k-token backstop, the "something needs you" event.
- A real-agent end-to-end run (§ 6, point 3).

## Affected Memory

- `run-kit/conductor`: (modify) The Conductor's skill topic: what `rk skill conductor` instructs (role and limits, the four wake reasons and derive-then-load, the start sequence with subscribe-before-hand-over, the slug as workspace and group, timers, the note template and "save the whole note", notify once per fact, retirement rules), the one-workspace-per-plan decision with its reuse rule; drop the line saying the kickoff gets an unknown-topic error
- `run-kit/toolkit-standards`: (modify) The embedded skill bundle gains the `conductor` topic: synced, drift-guarded, within the 150-line budget with no exemption, command-resolution guarded
- `run-kit/mcp`: (modify) `skill_topic`'s closed enum gains `conductor`

## Impact

- **New:** `docs/site/skill/conductor.md`, `app/backend/cmd/rk/skill/conductor.md` (synced copy), `app/backend/tests/demo/conductor-skill.demo`.
- **Modified:** `app/backend/cmd/rk/skill.go`, `app/backend/cmd/rk/skill_test.go`, `scripts/sync-skill.sh`, `docs/site/skill.md` and its synced copy, `app/backend/internal/mcp/policy.go`, `README.md` (one clause), possibly `app/backend/cmd/rk/mcp_test.go`.
- **Not touched:** every command's behaviour. The only CLI output that changes is `rk skill` (new topic, `topics`, `--help` Topics line, the unknown-topic error) and the MCP `skill_topic` enum.
- **Constitution:** IV (no new route, page or setting), § Toolkit Standards (the `skill` standard governs the page), § PR Evidence (CLI transcript Before/After; the incomplete-evidence disclosure in § 6).
- **Other steps:** M3's kickoff starts working. M7 is unaffected.

## Open Questions

None blocking. Two the reviewer may want to change, both cheap now:

- Whether a workspace should be created with `rk mux new --ephemeral`. This intake says no: an execution can run for days and should be restorable after a reboot like any workspace, and `--ephemeral` also opts it into `rk mux reap --ephemeral`'s bulk kill.
- Whether retirement should get an rk verb (one that records an audited kill, as the dashboard's server kill does) instead of `tmux -L <ws> kill-server`. Left for a later change.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Scope is M6 only: a skill topic, its registration, the core-bundle index line, the MCP enum mirror, tests and the demo. No command changes | The request says "implement only the M6 section"; M6's section is the topic page | S:95 R:85 A:95 D:95 |
| 2 | Certain | The page is `docs/site/skill/conductor.md`, synced to the embedded copy by `scripts/sync-skill.sh`, registered in `skillTopics` | The plan names the path and mechanism; it is how every topic ships | S:95 R:90 A:95 D:95 |
| 3 | Certain | Role: place and manage executions; never execute plan steps, never merge; woken by events and messages, never a loop | Binding decisions table and M6's content list | S:95 R:80 A:95 D:95 |
| 4 | Certain | On waking: derive first (`rk mux inventory --json`, autopilot status per workspace, cron list), then `rk context load conductor` | M6's content list, confirmed; live state wins over the note | S:90 R:85 A:90 D:90 |
| 5 | Confident | Settle point: one new workspace per plan; reuse only a workspace the user names, recorded `created: no` and never retired; a name clash is asked, not suffixed | The plan's stated lean and the binding unit; reuse works mechanically because operators are per-server singletons and plan-done is per group | S:70 R:85 A:75 D:65 |
| 6 | Confident | The plan file's slug (name without date prefix and extension) is both the workspace name and the autopilot group | M4 makes the operator queue a Conductor's plan under that slug, so the subscription must use it; one name for user, operator and board | S:65 R:85 A:80 D:70 |
| 7 | Confident | Subscribe before the hand-over; remove the subscription if the hand-over fails | A plan-done subscription sees only events at or after its creation; this order cannot miss the event | S:55 R:90 A:80 D:70 |
| 8 | Certain | Subscription: `-L <slug> --once --wake-on plan-done --group <slug> --role conductor --target-server rk-daemon --if-absent respawn --respawn rk --respawn conductor --fresh-after 1h` | M6's content list with M1/M5's settled names; M5 settled `1h` and the respawn requirement; `rk cron add --help` shows this exact example | S:90 R:85 A:90 D:90 |
| 9 | Confident | Default repo for `rk operator --dir` is the plan file's git root unless the user names one; `--mode` only when the user stated one | The Conductor's working directory is not a repo (M3); M4 leaves the mode to the operator's default when unstated | S:55 R:85 A:75 D:65 |
| 10 | Confident | Timers: one-shot `--in`/`--at` on `rk-daemon` with role conductor, respawn and `--fresh-after 1h`, only when the user asks for a time; never repeating entries | "Plan finished and a timer" are the binding first events; "never a polling loop" rules out repeating entries | S:60 R:85 A:80 D:70 |
| 11 | Confident | The note is saved whole at the end of every turn that changed anything, in a fixed template (Executions table, Lined up, Waiting on the user, Told the user, Standing instructions) | `rk context load` returns only the newest save; M5 can restart the Conductor at any idle point | S:65 R:90 A:80 D:65 |
| 12 | Confident | `rk notify … --title Conductor` once per fact, deduped through the note's "Told the user" list | `rk notify` dedupes only inside operator runs; a restart would repeat notices otherwise | S:60 R:90 A:80 D:70 |
| 13 | Confident | Retire: only `created: yes` workspaces, after the user confirms, with no `active`/`waiting` agent; command `tmux -L <ws> kill-server` | No rk verb kills a server; `rk skill mux` sanctions this form; the plan requires confirmation | S:60 R:70 A:70 D:60 |
| 14 | Confident | The Conductor never types into operator or worker panes and never uses `user-message`; `conductor-plan` is its only lane in; changes inside an execution go to the user and that operator | Design record: another agent's message never grants authority; `user-message` speaks as the user | S:60 R:85 A:80 D:70 |
| 15 | Confident | The page stays within the 150-line topic budget with no exemption | The `skill` standard's budget; the operator's exemption is argued for one session's operating manual and the Conductor page is meant to be short | S:55 R:85 A:70 D:60 |
| 16 | Certain | `TestSkillTopicCommandsResolve` covers the new page, plus a content test pinning the load-bearing strings and forbidding repeating schedules and `rk mux send` | The repo's existing drift-guard pattern for topic pages | S:80 R:90 A:90 D:85 |
| 17 | Certain | The MCP `skill_topic` enum gains `conductor`; no other MCP change | `TestSkillTopicEnumMatchesTopics` requires the mirror; M3 settled no launcher row | S:90 R:90 A:95 D:90 |
| 18 | Confident | Evidence: a `just demo conductor-skill --before` CLI transcript that shows the new topic and walks the page's commands on the rig with stand-in agents and a published plan-done event; the PR discloses that no real agent ran the page | Constitution requires CLI transcripts for `rk skill` output; real agents and GitHub are not on the rig and live verification is forbidden | S:50 R:80 A:70 D:55 |
| 19 | Confident | Workspaces are not created `--ephemeral` | An execution may run for days and should be restorable; `--ephemeral` also exposes it to `rk mux reap --ephemeral` | S:45 R:85 A:65 D:60 |

19 assumptions (7 certain, 12 confident, 0 tentative, 0 unresolved).
