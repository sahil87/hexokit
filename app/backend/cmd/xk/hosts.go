package main

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"strings"
	"text/tabwriter"
	"time"

	"hexokit/internal/hosts"
	"hexokit/internal/validate"

	"github.com/spf13/cobra"
)

// Package-level seams keep hosts CLI unit tests isolated from ~/.config and
// the real network.
var (
	hostsPathFn            = hosts.DefaultPath
	hostsHTTPClientFn      = func() *http.Client { return nil }
	selfHealthFn           = defaultSelfHealth
	hostsBootstrapFn       = hosts.Bootstrap
	hostsLinkDaemonStartFn = defaultHostsLinkDaemonStart
)

const (
	hostsLinkDaemonStartTimeout = 60 * time.Second
	hostsLinkDaemonReadyWait    = 10 * time.Second
	hostsLinkClientTimeout      = 25 * time.Second
)

func defaultHostsLinkDaemonStart(ctx context.Context, localOrigin string) error {
	selfExe, err := os.Executable()
	if err != nil {
		return fmt.Errorf("resolve executable path: %w", err)
	}
	startCtx, cancel := context.WithTimeout(ctx, hostsLinkDaemonStartTimeout)
	defer cancel()
	cmd := exec.CommandContext(startCtx, selfExe, "daemon", "start", "--if-not-running")
	out, err := cmd.CombinedOutput()
	if err != nil {
		trimmed := strings.TrimSpace(string(out))
		if trimmed != "" {
			return fmt.Errorf("start local daemon: %s (%w)", trimmed, err)
		}
		return fmt.Errorf("start local daemon: %w", err)
	}
	deadline := time.Now().Add(hostsLinkDaemonReadyWait)
	for time.Now().Before(deadline) {
		if _, ok := selfHealthFn(ctx, localOrigin); ok {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(100 * time.Millisecond):
		}
	}
	return fmt.Errorf("local daemon started, but %s/api/health is not responding yet", localOrigin)
}

func defaultSelfHealth(ctx context.Context, localOrigin string) (hosts.HealthInfo, bool) {
	shortCtx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	info, _, err := hosts.Probe(shortCtx, hostsHTTPClientFn(), localOrigin)
	if err != nil {
		return hosts.HealthInfo{}, false
	}
	return info, true
}

func selfOriginsForOrigin(localOrigin string) []string {
	origins := []string{localOrigin}
	u, err := url.Parse(localOrigin)
	if err != nil {
		return origins
	}
	host := strings.ToLower(u.Hostname())
	if host != "127.0.0.1" && host != "localhost" && host != "::1" {
		return origins
	}
	port := u.Port()
	for _, alt := range []string{"127.0.0.1", "localhost", "::1"} {
		if port != "" {
			origins = append(origins, u.Scheme+"://"+net.JoinHostPort(alt, port))
		} else if strings.Contains(alt, ":") {
			origins = append(origins, u.Scheme+"://["+alt+"]")
		} else {
			origins = append(origins, u.Scheme+"://"+alt)
		}
	}
	return origins
}

var hostsCmd = &cobra.Command{
	Use:   "hosts",
	Short: "Manage direct and tailnet HexoKit hosts (~/.config/hexokit/hosts.yaml)",
	Long: `Manage direct HTTP(S) and Tailscale peer hosts stored in
~/.config/hexokit/hosts.yaml.

The hosts store is shared across the hexokit CLI (including --host <name>),
Conductors, the web dashboard (Settings -> Remote), and the Desktop Shell,
without requiring a running local daemon.

Subcommands:
  add        Register a direct or tailnet HexoKit host URL
  bootstrap  Onboard an SSH-reachable machine onto built-in Tailscale
  link       Enable built-in Tailscale if needed and link this host to a peer
  list       Show all registered direct and tailnet hosts
  remove     Remove a host from hosts.yaml
  check      Probe hosts for reachability, version, and canonicalUrl drift`,
	Example: `  hexokit hosts add https://hk-loom2.tail1234.ts.net
  hexokit hosts bootstrap user@freshbox
  hexokit hosts link hk-loom2.tail1234.ts.net
  hexokit hosts list
  hexokit hosts check
  hexokit hosts remove loom2`,
}

var hostsAddCmd = &cobra.Command{
	Use:   "add <url>",
	Short: "Register a direct or tailnet HexoKit host URL",
	Long: `Normalize <url> to a bare HTTP(S) origin, probe GET <url>/api/health (5 s
timeout) to derive its name (instanceName or short hostname) and canonicalUrl,
refuse adding this host to itself, and save atomically to
~/.config/hexokit/hosts.yaml.

When the peer is offline, pass --name <name> to save with a warning (or
--no-probe --name <name> to skip probing altogether). Re-adding an already
registered URL is idempotent and updates canonicalUrl if newly discovered.`,
	Example: `  hexokit hosts add https://hk-loom2.tail1234.ts.net
  hexokit hosts add http://10.0.0.12:6123 --name lab --no-probe
  hexokit hosts add https://hk-loom2.tail1234.ts.net --json`,
	Args:         cobra.ExactArgs(1),
	SilenceUsage: true,
	RunE:         runHostsAdd,
}

var hostsBootstrapCmd = &cobra.Command{
	Use:   "bootstrap <ssh-target>",
	Short: "Onboard an SSH-reachable machine onto built-in Tailscale and register it",
	Long: `One-shot SSH bootstrap into built-in Tailscale: probe HexoKit on <ssh-target>
over non-interactive SSH (BatchMode=yes), install HexoKit if missing (or upgrade
when older than this rk; never downgrades), ensure the remote daemon is running,
and obtain its canonical HTTPS URL — reusing a ready 'xk whoami --json'
canonicalUrl or running 'xk tailscale on' on the remote (streaming Tailscale
login URLs and certificate progress to stderr).

Once the canonical HTTPS URL is ready, probes GET <canonicalUrl>/api/health
from this machine (best-effort; registers with a warning if currently offline),
refuses adding this host to itself, and saves atomically to
~/.config/hexokit/hosts.yaml.

Progress lines go to stderr (suppressed under --quiet); stdout prints the
canonical HTTPS URL (or the JSON envelope under --json).`,
	Example: `  hexokit hosts bootstrap user@freshbox
  hexokit hosts bootstrap user@freshbox --name buildbox
  hexokit hosts bootstrap user@freshbox --json
  url=$(hexokit hosts bootstrap user@freshbox -q)`,
	Args:         cobra.ExactArgs(1),
	SilenceUsage: true,
	RunE:         runHostsBootstrap,
}

var hostsLinkCmd = &cobra.Command{
	Use:   "link <peer>",
	Short: "Enable built-in Tailscale if needed and link this host to a peer",
	Long: `Ensure the local HexoKit daemon is running, ensure built-in Tailscale has a
canonical HTTPS URL (enabling it and streaming any Tailscale sign-in /
certificate progress to stderr if needed), and link this host with <peer>.

<peer> accepts either a bare *.ts.net hostname (defaulting to https://) or a
full http(s):// origin URL.

By default, linking is bidirectional: this host registers its canonical HTTPS
URL on <peer> and registers <peer> in this host's hosts.yaml. Pass --one-way
to register only on <peer>.

Progress lines go to stderr (suppressed under --quiet); stdout prints only this
host's canonical HTTPS URL (or the JSON envelope under --json).`,
	Example: `  hexokit hosts link hk-loom2.tail1234.ts.net
  hexokit hosts link https://hk-loom2.tail1234.ts.net
  hexokit hosts link hk-loom2.tail1234.ts.net --name buildbox
  hexokit hosts link hk-loom2.tail1234.ts.net --one-way
  hexokit hosts link hk-loom2.tail1234.ts.net --json
  url=$(hexokit hosts link hk-loom2.tail1234.ts.net -q)`,
	Args:         cobra.ExactArgs(1),
	SilenceUsage: true,
	RunE:         runHostsLink,
}

var hostsListCmd = &cobra.Command{
	Use:   "list",
	Short: "List all registered direct and tailnet hosts",
	Long:  `List every host from ~/.config/hexokit/hosts.yaml (tailnet, https, http). Read-only.`,
	Example: `  hexokit hosts list
  hexokit hosts list --json`,
	Args:         cobra.NoArgs,
	SilenceUsage: true,
	RunE:         runHostsList,
}

var hostsRemoveCmd = &cobra.Command{
	Use:   "remove <name>",
	Short: "Remove a host from ~/.config/hexokit/hosts.yaml",
	Long:  `Remove <name> from ~/.config/hexokit/hosts.yaml.`,
	Example: `  hexokit hosts remove loom2
  hexokit hosts remove loom2 --json`,
	Args:         cobra.ExactArgs(1),
	SilenceUsage: true,
	RunE:         runHostsRemove,
}

var hostsCheckCmd = &cobra.Command{
	Use:   "check [name...]",
	Short: "Probe hosts for reachability, version, and canonicalUrl drift",
	Long: `Concurrently probe registered hosts via GET <url>/api/health (5 s timeout
per host) and report reachability, running version, and any canonicalUrl drift.

When a reachable *.ts.net host reports a different reachable *.ts.net
canonicalUrl (verified via GET <canonicalUrl>/api/health), hosts.yaml is updated
in place automatically.

With no arguments, checks all entries in ~/.config/hexokit/hosts.yaml. When one
or more names are supplied, resolves each name against hosts.yaml. Exits 1 if
any checked host is unreachable.`,
	Example: `  hexokit hosts check
  hexokit hosts check loom2
  hexokit hosts check --json`,
	Args:         cobra.ArbitraryArgs,
	SilenceUsage: true,
	RunE:         runHostsCheck,
}

func init() {
	hostsAddCmd.Flags().String("name", "", "host name (default: derived from /api/health instanceName or hostname)")
	hostsAddCmd.Flags().Bool("no-probe", false, "skip probing /api/health (requires --name)")
	hostsAddCmd.Flags().Bool("json", false, "Emit the machine-readable JSON envelope")

	hostsBootstrapCmd.Flags().String("name", "", "host name (default: derived from /api/health, whoami, or SSH target)")
	hostsBootstrapCmd.Flags().Bool("json", false, "Emit the machine-readable JSON envelope")

	hostsLinkCmd.Flags().String("name", "", "name for this host on the peer (default: derived from /api/health)")
	hostsLinkCmd.Flags().Bool("one-way", false, "register only on <peer> without adding <peer> locally")
	hostsLinkCmd.Flags().Duration("timeout", tailscaleDefaultTimeout, "Maximum time to wait for Tailscale login and HTTPS certificate")
	hostsLinkCmd.Flags().Bool("json", false, "Emit the machine-readable JSON envelope")

	hostsListCmd.Flags().Bool("json", false, "Emit the machine-readable JSON envelope")
	hostsRemoveCmd.Flags().Bool("json", false, "Emit the machine-readable JSON envelope")
	hostsCheckCmd.Flags().Bool("json", false, "Emit the machine-readable JSON envelope")

	hostsCmd.AddCommand(hostsAddCmd)
	hostsCmd.AddCommand(hostsBootstrapCmd)
	hostsCmd.AddCommand(hostsLinkCmd)
	hostsCmd.AddCommand(hostsListCmd)
	hostsCmd.AddCommand(hostsRemoveCmd)
	hostsCmd.AddCommand(hostsCheckCmd)

	for _, c := range hostsCmd.Commands() {
		if c.Args != nil {
			c.Args = usageArgs(c.Args)
		}
	}
}

type hostsAddJSONResult struct {
	Name         string          `json:"name"`
	URL          string          `json:"url"`
	CanonicalURL string          `json:"canonicalUrl,omitempty"`
	Transport    hosts.Transport `json:"transport"`
	Probed       bool            `json:"probed"`
	Existing     bool            `json:"existing"`
	Warning      string          `json:"warning,omitempty"`
}

func runHostsAdd(cmd *cobra.Command, args []string) error {
	sink := newSink(cmd)
	nameFlag, _ := cmd.Flags().GetString("name")
	noProbe, _ := cmd.Flags().GetBool("no-probe")
	jsonOn, _ := cmd.Flags().GetBool("json")

	origin, err := hosts.NormalizeOrigin(args[0])
	if err != nil {
		return usageError(err)
	}
	explicitName := strings.TrimSpace(nameFlag)
	if explicitName != "" {
		if msg := hosts.ValidateName(explicitName); msg != "" {
			return usageError(fmt.Errorf("invalid --name: %s", msg))
		}
	}
	if noProbe && explicitName == "" {
		return usageError(errors.New("--no-probe requires --name <name>"))
	}

	ctx := cmd.Context()
	if ctx == nil {
		ctx = context.Background()
	}

	localOrigin := resolveOrigin(ctx)
	selfOrigins := selfOriginsForOrigin(localOrigin)
	var selfCanonical string
	if info, ok := selfHealthFn(ctx, localOrigin); ok {
		selfCanonical = info.CanonicalURL
	}

	name := explicitName
	var (
		probed          bool
		remoteCanonical string
		warning         string
	)
	if !noProbe {
		info, _, probeErr := hosts.Probe(ctx, hostsHTTPClientFn(), origin)
		if probeErr == nil {
			probed = true
			remoteCanonical = info.CanonicalURL
			if hosts.IsSelf(origin, remoteCanonical, selfCanonical, selfOrigins) {
				return fmt.Errorf("refusing to add this host (%s) to itself", origin)
			}
			if name == "" {
				derived, derr := hosts.DeriveName(info)
				if derr != nil {
					return derr
				}
				name = derived
			}
		} else {
			if name == "" {
				return fmt.Errorf("could not reach %s/api/health (%v) — pass --name <name> (or --no-probe --name <name>) to register while offline", origin, probeErr)
			}
			if hosts.IsSelf(origin, "", selfCanonical, selfOrigins) {
				return fmt.Errorf("refusing to add this host (%s) to itself", origin)
			}
			warning = fmt.Sprintf("could not reach %s/api/health (%v); saved without probing", origin, probeErr)
			sink.Notef("Warning: %s\n", warning)
		}
	} else if hosts.IsSelf(origin, "", selfCanonical, selfOrigins) {
		return fmt.Errorf("refusing to add this host (%s) to itself", origin)
	}

	path, err := hostsPathFn()
	if err != nil {
		return err
	}

	var (
		saved    hosts.Host
		existing bool
	)
	_, err = hosts.Update(path, func(f *hosts.File) (bool, error) {
		match := f.FindByURL(origin)
		if match == nil && remoteCanonical != "" {
			match = f.FindByURL(remoteCanonical)
		}
		if match != nil {
			if explicitName != "" && explicitName != match.Name {
				return false, fmt.Errorf("host %s is already registered as %q — remove it first to rename", origin, match.Name)
			}
			existing = true
			if remoteCanonical != "" && match.CanonicalURL != remoteCanonical {
				match.CanonicalURL = remoteCanonical
				saved = *match
				return true, nil
			}
			saved = *match
			return false, nil
		}
		if f.FindByName(name) != nil {
			return false, fmt.Errorf("a host named %q already exists — pick another with --name", name)
		}
		entry := hosts.Host{
			Name:         name,
			URL:          origin,
			CanonicalURL: remoteCanonical,
		}
		f.Hosts = append(f.Hosts, entry)
		saved = entry
		return true, nil
	})
	if err != nil {
		return err
	}

	if jsonOn {
		sink.JSONResult(hostsAddJSONResult{
			Name:         saved.Name,
			URL:          saved.URL,
			CanonicalURL: saved.CanonicalURL,
			Transport:    hosts.ClassifyTransport(saved.URL),
			Probed:       probed,
			Existing:     existing,
			Warning:      warning,
		})
		return nil
	}

	if existing {
		sink.Notef("Already registered.\n")
	}
	sink.Dataf("Name:      %s\n", saved.Name)
	sink.Dataf("URL:       %s\n", saved.URL)
	if saved.CanonicalURL != "" {
		sink.Dataf("Canonical: %s\n", saved.CanonicalURL)
	}
	sink.Dataf("Transport: %s\n", hosts.ClassifyTransport(saved.URL))
	return nil
}

type hostsBootstrapJSONResult struct {
	Name          string          `json:"name"`
	URL           string          `json:"url"`
	CanonicalURL  string          `json:"canonicalUrl"`
	Transport     hosts.Transport `json:"transport"`
	RemoteVersion string          `json:"remoteVersion,omitempty"`
	Installed     bool            `json:"installed"`
	Updated       bool            `json:"updated"`
	Probed        bool            `json:"probed"`
	Existing      bool            `json:"existing"`
	Warning       string          `json:"warning,omitempty"`
}

func runHostsBootstrap(cmd *cobra.Command, args []string) error {
	sink := newSink(cmd)
	nameFlag, _ := cmd.Flags().GetString("name")
	jsonOn, _ := cmd.Flags().GetBool("json")

	target := strings.TrimSpace(args[0])
	if msg := validate.ValidateRemoteTarget(target); msg != "" {
		uErr := usageError(fmt.Errorf("invalid SSH target: %s", msg))
		if jsonOn {
			return sink.Envelope(nil, uErr)
		}
		return uErr
	}
	explicitName := strings.TrimSpace(nameFlag)
	if explicitName != "" {
		if msg := hosts.ValidateName(explicitName); msg != "" {
			uErr := usageError(fmt.Errorf("invalid --name: %s", msg))
			if jsonOn {
				return sink.Envelope(nil, uErr)
			}
			return uErr
		}
	}

	path, err := hostsPathFn()
	if err != nil {
		if jsonOn {
			return sink.Envelope(nil, err)
		}
		return err
	}

	ctx := cmdContext(cmd)
	localOrigin := resolveOrigin(ctx)
	selfOrigins := selfOriginsForOrigin(localOrigin)
	var selfCanonical string
	if info, ok := selfHealthFn(ctx, localOrigin); ok {
		selfCanonical = info.CanonicalURL
	}

	res, err := hostsBootstrapFn(ctx, target, displayVersion(), hosts.BootstrapOptions{
		Name:             explicitName,
		HostsPath:        path,
		HTTPClient:       hostsHTTPClientFn(),
		SelfCanonicalURL: selfCanonical,
		SelfOrigins:      selfOrigins,
	}, func(format string, a ...any) {
		sink.Notef(format+"\n", a...)
	})
	if err != nil {
		if jsonOn {
			sink.JSONError(envelopeError{Code: envelopeCodeOperational, Message: err.Error()})
			return err
		}
		return err
	}

	if res.Installed {
		sink.Notef("installed HexoKit v%s on %s\n", res.RemoteVersion, res.Name)
	}
	if res.Updated {
		sink.Notef("updated HexoKit on %s to v%s\n", res.Name, res.RemoteVersion)
	}

	if jsonOn {
		sink.JSONResult(hostsBootstrapJSONResult{
			Name:          res.Name,
			URL:           res.URL,
			CanonicalURL:  res.CanonicalURL,
			Transport:     res.Transport,
			RemoteVersion: res.RemoteVersion,
			Installed:     res.Installed,
			Updated:       res.Updated,
			Probed:        res.Probed,
			Existing:      res.Existing,
			Warning:       res.Warning,
		})
		return nil
	}

	sink.Dataf("%s\n", res.URL)
	return nil
}

type hostsListJSONEntry struct {
	Name         string          `json:"name"`
	URL          string          `json:"url"`
	CanonicalURL string          `json:"canonicalUrl,omitempty"`
	Transport    hosts.Transport `json:"transport"`
}

func runHostsList(cmd *cobra.Command, _ []string) error {
	sink := newSink(cmd)
	jsonOn, _ := cmd.Flags().GetBool("json")

	hPath, err := hostsPathFn()
	if err != nil {
		return err
	}
	hf, err := hosts.Load(hPath)
	if err != nil {
		return err
	}

	entries := make([]hostsListJSONEntry, 0, len(hf.Hosts))
	for _, h := range hf.Hosts {
		entries = append(entries, hostsListJSONEntry{
			Name:         h.Name,
			URL:          h.URL,
			CanonicalURL: h.CanonicalURL,
			Transport:    hosts.ClassifyTransport(h.URL),
		})
	}

	if jsonOn {
		sink.JSONResult(map[string]any{"hosts": entries})
		return nil
	}

	if len(entries) == 0 {
		sink.Dataf("No hosts registered. Add one: hexokit hosts add <url>\n")
		return nil
	}

	w := tabwriter.NewWriter(sink.data, 2, 8, 2, ' ', 0)
	fmt.Fprintln(w, "NAME\tTRANSPORT\tURL\tCANONICAL")
	for _, e := range entries {
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\n", e.Name, e.Transport, e.URL, optionalColumn(e.CanonicalURL))
	}
	return w.Flush()
}

func runHostsRemove(cmd *cobra.Command, args []string) error {
	sink := newSink(cmd)
	jsonOn, _ := cmd.Flags().GetBool("json")

	name := args[0]
	if msg := hosts.ValidateName(name); msg != "" {
		return usageError(errors.New(msg))
	}

	hPath, err := hostsPathFn()
	if err != nil {
		return err
	}

	var removedHost hosts.Host
	removed := false
	_, err = hosts.Update(hPath, func(f *hosts.File) (bool, error) {
		if existing := f.FindByName(name); existing != nil {
			removedHost = *existing
		}
		next, ok := f.Remove(name)
		if !ok {
			return false, nil
		}
		*f = next
		removed = true
		return true, nil
	})
	if err != nil {
		return err
	}

	if !removed {
		msg := fmt.Sprintf("unknown host %q", name)
		hint := "xk hosts list"
		if jsonOn {
			sink.JSONError(envelopeError{Code: envelopeCodeOperational, Message: msg, Hint: hint})
			return errors.New(msg)
		}
		return fmt.Errorf("%s\nHint: %s", msg, hint)
	}

	if jsonOn {
		sink.JSONResult(map[string]any{
			"name":    removedHost.Name,
			"url":     removedHost.URL,
			"removed": true,
		})
		return nil
	}
	sink.Dataf("Removed host %s (%s)\n", removedHost.Name, removedHost.URL)
	return nil
}

func runHostsCheck(cmd *cobra.Command, args []string) error {
	sink := newSink(cmd)
	jsonOn, _ := cmd.Flags().GetBool("json")

	hPath, err := hostsPathFn()
	if err != nil {
		return err
	}
	hf, err := hosts.Load(hPath)
	if err != nil {
		return err
	}

	var targets []hosts.CheckTarget
	if len(args) == 0 {
		targets = make([]hosts.CheckTarget, 0, len(hf.Hosts))
		for _, h := range hf.Hosts {
			targets = append(targets, hosts.CheckTarget{
				Name:         h.Name,
				URL:          h.URL,
				CanonicalURL: h.CanonicalURL,
				Transport:    hosts.ClassifyTransport(h.URL),
			})
		}
	} else {
		targets = make([]hosts.CheckTarget, 0, len(args))
		for _, name := range args {
			if h := hf.FindByName(name); h != nil {
				targets = append(targets, hosts.CheckTarget{
					Name:         h.Name,
					URL:          h.URL,
					CanonicalURL: h.CanonicalURL,
					Transport:    hosts.ClassifyTransport(h.URL),
				})
				continue
			}
			return usageError(fmt.Errorf("unknown host %q", name))
		}
	}

	ctx := cmd.Context()
	if ctx == nil {
		ctx = context.Background()
	}
	results := hosts.CheckAndAutoSwitch(ctx, hostsHTTPClientFn(), hPath, targets, hosts.DefaultCheckConcurrency)

	reachable := 0
	unreachable := 0
	for _, res := range results {
		if res.Reachable {
			reachable++
		} else {
			unreachable++
		}
	}

	var verdictErr error
	if unreachable > 0 {
		verdictErr = fmt.Errorf("%d of %d host(s) unreachable", unreachable, len(results))
	}

	if jsonOn {
		payload := map[string]any{
			"results":     results,
			"reachable":   reachable,
			"unreachable": unreachable,
		}
		return sink.Envelope(payload, verdictErr)
	}

	if len(results) == 0 {
		sink.Dataf("No hosts registered. Add one: hexokit hosts add <url>\n")
		return nil
	}

	w := tabwriter.NewWriter(sink.data, 2, 8, 2, ' ', 0)
	fmt.Fprintln(w, "NAME\tTRANSPORT\tSTATUS\tVERSION\tDRIFT\tURL")
	for _, res := range results {
		status := "reachable"
		if !res.Reachable {
			status = "unreachable"
		}
		drift := "-"
		if res.AutoSwitched {
			drift = "updated"
		} else if res.Drift {
			drift = "yes -> " + res.CanonicalURL
		}
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\t%s\n",
			res.Name, res.Transport, status, optionalColumn(res.Version), drift, res.URL)
	}
	if err := w.Flush(); err != nil {
		return err
	}

	for _, res := range results {
		if res.AutoSwitched {
			sink.Notef("%s: updated url -> %s (was %s)\n", res.Name, res.URL, res.PreviousURL)
			continue
		}
		if res.Reachable {
			continue
		}
		sink.Notef("%s: %s\n", res.Name, res.Error)
	}

	return verdictErr
}

type hostsLinkJSONResult struct {
	SelfURL         string `json:"selfUrl"`
	SelfName        string `json:"selfName"`
	PeerURL         string `json:"peerUrl"`
	PeerName        string `json:"peerName,omitempty"`
	Mutual          bool   `json:"mutual"`
	ExistingOnPeer  bool   `json:"existingOnPeer"`
	ExistingLocally bool   `json:"existingLocally"`
	Warning         string `json:"warning,omitempty"`
}

func failHostsLink(sink outputSink, jsonOn bool, err error) error {
	if jsonOn {
		return sink.Envelope(nil, err)
	}
	return err
}

func runHostsLink(cmd *cobra.Command, args []string) error {
	sink := newSink(cmd)
	nameFlag, _ := cmd.Flags().GetString("name")
	oneWay, _ := cmd.Flags().GetBool("one-way")
	timeout, _ := cmd.Flags().GetDuration("timeout")
	jsonOn, _ := cmd.Flags().GetBool("json")

	peerOrigin, err := hosts.NormalizePeerOrigin(args[0])
	if err != nil {
		return failHostsLink(sink, jsonOn, usageError(err))
	}
	explicitName := strings.TrimSpace(nameFlag)
	if explicitName != "" {
		if msg := hosts.ValidateName(explicitName); msg != "" {
			return failHostsLink(sink, jsonOn, usageError(fmt.Errorf("invalid --name: %s", msg)))
		}
	}
	if timeout <= 0 {
		return failHostsLink(sink, jsonOn, usageError(errors.New("--timeout must be positive")))
	}

	ctx := cmdContext(cmd)
	localOrigin := tailscaleOriginFn(ctx)

	if _, ok := selfHealthFn(ctx, localOrigin); !ok {
		sink.Notef("Starting local HexoKit daemon...\n")
		if err := hostsLinkDaemonStartFn(ctx, localOrigin); err != nil {
			return failHostsLink(sink, jsonOn, err)
		}
	}

	st, err := tailscaleFetchStatus(ctx, localOrigin)
	if err != nil {
		return failHostsLink(sink, jsonOn, err)
	}
	if strings.TrimSpace(st.CanonicalURL) == "" {
		if !st.Enabled {
			sink.Notef("Enabling built-in Tailscale on this host...\n")
			if err := tailscalePostJSON(ctx, localOrigin, "/api/settings", map[string]any{"tailscale.enabled": true}, nil); err != nil {
				return failHostsLink(sink, jsonOn, err)
			}
		}
		if _, err := pollTailscaleReady(ctx, localOrigin, timeout, sink); err != nil {
			return failHostsLink(sink, jsonOn, err)
		}
	}

	linkCtx, cancel := context.WithTimeout(ctx, hostsLinkClientTimeout)
	defer cancel()

	var res hostsLinkJSONResult
	reqBody := struct {
		PeerURL string `json:"peerUrl"`
		Name    string `json:"name,omitempty"`
		OneWay  bool   `json:"oneWay,omitempty"`
	}{
		PeerURL: peerOrigin,
		Name:    explicitName,
		OneWay:  oneWay,
	}
	if err := tailscaleDoJSON(linkCtx, http.MethodPost, localOrigin, "/api/hosts/link", reqBody, &res); err != nil {
		return failHostsLink(sink, jsonOn, err)
	}

	if res.Warning != "" {
		sink.Notef("Warning: %s\n", res.Warning)
	}
	if res.Mutual {
		sink.Notef("Linked %s (%s) <-> %s (%s)\n", res.SelfURL, res.SelfName, res.PeerURL, res.PeerName)
	} else {
		sink.Notef("Linked %s (%s) -> %s\n", res.SelfURL, res.SelfName, res.PeerURL)
	}

	if jsonOn {
		return sink.Envelope(res, nil)
	}
	sink.Dataf("%s\n", res.SelfURL)
	return nil
}
