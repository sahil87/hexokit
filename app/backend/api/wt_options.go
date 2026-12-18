package api

import (
	"context"
	"fmt"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"hexokit/internal/gitinfo"
	"hexokit/internal/riff"
	"hexokit/internal/validate"
)

const wtOptionGitTimeout = 3 * time.Second

// headCommitTimeout bounds the `git rev-parse HEAD` that resolves a worktree's
// start point.
const headCommitTimeout = 5 * time.Second

// headCommitRe is the full-SHA shape `git rev-parse HEAD` prints (SHA-1 or
// SHA-256 object format).
var headCommitRe = regexp.MustCompile(`^(?:[0-9a-f]{40}|[0-9a-f]{64})$`)

// resolveHeadCommit resolves the commit the checkout at dir is on. Package var
// so handler tests can stub it without a real repo.
var resolveHeadCommit = func(parent context.Context, dir string) (string, error) {
	ctx, cancel := context.WithTimeout(parent, headCommitTimeout)
	defer cancel()
	out, err := exec.CommandContext(ctx, "git", "-C", dir, "rev-parse", "HEAD").Output()
	if err != nil {
		return "", fmt.Errorf("cannot resolve HEAD of %q for the worktree: %w", dir, err)
	}
	sha := strings.TrimSpace(string(out))
	if !headCommitRe.MatchString(sha) {
		return "", fmt.Errorf("unexpected HEAD %q in %q", sha, dir)
	}
	return sha, nil
}

type wtSpawnParams struct {
	WorktreeBase   string
	WorktreeFetch  bool
	WorktreeBranch string
	CheckoutBranch string
	WorktreePR     string
	WorktreeTemp   string
	WorktreeNoInit bool
	WorktreeInit   bool
	Cwd            string
}

func (p wtSpawnParams) hasExplicitWorktreeTarget() bool {
	return p.WorktreeBase != "" ||
		p.WorktreeBranch != "" ||
		p.CheckoutBranch != "" ||
		p.WorktreePR != "" ||
		p.WorktreeTemp != "" ||
		p.WorktreeFetch ||
		p.WorktreeNoInit ||
		p.WorktreeInit
}

func (p wtSpawnParams) hasExplicitStartPoint() bool {
	return (p.WorktreeBase != "" && p.WorktreeBase != "HEAD") ||
		p.CheckoutBranch != "" ||
		p.WorktreePR != "" ||
		p.WorktreeTemp != ""
}

// validateWtSpawnParams validates worktree target flags and cwd reuse before
// any tmux/git/wt subprocess executes (Constitution §I).
func validateWtSpawnParams(where string, p wtSpawnParams) string {
	if where == forkWhereCheckout {
		if p.hasExplicitWorktreeTarget() {
			return "worktree options cannot be combined with where=\"checkout\""
		}
		if p.Cwd != "" {
			if _, errMsg := resolveWorkingDir(p.Cwd); errMsg != "" {
				return errMsg
			}
		}
		return ""
	}

	if p.Cwd != "" {
		return "cwd can only be used with where=\"checkout\""
	}

	hasBase := p.WorktreeBase != "" || p.WorktreeBranch != ""
	hasCheckout := p.CheckoutBranch != ""
	hasPR := p.WorktreePR != ""
	hasTemp := p.WorktreeTemp != ""

	modeCount := 0
	for _, active := range []bool{hasBase, hasCheckout, hasPR, hasTemp} {
		if active {
			modeCount++
		}
	}
	if modeCount > 1 {
		return "worktreeBase/worktreeBranch, checkoutBranch, worktreePr, and worktreeTemp are mutually exclusive"
	}

	if p.WorktreeInit && !hasTemp {
		return "worktreeInit is only supported with worktreeTemp"
	}
	if p.WorktreeNoInit && (hasTemp || p.WorktreeInit) {
		return "worktreeNoInit cannot be combined with worktreeTemp or worktreeInit"
	}
	if p.WorktreeFetch && (hasCheckout || hasPR) {
		return "worktreeFetch cannot be combined with checkoutBranch or worktreePr"
	}

	if p.WorktreeBase != "" {
		if msg := validate.ValidateGitRef(p.WorktreeBase, "worktreeBase"); msg != "" {
			return msg
		}
	}
	if p.WorktreeBranch != "" {
		if msg := validate.ValidateGitRef(p.WorktreeBranch, "worktreeBranch"); msg != "" {
			return msg
		}
	}
	if p.CheckoutBranch != "" {
		if msg := validate.ValidateGitRef(p.CheckoutBranch, "checkoutBranch"); msg != "" {
			return msg
		}
	}
	if p.WorktreeTemp != "" {
		if msg := validate.ValidateGitRef(p.WorktreeTemp, "worktreeTemp"); msg != "" {
			return msg
		}
	}
	if p.WorktreePR != "" {
		if msg := validate.ValidatePRNumber(p.WorktreePR); msg != "" {
			return msg
		}
	}
	return ""
}

// verifyRepoWorktreeCwd verifies that rawCwd resolves inside $HOME and matches
// an active worktree of repoRoot from gitinfo.ListWorktrees.
func verifyRepoWorktreeCwd(ctx context.Context, repoRoot, rawCwd string) (string, string) {
	resolved, errMsg := resolveWorkingDir(rawCwd)
	if errMsg != "" {
		return "", errMsg
	}
	evalResolved, err := filepath.EvalSymlinks(resolved)
	if err != nil {
		evalResolved = filepath.Clean(resolved)
	}

	wtList := gitinfo.ListWorktrees(ctx, repoRoot)
	for _, wt := range wtList.Worktrees {
		if _, wErr := resolveWorkingDir(wt.Path); wErr != "" {
			continue
		}
		cleanWT := filepath.Clean(wt.Path)
		if cleanWT == resolved {
			return wt.Path, ""
		}
		if evalWT, eErr := filepath.EvalSymlinks(cleanWT); eErr == nil && evalWT == evalResolved {
			return wt.Path, ""
		}
	}
	return "", "cwd does not match an active worktree of this repository"
}

func applyWtSpawnParams(ctx context.Context, repoRoot string, opts *riff.Options, p wtSpawnParams) {
	opts.WorktreeBase = p.WorktreeBase
	opts.WorktreeFetch = p.WorktreeFetch
	opts.WorktreeBranch = p.WorktreeBranch
	opts.CheckoutBranch = p.CheckoutBranch
	opts.WorktreePR = p.WorktreePR
	opts.WorktreeTemp = p.WorktreeTemp
	opts.WorktreeNoInit = p.WorktreeNoInit
	opts.WorktreeInit = p.WorktreeInit
	if p.WorktreeBase != "" && isRemoteBaseRef(ctx, repoRoot, p.WorktreeBase) {
		opts.WorktreeNoUpstream = true
	}
}

func isRemoteBaseRef(ctx context.Context, repoRoot, base string) bool {
	if base == "" {
		return false
	}
	if strings.HasPrefix(base, "refs/remotes/") || strings.HasPrefix(base, "origin/") {
		return true
	}
	if !strings.Contains(base, "/") || repoRoot == "" {
		return false
	}
	cmdCtx, cancel := context.WithTimeout(ctx, wtOptionGitTimeout)
	defer cancel()
	if out, err := exec.CommandContext(cmdCtx, "git", "-C", repoRoot, "remote").Output(); err == nil {
		for _, line := range strings.Split(string(out), "\n") {
			remote := strings.TrimSpace(line)
			if remote != "" && strings.HasPrefix(base, remote+"/") {
				return true
			}
		}
	}
	verifyCtx, verifyCancel := context.WithTimeout(ctx, wtOptionGitTimeout)
	defer verifyCancel()
	err := exec.CommandContext(verifyCtx, "git", "-C", repoRoot, "show-ref", "--verify", "--quiet", "refs/remotes/"+base).Run()
	return err == nil
}
