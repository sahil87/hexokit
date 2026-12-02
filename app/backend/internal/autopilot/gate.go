package autopilot

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"rk/internal/operator"
)

// mergeAutoBarrier reports whether dep is a merge-auto queue item the
// dependent must wait on until its PR merge is verified.
func mergeAutoBarrier(st *operator.State, it, dep operator.TrackedItem) bool {
	return legacyQueueItem(st, it) && legacyQueueItem(st, dep) && modeOf(it) == operator.MergeModeMergeAuto && modeOf(dep) == operator.MergeModeMergeAuto
}

func fabPresent(repo string) (bool, error) {
	fi, err := os.Stat(filepath.Join(repo, "fab"))
	if os.IsNotExist(err) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("cannot inspect fab directory: %w", err)
	}
	return fi.IsDir(), nil
}

// isPlainAgent reports whether the item is a change-less plain-agent item: a
// task that was queued plain, or any task in a repo with no fab/. It has no
// pipeline to finish and is done when its PR is ready.
func isPlainAgent(st *operator.State, it operator.TrackedItem) (bool, error) {
	if !legacyQueueItem(st, it) || operator.ScopeString(it.Scope, scopeTask) == "" || operator.ScopeString(it.Scope, "change") != "" {
		return false, nil
	}
	if scopeBool(it, scopePlain) {
		return true, nil
	}
	fab, err := fabPresent(operator.ScopeString(it.Scope, "repo"))
	return !fab, err
}

const (
	branchPRFields = "number,url,state,headRefName,isCrossRepository,createdAt"
	// A long history or many forks can otherwise hide an eligible PR past gh's default page.
	maxBranchPRResults = math.MaxInt32
	prStateOpen        = "OPEN"
	prStateMerged      = "MERGED"
	prStateClosed      = "CLOSED"
)

// prView is the subset of `gh pr list` the engine reads to identify a branch's PR.
type prView struct {
	Number            int       `json:"number"`
	URL               string    `json:"url"`
	State             string    `json:"state"`
	HeadRefName       string    `json:"headRefName"`
	IsCrossRepository *bool     `json:"isCrossRepository"`
	CreatedAt         time.Time `json:"createdAt"`
}

// branchPR returns nil without an error when the branch has no same-repo PR.
func (e *engine) branchPR(ctx context.Context, repo, branch string) (*prView, error) {
	out, err := e.gh(ctx, repo, "pr", "list", "--head", branch, "--state", "all",
		"--json", branchPRFields, "--limit", strconv.Itoa(maxBranchPRResults))
	if err != nil {
		return nil, err
	}
	var prs []prView
	if err := json.Unmarshal([]byte(out), &prs); err != nil {
		return nil, fmt.Errorf("gh pr list --head %s: %w", branch, err)
	}
	var best *prView
	for i := range prs {
		pr := &prs[i]
		if pr.HeadRefName != branch || pr.IsCrossRepository == nil || *pr.IsCrossRepository {
			continue
		}
		if best == nil || branchPRPreferred(pr, best) {
			best = pr
		}
	}
	return best, nil
}

func branchPRPreferred(pr, best *prView) bool {
	open, bestOpen := strings.EqualFold(pr.State, prStateOpen), strings.EqualFold(best.State, prStateOpen)
	if open != bestOpen {
		return open
	}
	if pr.CreatedAt.Equal(best.CreatedAt) {
		return pr.Number > best.Number
	}
	return pr.CreatedAt.After(best.CreatedAt)
}

// plainAgentDone reads the agent's branch PR: merged, or open with required
// checks not pending.
func (e *engine) plainAgentDone(ctx context.Context, st *operator.State, it operator.TrackedItem) bool {
	branch := itemBranch(st, it)
	if branch == "" {
		e.escalate(it.ID, "cannot observe completion: no branch recorded")
		return false
	}
	repo := operator.ScopeString(it.Scope, "repo")
	pr, err := e.branchPR(ctx, repo, branch)
	if err != nil {
		e.escalate(it.ID, "completion PR lookup failed: "+stderrOf(err))
		return false
	}
	if pr == nil {
		return false
	}
	switch strings.ToUpper(pr.State) {
	case prStateMerged:
		return true
	case prStateOpen:
		runs, err := e.requiredChecks(ctx, repo, pr.Number)
		if err != nil {
			e.escalate(it.ID, "completion checks lookup failed: "+stderrOf(err))
			return false
		}
		return !checksPending(runs)
	}
	return false
}

// depPRExists reports whether a same-repo dependency's branch has a PR. A
// branch with no PR is a normal held item; any other failure is escalated.
func (e *engine) depPRExists(ctx context.Context, it, dep operator.TrackedItem, repo, branch string) bool {
	if branch == "" {
		e.escalate(it.ID, "dependency "+dep.ID+" has no branch recorded")
		return false
	}
	pr, err := e.branchPR(ctx, repo, branch)
	if err != nil {
		e.escalate(it.ID, "dependency "+dep.ID+" PR lookup failed: "+stderrOf(err))
		return false
	}
	return pr != nil
}

// depMerged reports whether a merge-auto dependency's branch PR reads MERGED. A
// branch with no PR yet is a normal held item; any other failure is escalated.
func (e *engine) depMerged(ctx context.Context, it, dep operator.TrackedItem, repo, branch string) bool {
	if branch == "" {
		e.escalate(it.ID, "dependency "+dep.ID+" has no branch recorded")
		return false
	}
	pr, err := e.branchPR(ctx, repo, branch)
	if err != nil {
		e.escalate(it.ID, "dependency "+dep.ID+" PR lookup failed: "+stderrOf(err))
		return false
	}
	return pr != nil && strings.EqualFold(pr.State, prStateMerged)
}
