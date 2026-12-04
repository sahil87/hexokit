# Plan: Coordinator rollout

## Requirements

- R1. The owner can install a schema-valid starter and all setup artifacts from one existing command, or preview it. Checking a project config must never let it designate a trusted grant store. Support existing valid configurations, ensure private records stay outside worktrees and keep previously populated files intact.
- R2. Support the service runtime's protected store layout. A blank local store is for initial attended setup only. Setup neither provisions privileged identities nor authorizes an action. Each seat gets a stable opaque card path with role, areas, rules, lessons, pitfalls and chronological session links.
- R3. Mixed hook groups preserve foreign children, order and metadata on install, rerun and uninstall, including the dry-run path.
- R4. Ship two real starter files and a CLI/MCP tutorial with novice-usable commands, phone/terminal paths, and the local versus always-on trust boundary.

## Tasks

- [x] T001 Add single-machine and laptop/always-on YAML starters and schema validation coverage.
- [x] T002 Provision private empty streams with compatible runtime checks, atomically preserving existing files.
- [x] T003 Create per-project records and durable per-seat cards safely for starter and existing configurations.
- [x] T004 Extend existing agent setup consent and dry-run behavior and retain user handlers in mixed groups.
- [x] T005 Ship, register and sync the tutorial and update the coordinator spec and install help.
- [x] T006 Exercise the combined command, preview, re-run, refusal paths and mixed hook lifecycle with isolated fixtures.

## Acceptance

- [x] A-001 The ordinary setup command plus the selected starter installs hooks, skill, config, private grant store, records and cards. Dry run is side-effect-free. <!-- Verification: Focused combined CLI lifecycle tests verified dry-run, installation, populated private streams, records and skill placement. -->
- [x] A-002 Both starters satisfy the shipped schema and protect attended defaults. Each card preserves user-selected identity, role, areas and prior history. Reruns and invalid inputs preserve user data. <!-- Verification: Both embedded starters pass schema checks. Existing config, independent seat identity, custom records and appended card history survive reruns. -->
- [ ] A-003 Foreign hook handlers in mixed groups keep their original content, order and metadata after install, rerun, preview and uninstall. <!-- Verification: The synthetic CLI fixture lost a user command updating @local_badge from the legacy state value. Repair the handler ownership test. -->
- [x] A-004 The tutorial is discoverable and byte-identical through existing transports, and documents usable steps for both placements and private storage. <!-- Verification: CLI topic discovery and canonical byte parity passed. The MCP topic allowlist includes the tutorial, which documents both host placements and the phone workflow. -->
- [x] A-005 Unsafe paths, symlinks or user-controlled config cannot replace or authorize a trusted grant store. <!-- Verification: Checked fixed state-home selection, explicit confirmation of a distinct custom records root, no-follow and exclusive publication, and rejection of linked streams and worktree paths. -->

## Deletion Candidates

None — this change adds new functionality without making existing code redundant.

## Deferred Findings

- should-fix — `docs/site/skill/coordinator-tutorial.md:18` — The preview delegates to the existing full settings and shell-artifact diff, which can include unrelated private environment or hook values. Describe the preview as an owner-local action and keep its output off shared terminals, reports and agent input, or provide a summary-only coordinator preview.
