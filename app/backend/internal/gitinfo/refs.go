package gitinfo

import (
	"context"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// wtTargetsCmdTimeout bounds each local git query inside CollectWtTargets
// (Constitution § Process Execution: <= 5s helper class).
const wtTargetsCmdTimeout = 3 * time.Second

// WtHeadInfo describes the current checkout's HEAD state.
type WtHeadInfo struct {
	Branch   string `json:"branch"`
	SHA      string `json:"sha"`
	Detached bool   `json:"detached"`
	Ahead    int    `json:"ahead"`
	Behind   int    `json:"behind"`
}

// WtWorktreeRef identifies an existing checked-out worktree on disk.
type WtWorktreeRef struct {
	Name string `json:"name"`
	Path string `json:"path"`
}

// WtBranchEntry is one local or remote branch returned by CollectWtTargets.
type WtBranchEntry struct {
	Name     string         `json:"name"`
	Kind     string         `json:"kind"` // "local" | "remote"
	SHA      string         `json:"sha"`
	Subject  string         `json:"subject,omitempty"`
	Worktree *WtWorktreeRef `json:"worktree,omitempty"`
}

// WtTagEntry is one recent tag returned by CollectWtTargets.
type WtTagEntry struct {
	Name    string `json:"name"`
	SHA     string `json:"sha"`
	Subject string `json:"subject,omitempty"`
}

// WtTargets is the local-only repository snapshot used by GET /api/git/wt-targets.
type WtTargets struct {
	InGitRepo   bool            `json:"inGitRepo"`
	RepoRoot    string          `json:"repoRoot,omitempty"`
	OriginNWO   string          `json:"-"`
	Head        *WtHeadInfo     `json:"head,omitempty"`
	DefaultBase string          `json:"defaultBase,omitempty"`
	Branches    []WtBranchEntry `json:"branches,omitempty"`
	Tags        []WtTagEntry    `json:"tags,omitempty"`
}

// CollectWtTargets gathers local-only git ref, HEAD, and worktree data for dir.
// Outside any git repository (or when dir is empty), it returns
// WtTargets{InGitRepo: false}. Never performs network calls.
func CollectWtTargets(ctx context.Context, dir string) WtTargets {
	if dir == "" {
		return WtTargets{InGitRepo: false}
	}
	repoRoot, ok := gitTopLevel(ctx, dir)
	if !ok {
		return WtTargets{InGitRepo: false}
	}

	wtList := ListWorktrees(ctx, repoRoot)
	wtByBranch := make(map[string]WtWorktreeRef, len(wtList.Worktrees))
	for _, wt := range wtList.Worktrees {
		if wt.Branch == "" {
			continue
		}
		wtByBranch[wt.Branch] = WtWorktreeRef{
			Name: filepath.Base(wt.Path),
			Path: wt.Path,
		}
	}

	head := collectHeadInfo(ctx, repoRoot)
	defaultBase := collectDefaultBase(ctx, repoRoot)
	branches := collectBranches(ctx, repoRoot, wtByBranch)
	tags := collectTags(ctx, repoRoot)
	originNWO := collectOriginNWO(ctx, repoRoot)

	return WtTargets{
		InGitRepo:   true,
		RepoRoot:    repoRoot,
		OriginNWO:   originNWO,
		Head:        &head,
		DefaultBase: defaultBase,
		Branches:    branches,
		Tags:        tags,
	}
}

func runGitLocal(ctx context.Context, dir string, args ...string) ([]byte, error) {
	cmdCtx, cancel := context.WithTimeout(ctx, wtTargetsCmdTimeout)
	defer cancel()
	fullArgs := append([]string{"-C", dir}, args...)
	return exec.CommandContext(cmdCtx, "git", fullArgs...).Output()
}

func gitTopLevel(ctx context.Context, dir string) (string, bool) {
	out, err := runGitLocal(ctx, dir, "rev-parse", "--show-toplevel")
	if err != nil {
		return "", false
	}
	root := strings.TrimSpace(string(out))
	if root == "" {
		return "", false
	}
	return root, true
}

func collectHeadInfo(ctx context.Context, repoRoot string) WtHeadInfo {
	var head WtHeadInfo
	out, err := runGitLocal(ctx, repoRoot, "status", "--porcelain=v2", "--branch", "--untracked-files=no")
	if err == nil {
		head = parsePorcelainV2Branch(string(out))
	}
	if head.SHA == "" && !head.Detached {
		if shortOut, serr := runGitLocal(ctx, repoRoot, "rev-parse", "--short", "HEAD"); serr == nil {
			head.SHA = strings.TrimSpace(string(shortOut))
		}
	}
	return head
}

// parsePorcelainV2Branch extracts HEAD branch, short SHA, detached state, and
// ahead/behind counts from `git status --porcelain=v2 --branch` output.
func parsePorcelainV2Branch(raw string) WtHeadInfo {
	var head WtHeadInfo
	for _, line := range strings.Split(raw, "\n") {
		switch {
		case strings.HasPrefix(line, "# branch.oid "):
			oid := strings.TrimSpace(strings.TrimPrefix(line, "# branch.oid "))
			if oid != "" && oid != "(initial)" {
				if len(oid) > 7 {
					head.SHA = oid[:7]
				} else {
					head.SHA = oid
				}
			}
		case strings.HasPrefix(line, "# branch.head "):
			b := strings.TrimSpace(strings.TrimPrefix(line, "# branch.head "))
			if b == "(detached)" {
				head.Detached = true
			} else if b != "" {
				head.Branch = b
			}
		case strings.HasPrefix(line, "# branch.ab "):
			ab := strings.Fields(strings.TrimPrefix(line, "# branch.ab "))
			if len(ab) >= 2 {
				if a, err := strconv.Atoi(strings.TrimPrefix(ab[0], "+")); err == nil && a >= 0 {
					head.Ahead = a
				}
				if b, err := strconv.Atoi(strings.TrimPrefix(ab[1], "-")); err == nil && b >= 0 {
					head.Behind = b
				}
			}
		}
	}
	return head
}

func collectDefaultBase(ctx context.Context, repoRoot string) string {
	out, err := runGitLocal(ctx, repoRoot, "symbolic-ref", "--quiet", "--short", "refs/remotes/origin/HEAD")
	if err != nil {
		return ""
	}
	base := strings.TrimSpace(string(out))
	if base == "" || base == "origin/HEAD" {
		return ""
	}
	return base
}

func collectBranches(ctx context.Context, repoRoot string, wtByBranch map[string]WtWorktreeRef) []WtBranchEntry {
	out, err := runGitLocal(ctx, repoRoot,
		"for-each-ref",
		"--sort=-committerdate",
		"--format=%(refname)\t%(objectname:short)\t%(subject)",
		"refs/heads",
		"refs/remotes",
	)
	if err != nil {
		return []WtBranchEntry{}
	}
	branches := make([]WtBranchEntry, 0)
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		if line == "" {
			continue
		}
		parts := strings.SplitN(line, "\t", 3)
		if len(parts) < 2 {
			continue
		}
		refName := parts[0]
		sha := parts[1]
		subject := ""
		if len(parts) == 3 {
			subject = parts[2]
		}
		switch {
		case strings.HasPrefix(refName, "refs/heads/"):
			name := strings.TrimPrefix(refName, "refs/heads/")
			entry := WtBranchEntry{
				Name:    name,
				Kind:    "local",
				SHA:     sha,
				Subject: subject,
			}
			if wt, ok := wtByBranch[name]; ok {
				wtCopy := wt
				entry.Worktree = &wtCopy
			}
			branches = append(branches, entry)
		case strings.HasPrefix(refName, "refs/remotes/"):
			name := strings.TrimPrefix(refName, "refs/remotes/")
			if name == "HEAD" || strings.HasSuffix(name, "/HEAD") || !strings.Contains(name, "/") {
				continue
			}
			branches = append(branches, WtBranchEntry{
				Name:    name,
				Kind:    "remote",
				SHA:     sha,
				Subject: subject,
			})
		}
	}
	return branches
}

func collectTags(ctx context.Context, repoRoot string) []WtTagEntry {
	out, err := runGitLocal(ctx, repoRoot,
		"for-each-ref",
		"--sort=-creatordate",
		"--count=30",
		"--format=%(refname)\t%(objectname:short)\t%(subject)",
		"refs/tags",
	)
	if err != nil {
		return []WtTagEntry{}
	}
	tags := make([]WtTagEntry, 0)
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		if line == "" {
			continue
		}
		parts := strings.SplitN(line, "\t", 3)
		if len(parts) < 2 {
			continue
		}
		name := strings.TrimPrefix(parts[0], "refs/tags/")
		if name == "" {
			continue
		}
		subject := ""
		if len(parts) == 3 {
			subject = parts[2]
		}
		tags = append(tags, WtTagEntry{
			Name:    name,
			SHA:     parts[1],
			Subject: subject,
		})
	}
	return tags
}

func collectOriginNWO(ctx context.Context, repoRoot string) string {
	out, err := runGitLocal(ctx, repoRoot, "remote", "get-url", "origin")
	if err != nil {
		return ""
	}
	return ParseOriginNWO(string(out))
}

// ParseOriginNWO extracts "owner/name" from a hosted git remote URL (https,
// http, ssh, git, or scp-like user@host:owner/name). Returns "" for local paths
// or non-owner/name shapes.
func ParseOriginNWO(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	var path string
	if i := strings.Index(s, "://"); i >= 0 {
		scheme := strings.ToLower(s[:i])
		if scheme != "https" && scheme != "http" && scheme != "ssh" && scheme != "git" {
			return ""
		}
		rest := s[i+3:]
		slash := strings.Index(rest, "/")
		if slash < 0 {
			return ""
		}
		path = rest[slash+1:]
	} else {
		at := strings.Index(s, "@")
		colon := strings.Index(s, ":")
		if at <= 0 || colon <= at {
			return ""
		}
		path = s[colon+1:]
		if strings.HasPrefix(path, "/") {
			return ""
		}
	}
	path = strings.TrimSuffix(strings.TrimRight(path, "/"), ".git")
	path = strings.TrimRight(path, "/")
	parts := strings.Split(path, "/")
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return ""
	}
	return parts[0] + "/" + parts[1]
}
