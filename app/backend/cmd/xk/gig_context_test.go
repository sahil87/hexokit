package main

import (
	"encoding/json"
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"hexokit/internal/testutil"
	"hexokit/internal/tmux"
)

// gigCtxServer is an isolated tmux server for the hook tests: one session
// "grp" with a window "tab", on a private socket label. The hook is pointed at
// it through tmux.OriginalTMUX and $TMUX_PANE, exactly as gig runs it from a
// pane (the live user server is never touched).
type gigCtxServer struct {
	label, socket, pane string
}

func startGigCtxServer(t *testing.T) gigCtxServer {
	t.Helper()
	label := fmt.Sprintf("rk-test-gigctx-%d", time.Now().UnixNano())
	run := func(args ...string) string {
		t.Helper()
		out, err := exec.Command("tmux", append([]string{"-L", label, "-f", "/dev/null"}, args...)...).Output()
		if err != nil {
			t.Fatalf("tmux %v: %v", args, err)
		}
		return strings.TrimSpace(string(out))
	}
	run("new-session", "-d", "-s", "grp", "-n", "tab", "sleep 300")
	t.Cleanup(func() { _ = exec.Command("tmux", "-L", label, "kill-server").Run() })
	return gigCtxServer{
		label:  label,
		socket: run("display-message", "-p", "-t", "grp:", "#{socket_path}"),
		pane:   run("list-panes", "-t", "grp:", "-F", "#{pane_id}"),
	}
}

func (s gigCtxServer) set(t *testing.T, args ...string) {
	t.Helper()
	if err := exec.Command("tmux", append([]string{"-L", s.label}, args...)...).Run(); err != nil {
		t.Fatalf("tmux %v: %v", args, err)
	}
}

// inside points the hook at the server's pane the way a pane's environment does.
func (s gigCtxServer) inside(t *testing.T) {
	t.Helper()
	orig := tmux.OriginalTMUX
	tmux.OriginalTMUX = s.socket + ",12345,0"
	t.Cleanup(func() { tmux.OriginalTMUX = orig })
	t.Setenv("TMUX_PANE", s.pane)
}

func execGigContext(t *testing.T) string {
	t.Helper()
	stdout, _, err := runRootArgs(t, "gig-context")
	if err != nil {
		t.Fatalf("rk gig-context = %v, want exit 0", err)
	}
	return stdout
}

func answer(t *testing.T, stdout string) (preset, source string) {
	t.Helper()
	if strings.Count(strings.TrimRight(stdout, "\n"), "\n") != 0 {
		t.Fatalf("stdout = %q, want exactly one JSON line", stdout)
	}
	var doc struct {
		Preset string `json:"preset"`
		Source string `json:"source"`
	}
	if err := json.Unmarshal([]byte(stdout), &doc); err != nil {
		t.Fatalf("stdout %q is not the hook answer: %v", stdout, err)
	}
	return doc.Preset, doc.Source
}

func TestGigContextIsHidden(t *testing.T) {
	c, _, err := newRootCmd().Find([]string{"gig-context"})
	if err != nil || c == nil || c.Name() != "gig-context" {
		t.Fatalf("rootCmd has no gig-context command: %v", err)
	}
	if !c.Hidden {
		t.Error("gig-context must be hidden")
	}
}

func TestGigContextPrecedenceTabGroupWorkspace(t *testing.T) {
	srv := startGigCtxServer(t)
	srv.inside(t)
	srv.set(t, "set-option", "-s", "@rk_srv_agent_preset", "workspace-preset")

	srv.set(t, "set-option", "-t", "=grp:", "@rk_ses_agent_preset", "group-preset")
	srv.set(t, "set-option", "-w", "-t", "grp:tab", "@rk_win_agent_preset", "claude-codex")
	if p, src := answer(t, execGigContext(t)); p != "claude-codex" || src != "tab tab" {
		t.Errorf("all three set: (%q, %q), want the tab's (claude-codex, \"tab tab\")", p, src)
	}

	srv.set(t, "set-option", "-w", "-u", "-t", "grp:tab", "@rk_win_agent_preset")
	if p, src := answer(t, execGigContext(t)); p != "group-preset" || src != "group grp" {
		t.Errorf("tab unset: (%q, %q), want (group-preset, \"group grp\")", p, src)
	}

	srv.set(t, "set-option", "-u", "-t", "=grp:", "@rk_ses_agent_preset")
	p, src := answer(t, execGigContext(t))
	if p != "workspace-preset" || src != "workspace "+filepath.Base(srv.socket) {
		t.Errorf("only the workspace set: (%q, %q), want (workspace-preset, \"workspace %s\")", p, src, filepath.Base(srv.socket))
	}
}

func TestGigContextSilentWhenNothingIsSet(t *testing.T) {
	srv := startGigCtxServer(t)
	srv.inside(t)
	if out := execGigContext(t); out != "" {
		t.Errorf("stdout = %q, want nothing", out)
	}
}

func TestGigContextSilentOutsideTmux(t *testing.T) {
	srv := startGigCtxServer(t)
	srv.set(t, "set-option", "-s", "@rk_srv_agent_preset", "workspace-preset")

	t.Run("no TMUX_PANE", func(t *testing.T) {
		srv.inside(t)
		t.Setenv("TMUX_PANE", "")
		if out := execGigContext(t); out != "" {
			t.Errorf("stdout = %q, want nothing outside tmux", out)
		}
	})
	t.Run("no TMUX", func(t *testing.T) {
		srv.inside(t)
		tmux.OriginalTMUX = ""
		if out := execGigContext(t); out != "" {
			t.Errorf("stdout = %q, want nothing without $TMUX", out)
		}
	})
}

func TestGigContextSkipsAnInvalidStoredName(t *testing.T) {
	srv := startGigCtxServer(t)
	srv.inside(t)
	srv.set(t, "set-option", "-t", "=grp:", "@rk_ses_agent_preset", "group-preset")
	srv.set(t, "set-option", "-w", "-t", "grp:tab", "@rk_win_agent_preset", "a;b")
	if p, src := answer(t, execGigContext(t)); p != "group-preset" || src != "group grp" {
		t.Errorf("(%q, %q), want the invalid tab value skipped for the group's", p, src)
	}

	srv.set(t, "set-option", "-t", "=grp:", "@rk_ses_agent_preset", "--evil")
	if out := execGigContext(t); out != "" {
		t.Errorf("stdout = %q, want nothing when every stored value is invalid", out)
	}
}

func TestGigContextNoneMarksTheBuiltinAtEveryScope(t *testing.T) {
	srv := startGigCtxServer(t)
	srv.inside(t)
	srv.set(t, "set-option", "-s", "@rk_srv_agent_preset", "none")
	srv.set(t, "set-option", "-t", "=grp:", "@rk_ses_agent_preset", "none")
	srv.set(t, "set-option", "-w", "-t", "grp:tab", "@rk_win_agent_preset", "none")

	for _, source := range []string{"tab tab", "group grp", "workspace " + filepath.Base(srv.socket)} {
		want := fmt.Sprintf(`{"builtin":true,"source":%q}`+"\n", source)
		if out := execGigContext(t); out != want {
			t.Errorf("stdout = %q, want %q", out, want)
		}
		switch source {
		case "tab tab":
			srv.set(t, "set-option", "-w", "-u", "-t", "grp:tab", "@rk_win_agent_preset")
		case "group grp":
			srv.set(t, "set-option", "-u", "-t", "=grp:", "@rk_ses_agent_preset")
		}
	}
}

func TestGigContextNamedPresetKeepsItsWireShape(t *testing.T) {
	srv := startGigCtxServer(t)
	srv.inside(t)
	srv.set(t, "set-option", "-w", "-t", "grp:tab", "@rk_win_agent_preset", "mine")
	if out, want := execGigContext(t), `{"preset":"mine","source":"tab tab"}`+"\n"; out != want {
		t.Errorf("stdout = %q, want %q", out, want)
	}
}

func TestGigContextSilentWhenThePaneIsGone(t *testing.T) {
	srv := startGigCtxServer(t)
	srv.inside(t)
	srv.set(t, "set-option", "-s", "@rk_srv_agent_preset", "workspace-preset")
	t.Setenv("TMUX_PANE", "%9999")
	if out := execGigContext(t); out != "" {
		t.Errorf("stdout = %q, want nothing for a vanished pane", out)
	}
}

// An unreachable tmux, or one that hangs, ends well inside gig's 300 ms limit
// plus slack with no output and exit 0.
func TestGigContextTimeoutPrintsNothing(t *testing.T) {
	dir := t.TempDir()
	testutil.WriteStub(t, dir, "tmux", "#!/bin/sh\nexec sleep 5\n")
	t.Setenv("PATH", dir+":/usr/bin:/bin")
	orig := tmux.OriginalTMUX
	tmux.OriginalTMUX = "/tmp/rk-test-gigctx-hang.sock,1,0"
	t.Cleanup(func() { tmux.OriginalTMUX = orig })
	t.Setenv("TMUX_PANE", "%1")

	start := time.Now()
	out := execGigContext(t)
	if out != "" {
		t.Errorf("stdout = %q, want nothing on a timeout", out)
	}
	if elapsed := time.Since(start); elapsed > 1500*time.Millisecond {
		t.Errorf("took %v; the tmux query must be bounded to ~200ms", elapsed)
	}
}
