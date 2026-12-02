# Intake: rk shell-init re-asserts the tmux-guard shim at the front of PATH

**Change**: 261202-3957-shell-init-tmux-guard-reassert
**Created**: 2026-12-02

## Origin

> Execute step H6 (rk shell-init re-asserts the tmux-guard shim at the front of PATH) of the plan at
> /Users/sahil/code/sahil87/hexokit/fab/plans/sahil/26-12-02-install-and-autostart-fixes.md. Read the whole
> plan first (Decisions and Rules bind you), then implement only the H6 Brief.

One-shot invocation. The plan (`fab/plans/sahil/26-12-02-install-and-autostart-fixes.md`, on hexokit `main`)
is the binding source. Its H6 Brief, verbatim:

> - `rk shell-init <shell>` also prints a line that removes `~/.local/share/rk/shims` from PATH (all
>   occurrences) and puts it first, only when the shims dir exists. It must be idempotent and safe to eval
>   more than once.
> - The `rk agent setup` block stays as it is; shell-init is the second assertion that runs later in rc
>   files.
> - `docs/site/customizing-tmux.md`: a dotfiles note that `brew shellenv` after the shll block still
>   wins, and that the installer writes brew first.
> - X3 wires this into `shll shell-init` after a hexokit release.

Plan rules that bind this step: Rule 6 (update memory/spec files touched in the same change; docs that
describe toolkit behavior are checked against `shll standards`), Rule 7 (CLI-only step → PR says
`No recording: <reason>`). H6 has no dependencies and no VM work (Rule 3/4: never touch a VM, never run
autostart/linger/reboot on the host). Only H6 is in scope — X3 (shll roster `ShellInit`) is a separate step
in another repo.

Note: the plan cites `cmd/rk/shell_init.go` / `cmd/rk/agent_setup.go`; the real paths are
`app/backend/cmd/rk/shell_init.go` and `app/backend/cmd/rk/agent_setup.go`.

## Why

**Problem (todo item 4).** `rk agent setup` installs the tmux guard shim at `~/.local/share/rk/shims/tmux`
and a marker-owned PATH block (`# >>> rk tmux guard >>>` … `export PATH="$HOME/.local/share/rk/shims:$PATH"`
… `# <<< rk tmux guard <<<`) into `.zshenv`, `~/.bashrc` and an existing `~/.bash_profile`. zsh reads
`.zprofile` *after* `.zshenv`, so a later `eval "$(brew shellenv)"` re-prepends `/opt/homebrew/bin` (or
`/home/linuxbrew/.linuxbrew/bin`) ahead of the shims dir. The real tmux then wins in login/interactive
shells, the guard is bypassed, and `rk doctor`'s `tmux-guard shim` row FAILs with the PATH-ordering hint —
depending purely on rc-file order. This is recorded today in
`docs/memory/run-kit/tmux-guard-shim.md` § Documented Bypass Classes ("Later PATH prepends in login-shell
profiles … Placement inside `.zshenv` cannot prevent this ordering").

**Consequence if unfixed.** On every machine whose rc files run `brew shellenv` after `.zshenv` (the normal
macOS/Linuxbrew shape the shll installer itself writes via `persist_shellenv`), the guard that prevents an
agent from running a bare `tmux kill-server` against the host server is silently inert in interactive
shells, and doctor fails.

**Why this approach.** `rk shell-init` is eval'd from `.zshrc`/`.bashrc` (and, after X3, from the composed
`shll shell-init` block), which runs *after* `.zprofile`/`brew shellenv` in normal startup order. Emitting a
re-assertion there is a second, later assertion of the same invariant without changing the `rk agent setup`
block (which must stay — it is the only assertion non-interactive zsh shells spawned by agent Bash tools
see, since they read only `.zshenv`). Alternatives rejected by the plan: moving or rewriting the agent-setup
block (brief says it stays as is); an `rk tailscale`-style new command surface (Constitution IV — minimal
surface).

## What Changes

### 1. `rk shell-init zsh|bash` emits a shim re-assert block

File: `app/backend/cmd/rk/shell_init.go`. Add a constant (e.g. `shimPathReassert`) holding POSIX shell
source and write it to stdout for `zsh` and `bash` (after the banner, alongside the completion output;
placement in the blob is not semantically significant, but it MUST be emitted on the same success path and
any write error MUST return an error → non-zero exit per the shell-init standard).

The exact snippet (validated during intake under `/bin/sh`, `/bin/bash`, `/bin/zsh`, including `set -eu`,
double-eval, empty PATH, PATH already shim-first, multiple occurrences, and absent dir):

```sh
# Keep the rk tmux guard shim first on PATH. `rk agent setup` prepends it in
# .zshenv/.bashrc; a later prepend (e.g. `brew shellenv` in .zprofile) can push
# it back. Idempotent: drops every occurrence, then prepends it once.
if [ -d "$HOME/.local/share/rk/shims" ]; then
  _rk_shims="$HOME/.local/share/rk/shims"
  _rk_path=":$PATH:"
  while :; do
    case "$_rk_path" in
      *":$_rk_shims:"*) _rk_path="${_rk_path%%:"$_rk_shims":*}:${_rk_path#*:"$_rk_shims":}" ;;
      *) break ;;
    esac
  done
  _rk_path="${_rk_path#:}"
  _rk_path="${_rk_path%:}"
  export PATH="$_rk_shims${_rk_path:+:$_rk_path}"
  unset _rk_shims _rk_path
fi
```

Observed results (SH = the shims dir):

| PATH before | PATH after (1× and 2× eval) |
|---|---|
| `/opt/homebrew/bin:SH:/usr/bin:SH` | `SH:/opt/homebrew/bin:/usr/bin` |
| `/usr/bin` | `SH:/usr/bin` |
| empty | `SH` |
| `SH` / `SH:SH` | `SH` |
| any, shims dir absent | unchanged |

Design properties:

- **Eval-time existence check** (`[ -d … ]` in the shell, not an `os.Stat` in Go): the output stays
  correct even when a consumer caches the shell-init blob, and the emitted text is deterministic (testable
  without filesystem state).
- **`$HOME`-relative, not an interpolated absolute path** — matches the agent-setup PATH block's deliberate
  home-relocatability and the `rkShimsRelDir` convention (`.local/share/rk/shims`). Nothing user-controlled
  is interpolated into the emitted source.
- **Quoted `"$_rk_shims"` inside the `%%`/`#` patterns and the `case` pattern** so the directory is matched
  literally (no glob interpretation of the path) in both bash and zsh.
- **`_rk_`-namespaced temporaries, unset afterwards** — mirrors the shim script's `_rk_` scrub convention;
  nothing leaks into the user's shell.
- **Safe under `set -eu`** — every referenced variable is set before use; `while :`/`case` never yields a
  failing status.
- **Exact-string match only** — a trailing-slash or `~`-literal variant of the dir is not normalized
  (the agent-setup block writes exactly `$HOME/.local/share/rk/shims`).

`fish` and `powershell` output is unchanged: `rk agent setup` wires the shim only for zsh/bash startup
files, and those two shells are undocumented shell-init targets.

### 2. Banner / help text no longer say "completion-only"

`shellInitBanner` currently ends "…so this snippet is completion-only." and the command `Short`/`Long` and
the doc comment on `shellInitBanner`/`newShellInitCmd` describe output as completion-only. Update them to
say the zsh/bash snippet also re-asserts the tmux guard shim (`~/.local/share/rk/shims`) at the front of
PATH when that directory exists. The banner is comment lines (eval-safe). Keep the existing banner anchors
the tests check (`# hexokit(1) <shell> completion`, the `eval "$(rk shell-init <shell>)"` install hint,
"intended for `eval`"). `shell-init` stays `Hidden: true` (help-dump unaffected).

### 3. Tests (`app/backend/cmd/rk/shell_init_test.go`)

- zsh and bash output contains the re-assert block; fish and powershell output does not.
- Behavioral test per the shell-init standard ("a test that `eval`s the output in a subshell and asserts a
  clean exit"): eval the full `rk shell-init bash` (and zsh, skipping when `zsh` is not on PATH) output
  twice in a subshell with a temp `HOME` containing `.local/share/rk/shims` and a PATH like
  `/x/bin:<shims>:/usr/bin:<shims>`; assert exit 0 and PATH == `<shims>:/x/bin:/usr/bin`. Also the
  absent-dir case leaves PATH unchanged, and no `_rk_*` variable survives. Tests must not touch a live tmux
  server or the real `$HOME` (use `t.TempDir()`, `exec.CommandContext` with a timeout — Constitution I /
  Process Execution).

### 4. Docs: `docs/site/customizing-tmux.md` dotfiles note

Add a short section (e.g. "## The tmux guard and your dotfiles") stating:

- `rk agent setup` puts the guard shim (`~/.local/share/rk/shims`) first on PATH in `.zshenv`/`.bashrc`;
  `rk shell-init` (and, once wired, `shll shell-init`) re-asserts it later in `.zshrc`/`.bashrc`.
- If your dotfiles run `eval "$(brew shellenv)"` (or any other PATH prepend) **after** the
  `eval "$(shll shell-init …)"` / `eval "$(rk shell-init …)"` line, that later prepend still wins and the
  real tmux shadows the guard — keep brew's line first. The shll installer writes `brew shellenv` first.
- `rk doctor`'s `tmux-guard shim` row is how to check (FAIL with the PATH-ordering hint when the order is
  wrong).

Check wording against `shll standards` (readme-extraction / shell-init) per Constitution § Toolkit
Standards. Optionally one clause in `README.md` § Shell completion (line ~198: "`rk shell-init <shell>`
emits the eval-safe block on its own") noting it also keeps the tmux guard first on PATH.

### 5. Not changed

- `rk agent setup`'s PATH block (`tmuxGuardPathBlock`) and its startup-file matrix — untouched.
- `rk doctor`'s tmux-guard check logic — untouched (it already detects the ordering failure).
- shll's roster / `shll shell-init` — X3, separate repo, after a hexokit release. Older `rk` without the
  block must stay harmless there (it is — it simply doesn't emit it).

## Affected Memory

- `run-kit/tmux-guard-shim`: (modify) § Documented Bypass Classes "Later PATH prepends in login-shell
  profiles" — now mitigated by the `rk shell-init` re-assert for shells that eval it after the prepend; the
  residual bypass is a prepend that runs after the shell-init line. Add a requirement/scenario for the
  re-assert (idempotent, all occurrences removed, gated on the dir existing, zsh/bash only) and a Design
  Decision (second assertion in shell-init rather than changing the agent-setup block; eval-time `[ -d ]`).
- `run-kit/architecture/cli`: (modify) the `shell-init` row — output is completion plus the zsh/bash shim
  PATH re-assert, no longer "completion-only".

## Impact

- Code: `app/backend/cmd/rk/shell_init.go`, `app/backend/cmd/rk/shell_init_test.go`. May reference
  `rkShimsRelDir` (`tmux_guard.go`) for a test assertion so the snippet and the shim location cannot drift.
- Docs: `docs/site/customizing-tmux.md`, optionally `README.md` § Shell completion.
- Memory: `docs/memory/run-kit/tmux-guard-shim.md`, `docs/memory/run-kit/architecture/cli.md`.
- No API, frontend, desktop, daemon, or dependency changes. No UI/shell-observable change →
  PR states `No recording: CLI behavior (shell-init output only)`.
- Downstream: X3 (shll) consumes this via the roster `ShellInit` entry after a hexokit release.

## Open Questions

None blocking — the plan's Brief fixes behavior; remaining choices are recorded as assumptions below.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Scope is H6 only; `rk agent setup` block, doctor logic and shll roster (X3) are untouched | Plan Brief and user instruction ("implement only the H6 Brief") | S:95 R:90 A:95 D:95 |
| 2 | Certain | Re-assert removes every occurrence of the shims dir and prepends it once; idempotent across repeated evals; no-op when the dir is absent | Verbatim from the H6 Brief; snippet validated in sh/bash/zsh during intake | S:95 R:85 A:90 D:90 |
| 3 | Confident | Existence check happens at eval time in the shell (`[ -d "$HOME/.local/share/rk/shims" ]`), not in Go at generation time | Robust to cached shell-init output (shll composition) and keeps output deterministic; Brief doesn't specify where | S:60 R:85 A:75 D:65 |
| 4 | Confident | Path expressed as `$HOME/.local/share/rk/shims` (expanded by the shell), not an interpolated absolute path | Mirrors the agent-setup block's deliberate home-relocatability and keeps user data out of emitted source | S:60 R:85 A:80 D:70 |
| 5 | Confident | Emit for zsh and bash only; fish/powershell output unchanged | Agent setup wires the shim only into zsh/bash startup files; fish/powershell are undocumented targets | S:55 R:85 A:80 D:70 |
| 6 | Confident | One POSIX snippet shared by zsh and bash (no zsh-only `path=(…)` array form) | Validated in both shells incl. `set -eu`; one artifact is simpler to test and review; shell-init standard requires valid source per shell, which a POSIX subset satisfies | S:55 R:90 A:75 D:65 |
| 7 | Confident | Banner/Short/Long text updated to drop "completion-only" and mention the re-assert; command stays Hidden | Text would otherwise be false; Hidden status is a separate settled decision (cli-layering) | S:60 R:90 A:85 D:75 |
| 8 | Confident | Docs note goes in `docs/site/customizing-tmux.md` as a new section; README § Shell completion gets at most one clause | Brief names customizing-tmux.md explicitly; README mention keeps the hand-wiring description accurate | S:75 R:90 A:75 D:70 |
| 9 | Certain | PR carries `No recording: CLI behavior (shell-init output only)` | Plan Rule 7 + Constitution PR Evidence exemption for CLI-only changes | S:90 R:95 A:95 D:90 |

9 assumptions (3 certain, 6 confident, 0 tentative, 0 unresolved).
