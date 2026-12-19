package daemon

import (
	"os"
	"path/filepath"
	"slices"
	"strings"

	"hexokit/internal/selfpath"
	"hexokit/internal/tmux"
)

// shllBinDirFn is the seam over the running binary's shll bin directory.
var shllBinDirFn = selfpath.ShllBinDir

// withManagedBin returns pathVar with shll's bin directory first, so the tmux
// shll manages wins over a system one. shll writes that directory only to the
// interactive rc file, which a non-interactive login shell never reads. The rk
// shims directory, when listed, moves ahead of it: the tmux guard shim only
// works while it is the first tmux on PATH. A PATH that already lists binDir
// keeps the user's order, and an empty binDir changes nothing.
func withManagedBin(pathVar, binDir string) string {
	if binDir == "" {
		return pathVar
	}
	dirs := filepath.SplitList(pathVar)
	if slices.ContainsFunc(dirs, func(d string) bool { return filepath.Clean(d) == binDir }) {
		return pathVar
	}
	shimsSuffix := string(filepath.Separator) + filepath.FromSlash(tmux.ShimsRelDir)
	legacyShimsSuffix := string(filepath.Separator) + filepath.FromSlash(tmux.LegacyShimsRelDir)
	var shims, rest []string
	for _, d := range dirs {
		clean := filepath.Clean(d)
		if !strings.HasSuffix(clean, shimsSuffix) && !strings.HasSuffix(clean, legacyShimsSuffix) {
			rest = append(rest, d)
		} else if len(shims) == 0 {
			shims = append(shims, d)
		}
	}
	return strings.Join(slices.Concat(shims, []string{binDir}, rest), string(os.PathListSeparator))
}

// withManagedBinEnv applies withManagedBin to env's PATH entry in place.
func withManagedBinEnv(env []string, binDir string) []string {
	for i, kv := range env {
		if v, ok := strings.CutPrefix(kv, "PATH="); ok {
			env[i] = "PATH=" + withManagedBin(v, binDir)
		}
	}
	return env
}

// adoptManagedPath puts shll's bin directory on this process's own PATH before
// a start, so the tmux precheck, the version warning and the birthing client
// use the same tmux as the daemon. Autostart needs it: the service manager's
// login shell may list no tmux at all. An isolated caller keeps its stub PATH.
func adoptManagedPath() {
	if isolatedCaller(loginEnvEnvironFn()) {
		return
	}
	path := os.Getenv("PATH")
	if next := withManagedBin(path, shllBinDirFn()); next != path {
		_ = os.Setenv("PATH", next)
	}
}
