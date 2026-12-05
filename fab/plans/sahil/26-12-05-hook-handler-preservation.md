# Hook handler preservation — `rk agent setup` leaves other tools' handlers alone

> Plan doc, written 2026-12-05 from a `/fab-discuss` session (branch `cosmic-serval`, base d816b4e8)
> that evaluated PRs #1257–#1261. The fix already exists inside **#1261**
> (`261204-vxpj-coordinator-rollout`, by ashish-kumar-noon). This plan lifts it out so it can land
> without the coordinator.

**Problem.** A harness settings file groups hook handlers: one matcher group holds a `hooks[]` array.
On main, `removeRkEntries` (`app/backend/cmd/rk/agent_setup.go`) drops a **whole group** when any
handler in it carries an rk marker, and a handler counts as rk's when its command merely *contains*
one of three marker substrings. So:

- a user's or another tool's handler that shares a group with rk's is deleted on every
  `rk agent setup` and on `--uninstall`;
- a user command that wraps or mentions rk's hook is treated as rk's and removed.

**The fix in #1261.**

- Removal is per handler. A mixed group keeps its matcher, metadata, order and the non-rk handlers;
  only a group left empty is dropped.
- Ownership is decided on the whole command (`rkHandlerCommand` in the new
  `agent_setup_ownership.go`): the command must equal a wrapper the installer itself would generate,
  across the inline, delegated and family generations. A command with anything before, after or
  inside the wrapper belongs to the user.
- `unmergeHooks` leaves an event's empty array as it found it.

---

## Base: a new PR from main, not #1261

#1261 sits on #1260, #1258 and #1257, and its `agent_setup.go` diff mixes this fix with the
`--coordinator` flags and the setup preview. main has not touched `agent_setup.go` since the stack's
merge base.

| File | What to take from `refs/pr/1261` |
|---|---|
| `app/backend/cmd/rk/agent_setup_ownership.go` | Whole file (new, 75 lines) |
| `app/backend/cmd/rk/agent_setup_ownership_test.go` | Whole file (new, 44 lines) |
| `app/backend/cmd/rk/agent_setup.go` | By hand: `removeRkEntries`, `rkEntryCommands`, `isRkEntry`, the `unmergeHooks` guard and the marker comment. Leave out `--coordinator`, `--coordinator-records`, `coordinatorSetupPreview` and the `cons.preview` branches |
| `docs/memory/run-kit/agent-state.md` | Only the hook-ownership wording |

Most of it is commit `f098c80e`, but that commit builds on the rollout commit before it, so a
cherry-pick will not apply; port the hunks. Keep Ashish as the commit author.

---

## Check before landing

1. **Every shipped wrapper is recognised.** Ownership moves from "contains a marker" to "equals a
   known wrapper". A form the list misses is no longer cleaned up: setup would leave the old hook in
   place and add the new one, giving two state writes per event, and `rk doctor`'s generation check
   (it reads `rkEntryCommands`) would stop seeing it. Walk the history of `agentStateHookCommand`,
   `agentStateHookCommandJSON` and the inline one-liners and confirm each released form is in
   `legacyOwnedHook` or `delegatedOwnedHook`. Add a test case per form found.
2. **Mixed-group tests are missing from the port.** #1261 exercises the mixed-group path inside
   `coordinator_rollout_test.go`, which stays behind. Add cases to `agent_setup_test.go`: install
   into a group that holds a foreign handler; rerun; uninstall; each keeps the foreign handler, its
   position and the group's other keys.
3. **Doctor.** Run the agent-hooks doctor row against settings holding each generation and against a
   user-wrapped command, and confirm the classification is still right.

## Steps

| # | Step |
|---|---|
| H1 | Branch from main, port the files above |
| H2 | Checks 1–3, with the tests they call for |
| H3 | `just lint`, `just test-backend` |
| H4 | PR: `fix: keep foreign hook handlers when installing or removing rk hooks`. Include Before/After CLI transcripts via `just demo <name> --before` with a command list in `app/backend/tests/demo/` for setup and removal. |
| H5 | After merge, ask Ashish to rebase #1261 so these hunks drop out of it |
