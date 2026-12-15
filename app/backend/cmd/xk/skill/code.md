# HexoKit skill: code

Depth for one job: **acting inside the `code` lens editor** — running any VS Code palette command (and the 171 `pr.*` commands of the GitHub Pull Requests extension, plus everything else in the open window) from the shell. This is a static topic page (`xk skill code`); the [core bundle](../skill.md) covers when to reach for HexoKit at all. Everything here is byte-identical on every invocation.

The bridge is an agent-reachable `executeCommand`: the `rk-code-bridge` extension (installed by `xk code-server install`/`update`) opens one same-user Unix socket per open folder and serves one-request-per-connection NDJSON; `xk code exec` is the shell side. It exists because code-server exposes no command channel — its CLI only opens files, and a URL's `payload=` only supports `openFile`. Reach for it when the job is a palette command: refresh a PR list, focus a sidebar, open a diff.

Gate first, as always — HexoKit is optional and the bridge may have no live editor:

```sh
command -v xk >/dev/null 2>&1 || exit 0
[ -n "$(xk code editors 2>/dev/null)" ] || exit 0
```

If either check fails, skip every bridge step silently — describe the output in text instead.

## `xk code editors` — what is listening

```sh
xk code editors               # aligned rows: ID FOLDER TAB SERVER PID AGE EXT
xk code editors --json        # the host records as an array inside {"ok":true,"result":[…]}
```

An editor is one open code-server window with the bridge extension active (the bridge's records call it a host). Editors opened from a HexoKit-derived workspace file register their tab and server (`TAB`/`SERVER` columns, `-` when absent). Tab-less editors (user-opened windows, the `?folder=` degrade path) can match by folder or be selected with `--editor <id>`. Host records live under the HexoKit state dir, but liveness is re-derived on every call: a record counts only if its pid is alive AND its socket answers a ping. Records failing either check are pruned as a side effect. With zero editors, stdout is empty (`"result": []` under `--json`) and the command still exits 0. Gate on nonempty output.

## `xk code commands` — the palette, grep-able

```sh
xk code commands                            # one command id per line, sorted
xk code commands --folder /path/to/repo
```

Resolves an editor exactly like `exec` does, sends the bridge-internal `__commands`, and prints the full `vscode.commands.getCommands(true)` list — every palette command plus every extension command that the open window can execute. Pipe to `grep '^pr\.'` before you guess at ids.

## `xk code exec` — run a command

```sh
xk code exec pr.refreshList                                   # no args
xk code exec pr.checkoutByNumber 2908                         # a number arg (JSON literal)
xk code exec vscode.open '{"$uri":"file:///tmp/a.ts"}'        # object args pass verbatim
xk code exec workbench.action.focusFirstEditorGroup --json    # the bridge envelope nested in HexoKit's (see Output)
```

**Arg rules** — each positional after the command id is parsed as a JSON literal:

- `2908` → the number `2908`, not a string; `{"a":1}` / `[1,2]` pass through verbatim.
- Anything that is NOT valid JSON (a bare word like `main`) is sent as a string instead.
- A literal `--` ends flag parsing, so negative numbers and `-`-prefixed strings pass as args.

**`$uri` sugar** — an object exactly of shape `{"$uri":"<string>"}` at any nesting depth in the args is rewritten to `vscode.Uri.parse(...)` by the extension. No other coercion happens; plain path-like strings are NOT auto-converted. `vscode.open` and `vscode.diff` want Uris:

```sh
xk code exec vscode.diff '{"$uri":"file:///…/a.ts"}' '{"$uri":"file:///…/b.ts"}' "review: a.ts"
```

**Output**: on success stdout carries the result JSON (`null` prints `null`); `--json` prints the bridge's response envelope nested verbatim inside HexoKit's standard envelope — `{"ok":true,"result":{"ok":…,"result":…}}`, where the outer `ok` mirrors HexoKit's exit code and the inner `ok` is the bridge's. Failures print `error: <kind>: <message>` on stderr; `kind` ∈ `unknown-command` · `threw` · `timeout` (default 30s, tune with `--timeout`) · `bad-request`. A dial/read failure prints `error: <message>` with no kind.

### Editor resolution

- `--editor <id>` wins (ids come from `xk code editors`).
- Else `--tab [@N]` matches an editor by its registered tab+server **directly** (bare `--tab` = your own tab). `--tab` takes a **local tmux target** (`@N`, not a canonical URL — remote targets exit `2`; see [`xk skill address`](address.md)). The folder match — the tab's `@rk_win_code_root` (written by `xk tab code set`), then the cwd default — remains the fallback for editors registered without a tab.
- With no flags, a caller inside tmux tries its **own tab** first (skipped silently outside tmux), then the folder ladder below. An explicit `--folder` skips the own-tab step.
- Else the target folder — `--folder <path>`, or by default the git toplevel of the cwd — is matched against each editor's folder: exact match first, then longest-prefix (path-component aware, so a worktree under a registered repo resolves to the repo's editor). An exact folder match must be unique. If several editors match, use `--editor <id>` to resolve the ambiguity.
- No match and exactly one live editor → it is used, with a `using editor <id> (<folder>)` note on stderr. Several → exit 1 listing them. None → exit 1 with the open-the-lens hint.
- `--all` fans out to every live editor (ignoring `--tab`): one `<hostId>\t<result JSON>` row per editor on stdout (`--json` → `{"ok":true,"result":[{hostId, folder, response}]}`). Exit is 1 when any editor errored, else 0 (under `--json` that failure reads `ok:false` with the per-editor array still carried in `result`).

`--editor`, `--tab`, and `--folder` are mutually exclusive (usage error). `xk code commands` takes the same three flags.

### Exit codes

- `0` ok · `1` operational (no editor, dial failure, `timeout`/`threw`/`unknown-command`/`bad-request`) · `2` usage (missing command id, `--editor` with `--folder`, unknown flag, stray arg).
- `unknown-command` exits 1 and appends a `did you mean:` list of the five closest command ids (fetched from the editor's `__commands`) on stderr.

## Recipe: prepare a PR for review

The motivating case. The PR extension already detects the PR of the checked-out branch — the bridge's job is the last mile (refresh, focus, open the right diffs), not the checkout:

```sh
gh pr checkout 2908                                        # in the folder the code lens latched
xk code exec pr.refreshList                                # pick up the branch's PR
xk code exec workbench.view.extension.github-pull-requests # focus the PR sidebar
xk code exec vscode.diff '{"$uri":"file:///…/a.ts"}' '{"$uri":"file:///…/b.ts"}' "review: a.ts"
xk notify "PR ready in the code tile" --title review
```

## Gotchas

- The code surface's folder is the tab's `@rk_win_code_root` tmux option — set it with `xk tab code set [@N] <folder>` (prints the absolute path); the tile opens a derived `.code-workspace` file (`?workspace=`) whose settings carry the tab identity into the editor.
- The editor-side context-menu/palette actions (Open in Web Tile, Send to Agent, Copy Reference, Open Port) exist for **humans** — they shell out to `xk tab web add`/`xk mux send` from the extension host. Agents keep `xk code exec`.
- Resolution never caches: a stale record that fails the pid+ping check is pruned on every call, and the next call re-enumerates from the sockets (the registry is a discovery hint only).
- Security posture is **same-user-only**: file sockets (0600, dir 0700) under the user's state dir, never TCP — anything the caller does through the bridge it could already do as the same user. A page in the user's browser cannot reach the socket; a same-user process can.
- The off switch is the managed profile's VS Code setting `rk.bridge.enabled` (seeded true at install). An editor running an extension older than the bundled one draws a version-skew warning on stderr suggesting `xk code-server update`.
- `xk code exec` inherits `workbench.action.terminal.sendSequence` reachability — equivalent to typing in the terminal, which the calling shell can already do; keep it same-user.
- `xk doctor` carries a `code bridge` row (installed extension + live editor count) — check it when resolution reports no editor.
