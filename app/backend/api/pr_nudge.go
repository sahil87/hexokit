package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"sync"
	"time"

	"rk/internal/prstatus"
	"rk/internal/sessions"
	"rk/internal/tmux"
	"rk/internal/validate"
)

const (
	prNudgeCap          = 3
	prNudgeAttemptLimit = 3
	prNudgeCooldown     = 60 * time.Second
	prNudgeOff          = "off"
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
	Head        string `json:"head"`
	Rounds      int    `json:"rounds"`
	CapNotified bool   `json:"capNotified,omitempty"`
}

type prNudgeStamp struct {
	PR    string                       `json:"pr"`
	Kinds map[prNudgeKind]prNudgeRound `json:"kinds"`
}

func parsePRNudgeStamp(raw string) prNudgeStamp {
	var stamp prNudgeStamp
	if json.Unmarshal([]byte(raw), &stamp) != nil || stamp.PR == "" {
		return prNudgeStamp{}
	}
	for kind, round := range stamp.Kinds {
		if parsePRNudgeKind(string(kind)) == "" || round.Head == "" ||
			round.Rounds < 0 || round.Rounds > prNudgeCap ||
			(round.CapNotified && round.Rounds != prNudgeCap) {
			return prNudgeStamp{}
		}
	}
	return stamp
}

type prNudgeAction struct {
	windowID string
	pr       string
	number   int
	head     string
	kind     prNudgeKind
	expected string // raw tmux stamp read at decision time
	stamp    prNudgeStamp
	text     string // empty for stamp maintenance and a cap-only notification
	capBody  string
}

type prNudgeFailure struct {
	attempts int
	retryAt  time.Time
}

type prNudgeWindow struct {
	inFlight bool
	pr, head string
	failures map[prNudgeKind]prNudgeFailure
}

type prNudgeDelivery func(context.Context, string, prNudgeAction) error

var (
	errPRNudgeObsolete    = errors.New("PR nudge observation is no longer current")
	errPRNudgeUnavailable = errors.New("PR nudge agent is not idle or unavailable")
)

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
	_, _, pane := sessions.ResolveAgentPane(w.Panes)
	return tmux.ValidPaneID(pane)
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
			((w.FabChange != "") == (cur.FabChange != "") && prNudgeOlder(w.WindowID, cur.WindowID)) {
			owners[pr] = w
		}
	}
	result := make(map[string]string, len(owners))
	for pr, w := range owners {
		result[pr] = w.WindowID
	}
	return result
}

func prNudgeWindows(sess []sessions.ProjectSession) []*tmux.WindowInfo {
	var windows []*tmux.WindowInfo
	for si := range sess {
		for wi := range sess[si].Windows {
			windows = append(windows, &sess[si].Windows[wi])
		}
	}
	return windows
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

func (kind prNudgeKind) message(number int, pr, head string) string {
	sha := head[:min(7, len(head))]
	if kind == prNudgeCI {
		return fmt.Sprintf("HexoKit PR watch: PR #%d (%s) has failing CI checks on commit %s. `gh pr checks %s` lists them.", number, pr, sha, pr)
	}
	return fmt.Sprintf("HexoKit PR watch: PR #%d (%s) has merge conflicts with its base branch as of commit %s.", number, pr, sha)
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
	stamp.Kinds[kind] = prNudgeRound{Head: round.Head}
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
	if pr == "" || stamp.PR != pr || w.PrFetchedAt == nil || w.PrHeadOid == "" {
		return stamp, false
	}
	resetCI := resetPRNudgeRound(stamp, prNudgeCI, w.PrChecks == "pass")
	resetConflict := resetPRNudgeRound(stamp, prNudgeConflict, w.PrMergeable == string(prstatus.Mergeable))
	return stamp, resetCI || resetConflict
}

func nextPRNudge(w *tmux.WindowInfo, owner bool, failures map[prNudgeKind]prNudgeFailure, now time.Time) (prNudgeAction, bool) {
	pr := prNudgeURL(w)
	stamp, dirty := currentPRNudgeStamp(w)
	action := prNudgeAction{windowID: w.WindowID, pr: pr, head: w.PrHeadOid, expected: w.PRNudgeState, stamp: stamp}
	if w.PrNumber != nil {
		action.number = *w.PrNumber
	}
	if !owner {
		return action, dirty
	}
	for _, kind := range [...]prNudgeKind{prNudgeCI, prNudgeConflict} {
		if !kind.holds(w) {
			continue
		}
		round := stamp.Kinds[kind]
		if round.Rounds < prNudgeCap {
			failure := failures[kind]
			if round.Head == w.PrHeadOid || w.AgentState != tmux.AgentStateIdle ||
				failure.attempts >= prNudgeAttemptLimit || now.Before(failure.retryAt) {
				continue
			}
			action.text = kind.message(action.number, pr, w.PrHeadOid)
			round.Head = w.PrHeadOid
			round.Rounds++
		} else if round.CapNotified {
			continue
		}
		if round.Rounds == prNudgeCap {
			round.CapNotified = true
			action.capBody = kind.capMessage()
		}
		action.kind = kind
		if action.stamp.Kinds == nil {
			action.stamp = prNudgeStamp{PR: pr, Kinds: make(map[prNudgeKind]prNudgeRound)}
		}
		action.stamp.Kinds[kind] = round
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
		if entry != nil && ((pr != "" && entry.pr != pr) || (w.PrHeadOid != "" && entry.head != w.PrHeadOid)) {
			delete(t.windows, key)
			entry = nil
		}
		var failures map[prNudgeKind]prNudgeFailure
		if entry != nil {
			failures = entry.failures
		}
		action, ok := nextPRNudge(w, owners[pr] == w.WindowID && pr != "", failures, now)
		if ok {
			if entry == nil {
				entry = &prNudgeWindow{pr: pr, head: w.PrHeadOid}
				t.windows[key] = entry
			}
			entry.inFlight = true
			work = append(work, prNudgeWork{action, entry})
		}
	}
	return work
}

func (t *prNudgeTracker) finish(server string, work prNudgeWork, err error) string {
	key := waitingKey(server, work.action.windowID)
	t.mu.Lock()
	defer t.mu.Unlock()
	entry := t.windows[key]
	if entry != work.entry {
		return ""
	}
	entry.inFlight = false
	if err == nil {
		delete(entry.failures, work.action.kind)
		return work.action.capBody
	}
	if work.action.text == "" || errors.Is(err, errPRNudgeObsolete) || t.ctx.Err() != nil {
		return ""
	}
	if entry.failures == nil {
		entry.failures = make(map[prNudgeKind]prNudgeFailure)
	}
	failure := entry.failures[work.action.kind]
	failure.attempts++
	failure.retryAt = t.now().Add(prNudgeCooldown)
	entry.failures[work.action.kind] = failure
	if failure.attempts == prNudgeAttemptLimit {
		return "Could not deliver the PR status to the agent."
	}
	return ""
}

func (t *prNudgeTracker) advance(server string, sess []sessions.ProjectSession) map[string]bool {
	windows := prNudgeWindows(sess)
	live := make(map[string]bool, len(windows))
	for _, w := range windows {
		live[waitingKey(server, w.WindowID)] = true
	}
	for _, work := range t.decide(server, windows) {
		if t.deliver == nil {
			t.finish(server, work, nil)
			continue
		}
		go t.run(server, work)
	}
	return live
}

func (t *prNudgeTracker) run(server string, work prNudgeWork) {
	if t.ctx.Err() != nil {
		t.finish(server, work, errPRNudgeObsolete)
		return
	}
	err := t.deliver(t.ctx, server, work.action)
	body := t.finish(server, work, err)
	if err == nil && t.wake != nil {
		t.wake(server)
	}
	if err != nil && !errors.Is(err, errPRNudgeObsolete) {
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
