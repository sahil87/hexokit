package main

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rk/internal/agentcontext"
	"rk/internal/tmux"
)

func setContextPaneReader(t *testing.T, read func(context.Context, string, string) (tmux.PaneFacts, error)) {
	t.Helper()
	originalPane, originalTMUX := contextPaneFactsFn, ownTabOriginalTMUXFn
	t.Cleanup(func() {
		contextPaneFactsFn, ownTabOriginalTMUXFn = originalPane, originalTMUX
	})
	contextPaneFactsFn = read
	ownTabOriginalTMUXFn = func() string { return "/tmp/tmux-1000/note-test,132,0" }
}

func TestContextFactsOmitUnknownPane(t *testing.T) {
	setContextPaneReader(t, func(context.Context, string, string) (tmux.PaneFacts, error) {
		t.Fatal("called tmux without a usable caller pane")
		return tmux.PaneFacts{}, nil
	})
	for _, pane := range []string{"", "-t", "%5"} {
		t.Setenv("TMUX_PANE", pane)
		if pane == "%5" {
			ownTabOriginalTMUXFn = func() string { return "" }
		}
		var got agentcontext.Facts
		readContextPane(t.Context(), &got, newSinkWriters(&bytes.Buffer{}, &bytes.Buffer{}))
		if got.Agent != "" || got.AgentSession != "" || got.Transcript != "" {
			t.Errorf("pane %q populated facts: %+v", pane, got)
		}
	}
}

func TestContextFactsLivePane(t *testing.T) {
	const ref = "6f0d9e2a-1c3b-4f7e-9a2d-8b5c4e1f0a37"
	dir := isolateContextHome(t)
	t.Setenv("TMUX_PANE", "%5")
	root := t.TempDir()
	t.Setenv("CODEX_HOME", root)
	path := filepath.Join(root, "sessions", "2026", "12", "05", "rollout-t-"+ref+".jsonl")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("private transcript"), 0o600); err != nil {
		t.Fatal(err)
	}
	setContextPaneReader(t, func(ctx context.Context, pane, server string) (tmux.PaneFacts, error) {
		_, hasDeadline := ctx.Deadline()
		if pane != "%5" || server != "note-test" || !hasDeadline {
			t.Errorf("pane read: %q %q (deadline %v)", pane, server, hasDeadline)
		}
		return tmux.PaneFacts{AgentProvider: "codex", AgentSessionRef: ref}, nil
	})
	var got agentcontext.Facts
	readContextPane(t.Context(), &got, newSinkWriters(&bytes.Buffer{}, &bytes.Buffer{}))
	if got.Agent != "codex" || got.AgentSession != "codex:"+ref || got.Transcript != path {
		t.Fatalf("pane facts = %+v", got)
	}
	out, stderr, code := runContextTest(t, strings.NewReader("handoff"), "save")
	doc, err := agentcontext.Load(dir, strings.TrimSpace(out), nil)
	if code != 0 || err != nil || !bytes.Contains(doc.Data, []byte("transcript: "+path+"\n")) ||
		!bytes.Contains(doc.Data, []byte("agent_session: codex:"+ref+"\n")) ||
		bytes.Contains(doc.Data, []byte("private transcript")) {
		t.Fatalf("save stdout = %q, stderr = %q, exit %d, load = %q, %v", out, stderr, code, doc.Data, err)
	}
}

func TestContextFactsOpenCodeDoesNotExport(t *testing.T) {
	t.Setenv("TMUX_PANE", "%5")
	state := t.TempDir()
	t.Setenv("XDG_STATE_HOME", state)
	t.Setenv("PATH", t.TempDir())
	setContextPaneReader(t, func(context.Context, string, string) (tmux.PaneFacts, error) {
		return tmux.PaneFacts{AgentProvider: "opencode", AgentSessionRef: "ses_note123"}, nil
	})
	var got agentcontext.Facts
	readContextPane(t.Context(), &got, newSinkWriters(&bytes.Buffer{}, &bytes.Buffer{}))
	if got.Agent != "opencode" || got.AgentSession != "opencode:ses_note123" || got.Transcript != "" {
		t.Fatalf("pane facts = %+v", got)
	}
	if _, err := os.Stat(filepath.Join(state, "hexokit", "opencode-export")); !os.IsNotExist(err) {
		t.Fatalf("opencode export was attempted: %v", err)
	}
}

func TestContextFactsGit(t *testing.T) {
	main, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	linked := filepath.Join(t.TempDir(), "linked")
	tabNewGitDo(t, main, "init", "-b", "unborn")

	var stderr bytes.Buffer
	sink := newSinkWriters(&bytes.Buffer{}, &stderr)
	facts := agentcontext.Facts{CWD: main}
	readContextGit(t.Context(), &facts, sink)
	if facts.Repo != main || facts.Branch != "unborn" || facts.Head != "" {
		t.Errorf("unborn facts = %+v", facts)
	}
	tabNewGitDo(t, main, "-c", "commit.gpgSign=false", "commit", "--allow-empty", "-m", "seed")
	tabNewGitDo(t, main, "worktree", "add", "-b", "topic/note", linked)
	if err := os.WriteFile(filepath.Join(linked, "HEAD"), []byte("untracked path"), 0o600); err != nil {
		t.Fatal(err)
	}
	facts = agentcontext.Facts{CWD: linked}
	stderr.Reset()
	readContextGit(t.Context(), &facts, sink)
	if facts.Repo != main || facts.Branch != "topic/note" || len(facts.Head) != 40 || stderr.Len() != 0 {
		t.Errorf("linked facts = %+v, stderr = %q", facts, stderr.String())
	}
	head := facts.Head
	tabNewGitDo(t, linked, "checkout", "--detach")
	facts = agentcontext.Facts{CWD: linked}
	readContextGit(t.Context(), &facts, sink)
	if facts.Repo != main || facts.Branch != "" || facts.Head != head {
		t.Errorf("detached facts = %+v", facts)
	}
}

func TestContextFactsFailedReads(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("TMUX_PANE", "%5")
	t.Setenv("PATH", t.TempDir())
	setContextPaneReader(t, func(context.Context, string, string) (tmux.PaneFacts, error) {
		return tmux.PaneFacts{}, errors.New("pane disconnected")
	})
	var stderr bytes.Buffer
	facts := saveContextFacts(t.Context(), newSinkWriters(&bytes.Buffer{}, &stderr))
	if facts.CWD == "" || facts.Agent != "" || facts.AgentSession != "" || facts.Transcript != "" ||
		facts.Repo != "" || facts.Branch != "" || facts.Head != "" {
		t.Errorf("facts after failed reads = %+v", facts)
	}
	if output := stderr.String(); !strings.Contains(output, "pane disconnected") || !strings.Contains(output, "git revision capture skipped") {
		t.Errorf("stderr = %q", output)
	}
}
