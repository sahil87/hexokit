package tmux

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const (
	cmdPipeProbeTimeout   = 2 * time.Second
	cmdPipeStartupTimeout = 2 * time.Second
	cmdPipeExitWait       = 2 * time.Second
	cmdPipeReaderBufSize  = 64 * 1024
)

var (
	// errPipeUnavailable signals that a persistent pipe could not be opened
	// (e.g., server dead, zero sessions, attach failed) so the caller should
	// fall back transparently to RunOutput.
	errPipeUnavailable = errors.New("tmux command pipe unavailable")

	// errNoSessions signals that list-sessions succeeded (server alive) but
	// reported zero sessions. Stock tmux cannot attach-session without a
	// target, whereas sahil87/tmux with no-target can attach target-free.
	errNoSessions = errors.New("tmux server has no sessions")

	// errPipeClosedBeforeBegin signals that an existing cached pipe ended
	// (EOF / %exit / EPIPE) before tmux began executing the command, making a
	// single subprocess fallback safe.
	errPipeClosedBeforeBegin = errors.New("tmux command pipe closed before command began")
)

// defaultCmdPipePool is the process-wide persistent tmux -C command pipe pool.
// Disabled by default so short-lived CLI invocations stay on direct
// exec.CommandContext; enabled by `xk serve` via EnableCommandPipe.
var defaultCmdPipePool = newCmdPipePool()

// EnableCommandPipe activates the persistent per-server tmux -C command pipe
// pool for tmuxExecServer / tmuxExecRawServer / tmuxExecList.
func EnableCommandPipe() {
	defaultCmdPipePool.enable()
}

// DisableCommandPipe disables the persistent command pipe pool and closes any
// currently open pipes.
func DisableCommandPipe() {
	_ = defaultCmdPipePool.closeAll(true)
}

// CloseCommandPipes closes all open per-server tmux -C command pipes cleanly
// and disables the pool (called on daemon shutdown).
func CloseCommandPipes() error {
	return defaultCmdPipePool.closeAll(true)
}

// EvictCommandPipe closes and removes the persistent command pipe for a single
// server (called on KillServer and tmuxctl socket removal).
func EvictCommandPipe(server string) {
	if server == "" {
		return
	}
	defaultCmdPipePool.evict(server)
}

type cmdPipePool struct {
	enabled atomic.Bool

	mu    sync.Mutex
	slots map[string]*cmdPipeSlot

	// Test seams (default to production implementations).
	probeFn          func(ctx context.Context, server string) (string, error)
	serverFeaturesFn func(ctx context.Context, server string) Features
	spawnFn          func(server, bootstrap string, feats Features) (*cmdPipe, error)
}

func newCmdPipePool() *cmdPipePool {
	return &cmdPipePool{
		slots:            make(map[string]*cmdPipeSlot),
		probeFn:          probePipeBootstrap,
		serverFeaturesFn: ServerFeatures,
		spawnFn:          spawnCmdPipe,
	}
}

func (p *cmdPipePool) enable() {
	p.enabled.Store(true)
}

func (p *cmdPipePool) isEnabled() bool {
	return p.enabled.Load()
}

func (p *cmdPipePool) getOrCreateSlot(server string) *cmdPipeSlot {
	p.mu.Lock()
	defer p.mu.Unlock()
	if s, ok := p.slots[server]; ok {
		return s
	}
	s := newCmdPipeSlot(server)
	p.slots[server] = s
	return s
}

func (p *cmdPipePool) evict(server string) {
	p.mu.Lock()
	s, ok := p.slots[server]
	if ok {
		delete(p.slots, server)
	}
	p.mu.Unlock()
	if ok {
		s.close()
	}
}

func (p *cmdPipePool) closeAll(disable bool) error {
	if disable {
		p.enabled.Store(false)
	}
	p.mu.Lock()
	slots := make([]*cmdPipeSlot, 0, len(p.slots))
	for name, s := range p.slots {
		slots = append(slots, s)
		delete(p.slots, name)
	}
	p.mu.Unlock()

	for _, s := range slots {
		s.close()
	}
	return nil
}

// exec attempts to execute args against server over the persistent tmux -C
// command pipe. When handled is false, the caller MUST fall back transparently
// to subprocess RunOutput.
func (p *cmdPipePool) exec(ctx context.Context, server string, args []string) (out string, handled bool, err error) {
	if !p.isEnabled() || server == "" {
		return "", false, nil
	}
	cmdLine, cmdCount, ok := formatTmuxCommand(args)
	if !ok {
		return "", false, nil
	}
	if err := ctx.Err(); err != nil {
		return "", true, err
	}

	slot := p.getOrCreateSlot(server)
	select {
	case slot.sem <- struct{}{}:
		defer func() { <-slot.sem }()
	case <-ctx.Done():
		return "", true, ctx.Err()
	}

	// Re-check enabled/slot state after acquiring the semaphore.
	if !p.isEnabled() || slot.isClosed() {
		return "", false, nil
	}

	pipe, err := p.ensurePipe(ctx, slot)
	if err != nil {
		if ctx.Err() != nil {
			return "", true, ctx.Err()
		}
		return "", false, nil
	}

	out, err = pipe.run(ctx, cmdLine, cmdCount)
	if err == nil {
		return out, true, nil
	}

	// Control-mode %error keeps the pipe synchronized and healthy — return the
	// error directly without tearing down the pipe.
	var ctrlErr *cmdPipeError
	if errors.As(err, &ctrlErr) {
		return "", true, ctrlErr
	}

	// Any transport error, cancellation, timeout, or EOF invalidates the pipe:
	// kill, reap, and evict so a wedged or desynchronized pipe is never reused.
	slot.discardPipe(pipe)

	if ctx.Err() != nil {
		return "", true, ctx.Err()
	}
	if errors.Is(err, errPipeClosedBeforeBegin) {
		// Pipe died before tmux began running the command — safe to fall back
		// to a one-shot subprocess.
		return "", false, nil
	}
	return "", true, err
}

// ensurePipe returns slot's live pipe or opens a fresh one (caller holds slot.sem).
func (p *cmdPipePool) ensurePipe(ctx context.Context, slot *cmdPipeSlot) (*cmdPipe, error) {
	if existing := slot.getPipe(); existing != nil {
		if !existing.isDead() {
			return existing, nil
		}
		slot.discardPipe(existing)
	}

	probeCtx, cancel := context.WithTimeout(ctx, cmdPipeProbeTimeout)
	defer cancel()
	bootstrap, err := p.probeFn(probeCtx, slot.server)
	if err != nil && !errors.Is(err, errNoSessions) {
		return nil, errPipeUnavailable
	}
	feats := p.serverFeaturesFn(probeCtx, slot.server)
	if errors.Is(err, errNoSessions) {
		if !feats.NoTarget {
			return nil, errPipeUnavailable
		}
		bootstrap = ""
	}

	pipe, err := p.spawnFn(slot.server, bootstrap, feats)
	if err != nil {
		return nil, errPipeUnavailable
	}

	if err := pipe.drainInitialAttach(ctx); err != nil {
		pipe.killAndClose()
		return nil, errPipeUnavailable
	}

	if !slot.setPipe(pipe) {
		pipe.killAndClose()
		return nil, errPipeUnavailable
	}
	return pipe, nil
}

type cmdPipeSlot struct {
	server string
	sem    chan struct{}

	pipeMu sync.Mutex
	closed bool
	pipe   *cmdPipe
}

func newCmdPipeSlot(server string) *cmdPipeSlot {
	return &cmdPipeSlot{
		server: server,
		sem:    make(chan struct{}, 1),
	}
}

func (s *cmdPipeSlot) isClosed() bool {
	s.pipeMu.Lock()
	defer s.pipeMu.Unlock()
	return s.closed
}

func (s *cmdPipeSlot) getPipe() *cmdPipe {
	s.pipeMu.Lock()
	defer s.pipeMu.Unlock()
	return s.pipe
}

func (s *cmdPipeSlot) setPipe(p *cmdPipe) bool {
	s.pipeMu.Lock()
	defer s.pipeMu.Unlock()
	if s.closed {
		return false
	}
	s.pipe = p
	return true
}

// discardPipe removes p from the slot and terminates/closes it. Caller holds s.sem.
func (s *cmdPipeSlot) discardPipe(p *cmdPipe) {
	s.pipeMu.Lock()
	if s.pipe == p {
		s.pipe = nil
	}
	s.pipeMu.Unlock()
	p.killAndClose()
}

// close marks the slot closed, kills any active pipe to unblock an in-flight
// reader immediately, waits for process exit, and closes file descriptors once
// no command holds s.sem.
func (s *cmdPipeSlot) close() {
	s.pipeMu.Lock()
	s.closed = true
	p := s.pipe
	s.pipe = nil
	s.pipeMu.Unlock()

	if p != nil {
		p.kill()
		p.waitExit()
	}

	// Acquire sem so any in-flight reader has unwound before closing fds.
	s.sem <- struct{}{}
	if p != nil {
		p.closeFiles()
	}
	<-s.sem
}

// cmdPipeError represents a tmux control-mode %error reply. The pipe remains
// synchronized and healthy after a %error block.
type cmdPipeError struct {
	msg string
}

func (e *cmdPipeError) Error() string {
	if e.msg == "" {
		return "tmux control error"
	}
	return "tmux control error: " + e.msg
}

type cmdPipe struct {
	stdinW  io.WriteCloser
	stdoutR io.ReadCloser
	reader  *bufio.Reader

	cancel context.CancelFunc
	cmd    *exec.Cmd
	exited chan struct{}

	killOnce  sync.Once
	closeOnce sync.Once
}

func (p *cmdPipe) isDead() bool {
	select {
	case <-p.exited:
		return true
	default:
		return false
	}
}

func (p *cmdPipe) kill() {
	p.killOnce.Do(func() {
		if p.cancel != nil {
			p.cancel()
		}
		if p.cmd != nil && p.cmd.Process != nil {
			_ = p.cmd.Process.Kill()
		}
	})
}

func (p *cmdPipe) waitExit() {
	if p.exited == nil {
		return
	}
	select {
	case <-p.exited:
	case <-time.After(cmdPipeExitWait):
	}
}

func (p *cmdPipe) closeFiles() {
	p.closeOnce.Do(func() {
		if p.stdinW != nil {
			_ = p.stdinW.Close()
		}
		if p.stdoutR != nil {
			_ = p.stdoutR.Close()
		}
	})
}

// killAndClose terminates the child, waits for reap, and closes fds.
// Caller must ensure no concurrent reader/writer is using stdinW/stdoutR.
func (p *cmdPipe) killAndClose() {
	p.kill()
	p.waitExit()
	p.closeFiles()
}

// probePipeBootstrap probes a live tmux server via side-effect-free
// `list-sessions` without ever starting a dead server. Prefers the `_rk-ctl`
// anchor session when present, else the first existing session.
func probePipeBootstrap(ctx context.Context, server string) (string, error) {
	args := append(serverArgs(server), "list-sessions", "-F", "#{session_name}")
	out, err := RunOutput(ctx, args, RunOpts{})
	if err != nil {
		return "", err
	}
	var first string
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		name := strings.TrimSpace(line)
		if name == "" {
			continue
		}
		if name == "_rk-ctl" {
			return name, nil
		}
		if first == "" {
			first = name
		}
	}
	if first == "" {
		return "", errNoSessions
	}
	return first, nil
}

// cmdPipeClientFlags builds the `-f` client flag list for the persistent `-C`
// command pipe. Always writable (`ignore-size`, never `-r`) and `no-output` to
// avoid idle pane buffering; includes `no-target` on sahil87/tmux so the pipe
// never interferes with recency-based target-client lookup and supports
// anchor-free zero-session servers.
func cmdPipeClientFlags(feats Features) string {
	if feats.NoTarget {
		return "ignore-size,no-target,no-output"
	}
	return "ignore-size,no-output"
}

// cmdPipeAttachArgs builds the tmux argv for spawnCmdPipe. When bootstrap is
// empty (zero-session attach with no-target), omits `-t`.
func cmdPipeAttachArgs(server, bootstrap string, feats Features) []string {
	args := append(serverArgs(server), "-C", "attach-session")
	if bootstrap != "" {
		args = append(args, "-t", "="+bootstrap)
	}
	args = append(args, "-f", cmdPipeClientFlags(feats))
	return args
}

// spawnCmdPipe launches a persistent `tmux -C` control-mode client attached to
// bootstrap (or target-free when bootstrap == "" under no-target) with
// `-f ignore-size[,no-target],no-output`.
func spawnCmdPipe(server, bootstrap string, feats Features) (*cmdPipe, error) {
	stdinR, stdinW, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	stdoutR, stdoutW, err := os.Pipe()
	if err != nil {
		_ = stdinR.Close()
		_ = stdinW.Close()
		return nil, err
	}

	pipeCtx, cancel := context.WithCancel(context.Background())
	args := cmdPipeAttachArgs(server, bootstrap, feats)
	cmd := newRunCmd(pipeCtx, args, RunOpts{})
	cmd.Stdin = stdinR
	cmd.Stdout = stdoutW
	cmd.Stderr = io.Discard

	if err := cmd.Start(); err != nil {
		cancel()
		_ = stdinR.Close()
		_ = stdinW.Close()
		_ = stdoutR.Close()
		_ = stdoutW.Close()
		return nil, err
	}

	// Close child-side pipe ends in parent so EOF propagates cleanly on exit.
	_ = stdinR.Close()
	_ = stdoutW.Close()

	exited := make(chan struct{})
	go func() {
		_ = cmd.Wait()
		close(exited)
	}()

	return &cmdPipe{
		stdinW:  stdinW,
		stdoutR: stdoutR,
		reader:  bufio.NewReaderSize(stdoutR, cmdPipeReaderBufSize),
		cancel:  cancel,
		cmd:     cmd,
		exited:  exited,
	}, nil
}

// drainInitialAttach consumes the initial %begin ... 0 / %end ... 0 block
// emitted by `tmux -C attach-session` before any client commands are sent.
func (p *cmdPipe) drainInitialAttach(parentCtx context.Context) error {
	ctx, cancel := context.WithTimeout(parentCtx, cmdPipeStartupTimeout)
	defer cancel()

	stopWatch := context.AfterFunc(ctx, p.kill)
	defer stopWatch()

	_, err := readControlBlock(p.reader, controlFlagsAsync)
	return err
}

// run writes cmdLine to the pipe and reads cmdCount stdin-command (flags=1)
// response blocks, skipping any interleaved flags=0 async hook blocks.
// Caller holds the owning slot's semaphore.
func (p *cmdPipe) run(ctx context.Context, cmdLine string, cmdCount int) (string, error) {
	stopWatch := context.AfterFunc(ctx, p.kill)
	defer stopWatch()

	if _, err := io.WriteString(p.stdinW, cmdLine+"\n"); err != nil {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		return "", fmt.Errorf("%w: %v", errPipeClosedBeforeBegin, err)
	}

	var combined strings.Builder
	for i := 0; i < cmdCount; i++ {
		blockOut, err := readControlBlock(p.reader, controlFlagsStdin)
		if err != nil {
			if ctx.Err() != nil {
				return "", ctx.Err()
			}
			// If the very first block ended before %begin, the pipe died before
			// tmux began executing our command; subsequent blocks or mid-block
			// EOFs are surfaced as transport errors rather than retried.
			if i > 0 && errors.Is(err, errPipeClosedBeforeBegin) {
				return "", fmt.Errorf("tmux command pipe closed mid-chain: %w", err)
			}
			return "", err
		}
		combined.WriteString(blockOut)
	}
	return combined.String(), nil
}

const (
	controlFlagsAsync = "0" // initial attach and asynchronous tmux hook blocks
	controlFlagsStdin = "1" // client stdin-originated commands
)

// readControlBlock reads one %begin <ts> <num> <flags> ... %end|%error <ts> <num> <flags>
// block whose <flags> matches wantFlags, skipping asynchronous control-mode
// notifications (%output, %window-*, %session-*, %layout-change, etc.) AND any
// entire %begin ... %end|%error block carrying a different flags value (such as
// flags=0 tmux hook blocks like after-set-option / after-new-window arriving
// while waiting for a flags=1 command reply).
func readControlBlock(r *bufio.Reader, wantFlags string) (string, error) {
	for {
		// Phase 1: scan for %begin header, ignoring async notifications.
		var token, flags string
		for {
			raw, err := r.ReadString('\n')
			if err != nil {
				return "", fmt.Errorf("%w: %v", errPipeClosedBeforeBegin, err)
			}
			line := strings.TrimSuffix(raw, "\n")
			if strings.HasPrefix(line, "%exit") && (len(line) == len("%exit") || line[len("%exit")] == ' ') {
				return "", errPipeClosedBeforeBegin
			}
			if rest, ok := strings.CutPrefix(line, "%begin "); ok {
				if parsedFlags, valid := parseControlHeaderToken(rest); valid {
					token = rest
					flags = parsedFlags
					break
				}
			}
		}

		// Phase 2: collect (or skip, if flags != wantFlags) payload lines until
		// matching %end or %error with the exact same "<ts> <num> <flags>" token.
		endLine := "%end " + token
		errLine := "%error " + token
		skip := flags != wantFlags

		var lines []string
		for {
			raw, err := r.ReadString('\n')
			if err != nil {
				if skip {
					return "", fmt.Errorf("%w: %v", errPipeClosedBeforeBegin, err)
				}
				return "", fmt.Errorf("tmux command pipe read interrupted: %w", err)
			}
			line := strings.TrimSuffix(raw, "\n")
			if line == endLine {
				if skip {
					break
				}
				if len(lines) == 0 {
					return "", nil
				}
				return strings.Join(lines, "\n") + "\n", nil
			}
			if line == errLine {
				if skip {
					break
				}
				return "", &cmdPipeError{msg: strings.TrimSpace(strings.Join(lines, "\n"))}
			}
			if !skip {
				lines = append(lines, line)
			}
		}
	}
}

// parseControlHeaderToken validates tmux's 3 space-separated numeric header
// fields ("<timestamp> <cmd-number> <flags>") and returns the flags field.
func parseControlHeaderToken(rest string) (string, bool) {
	fields := strings.Fields(rest)
	if len(fields) != 3 {
		return "", false
	}
	for _, f := range fields {
		if f == "" {
			return "", false
		}
		for i := 0; i < len(f); i++ {
			if f[i] < '0' || f[i] > '9' {
				return "", false
			}
		}
	}
	return fields[2], true
}

// pipeIneligibleCommands lists tmux commands that MUST run via one-shot
// subprocess rather than the persistent control-mode pipe (server lifecycle,
// client attachment, config file sourcing, stdin/stdout buffer transfers,
// blocking commands, and nested-queue commands like if-shell/run-shell/confirm-before
// that emit variable extra %begin/%end blocks after their own reply).
var pipeIneligibleCommands = map[string]struct{}{
	"kill-server":    {},
	"start-server":   {},
	"start":          {},
	"new-session":    {},
	"new":            {},
	"attach-session": {},
	"attach":         {},
	"detach-client":  {},
	"detach":         {},
	"refresh-client": {},
	"refresh":        {},
	"source-file":    {},
	"source":         {},
	"load-buffer":    {},
	"loadb":          {},
	"save-buffer":    {},
	"saveb":          {},
	"wait-for":       {},
	"wait":           {},
	"lock-server":    {},
	"lock-session":   {},
	"lock-client":    {},
	"suspend-client": {},
	"suspendc":       {},
	"command-prompt": {},
	"if-shell":       {},
	"if":             {},
	"run-shell":      {},
	"run":            {},
	"confirm-before": {},
	"confirm":        {},
}

func isPipeIneligibleCommand(cmd string) bool {
	if cmd == "" || strings.HasPrefix(cmd, "-") {
		return true
	}
	_, blocked := pipeIneligibleCommands[cmd]
	return blocked
}

// formatTmuxCommand converts an argv slice into a single tmux control-mode
// command line plus the count of chained commands. Bare ";" argv tokens are
// emitted as unquoted command separators (matching MoveWindow / SetWindowOptions
// / CreateWindowWithOptions), while ";" inside any other argument is quoted.
// Returns ok=false whenever the command MUST fall back to subprocess RunOutput.
func formatTmuxCommand(args []string) (line string, cmdCount int, ok bool) {
	if len(args) == 0 {
		return "", 0, false
	}

	var b strings.Builder
	segStart := true

	for _, arg := range args {
		if arg == ";" {
			if segStart {
				// Leading or consecutive bare ";" — reject to fallback.
				return "", 0, false
			}
			b.WriteString(" ; ")
			segStart = true
			continue
		}

		if !isSafePipeArg(arg) {
			return "", 0, false
		}

		if segStart {
			if isPipeIneligibleCommand(arg) {
				return "", 0, false
			}
			cmdCount++
			segStart = false
		} else {
			b.WriteByte(' ')
		}

		b.WriteString(quoteTmuxArg(arg))
	}

	// Trailing bare ";" leaves an empty segment.
	if segStart || cmdCount == 0 {
		return "", 0, false
	}
	return b.String(), cmdCount, true
}

// isSafePipeArg rejects control characters (newlines, carriage returns, NUL,
// and non-tab C0/DEL bytes) that cannot be safely framed on a single
// control-mode line.
func isSafePipeArg(arg string) bool {
	for i := 0; i < len(arg); i++ {
		c := arg[i]
		if c == '\t' {
			continue
		}
		if c < 0x20 || c == 0x7f {
			return false
		}
	}
	return true
}

// quoteTmuxArg wraps arg in tmux double quotes, escaping \, ", $, and \t so
// values round-trip verbatim without shell, variable, tilde, or comment
// expansion while preserving tmux #{...} format strings.
func quoteTmuxArg(arg string) string {
	var b strings.Builder
	b.Grow(len(arg) + 2)
	b.WriteByte('"')
	for i := 0; i < len(arg); i++ {
		switch arg[i] {
		case '\\':
			b.WriteString(`\\`)
		case '"':
			b.WriteString(`\"`)
		case '$':
			b.WriteString(`\$`)
		case '\t':
			b.WriteString(`\t`)
		default:
			b.WriteByte(arg[i])
		}
	}
	b.WriteByte('"')
	return b.String()
}
