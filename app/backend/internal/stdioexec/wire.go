// Package stdioexec provides a pooled NDJSON v1 `--stdio` worker client for
// shll toolkit binaries (`gig`, `fab`, `hop`, `wt`) with identity-keyed
// auto-respawn on binary upgrades and transparent fallback to cold
// `exec.CommandContext`.
package stdioexec

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

const (
	// maxLineBytes caps a single NDJSON message line at 16 MiB (matching the
	// frozen serve --stdio wire contract, well above bufio.Scanner's 64 KiB cap).
	maxLineBytes = 16 << 20
	readBufSize  = 64 * 1024

	supportedProtocolVersion = 1

	defaultMaxWorkersPerBinary = 2
	defaultIdleTimeout         = 5 * time.Minute
	defaultHandshakeTimeout    = 2 * time.Second
	defaultWaitDelay           = time.Second
)

var errLineTooLong = errors.New("stdioexec: response line exceeds 16 MiB limit")

// Identity identifies an executable on disk via its symlink-resolved path,
// byte size, and modification time.
type Identity struct {
	Path  string
	Size  int64
	Mtime time.Time
}

// Equal reports whether two identities refer to the same on-disk build.
func (i Identity) Equal(o Identity) bool {
	return i.Path == o.Path && i.Size == o.Size && i.Mtime.Equal(o.Mtime)
}

// Call describes one tool invocation.
type Call struct {
	Binary   string
	Args     []string
	Dir      string
	Stdin    []byte
	Env      []string // optional custom env; non-empty bypasses warm pool and uses cold exec directly
	EnvUnset []string // e.g. ["TMUX", "TMUX_PANE"]
	Timeout  time.Duration
}

// Result holds the completed process's captured streams and exit status.
type Result struct {
	Stdout   []byte
	Stderr   []byte
	ExitCode int
}

// ExitError is returned alongside Result whenever a command exits non-zero on
// either the warm-worker or cold-exec path.
type ExitError struct {
	Binary   string
	ExitCode int
	Stderr   []byte
}

func (e *ExitError) Error() string {
	msg := strings.TrimSpace(string(e.Stderr))
	if msg == "" {
		return fmt.Sprintf("%s exited with status %d", e.Binary, e.ExitCode)
	}
	return fmt.Sprintf("%s exited with status %d: %s", e.Binary, e.ExitCode, msg)
}

type wireBanner struct {
	Protocol int    `json:"protocol"`
	Tool     string `json:"tool"`
	Version  string `json:"version"`
}

type wireRequest struct {
	ID        uint64   `json:"id"`
	Args      []string `json:"args"`
	Dir       string   `json:"dir,omitempty"`
	Stdin     []byte   `json:"stdin_b64,omitempty"`
	EnvUnset  []string `json:"env_unset,omitempty"`
	TimeoutMS int      `json:"timeout_ms,omitempty"`
}

type wireResponse struct {
	ID       uint64 `json:"id"`
	ExitCode int    `json:"exit_code"`
	Stdout   []byte `json:"stdout_b64,omitempty"`
	Stderr   []byte `json:"stderr_b64,omitempty"`
}

// resolveBinary locates binary on PATH (preserving exec.ErrNotFound via
// wrapping), resolves symlinks best-effort, and stats it into an Identity.
func resolveBinary(binary string) (string, Identity, error) {
	path, err := exec.LookPath(binary)
	if err != nil {
		return "", Identity{}, fmt.Errorf("%s: %w", binary, err)
	}
	resolved := path
	if sym, symErr := filepath.EvalSymlinks(path); symErr == nil {
		resolved = sym
	}
	info, err := os.Stat(resolved)
	if err != nil {
		return "", Identity{}, err
	}
	return resolved, Identity{
		Path:  resolved,
		Size:  info.Size(),
		Mtime: info.ModTime(),
	}, nil
}

// readBoundedLine reads one newline-terminated line up to limit bytes.
// EOF with zero unread bytes returns io.EOF; EOF mid-line without a trailing
// newline returns io.ErrUnexpectedEOF so truncated JSON is never decoded.
func readBoundedLine(r *bufio.Reader, limit int) ([]byte, error) {
	var buf []byte
	for {
		frag, err := r.ReadSlice('\n')
		if len(buf)+len(frag) > limit {
			return nil, errLineTooLong
		}
		if err == nil {
			if len(buf) == 0 {
				return bytes.TrimRight(frag, "\r\n"), nil
			}
			buf = append(buf, frag...)
			return bytes.TrimRight(buf, "\r\n"), nil
		}
		if errors.Is(err, bufio.ErrBufferFull) {
			buf = append(buf, frag...)
			continue
		}
		if errors.Is(err, io.EOF) {
			if len(buf) == 0 && len(frag) == 0 {
				return nil, io.EOF
			}
			return nil, io.ErrUnexpectedEOF
		}
		return nil, err
	}
}
