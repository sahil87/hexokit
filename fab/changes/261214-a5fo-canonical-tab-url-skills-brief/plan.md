# Plan: Canonical Tab URL Skills, Operator Brief, and Addressing Spec (T4)

**Change**: 261214-a5fo-canonical-tab-url-skills-brief
**Intake**: `intake.md`

## Requirements

### Operator Brief: Canonical Tab URLs

#### R1: Pure `RenderBrief` `- tab_url:` line and escalation citation rule
`operator.BriefInput` (`app/backend/internal/operator/brief.go`) SHALL accept optional `CanonicalOrigin string` and `PaneWindows map[string]string` fields while keeping `RenderBrief` completely pure (zero subprocesses, zero network/tmux I/O, byte-identical output for identical input). For each affected `pane`-kind item block (`it.Kind == KindPane`), `writeItemBlock` SHALL resolve the item's window ID (`@N`) from `in.PaneWindows[scope.pane]` (falling back to `scope.window` or `scope.window_id` when present) and, when a valid window ID and server label resolve, emit `- tab_url: <canonicalURL>` (via `tabaddr.FormatCanonicalURL(in.CanonicalOrigin, server, windowID, "")`) when `in.CanonicalOrigin` is non-empty and valid, or fall back to `- tab_url: <server>/@N` (via `tabaddr.FormatShort("", server, windowID, "")`) otherwise. Non-pane items and unspawned pane items with no resolvable window ID MUST omit `- tab_url:`. `app/backend/internal/operator/brief_rules.md` SHALL instruct runs under `### Notifications and escalation` to cite an affected pane item's `tab_url` when present in its brief block, preserving all existing brief rule assertions, `-L <server>` command shapes, and the 40 KiB `rulesBudget`.

- **GIVEN** a `BriefInput` with `Server: "work"`, `CanonicalOrigin: "https://hk-loom2.tail1234.ts.net"`, `PaneWindows: {"%7": "@12"}`, and a changed `pane` item whose `scope.pane` is `"%7"`
- **WHEN** `operator.RenderBrief` renders the brief
- **THEN** the item's block under `## Affected items` contains `- tab_url: https://hk-loom2.tail1234.ts.net/work/12`
- **AND** calling `RenderBrief` twice with the same input returns byte-identical output without touching disk or tmux

- **GIVEN** the same `BriefInput` with `CanonicalOrigin: ""`
- **WHEN** `operator.RenderBrief` renders the brief
- **THEN** the item's block contains `- tab_url: work/@12`

- **GIVEN** an affected `github-pr` item or a `pane` item with `scope.pane: null` and no `scope.window`
- **WHEN** `operator.RenderBrief` renders the brief
- **THEN** no `- tab_url:` line is emitted for that item

#### R2: Fail-open caller wiring in `rk operator brief` and `operatorloop`
`app/backend/internal/tmux` SHALL expose a single-call `ListPaneWindows(ctx, server)` helper (`list-panes -a -F "#{pane_id}\t#{window_id}"`) via `tmuxExecServer` with timeout so callers never construct inline tmux commands outside `internal/tmux`. Both `app/backend/cmd/rk/operator_brief.go` (`rk operator brief`) and `app/backend/cmd/rk/operator_run_exec.go` → `app/backend/internal/operatorloop/exec.go` (`ExecOptions.CanonicalOrigin` and `ExecOptions.PaneWindows`) SHALL populate `BriefInput.CanonicalOrigin` (via `resolveCanonicalOrigin`) and `BriefInput.PaneWindows` (via `tmux.ListPaneWindows`, queried only when the state has a live `pane` item) fail-open: if the daemon or tmux server is offline or unreachable, callers degrade cleanly without failing the brief render or aborting an operator run.

- **GIVEN** `rk operator brief --state ./ledger.yaml --changed w1` is invoked when tmux is running a live pane `%7` in window `@12` on server `work`
- **WHEN** `runOperatorBrief` executes
- **THEN** it supplies the resolved `CanonicalOrigin` and `PaneWindows` to `operator.RenderBrief` and prints `- tab_url: <origin>/work/12` (or `work/@12` when origin is absent)

- **GIVEN** `rk operator brief --state ./ledger.yaml --changed w1` is invoked when the tmux server and daemon are stopped
- **WHEN** `runOperatorBrief` executes
- **THEN** it exits `0` and prints the valid brief without error

- **GIVEN** `operatorloop.Exec` runs its mechanical phase with a non-empty judgment set and configured `CanonicalOrigin` / `PaneWindows` callbacks
- **WHEN** the run's brief file is written
- **THEN** the rendered brief includes `- tab_url:` for affected live pane items

### Agent Skills: Canonical Tab URL Bundle & Topics

#### R3: Skill bundle, topic pages, embedded sync, and conformance tests
The canonical skill bundle (`docs/site/skill.md`) and topic pages (`docs/site/skill/messaging.md`, `docs/site/skill/mux.md`, `docs/site/skill/conductor.md`, `docs/site/skill/operator.md`, `docs/site/skill/context.md`, `docs/site/skill/display.md`) SHALL be updated and synced into `app/backend/cmd/rk/skill/` via `scripts/sync-skill.sh` so that:
1. `skill.md` documents `xk tab url` (with `-q`/`--short`/`--pane`/`--json`) in *Where am I* and *Capabilities*, states that `xk mux`/`xk tab`/`xk board` accept canonical tab URLs and `[host/]{server}/@N` shorthand directly, and notes additive `url` receipt fields.
2. `messaging.md` adds the Paste-a-URL handoff pattern (passing canonical tab URLs or slash shorthand verbatim to `capture`/`send`/`await`, quoting own `xk tab url` / `--pane`, and exit-2 flag conflicts).
3. `mux.md` documents canonical tab URLs (`https://…/{server}/{N}[#%P]`) and slash shorthand (`[host/]{server}/@N`, `[host/]{server}/%N`) alongside `%N`/`@N`/`=session:window`, `IsSelf` fast-path, flag-conflict exit `2`, `await --any` single-host rule, and additive `url` on `inventory --json` / `panes --json`, while staying **≤150 lines**.
4. `conductor.md` adds an `Operator` canonical tab URL column to the `# Conductor note` Executions table and teaches recording/citing each execution's operator canonical tab URL in handoffs and notifications, while staying **≤150 lines** and passing `TestConductorTopicRules` and `TestSkillTopicCommandsResolve`.
5. `operator.md` teaches accepting pasted canonical tab URLs / shorthand in user instructions and citing worker canonical tab URLs in status replies, escalations, and notifications, while passing `TestOperatorTopicLoadsToolBundles` and `TestOperatorTopicWorktreeCommands`.
6. `context.md` documents the optional `tab_url` key in saved handoff YAML frontmatter while passing `TestSkillTopicCommandsResolve`.
7. `display.md` notes canonical HTTPS push deep links on tailnet hosts (relative fallback on local-only hosts) and `xk tab url` / canonical URL targets on `xk tab`.
Every non-exempt page MUST stay ≤150 lines (`TestSkillTopicsWithinLineBudget`), match its embedded copy byte-for-byte (`TestSkillTopicsMatchCanonical`, `TestSkillTopicsPrintByteIdentical`), and have all fenced `xk`/`rk` invocations resolve against `rootCmd`.

- **GIVEN** the updated canonical files under `docs/site/` synced via `scripts/sync-skill.sh`
- **WHEN** `go test -race ./cmd/rk/...` runs `skill_test.go`
- **THEN** `TestSkillTopicsMatchCanonical`, `TestSkillTopicsPrintByteIdentical`, `TestSkillTopicsWithinLineBudget`, `TestSkillTopicCommandsResolve`, `TestConductorTopicRules`, `TestOperatorTopicLoadsToolBundles`, and `TestOperatorTopicWorktreeCommands` all pass

### Specifications & Verification

#### R4: `docs/specs/ui-state.md` addressing grammar and CLI surface update
`docs/specs/ui-state.md` SHALL be amended in place so § The Layer Stack, § Addressing Grammar, and § `rk tab` — The CLI Surface document canonical tab URLs (`<canonicalUrl>/{server}/{N}[#%P]`), slash shorthand (`[<host>/]{server}/(@N|%N)[/<surface>[/<n>]]`), `IsSelf` local fast-path and remote `/mcp` dispatch, fail-closed flag conflict exit `2`, `rk tab url`, and the preserved same-server `@N/<kind>` constraint for `@rk_win_layout` leaves.

- **GIVEN** a reader consulting `docs/specs/ui-state.md` § Addressing Grammar
- **WHEN** they inspect the layer stack, grammar block, and `rk tab` CLI listing
- **THEN** canonical tab URLs, slash shorthand, pane fragments (`#%P`), flag-conflict rules, and `rk tab url` are documented consistently with T1/T2

#### R5: CLI PR evidence demo and full backend verification
A CLI demo command list at `app/backend/tests/demo/canonical-tab-identity-t4.demo` SHALL exercise the observable CLI output changes (`xk skill`, `xk skill messaging`, `xk skill conductor`, and `xk operator brief` showing `- tab_url:` on a live tracked pane item). `just lint`, `just test-backend-race`, and `just test-demo` MUST pass cleanly.

- **GIVEN** the completed T4 implementation and `app/backend/tests/demo/canonical-tab-identity-t4.demo`
- **WHEN** `just lint`, `just test-backend-race`, and `just test-demo` run
- **THEN** all checks pass with zero errors

### Design Decisions

#### Pure `BriefInput` fields for canonical origin and pane-window mapping
**Decision**: Extend `operator.BriefInput` with optional `CanonicalOrigin string` and `PaneWindows map[string]string` fields and populate them in callers (`cmd/rk/operator_brief.go` and `cmd/rk/operator_run_exec.go` → `operatorloop.ExecOptions`), rather than querying tmux or `/api/health` inside `RenderBrief`.
**Why**: Preserves `RenderBrief`'s documented pure/deterministic contract (zero subprocesses, zero writes, byte-identical golden output) and lets offline `rk operator brief --state <file>` work cleanly when tmux or the daemon is stopped.
**Rejected**: Performing tmux/HTTP probes inside `internal/operator/brief.go` — breaks purity, violates golden-test determinism, and couples `internal/operator` to HTTP client probes.
*Introduced by*: 261214-a5fo-canonical-tab-url-skills-brief

## Tasks

### Phase 1: Operator Brief & Caller Wiring

- [x] T001 Extend `operator.BriefInput` with `CanonicalOrigin` and `PaneWindows`, emit `- tab_url:` for resolvable affected `pane` items (canonical URL or `{server}/@N` fallback; omitted otherwise) in `app/backend/internal/operator/brief.go`, add `tab_url` escalation citation guidance in `app/backend/internal/operator/brief_rules.md`, and update unit tests and golden file in `app/backend/internal/operator/brief_test.go` and `app/backend/internal/operator/testdata/brief_golden.md` <!-- R1 -->
- [x] T002 Add `tmux.ListPaneWindows(ctx, server)` in `app/backend/internal/tmux/` and wire fail-open `CanonicalOrigin` + `PaneWindows` callbacks/seams through `app/backend/cmd/rk/operator_brief.go`, `app/backend/internal/operatorloop/exec.go`, and `app/backend/cmd/rk/operator_run_exec.go`, with unit tests in `app/backend/cmd/rk/operator_brief_test.go`, `app/backend/cmd/rk/operator_run_exec_test.go`, and `app/backend/internal/operatorloop/exec_test.go` <!-- R2 -->

### Phase 2: Agent Skills & Spec

- [x] T003 Update `docs/site/skill.md` and `docs/site/skill/{messaging,mux,conductor,operator,context,display}.md` within their line budgets (≤150 lines for all non-exempt pages), run `scripts/sync-skill.sh` to update `app/backend/cmd/rk/skill/`, and add/run conformance assertions in `app/backend/cmd/rk/skill_test.go` <!-- R3 -->
- [x] T004 [P] Update `docs/specs/ui-state.md` (§ The Layer Stack, § Addressing Grammar, § `rk tab` — The CLI Surface) for canonical tab URLs, `[host/]{server}/@N` shorthand, `#%P` fragments, flag-conflict rules, and `rk tab url` <!-- R4 -->

### Phase 3: Demo & Verification

- [x] T005 Add `app/backend/tests/demo/canonical-tab-identity-t4.demo` demonstrating `xk skill` / `xk skill messaging` / `xk skill conductor` / `xk operator brief` output changes and verify `just lint`, `just test-backend-race`, and `just test-demo` pass cleanly <!-- R5 -->

## Acceptance

### Functional Completeness

- [x] A-001 R1: `operator.BriefInput` accepts `CanonicalOrigin` and `PaneWindows`; `RenderBrief` emits `- tab_url: <canonicalURL>` when origin + window ID resolve, falls back to `- tab_url: <server>/@N` when origin is empty, omits `- tab_url:` for non-pane or unspawned items, and remains pure and deterministic
- [x] A-002 R1: `app/backend/internal/operator/brief_rules.md` instructs runs to cite `tab_url` when present in escalations while staying within `rulesBudget` and preserving all `-L <server>` command shapes and golden/rule tests
- [x] A-003 R2: `tmux.ListPaneWindows` lives in `app/backend/internal/tmux/` and both `rk operator brief` and `operatorloop` (`rk operator run-exec`) wire `CanonicalOrigin` and `PaneWindows` fail-open
- [x] A-004 R3: `docs/site/skill.md` and `docs/site/skill/{messaging,mux,conductor,operator,context,display}.md` cover all T4 canonical tab URL additions, are synced to `app/backend/cmd/rk/skill/`, stay ≤150 lines (except `operator`), and pass all `skill_test.go` drift-guard, budget, command-resolution, and rule tests
- [x] A-005 R4: `docs/specs/ui-state.md` documents canonical tab URLs, slash shorthand, pane fragments, flag-conflict rules, and `rk tab url`
- [x] A-006 R5: `app/backend/tests/demo/canonical-tab-identity-t4.demo` exercises the observable CLI changes, and `just lint`, `just test-backend-race`, and `just test-demo` pass

### Behavioral Correctness

- [x] A-007 R1: `RenderBrief` produces byte-identical output for identical `BriefInput` and writes nothing to disk
- [x] A-008 R2: `rk operator brief --state <file>` succeeds offline (exit 0) when tmux and the daemon are stopped

### Scenario Coverage

- [x] A-009 R1: Unit tests cover canonical HTTPS `tab_url`, empty-origin `{server}/@N` fallback, `scope.window` fallback, unspawned/non-pane omission, and updated golden snapshot
- [x] A-010 R2: Unit tests verify `operator_brief`, `operator_run_exec`, and `operatorloop` forward `CanonicalOrigin` and `PaneWindows` and tolerate nil/offline lookups
- [x] A-011 R3: `skill_test.go` verifies canonical URL / `xk tab url` / `tab_url` / Conductor Executions operator URL rules and fenced command resolution across updated topics

### Edge Cases & Error Handling

- [x] A-012 R1: Invalid `CanonicalOrigin` or malformed window ID in `PaneWindows`/`scope` never errors or emits a broken URL (degrades to short form or omits cleanly)
- [x] A-013 R2: `tmux.ListPaneWindows` uses `exec.CommandContext` with timeout and ignores malformed lines without failing on empty output

### Code Quality

- [x] A-014 Pattern consistency: New Go code and skill prose follow existing package conventions, test seams, and comment rules (no narration, no change IDs/PR numbers in code comments)
- [x] A-015 No unnecessary duplication: Reuses `tabaddr.FormatCanonicalURL`, `tabaddr.FormatShort`, `resolveCanonicalOrigin`, and `tmuxExecServer` without duplicating URL formatting or tmux invocation logic
- [x] A-016 Subprocess safety: All tmux calls live inside `internal/tmux/` using `exec.CommandContext` with explicit argv slices and timeout (Constitution I)

## Notes

- Check items as you review: `- [x]`
- All acceptance items must pass before `/fab-continue` (hydrate)
- If an item is not applicable, mark checked and prefix with **N/A**: `- [x] A-NNN **N/A**: {reason}`

## Deletion Candidates

- None — this change adds new functionality without making existing code redundant

## Deferred Findings

- should-fix — `app/backend/internal/operatorloop/exec.go:223-230` — `mechanicalPhase` calls `opts.PaneWindows(ctx)` and `opts.CanonicalOrigin(ctx)` whenever `len(judgment) > 0` even if `state` has no live/resolvable `pane` items; gating both callbacks on pane-item presence (matching `cmd/rk/operator_brief.go`) would avoid unnecessary `tmux list-panes` and `/api/health` calls on non-pane runs.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Add `tmux.ListPaneWindows(ctx, server)` in `app/backend/internal/tmux/` using `tmuxExecServer(ctx, server, "list-panes", "-a", "-F", "#{pane_id}\t#{window_id}")` | Keeps all tmux command construction in `internal/tmux/` per `code-quality.md` and resolves all panes on a server in one bounded subprocess call | S:85 R:95 A:95 D:90 |
| 2 | Certain | Place `- tab_url:` directly after `- state:` in `writeItemBlock` (omitted when no valid window ID resolves) | Keeps the item's clickable handle prominently near the top of the block alongside `queue:` and `state:` while leaving non-pane and held items unchanged | S:80 R:95 A:90 D:85 |
| 3 | Confident | Name the CLI demo file `app/backend/tests/demo/canonical-tab-identity-t4.demo` | Matches `canonical-tab-identity-t1.demo` and `canonical-tab-identity-t2.demo` already in `app/backend/tests/demo/` | S:80 R:95 A:90 D:95 |

3 assumptions (2 certain, 1 confident, 0 tentative).
