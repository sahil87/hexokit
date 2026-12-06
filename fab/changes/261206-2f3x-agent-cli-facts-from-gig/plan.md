# Plan: Agent CLI facts from gig (step KA)

**Change**: 261206-2f3x-agent-cli-facts-from-gig
**Intake**: `intake.md`

## Requirements

### Backend: The gig facts client

#### R1: One client for gig's facts
A new package `app/backend/internal/gigfacts` SHALL be the only place hexokit runs `gig clis --json --full` and `gig skills dirs [cli] --json`. It MUST start gig only through the shared runner `gigsettings.Exec` with a bounded timeout (`gigsettings.Timeout`), MUST refuse an envelope whose `schema` is not 1, and MUST decode only the fields it uses (`name`, `installed`, `process{binary,comm,host}`, `skills{dirs,project}`, `screen{composer,walls,paste_chips,image_chips,popups}`) so that unknown keys never break the decode. An absent `process.comm` SHALL default to `[process.binary]`. A missing gig SHALL surface as `gigsettings.ErrNotInstalled`.

- **GIVEN** the fake gig answers `clis --json --full` with the v0.5.3 fixture
- **WHEN** `gigfacts.Read(ctx)` runs
- **THEN** it returns seven CLIs with their process, skills and screen facts
- **AND** an envelope with `"schema": 2` is an error, and no gig on PATH is `ErrNotInstalled`

#### R2: Derived views
`Facts` SHALL offer pure derived views: `CommNames()` (lowercase union of every CLI's `process.binary` and `process.comm`, never containing a `host` value), `LookupComm(name)` (the CLI whose binary or comm holds the name), and `ScreenSet()` (deduplicated union across CLIs of single-rune composer glyphs, walls, compiled paste-chip and image-chip regexps, and popups; an entry that fails to compile is skipped, multi-rune composer entries are skipped).

- **GIVEN** the v0.5.3 fixture
- **WHEN** `CommNames()` is computed
- **THEN** it is exactly `{agy, antigravity, claude, claude-code, codex, copilot, gemini, kimi, kimi-code, opencode}` and does not contain `node`
- **AND** `ScreenSet()` glyphs are `❯ › >`, paste chips are the five distinct patterns, image chips are `\[Image#\d+\]`, walls are claude's login wall, popups are `Press enter to insert`

#### R3: The seed cache
The facts SHALL be cached at `<apphome.StateDir()>/gig-facts.json` as `{"cache":1, "gig":{"path","size","mtime"}, "clis":[…decoded subset…]}`, written atomically via `internal/fsatomic`. The `gig` block is the identity of the gig executable (`exec.LookPath("gig")` → `filepath.EvalSymlinks` → `os.Stat`). The cache MUST never be authoritative: a missing, unreadable, corrupt or wrong-version cache falls through to a gig read. `Load(ctx)` SHALL use the cache when its identity matches the current gig executable and otherwise run `Read` and rewrite the cache. `ReadCache()` SHALL read the file without checking identity and without ever running gig.

- **GIVEN** a cache written for the current gig executable
- **WHEN** `Load(ctx)` runs
- **THEN** gig is not executed
- **AND** **GIVEN** the gig executable's resolved path, size or mtime changed **WHEN** `Load(ctx)` runs **THEN** gig is executed once and the cache rewritten

#### R4: Daemon facts lifecycle
The daemon SHALL keep the facts in an atomically swapped in-memory store. At start it SHALL seed from a matching cache, then run one gig read and replace facts and cache on success; a failed read keeps the seed and logs a warning; no seed and no gig leaves the facts empty and logs one warning carrying the install hint. A background goroutine (never the session derive tick) SHALL stat the gig executable every 60 s and refresh when its identity changes. `POST /api/gig/models/refresh` SHALL also refresh the facts after refreshing models, with its response body unchanged. Every refresh SHALL re-apply the facts to all consumers (R6, R8).

- **GIVEN** a running daemon
- **WHEN** gig is upgraded (its resolved executable changes)
- **THEN** within about 60 s the daemon re-reads `gig clis --json --full` and re-applies the facts
- **AND** the session derive tick never executes gig

### Backend: Process facts

#### R5: Process facts leave the provider table
`cmd/rk/agent_registry.go` MUST no longer carry `binary` or `comm`. `agentRuntimeForName` SHALL resolve provider tokens as today and resolve a comm name through `gigfacts.ReadCache()` + `LookupComm`, never running gig. The hook writer's ancestor walk SHALL take the CLI's comm list from `ReadCache()` and match an ancestor whose comm is in the list, or whose comm equals `process.host` and whose first argument's basename equals `process.binary`; with no cache the walk returns pid 0. `agentBinaryOnPath` and `agentConfig.providerBinary` SHALL read `process.binary` from `gigfacts.Load` (one-shot verbs), keeping `agentBinaryOnPathFn` as the PATH seam.

- **GIVEN** a cache with kimi's comm `[kimi, kimi-code]`
- **WHEN** a hook fires with `--agent kimi` under a `kimi-code` ancestor
- **THEN** the ancestor's pid is resolved and gig is not executed
- **AND** with no cache file, the pid segment is omitted (pid 0)

#### R6: One agent command-name set
The literal process lists at `cmd/rk/mux_process.go:99-115` and `internal/sessions/sessions.go:534` MUST be removed. `proctree.SetAgentCommNames(facts.CommNames())` SHALL be applied wherever facts are loaded or refreshed, `proctree.IsAgentName` SHALL be exported, and the sessions command-pane check SHALL use it.

- **GIVEN** facts applied from the fixture
- **WHEN** a pane's current command is `claude`, `kimi-code` or `antigravity`
- **THEN** the sessions resolver treats it as an agent command pane, and `node` is not

### Backend: Operator skill directories

#### R7: Operator skill placement from `gig skills dirs`
`cmd/rk/agent_setup_operator_skill.go` MUST NOT name a CLI's skill directory. It SHALL always place the neutral copy at `~/.agents/skills/operator/SKILL.md` (a named toolkit constant) and, for each row of `gig skills dirs --json` (installed CLIs) whose `dirs` do not contain the neutral directory, place a per-CLI copy at the row's first `dirs` entry, carrying `disable-model-invocation: true`; duplicate targets are written once. Uninstall SHALL remove the neutral copy and the per-CLI target of every CLI gig defines (installed or not, via `gig skills dirs <cli> --json`), only when the file carries the ownership marker. `operatorKickoff` (`cmd/rk/operator.go`) SHALL decide ownership from the placement for the agent's CLI through the same function. With no gig, `xk agent setup` SHALL stop with the install hint.

- **GIVEN** the fake gig lists claude (dirs `[$HOME/.claude/skills]`) and codex (dirs include `$HOME/.agents/skills`)
- **WHEN** `xk agent setup` places the operator skill
- **THEN** exactly `~/.agents/skills/operator/SKILL.md` and `~/.claude/skills/operator/SKILL.md` are written, the latter with `disable-model-invocation: true`
- **AND** with claude not listed, only the neutral copy is written; uninstall still removes both

### Backend: Screen patterns

#### R8: Screen patterns come from gig's facts
`internal/inject` and `internal/promptscan` MUST NOT hold per-CLI pattern literals for paste chips, image chips, walls, popups or the composer glyph set. Each SHALL expose a setter (mirroring `proctree.SetAgentCommNames`, concurrency-safe) fed from `ScreenSet()`; until set the sets are empty (no fallback). Paste/image chip counting, the image-extension gate, and the strict-increase baseline discipline are unchanged. `hasLoginWall` SHALL apply its right-aligned-slot rule to every wall text, and `ParkedError.Snippet` SHALL be the matched wall's text. `popupNewlyOpen` SHALL match a trimmed row that starts with a popup text, counting the matched popup text stripped for the probe. `prompt()`, `selectMenuCursorPattern` and `composerLinePattern` SHALL build their glyph class from the set with `regexp.QuoteMeta`. Composer layout parsers (Codex continuation, Copilot footer/header, OpenCode ghost), `turnBoundaryPattern` and the select-menu footer hints stay as engine code.

- **GIVEN** the fixture's screen facts applied
- **WHEN** the existing inject and promptscan test corpora run
- **THEN** every chip, wall, popup, composer and select-menu case classifies exactly as before
- **AND** with no facts applied, no chip counts as an echo and no composer is found

#### R9: Facts reach every consumer
The daemon (R4) and every CLI verb that reaches `inject`, `promptscan`, `proctree` or `sessions` SHALL load and apply the facts before use through one helper in `cmd/rk` (load via `gigfacts.Load`, then apply to proctree, promptscan and inject). A verb that needs facts and finds no gig SHALL stop with `gig is required for <what>: install it with shll install (brew install sahil87/tap/gig)`.

- **GIVEN** no gig on PATH
- **WHEN** `xk mux send` (or another facts-dependent verb) runs
- **THEN** it exits non-zero with the install hint and pastes nothing

### Backend: gig is required

#### R10: Doctor's gig floor
`cmd/rk/doctor_gig.go` SHALL require gig `v0.5.3`. A missing gig SHALL fail the check with the install hint (no longer "skipped"); a gig older than v0.5.3 (or a v0.5.3 prerelease) SHALL fail naming both versions; v0.5.3 or newer passes. The context-hook check keeps its skip-on-missing note.

- **GIVEN** `gig --version` prints `gig version v0.5.2`
- **WHEN** `xk doctor` runs
- **THEN** the gig version check fails and names `v0.5.3`
- **AND** with no gig the check fails with the install hint

### Tests and rigs

#### R11: Fake gig and fixture
`internal/testutil/gig.go` SHALL answer `clis --json --full` and `skills dirs [cli] --json`. A fixture of `gig clis --json --full` from gig v0.5.3, captured under a throwaway `HOME` (shipped definitions only), SHALL be committed and used by engine package tests without import cycles.

- **GIVEN** an engine package test
- **WHEN** it starts
- **THEN** the fixture's facts are applied through that package's own setter

#### R12: Rigs keep working
The e2e (`scripts/test-e2e.sh`) and demo (`scripts/demo.sh`) rigs SHALL keep their daemon-backed specs passing when no real gig is on PATH or gig is stubbed, supplying fixture facts if any spec depends on them.

- **GIVEN** CI with no gig installed
- **WHEN** the Playwright suite runs
- **THEN** specs that previously passed still pass

#### R13: Doctor transcript evidence
A `just demo` CLI command list SHALL record `xk doctor`'s gig version check for a missing gig and a too-old gig, for Before/After transcripts.

- **GIVEN** `app/backend/tests/demo/<name>.demo`
- **WHEN** `just demo <name>` and `just demo <name> --before` run
- **THEN** transcripts show the check's output change

### Non-Goals

- Chats, resume/fork, launchers, the skill-prefix tables, `internal/transcript/` — KB.
- Hook installers, `xk agent hook` payload flags, doctor's hook check, closing docs, the regrowth guard — KC.
- Codex live state, `xk context`, context usage — parked.
- Moving composer layout parsers into gig — needs new gig keys (gig plan).

### Design Decisions

#### gig facts are read once and cached, never on a hot path
**Decision**: One package, `internal/gigfacts`, reads `gig clis --json --full`; the daemon holds the result in memory and a seed cache in the state home, refreshed at start, on a 60 s gig-executable identity watch, and from Refresh models. Hook fires read only the cache file.
**Why**: Plan Rule 1 forbids gig on hook fires and the derive tick; the identity check notices upgrades without executing gig.
**Rejected**: Running `gig --version` per check (an exec per tick/verb); no cache (every CLI verb pays a gig run).
*Introduced by*: 261206-2f3x-agent-cli-facts-from-gig

#### Engines receive patterns through setters
**Decision**: `promptscan`, `inject` and `proctree` stay pure and receive per-CLI data through setters applied by `cmd/rk`; empty until set.
**Why**: Keeps the packages free of exec and I/O and matches the existing `proctree.SetAgentCommNames` seam; Rule 3 forbids a hardcoded fallback.
**Rejected**: Engines calling the loader lazily (hidden I/O inside a pure scan).
*Introduced by*: 261206-2f3x-agent-cli-facts-from-gig

#### Operator skill goes where a CLI does not already read the neutral directory
**Decision**: Always write `~/.agents/skills`; add a per-CLI copy at the first user directory of each installed CLI whose directories lack it.
**Why**: Reproduces today's two placements from gig's data and extends to any CLI gig adds.
**Rejected**: Writing a copy into every CLI's directory (duplicate skills for CLIs that also read `~/.agents/skills`).
*Introduced by*: 261206-2f3x-agent-cli-facts-from-gig

## Tasks

### Phase 1: Setup

- [x] T001 Capture the fixture: run `HOME=$(mktemp -d) gig clis --json --full` against gig v0.5.3 and commit it as `app/backend/internal/gigfacts/testdata/clis-full.json`; add a small fixture-loading helper usable from engine package tests without importing them (e.g. `internal/gigfacts/gigfactstest`) <!-- R11 -->
- [x] T002 Extend the fake gig in `app/backend/internal/testutil/gig.go` (`GigStub` script generator) to answer `clis --json --full` and `skills dirs [cli] --json` with configurable bodies, defaulting to the fixture <!-- R11 -->

### Phase 2: Core Implementation

- [x] T003 Write tests first, then `app/backend/internal/gigfacts`: types, `Read`, `SkillDirs`, schema check, comm default, `ErrNotInstalled` passthrough <!-- R1 -->
- [x] T004 Derived views `CommNames`, `LookupComm`, `ScreenSet` with tests against the fixture in `app/backend/internal/gigfacts` <!-- R2 -->
- [x] T005 Seed cache: identity, atomic write via `internal/fsatomic`, `Load` (hit/miss/corrupt/missing), `ReadCache` (no exec), tests in `app/backend/internal/gigfacts` <!-- R3 -->
- [x] T006 Store with atomic swap and `Refresh`, plus apply hooks, in `app/backend/internal/gigfacts` <!-- R4 -->
- [x] T007 Export `proctree.IsAgentName` in `app/backend/internal/proctree/proctree.go`; replace the literal list in `app/backend/internal/sessions/sessions.go:534` with it; update sessions/proctree tests to apply fixture names <!-- R6 -->
- [x] T008 Remove `buildAgentCommNames`/`init` from `app/backend/cmd/rk/mux_process.go`; remove `binary`/`comm` from `app/backend/cmd/rk/agent_registry.go`; rework `agentRuntimeForName`, `agentBinaryOnPath`, `providerBinary` over facts; rework `resolveAgentPID` in `app/backend/cmd/rk/agent_hook.go` for comm lists + host rule from `ReadCache()`; update their tests <!-- R5 -->
- [x] T009 Screen setters in `app/backend/internal/inject/{inject,ready}.go`: chips, image chips, walls (`hasLoginWall`, `ParkedError`), popups (prefix match); delete the pattern literals; inject tests apply the fixture in `TestMain` and keep passing <!-- R8 -->
- [x] T010 Composer glyph setter in `app/backend/internal/promptscan/{scan,composer}.go`: `prompt()`, `selectMenuCursorPattern`, `composerLinePattern` built from the set; promptscan tests apply the fixture in `TestMain` <!-- R8 -->
- [x] T011 Operator skill placement from `gig skills dirs` in `app/backend/cmd/rk/agent_setup_operator_skill.go` (install, uninstall, per-CLI copies), and rewire `operatorKickoff` in `app/backend/cmd/rk/operator.go`; rework tests to the fake gig rows <!-- R7 -->

### Phase 3: Integration & Edge Cases

- [x] T012 One `cmd/rk` helper to load + apply facts (proctree, promptscan, inject) with the install-hint error; call it from every facts-dependent verb (trace callers of `inject.NewEngine`, `promptscan.Scan*`, `proctree.*`, `sessions` from `cmd/rk`) <!-- R9 -->
- [x] T013 Daemon wiring in the `rk serve` startup path: seed + refresh at start, 60 s identity watch goroutine, warnings; `POST /api/gig/models/refresh` in `app/backend/api/gig_presets.go` also refreshes facts <!-- R4 -->
- [x] T014 Doctor: `app/backend/cmd/rk/doctor_gig.go` floor `v0.5.3`, missing gig fails with the hint, renamed constant and hint text; tests <!-- R10 -->
- [x] T015 Rigs: determine whether e2e/demo specs depend on facts with no real gig; if so supply fixture facts in `scripts/test-e2e.sh` / `scripts/demo.sh` (fixture gig answering `--version` and `clis --json --full`) <!-- R12 -->
- [x] T016 Add `app/backend/tests/demo/<name>.demo` recording `xk doctor`'s gig check with a missing and a too-old stub gig <!-- R13 -->

### Phase 4: Polish

- [x] T017 Update `docs/specs/` (agent-state, agent-messaging, api) and `docs/site/` pages that restate moved patterns, the refresh endpoint's effect, or call gig optional; run gates `just lint`, `cd app/backend && go test ./...`, `cd app/frontend && npx tsc --noEmit`, `just build` <!-- R8 -->

## Execution Order

- T001–T002 block all tests that use the fixture or fake gig
- T003–T006 block T007–T014
- T009–T010 block T012 (setters must exist before the helper applies them)
- T012–T013 block T015

## Acceptance

### Functional Completeness

- [ ] A-001 R1: `internal/gigfacts` is the only package that builds a `clis --json --full` or `skills dirs` argv, and it runs gig only through `gigsettings.Exec`
- [ ] A-002 R2: `CommNames`, `LookupComm` and `ScreenSet` return the fixture values listed in R2
- [ ] A-003 R3: the cache file lives at `<state home>/gig-facts.json`, is written atomically, and is used only when its identity matches
- [ ] A-004 R4: the daemon seeds, refreshes at start, watches the gig executable every 60 s off the derive tick, and Refresh models also refreshes facts
- [ ] A-005 R5: `agent_registry.go` has no `binary`/`comm`; the hook ancestor walk uses the cache's comm lists and host rule
- [ ] A-006 R6: no literal agent process list remains in `sessions.go` or `mux_process.go`; both use one set
- [ ] A-007 R7: operator skill placement and uninstall follow `gig skills dirs`; `operatorKickoff` uses the same placement
- [ ] A-008 R8: no per-CLI chip, wall, popup or glyph literal remains in `inject` or `promptscan`; setters feed them
- [ ] A-009 R9: every facts-dependent verb loads facts through one helper and stops with the install hint when gig is missing
- [ ] A-010 R10: doctor requires v0.5.3 and fails on missing gig
- [ ] A-011 R11: the fake gig answers the new commands and the fixture is committed
- [ ] A-012 R12: rig specs pass without a real gig
- [ ] A-013 R13: the doctor demo command list exists

### Behavioral Correctness

- [ ] A-014 R8: existing inject and promptscan corpora pass with fixture facts applied (chips, image chips, login wall, Codex popup, select menus, composers)
- [ ] A-015 R7: with v0.5.3-shaped rows, setup writes exactly today's two files
- [ ] A-016 R10: doctor's gig check output for missing/old gig changes as specified; v0.5.3 passes

### Removal Verification

- [ ] A-017 R5: `buildAgentCommNames`, the `"claude-code"` literal, `loginWallSignature`, `popupFooter`, the five per-CLI paste regex vars and `imageCollapseRe` literal are gone, with tests updated

### Scenario Coverage

- [ ] A-018 R3: tests cover cache hit (no exec), identity miss (one exec + rewrite), corrupt/missing cache, and `ReadCache` never executing gig
- [ ] A-019 R5: tests cover the comm-list walk, the host rule, and the no-cache pid 0 path
- [ ] A-020 R9: a test covers a facts-dependent verb failing with the install hint when gig is missing

### Edge Cases & Error Handling

- [ ] A-021 R1: wrong schema, malformed JSON and gig exit errors surface as errors, not empty facts silently treated as success
- [ ] A-022 R8: with no facts applied the engines find no composer and count no chip (no panic)
- [ ] A-023 R7: marker-less files at any placement are never written or removed

### Code Quality

- [ ] A-024 Pattern consistency: new code follows surrounding naming and structure (`gigsettings` envelope handling, `proctree` setter style)
- [ ] A-025 No unnecessary duplication: envelope decoding and the exec runner are reused, not re-implemented
- [ ] A-026 Subprocesses: every gig run uses `exec.CommandContext` with a timeout via the shared runner
- [ ] A-027 Closed sets: any new closed set is a named type with constants and a Parse function
- [ ] A-028 Disposable daemon: the cache is never authoritative; in-memory facts yield to a refresh
- [ ] A-029 Tests: new and changed behavior has tests
- [ ] A-030 No god functions, no magic strings without named constants, no comment narration or change IDs in comments

### Security

- [ ] A-031 R1: no gig argv is built from untrusted input other than a CLI name taken from gig's own output; no shell strings

## Notes

- Check items as you review: `- [x]`
- All acceptance items must pass before `/fab-continue` (hydrate)
- If an item is not applicable, mark checked and prefix with **N/A**: `- [x] A-NNN **N/A**: {reason}`

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Confident | Fixture lives in `internal/gigfacts/testdata/` with a helper subpackage that imports no engine | Avoids import cycles between `testutil` and engine packages' internal tests | S:70 R:90 A:75 D:70 |
| 2 | Confident | The install hint text is `gig is required for <what>: install it with shll install (brew install sahil87/tap/gig)` | `shll install` installs missing roster tools including gig; brew formula named in its help | S:70 R:90 A:80 D:70 |
| 3 | Confident | The rig fix (T015) is conditional on finding a dependent spec | The intake left the mechanism open; no change if nothing depends on facts | S:60 R:85 A:65 D:60 |
| 4 | Confident | Doctor constant renamed (e.g. `minGigVersion`) and its hint no longer says "preset editor" | The floor now covers facts commands too | S:70 R:95 A:80 D:75 |

4 assumptions (0 certain, 4 confident, 0 tentative).
