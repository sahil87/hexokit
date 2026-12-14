package main

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"hexokit/internal/agentcontext"
	"hexokit/internal/gigfacts"
	"hexokit/internal/gigsettings"
	"hexokit/internal/gitinfo"
	"hexokit/internal/tmux"
)

const (
	contextGitTimeout        = 5 * time.Second
	contextTranscriptTimeout = time.Second
)

var (
	contextPaneIdentityFn = tmux.PaneIdentityAtSocketCtx
	contextPaneWindowFn   = func(ctx context.Context, prefix []string, pane string) (string, error) {
		return ownTabDisplayValue(ctx, prefix, pane, "#{window_id}")
	}
)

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
	if !ok || !filepath.IsAbs(prefix[1]) {
		return
	}
	paneCtx, cancel := context.WithTimeout(ctx, ownTabTimeout)
	defer cancel()
	if windowID, werr := contextPaneWindowFn(paneCtx, prefix, pane); werr != nil {
		sink.Notef("tab URL capture skipped: %q\n", werr)
	} else if u := formatLocalTabURL(resolveCanonicalOrigin(ctx), server, windowID); u != "" {
		facts.TabURL = u
	}
	provider, ref, err := contextPaneIdentityFn(paneCtx, pane, prefix[1])
	if err != nil {
		sink.Notef("agent session capture skipped: %q\n", err)
		return
	}
	if provider == "" || ref == "" {
		return
	}
	facts.Agent = provider
	facts.AgentSession = provider + ":" + ref
	transcriptCtx, cancelTranscript := context.WithTimeout(ctx, contextTranscriptTimeout)
	defer cancelTranscript()
	loc, err := gigfacts.ChatPath(transcriptCtx, provider+":"+ref)
	switch {
	case err == nil && loc.Kind == gigfacts.ChatKindFile:
		// Only a stable file is stamped: gig's export files live one hour,
		// and a durable context note must not carry a path that expires.
		facts.Transcript, _ = filepath.Abs(loc.Path)
	case err == nil:
		// kind export — nothing stamped, no note (an optional fact).
	case transcriptCtx.Err() != nil:
		// The deadline check reads the LOCAL context: gigsettings classifies
		// a timeout as UnavailableError, so the caller's own expiry is the
		// reliable deadline signal.
		sink.Notef("transcript path capture skipped: %v\n", transcriptCtx.Err())
	case errors.Is(err, gigsettings.ErrNotInstalled):
		// An optional fact never fails the save — a missing gig only notes
		// the install hint.
		sink.Notef("transcript path capture skipped: %s\n", gigfacts.InstallHint("reading an agent chat"))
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
