package tailnet

import (
	"net/url"
	"strings"
)

const (
	maxDNSLabelLen  = 63
	hostnamePrefix  = "hk-"
	fallbackHost    = "hk-host"
)

// ValidateHostname checks that s is a valid non-empty RFC 1123 single DNS
// label: 1..63 chars, lowercase ASCII [a-z0-9-], starting and ending with
// [a-z0-9], with no dots. Returns "" when valid or an error message otherwise.
func ValidateHostname(s string) string {
	if s == "" {
		return "hostname must not be empty"
	}
	if len(s) > maxDNSLabelLen {
		return "hostname must be 63 characters or fewer"
	}
	if strings.ContainsRune(s, '.') {
		return "hostname must be a single DNS label without dots"
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		isLower := c >= 'a' && c <= 'z'
		isDigit := c >= '0' && c <= '9'
		if !isLower && !isDigit && c != '-' {
			return "hostname must contain only lowercase letters, digits, and hyphens"
		}
		if (i == 0 || i == len(s)-1) && c == '-' {
			return "hostname must start and end with a lowercase letter or digit"
		}
	}
	return ""
}

// DefaultHostname derives `hk-<sanitized-first-label>` from osHostname,
// falling back to "hk-host" when nothing usable remains. The returned string
// always satisfies ValidateHostname.
func DefaultHostname(osHostname string) string {
	first, _, _ := strings.Cut(strings.TrimSpace(osHostname), ".")
	if h := derivePrefixedHostname(first); h != "" {
		return h
	}
	return fallbackHost
}

// DefaultHostnameFrom derives `hk-<sanitized>` from instanceName first
// (converting dots, spaces, and punctuation to hyphens without dot-splitting),
// falling back to DefaultHostname(osHostname) when instanceName sanitizes
// empty, then "hk-host". Every returned value satisfies ValidateHostname.
func DefaultHostnameFrom(instanceName, osHostname string) string {
	if h := derivePrefixedHostname(strings.TrimSpace(instanceName)); h != "" {
		return h
	}
	return DefaultHostname(osHostname)
}

func derivePrefixedHostname(raw string) string {
	lower := strings.ToLower(raw)
	var b strings.Builder
	prevHyphen := false
	for i := 0; i < len(lower); i++ {
		c := lower[i]
		isLower := c >= 'a' && c <= 'z'
		isDigit := c >= '0' && c <= '9'
		if isLower || isDigit {
			b.WriteByte(c)
			prevHyphen = false
		} else if !prevHyphen {
			b.WriteByte('-')
			prevHyphen = true
		}
	}
	sanitized := strings.Trim(b.String(), "-")
	if sanitized == "" {
		return ""
	}
	candidate := hostnamePrefix + sanitized
	if len(candidate) > maxDNSLabelLen {
		candidate = strings.TrimRight(candidate[:maxDNSLabelLen], "-")
	}
	if candidate == "" || candidate == strings.TrimRight(hostnamePrefix, "-") || ValidateHostname(candidate) != "" {
		return ""
	}
	return candidate
}

// ValidateControlURL validates a Headscale / custom control server URL: must
// parse as http or https with a non-empty host and no userinfo, query, or
// fragment. Returns "" when valid or an error message otherwise.
func ValidateControlURL(s string) string {
	if s == "" {
		return "control URL must not be empty"
	}
	if strings.ContainsAny(s, " \t\r\n") {
		return "control URL must not contain whitespace"
	}
	u, err := url.Parse(s)
	if err != nil {
		return "control URL is malformed"
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return "control URL must use http or https"
	}
	if u.Host == "" || u.Hostname() == "" {
		return "control URL must include a host"
	}
	if u.User != nil {
		return "control URL must not include userinfo"
	}
	if u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || strings.ContainsRune(s, '#') {
		return "control URL must not include a query string or fragment"
	}
	return ""
}
