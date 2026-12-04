# Plan: Coordinator skill

**Change**: 261204-ueti-coordinator-skill
**Intake**: `intake.md`

## Requirements

### R1. Coordination protocol
The spec and installed procedure MUST cover roles, startup, decision authority and expiries, handover, away work, all transport tiers, review gates, standard records and owner-approved additional ledgers.
Given a switched worker in a fab project, when it starts, then it runs /fab-discuss before reading the handover. Given a timed-out protected request, then the deputy parks it even in auto.

### R2. Configuration and forms
Users MUST be able to retrieve eight usable Markdown forms, a YAML example and its schema through the installed binary. Given a malformed grant or unknown mode, when validated against the schema, then validation fails.

### R3. Distribution
Agent setup MUST install and remove a discoverable pointer under its usual consent and ownership rules. Given a user-owned skill or a dry run, then setup preserves the files. The CLI and MCP MUST expose the same topics and core discovery.

### R4. Safety foundations
Authority MUST be evaluated at effect time through a worker-inaccessible grant store and a single fenced dispatcher. Given uncertain delivery, stale identity, a denied prompt or changed head, then fallback cannot repeat or publish the effect. An unavailable enforcing executor keeps operations requiring it disabled.

## Tasks

- [x] T001 Write docs/specs/coordinator.md, index it and implement the procedure in docs/site/skill/coordinator.md. <!-- R1 -->
- [x] T002 Add coordinator-config.md and coordinator-templates.md under docs/site/skill, with schema/example conformance tests. <!-- R2 -->
- [x] T003 Register and sync the topics, extend agent_setup_operator_skill.go and cover installation, upgrade and removal. <!-- R3 -->
- [x] T004 Exercise skill byte parity, discovery, setup and repo checks. <!-- R3 -->

- [x] T005 Apply the safety foundations and disclosure rules to the spec, installed procedure, templates and configuration. <!-- R4 -->

## Acceptance

- [x] A-001 R1: Startup, decision and expiry rules cover lead, ops, deputy and replacement workers. Protected actions stay parked until authorized. <!-- Verification: Verified startup order, role limits, protected decisions and deadline behavior in the installed procedure and spec. -->
- [x] A-002 R1: The spec and topics cover context thresholds, verified switches, away queues, tier-specific delivery and review evidence, and the full ledger lifecycle. <!-- Verification: Verified the transport table binds sends to the intended host and server, and distinguishes MCP state or readiness waits from CLI file waits. The other protocol checks passed on initial review. -->
- [x] A-003 R2: All eight forms and a validated example and schema are available offline. Status and handback lead with a picture, use one or two lines per section and collapse or link detail. <!-- Verification: Verified eight forms and both rendered report structures. TestCoordinatorConfigSchema validated the shipped example and rejected invalid inputs. -->
- [x] A-004 R3: CLI and MCP enumerate the topics and return canonical bytes. Setup handles both placement tiers, consent, ownership and uninstall. <!-- Verification: Topic parity, discovery, tier placement, link preservation and uninstall passed. TestCoordinatorInstallIgnoresAbsentHarnessPath exercises the normal setup entry point and verifies installed portable content. -->
- [x] A-005: The change uses existing install and discovery mechanisms and preserves existing operator behavior. <!-- Verification: The shared installer checks harness availability before inspecting its path on install. Scoped operator and coordinator tests passed, including link preservation on install and uninstall. -->

- [x] A-006 R4: All six unattended features default off and fail closed at startup without configured enforcement. All six safety foundations and corrected transport, default and telemetry semantics are explicit in the shipped skill and spec. <!-- Verification: Verified the six feature gates, server binding and observer disclosure rules in the installed skill and spec. Raw captures stay with the local observer. An unavailable observer yields unknown. -->

## Assumptions

0 assumptions.

## Deletion Candidates

- None — this change adds new functionality without making existing code redundant.
