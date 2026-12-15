# HexoKit skill: display

Depth for one job: **putting visual content in front of the user** — a generated HTML report, a diagram, a dev server — from inside a tmux pane HexoKit manages. This is a static topic page (`xk skill display`); the [core bundle](../skill.md) covers when to reach for HexoKit at all. Everything here is byte-identical on every invocation; live values are symbolic — resolve the server URL at use-time with `xk url`.

Gate first, as always — HexoKit is optional and may be absent:

```sh
command -v xk >/dev/null 2>&1 && [ -n "$TMUX_PANE" ] || exit 0
```

## `xk present` — the primary recipe

One verb resolves the target, serves it if needed, and attaches it to the web tile of YOUR OWN window:

```sh
xk present ./mock.html              # a file — served live, attached
xk present ./dist/                  # a directory (index.html default)
xk present :5173                    # a port already serving → /proxy/5173/
xk present http://localhost:8080/x  # same, rewritten to /proxy/8080/x
xk present "$(xk url)/path"          # same HexoKit origin → /path
xk present https://example.com/app  # external URL — attached verbatim
```

The resolved URL prints to stdout (relative for `/present` and `/proxy` targets, absolute for external URLs); diagnostics go to stderr. Exit codes: `0` success, `1` operational failure (not in tmux, file missing, port not listening), `2` usage.

**`xk present` now opens the tile for the user** — it is an alias of `xk tab web add <target> --show`: the web surface is added to the tab's `@rk_win_layout` when absent (a full 3-tile layout yields its last slot) and the added tab is selected. When the user may be away, nudge them additionally:

```sh
xk present ./mock.html --notify            # message: "presenting mock.html"
xk present ./mock.html --notify "report ready"
```

The notify send is fail-silent (like `xk notify`) — never branch on it. On tailnet hosts where `canonicalUrl` is ready (`tsnet` or `tailscale serve`), `xk present --notify` and agent-link push notifications carry the canonical HTTPS tab URL (`<canonicalUrl>/{server}/{N}`) so they open cleanly on phones and tailnet devices; on local-only hosts they stay relative (`/{server}/{N}`).

## Browser opens from agent panes

Use `xk browse https://example.com/report` to open a link in your own tab's web
strip. The tile shows the selected URL immediately. The viewer can select
**Show** in the toast or **Link: Show last agent link** in the command palette
to jump to your tab. With no viewer subscribed to the tmux server, the daemon
sends a push that links back to the tab.

`xk agent setup` installs `rk-browser` and sets `BROWSER=rk-browser` for new
shells. It also installs an `xdg-open` shim on Linux. Tools that honor `BROWSER`
or call the Linux shim route HTTP, HTTPS and local `file://` URLs through
`xk browse`. Plaintext loopback URLs and `:PORT` use the existing port proxy.
Bare paths, opener flags and other schemes go to the platform opener, as do
opens outside covered panes or when the daemon cannot be reached. JavaScript
and data URLs are refused. On macOS, tools that call `/usr/bin/open` directly
still open on the host.

The browser tile offers **Open in browser** when a site refuses iframe
embedding. The desktop app's default Chromium engine renders the page in the
tile. A full strip keeps its existing tabs and sends a notification with the
link. The full target also prints to the agent's stderr so it remains available
when a push preview is shortened.

## Iteration

- **Re-present is the refresh verb** — re-running `xk present` on the same file/dir target bumps a cache-buster in the attached URL, so an open web tile re-navigates.
- File/dir targets serve from the LIVE filesystem — a plain browser reload already sees your edits; re-present only when the tile must re-navigate.

## Attach vs. standalone window

Default attaches to your own window — a window's web content is an indexed family (`@rk_win_web_1` first), so `xk present` appends a new tab when the window already has one. Use `--window` for the residual cases:

- an **external URL with no owning pane** (you are presenting something unrelated to your work),
- content that deserves its own **board-pinnable identity**.

```sh
xk present --window https://staging.example.com   # name from the host
xk present --window=report ./dist/                # explicit name
```

`--window` spawns a new tmux window in your session carrying `@rk_win_layout=web` (the web tile leads) with the target as `@rk_win_web_1`.

## Follow-up moves — `xk tab`

`xk present` is sugar over the `xk tab` family; the same verbs drive the follow-up:

```sh
xk tab url                       # print this tab's canonical URL (--short for [host/]server/@N, --pane for #%P)
xk tab url web/2                 # canonical URL of web tab 2 (<origin>/{server}/{N}#web/2)
xk tab web ls                    # the strip: index, '*' on active, url (--json for machines: {"ok":true,"result":{…}})
xk tab web select 2              # switch the tile to tab 2 (also @N/web/2 or https://…/{server}/{N}#web/2)
xk tab web rm 2                  # drop tab 2; slots above shift down
xk tab layout                    # print the effective layout (unset ⇒ tty)
xk tab layout 'h(tty,web)'       # set it (tree form; a legacy split-h:tty,web string still parses); --add/--rm/--promote/--cycle mutate through the verbs
```

Address another tab or web tab with a leading `@N`, a canonical tab/surface URL (`https://…/{server}/{N}[#web/<n>]`), or slash shorthand (`[host/]{server}/@N[/web/<n>]`) — e.g. `xk tab web ls hexokit/@5`; `-L <server>` names a foreign server when using bare `@N`. Opening a `#web/<n>` URL in the browser or Desktop Shell auto-shows the `web` surface and selects slot `<n>`. Depth: `xk tab --help`, [`xk skill address`](address.md).

## Proxy

Reach a local service through the HexoKit server using the proxy path:

```
/proxy/{port}/...
```

A service on port 8080 is available at `/proxy/8080/`. The **relative** form works from the frontend against whatever origin the user is on — `localhost` directly or behind a reverse proxy — so never compose an absolute `{server_url}/proxy/...`; hand the frontend the relative path and let it resolve. `xk present :8080` and `xk present http://localhost:8080/...` derive this form for you.

## Conventions

### Tmux user options

- `@rk_win_web_<n>` — the window's web-tab family (n = 1..16, dense): the attached web content the web tile shows; `@rk_win_web_active` is the 1-based tab the tile renders.
- `@rk_win_web_<n>_root` — the absolute serve root for a file/dir target held in slot n, resolved by the content-keyed `/present/<server>/<roothash>/...` route (the legacy `/present/<windowId>/<n>/...` form keeps serving for one release); set by `xk present` for file/dir targets. The URL survives slot renumbering and window kill while any window on the server still declares the root.
- `@rk_win_layout` — the surface layout tree (e.g. `web`, `h(tty,web)`; legacy `<shape>:<surface,...>` strings still parse); empty renders the default terminal. `xk present --window` sets `web` on the new window; `xk present` on your own window adds `web` to the layout when absent (`--show` semantics).

The retired `@rk_win_url` / `@rk_win_lens` / `@rk_win_present_root` are accepted only via compat for one release (translated onto the family). Legacy option names (`@rk_type`, `@rk_url`, `@rk_note`) are still read for now.

### SSE reactivity

Changes to tmux window options are picked up automatically by the HexoKit server via SSE polling — no manual refresh, no API call.

### Window lifecycle

Killing a tmux window kills the backing process. No separate cleanup step is needed.

## Appendix: the manual recipe (older HexoKit versions)

On an install too old to have `present`, spawn an iframe window by hand. Serve the content yourself (e.g. `python3 -m http.server --bind 127.0.0.1 <port> -d <dir> &`), then:

```sh
tmux new-window -n <name>
tmux set-option -w @rk_win_layout web
tmux set-option -w @rk_win_web_1 /proxy/<port>/<filename>
tmux set-option -w @rk_win_web_active 1
```

Change the page later by re-setting `@rk_win_web_1`. Every step SHALL fail silently if its prerequisite is unavailable (HexoKit missing, port in use, server fails to start) — skip the remaining steps without surfacing an error.
