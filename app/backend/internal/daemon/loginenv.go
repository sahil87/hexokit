package daemon

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"hexokit/internal/config"
	"hexokit/internal/daemon/autostart"
	"hexokit/internal/loginshell"
)

const (
	// loginEnvMarker precedes the `env -0` records in the capture's stdout;
	// everything before it is profile noise (banners, motd, echo).
	loginEnvMarker = "__RK_LOGIN_ENV__"
	// loginEnvScript is one simple command line valid in bash, zsh and fish
	// (printf is a builtin or external in all three; POSIX single quotes parse
	// the same in each).
	loginEnvScript = `printf '` + loginEnvMarker + `\0'; exec env -0`
	// loginEnvDefaultPath is the near-empty PATH the capture starts from; the
	// profile builds the rest (brew shellenv, nvm, ...).
	loginEnvDefaultPath = "/usr/local/bin:/usr/bin:/bin:/usr/sbin:/sbin"
	loginShellTimeout   = 3 * time.Second
	loginShellFallback  = "/bin/sh"
)

// loginEnvTimeout bounds the login-shell capture and loginEnvWaitDelay how long
// the wait lingers on inherited stdout after the shell exits. Vars so tests can
// shrink them to drive the timeout and lingering-child branches.
var (
	loginEnvTimeout   = 10 * time.Second
	loginEnvWaitDelay = 2 * time.Second
)

// loginEnvPassthrough names the variables a fresh ssh/terminal login gets from
// PAM or the session manager, which a profile does not recreate (the XDG
// session plumbing, the D-Bus session bus), plus the two that must survive
// for the daemon to keep finding its own world: TMUX_TMPDIR decides where
// every tmux socket lives, and TZ/LANG shape every child's formatting.
var loginEnvPassthrough = []string{
	"HOME", "USER", "LOGNAME", "LANG", "TZ",
	"XDG_RUNTIME_DIR", "XDG_SESSION_ID", "XDG_SESSION_TYPE", "XDG_SESSION_CLASS",
	"DBUS_SESSION_BUS_ADDRESS", "TMPDIR", "TMUX_TMPDIR",
	"SSH_AUTH_SOCK", "DISPLAY", "WAYLAND_DISPLAY", "XAUTHORITY",
}

// loginEnvDropped are per-process or per-terminal variables that describe the
// capture's own process rather than the user's environment.
var loginEnvDropped = map[string]bool{
	"TMUX": true, "TMUX_PANE": true, "PWD": true, "OLDPWD": true, "SHLVL": true, "_": true,
}

// deploymentEnvKeys are the daemon's deployment binding plus its log tee:
// they come from the caller (resolved in startSession), never the profile.
var deploymentEnvKeys = []string{
	config.PortEnvVar, config.HostEnvVar, config.CodeServerPortEnvVar, LogEnvVar,
}

// Seams over the capture's OS touchpoints (the package's package-var idiom).
var (
	loginEnvFn           = LoginEnv
	loginEnvShellFn      = resolveLoginShell
	loginEnvRunFn        = runLoginShell
	loginEnvEnvironFn    = os.Environ
	loginEnvInjectedFn   = autostart.InjectedEnvNames
	loginEnvGOOS         = runtime.GOOS
	loginShellLookupFn   = lookupLoginShell
	loginShellUsernameFn = func() (string, error) {
		u, err := user.Current()
		if err != nil {
			return "", err
		}
		return u.Username, nil
	}
	loginShellGetenvFn = os.Getenv
	// accountHomeFn returns the home directory the account database lists for
	// the current user ("" when it cannot answer).
	accountHomeFn = func() string {
		u, err := user.Current()
		if err != nil {
			return ""
		}
		return u.HomeDir
	}
)

// LoginEnv returns the user's fresh environment as KEY=VALUE entries, read
// from their login shell the way a new terminal would see it — independent of
// the process that triggered the daemon start. The shell is resolved from the
// directory service, run as a non-interactive login shell (`-lc`, matching how
// autostart starts the daemon) from a near-empty allowlisted base env so a
// caller's session-local variables (CLAUDECODE, TMUX, ...) cannot ride along.
// On a shll install the captured PATH gains shll's bin directory (see
// withManagedBin).
//
// A capture that cannot complete (timeout, non-zero exit, missing marker, no
// HOME/PATH, no tmux on the captured PATH) returns the current process
// environment — same filtering — and a non-nil warning; the caller decides
// whether that fallback may be applied.
//
// A caller whose HOME is not the account's own is an isolated rig or sandbox
// (the CLI demo rig, a test harness): a login shell there would read the rig's
// empty profile and strip its stub PATH and XDG isolation, so the caller's
// environment, filtered the same way, is returned as-is with no warning.
func LoginEnv(ctx context.Context) ([]string, error) {
	if isolatedCaller(loginEnvEnvironFn()) {
		return filterLoginEnv(loginEnvEnvironFn()), nil
	}
	env, err := captureLoginEnv(ctx)
	if err != nil {
		return filterLoginEnv(loginEnvEnvironFn()), err
	}
	return env, nil
}

func captureLoginEnv(ctx context.Context) ([]string, error) {
	ctx, cancel := context.WithTimeout(ctx, loginEnvTimeout)
	defer cancel()

	shell := loginEnvShellFn(ctx)
	base := loginBaseEnv(loginEnvEnvironFn(), shell)
	out, err := loginEnvRunFn(ctx, shell, loginEnvScript, base)
	// A profile that backgrounds a process holding stdout ends the wait with
	// ErrWaitDelay after the shell itself succeeded; the records are judged on
	// their own below.
	if err != nil && !errors.Is(err, exec.ErrWaitDelay) {
		if ctx.Err() != nil {
			return nil, fmt.Errorf("%s -lc timed out after %s", filepath.Base(shell), loginEnvTimeout)
		}
		return nil, fmt.Errorf("%s -lc: %w", filepath.Base(shell), err)
	}
	records, err := parseLoginEnv(out)
	if err != nil {
		return nil, err
	}
	env := filterLoginEnv(records)
	if !envHas(env, "HOME") || !envHas(env, "PATH") {
		return nil, errors.New("the login shell reported no HOME or PATH")
	}
	env = withManagedBinEnv(env, shllBinDirFn())
	if !onPath(envValueOf(env, "PATH"), "tmux") {
		return nil, errors.New("tmux is not on the PATH the login shell built")
	}
	return env, nil
}

// isolatedCaller reports whether environ's HOME differs from the account's
// home directory. An unknown account home or an unset HOME is not isolation:
// the capture runs and falls back on its own failure.
func isolatedCaller(environ []string) bool {
	home := envValueOf(environ, "HOME")
	account := accountHomeFn()
	if home == "" || account == "" {
		return false
	}
	return !sameDir(home, account)
}

func sameDir(a, b string) bool {
	resolve := func(p string) string {
		if r, err := filepath.EvalSymlinks(p); err == nil {
			return r
		}
		return filepath.Clean(p)
	}
	return resolve(a) == resolve(b)
}

// onPath reports whether name is an executable regular file in one of pathVar's
// directories.
func onPath(pathVar, name string) bool {
	for _, dir := range filepath.SplitList(pathVar) {
		if dir == "" {
			continue
		}
		if info, err := os.Stat(filepath.Join(dir, name)); err == nil && !info.IsDir() && info.Mode().Perm()&0o111 != 0 {
			return true
		}
	}
	return false
}

func envValueOf(env []string, key string) string {
	for _, kv := range env {
		if v, ok := strings.CutPrefix(kv, key+"="); ok {
			return v
		}
	}
	return ""
}

// runLoginShell executes `<shell> -lc <script>` with exactly env, stdin on
// /dev/null, from the home directory, and returns its stdout.
func runLoginShell(ctx context.Context, shell, script string, env []string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, shell, "-lc", script)
	cmd.Env = env
	cmd.Dir = "/"
	for _, kv := range env {
		if v, ok := strings.CutPrefix(kv, "HOME="); ok && filepath.IsAbs(v) {
			cmd.Dir = v
		}
	}
	cmd.Stdin = nil
	cmd.WaitDelay = loginEnvWaitDelay
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		if msg := strings.TrimSpace(stderr.String()); msg != "" {
			err = fmt.Errorf("%w: %s", err, lastLine(msg))
		}
		if errors.Is(err, exec.ErrWaitDelay) {
			return out, err
		}
		return nil, err
	}
	return out, nil
}

func lastLine(s string) string {
	if i := strings.LastIndexByte(s, '\n'); i >= 0 {
		return s[i+1:]
	}
	return s
}

// loginBaseEnv builds the capture's starting environment from environ: the
// passthrough allowlist, LC_*, SHELL set to the resolved shell, and a minimal
// PATH.
func loginBaseEnv(environ []string, shell string) []string {
	allowed := make(map[string]bool, len(loginEnvPassthrough))
	for _, k := range loginEnvPassthrough {
		allowed[k] = true
	}
	base := make([]string, 0, len(loginEnvPassthrough)+4)
	for _, kv := range environ {
		name, value, ok := strings.Cut(kv, "=")
		if !ok || value == "" {
			continue
		}
		if allowed[name] || strings.HasPrefix(name, "LC_") {
			base = append(base, kv)
		}
	}
	return append(base, "SHELL="+shell, "PATH="+loginEnvDefaultPath)
}

// parseLoginEnv returns the NUL-separated KEY=VALUE records after the marker.
func parseLoginEnv(out []byte) ([]string, error) {
	_, after, found := bytes.Cut(out, []byte(loginEnvMarker+"\x00"))
	if !found {
		return nil, errors.New("the login shell did not reach the capture command (profile exited early?)")
	}
	if len(after) == 0 || after[len(after)-1] != 0 {
		return nil, errors.New("the login shell's environment listing was cut short")
	}
	var records []string
	for _, rec := range bytes.Split(after, []byte{0}) {
		if len(rec) > 0 {
			records = append(records, string(rec))
		}
	}
	return records, nil
}

// filterLoginEnv drops entries that are not part of the user's environment:
// malformed or unnamed records, per-process variables, the deployment binding
// (resolved from the caller), and on macOS the names launchd injects into
// every agent. A repeated name keeps its last value.
func filterLoginEnv(records []string) []string {
	drop := make(map[string]bool, len(loginEnvDropped)+len(deploymentEnvKeys)+3)
	for k := range loginEnvDropped {
		drop[k] = true
	}
	for _, k := range deploymentEnvKeys {
		drop[k] = true
	}
	if loginEnvGOOS == "darwin" {
		for _, k := range loginEnvInjectedFn() {
			drop[k] = true
		}
	}
	index := make(map[string]int, len(records))
	out := make([]string, 0, len(records))
	for _, rec := range records {
		name, _, ok := strings.Cut(rec, "=")
		if !ok || name == "" || drop[name] {
			continue
		}
		if i, seen := index[name]; seen {
			out[i] = rec
			continue
		}
		index[name] = len(out)
		out = append(out, rec)
	}
	return out
}

func envHas(env []string, key string) bool {
	for _, kv := range env {
		if v, ok := strings.CutPrefix(kv, key+"="); ok && v != "" {
			return true
		}
	}
	return false
}

// withDeploymentBinding appends the caller's raw RK_PORT / RK_HOST /
// RK_CODE_SERVER_PORT to env when set non-empty. Raw rather than resolved so
// config-only installs stay config-driven; startSession passes the resolved
// values to the new session via -e.
func withDeploymentBinding(env []string) []string {
	out := append([]string(nil), env...)
	for _, k := range []string{config.PortEnvVar, config.HostEnvVar, config.CodeServerPortEnvVar} {
		if v := os.Getenv(k); v != "" {
			out = append(out, k+"="+v)
		}
	}
	return out
}

// resolveLoginShell reads the user's shell from the directory service (never
// $SHELL, which names whatever shell ran rk), then falls back to $SHELL and
// /bin/sh.
func resolveLoginShell(ctx context.Context) string {
	if name, err := loginShellUsernameFn(); err == nil && name != "" {
		if sh := loginShellLookupFn(ctx, loginEnvGOOS, name); sh != "" {
			return sh
		}
	}
	if sh := loginShellGetenvFn("SHELL"); filepath.IsAbs(sh) {
		return sh
	}
	return loginShellFallback
}

// lookupLoginShell asks the directory service for name's shell: dscl on
// macOS, getent (which also covers NSS/LDAP accounts) elsewhere. "" when the
// lookup cannot answer.
func lookupLoginShell(ctx context.Context, goos, name string) string {
	ctx, cancel := context.WithTimeout(ctx, loginShellTimeout)
	defer cancel()
	if goos == "darwin" {
		out, err := exec.CommandContext(ctx, "dscl", ".", "-read", "/Users/"+name, "UserShell").Output()
		if err != nil {
			return ""
		}
		sh, _ := loginshell.ParseDscl(out)
		return sh
	}
	out, err := exec.CommandContext(ctx, "getent", "passwd", name).Output()
	if err != nil {
		return ""
	}
	if sh, found := loginshell.ParsePasswd(out); found && filepath.IsAbs(sh) {
		return sh
	}
	return ""
}
