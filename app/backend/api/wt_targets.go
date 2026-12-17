package api

import (
	"context"
	"net/http"
	"time"

	"hexokit/internal/gitinfo"
	"hexokit/internal/prstatus"
	"hexokit/internal/tmux"
	"hexokit/internal/validate"
)

// wtTargetsTimeout bounds the local tmux + git target collection per request
// (Constitution § Process Execution: <= 5s API cap).
const wtTargetsTimeout = 5 * time.Second

type wtTargetsResponse struct {
	InGitRepo   bool                     `json:"inGitRepo"`
	RepoRoot    string                   `json:"repoRoot"`
	Head        *gitinfo.WtHeadInfo      `json:"head"`
	DefaultBase string                   `json:"defaultBase"`
	Branches    []gitinfo.WtBranchEntry  `json:"branches"`
	Tags        []gitinfo.WtTagEntry     `json:"tags"`
	PRs         []prstatus.OpenPRSummary `json:"prs"`
}

// handleWtTargets serves local-only git target metadata for the Cmd+T / Cmd+D
// worktree options picker without running any network or `gh` subprocesses.
//
//	GET /api/git/wt-targets?server=<srv>&session=<ses>[&windowId=@N]
//	200: {"inGitRepo":false} outside git repos / missing sessions
//	200: {"inGitRepo":true, "repoRoot", "head", "defaultBase", "branches", "tags", "prs"}
//	400: invalid session name or windowId
func (s *Server) handleWtTargets(w http.ResponseWriter, r *http.Request) {
	server := serverFromRequest(r)
	session := r.URL.Query().Get("session")
	windowID := r.URL.Query().Get("windowId")

	if windowID != "" {
		if errMsg := validate.ValidateWindowID(windowID, "Window ID"); errMsg != "" {
			writeError(w, http.StatusBadRequest, errMsg)
			return
		}
	}
	if session != "" {
		if errMsg := validate.ValidateName(session, "Session name"); errMsg != "" {
			writeError(w, http.StatusBadRequest, errMsg)
			return
		}
	}
	if session == "" && windowID == "" {
		writeJSON(w, http.StatusOK, map[string]bool{"inGitRepo": false})
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), wtTargetsTimeout)
	defer cancel()

	cwd := resolveWtTargetCwd(ctx, s.tmux, server, session, windowID)
	if cwd == "" {
		writeJSON(w, http.StatusOK, map[string]bool{"inGitRepo": false})
		return
	}

	targets := gitinfo.CollectWtTargets(ctx, cwd)
	if !targets.InGitRepo {
		writeJSON(w, http.StatusOK, map[string]bool{"inGitRepo": false})
		return
	}

	branches := make([]gitinfo.WtBranchEntry, 0, len(targets.Branches))
	for _, b := range targets.Branches {
		if b.Worktree != nil {
			if _, errMsg := resolveWorkingDir(b.Worktree.Path); errMsg != "" {
				b.Worktree = nil
			}
		}
		branches = append(branches, b)
	}

	tags := targets.Tags
	if tags == nil {
		tags = []gitinfo.WtTagEntry{}
	}

	var prs []prstatus.OpenPRSummary
	if s.prStatus != nil && targets.OriginNWO != "" {
		prs = s.prStatus.OpenPRsForRepo(targets.OriginNWO)
	}
	if prs == nil {
		prs = []prstatus.OpenPRSummary{}
	}

	writeJSON(w, http.StatusOK, wtTargetsResponse{
		InGitRepo:   true,
		RepoRoot:    targets.RepoRoot,
		Head:        targets.Head,
		DefaultBase: targets.DefaultBase,
		Branches:    branches,
		Tags:        tags,
		PRs:         prs,
	})
}

func resolveWtTargetCwd(ctx context.Context, ops TmuxOps, server, session, windowID string) string {
	if ops == nil {
		return ""
	}
	if windowID != "" {
		if session != "" {
			if windows, err := ops.ListWindows(ctx, session, server); err == nil {
				for _, win := range windows {
					if win.WindowID == windowID {
						if cwd := windowCwd(win); cwd != "" {
							return cwd
						}
					}
				}
			}
		}
		if resolvedSession, err := ops.ResolveWindowSession(ctx, server, windowID); err == nil && resolvedSession != "" {
			if windows, lerr := ops.ListWindows(ctx, resolvedSession, server); lerr == nil {
				for _, win := range windows {
					if win.WindowID == windowID {
						if cwd := windowCwd(win); cwd != "" {
							return cwd
						}
					}
				}
			}
		}
	}
	if session == "" {
		return ""
	}
	windows, err := ops.ListWindows(ctx, session, server)
	if err != nil || len(windows) == 0 {
		return ""
	}
	win := windows[0]
	for _, w := range windows {
		if w.IsActiveWindow {
			win = w
			break
		}
	}
	return windowCwd(win)
}

var _ = tmux.WindowInfo{}
