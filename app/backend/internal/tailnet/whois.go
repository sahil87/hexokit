package tailnet

import (
	"bytes"
	"context"
	"encoding/json"
	"html/template"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"
)

const (
	whoIsTimeout           = 5 * time.Second
	whoIsForbiddenErrMsg   = "forbidden: tailscale access restricted to node owner"
	tailscaleAdminMachines = "https://login.tailscale.com/admin/machines"
	allowMembersCommand    = "xk settings set tailscale.allow_tailnet_members true"
)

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
			"callerTagged", caller.Tagged,
			"ownerUserID", self.UserID,
		)
		writeWhoIsOwnerForbidden(w, r, caller, self)
	})
}

func writeWhoIsError(w http.ResponseWriter, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusForbidden)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": msg})
}

func whoIsOwnerHint(caller *CallerIdentity) string {
	if caller != nil && caller.Tagged {
		return "Caller is a tagged Tailscale device. Tag this HexoKit node in the Tailscale admin console (" +
			tailscaleAdminMachines + ") to use Tailscale ACLs, or run '" + allowMembersCommand + "' on this host."
	}
	return "Run '" + allowMembersCommand + "' on this host (Settings -> Hosts -> Access control) to allow other tailnet members."
}

func writeWhoIsOwnerForbidden(w http.ResponseWriter, r *http.Request, caller *CallerIdentity, self SelfIdentity) {
	if wantsHTML(r) {
		var buf bytes.Buffer
		if err := whoIsForbiddenTemplate.Execute(&buf, buildWhoIsForbiddenPageData(caller, self)); err == nil {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Header().Set("X-Content-Type-Options", "nosniff")
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write(buf.Bytes())
			return
		}
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusForbidden)
	_ = json.NewEncoder(w).Encode(map[string]string{
		"error": whoIsForbiddenErrMsg,
		"hint":  whoIsOwnerHint(caller),
	})
}

// wantsHTML reports whether r is a non-API/MCP/WS request whose Accept header
// explicitly prefers text/html over application/json.
func wantsHTML(r *http.Request) bool {
	if r == nil || r.URL == nil {
		return false
	}
	path := r.URL.Path
	if strings.HasPrefix(path, "/api/") || path == "/mcp" || strings.HasPrefix(path, "/ws/") {
		return false
	}
	accept := strings.TrimSpace(r.Header.Get("Accept"))
	if accept == "" {
		return false
	}
	htmlQ, htmlIdx := -1.0, -1
	jsonQ, jsonIdx := -1.0, -1
	for idx, rawPart := range strings.Split(accept, ",") {
		part := strings.TrimSpace(rawPart)
		if part == "" {
			continue
		}
		mediaType, q := parseAcceptMediaRange(part)
		switch mediaType {
		case "text/html":
			if q > htmlQ {
				htmlQ = q
				htmlIdx = idx
			}
		case "application/json":
			if q > jsonQ {
				jsonQ = q
				jsonIdx = idx
			}
		}
	}
	if htmlQ <= 0 {
		return false
	}
	if jsonQ < 0 {
		return true
	}
	return htmlQ > jsonQ || (htmlQ == jsonQ && htmlIdx < jsonIdx)
}

func parseAcceptMediaRange(part string) (string, float64) {
	segments := strings.Split(part, ";")
	mediaType := strings.ToLower(strings.TrimSpace(segments[0]))
	q := 1.0
	for _, param := range segments[1:] {
		k, v, ok := strings.Cut(param, "=")
		if !ok || !strings.EqualFold(strings.TrimSpace(k), "q") {
			continue
		}
		parsed, err := strconv.ParseFloat(strings.TrimSpace(v), 64)
		if err != nil || parsed < 0 {
			q = 0
		} else {
			q = parsed
		}
		break
	}
	return mediaType, q
}

type whoIsForbiddenPageData struct {
	Tagged       bool
	CallerName   string
	CallerLogin  string
	OwnerAccount string
	AdminURL     string
	Command      string
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if trimmed := strings.TrimSpace(v); trimmed != "" {
			return trimmed
		}
	}
	return ""
}

func buildWhoIsForbiddenPageData(caller *CallerIdentity, self SelfIdentity) whoIsForbiddenPageData {
	data := whoIsForbiddenPageData{
		OwnerAccount: firstNonEmpty(self.LoginName, "node owner"),
		AdminURL:     tailscaleAdminMachines,
		Command:      allowMembersCommand,
	}
	if caller != nil {
		data.Tagged = caller.Tagged
		data.CallerName = firstNonEmpty(caller.NodeName, caller.ComputedName, caller.LoginName, "unknown device")
		data.CallerLogin = firstNonEmpty(caller.LoginName, "unknown account")
	} else {
		data.CallerName = "unknown device"
		data.CallerLogin = "unknown account"
	}
	return data
}

var whoIsForbiddenTemplate = template.Must(template.New("whois-403").Parse(`<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>403 — Tailscale access restricted to node owner</title>
<style>
:root { color-scheme: light dark; }
* { box-sizing: border-box; }
body {
  margin: 0;
  padding: 2rem 1.25rem;
  font-family: ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, monospace;
  font-size: 14px;
  line-height: 1.55;
  background: #fafafa;
  color: #18181b;
}
main {
  max-width: 44rem;
  margin: 0 auto;
  padding: 1.5rem;
  border: 1px solid #d4d4d8;
  border-radius: 6px;
  background: #ffffff;
}
h1 {
  margin: 0 0 0.75rem;
  font-size: 1.125rem;
  line-height: 1.35;
}
p { margin: 0 0 1rem; }
ol {
  margin: 0;
  padding-left: 1.25rem;
}
li { margin-bottom: 1rem; }
li:last-child { margin-bottom: 0; }
code {
  padding: 0.1em 0.35em;
  border-radius: 3px;
  background: #f4f4f5;
  font-size: 0.95em;
}
pre {
  margin: 0.5rem 0;
  padding: 0.75rem;
  overflow-x: auto;
  border: 1px solid #e4e4e7;
  border-radius: 4px;
  background: #f4f4f5;
}
pre code {
  padding: 0;
  background: transparent;
}
a { color: #0f766e; }
.note {
  margin: 0.4rem 0 0;
  color: #52525b;
  font-size: 0.9em;
}
@media (prefers-color-scheme: dark) {
  body { background: #09090b; color: #f4f4f5; }
  main { background: #18181b; border-color: #27272a; }
  code { background: #27272a; }
  pre { background: #09090b; border-color: #27272a; }
  a { color: #34d399; }
  .note { color: #a1a1aa; }
}
</style>
</head>
<body>
<main>
  <h1>Tailscale access restricted to node owner</h1>
  {{if .Tagged -}}
  <p>Connected from tagged device <code>{{.CallerName}}</code> (<code>tagged-devices</code>). Tailscale treats tagged devices as separate from your personal account, and this HexoKit host is restricted to its owner (<code>{{.OwnerAccount}}</code>).</p>
  {{- else -}}
  <p>Connected as <code>{{.CallerLogin}}</code>, but this HexoKit host is restricted to its owner (<code>{{.OwnerAccount}}</code>).</p>
  {{- end}}
  <ol>
    <li><strong>Use Tailscale ACLs for this host (recommended if you use tags):</strong> Tag this host in the <a href="{{.AdminURL}}" target="_blank" rel="noopener noreferrer">Tailscale admin console</a> — tagged HexoKit nodes automatically delegate access control to your Tailscale ACLs.</li>
    <li><strong>Allow tailnet members &amp; tagged devices on this host:</strong> Run on the remote machine:<pre><code>{{.Command}}</code></pre><p class="note">Or open Settings &rarr; Hosts &rarr; Access control &rarr; Tailnet ACLs.</p></li>
  </ol>
</main>
</body>
</html>
`))
