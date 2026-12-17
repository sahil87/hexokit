package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"time"

	"hexokit/internal/mcp"
	"hexokit/internal/settings"
	"hexokit/internal/tailnet"

	"github.com/spf13/cobra"
)

// whoamiTransport is the closed set of transport kinds reported by `xk whoami`.
type whoamiTransport string

const (
	transportTSNet          whoamiTransport = "tsnet"
	transportTailscaleServe whoamiTransport = "tailscale-serve"
	transportLocalOnly      whoamiTransport = "local-only"
)

var validWhoamiTransports = map[whoamiTransport]bool{
	transportTSNet:          true,
	transportTailscaleServe: true,
	transportLocalOnly:      true,
}

func parseWhoamiTransport(s string) (whoamiTransport, error) {
	t := whoamiTransport(s)
	if !validWhoamiTransports[t] {
		return "", fmt.Errorf("invalid whoami transport %q", s)
	}
	return t, nil
}

// UnmarshalText enforces the closed transport set during JSON decoding.
func (t *whoamiTransport) UnmarshalText(text []byte) error {
	parsed, err := parseWhoamiTransport(string(text))
	if err != nil {
		return err
	}
	*t = parsed
	return nil
}

// whoamiInfo is the JSON result payload emitted by `xk whoami --json` inside
// the standard {"ok":true,"result":...} envelope.
type whoamiInfo struct {
	CanonicalURL  string          `json:"canonicalUrl,omitempty"`
	MCPURL        string          `json:"mcpUrl,omitempty"`
	Name          string          `json:"name"`
	Hostname      string          `json:"hostname"`
	LocalURL      string          `json:"localUrl"`
	Transport     whoamiTransport `json:"transport"`
	DaemonRunning bool            `json:"daemonRunning"`
}

const (
	whoamiHTTPTimeout = 3 * time.Second
	whoamiBodyCap     = 1 << 20
)

// Package seams over HTTP, origin resolution, hostname, and settings so tests
// drive every transport and offline case without a live daemon.
var (
	whoamiHTTPClient     = http.DefaultClient
	whoamiOriginFn       = resolveOrigin
	whoamiOSHostnameFn   = os.Hostname
	whoamiSettingsLoadFn = settings.Load
)

func newWhoamiCmd() *cobra.Command {
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "whoami",
		Short: "Print this host's canonical HTTPS URL, MCP endpoint, name, and transport",
		Long: `Print this host's canonical HTTPS URL (ready to copy/paste into another
host's Settings → Remote or 'xk hosts add'), its MCP endpoint (<canonical>/mcp),
display name, and transport (tsnet | tailscale-serve | local-only).

Data-vs-chatter split: stdout carries only the bare canonical URL when one is
available (and is empty when local-only); labeled metadata (MCP, Name,
Transport) prints to stderr and drops under --quiet / -q, so scripts can run:

  url=$(xk whoami -q)

Unlike 'xk whoami', 'xk url' stays strictly bind-derived (local address) for
local daemon scripts and 'xk doctor'.`,
		Example: `  xk whoami
  xk whoami -q
  xk whoami --json`,
		Args:         cobra.NoArgs,
		SilenceUsage: true,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runWhoami(cmd, asJSON)
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "Emit machine-readable identity in the JSON result envelope")
	return cmd
}

type whoamiHealthPayload struct {
	Hostname     string `json:"hostname"`
	InstanceName string `json:"instanceName"`
	CanonicalURL string `json:"canonicalUrl"`
}

func runWhoami(cmd *cobra.Command, asJSON bool) error {
	ctx := cmdContext(cmd)
	info := gatherWhoami(ctx)
	sink := newSink(cmd)

	if asJSON {
		return sink.Envelope(info, nil)
	}

	if info.CanonicalURL != "" {
		sink.Dataf("%s\n", info.CanonicalURL)
		sink.Notef("MCP:       %s\nName:      %s\nTransport: %s\n", info.MCPURL, info.Name, info.Transport)
		return nil
	}

	sink.Notef("Canonical URL: (none — local-only)\nLocal URL:     %s\nName:          %s\nTransport:     %s\n",
		info.LocalURL, info.Name, info.Transport)
	if !info.DaemonRunning {
		sink.Notef("Hint:          daemon not running — start it with 'xk daemon start'\n")
	} else {
		sink.Notef("Hint:          run 'xk tailscale on' to enable built-in Tailscale\n")
	}
	return nil
}

func gatherWhoami(ctx context.Context) whoamiInfo {
	localURL := whoamiOriginFn(ctx)
	osHost, _ := whoamiOSHostnameFn()
	stored := whoamiSettingsLoadFn()

	info := whoamiInfo{
		Name:      stored.InstanceName,
		Hostname:  osHost,
		LocalURL:  localURL,
		Transport: transportLocalOnly,
	}
	if info.Name == "" {
		info.Name = shortHostLabel(info.Hostname)
	}

	var health whoamiHealthPayload
	healthOK := whoamiGetJSON(ctx, localURL+"/api/health", &health)

	var ts tailnet.Status
	tsOK := whoamiGetJSON(ctx, localURL+"/api/tailscale/status", &ts)

	if !healthOK && !tsOK {
		return info
	}
	info.DaemonRunning = true

	if healthOK {
		if health.Hostname != "" {
			info.Hostname = health.Hostname
		}
		if health.InstanceName != "" {
			info.Name = health.InstanceName
		} else if info.Hostname != "" {
			info.Name = shortHostLabel(info.Hostname)
		}
	}

	switch {
	case tsOK && ts.State == tailnet.StateReady && ts.URL != "":
		info.Transport = transportTSNet
		info.CanonicalURL = ts.URL
	case tsOK && ts.HostTailscaleServeURL != "":
		info.Transport = transportTailscaleServe
		info.CanonicalURL = ts.HostTailscaleServeURL
	case healthOK && health.CanonicalURL != "":
		info.Transport = transportTailscaleServe
		info.CanonicalURL = health.CanonicalURL
	default:
		info.Transport = transportLocalOnly
	}

	if info.CanonicalURL != "" {
		info.MCPURL = info.CanonicalURL + mcp.HTTPRoutePath
	}
	return info
}

func whoamiGetJSON(ctx context.Context, url string, out any) bool {
	reqCtx, cancel := context.WithTimeout(ctx, whoamiHTTPTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, url, nil)
	if err != nil {
		return false
	}
	resp, err := whoamiHTTPClient.Do(req)
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return false
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, whoamiBodyCap))
	if err != nil {
		return false
	}
	return json.Unmarshal(raw, out) == nil
}
