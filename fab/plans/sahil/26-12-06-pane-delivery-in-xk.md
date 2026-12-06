# Pane delivery in xk — one way to type into an agent's pane

> Plan doc, written 2026-12-06 from a `/fab-discuss` session in hexokit (branch
> `261206-lx0f-inject-delivery-robustness`). It tracks backlog item **[lx0f]** ("Delivery robustness — one
> task, two repos") across both repos it touches: **hexokit** (`xk`, also `rk`; this repo) and **fab-kit**
> (`~/code/sahil87/fab-kit`). The hexokit half is in flight as fab change
> `261206-lx0f-inject-delivery-robustness` (PR #1300). The fab-kit half is fab-kit change
> `261206-lx0f-pane-mechanics-via-rk-mux` (sahil87/fab-kit#761).
> Where a line number here disagrees with the code, the code wins.

**Status (2026-12-06, end of day).**

- hexokit: H1–H3 done. PR #1300 is ready for review with Before/After evidence for the five installed
  agents (all scenarios delivered and answered on the final code; Claude has no Before recording;
  Gemini is not installed and Antigravity is blocked at sign-in). Next: H4, merge and release.
- fab-kit: F1–F3 done ahead of the release, against stubs plus one live run on a private tmux socket
  with a binary built from #1300's head. sahil87/fab-kit#761 must not be released before the hexokit
  release: with an older `xk` its capability probe turns pane dispatch off (native, then headless).
- Open contract gap: `xk mux await --ready --json` gives no `reason` for a draft or an uncertain
  probe, and `xk mux send --json` gives none for a missing pane (the second predates #1300). fab maps
  `draft_present` to `parked` when it gets it and errors otherwise.

**Goal.** Typing a prompt into a tmux pane — readiness, paste, verified submit, capture, kill, process
inspection — lives in exactly one place: hexokit's injection engine (`app/backend/internal/inject`),
reached by people and tools through `xk mux …` and by the daemon in-process. fab-kit stops owning any
typing or probing code: `fab dispatch` keeps choreography (stage records, wait, restart, reap) and calls
`xk mux` for pane mechanics.

**Why.** Two separate implementations type into panes today, and both had the same weaknesses:

| | hexokit `internal/inject` (`Engine.Send`) | fab-kit `internal/pane/gate.go` (`Gate.Deliver`) |
|---|---|---|
| Paste | named buffer + bracketed `paste-buffer` | `send-keys -l` (typed) |
| Unsent draft already in the input | pasted after it and submitted with it | `C-u` clears it first (destroys it) |
| Submit verified by | any change of the captured frame | "screen changed within 800 ms" |
| Serialization | engine-wide mutex across all tmux servers | per dispatch record lock |
| Used by | dashboard send, operator queue/requests/chat, auto-name, PR nudge, cron, riff, `xk mux send`, agent kickoff, cron session respawn | `fab pane ready/deliver`, `fab dispatch open → ready → deliver` |

---

## Decisions (made with the user, 2026-12-06)

1. **Owner: hexokit, not gig.** gig resolves and starts agent CLIs and never touches tmux. Delivery
   needs tmux buffers, capture, copy-mode handling, per-pane locks shared in-process by the daemon's
   senders, and the `@rk_pane_agent_state` hooks hexokit installs. Moving per-CLI *screen facts*
   (paste-chip patterns, popup markers, composer layouts) into gig's CLI definitions as data is a
   possible later step; it is out of scope here (see `26-12-05-slim-xk-onto-gig.md` for the
   neighbouring gig work).
2. **Draft guard for every sender, no override.** A send never lands on top of text a person typed
   but did not submit: it is refused (`draft_present`) before anything is pasted.
3. **Unrecognized input box:** unattended senders hold (send nothing); interactive sends (dashboard,
   `xk mux send`) proceed as before.
4. **Submit verification needs positive evidence:** the input no longer holds the message, or the
   pane's agent state moved from a known non-active state to `active`. Anything else is `unverified`.
5. **Paste serialization is per tmux server.**
6. **`xk mux send --raw`** — a flag (not a new verb) that pastes with no echo check and no Enter, for
   plain shells and non-agent panes. Reports `pasted`.
7. **Test against every supported agent** (Claude, Codex, Gemini, OpenCode, Kimi, Antigravity,
   Copilot), live, on private tmux sockets.
8. **fab-kit: pane dispatch requires xk.** When xk is missing or too old, pane dispatch falls back to
   native (Agent-tool) dispatch. fab's rk-less raw-tmux arm is deleted, not ported (there is nothing
   to port: native dispatch never types into a pane).

Decisions taken during review (recorded in the change's `plan.md` § Design Decisions):

- **Fail closed instead of recognizing more** (review cycle 3). Erasing keys (`C-u`/backspace) are sent
  at most once and only over input the attempt itself staged; recovery after an unconfirmed Enter
  presses Enter once more over exactly-staged input and never clears or re-pastes (this supersedes the
  clear-and-re-paste recovery of `260830-nyvm`); the readiness sentinel is pasted only into a recognized
  empty input; panes without a recognized input (shells included) are classified without typing.
- **Codex input delimited by structure.** Codex shades its input area with a background fill, which
  tmux `capture -e` carries across lines; the input ends at the first unshaded row. Without a fill, the
  footer is the trailing group of non-empty rows after the last blank row (position, never text).
- **Bare `>` row** (also the shell continuation prompt): typed text on the cursor row is a draft for
  every sender; empty, it is an unrecognized input.

---

## hexokit half — change `261206-lx0f-inject-delivery-robustness` (PR #1300)

### Done

| Stage | State |
|---|---|
| intake, apply | done — engine draft guard, unattended hold, positive-evidence verification, per-server paste lock, `--raw`, 409 codes `draft_present` / `composer_unrecognized` / `composer_changed`, all callers threaded with `SendOpts{Submit, Unattended}` |
| review | **passed** after 3 pipeline rework cycles + 5 manual cycles (cycle 3 revised the requirements to the fail-closed rule above; cycles 5–8 by the sequencer). All 17 acceptance items met. Two Codex review workers (`gpt-6.2-astra`, "fast") degenerated into gibberish mid-turn and were killed; review now resolves to Claude opus |
| hydrate | done — `agent-send`, `agent-messaging`, `operator-actuation`, `pr-nudge`, `cron`, `architecture/cli` memory |
| spec | `docs/specs/cli-layering.md` § fab command surface + execution plan row 7 updated: fab's pane copies are deleted, pane dispatch requires rk, native fallback |
| evidence inputs | `app/backend/tests/demo/mux-send-delivery.demo` (CLI), `app/frontend/tests/demo/send-draft-conflict.demo.ts` (web, desktop + mobile), existing `agent-injection-matrix` (real agents) |
| live checks | private tmux, cwd under `$HOME`: Claude 2.1.332, Codex 0.174.0, Kimi 2.9.0, OpenCode 2.4.4, Copilot 1.0.121 — ready/deliver/draft refusal; Bash continuation case. Gemini CLI not installed; Antigravity 1.5.23 blocked at sign-in |

### Findings from the ship stage (2026-12-06; all resolved)

The ship worker's real-agent matrix (`just demo agent-injection-matrix`, through the **dashboard send
route**) found failures that the CLI live checks had missed. The ship worker was stopped (it shares the
worktree); its evidence was recorded on the old code and must be redone.

| Agent | Matrix result | Status |
|---|---|---|
| Codex, Copilot | all scenarios delivered + replied | ok |
| OpenCode | short send `409 composer_changed` | **fixed, uncommitted**: OpenCode wraps at border width − 5, not − 3 (measured live at 80/100/120 cols); regression `TestOpenCodeWrapWidth`; live 104-char wrapping send delivered + replied |
| Kimi | short send `409 composer_changed`, intermittent | **fixed, uncommitted**: with the browser terminal attached Kimi dims its whole box (border `SGR 2` + colour, then resets only the colour), so typed text carried `dim` and was read as a placeholder ("ghost") — the paste then never matched, and a typed draft could have read as empty. Dim text inside a dim box border is now read as typed (fail-closed: a placeholder is refused, never a draft sent). Regression `TestKimiDimBoxTextIsTyped` from the captured frame. Root cause found by temporarily logging the frame at `composer_changed` |
| Claude | short send `409` once | re-run on the current tree: all scenarios delivered + replied — not reproduced |
| CI | `TestSkillTopicsWithinLineBudget/mux` (151 > 150 lines) | **fixed and pushed** (`db7cc287`) |

### Steps (hexokit; H1–H3 done, H4–H5 open)

1. **H1** Re-run the matrix for every installed agent on the fixed tree (`DEMO_AGENTS=<agent> just demo
   agent-injection-matrix --desktop-only`, Kimi more than once — its failure was intermittent) until each
   delivers and replies.
2. **H2** Commit the OpenCode and Kimi fixes (and this plan). Because review already passed, run a re-review (`/fab-continue`
   review, Claude) on the delta before shipping — the fixes touch the composer scanner.
3. **H3** Ship (`/git-pr 261206-lx0f-inject-delivery-robustness`): Before/After evidence via
   `just demo mux-send-delivery`, `send-draft-conflict`, `agent-injection-matrix` (per agent,
   `--desktop-only`), all with `--before "$merge_base"`. **Redact before attaching**: box out the desktop
   status-bar row (`drawbox=x=0:y=778:w=1280:h=22`) — it shows the internal hostname; check frames for
   user@host and tmux server lists. PR body lists scenarios, agents, results and blocked coverage
   (Gemini not installed, Antigravity sign-in), the known local-only `compose-strip.spec.ts:213` failure
   and the `TestTerminals_IsoSharedSessionSurvivesFirstClientDeath` flake.
4. **H4** Merge, then **release hexokit** (brew). The fab-kit half runs against the *installed* `xk`, so
   it gates on the release, not the merge.
5. **H5** Follow-ups from review (plan.md § Deferred Findings): unfilled-Codex footer edge cases (no
   footer drawn; draft ending in ≥2 empty lines; a test frame that misses its target). Low impact — no
   observed Codex frame lacks the fill.

---

## fab-kit half — sahil87/fab-kit#761 (the design below is as planned; the change's intake and plan record what was built)

Starts after H4 (hexokit release containing PR #1300). Survey of fab-kit `main` at `dc7807cd` (v2.33.3;
v2.33.4 is out with no pane changes). Go code under `src/go/fab/`.

### What fab has today

- `internal/pane` runs tmux through `RunCmd` (`pane.go:74`): `pane.go` 756 lines, `gate.go` 572,
  `gate_rk.go` 163, `create.go` 424, `geometry.go` 73.
- `fab pane` verbs: `ready` (`cmd/fab/pane_ready.go`, 124), `deliver` (112), `capture` (148), `kill` (56),
  `process` (220 + linux 99 + darwin 108), `open` (139), `map` (825).
- Readiness: shell-foreground check first (`gate.go:240-311`), then the **rk arm**
  `rk mux await --ready <pane> [-L s] --timeout 20` when `rk mux await --help` mentions `parked`
  (`gate_rk.go:44-82`), else the **raw arm** (`send-keys -l FAB-READY-PROBE`, capture, `C-u`).
- Delivery (`gate.go:405-476`): probe → `C-u` → baseline → `send-keys -l` → echo check → optional
  `BeforeSubmit` hook → `Enter` → "screen changed" check; 2 attempts.
- `fab dispatch` (`cmd/fab/dispatch*.go`): `ready` → `Gate.Probe`; `deliver` → `verifyPaneDelivery`
  (`dispatch_deliver.go:140-163`) with `Gate.BeforeSubmit` writing `Delivered=true` between echo and
  Enter; `kill`/`reap` → `pane.KillPane`; liveness → `pane.PaneAlive` + `GetPanePID`.
- Existing rk calls: `rk mux await --ready` (readiness) and `rk mux panes --json` (`pane map`).

### Target

| fab today | Replace with | Delete |
|---|---|---|
| `fab pane ready` / `Gate.Probe` | `xk mux await --ready --json` | raw `FAB-READY-PROBE` arm, `gate_rk.go` fallbacks |
| `fab pane deliver` / `Gate.Deliver` | `xk mux send --json` (`--force` where the dispatch gate already decided) | send-keys typing, echo check, "screen changed" check |
| `fab pane capture` | `xk mux capture --json` | the verb |
| `fab pane kill` | `xk mux kill --json` | the verb |
| `fab pane process` | `xk mux process --json` | the process-tree code (Linux + macOS) |

**Stays in fab:** `fab dispatch` choreography (stage records, `wait`, `restart`, reap/reuse decisions,
locking, history), pane **spawn** (`pane open`, `create.go`: split vs window, sizing, titles — xk has no
counterpart), the pane-PID identity check across tmux restarts, `pane map` (part 8 of cli-layering),
`pane window-name`.

### Friction points and proposals

1. **`Gate.BeforeSubmit`** (saves `Delivered=true` between the echo and Enter so a crash cannot cause a
   second delivery). A single `xk mux send` has no hook point. Proposal: write `delivering` before the
   call; set the final state from xk's JSON receipt (`delivered` / `unverified` / `staged` /
   failure reason). After a crash, `delivering` means "maybe delivered": capture, never resend blind.
2. **Shell-foreground check** stays in fab (xk reports a shell as `settled`, without typing, since
   lx0f) — take the foreground command from `xk mux process --json`.
3. **Exit codes and snippets**: map xk's `gone` to fab's exit 2; keep the snippet format of
   `ready`/`deliver` output.
4. **New xk outcomes to handle**: `draft_present` (a fresh dispatch pane never has one — treat as a
   parked pane for the readiness gate's judgment rounds), `composer_unrecognized`, `composer_changed`,
   `submit_unverified` (capture, do not resend).
5. **Version gate**: require the xk release containing PR #1300, detected the way `gate_rk.go` detects
   `parked` today (a help-text capability probe), or `xk --version`. Missing/old → pane dispatch falls
   back to native, with one warning.

### Steps (fab-kit; F1–F3 done in #761, F4 open)

1. **F1** `/fab-new` in fab-kit from this section (one change; the user asked for both halves to be
   done one after the other).
2. **F2** Implement the Target table and friction proposals; delete the five verbs, the raw arm and
   their tests (`gate_test.go`, `gate_rk_test.go`, `pane_*_test.go` for the deleted verbs); update the
   dispatch tests to stub the xk calls.
3. **F3** Docs: kit skills `_cli-fab-pane.md`, `_dispatch.md` (line ~191 allows raw `tmux send-keys` to
   answer first-run walls — re-point at `xk mux send --key`), `_cli-external.md`, `_cli-agents.md`,
   `_cli-fab.md`; embedded `cmd/fab/skill.md` and `docs/site/skill.md`; memory
   `docs/memory/runtime/pane-commands.md`, `dispatch.md`, `agent-primitives.md`, `runtime-agents.md`;
   spec `docs/specs/harness-adapters.md` (the rk delegation rule at `:41`, `:302-303`); an upgrade
   migration note in `src/kit/migrations/`.
4. **F4** Ship and release fab-kit; then upgrade fab-kit in hexokit (`fab upgrade-repo`) so this
   repo's dispatch uses the new path.

---

## Cross-repo order

```
hexokit H1 → H2 → H3 (ship PR #1300) → H4 (merge + release) → fab-kit F1 → F2 → F3 → F4 (release)
                                                         └→ hexokit: upgrade fab-kit
H5 (Codex no-fill follow-ups) anytime after H4
```

## References

- Backlog: `fab/backlog.md` [lx0f]
- Change: `fab/changes/261206-lx0f-inject-delivery-robustness/` (intake, plan with per-cycle notes)
- Original findings: `git show 9721e968:fab/changes/261205-h1vs-pr-nudge-tracker/plan.md` § Deferred Findings
- Spec: `docs/specs/cli-layering.md` § fab command surface, § Execution plan
- Exploratory branch (superseded, not merged): `wip/h1vs-guarded-delivery`
