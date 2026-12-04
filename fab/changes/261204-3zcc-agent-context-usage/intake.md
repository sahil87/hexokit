# Intake: Current context usage in agent state

**Change**: 261204-3zcc-agent-context-usage

## Origin

The coordinator needs a current-window measurement for handovers. This is delivery 2 of five and stacks on the coordinator skill until that change merges.

## Why

A lifecycle state says whether a pane is busy. It cannot tell ops whether a worker is close to exhausting its current context. Lifetime usage, guessed model capacities and stale samples can trigger the wrong handover.

## What Changes

Expose optional per-pane current context usage through the normal JSON paths of mux panes and status, preserving the existing envelopes, counts, state and human summaries. Include used tokens, capacity, measurement basis, observation timestamp and agent session identity. Measurements are hints; unsupported or stale observations are unknown. Reset after compaction, model or session changes, and process replacement. Keep the last verified reading while the same context is idle. Explicit handover remains available without a reading.

Apply agent-state's derive-first rule. For a harness with a session transcript containing a trustworthy recent current-window observation, derive from the existing provider artifact at read time, using bounded work and existing transcript resolution. In particular distinguish the latest model request occupancy from cumulative usage. An ephemeral fact supplied only by the running harness can be delivered via the existing agent hook convention. Support a real documented producer, for example a status-line callback carrying current usage and effective capacity, without replacing the owner's existing status-line setup. Unsupported hooks must not fabricate a measure. For telemetry, no daemon state, new state files, raw transcript disclosure, new UI, or database. Cover missing, malformed, mismatched, stale, reset and valid inputs. Document actual integration and supported sources.

Owner amendment A7 adds a private full transcript archive at every handover and switch. Reuse restore matching, link the local copy from the handover and keep archive contents out of publication, sync and automatic model input.

A8 gives workers lasting named seats across resets. Configuration declares each seat, an outgoing session maintains its private card and archive history, and a replacement receives the same seat name, card and latest handover before loading project context.

A9 corrects the earlier mode expiry and pane inspection contracts. At expiry restore the configured default within its gates. Permit minimal, read-only, transient pane text for context, identity and prompt or dialog classification. Exclude raw text from records and model transfers.

## Affected Memory

- `run-kit/agent-state`: (modify) observation ownership, validity and JSON projection.
- `run-kit/coordinator`: (modify) use structured context when available and preserve indicator fallback.

## Impact

Touches backend agent state, hook adapter, CLI JSON projections, tests and the agent-state specification. Keep unrelated protocol or UI changes outside the PR.

## Open Questions

None. Unavailable measurements are unknown.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Keep artifact-derived observations out of stored state. | The constitution and design require derivation. | S:100 R:95 A:95 D:100 |
| 2 | Certain | Keep telemetry per session and optional. | Existing readers and unsupported harnesses must continue to work. | S:98 R:95 A:95 D:95 |
| 3 | Confident | Document observation validity across idle time and supported sources. | Verify identity and reset events before presenting the last measured request. | S:70 R:80 A:75 D:80 |

3 assumptions (2 certain, 1 confident, 0 tentative, 0 unresolved).
