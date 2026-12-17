package tmux

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func writeExecFile(t *testing.T, dir, name, body string) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte(body), 0o755); err != nil {
		t.Fatalf("write %s: %v", p, err)
	}
	return p
}

func TestServerArgs(t *testing.T) {
	cases := []struct {
		server string
		want   []string
	}{
		{"default", []string{"-L", "default"}},
		{"runKit", []string{"-L", "runKit"}},
		{"", nil},
	}
	for _, tc := range cases {
		got := serverArgs(tc.server)
		if !slices.Equal(got, tc.want) {
			t.Errorf("serverArgs(%q) = %v, want %v", tc.server, got, tc.want)
		}
	}
}

func TestFindRealBinary(t *testing.T) {
	sep := string(os.PathListSeparator)

	t.Run("skips shimDir ahead of real tmux", func(t *testing.T) {
		shimDir := t.TempDir()
		realDir := t.TempDir()
		writeExecFile(t, shimDir, "tmux", "#!/bin/sh\necho SHIM\n")
		realBin := writeExecFile(t, realDir, "tmux", "#!/bin/sh\necho REAL\n")

		got, err := FindRealBinary(shimDir+sep+realDir, shimDir)
		if err != nil {
			t.Fatalf("FindRealBinary error: %v", err)
		}
		if got != realBin {
			t.Errorf("FindRealBinary = %q, want %q", got, realBin)
		}
	})

	t.Run("skips relocated shim by ShimMarker", func(t *testing.T) {
		strayDir := t.TempDir()
		realDir := t.TempDir()
		writeExecFile(t, strayDir, "tmux", "#!/bin/sh\n# "+ShimMarker+"\nexit 99\n")
		realBin := writeExecFile(t, realDir, "tmux", "#!/bin/sh\necho REAL\n")

		got, err := FindRealBinary(strayDir+sep+realDir, filepath.Join(t.TempDir(), "other-shims"))
		if err != nil {
			t.Fatalf("FindRealBinary error: %v", err)
		}
		if got != realBin {
			t.Errorf("FindRealBinary = %q, want %q", got, realBin)
		}
	})

	t.Run("skips legacy shim by tmux-guard literal", func(t *testing.T) {
		legacyDir := t.TempDir()
		realDir := t.TempDir()
		writeExecFile(t, legacyDir, "tmux", "#!/bin/sh\nexec /usr/local/bin/rk tmux-guard \"$@\"\n")
		realBin := writeExecFile(t, realDir, "tmux", "#!/bin/sh\necho REAL\n")

		got, err := FindRealBinary(legacyDir+sep+realDir, "")
		if err != nil {
			t.Fatalf("FindRealBinary error: %v", err)
		}
		if got != realBin {
			t.Errorf("FindRealBinary = %q, want %q", got, realBin)
		}
	})

	t.Run("skips empty PATH entries", func(t *testing.T) {
		if _, err := FindRealBinary(sep+sep, ""); err == nil {
			t.Fatal("expected error for empty PATH entries")
		}
	})

	t.Run("resolves plain test stub on PATH", func(t *testing.T) {
		stubDir := t.TempDir()
		stubBin := writeExecFile(t, stubDir, "tmux", "#!/bin/sh\necho STUB\n")

		got, err := FindRealBinary(stubDir, "")
		if err != nil {
			t.Fatalf("FindRealBinary error: %v", err)
		}
		if got != stubBin {
			t.Errorf("FindRealBinary = %q, want %q", got, stubBin)
		}
	})

	t.Run("errors when only shim exists", func(t *testing.T) {
		shimDir := t.TempDir()
		writeExecFile(t, shimDir, "tmux", "#!/bin/sh\n# "+ShimMarker+"\n")

		_, err := FindRealBinary(shimDir, shimDir)
		if err == nil {
			t.Fatal("expected error when only shim exists")
		}
		if !strings.Contains(err.Error(), "no real tmux") {
			t.Errorf("error = %q, want substring %q", err.Error(), "no real tmux")
		}
	})
}

// The tmux shll ships wins over any PATH order; without it PATH decides.
func TestFindRealBinary_ManagedWins(t *testing.T) {
	orig := managedBinaryFn
	t.Cleanup(func() { managedBinaryFn = orig })
	dir := t.TempDir()
	onPath := filepath.Join(dir, "tmux")
	if err := os.WriteFile(onPath, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ name, managed, path, want string }{
		{"over a PATH tmux", "/shll/bin/tmux", dir, "/shll/bin/tmux"},
		{"with no tmux on PATH", "/shll/bin/tmux", "", "/shll/bin/tmux"},
		{"absent, PATH decides", "", dir, onPath},
	} {
		t.Run(c.name, func(t *testing.T) {
			managedBinaryFn = func() string { return c.managed }
			got, err := FindRealBinary(c.path, "")
			if err != nil || got != c.want {
				t.Errorf("FindRealBinary = %q, %v, want %q", got, err, c.want)
			}
		})
	}
}

func TestResolveBinary(t *testing.T) {
	sep := string(os.PathListSeparator)

	t.Run("respects custom PATH in env and skips shim", func(t *testing.T) {
		home := t.TempDir()
		shimDir := filepath.Join(home, ShimsRelDir)
		if err := os.MkdirAll(shimDir, 0o755); err != nil {
			t.Fatal(err)
		}
		realDir := t.TempDir()
		writeExecFile(t, shimDir, "tmux", "#!/bin/sh\n# "+ShimMarker+"\nexit 99\n")
		realBin := writeExecFile(t, realDir, "tmux", "#!/bin/sh\necho REAL\n")

		env := []string{"HOME=" + home, "PATH=" + shimDir + sep + realDir}
		got := ResolveBinary(env)
		if got != realBin {
			t.Errorf("ResolveBinary = %q, want %q", got, realBin)
		}
		// Second call hits the positive cache and returns the same path.
		if got2 := ResolveBinary(env); got2 != realBin {
			t.Errorf("ResolveBinary (cached) = %q, want %q", got2, realBin)
		}
	})

	t.Run("falls back to tmux on miss without caching failure", func(t *testing.T) {
		dir := t.TempDir()
		env := []string{"HOME=" + t.TempDir(), "PATH=" + dir}
		if got := ResolveBinary(env); got != "tmux" {
			t.Fatalf("ResolveBinary (empty dir) = %q, want %q", got, "tmux")
		}
		// Installing tmux into the same dir must be seen immediately (miss not cached).
		realBin := writeExecFile(t, dir, "tmux", "#!/bin/sh\necho INSTALLED\n")
		if got := ResolveBinary(env); got != realBin {
			t.Errorf("ResolveBinary (after install) = %q, want %q", got, realBin)
		}
	})
}

func TestRunOutputAndKillServerDefault_BypassShimAndPassExplicitSocket(t *testing.T) {
	sep := string(os.PathListSeparator)
	home := t.TempDir()
	shimDir := filepath.Join(home, ShimsRelDir)
	if err := os.MkdirAll(shimDir, 0o755); err != nil {
		t.Fatal(err)
	}
	realDir := t.TempDir()
	argvLog := filepath.Join(t.TempDir(), "argv.log")

	// The shim fails loudly if invoked, proving internal/tmux bypasses it.
	writeExecFile(t, shimDir, "tmux", "#!/bin/sh\n# "+ShimMarker+"\necho SHIM_CALLED >&2\nexit 77\n")
	// The stub records every argv it receives and prints them to stdout.
	writeExecFile(t, realDir, "tmux", "#!/bin/sh\nprintf '%s\\n' \"$*\" >> '"+argvLog+"'\nprintf 'STUB:%s\\n' \"$*\"\n")

	t.Setenv("HOME", home)
	t.Setenv("PATH", shimDir+sep+realDir+sep+os.Getenv("PATH"))

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	out, err := RunOutput(ctx, []string{"-V"}, RunOpts{})
	if err != nil {
		t.Fatalf("RunOutput error: %v", err)
	}
	if strings.TrimSpace(string(out)) != "STUB:-V" {
		t.Errorf("RunOutput = %q, want %q", strings.TrimSpace(string(out)), "STUB:-V")
	}

	if err := KillServer("default"); err != nil {
		t.Fatalf("KillServer(\"default\") error: %v", err)
	}

	raw, err := os.ReadFile(argvLog)
	if err != nil {
		t.Fatalf("read argv log: %v", err)
	}
	lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
	if len(lines) < 2 || lines[len(lines)-1] != "-L default kill-server" {
		t.Errorf("KillServer(\"default\") argv log = %q, want final line %q", lines, "-L default kill-server")
	}
}
