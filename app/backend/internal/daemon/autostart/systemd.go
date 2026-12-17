package autostart

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"hexokit/internal/fsatomic"
	"hexokit/internal/loginshell"
	"hexokit/internal/tmux"
)

// systemdUnitName is the user unit `on` writes and `off` removes. It names
// the product, not the binary (rk ↔ run-kit has drifted before), because off
// must find the same file forever.
const systemdUnitName = "hexokit-daemon.service"

const (
	systemdCtlTimeout = 10 * time.Second
	// systemdRestartTimeout bounds `on --now`: restart blocks for the whole
	// oneshot, which the unit itself caps with TimeoutStartSec.
	systemdRestartTimeout = 120 * time.Second
	systemdLookupTimeout  = 5 * time.Second
	systemdProbeTimeout   = 30 * time.Second
	systemdSudoTimeout    = 2 * time.Minute
	// systemdWaitDelay bounds Wait after a timeout: a login profile that
	// backgrounds a process still holding stdout would otherwise block Wait.
	systemdWaitDelay   = 3 * time.Second
	systemdServicePath = "/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin"

	// systemdBootedPath exists exactly when systemd is PID 1 (sd_booted(3)).
	systemdBootedPath    = "/run/systemd/system"
	systemdFallbackShell = "/bin/sh"
)

// systemdInjectedEnv are the variables systemd sets in every service process.
// Unstripped, they land in the rk-daemon tmux server's global environment and
// so in every agent (S1 findings, environment item 3).
var systemdInjectedEnv = []string{
	"INVOCATION_ID",
	"JOURNAL_STREAM",
	"MANAGERPID",
	"SYSTEMD_EXEC_PID",
	"MEMORY_PRESSURE_WATCH",
	"MEMORY_PRESSURE_WRITE",
}

var systemdErrMissing = errors.New("daemon autostart: systemd not found — on Linux, autostart needs a systemd user manager (systemctl --user)")

// systemdUnitTemplate is the S1 winning shape L7: oneshot + RemainAfterExit so the
// unit reads active after `rk daemon start` exits, KillMode=process so neither
// stop nor a start timeout ever kills the tmux server it births, and no
// Restart= — the OS starts the daemon once and never supervises it.
// TimeoutStartSec bounds a login profile that blocks (oneshot has no start
// timeout by default).
const systemdUnitTemplate = `# %s — rewritten by ` + "`xk daemon autostart on`" + `, removed by ` + "`off`" + `. Do not edit.
[Unit]
Description=HexoKit daemon (started once at boot/login, not supervised)

[Service]
Type=oneshot
RemainAfterExit=yes
KillMode=process
TimeoutStartSec=90
ExecStart=%s -lc "%s"

[Install]
WantedBy=default.target
`

// systemdRunFunc runs one bounded subprocess and returns its stdout. A non-zero exit
// returns the stdout read so far together with the error.
type systemdRunFunc func(ctx context.Context, timeout time.Duration, name string, args ...string) ([]byte, error)
type systemdRunEnvFunc func(ctx context.Context, timeout time.Duration, env []string, name string, args ...string) ([]byte, error)

// systemd is the Linux backend: a per-user systemd unit. Every OS touchpoint
// is a field so tests run no real systemctl/loginctl/getent and write only
// under a temp dir.
type systemd struct {
	run         systemdRunFunc
	runEnv      systemdRunEnvFunc
	managedTmux func() string
	runTTY      systemdRunFunc
	configDir   func() (string, error)
	username    func() (string, error)
	lookPath    func(string) (string, error)
	booted      func() bool
	rkPath      func() (string, error)
	getenv      func(string) string
	executable  func(string) bool
	hasTTY      func() bool
}

func init() {
	Register("linux", func() Backend { return newSystemd() })
}

func newSystemd() *systemd {
	return &systemd{
		run:         systemdExecRun,
		runEnv:      systemdExecRunEnv,
		managedTmux: tmux.ManagedBinary,
		runTTY:      systemdExecRunTTY,
		configDir:   os.UserConfigDir,
		username:    systemdCurrentUsername,
		lookPath:    exec.LookPath,
		booted:      func() bool { return systemdIsDir(systemdBootedPath) },
		rkPath:      RKPath,
		getenv:      os.Getenv,
		executable:  systemdIsExecutable,
		hasTTY:      systemdHasTTY,
	}
}

func systemdExecRun(ctx context.Context, timeout time.Duration, name string, args ...string) ([]byte, error) {
	return systemdExec(ctx, timeout, nil, false, name, args...)
}

func systemdExecRunEnv(ctx context.Context, timeout time.Duration, env []string, name string, args ...string) ([]byte, error) {
	return systemdExec(ctx, timeout, env, false, name, args...)
}

func systemdExecRunTTY(ctx context.Context, timeout time.Duration, name string, args ...string) ([]byte, error) {
	return systemdExec(ctx, timeout, nil, true, name, args...)
}

func systemdExec(ctx context.Context, timeout time.Duration, env []string, terminal bool, name string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	var stderr bytes.Buffer
	cmd := exec.CommandContext(ctx, name, args...)
	// SIGTERM, not the default SIGKILL: sudo restores the terminal's echo
	// mode on SIGTERM, and a SIGKILL mid-password-prompt leaves it off.
	cmd.Cancel = func() error { return cmd.Process.Signal(syscall.SIGTERM) }
	cmd.WaitDelay = systemdWaitDelay
	cmd.Env = env
	if terminal {
		cmd.Stdin = os.Stdin
		cmd.Stdout = os.Stdout
		cmd.Stderr = os.Stderr
	} else {
		cmd.Stderr = &stderr
	}
	var out []byte
	var err error
	if terminal {
		err = cmd.Run()
	} else {
		out, err = cmd.Output()
	}
	if err != nil {
		call := strings.Join(append([]string{name}, args...), " ")
		if msg := strings.TrimSpace(stderr.String()); msg != "" {
			return out, fmt.Errorf("%s: %w: %s", call, err, msg)
		}
		return out, fmt.Errorf("%s: %w", call, err)
	}
	return out, nil
}

func systemdHasTTY() bool {
	tty, err := os.Open("/dev/tty")
	if err != nil {
		return false
	}
	_ = tty.Close()
	return true
}

func systemdCurrentUsername() (string, error) {
	u, err := user.Current()
	if err != nil {
		return "", fmt.Errorf("looking up the current user: %w", err)
	}
	return u.Username, nil
}

func systemdIsDir(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

func systemdIsExecutable(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular() && info.Mode().Perm()&0o111 != 0
}

func (s *systemd) On(ctx context.Context, opts OnOptions) (Result, error) {
	if err := s.preflight(); err != nil {
		return Result{}, err
	}
	path, err := s.unitPath()
	if err != nil {
		return Result{}, err
	}
	res := Result{Name: systemdUnitName, Path: path}
	username, err := s.username()
	if err != nil {
		return res, err
	}
	shell, err := s.loginShell(ctx, username)
	if err != nil {
		return res, err
	}
	rk, err := s.rkPath()
	if err != nil {
		return res, fmt.Errorf("resolving the rk path: %w", err)
	}
	unit, err := systemdRenderUnit(shell, rk)
	if err != nil {
		return res, err
	}
	if err := s.probeTmux(ctx, username, shell); err != nil {
		return res, err
	}

	written, err := systemdWriteUnit(path, unit)
	if err != nil {
		return res, err
	}
	if written {
		if _, err := s.systemctl(ctx, systemdCtlTimeout, "daemon-reload"); err != nil {
			return res, err
		}
	}
	wasEnabled := s.isEnabled(ctx)
	if !wasEnabled {
		if _, err := s.systemctl(ctx, systemdCtlTimeout, "enable", systemdUnitName); err != nil {
			return res, err
		}
	}
	res.Changed = written || !wasEnabled
	linger, lingerChanged, err := s.ensureLingering(ctx, username, path, opts.NonInteractive)
	if err != nil {
		return res, err
	}
	res.Changed = res.Changed || lingerChanged

	// restart, not start: a bare start on an already-active RemainAfterExit
	// unit is a no-op, while restart re-runs ExecStart — and with
	// --if-not-running that is a success that touches nothing when the daemon
	// is already up.
	if opts.Now {
		if _, err := s.systemctl(ctx, systemdRestartTimeout, "restart", systemdUnitName); err != nil {
			return res, err
		}
		res.Started = true
	}
	res.Hints = systemdHints(username, shell, linger)
	return res, nil
}

// Off disables and deletes the unit. It never runs stop: the daemon the unit
// started keeps running, and even a stop under KillMode=process would leave
// the tmux server alive.
func (s *systemd) Off(ctx context.Context) (Result, error) {
	if err := s.preflight(); err != nil {
		return Result{}, err
	}
	path, err := s.unitPath()
	if err != nil {
		return Result{}, err
	}
	res := Result{Name: systemdUnitName, Path: path}
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		// An enabled unit with no file here was loaded from another search
		// path (often a user manager whose XDG_CONFIG_HOME differs from
		// rk's): drop its wants-link so autostart is really off.
		if !s.isEnabled(ctx) {
			return res, nil
		}
		if _, err := s.systemctl(ctx, systemdCtlTimeout, "disable", systemdUnitName); err != nil {
			return res, err
		}
		res.Changed = true
		res.Hints = []string{"the unit was enabled from a file outside " + path + "; it is disabled now but that file was left in place"}
		return res, nil
	}
	if err != nil {
		return res, fmt.Errorf("reading %s: %w", path, err)
	}
	if !systemdIsManaged(data) {
		return res, systemdForeignError(path)
	}
	if _, err := s.systemctl(ctx, systemdCtlTimeout, "disable", systemdUnitName); err != nil {
		return res, err
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return res, fmt.Errorf("removing %s: %w", path, err)
	}
	if _, err := s.systemctl(ctx, systemdCtlTimeout, "daemon-reload"); err != nil {
		return res, err
	}
	res.Changed = true
	return res, nil
}

// Status reports the registration. Probes that fail (loginctl without a
// session, a unit systemd never loaded) degrade their field instead of
// failing the verb.
func (s *systemd) Status(ctx context.Context) (Status, error) {
	if err := s.preflight(); err != nil {
		return Status{}, err
	}
	path, err := s.unitPath()
	if err != nil {
		return Status{}, err
	}
	st := Status{Platform: "linux", Manager: "systemd", Name: systemdUnitName, Path: path}
	username, err := s.username()
	if err != nil {
		return st, err
	}

	shell, shellErr := s.loginShell(ctx, username)
	if shellErr != nil {
		st.Hints = append(st.Hints, shellErr.Error())
	}
	st.Shell = shell
	rk, rkErr := s.rkPath()
	if rkErr != nil {
		st.Hints = append(st.Hints, "cannot resolve the rk path: "+rkErr.Error())
	}
	st.RKPath = rk

	data, err := os.ReadFile(path)
	st.Registered = err == nil && systemdIsManaged(data)
	switch {
	case err == nil && !st.Registered:
		st.Hints = append(st.Hints, systemdForeignError(path).Error())
	case err != nil && !errors.Is(err, fs.ErrNotExist):
		st.Hints = append(st.Hints, fmt.Sprintf("cannot read %s: %v", path, err))
	}
	if st.Registered && shellErr == nil && rkErr == nil {
		if want, err := systemdRenderUnit(shell, rk); err == nil && want != string(data) {
			st.Stale = true
			st.Hints = append(st.Hints, "the unit differs from what `xk daemon autostart on` would write now (the rk path or login shell changed): re-run it to refresh")
		}
	}

	st.Enabled = s.isEnabled(ctx)
	st.LastResult, st.LastExitCode = s.lastRun(ctx)
	st.Linger = s.linger(ctx, username)
	if st.Registered && st.Enabled {
		st.StartsAt = StartsAtLogin
		if st.Linger != nil && *st.Linger {
			st.StartsAt = StartsAtBoot
		}
	}
	if st.Registered {
		st.Hints = append(st.Hints, systemdHints(username, shell, st.Linger)...)
	}
	return st, nil
}

func (s *systemd) preflight() error {
	if _, err := s.lookPath("systemctl"); err != nil || !s.booted() {
		return systemdErrMissing
	}
	return nil
}

func (s *systemd) unitPath() (string, error) {
	dir, err := s.configDir()
	if err != nil {
		return "", fmt.Errorf("resolving the config dir: %w", err)
	}
	return filepath.Join(dir, "systemd", "user", systemdUnitName), nil
}

func (s *systemd) systemctl(ctx context.Context, timeout time.Duration, args ...string) ([]byte, error) {
	return s.run(ctx, timeout, "systemctl", append([]string{"--user"}, args...)...)
}

// isEnabled reads `is-enabled`, which exits non-zero for disabled and
// not-found units — those are answers, not failures.
func (s *systemd) isEnabled(ctx context.Context) bool {
	out, _ := s.systemctl(ctx, systemdCtlTimeout, "is-enabled", systemdUnitName)
	return strings.TrimSpace(string(out)) == "enabled"
}

// lastRun returns the unit's last Result and main-process exit code, or
// ("", nil) when the unit has not run since the user manager started.
func (s *systemd) lastRun(ctx context.Context) (string, *int) {
	out, err := s.systemctl(ctx, systemdCtlTimeout, "show", systemdUnitName,
		"-p", "Result", "-p", "ExecMainStatus", "-p", "ExecMainStartTimestampMonotonic")
	if err != nil {
		return "", nil
	}
	props := systemdParseProperties(out)
	if started := props["ExecMainStartTimestampMonotonic"]; started == "" || started == "0" {
		return "", nil
	}
	var code *int
	if n, err := strconv.Atoi(props["ExecMainStatus"]); err == nil {
		code = &n
	}
	return props["Result"], code
}

func systemdParseProperties(out []byte) map[string]string {
	props := map[string]string{}
	for _, line := range strings.Split(string(out), "\n") {
		if k, v, ok := strings.Cut(strings.TrimSpace(line), "="); ok {
			props[k] = v
		}
	}
	return props
}

// linger returns nil when logind cannot answer (no session, no logind).
func (s *systemd) linger(ctx context.Context, username string) *bool {
	out, err := s.run(ctx, systemdLookupTimeout, "loginctl", "show-user", username, "-p", "Linger", "--value")
	if err != nil {
		return nil
	}
	switch strings.TrimSpace(string(out)) {
	case "yes":
		on := true
		return &on
	case "no":
		off := false
		return &off
	}
	return nil
}

// probeTmux fails unless the daemon will find tmux at boot: shll's own, which
// HexoKit runs directly, or one on the PATH the login shell builds.
func (s *systemd) probeTmux(ctx context.Context, username, shell string) error {
	if s.managedTmux() != "" {
		return nil
	}
	env := []string{
		"HOME=" + s.getenv("HOME"),
		"USER=" + username,
		"LOGNAME=" + username,
		"SHELL=" + shell,
		"PATH=" + systemdServicePath,
	}
	if _, err := s.runEnv(ctx, systemdProbeTimeout, env, shell, "-lc", "command -v tmux"); err != nil {
		return fmt.Errorf("daemon autostart: login shell %s cannot find tmux on PATH, so the daemon would fail at boot; nothing was installed (%s). For Homebrew on Linux, add `eval \"$(/home/linuxbrew/.linuxbrew/bin/brew shellenv)\"` to that login profile: %w", shell, systemdProfileHint(shell), err)
	}
	return nil
}

func (s *systemd) ensureLingering(ctx context.Context, username, unitPath string, nonInteractive bool) (*bool, bool, error) {
	linger := s.linger(ctx, username)
	if linger != nil && *linger {
		return linger, false, nil
	}

	type attempt struct {
		name    string
		args    []string
		timeout time.Duration
		tty     bool
	}
	attempts := []attempt{{name: "loginctl", args: []string{"enable-linger", username}, timeout: systemdLookupTimeout}}
	if !nonInteractive && s.hasTTY() {
		attempts = append(attempts, attempt{name: "sudo", args: []string{"loginctl", "enable-linger", username}, timeout: systemdSudoTimeout, tty: true})
	} else {
		attempts = append(attempts, attempt{name: "sudo", args: []string{"-n", "loginctl", "enable-linger", username}, timeout: systemdLookupTimeout})
	}

	var lastErr error
	for _, attempt := range attempts {
		var err error
		if attempt.tty {
			_, err = s.runTTY(ctx, attempt.timeout, attempt.name, attempt.args...)
		} else {
			_, err = s.run(ctx, attempt.timeout, attempt.name, attempt.args...)
		}
		linger = s.linger(ctx, username)
		if linger != nil && *linger {
			return linger, true, nil
		}
		if err != nil {
			lastErr = err
		} else {
			lastErr = fmt.Errorf("%s %s exited successfully but Linger is not yes", attempt.name, strings.Join(attempt.args, " "))
		}
	}

	rollbackErr := s.rollbackUnit(ctx, unitPath)
	err := fmt.Errorf("daemon autostart: could not enable lingering for %s, so the daemon would not start at boot; nothing was installed.\nLast error: %v\nRun this, then re-run 'xk daemon autostart on':\n  sudo loginctl enable-linger %s", username, lastErr, username)
	if rollbackErr != nil {
		err = fmt.Errorf("%w\nRollback also failed: %v", err, rollbackErr)
	}
	return linger, false, err
}

func (s *systemd) rollbackUnit(ctx context.Context, path string) error {
	var errs []error
	if _, err := s.systemctl(ctx, systemdCtlTimeout, "disable", systemdUnitName); err != nil {
		errs = append(errs, err)
	}
	data, err := os.ReadFile(path)
	switch {
	case err == nil && systemdIsManaged(data):
		if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
			errs = append(errs, fmt.Errorf("removing %s: %w", path, err))
		}
	case err == nil:
		errs = append(errs, systemdForeignError(path))
	case !errors.Is(err, fs.ErrNotExist):
		errs = append(errs, fmt.Errorf("reading %s during rollback: %w", path, err))
	}
	if _, err := s.systemctl(ctx, systemdCtlTimeout, "daemon-reload"); err != nil {
		errs = append(errs, err)
	}
	return errors.Join(errs...)
}

// systemdHints is the advice both on and status print: how to get a
// boot-time start, and which profile the login shell actually reads.
func systemdHints(username, shell string, linger *bool) []string {
	var hints []string
	switch {
	case linger == nil:
		hints = append(hints, "cannot read the lingering state (loginctl); re-run `xk daemon autostart on` to enable it for boot, or run: sudo loginctl enable-linger "+username)
	case !*linger:
		hints = append(hints, "lingering is off, so the daemon starts at login, not at boot; re-run `xk daemon autostart on` to enable it, or run: sudo loginctl enable-linger "+username)
	}
	if shell != "" {
		hints = append(hints, systemdProfileHint(shell))
	}
	return hints
}

// systemdProfileHint names the files a non-interactive login shell reads: exports
// kept only in the interactive rc file never reach the daemon or its agents,
// and an rc-only TMUX_TMPDIR splits the tmux socket path.
func systemdProfileHint(shell string) string {
	const what = "keep PATH, credentials and TMUX_TMPDIR exports there"
	switch base := filepath.Base(shell); base {
	case "zsh":
		return "the daemon starts through `zsh -l`, which reads ~/.zprofile but not ~/.zshrc: " + what
	case "bash":
		return "the daemon starts through `bash -l`, which reads ~/.bash_profile or ~/.profile but not ~/.bashrc: " + what
	default:
		return "the daemon starts through `" + base + " -l` (a non-interactive login shell): exports made only for interactive shells are not seen; " + what + " in your login profile"
	}
}

// loginShell resolves the user's shell from the passwd database (getent also
// covers NSS/LDAP accounts), not from $SHELL, which reflects whatever shell
// ran rk; $SHELL is only the fallback when passwd cannot answer.
func (s *systemd) loginShell(ctx context.Context, username string) (string, error) {
	shell, found := "", false
	if out, err := s.run(ctx, systemdLookupTimeout, "getent", "passwd", username); err == nil {
		shell, found = loginshell.ParsePasswd(out)
	}
	if !found {
		shell = s.getenv("SHELL")
	}
	if shell == "" {
		// passwd(5): an empty shell field means /bin/sh.
		shell = systemdFallbackShell
	}
	if err := systemdCheckShell(shell); err != nil {
		return "", err
	}
	if !s.executable(shell) {
		return "", fmt.Errorf("login shell %s is not an executable file", shell)
	}
	return shell, nil
}

func systemdCheckShell(shell string) error {
	if err := systemdCheckPath("login shell", shell); err != nil {
		return err
	}
	// The shell is ExecStart's unquoted first word, where systemd splits on
	// whitespace and treats quotes as quoting.
	if strings.ContainsAny(shell, " \t'\"") {
		return fmt.Errorf("login shell %q contains whitespace or a quote", shell)
	}
	switch filepath.Base(shell) {
	case "nologin", "false":
		return fmt.Errorf("login shell %s does not run commands; set a real shell with chsh first", shell)
	}
	return nil
}

// systemdCheckPath admits only absolute paths free of control characters and
// backslashes: a newline would end the ExecStart line and inject unit
// directives, and fish (unlike POSIX shells) unescapes backslashes inside the
// single quotes StartScript wraps the rk path in.
func systemdCheckPath(what, p string) error {
	if !filepath.IsAbs(p) {
		return fmt.Errorf("%s %q is not an absolute path", what, p)
	}
	if strings.Contains(p, `\`) {
		return fmt.Errorf("%s %q contains a backslash", what, p)
	}
	for _, r := range p {
		if r < 0x20 || r == 0x7f {
			return fmt.Errorf("%s %q contains a control character", what, p)
		}
	}
	return nil
}

// systemdRenderUnit produces the unit file byte-for-byte. Pure, so Status can compare
// a fresh render against the file on disk.
func systemdRenderUnit(shell, rkPath string) (string, error) {
	if err := systemdCheckShell(shell); err != nil {
		return "", err
	}
	if err := systemdCheckPath("rk path", rkPath); err != nil {
		return "", err
	}
	script := StartScript(rkPath, systemdInjectedEnv)
	return fmt.Sprintf(systemdUnitTemplate, ManagedMarker, systemdEscape(shell), systemdEscape(script)), nil
}

var systemdEscaper = strings.NewReplacer(`\`, `\\`, `"`, `\"`, `%`, `%%`, `$`, `$$`)

// systemdEscape makes s literal inside an ExecStart double-quoted word:
// systemd C-unescapes backslashes and quotes, expands %-specifiers and
// $VARIABLES, so each is doubled or escaped.
func systemdEscape(s string) string {
	return systemdEscaper.Replace(s)
}

func systemdIsManaged(data []byte) bool {
	return bytes.Contains(data, []byte(ManagedMarker))
}

func systemdForeignError(path string) error {
	return fmt.Errorf("%s exists and is not managed by xk daemon autostart; remove or rename it first", path)
}

// systemdWriteUnit writes unit to path unless the file already holds exactly those
// bytes, and reports whether it wrote. It refuses to overwrite a file it did
// not generate.
func systemdWriteUnit(path, unit string) (bool, error) {
	existing, err := os.ReadFile(path)
	switch {
	case err == nil && !systemdIsManaged(existing):
		return false, systemdForeignError(path)
	case err == nil && string(existing) == unit:
		return false, nil
	case err != nil && !errors.Is(err, fs.ErrNotExist):
		return false, fmt.Errorf("reading %s: %w", path, err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return false, fmt.Errorf("creating %s: %w", filepath.Dir(path), err)
	}
	if err := fsatomic.WriteFile(path, []byte(unit), 0o644); err != nil {
		return false, fmt.Errorf("writing %s: %w", path, err)
	}
	return true, nil
}
