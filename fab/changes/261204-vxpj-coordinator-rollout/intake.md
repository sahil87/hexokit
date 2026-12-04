# Intake: Coordinator rollout

## Why

An owner needs a single setup command to start attended coordination, retain existing harness hooks and carry each seat's identity across sessions.

## What Changes

Extend the existing agent setup entry point with an opt-in coordinator starter selection. Ship two complete starter coordinator.yaml files (single machine and laptop plus always-on host) and an installed coordinator tutorial topic. Setup uses the existing hook/skill installer, provisions empty private grant and assignment streams in the runtime layout, creates the project's records folder and one stable card per configured worker seat. Derive project-specific default record paths from a canonical project identity. Never publish private records or issue grants. A separate service and administrator provisioning remain necessary for privileged unattended use. Reuse PR 3's store constraints, including owner-controlled paths, and document this boundary.

Preserve existing user configuration, unrelated hooks sharing a matcher group, group metadata, order and seat history. Dry runs and declined consent must write nothing; repeated setup and interrupted setup are recoverable. Exercise this via real command paths with synthetic test homes. The standalone operator and ordinary hook setup keep their contracts.

## Affected Memory

- `run-kit/coordinator`: (modify) starter installation, records and tutorial.
- `run-kit/agent-state`: (modify) hook group preservation.

## Impact

Installed agent setup, tutorials, schema-checked starter files and private bootstrap storage. No new network service or CI change.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Keep starter creation opt-in on the existing setup command. | The rollout must work with existing harness hook and skill installation. | S:95 R:95 A:95 D:95 |
| 2 | Certain | Start both configurations in ask with an empty store. | The safety foundations keep unattended features disabled until separately provisioned. | S:95 R:95 A:95 D:95 |
| 3 | Certain | Preserve existing seat cards and all unrelated hook handlers. | Identity and user hooks survive setup, reruns and session resets. | S:95 R:95 A:95 D:95 |

## Open Questions

None.
