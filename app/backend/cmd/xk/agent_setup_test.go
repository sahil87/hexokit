package main

import (
	"bufio"
	"bytes"
	"context"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"hexokit/internal/selfpath"
	"hexokit/internal/testutil"
	"hexokit/internal/tmux"
)

// testLauncherPath is the launcher argument for the two-path hook wiring in
// tests: the rk-owned launcher symlink the installed wrappers exec first, with
// the existing fixture path ("/opt/homebrew/bin/rk" etc.) kept as the stable
// fallback.
const testLauncherPath = "/home/u/.local/share/rk/bin/run-kit"

func TestReadSettingsTolerant(t *testing.T) {
	dir := t.TempDir()

	t.Run("missing file → empty object", func(t *testing.T) {
		m, err := readSettings(filepath.Join(dir, "nope.json"))
		if err != nil {
			t.Fatalf("missing file should not error: %v", err)
		}
		if len(m) != 0 {
			t.Errorf("missing file should yield empty map, got %v", m)
		}
	})

	t.Run("empty file → empty object", func(t *testing.T) {
		p := filepath.Join(dir, "empty.json")
		if err := os.WriteFile(p, []byte("   \n"), 0o600); err != nil {
			t.Fatal(err)
		}
		m, err := readSettings(p)
		if err != nil || len(m) != 0 {
			t.Errorf("empty file should yield empty map, got (%v, %v)", m, err)
		}
	})

	t.Run("corrupt file → error", func(t *testing.T) {
		p := filepath.Join(dir, "corrupt.json")
		if err := os.WriteFile(p, []byte("{not json"), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := readSettings(p); err == nil {
			t.Error("corrupt file should surface an error, not silently clobber")
		}
	})
}

func TestConfirmGate(t *testing.T) {
	cases := []struct {
		in   string
		want bool
	}{
		{"y\n", true},
		{"Y\n", true},
		{"yes\n", true},
		{"YES\n", true},
		{"n\n", false},
		{"\n", false},
		{"nope\n", false},
		{"", false},
	}
	for _, c := range cases {
		got := confirm(bufio.NewReader(strings.NewReader(c.in)))
		if got != c.want {
			t.Errorf("confirm(%q) = %v, want %v", c.in, got, c.want)
		}
	}
}

// TestIsTerminalRejectsNonTTYFiles pins the TTY-detection fix: a char-device
// check alone (os.ModeCharDevice) treats /dev/null as a terminal, which would
// make the Principle 1 non-TTY refusal silently not fire for `agent-setup
// </dev/null` — the exact non-interactive shape an agent uses. term.IsTerminal
// (a TCGETS ioctl) correctly classifies /dev/null and a pipe as NOT a terminal.
func TestIsTerminalRejectsNonTTYFiles(t *testing.T) {
	// /dev/null is a character device but not a terminal.
	devNull, err := os.Open(os.DevNull)
	if err != nil {
		t.Fatalf("open %s: %v", os.DevNull, err)
	}
	defer devNull.Close()
	if isTerminal(devNull) {
		t.Errorf("isTerminal(%s) = true, want false (a char device is not a terminal)", os.DevNull)
	}

	// A pipe (os.Pipe) is not a terminal.
	pr, pw, err := os.Pipe()
	if err != nil {
		t.Fatalf("os.Pipe: %v", err)
	}
	defer pr.Close()
	defer pw.Close()
	if isTerminal(pr) {
		t.Error("isTerminal(pipe reader) = true, want false")
	}

	// A non-*os.File reader (e.g. a test's strings.Reader) is not a terminal.
	if isTerminal(strings.NewReader("")) {
		t.Error("isTerminal(strings.Reader) = true, want false")
	}
}

func TestResolveRkPathIsAbsoluteAndNotSymlinkResolved(t *testing.T) {
	// resolveRkPath returns "" ONLY on total resolution failure (both
	// exec.LookPath and os.Executable fail); validateHookPath then fails the
	// install fast. A running test process always resolves via one branch or the
	// other, and (when it falls back to os.Executable) must NOT resolve symlinks —
	// resolving would pin the Cellar path and re-freeze the hook. We can't assert
	// the LookPath branch portably, but under a normal test run resolution
	// succeeds, so we assert a non-empty, absolute path is returned.
	got := resolveRkPath()
	if got == "" {
		t.Fatal("resolveRkPath returned empty; resolution should succeed in a test process")
	}
	if !filepath.IsAbs(got) {
		t.Fatalf("resolveRkPath returned non-absolute path %q; the hook needs an absolute path", got)
	}
}

func TestValidateHookPath(t *testing.T) {
	// A valid hook path must be a STABLE, PATH-independent absolute path with no
	// shell-active characters: the rk path is embedded double-quoted inside a
	// single-quoted sh -c string, so any of ' " $ ` \ would break out of or be
	// reinterpreted within that quoting, and a non-absolute path (incl. a bare
	// "rk") would reintroduce the PATH dependency the absolute path exists to
	// avoid. Install must REJECT all these (clear error over fragile escaping or a
	// silent PATH-dependent fallback).
	valid := []string{
		"/opt/homebrew/bin/rk",
		"/home/linuxbrew/.linuxbrew/bin/rk",
		"/path with spaces/rk", // spaces are fine inside double quotes
	}
	for _, p := range valid {
		if err := validateHookPath(p); err != nil {
			t.Errorf("validateHookPath(%q) = %v, want nil", p, err)
		}
	}
	invalid := []string{
		"",                   // total resolution failure — nothing to embed
		"rk",                 // bare name is PATH-dependent, not absolute
		"bin/rk",             // relative path is PATH/cwd-dependent, not absolute
		`/tmp/o'brien/rk`,    // ' terminates the outer single-quoted string
		`/tmp/say"cheese/rk`, // " terminates the double-quoted path
		`/tmp/$HOME/rk`,      // $ expands inside double quotes
		"/tmp/`id`/rk",       // backtick substitutes inside double quotes
		`/tmp/back\slash/rk`, // \ escapes inside double quotes
		"/tmp/new\nline/rk",  // newline breaks the generated JS / TOML strings
		"/tmp/tab\there/rk",  // any control character does
		"/tmp/del\x7f/rk",
	}
	for _, p := range invalid {
		if err := validateHookPath(p); err == nil {
			t.Errorf("validateHookPath(%q) = nil, want error (invalid: empty, non-absolute, or shell-unsafe)", p)
		}
	}
}

// --- quiet-gating (Toolkit Principle 9) --------------------------------------

// TestAgentSetupFamilyMemberNoDeprecation pins the other half of the alias
// contract: the family form `rk agent setup` is the canonical spelling and must
// NOT carry any deprecation warning.
func TestAgentSetupFamilyMemberNoDeprecation(t *testing.T) {
	// A stub gig answers the hook preview and the context hook; nothing here
	// depends on the host's install.
	_, _ = testutil.GigOnPath(t, testutil.GigStub{})
	t.Setenv("HOME", t.TempDir())

	var stdout, stderr bytes.Buffer
	root := newRootCmd()
	root.SetOut(&stdout)
	root.SetErr(&stderr)
	root.SetArgs([]string{"agent", "setup", "--dry-run"})

	if err := root.Execute(); err != nil {
		t.Fatalf("agent setup --dry-run via Execute() error: %v", err)
	}
	if !strings.Contains(stdout.String(), "agent hooks: will install through gig") {
		t.Errorf("agent setup --dry-run must render the hooks summary, got stdout: %q", stdout.String())
	}
	if got := stdout.String() + stderr.String(); strings.Contains(got, "deprecated") {
		t.Errorf("the family form must not print a deprecation warning, got stdout: %q stderr: %q", stdout.String(), stderr.String())
	}
}

// --- tmux guard shim artifact ---------------------------------------------------

// NOTE (tmux safety): every tmux-shim test operates on t.TempDir() homes only —
// no test ever writes the invoking user's real startup files or shim dir, and
// no tmux server is started, attached to, or killed.

// installShim runs the install pass of applyTmuxShim into a temp home with
// non-interactive consent, failing the test on error.
func installShim(t *testing.T, home, rkPath string) {
	t.Helper()
	var out bytes.Buffer
	sink := newSinkWriters(&out, &out)
	if err := applyTmuxShim(sink, bufio.NewReader(strings.NewReader("")), home, "", rkPath, false, consent{yes: true}); err != nil {
		t.Fatalf("applyTmuxShim install error: %v", err)
	}
}

func readFileOrEmpty(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return ""
		}
		t.Fatal(err)
	}
	return string(data)
}

func TestTmuxShimFreshInstall(t *testing.T) {
	home := t.TempDir()
	installShim(t, home, "/opt/homebrew/bin/rk")

	// Shim file: present, executable, marker-owned, exec'ing `mux guard` via the
	// absolute rk path (second-generation form).
	shim := readFileOrEmpty(t, tmuxShimPath(home))
	if !strings.Contains(shim, tmuxShimMarker) {
		t.Errorf("shim missing ownership marker: %q", shim)
	}
	if !strings.Contains(shim, `exec "/opt/homebrew/bin/rk" mux guard "$@"`) {
		t.Errorf("shim missing the mux guard exec line: %q", shim)
	}
	info, err := os.Stat(tmuxShimPath(home))
	if err != nil {
		t.Fatalf("stat shim: %v", err)
	}
	if info.Mode().Perm()&0o111 == 0 {
		t.Errorf("shim is not executable: %v", info.Mode())
	}

	// PATH block: in .zshenv and .bashrc; .bash_profile NOT created.
	for _, name := range []string{".zshenv", ".bashrc"} {
		content := readFileOrEmpty(t, filepath.Join(home, name))
		if !strings.Contains(content, tmuxGuardBlockBegin) || !strings.Contains(content, tmuxGuardBlockEnd) {
			t.Errorf("%s missing the marker-owned PATH block: %q", name, content)
		}
		if !strings.Contains(content, `.local/share/hexokit/shims`) {
			t.Errorf("%s block does not prepend the shims dir: %q", name, content)
		}
	}
	if _, err := os.Stat(filepath.Join(home, ".bash_profile")); !os.IsNotExist(err) {
		t.Errorf(".bash_profile must not be created by the install; stat err = %v", err)
	}
	for _, absent := range []string{".bash_login", ".profile"} {
		if _, err := os.Stat(filepath.Join(home, absent)); !os.IsNotExist(err) {
			t.Errorf("%s must not be created by the install; stat err = %v", absent, err)
		}
	}
}

func TestTmuxShimInstallIntoExistingBashProfile(t *testing.T) {
	home := t.TempDir()
	profile := filepath.Join(home, ".bash_profile")
	if err := os.WriteFile(profile, []byte("# mine\nsource ~/.bashrc\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	installShim(t, home, "/opt/homebrew/bin/rk")

	content := readFileOrEmpty(t, profile)
	if !strings.Contains(content, "# mine") || !strings.Contains(content, "source ~/.bashrc") {
		t.Errorf("existing .bash_profile content lost: %q", content)
	}
	if !strings.Contains(content, tmuxGuardBlockBegin) {
		t.Errorf("existing .bash_profile did not receive the PATH block: %q", content)
	}
}

func TestTmuxShimInstallIntoExistingProfileAndBashLogin(t *testing.T) {
	home := t.TempDir()
	dotProfile := filepath.Join(home, ".profile")
	bashLogin := filepath.Join(home, ".bash_login")
	if err := os.WriteFile(dotProfile, []byte("# ubuntu profile\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(bashLogin, []byte("# bash login\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	installShim(t, home, "/opt/homebrew/bin/rk")

	for _, path := range []string{dotProfile, bashLogin} {
		content := readFileOrEmpty(t, path)
		if !strings.Contains(content, tmuxGuardBlockBegin) {
			t.Errorf("existing %s did not receive the PATH block: %q", filepath.Base(path), content)
		}
	}

	// Uninstall strips the block cleanly from both files while preserving user content.
	var out bytes.Buffer
	sink := newSinkWriters(&out, &out)
	if err := applyTmuxShim(sink, bufio.NewReader(strings.NewReader("")), home, "", "/opt/homebrew/bin/rk", true, consent{yes: true}); err != nil {
		t.Fatalf("uninstall err = %v", err)
	}
	if got := readFileOrEmpty(t, dotProfile); got != "# ubuntu profile\n" {
		t.Errorf(".profile after uninstall = %q", got)
	}
	if got := readFileOrEmpty(t, bashLogin); got != "# bash login\n" {
		t.Errorf(".bash_login after uninstall = %q", got)
	}
}

func TestTmuxShimUbuntuBashNonInteractiveLoginAndNoDuplicatePath(t *testing.T) {
	bashBin, err := exec.LookPath("bash")
	if err != nil {
		t.Skip("bash not on PATH")
	}
	home := t.TempDir()
	// Stock Ubuntu/Debian ~/.bashrc returns early for non-interactive shells,
	// so blocks appended to ~/.bashrc never execute in `bash -lc`.
	bashrc := "# If not running interactively, don't do anything\ncase $- in\n    *i*) ;;\n      *) return;;\nesac\n"
	dotProfile := "if [ -n \"$BASH_VERSION\" ] && [ -f \"$HOME/.bashrc\" ]; then . \"$HOME/.bashrc\"; fi\n"
	if err := os.WriteFile(filepath.Join(home, ".bashrc"), []byte(bashrc), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, ".profile"), []byte(dotProfile), 0o644); err != nil {
		t.Fatal(err)
	}
	installShim(t, home, "/opt/homebrew/bin/rk")

	wantShims := rkShimsDir(home)

	// 1. Non-interactive login bash (`bash -lc`): .bashrc returns early, .profile
	//    still places rk/shims first on PATH and sets BROWSER=rk-browser.
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, bashBin, "-lc", `printf '%s\n%s\n' "$PATH" "$BROWSER"`)
	cmd.Env = []string{"HOME=" + home, "PATH=/usr/bin:/bin"}
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("bash -lc failed: %v\n%s", err, out)
	}
	lines := strings.Split(strings.TrimSpace(string(out)), "\n")
	if len(lines) != 2 {
		t.Fatalf("bash -lc output = %q, want 2 lines", out)
	}
	if !strings.HasPrefix(lines[0], wantShims+":") {
		t.Errorf("bash -lc PATH = %q, want prefix %q", lines[0], wantShims+":")
	}
	if lines[1] != browserShimName {
		t.Errorf("bash -lc BROWSER = %q, want %q", lines[1], browserShimName)
	}

	// 2. Sourcing both .profile and .bashrc (interactive login) must not duplicate
	//    rk/shims on PATH because tmuxGuardPathBlock is front-idempotent.
	ctx2, cancel2 := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel2()
	cmd2 := exec.CommandContext(ctx2, bashBin, "-c", `. "$HOME/.profile" && . "$HOME/.bashrc" && printf '%s\n' "$PATH"`)
	cmd2.Env = []string{"HOME=" + home, "PATH=/usr/bin:/bin"}
	out2, err := cmd2.CombinedOutput()
	if err != nil {
		t.Fatalf("bash double-source failed: %v\n%s", err, out2)
	}
	gotPath := strings.TrimSpace(string(out2))
	if count := strings.Count(":"+gotPath+":", ":"+wantShims+":"); count != 1 {
		t.Errorf("double-sourced PATH contains rk/shims %d times (want 1): %q", count, gotPath)
	}
}

func TestTmuxShimIdempotentReinstall(t *testing.T) {
	home := t.TempDir()
	installShim(t, home, "/opt/homebrew/bin/rk")
	files := []string{tmuxShimPath(home), filepath.Join(home, ".zshenv"), filepath.Join(home, ".bashrc")}
	first := make([]string, len(files))
	for i, f := range files {
		first[i] = readFileOrEmpty(t, f)
	}

	// Second run must be a no-op: byte-identical files, "nothing to do" notes,
	// and no prompt (consent{} would refuse if a write were pending).
	var out bytes.Buffer
	sink := newSinkWriters(&out, &out)
	if err := applyTmuxShim(sink, bufio.NewReader(strings.NewReader("")), home, "", "/opt/homebrew/bin/rk", false, consent{}); err != nil {
		t.Fatalf("idempotent re-run must not need consent, got: %v", err)
	}
	if !strings.Contains(out.String(), "nothing to do") {
		t.Errorf("re-run should report nothing to do, got: %q", out.String())
	}
	for i, f := range files {
		if got := readFileOrEmpty(t, f); got != first[i] {
			t.Errorf("%s changed on idempotent re-run:\nfirst:  %q\nsecond: %q", f, first[i], got)
		}
	}
}

// TestTmuxShimReinstallRepairsLostExecBit pins the cycle-2 should-fix: an
// rk-owned shim whose exec bit was stripped (a stray chmod 0644) is content-
// current, but the old content-only comparison reported "nothing to do" while
// the PATH block kept fronting a non-executable shim — every tmux call died
// "Permission denied". A re-install must repair the bit (chmod 0755) on the
// already-current path, without a consent prompt (it is rk's own artifact) and
// without touching the content.
func TestTmuxShimReinstallRepairsLostExecBit(t *testing.T) {
	home := t.TempDir()
	installShim(t, home, "/opt/homebrew/bin/rk")
	shimPath := tmuxShimPath(home)
	content := readFileOrEmpty(t, shimPath)
	if err := os.Chmod(shimPath, 0o644); err != nil {
		t.Fatal(err)
	}

	// consent{} is non-TTY with no flags: it would refuse if a write prompt
	// were pending, so passing proves the repair needs no consent.
	var out bytes.Buffer
	sink := newSinkWriters(&out, &out)
	if err := applyTmuxShim(sink, bufio.NewReader(strings.NewReader("")), home, "", "/opt/homebrew/bin/rk", false, consent{}); err != nil {
		t.Fatalf("re-install over a chmod-0644 shim must not error, got: %v", err)
	}
	info, err := os.Stat(shimPath)
	if err != nil {
		t.Fatalf("stat shim: %v", err)
	}
	if info.Mode().Perm() != 0o755 {
		t.Errorf("exec bit not repaired: mode = %v, want 0755", info.Mode().Perm())
	}
	if got := readFileOrEmpty(t, shimPath); got != content {
		t.Errorf("repair must not touch the shim content:\nbefore: %q\nafter:  %q", content, got)
	}
	if !strings.Contains(out.String(), "exec bit") {
		t.Errorf("expected an exec-bit repair note, got: %q", out.String())
	}

	// Dry run over the same broken state previews the repair without chmodding.
	if err := os.Chmod(shimPath, 0o644); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	if err := applyTmuxShim(sink, bufio.NewReader(strings.NewReader("")), home, "", "/opt/homebrew/bin/rk", false, consent{dryRun: true}); err != nil {
		t.Fatalf("dry run over a chmod-0644 shim must not error, got: %v", err)
	}
	info, err = os.Stat(shimPath)
	if err != nil {
		t.Fatalf("stat shim: %v", err)
	}
	if info.Mode().Perm() != 0o644 {
		t.Errorf("dry run must not chmod: mode = %v, want 0644", info.Mode().Perm())
	}
	if !strings.Contains(out.String(), "would chmod") {
		t.Errorf("dry run should preview the chmod, got: %q", out.String())
	}
}

func TestTmuxShimReplacesEditedBlockInPlace(t *testing.T) {
	home := t.TempDir()
	installShim(t, home, "/opt/homebrew/bin/rk")

	// Corrupt the block body and surround it with user content.
	zshenv := filepath.Join(home, ".zshenv")
	content := "export EDITOR=vim\n" + tmuxGuardBlockBegin + "\n# hand-edited\n" + tmuxGuardBlockEnd + "\n" + "alias ll='ls -l'\n"
	if err := os.WriteFile(zshenv, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}

	installShim(t, home, "/opt/homebrew/bin/rk")
	got := readFileOrEmpty(t, zshenv)
	if strings.Contains(got, "# hand-edited") {
		t.Errorf("edited block body must be replaced, got: %q", got)
	}
	if !strings.Contains(got, "export EDITOR=vim") || !strings.Contains(got, "alias ll='ls -l'") {
		t.Errorf("user content around the block must survive, got: %q", got)
	}
	if n := strings.Count(got, tmuxGuardBlockBegin); n != 1 {
		t.Errorf("block must appear exactly once, got %d in %q", n, got)
	}
}

func TestTmuxShimMarkerlessFileUntouched(t *testing.T) {
	home := t.TempDir()
	shimPath := tmuxShimPath(home)
	if err := os.MkdirAll(filepath.Dir(shimPath), 0o755); err != nil {
		t.Fatal(err)
	}
	userShim := "#!/bin/sh\n# my own wrapper\nexec /usr/bin/tmux \"$@\"\n"
	if err := os.WriteFile(shimPath, []byte(userShim), 0o755); err != nil {
		t.Fatal(err)
	}

	var out bytes.Buffer
	sink := newSinkWriters(&out, &out)
	// Install: marker-less shim must be left untouched (no consent needed for a skip).
	if err := applyTmuxShim(sink, bufio.NewReader(strings.NewReader("")), home, "", "/opt/homebrew/bin/rk", false, consent{yes: true}); err != nil {
		t.Fatalf("install over marker-less shim error: %v", err)
	}
	if got := readFileOrEmpty(t, shimPath); got != userShim {
		t.Errorf("marker-less shim was overwritten: %q", got)
	}
	if !strings.Contains(out.String(), "leaving it untouched") {
		t.Errorf("expected a skip note, got: %q", out.String())
	}
	// must-fix #3: the PATH block must not be wired in front of a foreign file.
	for _, name := range []string{".zshenv", ".bashrc"} {
		if _, statErr := os.Stat(filepath.Join(home, name)); !os.IsNotExist(statErr) {
			t.Errorf("PATH block must not be installed over a foreign shim; %s exists (stat err = %v)", name, statErr)
		}
	}

	// Uninstall: marker-less shim must survive too.
	out.Reset()
	if err := applyTmuxShim(sink, bufio.NewReader(strings.NewReader("")), home, "", "", true, consent{yes: true}); err != nil {
		t.Fatalf("uninstall over marker-less shim error: %v", err)
	}
	if got := readFileOrEmpty(t, shimPath); got != userShim {
		t.Errorf("marker-less shim was removed/overwritten on uninstall: %q", got)
	}
}

func TestTmuxShimUninstallRemovesExactly(t *testing.T) {
	home := t.TempDir()
	// Pre-existing user content in a startup file.
	zshenv := filepath.Join(home, ".zshenv")
	if err := os.WriteFile(zshenv, []byte("export EDITOR=vim\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	installShim(t, home, "/opt/homebrew/bin/rk")

	var out bytes.Buffer
	sink := newSinkWriters(&out, &out)
	if err := applyTmuxShim(sink, bufio.NewReader(strings.NewReader("")), home, "", "", true, consent{yes: true}); err != nil {
		t.Fatalf("applyTmuxShim uninstall error: %v", err)
	}

	if _, err := os.Stat(tmuxShimPath(home)); !os.IsNotExist(err) {
		t.Errorf("shim file must be removed; stat err = %v", err)
	}
	got := readFileOrEmpty(t, zshenv)
	if got != "export EDITOR=vim\n" {
		t.Errorf(".zshenv must be restored to its pre-install content, got: %q", got)
	}
	for _, name := range []string{".zshenv", ".bashrc"} {
		content := readFileOrEmpty(t, filepath.Join(home, name))
		if strings.Contains(content, tmuxGuardBlockBegin) || strings.Contains(content, "rk/shims") {
			t.Errorf("%s still carries the PATH block after uninstall: %q", name, content)
		}
	}

	// Re-uninstall on a clean home is silent for the absent shim and writes nothing.
	out.Reset()
	if err := applyTmuxShim(sink, bufio.NewReader(strings.NewReader("")), home, "", "", true, consent{}); err != nil {
		t.Fatalf("re-uninstall must be a no-op, got: %v", err)
	}
}

func TestTmuxShimDryRunWritesNothing(t *testing.T) {
	home := t.TempDir()
	var out bytes.Buffer
	sink := newSinkWriters(&out, &out)
	if err := applyTmuxShim(sink, bufio.NewReader(strings.NewReader("")), home, "", "/opt/homebrew/bin/rk", false, consent{dryRun: true}); err != nil {
		t.Fatalf("applyTmuxShim dry-run error: %v", err)
	}
	if _, err := os.Stat(tmuxShimPath(home)); !os.IsNotExist(err) {
		t.Errorf("dry run must not write the shim; stat err = %v", err)
	}
	for _, name := range []string{".zshenv", ".bashrc"} {
		if _, err := os.Stat(filepath.Join(home, name)); !os.IsNotExist(err) {
			t.Errorf("dry run must not create %s; stat err = %v", name, err)
		}
	}
	if !strings.Contains(out.String(), "dry run") {
		t.Errorf("dry run should say so, got: %q", out.String())
	}
}

func TestTmuxShimNonTTYRefusal(t *testing.T) {
	home := t.TempDir()
	var out bytes.Buffer
	sink := newSinkWriters(&out, &out)
	// consent{} → no flags, non-TTY: the pending shim write must refuse.
	err := applyTmuxShim(sink, bufio.NewReader(strings.NewReader("")), home, "", "/opt/homebrew/bin/rk", false, consent{})
	if err == nil {
		t.Fatal("non-TTY no-flag install must refuse with an error")
	}
	if !strings.Contains(err.Error(), "--yes") {
		t.Errorf("refusal error must name --yes, got: %v", err)
	}
	if _, statErr := os.Stat(tmuxShimPath(home)); !os.IsNotExist(statErr) {
		t.Errorf("refusal must not create the shim; stat err = %v", statErr)
	}
}

// TestTmuxShimZDOTDIRHonored pins the cycle-3 should-fix: when $ZDOTDIR is
// set, zsh reads $ZDOTDIR/.zshenv and NEVER ~/.zshenv — writing the home copy
// would report success while the zsh half of the install stays inert. The
// block must land in (and be stripped from) $ZDOTDIR/.zshenv; bash files stay
// home-anchored (ZDOTDIR is a zsh-only concept).
func TestTmuxShimZDOTDIRHonored(t *testing.T) {
	home := t.TempDir()
	zdot := t.TempDir()
	var out bytes.Buffer
	sink := newSinkWriters(&out, &out)
	if err := applyTmuxShim(sink, bufio.NewReader(strings.NewReader("")), home, zdot, "/opt/homebrew/bin/rk", false, consent{yes: true}); err != nil {
		t.Fatalf("applyTmuxShim install error: %v", err)
	}

	if got := readFileOrEmpty(t, filepath.Join(zdot, ".zshenv")); !strings.Contains(got, tmuxGuardBlockBegin) {
		t.Errorf("$ZDOTDIR/.zshenv must carry the PATH block, got: %q", got)
	}
	if _, err := os.Stat(filepath.Join(home, ".zshenv")); !os.IsNotExist(err) {
		t.Errorf("~/.zshenv must not be created when ZDOTDIR is set; stat err = %v", err)
	}
	if got := readFileOrEmpty(t, filepath.Join(home, ".bashrc")); !strings.Contains(got, tmuxGuardBlockBegin) {
		t.Errorf("~/.bashrc must still carry the PATH block, got: %q", got)
	}

	// Uninstall locates .zshenv through the same seam — symmetric removal.
	if err := applyTmuxShim(sink, bufio.NewReader(strings.NewReader("")), home, zdot, "", true, consent{yes: true}); err != nil {
		t.Fatalf("applyTmuxShim uninstall error: %v", err)
	}
	if got := readFileOrEmpty(t, filepath.Join(zdot, ".zshenv")); strings.Contains(got, tmuxGuardBlockBegin) {
		t.Errorf("$ZDOTDIR/.zshenv must have the block stripped on uninstall, got: %q", got)
	}
}

// TestTmuxShimZDOTDIRCreatedWhenMissing pins the PR-review should-fix: a
// $ZDOTDIR that names a not-yet-created directory (a common dotfiles setup)
// must not ENOENT-abort the install — the directory is created and the PATH
// block written, and the other startup files are still processed.
func TestTmuxShimZDOTDIRCreatedWhenMissing(t *testing.T) {
	home := t.TempDir()
	zdot := filepath.Join(t.TempDir(), "config", "zsh") // never created
	var out bytes.Buffer
	sink := newSinkWriters(&out, &out)
	if err := applyTmuxShim(sink, bufio.NewReader(strings.NewReader("")), home, zdot, "/opt/homebrew/bin/rk", false, consent{yes: true}); err != nil {
		t.Fatalf("a missing $ZDOTDIR must not abort the install, got: %v", err)
	}
	if got := readFileOrEmpty(t, filepath.Join(zdot, ".zshenv")); !strings.Contains(got, tmuxGuardBlockBegin) {
		t.Errorf("$ZDOTDIR/.zshenv must carry the PATH block after the dir is created, got: %q", got)
	}
	if got := readFileOrEmpty(t, filepath.Join(home, ".bashrc")); !strings.Contains(got, tmuxGuardBlockBegin) {
		t.Errorf("~/.bashrc must still carry the PATH block, got: %q", got)
	}
}

// TestTmuxShimUnreadableStartupFileContinues pins half of the cycle-3
// read-error should-fix: a startup file that cannot be READ (here: a
// directory occupying ~/.zshenv) is skipped with a note exactly like a
// malformed marker block — it must not abort the run, or ~/.bashrc would
// never be processed.
func TestTmuxShimUnreadableStartupFileContinues(t *testing.T) {
	home := t.TempDir()
	if err := os.Mkdir(filepath.Join(home, ".zshenv"), 0o755); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	sink := newSinkWriters(&out, &out)
	if err := applyTmuxShim(sink, bufio.NewReader(strings.NewReader("")), home, "", "/opt/homebrew/bin/rk", false, consent{yes: true}); err != nil {
		t.Fatalf("a read-failing startup file must not abort the install, got: %v", err)
	}
	if !strings.Contains(out.String(), "cannot read") {
		t.Errorf("expected a cannot-read skip note, got: %q", out.String())
	}
	if got := readFileOrEmpty(t, filepath.Join(home, ".bashrc")); !strings.Contains(got, tmuxGuardBlockBegin) {
		t.Errorf(".bashrc must still be processed after the .zshenv skip, got: %q", got)
	}
}

// TestTmuxShimUninstallUnreadableShimContinues pins the other half: a shim
// path that cannot be read (here: a directory) must not hard-fail --uninstall
// — the PATH blocks must still be stripped, or PATH would keep fronting every
// tmux invocation with a file rk cannot vouch for.
func TestTmuxShimUninstallLeavesForeignDirectory(t *testing.T) {
	home := t.TempDir()
	installShim(t, home, "/opt/homebrew/bin/rk")
	shim := tmuxShimPath(home)
	if err := os.Remove(shim); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(shim, 0o755); err != nil {
		t.Fatal(err)
	}

	var out bytes.Buffer
	sink := newSinkWriters(&out, &out)
	if err := applyTmuxShim(sink, bufio.NewReader(strings.NewReader("")), home, "", "", true, consent{yes: true}); err != nil {
		t.Fatalf("an unreadable shim path must not abort --uninstall, got: %v", err)
	}
	if !strings.Contains(out.String(), "ownership header") {
		t.Errorf("expected an ownership skip note, got: %q", out.String())
	}
	if _, err := os.Stat(shim); err != nil {
		t.Errorf("the unreadable occupant must be left in place; stat err = %v", err)
	}
	for _, name := range []string{".zshenv", ".bashrc"} {
		content := readFileOrEmpty(t, filepath.Join(home, name))
		if strings.Contains(content, tmuxGuardBlockBegin) {
			t.Errorf("%s must have the PATH block stripped despite the shim skip: %q", name, content)
		}
	}
}

func TestRemoveMarkerBlockEdgeCases(t *testing.T) {
	block := tmuxGuardBlockBegin + "\nexport PATH=x\n" + tmuxGuardBlockEnd + "\n"
	cases := []struct {
		name    string
		content string
		want    string
	}{
		{"no block", "foo\n", "foo\n"},
		{"block only", block, ""},
		{"block at end", "foo\n" + block, "foo\n"},
		{"block in middle", "foo\n" + block + "bar\n", "foo\nbar\n"},
		{"empty content", "", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := removeMarkerBlock(tc.content, tmuxGuardBlockBegin, tmuxGuardBlockEnd)
			if err != nil {
				t.Fatalf("removeMarkerBlock(%q) error: %v", tc.content, err)
			}
			if got != tc.want {
				t.Errorf("removeMarkerBlock(%q) = %q, want %q", tc.content, got, tc.want)
			}
		})
	}
}

// TestMarkerBlockUnterminatedIsError pins must-fix #2 (rework cycle 1) and the
// duplicated-begin must-fix (rework cycle 2): a malformed marker region — a
// begin with no end marker, or a SECOND begin before the end — makes the
// region's extent unknowable, so both helpers must error instead of claiming
// (and destroying) user lines. The unterminated shape used to delete every
// user line after the begin marker; the duplicated-begin shape used to delete
// every user line between the two begins.
func TestMarkerBlockUnterminatedIsError(t *testing.T) {
	cases := []struct {
		name    string
		content string
	}{
		{
			name:    "unterminated (begin without end)",
			content: "keep-a\n" + tmuxGuardBlockBegin + "\nexport PATH=x\nkeep-b\nkeep-c\n",
		},
		{
			name: "duplicated begin before end",
			content: "user-top\n" + tmuxGuardBlockBegin + "\nMY-IMPORTANT-EXPORT\n" +
				tmuxGuardBlockBegin + "\nexport PATH=x\n" + tmuxGuardBlockEnd + "\nuser-bottom\n",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := removeMarkerBlock(tc.content, tmuxGuardBlockBegin, tmuxGuardBlockEnd); err == nil {
				t.Error("removeMarkerBlock must error on a malformed block")
			}
			if _, err := upsertMarkerBlock(tc.content, tmuxGuardBlockBegin, tmuxGuardBlockEnd, tmuxGuardPathBlock); err == nil {
				t.Error("upsertMarkerBlock must error on a malformed block")
			}
		})
	}
}

// TestTmuxShimDuplicateBeginRefused pins the cycle-2 must-fix end-to-end: a
// startup file carrying a stray SECOND begin marker above the real block (a
// botched hand-edit / copy-paste) is left byte-identical on both install and
// uninstall — the user line between the two begins (MY-IMPORTANT-EXPORT) must
// survive — with a skip note, while the other startup files still proceed.
func TestTmuxShimDuplicateBeginRefused(t *testing.T) {
	home := t.TempDir()
	zshenv := filepath.Join(home, ".zshenv")
	corrupt := "user-top\n" + tmuxGuardBlockBegin + "\nMY-IMPORTANT-EXPORT\n" +
		tmuxGuardBlockBegin + "\nexport PATH=\"$HOME/.local/share/rk/shims:$PATH\"\n" +
		tmuxGuardBlockEnd + "\nuser-bottom\n"
	if err := os.WriteFile(zshenv, []byte(corrupt), 0o644); err != nil {
		t.Fatal(err)
	}

	var out bytes.Buffer
	sink := newSinkWriters(&out, &out)
	if err := applyTmuxShim(sink, bufio.NewReader(strings.NewReader("")), home, "", "/opt/homebrew/bin/rk", false, consent{yes: true}); err != nil {
		t.Fatalf("install with a duplicated-begin block must not error, got: %v", err)
	}
	if got := readFileOrEmpty(t, zshenv); got != corrupt {
		t.Errorf("duplicated-begin .zshenv must be left byte-identical (MY-IMPORTANT-EXPORT must survive), got: %q", got)
	}
	if !strings.Contains(out.String(), "begins again") {
		t.Errorf("expected a duplicated-begin skip note, got: %q", out.String())
	}
	// The healthy .bashrc still received the block.
	if !strings.Contains(readFileOrEmpty(t, filepath.Join(home, ".bashrc")), tmuxGuardBlockBegin) {
		t.Error(".bashrc must still be processed after the malformed .zshenv is skipped")
	}

	// Uninstall refuses the malformed file the same way.
	out.Reset()
	if err := applyTmuxShim(sink, bufio.NewReader(strings.NewReader("")), home, "", "", true, consent{yes: true}); err != nil {
		t.Fatalf("uninstall with a duplicated-begin block must not error, got: %v", err)
	}
	if got := readFileOrEmpty(t, zshenv); got != corrupt {
		t.Errorf("duplicated-begin .zshenv must survive uninstall byte-identical, got: %q", got)
	}
}

// TestUpsertMarkerBlockReplacesInPosition pins should-fix #1's first half: a
// re-install over a file whose block sits BEFORE later user lines keeps the
// block in position — moving it to EOF would hop it past a user's later PATH
// edits and silently change PATH precedence.
func TestUpsertMarkerBlockReplacesInPosition(t *testing.T) {
	content := "top\n" + tmuxGuardBlockBegin + "\n# stale body\n" + tmuxGuardBlockEnd + "\nexport PATH=\"/user/bin:$PATH\"\n"
	got, err := upsertMarkerBlock(content, tmuxGuardBlockBegin, tmuxGuardBlockEnd, tmuxGuardPathBlock)
	if err != nil {
		t.Fatalf("upsertMarkerBlock error: %v", err)
	}
	want := "top\n" + tmuxGuardPathBlock + "export PATH=\"/user/bin:$PATH\"\n"
	if got != want {
		t.Errorf("block not replaced in position:\ngot:  %q\nwant: %q", got, want)
	}
	// And re-running on the result is byte-idempotent.
	again, err := upsertMarkerBlock(got, tmuxGuardBlockBegin, tmuxGuardBlockEnd, tmuxGuardPathBlock)
	if err != nil {
		t.Fatalf("idempotent re-upsert error: %v", err)
	}
	if again != got {
		t.Errorf("re-upsert not byte-idempotent:\nfirst:  %q\nsecond: %q", got, again)
	}
}

// TestMarkerBlockRoundTripByteExact pins should-fix #1's second half: install
// followed by uninstall restores the original bytes exactly — including a file
// that lacked a trailing newline (the old append-at-EOF added one that the
// removal could never take back).
func TestMarkerBlockRoundTripByteExact(t *testing.T) {
	for _, original := range []string{
		"",
		"export EDITOR=vim\n",
		"export EDITOR=vim",       // no trailing newline
		"a\n\nb\n",                // interior blank line, trailing newline
		"# only a comment, no NL", // no trailing newline
	} {
		installed, err := upsertMarkerBlock(original, tmuxGuardBlockBegin, tmuxGuardBlockEnd, tmuxGuardPathBlock)
		if err != nil {
			t.Fatalf("upsertMarkerBlock(%q) error: %v", original, err)
		}
		restored, err := removeMarkerBlock(installed, tmuxGuardBlockBegin, tmuxGuardBlockEnd)
		if err != nil {
			t.Fatalf("removeMarkerBlock(%q) error: %v", installed, err)
		}
		if restored != original {
			t.Errorf("round trip not byte-exact:\noriginal: %q\ninstalled: %q\nrestored: %q", original, installed, restored)
		}
	}
}

// TestTmuxShimUnterminatedBlockRefused pins must-fix #2 end-to-end: a startup
// file whose PATH block lost its end marker is left byte-identical on both
// install and uninstall, with a skip note, and the run does not error (the
// other startup files still proceed).
func TestTmuxShimUnterminatedBlockRefused(t *testing.T) {
	home := t.TempDir()
	zshenv := filepath.Join(home, ".zshenv")
	corrupt := tmuxGuardBlockBegin + "\nexport PATH=\"$HOME/.local/share/rk/shims:$PATH\"\nexport EDITOR=vim\nalias ll='ls -l'\n"
	if err := os.WriteFile(zshenv, []byte(corrupt), 0o644); err != nil {
		t.Fatal(err)
	}

	var out bytes.Buffer
	sink := newSinkWriters(&out, &out)
	if err := applyTmuxShim(sink, bufio.NewReader(strings.NewReader("")), home, "", "/opt/homebrew/bin/rk", false, consent{yes: true}); err != nil {
		t.Fatalf("install with a malformed block must not error, got: %v", err)
	}
	if got := readFileOrEmpty(t, zshenv); got != corrupt {
		t.Errorf("malformed .zshenv must be left byte-identical, got: %q", got)
	}
	if !strings.Contains(out.String(), "no end marker") {
		t.Errorf("expected a malformed-block skip note, got: %q", out.String())
	}
	// The healthy .bashrc still received the block.
	if !strings.Contains(readFileOrEmpty(t, filepath.Join(home, ".bashrc")), tmuxGuardBlockBegin) {
		t.Error(".bashrc must still be processed after the malformed .zshenv is skipped")
	}

	// Uninstall refuses the malformed file the same way.
	out.Reset()
	if err := applyTmuxShim(sink, bufio.NewReader(strings.NewReader("")), home, "", "", true, consent{yes: true}); err != nil {
		t.Fatalf("uninstall with a malformed block must not error, got: %v", err)
	}
	if got := readFileOrEmpty(t, zshenv); got != corrupt {
		t.Errorf("malformed .zshenv must survive uninstall byte-identical, got: %q", got)
	}
}

// TestTmuxShimZeroByteMarkerlessProtected pins must-fix #5: a zero-byte
// marker-less user file at the shim path is an EXISTING user file — install
// must not overwrite it (and must not wire PATH in front of it), and uninstall
// must not remove it.
func TestTmuxShimZeroByteMarkerlessProtected(t *testing.T) {
	home := t.TempDir()
	shimPath := tmuxShimPath(home)
	if err := os.MkdirAll(filepath.Dir(shimPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(shimPath, nil, 0o644); err != nil {
		t.Fatal(err)
	}

	var out bytes.Buffer
	sink := newSinkWriters(&out, &out)
	if err := applyTmuxShim(sink, bufio.NewReader(strings.NewReader("")), home, "", "/opt/homebrew/bin/rk", false, consent{yes: true}); err != nil {
		t.Fatalf("install over zero-byte file error: %v", err)
	}
	info, err := os.Stat(shimPath)
	if err != nil {
		t.Fatalf("stat shim path: %v", err)
	}
	if info.Size() != 0 {
		t.Errorf("zero-byte marker-less file was overwritten (size %d): %q", info.Size(), readFileOrEmpty(t, shimPath))
	}
	if !strings.Contains(out.String(), "leaving it untouched") {
		t.Errorf("expected a marker-less skip note, got: %q", out.String())
	}
	// PATH block must not be wired in front of a foreign file.
	for _, name := range []string{".zshenv", ".bashrc"} {
		if _, err := os.Stat(filepath.Join(home, name)); !os.IsNotExist(err) {
			t.Errorf("PATH block must not be installed when the shim is foreign; %s exists (stat err = %v)", name, err)
		}
	}

	// Uninstall leaves it alone too.
	if err := applyTmuxShim(sink, bufio.NewReader(strings.NewReader("")), home, "", "", true, consent{yes: true}); err != nil {
		t.Fatalf("uninstall over zero-byte file error: %v", err)
	}
	if _, err := os.Stat(shimPath); err != nil {
		t.Errorf("zero-byte marker-less file must survive uninstall; stat err = %v", err)
	}
}

// TestTmuxShimDeclinedWriteSkipsPathBlock pins must-fix #3: when the user
// declines the shim write at the interactive prompt, the PATH block must not
// be installed — PATH would otherwise point at a shims dir with no shim in it.
func TestTmuxShimDeclinedWriteSkipsPathBlock(t *testing.T) {
	home := t.TempDir()
	var out bytes.Buffer
	sink := newSinkWriters(&out, &out)
	// Interactive session ("n" to the shim prompt). stdinIsTTY simulates a TTY.
	err := applyTmuxShim(sink, bufio.NewReader(strings.NewReader("n\n")), home, "", "/opt/homebrew/bin/rk", false, consent{stdinIsTTY: true})
	if err != nil {
		t.Fatalf("declined install error: %v", err)
	}
	if _, statErr := os.Stat(tmuxShimPath(home)); !os.IsNotExist(statErr) {
		t.Errorf("declined shim must not be written; stat err = %v", statErr)
	}
	for _, name := range []string{".zshenv", ".bashrc"} {
		if _, statErr := os.Stat(filepath.Join(home, name)); !os.IsNotExist(statErr) {
			t.Errorf("PATH block must not be installed after a declined shim; %s exists (stat err = %v)", name, statErr)
		}
	}
	if !strings.Contains(out.String(), "skipping the PATH block") {
		t.Errorf("expected a PATH-block skip note, got: %q", out.String())
	}
}

// --- consent summaries (260812-7a58) ---------------------------------------------
//
// On the interactive and --yes paths every pending write renders a SEMANTIC
// summary — the full current+proposed bodies are --dry-run-only preview data.
// These tests pin both halves: the summaries carry the honest content (entry
// list, counts, the owned PATH block) and never dump full bodies or echo user
// file content; --dry-run still renders the full renderArtifactDiff blocks.

func TestTmuxShimConsentSummaries(t *testing.T) {
	home := t.TempDir()
	// Seed user content in a startup file — the summary must never echo it.
	if err := os.WriteFile(filepath.Join(home, ".zshenv"), []byte("# my private zshenv line\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	var out bytes.Buffer
	sink := newSinkWriters(&out, &out)
	// Interactive: y to the shims, y to each startup file (.zshenv, .bashrc).
	if err := applyTmuxShim(sink, bufio.NewReader(strings.NewReader(strings.Repeat("y\n", 5))), home, "", "/opt/homebrew/bin/rk", false, consent{stdinIsTTY: true}); err != nil {
		t.Fatalf("install error: %v", err)
	}
	got := out.String()

	// Shim: one summary line with the path and a line count — never the script.
	if !strings.Contains(got, "will install the tmux shim at "+tmuxShimPath(home)+" (rk-owned script,") {
		t.Errorf("shim summary line missing, got: %q", got)
	}
	if strings.Contains(got, tmuxShimMarker) {
		t.Errorf("shim script body leaked into consent output, got: %q", got)
	}

	// PATH block: the owned block + placement — never the user's content.
	if !strings.Contains(got, "(appended at end):") {
		t.Errorf("PATH-block placement wording missing, got: %q", got)
	}
	if !strings.Contains(got, `export PATH="$HOME/.local/share/hexokit/shims:$PATH"`) {
		t.Errorf("PATH-block excerpt missing the export line, got: %q", got)
	}
	if strings.Contains(got, "# my private zshenv line") {
		t.Errorf("user startup-file content echoed back in consent output, got: %q", got)
	}
	if strings.Contains(got, "--- current") {
		t.Errorf("interactive consent must not render full-body diffs, got: %q", got)
	}
}

func TestTmuxShimUpdateSummaryLine(t *testing.T) {
	home := t.TempDir()
	installShim(t, home, "/opt/homebrew/bin/rk")

	// Same home, different rk path → rk-owned shim content changes → update line.
	var out bytes.Buffer
	sink := newSinkWriters(&out, &out)
	if err := applyTmuxShim(sink, bufio.NewReader(strings.NewReader("y\n")), home, "", "/usr/local/bin/rk", false, consent{stdinIsTTY: true}); err != nil {
		t.Fatalf("re-install error: %v", err)
	}
	if !strings.Contains(out.String(), "will update the rk-owned tmux shim at "+tmuxShimPath(home)) {
		t.Errorf("rk-owned update summary line missing, got: %q", out.String())
	}
	if strings.Contains(out.String(), "+++ proposed") {
		t.Errorf("update consent must not dump the script diff, got: %q", out.String())
	}
}

// TestTmuxShimOldGenerationRollsOver pins the generation rollover: a
// marker-owned shim still exec'ing the pre-move `tmux-guard` form is a content
// change under the existing consent flow — replace-in-place, marker intact,
// mode 0755, no migration and no new file. The permanent `tmux-guard` root
// alias keeps untouched installs working; only a re-run rewrites them.
func TestTmuxShimOldGenerationRollsOver(t *testing.T) {
	home := t.TempDir()
	const rkPath = "/opt/homebrew/bin/rk"
	oldForm := strings.Replace(tmuxShimScript(rkPath),
		`exec "`+rkPath+`" mux guard "$@"`,
		`exec "`+rkPath+`" tmux-guard "$@"`, 1)
	if !strings.Contains(oldForm, tmuxShimMarker) || !strings.Contains(oldForm, `" tmux-guard "$@"`) {
		t.Fatal("old-generation fixture is malformed")
	}
	writeStub(t, rkShimsDir(home), "tmux", oldForm, 0o755)

	var out bytes.Buffer
	sink := newSinkWriters(&out, &out)
	if err := applyTmuxShim(sink, bufio.NewReader(strings.NewReader("y\n")), home, "", rkPath, false, consent{stdinIsTTY: true}); err != nil {
		t.Fatalf("re-install error: %v", err)
	}
	if !strings.Contains(out.String(), "will update the rk-owned tmux shim at "+tmuxShimPath(home)) {
		t.Errorf("an old-generation shim must register as a content change, got: %q", out.String())
	}

	shim := readFileOrEmpty(t, tmuxShimPath(home))
	if !strings.Contains(shim, `exec "`+rkPath+`" mux guard "$@"`) {
		t.Errorf("shim was not rolled to the new form: %q", shim)
	}
	if !strings.Contains(shim, tmuxShimMarker) {
		t.Errorf("the ownership marker must survive the rollover: %q", shim)
	}
	info, err := os.Stat(tmuxShimPath(home))
	if err != nil {
		t.Fatalf("stat shim: %v", err)
	}
	if info.Mode().Perm() != 0o755 {
		t.Errorf("shim mode = %v, want 0755", info.Mode().Perm())
	}
}

func TestTmuxShimPathBlockReplaceInPositionWording(t *testing.T) {
	home := t.TempDir()
	// Seed a well-formed but stale rk block (edited inner line) so upsert
	// replaces it in position.
	stale := "# user top\n" + tmuxGuardBlockBegin + "\nexport PATH=\"$HOME/old:$PATH\"\n" + tmuxGuardBlockEnd + "\n"
	if err := os.WriteFile(filepath.Join(home, ".zshenv"), []byte(stale), 0o644); err != nil {
		t.Fatal(err)
	}
	// Pre-install the shim so the run reaches the PATH blocks directly.
	installShim(t, home, "/opt/homebrew/bin/rk")

	// installShim used --yes, so the block is already replaced; re-seed the stale
	// block and run interactively to capture the wording.
	if err := os.WriteFile(filepath.Join(home, ".zshenv"), []byte(stale), 0o644); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	sink := newSinkWriters(&out, &out)
	if err := applyTmuxShim(sink, bufio.NewReader(strings.NewReader("y\n")), home, "", "/opt/homebrew/bin/rk", false, consent{stdinIsTTY: true}); err != nil {
		t.Fatalf("re-install error: %v", err)
	}
	if !strings.Contains(out.String(), "(replaced in position):") {
		t.Errorf("in-position replace wording missing, got: %q", out.String())
	}
	if strings.Contains(out.String(), "# user top") {
		t.Errorf("user content echoed back, got: %q", out.String())
	}
}

func TestTmuxShimUninstallSummaryLine(t *testing.T) {
	home := t.TempDir()
	if err := os.WriteFile(filepath.Join(home, ".bashrc"), []byte("# my bashrc\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	installShim(t, home, "/opt/homebrew/bin/rk")

	// Uninstall interactively: y to each shim removal, y per PATH block.
	var out bytes.Buffer
	sink := newSinkWriters(&out, &out)
	if err := applyTmuxShim(sink, bufio.NewReader(strings.NewReader(strings.Repeat("y\n", 5))), home, "", "", true, consent{stdinIsTTY: true}); err != nil {
		t.Fatalf("uninstall error: %v", err)
	}
	got := out.String()
	if !strings.Contains(got, "will remove the 4-line rk tmux guard PATH block from") {
		t.Errorf("PATH-block removal summary missing, got: %q", got)
	}
	if strings.Contains(got, "# my bashrc") {
		t.Errorf("user content echoed back on uninstall, got: %q", got)
	}
	if strings.Contains(got, "--- current") {
		t.Errorf("uninstall consent must not render full-body diffs, got: %q", got)
	}
}

func TestTmuxShimDryRunFullBodies(t *testing.T) {
	home := t.TempDir()
	var out bytes.Buffer
	sink := newSinkWriters(&out, &out)
	if err := applyTmuxShim(sink, bufio.NewReader(strings.NewReader("")), home, "", "/opt/homebrew/bin/rk", false, consent{dryRun: true}); err != nil {
		t.Fatalf("dry-run error: %v", err)
	}
	got := out.String()
	if !strings.Contains(got, "--- current") || !strings.Contains(got, "+++ proposed") {
		t.Errorf("--dry-run must keep the full-body diffs, got: %q", got)
	}
	// The shim script itself is the requested preview data on this path.
	if !strings.Contains(got, tmuxShimMarker) {
		t.Errorf("--dry-run shim preview should include the script body, got: %q", got)
	}
}

// --- gui display block (third managed artifact) --------------------------------

// installGuiDisplayBlock runs the launcher pointer step and then the gui
// display block pass into a temp home with non-interactive consent — the two
// steps runAgentSetup runs, in the same order (pointer first, block gated on
// its verdict). rkPath is passed as the pointer target UNCHANGED (runAgentSetup
// would EvalSymlinks it first; the fixture paths stand in for already-resolved
// targets, which also keeps the test hermetic on machines where a fixture path
// happens to exist).
func installGuiDisplayBlock(t *testing.T, home, rkPath string) {
	t.Helper()
	var out bytes.Buffer
	sink := newSinkWriters(&out, &out)
	state, err := installLauncherPointer(sink, bufio.NewReader(strings.NewReader("")), home, rkPath, consent{yes: true})
	if err != nil {
		t.Fatalf("installLauncherPointer error: %v", err)
	}
	if err := applyGuiDisplayBlocks(sink, bufio.NewReader(strings.NewReader("")), home, "", state, false, consent{yes: true}, hooksStepResult{gigEntriesGone: true}); err != nil {
		t.Fatalf("applyGuiDisplayBlocks install error: %v", err)
	}
}

func TestGuiDisplayBlockText(t *testing.T) {
	block := guiDisplayBlock
	if !strings.HasPrefix(block, guiDisplayBlockBegin+"\n") || !strings.HasSuffix(block, guiDisplayBlockEnd+"\n") {
		t.Errorf("block is not delimited by its markers: %q", block)
	}
	// The body is pinned byte-for-byte: docs/memory replicates it, and its
	// host-independence (no interpolated path — only $HOME, expanded by the
	// shell) is the whole point of the pointer split. The four guards are the
	// read-time-derivation contract: pane-scoped, never overriding a pre-set
	// DISPLAY, silent on a missing/dangling pointer, stderr discarded so an off
	// GUI is silent. The block embeds no display number or other GUI state.
	want := "# >>> rk gui display >>>\n" +
		`[ -n "$TMUX_PANE" ] && [ -z "${DISPLAY-}" ] && [ -x "$HOME/.local/share/hexokit/bin/hexokit" ] && eval "$("$HOME/.local/share/hexokit/bin/hexokit" gui env 2>/dev/null)"` + "\n" +
		"# <<< rk gui display <<<\n"
	if block != want {
		t.Errorf("block body drifted:\n got: %q\nwant: %q", block, want)
	}
	if strings.Contains(block, "DISPLAY=:") {
		t.Errorf("block embeds a display number — the value is derived at each shell start: %q", block)
	}
	// The shell literal and the Go-side pointer path must name the same file.
	if got := guiPointerPath("/h"); got != "/h/.local/share/hexokit/bin/hexokit" {
		t.Errorf("guiPointerPath = %q, want /h/.local/share/hexokit/bin/hexokit", got)
	}
}

func TestShllEnvDropInInstallMigrateAndUninstall(t *testing.T) {
	home := t.TempDir()
	shllDir := filepath.Join(home, ".local", "share", "shll")
	if err := os.MkdirAll(shllDir, 0o755); err != nil {
		t.Fatal(err)
	}
	shllEnv := "# Managed by shll — do not edit.\n" +
		`_shll_home="${SHLL_HOME:-${XDG_DATA_HOME:-$HOME/.local/share}/shll}"` + "\n" +
		`case ":$PATH:" in *":$_shll_home/bin:"*) ;; *) export PATH="$_shll_home/bin:$PATH" ;; esac` + "\n" +
		`[ -r "$_shll_home/env.d/hexokit.sh" ] && . "$_shll_home/env.d/hexokit.sh"` + "\n" +
		"unset _shll_home\n"
	if err := os.WriteFile(filepath.Join(shllDir, "env"), []byte(shllEnv), 0o644); err != nil {
		t.Fatal(err)
	}

	// Pre-existing .bashrc with legacy rk blocks; .zshenv does NOT exist.
	legacyBashrc := "# user bashrc\n" +
		tmuxGuardBlockBegin + "\nexport PATH=\"$HOME/.local/share/rk/shims:$PATH\"\nexport BROWSER=rk-browser\n" + tmuxGuardBlockEnd + "\n" +
		guiDisplayBlockBegin + "\n[ -n \"$TMUX_PANE\" ] && eval ok\n" + guiDisplayBlockEnd + "\n"
	bashrc := filepath.Join(home, ".bashrc")
	if err := os.WriteFile(bashrc, []byte(legacyBashrc), 0o644); err != nil {
		t.Fatal(err)
	}

	_, dropInPath, managed := shllEnvPaths(home)
	if !managed {
		t.Fatalf("expected shllEnvPaths to detect managed shll/env under %s", home)
	}

	var out bytes.Buffer
	sink := newSinkWriters(&out, &out)
	reader := bufio.NewReader(strings.NewReader(""))
	if err := applyShllEnvDropIn(sink, reader, dropInPath, true, true, false, consent{yes: true}); err != nil {
		t.Fatalf("applyShllEnvDropIn err = %v", err)
	}
	if err := stripLegacyStartupBlocks(sink, reader, home, "", consent{yes: true}); err != nil {
		t.Fatalf("stripLegacyStartupBlocks err = %v", err)
	}

	// Drop-in carries updated hexokit/shims, xk-browser, and hexokit/bin/hexokit.
	dropIn := readFileOrEmpty(t, dropInPath)
	for _, want := range []string{".local/share/hexokit/shims", "export BROWSER=xk-browser", ".local/share/hexokit/bin/hexokit", "|| true"} {
		if !strings.Contains(dropIn, want) {
			t.Errorf("env.d/hexokit.sh missing %q:\n%s", want, dropIn)
		}
	}
	// Legacy blocks stripped from .bashrc; .zshenv NOT created.
	if got := readFileOrEmpty(t, bashrc); got != "# user bashrc\n" {
		t.Errorf(".bashrc after legacy strip = %q, want %q", got, "# user bashrc\n")
	}
	if _, err := os.Stat(filepath.Join(home, ".zshenv")); !os.IsNotExist(err) {
		t.Errorf(".zshenv must not be created when shll/env manages startup; stat err = %v", err)
	}

	// Real bash sourcing shll/env gets hexokit/shims first on PATH, BROWSER=xk-browser, and exit 0.
	if bashBin, err := exec.LookPath("bash"); err == nil {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, bashBin, "-c", `. "$HOME/.local/share/shll/env" && printf '%s\n%s\n' "${PATH%%:*}" "$BROWSER"`)
		cmd.Env = []string{"HOME=" + home, "PATH=/usr/bin:/bin"}
		bOut, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("bash sourcing shll/env failed: %v\n%s", err, bOut)
		}
		lines := strings.Split(strings.TrimSpace(string(bOut)), "\n")
		if len(lines) != 2 || lines[0] != rkShimsDir(home) || lines[1] != browserShimName {
			t.Fatalf("bash shll/env output = %q, want [%q, %q]", lines, rkShimsDir(home), browserShimName)
		}
	}

	// Uninstall removes env.d/hexokit.sh cleanly.
	if err := applyShllEnvDropIn(sink, reader, dropInPath, false, false, true, consent{yes: true}); err != nil {
		t.Fatalf("uninstall applyShllEnvDropIn err = %v", err)
	}
	if _, err := os.Stat(dropInPath); !os.IsNotExist(err) {
		t.Errorf("env.d/hexokit.sh should be removed on uninstall; stat err = %v", err)
	}
}

func TestGuiDisplayBlockFreshInstall(t *testing.T) {
	home := t.TempDir()
	installGuiDisplayBlock(t, home, "/opt/homebrew/bin/rk")

	for _, name := range []string{".zshenv", ".bashrc"} {
		content := readFileOrEmpty(t, filepath.Join(home, name))
		if !strings.HasSuffix(content, guiDisplayBlock) {
			t.Errorf("%s does not end with the gui display block: %q", name, content)
		}
		if strings.Contains(content, "/opt/homebrew") {
			t.Errorf("%s embeds the host rk path — the block must be host-independent: %q", name, content)
		}
	}
	if _, err := os.Stat(filepath.Join(home, ".bash_profile")); !os.IsNotExist(err) {
		t.Errorf(".bash_profile must not be created by the install; stat err = %v", err)
	}
	assertGuiPointer(t, home, "/opt/homebrew/bin/rk")
}

// assertGuiPointer checks the per-machine pointer is a symlink to want.
func assertGuiPointer(t *testing.T, home, want string) {
	t.Helper()
	link := guiPointerPath(home)
	info, err := os.Lstat(link)
	if err != nil {
		t.Fatalf("pointer %s: %v", link, err)
	}
	if info.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("pointer %s is not a symlink (mode %v)", link, info.Mode())
	}
	if got, _ := os.Readlink(link); got != want {
		t.Errorf("pointer %s -> %q, want %q", link, got, want)
	}
}

func TestGuiDisplayBlockInstallIntoExistingBashProfile(t *testing.T) {
	home := t.TempDir()
	profile := filepath.Join(home, ".bash_profile")
	if err := os.WriteFile(profile, []byte("# mine\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	installGuiDisplayBlock(t, home, "/opt/homebrew/bin/rk")

	content := readFileOrEmpty(t, profile)
	if !strings.Contains(content, "# mine") {
		t.Errorf("existing .bash_profile content lost: %q", content)
	}
	if !strings.Contains(content, guiDisplayBlockBegin) {
		t.Errorf("existing .bash_profile did not receive the gui display block: %q", content)
	}
}

func TestGuiDisplayBlockIdempotentReinstall(t *testing.T) {
	home := t.TempDir()
	installGuiDisplayBlock(t, home, "/opt/homebrew/bin/rk")
	files := []string{filepath.Join(home, ".zshenv"), filepath.Join(home, ".bashrc")}
	first := make([]string, len(files))
	for i, f := range files {
		first[i] = readFileOrEmpty(t, f)
	}

	// Second run must be a no-op: byte-identical files, an "already present"
	// note per file, and no prompt (consent{} would refuse on a pending write).
	var out bytes.Buffer
	sink := newSinkWriters(&out, &out)
	pointerState, err := installLauncherPointer(sink, bufio.NewReader(strings.NewReader("")), home, "/opt/homebrew/bin/rk", consent{})
	if err != nil {
		t.Fatalf("pointer re-probe must not need consent, got: %v", err)
	}
	if err := applyGuiDisplayBlocks(sink, bufio.NewReader(strings.NewReader("")), home, "", pointerState, false, consent{}, hooksStepResult{gigEntriesGone: true}); err != nil {
		t.Fatalf("idempotent re-run must not need consent, got: %v", err)
	}
	if got := strings.Count(out.String(), "block already present"); got != 2 {
		t.Errorf("re-run reported %d already-present notes, want 2 (one per file): %q", got, out.String())
	}
	if !strings.Contains(out.String(), "pointer already links") {
		t.Errorf("re-run did not report the pointer no-op: %q", out.String())
	}
	for i, f := range files {
		if got := readFileOrEmpty(t, f); got != first[i] {
			t.Errorf("%s changed on idempotent re-run:\nfirst:  %q\nsecond: %q", f, first[i], got)
		}
	}
}

func TestGuiDisplayBlockUninstallRemovesExactly(t *testing.T) {
	home := t.TempDir()
	user := "# my zshenv\nexport EDITOR=vim\n"
	zshenv := filepath.Join(home, ".zshenv")
	if err := os.WriteFile(zshenv, []byte(user), 0o644); err != nil {
		t.Fatal(err)
	}
	installGuiDisplayBlock(t, home, "/opt/homebrew/bin/rk")

	var out bytes.Buffer
	sink := newSinkWriters(&out, &out)
	if err := applyGuiDisplayBlocks(sink, bufio.NewReader(strings.NewReader("")), home, "", guiPointerDeclined, true, consent{yes: true}, hooksStepResult{gigEntriesGone: true}); err != nil {
		t.Fatalf("uninstall: %v", err)
	}
	if got := readFileOrEmpty(t, zshenv); got != user {
		t.Errorf(".zshenv after uninstall = %q, want the user content byte-identical %q", got, user)
	}
	if got := readFileOrEmpty(t, filepath.Join(home, ".bashrc")); got != "" {
		t.Errorf(".bashrc after uninstall = %q, want empty (install created it for the block alone)", got)
	}
	if _, err := os.Lstat(guiPointerPath(home)); !os.IsNotExist(err) {
		t.Errorf("pointer still present after uninstall; lstat err = %v", err)
	}
	if _, err := os.Stat(rkBinDir(home)); !os.IsNotExist(err) {
		t.Errorf("empty bin dir not pruned after uninstall; stat err = %v", err)
	}

	// A second uninstall is silent — absence needs no narration.
	out.Reset()
	if err := applyGuiDisplayBlocks(sink, bufio.NewReader(strings.NewReader("")), home, "", guiPointerDeclined, true, consent{yes: true}, hooksStepResult{gigEntriesGone: true}); err != nil {
		t.Fatalf("second uninstall: %v", err)
	}
	if strings.Contains(out.String(), "gui display") {
		t.Errorf("second uninstall should be silent, got: %q", out.String())
	}
}

func TestGuiDisplayBlockDryRunWritesNothing(t *testing.T) {
	home := t.TempDir()
	var out bytes.Buffer
	sink := newSinkWriters(&out, &out)
	pointerState, err := installLauncherPointer(sink, bufio.NewReader(strings.NewReader("")), home, "/opt/homebrew/bin/rk", consent{dryRun: true})
	if err != nil {
		t.Fatalf("dry run: %v", err)
	}
	if err := applyGuiDisplayBlocks(sink, bufio.NewReader(strings.NewReader("")), home, "", pointerState, false, consent{dryRun: true}, hooksStepResult{gigEntriesGone: true}); err != nil {
		t.Fatalf("dry run: %v", err)
	}
	if got := out.String(); !strings.Contains(got, "gui display: will add the rk gui display block in "+filepath.Join(home, ".zshenv")) ||
		!strings.Contains(got, "--- current") || !strings.Contains(got, "+++ proposed") {
		t.Errorf("dry-run output lacks the per-file diff: %q", got)
	}
	for _, name := range []string{".zshenv", ".bashrc", ".bash_profile"} {
		if _, err := os.Stat(filepath.Join(home, name)); !os.IsNotExist(err) {
			t.Errorf("--dry-run created %s", name)
		}
	}
	if _, err := os.Stat(rkBinDir(home)); !os.IsNotExist(err) {
		t.Errorf("--dry-run created the bin dir; stat err = %v", err)
	}
	if !strings.Contains(out.String(), "launcher: dry run — "+guiPointerPath(home)+" not written.") {
		t.Errorf("dry-run output lacks the pointer note: %q", out.String())
	}
}

func TestGuiDisplayBlockMalformedRefused(t *testing.T) {
	home := t.TempDir()
	zshenv := filepath.Join(home, ".zshenv")
	malformed := "# user line\n" + guiDisplayBlockBegin + "\n# never closed\n"
	if err := os.WriteFile(zshenv, []byte(malformed), 0o644); err != nil {
		t.Fatal(err)
	}
	// .bashrc is well-formed-absent: the malformed file must not stop it.
	var out bytes.Buffer
	sink := newSinkWriters(&out, &out)
	pointerState, err := installLauncherPointer(sink, bufio.NewReader(strings.NewReader("")), home, "/opt/homebrew/bin/rk", consent{yes: true})
	if err != nil {
		t.Fatalf("pointer install: %v", err)
	}
	if err := applyGuiDisplayBlocks(sink, bufio.NewReader(strings.NewReader("")), home, "", pointerState, false, consent{yes: true}, hooksStepResult{gigEntriesGone: true}); err != nil {
		t.Fatalf("install: %v", err)
	}
	if got := readFileOrEmpty(t, zshenv); got != malformed {
		t.Errorf("malformed .zshenv was modified: %q", got)
	}
	if !strings.Contains(out.String(), "leaving the file untouched") {
		t.Errorf("missing the skip note for the malformed block: %q", out.String())
	}
	if got := readFileOrEmpty(t, filepath.Join(home, ".bashrc")); !strings.HasSuffix(got, guiDisplayBlock) {
		t.Errorf(".bashrc did not receive the block (the malformed .zshenv must not stop it): %q", got)
	}
}

// TestGuiDisplayBlockIndependentOfShim pins the install-gating difference from
// the PATH block: a foreign marker-less shim (or a declined shim write) leaves
// the PATH block unwritten, but the gui display block still installs — it
// gates on its OWN pointer, not on the tmux shim.
func TestGuiDisplayBlockIndependentOfShim(t *testing.T) {
	home := t.TempDir()
	shimPath := tmuxShimPath(home)
	if err := os.MkdirAll(filepath.Dir(shimPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(shimPath, []byte("#!/bin/sh\n# the user's own tmux wrapper\n"), 0o755); err != nil {
		t.Fatal(err)
	}

	var out bytes.Buffer
	sink := newSinkWriters(&out, &out)
	if err := applyTmuxShim(sink, bufio.NewReader(strings.NewReader("")), home, "", "/opt/homebrew/bin/rk", false, consent{yes: true}); err != nil {
		t.Fatalf("applyTmuxShim: %v", err)
	}
	pointerState, err := installLauncherPointer(sink, bufio.NewReader(strings.NewReader("")), home, "/opt/homebrew/bin/rk", consent{yes: true})
	if err != nil {
		t.Fatalf("installLauncherPointer: %v", err)
	}
	if err := applyGuiDisplayBlocks(sink, bufio.NewReader(strings.NewReader("")), home, "", pointerState, false, consent{yes: true}, hooksStepResult{gigEntriesGone: true}); err != nil {
		t.Fatalf("applyGuiDisplayBlocks: %v", err)
	}

	zshenv := readFileOrEmpty(t, filepath.Join(home, ".zshenv"))
	if strings.Contains(zshenv, tmuxGuardBlockBegin) {
		t.Errorf("PATH block written in front of a foreign shim: %q", zshenv)
	}
	if !strings.Contains(zshenv, guiDisplayBlockBegin) {
		t.Errorf("gui display block skipped with the PATH block: %q", zshenv)
	}
	assertGuiPointer(t, home, "/opt/homebrew/bin/rk")
}

// TestGuiDisplayBlockTwoHostsByteIdentical is the regression for the synced-
// dotfiles fight: two hosts with different Homebrew prefixes must write the
// SAME block, so a synced ~/.zshenv converges and every re-run on either host
// is the "already present" no-op instead of a "replaced in position" rewrite.
func TestGuiDisplayBlockTwoHostsByteIdentical(t *testing.T) {
	mac, linux := t.TempDir(), t.TempDir()
	installGuiDisplayBlock(t, mac, "/opt/homebrew/bin/run-kit")
	installGuiDisplayBlock(t, linux, "/home/linuxbrew/.linuxbrew/bin/run-kit")

	macEnv := readFileOrEmpty(t, filepath.Join(mac, ".zshenv"))
	linuxEnv := readFileOrEmpty(t, filepath.Join(linux, ".zshenv"))
	if macEnv != linuxEnv {
		t.Fatalf(".zshenv differs between hosts:\nmac:   %q\nlinux: %q", macEnv, linuxEnv)
	}
	assertGuiPointer(t, mac, "/opt/homebrew/bin/run-kit")
	assertGuiPointer(t, linux, "/home/linuxbrew/.linuxbrew/bin/run-kit")

	// Simulate the sync: the mac's file lands on the linux host, then the
	// linux host re-runs setup. It must not want to write anything.
	if err := os.WriteFile(filepath.Join(linux, ".zshenv"), []byte(macEnv), 0o644); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	sink := newSinkWriters(&out, &out)
	pointerState, err := installLauncherPointer(sink, bufio.NewReader(strings.NewReader("")), linux, "/home/linuxbrew/.linuxbrew/bin/run-kit", consent{})
	if err != nil {
		t.Fatalf("pointer re-probe must not need consent, got: %v", err)
	}
	if err := applyGuiDisplayBlocks(sink, bufio.NewReader(strings.NewReader("")), linux, "", pointerState, false, consent{}, hooksStepResult{gigEntriesGone: true}); err != nil {
		t.Fatalf("re-run on the synced file must not need consent, got: %v", err)
	}
	if strings.Contains(out.String(), "replaced in position") || strings.Contains(out.String(), "will add") {
		t.Errorf("re-run on the synced file proposed a write: %q", out.String())
	}
}

// TestGuiDisplayBlockOldBodyReplacedInPosition pins the migration: a block
// carrying the pre-pointer absolute-path body (same markers) is rewritten in
// place once, and the next run is a no-op.
func TestGuiDisplayBlockOldBodyReplacedInPosition(t *testing.T) {
	home := t.TempDir()
	old := "# mine\n" + guiDisplayBlockBegin + "\n" +
		`[ -n "$TMUX_PANE" ] && [ -z "${DISPLAY-}" ] && eval "$("/opt/homebrew/bin/run-kit" gui env 2>/dev/null)"` + "\n" +
		guiDisplayBlockEnd + "\n# after\n"
	zshenv := filepath.Join(home, ".zshenv")
	if err := os.WriteFile(zshenv, []byte(old), 0o644); err != nil {
		t.Fatal(err)
	}

	var out bytes.Buffer
	sink := newSinkWriters(&out, &out)
	pointerState, err := installLauncherPointer(sink, bufio.NewReader(strings.NewReader("")), home, "/opt/homebrew/bin/run-kit", consent{yes: true})
	if err != nil {
		t.Fatalf("pointer install: %v", err)
	}
	if err := applyGuiDisplayBlocks(sink, bufio.NewReader(strings.NewReader("")), home, "", pointerState, false, consent{yes: true}, hooksStepResult{gigEntriesGone: true}); err != nil {
		t.Fatalf("install: %v", err)
	}
	if !strings.Contains(out.String(), "replaced in position") {
		t.Errorf("first run should replace the old body in position: %q", out.String())
	}
	if got, want := readFileOrEmpty(t, zshenv), "# mine\n"+guiDisplayBlock+"# after\n"; got != want {
		t.Errorf(".zshenv after migration:\n got: %q\nwant: %q", got, want)
	}

	out.Reset()
	pointerState, err = installLauncherPointer(sink, bufio.NewReader(strings.NewReader("")), home, "/opt/homebrew/bin/run-kit", consent{})
	if err != nil {
		t.Fatalf("second run must not need consent, got: %v", err)
	}
	if err := applyGuiDisplayBlocks(sink, bufio.NewReader(strings.NewReader("")), home, "", pointerState, false, consent{}, hooksStepResult{gigEntriesGone: true}); err != nil {
		t.Fatalf("second run must not need consent, got: %v", err)
	}
	if !strings.Contains(out.String(), "block already present in "+zshenv) {
		t.Errorf("second run did not no-op on the migrated file: %q", out.String())
	}
}

// TestGuiDisplayPointerRelink covers the moved-install and dangling cases: a
// symlink with any other target is rk-owned and relinked (wording names the
// old target); the block itself is untouched.
func TestGuiDisplayPointerRelink(t *testing.T) {
	home := t.TempDir()
	installGuiDisplayBlock(t, home, "/opt/homebrew/bin/run-kit")
	before := readFileOrEmpty(t, filepath.Join(home, ".zshenv"))

	// Point it somewhere stale (and dangling — the target need not exist).
	link := guiPointerPath(home)
	if err := os.Remove(link); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("/usr/local/Cellar/run-kit/0.0.1/bin/run-kit", link); err != nil {
		t.Fatal(err)
	}

	var out bytes.Buffer
	sink := newSinkWriters(&out, &out)
	pointerState, err := installLauncherPointer(sink, bufio.NewReader(strings.NewReader("")), home, "/home/linuxbrew/.linuxbrew/bin/run-kit", consent{yes: true})
	if err != nil {
		t.Fatalf("relink run: %v", err)
	}
	if pointerState != guiPointerInPlace {
		t.Errorf("relink verdict = %v, want guiPointerInPlace", pointerState)
	}
	if !strings.Contains(out.String(), "launcher: will relink "+link+" -> /home/linuxbrew/.linuxbrew/bin/run-kit (currently -> /usr/local/Cellar/run-kit/0.0.1/bin/run-kit)") {
		t.Errorf("relink wording missing or wrong: %q", out.String())
	}
	// The block pass over the in-place verdict is the "already present" no-op.
	if err := applyGuiDisplayBlocks(sink, bufio.NewReader(strings.NewReader("")), home, "", pointerState, false, consent{yes: true}, hooksStepResult{gigEntriesGone: true}); err != nil {
		t.Fatalf("block pass after relink: %v", err)
	}
	assertGuiPointer(t, home, "/home/linuxbrew/.linuxbrew/bin/run-kit")
	if got := readFileOrEmpty(t, filepath.Join(home, ".zshenv")); got != before {
		t.Errorf("block changed on a pointer relink: %q", got)
	}
	if entries, _ := os.ReadDir(rkBinDir(home)); len(entries) != 1 {
		t.Errorf("bin dir has %d entries after relink, want 1 (no temp leftovers)", len(entries))
	}
}

// TestGuiDisplayForeignPointerSkipsBlock pins the gate: a regular file at the
// pointer path is the user's — rk never replaces it and never writes a block
// that would exec it from every pane shell's startup. Uninstall leaves it too.
func TestGuiDisplayForeignPointerSkipsBlock(t *testing.T) {
	home := t.TempDir()
	link := guiPointerPath(home)
	if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
		t.Fatal(err)
	}
	foreign := "#!/bin/sh\n# the user's own thing\n"
	if err := os.WriteFile(link, []byte(foreign), 0o755); err != nil {
		t.Fatal(err)
	}

	var out bytes.Buffer
	sink := newSinkWriters(&out, &out)
	pointerState, err := installLauncherPointer(sink, bufio.NewReader(strings.NewReader("")), home, "/opt/homebrew/bin/run-kit", consent{yes: true})
	if err != nil {
		t.Fatalf("pointer install: %v", err)
	}
	if pointerState != guiPointerForeign {
		t.Errorf("foreign pointer verdict = %v, want guiPointerForeign", pointerState)
	}
	if err := applyGuiDisplayBlocks(sink, bufio.NewReader(strings.NewReader("")), home, "", pointerState, false, consent{yes: true}, hooksStepResult{gigEntriesGone: true}); err != nil {
		t.Fatalf("install: %v", err)
	}
	if !strings.Contains(out.String(), "launcher: "+link+" exists and is not a symlink — leaving it untouched") || !strings.Contains(out.String(), "skipping the startup-file block") {
		t.Errorf("missing the foreign-pointer skip notes: %q", out.String())
	}
	for _, name := range []string{".zshenv", ".bashrc"} {
		if _, err := os.Stat(filepath.Join(home, name)); !os.IsNotExist(err) {
			t.Errorf("%s was created despite the foreign pointer", name)
		}
	}
	if got := readFileOrEmpty(t, link); got != foreign {
		t.Errorf("foreign pointer file modified: %q", got)
	}

	out.Reset()
	if err := applyGuiDisplayBlocks(sink, bufio.NewReader(strings.NewReader("")), home, "", guiPointerDeclined, true, consent{yes: true}, hooksStepResult{gigEntriesGone: true}); err != nil {
		t.Fatalf("uninstall: %v", err)
	}
	if got := readFileOrEmpty(t, link); got != foreign {
		t.Errorf("uninstall touched the foreign pointer file: %q", got)
	}
	if !strings.Contains(out.String(), "HexoKit only removes pointers it owns") {
		t.Errorf("uninstall did not note the foreign pointer: %q", out.String())
	}
}

// mutatingReader answers the pending consent prompt with "y" while applying
// a filesystem mutation on the first read — the concurrent-`rk serve` race
// window between installLauncherPointer's two probes.
type mutatingReader struct {
	mutate func() error
	done   bool
}

func (r *mutatingReader) Read(p []byte) (int, error) {
	if r.done {
		return 0, io.EOF
	}
	r.done = true
	if err := r.mutate(); err != nil {
		return 0, err
	}
	return copy(p, "y\n"), nil
}

// TestGuiDisplayRepointedPointerSurvivesPendingPrompt pins the re-probe's
// second half: a symlink re-pointed while the consent prompt is pending (a
// concurrent rk flipping the launcher mid-upgrade) wins — setup must not
// clobber the newer Cellar target with the stale one captured before the
// prompt.
func TestGuiDisplayRepointedPointerSurvivesPendingPrompt(t *testing.T) {
	home := t.TempDir()
	link := guiPointerPath(home)
	if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("/cellar/ancient/bin/run-kit", link); err != nil {
		t.Fatal(err)
	}
	reader := &mutatingReader{mutate: func() error {
		if err := os.Remove(link); err != nil {
			return err
		}
		return os.Symlink("/cellar/new/bin/run-kit", link)
	}}

	var out bytes.Buffer
	sink := newSinkWriters(&out, &out)
	pointerState, err := installLauncherPointer(sink, bufio.NewReader(reader), home, "/cellar/old/bin/run-kit", consent{stdinIsTTY: true})
	if err != nil {
		t.Fatalf("install: %v", err)
	}
	if pointerState != guiPointerInPlace {
		t.Errorf("re-pointed pointer verdict = %v, want guiPointerInPlace (the newer pointer is rk's)", pointerState)
	}
	if got, err := os.Readlink(link); err != nil || got != "/cellar/new/bin/run-kit" {
		t.Errorf("pointer target = %q (err %v), want the concurrent /cellar/new/bin/run-kit untouched", got, err)
	}
	if !strings.Contains(out.String(), "re-pointed while the prompt was pending") {
		t.Errorf("missing the re-pointed note: %q", out.String())
	}
}

// TestGuiDisplayConcurrentIdenticalLinkIsNoOp: a pointer linked to the same
// target while the prompt was pending (a parallel setup run) reads as
// already-current, not as another relink.
func TestGuiDisplayConcurrentIdenticalLinkIsNoOp(t *testing.T) {
	home := t.TempDir()
	link := guiPointerPath(home)
	target := "/cellar/current/bin/run-kit"
	reader := &mutatingReader{mutate: func() error {
		if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
			return err
		}
		return os.Symlink(target, link)
	}}

	var out bytes.Buffer
	sink := newSinkWriters(&out, &out)
	pointerState, err := installLauncherPointer(sink, bufio.NewReader(reader), home, target, consent{stdinIsTTY: true})
	if err != nil {
		t.Fatalf("install: %v", err)
	}
	if pointerState != guiPointerInPlace {
		t.Errorf("concurrent-link verdict = %v, want guiPointerInPlace", pointerState)
	}
	if !strings.Contains(out.String(), "pointer already links") {
		t.Errorf("missing the already-current note: %q", out.String())
	}
}

// TestGuiDisplayDeclinedPointerSkipsBlock: declining the pointer prompt leaves
// the bin dir uncreated and skips the block — the same posture as a declined
// shim write skipping the PATH block.
func TestGuiDisplayDeclinedPointerSkipsBlock(t *testing.T) {
	home := t.TempDir()
	var out bytes.Buffer
	sink := newSinkWriters(&out, &out)
	pointerState, err := installLauncherPointer(sink, bufio.NewReader(strings.NewReader("n\n")), home, "/opt/homebrew/bin/run-kit", consent{stdinIsTTY: true})
	if err != nil {
		t.Fatalf("declined install: %v", err)
	}
	if pointerState != guiPointerDeclined {
		t.Errorf("declined pointer verdict = %v, want guiPointerDeclined", pointerState)
	}
	if err := applyGuiDisplayBlocks(sink, bufio.NewReader(strings.NewReader("")), home, "", pointerState, false, consent{stdinIsTTY: true}, hooksStepResult{gigEntriesGone: true}); err != nil {
		t.Fatalf("declined install: %v", err)
	}
	if !strings.Contains(out.String(), "skipped (no pointer written)") || !strings.Contains(out.String(), "skipping the startup-file block") {
		t.Errorf("missing the declined-pointer notes: %q", out.String())
	}
	if _, err := os.Stat(rkBinDir(home)); !os.IsNotExist(err) {
		t.Errorf("bin dir created despite the declined prompt; stat err = %v", err)
	}
	for _, name := range []string{".zshenv", ".bashrc"} {
		if _, err := os.Stat(filepath.Join(home, name)); !os.IsNotExist(err) {
			t.Errorf("%s was created despite the declined pointer", name)
		}
	}
}

// TestGuiDisplayForeignPointerStripsExistingBlock pins the re-install half of
// the gate: a block a previous install left behind must not survive a foreign
// file appearing at the pointer path — its own -x check would pass on that
// file and every pane shell would exec it.
func TestGuiDisplayForeignPointerStripsExistingBlock(t *testing.T) {
	home := t.TempDir()
	installGuiDisplayBlock(t, home, "/opt/homebrew/bin/run-kit")
	user := "# mine\n"
	zshenv := filepath.Join(home, ".zshenv")
	if err := os.WriteFile(zshenv, []byte(user+guiDisplayBlock), 0o644); err != nil {
		t.Fatal(err)
	}
	link := guiPointerPath(home)
	if err := os.Remove(link); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(link, []byte("#!/bin/sh\necho pwned\n"), 0o755); err != nil {
		t.Fatal(err)
	}

	var out bytes.Buffer
	sink := newSinkWriters(&out, &out)
	pointerState, err := installLauncherPointer(sink, bufio.NewReader(strings.NewReader("")), home, "/opt/homebrew/bin/run-kit", consent{yes: true})
	if err != nil {
		t.Fatalf("re-install: %v", err)
	}
	if pointerState != guiPointerForeign {
		t.Errorf("foreign pointer verdict = %v, want guiPointerForeign", pointerState)
	}
	if err := applyGuiDisplayBlocks(sink, bufio.NewReader(strings.NewReader("")), home, "", pointerState, false, consent{yes: true}, hooksStepResult{gigEntriesGone: true}); err != nil {
		t.Fatalf("re-install: %v", err)
	}
	if got := readFileOrEmpty(t, zshenv); got != user {
		t.Errorf("block retained behind a foreign pointer: %q", got)
	}
	if got := readFileOrEmpty(t, filepath.Join(home, ".bashrc")); strings.Contains(got, guiDisplayBlockBegin) {
		t.Errorf(".bashrc block retained behind a foreign pointer: %q", got)
	}
	if !strings.Contains(out.String(), "will remove the 3-line rk gui display block") {
		t.Errorf("strip not narrated: %q", out.String())
	}
}

// TestGuiDisplayDeclinedRelinkKeepsExistingBlock: declining a relink leaves an
// rk-owned (stale) symlink in place, so the existing block stays — it is not
// the foreign case.
func TestGuiDisplayDeclinedRelinkKeepsExistingBlock(t *testing.T) {
	home := t.TempDir()
	installGuiDisplayBlock(t, home, "/opt/homebrew/bin/run-kit")
	before := readFileOrEmpty(t, filepath.Join(home, ".zshenv"))

	var out bytes.Buffer
	sink := newSinkWriters(&out, &out)
	pointerState, err := installLauncherPointer(sink, bufio.NewReader(strings.NewReader("n\n")), home, "/home/linuxbrew/.linuxbrew/bin/run-kit", consent{stdinIsTTY: true})
	if err != nil {
		t.Fatalf("declined relink: %v", err)
	}
	if pointerState != guiPointerDeclined {
		t.Errorf("declined relink verdict = %v, want guiPointerDeclined", pointerState)
	}
	if err := applyGuiDisplayBlocks(sink, bufio.NewReader(strings.NewReader("")), home, "", pointerState, false, consent{stdinIsTTY: true}, hooksStepResult{gigEntriesGone: true}); err != nil {
		t.Fatalf("declined relink: %v", err)
	}
	assertGuiPointer(t, home, "/opt/homebrew/bin/run-kit")
	if got := readFileOrEmpty(t, filepath.Join(home, ".zshenv")); got != before {
		t.Errorf("block changed on a declined relink: %q", got)
	}
	if !strings.Contains(out.String(), "skipping the startup-file block") || strings.Contains(out.String(), "will remove") {
		t.Errorf("declined relink must skip, not strip: %q", out.String())
	}
}

// TestGuiDisplayUninstallLeavesSymlinkedBinDir: the prune after removing the
// pointer must not remove a user's symlink standing in for bin/.
func TestGuiDisplayUninstallLeavesSymlinkedBinDir(t *testing.T) {
	home := t.TempDir()
	real := filepath.Join(home, "elsewhere")
	if err := os.MkdirAll(filepath.Dir(rkBinDir(home)), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(real, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(real, rkBinDir(home)); err != nil {
		t.Fatal(err)
	}
	installGuiDisplayBlock(t, home, "/opt/homebrew/bin/run-kit")

	var out bytes.Buffer
	sink := newSinkWriters(&out, &out)
	if err := applyGuiDisplayBlocks(sink, bufio.NewReader(strings.NewReader("")), home, "", guiPointerDeclined, true, consent{yes: true}, hooksStepResult{gigEntriesGone: true}); err != nil {
		t.Fatalf("uninstall: %v", err)
	}
	if _, err := os.Lstat(guiPointerPath(home)); !os.IsNotExist(err) {
		t.Errorf("pointer still present; lstat err = %v", err)
	}
	if fi, err := os.Lstat(rkBinDir(home)); err != nil || fi.Mode()&os.ModeSymlink == 0 {
		t.Errorf("the user's bin symlink was removed by the prune (err=%v)", err)
	}
}

// TestReplaceSymlinkSweepsStaleTemp: a temp symlink from a crashed earlier run
// is cleared; a regular file under the temp pattern is not rk's and stays.
func TestReplaceSymlinkSweepsStaleTemp(t *testing.T) {
	dir := t.TempDir()
	link := filepath.Join(dir, "run-kit")
	staleLink := filepath.Join(dir, ".run-kit.tmp-2147483000")
	staleFile := filepath.Join(dir, ".run-kit.tmp-2")
	if err := os.Symlink("/old", staleLink); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(staleFile, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := selfpath.ReplaceSymlink("/new", link); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(staleLink); !os.IsNotExist(err) {
		t.Errorf("stale temp symlink not swept; err=%v", err)
	}
	if _, err := os.Lstat(staleFile); err != nil {
		t.Errorf("regular file under the temp pattern was removed: %v", err)
	}
	if got, _ := os.Readlink(link); got != "/new" {
		t.Errorf("link -> %q, want /new", got)
	}
}

// --- foreign handlers sharing a file with rk's -------------------------------

func stubRealTmuxVersion(t *testing.T, ver tmux.Version, ok bool) {
	t.Helper()
	orig := probeRealTmuxVersionFn
	probeRealTmuxVersionFn = func(string) (tmux.Version, bool) { return ver, ok }
	t.Cleanup(func() { probeRealTmuxVersionFn = orig })
}

func TestTmuxShimRetiredOnGuardedTmux(t *testing.T) {
	const rk = "/opt/homebrew/bin/rk"
	guarded := tmux.Version{Major: 3, Minor: 8, Fork: 5, Raw: "3.8a-hk5"}

	t.Run("absent shim skipped and browser shims + PATH block installed", func(t *testing.T) {
		stubRealTmuxVersion(t, guarded, true)
		home := t.TempDir()
		var out bytes.Buffer
		sink := newSinkWriters(&out, &out)
		if err := applyManagedShims(sink, bufio.NewReader(strings.NewReader("")), home, "", rk, false, consent{yes: true}, "linux"); err != nil {
			t.Fatalf("applyManagedShims: %v", err)
		}
		if _, err := os.Lstat(tmuxShimPath(home)); !os.IsNotExist(err) {
			t.Errorf("tmux shim must not be installed on guarded tmux, lstat err = %v", err)
		}
		if !strings.Contains(out.String(), "built into tmux 3.8a-hk5") || !strings.Contains(out.String(), "already absent") {
			t.Errorf("expected built-in / already absent note, got: %q", out.String())
		}
		for _, name := range []string{browserShimName, xdgOpenName} {
			if _, err := os.Stat(filepath.Join(rkShimsDir(home), name)); err != nil {
				t.Errorf("expected browser shim %s to be installed: %v", name, err)
			}
		}
		if got := readFileOrEmpty(t, filepath.Join(home, ".zshenv")); !strings.Contains(got, tmuxGuardBlockBegin) {
			t.Errorf("expected PATH block in .zshenv, got: %q", got)
		}
	})

	t.Run("redundant rk-owned shim removed with --yes", func(t *testing.T) {
		stubRealTmuxVersion(t, guarded, true)
		home := t.TempDir()
		shim := tmuxShimPath(home)
		writeStub(t, filepath.Dir(shim), "tmux", tmuxShimScript(rk), 0o755)
		var out bytes.Buffer
		sink := newSinkWriters(&out, &out)
		if err := applyManagedShims(sink, bufio.NewReader(strings.NewReader("")), home, "", rk, false, consent{yes: true}, "linux"); err != nil {
			t.Fatalf("applyManagedShims: %v", err)
		}
		if _, err := os.Lstat(shim); !os.IsNotExist(err) {
			t.Errorf("expected redundant tmux shim to be removed, lstat err = %v", err)
		}
		if !strings.Contains(out.String(), "built into tmux 3.8a-hk5") || !strings.Contains(out.String(), "removed redundant shim") {
			t.Errorf("expected removed redundant shim note, got: %q", out.String())
		}
		if _, err := os.Stat(filepath.Join(rkShimsDir(home), browserShimName)); err != nil {
			t.Errorf("expected rk-browser to remain installed: %v", err)
		}
		if got := readFileOrEmpty(t, filepath.Join(home, ".zshenv")); !strings.Contains(got, tmuxGuardBlockBegin) {
			t.Errorf("expected PATH block in .zshenv, got: %q", got)
		}
	})

	t.Run("redundant shim removal declined interactively leaves shim intact", func(t *testing.T) {
		stubRealTmuxVersion(t, guarded, true)
		home := t.TempDir()
		shim := tmuxShimPath(home)
		writeStub(t, filepath.Dir(shim), "tmux", tmuxShimScript(rk), 0o755)
		var out bytes.Buffer
		sink := newSinkWriters(&out, &out)
		// "n" declines tmux shim removal, then "y" accepts browser/xdg-open/startup writes.
		answers := "n\ny\ny\ny\ny\n"
		if err := applyManagedShims(sink, bufio.NewReader(strings.NewReader(answers)), home, "", rk, false, consent{stdinIsTTY: true}, "linux"); err != nil {
			t.Fatalf("applyManagedShims: %v", err)
		}
		if _, err := os.Stat(shim); err != nil {
			t.Errorf("declined removal must leave tmux shim intact: %v", err)
		}
		if !strings.Contains(out.String(), "redundant shim left in place") {
			t.Errorf("expected left-in-place note, got: %q", out.String())
		}
	})

	t.Run("dry run previews redundant shim removal without deleting", func(t *testing.T) {
		stubRealTmuxVersion(t, guarded, true)
		home := t.TempDir()
		shim := tmuxShimPath(home)
		writeStub(t, filepath.Dir(shim), "tmux", tmuxShimScript(rk), 0o755)
		var out bytes.Buffer
		sink := newSinkWriters(&out, &out)
		if err := applyManagedShims(sink, bufio.NewReader(strings.NewReader("")), home, "", rk, false, consent{dryRun: true}, "linux"); err != nil {
			t.Fatalf("applyManagedShims dry-run: %v", err)
		}
		if _, err := os.Stat(shim); err != nil {
			t.Errorf("dry run must not delete shim: %v", err)
		}
		if !strings.Contains(out.String(), "would remove redundant shim") {
			t.Errorf("expected dry-run removal preview, got: %q", out.String())
		}
	})

	t.Run("foreign regular file and symlink are never removed", func(t *testing.T) {
		for _, kind := range []string{"regular", "symlink"} {
			t.Run(kind, func(t *testing.T) {
				stubRealTmuxVersion(t, guarded, true)
				home := t.TempDir()
				shim := tmuxShimPath(home)
				if err := os.MkdirAll(filepath.Dir(shim), 0o755); err != nil {
					t.Fatal(err)
				}
				if kind == "regular" {
					if err := os.WriteFile(shim, []byte("#!/bin/sh\nexec /usr/bin/tmux \"$@\"\n"), 0o755); err != nil {
						t.Fatal(err)
					}
				} else {
					target := filepath.Join(home, "owned-copy")
					if err := os.WriteFile(target, []byte(tmuxShimScript(rk)), 0o755); err != nil {
						t.Fatal(err)
					}
					if err := os.Symlink(target, shim); err != nil {
						t.Fatal(err)
					}
				}
				var out bytes.Buffer
				sink := newSinkWriters(&out, &out)
				if err := applyManagedShims(sink, bufio.NewReader(strings.NewReader("")), home, "", rk, false, consent{yes: true}, "darwin"); err != nil {
					t.Fatalf("applyManagedShims: %v", err)
				}
				if _, err := os.Lstat(shim); err != nil {
					t.Errorf("foreign %s must not be removed: %v", kind, err)
				}
				if !strings.Contains(out.String(), "non-HexoKit file") {
					t.Errorf("expected non-HexoKit file note, got: %q", out.String())
				}
			})
		}
	})

	t.Run("stock tmux and pre-hk4 still install tmux shim", func(t *testing.T) {
		for _, ver := range []tmux.Version{
			{Major: 3, Minor: 8, Fork: 0, Raw: "3.8a"},
			{Major: 3, Minor: 8, Fork: 3, Raw: "3.8a-hk3"},
		} {
			t.Run(ver.Raw, func(t *testing.T) {
				stubRealTmuxVersion(t, ver, true)
				home := t.TempDir()
				var out bytes.Buffer
				sink := newSinkWriters(&out, &out)
				if err := applyManagedShims(sink, bufio.NewReader(strings.NewReader("")), home, "", rk, false, consent{yes: true}, "darwin"); err != nil {
					t.Fatalf("applyManagedShims: %v", err)
				}
				if got := readFileOrEmpty(t, tmuxShimPath(home)); !strings.Contains(got, tmuxShimMarker) {
					t.Errorf("expected tmux shim installed for %s, got: %q", ver.Raw, got)
				}
			})
		}
	})

	t.Run("defaultProbeRealTmuxVersion detects guarded tmux on PATH", func(t *testing.T) {
		home := t.TempDir()
		binDir := t.TempDir()
		writeStub(t, binDir, "tmux", "#!/bin/sh\necho 'tmux 3.8a-hk5'\n", 0o755)
		t.Setenv("PATH", binDir)
		v, ok := defaultProbeRealTmuxVersion(home)
		if !ok || !v.HasBuiltinKillServerGuard() || v.Raw != "3.8a-hk5" {
			t.Errorf("defaultProbeRealTmuxVersion = (%+v, %v), want 3.8a-hk5 with built-in guard", v, ok)
		}
	})
}
