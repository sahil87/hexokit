package autostart

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"
)

const (
	startTestPath    = "/usr/bin:/opt/homebrew/bin:/a&b"
	startTestService = "gui/501/ai.shll.hexokit.daemon-start"
	startTestDomain  = "gui/501"
)

// startFake is a scripted launchd: print answers from the current job state,
// and each mutating verb runs its hook so a test decides what the job does
// (append to the log, finish a run, fail).
type startFake struct {
	calls  []string
	loaded bool
	// printOut renders `launchctl print` for the loaded job.
	printOut func() string
	// onTrigger runs after bootstrap or kickstart.
	onTrigger func()
	// bootstrapErr fails the bootstrap verb.
	bootstrapErr string
}

func (f *startFake) run(_ context.Context, name string, args ...string) ([]byte, int, error) {
	line := strings.Join(append([]string{name}, args...), " ")
	f.calls = append(f.calls, line)
	switch {
	case name == "dscl":
		return []byte("UserShell: /bin/zsh\n"), 0, nil
	case line == "launchctl print "+startTestService:
		if !f.loaded {
			return []byte("Could not find service"), 113, nil
		}
		return []byte(f.printOut()), 0, nil
	case strings.HasPrefix(line, "launchctl bootout "):
		f.loaded = false
	case strings.HasPrefix(line, "launchctl bootstrap "):
		if f.bootstrapErr != "" {
			return []byte(f.bootstrapErr), 5, nil
		}
		f.loaded = true
		f.trigger()
	case strings.HasPrefix(line, "launchctl kickstart "):
		f.trigger()
	}
	return nil, 0, nil
}

func (f *startFake) trigger() {
	if f.onTrigger != nil {
		f.onTrigger()
	}
}

func (f *startFake) mutations() []string {
	var out []string
	for _, c := range f.calls {
		for _, verb := range []string{"enable", "bootstrap", "bootout", "kickstart"} {
			if strings.HasPrefix(c, "launchctl "+verb+" ") {
				out = append(out, c)
			}
		}
	}
	return out
}

// startPrint renders the slice of `launchctl print` output the wait reads,
// with a nested endpoint block whose `state =` line must not be mistaken for
// the job's.
func startPrint(runs int, state string, lastExit string) string {
	out := "ai.shll.hexokit.daemon-start = {\n\tactive count = 0\n\tstate = " + state + "\n\truns = " + strconv.Itoa(runs) + "\n"
	if lastExit != "" {
		out += "\tlast exit code = " + lastExit + "\n"
	}
	return out + "\tendpoints = {\n\t\t\"x\" = {\n\t\t\tstate = active\n\t\t}\n\t}\n}\n"
}

type startHarness struct {
	s       *launchdStart
	f       *startFake
	plist   string
	logPath string
	clock   time.Time
	slept   time.Duration
}

func newStartHarness(t *testing.T, f *startFake) *startHarness {
	t.Helper()
	state := filepath.Join(t.TempDir(), "state")
	logs := filepath.Join(state, "logs")
	h := &startHarness{
		f:       f,
		plist:   filepath.Join(state, "launchd", launchdStartLabel+".plist"),
		logPath: filepath.Join(logs, launchdStartLogName),
		clock:   time.Unix(1_000_000, 0),
	}
	h.s = &launchdStart{
		launchd: &launchd{
			run:      f.run,
			homeDir:  func() (string, error) { return t.TempDir(), nil },
			uid:      func() int { return 501 },
			username: func() (string, error) { return "tester", nil },
			rkPath:   func() (string, error) { return launchdTestRK, nil },
			logsDir:  func() (string, error) { return logs, nil },
		},
		stateDir: func() (string, error) { return state, nil },
		pathEnv:  func() string { return startTestPath },
		now:      func() time.Time { return h.clock },
		sleep: func(_ context.Context, d time.Duration) error {
			h.clock = h.clock.Add(d)
			h.slept += d
			return nil
		},
	}
	return h
}

func (h *startHarness) appendLog(t *testing.T, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(h.logPath), 0o755); err != nil {
		t.Fatal(err)
	}
	f, err := os.OpenFile(h.logPath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err := f.WriteString(text); err != nil {
		t.Fatal(err)
	}
}

// jobThatFinishes models a run that completes with exitCode after one poll.
func (h *startHarness) jobThatFinishes(t *testing.T, runs int, exitCode, logLine string) {
	t.Helper()
	polls := 0
	h.f.printOut = func() string {
		polls++
		if polls == 1 {
			return startPrint(runs-1, "running", "")
		}
		return startPrint(runs, "not running", exitCode)
	}
	h.f.onTrigger = func() { h.appendLog(t, logLine) }
}

func TestStartViaLaunchd_PlistShape(t *testing.T) {
	f := &startFake{}
	h := newStartHarness(t, f)
	h.jobThatFinishes(t, 1, "0", "run-kit daemon started\n")

	if _, err := h.s.Start(context.Background()); err != nil {
		t.Fatalf("Start: %v", err)
	}
	data, err := os.ReadFile(h.plist)
	if err != nil {
		t.Fatalf("plist not written at the state-home path: %v", err)
	}
	if strings.Contains(h.plist, "LaunchAgents") {
		t.Errorf("plist path %q is under LaunchAgents", h.plist)
	}
	if !strings.Contains(string(data), "<!-- "+ManagedMarker+" -->") {
		t.Errorf("plist lacks the managed marker:\n%s", data)
	}
	got := launchdParsePlist(t, data)
	want := map[string]any{
		"Label":               "ai.shll.hexokit.daemon-start",
		"ProgramArguments":    []string{"/bin/zsh", "-lc", StartScript(launchdTestRK, launchdInjectedEnv)},
		"RunAtLoad":           true,
		"AbandonProcessGroup": true,
		"StandardOutPath":     h.logPath,
		"StandardErrorPath":   h.logPath,
		"PATH":                startTestPath,
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("plist dict = %#v\nwant %#v", got, want)
	}
	if strings.Contains(string(data), "KeepAlive") {
		t.Error("plist carries KeepAlive")
	}
}

func TestStartViaLaunchd_EmptyCallerPathOmitsEnvironment(t *testing.T) {
	f := &startFake{}
	h := newStartHarness(t, f)
	h.s.pathEnv = func() string { return "" }
	h.jobThatFinishes(t, 1, "0", "")

	if _, err := h.s.Start(context.Background()); err != nil {
		t.Fatalf("Start: %v", err)
	}
	data, _ := os.ReadFile(h.plist)
	if strings.Contains(string(data), "EnvironmentVariables") {
		t.Errorf("plist carries EnvironmentVariables for an empty PATH:\n%s", data)
	}
}

func TestStartViaLaunchd_ChangedCallerPathReloadsTheJob(t *testing.T) {
	f := &startFake{}
	h := newStartHarness(t, f)
	h.jobThatFinishes(t, 1, "0", "")
	if _, err := h.s.Start(context.Background()); err != nil {
		t.Fatalf("first Start: %v", err)
	}

	f.calls = nil
	h.s.pathEnv = func() string { return "/usr/bin" }
	h.jobThatFinishes(t, 1, "0", "")
	if _, err := h.s.Start(context.Background()); err != nil {
		t.Fatalf("second Start: %v", err)
	}
	want := []string{"launchctl bootout " + startTestService, "launchctl bootstrap " + startTestDomain + " " + h.plist}
	if got := f.mutations(); !reflect.DeepEqual(got, want) {
		t.Errorf("launchctl mutations = %q\nwant %q", got, want)
	}
}

func TestStartViaLaunchd_RunInFlightIsAwaitedNotRestarted(t *testing.T) {
	f := &startFake{loaded: true}
	h := newStartHarness(t, f)
	p, err := h.s.job(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	mustWrite(t, h.plist, string(p.plist))
	polls := 0
	f.printOut = func() string {
		polls++
		if polls <= 2 { // the pre-trigger read and one wait poll: run 4 in flight
			return startPrint(4, "running", "")
		}
		return startPrint(4, "not running", "0")
	}

	if _, err := h.s.Start(context.Background()); err != nil {
		t.Fatalf("Start: %v", err)
	}
	if got := f.mutations(); len(got) != 0 {
		t.Errorf("launchctl mutations = %q, want none (no kickstart of a running job)", got)
	}
}

func TestStartViaLaunchd_WholeCallSharesOneContextDeadline(t *testing.T) {
	f := &startFake{}
	h := newStartHarness(t, f)
	var dsclDeadline, launchctlDeadline time.Time
	run := f.run
	h.s.run = func(ctx context.Context, name string, args ...string) ([]byte, int, error) {
		d, ok := ctx.Deadline()
		if !ok {
			t.Errorf("%s ran without a deadline", name)
		}
		if name == "dscl" {
			dsclDeadline = d
		} else {
			launchctlDeadline = d
		}
		return run(ctx, name, args...)
	}
	h.jobThatFinishes(t, 1, "0", "")

	before := time.Now()
	if _, err := h.s.Start(context.Background()); err != nil {
		t.Fatalf("Start: %v", err)
	}
	if limit := before.Add(launchdStartWaitBudget + time.Second); dsclDeadline.After(limit) || launchctlDeadline.After(limit) {
		t.Errorf("deadlines %v / %v exceed the %s budget", dsclDeadline, launchctlDeadline, launchdStartWaitBudget)
	}
}

func TestStartViaLaunchd_ContextDeadlineReadsAsTimeout(t *testing.T) {
	f := &startFake{}
	h := newStartHarness(t, f)
	f.printOut = func() string { return startPrint(1, "running", "") }
	h.s.sleep = func(ctx context.Context, _ time.Duration) error { return context.DeadlineExceeded }

	if _, err := h.s.Start(context.Background()); err == nil || !strings.Contains(err.Error(), "did not finish within 25s") {
		t.Fatalf("error = %v, want the timeout error", err)
	}
}

func TestStartViaLaunchd_LoadBranches(t *testing.T) {
	tests := []struct {
		name     string
		preWrite bool // a plist identical to the desired one already exists
		stale    bool // a managed plist with different bytes exists
		loaded   bool
		wantMut  []string
	}{
		{
			name:    "not loaded bootstraps",
			wantMut: []string{"launchctl bootstrap " + startTestDomain + " {plist}"},
		},
		{
			name:     "loaded and unchanged kickstarts",
			preWrite: true,
			loaded:   true,
			wantMut:  []string{"launchctl kickstart " + startTestService},
		},
		{
			name:    "loaded and stale reloads",
			stale:   true,
			loaded:  true,
			wantMut: []string{"launchctl bootout " + startTestService, "launchctl bootstrap " + startTestDomain + " {plist}"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := &startFake{loaded: tt.loaded}
			h := newStartHarness(t, f)
			// A kickstart increments a counter that already stood at 3; a
			// fresh bootstrap starts from 0.
			runs := 1
			if tt.preWrite {
				runs = 4
				p, err := h.s.job(context.Background())
				if err != nil {
					t.Fatal(err)
				}
				mustWrite(t, h.plist, string(p.plist))
			}
			if tt.stale {
				mustWrite(t, h.plist, "<!-- "+ManagedMarker+" -->\nstale")
			}
			h.jobThatFinishes(t, runs, "0", "ok\n")
			if tt.loaded && !tt.stale {
				// the pre-trigger print reports the baseline (3 runs)
				base := true
				finish := h.f.printOut
				h.f.printOut = func() string {
					if base {
						base = false
						return startPrint(3, "not running", "0")
					}
					return finish()
				}
			}

			if _, err := h.s.Start(context.Background()); err != nil {
				t.Fatalf("Start: %v", err)
			}
			var want []string
			for _, m := range tt.wantMut {
				want = append(want, strings.ReplaceAll(m, "{plist}", h.plist))
			}
			if got := f.mutations(); !reflect.DeepEqual(got, want) {
				t.Errorf("launchctl mutations = %q\nwant %q", got, want)
			}
		})
	}
}

func TestStartViaLaunchd_SuccessRelaysOnlyThisRunsLog(t *testing.T) {
	f := &startFake{}
	h := newStartHarness(t, f)
	h.appendLog(t, "previous run output\n")
	h.jobThatFinishes(t, 1, "0", "run-kit daemon started (rk-daemon/rk-daemon/serve)\n")

	out, err := h.s.Start(context.Background())
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	if out != "run-kit daemon started (rk-daemon/rk-daemon/serve)" {
		t.Errorf("output = %q, want only the lines appended since the trigger", out)
	}
}

func TestStartViaLaunchd_NonZeroExitReportsCodeLogAndPath(t *testing.T) {
	f := &startFake{}
	h := newStartHarness(t, f)
	h.jobThatFinishes(t, 1, "1", "Error: port 3000 already serving on 127.0.0.1\n")

	_, err := h.s.Start(context.Background())
	if err == nil {
		t.Fatal("Start returned nil for a failing job")
	}
	for _, want := range []string{"exited 1", "already serving on", h.logPath} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q lacks %q", err, want)
		}
	}
}

func TestStartViaLaunchd_FailureTailIsBounded(t *testing.T) {
	f := &startFake{}
	h := newStartHarness(t, f)
	var lines strings.Builder
	for i := 0; i < 50; i++ {
		lines.WriteString("line " + strconv.Itoa(i) + "\n")
	}
	h.jobThatFinishes(t, 1, "2", lines.String())

	_, err := h.s.Start(context.Background())
	if err == nil {
		t.Fatal("Start returned nil for a failing job")
	}
	if strings.Contains(err.Error(), "line 29\n") || !strings.Contains(err.Error(), "line 49") {
		t.Errorf("error tail not bounded to the last %d lines:\n%s", launchdStartTailLines, err)
	}
}

func TestStartViaLaunchd_TimeoutIsBoundedAndNamesLog(t *testing.T) {
	f := &startFake{}
	h := newStartHarness(t, f)
	f.printOut = func() string { return startPrint(1, "running", "") }
	f.onTrigger = func() { h.appendLog(t, "still starting\n") }

	_, err := h.s.Start(context.Background())
	if err == nil {
		t.Fatal("Start returned nil for a job that never finishes")
	}
	if !strings.Contains(err.Error(), "did not finish within 25s") || !strings.Contains(err.Error(), h.logPath) || !strings.Contains(err.Error(), "still starting") {
		t.Errorf("error = %q", err)
	}
	if h.slept > launchdStartWaitBudget {
		t.Errorf("waited %s, past the %s budget", h.slept, launchdStartWaitBudget)
	}
}

func TestStartViaLaunchd_IgnoresNestedEndpointState(t *testing.T) {
	f := &startFake{}
	h := newStartHarness(t, f)
	// The job reports `running`; only a nested endpoint says `not running`.
	f.printOut = func() string {
		return "x = {\n\tstate = running\n\truns = 1\n\tendpoints = {\n\t\tstate = not running\n\t}\n}\n"
	}

	if _, err := h.s.Start(context.Background()); err == nil || !strings.Contains(err.Error(), "did not finish") {
		t.Fatalf("Start = %v, want a timeout (the job never left running)", err)
	}
}

func TestStartViaLaunchd_BootstrapFailureSurfaces(t *testing.T) {
	f := &startFake{bootstrapErr: "Bootstrap failed: 5: Input/output error"}
	h := newStartHarness(t, f)

	_, err := h.s.Start(context.Background())
	if err == nil || !strings.Contains(err.Error(), "launchctl bootstrap gui/501") || !strings.Contains(err.Error(), "Input/output error") {
		t.Fatalf("error = %v, want the bootstrap command and its output", err)
	}
}

func TestStartViaLaunchd_RefusesForeignPlist(t *testing.T) {
	f := &startFake{}
	h := newStartHarness(t, f)
	mustWrite(t, h.plist, "<plist>not ours</plist>")

	if _, err := h.s.Start(context.Background()); err == nil || !strings.Contains(err.Error(), "not written by rk daemon start --via-launchd") {
		t.Fatalf("error = %v, want the foreign-plist refusal", err)
	}
	if got := f.mutations(); len(got) != 0 {
		t.Errorf("launchctl mutations after refusal = %q", got)
	}
}

func TestStartViaLaunchd_ContextCancelStopsWait(t *testing.T) {
	f := &startFake{}
	h := newStartHarness(t, f)
	f.printOut = func() string { return startPrint(1, "running", "") }
	h.s.sleep = func(ctx context.Context, _ time.Duration) error { return errors.New("canceled") }

	if _, err := h.s.Start(context.Background()); err == nil || !strings.Contains(err.Error(), "canceled") {
		t.Fatalf("error = %v, want the sleep error", err)
	}
}

func TestLaunchdPlist_LabelIsEscaped(t *testing.T) {
	data := launchdPlist("a&b", "/bin/zsh", "x", "/l", "")
	if got := launchdParsePlist(t, data)["Label"]; got != "a&b" {
		t.Errorf("label did not round-trip: %#v", got)
	}
}

func mustWrite(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}
