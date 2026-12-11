package daemon

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestTmuxQuote(t *testing.T) {
	cases := map[string]string{
		"plain":        `"plain"`,
		"with space":   `"with space"`,
		`quo"te`:       `"quo\"te"`,
		"$HOME and $X": `"\$HOME and \$X"`,
		"a#b;c":        `"a#b;c"`,
		`back\slash`:   `"back\\slash"`,
		"line1\nline2": `"line1\nline2"`,
		"cr\rtab\t":    `"cr\rtab\t"`,
		"bell\x07":     `"bell\007"`,
		"unicode ✓":    `"unicode ✓"`,
		"":             `""`,
	}
	for in, want := range cases {
		got, ok := tmuxQuote(in)
		if !ok || got != want {
			t.Errorf("tmuxQuote(%q) = %q, %v; want %q", in, got, ok, want)
		}
	}
	if _, ok := tmuxQuote("bad\xffbytes"); ok {
		t.Error("tmuxQuote accepted invalid UTF-8")
	}
}

func TestPlanEnvSync(t *testing.T) {
	current := map[string]string{
		"SAME": "1", "CHANGED": "old", "STALE": "x", "TMUX": "s", "TMUX_PANE": "%1", "BASH_FUNC_f%%": "() { :; }",
	}
	desired := []string{"SAME=1", "CHANGED=new", "NEW=n", "MULTI=a\nb", "BAD NAME=x", "BASH_FUNC_g%%=() { :; }", "NOEQ", "BADUTF=\xff"}
	plan := planEnvSync(current, desired)

	wantSet := [][2]string{{"CHANGED", "new"}, {"MULTI", "a\nb"}, {"NEW", "n"}}
	if len(plan.set) != len(wantSet) {
		t.Fatalf("set = %q, want %q", plan.set, wantSet)
	}
	for i := range wantSet {
		if plan.set[i] != wantSet[i] {
			t.Errorf("set[%d] = %q, want %q", i, plan.set[i], wantSet[i])
		}
	}
	if !slices.Equal(plan.unset, []string{"STALE"}) {
		t.Errorf("unset = %q, want [STALE] (TMUX*/unrepresentable names are never unset)", plan.unset)
	}
}

// TestSyncServerGlobalEnv_RoundTrip applies awkward values to a live private
// server through the real source-file path and reads them back unchanged.
func TestSyncServerGlobalEnv_RoundTrip(t *testing.T) {
	if !hasTmux() {
		t.Skip("tmux not in PATH")
	}
	socket := testSocketName("envsync")
	_ = exec.Command("tmux", "-L", socket, "kill-server").Run()
	t.Cleanup(func() { _ = exec.Command("tmux", "-L", socket, "kill-server").Run() })
	withServerSocket(t, socket)
	birthPlaceholderWithEnv(t, socket)
	if err := exec.Command("tmux", "-L", socket, "set-environment", "-g", "STALE_VAR", "old").Run(); err != nil {
		t.Fatal(err)
	}

	dir := t.TempDir()
	orig := envFileDir
	envFileDir = func() string { return dir }
	t.Cleanup(func() { envFileDir = orig })

	values := map[string]string{
		"V_SPACE":   "two words",
		"V_QUOTES":  `he said "hi" and 'bye'`,
		"V_DOLLAR":  "$HOME ${X} $(cmd) `tick`",
		"V_HASH":    "a # not a comment",
		"V_SEMI":    "one; two ; three",
		"V_BSLASH":  `C:\path\n\"`,
		"V_NEWLINE": "line1\nline2\n",
		"V_CTRL":    "tab\there\x1besc",
		"V_UNICODE": "héllo ✓",
	}
	desired := []string{"PATH=" + os.Getenv("PATH"), "HOME=" + os.Getenv("HOME")}
	for k, v := range values {
		desired = append(desired, k+"="+v)
	}
	ctx := context.Background()
	if err := syncServerGlobalEnv(ctx, desired); err != nil {
		t.Fatalf("syncServerGlobalEnv: %v", err)
	}
	for k, want := range values {
		out, err := exec.Command("tmux", "-L", socket, "show-environment", "-g", k).Output()
		if err != nil {
			t.Errorf("%s: %v", k, err)
			continue
		}
		got := strings.TrimSuffix(string(out), "\n")
		wantLine := k + "=" + want
		if got != wantLine {
			t.Errorf("%s round-trip = %q, want %q", k, got, wantLine)
		}
	}
	if _, set := globalEnvOn(t, socket, "STALE_VAR"); set {
		t.Error("STALE_VAR survived: keys absent from the capture must be unset")
	}
	if left, _ := filepath.Glob(filepath.Join(dir, "rk-daemon-env-*")); len(left) != 0 {
		t.Errorf("temp env file left behind: %v", left)
	}
}

// TestWriteEnvFile_OwnerOnly pins the secrecy contract: the command file that
// carries values (never argv) is owner-only.
func TestWriteEnvFile_OwnerOnly(t *testing.T) {
	dir := t.TempDir()
	orig := envFileDir
	envFileDir = func() string { return dir }
	t.Cleanup(func() { envFileDir = orig })

	plan := envSyncPlan{set: [][2]string{{"SECRET", "hunter2"}}}
	path, err := writeEnvFile(plan.render())
	if err != nil {
		t.Fatalf("writeEnvFile: %v", err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Errorf("mode = %v, want 0600", info.Mode().Perm())
	}
	data, _ := os.ReadFile(path)
	if string(data) != "set-environment -g SECRET \"hunter2\"\n" {
		t.Errorf("content = %q", data)
	}
}

func TestWriteEnvFile_FallsBackToTempDir(t *testing.T) {
	orig := envFileDir
	envFileDir = func() string { return filepath.Join(t.TempDir(), "missing") }
	t.Cleanup(func() { envFileDir = orig })
	path, err := writeEnvFile("x\n")
	if err != nil {
		t.Fatalf("writeEnvFile with an unusable runtime dir: %v", err)
	}
	os.Remove(path)
}

func TestSyncServerGlobalEnv_NoServerIsNoop(t *testing.T) {
	if !hasTmux() {
		t.Skip("tmux not in PATH")
	}
	withServerSocket(t, testSocketName("envsync-dead"))
	if err := syncServerGlobalEnv(context.Background(), []string{"A=1"}); err != nil {
		t.Errorf("sync against a dead socket = %v, want nil", err)
	}
}
