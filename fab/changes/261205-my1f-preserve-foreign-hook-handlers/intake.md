# Intake: keep foreign hook handlers when installing or removing rk hooks

**Change**: 261205-my1f-preserve-foreign-hook-handlers
**Created**: 2026-12-05

## Origin

One-shot `/fab-new` invocation:

> Execute steps H1 to H4 of the plan at fab/plans/sahil/26-12-05-hook-handler-preservation.md (repo-relative; on main since 04f6be4a). Read the whole plan first: its 'Base' and 'Check before landing' sections bind you. Then do H1-H4 as one new PR from main: port the listed files and hunks from PR #1261's head (port the hunks, a cherry-pick will not apply), do checks 1-3 with the tests they call for, run the H3 checks, and open the PR as H4 describes. Keep Ashish as the commit author of the ported code. Do not do H5: asking Ashish to rebase #1261 is a user action after merge.

The plan doc (`fab/plans/sahil/26-12-05-hook-handler-preservation.md`) is the binding source. Its
steps:

| # | Step |
|---|---|
| H1 | Branch from main, port the files above |
| H2 | Checks 1–3, with the tests they call for |
| H3 | `just lint`, `just test-backend` |
| H4 | PR: `fix: keep foreign hook handlers when installing or removing rk hooks`. `No recording: CLI setup behavior, no UI change` |
| H5 | After merge, ask Ashish to rebase #1261 — **out of scope, user action** |

Facts established while preparing this intake (the apply agent need not redo them, but must not
contradict them):

- PR #1261 (`261204-vxpj-coordinator-rollout`, GitHub author `ashish-kumar-noon`, OPEN, same-repo,
  base `261204-j9h0-coordinator-runtime`) is fetched locally as **`refs/pr/1261`** = `859a28df`.
  Its merge base with main is `2abbdde8`. main (`04f6be4a`) has not touched
  `app/backend/cmd/rk/agent_setup.go`, `doctor.go` or `docs/memory/run-kit/agent-state.md` since
  that merge base, so the "before" side of every #1261 hunk for those files equals main.
- The fix lives in commit `f098c80e` ("Recognize complete managed hook commands in mixed groups",
  author date `2026-12-05T05:00:54+05:30`); the memory wording is in `a1479aa1`.
- #1261's commits carry a placeholder git identity, `builder-b <builder-b@example.invalid>`, which
  GitHub maps to no account. Ashish's real identity on main, verified through the GitHub API to map
  to login `ashish-kumar-noon`, is **`ashish kumar <ashish.kumar@noon.design>`**.
- The current branch is at main's tip (`04f6be4a`), tree clean.

## Why

A harness settings file (`~/.claude/settings.json`, codex `hooks.json`, gemini `settings.json`)
groups hook handlers: one matcher group holds a `hooks[]` array. On main, `removeRkEntries`
(`app/backend/cmd/rk/agent_setup.go`) drops a **whole group** when any handler in it carries an rk
marker, and a handler counts as rk's when its command merely *contains* one of three marker
substrings (`@rk_agent_state`, `" agent-hook "`, `" agent hook "`). So:

- a user's or another tool's handler that shares a group with rk's is deleted on every
  `rk agent setup` and on `--uninstall`;
- a user command that wraps or mentions rk's hook is treated as rk's and removed.

That is silent data loss in a user-global config file the installer promises to leave alone
("all other settings and non-rk hooks preserved"). The fix already exists inside #1261, but #1261
is stacked on three other PRs and mixes the fix with the coordinator rollout, so it cannot land
soon. Lifting the fix out lets it land on its own; #1261 then drops these hunks on rebase (H5).

## What Changes

### 1. Port from `refs/pr/1261` (H1) — one commit, authored by Ashish

Port the hunks by hand (a cherry-pick of `f098c80e` will not apply: it builds on the rollout
commit before it).

| File | What to take |
|---|---|
| `app/backend/cmd/rk/agent_setup_ownership.go` | Whole file, verbatim (`git show refs/pr/1261:app/backend/cmd/rk/agent_setup_ownership.go`, 75 lines) |
| `app/backend/cmd/rk/agent_setup_ownership_test.go` | Whole file, verbatim (44 lines) |
| `app/backend/cmd/rk/agent_setup.go` | Only: the `rkHookMarker` comment, the `mergeHooks` doc-comment line, the `unmergeHooks` guard, `removeRkEntries`, `isRkEntry` comment, `rkEntryCommands` |
| `docs/memory/run-kit/agent-state.md` | Only the hook-ownership wording (four hunks, below) |

**Leave out** of `agent_setup.go`: the `--coordinator` and `--coordinator-records` flags,
`coordinatorSetupPreview`, the `consent.preview` field, every `cons.preview` branch
(`authorizeWrite`, `applyAgentHooks`), the `pointerSkill` loop / `coordinatorPointer`, the
`agentSetupLong` `/coordinator` sentence, and the two comment tweaks that mention "the pointer" /
"shared pointer installer". Reference diff: `git diff 2abbdde8 refs/pr/1261 -- app/backend/cmd/rk/agent_setup.go`.

The `agent_setup.go` hunks to port, exactly as they stand at `refs/pr/1261`:

```go
// rkHookMarker names the option old inline state hooks wrote. Ownership is
// determined from the whole command by rkHandlerCommand.
const rkHookMarker = tmux.LegacyAgentStateOption
```

```go
// mergeHooks ... It is idempotent: for each (event, matcher) it first
// removes existing rk-owned handlers
// from that event's array, then appends the fresh rk entry ...
```

```go
	for event, v := range hooksRoot {
		groups := asSlice(v)
		if len(groups) == 0 {
			continue
		}
		arr := removeRkEntries(groups)
```

```go
// A matcher group may contain both managed and user-authored handlers.
func removeRkEntries(arr []any) []any {
	var out []any
	for _, raw := range arr {
		entry := asMap(raw)
		handlers := asSlice(entry["hooks"])
		var user []any
		for _, h := range handlers {
			if _, owned := rkHandlerCommand(h); !owned {
				user = append(user, h)
			}
		}
		switch {
		case len(user) == len(handlers):
			out = append(out, raw)
		case len(user) > 0:
			entry["hooks"] = user
			out = append(out, entry)
		}
	}
	return out
}

// isRkEntry reports whether a hook group contains a managed handler.
func isRkEntry(entry map[string]any) bool {
	return len(rkEntryCommands(entry)) > 0
}

// rkEntryCommands returns recognized installer commands for doctor's generation check.
func rkEntryCommands(entry map[string]any) []string {
	if entry == nil {
		return nil
	}
	var cmds []string
	for _, hv := range asSlice(entry["hooks"]) {
		if cmd, owned := rkHandlerCommand(hv); owned {
			cmds = append(cmds, cmd)
		}
	}
	return cmds
}
```

The constants `rkHookMarkerAgentHook` and `rkHookMarkerAgentHookFamily` stay: `doctor.go` and
`agent_setup_markers.go` still use them. If the port leaves a comment that is now false (for
example the "it reads `rkEntryCommands`" claim, or a comment elsewhere in `agent_setup.go` saying
"isRkEntry matches all three markers"), correct it to present truth in the follow-up commit, not
in Ashish's commit.

`docs/memory/run-kit/agent-state.md` — take only these four hunks from
`git diff 2abbdde8 refs/pr/1261 -- docs/memory/run-kit/agent-state.md`:

1. The paragraph starting "This is still the **third-generation** form by marker" → the one-line
   "The single-path and two-path wrappers are both third-generation installer commands. …"
2. The "**Idempotent**" / "rk-owned entries are identified by `isRkEntry`" / "`--uninstall` runs
   `unmergeHooks`" bullets → the two bullets "For Claude, Codex and Gemini, setup matches
   individual handlers against complete installer commands. …" and "Setup removes managed handlers
   once per touched event, …".
3. "The third-generation `isRkEntry` marker (`" agent hook "`) matches it, …" → "Setup recognizes
   the complete stamp wrapper during reinstallation and removal."
4. In the design-decision paragraph: "A marker-keyed idempotent merge (JSON entries for hooks, a
   marker-delimited region for the PATH block) is the only way …" → "Matching complete nested JSON
   hook commands and delimiting owned PATH blocks preserve user additions across installation and
   removal."

Do **not** take: the frontmatter `description` change, the Principle X paragraph rewrite, the
13-field `paneFormat` edit, or the "Current context usage" section — those belong to the stack
below #1261. Replace the `(vxpj)` change tags in the ported wording with this change's id `(my1f)`.

**Commit**: exactly one commit holds the ported material, created with

```
git commit --author="ashish kumar <ashish.kumar@noon.design>" --date="2026-12-05T05:00:54+05:30"
```

Subject: `fix: recognize complete managed hook commands in mixed groups`. Body: one line saying it
is ported from #1261 (`f098c80e`, `a1479aa1`). It must build and pass `go vet` on its own, so any
existing test on main that the port breaks is adjusted in this same commit only as far as needed
to compile and pass; everything else goes in the follow-up commit(s) under the session's own git
identity. Do not rewrite this commit's author later (no squash into a Sahil-authored commit, no
`--amend --reset-author`).

### 2. Check 1 — every shipped wrapper is recognised (H2)

Ownership moves from "contains a marker" to "equals a known wrapper". A missed form is no longer
cleaned up: setup would leave the old hook and add the new one (two state writes per event).

The history walk is done. Every form the installer ever wrote, with the first release tag that
carried it:

| # | First tag (commit) | Form | Recognised by |
|---|---|---|---|
| 1 | v2.5.7 (`e458bac3`) | `sh -c '[ -n "$TMUX_PANE" ] \|\| exit 0; tmux set-option -pt "$TMUX_PANE" @rk_agent_state "<state>:$(date +%s)" 2>/dev/null \|\| true'` | `legacyOwnedHook` |
| 2 | v2.5.10 (`4c796713`) | same, payload `"<state>:$(date +%s):$PPID"` | `legacyOwnedHook` |
| 3 | v2.5.11 (`21f99756`) | same guard, then `p=$PPID; i=0; while … "claude" …; tmux set-option … "<state>:$(date +%s)${p:+:$p}"` | `legacyOwnedHook` (`legacyPIDWalk`) |
| 4 | v2.5.12 (`d201be46`) | `sh -c '[ -n "$TMUX_PANE" ] \|\| exit 0; "<abs>" agent-hook --agent <name> <state> 2>/dev/null \|\| true'` | `delegatedOwnedHook` |
| 5 | v3.15.3 (`75a84e08`) | form 4 with `/bin/sh` | `delegatedOwnedHook` |
| 6 | v3.16.23 (`d6480436`) | `/bin/sh -c '… "<abs>" agent hook --agent <name> <state> 2>/dev/null \|\| true'` | `agentStateHookCommand("", …)` |
| 7 | v3.19.32 (`3805335c`) | `/bin/sh -c '[ -n "$TMUX_PANE" ] && "<abs>" agent hook --agent <name> <state> 2>/dev/null; echo "{}"'` | `agentStateHookCommandJSON("", …)` |
| 8 | v3.20.7 (`08e83a39`) | two-path variants of 6 and 7 (current) | both generators |

Supporting facts: the ancestor walk (form 3) shipped only while `claude` was the sole registry
entry, so hard-coding `claude` in `legacyPIDWalk` is right. `validateHookPath` has rejected empty,
relative and shell-unsafe paths since form 4's first release, so the `"(/[^"]+)"` path capture
misses nothing. `--agent` carried the `comm` literal (`claude` only) until `3805335c`, then the
provider token; `agentRuntimeForName` resolves both name spaces and all seven providers
(`claude codex gemini copilot kimi opencode agy`) are still registered. The only state tokens ever
written are `active`, `waiting`, `idle`, `stamp`.

Result: **no released form is missing.** The work left is the test the plan calls for. The ported
test builds forms 6–8 from the *current* generators, so a future wrapper change would silently
drop a shipped form out of recognition. Add a table test to
`agent_setup_ownership_test.go` whose cases are **frozen string literals copied verbatim from the
release commits above** (not built from `agentStateHookCommand*`), one case per form, named with
its tag (e.g. `v2.5.7 inline`), covering each state token that form shipped with and, for the
delegated forms, more than one provider. Each must be owned per `rkHandlerCommand`.

### 3. Check 2 — mixed-group tests (H2)

#1261 exercises the mixed-group path only inside `coordinator_rollout_test.go`, which stays
behind. Add cases to `app/backend/cmd/rk/agent_setup_test.go`, driven through the real installer
entry points the neighbouring tests use (not just `removeRkEntries` in isolation):

- **Install** into a settings file whose group for an rk-touched event holds a foreign handler
  alongside nothing else, and one whose group holds a foreign handler plus an rk handler of an
  older generation.
- **Rerun** setup on the result.
- **Uninstall**.

After each step assert: the foreign handler survives byte-for-byte, it keeps its position (index
within its group's `hooks[]`, and the group's index within the event array), and the group's other
keys survive (`matcher`, plus an arbitrary extra key such as `"description"`). After a rerun there
is exactly one rk handler set (no duplicates); after uninstall there are none, and a group that
held only rk handlers is gone while the mixed group remains. Also cover: a user command that
wraps or mentions an rk wrapper (prefix, suffix, and a command that only reads
`@rk_agent_state`) survives all three steps; and `unmergeHooks` leaves a pre-existing empty event
array (`"Stop": []`) as it found it.

### 4. Check 3 — doctor (H2)

Run the agent-hooks doctor row (`agentHooksCheck` / `jsonHooksStatus` in
`app/backend/cmd/rk/doctor.go`) against settings holding each generation (forms 1–8) and against a
user-wrapped command, and confirm the classification is right. Add these as cases in
`doctor_test.go`.

**Known finding to verify first.** The plan says doctor "reads `rkEntryCommands`". On main and in
#1261 it does not: `jsonHooksStatus` collects *every* `command` string under the hooks root
(`walkJSONCommands`) and classifies each by marker substring (`classifyHookGeneration`). #1261
does not touch `doctor.go`. After the port, doctor and setup therefore disagree about
user-authored commands:

- a user command that mentions `@rk_agent_state` or `" agent-hook "` is counted as a stale gen-1 or
  gen-2 rk entry, so the row **fails** with "re-run `rk agent setup` to replace them" — which setup
  no longer does, so the failure can never be cleared;
- a user command that wraps the gen-3 wrapper is counted as an rk install (`installed` with no rk
  handler present) and has its embedded path checked.

If the tests confirm this, fix it with the smallest change that makes doctor agree with setup: in
the JSON-hooks path, classify a command only when setup owns it
(`legacyOwnedHook(cmd) || delegatedOwnedHook(cmd)`; reuse the ownership functions, do not
duplicate them). Generation numbering, the stale/dangling hints and the `kindMarkerFile` /
`kindMarkerBlock` paths (copilot, opencode, kimi — whole-file and block ownership, unchanged by
this port) stay as they are. agy's named-hooks document goes through the same JSON walk and its
`run-kit` entry uses the JSON wrappers (forms 7–8), which `delegatedOwnedHook` recognises; the
tests must show it still classifies as installed. Expected classification after the fix: forms
1–3 → generation 1 (fail, stale), 4–5 → generation 2 (fail, stale), 6–8 → generation 3
(installed; single-path note for 6–7); any user-wrapped command → ignored. Update existing doctor
test fixtures that use non-installer strings as "rk hooks" (for example `doctor_test.go`'s
`tmux set-option -pt "$TMUX_PANE" @rk_agent_state "active:1"`, which `bareLegacyStateSet`
matches) only where the new rule requires it.

This doctor change and all tests from checks 1–3 go in commits under the session's git identity,
after Ashish's commit.

### 5. H3 — verification

`just lint` and `just test-backend` from the repo root, both passing, output quoted in the PR's
test plan. Run `go vet` and the `cmd/rk` package tests after Ashish's commit alone too.

### 6. H4 — the PR

- One new PR from this branch into `main`. Not stacked on, and not a retarget of, #1261.
- Title exactly: `fix: keep foreign hook handlers when installing or removing rk hooks`
- Body must contain the line `No recording: CLI setup behavior, no UI change`, state that the fix
  is lifted from #1261 by `@ashish-kumar-noon` (written so it credits without re-assigning work —
  H5, the rebase request, is the user's to send after merge and must not be posted), summarise the
  three checks and their results, and call out the doctor change as the one addition beyond the
  port.
- Do not comment on, edit, close or push to #1261.

## Affected Memory

- `run-kit/agent-state`: (modify) hook ownership is decided per handler against complete installer
  commands; mixed groups keep foreign handlers, matcher and other keys; `unmergeHooks` leaves empty
  event arrays alone; doctor's JSON-hooks row classifies only setup-owned commands. The four
  wording hunks from #1261 are ported in the apply stage (Ashish's commit); hydrate adds the doctor
  wording and anything the port's wording misses.

## Impact

- `app/backend/cmd/rk/agent_setup.go` — `removeRkEntries`, `rkEntryCommands`, `isRkEntry`,
  `unmergeHooks`, comments. Callers: `mergeHooks`, `unmergeHooks`, `countRkEntries` (the consent
  summary's "replaces N existing rk-owned entries" count now counts groups holding an owned
  handler).
- `app/backend/cmd/rk/agent_setup_ownership.go` (new), `agent_setup_ownership_test.go` (new).
- `app/backend/cmd/rk/agent_setup_test.go`, `doctor_test.go` — new cases; existing fixtures that
  relied on substring ownership may need to become real installer forms.
- `app/backend/cmd/rk/doctor.go` — `jsonHooksStatus` classification gate (only if check 3 confirms
  the finding).
- `docs/memory/run-kit/agent-state.md`; check `docs/specs/agent-state.md` and
  `docs/site/agent-hooks.md` for a statement of the old substring rule and correct it if present.
- Unchanged: `agent_setup_markers.go` (`markerFileOwned` whole-file ownership for copilot/opencode,
  kimi's marker block, agy's named key), the hook wrappers themselves, the CLI surface. No
  frontend, no API, no new dependency.
- User-visible behaviour: `rk agent setup` and `--uninstall` stop deleting foreign handlers and
  user-wrapped commands. A hand-edited rk wrapper is now the user's: setup leaves it and installs
  a fresh one beside it.

## Open Questions

None blocking.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Scope is H1–H4 as one new PR from main; H5 is not done and nothing is posted to #1261 | Stated verbatim in the request and the plan | S:95 R:80 A:95 D:95 |
| 2 | Certain | Port by hand from `refs/pr/1261`; take exactly the files and hunks in the plan's Base table, leave the coordinator code out | Plan's Base section binds; the leave-out list is explicit | S:95 R:85 A:90 D:90 |
| 3 | Confident | The ported commit is authored `ashish kumar <ashish.kumar@noon.design>` with `f098c80e`'s author date, not #1261's placeholder `builder-b <builder-b@example.invalid>` | "Keep Ashish as the commit author" means Ashish gets authorship; the PR commits' literal identity maps to no GitHub account, while this identity is the one GitHub ties to `ashish-kumar-noon` on main. Reversible before merge with one `--amend --author` | S:70 R:75 A:80 D:65 |
| 4 | Confident | Tests and the doctor fix are separate commits under the session's identity, after Ashish's commit | "Keep Ashish as the commit author of the ported code" scopes his authorship to the port; the additions are not his work | S:75 R:85 A:80 D:75 |
| 5 | Certain | Check 1 finds no missing released form; the deliverable is a frozen-literal test per released form | History walk over all 31 commits touching the installer, cross-checked against release tags, registry names, state tokens and path validation | S:85 R:90 A:90 D:85 |
| 6 | Confident | If check 3 confirms doctor misclassifies user-wrapped commands, fix `jsonHooksStatus` in this PR by gating classification on setup's ownership functions | The plan requires confirming "the classification is still right"; landing the port alone would add a doctor failure whose hint cannot clear it. The fix is a few lines reusing the ported functions. It goes beyond the plan's file table, so the PR body calls it out | S:60 R:80 A:75 D:60 |
| 7 | Confident | `bareLegacyStateSet` and the `p=$PPID; ` + set form in `legacyOwnedHook` are ported as they stand although no release wrote them | Plan says take the file whole; they only widen what setup claims toward what main already claims by substring, so no regression against main | S:65 R:85 A:70 D:70 |
| 8 | Certain | PR title and the `No recording:` line are exactly as H4 gives them | Stated verbatim in the plan | S:95 R:90 A:95 D:95 |
| 9 | Confident | Ported memory wording swaps the `(vxpj)` change tags for `(my1f)` | The tag names the change that landed the behaviour on main; #1261 has not landed | S:55 R:95 A:80 D:75 |

9 assumptions (4 certain, 5 confident, 0 tentative, 0 unresolved).
