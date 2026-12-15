package api

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"hexokit/internal/hosts"
	"hexokit/internal/settings"
	"hexokit/internal/tailnet"
)

func TestResolvePeerName_Ladder(t *testing.T) {
	t.Setenv("RK_CONFIG_DIR", t.TempDir())
	discardLogger := slog.New(slog.NewTextHandler(io.Discard, nil))

	newSrv := func(t *testing.T, hostname string, hostsPath string, whois func(context.Context, string) (tailscalePeerInfo, error), nowFn func() time.Time) *Server {
		t.Helper()
		_, s := NewTestRouterAndServer(discardLogger, &mockSessionFetcher{}, &mockTmuxOps{}, hostname)
		s.hostsPathFn = func() (string, error) { return hostsPath, nil }
		s.peerResolver = newPeerResolver(whois, nowFn)
		return s
	}

	t.Run("Tailscale IPv6 resolves to ComputedName via cached whois", func(t *testing.T) {
		var calls atomic.Int32
		now := time.Date(2026, 12, 15, 2, 42, 0, 0, time.UTC)
		s := newSrv(t, "ws-02", filepath.Join(t.TempDir(), "hosts.yaml"), func(_ context.Context, ip string) (tailscalePeerInfo, error) {
			calls.Add(1)
			if ip != "fd7a:115c:a1e0::b334:b54" {
				t.Errorf("whois ip = %q, want fd7a:115c:a1e0::b334:b54", ip)
			}
			return tailscalePeerInfo{computedName: "macbook-pro", fqdn: "macbook-pro.bat-ordinal.ts.net"}, nil
		}, func() time.Time { return now })

		req := httptest.NewRequest(http.MethodGet, "/ws/terminals", nil)
		req.RemoteAddr = "127.0.0.1:47270"
		req.Header.Set("X-Forwarded-For", "fd7a:115c:a1e0::b334:b54")

		if got := s.resolvePeerName(req); got != "macbook-pro" {
			t.Fatalf("first resolvePeerName = %q, want macbook-pro", got)
		}
		if got := s.resolvePeerName(req); got != "macbook-pro" {
			t.Fatalf("cached resolvePeerName = %q, want macbook-pro", got)
		}
		if calls.Load() != 1 {
			t.Errorf("whois calls = %d, want 1 (TTL cache hit)", calls.Load())
		}

		// After positive TTL expires, a fresh lookup runs.
		now = now.Add(peerCachePositiveTTL + time.Second)
		if got := s.resolvePeerName(req); got != "macbook-pro" {
			t.Fatalf("post-TTL resolvePeerName = %q, want macbook-pro", got)
		}
		if calls.Load() != 2 {
			t.Errorf("whois calls after TTL = %d, want 2", calls.Load())
		}
	})

	t.Run("Tailscale IPv4 CGNAT resolves via whois", func(t *testing.T) {
		s := newSrv(t, "ws-02", filepath.Join(t.TempDir(), "hosts.yaml"), func(_ context.Context, ip string) (tailscalePeerInfo, error) {
			if ip != "100.93.110.119" {
				t.Errorf("whois ip = %q, want 100.93.110.119", ip)
			}
			return tailscalePeerInfo{computedName: "sahils-mac-mini", fqdn: "sahils-mac-mini.bat-ordinal.ts.net"}, nil
		}, nil)

		req := httptest.NewRequest(http.MethodGet, "/ws/terminals", nil)
		req.RemoteAddr = "100.93.110.119:54321"
		if got := s.resolvePeerName(req); got != "sahils-mac-mini" {
			t.Errorf("resolvePeerName = %q, want sahils-mac-mini", got)
		}
	})

	t.Run("hosts.yaml friendly name overrides ComputedName on FQDN match", func(t *testing.T) {
		hPath := filepath.Join(t.TempDir(), "hosts.yaml")
		if err := hosts.Save(hPath, hosts.File{
			Version: hosts.StoreVersion,
			Hosts: []hosts.Host{
				{
					Name:         "work-mbp",
					URL:          "http://100.87.11.84:6123",
					CanonicalURL: "https://macbook-pro.bat-ordinal.ts.net",
				},
			},
		}); err != nil {
			t.Fatalf("hosts.Save: %v", err)
		}
		s := newSrv(t, "ws-02", hPath, func(_ context.Context, _ string) (tailscalePeerInfo, error) {
			return tailscalePeerInfo{computedName: "macbook-pro", fqdn: "macbook-pro.bat-ordinal.ts.net"}, nil
		}, nil)

		req := httptest.NewRequest(http.MethodGet, "/ws/terminals", nil)
		req.Header.Set("X-Forwarded-For", "fd7a:115c:a1e0::b334:b54")
		if got := s.resolvePeerName(req); got != "work-mbp" {
			t.Errorf("resolvePeerName = %q, want work-mbp", got)
		}
	})

	t.Run("embedded tsnet CallerIdentity in context resolves without host whois subprocess", func(t *testing.T) {
		var whoisCalled atomic.Bool
		s := newSrv(t, "ws-02", filepath.Join(t.TempDir(), "hosts.yaml"), func(_ context.Context, _ string) (tailscalePeerInfo, error) {
			whoisCalled.Store(true)
			return tailscalePeerInfo{}, nil
		}, nil)

		var got string
		mw := tailnet.WhoIsMiddleware(
			func(context.Context, string) (*tailnet.CallerIdentity, error) {
				return &tailnet.CallerIdentity{
					UserID:       100,
					ComputedName: "iphone183",
					NodeName:     "iphone183.bat-ordinal.ts.net",
				}, nil
			},
			func() tailnet.SelfIdentity { return tailnet.SelfIdentity{UserID: 100} },
			func() bool { return false },
			discardLogger,
			http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				got = s.resolvePeerName(r)
				w.WriteHeader(http.StatusOK)
			}),
		)

		req := httptest.NewRequest(http.MethodGet, "/ws/terminals", nil)
		req.RemoteAddr = "100.114.140.79:55555"
		mw.ServeHTTP(httptest.NewRecorder(), req)

		if got != "iphone183" {
			t.Errorf("resolvePeerName = %q, want iphone183", got)
		}
		if whoisCalled.Load() {
			t.Error("host tailscale whois must not run when tsnet CallerIdentity is in context")
		}
	})

	t.Run("negative cache and fallback to raw IP when whois fails", func(t *testing.T) {
		var calls atomic.Int32
		now := time.Date(2026, 12, 15, 3, 0, 0, 0, time.UTC)
		s := newSrv(t, "ws-02", filepath.Join(t.TempDir(), "hosts.yaml"), func(_ context.Context, _ string) (tailscalePeerInfo, error) {
			calls.Add(1)
			return tailscalePeerInfo{}, errors.New("tailscale binary not found")
		}, func() time.Time { return now })

		req := httptest.NewRequest(http.MethodGet, "/ws/terminals", nil)
		req.Header.Set("X-Forwarded-For", "fd7a:115c:a1e0::182a:8c50")

		if got := s.resolvePeerName(req); got != "fd7a:115c:a1e0::182a:8c50" {
			t.Fatalf("resolvePeerName = %q, want raw IP fallback", got)
		}
		if got := s.resolvePeerName(req); got != "fd7a:115c:a1e0::182a:8c50" {
			t.Fatalf("cached fallback = %q, want raw IP fallback", got)
		}
		if calls.Load() != 1 {
			t.Errorf("whois calls = %d, want 1 (negative cache hit)", calls.Load())
		}
	})

	t.Run("non-Tailscale LAN IP skips whois and returns raw IP", func(t *testing.T) {
		var whoisCalled atomic.Bool
		s := newSrv(t, "ws-02", filepath.Join(t.TempDir(), "hosts.yaml"), func(_ context.Context, _ string) (tailscalePeerInfo, error) {
			whoisCalled.Store(true)
			return tailscalePeerInfo{computedName: "wrong"}, nil
		}, nil)

		req := httptest.NewRequest(http.MethodGet, "/ws/terminals", nil)
		req.RemoteAddr = "192.168.1.50:43210"
		if got := s.resolvePeerName(req); got != "192.168.1.50" {
			t.Errorf("resolvePeerName = %q, want 192.168.1.50", got)
		}
		if whoisCalled.Load() {
			t.Error("whois must not run for non-Tailscale IPs")
		}
	})

	t.Run("loopback resolves to InstanceName, else short hostname, else local", func(t *testing.T) {
		s := newSrv(t, "ws-02.example.internal", filepath.Join(t.TempDir(), "hosts.yaml"), nil, nil)

		reqV4 := httptest.NewRequest(http.MethodGet, "/ws/terminals", nil)
		reqV4.RemoteAddr = "127.0.0.1:40000"
		if got := s.resolvePeerName(reqV4); got != "ws-02" {
			t.Errorf("loopback with hostname = %q, want ws-02", got)
		}

		inst := "Studio Box"
		if err := settings.SetInstanceName(&inst); err != nil {
			t.Fatalf("SetInstanceName: %v", err)
		}
		reqV6 := httptest.NewRequest(http.MethodGet, "/ws/terminals", nil)
		reqV6.RemoteAddr = "[::1]:40000"
		if got := s.resolvePeerName(reqV6); got != "Studio Box" {
			t.Errorf("loopback with InstanceName = %q, want Studio Box", got)
		}

		if err := settings.SetInstanceName(nil); err != nil {
			t.Fatalf("clear InstanceName: %v", err)
		}
		sEmpty := newSrv(t, "", filepath.Join(t.TempDir(), "hosts.yaml"), nil, nil)
		if got := sEmpty.resolvePeerName(reqV4); got != "local" {
			t.Errorf("loopback with empty hostname = %q, want local", got)
		}
	})

	t.Run("concurrent lookups are race-free and cache stays bounded", func(t *testing.T) {
		s := newSrv(t, "ws-02", filepath.Join(t.TempDir(), "hosts.yaml"), func(_ context.Context, ip string) (tailscalePeerInfo, error) {
			return tailscalePeerInfo{computedName: "node-" + ip}, nil
		}, nil)

		var wg sync.WaitGroup
		for i := 0; i < 16; i++ {
			wg.Add(1)
			go func(idx int) {
				defer wg.Done()
				for j := 0; j < 30; j++ {
					req := httptest.NewRequest(http.MethodGet, "/ws/terminals", nil)
					req.Header.Set("X-Forwarded-For", "100.64."+strconv.Itoa(idx)+"."+strconv.Itoa(j))
					if got := s.resolvePeerName(req); got == "" {
						t.Errorf("empty peer name for %d.%d", idx, j)
					}
				}
			}(i)
		}
		wg.Wait()

		s.peerResolver.mu.RLock()
		n := len(s.peerResolver.cache)
		s.peerResolver.mu.RUnlock()
		if n > peerCacheMaxEntries {
			t.Errorf("cache size = %d, exceeds bound %d", n, peerCacheMaxEntries)
		}
	})
}

func TestParseTailscaleWhoIsJSON(t *testing.T) {
	t.Run("extracts ComputedName and trims trailing dot on Name", func(t *testing.T) {
		got, err := parseTailscaleWhoIsJSON([]byte(`{"Node":{"ComputedName":"macbook-pro","Name":"macbook-pro.bat-ordinal.ts.net."}}`))
		if err != nil {
			t.Fatalf("unexpected err: %v", err)
		}
		if got.computedName != "macbook-pro" || got.fqdn != "macbook-pro.bat-ordinal.ts.net" {
			t.Errorf("got %+v, want computedName=macbook-pro fqdn=macbook-pro.bat-ordinal.ts.net", got)
		}
	})

	t.Run("empty ComputedName falls back to first DNS label of Name", func(t *testing.T) {
		got, err := parseTailscaleWhoIsJSON([]byte(`{"Node":{"ComputedName":"","Name":"iphone183.bat-ordinal.ts.net."}}`))
		if err != nil {
			t.Fatalf("unexpected err: %v", err)
		}
		if got.computedName != "iphone183" || got.fqdn != "iphone183.bat-ordinal.ts.net" {
			t.Errorf("got %+v, want computedName=iphone183 fqdn=iphone183.bat-ordinal.ts.net", got)
		}
	})

	t.Run("malformed JSON returns error", func(t *testing.T) {
		if _, err := parseTailscaleWhoIsJSON([]byte(`{not-json`)); err == nil {
			t.Error("expected error on malformed JSON")
		}
	})
}
