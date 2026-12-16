package tmux

import (
	"errors"
	"strings"
	"testing"
)

// lookPathWith returns a lookPath stub resolving exactly the given binaries.
func lookPathWith(found ...string) func(string) (string, error) {
	set := make(map[string]bool, len(found))
	for _, f := range found {
		set[f] = true
	}
	return func(name string) (string, error) {
		if set[name] {
			return "/usr/bin/" + name, nil
		}
		return "", errors.New("not found")
	}
}

func TestInstallHint_DarwinAndLinux(t *testing.T) {
	cases := []struct {
		name     string
		goos     string
		lookPath func(string) (string, error)
		want     string
	}{
		{"darwin with shll", "darwin", lookPathWith("shll", "brew"), "install with: shll install"},
		{"darwin without shll", "darwin", lookPathWith("brew"), "install with: curl -fsSL https://hexokit.com/install | sh"},
		{"linux with shll", "linux", lookPathWith("shll", "apt-get"), "install with: shll install"},
		{"linux without shll", "linux", lookPathWith("apt-get", "dnf"), "install with: curl -fsSL https://hexokit.com/install | sh"},
		{"linux empty PATH", "linux", lookPathWith(), "install with: curl -fsSL https://hexokit.com/install | sh"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := InstallHint(tc.goos, tc.lookPath); got != tc.want {
				t.Errorf("InstallHint(%s) = %q, want %q", tc.goos, got, tc.want)
			}
		})
	}
}

func TestInstallHint_OtherGOOSFallsBack(t *testing.T) {
	for _, goos := range []string{"windows", "freebsd", "openbsd"} {
		if got := InstallHint(goos, lookPathWith("shll", "apt-get")); got != genericInstallHint {
			t.Errorf("InstallHint(%s) = %q, want %q", goos, got, genericInstallHint)
		}
	}
}

func TestUpgradeHint(t *testing.T) {
	cases := []struct {
		name     string
		goos     string
		lookPath func(string) (string, error)
		want     string
	}{
		{
			"darwin with shll", "darwin", lookPathWith("shll"),
			"tmux 3.6a is below the supported 3.8 — upgrade with: shll install",
		},
		{
			"darwin without shll", "darwin", lookPathWith("brew"),
			"tmux 3.6a is below the supported 3.8 — install shll (curl -fsSL https://hexokit.com/install | sh) then run: shll install",
		},
		{
			"linux with shll", "linux", lookPathWith("shll", "apt-get"),
			"tmux 3.6a is below the supported 3.8 — upgrade with: shll install",
		},
		{
			"linux without shll", "linux", lookPathWith("apt-get"),
			"tmux 3.6a is below the supported 3.8 — install shll (curl -fsSL https://hexokit.com/install | sh) then run: shll install",
		},
		{
			"other GOOS falls back", "freebsd", lookPathWith("shll", "brew"),
			"tmux 3.6a is below the supported 3.8 — upgrade tmux to 3.8 or newer",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := UpgradeHint(tc.goos, tc.lookPath, "3.6a"); got != tc.want {
				t.Errorf("UpgradeHint = %q, want %q", got, tc.want)
			}
		})
	}
}

// TestUpgradeHint_NeverRecommendsApt pins the rule that apt cannot deliver
// tmux >= 3.8 on LTS releases, so no branch of the upgrade ladder may name it.
func TestUpgradeHint_NeverRecommendsApt(t *testing.T) {
	for _, goos := range []string{"darwin", "linux"} {
		got := UpgradeHint(goos, lookPathWith("apt-get", "dnf"), "3.6a")
		if strings.Contains(got, "apt") {
			t.Errorf("UpgradeHint(%s) = %q — must never recommend apt", goos, got)
		}
		if !strings.Contains(got, "3.6a") || !strings.Contains(got, FloorString) {
			t.Errorf("UpgradeHint(%s) = %q — must name the found version and the floor", goos, got)
		}
	}
}
