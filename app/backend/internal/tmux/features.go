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
	featureOptionNotify   = "option-notify"
	featureNoTarget       = "no-target"
	featureNoPTY          = "no-pty"
	featureStreamMux      = "stream-mux"
	featureStreamMuxPaced = "stream-mux-paced"

	featureProbeTimeout = 3 * time.Second
)

// Features describes optional custom capabilities exposed by sahil87/tmux via
// the #{hexokit_features} format variable. Stock tmux leaves the variable empty,
// producing the zero value (all false).
type Features struct {
	OptionNotify   bool
	NoTarget       bool
	NoPTY          bool
	StreamMux      bool
	StreamMuxPaced bool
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
		case featureStreamMux:
			f.StreamMux = true
		case featureStreamMuxPaced:
			f.StreamMuxPaced = true
		}
	}
	return f
}

type binaryFeatureIdentity struct {
	path      string
	size      int64
	mtimeNano int64
}

type cachedServerFeatures struct {
	info  os.FileInfo
	feats Features
}

var (
	featuresCacheMu sync.RWMutex
	featuresCache   = map[binaryFeatureIdentity]Features{}

	serverFeaturesCacheMu sync.RWMutex
	serverFeaturesCache   = map[string]cachedServerFeatures{}

	// probeBinaryFeaturesFn is the test seam behind ProbeFeatures.
	probeBinaryFeaturesFn = probeBinaryFeatures
	// probeServerFeaturesFn is the test seam behind ServerFeatures.
	probeServerFeaturesFn = probeServerFeatures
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
// Side-effect-free (never starts a dead server). Results for live server
// sockets are cached in memory per socket file identity (os.SameFile + mtime)
// so repeat stream opens avoid spawning a tmux subprocess per attach while
// server restarts invalidate automatically. Returns zero Features on error or
// when running against stock tmux, ensuring pre-upgrade stock servers never
// receive unrecognized custom -f client flags.
func ServerFeatures(ctx context.Context, server string) Features {
	if server == "" {
		return Features{}
	}
	if ctx == nil {
		ctx = context.Background()
	}

	sockInfo, hasSock := statServerSocket(server)
	if hasSock {
		serverFeaturesCacheMu.RLock()
		cached, hit := serverFeaturesCache[server]
		serverFeaturesCacheMu.RUnlock()
		if hit && os.SameFile(cached.info, sockInfo) && cached.info.ModTime().Equal(sockInfo.ModTime()) {
			return cached.feats
		}
	}

	feats, cacheable := probeServerFeaturesFn(ctx, server)
	if !cacheable {
		return Features{}
	}
	if hasSock {
		serverFeaturesCacheMu.Lock()
		serverFeaturesCache[server] = cachedServerFeatures{info: sockInfo, feats: feats}
		serverFeaturesCacheMu.Unlock()
	}
	return feats
}

// EvictServerFeatures removes any cached server-feature entry for server.
// Called by KillServer alongside EvictCommandPipe.
func EvictServerFeatures(server string) {
	if server == "" {
		return
	}
	serverFeaturesCacheMu.Lock()
	delete(serverFeaturesCache, server)
	serverFeaturesCacheMu.Unlock()
}

func statServerSocket(server string) (os.FileInfo, bool) {
	sockPath := filepath.Join(SocketDir(), server)
	info, err := os.Stat(sockPath)
	if err != nil || !IsSocketMode(info.Mode()) {
		return nil, false
	}
	return info, true
}

func probeServerFeatures(ctx context.Context, server string) (Features, bool) {
	pctx, cancel := context.WithTimeout(ctx, featureProbeTimeout)
	defer cancel()
	args := append(serverArgs(server), "display-message", "-p", "#{hexokit_features}")
	out, err := RunOutput(pctx, args, RunOpts{})
	if err != nil {
		return Features{}, false
	}
	return ParseFeatures(string(out)), true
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
		path:      resolved,
		size:      info.Size(),
		mtimeNano: info.ModTime().UnixNano(),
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

	serverFeaturesCacheMu.Lock()
	serverFeaturesCache = map[string]cachedServerFeatures{}
	serverFeaturesCacheMu.Unlock()
}
