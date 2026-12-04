# Intake: Coordinator owner view

**Change**: 261204-cizn-coordinator-owner-view

## Why

An owner on a phone needs to see which seats are working, what needs a decision and how to answer without searching through worker panes.

## What Changes

Ship a read-only visual report as an installed skill resource. Reuse the existing web tile in the coordinator's own tab and its terminal for replies. The coordinator projects authorized summaries from local records into an isolated presentation directory. Show measured status, open question IDs with recommendations and alternatives, and recent decisions with undo. Calculate each lasting seat's logged decisions, review rounds, verified switches and measured time on transport tiers 2–4 in a stated reporting window. Unknown coverage stays visible. Never expose private ledger files, grants or transcripts through the file-serving root.

## Affected Memory

- `run-kit/coordinator`: (modify) owner report and metric sources.

## Impact

Static skill delivery through CLI and MCP. Uses existing present, web and terminal surfaces. The report uses the existing lasting-seat convention and attributes events across session boundaries. It requires no context telemetry.

## Open Questions

None.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Use the coordinator terminal for a direct owner answer. | The design names this trusted phone surface. | S:95 R:95 A:95 D:95 |
| 2 | Confident | Serve a separately authorized summary and a static renderer in a dedicated directory. | The existing file target serves its parent directory. | S:90 R:95 A:95 D:95 |
