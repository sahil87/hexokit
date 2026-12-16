package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"hexokit/internal/settings"
	"hexokit/internal/tailnet"
	"hexokit/internal/termqr"

	"github.com/spf13/cobra"
	"golang.org/x/term"
)

const (
	tailscaleHTTPTimeout     = 10 * time.Second
	tailscaleStatusTimeout   = 5 * time.Second
	tailscaleDefaultTimeout  = 5 * time.Minute
	tailscaleAuthKeyMaxBytes = 64 << 10
	tailscaleBodyCap         = 1 << 20
)

// Package seams over HTTP, origin resolution, polling cadence, hostname, and
// settings so tests drive every branch without a live daemon or tailnet.
var (
	tailscaleHTTPClient     = http.DefaultClient
	tailscaleOriginFn       = resolveOrigin
	tailscalePollInterval   = 500 * time.Millisecond
	tailscaleOSHostnameFn   = os.Hostname
	tailscaleSettingsLoadFn = settings.Load
	isStderrTTYFn           = defaultIsStderrTTY
)

func defaultIsStderrTTY(w io.Writer) bool {
	f, ok := w.(*os.File)
	if !ok {
		return false
	}
	return term.IsTerminal(int(f.Fd()))
}

func writeTailscaleAuthPrompt(sink outputSink, isTTY bool, authURL string) {
	sink.Notef("Sign in to Tailscale:\n  %s\n", authURL)
	if isTTY {
		if qr, err := termqr.RenderUTF8(authURL); err == nil {
			sink.Notef("%s\n", qr)
		}
	}
	sink.Notef("Waiting for authentication and HTTPS certificate...\n")
}

func newTailscaleCmd() *cobra.Command {
	group := &cobra.Command{
		Use:   "tailscale",
		Short: "Manage HexoKit's built-in Tailscale (tsnet) HTTPS endpoint",
		Long: `Manage HexoKit's embedded Tailscale (tsnet) listener running inside the
daemon. Embedded Tailscale gives this host its own zero-privilege HTTPS URL
(https://hk-<host>.<tailnet>.ts.net) without system tailscaled or port-443
conflicts.

Subcommands:
  on      Enable built-in Tailscale and wait for login + HTTPS certificate
  off     Stop serving over Tailscale without signing out
  logout  Sign out and clear enrolled Tailscale node state
  status  Show current Tailscale state, FQDN, account, and transport details
  rename  Update this host's tailnet DNS label live

All mutating verbs communicate with the running daemon over HTTP. Start the
daemon first with 'xk daemon start'.`,
		Example: `  xk tailscale on
  xk tailscale on --hostname hk-workbox
  xk tailscale on --auth-key-file /run/secrets/ts-authkey
  xk tailscale status --json
  xk tailscale rename hk-dev
  xk tailscale off`,
	}

	group.AddCommand(
		newTailscaleOnCmd(),
		newTailscaleOffCmd(),
		newTailscaleLogoutCmd(),
		newTailscaleStatusCmd(),
		newTailscaleRenameCmd(),
	)

	// Nested subcommands wrap their own arg validators as usage-class (exit 2);
	// root.go's wrap loop covers only rootCmd's direct children.
	for _, c := range group.Commands() {
		if c.Args != nil {
			c.Args = usageArgs(c.Args)
		}
	}
	return group
}

func newTailscaleOnCmd() *cobra.Command {
	var (
		hostname     string
		authKeyFile  string
		controlURL   string
		allowMembers bool
		noWait       bool
		timeout      time.Duration
		asJSON       bool
	)
	cmd := &cobra.Command{
		Use:   "on",
		Short: "Enable built-in Tailscale and wait for HTTPS readiness",
		Long: `Enable tailscale.enabled on the running daemon, optionally applying a custom
hostname, control server URL, tailnet-member access policy, or one-shot auth
key from a file or stdin.

By default, waits until login (if required) and Let's Encrypt HTTPS certificate
provisioning succeed, streaming login URLs and progress to stderr and printing
the canonical HTTPS URL to stdout once ready. Pass --no-wait to return
immediately after enabling.

Auth keys are accepted only via --auth-key-file (or '-' for stdin), never as a
direct flag value, so secrets never appear in process listings or config.yaml.`,
		Example: `  xk tailscale on
  xk tailscale on --hostname hk-loom2 --allow-tailnet-members
  printf '%s' "$TS_AUTHKEY" | xk tailscale on --auth-key-file -
  xk tailscale on --no-wait --json`,
		Args:         cobra.NoArgs,
		SilenceUsage: true,
		RunE: func(cmd *cobra.Command, _ []string) error {
			opts := tailscaleOnOptions{
				hostname:        hostname,
				hostnameSet:     cmd.Flags().Changed("hostname"),
				authKeyFile:     authKeyFile,
				authKeyFileSet:  cmd.Flags().Changed("auth-key-file"),
				controlURL:      controlURL,
				controlURLSet:   cmd.Flags().Changed("control-url"),
				allowMembers:    allowMembers,
				allowMembersSet: cmd.Flags().Changed("allow-tailnet-members"),
				noWait:          noWait,
				timeout:         timeout,
				asJSON:          asJSON,
			}
			return runTailscaleOn(cmd, opts)
		},
	}
	cmd.Flags().StringVar(&hostname, "hostname", "", "Custom Tailscale DNS label (default: derived hk-hostname)")
	cmd.Flags().StringVar(&authKeyFile, "auth-key-file", "", "Path to file containing a Tailscale auth key, or - to read stdin")
	cmd.Flags().StringVar(&controlURL, "control-url", "", "Custom Tailscale/Headscale control server URL")
	cmd.Flags().BoolVar(&allowMembers, "allow-tailnet-members", false, "Allow any member of your tailnet (default: owner only)")
	cmd.Flags().BoolVar(&noWait, "no-wait", false, "Enable Tailscale and return without waiting for login or HTTPS certificate")
	cmd.Flags().DurationVar(&timeout, "timeout", tailscaleDefaultTimeout, "Maximum time to wait for login and HTTPS certificate")
	cmd.Flags().BoolVar(&asJSON, "json", false, "Emit machine-readable status in the JSON result envelope")
	return cmd
}

func newTailscaleOffCmd() *cobra.Command {
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "off",
		Short: "Stop serving over built-in Tailscale without signing out",
		Long: `Disable tailscale.enabled on the running daemon, stopping the embedded tsnet
HTTPS listener while keeping enrolled node keys under the state home so a
later 'xk tailscale on' resumes without re-authenticating. Idempotent when
already off.`,
		Example: `  xk tailscale off
  xk tailscale off --json`,
		Args:         cobra.NoArgs,
		SilenceUsage: true,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runTailscaleOff(cmd, asJSON)
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "Emit machine-readable status in the JSON result envelope")
	return cmd
}

func newTailscaleLogoutCmd() *cobra.Command {
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "logout",
		Short: "Sign out and clear enrolled Tailscale node state",
		Long: `Sign out the embedded tsnet node from the tailnet, stop the listener, clear
enrolled node keys under the state home, and persist tailscale.enabled: false.
Non-interactive by default.`,
		Example: `  xk tailscale logout
  xk tailscale logout --json`,
		Args:         cobra.NoArgs,
		SilenceUsage: true,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runTailscaleLogout(cmd, asJSON)
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "Emit machine-readable status in the JSON result envelope")
	return cmd
}

func newTailscaleStatusCmd() *cobra.Command {
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "status",
		Short: "Show current embedded Tailscale state and transport details",
		Long: `Query the running daemon for embedded Tailscale state, assigned FQDN, HTTPS
URL, account, access policy, and any coexisting host tailscale serve endpoint.
When the daemon is not running, degrades cleanly to local configuration state
with an actionable start hint.`,
		Example: `  xk tailscale status
  xk tailscale status --json`,
		Args:         cobra.NoArgs,
		SilenceUsage: true,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runTailscaleStatus(cmd, asJSON)
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "Emit machine-readable status in the JSON result envelope")
	return cmd
}

func newTailscaleRenameCmd() *cobra.Command {
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "rename <name>",
		Short: "Update this host's tailnet DNS label live",
		Long: `Validate and apply a new RFC 1123 DNS label for this host's embedded Tailscale
node. Persists tailscale.hostname and updates the live tsnet node when already
signed in.`,
		Example: `  xk tailscale rename hk-workbox
  xk tailscale rename hk-workbox --json`,
		Args:         cobra.ExactArgs(1),
		SilenceUsage: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runTailscaleRename(cmd, args[0], asJSON)
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "Emit machine-readable status in the JSON result envelope")
	return cmd
}

type tailscaleOnOptions struct {
	hostname        string
	hostnameSet     bool
	authKeyFile     string
	authKeyFileSet  bool
	controlURL      string
	controlURLSet   bool
	allowMembers    bool
	allowMembersSet bool
	noWait          bool
	timeout         time.Duration
	asJSON          bool
}

func runTailscaleOn(cmd *cobra.Command, opts tailscaleOnOptions) error {
	if err := validateTailscaleOnOptions(&opts); err != nil {
		return err
	}

	var authKey string
	if opts.authKeyFileSet {
		var err error
		authKey, err = readTailscaleAuthKey(opts.authKeyFile, cmd.InOrStdin())
		if err != nil {
			return err
		}
	}

	ctx := cmdContext(cmd)
	origin := tailscaleOriginFn(ctx)

	patch := map[string]any{"tailscale.enabled": true}
	if opts.hostnameSet {
		patch["tailscale.hostname"] = opts.hostname
	}
	if opts.controlURLSet {
		patch["tailscale.control_url"] = opts.controlURL
	}
	if opts.allowMembersSet {
		patch["tailscale.allow_tailnet_members"] = opts.allowMembers
	}

	if err := tailscalePostJSON(ctx, origin, "/api/settings", patch, nil); err != nil {
		return err
	}

	if authKey != "" {
		if err := tailscalePostJSON(ctx, origin, "/api/tailscale/login", map[string]string{"authKey": authKey}, nil); err != nil {
			return err
		}
	}

	sink := newSink(cmd)
	if opts.noWait {
		st, err := tailscaleFetchStatus(ctx, origin)
		if err != nil {
			return err
		}
		if opts.asJSON {
			return sink.Envelope(st, nil)
		}
		writeTailscaleStatus(sink.data, st)
		return nil
	}

	return waitForTailscaleReady(ctx, origin, opts.timeout, opts.asJSON, sink)
}

func validateTailscaleOnOptions(opts *tailscaleOnOptions) error {
	if opts.hostnameSet {
		opts.hostname = strings.TrimSpace(opts.hostname)
		if msg := tailnet.ValidateHostname(opts.hostname); msg != "" {
			return usageError(fmt.Errorf("invalid --hostname: %s", msg))
		}
	}
	if opts.controlURLSet {
		opts.controlURL = strings.TrimSpace(opts.controlURL)
		if msg := tailnet.ValidateControlURL(opts.controlURL); msg != "" {
			return usageError(fmt.Errorf("invalid --control-url: %s", msg))
		}
	}
	if opts.timeout <= 0 {
		return usageError(errors.New("--timeout must be positive"))
	}
	if opts.authKeyFileSet && strings.TrimSpace(opts.authKeyFile) == "" {
		return usageError(errors.New("--auth-key-file must not be empty"))
	}
	return nil
}

func readTailscaleAuthKey(path string, stdin io.Reader) (string, error) {
	var raw []byte
	var err error
	if path == "-" {
		raw, err = io.ReadAll(io.LimitReader(stdin, tailscaleAuthKeyMaxBytes+1))
		if err != nil {
			return "", fmt.Errorf("read auth key from stdin: %w", err)
		}
		if len(raw) > tailscaleAuthKeyMaxBytes {
			return "", usageError(errors.New("auth key from stdin exceeds 64 KiB limit"))
		}
	} else {
		f, openErr := os.Open(path)
		if openErr != nil {
			return "", fmt.Errorf("read auth key file %q: %w", path, openErr)
		}
		defer f.Close()
		raw, err = io.ReadAll(io.LimitReader(f, tailscaleAuthKeyMaxBytes+1))
		if err != nil {
			return "", fmt.Errorf("read auth key file %q: %w", path, err)
		}
		if len(raw) > tailscaleAuthKeyMaxBytes {
			return "", usageError(fmt.Errorf("auth key file %q exceeds 64 KiB limit", path))
		}
	}
	key := strings.TrimSpace(string(raw))
	if key == "" {
		return "", usageError(errors.New("auth key is empty"))
	}
	return key, nil
}

func waitForTailscaleReady(ctx context.Context, origin string, timeout time.Duration, asJSON bool, sink outputSink) error {
	st, err := pollTailscaleReady(ctx, origin, timeout, sink)
	if err != nil {
		if asJSON && st.State != "" {
			return sink.Envelope(st, err)
		}
		return err
	}
	if asJSON {
		return sink.Envelope(st, nil)
	}
	sink.Dataf("%s\n", st.URL)
	return nil
}

type tailscaleProgressReporter struct {
	sink        outputSink
	isTTY       bool
	lastState   tailnet.State
	lastAuthURL string
	lastLockCmd string
}

func newTailscaleProgressReporter(sink outputSink) *tailscaleProgressReporter {
	return &tailscaleProgressReporter{
		sink:  sink,
		isTTY: sink.chatter != io.Discard && isStderrTTYFn(sink.chatter),
	}
}

func (r *tailscaleProgressReporter) Report(st tailnet.Status) {
	//exhaustive:enforce
	switch st.State {
	case tailnet.StateOff:
		// Callers handle StateOff termination directly when disabled.
	case tailnet.StateStarting:
		if r.lastState != tailnet.StateStarting {
			r.sink.Notef("Starting embedded Tailscale...\n")
		}
	case tailnet.StateNeedsLogin:
		if st.AuthURL != "" && st.AuthURL != r.lastAuthURL {
			writeTailscaleAuthPrompt(r.sink, r.isTTY, st.AuthURL)
			r.lastAuthURL = st.AuthURL
		} else if r.lastState != tailnet.StateNeedsLogin && st.AuthURL == "" {
			r.sink.Notef("Waiting for Tailscale login URL...\n")
		}
	case tailnet.StateNeedsApproval:
		if r.lastState != tailnet.StateNeedsApproval {
			if st.DocsURL != "" {
				r.sink.Notef("Waiting for Tailscale admin machine approval: %s\n", st.DocsURL)
			} else {
				r.sink.Notef("Waiting for Tailscale admin machine approval...\n")
			}
		}
	case tailnet.StateTailnetLock:
		if st.LockCommand != r.lastLockCmd || r.lastState != tailnet.StateTailnetLock {
			if st.LockCommand != "" {
				r.sink.Notef("Tailnet Lock signing required:\n  %s\nWaiting for node signature...\n", st.LockCommand)
			} else {
				r.sink.Notef("Waiting for Tailnet Lock signing...\n")
			}
			r.lastLockCmd = st.LockCommand
		}
	case tailnet.StateWaitingCert:
		if r.lastState != tailnet.StateWaitingCert {
			r.sink.Notef("Waiting for HTTPS certificate...\n")
		}
	case tailnet.StateReady:
		if st.HostnameSuffixed {
			r.sink.Notef("Note: desired hostname %q was taken; assigned %q.\n", st.DesiredHostname, st.AssignedHostname)
		}
	case tailnet.StateError:
		// Callers surface StateError via their returned error.
	}
	r.lastState = st.State
}

// pollTailscaleReady polls GET /api/tailscale/status until StateReady,
// streaming deduplicated progress, login URLs, Tailnet Lock, and cert status
// notes to sink.Notef.
func pollTailscaleReady(ctx context.Context, origin string, timeout time.Duration, sink outputSink) (tailnet.Status, error) {
	waitCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	reporter := newTailscaleProgressReporter(sink)
	var lastStatus *tailnet.Status

	for {
		st, err := tailscaleFetchStatus(waitCtx, origin)
		if err != nil {
			if errors.Is(waitCtx.Err(), context.DeadlineExceeded) {
				return derefStatus(lastStatus), tailscaleTimeoutError(lastStatus, timeout)
			}
			return derefStatus(lastStatus), err
		}
		stCopy := st
		lastStatus = &stCopy

		if st.State == tailnet.StateOff && !st.Enabled {
			return st, errors.New("tailscale was disabled while waiting for readiness")
		}
		reporter.Report(st)
		if st.State == tailnet.StateReady {
			return st, nil
		}
		if st.State == tailnet.StateError {
			return st, formatTailscaleStatusError(st)
		}

		timer := time.NewTimer(tailscalePollInterval)
		select {
		case <-waitCtx.Done():
			timer.Stop()
			if errors.Is(waitCtx.Err(), context.DeadlineExceeded) {
				return derefStatus(lastStatus), tailscaleTimeoutError(lastStatus, timeout)
			}
			return derefStatus(lastStatus), waitCtx.Err()
		case <-timer.C:
		}
	}
}

func derefStatus(st *tailnet.Status) tailnet.Status {
	if st == nil {
		return tailnet.Status{}
	}
	return *st
}

func formatTailscaleStatusError(st tailnet.Status) error {
	msg := st.Error
	if msg == "" {
		msg = "embedded Tailscale entered error state"
	}
	var parts []string
	parts = append(parts, msg)
	if st.Hint != "" {
		parts = append(parts, st.Hint)
	}
	if st.DocsURL != "" {
		parts = append(parts, st.DocsURL)
	}
	return errors.New(strings.Join(parts, " — "))
}

func tailscaleTimeoutError(last *tailnet.Status, timeout time.Duration) error {
	switch {
	case last == nil:
		return fmt.Errorf("timed out after %s waiting for Tailscale status", timeout)
	case last.AuthURL != "":
		return fmt.Errorf("timed out after %s waiting for Tailscale login (%s)", timeout, last.AuthURL)
	case last.LockCommand != "":
		return fmt.Errorf("timed out after %s waiting for Tailnet Lock signing (%s)", timeout, last.LockCommand)
	default:
		return fmt.Errorf("timed out after %s waiting for Tailscale readiness (last state: %s)", timeout, last.State)
	}
}

func runTailscaleOff(cmd *cobra.Command, asJSON bool) error {
	ctx := cmdContext(cmd)
	origin := tailscaleOriginFn(ctx)

	if err := tailscalePostJSON(ctx, origin, "/api/settings", map[string]any{"tailscale.enabled": false}, nil); err != nil {
		return err
	}
	st, err := tailscaleFetchStatus(ctx, origin)
	if err != nil {
		return err
	}
	sink := newSink(cmd)
	if asJSON {
		return sink.Envelope(st, nil)
	}
	sink.Dataf("Tailscale is off (enrollment preserved; run 'xk tailscale on' to resume).\n")
	return nil
}

func runTailscaleLogout(cmd *cobra.Command, asJSON bool) error {
	ctx := cmdContext(cmd)
	origin := tailscaleOriginFn(ctx)

	var st tailnet.Status
	if err := tailscalePostJSON(ctx, origin, "/api/tailscale/logout", map[string]any{}, &st); err != nil {
		return err
	}
	sink := newSink(cmd)
	if asJSON {
		return sink.Envelope(st, nil)
	}
	sink.Dataf("Signed out of Tailscale and cleared enrolled node state.\n")
	return nil
}

func runTailscaleStatus(cmd *cobra.Command, asJSON bool) error {
	ctx := cmdContext(cmd)
	origin := tailscaleOriginFn(ctx)

	st, err := tailscaleFetchStatus(ctx, origin)
	if err != nil {
		st = offlineTailscaleStatus()
	}

	sink := newSink(cmd)
	if asJSON {
		return sink.Envelope(st, nil)
	}
	writeTailscaleStatus(sink.data, st)
	return nil
}

func offlineTailscaleStatus() tailnet.Status {
	cur := tailscaleSettingsLoadFn()
	desired := cur.TailscaleHostname
	if desired == "" {
		host, _ := tailscaleOSHostnameFn()
		desired = tailnet.DefaultHostnameFrom(cur.InstanceName, host)
	}
	return tailnet.Status{
		State:               tailnet.StateOff,
		Enabled:             cur.TailscaleEnabled,
		DesiredHostname:     desired,
		AllowTailnetMembers: cur.TailscaleAllowTailnetMembers,
		Hint:                "daemon not running — start it with 'xk daemon start'",
	}
}

func runTailscaleRename(cmd *cobra.Command, rawName string, asJSON bool) error {
	name := strings.TrimSpace(rawName)
	if msg := tailnet.ValidateHostname(name); msg != "" {
		return usageError(fmt.Errorf("invalid hostname: %s", msg))
	}

	ctx := cmdContext(cmd)
	origin := tailscaleOriginFn(ctx)

	var st tailnet.Status
	if err := tailscalePostJSON(ctx, origin, "/api/tailscale/rename", map[string]string{"hostname": name}, &st); err != nil {
		return err
	}
	sink := newSink(cmd)
	if asJSON {
		return sink.Envelope(st, nil)
	}
	if st.HostnameSuffixed {
		sink.Dataf("Renamed Tailscale hostname to %s (assigned %s; %s was taken).\n", st.DesiredHostname, st.AssignedHostname, st.DesiredHostname)
		return nil
	}
	if st.URL != "" {
		sink.Dataf("Renamed Tailscale hostname to %s (%s).\n", name, st.URL)
		return nil
	}
	sink.Dataf("Renamed Tailscale hostname to %s.\n", name)
	return nil
}

func writeTailscaleStatus(w io.Writer, st tailnet.Status) {
	fmt.Fprintf(w, "State:       %s\n", st.State)
	if st.Enabled {
		fmt.Fprintf(w, "Enabled:     true\n")
	} else {
		fmt.Fprintf(w, "Enabled:     false\n")
	}
	if st.URL != "" {
		fmt.Fprintf(w, "URL:         %s\n", st.URL)
	}
	if st.CanonicalURL != "" && st.CanonicalURL != st.URL {
		fmt.Fprintf(w, "Canonical:   %s\n", st.CanonicalURL)
	}
	if st.AssignedHostname != "" {
		if st.HostnameSuffixed && st.DesiredHostname != "" {
			fmt.Fprintf(w, "Hostname:    %s (desired %s — suffixed)\n", st.AssignedHostname, st.DesiredHostname)
		} else {
			fmt.Fprintf(w, "Hostname:    %s\n", st.AssignedHostname)
		}
	} else if st.DesiredHostname != "" {
		fmt.Fprintf(w, "Hostname:    %s\n", st.DesiredHostname)
	}
	if st.FQDN != "" {
		fmt.Fprintf(w, "FQDN:        %s\n", st.FQDN)
	}
	if st.Account != "" {
		fmt.Fprintf(w, "Account:     %s\n", st.Account)
	}
	if st.Tailnet != "" {
		fmt.Fprintf(w, "Tailnet:     %s\n", st.Tailnet)
	}
	access := "owner only"
	if st.Tagged {
		access = "tailnet members (tagged node)"
	} else if st.AllowTailnetMembers {
		access = "tailnet members"
	}
	fmt.Fprintf(w, "Access:      %s\n", access)
	if st.HostTailscaleServeURL != "" {
		fmt.Fprintf(w, "Host serve:  %s\n", st.HostTailscaleServeURL)
	}
	if st.AuthURL != "" {
		fmt.Fprintf(w, "Auth URL:    %s\n", st.AuthURL)
	}
	if st.LockCommand != "" {
		fmt.Fprintf(w, "Lock sign:   %s\n", st.LockCommand)
	}
	if st.Error != "" {
		fmt.Fprintf(w, "Error:       %s\n", st.Error)
	}
	if st.Hint != "" {
		fmt.Fprintf(w, "Hint:        %s\n", st.Hint)
	}
	if st.DocsURL != "" {
		fmt.Fprintf(w, "Docs:        %s\n", st.DocsURL)
	}
}

func cmdContext(cmd *cobra.Command) context.Context {
	if cmd != nil && cmd.Context() != nil {
		return cmd.Context()
	}
	return context.Background()
}

func tailscaleFetchStatus(ctx context.Context, origin string) (tailnet.Status, error) {
	reqCtx, cancel := context.WithTimeout(ctx, tailscaleStatusTimeout)
	defer cancel()
	var st tailnet.Status
	if err := tailscaleDoJSON(reqCtx, http.MethodGet, origin, "/api/tailscale/status", nil, &st); err != nil {
		return tailnet.Status{}, err
	}
	return st, nil
}

func tailscalePostJSON(ctx context.Context, origin, path string, payload, out any) error {
	reqCtx, cancel := context.WithTimeout(ctx, tailscaleHTTPTimeout)
	defer cancel()
	return tailscaleDoJSON(reqCtx, http.MethodPost, origin, path, payload, out)
}

func tailscaleDoJSON(ctx context.Context, method, origin, path string, payload, out any) error {
	var bodyReader io.Reader
	if payload != nil {
		b, err := json.Marshal(payload)
		if err != nil {
			return fmt.Errorf("encode request: %w", err)
		}
		bodyReader = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, origin+path, bodyReader)
	if err != nil {
		return err
	}
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := tailscaleHTTPClient.Do(req)
	if err != nil {
		return fmt.Errorf("hexokit daemon unreachable at %s — start it with 'xk daemon start'", origin)
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(io.LimitReader(resp.Body, tailscaleBodyCap))
	if err != nil {
		return fmt.Errorf("read response from %s: %w", path, err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		var errDoc struct {
			Error string `json:"error"`
		}
		if json.Unmarshal(raw, &errDoc) == nil && errDoc.Error != "" {
			return errors.New(errDoc.Error)
		}
		return fmt.Errorf("%s %s returned %d", method, path, resp.StatusCode)
	}
	if out != nil && len(raw) > 0 {
		if err := json.Unmarshal(raw, out); err != nil {
			return fmt.Errorf("decode response from %s: %w", path, err)
		}
	}
	return nil
}
