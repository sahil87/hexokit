package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync/atomic"
	"time"

	"hexokit/internal/inject"
	"hexokit/internal/tmux"

	"github.com/spf13/cobra"
)

// rk mux await <target> — block until any waitable signal fires on the target
// pane, then print a ONE-WORD report and exit. The agent-to-agent half of the
// conversation loop (rk mux send's counterpart): an already-fired signal
// returns immediately (first check before any sleep), and the timeout bounds
// the OBSERVER, never the pane.
//
// Reports: a state from --until (default idle) → that state, exit 0; --file
// appeared (OR-composed) → "file", exit 0; --timeout expired → "running",
// exit 0; the pane died mid-wait → "gone", exit 1 (a fired signal in the same
// tick wins over the death). An uninstrumented pane (no @rk_agent_state) with
// no --file errors immediately — there is nothing observable to wait on.
// --after-active requires observing `active` at least once before an --until
// state counts (the composable fix for the stale-state race when awaiting a
// pane that was just sent to outside `rk mux send --await`). --notify sends a
// Web Push when the signal fires — fail-silent per the rk notify contract.
//
// --any generalizes the target to one-or-more panes (any-of wait): per sweep
// the first pane whose state is in --until wins and the report appends it
// ("waiting %5"); the first dead pane reports "gone %N" (exit 1) when no
// signal fired that sweep; "file"/"running" stay bare. --after-active is
// tracked PER PANE, and an uninstrumented member with no --file fails the
// whole arm on the first sweep. Two targets resolving to the same pane are a
// usage error. Without --any the contract is byte-identical to the
// single-target form.
//
// --ready classifies a booting pane using hook state, an echo from a
// recognized empty composer, or a stable opaque screen (settled). An opaque
// screen is observed without typing. The known Claude login wall reports
// parked, and a pane below the 80x20 probe floor reports narrow. These
// classifications exit 0; callers inspect the report before sending input.

// awaitCmdTimeout caps each tmux read the observer performs (Constitution §I:
// 5-10s for short-lived tmux helpers).
const awaitCmdTimeout = 5 * time.Second

type muxAwaitOpts struct {
	until       string
	file        string
	afterActive bool
	timeout     int
	notify      string
	anyFlag     bool
	ready       bool
	asJSON      bool
}

// awaitFlagAuto is the NoOptDefVal sentinel for --notify (the present.go
// pattern): a bare --notify parses to this sentinel (derive the default
// message) while --notify=x carries x.
const awaitFlagAuto = "\x00auto"

// awaitReasonGone is the envelope reason for a pane that died mid-wait; the
// pane is named in the error message, never in the error object.
const awaitReasonGone = "gone"

// awaitHintCallAgain is the hint a `running` receipt carries (docs/specs/mcp.md
// § Timeout contract: the wait expired, nothing failed — re-arm by calling
// again).
const awaitHintCallAgain = "call again"

// awaitReceipt is the `mux await --json` success document (docs/specs/mcp.md
// § Receipts): the report word, the pane it is about (omitted for the bare
// words file/running), the observe-phase wall time, the ready/narrow detail,
// and the running hint.
type awaitReceipt struct {
	Report    string `json:"report"`
	Target    string `json:"target,omitempty"`
	ElapsedMs int64  `json:"elapsed_ms"`
	Detail    string `json:"detail,omitempty"`
	Hint      string `json:"hint,omitempty"`
}

func newMuxAwaitCmd() *cobra.Command {
	var opts muxAwaitOpts
	cmd := &cobra.Command{
		Use:   "await [--any] <target>... [--until <state>[,<state>]] [--file <path>] [--after-active] [--ready] [--timeout <secs>] [--notify[=msg]]",
		Short: "Block until an agent pane reaches a state (or a file appears)",
		Long: "Block until any waitable signal fires on the target pane, then print a " +
			"one-line report and exit:\n" +
			"  <state>   the pane's " + tmux.AgentStateOption + " reached a state in --until (default idle)\n" +
			"  file      the --file path appeared (OR-composed with the state signal)\n" +
			"  running   --timeout (default 300s, 0 = indefinite) expired — exit 0; the\n" +
			"            timeout bounds the observer, never the pane\n" +
			"  gone      the pane died mid-wait — exit 1\n\n" +
			"The first check runs before any sleep, so an already-fired signal returns " +
			"immediately. --after-active requires observing `active` before an --until " +
			"state counts (closes the stale-state race when awaiting right after a send " +
			"outside `xk mux send --await`). --notify sends a fail-silent Web Push when " +
			"the signal fires.\n\n" +
			"--ready classifies boot readiness. Agent hooks report `ready %N (state)`. " +
			"After the screen settles, an identified empty composer can receive a sentinel. " +
			"An exact echo and verified cleanup report `ready %N (echo)`. " +
			"A stable screen without an identified composer reports `settled %N` without typing; " +
			"capture it before acting. Claude Code's login notice reports `parked %N`. " +
			"A pane below the 80x20 readiness floor reports `narrow %N (WxH)`. " +
			"These classifications exit 0. An uncertain probe returns an error; inspect the input. " +
			"Use --ready before delivery and --until or capture afterward. " +
			"--ready cannot combine with --until/--file/--after-active/--any.\n\n" +
			"With --any the target is one-or-more panes and the observer wakes on the " +
			"FIRST to fire: state reports append the firing pane (`waiting %5`), a " +
			"death reports `gone %N` (exit 1) when no signal fired that sweep, and " +
			"`file`/`running` stay bare. --after-active is tracked per pane, an " +
			"uninstrumented member with no --file fails the whole arm, and two " +
			"targets resolving to the same pane are a usage error.\n\n" +
			"--json emits exactly one JSON document on stdout: on success the receipt " +
			"{\"report\",\"target\"?,\"elapsed_ms\",\"detail\"?,\"hint\"?} — the report word " +
			"inside result, target omitted for the bare words file/running, `call again` " +
			"as running's hint; on failure {\"ok\":false,\"error\":{\"code\",\"message\",\"reason\"?}} " +
			"(gone carries reason \"gone\"). Exit codes are unchanged.\n\n" +
			"Targets: %N (pane), @N (window — resolves to its agent pane), " +
			"=session:window (exact). Bare session:window names are rejected.",
		Args: usageArgs(cobra.MinimumNArgs(1)),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runMuxAwait(cmd, args, opts)
		},
	}
	cmd.Flags().StringVar(&opts.until, "until", tmux.AgentStateIdle.String(),
		"Comma-separated agent states to wake on (active|waiting|idle)")
	cmd.Flags().StringVar(&opts.file, "file", "",
		"Also wake when this path appears (OR-composed with the state signal)")
	cmd.Flags().BoolVar(&opts.afterActive, "after-active", false,
		"Require observing the active state before an --until state counts")
	cmd.Flags().IntVar(&opts.timeout, "timeout", awaitDefaultTimeoutSec,
		"Seconds before reporting running (0 = wait indefinitely)")
	cmd.Flags().StringVar(&opts.notify, "notify", "",
		"Send a Web Push when the signal fires (optional message; default \"agent <target> is <report>\")")
	cmd.Flags().Lookup("notify").NoOptDefVal = awaitFlagAuto
	cmd.Flags().BoolVar(&opts.anyFlag, "any", false,
		"Accept one-or-more targets and wake on the FIRST to fire (report appends the firing pane)")
	cmd.Flags().BoolVar(&opts.ready, "ready", false,
		"Classify boot readiness as ready, settled, parked, narrow, running, or gone")
	cmd.Flags().BoolVar(&opts.asJSON, "json", false,
		"Emit exactly one JSON document on stdout (the report word inside result; the human report line is suppressed)")
	return cmd
}

// awaitDeps are the observer's test seams (the present.go pattern): the
// defaults delegate to internal/tmux / the rk notify send path / the real
// clock, and tests substitute fakes so the whole contract runs tmux-free.
type awaitDeps struct {
	readState func(ctx context.Context, paneID string) (state string, gone bool, err error)
	fileStat  func(path string) bool
	sleep     func(ctx context.Context, d time.Duration) error
	now       func() time.Time
	notify    func(ctx context.Context, title, body string)
}

// muxAwaitDepsFn is the deps seam (the present.go pattern): production builds
// the real tmux/clock/notify deps via prodAwaitDeps; tests substitute fakes so
// the command path runs tmux-free.
var muxAwaitDepsFn = prodAwaitDeps

// prodAwaitDeps builds the production seams targeting the resolved server.
func prodAwaitDeps(server string) awaitDeps {
	return awaitDeps{
		// Each tmux read gets its OWN bounded context (awaitCmdTimeout) — the
		// observer loop itself rides the caller's (unbounded) context, so a wait
		// can outlive any single read by minutes (default --timeout 300s, 0 =
		// indefinite) while no individual read can hang the loop.
		readState: func(ctx context.Context, paneID string) (string, bool, error) {
			rctx, cancel := context.WithTimeout(ctx, awaitCmdTimeout)
			defer cancel()
			return muxReadPaneState(rctx, paneID, server)
		},
		fileStat: func(path string) bool {
			_, err := os.Stat(path)
			return err == nil
		},
		sleep: sleepCtxCmd,
		now:   time.Now,
		// sendNotify's 2xx verdict is the notify verb's receipt; await's
		// --notify stays fire-and-forget, so the bool is dropped here.
		notify: func(ctx context.Context, title, body string) { sendNotify(ctx, title, body) },
	}
}

// muxReadPaneState is the production state read: a pane lookup that maps a
// "can't find pane" failure to gone=true (the pane died mid-wait), and the
// reconciled @rk_pane_agent_state otherwise ("" = unknown/uninstrumented).
func muxReadPaneState(ctx context.Context, paneID, server string) (state string, gone bool, err error) {
	agentState, err := tmux.PaneAgentState(ctx, paneID, server)
	if err != nil && strings.Contains(err.Error(), "can't find pane") {
		return "", true, nil
	}
	return agentState.String(), false, err
}

// awaitPollTick is the observer's internal poll cadence (~2s, matching the
// fab pane await precedent; an internal knob, not a flag). A package var
// SOLELY so tests can shrink it.
var awaitPollTick = 2 * time.Second

// awaitDefaultTimeoutSec is the default --timeout: the fab pane await
// contract's 300s, bounding the observer (never the pane). 0 = indefinite.
const awaitDefaultTimeoutSec = 300

// runMuxAwait is the testable core: parse → resolve → observe → report →
// optionally notify. Under --json every in-RunE failure first writes the
// ok:false envelope to stdout (code from the exit class, reason only for
// gone) and still returns the error, so exit code and stderr are unchanged.
func runMuxAwait(cmd *cobra.Command, args []string, opts muxAwaitOpts) error {
	sink := newSink(cmd)
	fail := func(err error) error {
		if opts.asJSON {
			sink.JSONError(envelopeError{Code: envelopeCodeForErr(err), Message: err.Error()})
		}
		return err
	}
	if !opts.anyFlag && len(args) != 1 {
		return fail(usageError(fmt.Errorf("await takes exactly one target without --any (got %d)", len(args))))
	}
	// --ready is a boot-readiness wait on a single pane — mixing it with the
	// state/file conditions or the multi-target arm has no coherent semantics.
	if opts.ready && (cmd.Flags().Changed("until") || opts.file != "" || opts.afterActive || opts.anyFlag) {
		return fail(usageError(fmt.Errorf("--ready cannot combine with --until, --file, --after-active, or --any")))
	}
	until, err := parseUntilStates(opts.until)
	if err != nil {
		return fail(usageError(err))
	}
	if opts.timeout < 0 {
		return fail(usageError(fmt.Errorf("--timeout must be >= 0 (0 = indefinite)")))
	}

	parent := cmd.Context()
	if parent == nil {
		parent = context.Background()
	}
	defaultServer := muxServer(cmd)
	serverFlag := muxServerFlagValue(cmd)
	serverChanged := cmd.Flags().Changed("server")

	var cache targetResolverCache
	resolved := make([]resolvedCLITarget, 0, len(args))
	for _, arg := range args {
		r, err := resolveMuxTarget(parent, arg, serverFlag, serverChanged, &cache)
		if err != nil {
			return fail(err)
		}
		resolved = append(resolved, r)
	}

	firstSelf := resolved[0].IsSelf
	firstEndpoint := resolved[0].Endpoint
	for _, r := range resolved[1:] {
		if r.IsSelf != firstSelf || (!firstSelf && r.Endpoint != firstEndpoint) {
			return fail(usageError(errors.New("--any cannot mix targets across hosts")))
		}
	}
	if !firstSelf {
		if opts.anyFlag || len(args) > 1 {
			return fail(usageError(errors.New("mux await --any is not available on remote targets")))
		}
		return dispatchRemoteTarget(cmd, args, 0, false, resolved[0])
	}

	type seenKey struct {
		server string
		paneID string
	}
	members := make([]awaitMember, 0, len(resolved))
	panes := make([]string, 0, len(resolved))
	seen := make(map[seenKey]string, len(resolved))
	for _, r := range resolved {
		pt, err := tmux.ParsePaneTarget(r.localMuxTarget())
		if err != nil {
			return fail(usageError(err))
		}
		memberServer := r.Server
		if memberServer == "" {
			memberServer = defaultServer
		}
		ctx, cancel := context.WithTimeout(parent, muxCmdTimeout)
		paneID, err := resolvePaneTarget(ctx, pt, memberServer)
		cancel()
		if err != nil {
			return fail(err)
		}
		k := seenKey{server: memberServer, paneID: paneID}
		if prev, dup := seen[k]; dup {
			return fail(usageError(fmt.Errorf("duplicate target: %s and %s both resolve to pane %s", prev, r.Raw, paneID)))
		}
		seen[k] = r.Raw
		members = append(members, awaitMember{paneID: paneID, server: memberServer})
		panes = append(panes, paneID)
	}

	depsCache := make(map[string]awaitDeps, len(members))
	primaryServer := members[0].server
	deps := muxAwaitDepsFn(primaryServer)
	depsCache[primaryServer] = deps
	depsFor := func(srv string) awaitDeps {
		if d, ok := depsCache[srv]; ok {
			return d
		}
		d := muxAwaitDepsFn(srv)
		depsCache[srv] = d
		return d
	}

	if opts.ready {
		// Only the readiness probe reads screen facts; observer-only waits do
		// not need gig.
		if err := loadGigFacts(parent, "xk mux await --ready"); err != nil {
			return fail(err)
		}
		return runMuxAwaitReady(cmd, parent, primaryServer, panes[0], deps, opts)
	}
	observeStart := deps.now()
	report, firedPane, err := awaitObserveMembers(parent, deps, depsFor, members, awaitParams{
		until:       until,
		file:        opts.file,
		afterActive: opts.afterActive,
		timeout:     time.Duration(opts.timeout) * time.Second,
	})
	observeElapsed := deps.now().Sub(observeStart)

	if opts.asJSON {
		if err != nil {
			reason := ""
			if report == "gone" {
				reason = awaitReasonGone
			}
			sink.JSONError(envelopeError{Code: envelopeCodeForErr(err), Message: err.Error(), Reason: reason})
			// Fall through: a report-bearing failure (gone) still notifies,
			// matching the text path and runMuxAwaitReady.
		} else {
			sink.JSONResult(awaitObserverReceipt(report, firedPane, panes, observeElapsed, opts.anyFlag))
		}
	} else {
		line := report
		if opts.anyFlag && firedPane != "" {
			line = report + " " + firedPane
		}
		if line != "" {
			sink.Dataf("%s\n", line)
		}
	}
	// --notify fires only on a REAL signal (never on a refusal-class error
	// before the wait even started), fail-silent per the rk notify contract.
	if report != "" && cmd.Flags().Changed("notify") {
		msg := opts.notify
		if msg == awaitFlagAuto {
			switch {
			case firedPane != "":
				msg = fmt.Sprintf("agent %s is %s", firedPane, report)
			case opts.anyFlag:
				msg = fmt.Sprintf("await --any is %s", report)
			default:
				msg = fmt.Sprintf("agent %s is %s", panes[0], report)
			}
		}
		deps.notify(parent, "", msg)
	}
	return err
}

// awaitObserverReceipt builds the --json success document for the observer
// path: file/running stay bare (no pane fired); a state word names the single
// target, or under --any the firing pane; running carries the call-again hint.
func awaitObserverReceipt(report, firedPane string, panes []string, elapsed time.Duration, anyFlag bool) awaitReceipt {
	rec := awaitReceipt{Report: report, ElapsedMs: elapsed.Milliseconds()}
	switch report {
	case "file":
	case "running":
		rec.Hint = awaitHintCallAgain
	default:
		if anyFlag {
			rec.Target = firedPane
		} else {
			rec.Target = panes[0]
		}
	}
	return rec
}

// muxAwaitReadyFn is the --ready wait seam (the muxAwaitDepsFn pattern):
// production waits via inject.AwaitReady with the reconciled state reader, the
// "can't find pane" gone predicate (the muxReadPaneState mapping), a
// per-invocation sentinel buffer name, and per-read bounds; tests substitute a
// fake. A --timeout of 0 (indefinite, the family contract) re-arms the bounded
// primitive after each ErrNotReady pass; parked, narrow, and gone break the
// loop, and any other timeout becomes the wait's deadline.
var muxAwaitReadyFn = func(ctx context.Context, server, paneID string, timeout time.Duration) (inject.Readiness, error) {
	opts := inject.ReadyOpts{
		State:      boundedPaneAgentState,
		IsGone:     isPaneGoneErr,
		BufferName: muxReadyBufferNameFn(),
	}
	if timeout > 0 {
		opts.Deadline = timeout
	}
	for {
		readiness, err := muxAwaitReadyOnceFn(ctx, server, paneID, opts)
		if err == nil || !errors.Is(err, inject.ErrNotReady) || timeout > 0 {
			return readiness, err
		}
		if err := ctx.Err(); err != nil {
			return 0, err
		}
	}
}

// muxAwaitReadyOnceFn is one bounded readiness pass inside muxAwaitReadyFn's
// indefinite re-arm loop — a var SOLELY so tests can drive the loop
// verdict-by-verdict without a live tmux.
var muxAwaitReadyOnceFn = func(ctx context.Context, server, paneID string, opts inject.ReadyOpts) (inject.Readiness, error) {
	return inject.AwaitReady(ctx, awaitReadyTmux{}, server, paneID, opts)
}

// muxReadyBufferNameFn derives the sentinel probe's per-invocation buffer name
// (the muxBufferNameFn pattern) so a probe never clobbers a concurrent send
// buffer. A var SOLELY so tests can pin it.
var (
	muxReadyBufferSeq    atomic.Uint64
	muxReadyBufferNameFn = func() string {
		return fmt.Sprintf("rk-ready-%d-%d", os.Getpid(), muxReadyBufferSeq.Add(1))
	}
)

// boundedPaneAgentState is the --ready state reader: the reconciled
// @rk_pane_agent_state, each read under its own short timeout (the await
// observer's per-read discipline — the wait itself may run unbounded).
func boundedPaneAgentState(ctx context.Context, paneID, server string) (string, error) {
	rctx, cancel := context.WithTimeout(ctx, awaitCmdTimeout)
	defer cancel()
	state, err := tmux.PaneAgentState(rctx, paneID, server)
	return state.String(), err
}

// awaitReadyTmux bounds each readiness capture AND sentinel-probe primitive
// (the probe pastes and C-u-clears through SetBuffer/PasteBuffer/SendKeys)
// under its own short timeout. SendEnter and PasteBufferRaw delegate to the
// CLI's shared adapter — unused by AwaitReady, exercised when the same adapter
// feeds a delivery.
type awaitReadyTmux struct{ cliInjectTmux }

func (awaitReadyTmux) CapturePane(ctx context.Context, paneID string, lines int, server string) (tmux.PaneCapture, error) {
	rctx, cancel := context.WithTimeout(ctx, awaitCmdTimeout)
	defer cancel()
	return tmux.CapturePaneInputCtx(rctx, paneID, lines, server)
}

func (a awaitReadyTmux) SetBuffer(ctx context.Context, name, text, server string) error {
	rctx, cancel := context.WithTimeout(ctx, awaitCmdTimeout)
	defer cancel()
	return a.cliInjectTmux.SetBuffer(rctx, name, text, server)
}

func (a awaitReadyTmux) PasteBuffer(ctx context.Context, name, paneID, server string) error {
	rctx, cancel := context.WithTimeout(ctx, awaitCmdTimeout)
	defer cancel()
	return a.cliInjectTmux.PasteBuffer(rctx, name, paneID, server)
}

func (a awaitReadyTmux) SendKeys(ctx context.Context, paneID, server string, keys ...string) error {
	rctx, cancel := context.WithTimeout(ctx, awaitCmdTimeout)
	defer cancel()
	return a.cliInjectTmux.SendKeys(rctx, paneID, server, keys...)
}

func (awaitReadyTmux) PaneSize(ctx context.Context, paneID, server string) (int, int, error) {
	rctx, cancel := context.WithTimeout(ctx, awaitCmdTimeout)
	defer cancel()
	return tmux.PaneSizeCtx(rctx, paneID, server)
}

// readyReport is the shared readiness→report mapping consumed by both
// `rk mux await --ready` and `rk tab new --ready` (word + pane form, the
// stderr diagnostic for the parked/narrow verdicts, and the exit-classifying
// error for `gone`). word and detail decompose line for the --json receipt
// (detail is the parenthesised suffix: "state"/"echo" for ready, "WxH" for
// narrow); line is unchanged for the text consumers.
type readyReport struct {
	line      string // stdout report line (e.g. "ready %5 (state)", "gone")
	word      string // report word (ready, settled, parked, narrow, running, gone)
	detail    string // ready: "state"|"echo"; narrow: "WxH"; else ""
	diag      string // stderr diagnostic ("" when none): parked snippet / narrow remedy
	reportErr error  // non-nil for gone (exit 1); the line still prints first
}

// mapReadyReport classifies one muxAwaitReadyFn verdict into its report. The
// verdicts are the await family's contract: a timeout is `running` (a report,
// not a failure); parked and narrow classify successfully and carry their
// evidence (screen snippet / geometry + remedy) as ungated stderr diagnostics
// — --quiet drops chatter, never actionable diagnostics; gone reports `gone`
// with the error (exit 1). Any other error passes through as (zero, err) and
// aborts without a report line.
func mapReadyReport(paneID string, readiness inject.Readiness, err error) (readyReport, error) {
	switch {
	case err == nil:
		if readiness == inject.ReadyBySettle {
			return readyReport{line: fmt.Sprintf("settled %s", paneID), word: "settled"}, nil
		}
		signal := "state"
		if readiness == inject.ReadyByEcho {
			signal = "echo"
		}
		return readyReport{line: fmt.Sprintf("ready %s (%s)", paneID, signal), word: "ready", detail: signal}, nil
	case errors.Is(err, inject.ErrNotReady):
		return readyReport{line: "running", word: "running"}, nil
	case errors.Is(err, inject.ErrParked):
		// Parked is wake-worthy and returns immediately: the caller must act.
		var parked *inject.ParkedError
		rep := readyReport{line: fmt.Sprintf("parked %s", paneID), word: "parked"}
		if errors.As(err, &parked) && parked.Snippet != "" {
			rep.diag = parked.Snippet + "\n"
		}
		return rep, nil
	case errors.Is(err, inject.ErrNarrow):
		// Narrow is wake-worthy and returns immediately: the pane is below the
		// readiness floor, so the probe cannot be trusted.
		var narrow *inject.NarrowError
		size := ""
		rep := readyReport{word: "narrow"}
		if errors.As(err, &narrow) {
			size = fmt.Sprintf(" (%dx%d)", narrow.Width, narrow.Height)
			rep.detail = fmt.Sprintf("%dx%d", narrow.Width, narrow.Height)
			rep.diag = fmt.Sprintf("pane %s is %dx%d, below the %dx%d readiness floor — resize or relocate the pane and re-run\n",
				paneID, narrow.Width, narrow.Height, inject.ReadyMinCols, inject.ReadyMinRows)
		}
		rep.line = fmt.Sprintf("narrow %s%s", paneID, size)
		return rep, nil
	case errors.Is(err, inject.ErrGone):
		return readyReport{line: "gone", word: "gone", reportErr: err}, nil
	default:
		return readyReport{}, err
	}
}

// runMuxAwaitReady runs the --ready condition: block until the target pane is
// boot-ready, report the outcome (`ready %N (state)` / `ready %N (echo)` / `settled %N` /
// `parked %N` / `narrow %N (WxH)` — exit 0, with the parked screen snippet or
// the narrow geometry + remedy on stderr so the caller can judge the wall or
// resize the pane; `gone` — exit 1), and honor the family's
// timeout report (`running`, exit 0) and --notify machinery (fired on every
// report, fail-silent per the rk notify contract). Under --json the receipt
// carries the report word and detail instead of the text line; gone is the
// ok:false envelope with reason "gone".
func runMuxAwaitReady(cmd *cobra.Command, parent context.Context, server, paneID string, deps awaitDeps, opts muxAwaitOpts) error {
	timeout := time.Duration(opts.timeout) * time.Second
	observeStart := deps.now()
	readiness, err := muxAwaitReadyFn(parent, server, paneID, timeout)
	observeElapsed := deps.now().Sub(observeStart)

	sink := newSink(cmd)
	rep, err := mapReadyReport(paneID, readiness, err)
	if err != nil {
		if opts.asJSON {
			sink.JSONError(envelopeError{Code: envelopeCodeForErr(err), Message: err.Error()})
		}
		return err
	}
	if rep.diag != "" {
		fmt.Fprint(cmd.ErrOrStderr(), rep.diag)
	}
	if opts.asJSON {
		if rep.reportErr != nil {
			// gone: the pane is named in the message, never the error object.
			sink.JSONError(envelopeError{Code: envelopeCodeOperational, Message: rep.reportErr.Error(), Reason: awaitReasonGone})
		} else {
			rec := awaitReceipt{Report: rep.word, Detail: rep.detail, ElapsedMs: observeElapsed.Milliseconds()}
			if rep.word == "running" {
				rec.Hint = awaitHintCallAgain
			} else {
				rec.Target = paneID
			}
			sink.JSONResult(rec)
		}
	} else {
		sink.Dataf("%s\n", rep.line)
	}
	// --notify fires on the report, fail-silent per the rk notify contract.
	if cmd.Flags().Changed("notify") {
		msg := opts.notify
		if msg == awaitFlagAuto {
			msg = fmt.Sprintf("agent %s is %s", paneID, strings.Fields(rep.line)[0])
		}
		deps.notify(parent, "", msg)
	}
	return rep.reportErr
}

// awaitParams are the observer's inputs, already flag-validated.
type awaitParams struct {
	until       []string      // the state set that wakes the observer
	file        string        // OR-composed file-appearance signal ("" = none)
	afterActive bool          // require an active sighting before until states count
	timeout     time.Duration // observer bound; 0 = indefinite
}

// awaitObserve runs the await observer loop over the pane set and returns the
// report word, the firing pane ("" for file/running and for read/timeout-class
// errors), plus the exit-classifying error (nil for state/file/running; a
// plain operational error for gone, after the "gone" report is still returned
// for printing). Each sweep checks BEFORE sleeping so an already-fired signal
// returns immediately, and checks the file signal before the state reads so a
// fired signal wins over a mid-sweep pane death. Within a sweep a death only
// records the first gone pane — a state signal on a later member still wins.
// The first sweep is also the arm validation: a match there is held until
// every member proved observable, and the unobservable error outranks it.
// errUnobservable marks the "nothing observable to wait on" verdict — an
// uninstrumented pane (no @rk_agent_state) with no --file. A sentinel so
// `rk mux send --await`'s grace watch can treat it as a fall-through (the
// delivery already happened; the await phase re-applies the rule itself).
var errUnobservable = errors.New("nothing observable to wait on")

type awaitMember struct {
	paneID string
	server string
}

func awaitObserve(ctx context.Context, deps awaitDeps, panes []string, p awaitParams) (string, string, error) {
	members := make([]awaitMember, len(panes))
	for i, paneID := range panes {
		members[i] = awaitMember{paneID: paneID}
	}
	return awaitObserveMembers(ctx, deps, func(string) awaitDeps { return deps }, members, p)
}

func awaitObserveMembers(
	ctx context.Context,
	deps awaitDeps,
	depsFor func(server string) awaitDeps,
	members []awaitMember,
	p awaitParams,
) (string, string, error) {
	var deadline time.Time
	if p.timeout > 0 {
		deadline = deps.now().Add(p.timeout)
	}
	seenActive := make(map[int]bool, len(members)) // --after-active is per member
	instrumentedChecked := false
	until := make(map[string]bool, len(p.until))
	for _, s := range p.until {
		until[s] = true
	}

	for {
		// 1. File signal first — a fired signal wins over a mid-sweep pane death.
		if p.file != "" && deps.fileStat(p.file) {
			return "file", "", nil
		}
		// 2. State sweep — panes in listed order; the first --until match wins.
		// The FIRST sweep doubles as the arm validation: a match found there is
		// held until every member has been checked observable, so an
		// uninstrumented member fails the whole arm even when an earlier pane
		// has already fired (the unobservable error outranks a held match).
		firstSweep := !instrumentedChecked
		gonePane := ""
		heldState, heldPane := "", ""
		for idx, member := range members {
			paneID := member.paneID
			state, gone, err := depsFor(member.server).readState(ctx, paneID)
			if err != nil {
				return "", "", fmt.Errorf("read pane state: %w", err)
			}
			if gone {
				if gonePane == "" {
					gonePane = paneID
				}
				continue
			}
			if firstSweep && state == "" && p.file == "" {
				// An uninstrumented pane with no --file has nothing observable
				// to wait on — error immediately rather than polling forever.
				return "", "", fmt.Errorf("%w: pane %s carries no %s and no --file was given", errUnobservable, paneID, tmux.AgentStateOption)
			}
			if state == tmux.AgentStateActive.String() {
				seenActive[idx] = true
			}
			if until[state] && (!p.afterActive || seenActive[idx]) {
				if !firstSweep {
					return state, paneID, nil
				}
				if heldPane == "" {
					heldState, heldPane = state, paneID
				}
			}
		}
		instrumentedChecked = true
		if heldPane != "" {
			return heldState, heldPane, nil
		}
		// 3. Death — reported only when no signal fired this sweep.
		if gonePane != "" {
			return "gone", gonePane, fmt.Errorf("pane %s is gone", gonePane)
		}
		// 4. Timeout — the observer's own bound; `running` is a report, not a
		// failure (exit 0).
		if p.timeout > 0 && !deps.now().Before(deadline) {
			return "running", "", nil
		}
		if err := deps.sleep(ctx, awaitPollTick); err != nil {
			return "", "", err
		}
	}
}

// parseUntilStates validates a --until value: a comma-separated set of known
// agent states, no duplicates, non-empty.
func parseUntilStates(s string) ([]string, error) {
	seen := map[string]bool{}
	var out []string
	for _, tok := range strings.Split(s, ",") {
		tok = strings.TrimSpace(tok)
		if tmux.ParseAgentState(tok) == tmux.AgentStateUnknown {
			return nil, fmt.Errorf("unknown --until state %q (valid: active, waiting, idle)", tok)
		}
		if seen[tok] {
			return nil, fmt.Errorf("--until lists %q twice", tok)
		}
		seen[tok] = true
		out = append(out, tok)
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("--until must name at least one state")
	}
	return out, nil
}

// sleepCtxCmd sleeps for d, aborting early with ctx.Err() on cancellation —
// the await observer's tick and send's grace watch both wait through it.
func sleepCtxCmd(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}
