package main

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"hexokit/internal/agentcontext"
	"hexokit/internal/hosts"
	"hexokit/internal/testutil"
)

func setContextPaneReader(t *testing.T, read func(context.Context, string, string) (string, string, error)) {
	t.Helper()
	stubLocalSelfIdentity(t, "http://127.0.0.1:6123", hosts.HealthInfo{}, false, "loom2", "")
	originalPane, originalWin, originalTMUX := contextPaneIdentityFn, contextPaneWindowFn, ownTabOriginalTMUXFn
	t.Cleanup(func() {
		contextPaneIdentityFn, contextPaneWindowFn, ownTabOriginalTMUXFn = originalPane, originalWin, originalTMUX
	})
	contextPaneIdentityFn = read
	contextPaneWindowFn = func(context.Context, []string, string) (string, error) { return "@12", nil }
	ownTabOriginalTMUXFn = func() string { return "/tmp/custom-tmux/note.test.sock,132,0" }
}

func TestContextFactsOmitUnknownPane(t *testing.T) {
	setContextPaneReader(t, func(context.Context, string, string) (string, string, error) {
		t.Fatal("called tmux without a usable caller pane")
		return "", "", nil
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
	path := filepath.Join(root, "sessions", "rollout-t-"+ref+".jsonl")
	// The fake gig resolves the codex ref to the rollout path; the file's
	// CONTENT never crosses the seam (gig locates, it never prints).
	testutil.GigOnPath(t, testutil.GigStub{
		ChatPaths: map[string]testutil.GigChatPath{
			"codex:" + ref: {Path: path},
		},
	})
	setContextPaneReader(t, func(ctx context.Context, pane, socket string) (string, string, error) {
		_, hasDeadline := ctx.Deadline()
		if pane != "%5" || socket != "/tmp/custom-tmux/note.test.sock" || !hasDeadline {
			t.Errorf("pane read: %q %q (deadline %v)", pane, socket, hasDeadline)
		}
		return "codex", ref, nil
	})
	var got agentcontext.Facts
	readContextPane(t.Context(), &got, newSinkWriters(&bytes.Buffer{}, &bytes.Buffer{}))
	if got.Agent != "codex" || got.AgentSession != "codex:"+ref || got.Transcript != path {
		t.Fatalf("pane facts = %+v", got)
	}
	out, stderr, code := runContextTest(t, strings.NewReader("handoff"), "save")
	doc, err := agentcontext.Load(dir, strings.TrimSpace(out), nil)
	if code != 0 || err != nil || !bytes.Contains(doc.Data, []byte("transcript: "+path+"\n")) ||
		!bytes.Contains(doc.Data, []byte("agent_session: codex:"+ref+"\n")) {
		t.Fatalf("save stdout = %q, stderr = %q, exit %d, load = %q, %v", out, stderr, code, doc.Data, err)
	}
}

func TestContextFactsOpenCodeDoesNotExport(t *testing.T) {
	t.Setenv("TMUX_PANE", "%5")
	state := t.TempDir()
	t.Setenv("XDG_STATE_HOME", state)
	// The fake gig answers the opencode ref with an EXPORT path: a durable
	// context note must not carry a file that expires within the hour.
	path := filepath.Join(state, "gig", "exports", "ses_note123.jsonl")
	testutil.GigOnPath(t, testutil.GigStub{
		ChatPaths: map[string]testutil.GigChatPath{
			"opencode:ses_note123": {Path: path, Export: true},
		},
	})
	setContextPaneReader(t, func(context.Context, string, string) (string, string, error) {
		return "opencode", "ses_note123", nil
	})
	var stderr bytes.Buffer
	var got agentcontext.Facts
	readContextPane(t.Context(), &got, newSinkWriters(&bytes.Buffer{}, &stderr))
	if got.Agent != "opencode" || got.AgentSession != "opencode:ses_note123" || got.Transcript != "" {
		t.Fatalf("pane facts = %+v", got)
	}
	if stderr.Len() != 0 {
		t.Errorf("an unstamped export printed a note: %q", stderr.String())
	}
}

// TestContextFactsGigMissing: a missing gig never fails the save — the
// transcript fact is skipped with the install hint, and the note still lands.
func TestContextFactsGigMissing(t *testing.T) {
	t.Setenv("TMUX_PANE", "%5")
	t.Setenv("PATH", t.TempDir())
	setContextPaneReader(t, func(context.Context, string, string) (string, string, error) {
		return "claude", "5d80479e-8f25-46cd-a0d4-e51435508a37", nil
	})
	var stderr bytes.Buffer
	var got agentcontext.Facts
	readContextPane(t.Context(), &got, newSinkWriters(&bytes.Buffer{}, &stderr))
	if got.Agent != "claude" || got.AgentSession == "" || got.Transcript != "" {
		t.Fatalf("pane facts = %+v", got)
	}
	if !strings.Contains(stderr.String(), "transcript path capture skipped: gig is required for reading an agent chat") {
		t.Errorf("stderr = %q, want the install-hint skip note", stderr.String())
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
	setContextPaneReader(t, func(context.Context, string, string) (string, string, error) {
		return "", "", errors.New("pane disconnected")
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

func TestContextFactsTabURLWithoutAgentAndWindowError(t *testing.T) {
	dir := isolateContextHome(t)
	t.Setenv("TMUX_PANE", "%5")
	setContextPaneReader(t, func(context.Context, string, string) (string, string, error) {
		return "", "", nil
	})
	ownTabOriginalTMUXFn = func() string { return "/tmp/custom-tmux/hexokit,132,0" }
	stubLocalSelfIdentity(t, "http://127.0.0.1:6123", hosts.HealthInfo{
		Status:       "ok",
		CanonicalURL: "https://hk-loom2.tail1234.ts.net",
	}, true, "loom2", "")

	// Plain shell pane inside tmux (no agent provider) still stamps tab_url.
	out, stderr, code := runContextTest(t, strings.NewReader("plain shell handoff"), "save")
	if code != 0 {
		t.Fatalf("save failed: code=%d stderr=%q", code, stderr)
	}
	id := strings.TrimSpace(out)
	doc, err := agentcontext.Load(dir, id, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(doc.Data, []byte("tab_url: https://hk-loom2.tail1234.ts.net/hexokit/12\n")) {
		t.Errorf("saved note missing tab_url:\n%s", doc.Data)
	}

	// Failing window-ID lookup emits stderr note and still saves without tab_url.
	contextPaneWindowFn = func(context.Context, []string, string) (string, error) {
		return "", errors.New("window lookup failed")
	}
	out, stderr, code = runContextTest(t, strings.NewReader("fallback handoff"), "save")
	if code != 0 || !strings.Contains(stderr, "tab URL capture skipped") {
		t.Fatalf("code=%d stderr=%q", code, stderr)
	}
	doc, err = agentcontext.Load(dir, strings.TrimSpace(out), nil)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(doc.Data, []byte("tab_url:")) {
		t.Errorf("unexpected tab_url after window lookup failure:\n%s", doc.Data)
	}
}
