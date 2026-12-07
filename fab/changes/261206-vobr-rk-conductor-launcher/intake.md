# Intake: `rk conductor` launcher (Conductor plan, step M3)

**Change**: 261206-vobr-rk-conductor-launcher
**Created**: 2026-12-06

## Origin

One-shot `/fab-new` invocation, no prior discussion in the session:

> Execute step M3 (rk conductor) of the plan at fab/plans/sahil/26-12-06-conductor-one-machine.md in your own worktree (repo-relative; on main since b3b8def3). Read the whole plan first: 'Decisions already taken' binds you and is not reopened at intake. The step's 'Proposed design' is a proposal: at intake, confirm or change it, and record in the intake how each 'Settle at intake' point was settled and why. The design record fab/plans/sahil/26-12-05-conductor.md is context only. Then implement only the M3 section. It follows the "M2 result" heading in the plan, which your branch already carries: the Conductor home is whatever that result says.

Sources read at intake:

- `fab/plans/sahil/26-12-06-conductor-one-machine.md`, whole file. § "Decisions already taken" is binding. § "M2 result" ends with **"`rk-daemon` is the Conductor's home."** and lists six findings M3 has to account for.
- `fab/plans/sahil/26-12-05-conductor.md`, as context only.
- The code M3 builds on: `cmd/rk/operator.go`, `cmd/rk/role.go`, `cmd/rk/agent_kickoff.go`, `internal/validate/validate.go` (the `Role` type), `internal/tmux/tmux.go` (role radio, `_rk-operator` helpers), `internal/tmux/operator_run.go` (a window born role-stamped), `internal/tmux/session_facts.go`, `internal/sessions/sessions.go` (the hidden rule), `internal/cron/facts.go` (role lookup), `internal/daemon` (the daemon gate used by sibling sessions).
- `rk coordinator` in PR #1260 (`cmd/rk/coordinator.go` on branch `261204-j9h0-coordinator-runtime`), as a reference only.

No questions were asked. Every point the plan left open was settled here and is recorded under § "Changes to the proposed design" and § "Settled at intake".

## Why

The plan's goal is a working Conductor on one machine: an agent that creates a workspace for each plan, starts its operator, and is woken when the plan finishes. Step M3 supplies the thing that does not exist at all today: the Conductor itself. There is no launcher, no role, and no place for it to live.

M2 tried an agent on the `rk-daemon` tmux server by hand and found that it works, but only with care that a user should not have to repeat:

- A window started on `rk-daemon` without `--session` lands in the `rk-daemon` session and is killed by every plain `rk daemon restart`.
- The role value `conductor` can be written as a raw tmux option, but every typed reader drops it. The sessions API reports no role, and a cron entry with `--role conductor` logs `skipped-absent`. So the wake-up path the plan depends on (M1, M5, M6) cannot address the Conductor.
- A `_rk-`-prefixed session name does not hide the session by itself.
- Claude Code started in the user's home directory stops at a trust dialog on every start.

If M3 is not done, M6 (the Conductor's skill) and M7 (the Conductors board) have nothing to target, and a cron entry cannot be aimed at the Conductor by role.

The approach follows the operator's launcher (`rk operator`), because the two share the same needs: find or create one role-marked agent window, start the agent through gig, and type a kickoff once it is ready. It differs where the Conductor differs: one per machine instead of one per tmux server, a fixed home server, a launcher-owned role, and a working directory that is not a repository.

## What Changes

### 1. The role: `conductor` (`internal/validate`, `internal/tmux`)

- `validate.RoleConductor Role = "conductor"`, beside `RoleOperatorRun`.
- It is **stored-only**, like `RoleOperatorRun`: `validate.ParseRole("conductor")` still fails with the existing message (`Role must be one of: operator (or empty to clear)`), and `validate.ParseStoredRole("conductor")` returns `RoleConductor`. The window-options POST handler (`api/windows.go`, `parseClosedSetOp`) and `rk role` use `ParseRole` and so keep rejecting it. Nothing in `rk role` changes: its tokens stay `operator|clear`.
- It is **outside the role radio**. `tmux.roleCarriersToClear` today skips only `operator-run`; it must also skip `conductor`, so that setting `operator` on some window of the home server never clears the Conductor's role. Express this as one rule ("launcher-owned roles are outside the radio") instead of a second string comparison, for example a small helper on `validate.Role` that both `ParseStoredRole` and the radio clear use.
- Follow `fab/project/code-quality.md`: the value enters only through the type's `Parse*` function or the typed constant; no raw `validate.Role("conductor")` conversion outside `internal/validate`.

What this turns on with no further code, because the readers already go through `ParseStoredRole` (`internal/tmux/tmux.go` window parse, `internal/tmux/layout.go`, `internal/tmux/legacy_options.go`):

- `GET /api/sessions` reports `role: "conductor"` on the window.
- `cron.GatherFacts` resolves a `--role conductor` target (`windows[i].window.Role.String() == e.Target.Role`). This is the fix for M2 finding 2.

### 2. The session: `_rk-conductor` (`internal/tmux`, `internal/sessions`)

- `tmux.ConductorSessionName = "_rk-conductor"`, beside `OperatorSessionName`.
- `tmux.SessionRoleConductor = "conductor"`, and `tmux.SessionRole("_rk-conductor")` returns it (today it would return `reserved`). `rk mux sessions --all` therefore labels the row `conductor`. Update the `rk mux sessions` long help and the session-role list in `docs/site/skill/mux.md` (line 135), then re-sync the embedded copy with `scripts/sync-skill.sh`.
- **Hidden rule.** `sessions.operatorSessionHidden` is specific to `_rk-operator`. Generalise it so that `ProjectSession.Hidden` is also true for `_rk-conductor` while that session holds at least one window and **every** window in it carries role `conductor`. The rule stays content-conditional, exactly as the operator's: a mixed or stray population yields false, so no window can become invisible. The session and its windows stay in the payload. The frontend needs no change: the sidebar already filters on `s.hidden` (`components/sidebar/index.tsx`). This is the fix for M2 finding 3.
- `rk mux panes` and `rk mux inventory` are fact surfaces with no hidden filter today (they list `_rk-operator` panes too). They are left unchanged.

### 3. tmux helpers for the Conductor window (`internal/tmux`, new `conductor.go`)

Both take the server name as a parameter. Only `cmd/rk/conductor.go` names the home server, so tests can run the helpers against a test socket.

- **Find.** List the server's panes (`list-panes -a`) with window id, `@rk_win_role`, pane id and pane index, and return the first window whose role is `conductor`, with that window's lowest-index pane. No name fallback: the operator's exact-name fallback exists only for fab's legacy convention, and the Conductor has no legacy. The parse is a pure function with its own unit test.
- **Launch.** Follow `LaunchOperatorRunWindow` (`internal/tmux/operator_run.go`), which already solves "no unmarked window can exist":
  1. `ensureSessionCapturingPlaceholder(ctx, prefix, ConductorSessionName)`.
  2. One tmux invocation: `new-window -d` in `=_rk-conductor:` named `conductor`, rooted at the working directory, running the shell string, chained with `set-option -w @rk_win_role conductor` aimed at the window by exact name. The role is stamped in the same invocation as the creation, so a launcher killed between the two cannot leave an unstamped agent.
  3. On failure, kill any window of that name under a fresh bounded context.
  4. Kill the placeholder window tmux created with the session, so the session holds only the Conductor and stays hidden.
  The argv builder is a pure function with its own unit test. Unlike a run window, this window keeps the shell tail (`riff.SkillPaneCommand` composes it): the pane drops to a shell when the agent exits, as the operator's does. `remain-on-exit` is not touched.

### 4. The command: `rk conductor [--json]` (`cmd/rk`, new `conductor.go`)

Registered at the root beside `operatorCmd`. It takes no positional arguments and one flag, `--json`. There is no `-L`, `--dir` or `--workers`.

Steps, in order:

1. **Daemon gate.** If the rk daemon is not running, stop before any tmux call that could create a server: exit 1 with a message that says the daemon is not running and how to start it. This is the precedent of the other sessions that live on the `rk-daemon` socket (`internal/daemon/ghhooks.go`, `openaimcp.go`: "a spawn on an rk-daemon socket with no daemon would birth a tmux server of its own"). Use the same probe they use and match the start command the CLI currently advertises.
2. **Working directory.** `<state home>/conductor` (`apphome.StateDir()` joined with `conductor`, normally `~/.local/state/hexokit/conductor`), created with mode `0700` if missing.
3. **Lock.** Open that directory and take `filelock.Exclusive` on it, bounded by the setup context. The lock is held from the probe to the end of the launch and released by closing the descriptor, so a launcher that dies mid-creation cannot strand it. This is how concurrent launches resolve to one: the loser waits, then finds the winner's window in step 4.
4. **Find.** Run the find helper on the home server. On a hit: release the lock, print the receipt with `created: false`, exit 0. Nothing is typed into an existing Conductor and no tmux client is switched.
5. **Resolve the agent**, by the same rules as the operator:
   - preset: `riff.ResolveAgentPreset(ctx, "", <home server>, tmux.ConductorSessionName, "")`. The hidden session never carries its own option, so in practice this is the server's.
   - launcher: `riff.ResolveAgentOr(ctx, "", riff.RoleOrchestrator, riff.DefaultRole, preset)`: gig's `orchestrator` role, the `session` role on older gig releases, and the default launcher when lookup fails. The repo root is empty because the working directory is not a repository.
   - Use the operator's bounded lookup (`resolveOperatorAgent`, with the same reserve so the window can still be created when the lookup times out).
6. **Launch** with `riff.SkillPaneCommand(agent.Launcher, "")`. The kickoff is typed after boot, never passed as a positional prompt.
7. Release the lock. Print the receipt with `created: true`.
8. **Kickoff**, outside the lock, through `deliverAgentKickoff` with the operator's server-mode options: `operatorServerDeliverDeadline` (60 s), `WaitThroughWalls: true`, `IsGone: isPaneGoneErr`. The text is a named constant:

   ```
   Run `rk skill conductor` and follow its output as your Conductor skill for this session. If the command fails, tell the user and stop.
   ```

   A delivery miss never fails the command (exit stays 0). It prints to stderr what to paste and where, followed by the machine-readable line the operator already emits and cron's respawn log already parses (`internal/cron/respawn.go`, `kickoffUndeliveredMarker`):

   ```
   kickoff: undelivered reason=<parked|narrow|gone|timeout|send-error> prompt="<kickoff>" dir="<working directory>"
   ```

Time budget: reuse the operator's (`operatorSetupTimeout` 15 s for steps 1–7, then 60 s readiness and 10 s delivery). The total of 85 s stays under `cron.DefaultRespawnTimeout` (90 s). That matters because M6 uses `rk conductor` as the respawn argv of a cron entry.

**Receipt.** With `--json`, exactly one document on stdout in the standard envelope:

```json
{"ok": true, "result": {"server": "rk-daemon", "window": "@5", "pane": "%7", "created": true}}
```

On a hit, `pane` is the window's lowest-index pane. Without `--json`, two lines on stdout (final wording is the implementer's; the Before/After transcript records it):

```
Started the Conductor: window @5, pane %7 on rk-daemon.
Open it: http://127.0.0.1:3000/rk-daemon/5
```

and on a hit `Conductor already running: window @5, pane %7 on rk-daemon.` with the same second line. The URL is `resolveOrigin(ctx)` (`cmd/rk/origin.go`) plus `/<server>/<window id without @>`, which is the Terminal route's shape (`app/frontend/src/router.tsx`).

**Exit codes**, as the operator's: 0 success (including an undelivered kickoff), 1 precondition failure (daemon not running), 2 usage error, 3 tmux subprocess failure. Under `--json` errors use the same envelope path as `runOperatorWithExitCode`.

**Seams.** Follow `operator.go`: package-level function variables for the daemon probe, the find and launch helpers, agent and preset resolution, the delivery, and the home server name, so `runConductor` is testable without tmux, gig or a daemon. The home server's production value is `daemon.ServerSocket` (`"rk-daemon"`).

**Help.** A `Long` text in the style of `rk operator`'s: what the Conductor is (one per machine; places and manages executions; the operator owns plan execution), where it lives, that the command is idempotent, the daemon precondition, what `--json` prints, and the exit codes.

### 5. Docs that ship with the code

- `README.md`: a row for `rk conductor` in the command table (beside `rk operator`, line 216) and a note beside line 245 that the Conductor also uses gig's `orchestrator` role.
- `docs/site/skill/mux.md` session-role list, and the synced embedded copy.
- `docs/specs/ui-state.md` line 448 lists the reserved session names; add `_rk-conductor`.
- `docs/specs/cli-layering.md`: add the verb wherever the root verbs are tabulated.
- Before changing help output, `README.md` or `docs/site/`, check the governing toolkit standards (`shll standards`, in particular `help-dump`, `readme-extraction` and `skill`), as the constitution requires.

### 6. Tests

Go, colocated, run through `just` recipes only:

- `internal/validate`: `ParseRole` rejects `conductor`, `ParseStoredRole` accepts it.
- `internal/tmux`: `roleCarriersToClear` leaves a `conductor` carrier alone; `SessionRole("_rk-conductor")`; the launch argv builder; the find parser (role match, no name match, lowest-index pane, no carrier). One test against a real tmux server on a test socket: after a launch the session holds exactly one window, it carries the role, and the placeholder is gone.
- `internal/sessions`: the hidden truth table for `_rk-conductor` (all-conductor is hidden; empty, mixed, and other session names are not), with the operator rows unchanged.
- `cmd/rk`: daemon down exits 1 before any tmux call; a hit prints `created: false` and delivers nothing; a create prints the receipt and delivers the kickoff once; a delivery miss exits 0 and prints the `kickoff: undelivered` line; the `--json` envelope has exactly the four keys; two concurrent runs against a real lock directory and a recording launch seam produce exactly one launch.
- Whatever the repo's command-surface and help-dump tests require for a new root verb.

Frontend: one Playwright e2e spec, with the intent comments the constitution requires, proving that a `_rk-conductor` session whose windows all carry the `conductor` role does not appear in the sidebar's session list. The rule is by session name on any server, so the spec can build the session on the rig's own tmux server.

**Isolation rule for every test and demo:** nothing may address the live `rk-daemon` socket. Anything that runs real tmux under that server name must have a private `TMUX_TMPDIR`; unit tests substitute the home-server seam with a test socket name.

### 7. Evidence

`app/backend/tests/demo/conductor.demo`, run with `just demo conductor --before`. The command list should show: `rk conductor` with no daemon (exit 1); starting a daemon inside the rig; `rk conductor --json` (created); the same again (not created); `rk mux sessions --all -L rk-daemon` (the `conductor` session role); `rk tab show` on the window (the role); a `rk cron add … --role conductor -L rk-daemon` entry to show the role is addressable; stopping the daemon. In the rig `claude` is a stub that exits, so the kickoff line will read `undelivered`; that is expected and the PR body says so. Before, the verb does not exist, which is the feature's absence.

The plan defers the dashboard recording to M7. The PR body states that, and reports the Playwright check from § 6.

### Changes to the proposed design

| Proposal in the plan | This intake | Why |
|---|---|---|
| "Its working directory is not a repository. Proposed: the user's home." | A dedicated directory, `<state home>/conductor`. Still not a repository. | M2 finding 4: Claude Code shows a trust dialog on every start in the home folder ("Yes lasts for this session only"), and a respawn into home (M5) would meet it again. Trust for any other directory persists once given. The state home is where the design record proposed the Conductor's files should live. The directory holds no state that rk reads; it also serves as the lock inode. |
| "finds or creates the one Conductor on this machine and returns to it" | Idempotent find-or-create that reports where the Conductor is (receipt, and a dashboard URL in the human output). No tmux client is switched. | The Conductor lives on `rk-daemon`; a user's tab is on another tmux server, and tmux cannot switch a client across servers. Its session is hidden until M7's board exists, so the URL is how the user reaches it meanwhile. |
| (not stated) | The daemon must be running; otherwise exit 1. | Every other session on the `rk-daemon` socket is gated this way, so that the launcher never gives birth to a tmux server on that socket by itself. A Conductor without a daemon also cannot be woken: the daemon's tick delivers its events. |
| "under a lock" (not specified) | `flock` on the Conductor's directory, held from probe to launch. | Stable inode, released when the process dies, already the repo's pattern (`internal/filelock`). |
| (not stated) | The window is created and role-stamped in one tmux invocation. | The operator's two-step create-then-stamp is covered by its radio write path, which the Conductor does not use. The run window's one-invocation pattern closes the gap outright. |
| "Kickoff points the agent at `rk skill conductor` (M6)" | Confirmed. The kickoff is a typed instruction with a fail-and-stop clause. M3 ships no skill topic. | The request says to implement only M3, and the topic is M6's whole deliverable. Until M6 merges, a new Conductor reports that the topic is missing and stops, instead of improvising the role. |

Confirmed without change: `rk conductor [--json]`; one Conductor per machine; the typed, launcher-owned role beside `operator-run`, outside the radio; its own hidden session on the home server; the operator's preset rules; the receipt's four fields.

### Settled at intake

**1. Does `rk agent setup` install a `/conductor` pointer, as it does for the operator? — No.**

- The `/operator` pointer is useful because any tab can become the operator: the chat skill marks its own window with `rk role operator`. The Conductor's role is launcher-owned and cannot be set that way. A `/conductor` command typed in an ordinary tab would load the Conductor's instructions into an agent that is not the Conductor, on the wrong tmux server, and that no event will ever reach.
- The pointer's other use is to shorten the kickoff. The plain instruction does the same job and is already the operator's fallback.
- Adding the pointer later is additive. Removing a skill file that has been placed in users' home directories is not free.

**2. Does the launcher get an MCP row now or later? — Later.**

- Nothing in this plan (M1–M7) calls the launcher over MCP. The plan is one machine; `--host` and MCP calls between Conductors belong to the plan after it, which will also decide what inputs a remote start needs.
- Adding a tool later is additive. Removing or reshaping a published tool breaks clients.
- Until then `rk conductor --host <remote>` fails with the existing message for a verb that has no tool (`"conductor" cannot run on another machine (no MCP tool runs it)`), which is accurate.

### Not in this change

- The skill topic `rk skill conductor`, its row in the core bundle's topic index, and MCP's `skillTopicIDs` (M6).
- The Conductors and Operators boards, and any dashboard affordance for the Conductor (M7).
- Cron delivery to another tmux server (M1), the operator request template (M4), restart of an idle target (M5).
- A guard on the user-facing role write paths. `rk role clear` run inside the Conductor's window, or a role write to it through the window-options API, can still remove or replace the role, as they can for an `operator-run` window today. The result is visible and recoverable: the session stops being hidden, and the next `rk conductor` starts a new one.
- Recovery after `rk daemon restart --full` or a reboot (M2 finding 5). The next `rk conductor`, or a cron entry with `--if-absent respawn`, starts a new one.
- A Conductor window whose agent has exited still counts as present, as the operator's does.
- Teaching the readiness classifier about Claude Code's trust dialog (M2 finding 4 notes `--ready` misreads it). On the first start in the new directory the dialog can appear once; the kickoff then reports undelivered with the text to paste, and later starts are clean.

## Affected Memory

- `run-kit/conductor`: (new) The Conductor on one machine: what `rk conductor` does, the home server, the `_rk-conductor` session, the launcher-owned role, the working directory and lock, agent resolution, the kickoff and its undelivered line, the receipt and exit codes, and what a restart does to it
- `run-kit/tmux-sessions`: (modify) The `_rk-conductor` session, the `conductor` session role, the generalised hidden rule, and launcher-owned roles sitting outside the role radio
- `run-kit/architecture/cli`: (modify) The new root verb `rk conductor`
- `run-kit/daemon-lifecycle`: (modify) `_rk-conductor` joins the sessions that live on the `rk-daemon` socket beside the daemon's own: it survives a plain restart and is killed by `--full`
- `run-kit/configuration`: (modify) The state home gains the `conductor/` directory (a working directory and lock inode, holding no state rk reads)
- `run-kit/api-and-sockets`: (modify) The sessions payload reports role `conductor` and `hidden` for the Conductor's session; the window-options POST still rejects the value

## Impact

- **Backend, new:** `cmd/rk/conductor.go` (+ test), `internal/tmux/conductor.go` (+ test).
- **Backend, modified:** `internal/validate/validate.go` (role constant, stored-role parse), `internal/tmux/tmux.go` (session name constant, radio clear, `RoleOption` comment), `internal/tmux/session_facts.go` (session role), `internal/sessions/sessions.go` (hidden rule and the `Hidden` field comment), `cmd/rk/root.go` (registration), `cmd/rk/mux_sessions.go` (help text), and the embedded `cmd/rk/skill/mux.md`.
- **Frontend:** no source change expected. One new e2e spec. The comment on `hidden` in `src/types.ts` may be updated to name both sessions.
- **Docs:** `README.md`, `docs/site/skill/mux.md`, `docs/specs/ui-state.md`, `docs/specs/cli-layering.md`.
- **Evidence:** `app/backend/tests/demo/conductor.demo`.
- **Not touched:** `rk role`, `api/windows.go`, `internal/mcp/policy.go`, `cmd/rk/agent_setup*.go`, `cmd/rk/skill.go`, `internal/cron`, `internal/snapshot` (recovery never offers `rk-daemon`), `api/auto_name.go` and `api/pr_nudge.go` (no operator on `rk-daemon`, and the Conductor's directory has no PR).
- **Constitution:** I (argv-slice exec with timeouts; the launcher string stays riff's one documented shell exception), II (nothing new is held by the daemon; the role lives in tmux), VI (the Conductor is in tmux and survives the daemon). No new route, no new settings key, no new HTTP endpoint.
- **Other steps of the plan:** M1, M5 and M6 can address `--role conductor` once this merges. M6 uses `rk conductor` as a respawn argv; the 85 s budget and the `kickoff: undelivered` line are kept for that. M7 reads the role from the sessions payload.

## Open Questions

None blocking. Two things the reviewer of this intake may want to change, both cheap to change now:

- The working directory's location (`<state home>/conductor`), if another place is preferred.
- Whether the user-facing role write paths should refuse to clear or replace a launcher-owned role (left out here to keep M3 to its section).

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Scope is M3 only: no skill topic, no boards, no cron, operator-request or MCP changes | The request says "implement only the M3 section"; the plan gives the rest to M1 and M4–M7 | S:95 R:85 A:95 D:95 |
| 2 | Certain | The home server is `rk-daemon`, fixed; the command has no `-L` | The plan's M2 result ends "`rk-daemon` is the Conductor's home", and the request says the home is whatever that result says | S:95 R:70 A:95 D:90 |
| 3 | Certain | `conductor` is a typed, stored-only `Role` constant beside `operator-run`: `ParseRole` rejects it, `ParseStoredRole` accepts it, and the radio clear skips it | The plan's proposed design, confirmed; M2 finding 2; the code-quality rule for closed sets | S:90 R:75 A:90 D:85 |
| 4 | Certain | The window lives in its own session `_rk-conductor`, with session role `conductor` and a content-conditional hidden rule like the operator's | The plan's proposed design, confirmed; M2 findings 1 and 3 | S:85 R:75 A:85 D:80 |
| 5 | Confident | Working directory is `<state home>/conductor`, not the user's home; no constitution amendment, since the directory holds no state rk reads | Changes the proposal because of M2 finding 4 (trust dialog on every start in home). The design record proposed the state home for the Conductor's files | S:60 R:80 A:60 D:50 |
| 6 | Confident | The daemon must be running; otherwise exit 1 before any tmux call | Precedent of every other session on the `rk-daemon` socket (`ghhooks.go`, `openaimcp.go`); the daemon's tick is what wakes the Conductor | S:40 R:85 A:80 D:70 |
| 7 | Confident | "Returns to it" means an idempotent receipt plus a dashboard URL in the human output; no tmux client is switched | tmux cannot switch a client across servers, and the session is hidden until M7 | S:45 R:90 A:60 D:50 |
| 8 | Confident | One Conductor is guaranteed by `flock` on the Conductor's directory, held from probe to launch, and by creating the window already role-stamped in one tmux invocation; the kickoff runs outside the lock | The plan says "under a lock"; `internal/filelock` and `LaunchOperatorRunWindow` are the repo's patterns for each half | S:65 R:85 A:82 D:70 |
| 9 | Confident | The singleton probe matches the role only (no name fallback); a window whose agent has exited still counts as present | The operator's name fallback is for a legacy convention the Conductor does not have; the exited-agent behaviour matches the operator's | S:50 R:80 A:70 D:60 |
| 10 | Certain | The agent resolves as the operator's does: gig `orchestrator`, then `session`, then the default launcher; preset ladder aimed at `_rk-conductor` | The plan says it outright: "The agent launcher resolves through the same preset rules as the operator's" | S:85 R:85 A:85 D:80 |
| 11 | Confident | The kickoff is a typed plain instruction naming `rk skill conductor`, with a fail-and-stop clause; M3 ships no stub topic | The plan points the kickoff at M6's topic; shipping a stub would be M6's work. Until M6 merges the agent reports the missing topic and stops | S:65 R:85 A:65 D:55 |
| 12 | Confident | Settle 1: `rk agent setup` installs no `/conductor` pointer | The plan hands this point to the intake. The role is launcher-owned, so a slash command any tab can type would load the instructions into a non-Conductor. Adding it later is additive | S:55 R:85 A:70 D:65 |
| 13 | Confident | Settle 2: no MCP row for the launcher in this change | The plan hands this point to the intake. Nothing in M1–M7 calls the launcher over MCP; the between-machines plan will define the inputs. Adding a tool later is additive, removing one is breaking | S:55 R:85 A:65 D:60 |
| 14 | Certain | The CLI surface is the plan's: `rk conductor [--json]` with no other flag; receipt `{server, window, pane, created}` in the standard envelope; exit codes 0/1/2/3 as the operator's; a missed kickoff exits 0 and prints the `kickoff: undelivered reason=` line | The plan gives the signature and the four receipt fields; cron's respawn log already parses that line, and M6 uses `rk conductor` as a respawn argv | S:85 R:80 A:85 D:85 |
| 15 | Confident | The user-facing role write paths are not guarded against clearing or replacing the `conductor` role | Same exposure as `operator-run` today; the outcome is visible and recoverable; the request limits the work to M3's section, and a guard can be added later without breaking anything | S:45 R:85 A:60 D:50 |
| 16 | Certain | Evidence is a CLI transcript (`conductor.demo`, Before/After); tests and demos never address the live `rk-daemon` socket | The plan names CLI transcripts for M3; the constitution forbids verification against a live instance | S:85 R:85 A:90 D:85 |
| 17 | Confident | One Playwright e2e spec covers the hidden session; the dashboard recording waits for M7 | The hidden flag is a backend change visible in the UI, which the constitution says to verify with Playwright; the plan defers the recording to M7 | S:55 R:85 A:70 D:60 |

17 assumptions (7 certain, 10 confident, 0 tentative, 0 unresolved).
