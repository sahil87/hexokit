package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"hexokit/internal/inject"
	"hexokit/internal/prstatus"
	"hexokit/internal/sessions"
	"hexokit/internal/tmux"
	"hexokit/internal/validate"
)

const (
	prNudgeCap          = 3
	prNudgeAttemptLimit = 3
	prNudgeCooldown     = 60 * time.Second
	prNudgeOff          = "off"
	prNudgeHeadHistory  = 8
	prNudgeFailedBody   = "Could not deliver the PR status to the agent."
)

type prNudgeKind string

const (
	prNudgeCI       prNudgeKind = "ci"
	prNudgeConflict prNudgeKind = "conflict"
)

func parsePRNudgeKind(s string) prNudgeKind {
	switch s {
	case string(prNudgeCI):
		return prNudgeCI
	case string(prNudgeConflict):
		return prNudgeConflict
	default:
		return ""
	}
}

type prNudgeRound struct {
	Head          string   `json:"head"`
	PreviousHeads []string `json:"previousHeads,omitempty"`
	Rounds        int      `json:"rounds"`
	CapNotified   bool     `json:"capNotified,omitempty"`
}

func (round *prNudgeRound) UnmarshalJSON(data []byte) error {
	type storedRound prNudgeRound
	wire := struct {
		*storedRound
		Rounds *int `json:"rounds"`
	}{storedRound: (*storedRound)(round)}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&wire); err != nil {
		return err
	}
	if wire.Rounds == nil {
		return errors.New("PR nudge stamp is missing the round count")
	}
	round.Rounds = *wire.Rounds
	return nil
}

func (round prNudgeRound) covers(head string) bool {
	return round.Head == head || slices.Contains(round.PreviousHeads, head)
}

func (round prNudgeRound) delivered(head string) prNudgeRound {
	if round.Head != "" {
		start := max(0, len(round.PreviousHeads)-(prNudgeHeadHistory-2))
		round.PreviousHeads = append(round.PreviousHeads[start:], round.Head)
	}
	round.Head = head
	round.Rounds++
	return round
}

type prNudgeStamp struct {
	PR    string                       `json:"pr"`
	Kinds map[prNudgeKind]prNudgeRound `json:"kinds"`
}

func parsePRNudgeStamp(raw string) prNudgeStamp {
	if len(raw) > tmux.MaxPRNudgeStampSize || strings.TrimSpace(raw) != raw ||
		strings.ContainsAny(raw, "\r\n\t") {
		return prNudgeStamp{}
	}
	var stamp prNudgeStamp
	dec := json.NewDecoder(strings.NewReader(raw))
	dec.DisallowUnknownFields()
	if dec.Decode(&stamp) != nil || dec.Decode(&struct{}{}) != io.EOF ||
		stamp.PR == "" || len(stamp.Kinds) == 0 {
		return prNudgeStamp{}
	}
	for kind, round := range stamp.Kinds {
		if parsePRNudgeKind(string(kind)) == "" || round.Head == "" ||
			round.Rounds < 0 || round.Rounds > prNudgeCap ||
			(round.CapNotified && round.Rounds != prNudgeCap) ||
			len(round.PreviousHeads) >= prNudgeHeadHistory {
			return prNudgeStamp{}
		}
		for i, head := range round.PreviousHeads {
			if head == "" || head == round.Head || slices.Contains(round.PreviousHeads[:i], head) {
				return prNudgeStamp{}
			}
		}
	}
	return stamp
}

type prNudgeAction struct {
	windowID, pr, head string
	number             int
	kind               prNudgeKind
	text               string
	unstamped          *prNudgeReceipt
}

type prNudgeReceipt struct {
	pr, head string
	kind     prNudgeKind
}

type prNudgeResult struct {
	notice     string
	unstamped  *prNudgeReceipt // a successful send awaiting reconciliation
	sendFailed bool
}

type prNudgeFailure struct {
	attempts int
	retryAt  time.Time
}

type prNudgeWindow struct {
	inFlight    bool
	pr          string
	failures    map[string]map[prNudgeKind]prNudgeFailure
	failedHeads []string
	unstamped   *prNudgeReceipt
}

type prNudgeDelivery func(context.Context, string, prNudgeAction) (prNudgeResult, error)

// A tick reads the durable stamp from tmux's window projection. The tracker
// keeps only in-flight reservations and failure budgets between observations.
type prNudgeTracker struct {
	mu      sync.Mutex
	windows map[string]*prNudgeWindow
	now     func() time.Time
	ctx     context.Context
	stop    context.CancelFunc
	deliver prNudgeDelivery
	notify  func(context.Context, string, string, string) error
	wake    func(string)
}

func newPRNudgeTracker() *prNudgeTracker {
	ctx, cancel := context.WithCancel(context.Background())
	return &prNudgeTracker{
		windows: make(map[string]*prNudgeWindow), now: time.Now,
		ctx: ctx, stop: cancel,
	}
}

func prNudgeURL(w *tmux.WindowInfo) string {
	if w.PrURL == nil {
		return ""
	}
	return *w.PrURL
}

func prNudgeEnabled(w *tmux.WindowInfo) bool {
	return w.Role != validate.RoleOperator && w.PRNudge != prNudgeOff
}

func prNudgeEligible(w *tmux.WindowInfo) bool {
	if !tmux.ValidWindowID(w.WindowID) || !prNudgeEnabled(w) || prNudgeURL(w) == "" || w.PrState != "open" ||
		w.PrFetchedAt == nil || w.PrHeadOid == "" {
		return false
	}
	_, ref, pane := sessions.ResolveAgentPane(w.Panes)
	return ref != "" && tmux.ValidPaneID(pane)
}

func idlePRNudgePane(w *tmux.WindowInfo) string {
	if w.AgentState != tmux.AgentStateIdle {
		return ""
	}
	_, ref, paneID := sessions.ResolveAgentPane(w.Panes)
	if ref != "" && tmux.ValidPaneID(paneID) {
		for _, pane := range w.Panes {
			if pane.PaneID == paneID && pane.AgentState == tmux.AgentStateIdle {
				return paneID
			}
		}
	}
	return ""
}

func prNudgeOlder(a, b string) bool {
	id := func(w string) uint64 {
		n, _ := strconv.ParseUint(strings.TrimPrefix(w, "@"), 10, 64)
		return n
	}
	return id(a) < id(b)
}

func prNudgeOwners(windows []*tmux.WindowInfo) map[string]string {
	owners := make(map[string]*tmux.WindowInfo)
	for _, w := range windows {
		if !prNudgeEligible(w) {
			continue
		}
		pr := prNudgeURL(w)
		cur := owners[pr]
		if cur == nil || (w.FabChange != "" && cur.FabChange == "") ||
			(w.FabChange != "" && cur.FabChange != "" && !prNudgeOlder(w.WindowID, cur.WindowID)) ||
			(w.FabChange == "" && cur.FabChange == "" && prNudgeOlder(w.WindowID, cur.WindowID)) {
			owners[pr] = w
		}
	}
	result := make(map[string]string, len(owners))
	for pr, w := range owners {
		result[pr] = w.WindowID
	}
	return result
}

func (kind prNudgeKind) holds(w *tmux.WindowInfo) bool {
	switch kind {
	case prNudgeCI:
		return w.PrChecks == "fail"
	case prNudgeConflict:
		return w.PrMergeable == string(prstatus.Conflicting)
	default:
		return false
	}
}

func (kind prNudgeKind) recovered(w *tmux.WindowInfo) bool {
	return (kind == prNudgeCI && w.PrChecks == "pass") ||
		(kind == prNudgeConflict && w.PrMergeable == string(prstatus.Mergeable))
}

func (kind prNudgeKind) message(number int, head string) string {
	sha := head[:min(7, len(head))]
	if kind == prNudgeCI {
		return fmt.Sprintf("HexoKit PR watch: CI is failing on PR #%d at %s (`gh pr checks %d`).", number, sha, number)
	}
	return fmt.Sprintf("HexoKit PR watch: PR #%d has merge conflicts with its base branch at %s.", number, sha)
}

func (kind prNudgeKind) capMessage() string {
	if kind == prNudgeCI {
		return fmt.Sprintf("CI is still failing after %d automatic nudges.", prNudgeCap)
	}
	return fmt.Sprintf("Still conflicting after %d automatic nudges.", prNudgeCap)
}

func resetPRNudgeRound(stamp prNudgeStamp, kind prNudgeKind, clear bool) bool {
	round := stamp.Kinds[kind]
	if !clear || round.Rounds == 0 {
		return false
	}
	// Recovery resets the count, but a red rerun on the same head is still covered.
	round.Rounds, round.CapNotified = 0, false
	stamp.Kinds[kind] = round
	return true
}

func currentPRNudgeStamp(w *tmux.WindowInfo) (prNudgeStamp, bool) {
	stamp := parsePRNudgeStamp(w.PRNudgeState)
	pr := prNudgeURL(w)
	terminal := (w.PrState == "closed" || w.PrState == "merged") &&
		(w.PrFetchedAt == nil || w.PrHeadOid != "")
	if terminal || (pr != "" && stamp.PR != "" && stamp.PR != pr) {
		return prNudgeStamp{}, w.PRNudgeState != ""
	}
	if pr == "" || stamp.PR != pr || w.PrState != "open" || w.PrFetchedAt == nil || w.PrHeadOid == "" {
		return stamp, false
	}
	resetCI := resetPRNudgeRound(stamp, prNudgeCI, prNudgeCI.recovered(w))
	resetConflict := resetPRNudgeRound(stamp, prNudgeConflict, prNudgeConflict.recovered(w))
	return stamp, resetCI || resetConflict
}

func nextPRNudge(w *tmux.WindowInfo, owner bool, failures map[prNudgeKind]prNudgeFailure, now time.Time) (prNudgeAction, bool) {
	stamp, dirty := currentPRNudgeStamp(w)
	action := prNudgeAction{windowID: w.WindowID, pr: prNudgeURL(w), head: w.PrHeadOid}
	if w.PrNumber != nil {
		action.number = *w.PrNumber
	}
	if !owner {
		return action, dirty
	}
	idle := idlePRNudgePane(w) != ""
	for _, kind := range [...]prNudgeKind{prNudgeCI, prNudgeConflict} {
		if !kind.holds(w) {
			continue
		}
		round := stamp.Kinds[kind]
		if round.Rounds == prNudgeCap {
			if !round.CapNotified {
				action.kind = kind
				return action, true
			}
			continue
		}
		failure := failures[kind]
		if !idle || round.covers(w.PrHeadOid) || failure.attempts >= prNudgeAttemptLimit || now.Before(failure.retryAt) {
			continue
		}
		action.kind, action.text = kind, kind.message(action.number, w.PrHeadOid)
		return action, true
	}
	return action, dirty
}

type prNudgeWork struct {
	action prNudgeAction
	entry  *prNudgeWindow
}

// decide uses only the current tick and process-local retry state. The
// reservation serializes stamp writes and both kinds' sends for one window.
func (t *prNudgeTracker) decide(server string, windows []*tmux.WindowInfo) []prNudgeWork {
	owners := prNudgeOwners(windows)
	now := t.now()
	t.mu.Lock()
	defer t.mu.Unlock()
	var work []prNudgeWork
	for _, w := range windows {
		if w.Role == validate.RoleOperator {
			continue
		}
		key := waitingKey(server, w.WindowID)
		entry := t.windows[key]
		if entry != nil && entry.inFlight {
			continue
		}
		pr := prNudgeURL(w)
		if entry != nil && pr != "" && entry.pr != pr {
			delete(t.windows, key)
			entry = nil
		}
		var failures map[prNudgeKind]prNudgeFailure
		if entry != nil {
			if entry.unstamped != nil {
				action := prNudgeAction{windowID: w.WindowID, unstamped: entry.unstamped}
				if w.PrNumber != nil {
					action.number = *w.PrNumber
				}
				entry.inFlight = true
				work = append(work, prNudgeWork{action, entry})
				continue
			}
			failures = entry.failures[w.PrHeadOid]
		}
		action, ok := nextPRNudge(w, owners[pr] == w.WindowID && pr != "", failures, now)
		if ok {
			if entry == nil {
				entry = &prNudgeWindow{pr: pr, failures: make(map[string]map[prNudgeKind]prNudgeFailure)}
				t.windows[key] = entry
			}
			entry.inFlight = true
			work = append(work, prNudgeWork{action, entry})
		}
	}
	return work
}

func (t *prNudgeTracker) finish(server string, work prNudgeWork, result prNudgeResult, err error) string {
	key := waitingKey(server, work.action.windowID)
	t.mu.Lock()
	defer t.mu.Unlock()
	entry := t.windows[key]
	if entry != work.entry {
		return ""
	}
	entry.inFlight = false
	action := work.action
	if err == nil {
		if action.unstamped != nil {
			entry.unstamped = nil
			delete(entry.failures[action.unstamped.head], action.unstamped.kind)
		}
		delete(entry.failures[action.head], action.kind)
		return result.notice
	}
	if result.unstamped != nil {
		entry.unstamped = result.unstamped
	}
	if !result.sendFailed {
		return ""
	}
	failures := entry.failures[action.head]
	if failures == nil {
		if len(entry.failedHeads) == prNudgeHeadHistory {
			delete(entry.failures, entry.failedHeads[0])
			entry.failedHeads = entry.failedHeads[1:]
		}
		entry.failedHeads = append(entry.failedHeads, action.head)
		failures = make(map[prNudgeKind]prNudgeFailure)
		entry.failures[action.head] = failures
	}
	failure := failures[action.kind]
	failure.attempts++
	failure.retryAt = t.now().Add(prNudgeCooldown)
	failures[action.kind] = failure
	if failure.attempts == prNudgeAttemptLimit {
		return prNudgeFailedBody
	}
	return ""
}

func (t *prNudgeTracker) advance(server string, windows []*tmux.WindowInfo) {
	for _, work := range t.decide(server, windows) {
		if t.deliver == nil {
			t.finish(server, work, prNudgeResult{}, nil)
			continue
		}
		go t.run(server, work)
	}
}

func (t *prNudgeTracker) run(server string, work prNudgeWork) {
	if t.ctx.Err() != nil {
		t.finish(server, work, prNudgeResult{}, errPRNudgeObsolete)
		return
	}
	result, err := t.deliver(t.ctx, server, work.action)
	body := t.finish(server, work, result, err)
	if err == nil && t.wake != nil {
		t.wake(server)
	}
	if err != nil && err != errPRNudgeObsolete {
		slog.Debug("PR nudge delivery failed", "server", server, "window", work.action.windowID, "err", err)
	}
	if body != "" && t.notify != nil {
		title := fmt.Sprintf("PR #%d needs attention", work.action.number)
		if err := t.notify(context.Background(), title, body, waitingPushURL(server, work.action.windowID)); err != nil {
			slog.Warn("PR nudge notification failed", "server", server, "window", work.action.windowID, "err", err)
		}
	}
}

func (t *prNudgeTracker) retain(live, polled map[string]bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	for key := range t.windows {
		server, _, _ := strings.Cut(key, "\x00")
		if polled[server] && !live[key] {
			delete(t.windows, key)
		}
	}
}

var (
	errPRNudgeObsolete     = errors.New("PR nudge observation is no longer current")
	errPRNudgeUnavailable  = errors.New("PR nudge agent is not idle or unavailable")
	errPRNudgeStampChanged = errors.New("PR nudge stamp changed before writing")
)

func (s *Server) deliverPRNudge(ctx context.Context, server string, action prNudgeAction) (prNudgeResult, error) {
	key := waitingKey(server, action.windowID)
	if _, busy := s.prNudgeFlights.LoadOrStore(key, struct{}{}); busy {
		return prNudgeResult{}, errPRNudgeObsolete
	}
	defer s.prNudgeFlights.Delete(key)

	fetchCtx, cancel := context.WithTimeout(ctx, tmux.TmuxTimeout)
	snapshot, err := s.sessions.FetchSessions(fetchCtx, server)
	cancel()
	if err != nil {
		return prNudgeResult{}, err
	}
	if hub := s.sseHubRef.Load(); hub != nil {
		hub.attachPRStatus(snapshot)
	}
	window := findOperatorSubject(snapshot, action.windowID)
	if window == nil {
		return prNudgeResult{}, errPRNudgeObsolete
	}
	w := *window
	stamp, notice, err := s.reconcilePRNudgeStamp(ctx, server, &w, action.unstamped, "")
	if err != nil {
		return prNudgeResult{}, err
	}
	if action.unstamped != nil {
		if prNudgeURL(&w) == "" || w.PrState == "" ||
			(w.PrState == "open" && (w.PrFetchedAt == nil || w.PrHeadOid == "")) {
			return prNudgeResult{}, errPRNudgeObsolete
		}
		return prNudgeResult{notice: notice}, nil
	}
	if action.kind == "" {
		return prNudgeResult{}, nil
	}
	if !prNudgeEligible(&w) || prNudgeURL(&w) != action.pr || w.PrHeadOid != action.head ||
		!action.kind.holds(&w) || prNudgeOwners(windowsInSessions(snapshot))[action.pr] != w.WindowID {
		return prNudgeResult{}, errPRNudgeObsolete
	}
	round := stamp.Kinds[action.kind]
	if round.Rounds == prNudgeCap && !round.CapNotified {
		_, notice, err := s.reconcilePRNudgeStamp(ctx, server, &w, nil, action.kind)
		return prNudgeResult{notice: notice}, err
	}
	if action.text == "" || round.covers(w.PrHeadOid) || round.Rounds == prNudgeCap {
		return prNudgeResult{}, errPRNudgeObsolete
	}
	paneID := idlePRNudgePane(&w)
	if paneID == "" {
		return prNudgeResult{}, errPRNudgeUnavailable
	}
	sendCtx, cancel := context.WithTimeout(ctx, agentSendTotalBudget)
	err = s.injectIntoPane(sendCtx, server, paneID, inject.Sanitize(action.text), inject.SendOpts{Submit: true, Unattended: true})
	cancel()
	if err != nil {
		return prNudgeResult{sendFailed: !inject.IsComposerHold(err)}, err
	}
	receipt := &prNudgeReceipt{pr: action.pr, head: action.head, kind: action.kind}
	_, notice, err = s.reconcilePRNudgeStamp(context.WithoutCancel(ctx), server, &w, receipt, "")
	if err != nil {
		return prNudgeResult{unstamped: receipt}, err
	}
	return prNudgeResult{notice: notice}, nil
}

// reconcilePRNudgeStamp applies recoveries and a successful send to the fresh
// stamp. The raw option is the compare-and-swap value for each update.
func (s *Server) reconcilePRNudgeStamp(ctx context.Context, server string, w *tmux.WindowInfo, receipt *prNudgeReceipt, capKind prNudgeKind) (prNudgeStamp, string, error) {
	stamp, dirty := currentPRNudgeStamp(w)
	var notice string
	if receipt != nil && receipt.pr == prNudgeURL(w) && w.PrState == "open" && w.PrFetchedAt != nil && w.PrHeadOid != "" {
		if stamp.Kinds == nil {
			stamp = prNudgeStamp{PR: receipt.pr, Kinds: make(map[prNudgeKind]prNudgeRound)}
		}
		kind := receipt.kind
		round := stamp.Kinds[kind]
		if !round.covers(receipt.head) {
			round = round.delivered(receipt.head)
			round.Rounds = min(round.Rounds, prNudgeCap)
			stamp.Kinds[kind] = round
			resetPRNudgeRound(stamp, kind, kind.recovered(w))
			dirty = true
		} else if round.Head == receipt.head && round.CapNotified {
			// The previous write landed even though it returned an error.
			notice = kind.capMessage()
		}
		capKind = kind
	}
	if round := stamp.Kinds[capKind]; round.Rounds == prNudgeCap && !round.CapNotified {
		round.CapNotified = true
		stamp.Kinds[capKind] = round
		notice, dirty = capKind.capMessage(), true
	}
	if !dirty {
		return stamp, notice, nil
	}
	var value string
	if stamp.PR != "" {
		raw, err := json.Marshal(stamp)
		if err != nil {
			return stamp, "", err
		}
		value = string(raw)
	}
	if value != w.PRNudgeState {
		writeCtx, cancel := context.WithTimeout(ctx, tmux.TmuxTimeout)
		defer cancel()
		wrote, err := s.tmux.ComparePRNudgeState(writeCtx, w.WindowID, server, w.PRNudgeState, value)
		if err != nil {
			return stamp, "", err
		}
		if !wrote {
			return stamp, "", errPRNudgeStampChanged
		}
		w.PRNudgeState = value
	}
	return stamp, notice, nil
}
