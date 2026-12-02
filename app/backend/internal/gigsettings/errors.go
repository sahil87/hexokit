package gigsettings

import (
	"strings"
)

// ValidationError is a request refused before any exec (HTTP 400).
type ValidationError struct{ Msg string }

func (e *ValidationError) Error() string { return e.Msg }

// RefusedError is a write gig refused (exit 1 with an error envelope); nothing
// changed. Message is gig's own text (HTTP 400).
type RefusedError struct{ Message string }

func (e *RefusedError) Error() string { return e.Message }

// UsageError is gig rejecting the argv hexokit built — a hexokit bug (HTTP 500).
type UsageError struct{ Message string }

func (e *UsageError) Error() string { return e.Message }

// UnavailableError is gig failing to give a usable answer: a timeout, output
// that is not a schema-1 envelope, or a failure without an error envelope
// (HTTP 502).
type UnavailableError struct{ Msg string }

func (e *UnavailableError) Error() string { return e.Msg }

// PartialWriteError reports a multi-step operation that stopped at its first
// failing step (HTTP 502). Landed lists the steps already durable.
type PartialWriteError struct {
	Landed []string
	Failed string
	Stderr string
}

func (e *PartialWriteError) Error() string {
	msg := e.Failed + " failed"
	if e.Stderr != "" {
		msg += ": " + e.Stderr
	}
	if len(e.Landed) > 0 {
		msg += ". Already done: " + strings.Join(e.Landed, "; ")
	}
	return msg
}

// BindingsError reports a failure to list the tmux options naming a preset
// (HTTP 502). It is raised before gig runs, so nothing changed.
type BindingsError struct{ Err error }

func (e *BindingsError) Error() string {
	return "could not list the workspace, group and tab agent-preset options; nothing was changed: " + e.Err.Error()
}

func (e *BindingsError) Unwrap() error { return e.Err }
