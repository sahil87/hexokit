package main

import (
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/spf13/cobra"
)

// shellInitBanner returns the leading comment block emitted at the top of
// `rk shell-init <shell>` output. It mirrors the pattern used by `tu`, `hop`,
// and `wt` — a one-line tagline, an install hint, and an explanatory note that
// the snippet is intended for `eval` (not for `$fpath` autoload).
//
// hexokit does NOT define a shell function wrapper (unlike hop/wt) because it
// has no bare-name dispatch, no tool-form sugar, and no verb dispatch — every
// subcommand is reached the regular way via `hexokit <subcommand>` (or the
// `rk`/`xk`/`run-kit` invocation names). Besides completion, the zsh/bash
// output carries only shimPathReassert.
func shellInitBanner(shell string, includeReassert bool) string {
	installRC := "~/.zshrc"
	if shell == "bash" {
		installRC = "~/.bashrc"
	}
	reassert := ""
	if includeReassert {
		reassert = `
#
# It also re-asserts the HexoKit tmux guard shim (~/.local/share/hexokit/shims) at the
# front of PATH when ~/.local/share/hexokit/shims/tmux exists, so a PATH prepend that
# ran earlier in startup (e.g. ` + "`brew shellenv`" + ` in ~/.zprofile) cannot shadow it.`
	}
	return fmt.Sprintf(`# hexokit(1) %[1]s completion
# Install:
#   echo 'eval "$(xk shell-init %[1]s)"' >> %[2]s
#
# This snippet is intended for `+"`eval`"+`, not for autoload via $fpath. It defines
# the cobra-generated _hexokit completion function and registers it with the shell's
# completion system, for the canonical `+"`hexokit`"+` command name and the installed
# invocation names `+"`rk`"+`, `+"`xk`"+`, and `+"`run-kit`"+`. hexokit has no shell function wrapper — every
# subcommand is reached via `+"`hexokit <subcommand>`"+` (or `+"`rk <subcommand>`"+`).%[3]s
`, shell, installRC, reassert)
}

// shimPathReassert keeps the tmux guard shims dir first on PATH when the
// legacy ~/.local/share/rk/shims/tmux shim is installed. `rk agent setup`
// prepends it in .zshenv/.bashrc, but zsh reads .zprofile afterwards, where
// `brew shellenv` re-prepends Homebrew's bin ahead of it. shell-init is eval'd
// from .zshrc/.bashrc, after those prepends, so it is the later of the two
// assertions.
//
// Constraints: POSIX sh source valid in both zsh and bash (and under set -eu);
// the shim test runs at eval time (`[ -e "$HOME/.local/share/rk/shims/tmux" ]`)
// so a cached copy of this output becomes a no-op once the tmux shim is
// retired; "$HOME/" + rkShimsRelDir must match the agent-setup block's path
// exactly (pinned by a test); the quoted "$_rk_shims" inside the patterns makes
// the match literal; every temporary is _rk_-prefixed and unset; repeated evals
// converge on the same PATH.
const shimPathReassert = `
# Keep the HexoKit tmux guard shim first on PATH (idempotent: drops every
# occurrence, then prepends it once).
if [ -e "$HOME/.local/share/hexokit/shims/tmux" ]; then
  _rk_shims="$HOME/.local/share/hexokit/shims"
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
`

// tmux tracks OSC 133 command boundaries even during silent commands.
// Never replace prompt hooks, run a foreground probe or wrap a user's command.
// PS0 runs after bash reads a complete command (4.4+). The PS1 marker is
// nonprinting so readline still computes the prompt width correctly.
const bashCommandMarkers = `
if [[ $- == *i* && -n ${TMUX_PANE-} ]] && (( BASH_VERSINFO[0] > 4 || (BASH_VERSINFO[0] == 4 && BASH_VERSINFO[1] >= 4) )); then
  case ${PS0-} in *'133;C'*) ;; *) PS0='\e]133;C\a'"${PS0-}" ;; esac
  case ${PS1-} in *'133;D'*) ;; *) PS1='\[\e]133;D\a\]'"${PS1-}" ;; esac
fi
`

const zshCommandMarkers = `
if [[ -o interactive && -n ${TMUX_PANE-} ]]; then
  autoload -Uz add-zsh-hook
  _xk_command_start() { printf '\033]133;C\007' }
  _xk_command_end() { printf '\033]133;D\007' }
  add-zsh-hook preexec _xk_command_start
  add-zsh-hook precmd _xk_command_end
fi
`

// tmuxShimPresentFn reports whether the legacy ~/.local/share/rk/shims/tmux
// shim exists on disk. `xk shell-init` omits shimPathReassert whenever the
// tmux shim is absent (rk-browser and xdg-open never collide with shll/bin or
// Homebrew). Injectable for unit tests.
var tmuxShimPresentFn = defaultTmuxShimPresent

func defaultTmuxShimPresent() bool {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return false
	}
	_, err = os.Lstat(tmuxShimPath(home))
	return err == nil
}

// emitsShimPathReassert reports whether shell-init output for shell carries
// shimPathReassert. Only zsh and bash, and only when the legacy tmux shim is
// present on disk: guarded sahil87/tmux (>= 3.8a-hk4) retires the tmux shim,
// and rk-browser/xdg-open do not collide with shll/bin or Homebrew.
func emitsShimPathReassert(shell string) bool {
	return (shell == "zsh" || shell == "bash") && tmuxShimPresentFn()
}

// zshCompinitShim is prepended to the cobra-generated zsh completion so that
// `compdef` is available even when the user's rc file hasn't already run
// `compinit`. Without this, sourcing the eval'd output from a fresh shell
// (or before compinit fires) fails with `compdef: command not found` and the
// `_hexokit` function never registers.
const zshCompinitShim = `
# Lazy-load compinit if the user hasn't already initialised the completion
# system — ` + "`compdef`" + ` is provided by compinit and is required to register _hexokit
# against the ` + "`hexokit`" + ` command (and the ` + "`rk`" + ` / ` + "`xk`" + ` / ` + "`run-kit`" + ` invocation names) at eval time.
(( $+functions[compdef] )) || { autoload -Uz compinit && compinit -i }

`

// zshAliasCompdef registers the cobra-generated _hexokit completion function
// against the installed invocation names `rk`, `xk`, and the legacy `run-kit`
// as well. Cobra's GenZshCompletion only emits `compdef _hexokit hexokit` for
// the root name, so without these lines the daily-typed names would silently
// lose tab completion — the binary answers to all four names (root dispatch
// is by argv[0]; the formula symlinks each name to the one binary), and
// completion must cover each.
const zshAliasCompdef = "\ncompdef _hexokit rk\ncompdef _hexokit xk\ncompdef _hexokit run-kit\n"

// bashAliasComplete registers the cobra-generated __start_hexokit completion
// function against the installed invocation names `rk`, `xk`, and the legacy
// `run-kit` as well. Cobra's GenBashCompletionV2 only emits a
// `complete ... hexokit` registration for the root name; this mirrors cobra's
// own compopt-conditional registration block verbatim (same `-o default` /
// `-o default -o nospace` flags, same `__start_hexokit` entry function) so
// `rk <TAB>`, `xk <TAB>`, and `run-kit <TAB>` behave identically to
// `hexokit <TAB>`.
const bashAliasComplete = `
if [[ $(type -t compopt) = "builtin" ]]; then
    complete -o default -F __start_hexokit rk
    complete -o default -F __start_hexokit xk
    complete -o default -F __start_hexokit run-kit
else
    complete -o default -o nospace -F __start_hexokit rk
    complete -o default -o nospace -F __start_hexokit xk
    complete -o default -o nospace -F __start_hexokit run-kit
fi
`

// newShellInitCmd returns the `rk shell-init <shell>` cobra command. It emits
// shell-eval-safe content for the given shell, suitable for the user (or the
// `shll` meta-CLI) to drop into their rc file as:
//
//	eval "$(rk shell-init zsh)"
//
// Supported shells: zsh, bash, fish, powershell. zsh/bash are the documented
// targets; fish/powershell are included because the underlying cobra delegation
// is a single Gen*Completion call with no shell-specific wrapping required.
//
// Argument validation:
//   - missing shell    → stderr "run-kit shell-init: missing shell. Supported: zsh, bash" exit 2
//   - unsupported shell → stderr "run-kit shell-init: unsupported shell '<shell>'. Supported: zsh, bash" exit 2
//
// Exit-code translation is done locally (mirroring runRiffWithExitCode) so
// main.execute() — shared with every other subcommand — doesn't need touching.
func newShellInitCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "shell-init <shell>",
		Short: "emit shell integration (completion, tmux guard PATH) for zsh or bash",
		// Hidden: sourced from shell rc at eval time (machine-invoked), never
		// typed by a human after installation — it stays fully functional but
		// drops out of `rk -h` and the help-dump.
		Hidden: true,
		Long: `Emit shell-eval-safe integration code for the given shell.

The output is intended to be sourced via:

  eval "$(xk shell-init zsh)"

hexokit has no shell function wrapper — the snippet registers the
cobra-generated completion function for the hexokit command and the rk, xk,
and run-kit invocation names. compinit is lazy-loaded for zsh so the snippet is
safe to eval from a shell that hasn't yet run compinit.

For zsh and bash, when the legacy tmux guard shim (~/.local/share/rk/shims/tmux)
is present on disk, it also moves the shims directory to the front of PATH to
undo any earlier prepend that shadowed it. When the tmux shim is absent (e.g.
on guarded sahil87/tmux >= 3.8a-hk4), the PATH re-assert is omitted.`,
		Args:          cobra.MaximumNArgs(1),
		SilenceUsage:  true,
		SilenceErrors: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			err := runShellInit(cmd, args)
			if err == nil {
				return nil
			}
			var ece *exitCodeError
			if errors.As(err, &ece) {
				fmt.Fprintln(cmd.ErrOrStderr(), ece.msg)
			}
			return err
		},
	}
}

// runShellInit is the core of `rk shell-init`. Split out from the cobra RunE
// so it's testable without the os.Exit side-effect that *exitCodeError
// triggers in the wrapper.
func runShellInit(cmd *cobra.Command, args []string) error {
	if len(args) == 0 {
		return &exitCodeError{code: 2, msg: "xk shell-init: missing shell. Supported: zsh, bash"}
	}
	shell := args[0]
	switch shell {
	case "zsh", "bash", "fish", "powershell":
		// supported
	default:
		return &exitCodeError{code: 2, msg: fmt.Sprintf("xk shell-init: unsupported shell '%s'. Supported: zsh, bash", shell)}
	}

	out := cmd.OutOrStdout()
	includeReassert := emitsShimPathReassert(shell)
	if _, err := io.WriteString(out, shellInitBanner(shell, includeReassert)); err != nil {
		return fmt.Errorf("xk shell-init: write banner: %w", err)
	}

	// Delegate the actual completion-script generation to cobra. The root
	// command's existing `completion` subcommand uses these same generators
	// internally — we call them directly so the shell-init output is
	// self-contained (the user evals one blob; no second `run-kit completion <shell>`
	// call needed).
	//
	// Cobra generates completion bound to the root name `hexokit` only. zsh and
	// bash additionally register the same generated completion function against
	// the installed invocation names `rk`, `xk`, and `run-kit` (formula
	// symlinks to the one binary) so every daily-typed name keeps tab
	// completion.
	// fish/powershell keep cobra's single-name binding (undocumented targets —
	// Assumption 9).
	root := cmd.Root()
	switch shell {
	case "zsh":
		if _, err := io.WriteString(out, zshCompinitShim); err != nil {
			return fmt.Errorf("xk shell-init: write compinit shim: %w", err)
		}
		if err := root.GenZshCompletion(out); err != nil {
			return fmt.Errorf("xk shell-init: zsh completion: %w", err)
		}
		if _, err := io.WriteString(out, zshAliasCompdef+zshCommandMarkers); err != nil {
			return fmt.Errorf("xk shell-init: zsh alias compdef: %w", err)
		}
	case "bash":
		// V2 emits a richer script (with descriptions support); the second arg
		// enables completion descriptions.
		if err := root.GenBashCompletionV2(out, true); err != nil {
			return fmt.Errorf("xk shell-init: bash completion: %w", err)
		}
		if _, err := io.WriteString(out, bashAliasComplete+bashCommandMarkers); err != nil {
			return fmt.Errorf("xk shell-init: bash alias complete: %w", err)
		}
	case "fish":
		if err := root.GenFishCompletion(out, true); err != nil {
			return fmt.Errorf("xk shell-init: fish completion: %w", err)
		}
	case "powershell":
		if err := root.GenPowerShellCompletionWithDesc(out); err != nil {
			return fmt.Errorf("xk shell-init: powershell completion: %w", err)
		}
	}
	if includeReassert {
		if _, err := io.WriteString(out, shimPathReassert); err != nil {
			return fmt.Errorf("xk shell-init: write tmux guard PATH re-assert: %w", err)
		}
	}
	return nil
}
