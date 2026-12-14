package daemon

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"hexokit/internal/config"
	"hexokit/internal/testutil"
)

// withLoginShell points the capture at shell (a path) for the test and
// restores the resolver on cleanup.
func withLoginShell(t *testing.T, shell string) {
	t.Helper()
	orig := loginEnvShellFn
	loginEnvShellFn = func(context.Context) string { return shell }
	t.Cleanup(func() { loginEnvShellFn = orig })
}

func withAccountHome(t *testing.T, home string) {
	t.Helper()
	orig := accountHomeFn
	accountHomeFn = func() string { return home }
	t.Cleanup(func() { accountHomeFn = orig })
}

func envValue(env []string, key string) (string, bool) {
	for _, kv := range env {
		if v, ok := strings.CutPrefix(kv, key+"="); ok {
			return v, true
		}
	}
	return "", false
}

func TestParseLoginEnv(t *testing.T) {
	t.Run("records after the marker, noise before ignored", func(t *testing.T) {
		out := []byte("motd banner\nmore noise\n" + loginEnvMarker + "\x00A=1\x00B=two words\x00MULTI=a\nb\x00")
		got, err := parseLoginEnv(out)
		if err != nil {
			t.Fatalf("parseLoginEnv: %v", err)
		}
		want := []string{"A=1", "B=two words", "MULTI=a\nb"}
		if !slices.Equal(got, want) {
			t.Errorf("records = %q, want %q", got, want)
		}
	})
	t.Run("missing marker is an error", func(t *testing.T) {
		if _, err := parseLoginEnv([]byte("A=1\x00B=2\x00")); err == nil {
			t.Error("parseLoginEnv without a marker = nil error, want one")
		}
	})
}

func TestFilterLoginEnv(t *testing.T) {
	got := filterLoginEnv([]string{
		"TMUX=/tmp/x,1,0", "TMUX_PANE=%1", "PWD=/x", "OLDPWD=/y", "SHLVL=3", "_=/usr/bin/env",
		"=orphan", "NOEQUALS",
		config.PortEnvVar + "=1", config.HostEnvVar + "=h", config.CodeServerPortEnvVar + "=2", LogEnvVar + "=/l",
		"KEEP=1", "EMPTY=", "DUP=a", "DUP=b",
	})
	want := []string{"KEEP=1", "EMPTY=", "DUP=b"}
	if !slices.Equal(got, want) {
		t.Errorf("filterLoginEnv = %q, want %q", got, want)
	}
}

func TestFilterLoginEnv_DarwinDropsLaunchdNames(t *testing.T) {
	orig := loginEnvGOOS
	loginEnvGOOS = "darwin"
	t.Cleanup(func() { loginEnvGOOS = orig })
	got := filterLoginEnv([]string{"XPC_SERVICE_NAME=x", "XPC_FLAGS=0", "OSLogRateLimit=64", "KEEP=1"})
	if !slices.Equal(got, []string{"KEEP=1"}) {
		t.Errorf("darwin filter = %q, want only KEEP=1", got)
	}
	loginEnvGOOS = "linux"
	got = filterLoginEnv([]string{"XPC_FLAGS=0"})
	if !slices.Equal(got, []string{"XPC_FLAGS=0"}) {
		t.Errorf("linux filter = %q, want XPC_FLAGS kept", got)
	}
}

func TestLoginBaseEnv_Allowlist(t *testing.T) {
	environ := []string{
		"HOME=/home/u", "USER=u", "LOGNAME=u", "SHELL=/bin/stale", "LANG=en_US.UTF-8", "LC_TIME=C", "TZ=UTC",
		"PATH=/agent/bin", "XDG_RUNTIME_DIR=/run/user/1000", "XDG_SESSION_ID=3", "DBUS_SESSION_BUS_ADDRESS=unix:path=/x",
		"TMPDIR=/tmp/u", "TMUX_TMPDIR=/tmp/t", "SSH_AUTH_SOCK=/run/agent.sock", "DISPLAY=:0", "WAYLAND_DISPLAY=wayland-0", "XAUTHORITY=/home/u/.Xauthority", "TMUX=/s,1,0", "TMUX_PANE=%3",
		"CLAUDECODE=1", "CLAUDE_CODE_SESSION_ID=abc", "AI_AGENT=x", "EMPTY_ALLOWED=", "AWS_SECRET=zzz",
	}
	got := loginBaseEnv(environ, "/usr/bin/zsh")
	for _, key := range []string{"HOME", "USER", "LOGNAME", "LANG", "LC_TIME", "TZ", "XDG_RUNTIME_DIR", "XDG_SESSION_ID", "DBUS_SESSION_BUS_ADDRESS", "TMPDIR", "TMUX_TMPDIR", "SSH_AUTH_SOCK", "DISPLAY", "WAYLAND_DISPLAY", "XAUTHORITY"} {
		if _, ok := envValue(got, key); !ok {
			t.Errorf("base env missing %s: %q", key, got)
		}
	}
	for _, key := range []string{"TMUX", "TMUX_PANE", "CLAUDECODE", "CLAUDE_CODE_SESSION_ID", "AI_AGENT", "AWS_SECRET"} {
		if _, ok := envValue(got, key); ok {
			t.Errorf("base env leaked %s: %q", key, got)
		}
	}
	if v, _ := envValue(got, "SHELL"); v != "/usr/bin/zsh" {
		t.Errorf("SHELL = %q, want the resolved shell", v)
	}
	if v, _ := envValue(got, "PATH"); v != loginEnvDefaultPath {
		t.Errorf("PATH = %q, want the minimal default (not the caller's)", v)
	}
}

// TestLoginEnv_RealLoginShell runs the real capture through /bin/sh -l with a
// temp HOME whose .profile exports a variable: the export arrives, profile
// output before the marker is ignored, and a caller-only variable never does.
func TestLoginEnv_RealLoginShell(t *testing.T) {
	if _, err := os.Stat("/bin/sh"); err != nil {
		t.Skip("no /bin/sh")
	}
	home := t.TempDir()
	if err := os.WriteFile(filepath.Join(home, ".profile"), []byte("echo profile-noise\nexport FRESH_VAR='from profile'\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	t.Setenv("CLAUDECODE", "1")
	t.Setenv("TMUX", "/tmp/tmux-1/default,1,0")
	t.Setenv(config.PortEnvVar, "9")
	withLoginShell(t, "/bin/sh")
	withAccountHome(t, home)

	env, err := LoginEnv(context.Background())
	if err != nil {
		t.Fatalf("LoginEnv: %v", err)
	}
	if v, _ := envValue(env, "FRESH_VAR"); v != "from profile" {
		t.Errorf("FRESH_VAR = %q, want the profile's export", v)
	}
	for _, key := range []string{"CLAUDECODE", "TMUX", config.PortEnvVar} {
		if v, ok := envValue(env, key); ok {
			t.Errorf("%s = %q leaked into the capture", key, v)
		}
	}
	if v, _ := envValue(env, "HOME"); v != home {
		t.Errorf("HOME = %q, want %q", v, home)
	}
}

func TestLoginEnv_FallbackOnFailure(t *testing.T) {
	cases := []struct {
		name   string
		script string
		want   string
	}{
		{"non-zero exit", "#!/bin/sh\necho boom >&2\nexit 3\n", "boom"},
		{"missing marker", "#!/bin/sh\nexit 0\n", "capture command"},
		{"no PATH or HOME", "#!/bin/sh\nprintf '" + loginEnvMarker + "\\0FOO=1\\0'\n", "HOME or PATH"},
		{"tmux not on the captured PATH", "#!/bin/sh\nprintf '" + loginEnvMarker + "\\0HOME=/h\\0PATH=/nonexistent-rk-dir\\0'\n", "tmux is not on the PATH"},
		{"truncated listing", "#!/bin/sh\nprintf '" + loginEnvMarker + "\\0HOME=/h\\0PATH=/us'\n", "cut short"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			testutil.WriteStub(t, dir, "fakesh", c.script)
			withLoginShell(t, filepath.Join(dir, "fakesh"))
			t.Setenv("FALLBACK_PROBE", "from-process")
			t.Setenv("TMUX", "/s,1,0")

			env, err := LoginEnv(context.Background())
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("err = %v, want a warning containing %q", err, c.want)
			}
			if v, _ := envValue(env, "FALLBACK_PROBE"); v != "from-process" {
				t.Errorf("fallback env FALLBACK_PROBE = %q, want the process env", v)
			}
			if _, ok := envValue(env, "TMUX"); ok {
				t.Error("fallback env kept TMUX")
			}
		})
	}
}

func TestLoginEnv_TimeoutFallsBack(t *testing.T) {
	dir := t.TempDir()
	testutil.WriteStub(t, dir, "slowsh", "#!/bin/sh\nexec sleep 30\n")
	withLoginShell(t, filepath.Join(dir, "slowsh"))
	orig := loginEnvTimeout
	loginEnvTimeout = 200 * time.Millisecond
	t.Cleanup(func() { loginEnvTimeout = orig })

	start := time.Now()
	env, err := LoginEnv(context.Background())
	if err == nil || !strings.Contains(err.Error(), "timed out") {
		t.Fatalf("err = %v, want a timeout warning", err)
	}
	if len(env) == 0 {
		t.Error("timeout fallback returned an empty env")
	}
	if elapsed := time.Since(start); elapsed > 5*time.Second {
		t.Errorf("LoginEnv took %s, want it bounded near the timeout", elapsed)
	}
}

func TestResolveLoginShell_Chain(t *testing.T) {
	origName, origLookup, origGetenv := loginShellUsernameFn, loginShellLookupFn, loginShellGetenvFn
	t.Cleanup(func() {
		loginShellUsernameFn, loginShellLookupFn, loginShellGetenvFn = origName, origLookup, origGetenv
	})
	loginShellUsernameFn = func() (string, error) { return "u", nil }
	loginShellGetenvFn = func(string) string { return "/env/shell" }

	loginShellLookupFn = func(context.Context, string, string) string { return "/dir/shell" }
	if got := resolveLoginShell(context.Background()); got != "/dir/shell" {
		t.Errorf("directory service answer = %q, want /dir/shell (not $SHELL)", got)
	}
	loginShellLookupFn = func(context.Context, string, string) string { return "" }
	if got := resolveLoginShell(context.Background()); got != "/env/shell" {
		t.Errorf("fallback = %q, want $SHELL", got)
	}
	loginShellGetenvFn = func(string) string { return "" }
	if got := resolveLoginShell(context.Background()); got != "/bin/sh" {
		t.Errorf("last resort = %q, want /bin/sh", got)
	}
	loginShellUsernameFn = func() (string, error) { return "", errors.New("no user") }
	if got := resolveLoginShell(context.Background()); got != "/bin/sh" {
		t.Errorf("no username = %q, want /bin/sh", got)
	}
}

func TestWithDeploymentBinding(t *testing.T) {
	t.Setenv(config.PortEnvVar, "4001")
	t.Setenv(config.HostEnvVar, "")
	t.Setenv(config.CodeServerPortEnvVar, "4999")
	in := []string{"A=1"}
	got := withDeploymentBinding(in)
	want := []string{"A=1", config.PortEnvVar + "=4001", config.CodeServerPortEnvVar + "=4999"}
	if !slices.Equal(got, want) {
		t.Errorf("withDeploymentBinding = %q, want %q", got, want)
	}
	if len(in) != 1 {
		t.Error("withDeploymentBinding mutated its input")
	}
}

// A profile that backgrounds a process holding stdout ends the wait with
// ErrWaitDelay after the shell succeeded; the intact capture is still used.
func TestLoginEnv_AcceptsCaptureAfterWaitDelay(t *testing.T) {
	dir := t.TempDir()
	testutil.WriteStub(t, dir, "lingersh", "#!/bin/sh\nprintf '"+loginEnvMarker+"\\0HOME=/h\\0PATH="+os.Getenv("PATH")+"\\0LINGER_OK=1\\0'\nsleep 5 &\nexit 0\n")
	withLoginShell(t, filepath.Join(dir, "lingersh"))
	orig := loginEnvWaitDelay
	loginEnvWaitDelay = 200 * time.Millisecond
	t.Cleanup(func() { loginEnvWaitDelay = orig })

	start := time.Now()
	env, err := LoginEnv(context.Background())
	if err != nil {
		t.Fatalf("LoginEnv = %v, want the intact capture accepted", err)
	}
	if v, _ := envValue(env, "LINGER_OK"); v != "1" {
		t.Errorf("LINGER_OK = %q, want 1 from the capture", v)
	}
	if elapsed := time.Since(start); elapsed > 4*time.Second {
		t.Errorf("LoginEnv took %s, want it bounded by the wait delay", elapsed)
	}
}

// A caller whose HOME is not the account's is an isolated rig: no login shell
// runs, its environment (stub PATH included) is returned filtered, silently.
func TestLoginEnv_IsolatedCallerKeepsOwnEnv(t *testing.T) {
	withAccountHome(t, "/home/real-account")
	t.Setenv("HOME", t.TempDir())
	t.Setenv("PATH", "/rig/bin:/usr/bin")
	t.Setenv("RIG_MARKER", "1")
	t.Setenv("TMUX", "/s,1,0")
	ran := false
	origRun := loginEnvRunFn
	loginEnvRunFn = func(context.Context, string, string, []string) ([]byte, error) {
		ran = true
		return nil, errors.New("must not run")
	}
	t.Cleanup(func() { loginEnvRunFn = origRun })

	env, err := LoginEnv(context.Background())
	if err != nil {
		t.Fatalf("LoginEnv for an isolated caller = %v, want no warning", err)
	}
	if ran {
		t.Error("a login shell ran for an isolated caller")
	}
	if v, _ := envValue(env, "PATH"); v != "/rig/bin:/usr/bin" {
		t.Errorf("PATH = %q, want the rig's", v)
	}
	if v, _ := envValue(env, "RIG_MARKER"); v != "1" {
		t.Errorf("RIG_MARKER = %q, want 1", v)
	}
	if _, ok := envValue(env, "TMUX"); ok {
		t.Error("isolated env kept TMUX (R2 filtering must still apply)")
	}
}

func TestIsolatedCaller(t *testing.T) {
	home := t.TempDir()
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(home, link); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name, account string
		environ       []string
		want          bool
	}{
		{"same home", home, []string{"HOME=" + home}, false},
		{"symlinked home", home, []string{"HOME=" + link}, false},
		{"rig home", home, []string{"HOME=/tmp/rig/home"}, true},
		{"account unknown", "", []string{"HOME=/tmp/rig/home"}, false},
		{"HOME unset", home, nil, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			withAccountHome(t, c.account)
			if got := isolatedCaller(c.environ); got != c.want {
				t.Errorf("isolatedCaller = %v, want %v", got, c.want)
			}
		})
	}
}

func TestOnPath(t *testing.T) {
	dir := t.TempDir()
	testutil.WriteStub(t, dir, "tmux", "#!/bin/sh\n")
	if err := os.WriteFile(filepath.Join(dir, "notexec"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if !onPath("/nonexistent:"+dir, "tmux") {
		t.Error("onPath missed an executable on the PATH")
	}
	if onPath(dir, "notexec") || onPath("", "tmux") || onPath("/nonexistent", "tmux") {
		t.Error("onPath accepted a non-executable or absent file")
	}
}
