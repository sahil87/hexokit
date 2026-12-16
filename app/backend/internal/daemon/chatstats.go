package daemon

import (
	"context"
	"errors"
	"log/slog"
	"math"
	"strconv"
	"strings"
	"sync"
	"time"

	"hexokit/internal/gigfacts"
	"hexokit/internal/gigsettings"
	"hexokit/internal/tmux"
)

const (
	defaultChatStatsConcurrency = 4
	stepTPSMinElapsedMS         = 200
	stepTPSMaxElapsedMS         = 600_000
	// stepTPSWholeSecondRoundingSlack tolerates whole-second RFC3339 timestamps
	// truncated slightly below a millisecond-precision @rk_pane_step_start.
	stepTPSWholeSecondRoundingSlack = 1000
)

// ChatStatsConfig configures a ChatStatsWorker. Zero fields receive production
// defaults (gigfacts.ChatStats over stdioexec, tmux pane options over cmdpipe).
type ChatStatsConfig struct {
	MaxConcurrency    int
	QueryTimeout      time.Duration
	ChatStatsFn       func(ctx context.Context, ref string) (gigfacts.ChatStatsResult, error)
	SetPaneOptionFn   func(ctx context.Context, paneID, server, option, value string) error
	UnsetPaneOptionFn func(ctx context.Context, paneID, server, option string) error
	ReadPaneOptionsFn func(ctx context.Context, paneID, server string, options ...string) ([]string, error)
	NowFn             func() time.Time
	OnStamped         func(server string)
}

// ChatStatsPaneKey builds the per-pane key used by ChatStatsWorker.Retain.
func ChatStatsPaneKey(server, paneID string) string {
	return server + "\x00" + paneID
}

type chatStatsPaneKey struct {
	server string
	paneID string
}

type chatStatsObsKey struct {
	sessionRef  string
	agentPID    int
	state       tmux.AgentState
	stateEpoch  int64
	stepStartMS int64
}

type chatStatsJob struct {
	key             chatStatsPaneKey
	obs             chatStatsObsKey
	stepStartPID    int
	hasStepStart    bool
	contextUsageRaw string
}

type chatStatsPaneState struct {
	hasSeen             bool
	lastSeen            chatStatsObsKey
	hasHandled          bool
	lastHandled         chatStatsObsKey
	lastHandledWithStep int64 // preserves the consumed stepStartMS so a pre-unset tick does not re-trigger
	inFlight            bool
	inFlightObs         chatStatsObsKey
	hasPending          bool
	pendingJob          chatStatsJob
	pendingNotify       bool
}

// ChatStatsWorker asynchronously queries `gig chat stats` for observed agent
// panes, stamps @rk_pane_context_usage, and clears @rk_pane_step_start over the
// daemon's warm stdioexec and tmux -C command pipes.
type ChatStatsWorker struct {
	ctx    context.Context
	cancel context.CancelFunc

	queryTimeout      time.Duration
	chatStatsFn       func(ctx context.Context, ref string) (gigfacts.ChatStatsResult, error)
	setPaneOptionFn   func(ctx context.Context, paneID, server, option, value string) error
	unsetPaneOptionFn func(ctx context.Context, paneID, server, option string) error
	readPaneOptionsFn func(ctx context.Context, paneID, server string, options ...string) ([]string, error)
	nowFn             func() time.Time
	onStamped         func(server string)

	sem chan struct{}

	mu     sync.Mutex
	closed bool
	panes  map[chatStatsPaneKey]*chatStatsPaneState
	wg     sync.WaitGroup
}

// NewChatStatsWorker creates a daemon async ChatStats worker bound to parent.
func NewChatStatsWorker(parent context.Context, cfg ChatStatsConfig) *ChatStatsWorker {
	if parent == nil {
		parent = context.Background()
	}
	ctx, cancel := context.WithCancel(parent)
	maxConc := cfg.MaxConcurrency
	if maxConc <= 0 {
		maxConc = defaultChatStatsConcurrency
	}
	queryTimeout := cfg.QueryTimeout
	if queryTimeout <= 0 {
		queryTimeout = gigsettings.RefreshTimeout
	}
	w := &ChatStatsWorker{
		ctx:               ctx,
		cancel:            cancel,
		queryTimeout:      queryTimeout,
		chatStatsFn:       cfg.ChatStatsFn,
		setPaneOptionFn:   cfg.SetPaneOptionFn,
		unsetPaneOptionFn: cfg.UnsetPaneOptionFn,
		readPaneOptionsFn: cfg.ReadPaneOptionsFn,
		nowFn:             cfg.NowFn,
		onStamped:         cfg.OnStamped,
		sem:               make(chan struct{}, maxConc),
		panes:             make(map[chatStatsPaneKey]*chatStatsPaneState),
	}
	if w.chatStatsFn == nil {
		w.chatStatsFn = gigfacts.ChatStats
	}
	if w.setPaneOptionFn == nil {
		w.setPaneOptionFn = tmux.SetPaneOption
	}
	if w.unsetPaneOptionFn == nil {
		w.unsetPaneOptionFn = tmux.UnsetPaneOption
	}
	if w.readPaneOptionsFn == nil {
		w.readPaneOptionsFn = tmux.ReadPaneOptions
	}
	if w.nowFn == nil {
		w.nowFn = time.Now
	}
	return w
}

// Close cancels in-flight queries and waits for all worker goroutines to exit.
func (w *ChatStatsWorker) Close() {
	if w == nil {
		return
	}
	w.mu.Lock()
	w.closed = true
	w.mu.Unlock()
	w.cancel()
	w.wg.Wait()
}

// ObserveWindows inspects one server's observed windows non-blockingly and
// schedules background ChatStats queries for panes whose lifecycle state or
// step epoch merits a refresh.
func (w *ChatStatsWorker) ObserveWindows(server string, windows []*tmux.WindowInfo) {
	if w == nil || w.ctx.Err() != nil {
		return
	}
	for _, win := range windows {
		if win == nil {
			continue
		}
		for i := range win.Panes {
			w.observePane(server, &win.Panes[i])
		}
	}
}

func (w *ChatStatsWorker) observePane(server string, pane *tmux.PaneInfo) {
	if pane == nil || pane.PaneID == "" {
		return
	}
	pk := chatStatsPaneKey{server: server, paneID: pane.PaneID}
	ref := ""
	if pane.AgentProvider != "" && pane.AgentSessionRef != "" {
		ref = pane.AgentProvider + ":" + pane.AgentSessionRef
	}
	if pane.AgentPID <= 0 || !gigfacts.ValidChatRef(ref) {
		w.mu.Lock()
		if ps, ok := w.panes[pk]; ok && !ps.inFlight {
			ps.hasSeen = false
			ps.hasHandled = false
			ps.lastHandledWithStep = 0
		}
		w.mu.Unlock()
		return
	}

	stepStartMS, stepPID, hasStep := parseStepStartValue(pane.StepStartRaw)
	if !hasStep || stepPID != pane.AgentPID {
		stepStartMS = 0
		stepPID = 0
		hasStep = false
	}
	obs := chatStatsObsKey{
		sessionRef:  ref,
		agentPID:    pane.AgentPID,
		state:       pane.AgentState,
		stateEpoch:  pane.AgentStateEpoch,
		stepStartMS: stepStartMS,
	}
	hasExistingMatchingUsage := pane.ContextUsage != nil && pane.ContextUsage.AgentSession == ref

	job := chatStatsJob{
		key:             pk,
		obs:             obs,
		stepStartPID:    stepPID,
		hasStepStart:    hasStep,
		contextUsageRaw: pane.ContextUsageRaw,
	}
	w.enqueueIfTriggered(pk, job, hasExistingMatchingUsage)
}

// NotifyPane triggers an asynchronous single-pane read and ChatStats evaluation
// for (server, paneID). Designed for immediate %option-changed dispatch.
func (w *ChatStatsWorker) NotifyPane(server, paneID string) {
	if w == nil || server == "" || paneID == "" {
		return
	}
	pk := chatStatsPaneKey{server: server, paneID: paneID}
	w.mu.Lock()
	if w.closed || w.ctx.Err() != nil {
		w.mu.Unlock()
		return
	}
	ps := w.paneStateLocked(pk)
	if ps.inFlight {
		ps.pendingNotify = true
		w.mu.Unlock()
		return
	}
	ps.inFlight = true
	w.wg.Add(1)
	w.mu.Unlock()

	go w.runNotifyLoop(pk)
}

// Retain prunes tracking state for panes that disappeared from polled servers.
// Unpolled servers retain their entries so a failed poll does not reset dedup.
func (w *ChatStatsWorker) Retain(livePanes map[string]bool, polledServers map[string]bool) {
	if w == nil || len(polledServers) == 0 {
		return
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	for pk, ps := range w.panes {
		if !polledServers[pk.server] {
			continue
		}
		if ps.inFlight {
			continue
		}
		if !livePanes[ChatStatsPaneKey(pk.server, pk.paneID)] {
			delete(w.panes, pk)
		}
	}
}

func (w *ChatStatsWorker) paneStateLocked(pk chatStatsPaneKey) *chatStatsPaneState {
	ps := w.panes[pk]
	if ps == nil {
		ps = &chatStatsPaneState{}
		w.panes[pk] = ps
	}
	return ps
}

func (w *ChatStatsWorker) enqueueIfTriggered(pk chatStatsPaneKey, job chatStatsJob, hasExistingMatchingUsage bool) {
	w.mu.Lock()
	if w.closed || w.ctx.Err() != nil {
		w.mu.Unlock()
		return
	}
	ps := w.paneStateLocked(pk)
	if !shouldTriggerChatStats(ps, job.obs, hasExistingMatchingUsage) {
		ps.hasSeen = true
		ps.lastSeen = job.obs
		w.mu.Unlock()
		return
	}
	ps.hasSeen = true
	ps.lastSeen = job.obs

	if ps.inFlight {
		if ps.inFlightObs != job.obs {
			ps.hasPending = true
			ps.pendingJob = job
		}
		w.mu.Unlock()
		return
	}
	ps.inFlight = true
	ps.inFlightObs = job.obs
	w.wg.Add(1)
	w.mu.Unlock()

	go w.runJobLoop(pk, job)
}

func alreadyHandledObs(ps *chatStatsPaneState, obs chatStatsObsKey) bool {
	if !ps.hasHandled {
		return false
	}
	if ps.lastHandled == obs {
		return true
	}
	// If we already stamped this exact (sessionRef, pid, state, stateEpoch) and
	// unset @rk_pane_step_start, a stale pre-unset tick carrying the consumed
	// stepStartMS is already handled.
	if ps.lastHandledWithStep > 0 && obs.stepStartMS == ps.lastHandledWithStep {
		withoutStep := obs
		withoutStep.stepStartMS = 0
		if ps.lastHandled == withoutStep {
			return true
		}
	}
	return false
}

func shouldTriggerChatStats(ps *chatStatsPaneState, obs chatStatsObsKey, hasExistingMatchingUsage bool) bool {
	if alreadyHandledObs(ps, obs) {
		return false
	}
	//exhaustive:enforce
	switch obs.state {
	case tmux.AgentStateIdle, tmux.AgentStateWaiting:
		if !ps.hasSeen {
			if hasExistingMatchingUsage && obs.stepStartMS == 0 {
				// Already populated before daemon start with no pending step;
				// seed handled state so steady-state polls never re-query gig.
				ps.hasHandled = true
				ps.lastHandled = obs
				ps.lastHandledWithStep = 0
				return false
			}
			return true
		}
		return true
	case tmux.AgentStateActive:
		// Mid-turn step boundary (tool_start): @rk_pane_step_start stayed the
		// same while @rk_pane_agent_state's epoch advanced on the same active
		// session and PID.
		return obs.stepStartMS > 0 &&
			ps.hasSeen &&
			ps.lastSeen.state == tmux.AgentStateActive &&
			ps.lastSeen.sessionRef == obs.sessionRef &&
			ps.lastSeen.agentPID == obs.agentPID &&
			ps.lastSeen.stepStartMS == obs.stepStartMS &&
			obs.stateEpoch > ps.lastSeen.stateEpoch
	case tmux.AgentStateUnknown:
		// Transition from a tracked live state to unknown while a valid
		// session reference and PID remain.
		return ps.hasSeen && ps.lastSeen.state != tmux.AgentStateUnknown
	}
	return false
}

func (w *ChatStatsWorker) runJobLoop(pk chatStatsPaneKey, job chatStatsJob) {
	defer w.wg.Done()
	for {
		w.executeAndRecord(pk, job)

		w.mu.Lock()
		ps := w.panes[pk]
		if w.closed || w.ctx.Err() != nil || ps == nil {
			if ps != nil {
				ps.inFlight = false
				ps.hasPending = false
				ps.pendingNotify = false
			}
			w.mu.Unlock()
			return
		}
		if ps.pendingNotify {
			ps.pendingNotify = false
			ps.hasPending = false
			w.mu.Unlock()
			if next, ok := w.readNotifyJob(pk); ok {
				job = next
				continue
			}
			w.mu.Lock()
			if ps := w.panes[pk]; ps != nil {
				if ps.hasPending {
					job = ps.pendingJob
					ps.hasPending = false
					ps.inFlightObs = job.obs
					w.mu.Unlock()
					continue
				}
				ps.inFlight = false
			}
			w.mu.Unlock()
			return
		}
		if ps.hasPending {
			job = ps.pendingJob
			ps.hasPending = false
			ps.inFlightObs = job.obs
			w.mu.Unlock()
			continue
		}
		ps.inFlight = false
		w.mu.Unlock()
		return
	}
}

func (w *ChatStatsWorker) runNotifyLoop(pk chatStatsPaneKey) {
	defer w.wg.Done()
	for {
		if job, ok := w.readNotifyJob(pk); ok {
			w.executeAndRecord(pk, job)
		}

		w.mu.Lock()
		ps := w.panes[pk]
		if w.closed || w.ctx.Err() != nil || ps == nil {
			if ps != nil {
				ps.inFlight = false
				ps.hasPending = false
				ps.pendingNotify = false
			}
			w.mu.Unlock()
			return
		}
		if ps.pendingNotify {
			ps.pendingNotify = false
			w.mu.Unlock()
			continue
		}
		if ps.hasPending {
			job := ps.pendingJob
			ps.hasPending = false
			ps.inFlightObs = job.obs
			w.mu.Unlock()
			w.executeAndRecord(pk, job)
			// Re-check pending flags after draining the queued observation.
			w.mu.Lock()
			ps = w.panes[pk]
			if ps == nil || w.closed || w.ctx.Err() != nil || (!ps.pendingNotify && !ps.hasPending) {
				if ps != nil {
					ps.inFlight = false
				}
				w.mu.Unlock()
				return
			}
			w.mu.Unlock()
			continue
		}
		ps.inFlight = false
		w.mu.Unlock()
		return
	}
}

func (w *ChatStatsWorker) readNotifyJob(pk chatStatsPaneKey) (chatStatsJob, bool) {
	vals, err := w.readPaneOptionsFn(w.ctx, pk.paneID, pk.server,
		tmux.AgentStateOption,
		tmux.AgentSessionOption,
		tmux.PaneContextUsageOption,
		tmux.PaneStepStartOption,
	)
	if err != nil || len(vals) < 4 {
		return chatStatsJob{}, false
	}
	state, epoch, pid := tmux.ParseAgentStateValue(vals[0])
	provider, sessID := tmux.ParseAgentSessionRef(vals[1])
	ref := ""
	if provider != "" && sessID != "" {
		ref = provider + ":" + sessID
	}
	if pid <= 0 || !gigfacts.ValidChatRef(ref) {
		return chatStatsJob{}, false
	}
	stepStartMS, stepPID, hasStep := parseStepStartValue(vals[3])
	if !hasStep || stepPID != pid {
		stepStartMS = 0
		stepPID = 0
		hasStep = false
	}
	obs := chatStatsObsKey{
		sessionRef:  ref,
		agentPID:    pid,
		state:       state,
		stateEpoch:  epoch,
		stepStartMS: stepStartMS,
	}
	w.mu.Lock()
	ps := w.paneStateLocked(pk)
	hasExistingMatchingUsage := hasMatchingContextUsageRef(vals[2], ref)
	trigger := shouldTriggerChatStats(ps, obs, hasExistingMatchingUsage)
	ps.hasSeen = true
	ps.lastSeen = obs
	if trigger {
		ps.inFlightObs = obs
	}
	w.mu.Unlock()
	if !trigger {
		return chatStatsJob{}, false
	}
	return chatStatsJob{
		key:             pk,
		obs:             obs,
		stepStartPID:    stepPID,
		hasStepStart:    hasStep,
		contextUsageRaw: vals[2],
	}, true
}

func (w *ChatStatsWorker) executeAndRecord(pk chatStatsPaneKey, job chatStatsJob) {
	select {
	case w.sem <- struct{}{}:
		defer func() { <-w.sem }()
	case <-w.ctx.Done():
		return
	}

	clearedStep, stamped := w.executeJob(job)

	w.mu.Lock()
	if ps := w.panes[pk]; ps != nil {
		handled := job.obs
		consumedStep := int64(0)
		if clearedStep {
			consumedStep = job.obs.stepStartMS
			handled.stepStartMS = 0
		}
		ps.hasHandled = true
		ps.lastHandled = handled
		ps.lastHandledWithStep = consumedStep
	}
	w.mu.Unlock()

	if stamped && w.onStamped != nil {
		w.onStamped(pk.server)
	}
}

func (w *ChatStatsWorker) executeJob(job chatStatsJob) (clearedStep bool, stamped bool) {
	ctx, cancel := context.WithTimeout(w.ctx, w.queryTimeout)
	defer cancel()

	ref := job.obs.sessionRef
	pid := job.obs.agentPID
	stats, err := w.chatStatsFn(ctx, ref)
	if err != nil {
		if errors.Is(err, gigfacts.ErrChatStatsUnavailable) {
			if unsetErr := w.unsetPaneOptionFn(ctx, job.key.paneID, job.key.server, tmux.PaneContextUsageOption); unsetErr != nil {
				slog.Debug("chatstats: unset context usage failed", "server", job.key.server, "pane", job.key.paneID, "err", unsetErr)
				return false, false
			}
			return false, true
		}
		return false, false
	}

	observedTime, err := time.Parse(time.RFC3339Nano, stats.ObservedAt)
	if err != nil {
		observedTime, err = time.Parse(time.RFC3339, stats.ObservedAt)
		if err != nil {
			return false, false
		}
	}
	observedUnix := observedTime.Unix()
	if observedUnix <= 0 {
		return false, false
	}

	tps := w.computeTPS(stats, observedTime, observedUnix, pid, ref, job)

	capTokens := 0
	if stats.CapacityTokens != nil && *stats.CapacityTokens > 0 {
		capTokens = *stats.CapacityTokens
	}
	outTokens := 0
	if stats.OutputTokens != nil && *stats.OutputTokens > 0 {
		outTokens = *stats.OutputTokens
	}
	model := ""
	if stats.Model != nil {
		model = *stats.Model
	}
	effort := ""
	if stats.Effort != nil {
		effort = *stats.Effort
	}

	val := tmux.FormatPaneContextUsage(stats.UsedTokens, capTokens, outTokens, tps, observedUnix, pid, ref, model, effort)
	if err := w.setPaneOptionFn(ctx, job.key.paneID, job.key.server, tmux.PaneContextUsageOption, val); err != nil {
		slog.Debug("chatstats: set context usage failed", "server", job.key.server, "pane", job.key.paneID, "err", err)
		return false, false
	}
	if job.hasStepStart {
		if err := w.unsetPaneOptionFn(ctx, job.key.paneID, job.key.server, tmux.PaneStepStartOption); err != nil {
			slog.Debug("chatstats: unset step start failed", "server", job.key.server, "pane", job.key.paneID, "err", err)
		} else {
			clearedStep = true
		}
	}
	return clearedStep, true
}

func (w *ChatStatsWorker) computeTPS(stats gigfacts.ChatStatsResult, observedTime time.Time, observedUnix int64, pid int, ref string, job chatStatsJob) float64 {
	tps := 0.0
	if stats.TPS != nil && *stats.TPS > 0 {
		tps = *stats.TPS
	} else if stats.OutputTokens != nil && *stats.OutputTokens > 0 && job.hasStepStart && job.stepStartPID == pid {
		nowMS := w.nowFn().UnixMilli()
		obsMS := observedTime.UnixMilli()
		elapsedMS := obsMS - job.obs.stepStartMS
		if elapsedMS < stepTPSMinElapsedMS || elapsedMS > stepTPSMaxElapsedMS {
			// Fall back to wall clock only when ObservedAt is not from a
			// clearly older prior turn (allowing whole-second RFC3339 rounding).
			if job.obs.stepStartMS-obsMS <= stepTPSWholeSecondRoundingSlack {
				elapsedMS = nowMS - job.obs.stepStartMS
			}
		}
		if elapsedMS >= stepTPSMinElapsedMS && elapsedMS <= stepTPSMaxElapsedMS {
			tps = math.Round((float64(*stats.OutputTokens)/(float64(elapsedMS)/1000.0))*10) / 10
		}
	}
	if tps <= 0 {
		if prevTPS := preservedSameObservationTPS(job.contextUsageRaw, observedUnix, pid, ref); prevTPS > 0 {
			tps = prevTPS
		}
	}
	return tps
}

func hasMatchingContextUsageRef(raw, ref string) bool {
	parts := strings.Split(strings.TrimSpace(raw), "|")
	return len(parts) >= 7 && len(parts) <= 9 && parts[5] == ref
}

func parseStepStartValue(raw string) (epochMS int64, pid int, ok bool) {
	raw = strings.TrimSpace(raw)
	msStr, pidStr, found := strings.Cut(raw, ":")
	if !found {
		return 0, 0, false
	}
	ms, err := strconv.ParseInt(msStr, 10, 64)
	if err != nil || ms <= 0 {
		return 0, 0, false
	}
	p, err := strconv.Atoi(pidStr)
	if err != nil || p <= 0 {
		return 0, 0, false
	}
	return ms, p, true
}

func preservedSameObservationTPS(existingRaw string, observedUnix int64, pid int, ref string) float64 {
	parts := strings.Split(strings.TrimSpace(existingRaw), "|")
	if len(parts) < 7 || len(parts) > 9 {
		return 0
	}
	prevObs, err := strconv.ParseInt(parts[3], 10, 64)
	if err != nil || prevObs != observedUnix {
		return 0
	}
	prevPID, err := strconv.Atoi(parts[4])
	if err != nil || prevPID != pid {
		return 0
	}
	if parts[5] != ref {
		return 0
	}
	prevTPS, err := strconv.ParseFloat(parts[2], 64)
	if err != nil || prevTPS <= 0 || math.IsNaN(prevTPS) || math.IsInf(prevTPS, 0) {
		return 0
	}
	return prevTPS
}
