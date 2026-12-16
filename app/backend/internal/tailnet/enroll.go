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

// Enroll runs an embedded tsnet backend in-process (without tmux, daemon, HTTP
// server, or ListenTLS) until the node is authenticated, approved, and has a
// valid HTTPS certificate, then closes the backend cleanly before returning so
// the <state>/tsnet file lock is released before any daemon starts.
func Enroll(ctx context.Context, opts EnrollOptions) (Status, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if strings.TrimSpace(opts.StateDir) == "" {
		return Status{}, errors.New("tailnet state directory must not be empty")
	}
	if err := os.MkdirAll(opts.StateDir, 0o700); err != nil {
		return Status{}, fmt.Errorf("create tailnet state directory: %w", err)
	}
	_ = os.Chmod(opts.StateDir, 0o700)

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

	desired := strings.TrimSpace(opts.Hostname)

	var (
		hasLast bool
		last    Status
	)
	emit := func(st Status) {
		if hasLast && st == last {
			return
		}
		hasLast = true
		last = st
		if opts.OnProgress != nil {
			opts.OnProgress(st)
		}
	}

	emit(Status{
		State:           StateStarting,
		Enabled:         true,
		DesiredHostname: desired,
	})

	backend := newBackend(BackendOptions{
		StateDir:   opts.StateDir,
		Hostname:   desired,
		ControlURL: opts.ControlURL,
	})
	defer func() {
		_ = backend.Close()
	}()

	if err := backend.Start(ctx); err != nil {
		if ctx.Err() != nil {
			return Status{}, ctx.Err()
		}
		return Status{}, fmt.Errorf("start tsnet: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return Status{}, err
	}

	busCh, err := backend.WatchBus(ctx)
	if err != nil {
		logger.Debug("tailnet WatchBus unavailable", "err", err)
		busCh = nil
	}

	var (
		lastAuthURL    string
		lastErr        string
		loginRequested bool
	)

	evaluate := func() (Status, bool, error) {
		stCtx, cancel := context.WithTimeout(ctx, statusQueryTimeout)
		snap, err := backend.Status(stCtx)
		cancel()
		if err != nil {
			if ctx.Err() != nil {
				return Status{}, false, ctx.Err()
			}
			return Status{}, false, fmt.Errorf("query tailnet status: %w", err)
		}
		if snap.AuthURL != "" {
			lastAuthURL = snap.AuthURL
		}

		switch snap.BackendState {
		case "NoState", "Starting", "":
			emit(Status{
				State:           StateStarting,
				Enabled:         true,
				DesiredHostname: desired,
			})
			return Status{}, false, nil

		case "NeedsLogin":
			if lastAuthURL == "" && !loginRequested {
				loginRequested = true
				_ = backend.StartLoginInteractive(ctx)
				if ctx.Err() != nil {
					return Status{}, false, ctx.Err()
				}
				reCtx, reCancel := context.WithTimeout(ctx, statusQueryTimeout)
				reSnap, reErr := backend.Status(reCtx)
				reCancel()
				if reErr == nil && reSnap.AuthURL != "" {
					lastAuthURL = reSnap.AuthURL
				}
			}
			emit(Status{
				State:           StateNeedsLogin,
				Enabled:         true,
				DesiredHostname: desired,
				AuthURL:         lastAuthURL,
				Hint:            "Sign in to Tailscale to enroll this host.",
			})
			return Status{}, false, nil

		case "NeedsMachineAuth":
			if snap.TailnetLockEnabled && !snap.NodeKeySigned {
				emit(Status{
					State:           StateTailnetLock,
					Enabled:         true,
					DesiredHostname: desired,
					LockCommand:     enrollLockCommand(snap),
					Hint:            "Sign this node key with a trusted Tailnet Lock device, then retry.",
				})
				return Status{}, false, nil
			}
			emit(Status{
				State:           StateNeedsApproval,
				Enabled:         true,
				DesiredHostname: desired,
				Hint:            "Approve this device in Tailscale Admin → Machines, then retry.",
				DocsURL:         adminMachinesURL,
			})
			return Status{}, false, nil

		case "Stopped":
			errText := lastErr
			if errText == "" {
				errText = "tailscale backend stopped"
			}
			errSt := Status{
				State:           StateError,
				Enabled:         true,
				DesiredHostname: desired,
				Error:           errText,
			}
			return errSt, true, errors.New(errText)

		case "Running":
			if snap.TailnetLockEnabled && !snap.NodeKeySigned {
				emit(Status{
					State:           StateTailnetLock,
					Enabled:         true,
					DesiredHostname: desired,
					LockCommand:     enrollLockCommand(snap),
					Hint:            "Sign this node key with a trusted Tailnet Lock device, then retry.",
				})
				return Status{}, false, nil
			}
			if len(snap.CertDomains) == 0 {
				errSt := Status{
					State:           StateError,
					Enabled:         true,
					DesiredHostname: desired,
					Error:           "HTTPS certificates are not enabled on this tailnet",
					Hint:            "Enable MagicDNS and HTTPS certificates in Tailscale DNS settings, then retry.",
					DocsURL:         adminDNSURL,
				}
				return errSt, true, fmt.Errorf("HTTPS certificates are not enabled on this tailnet — enable MagicDNS and HTTPS certificates at %s", adminDNSURL)
			}

			fqdn := strings.TrimSuffix(snap.FQDN, ".")
			if fqdn == "" {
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
			suffixed := assigned != "" && desired != "" && assigned != desired

			emit(Status{
				State:            StateWaitingCert,
				Enabled:          true,
				DesiredHostname:  desired,
				AssignedHostname: assigned,
				HostnameSuffixed: suffixed,
				FQDN:             fqdn,
				Account:          account,
				Tailnet:          tailnetName,
				Tagged:           snap.Tagged,
				Hint:             "Provisioning Let's Encrypt HTTPS certificate...",
			})

			certCtx, certCancel := context.WithTimeout(ctx, certTimeout)
			certErr := backend.EnsureCert(certCtx, fqdn)
			certCancel()
			if ctx.Err() != nil {
				return Status{}, false, ctx.Err()
			}
			if certErr != nil {
				errSt := Status{
					State:            StateError,
					Enabled:          true,
					DesiredHostname:  desired,
					AssignedHostname: assigned,
					HostnameSuffixed: suffixed,
					FQDN:             fqdn,
					Account:          account,
					Tailnet:          tailnetName,
					Tagged:           snap.Tagged,
					Error:            "failed to provision HTTPS certificate: " + certErr.Error(),
					Hint:             "Enable MagicDNS and HTTPS certificates in Tailscale DNS settings, then retry.",
					DocsURL:          adminDNSURL,
				}
				return errSt, true, fmt.Errorf("provision HTTPS certificate: %w", certErr)
			}

			httpsURL := "https://" + fqdn
			readySt := Status{
				State:            StateReady,
				Enabled:          true,
				DesiredHostname:  desired,
				AssignedHostname: assigned,
				HostnameSuffixed: suffixed,
				FQDN:             fqdn,
				URL:              httpsURL,
				CanonicalURL:     httpsURL,
				Account:          account,
				Tailnet:          tailnetName,
				Tagged:           snap.Tagged,
			}
			emit(readySt)
			return readySt, true, nil

		default:
			errText := lastErr
			if errText == "" {
				errText = fmt.Sprintf("unexpected tailscale backend state: %s", snap.BackendState)
			}
			errSt := Status{
				State:           StateError,
				Enabled:         true,
				DesiredHostname: desired,
				Error:           errText,
			}
			return errSt, true, errors.New(errText)
		}
	}

	if st, done, evalErr := evaluate(); done || evalErr != nil {
		return st, evalErr
	}

	var fallbackTicker *time.Ticker
	var fallbackCh <-chan time.Time
	if busCh == nil {
		fallbackTicker = time.NewTicker(enrollFallbackPollInterval)
		defer fallbackTicker.Stop()
		fallbackCh = fallbackTicker.C
	}

	for {
		select {
		case <-ctx.Done():
			return Status{}, ctx.Err()

		case ev, ok := <-busCh:
			if !ok {
				busCh = nil
				if fallbackTicker == nil {
					fallbackTicker = time.NewTicker(enrollFallbackPollInterval)
					defer fallbackTicker.Stop()
					fallbackCh = fallbackTicker.C
				}
				continue
			}
			if ev.BrowseToURL != "" {
				lastAuthURL = ev.BrowseToURL
			}
			if ev.ErrMessage != "" {
				lastErr = ev.ErrMessage
			}
			if st, done, evalErr := evaluate(); done || evalErr != nil {
				return st, evalErr
			}

		case <-fallbackCh:
			if st, done, evalErr := evaluate(); done || evalErr != nil {
				return st, evalErr
			}
		}
	}
}

func enrollLockCommand(snap BackendSnapshot) string {
	if snap.LockNodeKey != "" {
		return "tailscale lock sign " + snap.LockNodeKey
	}
	return "tailscale lock sign <nodekey>"
}
