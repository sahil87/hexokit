# Agent Messaging — The Communication Standard

> Decided 2026-09-04 (discussion session). This spec fixes the **target shape** of
> pane-to-pane and operator-to-pane communication: one delivery engine, one safety
> convention, one CLI surface, with policy kept caller-side. The memory file
> [`docs/memory/run-kit/agent-messaging.md`](../memory/run-kit/agent-messaging.md)
> records what has shipped; this spec records where it converges. Companion:
> [`cli-layering.md`](cli-layering.md) (which tool owns which layer — its
> decisions are inputs here, not reopened).

## The model — four layers

| Layer | Owner | Content |
|-------|-------|---------|
| **Mechanism** | `internal/inject` | The one typing engine: sanitize → named-buffer bracketed paste → novelty echo probe → probe-gated Enter → post-Enter observation → evidence-gated recovery. Every rk-owned code path that types into a pane goes through it — **no exceptions** (the single-engine invariant). |
| **Safety convention** | `@rk_pane_agent_state` + gates | The three-state lifecycle (`active`/`waiting`/`idle` + unknown), the send/kill gate matrices, probe-fail-closed delivery, toolkit exit codes, first-token report words. |
| **Surface** | `rk mux` (pane-scoped verbs) | `send` / `await` / `capture` / `kill` / `process` / `panes` — the de-facto cross-agent CLI. The daemon routes (`/send`, operator actuation, selection broadcast) are HTTP doors onto the same engine, not a second standard. The MCP `send` / `answer` / `await` tools ([mcp.md](mcp.md)) are a **fourth door** — `rk mux send --json` executed as argv — onto the same engine; the `--json` receipt is the frozen report word plus the engine's evidence, never a new lane. |
| **Policy** | Callers (fab-operator, skills, humans) | Who to message, when, what a trust wall wants, retry budgets, escalation. Never encoded in the binary. |

**Terminals vs agents are one standard, not two.** Whether the target pane runs
zsh or an agent TUI is a *property read from the pane* (agent-state presence,
foreground command), never a caller declaration. An uninstrumented shell reads
`unknown` (warn + send) and its cooked-mode echo satisfies the same probe; an
instrumented agent gets the full gate matrix. Same verb, same flags, same report
words.

## The channel matrix

| Need | Channel | Why this channel |
|------|---------|------------------|
| **Write** (message, answer, keystroke) | `rk mux send` (plain / `--answer` / `--force` / `--no-enter` / `--key` / stdin `-`) | Gated, probe-verified, engine-backed |
| **Read: screen** | `rk mux capture` | The painted frame + reconciled state; the *only* screen truth for alt-screen TUIs |
| **Read: state** | `rk mux await`, `rk mux panes`, `rk mux process` | Lifecycle without scraping |
| **Read: results** | **Artifact files** the worker is told to write (`{stage}-result.yaml`, `await --file`) | Unambiguous, survives scrollback, readable without the pane. Agent TUIs run alt-screen with zero scrollback, so transcript-shaped reads from the screen are structurally impossible — artifact-first is a consequence, not a preference |
| **Wait** | `rk mux await` (`--until` / `--any` / `--file` / `--ready`), composed `send --await` | Event-shaped, first-sweep-before-sleep, fleet wake |
| **Conversation** (multi-turn cross-provider) | Outbound MCP bridge (e.g. `codex mcp-server`) | Tool-mediated dialogue is not pane-driving; see `_cli-agents` § Codex MCP Bridge. The *inbound* direction — a chat client with no shell driving HexoKit — is `rk mcp` ([mcp.md](mcp.md)), a door onto these same channels |

## Messaging the operator — three lanes

Every lane delivers through the one injection engine (HTTP doors onto the same
engine, per the single-engine invariant); the lanes differ in **who composes
the prompt** and **what a busy operator means**. The razor: **chat is a human
steer from a user watching the pane** — the message must land now (allow +
probe, no queue); **a request is work handed over** — a busy operator queues it
(202, drain on idle). Shipped state lives in
[`docs/memory/run-kit/operator-actuation.md`](../memory/run-kit/operator-actuation.md).

| Lane | Route | Prompt composition | Busy posture |
|------|-------|--------------------|--------------|
| **Operator chat, direct** | `POST /api/windows/{operatorWindowId}/send` (`target:"agent"`) | The user's raw text, verbatim | Allow + probe — no busy gate, no queue |
| **Operator chat, templated** *(target)* | window-scoped `POST /api/windows/{windowId}/operator-request`, a chat template (e.g. `user-message`) | Server-derived **source envelope** (addressee header) + the user's text fenced | Allow + probe — the registry entry declares `chatDelivery: true`, which skips the busy gate and the queue |
| **Operator request** | the two `/operator-request` routes, closed template registry | Fully server-rendered work item (Constitution X facts; optional delimited client text) | Busy ⇒ enqueue (`202 {"queued":true}`), in-memory per-server queue drained on idle |

`rk operator request` ([mcp.md](mcp.md) § New verb families) is a **CLI door onto the
request lane** — same closed registry, same busy ⇒ 202 posture for non-`chatDelivery`
templates, surfaced in its `--json` receipt as `queued:true`. The Conductor can
send a plan with `conductor-plan` through the request lane within the same
three-lane model.

The templated chat lane is the quake terminal's context-carrying send. When the
quake terminal (⌘J) is opened on a terminal route, the message rides the chat
template with the **route window as subject**, and the rendered prompt opens
with a one-line **addressee header** — `[user → operator] The user is speaking
to you from window @N ("name", worktree …[; fab change … at stage …]). Act on
it exactly as if typed into this pane.` — naming the operator as the recipient
and folding the server-derived facts (subject `@N`, current window name,
worktree path, fab change + stage when present) into the parenthetical. No
transcript line is rendered. Facts are derived server-side from the handler's
one FetchSessions pass, never client-composed (Constitution X); a subject
without an agent session renders the same header, never an error. The user's
text follows in a bare dynamic fence (`fenceUserText`) with no treat-as-data
framing — in this lane the user is the principal and the text is the
instruction. The envelope frames a **conversation, not a work item**: it does
not use the `[hexokit request]` prefix and carries no action bounds — the
operator acts on it and may reply.

Quake terminal behavior: the compose strip shows the attached context as a visible,
dismissable chip (`from: @5 "name" ✕`) — the IDE-chat pattern (Cursor/Copilot
attach the active file the same way); implicit context the user cannot see
erodes trust in what the operator was told. Chip dismissed, or a route with no
subject window (board/host/server routes) ⇒ the direct lane, unchanged.
`chatDelivery` composes with the existing registry lanes: it requires
`acceptsText` and is incompatible with `requiresAgentSessionRef` (the
transcript line is best-effort, never a precondition).

## Spawn and trust walls — the readiness standard

The spawn-then-deliver composite is **open bare → classify → answer → verified
deliver**, with a strict split of labor:

1. **Classification is mechanical and rk-owned.** `rk mux await --ready` is the
   readiness gate. Target semantics:
   - **State-present** (preferred, touch-nothing): a reconciled agent state
     exists → `ready %N (state)`.
   - **Sentinel echo**: without hook state, a settled screen with an identified
     empty composer can receive the sentinel. A fresh capture must show the
     sentinel as the sole input with the cursor at its end before rk sends one
     Ctrl-U. A second capture must confirm the input is empty before reporting
     `ready %N (echo)`.
     A failed capture, an absent echo, or uncertain cleanup ends the probe
     so the caller can inspect the pane.
   - **Opaque input**: a non-blank, stable screen with no recognized composer
     reports `settled %N` without typing. This includes an unframed shell
     continuation prompt. The caller inspects it before acting. Unattended
     kickoff holds while the composer is unrecognized.
   - **Login wall**: a known wall notice — every `screen.walls[].text` in gig's
     agent-CLI facts, matched in the right-aligned slot on its own row, e.g.
     Claude Code's `Not logged in · Run /login` — reports **`parked %N`**
     (snippet: the matched wall's text) ahead of both the
     state and echo verdicts — its composer echoes and its hooks may fire, but
     the agent cannot act. The notice paints asynchronously (observed 2–20 s
     after boot), so only a check made once it is drawn sees it; the
     interactive-shell launch (`rk tab new`, riff, operator) is what keeps the
     wall from appearing in the first place.
   - **Geometry floor**: the probe is gated on geometry — below the 80×20
     readiness floor (either dimension) a bordered composer reflows or is not
     drawn at all, so the pane reports **`narrow %N (WxH)`** (exit 0) instead
     of being probed, with the geometry and the resize/relocate remedy on
     stderr.
   - `booting` never returns — the await blocks through boot churn and returns
     only on `ready`, `settled`, `parked`, `narrow`, `gone`, or timeout (`running`). A
     `parked` or `narrow` verdict returns immediately: it is wake-worthy, the
     caller must act.
   - **Scope rule**: the sentinel is typed only into pre-delivery panes (no
     agent state, nothing yet delivered) — the same carve-out fab's dispatch
     gate uses. Against a live delivered worker, readiness verbs are illegal;
     use `await --until` / `capture`.
2. **Judgment is caller-side.** The caller reads the pane capture or the
   `parked` snippet to identify a trust prompt, survey, or theme picker, and
   answers with the standard write channel (`rk mux send --key Enter`,
   `--key Down`, …). Login/credential walls escalate to a human, never
   answered. rk never auto-answers a wall.
3. **The safety net is the probe.** Even a mis-classified pane cannot receive a
   blind submit: the echo probe fails closed (no Enter, text staged, exit 1) on
   any screen that does not echo the paste — a permission dialog, a mid-boot
   TUI, a dead pane.

For a hookless agent, run `rk mux await --ready %5` and check the report.
After `ready %5 (echo)`, use `rk mux send --force %5 '<prompt>'`. A
`settled` report calls for inspection before sending.

## Delivery hardening — target invariants

- **Screen patterns are gig's facts.** Paste-chip and image-chip regexps, login
  walls and popups come from gig's `screen` facts, applied to `internal/inject`
  wherever facts load; the engine holds no per-CLI pattern literal. Chip
  patterns match the whitespace-stripped capture; a popup matches a trimmed row
  that **starts with** a popup text (Codex's `Press enter to insert`). Until
  facts are applied the sets are empty: no chip counts as an echo and no wall
  or popup matches — never a hardcoded fallback. The chip-vs-raw-text gates
  (collapsible paste, bare image path) and the strict-increase baseline remain
  engine logic.
- **Composer glyphs are gig's facts.** `internal/promptscan` builds its composer
  and select-menu glyph class from the union of single-rune `screen.composer`
  entries, quoted into the pattern; multi-rune entries are skipped. Empty until
  facts are applied, so no composer is found without them. The per-CLI layout
  parsers stay engine code.
- **Pane-mode guard everywhere.** Every rk delivery path — text paste, `--key`
  sends, the sentinel probe — first probes `#{pane_in_mode}` and cancels an
  active mode (`send-keys -X cancel`) before touching the pane. A scrolled
  (copy-mode) pane silently eats keys; fab's Go seam already carries this guard
  and rk's surface must match it, closing the last gap where fab's internal
  senders are safer than the public standard.
- **Unknown-state warnings name the foreground.** A plain send to an
  uninstrumented pane whose `pane_current_command` is not a shell warns with
  the command name ("foreground process `htop` running") — same warn-and-send
  behavior, better information. No new gate state: a non-shell foreground may
  be a hook-less agent, which is exactly the `--force` composition's case.
- **Report-word contract is frozen.** One line on stdout, report word first
  (`delivered` / `staged` / `pasted` / `sent` / `unverified` / `ready` / `settled` / `parked` /
  `narrow` / `idle` / `waiting` / `file` / `running` / `gone` / `killed` /
  `created` / `adopted`), diagnostics on stderr, toolkit exit codes (0 success /
  1 operational / 2 usage). Agent-friendliness lives in this contract, not in
  command names. `--json` ([mcp.md](mcp.md) § Envelope) wraps the report word in the
  toolkit envelope — `{"ok":true,"result":{"report":"delivered",…}}` — while the
  word itself and the exit code are unchanged. Failure reasons reuse the `/send`
  route's 409 codes (`draft_present`, `composer_unrecognized`,
  `composer_changed`, `probe_failure`, `staged_send_failure`, and
  `submit_unverified`). `delivered` confirms submission. `pasted` reports a
  raw paste with no appended Enter. `unverified` means Enter was sent and
  submission could not be confirmed. Any error or ambiguous observation after
  an acknowledged Enter is `submit_unverified`. Recovery can press Enter once
  more if the exact staged input is still in an unchanged composer.

## Surface and naming — settled

- **`rk mux` stays the umbrella.** The pane conversation verbs, substrate
  twins, and operator members share one target grammar, one `-L` resolution,
  one state convention, and one report contract — a family split (a dedicated
  "communication" family, or reserving `mux` for lifecycle) would duplicate or
  fracture that shared contract, and would be the third address change in a
  year against cli-layering rule 3's permanent-alias tax. **Rejected**: a new
  `rk msg`-style family; elevating `send`/`await` to root.
- **Discoverability is a help problem, not a naming problem.** `rk mux -h`
  presents the family in three groups — *messaging* (`send`, `await`),
  *pane mechanics* (`capture`, `kill`, `process`, `panes`), *server ops*
  (`new`, `reap`, `snapshot`, `init-conf`, `adopt`, `guard`) — and the
  `rk skill` bundle carries a messaging topic page teaching the channel matrix
  above.
- **No third binary** (reaffirming cli-layering): the substrate verbs are only
  valuable with rk's conventions present.
- **fab consumes, never reimplements.** fab-kit guidance points at the rk
  verbs (`command -v rk`-gated, fail-open to raw tmux); fab's own pane copies
  are dispatch-internal for the rk-less arm only. Once `await --ready`
  classifies `parked`, fab's dispatch gate delegates its classification half
  to rk and keeps only the judgment rounds.

## Deferred — named, not designed

- **`rk mux transcript`** (CLI transcript read resolving `@rk_pane_chat`):
  deferred, and further away since the chat-lens removal — `internal/transcript`
  is now locator-only (provider registry + `transcript.Path`); the event-stream
  parser was deliberately deleted with the lens, so a transcript read would
  re-add a parse layer, not just a verb. Revisit only when a second provider
  adapter exists AND a concrete consumer outgrows artifact-first. If it lands
  it is a read-only sibling of `capture`, same target grammar.
- **Protocol-based sends** (Codex JSON-RPC and kin): the engine's adapter seam
  (`injectIntoPane`) is where a provider branch would live; v-current makes no
  provider branch, and typing-into-the-pane remains the universal transport
  (the pane stays the agent's parent process — Constitution VI).

## Gaps from current state

The delta between shipped and this spec, in priority order (the follow-up plan
keys off these numbers):

1. **Pane-mode guard in `rk mux send`** (and the `--key` path) — probe
   `#{pane_in_mode}`, cancel, then deliver.
2. **`rk mux await --ready` classification** — hook state, owned sentinel
   echo, a settled opaque screen, or a known login wall with a snippet.
3. **Help grouping + `rk skill` messaging topic page** for the `mux` family.
4. **Foreground-naming warning** on unknown-state sends (small, rides 1).
5. **fab delegation of the dispatch gate's classification half** to
   `rk mux await --ready` (fab-kit change; keeps judgment rounds and the
   rk-less fallback).

## Execution plan

Each part is one fab change, sized for a single pipeline run. *(released)*
gates on the dependency being shipped in a release (brew-installable), not
merely merged. Run-kit parts touching the CLI surface intrinsically include
the standards audit (`shll standards`), the help-dump test, and `rk skill`
topic-page updates.

| # | Part | Repo | Delivers | Depends on |
|---|------|------|----------|------------|
| A | send hardening | run-kit | Gaps 1 + 4 — pane-mode guard (`#{pane_in_mode}` probe + cancel) on every delivery path, foreground-naming warning on unknown-state sends | — |
| B | parked classification | run-kit | Gap 2 — sentinel classifier in `inject.AwaitReady`, `parked %N` report + stderr snippet in `rk mux await --ready` | — (parallel-safe with A; shared `internal/inject` + help-dump adjacency — sequence or rebase) |
| C | discoverability | run-kit | Gap 3 — `rk mux -h` command groups (messaging / pane mechanics / server ops) + `rk skill` messaging topic page teaching the channel matrix | B (the topic page documents `parked`) |
| D | gate delegation | fab-kit | Gap 5 — the dispatch gate's classification half delegates to `rk mux await --ready` (judgment rounds and the rk-less fallback stay fab-side) | B *(released)* |

Sequencing summary: **A ∥ B → C; D after B releases.**

## Non-goals

- No server-side send queue, no delivery daemon, no message bus — sends are
  synchronous, state derives from tmux at request time (Constitution II).
- No auto-answering of walls of any kind; no credential handling ever.
- No caller-declared "this is a terminal" / "this is an agent" mode.
- No renames of shipped `rk mux` members.
