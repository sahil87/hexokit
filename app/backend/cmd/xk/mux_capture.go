package main

import (
	"context"
	"fmt"
	"strings"
	"time"

	"hexokit/internal/promptscan"
	"hexokit/internal/tmux"

	"github.com/spf13/cobra"
)

// rk mux capture <target> — capture the last N lines of a pane's scrollback as
// PLAIN text (no -e ANSI escapes — agent-consumable output), with substrate-only
// enrichment: the pane's cwd and its reconciled @rk_agent_state (+ duration).
// fab's change/stage fields are deliberately NOT ported — those are
// choreography facts read from .fab-status.yaml, fab's layer (cli-layering.md
// delegation rule 1). No daemon dependency: tmux is addressed directly from the
// caller's context (the rk present pattern).
//
// Output shapes: default is the header block
//
//	--- pane %5 ---
//	cwd: /home/x/code/repo | agent: idle (5m)
//	---
//	<content>
//
// (the context line joins only the parts that resolved and is omitted entirely
// when empty); --raw prints the captured text only, byte-identical to tmux's
// output; --json emits the metadata wrapper inside the standard
// {"ok","result"} envelope. A duration shows for idle and
// waiting (the rollupAgentState semantics — how long at rest / how long the
// human has been the blocker), never for active. Exit codes follow the toolkit
// convention: 0 success, 1 operational (missing pane, tmux failure), 2 usage.
//
// --classify adds a pending-prompt classification of the captured text
// (promptscan) — a `question:` header line, or a `questions` object under
// --json. It is substrate, not policy: any resolvable pane classifies
// regardless of agent state, rk never answers what it finds, and `none` is a
// report (exit 0), not a failure. --raw stays unannotated by contract.

var (
	muxCaptureLinesFlag    int
	muxCaptureJSONFlag     bool
	muxCaptureRawFlag      bool
	muxCaptureClassifyFlag bool
)

var muxCaptureCmd = &cobra.Command{
	Use:   "capture <target> [-l <lines>] [--json | --raw] [--classify]",
	Short: "Capture a pane's scrollback with substrate context",
	Long: "Capture the last N lines of the target pane's scrollback (default 50) as " +
		"plain text — no ANSI escapes — enriched with substrate facts only: the " +
		"pane's cwd and its reconciled " + tmux.AgentStateOption + " with idle/waiting duration. " +
		"--raw prints the captured text only (byte-identical to tmux's output); " +
		"--json emits the metadata wrapper inside the standard {\"ok\":true,\"result\":…} envelope. The content is never trimmed.\n\n" +
		"--classify scans the captured text for a pending prompt (yes/no, numbered " +
		"menu, colon prompt, open question, press-key) and reports the indicator " +
		"class with the matched line, or none with a reason — as a question: header " +
		"line, or a questions object under --json. It also reads the composer (the " +
		"harness's input line) from an attribute-preserving capture: a composer object " +
		"{text, ghost} under --json (null when no composer line was found), a composer: " +
		"line otherwise. Ghost marks a suggestion or placeholder drawn by the harness. " +
		"xk mux send refuses a recognized draft. Any pane classifies regardless of agent state. " +
		"Not combinable with --raw.\n\n" +
		"Targets: %N (pane), @N (window — resolves to its agent pane), " +
		"=session:window (exact). Bare session:window names are rejected.",
	Example: `  xk mux capture %5
  xk mux capture @3 --lines 200
  xk mux capture %5 --raw
  xk mux capture %5 --json
  xk mux capture %5 --lines 20 --classify --json`,
	Args: usageArgs(cobra.ExactArgs(1)),
	RunE: func(cmd *cobra.Command, args []string) error {
		return runMuxCapture(cmd, args[0])
	},
}

func init() {
	muxCaptureCmd.Flags().IntVarP(&muxCaptureLinesFlag, "lines", "l", 50,
		"Number of scrollback lines to capture")
	muxCaptureCmd.Flags().BoolVar(&muxCaptureJSONFlag, "json", false,
		"Output as JSON with metadata")
	muxCaptureCmd.Flags().BoolVar(&muxCaptureRawFlag, "raw", false,
		"Output the captured text only, byte-identical to tmux's output")
	muxCaptureCmd.Flags().BoolVar(&muxCaptureClassifyFlag, "classify", false,
		"Classify the captured text for a pending prompt")
	muxCaptureCmd.MarkFlagsMutuallyExclusive("json", "raw")
	muxCaptureCmd.MarkFlagsMutuallyExclusive("classify", "raw")
}

// muxCapture*Fn are package-level seams so runMuxCapture can be tested without
// a live tmux server (the mux_send.go pattern); the defaults delegate to
// internal/tmux. muxCaptureNowFn anchors duration math so tests are
// deterministic.
var (
	muxCapturePaneFn = func(ctx context.Context, paneID string, lines int, server string) (string, error) {
		return tmux.CapturePanePlainCtx(ctx, paneID, lines, server)
	}
	// muxCaptureEscapedFn is the attribute-preserving capture --classify reads
	// the composer from; a plain capture cannot tell a dim suggestion from
	// typed text, and the cursor geometry picks the live input row over
	// prompt-like rows above it.
	muxCaptureEscapedFn = func(ctx context.Context, paneID string, lines int, server string) (tmux.PaneCapture, error) {
		return tmux.CapturePaneInputCtx(ctx, paneID, lines, server)
	}
	muxCaptureFactsFn = func(ctx context.Context, paneID, server string) (tmux.PaneFacts, error) {
		return tmux.PaneFactsCtx(ctx, paneID, server)
	}
	muxCaptureNowFn = func() time.Time { return time.Now() }
)

// muxCaptureJSON is the --json output shape: agent_state and
// agent_state_duration are null when the pane is uninstrumented (or carries no
// duration-bearing state); questions is present only under --classify so the
// six-key shape stays byte-identical for callers that never asked.
type muxCaptureJSON struct {
	Pane               string               `json:"pane"`
	Lines              int                  `json:"lines"`
	Content            string               `json:"content"`
	CWD                string               `json:"cwd"`
	AgentState         *string              `json:"agent_state"`
	AgentStateDuration *string              `json:"agent_state_duration"`
	Questions          *muxCaptureQuestions `json:"questions,omitempty"`
	// Composer is present only under --classify: what the harness's input
	// line holds and whether it is the harness's own dim text, or null when
	// no composer line was found (a reader must never take unknown for empty:
	// `rk mux send` refuses an identified draft).
	Composer *promptscan.Composer `json:"composer,omitempty"`
}

// muxCaptureQuestions is the fixed-shape classification contract fab-kit's
// `fab pane questions` is to consume structurally: indicator is a promptscan
// class name or "none"; snippet is "" and reason non-null exactly when none.
type muxCaptureQuestions struct {
	Indicator string  `json:"indicator"`
	Snippet   string  `json:"snippet"`
	Reason    *string `json:"reason"`
	// Input is "keys" for a select menu (answer with --key Enter/Up/Down,
	// never typed text); Highlighted is the option under its cursor. Both
	// are absent for every other class, keeping the fixed shape.
	Input       string `json:"input,omitempty"`
	Highlighted int    `json:"highlighted,omitempty"`
}

func newMuxCaptureQuestions(r promptscan.Result) *muxCaptureQuestions {
	q := &muxCaptureQuestions{Indicator: r.Indicator, Snippet: r.Snippet, Input: r.Input, Highlighted: r.Highlighted}
	if r.Reason != "" {
		q.Reason = &r.Reason
	}
	return q
}

// formatQuestionLine renders the human `question:` header line.
func formatQuestionLine(r promptscan.Result) string {
	if r.Indicator == promptscan.IndicatorNone {
		return "question: none (" + r.Reason + ")"
	}
	return "question: " + r.Indicator + " — " + r.Snippet
}

// runMuxCapture is the testable core: parse → resolve → capture → enrich →
// render (human / json / raw).
func runMuxCapture(cmd *cobra.Command, target string) error {
	parent := cmd.Context()
	if parent == nil {
		parent = context.Background()
	}
	res, err := resolveMuxTarget(parent, target, muxServerFlag, cmd.Flags().Changed("server"), nil)
	if err != nil {
		return err
	}
	if muxCaptureLinesFlag < 1 {
		return usageError(fmt.Errorf("--lines must be >= 1"))
	}
	if !res.IsSelf {
		return dispatchRemoteTarget(cmd, []string{target}, 0, false, res)
	}
	pt, err := tmux.ParsePaneTarget(res.localMuxTarget())
	if err != nil {
		return usageError(err)
	}

	ctx, cancel := context.WithTimeout(parent, muxCmdTimeout)
	defer cancel()

	server := res.Server
	if server == "" {
		server = muxServer()
	}
	sink := newSink(cmd)

	paneID, err := resolvePaneTarget(ctx, pt, server)
	if err != nil {
		return err
	}

	content, err := muxCapturePaneFn(ctx, paneID, muxCaptureLinesFlag, server)
	if err != nil {
		return fmt.Errorf("capture-pane: %w", err)
	}

	// --raw is byte-identical to tmux's output — no enrichment, no header.
	if muxCaptureRawFlag {
		sink.Dataf("%s", content)
		return nil
	}

	facts, err := muxCaptureFactsFn(ctx, paneID, server)
	if err != nil {
		return fmt.Errorf("read pane context: %w", err)
	}

	// Duration follows the sessions rollup semantics: emitted for any known
	// state with epoch > 0, active included — a lost write on a live agent is
	// otherwise invisible downstream.
	var duration string
	if facts.AgentState != tmux.AgentStateUnknown && facts.AgentStateEpoch > 0 {
		duration = tmux.FormatAgentDuration(muxCaptureNowFn().Unix() - facts.AgentStateEpoch)
	}

	var classification promptscan.Result
	var composer promptscan.Composer
	if muxCaptureClassifyFlag {
		// Only --classify reads screen facts; a raw or plain capture does not
		// need gig.
		if err := loadGigFacts(ctx, "xk mux capture --classify"); err != nil {
			return err
		}
		classification = promptscan.Scan(content)
		// A failed escaped capture leaves the composer unknown rather than
		// failing a classification the plain capture already answered.
		if frame, err := muxCaptureEscapedFn(ctx, paneID, muxCaptureLinesFlag, server); err == nil {
			composer = promptscan.ScanComposerAtCursor(frame.Text, frame.VisibleStart, frame.CursorRow)
		}
	}

	if muxCaptureJSONFlag {
		out := muxCaptureJSON{
			Pane:    paneID,
			Lines:   muxCaptureLinesFlag,
			Content: content,
			CWD:     facts.CWD,
		}
		if facts.AgentState != tmux.AgentStateUnknown {
			state := facts.AgentState.String()
			out.AgentState = &state
		}
		if duration != "" {
			out.AgentStateDuration = &duration
		}
		if muxCaptureClassifyFlag {
			out.Questions = newMuxCaptureQuestions(classification)
			out.Composer = &composer
		}
		return sink.Envelope(out, nil)
	}

	stateStr := ""
	if facts.AgentState != tmux.AgentStateUnknown {
		stateStr = facts.AgentState.String()
	}
	renderMuxCaptureHuman(sink, paneID, facts.CWD, stateStr, duration, content, muxCaptureClassifyFlag, classification, composer)
	return nil
}

func renderMuxCaptureHuman(
	sink outputSink,
	paneID, cwd, agentState, duration, content string,
	classify bool,
	classification promptscan.Result,
	composer promptscan.Composer,
) {
	sink.Dataf("--- pane %s ---\n", paneID)
	var parts []string
	if cwd != "" {
		parts = append(parts, "cwd: "+cwd)
	}
	if agentState != "" {
		state := agentState
		if duration != "" {
			state += " (" + duration + ")"
		}
		parts = append(parts, "agent: "+state)
	}
	if len(parts) > 0 {
		sink.Dataf("%s\n", strings.Join(parts, " | "))
	}
	if classify {
		sink.Dataf("%s\n", formatQuestionLine(classification))
		// The human form prints the line only for a composer holding text;
		// the --json form is what runs read, and it carries the empty object
		// and null for unknown.
		switch {
		case !composer.Found, composer.Text == "":
		case composer.Ghost:
			sink.Dataf("composer: %s (ghost text the harness drew, not input)\n", composer.Text)
		default:
			sink.Dataf("composer: %s (typed, unsubmitted)\n", composer.Text)
		}
	}
	sink.Dataf("---\n")
	sink.Dataf("%s", content)
}
