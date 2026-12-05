# Plan: `rk context` — save and load an agent's context as a note

**Change**: 261205-5g9b-rk-context-save-load  
**Intake**: [intake.md](intake.md)

## Requirements

### Run Kit: State home

#### R1: Private location and migration
The CLI SHALL resolve `contexts/` through `apphome.StateDir`, including XDG fallback and legacy resolution. Migration MUST copy the context tree and hold legacy state while it has the only copy. This requirement covers the daemon's home migration (`homemigrate.Migrate`) and legacy cleanup, as the intake's § Home migration specifies. When a writer other than that migration activates the new state home first (for example code-bridge creating `hexokit/cb`), migration is skipped for every state folder; `contexts` then behaves like `cron` and `snapshots` (held in the legacy home, not deleted), and making such notes addressable is out of scope for this change. <!-- rework: review cycle 2: scope corrected to the intake -->

- **GIVEN** a note exists only in the legacy state home
- **WHEN** state migrates or legacy cleanup runs before the note has been copied
- **THEN** the note is carried forward or the legacy home is held

### Run Kit: Context store

#### R2: Exclusive, validated Markdown saves
The store MUST accept at most 65,536 bytes of nonblank UTF-8 without NUL, validate the optional repeatable identifier (up to 64 characters, excluding id-shaped names), and generate a UTC `YYMMDD-xxxx` id with a cryptographically random lowercase alphanumeric suffix. It MUST publish one complete `<id>.md` file per save, retry collisions within a fixed bound, and preserve an existing id. New directories and files MUST be private (0700 and 0600, subject to umask). The file MUST carry the version-1 YAML header and preserve the body, adding a final newline if needed. Underivable header fields MUST be absent.

- **GIVEN** a valid body starting with its own delimiter and an id collision
- **WHEN** a note is saved
- **THEN** the existing file is unchanged and the complete note is available under a different id

#### R3: Bounded reads and exact resolution
The store MUST resolve a validated id directly or a valid name by exact match, newest `saved_at` first with descending id as the tie-break. It MUST return the selected file verbatim. Listing MUST return sorted headers and metadata, support exact name filtering, ignore foreign entries, skip corrupt notes with diagnostics, and return an empty result when the directory is absent.

- **GIVEN** duplicate names, a foreign file, and a corrupt note
- **WHEN** a caller lists notes or loads by name
- **THEN** the corrupt note is reported and skipped, and the latest matching note is selected

### Run Kit: CLI and discovery

#### R4: Best-effort caller facts
The CLI MUST reuse the caller's tmux context and reconciled pane read, and stamp `agent` and `agent_session` only for a live identity. The transcript registry MUST permit resolving existing file-backed transcripts without materializing artifacts. The CLI MUST derive cwd, main checkout root, branch and full HEAD independently where available. Bounded probe errors MUST leave the save usable and produce a stderr note.

- **GIVEN** a linked checkout on a branch and a live OpenCode identity
- **WHEN** a note is saved
- **THEN** the note has git and agent facts, with no transcript export or pointer

#### R5: Visible context commands and output contracts
The top-level family MUST expose `save`, `load` and `list` with layered help. Save MUST refuse terminal stdin, read at most cap plus one byte and print the id or a JSON receipt. Load MUST require one explicit selector and print the document verbatim, with the selected id and disambiguation on stderr. List MUST default to ten human rows and a truncation notice, support `--all` and `--name`, and return all matching rows with the intake's fixed JSON keys. Data MUST survive `--quiet` while chatter is suppressed. Usage and operational failures MUST follow the standard 2 and 1 exit classes, including the shared JSON RunE envelope.

- **GIVEN** more than ten notes and a repeated name
- **WHEN** a caller lists them or loads one while using `--quiet`
- **THEN** the human default is capped, JSON can show every match, and quiet load still prints the entire picked document

#### R6: Embedded skill and MCP mirror
The static context skill MUST provide save and load instructions, contracts and the handoff template within the topic budget. The core skill MUST index it and document the save receipt. The live topic, embedded copies and MCP skill enum MUST agree. The context verbs SHALL remain outside the MCP tool allowlist.

- **GIVEN** a CLI or MCP skill reader
- **WHEN** it asks for the context topic
- **THEN** it receives the canonical instructions, with the note commands available through the CLI

#### R7: Scope and project documentation
The README and CLI layering spec MUST identify the flat command family. The constitution MUST name the owner and role of the context files at version 2.6.0. The earlier agent-context plan MUST receive the scoped status note described in intake.

- **GIVEN** a maintainer reading project docs or the earlier plan
- **WHEN** they look for what ships
- **THEN** they can identify the same-host note workflow and the remaining scope

#### R8: Validation
The apply stage MUST exercise the new store, CLI, migration and discovery behavior in tests, run the backend and lint recipes, and perform a manual round trip in an isolated state home. This CLI-only change requires no UI recording.

- **GIVEN** an isolated state home
- **WHEN** a caller saves from a pipe, lists and loads by both selectors, and checks refusal cases
- **THEN** command output and exit status match the contracts without touching live notes

### Non-Goals

- Cross-host transfer, usage metrics, dashboard work, Conductor policy and PR #1258
- Transcript copying, code or diff transport, deletion, pruning and MCP access to the note store

## Tasks

### Phase 1: Setup

- [x] T001 Add state leaf and migration support in `app/backend/internal/apphome/apphome.go`, `app/backend/internal/apphome/apphome_test.go`, `app/backend/internal/homemigrate/homemigrate.go`, `app/backend/internal/homemigrate/homemigrate_test.go` and `app/backend/internal/homemigrate/legacyhomes_test.go`. <!-- R1 --> <!-- rework: review cycle 1: legacy cleanup can delete the only copy of a context when both homes hold different notes -->

### Phase 2: Core Implementation

- [x] T002 Implement validation, versioned Markdown and exclusive publish in `app/backend/internal/agentcontext/store.go`, `app/backend/internal/agentcontext/format.go`, `app/backend/internal/agentcontext/store_test.go` and `app/backend/internal/fsatomic/fsatomic.go`. <!-- R2 -->
- [x] T003 Add sorted listing and exact load with corruption handling in `app/backend/internal/agentcontext/read.go` and `app/backend/internal/agentcontext/read_test.go`. <!-- R3 --> <!-- rework: review cycle 1: a stored body with a NUL or invalid UTF-8 is listed and loaded without a diagnostic --> <!-- rework: review cycle 2: a stored body without its final newline (a truncated note) is still listed and can win name lookup -->
- [x] T004 Add best-effort caller metadata in `app/backend/cmd/rk/context_facts.go` and `app/backend/cmd/rk/context_facts_test.go`, with file-backed lookup in `app/backend/internal/transcript/adapter.go` and the capability declaration in `app/backend/internal/transcript/opencode.go`. <!-- R4 --> <!-- rework: review cycle 1: pane facts ignore a custom tmux -S socket; the transcript lookup has no deadline; a waiting Codex pane triggers a transcript read --> <!-- rework: review cycle 2: TestPaneIdentityAtSocketCtx builds its socket path under TMPDIR and fails with a long TMPDIR (Unix socket path limit) -->

### Phase 3: Integration & Edge Cases

- [x] T005 Wire CLI help, streams, flags and exit codes in `app/backend/cmd/rk/root.go`, `app/backend/cmd/rk/context.go`, `app/backend/cmd/rk/context_save.go`, `app/backend/cmd/rk/context_load.go`, `app/backend/cmd/rk/context_list.go` and `app/backend/cmd/rk/context_test.go`. <!-- R5 --> <!-- rework: review cycle 1: unknown verb exits 0; stdout write errors are discarded; save picks the directory before a migration can switch the active home; duplicated column helper -->
- [x] T006 Publish the topic in `docs/site/skill/context.md` and `docs/site/skill.md`, sync with `scripts/sync-skill.sh` into `app/backend/cmd/rk/skill/context.md` and `app/backend/cmd/rk/skill/skill.md`, and wire `app/backend/cmd/rk/skill.go`, `app/backend/cmd/rk/skill_test.go` and `app/backend/internal/mcp/policy.go`. <!-- R6 -->

### Phase 4: Polish

- [x] T007 Update `README.md`, `docs/specs/cli-layering.md`, `fab/project/constitution.md` and `fab/plans/sahil/26-12-05-agent-context.md`. <!-- R7 -->
- [x] T008 Run the `justfile` lint and backend gates and validate the built `app/backend/cmd/rk/root.go` CLI with a throwaway state home. <!-- R8 --> <!-- rework: review cycle 1: re-run the gates after the fixes --> <!-- rework: review cycle 2: re-run the gates after the fixes -->

## Acceptance

### Functional Completeness

- [x] A-001 R1: Context notes resolve through the shared state home; the daemon's home migration copies `contexts/` and a save is serialized with it; legacy cleanup holds the legacy home while it has the only copy of any note. Activation of the new home by another writer is out of scope (see R1). <!-- review: Verified that the daemon copies contexts under the same lock used by save, and that cleanup retains a legacy note until an identical copy exists. The migration, concurrent-save and cleanup tests passed. -->
- [x] A-002 R2: Each successful save publishes one private Markdown file with correct id, versioned header and preserved body. <!-- review: Verified the private modes, header, input byte count, and final newline in an isolated save. -->
- [x] A-003 R3: Id and exact name resolve correctly, and listing returns the sorted filtered records. <!-- review: The CLI reported a truncated note during listing, returned the older complete file by name, and exited 1 with empty stdout when asked for the truncated id. -->
- [x] A-004 R4: Available caller facts are stamped and unsupported transcript providers leave the pointer absent. <!-- review: The caller's exact socket is used for the live identity. The waiting Codex test confirms it skips the runtime status query, and OpenCode still omits the transcript pointer. -->
- [x] A-005 R5: Help and output contracts hold for all three registered commands. <!-- review: Verified bare group help, error exits, data streams and failed writes for plain and JSON output. Published notes survived receipt errors. -->
- [x] A-006 R6: Both skill entry points expose identical context guidance and MCP has no note-store tool. <!-- review: Compared the compiled core and topic byte-for-byte with their canonical pages. The MCP change adds only the topic enum value. -->
- [x] A-007 R7: The CLI reference, architecture, constitution and earlier design plan describe the shipped scope. <!-- review: Verified the command reference, flat-family spec, constitution amendment and scope note against R7. -->
- [x] A-008 R8: Recipe and manual verification results are recorded. <!-- review: Apply recorded its recipe results, base comparison and isolated CLI run under Notes. -->

### Scenario Coverage

- [x] A-009 R1: An uncopied context holds the legacy home even when the new home already exists. <!-- review: Cleanup holds the legacy home for missing notes and conflicting bytes under the same id. The regression test also verifies cleanup after every copy matches. -->
- [x] A-010 R2: Collision, permissions, body size boundary, delimiter handling and YAML round-trip are exercised. <!-- review: The store tests cover collisions, file modes, the exact size limit, delimiters and YAML-significant metadata. -->
- [x] A-011 R3: Repeated names, ties, absent state and invalid files are exercised. <!-- review: The store regression covers an unterminated body alongside malformed headers, invalid bytes, duplicate names and ordering ties. Cap-sized inputs with and without an existing newline both round-tripped. -->
- [x] A-012 R4: No-pane, live-pane, OpenCode, linked checkout, detached and unborn states are covered. <!-- review: The caller-facts tests passed, and the live custom-socket identity test passed with both 55-byte and 132-byte TMPDIR paths. -->
- [x] A-013 R5: The help manifest, TTY refusal, stream split, list cap and JSON keys are verified. <!-- review: The CLI tests cover the manifest, pseudo-terminal refusal, output streams, row limit and receipt keys. -->
- [x] A-014 R6: The topic index, examples, byte parity and enum mirror are checked by tests. <!-- review: The topic tests check byte parity, command examples and indexing. The MCP test checks the enum mirror. -->

### Edge Cases & Error Handling

- [x] A-015 R2: Invalid names and bodies fail before publishing any file. <!-- review: Store and CLI tests exercise invalid labels, blank text, NUL, invalid UTF-8 and oversized input. -->
- [x] A-016 R3: Traversal is rejected before lookup, and nonregular entries cannot serve as notes. <!-- review: The store validates selectors before lookup, opens the leaf without following links, and checks its file type. -->
- [x] A-017 R4: Failed tmux or git probes allow saving with available facts. <!-- review: The CLI tests exercise failed tmux and git probes and verify that the note still saves. -->
- [x] A-018 R5: Missing selectors, bad input and operational errors carry the specified exit classes. <!-- review: The built CLI returned 2 for an unknown verb and 1 for failed output writes. Missing-selector and missing-note tests passed. -->

### Code Quality

- [x] A-019 Pattern consistency: Go layering and alongside tests match adjacent command and storage code. <!-- review: The Cobra commands delegate to the store and metadata helpers, with tests alongside each package. -->
- [x] A-020 No unnecessary duplication: Existing layout, validation, atomic-write, output and identity utilities are reused. <!-- review: The code-host and context tables now share optionalColumn. Both pane read paths share the liveness parser. -->
- [x] A-021 Readability: Focused functions and named limits express the file and CLI contracts. <!-- review: The store separates parsing, publishing and lookup and names its body, header and collision limits. -->
- [x] A-022 State discipline: Reads derive from files at invocation time and successful saves publish before acknowledging. <!-- review: Save selects the state home and publishes under the daemon migration lock before printing the id. The save-during-migration test loaded that id from the active home. -->
- [x] A-023 Test coverage: New behavior and failure modes have focused regression tests. <!-- review: Focused tests cover the daemon migration lock, retained legacy copies, truncated notes and custom-socket identity. The previously failing long-TMPDIR case passed. -->

### Security

- [x] A-024 R2: Concurrent publication cannot replace any existing note or reveal an unfinished file. <!-- review: Publication closes the temporary file before linking it exclusively. The collision and concurrent-writer tests preserve the winning file. -->
- [x] A-025 R4: Git and tmux subprocesses use bounded contexts and explicit arguments. <!-- review: Git and tmux calls use explicit arguments and deadline-bound contexts. -->
- [x] A-026 R6: Only the public documentation topic is added to the MCP policy. <!-- review: The only change to the MCP policy is the context entry in skillTopicIDs. -->

## Notes

`No recording: CLI only, no UI behavior`

Apply verification:

- `just lint` reported zero issues. Focused `just test-backend` runs passed.
- The built CLI passed isolated save, list, id and name load, stream separation, refusal exit codes, skill output and help-dump checks.
- The full `just test-backend` run failed in `rk/api` at `TestTerminals_IsoSharedSessionSurvivesFirstClientDeath`. Every other package passed.
- The package-only `rk/api` rerun failed that relay test and `TestSessionOrder_POST_triggersBroadcast`. Targeted base runs at `1cae31d2` reproduced both failures. A separate full `rk/api` run at the base passed.

Review cycle 1 rework passed `just lint`, focused backend checks, and the full `just test-backend` suite, including `rk/api`. The isolated built CLI passed the save/list/load round trip, help and refusal checks, and write-failure checks against `/dev/full`. Failed save receipts left the published notes available.

Review cycle 2 rework passed `just lint` and the full `just test-backend` suite. The custom-socket and focused context tests passed under a 132-byte `TMPDIR`. In an isolated built CLI run, listing reported the truncated note, loading by name returned the older complete note, and loading the truncated note by id exited 1.

Apply checks tasks and leaves acceptance verification to review.

## Deletion Candidates

- None — this change adds new functionality without making existing code redundant.

## Deferred Findings

- scope — `app/backend/cmd/rk/context_save.go:71` — When a writer other than the daemon's home migration activates the new state home on an unmigrated install (code-bridge creating `hexokit/cb`), migration is skipped. A context saved to the legacy home is held, not deleted, but `load` and `list` no longer find it. The same gap applies to `cron` and `snapshots`. Closing it needs a decision on reading from two state homes, which the intake does not cover.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Publish via a same-directory hard link using the existing atomic-write utility. | The final path is created exclusively by the filesystem. Writers do not need the advisory lock used for mutable cron and operator files. | S:95 R:85 A:95 D:90 |
| 2 | Certain | Save receipt counts stdin bytes and list counts stored body bytes. | The receipt describes the input. Listing describes the durable file, which may include one appended newline. | S:90 R:95 A:95 D:85 |
| 3 | Certain | Preserve trailing newlines already in the body. | Byte preservation is explicit, and adding a newline only when absent meets both formatting and storage requirements. | S:95 R:90 A:95 D:90 |
| 4 | Certain | Use a bounded `symbolic-ref` fallback when the combined rev-parse probe fails inside a repository. | Git cannot resolve unborn HEAD as an object. A separate fallback preserves the requirement to stamp its branch. | S:95 R:90 A:95 D:90 |

4 assumptions (4 certain, 0 confident, 0 tentative).
