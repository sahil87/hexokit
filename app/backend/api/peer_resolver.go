package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/netip"
	"net/url"
	"os/exec"
	"strings"
	"sync"
	"time"

	"hexokit/internal/hosts"
	"hexokit/internal/settings"
	"hexokit/internal/tailnet"
)

const (
	peerWhoIsTimeout     = 2 * time.Second
	peerCachePositiveTTL = 5 * time.Minute
	peerCacheNegativeTTL = 1 * time.Minute
	peerCacheMaxEntries  = 256
)

var (
	tailscaleIPv4Prefix = netip.MustParsePrefix("100.64.0.0/10")
	tailscaleIPv6Prefix = netip.MustParsePrefix("fd7a:115c:a1e0::/48")
)

type tailscalePeerInfo struct {
	computedName string
	fqdn         string
}

type peerCacheEntry struct {
	info      tailscalePeerInfo
	expiresAt time.Time
}

// peerResolver caches Tailscale IP → canonical peer name lookups in memory.
// It is display-only (never used for authorization) and ephemeral (Constitution
// §II — dies with the daemon, no disk state).
type peerResolver struct {
	mu      sync.RWMutex
	cache   map[string]peerCacheEntry
	whoisFn func(ctx context.Context, ip string) (tailscalePeerInfo, error)
	nowFn   func() time.Time
}

func newPeerResolver(whoisFn func(ctx context.Context, ip string) (tailscalePeerInfo, error), nowFn func() time.Time) *peerResolver {
	if whoisFn == nil {
		whoisFn = execTailscaleWhoIs
	}
	if nowFn == nil {
		nowFn = time.Now
	}
	return &peerResolver{
		cache:   make(map[string]peerCacheEntry),
		whoisFn: whoisFn,
		nowFn:   nowFn,
	}
}

func isTailscaleIP(addr netip.Addr) bool {
	if !addr.IsValid() {
		return false
	}
	u := addr.Unmap()
	return tailscaleIPv4Prefix.Contains(u) || tailscaleIPv6Prefix.Contains(u)
}

func firstDNSLabel(name string) string {
	trimmed := strings.TrimSuffix(strings.TrimSpace(name), ".")
	if trimmed == "" {
		return ""
	}
	if idx := strings.IndexByte(trimmed, '.'); idx > 0 {
		return trimmed[:idx]
	}
	return trimmed
}

func parseTailscaleWhoIsJSON(raw []byte) (tailscalePeerInfo, error) {
	var doc struct {
		Node struct {
			ComputedName string `json:"ComputedName"`
			Name         string `json:"Name"`
		} `json:"Node"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		return tailscalePeerInfo{}, err
	}
	fqdn := strings.TrimSuffix(strings.TrimSpace(doc.Node.Name), ".")
	computed := strings.TrimSpace(doc.Node.ComputedName)
	if computed == "" && fqdn != "" {
		computed = firstDNSLabel(fqdn)
	}
	return tailscalePeerInfo{computedName: computed, fqdn: fqdn}, nil
}

func execTailscaleWhoIs(ctx context.Context, ip string) (tailscalePeerInfo, error) {
	ctx, cancel := context.WithTimeout(ctx, peerWhoIsTimeout)
	defer cancel()
	out, err := exec.CommandContext(ctx, "tailscale", "whois", "--json", ip).Output()
	if err != nil {
		return tailscalePeerInfo{}, err
	}
	return parseTailscaleWhoIsJSON(out)
}

func (r *peerResolver) lookupTailscaleIP(ctx context.Context, ip string) tailscalePeerInfo {
	now := r.nowFn()

	r.mu.RLock()
	entry, ok := r.cache[ip]
	r.mu.RUnlock()
	if ok && now.Before(entry.expiresAt) {
		return entry.info
	}

	info, err := r.whoisFn(ctx, ip)
	ttl := peerCachePositiveTTL
	if err != nil || (info.computedName == "" && info.fqdn == "") {
		info = tailscalePeerInfo{}
		ttl = peerCacheNegativeTTL
	}

	r.mu.Lock()
	if len(r.cache) >= peerCacheMaxEntries {
		for k, v := range r.cache {
			if !now.Before(v.expiresAt) {
				delete(r.cache, k)
			}
		}
		if len(r.cache) >= peerCacheMaxEntries {
			clear(r.cache)
		}
	}
	r.cache[ip] = peerCacheEntry{info: info, expiresAt: now.Add(ttl)}
	r.mu.Unlock()
	return info
}

func normalizedURLHost(rawURL string) string {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return ""
	}
	return strings.ToLower(strings.TrimSuffix(u.Hostname(), "."))
}

func lookupHostAlias(hostsPath, fqdn string) string {
	target := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(fqdn), "."))
	if hostsPath == "" || target == "" {
		return ""
	}
	hf, err := hosts.Load(hostsPath)
	if err != nil {
		return ""
	}
	for _, h := range hf.Hosts {
		if normalizedURLHost(h.URL) == target || normalizedURLHost(h.CanonicalURL) == target {
			return h.Name
		}
	}
	return ""
}

func (s *Server) getPeerResolver() *peerResolver {
	s.peerResolverOnce.Do(func() {
		if s.peerResolver == nil {
			s.peerResolver = newPeerResolver(nil, s.now)
		}
	})
	return s.peerResolver
}

func (s *Server) selfPeerName() string {
	if name := strings.TrimSpace(settings.Load().InstanceName); name != "" {
		return name
	}
	if short := firstDNSLabel(s.hostname); short != "" {
		return short
	}
	return "local"
}

// resolvePeerName resolves a display-only canonical machine name for a
// `/ws/terminals` upgrade request:
//  1. hosts.yaml friendly name (when peer FQDN matches a registered host)
//  2. embedded tsnet WhoIs ComputedName (from request context, zero subprocess)
//  3. host `tailscale whois --json <ip>` ComputedName (TTL-cached, Tailscale IPs only)
//  4. daemon's own canonical name on loopback (127.0.0.1 / ::1)
//  5. raw peer string fallback from peerFromRequest(r)
func (s *Server) resolvePeerName(r *http.Request) string {
	raw := peerFromRequest(r)

	var info tailscalePeerInfo
	if caller, ok := tailnet.CallerIdentityFromContext(r.Context()); ok {
		info.fqdn = strings.TrimSuffix(strings.TrimSpace(caller.NodeName), ".")
		info.computedName = strings.TrimSpace(caller.ComputedName)
		if info.computedName == "" && info.fqdn != "" {
			info.computedName = firstDNSLabel(info.fqdn)
		}
	}

	addr, parseErr := netip.ParseAddr(raw)
	if info.computedName == "" && info.fqdn == "" && parseErr == nil && isTailscaleIP(addr) {
		// Resolve runs after upgrader.Upgrade hijacks the connection, where
		// some servers cancel r.Context(); detach cancellation while keeping
		// request values so the 2s bounded lookup never falsely negative-caches.
		info = s.getPeerResolver().lookupTailscaleIP(context.WithoutCancel(r.Context()), addr.Unmap().String())
	}

	if info.fqdn != "" {
		if hPath, err := s.hostsPath(); err == nil {
			if alias := lookupHostAlias(hPath, info.fqdn); alias != "" {
				return alias
			}
		}
	}
	if info.computedName != "" {
		return info.computedName
	}

	if parseErr == nil && addr.Unmap().IsLoopback() {
		return s.selfPeerName()
	}
	return raw
}
