package gitinfo

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func runGitTest(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	cmd.Env = append(os.Environ(),
		"GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@example.com",
		"GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@example.com",
	)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

func TestCollectWtTargets_NonGit(t *testing.T) {
	dir := t.TempDir()
	got := CollectWtTargets(context.Background(), dir)
	if got.InGitRepo {
		t.Fatalf("expected InGitRepo=false for %s, got %+v", dir, got)
	}
	if empty := CollectWtTargets(context.Background(), ""); empty.InGitRepo {
		t.Fatalf("expected InGitRepo=false for empty dir")
	}
}

func TestCollectWtTargets_FullRepo(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	root := t.TempDir()
	remote := filepath.Join(root, "remote.git")
	mainRepo := filepath.Join(root, "proj")
	wtFeat := filepath.Join(root, "proj-feat")

	if err := os.MkdirAll(remote, 0o755); err != nil {
		t.Fatal(err)
	}
	runGitTest(t, remote, "init", "--bare", "-b", "main")

	if err := os.MkdirAll(mainRepo, 0o755); err != nil {
		t.Fatal(err)
	}
	runGitTest(t, mainRepo, "init", "-b", "main")
	runGitTest(t, mainRepo, "commit", "--allow-empty", "-m", "init commit")
	runGitTest(t, mainRepo, "tag", "-a", "v1.0.0", "-m", "release v1.0.0")
	runGitTest(t, mainRepo, "remote", "add", "origin", remote)
	runGitTest(t, mainRepo, "push", "-u", "origin", "main")
	runGitTest(t, mainRepo, "remote", "set-head", "origin", "main")
	runGitTest(t, mainRepo, "checkout", "-b", "feat/local-only")
	runGitTest(t, mainRepo, "commit", "--allow-empty", "-m", "feat commit")
	runGitTest(t, mainRepo, "checkout", "main")
	runGitTest(t, mainRepo, "worktree", "add", "-b", "calm-branch", wtFeat)

	// Collect from the linked worktree.
	got := CollectWtTargets(context.Background(), wtFeat)
	if !got.InGitRepo {
		t.Fatalf("expected InGitRepo=true")
	}
	if got.RepoRoot != wtFeat {
		t.Errorf("RepoRoot = %q, want %q", got.RepoRoot, wtFeat)
	}
	if got.DefaultBase != "origin/main" {
		t.Errorf("DefaultBase = %q, want origin/main", got.DefaultBase)
	}
	if got.Head == nil || got.Head.Branch != "calm-branch" || got.Head.Detached || got.Head.SHA == "" {
		t.Errorf("Head = %+v", got.Head)
	}
	if len(got.Tags) != 1 || got.Tags[0].Name != "v1.0.0" {
		t.Errorf("Tags = %+v, want [v1.0.0]", got.Tags)
	}

	byName := map[string]WtBranchEntry{}
	for _, b := range got.Branches {
		byName[b.Kind+":"+b.Name] = b
	}
	if _, ok := byName["remote:origin/main"]; !ok {
		t.Errorf("missing remote:origin/main in %+v", got.Branches)
	}
	if _, ok := byName["remote:origin/HEAD"]; ok {
		t.Errorf("origin/HEAD symref should be excluded: %+v", got.Branches)
	}
	if b, ok := byName["local:main"]; !ok || b.Worktree == nil || b.Worktree.Path != mainRepo {
		t.Errorf("local:main = %+v, want worktree at %s", b, mainRepo)
	}
	if b, ok := byName["local:calm-branch"]; !ok || b.Worktree == nil || b.Worktree.Name != "proj-feat" {
		t.Errorf("local:calm-branch = %+v, want worktree proj-feat", b)
	}
	if b, ok := byName["local:feat/local-only"]; !ok || b.Worktree != nil {
		t.Errorf("local:feat/local-only = %+v, want no worktree", b)
	}
}

func TestCollectWtTargets_NoRemoteDefaultAndDetached(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	repo := t.TempDir()
	runGitTest(t, repo, "init", "-b", "main")
	runGitTest(t, repo, "commit", "--allow-empty", "-m", "first")
	runGitTest(t, repo, "checkout", "--detach", "HEAD")

	got := CollectWtTargets(context.Background(), repo)
	if !got.InGitRepo {
		t.Fatalf("expected InGitRepo=true")
	}
	if got.DefaultBase != "" {
		t.Errorf("DefaultBase = %q, want empty when no origin/HEAD", got.DefaultBase)
	}
	if got.Head == nil || !got.Head.Detached || got.Head.Branch != "" || got.Head.SHA == "" {
		t.Errorf("Head = %+v, want detached with SHA", got.Head)
	}
}

func TestParsePorcelainV2Branch(t *testing.T) {
	raw := "# branch.oid a91c4e2fffffffffffffffffffffffffffffffff\n# branch.head arctic-treefrog\n# branch.upstream origin/arctic-treefrog\n# branch.ab +3 -1\n"
	got := parsePorcelainV2Branch(raw)
	if got.Branch != "arctic-treefrog" || got.SHA != "a91c4e2" || got.Detached || got.Ahead != 3 || got.Behind != 1 {
		t.Errorf("got %+v", got)
	}
}

func TestParseOriginNWO(t *testing.T) {
	cases := []struct {
		raw  string
		want string
	}{
		{"https://github.com/sahil87/hexokit.git\n", "sahil87/hexokit"},
		{"https://github.com/sahil87/hexokit", "sahil87/hexokit"},
		{"git@github.com:sahil87/hexokit.git", "sahil87/hexokit"},
		{"ssh://git@github.com:22/sahil87/hexokit.git", "sahil87/hexokit"},
		{"/tmp/local/repo.git", ""},
		{"file:///tmp/repo.git", ""},
		{"https://github.com/proxy/sahil87/hexokit.git", ""},
	}
	for _, tc := range cases {
		if got := ParseOriginNWO(tc.raw); got != tc.want {
			t.Errorf("ParseOriginNWO(%q) = %q, want %q", tc.raw, got, tc.want)
		}
	}
}
