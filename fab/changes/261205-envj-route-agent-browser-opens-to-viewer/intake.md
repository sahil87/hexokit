# Intake: Route Agent Browser Opens to the Viewer

**Change**: 261205-envj-route-agent-browser-opens-to-viewer
**Created**: 2026-12-05

## Origin

Promptless dispatch from `/fab-proceed`. The description was put together from a conversation with the user. The observed failure that started it:

> Codex created a draft PR and printed `Failed to open browser for https://github.com/sahil87/fab-kit/pull/750: No valid browsers detected. You can specify one in BROWSER environment variable`.

The host (the dev box) is headless. The person is watching through HexoKit: the web dashboard, or the desktop app on their own machine. Tools open links in one of two ways:

- through `$BROWSER` (gh, Python `webbrowser`, and Codex's opener, which names the variable explicitly);
- through `xdg-open` (for example Node's `open` package).

Today HexoKit intercepts neither. The conversation checked this: no `BROWSER` or `xdg-open` handling exists in `app/backend`, `app/desktop/src`, `app/frontend/src` or `scripts/`. The only `xdg-open` use is `rk gui open` (`app/backend/cmd/rk/gui_open.go`), which runs it on the GUI display.

The user settled ten decisions in that conversation (recorded verbatim under What Changes and graded Certain or Confident in Assumptions). They left four questions open, to be deferred if still unresolved: the exact subcommand name, the attention signal, how viewer presence and engine are detected, and how `xdg-open` handles non-URL arguments.

## Why

**Problem.** When an agent in a HexoKit pane on a headless host opens a URL, the open fails on the host and the agent reports an error. The link never reaches the person, who is watching from somewhere else: a PR link, a local dev server, an OAuth page, a generated HTML report. The agent's "here, look at this" moment is lost, and agents read a failing opener as a failure of their own task.

**If we don't fix it.** Every `gh pr create --web`, `gh browse`, Codex PR open, `npm run dev -- --open` or Python `webbrowser.open` from inside a HexoKit pane keeps printing host-side errors. Users then copy URLs out of terminal scrollback by hand, which defeats the inbuilt web tile.

**Why this approach (and not `rk tab new -e BROWSER=…`).** HexoKit keeps running into the same class of bug: values that change get copied into an environment at pane birth and then freeze there.

- #315: direnv/`RK_*` leaked into the user server's global environment, fixed with `sanitizeEnv`.
- `syncServerDeploymentEnv`: panes born with a stale `RK_PORT`.
- #1175: launchd-injected environment baked into every agent.
- #1118: dispatch panes missing interactive-shell environment.
- The tmux-guard PATH prepend was overtaken by a later `brew shellenv`.

The fix has been the same every time: strip the value from panes and derive it at request time (for example `@rk_srv_origin` instead of re-leaking `RK_PORT`). Putting `-e BROWSER=…` on `rk tab new` would cause three problems:

1. It covers only one of many ways a pane is born: UI `+ New`, splits, `fab dispatch open` (which calls tmux directly), cron respawn, session restore, `wt`, and a user's own `tmux new-window`.
2. It freezes a value at pane birth that can't be corrected for live panes.
3. It creates a second source of truth.

**Rejected.** Instead, `BROWSER` is a constant bare executable name, installed once by `rk agent setup` in the shell-startup block that already exists. Everything that varies (pane, daemon, viewer) is derived on each call.

## What Changes

### 1. Shell-startup wiring: one line added to the existing `rk agent setup` block

Add `export BROWSER=rk-browser` to the **same**, already existing, marker-owned startup block that prepends `~/.local/share/rk/shims` for the tmux guard (`tmuxGuardPathBlock` in `app/backend/cmd/rk/agent_setup.go`, markers `# >>> rk tmux guard >>>` / `# <<< rk tmux guard <<<`). Do not add a new block. The resulting block:

```sh
# >>> rk tmux guard >>>
export PATH="$HOME/.local/share/rk/shims:$PATH"
export BROWSER=rk-browser
# <<< rk tmux guard <<<
```

- The value is a **bare constant name**: no path, port or pane id, resolved through PATH. It can never go stale, and duplicate copies (nested shells, re-sourcing) are harmless because they are identical.
- The marker lines stay frozen. `markerBlockBounds` matches on the markers alone, so existing hosts converge in one in-position rewrite on the next `rk agent setup` run, under the existing consent, diff and `--dry-run` flow. Uninstall still strips the whole region. No migration and no new block.
- The startup-file set is the existing `tmuxGuardStartupFiles(home, zdotdir)`: `.zshenv` (in `$ZDOTDIR` when set), `~/.bashrc`, and `~/.bash_profile` only if it already exists.
- `BROWSER` must be a single executable with **no arguments**, because consumers disagree on how to parse it: some shell-split it, some substitute `%s`, some exec the whole string. That is why a dedicated executable name is used rather than `rk browse`.
- The `rk shell-init zsh|bash` PATH re-assert (`shimPathReassert` in `app/backend/cmd/rk/shell_init.go`) already moves the shims dir back to the front of PATH, which helps the `xdg-open` shim. `BROWSER` needs no re-assert because it is a name, not a PATH-ordering contest.
- The block name says "tmux guard" but now carries more than the guard. The name stays as is: markers are frozen ownership keys, and renaming them would orphan installed blocks.

### 2. Two new shims in `~/.local/share/rk/shims`

Install `rk-browser` and `xdg-open` next to the existing `tmux` shim, both managed by `rk agent setup`:

- `BROWSER=rk-browser` covers tools that read `BROWSER`, and keeps working even when a later PATH prepend puts the real `xdg-open` ahead of the shim.
- The `xdg-open` shim covers tools that call `xdg-open` directly.

Follow the tmux-guard shim's patterns exactly (`docs/memory/run-kit/tmux-guard-shim.md`):

- **Script.** A self-healing `#!/bin/sh` script. Line 2 carries an ownership marker (e.g. `managed-by: rk agent-setup (browser shim)` / `(xdg-open shim)`). Mode 0755. It embeds the `resolveRkPath`/`validateHookPath`-validated **absolute** rk path, not the bare name `rk`.
- **Stages.** Probe (the 15 × 0.2 s budget when the embedded rk path is momentarily not executable, e.g. during a brew relink), then `exec "<abs-rk>" <subcommand> "$@"`, then **fail open**. Fail open means: resolve the real `xdg-open` with a `set -f` + `IFS=:` PATH walk that skips empty entries, the separator-normalized shims dir, and any candidate whose head sniffs as an rk shim; then exec it with the original argv after exactly one stderr notice. As in `tmuxShimScript`, the first `exec ` line must spell the rk path literally, so that doctor can parse it.
- **Variables.** All shell variables are `_rk_`-prefixed and scrubbed before every exec.
- **Install rules.** Same as the tmux shim: consent before writing (`--yes` / non-TTY refusal); idempotent replace-in-place; a marker-less file already at the path is left untouched with a skip note (ownership keys on existence via `readFileIfExists`); a lost exec bit is repaired; exact removal on `--uninstall`.
- **Gating.** The `BROWSER` line rides the shared block, so it must only point at something that exists. Install-gating follows the existing rule: the block is written only when the shims are in place.
- **Aliases.** Whatever subcommand name the shims exec becomes a **permanent machine-invoked contract** (cli-layering delegation rule 3). A later rename must ship with a permanent hidden alias, the same class as `tmux-guard` and `agent-hook`.

**Platform scope.** On macOS hosts the `xdg-open` shim is not installed: tools there call `/usr/bin/open`, which cannot be shimmed this way. Installing an `xdg-open` there would also make `command -v xdg-open` succeed where it used to fail, which can change which opener a tool picks. `rk-browser` and the `BROWSER` line are installed on both platforms. On darwin, pass-through execs `/usr/bin/open`, so `BROWSER`-respecting tools (gh, Python) in a tracked pane on a Mac host still route through rk. That is partial coverage, not a goal.

### 3. New rk subcommand backing the shims

Both shims exec one rk subcommand: **`rk browse <url>`** (user decision). It must stay consistent with `docs/specs/cli-layering.md` and the shll toolkit standards (`shll standards`). It is a human-usable conversation verb, like `notify` and `present`, so a flat root verb fits § "Stays flat". The shim-facing entry point is machine-invoked, so rule 3 applies to it.

Behavior:

1. **Argument intake.** It accepts the `$BROWSER` form (a single URL argument) and the `xdg-open` form (a single argument). When called through the `xdg-open` shim, it uses `DisableFlagParsing` + `ArbitraryArgs` so xdg-open's own flags (`--help`, `--version`, `--manual`) reach the pass-through instead of being parsed by cobra.
2. **Pass-through when not in a tracked pane.** Pass through and behave exactly as the real opener would when any of these holds:
   - `$TMUX_PANE` is unset;
   - the pane's tmux server is not covered by rk (no valid `@rk_srv_origin` on the pane's own server, read through the captured `$TMUX` socket the way `resolveOrigin` rung 2 does; the env/default rungs do **not** count as coverage);
   - the argument is not a routable URL (see 4).

   Pass-through finds the real `xdg-open` with a `findRealTmux`-style scan (`findRealXdgOpen(pathEnv, shimDir)`) that skips the shims dir and anything that sniffs as an rk shim. It then process-replaces itself (`syscall.Exec`) with the original argv, preserving stdio, exit code and signals. It must **never** exec the shim itself, which would loop.
3. **Everything variable is derived per call.** The calling pane comes from `$TMUX_PANE`, then its window `@N` and server through `internal/tmux`. The daemon comes from `resolveOrigin` (the pane-side `@rk_srv_origin` resolver that `rk url` and `rk notify` use). The viewer situation comes from the daemon. Nothing is cached in env.
4. **URL validation (Constitution I).** Parse with `net/url`. Routable schemes are `http`, `https` and `file`. Localhost or loopback hosts and `:PORT` targets resolve through the existing `present.ParseTargetWithOrigins` (the same parser `rk tab web add` uses: `:PORT` and localhost URLs become the relative `/proxy/<port>/` form, files are served live). Any other scheme (`mailto:`, `vscode:`, …) passes through to the real `xdg-open`. `javascript:` and `data:` are refused outright and never forwarded. Every subprocess is an argv-slice `exec.CommandContext` with a timeout.
5. **Exit fast and 0 when handled.** Once the URL is accepted for routing, the command exits 0 quickly, because agents report a failing opener as an error. If no one is viewing, the URL becomes a notification, not an error. If the daemon cannot be reached, it passes through to the real opener (today's behavior), so an unreachable daemon is never worse than today.

### 4. Destination: always the calling tab's web strip
<!-- clarified: simplified in discussion — the inbuilt browser is the only destination; the web tile's existing engines decide how it renders -->

**One action for every routable URL**: write it into the calling tab's web strip and show it — the same operation as `rk tab web add @N <target> --show` (`webAddShow` in `app/backend/cmd/rk/tab_web.go`): add the web tab, add the `web` surface to the tab's layout if it is absent, and select the new web tab. Web tabs persist as `@rk_win_*` options, so the write is durable before the request succeeds (Constitution II) and survives daemon restarts. Localhost, `:PORT` and `file` targets normalize through the existing `present.ParseTargetWithOrigins` (the relative `/proxy/<port>/` form; files are served live).

**Showing on the calling tab is the default, not an exception.** It is the agent's own tab, and a local browser would pop up too. Nothing needs to know which tab a viewer is on to decide what happens to the layout.

**Rendering is the existing web tile's job, by engine. Nothing new is built for it:**

- **Desktop app — inbuilt browser = Chromium.** The native engine (`components/web-frame-native.tsx`, a guest `WebContentsView`) already renders every web tab by default (`selectWebEngineKind(canShellWeb(), nativeEnabled)`; the per-viewer `hexokit-web-native-engine` preference defaults on). It renders GitHub and other sites that refuse framing.
- **Browser — inbuilt browser = iframe.** The iframe engine renders what allows framing. For external addresses it already calls `GET /api/frame-check` and, on a refusal, renders the in-tile error surface "`{host}` refuses embedding" with an **Open in browser ↗** button (`docs/memory/run-kit/ui/lenses-and-layout.md` § Error states). That button is the link the user clicks to open the page in their own browser; because it is a user click, popup blockers don't interfere.

So there is no per-link routing table, no new probe, no "Open" toast for external links, no `shell.openExternal` path, and **no `app/desktop/src` change**. Removing the per-viewer engine preference (making native the only engine in the app) is out of scope.

**Edge cases:**

- **Same URL already in the strip:** select the existing web tab instead of adding a duplicate.
- **Strip full** (`tmux.MaxWebTabs`, 16): nothing is added; the URL goes out as a notification (§ 5) and the command still exits 0.
- **`rk gui open` must skip the shim.** It is no longer a routing rung, but it calls `xdg-open`, and with the shim first on PATH `rk gui open <url>` from a tracked pane would land in the web tile instead of the GUI desktop. It resolves the real `xdg-open` through the shared shim-skipping `findRealXdgOpen`. The gui display block exports `DISPLAY` into panes, so a non-empty `$DISPLAY` must not by itself cause a pass-through.

### 5. Daemon side: endpoint + notice

A new **POST** endpoint (Constitution IX). Illustrative shape: `POST /api/windows/{windowId}/open-url` with body `{"url": "...", "pane": "%12", "server": "..."}`. The daemon re-validates the URL and the window id server-side, performs the web-strip write and show (§ 4) **before** answering (Constitution II), then sends a notice:

- **Viewers connected:** broadcast one small `open-url` event on the existing live-update stream (`app/backend/api/sse.go`) carrying the server, window id, tab name and URL host. The daemon does not track which tab or engine a viewer uses; each viewer decides for itself (§ 6). No presence state, no heartbeat.
- **Nobody connected** (zero live-update subscribers for that server — ephemeral process state, exempt under Constitution II): send a push through the existing push path (`push.Notify`, which already takes a same-origin deep-link URL). The body names the host and the tab; the deep link is the calling tab's route (`/$server/@N`), where the link is waiting in the web strip. The service worker's same-origin guard (`sameOriginPath` in `app/frontend/public/sw.js`) is not relaxed.

A CLI verb fronts the endpoint before any other door does (cli-layering § "New families for API-only capabilities": the verb is the contract). The MCP allowlist is **not** extended in v1.

### 6. Frontend

- **Viewer on the calling tab:** nothing new — the web strip and layout change arrive through the existing state stream and the web tile renders the link per § 4.
- **Viewer on a different tab:** on the `open-url` event, show a toast naming the tab (`Agent opened <host> in <tab>`) with a **Show** action that navigates to that tab (the new web tab is already selected). Uses the existing toast action slot (`app/frontend/src/components/toast.tsx`).
- **Constitution V.** Register the Show action in the command palette (e.g. `Link: Show last agent link`), so the toast's action has a keyboard path.
- **Constitution IV.** No new routes, no settings page, no new setting (Principle VII).

### 7. `rk doctor` row

Add a doctor check, mirroring the `tmux-guard shim` row's state table and its pure-over-injected `(home, pathEnv, lookPath, getenv)` design. It checks that `BROWSER` resolves to the `rk-browser` shim and that `LookPath("xdg-open")` resolves to the `xdg-open` shim (Linux). States:

| State | Verdict |
|-------|---------|
| not installed | OK + note |
| marker-less user file at a shim path | OK + note |
| unreadable shim | FAIL + permissions hint |
| embedded rk path dangling | FAIL + re-install hint |
| `BROWSER` unset or set to something else in this shell | FAIL + "open a new shell" hint (the as-planned transient right after setup) |
| `xdg-open` resolves elsewhere | FAIL + PATH-ordering hint |
| resolves to the shim, with no real `xdg-open` behind it | OK + note on a headless host (pass-through has nothing to exec, but routing still works in tracked panes). This differs from tmux, where a missing binary is fatal. |
| healthy | OK + note |

`[ OK ]` rows go through the quiet-gated `sink.Notef`; only `[FAIL]` rows use ungated stderr (toolkit Principle 9).

### 8. Docs and skill surfaces

- Help text for the new verb.
- The `rk skill` topic page covering it (the `docs/site/skill/*.md` → `cmd/rk/skill/*.md` sync, drift-guarded by `skill_test.go`), so agents know that `$BROWSER` / `xdg-open` reach the viewer.
- The `rk agent setup` consent summary lines for the two new shims.

### Out of scope for v1 / caveats

- **macOS hosts:** tools call `/usr/bin/open`, which can't be shimmed the same way, so a Mac host viewed remotely still opens links on its own screen. Note this in docs; don't solve it.
- **PATH-ordering bypass:** the `xdg-open` shim has the same bypass as the tmux guard (a later PATH prepend). `rk shell-init`'s re-assert already mitigates it, and `BROWSER` covers the tools that read it.
- **Running processes:** they keep their old environment. Newly started shells pick up the rc change.
- **Non-URL arguments to `xdg-open`:** bare file paths and directories pass through to the real `xdg-open` in v1. `file://` URLs from `$BROWSER` consumers (Python `webbrowser` emits these) do route.
- **Engine preference:** the per-viewer `hexokit-web-native-engine` switch stays; a desktop viewer who turns native off gets the iframe behavior (fallback button for sites that refuse framing).

## Affected Memory

- `run-kit/tmux-guard-shim`: (modify) the shared startup block gains `export BROWSER=rk-browser`; the shims dir holds three managed shims; install gating covers the new line; cross-reference the browser shim memory
- `run-kit/browser-shim`: (new) the `rk-browser` + `xdg-open` shims, `rk browse`, pass-through rules, URL validation, the always-the-web-strip destination, the endpoint, the `open-url` notice and push fallback, the doctor states, the macOS caveat
- `run-kit/agent-state`: (modify) the `rk agent setup` installer section lists the two new shim artifacts and their consent lines
- `run-kit/gui`: (modify) `rk gui open` resolves the real `xdg-open`, skipping the shims dir
- `run-kit/ui/updates-and-notifications`: (modify) the agent-link toast with a Show action
- `run-kit/pwa-and-push`: (modify) a second deep-link producer (agent link opened with nobody viewing)
- `run-kit/architecture/cli`: (modify) the new root verb and its permanent machine-invoked contract
- `run-kit/api-and-sockets`: (modify) the new POST endpoint and the `open-url` live-update event

## Impact

- **Backend CLI** (`app/backend/cmd/rk/`):
  - `agent_setup.go`: block constant, shim install/uninstall, consent summary.
  - A new `browse.go`, with a `findRealXdgOpen` shared with `gui_open.go`.
  - `doctor.go`: new row.
  - `shell_init.go`: verify the re-assert needs no change.
  - `origin.go`: a strict "covered" probe on top of `resolveOrigin`.
  - `tab_web.go` / `present`: reuse `ParseTargetWithOrigins` and the `webAddShow` semantics.
  - `skill/` topic page.
- **Backend API** (`app/backend/api/`): a new POST handler, the `open-url` event in `sse.go`, a route in the router, the push fallback through `push.Notify`, and an `api.md` spec row.
- **Frontend** (`app/frontend/src/`): handle the `open-url` event, the toast with Show, the palette entry.
- **Desktop shell** (`app/desktop/src/`): no change.
- **Tests:**
  - Go unit tests for the shim scripts, using the same shell-execution harness as the tmux shim tests, run hermetically over temp homes and never against a live tmux server.
  - Go unit tests for pass-through resolution, URL validation, the endpoint (write-before-answer, same-URL reuse, strip-full → notify, zero subscribers → push), and doctor states.
  - Vitest for the toast and palette entry.
  - Playwright e2e plus `just demo` recordings: web (a framing site and a refusing site showing the fallback button) and shell (the same refusing site rendering natively), since the result differs by engine.
- **Docs:** `docs/specs/cli-layering.md` (where the new verb sits), `docs/specs/api.md`, and the `docs/site/skill` page.
- **Dependencies:** none new.

## Open Questions

<!-- clarified: subcommand name = `rk browse`; attention signal = toast with Show; viewer detection = SSE broadcast, client-side decision -->
- Should the `xdg-open` shim handle non-URL file arguments (bare paths, e.g. `xdg-open report.html`) by serving them into the web tile, or pass them through? (Leaning pass-through for v1.)

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Install via `rk agent setup`, NOT via `-e BROWSER=…` on `rk tab new` or any pane-birth path | Discussed: user rejected pane-birth injection given the env-freeze bug history (#315, #1175, #1118, `syncServerDeploymentEnv`, brew shellenv) | S:95 R:70 A:90 D:95 |
| 2 | Certain | `export BROWSER=rk-browser` is a constant bare name added as one line to the existing `# >>> rk tmux guard >>>` block, not a new block | Discussed: user chose a constant PATH-resolved name that can never go stale; reuse of the existing marker-owned block | S:95 R:75 A:90 D:90 |
| 3 | Certain | Two shims, `rk-browser` and `xdg-open`, in `~/.local/share/rk/shims`, following the tmux-guard shim patterns (self-healing `#!/bin/sh`, embedded abs rk path, probe → exec → fail open, ownership marker) | Discussed: BROWSER covers tools that read it and survives the PATH-ordering gap; the xdg-open shim covers direct callers; BROWSER must be a single executable with no args | S:95 R:70 A:90 D:90 |
| 4 | Certain | Pane from `$TMUX_PANE`, daemon from `@rk_srv_origin` via `resolveOrigin`, viewer situation from the daemon, all derived per call | Discussed: user decision 4; Constitution II/X derive-don't-push | S:95 R:80 A:90 D:95 |
| 5 | Certain | Pass through to the real `xdg-open` (resolution skips the shim and anything that sniffs as one) when there is no `$TMUX_PANE` or the tmux server is not rk-covered | Discussed: user decision 5, the same pass-through design as the tmux guard | S:95 R:80 A:90 D:90 |
| 6 | Certain | Exit 0 quickly when the URL is handled; nobody viewing ⇒ notification, never an error | Discussed: user decision 6, since agents report a failing opener as an error | S:95 R:85 A:90 D:95 |
| 7 | Certain | Do not take focus: add to the calling tab's web strip (`@rk_win_*`, durable); show only when a viewer is on that tab | Discussed: user decision 7; reuses `webAddShow` / `rk tab web add` semantics | S:90 R:75 A:85 D:85 |
| 8 | Certain | Destination is always the calling tab's web strip, shown (web tab added, `web` surface added to the layout if absent, new tab selected); no per-link routing table | Discussed: user simplified to "everything opens in the inbuilt browser"; reuses `webAddShow` | S:95 R:75 A:85 D:90 |
| 9 | Certain | Rendering is the existing web tile's: native Chromium in the desktop app (default engine), iframe in the browser with the existing `/api/frame-check` "refuses embedding" + Open in browser ↗ fallback; no new probe, no Open toast, no `openExternal` path, no `app/desktop/src` change | Discussed: user's proposal; verified the native default (`selectWebEngineKind`) and the iframe error surface already exist | S:95 R:80 A:90 D:90 |
| 10 | Certain | `rk doctor` gains a row checking `BROWSER` and `xdg-open` resolve to the shims, mirroring the tmux-guard row | Discussed: user decision 9 | S:90 R:85 A:90 D:90 |
| 11 | Certain | Constraints: argv-slice `exec.CommandContext` + timeouts and URL validation (I), durable before acknowledged (II), no new routes or settings (IV), palette coverage (V), any new endpoint is POST (IX), derive don't push (X) | Constitution, cited by the user | S:95 R:80 A:95 D:95 |
| 12 | Certain | PR Evidence needs both web and shell `just demo` recordings | Constitution § PR Evidence: behavior differs by engine and touches shell paths | S:90 R:85 A:95 D:95 |
| 13 | Certain | macOS: `/usr/bin/open` is not shimmed; document the caveat only | Discussed: explicitly out of scope for v1 | S:90 R:85 A:80 D:85 |
| 14 | Confident | Block markers stay `rk tmux guard` despite the new BROWSER line | Clarified: user confirmed as shown. Markers are frozen ownership keys; in-position rewrite keys on them, so renaming orphans installed blocks | S:95 R:70 A:80 D:70 |
| 15 | Certain | Subcommand name `rk browse <url>`, a flat root conversation verb; becomes a permanent machine-invoked contract (rule 3) | Clarified: user chose `rk browse` over `rk open` and `rk tab web open` | S:95 R:60 A:85 D:90 |
| 16 | Confident | The xdg-open shim is Linux-only; rk-browser + BROWSER install on both platforms with a platform-native pass-through (`/usr/bin/open` on darwin) | Clarified: user confirmed as shown. Inferred from the macOS caveat; avoids making `command -v xdg-open` succeed on Macs | S:95 R:70 A:55 D:45 |
| 17 | Confident | Routable schemes are http/https/file; other schemes pass through; `javascript:`/`data:` are refused | Clarified: user confirmed as shown. Constitution I, plus the desktop shell's existing scheme-allowlist posture | S:95 R:75 A:65 D:55 |
| 18 | Confident | Daemon unreachable ⇒ pass through to the real opener (never worse than today) | Clarified: user confirmed as shown. Inferred from the pass-through design; alternatives are a silent exit 0 or a notify (which also needs the daemon) | S:95 R:80 A:60 D:50 |
| 19 | Confident | Same URL already in the strip ⇒ select the existing web tab instead of adding a duplicate | Avoids strip pile-up when agents re-open the same PR link; easy to change | S:50 R:85 A:70 D:65 |
| 20 | Confident | `rk gui open` resolves the real `xdg-open` through the shared shim-skipping `findRealXdgOpen`; `$DISPLAY` alone never triggers pass-through | Clarified: user confirmed as shown. Otherwise `rk gui open <url>` from a tracked pane would land in the web tile; rk's gui display block sets DISPLAY in panes | S:95 R:75 A:75 D:70 |
| 21 | Confident | Nobody viewing ⇒ push via `push.Notify` with a same-origin deep link to the calling tab, where the link waits in the strip; the SW `sameOriginPath` guard is not relaxed | Push already supports same-origin deep links; relaxing the guard is a security regression | S:55 R:80 A:75 D:70 |
| 22 | Confident | Doctor: no real xdg-open behind the shim is OK-with-note on headless hosts (not FAIL as with tmux) | Clarified: user confirmed as shown. Routing still works in tracked panes; only pass-through degrades | S:95 R:85 A:60 D:50 |
| 23 | Confident | MCP allowlist not extended in v1; the CLI verb fronts the new POST endpoint | Clarified: user confirmed as shown. cli-layering: the verb is the contract; MCP clients have no shell that opens URLs | S:95 R:85 A:65 D:60 |
| 24 | Confident | `xdg-open` with bare (non-URL) file paths passes through in v1; `file://` URLs route | Clarified: user confirmed as shown. User leaned "likely pass through in v1"; the routing table covers files reached via URLs | S:95 R:80 A:55 D:50 |
| 25 | Certain | Viewer on a different tab ⇒ toast naming the tab with a Show action (plus a palette entry); no new `@rk_win_*` option, unseen marker, or sidebar flag | Clarified: user chose the toast with Show | S:95 R:75 A:85 D:85 |
| 26 | Certain | Viewer notice = one `open-url` event on the existing live-update stream, each viewer decides by its own route; "nobody viewing" = zero subscribers for that server; no presence state or heartbeat; the daemon needs no engine knowledge | Clarified: user chose SSE broadcast; the simplification removed the engine half of the question | S:95 R:70 A:85 D:85 |
| 27 | Confident | Strip full (16 web tabs) ⇒ nothing added, the URL goes out as a notification, exit 0 | Keeps the exit-0 rule; agents never see an error for a full strip | S:50 R:85 A:70 D:65 |

27 assumptions (16 certain, 11 confident, 0 tentative, 0 unresolved).
