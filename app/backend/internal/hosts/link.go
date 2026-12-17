package hosts

import (
	"fmt"
	"strings"
)

// LinkFailureCode is the closed set of peer link failure classifications that
// indicate local setup succeeded while the peer could not be reached or denied
// access.
type LinkFailureCode string

const (
	LinkFailureNone            LinkFailureCode = ""
	LinkFailurePeerUnreachable LinkFailureCode = "peer_unreachable"
	LinkFailurePeerForbidden   LinkFailureCode = "peer_forbidden"
)

// ParseLinkFailureCode parses a raw string into the closed LinkFailureCode set.
func ParseLinkFailureCode(s string) (LinkFailureCode, error) {
	switch LinkFailureCode(s) {
	case LinkFailureNone:
		return LinkFailureNone, nil
	case LinkFailurePeerUnreachable:
		return LinkFailurePeerUnreachable, nil
	case LinkFailurePeerForbidden:
		return LinkFailurePeerForbidden, nil
	default:
		return LinkFailureNone, fmt.Errorf("invalid link failure code %q", s)
	}
}

// FormatFallbackAddCommand builds the xk hosts add command to run on the peer
// machine when this host could not link back automatically.
func FormatFallbackAddCommand(selfURL, name string) string {
	u := strings.TrimSpace(selfURL)
	if u == "" {
		return ""
	}
	if n := strings.TrimSpace(name); n != "" {
		return fmt.Sprintf("xk hosts add %s --name %s", u, n)
	}
	return fmt.Sprintf("xk hosts add %s", u)
}
