package operatorloop

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode/utf8"

	"hexokit/internal/cron"
	"hexokit/internal/operator"
	"hexokit/internal/shellq"
	"hexokit/internal/tmux"
)

// exec.go — the body of the hidden `rk operator run-exec` wrapper: it runs
// inside the run window, so it (not the daemon) is the run's parent and the
// only writer of the run's end state. It never touches the cron log — the tick
// transcribes the record it leaves behind.

const (
	// ExecCeiling bounds a hung provider; normal runs take seconds to minutes.
	ExecCeiling = 2 * time.Hour

	// failureTailBytes caps the log tail carried into a failure note.
	failureTailBytes = 400

	maxOutcomeLineBytes = 64 * 1024

	// Exit statuses the wrapper records when the child produced none.
	exitStartFailed = 127
	exitTimedOut    = 124

	killWaitDelay = 2 * time.Second

	notifyTitle = "operator run failed"

	tmuxSocketUnset  = "unset"
	headerPrefix     = "run-exec:"
	headerSocketWarn = " WARNING: TMUX socket does not match --server"
)

// originalTMUXFn is the wrapper's $TMUX as captured before internal/tmux's
// init() stripped it; a seam so tests choose it.
var originalTMUXFn = func() string { return tmux.OriginalTMUX }

// lastLoopOutcomeFn returns the outcome of the newest own line of the run's
// loop entry in the server's cron delivery log; ok is false when the log has
// none or cannot be read. A seam so tests feed the log.
var lastLoopOutcomeFn = lastLoopOutcome

// Only the stream bullet can introduce an outcome after prose on the same line.
var outcomeLine = regexp.MustCompile("(?:^|•)[\\s\\p{Z}•*>-]*?(\\*\\*|__|`)?[\\s\\p{Z}]*(?:(outcome:)(.*)|out$)")

var outcomeDecoration = regexp.MustCompile("(?:[\\s\\p{Z}]*(?:\\*\\*|__|`))+$")

// ExecOptions configures one wrapper invocation.
type ExecOptions struct {
	Server string
	RunID  string
	// Argv is the launcher command, run with the brief on stdin.
	Argv []string
	// Stdout and Stderr are the window's streams; the child's output is
	// tee'd to them and to the run log.
	Stdout, Stderr io.Writer
	// Ceiling overrides ExecCeiling (tests).
	Ceiling time.Duration
	// Notify is the fail-silent push on a failed run; nil sends nothing.
	Notify func(ctx context.Context, title, body string)
	// Pass runs the deterministic engine before any launcher.
	Pass func(ctx context.Context) (*PassRecord, error)
	// OwnedIDs identifies ledger ids whose pane conditions the engine handles.
	OwnedIDs func(ctx context.Context) (map[string]bool, error)
	// QueueEntries returns the autopilot queue entries the brief marks queue
	// items with.
	QueueEntries func(ctx context.Context) (map[string]operator.QueueEntry, error)
	// CanonicalOrigin returns the host's canonical origin for pane tab_url
	// lines in the brief; nil or empty degrades to short `{server}/@N`.
	CanonicalOrigin func(ctx context.Context) string
	// PaneWindows maps live pane IDs ("%N") to window IDs ("@M") on Server for
	// pane tab_url lines in the brief; nil omits tab_url unless scope carries it.
	PaneWindows func(ctx context.Context) map[string]string
	// SetupError is an environment-construction failure discovered before the
	// wrapper could build its mechanical pass. Exec still records start and end.
	SetupError error
}

// ExecResult is what the wrapper recorded.
type ExecResult struct {
	ExitCode int
	Outcome  string
	Failed   bool
}

// Exec runs the launcher for a run: record the start, feed the brief to the
// launcher's stdin, tee its output to the run log, then record the end. A run
// that exits non-zero or prints no outcome line leaves a `run failed` note on
// every changed item still in the ledger and sends a push — the check already
// consumed those items' edges, so nothing else would surface the failure.
func Exec(ctx context.Context, opts ExecOptions) (ExecResult, error) {
	if len(opts.Argv) == 0 {
		return ExecResult{}, errors.New("run-exec needs a launcher command after --")
	}
	dir, err := Dir(ctx, opts.Server)
	if err != nil {
		return ExecResult{}, err
	}
	recPath, err := RecordPath(dir, opts.RunID)
	if err != nil {
		return ExecResult{}, err
	}
	briefPath, _ := BriefPath(dir, opts.RunID)
	logPath, _ := LogPath(dir, opts.RunID)

	if err := UpdateRecord(recPath, func(r *Record) { r.StartedAt = FormatTime(nowTime()) }); err != nil {
		return ExecResult{}, fmt.Errorf("recording run start: %w", err)
	}

	exit, outcome := 0, ""
	launch := true
	if opts.SetupError != nil {
		exit, launch = exitStartFailed, false
	} else if opts.Pass != nil {
		var actions int
		launch, actions, err = mechanicalPhase(ctx, opts, recPath, briefPath)
		if err != nil {
			exit, launch = exitStartFailed, false
		} else if !launch {
			outcome = fmt.Sprintf("mechanical · %d actions", actions)
		}
	}
	if launch {
		exit, outcome = runLauncher(ctx, opts, briefPath, logPath)
	}
	res := ExecResult{ExitCode: exit, Outcome: outcome, Failed: exit != 0 || outcome == ""}

	rec, _ := ReadRecord(recPath)
	if res.Failed {
		reportFailure(ctx, opts, rec, exit, logPath)
	} else if launch {
		noteCleanRun(ctx, opts, rec, logPath)
	}
	if err := UpdateRecord(recPath, func(r *Record) {
		r.EndedAt = FormatTime(nowTime())
		r.ExitCode = &exit
		r.Outcome = outcome
	}); err != nil {
		return res, fmt.Errorf("recording run end: %w", err)
	}
	return res, nil
}

func mechanicalPhase(ctx context.Context, opts ExecOptions, recPath, briefPath string) (launch bool, actions int, err error) {
	rec, err := ReadRecord(recPath)
	if err != nil {
		return false, 0, err
	}
	pass, passErr := opts.Pass(ctx)
	if pass == nil {
		pass = &PassRecord{}
	}
	if pass.Escalations == nil {
		pass.Escalations = []string{}
	}
	if passErr != nil {
		pass.Error = passErr.Error()
	}
	actions = pass.Actions
	changes := rec.Changes
	if len(changes) == 0 {
		for _, id := range rec.Changed {
			changes = append(changes, ChangeRecord{ID: id})
		}
	}
	owned := map[string]bool{}
	if opts.OwnedIDs != nil {
		ids, err := opts.OwnedIDs(ctx)
		if err != nil {
			pass.Error = strings.TrimSpace(pass.Error + "; " + err.Error())
		} else {
			owned = ids
		}
	}
	var queue map[string]operator.QueueEntry
	if opts.QueueEntries != nil {
		entries, err := opts.QueueEntries(ctx)
		if err != nil {
			pass.Error = strings.TrimSpace(pass.Error + "; " + err.Error())
		} else {
			queue = entries
		}
	}
	statePath, err := statePathFn(ctx, opts.Server)
	if err != nil {
		return false, 0, err
	}
	state, err := loadStateFn(statePath)
	if err != nil {
		return false, 0, err
	}
	judgment, suppressed := judgmentSet(changes, pass, state, owned, queue)
	if err := UpdateRecord(recPath, func(r *Record) {
		r.Pass = pass
		r.Judgment = judgmentRecords(judgment)
		r.Suppressed = suppressed
	}); err != nil {
		return false, 0, fmt.Errorf("recording mechanical pass: %w", err)
	}
	if len(judgment) == 0 {
		return false, actions, nil
	}
	var canonicalOrigin string
	if opts.CanonicalOrigin != nil {
		canonicalOrigin = opts.CanonicalOrigin(ctx)
	}
	var paneWindows map[string]string
	if opts.PaneWindows != nil {
		paneWindows = opts.PaneWindows(ctx)
	}
	brief := operator.RenderBrief(operator.BriefInput{
		State: state, Server: opts.Server, Now: nowTime(), Changed: judgment, Queue: queue,
		CanonicalOrigin: canonicalOrigin, PaneWindows: paneWindows,
	})
	if err := writeFile(briefPath, []byte(brief)); err != nil {
		return false, 0, fmt.Errorf("writing judgment brief: %w", err)
	}
	return true, actions, nil
}

// runLauncher executes the launcher and returns its exit status and the last
// `outcome:` line it printed. SIGTERM/SIGHUP/SIGINT (the window being killed)
// stop the child and are recorded like any other end.
func runLauncher(parent context.Context, opts ExecOptions, briefPath, logPath string) (int, string) {
	ceiling := opts.Ceiling
	if ceiling <= 0 {
		ceiling = ExecCeiling
	}
	ctx, stop := signal.NotifyContext(parent, syscall.SIGTERM, syscall.SIGHUP, syscall.SIGINT)
	defer stop()
	ctx, cancel := context.WithTimeout(ctx, ceiling)
	defer cancel()

	logFile, err := os.OpenFile(logPath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, fileMode)
	if err != nil {
		fmt.Fprintf(opts.Stderr, "run-exec: opening run log: %v\n", err)
		return exitStartFailed, ""
	}
	defer logFile.Close()
	brief, err := os.Open(briefPath)
	if err != nil {
		fmt.Fprintf(opts.Stderr, "run-exec: opening brief: %v\n", err)
		return exitStartFailed, ""
	}
	defer brief.Close()

	header := execHeader(opts, originalTMUXFn(), workingDir())
	_, _ = io.WriteString(logFile, header)
	_, _ = io.WriteString(opts.Stdout, header)

	capture := &outcomeCapture{}
	cmd := exec.CommandContext(ctx, opts.Argv[0], opts.Argv[1:]...)
	cmd.Env = launcherEnv(originalTMUXFn(), logPath, opts.RunID, opts.Server)
	// The launcher runs in its own process group so a ceiling or a killed
	// window stops its whole tree (a provider spawns children that would
	// otherwise keep the output pipes open); WaitDelay bounds the wait for
	// those pipes after the kill.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = killWaitDelay
	cmd.Stdin = brief
	cmd.Stdout = io.MultiWriter(opts.Stdout, logFile, capture)
	cmd.Stderr = io.MultiWriter(opts.Stderr, logFile)

	err = cmd.Run()
	switch {
	case err == nil:
		return 0, capture.Outcome()
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		fmt.Fprintf(opts.Stderr, "run-exec: launcher exceeded %s\n", ceiling)
		return exitTimedOut, capture.Outcome()
	default:
		return exitStatus(err, opts.Stderr), capture.Outcome()
	}
}

// launcherEnv is the launcher's environment: the wrapper's, with $TMUX
// restored so a bare tmux/rk/fab call in the run reaches the run's own server,
// plus the run-log path for rk's self-log and the run's identity, which
// scopes `rk notify`'s in-run dedupe.
func launcherEnv(originalTMUX, logPath, runID, server string) []string {
	return append(tmux.ChildEnv(originalTMUX),
		RunLogEnv+"="+logPath,
		RunEnv+"="+runID,
		ServerEnv+"="+operator.ServerLabel(server))
}

// execHeader is the one diagnostic line written before the launcher starts,
// recording what the launcher was handed.
func execHeader(opts ExecOptions, originalTMUX, cwd string) string {
	socket := tmuxSocket(originalTMUX)
	shown := socket
	if shown == "" {
		shown = tmuxSocketUnset
	}
	line := fmt.Sprintf("%s server=%s run=%s tmux=%s cwd=%s launcher=%s",
		headerPrefix, operator.ServerLabel(opts.Server), opts.RunID, shown, cwd, shellq.QuoteArgv(opts.Argv))
	if socket != "" && filepath.Base(socket) != operator.ServerLabel(opts.Server) {
		line += headerSocketWarn
	}
	return line + "\n"
}

// tmuxSocket is the socket part of a $TMUX value (before the first comma).
func tmuxSocket(tmuxEnv string) string {
	socket, _, _ := strings.Cut(tmuxEnv, ",")
	return socket
}

func workingDir() string {
	cwd, err := os.Getwd()
	if err != nil {
		return "?"
	}
	return cwd
}

// exitStatus maps a Run error to an exit status: the child's own, 128+signal
// when it was signalled, else a start failure.
func exitStatus(err error, stderr io.Writer) int {
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		if ws, ok := ee.Sys().(syscall.WaitStatus); ok && ws.Signaled() {
			return 128 + int(ws.Signal())
		}
		return ee.ExitCode()
	}
	fmt.Fprintf(stderr, "run-exec: starting launcher: %v\n", err)
	return exitStartFailed
}

// reportFailure leaves the failure note on each changed item and pushes a
// fail-silent notification — once per failure streak: the push is skipped when
// the loop entry's newest own log line is itself a failure.
func reportFailure(ctx context.Context, opts ExecOptions, rec Record, exit int, logPath string) {
	detail := fmt.Sprintf("exit %d — %s", exit, logTail(logPath))
	text := operator.FailureNotePrefix + detail
	if statePath, err := statePathFn(ctx, opts.Server); err == nil {
		NoteFailure(statePath, rec.Changed, detail)
	} else {
		slog.Warn("operator loop: no state path for failure notes", "server", opts.Server, "err", err)
	}
	if opts.Notify == nil || inFailureStreak(opts.Server, rec.Entry) {
		return
	}
	opts.Notify(ctx, notifyTitle, fmt.Sprintf("%s on %s: %s", rec.ID, opts.Server, text))
}

// inFailureStreak reports that the loop entry's previous fire already failed.
// The current run's own line is not in the log yet (the tick writes it at
// transcription, and the loop entry is suppressed while a run window lives),
// so the newest own line is the preceding fire's. An empty or unreadable log is
// not a streak: failures fail toward notifying.
func inFailureStreak(server, entry string) bool {
	outcome, ok := lastLoopOutcomeFn(server, entry)
	return ok && cron.IsLoopFailureOutcome(outcome)
}

func lastLoopOutcome(server, entry string) (string, bool) {
	dir, err := cron.DefaultDir()
	if err != nil {
		return "", false
	}
	logPath, err := cron.LogPath(dir, server)
	if err != nil {
		return "", false
	}
	own := cron.OwnDeliveries(cron.ReadLog(logPath), entry)
	if len(own) == 0 {
		return "", false
	}
	return own[len(own)-1].Outcome, true
}

// logTail is the last failureTailBytes of the run log after its run-exec
// header, whitespace-collapsed to one line of valid UTF-8 — a note is one line
// of text.
func logTail(path string) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return "no output"
	}
	content := stripExecHeader(string(data))
	if len(content) > failureTailBytes {
		content = content[len(content)-failureTailBytes:]
	}
	tail := strings.Join(strings.Fields(strings.ToValidUTF8(content, "")), " ")
	if tail == "" {
		return "no output"
	}
	for len(tail) > failureTailBytes || !utf8.ValidString(tail) {
		tail = tail[:len(tail)-1]
	}
	return tail
}

func stripExecHeader(s string) string {
	if !strings.HasPrefix(s, headerPrefix+" ") {
		return s
	}
	_, end := splitWords(s)
	if end < len(s) && s[end] == '\n' {
		return s[end+1:]
	}
	return ""
}

// outcomeCapture retains the last valid outcome across writes. Oversized
// physical lines are skipped so a launcher cannot grow the capture unbounded.
type outcomeCapture struct {
	mu          sync.Mutex
	partial     []byte
	oversized   bool
	splitPrefix string
	last        string
}

func (c *outcomeCapture) Write(p []byte) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for remaining := p; len(remaining) > 0; {
		line, rest, complete := bytes.Cut(remaining, []byte{'\n'})
		if len(line) > maxOutcomeLineBytes-len(c.partial) {
			c.oversized = true
		}
		if !c.oversized {
			c.partial = append(c.partial, line...)
		}
		if complete {
			c.finishLine()
		}
		remaining = rest
	}
	return len(p), nil
}

// Outcome is the last outcome line, counting a final line with no newline.
func (c *outcomeCapture) Outcome() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.partial) > 0 || c.oversized {
		c.finishLine()
	}
	return c.last
}

func (c *outcomeCapture) finishLine() {
	if c.oversized {
		c.splitPrefix = ""
	} else {
		c.take(string(c.partial))
	}
	c.partial = c.partial[:0]
	c.oversized = false
}

func (c *outcomeCapture) take(line string) {
	line = strings.TrimSpace(line)
	if line == "" {
		return
	}
	if c.splitPrefix != "" && strings.HasPrefix(line, "come:") {
		line = c.splitPrefix + line
	}
	c.splitPrefix = ""
	m := outcomeLine.FindStringSubmatch(line)
	if m == nil {
		return
	}
	opener, label, payload := m[1], m[2], m[3]
	if label == "" {
		c.splitPrefix = opener + "out"
		return
	}
	payload = strings.TrimPrefix(payload, opener)
	if outcome := strings.TrimSpace(outcomeDecoration.ReplaceAllString(payload, "")); outcome != "" {
		c.last = outcome
	}
}
