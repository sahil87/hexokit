package daemon

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"hexokit/internal/testutil"
)

func withShllBinDir(t *testing.T, dir string) {
	t.Helper()
	orig := shllBinDirFn
	shllBinDirFn = func() string { return dir }
	t.Cleanup(func() { shllBinDirFn = orig })
}

func TestWithManagedBin(t *testing.T) {
	const bin = "/h/.local/share/shll/bin"
	const shims = "/h/.local/share/rk/shims"
	cases := []struct {
		name, path, bin, want string
	}{
		{"not a shll install", "/usr/bin:/bin", "", "/usr/bin:/bin"},
		{"goes before the system dirs", "/usr/local/bin:/usr/bin", bin, bin + ":/usr/local/bin:/usr/bin"},
		{"leading shims stay first", shims + ":/usr/bin", bin, shims + ":" + bin + ":/usr/bin"},
		{"shims behind brew move first", "/brew/bin:" + shims + ":/usr/bin", bin, shims + ":" + bin + ":/brew/bin:/usr/bin"},
		{"the user's own order is kept", "/usr/bin:" + bin, bin, "/usr/bin:" + bin},
		{"trailing slash counts as listed", "/usr/bin:" + bin + "/", bin, "/usr/bin:" + bin + "/"},
		{"empty PATH", "", bin, bin},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := withManagedBin(c.path, c.bin); got != c.want {
				t.Errorf("withManagedBin(%q) = %q, want %q", c.path, got, c.want)
			}
		})
	}
}

// A login shell whose profile never mentions shll still yields an environment
// where shll's tmux is the first one, even with a system tmux on its PATH or
// none at all.
func TestLoginEnv_PutsManagedBinOnCapturedPath(t *testing.T) {
	managed, system := t.TempDir(), t.TempDir()
	testutil.WriteStub(t, managed, "tmux", "#!/bin/sh\n")
	testutil.WriteStub(t, system, "tmux", "#!/bin/sh\n")
	withShllBinDir(t, managed)

	for _, c := range []struct{ name, path string }{
		{"system tmux on the login PATH", system},
		{"no tmux on the login PATH", "/nonexistent-rk-dir"},
	} {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			testutil.WriteStub(t, dir, "fakesh", "#!/bin/sh\nprintf '"+loginEnvMarker+"\\0HOME=/h\\0PATH="+c.path+"\\0'\n")
			withLoginShell(t, filepath.Join(dir, "fakesh"))

			env, err := LoginEnv(context.Background())
			if err != nil {
				t.Fatalf("LoginEnv: %v", err)
			}
			if got, _ := envValue(env, "PATH"); got != managed+":"+c.path {
				t.Errorf("PATH = %q, want %q first", got, managed)
			}
		})
	}
}

func TestAdoptManagedPath(t *testing.T) {
	home := t.TempDir()
	withShllBinDir(t, "/shll/bin")
	t.Setenv("HOME", home)

	t.Run("a normal caller gains shll's bin", func(t *testing.T) {
		withAccountHome(t, home)
		t.Setenv("PATH", "/usr/bin")
		adoptManagedPath()
		if got := os.Getenv("PATH"); got != "/shll/bin:/usr/bin" {
			t.Errorf("PATH = %q, want shll's bin first", got)
		}
	})
	t.Run("an isolated caller keeps its PATH", func(t *testing.T) {
		withAccountHome(t, "/home/real-account")
		t.Setenv("PATH", "/rig/bin:/usr/bin")
		adoptManagedPath()
		if got := os.Getenv("PATH"); got != "/rig/bin:/usr/bin" {
			t.Errorf("PATH = %q, want the rig's", got)
		}
	})
}
