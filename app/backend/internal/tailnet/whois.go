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
	UserID    int64
	LoginName string
	Tagged    bool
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

		if self.Tagged || membersAllowed {
			next.ServeHTTP(w, r)
			return
		}
		if self.UserID != 0 && caller.UserID == self.UserID {
			next.ServeHTTP(w, r)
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
