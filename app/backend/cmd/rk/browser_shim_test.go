package main

import (
	"bufio"
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBrowserShimRunsBrowseAndFallsBack(t *testing.T) {
	home := t.TempDir()
	rk := writeStub(t, t.TempDir(), "rk", "#!/bin/sh\nprintf '%s\\n' \"$@\"\n", 0o755)
	dir := rkShimsDir(home)
	script := browserShimScript(rk, xdgOpenMarker, false)
	shim := writeStub(t, dir, xdgOpenName, script, 0o755)
	moved := writeStub(t, t.TempDir(), xdgOpenName, script, 0o755)
	real := writeStub(t, t.TempDir(), xdgOpenName, "#!/bin/sh\nprintf '%s\\n' \"${BROWSER-unset}\" \"${_rk_real-unset}\" \"$@\"\nexit 23\n", 0o755)
	if got := tmuxShimExecTarget(script); got != rk {
		t.Fatalf("embedded exec = %q, want %q", got, rk)
	}
	util := shimUtilDir(t)
	run := shimRun{
		shim: shim, home: home,
		path: strings.Join([]string{dir + "//", filepath.Dir(moved), filepath.Dir(real), util}, ":"),
		env:  []string{"BROWSER=rk-browser", "_rk_real=caller"},
		args: []string{"http://example.test/?a=one&b=two", "argument with spaces"},
	}
	got := runShim(t, run)
	if got.stdout != "browse\n"+strings.Join(run.args, "\n")+"\n" || got.stderr != "" || got.code != 0 {
		t.Fatalf("rk exec = %+v", got)
	}
	if err := os.Remove(rk); err != nil {
		t.Fatal(err)
	}
	got = runShim(t, run)
	if got.stdout != "unset\nunset\n"+strings.Join(run.args, "\n")+"\n" || strings.Count(got.stderr, "\n") != 1 || got.code != 23 {
		t.Fatalf("platform exec = %+v", got)
	}
	run.args = []string{" \tJaVa\nScRiPt:example"}
	got = runShim(t, run)
	if got.stdout != "" || got.code != 1 || !strings.Contains(got.stderr, "URLs are refused") {
		t.Fatalf("unsafe fallback = %+v", got)
	}
	if err := os.Remove(filepath.Join(util, "sleep")); err != nil {
		t.Fatal(err)
	}
	run.args = []string{"about:blank"}
	got = runShim(t, run)
	if got.code != 23 || strings.Count(got.stderr, "\n") != 1 {
		t.Fatalf("fallback without sleep = %+v", got)
	}
}

func TestBrowserShimInstallerPlatformsAndOwnership(t *testing.T) {
	const rk = "/opt/example/bin/rk"
	for _, goos := range []string{"linux", "darwin"} {
		t.Run(goos, func(t *testing.T) {
			home := t.TempDir()
			var out bytes.Buffer
			sink := newSinkWriters(&out, &out)
			run := func(uninstall bool) {
				t.Helper()
				if err := applyManagedShims(sink, bufio.NewReader(strings.NewReader("")), home, "", rk, uninstall, consent{yes: true}, goos); err != nil {
					t.Fatal(err)
				}
			}
			xdg := filepath.Join(rkShimsDir(home), xdgOpenName)
			browser := filepath.Join(rkShimsDir(home), browserShimName)
			startup := filepath.Join(home, ".zshenv")
			oldBlock := strings.Replace(tmuxGuardPathBlock, "export BROWSER=rk-browser\n", "", 1)
			if err := os.WriteFile(startup, []byte("# before\n"+oldBlock+"# after\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			run(false)
			if got := readFileOrEmpty(t, startup); got != "# before\n"+tmuxGuardPathBlock+"# after\n" {
				t.Fatalf("startup = %q", got)
			}
			if got := readFileOrEmpty(t, xdg); strings.Contains(got, xdgOpenMarker) != (goos == "linux") {
				t.Errorf("unexpected xdg-open install for %s", goos)
			}
			got := readFileOrEmpty(t, browser)
			if !strings.Contains(got, browserMarker) || strings.Contains(got, macOpener) != (goos == "darwin") {
				t.Errorf("incorrect platform fallback in browser shim")
			}
			if err := os.Chmod(browser, 0o644); err != nil {
				t.Fatal(err)
			}
			run(false)
			info, err := os.Stat(browser)
			if err != nil || info.Mode().Perm() != 0o755 {
				t.Fatalf("mode repair: %v %v", info, err)
			}
			if err := os.WriteFile(browser, nil, 0o755); err != nil {
				t.Fatal(err)
			}
			run(true)
			if _, err := os.Stat(browser); err != nil {
				t.Errorf("uninstall removed marker-less browser: %v", err)
			}
			if got := readFileOrEmpty(t, startup); got != "# before\n# after\n" {
				t.Errorf("uninstalled startup = %q", got)
			}
		})
	}
}

func TestBrowserShimWaitsForRkDuringRelink(t *testing.T) {
	home := t.TempDir()
	rk := filepath.Join(home, "rk")
	dir := rkShimsDir(home)
	shim := writeStub(t, dir, browserShimName, browserShimScript(rk, browserMarker, false), 0o755)
	util := t.TempDir()
	writeStub(t, util, "sleep", "#!/bin/sh\nexec /bin/mv \"$HOME/rk-ready\" \"$HOME/rk\"\n", 0o755)
	writeStub(t, home, "rk-ready", "#!/bin/sh\nprintf '%s\\n' \"$@\"\n", 0o755)
	got := runShim(t, shimRun{shim: shim, home: home, path: util, args: []string{":4321"}})
	if got.code != 0 || got.stderr != "" || got.stdout != "browse\n:4321\n" {
		t.Fatalf("exec after relink = %+v", got)
	}
}
