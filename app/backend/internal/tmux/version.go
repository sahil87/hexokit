package tmux

// The tmux version floor and its probe/parse helpers. HexoKit 4.0 standardizes
// on tmux >= 3.8 across hosts to eliminate minor-version drift across 3.4-3.7
// (and preserve argv-exec safety introduced in 3.4); shll provisions a managed
// static tmux >= 3.8 binary when the host binary is absent or older. The floor
// is the single source of truth consumed by the daemon-start warning, the
// `xk serve` startup warning, and the doctor tmux note.

import (
	"context"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
)

const (
	// FloorMajor/FloorMinor name the minimum supported tmux version (3.8).
	// Comparison is >= everywhere: exactly 3.8 (and 3.8a) passes silently.
	FloorMajor = 3
	FloorMinor = 8
	// FloorString is the floor rendered for user-facing messages.
	FloorString = "3.8"
	// BuiltinKillServerGuardFork is the first sahil87/tmux -hk<N> fork stamp
	// (on tmux >= 3.8) that ships the native bare-`kill-server` CLI guard,
	// retiring the ~/.local/share/rk/shims/tmux PATH shim.
	BuiltinKillServerGuardFork = 4
)

// versionTokenPattern matches a release version token: `3.2a`, `3.4`, or the
// custom sahil87/tmux suffix `3.8a-hk1` — a major.minor pair with an optional
// letter suffix and optional `-hk<N>` fork stamp. Anything else (`next-3.7`,
// `3.2a-3ubuntu1`, vendor formats) does not match and reads as unknown. The
// single grammar behind both entry shapes: `tmux -V` client output (prefix
// stripped by ParseVersion) and the bare `#{version}` format variable
// (parseVersionToken directly, via ServerVersion).
var versionTokenPattern = regexp.MustCompile(`^(\d+)\.(\d+)[a-z]*(?:-hk(\d+))?$`)

// Version is a parsed tmux release version.
type Version struct {
	// Major/Minor are the numeric release components (3, 2 for tmux 3.2a).
	Major int
	Minor int
	// Fork is N in sahil87/tmux's `-hk<N>` stamp, 0 for stock tmux.
	Fork int
	// Raw is the version token as tmux reported it ("3.2a"), retained for
	// user-facing messages.
	Raw string
}

// BelowFloor reports whether the version is strictly below the supported
// floor. The comparison is >= against the floor: exactly 3.8 is NOT below.
func (v Version) BelowFloor() bool {
	return v.Major < FloorMajor || (v.Major == FloorMajor && v.Minor < FloorMinor)
}

// HasBuiltinKillServerGuard reports whether this version is a sahil87/tmux
// build that natively blocks bare `tmux kill-server` (>= 3.8a-hk4). Stock tmux
// builds (Fork == 0) always return false regardless of release version.
func (v Version) HasBuiltinKillServerGuard() bool {
	if v.Fork <= 0 {
		return false
	}
	if v.Major > FloorMajor {
		return true
	}
	return v.Major == FloorMajor && v.Minor >= FloorMinor && v.Fork >= BuiltinKillServerGuardFork
}

// HasBuiltinKillServerGuard reports whether ver (either `tmux -V` output such
// as "tmux 3.8a-hk5" or a bare version token such as "3.8a-hk4") names a
// sahil87/tmux build with the native bare-`kill-server` guard. Unparseable or
// stock version strings return false.
func HasBuiltinKillServerGuard(ver string) bool {
	if v, ok := ParseVersion(ver); ok {
		return v.HasBuiltinKillServerGuard()
	}
	if v, ok := parseVersionToken(ver); ok {
		return v.HasBuiltinKillServerGuard()
	}
	return false
}

// OlderThan reports whether v is strictly older than other by major.minor,
// then fork stamp: stock 3.8a is older than 3.8a-hk1, since it lacks the
// fork's capabilities. Letter suffixes are ignored — a suffix-only difference
// (3.2 vs 3.2a) is NOT older. This is the drift predicate: the doctor drift
// note fires only when the on-disk binary is strictly newer than a running
// server.
func (v Version) OlderThan(other Version) bool {
	if v.Major != other.Major {
		return v.Major < other.Major
	}
	if v.Minor != other.Minor {
		return v.Minor < other.Minor
	}
	return v.Fork < other.Fork
}

// ParseVersion parses `tmux -V` output. The bool is false for anything that
// is not a plain release string — non-release output is "unknown", never an
// error, so callers never warn or block on a parse.
func ParseVersion(output string) (Version, bool) {
	token, ok := strings.CutPrefix(strings.TrimSpace(output), "tmux ")
	if !ok {
		return Version{}, false
	}
	return parseVersionToken(token)
}

// parseVersionToken parses a bare version token (`3.2a`) against the shared
// release grammar. Same unknown semantics as ParseVersion: false, never an
// error.
func parseVersionToken(token string) (Version, bool) {
	token = strings.TrimSpace(token)
	m := versionTokenPattern.FindStringSubmatch(token)
	if m == nil {
		return Version{}, false
	}
	major, err1 := strconv.Atoi(m[1])
	minor, err2 := strconv.Atoi(m[2])
	if err1 != nil || err2 != nil {
		return Version{}, false
	}
	fork := 0
	if m[3] != "" {
		var err error
		if fork, err = strconv.Atoi(m[3]); err != nil {
			return Version{}, false
		}
	}
	return Version{Major: major, Minor: minor, Fork: fork, Raw: token}, true
}

// CurrentVersion probes the tmux on PATH (through the tmux-guard shim to the
// real binary — exactly the binary every run-kit tmux call uses) via the
// RunOutput runner core. The ctx is caller-owned per the runner-core
// contract (each call site wraps with its own timeout). A failed probe or
// unparseable output is unknown — (Version{}, false), never an error.
func CurrentVersion(ctx context.Context) (Version, bool) {
	out, err := RunOutput(ctx, []string{"-V"}, RunOpts{})
	if err != nil {
		return Version{}, false
	}
	return ParseVersion(string(out))
}

// VersionOfBinary probes a specific tmux binary path directly via `<bin> -V`
// without routing through PATH or any shim. The ctx is caller-owned (callers
// supply a bounded timeout). A failed probe or unparseable output is unknown —
// (Version{}, false), never an error.
func VersionOfBinary(ctx context.Context, bin string) (Version, bool) {
	if bin == "" {
		return Version{}, false
	}
	out, err := exec.CommandContext(ctx, bin, "-V").Output()
	if err != nil {
		return Version{}, false
	}
	return ParseVersion(string(out))
}

// ServerVersion probes a RUNNING tmux server's version via the `#{version}`
// format variable (the server's version — unlike `tmux -V`, which reports the
// on-disk client binary). Callers must target only servers already confirmed
// live (ListServers): a tmux client command on a dead socket can resurrect a
// server. The ctx is caller-owned per the runner-core contract. Any failure —
// dead socket, timeout, no sessions, non-release output — is unknown:
// (Version{}, false), never an error.
func ServerVersion(ctx context.Context, server string) (Version, bool) {
	args := append(serverArgs(server), "display-message", "-p", "#{version}")
	out, err := RunOutput(ctx, args, RunOpts{})
	if err != nil {
		return Version{}, false
	}
	return parseVersionToken(string(out))
}
