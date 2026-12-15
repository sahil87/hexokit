//go:build linux

package proctree

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"strings"
)

// Args reads a pid's arguments from /proc/<pid>/cmdline
// (NUL-separated, boundaries intact, no subprocess). A read failure is nil:
// the host rule simply does not match.
func Args(_ context.Context, pid int) []string {
	if pid <= 0 {
		return nil
	}
	data, err := os.ReadFile(fmt.Sprintf("/proc/%d/cmdline", pid))
	if err != nil {
		return nil
	}
	fields := strings.Split(string(data), "\x00")
	if n := len(fields); n > 0 && fields[n-1] == "" {
		fields = fields[:n-1]
	}
	return fields
}

// ForegroundPID returns the terminal's foreground process group leader.
// The comm field can contain spaces and parentheses.
func ForegroundPID(panePID int) int {
	if panePID <= 0 {
		return 0
	}
	data, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", panePID))
	if err != nil {
		return 0
	}
	text := string(data)
	end := strings.LastIndexByte(text, ')')
	if end < 0 {
		return 0
	}
	fields := strings.Fields(text[end+1:])
	if len(fields) < 6 {
		return 0
	}
	pid, _ := strconv.Atoi(fields[5])
	return max(0, pid)
}
