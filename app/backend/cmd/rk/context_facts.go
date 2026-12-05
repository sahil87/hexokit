package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"rk/internal/agentcontext"
	"rk/internal/gitinfo"
	"rk/internal/tmux"
	"rk/internal/transcript"
	"rk/internal/validate"
)

const contextGitTimeout = 5 * time.Second

var contextPaneFactsFn = tmux.PaneFactsCtx

func saveContextFacts(ctx context.Context, sink outputSink) agentcontext.Facts {
	var facts agentcontext.Facts
	readContextPane(ctx, &facts, sink)
	cwd, err := os.Getwd()
	if err != nil {
		sink.Notef("working directory capture skipped: %v\n", err)
		return facts
	}
	facts.CWD = cwd
	readContextGit(ctx, &facts, sink)
	return facts
}

func readContextPane(ctx context.Context, facts *agentcontext.Facts, sink outputSink) {
	pane := os.Getenv("TMUX_PANE")
	if !tmux.ValidPaneID(pane) {
		return
	}
	prefix, server, ok := callerContext()
	if !ok || !filepath.IsAbs(prefix[1]) || validate.ValidateServerName(server) != "" {
		return
	}
	paneCtx, cancel := context.WithTimeout(ctx, ownTabTimeout)
	defer cancel()
	current, err := contextPaneFactsFn(paneCtx, pane, server)
	if err != nil {
		sink.Notef("agent session capture skipped: %q\n", err)
		return
	}
	if current.AgentProvider == "" || current.AgentSessionRef == "" {
		return
	}
	facts.Agent = current.AgentProvider
	facts.AgentSession = current.AgentProvider + ":" + current.AgentSessionRef
	if path, err := transcript.FileBackedPath(current.AgentProvider, current.AgentSessionRef); err == nil {
		facts.Transcript, _ = filepath.Abs(path)
	}
}

func readContextGit(ctx context.Context, facts *agentcontext.Facts, sink outputSink) {
	gitCtx, cancel := context.WithTimeout(ctx, contextGitTimeout)
	defer cancel()
	facts.Repo = gitinfo.MainWorktreeRoot(gitCtx, facts.CWD)

	cmd := exec.CommandContext(gitCtx, "git", "-C", facts.CWD, "rev-parse", "--revs-only", "HEAD", "--symbolic-full-name", "HEAD", "--")
	out, err := cmd.Output()
	if err == nil {
		head, ref, _ := strings.Cut(strings.TrimSpace(string(out)), "\n")
		facts.Head = head
		if branch, ok := strings.CutPrefix(ref, "refs/heads/"); ok {
			facts.Branch = branch
		}
		if facts.Repo == "" {
			sink.Notef("git repository root capture skipped for %q\n", facts.CWD)
		}
		return
	}
	if facts.Repo != "" {
		// An unborn HEAD has a branch name but no revision for rev-parse.
		branch := exec.CommandContext(gitCtx, "git", "-C", facts.CWD, "symbolic-ref", "--quiet", "HEAD")
		if ref, branchErr := branch.Output(); branchErr == nil {
			if name, ok := strings.CutPrefix(strings.TrimSpace(string(ref)), "refs/heads/"); ok {
				facts.Branch = name
			}
		}
	}
	sink.Notef("git revision capture skipped for %q: %v\n", facts.CWD, err)
}
