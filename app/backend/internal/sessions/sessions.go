package sessions

import (
	"cmp"
	"context"
	"errors"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"hexokit/internal/config"
	"hexokit/internal/cron"
	"hexokit/internal/fabstatus"
	"hexokit/internal/gigfacts"
	"hexokit/internal/gitinfo"
	"hexokit/internal/proctree"
	"hexokit/internal/prstatus"
	"hexokit/internal/tmux"
	"hexokit/internal/validate"
)

// Viewer is one size-arbitrating client attached to a session — the
// per-viewer grid fact (the size IS the diagnostic payload: it identifies the
// clamping client) behind the sidebar's viewer indicator.
type Viewer struct {
	Width  int `json:"width"`
	Height int `json:"height"`
	// Additive identity fields, all omitempty — old frontends ignore them, old
	// backends omit them.
	Kind         string `json:"kind,omitempty"` // "rk" | "tty"
	PID          int    `json:"pid,omitempty"`
	Device       string `json:"device,omitempty"`       // rk only: phone|tablet|desktop|desktop-shell|unknown
	Peer         string `json:"peer,omitempty"`         // rk only
	CreatedAt    int64  `json:"createdAt,omitempty"`    // unix seconds, from #{client_created} (both kinds)
	LastActiveAt int64  `json:"lastActiveAt,omitempty"` // unix seconds: rk → conn lastInbound; tty → #{client_activity}
}

// AttachMeta is what the relay knows about an attach client it forked. Supplied
// by the api layer through AttachResolver so this package never imports api.
type AttachMeta struct {
	Peer        string
	Device      string
	ConnectedAt time.Time
	// LastInbound reads the conn's last inbound frame time (unix seconds) at
	// fold time — a closure over the conn's atomic, so the registry never
	// copies a stale idle value. May be nil.
	LastInbound func() int64
}

// AttachResolver answers "is this list-clients entry one of the relay's forked
// attaches or stream-mux virtual clients, and what does the relay know about
// its socket?". nil = every viewer is tty.
type AttachResolver func(pid int, clientName string) (AttachMeta, bool)

// ProjectSession is a tmux session with its windows and optional fab enrichment.
type ProjectSession struct {
	Name string `json:"name"`
	// Color value descriptor ("4" / "1+3"), sourced from the @rk_ses_color tmux option.
	SessionColor *string `json:"sessionColor,omitempty"`
	// SessionID is the tmux session id ("$N" form, from #{session_id}) — the
	// canonical target handle. Additive JSON key.
	SessionID string `json:"sessionId,omitempty"`
	// SessionPath is the session working directory (#{session_path}). Raw
	// derived state; display abbreviation is the frontend's concern.
	SessionPath  string `json:"sessionPath,omitempty"`
	BottomStatus bool   `json:"bottomStatus,omitempty"`
	// Flair is the session's per-row flair decoration ("" = unset; one of the
	// validate.Flair closed set), sourced from the @rk_ses_flair tmux
	// session option (scope-split from the window @rk_win_flair — see
	// tmux.SetSessionFlair).
	Flair validate.Flair `json:"flair,omitempty"`
	// AgentPreset is the group's agent preset ("" = unset), sourced from the
	// @rk_ses_agent_preset tmux session option (tmux.SetSessionAgentPreset).
	AgentPreset string            `json:"agent_preset,omitempty"`
	Windows     []tmux.WindowInfo `json:"windows"`
	// Hidden is true for a nonempty _rk-operator session containing only
	// operator or operator-run windows, or a nonempty _rk-conductor session
	// containing only conductor windows. The payload retains these sessions
	// for direct window access. User-facing session lists omit them.
	Hidden bool `json:"hidden,omitempty"`
	// Viewers lists the session's size-arbitrating attached clients, derived
	// from `tmux list-clients` at fetch time (internal/tmux ListClients —
	// control-mode/ignore-size attaches and unsized clients already excluded)
	// and joined by group key (ClientInfo.SessionKey), so a client attached
	// via a derived group copy counts against the leader row. Absent when the
	// session has no attached clients (omitempty); the frontend surfaces a
	// viewer indicator only at ≥2. Each viewer carries additive identity
	// facts: kind "rk" (a relay-forked attach, enriched with device/peer) or
	// "tty" (tmux-only facts), the attach pid, and absolute unix-second
	// createdAt/lastActiveAt — never second-counters (the SSE hub dedups the
	// sessions JSON; a counter would defeat the dedup on every safety
	// rebuild).
	Viewers []Viewer `json:"viewers,omitempty"`
	// OperatorLastTickAt / OperatorStale are the per-server operator-watchdog
	// staleness facts, populated identically on every session of one
	// FetchSessions call. With an operator-loop cron entry they are the loop's
	// last fire and whether its next fire is overdue (operatorLoopLiveness);
	// without one, the chosen operator state file's last_tick_at against
	// cron.DefaultWatchlistStaleThreshold. 0/false when the state file is
	// absent or there is no fire or tick yet (nothing to be stale about).
	OperatorLastTickAt int64 `json:"operatorLastTickAt,omitempty"`
	OperatorStale      bool  `json:"operatorStale,omitempty"`
	// OperatorTracked is the sessions-payload projection of the chosen operator
	// state file's whole tracked: list — server-scoped like OperatorLastTickAt/
	// OperatorStale and stamped identically on every session of one
	// FetchSessions call. Display only: the frontend's Operator Tasks segment
	// lists these; nothing in rk acts on them. A pointer so the two empties
	// stay distinguishable on the wire: nil when the operator state file is
	// absent or corrupt (the key is omitted — the same shape an older backend
	// emits, so the frontend falls back to the monitored-derived rows), and a
	// pointer to an EMPTY slice when the file was read but tracks nothing
	// (`"operatorTracked":[]` — a present, empty list). A plain slice with
	// omitempty would collapse the second case into the first.
	OperatorTracked *[]OperatorTrackedItem `json:"operatorTracked,omitempty"`
}

// OperatorTrackedItem is the sessions-payload projection of one tracked item
// (cron.TrackedItem). WindowID is the pane's live window when the pane
// resolves in this fetch — the Tasks row's navigation target — and absent for
// pane-less items and for a pane that no window carries (a dead pane). The
// item rides on every session, so only its newest note and the note count
// cross the wire; the full list is GET /api/operator/notes.
type OperatorTrackedItem struct {
	ID        string   `json:"id"`
	Kind      string   `json:"kind,omitempty"`
	Refs      []string `json:"refs,omitempty"`
	Pane      string   `json:"pane,omitempty"`
	WindowID  string   `json:"windowId,omitempty"`
	Repo      string   `json:"repo,omitempty"`
	Session   string   `json:"session,omitempty"`
	Stage     string   `json:"stage,omitempty"`
	Agent     string   `json:"agent,omitempty"`
	Branch    string   `json:"branch,omitempty"`
	Paused    bool     `json:"paused,omitempty"`
	DoneAt    int64    `json:"doneAt,omitempty"`
	AddedAt   int64    `json:"addedAt,omitempty"`
	UpdatedAt int64    `json:"updatedAt,omitempty"`
	// LatestNote is the item's newest note (nil when it has none); NoteCount
	// is the item's total notes (0 omitted).
	LatestNote *OperatorNote `json:"latestNote,omitempty"`
	NoteCount  int           `json:"noteCount,omitempty"`
}

// OperatorNote is the wire shape of one tracked-item note. At is unix seconds;
// By is user | run | chat.
type OperatorNote struct {
	At   int64  `json:"at"`
	By   string `json:"by"`
	Text string `json:"text"`
}

// foldViewers buckets the size-arbitrating clients onto session names via the
// group-key join (ClientInfo.SessionKey: the group leader's name for a grouped
// attach, else the attached session's own name — mirroring the leader-keeps-name
// rule so a viewer attached via a derived group copy still counts against the
// UI session). Pure (no I/O) so the join is unit-testable without a live
// server. Returns nil for no clients.
//
// Identity: every surviving client starts as kind "tty" with tmux's own
// client_created/client_activity; when resolve reports the pid as one of the
// relay's forked attaches, the viewer becomes kind "rk" with the relay's
// device/peer and the conn's live lastInbound as lastActiveAt (falling back to
// client_activity when the closure is nil or reports 0). A pid of 0 (older
// tmux without client_pid) is always "tty" — identity degrades, nothing
// breaks.
func foldViewers(clients []tmux.ClientInfo, resolve AttachResolver) map[string][]Viewer {
	if len(clients) == 0 {
		return nil
	}
	bySession := make(map[string][]Viewer)
	for _, c := range clients {
		key := c.SessionKey()
		if key == "" {
			continue
		}
		v := Viewer{
			Width:  c.Width,
			Height: c.Height,
			Kind:   "tty",
			PID:    c.PID,
		}
		if !c.Created.IsZero() {
			v.CreatedAt = c.Created.Unix()
		}
		if !c.Activity.IsZero() {
			v.LastActiveAt = c.Activity.Unix()
		}
		clientName := c.Name
		if clientName == "" {
			clientName = c.TTY
		}
		if resolve != nil && (c.PID > 0 || clientName != "") {
			if meta, ok := resolve(c.PID, clientName); ok {
				v.Kind = "rk"
				v.Device = meta.Device
				v.Peer = meta.Peer
				if meta.LastInbound != nil {
					if inbound := meta.LastInbound(); inbound > 0 {
						v.LastActiveAt = inbound
					}
				}
			}
		}
		bySession[key] = append(bySession[key], v)
	}
	return bySession
}

// agentSessionHidden implements the content rule behind ProjectSession.Hidden.
func agentSessionHidden(name string, windows []tmux.WindowInfo) bool {
	var roles []validate.Role
	switch name {
	case tmux.OperatorSessionName:
		roles = []validate.Role{validate.RoleOperator, validate.RoleOperatorRun}
	case tmux.ConductorSessionName:
		roles = []validate.Role{validate.RoleConductor}
	default:
		return false
	}
	for _, w := range windows {
		if !slices.Contains(roles, w.Role) {
			return false
		}
	}
	return len(windows) > 0
}

// joinWatchlist rolls the operator watchlist (keyed by pane ID) up onto each
// window: a window is Monitored when any pane's PaneID matches an entry's
// Pane; the first matching pane wins (the same window-level-rollup-over-panes
// shape rollupAgentState/rollupAgentSession use). Pure (no I/O) so the join is
// unit-testable without a live server.
func joinWatchlist(windows []tmux.WindowInfo, byPane map[string]cron.WatchlistEntry) {
	for i := range windows {
		for _, p := range windows[i].Panes {
			we, ok := byPane[p.PaneID]
			if !ok {
				continue
			}
			windows[i].Monitored = true
			windows[i].MonitoredChange = we.ChangeID
			windows[i].MonitoredStage = we.Stage
			windows[i].MonitoredRepo = we.Repo
			windows[i].MonitoredBranch = we.Branch
			windows[i].MonitoredAgent = we.Agent
			break
		}
	}
}

// paneToWindowMap maps every pane ID across the fetch's sessions to the
// window carrying it — the WindowID resolution for the operatorTracked
// projection. A pane belongs to one window; a pane no window carries (a dead
// pane) simply has no entry. Pure (no I/O), unit-testable.
func paneToWindowMap(data []sessionData) map[string]string {
	byPane := make(map[string]string)
	for _, sd := range data {
		for _, w := range sd.windows {
			for _, p := range w.Panes {
				byPane[p.PaneID] = w.WindowID
			}
		}
	}
	return byPane
}

// projectTrackedItems lifts the operator state's tracked items into the
// sessions-payload shape, resolving each item's Pane to its live WindowID
// through paneToWindow (absent for pane-less items and dead panes). The item
// order is the state's list order — the operator's ledger order. Pure (no
// I/O), unit-testable.
func projectTrackedItems(items []cron.TrackedItem, paneToWindow map[string]string) []OperatorTrackedItem {
	// Never nil: the caller takes the address, and an empty list must reach the
	// wire as [] (present, empty) rather than vanish under omitempty.
	out := make([]OperatorTrackedItem, len(items))
	for i, item := range items {
		var latest *OperatorNote
		if n := len(item.Notes); n > 0 {
			last := item.Notes[n-1]
			latest = &OperatorNote{At: last.At, By: last.By, Text: last.Text}
		}
		out[i] = OperatorTrackedItem{
			ID:         item.ID,
			Kind:       item.Kind,
			Refs:       item.Refs,
			Pane:       item.Pane,
			WindowID:   paneToWindow[item.Pane],
			Repo:       item.Repo,
			Session:    item.Session,
			Stage:      item.Stage,
			Agent:      item.Agent,
			Branch:     item.Branch,
			Paused:     item.Paused,
			DoneAt:     item.DoneAt,
			AddedAt:    item.AddedAt,
			UpdatedAt:  item.UpdatedAt,
			LatestNote: latest,
			NoteCount:  len(item.Notes),
		}
	}
	return out
}

// operatorStaleness derives ProjectSession.OperatorStale: true when the
// operator's last tick is older than DefaultWatchlistStaleThreshold. An absent
// stamp (0) is never stale — there is nothing to be stale about. Pure (no
// I/O), unit-testable.
func operatorStaleness(lastTickAt, nowUnix int64) bool {
	return lastTickAt > 0 && nowUnix-lastTickAt > int64(cron.DefaultWatchlistStaleThreshold/time.Second)
}

// ActiveWindowProvider supplies the event-tracked active window (`@wid`) for a
// (server, group) pair — the authoritative Tier-1 signal derived from tmux
// control-mode `%session-window-changed` events. It is the seam between the
// tmuxctl layer (which owns the tracker) and the fetch path. A nil provider, or
// a (server, group) miss, signals "no tracked value" so FetchSessions falls
// back to the base-session `#{window_active}` pointer (Tier 2) — preserving
// today's behavior when control-mode is unavailable.
type ActiveWindowProvider interface {
	ActiveWindow(server, group string) (wid string, ok bool)
}

// applyActiveWindow enforces the two-tier active-window derivation on one
// session's windows in place. When trackedWid is non-empty (Tier 1) AND a live
// window matches it, exactly that window is marked active and all others are
// cleared — overriding the base-pointer flag parsed by parseWindows. If
// trackedWid is empty (no tracked entry) OR matches no live window (stale —
// e.g. the window closed between the event and this fetch), the base-pointer
// flags are left untouched (Tier 2 fallback). This guarantees the sidebar's
// single-highlight invariant: at most one window is active per session.
//
// Pure function (no I/O) so the derivation is unit-testable directly, mirroring
// the parseWindows/parsePanes split.
func applyActiveWindow(windows []tmux.WindowInfo, trackedWid string) {
	if trackedWid == "" {
		return // Tier 2: keep base-pointer flags.
	}
	matchIdx := -1
	for i := range windows {
		if windows[i].WindowID == trackedWid {
			matchIdx = i
			break
		}
	}
	if matchIdx < 0 {
		// Stale tracked @wid (window gone) — fall back to Tier 2 for this
		// session rather than marking none active.
		return
	}
	for i := range windows {
		windows[i].IsActiveWindow = i == matchIdx
	}
}

type cwdExistsCacheEntry struct {
	missing   bool
	expiresAt time.Time
}

const (
	// A deleted worktree stays deleted, so the positive ("exists") result can
	// be cached longer; the negative ("missing") result is the interesting,
	// changeable one, but it too rarely flips back, so both use one short TTL
	// that keeps the SSE tick from stat-storming while staying responsive.
	cwdExistsTTL = 10 * time.Second
)

var (
	cwdExistsCacheMu sync.RWMutex
	cwdExistsCache   = make(map[string]cwdExistsCacheEntry)
)

// resolveCwdMissing reports, for each unique non-empty cwd, whether the path no
// longer exists on disk (true == missing). It follows the same TTL-cache pattern
// as gitinfo.ResolveBranches: a per-entry TTL cache fronts a cheap os.Stat so the SSE
// hub's periodic refresh doesn't stat every pane on every tick. (It omits that
// function's per-call resolve limit and ctx-cancellation checks — an os.Stat is
// cheaper than git resolution and the loop is bounded by the distinct pane cwds.)
// A cwd that exists (or whose stat fails for any reason other than not-existing)
// is treated as present — we only flag the unambiguous fs.ErrNotExist case to
// avoid false "(deleted)" markers on transient errors (permissions, races).
func resolveCwdMissing(cwds []string) map[string]bool {
	now := time.Now()
	result := make(map[string]bool)
	seen := make(map[string]bool)
	var misses []string

	cwdExistsCacheMu.RLock()
	for _, cwd := range cwds {
		if cwd == "" || seen[cwd] {
			continue
		}
		seen[cwd] = true
		if entry, ok := cwdExistsCache[cwd]; ok && now.Before(entry.expiresAt) {
			if entry.missing {
				result[cwd] = true
			}
			continue
		}
		misses = append(misses, cwd)
	}
	cwdExistsCacheMu.RUnlock()

	if len(misses) == 0 {
		return result
	}

	updates := make(map[string]cwdExistsCacheEntry, len(misses))
	for _, cwd := range misses {
		_, err := os.Stat(cwd)
		missing := errors.Is(err, fs.ErrNotExist)
		if missing {
			result[cwd] = true
		}
		updates[cwd] = cwdExistsCacheEntry{missing: missing, expiresAt: now.Add(cwdExistsTTL)}
	}

	cwdExistsCacheMu.Lock()
	for cwd, entry := range updates {
		cwdExistsCache[cwd] = entry
	}
	cwdExistsCacheMu.Unlock()

	return result
}

// agentStatePrecedence ranks the three agent states for the window-level rollup:
// waiting > active > idle. A higher number wins. An unknown/empty state ranks 0
// (contributes nothing). waiting is the attention state, so it must win the
// rollup — a split window with one waiting pane is a waiting window.
func agentStatePrecedence(state tmux.AgentState) int {
	//exhaustive:enforce
	switch state {
	case tmux.AgentStateWaiting:
		return 4
	case tmux.AgentStateActive:
		return 2
	case tmux.AgentStateIdle:
		return 1
	case tmux.AgentStateUnknown:
		return 0
	}
	return 0
}

// rollupAgentState derives the window-level agent state and duration from the
// window's panes (post-reconciler), applying the waiting > active > idle
// precedence. The duration is computed rk-side from the winning pane's
// AgentStateEpoch for ANY known state (empty for unknown): active carries its
// age too, because a lost idle write on a live agent reads as a fresh active
// indefinitely — the age is the only downstream staleness signal.
// Pure function (no I/O) so the rollup is unit-testable, mirroring the
// parseWindows/parsePanes/applyActiveWindow split.
func rollupAgentState(p *tmux.PaneInfo, nowUnix int64) (tmux.AgentState, string) {
	if p == nil {
		return tmux.AgentStateUnknown, ""
	}
	if p.AgentStateEpoch > 0 {
		return p.AgentState, tmux.FormatAgentDuration(nowUnix - p.AgentStateEpoch)
	}
	return p.AgentState, ""
}

// statusPane selects only the displayed status. Send, fork and navigation
// continue to target ResolveAgentPane. Waiting takes precedence over failure.
func statusPane(panes []tmux.PaneInfo) *tmux.PaneInfo {
	var best *tmux.PaneInfo
	bestRank := 0
	for i := range panes {
		p := &panes[i]
		rank := agentStatePrecedence(p.AgentState)
		if p.AgentFailed {
			rank = 3
		}
		if rank > bestRank || (rank == bestRank && best != nil && p.AgentStateEpoch > best.AgentStateEpoch) {
			best, bestRank = p, rank
		}
	}
	return best
}

// ResolveAgentPane derives the window-level agent session identity AND the
// resolved pane id from the window's panes (post-reconciler): the ACTIVE
// pane's agent session if it carries one, else the FIRST pane (in tmux pane
// order) that carries one. Deterministic — the common case is a single agent
// pane per window; the multi-pane rule can be revisited without a backend
// contract break since per-pane truth also ships on
// PaneInfo.AgentProvider/AgentSessionRef. Returns ("", "", "") when no pane
// carries an agent session. Pure function (no I/O).
//
// The paneID is what agent-send injects into — a WINDOW target routes to the
// active pane, which in a split may not be the agent pane, so the resolved pane
// (not the window) is the correct injection target. This is the single source
// of the active-pane-first rollup rule; rollupAgentSession delegates to it.
func ResolveAgentPane(panes []tmux.PaneInfo) (provider, ref, paneID string) {
	for _, p := range panes {
		if p.IsActive && p.AgentProvider != "" {
			return p.AgentProvider, p.AgentSessionRef, p.PaneID
		}
	}
	for _, p := range panes {
		if p.AgentProvider != "" {
			return p.AgentProvider, p.AgentSessionRef, p.PaneID
		}
	}
	return "", "", ""
}

// ResolveAgentContextPane finds a pane whose output can provide naming context.
// Session identity and lifecycle are stronger signals than a foreground command.
func ResolveAgentContextPane(panes []tmux.PaneInfo) string {
	_, _, id := ResolveAgentPane(panes)
	if tmux.ValidPaneID(id) {
		return id
	}

	var lifecyclePane, commandPane string
	for _, pane := range panes {
		if !tmux.ValidPaneID(pane.PaneID) {
			continue
		}
		if pane.AgentState != tmux.AgentStateUnknown {
			if pane.IsActive {
				return pane.PaneID
			}
			if lifecyclePane == "" {
				lifecyclePane = pane.PaneID
			}
		}
		// Use distinctive CLI names from the one agent set (gig's facts). A
		// shared runtime such as node or a shell wrapper needs a stronger
		// signal from the agent integration.
		if proctree.IsAgentName(pane.Command) && (pane.IsActive || commandPane == "") {
			commandPane = pane.PaneID
		}
	}
	if lifecyclePane != "" {
		return lifecyclePane
	}
	return commandPane
}

// rollupAgentSession derives the window-level agent session identity from the
// window's panes, discarding the resolved pane id (the SSE/read path rolls up
// to the window and re-resolves the pane server-side per request). Delegates
// to ResolveAgentPane so the active-pane-first rule lives in exactly one place.
func rollupAgentSession(panes []tmux.PaneInfo) (provider, ref string) {
	provider, ref, _ = ResolveAgentPane(panes)
	return provider, ref
}

// rollupContextUsage derives the window-level context usage from the window's
// panes (active pane first among panes carrying a reconciled ContextUsage, else
// the first pane carrying one).
func rollupContextUsage(panes []tmux.PaneInfo) *tmux.PaneContextUsage {
	for _, p := range panes {
		if p.IsActive && p.ContextUsage != nil {
			return p.ContextUsage
		}
	}
	for _, p := range panes {
		if p.ContextUsage != nil {
			return p.ContextUsage
		}
	}
	return nil
}

// conversationLocator is the daemon's chat-locator seam: it answers whether
// "<cli>:<id>" names a conversation the daemon can read (gigfacts.
// ChatLocator.Available — cached paths, facts-only export rules, bounded
// background probes; never a gig run on the derive tick). Installed by the
// daemon; unset (CLI processes, tests) means nothing is available.
var conversationLocator *gigfacts.ChatLocator

// SetConversationLocator installs the daemon's chat locator. Passing nil
// uninstalls it.
func SetConversationLocator(l *gigfacts.ChatLocator) { conversationLocator = l }

// agentFacts is the daemon's facts seam behind the agentCanFork window
// derivation (Constitution X: capabilities derive server-side from facts the
// daemon holds). Unset means nothing is forkable.
var agentFacts func() gigfacts.Facts

// SetAgentFacts installs the facts getter behind the agentCanFork derivation.
// Passing nil uninstalls it.
func SetAgentFacts(f func() gigfacts.Facts) { agentFacts = f }

// deriveConversationAvailable reports whether a window's rolled-up agent
// identity resolves to a READABLE conversation, through the daemon's chat
// locator. Every failure class — absent identity, unwired locator, invalid
// ref, unresolved chat — degrades to false; the derive tick never errors on a
// conversation lookup and never runs gig on its own goroutine. Called once per
// identified window per fetch.
func deriveConversationAvailable(provider, ref string) bool {
	if provider == "" || ref == "" || conversationLocator == nil {
		return false
	}
	return conversationLocator.Available(provider + ":" + ref)
}

// deriveAgentCanFork reports whether the window's rolled-up agent identity
// can fork: the CLI has gig's can.fork fact AND the reconciled reference
// passes the provider-agnostic floor the fork endpoint enforces (a legacy or
// hand-stamped ref with a slash or an over-long id would be refused there, so
// the affordance must not advertise it). Unwired facts or an absent identity
// are false.
func deriveAgentCanFork(provider, ref string) bool {
	if provider == "" || ref == "" || agentFacts == nil {
		return false
	}
	return agentFacts().CanFork(provider) && gigfacts.ValidChatRef(provider+":"+ref)
}

// deriveAgentCanExport reports whether the window's rolled-up agent identity
// has a locatable conversation AND its CLI has gig's can.export fact AND the
// reference passes the provider-agnostic floor. Unwired facts, missing
// conversation, or an absent identity are false.
func deriveAgentCanExport(provider, ref string, conversationAvailable bool) bool {
	if !conversationAvailable || provider == "" || ref == "" || agentFacts == nil {
		return false
	}
	return agentFacts().CanExport(provider) && gigfacts.ValidChatRef(provider+":"+ref)
}

// rollupAltScreen derives the window-level alt-screen flag from the ACTIVE
// pane. False for a zero-pane window (never lies toward true).
func rollupAltScreen(panes []tmux.PaneInfo) bool {
	for _, p := range panes {
		if p.IsActive {
			return p.AltScreen
		}
	}
	return false
}

// deriveGitRoot resolves the window's code folder for the code lens/surface
// (docs/specs/right-panel.md): the ACTIVE pane's cwd, else the first pane's
// cwd, else the window's worktree path — the same precedence as api/riff.go's
// windowCwd (duplicated here because api imports this package, not vice
// versa) — walked up via config.FindGitRoot (a pure filesystem stat-walk, no
// subprocess — Constitution I needs no timeout here). Keyed by git ROOT when
// one exists, not window id: editor state follows the code, and two windows
// on one worktree deliberately share one editor state. Falls back to the raw
// cwd when it sits outside any repo (the same "toplevel, else cwd" pattern as
// cmd/xk/code.go's codeTargetFolder), so non-git windows stay code-capable.
// Returns "" only when no cwd is resolvable at all (zero panes, no worktree
// path).
func deriveGitRoot(w *tmux.WindowInfo) string {
	cwd := w.WorktreePath
	if len(w.Panes) > 0 {
		if first := w.Panes[0].Cwd; first != "" {
			cwd = first
		}
		for _, p := range w.Panes {
			if p.IsActive {
				if p.Cwd != "" {
					cwd = p.Cwd
				}
				break
			}
		}
	}
	if cwd == "" {
		return ""
	}
	if root := config.FindGitRoot(cwd); root != "" {
		return root
	}
	return cwd
}

// webPathRepoSep joins a cross-repo label to the repo-relative path
// ("loom:docs/wiki"); the frontend joins prefix and tail without a "/" when
// the prefix ends in it.
const webPathRepoSep = ":"

// deriveWebPath returns the repo-relative display prefix for a web slot's
// serve root: the forward-slash path from the root's repo toplevel (found by
// the config.FindGitRoot stat-walk — no subprocess), "" when root is empty,
// relative, outside any repo, or is the toplevel of the window's own repo.
// A root inside a repo OTHER than windowGitRoot is labelled with that repo's
// folder name ("loom:docs/wiki", "loom:" at its toplevel) so same-named files
// across repos stay distinguishable. Derived per request from the stored
// absolute root (Constitution II/X) — nothing is stored at present time.
func deriveWebPath(root, windowGitRoot string) string {
	if root == "" || !filepath.IsAbs(root) {
		return ""
	}
	repoTop := config.FindGitRoot(root)
	if repoTop == "" {
		return ""
	}
	rel, err := filepath.Rel(repoTop, root)
	if err != nil {
		return ""
	}
	rel = filepath.ToSlash(rel)
	if rel == "." {
		rel = ""
	}
	if sameDir(repoTop, windowGitRoot) {
		return rel
	}
	return filepath.Base(repoTop) + webPathRepoSep + rel
}

// sameDir reports whether a and b name the same directory. The stored present
// root is filepath.Abs only (symlinks kept) while the window GitRoot comes from
// tmux pane_current_path, which the kernel reports symlink-resolved — so a
// string compare would label a symlinked path into the window's own repo as
// cross-repo. os.SameFile compares identity; it stays subprocess-free.
func sameDir(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	if filepath.Clean(a) == filepath.Clean(b) {
		return true
	}
	ai, err := os.Stat(a)
	if err != nil {
		return false
	}
	bi, err := os.Stat(b)
	if err != nil {
		return false
	}
	return os.SameFile(ai, bi)
}

// deriveWebPaths derives deriveWebPath for every slot of w, index-aligned with
// w.WebTabs. Returns nil when no slot yields a prefix so the field drops out
// of the payload. Roots repeated across slots are walked once.
func deriveWebPaths(w *tmux.WindowInfo) []string {
	if len(w.WebRoots) != len(w.WebTabs) {
		return nil
	}
	memo := make(map[string]string, len(w.WebRoots))
	paths := make([]string, len(w.WebRoots))
	hasPrefix := false
	for i, root := range w.WebRoots {
		p, ok := memo[root]
		if !ok {
			p = deriveWebPath(root, w.GitRoot)
			memo[root] = p
		}
		paths[i] = p
		hasPrefix = hasPrefix || p != ""
	}
	if !hasPrefix {
		return nil
	}
	return paths
}

// windowBranchRepo returns the (repoDir, branch) to derive a window's PR from:
// the active pane's cwd/branch when the active pane is on a branch, else the
// first pane that has a resolved branch. A window is the UI unit that carries a
// single PrURL, and the active pane is its canonical representative. Returns
// ("", "") when no pane has a resolved branch.
func windowBranchRepo(w *tmux.WindowInfo) (repoDir, branch string) {
	// Prefer the active pane.
	for i := range w.Panes {
		if w.Panes[i].IsActive && w.Panes[i].GitBranch != "" {
			return w.Panes[i].Cwd, w.Panes[i].GitBranch
		}
	}
	// Fall back to the first pane with a branch.
	for i := range w.Panes {
		if w.Panes[i].GitBranch != "" {
			return w.Panes[i].Cwd, w.Panes[i].GitBranch
		}
	}
	return "", ""
}

// windowPRKey is the (repoDir, branch) pair enrichWindowPR registers and joins
// on. It keys on the GIT ROOT of the branch-supplying pane, not its raw cwd: a
// pane cd-ing between subdirectories of one worktree must keep hitting the same
// (repoDir, branch) entry, or every cd blanks the PR fields until the refresher
// resolves a brand-new pair. The root is resolved from the SAME pane that
// supplied the branch (not w.GitRoot, which follows the active pane) so the two
// halves of the key always describe one repo. FindGitRoot is a pure stat-walk —
// no subprocess, hot-path safe. A cwd outside any repo falls back to the raw
// cwd key; no branch yields ("", "").
func windowPRKey(w *tmux.WindowInfo) (repoDir, branch string) {
	targets := panePRTargets(w.Panes)
	if len(targets) == 0 {
		return "", ""
	}
	return targets[0].repoDir, targets[0].branch
}

// PR-status function seams let tests prove registration and snapshot behavior
// without replacing the process-wide refresher or spawning subprocesses.
var (
	registerBranchPRFn = prstatus.Register
	snapshotBranchPRFn = prstatus.SnapshotBranchPR
	registerURLPRFn    = prstatus.RegisterURL
	snapshotURLPRFn    = prstatus.SnapshotURLPR
)

type panePRTarget struct {
	repoDir string
	branch  string
	active  bool
}

// panePRTargets collects every unique (repoRoot, branch) pair across panes,
// visiting active panes first so a pair shared between the active pane and a
// sibling pane carries active=true and leads discovery order.
func panePRTargets(panes []tmux.PaneInfo) []panePRTarget {
	var targets []panePRTarget
	seen := make(map[string]bool, len(panes))
	for _, wantActive := range []bool{true, false} {
		for i := range panes {
			p := panes[i]
			if p.IsActive != wantActive || p.Cwd == "" || p.GitBranch == "" {
				continue
			}
			repoDir := p.Cwd
			if root := config.FindGitRoot(repoDir); root != "" {
				repoDir = root
			}
			key := repoDir + "\x00" + p.GitBranch
			if seen[key] {
				continue
			}
			seen[key] = true
			targets = append(targets, panePRTarget{repoDir: repoDir, branch: p.GitBranch, active: p.IsActive})
		}
	}
	return targets
}

// gitRootRepoName derives the short repository name for a window's GitRoot,
// unwrapping sibling `<repo>.worktrees/<wt>` and nested `.worktrees/<wt>` /
// `worktrees/<wt>` layouts. An all-digit basename (such as Go's t.TempDir()
// `001` directory) returns "" so tests without a named repo fall back to the
// first candidate's repository.
func gitRootRepoName(gitRoot string) string {
	if gitRoot == "" {
		return ""
	}
	cleaned := filepath.Clean(gitRoot)
	parent := filepath.Dir(cleaned)
	parentBase := filepath.Base(parent)
	var name string
	switch {
	case strings.HasSuffix(parentBase, ".worktrees") && len(parentBase) > len(".worktrees"):
		name = strings.TrimSuffix(parentBase, ".worktrees")
	case parentBase == ".worktrees" || parentBase == "worktrees":
		name = filepath.Base(filepath.Dir(parent))
	default:
		name = filepath.Base(cleaned)
	}
	if name == "" || name == "." || name == string(filepath.Separator) || isAllDigits(name) {
		return ""
	}
	return name
}

func isAllDigits(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

// enrichWindowPR derives w.Prs and the primary scalar w.Pr* fields from every
// pane's (gitRoot, branch) plus all URLs in the active fab change's prs: list,
// deduplicated by canonical PR URL.
//
// CRITICAL: this runs on the SSE hot path, so both sources only register an
// observation and join an in-memory snapshot. All gh/git resolution runs on the
// background refresher — never inline in FetchSessions.
func enrichWindowPR(w *tmux.WindowInfo, fabPRURLs []string) {
	var candidates []tmux.PRRef
	byURL := make(map[string]int)
	var activePaneRepo string

	addOrMerge := func(ref tmux.PRRef) {
		if idx, exists := byURL[ref.URL]; exists {
			if ref.ActivePane {
				candidates[idx].ActivePane = true
			}
			if candidates[idx].State == "" && ref.State != "" {
				candidates[idx].State = ref.State
				candidates[idx].IsDraft = ref.IsDraft
			}
			return
		}
		byURL[ref.URL] = len(candidates)
		candidates = append(candidates, ref)
	}

	for _, t := range panePRTargets(w.Panes) {
		registerBranchPRFn(t.repoDir, t.branch)
		if pr, ok := snapshotBranchPRFn(t.repoDir, t.branch); ok && pr != nil && pr.URL != "" && pr.Number > 0 {
			if t.active {
				if repo, _, ok := prstatus.PRRepoAndNumberFromURL(pr.URL); ok {
					activePaneRepo = repo
				}
			}
			addOrMerge(tmux.PRRef{
				URL:        pr.URL,
				Number:     pr.Number,
				State:      prstatus.MapBranchState(pr.State),
				IsDraft:    pr.IsDraft,
				ActivePane: t.active,
			})
		}
	}

	for _, rawURL := range fabPRURLs {
		_, number, ok := prstatus.PRRepoAndNumberFromURL(rawURL)
		if !ok {
			continue
		}
		registerURLPRFn(rawURL)
		candidateURL := rawURL
		var state string
		var isDraft bool
		if pr, resolved := snapshotURLPRFn(rawURL); resolved && pr != nil {
			state = prstatus.MapBranchState(pr.State)
			isDraft = pr.IsDraft
			if pr.URL != "" {
				candidateURL = pr.URL
			}
			if pr.Number > 0 {
				number = pr.Number
			}
		}
		addOrMerge(tmux.PRRef{
			URL:     candidateURL,
			Number:  number,
			State:   state,
			IsDraft: isDraft,
		})
	}

	if len(candidates) == 0 {
		w.Prs = nil
		OrderWindowPRs(w)
		return
	}

	primaryRepo := gitRootRepoName(w.GitRoot)
	if primaryRepo == "" && activePaneRepo != "" {
		primaryRepo = activePaneRepo
	}
	if primaryRepo == "" {
		if repo, _, ok := prstatus.PRRepoAndNumberFromURL(candidates[0].URL); ok {
			primaryRepo = repo
		}
	}

	for i := range candidates {
		candidates[i].DiscoveryIndex = i
		if repo, _, ok := prstatus.PRRepoAndNumberFromURL(candidates[i].URL); ok && primaryRepo != "" && !strings.EqualFold(repo, primaryRepo) {
			candidates[i].Repo = repo
		}
	}

	w.Prs = candidates
	OrderWindowPRs(w)
}

// OrderWindowPRs selects the window's primary PR (active pane's branch PR ->
// worst open PR -> newest PR), orders w.Prs with the primary at index 0
// followed by other open PRs (failing first, then pending/pass) and then
// merged/closed PRs, and copies the primary PR's fields into w.Pr*.
func OrderWindowPRs(w *tmux.WindowInfo) {
	if len(w.Prs) == 0 {
		w.PrURL = nil
		w.PrNumber = nil
		w.PrState = ""
		w.PrIsDraft = false
		w.PrChecks = ""
		w.PrReview = ""
		w.PrFetchedAt = nil
		return
	}

	primaryIdx := selectPrimaryPRIndex(w.Prs)
	primary := w.Prs[primaryIdx]
	rest := make([]tmux.PRRef, 0, len(w.Prs)-1)
	for i := range w.Prs {
		if i != primaryIdx {
			rest = append(rest, w.Prs[i])
		}
	}
	slices.SortStableFunc(rest, func(a, b tmux.PRRef) int {
		if c := cmp.Compare(nonPrimaryPRRank(a), nonPrimaryPRRank(b)); c != 0 {
			return c
		}
		return cmp.Compare(a.DiscoveryIndex, b.DiscoveryIndex)
	})

	ordered := make([]tmux.PRRef, 0, len(w.Prs))
	ordered = append(ordered, primary)
	ordered = append(ordered, rest...)
	w.Prs = ordered

	url := primary.URL
	num := primary.Number
	w.PrURL = &url
	w.PrNumber = &num
	w.PrState = primary.State
	w.PrIsDraft = primary.IsDraft
	w.PrChecks = primary.Checks
	w.PrReview = primary.Review
	if primary.FetchedAt != nil {
		fetched := *primary.FetchedAt
		w.PrFetchedAt = &fetched
	} else {
		w.PrFetchedAt = nil
	}
}

func selectPrimaryPRIndex(prs []tmux.PRRef) int {
	// 1. Active pane's branch PR, if resolved.
	bestActive := -1
	for i := range prs {
		if prs[i].ActivePane && (bestActive == -1 || prs[i].DiscoveryIndex < prs[bestActive].DiscoveryIndex) {
			bestActive = i
		}
	}
	if bestActive != -1 {
		return bestActive
	}

	// 2. Worst open PR (failing -> pending -> any open).
	bestOpen := -1
	bestOpenRank := 99
	for i := range prs {
		if prs[i].State != "open" {
			continue
		}
		rank := openPRSeverityRank(prs[i])
		if bestOpen == -1 || rank < bestOpenRank || (rank == bestOpenRank && newerPRRef(prs[i], prs[bestOpen])) {
			bestOpen = i
			bestOpenRank = rank
		}
	}
	if bestOpen != -1 {
		return bestOpen
	}

	// 3. Newest PR (highest PR number in same repo / last in fabPRURLs).
	bestNewest := 0
	for i := 1; i < len(prs); i++ {
		if newerPRRef(prs[i], prs[bestNewest]) {
			bestNewest = i
		}
	}
	return bestNewest
}

func openPRSeverityRank(ref tmux.PRRef) int {
	if ref.Checks == "fail" || ref.Review == "changes_requested" {
		return 0
	}
	if ref.Checks == "pending" {
		return 1
	}
	return 2
}

func nonPrimaryPRRank(ref tmux.PRRef) int {
	if ref.State == "merged" || ref.State == "closed" {
		return 3
	}
	if ref.State == "open" && (ref.Checks == "fail" || ref.Review == "changes_requested") {
		return 0
	}
	if ref.State == "open" && ref.Checks == "pending" {
		return 1
	}
	return 2
}

func newerPRRef(a, b tmux.PRRef) bool {
	if strings.EqualFold(a.Repo, b.Repo) && a.Number != b.Number {
		return a.Number > b.Number
	}
	return a.DiscoveryIndex > b.DiscoveryIndex
}

// sessionData pairs a session's tmux info with its fresh window snapshot. It is
// the unit FetchSessions fans out per session and the input to the per-window
// enrichment passes (fab state, git branch, rollups).
type sessionData struct {
	info    tmux.SessionInfo
	windows []tmux.WindowInfo
}

// FetchSessions' tmux seams — package-level vars (the internal/tmux sweep-var
// idiom) so tests drive the fetch path with fakes instead of a live tmux
// server; production binds the internal/tmux functions verbatim.
var (
	listSessionsFn   = tmux.ListSessionsStrict
	listClientsFn    = tmux.ListClients
	listAllWindowsFn = tmux.ListAllWindowsAndPanes
	socketPathFn     = tmux.SocketPath
)

// FetchSessions fetches all sessions from the specified server, derives project
// roots from tmux, enriches with fab state, and applies the two-tier
// active-window derivation. The provider supplies the event-tracked active
// window per group (Tier 1); when it is nil or has no entry for a session's
// group, the base-session `#{window_active}` pointer parsed from tmux (Tier 2)
// stands. A nil provider therefore degrades to exactly today's behavior. The
// resolver joins relay-forked attach pids onto their conn facts (viewer kind
// "rk"); a nil resolver degrades every viewer to kind "tty".
func FetchSessions(ctx context.Context, server string, provider ActiveWindowProvider, resolve AttachResolver) ([]ProjectSession, error) {
	snapshot, err := FetchLiveSessions(ctx, server, provider, resolve)
	if tmux.IsServerGone(err) {
		return []ProjectSession{}, nil
	}
	return snapshot, err
}

// FetchLiveSessions preserves tmux's server-gone error for observers that
// must distinguish a lost socket from an empty session snapshot.
func FetchLiveSessions(ctx context.Context, server string, provider ActiveWindowProvider, resolve AttachResolver) ([]ProjectSession, error) {
	sessionInfos, err := listSessionsFn(ctx, server)
	if err != nil {
		return nil, err
	}

	if len(sessionInfos) == 0 {
		return []ProjectSession{}, nil
	}

	// Attached-viewer tier: one list-clients round-trip per fetch (same cost
	// class as the enumeration calls), folded onto sessions by group key. A
	// failure degrades to no viewers (log-and-continue) — the fetch itself
	// never fails on it.
	clients, err := listClientsFn(ctx, server)
	if err != nil {
		slog.Warn("list-clients failed; sessions carry no viewers", "server", server, "error", err)
	}
	viewers := foldViewers(clients, resolve)

	// Fetch windows and panes for all sessions in 2 server-wide tmux calls
	// (`list-windows -a` + `list-panes -a`) instead of 2*S per-session calls.
	windowsBySession, winErr := listAllWindowsFn(ctx, server)
	if errors.Is(winErr, tmux.ErrNoFieldDelimiter) {
		return nil, winErr
	}
	data := make([]sessionData, len(sessionInfos))
	for i, info := range sessionInfos {
		windows := windowsBySession[info.Name]
		if windows == nil {
			windows = []tmux.WindowInfo{}
		}
		data[i] = sessionData{info: info, windows: windows}
	}

	// Away tier: per-window awayIn derivation runs ONCE across all sessions'
	// windows (@N is unique per server, so a foreign leaf may name a window in
	// any session of this server). Flatten, derive in place, split back.
	var allWindows []tmux.WindowInfo
	windowCounts := make([]int, len(data))
	for i := range data {
		windowCounts[i] = len(data[i].windows)
		allWindows = append(allWindows, data[i].windows...)
	}
	tmux.DeriveAwayIn(allWindows)
	pos := 0
	for i := range data {
		data[i].windows = allWindows[pos : pos+windowCounts[i]]
		pos += windowCounts[i]
	}

	// Collect all pane cwds for git branch resolution.
	var allCwds []string
	for _, sd := range data {
		for _, w := range sd.windows {
			for _, p := range w.Panes {
				allCwds = append(allCwds, p.Cwd)
			}
		}
	}
	gitBranches := gitinfo.ResolveBranches(ctx, allCwds)
	cwdMissing := resolveCwdMissing(allCwds)

	// The fab tier is derived natively from disk (cwd → .fab-status.yaml →
	// .status.yaml — see internal/fabstatus), fresh on every call: no subprocess, no
	// cross-request cache, so a stage transition repaints on the next fetch.
	// The memo dedupes reads within this one call (many panes share a worktree).
	fabMemo := fabstatus.NewMemo()

	// The operator-watchlist tier: ONE tolerant read of the operator state file
	// per fetch (server-scoped — no per-cwd memo needed, unlike the fab tier),
	// yielding two projections: the pane-bearing not-done subset joined onto
	// windows by pane ID via joinWatchlist, and the whole tracked list stamped
	// onto every session as OperatorTracked (display only — the Operator Tasks
	// segment's data). The per-server watchdog facts populated identically on
	// every ProjectSession below come from the server's operator-loop cron
	// entry when one exists (operatorLoopLiveness), else from the file's
	// last_tick_at (fab's typed tick). Which file is read (rk's, else fab's) is
	// operatorstate.go's rule; a failed socket-path query degrades to the
	// "default" slug for both candidates and is never surfaced.
	now := time.Now()
	var watchlistByPane map[string]cron.WatchlistEntry
	var operatorLastTickAt int64
	var operatorStale bool
	var operatorTracked *[]OperatorTrackedItem
	if state, present := ReadOperatorStateForServer(ctx, server); present {
		if lastFired, stale, ok := operatorLoopLivenessFn(ctx, server, now); ok {
			operatorLastTickAt, operatorStale = lastFired, stale
		} else {
			operatorLastTickAt = state.LastTickAt
			operatorStale = operatorStaleness(operatorLastTickAt, now.Unix())
		}
		entries := state.WatchlistEntries()
		watchlistByPane = make(map[string]cron.WatchlistEntry, len(entries))
		for _, we := range entries {
			watchlistByPane[we.Pane] = we
		}
		tracked := projectTrackedItems(state.Items, paneToWindowMap(data))
		operatorTracked = &tracked
	}

	// Build result with per-window fab enrichment and git branches.
	nowUnix := now.Unix()
	result := make([]ProjectSession, len(data))
	for i, sd := range data {
		// Watchlist tier: the operator-watchlist join by pane ID, over all of the
		// session's windows in one pass.
		joinWatchlist(sd.windows, watchlistByPane)
		for j := range sd.windows {
			// Fab tier proper (change/stage/displayState) from the native
			// per-pane derivation, rolled up to the window (change-bound pane
			// wins, else the first pane carrying one).
			fab := fabMemo.WindowState(sd.windows[j].Panes)
			sd.windows[j].FabChange = fab.Change
			sd.windows[j].FabStage = fab.Stage
			sd.windows[j].FabDisplayState = fab.DisplayState
			for k := range sd.windows[j].Panes {
				cwd := sd.windows[j].Panes[k].Cwd
				if branch, ok := gitBranches[cwd]; ok {
					sd.windows[j].Panes[k].GitBranch = branch
				}
				if cwdMissing[cwd] {
					sd.windows[j].Panes[k].CwdMissing = true
				}
			}
			// Generic agent-state tier (260705-dmex): window-level rollup over
			// the panes' @rk_agent_state (waiting > active > idle), with the
			// idle/waiting duration computed rk-side from the epoch.
			p := statusPane(sd.windows[j].Panes)
			sd.windows[j].AgentState, sd.windows[j].AgentIdleDuration = rollupAgentState(p, nowUnix)
			if p != nil {
				sd.windows[j].StatusPaneID = p.PaneID
				sd.windows[j].AgentFailed = p.AgentFailed
			}
			// Agent session identity tier (260713-nh86): window-level rollup
			// over the panes' reconciled @rk_pane_agent_session (active pane
			// first, else first set). Per-pane truth is preserved on the Panes
			// entries; both ride the existing ProjectSession marshal to
			// GET /api/sessions and SSE event: sessions.
			sd.windows[j].AgentProvider, sd.windows[j].AgentSessionRef = rollupAgentSession(sd.windows[j].Panes)
			sd.windows[j].ContextUsage = rollupContextUsage(sd.windows[j].Panes)
			sd.windows[j].AgentPaneAvailable = ResolveAgentContextPane(sd.windows[j].Panes) != ""
			// Conversation-access tier: whether the rolled-up identity resolves
			// to a readable conversation — the daemon's chat locator answers
			// from its cache and gig's facts. Derived ONCE per identified
			// window (never per pane); every failure degrades to false. Gates
			// transcript-backed actions such as annotate-tab.
			sd.windows[j].ConversationAvailable = deriveConversationAvailable(sd.windows[j].AgentProvider, sd.windows[j].AgentSessionRef)
			// Fork-capability tier: the rolled-up provider's can.fork fact, so
			// the fork affordance shows exactly when the fork endpoint would
			// accept the request (Constitution X — derived, never pushed).
			sd.windows[j].AgentCanFork = deriveAgentCanFork(sd.windows[j].AgentProvider, sd.windows[j].AgentSessionRef)
			sd.windows[j].AgentCanExport = deriveAgentCanExport(sd.windows[j].AgentProvider, sd.windows[j].AgentSessionRef, sd.windows[j].ConversationAvailable)
			// Alt-screen tier (260820-4le0): the ACTIVE pane's alternate_on,
			// rolled up to the window so the export menu's server-capture row
			// can be honest about panes where tmux holds no scrollback.
			sd.windows[j].AltScreen = rollupAltScreen(sd.windows[j].Panes)
			// Code-lens availability tier (260811-k3vp): the window's git root,
			// derived from its active pane's cwd (Constitution II/X — nothing
			// stored, nothing pushed). Empty when the cwd is not a repo.
			sd.windows[j].GitRoot = deriveGitRoot(&sd.windows[j])
			// Repo-relative display prefix per web slot (needs GitRoot for the
			// cross-repo label); the raw absolute roots stay server-side.
			sd.windows[j].WebPaths = deriveWebPaths(&sd.windows[j])
			// PR tier: all pane (gitRoot, branch) pairs + fab prs:, snapshot-only on the hot path.
			enrichWindowPR(&sd.windows[j], fab.PRURLs)
		}

		// Two-tier active-window derivation. The user-facing session name IS
		// the session-group key (parseSessions keeps the leader whose name ==
		// #{session_group}, or an ungrouped session keyed by its own name —
		// matching parseSessionGroups/parseActiveWindowsByGroup). Tier 1: if
		// the provider reports a tracked @wid for this group, it overrides the
		// base-pointer flag (authoritative). Tier 2: otherwise the parsed
		// #{window_active} flag stands. A nil provider is a no-op (Tier 2).
		if provider != nil {
			if trackedWid, ok := provider.ActiveWindow(server, sd.info.Name); ok {
				applyActiveWindow(sd.windows, trackedWid)
			}
		}

		result[i] = ProjectSession{Name: sd.info.Name, SessionColor: sd.info.Color, SessionID: sd.info.ID, SessionPath: sd.info.Path, BottomStatus: sd.info.BottomStatus, Flair: sd.info.Flair, AgentPreset: sd.info.AgentPreset, Windows: sd.windows, Hidden: agentSessionHidden(sd.info.Name, sd.windows), Viewers: viewers[sd.info.Name], OperatorLastTickAt: operatorLastTickAt, OperatorStale: operatorStale, OperatorTracked: operatorTracked}
	}

	return result, nil
}

// ProjectRoot derives the project root from the target window identified by its
// stable window ID. It resolves the owning session from the window ID, then
// returns that window's worktree path. Falls back to the session's first window
// when the ID is not found among the enumerated windows.
func ProjectRoot(ctx context.Context, windowID, server string) (string, error) {
	session, err := tmux.ResolveWindowSession(ctx, server, windowID)
	if err != nil {
		return "", err
	}

	windows, err := tmux.ListWindows(ctx, session, server)
	if err != nil {
		return "", err
	}
	if len(windows) == 0 {
		return "", nil
	}

	for _, w := range windows {
		if w.WindowID == windowID {
			return w.WorktreePath, nil
		}
	}
	// Fall back to first window
	return windows[0].WorktreePath, nil
}
