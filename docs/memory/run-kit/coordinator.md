---
type: memory
description: "Coordinator setup, seat cards, private records, local launcher and authenticated runtime for bounded decisions, assignments, reviews and deputy shifts."
---
# Coordinator

**Domain**: run-kit

## Entry points

Run `rk coordinator [-L server] [--dir /project] [--json]` to open the server's single coordinator. The launcher serializes lookup, creation and role marking, identifies the seat by `@rk_win_role=coordinator`, and leaves an existing seat's pane, directory and kickoff intact. Interactive kickoff requires the current socket and the named socket to refer to the same inode. An ambiguous seat or a custom socket with a colliding basename stops launch before window creation. The operator uses its own role and window. (j9h0)

Agent setup places a `/coordinator` pointer in the portable skills directory and, for an available harness, its harness-specific directory. Setup preserves user-owned and linked placements. The installed CLI and MCP topics are `coordinator`, `coordinator-config`, `coordinator-decisions` and `coordinator-templates`. These cover startup, the project schema, bounded decision requests and the nine forms.

## Operating contract

Fresh sessions in fab projects begin with `/fab-discuss`. Coordinators then read project configuration, private records, unresolved decisions and the latest handover. New workers read their brief. Replacements continuing a seat follow the handover order below. The portable attended launcher supports ask-mode planning independently of a private executor. Requests start in ask with smart, auto, deputy, automatic retirement, tier-3 writes and failover off.

The transport binds the host, server, pane and agent session. A refusal follows the operation across transports. The coordinator may read the minimum pane lines needed for identity, context, prompt classification and quiescence. Raw pane captures stay transient and outside other models’ input. Record derived observations and keep handover archives in the owner’s private records.

## Private executor and grants

On the designated Linux dispatch host, `rk coordinator act` takes one bounded JSON request on stdin through a sudo rule restricted to the installed binary and the literal arguments `coordinator act`. The root-owned `/etc/hexokit/coordinator.json` profile attests isolation and binds the host, machine key, server, canonical repository, private state home and distinct non-root service, owner, deputy and worker UIDs. The service identity and sudo caller UID determine access. The project’s existing `machines`, `workers` and feature switches narrow the host binding. A shared principal, writable or symlinked authority path, worktree state, unknown caller or changed host binding parks execution. (j9h0)

Only the fixed executor may run as the service account. The daemon, tmux server, agents and shells all require separate accounts from the service. The service owns `coordinator/grants.jsonl` and `coordinator/assignments.jsonl` under its protected state home. Only the bound owner can issue or revoke a grant. A grant binds actor, action, repository, destination seat, task, exact revision, usage limit and UTC expiry. Revocation permanently closes the ID. Every private effect and retry checks live authority under a process-shared lock. A journal append reaches durable storage before success. Restart replays the private records. A missing store or partial event requires owner reconciliation.

The assignment effect queues a task, attempt and exact brief revision for one seat. An acknowledgment must carry the matching operation, repository, seat, revision and ownership generation and come from that seat’s UID. An exact retry consumes one assignment. The private receipt establishes assignment or acknowledgment. Completed work requires the project’s evidence and independent review at the exact candidate head. Publication, spend, automatic retirement, tier-3 terminal writes and transport failover have no enforcing effect in this executor.

## Fenced deputy shifts

A deputy shift requires the owner’s grant, an explicit deputy request on a declared always-on local machine and the current generation. Handoff increments the generation and transfers dispatch once. An identical retry recovers that shift. The executor checks grant and shift deadlines at each effect and retry, along with the live kernel UTC clock and its durable high-water instant. The owner can revoke or cancel, and the deputy can hand back. Closure advances the generation and immediately fences the former dispatcher. Recovery and narrowing operations remain available when clock synchronization is uncertain. (j9h0)

The ordinary coordinator account manages its advisory reminder on its own daemon and named server with `rk cron list/add/rm`. At handoff it records the single matching entry ID; at handback, cancellation or expiry it verifies the row and removes it. The five-field cron schedule uses the daemon’s local time. Private status reports the fenced shift and operation evidence. Scheduling, delivery, recovery and cleanup operate independently of assignment, acknowledgment and expiry. See the [operating procedure](../../site/skill/coordinator.md#advisory-shift-reminder).

## Capability discovery and queue decisions

Authenticated status reports historical `assignments`, current `queue_order`, recorded `priorities`, the policy ceiling in `policy_mode` and currently available decisions in `mode` and `capabilities`. A worker sees its own assignments. Smart and auto require an owner decision grant binding an exact assignment ID and SHA-256 of the approved project configuration. The supported choices order that item first or later in the private queue. The owner can undo a recorded choice. (j9h0)

With an auto ceiling, an unopened choice reports smart. An open question reports auto only after its owner-eligible named fallback reaches both the UTC deadline and the elapsed timeout on the original boot, under current night policy, grant and shift bounds. Waiting, resolved or reversed questions offer no autonomous choice. A temporary mode override expires back to the configured default within the current grant and feature gates. Clock uncertainty parks new work. The real Linux sudo smoke verifies caller binding and the kernel’s unsynchronized-clock refusal. Positive assignment and timed-fallback coverage uses controlled clocks.

## Attended setup

Run `rk agent setup --coordinator single` in the project directory on the dispatch machine. Use `paired` on an always-on host with a laptop dashboard. Both starters use ask mode, zero paid budget and six disabled unattended controls. Setup reads the project's `coordinator.yaml`, falls back to the HexoKit config directory, and writes a starter in the project only when neither config exists. It also installs the skill and hooks for detected harnesses. The coordinator's `--dry-run` reports destinations and setup summaries without printing existing file bodies. `--yes` accepts the writes. The CLI and MCP `coordinator-tutorial` topic covers placement, startup and answering a question from the phone dashboard.

Under the HexoKit state home, setup creates empty `coordinator/grants.jsonl` and `coordinator/assignments.jsonl` if missing. These files confer no authority. Unattended use requires the administrator's protected store, host policy and distinct identities. Project YAML cannot select the grant store.

The default records directory is `coordinator/records/<project-id>/` under the state home. The project ID is the SHA-256 of the canonical worktree root (or project directory outside Git). A custom `records_dir` requires a matching absolute `--coordinator-records` argument. Records belong outside worktrees and synchronized folders. Setup creates missing journals, handover and seat directories, and cards. Reruns preserve populated files. Hook uninstallation leaves configuration and private records intact. (vxpj)

## Seats and session care

Each `workers[]` entry declares a lasting seat with a unique owner- or coordinator-chosen display name, a role and owned areas. Existing entries without areas start with an empty list. The SHA-256 of the seat's exact UTF-8 name locates its private card at `seats/<seat-id>.md` under the records directory. Names containing punctuation or slashes remain display text. Session numbering starts at one and advances once per occupant. Decisions, ledgers and reviews identify the participant as `<seat> session N`. (3zcc)

Ops checks worker, reviewer and coordinator `context_usage` through `rk mux panes --json` or `rk status --json`. The ratio of used tokens to capacity governs the configured thresholds. At the default 70% ops requests handover, and at 85% it stops assigning new tasks. A current pane indicator can fill a missing structured reading. Unknown usage leaves explicit owner-requested handover available. See [agent state](/run-kit/agent-state.md#current-context-usage).

## Handover and replacement

1. At every handover or switch, including self-handover, quiesce the outgoing session and its background jobs. Match its exact transcript on the session host through `rk skill restore` §4 or the provider’s session resolver. When necessary, corroborate cwd, time and role privately.
2. Copy the full transcript as opaque bytes beside the handover on the session or coordinator host. The archive directory is owner-only (`0700`) and outside worktrees and sync roots. Stage the file at `0600`, verify against the quiesced source, then publish atomically with no overwrite. The handover’s `Transcript: <path>` field holds its relative path. Archives stay separate from results branches, synchronization and automatic model input.
3. The outgoing session updates its seat card with role, areas, standing rules, lessons, pitfalls and chronological handover and archive links. Deduplicate retries by handover ID. Qualify links by host when records span machines. If matching, copying, verification or card update fails, mark the handover incomplete, retain the outgoing session and ask the owner.
4. For a replacement, journal intent and retain the predecessor. Use the same machine, worktree, harness, effective permissions and model, preferably a separate pane in the same window. Verify readiness and identity. Send “You are <seat>, continuing”, then the seat card, latest handover notes and project context step (`/fab-discuss` in fab). The incoming occupant leaves the archive link unopened and restates the assignment against the ledger and results.
5. Transfer ownership once under a higher generation. Confirm one real step under that generation before retiring the positively idle predecessor with a matching destructive grant. (3zcc)

The [design specification](../../specs/coordinator.md) defines the roles, reporting rules, gate dependencies and disclosure boundaries. (ueti)

## Delivery and deployment changes

A seat reads its live queue through the fixed sudo entry point and opens the immutable `briefs/<task>.md` at the exact granted Git revision. It acknowledges that operation before starting. An optional opaque wake-up only prompts a queue check. On a policy change or near the 32 MiB stream limit, the administrator fences the old entry point and reconciles all seats, archives policy and journals privately, then provisions a fresh bound state home with new IDs and explicit grants. Unresolved work remains parked. (j9h0)
