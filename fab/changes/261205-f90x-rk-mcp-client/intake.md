# Intake: An MCP client in rk (`rk mcp tools`, `rk mcp call`)

**Change**: 261205-f90x-rk-mcp-client
**Created**: 2026-12-05

## Origin

One-shot `/fab-new` invocation, no prior discussion in the session:

> Execute step G3 (an MCP client in rk) of the plan at fab/plans/sahil/26-12-05-conductor-groundwork.md (repo-relative; on main since e731288a). Read the whole plan first: 'Decisions already taken' binds you and is not reopened at intake. The step's 'Proposed design' is a proposal: at intake, confirm or change it, and record in the intake how each 'Settle at intake' point was settled and why. The companion file fab/plans/sahil/26-12-05-conductor.md is a design record for context only, not a plan to execute. Then implement only the G3 section.

The plan is `fab/plans/sahil/26-12-05-conductor-groundwork.md`. It has four steps (G1 one-shot timer, G2 plan-complete reporting, G3 MCP client, G4 `--host` on ordinary verbs). **This change is G3 only.** G4 builds on it later and is out of scope here.

The user delegated the intake decisions: the plan's proposed design was checked against the code on this branch (main at e731288a) and each point below is marked confirmed or changed, with the reason. No question was put to the user.

### Decisions the plan already took (binding, not reopened)

| Decision | Choice |
|---|---|
| Wire between machines | MCP over HTTP, not SSH |
| Auth | None. Fenced by the tailnet. This change adds no auth and no header carrying identity |
| Who holds the MCP connection | `rk`, not the agent harness. The agent runs `rk`; `rk` speaks MCP |
| Events, not polling | Not touched by G3 |

## Why

`rk` is only an MCP **server** today: `rk mcp` serves the policy table over stdio and the daemon serves the same table at `/mcp` (`app/backend/internal/mcp`). Nothing in `rk` can call another machine's `/mcp`. The Conductor design (`fab/plans/sahil/26-12-05-conductor.md`, context only) has an agent on one machine asking another machine for its inventory, starting an operator there, and handing it work. The plan fixed that the agent does this by running `rk`, because an agent harness's MCP configuration is static and per harness while the set of machines is not.

Without this change an agent that wants to reach another machine has two bad options: an SSH shell (unbounded, and the plan rejected it) or hand-written `curl` JSON-RPC against `/mcp` (protocol code in prompts, no timeout or exit-code contract).

The client is useful without a Conductor: `rk mcp tools` shows exactly what a machine exposes, and `rk mcp call` is a scriptable way to run one allowlisted verb on a machine you can reach over HTTP but have no shell on. It adds no exposure: it reaches only what the remote allowlist already serves to any MCP client on the tailnet.

## What Changes

### 1. New package `app/backend/internal/mcpclient`

A small client for one remote `/mcp` endpoint: list tools, call one tool. It is pure transport plus result mapping. It knows nothing about the `rk remote` store, tmux, or Cobra, so G4 can reuse it unchanged.

**It uses the SDK's own client, not hand-written JSON-RPC.** (Plan point "check at intake whether the SDK has a client that works this way": checked, it does.)

- `docs/specs/mcp.md` Principle 9 says the wire protocol comes from `github.com/modelcontextprotocol/go-sdk` and "HexoKit writes no protocol code". A hand-rolled POST client would break that rule for no gain.
- Verified at intake with a scratch program against an SDK server built with the same options as `HTTPHandler` (`Stateless: true`, `DisableLocalhostProtection: true`), SDK v1.7.0 as pinned in `app/backend/go.mod`:
  - `Client.Connect` sends `server/discover` as a POST and negotiates protocol `2026-07-28`. Under that version the SDK never opens the standalone GET stream.
  - The whole exchange (connect, `tools/list`, two `tools/call`, close) was five POSTs. No GET, no DELETE, no `Mcp-Session-Id`, no `Origin` header.
  - A tool result with `isError:true` comes back as a result, not a Go error.
  - An unknown tool name comes back as a Go error wrapping `*jsonrpc.Error` with code `-32602` (`jsonrpc.CodeInvalidParams`) and message `unknown tool "<name>"`.
  - An unreachable address fails with an error that unwraps to `*url.Error` / `net.Error`.
- Against an older server that only speaks the `initialize` handshake the SDK falls back by itself. The transport sets `DisableStandaloneSSE: true` so the client never needs the GET stream on that path either, and `MaxRetries: -1` so a failed request is reported once instead of retried.

Proposed shape (names may be adjusted at apply; the behaviour is the contract):

```go
package mcpclient

// Timeouts. CallTimeout sits just above the server's cap so the server's own
// timeout result arrives before the client gives up.
const (
    CallTimeout    = mcp.ToolTimeoutCap + 5*time.Second // 50 s
    ListTimeout    = 15 * time.Second
    ConnectTimeout = 5 * time.Second // TCP dial, so a host that is down fails fast
)

type Client struct {
    Endpoint   string       // full URL of the remote /mcp
    Version    string       // rk's version, sent as clientInfo
    HTTPClient *http.Client // nil = default (DefaultTransport clone with ConnectTimeout on the dialer)
}

type Listing struct {
    Server ServerInfo // name + version from the remote's discover/initialize result
    Tools  []Tool     // sorted by name
}
type Tool struct {
    Name        string          `json:"name"`
    Description string          `json:"description"`
    InputSchema json.RawMessage `json:"inputSchema"`
    Annotations json.RawMessage `json:"annotations,omitempty"`
}
type Result struct {
    Text    string // the text content blocks, joined with "\n" (in practice there is one)
    IsError bool
    Omitted int    // number of non-text content blocks (images) not carried in Text
}

func (c *Client) ListTools(ctx context.Context) (Listing, error)
func (c *Client) CallTool(ctx context.Context, name string, input json.RawMessage) (Result, error)
```

- Each method opens a session, does its one request, and closes. Nothing is held between calls (Constitution II).
- The client advertises no capabilities (`Capabilities: &mcpsdk.ClientCapabilities{}`; the SDK's default advertises `roots`, which this client does not implement).
- **No `Origin` header is ever set.** The server's origin guard (`internal/mcp/http.go` `originGuard`) applies only when one is sent, and a non-browser client has none. A test pins this.
- `CallTool` and `ListTools` apply `CallTimeout` / `ListTimeout` themselves with `context.WithTimeout`, so every caller is bounded.
- The package imports `rk/internal/mcp` for `ToolTimeoutCap` and `HTTPRoutePath`, so the two sides cannot drift.

**Typed errors**, so the CLI can classify without matching strings:

| Error | When | CLI class |
|---|---|---|
| `*UnreachableError{Endpoint, Err}` | dial failure, DNS failure, connect timeout (the chain holds a `*url.Error` or `net.Error` and no HTTP response was received) | operational, reason `unreachable` |
| `*TimeoutError{Endpoint, Tool, After}` | the method's own deadline passed after the connection was made | operational, reason `timeout` |
| `*UnknownToolError{Tool, Message}` | `tools/call` answered JSON-RPC `-32602` | usage |
| any other error, wrapped as `*ProtocolError{Endpoint, Err}` | HTTP 403/404/5xx, a non-MCP content type (an SPA page, a proxy error page) | operational |

**The result-to-envelope mapping lives here too**, as a pure function, because it is the exact inverse of `internal/mcp.MapResult` and G4 needs the same one:

```go
type ErrorDoc struct {
    Code    string `json:"code"`              // "usage" | "operational"
    Message string `json:"message"`
    Hint    string `json:"hint,omitempty"`
    Reason  string `json:"reason,omitempty"`
}
// Envelope returns the three parts of the rk --json envelope for this result.
func (r Result) Envelope() (ok bool, result json.RawMessage, errDoc *ErrorDoc)
```

Rules:

| Remote result | Envelope |
|---|---|
| `isError:false`, text is a valid JSON document | `ok:true`, `result` = that document, embedded as JSON (not as a string) |
| `isError:false`, text is not JSON (the `result: text` tools: `skill_topic`, `snapshot_show`, `snapshot_restore`) | `ok:true`, `result` = the text as a JSON string |
| `isError:true`, text is a JSON object with a string `message` | `ok:false`, `error` = `{code, message, hint?, reason?}` copied from it. `code` other than `usage` becomes `operational` |
| `isError:true`, anything else (for example `exit 1: <stderr>`) | `ok:false`, `error` = `{code:"operational", message:<the text>}` |

Why rebuild the envelope at all: the server strips it. `MapResult` returns only `result` (re-serialised) on success and only the `error` object on failure, with `ok` moved into MCP's `isError`. The plan's wording "the tool's result envelope on stdout, unchanged" assumed the envelope survives the wire; it does not. Rebuilding it gives `rk mcp call` the same output contract as every `--json` verb (`docs/specs/mcp.md` § Envelope), and gives G4 what it needs for `rk mux panes --json --host X` to print the same shape as the local command.

### 2. Two verbs under `rk mcp`

**Settle-at-intake point: where `call` and `tools` sit in the command tree. Settled: as children of `mcp`, as the plan proposed. Bare `rk mcp` stays the stdio server, unchanged.**

Checked against `shll standards` (Constitution § Toolkit Standards):

- A parent that runs by itself and also has children is already a pattern here: bare `rk operator` starts an operator and `rk operator request|track|…` are its members; bare `rk skill` prints the bundle and `rk skill <topic>` prints a page. `rk mcp` + `rk mcp tools|call` reads the same way.
- Principle 5 (a command's name says whether it reads or writes): `tools` is a read. `call` runs a remote tool that may change things; its help says so and points at each tool's annotations in `rk mcp tools --json`.
- Principle 3 (help-dump): both verbs are visible Cobra commands and appear in `rk help-dump` with no extra work.
- The alternatives were rejected: `rk remote call` (the `remote` family is the SSH tunnel lifecycle, and its store is only one of the ways to name a host), and a new root verb (two MCP roots for one protocol).
- Existing connector configs are safe: `ssh <box> rk mcp` passes no arguments, so it still reaches the server. `rk mcp <anything else>` is a usage error (exit 2), as today.
- Neither verb gets an MCP policy row. `internal/mcp/policy.go` `neverTools` already lists the prefix `mcp`, so the drift guard would reject a row anyway. A machine cannot be used as a relay to a third machine.

```
rk mcp tools [<tool>...] [--host <name|url>] [--json]
rk mcp call <tool> [--host <name|url>] [--input '<json>' | --input -]
```

#### `--host` (a local flag on both verbs)

- **A URL** (`http://…` or `https://…`) is used as given. If its path is empty or `/`, `/mcp` (`mcp.HTTPRoutePath`) is appended, so both `http://build-1:6123` and the output of `rk url --mcp` on that machine work. A URL that is not http/https or has no host is a usage error.
- **A bare name** is looked up in the `rk remote` store (`remote.Load(remotesPathFn())`, then `File.Find`, then `Remote.Origin()` + `/mcp`). That origin is the remote's local tunnel port, so an SSH-only host is reached through its existing tunnel. This is the same rule G4 proposes, so G4 can reuse the resolver as is.
- **An unknown name** is a usage error (exit 2) that lists the registered remote names and says a full URL also works. `host:port` without a scheme is treated as a name and gets the same error; the message shows the `http://host:port` form.
- **Omitted**: the local daemon, `resolveOrigin(ctx)` + `/mcp`. This is a small addition to the plan (its examples always pass `--host`). It makes "no `--host` means this machine" hold for these verbs the way G4 defines it for every verb, and it lets you see what your own machine exposes.
- The resolver is one function in `cmd/rk` (it needs the `remotesPathFn` seam and `resolveOrigin`); `internal/mcpclient` takes only the resolved endpoint.

Note for G4, found while checking: `rk code exec` already has a local `--host` flag with a different meaning (a code-server host). A persistent root `--host` will collide with it. Not this change's problem, since the flag here is local to `mcp tools` and `mcp call`.

#### `rk mcp tools`

Human output (default), one row per tool, sorted by name, through `text/tabwriter` like `rk remote list`:

```
TOOL       INPUTS                 DESCRIPTION
capture    target* server lines   Capture a pane's visible text
inventory  agents_only limit …    …
```

- `INPUTS`: the schema's property names; required ones first, in the schema's `required` order, each marked `*`; then the optional ones sorted by name. `-` when a tool takes none.
- `DESCRIPTION`: the first line of the tool description, cut to 72 characters with `…`.
- `--json`: the envelope `{"ok":true,"result":{"endpoint":"<url>","server":{"name":"run-kit","version":"v…"},"tools":[{"name","description","inputSchema","annotations"}…]}}` with full descriptions and schemas.
- `<tool>...` (optional) limits both forms to the named tools. A name the remote does not have is a usage error listing the names it does have. Reason: the full `--json` listing is 34 schemas with long descriptions; an agent that needs one schema should be able to ask for one (Principle 9, bounded output).

#### `rk mcp call`

- `<tool>` is required (exactly one positional).
- `--input` is a JSON **object**, the tool's arguments. `--input -` reads it from stdin (capped at 1 MiB; larger is a usage error). Omitted means `{}`. Anything that is not a JSON object is a usage error, checked before any request is made.
- **stdout is always exactly one `--json` envelope document**, written through the existing sink helper in `cmd/rk/output.go` (`writeEnvelope` and friends; no hand-formatted JSON). There is no `--json` flag on `call`: its output has one form. This changes one detail of how the output is produced, not what the plan asked for (see § 1 on why the envelope is rebuilt).
- **Exit code mirrors the envelope**, the same rule `docs/specs/mcp.md` § Envelope sets for every verb: `ok:true` → 0; `error.code == "usage"` → 2; otherwise 1. So a remote verb that failed with a usage error makes `rk mcp call` exit 2, and the printed document and the exit code never disagree.
- Failures of the call itself are envelopes too (they happen after `RunE` entry): unreachable host, timeout, protocol error, unknown tool, bad `--input`, unknown host name. Flag-parse and arg-count failures stay as Cobra's stderr error with exit 2 and no stdout document, per the existing envelope boundary rule in `output.go`.
- If the result carried non-text content blocks (only `gui_shot` returns one, a PNG), `result` is built from the text block and one note goes to stderr: `note: 1 image block not shown (rk mcp call prints text content only)`. Saving the image locally is a follow-up, not part of this change. The help text states the limit.

#### Error messages (the contract; tests pin the key parts)

| Case | Class / exit | Message | Hint |
|---|---|---|---|
| Named remote, connection refused | operational / 1, reason `unreachable` | `mcp: no answer from <endpoint> (<cause>)` | `rk remote connect <name>` |
| URL, or local default, unreachable | operational / 1, reason `unreachable` | same | URL: `check the address, and that rk serve is running there (rk url --mcp on that machine prints its endpoint)`. Local: `is rk serve running? (rk daemon status)` |
| Deadline passed | operational / 1, reason `timeout` | `mcp: <tool> on <endpoint> did not answer within 50s` | — |
| Not an MCP endpoint | operational / 1 | `mcp: <endpoint> did not answer as an MCP server: <err>` | `rk url --mcp on that machine prints its endpoint` |
| Unknown tool | usage / 2 | the server's message, `unknown tool "<name>"` | `rk mcp tools --host <h>` (without `--host` when it was omitted) |
| Unknown host name | usage / 2 | `mcp: unknown host "<name>" — registered remotes: a, b; or pass a full URL such as http://<name>:6123` (or `no remotes are registered` when the store is empty) | `rk remote list` |

`rk mcp tools` uses the same classes. Without `--json` the message and hint go to stderr; with `--json` the failure envelope carries `hint` and `reason` (the `sink.JSONError` path that `operator request` already uses).

#### Cobra wiring details the implementer must follow

- Both children wrap their `Args` with `usageArgs(...)` at declaration; the root's wrap loop covers direct children of root only (`cmd/rk/root.go`).
- `SilenceUsage: true` on both, as on `mcpCmd`.
- `mcpCmd` keeps `Args: usageArgs(cobra.NoArgs)` and `RunE: runMCP`. Its `Short`/`Long` gain one sentence naming the two client verbs; `TestMCPHelpNamesConnectorCommand` must still pass (the text `ssh <box> rk mcp` stays).
- Flag variables are package globals in this codebase and persist between `Execute` calls in tests; follow the reset idiom the existing `cmd/rk` tests use (see `board_test.go`).
- New files, following the family naming: `cmd/rk/mcp_client.go` (host resolver + shared helpers), `cmd/rk/mcp_tools.go`, `cmd/rk/mcp_call.go`, each with a `_test.go`.

### 3. Tests

Plan: "Round-trip against the real `mcp.Server.HTTPHandler` inside `httptest`, so the client is tested against the real policy table with no network." Split by where the pieces can be imported:

- **`internal/mcpclient/*_test.go`** (unit, small synthetic table built from the exported `mcp.Row`/`mcp.Arg` types, a stub executable from `testutil.WriteStub`, `mcp.New(...).HTTPHandler(mcp.NewOriginPolicy(nil), logger)` in `httptest`):
  - `ListTools` returns the table's tools with schemas; `CallTool` round-trips a JSON tool, a text tool, a failing tool (`ok:false` envelope from the stub), and a tool call rejected by `ValidateArgs`.
  - A recording wrapper around the handler asserts every request was a `POST`, none carried `Origin`, and none carried `Mcp-Session-Id`. The origin policy is the empty allowlist, the strictest setting.
  - Unknown tool → `*UnknownToolError`. A closed port → `*UnreachableError`. A handler that answers HTML → `*ProtocolError`. A handler that hangs past a shortened deadline → `*TimeoutError`.
  - `Result.Envelope()` table test: each row of the mapping table above, plus `null` and nested documents.
- **`cmd/rk/mcp_*_test.go`** (the real policy table): `mcp.New(mcp.Config{Root: rootCmd, Exe: <stub>, …})` with the default `mcp.Table`, mounted in `httptest`, driven through the Cobra verbs with `--host <httptest URL>`:
  - `rk mcp tools --json` lists exactly `server.Tools()` (the 34 names) with a non-empty `inputSchema` each; the human table has one row per tool; the name filter narrows both and rejects an unknown name with exit 2.
  - `rk mcp call status` prints `{"ok":true,"result":…}` from the stub's output and exits 0; a stub that emits an `ok:false` usage envelope yields exit 2 with the same error object; `--input -` reads stdin; a non-object `--input` is exit 2 with no request made.
  - Host resolution: a name from a temp remotes store (the `remotesPathFn` seam) resolves to its tunnel origin; an unknown name is exit 2 and lists the registered names; a URL with and without a path; omitted `--host` resolves through `resolveOrigin`.
  - An unreachable endpoint is exit 1 with `reason:"unreachable"` and the hint.

Run them with `just test-backend` (the only backend test recipe; allow 8–10 minutes on this shared machine and do not edit source while it runs), then `just lint` and `just build`. The frontend is untouched, so the frontend type-check and e2e gates do not apply.

### 4. Documentation that ships with the verbs

The plan's G3 section lists no surfaces, but the constitution requires a CLI-surface change to be checked against the toolkit standards, and the spec currently says `rk` is only a server. Minimum set:

- **`docs/specs/mcp.md`**: a new `## Client` section after `## Transports` (the SDK client and why, POST-only and no `Origin`, the two verbs, `--host` resolution, the envelope rebuild and its four rules, exit codes, the timeouts, that the client verbs are never tools). One added row in `## Roles` for `rk` as a client. `### rk mcp (stdio)` says "No flags in v1" about the bare verb; leave it true and add a pointer to `## Client`.
- **`docs/specs/cli-layering.md`**: the `mcp` bullet (line 74) describes it as the stdio server only; add the two client verbs in one clause.
- **`docs/site/skill.md`** (the core bundle; 121 lines of a 150-line budget enforced by test): one Capabilities line for `rk mcp tools|call --host`, then `scripts/sync-skill.sh` to refresh the embedded copy (`TestSkillEmbedMatchesCanonical` fails otherwise). Without it an agent has no way to learn the verbs exist (Principle 10).
- **`README.md`** line 222: the `rk mcp` row gains the two verbs.

**Evidence** for the PR body: `No recording: CLI only`.

### Out of scope

- G1, G2, G4. In particular: no persistent root `--host`, no inversion of policy rows into tool input, no human tables drawn from remote results.
- Any change to the server (`internal/mcp`). At intake the server reported an argument-validation failure as plain text, which the client could only class `operational`. A separate change, since merged to `main`, makes the server label it `{"code":"usage",…}`; this branch is rebased on it, so `rk mcp call` reports such a failure as usage (exit 2) with no client change.
- Saving image content locally, `host:port` shorthand, a pushed host list (Conductor K7), auth, retries, a long-lived connection.

## Affected Memory

- `run-kit/mcp`: (modify) add the client side: `internal/mcpclient`, `rk mcp tools` and `rk mcp call`, `--host` resolution, the result-to-envelope mapping, timeouts, error classes, and that the client verbs are never tools
- `run-kit/architecture/cli`: (modify) the `mcp` row gains its two members and their files
- `run-kit/architecture/backend-packages`: (modify) new `internal/mcpclient` row; the SDK dependency row now names it as a second consumer
- `run-kit/remote-hosts`: (modify) a registered remote's name is accepted as `--host`, and its tunnel origin carries MCP
- `run-kit/toolkit-standards`: (modify) the command-surface record for the two new verbs (help-dump presence, the skill bundle line and its budget)

## Impact

- **New**: `app/backend/internal/mcpclient/` (client, errors, envelope mapping, tests); `app/backend/cmd/rk/mcp_client.go`, `mcp_tools.go`, `mcp_call.go` and their tests.
- **Edited**: `app/backend/cmd/rk/mcp.go` (register children, help text); `docs/specs/mcp.md`; `docs/specs/cli-layering.md`; `docs/site/skill.md` and its synced copy `app/backend/cmd/rk/skill/skill.md`; `README.md`.
- **Not touched**: `app/backend/internal/mcp` (read only: `ToolTimeoutCap`, `HTTPRoutePath`, and in tests `New`/`HTTPHandler`/`NewOriginPolicy`), the daemon, the API routes, the frontend, the desktop shell.
- **Dependencies**: none added. `github.com/modelcontextprotocol/go-sdk` v1.7.0 is already pinned; the client half and the `jsonrpc` package are part of it.
- **Security** (Constitution I): no subprocess is started by the client. The endpoint comes from a validated URL, the `rk remote` store (validated on read by `remote.Load`), or `resolveOrigin`. No auth is added and none is sent. The remote allowlist remains the only boundary; this change exposes nothing new on any machine.

## Open Questions

None. Every point was settled from the plan, the spec, the code, and the SDK check above.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | MCP over HTTP, no auth, `rk` holds the connection | The plan's "Decisions already taken" table; the user said it binds and is not reopened | S:100 R:60 A:100 D:100 |
| 2 | Certain | Use the SDK's client (`StreamableClientTransport`, `DisableStandaloneSSE`, `MaxRetries: -1`), not a hand-written JSON-RPC client | `docs/specs/mcp.md` Principle 9 forbids protocol code; a scratch run against a stateless v1.7.0 server showed POST only, no GET, no session, no `Origin` | S:85 R:75 A:95 D:90 |
| 3 | Certain | `tools` and `call` are children of `mcp`; bare `rk mcp` stays the stdio server; no policy rows for them | The plan's proposal; `rk operator` and `rk skill` are the same runnable-parent pattern; `neverTools` already lists `mcp`; checked against `shll standards` principles 3 and 5 | S:85 R:70 A:90 D:85 |
| 4 | Confident | `rk mcp call` always prints a rebuilt `--json` envelope and has no `--json` flag | The server strips the envelope in `MapResult`, so "unchanged" is not possible; the plan says "exit code from `ok`", and G4 needs the envelope shape. Changing later means changing a published output | S:70 R:55 A:80 D:65 |
| 5 | Confident | Exit code mirrors the envelope: 0 ok, 2 when `error.code` is `usage`, else 1 | `docs/specs/mcp.md` § Envelope sets this rule for every verb; the plan says only "from `ok`" | S:65 R:70 A:85 D:75 |
| 6 | Confident | Envelope rules: JSON text embeds as JSON, other text as a string; an error object needs a string `message`, anything else becomes an operational message | Exact inverse of `MapResult`; a `result: text` tool that prints valid JSON would embed as JSON, which loses nothing | S:55 R:70 A:80 D:65 |
| 7 | Confident | `--host` takes a URL (`/mcp` appended when the path is empty) or an `rk remote` name; an unknown name is a usage error; `host:port` shorthand is not accepted | Matches G4's proposed resolution so the resolver is reused; the store lookup is `remote.File.Find` + `Origin()` | S:70 R:75 A:80 D:70 |
| 8 | Confident | With `--host` omitted the verbs call the local daemon's `/mcp` | Not in the plan's examples; consistent with G4's "no `--host` means local" and costs one call to `resolveOrigin` | S:45 R:80 A:75 D:65 |
| 9 | Confident | Timeouts: 50 s per call (`ToolTimeoutCap` + 5 s), 15 s for a listing, 5 s TCP connect | The plan says "just above the server's 45-second cap"; the other two are added so a dead host fails in seconds | S:65 R:90 A:80 D:70 |
| 10 | Confident | `rk mcp tools`: compact human table by default, full schemas under `--json`, optional tool-name filter | Principles 2 and 9; the filter is an addition so an agent can fetch one schema instead of 34 | S:50 R:80 A:75 D:60 |
| 11 | Confident | Image content blocks are not printed; one stderr note says so; saving them is a follow-up | Only `gui_shot` returns one and it is not on the Conductor's path; adding an output flag later is additive | S:35 R:80 A:60 D:50 |
| 12 | Certain | `--input` is a JSON object, `-` reads stdin (1 MiB cap), omitted means `{}` | The plan gives the two forms; the default and the cap are the obvious completions | S:70 R:85 A:85 D:80 |
| 13 | Confident | Ship the spec `## Client` section, the cli-layering clause, one skill-bundle line, and the README row with the code | The plan lists no G3 surfaces, but the constitution's Toolkit Standards and Test Integrity rules need the spec and the bundle to describe a new verb | S:50 R:85 A:80 D:65 |
| 14 | Confident | Do not change the server here; its validation errors are labelled `usage` by a separate change merged to `main` after this intake | A server contract change is outside "implement only the G3 section"; with that change in, the client classes them usage through the existing mapping | S:60 R:85 A:75 D:70 |

14 assumptions (4 certain, 10 confident, 0 tentative, 0 unresolved).
