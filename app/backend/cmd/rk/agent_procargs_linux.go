//go:build linux

package main

import (
	"context"
	"fmt"
	"os"
	"strings"
)

// processArgsImpl reads a pid's arguments from /proc/<pid>/cmdline
// (NUL-separated, boundaries intact, no subprocess). A read failure is nil:
// the host rule simply does not match.
func processArgsImpl(_ context.Context, pid int) []string {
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
