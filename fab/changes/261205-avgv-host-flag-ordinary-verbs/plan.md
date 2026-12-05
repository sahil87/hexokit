# Plan: `--host` on ordinary verbs

**Change**: 261205-avgv-host-flag-ordinary-verbs
**Intake**: `intake.md`

## Requirements

### CLI: the root `--host` flag

#### R1: A persistent root flag sends the command to another machine
`rootCmd` MUST declare a persistent string flag `--host`. When the flag is not set, every command MUST behave exactly as before. When it is set, the invoked command's own `RunE`/`Run` MUST NOT run; the invocation MUST be dispatched to the named machine's `/mcp` instead. Cobra MUST parse flags and validate arguments exactly once, as for a local run, so `--help`, `--version`, flag-parse errors, argument-count errors and flag-group errors are unchanged. The dispatch MUST work both through `execute()` and when a test calls `rootCmd.Execute()` directly. `--host` MUST be accepted before the subcommand, between path words, and after the positionals. Three shapes are stated explicitly. A command that takes raw argv (`DisableFlagParsing`: `browse`, `mux guard`, the `tmux-guard` alias) MUST NOT interpret `--host`: it stays local and its argv reaches its handler untouched, so `--help` and every other token behave as without the flag. `riff`, which parses its own argv inside its handler, MUST check the flag immediately after that single parse and before any other local work. A group command with no action of its own (`rk daemon`) prints its help exactly as it does without `--host`.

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
The candidate rows for a command MUST be the rows of `mcp.Table` whose `Path` equals the command path (root name removed). If none match, a row whose `Path` equals the parent path MUST match when its first positional input has an `Enum` containing the child command's name; the child name becomes the first positional. With no row, the result MUST be a usage error (exit 2, no request) that names the command and hints `rk mcp tools --host <h>`. For `serve` and the bare root the message SHOULD add that `--host` names another machine and the bind address is `RK_HOST` / `RK_PORT`. When two rows share a path, the dispatch MUST take the first row, in table order, that covers every flag the user set and whose inverted input validates; if no covering row validates it MUST report the first covering row's error; if no row covers it MUST name the flag no row exposes. The no-row error applies to commands that have an action; a group command with none prints its help (R1).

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
`internal/mcp` MUST provide the inverse of `BuildArgv`: given a row and a parsed invocation (the executed Cobra command, its positionals, and a stdin reader), it returns the tool input. Rules: a `Flag` input is set from a `Changed` flag by type (Boolean, Integer, String, StringArray via the flag's slice), and a String input on a repeatable flag takes exactly one element (two or more is a usage error); the k-th CLI positional goes to the k-th positional arg in row order, a StringArray positional takes the rest, an Integer positional is parsed, and surplus positionals are a usage error; a `Format` positional is parsed by running its template backwards (`{name}` captures, `[…]` optional), with integer inputs converted; a flag-shaped `Literal` consumes the flag of that name, an unconditional one MUST have been typed, and a `When` literal MUST have been typed exactly when its input is present; `--` needs nothing; the `-` literal's positional slot carries the row's `Stdin` input, as literal text or, when the token is `-`, read from stdin capped at 1 MiB. After the walk every flag the user set MUST have been consumed, except the root's own persistent flags; a leftover flag is a usage error naming it and the tool. Two refinements. For the `tab_web` row with `action=mv`, the positional after the address is the destination and MUST map to the integer input `to`, not to `target`, so an invalid destination fails local validation. A `Flag` input whose pflag declares `NoOptDefVal` (`code exec --tab`) MUST be refused over `--host` with a message saying the tool cannot carry that flag, because the remote argv builder emits the flag and its value as two tokens.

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
Over `--host`, a row with an optional input mapped to the `-L` flag MUST require `-L`; without it the result is a usage error and no request. Exceptions, held in one small function beside the inverse: `inventory`, and `board` with `action=show`. The server requirement MUST be checked before stdin is read.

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
Dispatch errors MUST follow the existing envelope boundary rule: with `--json` on the command the failure is one `ok:false` envelope on stdout (carrying `hint` and `reason` where present); otherwise the message and hint go to stderr. Transport errors MUST reuse `mcpClientError` (unreachable → operational, reason `unreachable`; deadline → reason `timeout`; non-MCP endpoint → operational; unknown tool → usage). A remote verb failure MUST surface as its own envelope and exit code. "Its own envelope" means the envelope as the tool returns it: the server's result mapping, which this change does not alter, drops a verdict-bearing verb's `result` when the verb fails (`code exec --all`), and the docs MUST say so. Output Cobra itself writes before a handler runs (a deprecated alias's warning) is outside this rule and behaves as without `--host`. A text tool's `exit 2` reply MUST map to a usage error (exit 2) with the message on stderr and nothing on stdout.

- **GIVEN** nothing listening at `<url>`
- **WHEN** `rk mux panes -L w --json --host <url>` runs
- **THEN** stdout is an `ok:false` envelope with `reason:"unreachable"` and the exit code is 1

- **GIVEN** a stub tool that prints an `ok:false` usage envelope
- **WHEN** a JSON verb runs over `--host`
- **THEN** the exit code is 2 and the error object is the stub's

#### R13: A tool call cannot be redirected to another machine
An `rk` process started by the MCP executor MUST refuse `--host` with a usage error and make no request, so a tool input shaped like a flag (`--host=http://…` as a positional or array value) cannot turn a machine into a relay to a third machine. The executor MUST mark its children through their environment with one named, internal marker (a process-to-child signal like `RK_RIFF_SUBPROC`, not a configuration key), and the dispatch MUST check that marker before resolving the host. This is the one edit this change makes to the server side of `internal/mcp`; `BuildArgv`, `ValidateArgs`, `MapResult` and the policy table stay untouched. The marker MUST NOT outlive the executor's direct child: the child reads it once at startup and removes it from its own environment, because a tmux server the child creates (`new_server`) copies its creator's environment into every pane, and a daemon it starts would hand it on the same way.

- **GIVEN** an `rk` child whose environment carries the executor's marker
- **WHEN** it is invoked as `rk code exec ls --host=http://other:6123 --json`
- **THEN** it exits 2 with a message that `--host` is not available inside an MCP tool call, and makes no request

- **GIVEN** the executor's `Run`
- **WHEN** it starts a child
- **THEN** the child's environment carries the marker

- **GIVEN** a process started with the marker in its environment
- **WHEN** it starts a process of its own
- **THEN** that process's environment does not carry the marker, and the first process still refuses `--host`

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

- [x] T003 Add `app/backend/internal/mcp/invert.go`: the `Invocation` type and the argv inverse per R5 (flag inputs by type, positionals by order, array rest, integer parse, literals, `When`, the stdin slot with the 1 MiB cap, leftover-flag refusal, root persistent flags ignored) <!-- R5 --> <!-- rework: tab_web mv destination maps to `to`; refuse a NoOptDefVal flag; `//exhaustive:enforce` on both ArgType switches -->
- [x] T004 Add the `Format` template inverse to `app/backend/internal/mcp/invert.go` (`{name}` capture, `[…]` optional, integer conversion, non-fitting token is a usage error) <!-- R5 -->
- [x] T005 Add row lookup and selection to `app/backend/internal/mcp/invert.go`: exact path, action-enum parent, flag coverage then validation across rows sharing a path, the call-only list with reasons (`gui_shot`, `riff`), and the server-required function with its `inventory` / `board show` exceptions <!-- R4 -->
- [x] T006 [P] Add `app/backend/internal/mcp/invert_test.go`: one case per inverse rule, the lookup rules, the call-only list, and the server-required function, on synthetic rows and a small Cobra tree <!-- R5 --> <!-- rework: cases for the mv destination, the NoOptDefVal refusal, and the server check not reading stdin -->
- [x] T007 Add `app/backend/cmd/rk/host_dispatch.go`: the dispatcher (resolve host with `resolveMCPHost`, match the row, refuse call-only and missing `-L`, validate with `mcp.ValidateArgs`, call through `mcpclient.Client`, write the envelope or the text, map errors per R8 to R10) <!-- R8 --> <!-- rework: check the server requirement before reading stdin; test the text-tool `exit 2` mapping -->
- [x] T008 Install the dispatch in `app/backend/cmd/rk/host_dispatch.go` and `root.go`: an idempotent tree walk that wraps `RunE`/`Run`, triggered so both `execute()` and a direct `rootCmd.Execute()` get it; exempt `mcp tools`, `mcp call`, both `agent hook` instances and the `tmux-guard` alias <!-- R1 --> <!-- rework: raw-argv commands never interpret `--host` (remove the argv scan); riff checks the flag right after its own parse -->

### Phase 3: Integration & Edge Cases

- [x] T009 Add the table-walk round-trip test over the real `mcp.Table` in `app/backend/cmd/rk/host_dispatch_test.go` (sample input per row, canonical duration forms, every row round-trips or is call-only, every call-only name is a real tool) <!-- R6 -->
- [x] T010 Add the end-to-end tests in `app/backend/cmd/rk/host_dispatch_test.go` against the real `mcp.Server.HTTPHandler` in `httptest` with a recording stub executable: the R1, R3, R4, R7, R8, R9, R10 and R11 scenarios, a request counter for every "no request" case, `--help` with `--host`, and `rk status --json --host` returning the stub's document <!-- R8 --> <!-- rework: reuse the capture helper from mcp_tools_test.go; add the text-tool exit 2, browse --help, mv destination and group-help cases -->
- [x] T011 Update tests that pin help output for the new global flag (`app/backend/cmd/rk/help_dump_test.go`, `TestMCPClientHelpDump`, any other pinned help) <!-- R1 -->

- [x] T017 Mark MCP executor children through their environment in `app/backend/internal/mcp/exec.go` (one named constant) and refuse `--host` in `app/backend/cmd/rk/host_dispatch.go` when the marker is set, before host resolution; tests in `app/backend/internal/mcp/exec_test.go` and `app/backend/cmd/rk/host_dispatch_test.go` <!-- R13 --> <!-- rework: the marker must be read once and removed from the child's own environment so tmux servers and daemons it creates do not inherit it -->

### Phase 4: Polish

- [x] T012 [P] Add the `--host` subsection to `docs/specs/mcp.md` § Client and update the `rk mcp tools|call` host wording <!-- R12 --> <!-- rework: document the raw-argv and group-command behaviour, the verdict-bearing result limit, the NoOptDefVal refusal and the MCP-child refusal -->
- [x] T013 [P] Name the root flag in `docs/specs/cli-layering.md` (root surface and the `mcp` bullet) <!-- R12 -->
- [x] T014 [P] Extend the capability line in `docs/site/skill.md`, add the section to `docs/site/skill/mux.md`, run `scripts/sync-skill.sh` <!-- R12 --> <!-- rework: label the daemon-free and 300-second bullets in mux.md as local defaults; re-sync -->
- [x] T015 [P] Add the global-flag entry and the `RK_HOST` sentence to `README.md` <!-- R11 -->
- [x] T016 Run the gates: `just lint`, `just test-backend`, `just build`; fix what they find <!-- R1 --> <!-- rework: re-run the gates after the rework -->

## Execution Order

- T003 and T004 block T005; T005 blocks T007; T001 blocks T002, T007 and T008
- T009 and T010 need T008
- T012 to T015 are independent of each other and of the tests
- T017 is independent of the other rework
- T016 runs last; do not edit source while `just test-backend` runs (8 to 10 minutes)

## Acceptance

### Functional Completeness

- [x] A-001 R1: `rootCmd` has a persistent `--host` flag; with it set a command's own `RunE` does not run and the invocation is dispatched; without it nothing changes — `hostRun` dispatches ordinary verbs when the root flag is set. `riff.go:253` checks it immediately after its single parse. The raw-command and group-help cases are covered by A-035.
- [x] A-002 R2: `rk mcp tools` and `rk mcp call` declare no local `--host` and read the root flag; the hook instances and the `tmux-guard` alias are exempt from dispatch — `installHostDispatch` exempts both MCP clients, both hook instances and the guard alias. The client tests and `TestHostDispatchLocalContracts` exercise these paths.
- [x] A-003 R3: The dispatch resolves `--host` with `resolveMCPHost`; URL, remote name, unknown name and empty value behave as specified — The shared resolver covers registered names, URLs, unknown names and explicitly empty values in mcp_client_test.go and host_dispatch_test.go.
- [x] A-004 R4: Row lookup implements exact path, action-enum parent, the no-row usage error with its hint, and coverage-then-validation selection — `TestInvocationRows` and `TestSelectInvocation` cover path, action and shared-row selection. The CLI tests check the discovery hint for `daemon status` and identical local and remote help for `daemon`.
- [x] A-005 R5: The inverse in `internal/mcp` implements every rule in R5 — The inverse tests cover typed flags, positionals, formatted addresses, literals and stdin. `TestInvertTabWebMove` checks the integer destination, and `TestInvertRefusesFlagWithOptionalValue` checks both forms of `--tab`.
- [x] A-006 R6: A named call-only list holds `gui_shot` and `riff` with reasons; a call-only tool is refused with the `rk mcp call` hint — `CallOnlyTools` lists both reasons. TestHostDispatchRefusesBeforeRequest covers both hints.
- [x] A-007 R7: `-L` is required for rows with an optional `-L` input, except `inventory` and `board show` — The server check at `invert.go:70` precedes the stdin read. `TestInvocationChecksServerBeforeReadingStdin` counts zero reads on a missing server. The dispatch tests exercise both exceptions.
- [x] A-008 R8: JSON rows require `--json` and print one envelope; text rows print text; the exit code mirrors the envelope — `TestHostDispatchOutput` verifies the JSON success and usage envelopes, verbatim text on success, and empty stdout with a stderr diagnostic on text usage failure.
- [x] A-009 R9: The input is validated with `mcp.ValidateArgs` before any request — `validatedInvocation` calls `ValidateArgs` before dispatch. The refusal test counts zero requests for an invalid timeout and for non-numeric and out-of-range move destinations.
- [x] A-010 R10: Dispatch errors follow the envelope boundary; transport errors reuse `mcpClientError` — `TestHostDispatchOutput` checks remote usage, text failures and transport errors. `docs/specs/mcp.md:537` documents partial-result loss in the server. The deprecated alias writes its warning before the handler on both paths, as R10 allows.
- [x] A-011 R11: `RK_HOST` / `RK_PORT` are not read for a `--host` call, and the flag help, the spec and the README each state the difference — Explicit host selection bypasses resolveOrigin. TestHostDispatchArgv points the local configuration at a closed endpoint.
- [x] A-012 R12: The spec subsection, the cli-layering lines, the skill bundle line, the `mux` topic section, the synced copies and the README entries exist and match the behaviour — The spec documents raw arguments, group help, optional flag values and failure output. The mux topic distinguishes local and remote waits. Both embedded skill files match their sources byte for byte. The previous flag ownership at `docs/memory/run-kit/mcp.md:143` remains for hydrate.

### Behavioral Correctness

- [x] A-013 R2: `rk mcp tools` and `rk mcp call` behave as before, with and without `--host` — The G3 client tests and TestMCPClientUsesLocalDaemonWithoutHost passed.
- [x] A-014 R1: `--help`, `--version`, a flag-parse error and an argument-count error behave the same with and without `--host` — `TestHostDispatchCobraBoundary` compares both streams and exit status for help, version, parse and argument errors. `TestHostDispatchLocalContracts` checks help from the raw browser opener.

### Scenario Coverage

- [x] A-015 R1: A test shows `--host` accepted before the subcommand, between path words and after the positionals — TestHostDispatchArgv covers leading, interleaved and trailing flag placements.
- [x] A-016 R4: Tests show `board pin` and `tab web rm` reaching the parent rows, `daemon status` refused, and `--answer` / `--key` selecting `answer` — TestHostDispatchArgv and TestHostDispatchRefusesBeforeRequest cover the action children, shared send path and unsupported daemon verb.
- [x] A-017 R5: Tests cover each inverse rule, including both `Format` shapes and the stdin slot as text, as `-`, absent and over the cap — The inverse tests check both address shapes, all stdin cases, `mv` destination typing, and refusal of bare and explicit optional `--tab` values.
- [x] A-018 R6: The table-walk test accounts for all rows of `mcp.Table` — TestHostArgvRoundTrip walks 34 real rows, with 32 samples and two call-only reasons.
- [x] A-019 R7: Tests show `mux panes` without `-L` refused and `inventory` / `board show` without `-L` going through — TestHostDispatchArgv and TestHostDispatchRefusesBeforeRequest exercise all three commands.
- [x] A-020 R8: Tests show the envelope for a JSON row, the refusal without `--json`, and text for `rk skill mux` — TestHostDispatchOutput checks both streams, and TestHostDispatchRefusesBeforeRequest checks the missing JSON flag.

### Edge Cases & Error Handling

- [x] A-021 R9: Every usage-class refusal in R9 is asserted to make zero requests — `TestHostDispatchRefusesBeforeRequest` checks zero requests on each refusal, including invalid and out-of-range destinations and an explicit `--tab` value.
- [x] A-022 R10: An unreachable endpoint exits 1 with `reason:"unreachable"`; a remote usage failure exits 2 with the remote's error object — TestHostDispatchOutput asserts the unreachable reason and compares the remote usage error’s code, message, reason and hint.
- [x] A-023 R5: Two `--key` flags, a surplus positional, a non-numeric integer positional and a `When` literal typed without its input are usage errors — The inverse tests reject repeated keys, surplus positionals and conditional flags without inputs. The dispatch test checks exit 2 and zero requests for a non-numeric move destination.
- [x] A-024 R3: An unknown host name lists the registered remotes; an empty `--host` is a usage error — TestHostDispatchRefusesBeforeRequest checks `build-1` in the unknown-name error and the explicitly empty host.

### Code Quality

- [x] A-025 Pattern consistency: New code follows the naming and structure of `cmd/rk` (family file naming, `usageError`, the output sink) and `internal/mcp` — The new command file uses the existing Cobra, sink and MCP error conventions.
- [x] A-026 No unnecessary duplication: `resolveMCPHost`, `mcpClientError`, `writeMCPError`, `lookupFlag`, `ValidateArgs`, `BuildArgv` and the envelope sink are reused, not copied — The dispatch calls the shared resolver, error mapping and output sink. The inverse uses lookupFlag and ValidateArgs, and the round-trip test uses BuildArgv.
- [x] A-027 No god functions: no new function exceeds 50 lines without a clear reason — The new production functions stay below the plan’s size threshold.
- [x] A-028 No magic values: the stdin cap and the root-flag name are named constants; the call-only list carries a reason per entry — hostFlagName, InvocationStdinLimit and the reasons in CallOnlyTools are present.
- [x] A-029 Comments state constraints, not narration, and cite no change IDs or PR numbers — The new code comments document parser, dispatch and table constraints.
- [x] A-030 Closed sets: any new closed set is a named type with constants; any new `switch` over a typed enum passes `exhaustive` — Both `ArgType` switches in `invert.go` carry `//exhaustive:enforce` and handle every current type. `just lint` reported zero issues.
- [x] A-031 Tests: every added behaviour has a test; `just lint`, `just test-backend` and `just build` pass — The regression cases include the executor marker, raw arguments, move validation, stdin ordering and text-tool usage failures. `just lint`, `just test-backend` and `just build` passed.

### Security

- [x] A-032 R9: The dispatch starts no subprocess on this machine; the endpoint comes only from a validated URL or the `rk remote` store; no auth or identity header is sent — The dispatch uses the existing resolver and HTTP client. `TestMCPToolChildRefusesHostBeforeResolution` verifies that a marked child refuses ordinary and explicit MCP host selection before remote lookup or any HTTP request.
- [x] A-033 R5: Stdin read for a message is capped at 1 MiB — readInvocationStdin uses LimitReader with a one-byte overflow check. TestInvertLiteralsAndStdin covers an oversized stream.

- [x] A-034 R13: A process carrying the executor's marker refuses `--host` with a usage error and makes no request; the executor sets the marker on every child — `TestExecutorMarksToolChild` observes the marker on the executor child. `TestMCPToolChildRefusesHostBeforeResolution` checks usage errors and zero requests for ordinary verbs and explicit MCP clients.
- [x] A-035 R1: `browse`, `mux guard` and the `tmux-guard` alias do not interpret `--host`; `browse --help --host <url>` prints help; `rk daemon --host <url>` prints the group help — `TestHostDispatchLocalContracts` checks exact argv for both guards and forwards browser help through an opener stub with zero requests. `TestHostDispatchCobraBoundary` compares both streams and exit status for `daemon` with and without a host.
- [x] A-036 R5: `tab web mv @3/web/2 nope` over `--host` is a usage error with no request, and a valid destination reaches the tool as `to` — `TestInvertTabWebMove` checks that `to` is numeric and `target` is absent. The dispatch tests check the valid remote argv and zero requests for a non-numeric or out-of-range destination.
- [x] A-037 R5: `code exec --tab` over `--host` is refused with a message naming the flag, and makes no request — `TestInvertRefusesFlagWithOptionalValue` covers `--tab` and `--tab=@3`. The dispatch test checks the diagnostic names the flag, exit 2 and zero requests.
- [x] A-038 R10: A text tool's `exit 2` reply exits 2 with the message on stderr and empty stdout — The `text usage` case of `TestHostDispatchOutput` checks exit 2, the remote diagnostic on stderr and empty stdout.
- [x] A-039 R13: The marker is removed from the child's own environment at startup; a process it starts does not carry it, and the refusal still holds in the child — The re-executed test process checks that its own environment and a subprocess lack the marker, then verifies that host selection in the marked process still fails before any request.

## Notes

- Check items as you review: `- [x]`
- All acceptance items must pass before `/fab-continue` (hydrate)
- If an item is not applicable, mark checked and prefix with **N/A**: `- [x] A-NNN **N/A**: {reason}`

## Deletion Candidates

- `app/backend/internal/mcp/invert.go:414` — The server check moved into the inverse at line 70. Only package-local code and tests call `MissingInvocationServer`, so the helper can be made private.

## Deferred Findings

- should-fix — `app/backend/internal/mcp/exec.go:120` — `BuildArgv` passes a value-taking flag and its value as separate tokens. With direct `rk mcp call code_exec`, an explicit `tab` value can be treated as a command argument. Ordinary `--host` dispatch now refuses this flag locally.
- should-fix — `app/backend/cmd/rk/snapshot.go:171` — The deprecated `snapshot list` alias writes its warning to stdout before the JSON document, both locally and over `--host`. Sending the warning to stderr would keep stdout machine-readable.
- scope — `app/backend/internal/mcp/result.go:210` — On failure, the server returns only the error object and drops per-editor results from `code exec --all`. Preserving partial results requires a change to the server response contract.
- scope — `app/backend/internal/mcp/exec.go:137` — The server passes positional inputs as bare argv tokens, so flag-shaped data can be interpreted as CLI options. R13 prevents host redirection. Preserving positional data for every row remains a separate server change.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Confident | The inverse and row lookup go in a new `internal/mcp/invert.go`, not in `exec.go` | The intake allows either; a separate file keeps `exec.go` about execution and the inverse testable beside it | S:60 R:90 A:85 D:70 |
| 2 | Confident | The dispatcher and the wrap installer share `cmd/rk/host_dispatch.go` | Family file naming in `cmd/rk`; one file per concern | S:60 R:90 A:85 D:75 |
| 3 | Confident | The wrap trigger is apply's choice among mechanisms that satisfy R1 (for example a Cobra initializer running a `sync.Once` walk) | The intake fixes the requirements and names the constraint that `root.go`'s `init()` is too early | S:50 R:85 A:80 D:60 |
| 4 | Confident | The end-to-end tests use a stub executable that records argv and stdin, extending G3's `serveMCPCommands` / `runMCPCmd` helpers | G3's tests already mount the real handler over the default table this way | S:65 R:90 A:85 D:75 |

4 assumptions (0 certain, 4 confident, 0 tentative).
