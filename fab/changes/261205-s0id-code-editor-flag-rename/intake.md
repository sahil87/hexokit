# Intake: Rename `rk code --host` to `--editor` (and `rk code hosts` to `rk code editors`)

**Change**: 261205-s0id-code-editor-flag-rename
**Created**: 2026-12-05

## Origin

The repo owner asked for this intake to be drafted and merged to `main` on its own, so that another agent can implement the change later with no other context. It was written by a `/fab-draft` run with no user in the loop: no question was put to the owner. Every claim below was checked against the code on `main` at `f39ba09d`.

The request, as briefed:

> `rk code exec` and `rk code commands` take a local flag `--host <id>`, where a "host" is one open code-server editor window. A separate plan, `fab/plans/sahil/26-12-05-conductor-groundwork.md` step G4, proposes a persistent root flag `--host <name|url>` meaning "run this verb on another machine". The two meanings collide. Free `--host` for machines by renaming the code flag.

**One decision is the owner's and is not reopened:** the flag on `rk code exec` and `rk code commands` becomes `--editor <id>`.

**Everything else in this intake is a recommendation that the owner has not yet confirmed.** Five points came from the session that briefed this draft (rows 2, 3, 5, 6, 7 of `## Assumptions`). Four more were settled during this draft because the brief did not cover them (rows 4, 8, 9, 13). All nine are listed in one place under [Awaiting the owner's confirmation](#awaiting-the-owners-confirmation). The implementing agent should run `/fab-clarify` or check with the owner before apply if any of them is still open.

### What the code check changed in the brief

| Brief said | What the code shows |
|---|---|
| Rename the verb `rk code hosts`; keep no alias for the old `--host` | The no-alias point covers the flag. The brief does not say what happens to the old verb name, and a clean removal is unsafe: `rk code <unknown word>` prints the group help on **stdout** and exits **0** (checked with the installed v3.26.0: `rk code bogus` → 1234 bytes on stdout, exit 0). The gate the skill page teaches, `[ -n "$(rk code hosts 2>/dev/null)" ] \|\| exit 0`, would then pass as if an editor were live. This intake keeps `rk code hosts` as a hidden deprecation alias (row 4) |
| `rk doctor` prints `--host` or `rk code hosts` in hints | It does not. `doctor.go` names `rk code hosts` only in a code comment (line 959). Its `code bridge` row prints `installed v<v>; <N> live host(s)` |
| `README.md` is a surface | It is not. The README has one row, `rk code` (line 230), and never names the flag or the `hosts` verb |
| The extension or the frontend may shell out to these flags | Neither does. `app/code-bridge/src/actions.ts` runs only `rk tab web add`, `rk notify` and `rk mux send`. `app/frontend/src` has no reference to the flag or the verb |
| Tests pin the `code_exec` row | They pin only the tool **name** `code_exec`, in four name lists across three test files. No test names the `host` input. The guard that does bite is `TestMCPTableResolves`, which resolves every row's flags against the real Cobra tree, so the flag and the row must change together |
| Known starting points | Two surfaces were missing: `app/backend/cmd/rk/help_dump_test.go` pins the `code` subtree at exactly `exec`/`hosts`/`commands`, and `docs/specs/cli-layering.md` says every rename of a shipped command ships with its alias |

## Why

"Host" already means a machine everywhere else in HexoKit: `RK_HOST`, the Host Overview route, `rk remote`, the desktop shell's `hosts.json`. The `rk code` family is the one place where it means something else: one open code-server window with the `rk-code-bridge` extension running.

That was harmless while no verb took a machine. The Conductor groundwork plan changes it:

- **G3** (change `261205-f90x-rk-mcp-client`, not on `main` at the time of writing) adds `rk mcp tools --host <h>` and `rk mcp call <tool> --host <h>`, where `<h>` is a machine.
- **G4** proposes a persistent root flag `--host <name|url>` on every verb that has an MCP policy row. `code exec` has one (`code_exec`).

`rk code exec` and `rk code commands` are the only two commands in the tree that register a `--host` flag today (checked: no other `"host"` flag registration under `app/backend/cmd/rk`). If G4 lands without this change, pflag keeps the local flag and drops the inherited one without any error (`FlagSet.AddFlagSet` adds a flag only when `Lookup(name) == nil`). `rk code exec --host build-1 …` would then look for an editor with id `build-1` on the local machine instead of running on `build-1`, and the root flag would be unreachable on exactly these two verbs. G4 also builds the remote tool input by reading the policy row's args in reverse; a row that maps an input named `host` to a flag named `--host` cannot be told apart from the root flag.

Renaming now, before G4, makes the break small and loud: `--host` on the code verbs becomes an unknown flag (usage error, exit 2) until G4 gives the name its machine meaning.

Why `--editor`: the owner chose it. It fits the words already in use: the skill bundle and the README call the surface "the `code` lens editor".

## What Changes

One rule covers the whole change:

> **What a user or a model types and reads says "editor". What is stored or parsed keeps "host".**

"Editor" becomes the CLI-facing name for one open code-server window with the bridge extension active. The bridge's own records, JSON output, Go types and the extension keep calling it a host (`hostId`, `cb/hosts/`, `HostRecord`). The two words are defined as the same thing once in each of: `rk code --help`, `docs/site/skill/code.md`, `docs/specs/code-bridge.md`.

No behaviour changes: resolution order, liveness checks, pruning, exit codes, output formats and timeouts all stay as they are.

### 1. The flag: `--host <id>` becomes `--editor <id>`

File: `app/backend/cmd/rk/code.go`, `init()` (lines 150–182).

```go
codeExecCmd.Flags().StringVar(&codeExecEditorFlag, "editor", "",
    "Target the editor by id (see rk code editors)")
codeExecCmd.MarkFlagsMutuallyExclusive("editor", "folder")
codeExecCmd.MarkFlagsMutuallyExclusive("tab", "editor")
codeExecCmd.MarkFlagsMutuallyExclusive("tab", "folder")   // unchanged
```

The same three edits apply to `codeCommandsCmd`. The value still feeds `codebridge.Selector.HostID` unchanged.

**No alias is kept for `--host`** (row 3). After this change `rk code exec --host aa01 x` fails with Cobra's `unknown flag: --host`, which the root `FlagErrorFunc` already turns into a usage error (exit 2). No special hint is added for the retired flag: G4 will give the name a new meaning, and a hint would have to be removed again.

This departs from the repo's usual practice, on purpose. A renamed CLI flag normally stays as a deprecated spelling (`rk riff --preset` → `--riff-preset`, `riff.go` lines 178–183). Here the old name is about to be taken by G4, and an alias would shadow the root flag as described under Why.

### 2. The verb: `rk code hosts` becomes `rk code editors`

File: `app/backend/cmd/rk/code.go`.

- The listing verb becomes `Use: "editors [--json]"`. Output is byte-identical to today's `rk code hosts`: the same `ID FOLDER TAB SERVER PID AGE EXT` rows, the same `--json` envelope, nothing printed for zero editors, exit 0.
- `rk code hosts` stays as a **hidden deprecation alias** (row 4): same `RunE`, same `--json` flag, `Hidden: true`, ``Deprecated: "use `rk code editors` instead"``. Cobra prints the pointer on stderr and still runs the command, so stdout and the exit code are unchanged. Follow the two-instance pattern of `newInitConfCmd(use, deprecated)` in `app/backend/cmd/rk/initconf.go` (also `reaper.go`): a Cobra command cannot be registered twice, so build two instances that share the `RunE` core and bind the `--json` variable per instance.
- Register the alias under `codeCmd` before the `usageArgs` wrap loop at the end of `init()`, so a stray argument on it is still exit 2.

Why the alias, when the flag gets none:

- `docs/specs/cli-layering.md` § Non-goals: "No big-bang rename of shipped rk commands — every move ships with its alias". The mux family moves (`rk reaper`, `rk snapshot`, `rk init-conf`) and `rk agent-setup` all did this.
- Nothing needs the name `hosts` back. G4 takes the flag name only.
- Without it a stale caller fails silently in the wrong direction (see the first row of the table under Origin).
- A hidden command is absent from `-h`, from `help-dump` and from the docs, so "host" no longer has two meanings on the visible surface.

### 3. The MCP tool: `code_exec` input `host` becomes `editor`

File: `app/backend/internal/mcp/policy.go`, the `code_exec` row (line 699).

```go
{Name: "editor", Flag: "--editor", Type: ArgString},   // was {Name: "host", Flag: "--host", ...}
```

Position in `Args` is unchanged. **No alias** (row 5): the input schema is generated with `additionalProperties: false`, so a call that still sends `host` is rejected as `unknown argument "host"` before anything runs, and clients pick up the new name when they re-list tools. This is the rule `docs/specs/mcp.md` § Target rule already records for riff, where `preset` became `riff_preset` with no alias (test: `TestRiffPresetArgRenamed` in `app/backend/internal/mcp/exec_test.go`).

The row gives its flag inputs no `Description`, so the schema takes each flag's pflag usage string as the description a model reads. The usage strings in § 5 are therefore model-facing as well.

### 4. What keeps the word "host"

| Kept as is | Why |
|---|---|
| JSON field names: `hostId` in `rk code exec --all --json` rows (`codeAllResult` in `code.go`), and every field of the records under `rk code editors --json` | toolkit principle №2: machine formats are stable. The listing prints `codebridge.HostRecord` directly, and that struct is also the on-disk record the extension writes to `cb/hosts/<hostId>.json`. Renaming the field would mean a second output type or a change to the extension's wire format |
| The `<hostId>\t<result JSON>` rows of `rk code exec --all` | stdout data; the id values and layout do not change |
| The registry and sockets under the state dir: `cb/hosts/`, `cb/<hostId>.sock`, `cb/boots/` | on-disk contract shared with the installed extension; old and new versions must keep finding each other |
| `internal/codebridge` identifiers: `HostRecord`, `HostID`, `Selector.HostID`, `LiveHosts`, `HostsDir`, `ErrNoHost`, `ErrAmbiguous`, `HostListError` | internal names; "host" is correct there (the VS Code extension host) |
| The extension, `app/code-bridge/` | no change at all. "Extension host" is VS Code's own term |
| Text about the registry itself: the `pruned dead code-bridge host record <id> (<folder>)` notice, the legacy-home rows in `doctor.go` line 829 and `internal/homemigrate/legacyhomes.go` ("a live code-bridge host is registered under cb/") | they describe records under `cb/hosts/`, not something the caller targets |

In `app/backend/cmd/rk/` only, identifiers that are named after the renamed flag or verb follow the rename, because a variable named for a flag that no longer exists misleads (row 8): `codeExecHostFlag` → `codeExecEditorFlag`, `codeCmdsHostFlag` → `codeCmdsEditorFlag`, `codeHostsCmd` → `codeEditorsCmd`, `codeHostsJSONFlag` → `codeEditorsJSONFlag`, `runCodeHosts` → `runCodeEditors`, and the tests `TestCodeHosts*`, `TestCodeCommandsByHostFlag`, `TestCodeExecTabHostConflictExitsTwo`. Helpers that name a bridge host rather than the flag stay: `resolveCodeHost`, `codeLiveHosts`, `codeCallHost`, `fakeCodeHost`, `codeBridgeLiveHostCount`.

### 5. Help text and messages

Rows marked **token** print the renamed flag or verb and must change whatever the owner decides. Rows marked **prose** follow from the rule at the top of this section (row 9, awaiting confirmation). If the owner prefers a token-only rename, drop the prose rows and keep "code-bridge host" in those strings.

Runtime lines in `app/backend/cmd/rk/code.go`:

| Line | Kind | Today | After |
|---|---|---|---|
| 358 | token | `error: multiple live code-bridge hosts — pass --host to pick one:` | `error: multiple live editors — pass --editor to pick one:` |
| 366 | prose | `error: no code-bridge host with id %s` | `error: no editor with id %s` |
| 373, 512 | prose | ``error: no code-bridge host — open the code lens on %s (or check `rk doctor`)`` | ``error: no live editor — open the code lens on %s (or check `rk doctor`)`` |
| 323 | prose | `using host %s (%s)` | `using editor %s (%s)` |
| 550 | prose | `at least one host failed` (the `error.message` of the `--all --json` verdict envelope) | `at least one editor failed` |
| 258 | — | `pruned dead code-bridge host record %s (%s)` | unchanged |

The list of candidates printed under lines 358 and 366 (`<id>  <folder>  <tab>`) is unchanged. Only message text changes; no JSON key, exit code or stdout layout does.

`rk doctor`, `app/backend/cmd/rk/doctor.go` (prose): line 1004 `installed v%s; %d live host(s)` → `installed v%s; %d live editor(s)`; line 1002 `live host count unavailable — enumeration failed` → `live editor count unavailable — enumeration failed`; the comment at line 959 names `rk code editors`.

Help text in `code.go` (`Short`, `Long`, flag usage). Proposed wording; the rule is the contract, the exact words may be adjusted at apply:

| Where | After |
|---|---|
| `rk code` `Long` | Add one defining sentence: "An editor is one open code-server window with the extension active; the bridge's own records call it a host (`hostId` in JSON output)." Then: "'exec' runs any palette command by id, 'editors' lists the live editors, and 'commands' lists what an editor's palette can do." The `Subcommands:` block reads `exec      Run a VS Code command on the resolved editor` / `editors   List live editors (pruning dead records)` / `commands  List the command ids an editor can execute` |
| `exec` `Short` / `Long` | "Execute a VS Code command in an editor". The paragraph that starts `Host resolution: --host wins;` becomes `Editor resolution: --editor wins;` and its later "hosts' folders", "single live host", "every live host" become editor(s). `{hostId, folder, response}` stays. "ok:false when any host failed" → "any editor failed"; "no host" in the exit-code line → "no editor"; "the host's command list" → "the editor's command list" |
| `editors` `Short` / `Long` | "List live editors". "List the live editors as aligned rows (ID FOLDER TAB SERVER PID AGE EXT; TAB/SERVER are the editor's tab identity, '-' for an editor opened without one …)". "Zero editors prints nothing". "--json prints the host records as a JSON array …" stays, because the records keep their name |
| `commands` `Short` / `Long` | "List the command ids an editor can execute". "Resolve an editor exactly like 'rk code exec' (--editor wins, then --tab …, then the single-editor fallback)" |
| `--editor` usage (both verbs) | `Target the editor by id (see rk code editors)` |
| `--folder` usage (both verbs) | `Target the editor by workspace folder (default: git toplevel of the cwd)` |
| `--tab` usage (both verbs) | starts `Target the editor whose folder is the tab's @rk_win_code_root`; the rest is unchanged |
| `--all` usage | `Fan out to every live editor` |

Flag usage strings must still contain no backticks (pflag reads backtick-quoted text as the metavar; see the comment at `code.go` line 151).

Comments that name the retired flag are updated so they stay true: `code.go` lines 33, 283, 286; `app/backend/internal/codebridge/resolve.go` lines 35 and 122; the test messages in `resolve_test.go` lines 27, 32, 37; `app/backend/internal/homemigrate/legacyhomes.go` line 44 (`rk code hosts` → `rk code editors`).

### 6. Tests

Update:

- `app/backend/cmd/rk/code_test.go`: every `"--host"` argument (lines 349, 674, 795) and the messages beside them; every `runCodeCmd(t, "hosts", …)` call (lines 351, 591, 605, 619, 633, 641, 929, 956); the pinned messages at lines 409 (`no code-bridge host — open the code lens on /nope`) and 444/866 (`using host`); `resetCodeFlagState` (line 191) for the renamed variables and so that it also resets the alias command.
- `app/backend/cmd/rk/help_dump_test.go` lines 225 and 231: the `code` subtree is exactly `exec`, `editors`, `commands`. The hidden alias is dropped from the dump by the standard's hidden-node rule, so the count stays 3.
- `app/backend/cmd/rk/doctor_test.go` lines 1546, 1557, 1566: `live editor(s)`.

Add:

- The retired flag is a usage error: `rk code exec x --host h1` and `rk code commands --host h1` exit 2.
- `TestCodeExecAmbiguousHostsListThem` (line 415) also asserts the `pass --editor to pick one` hint. Today nothing asserts that line.
- The alias contract, in the shape of `TestInitConfAliasRunsWithDeprecationPointer` (`initconf_test.go` line 74): `rk code hosts` prints the same stdout as `rk code editors`, exits 0, and prints ``Command "hosts" is deprecated, use `rk code editors` instead``; `rk code editors` prints no deprecation text; `rk code hosts --json` still writes one clean envelope on stdout.
- The MCP rename, in the shape of `TestRiffPresetArgRenamed` (`app/backend/internal/mcp/exec_test.go` line 426): `ValidateArgs` on the `code_exec` row accepts `{"command":"x","editor":"aa01"}` and `BuildArgv` yields `code exec x --editor aa01 --json`; `{"command":"x","host":"aa01"}` fails with `unknown argument "host"`.

Unchanged and expected to keep passing: `TestMCPTableResolves` (`app/backend/cmd/rk/mcp_test.go`), `TestTableShape` and `TestMutationAnnotations` (`app/backend/internal/mcp/policy_test.go`), `TestMCPEndToEnd` (`app/backend/cmd/rk/mcp_e2e_test.go`). They pin the tool name `code_exec`, which does not change.

Optional: add `"code"` to the topic list of `TestSkillTopicCommandsResolve` (`app/backend/cmd/rk/skill_test.go` line 384), which checks fenced examples against the live command tree. Today it covers only `restore` and `context`, so nothing would catch a stale `rk code hosts` in the skill page. Do it only if the existing examples on the page pass without changes to the test's parser.

### 7. Documentation that ships with the code

Every literal `--host` and `rk code hosts` becomes `--editor` and `rk code editors`. Prose about what the caller targets says "editor"; prose about records, sockets and the extension keeps "host".

| File | What changes |
|---|---|
| `docs/site/skill/code.md` (93 lines) | The gate at line 11 (`rk code editors`), the section at lines 16–23 (retitled `rk code editors`; its defining sentence becomes "An editor is one open code-server window with the bridge extension active (the bridge's records call it a host)"), the resolution list at lines 57–66, the exit-code line 70, and the quoted note `using editor <id> (<folder>)` at line 63. `<hostId>` and `{hostId, folder, response}` at line 64 stay. Line 93 follows the doctor row |
| `docs/site/skill.md` line 63 | "resolving its editor via `--editor`/`--tab` …. `rk code editors` lists live editors" |
| `app/backend/cmd/rk/skill/code.md`, `app/backend/cmd/rk/skill/skill.md` | Never edited by hand. Run `./scripts/sync-skill.sh` after editing the two canonical files; `TestSkillTopicsMatchCanonical` fails on drift and `TestSkillTopicsWithinLineBudget` holds each page to 150 lines |
| `docs/specs/code-bridge.md` | § CLI surface (lines 71–78), § Host resolution (lines 86–101: step 1 becomes `--editor`, step 3 "With no `--editor`/`--tab`/`--folder`"), the listing verb at lines 77 and 101, line 237 (the P2 row) and line 248. Add the one-line definition of "editor". The architecture text and diagram (extension host, host record, `cb/hosts/<hostId>.json`) stay |
| `docs/specs/mcp.md` | Line 116 (`code hosts` in the list of `--json` verbs) and line 339 (tier-two list) become `code editors`. Add one sentence beside the riff sentence in § Target rule or in the notes under the policy table: the `code_exec` input `editor` was `host`; the old name is not aliased and the strict schema rejects it |
| `docs/specs/cli-layering.md` | Record the rename where the other moves are recorded: `rk code editors` ← `rk code hosts`, rename + deprecation alias; `--editor` ← `--host`, no alias because the root flag takes the name |
| `docs/specs/ui-state.md` line 364 | The comment `# host = the one registered with tab @N` becomes `# editor = …` |
| `README.md` | No change (see Origin) |

`docs/specs/openai-mcp.md`, `docs/wiki/`, `fab/plans/` and `app/code-bridge/README.md` name only `rk code exec` or the tool name and need no edit.

### 8. Toolkit standards check

The constitution's Toolkit Standards section requires a CLI-surface change to be checked against `shll standards`. Read at intake: `principles`, `skill`, `help-dump`, and rule 7 of `readme-extraction`.

| Standard | What it requires here |
|---|---|
| principles №2, machine formats are stable | No `--json` document changes shape. Field names stay (`hostId`). Only human-readable message text changes |
| principles №3 and `help-dump` | The dump is produced by walking the Cobra tree, so `editors` and `--editor` appear in it with no dump code change. Hidden nodes are dropped, so the `hosts` alias never appears. The alias must be a separate hidden command, not a Cobra `Aliases` entry, which would be visible and would have to be emitted as the dump's `aliases` field. The pinning test (`help_dump_test.go`) is updated |
| principles №4, exit codes | Unchanged table: `0` ok, `1` operational, `2` usage. The retired `--host` is a usage error (2). An `--editor` id that matches nothing stays operational (1) and still lists the live ids |
| principles №5, read or write is clear from the name | `editors` is a listing, as `hosts` was. It still prunes dead records as a side effect, as today |
| principles №7, compose by probing | No sibling tool calls the flag or the verb: the fab-kit skills and the `shll-toolkit` bootstrap skill name only `rk code exec`. Nothing outside this repo needs a coordinated change |
| `skill` | `docs/site/skill.md` and `docs/site/skill/code.md` are canonical; `rk skill` and `rk skill code` must print them byte for byte, static, each at most 150 lines. Edit the canonical files, then run `scripts/sync-skill.sh` |
| `readme-extraction` rule 7 | hexokit.com cross-checks `README.md` and `docs/site/**` against the help-dump and warns on a flag or command that does not exist. A leftover `--host` or `rk code hosts` under `docs/site/` would raise that warning |

### Out of scope

- **G4 itself**: the persistent root flag `--host <name|url>`, the inverse mapping of the policy table, and anything that runs a verb on another machine. This change only frees the name.
- **G3** (`rk mcp tools`, `rk mcp call`): a separate change. It also edits `docs/site/skill.md` and `docs/specs/mcp.md`, so expect a small text conflict with whichever lands second.
- **Any behaviour change**: resolution order, liveness and pruning, exit codes, stdout layouts, timeouts, the mutual-exclusion rules.
- Renaming JSON fields, registry paths, sockets, `internal/codebridge` identifiers, or anything in `app/code-bridge/` and `app/frontend/`.
- The other machine-sense uses of "host" (`rk remote`, the desktop shell's `hosts.json`, `RK_HOST`). They already mean a machine.
- Two things noticed and left alone: (a) `rk <group> <unknown word>` printing the group help with exit 0, which is Cobra's default for a parent command with no `Run` and affects every command family, not only `code`; (b) the `code_exec` row describes its `command` input as "The code-server CLI command (e.g. ls, read, grep)", while the verb takes a VS Code palette command id.

### Awaiting the owner's confirmation

| Row | Recommendation | Source |
|---|---|---|
| 2 | `rk code hosts` is renamed `rk code editors` in this same change | briefing session |
| 3 | No alias for `--host` on `rk code exec` and `rk code commands` | briefing session |
| 4 | `rk code hosts` stays as a hidden deprecation alias | this draft |
| 5 | MCP `code_exec` input `host` becomes `editor`, no alias | briefing session |
| 6 | JSON field names stay (`hostId`, the record fields) | briefing session |
| 7 | Internal names stay (`internal/codebridge`, the `cb/hosts/` registry, the extension) | briefing session |
| 8 | In `cmd/rk` only, identifiers named after the renamed flag or verb follow the rename | this draft |
| 9 | Help text, `rk code` messages and the `rk doctor` code-bridge row say "editor" (the prose rows of § 5) | this draft |
| 13 | No announcement or what's-new post ships with the change | this draft |

## Affected Memory

- `run-kit/code-bridge`: (modify) the `rk code` family synopsis (`--editor`, `editors`, the hidden `hosts` alias), the resolution order and its quoted messages, the doctor row text, the skill-topic paragraph, and the "Live-verified host resolution" requirement (`--editor` exact first; `--tab` exclusive with `--editor` and `--folder`). Add the editor/host vocabulary rule as a design decision.
- `run-kit/mcp`: (modify) the `code_exec` row description: input `editor` (was `host`), not aliased.
- `run-kit/architecture/cli`: (modify) the `code` row (`commands [--folder] [--editor]`, the `editors` verb and its alias) and the list of envelope verbs (`code editors`).
- `run-kit/toolkit-standards`: (modify) the `code` conformance notes: the usage-class example (`--editor` with `--folder`), the help-dump pin (`exec`/`editors`/`commands`), the list of `--json` verbs.
- `run-kit/architecture/backend-packages`: (modify) the `internal/codebridge` row's description of `Resolve` (`--editor` exact first). Package contents do not change.

## Impact

- **Go, CLI**: `app/backend/cmd/rk/code.go` (flags, verb, alias, help, messages), `app/backend/cmd/rk/doctor.go` (two strings, one comment).
- **Go, MCP**: `app/backend/internal/mcp/policy.go` (one row).
- **Go, comments only**: `app/backend/internal/codebridge/resolve.go`, `app/backend/internal/homemigrate/legacyhomes.go`.
- **Tests**: `app/backend/cmd/rk/code_test.go`, `help_dump_test.go`, `doctor_test.go`, `app/backend/internal/mcp/exec_test.go` (new test), `app/backend/internal/codebridge/resolve_test.go` (messages), optionally `app/backend/cmd/rk/skill_test.go`.
- **Docs**: `docs/site/skill.md`, `docs/site/skill/code.md`, their embedded copies under `app/backend/cmd/rk/skill/`, `docs/specs/code-bridge.md`, `docs/specs/mcp.md`, `docs/specs/cli-layering.md`, `docs/specs/ui-state.md`.
- **Not touched**: `app/code-bridge/`, `app/frontend/`, `app/desktop/`, `README.md`, `scripts/`, the HTTP API, on-disk state.
- **Breaking for callers**: `--host` on the two code verbs (exit 2) and the `host` input of the `code_exec` MCP tool (rejected by the schema). `rk code hosts` keeps working with a deprecation pointer on stderr. Message text on stderr changes.
- **Order**: lands before G4. Independent of G3 except for the possible text conflict noted above.
- **PR evidence**: nothing is observable in the web UI or the desktop shell, so the implementing PR states `No recording: CLI only`.
- **Gates** (`fab/project/code-quality.md`): `just lint`, then `cd app/backend && go test ./...`.

## Open Questions

- Does the owner confirm the nine rows under "Awaiting the owner's confirmation"? Rows 4 and 9 change the size of the diff the most: row 4 adds the hidden alias, row 9 decides between the full "editor" wording and a token-only rename.
- Should the retired `rk code hosts` alias get a removal date, or stay until the next deliberate cleanup like the mux aliases?

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | The flag on `rk code exec` and `rk code commands` becomes `--editor <id>` | Decided by the owner; not reopened. Only these two commands register a `--host` flag | S:100 R:60 A:100 D:100 |
| 2 | Confident | `rk code hosts` is renamed `rk code editors` in the same change | Recommended by the briefing session, not confirmed by the owner. One rename leaves one vocabulary; a flag `--editor` whose ids come from a verb called `hosts` would keep both words visible | S:60 R:65 A:60 D:65 |
| 3 | Confident | No alias for `--host` on the code verbs; the retired flag is a plain usage error with no special hint | Recommended by the briefing session, not confirmed. Checked: pflag keeps a local flag over an inherited one of the same name, so an alias would hide G4's root flag on these verbs. Departs from the riff `--preset` deprecation practice for that reason | S:65 R:60 A:80 D:75 |
| 4 | Confident | `rk code hosts` stays as a hidden deprecation alias of `rk code editors` | Settled in this draft, not confirmed. `docs/specs/cli-layering.md` says every rename ships with its alias; without one, `rk code hosts` prints group help on stdout with exit 0 and passes the documented gate. Nothing needs the name `hosts` back | S:35 R:85 A:75 D:55 |
| 5 | Confident | MCP `code_exec` input `host` becomes `editor` mapped to `--editor`, no alias | Recommended by the briefing session, not confirmed. Same rule as riff's `preset` → `riff_preset` in `docs/specs/mcp.md` § Target rule; `TestMCPTableResolves` forces the row to follow the flag | S:65 R:65 A:85 D:80 |
| 6 | Confident | JSON field names stay (`hostId` and the record fields) | Recommended by the briefing session, not confirmed. toolkit principle №2; the listing prints the same struct the extension writes to disk, so a rename would need a second type or a wire-format change | S:65 R:70 A:85 D:75 |
| 7 | Confident | Internal names stay: `internal/codebridge` identifiers, the `cb/hosts/` registry and sockets, the extension | Recommended by the briefing session, not confirmed. On-disk contract shared with installed extensions; "extension host" is VS Code's term | S:65 R:85 A:85 D:75 |
| 8 | Confident | In `cmd/rk` only, identifiers and test names that are named after the renamed flag or verb follow the rename | Settled in this draft. Narrows row 7: a variable named `codeExecHostFlag` bound to `--editor` misleads; helpers that name a bridge host stay | S:35 R:95 A:80 D:65 |
| 9 | Confident | Help text, `rk code` messages and the `rk doctor` code-bridge row say "editor"; text about registry records keeps "code-bridge host" | Settled in this draft, not confirmed. Once G4 lands, "no code-bridge host" printed for a command run with `--host build-1` reads as a machine error. Message text is not a stable contract. The token-only alternative is marked row by row in § 5 | S:35 R:80 A:50 D:40 |
| 10 | Certain | Skill pages (canonical plus synced copies), `docs/specs/code-bridge.md`, `mcp.md`, `cli-layering.md` and `ui-state.md` ship in the same change; `README.md` is untouched | Constitution § Toolkit Standards and the `skill` standard; the drift test fails the build if the copies diverge; the README never names the flag or the verb | S:60 R:90 A:90 D:85 |
| 11 | Confident | Add tests for the retired flag (exit 2), the alias contract, the `pass --editor` hint and the MCP rename | `fab/project/code-quality.md` requires tests for changed behaviour; each has an existing test of the same shape to copy | S:50 R:90 A:85 D:75 |
| 12 | Confident | One change, landing before G4, with no behaviour change beyond naming; G4 and G3 are out of scope | The brief sets the scope; the plan's order table makes G4 depend only on G3, so this rename can land any time before G4 | S:70 R:80 A:80 D:80 |
| 13 | Confident | No announcement or what's-new post ships with the change | Settled in this draft, not confirmed. The repo has no stated convention for announcing a CLI rename, and the breaks are loud (exit 2, schema rejection) or covered by the alias | S:30 R:90 A:50 D:55 |

13 assumptions (2 certain, 11 confident, 0 tentative, 0 unresolved).
