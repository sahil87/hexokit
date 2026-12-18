package tmuxmux

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// TestMain post-sweeps dead-PID test sockets after all tests complete so any
// rk-test-* socket leaked by a crash or timeout is cleaned up without harming
// concurrently running test packages or e2e rigs.
func TestMain(m *testing.M) {
	code := m.Run()
	sweepDeadTestSockets()
	os.Exit(code)
}

func testSocketName(role string) string {
	return fmt.Sprintf("rk-test-%s-%d-%d", role, os.Getpid(), time.Now().UnixNano())
}

const (
	testSocketPrefix    = "rk-test-"
	testSocketE2EPrefix = "rk-test-e2e-"
)

func parseTestSocketPID(name string) (int, bool) {
	if !strings.HasPrefix(name, testSocketPrefix) {
		return 0, false
	}
	fields := strings.Split(name, "-")
	if len(fields) < 5 {
		return 0, false
	}
	pid, err := strconv.Atoi(fields[len(fields)-2])
	if err != nil {
		return 0, false
	}
	return pid, true
}

func testPIDAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	err := syscall.Kill(pid, 0)
	if err == nil {
		return true
	}
	return !errors.Is(err, syscall.ESRCH)
}

func sweepDeadTestSockets() {
	sweepDeadTestSocketsIn("/tmp/tmux-" + strconv.Itoa(os.Getuid()))
}

func sweepDeadTestSocketsIn(socketDir string) {
	self := os.Getpid()
	entries, err := os.ReadDir(socketDir)
	if err != nil {
		return
	}
	for _, e := range entries {
		name := e.Name()
		if strings.HasPrefix(name, testSocketE2EPrefix) {
			continue
		}
		pid, ok := parseTestSocketPID(name)
		if !ok {
			continue
		}
		if pid != self && testPIDAlive(pid) {
			continue
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		_ = exec.CommandContext(ctx, "tmux", "-L", name, "kill-server").Run()
		cancel()
		_ = os.Remove(filepath.Join(socketDir, name))
	}
}
