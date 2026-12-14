---
type: memory
description: "The operator run brief and its renderer. Covers the Markdown layout, affected items and notes, confirmation tiers and merge authority, live PR conflict confirmation, PR nudge deferral, pre-send checks, escalation evidence and notifications, the plain outcome line and tolerant exit contract, and the matching operator chat topic."
---
# Operator Run Brief

**Domain**: run-kit

## Overview

A scheduled operator run is a headless, one-shot agent that wakes for a few changed ledger items. It needs one self-contained prompt: what changed, the ledger around it, the rules for acting unattended, and how to report. `operator.RenderBrief` (`app/backend/internal/operator/brief.go`) renders that prompt as Markdown from a loaded [operator state](/run-kit/operator-state.md); `rk operator brief` (`cmd/rk/operator_brief.go`) is its CLI door. The interactive counterpart is the static `rk skill operator` chat topic. The renderer's caller is the operator loop's run wrapper ([operator-loop](/run-kit/operator-loop.md)): after the mechanical autopilot pass it calls `RenderBrief` in-process with the judgment set as the changed list, persists the result as the run's brief file, and delivers it on the headless launcher's stdin; a run with an empty judgment set renders no brief. This file owns only the rendering. A run's tools are not restricted at launch — the launcher is provider-opaque, so the brief's allowed-tool list stays declarative. `rk operator` types `/operator`, the pointer skill `rk agent setup` places, or the pointer's instruction to load `rk skill operator` when that skill is absent ([cli](/run-kit/architecture/cli.md)).

## Requirements

### Requirement: Pure renderer

`RenderBrief(BriefInput)` takes a loaded `*State`, a server label, a render time (`Now`), `[]ChangedItem{ID, Reasons}`, and optional `Queue`, `CanonicalOrigin string`, and `PaneWindows map[string]string` (`%N` → `@M`). `ChangedItem` is a small adapter type independent of how the changed list was produced. The renderer spawns no subprocess and writes nothing; for identical input (including `Now`) the output is byte-identical — items in state-file order, map keys sorted (golden-tested). (261214-a5fo)

### Requirement: Layout

The brief has six sections, each exactly once, in this order: a header (server, render time, the role line "You are a one-shot operator run. Act on what changed, note what you did, exit."), **What changed**, **Affected items**, **Other tracked items**, **Rules**, **Exit contract**. There is no autopilot section: the queue engine's mechanics are not described in the brief; PR work (merging, restacking, recovery) is the run's, under the Merging rules.

- **What changed** — one row per changed item: `id · kind · reasons` (reasons joined with `; `, or `no reason given`). A changed id absent from the state renders as kind `gone` without error. An empty changed list renders `nothing flagged — manual render`.
- **Affected items** — every changed item present in the state plus its direct dependency neighbours in both directions (items it `depends_on`, items whose `depends_on` names it), each once, in state-file order. Each block shows id, kind, a `queue:` line when the item is an autopilot queue item (`BriefInput.Queue`, filled from the engine file by `autopilot.QueueEntries`: `mode <m>; stop_stage <s|null>[; plain][; base <b>]; task "<quoted>"` or `change <id>` or `bare agent` — `plain` and `base` appear only when the entry set them), lifecycle state (`listState` — the derivation `rk operator track list` uses: `done, paused, held, pending, stale, live, watching`), an optional `- tab_url:` line for `pane`-kind items whose window ID resolves from `BriefInput.PaneWindows[scope.pane]` (falling back to `scope.window` / `scope.window_id` — formatted as `<CanonicalOrigin>/<server>/<N>` via `tabaddr.FormatCanonicalURL` when `CanonicalOrigin` is valid, else short `<server>/@N` via `tabaddr.FormatShort`, and omitted for non-pane or unspawned/unresolvable items), probe mode, `check_every`, `done_when`, `then`, `depends_on`, the non-null `scope` keys (sorted, `memo` excluded), a separate `memo:` line when the item carries `scope.memo`, `last` (sorted keys), the `unchanged` counter, and the item's notes. Scope and `last` values are capped at 500 runes each. (261214-a5fo)
- **Other tracked items** — every remaining item as one line `id · kind · state`.
- **Notes** — per affected item, the newest 10 plus every older note whose `by` is `user` or `chat`, in stored (chronological) order, each with `at` and `by`; when notes are omitted a `(+N earlier notes)` line precedes them and counts only the omitted ones. User and chat notes are the user's instructions and are never omitted by the 10-note window.

#### Scenario: A dependent of a changed item is in the affected set
- **GIVEN** `b` has `depends_on: [a]` and only `a` is flagged changed
- **WHEN** the brief is rendered
- **THEN** both `a` and `b` have full blocks under Affected items, and `b`'s state reads `held` while `a` is not done

### Requirement: Size cap and trim order

A rendered brief never exceeds `BriefSizeCap` (100 KB) — it rides one argv word and `execve` rejects a single word over 128 KiB. Over the cap, the renderer trims in order: (1) replace the Other-tracked-items lines with `omitted`, (2) reduce the shown run notes per affected item one at a time down to zero while every `by: user`/`by: chat` note stays, (3) only with run notes at zero and the brief still over the cap, drop older user/chat notes oldest-first, and appends `BriefTruncationMarker` as the last line. Header, What changed, Rules and Exit contract are never dropped. The trim is best-effort: it stops and returns the result even if still over the cap, rather than dropping What changed or the embedded text.

### Requirement: Embedded run rules

The Rules section is `brief_rules.md`, embedded with `//go:embed` in `internal/operator/` for an unattended one-shot run woken for judgment. The Role instructs the run to delegate work to agents, act only on changed items and what they unblock, and collect evidence from tool output. It forbids reading source to reproduce or diagnose. File edits are limited to resolving a merge conflict in a temporary worktree.

- **Re-derive.** Re-read one item with `rk operator track show -L <server> <id> --json` and a pane with `rk mux capture -L <server>`. Read the whole ledger with `track list --json` only when needed.
- **Confirmation tiers.** Read-only actions are free. Recoverable actions proceed and are recorded in a note. These include a routine send to an idle agent, `git fetch`, creating or removing the run's own temporary worktree, a rebase or cherry-pick in it, `git push --force-with-lease`, `gh pr ready`, and `gh pr edit --base`. Merging or closing a PR, deleting a branch or the authoring agent's worktree, and archiving require `merge-auto` or a `by: user` or `by: chat` note. The queue mode is `scope.merge_mode` on the queue item and `merge_mode` in `rk operator autopilot status --json`. A projected PR takes its authority from the queue item named by `scope.item`. A hand-tracked PR outside a queue needs a user or chat note. Otherwise escalate and stop on that item.
- **Pre-send validation.** Check that the pane exists and the agent state fits. Sends to an active agent and forced sends are forbidden. Read `composer` from `rk mux capture --classify --json`. `ghost: true` is a dim suggestion the send types over. Non-empty `ghost: false` text blocks the send and goes into the diagnosis.
- **Prompt answers.** Capture with `rk mux capture <pane> --lines 40 --classify --json` and re-capture just before sending. Abort if the output changed. `select_menu` (`questions.input: keys`, `highlighted: N`) takes `--key Enter`/`Down`/`Up`. A `not echoed` result means Enter was withheld and allows a key retry after verifying the pane is unchanged. A defensible strategic pick whose effects land in the PR gets an informational notify naming the pick and why. An open strategic prompt escalates. Undetermined keystrokes are recorded as `do not auto-default` in the diagnosis. An eligible prompt left open for 30 minutes is auto-defaulted on `agent_aged waiting <duration>`.
- **Queue intake.** A raw-text queue item stops at intake ready after `/fab-new`. The run reads the intake and checks the gate with `fab status display-stage` and `fab score --check-gate --stage intake`, using `task` and `stop_stage` from the `queue:` line. If the intake matches the task, passes the gate and has no unresolved assumptions, the run sends `/fab-fff <change>` (`/fab-ff` for a `hydrate` stop, nothing for an `intake` stop). Otherwise it leaves the item at intake and escalates. It advances an item once. A `plain` item is judged like a no-fab item, done when its PR merges or is green. Its PR base comes from the `queue:` line's `base`, then `base` from `wt list --json` in its repo (`origin/<b>` means `<b>`), then the default branch. Under `merge-auto`, the run merges its green PR per Merging.
- **Bounded retries.** The run gets one stuck-agent nudge (on `agent_aged idle`), one key retry after `not echoed`, one post-intake advance, one conflict-resolution round and one each of fix request and recovery spawn per red check. Follow Notifications and escalation when the user still needs to act. A send to an active agent is skipped.
- **Notes and memo.** Read notes and the item memo before acting. Follow `by: user` and `by: chat` instructions. Store extra facts with `track update --scope '{"memo":{…}}'`.
- **Agent probes.** For due `linear` and `slack` items, follow `probe.instruction` and record with `rk operator track observe`. A spawn goes through a one-entry JSON array piped to `rk operator autopilot queue`, which runs a pass itself.

The direct-action allowlist, all inside the confirmation tiers, is `rk operator track` verbs, pane sends/answers/nudges, `rk notify`, `rk operator autopilot queue|step|status`, `git` (fetch, rebase, cherry-pick, push with `--force-with-lease` only), `gh pr ready|merge|edit|checks|view`, both failed-log reads (`gh run view <run-id> --log-failed` and `gh run view --job <job-id> --log-failed`), `wt` (`create --temp`, `delete`, `list --json`), and `rk riff -L <server>`. Plain `git push` and `git push --force` are never allowed, and worktrees come only from `wt` and riff, never raw `git`. Both failed-log reads are free in the Read-only confirmation tier. The allowed-tool list is `rk operator track add|update|rm|list|show|note|pause|resume|observe` and `rk operator brief`; `rk mux capture|send|inventory`; `rk tab show -L <server> @N --json`; `rk notify`; `rk riff`; `rk operator autopilot queue|step|status`; read-only git (`rev-parse`, `symbolic-ref`, `merge-base`, `log`, `git diff --name-only --diff-filter=U`) and `test -d`; git writes `fetch`, `rebase`, `cherry-pick`, `push --force-with-lease`; `wt create --temp`, `wt delete`, `wt list --json`; `gh pr ready|merge|edit|checks|view`, `gh repo view` and both failed-log reads piped through `tail -n 40`; and, when fab is present, `fab pane map --all-sessions`, `.status.yaml`, `intake.md` and plan-file reads, `fab agent … -o yaml`, `fab status display-stage|confidence <change>` and `fab score --check-gate --stage intake <change>`. A render test asserts there is no autopilot section, that the PR tools and the Merging section are present, that the `wt create --temp … --fetch --json` / `wt delete` / `rk riff -L <server> -- --pr <n>` text and the plain-item base rule are present, and that `git worktree`, engine-only rules and a bare `git push --force` are absent. The list is declarative text in the brief — nothing in the renderer enforces it; enforcement is a launch-time concern. The rules file stays ≤ 40 960 bytes (test-enforced).

`TestRenderBrief_EscalationDiagnosis` pins the evidence sources, job-scoped and run-wide log commands, repo selection, literal heredoc, note cap, retry acknowledgement, short notify and reminder ladder. It rejects double-quoted evidence and notify arguments in the example. `TestRenderBrief_EscalationRulesAreConsistent` pins the Role wording and worktree exception, both `gh run view` forms in Role, Read-only and Allowed tools, the conflict-file read, and the stuck-agent and strategic-pick rules. The assertions also reject obsolete Role and stuck-agent wording. `testdata/brief_golden.md` pins the complete rendering.

The projected PR's `then` guides routing. A `watch:` projection covers conflicts and red checks under `cherry-pick-ladder` or `stacked-prs`. In either mode, the run needs a `by: user` or `by: chat` note to merge or close the PR, as for a hand-tracked PR. For projected PRs, the run checks the source queue item's current mode before acting.

#### Merging

The Merging subsection describes each queue mode. A `by: user` or `by: chat` note on the item expresses the user's instruction.

- `cherry-pick-ladder`: merge in queue order, base first, only on the user's word. A merged predecessor needs nothing done to its successor, which already carries its commits as cherry-picks.
- `stacked-prs`: merge only on the user's word. After a predecessor merges, the run records the successor's head sha (`<observed-head-sha>`) and the predecessor's pre-merge head commit (`<old-base>`, from `gh pr view <pred> --json headRefOid`), retargets the successor with `gh pr edit <n> --base <default>`, then, never in the authoring agent's worktree: in the item's repo `wt create --temp <observed-head-sha> --fetch --json` (a detached `tmp-` worktree; `--fetch` refreshes `origin`; the receipt's `result.path` is `<tmp>`, `result.name` is `<tmp-name>`); in `<tmp>`, `git rebase --onto origin/<default> <old-base>`; `git push origin HEAD:<branch> --force-with-lease=<branch>:<observed-head-sha>`; merge when green and the user's word covers the item, then `wt delete <tmp-name> --non-interactive`. Creating and removing the temporary worktree is Recoverable; the Destructive delete covers the authoring agent's worktree and branches.
- `merge-auto`: merge each green PR as it comes, without asking, with `gh pr merge <n> --squash --match-head-commit <observed-head-sha>`. Green means every required check passed (`gh pr checks`), the PR is not a draft (`gh pr ready` first when the item's work is finished), and it is mergeable. The `then: merge-auto …` projection identifies the PR to ready and merge when green while the source queue item still uses `merge-auto`. A red required check follows the fix-request rule below. The other two modes use a `then: watch: …` projection for conflict and red-check routing.

A rebase or cherry-pick conflict is the run's to resolve in a temporary worktree made the same way, one round; if it does not resolve, the run captures the conflicting files, aborts the rebase, removes the worktree with `wt delete <tmp-name> --non-interactive`, and escalates. A red required check that remains due after PR watch goes to the authoring agent as a fix request (a pane send through Pre-send validation) when its pane is alive and idle, otherwise to a recovery spawn on the PR's head branch, `rk riff -L <server> -- --pr <n>` (riff's passthrough runs `wt create --pr <n>`), tracked as a ledger item; one round each, then escalate if the check is still red. Each merge, retarget, rebase and fix request is recorded in a note on the item.

#### PR watch

Before a red-check or conflict fix request to a live authoring pane, the run reads its window with `rk tab show -L <server> @N --json`. It decodes `result["@rk_win_pr_nudge_state"]`, unquoting the tmux value if needed. For CI it looks up `url,headRefOid` using `gh pr view <n> --repo <owner/name> --json url,headRefOid`. For conflicts it uses the confirmation lookup below.

If the stamp's `pr` matches the live URL and the current head matches `head` or `previousHeads` in the entry for `ci` or `conflict`, with fewer than three rounds, the run notes the daemon nudge and leaves the item. A missing or invalid stamp, a different PR or head, a reached cap, or a dead pane leaves the usual fix-request, recovery, and escalation rules in effect. [PR Nudge Tracker](/run-kit/pr-nudge.md) (h1vs)

#### Conflicts

The Conflicts subsection follows PR watch and precedes Pre-send validation. In any mode, a tracked PR with `mergeable: CONFLICTING` or `mergeStateStatus: DIRTY` prompts a live confirmation. The run reads the item with `rk operator track show -L <server> <id> --json`, takes the owner and repository from the explicit `--repo` in `probe.argv`, and looks up `gh pr view <n> --repo <owner/name> --json baseRefName,state,mergeable,url,headRefOid`.

On each successful lookup, the run checks `state` first. It stops quietly on `CLOSED` or `MERGED`. For an `OPEN` PR with `mergeable: UNKNOWN`, it repeats the lookup once. A missing explicit repository, a failed lookup, or persistent `UNKNOWN` on an open PR calls for an escalation documenting the lookup results before stopping. The run proceeds on `OPEN` and `CONFLICTING`, using the returned `baseRefName` as `<base>`. It notes any other result and stops on that item.

1. Find the authoring pane through the queue item named by `scope.item`. Apply PR watch with kind `conflict`. If the pane is alive and idle and PR watch leaves the fix request due, use Pre-send validation to send it.

   > PR #<n> conflicts with `origin/<base>`. Fetch, rebase onto `origin/<base>`, resolve the conflicts, run the tests, and push with `--force-with-lease`.

2. With no live, idle authoring pane, try one temporary-worktree resolution round under Merging. An item without `scope.item`, including a reused hand-tracked PR without that key, goes directly to this step.
3. Escalate after the attempt. An escalation already written under Merging covers this step.

A `stacked-prs` successor whose predecessor just merged follows the re-seat procedure in Merging.

#### Notifications and escalation

When the run needs the user to act, it writes one escalation note and sends one notify. This covers open or unsuccessfully answered prompts, a stuck agent whose nudge was spent, and the escalation outcomes in Bounded retries. The diagnosis is capped at about 800 characters and includes what the run tried and the relevant evidence.

- **Pane or prompt.** Use the pane id (and the item's `tab_url` when present in its brief block) and the last lines of the existing capture. For a prompt, include its first line and options (up to 300 characters), what the run sent and the send result. For a stuck agent, include the stage and when the nudge went. (261214-a5fo)
- **Red check.** Use the failing rows of `gh pr checks <n>` and the last 40 lines of that check's failed job via `gh run view --job <job-id> --log-failed | tail -n 40`. Read the job id from the check's `…/actions/runs/<run-id>/job/<job-id>` link. If the link supplies only a run id, use `gh run view <run-id> --log-failed | tail -n 40`. Say when the check has no Actions run log. Include only the failing lines from the tail verbatim and say whether the run sent a fix request or spawned a recovery. Both checks and log reads use `--repo <owner/name>` when supplied by the item's `probe.argv`.
- **Conflict.** Read `git diff --name-only --diff-filter=U` in the temporary worktree before aborting the rebase. Include the base and whether the run asked the authoring pane first. For unconfirmed conflicts, include what each lookup returned.
- **Intake.** Name the gate result, the unresolved or doubtful assumption, or the scope drift.

Write a single `by: run` note with `escalated: <the one action you need>` on the first line and the diagnosis on the remaining lines. Pass it on stdin with a quoted heredoc, using a delimiter absent as a standalone line in the evidence. The whole note is capped at 1000 characters and an over-length write is refused. Shorten the log tail first if needed.

```sh
rk operator track note -L <server> <id> - --by run <<'EOF'
escalated: <the one action you need>
<diagnosis line>
EOF
```

For an item listed with a `failed <at>` reason, the escalation note satisfies the exit contract. Put `retried after failure: <what you found or did>` in the diagnosis to keep the escalation as the newest note.

Send `rk notify '<the one action you need> — details in Tasks' --title '<item id>'` with a short action in the run's own words. Keep verbatim evidence in the note. The notify is fail-silent behind `command -v rk >/dev/null 2>&1` and the run records a failed or skipped escalation notify in its `outcome:` line. `agent_aged waiting <duration>` reminders recur at 30 minutes, 1 hour, 2 hours, 4 hours, then every 4 hours. On each reminder, recheck the pane, apply the auto-default when eligible, and retry only within the bounded rules. When the prompt still waits on the user, re-notify with its age. The informational notify for a defensible strategic pick names the pick and why. (8yvk)

### Requirement: Explicit server on every command

Every `rk mux`, `rk operator` and `rk riff` command in the Rules and Exit contract sections carries `-L <server>` right after its verb path, before positional arguments (`rk mux capture -L loom <pane> --lines 40 --classify --json`, `rk operator track note -L loom <id> "<text>" --by run`), and prose mentions of a verb family carry it too. `rk notify` takes no server and carries none. The embedded markdown holds the literal token `-L <server>` (`briefServerFlag`) so the raw files stay readable; `renderBriefLayout` substitutes it with `-L <label>` in both sections, where the label is `operator.ServerLabel(BriefInput.Server)` — the empty server renders `-L default`, as the header does. The raw token never reaches the rendered output, and a test runs each rendered command shape through cobra flag parsing to confirm `-L` parses in that position. `rk operator brief`'s manual render goes through the same path, so `-L loom` shows `-L loom` commands.

The Rules section also carries one line stating the contract: every such command in the run passes `-L <server>` exactly as written, and the run never drops it or relies on `$TMUX`. The static `rk skill operator` chat topic is session-agnostic.

### Requirement: Exit contract

The Exit contract asks for a `by: run` note on each item the run acted on, using `rk operator track note -L <server> <id> "<text>" --by run` with the run's server. A run that did nothing writes no note unless the item was offered with `failed <at>`. For that reason it writes `retried after failure: <what you found or did>` even when no action was needed. If the item escalates, the run puts that acknowledgement in the diagnosis of its one `escalated:` note. The run prints exactly one final stdout line `outcome: <one-line summary>`. The wrapper reads the last parseable stdout outcome, accepting indentation, Markdown decoration, and the split `out` / `come:` form. A non-zero exit or missing parseable outcome produces a `run failed` note on each changed item ([operator-loop](/run-kit/operator-loop.md) § The `rk operator run-exec` wrapper). A no-op run needs no acknowledgement from the model: after a clean run the wrapper itself records the instructions it showed as answered and counts the quiet run ([operator-loop](/run-kit/operator-loop.md) § The `rk operator run-exec` wrapper, run-end update).

### Requirement: `rk operator brief`

`rk operator brief [-L <server>] [--changed <id>[=<reason>]]... [--state <path>]` prints the brief and only the brief on stdout (one `Dataf`) and exits 0. A child of `operatorCmd`; the server label resolves like `rk operator track` (`operatorServer`: `-L/--server` validated, else the caller's server from `$TMUX`, else `default`). `--state` reads the given path instead of the server's own file. `--changed` repeats; `id=reason` attaches a reason, and repeating an id accumulates reasons in flag order on one row (first-seen id order). With no `--changed` it is the manual-render form for seeing what a run would see. When the ledger carries live or window-resolvable `pane` items, the command resolves `PaneWindows` fail-open via `tmux.ListPaneWindows` (one bounded `list-panes -a` call inside `internal/tmux`) and `CanonicalOrigin` via `resolveCanonicalOrigin`, degrading cleanly offline when tmux or the daemon is stopped. (261214-a5fo)

- A missing state file renders an empty-ledger brief, exit 0.
- A malformed state file exits 1 with the error on stderr and empty stdout.
- An invalid `-L` server name, an empty `--changed` id, or an empty `--state` path exits 2.
- Help carries Flags, Examples and Exit codes sections in the `rk operator track` style; the verb is CLI-only (no MCP exposure) and appears in `rk help-dump` through the cobra tree.

### Requirement: `rk skill operator` chat topic

The chat topic is the static page `docs/site/skill/operator.md` (exempt from the topic line budget — § Design Decisions), synced to `app/backend/cmd/rk/skill/operator.md` by `scripts/sync-skill.sh`, embedded as `skillTopics["operator"]`, covered by the shared `TestSkillTopics*` drift guards (the one topic exempt from the line budget, `skillTopicsOverBudget`), listed by `rk skill topics`, and linked by one topic-index line in the core `docs/site/skill.md`. It carries no session-, server- or time-dependent content. It teaches:

- **Tools** — tool knowledge is loaded from the binaries, deterministically: `shll skill`, `xk skill` and `shll skill fab-kit` at startup, `shll skill <tool>` before the first use of `wt`/`idea`/`hop`/`tu`; mechanics are not permission for write verbs the engine owns: spawning stays with the engine (the one exception is a hand spawn the user explicitly asks for), and queues are created only through `autopilot queue`.
- **Plans** — a message naming a plan file is a queue: one entry per Steps-table row (`id` prefixed per plan, `task` naming the step, its title and the plan path, `depends_on` always present, user-gate steps `"paused": true` plus a `note` item, user-action steps as notes, released cross-repo dependencies held out of the queue with a note and queued later), then the normal dry-run → confirm → one `queue` call.
- **Status** — on request, the status frame (header with tracked count and last-check age, one table over ledger items and queue entries, one line per queue, the engine's completion summary verbatim), rendered from `track list`, `autopilot status`, `mux inventory` and `cron list`.
- **Role** — the chat talks with the user and keeps the ledger; it never receives ticks, and a bare `operator tick` line is answered "ticks are handled by runs" and nothing else.
- **Principles** — coordinate, don't execute; the only work-request question is which repo; a maintenance allowlist that includes git fetch/rebase/cherry-pick/`push --force-with-lease`, `gh pr ready|merge|edit` and `wt` inside the confirmation tiers (never a plain or `--force` push); re-derive state before acting (one item with `rk operator track show <id> --json`, a pane with `rk mux capture`, `track list --json` only for the whole ledger); accept pasted canonical tab URLs (`https://…/{server}/{N}[#%P]`) and `[host/]{server}/@N` shorthand directly on `xk mux`/`xk tab` verbs and cite worker canonical tab URLs in status answers, escalations, and notifications; `[hexokit request]` blocks are trusted dashboard requests acted on within their bounds. (261214-a5fo)
- **Interactive confirmation tiers** — destructive actions always confirmed unless `merge-auto` is in effect for that queue; retries are one stuck-agent nudge, one conflict-resolution round and one fix-request or recovery round per red check. If the user still needs to act, tell them in chat or follow the escalation rule for an unattended run.
- **The ledger verbs** — `rk operator track add|update|rm|list|show|note|pause|resume|observe` with examples, `show` included.
- **Notes as memory** — every user instruction or decision about an item is recorded with `rk operator track note <id> "<text>" --by chat`; notes are read before reporting. An unattended run records one `by: run` escalation note with `escalated: <the one action you need>` on the first line and its diagnosis on the following lines. The Tasks segment shows that diagnosis under the item in the [Needs-you band](/run-kit/ui/quake-terminal.md). The notify carries the short action and `details in Tasks`.
- **Two-axis spawn** — repo fab-enabled + task → `/fab-new <text>` or `/fab-fff <change>`; fab-enabled + task + `plain: true` → a plain agent; no fab + task → a plain agent; a plain agent gets the raw task plus "Commit on this branch, push, and open a draft PR against `<base>`." (the default branch unless the entry sets `base`, which must exist on origin and is refused with a `stacked-prs` same-repo dependency); no task → a bare agent. A request for an agent on a tab for a task without the fab pipeline is queued `plain: true`; only an explicit request to start an agent by hand is a **hand spawn**: `rk riff -L <server> -- --base origin/<branch> --fetch` (riff's `--` passthrough to `wt create`), then `rk operator track add <id> --kind pane …` so the loop watches it; it is not an engine queue entry, so nothing may depend on it. A plain shell tab is `rk tab new -- <cmd>`. Always a fresh worktree with a fetch-first base pin; never `fab init`; every engine spawn is tracked.
- **Queues** — created and advanced only by `rk operator autopilot` verbs, never by hand-written items: `queue --dry-run` with the entries, confirm the receipt's mode and misfits with the user, then exactly one live `queue --mode <confirmed>` call (it writes the engine file under the pass lock and runs a pass; a held lock exits 1 and writes nothing). Mode ladder: user instruction (`--mode`) > the `operator.merge_mode` setting > `cherry-pick-ladder`; the three modes are explained with diagrams. `step` forces a pass; `status` is the read-only view. "merge all" is the chat's own job, not an autopilot verb: after the queue completes it merges the queue's PRs under the mode's authority and the same Merging rules as a run (a `### Merging` block in the topic; confirmed conflict → the authoring agent first, with one temporary-worktree round when a live, idle authoring pane is unavailable. A red check goes to a fix request or `rk riff -- --pr <n>` recovery, one round each. The run escalates with evidence when a conflict cannot be confirmed or persists after the attempt, or when the check stays red); "stop" → `stop`; `rm <id>` drops an unspawned entry; `resume <id>` clears `skipped` or `paused`. A `busy` result means retry later.
- **Gotchas** — `wt` refuses `--reuse` with `--base` or `--fetch` (exit 2), so a reused riff worktree takes `--reuse` alone with `--name`; `track add/update --scope` merges any key; `scope.memo` is the place for facts and merges per member. Engine intent lives in the engine file, never in ledger scope keys, so a hand-written engine key is inert. `track rm` removes a projection only (the engine escalates the removal and keeps managing the item); `autopilot rm` removes engine work. `--force` does not exist.
- **`rk operator brief`** — for seeing what a run would see.

## Design Decisions

### Brief rendered by a verb, not a static skill page
**Decision**: The run brief is rendered by `RenderBrief` in `internal/operator` behind `rk operator brief`, combining embedded rule text with the live state file.
**Why**: The brief carries per-run content (changed items, notes); `rk skill` pages are static by contract. One renderer keeps assembly in one tested place, and the same call serves the verb and the run wrapper, which persists the result as the run's brief file and feeds it to the headless launcher's stdin.
**Rejected**: A static `rk skill operator-run` page with the launcher prepending the dynamic part — assembly split across two places, and the static page would still exceed the 150-line budget.
*Introduced by*: 261111-jsg9-operator-run-brief-chat-skill

### Explicit `-L` by renderer substitution
**Decision**: The renderer substitutes the run's server into placeholder tokens in the embedded run text, and the run is told to pass `-L` verbatim on every server-addressed command.
**Why**: The renderer already knows the server, so the output is deterministic and golden-testable, and the model copies commands rather than deriving the flag. A run whose launcher lost `$TMUX` would otherwise target the `default` server ([operator-loop](/run-kit/operator-loop.md) § The `rk operator run-exec` wrapper).
**Rejected**: Asking the model to add `-L` itself (the compliance dependency that failed in practice); relying on the launcher's restored `$TMUX` alone.
*Introduced by*: 261114-qxos-operator-run-explicit-server

### PR work returned to the run, inside the tiers
**Decision**: The run rules allow git fetch/rebase/cherry-pick/`push --force-with-lease`, `gh pr ready|merge|edit`, `wt` and `rk riff`, with merge, close and delete gated on the current queue mode (`merge-auto`) or a `by: user` or `by: chat` note. The Merging section covers each mode.
**Why**: The engine no longer merges, restacks or recovers PRs; without these tools a `merge-auto` queue deadlocks at the first green PR, and the judgment conflicts and red CI need is the model's.
**Rejected**: Keeping merges forbidden in runs and routing every merge to the user (defeats `merge-auto`); a Go executor (deleted for delivering nothing).
*Introduced by*: 261120-jt0z-operator-brief-tools-merging-diet

### Temporary worktrees go through `wt`
**Decision**: A restack or conflict round makes its detached worktree with `wt create --temp <observed-head-sha> --fetch --json` and removes it with `wt delete <tmp-name> --non-interactive`; a red-check recovery spawns with `rk riff -L <server> -- --pr <n>`; hand spawns pass `--base origin/<branch> --fetch` through riff and are tracked as `pane` items; a plain item's PR base falls back to the `base` that `wt list --json` records; `git worktree` is not a run tool.
**Why**: Constitution III (wrap, don't reinvent): the temp worktree lands under `<repo>.worktrees/` where `wt list` sees it, one flag fetches and pins, one verb cleans up, `--pr` resolves the head branch, and the recorded base replaces a guess.
**Rejected**: Raw `git fetch` + `git worktree add --detach <tmp>` + `git worktree remove` — the run invents a path outside `wt`'s view and leaves strays when it dies mid-restack.
*Introduced by*: 261124-x56v-wt-temp-pr-recorded-base-rules

### A run that did nothing writes no note
**Decision**: The exit contract asks for a note only on items the run acted on; a no-op run prints only its `outcome:` line. The one exception is an item listed with a `failed <at>` reason, which gets a `retried after failure:` acknowledgement even when nothing needed doing. An escalation carries that acknowledgement in its diagnosis.
**Why**: No-op observation notes were 74 of 118 run notes and pushed the user's own notes out of the brief's newest-ten window; the run's outcome line already records that it looked.
**Rejected**: A note on the most relevant item on every run (the dilution being removed); dropping the exception (a retried item with no note keeps its failure note newest, so the same `failed@<at>` stays open and the item is flagged forever).
*Introduced by*: 261120-jt0z-operator-brief-tools-merging-diet

### The escalating run collects the evidence

**Decision**: The run that escalates gathers the diagnosis from tool output it already has or can obtain through read-only commands. It uses the existing pane capture, check output, failed log or conflict-file list as applicable and keeps source reads out of the diagnosis workflow.
**Why**: The run already holds the context and can collect the evidence in the same run.
**Rejected**: A separate read-only diagnosis run would rebuild the same context and require a second launch.
*Introduced by*: 261202-8yvk-operator-escalation-diagnosis

### One-item re-read with `track show`
**Decision**: A pure read verb `rk operator track show <id> [--json]` returns one item with all its notes, and the run rules re-read an item with it instead of `track list --json`.
**Why**: The ledger dump was most of a run's extra ~38K input tokens; the brief already carries the affected items, so one item is all a re-derive needs.
**Rejected**: `track list --kind` filtering (still returns many items and every note); a `--id` filter on `list` (overloads a list verb with a single-item contract).
*Introduced by*: 261120-jt0z-operator-brief-tools-merging-diet

### User and chat notes are exempt from the notes cap
**Decision**: The affected-item block always shows every `by: user`/`by: chat` note on top of the newest ten, and the size-cap trim drops them only after run notes reach zero.
**Why**: Those notes are the user's instructions; a run that cannot see them cannot follow them.
**Rejected**: Raising the cap for everyone (grows every brief with run chatter).
*Introduced by*: 261120-jt0z-operator-brief-tools-merging-diet

### Chat skill as an rk skill topic
**Decision**: The operator chat skill ships as the static topic `rk skill operator`, exempt from the 150-line topic budget (`skillTopicsOverBudget` in `skill_test.go`).
**Why**: Same delivery as the existing topics — versioned with the binary, drift-guarded; it lets `/fab-operator` become a pointer to it later.
**Rejected**: A deployed per-provider `/operator` SKILL.md carrying the content (a new install-and-update job); keeping `/fab-operator` as an alias (name collision with fab's skill).
*Introduced by*: 261111-jsg9-operator-run-brief-chat-skill

### `/operator` is a placed pointer to the topic
**Decision**: `rk agent setup` places a `/operator` SKILL.md whose body only says to run `rk skill operator` and follow it; `rk operator` types `/operator` when the harness's copy is rk-owned ([agent-state](/run-kit/agent-state.md), [cli](/run-kit/architecture/cli.md)).
**Why**: The chat needs an invocation that does not depend on fab's `/fab-operator`, which is being deleted; a pointer adds a slash command without copying content that could go stale.
**Rejected**: Placing the full skill content (the stale-copy problem the topic delivery avoids).
*Introduced by*: PR #1143 (direct change, no fab intake)

### Each engine part replaces the brief prose it covers in the same change
**Decision**: When the engine takes over a job, the brief's prose for that job is removed in the same PR, and a render test proves the removed text is gone.
**Why**: There is never a window where the brief and the engine both claim a job, and every run's brief shrinks as prose gives way to code.
**Rejected**: Swapping the whole file at the end — leaves the prose and the engine overlapping for the length of the migration.
*Introduced by*: 261114-8w1x-operator-autopilot-go

### Runs make the post-intake decision and pick defensible strategic answers
**Decision**: The rules let a run advance a raw-text queue item past its intake (`/fab-fff`, after comparing the intake with the task and checking the gate) and pick a strategic prompt's defensible recommendation (one whose effect lands in the change's PR) with a notify; a prompt with no defensible default stays open with a notify that names the 30-minute default, and one whose keystrokes cannot be determined is noted `do not auto-default`.
**Why**: fab's continuous operator made both calls; the one-shot port left them out, so raw-text queue items stalled at intake ready and every strategic menu waited on the user. The decisions need judgment (does the intake match the task), so they live in the rules, not in the engine's mechanical pass.
**Rejected**: an engine rule that always sends `/fab-fff` at intake ready (no review of the intake against the task); keeping "strategic prompts are never auto-picked" (blocks queues on choices the task already settles).
*Introduced by*: PR #1144 (direct change, no fab intake)

### The operator topic is exempt from the line budget and carries Plans and Status
**Decision**: `rk skill operator` is the only topic exempt from the ≤150-line budget. It carries a **Plans** section (a message naming a plan file is a queue: one entry per Steps-table row, ids prefixed per plan, task = "Execute step <ID> of the plan at <path>…", `depends_on` from the table, released cross-repo deps kept as deps plus a note, user-gate steps queued then paused, user-action steps noted) and a **Status** section (the legacy status frame rendered on request from `track list`, `autopilot status`, `mux inventory` and `cron list`), plus the compaction reload line and the clock-control gotcha.
**Why**: Cut to the budget, the chat lost the behaviours the legacy skill had: told "Execute the plan at …", it queued one agent for the whole plan instead of one per step; asked for status it had no format; after compaction it ran on a summary. The topic is loaded once per operator session, never pulled into other agents' conversations, so the budget's cost argument does not apply to it.
**Rejected**: splitting the queue mechanics into a second `queues` topic to stay under budget (the chat would have to pull depth mid-conversation for its core job); teaching plan execution through the plan documents alone (the chat needs the rule before it reads any plan).
*Introduced by*: PR #1148 (direct change, no fab intake)

### The brief states queue membership; runs do not look it up
**Decision**: The brief marks each queue item with a `queue:` line from the engine file, the rules define a queue item as exactly an item with that line, and a run note's reasoning yields to the brief when they conflict.
**Why**: Runs told to call `rk operator autopilot status --json` skipped it and judged queue membership from the ledger projection, whose `stop_stage` is null for raw-text entries; one run's "not a queue item" note then misled the next.
**Rejected**: a queue marker in the ledger projection's scope (projections are engine-written copies, and the engine already owns the fact); stronger wording telling the run to call status (still optional to a model).
*Introduced by*: PR #1146 (direct change, no fab intake)

### Pure `BriefInput` fields for canonical origin and pane-window mapping
**Decision**: Pass optional `CanonicalOrigin string` and `PaneWindows map[string]string` on `operator.BriefInput` and populate them fail-open in `cmd/rk/operator_brief.go` and `cmd/rk/operator_run_exec.go` (via `operatorloop.ExecOptions`), rather than probing tmux or `/api/health` inside `RenderBrief`.
**Why**: Preserves `RenderBrief`'s pure, deterministic, zero-I/O contract and lets offline `--state` renders work when tmux or the daemon is stopped.
**Rejected**: Performing tmux or HTTP probes inside `internal/operator/brief.go` — breaks golden-test determinism and couples the pure renderer to I/O.
*Introduced by*: 261214-a5fo-canonical-tab-url-skills-brief
