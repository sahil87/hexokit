package main

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"rk/internal/gigsettings"
	"rk/internal/riff"
	"rk/internal/updatecheck"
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

const (
	gigVersionDoctorTimeout = 2 * time.Second
	// minGigVersion is the first gig release that carries the commands
	// hexokit's agent facts need (`clis --json --full`, `skills dirs`), in
	// addition to the preset editor.
	minGigVersion = "v0.5.3"
)

var gigVersionFn = readGigVersion

// readGigVersion accepts gig's version banner or a bare token on its first non-empty line.
func readGigVersion(ctx context.Context) (string, error) {
	out, err := gigsettings.Exec(ctx, gigsettings.Call{Args: []string{"--version"}})
	if err != nil {
		return "", err
	}
	line, _, _ := strings.Cut(strings.TrimSpace(string(out.Stdout)), "\n")
	version := strings.TrimSpace(strings.TrimPrefix(line, "gig version "))
	if version == "" || len(strings.Fields(version)) != 1 {
		return "", fmt.Errorf("unrecognized gig version output: %q", line)
	}
	return version, nil
}

// gigVersionCheck enforces gig's version floor: the release that carries the
// agent-facts commands (`clis --json --full`, `skills dirs`) and the preset
// editor. gig is required, so a missing binary fails with the install hint
// rather than skipping.
func gigVersionCheck() doctorCheck {
	const name = "gig version"
	ctx, cancel := context.WithTimeout(context.Background(), gigVersionDoctorTimeout)
	defer cancel()
	version, err := gigVersionFn(ctx)
	if errors.Is(err, gigsettings.ErrNotInstalled) {
		return doctorCheck{
			Name: name, failLabel: name + " not installed",
			Hint: "install gig with shll install (brew install sahil87/tap/gig)",
		}
	}
	if err != nil {
		return doctorCheck{Name: name, failLabel: name + " unreadable", Hint: err.Error()}
	}
	installed := strings.TrimPrefix(version, "v")
	minimum := strings.TrimPrefix(minGigVersion, "v")
	// AnyIncrease compares numeric components. A prerelease of the minimum
	// version still predates that release.
	if updatecheck.AnyIncrease(installed, minimum) || strings.HasPrefix(installed, minimum+"-") {
		return doctorCheck{
			Name: name, failLabel: name + " " + version,
			Hint: "hexokit needs gig " + minGigVersion + " or newer (installed " + version + "). Update gig with shll update gig.",
		}
	}
	return doctorCheck{Name: name, OK: true}
}
