package tailnet

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"strings"

	"tailscale.com/client/local"
	"tailscale.com/ipn"
	"tailscale.com/tsnet"
)

type tsnetBackend struct {
	opts   BackendOptions
	logger *slog.Logger
	srv    *tsnet.Server
	lc     *local.Client
}

func newTSNetBackend(opts BackendOptions, logger *slog.Logger) Backend {
	if logger == nil {
		logger = slog.Default()
	}
	return &tsnetBackend{
		opts:   opts,
		logger: logger,
	}
}

func (b *tsnetBackend) Start(_ context.Context) error {
	srv := &tsnet.Server{
		Dir:        b.opts.StateDir,
		Hostname:   b.opts.Hostname,
		ControlURL: b.opts.ControlURL,
		AuthKey:    b.opts.AuthKey,
		UserLogf: func(format string, args ...any) {
			b.logger.Debug("tsnet: " + fmt.Sprintf(format, args...))
		},
	}
	if err := srv.Start(); err != nil {
		return err
	}
	lc, err := srv.LocalClient()
	if err != nil {
		_ = srv.Close()
		return err
	}
	b.srv = srv
	b.lc = lc
	return nil
}

func (b *tsnetBackend) WatchBus(ctx context.Context) (<-chan BusEvent, error) {
	if b.lc == nil {
		return nil, errors.New("tsnet local client unavailable")
	}
	watcher, err := b.lc.WatchIPNBus(ctx, ipn.NotifyInitialState)
	if err != nil {
		return nil, err
	}
	ch := make(chan BusEvent, 16)
	go func() {
		defer close(ch)
		defer watcher.Close()
		for {
			n, err := watcher.Next()
			if err != nil {
				return
			}
			var ev BusEvent
			if n.State != nil {
				ev.BackendState = n.State.String()
			}
			if n.BrowseToURL != nil {
				ev.BrowseToURL = *n.BrowseToURL
			}
			if n.ErrMessage != nil {
				ev.ErrMessage = *n.ErrMessage
			}
			if n.SelfChange != nil {
				ev.SelfChanged = true
			}
			select {
			case ch <- ev:
			case <-ctx.Done():
				return
			}
		}
	}()
	return ch, nil
}

func (b *tsnetBackend) Status(ctx context.Context) (BackendSnapshot, error) {
	if b.lc == nil {
		return BackendSnapshot{}, errors.New("tsnet local client unavailable")
	}
	st, err := b.lc.StatusWithoutPeers(ctx)
	if err != nil {
		return BackendSnapshot{}, err
	}
	snap := BackendSnapshot{
		BackendState: st.BackendState,
		AuthURL:      st.AuthURL,
		CertDomains:  append([]string(nil), st.CertDomains...),
	}
	if st.CurrentTailnet != nil {
		snap.Tailnet = st.CurrentTailnet.MagicDNSSuffix
		if snap.Tailnet == "" {
			snap.Tailnet = st.CurrentTailnet.Name
		}
	}
	if st.Self != nil {
		snap.FQDN = strings.TrimSuffix(st.Self.DNSName, ".")
		snap.SelfUserID = int64(st.Self.UserID)
		snap.Tagged = st.Self.IsTagged()
		if snap.Tagged {
			snap.Account = "tagged"
		} else if profile, ok := st.User[st.Self.UserID]; ok {
			snap.Account = profile.LoginName
		}
	}
	if st.BackendState == "Running" || st.BackendState == "NeedsMachineAuth" {
		if lockSt, lerr := b.lc.TailnetLockStatus(ctx); lerr == nil && lockSt != nil && lockSt.Enabled {
			snap.TailnetLockEnabled = true
			snap.NodeKeySigned = lockSt.NodeKeySigned
			if lockSt.NodeKey != nil {
				snap.LockNodeKey = lockSt.NodeKey.String()
			}
		}
	}
	return snap, nil
}

func (b *tsnetBackend) StartLoginInteractive(ctx context.Context) error {
	if b.lc == nil {
		return errors.New("tsnet local client unavailable")
	}
	return b.lc.StartLoginInteractive(ctx)
}

func (b *tsnetBackend) SetHostname(ctx context.Context, hostname string) error {
	if b.lc == nil {
		return errors.New("tsnet local client unavailable")
	}
	_, err := b.lc.EditPrefs(ctx, &ipn.MaskedPrefs{
		HostnameSet: true,
		Prefs: ipn.Prefs{
			Hostname: hostname,
		},
	})
	return err
}

func (b *tsnetBackend) EnsureCert(ctx context.Context, fqdn string) error {
	if b.lc == nil {
		return errors.New("tsnet local client unavailable")
	}
	_, _, err := b.lc.CertPair(ctx, fqdn)
	return err
}

func (b *tsnetBackend) ListenTLS(network, addr string) (net.Listener, error) {
	if b.srv == nil {
		return nil, errors.New("tsnet server unavailable")
	}
	return b.srv.ListenTLS(network, addr)
}

func (b *tsnetBackend) Dial(ctx context.Context, network, addr string) (net.Conn, error) {
	if b.srv == nil {
		return nil, errors.New("tsnet server unavailable")
	}
	return b.srv.Dial(ctx, network, addr)
}

func (b *tsnetBackend) WhoIs(ctx context.Context, remoteAddr string) (*CallerIdentity, error) {
	if b.lc == nil {
		return nil, errors.New("tsnet local client unavailable")
	}
	res, err := b.lc.WhoIs(ctx, remoteAddr)
	if err != nil {
		return nil, err
	}
	if res == nil || res.Node == nil || res.UserProfile == nil {
		return nil, errors.New("whois returned incomplete identity")
	}
	return &CallerIdentity{
		UserID:       int64(res.UserProfile.ID),
		LoginName:    res.UserProfile.LoginName,
		Tagged:       res.Node.IsTagged(),
		ComputedName: strings.TrimSpace(res.Node.ComputedName),
		NodeName:     strings.TrimSuffix(strings.TrimSpace(res.Node.Name), "."),
	}, nil
}

func (b *tsnetBackend) Logout(ctx context.Context) error {
	if b.lc == nil {
		return nil
	}
	return b.lc.Logout(ctx)
}

func (b *tsnetBackend) Close() error {
	if b.srv == nil {
		return nil
	}
	return b.srv.Close()
}
