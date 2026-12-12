package tailnet

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net"
	"net/url"
	"os/exec"
	"sort"
	"strconv"
	"strings"
	"time"
)

const serveDetectTimeout = 3 * time.Second

type serveCommandRunner func(ctx context.Context) ([]byte, error)

// DetectHostTailscaleServe probes `tailscale serve status --json` under a 3 s
// timeout to check whether the host's system tailscaled is proxying HTTPS
// (:443) to this daemon's listen port. Returns "https://<fqdn>" on match, or
// "" on missing binary, error, timeout, or non-match.
func DetectHostTailscaleServe(ctx context.Context, listenPort int) string {
	return detectHostTailscaleServe(ctx, listenPort, runHostTailscaleServeStatus)
}

func runHostTailscaleServeStatus(ctx context.Context) ([]byte, error) {
	path, err := exec.LookPath("tailscale")
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, serveDetectTimeout)
	defer cancel()
	return exec.CommandContext(ctx, path, "serve", "status", "--json").Output()
}

type serveStatusDoc struct {
	Web        map[string]*serveWebConfig `json:"Web"`
	Foreground map[string]*serveStatusDoc `json:"Foreground"`
}

type serveWebConfig struct {
	Handlers map[string]*serveHTTPHandler `json:"Handlers"`
}

type serveHTTPHandler struct {
	Proxy string `json:"Proxy"`
}

func detectHostTailscaleServe(ctx context.Context, listenPort int, run serveCommandRunner) string {
	if listenPort <= 0 || run == nil {
		return ""
	}
	out, err := run(ctx)
	if err != nil {
		slog.Debug("tailnet: host tailscale serve probe failed", "err", err)
		return ""
	}
	if len(out) == 0 {
		return ""
	}
	var doc serveStatusDoc
	if err := json.Unmarshal(out, &doc); err != nil {
		slog.Debug("tailnet: host tailscale serve status unparseable", "err", err)
		return ""
	}
	if fqdn := matchServeDoc(&doc, listenPort); fqdn != "" {
		return "https://" + fqdn
	}
	if len(doc.Foreground) > 0 {
		keys := make([]string, 0, len(doc.Foreground))
		for k := range doc.Foreground {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			if fg := doc.Foreground[k]; fg != nil {
				if fqdn := matchServeDoc(fg, listenPort); fqdn != "" {
					return "https://" + fqdn
				}
			}
		}
	}
	return ""
}

func matchServeDoc(doc *serveStatusDoc, listenPort int) string {
	if doc == nil || len(doc.Web) == 0 {
		return ""
	}
	hostPorts := make([]string, 0, len(doc.Web))
	for hp := range doc.Web {
		hostPorts = append(hostPorts, hp)
	}
	sort.Strings(hostPorts)

	for _, hp := range hostPorts {
		host, port, err := net.SplitHostPort(hp)
		if err != nil || port != "443" {
			continue
		}
		fqdn := strings.TrimSuffix(strings.TrimSpace(host), ".")
		if fqdn == "" {
			continue
		}
		cfg := doc.Web[hp]
		if cfg == nil || len(cfg.Handlers) == 0 {
			continue
		}
		if h := cfg.Handlers["/"]; h != nil && proxyTargetsPort(h.Proxy, listenPort) {
			return fqdn
		}
	}
	return ""
}

func proxyTargetsPort(proxy string, listenPort int) bool {
	raw := strings.TrimSpace(proxy)
	if raw == "" {
		return false
	}
	portStr := strconv.Itoa(listenPort)
	if raw == portStr || raw == ":"+portStr {
		return true
	}
	if !strings.Contains(raw, "://") {
		raw = "http://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil {
		return false
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return false
	}
	if u.Port() != fmt.Sprint(listenPort) {
		return false
	}
	host := strings.ToLower(u.Hostname())
	switch host {
	case "127.0.0.1", "localhost", "::1":
		return u.Path == "" || u.Path == "/"
	default:
		return false
	}
}
