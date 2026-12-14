# Intake: Canonical Tab URL Parser, `xk tab url`, and Universal CLI Target Resolution (T1)

**Change**: 261214-w7ks-canonical-tab-url-cli-targets
**Created**: 2026-12-14

## Origin

> Execute step T1 (Pure internal/tabaddr extension, xk tab url & universal CLI target resolution (IsSelf, /mcp, no-pivot)) of the plan at /home/sahil/code/sahil87/hexokit/fab/plans/sahil/26-12-14-canonical-tab-identity.md. Read the whole plan first (Decisions and Rules bind you), then implement only the T1 Brief.

Initiated via `/fab-new` from step **T1** of the four-step Canonical Tab Identity plan (`fab/plans/sahil/26-12-14-canonical-tab-identity.md`, companion visual study `docs/wiki/canonical-tab-identity-studies.html`). All binding decisions in the plan's **Decisions already taken** table carry forward verbatim:

- Primary tab identity format: real canonical HTTPS URL `<canonicalUrl>/{server}/{N}` (emit `/{server}/{N}` without `@`, matching SPA routes; accept `/{server}/{N}`, `/{server}/@N`, and `/{server}/%40N` on parse).
- Optional pane fragment: `#%N` (e.g. `https://hk-loom2.tail1234.ts.net/hexokit/12#%7`); omitted defaults to the tab's agent pane via existing `ResolveAgentPane`.
- Shorthand syntax shipped in T1 alongside canonical URLs: `[host/]{server}/@N[/<surface>[/<n>]]` and `[host/]{server}/%N`.
- Unregistered remote HTTP(S) URLs in CLI target position follow `--host <url>` parity — any valid `http://` or `https://` origin (no userinfo, valid segments) is accepted whether or not it appears in `hosts.yaml`.
- Extend existing pure leaf package `app/backend/internal/tabaddr` rather than introducing a second address-parser package.
- Add `xk tab url [@N | <ref>] [-L <server>] [--short] [--pane] [-q] [--json]`; keep `xk whoami` host-level and `rk url` strictly bind-derived.
- Local-only / offline-daemon fallback emits `http://127.0.0.1:<port>/{server}/{N}` (via `resolveOrigin(ctx)`) so `xk tab url` never fails solely because `rk serve` is stopped or Tailscale is off.
- `@N` remains a live routable handle (not a historical cross-restart permalink); tmux's `=session:window` exact-match target stays intact on `xk mux`, `xk tab`, and `xk board`.

## Why

Every HexoKit tab is uniquely identified by `(host, workspace, @N)` and every host now has a canonical HTTPS URL (`xk whoami` / `/api/health.canonicalUrl` / `~/.config/hexokit/hosts.yaml`), yet CLI tab addressing remains fragmented:

1. **Split 3-flag CLI ceremony**: targeting a remote or cross-workspace tab forces humans and agents to manually split one link into `--host loom2 -L hexokit @12` across three flags with different defaults across local shell, tmux pane, and MCP contexts.
2. **No tab-level self-identity verb**: `xk whoami` prints the host URL and `xk tab show` dumps `@rk_win_*` options, but an agent inside a pane has no single command to print its own canonical tab URL (`xk tab url`) for handoffs, receipts, or peer replies.
3. **Foundation for T2–T4**: T2 (additive `url` in JSON receipts, `xk context save`, push deep links), T3 (UI Copy Link, `⌘K` Paste-to-Jump, Desktop Shell deep-link routing), and T4 (agent skills and operator brief) all depend on one canonical parser, formatter, and universal CLI target resolver in T1.

Extending `internal/tabaddr` as a pure leaf package and routing `xk mux`, `xk tab`, and `xk board` through one shared resolver gives every verb identical parse validation (exit 2 before any tmux or HTTP call), an `IsSelf` local fast-path (zero network hop when pasting your own host's canonical URL), fail-closed flag conflict detection, and enforcement of the `RK_MCP_TOOL_CHILD=1` no-pivot security boundary.

## What Changes

### 1. Pure Leaf Package Extension (`app/backend/internal/tabaddr/`)

Extend `app/backend/internal/tabaddr/` (new `ref.go` + `ref_test.go`, keeping `tabaddr.go`'s `Addr`/`Parse`/`String` intact and backwards-compatible). `internal/tabaddr` stays pure — zero tmux execution, HTTP, or settings I/O — importing only stdlib, `rk/internal/hosts` (one-way leaf dependency; `internal/hosts` imports only `apphome`, `fsatomic`, `validate`, stdlib, and `yaml.v3`), `rk/internal/layoutspec`, `rk/internal/tmux` (`MaxWebTabs`, `ValidPaneID`), and `rk/internal/validate` (`ValidateWindowID`, `ValidateServerName`).

#### Closed-set `RefKind` and `Ref` struct

Per `fab/project/code-quality.md`, `RefKind` is a named closed-set type with constants and a `ParseRefKind` function:

```go
type RefKind string

const (
	RefURL            RefKind = "url"
	RefHostShort      RefKind = "host-short"
	RefWorkspaceShort RefKind = "workspace-short"
	RefBare           RefKind = "bare"
)

func ParseRefKind(s string) (RefKind, error)

type Ref struct {
	Kind     RefKind // RefURL | RefHostShort | RefWorkspaceShort | RefBare
	Origin   string  // normalized "https://hk-loom2.tail1234.ts.net" (RefURL only)
	Host     string  // hosts.yaml lookup token (RefHostShort) or lowercased hostname (RefURL)
	Server   string  // tmux server name (validated via validate.ValidateServerName)
	WindowID string  // "@N" or ""
	PaneID   string  // "%N" or ""
	Surface  string  // "web" | "tty" | "code" | "gui" | ""
	Index    int     // 1-based web tab slot; 0 = absent
}
```

#### `ParseRef(raw string) (Ref, error)`

1. **Empty input (`""`)**: returns `Ref{Kind: RefBare}` (own-tab default, resolved by `cmd/rk`).
2. **URL arm** (`strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://")`):
   - Reject embedded whitespace or control characters and validate/normalize the bare origin via `hosts.NormalizeOrigin(raw)` (rejects userinfo/credentials, missing hostname, invalid port, non-http(s) schemes; lowercases scheme/host; strips default `:80`/`:443`; brackets IPv6).
   - Parse with `net/url.Parse(raw)`:
     - Reject any non-empty query string (`u.RawQuery != ""` or `strings.Contains(raw, "?")`).
     - Split `u.EscapedPath()` (after stripping exactly one leading `/`) on `/` so percent-encoded slashes (`%2F`) cannot smuggle path segments; require **exact 2 segments** (`/{server}/{window}` — reject trailing `/`, empty segments, `<2`, or `>2` segments).
     - Unescape segment 0 (`server`) and validate with `validate.ValidateServerName(server)`.
     - Unescape segment 1 (`window`): accept `^@?[0-9]+$` (handles `12`, `@12`, and `%4012` → `@12`); normalize to `"@<N>"` and validate with `validate.ValidateWindowID`.
     - Fragment: if `strings.Contains(raw, "#")`, require `u.Fragment != ""` and validate with `tmux.ValidPaneID(u.Fragment)` (`^%[0-9]+$`); store in `Ref.PaneID`. Reject malformed or empty fragments (e.g. `#`, `#foo`, `#@12`).
     - Set `Kind: RefURL`, `Origin: normOrigin`, `Host: strings.ToLower(u.Hostname())`, `Server: server`, `WindowID: "@"+digits`, `PaneID: u.Fragment`.
3. **Slash shorthand arm** (`[host/]{server}/(@N|%N)[/<surface>[/<n>]]`) and **bare forms**:
   - Reject any non-URL string containing `://` (e.g. `ftp://...`, `rk://...` → explicit error).
   - Split on `/`. Reject empty segments (leading `/`, trailing `/`, `//`).
   - Find every segment matching `^@[0-9]+$` (`validate.ValidateWindowID`) or `^%[0-9]+$` (`tmux.ValidPaneID`).
     - If `>1` pivot segment matches → error (ambiguous target).
     - If `0` pivot segments match → delegate to existing `Parse(raw)` for bare surface/slot forms (`"web"`, `"web/3"`, `"3"` → `Ref{Kind: RefBare, Surface: a.Surface, Index: a.Index}`); anything else returns an error.
     - If `1` pivot segment at index `pivot`:
       - `pivot > 2` → usage error (at most `host/server/@N`).
       - `pivot == 0` → `Kind: RefBare`.
       - `pivot == 1` → `Kind: RefWorkspaceShort`; validate `segments[0]` with `validate.ValidateServerName` → `Server`.
       - `pivot == 2` → `Kind: RefHostShort`; validate `segments[0]` with `hosts.ValidateName` → `Host`, and `segments[1]` with `validate.ValidateServerName` → `Server`.
       - If pivot token starts with `%`: reject any trailing segments (`pivot < len(segments)-1` → error, since panes do not carry surface suffixes); set `PaneID`.
       - If pivot token starts with `@`: delegate `strings.Join(segments[pivot:], "/")` to existing `Parse` to populate `WindowID`, `Surface`, and `Index` (preserving `layoutspec.IsSurface` and `1..tmux.MaxWebTabs` validation).

#### `LooksLikeRef(raw string) bool`

Pure helper used by `tab layout`'s 1-argument disambiguation (distinguishing `xk tab layout <ref>` read-only from `xk tab layout <layout-expr>` write): returns `true` for leading `@`, leading `=`, `http://` / `https://` prefix (case-insensitive), or a `/`-separated token containing an `@N` or `%N` pivot segment. Layout expressions (`tty`, `h(tty,web)`, `split:tty,web`) never start with `http(s)://`, `@`, or `=`, and contain no `/@N` or `/%N` segment.

#### Pure Formatters

- `FormatCanonicalURL(origin, server, windowID, paneID string) (string, error)`:
  - Normalizes `origin` via `hosts.NormalizeOrigin`.
  - Validates `server` via `validate.ValidateServerName`.
  - Validates `windowID` via `validate.ValidateWindowID` and strips the leading `@` for the URL path segment.
  - If `paneID != ""`, validates via `tmux.ValidPaneID` and appends `"#" + paneID`.
  - Returns `"<normalizedOrigin>/<server>/<N>[#<paneID>]"`.
- `FormatShort(host, server, windowID, paneID string) string`:
  - Picks target token `paneID` if non-empty, else `windowID`.
  - Returns `"<host>/<server>/<target>"` when `host != ""`, else `"<server>/<target>"`.

---

### 2. Shared CLI Target Resolver & Remote `/mcp` Dispatch (`app/backend/cmd/rk/target_resolve.go`, `host_dispatch.go`, `owntab.go`)

Add a single shared target resolver (`app/backend/cmd/rk/target_resolve.go`) used by `xk mux`, `xk tab`, and `xk board`, plus clean integration with `host_dispatch.go` so `--host` and host-bearing targets interact predictably without ordering bugs.

#### Local Self-Identity Helper (`resolveLocalHostIdentity`)

- Probes local `/api/health` once per CLI invocation via an injectable package seam (reusing `selfHealthFn` / `hosts.Probe` under a short bounded ~1.5 s timeout, cached on a request/helper struct or resettable seam for tests).
- Builds `selfOrigins := selfOriginsForOrigin(resolveOrigin(ctx))` (covers `127.0.0.1:<port>`, `localhost:<port>`, `[::1]:<port>`).
- Extracts `canonicalURL` (`health.CanonicalURL`, normalized; `""` if daemon down or local-only), `displayName` (`health.InstanceName` → `settings.Load().InstanceName` → short `health.Hostname` → short `os.Hostname()`), and candidate self-names (lowercased `instanceName`, short hostname, and `canonicalUrl` first DNS label) for `RefHostShort` self matching.
- Never fails when `rk serve` is stopped: degrades cleanly to `canonicalURL = ""`, `localOrigin = resolveOrigin(ctx)`, `selfOrigins = selfOriginsForOrigin(localOrigin)`.

#### Resolution Algorithm (`resolveCLITarget`)

Given `(ctx, cmd, rawTarget, explicitServer, serverFlagChanged)`:

1. **Exact tmux passthrough**: if `strings.HasPrefix(rawTarget, "=")`, treat as a local bare target (existing `tmux.ParsePaneTarget` / `resolveTabWindow` path); still respects `--host` via `dispatchHost` when `--host` was explicitly set.
2. **Parse**: call `tabaddr.ParseRef(rawTarget)`. Any parse error returns `usageError` (exit 2) before any tmux or network call.
3. **Fail-closed flag conflict checks (exit 2)**:
   - **Server conflict**: if `ref.Server != ""` AND `serverFlagChanged` AND `explicitServer != ref.Server` → `usageError` naming both (`target workspace %q conflicts with -L/--server %q`).
   - **Host conflict**: if `ref.Kind == RefURL || ref.Kind == RefHostShort` AND `cmd.Flags().Changed("host")` (`commandHost`):
     - Check `startedAsMCPToolChild` first (refuse `--host` inside MCP child with exit 2).
     - Resolve both `commandHost` (via `resolveMCPHost`) and the target's host to normalized origins; if they do not match → `usageError` naming both (`target host %q conflicts with --host %q`).
4. **Host resolution & `IsSelf` fast-path** (for `RefURL` and `RefHostShort`):
   - **`RefHostShort`**:
     - Check whether `strings.EqualFold(ref.Host, ...)` matches a local self-name (`instanceName`, short hostname, or sanitized `DeriveName`) AND is not overridden by a different `hosts.yaml` entry — or look up `hosts.yaml` (`hostsPathFn`) first, then `remotes.yaml` (`remotesPathFn`), then local self-name match. (Specifically: look up `hosts.yaml` → if found, test `hosts.IsSelf(entry.URL, entry.CanonicalURL, self.CanonicalURL, self.Origins)`; else look up `remotes.yaml` → remote tunnel origin; else check local self-name match → `IsSelf = true`; else return `usageError` (exit 2) listing registered hosts with hint `rk hosts list`, matching `resolveMCPNamedHost`.)
   - **`RefURL`**:
     - Normalize `ref.Origin` and test `hosts.IsSelf(ref.Origin, "", self.CanonicalURL, self.Origins)`.
     - If not self: accept any valid HTTP(S) origin (`--host <url>` parity), whether or not registered in `hosts.yaml` (if a matching `hosts.yaml` entry exists, carry its `hostName` for nicer diagnostics).
   - **When `IsSelf == true`** (and no explicit `--host` forcing MCP):
     - Execute **locally** against tmux `-L <ref.Server>` with local target (`ref.PaneID` if non-empty, else `ref.WindowID`, plus `ref.Surface`/`ref.Index`). Zero HTTP/MCP hop!
   - **When `IsSelf == false`**:
     - **No-pivot MCP child guard**: if `startedAsMCPToolChild` (`RK_MCP_TOOL_CHILD=1`), return `usageError` (exit 2): `"cross-host tab targets are not available inside an MCP tool call"` before any network call.
     - Otherwise return a remote dispatch target `{Origin, Endpoint: origin + "/mcp", HostKind, HostLabel, Server: ref.Server, LocalTarget, Ref}`.
5. **Interaction with `installHostDispatch` (`host_dispatch.go`)**:
   - Currently `hostRun` short-circuits to `dispatchHost(cmd, args)` whenever `cmd.Flags().Changed("host")` before `cmd.RunE` runs.
   - Update `hostRun` / `dispatchHost` (or add a pre-dispatch target normalization hook) so that when `--host` IS set alongside a canonical URL or shorthand positional target on `mux`/`tab`/`board`:
     - Flag conflicts (`--host` vs target host, `-L` vs target server) fail closed with exit 2.
     - Compatible targets rewrite the positional argument to its local form (`@N`, `%N`, or `@N/web/<n>`) and populate `-L <ref.Server>` before `mcp.SelectInvocation` builds the MCP request.
6. **Remote `/mcp` dispatch with human-readable output when `--json` is omitted**:
   - When a verb is dispatched remotely via a canonical URL or host shorthand (without `--host`):
     - Build the MCP tool call (`mcp.InvocationRows` + `mcp.SelectInvocation`) using the rewritten local target (`@N`, `%N`, or `@N/web/<n>`), `-L <ref.Server>`, and internally satisfying the row's `--json` literal so the remote MCP server returns the structured JSON receipt.
     - If the user passed `--json`: emit the unwrapped receipt via `sink.Envelope(value, nil)` (identical to `--host ... --json`).
     - If the user omitted `--json`: decode the remote `ResultJSON` payload and render the verb's standard human-readable output via `sink.Dataf`/`sink.Notef`:
       - `mux send`: `<report> <target>\n` (or `<await.report>\n` under `--await`)
       - `mux await`: `<report>` / `<report> <target>` / `ready <target> (<detail>)` / `narrow <target> (<detail>)` matching `mux_await.go`
       - `mux capture`: `--raw` → `<content>` verbatim; default → `--- pane <pane> ---\n[context]\n---\n<content>` matching `mux_capture.go`
       - `mux kill`: `<report> <target>\n` (e.g. `killed %7\n`)
       - `mux process`: `Pane <pane> (PID <pid>)\n<tree>\n[Agent process detected.\n]` matching `mux_process.go`
       - `tab show`: sorted `key<TAB>value\n` rows (empty → nothing, exit 0)
       - `tab layout`: `<layout>\n`
       - `tab web`: `add` → stderr `url: <url>\n` + stdout `<window>/web/<index>\n`; `rm`/`select` → empty; `mv` → `<window>/web/<index>\n`; `ls` → `index<TAB>*<TAB>url\n` rows
       - `tab code set`: `<code_root>\n`
       - `board`: `pin` → `pinned <window> to <board>\n`; `unpin` → `unpinned <window> from <board>\n`; `reorder` → `reordered <window> on <board> → <orderKey>\n`
     - Verbs with no MCP tool in `mcp.Table` (`tab mark`, `tab note`, `tab color`, `tab flair`, `tab owner`) execute locally for `RefBare`, `RefWorkspaceShort`, and `IsSelf` targets, and fail closed with exit 2 (`"<path>" cannot run on another machine (no MCP tool runs it)`) for non-self remote targets (matching `--host`).
     - Existing `--host` behavior (requiring `--json` on JSON-result verbs) stays unchanged so `host_dispatch_test.go` contracts remain intact.

#### Verb Wiring Matrix

- **`xk mux`** (`mux_send.go`, `mux_await.go`, `mux_capture.go`, `mux_kill.go`, `mux_process.go`):
  - All five accept `%N`, `@N`, `=session:window`, `server/@N`, `server/%N`, `host/server/@N`, `host/server/%N`, and `https://…/{server}/{N}[#%P]`.
  - `mux await --any <target>...`:
    - Resolves every target through `resolveCLITarget`.
    - Rejects mixed hosts across `--any` targets with exit 2 (`--any cannot mix targets across hosts`).
    - When all targets are local (including `IsSelf` URLs and workspace shorthand on the same local machine, even across local workspaces? Note: `mux_await.go`'s loop currently takes a single `server string` — support per-target `server` on the local `--any` loop OR enforce same-server when local; supporting per-target `(paneID, server)` on each local `awaitMember` makes `xk mux await --any hexokit/@12 other/@3` work seamlessly!).
    - When all targets target a remote host, fails cleanly with exit 2 naming that `--any` is not available over MCP (matching existing `await` MCP policy).
- **`xk tab`** (`tab_show.go`, `tab_layout.go`, `tab_web.go`, `tab_code.go`, `tab_signal.go` covering `mark`/`note`/`color`/`flair`/`owner`, `tab_url.go`):
  - Update `resolveTabAddr` (and `resolveWebSlot` in `tab_web.go`) to use `resolveCLITarget`.
  - `tab layout`: update 1-arg detection from `strings.HasPrefix(args[0], "@") || strings.HasPrefix(args[0], "=")` to `tabaddr.LooksLikeRef(args[0])`.
  - `tab web add`: keep 1-arg `xk tab web add <web-target>` strictly as own-tab web target (so `xk tab web add https://example.com` is never misread as a tab URL); 2-arg `xk tab web add <tab-ref> <web-target>` resolves `<tab-ref>` via `resolveCLITarget`.
  - `tab web rm|select|mv`: accept `[host/]{server}/@N/web/<n>` in addition to `@N/web/<n>`, `web/<n>`, `<n>`. (Canonical URLs carry no `/web/<n>` path segments.)
  - Reject pane-specific `#%N` or `%N` on tab-only verbs where only window identity applies? No — wait: for `tab` verbs (`show`, `layout`, `web`, `code`, `mark`, `note`, `color`, `flair`, `owner`) and `board`, a canonical URL `https://…/{server}/{N}` carries `WindowID: "@N"` (and optional `#%P` fragment is ignored or window-scoped; a pane-only `%N` without `@N` on a tab-only verb returns exit 2 usage error naming `@N`, matching existing `tabaddr.Parse("%7")` rejection).
- **`xk board`** (`board.go`):
  - `pin`, `unpin`, `reorder` resolve `args[1]` via `resolveCLITarget` (local + `IsSelf` + remote `/mcp` via `board` tool). `--before`/`--after` remain `@N` window IDs.

---

### 3. New CLI Verb: `xk tab url` (`app/backend/cmd/rk/tab_url.go`, `tab_url_test.go`)

Register `tabUrlCmd` under `tabCmd` (`tab.go`, wrapped with `usageArgs`, documented in `tabCmd.Long`).

#### Signature & Flags

```text
Usage:
  hexokit tab url [@N | <ref>] [flags]

Flags:
      --json    Emit machine-readable tab URL metadata in the JSON result envelope
      --pane    Include the pane fragment (#%P) in the URL (or %P with --short)
      --short   Emit the short slash address ([host/]server/@N or [host/]server/%P)
```

Inherits `-L, --server` (from `tabCmd`) and `-q, --quiet` (from `rootCmd`). `Args: cobra.MaximumNArgs(1)`.

#### Resolution Behavior

1. **No positional arg**:
   - If `-L` was explicitly set → `usageError` (exit 2: `@N is required when --server names another server`, matching `resolveTabWindow`).
   - Otherwise resolve caller's own tab via `ownWindowID(ctx)` (returns `(windowID, server)`); capture `paneID = os.Getenv("TMUX_PANE")` (validated via `tmux.ValidPaneID`). Outside tmux → operational error (exit 1).
2. **Positional arg `<ref>`**:
   - Parse and resolve via `resolveCLITarget(ctx, cmd, args[0], tabServerFlag, cmd.Flags().Changed("server"))`.
   - **Local / `IsSelf` target**:
     - If target is `=session:window` → resolve `@N` via `resolveTabWindow`.
     - If target is pane-only `%N` (e.g. `%7` or `hexokit/%7`) → resolve its enclosing `window_id` (`@N`) via tmux `display-message -pt %N #{window_id}` on `server`, keeping `paneID = %N`.
     - If target is window `@N` and `--pane` is set (and `paneID == ""`) → resolve the tab's agent pane via `resolvePaneTarget` (`tmux.ResolveAgentPane`).
     - Origin: probe local `/api/health` (`resolveLocalHostIdentity`); if `canonicalUrl != ""`, use it (`canonical = true`); else fall back to `resolveOrigin(ctx)` (`canonical = false`). Works seamlessly when `rk serve` is stopped!
   - **Remote target (non-self `RefURL` or `RefHostShort`)**:
     - If `ref.WindowID == ""` (remote pane-only `loom2/hexokit/%7` with no `@N`) → exit 2 usage error (`canonical tab URL requires a window ID (@N)`).
     - For `RefHostShort`: resolve `hosts.yaml` entry (preferring `CanonicalURL` if non-empty, else `URL`) or `remotes.yaml` entry (`Origin()`); `canonical = strings.HasPrefix(origin, "https://")` (or `entry.CanonicalURL != ""`).
     - For `RefURL`: use normalized `ref.Origin`; `canonical = strings.HasPrefix(ref.Origin, "https://")` (and look up `hosts.yaml` by URL for a friendly `host` short name if registered, else first DNS label of `ref.Host`).
     - No network round-trip required to format a remote tab's URL!

#### Output Contract (Toolkit Principles 2 & 9)

- **Plain (default)**: prints `<origin>/<server>/<N>` (plus `#<pane>` when `--pane` is set and pane resolved) to stdout via `sink.Dataf`. Survives `--quiet`.
- **`--short`**: prints `tabaddr.FormatShort(host, server, windowID, shortPane)` (where `shortPane = pane` if `--pane`, else `""`) to stdout via `sink.Dataf`, e.g. `loom2/hexokit/@12` or `loom2/hexokit/%7`.
- **`--json`**: prints the standard `outputSink.Envelope` (`{"ok":true,"result":{...}}`):
  ```json
  {
    "ok": true,
    "result": {
      "url": "https://hk-loom2.tail1234.ts.net/hexokit/12",
      "short": "loom2/hexokit/@12",
      "host": "loom2",
      "canonical": true,
      "server": "hexokit",
      "window": "@12",
      "pane": "%7"
    }
  }
  ```
  When `--pane` is set, `result.url` includes `#%7` and `result.short` uses `%7`. `pane` carries `omitempty` when absent.
- **Exit codes**: `0` success; `1` operational (not in tmux with no arg, missing window/pane, tmux error); `2` usage (malformed ref, flag conflict, unknown host alias, wrong arg count).

---

### 4. Tests & Verification

- **Unit tests**:
  - `app/backend/internal/tabaddr/ref_test.go`: all accepted URL forms (`/{server}/{N}`, `/{server}/@N`, `/{server}/%40N`, `#%P` fragment, mixed-case scheme/host, default ports `:443`/`:80`, IPv6), all slash shorthand forms (`server/@N`, `server/%N`, `host/server/@N`, `host/server/%N`, `host/server/@N/web/3`), bare forms, `FormatCanonicalURL` and `FormatShort` round-trips, `LooksLikeRef`, and hostile rejections (userinfo `https://u:p@host/...`, non-http schemes, query strings `?x=1`, extra/missing path segments, `%2F` path smuggling, invalid server names, bad fragments `#foo`/`#`, `%N/web` suffix, >2 prefix segments, invalid host names).
  - `app/backend/cmd/rk/target_resolve_test.go`: `IsSelf` fast-path (own `canonicalUrl`, `127.0.0.1:<port>`, `localhost:<port>`, `[::1]:<port>`, self short name), remote `/mcp` dispatch against `httptest.Server` (both plain human-readable output and `--json` across `mux send`, `mux capture`, `mux await`, `mux kill`, `mux process`, `tab show`, `tab layout`, `tab web`, `tab code set`, `board pin/unpin/reorder`), `hosts.yaml` + `remotes.yaml` lookup, unregistered HTTPS URL parity, flag conflict exit 2 (`--host` mismatch and `-L` mismatch, including when `--host` is set on `hostRun`), `RK_MCP_TOOL_CHILD=1` rejection (exit 2 before any HTTP call), mixed-host `mux await --any` rejection, remote signal verb exit 2, and offline daemon fallback.
  - `app/backend/cmd/rk/tab_url_test.go`: default own-tab, explicit `@N`, `=session:window`, local `%N`, workspace shorthand, host shorthand, remote URL, `--short`, `--pane`, `--short --pane`, `-q`, `--json`, `canonicalUrl` vs local-only fallback when daemon is down, and exit codes `0`/`1`/`2`.
  - `app/backend/cmd/rk/help_dump_test.go`: verify `tab url` appears in `help-dump` cleanly per `shll standards help-dump`.
- **Verification gates**: `just lint`, `just test-backend-race`.
- **PR Evidence**: CLI Before/After transcript via `just demo canonical-tab-identity-t1 --before` (`app/backend/tests/demo/canonical-tab-identity-t1.demo`) showing `xk tab url` (plain, `--short`, `--pane`, `--json`) and canonical URL / shorthand targets accepted by `xk mux` / `xk tab` / `xk board`.

## Affected Memory

- `run-kit/architecture/backend-packages`: (modify) Document `internal/tabaddr` extension (`RefKind`, `Ref`, `ParseRef`, `LooksLikeRef`, `FormatCanonicalURL`, `FormatShort` and leaf dependency on `internal/hosts`)
- `run-kit/architecture/cli`: (modify) Document `rk tab url`, universal canonical URL / slash-shorthand target resolution on `rk tab` and `rk board`, conflict checks, `IsSelf` fast-path, and human-readable remote output
- `run-kit/agent-messaging`: (modify) Document canonical tab URL and `[host/]{server}/(@N|%N)` target grammar across `rk mux send|await|capture|kill|process`, mixed-host `--any` rejection, `IsSelf` fast-path, and `/mcp` dispatch
- `run-kit/mcp`: (modify) Document URL/shorthand remote dispatch over `/mcp`, `RK_MCP_TOOL_CHILD=1` non-self target refusal, and `--host`/`-L` conflict handling

## Impact

- `app/backend/internal/tabaddr/` — new `ref.go`, `ref_test.go` (pure leaf package, adds one-way import on `rk/internal/hosts`).
- `app/backend/cmd/rk/` — new `target_resolve.go`, `target_resolve_test.go`, `tab_url.go`, `tab_url_test.go`; edits to `host_dispatch.go`, `owntab.go`, `tab.go`, `tab_show.go`, `tab_layout.go`, `tab_web.go`, `tab_code.go`, `tab_signal.go`, `board.go`, `mux_send.go`, `mux_await.go`, `mux_capture.go`, `mux_kill.go`, `mux_process.go`, and `help_dump_test.go` (if assertions enumerate `tab` children).
- `app/backend/tests/demo/` — new CLI demo script for Before/After transcript evidence.
- No frontend, Desktop Shell, daemon HTTP API, or MCP policy-table (`internal/mcp/policy.go`) changes in T1.

## Open Questions

None — all architectural decisions are settled in `fab/plans/sahil/26-12-14-canonical-tab-identity.md` and the T1 "Settle at intake" items have clear codebase-backed defaults captured in Assumptions below.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Primary tab identity is `<canonicalUrl>/{server}/{N}` (with optional `#%P` fragment) and T1 ships both URLs and `[host/]{server}/@N` / `%N` shorthand in `internal/tabaddr` | Locked in plan § Decisions already taken (`26-12-14-canonical-tab-identity.md`); matches SPA router and existing `tabaddr` leaf boundary | S:95 R:90 A:95 D:95 |
| 2 | Certain | Unregistered remote `http://`/`https://` tab URLs are accepted in CLI target position with `--host <url>` parity, rejecting userinfo and malformed segments | Locked in plan § Decisions already taken; Tailscale `WhoIs` is the auth layer | S:95 R:85 A:95 D:95 |
| 3 | Certain | `internal/tabaddr` takes a one-way leaf import on `internal/hosts` for `NormalizeOrigin` and `ValidateName` | Verified acyclic (`internal/hosts` imports only `apphome`, `fsatomic`, `validate`, stdlib, `yaml.v3`); explicitly proposed in plan § T1 Settle at intake for a single source of truth | S:85 R:85 A:95 D:90 |
| 4 | Certain | `tab layout` 1-arg disambiguation uses `tabaddr.LooksLikeRef`, while 1-arg `tab web add <target>` stays own-tab web target | Directly required by existing CLI contracts in `tab_layout.go` and `tab_web.go` so `tab web add https://example.com` is never misparsed as a tab ref | S:85 R:90 A:95 D:95 |
| 5 | Confident | Remote URL/shorthand dispatch without `--json` transparently calls the remote MCP tool in JSON mode and formats the verb's standard human output, while bare `--host` retains its existing `--json` requirement | Proposed in plan § T1 Settle at intake so `xk mux send https://…/hexokit/12 "hi"` works with zero extra flags without breaking existing `host_dispatch_test.go` contracts | S:75 R:80 A:85 D:75 |
| 6 | Confident | Keep `internal/mcp` `Table` unchanged at 34 tools in T1 (no `tab_url` or signal-verb MCP rows added); remote `tab mark/note/color/flair/owner` targets fail closed with exit 2 (`no MCP tool runs it`), matching `--host` | Plan notes `tab_url` over MCP is optional (T2 adds `url` to `tab_show`/`inventory`) and `xk tab url <remote-ref>` formats directly from `hosts.yaml`/URL with no network hop; avoids policy-table churn in T1 | S:70 R:80 A:85 D:75 |
| 7 | Confident | `xk tab url` resolves local pane-only `%N` targets to their enclosing `@N` via tmux `display-message`, and rejects remote pane-only `%N` targets (no `@N`) with a usage error | Canonical URLs require a `/{server}/{N}` window path segment; local tmux lookup is one bounded read while remote URL formatting stays zero-hop | S:65 R:85 A:85 D:75 |

7 assumptions (4 certain, 3 confident, 0 tentative, 0 unresolved).
