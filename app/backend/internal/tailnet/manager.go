package tailnet

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const (
	defaultCertTimeout     = 90 * time.Second
	defaultShutdownTimeout = 5 * time.Second
	defaultLoginWait       = 2 * time.Second
	statusQueryTimeout     = 5 * time.Second

	adminMachinesURL = "https://login.tailscale.com/admin/machines"
	adminDNSURL      = "https://login.tailscale.com/admin/dns"
)

// BackendOptions configures a Backend instance before Start.
type BackendOptions struct {
	StateDir   string
	Hostname   string
	ControlURL string
	AuthKey    string // one-shot only; never persisted or logged
}

// BackendSnapshot captures the raw node state fetched from LocalClient.
type BackendSnapshot struct {
	BackendState       string
	AuthURL            string
	FQDN               string
	Tailnet            string
	Account            string
	SelfUserID         int64
	Tagged             bool
	CertDomains        []string
	TailnetLockEnabled bool
	NodeKeySigned      bool
	LockNodeKey        string
}

// BusEvent notifies Manager of IPN state, interactive login URL, or error
// changes from WatchBus.
type BusEvent struct {
	BackendState string
	BrowseToURL  string
	ErrMessage   string
	SelfChanged  bool
}

// Backend abstracts *tsnet.Server + *local.Client so Manager can be unit-tested
// without a live Tailscale network.
type Backend interface {
	Start(ctx context.Context) error
	WatchBus(ctx context.Context) (<-chan BusEvent, error)
	Status(ctx context.Context) (BackendSnapshot, error)
	StartLoginInteractive(ctx context.Context) error
	SetHostname(ctx context.Context, hostname string) error
	EnsureCert(ctx context.Context, fqdn string) error
	ListenTLS(network, addr string) (net.Listener, error)
	Dial(ctx context.Context, network, addr string) (net.Conn, error)
	WhoIs(ctx context.Context, remoteAddr string) (*CallerIdentity, error)
	Logout(ctx context.Context) error
	Close() error
}

// ManagerOptions configures a tailnet Manager.
type ManagerOptions struct {
	StateDir        string
	OSHostname      string
	InstanceName    string
	ListenPort      int
	Router          http.Handler
	Logger          *slog.Logger
	NewBackend      func(BackendOptions) Backend
	DetectHostServe func(ctx context.Context, listenPort int) string
	CertTimeout     time.Duration
	ShutdownTimeout time.Duration
	LoginWait       time.Duration
}

type evalRequest struct {
	done chan struct{}
}

type detachedSupervisor struct {
	cancel  context.CancelFunc
	done    chan struct{}
	srv     *http.Server
	backend Backend
}

// Manager owns the embedded tsnet lifecycle, WhoIs-guarded HTTPS server,
// cert-gated state machine, and status broadcasts.
type Manager struct {
	stateDir        string
	osHostname      string
	defaultHostname string
	listenPort      int
	router          http.Handler
	logger          *slog.Logger
	newBackend      func(BackendOptions) Backend
	detectHostServe func(ctx context.Context, listenPort int) string
	certTimeout     time.Duration
	shutdownTimeout time.Duration
	loginWait       time.Duration

	// opMu serializes lifecycle mutations (Start, ApplyConfig, Login, Logout,
	// Rename, Retry, Close).
	opMu sync.Mutex

	// teardownWG tracks detached post-request teardowns/evals so Close(ctx)
	// waits for them within its deadline.
	teardownWG sync.WaitGroup

	// mu guards status, config, active run generation, and callback pointers.
	// Never hold mu while invoking onStatusChange or blocking on Backend.
	mu              sync.RWMutex
	rootCtx         context.Context
	cfg             Config
	status          Status
	self            SelfIdentity
	hostServeURL    string
	onStatusChange  func(Status)
	statusNotifyCh  chan struct{}
	pendingTeardown chan struct{}
	closed          bool

	runGen      uint64
	runCancel   context.CancelFunc
	runDone     chan struct{}
	evalCh      chan evalRequest
	backend     Backend
	tlsServer   *http.Server
	servingFQDN string
}

// NewManager constructs a Manager in StateOff. Call Start to initialize host
// coexistence probing and optionally bring tsnet online.
func NewManager(opts ManagerOptions) *Manager {
	logger := opts.Logger
	if logger == nil {
		logger = slog.Default()
	}
	newBackend := opts.NewBackend
	if newBackend == nil {
		newBackend = func(bo BackendOptions) Backend {
			return newTSNetBackend(bo, logger)
		}
	}
	detect := opts.DetectHostServe
	if detect == nil {
		detect = DetectHostTailscaleServe
	}
	certTimeout := opts.CertTimeout
	if certTimeout <= 0 {
		certTimeout = defaultCertTimeout
	}
	shutdownTimeout := opts.ShutdownTimeout
	if shutdownTimeout <= 0 {
		shutdownTimeout = defaultShutdownTimeout
	}
	loginWait := opts.LoginWait
	if loginWait <= 0 {
		loginWait = defaultLoginWait
	}
	defaultHost := DefaultHostnameFrom(opts.InstanceName, opts.OSHostname)
	return &Manager{
		stateDir:        opts.StateDir,
		osHostname:      opts.OSHostname,
		defaultHostname: defaultHost,
		listenPort:      opts.ListenPort,
		router:          opts.Router,
		logger:          logger,
		newBackend:      newBackend,
		detectHostServe: detect,
		certTimeout:     certTimeout,
		shutdownTimeout: shutdownTimeout,
		loginWait:       loginWait,
		status: Status{
			State:           StateOff,
			Enabled:         false,
			DesiredHostname: defaultHost,
		},
	}
}

// OnStatusChange registers a callback invoked whenever Status changes.
func (m *Manager) OnStatusChange(fn func(Status)) {
	m.mu.Lock()
	m.onStatusChange = fn
	m.mu.Unlock()
}

// Status returns the current immutable Status snapshot.
func (m *Manager) Status() Status {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.status
}

// MCPAllowedOrigins returns ["https://<fqdn>:443"] while State == StateReady,
// or nil otherwise. Safe for concurrent reads from the /mcp OriginPolicy.
func (m *Manager) MCPAllowedOrigins() []string {
	st := m.Status()
	if st.State != StateReady || st.FQDN == "" {
		return nil
	}
	return []string{"https://" + net.JoinHostPort(st.FQDN, "443")}
}

func (m *Manager) dialBackend() (Backend, error) {
	m.mu.RLock()
	closed := m.closed
	enabled := m.cfg.Enabled
	state := m.status.State
	backend := m.backend
	m.mu.RUnlock()

	if closed || !enabled {
		return nil, ErrDisabled
	}
	if state != StateReady || backend == nil {
		return nil, ErrNotReady
	}
	return backend, nil
}

// CanDial reports whether embedded tsnet is ready for outbound dialing.
func (m *Manager) CanDial() bool {
	if m == nil {
		return false
	}
	_, err := m.dialBackend()
	return err == nil
}

// DialContext dials network/addr through the embedded tsnet backend without
// holding Manager's mutex during the dial.
func (m *Manager) DialContext(ctx context.Context, network, addr string) (net.Conn, error) {
	if m == nil {
		return nil, ErrDisabled
	}
	backend, err := m.dialBackend()
	if err != nil {
		return nil, err
	}
	if ctx == nil {
		ctx = context.Background()
	}
	return backend.Dial(ctx, network, addr)
}

// SetInstanceName updates the derived default hostname while tsnet is off
// and not yet enrolled. When tsnet is enabled, running, or has existing
// enrolled state in stateDir, it is a strict no-op so instance_name edits never
// silently rename an active or enrolled tailnet node.
func (m *Manager) SetInstanceName(instanceName string) {
	m.opMu.Lock()
	defer m.opMu.Unlock()

	if hasEnrolledState(m.stateDir) {
		return
	}

	m.mu.Lock()
	if m.closed || m.cfg.Enabled || !isDoneClosed(m.runDone) || m.status.State != StateOff {
		m.mu.Unlock()
		return
	}
	nextDefault := DefaultHostnameFrom(instanceName, m.osHostname)
	if nextDefault == m.defaultHostname {
		m.mu.Unlock()
		return
	}
	m.defaultHostname = nextDefault
	committed, cb, changed := m.commitStatusLocked(m.offStatusLocked())
	m.mu.Unlock()
	if changed && cb != nil {
		cb(committed)
	}
}

// Start initializes the manager with ctx and initial cfg. Host `tailscale serve`
// probing runs best-effort; if cfg.Enabled is true, tsnet starts asynchronously
// so daemon startup never blocks or fails if Tailscale is unreachable.
func (m *Manager) Start(ctx context.Context, cfg Config) {
	if ctx == nil {
		ctx = context.Background()
	}
	hostServe := m.detectHostServe(ctx, m.listenPort)

	m.opMu.Lock()
	defer m.opMu.Unlock()

	m.mu.Lock()
	m.rootCtx = ctx
	m.hostServeURL = hostServe
	m.cfg = cfg
	committed, cb, changed := m.commitStatusLocked(m.offStatusLocked())
	closed := m.closed
	m.mu.Unlock()
	if changed && cb != nil {
		cb(committed)
	}

	if cfg.Enabled && !closed {
		m.startSupervisorLocked("")
	}
}

// ApplyConfig reconciles live settings changes without dropping tmux sessions
// or restarting the daemon.
func (m *Manager) ApplyConfig(ctx context.Context, cfg Config) {
	if ctx == nil {
		ctx = context.Background()
	}
	m.opMu.Lock()
	defer m.opMu.Unlock()

	m.mu.RLock()
	if m.closed {
		m.mu.RUnlock()
		return
	}
	prev := m.cfg
	running := !isDoneClosed(m.runDone)
	m.mu.RUnlock()

	reqDone, fromTsnet := tsnetRequestDone(ctx)

	if !cfg.Enabled {
		hostServe := m.detectHostServe(ctx, m.listenPort)
		if fromTsnet {
			d := m.detachSupervisorLocked()
			m.scheduleAfterRequest(reqDone, func() {
				m.finishDetached(context.Background(), d)
			})
		} else {
			m.stopSupervisorLocked(ctx)
		}
		m.mu.Lock()
		m.hostServeURL = hostServe
		m.cfg = cfg
		m.self = SelfIdentity{}
		committed, cb, changed := m.commitStatusLocked(m.offStatusLocked())
		m.mu.Unlock()
		if changed && cb != nil {
			cb(committed)
		}
		return
	}

	if !prev.Enabled || !running {
		m.mu.Lock()
		m.cfg = cfg
		m.mu.Unlock()
		m.startSupervisorLocked("")
		return
	}

	if cfg.ControlURL != prev.ControlURL {
		if fromTsnet {
			d := m.detachSupervisorLocked()
			m.scheduleAfterRequest(reqDone, func() {
				m.finishDetached(context.Background(), d)
			})
		} else {
			m.stopSupervisorLocked(ctx)
		}
		m.mu.Lock()
		m.cfg = cfg
		m.self = SelfIdentity{}
		m.mu.Unlock()
		m.startSupervisorLocked("")
		return
	}

	prevDesired := effectiveHostname(prev.Hostname, m.defaultHostname)
	desired := effectiveHostname(cfg.Hostname, m.defaultHostname)
	hostnameChanged := desired != prevDesired

	m.mu.Lock()
	m.cfg = cfg
	cur := m.status
	cur.AllowTailnetMembers = cfg.AllowTailnetMembers
	cur.DesiredHostname = desired
	if cur.AssignedHostname != "" {
		cur.HostnameSuffixed = cur.AssignedHostname != desired
	}
	committed, cb, changed := m.commitStatusLocked(cur)
	backend := m.backend
	evalCh := m.evalCh
	runDone := m.runDone
	m.mu.Unlock()
	if changed && cb != nil {
		cb(committed)
	}

	if hostnameChanged && backend != nil {
		_ = backend.SetHostname(ctx, desired)
		if fromTsnet {
			m.scheduleAfterRequest(reqDone, func() {
				m.triggerEval(context.Background(), evalCh, runDone)
			})
		} else {
			m.triggerEval(ctx, evalCh, runDone)
		}
	}
}

// Login triggers interactive login or restarts with a one-shot authKey (which
// is never persisted to config or logged). Returns ErrDisabled when off.
func (m *Manager) Login(ctx context.Context, authKey string) (Status, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	m.opMu.Lock()
	defer m.opMu.Unlock()

	m.mu.RLock()
	enabled := m.cfg.Enabled
	backend := m.backend
	runDone := m.runDone
	evalCh := m.evalCh
	st := m.status
	m.mu.RUnlock()

	if !enabled {
		return st, ErrDisabled
	}

	reqDone, fromTsnet := tsnetRequestDone(ctx)
	waitCh := m.registerStatusWaiter()
	if authKey != "" || isDoneClosed(runDone) || st.State == StateError || st.State == StateOff {
		if fromTsnet {
			d := m.detachSupervisorLocked()
			m.scheduleAfterRequest(reqDone, func() {
				m.finishDetached(context.Background(), d)
			})
			m.startSupervisorLocked(authKey)
			return m.Status(), nil
		}
		m.stopSupervisorLocked(ctx)
		m.startSupervisorLocked(authKey)
	} else if backend != nil {
		_ = backend.StartLoginInteractive(ctx)
		if fromTsnet {
			m.scheduleAfterRequest(reqDone, func() {
				m.triggerEval(context.Background(), evalCh, runDone)
			})
			return m.Status(), nil
		}
		m.triggerEval(ctx, evalCh, runDone)
	}

	m.waitForLoginFeedback(ctx, waitCh)
	return m.Status(), nil
}

// Logout signs out of the tailnet, stops the tsnet server, clears enrolled node
// state in stateDir, and transitions to StateOff.
func (m *Manager) Logout(ctx context.Context) (Status, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	m.opMu.Lock()
	defer m.opMu.Unlock()

	hostServe := m.detectHostServe(ctx, m.listenPort)
	reqDone, fromTsnet := tsnetRequestDone(ctx)

	if fromTsnet {
		d := m.detachSupervisorLocked()
		stateDir := m.stateDir
		m.scheduleAfterRequest(reqDone, func() {
			if d.backend != nil {
				logoutCtx, cancel := context.WithTimeout(context.Background(), m.shutdownTimeout)
				if err := d.backend.Logout(logoutCtx); err != nil {
					m.logger.Warn("tailnet logout error", "err", err)
				}
				cancel()
			}
			m.finishDetached(context.Background(), d)
			if stateDir != "" {
				if err := clearStateDir(stateDir); err != nil {
					m.logger.Warn("tailnet state cleanup failed", "dir", stateDir, "err", err)
				}
			}
		})
	} else {
		m.mu.RLock()
		backend := m.backend
		m.mu.RUnlock()

		if backend != nil {
			logoutCtx, cancel := context.WithTimeout(ctx, m.shutdownTimeout)
			if err := backend.Logout(logoutCtx); err != nil {
				m.logger.Warn("tailnet logout error", "err", err)
			}
			cancel()
		}

		m.stopSupervisorLocked(ctx)

		if m.stateDir != "" {
			if err := clearStateDir(m.stateDir); err != nil {
				m.logger.Warn("tailnet state cleanup failed", "dir", m.stateDir, "err", err)
			}
		}
	}

	m.mu.Lock()
	m.hostServeURL = hostServe
	m.cfg.Enabled = false
	m.self = SelfIdentity{}
	committed, cb, changed := m.commitStatusLocked(m.offStatusLocked())
	m.mu.Unlock()
	if changed && cb != nil {
		cb(committed)
	}
	return m.Status(), nil
}

// Rename updates the desired hostname (empty reverts to the derived default),
// applies it live when enabled, and returns the resulting Status.
func (m *Manager) Rename(ctx context.Context, hostname string) (Status, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if hostname != "" {
		if msg := ValidateHostname(hostname); msg != "" {
			return m.Status(), errors.New(msg)
		}
	}

	m.opMu.Lock()
	defer m.opMu.Unlock()

	m.mu.Lock()
	m.cfg.Hostname = hostname
	desired := effectiveHostname(hostname, m.defaultHostname)
	cur := m.status
	cur.DesiredHostname = desired
	if cur.AssignedHostname != "" {
		cur.HostnameSuffixed = cur.AssignedHostname != desired
	}
	committed, cb, changed := m.commitStatusLocked(cur)
	enabled := m.cfg.Enabled
	backend := m.backend
	evalCh := m.evalCh
	runDone := m.runDone
	m.mu.Unlock()
	if changed && cb != nil {
		cb(committed)
	}

	if !enabled || backend == nil {
		return m.Status(), nil
	}

	if err := backend.SetHostname(ctx, desired); err != nil {
		return m.Status(), err
	}
	if reqDone, fromTsnet := tsnetRequestDone(ctx); fromTsnet {
		m.scheduleAfterRequest(reqDone, func() {
			m.triggerEval(context.Background(), evalCh, runDone)
		})
		return m.Status(), nil
	}
	m.triggerEval(ctx, evalCh, runDone)
	return m.Status(), nil
}

// Retry re-evaluates readiness/cert provisioning or restarts a halted backend.
// Returns ErrDisabled when off.
func (m *Manager) Retry(ctx context.Context) (Status, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	m.opMu.Lock()
	defer m.opMu.Unlock()

	m.mu.RLock()
	enabled := m.cfg.Enabled
	st := m.status
	runDone := m.runDone
	evalCh := m.evalCh
	m.mu.RUnlock()

	if !enabled {
		return st, ErrDisabled
	}

	if isDoneClosed(runDone) {
		m.startSupervisorLocked("")
		return m.Status(), nil
	}

	if reqDone, fromTsnet := tsnetRequestDone(ctx); fromTsnet {
		m.scheduleAfterRequest(reqDone, func() {
			m.triggerEval(context.Background(), evalCh, runDone)
		})
		return m.Status(), nil
	}

	m.triggerEval(ctx, evalCh, runDone)
	return m.Status(), nil
}

// Close gracefully stops the TLS listener, tsnet backend, and any pending
// post-request teardowns, honoring ctx's deadline.
func (m *Manager) Close(ctx context.Context) error {
	if ctx == nil {
		ctx = context.Background()
	}
	m.opMu.Lock()
	defer m.opMu.Unlock()

	m.mu.Lock()
	m.closed = true
	m.mu.Unlock()

	m.stopSupervisorLocked(ctx)

	wgDone := make(chan struct{})
	go func() {
		m.teardownWG.Wait()
		close(wgDone)
	}()
	select {
	case <-wgDone:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (m *Manager) startSupervisorLocked(authKey string) {
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return
	}
	root := m.rootCtx
	if root == nil {
		root = context.Background()
	}
	m.runGen++
	gen := m.runGen
	runCtx, runCancel := context.WithCancel(root)
	runDone := make(chan struct{})
	evalCh := make(chan evalRequest, 8)
	waitTeardown := m.pendingTeardown
	m.runCancel = runCancel
	m.runDone = runDone
	m.evalCh = evalCh
	cfg := m.cfg
	desired := effectiveHostname(cfg.Hostname, m.defaultHostname)
	starting := Status{
		State:                 StateStarting,
		Enabled:               true,
		DesiredHostname:       desired,
		AllowTailnetMembers:   cfg.AllowTailnetMembers,
		HostTailscaleServeURL: m.hostServeURL,
	}
	committed, cb, changed := m.commitStatusLocked(starting)
	m.mu.Unlock()

	if changed && cb != nil {
		cb(committed)
	}

	go m.runSupervisor(gen, runCtx, runDone, waitTeardown, evalCh, cfg, authKey)
}

func (m *Manager) detachSupervisorLocked() detachedSupervisor {
	m.mu.Lock()
	m.runGen++
	d := detachedSupervisor{
		cancel:  m.runCancel,
		done:    m.runDone,
		srv:     m.tlsServer,
		backend: m.backend,
	}
	m.runCancel = nil
	m.runDone = nil
	m.evalCh = nil
	m.tlsServer = nil
	m.servingFQDN = ""
	m.backend = nil
	m.mu.Unlock()
	return d
}

func (m *Manager) stopSupervisorLocked(ctx context.Context) {
	d := m.detachSupervisorLocked()
	m.finishDetached(ctx, d)
}

func (m *Manager) finishDetached(ctx context.Context, d detachedSupervisor) {
	if ctx == nil {
		ctx = context.Background()
	}
	if d.cancel != nil {
		d.cancel()
	}
	if d.srv != nil {
		shCtx, shCancel := context.WithTimeout(ctx, m.shutdownTimeout)
		_ = d.srv.Shutdown(shCtx)
		shCancel()
	}
	if d.backend != nil {
		_ = d.backend.Close()
	}
	if d.done != nil {
		select {
		case <-d.done:
		case <-ctx.Done():
		}
	}
}

func (m *Manager) scheduleAfterRequest(reqDone <-chan struct{}, fn func()) {
	m.mu.Lock()
	prev := m.pendingTeardown
	next := make(chan struct{})
	m.pendingTeardown = next
	root := m.rootCtx
	if root == nil {
		root = context.Background()
	}
	m.mu.Unlock()

	m.teardownWG.Add(1)
	go func() {
		defer m.teardownWG.Done()
		defer close(next)

		if prev != nil {
			select {
			case <-prev:
			case <-root.Done():
			}
		}

		timer := time.NewTimer(m.shutdownTimeout)
		select {
		case <-reqDone:
			timer.Stop()
		case <-timer.C:
		case <-root.Done():
			timer.Stop()
		}
		fn()
	}()
}

func (m *Manager) runSupervisor(
	gen uint64,
	runCtx context.Context,
	runDone chan struct{},
	waitTeardown <-chan struct{},
	evalCh chan evalRequest,
	cfg Config,
	authKey string,
) {
	defer close(runDone)

	if waitTeardown != nil {
		select {
		case <-waitTeardown:
		case <-runCtx.Done():
			return
		}
	}

	if m.stateDir == "" {
		m.publishIfCurrent(gen, Status{
			State:   StateError,
			Enabled: true,
			Error:   "tsnet state directory is not configured",
			Hint:    "Check XDG_STATE_HOME / HOME permissions and retry.",
		}, SelfIdentity{})
		return
	}
	if err := os.MkdirAll(m.stateDir, 0o700); err != nil {
		m.publishIfCurrent(gen, Status{
			State:   StateError,
			Enabled: true,
			Error:   "failed to create tsnet state directory: " + err.Error(),
			Hint:    "Verify write permissions on the state directory and retry.",
		}, SelfIdentity{})
		return
	}
	_ = os.Chmod(m.stateDir, 0o700)

	desired := effectiveHostname(cfg.Hostname, m.defaultHostname)
	backend := m.newBackend(BackendOptions{
		StateDir:   m.stateDir,
		Hostname:   desired,
		ControlURL: cfg.ControlURL,
		AuthKey:    authKey,
	})

	if err := backend.Start(runCtx); err != nil {
		m.publishIfCurrent(gen, Status{
			State:   StateError,
			Enabled: true,
			Error:   "failed to start tsnet: " + err.Error(),
			Hint:    "Check network connectivity and control URL, then retry.",
		}, SelfIdentity{})
		return
	}

	m.mu.Lock()
	if m.runGen != gen {
		m.mu.Unlock()
		_ = backend.Close()
		return
	}
	m.backend = backend
	m.mu.Unlock()

	busCh, err := backend.WatchBus(runCtx)
	if err != nil {
		m.logger.Debug("tailnet WatchBus unavailable", "err", err)
	}

	var lastAuthURL string
	var lastErr string
	m.evaluateBackend(runCtx, gen, backend, &lastAuthURL, &lastErr)

	for {
		select {
		case <-runCtx.Done():
			m.closeTLSIfCurrent(gen)
			return
		case req := <-evalCh:
			m.evaluateBackend(runCtx, gen, backend, &lastAuthURL, &lastErr)
			if req.done != nil {
				close(req.done)
			}
		case ev, ok := <-busCh:
			if !ok {
				busCh = nil
				continue
			}
			if ev.BrowseToURL != "" {
				lastAuthURL = ev.BrowseToURL
			}
			if ev.ErrMessage != "" {
				lastErr = ev.ErrMessage
			}
			m.evaluateBackend(runCtx, gen, backend, &lastAuthURL, &lastErr)
		}
	}
}

func (m *Manager) evaluateBackend(
	runCtx context.Context,
	gen uint64,
	backend Backend,
	lastAuthURL *string,
	lastErr *string,
) {
	if runCtx.Err() != nil || !m.isCurrentGen(gen) {
		return
	}
	hostServe := m.detectHostServe(runCtx, m.listenPort)
	m.setHostServeIfCurrent(gen, hostServe)

	stCtx, cancel := context.WithTimeout(runCtx, statusQueryTimeout)
	snap, err := backend.Status(stCtx)
	cancel()
	if err != nil {
		if runCtx.Err() != nil || !m.isCurrentGen(gen) {
			return
		}
		m.closeTLSIfCurrent(gen)
		m.publishIfCurrent(gen, Status{
			State:   StateError,
			Enabled: true,
			Error:   "failed to query tailnet status: " + err.Error(),
			Hint:    "Retry or check daemon logs for details.",
		}, SelfIdentity{})
		return
	}

	if snap.AuthURL != "" {
		*lastAuthURL = snap.AuthURL
	}

	switch snap.BackendState {
	case "NoState", "Starting", "":
		m.closeTLSIfCurrent(gen)
		m.publishIfCurrent(gen, Status{
			State:   StateStarting,
			Enabled: true,
		}, SelfIdentity{})

	case "NeedsLogin":
		m.closeTLSIfCurrent(gen)
		m.publishIfCurrent(gen, Status{
			State:   StateNeedsLogin,
			Enabled: true,
			AuthURL: *lastAuthURL,
			Hint:    "Sign in to Tailscale to enroll this host.",
		}, SelfIdentity{})

	case "NeedsMachineAuth":
		m.closeTLSIfCurrent(gen)
		if snap.TailnetLockEnabled && !snap.NodeKeySigned {
			m.publishTailnetLock(gen, snap)
			return
		}
		m.publishIfCurrent(gen, Status{
			State:   StateNeedsApproval,
			Enabled: true,
			Hint:    "Approve this device in Tailscale Admin → Machines, then retry.",
			DocsURL: adminMachinesURL,
		}, SelfIdentity{})

	case "Stopped":
		m.closeTLSIfCurrent(gen)
		errText := *lastErr
		if errText == "" {
			errText = "tailscale backend stopped"
		}
		m.publishIfCurrent(gen, Status{
			State:   StateError,
			Enabled: true,
			Error:   errText,
			Hint:    "Retry or sign in again.",
		}, SelfIdentity{})

	case "Running":
		m.evaluateRunning(runCtx, gen, backend, snap)

	default:
		m.closeTLSIfCurrent(gen)
		errText := *lastErr
		if errText == "" {
			errText = fmt.Sprintf("unexpected tailscale backend state: %s", snap.BackendState)
		}
		m.publishIfCurrent(gen, Status{
			State:   StateError,
			Enabled: true,
			Error:   errText,
		}, SelfIdentity{})
	}
}

func (m *Manager) evaluateRunning(runCtx context.Context, gen uint64, backend Backend, snap BackendSnapshot) {
	if snap.TailnetLockEnabled && !snap.NodeKeySigned {
		m.closeTLSIfCurrent(gen)
		m.publishTailnetLock(gen, snap)
		return
	}
	if len(snap.CertDomains) == 0 {
		m.closeTLSIfCurrent(gen)
		m.publishIfCurrent(gen, Status{
			State:   StateError,
			Enabled: true,
			Error:   "HTTPS certificates are not enabled on this tailnet",
			Hint:    "Enable MagicDNS and HTTPS certificates in Tailscale DNS settings, then retry.",
			DocsURL: adminDNSURL,
		}, SelfIdentity{})
		return
	}
	fqdn := strings.TrimSuffix(snap.FQDN, ".")
	if fqdn == "" {
		fqdn = strings.TrimSuffix(snap.CertDomains[0], ".")
	}
	assigned, _, _ := strings.Cut(fqdn, ".")
	tailnet := snap.Tailnet
	if tailnet == "" {
		if _, rest, ok := strings.Cut(fqdn, "."); ok {
			tailnet = rest
		}
	}
	account := snap.Account
	if snap.Tagged && account == "" {
		account = "tagged"
	}
	self := SelfIdentity{
		UserID:    snap.SelfUserID,
		LoginName: account,
		Tagged:    snap.Tagged,
	}
	desired := m.desiredHostname()
	suffixed := assigned != "" && assigned != desired

	m.mu.RLock()
	alreadyServing := m.runGen == gen && m.tlsServer != nil && m.servingFQDN == fqdn
	m.mu.RUnlock()
	if alreadyServing {
		m.publishIfCurrent(gen, Status{
			State:            StateReady,
			Enabled:          true,
			AssignedHostname: assigned,
			HostnameSuffixed: suffixed,
			FQDN:             fqdn,
			URL:              "https://" + fqdn,
			Account:          account,
			Tailnet:          tailnet,
			Tagged:           snap.Tagged,
		}, self)
		return
	}

	// Close any stale listener (e.g., before rename re-provisioning).
	m.closeTLSIfCurrent(gen)

	m.publishIfCurrent(gen, Status{
		State:            StateWaitingCert,
		Enabled:          true,
		AssignedHostname: assigned,
		HostnameSuffixed: suffixed,
		FQDN:             fqdn,
		Account:          account,
		Tailnet:          tailnet,
		Tagged:           snap.Tagged,
		Hint:             "Provisioning Let's Encrypt HTTPS certificate...",
	}, self)

	certCtx, certCancel := context.WithTimeout(runCtx, m.certTimeout)
	certErr := backend.EnsureCert(certCtx, fqdn)
	certCancel()
	if runCtx.Err() != nil || !m.isCurrentGen(gen) {
		return
	}
	if certErr != nil {
		m.publishIfCurrent(gen, Status{
			State:            StateError,
			Enabled:          true,
			AssignedHostname: assigned,
			HostnameSuffixed: suffixed,
			FQDN:             fqdn,
			Account:          account,
			Tailnet:          tailnet,
			Tagged:           snap.Tagged,
			Error:            "failed to provision HTTPS certificate: " + certErr.Error(),
			Hint:             "Enable MagicDNS and HTTPS certificates in Tailscale DNS settings, then retry.",
			DocsURL:          adminDNSURL,
		}, self)
		return
	}

	ln, err := backend.ListenTLS("tcp", ":443")
	if err != nil {
		if runCtx.Err() != nil || !m.isCurrentGen(gen) {
			return
		}
		m.publishIfCurrent(gen, Status{
			State:            StateError,
			Enabled:          true,
			AssignedHostname: assigned,
			HostnameSuffixed: suffixed,
			FQDN:             fqdn,
			Account:          account,
			Tailnet:          tailnet,
			Tagged:           snap.Tagged,
			Error:            "failed to bind tsnet TLS listener: " + err.Error(),
			Hint:             "Retry or check Tailscale DNS / HTTPS settings.",
			DocsURL:          adminDNSURL,
		}, self)
		return
	}

	handler := m.router
	if handler == nil {
		handler = http.NotFoundHandler()
	}
	guarded := WhoIsMiddleware(backend.WhoIs, m.selfIdentity, m.allowMembers, m.logger, handler)
	srv := &http.Server{Handler: guarded}

	m.mu.Lock()
	if m.runGen != gen || runCtx.Err() != nil {
		m.mu.Unlock()
		_ = ln.Close()
		return
	}
	m.tlsServer = srv
	m.servingFQDN = fqdn
	m.mu.Unlock()

	go func() {
		if serveErr := srv.Serve(ln); serveErr != nil && !errors.Is(serveErr, http.ErrServerClosed) {
			m.logger.Warn("tailnet TLS server exited", "err", serveErr)
		}
	}()

	m.publishIfCurrent(gen, Status{
		State:            StateReady,
		Enabled:          true,
		AssignedHostname: assigned,
		HostnameSuffixed: suffixed,
		FQDN:             fqdn,
		URL:              "https://" + fqdn,
		Account:          account,
		Tailnet:          tailnet,
		Tagged:           snap.Tagged,
	}, self)
}

func (m *Manager) publishTailnetLock(gen uint64, snap BackendSnapshot) {
	cmd := "tailscale lock sign <nodekey>"
	if snap.LockNodeKey != "" {
		cmd = "tailscale lock sign " + snap.LockNodeKey
	}
	m.publishIfCurrent(gen, Status{
		State:       StateTailnetLock,
		Enabled:     true,
		LockCommand: cmd,
		Hint:        "Sign this node key with a trusted Tailnet Lock device, then retry.",
	}, SelfIdentity{})
}

func (m *Manager) setHostServeIfCurrent(gen uint64, hostServe string) {
	m.mu.Lock()
	if m.runGen == gen {
		m.hostServeURL = hostServe
	}
	m.mu.Unlock()
}

func (m *Manager) publishIfCurrent(gen uint64, next Status, self SelfIdentity) {
	m.mu.Lock()
	if m.runGen != gen {
		m.mu.Unlock()
		return
	}
	m.self = self
	committed, cb, changed := m.commitStatusLocked(next)
	m.mu.Unlock()
	if changed && cb != nil {
		cb(committed)
	}
}

func (m *Manager) commitStatusLocked(next Status) (Status, func(Status), bool) {
	next.Enabled = m.cfg.Enabled
	next.AllowTailnetMembers = m.cfg.AllowTailnetMembers
	next.DesiredHostname = effectiveHostname(m.cfg.Hostname, m.defaultHostname)
	next.HostTailscaleServeURL = m.hostServeURL
	if next.State == StateReady && next.URL != "" {
		next.CanonicalURL = next.URL
	} else {
		next.CanonicalURL = m.hostServeURL
	}
	if next == m.status {
		return Status{}, nil, false
	}
	m.status = next
	if m.statusNotifyCh != nil {
		close(m.statusNotifyCh)
		m.statusNotifyCh = nil
	}
	return next, m.onStatusChange, true
}

func (m *Manager) offStatusLocked() Status {
	return Status{
		State:                 StateOff,
		Enabled:               false,
		DesiredHostname:       effectiveHostname(m.cfg.Hostname, m.defaultHostname),
		AllowTailnetMembers:   m.cfg.AllowTailnetMembers,
		HostTailscaleServeURL: m.hostServeURL,
	}
}

func (m *Manager) closeTLSIfCurrent(gen uint64) {
	m.mu.Lock()
	if m.runGen != gen || m.tlsServer == nil {
		m.mu.Unlock()
		return
	}
	srv := m.tlsServer
	m.tlsServer = nil
	m.servingFQDN = ""
	m.mu.Unlock()

	shCtx, cancel := context.WithTimeout(context.Background(), m.shutdownTimeout)
	_ = srv.Shutdown(shCtx)
	cancel()
}

func (m *Manager) isCurrentGen(gen uint64) bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.runGen == gen
}

func (m *Manager) desiredHostname() string {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return effectiveHostname(m.cfg.Hostname, m.defaultHostname)
}

func (m *Manager) selfIdentity() SelfIdentity {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.self
}

func (m *Manager) allowMembers() bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.cfg.AllowTailnetMembers
}

func (m *Manager) registerStatusWaiter() <-chan struct{} {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.statusNotifyCh == nil {
		m.statusNotifyCh = make(chan struct{})
	}
	return m.statusNotifyCh
}

func (m *Manager) waitForLoginFeedback(ctx context.Context, ch <-chan struct{}) {
	timer := time.NewTimer(m.loginWait)
	defer timer.Stop()
	for {
		st := m.Status()
		if st.AuthURL != "" || (st.State != StateStarting && st.State != StateNeedsLogin) {
			return
		}
		select {
		case <-ch:
			ch = m.registerStatusWaiter()
		case <-timer.C:
			return
		case <-ctx.Done():
			return
		}
	}
}

func (m *Manager) triggerEval(ctx context.Context, evalCh chan evalRequest, runDone chan struct{}) {
	if evalCh == nil || runDone == nil {
		return
	}
	req := evalRequest{done: make(chan struct{})}
	select {
	case evalCh <- req:
	case <-runDone:
		return
	case <-ctx.Done():
		return
	}
	select {
	case <-req.done:
	case <-runDone:
	case <-ctx.Done():
	}
}

func isDoneClosed(ch <-chan struct{}) bool {
	if ch == nil {
		return true
	}
	select {
	case <-ch:
		return true
	default:
		return false
	}
}

func effectiveHostname(configured, fallback string) string {
	if configured != "" {
		return configured
	}
	return fallback
}

func clearStateDir(dir string) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	for _, entry := range entries {
		if err := os.RemoveAll(filepath.Join(dir, entry.Name())); err != nil {
			return err
		}
	}
	return nil
}

func hasEnrolledState(stateDir string) bool {
	if stateDir == "" {
		return false
	}
	info, err := os.Stat(filepath.Join(stateDir, "tailscaled.state"))
	return err == nil && !info.IsDir() && info.Size() > 0
}
