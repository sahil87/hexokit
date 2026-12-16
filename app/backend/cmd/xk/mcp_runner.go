package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"hexokit/internal/mcp"
)

// inProcessMCPRunner executes each validated MCP tool call against a fresh
// re-entrant Cobra tree inside the current process, inheriting the daemon's
// warm stdioexec workers and persistent tmux -C command pipes while enforcing
// mcp.WithToolChild(ctx) isolation.
type inProcessMCPRunner struct{}

func (inProcessMCPRunner) Run(parentCtx context.Context, argv []string, stdin string, timeout time.Duration) mcp.Outcome {
	if parentCtx == nil {
		parentCtx = context.Background()
	}
	ctx, cancel := context.WithTimeout(mcp.WithToolChild(parentCtx), timeout)
	defer cancel()

	var stdout, stderr bytes.Buffer
	out := &writeTracker{w: &stdout}

	root := newRootCmd()
	root.SetArgs(argv)
	root.SetOut(out)
	root.SetErr(&stderr)
	// Always bind stdin (even when empty) so no verb can read parent os.Stdin.
	root.SetIn(strings.NewReader(stdin))

	var exitCodeVal int
	func() {
		defer func() {
			if r := recover(); r != nil {
				fmt.Fprintf(&stderr, "mcp: panic in %v: %v\n", argv, r)
				exitCodeVal = 1
			}
		}()
		execCmd, err := root.ExecuteContextC(ctx)
		if err != nil && !out.wrote {
			jsonErrorEnvelope(execCmd, err)
		}
		exitCodeVal = exitCode(err)
	}()

	timedOut := errors.Is(ctx.Err(), context.DeadlineExceeded)
	if timedOut && exitCodeVal == 0 {
		exitCodeVal = -1
	}
	return mcp.Outcome{
		Stdout:   stdout.Bytes(),
		Stderr:   stderr.Bytes(),
		ExitCode: exitCodeVal,
		TimedOut: timedOut,
	}
}
