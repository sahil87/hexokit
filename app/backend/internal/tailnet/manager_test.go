package tailnet

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"sync"
	"testing"
	"time"
)

type fakeBackend struct {
	mu           sync.Mutex
	opts         BackendOptions
	startErr     error
	snap         BackendSnapshot
	statusErr    error
	certGate     chan struct{}
	certErr      error
	listenErr    error
	whoisResp    *CallerIdentity
	whoisErr     error
	busCh        chan BusEvent
	closed       bool
	loggedOut    bool
	loginCalls   int
	setHostCalls []string
	listeners    []*fakeListener
}

func newFakeBackend(opts BackendOptions) *fakeBackend {
	return &fakeBackend{
		opts:  opts,
		busCh: make(chan BusEvent, 16),
	}
}

func (f *fakeBackend) Start(ctx context.Context) error {
	f.mu.Lock()
	err := f.startErr
	f.mu.Unlock()
	return err
}

func (f *fakeBackend) WatchBus(ctx context.Context) (<-chan BusEvent, error) {
	return f.busCh, nil
}

func (f *fakeBackend) Status(ctx context.Context) (BackendSnapshot, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.statusErr != nil {
		return BackendSnapshot{}, f.statusErr
	}
	return f.snap, nil
}

func (f *fakeBackend) StartLoginInteractive(ctx context.Context) error {
	f.mu.Lock()
	f.loginCalls++
	f.mu.Unlock()
	return nil
}

func (f *fakeBackend) SetHostname(ctx context.Context, hostname string) error {
	f.mu.Lock()
	f.setHostCalls = append(f.setHostCalls, hostname)
	if f.snap.FQDN != "" {
		_, rest, ok := stringsCutDot(f.snap.FQDN)
		if ok {
			f.snap.FQDN = hostname + "." + rest
			f.snap.CertDomains = []string{f.snap.FQDN}
		}
	}
	f.mu.Unlock()
	return nil
}

func (f *fakeBackend) EnsureCert(ctx context.Context, fqdn string) error {
	f.mu.Lock()
	gate := f.certGate
	err := f.certErr
	f.mu.Unlock()
	if gate != nil {
		select {
		case <-gate:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	return err
}

func (f *fakeBackend) ListenTLS(network, addr string) (net.Listener, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.listenErr != nil {
		return nil, f.listenErr
	}
	ln := newFakeListener()
	f.listeners = append(f.listeners, ln)
	return ln, nil
}

func (f *fakeBackend) WhoIs(ctx context.Context, remoteAddr string) (*CallerIdentity, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.whoisResp, f.whoisErr
}

func (f *fakeBackend) Logout(ctx context.Context) error {
	f.mu.Lock()
	f.loggedOut = true
	f.mu.Unlock()
	return nil
}

func (f *fakeBackend) Close() error {
	f.mu.Lock()
	f.closed = true
	for _, ln := range f.listeners {
		_ = ln.Close()
	}
	f.mu.Unlock()
	return nil
}

func (f *fakeBackend) setSnap(snap BackendSnapshot) {
	f.mu.Lock()
	f.snap = snap
	f.mu.Unlock()
	select {
	case f.busCh <- BusEvent{BackendState: snap.BackendState}:
	default:
	}
}

func stringsCutDot(s string) (string, string, bool) {
	for i := 0; i < len(s); i++ {
		if s[i] == '.' {
			return s[:i], s[i+1:], true
		}
	}
	return s, "", false
}

// fakeListener is an in-memory net.Listener that accepts connections injected
// via inject() without opening any real OS socket.
type fakeListener struct {
	conns  chan net.Conn
	closed chan struct{}
	once   sync.Once
}

func newFakeListener() *fakeListener {
	return &fakeListener{
		conns:  make(chan net.Conn, 8),
		closed: make(chan struct{}),
	}
}

func (l *fakeListener) Accept() (net.Conn, error) {
	select {
	case c := <-l.conns:
		return c, nil
	case <-l.closed:
		return nil, net.ErrClosed
	}
}

func (l *fakeListener) Close() error {
	l.once.Do(func() { close(l.closed) })
	return nil
}

func (l *fakeListener) Addr() net.Addr { return fakeAddr("100.64.0.1:443") }

type fakeAddr string

func (a fakeAddr) Network() string { return "tcp" }
func (a fakeAddr) String() string  { return string(a) }

func waitForState(t *testing.T, m *Manager, want State) Status {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		st := m.Status()
		if st.State == want {
			return st
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for state %q; last status = %+v", want, m.Status())
	return Status{}
}

func TestManagerDisabledDefaultAndHostServeFallback(t *testing.T) {
	backendCreated := 0
	m := NewManager(ManagerOptions{
		StateDir:   filepath.Join(t.TempDir(), "tsnet"),
		OSHostname: "Loom2.local",
		ListenPort: 6123,
		Logger:     slog.New(slog.NewTextHandler(io.Discard, nil)),
		NewBackend: func(opts BackendOptions) Backend {
			backendCreated++
			return newFakeBackend(opts)
		},
		DetectHostServe: func(ctx context.Context, port int) string {
			if port != 6123 {
				t.Errorf("DetectHostServe port = %d, want 6123", port)
			}
			return "https://box.tail1234.ts.net"
		},
	})
	defer func() { _ = m.Close(context.Background()) }()

	m.Start(context.Background(), Config{Enabled: false})
	st := m.Status()
	if st.State != StateOff {
		t.Fatalf("State = %q, want off", st.State)
	}
	if st.DesiredHostname != "hk-loom2" {
		t.Errorf("DesiredHostname = %q, want hk-loom2", st.DesiredHostname)
	}
	if st.HostTailscaleServeURL != "https://box.tail1234.ts.net" || st.CanonicalURL != "https://box.tail1234.ts.net" {
		t.Errorf("fallback URLs = (%q, %q), want https://box.tail1234.ts.net", st.HostTailscaleServeURL, st.CanonicalURL)
	}
	if backendCreated != 0 {
		t.Errorf("backendCreated = %d, want 0 when disabled", backendCreated)
	}
	if origins := m.MCPAllowedOrigins(); origins != nil {
		t.Errorf("MCPAllowedOrigins = %v, want nil", origins)
	}
	if _, err := m.Login(context.Background(), ""); !errors.Is(err, ErrDisabled) {
		t.Errorf("Login while disabled err = %v, want ErrDisabled", err)
	}
	if _, err := m.Retry(context.Background()); !errors.Is(err, ErrDisabled) {
		t.Errorf("Retry while disabled err = %v, want ErrDisabled", err)
	}
}

func TestManagerCertGatedReadinessSuffixingAndLiveOps(t *testing.T) {
	stateDir := filepath.Join(t.TempDir(), "tsnet")
	certGate := make(chan struct{})
	var fb *fakeBackend
	var created []BackendOptions

	router := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})

	var mu sync.Mutex
	var history []Status

	m := NewManager(ManagerOptions{
		StateDir:   stateDir,
		OSHostname: "box.local",
		ListenPort: 6123,
		Router:     router,
		Logger:     slog.New(slog.NewTextHandler(io.Discard, nil)),
		NewBackend: func(opts BackendOptions) Backend {
			created = append(created, opts)
			fb = newFakeBackend(opts)
			fb.certGate = certGate
			fb.snap = BackendSnapshot{
				BackendState: "NeedsLogin",
				AuthURL:      "https://login.tailscale.com/a/123",
			}
			return fb
		},
		DetectHostServe: func(context.Context, int) string { return "https://host-serve.tail1234.ts.net" },
		LoginWait:       100 * time.Millisecond,
	})
	defer func() { _ = m.Close(context.Background()) }()

	m.OnStatusChange(func(st Status) {
		mu.Lock()
		history = append(history, st)
		mu.Unlock()
	})

	m.Start(context.Background(), Config{Enabled: false})
	m.ApplyConfig(context.Background(), Config{Enabled: true})

	st := waitForState(t, m, StateNeedsLogin)
	if st.AuthURL != "https://login.tailscale.com/a/123" || st.URL != "" {
		t.Fatalf("NeedsLogin status = %+v", st)
	}

	// Verify 0700 state directory permissions.
	info, err := os.Stat(stateDir)
	if err != nil {
		t.Fatalf("Stat stateDir: %v", err)
	}
	if info.Mode().Perm() != 0o700 {
		t.Errorf("stateDir mode = %o, want 0700", info.Mode().Perm())
	}

	// Transition to Running while EnsureCert is gated: must stop at StateWaitingCert with empty URL.
	fb.setSnap(BackendSnapshot{
		BackendState: "Running",
		FQDN:         "hk-box-1.tail1234.ts.net.",
		Tailnet:      "tail1234.ts.net",
		Account:      "alice@example.com",
		SelfUserID:   100,
		CertDomains:  []string{"hk-box-1.tail1234.ts.net"},
	})
	st = waitForState(t, m, StateWaitingCert)
	if st.URL != "" {
		t.Fatalf("WaitingCert must not expose URL yet; got %q", st.URL)
	}
	if st.CanonicalURL != "https://host-serve.tail1234.ts.net" {
		t.Errorf("WaitingCert CanonicalURL = %q, want host-serve fallback", st.CanonicalURL)
	}
	if !st.HostnameSuffixed || st.AssignedHostname != "hk-box-1" || st.DesiredHostname != "hk-box" {
		t.Errorf("suffixing mismatch: %+v", st)
	}
	if m.MCPAllowedOrigins() != nil {
		t.Errorf("MCPAllowedOrigins while waiting_cert = %v, want nil", m.MCPAllowedOrigins())
	}

	// Unblock cert provisioning -> StateReady.
	close(certGate)
	st = waitForState(t, m, StateReady)
	if st.URL != "https://hk-box-1.tail1234.ts.net" || st.CanonicalURL != "https://hk-box-1.tail1234.ts.net" {
		t.Fatalf("Ready URLs = (%q, %q)", st.URL, st.CanonicalURL)
	}
	if !reflect.DeepEqual(m.MCPAllowedOrigins(), []string{"https://hk-box-1.tail1234.ts.net:443"}) {
		t.Errorf("MCPAllowedOrigins = %v", m.MCPAllowedOrigins())
	}

	// Live toggle AllowTailnetMembers without restarting backend.
	m.ApplyConfig(context.Background(), Config{Enabled: true, AllowTailnetMembers: true})
	if got := m.Status(); !got.AllowTailnetMembers || got.State != StateReady {
		t.Errorf("after AllowTailnetMembers=true: %+v", got)
	}
	if len(created) != 1 {
		t.Errorf("AllowTailnetMembers toggle restarted backend (%d creates)", len(created))
	}

	// Live rename while signed in.
	st, err = m.Rename(context.Background(), "hk-custom")
	if err != nil {
		t.Fatalf("Rename: %v", err)
	}
	if st.State != StateReady || st.FQDN != "hk-custom.tail1234.ts.net" || st.URL != "https://hk-custom.tail1234.ts.net" {
		t.Errorf("after Rename: %+v", st)
	}
	if st.HostnameSuffixed {
		t.Errorf("HostnameSuffixed = true after matching rename, want false")
	}
	if !reflect.DeepEqual(m.MCPAllowedOrigins(), []string{"https://hk-custom.tail1234.ts.net:443"}) {
		t.Errorf("MCPAllowedOrigins after rename = %v", m.MCPAllowedOrigins())
	}

	// Seed a dummy state file in stateDir to verify Off preserves it while Logout removes it.
	stateFile := filepath.Join(stateDir, "tailscaled.state")
	if err := os.WriteFile(stateFile, []byte("secret"), 0o600); err != nil {
		t.Fatal(err)
	}

	// Turn off: stops server WITHOUT calling Logout or deleting stateFile.
	m.ApplyConfig(context.Background(), Config{Enabled: false, Hostname: "hk-custom"})
	if st := m.Status(); st.State != StateOff || st.Enabled {
		t.Errorf("after off: %+v", st)
	}
	if fb.loggedOut {
		t.Error("ApplyConfig(Enabled: false) called Logout; must keep enrollment")
	}
	if _, err := os.Stat(stateFile); err != nil {
		t.Errorf("ApplyConfig(Enabled: false) removed state file: %v", err)
	}

	// Turn back on, then Logout: must call Logout and delete state files.
	m.ApplyConfig(context.Background(), Config{Enabled: true, Hostname: "hk-custom"})
	waitForState(t, m, StateNeedsLogin)
	st, err = m.Logout(context.Background())
	if err != nil {
		t.Fatalf("Logout: %v", err)
	}
	if st.State != StateOff || st.Enabled {
		t.Errorf("after Logout: %+v", st)
	}
	if !fb.loggedOut {
		t.Error("Logout did not call backend.Logout")
	}
	if _, err := os.Stat(stateFile); !os.IsNotExist(err) {
		t.Errorf("Logout did not clear state file (err=%v)", err)
	}

	mu.Lock()
	if len(history) == 0 {
		t.Error("OnStatusChange never fired")
	}
	mu.Unlock()
}

func TestManagerDiagnosticsAndErrors(t *testing.T) {
	t.Run("startup error fails soft and Retry recovers", func(t *testing.T) {
		var attempt int
		m := NewManager(ManagerOptions{
			StateDir:   filepath.Join(t.TempDir(), "tsnet"),
			OSHostname: "box",
			Logger:     slog.New(slog.NewTextHandler(io.Discard, nil)),
			NewBackend: func(opts BackendOptions) Backend {
				attempt++
				fb := newFakeBackend(opts)
				if attempt == 1 {
					fb.startErr = errors.New("control unreachable")
				} else {
					fb.snap = BackendSnapshot{
						BackendState: "Running",
						FQDN:         "hk-box.tail1234.ts.net.",
						CertDomains:  []string{"hk-box.tail1234.ts.net"},
					}
				}
				return fb
			},
			DetectHostServe: func(context.Context, int) string { return "" },
		})
		defer func() { _ = m.Close(context.Background()) }()

		m.Start(context.Background(), Config{Enabled: true})
		st := waitForState(t, m, StateError)
		if st.Error == "" || st.Hint == "" {
			t.Errorf("expected actionable error + hint, got %+v", st)
		}
		if _, err := m.Retry(context.Background()); err != nil {
			t.Fatalf("Retry: %v", err)
		}
		st = waitForState(t, m, StateReady)
		if st.URL != "https://hk-box.tail1234.ts.net" {
			t.Errorf("after Retry URL = %q", st.URL)
		}
	})

	t.Run("NeedsMachineAuth surfaces approval hint and admin URL", func(t *testing.T) {
		m := NewManager(ManagerOptions{
			StateDir:   filepath.Join(t.TempDir(), "tsnet"),
			OSHostname: "box",
			Logger:     slog.New(slog.NewTextHandler(io.Discard, nil)),
			NewBackend: func(opts BackendOptions) Backend {
				fb := newFakeBackend(opts)
				fb.snap = BackendSnapshot{BackendState: "NeedsMachineAuth"}
				return fb
			},
			DetectHostServe: func(context.Context, int) string { return "" },
		})
		defer func() { _ = m.Close(context.Background()) }()

		m.Start(context.Background(), Config{Enabled: true})
		st := waitForState(t, m, StateNeedsApproval)
		if st.DocsURL != adminMachinesURL || st.Hint == "" {
			t.Errorf("NeedsApproval = %+v", st)
		}
	})

	t.Run("Tailnet Lock surfaces exact sign command", func(t *testing.T) {
		m := NewManager(ManagerOptions{
			StateDir:   filepath.Join(t.TempDir(), "tsnet"),
			OSHostname: "box",
			Logger:     slog.New(slog.NewTextHandler(io.Discard, nil)),
			NewBackend: func(opts BackendOptions) Backend {
				fb := newFakeBackend(opts)
				fb.snap = BackendSnapshot{
					BackendState:       "Running",
					TailnetLockEnabled: true,
					NodeKeySigned:      false,
					LockNodeKey:        "nodekey:deadbeef",
				}
				return fb
			},
			DetectHostServe: func(context.Context, int) string { return "" },
		})
		defer func() { _ = m.Close(context.Background()) }()

		m.Start(context.Background(), Config{Enabled: true})
		st := waitForState(t, m, StateTailnetLock)
		if st.LockCommand != "tailscale lock sign nodekey:deadbeef" || st.Hint == "" {
			t.Errorf("TailnetLock = %+v", st)
		}
	})

	t.Run("empty CertDomains surfaces MagicDNS and HTTPS hint", func(t *testing.T) {
		m := NewManager(ManagerOptions{
			StateDir:   filepath.Join(t.TempDir(), "tsnet"),
			OSHostname: "box",
			Logger:     slog.New(slog.NewTextHandler(io.Discard, nil)),
			NewBackend: func(opts BackendOptions) Backend {
				fb := newFakeBackend(opts)
				fb.snap = BackendSnapshot{
					BackendState: "Running",
					FQDN:         "hk-box.tail1234.ts.net.",
					CertDomains:  nil,
				}
				return fb
			},
			DetectHostServe: func(context.Context, int) string { return "" },
		})
		defer func() { _ = m.Close(context.Background()) }()

		m.Start(context.Background(), Config{Enabled: true})
		st := waitForState(t, m, StateError)
		if st.DocsURL != adminDNSURL || st.Hint == "" || st.URL != "" {
			t.Errorf("empty CertDomains status = %+v", st)
		}
	})

	t.Run("ControlURL change restarts backend and Login passes one-shot authKey", func(t *testing.T) {
		var seen []BackendOptions
		m := NewManager(ManagerOptions{
			StateDir:   filepath.Join(t.TempDir(), "tsnet"),
			OSHostname: "box",
			Logger:     slog.New(slog.NewTextHandler(io.Discard, nil)),
			NewBackend: func(opts BackendOptions) Backend {
				seen = append(seen, opts)
				fb := newFakeBackend(opts)
				fb.snap = BackendSnapshot{BackendState: "NeedsLogin", AuthURL: "https://login.example.com/1"}
				return fb
			},
			DetectHostServe: func(context.Context, int) string { return "" },
			LoginWait:       100 * time.Millisecond,
		})
		defer func() { _ = m.Close(context.Background()) }()

		m.Start(context.Background(), Config{Enabled: true, ControlURL: "https://hs1.example.com"})
		waitForState(t, m, StateNeedsLogin)

		m.ApplyConfig(context.Background(), Config{Enabled: true, ControlURL: "https://hs2.example.com"})
		waitForState(t, m, StateNeedsLogin)

		_, err := m.Login(context.Background(), "tskey-auth-oneshot")
		if err != nil {
			t.Fatalf("Login with authKey: %v", err)
		}
		if len(seen) < 3 {
			t.Fatalf("seen backends = %d, want >= 3", len(seen))
		}
		if seen[0].ControlURL != "https://hs1.example.com" || seen[1].ControlURL != "https://hs2.example.com" {
			t.Errorf("ControlURL restarts = %+v", seen)
		}
		if seen[len(seen)-1].AuthKey != "tskey-auth-oneshot" {
			t.Errorf("AuthKey = %q, want tskey-auth-oneshot", seen[len(seen)-1].AuthKey)
		}
	})
}
