package tmux

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"hexokit/internal/selfpath"
)

// ShimMarker is the frozen ownership marker embedded in the PATH shim written
// by `rk agent setup` (see cmd/rk/tmux_guard.go). FindRealBinary sniffs it so
// neither the guard nor rk's own subprocess calls ever resolve the shim as the
// real tmux binary.
const ShimMarker = "managed-by: rk agent-setup (tmux guard shim)"

// ShimsRelDir is the HexoKit shims directory relative to $HOME. Shared between
// the installed shim script, `xk mux guard`, and internal/tmux so the skipped
// directory can never drift.
const ShimsRelDir = ".local/share/hexokit/shims"

// LegacyShimsRelDir is the pre-rename shims directory (~/.local/share/rk/shims),
// also skipped during real-tmux and managed-PATH resolution across upgrades.
const LegacyShimsRelDir = ".local/share/rk/shims"

// ShimSniffLimit bounds how many bytes of a candidate binary head are read
// when sniffing for an rk PATH shim marker.
const ShimSniffLimit = 512

type binaryCacheKey struct {
	pathEnv string
	shimDir string
}

var (
	realBinaryMu    sync.RWMutex
	realBinaryCache = map[binaryCacheKey]string{}
)

// managedBinaryFn is the seam over ManagedBinary.
var managedBinaryFn = ManagedBinary

// ManagedBinary returns the tmux shll installed beside this binary
// (<shll root>/bin/tmux, a link shll re-points on every update), or "" when
// this binary is not a shll install or the link is missing.
func ManagedBinary() string {
	dir := selfpath.ShllBinDir()
	if dir == "" {
		return ""
	}
	candidate := filepath.Join(dir, "tmux")
	if !isExecutableFile(candidate) {
		return ""
	}
	return candidate
}

func isExecutableFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular() && info.Mode().Perm()&0o111 != 0
}

// FindRealBinary resolves the real tmux binary. The tmux shll ships with
// HexoKit (ManagedBinary) always wins: HexoKit depends on that build's
// capabilities, so PATH order must not be able to swap in another tmux.
// Without it (dev builds, test rigs) pathEnv (a PATH-style list) is searched,
// skipping the rk tmux-guard shim:
//
//   - directory entries equal to shimDir are skipped (the installed layout);
//   - any candidate whose head sniffs as the rk shim is skipped regardless of
//     location (defense against a relocated or legacy shim copy);
//   - empty PATH entries (POSIX cwd) are skipped.
//
// The first surviving executable regular file named "tmux" wins.
func FindRealBinary(pathEnv, shimDir string) (string, error) {
	if managed := managedBinaryFn(); managed != "" {
		return managed, nil
	}
	cleanShimDir := ""
	if shimDir != "" {
		cleanShimDir = filepath.Clean(shimDir)
	}
	for _, dir := range filepath.SplitList(pathEnv) {
		if dir == "" {
			continue
		}
		if cleanShimDir != "" && filepath.Clean(dir) == cleanShimDir {
			continue
		}
		candidate := filepath.Join(dir, "tmux")
		if !isExecutableFile(candidate) {
			continue
		}
		if SniffsAsShim(candidate) {
			continue
		}
		return candidate, nil
	}
	return "", fmt.Errorf("no real tmux found on PATH (the rk shim itself is excluded); install tmux or fix PATH ordering")
}

// SniffsAsShim reports whether the head of a candidate file identifies it
// as the rk tmux shim (by ownership marker, or by the retained `tmux-guard`
// literal that older installed shims exec). Read errors report false so any
// subsequent exec attempt surfaces the real error.
func SniffsAsShim(path string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	buf := make([]byte, ShimSniffLimit)
	n, err := io.ReadFull(f, buf)
	if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) && !errors.Is(err, io.EOF) {
		return false
	}
	head := string(buf[:n])
	return strings.Contains(head, ShimMarker) || strings.Contains(head, "tmux-guard")
}

// Binary resolves the real tmux binary against the current process environment,
// skipping the rk tmux-guard shim. Falls back to "tmux" if no real binary is
// found so exec.CommandContext surfaces standard lookup errors.
func Binary() string {
	return ResolveBinary(nil)
}

// ResolveBinary resolves the real tmux binary (see FindRealBinary) for env (or the current process
// environment when env is nil), skipping the rk tmux-guard shim. Positive
// resolutions are cached by (PATH, shimDir); failures are never cached.
func ResolveBinary(env []string) string {
	pathEnv, hasPath := envLookup(env, "PATH")
	if !hasPath {
		pathEnv = os.Getenv("PATH")
	}
	shimDir := ""
	if home, ok := envLookup(env, "HOME"); ok && home != "" {
		shimDir = filepath.Join(home, ShimsRelDir)
	} else if home, err := os.UserHomeDir(); err == nil && home != "" {
		shimDir = filepath.Join(home, ShimsRelDir)
	}

	key := binaryCacheKey{pathEnv: pathEnv, shimDir: shimDir}
	realBinaryMu.RLock()
	if cached, ok := realBinaryCache[key]; ok {
		realBinaryMu.RUnlock()
		return cached
	}
	realBinaryMu.RUnlock()

	resolved, err := FindRealBinary(pathEnv, shimDir)
	if err != nil {
		return "tmux"
	}

	realBinaryMu.Lock()
	realBinaryCache[key] = resolved
	realBinaryMu.Unlock()
	return resolved
}

// envLookup returns the last value for key in an environ slice (matching
// os/exec's last-entry-wins deduplication).
func envLookup(env []string, key string) (string, bool) {
	if len(env) == 0 {
		return "", false
	}
	prefix := key + "="
	val := ""
	found := false
	for _, entry := range env {
		if strings.HasPrefix(entry, prefix) {
			val = entry[len(prefix):]
			found = true
		}
	}
	return val, found
}
