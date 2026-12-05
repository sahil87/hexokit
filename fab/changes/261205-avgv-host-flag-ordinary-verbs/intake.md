# Intake: `--host` on ordinary verbs

**Change**: 261205-avgv-host-flag-ordinary-verbs
**Created**: 2026-12-05

## Origin

One-shot `/fab-new` invocation, no prior discussion in the session:

> Execute step G4 (--host on ordinary verbs) of the plan at fab/plans/sahil/26-12-05-conductor-groundwork.md (repo-relative; on main since e731288a). Read the whole plan first: Decisions already taken binds you and is not reopened at intake. The step Proposed design is a proposal: at intake, confirm or change it, and record in the intake how each Settle at intake point was settled and why. The companion file fab/plans/sahil/26-12-05-conductor.md is a design record for context only, not a plan to execute. Then implement only the G4 section. It builds on G3 (the MCP client), which your branch already carries.

The plan is `fab/plans/sahil/26-12-05-conductor-groundwork.md`. It has four steps (G1 one-shot timer, G2 plan-complete reporting, G3 MCP client, G4 `--host` on ordinary verbs). **This change is G4 only.**

The user delegated the intake decisions. The plan's proposed design was checked against the code on this branch and each point below is marked confirmed or changed, with the reason. No question was put to the user.

### Where this branch stands

G3 is not on `main` yet: it is draft PR #1292, branch `261205-f90x-rk-mcp-client`, tip `a9d107ae`, based on `main` at `3476b1f2`. The worktree for this change started on an older `main` that carried neither the plan nor G3, so before the intake its branch was fast-forwarded to the G3 tip (it was clean and had no commits of its own). **This change is stacked on G3.** Its diff is measured against the G3 branch, not `main`, until #1292 merges.

### Decisions the plan already took (binding, not reopened)

| Decision | Choice |
|---|---|
| Wire between machines | MCP over HTTP, not SSH |
| Auth | None. Fenced by the tailnet. This change adds no auth and sends no identity |
| Who holds the MCP connection | `rk`, not the agent harness |
| Events, not polling | Not touched by G4 |

### How the two "Settle at intake" points were settled

| # | Point | Settled | Why |
|---|---|---|---|
| 1 | Is envelope-only output acceptable for v1, or should `--host` refuse without `--json`? | **Changed from the proposal: refuse without `--json`** on every verb whose tool returns JSON. The three text tools print their text, as they do locally. | See § 4. In short: the proposal makes `--host` silently change what a command prints, and it makes the planned follow-up (human tables drawn from a remote result) a breaking change. Refusing keeps the bare form free for that follow-up, and relaxing a refusal later breaks nobody. The plan's own example already passes `--json`. |
| 2 | How does `--host` relate to `RK_HOST` / `RK_PORT`? | **Confirmed: unchanged, documented as a different door.** | See § 7. `RK_HOST` / `RK_PORT` say where *this machine's* daemon listens and where local verbs find it. `--host` names *another machine* and sends the whole verb there over MCP. Neither reads the other. |

The rest of the proposed design is confirmed, with the details and the small additions recorded in § What Changes and § Assumptions.

## Why

Since G3, `rk` can call another machine's `/mcp`, but only in MCP's own vocabulary: `rk mcp call panes --host build-1 --input '{"server":"work"}'`. An agent or a person who knows `rk mux panes -L work --json` has to look up a second name (`panes`), a second argument spelling (`server`, not `-L`), and write JSON by hand. The Conductor design has an agent on one machine reading another machine's inventory, starting an operator there and handing it work; every one of those is an `rk` verb the agent already knows.

With `--host`, the same command line runs over there:

```
rk mux panes -L work --json --host build-1
```

If this is not built, every cross-machine call goes through `rk mcp call` and the agent's prompts carry the tool-name and JSON-input mapping, which is exactly the table `internal/mcp` already holds.

The approach is the one the plan fixed: `--host` does not add a remote shell or a new door. `rk` finds the MCP policy row for the command, turns the parsed command line back into that tool's input, and calls the tool through G3's client. A command with no row cannot be run remotely. The allowlist stays the only boundary.

## What Changes

### 1. A persistent root flag: `--host <name|url>`

- Declared on `rootCmd.PersistentFlags()` in `app/backend/cmd/rk/root.go`, beside `--quiet`. Every command inherits it and it appears under Global Flags in every `--help` and in `rk help-dump`.
- **When it is set, the command does not run on this machine.** Cobra still parses the flags and validates the argument count exactly as for a local run, so `--help`, `--version`, an unknown flag, a wrong argument count and a flag-group violation behave as they do today. After that, instead of the command's own `RunE`, `rk` dispatches the invocation to the remote machine (§ 2 to § 5).
- **When it is not set, nothing changes** for any command.
- The name is free: `rk code exec` and `rk code commands` renamed their `--host` to `--editor` on `main` (#1289), and `docs/specs/cli-layering.md` already says "The name `--host` is reserved for the root flag".
- `rk mcp tools` and `rk mcp call` (G3) each declare a local `--host` today. **Remove those two local flags; both verbs read the root flag instead.** Their behaviour does not change: with `--host` they call that machine, without it they call the local daemon's `/mcp`. These two verbs are the client itself, so the dispatch never applies to them.
- Flag help text (the contract is the two facts, wording may be tuned): `Run this command on another machine over MCP: a registered remote name or an http(s) URL. Not the daemon's bind address (that is RK_HOST)`.
- `--host` may sit anywhere Cobra accepts a persistent flag: `rk --host b mux panes …`, `rk mux --host b panes …`, `rk mux panes … --host b`. Verbs that pass arguments through (`code exec`, `gui exec` after `--`) need it before the passed-through part, like any other flag of theirs.

**Host resolution is G3's resolver, unchanged** (`resolveMCPHost` in `cmd/rk/mcp_client.go`), called with "supplied":

| `--host` value | Endpoint |
|---|---|
| `http://…` or `https://…` | Used as given. An empty path or `/` becomes `/mcp`. Embedded credentials are rejected |
| A bare name | Looked up in the `rk remote` store (`remote.File.Find`, then `Origin()` + `/mcp`): the remote's local tunnel port, so an SSH-only host is reached through its tunnel |
| An unknown name | Usage error (exit 2) listing the registered remotes and showing the `http://<name>:6123` form |
| Empty string | Usage error |

The host list pushed by the client (Conductor K7) is a third source later and is out of scope.

### 2. Finding the row for a command

The dispatch works from the command Cobra executed: its path without the root name (`"mux panes"`), its parsed flags, and its positional arguments.

1. **Exact path.** The candidate rows are the rows of `mcp.Table` whose `Path` equals the command path. Two rows share `mux send` (`send` and `answer`); every other path has one row.
2. **Action-enum parent.** If no row matches exactly, a row whose `Path` is the *parent* path matches when its first positional input has an `Enum` containing the child's name. The child name becomes the first positional. This covers the two rows that sit on a parent command: `board` (`rk board pin main @3` → `action=pin`) and `tab_web` (`rk tab web add @3 <url>` → `action=add`). `rk tab web ls` has its own exact row and is matched by rule 1. `rk operator track …` does not match the `operator` row, because that row has no positional enum.
3. **No row.** A usage error (exit 2), no request made:

   ```
   --host: "daemon status" cannot run on another machine (no MCP tool runs it)
   Hint: rk mcp tools --host build-1
   ```

   For `rk serve` and bare `rk` (which defaults to serve), the message SHOULD add one sentence: `--host names another machine; to change where this daemon listens set RK_HOST / RK_PORT`. This is the place a person most likely types `--host` meaning the bind address.

**Choosing between two rows on one path.** A row *covers* the invocation when every flag the user set is either one of the row's `Flag` inputs or one of its flag-shaped `Literal`s. Take the first covering row, in table order, whose inverted input passes validation (§ 3). If no covering row validates, report the first covering row's error. If no row covers, the error names the flag no row exposes. Worked through for `mux send`:

| Typed | Row | Why |
|---|---|---|
| `rk mux send %3 "hi" -L w --json` | `send` | Both cover; `send` validates first |
| `rk mux send %3 "yes" --answer -L w --json` | `answer` | `send` has no `--answer` |
| `rk mux send %3 --key Enter -L w --json` | `answer` | `send` has no `--key` |
| `rk mux send %3 "hi" --force -L w --json` | none | `--force is not available over --host` |

### 3. Turning the command line back into a tool input (`internal/mcp`)

A new function in `app/backend/internal/mcp`, beside `BuildArgv` in `exec.go`, is the inverse of `BuildArgv`: given a row and what Cobra parsed, it returns the tool's input object (and the stdin text, if the row carries one). It is pure apart from reading stdin when asked to. `internal/mcp` already imports Cobra and pflag for the drift guard (`schema.go`), and `lookupFlag` there already finds a row's flag on a command by long name or shorthand.

Suggested shape (names may be adjusted at apply; the behaviour is the contract):

```go
// Invocation is what the CLI parsed for one command line.
type Invocation struct {
    Cmd   *cobra.Command // the executed command, flags parsed
    Args  []string       // positionals after flag parsing (child name prepended for an action-enum parent row)
    Stdin io.Reader      // read only when the row carries a stdin input and the CLI names "-"
}

// InvertArgv rebuilds the tool input BuildArgv would need to produce this
// command line. The error is a usage-class message naming the flag or input.
func InvertArgv(row Row, inv Invocation) (map[string]any, error)
```

Rules, one per kind of `Arg`:

| Row arg | Inverse |
|---|---|
| `Flag` input | If the flag is `Changed` on the command, set the input from its value: Boolean → `true`/`false`; Integer → number; String → the flag's string value; StringArray → the flag's slice (`pflag.SliceValue.GetSlice()`). A String input on a repeatable flag (`answer`'s `key` on `--key`) takes the single element; two or more is a usage error (`only one --key over --host`). If the flag is not `Changed`, the input is absent. `Default` needs no inverse: the remote `BuildArgv` adds it |
| `Positional` input | The k-th CLI positional goes to the k-th positional arg in the row's order. A StringArray positional takes all that remain. An Integer positional is parsed; a non-number is a usage error. More CLI positionals than the row has is a usage error |
| `Positional` with `Format` | Parse the token with the template run backwards: `{name}` captures an input, `[…]` is an optional segment. `{window}[/web/{slot}]` reads `@3` as `window=@3` and `@3/web/2` as `window=@3, slot=2`. Integer inputs are converted. A token that does not fit is a usage error |
| Flag-shaped `Literal` (`--json`, `--detach`, `--answer`) | Consumes the flag of that name. **An unconditional one must have been typed** (§ 4). A conditional one (`When`) must have been typed exactly when its input is present |
| `Literal` `--` | Nothing to do. Cobra consumed it if typed, and the remote `BuildArgv` adds it |
| `Literal` `-` with `Row.Stdin` | The CLI positional in that slot carries the stdin input: literal text is the value itself; `-` means read it from stdin (capped at 1 MiB, the same limit as `rk mcp call --input -`; larger is a usage error). Absent means the input is absent |

After the walk, every flag the user set must have been consumed, except the root's own persistent flags (`--host`, `--quiet`), which are local modifiers. A leftover flag is a usage error:

```
--host: --force is not available over --host (the send tool does not expose it)
Hint: rk mcp tools send --host build-1
```

Then the input is validated on this machine with the existing `mcp.ValidateArgs(row, input)`, so a missing required input, a pattern or enum miss, an out-of-range integer and a `OneOf` violation fail in milliseconds with no request made. The remote validates again and stays the authority; when the two machines run different versions, `rk mcp call` is the way to send an input this binary's table does not know.

**What the remote runs is what you typed.** That is the property the whole inverse serves: `BuildArgv(row, InvertArgv(row, parse(argv)))` equals `argv` (in the row's canonical order). Two consequences are deliberate and must be documented:

- **The row's defaults and bounds apply.** `rk mux await %3 -L w --json --host b` waits 40 seconds, not the local default of 300, because the `await` tool emits `--timeout 40` when the input is absent and rejects anything above 40 (the server's 45-second cap). `rk mux inventory --json --host b` gets `--limit 500`.
- **A flag the tool does not expose is refused, never dropped.** `--force`, `--no-enter`, `--await` on `mux send`; `--cmd` on `riff`; `--out`, `--scale`, `--window` on `gui shot`.

### 4. Output and exit code (Settle point 1)

**Settled: over `--host` a command prints exactly what its tool returns, in the form the same command prints locally, and refuses the forms it cannot produce.**

| Row | Over `--host` |
|---|---|
| Returns JSON (the row has a `--json` literal; 31 of 34 rows) | `--json` is **required**. stdout is exactly one `--json` envelope, rebuilt by G3's `Result.Envelope()` and written through the sink in `cmd/rk/output.go`. Without `--json`: usage error (exit 2), no request made |
| Returns text (`skill_topic`, `snapshot_show`, `snapshot_restore`; their verbs have no `--json`) | stdout is the text, unchanged. On a tool error the message goes to stderr |
| Returns an image (`gui_shot`) | Call-only (§ 5) |

```
$ rk mux panes -L work --host build-1
--host: mux panes prints JSON only over --host; add --json
$ echo $?
2
```

The same rule covers the other fixed flag in the table: `rk gui exec xterm --json --host b` is refused with `gui exec over --host always starts the program detached; add --detach`, because the `gui_exec` tool always passes `--detach` and the foreground form cannot run there.

Why this replaces the proposal ("the JSON envelope, with or without `--json`"):

1. **`--host` would otherwise change a command's output format by itself.** `rk mux panes -L work` prints a table; adding `--host b` would print JSON. A flag that says *where* should not also decide *what shape*.
2. **It keeps the follow-up additive.** The plan names "redrawing human tables from a remote envelope" as a follow-up. If the bare form printed an envelope in v1, that follow-up would change the output of a published command. If the bare form is refused in v1, the follow-up only makes a refused command work.
3. **Relaxing later breaks nobody; tightening later would.** This is the reversible choice.
4. **The cost is one flag**, on a surface whose main users are agents that should pass `--json` anyway. The plan's own G4 example is `rk mux panes -L work --json --host build-1`. The error names the fix.
5. With it, the rule in § 3 has no exception: the remote runs exactly the command line that was typed.

**Exit code mirrors the envelope**, the same rule G3 uses and `docs/specs/mcp.md` § Envelope sets for every verb: `ok:true` → 0; `error.code == "usage"` → 2; otherwise 1.

**Where errors go.** Dispatch errors happen at or after `RunE` entry, so they follow the existing envelope boundary rule in `root.go` / `output.go`: when the command was run with `--json`, the failure is an `ok:false` envelope on stdout (with `hint` and `reason` where there is one, through `sink.JSONError`, as `writeMCPError` already does); otherwise the message and hint go to stderr. Transport failures reuse G3's `mcpClientError` mapping unchanged:

| Case | Class / exit |
|---|---|
| No row for the command; flag not exposed; `--json` or `--detach` missing; `-L` missing (§ 6); local validation failure; unknown host name; call-only tool (§ 5) | usage / 2, **no request made** |
| Host unreachable | operational / 1, reason `unreachable`, hint `rk remote connect <name>` for a registered remote |
| No answer within 50 s | operational / 1, reason `timeout` |
| Endpoint is not an MCP server | operational / 1 |
| The remote does not have the tool (older `rk` there) | usage / 2, hint `rk mcp tools --host <h>` |
| The remote verb failed | whatever its envelope says |

### 5. The call-only list

The plan: every row must either round-trip or be on "an explicit call-only list reachable through `rk mcp call`". The list is a named, commented set in `internal/mcp` next to the inverse, one line of reason per entry. A row on it is refused over `--host` with a usage error whose hint is the working command:

```
--host: gui shot is not available over --host (its result is an image, which this client does not save)
Hint: rk mcp call gui_shot --host build-1
```

At intake the list has two entries:

| Tool | Reason |
|---|---|
| `gui_shot` | Its result is an image block plus a `path` on the *other* machine. `internal/mcpclient` drops image blocks (G3), so `--host` would print a path that does not exist here. Saving the image locally is G3's stated follow-up |
| `riff` | `--skill` is a custom pflag value (`paneFlag` in `cmd/rk/pane_spec.go`) shared with `--cmd` and filled through an argv pre-processor; its values cannot be read back per flag the way the inverse reads every other flag |

Every other row inverts, including the two the plan singled out: `tab_web`'s `Format` positional (inverted, § 3) and `answer`'s `OneOf` (enforced by `ValidateArgs`). Apply may take a tool *off* the list if it finds a small, clean inverse. Adding one needs its reason in the list and passes through the test in § 8.

### 6. `-L` is required where the row takes a server

Confirmed from the plan. Locally, `rk mux panes` inside a pane means "my server", read from `$TMUX`. The remote executor strips `$TMUX`, so an omitted server there means the tmux server named `default` (`docs/specs/mcp.md` § Target rule). The same command line would silently address a different server. So over `--host`:

- A row with an optional input mapped to the `-L` flag requires `-L`. Without it: usage error, no request made: `--host: mux panes needs -L <server> over --host (another machine has no "own server" to infer)`.
- Two exceptions, each with its reason in a small function beside the inverse:
  - `inventory`: an omitted server has its own meaning there, "discover all live servers", and that is how you find the names to pass.
  - `board` with `action=show`: listing boards involves no server. `pin`, `unpin` and `reorder` still require `-L`.
- Rows where the server is already required (`riff`, `operator`) or is a positional (`snapshot_list`, `snapshot_show`, `snapshot_restore`, `new_server`) need no rule.

The same reasoning already holds for panes and windows without new code: a verb that defaults to its own pane or tab locally has that input marked required in its row, so `rk tab show --json --host b` fails local validation with `missing required argument "window"`. The message SHOULD carry the explanation once: `another machine has no own pane or tab to default to`.

### 7. `RK_HOST` / `RK_PORT` (Settle point 2)

**Settled: unchanged.** They remain what `resolveOrigin` (`cmd/rk/origin.go`) and `config.Load()` say they are: where this machine's daemon binds, and where a local verb that goes through the daemon's HTTP API finds it.

- With `--host` set, this machine does not read them for the call. The remote verb runs under the remote daemon's environment and finds its own daemon by its own rules.
- With `--host` unset, nothing about them changes.
- They are not the env form of `--host`, and `--host` is not the flag tier of `RK_HOST` in the `default < config.yaml < env < flag` cascade. The names are close enough that this must be written down in three places: the flag's help text, the spec's Client section, and the README's daemon-binding paragraph.
- One-line comparison for the docs: `RK_HOST=10.0.0.5 rk board show` asks the daemon at 10.0.0.5 through its HTTP API, from this machine, for the verbs that use that API and nothing else. `rk board show --json --host build-1` runs the whole verb on build-1 through its MCP allowlist.

### 8. How the dispatch hooks in (`cmd/rk`)

Requirements (the mechanism is apply's to choose within them):

1. It works when the tree is run through `execute()` and when tests call `rootCmd.Execute()` directly.
2. Cobra parses flags and validates arguments once, exactly as for a local run. No second parse: several flags are slices, and parsing twice appends twice.
3. With `--host` set, the command's own `RunE` / `Run` never runs.
4. **Exempt, always local:** `rk mcp tools` and `rk mcp call` (they consume `--host`), and the machine-invoked contracts that must never gain a failure path: both `agent hook` instances (the family member and the permanent `agent-hook` root alias; Claude Code treats a hook exit 2 as blocking) and the `tmux-guard` alias.

Suggested mechanism: after every `init()` has run, walk the command tree once and wrap each runnable command's `RunE` (and `Run`, if any command uses it) with a function that calls the dispatcher when the root flag is `Changed` and the original otherwise. `root.go`'s `init()` is too early for this: children attach in their own files' `init()`, which is why the existing `usageArgs` loop covers direct children only. The walk therefore has to be idempotent and triggered at execute time. Only one command in the tree has a `PersistentPreRunE` (`desktop`, a platform check, and `desktop` is a never-tool), and `riff` has a `PreRunE` that only post-processes argv; neither does local work that matters before a refusal.

New file by the family naming: `cmd/rk/host_dispatch.go` (dispatcher, row lookup, output), with `host_dispatch_test.go`. The inverse and the call-only list live in `internal/mcp` (`exec.go` or a new `invert.go`) with their own tests.

No policy row is added, removed or changed. `neverTools` is untouched. The server side of `internal/mcp` (`Resolve`, `BuildArgv`, `ValidateArgs`, `MapResult`, the HTTP handler) is read, not modified.

### 9. Tests

- **`internal/mcp` (unit, synthetic rows and a small Cobra tree, as `schema_test.go` does):** one case per inverse rule in § 3: each flag type; the single-element rule on a repeatable flag; positional order; an array positional taking the rest; an integer positional; the `Format` inverse for both shapes and a token that does not fit; an unconditional literal typed and not typed; a `When` literal in both states; the stdin slot as text, as `-`, absent, and over the cap; a leftover flag; root persistent flags ignored.
- **`cmd/rk`, the plan's table walk over the real `mcp.Table`:** for every row, a sample input → `argv := BuildArgv(row, sample)` → parse `argv` on the real `rootCmd` tree → `InvertArgv` → `BuildArgv` again → equal to `argv`. A row with no sample must be on the call-only list; every call-only name must be a real tool; a row that is neither fails the test. A row added to the table later therefore forces a decision. Sample values for the `duration`-typed flags (`cron add --every|--idle-every|--in|--min|--max`, `cron mute --for`, `code exec --timeout`) use the canonical form pflag prints (`1h0m0s`), since the flag's value is read back after parsing. Follow the flag-reset idiom the existing tests use (`resetRootFlagState` in `root_test.go`, `resetFlagChanged` in `mux_send_test.go`): flag variables are package globals and persist between `Execute` calls.
- **`cmd/rk`, end to end, G3's pattern:** the real `mcp.Server.HTTPHandler` over the default table in `httptest`, with a stub executable that records its argv and stdin and prints a canned envelope (`serveMCPCommands` / `runMCPCmd` in `mcp_tools_test.go` are the starting point). Driven through the Cobra verbs with `--host <httptest URL>`:
  - `rk mux panes -L work --json --host <url>`: the stub received `mux panes -L work --json`; stdout is the envelope; exit 0. The same with `--host` first and in the middle.
  - `rk mux send %3 "hi" -L w --json` and `rk mux send %3 - -L w --json` with stdin: the stub received `mux send -L w %3 - --json` and the text on stdin. `--answer` and `--key` select the `answer` tool.
  - `rk board pin main @3 -L w --json` and `rk tab web rm @3/web/2 -L w --json`: the action-enum parent rows and the `Format` inverse, checked by the stub's argv.
  - `rk skill mux --host <url>`: stdout is the stub's text, not an envelope.
  - A stub that prints an `ok:false` usage envelope: exit 2 with the same error object.
  - Each "no request made" case in § 4's table, asserted with a request counter on the handler: no row (`daemon status`), `--json` missing, `-L` missing, `inventory` and `board show` *without* `-L` going through, a flag not exposed, a call-only tool with the `rk mcp call` hint, an unknown host name listing the registered remotes.
  - An unreachable endpoint: exit 1, `reason:"unreachable"`.
  - `--help` with `--host`: help prints, no request.
  - `rk mcp tools --host <url>` and `rk mcp call … --host <url>` still pass G3's tests reading the root flag, and both still reach the local daemon when `--host` is omitted.
  - The command's own `RunE` did not run: `rk status --json --host <url>` returns the stub's document.
- **Existing tests that will move:** `rk help-dump` output and any help text pinned by test gain the global flag (`help_dump_test.go`, `TestMCPClientHelpDump`); the G3 tests that reset the two local `host` flags reset the root flag instead.

Run with `just test-backend` (8 to 10 minutes on this shared machine; do not edit source while it runs), then `just lint` and `just build`. The frontend is untouched, so the frontend type-check and e2e gates do not apply.

### 10. Documentation that ships with the flag

The plan's surfaces, checked against `shll standards` (Constitution § Toolkit Standards): principle 3 (help is a published contract: the flag appears in `help-dump` by construction), principle 4 (each refusal says what failed, why, and the next command), principle 2 (stdout stays one document or the tool's text), principle 10 (the skill bundle).

- **`docs/specs/mcp.md` § Client:** a subsection for `--host` on ordinary verbs: the row lookup, the inverse and the "what you typed is what runs" property, required `--json`, text rows, the call-only list and why each entry is on it, required `-L` and its two exceptions, the row's defaults and bounds (the `await` 40-second example), version skew, and the `RK_HOST` / `RK_PORT` paragraph. Update the sentence describing `--host` on `rk mcp tools|call` to say it is the root flag.
- **`docs/specs/cli-layering.md`:** the root flag in the root-surface description; the `mcp` bullet (line 81) points at it. The `--editor` row already says the name is reserved for the root flag.
- **`docs/site/skill.md`** (the core bundle, 122 of a 150-line budget enforced by test): extend the existing `rk mcp tools|call --host` capability line so it also says an allowlisted verb takes `--host <name|url>` with `--json` and an explicit `-L`. Keep it to the one line if possible.
- **`docs/site/skill/mux.md`** (`rk skill mux`): a short section with two or three examples (`inventory`, `panes`, `send`) and the three rules an agent trips on (`--json`, `-L`, no own pane).
- Run `scripts/sync-skill.sh` after either skill edit; `TestSkillEmbedMatchesCanonical` fails otherwise.
- **`README.md`:** one short entry for the global flag near the command table, and one sentence in the `RK_HOST` / `RK_PORT` paragraph (line 109) saying `--host` is a different thing.

**Evidence** for the PR body: `No recording: CLI only`.

### Out of scope

- G1, G2, and anything in G3 beyond moving its two local `--host` flags to the root flag.
- Human tables drawn from a remote result (the reason `--json` is required now).
- Saving image results locally; taking `gui_shot` or `riff` off the call-only list unless the inverse turns out to be trivial.
- Shell completion of host names; a `host:port` shorthand; the pushed host list (Conductor K7); auth; retries; a long-lived connection.
- Any new, changed or removed policy row, and any change to what a machine exposes.

## Affected Memory

- `run-kit/mcp`: (modify) the root `--host` flag: row lookup, the argv inverse and its round-trip property, required `--json` and the text rows, the call-only list, required `-L` and its exceptions, error classes, and that `rk mcp tools|call` now read the root flag
- `run-kit/architecture/cli`: (modify) the root persistent flag, the dispatch wrap and its exempt commands, the new `host_dispatch.go`
- `run-kit/architecture/backend-packages`: (modify) `internal/mcp` gains the inverse mapping and the call-only list
- `run-kit/remote-hosts`: (modify) a registered remote's name is accepted by every allowlisted verb through `--host`, not only by the `rk mcp` verbs
- `run-kit/configuration`: (modify) `RK_HOST` / `RK_PORT` versus `--host`: two different doors, neither reads the other
- `run-kit/toolkit-standards`: (modify) the command-surface record for a new global flag (help-dump, the skill bundle line and its budget, the `mux` topic page)

## Impact

- **New**: `app/backend/cmd/rk/host_dispatch.go` and its test; the inverse and the call-only list in `app/backend/internal/mcp` (in `exec.go` or a new `invert.go`) and their tests.
- **Edited**: `app/backend/cmd/rk/root.go` (the flag, the wrap trigger); `mcp.go`, `mcp_tools.go`, `mcp_call.go`, `mcp_client.go` (read the root flag; drop the two local flags); the G3 tests that reset those flags; `help_dump_test.go` expectations; `docs/specs/mcp.md`; `docs/specs/cli-layering.md`; `docs/site/skill.md`, `docs/site/skill/mux.md` and their synced copies under `app/backend/cmd/rk/skill/`; `README.md`.
- **Read, not modified**: `internal/mcp`'s table, `Resolve`, `BuildArgv`, `ValidateArgs`, `MapResult`, the HTTP handler; `internal/mcpclient`; `internal/remote`.
- **Not touched**: the daemon, the API routes, the frontend, the desktop shell.
- **Dependencies**: none added.
- **Every command's help changes** by one global-flag line. Nothing else changes for an invocation without `--host`.
- **Security** (Constitution I): no subprocess is started on this machine by the dispatch. The endpoint comes from a validated URL or the `rk remote` store, as in G3. No auth is added and none is sent. The remote allowlist stays the only boundary and no machine exposes anything new. One thing to state in the docs: with `--host`, a command's arguments (a `send` message, a `cron add` prompt) go to whichever endpoint the name resolves to, which is already true of `rk mcp call`. Stdin read for a message is capped at 1 MiB.
- **Stacking**: based on `261205-f90x-rk-mcp-client` (draft PR #1292). If #1292 is rebased or changes before it merges, this branch follows it.

## Open Questions

None. Both settle-at-intake points and every design detail were settled from the plan, the spec, the toolkit standards and the code on this branch.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | MCP over HTTP, no auth, `rk` holds the connection, the allowlist is the only boundary | The plan's "Decisions already taken" table; the user said it binds and is not reopened | S:100 R:60 A:100 D:100 |
| 2 | Certain | A persistent root flag `--host`, taking a name or a URL; when set the command does not run locally | The plan's design; `cli-layering.md` already reserves the name for the root flag and #1289 freed it | S:90 R:60 A:90 D:90 |
| 3 | Confident | Settle point 1, changed: `--json` is required over `--host` for JSON tools; the three text tools print their text | Keeps `--host` from changing output format, keeps the human-table follow-up additive, and is the choice that can be relaxed later without breaking anyone; the plan's own example passes `--json` | S:60 R:80 A:65 D:55 |
| 4 | Certain | Settle point 2, confirmed: `RK_HOST` / `RK_PORT` are unchanged and not read for a `--host` call; the difference is documented in the flag help, the spec and the README | The plan's proposal; `resolveOrigin` and `config.Load()` show they describe this machine's daemon only | S:80 R:85 A:85 D:85 |
| 5 | Confident | Row lookup: exact path first, then a parent row whose first positional enum names the child; between two rows on one path, flag coverage then validation | `board` and `tab_web` sit on parent commands and `send`/`answer` share `mux send`; verified against the table and the Cobra tree | S:55 R:80 A:85 D:70 |
| 6 | Confident | The remote runs what was typed: an unexposed flag is refused, an unconditional flag literal (`--json`, `--detach`) must be typed, and the row's defaults and bounds apply (`await` waits 40 s) | Follows from the plan's round-trip test `BuildArgv(invert(argv)) == argv`; refusing is safer than dropping a flag | S:50 R:75 A:75 D:55 |
| 7 | Confident | `-L` is required for a row with an optional `-L` input, except `inventory` and `board show` | The plan's proposal; the spec's Target rule says an omitted server means `default` there; the two exceptions have a server-less meaning | S:75 R:80 A:80 D:65 |
| 8 | Confident | The call-only list starts as `gui_shot` and `riff`, each with a stated reason and an `rk mcp call` hint | The client drops image blocks (G3); `riff --skill` is a custom shared pflag value that cannot be read back per flag | S:50 R:85 A:70 D:55 |
| 9 | Confident | `tab_web`'s `Format` positional is inverted rather than listed call-only; positionals map by order | One template in the table, a small generic inverse; argv equality holds even where `target` and `to` share a slot | S:55 R:85 A:80 D:65 |
| 10 | Confident | A stdin-carried input is the CLI positional in the `-` literal's slot: text is the value, `-` reads stdin, capped at 1 MiB | `mux send`'s usage takes the message as text or as `-` for stdin; the cap matches `rk mcp call --input -` | S:65 R:85 A:85 D:75 |
| 11 | Confident | The dispatch replaces `RunE` after Cobra's single parse; `rk mcp tools` and `rk mcp call` read the root flag and lose their local `--host`; the hook and guard aliases stay local | A second parse would double-append slice flags; one flag with one meaning; the hook contract must never gain an exit-2 path | S:45 R:80 A:85 D:60 |
| 12 | Confident | The input is validated locally with `mcp.ValidateArgs` before any request; the remote stays the authority | Fail fast (toolkit principle 4); `rk mcp call` covers version skew | S:50 R:90 A:85 D:75 |
| 13 | Certain | Host resolution is G3's `resolveMCPHost`: a URL as given, a bare name through the `rk remote` store, an unknown name a usage error listing the known ones | The plan's proposal and G3 built the resolver for this reuse | S:90 R:80 A:95 D:90 |
| 14 | Confident | Exit code mirrors the envelope (0, 2 for usage, else 1); errors follow the existing envelope boundary rule; transport errors reuse G3's mapping | `docs/specs/mcp.md` § Envelope sets the rule for every verb | S:70 R:75 A:90 D:80 |
| 15 | Certain | Ship the spec Client subsection, the cli-layering lines, the skill bundle line, the `mux` topic section and the README entries with the code | The plan's Surfaces line plus the constitution's Toolkit Standards rule | S:80 R:90 A:85 D:80 |
| 16 | Confident | This change is stacked on the G3 branch (draft PR #1292) and measured against it until G3 merges | G3 is not on `main`; the user said the branch carries G3, and the worktree branch was fast-forwarded to its tip to make that true | S:70 R:85 A:75 D:70 |
| 17 | Certain | Human tables from remote results, saving images, host-name completion, the pushed host list and any policy-row change are out of scope | The plan's Out of scope and "Later" notes; "implement only the G4 section" | S:90 R:90 A:90 D:90 |

17 assumptions (6 certain, 11 confident, 0 tentative, 0 unresolved).
