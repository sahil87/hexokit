// Package hosts manages the shared ~/.config/hexokit/hosts.yaml host store,
// origin normalization and validation, and bounded /api/health probing.
// It is a pure leaf package: it never imports internal/settings, internal/tmux,
// or api, so CLI, daemon API, and future callers share one store without cycles.
package hosts

import (
	"fmt"
	"net"
	"net/url"
	"strconv"
	"strings"
	"unicode"

	"hexokit/internal/validate"
)

// MaxNameLength bounds host names in hosts.yaml.
const MaxNameLength = 64

// ValidateName validates a host entry name (non-empty, ≤64 chars, no spaces,
// colons, periods, slashes, leading hyphen, or tmux-forbidden metacharacters).
// Returns "" when valid.
func ValidateName(name string) string {
	if msg := validate.ValidateRemoteName(name); msg != "" {
		return msg
	}
	if len(name) > MaxNameLength {
		return fmt.Sprintf("Host name exceeds maximum length of %d characters", MaxNameLength)
	}
	return ""
}

// NormalizeOrigin normalizes a raw HTTP(S) URL into a canonical bare origin
// (scheme://host[:port]): lowercases scheme and host, omits default ports
// (:80/:443), brackets IPv6 literals, and strips any path, query, or fragment.
// Rejects empty values, non-HTTP(S) schemes, missing hosts, invalid ports,
// embedded credentials, and embedded whitespace or control characters.
func NormalizeOrigin(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", fmt.Errorf("origin cannot be empty")
	}
	for _, r := range trimmed {
		if unicode.IsSpace(r) || unicode.IsControl(r) {
			return "", fmt.Errorf("origin %q contains whitespace or control characters", raw)
		}
	}
	u, err := url.Parse(trimmed)
	if err != nil {
		return "", fmt.Errorf("invalid origin %q: %w", raw, err)
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return "", fmt.Errorf("origin %q must use http:// or https://", raw)
	}
	if u.User != nil {
		return "", fmt.Errorf("origin %q must not contain credentials", raw)
	}
	host := strings.ToLower(u.Hostname())
	if host == "" {
		return "", fmt.Errorf("origin %q must include a hostname", raw)
	}
	port := u.Port()
	if port != "" {
		n, err := strconv.Atoi(port)
		if err != nil || n < 1 || n > 65535 {
			return "", fmt.Errorf("origin %q has invalid port %q", raw, port)
		}
	}
	var hostPort string
	switch {
	case port == "" || (scheme == "http" && port == "80") || (scheme == "https" && port == "443"):
		if strings.Contains(host, ":") {
			hostPort = "[" + host + "]"
		} else {
			hostPort = host
		}
	default:
		hostPort = net.JoinHostPort(host, port)
	}
	return scheme + "://" + hostPort, nil
}

// NormalizePeerOrigin normalizes a peer target passed to xk hosts link or
// POST /api/hosts/link. Unlike NormalizeOrigin, it also accepts a scheme-less
// bare *.ts.net hostname (with an optional :port and no path, query, or
// fragment), defaulting it to https://. All other inputs delegate to
// NormalizeOrigin.
func NormalizePeerOrigin(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || strings.Contains(trimmed, "://") {
		return NormalizeOrigin(raw)
	}
	if !strings.ContainsAny(trimmed, "/?#") {
		candidate := "https://" + trimmed
		if IsTsnetOrigin(candidate) {
			return NormalizeOrigin(candidate)
		}
	}
	return NormalizeOrigin(raw)
}

// ValidateOrigin enforces strict origin format on persisted store entries:
// raw must already be a normalized http:// or https:// bare origin with no
// whitespace, credentials, path, query, or fragment. Returns "" when valid.
func ValidateOrigin(raw string) string {
	if raw == "" {
		return "origin cannot be empty"
	}
	if raw != strings.TrimSpace(raw) {
		return "origin must not have leading or trailing whitespace"
	}
	if strings.ContainsAny(raw, "?#") {
		return "origin must not contain query or fragment"
	}
	u, err := url.Parse(raw)
	if err != nil {
		return fmt.Sprintf("invalid origin: %v", err)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return "origin must use http:// or https://"
	}
	if u.Hostname() == "" {
		return "origin must include a hostname"
	}
	if u.User != nil {
		return "origin must not contain credentials"
	}
	if u.Path != "" || u.RawQuery != "" || u.Fragment != "" {
		return "origin must not contain a path, query, or fragment"
	}
	norm, err := NormalizeOrigin(raw)
	if err != nil {
		return err.Error()
	}
	if raw != norm {
		return fmt.Sprintf("origin must be in canonical form %q", norm)
	}
	return ""
}

// ShortHostLabel derives a short default display label from a raw OS/DNS
// hostname by taking the substring before the first dot (e.g.
// "dev-ws-sahil-04.asia-south1-a.c.dev2-k8s.internal" -> "dev-ws-sahil-04").
// IP literals (e.g. "10.0.0.1") and leading-dot strings (e.g. ".local") are
// returned unchanged after trimming whitespace.
func ShortHostLabel(host string) string {
	trimmed := strings.TrimSpace(host)
	if trimmed == "" || net.ParseIP(trimmed) != nil {
		return trimmed
	}
	if dot := strings.IndexByte(trimmed, '.'); dot > 0 {
		return trimmed[:dot]
	}
	return trimmed
}

// DeriveName produces a valid host name from a peer's /api/health payload,
// preferring instanceName over the short hostname (first DNS label). Returns an
// error pointing to --name if no valid name can be derived.
func DeriveName(health HealthInfo) (string, error) {
	candidate := strings.TrimSpace(health.InstanceName)
	if candidate == "" {
		candidate = ShortHostLabel(health.Hostname)
	}
	sanitized := sanitizeHostName(candidate)
	if msg := ValidateName(sanitized); msg != "" {
		return "", fmt.Errorf("cannot derive a valid host name from %q (%s) — pass one with --name", candidate, msg)
	}
	return sanitized, nil
}

func sanitizeHostName(raw string) string {
	lower := strings.ToLower(strings.TrimSpace(raw))
	if lower == "" {
		return ""
	}
	var b strings.Builder
	b.Grow(len(lower))
	prevDash := false
	for _, r := range lower {
		isSafe := (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '_'
		if isSafe {
			b.WriteRune(r)
			prevDash = false
			continue
		}
		if r == '-' || !prevDash {
			b.WriteByte('-')
			prevDash = true
		}
	}
	out := strings.Trim(b.String(), "-")
	if len(out) > MaxNameLength {
		out = strings.TrimRight(out[:MaxNameLength], "-")
	}
	return out
}

// IsSelf reports whether targetOrigin or targetCanonical matches this host's
// canonical URL or any of its local origins after normalization.
func IsSelf(targetOrigin, targetCanonical, selfCanonical string, selfOrigins []string) bool {
	selfSet := make(map[string]bool, 1+len(selfOrigins))
	if norm, err := NormalizeOrigin(selfCanonical); err == nil {
		selfSet[norm] = true
	}
	for _, orig := range selfOrigins {
		if norm, err := NormalizeOrigin(orig); err == nil {
			selfSet[norm] = true
		}
	}
	if len(selfSet) == 0 {
		return false
	}
	if norm, err := NormalizeOrigin(targetOrigin); err == nil && selfSet[norm] {
		return true
	}
	if norm, err := NormalizeOrigin(targetCanonical); err == nil && selfSet[norm] {
		return true
	}
	return false
}

// IsLoopbackOrigin reports whether origin normalizes to an HTTP(S) loopback
// host (localhost, 127.0.0.0/8, or ::1).
func IsLoopbackOrigin(origin string) bool {
	norm, err := NormalizeOrigin(origin)
	if err != nil {
		return false
	}
	u, err := url.Parse(norm)
	if err != nil {
		return false
	}
	host := strings.ToLower(u.Hostname())
	if host == "localhost" {
		return true
	}
	if ip := net.ParseIP(host); ip != nil && ip.IsLoopback() {
		return true
	}
	return false
}

// IsTsnetOrigin reports whether origin normalizes to a valid HTTP(S) origin
// whose hostname strictly ends with .ts.net (never bare ts.net).
func IsTsnetOrigin(origin string) bool {
	norm, err := NormalizeOrigin(origin)
	if err != nil {
		return false
	}
	u, err := url.Parse(norm)
	if err != nil {
		return false
	}
	host := strings.ToLower(u.Hostname())
	return strings.HasSuffix(host, ".ts.net") && len(host) > len(".ts.net")
}

// CanAutoSwitchURL reports whether a host entry may automatically migrate its
// stored URL from currentURL to canonicalURL after a reachability probe:
// non-loopback, both origins *.ts.net, and distinct normalized origins.
func CanAutoSwitchURL(currentURL, canonicalURL string) bool {
	normCur, err := NormalizeOrigin(currentURL)
	if err != nil || IsLoopbackOrigin(normCur) || !IsTsnetOrigin(normCur) {
		return false
	}
	normCanon, err := NormalizeOrigin(canonicalURL)
	if err != nil || !IsTsnetOrigin(normCanon) {
		return false
	}
	return normCanon != normCur
}
