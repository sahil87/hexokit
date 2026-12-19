// Package selfpath resolves the running binary's own on-disk executable path and
// detects managed installs: shll direct installs (<root>/libexec/hexokit/<ver>/
// or <root>/shll/bin/) and Homebrew ("brew") installs via their Cellar keg path.
// Both the CLI upgrade command (cmd/xk/upgrade.go) and the web/daemon paths
// (cmd/xk/serve.go, api/update.go) share these so managed-install detection
// cannot drift across entry points.
//
// Three resolvers, three audiences. Resolve names the binary that is actually
// running — the input install-source detection needs (the shll libexec version
// dir or Homebrew Cellar keg) and the path the daemon's own respawn wants.
// Stable names the path that survives an upgrade as a whole: both shll (which
// flips libexec/hexokit/current and prunes old version dirs) and Homebrew (which
// deletes the old Cellar keg) invalidate the resolved versioned path, so any
// process spawned to outlive this binary's version (a tmux session's argv, an
// RK_BIN env element, a shell chain) must carry the stable bin symlink instead.
// Launcher names the rk-owned symlink in the per-machine launcher directory; its
// target is the resolved binary, which Homebrew deletes only in cleanup, AFTER
// the new keg is linked — so the launcher is live during the unlink→install→link
// window in which the brew stable symlink dangles. Callers that must keep
// working mid-upgrade (the installed hook wrapper, code-server's RK_BIN) exec
// the launcher first and the stable path as fallback; LauncherOrStable codifies
// that ladder for single-path consumers.
package selfpath

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
)

// BrewKegs are the package names a managed HexoKit binary can live under,
// primary first: `hexokit`, then the pre-rename `run-kit` name a binary may
// still occupy under Homebrew Cellar or shll libexec. Used by both Homebrew
// Cellar detection and shll libexec path matching.
var BrewKegs = []string{"hexokit", "run-kit"}

// BrewFormula is the fully qualified formula `rk update` queries and upgrades,
// and the one install guidance names. Qualified because the shll toolkit
// always installs from the tap, never homebrew-core.
const BrewFormula = "sahil87/tap/hexokit"

// cellarKeg returns the index of the "/Cellar/<keg>/" segment in resolved and
// the matched keg, or -1 when resolved is not under any BrewKegs keg.
func cellarKeg(resolved string) (int, string) {
	for _, keg := range BrewKegs {
		if idx := strings.Index(resolved, "/Cellar/"+keg+"/"); idx != -1 {
			return idx, keg
		}
	}
	return -1, ""
}

// shllLibexecRoot returns the shll install root when resolved sits inside
// shll's versioned libexec directory (<root>/libexec/hexokit/<ver>/<bin> or
// legacy <root>/libexec/run-kit/<ver>/<bin>). Pure string check so both the
// default ~/.local/share/shll root and custom SHLL_HOME roots match without
// statting disk.
func shllLibexecRoot(resolved string) (string, bool) {
	for _, keg := range BrewKegs {
		if idx := strings.Index(resolved, "/libexec/"+keg+"/"); idx > 0 {
			return resolved[:idx], true
		}
	}
	return "", false
}

// ShllRootFor returns the shll root directory when resolvedPath belongs to a
// shll-managed install — either a versioned libexec target
// (<root>/libexec/hexokit/<ver>/...) or a direct <root>/shll/bin/... binary.
func ShllRootFor(resolvedPath string) (string, bool) {
	if root, ok := shllLibexecRoot(resolvedPath); ok {
		return root, true
	}
	if idx := strings.Index(resolvedPath, "/shll/bin/"); idx >= 0 {
		return resolvedPath[:idx] + "/shll", true
	}
	return "", false
}

// ShllBinDir returns the running binary's shll bin directory (<root>/bin, where
// shll links every tool it manages, its own tmux included), or "" when this
// binary is not a shll install.
func ShllBinDir() string {
	resolved, err := Resolve()
	if err != nil {
		return ""
	}
	return shllBinDirFor(resolved)
}

func shllBinDirFor(resolved string) string {
	root, ok := ShllRootFor(resolved)
	if !ok {
		return ""
	}
	return filepath.Join(root, "bin")
}

// Resolve returns this binary's on-disk executable path, following symlinks. It
// is the default behind both upgrade.go's resolveExeFn and update.go's
// resolveSelfPathFn seams. When the symlink cannot be resolved it falls back to
// the raw os.Executable path rather than erroring.
func Resolve() (string, error) {
	exePath, err := os.Executable()
	if err != nil {
		return "", err
	}
	resolved, err := filepath.EvalSymlinks(exePath)
	if err != nil {
		resolved = exePath
	}
	return resolved, nil
}

// IsBrewInstalled reports whether the given resolved executable path is a
// Homebrew install (lives under a BrewKegs Cellar keg).
func IsBrewInstalled(resolvedPath string) bool {
	idx, _ := cellarKeg(resolvedPath)
	return idx != -1
}

// IsShllInstalled reports whether the given resolved executable path is a
// shll-managed direct install.
func IsShllInstalled(resolvedPath string) bool {
	_, ok := ShllRootFor(resolvedPath)
	return ok
}

// IsManagedInstalled reports whether the given resolved executable path is
// managed by either shll or Homebrew (and therefore eligible for self-updates
// and serve-time launcher repair).
func IsManagedInstalled(resolvedPath string) bool {
	return IsShllInstalled(resolvedPath) || IsBrewInstalled(resolvedPath)
}

// StableFor maps a resolved executable path to the path that survives an
// upgrade. A Homebrew Cellar path (…/Cellar/<keg>/<version>/bin/<name>) becomes
// <prefix>/bin/<keg>; a shll libexec path (<root>/libexec/<keg>/<ver>/<name>)
// becomes <root>/bin/hexokit (the stable symlink shll updates atomically before
// pruning old version directories); any other path is returned unchanged. Pure
// string derivation — never stats the result.
func StableFor(resolved string) string {
	if idx, keg := cellarKeg(resolved); idx != -1 {
		return resolved[:idx] + "/bin/" + keg
	}
	if root, ok := shllLibexecRoot(resolved); ok {
		return root + "/bin/hexokit"
	}
	return resolved
}

// Stable is Resolve followed by StableFor: the path to hand to processes that
// outlive this binary's version (spawn argv, env such as RK_BIN, shell chains).
// Callers that need the real on-disk binary (brew detection, the daemon's own
// respawn) keep using Resolve.
func Stable() (string, error) {
	resolved, err := Resolve()
	if err != nil {
		return "", err
	}
	return StableFor(resolved), nil
}

// isExecutableFile reports whether path resolves (following symlinks) to a
// non-directory file with at least one execute permission bit.
func isExecutableFile(path string) bool {
	if path == "" {
		return false
	}
	info, err := os.Stat(path)
	if err != nil || info.IsDir() {
		return false
	}
	return info.Mode().Perm()&0o111 != 0
}

// shllBinCandidates returns the ordered shll-managed bin paths for name:
// $SHLL_HOME/bin/<name> (when SHLL_HOME is set), then
// ${XDG_DATA_HOME:-$HOME/.local/share}/shll/bin/<name>.
func shllBinCandidates(name string) []string {
	var out []string
	if shllHome := strings.TrimSpace(os.Getenv("SHLL_HOME")); shllHome != "" {
		out = append(out, filepath.Join(shllHome, "bin", name))
	}
	if xdgData := strings.TrimSpace(os.Getenv("XDG_DATA_HOME")); xdgData != "" {
		out = append(out, filepath.Join(xdgData, "shll", "bin", name))
	} else if home, err := os.UserHomeDir(); err == nil && home != "" {
		out = append(out, filepath.Join(home, ".local", "share", "shll", "bin", name))
	}
	return out
}

// ResolveShll locates an executable shll binary: PATH first, then
// $SHLL_HOME/bin/shll, then ${XDG_DATA_HOME:-$HOME/.local/share}/shll/bin/shll.
// Long-lived daemons started before a Brew → shll migration or without
// ~/.local/share/shll/bin on PATH use this so update checks and one-click
// upgrades keep working without a prior daemon restart.
func ResolveShll() (string, error) {
	if p, err := exec.LookPath("shll"); err == nil {
		return p, nil
	}
	for _, candidate := range shllBinCandidates("shll") {
		if isExecutableFile(candidate) {
			return candidate, nil
		}
	}
	return "", fmt.Errorf("shll binary not found on PATH or in shll install directories: %w", exec.ErrNotFound)
}

// ResolveRestartHexokit resolves a live executable hexokit binary for daemon
// restarts. When currentExe is still executable on disk (and not a deleted
// Linux /proc/self/exe path), it returns StableFor(currentExe) when that stable
// path is also executable. Otherwise (e.g. a vanished Brew Cellar keg after a
// Brew → shll migration), it falls back to $SHLL_HOME/bin/hexokit,
// ${XDG_DATA_HOME:-$HOME/.local/share}/shll/bin/hexokit, and PATH.
func ResolveRestartHexokit(currentExe string) (string, error) {
	liveCurrent := currentExe != "" && !strings.HasSuffix(currentExe, " (deleted)") && isExecutableFile(currentExe)
	if liveCurrent {
		stable := StableFor(currentExe)
		if stable == currentExe || isExecutableFile(stable) {
			return stable, nil
		}
	}
	for _, candidate := range shllBinCandidates("hexokit") {
		if isExecutableFile(candidate) {
			return candidate, nil
		}
	}
	if p, err := exec.LookPath("hexokit"); err == nil {
		return p, nil
	}
	if liveCurrent {
		return currentExe, nil
	}
	return "", fmt.Errorf("hexokit binary not found (current=%q): %w", currentExe, exec.ErrNotFound)
}

// LauncherRelDir is the per-machine launcher directory relative to $HOME. It
// MUST stay off PATH: callers resolve the stable path with
// exec.LookPath("hexokit") first, so a launcher on PATH would resolve to itself
// on the next re-run and the link would loop.
const LauncherRelDir = ".local/share/hexokit/bin"

// LauncherName is the symlink filename inside LauncherRelDir.
const LauncherName = "hexokit"

// LegacyLauncherRelDir and LegacyLauncherName name the pre-rename launcher
// path (~/.local/share/rk/bin/run-kit), checked as a read-only fallback by
// LiveLauncherFor during upgrades.
const (
	LegacyLauncherRelDir = ".local/share/rk/bin"
	LegacyLauncherName   = "run-kit"
)

// LauncherFor returns the HexoKit-owned launcher symlink path for a given home.
func LauncherFor(home string) string {
	return filepath.Join(home, filepath.FromSlash(LauncherRelDir), LauncherName)
}

// LegacyLauncherFor returns the pre-rename launcher symlink path for a given home.
func LegacyLauncherFor(home string) string {
	return filepath.Join(home, filepath.FromSlash(LegacyLauncherRelDir), LegacyLauncherName)
}

// Launcher is LauncherFor(os.UserHomeDir()).
func Launcher() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return LauncherFor(home), nil
}

// LiveLauncherFor returns the launcher path for home when it is a live
// HexoKit-owned pointer — a symlink (HexoKit only ever places symlinks there;
// a regular file is the user's and never HexoKit's) whose target currently
// resolves. Checks LauncherFor first and falls back to LegacyLauncherFor across
// upgrades.
func LiveLauncherFor(home string) (path string, ok bool) {
	for _, p := range []string{LauncherFor(home), LegacyLauncherFor(home)} {
		info, err := os.Lstat(p)
		if err != nil || info.Mode()&os.ModeSymlink == 0 {
			continue
		}
		if _, err := os.Stat(p); err != nil {
			continue
		}
		return p, true
	}
	return "", false
}

// LauncherOrStable resolves the rk path for a long-lived consumer handed a
// single path (code-server's RK_BIN): the launcher when LiveLauncherFor
// accepts it, Stable otherwise. The launcher wins when live because its
// Cellar target survives the mid-upgrade window in which the stable symlink
// dangles; a missing/foreign/dangling launcher must not be exported, so the
// version-stable path is the floor.
func LauncherOrStable() (string, error) {
	if home, err := os.UserHomeDir(); err == nil {
		if p, ok := LiveLauncherFor(home); ok {
			return p, nil
		}
	}
	return Stable()
}

// ReplaceSymlink atomically points linkPath at target: the new symlink is
// created under a temporary name in the same directory and renamed over the
// old one, so no reader ever observes the path missing. Rename replaces an
// existing symlink in place on every platform rk runs on. The temp entry is
// removed on any failure, and temp SYMLINKS left by an earlier run that
// crashed between Symlink and Rename are swept first (only symlinks — a
// regular file under the temp pattern is not rk's).
func ReplaceSymlink(target, linkPath string) error {
	// Sweep temps left by a crashed earlier run — but only those whose owner
	// pid (the name suffix) is gone. Setup and the daemon's start-time re-point
	// can overlap, and removing a live process's fresh temp would fail its
	// Rename with ENOENT.
	prefix := "." + filepath.Base(linkPath) + ".tmp-"
	pattern := filepath.Join(filepath.Dir(linkPath), prefix+"*")
	if stale, _ := filepath.Glob(pattern); len(stale) > 0 {
		for _, p := range stale {
			fi, err := os.Lstat(p)
			if err != nil || fi.Mode()&os.ModeSymlink == 0 {
				continue
			}
			if owner, err := strconv.Atoi(strings.TrimPrefix(filepath.Base(p), prefix)); err == nil && owner != os.Getpid() && processAlive(owner) {
				continue
			}
			_ = os.Remove(p)
		}
	}
	tmp := filepath.Join(filepath.Dir(linkPath), fmt.Sprintf("%s%d", prefix, os.Getpid()))
	if err := os.Symlink(target, tmp); err != nil {
		return err
	}
	if err := os.Rename(tmp, linkPath); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

// processAlive is the kill(pid, 0) liveness probe: no signal is sent. EPERM
// means the process exists but is not ours, which still counts as alive.
func processAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	err := syscall.Kill(pid, 0)
	return err == nil || errors.Is(err, syscall.EPERM)
}
