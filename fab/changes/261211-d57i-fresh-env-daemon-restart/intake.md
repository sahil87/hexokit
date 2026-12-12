# Intake: Fresh-Environment Daemon Restart and a "Restart HexoKit" Menu Row

**Change**: 261211-d57i-fresh-env-daemon-restart
**Created**: 2026-12-11

## Origin

Conversational (`/fab-discuss` → diagnosis → `/fab-new`). The user shared a Settings → Agents screenshot: the MODELS card showed `agy · fetched 12h ago refresh due` and the warning

> agy: model discovery failed: agy models: exit status 1: Fetching available models...; Error: Please sign in to view available models. Launch the CLI without arguments to sign in.; using models cached at 2026-12-11T07:08:42Z

and said: "Even though if I use antigravity on a fresh terminal it works".

Diagnosis (verified on the box):

- The user's dotfiles (`~/.zshrc_env.sh`, sourced from BOTH `~/.zprofile` and `~/.zshrc`) export `AGY_ADC_AUTH=1` (plus `GOOGLE_GENAI_USE_VERTEXAI`, `GOOGLE_CLOUD_PROJECT`, `GOOGLE_CLOUD_LOCATION`) when gcloud ADC's quota project is `noon-lab-shared-dev`. That block landed in lifetracker commit `be8f5e6` at 2026-12-11 04:56 UTC.
- The `rk-daemon` tmux server was born at 04:40 UTC — 16 minutes earlier. The `hexokit serve` process was later restarted (19:46 UTC) but still lacked `AGY_ADC_AUTH`.
- Re-running `agy models` under the daemon's exact `/proc/<pid>/environ` reproduces "Please sign in"; adding ONLY `AGY_ADC_AUTH=1` fixes it (bisected against every var in the user's shell but not the daemon's). The three `GOOGLE_*` vars are irrelevant.
- `gig models agy --json --refresh` under the daemon env reproduces the exact Settings warning.

Then the user asked:

> First one: Make a plain restart load a fresh environment. It would start rk serve with the environment of whoever ran the restart, instead of the tmux server's old one. Does this change remove the need for the full flag in "rk daemon restart --full"?
> Also, along with this, add a Restart Daemon or Restart Hexokit option on the top right menu bar. That does the above.

The agent pointed out that "whoever ran the restart" is wrong for the UI path (the UI restart runs `rk daemon restart` inside an `rk-jobs` window on the same stale server) and risky for the CLI path (an agent shell would leak `CLAUDECODE`, `CLAUDE_CODE_*`, `TMUX_PANE`… into the daemon and every child it spawns). The user decided:

> environment should come from a fresh login shell.

## Why

**Problem.** A plain `rk daemon restart` (and `rk update`'s restart leg, and the UI's `POST /api/restart`) starts the new `rk serve` as a new session on the EXISTING `rk-daemon` tmux server. tmux builds a new session's environment from the server's global environment — the environment of whatever process first birthed the server, possibly days ago. `daemon.startSession` (`app/backend/internal/daemon/daemon.go`) already works around exactly this for three keys (`RK_PORT`, `RK_HOST`, `RK_CODE_SERVER_PORT`, passed via `-e`; see its doc comment "without -e a respawned serve would re-read a stale born-with value") and `syncServerDeploymentEnv` mirrors those three into the live server's global env. Every OTHER variable stays frozen at server birth. So a user who changes their dotfiles (new credentials, a new PATH entry, a new auth toggle like `AGY_ADC_AUTH`) cannot get it into the daemon with a restart; the only escape hatch today is `rk daemon restart --full`, which kills the whole tmux server and every sibling.

**Consequence if unfixed.** Everything the daemon spawns directly — `gig models` discovery behind Settings → Agents, headless agent runs (operator/cron/conductor `gig run`), job windows, code-server, gui, tunnels — runs with a stale environment. Failures look like auth bugs in third-party CLIs ("Please sign in") while a fresh terminal works, which is confusing and hard to diagnose. Agents inside tab panes are unaffected (their shells read dotfiles), which makes the split even more confusing.

**Why a fresh login shell, not the caller's env.** (Discussed — user decided.)
- The UI restart's caller is an `rk-jobs` window on the same stale server, so the caller env is stale by construction.
- A CLI caller inside an agent pane would push session-local junk (`CLAUDECODE=1`, `CLAUDE_CODE_SESSION_ID`, `CLAUDE_CODE_MESSAGING_*`, `TMUX`, `TMUX_PANE`, `AI_AGENT`, multi-line `ANTHROPIC_CUSTOM_HEADERS`…) into the daemon, and from there into every agent and gig run it spawns (a nested-`CLAUDECODE` agent misbehaves).
- "Works in a fresh terminal" is the user's mental model; a login shell started from a near-empty base reproduces exactly that, deterministically, regardless of who triggered the restart.
- It matches the existing autostart precedent: `internal/daemon/autostart` already starts the boot-time daemon through the user's login shell (`<shell> -lc <StartScript>`), with the shell read from the directory service (`loginShell`), and documents that the daemon reads `~/.zprofile` / `~/.bash_profile` but not the interactive rc file (`launchdRCHint`).

## What Changes

### 1. Login-shell environment capture (new, `internal/daemon`)

A new helper (suggested name `daemon.LoginEnv(ctx) (env []string, warn error)`, own file e.g. `internal/daemon/loginenv.go`, with seams for tests) that:

1. **Resolves the login shell** from the directory service, NOT `$SHELL` (reuse/extract the existing autostart `loginShell` logic — `launchd.go` reads it via the directory service on macOS, `systemd.go` via the passwd entry on Linux; extract to a shared helper both can call rather than duplicating). Fallback `$SHELL`, then `/bin/sh`.
2. **Runs it as a login, non-interactive shell from a near-empty base env** — `exec.CommandContext(ctx, shell, "-lc", script)` with `cmd.Env` set to a small passthrough allowlist taken from the current process:
   - `HOME`, `USER`, `LOGNAME`, `SHELL` (= the resolved shell), `LANG`, `LC_*`, `TZ`
   - `PATH` = a minimal system default (`/usr/local/bin:/usr/bin:/bin:/usr/sbin:/sbin`; the profile builds the rest — brew shellenv, nvm, etc.)
   - session-plumbing a fresh ssh/terminal login gets from PAM, which a profile won't recreate: `XDG_RUNTIME_DIR`, `XDG_SESSION_ID`, `XDG_SESSION_TYPE`, `XDG_SESSION_CLASS`, `DBUS_SESSION_BUS_ADDRESS`, `TMPDIR`
   - `TMUX_TMPDIR` (it decides where every tmux socket lives — losing it would split the daemon from its own servers)
   - stdin `/dev/null`, `cmd.Dir` = home, its own timeout (suggest 10 s), `WaitDelay` set.
   Non-interactive `-lc` (not `-lic`) — matches the autostart precedent and avoids interactive-rc noise (p10k instant prompt, `exec zsh` banners). Verified on this box: `env -i HOME=… USER=… SHELL=/usr/bin/zsh PATH=/usr/local/bin:/usr/bin:/bin XDG_RUNTIME_DIR=… DBUS_SESSION_BUS_ADDRESS=… zsh -lc 'printf "__RKENV__\0"; env -0'` yields `AGY_ADC_AUTH=1`, the full user PATH, and no `CLAUDECODE`/`TMUX*`. `-lc` took ~0.3 s.
3. **Script**: print a NUL-terminated marker then `env -0`, e.g. `printf '__RK_LOGIN_ENV__\0'; exec env -0`. Parse only the records after the marker (profile output before it is noise). The script must be valid in bash, zsh and fish (`printf` and `env` are external/builtin in all three; keep it a single simple command line, POSIX quoting — the `StartScript` precedent).
4. **Filters** the captured env: drop `TMUX`, `TMUX_PANE`, `PWD`, `OLDPWD`, `SHLVL`, `_`, and any key containing `=`-unsafe or empty names. On macOS also drop the `launchdInjectedEnv` names (autostart's existing list) so a CLI run under a launchd-started parent cannot re-inject them.
5. **Deployment binding keeps precedence**: the caller's `RK_PORT` / `RK_HOST` / `RK_CODE_SERVER_PORT` (as today: `-e` on new-session, raw-env mirror via `syncServerDeploymentEnv`) override whatever the profile set. `RK_DAEMON_LOG` stays as today.
6. **Fallback**: on timeout, non-zero exit, missing marker, or an implausible result (e.g. no `HOME`/`PATH`), return the current process env (minus the same filtered keys) and a warning error. The restart MUST NOT fail because capture failed; the warning is printed to stderr by the CLI (`warning: could not read a fresh login environment (<reason>); the daemon keeps its previous environment`) and lands in the job-window log for UI restarts.

### 2. Apply the captured env on every daemon start (`daemon.startSession`)

`Start()` and `StartWithBinary()` both go through `startSession`; that is where the env is applied, so `rk daemon start`, `rk daemon restart` (plain, `--force`, `--full`, `--via-launchd`'s in-process legs), `rk update`'s restart leg, and the UI's `POST /api/restart` (which runs `rk daemon restart` in a job window) all get it.

- **Live server** (`tmux.ServerAlive` true — the common restart case): replace the server's GLOBAL environment with the captured one — `set-environment -g KEY VALUE` for every new/changed key, `set-environment -gu KEY` for every key present in the server's current global env (`show-environment -g`) but absent from the capture (excluding tmux-internal keys). Generalises `syncServerDeploymentEnv` (keep its RK_* raw-mirror semantics on top). Then `new-session` as today (still passing the RK_* `-e` flags). Effect: the new `rk serve`, every later `rk-jobs` window, and every sibling session the daemon (re)creates after the restart (`ensureCodeServer`, `ensureGUI`, `ensureOpenAIMCP`, `ensureGHHooks`, tunnels started later) inherit the fresh env.
- **No live server** (birth, incl. after `--full`'s kill-server): the tmux client that births the server passes its own env to the server as the global env, so run the birthing `new-session` with `cmd.Env` = the captured env (+ RK_* binding). Today `runTmuxInDir` inherits the caller's env — which would leak an agent shell's `CLAUDECODE` etc. into a freshly born server; this closes that too.
- **No secrets in argv**: values like `CLOUDFLARE_*`, tokens, etc. must not appear on a command line visible to `ps`. Write the `set-environment` commands to a `0600` temp file (in the state home or `os.CreateTemp` under `$XDG_RUNTIME_DIR`/`TMPDIR`), apply with `tmux -L rk-daemon source-file <file>`, delete it in a `defer`. Values must be quoted for tmux's config parser (single-quote with `'\''` escaping, or tmux's `"`-escaping — pick one and unit-test values containing spaces, quotes, `$`, `#`, `;`, `\`, newlines; a value tmux cannot represent (e.g. embedded NUL impossible; newline — test it) is skipped with a debug log rather than breaking the file). For the birth path, `cmd.Env` is not argv-visible, so no file is needed.
- All tmux calls stay inside `internal/tmux` / the daemon package's existing `runTmux*` helpers with `exec.CommandContext` and timeouts (Constitution I, Process Execution). The sync is best-effort with its own bounded context (the existing `syncCtx` pattern) — a sync failure logs a warning and the start proceeds.

### 3. `--full` stays, with a narrower meaning

Answer to the user's question, to be reflected in help text and memory: a plain restart now refreshes the environment for `rk serve` and everything started after it; `--full` is still the only way to:
- refresh siblings that are ALREADY running (code-server, `rk-remotes` tunnels, `rk-gui`, `rk-openai-mcp`, gh-hooks) — they keep their old env until restarted;
- pick up a new tmux binary (the server process keeps running the old version);
- recover a wedged tmux server or one whose CWD inode was deleted.

Update `daemonRestartCmd.Long` (`app/backend/cmd/rk/daemon_restart.go`) to say so, e.g. a new paragraph:

```
Every start reads a fresh environment from your login shell (<shell> -lc, the
same way autostart starts the daemon) and applies it to the rk-daemon tmux
server, so changes to ~/.zprofile (or ~/.bash_profile, config.fish) reach the
daemon and everything it starts afterwards. Sessions that are already running
beside the daemon (code-server, remote tunnels, the gui desktop) keep their
environment until they restart; --full restarts them too.
```

and reword the `--full` paragraph to lead with "resets the tmux server itself". Also `rk daemon start --help` gets a one-line mention. Follow the toolkit's help-output standard (`shll standards`) for wording/shape.

### 4. "Restart HexoKit…" row in the top-bar overflow menu (frontend)

- New registry entry in `app/frontend/src/components/top-bar.tsx` beside `help` / `help-topics` / `keyboard` / `settings` / `whats-new`: `id: "restart"`, `modes: ["terminal", "board", "server", "host"]`, `menuOnly: true`, `menuGroup: "app"`, `barRender: () => null`, `menuRender: () => <RestartMenuRow />`. Placement: last row of the App section, just above the fixed version row (it is a maintenance action, keep it away from Help).
- `RestartMenuRow` in `top-bar-overflow-menu.tsx`: a `<button role="menuitem">` with `controlClass({ variant: "menu-row" })`, a restart glyph (reuse an existing icon from `top-bar-icons.tsx` if one fits, e.g. the Refresh glyph family; otherwise add one), label `Restart HexoKit…` (ellipsis = opens a confirm).
- **Confirm step**: clicking opens a small confirm Dialog (reuse the app's existing dialog primitive and the pattern of the protected-server dialog in `server-dialogs.tsx`, whose primary is already labelled "Restart HexoKit"). Copy suggestion: title `Restart HexoKit?`, body `The daemon restarts with a fresh environment from your login shell. Open terminals and the dashboard reconnect in a few seconds; agents in tmux keep running.`, primary `Restart`, secondary `Cancel`. Confirm calls the existing `restartNow()` (session context) → `POST /api/restart`, then `consumeUpdateWatchTarget(result, navigate, addToast)` exactly like the palette entry in `hooks/use-global-palette-actions.ts`; errors toast `err.message` / `"Restart failed"`.
- **Dev gate**: hidden when the daemon version is `dev` (same `DEV_VERSION` check the menu already uses for the update check, and the palette's `buildMaintenanceActions` gate; the backend's `/api/restart` already 409s on dev).
- **Palette rename**: `HexoKit: Restart Daemon` (`lib/palette/update.ts`, `buildMaintenanceActions`) → `HexoKit: Restart`, so the palette and the menu name the action the same way. Update every test/spec/memory reference to the old label (e.g. `keyboard-and-palette.md` tokenization examples mention `run-kit: Restart Daemon` — leave historical examples about tokenization alone if they are illustrative of the matcher rather than the live label; update the live-label references). The palette entry keeps firing immediately with no confirm (palette selection is already deliberate; unchanged behavior).
- Constitution V: the palette entry already exists → parity holds.

### 5. Tests and evidence

- Go unit tests: capture parser (marker, noise before marker, NUL-separated records, missing marker → fallback, timeout → fallback), filter list, allowlist base env construction, tmux `source-file` quoting round-trip (spaces, quotes, `$`, `#`, `;`, `\`, newline), live-server diff (set / unset / RK_* precedence), birth path uses captured env, sync failure never fails start. Use the package's existing seam-var idiom (`restart*Fn`, `codeServerSpawn`).
- Frontend: vitest for the menu row (renders in App section, hidden on dev, opens confirm, confirm calls restart, cancel does not) and palette label change.
- Playwright e2e (with the Constitution's Proves/Steps JSDoc): overflow menu → `Restart HexoKit…` → confirm dialog → confirm hits `POST /api/restart` (route-stubbed — the e2e rig must never restart a real daemon) → watch toast; cancel path.
- PR evidence: `just demo` CLI transcript (`app/backend/tests/demo/<name>.demo`) Before/After for `rk daemon restart --help` (and `rk daemon start --help`); web recordings desktop + mobile of the menu row + confirm (`app/frontend/tests/demo/<name>.demo.ts`). A real-environment end-to-end check (a var added to `~/.zprofile` reaching a restarted daemon) can't run on the throwaway rig with the user's dotfiles — document it as a manual verification in the PR (`agy` Refresh models before/after on this box) and cover the mechanism with Go tests on a private tmux socket.

## Affected Memory

- `run-kit/daemon-lifecycle`: (modify) Daemon Lifecycle — every start reads a login-shell env and syncs it into the rk-daemon server's global env (live server) or births the server with it; the `--full` meaning narrowed; new Design Decision "Daemon env comes from a fresh login shell, not the caller" (rejected: caller env, `-lic`, argv `set-environment`).
- `run-kit/architecture/cli`: (modify) `rk daemon restart` / `start` help text and the `--full` semantics.
- `run-kit/configuration`: (modify) where the daemon's environment comes from (profile, not interactive rc; RK_* binding precedence) — if it documents the env/config layering.
- `run-kit/ui/top-bar`: (modify) App section gains the `Restart HexoKit…` menu-only row with confirm.
- `run-kit/ui/keyboard-and-palette`: (modify) maintenance action renamed `HexoKit: Restart`; the "Restart parity rides the existing maintenance action" decision now also covers the menu row.
- `run-kit/ui/dialogs-and-state`: (modify) the restart confirm dialog.

## Impact

- **Backend**: `app/backend/internal/daemon/daemon.go` (`startSession`, `syncServerDeploymentEnv`, `runTmuxInDir` env), new `internal/daemon/loginenv.go` (+ tests), `internal/daemon/autostart/{launchd,systemd}.go` (extract the login-shell resolver to a shared spot), `internal/tmux` if a `source-file`/`show-environment` helper belongs there, `cmd/rk/daemon_restart.go` (+ `daemon start` help), CLI demo file.
- **Frontend**: `components/top-bar.tsx` (registry row), `components/top-bar-overflow-menu.tsx` (`RestartMenuRow`), a confirm dialog (new small component or reuse), `lib/palette/update.ts` (label), tests (`top-bar-overflow-menu.test.tsx`, `top-bar.test.tsx`, palette tests, e2e spec, demo spec).
- **Behavior**: every daemon start spends ~0.3 s+ on the login shell (bounded by a 10 s timeout with fallback). Users whose credentials live only in an interactive rc (`~/.zshrc`) and not in their profile will not see them — the same documented limitation as autostart; the help text says "~/.zprofile".
- **No API shape change**: `POST /api/restart` is unchanged.
- **Security**: values never on argv (temp file 0600 + `source-file`, deleted after); capture runs with argv slices and a timeout (Constitution I).

## Open Questions

- Should a sibling the daemon owns (code-server, gui) be proactively re-ensured with the new env on a plain restart, or stay as-is until `--full`? (Proposed: stay as-is — restarting code-server drops editor state; `--full` remains the explicit way.)
- Should the Settings → Agents model warning gain a hint ("works in a terminal? restart HexoKit to reload your environment") linking to the new menu action? (Proposed: out of scope; possible follow-up.)

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | The daemon's environment comes from a fresh login shell, not the process that invoked the restart | Discussed — user decided after the agent showed the UI caller is stale and agent shells leak CLAUDECODE etc. | S:95 R:70 A:90 D:90 |
| 2 | Certain | `--full` is kept; plain restart covers env refresh, `--full` covers already-running siblings, new tmux binary, wedged server | Discussed — agent answered the user's question with this table; user proceeded | S:85 R:85 A:90 D:85 |
| 3 | Certain | Add a menu-only "Restart HexoKit…" row in the overflow menu's App section that triggers the same restart | Discussed — user asked for it explicitly | S:90 R:90 A:85 D:85 |
| 4 | Confident | Use `<shell> -lc` (login, non-interactive), not `-lic` | Autostart precedent (`StartScript`, `launchdRCHint`); `-lic` prints rc noise; verified `-lc` yields AGY_ADC_AUTH on this box | S:60 R:80 A:85 D:65 |
| 5 | Confident | Run the capture from a near-empty allowlisted base env (HOME/USER/LOGNAME/SHELL/LANG/LC_*/TZ, minimal PATH, XDG_RUNTIME_DIR/XDG_SESSION_*/DBUS_SESSION_BUS_ADDRESS/TMPDIR/TMUX_TMPDIR) | A login shell inherits its parent's env, so without a clean base an agent-shell caller would still leak; PAM-provided session vars must pass through | S:60 R:80 A:75 D:65 |
| 6 | Confident | Apply by replacing the live server's global env (set new/changed, unset gone) via a 0600 temp file + `source-file`; birth path passes the env as the tmux client's `cmd.Env` | Generalises `syncServerDeploymentEnv`; keeps secrets off argv (Constitution I spirit) | S:55 R:80 A:80 D:60 |
| 7 | Confident | Capture failure falls back to the current env with a warning and never fails the restart | Restart is the recovery path; must not get harder to restart | S:65 R:90 A:85 D:80 |
| 8 | Confident | RK_PORT/RK_HOST/RK_CODE_SERVER_PORT caller binding keeps precedence over the profile | Existing `-e` + raw-mirror contract in `startSession` / `syncServerDeploymentEnv` | S:60 R:85 A:90 D:85 |
| 9 | Confident | Menu row asks for confirmation; the palette entry stays immediate | Agent proposed in discussion (menu rows are easier to hit by accident; restart drops connections); user did not object | S:60 R:90 A:70 D:70 |
| 10 | Confident | Rename palette `HexoKit: Restart Daemon` → `HexoKit: Restart` and label the row `Restart HexoKit…` | Agent proposed so palette and menu match; user offered either "Restart Daemon" or "Restart Hexokit" | S:65 R:95 A:70 D:65 |
| 11 | Confident | Row is hidden on dev builds | Mirrors the palette gate and `/api/restart`'s dev 409 | S:60 R:95 A:90 D:90 |
| 12 | Tentative | Already-running siblings are not re-ensured on a plain restart | Restarting code-server/gui drops state; `--full` remains explicit — open question above | S:40 R:80 A:60 D:50 |
| 13 | Confident | The Help consolidation ("Help — HexoKit docs" folded into Help) is a separate change | Discussed — agent recommended separating; user did not ask to bundle | S:70 R:95 A:75 D:75 |

13 assumptions (3 certain, 9 confident, 1 tentative, 0 unresolved).
