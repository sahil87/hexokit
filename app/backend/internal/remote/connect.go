package remote

import (
	"context"
	"fmt"
	"net/http"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"time"

	"rk/internal/hosts"
	"rk/internal/tmux"
	"rk/internal/validate"
)

// tmuxVersionProbeTimeout bounds the local `tmux -V` probe at Connect entry.
const tmuxVersionProbeTimeout = 5 * time.Second

// tmuxVersionFn probes the LOCAL tmux version for the Connect floor gate —
// the local tmux is what executes the tunnel argv, so it is the
// security-relevant one. Package-level seam (the tmuxRunFn/dialFn idiom).
var tmuxVersionFn = tmux.CurrentVersion

// Progress receives human-readable progress lines during Connect — the CLI
// wires it to the chatter channel (stderr; --quiet drops it), the desktop
// shell streams the same lines to the welcome page's amber progress line.
type Progress func(format string, a ...any)

// ConnectOptions configures optional behavior for ConnectWithOptions.
type ConnectOptions struct {
	// Tailscale invokes `rk tailscale on` on the remote when it has no ready
	// canonicalUrl yet, relaying login/cert progress locally and registering
	// the resulting canonicalUrl in local hosts.yaml.
	Tailscale bool
	// HostsPath overrides ~/.config/hexokit/hosts.yaml (defaults to hosts.DefaultPath()).
	HostsPath string
	// HTTPClient overrides the HTTP client used to probe direct tailnet reachability.
	HTTPClient *http.Client
	// SelfCanonicalURL and SelfOrigins identify the local host for self-dedupe.
	SelfCanonicalURL string
	SelfOrigins      []string
}

// ConnectResult is the outcome of a successful Connect.
type ConnectResult struct {
	// Remote is the resolved registration entry.
	Remote Remote
	// Origin is the final origin: direct canonicalUrl OR http://127.0.0.1:<local_port>.
	Origin string
	// RemoteVersion is the remote rk version after any bootstrap/update.
	RemoteVersion string
	// Installed is true when connect bootstrapped rk onto the remote.
	Installed bool
	// Updated is true when connect re-ran the installer for an older remote.
	Updated bool
	// DirectURL is non-empty when handoff selected a direct canonicalUrl.
	DirectURL string
	// Transport classifies the resulting origin (tailnet | https | http | ssh).
	Transport hosts.Transport
	// HostName is the registered hosts.yaml name (or Remote.Name on ssh path).
	HostName string
	// AddedToHosts is true when hosts.yaml was created/updated with the direct URL.
	AddedToHosts bool
	// Warning carries a non-fatal notice (e.g., direct URL registered but not locally reachable).
	Warning string
}

// Connect is the one idempotent get-in flow: ssh probe → install rk if
// missing → auto-update when the remote is older than local (never
// downgrade) → remote `rk daemon start` → whoami direct-Tailscale handoff or
// derive the remote origin via `rk url` → tunnel window up → local forward accepting.
//
// nameOrTarget resolves against the store (name match first, then verbatim
// target). localVersion is the running rk's version ("dev" skips the skew
// decision — a dev build cannot anchor a comparison).
func Connect(ctx context.Context, storePath, nameOrTarget, localVersion string, progress Progress) (ConnectResult, error) {
	return ConnectWithOptions(ctx, storePath, nameOrTarget, localVersion, ConnectOptions{}, progress)
}

// ConnectWithOptions is the configurable variant of Connect supporting
// automatic direct-Tailscale handoff and opt-in `--tailscale` enrollment.
func ConnectWithOptions(ctx context.Context, storePath, nameOrTarget, localVersion string, opts ConnectOptions, progress Progress) (ConnectResult, error) {
	if progress == nil {
		progress = func(string, ...any) {}
	}

	// Local tmux floor gate on the tunnel path, before any ssh: the tunnel
	// window's ssh argv relies on tmux ≥ 3.4 exec'ing a multi-argument
	// shell-command WITHOUT a shell — below the floor tmux shell-joins it, and
	// the remote target would be string-interpolated through a shell
	// (Constitution §I). --tailscale never opens a local tmux tunnel, so it
	// bypasses this gate; unknown versions pass through.
	if !opts.Tailscale {
		vctx, vcancel := context.WithTimeout(ctx, tmuxVersionProbeTimeout)
		v, vok := tmuxVersionFn(vctx)
		vcancel()
		if vok && v.BelowFloor() {
			return ConnectResult{}, fmt.Errorf("remote tunnels: %s", tmux.UpgradeHint(runtime.GOOS, exec.LookPath, v.Raw))
		}
	}

	var (
		r          Remote
		registered bool
	)
	if storePath != "" || !opts.Tailscale {
		f, err := Load(storePath)
		if err != nil {
			return ConnectResult{}, err
		}
		if found := f.Find(nameOrTarget); found != nil {
			r = *found
			registered = true
		}
	}
	if !registered {
		if !opts.Tailscale {
			return ConnectResult{}, fmt.Errorf("no remote named %q — register it first: rk remote add <target>", nameOrTarget)
		}
		if msg := validate.ValidateRemoteTarget(nameOrTarget); msg != "" {
			return ConnectResult{}, fmt.Errorf("invalid target: %s", msg)
		}
		fallbackName, err := DefaultName(nameOrTarget)
		if err != nil {
			return ConnectResult{}, err
		}
		r = Remote{Name: fallbackName, Target: nameOrTarget}
	}

	res := ConnectResult{Remote: r}

	// 1. Probe the remote rk.
	progress("connecting to %s…", r.Name)
	probe := sshExec(ctx, r.Target, remoteVersionCmd, sshProbeTimeout)
	if sshUnreachable(probe) {
		return ConnectResult{}, authFailureError(r.Target, probe)
	}

	// 2. Bootstrap when missing.
	if rkMissing(probe) {
		progress("installing rk on %s…", r.Name)
		install := sshExec(ctx, r.Target, remoteInstallCmd, sshInstallTimeout)
		if sshUnreachable(install) {
			return ConnectResult{}, authFailureError(r.Target, install)
		}
		if install.err != nil {
			return ConnectResult{}, fmt.Errorf("installing rk on %s failed: %s", r.Target, installFailureDetail(install))
		}
		res.Installed = true
		probe = sshExec(ctx, r.Target, remoteVersionCmd, sshProbeTimeout)
		if probe.err != nil {
			return ConnectResult{}, fmt.Errorf("rk still not runnable on %s after install: %s", r.Target, stderrTail(probe.stderr))
		}
	} else if probe.err != nil {
		return ConnectResult{}, fmt.Errorf("probing rk on %s failed: %s", r.Target, stderrTail(probe.stderr))
	}
	res.RemoteVersion = parseRemoteVersion(probe.stdout)

	// 3. Auto-update fold: only when the remote is OLDER than local. A newer
	// remote is left untouched (never downgrade); status output notes it.
	if !res.Installed && VersionOlder(res.RemoteVersion, localVersion) {
		progress("updating rk on %s (v%s → v%s)…", r.Name, res.RemoteVersion, parseRemoteVersion(localVersion))
		update := sshExec(ctx, r.Target, remoteInstallCmd, sshInstallTimeout)
		if sshUnreachable(update) {
			return ConnectResult{}, authFailureError(r.Target, update)
		}
		if update.err != nil {
			return ConnectResult{}, fmt.Errorf("updating rk on %s failed: %s", r.Target, installFailureDetail(update))
		}
		res.Updated = true
		if reprobe := sshExec(ctx, r.Target, remoteVersionCmd, sshProbeTimeout); reprobe.err == nil {
			res.RemoteVersion = parseRemoteVersion(reprobe.stdout)
		}
	}

	// 4. Remote daemon up. The daemon lives in tmux on the remote, so ssh
	// drops and laptop sleep lose nothing (Constitution VI). Already-running
	// (or an already-serving foreground serve) is success — the goal is a
	// serving remote, not a fresh process.
	progress("starting daemon on %s…", r.Name)
	start := sshExec(ctx, r.Target, remoteDaemonStartCmd, sshDaemonStartTimeout)
	if start.err != nil && !remoteDaemonAlreadyUp(start) {
		if sshUnreachable(start) {
			return ConnectResult{}, authFailureError(r.Target, start)
		}
		return ConnectResult{}, fmt.Errorf("starting the rk daemon on %s failed: %s", r.Target, stderrTail(start.stderr))
	}

	// 4b. Direct Tailscale probe: if the remote already exposes a ready
	// canonicalUrl, verify local reachability and hand off directly to
	// hosts.yaml without opening a local ssh -L tunnel. Older rk binaries
	// without `whoami` degrade silently to the tunnel path.
	registeredName := ""
	if registered {
		registeredName = r.Name
	}
	whoamiRes := sshExec(ctx, r.Target, remoteWhoamiJSONCmd, sshProbeTimeout)
	if sshUnreachable(whoamiRes) {
		return ConnectResult{}, authFailureError(r.Target, whoamiRes)
	}
	var directCanonical string
	var whoamiInfo remoteWhoami
	if parsed, ok := parseRemoteWhoami(whoamiRes.stdout); ok {
		whoamiInfo = parsed
		if parsed.CanonicalURL != "" {
			if norm, normErr := hosts.NormalizeOrigin(parsed.CanonicalURL); normErr == nil {
				directCanonical = norm
			}
		}
	}

	if directCanonical != "" {
		healthInfo, _, probeErr := hosts.Probe(ctx, opts.HTTPClient, directCanonical)
		if probeErr == nil {
			if hosts.IsSelf(directCanonical, healthInfo.CanonicalURL, opts.SelfCanonicalURL, opts.SelfOrigins) {
				return ConnectResult{}, fmt.Errorf("refusing to register this host (%s) to itself", directCanonical)
			}
			hostName, _, err := registerDirectHost(opts.HostsPath, directCanonical, registeredName, &healthInfo, &whoamiInfo, r.Target)
			if err != nil {
				return ConnectResult{}, err
			}
			progress("direct access verified at %s — saved to hosts.yaml as %s", directCanonical, hostName)
			res.Origin = directCanonical
			res.DirectURL = directCanonical
			res.Transport = hosts.ClassifyTransport(directCanonical)
			res.HostName = hostName
			res.AddedToHosts = true
			return res, nil
		}
		if !opts.Tailscale {
			progress("remote has canonical URL %s, but it is not directly reachable from this machine — falling back to SSH tunnel", directCanonical)
		} else {
			if hosts.IsSelf(directCanonical, directCanonical, opts.SelfCanonicalURL, opts.SelfOrigins) {
				return ConnectResult{}, fmt.Errorf("refusing to register this host (%s) to itself", directCanonical)
			}
			hostName, _, err := registerDirectHost(opts.HostsPath, directCanonical, registeredName, nil, &whoamiInfo, r.Target)
			if err != nil {
				return ConnectResult{}, err
			}
			warning := fmt.Sprintf("registered %s in hosts.yaml, but could not verify direct reachability from this machine (%v)", directCanonical, probeErr)
			progress("%s", warning)
			res.Origin = directCanonical
			res.DirectURL = directCanonical
			res.Transport = hosts.ClassifyTransport(directCanonical)
			res.HostName = hostName
			res.AddedToHosts = true
			res.Warning = warning
			return res, nil
		}
	}

	// 4c. Opt-in `--tailscale` activation when no canonicalUrl was ready yet.
	if opts.Tailscale {
		progress("enabling built-in Tailscale on %s…", r.Name)
		tsRes := sshExecStream(ctx, r.Target, remoteTailscaleOnCmd, sshTailscaleOnTimeout, func(line string) {
			progress("%s", line)
		})
		if sshUnreachable(tsRes) {
			return ConnectResult{}, authFailureError(r.Target, tsRes)
		}
		if tsRes.err != nil {
			return ConnectResult{}, fmt.Errorf("enabling built-in Tailscale on %s failed: %s", r.Name, installFailureDetail(tsRes))
		}
		canonicalURL := extractCanonicalURLFromStdout(tsRes.stdout)
		if canonicalURL == "" {
			fallbackWhoami := sshExec(ctx, r.Target, remoteWhoamiJSONCmd, sshProbeTimeout)
			if sshUnreachable(fallbackWhoami) {
				return ConnectResult{}, authFailureError(r.Target, fallbackWhoami)
			}
			if parsed, ok := parseRemoteWhoami(fallbackWhoami.stdout); ok {
				whoamiInfo = parsed
				if parsed.CanonicalURL != "" {
					if norm, normErr := hosts.NormalizeOrigin(parsed.CanonicalURL); normErr == nil && strings.HasPrefix(norm, "https://") {
						canonicalURL = norm
					}
				}
			}
		}
		if canonicalURL == "" {
			return ConnectResult{}, fmt.Errorf("`rk tailscale on` on %s did not produce a canonical HTTPS URL", r.Name)
		}

		healthInfo, _, probeErr := hosts.Probe(ctx, opts.HTTPClient, canonicalURL)
		targetCanonical := canonicalURL
		var healthPtr *hosts.HealthInfo
		if probeErr == nil {
			healthPtr = &healthInfo
			if healthInfo.CanonicalURL != "" {
				targetCanonical = healthInfo.CanonicalURL
			}
		}
		if hosts.IsSelf(canonicalURL, targetCanonical, opts.SelfCanonicalURL, opts.SelfOrigins) {
			return ConnectResult{}, fmt.Errorf("refusing to register this host (%s) to itself", canonicalURL)
		}
		hostName, _, err := registerDirectHost(opts.HostsPath, canonicalURL, registeredName, healthPtr, &whoamiInfo, r.Target)
		if err != nil {
			return ConnectResult{}, err
		}
		res.Origin = canonicalURL
		res.DirectURL = canonicalURL
		res.Transport = hosts.ClassifyTransport(canonicalURL)
		res.HostName = hostName
		res.AddedToHosts = true
		if probeErr != nil {
			res.Warning = fmt.Sprintf("registered %s in hosts.yaml, but could not verify direct reachability from this machine (%v)", canonicalURL, probeErr)
			progress("%s", res.Warning)
		} else {
			progress("direct access verified at %s — saved to hosts.yaml as %s", canonicalURL, hostName)
		}
		return res, nil
	}

	// 5. Derive the remote origin — request-time state, never persisted.
	res.Origin = r.Origin()
	res.Transport = hosts.TransportSSH
	res.HostName = r.Name

	urlRes := sshExec(ctx, r.Target, remoteURLCmd, sshProbeTimeout)
	if sshUnreachable(urlRes) {
		return ConnectResult{}, authFailureError(r.Target, urlRes)
	}
	if urlRes.err != nil {
		return ConnectResult{}, fmt.Errorf("deriving the remote origin (`rk url`) on %s failed: %s", r.Target, stderrTail(urlRes.stderr))
	}
	remotePort, err := parseRemotePort(urlRes.stdout)
	if err != nil {
		return ConnectResult{}, err
	}

	// 6. Tunnel window up — with the foreign-squatter guard: a listener on
	// the assigned port that is NOT our tunnel window means some other
	// process squats the stable origin. The port is immutable by design, so
	// this errors and tells; it never silently reassigns.
	localAddr := "127.0.0.1:" + strconv.Itoa(r.LocalPort)
	if TunnelUp(ctx, r.Name) {
		progress("tunnel already up on :%d", r.LocalPort)
	} else {
		if dialFn(localAddr, tunnelDialTimeout) {
			return ConnectResult{}, fmt.Errorf(
				"local port %d is in use by another process (not the %s tunnel) — its port is fixed to keep %s stable; stop the squatting process and rerun connect",
				r.LocalPort, r.Name, r.Origin())
		}
		progress("opening tunnel on :%d…", r.LocalPort)
		if err := openTunnel(ctx, r.Name, r.Target, r.LocalPort, remotePort); err != nil {
			return ConnectResult{}, err
		}
	}

	// 7. Wait for the forward to accept.
	if err := waitTunnelReady(ctx, r.Name, r.LocalPort); err != nil {
		return ConnectResult{}, err
	}
	return res, nil
}

func extractCanonicalURLFromStdout(stdout string) string {
	var lastLine string
	for _, raw := range strings.Split(stdout, "\n") {
		if trimmed := strings.TrimSpace(raw); trimmed != "" {
			lastLine = trimmed
		}
	}
	if lastLine == "" {
		return ""
	}
	norm, err := hosts.NormalizeOrigin(lastLine)
	if err != nil || !strings.HasPrefix(norm, "https://") {
		return ""
	}
	return norm
}

func deriveDirectHostName(registeredName string, healthInfo *hosts.HealthInfo, whoami *remoteWhoami, target string) (string, error) {
	if registeredName != "" && hosts.ValidateName(registeredName) == "" {
		return registeredName, nil
	}
	if healthInfo != nil {
		if name, err := hosts.DeriveName(*healthInfo); err == nil {
			return name, nil
		}
	}
	if whoami != nil && (whoami.Name != "" || whoami.Hostname != "") {
		if name, err := hosts.DeriveName(hosts.HealthInfo{
			InstanceName: whoami.Name,
			Hostname:     whoami.Hostname,
		}); err == nil {
			return name, nil
		}
	}
	def, err := DefaultName(target)
	if err != nil {
		return "", err
	}
	if msg := hosts.ValidateName(def); msg != "" {
		return "", fmt.Errorf("derived host name %q is invalid: %s", def, msg)
	}
	return def, nil
}

func registerDirectHost(hostsPath, canonicalURL, registeredName string, healthInfo *hosts.HealthInfo, whoami *remoteWhoami, target string) (string, bool, error) {
	if hostsPath == "" {
		var err error
		hostsPath, err = hosts.DefaultPath()
		if err != nil {
			return "", false, err
		}
	}
	candidateName, err := deriveDirectHostName(registeredName, healthInfo, whoami, target)
	if err != nil {
		return "", false, err
	}

	var (
		savedName string
		changed   bool
	)
	_, err = hosts.Update(hostsPath, func(f *hosts.File) (bool, error) {
		if match := f.FindByURL(canonicalURL); match != nil {
			savedName = match.Name
			if match.CanonicalURL != canonicalURL {
				match.CanonicalURL = canonicalURL
				changed = true
				return true, nil
			}
			return false, nil
		}
		if existing := f.FindByName(candidateName); existing != nil {
			return false, fmt.Errorf("a host named %q already exists in %s with a different URL (%s)", candidateName, hostsPath, existing.URL)
		}
		f.Hosts = append(f.Hosts, hosts.Host{
			Name:         candidateName,
			URL:          canonicalURL,
			CanonicalURL: canonicalURL,
		})
		savedName = candidateName
		changed = true
		return true, nil
	})
	if err != nil {
		return "", false, err
	}
	return savedName, changed, nil
}

// installFailureDetail prefers the stderr tail, falling back to the raw exec
// error so a silent installer failure still says something actionable.
func installFailureDetail(res execResult) string {
	if tail := stderrTail(res.stderr); tail != "" {
		return tail
	}
	if res.err != nil {
		return res.err.Error()
	}
	return "unknown error"
}

// Disconnect kills only the remote's tunnel window; the remote daemon keeps
// running. Idempotent — an absent window is success.
func Disconnect(ctx context.Context, storePath, name string) (Remote, error) {
	f, err := Load(storePath)
	if err != nil {
		return Remote{}, err
	}
	r := f.FindByName(name)
	if r == nil {
		return Remote{}, fmt.Errorf("no remote named %q", name)
	}
	if err := closeTunnel(ctx, r.Name); err != nil {
		return Remote{}, err
	}
	return *r, nil
}

// RemoveRemote disconnects and drops the entry from the store. The remote
// installation is untouched.
func RemoveRemote(ctx context.Context, storePath, name string) (Remote, error) {
	f, err := Load(storePath)
	if err != nil {
		return Remote{}, err
	}
	r := f.FindByName(name)
	if r == nil {
		return Remote{}, fmt.Errorf("no remote named %q", name)
	}
	removed := *r
	if err := closeTunnel(ctx, r.Name); err != nil {
		return Remote{}, err
	}
	next, _ := f.Remove(name)
	if err := Save(storePath, next); err != nil {
		return Remote{}, err
	}
	return removed, nil
}
