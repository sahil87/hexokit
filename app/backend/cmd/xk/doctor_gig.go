package main

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"hexokit/internal/gigsettings"
	"hexokit/internal/riff"
	"hexokit/internal/updatecheck"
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
		return doctorCheck{Name: name, OK: false, failLabel: name + " misregistered", Hint: "run xk agent setup to re-register"}
	}
	return doctorCheck{Name: name, OK: false, failLabel: name + " not registered", Hint: "run xk agent setup"}
}

const (
	gigVersionDoctorTimeout = 2 * time.Second
	// minGigVersion is the first gig release that carries `gig switch --prepare --json`
	// and `preset ls --json` `session` metadata, in addition to agent facts
	// (`clis --json --full`, `skills dirs`, `events`) and the preset editor.
	minGigVersion = "v0.5.17"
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

// gigMeetsFloor reports whether an installed gig version satisfies the floor.
// AnyIncrease compares numeric components; a prerelease of the minimum still
// predates that release.
func gigMeetsFloor(version string) bool {
	installed := strings.TrimPrefix(version, "v")
	minimum := strings.TrimPrefix(minGigVersion, "v")
	return !updatecheck.AnyIncrease(installed, minimum) && !strings.HasPrefix(installed, minimum+"-")
}

// gigVersionProblem turns a version probe into the one user-facing error: the
// install hint, an unreadable probe, or a too-old gig naming both versions.
// nil means the version is fine.
func gigVersionProblem(version string, err error) error {
	if err != nil {
		if errors.Is(err, gigsettings.ErrNotInstalled) {
			return errors.New("gig is not installed — install it with shll install (brew install sahil87/tap/gig)")
		}
		return fmt.Errorf("gig --version failed: %w", err)
	}
	if !gigMeetsFloor(version) {
		return fmt.Errorf("gig %s is too old: hexokit needs gig %s or newer — update gig with shll update gig", version, minGigVersion)
	}
	return nil
}

// gigVersionCheck enforces gig's version floor: the release that carries the
// agent-facts commands (`clis --json --full`, `skills dirs`, `events`) and the
// preset editor. The probe's raw result travels back so the agent-hooks row
// reuses it instead of running gig again.
func gigVersionCheck() (doctorCheck, string, error) {
	const name = "gig version"
	ctx, cancel := context.WithTimeout(context.Background(), gigVersionDoctorTimeout)
	defer cancel()
	version, err := gigVersionFn(ctx)
	if errors.Is(err, gigsettings.ErrNotInstalled) {
		return doctorCheck{
			Name: name, failLabel: name + " not installed",
			Hint: "install gig with shll install (brew install sahil87/tap/gig)",
		}, version, err
	}
	if err != nil {
		return doctorCheck{Name: name, failLabel: name + " unreadable", Hint: err.Error()}, version, err
	}
	if !gigMeetsFloor(version) {
		return doctorCheck{
			Name: name, failLabel: name + " " + version,
			Hint: fmt.Sprintf("hexokit needs gig %s or newer (installed %s). Update gig with shll update gig.", minGigVersion, version),
		}, version, nil
	}
	return doctorCheck{Name: name, OK: true}, version, nil
}
