# Intake: PR Nudge Tracker

**Change**: 261205-h1vs-pr-nudge-tracker
**Created**: 2026-12-05

## Origin

Conversational, out of a `/fab-discuss` session. The user's opening question:

> What's the best way for an agent to know the status of a PR - for example when CI fails or when there's merge conflict - today I go to the agent and tell it. We already have tasks built in go (for the operator) that know the status of any PR. Can the agents somehow use those to find out the status of PRs realtime? How does Devin do it?

The discussion concluded that agents should not poll; the daemon should push. Devin routes PR comments and CI failures to the session that owns the PR and wakes it. HexoKit already has every part except the connecting one: a PR-status collector and change detector that know which PR belongs to which window, and an injection engine that can type into an agent's pane. Nothing mechanical joins them, so the user does it by hand.

This is **change 2 of 2**, stacked on `261205-cynh-always-on-observe-act-loop` (PR #1284), which made the daemon's observe + act loop run with no dashboard client connected. Without that change this tracker would stop when the laptop closes; with it, the tracker runs around the clock.

Decisions the user confirmed ("agreed with your decisions"):

- A daemon-side tracker, a sibling of `waitingPushTracker` and `autoNameTracker`, injects a facts-only message into the window's agent pane. No model in the loop.
- Registration is automatic: a window is nudged when it maps to an open PR, has a live agent pane, and nudging is not switched off. Nothing to track by hand; independent of the operator ledger.
- On by default, with a global setting and a per-window off switch stored as a tmux window option.
- When two windows map to one PR, only one is nudged: the fab-bound window if there is one, otherwise the oldest.
- Only PRs the user authored.
- Dedupe once per (PR, head SHA, kind), stamped as a tmux window option so a daemon restart does not re-nudge.
- A round cap for the fix → push → red again loop, then a notification to the user.
- One owner: the operator's fix-request rule must not double-send with the nudge.
- Add `mergeable` to the collector's batched GraphQL query.
- A blocking `rk pr await` for agents was considered and rejected: a held tool call hits harness timeouts and makes the agent read as busy forever.

## Why

**The problem.** When a PR's CI goes red or the branch becomes conflicting, the agent that owns the PR does not find out. It finished its turn and is idle. The user notices (in the dashboard, or in GitHub), goes to the agent's window, and types "CI failed" or "there's a merge conflict". That is pure relay work, and it only happens when the user is looking.

**The consequence.** Agents sit idle on PRs that need one more push. With change 1 the daemon observes servers while the user is away, so the information is already in the daemon's memory at the moment the agent goes idle; it is just not delivered.

**Why this approach.**

- *The operator already does a version of this*, but only for PRs tracked in the operator ledger (`rk operator track`), through a model run, on the loop's cadence. A hand-spawned agent the operator knows nothing about gets nothing. A red check does not need judgment to be reported; it needs judgment only when the agent cannot fix it.
- *Agents polling* (`gh pr checks --watch`, or a new blocking `rk pr await`) was rejected: it holds a tool call open, hits harness timeouts, and makes the agent read as `active` forever, which corrupts the idle signal everything else (auto-name, operator, waiting push) relies on.
- *A daemon tracker* costs nothing when nothing changes, reuses the existing PR collector and injection engine, and keeps the operator for what it is good at: escalation when the mechanical nudge did not work.

## What Changes

### 1. PR data the tracker needs

`internal/prstatus` today (`app/backend/internal/prstatus/prstatus.go`):

- `ghQuery` (`:411-428`) selects, under `viewer.pullRequests`, `number url state isDraft reviewDecision updatedAt headRefName headRefOid headRepository { nameWithOwner }` and the last commit's `statusCheckRollup { state }`.
- `PRStatus` (`:50`) is `Number, URL, State, IsDraft, Checks, ReviewDecision, FetchedAt`. `headRefOid` is selected (into `ghPR.HeadRefOid` and `ViewerPR.HeadOid`) but is not on `PRStatus`. `mergeable` is not selected.
- `tmux.WindowInfo` (`app/backend/internal/tmux/tmux.go:1050-1061`) carries `PrURL, PrNumber, PrState, PrChecks (pass|fail|pending|none|""), PrReview, PrIsDraft, PrFetchedAt`. No head SHA, no mergeability.

Changes:

- Add `mergeable` to `ghQuery` (same call, no extra request). Carry it as `PRStatus.Mergeable` with GitHub's values `MERGEABLE | CONFLICTING | UNKNOWN`.
- Carry the already-selected `headRefOid` as `PRStatus.HeadOid`.
- Attach both to the window in `attachPRStatus` (`app/backend/api/sse.go:1861`) as `WindowInfo.PrMergeable` and `WindowInfo.PrHeadOid`, reset on a collector miss like `PrChecks`/`PrReview`/`PrFetchedAt` are.
- These two fields are for the daemon's own trackers. They SHALL NOT be added to the sessions JSON sent to clients in this change (`json:"-"`), so the frontend payload and its dedup key are unchanged. Showing conflict state in the dashboard is a follow-up.
- The disk seed cache (`prstatus_disk.go`) and its dedup key must keep working; whether the two new fields are persisted is the plan's call, with the rule that a seeded entry never produces a nudge on its own (see § 3, "first sight").

**Authored-by-you comes for free.** The batch is `viewer.pullRequests`, so only PRs authored by the authenticated `gh` user are in the collector snapshot, and a window's PR gets `PrChecks`/`PrFetchedAt` only on a snapshot hit. Branch-derived PRs outside the batch are resolved by `gh pr list --head <branch> … --json number,url,state,updatedAt,isDraft,headRefOid` (`prstatus_branch.go:195-204`) with no checks. The tracker therefore nudges only when the window's PR has a collector hit, which is exactly "a PR you authored".

**Latency.** A CI flip reaches the window through the conditional-REST detector (15 s, `prstatus_detect.go`) → `Collector.RefreshNow` → `wakeAllSSE` (`api/router.go:986-1001`), so the tracker sees it on that wake. For conflicts, whether a base-branch move flips the `pulls/{n}` ETag promptly is not verified; the 90 s collector tick is the backstop. `UNKNOWN` is GitHub's "still computing" value and is never an edge.

### 2. The tracker

A new `prNudgeTracker` in `app/backend/api/pr_nudge.go`, following the existing trackers' shape exactly (`api/waiting_push.go`, `api/auto_name.go`):

- constructed for the hub, with a clock seam (`now func() time.Time`) and an injected `deliver` seam (nil in test hubs: decisions still advance, fan-out is skipped);
- a tick method called from `pollServerUnit` after the hub lock is released, beside the other three (`advance(server string, sess []sessions.ProjectSession) map[string]bool`, returning live `waitingKey(server, windowID)` keys);
- `retain(live, polled map[string]bool)` wired into both retain sites (after the fold, and on server reap);
- a synchronous, pure `decide` step with no I/O, then delivery in a detached goroutine with `context.Background()`, as the other trackers do. It MUST NOT run under `h.mu`.

**Eligibility.** A window is eligible on a tick when all hold:

1. it has a PR (`PrURL` set) whose state is open, with a collector hit (`PrFetchedAt != nil`) and a non-empty `PrHeadOid`. Draft PRs are included: the fab pipeline keeps a PR in draft while the agent is still working on it, which is when a nudge is most useful;
2. it has a live agent pane (`sessions.ResolveAgentPane(w.Panes)` returns a pane id) and is not the operator window (`Role` is not the operator role);
3. nudging is enabled globally (§ 5) and not switched off for the window (§ 4);
4. it is the owner of that PR on this server (below).

**Kinds.** Two conditions, each a level, not an edge:

| Kind | Condition |
|---|---|
| `ci` | `PrChecks == "fail"` |
| `conflict` | `PrMergeable == "CONFLICTING"` |

A review requesting changes, new review comments, and a base branch that is merely behind are out of scope.

**When a nudge is sent.** For an eligible window and a kind whose condition holds, the tracker sends when:

- the durable stamp (§ 4) does not already record that kind at the current `PrHeadOid`;
- the round cap for that kind is not reached (below);
- the window's rolled-up `AgentState` is exactly `idle`. `active` holds (the agent is working; it may be about to push). `waiting` holds (the agent is at a prompt for the user; injected text would answer it). `""` (unknown) holds.

There is no queue. The decision is re-evaluated on every tick from the current state, so a nudge that was held while the agent was busy is simply sent on the first idle tick where the condition still holds at the then-current head SHA. If the agent pushed in the meantime, the old SHA's failure is never reported.

**First sight is a baseline for restarts, not for conditions.** After a daemon restart the stamp on the window says what was already sent, so nothing is repeated. A window with no stamp whose PR is already red when first observed IS nudged (once the agent is idle): the agent has not been told, and telling it is the point.

**One owner per PR.** When several eligible windows on one server map to the same `PrURL`, exactly one is nudged: a fab-bound window (`FabChange` non-empty) wins; otherwise the oldest, taken as the lowest numeric tmux window id (`@N`, monotonic per server). The choice is recomputed each tick from the snapshot, so it follows windows closing. The same PR open on two different tmux servers is nudged once per server; that is accepted.

**Round cap.** A round is one delivered nudge of a kind for a PR. The stamp counts consecutive rounds per kind. The count resets when the condition clears (`ci`: `PrChecks == "pass"`; `conflict`: `PrMergeable == "MERGEABLE"`) or when the window's PR changes. After **3** rounds of a kind without a reset, the tracker sends no further nudge of that kind and notifies the user once (§ 6), recording in the stamp that it did.

**Delivery failures.** A failed injection (`inject.ProbeFailure`, `inject.StagedSendFailure`, `inject.SubmitUnverified`, or the pre-send idle re-check failing) writes no stamp. The tracker retries on a later tick after an in-memory cooldown of 60 s. After 3 failed attempts for the same (kind, head SHA) it stops trying and notifies the user once. The attempt counter and cooldown are process memory; a restart resets them, which only allows a few more attempts.

### 3. Delivery into the agent pane

There is no daemon-originated, busy-gated, agent-directed delivery function today:

- `(s *Server) injectIntoPane(ctx, server, paneID, text string, submit bool) error` (`api/send.go:217`) is the core: sanitized paste, echo probe, gated Enter, submit verification, a 4 s budget, no busy gate.
- The busy gate exists only in `deliverOperatorPrompt` (`api/operator.go:718`), which always targets the operator window.
- `handleWindowSend` with `Target:"agent"` (`api/send.go:37`) resolves the agent pane with `resolveWindowAgentPane` and has no busy gate.

Add one function for server-initiated delivery to a window's own agent, used by this tracker through the `deliver` seam. It SHALL:

1. re-fetch the window (as the operator path does) and re-check, immediately before sending, that the agent pane still resolves and the window's `AgentState` is `idle`; otherwise return a busy/unavailable error without typing anything;
2. call `injectIntoPane(ctx, server, paneID, text, true)`;
3. on verified success, write the durable stamp (§ 4), then return.

Order matters: the stamp is written **after** a verified injection. A crash between the two can produce one duplicate nudge after restart; the opposite order could lose a nudge permanently, which defeats the feature.

This is the "server-initiated, subject-addressed payload" that `docs/memory/run-kit/operator-actuation.md` anticipates as a sibling of the operator template registry ("No such sibling ships today"). It borrows that registry's rule: **plain string composition, never `text/template`**, so a fact cannot become a directive.

**Message text.** One line each, facts only, with an origin tag so the agent can tell it is automated:

```
HexoKit PR watch: PR #<number> (<url>) has failing CI checks on commit <sha7>. `gh pr checks <url>` lists them.
```

```
HexoKit PR watch: PR #<number> (<url>) has merge conflicts with its base branch as of commit <sha7>.
```

`<sha7>` is the first 7 characters of `PrHeadOid`. The text contains no user-supplied input; `<url>` and `<number>` come from the collector. It passes through `inject.Sanitize` like every send. Naming the failing checks would need the check-runs body, which the detector discards; the pointer command is enough.

Injection goes through `exec.CommandContext` with argument slices inside the existing engine; this change adds no new subprocess shape (Constitution I).

### 4. Per-window tmux options

Two new window options, declared as consts beside the existing ones in `internal/tmux/tmux.go` (`NoteOption`, `MarkerOption`, `OwnerOption`, …), added to the list-windows `-F` field list (`:2080-2121`; `legacyNoteOption` must stay last) and parsed in `parseWindows` (`:1806`) onto `WindowInfo`:

| Option | Writer | Meaning |
|---|---|---|
| `@rk_win_pr_nudge` | the user | `off` switches nudging off for this window. Unset or any other value means on. |
| `@rk_win_pr_nudge_state` | the daemon | the durable stamp: which PR it applies to, and per kind the last-nudged head SHA, the consecutive round count, and whether the cap notification was sent. |

- The stamp is written with `SetWindowOption` / `SetWindowOptions` (`tmux.go:2861`, `:3239`) and cleared with `UnsetWindowOption` when the window's PR is no longer open. Its encoding is the plan's choice; it MUST be a single-line value safe for the tab-joined format string, and a value that does not parse MUST be treated as "no stamp" rather than an error.
- A stamp recorded for a different PR URL than the window's current one is ignored and overwritten.
- Constitution II: the stamp is the only state that must survive a restart, and it lives in tmux. Nothing is written to a new file. "External writes win": the tracker reads the stamp from each tick's snapshot and never caches it across ticks as authoritative.
- `docs/specs/ui-state.md:156-172` holds the `@rk_win_*` inventory and says every row joins the layout-snapshot round-trip set (`:185`). Both options follow whatever the code does for existing window options in the snapshot path (`snapshot.WindowOptionOps`); a restored stale stamp is harmless because it is keyed by head SHA.
- No new CLI verb and no dashboard control for the off switch in this change. It is set with plain tmux (`tmux set-option -w -t <window> @rk_win_pr_nudge off`) and visible through `rk tab show [@N] --json`, which already dumps every `@rk_win_*` option.

### 5. Global setting

One registry entry in `internal/settings/settings.go` (`var registry`, `:408`), modeled on `auto_name` (`:541-560`) with a `Settings` struct field and a `Default()` value:

- key `pr_nudge`, kind `bool`, **default `true`**, category `behavior`, `live: true`.
- Wired like auto-name: a hub setter in the `setAutoName` mould (`api/sse.go:630`) that publishes nil when disabled and a fresh deliver-wired tracker when enabled, called from `initSSEHub` (seeded from `settings.Load()`) and from the settings POST (`api/settings.go:183-185`), so a toggle takes effect without a restart.
- It is NOT added to the Settings dialog in this change (`app/frontend/src/components/settings-dialog.tsx` names `auto_name` explicitly, so a toggle is real frontend work). It is settable through the settings file and the existing settings API. Follow whatever the registry's `ui` flag means for a key with no dialog row.

**Dev builds.** Dev and e2e rigs share the tmux socket directory with the installed daemon. The tracker SHALL NOT be wired on a dev build unless `RK_DEV_ALWAYS_ON=1`, the same opt-in change 1 introduced for background membership (`cmd/rk/serve.go`), so a rig with a dashboard open on a real server never types into the user's real agents.

### 6. User notification at the cap

When the round cap or the delivery-attempt limit is reached, notify the user once through the same seam waiting push uses (the closure at `api/sse.go:600-606`: `broadcastNotify…` plus `push.Notify(ctx, title, body, url)`), with the window's plain URL `/{server}/{N}` as the deep link:

- title `PR #<number> needs attention`
- body, cap reached: `CI is still failing after 3 automatic nudges.` / `Still conflicting after 3 automatic nudges.`
- body, delivery failed: `Could not deliver the PR status to the agent.`

"Once" is durable for the cap case (recorded in the stamp) and best-effort for the delivery-failure case.

### 7. The operator does not double-send

`internal/operator/brief_rules.md` tells an operator run, for a tracked PR:

> A red required check goes to the authoring agent as a fix request (a pane send through Pre-send validation) when its pane is alive and idle. Otherwise spawn a recovery with `rk riff -L <server> -- --pr <n>` … One round each, then escalate

and for conflicts, "If the authoring pane is alive and idle, use Pre-send validation to send the fix request."

With the tracker on, both would type into the same pane. Change the rules so the daemon's nudge is the first responder and the operator is the escalation:

- Before sending a fix request for a red check or a conflict, the run reads the authoring window's options with `rk tab show -L <server> @N --json` and looks at `@rk_win_pr_nudge_state`.
- If the stamp records a nudge of that kind for the PR's current head SHA and the cap is not reached, the run does **not** send; it notes on the item that the daemon nudged the agent, and leaves it.
- If the stamp shows the cap reached, or the pane is dead, or there is no stamp (nudging off for that window, disabled globally, or the PR is not authored by the `gh` user), the existing rules apply unchanged: fix request, recovery spawn, escalate.

The rules are embedded with `//go:embed` and pinned by `TestRenderBrief_*` and `testdata/brief_golden.md`; those are updated with the text. The operator's check, ledger and judgment set are not changed.

### 8. Tests

Go tests beside the tracker, using the same seams as `api/waiting_push_test.go` (`newTestWaitingTracker`, `t.now`, the notify func) and `api/auto_name_test.go` (`tr.deliver`, `TestAutoName_TransitionMatrix`, `TestAutoName_SettingGatesTracker`). Cover at least:

- a decision matrix over `PrChecks` × `PrMergeable` × `AgentState` × stamp;
- one nudge per (kind, head SHA); a new head SHA that is still failing nudges again and increments the round; `pass` / `MERGEABLE` resets the count;
- held while `active`, `waiting` or unknown; sent on the first `idle` tick; a push during the hold reports only the new SHA's state;
- `UNKNOWN` mergeability is never an edge; a collector miss (`PrFetchedAt == nil`) never nudges;
- the owner rule: fab-bound wins, else lowest window id; the owner changes when that window closes;
- the per-window `off`, the global setting toggled live, the operator window skipped;
- the cap: no fourth nudge, exactly one notification, and no repeat notification after a simulated restart (stamp read back);
- delivery failure writes no stamp, retries after the cooldown, gives up after 3 with one notification;
- a stamp for a different PR URL, and a malformed stamp, are treated as no stamp;
- the delivery function re-checks idle before typing and writes the stamp only after a verified injection;
- `prstatus`: `mergeable` and `headRefOid` parsed from the batch; the seed cache still round-trips;
- the dev-build gate;
- the updated brief golden and rule tests.

Per Constitution § Test Intent Comments each new test states what it pins. Existing tests are not weakened (§ Test Integrity).

**PR evidence.** Constitution § PR Evidence names "delivery into an agent's terminal" as an observable effect that must be verified against the real workflow, on the repository's throwaway rig via `just demo`, never against a live `rk serve` or the user's tmux server, and says a pasted prompt alone does not prove an agent received a submission. Apply SHALL include, at minimum, a test that drives the delivery function against a real tmux pane on an isolated test server and verifies the text was submitted. Whether a recorded `just demo` run with a real agent and a stubbed PR status is feasible is to be determined during apply; if it is not, the PR body carries the incomplete-evidence disclosure the standard requires (`shll standards pr-evidence`).

## Affected Memory

- `run-kit/pr-nudge`: (new) the tracker — eligibility, kinds, the level-triggered decision, owner rule, round cap, delivery and stamp order, notification, dev gate.
- `run-kit/architecture/pr-status`: (modify) `mergeable` in the batched query; `Mergeable` and `HeadOid` on `PRStatus`; the two daemon-only window fields.
- `run-kit/agent-send`: (modify) the server-initiated, busy-gated, agent-directed delivery function.
- `run-kit/operator-actuation`: (modify) the anticipated "server-initiated, subject-addressed" sibling now ships.
- `run-kit/operator-brief`: (modify) the red-check and conflict rules defer to the daemon's nudge.
- `run-kit/configuration`: (modify) the `pr_nudge` setting.
- `run-kit/tmux-sessions`: (modify) the two `@rk_win_pr_nudge*` window options, if window options are documented there.
- `run-kit/layout-snapshots`: (modify) only if the snapshot round-trip set is enumerated there.

`docs/specs/ui-state.md` (the `@rk_win_*` inventory) is a human-curated spec and is not edited by hydrate; it needs two rows added by hand or via `/docs-hydrate-specs`.

## Impact

- **New**: `app/backend/api/pr_nudge.go` and its test.
- **`app/backend/internal/prstatus/prstatus.go`** (+ `prstatus_disk.go`) — query, structs, `parseBatch`.
- **`app/backend/internal/tmux/tmux.go`** — two option consts, the list-windows format, `parseWindows`, `WindowInfo` fields.
- **`app/backend/api/sse.go`** — `attachPRStatus`, the tracker field, setter, the call in `pollServerUnit`, both retain sites.
- **`app/backend/api/send.go` / `api/operator.go`** — the agent-directed delivery function.
- **`app/backend/api/router.go`, `api/settings.go`, `internal/settings/settings.go`, `cmd/rk/serve.go`** — setting, wiring, dev gate.
- **`app/backend/internal/operator/brief_rules.md`**, `brief_test` goldens.
- **No new endpoint, no new CLI verb, no frontend change** (Constitution IV). No new durable file (Constitution II).
- **GitHub cost**: one extra field on an existing GraphQL call. Requesting `mergeable` asks GitHub to compute mergeability for up to 100 PRs per call; the first answer may be `UNKNOWN`.
- **Stacking**: branch from `261205-cynh-always-on-observe-act-loop`; the PR targets that branch.

## Open Questions

- Whether a base-branch move flips the PR's `pulls/{n}` ETag promptly enough for the detector to trigger a refresh, or whether conflict detection rides the 90 s collector tick. Either is acceptable; apply should record which it observed.
- Whether a recorded `just demo` with a real agent is feasible for this change, or the PR carries the incomplete-evidence disclosure.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | A daemon-side tracker injects a facts-only message into the window's agent pane; no model, no agent polling | Discussed — user chose this over the operator-only path and over a blocking `rk pr await` | S:95 R:70 A:90 D:95 |
| 2 | Certain | Registration is automatic from the existing window→PR mapping, independent of the operator ledger | Discussed — user asked "how does it get registered? Automatically?" and agreed | S:95 R:75 A:90 D:95 |
| 3 | Certain | On by default; global setting plus a per-window off switch stored as a tmux window option | Discussed — "agreed with your decisions" | S:95 R:85 A:90 D:90 |
| 4 | Certain | Two windows on one PR: fab-bound wins, else the oldest | Discussed — user agreed | S:90 R:85 A:85 D:90 |
| 5 | Certain | Only PRs the user authored | Discussed — user agreed; satisfied structurally by the `viewer.pullRequests` batch | S:90 R:85 A:95 D:95 |
| 6 | Certain | Dedupe per (PR, head SHA, kind) in a tmux window option; round cap then notify; operator must not double-send; add `mergeable` to the batched query | Discussed — listed as the things to settle, all agreed | S:90 R:70 A:85 D:85 |
| 7 | Confident | Scope is two kinds, CI failing and conflicting; review changes and new comments are out | The user's own examples were "CI fails" and "merge conflict"; other kinds were mentioned in passing only | S:70 R:85 A:75 D:70 |
| 8 | Confident | Level-triggered with no queue: held while the agent is not idle, sent on the first idle tick where the condition still holds | Discussed as "busy ⇒ queue and drain on idle"; re-evaluating from current state gives the same outcome and never reports a superseded SHA | S:65 R:80 A:80 D:65 |
| 9 | Confident | Inject only when `AgentState` is exactly `idle`; `waiting` and unknown hold | Injected text at a user prompt would answer it; mirrors the operator's busy gate | S:60 R:80 A:85 D:75 |
| 10 | Confident | Stamp written after a verified injection (at-least-once) | A lost nudge defeats the feature; a duplicate after a crash is a minor annoyance | S:55 R:80 A:80 D:70 |
| 11 | Confident | Round cap 3; delivery-attempt limit 3 with a 60 s cooldown | Matches the project's rework budget of 3; values are constants, trivially changed | S:45 R:95 A:70 D:60 |
| 12 | Confident | Draft PRs are nudged | The fab pipeline keeps the PR in draft while the agent works on it | S:55 R:90 A:80 D:70 |
| 13 | Confident | "Oldest" is the lowest numeric tmux window id; "fab-bound" is a non-empty `FabChange` | `WindowInfo` has no creation time or PR-source field; window ids are monotonic per server | S:55 R:85 A:80 D:70 |
| 14 | Confident | `PrMergeable` and `PrHeadOid` stay out of the client JSON | Keeps the frontend payload and dedup key unchanged; UI display is a follow-up | S:50 R:90 A:80 D:70 |
| 15 | Confident | No Settings-dialog toggle and no `rk tab` verb in this change | Both add a user-facing surface with its own evidence burden; the option and setting are usable without them | S:50 R:85 A:70 D:60 |
| 16 | Confident | Not wired on dev builds without `RK_DEV_ALWAYS_ON=1` | Rigs share the tmux socket dir with the live daemon; reuses change 1's opt-in | S:60 R:85 A:80 D:75 |
| 17 | Confident | The operator defers by reading the window's stamp via `rk tab show … --json` in the brief rules | The pane snapshot reads no window options; the brief is the only layer that needs to know | S:55 R:75 A:70 D:60 |
| 18 | Confident | Message text as specified, plain string composition, with a pointer command instead of failing-check names | Follows the operator-template rule; the detector discards check-run bodies | S:60 R:90 A:80 D:65 |

18 assumptions (6 certain, 12 confident, 0 tentative, 0 unresolved).
