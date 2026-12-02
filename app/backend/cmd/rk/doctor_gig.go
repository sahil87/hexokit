package main

import (
	"context"
	"errors"
	"slices"
	"time"

	"rk/internal/riff"
)

// gigHookDoctorTimeout bounds the `gig hook ls` probe.
const gigHookDoctorTimeout = 10 * time.Second

// gigHooksFn is the seam for the `gig hook ls` read.
var gigHooksFn = riff.GigHooks

// gigContextHookCheck reports whether the hexokit context hook is registered
// with gig, which is what makes a `gig` lookup inside a hexokit pane follow the
// pane's tab, group or workspace preset. A machine without gig passes with a
// note (gig is optional); a missing, misregistered or unreadable hook fails
// with the command that fixes it.
func gigContextHookCheck() doctorCheck {
	const name = "gig context hook"
	ctx, cancel := context.WithTimeout(context.Background(), gigHookDoctorTimeout)
	defer cancel()
	hooks, err := gigHooksFn(ctx)
	switch {
	case errors.Is(err, riff.ErrGigMissing):
		return doctorCheck{Name: name, OK: true, Note: "gig not installed — skipped"}
	case err != nil:
		return doctorCheck{Name: name, OK: false, failLabel: name + " unreadable", Hint: "gig hook ls failed: " + err.Error()}
	}
	for _, h := range hooks {
		if h.Name != riff.GigHookName {
			continue
		}
		if slices.Equal(h.Argv, riff.GigHookArgv()) {
			return doctorCheck{Name: name, OK: true}
		}
		return doctorCheck{Name: name, OK: false, failLabel: name + " misregistered", Hint: "run rk agent setup to re-register"}
	}
	return doctorCheck{Name: name, OK: false, failLabel: name + " not registered", Hint: "run rk agent setup"}
}
