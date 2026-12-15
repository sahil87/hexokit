package hosts

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os/exec"
	"regexp"
	"strings"
	"time"

	"hexokit/internal/updatecheck"
	"hexokit/internal/validate"
)

// Timeouts for SSH bootstrap steps. Every subprocess runs under an explicit
// exec.CommandContext deadline (Constitution I).
const (
	sshProbeTimeout       = 20 * time.Second
	sshInstallTimeout     = 5 * time.Minute
	sshDaemonStartTimeout = 60 * time.Second
	sshTailscaleOnTimeout = 5*time.Minute + 30*time.Second
	stderrTailLines       = 5
)

// remotePathPrefix prepends Homebrew/linuxbrew bin directories because ssh exec
// runs a non-interactive shell whose default PATH often omits them.
const remotePathPrefix = `PATH="$PATH:/opt/homebrew/bin:/usr/local/bin:/home/linuxbrew/.linuxbrew/bin"`

// Fixed literal remote commands. User input is never interpolated into remote
// commands; the SSH target is passed as its own argv element after `--`.
const (
	remoteVersionCmd     = remotePathPrefix + " rk --version"
	remoteDaemonStartCmd = remotePathPrefix + " rk daemon start"
	remoteWhoamiJSONCmd  = remotePathPrefix + " rk whoami --json"
	remoteTailscaleOnCmd = remotePathPrefix + " rk tailscale on"
	remoteInstallCmd     = "curl -fsSL https://hexokit.com/install | sh -s -- hexokit"
)

type execResult struct {
	stdout   string
	stderr   string
	exitCode int
	err      error
}

// runCmdFn / runCmdStreamFn are subprocess seams overridden in unit tests.
var runCmdFn = runCmdImpl
var runCmdStreamFn = runCmdStreamImpl

func runCmdImpl(ctx context.Context, name string, args ...string) execResult {
	cmd := exec.CommandContext(ctx, name, args...)
	var stdout, stderr strings.Builder
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	code := 0
	if err != nil {
		code = -1
		if exitErr, ok := err.(*exec.ExitError); ok {
			code = exitErr.ExitCode()
		}
	}
	return execResult{stdout: stdout.String(), stderr: stderr.String(), exitCode: code, err: err}
}

func runCmdStreamImpl(ctx context.Context, onStderrLine func(string), name string, args ...string) execResult {
	cmd := exec.CommandContext(ctx, name, args...)
	var stdout strings.Builder
	cmd.Stdout = &stdout
	stderrPipe, err := cmd.StderrPipe()
	if err != nil {
		return execResult{exitCode: -1, err: err}
	}
	if err := cmd.Start(); err != nil {
		return execResult{exitCode: -1, err: err}
	}
	var stderr strings.Builder
	scanner := bufio.NewScanner(stderrPipe)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for scanner.Scan() {
		line := scanner.Text()
		stderr.WriteString(line)
		stderr.WriteByte('\n')
		if trimmed := strings.TrimSpace(line); trimmed != "" && onStderrLine != nil {
			onStderrLine(trimmed)
		}
	}
	scanErr := scanner.Err()
	err = cmd.Wait()
	if err == nil && scanErr != nil {
		err = scanErr
	}
	code := 0
	if err != nil {
		code = -1
		if exitErr, ok := err.(*exec.ExitError); ok {
			code = exitErr.ExitCode()
		}
	}
	return execResult{stdout: stdout.String(), stderr: stderr.String(), exitCode: code, err: err}
}

func sshExec(ctx context.Context, target, remoteCmd string, timeout time.Duration) execResult {
	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	return runCmdFn(runCtx, "ssh",
		"-o", "BatchMode=yes",
		"-o", "ConnectTimeout=5",
		"--",
		target, remoteCmd)
}

func sshExecStream(ctx context.Context, target, remoteCmd string, timeout time.Duration, onStderrLine func(string)) execResult {
	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	return runCmdStreamFn(runCtx, onStderrLine, "ssh",
		"-o", "BatchMode=yes",
		"-o", "ConnectTimeout=5",
		"--",
		target, remoteCmd)
}

func sshUnreachable(res execResult) bool {
	return res.exitCode == 255
}

func rkMissing(res execResult) bool {
	if res.exitCode == 127 {
		return true
	}
	return res.err != nil && strings.Contains(res.stderr, "command not found")
}

func authFailureError(target string, res execResult) error {
	tail := stderrTail(res.stderr)
	if tail != "" {
		tail = ":\n" + tail
	}
	return fmt.Errorf("ssh to %s failed non-interactively%s\nHint: run `ssh %s` once from a terminal to set up keys and host trust, then retry", target, tail, target)
}

func stderrTail(stderr string) string {
	var lines []string
	for _, l := range strings.Split(stderr, "\n") {
		if strings.TrimSpace(l) != "" {
			lines = append(lines, strings.TrimRight(l, "\r"))
		}
	}
	if len(lines) > stderrTailLines {
		lines = lines[len(lines)-stderrTailLines:]
	}
	return strings.Join(lines, "\n")
}

func installFailureDetail(res execResult) string {
	if tail := stderrTail(res.stderr); tail != "" {
		return tail
	}
	if res.err != nil {
		return res.err.Error()
	}
	return "unknown error"
}

var versionPattern = regexp.MustCompile(`\bv?(\d+\.\d+\.\d+\S*)`)

func parseRemoteVersion(output string) string {
	m := versionPattern.FindStringSubmatch(output)
	if m == nil {
		return ""
	}
	return m[1]
}

func comparableVersion(v string) bool {
	return parseRemoteVersion(v) != ""
}

// VersionOlder reports whether the remote rk version is older than localVer.
// Local "dev" builds or unparseable version strings return false so callers
// never downgrade or guess on non-release builds.
func VersionOlder(remoteVer, localVer string) bool {
	if !comparableVersion(remoteVer) || !comparableVersion(localVer) {
		return false
	}
	return updatecheck.AnyIncrease(parseRemoteVersion(remoteVer), parseRemoteVersion(localVer))
}

// DefaultNameFromTarget derives a host name from an SSH target (the token
// after the last '@', with '.' mapped to '-'), validated against hosts.yaml
// naming rules.
func DefaultNameFromTarget(target string) (string, error) {
	token := target
	if i := strings.LastIndex(token, "@"); i >= 0 {
		token = token[i+1:]
	}
	name := strings.ReplaceAll(token, ".", "-")
	if msg := ValidateName(name); msg != "" {
		return "", fmt.Errorf("cannot derive a valid host name from %q (%s) — pass one with --name", target, strings.ToLower(msg[:1])+msg[1:])
	}
	return name, nil
}

type remoteWhoami struct {
	CanonicalURL  string `json:"canonicalUrl"`
	Name          string `json:"name"`
	Hostname      string `json:"hostname"`
	Transport     string `json:"transport"`
	DaemonRunning bool   `json:"daemonRunning"`
}

func parseRemoteWhoami(stdout string) (remoteWhoami, bool) {
	trimmed := strings.TrimSpace(stdout)
	if trimmed == "" {
		return remoteWhoami{}, false
	}
	var env struct {
		OK     bool          `json:"ok"`
		Result *remoteWhoami `json:"result"`
	}
	if err := json.Unmarshal([]byte(trimmed), &env); err != nil {
		return remoteWhoami{}, false
	}
	if !env.OK || env.Result == nil {
		return remoteWhoami{}, false
	}
	return *env.Result, true
}

func remoteDaemonAlreadyUp(res execResult) bool {
	combined := res.stdout + res.stderr
	return strings.Contains(combined, "daemon already running") ||
		strings.Contains(combined, "already serving on")
}

func extractCanonicalHTTPSURL(stdout string) string {
	var lastLine string
	for _, raw := range strings.Split(stdout, "\n") {
		if trimmed := strings.TrimSpace(raw); trimmed != "" {
			lastLine = trimmed
		}
	}
	if lastLine == "" {
		return ""
	}
	norm, err := NormalizeOrigin(lastLine)
	if err != nil || !strings.HasPrefix(norm, "https://") {
		return ""
	}
	return norm
}

// BootstrapOptions configures one-shot SSH enrollment via Bootstrap.
type BootstrapOptions struct {
	Name             string
	HostsPath        string
	HTTPClient       *http.Client
	SelfCanonicalURL string
	SelfOrigins      []string
}

// BootstrapResult reports the outcome of Bootstrap.
type BootstrapResult struct {
	Name          string    `json:"name"`
	URL           string    `json:"url"`
	CanonicalURL  string    `json:"canonicalUrl"`
	Transport     Transport `json:"transport"`
	RemoteVersion string    `json:"remoteVersion,omitempty"`
	Installed     bool      `json:"installed"`
	Updated       bool      `json:"updated"`
	Probed        bool      `json:"probed"`
	Existing      bool      `json:"existing"`
	Warning       string    `json:"warning,omitempty"`
}

// Bootstrap performs one-shot SSH onboarding into built-in Tailscale:
// validate target → probe/install/upgrade rk → start remote daemon →
// reuse ready `rk whoami --json` HTTPS canonicalUrl or stream `rk tailscale on` →
// best-effort local reachability probe → refuse self → save/update hosts.yaml.
// It never creates remotes.yaml, never opens an ssh -L tunnel, and never
// invokes tmux.
func Bootstrap(ctx context.Context, target, localVersion string, opts BootstrapOptions, progress func(format string, a ...any)) (BootstrapResult, error) {
	if progress == nil {
		progress = func(string, ...any) {}
	}
	if msg := validate.ValidateRemoteTarget(target); msg != "" {
		return BootstrapResult{}, fmt.Errorf("invalid SSH target: %s", msg)
	}
	opts.Name = strings.TrimSpace(opts.Name)
	if opts.Name != "" {
		if msg := ValidateName(opts.Name); msg != "" {
			return BootstrapResult{}, fmt.Errorf("invalid host name %q: %s", opts.Name, msg)
		}
	}

	displayName := opts.Name
	if displayName == "" {
		if d, err := DefaultNameFromTarget(target); err == nil {
			displayName = d
		} else {
			displayName = target
		}
	}

	var res BootstrapResult

	// 1. Probe remote rk.
	progress("connecting to %s…", displayName)
	probe := sshExec(ctx, target, remoteVersionCmd, sshProbeTimeout)
	if sshUnreachable(probe) {
		return BootstrapResult{}, authFailureError(target, probe)
	}

	// 2. Install HexoKit when missing, or upgrade if older than localVersion.
	if rkMissing(probe) {
		progress("installing HexoKit on %s…", displayName)
		install := sshExec(ctx, target, remoteInstallCmd, sshInstallTimeout)
		if sshUnreachable(install) {
			return BootstrapResult{}, authFailureError(target, install)
		}
		if install.err != nil {
			return BootstrapResult{}, fmt.Errorf("installing HexoKit on %s failed: %s", displayName, installFailureDetail(install))
		}
		res.Installed = true
		probe = sshExec(ctx, target, remoteVersionCmd, sshProbeTimeout)
		if sshUnreachable(probe) {
			return BootstrapResult{}, authFailureError(target, probe)
		}
		if probe.err != nil {
			return BootstrapResult{}, fmt.Errorf("HexoKit still not runnable on %s after install: %s", displayName, stderrTail(probe.stderr))
		}
	} else if probe.err != nil {
		return BootstrapResult{}, fmt.Errorf("probing HexoKit on %s failed: %s", displayName, stderrTail(probe.stderr))
	}
	res.RemoteVersion = parseRemoteVersion(probe.stdout)

	if !res.Installed && VersionOlder(res.RemoteVersion, localVersion) {
		progress("updating HexoKit on %s (v%s → v%s)…", displayName, res.RemoteVersion, parseRemoteVersion(localVersion))
		update := sshExec(ctx, target, remoteInstallCmd, sshInstallTimeout)
		if sshUnreachable(update) {
			return BootstrapResult{}, authFailureError(target, update)
		}
		if update.err != nil {
			return BootstrapResult{}, fmt.Errorf("updating HexoKit on %s failed: %s", displayName, installFailureDetail(update))
		}
		res.Updated = true
		if reprobe := sshExec(ctx, target, remoteVersionCmd, sshProbeTimeout); reprobe.err == nil {
			res.RemoteVersion = parseRemoteVersion(reprobe.stdout)
		}
	}

	// 3. Ensure remote daemon is running.
	progress("starting daemon on %s…", displayName)
	start := sshExec(ctx, target, remoteDaemonStartCmd, sshDaemonStartTimeout)
	if start.err != nil && !remoteDaemonAlreadyUp(start) {
		if sshUnreachable(start) {
			return BootstrapResult{}, authFailureError(target, start)
		}
		return BootstrapResult{}, fmt.Errorf("starting the HexoKit daemon on %s failed: %s", displayName, stderrTail(start.stderr))
	}

	// 4. Probe `rk whoami --json`; reuse ready HTTPS canonicalUrl if present.
	whoamiRes := sshExec(ctx, target, remoteWhoamiJSONCmd, sshProbeTimeout)
	if sshUnreachable(whoamiRes) {
		return BootstrapResult{}, authFailureError(target, whoamiRes)
	}
	var canonicalURL string
	var whoamiInfo remoteWhoami
	if parsed, ok := parseRemoteWhoami(whoamiRes.stdout); ok {
		whoamiInfo = parsed
		if parsed.CanonicalURL != "" {
			if norm, normErr := NormalizeOrigin(parsed.CanonicalURL); normErr == nil && strings.HasPrefix(norm, "https://") {
				canonicalURL = norm
			}
		}
	}

	// 5. Otherwise stream `rk tailscale on` and extract HTTPS canonicalUrl.
	if canonicalURL == "" {
		progress("enabling built-in Tailscale on %s…", displayName)
		tsRes := sshExecStream(ctx, target, remoteTailscaleOnCmd, sshTailscaleOnTimeout, func(line string) {
			progress("%s", line)
		})
		if sshUnreachable(tsRes) {
			return BootstrapResult{}, authFailureError(target, tsRes)
		}
		if tsRes.err != nil {
			return BootstrapResult{}, fmt.Errorf("enabling built-in Tailscale on %s failed: %s", displayName, installFailureDetail(tsRes))
		}
		canonicalURL = extractCanonicalHTTPSURL(tsRes.stdout)
		if canonicalURL == "" {
			fallbackWhoami := sshExec(ctx, target, remoteWhoamiJSONCmd, sshProbeTimeout)
			if sshUnreachable(fallbackWhoami) {
				return BootstrapResult{}, authFailureError(target, fallbackWhoami)
			}
			if parsed, ok := parseRemoteWhoami(fallbackWhoami.stdout); ok {
				whoamiInfo = parsed
				if parsed.CanonicalURL != "" {
					if norm, normErr := NormalizeOrigin(parsed.CanonicalURL); normErr == nil && strings.HasPrefix(norm, "https://") {
						canonicalURL = norm
					}
				}
			}
		}
		if canonicalURL == "" {
			return BootstrapResult{}, fmt.Errorf("`xk tailscale on` on %s did not produce a canonical HTTPS URL — ensure built-in Tailscale sign-in completed and retry", displayName)
		}
	}

	// 6. Best-effort local reachability probe + self-registration guard.
	healthInfo, _, probeErr := Probe(ctx, opts.HTTPClient, canonicalURL)
	targetCanonical := canonicalURL
	var healthPtr *HealthInfo
	if probeErr == nil {
		res.Probed = true
		healthPtr = &healthInfo
		if healthInfo.CanonicalURL != "" {
			targetCanonical = healthInfo.CanonicalURL
		}
	}
	if IsSelf(canonicalURL, targetCanonical, opts.SelfCanonicalURL, opts.SelfOrigins) {
		return BootstrapResult{}, fmt.Errorf("refusing to register this host (%s) to itself", canonicalURL)
	}

	// 7. Atomically save/update hosts.yaml.
	savedName, existing, err := saveBootstrappedHost(opts.HostsPath, canonicalURL, opts.Name, healthPtr, &whoamiInfo, target)
	if err != nil {
		return BootstrapResult{}, err
	}

	res.Name = savedName
	res.URL = canonicalURL
	res.CanonicalURL = canonicalURL
	res.Transport = ClassifyTransport(canonicalURL)
	res.Existing = existing
	if probeErr != nil {
		res.Warning = fmt.Sprintf("registered %s in hosts.yaml, but could not verify direct reachability from this machine (%v)", canonicalURL, probeErr)
		progress("%s", res.Warning)
	} else {
		progress("direct access verified at %s — saved to hosts.yaml as %s", canonicalURL, savedName)
		if selfCanon, normErr := NormalizeOrigin(opts.SelfCanonicalURL); normErr == nil && selfCanon != "" {
			if peerBackErr := registerSelfOnPeer(ctx, opts.HTTPClient, canonicalURL, selfCanon); peerBackErr != nil {
				note := fmt.Sprintf("could not register this host on %s (%v)", canonicalURL, peerBackErr)
				if res.Warning != "" {
					res.Warning += "; " + note
				} else {
					res.Warning = note
				}
				progress("%s", note)
			} else {
				progress("registered this host on %s", canonicalURL)
			}
		}
	}
	return res, nil
}

func registerSelfOnPeer(ctx context.Context, client *http.Client, remoteOrigin, selfCanonical string) error {
	reqCtx, cancel := context.WithTimeout(ctx, ProbeTimeout)
	defer cancel()

	var hc http.Client
	if client != nil {
		hc = *client
	}
	if hc.Timeout == 0 || hc.Timeout > ProbeTimeout {
		hc.Timeout = ProbeTimeout
	}
	hc.CheckRedirect = func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}

	payload, err := json.Marshal(struct {
		URL string `json:"url"`
	}{URL: selfCanonical})
	if err != nil {
		return err
	}

	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, remoteOrigin+"/api/hosts/add", bytes.NewReader(payload))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")

	resp, err := hc.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxProbeBodyBytes+1))
	if err != nil {
		return fmt.Errorf("reading response: %w", err)
	}
	if len(raw) > maxProbeBodyBytes {
		return fmt.Errorf("response exceeded %d bytes", maxProbeBodyBytes)
	}
	if resp.StatusCode != http.StatusOK {
		var errDoc struct {
			Error string `json:"error"`
		}
		if json.Unmarshal(raw, &errDoc) == nil && errDoc.Error != "" {
			return fmt.Errorf("HTTP %d: %s", resp.StatusCode, errDoc.Error)
		}
		return fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	return nil
}

func deriveBootstrapHostName(explicitName string, healthInfo *HealthInfo, whoami *remoteWhoami, target string) (string, error) {
	if explicitName != "" {
		return explicitName, nil
	}
	if healthInfo != nil {
		if name, err := DeriveName(*healthInfo); err == nil {
			return name, nil
		}
	}
	if whoami != nil && (whoami.Name != "" || whoami.Hostname != "") {
		if name, err := DeriveName(HealthInfo{
			InstanceName: whoami.Name,
			Hostname:     whoami.Hostname,
		}); err == nil {
			return name, nil
		}
	}
	return DefaultNameFromTarget(target)
}

func saveBootstrappedHost(hostsPath, canonicalURL, explicitName string, healthInfo *HealthInfo, whoami *remoteWhoami, target string) (string, bool, error) {
	if hostsPath == "" {
		var err error
		hostsPath, err = DefaultPath()
		if err != nil {
			return "", false, err
		}
	}

	var (
		savedName string
		existing  bool
	)
	_, err := Update(hostsPath, func(f *File) (bool, error) {
		if match := f.FindByURL(canonicalURL); match != nil {
			if explicitName != "" && explicitName != match.Name {
				return false, fmt.Errorf("host %s is already registered as %q (conflicts with --name %q)", canonicalURL, match.Name, explicitName)
			}
			savedName = match.Name
			existing = true
			if match.CanonicalURL != canonicalURL {
				match.CanonicalURL = canonicalURL
				return true, nil
			}
			return false, nil
		}

		candidateName, err := deriveBootstrapHostName(explicitName, healthInfo, whoami, target)
		if err != nil {
			return false, err
		}
		if collision := f.FindByName(candidateName); collision != nil {
			return false, fmt.Errorf("a host named %q already exists in %s with a different URL (%s)", candidateName, hostsPath, collision.URL)
		}
		f.Hosts = append(f.Hosts, Host{
			Name:         candidateName,
			URL:          canonicalURL,
			CanonicalURL: canonicalURL,
		})
		savedName = candidateName
		return true, nil
	})
	if err != nil {
		return "", false, err
	}
	return savedName, existing, nil
}
