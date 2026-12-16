package stdioexec

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"slices"
	"strings"
	"time"
)

// runCold executes Call directly via exec.CommandContext with explicit argv
// slices and bounded WaitDelay.
func runCold(parent context.Context, resolvedPath string, c Call, waitDelay time.Duration) (Result, error) {
	execCtx := parent
	var cancel context.CancelFunc
	if c.Timeout > 0 {
		execCtx, cancel = context.WithTimeout(parent, c.Timeout)
		defer cancel()
	}

	cmd := exec.CommandContext(execCtx, resolvedPath, c.Args...)
	cmd.Dir = c.Dir
	cmd.WaitDelay = waitDelay
	cmd.Env = buildColdEnv(c.Env, c.EnvUnset)
	if len(c.Stdin) > 0 {
		cmd.Stdin = bytes.NewReader(c.Stdin)
	}

	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	err := cmd.Run()
	res := Result{
		Stdout: stdout.Bytes(),
		Stderr: stderr.Bytes(),
	}
	if err == nil {
		return res, nil
	}
	if execCtx.Err() != nil {
		return res, execCtx.Err()
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		res.ExitCode = exitErr.ExitCode()
		return res, &ExitError{
			Binary:   c.Binary,
			ExitCode: exitErr.ExitCode(),
			Stderr:   res.Stderr,
		}
	}
	return res, err
}

func buildColdEnv(base, unset []string) []string {
	if len(base) > 0 {
		return filterEnv(base, unset)
	}
	if len(unset) > 0 {
		return filterEnv(os.Environ(), unset)
	}
	return nil
}

func filterEnv(env, unset []string) []string {
	if len(unset) == 0 {
		return slices.Clone(env)
	}
	drop := make(map[string]struct{}, len(unset))
	for _, k := range unset {
		drop[k] = struct{}{}
	}
	out := make([]string, 0, len(env))
	for _, kv := range env {
		key, _, _ := strings.Cut(kv, "=")
		if _, skip := drop[key]; skip {
			continue
		}
		out = append(out, kv)
	}
	return out
}
