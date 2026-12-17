package tmux

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const (
	featureOptionNotify = "option-notify"
	featureNoTarget     = "no-target"
	featureNoPTY        = "no-pty"

	featureProbeTimeout = 3 * time.Second
)

// Features describes optional custom capabilities exposed by sahil87/tmux via
// the #{hexokit_features} format variable. Stock tmux leaves the variable empty,
// producing the zero value (all false).
type Features struct {
	OptionNotify bool
	NoTarget     bool
	NoPTY        bool
}

// Any reports whether at least one custom feature is enabled.
func (f Features) Any() bool {
	return f.OptionNotify || f.NoTarget || f.NoPTY
}

// Intersect returns the capabilities present in both f and other.
func (f Features) Intersect(other Features) Features {
	return Features{
		OptionNotify: f.OptionNotify && other.OptionNotify,
		NoTarget:     f.NoTarget && other.NoTarget,
		NoPTY:        f.NoPTY && other.NoPTY,
	}
}

// ParseFeatures parses the comma-separated output of #{hexokit_features}.
// Unknown tokens and empty output are silently ignored so stock tmux yields
// zero Features.
func ParseFeatures(raw string) Features {
	var f Features
	for _, tok := range strings.Split(strings.TrimSpace(raw), ",") {
		switch strings.TrimSpace(tok) {
		case featureOptionNotify:
			f.OptionNotify = true
		case featureNoTarget:
			f.NoTarget = true
		case featureNoPTY:
			f.NoPTY = true
		}
	}
	return f
}

type binaryFeatureIdentity struct {
	path  string
	size  int64
	mtime time.Time
}

var (
	featuresCacheMu sync.RWMutex
	featuresCache   = map[binaryFeatureIdentity]Features{}

	// probeBinaryFeaturesFn is the test seam behind ProbeFeatures.
	probeBinaryFeaturesFn = probeBinaryFeatures
)

// ProbeFeatures probes #{hexokit_features} on the resolved real tmux binary
// once per (resolved path, size, mtime), caching the result in memory so
// replacing the binary on disk invalidates automatically. Always runs on an
// isolated temporary socket — never touches the default or any live server.
// Any failure or stock tmux yields zero Features.
func ProbeFeatures(ctx context.Context) Features {
	binPath, id, ok := resolveBinaryIdentity()
	if !ok {
		return Features{}
	}

	featuresCacheMu.RLock()
	cached, hit := featuresCache[id]
	featuresCacheMu.RUnlock()
	if hit {
		return cached
	}

	if ctx == nil {
		ctx = context.Background()
	}
	feats, cacheable := probeBinaryFeaturesFn(ctx, binPath)
	if !cacheable {
		return Features{}
	}

	featuresCacheMu.Lock()
	featuresCache[id] = feats
	featuresCacheMu.Unlock()
	return feats
}

// ServerFeatures queries #{hexokit_features} on an already-running tmux server.
// Side-effect-free (never starts a dead server). Returns zero Features on error
// or when running against stock tmux, ensuring pre-upgrade stock servers never
// receive unrecognized custom -f client flags.
func ServerFeatures(ctx context.Context, server string) Features {
	if server == "" {
		return Features{}
	}
	if ctx == nil {
		ctx = context.Background()
	}
	pctx, cancel := context.WithTimeout(ctx, featureProbeTimeout)
	defer cancel()
	args := append(serverArgs(server), "display-message", "-p", "#{hexokit_features}")
	out, err := RunOutput(pctx, args, RunOpts{})
	if err != nil {
		return Features{}
	}
	return ParseFeatures(string(out))
}

func resolveBinaryIdentity() (binPath string, id binaryFeatureIdentity, ok bool) {
	binPath = ResolveBinary(nil)
	if binPath == "" {
		return "", binaryFeatureIdentity{}, false
	}
	if !filepath.IsAbs(binPath) {
		looked, err := exec.LookPath(binPath)
		if err != nil {
			return "", binaryFeatureIdentity{}, false
		}
		binPath = looked
	}
	resolved := binPath
	if eval, err := filepath.EvalSymlinks(binPath); err == nil {
		resolved = eval
	}
	info, err := os.Stat(resolved)
	if err != nil {
		return "", binaryFeatureIdentity{}, false
	}
	return binPath, binaryFeatureIdentity{
		path:  resolved,
		size:  info.Size(),
		mtime: info.ModTime(),
	}, true
}

func probeBinaryFeatures(ctx context.Context, binPath string) (Features, bool) {
	// Keep the Unix socket path short (< 104 bytes on macOS).
	tmpDir, err := os.MkdirTemp("/tmp", "rk-f-*")
	if err != nil {
		tmpDir, err = os.MkdirTemp("", "rk-f-*")
		if err != nil {
			return Features{}, false
		}
	}
	defer os.RemoveAll(tmpDir)

	sockPath := filepath.Join(tmpDir, "s")
	pctx, cancel := context.WithTimeout(ctx, featureProbeTimeout)
	defer cancel()

	cmd := exec.CommandContext(pctx, binPath,
		"-S", sockPath,
		"-f", "/dev/null",
		"start-server", ";",
		"display-message", "-p", "#{hexokit_features}", ";",
		"kill-server",
	)
	cmd.Env = ScrubClientEnv()
	out, err := cmd.Output()
	if err != nil {
		// Do not poison the cache when the caller cancelled or timed out.
		if ctx.Err() != nil || pctx.Err() != nil {
			return Features{}, false
		}
		return Features{}, true
	}
	return ParseFeatures(string(out)), true
}

func resetFeaturesCacheForTest() {
	featuresCacheMu.Lock()
	featuresCache = map[binaryFeatureIdentity]Features{}
	featuresCacheMu.Unlock()
}
