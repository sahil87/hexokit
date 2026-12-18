package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"

	"hexokit/internal/riff"
	"hexokit/internal/sessions"
	"hexokit/internal/tmux"
	"hexokit/internal/validate"
)

// Fork endpoint coverage (260806-s4av) — POST /api/windows/{windowId}/fork.
// The endpoint reads NO body: every input (session, agent session ref,
// directory, window name) is derived server-side from one FetchSessions walk, so
// the tests drive it entirely through the mock SessionFetcher + the dedicated
// mock RiffEngine (api/riff_test.go), asserting on the recorded engine Options.

const testForkRef = "5d80479e-8f25-46cd-a0d4-e51435508a37"

// forkSessions builds a one-session/one-window fetch result whose window carries
// the given reconciled agent session identity on its ACTIVE pane (the source of
// truth sessions.ResolveAgentPane rolls up) and whose active pane cwd is `cwd`.
func forkSessions(sessionName, windowID, windowName, provider, ref, cwd string) []sessions.ProjectSession {
	return []sessions.ProjectSession{
		{Name: sessionName, Windows: []tmux.WindowInfo{
			{
				WindowID:        windowID,
				Name:            windowName,
				WorktreePath:    cwd,
				IsActiveWindow:  true,
				AgentProvider:   provider,
				AgentSessionRef: ref,
				Panes: []tmux.PaneInfo{
					{PaneID: "%1", IsActive: true, Cwd: cwd, AgentProvider: provider, AgentSessionRef: ref},
				},
			},
		}},
	}
}

// postFork issues the fork POST against a router wired with the given fetcher and
// engine. The path segment is percent-encoded like a real client's ('@' → %40).
func postFork(t *testing.T, sf SessionFetcher, engine RiffEngine, windowID string) *httptest.ResponseRecorder {
	t.Helper()
	router := newTestRouterWithRiff(t, sf, &mockTmuxOps{}, engine)
	req := httptest.NewRequest(http.MethodPost, "/api/windows/"+strings.Replace(windowID, "@", "%40", 1)+"/fork?server=work", nil)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	return rec
}

// TestForkSuccess: a claude-chat window in a git repo returns 200 with riff's
// result shape, and every engine input is DERIVED (checkout mode, the owning
// session, the pane's cwd, the resolved uuid, `<windowName>-fork`).
func TestForkSuccess(t *testing.T) {
	repo := gitRepoDir(t)
	sf := &mockSessionFetcher{result: forkSessions("dev", "@7", "feature-work", "claude", testForkRef, repo)}
	engine := &mockRiffEngine{result: riff.Result{
		Server:     "work",
		Session:    "dev",
		WindowName: "feature-work-fork",
		WindowID:   "@9",
	}}

	rec := postFork(t, sf, engine, "@7")

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body=%s", rec.Code, rec.Body.String())
	}
	if !engine.called {
		t.Fatal("engine.Spawn was not called")
	}
	got := engine.gotOpts
	if got.Where != "checkout" {
		t.Errorf("engine Where = %q, want checkout (a fork is same-worktree)", got.Where)
	}
	if got.Server != "work" {
		t.Errorf("engine Server = %q, want work", got.Server)
	}
	if got.Session != "dev" {
		t.Errorf("engine Session = %q, want the source window's owning session dev", got.Session)
	}
	if got.RepoRoot != repo {
		t.Errorf("engine RepoRoot = %q, want the pane cwd %q", got.RepoRoot, repo)
	}
	if got.Chat != "claude:"+testForkRef {
		t.Errorf("engine Chat = %q, want the composed reference claude:%s", got.Chat, testForkRef)
	}
	if got.ChatMode != riff.ChatFork {
		t.Errorf("engine ChatMode = %q, want fork", got.ChatMode)
	}
	if got.WindowNameBase != "feature-work-fork" {
		t.Errorf("engine WindowNameBase = %q, want feature-work-fork", got.WindowNameBase)
	}
	// A fork never creates a worktree and never carries a role (the default session role).
	if got.WorktreeName != "" || got.Role != "" || got.Task != "" || got.RiffPreset != "" {
		t.Errorf("engine got unexpected spawn-shaping inputs: %+v", got)
	}

	var body map[string]string
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("unmarshal body: %v", err)
	}
	if body["server"] != "work" || body["session"] != "dev" || body["window"] != "feature-work-fork" || body["windowId"] != "@9" {
		t.Errorf("response = %v, want the engine result's {server, session, window, windowId}", body)
	}
}

// TestForkRootsAtPaneCwdNotGitRoot: a pane cwd inside a repo SUBDIRECTORY reaches
// the engine verbatim. Claude keys its transcript store by the exact cwd, so
// rooting the fork at the walked-up git root would break `--resume` for every
// agent working below the repo root (verified empirically 2026-08-06). The
// git-root walk is only the not-a-repo gate — TestForkNonRepoCwd covers that half.
func TestForkRootsAtPaneCwdNotGitRoot(t *testing.T) {
	repo := gitRepoDir(t)
	deep := repo + "/app/backend"
	sf := &mockSessionFetcher{result: forkSessions("dev", "@7", "w", "claude", testForkRef, deep)}
	engine := &mockRiffEngine{result: riff.Result{Server: "work", Session: "dev", WindowName: "w-fork", WindowID: "@9"}}

	rec := postFork(t, sf, engine, "@7")

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body=%s", rec.Code, rec.Body.String())
	}
	if engine.gotOpts.RepoRoot != deep {
		t.Errorf("engine RepoRoot = %q, want the pane cwd %q verbatim (NOT the walked-up root %q)", engine.gotOpts.RepoRoot, deep, repo)
	}
}

// TestForkInvalidWindowID: a malformed {windowId} is a 400 before any resolve.
func TestForkInvalidWindowID(t *testing.T) {
	engine := &mockRiffEngine{}
	rec := postFork(t, &mockSessionFetcher{}, engine, "notawindow")

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400; body=%s", rec.Code, rec.Body.String())
	}
	if engine.called {
		t.Error("engine.Spawn was called for a malformed window id")
	}
}

// TestForkWindowNotFound: a well-formed id matching no live window is a 404
// (distinct from the FetchSessions-fault 500 below).
func TestForkWindowNotFound(t *testing.T) {
	sf := &mockSessionFetcher{result: forkSessions("dev", "@7", "w", "claude", testForkRef, gitRepoDir(t))}
	engine := &mockRiffEngine{}

	rec := postFork(t, sf, engine, "@99")

	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404; body=%s", rec.Code, rec.Body.String())
	}
	if engine.called {
		t.Error("engine.Spawn was called for an absent window")
	}
}

// TestForkNoAgentSession: a plain shell window (no reconciled
// @rk_pane_agent_session) is a 404 — there is no conversation to fork.
func TestForkNoAgentSession(t *testing.T) {
	sf := &mockSessionFetcher{result: forkSessions("dev", "@7", "w", "", "", gitRepoDir(t))}
	engine := &mockRiffEngine{}

	rec := postFork(t, sf, engine, "@7")

	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404; body=%s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "no agent session") {
		t.Errorf("body = %q, want the no-agent-session message", rec.Body.String())
	}
	if engine.called {
		t.Error("engine.Spawn was called for a window with no agent session")
	}
}

// TestForkUnsupportedProvider: a well-formed but non-forkable provider is a 404
// with a message DISTINCT from the no-agent-session case (the window has an
// agent session, just not one --fork-session applies to).
func TestForkUnsupportedProvider(t *testing.T) {
	sf := &mockSessionFetcher{result: forkSessions("dev", "@7", "w", "gemini", testForkRef, gitRepoDir(t))}
	engine := &mockRiffEngine{}

	rec := postFork(t, sf, engine, "@7")

	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404; body=%s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	if !strings.Contains(body, "gemini") || strings.Contains(body, "no agent session") {
		t.Errorf("body = %q, want a provider-specific message distinct from the no-agent-session one", body)
	}
	if engine.called {
		t.Error("engine.Spawn was called for a non-claude provider")
	}
}

// TestForkMalformedRef: a reconciled ref failing the strict UUID shape is a
// 404-class result and NEVER reaches the engine — the gate that keeps
// shell-significant input out of the launcher string (Constitution I).
// TestForkMalformedRef: a ref failing the provider-agnostic floor is a 404
// before the engine runs; a floor-passing ref whose shape a particular CLI
// would refuse (a non-UUID, an uppercase id) is NOT the server's to judge —
// gig enforces each CLI's own chat.id grammar at the spawn.
func TestForkMalformedRef(t *testing.T) {
	t.Run("floor-failing refs are 404 before the engine", func(t *testing.T) {
		for _, ref := range []string{
			"",
			"../../etc/passwd",
			"foo; rm -rf /",
			testForkRef + " --dangerously-skip-permissions", // trailing content
			testForkRef + ";rm",
		} {
			sf := &mockSessionFetcher{result: forkSessions("dev", "@7", "w", "claude", ref, gitRepoDir(t))}
			engine := &mockRiffEngine{}

			rec := postFork(t, sf, engine, "@7")

			if rec.Code != http.StatusNotFound {
				t.Fatalf("status = %d, want 404 for ref %q; body=%s", rec.Code, ref, rec.Body.String())
			}
			if engine.called {
				t.Errorf("engine.Spawn was called with a floor-failing ref %q", ref)
			}
		}
	})

	t.Run("floor-passing refs reach the engine for gig's grammar check", func(t *testing.T) {
		for _, ref := range []string{
			"not-a-uuid",
			"5D80479E-8F25-46CD-A0D4-E51435508A37", // uppercase: codex's grammar accepts it
		} {
			sf := &mockSessionFetcher{result: forkSessions("dev", "@7", "w", "claude", ref, gitRepoDir(t))}
			engine := &mockRiffEngine{}

			rec := postFork(t, sf, engine, "@7")

			if rec.Code != http.StatusOK {
				t.Fatalf("status = %d, want 200 for ref %q (gig's grammar is the spawn's check); body=%s", rec.Code, ref, rec.Body.String())
			}
			if !engine.called || engine.gotOpts.Chat != "claude:"+ref {
				t.Errorf("engine.Spawn = called %v chat %q, want the composed reference for %q", engine.called, engine.gotOpts.Chat, ref)
			}
		}
	})
}

// TestForkNonRepoCwd: a window whose cwd is not inside a git repo is a 400 naming
// the offending directory, with nothing created.
func TestForkNonRepoCwd(t *testing.T) {
	nonRepo := t.TempDir()
	sf := &mockSessionFetcher{result: forkSessions("dev", "@7", "w", "claude", testForkRef, nonRepo)}
	engine := &mockRiffEngine{}

	rec := postFork(t, sf, engine, "@7")

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400; body=%s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), nonRepo) {
		t.Errorf("body = %q, want it to name the non-repo cwd %q", rec.Body.String(), nonRepo)
	}
	if engine.called {
		t.Error("engine.Spawn was called for a non-repo cwd")
	}
}

// TestForkSessionsFetchError: a FetchSessions fault is an infrastructure 500,
// NOT a "no agent session" 404 — the split that keeps a transient tmux fault
// from being misreported (mirrors the transcript-read routes).
func TestForkSessionsFetchError(t *testing.T) {
	sf := &mockSessionFetcher{err: errors.New("tmux: connection refused")}
	engine := &mockRiffEngine{}

	rec := postFork(t, sf, engine, "@7")

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500; body=%s", rec.Code, rec.Body.String())
	}
	if engine.called {
		t.Error("engine.Spawn was called after a FetchSessions fault")
	}
}

// TestForkEngineNotConfigured: an unwired RiffEngine is a server
// misconfiguration (500), not a client fault — the riff handler's nil-safe
// pattern. NewTestRouter (no engine) is the vehicle.
func TestForkEngineNotConfigured(t *testing.T) {
	repo := gitRepoDir(t)
	sf := &mockSessionFetcher{result: forkSessions("dev", "@7", "w", "claude", testForkRef, repo)}
	router := newTestRouterWithRiff(t, sf, &mockTmuxOps{}, nil)
	req := httptest.NewRequest(http.MethodPost, "/api/windows/%407/fork?server=work", nil)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500; body=%s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "Riff engine not configured") {
		t.Errorf("body = %q, want the unwired-engine message", rec.Body.String())
	}
}

// TestForkEngineErrorMapping: engine failures map exactly as riff's do —
// ExitValidation → 400, everything else → 500.
func TestForkEngineErrorMapping(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want int
	}{
		{name: "validation error → 400", err: riff.ValidationErr("bad input"), want: http.StatusBadRequest},
		{name: "subprocess error → 500", err: riff.SubprocessErr("tmux new-window failed"), want: http.StatusInternalServerError},
		{name: "plain error → 500", err: errors.New("boom"), want: http.StatusInternalServerError},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			repo := gitRepoDir(t)
			sf := &mockSessionFetcher{result: forkSessions("dev", "@7", "w", "claude", testForkRef, repo)}
			engine := &mockRiffEngine{err: tc.err}

			rec := postFork(t, sf, engine, "@7")

			if rec.Code != tc.want {
				t.Fatalf("status = %d, want %d; body=%s", rec.Code, tc.want, rec.Body.String())
			}
		})
	}
}

func TestForkCodexSuccess(t *testing.T) {
	repo := gitRepoDir(t)
	sf := &mockSessionFetcher{result: forkSessions("dev", "@7", "codex-work", "codex", testForkRef, repo)}
	engine := &mockRiffEngine{}
	rec := postFork(t, sf, engine, "@7")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d; body=%s", rec.Code, rec.Body.String())
	}
	if engine.gotOpts.Chat != "codex:"+testForkRef || engine.gotOpts.ChatMode != riff.ChatFork || engine.gotOpts.RepoRoot != repo || engine.gotOpts.Where != "checkout" {
		t.Fatalf("unexpected fork options: %+v", engine.gotOpts)
	}
}

func TestForkUsesResolvedAgentPaneDirectory(t *testing.T) {
	for _, provider := range []string{"claude", "codex"} {
		for _, cwdKind := range []string{"repo", "outside repo", "missing"} {
			t.Run(provider+"/"+cwdKind, func(t *testing.T) {
				repo := gitRepoDir(t)
				agentCwd := repo + "/app/backend"
				wantStatus := http.StatusOK
				switch cwdKind {
				case "outside repo":
					agentCwd = t.TempDir()
					wantStatus = http.StatusBadRequest
				case "missing":
					agentCwd = ""
					wantStatus = http.StatusBadRequest
				}
				sess := forkSessions("dev", "@7", "work", provider, testForkRef, repo)
				sess[0].Windows[0].Panes = []tmux.PaneInfo{
					{PaneID: "%1", IsActive: true, Cwd: repo},
					{PaneID: "%2", Cwd: agentCwd, AgentProvider: provider, AgentSessionRef: testForkRef},
				}
				engine := &mockRiffEngine{}
				rec := postFork(t, &mockSessionFetcher{result: sess}, engine, "@7")
				if rec.Code != wantStatus {
					t.Fatalf("status = %d, want %d; body=%s", rec.Code, wantStatus, rec.Body.String())
				}
				if wantStatus != http.StatusOK {
					if engine.called {
						t.Fatal("spawn called without a valid agent directory")
					}
					return
				}
				if engine.gotOpts.RepoRoot != agentCwd || engine.gotOpts.Chat != provider+":"+testForkRef || engine.gotOpts.ChatMode != riff.ChatFork {
					t.Fatalf("fork inputs must all come from the agent pane: %+v", engine.gotOpts)
				}
			})
		}
	}
}

// postForkWhere is postFork with an explicit `where` query value.
func postForkWhere(t *testing.T, sf SessionFetcher, engine RiffEngine, windowID, where string) *httptest.ResponseRecorder {
	t.Helper()
	router := newTestRouterWithRiff(t, sf, &mockTmuxOps{}, engine)
	req := httptest.NewRequest(http.MethodPost, "/api/windows/"+strings.Replace(windowID, "@", "%40", 1)+"/fork?server=work&where="+where, nil)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	return rec
}

// stubForkHead replaces resolveHeadCommit for one test, recording the directory it
// was asked about.
func stubForkHead(t *testing.T, sha string, err error) *string {
	t.Helper()
	var gotDir string
	orig := resolveHeadCommit
	resolveHeadCommit = func(_ context.Context, dir string) (string, error) {
		gotDir = dir
		return sha, err
	}
	t.Cleanup(func() { resolveHeadCommit = orig })
	return &gotDir
}

const testForkHead = "3c51d2991ad5f1b1e1e375ecf09b9a8ae175e946"

// TestForkWorktreeMode: where=worktree asks the engine for a NEW worktree whose
// branch starts at the source checkout's HEAD, run from the source's git root,
// and rooted at the pane's repo-relative subdirectory — while the conversation
// inputs (provider, ref, window name, session) stay those of a checkout fork.
// The engine's worktree path is echoed in the response.
func TestForkWorktreeMode(t *testing.T) {
	repo := gitRepoDir(t)
	deep := filepath.Join(repo, "app", "backend")
	gotDir := stubForkHead(t, testForkHead, nil)
	sf := &mockSessionFetcher{result: forkSessions("dev", "@7", "feature-work", "codex", testForkRef, deep)}
	engine := &mockRiffEngine{result: riff.Result{
		Server:       "work",
		Session:      "dev",
		WindowName:   "feature-work-fork",
		WindowID:     "@9",
		WorktreePath: "/tmp/repo.worktrees/smart-dugong",
	}}

	rec := postForkWhere(t, sf, engine, "@7", "worktree")

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body=%s", rec.Code, rec.Body.String())
	}
	got := engine.gotOpts
	if got.Where != "worktree" {
		t.Errorf("engine Where = %q, want worktree", got.Where)
	}
	if got.RepoRoot != repo {
		t.Errorf("engine RepoRoot = %q, want the git root %q (wt runs from the source checkout)", got.RepoRoot, repo)
	}
	if *gotDir != repo {
		t.Errorf("HEAD resolved in %q, want the source git root %q", *gotDir, repo)
	}
	if got.WorktreeBase != testForkHead {
		t.Errorf("engine WorktreeBase = %q, want the source HEAD %q", got.WorktreeBase, testForkHead)
	}
	if got.WorktreeSubdir != filepath.Join("app", "backend") {
		t.Errorf("engine WorktreeSubdir = %q, want app/backend", got.WorktreeSubdir)
	}
	if got.Chat != "codex:"+testForkRef || got.ChatMode != riff.ChatFork || got.WindowNameBase != "feature-work-fork" || got.Session != "dev" {
		t.Errorf("conversation inputs drifted from a checkout fork: %+v", got)
	}
	if got.WorktreeName != "" {
		t.Errorf("engine WorktreeName = %q, want empty (wt generates the name + branch)", got.WorktreeName)
	}

	var body map[string]string
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("unmarshal body: %v", err)
	}
	if body["windowId"] != "@9" || body["worktreePath"] != "/tmp/repo.worktrees/smart-dugong" {
		t.Errorf("response = %v, want windowId @9 + the engine's worktreePath", body)
	}
}

// TestForkWorktreeAtRepoRoot: a pane at the git root carries no subdir ("."),
// which the engine treats as the worktree root.
func TestForkWorktreeAtRepoRoot(t *testing.T) {
	repo := gitRepoDir(t)
	stubForkHead(t, testForkHead, nil)
	sf := &mockSessionFetcher{result: forkSessions("dev", "@7", "w", "claude", testForkRef, repo)}
	engine := &mockRiffEngine{result: riff.Result{WindowID: "@9"}}

	rec := postForkWhere(t, sf, engine, "@7", "worktree")

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body=%s", rec.Code, rec.Body.String())
	}
	if s := engine.gotOpts.WorktreeSubdir; s != "." && s != "" {
		t.Errorf("engine WorktreeSubdir = %q, want the root (\".\")", s)
	}
}

// TestForkCheckoutOmitsWorktreeInputs: the default (and explicit where=checkout)
// fork never resolves HEAD and sends no worktree inputs — today's contract.
func TestForkCheckoutOmitsWorktreeInputs(t *testing.T) {
	for _, where := range []string{"", "checkout"} {
		t.Run("where="+where, func(t *testing.T) {
			repo := gitRepoDir(t)
			gotDir := stubForkHead(t, testForkHead, nil)
			sf := &mockSessionFetcher{result: forkSessions("dev", "@7", "w", "claude", testForkRef, repo)}
			engine := &mockRiffEngine{result: riff.Result{WindowID: "@9"}}

			rec := postForkWhere(t, sf, engine, "@7", where)

			if rec.Code != http.StatusOK {
				t.Fatalf("status = %d, want 200; body=%s", rec.Code, rec.Body.String())
			}
			got := engine.gotOpts
			if got.Where != "checkout" || got.WorktreeBase != "" || got.WorktreeSubdir != "" {
				t.Errorf("checkout fork carried worktree inputs: %+v", got)
			}
			if *gotDir != "" {
				t.Errorf("checkout fork resolved HEAD in %q; it must not", *gotDir)
			}
			if strings.Contains(rec.Body.String(), "worktreePath") {
				t.Errorf("checkout response carries worktreePath: %s", rec.Body.String())
			}
		})
	}
}

// TestForkInvalidWhere: an unknown where is a 400 before anything resolves.
func TestForkInvalidWhere(t *testing.T) {
	sf := &mockSessionFetcher{result: forkSessions("dev", "@7", "w", "claude", testForkRef, gitRepoDir(t))}
	engine := &mockRiffEngine{}

	rec := postForkWhere(t, sf, engine, "@7", "elsewhere")

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400; body=%s", rec.Code, rec.Body.String())
	}
	if engine.called {
		t.Error("engine.Spawn was called on an invalid where")
	}
}

// TestForkWorktreeHeadFailure: an unresolvable HEAD (e.g. a repo with no
// commits) is a 500 and creates nothing.
func TestForkWorktreeHeadFailure(t *testing.T) {
	stubForkHead(t, "", errors.New("no HEAD"))
	sf := &mockSessionFetcher{result: forkSessions("dev", "@7", "w", "claude", testForkRef, gitRepoDir(t))}
	engine := &mockRiffEngine{}

	rec := postForkWhere(t, sf, engine, "@7", "worktree")

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500; body=%s", rec.Code, rec.Body.String())
	}
	if engine.called {
		t.Error("engine.Spawn was called after the HEAD resolve failed")
	}
}

// TestForkHeadCommitRealRepo: the production resolver reads a real checkout's
// HEAD as a full SHA.
func TestForkHeadCommitRealRepo(t *testing.T) {
	dir := t.TempDir()
	for _, argv := range [][]string{
		{"init", "-q"},
		{"-c", "user.email=t@t", "-c", "user.name=t", "commit", "-q", "--allow-empty", "-m", "init"},
	} {
		if out, err := exec.Command("git", append([]string{"-C", dir}, argv...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", argv, err, out)
		}
	}
	want, err := exec.Command("git", "-C", dir, "rev-parse", "HEAD").Output()
	if err != nil {
		t.Fatal(err)
	}
	got, err := resolveHeadCommit(context.Background(), dir)
	if err != nil {
		t.Fatalf("resolveHeadCommit: %v", err)
	}
	if got != strings.TrimSpace(string(want)) {
		t.Errorf("resolveHeadCommit = %q, want %q", got, want)
	}
}

func TestForkDetachedQueryParam(t *testing.T) {
	t.Run("detached=true threaded to riff options", func(t *testing.T) {
		repo := gitRepoDir(t)
		sf := &mockSessionFetcher{result: forkSessions("dev", "@7", "w", "claude", testForkRef, repo)}
		engine := &mockRiffEngine{result: riff.Result{Server: "work", Session: "dev", WindowName: "w-fork", WindowID: "@11"}}
		router := newTestRouterWithRiff(t, sf, &mockTmuxOps{}, engine)
		req := httptest.NewRequest(http.MethodPost, "/api/windows/%407/fork?server=work&detached=true", nil)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200; body=%s", rec.Code, rec.Body.String())
		}
		if !engine.gotOpts.Detached {
			t.Error("engine.gotOpts.Detached = false, want true")
		}
	})

	t.Run("invalid detached returns 400 before resolve", func(t *testing.T) {
		sf := &mockSessionFetcher{err: errors.New("should not call FetchSessions")}
		engine := &mockRiffEngine{}
		router := newTestRouterWithRiff(t, sf, &mockTmuxOps{}, engine)
		req := httptest.NewRequest(http.MethodPost, "/api/windows/%407/fork?server=work&detached=maybe", nil)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("status = %d, want 400; body=%s", rec.Code, rec.Body.String())
		}
		if engine.called {
			t.Error("engine.Spawn called on invalid detached param")
		}
	})
}

func TestHandleWindowFork_DaemonRefusedWith403(t *testing.T) {
	sf := &mockSessionFetcher{}
	engine := &mockRiffEngine{}
	router := newTestRouterWithRiff(t, sf, &mockTmuxOps{}, engine)

	req := httptest.NewRequest(http.MethodPost, "/api/windows/%407/fork?server=rk-daemon", nil)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want 403; body=%s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "system workspace") {
		t.Errorf("body = %s, want system workspace message", rec.Body.String())
	}
	if sf.calls != 0 {
		t.Errorf("FetchSessions called %d times, want 0", sf.calls)
	}
	if engine.called {
		t.Error("engine.Spawn called for rk-daemon")
	}
}

func postForkQuery(t *testing.T, sf SessionFetcher, engine RiffEngine, windowID, query string) *httptest.ResponseRecorder {
	t.Helper()
	router := newTestRouterWithRiff(t, sf, &mockTmuxOps{}, engine)
	req := httptest.NewRequest(http.MethodPost, "/api/windows/"+strings.Replace(windowID, "@", "%40", 1)+"/fork?server=work&"+query, nil)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	return rec
}

func TestForkAgentPreset_InvalidCharsetReturns400BeforeFetchSessions(t *testing.T) {
	for _, bad := range []string{"../bad", "--evil", "has space", strings.Repeat("a", 65)} {
		sf := &mockSessionFetcher{err: errors.New("should not call FetchSessions")}
		engine := &mockRiffEngine{}
		rec := postForkQuery(t, sf, engine, "@7", "agent_preset="+url.QueryEscape(bad))
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("bad preset %q: status = %d, want 400; body=%s", bad, rec.Code, rec.Body.String())
		}
		if sf.calls != 0 {
			t.Errorf("bad preset %q: FetchSessions called %d times, want 0", bad, sf.calls)
		}
		if engine.called {
			t.Errorf("bad preset %q: engine.Spawn called", bad)
		}
	}
}

func TestForkAgentPreset_UnknownPresetReturns400BeforeSpawn(t *testing.T) {
	repo := gitRepoDir(t)
	stubAgentPresets(t, []riff.GigPreset{{Name: "claude"}, {Name: "codex"}}, nil)
	sf := &mockSessionFetcher{result: forkSessions("dev", "@7", "w", "claude", testForkRef, repo)}
	engine := &mockRiffEngine{}

	rec := postForkQuery(t, sf, engine, "@7", "agent_preset=no-such-preset")
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400; body=%s", rec.Code, rec.Body.String())
	}
	if engine.called {
		t.Error("engine.Spawn called for unknown preset")
	}
}

func TestForkAgentPreset_NonExportableSourceReturns404(t *testing.T) {
	repo := gitRepoDir(t)
	sf := &mockSessionFetcher{result: forkSessions("dev", "@7", "w", "gemini", testForkRef, repo)}
	engine := &mockRiffEngine{}

	rec := postForkQuery(t, sf, engine, "@7", "agent_preset=codex")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404; body=%s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "gemini") || !strings.Contains(rec.Body.String(), "export") {
		t.Errorf("body = %q, want provider-specific export refusal", rec.Body.String())
	}
	if engine.called {
		t.Error("engine.Spawn called for non-exportable source")
	}
}

func TestForkAuto_WidensToCanExportCLIs(t *testing.T) {
	for _, tc := range []struct {
		provider string
		ref      string
	}{
		{"agy", testForkRef},
		{"opencode", "ses_0123456789abABCDEFGHIJKLMN"},
		{"kimi", "session_" + testForkRef},
		{"copilot", testForkRef},
	} {
		t.Run(tc.provider, func(t *testing.T) {
			repo := gitRepoDir(t)
			sf := &mockSessionFetcher{result: forkSessions("dev", "@7", "tab", tc.provider, tc.ref, repo)}
			engine := &mockRiffEngine{result: riff.Result{
				Server:       "work",
				Session:      "dev",
				WindowName:   "tab-fork",
				WindowID:     "@9",
				TransferMode: riff.TransferModePrompt,
				TargetCLI:    tc.provider,
			}}

			rec := postFork(t, sf, engine, "@7")
			if rec.Code != http.StatusOK {
				t.Fatalf("status = %d, want 200; body=%s", rec.Code, rec.Body.String())
			}
			if engine.gotOpts.ChatMode != riff.ChatSwitch || engine.gotOpts.AgentPreset != "" || engine.gotOpts.WindowNameBase != "tab-fork" {
				t.Errorf("gotOpts = %+v, want ChatSwitch + empty AgentPreset + tab-fork", engine.gotOpts)
			}
			var body map[string]string
			if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
				t.Fatalf("unmarshal: %v", err)
			}
			if body["mode"] != "prompt" || body["targetCli"] != tc.provider {
				t.Errorf("body = %v, want mode=prompt and targetCli=%s", body, tc.provider)
			}
		})
	}
}

func TestForkAgentPreset_CrossPresetCheckoutAndWorktree(t *testing.T) {
	stubAgentPresets(t, []riff.GigPreset{{Name: "codex"}, {Name: "opencode-muse"}}, nil)

	t.Run("checkout claude to codex", func(t *testing.T) {
		repo := gitRepoDir(t)
		sf := &mockSessionFetcher{result: forkSessions("dev", "@7", "feature-work", "claude", testForkRef, repo)}
		engine := &mockRiffEngine{result: riff.Result{
			Server:       "work",
			Session:      "dev",
			WindowName:   "feature-work-codex",
			WindowID:     "@10",
			TransferMode: riff.TransferModeCanonical,
			TargetCLI:    "codex",
		}}

		rec := postForkQuery(t, sf, engine, "@7", "agent_preset=codex")
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200; body=%s", rec.Code, rec.Body.String())
		}
		if engine.gotOpts.ChatMode != riff.ChatSwitch || engine.gotOpts.AgentPreset != "codex" ||
			engine.gotOpts.WindowNameBase != "feature-work-codex" || engine.gotOpts.Where != "checkout" {
			t.Errorf("gotOpts = %+v", engine.gotOpts)
		}
		var body map[string]string
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatalf("unmarshal: %v", err)
		}
		if body["mode"] != "canonical" || body["targetCli"] != "codex" || body["window"] != "feature-work-codex" {
			t.Errorf("body = %v", body)
		}
	})

	t.Run("worktree claude to opencode-muse", func(t *testing.T) {
		repo := gitRepoDir(t)
		deep := filepath.Join(repo, "app", "backend")
		stubForkHead(t, testForkHead, nil)
		sf := &mockSessionFetcher{result: forkSessions("dev", "@7", "feature-work", "claude", testForkRef, deep)}
		engine := &mockRiffEngine{result: riff.Result{
			Server:       "work",
			Session:      "dev",
			WindowName:   "feature-work-opencode-muse",
			WindowID:     "@11",
			WorktreePath: "/tmp/repo.worktrees/muse",
			TransferMode: riff.TransferModePrompt,
			TargetCLI:    "opencode",
		}}

		rec := postForkQuery(t, sf, engine, "@7", "where=worktree&agent_preset=opencode-muse")
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200; body=%s", rec.Code, rec.Body.String())
		}
		got := engine.gotOpts
		if got.Where != "worktree" || got.RepoRoot != repo || got.WorktreeSubdir != filepath.Join("app", "backend") ||
			got.ChatMode != riff.ChatSwitch || got.AgentPreset != "opencode-muse" || got.WindowNameBase != "feature-work-opencode-muse" {
			t.Errorf("gotOpts = %+v", got)
		}
		var body map[string]string
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatalf("unmarshal: %v", err)
		}
		if body["mode"] != "prompt" || body["targetCli"] != "opencode" || body["worktreePath"] != "/tmp/repo.worktrees/muse" {
			t.Errorf("body = %v", body)
		}
	})

	t.Run("native fork includes mode=fork and targetCli", func(t *testing.T) {
		repo := gitRepoDir(t)
		sf := &mockSessionFetcher{result: forkSessions("dev", "@7", "w", "claude", testForkRef, repo)}
		engine := &mockRiffEngine{result: riff.Result{
			Server:       "work",
			Session:      "dev",
			WindowName:   "w-fork",
			WindowID:     "@12",
			TransferMode: riff.TransferModeFork,
			TargetCLI:    "claude",
		}}
		rec := postFork(t, sf, engine, "@7")
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200; body=%s", rec.Code, rec.Body.String())
		}
		var body map[string]string
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatalf("unmarshal: %v", err)
		}
		if body["mode"] != "fork" || body["targetCli"] != "claude" {
			t.Errorf("body = %v", body)
		}
	})
}

func TestForkWindowNameBase(t *testing.T) {
	if got := forkWindowNameBase("feature", ""); got != "feature-fork" {
		t.Errorf("fork base = %q, want feature-fork", got)
	}
	if got := forkWindowNameBase("feature", "codex"); got != "feature-codex" {
		t.Errorf("switch base = %q, want feature-codex", got)
	}
	longUTF8 := strings.Repeat("é", 70) // 140 bytes
	got := forkWindowNameBase(longUTF8, "codex")
	if len(got) > validate.MaxNameLength || !utf8.ValidString(got) {
		t.Errorf("capped base len=%d validUTF8=%v, want <=%d and valid UTF-8", len(got), utf8.ValidString(got), validate.MaxNameLength)
	}
}

func TestFork_WorktreeOverridesAndCwdReuse(t *testing.T) {
	t.Run("explicit worktreePr skips resolveHeadCommit and forwards WorktreePR", func(t *testing.T) {
		repo := gitRepoDir(t)
		sf := &mockSessionFetcher{result: forkSessions("dev", "@7", "w", "claude", testForkRef, repo)}
		engine := &mockRiffEngine{result: riff.Result{WindowID: "@15"}}
		rec := postForkQuery(t, sf, engine, "@7", "where=worktree&worktreePr=1421&worktreeNoInit=true")
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200; body=%s", rec.Code, rec.Body.String())
		}
		if engine.gotOpts.WorktreePR != "1421" || !engine.gotOpts.WorktreeNoInit || engine.gotOpts.WorktreeBase != "" {
			t.Errorf("gotOpts = %+v", engine.gotOpts)
		}
	})

	t.Run("explicit remote worktreeBase sets WorktreeNoUpstream and skips resolveHeadCommit", func(t *testing.T) {
		repo := gitRepoDir(t)
		sf := &mockSessionFetcher{result: forkSessions("dev", "@7", "w", "claude", testForkRef, repo)}
		engine := &mockRiffEngine{result: riff.Result{WindowID: "@16"}}
		rec := postForkQuery(t, sf, engine, "@7", "where=worktree&worktreeBase=origin/main&worktreeFetch=true&worktreeBranch=feat/forked")
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200; body=%s", rec.Code, rec.Body.String())
		}
		got := engine.gotOpts
		if got.WorktreeBase != "origin/main" || !got.WorktreeFetch || !got.WorktreeNoUpstream || got.WorktreeBranch != "feat/forked" {
			t.Errorf("gotOpts = %+v", got)
		}
	})

	t.Run("where=checkout with cwd validates live repo worktree", func(t *testing.T) {
		if _, err := exec.LookPath("git"); err != nil {
			t.Skip("git not installed")
		}
		home := t.TempDir()
		t.Setenv("HOME", home)
		mainRepo := filepath.Join(home, "proj")
		if err := os.MkdirAll(mainRepo, 0o755); err != nil {
			t.Fatal(err)
		}
		runGit(t, mainRepo, "init", "-b", "main")
		runGit(t, mainRepo, "commit", "--allow-empty", "-m", "init")
		wtPath := filepath.Join(home, "calm-badger")
		runGit(t, mainRepo, "worktree", "add", "-b", "feat/a", wtPath)
		otherDir := filepath.Join(home, "other")
		if err := os.MkdirAll(otherDir, 0o755); err != nil {
			t.Fatal(err)
		}

		sf := &mockSessionFetcher{result: forkSessions("dev", "@7", "w", "claude", testForkRef, mainRepo)}
		e1 := &mockRiffEngine{result: riff.Result{WindowID: "@17"}}
		rec := postForkQuery(t, sf, e1, "@7", "where=checkout&cwd="+url.QueryEscape(wtPath))
		if rec.Code != http.StatusOK {
			t.Fatalf("valid cwd: status = %d, want 200; body=%s", rec.Code, rec.Body.String())
		}
		if e1.gotOpts.Where != "checkout" || e1.gotOpts.RepoRoot != wtPath {
			t.Errorf("gotOpts = %+v, want checkout at %s", e1.gotOpts, wtPath)
		}

		e2 := &mockRiffEngine{}
		rec = postForkQuery(t, sf, e2, "@7", "where=checkout&cwd="+url.QueryEscape(otherDir))
		if rec.Code != http.StatusBadRequest || e2.called {
			t.Errorf("bad cwd: status = %d called=%v body=%s", rec.Code, e2.called, rec.Body.String())
		}
	})

	t.Run("modifier-only flags and literal worktreeBase=HEAD preserve resolveHeadCommit pin", func(t *testing.T) {
		const pinnedSHA = "b3c1e28c0000000000000000000000000000abcd"
		stubForkHead(t, pinnedSHA, nil)
		repo := gitRepoDir(t)
		sf := &mockSessionFetcher{result: forkSessions("dev", "@7", "w", "claude", testForkRef, repo)}

		e1 := &mockRiffEngine{result: riff.Result{WindowID: "@18"}}
		rec := postForkQuery(t, sf, e1, "@7", "where=worktree&worktreeNoInit=true&worktreeBranch=feat/forked")
		if rec.Code != http.StatusOK {
			t.Fatalf("modifier-only: status = %d, want 200; body=%s", rec.Code, rec.Body.String())
		}
		if e1.gotOpts.WorktreeBase != pinnedSHA || !e1.gotOpts.WorktreeNoInit || e1.gotOpts.WorktreeBranch != "feat/forked" {
			t.Errorf("modifier-only gotOpts = %+v, want WorktreeBase=%s", e1.gotOpts, pinnedSHA)
		}

		e2 := &mockRiffEngine{result: riff.Result{WindowID: "@19"}}
		rec = postForkQuery(t, sf, e2, "@7", "where=worktree&worktreeBase=HEAD")
		if rec.Code != http.StatusOK {
			t.Fatalf("literal HEAD: status = %d, want 200; body=%s", rec.Code, rec.Body.String())
		}
		if e2.gotOpts.WorktreeBase != pinnedSHA {
			t.Errorf("literal HEAD gotOpts = %+v, want WorktreeBase=%s", e2.gotOpts, pinnedSHA)
		}
	})

	t.Run("rejects conflicting query params with 400", func(t *testing.T) {
		sf := &mockSessionFetcher{}
		engine := &mockRiffEngine{}
		for _, q := range []string{
			"where=worktree&worktreeBase=origin/main&checkoutBranch=feat/a",
			"where=worktree&worktreePr=bad!",
			"where=checkout&worktreeBase=origin/main",
			"where=worktree&worktreeFetch=maybe",
		} {
			rec := postForkQuery(t, sf, engine, "@7", q)
			if rec.Code != http.StatusBadRequest || engine.called {
				t.Errorf("%s: status = %d called=%v body=%s", q, rec.Code, engine.called, rec.Body.String())
			}
		}
	})
}
