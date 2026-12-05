# Intake: Always-On Observe + Act Loop

**Change**: 261205-cynh-always-on-observe-act-loop
**Created**: 2026-12-05

## Origin

Conversational, out of a `/fab-discuss` session. The user asked how an agent can learn its PR's status (CI failed, merge conflict) without the user going to the agent and telling it, and whether the Go PR-status machinery could serve that in real time.

The discussion concluded that the right shape is the daemon pushing a facts-only message into the agent's pane on a PR transition (a "PR nudge" tracker), and then found the blocker this change removes: **the daemon's dashboard poll loop, where such trackers live, only runs while a dashboard client is connected.** The user's position, verbatim:

> Why not 2? Why was the daemon not built that way (That is a primary use case - autonomous work when human sleeps)

> I wouldn't keep the cadence dependent on who's watching. Who's watching might only impact emissions - and that's it. Correct?

> Agreed. So I would split the daemon job first - observation and act (steps 1 and 2) always

> agreed with you decisions. Proceed with both the changes - one after the other - stacked prs. (Rebase to latest before starting)

This is **change 1 of 2**. Change 2 (the PR nudge tracker, plus adding `mergeable` to the PR query) is stacked on this one and is **out of scope here**.

Decisions reached in the discussion, all confirmed by the user:

- Split first, nudge second, as two stacked PRs.
- Observation and trackers run always. Publishing to browsers, and work done only for a viewer, stay keyed on connected clients.
- Cadence never depends on who is watching. It may depend on what there is to observe.
- Poll-set membership becomes "live managed tmux servers" instead of "servers a browser subscribed to".

## Why

**The problem.** `sseHub.poll()` in `app/backend/api/sse.go` exits when the last dashboard client disconnects. At the top of each tick it counts clients; when the total is zero it sets `h.polling = false` and returns (the zero-client check, around `api/sse.go:1905-1925`). The loop is re-spawned only by `addClient` (`if !h.polling { h.polling = true; go h.poll() }`, `api/sse.go:670`). A tmux server enters the poll set only when a browser subscribes to it: `docs/memory/run-kit/tmux-sessions.md` § SSE Poll-Set Lifecycle says "A server enters the poll set exactly once — when a browser subscribes to it" (`stateSubscribe` → `addClient`), and the per-tick work-list is the snapshot of `h.clients` keys.

Each per-server unit (`pollServerUnit`, `api/sse.go:2232`) runs, in order:

1. `FetchSessions` — tmux sessions, windows, panes, agent state; this also registers each window's branch→PR pair with `prstatus.DefaultBranchRefresher` (`Register` / `RegisterURL`).
2. `attachPRStatus` — joins the PR collector snapshot onto windows.
3. Tracker advance: `waitingPush.notifyWaiting`, `autoName.advance`, `operatorQueue.advance`.
4. Sessions marshal → dedup key → emit to clients.
5. Pane preview capture for the union of sessions connected clients have expanded.
6. Session-order bootstrap, real-session disappearance logging.

So with no browser tab, desktop shell or phone connected, all of the following stop:

- **Waiting push** (`api/waiting_push.go`) — the Web Push sent when an agent has been waiting on the user. This is the notification whose whole purpose is to reach a user who is away.
- **Auto-name** (`api/auto_name.go`) — the busy→idle request to the operator window.
- **Operator queue drain** (`api/operator_queue.go`) — requests accepted with `202` while the operator was busy are drained only on an observed idle.
- **Window→PR registration** — pairs age out after `branchPRObservedTTL` (5 min, `internal/prstatus/prstatus_branch.go:89`), so the branch refresher stops resolving them and the conditional-REST `Detector` (15 s cadence) has an empty tracked set. `docs/memory/run-kit/architecture/pr-status.md` states it outright: "An idle dashboard polls nothing".

**The consequence.** Autonomous work while the human is away is a primary use case, and the daemon's reactive layer is dark exactly then. Any tracker added to this loop (the PR nudge in change 2) would inherit the same hole: it would work while the laptop is open and silently stop when it closes.

**Why it is this way.** Inheritance, not design. The stop-on-zero-clients rule dates from the first Go backend (commit `4269a6e2`, #33, March 2026), when the daemon's only job was feeding the dashboard and the loop's only output was frames for browsers. The "don't poll what nobody watches" leaning was reinforced by the `utils` runaway-polling incident (a dead tmux socket re-polled every ~2.5 s, fixed by the dead-server reap). Trackers that do autonomous work were later added to the same loop without revisiting the rule. The operator loop avoided the problem by running on the cron ticker (`internal/cron/ticker.go`, 30 s) with its own tmux snapshot.

**Why this approach.** Two alternatives were considered and rejected in discussion:

- *Put only the new PR nudge on the cron tick, leave the loop alone.* Cheaper, but leaves waiting push, auto-name and the queue drain broken headless, adds a second window→PR lookup beside the dashboard's, and caps latency at 30 s.
- *Keep the loop alive but at a slower cadence when nobody watches.* Rejected by the user: a cadence that varies with viewers is the same class of bug in milder form ("things behave differently when you look at them").

The chosen approach makes the daemon's behaviour identical whether or not anyone is watching; viewers only add emissions.

## What Changes

### 1. The three-step model

Each pass over a server is treated as three steps. This change makes the first two unconditional.

| Step | What it is | Runs |
|---|---|---|
| **Observe** | `FetchSessions` (sessions, windows, panes, agent state, branch→PR registration), `attachPRStatus` | Always, for every server in the poll set |
| **Act** | `waitingPush.notifyWaiting`, `autoName.advance`, `operatorQueue.advance`, and their post-fold `retain` sweeps | Always, for every server in the poll set |
| **Publish** | sessions marshal + dedup + `sendLocked` to clients; pane preview capture + `preview` emit; `gone` frames; session-order broadcast | Only for connected clients |

Requirements:

- Observe and Act SHALL run for a server whether or not any client is subscribed to it.
- A tracker's inputs and outputs SHALL NOT differ between "a client is connected" and "no client is connected" for the same tmux state.
- Viewer-only work SHALL remain gated on connected clients. Pane preview capture already is: it is bounded to `expandedUnionLocked(h.clients[server])`, the union of the per-connection `expanded` sets, which is empty with no clients — so `capturePreviews` (one `tmux capture-pane` exec per window) does not run. That gating MUST be preserved, not replaced.

### 2. Poll-set membership

Membership stops being "keys of `h.clients`" and becomes the union of two sets:

- **The always-on set**: live managed tmux servers.
  The natural source is the control-mode `tmuxctl.Supervisor` (`internal/tmuxctl/supervisor.go`), which already opens a client for every socket in the tmux socket dir, follows create/remove via fsnotify, exposes `Sockets()`, and skips `rk-test-*` names (`isTmuxSocketCandidate`) so test servers are never resurrected. Managed-ness is `@rk_srv_managed` (`tmux.ManagedOption`, `tmux.IsManagedServer`). The hub today reaches the supervisor only through the `WindowChangeSubscriber` interface (`Generation`, `Wait`, `Covers`), which has no enumeration; the plan chooses how to surface the set (an added interface method, or a separate injected source).
- **The client-subscribed set**: any server a connected client subscribed to, exactly as today. This keeps unmanaged (external) servers, `rk-test-*` servers and the `metricsOnlyServer` sentinel working unchanged for the dashboard.

Requirements:

- A live managed server SHALL be in the poll set from daemon start (or from the moment its socket appears / it becomes managed) with no client involvement.
- A server leaving the always-on set (socket removed, or reported `tmux.IsServerGone`) SHALL be reaped by the existing dead-server reap, and SHALL NOT be re-polled as a corpse. The `utils` incident (a dead socket re-polled forever) MUST NOT be reintroduced: an always-on server whose fetch reports gone leaves the set until its socket reappears.
- The last client disconnecting from an always-on server SHALL NOT remove it from the poll set. It only removes that client's routing record.
- An unmanaged or test server SHALL keep today's behaviour: polled only while a client is subscribed.

### 3. The loop never exits for lack of clients

- The poll goroutine SHALL start with the hub (serve start), not on the first `addClient`.
- The zero-client early return (`h.polling = false; return`) SHALL be removed or reduced to "nothing to do this tick". The `h.polling` re-spawn guard in `addClient` goes away or becomes a start-once guard.
- When the poll set is empty and no client is connected, the loop SHALL park on its wake channels rather than spin. Note the existing sentinel-only branch in `safetyIntervalEffective` runs at `legacyPollInterval` (~2.5 s) when no real server is present; with zero clients and zero servers there must be no 2.5 s busy tick.

### 4. Cadence is independent of viewers

- No timer, interval, debounce or dispatch decision in the loop MAY read the client count or client presence. `safetyIntervalEffective` today depends on `Covers(server)` (control-mode coverage) and the metrics-only sentinel, which are properties of what is observed and of a connected metrics client's freshness need respectively; the sentinel is by definition a client, so its cadence effect applies only while it is subscribed.
- Cadence MAY depend on what there is to observe: the loop stays event-driven via tmux control-mode notifications with the long safety interval for covered servers; the PR `Detector` keeps polling only open PRs on live windows.

### 5. Publish stays client-keyed

- With no client subscribed to a server, no frame is sent for it (there is nobody to send to — `h.clients[server]` is empty).
- The plan decides whether the per-server sessions marshal + dedup-key computation still runs with zero clients. Constraint either way: **a client connecting MUST NOT be handed a stale cached snapshot.** `addClient` replays `previousJSON[server]` immediately; if marshal/dedup is skipped while headless, that cache must be invalidated or refreshed so the first frame the client applies is current. Keeping the marshal running is the simple, safe default (it is one `json.Marshal` per changed tick).
- The host-global slots computed on dispatch ticks (`metrics`, `services`, `code-server` via `codeServerTick`, `gui` via `guiTick`, `openai-mcp` via `openAIMCPTick`) are change-only cached slots replayed on connect. They MAY keep running unchanged; a broadcast to zero connections is a no-op. `openAIMCPTick`'s comment says "the hub only ticks while a browser is connected" and defers stopping a disallowed tunnel-client to `daemon.WatchOpenAIMCPSettings` — that comment becomes false and must be corrected; the division of labour does not change.

### 6. Dev and e2e rigs must not act on the live daemon's servers

Dev builds (`version == "dev"`: `just dev`/air and the e2e rigs) share the box's tmux socket dir, and therefore the `tmuxctl.Supervisor`'s view, with the installed daemon. With an always-on set, a dev or rig daemon would run Act against the user's real servers continuously: duplicate waiting pushes, and auto-name requests injected into real operator windows. Today that only happens while a dev dashboard is open on that server.

- On dev builds the always-on set SHALL be empty by default, leaving membership client-driven as today.
- An explicit opt-in (an env var read at serve start) SHALL enable the always-on set on a dev build so the feature can be exercised locally. The precedent is the `operator.pr_hooks` settings watcher and its neighbours, gated in `cmd/rk/serve.go:211-250` because "a rig's empty `pr_hooks` would otherwise kill the live `rk-gh-hooks` session" (`docs/memory/run-kit/operator-triggers.md` § Settings watcher gated off dev builds).
- Hub unit tests construct the hub directly (`newSSEHub`, `NewTestRouter`) and inject membership through a seam; they do not depend on the build version.

### 7. Concurrency contract — preserve it

`api/sse.go` is ~3,000 lines with a load-bearing contract documented in `docs/memory/run-kit/tmux-sessions.md` § SSE Poll-Set Lifecycle and `docs/memory/run-kit/api-and-sockets.md` § Poll loop. The change MUST keep:

- The work-list snapshotted under `h.mu.RLock`; `h.mu` never held across `FetchSessions`.
- Per-server units concurrent, bounded by `ssePollConcurrency` (`pollSem`), **one in flight per server** (`pollInFlight`).
- Units never touch the poll goroutine's fold accumulators; results fold at the tick-top (`foldPollResults`), and the dead-server reap consumes only folded results under one write lock.
- Lock order `h.mu → wakeMu`.
- Retain sweeps scoped to `polledServers ∪ deadServers` so a transiently failed or in-flight server keeps its tracker episodes.
- `eventDrivenServers` / `perServerGen` pruning for servers that left the set — the prune key changes from "left `h.clients`" to "left the poll set".

Two existing decisions in `api-and-sockets.md` § Design Decisions are premised on client-driven membership and must be revisited:

- `sseHub.wake(server)` "creates a NEW `h.wakes` entry only when `h.clients[server]` is non-empty". With always-on membership the condition becomes "server is in the poll set".
- The rejected alternative "creating the hub on demand from the detector (an idle daemon with no SSE clients would grow the hub for nothing)". The hub now exists and runs from serve start, so `Server.wakeAllSSE()` from the detector reaches always-on servers with no client.

### 8. Tracker state stays as it is in this change

`waitingPushTracker.episodes`, `autoNameTracker.prev/attempted/lastSent` and `operatorQueueTracker.queues/inFlight/lastSent` are process memory today, by documented decision (`docs/memory/run-kit/operator-actuation.md`: "process-memory only: a daemon restart forgets queued intents, degrading to plain busy rejection"; auto-name "a daemon restart forgets cooldowns"). Their restart semantics are not changed by this split — a restart already loses them with a dashboard open — so **this change does not move them to a durable source.** Durable state is introduced where it is needed, by the PR nudge's dedupe in change 2.

This narrows a point from the discussion, where "tracker state that matters across a restart moves out of process memory" was listed under the split. On reading the existing decisions, none of the three existing trackers needs it for the split to be correct, and reversing those documented decisions is its own design question. It is called out to the user in the intake summary.

### 9. Tests

Go tests in `app/backend/api/` (the hub is unit-testable with injected fetcher, subscriber and clock seams). Cover at least:

- A managed server in the always-on set is fetched and its trackers advance with **zero clients ever connected** (waiting push decides a push; auto-name candidate produced; operator queue drains on an observed idle).
- The last client disconnecting does not stop observation of an always-on server.
- A client-only (unmanaged) server is still dropped on last disconnect, and still polled while subscribed.
- An always-on server whose fetch reports `tmux.IsServerGone` is reaped and not re-polled; it returns when the socket reappears.
- No preview capture runs with zero clients (`captureFn` not called).
- A client connecting to a headless-observed server receives a current snapshot, not a stale one.
- Empty poll set + zero clients: the loop parks (no busy ticking).
- Cadence equivalence: the same subscriber/timer inputs yield the same dispatch schedule with and without a client connected.
- Dev-build default: always-on set empty; opt-in populates it.
- Existing poll-loop tests (`TestStateWS_SubscribeAckNotStaleUnderPollInterleave` and the reap/retain suites) keep passing unchanged in intent — Constitution § Test Integrity: tests are not weakened to fit the change.

Per Constitution § Test Intent Comments, each new test states what behaviour it pins.

## Affected Memory

- `run-kit/tmux-sessions`: (modify) § SSE Poll-Set Lifecycle — membership is the always-on set ∪ client-subscribed set; the loop starts with the hub and does not exit on zero clients; reap semantics for always-on servers.
- `run-kit/api-and-sockets`: (modify) § Poll loop and § Design Decisions — the Observe / Act / Publish split, the `wake(server)` entry-creation rule, and the retired "hub on demand" rejection.
- `run-kit/architecture/pr-status`: (modify) the detector's tracked set and branch registration no longer depend on an open dashboard ("An idle dashboard polls nothing" is no longer true for always-on servers).
- `run-kit/operator-actuation`: (modify) auto-name and operator-queue trackers run headless; correct any "while a browser is connected" wording.
- `run-kit/pwa-and-push`: (modify) § Web Push on Sustained Waiting — fires with no dashboard client connected.
- `run-kit/openai-mcp`: (modify) only if it repeats the "hub only ticks while a browser is connected" premise.
- `run-kit/configuration`: (modify) the dev-build opt-in env var, if one is added to the env inventory.

## Impact

- **`app/backend/api/sse.go`** — `poll()`, `addClient`, `removeClientLocked`, the dead-server reap block, `wake`, `safetyIntervalEffective`, `pollServerUnit`, hub construction (`newSSEHub` / `initSSEHub`). The bulk of the change.
- **`app/backend/api/router.go`** — wiring the always-on membership source into the hub; `prDetectorSource` is unchanged but now sees entries headless.
- **`app/backend/internal/tmuxctl/supervisor.go`** — possibly an enumeration seam for the hub (it already has `Sockets()`).
- **`app/backend/cmd/rk/serve.go`** — the dev-build gate and opt-in env read, beside the existing `version == "dev"` gates.
- **Trackers** (`api/waiting_push.go`, `api/auto_name.go`, `api/operator_queue.go`) — no logic change expected; they simply get called headless.
- **Runtime cost.** The daemon now does, around the clock, the observation it previously did only while a dashboard was open: tmux listing execs per server on control-mode events plus the safety interval; the 30 s branch refresher and the 15 s conditional-REST detector for open PRs on live windows (a `304` is free against GitHub's primary rate limit; the detector's `X-RateLimit-Remaining` log line makes spend visible). An idle box with no servers or no open PRs does nothing.
- **No API, CLI, settings or frontend surface change**, apart from the dev opt-in env var.
- **Constitution.** II (Disposable Daemon) — no new durable state is introduced; all new state is rebuildable from tmux. I (Security First) — no new subprocess shapes. IV (Minimal Surface Area) — no new endpoint or verb.

## Open Questions

- None blocking. The always-on source (assumption 6) and the dev-build default (assumption 7) are implementation choices the plan can confirm against the code.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Observe and Act always run; Publish and viewer-only work stay keyed on connected clients | Discussed — user: "I would split the daemon job first - observation and act (steps 1 and 2) always" | S:95 R:60 A:90 D:95 |
| 2 | Certain | Cadence never depends on who is watching; it may depend on what there is to observe | Discussed — user: "Who's watching might only impact emissions - and that's it"; rejected the slower-headless-cadence proposal | S:100 R:70 A:90 D:95 |
| 3 | Certain | Two stacked changes; the PR nudge tracker and the `mergeable` field are excluded from this one | Discussed — user: "Proceed with both the changes - one after the other - stacked prs" | S:100 R:90 A:95 D:100 |
| 4 | Certain | The poll loop starts with the hub and never exits for lack of clients; an empty set with zero clients parks instead of ticking | Follows directly from decision 1; the park requirement is the existing "no polling for nothing" rule restated for the always-on loop | S:85 R:80 A:90 D:90 |
| 5 | Confident | Poll-set membership = always-on set (live managed tmux servers) ∪ client-subscribed set; unmanaged and `rk-test-*` servers stay client-driven | Discussed — user agreed to "live managed tmux servers"; the union keeps today's dashboard behaviour for everything else | S:80 R:70 A:75 D:70 |
| 6 | Confident | The always-on set is sourced from the `tmuxctl.Supervisor`'s live sockets filtered by `@rk_srv_managed` | Supervisor already tracks socket lifecycle via fsnotify and skips test servers; exact seam left to the plan | S:50 R:85 A:80 D:65 |
| 7 | Confident | Dev builds default to an empty always-on set, with an env opt-in | Rigs share the tmux socket dir with the live daemon; mirrors the `version == "dev"` gates in `cmd/rk/serve.go` | S:55 R:80 A:70 D:60 |
| 8 | Confident | Existing trackers' state stays in process memory in this change; durable dedupe arrives with the nudge in change 2 | Documented decisions in `operator-actuation.md`; restart semantics are unchanged by the split. Narrows a point listed under the split in discussion — surfaced to the user | S:50 R:75 A:70 D:55 |
| 9 | Confident | Host-global slots (metrics, services, code-server, gui, openai-mcp) keep computing on dispatch ticks unchanged | Change-only cached slots replayed on connect; a broadcast to zero connections is a no-op | S:45 R:90 A:75 D:60 |
| 10 | Confident | Per-server sessions marshal + dedup may keep running headless; the binding rule is that a connecting client never receives a stale cached snapshot | Simplest way to keep `addClient`'s cached replay correct; plan may skip the marshal if it invalidates the cache | S:40 R:90 A:80 D:55 |
| 11 | Confident | Continuous headless PR polling (15 s detector, 30 s branch refresher) is an acceptable cost | `304`s are free against the primary rate limit; the tracked set is only open PRs on live windows | S:60 R:80 A:70 D:75 |

11 assumptions (4 certain, 7 confident, 0 tentative, 0 unresolved).
