package snapshot

import (
	"context"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"time"
)

const (
	linuxBootIDPath  = "/proc/sys/kernel/random/boot_id"
	bootIDCmdTimeout = 3 * time.Second
)

// readBootID is the injectable host-boot-ID seam (production:
// defaultHostBootID). Tests override it to simulate reboots deterministically.
var readBootID = defaultHostBootID

// HostBootID returns a best-effort identifier for the current host boot
// (Linux /proc/sys/kernel/random/boot_id, macOS sysctl kern.boottime).
// Returns "" on unsupported platforms or read errors — startup reconciliation
// still works from dead-server detection when the boot ID is empty.
func HostBootID(ctx context.Context) string {
	return readBootID(ctx)
}

func defaultHostBootID(ctx context.Context) string {
	return hostBootIDForOS(runtime.GOOS, os.ReadFile, runSysctlBoottime)(ctx)
}

func runSysctlBoottime(ctx context.Context) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, bootIDCmdTimeout)
	defer cancel()
	out, err := exec.CommandContext(ctx, "sysctl", "-n", "kern.boottime").Output()
	if err != nil {
		return "", err
	}
	return string(out), nil
}

func hostBootIDForOS(
	goos string,
	readFile func(string) ([]byte, error),
	sysctlFn func(context.Context) (string, error),
) func(context.Context) string {
	return func(ctx context.Context) string {
		switch goos {
		case "linux":
			data, err := readFile(linuxBootIDPath)
			if err != nil {
				return ""
			}
			return strings.TrimSpace(string(data))
		case "darwin":
			out, err := sysctlFn(ctx)
			if err != nil {
				return ""
			}
			return parseKernBoottime(out)
		default:
			return ""
		}
	}
}

// parseKernBoottime extracts a stable boot identifier from macOS
// `sysctl -n kern.boottime` output (`{ sec = 1712345678, usec = 123456 } ...`).
func parseKernBoottime(out string) string {
	trimmed := strings.TrimSpace(out)
	if trimmed == "" {
		return ""
	}
	if _, after, ok := strings.Cut(trimmed, "sec = "); ok {
		sec, _, hasComma := strings.Cut(after, ",")
		sec = strings.TrimSpace(sec)
		if hasComma && sec != "" {
			return "boot:" + sec
		}
	}
	return trimmed
}
