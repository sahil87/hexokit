# HexoKit skill: address

Depth for one job: **addressing hosts, workspaces, tabs, panes, surfaces, and web tabs** across browsers, Desktop Shell, CLI, and MCP. This is a static topic page (`xk skill address`); the [core bundle](../skill.md) covers when to reach for HexoKit at all. Everything here is byte-identical on every invocation.

## The addressing ladder

Canonical HTTPS URLs are the primary cross-host identity (`path = tab`, `#fragment = target inside the tab`):

| Level | Canonical URL | Slash shorthand | Bare local |
|-------|---------------|-----------------|------------|
| **Host** | `https://<host>` | `<host>/…` | — |
| **Workspace** | `https://<host>/{server}` | `{server}/…` | `-L {server}` |
| **Tab** | `https://<host>/{server}/{N}` | `[host/]{server}/@N` | `@N` / `=session:window` |
| **Pane** | `https://<host>/{server}/{N}#%P` | `[host/]{server}/%P` | `%P` |
| **Surface** | `https://<host>/{server}/{N}#<surface>` | `[host/]{server}/@N/<surface>` | `@N/<surface>` / `<surface>` |
| **Web tab** | `https://<host>/{server}/{N}#web/<n>` | `[host/]{server}/@N/web/<n>` | `@N/web/<n>` / `web/<n>` / `<n>` |

- `<surface>` ∈ `{tty, web, code, gui}`; `1 ≤ n ≤ 16`.
- Canonical URLs emit `/{server}/{N}` without `@`; parsers accept `/{server}/{N}`, `/{server}/@N`, and `/{server}/%40N` with exactly two path segments and no query string or userinfo.
- Invalid fragments: empty `#`, bare integer `#2` (require `#web/2`), non-`web` indices (`#code/1`, `#tty/1`, `#gui/1`), and pane+surface combos (`#%7/web`, `#tty/%7`).
- Clicking or pasting a canonical URL in the web UI or Desktop Shell preserves the fragment, auto-shows absent surfaces, selects `#web/<n>` or `#%P`, and strips the hash once applied.

## Discovery verbs

```sh
xk whoami -q                   # this host's canonical HTTPS origin (empty if local-only)
xk url                         # local config-derived bind origin (http://127.0.0.1:<port>)
xk tab url                     # canonical URL of your own tab
xk tab url --pane              # include #%P of your own pane (or agent pane)
xk tab url web/2               # own tab's web tab 2 -> <origin>/{server}/{N}#web/2
xk tab url @12/code --short    # slash shorthand -> [host/]{server}/@12/code
xk tab url --json              # {url, short, host, canonical, server, window, pane?, surface?, index?}
```

- `xk whoami` reports this machine's routable HTTPS identity (`tsnet` or host `tailscale serve`); `xk url` reads the local bind address (never a liveness probe).
- `xk tab url` resolves omitted `@N` (`tab url`, `tab url code`, `tab url web/2`, `tab url 2`) to the caller's own tab from `$TMUX_PANE` / `$TMUX`. `--pane` cannot combine with a surface ref (exit `2`).
- When neither `tsnet` nor `tailscale serve` is active (or the daemon is stopped), `xk tab url` falls back to `http://127.0.0.1:<port>/…` with `"canonical": false` in `--json` — local-only, never routable across machines.

## Routing and security contract

- **Local fast-path (`IsSelf`)**: when a URL's origin or `[host/]` token matches this host, `xk` executes directly against local tmux (`-L <server>`) with **zero HTTP/MCP hop** — even when `xk serve` is stopped.
- **Ad-hoc remote HTTPS URLs**: any `https://<peer>/{server}/{N}[#<frag>]` works directly without prior `hosts.yaml` registration; Tailscale / HTTPS auth at the remote endpoint is the trust boundary.
- **Host aliases (`[host/]{server}/…`)**: `host` resolves via `hosts.yaml` (`xk hosts list`) or local self-names; unknown aliases exit `2` before any network call.
- **Fail-closed conflict checks**: combining a target that carries a host or workspace with a conflicting `--host` or `-L`/`--server` flag exits `2` before any tmux or network call.
- **No transitive hops**: inside an MCP tool child (`RK_MCP_TOOL_CHILD=1`), non-self targets exit `2` (`cross-host tab targets are not available inside an MCP tool call`).

## Verb compatibility matrix

| Verb family | Accepted targets | Surface / pane rules | Remote `/mcp` |
|---|---|---|---|
| `xk mux send\|await\|capture\|kill\|process` | Canonical URL, `[host/]{server}/(@N\|%P)`, `%P`, `@N`, `=sess:win` | `#tty` and `@N/tty` accepted (targets the tab's agent pane; rewritten to `@N` over `/mcp`). `#web`, `#code`, `#gui` rejected (exit `2`). | Yes |
| `xk tab show\|layout\|code\|web ls\|web add` | Canonical URL, `[host/]{server}/@N[/<surface>[/<n>]]`, `@N`, `=sess:win` | Bare `%P` without `@N` rejected (exit `2`). | Yes (except `tab color\|mark\|note\|flair\|owner`, local-only) |
| `xk tab web rm\|select\|mv` | Same + `#web/<n>`, `@N/web/<n>`, `web/<n>`, `<n>` | Requires a `web/<n>` slot `1..16` (exit `2` if missing). | Yes |
| `xk board pin\|unpin\|reorder` | Canonical URL, `[host/]{server}/@N`, `@N`, `=sess:win` | Bare `%P` rejected (exit `2`). | Yes |

### Explicit non-URL surfaces

These commands do **not** take canonical URLs or `[host/]` prefixes:

- **`xk code exec --tab [@N]`**: local tmux tab target only (`@N` or omitted for own tab); remote targets exit `2`.
- **`xk cron add`**: uses `--role` / `--session` / `--pane` with `--target-server <server>` (separate flags, not a URL).
- **Raw MCP tools** (`send`, `capture`, `await`, `tab_layout`, `tab_web`, `board`, …): take separate `server` and `target` fields (`%N` or `@N[/<surface>[/<n>]]`) scoped to the connected host.

## `@N` live-handle lifetime

`@N` (and `/{server}/{N}`) is a **live tmux window handle**: it survives tab renames, reorders, group moves, and daemon restarts, and is unique per tmux server. It **resets** if the tmux server is killed or restored from a layout snapshot. Keep durable work identity in fab change IDs, git branches, and PR URLs, and resolve fresh URLs from `xk tab url` / `xk mux inventory --json`.
