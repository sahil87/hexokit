package tailnet

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"strings"
	"time"
)

const enrollFallbackPollInterval = 100 * time.Millisecond

// EnrollOptions configures standalone in-process Tailscale enrollment via Enroll.
type EnrollOptions struct {
	StateDir    string
	Hostname    string
	ControlURL  string
	Logger      *slog.Logger
	NewBackend  func(BackendOptions) Backend // defaults to newTSNetBackend
	CertTimeout time.Duration                // defaults to defaultCertTimeout (90s)
	OnProgress  func(Status)                 // called on deduplicated state/URL/lock transitions
}

type runningSnapshotIdentity struct {
	FQDN             string
	AssignedHostname string
	HostnameSuffixed bool
	Tailnet          string
	Account          string
	Self             SelfIdentity
}

func extractRunningIdentity(snap BackendSnapshot, desired string) runningSnapshotIdentity {
	fqdn := strings.TrimSuffix(snap.FQDN, ".")
	if fqdn == "" && len(snap.CertDomains) > 0 {
		fqdn = strings.TrimSuffix(snap.CertDomains[0], ".")
	}
	assigned, _, _ := strings.Cut(fqdn, ".")
	tailnetName := snap.Tailnet
	if tailnetName == "" {
		if _, rest, ok := strings.Cut(fqdn, "."); ok {
			tailnetName = rest
		}
	}
	account := snap.Account
	if snap.Tagged && account == "" {
		account = "tagged"
	}
	return runningSnapshotIdentity{
		FQDN:             fqdn,
		AssignedHostname: assigned,
		HostnameSuffixed: assigned != "" && desired != "" && assigned != desired,
		Tailnet:          tailnetName,
		Account:          account,
		Self: SelfIdentity{
			UserID:    snap.SelfUserID,
			LoginName: account,
			Tagged:    snap.Tagged,
		},
	}
}

func tailnetLockSignCommand(snap BackendSnapshot) string {
	if snap.LockNodeKey != "" {
		return "tailscale lock sign " + snap.LockNodeKey
	}
	return "tailscale lock sign <nodekey>"
}

// Enroll runs an embedded tsnet backend in-process (without tmux, daemon, HTTP
// server, or ListenTLS) until the node is authenticated, approved, and has a
// valid HTTPS certificate, then closes the backend cleanly before returning so
// the <state>/tsnet file lock is released before any daemon starts.
func Enroll(ctx context.Context, opts EnrollOptions) (Status, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ensureEnrollStateDir(opts.StateDir); err != nil {
		return Status{}, err
	}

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
	certTimeout := opts.CertTimeout
	if certTimeout <= 0 {
		certTimeout = defaultCertTimeout
	}

	runner := &enrollRunner{
		desired:     strings.TrimSpace(opts.Hostname),
		certTimeout: certTimeout,
		onProgress:  opts.OnProgress,
		logger:      logger,
	}
	runner.emit(Status{
		State:           StateStarting,
		Enabled:         true,
		DesiredHostname: runner.desired,
	})

	runner.backend = newBackend(BackendOptions{
		StateDir:   opts.StateDir,
		Hostname:   runner.desired,
		ControlURL: opts.ControlURL,
	})
	defer func() {
		_ = runner.backend.Close()
	}()

	if err := runner.backend.Start(ctx); err != nil {
		if ctx.Err() != nil {
			return Status{}, ctx.Err()
		}
		return Status{}, fmt.Errorf("start tsnet: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return Status{}, err
	}
	return runner.run(ctx)
}

func ensureEnrollStateDir(stateDir string) error {
	if strings.TrimSpace(stateDir) == "" {
		return errors.New("tailnet state directory must not be empty")
	}
	if err := os.MkdirAll(stateDir, 0o700); err != nil {
		return fmt.Errorf("create tailnet state directory: %w", err)
	}
	_ = os.Chmod(stateDir, 0o700)
	return nil
}

type enrollRunner struct {
	backend        Backend
	desired        string
	certTimeout    time.Duration
	onProgress     func(Status)
	logger         *slog.Logger
	hasLast        bool
	last           Status
	lastAuthURL    string
	lastErr        string
	loginRequested bool
}

func (r *enrollRunner) emit(st Status) {
	if r.hasLast && st == r.last {
		return
	}
	r.hasLast = true
	r.last = st
	if r.onProgress != nil {
		r.onProgress(st)
	}
}

func (r *enrollRunner) run(ctx context.Context) (Status, error) {
	busCh, err := r.backend.WatchBus(ctx)
	if err != nil {
		r.logger.Debug("tailnet WatchBus unavailable", "err", err)
		busCh = nil
	}

	if st, done, evalErr := r.evaluate(ctx); done || evalErr != nil {
		return st, evalErr
	}

	var fallbackTicker *time.Ticker
	var fallbackCh <-chan time.Time
	startFallback := func() {
		if fallbackTicker == nil {
			fallbackTicker = time.NewTicker(enrollFallbackPollInterval)
			fallbackCh = fallbackTicker.C
		}
	}
	if busCh == nil {
		startFallback()
	}
	defer func() {
		if fallbackTicker != nil {
			fallbackTicker.Stop()
		}
	}()

	for {
		select {
		case <-ctx.Done():
			return Status{}, ctx.Err()
		case ev, ok := <-busCh:
			if !ok {
				busCh = nil
				startFallback()
				continue
			}
			if ev.BrowseToURL != "" {
				r.lastAuthURL = ev.BrowseToURL
			}
			if ev.ErrMessage != "" {
				r.lastErr = ev.ErrMessage
			}
			if st, done, evalErr := r.evaluate(ctx); done || evalErr != nil {
				return st, evalErr
			}
		case <-fallbackCh:
			if st, done, evalErr := r.evaluate(ctx); done || evalErr != nil {
				return st, evalErr
			}
		}
	}
}

func (r *enrollRunner) evaluate(ctx context.Context) (Status, bool, error) {
	stCtx, cancel := context.WithTimeout(ctx, statusQueryTimeout)
	snap, err := r.backend.Status(stCtx)
	cancel()
	if err != nil {
		if ctx.Err() != nil {
			return Status{}, false, ctx.Err()
		}
		return Status{}, false, fmt.Errorf("query tailnet status: %w", err)
	}
	if snap.AuthURL != "" {
		r.lastAuthURL = snap.AuthURL
	}

	switch snap.BackendState {
	case "NoState", "Starting", "":
		r.emit(Status{
			State:           StateStarting,
			Enabled:         true,
			DesiredHostname: r.desired,
		})
		return Status{}, false, nil
	case "NeedsLogin":
		return r.handleNeedsLogin(ctx)
	case "NeedsMachineAuth":
		r.emitMachineAuth(snap)
		return Status{}, false, nil
	case "Stopped":
		errText := r.lastErr
		if errText == "" {
			errText = "tailscale backend stopped"
		}
		return Status{State: StateError, Enabled: true, DesiredHostname: r.desired, Error: errText}, true, errors.New(errText)
	case "Running":
		return r.handleRunning(ctx, snap)
	default:
		errText := r.lastErr
		if errText == "" {
			errText = fmt.Sprintf("unexpected tailscale backend state: %s", snap.BackendState)
		}
		return Status{State: StateError, Enabled: true, DesiredHostname: r.desired, Error: errText}, true, errors.New(errText)
	}
}

func (r *enrollRunner) handleNeedsLogin(ctx context.Context) (Status, bool, error) {
	if r.lastAuthURL == "" && !r.loginRequested {
		r.loginRequested = true
		_ = r.backend.StartLoginInteractive(ctx)
		if ctx.Err() != nil {
			return Status{}, false, ctx.Err()
		}
		reCtx, reCancel := context.WithTimeout(ctx, statusQueryTimeout)
		reSnap, reErr := r.backend.Status(reCtx)
		reCancel()
		if reErr == nil && reSnap.AuthURL != "" {
			r.lastAuthURL = reSnap.AuthURL
		}
	}
	r.emit(Status{
		State:           StateNeedsLogin,
		Enabled:         true,
		DesiredHostname: r.desired,
		AuthURL:         r.lastAuthURL,
		Hint:            "Sign in to Tailscale to enroll this host.",
	})
	return Status{}, false, nil
}

func (r *enrollRunner) emitMachineAuth(snap BackendSnapshot) {
	if snap.TailnetLockEnabled && !snap.NodeKeySigned {
		r.emit(Status{
			State:           StateTailnetLock,
			Enabled:         true,
			DesiredHostname: r.desired,
			LockCommand:     tailnetLockSignCommand(snap),
			Hint:            "Sign this node key with a trusted Tailnet Lock device, then retry.",
		})
		return
	}
	r.emit(Status{
		State:           StateNeedsApproval,
		Enabled:         true,
		DesiredHostname: r.desired,
		Hint:            "Approve this device in Tailscale Admin → Machines, then retry.",
		DocsURL:         adminMachinesURL,
	})
}

func (r *enrollRunner) handleRunning(ctx context.Context, snap BackendSnapshot) (Status, bool, error) {
	if snap.TailnetLockEnabled && !snap.NodeKeySigned {
		r.emit(Status{
			State:           StateTailnetLock,
			Enabled:         true,
			DesiredHostname: r.desired,
			LockCommand:     tailnetLockSignCommand(snap),
			Hint:            "Sign this node key with a trusted Tailnet Lock device, then retry.",
		})
		return Status{}, false, nil
	}
	if len(snap.CertDomains) == 0 {
		errSt := Status{
			State:           StateError,
			Enabled:         true,
			DesiredHostname: r.desired,
			Error:           "HTTPS certificates are not enabled on this tailnet",
			Hint:            "Enable MagicDNS and HTTPS certificates in Tailscale DNS settings, then retry.",
			DocsURL:         adminDNSURL,
		}
		return errSt, true, fmt.Errorf("HTTPS certificates are not enabled on this tailnet — enable MagicDNS and HTTPS certificates at %s", adminDNSURL)
	}

	id := extractRunningIdentity(snap, r.desired)
	r.emit(Status{
		State:            StateWaitingCert,
		Enabled:          true,
		DesiredHostname:  r.desired,
		AssignedHostname: id.AssignedHostname,
		HostnameSuffixed: id.HostnameSuffixed,
		FQDN:             id.FQDN,
		Account:          id.Account,
		Tailnet:          id.Tailnet,
		Tagged:           snap.Tagged,
		Hint:             "Provisioning Let's Encrypt HTTPS certificate...",
	})

	certCtx, certCancel := context.WithTimeout(ctx, r.certTimeout)
	certErr := r.backend.EnsureCert(certCtx, id.FQDN)
	certCancel()
	if ctx.Err() != nil {
		return Status{}, false, ctx.Err()
	}
	if certErr != nil {
		errSt := Status{
			State:            StateError,
			Enabled:          true,
			DesiredHostname:  r.desired,
			AssignedHostname: id.AssignedHostname,
			HostnameSuffixed: id.HostnameSuffixed,
			FQDN:             id.FQDN,
			Account:          id.Account,
			Tailnet:          id.Tailnet,
			Tagged:           snap.Tagged,
			Error:            "failed to provision HTTPS certificate: " + certErr.Error(),
			Hint:             "Enable MagicDNS and HTTPS certificates in Tailscale DNS settings, then retry.",
			DocsURL:          adminDNSURL,
		}
		return errSt, true, fmt.Errorf("provision HTTPS certificate: %w", certErr)
	}

	httpsURL := "https://" + id.FQDN
	readySt := Status{
		State:            StateReady,
		Enabled:          true,
		DesiredHostname:  r.desired,
		AssignedHostname: id.AssignedHostname,
		HostnameSuffixed: id.HostnameSuffixed,
		FQDN:             id.FQDN,
		URL:              httpsURL,
		CanonicalURL:     httpsURL,
		Account:          id.Account,
		Tailnet:          id.Tailnet,
		Tagged:           snap.Tagged,
	}
	r.emit(readySt)
	return readySt, true, nil
}
