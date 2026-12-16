// Package wt wraps the fab-kit `wt` worktree CLI for host-app operations
// (Constitution III — wrap, don't reinvent). It carries exactly the two calls
// the Open-in-App feature needs:
//
//   - ListApps — `wt open --list --json`, the host-detected app registry,
//     filtered to GUI launch targets (locus "gui"; see parseApps). The flag
//     MUST NOT be assumed to exist at runtime: an absent wt, an older wt
//     (unknown flag), or malformed output all surface as an error the API
//     layer degrades to an empty registry (fail-silent toolkit discipline).
//   - Open — `wt open <path> -a <app>`, the non-interactive launch path that
//     exists in wt today.
//
// All subprocess calls use exec.CommandContext with explicit argument slices
// and their own timeouts (Constitution I / Process Execution) — callers'
// contexts bound the calls further but never extend them.
package wt

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"hexokit/internal/stdioexec"
)

const (
	// ListTimeout bounds `wt open --list --json` — a read-only registry probe.
	ListTimeout = 5 * time.Second
	// OpenTimeout bounds `wt open <path> -a <app>` — a non-interactive app
	// launch (spawn-and-return, not a build-class operation).
	OpenTimeout = 10 * time.Second
)

// App is one host-detected launch target from `wt open --list --json`.
// Kind is advisory (editor|terminal|file-manager today); unknown values pass
// through untouched. Locus scopes where the target acts (gui|session|caller|
// host) — only "gui" rows are launchable host apps; Default marks wt's
// detected default app and is only meaningful on rows that survive the gui
// filter.
type App struct {
	ID      string `json:"id"`
	Label   string `json:"label"`
	Kind    string `json:"kind,omitempty"`
	Locus   string `json:"locus,omitempty"`
	Default bool   `json:"default,omitempty"`
}

// ListApps runs `wt open --list --json` and returns the parsed registry.
// Errors (wt absent, unknown flag on an older wt, non-zero exit, non-JSON
// output) are returned as-is — the API layer owns the fail-silent-to-[]
// degradation so it stays observable and testable there.
func ListApps(parent context.Context) ([]App, error) {
	res, err := stdioexec.DefaultPool.Run(parent, stdioexec.Call{
		Binary:  "wt",
		Args:    []string{"open", "--list", "--json"},
		Timeout: ListTimeout,
	})
	if err != nil {
		return nil, fmt.Errorf("wt open --list --json: %w: %s", err, strings.TrimSpace(string(res.Stderr)))
	}
	return parseApps(res.Stdout)
}

// parseApps decodes the registry JSON tolerantly: the payload must be a JSON
// array of objects; each entry requires non-empty `id` and `label` fields and
// a `locus` of "gui" or absent/empty (entries failing either are skipped, not
// fatal); unknown fields are ignored (forward-compat with whatever wt adds
// later). The locus filter drops the non-GUI action rows a locus-aware wt
// emits (open_here, tmux_window, copy_*, …); an absent or empty locus is kept
// because pre-locus registries carried only GUI apps. Pure — testable without a wt
// invocation.
func parseApps(data []byte) ([]App, error) {
	var raw []App
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, fmt.Errorf("parsing wt app registry: %w", err)
	}
	apps := make([]App, 0, len(raw))
	for _, a := range raw {
		if a.ID == "" || a.Label == "" {
			continue
		}
		if a.Locus != "" && a.Locus != "gui" {
			continue
		}
		apps = append(apps, a)
	}
	return apps, nil
}

// Open runs `wt open <path> -a <app>`, launching the host app on the given
// folder. The caller is responsible for validating path and app BEFORE this
// call (Constitution I — nothing user-supplied reaches exec unchecked); this
// wrapper only shapes the argv and bounds the subprocess.
func Open(parent context.Context, path, app string) error {
	res, err := stdioexec.DefaultPool.Run(parent, stdioexec.Call{
		Binary:  "wt",
		Args:    []string{"open", path, "-a", app},
		Timeout: OpenTimeout,
	})
	if err != nil {
		out := strings.TrimSpace(string(res.Stdout) + "\n" + string(res.Stderr))
		return fmt.Errorf("wt open %s -a %s: %w: %s", path, app, err, out)
	}
	return nil
}
