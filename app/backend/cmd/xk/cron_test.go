package main

import (
	"bytes"
	"strings"
	"testing"

	"github.com/spf13/cobra"
)

// runCronCmd drives `rk cron <args...>` through the real cobra Execute() seam
// so flag parsing and exit classification run exactly as in production.
func runCronCmd(t *testing.T, args ...string) (string, string, error) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	root := newRootCmd()
	root.SetOut(&stdout)
	root.SetErr(&stderr)
	root.SetArgs(append([]string{"cron"}, args...))
	err := root.Execute()
	return stdout.String(), stderr.String(), err
}

// stubCronDir redirects the cron state dir seam to a temp dir.
func stubCronDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	orig := cronDirFn
	cronDirFn = func() (string, error) { return dir, nil }
	t.Cleanup(func() { cronDirFn = orig })
	return dir
}

// stubCronTMUX points the $TMUX seam at a fake socket whose basename is the
// fake server slug ("work"), as if the caller sat in a pane on that server.
func stubCronTMUX(t *testing.T) {
	t.Helper()
	orig := cronOriginalTMUXFn
	cronOriginalTMUXFn = func() string { return "/tmp/tmux-1001/work,12,0" }
	t.Cleanup(func() { cronOriginalTMUXFn = orig })
}

// TestCronServerResolution pins the -L > $TMUX-derived > default precedence.
func TestCronServerResolution(t *testing.T) {
	origTMUX := cronOriginalTMUXFn
	t.Cleanup(func() { cronOriginalTMUXFn = origTMUX })

	newCronLeaf := func(serverFlag string) *cobra.Command {
		root := newRootCmd()
		leaf := findSubcmd(t, root, "cron", "list")
		if serverFlag != "" {
			if err := leaf.ParseFlags([]string{"-L", serverFlag}); err != nil {
				t.Fatal(err)
			}
		}
		return leaf
	}

	cronOriginalTMUXFn = func() string { return "/tmp/tmux-1000/work,12,0" }
	if got := cronServer(newCronLeaf("")); got != "work" {
		t.Errorf("cronServer() = %q, want %q (socket basename)", got, "work")
	}

	if got := cronServer(newCronLeaf("other")); got != "other" {
		t.Errorf("cronServer() = %q, want -L to win", got)
	}

	cronOriginalTMUXFn = func() string { return "" }
	if got := cronServer(newCronLeaf("")); got != "default" {
		t.Errorf("cronServer() = %q, want %q outside tmux", got, "default")
	}

	cronOriginalTMUXFn = func() string { return ",," }
	if got := cronServer(newCronLeaf("")); got != "default" {
		t.Errorf("cronServer() = %q, want %q for a malformed $TMUX", got, "default")
	}
}

// TestCronSlugValidation: the resolved name must pass cron.ValidSlug before
// any path is built — a crafted socket basename or -L value errors instead of
// reaching the state dir.
func TestCronSlugValidation(t *testing.T) {
	origTMUX := cronOriginalTMUXFn
	t.Cleanup(func() { cronOriginalTMUXFn = origTMUX })

	newCronLeaf := func(serverFlag string) *cobra.Command {
		root := newRootCmd()
		leaf := findSubcmd(t, root, "cron", "list")
		if serverFlag != "" {
			if err := leaf.ParseFlags([]string{"-L", serverFlag}); err != nil {
				t.Fatal(err)
			}
		}
		return leaf
	}

	if _, err := cronSlug(newCronLeaf("../escape")); err == nil || !strings.Contains(err.Error(), "invalid server slug") {
		t.Errorf("cronSlug() error = %v, want an invalid-slug error", err)
	}
	cronOriginalTMUXFn = func() string { return "/tmp/tmux-1001/bad.name,0,0" }
	if _, err := cronSlug(newCronLeaf("")); err == nil {
		t.Error("cronSlug() = nil error for a derived slug with a dot, want invalid")
	}
	cronOriginalTMUXFn = func() string { return "/tmp/tmux-1001/work_1-a,0,0" }
	if slug, err := cronSlug(newCronLeaf("")); err != nil || slug != "work_1-a" {
		t.Errorf("cronSlug() = %q, %v, want work_1-a, nil", slug, err)
	}
}

// TestCronFamilyRegistered: the root gains exactly one cron row, and the
// family lists its seven verbs with the shared -L flag inherited.
func TestCronFamilyRegistered(t *testing.T) {
	found := false
	count := 0
	for _, c := range newRootCmd().Commands() {
		if c.Name() == "cron" {
			count++
			for _, sub := range c.Commands() {
				switch sub.Name() {
				case "add", "edit", "list", "rm", "mute", "pin", "tick":
				default:
					t.Errorf("unexpected cron subcommand %q", sub.Name())
				}
				if sub.Flag("server") == nil {
					t.Errorf("cron %s does not inherit the -L/--server flag", sub.Name())
				}
			}
			if len(c.Commands()) != 7 {
				t.Errorf("cron has %d subcommands, want exactly 7 (add, edit, list, rm, mute, pin, tick)", len(c.Commands()))
			}
			found = true
		}
	}
	if !found {
		t.Fatal("cron command not registered on root")
	}
	if count != 1 {
		t.Errorf("cron registered %d times on root, want 1", count)
	}
}

// TestCronTickRejectsServerFlag: tick sweeps every live server, so an
// explicitly-set inherited -L is a usage error (exit 2) naming the flag.
func TestCronTickRejectsServerFlag(t *testing.T) {
	stubCronDir(t)
	_, _, err := runCronCmd(t, "-L", "work", "tick")
	if err == nil {
		t.Fatal("tick -L work: err = nil, want a usage error")
	}
	if code := exitCode(err); code != exitUsage {
		t.Errorf("tick -L work: exit code = %d, want %d", code, exitUsage)
	}
	if !strings.Contains(err.Error(), "--server") {
		t.Errorf("err = %v, want the rejection naming --server", err)
	}
}

func TestCronTargetServerHelp(t *testing.T) {
	stdout, _, err := runCronCmd(t, "add", "--help")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"--target-server home", "{server} is the target's tmux server", "tmux server the target lives on at fire time"} {
		if !strings.Contains(stdout, want) {
			t.Errorf("add help missing %q", want)
		}
	}
	if !strings.Contains(newCronCmd().Long, "{server} is the tmux server the target lives on") {
		t.Errorf("family help missing the target server meaning of {server}")
	}
}
