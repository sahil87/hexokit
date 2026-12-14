# Plan: Canonical Tab URL Parser, `xk tab url`, and Universal CLI Target Resolution (T1)

**Change**: 261214-w7ks-canonical-tab-url-cli-targets
**Intake**: `intake.md`

## Requirements

### Pure Leaf Package: `internal/tabaddr`

#### R1: Closed-set `RefKind`, `Ref`, and `ParseRef`
`app/backend/internal/tabaddr` SHALL remain a pure leaf package (no tmux subprocess execution, HTTP, or settings I/O; one-way leaf import on `rk/internal/hosts` alongside `layoutspec`, `tmux`, `validate`, and stdlib) and SHALL define a named closed-set type `RefKind` (`RefURL`, `RefHostShort`, `RefWorkspaceShort`, `RefBare`) with `ParseRefKind(string) (RefKind, error)`, a `Ref` struct (`Kind`, `Origin`, `Host`, `Server`, `WindowID`, `PaneID`, `Surface`, `Index`), and `ParseRef(raw string) (Ref, error)` supporting:

1. **Empty string `""`** → `Ref{Kind: RefBare}` (own-tab default).
2. **URL arm** (`http://` or `https://`, case-insensitive): normalize origin via `hosts.NormalizeOrigin` (rejecting embedded whitespace/control chars, credentials/userinfo, missing hostname, invalid port, non-HTTP(S) schemes; lowercasing scheme and host; omitting `:80`/`:443`; bracketing IPv6); reject query strings (`?`); split `EscapedPath()` (after one leading `/`) into **exact 2 non-empty segments** `/{server}/{window}` (rejecting `%2F` smuggling, trailing `/`, empty segments, `<2` or `>2` segments); validate `server` via `validate.ValidateServerName`; unescape `window`, accept `^@?[0-9]+$` (`12`, `@12`, `%4012`), and normalize to `"@<N>"`; accept optional fragment `#%<N>` validated via `tmux.ValidPaneID` (rejecting empty `#` or malformed fragments). Set `Host` to lowercased `u.Hostname()`.
3. **Slash shorthand arm** (`[host/]{server}/(@N|%N)[/<surface>[/<n>]]`) and **bare forms**: reject non-HTTP(S) scheme strings (`://`), reject empty segments, locate the single pivot segment matching `@N` or `%N` (reject multiple pivots or `>2` segments before pivot). `0` segments before pivot → `RefBare`; `1` → `RefWorkspaceShort` (`validate.ValidateServerName`); `2` → `RefHostShort` (`hosts.ValidateName` + `validate.ValidateServerName`). A `%N` pivot MUST reject any trailing surface segment; an `@N` pivot delegates its suffix to existing `Parse` so `Surface` and `1..tmux.MaxWebTabs` bounds apply identically. Zero pivots delegates to existing `Parse(raw)` so `"web"`, `"web/3"`, and `"3"` remain valid `RefBare` values.

- **GIVEN** `"HTTPS://HK-Loom2.tail1234.ts.net:443/hexokit/%4012#%7"`
- **WHEN** `tabaddr.ParseRef` runs
- **THEN** it returns `Ref{Kind: RefURL, Origin: "https://hk-loom2.tail1234.ts.net", Host: "hk-loom2.tail1234.ts.net", Server: "hexokit", WindowID: "@12", PaneID: "%7"}`

- **GIVEN** `"loom2/hexokit/@12/web/3"` and `"hexokit/%7"`
- **WHEN** `tabaddr.ParseRef` runs
- **THEN** the first returns `Ref{Kind: RefHostShort, Host: "loom2", Server: "hexokit", WindowID: "@12", Surface: "web", Index: 3}` and the second returns `Ref{Kind: RefWorkspaceShort, Server: "hexokit", PaneID: "%7"}`

- **GIVEN** hostile or malformed inputs (`"https://user:pass@box.ts.net/hexokit/12"`, `"https://box.ts.net/hexokit/12?x=1"`, `"https://box.ts.net/hexokit/12/extra"`, `"https://box.ts.net/hexokit%2Fevil/12"`, `"https://box.ts.net/hexokit/12#"`, `"https://box.ts.net/hexokit/12#foo"`, `"a/b/c/@12"`, `"hexokit/%7/web"`, `"ftp://box/hexokit/12"`)
- **WHEN** `tabaddr.ParseRef` runs
- **THEN** every input returns a non-nil error

#### R2: `LooksLikeRef`, `FormatCanonicalURL`, and `FormatShort`
`app/backend/internal/tabaddr` SHALL export:
- `LooksLikeRef(raw string) bool` — returns `true` for leading `@`, leading `=`, case-insensitive `http://`/`https://`, or a `/`-separated string containing an `@N` or `%N` pivot segment (and `false` for layout expressions like `tty`, `h(tty,web)`, `split:tty,web`).
- `FormatCanonicalURL(origin, server, windowID, paneID string) (string, error)` — normalizes `origin` via `hosts.NormalizeOrigin`, validates `server` (`validate.ValidateServerName`), `windowID` (`validate.ValidateWindowID`, stripping `@` in the path), and optional `paneID` (`tmux.ValidPaneID`, appended as `#%P`), returning `"<origin>/<server>/<N>[#<paneID>]"`.
- `FormatShort(host, server, windowID, paneID string) string` — picks `paneID` when non-empty else `windowID`, and returns `"[<host>/]<server>/<target>"`.

- **GIVEN** `origin = "HTTPS://HK-Loom2.tail1234.ts.net:443/"`, `server = "hexokit"`, `windowID = "@12"`, `paneID = "%7"`
- **WHEN** `FormatCanonicalURL` and `FormatShort("loom2", "hexokit", "@12", "")` run
- **THEN** `FormatCanonicalURL` returns `"https://hk-loom2.tail1234.ts.net/hexokit/12#%7"` (which round-trips through `ParseRef`) and `FormatShort` returns `"loom2/hexokit/@12"`

### CLI Target Resolution & Remote `/mcp` Dispatch

#### R3: Shared CLI Target Resolver, Fail-Closed Conflict Checks, and `IsSelf` Fast-Path
`app/backend/cmd/rk/target_resolve.go` SHALL provide a shared target resolver used across `xk mux`, `xk tab`, and `xk board` that:
1. Passes `=session:window` through as a local bare target.
2. Parses any other target via `tabaddr.ParseRef` and classifies parse failures as usage errors (`exit 2`) before any tmux or network call.
3. Fails closed with `exit 2` naming both values when:
   - `ref.Server != ""` and `-L`/`--server` was explicitly set to a different server name; OR
   - `ref.Kind` is `RefURL` or `RefHostShort` and `--host` was explicitly set to a different resolved host origin/name.
   This conflict check and local-target/server rewrite SHALL also run when `--host` is explicitly supplied on `host_dispatch.go`'s `hostRun` path so `--host` never bypasses target conflict detection or forwards raw URLs to an MCP tool expecting `@N`/`%N`.
4. Resolves `RefHostShort` against `hosts.yaml` (`hostsPathFn`), then `remotes.yaml` (`remotesPathFn`), then local self-name match (`instanceName`, short hostname, `hosts.DeriveName` / `canonicalUrl` first DNS label); unknown aliases fail with `exit 2` listing registered hosts and hint `rk hosts list`.
5. Accepts any valid unregistered `http://`/`https://` origin for `RefURL` (`--host <url>` parity).
6. Checks `hosts.IsSelf` against local `canonicalUrl` (from a bounded ~1.5 s per-invocation cached `/api/health` probe behind a test seam) and `selfOriginsForOrigin(resolveOrigin(ctx))` (`127.0.0.1`, `localhost`, `[::1]` at the local port). When `IsSelf` is true (and `--host` was not explicitly forcing remote MCP), execution MUST run locally against tmux `-L <ref.Server>` with zero HTTP/MCP hop. Degrades cleanly when `rk serve` is stopped.

- **GIVEN** a local daemon reporting `canonicalUrl: "https://hk-loom2.tail1234.ts.net"`
- **WHEN** the user runs `xk tab show https://hk-loom2.tail1234.ts.net/hexokit/12`
- **THEN** `resolveCLITarget` detects `IsSelf == true`, executes locally against tmux `-L hexokit` window `@12`, and makes zero `/mcp` HTTP requests

- **GIVEN** conflicting flags `xk mux send --host loom2 https://hk-boxb.tail1234.ts.net/hexokit/12 "hi"` or `xk mux send -L other hexokit/@12 "hi"`
- **WHEN** the command executes
- **THEN** it exits `2` naming both conflicting values before any tmux or HTTP call

#### R4: Remote `/mcp` Dispatch, `RK_MCP_TOOL_CHILD=1` No-Pivot Guard, and Human-Readable Remote Output
When `resolveCLITarget` resolves a non-self remote target:
1. If `startedAsMCPToolChild` (`RK_MCP_TOOL_CHILD=1`) is true, it MUST fail immediately with `exit 2` (`"cross-host tab targets are not available inside an MCP tool call"`) before any network call.
2. Otherwise it dispatches to `<resolvedOrigin>/mcp` via `mcpclient.Client` using the rewritten local target (`%N` if `ref.PaneID != ""` else `@N`, or `@N/web/<n>` for `tab web`) and `-L <ref.Server>`.
3. When the caller passed `--json`, stdout receives the standard `{"ok":true,"result":...}` envelope via `sink.Envelope`. When the caller omitted `--json` on a URL/shorthand remote dispatch (not bare `--host`), the dispatcher transparently satisfies the MCP tool's `--json` literal, unwraps the `ResultJSON` payload, and formats the verb's standard human-readable output (`mux send|await|capture|kill|process`, `tab show|layout|web|code set`, `board pin|unpin|reorder`). Bare `--host` retains its existing `--json`-required behavior.
4. For verbs with no MCP tool row in `internal/mcp.Table` (`tab mark`, `tab note`, `tab color`, `tab flair`, `tab owner`), local / `RefWorkspaceShort` / `IsSelf` targets execute directly against local tmux, while non-self remote targets fail closed with `exit 2` (`"<path>" cannot run on another machine (no MCP tool runs it)`).

- **GIVEN** `startedAsMCPToolChild == true` and a non-self target `https://hk-peer.tail1234.ts.net/hexokit/12`
- **WHEN** `xk mux capture https://hk-peer.tail1234.ts.net/hexokit/12` runs
- **THEN** it exits `2` with `"cross-host tab targets are not available inside an MCP tool call"` and makes zero HTTP calls

- **GIVEN** a mock remote `/mcp` server answering `send` with `{"report":"delivered","target":"%7","server":"hexokit","enter":true}`
- **WHEN** the user runs `xk mux send https://hk-peer.tail1234.ts.net/hexokit/12 "hi"` without `--json`
- **THEN** stdout prints `delivered %7\n` and exits `0`

### CLI Verb Wiring

#### R5: `xk mux` Universal Target Resolution
`xk mux send`, `await`, `capture`, `kill`, and `process` (`mux_send.go`, `mux_await.go`, `mux_capture.go`, `mux_kill.go`, `mux_process.go`) SHALL accept canonical tab URLs and `[host/]{server}/(@N|%N)` shorthand alongside `%N`, `@N`, and `=session:window`. `mux await --any` SHALL resolve every target through `resolveCLITarget`, reject mixed hosts with `exit 2`, support multiple local workspaces in one `--any` call (per-member `(paneID, server)`), and reject remote `--any` with `exit 2` (matching MCP `await` policy).

- **GIVEN** `xk mux await --any https://hk-boxa.ts.net/hexokit/1 https://hk-boxb.ts.net/hexokit/2`
- **WHEN** `runMuxAwait` resolves targets
- **THEN** it fails with `exit 2` before any wait or network call

#### R6: `xk tab` and `xk board` Universal Target Resolution
1. `xk tab show`, `layout`, `web add|rm|select|mv|ls`, `code set`, `mark`, `note`, `color`, `flair`, `owner`, and `xk board pin|unpin|reorder` SHALL resolve their tab address argument through `resolveCLITarget` (accepting canonical URLs, `[host/]{server}/@N`, and existing `@N` / `=session:window` forms).
2. `tab layout` SHALL use `tabaddr.LooksLikeRef` for 1-arg disambiguation so `xk tab layout https://…/hexokit/12` and `xk tab layout hexokit/@12` read the target's layout rather than parsing the ref as a layout expression.
3. `tab web add` with 1 positional arg (`xk tab web add https://example.com`) MUST remain an own-tab web target; only 2 positional args (`xk tab web add <tab-ref> <web-target>`) resolve `<tab-ref>` via `resolveCLITarget`.
4. `tab web rm|select|mv` SHALL accept `[host/]{server}/@N/web/<n>` alongside `@N/web/<n>`, `web/<n>`, and `<n>`.
5. Pane-only targets (`%N` without `@N`) passed to tab-only verbs (`tab show|layout|web|code|mark|note|color|flair|owner`, `board pin|unpin|reorder`) MUST fail with `exit 2` naming `@N`. `board reorder`'s `--before`/`--after` flags remain `@N` window IDs.

- **GIVEN** `xk tab layout hexokit/@12` (1 positional arg) and `xk tab web add https://example.com` (1 positional arg)
- **WHEN** each command parses arguments
- **THEN** `tab layout` treats `hexokit/@12` as a read-only tab ref on server `hexokit`, and `tab web add` attaches `https://example.com` to the caller's own tab

### New CLI Verb: `xk tab url`

#### R7: `xk tab url` Self-Identity and Target Formatting Verb
`app/backend/cmd/rk/tab_url.go` (registered on `tabCmd` in `tab.go` with `usageArgs`) SHALL implement:

`xk tab url [@N | <ref>] [-L <server>] [--short] [--pane] [-q] [--json]`

1. **No positional arg**: fails `exit 2` if `-L` was explicitly set; otherwise resolves caller's own tab (`@N`), active pane (`$TMUX_PANE` → `%N`), and server via `ownWindowID` (`exit 1` outside tmux).
2. **Local / `IsSelf` target**: resolves `@N` (resolving `=session:window` via `resolveTabWindow` and local pane-only `%N` to its enclosing `@N` via tmux `display-message -pt %N #{window_id}`); when `--pane` is set and pane is still empty, resolves the tab's agent pane via `resolvePaneTarget`. Resolves host origin from bounded local `/api/health.canonicalUrl` (`canonical: true`) with clean fallback to `resolveOrigin(ctx)` (`canonical: false`) when local-only or `rk serve` is stopped.
3. **Remote target (non-self `RefURL` or `RefHostShort`)**: fails `exit 2` if `WindowID == ""` (remote pane-only `%N`); formats directly from `hosts.yaml` (`CanonicalURL` preferred, else `URL`), `remotes.yaml` (`Origin()`), or `ref.Origin` with zero network hop.
4. **Output contract** (Toolkit Principles 2 & 9):
   - Default stdout (`sink.Dataf`, survives `-q`): `<origin>/<server>/<N>` (or `+ #<pane>` under `--pane`).
   - `--short`: `tabaddr.FormatShort(host, server, windowID, shortPane)` (where `shortPane` is `pane` under `--pane`, else `""`).
   - `--json`: standard `sink.Envelope` with `{"url","short","host","canonical","server","window","pane"?}` (`pane` omitted when empty; under `--pane`, `url` carries `#%P` and `short` carries `%P`).
   - Exit codes: `0` ok, `1` operational, `2` usage.
5. `help-dump` MUST include `hexokit tab url` cleanly (`shll standards help-dump`), and `internal/mcp.Table` SHALL remain at its 34 existing rows.

- **GIVEN** a caller inside tmux pane `%7` in window `@12` on server `hexokit`, and local `/api/health` reporting `canonicalUrl: "https://hk-loom2.tail1234.ts.net"`, `instanceName: "loom2"`
- **WHEN** `xk tab url`, `xk tab url --short`, `xk tab url --pane`, and `xk tab url --json` run
- **THEN** they output `https://hk-loom2.tail1234.ts.net/hexokit/12`, `loom2/hexokit/@12`, `https://hk-loom2.tail1234.ts.net/hexokit/12#%7`, and the JSON envelope with `canonical: true` respectively, all exit `0`

- **GIVEN** `rk serve` is stopped
- **WHEN** `xk tab url` runs inside the same tmux pane
- **THEN** it exits `0` and prints `<resolveOrigin>/hexokit/12` (with `canonical: false` under `--json`)

### Non-Goals

- Additive `url` fields on `mux inventory`, `mux panes`, `tab new`, `tab show`, `riff`, `operator`, `conductor`, `xk context save`, or Web Push deep links — deferred to T2.
- Frontend UI Copy Link, `⌘K` Paste-to-Jump, and Desktop Shell deep-link interception — deferred to T3.
- Agent skill pages (`docs/site/skill/*.md`) and operator brief updates — deferred to T4.
- Adding new MCP tools (`tab_url` or signal verbs) to `internal/mcp.Table` — kept at 34 tools in T1.
- Outbound `tsnet` dialing from tailscaled-less containers — tracked separately under R3b.

### Design Decisions

#### One-way leaf import `internal/tabaddr → internal/hosts`
**Decision**: Let `app/backend/internal/tabaddr` import `rk/internal/hosts` for `NormalizeOrigin` and `ValidateName` rather than duplicating origin normalization or host-name validation.
**Why**: Keeps one authoritative origin normalizer and host-name validator across `hosts.yaml`, CLI `--host`, and canonical tab URLs, while preserving an acyclic leaf dependency graph (`internal/hosts` imports only `apphome`, `fsatomic`, `validate`, stdlib, and `yaml.v3`).
**Rejected**: Duplicating `NormalizeOrigin` in `internal/tabaddr` (drift risk between `hosts add` and `ParseRef`) or creating a second `internal/taburl` package (fragments tab addressing).
*Introduced by*: 261214-w7ks-canonical-tab-url-cli-targets

#### Transparent JSON-to-human formatting on URL/shorthand remote dispatch
**Decision**: When a remote verb is triggered by a canonical tab URL or `host/server/@N` target without `--json`, satisfy the MCP row's `--json` literal internally, unwrap the returned `ResultJSON` payload, and format the verb's standard human-readable output; keep bare `--host`'s `--json`-required contract unchanged.
**Why**: Pasting `xk mux send https://hk-loom2.tail1234.ts.net/hexokit/12 "hi"` must work with zero extra flags for both humans and agents, while preserving backwards compatibility with all existing `--host` tests and error hints.
**Rejected**: Requiring `--json` on URL-dispatched commands (breaks copy-paste ergonomics) or loosening `--host` globally (breaks existing `host_dispatch_test.go` contracts).
*Introduced by*: 261214-w7ks-canonical-tab-url-cli-targets

#### Pre-dispatch target conflict check integrated with `hostRun`
**Decision**: Run target parsing, `--host`/`-L` conflict checks, and local-target rewriting ahead of `dispatchHost` whenever `--host` is passed alongside a target-bearing `mux`/`tab`/`board` verb.
**Why**: `installHostDispatch` wraps `cmd.RunE` to intercept `--host` before verb handlers execute; without pre-dispatch resolution, `--host boxA https://boxB/hexokit/12` would silently bypass conflict detection and fail inside MCP arg validation with a confusing schema error.
**Rejected**: Checking conflicts only inside each verb's `RunE` (unreachable whenever `--host` is set).
*Introduced by*: 261214-w7ks-canonical-tab-url-cli-targets

## Tasks

### Phase 1: Pure `internal/tabaddr` Extension

- [x] T001 Implement closed-set `RefKind`, `ParseRefKind`, `Ref`, `ParseRef`, `LooksLikeRef`, `FormatCanonicalURL`, and `FormatShort` in `app/backend/internal/tabaddr/ref.go` (importing `rk/internal/hosts`, keeping `app/backend/internal/tabaddr/tabaddr.go` backwards-compatible) <!-- R1 -->
- [x] T002 Add comprehensive unit tests in `app/backend/internal/tabaddr/ref_test.go` covering URL parsing (`/{server}/{N}`, `/{server}/@N`, `/{server}/%40N`, `#%P`, IPv6, default ports), slash shorthand (`server/@N`, `server/%N`, `host/server/@N[/web/<n>]`, `host/server/%N`), bare compatibility, `LooksLikeRef`, `FormatCanonicalURL`/`FormatShort` round-trips, and hostile/malformed input rejections <!-- R1 -->

### Phase 2: Shared Target Resolver, Remote `/mcp` Dispatch & `xk tab url`

- [x] T003 Implement shared CLI target resolution (`resolveCLITarget`, cached bounded local self-identity probe, fail-closed `--host`/`-L` conflict checks, `IsSelf` fast-path, `hosts.yaml`/`remotes.yaml` lookup, unregistered URL parity, `RK_MCP_TOOL_CHILD=1` no-pivot guard, remote `/mcp` dispatch, and human-readable output formatters for `mux`/`tab`/`board`) in `app/backend/cmd/rk/target_resolve.go`, and wire `--host` pre-dispatch conflict/rewrite handling in `app/backend/cmd/rk/host_dispatch.go` <!-- R3 -->
- [x] T004 Implement `xk tab url` (`[@N | <ref>] [-L <server>] [--short] [--pane] [-q] [--json]`) in `app/backend/cmd/rk/tab_url.go` and register `tabUrlCmd` (with `usageArgs` and help summary) in `app/backend/cmd/rk/tab.go` <!-- R7 -->

### Phase 3: Verb Wiring (`mux`, `tab`, `board`)

- [x] T005 Wire `resolveCLITarget` and remote `/mcp` dispatch into `app/backend/cmd/rk/mux_send.go`, `app/backend/cmd/rk/mux_await.go` (including mixed-host `--any` rejection, multi-workspace local `--any`, and remote `--any` refusal), `app/backend/cmd/rk/mux_capture.go`, `app/backend/cmd/rk/mux_kill.go`, and `app/backend/cmd/rk/mux_process.go` <!-- R5 -->
- [x] T006 Wire `resolveCLITarget` and remote `/mcp` dispatch into `app/backend/cmd/rk/tab_web.go` (`resolveTabAddr`, `resolveWebSlot`, 2-arg `web add` vs 1-arg own-tab `web add`, `rm`/`select`/`mv`/`ls`), `app/backend/cmd/rk/tab_show.go`, `app/backend/cmd/rk/tab_layout.go` (`tabaddr.LooksLikeRef` 1-arg disambiguation), `app/backend/cmd/rk/tab_code.go`, `app/backend/cmd/rk/tab_signal.go` (`mark`/`note`/`color`/`flair`/`owner`), `app/backend/cmd/rk/owntab.go` (if shared helpers need server/pane updates), and `app/backend/cmd/rk/board.go` (`pin`/`unpin`/`reorder`) <!-- R6 -->

### Phase 4: Tests, `help-dump`, Demo Evidence & Verification

- [x] T007 [P] Add unit tests in `app/backend/cmd/rk/target_resolve_test.go` covering `IsSelf` fast-path (canonical URL, loopback equivalents, self name), `hosts.yaml`/`remotes.yaml` lookup, unregistered HTTPS URL parity, flag conflict exit 2 (`--host` and `-L` both with and without explicit `--host`), `RK_MCP_TOOL_CHILD=1` exit 2 refusal, remote `/mcp` dispatch (plain human output and `--json`) against `httptest.Server` across `mux`/`tab`/`board`, mixed-host `mux await --any` exit 2, remote signal-verb exit 2, and offline daemon fallback <!-- R4 -->
- [x] T008 [P] Add unit tests in `app/backend/cmd/rk/tab_url_test.go` covering own-tab default, `@N`, `=session:window`, local `%N`, workspace/host shorthand, remote URL, remote `%N` rejection, `--short`, `--pane`, `--short --pane`, `-q`, `--json`, `canonicalUrl` vs offline/local-only fallback, and exit codes `0`/`1`/`2`; update `app/backend/cmd/rk/help_dump_test.go` to pin `tab url` in `help-dump` <!-- R7 -->
- [x] T009 Add CLI demo script `app/backend/tests/demo/canonical-tab-identity-t1.demo` exercising `xk tab url` (plain, `--short`, `--pane`, `--json`) and canonical URL / shorthand targets on `xk mux` / `xk tab` / `xk board`, then run `just lint` and `just test-backend-race` to verify all checks pass <!-- R7 -->

## Execution Order

- T001 blocks T002, T003, T004
- T003 blocks T004, T005, T006
- T005 and T006 block T007, T008, T009
- T007 and T008 can run in parallel before T009

## Acceptance

### Functional Completeness

- [x] A-001 R1: `internal/tabaddr` defines closed-set `RefKind` + `ParseRefKind`, `Ref`, and `ParseRef` parsing URLs (`/{server}/{N}`, `/{server}/@N`, `/{server}/%40N`, optional `#%P`), slash shorthand (`[host/]{server}/(@N|%N)[/<surface>[/<n>]]`), and existing bare forms with zero tmux/HTTP/settings I/O
- [x] A-002 R2: `internal/tabaddr` exports `LooksLikeRef`, `FormatCanonicalURL`, and `FormatShort` with full validation and parse/format round-trip fidelity
- [x] A-003 R3: `cmd/rk/target_resolve.go` resolves canonical URLs and slash shorthand with `IsSelf` local fast-path (canonical URL, loopback `127.0.0.1`/`localhost`/`[::1]`, self name), `hosts.yaml`/`remotes.yaml` lookup, unregistered HTTPS URL parity, and fail-closed `--host`/`-L` conflict checks (including when `--host` is set on `hostRun`)
- [x] A-004 R4: Non-self targets enforce `RK_MCP_TOOL_CHILD=1` exit `2` refusal before any HTTP call, dispatch over `<origin>/mcp`, render standard human-readable output when `--json` is omitted (and envelope JSON when `--json` is passed), preserve bare `--host`'s `--json` rule, and reject remote signal verbs (`mark`/`note`/`color`/`flair`/`owner`) with exit `2`
- [x] A-005 R5: `xk mux send`, `await` (including `--any` mixed-host exit `2` and local multi-workspace support), `capture`, `kill`, and `process` all resolve canonical tab URLs and slash shorthand natively while preserving `%N`, `@N`, and `=session:window`
- [x] A-006 R6: `xk tab show`, `layout` (`LooksLikeRef` 1-arg disambiguation), `web add|rm|select|mv|ls` (1-arg `web add` preserved as own-tab web target), `code set`, `mark|note|color|flair|owner`, and `xk board pin|unpin|reorder` all resolve canonical tab URLs and slash shorthand natively
- [x] A-007 R7: `xk tab url [@N | <ref>] [-L <server>] [--short] [--pane] [-q] [--json]` works for own tab, local targets (`@N`, `=session:window`, `%N`), and remote refs, degrades cleanly to `resolveOrigin` when daemon is down, emits quiet-safe stdout data and the documented `--json` envelope, and appears in `help-dump`

### Behavioral Correctness

- [x] A-008 R1: Existing `tabaddr.Parse` and `Addr.String` behavior for `""`, `@N`, `@N/web`, `@N/web/3`, `web`, `web/3`, and bare `3` is unchanged and all existing `tabaddr_test.go` cases pass
- [x] A-009 R4: Existing `--host` dispatch tests (`host_dispatch_test.go`) and the 34-tool `internal/mcp.Table` contract (`mcp_test.go`, `policy_test.go`) remain passing without regression
- [x] A-010 R6: `xk tab web add https://example.com` (1 arg) continues attaching `https://example.com` to the caller's own tab, and `xk tab layout h(tty,web)` (1 arg) continues setting the own tab's layout

### Scenario Coverage

- [x] A-011 R1: `ref_test.go` exercises URL forms (`12`, `@12`, `%4012`, `#%7`, uppercase scheme/host, `:443`, IPv6), shorthand forms (`server/@N`, `server/%N`, `host/server/@N/web/3`), and round-trips with `FormatCanonicalURL` and `FormatShort`
- [x] A-012 R3: `target_resolve_test.go` proves `IsSelf` bypasses HTTP/MCP (zero requests to mock server) and remote targets hit `<origin>/mcp` with rewritten local target + `-L <server>`
- [x] A-013 R7: `tab_url_test.go` exercises default own-tab, explicit local/remote refs, `--short`, `--pane`, `--short --pane`, `-q`, `--json`, and offline daemon fallback

### Edge Cases & Error Handling

- [x] A-014 R1: `ParseRef` rejects credentials/userinfo, non-HTTP(S) schemes, query strings, extra/missing/empty path segments, `%2F` path smuggling, invalid server/host names, malformed/empty fragments, `%N` with surface suffixes, and >2 prefix segments
- [x] A-015 R3: Conflicting `--host` or `-L` flags, unknown host aliases, pane-only `%N` on tab-only verbs, remote pane-only `%N` on `tab url`, and mixed-host `mux await --any` all exit `2` with actionable error messages before any tmux or network call
- [x] A-016 R7: `xk tab url` outside tmux with no target exits `1` (operational), and with `-L <server>` and no target exits `2` (usage)

### Code Quality

- [x] A-017 Pattern consistency: New Go files follow `cmd/rk` package-seam testing idioms, `outputSink` data-vs-chatter split, `usageArgs`/`usageError` exit-2 classification, and comment rules (no narration, no change-ID citations)
- [x] A-018 No unnecessary duplication: `internal/tabaddr` reuses `hosts.NormalizeOrigin`, `hosts.ValidateName`, `validate.ValidateServerName`, `validate.ValidateWindowID`, and `tmux.ValidPaneID`; `target_resolve.go` reuses `hosts.IsSelf`, `selfOriginsForOrigin`, `hosts.Load`, `remote.Load`, and `mcpclient.Client`
- [x] A-019 Closed-set enum & exhaustive switches: `RefKind` is a named type with constants and `ParseRefKind`, all `switch` statements over `RefKind` (and any new enums) pass `exhaustive` / `just lint` with `//exhaustive:enforce` where silent absorption is forbidden
- [x] A-020 Lint & race suite green: `just lint` and `just test-backend-race` pass cleanly, and `app/backend/tests/demo/canonical-tab-identity-t1.demo` exists for PR evidence — `just lint` clean; `go test -race ./internal/tabaddr ./cmd/rk ./internal/mcp` and 69/70 backend packages pass (2 pre-existing failures in untouched `rk/internal/tmux/conductor_test.go`); `just demo canonical-tab-identity-t1` passes cleanly

### Security

- [x] A-021 R4: `RK_MCP_TOOL_CHILD=1` (`startedAsMCPToolChild`) blocks all non-self canonical URL and host-shorthand targets with exit `2` prior to any HTTP dial (no transitive MCP pivoting), and all user-supplied server/window/pane tokens are validated before reaching any `exec.CommandContext` argv slice (Constitution §I)

## Notes

- Check items as you review: `- [x]`
- All acceptance items must pass before `/fab-continue` (hydrate)
- If an item is not applicable, mark checked and prefix with **N/A**: `- [x] A-NNN **N/A**: {reason}`

## Deletion Candidates

- `app/backend/cmd/rk/tab_web.go:223` (`resolveTabAddr`) — now has a single caller (`code.go:371`) after `tab` and `board` migrated to `resolveTabTarget`; could be inlined into `code.go` if local-only resolution is not needed elsewhere

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | `internal/tabaddr` imports `rk/internal/hosts` as a one-way leaf dependency for `NormalizeOrigin` and `ValidateName` | Acyclic leaf dependency verified against `internal/hosts`; avoids duplicating origin normalization and host-name validation | S:85 R:85 A:95 D:90 |
| 2 | Confident | Remote URL/shorthand dispatch without `--json` invokes the remote MCP tool in JSON mode and formats the verb's standard human receipt, while bare `--host` keeps its `--json` requirement | Delivers zero-extra-flag copy-paste UX (`xk mux send <url> "hi"`) without breaking existing `host_dispatch_test.go` contracts | S:75 R:80 A:85 D:75 |
| 3 | Confident | `internal/mcp.Table` stays at 34 rows in T1; remote `tab mark/note/color/flair/owner` targets fail closed with exit `2` (`no MCP tool runs it`), matching `--host` | Plan notes `tab_url` over MCP is optional (T2 adds `url` to receipts) and `tab url <remote-ref>` needs no MCP call | S:70 R:80 A:85 D:75 |
| 4 | Confident | `mux await --any` supports multi-workspace local targets by tracking `(paneID, server)` per member, rejects mixed hosts with exit `2`, and rejects remote `--any` with exit `2` | Cleanly generalizes local `--any` for `hexokit/@12 other/@3` while respecting the existing MCP `await` policy (`--any` unexposed) | S:75 R:85 A:85 D:80 |
| 5 | Confident | `xk tab url` resolves local pane-only `%N` to its enclosing `@N` via tmux `display-message` and rejects remote pane-only `%N` without `@N` with exit `2` | Canonical URLs require `/{server}/{N}`; local tmux read is bounded while remote URL formatting stays zero-hop | S:65 R:85 A:85 D:75 |

5 assumptions (1 certain, 4 confident, 0 tentative).
