# Plan: An MCP client in rk (`rk mcp tools`, `rk mcp call`)

**Change**: 261205-f90x-rk-mcp-client
**Intake**: `intake.md`

## Requirements

`intake.md` § What Changes holds the full design (types, tables, exact messages). The requirements below are the checkable form of it. Where they are shorter than the intake, the intake's detail applies.

### mcpclient: transport

#### R1: Speak MCP through the SDK client, POST only
`app/backend/internal/mcpclient` MUST use the client in `github.com/modelcontextprotocol/go-sdk` (`mcpsdk.NewClient`, `StreamableClientTransport` with `DisableStandaloneSSE: true` and `MaxRetries: -1`, `Capabilities: &mcpsdk.ClientCapabilities{}`) and MUST NOT contain hand-written JSON-RPC. It MUST NOT set an `Origin` header. Each `ListTools` or `CallTool` opens a session, makes its request, and closes; nothing is held between calls.

- **GIVEN** a real `mcp.Server.HTTPHandler` mounted in `httptest` with the empty origin allowlist
- **WHEN** the client lists tools and calls one
- **THEN** every request the handler saw is a `POST`
- **AND** none carries an `Origin` or `Mcp-Session-Id` header

#### R2: List tools
`ListTools` MUST return the remote server's name and version and its tools sorted by name, each with `name`, `description`, `inputSchema` and `annotations`.

- **GIVEN** a server built from a three-row table
- **WHEN** `ListTools` runs
- **THEN** it returns those three tools in name order, each with a non-empty input schema, and the server name `run-kit`

#### R3: Call one tool
`CallTool(ctx, name, input)` MUST send `input` (a JSON object, or empty for `{}`) as the tool arguments and return `Result{Text, IsError, Omitted}`: the text content blocks joined with `"\n"`, the MCP `isError` flag, and the count of non-text blocks. A tool result with `isError:true` is a `Result`, not a Go error.

- **GIVEN** a tool whose stub prints `{"ok":true,"result":{"n":1}}`
- **WHEN** `CallTool` runs
- **THEN** `Result.Text` is `{"n":1}` and `IsError` is false

#### R4: Bounded time
The package MUST export `CallTimeout = mcp.ToolTimeoutCap + 5*time.Second`, `ListTimeout = 15*time.Second` and `ConnectTimeout = 5*time.Second`. `CallTool` and `ListTools` MUST apply their timeout themselves. The default HTTP client MUST bound the TCP connect with `ConnectTimeout`.

- **GIVEN** a handler that never answers and a client whose call timeout is shortened for the test
- **WHEN** `CallTool` runs
- **THEN** it returns within the timeout with a `*TimeoutError`

#### R5: Typed errors
Failures MUST be returned as one of: `*UnreachableError` (no HTTP response: dial, DNS, connect timeout), `*TimeoutError` (the method deadline passed after connecting), `*UnknownToolError` (`tools/call` answered JSON-RPC `-32602`, detected with `errors.As` on `*jsonrpc.Error`, never by matching text), `*ProtocolError` (anything else: HTTP 403/404/5xx, a non-MCP body). Each MUST unwrap to its cause and name the endpoint.

- **GIVEN** a port nothing listens on
- **WHEN** `ListTools` runs
- **THEN** the error is a `*UnreachableError`

- **GIVEN** a live server
- **WHEN** `CallTool` names a tool the table lacks
- **THEN** the error is a `*UnknownToolError` carrying the server's message

- **GIVEN** a handler that answers `200 text/html`
- **WHEN** `ListTools` runs
- **THEN** the error is a `*ProtocolError`

### mcpclient: result mapping

#### R6: Rebuild the `--json` envelope
`Result.Envelope()` MUST return `(ok bool, result json.RawMessage, errDoc *ErrorDoc)` by these rules, the inverse of `internal/mcp.MapResult`:

| Remote result | Envelope |
|---|---|
| not an error, text is a valid JSON document | `ok:true`, `result` = the document embedded as JSON |
| not an error, text is not JSON | `ok:true`, `result` = the text as a JSON string |
| error, text is a JSON object with a string `message` | `ok:false`, `error` = `{code, message, hint?, reason?}` from it; any `code` other than `usage` becomes `operational` |
| error, anything else | `ok:false`, `error` = `{code:"operational", message:<text>}` |

- **GIVEN** `Result{Text: "{\"a\":[1]}"}`
- **WHEN** `Envelope()` runs
- **THEN** `ok` is true and `result` is the JSON object `{"a":[1]}`, not a string

- **GIVEN** `Result{IsError: true, Text: "{\"code\":\"usage\",\"message\":\"bad target\",\"hint\":\"x\"}"}`
- **WHEN** `Envelope()` runs
- **THEN** `ok` is false and the error is `{code:"usage", message:"bad target", hint:"x"}`

- **GIVEN** `Result{IsError: true, Text: "exit 1: boom"}`
- **WHEN** `Envelope()` runs
- **THEN** the error is `{code:"operational", message:"exit 1: boom"}`

### CLI: command tree and addressing

#### R7: Two children of `mcp`; the bare verb unchanged
`rk mcp tools` and `rk mcp call` MUST be visible children of `mcpCmd`. Bare `rk mcp` MUST still run the stdio server with `Args: usageArgs(cobra.NoArgs)`. Both children wrap their `Args` in `usageArgs` and set `SilenceUsage`. Neither gets a policy row in `internal/mcp`. `rk mcp --help` still names `ssh <box> rk mcp` and now names the two client verbs.

- **GIVEN** the built command tree
- **WHEN** `rk help-dump` is generated
- **THEN** the `mcp` node has children `tools` and `call`
- **AND** `mcp.Resolve(rootCmd, mcp.Table)` still succeeds with the same 34 tool names

- **GIVEN** `rk mcp bogus`
- **WHEN** it runs
- **THEN** it exits 2

#### R8: Resolve `--host`
Both verbs take a local `--host <name|url>` flag, resolved by one function in `cmd/rk`:

- an `http://` or `https://` URL with a host is used as given; an empty or `/` path becomes `mcp.HTTPRoutePath`; any other URL is a usage error
- a bare name is looked up with `remote.Load(remotesPathFn())` and `File.Find`; the endpoint is `Remote.Origin()` + `mcp.HTTPRoutePath`
- an unknown name is a usage error listing the registered names (or saying none are registered) and showing the `http://<name>:6123` form
- omitted: `resolveOrigin(ctx)` + `mcp.HTTPRoutePath`

The resolver also returns what kind of host it resolved (remote name, URL, local) so the unreachable hint can differ.

A `--host` flag that is supplied with an empty value is a usage error; only an absent flag selects the local daemon. The example URL printed in the unknown-name message MUST itself be a value the resolver accepts (for a lookup key that cannot be an HTTP host, such as `user@box`, a generic example is used).

- **GIVEN** a remotes store holding `build-1` on local port 3101
- **WHEN** `--host build-1` is resolved
- **THEN** the endpoint is `http://127.0.0.1:3101/mcp`

- **GIVEN** `--host http://box:6123` and `--host https://box.ts.net/custom/mcp`
- **WHEN** resolved
- **THEN** the endpoints are `http://box:6123/mcp` and `https://box.ts.net/custom/mcp`

- **GIVEN** `--host nope` and a store holding `a` and `b`
- **WHEN** resolved
- **THEN** it is a usage error (exit 2) whose message names `a` and `b`

### CLI: `rk mcp tools`

#### R9: List the remote tools
`rk mcp tools [<tool>...] [--host h] [--json]` MUST print, by default, a `text/tabwriter` table `TOOL  INPUTS  DESCRIPTION`, one row per tool in name order: `INPUTS` is the schema's property names, required ones first in the schema's `required` order and marked `*`, then optional ones sorted by name, `-` when there are none; `DESCRIPTION` is the first line of the description cut to 72 characters with `…`. With `--json` it MUST print the envelope `{"ok":true,"result":{"endpoint","server":{"name","version"},"tools":[{"name","description","inputSchema","annotations"}]}}` with full descriptions. Positional tool names limit both forms to those tools; a name the remote lacks is a usage error listing the names it has.

- **GIVEN** a server over the real policy table
- **WHEN** `rk mcp tools --host <url> --json` runs
- **THEN** `result.tools` names exactly `server.Tools()` and every entry has a non-empty `inputSchema`

- **GIVEN** the same server
- **WHEN** `rk mcp tools capture --host <url>` runs
- **THEN** the table has the header and one row, whose `INPUTS` begins `target*`

- **GIVEN** the same server
- **WHEN** `rk mcp tools nope --host <url>` runs
- **THEN** it exits 2

### CLI: `rk mcp call`

#### R10: Tool input
`rk mcp call <tool>` takes exactly one positional. `--input` MUST be a JSON object; `--input -` reads it from stdin, at most 1 MiB; omitted means `{}`. Input that is not a JSON object, or is over the cap, is a usage error raised before any request.

- **GIVEN** `--input '[1]'`
- **WHEN** `rk mcp call status --host <url>` runs
- **THEN** it exits 2 and the server received no request

- **GIVEN** `--input -` with `{"server":"work"}` on stdin
- **WHEN** it runs
- **THEN** the tool is called with that object

#### R11: Output is always one envelope; exit code mirrors it
`rk mcp call` MUST write exactly one `--json` envelope document to stdout through the existing envelope encoder in `cmd/rk/output.go`, built from `Result.Envelope()`. It has no `--json` flag. Exit code: `ok:true` → 0; `error.code == "usage"` → 2; otherwise 1. When `Result.Omitted > 0` it MUST also write one stderr line: `note: <n> image block(s) not shown (rk mcp call prints text content only)`. Failures of the call itself after `RunE` entry (R12) are envelopes too.

- **GIVEN** a stub that prints `{"ok":true,"result":{"sessions":[]}}`
- **WHEN** `rk mcp call status --host <url>` runs
- **THEN** stdout is `{"ok":true,"result":{"sessions":[]}}` (as one indented document) and the exit code is 0

- **GIVEN** a stub that prints `{"ok":false,"error":{"code":"usage","message":"bad"}}` and exits 2
- **WHEN** the same call runs
- **THEN** stdout is the `ok:false` envelope with that error object and the exit code is 2

### CLI: failures

#### R12: Classified, actionable errors
Both verbs MUST map client errors as below. `rk mcp call` always reports them as an `ok:false` envelope on stdout; `rk mcp tools` does so under `--json` and otherwise prints the message and hint on stderr.

| Case | Class / exit | Message | Hint |
|---|---|---|---|
| unreachable, host was a remote name | operational / 1, reason `unreachable` | `mcp: no answer from <endpoint> (<cause>)` | `rk remote connect <name>` |
| unreachable, host was a URL | same | same | `check the address, and that rk serve is running there (rk url --mcp on that machine prints its endpoint)` |
| unreachable, host omitted | same | same | `is rk serve running? (rk daemon status)` |
| timeout | operational / 1, reason `timeout` | `mcp: <tool> on <endpoint> did not answer within <CallTimeout>` | none |
| protocol | operational / 1 | `mcp: <endpoint> did not answer as an MCP server: <err>` | `rk url --mcp on that machine prints its endpoint` |
| unknown tool | usage / 2 | the server's message | `rk mcp tools --host <h>` (no `--host` part when it was omitted) |

- **GIVEN** `--host http://127.0.0.1:<closed port>`
- **WHEN** `rk mcp call status` runs
- **THEN** stdout is an envelope with `error.code:"operational"`, `error.reason:"unreachable"` and the URL hint, and the exit code is 1

- **GIVEN** a live server
- **WHEN** `rk mcp call nope --host <url>` runs
- **THEN** the envelope has `error.code:"usage"` and the exit code is 2

### Documentation

#### R13: The spec, the bundle and the README describe the client
- `docs/specs/mcp.md` MUST gain a `## Client` section after `## Transports` (SDK client and why, POST only and no `Origin`, the two verbs, `--host` resolution, the envelope rebuild rules, exit codes, timeouts, the client verbs are never tools), one `## Roles` row for `rk` as a client, and a pointer from `### rk mcp (stdio)`.
- `docs/specs/cli-layering.md`'s `mcp` bullet MUST mention the two client verbs.
- `docs/site/skill.md` MUST gain one Capabilities line for `rk mcp tools|call --host`, with the embedded copy refreshed by `scripts/sync-skill.sh`, staying within the 150-line budget.
- `README.md`'s `rk mcp` row MUST mention the two verbs.

- **GIVEN** the edited bundle
- **WHEN** the backend tests run
- **THEN** `TestSkillEmbedMatchesCanonical` and the bundle line-budget test pass

### Non-Goals

- G1, G2 and G4 of the plan: no persistent root `--host`, no policy-row inversion, no human tables from remote results
- Any change under `app/backend/internal/mcp` (the server). Its argument-validation errors are labelled `usage` by a separate change already on `main`, so the client reports them as usage (exit 2) through the third mapping row
- Saving image content locally; `host:port` shorthand; auth; retries; a long-lived connection

### Design Decisions

#### SDK client over a hand-written JSON-RPC POST
**Decision**: `internal/mcpclient` wraps the go-sdk client with `DisableStandaloneSSE` and no retries.
**Why**: `docs/specs/mcp.md` Principle 9 keeps protocol code out of the repo; a scratch run showed the v1.7.0 client negotiates `2026-07-28` against a stateless server and uses POST only, with a built-in fallback to `initialize` for older servers.
**Rejected**: A minimal JSON-RPC client. One fewer round trip per call, but it reimplements version negotiation and breaks Principle 9.
*Introduced by*: 261205-f90x-rk-mcp-client

#### The client rebuilds the `--json` envelope
**Decision**: `rk mcp call` prints `{ok, result | error}` rebuilt from the MCP result, and its exit code mirrors it.
**Why**: The server strips the envelope (`MapResult`), so it cannot be passed through. Rebuilding it gives the verb the same output contract as every `--json` verb and is what `--host` on ordinary verbs (G4) needs.
**Rejected**: Printing the MCP `CallToolResult` JSON (a second output shape, JSON inside a string); printing the text block raw (no `ok`, shape varies by tool).
*Introduced by*: 261205-f90x-rk-mcp-client

#### Host resolution stays in `cmd/rk`
**Decision**: `internal/mcpclient` takes a resolved endpoint URL; the name-or-URL resolver lives beside the verbs.
**Why**: The resolver needs the `remotesPathFn` test seam and `resolveOrigin`, both in `cmd/rk`; keeping the package free of them lets G4 and later host sources reuse it.
**Rejected**: Resolving inside the package, which would pull the remote store and tmux origin lookup into a transport package.
*Introduced by*: 261205-f90x-rk-mcp-client

## Tasks

### Phase 1: Setup

- [x] T001 Create `app/backend/internal/mcpclient/client.go` with the package doc, the three timeout constants, and the `Client`, `Listing`, `ServerInfo`, `Tool` and `Result` types <!-- R4 -->

### Phase 2: Core Implementation

- [x] T002 Implement `Client.ListTools` and `Client.CallTool` in `app/backend/internal/mcpclient/client.go` over the SDK client (one session per call, default HTTP client with the connect timeout, no `Origin`) <!-- R1 R2 R3 R4 --> <!-- rework: listing must not crash on a null tool entry (return ProtocolError), and must stop on its deadline and on a repeated page cursor -->
- [x] T003 Add `app/backend/internal/mcpclient/errors.go` with `UnreachableError`, `TimeoutError`, `UnknownToolError`, `ProtocolError` and the classifier the two methods use <!-- R5 --> <!-- rework: classify the failing request by itself: a refused dial after an earlier answered request is UnreachableError, not ProtocolError -->
- [x] T004 [P] Add `app/backend/internal/mcpclient/envelope.go` with `ErrorDoc` and `Result.Envelope()`, and `envelope_test.go` covering every mapping row plus `null` and nested documents <!-- R6 -->
- [x] T005 Add `app/backend/internal/mcpclient/client_test.go`: round trip against `mcp.New(...).HTTPHandler(mcp.NewOriginPolicy(nil), …)` in `httptest` with a small table and a stub executable; the POST-only / no-`Origin` / no-session recorder; the four error classes; the timeout <!-- R1 R2 R3 R4 R5 --> <!-- rework: add tests for a null tool entry, a repeated cursor past the deadline, an unreachable second request, and a multi-text-block result (join order and separator) -->
- [x] T006 Add `app/backend/cmd/rk/mcp_client.go`: the `--host` resolver (URL, remote name, local default, host kind), the shared mapping from client errors to message / hint / reason / exit class, and `mcp_client_test.go` for the resolver <!-- R8 R12 --> <!-- rework: an explicit empty --host is a usage error, not the local default; the example URL in the unknown-host message must itself be accepted by the resolver -->
- [x] T007 Add `app/backend/cmd/rk/mcp_tools.go`: the `tools` verb (table, `--json`, name filter) <!-- R9 -->
- [x] T008 Add `app/backend/cmd/rk/mcp_call.go`: the `call` verb (`--input`, stdin, envelope output, exit codes, the image note) <!-- R10 R11 --> <!-- rework: trim only JSON whitespace from --input so form feed, NBSP and similar are rejected before any request -->
- [x] T009 Register both children in `app/backend/cmd/rk/mcp.go` and update `mcpCmd`'s `Short`/`Long` <!-- R7 -->

### Phase 3: Integration & Edge Cases

- [x] T010 Add `app/backend/cmd/rk/mcp_tools_test.go` and `mcp_call_test.go`: the verbs driven through Cobra against a server over the real `mcp.Table` and `rootCmd` with a stub executable; tool names equal `server.Tools()`; filter; ok and `ok:false` round trips with exit codes; `--input` forms; unreachable and unknown-tool envelopes; help-dump shows the two children <!-- R7 R9 R10 R11 R12 --> <!-- rework: cover explicit empty --host on both verbs, non-JSON-whitespace --input, the unreachable-after-discovery envelope, and assert the full example URL -->

### Phase 4: Polish

- [x] T011 [P] Add the `## Client` section, the `## Roles` row and the stdio pointer to `docs/specs/mcp.md`; update the `mcp` bullet in `docs/specs/cli-layering.md` <!-- R13 -->
- [x] T012 [P] Add the Capabilities line to `docs/site/skill.md`, run `scripts/sync-skill.sh`, and update the `rk mcp` row in `README.md` <!-- R13 -->
- [x] T014 Make the unknown-host example URL always resolver-valid in `app/backend/cmd/rk/mcp_client.go` (`mcpExampleURL`), with a test in `mcp_client_test.go` that feeds each printed example back through `resolveMCPHost` <!-- R8 -->
- [x] T013 Run `just lint`, `just test-backend` and `just build` from the repo root and fix what they report (do not edit source while `just test-backend` runs; it takes 8–10 minutes on this machine) <!-- R1 R7 R13 --> <!-- rework: re-run the gates after the rework -->

## Execution Order

- T002 and T003 are written together (the methods return the typed errors); T005 needs both
- T006 blocks T007 and T008; T009 needs T007 and T008
- T010 needs T009
- T013 is last

## Acceptance

### Functional Completeness

- [x] A-001 R1: `internal/mcpclient` uses the SDK client with `DisableStandaloneSSE` and no retries, sets no `Origin`, holds no state between calls, and contains no hand-written JSON-RPC
- [x] A-002 R2: `ListTools` returns the server name and version and the tools sorted by name with schema and annotations
- [x] A-003 R3: `CallTool` returns text, the error flag and the count of non-text blocks; a tool error is a result, not a Go error
- [x] A-004 R4: The three timeout constants exist with the stated values, derived from `mcp.ToolTimeoutCap`, and both methods bound themselves
  `listToolPages` checks the context before fetching and after processing each page. `TestClientToolPages` covers a cursor cycle, and `TestListToolPagesStopsBetweenPages` verifies cancellation.
- [x] A-005 R5: The four error types exist, unwrap to their cause, and unknown-tool detection uses the typed JSON-RPC error
- [x] A-006 R6: `Result.Envelope()` implements the four mapping rows
- [x] A-007 R7: `rk mcp tools` and `rk mcp call` are visible children of `mcp`; bare `rk mcp` is unchanged; no policy row was added
- [x] A-008 R8: `--host` resolves a URL, a remote name and the local default as specified, and rejects an unknown name as usage
  Both verbs pass Cobra’s `Changed("host")` flag to `resolveMCPHost`. Only omission selects the local daemon. `TestResolveMCPHost` verifies URL, remote, and local resolution.
- [x] A-009 R9: `rk mcp tools` prints the table, the `--json` envelope and honours the name filter
- [x] A-010 R10: `rk mcp call` accepts `--input` as an object, from stdin with the cap, and defaults to `{}`
  `readMCPInput` trims only the four JSON whitespace characters. `TestMCPCallRejectsInputBeforeRequest` checks form feed and nonbreaking space through the CLI and asserts zero requests.
- [x] A-011 R11: `rk mcp call` prints exactly one envelope through the existing encoder and exits 0 / 1 / 2 by the rule
- [x] A-012 R12: Each failure case carries the stated class, reason, message and hint on both verbs
  `validateToolEntries` rejects null tools before SDK filtering. `TestClientToolPages` verifies the protocol error. `TestMCPUnreachableAfterDiscovery` verifies that both verbs retain the unreachable reason, URL hint, and exit 1 after a later refused dial.
- [x] A-013 R13: The spec section, the cli-layering bullet, the skill bundle line (synced) and the README row are present and match the shipped behaviour
  The client spec documents the empty-host, JSON whitespace, null-tool, and cursor-cycle behavior. The CLI layering spec and README describe both verbs, and the embedded skill matches the 122-line canonical bundle.

### Scenario Coverage

- [x] A-014 R1: A test asserts POST only, no `Origin`, no `Mcp-Session-Id`, against the real `HTTPHandler` with the empty origin allowlist
- [x] A-015 R9: A test lists tools through the Cobra verb against the real `mcp.Table` and compares the names with `server.Tools()`
- [x] A-016 R11: Tests cover an `ok:true` and an `ok:false` usage round trip through `rk mcp call` with their exit codes
- [x] A-017 R8: Tests cover the remote-name, URL (with and without a path), omitted and unknown-name cases

### Edge Cases & Error Handling

- [x] A-029 R8: An explicit empty `--host` exits 2 on both verbs with no request made, and every example URL the unknown-host message prints is accepted by the resolver
  `TestMCPExplicitEmptyHost` checks exit 2 and zero requests for both verbs. `TestMCPUnknownHostExamples` compares the full printed URL and feeds it back through the resolver, including the host:port and SSH-target cases.
- [x] A-018 R5: Unreachable, timeout, protocol and unknown-tool each have a test at the package level
- [x] A-019 R10: A non-object `--input` exits 2 and a test shows no request reached the server
- [x] A-020 R11: A result with a non-text block produces the stderr note and still prints the envelope
- [x] A-021 R12: An unreachable endpoint through `rk mcp call` yields `reason:"unreachable"`, the hint for its host kind, and exit 1

### Code Quality

- [x] A-022 Pattern consistency: The new verbs follow the `cmd/rk` family idioms (`usageArgs`, `SilenceUsage`, `newSink`, package-level seams for tests, the envelope helpers) and the new package follows `internal/` conventions
- [x] A-023 No unnecessary duplication: The envelope is written through `output.go`'s encoder; `mcp.ToolTimeoutCap`, `mcp.HTTPRoutePath`, `remote.File.Find` and `resolveOrigin` are reused, not copied
- [x] A-024 Named constants: Timeouts, the stdin cap and the description width are named constants, not literals
- [x] A-025 Focused functions: No new function exceeds about 50 lines without a clear reason
- [x] A-026 Comments state constraints: New comments explain invariants and cross-file contracts; none narrates the next line or cites a change ID or PR number
- [x] A-027 Tests included: Every new behaviour has a test, and `just lint`, `just test-backend` and `just build` pass
  `TestClientJoinsTextBlocks` verifies three text blocks in order with newline separators and counts an intervening image as omitted. `GOFLAGS=-p=2 just test-backend` and `just lint` passed in re-review. The apply worker recorded a successful `just build` on this source snapshot. The re-review build and retry stopped in Vite because the shared filesystem was full (ENOSPC).

### Security

- [x] A-028 R8: The endpoint is built only from a validated http(s) URL, the validated remotes store, or `resolveOrigin`; the client starts no subprocess and sends no credentials

## Notes

- Check items as you review: `- [x]`
- All acceptance items must pass before `/fab-continue` (hydrate)
- If an item is not applicable, mark checked and prefix with **N/A**: `- [x] A-NNN **N/A**: {reason}`

## Deletion Candidates

- None — this change adds new functionality without making existing code redundant.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Confident | The `Tool.Annotations` and `Tool.InputSchema` fields are carried as raw JSON | Keeps the `--json` listing identical to what the server sent without mirroring SDK types | S:55 R:85 A:80 D:70 |
| 2 | Confident | The listing's `result` carries `endpoint` and `server {name, version}` beside `tools` | Says which machine answered and its rk version; additive fields | S:45 R:85 A:75 D:65 |
| 3 | Confident | The description column is cut at 72 characters; the stdin cap is 1 MiB | Intake gives both values | S:70 R:90 A:80 D:75 |
| 4 | Confident | Tests shorten the call timeout through an unexported field or test seam rather than waiting 50 s | Standard practice in this codebase's seam-based tests | S:50 R:90 A:85 D:75 |

4 assumptions (0 certain, 4 confident, 0 tentative).
