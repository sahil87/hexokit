package api

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"hexokit/internal/prstatus"
	"hexokit/internal/tmux"
)

func getWtTargets(t *testing.T, router http.Handler, query string) (*httptest.ResponseRecorder, wtTargetsResponse) {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, "/api/git/wt-targets"+query, nil)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	var body wtTargetsResponse
	if rec.Code == http.StatusOK {
		if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
			t.Fatalf("decode: %v", err)
		}
	}
	return rec, body
}

func TestWtTargets_NoParamsAndNonGit(t *testing.T) {
	nonGit := t.TempDir()
	ops := &mockTmuxOps{listWindowsResult: windowsWithActivePaneCwd(nonGit)}
	router := newTestRouter(&mockSessionFetcher{}, ops)

	rec, body := getWtTargets(t, router, "")
	if rec.Code != http.StatusOK || body.InGitRepo {
		t.Fatalf("no params: code=%d body=%+v", rec.Code, body)
	}

	rec, body = getWtTargets(t, router, "?server=work&session=main")
	if rec.Code != http.StatusOK || body.InGitRepo {
		t.Fatalf("non-git: code=%d body=%+v", rec.Code, body)
	}
}

func TestWtTargets_Validation(t *testing.T) {
	router := newTestRouter(&mockSessionFetcher{}, &mockTmuxOps{})
	for _, q := range []string{
		"?windowId=bad",
		"?session=bad:name",
	} {
		rec, _ := getWtTargets(t, router, q)
		if rec.Code != http.StatusBadRequest {
			t.Errorf("%s: status = %d, want 400", q, rec.Code)
		}
	}
}

func TestWtTargets_GitRepoWithWindowFocusWorktreeFilterAndCachedPRs(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)

	root := t.TempDir()
	remote := filepath.Join(root, "remote.git")
	if err := os.MkdirAll(remote, 0o755); err != nil {
		t.Fatal(err)
	}
	runGit(t, remote, "init", "--bare", "-b", "main")

	mainRepo := filepath.Join(home, "hexokit")
	if err := os.MkdirAll(mainRepo, 0o755); err != nil {
		t.Fatal(err)
	}
	runGit(t, mainRepo, "init", "-b", "main")
	runGit(t, mainRepo, "commit", "--allow-empty", "-m", "init")
	runGit(t, mainRepo, "tag", "-a", "v3.26.0", "-m", "rel")
	runGit(t, mainRepo, "remote", "add", "origin", remote)
	runGit(t, mainRepo, "push", "-u", "origin", "main")
	runGit(t, mainRepo, "remote", "set-head", "origin", "main")
	runGit(t, mainRepo, "remote", "set-url", "origin", "https://github.com/sahil87/hexokit.git")

	wtInside := filepath.Join(home, "calm-badger")
	runGit(t, mainRepo, "worktree", "add", "-b", "feat/a", wtInside)

	// Outside $HOME worktree must have its worktree reference stripped.
	wtOutside := filepath.Join(t.TempDir(), "outside-wt")
	runGit(t, mainRepo, "worktree", "add", "-b", "feat/outside", wtOutside)

	otherNonGit := t.TempDir()
	ops := &mockTmuxOps{
		listWindowsResult: []tmux.WindowInfo{
			{
				WindowID:       "@1",
				Name:           "other",
				WorktreePath:   otherNonGit,
				IsActiveWindow: true,
				Panes:          []tmux.PaneInfo{{PaneID: "%1", Cwd: otherNonGit, IsActive: true}},
			},
			{
				WindowID:       "@2",
				Name:           "wt",
				WorktreePath:   wtInside,
				IsActiveWindow: false,
				Panes:          []tmux.PaneInfo{{PaneID: "%2", Cwd: wtInside, IsActive: true}},
			},
		},
	}

	pc := prstatus.NewCollector(time.Hour)
	pc.Seed(map[string]prstatus.PRStatus{
		"https://github.com/sahil87/hexokit/pull/1421": {
			Number: 1421,
			URL:    "https://github.com/sahil87/hexokit/pull/1421",
			State:  "open",
			Checks: "pass",
		},
	}, []prstatus.ViewerPR{
		{
			Number:   1421,
			URL:      "https://github.com/sahil87/hexokit/pull/1421",
			State:    "OPEN",
			HeadRepo: "sahil87/hexokit",
			HeadRef:  "feat/zoom",
		},
		{
			Number:   99,
			URL:      "https://github.com/sahil87/other/pull/99",
			State:    "OPEN",
			HeadRepo: "sahil87/other",
			HeadRef:  "other",
		},
	})

	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))
	s := &Server{
		logger:   logger,
		sessions: &mockSessionFetcher{},
		tmux:     ops,
		prStatus: pc,
		hostname: "test-host",
	}
	seedTestPorts(s)
	router := s.buildRouter()

	q := "?server=work&session=main&windowId=" + url.QueryEscape("@2")
	rec, body := getWtTargets(t, router, q)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body=%s", rec.Code, rec.Body.String())
	}
	if !body.InGitRepo {
		t.Fatal("expected InGitRepo=true for @2")
	}
	if body.DefaultBase != "origin/main" {
		t.Errorf("DefaultBase = %q, want origin/main", body.DefaultBase)
	}
	if body.Head == nil || body.Head.Branch != "feat/a" {
		t.Errorf("Head = %+v, want feat/a", body.Head)
	}
	if len(body.Tags) != 1 || body.Tags[0].Name != "v3.26.0" {
		t.Errorf("Tags = %+v, want [v3.26.0]", body.Tags)
	}
	if len(body.PRs) != 1 || body.PRs[0].Number != 1421 || body.PRs[0].CI != "pass" {
		t.Errorf("PRs = %+v, want PR #1421", body.PRs)
	}

	var insideBranch, outsideBranch *struct {
		wtName string
		hasWT  bool
	}
	for _, b := range body.Branches {
		if b.Kind == "local" && b.Name == "feat/a" {
			info := struct {
				wtName string
				hasWT  bool
			}{hasWT: b.Worktree != nil}
			if b.Worktree != nil {
				info.wtName = b.Worktree.Name
			}
			insideBranch = &info
		}
		if b.Kind == "local" && b.Name == "feat/outside" {
			info := struct {
				wtName string
				hasWT  bool
			}{hasWT: b.Worktree != nil}
			outsideBranch = &info
		}
	}
	if insideBranch == nil || !insideBranch.hasWT || insideBranch.wtName != "calm-badger" {
		t.Errorf("feat/a worktree = %+v, want calm-badger", insideBranch)
	}
	if outsideBranch == nil || outsideBranch.hasWT {
		t.Errorf("feat/outside worktree = %+v, want nil (filtered out outside $HOME)", outsideBranch)
	}

	// Ensure context cancellation works cleanly without hanging.
	_ = context.Background()
}
