package autostart

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"hexokit/internal/apphome"
)

// A one-off launchd job that starts the daemon on demand. Unlike the autostart
// LaunchAgent it is never written under ~/Library/LaunchAgents, so it never
// loads at login. launchd spawns its process, which puts the daemon and every
// tmux server and agent it births in a fresh resource coalition instead of the
// caller's: macOS bills energy to the coalition a process was born into, and
// a daemon started as a child of an app would charge every agent to that app.
const (
	launchdStartLabel    = "ai.shll.hexokit.daemon-start"
	launchdStartPlistDir = "launchd"
	launchdStartLogName  = "daemon-start.log"

	// launchdStartWaitBudget fits inside the desktop shell's 30 s
	// RK_DAEMON_TIMEOUT_MS, leaving it room to report the failure.
	launchdStartWaitBudget = 25 * time.Second
	launchdStartPollEvery  = 250 * time.Millisecond
	launchdStartTailLines  = 20
	launchdStateNotRunning = "not running"
	launchdStateRunning    = "running"
	launchdPrintKeyRuns    = "runs ="
	launchdPrintKeyState   = "state ="
)

// launchdStart reuses the launchd backend's seams and adds the ones the
// bounded wait needs.
type launchdStart struct {
	*launchd
	stateDir func() (string, error)
	now      func() time.Time
	sleep    func(ctx context.Context, d time.Duration) error
	// pathEnv is the PATH the job runs with: the caller's.
	pathEnv func() string
}

func newLaunchdStart() *launchdStart {
	return &launchdStart{
		launchd:  newLaunchd().(*launchd),
		stateDir: apphome.StateDir,
		now:      time.Now,
		sleep:    launchdSleep,
		pathEnv:  func() string { return os.Getenv("PATH") },
	}
}

func launchdSleep(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// StartViaLaunchd runs `rk daemon start --if-not-running` through the
// one-off launchd job and waits for that run to finish. It returns the run's
// log output; a non-zero exit or a missed deadline is an error that carries
// the log tail and path.
func StartViaLaunchd(ctx context.Context) (string, error) {
	return newLaunchdStart().Start(ctx)
}

// launchdStartWriter names the owner of the start job's plist in the
// foreign-plist refusal.
const launchdStartWriter = "rk daemon start --via-launchd"

func (s *launchdStart) job(ctx context.Context) (launchdJob, error) {
	state, err := s.stateDir()
	if err != nil {
		return launchdJob{}, fmt.Errorf("resolving state directory: %w", err)
	}
	rk, err := s.rkPath()
	if err != nil {
		return launchdJob{}, fmt.Errorf("resolving rk path: %w", err)
	}
	logs, err := s.logsDir()
	if err != nil {
		return launchdJob{}, fmt.Errorf("resolving logs directory: %w", err)
	}
	logPath := filepath.Join(logs, launchdStartLogName)
	return launchdJob{
		label:     launchdStartLabel,
		plistPath: filepath.Join(state, launchdStartPlistDir, launchdStartLabel+".plist"),
		plist:     launchdPlist(launchdStartLabel, s.loginShell(ctx), StartScript(rk, launchdInjectedEnv), logPath, s.pathEnv()),
		logPath:   logPath,
		writer:    launchdStartWriter,
	}, nil
}

// Start writes the plist when it changed, triggers the job and waits for its
// next completed run. The whole call, planning and every launchctl included,
// shares one launchdStartWaitBudget.
func (s *launchdStart) Start(ctx context.Context) (string, error) {
	deadline := s.now().Add(launchdStartWaitBudget)
	ctx, cancel := context.WithTimeout(ctx, launchdStartWaitBudget)
	defer cancel()

	j, err := s.job(ctx)
	if err != nil {
		return "", err
	}
	changed, err := s.install(j)
	if err != nil {
		return "", err
	}
	logOffset := launchdLogSize(j.logPath)

	// A reload resets the job's run counter, so the baseline is only read
	// from a job that stays loaded. A run already in flight is the one
	// awaited: kickstarting it again would restart it, and counting it in
	// the baseline would leave the wait for a run that never comes.
	var baseline int
	out, loaded := s.printServiceFor(ctx, launchdStartLabel)
	inFlight := loaded && !changed && launchdPrintValue(out, launchdPrintKeyState) == launchdStateRunning
	if loaded && !changed {
		baseline, _ = launchdPrintInt(out, launchdPrintKeyRuns)
		if inFlight {
			baseline--
		}
	}
	if !inFlight {
		if err := s.trigger(ctx, j, loaded, changed); err != nil {
			return "", err
		}
	}

	code, err := s.awaitRun(ctx, baseline, deadline)
	output := launchdReadLogFrom(j.logPath, logOffset)
	switch {
	case errors.Is(err, errLaunchdStartTimeout):
		return "", fmt.Errorf("daemon start job did not finish within %s%s\nlog: %s", launchdStartWaitBudget, launchdLogTail(output), j.logPath)
	case err != nil:
		return "", err
	case code != 0:
		return "", fmt.Errorf("daemon start job exited %d%s\nlog: %s", code, launchdLogTail(output), j.logPath)
	}
	return strings.TrimSpace(output), nil
}

var errLaunchdStartTimeout = errors.New("launchd start job timed out")

// awaitRun polls `launchctl print` until the job has finished a run newer
// than baseline and returns that run's exit code.
func (s *launchdStart) awaitRun(ctx context.Context, baseline int, deadline time.Time) (int, error) {
	for {
		out, loaded := s.printServiceFor(ctx, launchdStartLabel)
		if loaded {
			runs, _ := launchdPrintInt(out, launchdPrintKeyRuns)
			if runs > baseline && launchdPrintValue(out, launchdPrintKeyState) == launchdStateNotRunning {
				code, _ := launchdLastExit(out)
				if code == nil {
					return 0, fmt.Errorf("daemon start job finished without an exit status")
				}
				return *code, nil
			}
		}
		if !s.now().Before(deadline) {
			return 0, errLaunchdStartTimeout
		}
		if err := s.sleep(ctx, launchdStartPollEvery); err != nil {
			if errors.Is(err, context.DeadlineExceeded) {
				return 0, errLaunchdStartTimeout
			}
			return 0, err
		}
	}
}

// launchdPrintValue returns the value of the first `key value` line of
// `launchctl print` output. The job's own fields print before the nested
// endpoint blocks, so the first match is the job's.
func launchdPrintValue(out []byte, key string) string {
	sc := bufio.NewScanner(bytes.NewReader(out))
	for sc.Scan() {
		if v, ok := strings.CutPrefix(strings.TrimSpace(sc.Text()), key); ok {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func launchdPrintInt(out []byte, key string) (int, bool) {
	n, err := strconv.Atoi(launchdPrintValue(out, key))
	return n, err == nil
}

// launchdLogSize is the log's current size; a missing log reads as empty.
func launchdLogSize(path string) int64 {
	info, err := os.Stat(path)
	if err != nil {
		return 0
	}
	return info.Size()
}

// launchdReadLogFrom returns the bytes appended to path since offset. A log
// shorter than offset was truncated, so it is read whole.
func launchdReadLogFrom(path string, offset int64) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	if info, err := f.Stat(); err != nil || info.Size() < offset {
		offset = 0
	}
	if _, err := f.Seek(offset, io.SeekStart); err != nil {
		return ""
	}
	data, err := io.ReadAll(f)
	if err != nil {
		return ""
	}
	return string(data)
}

// launchdLogTail renders the last lines of a run's log as an error suffix,
// or nothing when the run printed nothing.
func launchdLogTail(output string) string {
	lines := strings.Split(strings.TrimSpace(output), "\n")
	if len(lines) == 1 && lines[0] == "" {
		return ""
	}
	if len(lines) > launchdStartTailLines {
		lines = lines[len(lines)-launchdStartTailLines:]
	}
	return ":\n" + strings.Join(lines, "\n")
}
