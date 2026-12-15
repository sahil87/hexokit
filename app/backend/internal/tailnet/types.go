// Package tailnet embeds Tailscale (tsnet) inside rk, providing an HTTPS
// tailnet listener guarded by WhoIs identity verification, cert-gated
// readiness, host `tailscale serve` coexistence detection, and live status
// snapshots. It is a pure leaf package: it never imports internal/settings or
// internal/tmux so internal/settings can use its validators without cycles.
package tailnet

import (
	"errors"
	"fmt"
)

// ErrDisabled is returned by control operations (Login, Retry) when Tailscale
// is turned off. Callers map it to HTTP 409 Conflict.
var ErrDisabled = errors.New("tailscale is disabled")

// ErrNotReady is returned by outbound dialing when embedded tsnet is enabled
// but has not reached StateReady yet.
var ErrNotReady = errors.New("tailscale is not ready")

// State is the closed set of embedded tsnet lifecycle states.
type State string

const (
	StateOff           State = "off"
	StateStarting      State = "starting"
	StateNeedsLogin    State = "needs_login"
	StateNeedsApproval State = "needs_approval"
	StateTailnetLock   State = "tailnet_lock"
	StateWaitingCert   State = "waiting_cert"
	StateReady         State = "ready"
	StateError         State = "error"
)

var validStates = map[State]bool{
	StateOff:           true,
	StateStarting:      true,
	StateNeedsLogin:    true,
	StateNeedsApproval: true,
	StateTailnetLock:   true,
	StateWaitingCert:   true,
	StateReady:         true,
	StateError:         true,
}

// ParseState parses a raw string into the closed State set.
func ParseState(s string) (State, error) {
	st := State(s)
	if !validStates[st] {
		return "", fmt.Errorf("invalid tailnet state %q", s)
	}
	return st, nil
}

// String returns the wire string value of State.
func (s State) String() string {
	return string(s)
}

// Config is the pure-data input passed into Manager by settings/daemon wiring.
type Config struct {
	Enabled             bool
	Hostname            string
	AllowTailnetMembers bool
	ControlURL          string
}

// Status is the immutable wire snapshot emitted for GET /api/tailscale/status,
// POST /api/tailscale/*, and /ws/state `event: tailscale`.
type Status struct {
	State                 State  `json:"state"`
	Enabled               bool   `json:"enabled"`
	DesiredHostname       string `json:"desiredHostname,omitempty"`
	AssignedHostname      string `json:"assignedHostname,omitempty"`
	HostnameSuffixed      bool   `json:"hostnameSuffixed,omitempty"`
	FQDN                  string `json:"fqdn,omitempty"`
	URL                   string `json:"url,omitempty"`
	AuthURL               string `json:"authUrl,omitempty"`
	LockCommand           string `json:"lockCommand,omitempty"`
	Account               string `json:"account,omitempty"`
	Tailnet               string `json:"tailnet,omitempty"`
	AllowTailnetMembers   bool   `json:"allowTailnetMembers"`
	Tagged                bool   `json:"tagged,omitempty"`
	HostTailscaleServeURL string `json:"hostTailscaleServeUrl,omitempty"`
	CanonicalURL          string `json:"canonicalUrl,omitempty"`
	Error                 string `json:"error,omitempty"`
	Hint                  string `json:"hint,omitempty"`
	DocsURL               string `json:"docsUrl,omitempty"`
}
