---
type: memory
description: "rk MCP over stdio and HTTP. Covers the tool policy, schemas, in-process and executor argv execution, result mapping, operator requests, board pins, code_exec editor selection, cron_add with cross-server targets and plan subscriptions, the Origin guard, and the SDK client. Explains host resolution, ordinary verbs over the root --host flag, local validation, output handling, and tool-child isolation."
---
# rk MCP Surface

**Domain**: run-kit

## Overview

Bare `xk mcp` serves allowlisted `rk` verbs over stdio, and the daemon serves the same tool policy at `/mcp` over streamable HTTP. The root `--host` flag selects the daemon for ordinary verbs and for `xk mcp tools` and `xk mcp call`. [MCP specification](../../specs/mcp.md).

## Requirements

### Requirement: The policy table is the allowlist
`internal/mcp` SHALL define the `Row`/`Arg`/`ArgType`/`ResultKind`/`Annotations` types and the compiled-in package-level `Table []Row`; a verb with no row is not a tool. `ToolTimeoutCap` MUST be the single named constant `45 * time.Second`; a row with `Timeout == 0` uses the cap, and a row above it fails `Resolve`. A `neverTools` prefix list (`serve`, `daemon`, `hosts`, `desktop`, `update`, `agent setup|hook`, `mux guard|init-conf`, `completion`, `shell-init`, `help-dump`, `role`, `tutorial`, `cron tick`, `gui supervise|env`, `mcp`) MUST be rejected by `Resolve`. The `mcp` prefix excludes the two client commands from tool exposure. `skill_topic` requires a topic and serves individual topic pages.

#### Scenario: An unlisted verb is unreachable
- **GIVEN** the compiled `Table`
- **WHEN** an MCP client lists tools
- **THEN** exactly one tool per row appears, named by `Row.Tool`, and `serve` and the `mcp` command family are absent

### Requirement: The drift guard resolves every row at startup
`Resolve(root, table)` MUST validate each row against the live Cobra tree, read-only: the `Path` resolves exactly (a partial `Find` is a miss); every `Flag` and flag-shaped `Literal` (`--json`; the `-` stdin marker and the `--` end-of-flags separator are exempt) exists via `LocalFlags()`/`InheritedFlags()` long-name and shorthand lookups; the pflag `Value.Type()` is compatible with the input type (`bool`⇔Boolean, `int`/`int64`⇔Integer, `string`/`duration`⇔String — a duration pflag is a string over the wire and the row carries the Go-duration pattern, `stringArray`/`stringSlice`/`skill`⇔StringArray — `skill` is riff's custom repeatable-flag pflag type); and duplicate tool names, a `Stdin` naming no string input of the row, a `Format` positional naming an input the row lacks, and an over-cap timeout are errors. Every error names the offending row (and flag). `Resolve` also validates the conditional model fields (`checkConditionals`): every `When` and `OneOf` member must name a non-literal input of the row; a `Default` rides only a string/integer `Flag` arg (never a Boolean, positional, or Literal) and an Integer default must parse; and an optional (non-required) stdin input must be a `OneOf` member (`checkStdin`). `cmd/xk/mcp_test.go` asserts `Resolve(newRootCmd(), Table)` succeeds, so a renamed or re-flagged verb fails `go test`, never the model; `xk mcp` re-runs the same resolution at startup and exits 1 with the same message.

#### Scenario: A renamed flag fails the build, not the model
- **GIVEN** a Cobra tree where `mux capture` lacks `-l`
- **WHEN** `Resolve` runs
- **THEN** the error names `capture` and `-l`

### Requirement: Schemas and descriptions derive from the row and the command
`InputSchema(resolved)` MUST return a JSON-schema object `{"type":"object","properties":{…},"required":[…],"additionalProperties":false}` where each property carries `type`, a `description` (the row's text, else the flag's pflag usage), and `pattern`/`enum`/`minimum`/`maximum`/`default` when set (a default is typed: a JSON number for Integer args, a string otherwise). An `ArgStringArray` input renders `{"type":"array","items":{"type":"string"}}` (plus `maxItems` when `Arg.MaxItems` is set). A schema-only input — an `Arg` with neither `Flag`, `Positional`, nor `Literal` and not named by `Stdin` — appears in the schema only to feed a `Format` positional (`tab_web`'s `window`/`slot`); a `Format` positional is itself anonymous (no input property) and renders its argv token from the named inputs: `{name}` substitutes the input's value (integers via `strconv.Itoa`), and a `[…]` optional segment is dropped when any input inside it is absent — a formatted positional whose required inputs are absent contributes nothing. The tool description MUST be `Row.Description` when set, else Cobra `Short` + blank line + `Long` trimmed — CLI help is never rewritten for the model. The handler validates raw arguments before anything execs (unknown property, missing required input, zero or two members of a row's `OneOf` set — a one-line message naming the inputs — wrong JSON type — including a non-array or non-string element for an array input, or a `MaxItems` overflow — pattern/enum/bounds violation ⇒ `IsError:true` with the text `{"code":"usage","message":…}`, the message one line naming the input) because the SDK's `Server.AddTool` does not validate raw schemas.

### Requirement: Tool calls execute via `Runner` with per-call isolation and timeout
`internal/mcp` defines the `Runner` interface (`Run(ctx context.Context, argv []string, stdin string, timeout time.Duration) Outcome`), and `Config.Runner` accepts a custom implementation. When `Config.Runner` is `nil`, `mcp.New` defaults to `Executor{Exe: cfg.Exe}` so stub-executable tests continue exercising child-process execution. Both `xk mcp` (`runMCP` in `cmd/xk/mcp.go`) and `/mcp` (`wireMCP` in `cmd/xk/serve.go`) wire `Runner: inProcessMCPRunner{}` (`cmd/xk/mcp_runner.go`), so production tool calls run in-process against a fresh re-entrant `newRootCmd()` Cobra tree rather than spawning a child `hexokit` binary and inherit the daemon's warm `stdioexec.DefaultPool` and persistent `tmux -C` command pipe.

For each call, `inProcessMCPRunner.Run` derives `context.WithTimeout(mcp.WithToolChild(parentCtx), timeout)`, binds `SetArgs(argv)`, `&writeTracker{w: &stdout}` (`SetOut`), `&stderr` (`SetErr`), and `strings.NewReader(stdin)` (`SetIn` — always bound even when `stdin` is empty so no verb reads parent `os.Stdin`), executes `root.ExecuteContextC(ctx)` inside a `defer recover()` panic catcher (on panic: writes the panic detail to `stderr` and returns `ExitCode: 1`), runs `jsonErrorEnvelope(execCmd, err)` when `err != nil && !out.wrote`, and sets `TimedOut: errors.Is(ctx.Err(), context.DeadlineExceeded)` (`ExitCode: -1` if the deadline expired without another exit code).

`Executor{Exe}.Run(ctx, argv, stdin, timeout)` MUST use `exec.CommandContext` under `context.WithTimeout` with a 2 s `cmd.WaitDelay` (a child that ignores the deadline kill cannot wedge the call), capture stdout and stderr separately, plumb `stdin` only when non-empty, strip `TMUX`/`TMUX_PANE` from the child environment, and set `RK_MCP_TOOL_CHILD=1` on the direct child. `BuildArgv` is a single ordered walk over `Args`: each flag, flag-shaped literal, positional (by slot order, which the seeded rows match), and bare literal is emitted where it sits in `Args`, so a row's `Args` order IS its argv order — the seeded rows are ordered to keep their argv byte-identical (capture still yields `mux capture -L s -l 100 %3 --json`; `board`'s flags still precede its positionals) while `gui_exec` places `--detach --json --` before its positionals; a string-array flag repeats (`--skill a --skill b`), a positional string array appends one argv element per item, and a `Format` positional renders its token from the named schema-only inputs; booleans map to a bare flag when true and nothing otherwise; an absent `Flag` input carrying a `Default` emits `flag Default` at its position; a `Literal` whose `When` input is absent is skipped; other absent optional inputs contribute nothing; every argv element is a separate slice entry — no joining, no quoting, no shell.

`internal/mcp` exports `WithToolChild(ctx)` and `IsToolChild(ctx)` to propagate the tool-child boundary in `context.Context` alongside `RK_MCP_TOOL_CHILD=1` (which `cmd/xk` captures at startup in `startedAsMCPToolChild` and unsets from the process environment). When `mcp.IsToolChild(ctx)` or `startedAsMCPToolChild` is true, `host_dispatch.go` refuses `--host` with exit 2, `target_resolve.go` refuses non-self canonical tab URLs and host-shorthand targets with exit 2 before host resolution or any HTTP dial (self targets continue executing locally), and all MCP-reachable `cmd/xk/` readers (`mux.go`, `cron.go`, `cron_add.go`, `owntab.go`, `tab_new.go`, `tab_url.go`, `operator.go`, `operator_request.go`, `operator_track.go`, `operator_adopt.go`, `riff.go`, `origin.go`) treat `tmux.OriginalTMUX` and `TMUX_PANE` as empty even when the daemon runs inside `rk-daemon`. (261216-zmj6-mcp-in-process-dispatch)

#### Scenario: capture argv assembly
- **GIVEN** the `capture` row and a call `{server:"s", target:"%3", lines:100}`
- **WHEN** argv is built
- **THEN** it is `["mux","capture","-L","s","-l","100","%3","--json"]`

### Requirement: Results map by result kind
`MapResult` maps a subprocess outcome onto MCP content per the row's `ResultKind`:

- `ResultJSON` parses stdout in three tiers: **(a)** an object with a boolean `ok` key is the `--json` envelope — `ok:true` returns `result` re-serialised as one `TextContent`; `ok:false` maps `error.message` (+ `hint`/`reason` when present) to `IsError:true` — and the envelope wins even on a non-zero exit; **(b)** any other valid JSON document is the interim bare form, returned verbatim as one `TextContent` with `IsError` from the exit code; **(c)** non-JSON falls through to the text rule with a leading `(non-JSON output)` note. A non-zero exit without an envelope yields `IsError:true` with `{"code":"usage"|"operational","message":<stderr trimmed, else stdout>}` (exit 2 ⇒ `usage`).
- `ResultText` returns stdout verbatim (trailing newline trimmed) on exit 0 with `IsError:false`; otherwise `IsError:true` with `exit <n>: <stderr trimmed, else stdout>`.
- `ResultImage` parses stdout as an envelope first: an object with a boolean `ok` key is the `--json` envelope — `ok:false` maps to `mapEnvelope`'s error rendering with no file read and wins over a non-zero exit; `ok:true` reads `result.path` (missing or non-string ⇒ `IsError:true` naming the field), requires the 8-byte PNG signature at that path (no globbing, no other type), and returns `ImageContent{Data, MIMEType:"image/png"}` plus a `TextContent` carrying the `result` JSON re-serialized, so `width`/`height`/`scale`/`display` reach the model. Non-envelope stdout keeps the interim form: a non-zero exit is the text rule; otherwise the first non-empty line is the path and the text payload is `{"path":"<p>"}`. Unit-tested against a temp PNG in `result_test.go` (no X display in CI). (260911-ehm2-cli-json-read-verbs)
- A `TimedOut` outcome on any kind yields `IsError:true` with `{"code":"operational","reason":"timeout","message":"<tool> exceeded <timeout>"}`.

### Requirement: The seeded table ships thirty-five tools
`Table` MUST seed exactly these thirty-five rows, in this order. Ten read-only (`ResultJSON`, annotations `readOnlyHint:true, destructiveHint:false, idempotentHint:true, openWorldHint:false`), each with a `--json` literal and — where the verb accepts it — an optional `server` input mapped to `-L`: `sessions` (`mux sessions`, optional `all` boolean), `panes` (`mux panes`), `inventory` (`mux inventory`; omitted `server` discovers all live servers, optional `agents_only`, `limit` 1–5000 default 500; returns timestamped per-server sessions and panes with `partial`, errors and truncation), `capture` (`mux capture`; `lines` integer bounded 1–2000; required `target` matching `^(%\d+|@\d+|=.+:.+)$`), `process` (`mux process`), `status` (`status`), `cron_list` (`cron list`), `gui_status` (`gui status`), `tab_show` (`tab show`; required `window` matching `^@\d+$`), `tab_web_ls` (`tab web ls`) — plus, after `await`, three more read-only rows: `snapshot_list` (`mux snapshot list`, `ResultJSON`), `snapshot_offers` (`mux snapshot offers`, `ResultJSON`), and `gui_shot` (`gui shot`, the one `ResultImage` row, last in the table). One mutating row: `send` (`mux send`, `ResultJSON` behind the verb's `--json` envelope receipt, all annotations false, required `message` streamed on stdin behind the `-` literal, a trailing `--json` literal). One action-enum row: `board` (`Path:"board"`, `ResultJSON`, all-false annotations — a mixed read/write tool carries no hint), with args in order `server` (`-L`); `action` (positional 1, required, enum `show|pin|unpin|reorder`); `name` (positional 2, optional, pattern `^[A-Za-z0-9_-]{1,32}$`); `window` (positional 3, optional, pattern `^@\d+$`); `before`/`after` (flags, pattern `^@\d+$`); the `--json` literal. `BuildArgv` for a reorder call `{action:"reorder", name:"work", window:"@7", after:"@3", server:"s"}` yields `["board","-L","s","--after","@3","reorder","work","@7","--json"]`, which Cobra parses on the `reorder` child because the flags are persistent on the parent (§ Design Decisions). Seven rows carry description overrides: `status` (the verb hard-codes the `runkit` server and its help does not say so), `send` (`sendDescription` — names the receipt fields `report`/`target`/`server`/`enter`, keeps the caveat that `delivered` does NOT mean the agent has acted on it, points at `await` to wait for the agent's state and `capture` to read the pane, names the three failure `reason` tokens with what each asks the caller to do, and says `--force` is not exposed and `--answer`/`--key` live on `answer`), `answer` (`answerDescription` — the message-vs-key split, a bare key press riding the plain gate column, the receipt words), `await` (`awaitDescription` — the report words, `running` means call again, the `ready`/`parked`/`narrow` boot-readiness verdicts, `until`/`ready` exclusivity), `board` (`boardDescription` — the family `Long` is terminal prose, so the row names each action's required inputs, the `default` server for the mutations, the reorder-only `@N` neighbours, and the route-body / `{board, window, orderKey?}` receipt shapes), `snapshot_list` (the verb has no `Long` of its own and the parent's help describes the unexposed `show`/`restore` subcommands), and `gui_shot` (the verb's `Long` promises a bare path on stdout and names flags the tool does not expose). The `send`/`answer`/`await` rows are argv doors onto the messaging verbs documented in [agent-messaging](/hexokit/agent-messaging.md). The shape is pinned by `TestTableShape` (the thirty-one names in table order), `TestTableSendRow`, `TestTableAnswerRow` (the message/key one-of, the closed key enum, the `When`-gated literals), `TestTableAwaitRow` (the `until` pattern, the 1–40 timeout bounds with `Default "40"`, `readOnlyAnn`), `TestTableBoardRow` (args, enum, patterns, annotations, description), `TestMCPBoardSchema` (the resolved schema: only `action` required, the four-value enum, the three patterns, no read-only hint), the `TestBuildArgvBoardActionEnum` argv case, and the E2E want-list.

The `board` tool reads pinned board data through `xk board show`. Its `pin` and `reorder` actions return the CLI error for the reserved names `conductors` and `operators`, case-insensitively. `unpin` can remove an existing pin under its stored name. Role-board membership belongs to the web dashboard. See [the board API](/hexokit/api-and-sockets.md).

The `operator_request` Talk row proxies `operator request` with `ResultJSON`
and all-false annotations. It takes `server` (`-L`), `window` (`--window`,
matching `^@\d+$`), `text` (`--text`), `session` (`--session`), and `mode`
(`--mode`), followed by the required `template` positional and a `--json`
literal. `operatorTemplateIDs` is a ten-value enum containing `annotate-tab`,
`brief-me`, `color-tabs`, `conductor-plan`, `find-discussion`, `fix-tab-name`,
`spawn-task`, `update-annotations`, `user-message`, and `whats-stuck`.
`TestOperatorRequestEnumMatchesRegistry` pins it to
`api.OperatorTemplateList()`. The optional string `mode` uses
`operator.MergeModes`. The description names the window-scoped templates,
the input acceptors, and the meaning of `queued:true`. Only `conductor-plan`
accepts `mode`, and its `text` is the plan's absolute path on the operator's
machine. See [operator actuation](/hexokit/operator-actuation.md).

The two rows added for the JSON-read-verbs envelope carry their own input shapes: `snapshot_list` exposes an optional positional-1 `server` string matching `^[a-zA-Z0-9_-]{1,64}$` (mirroring `ValidateServerName`) and no `-L` input — the verb rejects the inherited flag at runtime while the drift guard would still resolve it, so the positional filter is the only server input; `gui_shot` exposes only `max_width` (`--max-width`, integer, minimum 1) — `--scale` (float64) and `--window` (uint64) sit outside the drift guard's type set and `--out` is a filesystem path outside the target rule, so the proxy returns the PNG bytes. (260911-ehm2-cli-json-read-verbs)

The recovery rows (restore skill topic): `snapshot_offers` (`mux snapshot offers`, `ResultJSON`, `readOnlyAnn`, `--json` literal, no args — returns the exact pre-shutdown cohort), `snapshot_show` (`mux snapshot show`) and `skill_topic` (`skill`) follow `snapshot_list`, and `snapshot_restore` (`mux snapshot restore`) follows `new_server`. `snapshot_show`, `skill_topic`, and `snapshot_restore` are `ResultText` (a topic page is markdown by nature; `snapshot_restore` keeps text output for MCP callers). `snapshot_show` takes a required positional-1 `server` matching `^[a-zA-Z0-9_-]{1,64}$` and optional `at` (`--at`, integer ≥ 0), carrying `readOnlyAnn`. `snapshot_restore` carries all-false annotations (it refuses a live server, so it never destroys; a repeat call refuses, so it is not idempotent) and exposes optional positional-1 `server` (required unless `all` is true, matching `^[a-zA-Z0-9_-]{1,64}$`), optional `at` (`--at`, integer ≥ 0), optional `resume` (`--resume`, boolean — relaunch captured resumable agent conversations idle at the composer with no prompt), and optional `all` (`--all`, boolean — restore every workspace in the pre-shutdown cohort), with a description override documenting `resume`/`all` and pointing at `skill_topic(topic: restore)`. `skill_topic` carries `readOnlyAnn` and one input, a **required** positional `topic` whose enum `skillTopicIDs` mirrors the shipped pages (pinned to `skillTopicNames()` by `cmd/xk`'s `TestSkillTopicEnumMatchesTopics`). The `context` enum member serves the static handoff instructions, and `conductor` serves the Conductor's instructions. The [agent context](/hexokit/agent-context.md) note verbs are CLI-only and carry no policy rows. Requiring a topic is what keeps bare `xk skill` a never-tool, so `skill` left `neverTools`. `snapshot_list`'s description points callers to `snapshot_offers`, `snapshot_show`, and `snapshot_restore`. `TestMCPRestoreProcedureE2E` walks the restore page's "Over MCP" steps through a real `xk mcp` child against a real `rk-test-` tmux server. (261214-ugn3-shutdown-cohort-agent-restore)

The final two rows, appended after `operator_request`, are the messaging pair (260911-i2vm-cli-send-await-receipts). `answer` (`mux send`, `ResultJSON`, all-false annotations — a Talk row): an optional `message` (string, the `Stdin` input) and an optional `key` (`--key`, string, the closed enum `Enter Escape Tab Up Down Left Right Space BSpace y n 1 2 3 4 5 6 7 8 9` — control chords excluded), the literals `--answer` and `-` gated on `When:"message"` so a bare key press rides the plain gate column (a `waiting` agent refuses it), `OneOf:[message,key]` enforced by `ValidateArgs` before exec, and the `--json` literal; the receipt is the send receipt — `report:"delivered"` with `enter:true` for a message, `report:"sent"` with `enter:false` for a key. `await` (`mux await`, `ResultJSON`, `readOnlyAnn` — read-only even though it blocks; `Timeout` 0 ⇒ the cap): `until` (`--until`, pattern `^(idle|waiting|active)(,(idle|waiting|active)){0,2}$`), `timeout` (`--timeout`, integer bounded 1–40 with `Default "40"` emitted when absent — the structural clamp that keeps the verb reporting `running` before the 45 s proxy deadline, surfaced as the JSON-schema `default`), `ready` (`--ready`, boolean), and the `--json` literal; `--any`, `--file`, `--after-active`, and `--notify` are not exposed.

Thirteen mutating rows follow `gui_shot`, in table order `notify`, `riff`, `new_window`, `operator`, `cron_add`, `tab_layout`, `tab_web`, `tab_code`, `code_exec`, `gui_exec`, `kill`, `cron_rm`, `cron_mute` — each `ResultJSON` with a trailing `--json` literal (so the parser's envelope tier (a) maps the receipt the verb emits) and the 45 s timeout cap unless stated:

- `notify` (`notify`): required `message` positional; `title` (`--title`). No annotations.
- `riff` (`riff`): **required** `server` (`-L`, pattern `^[A-Za-z0-9_-]+$`) and `repo` (`--repo`, an absolute git-toplevel path) — the executor strips `$TMUX` and its cwd is not the repo, so the verb's own defaults are unreachable (§ Design Decisions); `session` (`--session`, `^=.+$`); `riff_preset` (positional 1 — a named riff preset; an argument named `preset` is not accepted and fails as an unknown argument); `skill` (`--skill`, **string array** — the repeated-flag mapping); `layout` (`--layout`); `count` (`-N`, integer 1–8). **No `--cmd`** (a pane shell command is a shell string).
- `new_window` (`tab new`): `server`, `session` (`^=.+$`), `cwd`, `name`, `layout` — no `--ready`, no `-- CMD`; the window is born idle. The verb's `{session, session_rung, window_id, pane_id}` document rides the envelope inside `result` like the sibling rows; the always-present `session_rung` says why the landing session was chosen, and over MCP a call that omits `session` reads `server` — the executor strips `TMUX`/`TMUX_PANE`, so there is no caller session and the role-aware ladder is unreachable; an explicit `session` input still returns the `explicit` rung (xga4). The row's description override states that shape and the infra-caller rule.
- `operator` (`operator`): **required** `server` (`-L` — the verb refuses without `$TMUX` otherwise, and the executor strips `$TMUX`); `workers` (`--workers`, `^[A-Za-z0-9_-]+$`). **Idempotent**.
- `cron_add` (`cron add`): optional `server` (`-L`, selects the entry server) and required `prompt` positional; `every`/`idle_every`/`min`/`max`/`in` (Go-duration pattern `^[0-9]+(ns|us|µs|ms|s|m|h)([0-9]+(ns|us|µs|ms|s|m|h))*$` — the shared `goDurationPattern`); `backoff` (bool); `cron` (`--cron`); `catch_up` (enum `once`); `at` (`--at`, a future RFC 3339 timestamp using the CLI's `cron.OnceTimePattern`); `once` (bool, `--once`); `wake_on` (enum `plan-done`, `--wake-on`); `group` (string, `--group`); `name`; `deliver` (enum `immediate|when-idle|skip-if-busy`); `if_absent` (enum `skip|notify`); `pinned` (bool); `role`, `pane` (`^%\d+$`), `session` (`--role`/`--pane`/`--session`). The optional string `target_server` follows `session` in argv order and maps to `--target-server` with pattern `^[A-Za-z0-9_-]+$`. It resolves the explicit role, pane, or session on the named tmux server on the same machine. The receipt carries `{id, name, schedule, target}`, with `@<server>` appended to `target` for a foreign target. `in` maps to `--in` and its schema accepts integer duration components, such as `20m` or `1h30m`. Either `in` or `at` creates a one-shot whose receipt has a `schedule` of `once <RFC 3339>`. A plan subscription uses `once: true`, `wake_on: "plan-done"`, and a valid tmux `group` name. Its receipt has a `schedule` of `once on plan-done <group>`. The prompt fires when every item reaches the plan's completion criteria, which can leave PRs ready for review. One-shots wait for an idle agent by default. The tool exposes only `skip` and `notify` for absent targets. [Cron](/hexokit/cron.md)
- `tab_layout` (`tab layout`): required `window` positional (`^@\d+$`); `layout` (positional 2 — the set form: the tree form `h(tty,v(code,web))` or a legacy `<shape>:<surface,…>` preset string; omitted is a read); `add`/`rm`/`promote` (enum `tty|web|code|gui` — add splits the last tile along its longer axis, rm's neighbours absorb the space, promote swaps with slot A); `cycle` (bool — the next template for the tile count). Every form prints the tree form of the resulting layout.
- `tab_web` (`tab web`): the second action-enum row, the `board` shape — `action` positional 1 (required, enum `add|rm|select|mv`) on the parent path with `--show`/`--json` persistent on the parent; `window` (required, `^@\d+$`) and `slot` (integer 1–`tmux.MaxWebTabs`) are schema-only inputs feeding one **formatted positional** (`Format: "{window}[/web/{slot}]"` at positional 2 — the bracketed segment drops when `slot` is absent); `target` (positional 3 — add's target); `to` (positional 4, integer — mv's destination); `show` (bool, add only). argv per action: `tab web add @N <target> [--show] --json` · `tab web rm @N/web/<slot> --json` · `tab web select @N/web/<slot> --json` · `tab web mv @N/web/<slot> <to> --json`; per-action required-ness (`target` for add, `slot` for rm/select/mv, `to` for mv) is enforced by the verb's own usage errors, exactly how `board` handles `name`/`window`.
- `tab_code` (`tab code set`): `server`; required `window` positional; required `folder` positional 2 (the verb validates existence).
- `code_exec` calls `code exec` with the required `command` positional, optional `args` (a string array with one argv element per entry), `editor` (`--editor`), `tab` (`^@\d+$`), `folder`, `timeout` (duration pattern) and `all` (bool). The strict schema rejects `host` as an unknown argument. The row appends `--json` and uses parser tier (a). An editor resolution failure returns an operational tool error with the CLI diagnostic from the envelope's `error.message`.
- `gui_exec` (`gui exec`): literals `--detach`, `--json`, `--` emitted before the positionals by the ordered walk (argv `gui exec --detach --json -- <command> <args…>`); required `command` positional; `args` (positional string array). Always detached — the receipt is `{pid, display}`, never the command's output.
- `kill` (`mux kill`): required `target` positional (`^(%\d+|@\d+|=.+:.+)$`). **Destructive**; **no `--force`** (the banned-flag loop test-pins it).
- `cron_rm` (`cron rm`): required `id` positional. **Destructive**.
- `cron_mute` (`cron mute`): required `id` positional; `for` (`--for`, duration pattern); `off` (bool). **Idempotent**.

Eight of the thirteen carry description overrides because Cobra help written for a terminal misleads a model on them: `tab_web` (which inputs each action requires — the `board` description's pattern), `riff` (`server`/`repo` required over MCP, `skill` items are slash commands rendered for the resolved provider, no `--cmd`, and the receipt's `panes[0]` is the task pane), `new_window` (born idle; how `session`/`cwd` default; the result shape), `operator` (idempotent — `created:false` means an operator already existed on that server), `cron_add` (the prompt is text typed into an agent, never a command; requires exactly one schedule input (`every`, `idle_every`, `backoff`, `cron`, `in`, `at`, or `once`) and exactly one of `role`, `pane`, and `session`, with optional `target_server` for delivery on another tmux server), `gui_exec` (always detached; pair with `gui_status`/`gui_shot`), `kill` (gated on agent state and server protection; a refusal is the verb's error, and there is no force path over MCP), and `notify` (`delivered:false` is not an error — the verb is fail-silent by contract). No row exposes `--force`, `--cmd`, `--respawn`, or `--ready`. (260911-fr5t-cli-spawn-and-steer-receipts)

### Requirement: `xk mcp` serves the SDK server over stdio
Bare `xk mcp` MUST serve MCP over stdio and reserve stdout for the protocol. `newMCPCmd()` uses `usageArgs(cobra.NoArgs)` and `SilenceUsage`. `runMCP` passes `cmd.Root()`, `os.Executable()`, `Runner: inProcessMCPRunner{}`, `displayVersion()`, and the embedded core skill bundle to `mcp.New`. The instructions are byte-identical to `xk skill` output. The server uses an `slog` text handler on stderr and runs under a SIGINT/SIGTERM-cancelled context. The connector command is `ssh <box> xk mcp`.

### Requirement: The daemon mounts the same server over streamable HTTP at `/mcp`
`(*Server).HTTPHandler(policy OriginPolicy, logger *slog.Logger) http.Handler` (`internal/mcp/http.go`) MUST return `mcpsdk.NewStreamableHTTPHandler(getServer, opts)` — `getServer` answering `s.sdk` for every request, so every session shares the one policy table and executor — wrapped by the Origin guard. `HTTPRoutePath` MUST be `"/mcp"`. The options are stateless (`Stateless` true: no `Mcp-Session-Id` is issued and `GET`/`DELETE` are answered 405; the SDK accepts MCP `2026-07-28` clients only in this mode), SSE responses (`JSONResponse` false, the SDK default), no `EventStore` (no stream resumption), `CrossOriginProtection` nil (deprecated, and its `Origin == Host` fail-open is the reference the spec forbids), `DisableLocalhostProtection` true (the SDK's loopback-arrival/non-loopback-`Host` 403 would reject every request behind a loopback-terminating reverse proxy — `tailscale serve` in front of the `127.0.0.1` bind — and `originGuard` is the only DNS-rebinding guard; § Design Decisions). Nothing is held between requests (Constitution II). `xk serve` wires the mount fail-soft via `wireMCP` (`cmd/xk/serve.go` — taking `cmd.Root()` because the root's no-args default delegates to `serve`): an `mcp.New` failure logs `mcp: /mcp disabled — policy table did not resolve` at WARN and leaves the route answering 503 (the daemon must still come up — availability first); success logs `mcp: /mcp mounted` with `tools` and `origins` at INFO and calls `apiServer.SetMCPHandler(server.HTTPHandler(policy, logger))`. `wireMCP` sets `Runner: inProcessMCPRunner{}` alongside `Exe: os.Executable()`, so `/mcp` executes tool calls in-process with the daemon's warm worker pools and command pipes. (260911-cl9j-mcp-http-route, 261216-zmj6-mcp-in-process-dispatch)

#### Scenario: a 2026-07-28 client calls a tool without initialize
- **GIVEN** an MCP `2026-07-28` client (ChatGPT through OpenAI's `tunnel-client`)
- **WHEN** it POSTs `tools/call` with no prior `initialize` and no `Mcp-Session-Id`, the version in `Mcp-Protocol-Version` and `_meta`
- **THEN** the handler answers `200` with the tool result
- **AND** a `2025-06-18` client's `initialize` → `tools/list` → `tools/call` handshake also succeeds, with no session ID issued

### Requirement: The Origin allowlist is the transport's DNS-rebinding guard
`originGuard` MUST wrap the SDK handler and apply to EVERY method, including the `GET` SSE stream. A request with no `Origin` header is not a browser request and always passes; the request `Host` header is never consulted — under DNS rebinding both headers carry the attacker's name. A present `Origin` MUST satisfy `OriginPolicy.Allows` or be rejected with `403`, `Content-Type: application/json`, body `{"error":"origin not allowed"}`, plus exactly one WARN log line (`mcp: origin rejected`, naming the origin). `NewOriginPolicy(origins []string)` normalizes each entry and drops non-origins; `Origins() []string` returns the sorted allowlist for logging and the doctor/test surface. `Allows` shares `normalizeOrigin` with the constructor: `url.Parse`; reject anything with a path, query, fragment, or userinfo, or a scheme other than `http`/`https`; scheme and host lowercased; a missing port filled with the scheme default (`80`/`443`) so `http://box` and `http://box:80` compare equal; IPv6 hosts bracketed. The loopback exception passes any origin whose host is `localhost`, a `127.0.0.0/8` address, or `[::1]` at any port and either scheme — rebinding cannot manufacture a loopback origin, and same-box clients legitimately run on other ports (such as the Vite dev rig). Otherwise an exact `scheme://host:port` entry is required. (260911-cl9j-mcp-http-route)

#### Scenario: the rebinding shape is rejected
- **GIVEN** a policy built from `["http://box:3000"]`
- **WHEN** a request arrives with `Origin: http://evil.example:3000` and `Host: evil.example:3000` (Origin equals Host)
- **THEN** it is rejected with `403 {"error":"origin not allowed"}` and one WARN line
- **AND** a request with `Origin: http://box:3000` and an unrelated `Host` passes to the SDK handler

### Requirement: The allowlist derives once from the daemon's own identity
`DeriveAllowedOrigins(bindHost string, port int, hostname string, addrs []net.Addr, tailnet TailnetIdentity) []string` MUST return deduplicated, sorted `http://<host>:<port>` entries for: `bindHost` unless unspecified (`0.0.0.0`, `::`, `[::]`, empty — a wildcard bind names no origin; the interface enumeration covers the concrete addresses); `hostname` lowercased and, when qualified, its first DNS label (MagicDNS resolves the short name via the tailnet search domain, so browsers may send either form); every global-unicast IP in `addrs` (`*net.IPNet` or `*net.IPAddr`; loopback, link-local, and multicast excluded; IPv6 bracketed via `net.JoinHostPort`); `tailnet.DNSName` with any trailing dot removed; and each `tailnet.IPs` entry. These are `http` — the daemon serves plain HTTP — plus exactly one `https` entry: when `tailnet.DNSName` is non-empty, `https://<DNSName>:443`, the origin a browser sends through `tailscale serve` (whose certificate covers exactly that name); hostname, IP, and bind-host names get no `https` form, and a zero `TailnetIdentity` adds none. (261007-vqkk-mcp-endpoint-tailscale-serve-settings) `LiveTailnetIdentity(ctx) TailnetIdentity` MUST gate on `exec.LookPath("tailscale")`, then run `tailscale status --json` via `exec.CommandContext` under `tailscaleProbeTimeout` (3 s) with an argv slice, reading `Self.DNSName` + `Self.TailscaleIPs`; a missing binary, non-zero exit, timeout, or unparseable output yields the zero `TailnetIdentity{DNSName, IPs}`, logged at DEBUG only — the route never depends on tailscale being installed. The set is computed ONCE at daemon start (`wireMCP` gathers `cfg.Host`, `cfg.Port`, `os.Hostname()`, `net.InterfaceAddrs()`, and the probe) — the daemon's own addresses are startup facts; a restart is the way they change. For embedded Tailscale (`tsnet`), `OriginPolicy.WithDynamicOrigins(fn func() []string)` extends `Allows` and `Origins` with normalized dynamic entries supplied by `tailnet.Manager.MCPAllowedOrigins` (`["https://<fqdn>:443"]` while `tsnet` is `StateReady`, `nil` otherwise), admitting live `tsnet` origins and revoking old ones on rename or disable without restarting the daemon while keeping startup `LiveTailnetIdentity` behavior unchanged when `tsnet` is off. (260911-cl9j-mcp-http-route)

#### Scenario: derivation skips the wildcard bind and the junk addresses
- **GIVEN** `bindHost "0.0.0.0"`, `port 3000`, `hostname "Box.tail1234.ts.net"`, addrs `{127.0.0.1/8, 100.64.1.2/32, fe80::1/64}`, tailnet `{DNSName:"box.tail1234.ts.net.", IPs:["100.64.1.2"]}`
- **WHEN** `DeriveAllowedOrigins` runs
- **THEN** the result is exactly `http://100.64.1.2:3000`, `http://box.tail1234.ts.net:3000`, `http://box:3000`, `https://box.tail1234.ts.net:443` — no wildcard, loopback, link-local, or duplicate tailnet entry
- **AND** the derived policy `Allows("https://box.tail1234.ts.net")` (the port-less browser origin normalizes to `:443`)

### Requirement: `xk doctor` carries the `mcp route` row
`xk doctor` MUST include an `mcp route` row immediately after the `mcp` drift-guard row, built by the pure `mcpRouteCheck(origin string, tools int, get func(url string) (int, string, error)) doctorCheck` over an injected probe so tests never dial. The row is a STATE row — always `OK: true` with a `Note`, never flipping the verdict (a stopped or pre-route daemon is a state, not a dependency failure; the `mcp` row above remains the verdict flipper), and it appears in `--json` like every check. The live wrapper `mcpRouteDoctorCheck(ctx, tools)` probes `<resolveOrigin(ctx)>/mcp` through the package-level `doctorHTTPGet` seam (the `dialTCP` idiom): a session-less `GET` with `Accept: text/event-stream`, no session header, `http.Client{Timeout: doctorMCPClientTimeout}` (2 s), body read capped at `doctorMCPBodyCap` (1 KiB — the probe keys on the status; the body is diagnostic only). The SDK's stateful handler answers a session-less `GET` with `400 ("GET requires an Mcp-Session-Id header")` — the positive signature; the probe opens no MCP session. Notes: probe error → `not reachable at <origin>/mcp — is the daemon running? (xk daemon start)`; `404` → `daemon at <origin> answers 404 for /mcp — it predates the route; restart it (xk daemon restart)`; `503` → `route present but the transport is not configured — the daemon logged why at start (see the mcp row above)`; `400`, `405`, or any `2xx` → `mounted at <origin>/mcp` plus ` (<n> tools)` quoted from the drift-guard row's resolution (0 when it failed, dropping the suffix); any other status → `unexpected <status> from <origin>/mcp`. (260911-cl9j-mcp-http-route)

#### Scenario: a session-less GET is the mounted signature
- **GIVEN** a daemon serving `/mcp` and a probe answering `(400, "Bad Request: GET requires an Mcp-Session-Id header", nil)` with 10 tools resolved
- **WHEN** `mcpRouteCheck` runs
- **THEN** the row is `OK: true` with Note `mounted at http://127.0.0.1:3000/mcp (10 tools)` and the overall verdict is unaffected

### Requirement: `xk url --mcp` prints the MCP endpoint
`urlCmd` MUST carry a local bool flag `--mcp` ("Print the MCP streamable-HTTP endpoint (<url>/mcp) instead of the server root"): with the flag, stdout is exactly `resolveOrigin(ctx) + mcp.HTTPRoutePath` newline-terminated, exit 0, empty stderr; without it the output is byte-identical to the bare form. The `Long` names the flag's consumer — the endpoint an MCP client on the tailnet (Claude Code and kin) is pointed at; the Claude desktop app uses `ssh <box> xk mcp` instead. `Args: cobra.NoArgs` is unchanged, and the same heuristic caveat applies (what the server WOULD bind, not a liveness probe). `help-dump` publishes the flag automatically via the tree walk; the skill bundle is unchanged. (260911-cl9j-mcp-http-route)

### Requirement: The dashboard surfaces the endpoint from the page origin
The Settings dialog's General tab MUST render a read-only **MCP endpoint** row (This host, after SSH host) and the layout-global palette (`useGlobalPaletteActions`, every route — the Settings dialog mounts on every route) MUST carry `Copy: MCP Endpoint` (`copy-mcp-endpoint`, toast feedback), both valued by `mcpEndpointUrl()` (`app/frontend/src/lib/mcp-endpoint.ts`) = `window.location.origin + MCP_ROUTE_PATH` (`"/mcp"`, mirroring `HTTPRoutePath`). Every frontend API call is relative, so the page origin is the daemon as this device reaches it — through `tailscale serve` that is `https://<box>.<tailnet>.ts.net/mcp` — whereas `xk url --mcp` reports the bind-derived origin (`http://127.0.0.1:3000/mcp` on a loopback bind). The Vite dev rig proxies `^/mcp(?:$|[/?])` to the backend so the shown URL resolves under `just dev` (anchored so SPA routes for a tmux server named `mcp-*` are not swallowed). (261007-vqkk-mcp-endpoint-tailscale-serve-settings)

#### Scenario: a tailnet viewer sees the proxied URL
- **GIVEN** the dashboard opened at `https://box.tail1234.ts.net` (fronted by `tailscale serve`)
- **WHEN** the viewer opens Settings → General
- **THEN** the MCP endpoint row reads `https://box.tail1234.ts.net/mcp` and its Copy button writes exactly that string

### Requirement: `xk doctor` carries the `mcp` row
`xk doctor` MUST include an `mcp` row (`mcpDoctorCheck` → in-process `mcp.Resolve(newRootCmd(), mcp.Table)` — introspection only, no exec, no tmux): success ⇒ OK with note `34 tools; all policy rows resolve` (the count derives from the resolved table — `mcpCheck(len(resolved))`, so it tracks `len(Table)`); failure ⇒ FAIL with the `Resolve` error as the hint. A table that cannot resolve is a defect, so unlike the always-OK state rows this row flips the verdict. The row appears in `--json` like every other check.

### Requirement: The E2E test drives the real binary with a real MCP client
`cmd/xk/mcp_e2e_test.go` MUST skip unless `tmux` and `go` are on PATH, `go build` a real `rk` into `t.TempDir()`, start an isolated `rk-test-mcp-<pid>-<ns>` tmux server with one session `boot` (the [test-sockets](/hexokit/test-sockets.md) isolation recipe — `t.Cleanup` kill-server, `TestMain` residue sweep), and connect a go-sdk client over `CommandTransport` with `TMUX`/`TMUX_PANE` (and `RK_HOST`/`RK_PORT`) unset in the child environment — plus a temp `XDG_STATE_HOME` and `RK_HOST=127.0.0.1`/`RK_PORT=1`, so the cron tools write under the temp dir and `notify` resolves to a refused loopback port. It asserts the thirty tool names (the want-list includes rows the E2E lists but never calls: `board` and `operator_request` need a running daemon, which that harness does not start; `riff`, `operator`, `gui_exec`, and `code_exec` are unit-tested only — they need `wt`/fab/an X display/a code-server host), the read-only annotations (`sessions`/`inventory`/`capture`/`await`), `capture`'s required/bounded inputs, the `answer` key enum and `await`'s timeout bounds/default in the resolved schemas, the `send` description phrase, and `instructions == docs/site/skill.md` bytes; then calls `sessions` (a row named `boot`), `send` (`echo MCP_E2E_OK` ⇒ the text block parsed as JSON with `report:"delivered"`, `target` the pane, `enter:true`), `answer` (`key:"Enter"` on the uninstrumented shell pane ⇒ `report:"sent"`, `enter:false`), `await` (`timeout:1` on the shell pane ⇒ `IsError` — the verb's nothing-observable diagnostic passes through as an operational error), and a polled `capture` until the JSON `content` carries `MCP_E2E_OK`; negative cases cover a schema rejection (`target:"bogus"`), a verb stderr pass-through (`%999`), the closed key enum (`key:"C-c"` rejected before exec), and the `answer` one-of (both and neither payload rejected) — each pre-exec rejection (and `operator`'s relative `dir`) asserted as an `IsError` `usage` document carrying the validation message. Two mutating loops then drive the isolated server with each receipt's ids chaining into the next call: `new_window` (session `=boot`) → `tab_layout` (`layout:"split-h:tty,web"`) → `tab_web` (`action:"add"`, target `https://example.com`) → `kill` (the new window's pane — the receipt carries `report:"killed"`, and the created window is gone afterwards), and `cron_add` (`prompt`, `every:"1h"`, `role:"operator"`) → `cron_mute` (`for:"30m"` — the receipt carries the lease's `until`) → `cron_rm` (`removed:true`), the `id` chaining across the three receipts; `notify` returns `{"delivered":false}` with no daemon, `IsError:false`. Write` (one session, one window), and a live `snapshot_list` call asserts the single row round-trips through the envelope — server name, session/window counts, and an explicit `died_at: null` for the live entry; `gui_shot` stays unit-tested in `result_test. `Close()` ends the server process. It runs under `just test-backend`.

### Scope: what the surface does not ship
The allowlist omits `present`. The `new_server` row invokes `mux new` with its JSON receipt. `/mcp` carries no `EventStore` (no stream resumption), no `listChanged`, and no MCP resources or prompts; Beyond the tailnet DNS name at `:443`, `https` allowlist entries for a TLS-terminating proxy (a non-443 `tailscale serve --https=<port>`, or another proxy name) are not derived — the spec defines no config key for one. Sequencing lives in `fab/plans/sahil/26-09-10-rk-mcp.md` (waves W2–W3). (260910-nuf6-rk-mcp-stdio) (260911-cl9j-mcp-http-route) (sjs1) (260911-i2vm-cli-send-await-receipts) (260911-ehm2-cli-json-read-verbs) (260911-fr5t-cli-spawn-and-steer-receipts)

## Client

`internal/mcpclient.Client` takes a resolved endpoint and opens and closes one SDK session per operation. The pinned MCP SDK handles discovery, version negotiation, and the fallback to `initialize`. The transport sends POST requests with an empty capability set and no `Origin` header or credentials. Standalone SSE, transport retries, and redirects are disabled. The daemon's stateless endpoint issues no session ID. The operation deadline also prevents a detached SDK cancellation notification from making a late HTTP request.

### Host selection

Ordinary verbs and both MCP client commands share the persistent root flag `--host <name|url>`. With the flag omitted, ordinary verbs run locally and the client commands use `resolveOrigin(ctx) + mcp.HTTPRoutePath`. An explicit host selects the MCP endpoint independently of the local daemon's `RK_HOST` and `RK_PORT`. An explicitly empty value is a usage error before any request. An HTTP(S) URL (`strings.ContainsAny(raw, "/?#")`) requires a host and rejects userinfo; an empty or root path becomes `/mcp`, while a custom path is preserved. A bare lookup key resolves against **`hosts.yaml`** (`hosts.File.FindByName`): matching a direct/tailnet host and appending `/mcp` to its normalized `URL`.

An unknown key is a usage error (hint `xk hosts list`) that prints the sorted, deduplicated host names via the shared `registeredHostsSummary` helper (reused by both `--host` lookup and host-shorthand target resolution), or reports `"no hosts are registered"` when empty, and offers a valid URL example. For an unmatched `box:6123`, the diagnostic suggests `http://box:6123`. For a key such as `user@box`, it uses a generic HTTP URL example. See [hosts](/hexokit/hosts.md) and [configuration](/hexokit/configuration.md#override-order--env-inventory).

### Ordinary verbs over `--host` and canonical tab targets

`xk mux panes -L work --json --host build-1` sends a tool call using the same HTTP client as `xk mcp call`. On `mux`, `tab`, and `board` target verbs, `prepareHostDispatchTarget` runs ahead of `mcp.InvocationRows`: it validates canonical tab URLs and `[host/]{server}/(@N|%N)` targets, fails closed (exit 2) on `--host` or `-L` conflicts and `mux` surface suffixes, and rewrites the positional target + `-L` to local form (`@N`, `%N`, or `@N/web/<n>`). When `--host` is omitted, `target_resolve.go` resolves canonical tab URLs and host shorthand directly: `IsSelf` targets execute locally without `/mcp`, while non-self targets enforce the `RK_MCP_TOOL_CHILD=1` and `mcp.IsToolChild(ctx)` exit-2 refusal, fail closed with exit 2 on non-MCP verbs (`tab mark`/`note`/`color`/`flair`/`owner`), and dispatch over `<origin>/mcp` via `dispatchRemoteTarget` — formatting `ResultJSON` responses into standard human-readable output unless `--json` is passed (bare `--host` retains its `--json`-required contract). `internal/mcp.InvocationRows` first matches the exact Cobra command path after removing the root name. A parent row can match if its first positional enum contains the child name, which becomes the first input token. `SelectInvocation` chooses the first row in table order that covers the supplied verb flags and passes inversion and `ValidateArgs`. If every covering row fails, it reports the first such error. A runnable command with no row fails with a hint to list remote tools. Raw-argv commands keep their local passthrough behavior, and groups without an action display help. See [CLI subcommands](/hexokit/architecture/cli.md). (261214-w7ks)

`internal/mcp/invert.go` recovers tool input from Cobra's parsed invocation.

- Changed flags supply typed values. A repeatable flag mapped to a String input takes exactly one element. Unexposed verb flags fail locally. Value-taking flags with `NoOptDefVal`, such as `code exec --tab`, are refused because `BuildArgv` passes the flag and value as separate tokens.
- Positional inputs follow row order. A positional array consumes the remaining tokens. `Format` decodes named inputs and optional segments such as `{window}[/web/{slot}]`. The destination of `tab web mv` maps to the integer `to`.
- Fixed flag literals must be supplied. Conditional literals must agree with the presence of their `When` input. The stdin slot accepts text directly or reads up to 1 MiB when its token is `-`. The table-walk test checks that the inverse rebuilds the same canonical argv for each dispatchable row.

Rows with an optional `-L` input require an explicit server before any stdin read. `mux inventory` can discover all servers, and `board show` can list boards without a server. Required pane and window inputs must be explicit. The row supplies its MCP defaults and bounds, including the 1–40 second timeout range and 40 second default for `mux await`.

`gui_shot` and `riff` are call-only. The HTTP client omits image blocks, and `riff`'s shared `--skill` and `--cmd` parser cannot recover values by flag. The refusal points to `xk mcp call <tool> --host <host>`. That command also accepts inputs from a remote schema that the local table lacks.

JSON verbs require an explicit `--json` and write one envelope from `mcpclient.Result.Envelope()` through `outputSink`. `gui exec` also requires `--detach`. The `skill_topic`, `snapshot_show`, and `snapshot_restore` tools print the returned text directly. A text tool's `exit 2` is a usage error on stderr. Local refusals make no request. Dispatch failures carry the existing message, hint, and reason fields when applicable, with exit 2 for usage and 1 for operational errors. With `--json` the error is an envelope on stdout. Human diagnostics go to stderr. The server maps a failed JSON tool's error object and omits partial results, such as the per-editor verdicts from `code exec --all`.

### Tool listings

`xk mcp tools [tool...]` lists tools in name order. The `TOOL`, `INPUTS`, and `DESCRIPTION` table lists required properties first in schema order and marks them with `*`, then lists optional properties alphabetically. A tool with no properties shows `-`. Descriptions use the first line with a 72-character limit. `--json` returns an envelope containing the endpoint, server name and version, and the tools with full descriptions, input schemas, and available annotations. Positional tool names filter either output form. A missing name is a usage error that lists the tools available at that endpoint.

`ListTools` checks the operation context before fetching and after processing each page. A repeated cursor is a protocol error, including cycles across multiple pages. SDK sending middleware rejects null tool entries before the SDK filters annotations.

### Tool calls and the JSON envelope

`xk mcp call <tool>` accepts a JSON object in `--input`, with `{}` as the default. `--input -` reads stdin. Both input forms are capped at 1 MiB and accept only JSON whitespace around the object (space, tab, line feed, and carriage return). Input validation precedes the request.

`CallTool` joins text blocks in wire order with newlines and returns the MCP `isError` flag and the number of omitted non-text blocks. `Result.Envelope` rebuilds the CLI document from that flag and the joined text.

| MCP result | CLI result |
|---|---|
| Success with valid JSON text | `ok:true` with the parsed JSON value, including `null`, in `result` |
| Success with other text | `ok:true` with the text as a JSON string in `result` |
| Error with a JSON object containing a string `message` | `ok:false` with `code`, `message`, and optional string `hint` and `reason`. The code is `usage` when supplied and `operational` otherwise |
| Error with other text | `ok:false` with code `operational` and the text as `message` |

The call prints one envelope from `RunE` through `outputSink` and reports omitted image blocks on stderr. Exit codes are 0 for success, 2 for usage, and 1 for operational errors. Server argument validation emits `{"code":"usage","message":…}`, which the call reports as exit 2. Flag parsing and positional validation errors before `RunE` use Cobra's stderr diagnostic. The listing uses the same error envelope with `--json` and prints diagnostics and hints to stderr in table mode.

### Deadlines and errors

`ConnectTimeout` bounds TCP dial to 5 s. `ListTimeout` bounds the listing to 15 s and `CallTimeout` is `mcp.ToolTimeoutCap + 5*time.Second` (50 s). A transport failure is classified for the failing request, so a dial refusal after successful discovery still yields `unreachable`. Typed Go errors name the endpoint and unwrap to their causes.

| Error | CLI outcome |
|---|---|
| `UnreachableError` for a transport failure without an HTTP response | Operational with reason `unreachable`. The hint names `xk hosts check <name>` for a `hosts.yaml` host, recommends checking the address and daemon for a URL, or points to `xk daemon status` for the local daemon |
| `TimeoutError` when the operation deadline passes after connecting | Operational with reason `timeout`. The message names the tool or `tools/list`, endpoint, and time limit |
| `UnknownToolError` for JSON-RPC `CodeInvalidParams` on `tools/call` | Usage with the server's message and a hint to run `xk mcp tools` with the same host selection |
| `ProtocolError` for other failures, including HTTP error responses and malformed listings | Operational with a hint that `xk url --mcp` on the target machine prints its endpoint |

## Design Decisions

### Action-enum policy rows require their flags on the parent command
**Decision**: `-L`, `--json`, `--before`, `--after` are persistent flags on `boardCmd`; children that do not use `--before`/`--after` reject them at run time as usage. `tab_web` uses the same placement — `--show`/`--json` are persistent on `tabWebCmd`, and the mutations that do not take `--show` reject it at run time as usage.
**Why**: `mcp.Resolve` looks flags up on the row's `Path` (the parent), and `BuildArgv` emits each arg where it sits in `Args` (the `board` row's flags sit first, so the argv stays `xk board -L s --after @3 reorder work @7 --json`), so every flag the row uses must parse on every child.
**Rejected**: a single leaf `board <action> …` command (loses per-verb help and contradicts the spec's "family like `tab`"); defining `--before`/`--after` on `reorder` only (fails the drift guard at startup).
*Introduced by*: 260911-u49l-rk-board-verb

### Three-tier `ResultJSON` parser
**Decision**: envelope (object with boolean `ok`) → bare JSON (interim) → text fallback.
**Why**: tier (b) keeps a verb's interim bare document readable and the proxy unchanged when the verb graduates to the `--json` envelope.
**Rejected**: `ResultText` for all seeded rows (loses `isError` from `ok:false` once envelopes land; forces a proxy edit per verb at graduation).
*Introduced by*: 260910-nuf6-rk-mcp-stdio

### Injectable `Config.Runner` and `Executor.Exe` fallback
**Decision**: `mcp.Config` accepts an optional `Runner` interface (`inProcessMCPRunner` in `cmd/xk/mcp.go` and `cmd/xk/serve.go`), defaulting to `Executor{Exe: cfg.Exe}` when `Runner == nil`.
**Why**: Production `xk mcp` and `/mcp` execute in-process against isolated `newRootCmd()` trees (inheriting the daemon's warm `stdioexec` worker pool and persistent `tmux -C` command pipe with zero `hexokit` child spawns), while executor and result unit tests in `internal/mcp` continue running against shell stubs without constructing a full Cobra CLI tree.
**Rejected**: Hard-coding subprocess execution in `mcp.Server` (forbids in-process dispatch) or deleting `Executor` (breaks shell-stub tests in `internal/mcp`).
*Introduced by*: 260910-nuf6-rk-mcp-stdio; 261216-zmj6-mcp-in-process-dispatch

### E2E builds the real binary
**Decision**: `go build` into `t.TempDir()` inside the E2E test.
**Why**: `CommandTransport` spawns the real `hexokit mcp` binary against an isolated `rk-test-` tmux server without routing MCP calls into the `go test` binary.
**Rejected**: test-binary re-exec with an env guard; a `just` recipe that pre-builds (couples the test to the runner).
*Introduced by*: 260910-nuf6-rk-mcp-stdio

### Tool-child isolation via `mcp.WithToolChild(ctx)` and `TMUX`/`TMUX_PANE` suppression
**Decision**: `Executor` strips `TMUX`/`TMUX_PANE` and sets `RK_MCP_TOOL_CHILD=1` on child processes; in-process `inProcessMCPRunner` wraps each call's context with `mcp.WithToolChild(ctx)`, and MCP-reachable `cmd/xk` handlers check `mcp.IsToolChild(ctx)` alongside `startedAsMCPToolChild` to refuse `--host`/non-self targets and treat `tmux.OriginalTMUX` and `TMUX_PANE` as empty.
**Why**: `xk serve` runs inside the `rk-daemon` tmux server with `tmux.OriginalTMUX` and `TMUX_PANE` populated in process memory; mutating process-wide environment variables per call races under concurrency and breaks daemon tmux awareness, whereas context propagation isolates each concurrent tool call cleanly.
**Rejected**: Scrubbing process env vars at daemon startup or mutating `os.Setenv`/`os.Unsetenv` per call (breaks daemon tmux awareness and races across goroutines); relying on schema validation alone (verbs with optional targets would fall back to ambient pane state).
*Introduced by*: 260910-nuf6-rk-mcp-stdio; 261216-zmj6-mcp-in-process-dispatch

### Own Origin guard over the SDK's and Go's cross-origin protection
**Decision**: `/mcp` is wrapped by the `internal/mcp` `OriginPolicy` allowlist middleware; `StreamableHTTPOptions.CrossOriginProtection` stays nil and Go's `http.CrossOriginProtection` is not used.
**Why**: `docs/specs/mcp.md` § Transports names `Origin == Host` as defending nothing under DNS rebinding; both the SDK option (deprecated) and Go's `Check` pass on exactly that comparison, and Go's exempts `GET` — which is the SSE stream.
**Rejected**: `http.NewCrossOriginProtection()` with `AddTrustedOrigin` (still falls open on `Origin == Host` before consulting the trusted set); the SDK's `enableoriginverification` debug knob (same fail-open, and a `MCPGODEBUG` env is not a design).
*Introduced by*: 260911-cl9j-mcp-http-route

### SDK localhost protection disabled
**Decision**: `StreamableHTTPOptions.DisableLocalhostProtection` is `true`; no Host-based check runs on `/mcp`.
**Why**: the SDK guard 403s any request that arrives on a loopback local address with a non-loopback `Host` — exactly every request a reverse proxy (`tailscale serve` → `127.0.0.1:<port>`) forwards, the default deployment. `Host` is never a trustworthy reference (spec § Transports); under rebinding the session-opening `POST` carries the attacker's `Origin` (403 from `originGuard`) and a session-less `GET` is inert (400).
**Rejected**: a `Host` allowlist wrapper (reintroduces `Host` as a reference and duplicates `originGuard`); binding the daemon to the tailnet address (changes the deployment posture for one route).
*Introduced by*: 261007-vqkk-mcp-endpoint-tailscale-serve-settings

### Displayed endpoint derives from the browser origin
**Decision**: the Settings row and palette entry show `window.location.origin + "/mcp"`.
**Why**: the frontend's API calls are relative, so the page origin is exactly the address that reached the daemon from this device, through any proxy.
**Rejected**: `xk url --mcp`'s bind-derived origin (`127.0.0.1` — wrong off-box); server-side reconstruction from `Host`/`X-Forwarded-*` (depends on what each proxy forwards).
*Introduced by*: 261007-vqkk-mcp-endpoint-tailscale-serve-settings

### Stateless transport
**Decision**: `Stateless: true`, no `SessionTimeout`, no `EventStore`; `GET` and `DELETE` stay bound and the SDK answers them 405.
**Why**: ChatGPT reaches `/mcp` through OpenAI's `tunnel-client` speaking MCP `2026-07-28`, which sends `tools/call` with no `initialize`. The SDK rejects that version on a stateful handler (`400 protocol version "2026-07-28" is only supported on stateless HTTP servers`). The static tool table never pushes anything over a `GET` stream, so stateful mode bought nothing but per-session memory. Keeping `GET`/`DELETE` bound stops them falling to the SPA catch-all.
**Rejected**: the earlier stateful transport with a 30-minute idle timeout (400s every `2026-07-28` request); two handlers routed by protocol version (two transports serving one static table).
*Supersedes*: the stateful decision from 260911-cl9j-mcp-http-route

### Setter-injected handler; the route is always registered
**Decision**: `api.Server.SetMCPHandler` carries the handler across the `cmd/xk` → `api` boundary; `/mcp` is registered unconditionally and answers `503 {"error":"mcp transport not configured"}` until set.
**Why**: `api` cannot import `cmd/xk`'s `rootCmd`; the setter mirrors `SetVersion`/`SetUpdateChecker`; an unregistered route would fall to the SPA catch-all's 404, indistinguishable from a pre-route daemon for the doctor `mcp route` row.
**Rejected**: passing the handler into `NewRouterAndServer` (signature churn for `NewRouter` callers and tests); building the MCP server inside `api` (needs the Cobra tree).
*Introduced by*: 260911-cl9j-mcp-http-route

### Allowlist derived once at start
**Decision**: `DeriveAllowedOrigins` folds the bind host, `os.Hostname()`, `net.InterfaceAddrs()`, and a best-effort `tailscale status --json` self-identity into `http://…:<RK_PORT>` entries at daemon start.
**Why**: the spec names the tailnet hostname and IP as inputs without a derivation; interface enumeration yields the tailnet IP without the binary, and only the MagicDNS FQDN needs the bounded probe; the daemon's own addresses are startup facts.
**Rejected**: a config key listing origins (Constitution VII — convention over configuration; the spec defines none); re-deriving per request (a subprocess on the hot path).
*Introduced by*: 260911-cl9j-mcp-http-route

### The doctor route row keys on the SDK's session-less 400
**Decision**: `mcp route` is always `OK: true`; a bare `GET /mcp` answering `400 … Mcp-Session-Id` is the mounted signature.
**Why**: the `code-server`/`gui` rows set the posture that a not-running or older daemon is a state, not a dependency failure; the `mcp` drift-guard row remains the verdict flipper for real defects; the probe opens no MCP session.
**Rejected**: a full `initialize` handshake (heavier, and leaves a session to `DELETE`); a verdict-flipping row (a stopped daemon would fail doctor).
*Introduced by*: 260911-cl9j-mcp-http-route

### No full-daemon E2E for the transport
**Decision**: `/mcp` is tested with `httptest.NewServer` plus the SDK's real `StreamableClientTransport` against the stub executor, plus router-level and doctor-level unit tests; no test starts `xk serve`.
**Why**: the httptest handler is the exact handler the daemon mounts; starting `xk serve` in a test would drag in the collectors, the tmuxctl supervisor, and a port for no additional coverage of this surface.
**Rejected**: a full-daemon E2E (a heavyweight harness covering wiring the unit tests already assert).
*Introduced by*: 260911-cl9j-mcp-http-route

### The Constitution IX exception lives in the constitution text
**Decision**: the scoped `/mcp` `POST`+`GET`+`DELETE` exception is recorded in `fab/project/constitution.md` § IX itself (version 1.12.0), not only in the specs.
**Why**: a literal reading of IX (`PUT`, `PATCH`, and `DELETE` SHALL NOT be used) otherwise contradicts the merged design in `docs/specs/mcp.md` § Transports and `docs/specs/api.md` § MCP; the recorded exception is transport-scoped, grants nothing to `/api/*`, and leaves the CORS allowlist at `[GET, POST, OPTIONS]`.
**Rejected**: spec-only recording (the constitution stayed literally inconsistent with the specs it governs).
*Introduced by*: 260911-cl9j-mcp-http-route

### Template enum mirrored in `internal/mcp`, pinned by a `cmd/xk` test
**Decision**: `operatorTemplateIDs` is hard-coded in `policy.go`; `cmd/xk/mcp_test.go` asserts it equals the ids of `api.OperatorTemplateList()`.
**Why**: `internal/mcp` must not import `rk/api` — the daemon's `/mcp` route mounts `mcp` inside `api` (`api → mcp`), so `mcp → api` would close an import cycle. A closed enum gives the model the template set in-schema.
**Rejected**: a free-form pattern with verb-side rejection (the model would guess ids); a registration hook from `api` into `mcp` at init (hidden coupling).
*Introduced by*: 260911-sjs1-rk-operator-request-verb

### Receipts derive from the report word, not the engine
**Decision**: `runMuxSend` builds the `--json` receipt from the `report` variable it already computes plus the sentinel error type it already branches on; `inject.Engine.Send` still returns only `error`.
**Why**: the spec fixes `result` to `report`/`target`/`server`/`enter`, all derivable in the verb; the CLI-single-contract rule and the agent-messaging evidence vocabulary forbid a second source.
**Rejected**: returning an evidence struct from the engine (touches the daemon's `/send` adapter for no consumer).
*Introduced by*: 260911-i2vm-cli-send-await-receipts

### Structural 40 s clamp via a schema default
**Decision**: the `await` tool's `timeout` input is bounded 1–40 with the policy-row `Default "40"` emitted as `--timeout 40` when absent; `Arg.Default` is a generic field surfaced as the JSON-schema `default`.
**Why**: an absent `--timeout` means 300 s, which would hit the proxy backstop and report a timeout error instead of the spec's `running` + `call again`.
**Rejected**: a runtime clamp in the server handler (a second place that knows the cap); making `timeout` required (a worse model UX).
*Introduced by*: 260911-i2vm-cli-send-await-receipts

### Conditional literals and one-of live in the policy model
**Decision**: `Arg.When` gates a literal on an input's presence; `Row.OneOf` is validated by `ValidateArgs` before exec.
**Why**: `answer` is one tool covering `--answer <message>` and `--key <k>`; the verb's payload-XOR would also reject bad calls, but the model should see the schema-level message first, and the same one-of shape serves later rows with alternative target inputs.
**Rejected**: two tools (`answer` + `key`) — the spec names one and forbids more action enums; a hand-written handler for `answer` (breaks the mechanical-proxy rule).
*Introduced by*: 260911-i2vm-cli-send-await-receipts

### `gone` is `ok:false` under the envelope
**Decision**: under `--json`, `gone` (exit 1) is an error document with `reason:"gone"`; for `send --await` the delivered fact rides the hint.
**Why**: the envelope's "`ok` mirrors the exit code" rule is normative and the exit code is 1.
**Rejected**: `ok:true` with `report:"gone"` (would break the exit-code mirror).
*Introduced by*: 260911-i2vm-cli-send-await-receipts

### Success receipts via `JSONResult`; failure envelopes via `execute()` and `inProcessMCPRunner`
**Decision**: a mutating verb under `--json` calls `sink.JSONResult(receipt)` on its success path only; every `return err` gets its `{"ok":false,"error":{…}}` document from `execute()`'s and `inProcessMCPRunner`'s central `jsonErrorEnvelope` writer (a `--json` command that wrote nothing to stdout), so no verb hand-formats an envelope at any return. `riff` and `operator` emit `sink.JSONError` explicitly inside `reportRiffExitCode` and return a typed `*exitCodeError` (wrapped in `envelopedError` under `--json`) rather than calling `os.Exit` inside `RunE`.
**Why**: one failure writer for the whole CLI (spec § Envelope: verbs never hand-format it) keeps subcommands safe for in-process MCP dispatch while preserving exact exit codes in `execute()` and `inProcessMCPRunner`.
**Rejected**: a per-verb `jsonRunE` RunE wrapper (duplicated the central writer) or `os.Exit` inside `RunE` (terminates the host process during in-process MCP execution).
*Introduced by*: 260911-fr5t-cli-spawn-and-steer-receipts; 261216-zmj6-mcp-in-process-dispatch

### `tab_web` follows the `board` action-enum shape
**Decision**: `tab_web` is one row on path `tab web` with `action` as positional 1, `--show`/`--json` persistent on the parent, a `Format`-rendered composite positional for `@N/web/<n>`, and per-action requirements enforced by the verb.
**Why**: `board` already established the shape; a variant model would be a second mechanism for the same thing.
**Rejected**: `Row.Actions`/`ActionVariant` (duplication); four tools (spec Principle 3 forbids).
*Introduced by*: 260911-fr5t-cli-spawn-and-steer-receipts

### `riff` gains `-L`/`--session`/`--repo`
**Decision**: three optional CLI flags onto the engine's existing `Server`/`Session`/`RepoRoot` seams; the MCP row requires `server` and `repo`.
**Why**: the MCP executor strips `$TMUX` and runs from the ssh landing directory, so the spec's `riff` tool is unsatisfiable without explicit targeting (D8).
**Rejected**: deferring `riff` (leaves the Spawn intent's flagship tool unshipped); tool-side `$TMUX`/cwd injection (a bypass, spec Principle 1).
*Introduced by*: 260911-fr5t-cli-spawn-and-steer-receipts

### Value-preserving `mcp.OriginPolicy.WithDynamicOrigins`
**Decision**: Add an optional `extra func() []string` field to `mcp.OriginPolicy` via `WithDynamicOrigins(fn func() []string) OriginPolicy`.
**Why**: Keeps `OriginPolicy` a backwards-compatible value type so every existing `NewOriginPolicy` caller and test stays untouched while allowing `xk serve` to feed `tsnet`'s live `ready` FQDN origin dynamically with zero restart.
**Rejected**: Replacing `OriginPolicy` with a mutex-backed pointer struct (forces churn across all call sites and tests) or recreating the entire MCP HTTP handler on every `tsnet` state transition.
*Introduced by*: 261212-xt9x-embedded-tsnet-substrate

## Operator-led change bootstrap

`new_server` proxies one `xk mux new <name> [--ephemeral] --json` child. Its required name is bounded to 1–64 letters, digits, underscores or hyphens; a live collision refuses and the spawn is not idempotent. Persistent is the default for durable project work. `operator` now exposes optional absolute `dir`, forwarded to the existing CLI: repo-local configuration applies to a new launch, while an existing singleton is returned without relocation. `xk skill change` ships the dedicated-server → operator → worker worktrees → integration branch → PR → authorized merge workflow. The core MCP instructions include its bootstrap, and committed embeds remain byte-identical to the canonical topic.
