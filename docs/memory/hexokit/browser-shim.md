---
type: memory
description: "Agent browser opens via BROWSER=xk-browser (legacy rk-browser stripped on fallback), the Linux xdg-open shim, and xk browse. Covers managed installation, platform fallback, viewer routing, and doctor diagnostics."
---
# Agent Browser Opens

`xk browse` opens a supported target in the calling tab's web strip when the pane belongs to a tmux server covered by HexoKit. The web viewer uses its iframe engine and offers **Open in browser** when the site refuses framing. The desktop shell uses its native engine by default and uses the iframe engine when the viewer disables native rendering. See [lenses and layout](/hexokit/ui/lenses-and-layout.md).

## Managed openers

`xk agent setup` installs `xk-browser` on Linux and macOS and an `xdg-open` shim on Linux under `~/.local/share/hexokit/shims`. Under `shll`-managed installs (`<shll-home>/env` present), setup writes the `PATH` and `BROWSER=xk-browser` wiring into `<shll-home>/env.d/hexokit.sh`; on standalone installs it writes the shared marker block to shell startup files. New shells read the wiring. Direct `/usr/bin/open` calls on macOS open on the Mac host. See [shell startup and install gating](/hexokit/tmux-guard-shim.md#requirement-rk-agent-setup-installuninstall-contract).

Both shims are mode `0755` and embed the validated absolute rk path. A regular file belongs to setup when its second line exactly matches the shim's ownership header. Setup preserves foreign entries, including symlinks and empty files, and repairs missing execute bits on owned scripts. `--uninstall` removes the owned shims and the shared block under the installer consent rules. See [agent setup](/hexokit/agent-state.md).

Each shim probes the embedded executable up to 15 times at 0.2-second intervals before falling back. When rk is executable, the shim uses `exec "<abs-rk>" browse "$@"`. On fallback the shim checks for refused schemes, emits a diagnostic, and executes the platform opener with the original arguments. Linux resolution skips the managed directory and relocated copies of either browser shim. macOS uses `/usr/bin/open`. Fallback clears `BROWSER` when it is `rk-browser` to prevent recursive lookup by the real opener.

## `xk browse` routing

`rk help browse` and `xk skill display` describe the opener contract.

- One HTTP or HTTPS URL, absolute local `file://` URL, or `:PORT` can route. JavaScript and data URLs are refused even when the remaining arguments would pass through.
- Each invocation resolves the socket from the captured `$TMUX`, looks up `$TMUX_PANE` and its window, and checks that socket's valid HTTP(S) `@rk_srv_origin` for coverage. A pane with `DISPLAY` set can route. See [explicit GUI opens](/hexokit/gui.md#agent-verbs).
- Outside a covered pane, with non-routable arguments such as opener flags, bare paths or other schemes, or on HTTP transport failure, rk process-replaces itself with the real platform opener and preserves the original argv. A rejection from a reachable daemon is reported as an error.
- The daemon validates the pane and target, normalizes the URL, and persists the web slot, layout and selection in tmux. A full strip leaves its contents intact, sends a notice with the target, and makes `xk browse` print the original target to stderr and exit successfully. See the [open-url API](/hexokit/api-and-sockets.md#agent-browser-opens).
- A subscribed viewer can reach the calling tab through **Show** in the toast or **Link: Show last agent link** in the palette. With zero subscribers to the calling server, Web Push links to the calling tab. See [viewer notice behavior](/hexokit/ui/updates-and-notifications.md#agent-link-notices) and [Web Push](/hexokit/pwa-and-push.md#web-push-notifications).

## Doctor

The `browser opener shims` row checks the owned scripts, their embedded executable, and the current shell's `BROWSER` and `PATH`.

| State | Verdict |
|---|---|
| Absent shim or foreign entry | OK with an installation or ownership note |
| Unreadable or non-executable owned shim | FAIL with a permissions or repair hint |
| Invalid or unusable embedded rk path | FAIL with a reinstall hint |
| `BROWSER` differs from `rk-browser` | FAIL with a new-shell hint |
| `rk-browser` or Linux `xdg-open` resolves away from its shim | FAIL with a PATH-ordering hint |
| Healthy shell resolution | OK with a resolution note. A missing real `xdg-open` is informational on Linux. |

## Design Decisions

### Stable shell and shim entry points

**Decision**: Export the bare executable name `rk-browser` and keep `xk browse` callable as a permanent machine entry point. Derive pane and daemon identity per invocation.
**Why**: Opener consumers can execute one bare name consistently. Installed scripts and long-lived panes depend on stable entry points and current server resolution.
**Rejected**: Embedding an rk subcommand in `BROWSER` or injecting per-pane routing variables at pane creation. Consumers parse command strings differently, and per-pane values can become stale.
*Introduced by*: 261205-envj-route-agent-browser-opens-to-viewer
