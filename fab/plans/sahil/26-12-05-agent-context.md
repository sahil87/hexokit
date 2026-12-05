# Agent context — a readable, movable context for every agent session

> Plan doc, written 2026-12-05 from a `/fab-discuss` session (branch `cosmic-serval`, base d816b4e8)
> that evaluated PRs #1257–#1261. It builds on **#1258** (`261204-3zcc-agent-context-usage`, by
> ashish-kumar-noon), which already reads an agent's current context usage. Nothing here is decided
> yet beyond "build on #1258": § Discuss first lists what to settle, and the step table after it is a
> proposal that the discussion may reorder or cut.

> **Scope narrowed (2026-12-05).** Change `261205-5g9b-rk-context-save-load` covers same-host handoff notes. It settles Q1 (a summary of the conversation plus notes) and Q4 (top-level `rk context save|load|list`). Q5–Q6 (usage numbers), Q7 (dashboard), Q8 (PR #1258), and C6 (cross-host moves) fall outside this change. The step table below describes the earlier proposal. This document uses "machine layer" for what is now called the Conductor.

**Why.** An agent's context is today locked to one pane on one host: when it fills up, or the work
should continue elsewhere, the only tools are the harness's own `--resume` and a hand-written note.
If rk can say how full a context is and can pack one up, a context can move across **agents** (one
harness to another), **workspaces** (one tmux server to another) and **hosts**. The operator, and
whatever sits at the machine layer above it, both need this to move work.

---

## What #1258 gives us

| Piece | Where | State |
|---|---|---|
| `context_usage` per pane: `used_tokens`, `capacity_tokens`, `basis`, `observed_at`, `agent_session` | `rk mux panes --json`, `rk status --json` (so also the MCP `panes` and `status` tools) | Works, JSON only |
| Codex reading, derived from the rollout file at read time | `internal/codexstate/context_usage.go` | Fixture-tested |
| Claude reading: used tokens from the transcript, capacity from a status-line callback | `internal/transcript/claude_usage.go`, `rk agent hook context --agent claude`, pane option `@rk_pane_context_window` | Fixture-tested, **never run against a live status line** |
| Bounded transcript tail read (1 MiB, stable-snapshot check) | `internal/transcript/usage.go` | Works |
| Identity checks: stamped agent PID in the pane's process tree, process start time vs sample time | `cmd/rk/pane_context.go` | Works |

Known gaps:

1. **No command of its own.** The reading is an optional field inside two JSON listings; there is no
   human output and no single-pane query.
2. **Claude is opt-in and fragile.** The user has to pipe their own status-line JSON into the hook
   (`rk agent setup` does not install it). The reading is dropped unless the status line's token
   counts exactly match the last primary assistant message in the transcript, so it may often be
   unknown.
3. **Two of six harnesses.** `internal/transcript` has adapters for agy, claude, codex, gemini, kimi
   and opencode; only claude and codex report usage.
4. **Cost per query.** Each agent pane costs a process-tree walk, one `ps` exec and a transcript tail
   read on every `rk status --json`. Fine for a CLI call; a dashboard or the operator's check would
   need a cache keyed on (path, size, mtime).
5. **Stacked on the coordinator.** #1258's base is #1257. About 190 of its lines are coordinator
   prose (9 files matching `*coordinator*`). The code files it touches are unchanged on main since
   the stack's merge base, so the code rebases onto main cleanly.

---

## Discuss first

Settle these in a `/fab-discuss` session before any intake. Each one changes the steps below.

1. **What is "a context"?** Three candidates:
   - the harness's raw transcript (resumable only by the same harness, and for Claude the file path
     is derived from the cwd);
   - a harness-neutral handover note the outgoing agent writes;
   - a bundle of both, plus the git state it refers to (branch, head, dirty diff).
2. **What does each kind of move need?**

   | Move | Likely carrier | Open point |
   |---|---|---|
   | Same host, another workspace | Raw transcript, resumed in a new pane | Only the single-live-session rule |
   | Another host, same harness | Transcript copy + same repo state | cwd-derived transcript paths; transcripts hold secrets, so transport is the existing SSH channel only |
   | Another harness | Handover note only | Who writes it, and what it must contain |

3. **Copy or transfer?** `rk skill restore` already says never to resume one conversation twice. A
   move needs a rule for retiring the source session and a record of where the context went.
4. **The command.** Proposed family: `rk agent context [<pane>]` (show), `… export`, `… import`.
   Check the name and shape against `shll standards` before fixing it (Constitution § Toolkit
   Standards).
5. **Claude reading.** Keep the exact-match rule and verify it live, or loosen it (transcript-only
   usage, capacity from the callback when present)? #1258's intake rejected guessed model capacities;
   decide whether that still holds.
6. **Who acts on the number?** #1258's skill text uses 70 % (ask for a handover) and 85 % (stop new
   work). Those are policy for the operator or the machine layer, not for the command.
7. **Where else it shows.** Dashboard (pane register, status dot) and the operator's brief are
   follow-ons; decide whether either is in scope here.
8. **#1258 itself.** Retarget it to main with the coordinator prose removed, or keep its history and
   stack our branch on it as it stands. It is Ashish's PR, so agree this with him.

---

## Proposed steps (after the discussion)

| # | Step | Depends on |
|---|---|---|
| C1 | Land #1258's telemetry on main without the coordinator text (per question 8) | Q8 |
| C2 | `rk agent context [<pane>] [--json]`: one pane or all, human table and JSON envelope, MCP row; includes the transcript path and session identity | Q4 |
| C3 | Claude reading verified against a live status line; `rk agent setup` offers the callback; rule changed if Q5 says so | Q5 |
| C4 | Read cache so the daemon and the operator check can ask cheaply | C2 |
| C5 | `export` / `import` on one host: move a context to another workspace under the single-live-session rule | Q1–Q3 |
| C6 | Cross-host move over `rk remote`'s SSH channel, with the repo state | C5, the machine-layer decision |
| C7 | Handover note for a cross-harness move | Q1, Q2 |
| C8 | Usage for the other four harnesses, where their artifacts allow it | C2 |

C1–C4 are useful on their own and do not wait for the machine-layer design. C5–C7 are the "move"
half and should follow the decision on what sits above the operator.

**Evidence.** C1–C4 change CLI output. Include Before/After CLI transcripts via `just demo <name> --before` with a command list in `app/backend/tests/demo/`, plus the live Claude run recorded
in the PR body. Any dashboard surface (Q7) needs `just demo` recordings.
