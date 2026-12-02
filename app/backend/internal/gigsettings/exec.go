// Package gigsettings is hexokit's client for gig's preset, role, CLI and model
// commands, behind the Settings surface. It talks to gig only through its CLI
// and --json envelope (constitution III), holds no cache (II: every read
// re-runs gig, every write is followed by a fresh read), and shares its exec
// runner with internal/riff so there is one way to start gig.
package gigsettings

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"
)

const (
	binary = "gig"
	// Timeout bounds every gig call except `gig models`.
	Timeout = 5 * time.Second
	// ModelsTimeout bounds `gig models`: a cold discovery can be slow.
	ModelsTimeout = 15 * time.Second
	// Schema is the envelope version this code reads.
	Schema    = 1
	waitDelay = time.Second
)

// ErrNotInstalled reports that gig is not on PATH.
var ErrNotInstalled = errors.New("gig is not installed")

// Call is one gig invocation.
type Call struct {
	// Dir is the working directory; empty inherits the daemon's.
	Dir     string
	Timeout time.Duration
	// Stdin is written to gig's stdin when non-empty.
	Stdin []byte
	Args  []string
}

// Output is a finished gig run.
type Output struct {
	Stdout []byte
	Stderr []byte
}

// ExitError is a gig run that exited non-zero. Stdout is kept because gig
// prints its error envelope there.
type ExitError struct {
	Args   []string
	Code   int
	Stdout []byte
	Stderr []byte
}

func (e *ExitError) Error() string {
	msg := strings.TrimSpace(string(e.Stderr))
	if msg == "" {
		msg = fmt.Sprintf("exit %d", e.Code)
	}
	return fmt.Sprintf("gig %s: %s", subcommand(e.Args), msg)
}

func subcommand(args []string) string { return strings.Join(args[:min(len(args), 2)], " ") }

// Env is the environment gig runs under: the caller's, minus the tmux
// pointers. With them set, gig would run the hexokit context hook and answer
// with the CALLER's tab, group or workspace preset instead of the one the
// caller asked about.
func Env() []string {
	env := os.Environ()
	out := env[:0:0]
	for _, kv := range env {
		if strings.HasPrefix(kv, "TMUX=") || strings.HasPrefix(kv, "TMUX_PANE=") {
			continue
		}
		out = append(out, kv)
	}
	return out
}

// Exec runs gig with an argv slice under the call's timeout (Timeout when
// zero). It returns ErrNotInstalled, a timeout error wrapping the context's
// error, or an *ExitError for a non-zero exit; stderr never mixes into stdout.
func Exec(parent context.Context, c Call) (Output, error) {
	timeout := c.Timeout
	if timeout <= 0 {
		timeout = Timeout
	}
	ctx, cancel := context.WithTimeout(parent, timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, binary, c.Args...)
	cmd.Dir = c.Dir
	cmd.Env = Env()
	cmd.WaitDelay = waitDelay
	if len(c.Stdin) > 0 {
		cmd.Stdin = bytes.NewReader(c.Stdin)
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	out := Output{Stdout: stdout.Bytes(), Stderr: stderr.Bytes()}
	if err == nil {
		return out, nil
	}
	if ctx.Err() != nil {
		return out, fmt.Errorf("gig %s: %w", subcommand(c.Args), ctx.Err())
	}
	if errors.Is(err, exec.ErrNotFound) {
		return out, ErrNotInstalled
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		return out, &ExitError{Args: c.Args, Code: exitErr.ExitCode(), Stdout: out.Stdout, Stderr: out.Stderr}
	}
	return out, err
}
