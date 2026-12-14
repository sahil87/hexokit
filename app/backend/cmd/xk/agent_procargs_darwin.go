//go:build darwin

package main

import (
	"context"

	"golang.org/x/sys/unix"
)

// processArgsImpl reads a pid's arguments from sysctl kern.procargs2, the only
// macOS source that keeps argument boundaries — a script path with spaces
// stays one argument, which the host rule's basename match depends on. A read
// failure is nil: the host rule simply does not match.
func processArgsImpl(_ context.Context, pid int) []string {
	if pid <= 0 {
		return nil
	}
	raw, err := unix.SysctlRaw("kern.procargs2", pid)
	if err != nil {
		return nil
	}
	return parseKernProcArgs2(raw)
}
