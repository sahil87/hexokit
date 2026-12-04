# Intake: Coordinator skill

**Change**: 261204-ueti-coordinator-skill

## Origin

The requested first delivery packages multi-machine coordination as a HexoKit skill. Two explicit amendments cover ledgers proposed during discussion and starting every fab session with /fab-discuss.

## Why

Workers can outlive a lead's context and the owner's working day. A fresh lead needs to recover the exact next step, the review evidence and the limits of the deputy's authority. Existing pane and operator verbs handle delivery. The missing piece is a policy for using them together.

## What Changes

- Ship the slash entry through the existing agent setup pointer mechanism. The installed binary serves the procedure, eight templates and a machine-readable coordinator.yaml schema through skill topics. This keeps the version with its verbs and serves the same content over MCP. A fab project may supply pane helpers, but coordinator must also work outside fab. The current kit retired /fab-operator. Use the existing mechanics where installed and preserve the coordinator's owner-only permission gate.
- Publish docs/specs/coordinator.md. Lead discusses and rules, ops dispatches, deputy acts on an expiring handoff. At startup run /fab-discuss first in fab projects, then read config, records, open decisions and latest handover. New and replacement workers read their assignment after project startup.
- Owner switches ask, smart or auto with an expiry. Default ask, auto timeout 30m, nighttime auto explicit. Distinguish protected, routine reversible and granted actions. Quote owner instructions with source, log each decision and its undo, check paid caps before spend.
- Watch each pane including self at 70% and 85%. Use pane indicators or comparable transcript counts. Handover at a known path, verify replacement identity, readiness, plan and first step before retiring a confirmed idle predecessor with approval.
- Plan independent queues, route reviews to a surviving machine, park blocks. Deputy has a hard deadline checked on every action, scheduled wakeup and handback. Prefer MCP, then CLI envelopes, then verified tmux and finally files and a results branch. An uncertain delivery requires reconciliation.
- Fresh reviewers receive code and brief. Prefer another model family. Publish a verdict with file and line evidence and stop after three rounds. Keep LEDGER, DECISIONS, WAITING, BUGS, DRIFT, REVIEWS, STANDING-OKS, per-switch handovers and per-item results. Lead proposes recurring ledgers with purpose, entry shape, writer and closure. Only owner approval registers them in ledgers. Close with a reason and retain retired ledgers.
- Supply worker and reviewer briefs, handover, away plan, deputy handoff, decision record, status and handback. Schema covers owner, autonomy, machines, workers, results, records, registered ledgers, protected branches, standing OKs, budgets, reviews and context.

A status, handback or other report opens with a picture (flow, timeline, before/after or cards), one or two lines of prose per section, and details collapsed or linked.

### Safety foundations

Treat grant and revocation data on the owner-controlled dispatch host outside worker write access as the only source of authority. Check UTC expiry, revision, actor, limits and destination at execution and retry. A worktree mirror or quote cannot grant. A stop wins and conflicting instructions park. Never turn a one-off reversal into policy. One dispatcher journals intent, fences assignments by generation, quiesces background jobs, verifies replacement read-only and reconciles dirty trees and last acknowledgment on restart. Require operation IDs and acknowledgments; reconcile remote ref after ambiguous push. Permission, auth, busy and protected refusals end the attempt across tiers. Confirm plain input before any enabled literal send; never force or blindly press Enter. Cron only reminds. Reserve a bounded worst-case cost atomically outside prompts, quarantine failed, out-of-scope or unauthenticated workers. Keep records local, push opaque IDs only, keep raw captures out of records and reviewer inputs, inspect bundle ranges, gate publication. Bind verdicts to brief revision, base, head and reviewer. Verify conditions on that head; preserve must-fix at round limit. Unknown decision classes require owner input. Context samples must be current and tied to the session, with used, capacity, source and timestamp.

### Release boundary

Ship all modes and roles in PR 1. Default to ask with smart, auto, deputy, automatic retirement, tier-3 writes and failover individually off. Check the owner opt-in and external enforcing prerequisites at startup and at effect time. Missing support keeps the corresponding feature disabled. PR 2 carries only context telemetry. A third change addresses missing substrate support after checking existing verbs. The pilot follows the build.

## Affected Memory

- `run-kit/coordinator`: (new) skill entry, configuration and evidence contracts.
- `run-kit/operator-brief`: (modify) shared pointer installation alongside the operator.

## Impact

Changes affect static CLI/MCP topic discovery, agent setup and user documentation. Agent-state telemetry is a separate change. Existing operator invocation and file ownership rules must hold.

## Open Questions

None for this delivery.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Use a separate setup pointer and embedded topics. | Current operator packaging and the requested independent slash invocation establish both surfaces. | S:95 R:90 A:95 D:95 |
| 2 | Certain | Start with pane readings and keep telemetry separate. | Explicit delivery split. | S:100 R:95 A:100 D:100 |
| 3 | Confident | Use a fenced JSON Schema and YAML example in a dedicated embedded topic. | Usable offline via either transport and testable with the existing schema library. | S:80 R:90 A:80 D:90 |

3 assumptions (2 certain, 1 confident, 0 tentative, 0 unresolved).
