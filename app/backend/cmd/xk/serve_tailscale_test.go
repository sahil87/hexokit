package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"hexokit/api"
	"hexokit/internal/config"
	"hexokit/internal/settings"
	"hexokit/internal/tailnet"
)

type fakeServeBackend struct {
	mu           sync.Mutex
	snap         tailnet.BackendSnapshot
	busCh        chan tailnet.BusEvent
	listeners    []net.Listener
	setHostCalls []string
}

func newFakeServeBackend() *fakeServeBackend {
	return &fakeServeBackend{
		busCh: make(chan tailnet.BusEvent, 8),
	}
}

func (f *fakeServeBackend) Start(context.Context) error { return nil }
func (f *fakeServeBackend) WatchBus(context.Context) (<-chan tailnet.BusEvent, error) {
	return f.busCh, nil
}
func (f *fakeServeBackend) Status(context.Context) (tailnet.BackendSnapshot, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.snap, nil
}
func (f *fakeServeBackend) StartLoginInteractive(context.Context) error { return nil }
func (f *fakeServeBackend) SetHostname(_ context.Context, h string) error {
	f.mu.Lock()
	f.setHostCalls = append(f.setHostCalls, h)
	f.mu.Unlock()
	return nil
}
func (f *fakeServeBackend) EnsureCert(context.Context, string) error { return nil }
func (f *fakeServeBackend) ListenTLS(string, string) (net.Listener, error) {
	ln := &stubServeListener{closed: make(chan struct{})}
	f.mu.Lock()
	f.listeners = append(f.listeners, ln)
	f.mu.Unlock()
	return ln, nil
}
func (f *fakeServeBackend) Dial(context.Context, string, string) (net.Conn, error) {
	return nil, errors.New("dial not implemented in test stub")
}
func (f *fakeServeBackend) WhoIs(context.Context, string) (*tailnet.CallerIdentity, error) {
	return &tailnet.CallerIdentity{UserID: 1, LoginName: "owner@example.com"}, nil
}
func (f *fakeServeBackend) Logout(context.Context) error { return nil }
func (f *fakeServeBackend) Close() error {
	f.mu.Lock()
	for _, ln := range f.listeners {
		_ = ln.Close()
	}
	f.mu.Unlock()
	return nil
}

type stubServeListener struct {
	closed chan struct{}
	once   sync.Once
}

func (l *stubServeListener) Accept() (net.Conn, error) {
	<-l.closed
	return nil, net.ErrClosed
}
func (l *stubServeListener) Close() error {
	l.once.Do(func() { close(l.closed) })
	return nil
}
func (l *stubServeListener) Addr() net.Addr { return &net.TCPAddr{} }

func TestSetupTailscaleDefaultOffAndWireMCPDynamicOrigins(t *testing.T) {
	cfgDir := t.TempDir()
	stateDir := t.TempDir()
	t.Setenv(settings.ConfigDirEnv, cfgDir)
	t.Setenv("XDG_STATE_HOME", stateDir)
	t.Setenv("PATH", t.TempDir())

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	router, apiServer := api.NewTestRouterAndServer(logger, nil, nil, "test-host")

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	mgr := setupTailscale(ctx, apiServer, router, 6123, logger)
	defer func() { _ = mgr.Close(context.Background()) }()

	// Seed instance_name and confirm setupTailscale prefers it over OS hostname.
	instName := "ws-03"
	if err := settings.SetInstanceName(&instName); err != nil {
		t.Fatal(err)
	}
	mgr2 := setupTailscale(ctx, apiServer, router, 6123, logger)
	defer func() { _ = mgr2.Close(context.Background()) }()
	if got := mgr2.Status().DesiredHostname; got != "hk-ws-03" {
		t.Errorf("setupTailscale DesiredHostname with instance_name = %q, want hk-ws-03", got)
	}

	// Default is off -> /api/tailscale/status reports off.
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/tailscale/status", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	var st tailnet.Status
	if err := json.NewDecoder(rec.Body).Decode(&st); err != nil {
		t.Fatalf("decode status: %v", err)
	}
	if st.State != tailnet.StateOff || st.Enabled {
		t.Errorf("initial status = %+v, want off", st)
	}

	// Dynamic MCP origins from a Manager wired into wireMCP.
	fb := newFakeServeBackend()
	fb.snap = tailnet.BackendSnapshot{
		BackendState: "Running",
		FQDN:         "hk-box.tail1234.ts.net.",
		CertDomains:  []string{"hk-box.tail1234.ts.net"},
		SelfUserID:   1,
	}
	dynMgr := tailnet.NewManager(tailnet.ManagerOptions{
		StateDir:        filepath.Join(stateDir, "dyn"),
		OSHostname:      "box",
		ListenPort:      6123,
		Router:          router,
		Logger:          logger,
		NewBackend:      func(tailnet.BackendOptions) tailnet.Backend { return fb },
		DetectHostServe: func(context.Context, int) string { return "" },
	})
	defer func() { _ = dynMgr.Close(context.Background()) }()

	dynMgr.Start(ctx, tailnet.Config{Enabled: true})
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) && dynMgr.Status().State != tailnet.StateReady {
		time.Sleep(5 * time.Millisecond)
	}
	if dynMgr.Status().State != tailnet.StateReady {
		t.Fatalf("dynMgr never reached ready: %+v", dynMgr.Status())
	}

	wireMCP(ctx, findSubcmd(t, newRootCmd(), "serve"), apiServer, config.Config{Host: "127.0.0.1", Port: 6123}, "1.0.0", logger, dynMgr.MCPAllowedOrigins)

	// Origin from ready tsnet FQDN passes the /mcp origin guard (reaches MCP SDK, not 403).
	reqAllowed := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(`{}`))
	reqAllowed.Header.Set("Origin", "https://hk-box.tail1234.ts.net")
	reqAllowed.Header.Set("Content-Type", "application/json")
	recAllowed := httptest.NewRecorder()
	router.ServeHTTP(recAllowed, reqAllowed)
	if recAllowed.Code == http.StatusForbidden {
		t.Fatalf("/mcp rejected active tsnet origin with 403: %s", recAllowed.Body.String())
	}

	// Turning tsnet off immediately revokes the dynamic origin -> 403.
	dynMgr.ApplyConfig(ctx, tailnet.Config{Enabled: false})
	recRevoked := httptest.NewRecorder()
	router.ServeHTTP(recRevoked, reqAllowed)
	if recRevoked.Code != http.StatusForbidden {
		t.Errorf("/mcp after tsnet off: status = %d, want 403", recRevoked.Code)
	}
}

func TestWatchTailscaleSettingsReconcilesExternalEdits(t *testing.T) {
	cfgDir := t.TempDir()
	stateDir := t.TempDir()
	t.Setenv(settings.ConfigDirEnv, cfgDir)
	t.Setenv("XDG_STATE_HOME", stateDir)

	cfgFile := filepath.Join(cfgDir, "config.yaml")
	if err := os.WriteFile(cfgFile, []byte("tailscale.enabled: true\ntailscale.hostname: \"hk-init\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	fb := newFakeServeBackend()
	fb.snap = tailnet.BackendSnapshot{
		BackendState: "Running",
		FQDN:         "hk-init.tail1234.ts.net.",
		CertDomains:  []string{"hk-init.tail1234.ts.net"},
		SelfUserID:   1,
	}
	mgr := tailnet.NewManager(tailnet.ManagerOptions{
		StateDir:        filepath.Join(stateDir, "tsnet"),
		OSHostname:      "box",
		ListenPort:      6123,
		Logger:          slog.New(slog.NewTextHandler(io.Discard, nil)),
		NewBackend:      func(tailnet.BackendOptions) tailnet.Backend { return fb },
		DetectHostServe: func(context.Context, int) string { return "" },
	})
	defer func() { _ = mgr.Close(context.Background()) }()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	mgr.Start(ctx, settings.Load().TailscaleConfig())
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) && mgr.Status().State != tailnet.StateReady {
		time.Sleep(5 * time.Millisecond)
	}
	if mgr.Status().State != tailnet.StateReady {
		t.Fatalf("mgr state = %q, want ready", mgr.Status().State)
	}

	watchDone := make(chan struct{})
	go func() {
		watchTailscaleSettings(ctx, mgr, 15*time.Millisecond)
		close(watchDone)
	}()
	// Wait for the watcher goroutine to capture the initial Stamp before modifying config.yaml.
	time.Sleep(50 * time.Millisecond)

	// External write turns tailscale off; watch must reconcile without restart.
	if err := os.WriteFile(cfgFile, []byte("tailscale.enabled: false\ntailscale.hostname: \"hk-init\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	deadline = time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) && mgr.Status().State != tailnet.StateOff {
		time.Sleep(10 * time.Millisecond)
	}
	if mgr.Status().State != tailnet.StateOff {
		t.Fatalf("after external config edit: state = %q, want off", mgr.Status().State)
	}

	// Pre-enrollment instance_name edit in config.yaml reconciles defaultHostname via watchTailscaleSettings.
	if err := os.WriteFile(cfgFile, []byte("tailscale.enabled: false\ninstance_name: \"ws-07\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	deadline = time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) && mgr.Status().DesiredHostname != "hk-ws-07" {
		time.Sleep(10 * time.Millisecond)
	}
	if mgr.Status().DesiredHostname != "hk-ws-07" {
		t.Errorf("after external instance_name edit: DesiredHostname = %q, want hk-ws-07", mgr.Status().DesiredHostname)
	}

	cancel()
	select {
	case <-watchDone:
	case <-time.After(time.Second):
		t.Fatal("watchTailscaleSettings did not stop on context cancel")
	}
}
