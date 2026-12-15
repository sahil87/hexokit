package tailnet

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"time"
)

const whoIsTimeout = 5 * time.Second

// CallerIdentity describes the tailnet peer authenticated by LocalClient.WhoIs.
type CallerIdentity struct {
	UserID       int64
	LoginName    string
	Tagged       bool
	ComputedName string
	NodeName     string
}

// SelfIdentity describes this enrolled tsnet node's own identity.
type SelfIdentity struct {
	UserID    int64
	LoginName string
	Tagged    bool
}

// WhoIsLookup resolves a remote address on the tsnet listener to its tailnet
// identity.
type WhoIsLookup func(ctx context.Context, remoteAddr string) (*CallerIdentity, error)

type tsnetRequestKey struct{}
type callerIdentityKey struct{}

// CallerIdentityFromContext returns the tailnet peer identity attached by
// WhoIsMiddleware, or (nil, false) for requests outside the tsnet listener.
func CallerIdentityFromContext(ctx context.Context) (*CallerIdentity, bool) {
	if ctx == nil {
		return nil, false
	}
	id, ok := ctx.Value(callerIdentityKey{}).(*CallerIdentity)
	return id, ok && id != nil
}

// tsnetRequestDone reports whether ctx originated from WhoIsMiddleware on the
// tsnet TLS listener and returns a channel closed once the HTTP handler finishes
// ServeHTTP.
func tsnetRequestDone(ctx context.Context) (<-chan struct{}, bool) {
	if ctx == nil {
		return nil, false
	}
	ch, ok := ctx.Value(tsnetRequestKey{}).(chan struct{})
	return ch, ok && ch != nil
}

// WhoIsMiddleware guards an HTTP handler bound to the tsnet TLS listener.
// It fails closed on lookup error or missing identity, admits any tailnet
// caller when the node is tagged or allowMembers returns true, and otherwise
// restricts access to the node owner's UserID.
func WhoIsMiddleware(
	lookup WhoIsLookup,
	selfFn func() SelfIdentity,
	allowMembers func() bool,
	logger *slog.Logger,
	next http.Handler,
) http.Handler {
	if logger == nil {
		logger = slog.Default()
	}
	if next == nil {
		next = http.NotFoundHandler()
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if lookup == nil {
			logger.Warn("tailnet whois rejected request: lookup unconfigured", "remoteAddr", r.RemoteAddr)
			writeWhoIsError(w, "tailnet identity unavailable")
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), whoIsTimeout)
		caller, err := lookup(ctx, r.RemoteAddr)
		cancel()
		if err != nil || caller == nil {
			logger.Warn("tailnet whois failed; denying request", "remoteAddr", r.RemoteAddr, "err", err)
			writeWhoIsError(w, "tailnet identity unavailable")
			return
		}
		identified := caller.UserID != 0 || caller.Tagged
		if !identified {
			logger.Warn("tailnet whois returned empty identity; denying request", "remoteAddr", r.RemoteAddr)
			writeWhoIsError(w, "tailnet identity unavailable")
			return
		}

		var self SelfIdentity
		if selfFn != nil {
			self = selfFn()
		}
		membersAllowed := allowMembers != nil && allowMembers()

		serve := func() {
			done := make(chan struct{})
			defer close(done)
			reqCtx := context.WithValue(r.Context(), tsnetRequestKey{}, done)
			reqCtx = context.WithValue(reqCtx, callerIdentityKey{}, caller)
			next.ServeHTTP(w, r.WithContext(reqCtx))
		}

		if self.Tagged || membersAllowed {
			serve()
			return
		}
		if self.UserID != 0 && caller.UserID == self.UserID {
			serve()
			return
		}

		logger.Warn("tailnet whois rejected non-owner caller",
			"remoteAddr", r.RemoteAddr,
			"callerLogin", caller.LoginName,
			"callerUserID", caller.UserID,
			"ownerUserID", self.UserID,
		)
		writeWhoIsError(w, "forbidden: tailscale access restricted to node owner")
	})
}

func writeWhoIsError(w http.ResponseWriter, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusForbidden)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": msg})
}
