---
type: memory
description: "Coordinator startup, skill placement, feature gates and revision-bound reviews. Covers named worker seats, context thresholds, private transcript archives and handover recovery."
---
# Coordinator

**Domain**: run-kit

## Entry points

Agent setup places a `/coordinator` pointer in the portable skills directory and, when the harness is available, the harness-specific directory. Setup preserves user-owned and linked placements. The static topics `coordinator`, `coordinator-config` and `coordinator-templates` are available from both `rk skill` and the MCP `skill_topic` tool.

## Operating contract

Fresh sessions in fab projects begin with `/fab-discuss`. Coordinators read project configuration, private records, unresolved decisions and the latest handover. New workers then read their brief. Replacements continuing a seat use the sequence below. The configuration topic includes a YAML example, its JSON Schema and startup checks. The shipped skill supports attended ask mode. Standing grants, paid work and the six unattended controls require an enforcing executor. The templates topic provides nine forms, including the seat card.

- A worker-editable record can reference a grant. The action-time check belongs to the owner-controlled executor on the dispatch host.
- Assignment generations fence old owners. A result must match the operation, attempt, generation and brief revision. Review conditions attach to the exact candidate head.
- The transport binds the host, server, pane and agent session. A refused action cannot retry on another tier. The coordinator may read the minimum pane lines needed for identity, context, prompt or dialog classification and quiescence. Raw pane captures stay transient and outside other models’ input. The coordinator records derived observations and keeps handover archives in the owner’s private records.

## Seats and session care

Each `workers[]` entry declares a lasting seat with a unique owner- or coordinator-chosen display name, a role and owned areas. Existing entries without areas start with an empty list. A separate opaque ID locates the private seat card. Names containing punctuation or slashes remain display text. Session numbering starts at one and advances once per occupant. Decisions, ledgers and reviews identify the participant as `<seat> session N`. (3zcc)

Ops checks worker, reviewer and coordinator `context_usage` through `rk mux panes --json` or `rk status --json`. The ratio of used tokens to capacity governs the configured thresholds. At the default 70% ops requests handover, and at 85% it stops assigning new tasks. A current pane indicator can fill a missing structured reading. Unknown usage leaves explicit owner-requested handover available. See [agent state](/run-kit/agent-state.md#current-context-usage).

Temporary mode expiry restores the configured default, subject to current grants and feature gates. The configured default is the maximum authority available at expiry.

## Handover and replacement

1. At every handover or switch, including self-handover, quiesce the outgoing session and its background jobs. Match its exact transcript on the session host through `rk skill restore` §4 or the provider’s session resolver. When necessary, corroborate cwd, time and role privately.
2. Copy the full transcript as opaque bytes beside the handover on the session or coordinator host. The archive directory is owner-only (`0700`) and outside worktrees and sync roots. Stage the file at `0600`, verify against the quiesced source, then publish atomically with no overwrite. The handover’s `Transcript: <path>` field holds its relative path. Archives stay separate from results branches, synchronization and automatic model input.
3. The outgoing session updates its seat card with role, areas, standing rules, lessons, pitfalls and chronological handover and archive links. Deduplicate retries by handover ID. Qualify links by host when records span machines. If matching, copying, verification or card update fails, mark the handover incomplete, retain the outgoing session and ask the owner.
4. For a replacement, journal intent and retain the predecessor. Use the same machine, worktree, harness, effective permissions and model, preferably a separate pane in the same window. Verify readiness and identity. Send “You are <seat>, continuing”, then the seat card, latest handover notes and project context step (`/fab-discuss` in fab). The incoming occupant leaves the archive link unopened and restates the assignment against the ledger and results.
5. Transfer ownership once under a higher generation. Confirm one real step under that generation before retiring the positively idle predecessor with a matching destructive grant. (3zcc)

The [design specification](../../specs/coordinator.md) defines the roles, reporting rules, gate dependencies and disclosure boundaries. (ueti)

## Owner view

Lead or acting ops renders the approved records projection with the installed coordinator-view topic. A dedicated presentation directory contains only its HTML. The existing Web and Terminal tiles let an owner read the visual report and directly answer a current, unique question ID from the phone. For each continuing seat the report deduplicates decisions, review rounds and committed switches and totals verified tier intervals over a UTC window. Gaps remain visible. (cizn)
