//go:build !linux && !darwin

package proctree

import (
	"context"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

// Args is the portable fallback: `ps -o args=` prints the command
// line with argument boundaries lost to whitespace, so a script path
// containing a space cannot match the host rule here (a miss, never a wrong
// pid). Platforms that matter (Linux, macOS) have boundary-preserving readers.
func Args(ctx context.Context, pid int) []string {
	if pid <= 0 {
		return nil
	}
	cctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	out, err := exec.CommandContext(cctx, "ps", "-o", "args=", "-p", strconv.Itoa(pid)).Output()
	if err != nil {
		return nil
	}
	return strings.Fields(strings.TrimSpace(string(out)))
}

func ForegroundPID(int) int { return 0 }
