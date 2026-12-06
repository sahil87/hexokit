# Intake: Delivery Robustness in the Injection Engine

**Change**: 261206-lx0f-inject-delivery-robustness
**Created**: 2026-12-06

## Origin

> [lx0f] Delivery robustness — one task, two repos. (1) rk internal/inject, the engine behind 'rk mux send' and the daemon's unattended senders (PR nudge, operator queue, auto-name): do not submit an unsent draft already in the agent's input; verify a submission by more than 'the screen changed'; scope paste serialization per tmux server. Findings: fab/changes/261205-h1vs-pr-nudge-tracker/plan.md § Deferred Findings; exploratory code on local branch wip/h1vs-guarded-delivery. (2) fab-kit: one way to type into a pane. Keep 'fab dispatch' (stage records, wait, restart, reap) but make it call 'rk mux' for pane mechanics, and delete fab's own 'fab pane ready/deliver/capture/kill/process' typing and probing code. This drops fab's rk-less pane arm, reversing docs/specs/cli-layering.md § fab command surface (update that spec).

Conversational: a `/fab-discuss` session (2026-12-06) analysed both repos, then the user made the decisions below.

**This change is the hexokit half only.** The fab-kit half is a separate change in the fab-kit repo (`~/code/sahil87/fab-kit`). It starts after this change ships in a brew release, because `fab dispatch` runs the installed `rk`. In that change, `fab dispatch` calls `rk mux await --ready`, `rk mux send`, `rk mux capture`, `rk mux kill` and `rk mux process`. It deletes `fab pane ready|deliver|capture|kill|process` and the raw-tmux `gate.go` arm. When rk is missing or too old, pane dispatch falls back to native (Agent-tool) dispatch. fab saves a `delivering` dispatch record before calling `rk mux send`, in place of the `Gate.BeforeSubmit` hook.

User decisions from the discussion:
1. **Who gets the draft refusal:** every sender, with no override. That covers the dashboard send box, `rk mux send` and every unattended sender.
2. **Input box not recognised:** unattended senders hold and send nothing. Interactive sends go ahead as today.
3. **Submit verification:** "the screen changed after Enter" no longer counts as success. A submission needs positive evidence.
4. **Paste serialization:** one lock per tmux server, not one for the whole engine.
5. **`rk mux send --raw`:** add it as a flag on the existing verb. The user's own suggestion was a new verb, `rk mux send_simple`; it was dropped because underscores break the toolkit's command naming and a flag covers it.
6. **Testing:** test against every supported agent.
7. **Which tool owns delivery:** hexokit (`xk` is the same binary as `rk`), not gig. gig resolves and starts agent CLIs and never touches tmux. Most senders run inside the hexokit daemon and share the engine's per-pane locks in-process, and the agent-state gate reads `@rk_pane_agent_state`, which rk's hooks write. Moving the per-CLI screen facts (chip patterns, popup markers, prompt glyphs) into gig's CLI definitions as data could come later; it is out of scope here.

## Why

The injection engine (`app/backend/internal/inject/inject.go`, `Engine.Send`) is the single path every rk sender uses to type into an agent's tmux pane:
- the dashboard send box: `api/send.go` with submit, `no-enter`, raw and `enter` modes
- the operator delivery core, `deliverOperatorPrompt` in `api/operator.go`, which serves operator requests, the operator queue drain, auto-name and the operator chat lane
- the PR nudge (`api/pr_nudge.go:528`, via `injectIntoPane`)
- cron's `EngineDeliverer` (`internal/cron/deliver.go`)
- riff task delivery (`internal/riff/deliver.go`)
- `rk mux send` (`cmd/rk/mux_send.go`)
- agent kickoff (`cmd/rk/agent_kickoff.go`)
- cron session respawn (`cmd/rk/cron_respawn_session.go`)

Reviewing the PR nudge tracker (`261205-h1vs`, PR #1297) found three defects in this engine. They were deliberately deferred to a separate change: the nudge was meant to use the engine as it stands, and fixing a mechanism belongs in its own change.

1. **An unsent draft gets submitted.** `Send` pastes after whatever is already in the agent's input box and then presses Enter. Suppose a person has half-typed something in the terminal. An unattended sender (PR nudge, operator queue, auto-name, cron, riff) then submits that draft with its own message appended. The result is a corrupted prompt sent to the agent, and the person's draft is gone.
2. **A submit is "verified" by any screen change.** `verifySubmit` returns `observationNoClaim` (success) on the first frame that differs from the probe's winning frame. A spinner, streaming output, a status-line clock or an unrelated redraw all satisfy it. A swallowed Enter, for example one consumed by a popup or eaten during a redraw, is reported as `delivered`. Unattended senders then stamp their state as done (the PR nudge round, a cron fire) and never retry, so the message is silently lost.
3. **Pastes queue up across all tmux servers.** `setPasteMu` is one mutex per engine. It serializes the `set-buffer` → `paste-buffer` step across every pane on every server, but tmux paste buffers belong to one server. Sends to different servers block each other for no reason.

The second fix reverses a recorded decision. In `260830-nyvm-mux-send-submit-verification` (`docs/memory/run-kit/agent-send.md` § "Post-Enter observation detects non-submission only"), a changed frame returns success "without claiming that submission occurred". That was a deliberate choice to make recovery safe: recovery needs positive evidence of non-submission. It leaves success as the absence of evidence of failure, and the PR nudge showed unattended senders cannot live with that.

**Rejected alternatives:**
- The guarded-send layer on `wip/h1vs-guarded-delivery`: `SendGuarded` with the `Target`/`BeforePaste`/`BeforeEnter`/`Submitted` callbacks, plus the Claude-only `promptscan.ScanUnattendedComposer`. It was specific to the PR nudge and to Claude. The checks belong inside the engine, where every caller gets them.
- Moving delivery into gig (see Origin decision 7).

## What Changes

### 1. Draft guard before the paste

Inside `Engine.Send`, after `ClearPaneMode` and the baseline capture (`CapturePane` with `-e`) and before `setAndPaste`:
- Read the input box with `promptscan.ScanComposer(baseline)`. It finds the last line that starts with a prompt glyph (`❯`, `›` or `>`) and returns `Composer{Text, Ghost, Found}`.
- If `Found && Text != "" && !Ghost`, refuse with a new sentinel, `inject.DraftPresent`. Nothing is pasted and no Enter is sent, so a retry is safe.
- Dim text (`Ghost == true`) is a placeholder or suggestion the agent drew itself, so it counts as empty.
- The guard applies to every caller and has no override flag (decision 1). It also applies to the recovery re-paste in `retrySubmit`, whose floor is the cleared frame.

**Wrapped input.** A wrapped composer line may hold a draft that ScanComposer sees only partly. The wip branch's `CapturePaneComposerCtx` handles this: it captures with `-J` to rejoin wraps and reads `#{pane_width}`. Use it, or an equivalent, if ScanComposer needs whole wrapped lines. Its `display-message ... ; capture-pane -e -J -p` combined argv shape, with the `pane_dead`/`pane_in_mode` check, is in the wip diff: `git diff 00b03617 efb56ca4 -- app/backend/internal/tmux/tmux.go`.

Suggested message for the new sentinel:
```go
// DraftPresent: the agent's input box already holds unsent text; nothing was pasted.
func (DraftPresent) Error() string {
    return "agent input holds unsent text — nothing was pasted. Submit or clear it in the pane, then resend."
}
```

### 2. Unrecognised input box: unattended senders hold

If `ScanComposer` returns `Found == false`, the engine cannot rule out a draft. This is decision 2.

- **Unattended** senders refuse with a hold result, `inject.ComposerUnrecognized` (or a `DraftPresent` variant with a reason field; pick in the plan). Nothing is pasted.
- **Interactive** senders go ahead exactly as today.

The engine needs to know which kind of sender is calling. Add an options value to `Send` and thread it through every caller, for example:
```go
type SendOpts struct {
    Submit     bool // false = --no-enter / insert-without-submit
    Unattended bool // hold when the composer is unrecognized
}
```

Proposed classification (finalise in the plan):
- **Interactive:** the dashboard send box (`api/send.go` submit and no-enter), the operator chat lane (`deliverOperatorPrompt` with `chatDelivery=true`), `rk mux send`.
- **Unattended:** the operator queue drain and operator requests delivered by the daemon, auto-name, the PR nudge, cron's `EngineDeliverer`, cron session respawn, riff task delivery, agent kickoff.

Kickoff and respawn type into freshly spawned panes after `AwaitReady`. If a supported agent's composer isn't recognised there, they would start holding. The all-agents check (§6) has to confirm every supported agent's composer is recognised on a fresh pane, or extend `composerGlyphs` / `ScanComposer` with the observed form.

### 3. Submit verification needs positive evidence

Replace the "any changed frame ⇒ `observationNoClaim` success" branch in `verifySubmit`. Enter is **verified** when, at some observation step, either of these holds:
- **(a)** the input box no longer holds this message. `ScanComposer(capture)` is found and its text is empty or ghost, or doesn't contain the needle (and, for a collapsible or imageish paste, holds no fresh chip). Scope the check to the composer line or region, not the whole frame, because agents echo the submitted message into the transcript above, so a whole-frame needle count would not drop.
- **(b)** the pane's `@rk_pane_agent_state` became `active`, read through the existing state read (`tmux.PaneAgentState`, which cron uses).

**Outcomes:**
- **Verified:** success, and it now means submission was confirmed.
- **Frame changed, but neither (a) nor (b) holds through the whole backoff:** `SubmitUnverified`, with no recovery, because recovery still needs positive *non*-submission evidence.
- **Frame unchanged with the echo still present:** the existing evidence for bounded recovery (`retrySubmit`), unchanged.

**Where this lands:**
- The `inject.Tmux` interface gains a pane agent-state read, or `verifySubmit` takes a state reader. Every adapter implements it: `agentSendTmux`, `riffInjectTmux`, cron's adapter, `awaitReadyTmux`, and the `cmd/rk` mux adapter.
- The `submit=false` and `SendRaw` paths are unchanged.
- The `rk mux send` report word `delivered` now means confirmed submission; update its `--help` Long text. Report words and exit codes stay the same: `unverified` exits 1.

Two sections of `docs/memory/run-kit/agent-send.md` must be rewritten during hydrate to the new rule, with `260830-nyvm` recorded as superseded:
- § "Post-Enter observation detects non-submission only"
- § Design Decisions → "Recovery requires positive non-submission evidence"

### 4. One paste lock per tmux server

Replace `Engine.setPasteMu` with a lock keyed by server, taken from the same `lockFor` map. On the wip branch, `lockFor(server, "")` returns the server's buffer lock, with an empty server mapped to `"default"`. Use it in `setAndPaste` and `SendRaw`. Keep the lock order: the pane lock, then the server paste lock inside it. Update the `Engine` doc comment.

### 5. `rk mux send --raw`

Add a `--raw` flag to `rk mux send` (`cmd/rk/mux_send.go`). It pastes the text through the engine's existing `SendRaw`: bracketed paste, no echo probe, no Enter. It is for plain shells and other non-agent panes.

**Interaction with other flags:**
- Not allowed with `--key` (`--key` already sends raw keys).
- `--no-enter` is redundant with it.
- Not allowed with `--await`, because nothing is submitted.
- Whether the agent-state gate still applies: proposal is yes, with `--force` skipping it as today.
- Whether the draft guard applies: proposal is no, because raw mode is for non-agent panes and has no composer semantics.

The report word is `pasted %N`, or reuse `staged`; decide in the plan. Include the JSON receipt and update the `--help` Long text. The `rk skill` topic page for mux and the help-dump test need updates too.

### 6. Surfaces, tests and evidence

**Surfaces:**
- **Dashboard:** `api/send.go` maps `DraftPresent` and the hold to a structured `409` with new codes, for example `draft_present` and `composer_unrecognized`. The message tells the user to submit or clear the draft in the pane. Check whether the frontend compose strip needs copy for the new codes.
- **`rk mux send` JSON failure `reason` values:** `draft_present`, plus `composer_unrecognized` if an interactive path can ever produce it. Exit 1.
- **Unattended senders:** they treat a hold as "not delivered, retry next eligible tick". The PR nudge must not stamp the round; cron's outcome is held or skipped per its policy; the operator queue keeps the item queued. Check each caller's existing busy and hold handling and reuse it.

**Tests:**
- Unit tests in `internal/inject/inject_test.go` with the fake Tmux. Cover: draft present → no SetBuffer call; ghost text → proceeds; composer not found plus unattended → hold; plus interactive → proceeds; verification by composer-cleared, by agent state `active`, and by changed-frame-without-evidence → `SubmitUnverified`; per-server lock independence across two servers.
- Tests for `--raw` and the new reasons in `cmd/rk/mux_send_test.go`.
- The help-dump test.

**Evidence (Constitution § PR Evidence):**
- This is a change to shared agent delivery, so it is exercised against every supported agent: Claude, Codex, Gemini, OpenCode, Kimi, Antigravity and Copilot.
- For each: a draft present → refused; an empty composer → delivered and confirmed; a long, multiline and successive delivery → confirmed.
- CLI Before/After transcripts via `just demo` with `app/backend/tests/demo/<name>.demo` for the new `rk mux send` outcomes and `--raw`.
- Playwright evidence for the dashboard send box's draft-present `409` surfaced in the UI, at desktop and mobile widths.

### 7. Spec update: `docs/specs/cli-layering.md`

**§ fab command surface:** rewrite the `pane ready, pane deliver, pane capture, pane kill, pane process` row. fab's copies are deleted, not kept dispatch-internal. `fab dispatch` pane mode calls `rk mux await --ready|send|capture|kill|process` for all pane mechanics, and when rk is missing or too old pane dispatch falls back to native dispatch. All typing into panes lives in rk. Drop the clause "fab's copies become dispatch-internal (pane arm must work rk-less)".

**§ Execution plan, row 7 (guidance re-point):** change "fab's pane copies demoted to dispatch-internal (kept for rk-less pane arm)" to say the copies are deleted and dispatch delegates to rk, with a pointer to backlog lx0f's fab-kit half. Add a row for this change if the table tracks it.

The spec is human-curated. The edit is explicitly requested by the backlog item and the user.

## Affected Memory

- `run-kit/agent-send`: (modify) the draft guard, the unattended hold on an unrecognised composer, verification by positive evidence (supersedes `260830-nyvm`'s no-claim success), the per-server paste lock, and the new 409 codes
- `run-kit/agent-messaging`: (modify) `rk mux send` report semantics (`delivered` = confirmed), the new failure reasons, the `--raw` flag
- `run-kit/operator-actuation`: (modify) operator queue and auto-name delivery hold when a draft is present or the composer is unrecognised
- `run-kit/pr-nudge`: (modify) a nudge round is not stamped on a draft or composer hold
- `run-kit/cron`: (modify) cron delivery and respawn outcomes on a draft or composer hold
- `run-kit/architecture/cli`: (modify) the `rk mux send --raw` flag in the CLI surface

## Impact

- **Engine:** `app/backend/internal/inject/inject.go`, `inject_test.go`; possibly `internal/promptscan/composer.go` for composer recognition per agent, and `ready.go` if `AwaitReady` shares a capture helper.
- **tmux:** `app/backend/internal/tmux/tmux.go`, for a composer capture (`-J` + width) if adopted and the pane agent-state read through the adapters.
- **Daemon callers:** `api/send.go` (409 mapping, `injectIntoPane` options), `api/operator.go`, `api/pr_nudge.go`, `api/auto_name.go` (via the operator core).
- **Internal callers:** `internal/cron/deliver.go`, `internal/riff/deliver.go`.
- **CLI:** `cmd/rk/mux_send.go` (+ `--raw`, reasons), `cmd/rk/agent_kickoff.go`, `cmd/rk/cron_respawn_session.go`, the help-dump test, the `rk skill` mux topic page.
- **Frontend:** possibly the compose-strip error copy for the new 409 codes (`app/frontend/src/...`).
- **Spec:** `docs/specs/cli-layering.md`.
- **Toolkit standards:** CLI surface change → check against `shll standards` (CLI naming, help output).
- **Branch:** this one includes #1297 (PR nudge), fast-forwarded before the change was created.
- **Follow-up:** the fab-kit half, a separate change in `~/code/sahil87/fab-kit` after release.

## Open Questions

- Does `promptscan.ScanComposer` recognise the composer of every supported agent (Claude, Codex, Gemini, OpenCode, Kimi, Antigravity, Copilot) on a fresh pane and with a draft present? Which glyphs or forms need adding?
- Is a single composer line enough for the draft check, or does a multi-row composer (wrapped or multiline draft) need the region scan, with `-J` capture and width?
- On the verification arm, how is "the composer no longer holds this message" defined for agents that keep the composer drawn but empty, and for agents whose composer disappears while they are working?
- What is the exact report word for `--raw`: `pasted %N` or `staged`?

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | The draft guard refuses for every sender, with no override; nothing is pasted | Discussed — the user chose "every sender, no override" | S:95 R:70 A:90 D:90 |
| 2 | Certain | An unrecognised composer holds unattended senders; interactive sends proceed | Discussed — the user approved | S:95 R:70 A:85 D:85 |
| 3 | Certain | Paste serialization is per tmux server, not per engine | The backlog item names it; the wip branch has the shape | S:95 R:90 A:95 D:95 |
| 4 | Certain | `rk mux send --raw` is a flag over the existing `SendRaw`, not a new verb | Discussed — the user approved `--raw` over `send_simple` | S:95 R:85 A:90 D:90 |
| 5 | Certain | Delivery stays in hexokit, not gig | Discussed — the analysis was accepted | S:90 R:60 A:90 D:90 |
| 6 | Certain | Evidence covers all supported agents | The user said "test against all"; Constitution § PR Evidence requires it | S:95 R:80 A:95 D:95 |
| 7 | Confident | Submit is verified by the composer no longer holding the message, or by agent state `active`; changed-without-evidence is `SubmitUnverified` | Discussed and accepted at the plan level; the exact predicate is set empirically per agent | S:80 R:60 A:70 D:65 |
| 8 | Certain | The PR-nudge-specific `SendGuarded` callbacks and the Claude-only `ScanUnattendedComposer` are not reused | Discussed — the checks belong in the engine for every caller | S:85 R:75 A:85 D:80 |
| 9 | Confident | `cli-layering.md` is updated here: fab's pane copies are deleted, and pane dispatch requires rk with a native fallback | The backlog item asks for it; the user agreed the native fallback when asked | S:80 R:80 A:80 D:75 |
| 10 | Confident | Classification: interactive = dashboard send, operator chat lane, `rk mux send`; unattended = operator queue/requests, auto-name, PR nudge, cron, cron respawn, riff, kickoff | Inferred from who is at the keyboard; kickoff and respawn type into fresh panes, so they hold only if the composer is unrecognised | S:55 R:70 A:60 D:55 |
| 11 | Confident | `--raw` keeps the agent-state gate (`--force` skips it) and skips the draft guard | Raw mode targets non-agent panes; keeping the gate is the conservative default | S:45 R:85 A:60 D:55 |
| 12 | Confident | The engine API takes a `SendOpts{Submit, Unattended}` value rather than more bool parameters | Readability; the shape is settled in the plan | S:40 R:90 A:70 D:60 |
| 13 | Confident | New 409 codes `draft_present` and `composer_unrecognized`, and matching `rk mux send` JSON reasons | Follows the existing `staged_send_failure` and `submit_unverified` code pattern | S:65 R:80 A:80 D:75 |

13 assumptions (7 certain, 6 confident, 0 tentative, 0 unresolved).
