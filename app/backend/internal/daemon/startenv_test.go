package daemon

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"hexokit/internal/config"
	"hexokit/internal/testutil"
)

// startEnvRig is the shared setup for the startSession environment tests: a
// private socket, gui/code-server seams that issue no tmux, and a fake serve
// that dumps its environment to a file.
type startEnvRig struct {
	socket string
	exe    string
	envOut string
	warn   *bytes.Buffer
}

func newStartEnvRig(t *testing.T) *startEnvRig {
	t.Helper()
	if !hasTmux() {
		t.Skip("tmux not in PATH")
	}
	if testing.Short() {
		t.Skip("skipping integration test in short mode")
	}
	socket := testSocketName("startenv")
	_ = exec.Command("tmux", "-L", socket, "kill-server").Run()
	t.Cleanup(func() { _ = exec.Command("tmux", "-L", socket, "kill-server").Run() })
	withServerSocket(t, socket)
	withGUISetting(t, false)
	withGUISeams(t, false)
	withCodeServerSeams(t, true)

	dir := t.TempDir()
	envOut := filepath.Join(dir, "serve-env")
	testutil.WriteStub(t, dir, "fake-serve", "#!/bin/sh\nenv > "+envOut+".tmp && mv "+envOut+".tmp "+envOut+"\nsleep 300\n")

	warn := &bytes.Buffer{}
	origWarn := daemonWarnWriter
	daemonWarnWriter = warn
	t.Cleanup(func() { daemonWarnWriter = origWarn })
	return &startEnvRig{socket: socket, exe: filepath.Join(dir, "fake-serve"), envOut: envOut, warn: warn}
}

func withLoginEnv(t *testing.T, fn func(context.Context) ([]string, error)) {
	t.Helper()
	orig := loginEnvFn
	loginEnvFn = fn
	t.Cleanup(func() { loginEnvFn = orig })
}

// serveEnv waits for the fake serve's environment dump and returns it as a map.
func (r *startEnvRig) serveEnv(t *testing.T) map[string]string {
	t.Helper()
	var data []byte
	testutil.MustWaitUntil(t, 5*time.Second, func() bool {
		var err error
		data, err = os.ReadFile(r.envOut)
		return err == nil
	}, "timed out waiting for the serve env dump")
	env := map[string]string{}
	for _, line := range strings.Split(string(data), "\n") {
		if k, v, ok := strings.Cut(line, "="); ok {
			env[k] = v
		}
	}
	return env
}

func (r *startEnvRig) birthWith(t *testing.T, kv ...string) {
	t.Helper()
	cmd := exec.Command("tmux", "-L", r.socket, "new-session", "-d", "-s", "placeholder", "sleep", "300")
	cmd.Env = append(os.Environ(), kv...)
	if err := cmd.Run(); err != nil {
		t.Fatalf("birthing placeholder: %v", err)
	}
}

func stubLogin(extra ...string) func(context.Context) ([]string, error) {
	return func(context.Context) ([]string, error) {
		return append([]string{"HOME=" + os.Getenv("HOME"), "PATH=" + os.Getenv("PATH")}, extra...), nil
	}
}

// A live server's stale environment is replaced: changed and new keys land,
// keys absent from the capture go, and the new serve pane sees the result.
func TestStartSession_LiveServerEnvReplaced(t *testing.T) {
	rig := newStartEnvRig(t)
	rig.birthWith(t, "STALE_VAR=old", "CHANGED_VAR=old")
	withLoginEnv(t, stubLogin("CHANGED_VAR=new", "NEW_VAR=fresh value", "AGY_ADC_AUTH=1"))

	if err := startSession(rig.exe); err != nil {
		t.Fatalf("startSession: %v", err)
	}
	for key, want := range map[string]string{"CHANGED_VAR": "new", "NEW_VAR": "fresh value", "AGY_ADC_AUTH": "1"} {
		if got, set := globalEnvOn(t, rig.socket, key); !set || got != want {
			t.Errorf("global %s = (%q, %v), want (%q, true)", key, got, set, want)
		}
	}
	if v, set := globalEnvOn(t, rig.socket, "STALE_VAR"); set {
		t.Errorf("global STALE_VAR = %q, want unset", v)
	}
	env := rig.serveEnv(t)
	if env["AGY_ADC_AUTH"] != "1" || env["CHANGED_VAR"] != "new" {
		t.Errorf("serve pane env AGY_ADC_AUTH=%q CHANGED_VAR=%q, want the fresh values", env["AGY_ADC_AUTH"], env["CHANGED_VAR"])
	}
	if _, ok := env["STALE_VAR"]; ok {
		t.Error("serve pane still sees STALE_VAR")
	}
	if rig.warn.Len() != 0 {
		t.Errorf("unexpected warning: %q", rig.warn)
	}
}

// With no server the birthing client carries the capture as the global env —
// the caller's own variables (an agent shell's CLAUDECODE) do not become the
// server's environment.
func TestStartSession_BirthUsesCapturedEnv(t *testing.T) {
	rig := newStartEnvRig(t)
	t.Setenv("CALLER_ONLY_VAR", "agent-shell")
	t.Setenv(config.PortEnvVar, "3991")
	withLoginEnv(t, stubLogin("FRESH_VAR=1"))

	if err := startSession(rig.exe); err != nil {
		t.Fatalf("startSession: %v", err)
	}
	env := rig.serveEnv(t)
	if env["FRESH_VAR"] != "1" {
		t.Errorf("serve pane FRESH_VAR = %q, want 1", env["FRESH_VAR"])
	}
	if v, ok := env["CALLER_ONLY_VAR"]; ok {
		t.Errorf("serve pane CALLER_ONLY_VAR = %q, want the caller's env not to be inherited on birth", v)
	}
	if v, set := globalEnvOn(t, rig.socket, "CALLER_ONLY_VAR"); set {
		t.Errorf("global CALLER_ONLY_VAR = %q, want unset", v)
	}
	if v, _ := globalEnvOn(t, rig.socket, config.PortEnvVar); v != "3991" {
		t.Errorf("global %s = %q, want the caller's raw binding 3991", config.PortEnvVar, v)
	}
}

// The caller's deployment binding beats a profile export, through the real
// capture path (fake login shell that emits RK_PORT).
func TestStartSession_CallerBindingBeatsProfile(t *testing.T) {
	rig := newStartEnvRig(t)
	rig.birthWith(t)
	dir := t.TempDir()
	testutil.WriteStub(t, dir, "fakesh", "#!/bin/sh\nprintf '"+loginEnvMarker+"\\0HOME=/h\\0PATH="+os.Getenv("PATH")+"\\0RK_PORT=555\\0RK_HOST=profile-host\\0PROFILE_VAR=p\\0'\n")
	withLoginShell(t, filepath.Join(dir, "fakesh"))
	withLoginEnv(t, LoginEnv)
	withAccountHome(t, os.Getenv("HOME"))
	t.Setenv(config.PortEnvVar, "3991")
	t.Setenv(config.HostEnvVar, "")

	if err := startSession(rig.exe); err != nil {
		t.Fatalf("startSession: %v", err)
	}
	if v, _ := globalEnvOn(t, rig.socket, config.PortEnvVar); v != "3991" {
		t.Errorf("global RK_PORT = %q, want the caller's 3991 over the profile's 555", v)
	}
	if v, set := globalEnvOn(t, rig.socket, config.HostEnvVar); set {
		t.Errorf("global RK_HOST = %q, want unset (the profile's value must not leak)", v)
	}
	if v, _ := globalEnvOn(t, rig.socket, "PROFILE_VAR"); v != "p" {
		t.Errorf("global PROFILE_VAR = %q, want p", v)
	}
	if got := rig.serveEnv(t)[config.PortEnvVar]; got != "3991" {
		t.Errorf("serve RK_PORT = %q, want 3991", got)
	}
}

// A failed capture warns, leaves a live server's environment untouched, and
// still starts the daemon.
func TestStartSession_CaptureFailureKeepsServerEnv(t *testing.T) {
	rig := newStartEnvRig(t)
	rig.birthWith(t, "KEEP_ME=old")
	t.Setenv("AGENT_SHELL_ONLY", "leak")
	withLoginEnv(t, func(context.Context) ([]string, error) {
		return []string{"HOME=/h", "PATH=/bin", "AGENT_SHELL_ONLY=leak"}, errors.New("zsh -lc timed out after 10s")
	})

	if err := startSession(rig.exe); err != nil {
		t.Fatalf("startSession with a failed capture: %v", err)
	}
	if v, _ := globalEnvOn(t, rig.socket, "KEEP_ME"); v != "old" {
		t.Errorf("global KEEP_ME = %q, want the previous env kept", v)
	}
	if v, set := globalEnvOn(t, rig.socket, "AGENT_SHELL_ONLY"); set {
		t.Errorf("fallback env leaked into the live server: AGENT_SHELL_ONLY=%q", v)
	}
	want := "warning: could not read a fresh login environment (zsh -lc timed out after 10s); the daemon keeps its previous environment"
	if !strings.Contains(rig.warn.String(), want) {
		t.Errorf("warning = %q, want it to contain %q", rig.warn, want)
	}
	rig.serveEnv(t)
}

// An env-sync failure is logged and never fails the start.
func TestStartSession_SyncFailureDoesNotFailStart(t *testing.T) {
	rig := newStartEnvRig(t)
	rig.birthWith(t)
	withLoginEnv(t, stubLogin())
	orig := syncServerGlobalEnvFn
	syncServerGlobalEnvFn = func(context.Context, []string) error { return errors.New("source-file exploded") }
	t.Cleanup(func() { syncServerGlobalEnvFn = orig })

	if err := startSession(rig.exe); err != nil {
		t.Fatalf("startSession: %v, want the sync failure swallowed", err)
	}
	rig.serveEnv(t)
}

// An isolated caller (HOME is not the account home — the CLI demo rig) births
// the rk-daemon server with its own PATH, not a login shell's: the rig's stub
// binaries stay first, and no warning prints.
func TestStartSession_IsolatedCallerKeepsRigPath(t *testing.T) {
	rig := newStartEnvRig(t)
	rigBin := t.TempDir()
	rigPath := rigBin + string(os.PathListSeparator) + os.Getenv("PATH")
	t.Setenv("PATH", rigPath)
	t.Setenv("RIG_ONLY_VAR", "1")
	withAccountHome(t, "/home/not-the-rig-home")
	withLoginEnv(t, LoginEnv)
	ran := false
	origRun := loginEnvRunFn
	loginEnvRunFn = func(context.Context, string, string, []string) ([]byte, error) {
		ran = true
		return nil, errors.New("must not run")
	}
	t.Cleanup(func() { loginEnvRunFn = origRun })

	if err := startSession(rig.exe); err != nil {
		t.Fatalf("startSession: %v", err)
	}
	if ran {
		t.Error("a login shell ran for an isolated caller")
	}
	if v, _ := globalEnvOn(t, rig.socket, "PATH"); v != rigPath {
		t.Errorf("global PATH = %q, want the rig's %q", v, rigPath)
	}
	if v, _ := globalEnvOn(t, rig.socket, "RIG_ONLY_VAR"); v != "1" {
		t.Errorf("global RIG_ONLY_VAR = %q, want 1", v)
	}
	if rig.warn.Len() != 0 {
		t.Errorf("unexpected warning: %q", rig.warn)
	}
	rig.serveEnv(t)
}
