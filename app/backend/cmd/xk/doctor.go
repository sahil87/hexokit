package main

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"

	"hexokit/internal/apphome"
	"hexokit/internal/codebridge"
	"hexokit/internal/codeserver"
	"hexokit/internal/config"
	"hexokit/internal/cron"
	"hexokit/internal/daemon"
	"hexokit/internal/daemon/autostart"
	"hexokit/internal/fabconfig"
	"hexokit/internal/gigfacts"
	"hexokit/internal/gui"
	"hexokit/internal/homemigrate"
	"hexokit/internal/hop"
	"hexokit/internal/mcp"
	"hexokit/internal/portpolicy"
	"hexokit/internal/settings"
	"hexokit/internal/tailnet"
	"hexokit/internal/tmux"

	"github.com/spf13/cobra"
	"golang.org/x/term"
)

// tmuxVersionProbe is the seam for the PATH tmux version probe, shared by the
// doctor tmux row and the serve-startup warning — tests substitute it to
// drive the below-floor / unknown branches without a real tmux.
var tmuxVersionProbe = tmux.CurrentVersion

// tmuxServerList / tmuxServerVersionProbe are the seams for the drift sweep
// (live-server enumeration + per-server version probe) — tests substitute
// them to drive every drift branch without live tmux servers.
var (
	tmuxServerList         = tmux.ListServers
	tmuxServerVersionProbe = tmux.ServerVersion
)

// ephemeralServersList is the seam for the ephemeral-servers check — tests
// substitute it to drive the nonzero/zero/enumeration-error branches without
// live tmux servers.
var ephemeralServersList = tmux.EphemeralServers

// doctorCheck is one dependency check in the --json report. `ok` is the pass
// flag; `warn` marks an advisory warning that renders [WARN] while keeping
// `ok: true` and exit 0; `hint` carries the remediation string on failure
// (empty when ok); `note` carries informational state on a passing check (e.g.
// an optional artifact reported as not installed).
type doctorCheck struct {
	Name string `json:"name"`
	OK   bool   `json:"ok"`
	Warn bool   `json:"warn,omitempty"`
	Hint string `json:"hint,omitempty"`
	Note string `json:"note,omitempty"`
	// failLabel overrides the human [FAIL] row's default "<name> not found"
	// lead-in for checks whose failures are not absences (the shim check fails
	// on mis-wiring, not on a missing binary). Unexported on purpose: it is
	// human rendering only and never appears in --json.
	failLabel string
}

// doctorReport is the top-level --json document. `ok` is the overall verdict:
// worst-check-wins — false when any check failed (Principle 4 aggregation rule).
type doctorReport struct {
	OK     bool          `json:"ok"`
	Checks []doctorCheck `json:"checks"`
}

// runDoctorChecks performs every dependency check and returns the structured
// report. It is pure of any output stream so both the human and JSON renderers
// consume the same result — the single source of truth for the verdict.
func runDoctorChecks() doctorReport {
	report := doctorReport{OK: true}

	if _, err := findRealTmux(os.Getenv("PATH"), ""); err != nil {
		report.Checks = append(report.Checks, doctorCheck{Name: "tmux", OK: false, Hint: tmux.InstallHint(runtime.GOOS, exec.LookPath)})
		report.OK = false
	} else {
		report.Checks = append(report.Checks, tmuxVersionCheck())
	}

	if home, err := os.UserHomeDir(); err == nil {
		for _, c := range []doctorCheck{
			tmuxGuardShimCheck(home, os.Getenv("PATH"), exec.LookPath),
			browserShimCheck(home, os.Getenv("PATH"), exec.LookPath, os.Getenv),
		} {
			report.Checks = append(report.Checks, c)
			report.OK = report.OK && c.OK
		}
	}

	// code-server (260811-a2bo) — the daemon-managed editor behind /code/.
	// Always WARN-shaped (OK with a note), never a FAIL: an absent or
	// not-yet-started editor must not fail doctor — daemon start itself only
	// warns and continues (internal/daemon ensureCodeServer). home may be ""
	// when unresolvable — the managed-install rung is then skipped.
	home, _ := os.UserHomeDir()
	report.Checks = append(report.Checks, codeServerCheck(home, exec.LookPath, dialTCP))

	// code bridge — the rk-code-bridge extension behind `rk code exec`,
	// installed by `rk code-server install`/`update`. Always OK-shaped (the
	// code-server posture): absence is a note, never a verdict flipper.
	report.Checks = append(report.Checks, codeBridgeCheck(codeserver.ExtensionsDir(home), codeBridgeEmbeddedVersion(), codeBridgeLiveHostCount))

	// gui — the host desktop surface (the rk-gui session + RFB relay).
	// Always OK-shaped: off is the default and not-running is a state, never
	// a dependency failure. See guiDoctorCheck.
	report.Checks = append(report.Checks, guiDoctorCheck())

	// openai-mcp: the ChatGPT connector's tunnel-client. Always OK-shaped
	// (the gui posture). See openAIMCPDoctorCheck.
	report.Checks = append(report.Checks, openAIMCPDoctorCheck())

	// gig context hook: the hook that makes gig lookups inside a hexokit pane
	// follow the pane's tab/group/workspace preset. A missing hook flips the
	// verdict; no gig at all does not.
	gigHook := gigContextHookCheck()
	report.Checks = append(report.Checks, gigHook)
	if !gigHook.OK {
		report.OK = false
	}

	gigVersion, gigVersionValue, gigVersionErr := gigVersionCheck()
	report.Checks = append(report.Checks, gigVersion)
	if !gigVersion.OK {
		report.OK = false
	}

	// pr hooks: one row per repo in operator.pr_hooks (or a single off row).
	// Always OK-shaped — see prHooksDoctorChecks.
	report.Checks = append(report.Checks, prHooksDoctorChecks()...)

	// mcp — the policy-table drift guard. Unlike the state rows above, a table
	// that cannot resolve is a real defect, so this row is a verdict flipper.
	c, mcpTools := mcpDoctorCheck()
	report.Checks = append(report.Checks, c)
	if !c.OK {
		report.OK = false
	}

	// mcp route — the daemon's /mcp streamable-HTTP transport, probed over the
	// resolved origin. Always OK-shaped (the code-server state posture): a
	// stopped or pre-route daemon is a state, not a dependency failure — the
	// mcp row above remains the verdict flipper. The tool count rides the
	// drift guard's resolution (0 when it failed, dropping the tools suffix).
	report.Checks = append(report.Checks, mcpRouteDoctorCheck(context.Background(), mcpTools))

	// tailscale — embedded tsnet and host tailscale serve state, probed over
	// the resolved origin. Always OK-shaped (verdict-neutral): off is the
	// default and transient/login states are never dependency failures.
	report.Checks = append(report.Checks, tailscaleDoctorCheck())

	// Ephemeral servers — informational hygiene count, always OK-shaped (the
	// code-server/drift posture): scratch servers are deliberate creator
	// opt-in, never a dependency failure.
	report.Checks = append(report.Checks, ephemeralServersCheck())

	// Agent hooks — the rk-owned settings.json hook entries' install state:
	// stale generations still write the retired option names, a gen-3 hook
	// whose embedded rk path dangles writes nothing at all, and an agent CLI on
	// PATH without hooks never reports pane state (WARN-shaped, never a FAIL).
	if home != "" {
		c := agentHooksCheck(home, gigVersionValue, gigVersionErr, eventsStatusFn)
		report.Checks = append(report.Checks, c)
		if !c.OK {
			report.OK = false
		}
	}

	// Legacy tmux options — informational count of live servers still carrying
	// the pre-scope-named option keys, always OK-shaped: the attach/adopt-time
	// sweep is the healer, doctor only reports.
	report.Checks = append(report.Checks, legacyOptionsCheck())

	// tmux config — the managed-conf ownership/drift row, always OK-shaped
	// (informational only: remediation is the note's recipe, never a failure).
	report.Checks = append(report.Checks, tmuxConfigCheck())

	// ~/.rk — the one-shot move's end state: absent, a held-back
	// tenant (warn in the note), or MOVED.md with the remaining user-owned
	// files. Always OK-shaped — doctor diagnoses, the daemon-start move heals.
	if home != "" {
		report.Checks = append(report.Checks, rkHomeCheck(home))
	}

	// Legacy run-kit homes — the daemon-start deletion's guard evaluation,
	// read-only here: absent, present with the guard that holds it back, cb/
	// retained for a live code-bridge host, or pending deletion. Always
	// OK-shaped (doctor diagnoses, the daemon start heals).
	{
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		for _, st := range legacyHomesFn(ctx) {
			report.Checks = append(report.Checks, legacyHomeCheck(st))
		}
		cancel()
	}

	// Cron ticker — configuration + disk facts only (the setting state and
	// the cron state dir's resolvability), always OK-shaped: doctor runs in a
	// separate process from the daemon, so live goroutine state is not
	// reportable and nothing here may fail the report.
	report.Checks = append(report.Checks, cronTickerCheck())

	// Daemon autostart — the registration state, always OK-shaped: off is the
	// default and login-only is a state, never a dependency failure, so the
	// row can never flip the verdict.
	report.Checks = append(report.Checks, autostartCheck(autostartStatusFn))

	// Locale — whether this process and the rk-daemon server's global env pass
	// tmux's client UTF-8 rule, always OK-shaped: the process side is already
	// repaired at startup (only the forced record can say the host lacked a
	// locale) and a locale-less server is a state its panes inherit, never a
	// dependency failure.
	report.Checks = append(report.Checks, localeCheck(localeForced, os.LookupEnv, daemonGlobalEnv))

	// Set-but-ignored env vars: RK_SSH_HOST no longer has any reader (the
	// ssh_host setting is the only source), so a row appears ONLY when it is
	// set — steady-state output stays noise-free.
	if c, ok := removedEnvCheck(); ok {
		report.Checks = append(report.Checks, c)
		if !c.OK {
			report.OK = false
		}
	}

	// Stale project riff: block — the riff preset layer moved to run-kit's own
	// riff_presets setting, so a leftover top-level riff: key in the cwd repo's
	// fab/project/config.yaml is silently ignored at spawn. Advisory only,
	// WARN-shaped (the removedEnvCheck "second return false → no row" pattern,
	// but never flipping the verdict — a third-party repo's stale config must
	// not fail rk doctor).
	if cwd, err := os.Getwd(); err == nil {
		if repoRoot := config.FindGitRoot(cwd); repoRoot != "" && fabconfig.IsFabProject(repoRoot) {
			if c, ok := riffPresetsBlockCheck(repoRoot, fabconfig.HasTopLevelKey); ok {
				report.Checks = append(report.Checks, c)
			}
		}
	}

	// Ports — the effective daemon port against the reserved blocks
	// (portpolicy). Always OK-shaped (the code-server/ephemeral posture): a
	// collision is advisory only — warn, never refuse, never a verdict flipper.
	report.Checks = append(report.Checks, portsDoctorCheck(config.Load()))

	// Port pin — the home migration pins existing installs at the legacy
	// daemon port; once the default moves, nudge pinned installs toward it.
	// Advisory only, OK-shaped (the removedEnvCheck "second return false → no
	// row" pattern): no row while the pin is dormant or overridden.
	if c, ok := portPinCheck(settings.Load().Port, portpolicy.DaemonDefault, portpolicy.DaemonLegacy, rkPortOverride()); ok {
		report.Checks = append(report.Checks, c)
	}

	// hop — optional personal repo registry powering ⌘N and NewSheet.
	// Always OK-shaped (the code-server/gui posture): missing or unconfigured
	// hop never fails doctor.
	report.Checks = append(report.Checks, hopDoctorCheck())

	return report
}

var hopListFn = func(ctx context.Context) (hop.ListResult, error) {
	return hop.NewClient().List(ctx)
}

func hopDoctorCheckFrom(res hop.ListResult, err error) doctorCheck {
	check := doctorCheck{Name: "hop", OK: true}
	if err != nil {
		check.Note = fmt.Sprintf("probe failed (%v)", err)
		return check
	}
	//exhaustive:enforce
	switch res.Status {
	case hop.StatusMissing:
		check.Note = "not installed (optional — repo launcher)"
	case hop.StatusUnconfigured:
		check.Note = "not configured — run 'hop add -r ~/code' to register repos"
	case hop.StatusReady:
		if res.ConfigPath != "" {
			check.Note = fmt.Sprintf("ready (%d repos in %s)", len(res.Repos), res.ConfigPath)
		} else {
			check.Note = fmt.Sprintf("ready (%d repos)", len(res.Repos))
		}
	}
	return check
}

func hopDoctorCheck() doctorCheck {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return hopDoctorCheckFrom(hopListFn(ctx))
}

// portPinCheck advises an install pinned at the pre-rename daemon port how to
// move to the current default. OK-shaped with a Note, never a verdict
// flipper; the second return value is false when no row should appear (the
// removedEnvCheck pattern). The row fires only when config.yaml's port equals
// the legacy default, the current default has moved off it, and RK_PORT is
// not overriding — so it stays dormant while DaemonDefault == DaemonLegacy.
// Pure over its inputs so table tests can inject both policy constants.
func portPinCheck(pinned, def, legacy int, envOverride bool) (doctorCheck, bool) {
	if pinned != legacy || def == legacy || envOverride {
		return doctorCheck{}, false
	}
	return doctorCheck{
		Name: "port pin",
		OK:   true,
		Note: fmt.Sprintf("pinned at :%d (kept through the HexoKit rename); new installs default to :%d — to move: set port: %d in ~/.config/hexokit/config.yaml, xk daemon restart, then re-point Tailscale Serve, bookmarks/phone shortcuts, and MCP clients at :%d/mcp",
			pinned, def, def, def),
	}, true
}

// rkPortOverride reports whether RK_PORT is set to a valid port — while it
// wins over config.yaml anyway, the pin row stays quiet.
func rkPortOverride() bool {
	v := os.Getenv(config.PortEnvVar)
	if v == "" {
		return false
	}
	p, err := strconv.Atoi(v)
	return err == nil && p >= 1 && p <= 65535
}

// portsDoctorCheck reports the effective daemon port and the reserved port
// blocks (portpolicy). Always OK-shaped, never a verdict flipper: a collision
// leads the note with a warning naming the block(s), the actual colliding
// footprint port(s), and the remedy env var(s), followed by the full resolved
// footprint — a code-server-only collision is never attributed to the daemon
// port. A working daemon may already sit inside a block, so the row stays
// advisory. Collisions come from reservedCollisions, the same read serve and
// `rk ports` use (dev builds exempt the rig block). Pure over the resolved
// config for table testing.
func portsDoctorCheck(cfg config.Config) doctorCheck {
	check := doctorCheck{Name: "ports", OK: true}
	daemonFrag := fmt.Sprintf("daemon :%d", cfg.Port)
	if cfg.Port == portpolicy.DaemonDefault {
		daemonFrag += " (default)"
	}
	reserved := "reserved: " + portpolicy.Summary()
	if blocks := reservedCollisions(cfg); len(blocks) > 0 {
		details := make([]string, len(blocks))
		seen := map[string]bool{}
		var envVars []string
		for i, b := range blocks {
			ports, envs := footprintSummary(blockFootprintHits(cfg, b))
			details[i] = b.String() + ": " + ports
			for _, e := range envs {
				if !seen[e] {
					seen[e] = true
					envVars = append(envVars, e)
				}
			}
		}
		footprint := daemonFrag
		if cs := cfg.ResolvedCodeServerPort(); cs != 0 {
			footprint += fmt.Sprintf("; code-server :%d", cs)
		}
		check.Note = fmt.Sprintf("WARNING: port inside reserved block(s) %s — set %s outside; %s; %s",
			strings.Join(details, "; "), strings.Join(envVars, " / "), footprint, reserved)
		return check
	}
	check.Note = fmt.Sprintf("%s; %s", daemonFrag, reserved)
	return check
}

// localeForced / daemonGlobalEnv are the seams for the locale row — tests
// substitute them to drive every note shape without touching the real
// environment or a live tmux server.
var (
	localeForced    = tmux.ForcedLocale
	daemonGlobalEnv = func(ctx context.Context) (map[string]string, error) {
		return tmux.ServerGlobalEnv(ctx, daemon.ServerSocket)
	}
)

// localeCheck reports whether the rk process and the rk-daemon tmux server's
// global environment satisfy tmux's client UTF-8 rule (tmux.LocaleStatus).
// Always OK-shaped. The process fragment reads the forced-locale record
// because EnsureUTF8Locale has already repaired the environment by the time
// any check runs. The server fragment matters because panes born in that
// server inherit its global env, not rk's: an Electron- or launchd-born
// server stays locale-less until `rk daemon restart --full`. Remediation
// rides the note — the human renderer prints Hint only on FAIL rows. A gone
// server (nil env) omits the fragment; any other probe error degrades to a
// skip note.
func localeCheck(forced func() (string, string, bool), lookup func(string) (string, bool), probe func(context.Context) (map[string]string, error)) doctorCheck {
	check := doctorCheck{Name: "locale", OK: true}
	var frags []string
	if name, value, ok := forced(); ok {
		frags = append(frags, fmt.Sprintf("process: no UTF-8 locale in environment; forced %s=%s", name, value))
	} else if name, value, utf8 := tmux.LocaleStatus(lookup); utf8 {
		frags = append(frags, fmt.Sprintf("process: %s=%s", name, value))
	} else {
		frags = append(frags, "process: no UTF-8 locale in environment")
	}

	ctx, cancel := context.WithTimeout(context.Background(), tmux.TmuxTimeout)
	defer cancel()
	env, err := probe(ctx)
	switch {
	case err != nil:
		frags = append(frags, fmt.Sprintf("%s server env: probe skipped — %v", daemon.ServerSocket, err))
	case env == nil:
		// Server not running: nothing to report.
	default:
		name, value, utf8 := tmux.LocaleStatus(func(k string) (string, bool) {
			v, ok := env[k]
			return v, ok
		})
		if utf8 {
			frags = append(frags, fmt.Sprintf("%s server: %s=%s", daemon.ServerSocket, name, value))
		} else {
			frags = append(frags, fmt.Sprintf("%s server env: no UTF-8 locale — panes born there run without one; run 'xk daemon restart --full' from a terminal with LANG set", daemon.ServerSocket))
		}
	}
	check.Note = strings.Join(frags, "; ")
	return check
}

// cronTickerCheck reports the cron ticker's configuration facts: the
// cron_ticker setting state and the cron state dir's resolvability/path.
// Always OK-shaped (the ephemeral/tmux-config posture) — informational only,
// never a verdict flipper.
func cronTickerCheck() doctorCheck {
	check := doctorCheck{Name: "cron ticker", OK: true}
	state := "on"
	if !settings.Load().CronTicker {
		state = "off"
	}
	dir, err := cron.DefaultDir()
	if err != nil {
		check.Note = fmt.Sprintf("cron_ticker %s; state dir unresolvable: %v", state, err)
		return check
	}
	check.Note = fmt.Sprintf("cron_ticker %s; state dir %s", state, dir)
	return check
}

// autostartStatusFn is the seam for the doctor autostart row: tests replace it
// so no check reaches a real service manager. It resolves the backend through
// autostartBackendFn so doctor and the CLI verbs share one GOOS seam.
var autostartStatusFn = func(ctx context.Context) (autostart.Status, error) {
	b, err := autostartBackendFn()
	if err != nil {
		return autostart.Status{}, err
	}
	return b.Status(ctx)
}

// autostartCheck reports the daemon autostart registration. Always OK-shaped
// (the cron-ticker posture): a missing backend or service manager degrades to
// an "unavailable" note. Remediation rides the note because the human
// renderer prints Hint only on FAIL rows.
func autostartCheck(status func(context.Context) (autostart.Status, error)) doctorCheck {
	check := doctorCheck{Name: "daemon autostart", OK: true}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	s, err := status(ctx)
	if err != nil {
		check.Note = fmt.Sprintf("unavailable — %v", err)
		return check
	}
	summary := s.Summary()
	frags := []string{summary}
	if s.Stale {
		check.Warn = true
		frags = append(frags, "registration stale — re-run 'xk daemon autostart on'")
	}
	if s.LastExitCode != nil && *s.LastExitCode != 0 {
		frag := fmt.Sprintf("last start exited %d", *s.LastExitCode)
		if s.LastResult != "" {
			frag += " (" + s.LastResult + ")"
		}
		frags = append(frags, frag)
	}
	switch {
	case strings.HasPrefix(summary, autostart.SummaryOff):
		frags = append(frags, "enable with 'xk daemon autostart on'")
	case summary == autostart.SummaryLoginNotBoot:
		frags = append(frags, "details: 'xk daemon autostart status'")
	}
	check.Note = strings.Join(frags, "; ")
	return check
}

// removedEnvCheck flags a set-but-ignored RK_SSH_HOST: the env read was
// removed (the ssh_host key in ~/.config/hexokit/config.yaml is the only
// ssh-host source), so a still-exported value silently does nothing. The
// second return value is false when the var is unset — no row, no noise.
func removedEnvCheck() (doctorCheck, bool) {
	if os.Getenv("RK_SSH_HOST") == "" {
		return doctorCheck{}, false
	}
	return doctorCheck{
		Name:      "RK_SSH_HOST",
		OK:        false,
		Hint:      "RK_SSH_HOST is no longer read — set the ssh_host key in ~/.config/hexokit/config.yaml",
		failLabel: "RK_SSH_HOST set but ignored",
	}, true
}

// riffPresetsBlockCheck advises when the repo's fab/project/config.yaml still
// carries a top-level riff: key — rk no longer reads it (riff presets live under
// riff_presets in ~/.config/hexokit/config.yaml). WARN-shaped: OK with a Note,
// never a verdict flipper. The second return value is false when the key is
// absent — no row, no noise (the removedEnvCheck pattern).
func riffPresetsBlockCheck(repoRoot string, hasKey func(string, string) bool) (doctorCheck, bool) {
	if !hasKey(repoRoot, "riff") {
		return doctorCheck{}, false
	}
	return doctorCheck{
		Name: "riff presets",
		OK:   true,
		Note: "fab/project/config.yaml has a riff: block that HexoKit no longer reads — define riff presets under riff_presets in ~/.config/hexokit/config.yaml",
	}, true
}

// ephemeralServersCheck reports the count of live servers carrying the
// @rk_ephemeral mark with the reap remediation hint. Always OK — the row is
// informational and must never flip the overall verdict. The enumeration
// rides the reaper's own semantics via tmux.EphemeralServers (live-only,
// _rk-ctl/rk-daemon hard-skipped, per-server failures isolated); an
// enumeration error degrades to an OK row naming the skip rather than
// blocking or failing doctor (the drift sweep's never-block posture).
func ephemeralServersCheck() doctorCheck {
	check := doctorCheck{Name: "ephemeral servers", OK: true}
	ctx, cancel := context.WithTimeout(context.Background(), tmux.TmuxTimeout)
	defer cancel()
	marked, err := ephemeralServersList(ctx)
	if err != nil {
		check.Note = fmt.Sprintf("skipped — enumeration failed: %v", err)
		return check
	}
	if len(marked) == 0 {
		check.Note = "none"
		return check
	}
	check.Note = fmt.Sprintf("%d live server(s) marked %s — sweep with `xk mux reap --ephemeral`", len(marked), tmux.EphemeralOption)
	return check
}

// legacyOptionsScanResult is one live server's legacy-option tally: how many
// pre-scope-named option keys it still holds at any scope, and whether rk
// manages it (the daemon sweep never touches an unmanaged server).
type legacyOptionsScanResult struct {
	Server  string
	Count   int
	Managed bool
}

// legacyOptionsScan is the seam for the legacy-options row — tests substitute
// it to drive every note shape without live tmux servers. The default
// enumerates only live servers via ListServers (a tmux command on a dead
// socket resurrects a server) and shares the migrator's table and scope walk
// via CountLegacyOptions.
var legacyOptionsScan = func(ctx context.Context) ([]legacyOptionsScanResult, error) {
	servers, err := tmux.ListServers(ctx)
	if err != nil {
		return nil, err
	}
	results := make([]legacyOptionsScanResult, 0, len(servers))
	for _, server := range servers {
		count, err := tmux.CountLegacyOptions(ctx, server)
		if err != nil {
			// One failing server (socket died mid-scan) must not abort the
			// whole row — count the rest (the per-carrier sweep posture).
			slog.Debug("legacy options scan: skipping server", "server", server, "err", err)
			continue
		}
		managed, err := tmux.IsManagedServer(ctx, server)
		if err != nil {
			slog.Debug("legacy options scan: managed check failed; skipping server", "server", server, "err", err)
			continue
		}
		results = append(results, legacyOptionsScanResult{Server: server, Count: count, Managed: managed})
	}
	return results, nil
}

// legacyOptionsCheck reports how many live servers still carry legacy option
// names (@color/@session_color) at any scope. Always OK-shaped (the
// ephemeral-servers posture — informational, never a verdict flipper):
// remediation is the attach/adopt-time sweep named in the note, never doctor
// itself (doctor diagnoses, it never migrates). External servers are counted
// with a distinct phrasing because the daemon will never heal those. An
// enumeration failure degrades to an OK row naming the skip.
func legacyOptionsCheck() doctorCheck {
	check := doctorCheck{Name: "legacy tmux options", OK: true}
	ctx, cancel := context.WithTimeout(context.Background(), tmux.TmuxTimeout)
	defer cancel()
	results, err := legacyOptionsScan(ctx)
	if err != nil {
		check.Note = fmt.Sprintf("skipped — enumeration failed: %v", err)
		return check
	}
	dirty, external := 0, 0
	for _, r := range results {
		if r.Count > 0 {
			dirty++
			if !r.Managed {
				external++
			}
		}
	}
	if dirty == 0 {
		check.Note = "none"
		return check
	}
	check.Note = fmt.Sprintf("%d server(s) still carry legacy option names (@color/@session_color) — attach from the dashboard or run `xk mux adopt <server>` to sweep", dirty)
	if external > 0 {
		check.Note += fmt.Sprintf(", of which %d external — HexoKit will not rewrite those", external)
	}
	return check
}

// tmuxVersionCheck is the passing tmux row, enriched with the probed version:
// the plain version at/above the floor, the shared below-floor message below
// it (WARN-shaped — the row stays OK, mirroring the code-server precedent;
// doctor is the detail view, not the enforcement point), and no note for an
// unknown version (never block on a parse). When the binary version is known
// and one or more running servers are strictly older, a single concise drift
// summary is appended and check.Warn is set (advisory [WARN], exit 0).
func tmuxVersionCheck() doctorCheck {
	check := doctorCheck{Name: "tmux", OK: true}
	ctx, cancel := context.WithTimeout(context.Background(), tmux.TmuxTimeout)
	defer cancel()
	v, ok := tmuxVersionProbe(ctx)
	if !ok {
		return check
	}
	if v.BelowFloor() {
		check.Note = tmux.UpgradeHint(runtime.GOOS, exec.LookPath, v.Raw)
	} else {
		check.Note = v.Raw
	}
	if drift := tmuxDriftSummary(v); drift != "" {
		check.Warn = true
		check.Note += "; " + drift
	}
	return check
}

// tmuxDriftSummary sweeps live tmux servers and returns one concise advisory
// summary when at least one server is still executing a version strictly older
// than the on-disk binary. Only servers ListServers confirmed live are probed
// (a tmux command on a dead socket can resurrect a server); enumeration errors
// and unknown server versions degrade silently so drift never fails or blocks.
func tmuxDriftSummary(binary tmux.Version) string {
	ctx, cancel := context.WithTimeout(context.Background(), tmux.TmuxTimeout)
	defer cancel()
	servers, err := tmuxServerList(ctx)
	if err != nil {
		return ""
	}
	var older []string
	for _, server := range servers {
		probeCtx, probeCancel := context.WithTimeout(context.Background(), tmux.TmuxTimeout)
		sv, ok := tmuxServerVersionProbe(probeCtx, server)
		probeCancel()
		if !ok || !sv.OlderThan(binary) {
			continue
		}
		older = append(older, fmt.Sprintf("%s: %s", server, sv.Raw))
	}
	if len(older) == 0 {
		return ""
	}
	return fmt.Sprintf("%d running server(s) on older tmux (%s) — upgrade at a quiet moment with: xk mux upgrade-tmux --all",
		len(older), strings.Join(older, ", "))
}

// tmuxConfigClassify is the seam for the managed-conf classifier — tests
// substitute it to drive every tmux config row state without fixture files.
var tmuxConfigClassify = tmux.ClassifyConfigFile

// tmuxUserOwnedPath is the seam for the user-owned resolution fact — tests
// substitute it to drive the tmux_conf-set branch.
var tmuxUserOwnedPath = tmux.UserOwnedConfigPath

// tmuxConfigCheck reports the managed tmux.conf's ownership/drift state.
// Always OK-shaped (the ephemeral/drift posture — the row is informational and
// must never flip the overall verdict); the note carries the state and, for
// drifted files, the migration recipe. Read-only: doctor diagnoses, it never
// migrates. When tmux_conf/RK_TMUX_CONF points rk at a user path, rk performs
// no ensure/refresh on it (settings.TmuxConf documents "you own everything"),
// so the row reports user-owned and skips drift analysis. Refresh notes carry
// the pane-creation caveat: history-limit-class options apply only to panes
// created after reload.
func tmuxConfigCheck() doctorCheck {
	check := doctorCheck{Name: "tmux config", OK: true}
	recipe := "move your customizations into ~/.config/hexokit/tmux.d/user.conf, then run `xk mux init-conf --force` to restore the managed file"
	if tmuxUserOwnedPath() {
		check.Note = "user-owned (tmux_conf set) — unmanaged"
		return check
	}
	// No resolvable home dir at init leaves DefaultConfigPath empty — there is
	// no managed path to classify, so report the skip instead of feeding "" to
	// the classifier (whose read error would render as a confusing
	// "state unreadable" note).
	if tmux.DefaultConfigPath == "" {
		check.Note = "skipped — home directory not resolvable, no managed path"
		return check
	}
	// A legacy ~/.rk/tmux.conf the migration deliberately left behind (not
	// byte-equal to the embed, so possibly hand-edited) outranks the new
	// path's state: its content is the one at risk of being forgotten.
	if home, err := os.UserHomeDir(); err == nil {
		legacy := filepath.Join(home, ".rk", "tmux.conf")
		if _, err := os.Stat(legacy); err == nil {
			check.Note = fmt.Sprintf("old config still at %s — %s", legacy, recipe)
			return check
		}
	}
	state, err := tmuxConfigClassify(tmux.DefaultConfigPath)
	if err != nil {
		check.Note = fmt.Sprintf("state unreadable: %v", err)
		return check
	}
	//exhaustive:enforce
	switch state {
	case tmux.ConfManagedCurrent:
		check.Note = "managed, current"
	case tmux.ConfManagedStale:
		check.Note = "managed, stale — refreshes on next daemon start (history-limit-class options apply only to panes created after the reload)"
	case tmux.ConfMissing:
		check.Note = "not written yet — scaffolds on next daemon start or via `xk mux init-conf`"
	case tmux.ConfHandEdited:
		check.Note = "hand-edited — HexoKit leaves it untouched; " + recipe
	}
	return check
}

// --- ~/.rk row ---------------------------------------------------------------

// rkHomeCheck reports the one-shot ~/.rk → state-home move's end state
// (261006-3ht0). Always OK-shaped (the code-server/ephemeral posture — doctor
// diagnoses, the move at daemon start heals): absent is a clean pass; a
// held-back tenant warns in the note naming both paths — its source still
// present while the destination exists or, once MOVED.md is written, while
// the destination is missing (the source is then the only copy); with
// MOVED.md the note lists the remaining user-owned files; present without
// MOVED.md means the move has not run yet. It reads $HOME/.rk and resolves
// the state home via apphome, so tests redirect HOME and XDG_STATE_HOME into
// temp dirs.
func rkHomeCheck(home string) doctorCheck {
	check := doctorCheck{Name: "~/.rk", OK: true}
	rkDir := filepath.Join(home, ".rk")
	entries, err := os.ReadDir(rkDir)
	switch {
	case os.IsNotExist(err):
		check.Note = "absent"
		return check
	case err != nil:
		check.Note = fmt.Sprintf("state unreadable: %v", err)
		return check
	}
	state, err := apphome.NewStateDir()
	if err != nil {
		check.Note = fmt.Sprintf("present, but the state home is unresolvable: %v", err)
		return check
	}

	movedNote := rkHomeExists(filepath.Join(rkDir, "MOVED.md"))
	var held []string
	hold := func(name, dstLeaf string) {
		src := filepath.Join(rkDir, name)
		dst := filepath.Join(state, dstLeaf)
		if !rkHomeExists(src) {
			return
		}
		if rkHomeExists(dst) {
			held = append(held, fmt.Sprintf("%s still present while %s exists", src, dst))
			return
		}
		// With MOVED.md written, a managed source whose destination never
		// arrived is the only copy left — the tenant filter below hides it
		// from the remaining-files list, so it must be held back here or the
		// row would read "safe to delete" over the sole VAPID keypair.
		if movedNote {
			held = append(held, fmt.Sprintf("%s still present and %s is missing — the source is the only copy", src, dst))
		}
	}
	// The move's own tenant table, so a tenant added there is reported here.
	for _, t := range homemigrate.RKTenants {
		if t.LinuxOnly && runtime.GOOS != "linux" {
			continue
		}
		hold(t.Src, t.Dst)
	}
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".log") {
			hold(e.Name(), filepath.Join("logs", e.Name()))
		}
	}
	if len(held) > 0 {
		check.Note = "WARNING: " + strings.Join(held, "; ") + " — the move never overwrites; reconcile by hand, then remove the ~/.rk copy"
		return check
	}

	var remaining []string
	for _, e := range entries {
		name := e.Name()
		if name == "MOVED.md" || rkHomeTenantName(name) {
			continue
		}
		remaining = append(remaining, name)
	}
	if !movedNote {
		check.Note = fmt.Sprintf("present — the one-shot move into %s runs at daemon start (`xk daemon restart`)", state)
		return check
	}
	if len(remaining) == 0 {
		check.Note = "moved to the state home — only MOVED.md remains; ~/.rk is safe to delete"
		return check
	}
	check.Note = fmt.Sprintf("moved to %s — the remaining files are yours: %s (see ~/.rk/MOVED.md; the folder is safe to delete once handled)", state, strings.Join(remaining, ", "))
	return check
}

// rkHomeTenantName reports whether a top-level ~/.rk entry is one the move
// owns (a tenant source, a per-window job log, or a migration breadcrumb)
// rather than a user-owned file the MOVED.md branch lists.
func rkHomeTenantName(name string) bool {
	switch name {
	case "vapid.json", "push-subscriptions.json", "code-server-bin", "code-server-profile", "code-server", "desktop", "settings.yaml.migrated", "tmux.d.migrated":
		return true
	}
	return strings.HasSuffix(name, ".log")
}

// rkHomeExists is the row's stat probe (a seam-free os.Stat — doctor is
// read-only, so a bare existence check is the whole contract).
func rkHomeExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

// --- legacy run-kit homes rows ------------------------------------------------

// legacyHomesFn is the seam for the legacy-home guard evaluation — tests
// substitute it so doctor never reads the real homes or pings a cb socket.
var legacyHomesFn = homemigrate.LegacyHomes

// legacyHomeCheck renders one legacy run-kit home's guard evaluation as an
// OK-shaped row named `legacy <config|state> home`.
func legacyHomeCheck(st homemigrate.LegacyHomeState) doctorCheck {
	return doctorCheck{Name: "legacy " + st.Label + " home", OK: true, Note: legacyHomeNote(st)}
}

// legacyHomeNote is the rows' pure note formatter: absent when the home is
// gone; otherwise the path plus the guard that holds it back, the retained
// cb/ (a live code-bridge host), or the pending deletion.
func legacyHomeNote(st homemigrate.LegacyHomeState) string {
	switch {
	case st.Hold != "" && !st.Present:
		return "unresolvable: " + st.Hold
	case st.Hold != "":
		return fmt.Sprintf("%s — held back: %s", st.Path, st.Hold)
	case !st.Present:
		return "absent"
	case st.KeepCB:
		return fmt.Sprintf("%s — a live code-bridge host is registered under cb/; cb/ is kept, the rest deletes at the next daemon start", st.Path)
	default:
		return fmt.Sprintf("%s — will be deleted at the next daemon start", st.Path)
	}
}

// guiCheck reports the GUI surface's state: off (the default), on+reachable
// with the resolved backend/display/geometry/viewer count/window manager and
// the resolution pin — the geometry segment carries the gui.geometry setting's
// fixed/auto marker next to the probe's live WxH (a bare display appends the
// install hint — doctor is the diagnostic surface; 'rk gui status' keeps the
// bare 'no window manager') — or on+not-running with the fixed reason set
// (gui.NotRunningReason owns the strings). Always OK-shaped — the code-server
// posture: a missing or down desktop is a note, never a verdict flipper. Pure
// over the injected inputs so tests never touch tmux, the probe, or PATH.
func guiCheck(enabled, session bool, display, backend, wm, geometry string, probe gui.Info, viewers int, locked bool, lookPath func(string) (string, error)) doctorCheck {
	check := doctorCheck{Name: "gui", OK: true}
	if !enabled {
		check.Note = "off"
		return check
	}
	if probe.Reachable {
		bin := backend
		if bin == "" {
			bin, _ = gui.ResolveBackend(lookPath)
		}
		if wm == "" {
			wm = "no window manager"
			// Empty off Linux — the darwin mirror runs no WM, so no hint.
			if hint := gui.WMInstallHint(lookPath); hint != "" {
				wm += " — " + hint
			}
		}
		check.Note = guiOnSummary(bin, display, probe.Width, probe.Height, geometry, viewers, wm, locked)
		return check
	}
	check.Note = "on — not running (" + gui.NotRunningReason(session, backend, lookPath) + ")"
	return check
}

// guiDoctorCheck gathers the live facts for the gui row. Every tmux read is
// gated on the daemon running — a has-session probe on a dead rk-daemon
// socket would birth a tmux server; with the daemon down the row reads as
// session-absent.
func guiDoctorCheck() doctorCheck {
	st := settings.Load()
	if !st.GUIEnabled {
		return guiCheck(false, false, "", "", "", "", gui.Info{}, 0, false, guiLookPathFn)
	}
	if !guiDaemonRunningFn() {
		return guiCheck(true, false, "", "", "", "", gui.Info{}, 0, false, guiLookPathFn)
	}
	ctx, cancel := context.WithTimeout(context.Background(), tmux.TmuxTimeout)
	defer cancel()
	session := guiSessionExistsFn(ctx)
	display, backend, wm := "", "", ""
	locked := false
	if session {
		display, backend, wm, _ = guiSessionOptionsFn(ctx)
		locked = guiLockedFn(ctx)
	}
	var info gui.Info
	if session {
		if network, addr, err := gui.BackendAddr(daemon.GUIWindowName); err == nil {
			info, _ = guiProbeFn(ctx, network, addr)
		}
	}
	return guiCheck(true, session, display, backend, wm, st.GUIGeometry, info, guiViewersFn(), locked, guiLookPathFn)
}

// dialTCP is the production reachability probe for the code-server doctor row:
// a bare TCP dial of 127.0.0.1:{port}, mirroring the SSE hub's probe shape.
func dialTCP(addr string) bool {
	conn, err := net.DialTimeout("tcp", addr, 400*time.Millisecond)
	if err != nil {
		return false
	}
	_ = conn.Close()
	return true
}

// codeServerCheck reports the daemon-managed code-server's state: install
// source (rk-managed under <state>/code-server/bin — display:
// ~/.local/state/hexokit/code-server/bin — else a user-managed PATH install),
// the resolved port (preset RK_CODE_SERVER_PORT, else RK_PORT+2), and
// reachability. Pure over an injected (home, lookPath, dial) triple so tests
// never depend on the host. Never OK=false — absence is the WARN case (the
// daemon warns and continues without it, spawning the install job), so the row
// carries a remediation Note.
func codeServerCheck(home string, lookPath func(string) (string, error), dial func(string) bool) doctorCheck {
	port := config.Load().ResolvedCodeServerPort()
	check := doctorCheck{Name: "code-server", OK: true}
	// A degenerate config (RK_PORT whose +2 leaves 1-65535, no valid override)
	// resolves to 0 — the feature is off, so report that rather than probing
	// the meaningless 127.0.0.1:0. Mirrors the /code route's 503 branch.
	if port == 0 {
		check.Note = "port not resolvable — RK_PORT+2 falls outside 1-65535 and no valid RK_CODE_SERVER_PORT is set, so /code/ is off (lower RK_PORT or set RK_CODE_SERVER_PORT)"
		return check
	}
	reachability := func() string {
		if dial(fmt.Sprintf("127.0.0.1:%d", port)) {
			return fmt.Sprintf("reachable on 127.0.0.1:%d", port)
		}
		return fmt.Sprintf("not currently reachable on 127.0.0.1:%d (the daemon starts it on `xk daemon start`)", port)
	}
	// The managed rung mirrors the daemon's resolution ladder: the rk-owned
	// install wins over a PATH install when both exist.
	if home != "" {
		if managed := codeserver.ManagedBinary(home); managed != "" {
			version, err := codeserver.InstalledVersion(home)
			if err != nil || version == "" {
				version = "unknown"
			}
			check.Note = fmt.Sprintf("managed v%s at %s; %s", version, codeserver.BinDir(home), reachability())
			return check
		}
	}
	if _, err := lookPath("code-server"); err != nil {
		check.Note = fmt.Sprintf("not installed — the daemon-managed editor behind /code/ is unavailable (resolved port :%d; the daemon installs it automatically on start, or run `xk code-server install`)", port)
		return check
	}
	check.Note = "installed (PATH); " + reachability()
	return check
}

// codeBridgeEmbeddedVersion / codeBridgeLiveHostCount are the seams for the
// code bridge row's production inputs — tests substitute them so
// runDoctorChecks never touches the real embed dir or state dir. The version
// is "" when the build carries no VSIX (a dev build — the row then omits the
// bundled-is-newer clause); the editor count is the same liveness-pruning
// enumeration `rk code editors` performs.
var codeBridgeEmbeddedVersion = func() string {
	_, version, ok := codebridge.Embedded()
	if !ok {
		return ""
	}
	return version
}
var codeBridgeLiveHostCount = func() (int, error) {
	// Bounded: each ping is capped inside LiveHosts and the sweep as a
	// whole gets a ceiling so doctor never hangs on a dead socket.
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	dir, err := codebridge.HostsDir()
	if err != nil {
		return 0, err
	}
	live, _, err := codebridge.LiveHosts(ctx, dir)
	if err != nil {
		return 0, err
	}
	return len(live), nil
}

// codeBridgeCheck reports the rk-code-bridge extension's state: not installed
// (a remediation note), else the installed version and live editor count, plus
// a bundled-is-newer clause when the embedded VSIX is ahead. Always OK-shaped
// — the bridge is optional tooling, never a dependency failure. Pure over the
// injected (extensionsDir, embeddedVersion, listHosts) triple so tests never
// touch the real state dir.
func codeBridgeCheck(extensionsDir string, embeddedVersion string, listHosts func() (int, error)) doctorCheck {
	check := doctorCheck{Name: "code bridge", OK: true}
	installed, err := codeserver.InstalledBridgeVersion(extensionsDir)
	if err != nil {
		check.Note = fmt.Sprintf("state unreadable: %v", err)
		return check
	}
	if installed == "" {
		check.Note = "not installed — run xk code-server install"
		return check
	}
	n, err := listHosts()
	if err != nil {
		check.Note = fmt.Sprintf("installed v%s; live editor count unavailable — enumeration failed: %v", installed, err)
	} else {
		check.Note = fmt.Sprintf("installed v%s; %d live editor(s)", installed, n)
	}
	if embeddedVersion != "" && codebridge.OlderThan(installed, embeddedVersion) {
		check.Note += fmt.Sprintf("; bundled v%s is newer — run xk code-server update", embeddedVersion)
	}
	return check
}

// doctorTmuxBinaryVersionFn probes the version of an explicit tmux binary path
// for tmuxGuardShimCheck. Injectable for unit tests; defaults to
// tmux.VersionOfBinary with tmux.TmuxTimeout.
var doctorTmuxBinaryVersionFn = func(bin string) (tmux.Version, bool) {
	ctx, cancel := context.WithTimeout(context.Background(), tmux.TmuxTimeout)
	defer cancel()
	return tmux.VersionOfBinary(ctx, bin)
}

// tmuxGuardShimCheck reports the tmux guard's state (built-in on sahil87/tmux
// >= 3.8a-hk4, or the legacy ~/.local/share/rk/shims/tmux PATH shim on stock
// tmux; see tmux_guard.go / agent_setup.go).
//
// On guarded sahil87/tmux (>= 3.8a-hk4):
//   - shim absent and PATH resolves directly to the guarded binary: OK with
//     `built-in (<ver>); PATH resolves directly to <path>`.
//   - an rk-owned shim still sits at ~/.local/share/rk/shims/tmux: OK with
//     `built-in (<ver>); redundant shim still at <shimPath> (run 'xk agent setup' to remove)`.
//
// On stock tmux (or when the binary version is unknown), the legacy shim is
// OPTIONAL — an absent shim or a marker-less user file at the shim path is OK
// with an informational note, while mis-wired states (unreadable file, dangling
// embedded rk path, PATH-ordering regression, or no real tmux behind the shim)
// FAIL. Pure over an injected (home, pathEnv, lookPath) triple plus
// doctorTmuxBinaryVersionFn so tests never depend on the host PATH.
func tmuxGuardShimCheck(home, pathEnv string, lookPath func(string) (string, error)) doctorCheck {
	check := doctorCheck{Name: "tmux guard", failLabel: "tmux guard", OK: true}
	shimPath := tmuxShimPath(home)
	content, shimInfo, err := readShimEntry(shimPath)
	if err != nil {
		// NOT the absent case: a file EXISTS at the shim path but cannot be
		// read. PATH resolution does not need read permission, so this file
		// may be fronting every tmux invocation — folding it into the
		// optional "not installed" OK note would let doctor exit 0 on a
		// machine where every tmux command fails.
		check.OK = false
		check.Hint = fmt.Sprintf("unreadable file at %s (%v) — PATH may still resolve tmux to it; fix its permissions (chmod 0755) or remove it, then re-run `xk doctor`", shimPath, err)
		return check
	}
	if shimInfo == nil {
		if resolved, err := lookPath("tmux"); err == nil {
			if v, ok := doctorTmuxBinaryVersionFn(resolved); ok && v.HasBuiltinKillServerGuard() {
				check.Note = fmt.Sprintf("built-in (%s); PATH resolves directly to %s", v.Raw, resolved)
				return check
			}
		}
		check.Note = "not installed (optional — install with `xk agent setup`)"
		return check
	}
	isOwnedRegular := shimInfo.Mode().IsRegular() && (hasShimOwnership(content, tmuxShimMarker) || strings.Contains(content, "tmux-guard"))
	if isOwnedRegular {
		if realBin, err := findRealTmux(pathEnv, rkShimsDir(home)); err == nil {
			if v, ok := doctorTmuxBinaryVersionFn(realBin); ok && v.HasBuiltinKillServerGuard() {
				check.Note = fmt.Sprintf("built-in (%s); redundant shim still at %s (run 'xk agent setup' to remove)", v.Raw, shimPath)
				return check
			}
		}
	}
	if !hasShimOwnership(content, tmuxShimMarker) {
		check.Note = fmt.Sprintf("not installed (a non-HexoKit file occupies %s — HexoKit only recognizes shims it owns)", shimPath)
		return check
	}
	// The shim is only as alive as the rk binary its exec line names: verify
	// the embedded target is still a regular executable file before vouching
	// for the install. The dangling case is real (the recorded brew
	// rk→run-kit rename left a shim exec'ing a removed keg path) and is the
	// single most damaging mis-wiring — the shim's probe budget cannot outwait
	// a PERMANENTLY dangling path, so every tmux command on the machine pays
	// ~3s and then falls open to an unguarded run, while the shim file itself
	// looks healthy. A directory or non-executable file at the target degrades
	// every shimmed invocation the same way, so bare existence is not enough.
	target := tmuxShimExecTarget(content)
	if target == "" {
		check.OK = false
		check.Hint = fmt.Sprintf("shim at %s carries no parseable exec target — re-install it with `xk agent setup`", shimPath)
		return check
	}
	info, statErr := os.Stat(target)
	if statErr != nil {
		check.OK = false
		check.Hint = fmt.Sprintf("shim at %s execs %q, which is missing (%v) — every tmux command would stall ~3s and then run UNGUARDED; re-install the shim with `xk agent setup`", shimPath, target, statErr)
		return check
	}
	if !info.Mode().IsRegular() || info.Mode().Perm()&0o111 == 0 {
		check.OK = false
		check.Hint = fmt.Sprintf("shim at %s execs %q, which is not an executable file (mode %v) — every tmux command would stall ~3s and then run UNGUARDED; re-install the shim with `xk agent setup`", shimPath, target, info.Mode())
		return check
	}
	resolved, err := lookPath("tmux")
	if err != nil {
		check.OK = false
		check.Hint = "shim installed but no tmux resolves on PATH — open a new shell, or check the `rk tmux guard` block in ~/.zshenv, ~/.bashrc, or ~/.profile"
		return check
	}
	if !doctorSamePath(resolved, shimPath) {
		check.OK = false
		check.Hint = fmt.Sprintf("shim installed at %s but PATH resolves tmux to %s — the shims dir must precede it (check the `rk tmux guard` block in ~/.zshenv, ~/.bashrc, or ~/.profile, then open a new shell)", shimPath, resolved)
		return check
	}
	// The shim only fronts the real tmux — confirm one actually exists behind
	// it, or every guarded tmux invocation dies at exec time.
	if _, err := findRealTmux(pathEnv, rkShimsDir(home)); err != nil {
		check.OK = false
		check.Hint = "PATH resolves tmux to the shim but no real tmux exists behind it — every tmux command will fail; install tmux (or fix PATH), then re-run `xk doctor`"
		return check
	}
	check.Note = "installed; PATH resolves tmux to the shim"
	return check
}

func browserShimCheck(home, pathEnv string, lookPath func(string) (string, error), getenv func(string) string) doctorCheck {
	check := doctorCheck{Name: "browser opener shims", failLabel: "browser opener shims", OK: true}
	shims := []struct{ name, marker string }{{browserShimName, browserMarker}}
	if runtime.GOOS == "linux" {
		shims = append(shims, struct{ name, marker string }{xdgOpenName, xdgOpenMarker})
	}
	var notes, hints []string
	for _, shim := range shims {
		note, hint := browserShimStatus(rkShimsDir(home), shim.name, shim.marker, lookPath, getenv)
		if note != "" {
			notes = append(notes, note)
		}
		if hint != "" {
			hints = append(hints, hint)
		}
	}
	if len(hints) > 0 {
		check.OK = false
		check.Hint = strings.Join(hints, ". ")
		return check
	}
	if runtime.GOOS == "linux" && len(notes) > 0 && strings.Contains(strings.Join(notes, " "), "resolves to its shim") {
		if _, err := findRealXdgOpen(pathEnv, rkShimsDir(home)); err != nil {
			notes = append(notes, "no real xdg-open on PATH (routing works in covered panes)")
		}
	}
	check.Note = strings.Join(notes, ". ")
	return check
}

func browserShimStatus(dir, name, marker string, lookPath func(string) (string, error), getenv func(string) string) (note, hint string) {
	path := filepath.Join(dir, name)
	content, shimInfo, err := readShimEntry(path)
	if err != nil {
		return "", fmt.Sprintf("unreadable shim at %s (%v), fix its permissions (chmod 0755) or repair the path", path, err)
	}
	if shimInfo == nil {
		return name + " not installed (optional, install with `xk agent setup`)", ""
	}
	if !hasShimOwnership(content, marker) {
		return fmt.Sprintf("%s not installed (a non-HexoKit file occupies %s)", name, path), ""
	}
	if shimInfo.Mode().Perm()&0o111 == 0 {
		return "", fmt.Sprintf("shim at %s is not executable, restore permissions with chmod 0755 or rerun `xk agent setup`", path)
	}
	target := tmuxShimExecTarget(content)
	info, err := os.Stat(target)
	if !filepath.IsAbs(target) || err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0o111 == 0 {
		return "", fmt.Sprintf("shim at %s has an unusable HexoKit executable %q, reinstall with `xk agent setup`", path, target)
	}
	if name == browserShimName && getenv("BROWSER") != browserShimName {
		return "", fmt.Sprintf("BROWSER is not set to %s, open a new shell to load the managed startup block", browserShimName)
	}
	resolved, err := lookPath(name)
	if err != nil || !doctorSamePath(resolved, path) {
		return "", fmt.Sprintf("PATH does not resolve %s to %s, put the shims directory first and open a new shell", name, path)
	}
	return name + " resolves to its shim", ""
}

// mcpCheck builds the mcp doctor row from the policy-table resolution result.
// A table that cannot resolve against the live Cobra tree is a defect (a
// renamed or re-flagged verb), so this row is a verdict flipper — unlike the
// always-OK state rows (gui, code-server). Pure over its inputs for tests.
func mcpCheck(n int, err error) doctorCheck {
	if err != nil {
		return doctorCheck{Name: "mcp", OK: false, failLabel: "mcp", Hint: err.Error()}
	}
	return doctorCheck{Name: "mcp", OK: true, Note: fmt.Sprintf("%d tools; all policy rows resolve", n)}
}

// mcpDoctorCheck resolves the shipped policy table in-process (introspection
// only — no exec, no tmux), reports the tool count, and returns the resolved
// count alongside so the mcp route row can quote it without re-resolving (0
// on failure).
func mcpDoctorCheck() (doctorCheck, int) {
	resolved, err := mcp.Resolve(newRootCmd(), mcp.Table)
	if err != nil {
		return mcpCheck(0, err), 0
	}
	return mcpCheck(len(resolved), nil), len(resolved)
}

// doctorMCPClientTimeout bounds the /mcp route probe's HTTP client;
// doctorMCPBodyCap caps the response body read — the probe keys on the
// status, the body is diagnostic only.
const (
	doctorMCPClientTimeout = 2 * time.Second
	doctorMCPBodyCap       = 1 << 10
)

// doctorHTTPGet is the seam for the mcp route row's live probe (the dialTCP
// idiom): a session-less GET with the SSE accept header, which the SDK
// handler rejects without opening an MCP session; that rejection is the
// "route is mounted" signature. Tests substitute it so runDoctorChecks never
// dials.
var doctorHTTPGet = func(url string) (int, string, error) {
	client := &http.Client{Timeout: doctorMCPClientTimeout}
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		return 0, "", err
	}
	req.Header.Set("Accept", "text/event-stream")
	resp, err := client.Do(req)
	if err != nil {
		return 0, "", err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, doctorMCPBodyCap))
	if err != nil {
		return resp.StatusCode, "", err
	}
	return resp.StatusCode, string(body), nil
}

// mcpRouteCheck classifies a bounded GET <origin>/mcp. A stateless SDK
// handler answers it 405 and a stateful one 400 ("GET requires an
// Mcp-Session-Id header"); either is the positive signature, and no MCP
// session is opened by the probe. Pure over the injected probe so tests
// never dial.
func mcpRouteCheck(origin string, tools int, get func(url string) (int, string, error)) doctorCheck {
	check := doctorCheck{Name: "mcp route", OK: true}
	status, _, err := get(origin + mcp.HTTPRoutePath)
	switch {
	case err != nil:
		check.Note = fmt.Sprintf("not reachable at %s/mcp — is the daemon running? (xk daemon start)", origin)
	case status == http.StatusNotFound:
		check.Note = fmt.Sprintf("daemon at %s answers 404 for /mcp — it predates the route; restart it (xk daemon restart)", origin)
	case status == http.StatusServiceUnavailable:
		check.Note = "route present but the transport is not configured — the daemon logged why at start (see the mcp row above)"
	case status == http.StatusBadRequest || status == http.StatusMethodNotAllowed || (status >= 200 && status < 300):
		check.Note = fmt.Sprintf("mounted at %s/mcp", origin)
		if tools > 0 {
			check.Note += fmt.Sprintf(" (%d tools)", tools)
		}
	default:
		check.Note = fmt.Sprintf("unexpected %d from %s/mcp", status, origin)
	}
	return check
}

// mcpRouteDoctorCheck is the live wrapper: the caller's resolved origin plus
// the production probe.
func mcpRouteDoctorCheck(ctx context.Context, tools int) doctorCheck {
	return mcpRouteCheck(resolveOrigin(ctx), tools, doctorHTTPGet)
}

const tailscaleDoctorTimeout = 2 * time.Second

// tailscaleDoctorStatusFn and tailscaleDoctorSettingsFn are the seams for the
// tailscale doctor row so tests drive every state without dialing a live
// daemon or touching real config files.
var (
	tailscaleDoctorStatusFn   = fetchTailscaleDoctorStatus
	tailscaleDoctorSettingsFn = settings.Load
)

func fetchTailscaleDoctorStatus(ctx context.Context) (*tailnet.Status, error) {
	reqCtx, cancel := context.WithTimeout(ctx, tailscaleDoctorTimeout)
	defer cancel()
	st, err := tailscaleFetchStatus(reqCtx, resolveOrigin(reqCtx))
	if err != nil {
		return nil, err
	}
	return &st, nil
}

// tailscaleDoctorCheckFrom formats the verdict-neutral tailscale doctor row
// purely over its inputs. Always OK: true — Tailscale is opt-in and every
// runtime state is informational, never a dependency failure.
func tailscaleDoctorCheckFrom(enabled bool, st *tailnet.Status, fetchErr error) doctorCheck {
	check := doctorCheck{Name: "tailscale", OK: true}
	if fetchErr != nil || st == nil {
		if !enabled {
			check.Note = "off"
		} else {
			check.Note = "enabled — daemon not running (xk daemon start)"
		}
		return check
	}

	//exhaustive:enforce
	switch st.State {
	case tailnet.StateOff:
		if st.HostTailscaleServeURL != "" {
			check.Note = "off (host tailscale serve active: " + st.HostTailscaleServeURL + ")"
		} else {
			check.Note = "off"
		}
	case tailnet.StateStarting:
		check.Note = "starting"
	case tailnet.StateNeedsLogin:
		check.Note = "needs login (run 'xk tailscale on' to sign in)"
	case tailnet.StateNeedsApproval:
		if st.DocsURL != "" {
			check.Note = "needs admin approval (" + st.DocsURL + ")"
		} else {
			check.Note = "needs admin approval"
		}
	case tailnet.StateTailnetLock:
		if st.LockCommand != "" {
			check.Note = "tailnet lock — sign node with: " + st.LockCommand
		} else {
			check.Note = "tailnet lock"
		}
	case tailnet.StateWaitingCert:
		check.Note = "waiting for HTTPS certificate"
	case tailnet.StateReady:
		note := "ready (" + st.URL + ")"
		if st.HostTailscaleServeURL != "" {
			note += "; host tailscale serve also active: " + st.HostTailscaleServeURL
		}
		check.Note = note
	case tailnet.StateError:
		note := "error"
		if st.Error != "" {
			note += ": " + st.Error
		}
		if st.Hint != "" {
			note += "; " + st.Hint
		}
		check.Note = note
	}
	return check
}

func tailscaleDoctorCheck() doctorCheck {
	st, err := tailscaleDoctorStatusFn(context.Background())
	return tailscaleDoctorCheckFrom(tailscaleDoctorSettingsFn().TailscaleEnabled, st, err)
}

// doctorFailLabel returns the human [FAIL] row's lead-in. Pre-existing checks
// fail on absence, so the default stays the historical "<name> not found"; a
// check whose failures are not absences (the shim check fails on mis-wiring)
// supplies its own failLabel instead. The row shape "  [FAIL] <label> —
// <hint>" is shared by every check.
func doctorFailLabel(c doctorCheck) string {
	if c.failLabel != "" {
		return c.failLabel
	}
	return c.Name + " not found"
}

// doctorSamePath reports whether two paths name the same file after symlink
// evaluation (falling back to lexical cleaning when resolution fails).
func doctorSamePath(a, b string) bool {
	resolve := func(p string) string {
		if r, err := filepath.EvalSymlinks(p); err == nil {
			return r
		}
		return filepath.Clean(p)
	}
	return resolve(a) == resolve(b)
}

func newDoctorCmd() *cobra.Command {
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "doctor",
		Short: "Check runtime dependencies",
		RunE: func(cmd *cobra.Command, args []string) error {
			return runDoctor(cmd, asJSON)
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "Emit the dependency report as JSON to stdout, wrapped in the {\"ok\",\"result\"} envelope")
	return cmd
}

// doctorWarnColorFn decides whether [WARN] uses amber ANSI coloring on stderr.
// Disabled automatically on pipes/non-TTY writers and whenever NO_COLOR is set;
// tests substitute it to exercise both plain and TTY rendering deterministically.
var doctorWarnColorFn = func(w io.Writer) bool {
	if os.Getenv("NO_COLOR") != "" {
		return false
	}
	f, ok := w.(*os.File)
	if !ok {
		return false
	}
	return term.IsTerminal(int(f.Fd()))
}

func runDoctor(cmd *cobra.Command, asJSON bool) error {
	report := runDoctorChecks()
	return renderDoctorReport(cmd, report, asJSON)
}

func renderDoctorReport(cmd *cobra.Command, report doctorReport, asJSON bool) error {
	sink := newSink(cmd)

	if asJSON {
		var reportErr error
		if !report.OK {
			reportErr = fmt.Errorf("one or more dependency checks failed")
		}
		return sink.Envelope(report, reportErr)
	}

	// Human diagnostic output goes to stderr (Principle 2: this is status,
	// not the data a machine consumer parses — that is the --json path).
	// Under --quiet (Principle 9) the banner, [ OK ]/[WARN] rows, and success
	// tail are chatter and drop; [FAIL] rows carry the remediation hint
	// (actionable error detail) and MUST survive, so they write to ungated stderr.
	stderr := cmd.ErrOrStderr()
	warnTag := "[WARN]"
	if doctorWarnColorFn(stderr) {
		warnTag = "\x1b[33m[WARN]\x1b[0m"
	}
	warnings := 0
	sink.Notef("Checking runtime dependencies...\n")
	for _, c := range report.Checks {
		switch {
		case c.OK && c.Warn && c.Note != "":
			warnings++
			sink.Notef("  %s %s — %s\n", warnTag, c.Name, c.Note)
		case c.OK && c.Warn:
			warnings++
			sink.Notef("  %s %s\n", warnTag, c.Name)
		case c.OK && c.Note != "":
			sink.Notef("  [ OK ] %s — %s\n", c.Name, c.Note)
		case c.OK:
			sink.Notef("  [ OK ] %s\n", c.Name)
		default:
			fmt.Fprintf(stderr, "  [FAIL] %s — %s\n", doctorFailLabel(c), c.Hint)
		}
	}
	if !report.OK {
		return fmt.Errorf("one or more dependency checks failed")
	}
	if warnings > 0 {
		sink.Notef("\nAll checks passed (%d warning(s)).\n", warnings)
	} else {
		sink.Notef("\nAll checks passed.\n")
	}
	return nil
}

// --- agent hooks check -----------------------------------------------------

// eventsStatusFn reads `gig events status --json`; a seam so the check's tests
// never depend on the host's gig.
var eventsStatusFn = gigfacts.EventsStatus

// installedEventCLIsFn returns sorted names of installed events-capable CLIs
// reported by `gig clis --json --full`; a seam so tests never depend on the
// host's gig.
var installedEventCLIsFn = func(ctx context.Context) ([]string, error) {
	facts, err := gigfacts.Read(ctx)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, cli := range facts.CLIs {
		if cli.Installed && (len(cli.Events.Moments) > 0 || cli.Events.Path != "") {
			out = append(out, cli.Name)
		}
	}
	sort.Strings(out)
	return out, nil
}

// agentHooksCheck reports whether the hexokit lifecycle hooks are installed via
// gig, current, and runnable. It is pure over an injected status reader in the
// tmuxGuardShimCheck style; the legacy scan reads files under home only.
//
// gig owns the hooks now, so the row is gig's own status. The checks map the
// situations that need a person:
//   - a stale, dangling or error hexokit row FAILS with the CLI, path and a
//     re-run hint;
//   - an entry still bearing an older xk's mark FAILS with the count and path
//     (re-running setup hands it to gig);
//   - an installed CLI recorded without entries warns on an OK row;
//   - no hexokit rows at all is OK — hooks are optional.
func agentHooksCheck(home string, version string, versionErr error, status func(context.Context) ([]gigfacts.EventsStatusRow, error)) doctorCheck {
	const name = "agent hooks"
	check := doctorCheck{Name: name, failLabel: name, OK: true}

	// One cause, one failure: a missing or too-old gig is the gig version
	// row's failure; this row only names it. The probe's result is passed in —
	// doctor runs `gig --version` once.
	if problem := gigVersionProblem(version, versionErr); problem != nil {
		check.Note = "skipped — " + problem.Error()
		return check
	}

	ctx, cancel := context.WithTimeout(context.Background(), gigHookDoctorTimeout)
	defer cancel()
	rows, err := status(ctx)
	if err != nil {
		check.OK = false
		check.Hint = "gig events status failed: " + err.Error() + " — fix gig, then re-run `xk doctor`"
		return check
	}

	// gig's rows come first: a file-level row carries the CLI name, and the
	// legacy reader's parse error for the same file must not pre-empt it. The
	// repair advice follows the REPORTED ownership: a malformed run-kit block
	// the legacy scan can see is repaired as such, while a file-level error
	// with no run-kit problem is gig's own marker (an unterminated hexokit
	// block is not a run-kit block). Both name the retry.
	findings := legacyFindings(home)
	fileAdvice := func(path, detail string) string {
		for _, f := range findings {
			if f.problem != "" && sameConfigFile(path, f.path) {
				return f.advice
			}
		}
		if strings.Contains(detail, "distinct events.path") {
			return "give the user definition a distinct `events.path`, then re-run `xk agent setup`"
		}
		// Marker-specific repair is only for a diagnostic that identifies a
		// marker. Any other file-level error is structural (`"hooks" is not an
		// object`, malformed JSON): fix the file itself, then retry.
		if strings.Contains(detail, "marker") {
			return "fix or remove the malformed gig events block by hand, then re-run `xk agent setup`"
		}
		return "fix the config file the error names by hand, then re-run `xk agent setup`"
	}
	var installed []string
	var warnings []string
	installedSet := make(map[string]bool)
	warnedMissing := make(map[string]bool)
	for _, row := range rows {
		if row.Tool != gigfacts.ToolName && row.Tool != "" && row.Tool != "*" {
			continue
		}
		// An empty or "*" tool is a file-level problem: ownership is unknowable,
		// so no healthy sibling may be blamed. The path names the file.
		if row.Tool == "" || row.Tool == "*" {
			check.OK = false
			check.Hint = fmt.Sprintf("%s: %s: %s — %s", row.CLI, row.Path, orDetail(row.Detail), fileAdvice(row.Path, row.Detail))
			return check
		}
		if !row.Present {
			warnedMissing[row.CLI] = true
			warnings = append(warnings, fmt.Sprintf("WARNING: %s installed without hooks — run `xk agent setup`", row.CLI))
			continue
		}
		if row.Runnable != nil && !*row.Runnable {
			check.OK = false
			check.Hint = fmt.Sprintf("%s: the hexokit hook at %s no longer resolves — re-run `xk agent setup`", row.CLI, row.Path)
			return check
		}
		if !row.Current {
			check.OK = false
			check.Hint = fmt.Sprintf("%s: hexokit hooks at %s are stale (%s) — re-run `xk agent setup`", row.CLI, row.Path, orDetail(row.Detail))
			return check
		}
		installed = append(installed, row.CLI)
		installedSet[row.CLI] = true
	}

	// The legacy reader adds what gig cannot see: entries an older xk installed
	// (teardown removes them), and files it could not read safely (gig reports
	// those only when its own markers are the problem).
	var legacyTotal int
	var legacyPaths []string
	var problemHints []string
	for _, f := range findings {
		if f.problem != "" {
			problemHints = append(problemHints, f.path+": "+f.problem+" — "+f.advice)
			continue
		}
		legacyTotal += f.count
		legacyPaths = append(legacyPaths, f.path)
	}
	if legacyTotal > 0 {
		check.OK = false
		check.Hint = fmt.Sprintf("%d %s an older xk installed in %s — run `%s && %s agent setup` to replace them with gig's",
			legacyTotal, pluralWord(legacyTotal, "entry", "entries"), strings.Join(legacyPaths, ", "),
			teardownCommand(), invokedName())
		return check
	}
	if len(problemHints) > 0 {
		check.OK = false
		check.Hint = strings.Join(problemHints, "; ")
		return check
	}

	var uncovered []string
	{
		cliCtx, cliCancel := context.WithTimeout(context.Background(), gigHookDoctorTimeout)
		eventCLIs, cliErr := installedEventCLIsFn(cliCtx)
		cliCancel()
		if cliErr == nil {
			seen := make(map[string]bool)
			for _, cli := range eventCLIs {
				if cli == "" || seen[cli] || installedSet[cli] || warnedMissing[cli] {
					continue
				}
				seen[cli] = true
				uncovered = append(uncovered, cli)
			}
			sort.Strings(uncovered)
		}
	}

	var note string
	switch {
	case len(uncovered) > 0 && len(installed) == 0:
		check.Warn = true
		note = fmt.Sprintf("not installed; %d installed CLI(s) without hooks (%s) — run `xk agent setup`",
			len(uncovered), strings.Join(uncovered, ", "))
	case len(uncovered) > 0 && len(installed) > 0:
		check.Warn = true
		note = fmt.Sprintf("installed via gig: %s; %d installed CLI(s) without hooks (%s) — run `xk agent setup`",
			strings.Join(installed, ", "), len(uncovered), strings.Join(uncovered, ", "))
	case len(installed) > 0:
		note = fmt.Sprintf("installed via gig: %s; writes %s + legacy name", strings.Join(installed, ", "), tmux.AgentStateOption)
	default:
		note = "not installed (optional — install with `xk agent setup`)"
	}
	if len(warnings) > 0 {
		note = strings.Join(warnings, "; ") + "; " + note
	}
	check.Note = note
	return check
}

// orDetail falls back to a generic phrase when gig's row carries no detail.
func orDetail(detail string) string {
	if detail == "" {
		return "gig could not validate the entries"
	}
	return detail
}

// pluralWord picks the singular or plural noun.
func pluralWord(n int, singular, plural string) string {
	if n == 1 {
		return singular
	}
	return plural
}
