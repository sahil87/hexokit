// Package shellq owns rk's single POSIX shell-quoting implementation, the
// interactive-shell launch wrap, and the agent-exit shell-fallback tail.
// Consumers are the composition points where a caller-supplied value becomes
// one word inside a shell-interpreted string (tmux's shell-command
// positional, pipe-pane's command): every such value goes through
// Quote/QuoteArgv so it reaches the shell as one literal word (constitution
// §I). Pure — no I/O.
package shellq

import (
	"fmt"
	"regexp"
	"strings"
)

// Quote single-quotes s for a POSIX shell. An embedded single quote is
// rendered by closing the quote, emitting a backslash-escaped quote, and
// reopening the quote (the canonical four-character POSIX sequence). The
// result is exactly one shell word no matter what s contains. Pure.
func Quote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// QuoteArgv renders argv as a space-joined sequence of Quote'd words — the
// composition for tmux's single shell-command positional, where each argv
// element must survive as one literal word through the window shell's parse.
// Empty argv yields "". Pure.
func QuoteArgv(argv []string) string {
	quoted := make([]string, 0, len(argv))
	for _, tok := range argv {
		quoted = append(quoted, Quote(tok))
	}
	return strings.Join(quoted, " ")
}

// bareWordRe is the alphabet a word may use and still reach the shell as one
// literal word without quotes: no whitespace, no expansion, glob, redirection
// or quote characters.
var bareWordRe = regexp.MustCompile(`^[A-Za-z0-9_./:@%+,-]+$`)

// QuoteArgvBare is QuoteArgv with the quotes dropped from words that are safe
// bare (flags, paths, model ids), so a launcher built from an agent's argv reads
// as the command it is. Every other word is single-quoted exactly as Quote
// does, and the first word is always safe-or-quoted so it can never read as a
// leading `NAME=value` assignment. Pure.
func QuoteArgvBare(argv []string) string {
	words := make([]string, 0, len(argv))
	for _, tok := range argv {
		if bareWordRe.MatchString(tok) {
			words = append(words, tok)
		} else {
			words = append(words, Quote(tok))
		}
	}
	return strings.Join(words, " ")
}

// Interactive wraps cmd for the user's interactive shell:
// `${SHELL:-/bin/sh} -i -c <Quote(cmd + "\nexit")>`. tmux runs a window's shell-command
// under a NON-interactive `default-shell -c`, which never sources the rc file
// (.zshrc/.bashrc) — so anything exported only there (auth tokens such as
// CLAUDE_CODE_OAUTH_TOKEN) is missing whenever the tmux server itself was not
// started from an interactive terminal. The -i re-reads the rc file on every
// launch. cmd is re-quoted as ONE word for -c, so its own quoting survives
// verbatim.
//
// The trailing `exit` (after a newline, so a cmd ending in `&` or a comment
// can't swallow it) keeps the terminal with the pane. A job-control shell
// (bash 3.2, dash) would otherwise exec a lone external cmd in its own
// foreground process group, leaving the terminal owned by a dead group when
// it exits; the WithShellFallback shell then spins forever in job-control
// init (SIGTTIN is discarded for the pane's orphaned process group) and
// never reads input. Run as a child instead, the shell reclaims the terminal
// and hands it back on `exit`. A bare `exit` keeps cmd's exit status. Pure.
func Interactive(cmd string) string {
	return "${SHELL:-/bin/sh} -i -c " + Quote(cmd+"\nexit")
}

// WithShellFallback appends `; exec "${SHELL:-/bin/sh}"` to cmd so the pane
// drops into an interactive shell rather than closing when cmd exits.
// Empty/whitespace-only input yields just the bare `exec "${SHELL:-/bin/sh}"`
// (never a leading `;`). Pure.
func WithShellFallback(cmd string) string {
	if strings.TrimSpace(cmd) == "" {
		return `exec "${SHELL:-/bin/sh}"`
	}
	return fmt.Sprintf(`%s; exec "${SHELL:-/bin/sh}"`, cmd)
}
