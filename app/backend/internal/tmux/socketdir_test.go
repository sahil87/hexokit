package tmux

import (
	"fmt"
	"net"
	"os"
	"path/filepath"
	"testing"
)

func TestSocketDir(t *testing.T) {
	uid := os.Getuid()
	tests := []struct {
		name   string
		set    bool
		tmpdir string
		want   string
	}{
		{"unset", false, "", fmt.Sprintf("/tmp/tmux-%d", uid)},
		{"empty", true, "", fmt.Sprintf("/tmp/tmux-%d", uid)},
		{"tmp", true, "/tmp", fmt.Sprintf("/tmp/tmux-%d", uid)},
		{"tmp trailing slash", true, "/tmp/", fmt.Sprintf("/tmp/tmux-%d", uid)},
		{"other folder", true, "/some/dir", fmt.Sprintf("/some/dir/tmux-%d", uid)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if tt.set {
				t.Setenv("TMUX_TMPDIR", tt.tmpdir)
			} else {
				t.Setenv("TMUX_TMPDIR", "")
				if err := os.Unsetenv("TMUX_TMPDIR"); err != nil {
					t.Fatal(err)
				}
			}
			if got := SocketDir(); got != tt.want {
				t.Errorf("SocketDir() = %q, want %q", got, tt.want)
			}
		})
	}
}

// TestScanSocketDir_HonorsTmuxTmpdir proves ScanSocketDir reads the resolved
// folder: a socket under <TMUX_TMPDIR>/tmux-<uid> is a candidate, and a regular
// file directly in TMUX_TMPDIR is not.
func TestScanSocketDir_HonorsTmuxTmpdir(t *testing.T) {
	base, err := os.MkdirTemp("", "rk")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(base) })
	t.Setenv("TMUX_TMPDIR", base)

	sockDir := SocketDir()
	if err := os.MkdirAll(sockDir, 0o700); err != nil {
		t.Fatal(err)
	}
	ln, err := net.Listen("unix", filepath.Join(sockDir, "demo"))
	if err != nil {
		t.Skipf("cannot create unix socket on this platform: %v", err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	if err := os.WriteFile(filepath.Join(base, "stray"), nil, 0o600); err != nil {
		t.Fatal(err)
	}

	got, err := ScanSocketDir(t.Context())
	if err != nil {
		t.Fatalf("ScanSocketDir: %v", err)
	}
	if len(got) != 1 || got[0] != "demo" {
		t.Errorf("ScanSocketDir = %v, want [demo]", got)
	}
}

func TestIsSocketMode(t *testing.T) {
	dir, err := os.MkdirTemp("", "rk")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })

	ln, err := net.Listen("unix", filepath.Join(dir, "sock"))
	if err != nil {
		t.Skipf("cannot create unix socket on this platform: %v", err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	if err := os.WriteFile(filepath.Join(dir, "file"), nil, 0o600); err != nil {
		t.Fatal(err)
	}

	for name, want := range map[string]bool{"sock": true, "file": false, ".": false} {
		info, err := os.Lstat(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		if got := IsSocketMode(info.Mode()); got != want {
			t.Errorf("IsSocketMode(%s) = %v, want %v", name, got, want)
		}
	}
}
