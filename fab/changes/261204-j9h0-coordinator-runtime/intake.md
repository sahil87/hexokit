# Intake: Coordinator launcher, grants and deputy shifts

**Change**: 261204-j9h0-coordinator-runtime
**Created**: 2026-12-04
**Status**: Draft

## Why

The installed coordinator has a session-care procedure and config, but no launcher or trusted executor for a deputy shift. The owner needs one active dispatcher and bounded actions on a surviving host, including after sleep or restart. This is the runtime change stacked on the session-care delivery.

## What Changes

- Add a singleton `rk coordinator` launcher following the existing operator and skill kickoff conventions. Concurrent calls must resolve one coordinator for the addressed server. Keep the operator distinct and preserve its behavior. In a fab project prime project context before the coordinator role. Preserve an existing coordinator and its seat on repeated launch.
- Add private owner-controlled grant issuance, revocation and action-time checks following the field and authority contract in the coordinator spec. Keep authority outside worktrees and worker write access. Never take grants from a pane, a project file or a peer. Enforce actual identity and protected file ownership, narrow scope, UTC expiry and irrevocable revocation. Reject unsafe storage and unresolved authority including same-account worker write access. Any admitted operation must have an enforcing boundary at its effect, including retries. A prior standalone check cannot authorize a later arbitrary command.
- Support bounded deputy handoff and handback with one dispatcher, monotonically fenced generations, exact operations and idempotent acknowledgments on the dispatch host. Use the ordinary coordinator account’s existing daemon-local cron for its advisory reminder on the named server. The isolated service account runs only the fixed executor. Check the live grant, generation and deadline at every action independently of cron setup, delivery and cleanup. A stopped, revoked or expired deputy cannot dispatch new work. Reconcile uncertain or partially failed operations. Cover simultaneous transfers, deduplicated retries, restart, cancellation and partial cron failure. Expose a read-only status with enough evidence for an operator to reconcile the shift. Name the actual effects the executor can perform. Preserve default ask mode and the six off switches. Enable a requested capability only with its requisite live foundations. Preserve A9 mode expiry and pane disclosure and A7/A8 archive and seat protections.
- Reuse the existing project `machines` mapping for machine identity, reachability and sleep characteristics. No second machine database or duplicate networking layer. Keep project configuration descriptive and separate from the owner-controlled authorization store.
- Use the established repo placement for CLI verbs, backend primitives, embedded skill topics, public docs, specs and tests. The CLI is for owner and coordinator operators. Avoid expanding MCP/HTTP unless existing convention requires it. Reuse existing command/cron/session, lock and state-home primitives where applicable. No new UI, setup wizard, notification infrastructure or rollout tutorial in this PR. Existing operator queues and transport adapters retain their established behavior.
- Keep examples generic. Never use real grants, transcripts, paid APIs or live user workers for tests. Use temporary isolated roots/servers and synthetic inputs. No merges or changes to CI.

Under A4 smart and auto may be enabled for explicit private scheduling decisions. Bind each choice to an assignment, owner-reviewed config digest and revocable grant. An auto fallback requires its named choice, UTC deadline, boot-bound elapsed timeout and night policy. Preserve a durable reversal and report the actual supported scope in status.

## Affected Memory

- `run-kit/coordinator` for launcher, acting dispatcher, private grant store and gated actions.
- `run-kit/cron` and `run-kit/tmux-sessions` where this change adds a lifecycle or tmux contract.
- CLI reference for the new human/agent command surface.

## Impact

Adds a coordinator CLI and narrow action-time authorization surface, scoped to the current dispatch host. Uses the existing coordinator topics, state home and cron engine. PR 4 provides the owner view. PR 5 owns rollout, starters and combined setup.

## Open Questions

None blocking. Use the existing site and embedded coordinator topics for the startup checks and role procedures. Live operational trials follow the build.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Use the current operator convention for a per-server singleton and reuse the project machine declarations. | The owner named the operator precedent and requested reuse of existing verbs. | S:99 R:90 A:95 D:95 |
| 2 | Certain | Enforce authorization and expiry where the bounded effect is performed and treat cron as a reminder. | The safety foundations explicitly require checks on every action and retry. | S:100 R:90 A:95 D:97 |
| 3 | Confident | Use host-local private files and locking to serialize transitions, with deployment isolation as a gate. | The spec selects the state home and one dispatch host. | S:85 R:85 A:85 D:86 |

3 assumptions (2 certain, 1 confident, 0 tentative, 0 unresolved).
