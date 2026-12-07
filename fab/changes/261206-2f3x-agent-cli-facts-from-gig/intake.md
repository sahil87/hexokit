# Intake: Agent CLI facts from gig (step KA)

**Change**: 261206-2f3x-agent-cli-facts-from-gig
**Created**: 2026-12-06

## Origin

> Execute step KA (Facts from gig: the client and its cache; process facts and the two process lists read gig; skill directories from gig skills dirs; screen patterns from gig facts) of the plan at /home/sahil/code/sahil87/hexokit/fab/plans/sahil/26-12-05-slim-xk-onto-gig.md. Read the whole plan first (Decisions and Rules bind you), then implement only the KA notes. Also read the gig plan's Reference at /home/sahil/code/sahil87/gig/fab/plans/sahil/26-12-05-agent-cli-facts-from-hexokit.md. gig v0.5.3 is released and installed.

One-shot `/fab-new` invocation. The plan pair is the source:

- hexokit plan: `fab/plans/sahil/26-12-05-slim-xk-onto-gig.md` (this repo; also in the main checkout). Its **Rules** (1–8) and **Open decisions** bind this change.
- gig plan: `/home/sahil/code/sahil87/gig/fab/plans/sahil/26-12-05-agent-cli-facts-from-hexokit.md`, § "Reference: the contracts" (definition keys, `gig clis --json --full`, `gig skills dirs`).
- gig's own memory for the exact semantics of the keys: `/home/sahil/code/sahil87/gig/docs/memory/resolution/agent-cli-definitions.md` (§ `process`, § `skills`, § `screen`) and `docs/memory/cli/json-envelope.md`.

Scope is **KA only**. KB (chats, resume/fork, launchers, `internal/transcript/`, the skill-prefix tables) and KC (hook installers, `xk agent hook` flags, doctor's hook check, closing docs, the regrowth guard) are out of scope, except where KA's deletions force a signature change at a KB/KC call site (named below).

## Why

`xk` carries knowledge about agent CLIs that has nothing to do with tmux, the daemon or the UI. gig is the toolkit tool that owns facts about agent CLIs, and since v0.5.x it publishes them: `gig clis --json --full` returns every definition's `process`, `skills` and `screen` facts, and `gig skills dirs` expands each CLI's skill directories. hexokit's copies are now duplicates that drift (the four disagreeing "verified version" comments the gig plan lists), and supporting a new agent CLI still needs a hexokit release because its process name, skill directory and paste-chip pattern are compiled in.

KA is the first of three hexokit steps and lays the foundation the other two use: **one client and one cache** for gig's facts (Rule 2), and the daemon reading them once instead of running gig on a hot path (Rule 1). Without it, KB and KC each have to invent their own way of reaching gig. After KA:

- no process-name list, skill directory or screen pattern for a specific agent CLI is a literal in hexokit's non-test Go (apart from the engine-structure exceptions listed under "What stays");
- adding a CLI that gig defines needs no hexokit release for process detection, operator-skill placement or delivery's chip/wall/popup recognition.

Alternatives rejected by the plan (not reopened): running gig per derive tick or per hook fire (Rule 1 forbids it); keeping the old tables "for one release" (Rule 4: delete in the same change); a silent fallback to hardcoded values when gig is missing or too old (Rule 3).

## What Changes

Paths are under `app/backend/` unless stated. Built in three parts, in this order (Rule 7); each part's tests are written first.

### Part 1 — The client, the cache, and process facts

#### 1a. New package `internal/gigfacts` (the one client — Rule 2)

A new package beside `internal/gigsettings`, using the **shared runner** `gigsettings.Exec` (no second place builds a gig argv or starts gig). It owns:

- **Types** for the subset of `gig clis --json --full` hexokit reads. Decode only these fields (unknown fields ignored, so newer gig keys never break the decode):

  ```go
  type CLI struct {
      Name      string  `json:"name"`
      Installed bool    `json:"installed"`
      Process   Process `json:"process"`
      Skills    Skills  `json:"skills"`
      Screen    Screen  `json:"screen"`
  }
  type Process struct {
      Binary string   `json:"binary"`
      Comm   []string `json:"comm"`   // default [binary] when gig omits it
      Host   string   `json:"host"`   // interpreter (gemini → node)
  }
  type Skills struct { Dirs, Project []string }          // unexpanded; expansion is gig's (use SkillDirs)
  type Screen struct {
      Composer   []string `json:"composer"`
      Walls      []Wall   `json:"walls"`       // {kind, text}
      PasteChips []string `json:"paste_chips"` // RE2 over whitespace-stripped capture
      ImageChips []string `json:"image_chips"` // RE2 over whitespace-stripped capture
      Popups     []string `json:"popups"`
  }
  type Facts struct { CLIs []CLI }
  ```

- **Reads**:
  - `Read(ctx) (Facts, error)` runs `gig clis --json --full` (schema-1 envelope; refuse any other `schema`), timeout `gigsettings.Timeout` (5 s).
  - `SkillDirs(ctx, cli string) ([]SkillDirs, error)` runs `gig skills dirs [cli] --json`; result rows are `{cli, dirs[], project[]}` with `dirs` already expanded to absolute paths by gig. With no `cli` gig lists only installed CLIs; with a `cli` it lists that CLI whether installed or not (exit 1 = unknown CLI).
- **Derived views** (pure, unit-tested):
  - `CommNames() map[string]bool` — lowercase union of every CLI's `process.binary` and `process.comm` entries; `host` values (`node`) are never in the set. With v0.5.3 this yields `agy, antigravity, claude, claude-code, codex, copilot, gemini, kimi, kimi-code, opencode`.
  - `LookupComm(name) (CLI, bool)` — maps a process name to the CLI whose `binary`/`comm` holds it.
  - `ScreenSet()` — the deduplicated union across CLIs of composer glyphs, walls, compiled paste-chip and image-chip regexps, and popups. An entry that fails to compile is skipped (gig already validates; defensive only).
- **The seed cache** (Rule 1, Constitution II: never authoritative, safe to delete): one JSON file at `<state home>/gig-facts.json`, where the state home is `apphome.StateDir()` (`$XDG_STATE_HOME/hexokit/`). Shape:

  ```json
  {"cache": 1,
   "gig": {"path": "/home/linuxbrew/.linuxbrew/Cellar/gig/0.5.3/bin/gig", "size": 12345678, "mtime": "2026-12-05T…Z"},
   "clis": [ …the decoded subset above… ]}
  ```

  Written atomically through `internal/fsatomic`. The `gig` block is the **identity** of the gig executable the facts were read from: `exec.LookPath("gig")` → `filepath.EvalSymlinks` → `os.Stat` size and mtime. Identity is how "the installed gig's version changed" is detected without running gig (a brew upgrade changes the resolved Cellar path). Deleting the file changes nothing but the next read.
- **Load policy**:
  - `Load(ctx)` (CLI verbs): if gig is not on PATH → `ErrNotInstalled` (see "gig is required" below). If the cache exists and its identity matches the current gig executable → use it, no gig run. Otherwise run `Read`, write the cache, return the facts.
  - `ReadCache()` (hook writer only): read the file without checking identity and without ever running gig.
- **A process-wide store** for the daemon: an atomically swapped `Facts` value plus a `Refresh(ctx)` that re-reads through gig and rewrites the cache.

#### 1b. Daemon lifecycle (the KA open decision on refresh)

- **At daemon start** (`rk serve`): seed from the cache when its identity matches, then run `gig clis --json --full` once and replace the facts and the cache on success. A failed refresh keeps the seed and logs a warning; no seed and no gig leaves the facts empty and logs one warning with the install hint.
- **When gig's version changes**: a background goroutine (never the derive tick) stats the gig executable every 60 s; when the identity differs from the loaded one it refreshes.
- **From Settings > Agents**: the existing **Refresh models** action (`POST /api/gig/models/refresh`, `api/gig_presets.go:114`) also refreshes the facts after refreshing models. No new UI control, no new route, response body unchanged. A user who hand-edits a CLI definition uses this action or restarts the daemon.
- Every refresh re-applies the facts to the consumers (1d, Part 3).

#### 1c. Process facts out of `cmd/rk/agent_registry.go`

- Delete `binary` and `comm` from `agentRuntime` and from the seven rows. The payload fields (`sessionIDField`, `compactSource`, `needsJSONOutput`, `idleRequiresFullyIdle`) and the `provider` token **stay** — they are KC's.
- `agentRuntimeForName(name)` resolves by provider token as today; resolving by comm (a hand-written hook line passing `kimi-code`) goes through `gigfacts.ReadCache()` + `LookupComm` → CLI name → provider row. No gig run.
- The hook writer's comm-validated ancestor walk (`cmd/rk/agent_hook.go:240`, `resolveAgentPID(ctx, ppid, rt.comm)`) takes the CLI's `comm` **list** from `ReadCache()`: an ancestor matches when its comm is in the list, or when its comm equals `process.host` and the basename of its first argument equals `process.binary` (gig's `host` rule — this is how gemini, a node script, is recognized instead of today's "any `node` ancestor"). No cache → no list → pid 0 (the pid segment is omitted, the reader's documented degradation, never a wrong pid). The cache exists on any machine where `xk agent setup` (which installs the hooks) or the daemon has run.
- `agentBinaryOnPath(provider)` (used by `agent_setup.go:716` and `doctor.go:172`, both KC call sites that stay until KC) and `agentConfig.providerBinary()` read `process.binary` from `gigfacts.Load` instead of the table; `agentBinaryOnPathFn` stays as the PATH seam. These are one-shot verbs, so `Load` may run gig.

#### 1d. The two process lists read gig

- `cmd/rk/mux_process.go:99-115` — `buildAgentCommNames()` and its `init()` go. `proctree.SetAgentCommNames(facts.CommNames())` is called wherever facts are loaded or refreshed. The literal `"claude-code"` disappears (it is in claude's `comm`).
- `internal/sessions/sessions.go:534` — the literal `case "claude", "codex", …` list goes. Export `proctree.IsAgentName(name string) bool` (the existing `isAgentName`) and have the command-pane test use it, so both lists are **one set** installed once. Today's list gains `antigravity` and `claude-code` (both in gig's `comm`); `node` stays excluded, so the "shared runtime needs a stronger signal" rule is unchanged.

### Part 2 — Skill directories from `gig skills dirs`

`cmd/rk/agent_setup_operator_skill.go` stops knowing `~/.claude/skills`. The placement rule becomes data-driven and produces the same two files as today with v0.5.3's facts:

- The **harness-neutral copy** at `~/.agents/skills/operator/SKILL.md` is always written. `~/.agents/skills` is the toolkit's two-tier rule (a toolkit convention, not a per-CLI fact) and stays a named constant.
- **Per-CLI copies**: for each row of `gig skills dirs --json` (installed CLIs only), if the row's `dirs` already contain the neutral directory, that CLI reads the neutral copy and gets nothing extra; otherwise a copy goes to the row's **first** `dirs` entry. With v0.5.3 only claude qualifies (`$CLAUDE_CONFIG_DIR/skills`, else `~/.claude/skills`), matching today. Per-CLI copies carry `disable-model-invocation: true` as the claude copy does today; the neutral copy keeps the portable fields only. Duplicate target directories are written once.
- **Uninstall** (ungated, as today): the neutral copy plus, for every CLI in `gig clis --json --full` (installed or not), the per-CLI target computed the same way from `gig skills dirs <cli> --json`. Only marker-carrying files are removed, as today.
- `operatorSkillPath(home, claude bool)` is replaced by a function that returns the placement for a CLI name. The one other caller, `cmd/rk/operator.go:549` (`operatorKickoff`, `agent.Provider == "claude"`), is rewired to ask "is the copy *this agent's CLI* reads rk-owned?" through the same function. Its skill-prefix half is KB's and is not touched.
- Visible difference: when `CLAUDE_CONFIG_DIR` is set, the claude copy follows it (gig expands it); today it ignores it.

### Part 3 — Screen patterns from gig's facts

The engines and their tests stay; only per-CLI pattern **data** moves. Each engine package gets a setter, mirroring `proctree.SetAgentCommNames`, called wherever facts are loaded or refreshed; packages stay pure (no exec, no I/O). Until set, the pattern sets are empty — no hardcoded fallback (Rule 3).

| Today (literal) | Where | From gig |
|---|---|---|
| `pasteCollapseRe`, `codexPasteCollapseRe`, `kimiPasteCollapseRe`, `opencodePasteCollapseRe`, `geminiPasteCollapseRe` → `pasteChipRes` | `internal/inject/inject.go:641-708` | union of `screen.paste_chips` (claude and agy share one pattern; dedupe). Values are byte-identical to today's regexps (gig ported them verbatim) |
| `imageCollapseRe` `\[Image#\d+\]` | `inject.go:727` | union of `screen.image_chips` (claude). The image-extension gate (`imageExtensions`, `isBareImagePath`) is engine logic and stays |
| `loginWallSignature` `"Not logged in · Run /login"` | `internal/inject/ready.go:36`, used by `hasLoginWall` and `ParkedError` | every `screen.walls[].text` (claude's `login` wall). `hasLoginWall` keeps its right-aligned-slot rule per wall text; `ParkedError.Snippet` is the matched wall's text |
| `popupFooter` `"Press enter to insert or esc to close"` | `inject.go:540`, `popupNewlyOpen` | union of `screen.popups` (codex: `"Press enter to insert"`). Matching changes from "trimmed row equals the footer" to "trimmed row **starts with** a popup text"; the novelty count uses the matched popup text stripped for the probe |
| prompt glyph set `❯›>` | `internal/promptscan/composer.go:292` (`prompt()`), `scan.go` `selectMenuCursorPattern` and `composerLinePattern` | union of `screen.composer` single-rune entries (claude/copilot `❯`, codex `›`, gemini/kimi `>` → the same `❯›>`). Regexps are built from the set with `regexp.QuoteMeta`; multi-rune composer entries are skipped (the engine is rune-based) |

Each consumer that reaches these packages must have facts applied before use:

- the daemon (Part 1b) — covers `api/send.go`'s engine, cron's and riff's in-daemon deliveries, the sessions derive and the operator's pane checks;
- the CLI verbs that deliver, classify or walk processes — at least `xk mux send`, `xk mux capture --classify`, `xk mux process`, `xk mux panes`, `xk riff`, `xk operator`, `xk cron` runs that deliver, and `xk agent setup`. The plan enumerates the exact set by tracing callers of `inject.NewEngine`, `promptscan.Scan*`, `proctree.*` and `sessions` from `cmd/rk`. One helper in `cmd/rk` does load + apply (`proctree.SetAgentCommNames`, `promptscan` setter, `inject` setter).

### gig is required (the KA/KB open decision, recommendation adopted)

gig becomes required for anything that starts or inspects an agent. For KA's surfaces:

- A CLI verb that needs facts and finds no gig stops with one error: `gig is required for <what>: install it with shll install (brew install sahil87/tap/gig)`. No silent fallback.
- The daemon cannot refuse to serve; with no gig and no matching cache it runs with empty facts and logs the hint once. Command-name agent detection then finds nothing (lifecycle-hook detection still works), and delivery cannot recognize a composer.
- `cmd/rk/doctor_gig.go`: `minGigPresetVersion` `v0.5.0` → **`v0.5.3`** (the RG release, which carries `clis --json --full` and `skills dirs`; the name and hint are updated since the floor is no longer only about presets). A missing gig changes from "gig not installed — skipped" (pass) to a **failure** with the install hint. A too-old gig is one failure naming the installed and required versions. The context-hook check keeps its current skip-on-missing so one cause yields one failure.

### What stays (deliberately)

- The composer **layout parsers** in `promptscan/composer.go` (Codex's dim-`›` continuation rows, Copilot's `" · @ files/ses"` footer and `"Run on: "` header, OpenCode's ghost text and wrap width) and `scan.go`'s `turnBoundaryPattern` (`^\s*>\s*$`) and select-menu footer hints: gig's `screen` has no field for them. They are engine structure; any move needs a new gig key and goes back to the gig plan.
- `promptscan`'s indicator/reason identifiers — the cross-tool contract with fab-kit's `fab pane questions`.
- The payload half of `agent_registry.go`, `agent_setup.go`'s installers, `doctor.go`'s hook check, `internal/transcript/`, `internal/codexstate`, `internal/codexstatus` (KB, KC, parked).

### Tests (Rule 5)

- `internal/testutil/gig.go`'s fake gig (`GigStub` script generator) answers `clis --json --full` and `skills dirs [cli] --json` with the shapes in gig's Reference.
- A committed fixture of `gig clis --json --full` from gig v0.5.3, captured under a throwaway `HOME` so only shipped definitions appear (no user files, no chat content). Engine package tests (`inject`, `promptscan`, `proctree`, `sessions`) apply it in `TestMain` through their own setters; mind import cycles (a fixture helper must not import the engine packages).
- New `gigfacts` tests: decode, `CommNames`/`LookupComm`/`ScreenSet` derivations, cache identity hit/miss, atomic write, corrupt or missing cache (falls through to gig), wrong schema refused, gig missing → `ErrNotInstalled`.
- Operator-skill tests move from the claude-binary seam to the fake gig's `skills dirs` rows: claude installed → two files; claude absent → neutral only; a CLI whose dirs include `~/.agents/skills` → nothing extra; uninstall removes both even when claude is not installed; `CLAUDE_CONFIG_DIR` honored.
- Doctor tests: missing gig fails with the hint; `v0.5.2` fails naming `v0.5.3`; `v0.5.3` passes.
- `tests/e2e/_gig-stub.ts` stubs the browser-level `/api/gig/*` routes; KA adds no route, so it changes only if a spec needs it. The **e2e and `just demo` rigs** start a real daemon, which now runs `gig clis --json --full` at start: where no gig is on PATH (CI) or gig is stubbed (`scripts/demo.sh` `CLI_STUBS` includes `gig`), the rig must supply the fixture facts (a fixture gig answering `--version` and `clis --json --full`, or a pre-seeded cache) or delivery specs lose composer recognition. The plan verifies which specs depend on it.

### Validation record (Rule 5: the changed calls run once against the released gig)

Run 2026-12-06 against the installed `gig version v0.5.3` (`/home/linuxbrew/.linuxbrew/bin/gig`):

`gig clis --json --full` → schema 1, seven rows, all `source: shipped` under a throwaway `HOME`, no warnings:

| CLI | installed | process.binary | comm | host | screen | verified |
|---|---|---|---|---|---|---|
| agy | yes | agy | agy, antigravity | — | paste_chips `\[Pastedtext#\d+(?:\+\d+lines?\|\d+chars?)?\]` | 1.5.23 |
| claude | yes | claude | claude, claude-code | — | composer `❯`; wall `{login, "Not logged in · Run /login"}`; paste_chips (same as agy); image_chips `\[Image#\d+\]` | 2.1.332 |
| codex | yes | codex | codex | — | composer `›`; paste_chips `\[PastedContent\d+chars?\](?:#\d+)?`; popups `Press enter to insert` | 0.174.0 |
| copilot | yes | copilot | copilot | — | composer `❯` | 1.0.121 |
| gemini | no | gemini | gemini | node | composer `>`; paste_chips `\[PastedText:\d+(?:chars?\|lines?)(?:#\d+)?\]` | 0.65.0 |
| kimi | yes | kimi | kimi, kimi-code | — | composer `>`; paste_chips `\[paste#\d+chars?\]` | 2.9.0 |
| opencode | yes | opencode | opencode | — | paste_chips `\[Pasted~\d+lines?\]` | 2.4.4 |

`gig skills dirs --json` → schema 1, rows for the six installed CLIs (gemini absent, not installed):

```
agy      dirs ~/.gemini/config/skills, ~/.agents/skills         project .agents/skills
claude   dirs ~/.claude/skills                                  project .claude/skills
codex    dirs ~/.codex/skills, ~/.agents/skills                 project .agents/skills
copilot  dirs ~/.copilot/skills, ~/.agents/skills               project .github/skills, .agents/skills, .claude/skills
kimi     dirs ~/.kimi-code/skills, ~/.agents/skills             project .kimi-code/skills, .agents/skills
opencode dirs ~/.config/opencode/skills, ~/.claude/skills, ~/.agents/skills   project .opencode/skills, .claude/skills, .agents/skills
```

(`~` shown for brevity; gig prints absolute paths.) Only claude lacks `~/.agents/skills`, so Part 2's rule yields exactly today's two placements. `gig skills dirs <cli>` lists a CLI even when it is not installed (from `gig skills dirs --help`).

Differences from hexokit's literals, all accounted for above: gemini's comm is `gemini` with `host: node` (hexokit: comm `node`); agy gains comm `antigravity`; codex's popup is the prefix `Press enter to insert` (hexokit: the full footer); every paste/image chip regexp is byte-identical.

## Affected Memory

- `run-kit/architecture/backend-packages`: (modify) new `internal/gigfacts` package (client, seed cache, store); setters on `promptscan`, `inject`, `proctree`; `proctree.IsAgentName` exported
- `run-kit/agent-state`: (modify) agent process names come from gig's `process` facts; the hook writer's ancestor walk reads the comm list (and `host` rule) from the seed cache; the one shared command-name set
- `run-kit/agent-send`: (modify) paste/image chips, walls and popups come from gig's `screen` facts; popup prefix match; empty facts when gig is absent
- `run-kit/agent-messaging`: (modify) only where it restates the login wall or chip patterns
- `run-kit/architecture/cli`: (modify) `xk agent setup` operator-skill placement from `gig skills dirs`; gig required for agent-inspecting verbs; doctor's gig floor `v0.5.3` and missing-gig failure
- `run-kit/configuration`: (modify) the `gig-facts.json` seed cache in the state home (not a source of truth, safe to delete)
- `run-kit/daemon-lifecycle`: (modify) facts read at start, 60 s identity watch, refresh through Refresh models

## Impact

- **Go packages**: new `internal/gigfacts`; `cmd/rk/agent_registry.go`, `agent_hook.go` (comm walk), `mux_process.go`, `agent_setup_operator_skill.go`, `operator.go` (`operatorKickoff` signature only), `doctor_gig.go`, the `serve` startup path, `api/gig_presets.go` (refresh also re-reads facts); `internal/sessions/sessions.go`, `internal/proctree/proctree.go`, `internal/promptscan/{scan,composer}.go`, `internal/inject/{inject,ready}.go`.
- **Tests**: `internal/testutil/gig.go`; engine package tests gain fixture setup; operator-skill and doctor tests reworked; new `gigfacts` tests. Engine behavior tests must pass unchanged in substance.
- **Rigs**: `scripts/test-e2e.sh` and `scripts/demo.sh` need gig facts for the daemon they start (see Tests).
- **Specs/docs**: `docs/specs/agent-state.md`, `docs/specs/agent-messaging.md`, `docs/specs/api.md` where they restate the moved patterns or the refresh endpoint's effect; `docs/site/` pages that say gig is optional (check `docs/site/install.md`); toolkit standards check for the doctor output change (Constitution § Toolkit Standards).
- **Dependencies**: gig ≥ v0.5.3 at runtime. No new Go module.
- **PR evidence**: the agent-facing behavior is unchanged (Rule 6: `No evidence: internal refactor` for detection, skills and delivery, with the validation described: fixture-driven tests, the record above, a manual `xk mux process` and `xk agent setup --dry-run` against real gig). `xk doctor`'s output for a missing or too-old gig **does** change, and Constitution § PR Evidence requires Before/After text transcripts for that: add `app/backend/tests/demo/<name>.demo` running `xk doctor` against a stubbed missing gig and a stubbed `v0.5.2`.
- **Line count**: about −150 lines of literals and tables; the new package adds back roughly the client and cache.

## Open Questions

- Do any Playwright e2e specs depend on composer recognition in a daemon that has no real gig (CI)? If so, which rig mechanism supplies the fixture: a fixture `gig` on PATH, or a pre-seeded `gig-facts.json` in the rig's state home (the latter would need the daemon to accept a cache whose identity cannot be checked)?

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Scope is KA's three parts only; KB/KC/parked items untouched except forced signature changes (`operatorKickoff`, `agentBinaryOnPath`, `agentRuntimeForName`) | User: "implement only the KA notes"; plan Rule 7 | S:95 R:85 A:95 D:95 |
| 2 | Certain | One new package `internal/gigfacts` beside `gigsettings`, using the shared `gigsettings.Exec` runner | Plan Rule 2 ("One client … beside internal/gigsettings, with the shared runner") | S:90 R:80 A:90 D:85 |
| 3 | Certain | Hook fires and the derive tick never run gig; the daemon reads `gig clis --json --full` into memory and keeps a seed cache on disk | Plan Rule 1 | S:95 R:80 A:95 D:95 |
| 4 | Certain | Doctor floor raised from v0.5.0 to v0.5.3 | Plan Rule 3 ("KA raises it to the RG release"); user: v0.5.3 is the release | S:90 R:90 A:90 D:90 |
| 5 | Certain | Old tables and literals deleted in this change with their tests; engines and their tests stay | Plan Rule 4 and KA note 3 | S:90 R:75 A:95 D:90 |
| 6 | Confident | gig required for agent-inspecting verbs: CLI verbs stop with an install hint; daemon runs with empty facts and logs the hint; doctor fails on missing gig | Plan open decision recommendation, which stands unless the user objects; daemon cannot refuse to serve | S:75 R:70 A:75 D:70 |
| 7 | Confident | Facts refresh at daemon start, on a 60 s gig-executable identity watch, and from the existing Refresh models action (no new UI) | Plan open decision recommendation; reusing the existing Settings > Agents action keeps Constitution IV and "no behavior change" | S:70 R:85 A:75 D:65 |
| 8 | Confident | "Version changed" is detected by the gig executable's identity (resolved path, size, mtime), not by running `gig --version` | Avoids a gig run in the daemon watch and in every CLI verb; brew upgrades change the resolved Cellar path | S:65 R:85 A:75 D:65 |
| 9 | Confident | Cache is `<state home>/gig-facts.json` holding only the decoded subset hexokit reads plus the gig identity, written via `fsatomic` | Plan KA note 1 ("one JSON file under the state home"); subset avoids storing anything hexokit doesn't use | S:75 R:90 A:80 D:70 |
| 10 | Confident | Hook writer reads comm lists from the cache with no identity check and no gig run; no cache → pid 0 | Plan KC note already uses this path for old hook lines; `xk agent setup` writes the cache before hooks exist | S:70 R:80 A:75 D:70 |
| 11 | Confident | Ancestor walk and process classification apply gig's `host` rule (comm == host and argv[1] basename == binary) instead of matching any `node` | gig's documented `process.host` semantics; proctree's two-token cmdline fallback is already equivalent | S:70 R:80 A:80 D:75 |
| 12 | Confident | sessions.go uses an exported `proctree.IsAgentName`, so both process lists are one set (gains `antigravity`, `claude-code`) | Plan: "Both read process from gig's facts"; one set avoids a second derivation | S:70 R:85 A:75 D:70 |
| 13 | Confident | Operator skill: neutral `~/.agents/skills` always; a per-CLI copy at the first `dirs` entry of each installed CLI whose dirs lack the neutral dir; per-CLI copies keep `disable-model-invocation` | Reproduces today's two files from v0.5.3 data; neutral dir is a toolkit convention, not a CLI fact | S:65 R:80 A:70 D:60 |
| 14 | Confident | Uninstall computes per-CLI targets for every gig CLI via `gig skills dirs <cli> --json` (installed or not) | Keeps today's "uninstall is ungated"; `gig skills dirs <cli>` lists uninstalled CLIs | S:70 R:85 A:80 D:70 |
| 15 | Confident | Engine packages get setters (proctree pattern); pattern sets empty until set; no hardcoded fallback | Keeps promptscan/inject pure (no exec/I/O); Rule 3 forbids silent fallback | S:70 R:75 A:75 D:65 |
| 16 | Confident | Popup match becomes "trimmed row starts with a popup text" | gig's codex popup is the prefix `Press enter to insert`; a prefix match covers today's full footer | S:65 R:85 A:70 D:65 |
| 17 | Confident | Composer glyph set = union of single-rune `screen.composer` entries; multi-rune entries skipped | v0.5.3 union equals today's `❯›>`; the composer engine is rune-based | S:70 R:85 A:75 D:70 |
| 18 | Tentative | Composer layout parsers (Codex continuation, Copilot footer/header, OpenCode ghost), `turnBoundaryPattern` and select-menu hints stay as engine code | gig's `screen` has no field for them; the plan says engines stay and missing gig fields go back to the gig plan. A reviewer could read some of them as "patterns" | S:55 R:75 A:60 D:50 |
| 19 | Tentative | e2e/demo rigs supply fixture facts to their daemon where gig is absent or stubbed | Needed if delivery specs depend on composer recognition; mechanism not yet chosen (Open Questions) | S:45 R:80 A:55 D:45 |
| 20 | Confident | PR evidence: `No evidence: internal refactor` for agent-facing behavior, plus a `just demo` Before/After transcript for `xk doctor` with missing and too-old gig | Constitution § PR Evidence makes transcripts mandatory when an rk command's output changes; it outranks Rule 6's blanket label | S:70 R:85 A:80 D:70 |

20 assumptions (5 certain, 13 confident, 2 tentative, 0 unresolved).
