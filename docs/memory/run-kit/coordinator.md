---
type: memory
description: "Coordinator startup, skill placement, feature gates, local records and revision-bound reviews across agent sessions."
---
# Coordinator

**Domain**: run-kit

## Entry points

Agent setup places a `/coordinator` pointer in the portable skills directory and, when the harness is available, the harness-specific directory. Setup preserves user-owned and linked placements. The static topics `coordinator`, `coordinator-config` and `coordinator-templates` are available from both `rk skill` and the MCP `skill_topic` tool.

## Operating contract

In fab projects each session starts with `/fab-discuss`. The coordinator reads the project configuration, private records, unresolved decisions and latest handover. The configuration topic includes a YAML example, its JSON Schema and the startup checks for each unattended capability. This release ships attended ask mode. Standing grants, paid work and the six unattended controls require an enforcing executor that this version does not supply. The templates topic provides eight copyable forms.

- A worker-editable record can reference a grant. The action-time check belongs to the owner-controlled executor on the dispatch host.
- Assignment generations fence old owners. A result must match the operation, attempt, generation and brief revision. Review conditions attach to the exact candidate head.
- The transport binds the host, server, pane and agent session. A refused action cannot retry on another tier. The coordinator uses minimum transient pane observations and retains only derived facts.
- Context indicators are advisory. An owner-requested handover works when the current-window measurement is unknown.

The [design specification](../../specs/coordinator.md) defines the roles, reporting rules, gate dependencies and disclosure boundaries. (ueti)
