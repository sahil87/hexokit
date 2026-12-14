//go:build !linux && !darwin

package main

import (
	"context"
	"os/exec"
	"strconv"
	"strings"
)

// processArgsImpl is the portable fallback: `ps -o args=` prints the command
// line with argument boundaries lost to whitespace, so a script path
// containing a space cannot match the host rule here (a miss, never a wrong
// pid). Platforms that matter (Linux, macOS) have boundary-preserving readers.
func processArgsImpl(ctx context.Context, pid int) []string {
	if pid <= 0 {
		return nil
	}
	cctx, cancel := context.WithTimeout(ctx, agentHookCmdTimeout)
	defer cancel()
	out, err := exec.CommandContext(cctx, "ps", "-o", "args=", "-p", strconv.Itoa(pid)).Output()
	if err != nil {
		return nil
	}
	return strings.Fields(strings.TrimSpace(string(out)))
}
