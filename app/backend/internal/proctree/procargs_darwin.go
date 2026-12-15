//go:build darwin

package proctree

import (
	"context"

	"golang.org/x/sys/unix"
)

// Args reads a pid's arguments from sysctl kern.procargs2, the only
// macOS source that keeps argument boundaries — a script path with spaces
// stays one argument, which the host rule's basename match depends on. A read
// failure is nil: the host rule simply does not match.
func Args(_ context.Context, pid int) []string {
	if pid <= 0 {
		return nil
	}
	raw, err := unix.SysctlRaw("kern.procargs2", pid)
	if err != nil {
		return nil
	}
	return parseKernProcArgs2(raw)
}

// ForegroundPID returns the terminal's foreground process group leader.
func ForegroundPID(panePID int) int {
	if panePID <= 0 {
		return 0
	}
	p, err := unix.SysctlKinfoProc("kern.proc.pid", panePID)
	if err != nil || p == nil {
		return 0
	}
	return max(0, int(p.Eproc.Tpgid))
}
