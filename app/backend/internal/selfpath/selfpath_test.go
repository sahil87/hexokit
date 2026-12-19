package selfpath

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestStableForMapsCellarPathToBrewPrefixSymlink(t *testing.T) {
	cases := []struct {
		name, in, want string
	}{
		{"linuxbrew hexokit cellar", "/home/linuxbrew/.linuxbrew/Cellar/hexokit/3.20.22/bin/hexokit", "/home/linuxbrew/.linuxbrew/bin/hexokit"},
		{"macos hexokit cellar", "/opt/homebrew/Cellar/hexokit/3.20.22/bin/hexokit", "/opt/homebrew/bin/hexokit"},
		{"linuxbrew legacy run-kit cellar", "/home/linuxbrew/.linuxbrew/Cellar/run-kit/3.19.42/bin/run-kit", "/home/linuxbrew/.linuxbrew/bin/run-kit"},
		{"macos legacy run-kit cellar", "/opt/homebrew/Cellar/run-kit/0.5.3/bin/run-kit", "/opt/homebrew/bin/run-kit"},
		{"shll default libexec", "/home/u/.local/share/shll/libexec/hexokit/4.0.0/hexokit", "/home/u/.local/share/shll/bin/hexokit"},
		{"shll custom SHLL_HOME libexec", "/tmp/custom-shll/libexec/hexokit/4.0.0/hexokit", "/tmp/custom-shll/bin/hexokit"},
		{"shll bin direct", "/home/u/.local/share/shll/bin/hexokit", "/home/u/.local/share/shll/bin/hexokit"},
		{"usr local rk", "/usr/local/bin/rk", "/usr/local/bin/rk"},
		{"go bin rk", "/home/u/go/bin/rk", "/home/u/go/bin/rk"},
		{"empty", "", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := StableFor(tc.in); got != tc.want {
				t.Errorf("StableFor(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}

func TestIsShllInstalledAndRoot(t *testing.T) {
	cases := []struct {
		name     string
		in       string
		wantOK   bool
		wantRoot string
	}{
		{"default libexec", "/home/u/.local/share/shll/libexec/hexokit/4.0.0/hexokit", true, "/home/u/.local/share/shll"},
		{"custom SHLL_HOME libexec", "/tmp/test-shll/libexec/hexokit/4.0.0/hexokit", true, "/tmp/test-shll"},
		{"legacy run-kit libexec", "/home/u/.local/share/shll/libexec/run-kit/4.0.0/run-kit", true, "/home/u/.local/share/shll"},
		{"shll bin direct", "/home/u/.local/share/shll/bin/hexokit", true, "/home/u/.local/share/shll"},
		{"rootless libexec rejected", "/libexec/hexokit/4.0.0/hexokit", false, ""},
		{"brew cellar", "/opt/homebrew/Cellar/hexokit/3.44.0/bin/hexokit", false, ""},
		{"dev build", "/home/u/code/hexokit/dist/hexokit", false, ""},
		{"empty", "", false, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := IsShllInstalled(tc.in); got != tc.wantOK {
				t.Errorf("IsShllInstalled(%q) = %v, want %v", tc.in, got, tc.wantOK)
			}
			root, ok := ShllRootFor(tc.in)
			if ok != tc.wantOK || root != tc.wantRoot {
				t.Errorf("ShllRootFor(%q) = (%q, %v), want (%q, %v)", tc.in, root, ok, tc.wantRoot, tc.wantOK)
			}
		})
	}
}

func TestShllBinDirFor(t *testing.T) {
	for resolved, want := range map[string]string{
		"/h/.local/share/shll/libexec/hexokit/4.0.1/hexokit":    "/h/.local/share/shll/bin",
		"/opt/tools/libexec/hexokit/4.0.1/hexokit":              "/opt/tools/bin",
		"/h/.local/share/shll/bin/hexokit":                      "/h/.local/share/shll/bin",
		"/home/linuxbrew/.linuxbrew/Cellar/hexokit/4.0.1/bin/x": "",
		"/src/hexokit/bin/hexokit":                              "",
	} {
		if got := shllBinDirFor(resolved); got != want {
			t.Errorf("shllBinDirFor(%q) = %q, want %q", resolved, got, want)
		}
	}
}

func TestIsManagedInstalled(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want bool
	}{
		{"shll libexec", "/home/u/.local/share/shll/libexec/hexokit/4.0.0/hexokit", true},
		{"shll bin", "/home/u/.local/share/shll/bin/hexokit", true},
		{"brew cellar", "/opt/homebrew/Cellar/hexokit/3.44.0/bin/hexokit", true},
		{"dev build", "/home/u/code/hexokit/dist/hexokit", false},
		{"empty", "", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := IsManagedInstalled(tc.in); got != tc.want {
				t.Errorf("IsManagedInstalled(%q) = %v, want %v", tc.in, got, tc.want)
			}
		})
	}
}

func TestIsBrewInstalled(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want bool
	}{
		{"hexokit keg", "/opt/homebrew/Cellar/hexokit/3.20.22/bin/hexokit", true},
		{"linuxbrew hexokit keg", "/home/linuxbrew/.linuxbrew/Cellar/hexokit/3.20.22/bin/hexokit", true},
		{"legacy run-kit keg", "/opt/homebrew/Cellar/run-kit/3.20.21/bin/run-kit", true},
		{"retired rk keg", "/opt/homebrew/Cellar/rk/1.0.0/bin/rk", false},
		{"dev build", "/home/u/code/run-kit/app/backend/bin/rk", false},
		{"brew prefix symlink", "/opt/homebrew/bin/hexokit", false},
		{"empty", "", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := IsBrewInstalled(tc.in); got != tc.want {
				t.Errorf("IsBrewInstalled(%q) = %v, want %v", tc.in, got, tc.want)
			}
		})
	}
}

func TestStableComposesResolveAndStableFor(t *testing.T) {
	resolved, err := Resolve()
	if err != nil {
		t.Fatal(err)
	}
	got, err := Stable()
	if err != nil {
		t.Fatal(err)
	}
	if got == "" {
		t.Fatal("Stable() returned an empty path")
	}
	if want := StableFor(resolved); got != want {
		t.Errorf("Stable() = %q, want StableFor(Resolve()) = %q", got, want)
	}
}

func TestLauncherFor(t *testing.T) {
	if got := LauncherFor("/home/u"); got != "/home/u/.local/share/hexokit/bin/hexokit" {
		t.Errorf("LauncherFor = %q, want /home/u/.local/share/hexokit/bin/hexokit", got)
	}
	if got := LegacyLauncherFor("/home/u"); got != "/home/u/.local/share/rk/bin/run-kit" {
		t.Errorf("LegacyLauncherFor = %q, want /home/u/.local/share/rk/bin/run-kit", got)
	}
}

func TestLauncherComposesUserHomeDir(t *testing.T) {
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	got, err := Launcher()
	if err != nil {
		t.Fatal(err)
	}
	if want := LauncherFor(home); got != want {
		t.Errorf("Launcher() = %q, want LauncherFor(home) = %q", got, want)
	}
}

func TestLiveLauncherFor(t *testing.T) {
	newHome := func(t *testing.T) string {
		t.Helper()
		home := t.TempDir()
		if err := os.MkdirAll(filepath.Dir(LauncherFor(home)), 0o755); err != nil {
			t.Fatal(err)
		}
		return home
	}
	target := filepath.Join(t.TempDir(), "run-kit")
	if err := os.WriteFile(target, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}

	t.Run("live symlink accepted", func(t *testing.T) {
		home := newHome(t)
		if err := os.Symlink(target, LauncherFor(home)); err != nil {
			t.Fatal(err)
		}
		p, ok := LiveLauncherFor(home)
		if !ok || p != LauncherFor(home) {
			t.Errorf("LiveLauncherFor = (%q, %t), want (%q, true)", p, ok, LauncherFor(home))
		}
	})
	t.Run("absent rejected", func(t *testing.T) {
		if _, ok := LiveLauncherFor(newHome(t)); ok {
			t.Error("LiveLauncherFor accepted an absent launcher")
		}
	})
	t.Run("foreign regular file rejected", func(t *testing.T) {
		home := newHome(t)
		if err := os.WriteFile(LauncherFor(home), []byte("#!/bin/sh\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		if _, ok := LiveLauncherFor(home); ok {
			t.Error("LiveLauncherFor accepted a regular file (foreign — never rk's)")
		}
	})
	t.Run("dangling symlink rejected", func(t *testing.T) {
		home := newHome(t)
		if err := os.Symlink(filepath.Join(home, "deleted-keg"), LauncherFor(home)); err != nil {
			t.Fatal(err)
		}
		if _, ok := LiveLauncherFor(home); ok {
			t.Error("LiveLauncherFor accepted a dangling symlink")
		}
	})
}

func TestReplaceSymlinkReplacesTargetAtomically(t *testing.T) {
	dir := t.TempDir()
	link := filepath.Join(dir, "run-kit")
	if err := os.Symlink("/target/a", link); err != nil {
		t.Fatal(err)
	}
	if err := ReplaceSymlink("/target/b", link); err != nil {
		t.Fatal(err)
	}
	fi, err := os.Lstat(link)
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("%s is not a symlink", link)
	}
	target, err := os.Readlink(link)
	if err != nil {
		t.Fatal(err)
	}
	if target != "/target/b" {
		t.Errorf("link target = %q, want /target/b", target)
	}
	if stale, _ := filepath.Glob(filepath.Join(dir, ".run-kit.tmp-*")); len(stale) != 0 {
		t.Errorf("temp entries left behind: %v", stale)
	}
}

func TestReplaceSymlinkSweepsStaleTemps(t *testing.T) {
	dir := t.TempDir()
	link := filepath.Join(dir, "run-kit")
	if err := os.Symlink("/target/a", link); err != nil {
		t.Fatal(err)
	}
	stale := filepath.Join(dir, ".run-kit.tmp-2147483000")
	if err := os.Symlink("/target/old", stale); err != nil {
		t.Fatal(err)
	}
	// A regular file under the temp pattern is not rk's and survives the sweep.
	foreign := filepath.Join(dir, ".run-kit.tmp-2")
	if err := os.WriteFile(foreign, []byte("user file"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := ReplaceSymlink("/target/b", link); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(stale); !os.IsNotExist(err) {
		t.Errorf("stale temp symlink not swept: %v", err)
	}
	if _, err := os.Lstat(foreign); err != nil {
		t.Errorf("foreign temp file removed: %v", err)
	}
	target, err := os.Readlink(link)
	if err != nil {
		t.Fatal(err)
	}
	if target != "/target/b" {
		t.Errorf("link target = %q, want /target/b", target)
	}
}

func writeFakeExe(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
}

func TestResolveShll(t *testing.T) {
	t.Run("PATH hit wins over SHLL_HOME and XDG", func(t *testing.T) {
		pathDir := t.TempDir()
		shllHome := t.TempDir()
		home := t.TempDir()
		pathBin := filepath.Join(pathDir, "shll")
		writeFakeExe(t, pathBin)
		writeFakeExe(t, filepath.Join(shllHome, "bin", "shll"))
		writeFakeExe(t, filepath.Join(home, ".local", "share", "shll", "bin", "shll"))

		t.Setenv("PATH", pathDir)
		t.Setenv("SHLL_HOME", shllHome)
		t.Setenv("XDG_DATA_HOME", "")
		t.Setenv("HOME", home)

		got, err := ResolveShll()
		if err != nil {
			t.Fatalf("ResolveShll() error = %v", err)
		}
		if got != pathBin {
			t.Errorf("ResolveShll() = %q, want %q", got, pathBin)
		}
	})

	t.Run("SHLL_HOME fallback when missing from PATH", func(t *testing.T) {
		shllHome := t.TempDir()
		home := t.TempDir()
		want := filepath.Join(shllHome, "bin", "shll")
		writeFakeExe(t, want)
		writeFakeExe(t, filepath.Join(home, ".local", "share", "shll", "bin", "shll"))

		t.Setenv("PATH", t.TempDir())
		t.Setenv("SHLL_HOME", shllHome)
		t.Setenv("XDG_DATA_HOME", "")
		t.Setenv("HOME", home)

		got, err := ResolveShll()
		if err != nil {
			t.Fatalf("ResolveShll() error = %v", err)
		}
		if got != want {
			t.Errorf("ResolveShll() = %q, want %q", got, want)
		}
	})

	t.Run("XDG_DATA_HOME fallback", func(t *testing.T) {
		xdg := t.TempDir()
		want := filepath.Join(xdg, "shll", "bin", "shll")
		writeFakeExe(t, want)

		t.Setenv("PATH", t.TempDir())
		t.Setenv("SHLL_HOME", "")
		t.Setenv("XDG_DATA_HOME", xdg)
		t.Setenv("HOME", t.TempDir())

		got, err := ResolveShll()
		if err != nil {
			t.Fatalf("ResolveShll() error = %v", err)
		}
		if got != want {
			t.Errorf("ResolveShll() = %q, want %q", got, want)
		}
	})

	t.Run("default HOME fallback when XDG_DATA_HOME unset", func(t *testing.T) {
		home := t.TempDir()
		want := filepath.Join(home, ".local", "share", "shll", "bin", "shll")
		writeFakeExe(t, want)

		t.Setenv("PATH", t.TempDir())
		t.Setenv("SHLL_HOME", "")
		t.Setenv("XDG_DATA_HOME", "")
		t.Setenv("HOME", home)

		got, err := ResolveShll()
		if err != nil {
			t.Fatalf("ResolveShll() error = %v", err)
		}
		if got != want {
			t.Errorf("ResolveShll() = %q, want %q", got, want)
		}
	})

	t.Run("skips non-executable file and directory", func(t *testing.T) {
		shllHome := t.TempDir()
		home := t.TempDir()
		// Non-executable file in SHLL_HOME should be skipped.
		nonExec := filepath.Join(shllHome, "bin", "shll")
		if err := os.MkdirAll(filepath.Dir(nonExec), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(nonExec, []byte("not exec"), 0o644); err != nil {
			t.Fatal(err)
		}
		// Directory in default XDG path should also be skipped.
		if err := os.MkdirAll(filepath.Join(home, ".local", "share", "shll", "bin", "shll"), 0o755); err != nil {
			t.Fatal(err)
		}

		t.Setenv("PATH", t.TempDir())
		t.Setenv("SHLL_HOME", shllHome)
		t.Setenv("XDG_DATA_HOME", "")
		t.Setenv("HOME", home)

		if _, err := ResolveShll(); !errors.Is(err, exec.ErrNotFound) {
			t.Errorf("ResolveShll() err = %v, want errors.Is(exec.ErrNotFound)", err)
		}
	})
}

func TestResolveRestartHexokit(t *testing.T) {
	t.Run("live non-managed binary returns itself", func(t *testing.T) {
		exe := filepath.Join(t.TempDir(), "hexokit")
		writeFakeExe(t, exe)

		t.Setenv("PATH", t.TempDir())
		t.Setenv("SHLL_HOME", "")
		t.Setenv("XDG_DATA_HOME", "")
		t.Setenv("HOME", t.TempDir())

		got, err := ResolveRestartHexokit(exe)
		if err != nil {
			t.Fatalf("ResolveRestartHexokit() error = %v", err)
		}
		if got != exe {
			t.Errorf("ResolveRestartHexokit() = %q, want %q", got, exe)
		}
	})

	t.Run("live shll libexec binary returns StableFor symlink when live", func(t *testing.T) {
		root := t.TempDir()
		libexec := filepath.Join(root, "libexec", "hexokit", "4.0.5", "hexokit")
		stable := filepath.Join(root, "bin", "hexokit")
		writeFakeExe(t, libexec)
		if err := os.MkdirAll(filepath.Dir(stable), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(libexec, stable); err != nil {
			t.Fatal(err)
		}

		got, err := ResolveRestartHexokit(libexec)
		if err != nil {
			t.Fatalf("ResolveRestartHexokit() error = %v", err)
		}
		if got != stable {
			t.Errorf("ResolveRestartHexokit() = %q, want %q", got, stable)
		}
	})

	t.Run("deleted Cellar path falls back to default shll bin", func(t *testing.T) {
		home := t.TempDir()
		want := filepath.Join(home, ".local", "share", "shll", "bin", "hexokit")
		writeFakeExe(t, want)

		t.Setenv("PATH", t.TempDir())
		t.Setenv("SHLL_HOME", "")
		t.Setenv("XDG_DATA_HOME", "")
		t.Setenv("HOME", home)

		deletedCellar := filepath.Join(t.TempDir(), "Cellar", "hexokit", "3.43.4", "bin", "hexokit")
		got, err := ResolveRestartHexokit(deletedCellar)
		if err != nil {
			t.Fatalf("ResolveRestartHexokit() error = %v", err)
		}
		if got != want {
			t.Errorf("ResolveRestartHexokit() = %q, want %q", got, want)
		}
	})

	t.Run("linux deleted suffix falls back to SHLL_HOME", func(t *testing.T) {
		shllHome := t.TempDir()
		want := filepath.Join(shllHome, "bin", "hexokit")
		writeFakeExe(t, want)
		// Even if a file literally named "... (deleted)" existed, the suffix must be rejected.
		literalDeleted := filepath.Join(t.TempDir(), "hexokit (deleted)")
		writeFakeExe(t, literalDeleted)

		t.Setenv("PATH", t.TempDir())
		t.Setenv("SHLL_HOME", shllHome)
		t.Setenv("XDG_DATA_HOME", "")
		t.Setenv("HOME", t.TempDir())

		got, err := ResolveRestartHexokit(literalDeleted)
		if err != nil {
			t.Fatalf("ResolveRestartHexokit() error = %v", err)
		}
		if got != want {
			t.Errorf("ResolveRestartHexokit() = %q, want %q", got, want)
		}
	})

	t.Run("falls back to PATH when shll candidates absent", func(t *testing.T) {
		pathDir := t.TempDir()
		want := filepath.Join(pathDir, "hexokit")
		writeFakeExe(t, want)

		t.Setenv("PATH", pathDir)
		t.Setenv("SHLL_HOME", "")
		t.Setenv("XDG_DATA_HOME", "")
		t.Setenv("HOME", t.TempDir())

		got, err := ResolveRestartHexokit("/gone/Cellar/hexokit/3.43.4/bin/hexokit")
		if err != nil {
			t.Fatalf("ResolveRestartHexokit() error = %v", err)
		}
		if got != want {
			t.Errorf("ResolveRestartHexokit() = %q, want %q", got, want)
		}
	})

	t.Run("live Cellar binary with missing stable symlink prefers shll else returns live current", func(t *testing.T) {
		brewRoot := t.TempDir()
		cellarBin := filepath.Join(brewRoot, "Cellar", "hexokit", "3.43.4", "bin", "hexokit")
		writeFakeExe(t, cellarBin)

		t.Setenv("PATH", t.TempDir())
		t.Setenv("SHLL_HOME", "")
		t.Setenv("XDG_DATA_HOME", "")
		home := t.TempDir()
		t.Setenv("HOME", home)

		// Without shll fallback, falls back to the still-live currentExe.
		got, err := ResolveRestartHexokit(cellarBin)
		if err != nil {
			t.Fatalf("ResolveRestartHexokit() error = %v", err)
		}
		if got != cellarBin {
			t.Errorf("ResolveRestartHexokit() = %q, want live fallback %q", got, cellarBin)
		}

		// With shll fallback present, prefers the shll binary over the unlinked Cellar keg.
		shllBin := filepath.Join(home, ".local", "share", "shll", "bin", "hexokit")
		writeFakeExe(t, shllBin)
		got, err = ResolveRestartHexokit(cellarBin)
		if err != nil {
			t.Fatalf("ResolveRestartHexokit() error = %v", err)
		}
		if got != shllBin {
			t.Errorf("ResolveRestartHexokit() = %q, want shll %q", got, shllBin)
		}
	})

	t.Run("returns ErrNotFound when nothing resolves", func(t *testing.T) {
		t.Setenv("PATH", t.TempDir())
		t.Setenv("SHLL_HOME", t.TempDir())
		t.Setenv("XDG_DATA_HOME", t.TempDir())
		t.Setenv("HOME", t.TempDir())

		if _, err := ResolveRestartHexokit("/gone/hexokit"); !errors.Is(err, exec.ErrNotFound) {
			t.Errorf("ResolveRestartHexokit() err = %v, want errors.Is(exec.ErrNotFound)", err)
		}
	})
}
