package main

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// runShellInitCaptured invokes runShellInit (the os.Exit-free core) against a
// fresh cobra command bound to rootCmd. This bypasses the RunE wrapper's
// os.Exit translation so tests can inspect the returned *exitCodeError
// directly.
func runShellInitCaptured(t *testing.T, args ...string) (string, string, error) {
	t.Helper()
	root := newRootCmd()
	cmd := findSubcmd(t, root, "shell-init")
	var stdout, stderr bytes.Buffer
	root.SetOut(&stdout)
	root.SetErr(&stderr)
	err := runShellInit(cmd, args)
	return stdout.String(), stderr.String(), err
}

func TestShellInitZshContainsBannerAndCompletion(t *testing.T) {
	out, _, err := runShellInitCaptured(t, "zsh")
	if err != nil {
		t.Fatalf("shell-init zsh: %v", err)
	}
	// Banner anchors.
	if !strings.Contains(out, "# hexokit(1) zsh completion") {
		t.Errorf("expected `# hexokit(1) zsh completion` banner, got:\n%s", out)
	}
	if !strings.Contains(out, `eval "$(xk shell-init zsh)"`) {
		t.Errorf("expected install hint with eval form, got:\n%s", out)
	}
	if !strings.Contains(out, "~/.zshrc") {
		t.Errorf("expected ~/.zshrc install location, got:\n%s", out)
	}
	if !strings.Contains(out, "intended for `eval`") {
		t.Errorf("expected eval-not-fpath note, got:\n%s", out)
	}
	// compinit lazy-load shim.
	if !strings.Contains(out, "$+functions[compdef]") {
		t.Errorf("expected lazy compinit shim, got:\n%s", out)
	}
	if !strings.Contains(out, "autoload -Uz compinit") {
		t.Errorf("expected `autoload -Uz compinit` in shim, got:\n%s", out)
	}
	// Cobra-generated compdef registration for the root name, PLUS the appended
	// registrations binding the same function to the installed invocation names
	// `rk`, `xk`, and the legacy `run-kit` — completion under all four names.
	if !strings.Contains(out, "compdef _hexokit hexokit") {
		t.Errorf("expected `compdef _hexokit hexokit` (cobra) registration, got:\n%s", out)
	}
	for _, name := range shellInitAliasNames {
		if !strings.Contains(out, "\ncompdef _hexokit "+name+"\n") {
			t.Errorf("expected appended `compdef _hexokit %s` registration, got:\n%s", name, out)
		}
	}
}

// shellInitAliasNames are the invocation names shell-init registers beside
// cobra's own root-name binding (D16: hexokit + rk + xk + legacy run-kit).
var shellInitAliasNames = []string{"rk", "xk", "run-kit"}

func TestShellInitZshDoesNotDefineShellFunctionWrapper(t *testing.T) {
	// hexokit has no bare-name dispatch or tool-form sugar, so the shell-init
	// output must NOT define a `hexokit()`, `rk()`, `xk()`, or `run-kit()` shell
	// function wrapper — only the cobra completion function. Guards against
	// accidentally copying the hop/wt wrapper pattern.
	out, _, err := runShellInitCaptured(t, "zsh")
	if err != nil {
		t.Fatalf("shell-init zsh: %v", err)
	}
	// A `hexokit()` / `rk()` / `xk()` / `run-kit()` followed by `{` would indicate a
	// function definition. The cobra-generated completion DOES define
	// `_hexokit()` (leading underscore) so we anchor on the bare-name forms
	// only.
	for _, line := range strings.Split(out, "\n") {
		trimmed := strings.TrimSpace(line)
		for _, name := range append([]string{"hexokit"}, shellInitAliasNames...) {
			if strings.HasPrefix(trimmed, name+"()") || strings.HasPrefix(trimmed, name+" ()") {
				t.Fatalf("expected NO `%s()` shell function wrapper, got line:\n%s", name, line)
			}
		}
	}
}

func TestShellInitBashContainsBannerAndCompletion(t *testing.T) {
	out, _, err := runShellInitCaptured(t, "bash")
	if err != nil {
		t.Fatalf("shell-init bash: %v", err)
	}
	if !strings.Contains(out, "# hexokit(1) bash completion") {
		t.Errorf("expected `# hexokit(1) bash completion` banner, got:\n%s", out)
	}
	if !strings.Contains(out, `eval "$(xk shell-init bash)"`) {
		t.Errorf("expected install hint for bash, got:\n%s", out)
	}
	if !strings.Contains(out, "~/.bashrc") {
		t.Errorf("expected ~/.bashrc install location, got:\n%s", out)
	}
	// cobra V2 bash completion uses __start_hexokit as the entry function.
	if !strings.Contains(out, "__start_hexokit") {
		t.Errorf("expected cobra `__start_hexokit` completion fn, got:\n%s", out)
	}
	// The cobra-generated script registers `hexokit`; we additionally append
	// `complete ...` registrations binding the same entry function to the
	// installed invocation names `rk`, `xk`, and `run-kit`, in both compopt
	// branches.
	if !strings.Contains(out, "-F __start_hexokit hexokit") {
		t.Errorf("expected cobra `complete ... hexokit` registration, got:\n%s", out)
	}
	for _, name := range shellInitAliasNames {
		if !strings.Contains(out, "complete -o default -F __start_hexokit "+name+"\n") {
			t.Errorf("expected appended `complete ... %s` registration, got:\n%s", name, out)
		}
		if !strings.Contains(out, "complete -o default -o nospace -F __start_hexokit "+name+"\n") {
			t.Errorf("expected nospace-branch `complete ... %s` registration, got:\n%s", name, out)
		}
	}
}

func TestShellInitMissingShell(t *testing.T) {
	_, _, err := runShellInitCaptured(t)
	if err == nil {
		t.Fatal("expected error when no shell arg")
	}
	var ece *exitCodeError
	if !errors.As(err, &ece) {
		t.Fatalf("expected *exitCodeError, got %T: %v", err, err)
	}
	if ece.code != 2 {
		t.Errorf("expected exit code 2, got %d", ece.code)
	}
	if !strings.Contains(ece.msg, "missing shell") {
		t.Errorf("expected `missing shell` in message, got: %q", ece.msg)
	}
	if !strings.Contains(ece.msg, "zsh") || !strings.Contains(ece.msg, "bash") {
		t.Errorf("expected message to mention both zsh and bash, got: %q", ece.msg)
	}
}

func TestShellInitUnsupportedShell(t *testing.T) {
	_, _, err := runShellInitCaptured(t, "wsh")
	if err == nil {
		t.Fatal("expected error for unsupported shell")
	}
	var ece *exitCodeError
	if !errors.As(err, &ece) {
		t.Fatalf("expected *exitCodeError, got %T: %v", err, err)
	}
	if ece.code != 2 {
		t.Errorf("expected exit code 2, got %d", ece.code)
	}
	if !strings.Contains(ece.msg, "unsupported shell 'wsh'") {
		t.Errorf("expected `unsupported shell 'wsh'` in message, got: %q", ece.msg)
	}
}

func TestShellInitHiddenButRegistered(t *testing.T) {
	// shell-init is sourced from shell rc (machine-invoked, never typed after
	// installation), so it is hidden from `rk -h` and the help-dump — while
	// staying fully functional (the runShellInitCaptured tests above prove the
	// execution paths).
	var found bool
	for _, sub := range newRootCmd().Commands() {
		if sub.Name() == "shell-init" {
			found = true
			if !sub.Hidden {
				t.Error("shell-init must be Hidden (excluded from -h and the help-dump)")
			}
		}
	}
	if !found {
		t.Fatal("expected `shell-init` subcommand registered on newRootCmd()")
	}
}

func TestShellInitRegisteredOnRoot(t *testing.T) {
	root := newRootCmd()
	root.SetArgs([]string{"completion", "--help"})
	root.SetOut(new(bytes.Buffer))
	root.SetErr(new(bytes.Buffer))
	if err := root.Execute(); err != nil {
		t.Fatalf("xk completion --help: %v", err)
	}

	var hasShellInit, hasCompletion bool
	for _, sub := range root.Commands() {
		switch sub.Name() {
		case "shell-init":
			hasShellInit = true
		case "completion":
			hasCompletion = true
		}
	}
	if !hasShellInit {
		t.Error("expected `shell-init` subcommand registered on rootCmd")
	}
	if !hasCompletion {
		t.Error("expected auto-generated `completion` subcommand still present on rootCmd after Execute")
	}
}

func stubTmuxShimPresent(t *testing.T, present bool) {
	t.Helper()
	orig := tmuxShimPresentFn
	tmuxShimPresentFn = func() bool { return present }
	t.Cleanup(func() { tmuxShimPresentFn = orig })
}

func TestShellInitShimPathReassertOnlyForZshAndBash(t *testing.T) {
	t.Run("omitted when tmux shim is absent", func(t *testing.T) {
		stubTmuxShimPresent(t, false)
		for _, shell := range []string{"zsh", "bash", "fish", "powershell"} {
			out, _, err := runShellInitCaptured(t, shell)
			if err != nil {
				t.Fatalf("shell-init %s: %v", shell, err)
			}
			if strings.Contains(out, shimPathReassert) || strings.Contains(out, "_rk_shims") || strings.Contains(out, rkShimsRelDir) {
				t.Errorf("shell-init %s: expected no shim PATH re-assert when tmux shim is absent, got:\n%s", shell, out)
			}
		}
	})

	t.Run("emitted for zsh and bash only when tmux shim is present", func(t *testing.T) {
		stubTmuxShimPresent(t, true)
		for _, shell := range []string{"zsh", "bash"} {
			out, _, err := runShellInitCaptured(t, shell)
			if err != nil {
				t.Fatalf("shell-init %s: %v", shell, err)
			}
			if !strings.Contains(out, shimPathReassert) {
				t.Errorf("shell-init %s: expected the tmux guard PATH re-assert block, got:\n%s", shell, out)
			}
			if strings.Contains(out, "completion-only") {
				t.Errorf("shell-init %s: banner must not claim the snippet is completion-only", shell)
			}
		}
		for _, shell := range []string{"fish", "powershell"} {
			out, _, err := runShellInitCaptured(t, shell)
			if err != nil {
				t.Fatalf("shell-init %s: %v", shell, err)
			}
			if strings.Contains(out, rkShimsRelDir) {
				t.Errorf("shell-init %s: expected no shims reference, got:\n%s", shell, out)
			}
		}
	})
}

func TestDefaultTmuxShimPresent(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	if defaultTmuxShimPresent() {
		t.Fatal("expected false when shims dir is absent")
	}
	shims := rkShimsDir(home)
	if err := os.MkdirAll(shims, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(shims, browserShimName), []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if defaultTmuxShimPresent() {
		t.Fatal("expected false when only browser shim exists")
	}
	if err := os.WriteFile(tmuxShimPath(home), []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if !defaultTmuxShimPresent() {
		t.Fatal("expected true when shims/tmux exists")
	}
}

// The emitted block hardcodes the shims path as shell source; it must name the
// same directory `rk agent setup` installs into and prepends in its PATH block.
func TestShellInitShimPathReassertMatchesShimsDir(t *testing.T) {
	wantDir := `"$HOME/` + rkShimsRelDir + `"`
	wantTmux := `"$HOME/` + rkShimsRelDir + `/tmux"`
	if !strings.Contains(shimPathReassert, `[ -e `+wantTmux+` ]`) || !strings.Contains(shimPathReassert, `_rk_shims=`+wantDir) {
		t.Errorf("shimPathReassert must test %s and use %s, got:\n%s", wantTmux, wantDir, shimPathReassert)
	}
	if !strings.Contains(tmuxGuardPathBlock, "$HOME/"+rkShimsRelDir+":$PATH") {
		t.Errorf("agent-setup PATH block no longer prepends $HOME/%s; shell-init re-assert would drift", rkShimsRelDir)
	}
}

// shellInitEval evals a script file twice in a fresh shell (no user rc
// files) with a temp HOME and the given starting PATH, then prints the final
// PATH and whether any _rk_ temporary survived.
func shellInitEval(t *testing.T, shellBin string, shellArgs []string, home, script, startPath, prelude string) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	body := prelude + `PATH=$RK_TEST_PATH; . "$RK_TEST_SCRIPT"; . "$RK_TEST_SCRIPT"; ` +
		`printf '%s|%s' "$PATH" "${_rk_shims+leak}${_rk_path+leak}"`
	cmd := exec.CommandContext(ctx, shellBin, append(shellArgs, "-c", body)...)
	cmd.Env = []string{
		"HOME=" + home,
		"PATH=/usr/bin:/bin",
		"RK_TEST_PATH=" + startPath,
		"RK_TEST_SCRIPT=" + script,
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("%s eval failed: %v\nstderr:\n%s", shellBin, err, stderr.String())
	}
	return string(out)
}

func TestShellInitEvalReassertsShimFirst(t *testing.T) {
	stubTmuxShimPresent(t, true)
	shells := []struct {
		name string
		args []string
	}{
		{"bash", []string{"--noprofile", "--norc"}},
		{"zsh", []string{"-f"}},
	}
	for _, sh := range shells {
		t.Run(sh.name, func(t *testing.T) {
			bin, err := exec.LookPath(sh.name)
			if err != nil {
				t.Skipf("%s not on PATH", sh.name)
			}
			out, _, err := runShellInitCaptured(t, sh.name)
			if err != nil {
				t.Fatalf("shell-init %s: %v", sh.name, err)
			}
			dir := t.TempDir()
			script := filepath.Join(dir, "init."+sh.name)
			if err := os.WriteFile(script, []byte(out), 0o600); err != nil {
				t.Fatal(err)
			}

			home := filepath.Join(dir, "home")
			shims := filepath.Join(home, rkShimsRelDir)

			// Absent shims dir (and shims dir with only rk-browser, no tmux shim): PATH untouched.
			if err := os.MkdirAll(shims, 0o755); err != nil {
				t.Fatal(err)
			}
			start := "/x/bin:/usr/bin:/bin"
			if got := shellInitEval(t, bin, sh.args, home, script, start, ""); got != start+"|" {
				t.Errorf("absent tmux shim: got %q, want %q", got, start+"|")
			}

			if err := os.WriteFile(filepath.Join(shims, "tmux"), []byte("#!/bin/sh\n"), 0o755); err != nil {
				t.Fatal(err)
			}
			cases := []struct{ start, want string }{
				{"/x/bin:" + shims + ":/usr/bin:/bin:" + shims, shims + ":/x/bin:/usr/bin:/bin"},
				{shims + ":/usr/bin:/bin", shims + ":/usr/bin:/bin"},
				{"/usr/bin:/bin", shims + ":/usr/bin:/bin"},
			}
			for _, c := range cases {
				if got := shellInitEval(t, bin, sh.args, home, script, c.start, ""); got != c.want+"|" {
					t.Errorf("PATH %q: got %q, want %q", c.start, got, c.want+"|")
				}
			}
		})
	}
}

// The block alone must hold up under `set -eu` and an empty PATH — rc files
// that enable strict mode still source shell-init output.
func TestShellInitShimPathReassertStrictModeAndEmptyPath(t *testing.T) {
	for _, name := range []string{"bash", "zsh", "sh"} {
		t.Run(name, func(t *testing.T) {
			bin, err := exec.LookPath(name)
			if err != nil {
				t.Skipf("%s not on PATH", name)
			}
			dir := t.TempDir()
			script := filepath.Join(dir, "reassert.sh")
			if err := os.WriteFile(script, []byte(shimPathReassert), 0o600); err != nil {
				t.Fatal(err)
			}
			home := filepath.Join(dir, "home")
			shims := filepath.Join(home, rkShimsRelDir)
			if err := os.MkdirAll(shims, 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(shims, "tmux"), []byte("#!/bin/sh\n"), 0o755); err != nil {
				t.Fatal(err)
			}
			if got := shellInitEval(t, bin, nil, home, script, "", "set -eu; "); got != shims+"|" {
				t.Errorf("empty PATH under set -eu: got %q, want %q", got, shims+"|")
			}
		})
	}
}
