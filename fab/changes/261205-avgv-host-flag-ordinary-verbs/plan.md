# Plan: `--host` on ordinary verbs

**Change**: 261205-avgv-host-flag-ordinary-verbs
**Intake**: `intake.md`

## Requirements

### CLI: the root `--host` flag

#### R1: A persistent root flag sends the command to another machine
`rootCmd` MUST declare a persistent string flag `--host`. When the flag is not set, every command MUST behave exactly as before. When it is set, the invoked command's own `RunE`/`Run` MUST NOT run; the invocation MUST be dispatched to the named machine's `/mcp` instead. Cobra MUST parse flags and validate arguments exactly once, as for a local run, so `--help`, `--version`, flag-parse errors, argument-count errors and flag-group errors are unchanged. The dispatch MUST work both through `execute()` and when a test calls `rootCmd.Execute()` directly. `--host` MUST be accepted before the subcommand, between path words, and after the positionals.

- **GIVEN** a daemon at `<url>` serving the default policy table
- **WHEN** `rk mux panes -L work --json --host <url>` runs
- **THEN** the local `mux panes` `RunE` does not run and the remote executes `mux panes -L work --json`
- **AND** `rk --host <url> mux panes -L work --json` and `rk mux --host <url> panes -L work --json` do the same

- **GIVEN** any command
- **WHEN** it runs with `--help` and `--host <url>`
- **THEN** help prints and no request is made

#### R2: The client verbs and the machine-invoked contracts stay local
`rk mcp tools` and `rk mcp call` MUST read the root `--host` flag and MUST NOT declare a local `--host`; their behaviour MUST be unchanged (with the flag: that machine; without: the local daemon's `/mcp`). The dispatch MUST NOT apply to them, to either `agent hook` instance (the family member and the `agent-hook` root alias), or to the `tmux-guard` alias: these run locally whether or not `--host` is set.

- **GIVEN** the G3 tests for `rk mcp tools` and `rk mcp call`
- **WHEN** they run against the root flag
- **THEN** they pass with `--host` supplied and with `--host` omitted

#### R3: Host resolution is the G3 resolver
The dispatch MUST resolve `--host` with `resolveMCPHost` (supplied): an `http(s)` URL as given (`/mcp` appended to an empty or `/` path), a bare name through the `rk remote` store, an unknown name a usage error listing the registered remotes, an empty value a usage error.

- **GIVEN** a remotes store holding `build-1`
- **WHEN** `rk mux panes -L w --json --host nope` runs
- **THEN** it exits 2, names `build-1` as a registered remote, and makes no request

### MCP: finding the row and inverting the command line

#### R4: Row lookup
The candidate rows for a command MUST be the rows of `mcp.Table` whose `Path` equals the command path (root name removed). If none match, a row whose `Path` equals the parent path MUST match when its first positional input has an `Enum` containing the child command's name; the child name becomes the first positional. With no row, the result MUST be a usage error (exit 2, no request) that names the command and hints `rk mcp tools --host <h>`. For `serve` and the bare root the message SHOULD add that `--host` names another machine and the bind address is `RK_HOST` / `RK_PORT`. When two rows share a path, the dispatch MUST take the first row, in table order, that covers every flag the user set and whose inverted input validates; if no covering row validates it MUST report the first covering row's error; if no row covers it MUST name the flag no row exposes.

- **GIVEN** the default table
- **WHEN** `rk board pin main @3 -L w --json --host <url>` runs
- **THEN** the remote executes the `board` tool with `action=pin, name=main, window=@3, server=w`

- **GIVEN** the default table
- **WHEN** `rk daemon status --host <url>` runs
- **THEN** it exits 2 with the `rk mcp tools --host <url>` hint and makes no request

- **GIVEN** the default table
- **WHEN** `rk mux send %3 "yes" --answer -L w --json --host <url>` runs
- **THEN** the `answer` tool is called, and without `--answer` the `send` tool is called

#### R5: The argv inverse lives in `internal/mcp`
`internal/mcp` MUST provide the inverse of `BuildArgv`: given a row and a parsed invocation (the executed Cobra command, its positionals, and a stdin reader), it returns the tool input. Rules: a `Flag` input is set from a `Changed` flag by type (Boolean, Integer, String, StringArray via the flag's slice), and a String input on a repeatable flag takes exactly one element (two or more is a usage error); the k-th CLI positional goes to the k-th positional arg in row order, a StringArray positional takes the rest, an Integer positional is parsed, and surplus positionals are a usage error; a `Format` positional is parsed by running its template backwards (`{name}` captures, `[…]` optional), with integer inputs converted; a flag-shaped `Literal` consumes the flag of that name, an unconditional one MUST have been typed, and a `When` literal MUST have been typed exactly when its input is present; `--` needs nothing; the `-` literal's positional slot carries the row's `Stdin` input, as literal text or, when the token is `-`, read from stdin capped at 1 MiB. After the walk every flag the user set MUST have been consumed, except the root's own persistent flags; a leftover flag is a usage error naming it and the tool.

- **GIVEN** the `tab_web` row
- **WHEN** the positional `@3/web/2` is inverted
- **THEN** the input has `window=@3` and `slot=2`; `@3` alone gives `window=@3` and no `slot`

- **GIVEN** the `send` row
- **WHEN** `mux send %3 - -L w --json` is inverted with `hello` on stdin
- **THEN** the input is `{target:%3, server:w, message:hello}`

- **GIVEN** the `send` and `answer` rows
- **WHEN** `mux send %3 "hi" --force -L w --json` is inverted
- **THEN** the error says `--force` is not available over `--host`

#### R6: Every row round-trips or is call-only
For every row of `mcp.Table`, either `BuildArgv(row, Invert(row, parse(argv)))` MUST equal `argv` for a representative `argv` built by `BuildArgv`, or the row MUST be on a named call-only list in `internal/mcp` with a one-line reason per entry. The list starts as `gui_shot` and `riff`. A call-only tool MUST be refused over `--host` with a usage error (no request) whose hint is `rk mcp call <tool> --host <h>`. A test MUST walk the whole table so a new row forces a decision.

- **GIVEN** the default table
- **WHEN** the table-walk test runs
- **THEN** all 34 rows are accounted for: 32 round-trip and `gui_shot`, `riff` are call-only

- **GIVEN** the default table
- **WHEN** `rk gui shot --json --host <url>` runs
- **THEN** it exits 2 with the hint `rk mcp call gui_shot --host <url>` and makes no request

#### R7: `-L` is required where the row takes a server
Over `--host`, a row with an optional input mapped to the `-L` flag MUST require `-L`; without it the result is a usage error and no request. Exceptions, held in one small function beside the inverse: `inventory`, and `board` with `action=show`.

- **GIVEN** the default table
- **WHEN** `rk mux panes --json --host <url>` runs
- **THEN** it exits 2 saying `-L <server>` is needed and makes no request

- **GIVEN** the default table
- **WHEN** `rk mux inventory --json --host <url>` or `rk board show --json --host <url>` runs
- **THEN** the tool is called without a `server` input

### CLI: output, validation and errors

#### R8: Output form and exit code
For a row with an unconditional `--json` literal, `--json` MUST have been typed; stdout MUST be exactly one `--json` envelope rebuilt with `mcpclient.Result.Envelope()` and written through the `cmd/rk/output.go` sink. Without `--json` the result MUST be a usage error naming the fix, with no request. A text row (`skill_topic`, `snapshot_show`, `snapshot_restore`) MUST print the tool's text unchanged on stdout, and a tool error's message on stderr. The exit code MUST mirror the envelope: 0 for `ok:true`, 2 for `error.code == "usage"`, otherwise 1.

- **GIVEN** a stub tool that prints an envelope
- **WHEN** `rk mux panes -L work --json --host <url>` runs
- **THEN** stdout is that envelope and the exit code is 0

- **GIVEN** the default table
- **WHEN** `rk mux panes -L work --host <url>` runs
- **THEN** it exits 2 with a message that says to add `--json`, and makes no request

- **GIVEN** a stub tool that prints text
- **WHEN** `rk skill mux --host <url>` runs
- **THEN** stdout is the text, not an envelope

#### R9: Validate locally, fail before the wire
The inverted input MUST be validated with `mcp.ValidateArgs` on this machine before any request. Every usage-class refusal (no row, call-only, flag not exposed, missing `--json` or `--detach`, missing `-L`, validation failure, unknown or empty host) MUST make no request.

- **GIVEN** the default table
- **WHEN** `rk mux await %3 -L w --timeout 300 --json --host <url>` runs
- **THEN** it exits 2 naming `timeout`, and makes no request

#### R10: Errors follow the envelope boundary and G3's mapping
Dispatch errors MUST follow the existing envelope boundary rule: with `--json` on the command the failure is one `ok:false` envelope on stdout (carrying `hint` and `reason` where present); otherwise the message and hint go to stderr. Transport errors MUST reuse `mcpClientError` (unreachable → operational, reason `unreachable`; deadline → reason `timeout`; non-MCP endpoint → operational; unknown tool → usage). A remote verb failure MUST surface as its own envelope and exit code.

- **GIVEN** nothing listening at `<url>`
- **WHEN** `rk mux panes -L w --json --host <url>` runs
- **THEN** stdout is an `ok:false` envelope with `reason:"unreachable"` and the exit code is 1

- **GIVEN** a stub tool that prints an `ok:false` usage envelope
- **WHEN** a JSON verb runs over `--host`
- **THEN** the exit code is 2 and the error object is the stub's

### Configuration and documentation

#### R11: `RK_HOST` / `RK_PORT` are unchanged
`RK_HOST` and `RK_PORT` MUST keep their meaning and MUST NOT be read to resolve a `--host` call. The flag's help text, `docs/specs/mcp.md` and `README.md` MUST each say that `--host` is not the daemon's bind address.

- **GIVEN** `RK_HOST` and `RK_PORT` set to an unused address
- **WHEN** a verb runs with `--host <url>`
- **THEN** the request goes to `<url>`

#### R12: Docs ship with the flag
`docs/specs/mcp.md` § Client MUST gain a subsection for `--host` on ordinary verbs (row lookup, the inverse and round-trip property, required `--json`, text rows, the call-only list with reasons, required `-L` and its exceptions, the row's defaults and bounds with the `await` example, version skew, the `RK_HOST` / `RK_PORT` paragraph) and MUST describe `--host` on `rk mcp tools|call` as the root flag. `docs/specs/cli-layering.md` MUST name the root flag. `docs/site/skill.md` MUST mention it within the 150-line budget, `docs/site/skill/mux.md` MUST gain a short section with examples and the three rules (`--json`, `-L`, no own pane), and the embedded copies MUST be re-synced with `scripts/sync-skill.sh`. `README.md` MUST carry an entry for the global flag and the `RK_HOST` sentence.

- **GIVEN** the edited skill sources
- **WHEN** `TestSkillEmbedMatchesCanonical` and the line-budget test run
- **THEN** both pass

### Non-Goals

- Human tables drawn from a remote result; saving image results locally.
- Shell completion of host names; a `host:port` shorthand; the pushed host list (Conductor K7); auth; retries.
- Any new, changed or removed policy row; any change to the server side of `internal/mcp`.

### Design Decisions

#### `--json` is required over `--host`
**Decision**: A verb whose tool returns JSON is refused over `--host` unless `--json` was typed; text tools print their text.
**Why**: `--host` says where a command runs and must not change what it prints. It keeps "human tables from a remote result" an additive follow-up, and a refusal can be relaxed later without breaking a caller.
**Rejected**: Printing the envelope with or without `--json` (the plan's proposal). It changes a command's output format by a location flag and makes the follow-up a breaking change.
*Introduced by*: 261205-avgv-host-flag-ordinary-verbs

#### The remote runs what was typed
**Decision**: The inverse refuses a flag the tool does not expose and requires the row's unconditional flag literals (`--json`, `--detach`) to be typed; the row's defaults and bounds apply.
**Why**: The round-trip property `BuildArgv(Invert(argv)) == argv` is then the whole contract, and a flag is never silently dropped.
**Rejected**: Dropping unexposed flags or adding fixed literals silently. The command that ran would differ from the command typed.
*Introduced by*: 261205-avgv-host-flag-ordinary-verbs

#### Dispatch replaces `RunE` after Cobra's single parse
**Decision**: An idempotent walk wraps each runnable command's `RunE`/`Run`; the wrapper dispatches when the root flag is `Changed`.
**Why**: Cobra's help, version, flag and argument validation stay exactly as for a local run, and flags are parsed once (slice flags append on a second parse).
**Rejected**: A pre-pass over `os.Args` before `ExecuteC`. It needs a second parse and its own copy of Cobra's help and error handling.
*Introduced by*: 261205-avgv-host-flag-ordinary-verbs

#### One `--host`, read by the client verbs too
**Decision**: `rk mcp tools` and `rk mcp call` drop their local `--host` and read the root flag.
**Why**: One flag with one meaning; a local flag of the same name would shadow the root one on exactly the two verbs that are the client.
**Rejected**: Keeping both. Two declarations of one name with separate variables and reset logic.
*Introduced by*: 261205-avgv-host-flag-ordinary-verbs

## Tasks

### Phase 1: Setup

- [x] T001 Declare the persistent root flag `--host` in `app/backend/cmd/rk/root.go` (package var, help text stating it is another machine over MCP and not the bind address) <!-- R1 -->
- [x] T002 Make `rk mcp tools` and `rk mcp call` read the root flag: remove the two local `--host` flags in `app/backend/cmd/rk/mcp.go`, update `mcp_tools.go`, `mcp_call.go`, `mcp_client.go`, and the flag resets in `mcp_tools_test.go`, `mcp_call_test.go`, `mcp_client_test.go` <!-- R2 -->

### Phase 2: Core Implementation

- [x] T003 Add `app/backend/internal/mcp/invert.go`: the `Invocation` type and the argv inverse per R5 (flag inputs by type, positionals by order, array rest, integer parse, literals, `When`, the stdin slot with the 1 MiB cap, leftover-flag refusal, root persistent flags ignored) <!-- R5 -->
- [x] T004 Add the `Format` template inverse to `app/backend/internal/mcp/invert.go` (`{name}` capture, `[…]` optional, integer conversion, non-fitting token is a usage error) <!-- R5 -->
- [x] T005 Add row lookup and selection to `app/backend/internal/mcp/invert.go`: exact path, action-enum parent, flag coverage then validation across rows sharing a path, the call-only list with reasons (`gui_shot`, `riff`), and the server-required function with its `inventory` / `board show` exceptions <!-- R4 -->
- [x] T006 [P] Add `app/backend/internal/mcp/invert_test.go`: one case per inverse rule, the lookup rules, the call-only list, and the server-required function, on synthetic rows and a small Cobra tree <!-- R5 -->
- [x] T007 Add `app/backend/cmd/rk/host_dispatch.go`: the dispatcher (resolve host with `resolveMCPHost`, match the row, refuse call-only and missing `-L`, validate with `mcp.ValidateArgs`, call through `mcpclient.Client`, write the envelope or the text, map errors per R8 to R10) <!-- R8 -->
- [x] T008 Install the dispatch in `app/backend/cmd/rk/host_dispatch.go` and `root.go`: an idempotent tree walk that wraps `RunE`/`Run`, triggered so both `execute()` and a direct `rootCmd.Execute()` get it; exempt `mcp tools`, `mcp call`, both `agent hook` instances and the `tmux-guard` alias <!-- R1 -->

### Phase 3: Integration & Edge Cases

- [x] T009 Add the table-walk round-trip test over the real `mcp.Table` in `app/backend/cmd/rk/host_dispatch_test.go` (sample input per row, canonical duration forms, every row round-trips or is call-only, every call-only name is a real tool) <!-- R6 -->
- [x] T010 Add the end-to-end tests in `app/backend/cmd/rk/host_dispatch_test.go` against the real `mcp.Server.HTTPHandler` in `httptest` with a recording stub executable: the R1, R3, R4, R7, R8, R9, R10 and R11 scenarios, a request counter for every "no request" case, `--help` with `--host`, and `rk status --json --host` returning the stub's document <!-- R8 -->
- [x] T011 Update tests that pin help output for the new global flag (`app/backend/cmd/rk/help_dump_test.go`, `TestMCPClientHelpDump`, any other pinned help) <!-- R1 -->

### Phase 4: Polish

- [x] T012 [P] Add the `--host` subsection to `docs/specs/mcp.md` § Client and update the `rk mcp tools|call` host wording <!-- R12 -->
- [x] T013 [P] Name the root flag in `docs/specs/cli-layering.md` (root surface and the `mcp` bullet) <!-- R12 -->
- [x] T014 [P] Extend the capability line in `docs/site/skill.md`, add the section to `docs/site/skill/mux.md`, run `scripts/sync-skill.sh` <!-- R12 -->
- [x] T015 [P] Add the global-flag entry and the `RK_HOST` sentence to `README.md` <!-- R11 -->
- [x] T016 Run the gates: `just lint`, `just test-backend`, `just build`; fix what they find <!-- R1 -->

## Execution Order

- T003 and T004 block T005; T005 blocks T007; T001 blocks T002, T007 and T008
- T009 and T010 need T008
- T012 to T015 are independent of each other and of the tests
- T016 runs last; do not edit source while `just test-backend` runs (8 to 10 minutes)

## Acceptance

### Functional Completeness

- [ ] A-001 R1: `rootCmd` has a persistent `--host` flag; with it set a command's own `RunE` does not run and the invocation is dispatched; without it nothing changes
- [ ] A-002 R2: `rk mcp tools` and `rk mcp call` declare no local `--host` and read the root flag; the hook instances and the `tmux-guard` alias are exempt from dispatch
- [ ] A-003 R3: The dispatch resolves `--host` with `resolveMCPHost`; URL, remote name, unknown name and empty value behave as specified
- [ ] A-004 R4: Row lookup implements exact path, action-enum parent, the no-row usage error with its hint, and coverage-then-validation selection
- [ ] A-005 R5: The inverse in `internal/mcp` implements every rule in R5
- [ ] A-006 R6: A named call-only list holds `gui_shot` and `riff` with reasons; a call-only tool is refused with the `rk mcp call` hint
- [ ] A-007 R7: `-L` is required for rows with an optional `-L` input, except `inventory` and `board show`
- [ ] A-008 R8: JSON rows require `--json` and print one envelope; text rows print text; the exit code mirrors the envelope
- [ ] A-009 R9: The input is validated with `mcp.ValidateArgs` before any request
- [ ] A-010 R10: Dispatch errors follow the envelope boundary; transport errors reuse `mcpClientError`
- [ ] A-011 R11: `RK_HOST` / `RK_PORT` are not read for a `--host` call, and the flag help, the spec and the README each state the difference
- [ ] A-012 R12: The spec subsection, the cli-layering lines, the skill bundle line, the `mux` topic section, the synced copies and the README entries exist and match the behaviour

### Behavioral Correctness

- [ ] A-013 R2: `rk mcp tools` and `rk mcp call` behave as before, with and without `--host`
- [ ] A-014 R1: `--help`, `--version`, a flag-parse error and an argument-count error behave the same with and without `--host`

### Scenario Coverage

- [ ] A-015 R1: A test shows `--host` accepted before the subcommand, between path words and after the positionals
- [ ] A-016 R4: Tests show `board pin` and `tab web rm` reaching the parent rows, `daemon status` refused, and `--answer` / `--key` selecting `answer`
- [ ] A-017 R5: Tests cover each inverse rule, including both `Format` shapes and the stdin slot as text, as `-`, absent and over the cap
- [ ] A-018 R6: The table-walk test accounts for all rows of `mcp.Table`
- [ ] A-019 R7: Tests show `mux panes` without `-L` refused and `inventory` / `board show` without `-L` going through
- [ ] A-020 R8: Tests show the envelope for a JSON row, the refusal without `--json`, and text for `rk skill mux`

### Edge Cases & Error Handling

- [ ] A-021 R9: Every usage-class refusal in R9 is asserted to make zero requests
- [ ] A-022 R10: An unreachable endpoint exits 1 with `reason:"unreachable"`; a remote usage failure exits 2 with the remote's error object
- [ ] A-023 R5: Two `--key` flags, a surplus positional, a non-numeric integer positional and a `When` literal typed without its input are usage errors
- [ ] A-024 R3: An unknown host name lists the registered remotes; an empty `--host` is a usage error

### Code Quality

- [ ] A-025 Pattern consistency: New code follows the naming and structure of `cmd/rk` (family file naming, `usageError`, the output sink) and `internal/mcp`
- [ ] A-026 No unnecessary duplication: `resolveMCPHost`, `mcpClientError`, `writeMCPError`, `lookupFlag`, `ValidateArgs`, `BuildArgv` and the envelope sink are reused, not copied
- [ ] A-027 No god functions: no new function exceeds 50 lines without a clear reason
- [ ] A-028 No magic values: the stdin cap and the root-flag name are named constants; the call-only list carries a reason per entry
- [ ] A-029 Comments state constraints, not narration, and cite no change IDs or PR numbers
- [ ] A-030 Closed sets: any new closed set is a named type with constants; any new `switch` over a typed enum passes `exhaustive`
- [ ] A-031 Tests: every added behaviour has a test; `just lint`, `just test-backend` and `just build` pass

### Security

- [ ] A-032 R9: The dispatch starts no subprocess on this machine; the endpoint comes only from a validated URL or the `rk remote` store; no auth or identity header is sent
- [ ] A-033 R5: Stdin read for a message is capped at 1 MiB

## Notes

- Check items as you review: `- [x]`
- All acceptance items must pass before `/fab-continue` (hydrate)
- If an item is not applicable, mark checked and prefix with **N/A**: `- [x] A-NNN **N/A**: {reason}`

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Confident | The inverse and row lookup go in a new `internal/mcp/invert.go`, not in `exec.go` | The intake allows either; a separate file keeps `exec.go` about execution and the inverse testable beside it | S:60 R:90 A:85 D:70 |
| 2 | Confident | The dispatcher and the wrap installer share `cmd/rk/host_dispatch.go` | Family file naming in `cmd/rk`; one file per concern | S:60 R:90 A:85 D:75 |
| 3 | Confident | The wrap trigger is apply's choice among mechanisms that satisfy R1 (for example a Cobra initializer running a `sync.Once` walk) | The intake fixes the requirements and names the constraint that `root.go`'s `init()` is too early | S:50 R:85 A:80 D:60 |
| 4 | Confident | The end-to-end tests use a stub executable that records argv and stdin, extending G3's `serveMCPCommands` / `runMCPCmd` helpers | G3's tests already mount the real handler over the default table this way | S:65 R:90 A:85 D:75 |

4 assumptions (0 certain, 4 confident, 0 tentative).
