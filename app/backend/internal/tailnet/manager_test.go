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
	"strings"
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
	dialFn       func(ctx context.Context, network, addr string) (net.Conn, error)
	dialCalls    []string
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
		_, rest, ok := strings.Cut(f.snap.FQDN, ".")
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

func (f *fakeBackend) Dial(ctx context.Context, network, addr string) (net.Conn, error) {
	f.mu.Lock()
	f.dialCalls = append(f.dialCalls, network+":"+addr)
	fn := f.dialFn
	f.mu.Unlock()
	if fn != nil {
		return fn(ctx, network, addr)
	}
	return nil, errors.New("dial not stubbed")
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

func TestManagerApplyConfigHostnameResolutionAndHaltedRestart(t *testing.T) {
	t.Run("unset to explicit default is no-op and reset passes derived default", func(t *testing.T) {
		var fb *fakeBackend
		m := NewManager(ManagerOptions{
			StateDir:   filepath.Join(t.TempDir(), "tsnet"),
			OSHostname: "Loom2.local",
			Logger:     slog.New(slog.NewTextHandler(io.Discard, nil)),
			NewBackend: func(opts BackendOptions) Backend {
				fb = newFakeBackend(opts)
				fb.snap = BackendSnapshot{
					BackendState: "Running",
					FQDN:         "hk-loom2.tail1234.ts.net.",
					CertDomains:  []string{"hk-loom2.tail1234.ts.net"},
				}
				return fb
			},
			DetectHostServe: func(context.Context, int) string { return "" },
		})
		defer func() { _ = m.Close(context.Background()) }()

		m.Start(context.Background(), Config{Enabled: true})
		waitForState(t, m, StateReady)

		// "" -> "hk-loom2" (same effective hostname): must NOT call SetHostname.
		m.ApplyConfig(context.Background(), Config{Enabled: true, Hostname: "hk-loom2"})
		fb.mu.Lock()
		callsAfterDefault := append([]string(nil), fb.setHostCalls...)
		fb.mu.Unlock()
		if len(callsAfterDefault) != 0 {
			t.Fatalf("\"\" -> hk-loom2 called SetHostname(%v), want no-op", callsAfterDefault)
		}

		// "hk-loom2" -> "hk-custom" -> "": reset must pass "hk-loom2", never "".
		m.ApplyConfig(context.Background(), Config{Enabled: true, Hostname: "hk-custom"})
		m.ApplyConfig(context.Background(), Config{Enabled: true, Hostname: ""})
		fb.mu.Lock()
		calls := append([]string(nil), fb.setHostCalls...)
		fb.mu.Unlock()
		if !reflect.DeepEqual(calls, []string{"hk-custom", "hk-loom2"}) {
			t.Fatalf("SetHostname calls = %v, want [hk-custom hk-loom2]", calls)
		}
	})

	t.Run("ApplyConfig restarts halted supervisor after Start failure", func(t *testing.T) {
		var attempt int
		m := NewManager(ManagerOptions{
			StateDir:   filepath.Join(t.TempDir(), "tsnet"),
			OSHostname: "box",
			Logger:     slog.New(slog.NewTextHandler(io.Discard, nil)),
			NewBackend: func(opts BackendOptions) Backend {
				attempt++
				fb := newFakeBackend(opts)
				if attempt == 1 {
					fb.startErr = errors.New("boot failed")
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
		waitForState(t, m, StateError)

		// Wait until the first supervisor goroutine exits.
		deadline := time.Now().Add(time.Second)
		for time.Now().Before(deadline) {
			m.mu.RLock()
			exited := isDoneClosed(m.runDone)
			m.mu.RUnlock()
			if exited {
				break
			}
			time.Sleep(5 * time.Millisecond)
		}

		m.ApplyConfig(context.Background(), Config{Enabled: true, AllowTailnetMembers: true})
		st := waitForState(t, m, StateReady)
		if !st.AllowTailnetMembers || st.URL != "https://hk-box.tail1234.ts.net" {
			t.Errorf("status after halted restart = %+v", st)
		}
	})
}

func TestManagerTsnetSelfListenerNoDeadlock(t *testing.T) {
	dialThroughFake := func(fb *fakeBackend) *http.Client {
		return &http.Client{
			Transport: &http.Transport{
				DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
					fb.mu.Lock()
					var ln *fakeListener
					if len(fb.listeners) > 0 {
						ln = fb.listeners[len(fb.listeners)-1]
					}
					fb.mu.Unlock()
					if ln == nil {
						return nil, errors.New("no listener")
					}
					clientConn, serverConn := net.Pipe()
					select {
					case ln.conns <- serverConn:
						return clientConn, nil
					case <-ln.closed:
						_ = clientConn.Close()
						_ = serverConn.Close()
						return nil, net.ErrClosed
					case <-ctx.Done():
						_ = clientConn.Close()
						_ = serverConn.Close()
						return nil, ctx.Err()
					}
				},
			},
		}
	}

	t.Run("disable, rename, login(authKey), and logout over tsnet return immediately with 200", func(t *testing.T) {
		stateDir := filepath.Join(t.TempDir(), "tsnet")
		var mu sync.Mutex
		var backends []*fakeBackend

		mux := http.NewServeMux()
		var mgr *Manager
		mux.HandleFunc("/disable", func(w http.ResponseWriter, r *http.Request) {
			mgr.ApplyConfig(r.Context(), Config{Enabled: false})
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("disabled"))
		})
		mux.HandleFunc("/rename", func(w http.ResponseWriter, r *http.Request) {
			if _, err := mgr.Rename(r.Context(), "hk-renamed"); err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("renamed"))
		})
		mux.HandleFunc("/login-key", func(w http.ResponseWriter, r *http.Request) {
			if _, err := mgr.Login(r.Context(), "tskey-oneshot"); err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("login-restarted"))
		})
		mux.HandleFunc("/logout", func(w http.ResponseWriter, r *http.Request) {
			if _, err := mgr.Logout(r.Context()); err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("logged-out"))
		})

		mgr = NewManager(ManagerOptions{
			StateDir:        stateDir,
			OSHostname:      "box",
			Router:          mux,
			ShutdownTimeout: 5 * time.Second,
			Logger:          slog.New(slog.NewTextHandler(io.Discard, nil)),
			NewBackend: func(opts BackendOptions) Backend {
				fb := newFakeBackend(opts)
				fb.whoisResp = &CallerIdentity{UserID: 100, LoginName: "alice@example.com"}
				fb.snap = BackendSnapshot{
					BackendState: "Running",
					FQDN:         opts.Hostname + ".tail1234.ts.net.",
					CertDomains:  []string{opts.Hostname + ".tail1234.ts.net"},
					SelfUserID:   100,
					Account:      "alice@example.com",
				}
				mu.Lock()
				backends = append(backends, fb)
				mu.Unlock()
				return fb
			},
			DetectHostServe: func(context.Context, int) string { return "" },
		})
		defer func() { _ = mgr.Close(context.Background()) }()

		mgr.Start(context.Background(), Config{Enabled: true})
		waitForState(t, mgr, StateReady)

		// 1. Rename over tsnet must not deadlock and must reach StateReady with new FQDN.
		mu.Lock()
		fb1 := backends[len(backends)-1]
		mu.Unlock()
		start := time.Now()
		resp, err := dialThroughFake(fb1).Post("http://tsnet.local/rename", "application/json", nil)
		if err != nil {
			t.Fatalf("POST /rename over tsnet: %v", err)
		}
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("/rename status = %d, want 200", resp.StatusCode)
		}
		if elapsed := time.Since(start); elapsed >= 500*time.Millisecond {
			t.Fatalf("/rename took %s, expected < 500ms (no self-deadlock)", elapsed)
		}
		deadline := time.Now().Add(2 * time.Second)
		for time.Now().Before(deadline) && mgr.Status().FQDN != "hk-renamed.tail1234.ts.net" {
			time.Sleep(5 * time.Millisecond)
		}
		if mgr.Status().FQDN != "hk-renamed.tail1234.ts.net" {
			t.Fatalf("FQDN after tsnet rename = %q, want hk-renamed.tail1234.ts.net", mgr.Status().FQDN)
		}

		// 2. Disable over tsnet must return 200 immediately without 5s shutdown deadlock.
		start = time.Now()
		resp, err = dialThroughFake(fb1).Post("http://tsnet.local/disable", "application/json", nil)
		if err != nil {
			t.Fatalf("POST /disable over tsnet: %v", err)
		}
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("/disable status = %d, want 200", resp.StatusCode)
		}
		if elapsed := time.Since(start); elapsed >= 500*time.Millisecond {
			t.Fatalf("/disable took %s, expected < 500ms", elapsed)
		}
		if mgr.Status().State != StateOff {
			t.Fatalf("state after /disable = %q, want off", mgr.Status().State)
		}

		// 3. Re-enable, then Login(authKey) over tsnet must return 200 immediately and restart.
		mgr.ApplyConfig(context.Background(), Config{Enabled: true, Hostname: "hk-renamed"})
		waitForState(t, mgr, StateReady)
		mu.Lock()
		fb2 := backends[len(backends)-1]
		mu.Unlock()
		start = time.Now()
		resp, err = dialThroughFake(fb2).Post("http://tsnet.local/login-key", "application/json", nil)
		if err != nil {
			t.Fatalf("POST /login-key over tsnet: %v", err)
		}
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("/login-key status = %d, want 200", resp.StatusCode)
		}
		if elapsed := time.Since(start); elapsed >= 500*time.Millisecond {
			t.Fatalf("/login-key took %s, expected < 500ms", elapsed)
		}
		deadline = time.Now().Add(2 * time.Second)
		for time.Now().Before(deadline) {
			mu.Lock()
			count := len(backends)
			mu.Unlock()
			if count >= 3 {
				break
			}
			time.Sleep(5 * time.Millisecond)
		}
		waitForState(t, mgr, StateReady)

		// 4. Logout over tsnet must return 200 immediately, call backend.Logout, and clear stateDir.
		stateFile := filepath.Join(stateDir, "tailscaled.state")
		if err := os.WriteFile(stateFile, []byte("secret"), 0o600); err != nil {
			t.Fatal(err)
		}
		mu.Lock()
		fb3 := backends[len(backends)-1]
		mu.Unlock()
		start = time.Now()
		resp, err = dialThroughFake(fb3).Post("http://tsnet.local/logout", "application/json", nil)
		if err != nil {
			t.Fatalf("POST /logout over tsnet: %v", err)
		}
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("/logout status = %d, want 200", resp.StatusCode)
		}
		if elapsed := time.Since(start); elapsed >= 500*time.Millisecond {
			t.Fatalf("/logout took %s, expected < 500ms", elapsed)
		}
		deadline = time.Now().Add(2 * time.Second)
		for time.Now().Before(deadline) {
			fb3.mu.Lock()
			lo := fb3.loggedOut
			fb3.mu.Unlock()
			_, statErr := os.Stat(stateFile)
			if lo && os.IsNotExist(statErr) {
				break
			}
			time.Sleep(5 * time.Millisecond)
		}
		fb3.mu.Lock()
		lo := fb3.loggedOut
		fb3.mu.Unlock()
		if !lo {
			t.Error("async Logout over tsnet did not invoke backend.Logout")
		}
		if _, err := os.Stat(stateFile); !os.IsNotExist(err) {
			t.Errorf("async Logout over tsnet did not remove state file (err=%v)", err)
		}
	})
}

func TestManagerRefreshesHostServeOnTransitionsAndCloseHonorsCtx(t *testing.T) {
	var hostServeMu sync.Mutex
	hostServe := "https://serve1.tail1234.ts.net"

	m := NewManager(ManagerOptions{
		StateDir:   filepath.Join(t.TempDir(), "tsnet"),
		OSHostname: "box",
		ListenPort: 6123,
		Logger:     slog.New(slog.NewTextHandler(io.Discard, nil)),
		NewBackend: func(opts BackendOptions) Backend {
			fb := newFakeBackend(opts)
			fb.snap = BackendSnapshot{
				BackendState: "NeedsLogin",
				AuthURL:      "https://login.example.com/a",
			}
			return fb
		},
		DetectHostServe: func(context.Context, int) string {
			hostServeMu.Lock()
			defer hostServeMu.Unlock()
			return hostServe
		},
	})
	defer func() { _ = m.Close(context.Background()) }()

	m.Start(context.Background(), Config{Enabled: false})
	if got := m.Status().HostTailscaleServeURL; got != "https://serve1.tail1234.ts.net" {
		t.Fatalf("initial HostTailscaleServeURL = %q", got)
	}

	hostServeMu.Lock()
	hostServe = "https://serve2.tail1234.ts.net"
	hostServeMu.Unlock()

	m.ApplyConfig(context.Background(), Config{Enabled: true})
	st := waitForState(t, m, StateNeedsLogin)
	if st.HostTailscaleServeURL != "https://serve2.tail1234.ts.net" || st.CanonicalURL != "https://serve2.tail1234.ts.net" {
		t.Errorf("transition did not refresh HostTailscaleServeURL: %+v", st)
	}

	// Close honors an already-expired context without blocking.
	expiredCtx, cancel := context.WithCancel(context.Background())
	cancel()
	_ = m.Close(expiredCtx)
}

func TestManagerInstanceNameDefaultAndLiveSafety(t *testing.T) {
	t.Run("prefers InstanceName at init and updates while off and pre-enrollment", func(t *testing.T) {
		stateDir := filepath.Join(t.TempDir(), "tsnet")
		var changes []Status
		var mu sync.Mutex

		m := NewManager(ManagerOptions{
			StateDir:        stateDir,
			OSHostname:      "hk-dev-ws-sahil-03.local",
			InstanceName:    "ws-03",
			Logger:          slog.New(slog.NewTextHandler(io.Discard, nil)),
			DetectHostServe: func(context.Context, int) string { return "" },
		})
		defer func() { _ = m.Close(context.Background()) }()

		m.OnStatusChange(func(st Status) {
			mu.Lock()
			changes = append(changes, st)
			mu.Unlock()
		})

		m.Start(context.Background(), Config{Enabled: false})
		if got := m.Status().DesiredHostname; got != "hk-ws-03" {
			t.Fatalf("initial DesiredHostname = %q, want hk-ws-03", got)
		}

		// Live update before enrollment emits new off status with updated default.
		m.SetInstanceName("studio-box")
		if got := m.Status().DesiredHostname; got != "hk-studio-box" {
			t.Fatalf("after SetInstanceName DesiredHostname = %q, want hk-studio-box", got)
		}

		// Clearing instance_name falls back to OS hostname.
		m.SetInstanceName("")
		if got := m.Status().DesiredHostname; got != "hk-hk-dev-ws-sahil-03" {
			t.Fatalf("after clearing InstanceName DesiredHostname = %q, want hk-hk-dev-ws-sahil-03", got)
		}

		mu.Lock()
		count := len(changes)
		mu.Unlock()
		if count < 2 {
			t.Errorf("OnStatusChange emitted %d updates, want >= 2", count)
		}
	})

	t.Run("never renames while running or when enrolled state exists", func(t *testing.T) {
		stateDir := filepath.Join(t.TempDir(), "tsnet")
		var fb *fakeBackend
		m := NewManager(ManagerOptions{
			StateDir:     stateDir,
			OSHostname:   "box.local",
			InstanceName: "ws-03",
			Logger:       slog.New(slog.NewTextHandler(io.Discard, nil)),
			NewBackend: func(opts BackendOptions) Backend {
				fb = newFakeBackend(opts)
				fb.snap = BackendSnapshot{
					BackendState: "Running",
					FQDN:         "hk-ws-03.tail1234.ts.net.",
					CertDomains:  []string{"hk-ws-03.tail1234.ts.net"},
				}
				return fb
			},
			DetectHostServe: func(context.Context, int) string { return "" },
		})
		defer func() { _ = m.Close(context.Background()) }()

		m.Start(context.Background(), Config{Enabled: true})
		st := waitForState(t, m, StateReady)
		if st.DesiredHostname != "hk-ws-03" {
			t.Fatalf("Ready DesiredHostname = %q, want hk-ws-03", st.DesiredHostname)
		}

		// Editing instance_name while running must be a strict no-op.
		m.SetInstanceName("other-name")
		fb.mu.Lock()
		calls := append([]string(nil), fb.setHostCalls...)
		fb.mu.Unlock()
		if len(calls) != 0 {
			t.Fatalf("SetInstanceName while running called SetHostname(%v), want none", calls)
		}
		if got := m.Status().DesiredHostname; got != "hk-ws-03" {
			t.Fatalf("DesiredHostname changed while running to %q, want hk-ws-03", got)
		}

		// Turn off, write enrolled tailscaled.state, and verify SetInstanceName is still a no-op.
		if err := os.WriteFile(filepath.Join(stateDir, "tailscaled.state"), []byte("enrolled"), 0o600); err != nil {
			t.Fatal(err)
		}
		m.ApplyConfig(context.Background(), Config{Enabled: false})
		m.SetInstanceName("other-name")
		if got := m.Status().DesiredHostname; got != "hk-ws-03" {
			t.Fatalf("DesiredHostname changed with enrolled state to %q, want hk-ws-03", got)
		}
	})
}

func TestManagerDialContextAndCanDial(t *testing.T) {
	t.Run("nil manager returns false and error", func(t *testing.T) {
		var m *Manager
		if m.CanDial() {
			t.Fatal("nil Manager.CanDial() = true, want false")
		}
		if _, err := m.DialContext(context.Background(), "tcp", "hk-peer.tail1234.ts.net:443"); !errors.Is(err, ErrDisabled) {
			t.Fatalf("nil Manager.DialContext err = %v, want ErrDisabled", err)
		}
	})

	t.Run("StateOff and StateWaitingCert refuse dialing, StateReady dials without holding m.mu", func(t *testing.T) {
		certGate := make(chan struct{})
		var fb *fakeBackend
		var m *Manager

		m = NewManager(ManagerOptions{
			StateDir:   filepath.Join(t.TempDir(), "tsnet"),
			OSHostname: "box",
			Logger:     slog.New(slog.NewTextHandler(io.Discard, nil)),
			NewBackend: func(opts BackendOptions) Backend {
				fb = newFakeBackend(opts)
				fb.certGate = certGate
				fb.snap = BackendSnapshot{
					BackendState: "Running",
					FQDN:         "hk-box.tail1234.ts.net.",
					CertDomains:  []string{"hk-box.tail1234.ts.net"},
				}
				fb.dialFn = func(ctx context.Context, network, addr string) (net.Conn, error) {
					// Calling m.Status() acquires m.mu.RLock(); calling m.mu.Lock() proves
					// m.mu is not read-locked while backend.Dial executes.
					if !m.mu.TryLock() {
						t.Error("Manager.mu is still held during backend.Dial")
					} else {
						m.mu.Unlock()
					}
					c1, c2 := net.Pipe()
					_ = c2.Close()
					return c1, nil
				}
				return fb
			},
			DetectHostServe: func(context.Context, int) string { return "" },
		})
		defer func() { _ = m.Close(context.Background()) }()

		// StateOff: CanDial false, DialContext errors without calling backend.Dial.
		m.Start(context.Background(), Config{Enabled: false})
		if m.CanDial() {
			t.Fatal("CanDial() in StateOff = true, want false")
		}
		if _, err := m.DialContext(context.Background(), "tcp", "hk-peer.tail1234.ts.net:443"); !errors.Is(err, ErrDisabled) {
			t.Fatalf("DialContext in StateOff err = %v, want ErrDisabled", err)
		}

		// Enable -> StateWaitingCert: CanDial false, DialContext returns ErrNotReady.
		m.ApplyConfig(context.Background(), Config{Enabled: true})
		waitForState(t, m, StateWaitingCert)
		if m.CanDial() {
			t.Fatal("CanDial() in StateWaitingCert = true, want false")
		}
		if _, err := m.DialContext(context.Background(), "tcp", "hk-peer.tail1234.ts.net:443"); !errors.Is(err, ErrNotReady) {
			t.Fatalf("DialContext in StateWaitingCert err = %v, want ErrNotReady", err)
		}
		fb.mu.Lock()
		callsBeforeReady := len(fb.dialCalls)
		fb.mu.Unlock()
		if callsBeforeReady != 0 {
			t.Fatalf("backend.Dial called %d times before StateReady, want 0", callsBeforeReady)
		}

		// Unblock cert -> StateReady: CanDial true, DialContext invokes backend.Dial.
		close(certGate)
		waitForState(t, m, StateReady)
		if !m.CanDial() {
			t.Fatal("CanDial() in StateReady = false, want true")
		}
		conn, err := m.DialContext(context.Background(), "tcp", "hk-peer.tail1234.ts.net:443")
		if err != nil {
			t.Fatalf("DialContext in StateReady err = %v", err)
		}
		_ = conn.Close()

		fb.mu.Lock()
		callsAfterReady := append([]string(nil), fb.dialCalls...)
		fb.mu.Unlock()
		if !reflect.DeepEqual(callsAfterReady, []string{"tcp:hk-peer.tail1234.ts.net:443"}) {
			t.Fatalf("dialCalls = %v, want [tcp:hk-peer.tail1234.ts.net:443]", callsAfterReady)
		}

		// Close -> CanDial false, DialContext returns ErrDisabled.
		if err := m.Close(context.Background()); err != nil {
			t.Fatalf("Close: %v", err)
		}
		if m.CanDial() {
			t.Fatal("CanDial() after Close = true, want false")
		}
		if _, err := m.DialContext(context.Background(), "tcp", "hk-peer.tail1234.ts.net:443"); !errors.Is(err, ErrDisabled) {
			t.Fatalf("DialContext after Close err = %v, want ErrDisabled", err)
		}
	})
}

func TestManagerRenameAndApplyConfigClearPrematureHostnameSuffixed(t *testing.T) {
	t.Run("Rename over tsnet clears HostnameSuffixed before eval and sets it only on suffixed control-plane snapshot", func(t *testing.T) {
		var fb *fakeBackend
		var mu sync.Mutex
		var history []Status

		mux := http.NewServeMux()
		var mgr *Manager
		var immediate Status
		var renameErr error
		mux.HandleFunc("/rename-suffixed", func(w http.ResponseWriter, r *http.Request) {
			immediate, renameErr = mgr.Rename(r.Context(), "hk-build-02")
			w.WriteHeader(http.StatusOK)
		})

		mgr = NewManager(ManagerOptions{
			StateDir:   filepath.Join(t.TempDir(), "tsnet"),
			OSHostname: "aws-02",
			Router:     mux,
			Logger:     slog.New(slog.NewTextHandler(io.Discard, nil)),
			NewBackend: func(opts BackendOptions) Backend {
				fb = newFakeBackend(opts)
				fb.whoisResp = &CallerIdentity{UserID: 100, LoginName: "alice@example.com"}
				fb.snap = BackendSnapshot{
					BackendState: "Running",
					FQDN:         "hk-aws-02.tail1234.ts.net.",
					Tailnet:      "tail1234.ts.net",
					CertDomains:  []string{"hk-aws-02.tail1234.ts.net"},
					SelfUserID:   100,
					Account:      "alice@example.com",
				}
				return fb
			},
			DetectHostServe: func(context.Context, int) string { return "" },
		})
		defer func() { _ = mgr.Close(context.Background()) }()

		mgr.OnStatusChange(func(st Status) {
			mu.Lock()
			history = append(history, st)
			mu.Unlock()
		})

		mgr.Start(context.Background(), Config{Enabled: true})
		waitForState(t, mgr, StateReady)

		client := &http.Client{
			Transport: &http.Transport{
				DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
					fb.mu.Lock()
					ln := fb.listeners[len(fb.listeners)-1]
					fb.mu.Unlock()
					c1, c2 := net.Pipe()
					ln.conns <- c2
					return c1, nil
				},
			},
		}
		resp, err := client.Post("http://tsnet.local/rename-suffixed", "application/json", nil)
		if err != nil {
			t.Fatalf("POST /rename-suffixed: %v", err)
		}
		_ = resp.Body.Close()
		if renameErr != nil {
			t.Fatalf("Rename err = %v", renameErr)
		}
		if immediate.DesiredHostname != "hk-build-02" {
			t.Errorf("immediate DesiredHostname = %q, want hk-build-02", immediate.DesiredHostname)
		}
		if immediate.HostnameSuffixed {
			t.Errorf("immediate HostnameSuffixed = true, want false before control-plane evaluation")
		}

		// Wait for deferred evaluation to reach Ready with hk-build-02.
		deadline := time.Now().Add(2 * time.Second)
		for time.Now().Before(deadline) && mgr.Status().FQDN != "hk-build-02.tail1234.ts.net" {
			time.Sleep(5 * time.Millisecond)
		}
		if got := mgr.Status(); got.FQDN != "hk-build-02.tail1234.ts.net" || got.HostnameSuffixed {
			t.Fatalf("post-rename non-suffixed status = %+v", got)
		}

		// Simulate Tailscale control plane assigning a suffixed hostname.
		fb.setSnap(BackendSnapshot{
			BackendState: "Running",
			FQDN:         "hk-build-02-1.tail1234.ts.net.",
			Tailnet:      "tail1234.ts.net",
			CertDomains:  []string{"hk-build-02-1.tail1234.ts.net"},
			SelfUserID:   100,
			Account:      "alice@example.com",
		})
		deadline = time.Now().Add(2 * time.Second)
		for time.Now().Before(deadline) && !mgr.Status().HostnameSuffixed {
			time.Sleep(5 * time.Millisecond)
		}
		if got := mgr.Status(); !got.HostnameSuffixed || got.AssignedHostname != "hk-build-02-1" {
			t.Fatalf("suffixed snapshot status = %+v, want HostnameSuffixed=true AssignedHostname=hk-build-02-1", got)
		}

		// Applying a new rename must clear HostnameSuffixed immediately (before eval).
		mu.Lock()
		history = nil
		mu.Unlock()
		mgr.ApplyConfig(context.Background(), Config{Enabled: true, Hostname: "hk-build-03"})
		mu.Lock()
		first := history[0]
		mu.Unlock()
		if first.DesiredHostname != "hk-build-03" || first.HostnameSuffixed {
			t.Errorf("first ApplyConfig transition = %+v, want DesiredHostname=hk-build-03 HostnameSuffixed=false", first)
		}
	})
}
